package pricecfg

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/perms"
	"hyperlocall/internal/pricing"
)

// Terms holds each store's and each pilot's own pricing and commission: admins set them on the
// store's or pilot's page; the partner and pilot apps show their own, read-only. Whatever a store or
// pilot has no own value for comes from the published pricing (the platform defaults).
type Terms struct {
	Pool       *pgxpool.Pool
	Store      *Store
	TrustProxy bool
}

// Routes registers the terms endpoints.
func (t *Terms) Routes(mux *http.ServeMux, tokens *auth.Tokens) {
	read := perms.AdminRoute(tokens, perms.AdminReadOnly)
	mux.Handle("GET /v1/admin/stores/{id}/terms", read(http.HandlerFunc(t.adminStore)))
	mux.Handle("PUT /v1/admin/stores/{id}/terms", perms.AdminRoute(tokens, perms.AdminStoreTerms)(http.HandlerFunc(t.adminSetStore)))
	mux.Handle("GET /v1/admin/pilots/{id}/terms", read(http.HandlerFunc(t.adminPilot)))
	mux.Handle("PUT /v1/admin/pilots/{id}/token-fee", perms.AdminRoute(tokens, perms.AdminPilotPay)(http.HandlerFunc(t.adminSetPilotFee)))
	mux.Handle("GET /v1/partner/terms", tokens.Require([]string{auth.KindPartner})(http.HandlerFunc(t.partnerTerms)))
	mux.Handle("GET /v1/pilot/terms", tokens.Require([]string{auth.KindPilot})(http.HandlerFunc(t.pilotTerms)))
}

// storeTermsView is a store's own terms and what its orders are charged.
type storeTermsView struct {
	StoreID string `json:"store_id"`
	// Terms are the store's own values (null = none); TokenFee its own token fee bands (null = none).
	Terms    *pricing.StoreTerms  `json:"terms"`
	TokenFee []pricing.ValueSlab  `json:"token_fee"`
	Charges  pricing.StoreCharges `json:"charges"`
	// Defaults are the charges with no own terms at all (what "use default" goes back to).
	Defaults pricing.StoreCharges `json:"defaults"`
	// PricingVersion is the published pricing the defaults come from.
	PricingVersion int64 `json:"pricing_version"`
}

// storeRow is what the terms pages read about a store.
type storeRow struct {
	id, cityID, zoneID, service string
	terms                       *pricing.StoreTerms
	tokenFee                    []pricing.ValueSlab
}

// loadStoreRow reads a store's place, single service and own terms.
func loadStoreRow(ctx context.Context, q db.Querier, storeID string, lock bool) (storeRow, error) {
	var s storeRow
	sql := `SELECT st.id::text, COALESCE(st.city_id::text, ''), COALESCE(st.zone_id::text, ''),
		COALESCE((SELECT CASE WHEN count(*) = 1 THEN min(ss.service_key) END FROM store_services ss WHERE ss.store_id = st.id), ''),
		st.terms, st.fee_slabs FROM stores st WHERE st.id::text = $1`
	if lock {
		sql += ` FOR UPDATE OF st`
	}
	err := q.QueryRow(ctx, sql, storeID).Scan(&s.id, &s.cityID, &s.zoneID, &s.service, &s.terms, &s.tokenFee)
	if db.IsNoRows(err) {
		return s, httpx.NotFound("Store not found.")
	}
	return s, err
}

// storeView builds the store's terms page from the published pricing.
func (t *Terms) storeView(ctx context.Context, s storeRow) (storeTermsView, error) {
	cfg, version, err := t.Store.Current(ctx)
	if err != nil {
		return storeTermsView{}, err
	}
	info := pricing.StoreInfo{ID: s.id, CityID: s.cityID, ZoneID: s.zoneID, Service: s.service}
	return storeTermsView{StoreID: s.id, Terms: s.terms, TokenFee: s.tokenFee, PricingVersion: version,
		Charges:  pricing.StoreChargesFor(cfg, info.WithTerms(s.terms), s.tokenFee),
		Defaults: pricing.StoreChargesFor(cfg, info, nil)}, nil
}

