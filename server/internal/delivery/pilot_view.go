package delivery

// The pilot app's live view of a job (S9): the road still to ride on the in-app map, and the return
// pickup legs the pilot has claimed.

import (
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/geo"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/pricing"
	"hyperlocall/internal/routing"
)

// jobRoute is the road from the pilot's last position to where the job goes next: the store (or the
// sender) before pickup, the customer after it, and the sender again on a parcel going back. The
// polyline (precision 5) comes only from our own road engine, never a paid maps call, so the app may
// ask every few seconds. GET /v1/pilot/jobs/{id}/route.
func (s *Service) jobRoute(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	pilotID := auth.MustPrincipal(r).ID
	list, err := s.loadJobs(ctx, pilotID, r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if len(list) == 0 {
		httpx.WriteError(w, r, httpx.NotFound("Order not found."))
		return
	}
	j := list[0]
	target, kind := j.Drop, "drop"
	if beforePickup(j.Status) || j.Status == "returning_to_sender" {
		target, kind = j.Store, "pickup"
	}
	out := map[string]any{"target": kind, "target_location": map[string]any{"lat": geo.Round(target.Lat, 5), "lng": geo.Round(target.Lng, 5)}}
	loc, _ := s.Tracking.Get(ctx, pilotID)
	if loc == nil {
		out["location_stale"] = true
		httpx.WriteJSON(w, http.StatusOK, out)
		return
	}
	here := geo.LatLng{Lat: loc.Lat, Lng: loc.Lng}
	out["location"] = map[string]any{"lat": geo.Round(loc.Lat, 5), "lng": geo.Round(loc.Lng, 5), "heading": int(loc.Heading), "updated_at": loc.At}
	var vehicle string
	var zoneID int64
	if err := s.Pool.QueryRow(ctx, `SELECT p.vehicle_class, coalesce(o.zone_id, 0) FROM pilots p JOIN orders o ON o.id::text = $2 WHERE p.user_id::text = $1`,
		pilotID, j.OrderID).Scan(&vehicle, &zoneID); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out["distance_m"] = geo.RoadDistanceM(here, target)
	if s.Roads != nil && s.Roads.Ready() {
		leg := s.Roads.Route(ctx, here, target, vehicle)
		if leg.Polyline != "" {
			out["route"] = leg.Polyline
		}
		if leg.DistanceM > 0 {
			out["distance_m"] = leg.DistanceM
		}
		out["eta_minutes"] = routing.ETA(ctx, s.Pool, zoneID, leg.DurationS, time.Now())
	} else if s.Pricing != nil {
		if cfg, _, err := s.Pricing.Current(ctx); err == nil {
			out["eta_minutes"] = pricing.TravelMinutes(cfg, vehicle, geo.RoadDistanceM(here, target))
		}
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// beforePickup tells whether an order is still waiting at the store.
func beforePickup(status string) bool {
	return status == "accepted" || status == "packing" || status == "ready"
}

// myReturn is a return pickup leg this pilot has claimed and not yet handed to the store.
type myReturn struct {
	ReturnID  string         `json:"return_id"`
	OrderCode string         `json:"order_code"`
	Status    string         `json:"status"` // approved (go to the customer) or picked_up (go to the store)
	Service   ServiceName    `json:"service"`
	StoreName string         `json:"store_name"`
	StoreAddr string         `json:"store_address"`
	Store     geo.LatLng     `json:"store_location"`
	Customer  geo.LatLng     `json:"pickup_location"`
	Address   map[string]any `json:"pickup_address"`
	Items     int            `json:"items"`
	PayPaise  int64          `json:"pay_paise"`
	// PaidBy is who pays the pilot directly: "customer" at pickup, "store" on the Return OTP.
	PaidBy string `json:"paid_by"`
	// DispatchTokens is always 0: return legs never use pilot tokens.
	DispatchTokens int64 `json:"dispatch_tokens_paise"`
}

// myReturns lists the return legs this pilot claimed: where to collect (the full address only now
// that the leg is theirs, never the customer's phone) and where to hand over. GET /v1/pilot/returns.
func (s *Service) myReturns(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Pool.Query(r.Context(), `SELECT rt.id::text, o.code, rt.status, sv.key, sv.name_en, sv.name_hi, sv.name_mr, st.name, st.address,
			ST_Y(st.location::geometry), ST_X(st.location::geometry), ST_Y(o.drop_location::geometry), ST_X(o.drop_location::geometry), o.address,
			(SELECT count(*) FROM return_items ri WHERE ri.return_id = rt.id)::int, rt.pilot_pay_paise, rt.pilot_payer
		FROM returns rt JOIN orders o ON o.id = rt.order_id JOIN stores st ON st.id = rt.store_id JOIN services sv ON sv.key = o.service_key
		WHERE rt.pilot_id::text = $1 AND rt.status IN ('approved','picked_up') ORDER BY rt.claimed_at`, auth.MustPrincipal(r).ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (myReturn, error) {
		var m myReturn
		var addr []byte
		err := row.Scan(&m.ReturnID, &m.OrderCode, &m.Status, &m.Service.Key, &m.Service.NameEN, &m.Service.NameHI, &m.Service.NameMR, &m.StoreName, &m.StoreAddr,
			&m.Store.Lat, &m.Store.Lng, &m.Customer.Lat, &m.Customer.Lng, &addr, &m.Items, &m.PayPaise, &m.PaidBy)
		m.Address = addressForPilot(addr)
		return m, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if list == nil {
		list = []myReturn{}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"returns": list})
}
