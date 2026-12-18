package delivery

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/dispatch"
	"hyperlocall/internal/geo"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/logistics"
	"hyperlocall/internal/media"
	"hyperlocall/internal/orders"
	"hyperlocall/internal/perms"
	"hyperlocall/internal/tracking"
)

// errWrongCode is the answer for a wrong pickup, delivery or return code (the try is counted first).
var errWrongCode = httpx.Unauthorized("That code is not right.")

// withCode runs act in a transaction. A wrong code still commits (so the counted try is kept) and
// is answered with 401; any other error rolls everything back.
func (s *Service) withCode(ctx context.Context, act func(tx pgx.Tx) error) error {
	wrong := false
	err := db.WithTx(ctx, s.Pool, func(tx pgx.Tx) error {
		err := act(tx)
		if orders.IsWrongCode(err) {
			wrong = true
			return nil
		}
		return err
	})
	if err == nil && wrong {
		return errWrongCode
	}
	return err
}

// ---------------------------------------------------------------- offers

// listOffers shows the pilot's open offer (at most one).
func (s *Service) listOffers(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Pool.Query(r.Context(), `SELECT d.id::text, d.order_id::text, d.tier, d.payout_paise, d.distance_m,
			greatest(0, extract(epoch FROM d.expires_at - now()))::int, coalesce(s.name, 'Parcel pickup'), coalesce(nullif(o.address->>'line2', ''), o.address->>'city'),
			o.distance_m, o.pro_only, CASE WHEN o.payment_method = 'cash' AND o.payment_status = 'collect_on_delivery' THEN o.total_paise - o.paid_paise ELSE 0 END,
			o.kind, coalesce(o.vehicle_class, ''), sv.key, sv.name_en, sv.name_hi, sv.name_mr
		FROM dispatch_offers d JOIN orders o ON o.id = d.order_id LEFT JOIN stores s ON s.id = o.store_id JOIN services sv ON sv.key = o.service_key
		WHERE d.pilot_id::text = $1 AND d.status = 'offered' AND d.expires_at > now()`, auth.MustPrincipal(r).ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var id, order, tier, store, area, kind, vehicle string
		var svc ServiceName
		var payout, cash int64
		var dist, left, trip int
		var pro bool
		err := row.Scan(&id, &order, &tier, &payout, &dist, &left, &store, &area, &trip, &pro, &cash, &kind, &vehicle, &svc.Key, &svc.NameEN, &svc.NameHI, &svc.NameMR)
		return map[string]any{"offer_id": id, "order_id": order, "tier": tier, "earning_paise": payout, "pilot_distance_m": dist,
			"expires_in": left, "store_name": store, "drop_area": area, "trip_distance_m": trip, "pro_only": pro, "cash_to_collect_paise": cash,
			"kind": kind, "vehicle": vehicle, "service": svc}, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	// Each offer says what the pilot earns and what it costs in tokens, before accepting (G2). Both
	// are the server's numbers, never the app's.
	var vehicle string
	if err := s.Pool.QueryRow(r.Context(), `SELECT vehicle_class FROM pilots WHERE user_id::text = $1`, auth.MustPrincipal(r).ID).Scan(&vehicle); err != nil && !db.IsNoRows(err) {
		httpx.WriteError(w, r, err)
		return
	}
	for _, o := range list {
		var earn, fee int64
		if s.Dispatch != nil {
			if earn, fee, _, err = s.Dispatch.OfferMoney(r.Context(), s.Pool, o["order_id"].(string), auth.MustPrincipal(r).ID, vehicle); err != nil {
				httpx.WriteError(w, r, err)
				return
			}
		}
		earn = max(earn, o["earning_paise"].(int64))
		o["earn_paise"], o["token_fee_paise"], o["dispatch_tokens_paise"] = earn, fee, fee
		o["pickup_m"], o["drop_m"] = o["pilot_distance_m"], o["trip_distance_m"]
		svc, _ := o["service"].(ServiceName)
		o["kind"] = OfferKind(o["kind"].(string), svc.Key)
		o["why"] = fmt.Sprintf("closest free pilot, %s", metres(o["pilot_distance_m"].(int)))
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"offers": list})
}

// acceptOffer takes an offer.
func (s *Service) acceptOffer(w http.ResponseWriter, r *http.Request) {
	orderID, err := s.Dispatch.Accept(r.Context(), auth.MustPrincipal(r).ID, r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"order_id": orderID})
}

