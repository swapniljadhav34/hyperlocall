package settle

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/coins"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/ledger"
	"hyperlocall/internal/partners"
	"hyperlocall/internal/perms"
	"hyperlocall/internal/settings"
)

// init registers the mandate settings.
func init() {
	g := "Store payments"
	settings.Register(
		settings.Def{Key: "mandates.provider", Group: g, Kind: settings.KindChoice, Default: "fake", Options: []string{"fake", "bank"},
			NotInProduction: []string{"fake"}, Label: "UPI AutoPay mandates", Help: "bank: the bank's mandate API, not connected yet, so AutoPay stays off and stores use prepaid tokens. fake: tests only."},
		settings.Def{Key: "mandates.notice_hours", Group: g, Kind: settings.KindNumber, Unit: "hours", Default: "24", Min: 24, Max: 168,
			Label: "Pre-debit notice", Help: "UPI AutoPay rules need a notice before each debit."},
		settings.Def{Key: "mandates.max_debit_paise", Group: g, Kind: settings.KindNumber, Unit: "paise", Default: "1500000", Min: 100, Max: 100_000_000,
			Label: "Largest single AutoPay debit", Help: "1500000 paise = ₹15,000."},
	)
}

// SettleDue finishes delivered orders whose return windows have all closed and that have no open
// return: coins are earned under the admin's rule (the platform's liability is recorded), store staff
// earn nothing on their own store's orders, and the order becomes "settled".
func (s *Service) SettleDue(ctx context.Context) (int, error) {
	rows, err := s.Pool.Query(ctx, `SELECT o.id::text FROM orders o WHERE o.status IN ('delivered','rated') AND o.delivered_at +
		make_interval(hours => (SELECT coalesce(max(return_window_hours), 0) FROM order_items i WHERE i.order_id = o.id)::int) < now()
		AND NOT EXISTS (SELECT 1 FROM returns r WHERE r.order_id = o.id AND r.status NOT IN ('refunded','rejected','cancelled','accepted')) LIMIT 200`)
	if err != nil {
		return 0, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return 0, err
	}
	n := 0
	for _, id := range ids {
		if err := db.WithTx(ctx, s.Pool, func(tx pgx.Tx) error { return s.settleOne(ctx, tx, id) }); err == nil {
			n++
		}
	}
	return n, nil
}

// settleOne earns coins for one order and marks it settled.
func (s *Service) settleOne(ctx context.Context, tx pgx.Tx, id string) error {
	var userID, status string
	var items int64
	var deliveredAt time.Time
	var refunded, staff bool
	// Selling scrap earns no coins: the customer was paid, not paying.
	if err := tx.QueryRow(ctx, `SELECT user_id::text, status, CASE WHEN kind = 'scrap' THEN 0 ELSE item_total_paise END, delivered_at, payment_status IN ('refund_due','refunded'),
		EXISTS (SELECT 1 FROM partner_staff ps WHERE ps.store_id = orders.store_id AND ps.user_id = orders.user_id AND ps.is_active)
		FROM orders WHERE id::text = $1 FOR UPDATE`, id).Scan(&userID, &status, &items, &deliveredAt, &refunded, &staff); err != nil {
		return err
	}
	var earlier int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM orders WHERE user_id::text = $1 AND id::text <> $2 AND delivered_at IS NOT NULL AND delivered_at < $3
		AND date_trunc('month', delivered_at AT TIME ZONE 'Asia/Kolkata') = date_trunc('month', $3::timestamptz AT TIME ZONE 'Asia/Kolkata')`,
		userID, id, deliveredAt).Scan(&earlier); err != nil {
		return err
	}
	if amount := coins.EarnAmount(s.Settings, items, earlier == 0); amount > 0 && !refunded && !staff {
		err := coins.Earn(ctx, tx, s.Settings, userID, id, amount, time.Now())
		if err == nil {
			err = CoinsEarned(ctx, tx, id, amount)
		}
		if err != nil && err != coins.ErrAlready {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE orders SET status = 'settled', updated_at = now() WHERE id::text = $1`, id); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO order_events (order_id, from_status, to_status, actor_type) VALUES ($1, $2, 'settled', 'system')`, id, status)
	return err
}

// MandateRoutes lets a store owner set up, pause, resume or cancel an AutoPay mandate.
func (s *Service) MandateRoutes(mux *http.ServeMux, tokens *auth.Tokens) {
	p := tokens.Require([]string{auth.KindPartner})
	mux.Handle("GET /v1/partner/mandate", p(http.HandlerFunc(s.getMandate)))
	mux.Handle("POST /v1/partner/mandate", p(http.HandlerFunc(s.createMandate)))
	mux.Handle("POST /v1/partner/mandate/{action}", p(http.HandlerFunc(s.changeMandate)))
}

// Mandate is a store's AutoPay mandate as the partner app shows it.
type Mandate struct {
	Status        string    `json:"status"`
	Frequency     string    `json:"frequency"`
	MaxDebitPaise int64     `json:"max_debit_paise"`
	CreatedAt     time.Time `json:"created_at"`
}

// getMandate answers GET /v1/partner/mandate: the store's latest mandate ({"mandate": null} when it
// never had one), so the owner or a manager can see whether AutoPay is on.
func (s *Service) getMandate(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	if err := perms.RequireManage(p); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var m Mandate
	err := s.Pool.QueryRow(r.Context(), `SELECT status, frequency, max_debit_paise, created_at FROM mandates
		WHERE store_id::text = $1 ORDER BY created_at DESC LIMIT 1`, p.StoreID).Scan(&m.Status, &m.Frequency, &m.MaxDebitPaise, &m.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"mandate": nil, "available": s.autoPayAvailable()})
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"mandate": m, "available": s.autoPayAvailable()})
}

// autoPayAvailable is true when AutoPay can really take money. Only the fake provider exists today
// (tests and staging); the bank provider comes with the owner's bank, so in production AutoPay is
// off and stores keep their prepaid tokens topped up.
func (s *Service) autoPayAvailable() bool {
	return s.Settings.Text("mandates.provider") == "fake" && !s.Settings.IsProduction()
}

// createMandate starts an AutoPay mandate and switches the store to AutoPay settlement (owner only).
// Only the fake provider exists, so it is refused in production (autoPayAvailable).
func (s *Service) createMandate(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	if err := perms.RequireOwner(p, "set up AutoPay"); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var req struct {
		Frequency string `json:"frequency"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if req.Frequency != "daily" && req.Frequency != "weekly" {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_frequency", "Choose daily or weekly."))
		return
	}
	// Without a provider that can debit, a mandate would switch the store to AutoPay and never
	// collect anything, so it is refused.
	if !s.autoPayAvailable() {
		httpx.WriteError(w, r, httpx.Unprocessable("autopay_unavailable", "AutoPay is not available yet. Keep your prepaid tokens topped up."))
		return
	}
	status := "active"
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(r.Context(), `INSERT INTO mandates (store_id, status, frequency, max_debit_paise) VALUES ($1, $2, $3, $4)`,
			p.StoreID, status, req.Frequency, s.Settings.Int("mandates.max_debit_paise"))
		if db.IsUniqueViolation(err, "") {
			return httpx.Conflict("mandate_exists", "This store already has a mandate.")
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `UPDATE stores SET settlement_mode = 'mandate' WHERE id::text = $1`, p.StoreID); err != nil {
			return err
		}
		return partners.RefreshCanSell(r.Context(), tx, p.StoreID)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]string{"status": status})
}

