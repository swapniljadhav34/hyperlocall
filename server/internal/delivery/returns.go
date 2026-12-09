package delivery

// Return pickup legs: a pilot claims an approved return, collects it with the customer's code and
// hands it over at the store with the store's Return OTP. Pay is direct (never through HyperLocall):
// the customer pays at pickup for their own choice, the store pays on the Return OTP for its fault.
// A return leg never holds or uses pilot dispatch tokens.

import (
	"net/http"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/httpx"
)

// returnLeg is one return pickup waiting for a pilot.
type returnLeg struct {
	ReturnID   string `json:"return_id"`
	StoreName  string `json:"store_name"`
	PickupArea string `json:"pickup_area"`
	DistanceM  int    `json:"distance_m"`
	PayPaise   int64  `json:"pay_paise"`
	// PaidBy says who pays the pilot directly: "customer" at pickup or "store" on the Return OTP.
	PaidBy string `json:"paid_by"`
	// DispatchTokens is always 0: return legs cost the pilot no tokens.
	DispatchTokens int64 `json:"dispatch_tokens_paise"`
}

// availableReturns lists approved returns nobody has claimed, within 8 km of ?lat=&lng=. Returns of a
// service this pilot may not take (a testing service limited to other pilots) never show.
func (s *Service) availableReturns(w http.ResponseWriter, r *http.Request) {
	lat, ok1 := httpx.QueryFloat(r, "lat")
	lng, ok2 := httpx.QueryFloat(r, "lng")
	if !ok1 || !ok2 || lat < -90 || lat > 90 || lng < -180 || lng > 180 {
		httpx.WriteError(w, r, httpx.BadRequest("location_required", "Send lat and lng."))
		return
	}
	p := auth.MustPrincipal(r)
	rows, err := s.Pool.Query(r.Context(), `SELECT rt.id::text, st.name, coalesce(o.address->>'area', o.address->>'locality', ''),
		round(ST_Distance(o.drop_location, ST_SetSRID(ST_MakePoint($2, $1), 4326)::geography))::int, rt.pilot_pay_paise, rt.pilot_payer
		FROM returns rt JOIN orders o ON o.id = rt.order_id JOIN stores st ON st.id = rt.store_id JOIN services sv ON sv.key = o.service_key
		JOIN pilots pl ON pl.user_id::text = $3 AND pl.onboarding = 'approved'
		WHERE rt.status = 'approved' AND rt.pilot_id IS NULL
		  AND (sv.status <> 'testing' OR cardinality(sv.test_pilot_ids) = 0 OR pl.user_id = ANY(sv.test_pilot_ids)) AND sv.status <> 'off'
		  AND ST_DWithin(o.drop_location, ST_SetSRID(ST_MakePoint($2, $1), 4326)::geography, 8000)
		ORDER BY 4 LIMIT 20`, lat, lng, p.ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (returnLeg, error) {
		var l returnLeg
		return l, row.Scan(&l.ReturnID, &l.StoreName, &l.PickupArea, &l.DistanceM, &l.PayPaise, &l.PaidBy)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if list == nil {
		list = []returnLeg{}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"returns": list})
}

// approvedPilot refuses pilots who have not finished onboarding.
func approvedPilot(r *http.Request, tx pgx.Tx, pilotID string) error {
	var approved bool
	if err := tx.QueryRow(r.Context(), `SELECT onboarding = 'approved' FROM pilots WHERE user_id::text = $1`, pilotID).Scan(&approved); err != nil || !approved {
		return httpx.Forbidden("Only approved pilots can collect returns.")
	}
	return nil
}

// claimReturn takes a return's pickup leg for this pilot.
func (s *Service) claimReturn(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	err := s.withCode(r.Context(), func(tx pgx.Tx) error {
		if err := approvedPilot(r, tx, p.ID); err != nil {
			return err
		}
		return s.Orders.ClaimReturn(r.Context(), tx, p.ID, r.PathValue("id"))
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handOverReturn hands a return to its store with the store's Return OTP. Body: {"code":"1234"}.
func (s *Service) handOverReturn(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code string `json:"code"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	p := auth.MustPrincipal(r)
	if err := s.withCode(r.Context(), func(tx pgx.Tx) error {
		return s.Orders.HandOverReturn(r.Context(), tx, p.ID, r.PathValue("id"), req.Code)
	}); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// rtoStart turns a parcel back to its sender: POST /v1/pilot/jobs/{id}/rto with
// {"reason":"receiver_unreachable|receiver_refused|address_wrong"}.
func (s *Service) rtoStart(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Reason string `json:"reason"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if s.Logistics == nil {
		httpx.WriteError(w, r, httpx.NotFound("Order not found."))
		return
	}
	p := auth.MustPrincipal(r)
	if err := s.withCode(r.Context(), func(tx pgx.Tx) error {
		return s.Logistics.StartRTO(r.Context(), tx, p.ID, r.PathValue("id"), req.Reason)
	}); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// rtoDone hands the parcel back to the sender with the sender's RTO code: {"code":"1234"}.
func (s *Service) rtoDone(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code string `json:"code"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if s.Logistics == nil {
		httpx.WriteError(w, r, httpx.NotFound("Order not found."))
		return
	}
	p := auth.MustPrincipal(r)
	if err := s.withCode(r.Context(), func(tx pgx.Tx) error {
		return s.Logistics.FinishRTO(r.Context(), tx, p.ID, r.PathValue("id"), req.Code)
	}); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