// declineOffer turns an offer down.
func (s *Service) declineOffer(w http.ResponseWriter, r *http.Request) {
	if err := s.Dispatch.Decline(r.Context(), auth.MustPrincipal(r).ID, r.PathValue("id")); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------------------------------------------------------------- jobs

// ServiceName is a service's key and its names in English, Hindi and Marathi (the app shows the
// pilot's language).
type ServiceName struct {
	Key    string `json:"key"`
	NameEN string `json:"name_en"`
	NameHI string `json:"name_hi"`
	NameMR string `json:"name_mr"`
}

// Job is an order as its pilot sees it. The customer's phone is never included (calls go through
// the app); the full address is shown only to the assigned pilot.
type Job struct {
	OrderID      string           `json:"order_id"`
	Code         string           `json:"code"`
	Kind         string           `json:"kind"` // goods or parcel
	Service      ServiceName      `json:"service"`
	Vehicle      string           `json:"vehicle,omitempty"`
	Helpers      int              `json:"helpers,omitempty"` // a parcel's booked helpers
	ParcelStops  []logistics.Stop `json:"parcel_stops,omitempty"`
	Status       string           `json:"status"`
	Tier         string           `json:"tier"`
	StoreName    string           `json:"store_name"`
	StoreAddress string           `json:"store_address"`
	Store        geo.LatLng       `json:"store_location"`
	Drop         geo.LatLng       `json:"drop_location"`
	Address      map[string]any   `json:"address"`
	Instructions string           `json:"instructions"`
	ProOnly      bool             `json:"pro_only"`
	SealNumber   string           `json:"seal_number,omitempty"`
	// BagCount is how many labelled bags the store packed; the pilot enters every label at pickup.
	// The labels themselves are never sent to the pilot (they must come from the bags).
	BagCount int `json:"bag_count"`
	// CashPaise is cash the pilot collects for the store (handed over or deposited as today).
	CashPaise int64 `json:"cash_to_collect_paise"`
	// UPIAtDoorPaise is a parcel the receiver pays by UPI to the platform at the drop (shown as a QR
	// code from /collect); 0 once the bank confirmed it.
	UPIAtDoorPaise int64 `json:"upi_to_collect_paise"`
	// RTOReason is why a parcel is going back to its sender (status returning_to_sender).
	RTOReason    string `json:"rto_reason,omitempty"`
	EarningPaise int64  `json:"earning_paise"`
	// DirectPay is true when the pilot is paid directly (DECISIONS T46): the customer pays
	// CollectForYouPaise (fees and tip) to the pilot at the door, and the store pays
	// FromStorePaise (a delivery fee it waived) at pickup. The pilot keeps both.
	DirectPay          bool   `json:"direct_pay"`
	CollectForYouPaise int64  `json:"collect_for_you_paise"`
	FromStorePaise     int64  `json:"from_store_paise"`
	Stops              []Stop `json:"stops,omitempty"`
}

// Stop is one stop of the pilot's trip, in riding order.
type Stop struct {
	OrderID string `json:"order_id"`
	Kind    string `json:"kind"`
	Seq     int    `json:"seq"`
	Done    bool   `json:"done"`
}

// addressForPilot keeps only what a pilot needs to find the door (never the receiver's phone).
func addressForPilot(raw []byte) map[string]any {
	var a map[string]any
	_ = json.Unmarshal(raw, &a)
	out := map[string]any{}
	for _, k := range []string{"receiver_name", "line1", "line2", "landmark", "city", "pincode", "plus_code", "confidence", "instructions"} {
		if v, ok := a[k]; ok {
			out[k] = v
		}
	}
	return out
}

// loadJobs reads the pilot's active orders (or one of them when orderID is set).
func (s *Service) loadJobs(ctx context.Context, pilotID, orderID string) ([]Job, error) {
	// A parcel's "store" is the sender's address (never with the sender's phone).
	rows, err := s.Pool.Query(ctx, `SELECT o.id::text, o.code, o.kind, coalesce(o.vehicle_class, ''), coalesce(l.helpers, 0), o.status, o.tier,
			coalesce(s.name, 'Parcel pickup'), coalesce(s.address, concat_ws(', ', o.pickup_address->>'line1', o.pickup_address->>'line2', o.pickup_address->>'landmark')),
			ST_Y(coalesce(o.pickup_location, s.location)::geometry), ST_X(coalesce(o.pickup_location, s.location)::geometry),
			ST_Y(o.drop_location::geometry), ST_X(o.drop_location::geometry), o.address, o.instructions, o.pro_only, o.seal_number,
			CASE WHEN o.payment_method = 'cash' AND o.payment_status = 'collect_on_delivery' THEN o.total_paise - o.paid_paise ELSE 0 END, o.pilot_pay_paise + o.tip_paise,
			o.direct_pilot_pay, o.pilot_at_door_paise, o.pilot_by_store_paise,
			sv.key, sv.name_en, sv.name_hi, sv.name_mr,
			CASE WHEN o.payment_method = 'upi_platform' AND o.payment_status = 'collect_on_delivery' THEN o.total_paise - o.paid_paise ELSE 0 END,
			coalesce(l.rto_reason, ''), coalesce(cardinality(o.bag_qrs), 0)
		FROM orders o JOIN services sv ON sv.key = o.service_key LEFT JOIN stores s ON s.id = o.store_id LEFT JOIN logistics_jobs l ON l.order_id = o.id
		WHERE o.pilot_id::text = $1 AND o.status IN ('accepted','packing','ready','picked_up','arriving','returning_to_sender') AND ($2 = '' OR o.id::text = $2)
		ORDER BY o.pilot_assigned_at`, pilotID, orderID)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Job, error) {
		var j Job
		var addr []byte
		err := row.Scan(&j.OrderID, &j.Code, &j.Kind, &j.Vehicle, &j.Helpers, &j.Status, &j.Tier, &j.StoreName, &j.StoreAddress, &j.Store.Lat, &j.Store.Lng,
			&j.Drop.Lat, &j.Drop.Lng, &addr, &j.Instructions, &j.ProOnly, &j.SealNumber, &j.CashPaise, &j.EarningPaise,
			&j.DirectPay, &j.CollectForYouPaise, &j.FromStorePaise, &j.Service.Key, &j.Service.NameEN, &j.Service.NameHI, &j.Service.NameMR,
			&j.UPIAtDoorPaise, &j.RTOReason, &j.BagCount)
		j.Address = addressForPilot(addr)
		return j, err
	})
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].Kind == "parcel" && s.Logistics != nil {
			if list[i].ParcelStops, err = s.Logistics.StopsFor(ctx, s.Pool, list[i].OrderID); err != nil {
				return nil, err
			}
		}
	}
	return list, nil
}

