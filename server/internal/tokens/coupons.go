package tokens

// Fee coupons (DECISIONS T47): HyperLocall gives a store or a pilot a coupon that lowers its own fee
// (a pilot's dispatch fee, a store's commission and fees). A coupon is never money: it only lowers
// what is taken. Uses are counted when the fee is really taken (the delivery code), and a coupon
// with uses still "on hold" for open jobs cannot be picked beyond its limit.

import (
	"context"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
)

// pickCoupon finds the holder's best usable fee coupon for a fee and locks it. It returns the
// coupon id (nil when none) and the discount, which is never more than the fee. Uses already
// reserved by open pilot holds count against the coupon's limit, so two jobs accepted at the same
// moment cannot both use a coupon's last use.
func pickCoupon(ctx context.Context, tx pgx.Tx, holderKind, holderID string, feePaise int64) (*string, int64, error) {
	if feePaise <= 0 {
		return nil, 0, nil
	}
	rows, err := tx.Query(ctx, `SELECT c.id::text, c.kind, c.value_bp, c.value_paise
		FROM fee_coupons c
		WHERE c.holder_kind = $1 AND c.holder_id::text = $2 AND c.status = 'active' AND c.valid_until > now()
		  AND c.used + (SELECT count(*) FROM token_holds h WHERE h.coupon_id = c.id AND h.status = 'held') < c.max_uses
		ORDER BY c.valid_until, c.id
		FOR UPDATE OF c`, holderKind, holderID)
	if err != nil {
		return nil, 0, err
	}
	type coupon struct {
		ID         string
		Kind       string
		ValueBP    int
		ValuePaise int64
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[coupon])
	if err != nil {
		return nil, 0, err
	}
	// The coupon giving the largest discount wins; ties go to the one that expires first.
	var best *string
	var bestOff int64
	for i := range list {
		off := list[i].ValuePaise
		if list[i].Kind == "percent" {
			off = feePaise * int64(list[i].ValueBP) / 10_000
		}
		off = min(off, feePaise)
		if off > bestOff {
			best, bestOff = &list[i].ID, off
		}
	}
	return best, bestOff, nil
}

// useCoupon counts one use of a coupon. The database refuses more uses than the limit.
func useCoupon(ctx context.Context, tx pgx.Tx, couponID string) error {
	_, err := tx.Exec(ctx, `UPDATE fee_coupons SET used = used + 1 WHERE id::text = $1`, couponID)
	return err
}

// StoreFeeDiscount applies a store's best fee coupon to HyperLocall's fee on one delivered order
// (commission, fixed fee and platform fees, without GST) and counts the use. It returns the
// discount (0 when the store has no usable coupon). The caller posts it to the ledger.
func StoreFeeDiscount(ctx context.Context, tx pgx.Tx, storeID string, feePaise int64) (int64, error) {
	id, off, err := pickCoupon(ctx, tx, KindStore, storeID, feePaise)
	if err != nil || id == nil || off <= 0 {
		return 0, err
	}
	return off, useCoupon(ctx, tx, *id)
}

// ---------------------------------------------------------------- admin endpoints

// CouponAdmin serves the admin endpoints for fee coupons.
type CouponAdmin struct {
	// Pool is the database.
	Pool *pgxpool.Pool
	// Tokens checks sign-in.
	Tokens *auth.Tokens
	// TrustProxy says whether to read the client address from proxy headers (for the audit log).
	TrustProxy bool
}

// Routes registers the fee coupon endpoints (finance; the owner may call every admin route).
func (a *CouponAdmin) Routes(mux *http.ServeMux) {
	finance := a.Tokens.Require([]string{auth.KindAdmin}, auth.RoleFinance)
	mux.Handle("GET /v1/admin/fee-coupons", finance(http.HandlerFunc(a.list)))
	mux.Handle("POST /v1/admin/fee-coupons", finance(http.HandlerFunc(a.create)))
	mux.Handle("POST /v1/admin/fee-coupons/{id}/cancel", finance(http.HandlerFunc(a.cancel)))
}

// feeCoupon is a coupon as the console sees it.
type feeCoupon struct {
	ID         string    `json:"id"`
	HolderKind string    `json:"holder_kind"`
	HolderID   string    `json:"holder_id"`
	Kind       string    `json:"kind"`
	ValueBP    int       `json:"value_bp"`
	ValuePaise int64     `json:"value_paise"`
	MaxUses    int       `json:"max_uses"`
	Used       int       `json:"used"`
	ValidUntil time.Time `json:"valid_until"`
	Note       string    `json:"note"`
	Status     string    `json:"status"`
}