// adminStore shows one store's own terms and what its orders are charged.
func (t *Terms) adminStore(w http.ResponseWriter, r *http.Request) {
	s, err := loadStoreRow(r.Context(), t.Pool, r.PathValue("id"), false)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	v, err := t.storeView(r.Context(), s)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

// storeTermsRequest is the body of PUT /v1/admin/stores/{id}/terms. A field left out (null) uses the
// published pricing; terms null and token_fee null (or empty) clear the store's own terms.
type storeTermsRequest struct {
	Terms    *pricing.StoreTerms `json:"terms"`
	TokenFee []pricing.ValueSlab `json:"token_fee"`
	Reason   string              `json:"reason"`
}

// adminSetStore sets or clears one store's own commission and customer charges. Carts priced from
// now on use them; orders already placed keep their bill.
func (t *Terms) adminSetStore(w http.ResponseWriter, r *http.Request) {
	var req storeTermsRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := req.Terms.Validate(); err != nil {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_terms", err.Error()))
		return
	}
	if err := pricing.ValidateValueSlabs(req.TokenFee); err != nil {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_token_fee", err.Error()))
		return
	}
	reason := strings.TrimSpace(req.Reason)
	if len(reason) < 3 || len(reason) > 300 {
		httpx.WriteError(w, r, httpx.Unprocessable("reason_required", "Write the reason (3 to 300 characters)."))
		return
	}
	terms, err := jsonOrNil(req.Terms, req.Terms.Empty())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	fee, err := jsonOrNil(req.TokenFee, len(req.TokenFee) == 0)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	a := auth.MustPrincipal(r)
	var after storeRow
	err = db.WithTx(r.Context(), t.Pool, func(tx pgx.Tx) error {
		before, err := loadStoreRow(r.Context(), tx, r.PathValue("id"), true)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `UPDATE stores SET terms = $2::jsonb, fee_slabs = $3::jsonb WHERE id::text = $1`, before.id, terms, fee); err != nil {
			return err
		}
		if after, err = loadStoreRow(r.Context(), tx, before.id, false); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, t.TrustProxy), Action: "set_store_terms", Entity: "store",
			EntityID: before.id, Before: map[string]any{"terms": before.terms, "token_fee": before.tokenFee},
			After: map[string]any{"terms": after.terms, "token_fee": after.tokenFee}, Details: map[string]string{"reason": reason}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	v, err := t.storeView(r.Context(), after)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

// partnerTerms shows the signed-in store its own commission and charges (read-only: only an admin
// changes them).
func (t *Terms) partnerTerms(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	if p.StoreID == "" {
		httpx.WriteError(w, r, httpx.Forbidden("Pick a store first."))
		return
	}
	s, err := loadStoreRow(r.Context(), t.Pool, p.StoreID, false)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	v, err := t.storeView(r.Context(), s)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"store_id": v.StoreID, "charges": v.Charges, "pricing_version": v.PricingVersion})
}

// pilotTermsView is a pilot's own terms and what the pilot earns and pays.
type pilotTermsView struct {
	PilotID string `json:"pilot_id"`
	// PayTerms and TokenFee are the pilot's own values (null = the vehicle's).
	PayTerms *pricing.PilotTerms  `json:"pay_terms"`
	TokenFee *pricing.DistanceFee `json:"token_fee"`
	Charges  pricing.PilotCharges `json:"charges"`
	Defaults pricing.PilotCharges `json:"defaults"`
	// PricingVersion is the published pricing the defaults come from.
	PricingVersion int64 `json:"pricing_version"`
}

// pilotRow is what the terms pages read about a pilot.
type pilotRow struct {
	id, vehicle string
	pay         *pricing.PilotTerms
	fee         *pricing.DistanceFee
}