// listJobs lists the pilot's active orders and the stops of their trips in riding order.
func (s *Service) listJobs(w http.ResponseWriter, r *http.Request) {
	id := auth.MustPrincipal(r).ID
	list, err := s.loadJobs(r.Context(), id, "")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	rows, err := s.Pool.Query(r.Context(), `SELECT ts.order_id::text, ts.kind, ts.seq, ts.done_at IS NOT NULL FROM trip_stops ts JOIN trips t ON t.id = ts.trip_id
		WHERE t.pilot_id::text = $1 AND t.status IN ('planned','active') ORDER BY t.created_at, ts.seq`, id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	stops, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Stop, error) {
		var st Stop
		return st, row.Scan(&st.OrderID, &st.Kind, &st.Seq, &st.Done)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if list == nil {
		list = []Job{}
	}
	if stops == nil {
		stops = []Stop{}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"jobs": list, "stops": stops})
}

// jobDetail shows one of the pilot's orders. Another pilot's order is "not found".
func (s *Service) jobDetail(w http.ResponseWriter, r *http.Request) {
	list, err := s.loadJobs(r.Context(), auth.MustPrincipal(r).ID, r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if len(list) == 0 {
		httpx.WriteError(w, r, httpx.NotFound("Order not found."))
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"job": list[0]})
}

// sealPattern is a tamper-evident bag's seal number.
var sealPattern = regexp.MustCompile(`^[A-Z0-9-]{4,32}$`)

