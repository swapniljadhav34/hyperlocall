package settle

// Giving a store back HyperLocall's share of returned items on a direct-pay order (owner decision,
// STATUS "Returned item commission"). With direct pay the store refunds the customer itself, so the
// share goes back only once the customer has their money (UPI confirmed or counted as received,
// cash code, voucher) or their replacement, and only after the Return OTP (the return could not be
// accepted without it). It goes to the store's prepaid tokens (store:<id>:credit), never as cash.
//
//   - returns.refund_commission off: the commission and its GST are kept (CA).
//   - a store whose defect + stock-out rate over returns.restore_window_days is above
//     returns.restore_pause_rate_bp: the commission and GST are held for an admin to release.
//   - the 194-O TDS share and the seller's year-so-far sales always fall at this moment (they follow
//     the sale, not a policy) (CA).

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/ledger"
	"hyperlocall/internal/settings"
)

// init registers the restore settings.
func init() {
	g := "Returns"
	settings.Register(
		settings.Def{Key: "returns.refund_commission", Group: g, Kind: settings.KindBool, Default: "true",
			Label: "Give stores back the commission on returned items",
			Help:  "On direct-pay orders, the commission and its GST go back to the store's tokens once the customer has their refund or replacement. (CA)"},
		settings.Def{Key: "returns.restore_pause_rate_bp", Group: g, Kind: settings.KindNumber, Unit: "bp", Default: "800", Min: 0, Max: 10000,
			Label: "Hold the give-back when a store's defect and stock-out rate is above",
			Help:  "In basis points (800 = 8%). Above this, an admin decides each give-back."},
		settings.Def{Key: "returns.restore_window_days", Group: g, Kind: settings.KindNumber, Unit: "days", Default: "30", Min: 7, Max: 180,
			Label: "Defect and stock-out rate is measured over", Help: "The days of accepted orders the rate is worked out from."},
	)
}

// Restore outcomes (return_commission_restores.status).
const (
	RestoreRestored = "restored"
	RestoreHeld     = "held"
	RestoreReleased = "released"
	RestoreSkipped  = "skipped"
)

// DefectRateBP is a store's defect and stock-out rate over the last days, in basis points: the
// accepted orders that had a store-fault return (wrong, damaged, defective, missing part) accepted
// or refunded, or a line marked out of stock, out of all its accepted orders. 0 with no orders.
func DefectRateBP(ctx context.Context, q db.Querier, storeID string, days int64) (int64, error) {
	var total, bad int64
	err := q.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE
			EXISTS (SELECT 1 FROM returns r WHERE r.order_id = o.id AND NOT r.customer_fault AND r.status IN ('accepted','refunded'))
			OR EXISTS (SELECT 1 FROM order_items i WHERE i.order_id = o.id AND i.status = 'out_of_stock'))
		FROM orders o WHERE o.store_id::text = $1 AND o.accepted_at > now() - make_interval(days => $2::int)`, storeID, days).Scan(&total, &bad)
	if err != nil || total == 0 {
		return 0, err
	}
	return bad * 10_000 / total, nil
}

// RestoreReturnCommission gives a store back HyperLocall's share of a direct-pay return, once, inside
// the caller's transaction (the refund being settled, or a return accepted with nothing to refund).
// Orders the platform collected are reversed at acceptance (ReturnReversal) and are skipped here.
func (s *Service) RestoreReturnCommission(ctx context.Context, tx pgx.Tx, returnID string) error {
	var orderID string
	var value int64
	var direct, done bool
	err := tx.QueryRow(ctx, `SELECT r.order_id::text, r.item_value_paise, o.direct_pilot_pay,
		EXISTS (SELECT 1 FROM return_commission_restores x WHERE x.return_id = r.id)
		FROM returns r JOIN orders o ON o.id = r.order_id WHERE r.id::text = $1 AND r.status = 'refunded'`, returnID).Scan(&orderID, &value, &direct, &done)
	if db.IsNoRows(err) {
		return nil // not settled yet
	}
	if err != nil || !direct || done {
		return err
	}
	sh, ok, err := shareOfReturn(ctx, tx, orderID, value)
	if err != nil || !ok {
		return err
	}
	if err := lowerTDS(ctx, tx, orderID, returnID, sh); err != nil {
		return err
	}
	status, note := RestoreRestored, ""
	rate, err := DefectRateBP(ctx, tx, sh.StoreID, s.Settings.Int("returns.restore_window_days"))
	if err != nil {
		return err
	}
	switch {
	case !s.Settings.Bool("returns.refund_commission"):
		status, note = RestoreSkipped, "commission on returns is not given back (setting)"
	case rate > s.Settings.Int("returns.restore_pause_rate_bp"):
		status, note = RestoreHeld, "held: defect and stock-out rate above the limit"
	}
	if _, err := tx.Exec(ctx, `INSERT INTO return_commission_restores (return_id, order_id, store_id, commission_paise, gst_paise, tds_paise, defect_rate_bp, status, note)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`, returnID, orderID, sh.StoreID, sh.CommissionPaise, sh.GSTPaise, sh.TDSPaise, rate, status, note); err != nil {
		return err
	}
	commission, gst := int64(0), int64(0)
	if status == RestoreRestored {
		commission, gst = sh.CommissionPaise, sh.GSTPaise
	}
	if err := postRestore(ctx, tx, orderID, sh.StoreID, commission, gst, sh.TDSPaise); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE orders SET returned_items_paise = returned_items_paise + $2 WHERE id::text = $1`, orderID, value)
	return err
}

