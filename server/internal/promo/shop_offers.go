package promo

// The partner app's own offers that cost the shop money: joining a HyperLocall coupon the shop pays
// (part of), and the shop's own free delivery. Turning either on needs the owner's code (consent).

import (
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/perms"
)

// ShopCoupon is a coupon a shop may join: what it gives the customer and what share the shop pays.
type ShopCoupon struct {
	ID               string    `json:"id"`
	Code             string    `json:"code"`
	Title            string    `json:"title"`
	Kind             string    `json:"kind"`
	ValueBP          int       `json:"value_bp"`
	ValuePaise       int64     `json:"value_paise"`
	MaxDiscountPaise int64     `json:"max_discount_paise"`
	MinCartPaise     int64     `json:"min_cart_paise"`
	ShopShareBP      int       `json:"shop_share_bp"` // 10000 = the shop pays all of it
	EndsAt           time.Time `json:"ends_at"`
	Joined           bool      `json:"joined"`
}

// shopRoutes registers the partner endpoints of this file.
func (a *Admin) shopRoutes(mux *http.ServeMux) {
	partner := a.Tokens.Require([]string{auth.KindPartner})
	mux.Handle("GET /v1/partner/coupons", partner(http.HandlerFunc(a.shopCoupons)))
	mux.Handle("POST /v1/partner/coupons/{id}/join", partner(http.HandlerFunc(a.joinCoupon)))
	mux.Handle("DELETE /v1/partner/coupons/{id}/join", partner(http.HandlerFunc(a.joinCoupon)))
	mux.Handle("GET /v1/partner/free-delivery", partner(http.HandlerFunc(a.getFreeDelivery)))
	mux.Handle("PUT /v1/partner/free-delivery", partner(http.HandlerFunc(a.setFreeDelivery)))
}

// shopCoupons lists the running coupons the shop pays (part of), and whether the shop joined each.
func (a *Admin) shopCoupons(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	rows, err := a.Pool.Query(r.Context(), `SELECT c.id::text, c.code, c.title, c.kind, c.value_bp, c.value_paise, c.max_discount_paise, c.min_cart_paise,
		10000 - c.platform_share_bp, c.ends_at, EXISTS (SELECT 1 FROM coupon_stores j WHERE j.coupon_id = c.id AND j.store_id::text = $1)
		FROM coupons c WHERE c.is_active AND c.ends_at > now() AND c.platform_share_bp < 10000 ORDER BY c.ends_at LIMIT 100`, p.StoreID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (ShopCoupon, error) {
		var c ShopCoupon
		return c, row.Scan(&c.ID, &c.Code, &c.Title, &c.Kind, &c.ValueBP, &c.ValuePaise, &c.MaxDiscountPaise, &c.MinCartPaise, &c.ShopShareBP, &c.EndsAt, &c.Joined)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"coupons": list})
}

// joinCoupon joins (POST, owner's code needed) or leaves (DELETE) a coupon the shop pays for.
func (a *Admin) joinCoupon(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	id := r.PathValue("id")
	join := r.Method == http.MethodPost
	err := db.WithTx(r.Context(), a.Pool, func(tx pgx.Tx) error {
		if err := perms.Require(r.Context(), tx, p, perms.RunOffers); err != nil {
			return err
		}
		var ok bool
		if err := tx.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM coupons WHERE id::text = $1 AND is_active AND ends_at > now() AND platform_share_bp < 10000)`,
			id).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return httpx.NotFound("No such offer to join.")
		}
		if !join {
			_, err := tx.Exec(r.Context(), `DELETE FROM coupon_stores WHERE coupon_id::text = $1 AND store_id::text = $2`, id, p.StoreID)
			return err
		}
		// Joining costs the shop money on every order that uses the coupon: the owner approves it.
		if err := perms.RequireOwnerConsent(r.Context(), tx, p, perms.ConsentCouponOptIn, id, r.Header.Get(perms.ConsentHeader)); err != nil {
			return err
		}
		_, err := tx.Exec(r.Context(), `INSERT INTO coupon_stores (coupon_id, store_id) VALUES ($1::uuid, $2::uuid) ON CONFLICT DO NOTHING`, id, p.StoreID)
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// getFreeDelivery answers the shop's own free delivery: {"above_paise": 0} when off.
func (a *Admin) getFreeDelivery(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var above int64
	if err := a.Pool.QueryRow(r.Context(), `SELECT free_delivery_above_paise FROM stores WHERE id::text = $1`, p.StoreID).Scan(&above); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"above_paise": above})
}

// setFreeDelivery sets the shop's own free delivery. Body: {"above_paise": 49900}; 0 turns it off.
// At or above that item total the customer pays no delivery fee and the shop pays the pilot at
// pickup, so turning it on or changing it needs the owner's code; turning it off does not.
func (a *Admin) setFreeDelivery(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var req struct {
		AbovePaise int64 `json:"above_paise"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if req.AbovePaise < 0 || req.AbovePaise > 10_000_000 {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_amount", "Choose an amount up to ₹1,00,000, or 0 to turn it off."))
		return
	}
	err := db.WithTx(r.Context(), a.Pool, func(tx pgx.Tx) error {
		if err := perms.Require(r.Context(), tx, p, perms.RunOffers); err != nil {
			return err
		}
		if req.AbovePaise > 0 {
			if err := perms.RequireOwnerConsent(r.Context(), tx, p, perms.ConsentFreeDelivery, "", r.Header.Get(perms.ConsentHeader)); err != nil {
				return err
			}
		}
		_, err := tx.Exec(r.Context(), `UPDATE stores SET free_delivery_above_paise = $2 WHERE id::text = $1`, p.StoreID, req.AbovePaise)
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