// pickUp is the pilot collecting the order with the store's code. High-value orders need the
// tamper-evident bag's seal number, which the customer later checks (5.17).
func (s *Service) pickUp(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code       string `json:"code"`
		SealNumber string `json:"seal_number"`
		// PhotoIDs and Helpers are for parcels: photos of the goods, and the helpers who came.
		PhotoIDs []string `json:"photo_ids"`
		Helpers  int      `json:"helpers"`
		// ScannedBagQRs are the labels of every bag the pilot scanned (all of the order's bags).
		ScannedBagQRs []string `json:"scanned_bag_qrs"`
		// GeofenceOverrideToken is a one-time override from ops when GPS is wrong at the store.
		GeofenceOverrideToken string `json:"geofence_override_token"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	pilotID, orderID := auth.MustPrincipal(r).ID, r.PathValue("id")
	seal := strings.ToUpper(strings.TrimSpace(req.SealNumber))
	if req.GeofenceOverrideToken == "" {
		if err := s.atPickup(r.Context(), pilotID, orderID); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
	}
	err := s.withCode(r.Context(), func(tx pgx.Tx) error {
		if req.GeofenceOverrideToken != "" {
			if err := useOverride(r.Context(), tx, pilotID, orderID, LegPickup, req.GeofenceOverrideToken); err != nil {
				return err
			}
		}
		var proOnly bool
		var kind string
		err := tx.QueryRow(r.Context(), `SELECT pro_only, kind FROM orders WHERE id::text = $1 AND pilot_id::text = $2`, orderID, pilotID).Scan(&proOnly, &kind)
		if db.IsNoRows(err) {
			return httpx.NotFound("Order not found.")
		}
		if err != nil {
			return err
		}
		if seal != "" && !sealPattern.MatchString(seal) {
			return httpx.Unprocessable("bad_seal", "Scan the seal number on the bag again.")
		}
		if proOnly && seal == "" {
			return httpx.Unprocessable("seal_needed", "High-value goods: scan the tamper-evident bag's seal number first.")
		}
		parcel := kind == "parcel" && s.Logistics != nil
		if parcel {
			// Checked before the code is tried, so nothing is recorded for a pickup that cannot happen.
			if err := s.Logistics.CheckPickup(r.Context(), tx, pilotID, orderID, req.PhotoIDs, req.Helpers); err != nil {
				return err
			}
		}
		// Every bag the store packed must be scanned (checked before the code is tried).
		if err := orders.CheckBagScan(r.Context(), tx, orderID, req.ScannedBagQRs); err != nil {
			return err
		}
		if err := s.Orders.PickUp(r.Context(), tx, pilotID, orderID, req.Code); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `UPDATE orders SET seal_number = $2 WHERE id::text = $1`, orderID, seal); err != nil {
			return err
		}
		if parcel {
			if err := s.Logistics.PickedUp(r.Context(), tx, pilotID, orderID, req.PhotoIDs, req.Helpers); err != nil {
				return err
			}
		}
		return dispatch.PickedUp(r.Context(), tx, orderID)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	// The road engine is asked after the pickup is saved, never inside the transaction (a slow OSRM
	// must not hold database locks). Only the ETA learning needs it, so a failure is just logged.
	if err := s.savePrediction(r.Context(), s.Pool, orderID); err != nil {
		slog.WarnContext(r.Context(), "ride prediction not saved", "order", orderID, "err", err)
	}
	if seal != "" {
		s.RT.Publish(r.Context(), "order:"+orderID, "order.seal", map[string]string{"seal_number": seal})
	}
	w.WriteHeader(http.StatusNoContent)
}

// deliver is the pilot handing the order over with the customer's code, at the door. High-value
// orders also need a handover photo. Cash collected is recorded against the pilot's cash limit.
func (s *Service) deliver(w http.ResponseWriter, r *http.Request) {
	var req DeliverIn
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if req.PODPhotoKey == "" {
		req.PODPhotoKey = req.PhotoID
	}
	req.PhotoID = req.PODPhotoKey
	ctx := r.Context()
	pilotID, orderID := auth.MustPrincipal(r).ID, r.PathValue("id")
	var drop geo.LatLng
	var proOnly bool
	var preference string
	err := s.Pool.QueryRow(ctx, `SELECT ST_Y(drop_location::geometry), ST_X(drop_location::geometry), pro_only, delivery_preference FROM orders
		WHERE id::text = $1 AND pilot_id::text = $2 AND status IN ('picked_up','arriving')`, orderID, pilotID).Scan(&drop.Lat, &drop.Lng, &proOnly, &preference)
	if db.IsNoRows(err) {
		httpx.WriteError(w, r, httpx.NotFound("Order not found."))
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if req.PhotoID != "" {
		// Only the pilot's own upload counts as the handover photo.
		if err := media.Owned(ctx, s.Pool, []string{req.PhotoID}, auth.MustPrincipal(r)); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
	}
	if proOnly && req.PhotoID == "" {
		httpx.WriteError(w, r, httpx.Unprocessable("photo_needed", "High-value goods: take a photo at handover first."))
		return
	}
	// Left at the door: no code (nobody to give it), but a photo of the order at the door is a must.
	leftAtDoor := preference == orders.LeaveAtDoor
	if leftAtDoor && req.PhotoID == "" {
		httpx.WriteError(w, r, httpx.Unprocessable("pod_photo_needed", "Take a photo of the order at the door first."))
		return
	}
	var loc *tracking.Location
	dropDistance := -1
	if req.GeofenceOverrideToken == "" {
		if loc, dropDistance, err = s.atDoor(ctx, pilotID, orderID, drop); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
	} else if loc, err = s.Tracking.Get(ctx, pilotID); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	err = s.withCode(ctx, func(tx pgx.Tx) error {
		if req.GeofenceOverrideToken != "" {
			if err := useOverride(ctx, tx, pilotID, orderID, LegDrop, req.GeofenceOverrideToken); err != nil {
				return err
			}
		}
		// The cash still to collect (part of a size exchange is already paid by the returned item).
		var cash int64
		var storeID string
		if err := tx.QueryRow(ctx, `SELECT CASE WHEN payment_method = 'cash' AND payment_status = 'collect_on_delivery' THEN total_paise - paid_paise ELSE 0 END,
			coalesce(store_id::text, '') FROM orders WHERE id::text = $1`, orderID).Scan(&cash, &storeID); err != nil {
			return err
		}
		if leftAtDoor {
			if err := s.Orders.LeaveAtDoor(ctx, tx, pilotID, orderID); err != nil {
				return err
			}
		} else if err := s.Orders.Deliver(ctx, tx, pilotID, orderID, req.Code); err != nil {
			return err
		}
		switch {
		case cash > 0 && storeID == "" && s.Logistics != nil:
			// A parcel's cash belongs to the platform.
			if err := s.Logistics.CashCollected(ctx, tx, orderID, pilotID, cash); err != nil {
				return err
			}
		case cash > 0:
			if _, err := tx.Exec(ctx, `INSERT INTO cash_collections (order_id, pilot_id, store_id, amount_paise) VALUES ($1, $2, $3, $4)`,
				orderID, pilotID, storeID, cash); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE orders SET handover_photo_id = $2 WHERE id::text = $1`, orderID, req.PhotoID); err != nil {
			return err
		}
		if loc == nil {
			return nil // overridden without a live location: no route summary
		}
		return s.saveRouteSummary(ctx, tx, orderID, pilotID, loc, dropDistance)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	_ = s.Tracking.DropTrail(ctx, orderID)
	w.WriteHeader(http.StatusNoContent)
}