// changeMandate pauses, resumes or cancels the store's mandate. A paused or cancelled mandate stops
// the store selling until a mandate is active again (5.16.2).
func (s *Service) changeMandate(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	if err := perms.RequireOwner(p, "change AutoPay"); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	next := map[string]string{"pause": "paused", "resume": "active", "cancel": "cancelled"}[r.PathValue("action")]
	if next == "" {
		httpx.WriteError(w, r, httpx.NotFound("No such action."))
		return
	}
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(r.Context(), `UPDATE mandates SET status = $2, updated_at = now() WHERE store_id::text = $1 AND status IN ('pending','active','paused')`, p.StoreID, next)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return httpx.NotFound("No mandate to change.")
		}
		return partners.RefreshCanSell(r.Context(), tx, p.StoreID)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// RunMandates sends pre-debit notices for stores' dues and, after the notice period, debits them
// (fake provider in tests; the bank provider is added with the owner's bank). Debits are recorded in
// the ledger and lower the store's dues.
func (s *Service) RunMandates(ctx context.Context) error {
	notice := strconv.FormatInt(s.Settings.Int("mandates.notice_hours")*3600, 10) + " seconds"
	_, err := s.Pool.Exec(ctx, `INSERT INTO mandate_debits (mandate_id, store_id, amount_paise, notice_sent_at, debit_after, reference)
		SELECT m.id, m.store_id, least(s.dues_paise, m.max_debit_paise), now(), now() + $1::interval, 'MD' || replace(gen_random_uuid()::text, '-', '')
		FROM mandates m JOIN stores s ON s.id = m.store_id WHERE m.status = 'active' AND s.dues_paise > 0
		AND NOT EXISTS (SELECT 1 FROM mandate_debits d WHERE d.mandate_id = m.id AND d.status = 'notified')`, notice)
	if err != nil || s.Settings.Text("mandates.provider") != "fake" || s.Settings.IsProduction() {
		return err
	}
	rows, err := s.Pool.Query(ctx, `SELECT d.id::text, d.store_id::text, d.amount_paise FROM mandate_debits d JOIN mandates m ON m.id = d.mandate_id
		WHERE d.status = 'notified' AND d.debit_after <= now() AND m.status = 'active' LIMIT 200`)
	if err != nil {
		return err
	}
	type debit struct {
		id, store string
		amount    int64
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (debit, error) {
		var d debit
		return d, row.Scan(&d.id, &d.store, &d.amount)
	})
	if err != nil {
		return err
	}
	for _, d := range list {
		err := db.WithTx(ctx, s.Pool, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, `UPDATE mandate_debits SET status = 'debited' WHERE id::text = $1 AND status = 'notified'`, d.id)
			if err != nil || tag.RowsAffected() == 0 {
				return err
			}
			if _, err := ledger.Post(ctx, tx, "", ledger.Entry{Account: ledger.Bank, AmountPaise: d.amount, Memo: "AutoPay debit"},
				ledger.Entry{Account: ledger.StoreDues(d.store), AmountPaise: -d.amount, Memo: "dues collected by AutoPay"}); err != nil {
				return err
			}
			return partners.RefreshCanSell(ctx, tx, d.store)
		})
		if err != nil {
			return err
		}
	}
	return nil
}
