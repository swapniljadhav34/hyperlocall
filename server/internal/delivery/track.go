package delivery

import (
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/geo"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/pricing"
	"hyperlocall/internal/routing"
)

// track is the customer's live view of an order: status, who is coming (first name, vehicle, pro
// badge), the seal number for high-value goods, the drop and pickup points for the map, and the
// pilot's position and remaining road (an OSRM polyline, precision 5) only from pickup to delivery.
// Before pickup only an estimate is given. The pilot's phone is never shown.
func (s *Service) track(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var status, tier string
	var pilotID *string
	var seal string
	var drop, store geo.LatLng
	var zoneID int64
	err := s.Pool.QueryRow(ctx, `SELECT o.status, o.tier, o.pilot_id::text, o.seal_number, coalesce(o.zone_id, 0), ST_Y(o.drop_location::geometry), ST_X(o.drop_location::geometry),
		ST_Y(coalesce(o.pickup_location, s.location)::geometry), ST_X(coalesce(o.pickup_location, s.location)::geometry)
		FROM orders o LEFT JOIN stores s ON s.id = o.store_id WHERE o.id::text = $1 AND o.user_id::text = $2`, r.PathValue("id"), auth.MustPrincipal(r).ID).
		Scan(&status, &tier, &pilotID, &seal, &zoneID, &drop.Lat, &drop.Lng, &store.Lat, &store.Lng)
	if db.IsNoRows(err) {
		httpx.WriteError(w, r, httpx.NotFound("Order not found."))
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out := map[string]any{"status": status, "tier": tier,
		"drop":   map[string]any{"lat": geo.Round(drop.Lat, 5), "lng": geo.Round(drop.Lng, 5)},
		"pickup": map[string]any{"lat": geo.Round(store.Lat, 5), "lng": geo.Round(store.Lng, 5)}}
	if seal != "" {
		out["seal_number"] = seal
	}
	if pilotID == nil {
		httpx.WriteJSON(w, http.StatusOK, out)
		return
	}
	var name, vehicle, ptier string
	if err := s.Pool.QueryRow(ctx, `SELECT split_part(name, ' ', 1), vehicle_class, tier FROM pilots WHERE user_id::text = $1`, *pilotID).Scan(&name, &vehicle, &ptier); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out["pilot"] = map[string]any{"first_name": name, "vehicle": vehicle, "pro": ptier == "pro"}
	loc, _ := s.Tracking.Get(ctx, *pilotID)
	if loc == nil {
		out["location_stale"] = true
		httpx.WriteJSON(w, http.StatusOK, out)
		return
	}
	here := geo.LatLng{Lat: loc.Lat, Lng: loc.Lng}
	remaining := geo.RoadDistanceM(here, drop)
	switch status {
	case "picked_up", "arriving":
		out["location"] = map[string]any{"lat": geo.Round(loc.Lat, 5), "lng": geo.Round(loc.Lng, 5), "heading": int(loc.Heading), "updated_at": loc.At}
	case "accepted", "packing", "ready":
		remaining = geo.RoadDistanceM(here, store) + geo.RoadDistanceM(store, drop)
	default:
		httpx.WriteJSON(w, http.StatusOK, out)
		return
	}
	// A live estimate from the road left, never a fixed promise: the road engine's riding time
	// corrected by what real trips in this zone at this hour took.
	if s.Roads.Ready() {
		target := drop
		if status != "picked_up" && status != "arriving" {
			target = store
		}
		leg := s.Roads.Route(ctx, here, target, vehicle)
		if status != "picked_up" && status != "arriving" {
			leg.DurationS += s.Roads.Route(ctx, store, drop, vehicle).DurationS
		} else if leg.Polyline != "" {
			out["route"] = leg.Polyline // the road still to ride, drawn on the customer's map
		}
		out["eta_minutes"] = routing.ETA(ctx, s.Pool, zoneID, leg.DurationS, time.Now())
	} else if cfg, _, err := s.Pricing.Current(ctx); err == nil {
		out["eta_minutes"] = pricing.TravelMinutes(cfg, vehicle, remaining)
	}
	out["last_updated"] = loc.At
	httpx.WriteJSON(w, http.StatusOK, out)
}

// adminLivePilots is the console's live board: pilots on duty with their last position, tier,
// vehicle and how many orders they carry.
func (s *Service) adminLivePilots(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Pool.Query(r.Context(), `SELECT p.user_id::text, p.name, p.status, p.tier, p.vehicle_class, p.home_zone_id,
			(SELECT count(*) FROM orders o WHERE o.pilot_id = p.user_id AND o.status IN ('accepted','packing','ready','picked_up','arriving'))
		FROM pilots p WHERE p.status <> 'offline' AND p.onboarding = 'approved' ORDER BY p.name LIMIT 2000`)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	type pilot struct {
		ID      string         `json:"id"`
		Name    string         `json:"name"`
		Status  string         `json:"status"`
		Tier    string         `json:"tier"`
		Vehicle string         `json:"vehicle"`
		ZoneID  *int64         `json:"zone_id"`
		Orders  int            `json:"orders"`
		At      map[string]any `json:"location,omitempty"`
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (pilot, error) {
		var p pilot
		return p, row.Scan(&p.ID, &p.Name, &p.Status, &p.Tier, &p.Vehicle, &p.ZoneID, &p.Orders)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	for i := range list {
		if loc, _ := s.Tracking.Get(r.Context(), list[i].ID); loc != nil {
			list[i].At = map[string]any{"lat": geo.Round(loc.Lat, 5), "lng": geo.Round(loc.Lng, 5), "updated_at": loc.At}
		}
	}
	if list == nil {
		list = []pilot{}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"pilots": list})
}

// adminFlags lists a pilot's safety warnings (the last 90 days).
func (s *Service) adminFlags(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Pool.Query(r.Context(), `SELECT id, kind, order_id::text, lat, lng, detail, created_at, cleared_at, cleared_by, clear_note
		FROM pilot_location_flags WHERE pilot_id::text = $1 AND created_at > now() - interval '90 days' ORDER BY created_at DESC LIMIT 200`, r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var id int64
		var kind, detail, by, note string
		var order *string
		var lat, lng *float64
		var at time.Time
		var cleared *time.Time
		err := row.Scan(&id, &kind, &order, &lat, &lng, &detail, &at, &cleared, &by, &note)
		return map[string]any{"id": id, "kind": kind, "order_id": order, "lat": lat, "lng": lng, "detail": detail, "created_at": at,
			"cleared_at": cleared, "cleared_by": by, "clear_note": note}, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"flags": list})
}

// adminClearFlag clears a warning after support has looked (a note is required).
func (s *Service) adminClearFlag(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Note string `json:"note"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var v httpx.Validator
	note := v.Text("note", req.Note, 5, 300)
	if err := v.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	id, err := httpx.PathInt64(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	a := auth.MustPrincipal(r)
	err = db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(r.Context(), `UPDATE pilot_location_flags SET cleared_at = now(), cleared_by = $2, clear_note = $3 WHERE id = $1 AND cleared_at IS NULL`,
			id, "admin:"+a.ID, note)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return httpx.NotFound("No open warning found.")
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: s.ip(r), Action: "clear", Entity: "pilot_location_flag", EntityID: itoa64(id),
			Details: map[string]string{"note": note}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// itoa64 formats a whole number.
func itoa64(n int64) string { return strconv.FormatInt(n, 10) }