// DeliverIn is the body of POST /v1/pilot/jobs/{id}/deliver.
type DeliverIn struct {
	// Code is the customer's 4-digit delivery code (not for an order left at the door).
	Code string `json:"code"`
	// PODPhotoKey is the proof-of-delivery photo (a media id the pilot uploaded): required for an
	// order left at the door and for high-value goods.
	PODPhotoKey string `json:"pod_photo_key"`
	// PhotoID is the older name of PODPhotoKey.
	PhotoID string `json:"photo_id,omitempty"`
	// GeofenceOverrideToken is a one-time override from ops when GPS is wrong at the door.
	GeofenceOverrideToken string `json:"geofence_override_token"`
}

// savePrediction saves the road engine's riding time from pickup to drop, so ETA factors can be
// learned from how long the ride really took.
func (s *Service) savePrediction(ctx context.Context, q db.Querier, orderID string) error {
	if s.Roads == nil {
		return nil
	}
	var from, to geo.LatLng
	var vehicle string
	if err := q.QueryRow(ctx, `SELECT ST_Y(coalesce(o.pickup_location, s.location)::geometry), ST_X(coalesce(o.pickup_location, s.location)::geometry),
		ST_Y(o.drop_location::geometry), ST_X(o.drop_location::geometry), p.vehicle_class
		FROM orders o LEFT JOIN stores s ON s.id = o.store_id JOIN pilots p ON p.user_id = o.pilot_id WHERE o.id::text = $1`, orderID).
		Scan(&from.Lat, &from.Lng, &to.Lat, &to.Lng, &vehicle); err != nil {
		return err
	}
	leg := s.Roads.Route(ctx, from, to, vehicle)
	_, err := q.Exec(ctx, `UPDATE orders SET predicted_ride_seconds = $2 WHERE id::text = $1`, orderID, leg.DurationS)
	return err
}