// list returns the newest 200 coupons, optionally for one holder (?holder_id=).
func (a *CouponAdmin) list(w http.ResponseWriter, r *http.Request) {
	rows, err := a.Pool.Query(r.Context(), `SELECT id::text, holder_kind, holder_id::text, kind, value_bp, value_paise, max_uses, used, valid_until, note, status
		FROM fee_coupons WHERE ($1 = '' OR holder_id::text = $1) ORDER BY created_at DESC LIMIT 200`, r.URL.Query().Get("holder_id"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[feeCoupon])
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"coupons": list})
}

// create gives a coupon to one store or pilot. Body: {"holder_kind":"pilot","holder_id":"…",
// "kind":"percent","value_bp":5000,"max_uses":20,"valid_days":30,"note":"welcome"}.
func (a *CouponAdmin) create(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var req struct {
		HolderKind string `json:"holder_kind"`
		HolderID   string `json:"holder_id"`
		Kind       string `json:"kind"`
		ValueBP    int    `json:"value_bp"`
		ValuePaise int64  `json:"value_paise"`
		MaxUses    int    `json:"max_uses"`
		ValidDays  int    `json:"valid_days"`
		Note       string `json:"note"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	switch {
	case req.HolderKind != KindStore && req.HolderKind != KindPilot:
		httpx.WriteError(w, r, httpx.Unprocessable("bad_holder", "A coupon is for a store or a pilot."))
		return
	case req.Kind == "percent" && (req.ValueBP < 1 || req.ValueBP > 10_000 || req.ValuePaise != 0):
		httpx.WriteError(w, r, httpx.Unprocessable("bad_value", "A percent coupon needs value_bp from 1 to 10000."))
		return
	case req.Kind == "flat" && (req.ValuePaise < 1 || req.ValuePaise > 10_000_000 || req.ValueBP != 0):
		httpx.WriteError(w, r, httpx.Unprocessable("bad_value", "A flat coupon needs value_paise from 1 to 10000000."))
		return
	case req.Kind != "percent" && req.Kind != "flat":
		httpx.WriteError(w, r, httpx.Unprocessable("bad_kind", "Kind is percent or flat."))
		return
	case req.MaxUses < 1 || req.MaxUses > 100_000 || req.ValidDays < 1 || req.ValidDays > 366 || len(req.Note) > 200:
		httpx.WriteError(w, r, httpx.Unprocessable("bad_limits", "Uses 1–100000, valid for 1–366 days, note up to 200 characters."))
		return
	}
	var id string
	err := db.WithTx(r.Context(), a.Pool, func(tx pgx.Tx) error {
		// The holder must exist: a coupon for an unknown id would sit unused forever.
		var exists bool
		q := `SELECT EXISTS (SELECT 1 FROM stores WHERE id::text = $1)`
		if req.HolderKind == KindPilot {
			q = `SELECT EXISTS (SELECT 1 FROM pilots WHERE user_id::text = $1)`
		}
		if err := tx.QueryRow(r.Context(), q, req.HolderID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return httpx.NotFound("Store or pilot not found.")
		}
		if err := tx.QueryRow(r.Context(), `INSERT INTO fee_coupons (holder_kind, holder_id, kind, value_bp, value_paise, max_uses, valid_until, note, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, now() + make_interval(days => $7), $8, $9) RETURNING id::text`,
			req.HolderKind, req.HolderID, req.Kind, req.ValueBP, req.ValuePaise, req.MaxUses, req.ValidDays, req.Note, p.ID).Scan(&id); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: httpx.ClientIP(r, a.TrustProxy), Action: "create",
			Entity: "fee_coupon", EntityID: id, After: req})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]string{"id": id})
}

// cancel stops a coupon. Uses already reserved by open jobs still apply to those jobs.
func (a *CouponAdmin) cancel(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	err := db.WithTx(r.Context(), a.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(r.Context(), `UPDATE fee_coupons SET status = 'cancelled' WHERE id::text = $1 AND status = 'active'`, r.PathValue("id"))
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return httpx.NotFound("Active coupon not found.")
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: httpx.ClientIP(r, a.TrustProxy), Action: "cancel",
			Entity: "fee_coupon", EntityID: r.PathValue("id")})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