// postRestore credits the store's prepaid tokens with the given parts of HyperLocall's share.
func postRestore(ctx context.Context, tx pgx.Tx, orderID, storeID string, commission, gst, tds int64) error {
	_, err := ledger.Post(ctx, tx, orderID,
		ledger.Entry{Account: ledger.StoreCredit(storeID), AmountPaise: -(commission + gst + tds), Memo: "returned items: share back to tokens"},
		ledger.Entry{Account: ledger.RevenueCommission, AmountPaise: commission, Memo: "commission on returned items"},
		ledger.Entry{Account: ledger.GSTOutput, AmountPaise: gst, Memo: "GST on commission on returned items"},
		ledger.Entry{Account: ledger.TDSPayable, AmountPaise: tds, Memo: "TDS s.194-O on returned items"})
	return err
}

// DecideHeldRestore is an admin releasing (to the store's tokens) or refusing a held give-back.
func (s *Service) DecideHeldRestore(ctx context.Context, tx pgx.Tx, admin auth.Principal, returnID string, release bool, note string) error {
	var orderID, storeID, status string
	var commission, gst int64
	err := tx.QueryRow(ctx, `SELECT order_id::text, store_id::text, status, commission_paise, gst_paise FROM return_commission_restores
		WHERE return_id::text = $1 FOR UPDATE`, returnID).Scan(&orderID, &storeID, &status, &commission, &gst)
	if db.IsNoRows(err) {
		return httpx.NotFound("No such give-back.")
	}
	if err != nil {
		return err
	}
	if status != RestoreHeld {
		return httpx.Conflict("not_held", "Only a held give-back can be decided.")
	}
	note = strings.TrimSpace(note)
	if len(note) < 3 {
		return httpx.Unprocessable("reason_required", "Write why; the store will see it.")
	}
	if len([]rune(note)) > 300 {
		note = string([]rune(note)[:300])
	}
	next := RestoreSkipped
	if release {
		next = RestoreReleased
		if err := postRestore(ctx, tx, orderID, storeID, commission, gst, 0); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `UPDATE return_commission_restores SET status = $2, note = $3, decided_by = $4, decided_at = now() WHERE return_id::text = $1`,
		returnID, next, note, admin.ID)
	return err
}

// RestoreRoutes registers the finance endpoints for held give-backs.
func (s *Service) RestoreRoutes(mux *http.ServeMux, tokens *auth.Tokens) {
	finance := tokens.Require([]string{auth.KindAdmin}, auth.RoleFinance)
	mux.Handle("GET /v1/admin/return-restores", finance(http.HandlerFunc(s.listRestores)))
	mux.Handle("POST /v1/admin/return-restores/{return_id}/decide", finance(http.HandlerFunc(s.decideRestore)))
}

// listRestores lists give-backs (?status=held by default; restored, released or skipped also work).
func (s *Service) listRestores(w http.ResponseWriter, r *http.Request) {
	status := r.URL.Query().Get("status")
	if status == "" {
		status = RestoreHeld
	}
	rows, err := s.Pool.Query(r.Context(), `SELECT x.return_id::text, x.order_id::text, o.code, x.store_id::text, st.name, x.commission_paise, x.gst_paise,
		x.tds_paise, x.defect_rate_bp, x.status, x.note, x.created_at FROM return_commission_restores x JOIN orders o ON o.id = x.order_id
		JOIN stores st ON st.id = x.store_id WHERE x.status = $1 ORDER BY x.created_at LIMIT 200`, status)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var returnID, orderID, code, storeID, store, st, note string
		var commission, gst, tds, rate int64
		var created time.Time
		err := row.Scan(&returnID, &orderID, &code, &storeID, &store, &commission, &gst, &tds, &rate, &st, &note, &created)
		return map[string]any{"return_id": returnID, "order_id": orderID, "order_code": code, "store_id": storeID, "store_name": store,
			"commission_paise": commission, "gst_paise": gst, "tds_paise": tds, "defect_rate_bp": rate, "status": st, "note": note, "created_at": created}, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"restores": list})
}

// decideRestore releases or refuses a held give-back. Body: {"release":true,"note":"..."}.
func (s *Service) decideRestore(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var req struct {
		Release bool   `json:"release"`
		Note    string `json:"note"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if err := s.DecideHeldRestore(r.Context(), tx, p, r.PathValue("return_id"), req.Release, req.Note); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), Action: "return_restore_decide", Entity: "return",
			EntityID: r.PathValue("return_id"), Details: map[string]any{"release": req.Release}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