// stopDone finishes one of a parcel's stops with the code given there, at the stop's door.
// Body: {"code":"1234","photo_id":"..."}.
func (s *Service) stopDone(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code    string `json:"code"`
		PhotoID string `json:"photo_id"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	seq, err := strconv.Atoi(r.PathValue("seq"))
	if err != nil || s.Logistics == nil {
		httpx.WriteError(w, r, httpx.NotFound("No such stop."))
		return
	}
	ctx := r.Context()
	pilotID, orderID := auth.MustPrincipal(r).ID, r.PathValue("id")
	at, err := s.Logistics.StopLocation(ctx, s.Pool, pilotID, orderID, seq)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if _, _, err := s.atDoor(ctx, pilotID, orderID, at); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := s.withCode(ctx, func(tx pgx.Tx) error {
		return s.Logistics.StopDone(ctx, tx, pilotID, orderID, seq, req.Code, req.PhotoID)
	}); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	s.RT.Publish(ctx, "order:"+orderID, "parcel.stop_done", map[string]any{"seq": seq})
	w.WriteHeader(http.StatusNoContent)
}

// collectAtDoor shows the receiver a UPI request to the platform's UPI ID (a QR code on the pilot's
// phone). The pilot can deliver once the bank confirms the payment.
func (s *Service) collectAtDoor(w http.ResponseWriter, r *http.Request) {
	if s.Logistics == nil {
		httpx.WriteError(w, r, httpx.NotFound("Order not found."))
		return
	}
	out, err := s.Logistics.CollectAtDoor(r.Context(), auth.MustPrincipal(r).ID, r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// saveRouteSummary keeps a short, simplified record of the ride for disputes; the live points are
// deleted (5.3, tracking).
func (s *Service) saveRouteSummary(ctx context.Context, tx pgx.Tx, orderID, pilotID string, at *tracking.Location, dropDistance int) error {
	trail, err := s.Tracking.Trail(ctx, orderID)
	if err != nil {
		trail = nil // a summary without the path is better than failing the delivery
	}
	path := make([]geo.LatLng, 0, len(trail))
	for _, p := range trail {
		path = append(path, geo.LatLng{Lat: p.Lat, Lng: p.Lng})
	}
	line := ""
	if len(path) > 1 {
		line = geo.EncodePolyline(geo.Simplify(path, 15))
		if len(line) > 20000 {
			line = ""
		}
	}
	_, err = tx.Exec(ctx, `INSERT INTO route_summaries (order_id, pilot_id, points, distance_m, polyline, delivered_lat, delivered_lng, drop_distance_m)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8) ON CONFLICT (order_id) DO NOTHING`,
		orderID, pilotID, len(trail), int(geo.PathLengthM(path)), line, geo.Round(at.Lat, 5), geo.Round(at.Lng, 5), dropDistance)
	return err
}

// refused is the customer refusing the order at the door: the pilot must be at the drop, and the
// order goes back to the store (orders.RefuseAtDoor applies the charges and flags).
func (s *Service) refused(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	pilotID, orderID := auth.MustPrincipal(r).ID, r.PathValue("id")
	var drop geo.LatLng
	err := s.Pool.QueryRow(ctx, `SELECT ST_Y(drop_location::geometry), ST_X(drop_location::geometry) FROM orders
		WHERE id::text = $1 AND pilot_id::text = $2 AND status IN ('picked_up','arriving')`, orderID, pilotID).Scan(&drop.Lat, &drop.Lng)
	if db.IsNoRows(err) {
		httpx.WriteError(w, r, httpx.NotFound("Order not found."))
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if _, _, err := s.atDoor(ctx, pilotID, orderID, drop); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := db.WithTx(ctx, s.Pool, func(tx pgx.Tx) error { return s.Orders.RefuseAtDoor(ctx, tx, pilotID, orderID) }); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	_ = s.Tracking.DropTrail(ctx, orderID)
	w.WriteHeader(http.StatusNoContent)
}

// pickUpReturn is a pilot collecting a customer's return with the customer's return code.
func (s *Service) pickUpReturn(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code string `json:"code"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	p := auth.MustPrincipal(r)
	err := s.withCode(r.Context(), func(tx pgx.Tx) error {
		var approved bool
		if err := tx.QueryRow(r.Context(), `SELECT onboarding = 'approved' FROM pilots WHERE user_id::text = $1`, p.ID).Scan(&approved); err != nil || !approved {
			return httpx.Forbidden("Only approved pilots can collect returns.")
		}
		return s.Orders.PickUpReturn(r.Context(), tx, p.ID, r.PathValue("id"), req.Code)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// backAtStore is the store confirming a refused order's goods are back: stock goes back on the shelf
// and the pilot is paid for the delivery and the trip back. Recorded once.
func (s *Service) backAtStore(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	if err := perms.RequireStoreRole(p, perms.RoleOwner, perms.RoleManager, perms.RoleStaff); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	orderID := r.PathValue("id")
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		return s.goodsBack(r.Context(), tx, orderID, "store_id", p.StoreID, "partner", p.ID)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// pilotBackAtStore is the pilot handing a refused order's goods back with the store's return code
// (DECISIONS T50). Body: {"code":"1234"}. Same effect as the store's own confirmation; recorded once.
func (s *Service) pilotBackAtStore(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code string `json:"code"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	pilotID, orderID := auth.MustPrincipal(r).ID, r.PathValue("id")
	wrong := false
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if err := s.Orders.CheckReturnCode(r.Context(), tx, pilotID, orderID, req.Code); err != nil {
			if orders.IsWrongCode(err) {
				wrong = true
				return nil // keep the counted try
			}
			return err
		}
		return s.goodsBack(r.Context(), tx, orderID, "pilot_id", pilotID, "pilot", pilotID)
	})
	if wrong {
		err = httpx.Unauthorized("That code is not right.")
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// goodsBack records a refused order's goods back at the store (once): stock goes back on the shelf
// and the pilot's trip back is settled. column/ownerID limit it to the caller's order.
func (s *Service) goodsBack(ctx context.Context, tx pgx.Tx, orderID, column, ownerID, actorType, actorID string) error {
	var status string
	var done bool
	err := tx.QueryRow(ctx, `SELECT status, EXISTS (SELECT 1 FROM order_events e WHERE e.order_id = orders.id AND e.note = 'goods back at the store')
		FROM orders WHERE id::text = $1 AND `+column+`::text = $2 FOR UPDATE`, orderID, ownerID).Scan(&status, &done)
	if db.IsNoRows(err) {
		return httpx.NotFound("Order not found.")
	}
	if err != nil {
		return err
	}
	if status != "returned_to_store" {
		return httpx.Conflict("not_returned", "This order was not sent back to the store.")
	}
	if done {
		return nil // already recorded
	}
	if err := orders.BackAtStore(ctx, tx, orderID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO order_events (order_id, from_status, to_status, actor_type, actor_id, note)
		VALUES ($1, 'returned_to_store', 'returned_to_store', $2, $3, 'goods back at the store')`, orderID, actorType, actorID); err != nil {
		return err
	}
	return s.Dispatch.BackAtStore(ctx, tx, orderID)
}

// adminAssign gives an order to a pilot by hand (ops). Body: {"pilot_id": "..."}.
func (s *Service) adminAssign(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PilotID string `json:"pilot_id"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if !uuidPattern.MatchString(req.PilotID) {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_pilot", "Choose a pilot."))
		return
	}
	a := auth.MustPrincipal(r)
	orderID := r.PathValue("id")
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if err := s.Dispatch.AdminAssign(r.Context(), tx, orderID, req.PilotID); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: s.ip(r), Action: "assign", Entity: "order", EntityID: orderID,
			After: map[string]string{"pilot_id": req.PilotID}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------------------------------------------------------------- declared routes

// declareTrip is a route pilot announcing "I travel A → B at this time"; orders along the way are
// offered to them first (route tier). Body: from, to ({lat,lng}), depart_at, arrive_by, capacity_orders.
func (s *Service) declareTrip(w http.ResponseWriter, r *http.Request) {
	var req struct {
		From     geo.LatLng `json:"from"`
		To       geo.LatLng `json:"to"`
		DepartAt time.Time  `json:"depart_at"`
		ArriveBy time.Time  `json:"arrive_by"`
		Capacity int        `json:"capacity_orders"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	now := time.Now()
	var v httpx.Validator
	v.Check(req.From.Valid() && req.To.Valid() && geo.DistanceM(req.From, req.To) >= 500, "to", "Choose a start and an end at least 500 m apart.")
	v.Check(req.DepartAt.After(now.Add(-30*time.Minute)) && req.DepartAt.Before(now.Add(7*24*time.Hour)), "depart_at", "Choose a start time within the next 7 days.")
	v.Check(req.ArriveBy.After(req.DepartAt) && req.ArriveBy.Sub(req.DepartAt) <= 16*time.Hour, "arrive_by", "The trip must end after it starts, within 16 hours.")
	v.Check(req.Capacity >= 1 && req.Capacity <= 10, "capacity_orders", "Carry 1 to 10 orders.")
	if err := v.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	p := auth.MustPrincipal(r)
	// Each route costs a maps call: a pilot may announce at most 20 a day.
	if !s.Limiter.Allow(r.Context(), "declare-trip:"+p.ID, 20, 24*time.Hour) {
		httpx.WriteError(w, r, httpx.TooMany("You have announced many routes today. Try again tomorrow."))
		return
	}
	var vehicle string
	var approved bool
	if err := s.Pool.QueryRow(r.Context(), `SELECT vehicle_class, onboarding = 'approved' FROM pilots WHERE user_id::text = $1`, p.ID).Scan(&vehicle, &approved); err != nil || !approved {
		httpx.WriteError(w, r, httpx.Forbidden("You can announce routes once HyperLocall approves you."))
		return
	}
	path := []geo.LatLng{req.From, req.To}
	polyline := geo.EncodePolyline(path)
	if s.Maps != nil {
		if route := s.Maps.Route(r.Context(), req.From, req.To, vehicle); route.Polyline != "" {
			if decoded, err := geo.DecodePolyline(route.Polyline); err == nil && len(decoded) > 1 {
				path, polyline = decoded, route.Polyline
			}
		}
	}
	line, err := geo.WKTLine(path)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var id string
	err = db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		var open int
		if err := tx.QueryRow(r.Context(), `SELECT count(*) FROM trips WHERE pilot_id::text = $1 AND kind = 'declared' AND status IN ('planned','active')`, p.ID).Scan(&open); err != nil {
			return err
		}
		if open >= 5 {
			return httpx.Conflict("too_many_routes", "You already have 5 routes planned.")
		}
		return tx.QueryRow(r.Context(), `INSERT INTO trips (pilot_id, kind, path, path_polyline, depart_at, arrive_by, capacity_orders)
			VALUES ($1, 'declared', $2::geography, $3, $4, $5, $6) RETURNING id::text`, p.ID, line, polyline, req.DepartAt, req.ArriveBy, req.Capacity).Scan(&id)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]string{"trip_id": id})
}