// loadPilotRow reads a pilot's vehicle and own terms.
func loadPilotRow(ctx context.Context, q db.Querier, pilotID string, lock bool) (pilotRow, error) {
	var p pilotRow
	sql := `SELECT user_id::text, vehicle_class, pay_terms, token_fee FROM pilots WHERE user_id::text = $1`
	if lock {
		sql += ` FOR UPDATE`
	}
	err := q.QueryRow(ctx, sql, pilotID).Scan(&p.id, &p.vehicle, &p.pay, &p.fee)
	if db.IsNoRows(err) {
		return p, httpx.NotFound("Pilot not found.")
	}
	if p.vehicle == "" {
		p.vehicle = "bike"
	}
	return p, err
}

// pilotView builds the pilot's terms page from the published pricing.
func (t *Terms) pilotView(ctx context.Context, p pilotRow) (pilotTermsView, error) {
	cfg, version, err := t.Store.Current(ctx)
	if err != nil {
		return pilotTermsView{}, err
	}
	return pilotTermsView{PilotID: p.id, PayTerms: p.pay, TokenFee: p.fee, PricingVersion: version,
		Charges:  pricing.PilotChargesFor(cfg, p.vehicle, p.pay, p.fee),
		Defaults: pricing.PilotChargesFor(cfg, p.vehicle, nil, nil)}, nil
}

// adminPilot shows one pilot's own pay and token fee and what the pilot earns and pays.
func (t *Terms) adminPilot(w http.ResponseWriter, r *http.Request) {
	p, err := loadPilotRow(r.Context(), t.Pool, r.PathValue("id"), false)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	v, err := t.pilotView(r.Context(), p)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

// pilotFeeRequest is the body of PUT /v1/admin/pilots/{id}/token-fee: the pilot's own token fee by
// distance; null (or no bands) clears it, so the vehicle's published fee applies.
type pilotFeeRequest struct {
	TokenFee *pricing.DistanceFee `json:"token_fee"`
	Reason   string               `json:"reason"`
}

// adminSetPilotFee sets or clears one pilot's own token fee. Jobs taken from now on use it; tokens
// already on hold keep their amount.
func (t *Terms) adminSetPilotFee(w http.ResponseWriter, r *http.Request) {
	var req pilotFeeRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	clear := req.TokenFee == nil || len(req.TokenFee.Slabs) == 0
	if !clear {
		if err := pricing.ValidateDistanceFee(*req.TokenFee); err != nil {
			httpx.WriteError(w, r, httpx.Unprocessable("bad_token_fee", err.Error()))
			return
		}
	}
	reason := strings.TrimSpace(req.Reason)
	if len(reason) < 3 || len(reason) > 300 {
		httpx.WriteError(w, r, httpx.Unprocessable("reason_required", "Write the reason (3 to 300 characters)."))
		return
	}
	fee, err := jsonOrNil(req.TokenFee, clear)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	a := auth.MustPrincipal(r)
	var after pilotRow
	err = db.WithTx(r.Context(), t.Pool, func(tx pgx.Tx) error {
		before, err := loadPilotRow(r.Context(), tx, r.PathValue("id"), true)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `UPDATE pilots SET token_fee = $2::jsonb WHERE user_id::text = $1`, before.id, fee); err != nil {
			return err
		}
		if after, err = loadPilotRow(r.Context(), tx, before.id, false); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, t.TrustProxy), Action: "set_token_fee", Entity: "pilot",
			EntityID: before.id, Before: map[string]any{"token_fee": before.fee}, After: map[string]any{"token_fee": after.fee},
			Details: map[string]string{"reason": reason}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	v, err := t.pilotView(r.Context(), after)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

// pilotTerms shows the signed-in pilot their own pay and token fee (read-only).
func (t *Terms) pilotTerms(w http.ResponseWriter, r *http.Request) {
	p, err := loadPilotRow(r.Context(), t.Pool, auth.MustPrincipal(r).ID, false)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	v, err := t.pilotView(r.Context(), p)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"pilot_id": v.PilotID, "charges": v.Charges, "pricing_version": v.PricingVersion})
}

// jsonOrNil is v as JSON text for a jsonb column, or nil (SQL NULL) when empty is true.
func jsonOrNil(v any, empty bool) (any, error) {
	if empty {
		return nil, nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("encode terms: %w", err)
	}
	return string(b), nil
}