// listTrips lists the pilot's planned and active trips.
func (s *Service) listTrips(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Pool.Query(r.Context(), `SELECT id::text, kind, status, depart_at, arrive_by, capacity_orders, used_orders, path_polyline
		FROM trips WHERE pilot_id::text = $1 AND status IN ('planned','active') ORDER BY depart_at`, auth.MustPrincipal(r).ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var id, kind, status, polyline string
		var depart, arrive time.Time
		var capacity, used int
		err := row.Scan(&id, &kind, &status, &depart, &arrive, &capacity, &used, &polyline)
		return map[string]any{"trip_id": id, "kind": kind, "status": status, "depart_at": depart, "arrive_by": arrive,
			"capacity_orders": capacity, "used_orders": used, "polyline": polyline}, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"trips": list})
}

// cancelTrip cancels a declared route that carries no orders yet.
func (s *Service) cancelTrip(w http.ResponseWriter, r *http.Request) {
	tag, err := s.Pool.Exec(r.Context(), `UPDATE trips SET status = 'cancelled' WHERE id::text = $1 AND pilot_id::text = $2 AND kind = 'declared'
		AND status IN ('planned','active') AND used_orders = 0`, r.PathValue("id"), auth.MustPrincipal(r).ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.WriteError(w, r, httpx.Conflict("cannot_cancel", "Only a route with no orders on it can be cancelled."))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// OfferKind is the plain job kind a pilot sees: grocery, food, chai, parcel, scrap or return.
func OfferKind(orderKind, service string) string {
	switch {
	case orderKind == "parcel":
		return "parcel"
	case orderKind == "scrap":
		return "scrap"
	case orderKind == "return":
		return "return"
	case service == "chai" || service == "tea":
		return "chai"
	case service == "food" || service == "meals" || service == "restaurants" || service == "sweets":
		return "food"
	}
	return "grocery"
}

// metres writes a distance the way a pilot reads it: "600 m" or "2.4 km".
func metres(m int) string {
	if m < 1000 {
		return fmt.Sprintf("%d m", m)
	}
	return fmt.Sprintf("%.1f km", float64(m)/1000)
}
