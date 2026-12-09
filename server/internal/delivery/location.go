package delivery

// Live location and pilot safety (catching fake GPS):
//
//  1. Daily phone check: the pilot app proves (Google Play Integrity) that it is the real app from
//     Google Play on an unmodified Android phone. Fake-GPS tools usually need a rooted phone, an
//     emulator or a modified app, which this check catches.
//  2. Every location: the app reports Android's own "this location is fake" flag (mock location);
//     such locations are refused.
//  3. Impossible jumps: a location further from the last one than the top speed allows is refused.
//  4. Delivering or refusing far from the drop is refused, and so is delivering right after a warning.
//
// Each problem is written down for support. Too many warnings in a day take the pilot offline until
// support clears them.

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/geo"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/integrity"
	"hyperlocall/internal/orders"
	"hyperlocall/internal/tracking"
)

// Phone check and jump rules.
const (
	deviceCheckValidFor = 24 * time.Hour
	nonceValidFor       = 10 * time.Minute
	minJumpCheckM       = 300 // smaller moves are GPS noise and are never judged
	maxAccuracyM        = 500 // a fix less precise than this is ignored (not refused)
)

// LocationIn is one location from the pilot app.
type LocationIn struct {
	// Lat and Lng are the position in degrees.
	Lat float64 `json:"lat"`
	Lng float64 `json:"lng"`
	// AccuracyM is the phone's accuracy estimate in metres.
	AccuracyM float64 `json:"accuracy_m"`
	// SpeedMS is the speed in metres per second; Heading is degrees from north.
	SpeedMS float64 `json:"speed_ms"`
	Heading float64 `json:"heading"`
	// Mocked is Android's "this location comes from a fake-location app" flag.
	Mocked bool `json:"mocked"`
}

// errFakeLocation is the answer when a location is refused.
var errFakeLocation = &httpx.Error{Status: 422, Code: "fake_location",
	Message: "Your location looks fake. Turn off any fake-GPS or location apps and developer options, then try again."}

// flagPilot writes down a warning, and takes the pilot offline when there are too many in the last
// 24 hours. A pilot in the middle of a delivery keeps the order; they just cannot finish it until
// support has looked (deliveries are refused right after a warning).
func (s *Service) flagPilot(ctx context.Context, pilotID, kind string, orderID *string, lat, lng *float64, detail string) {
	if _, err := s.Pool.Exec(ctx, `INSERT INTO pilot_location_flags (pilot_id, kind, order_id, lat, lng, detail) VALUES ($1, $2, $3, $4, $5, $6)`,
		pilotID, kind, orderID, lat, lng, truncate(detail, 300)); err != nil {
		slog.ErrorContext(ctx, "could not record pilot warning", "pilot", pilotID, "err", err)
		return
	}
	slog.WarnContext(ctx, "SECURITY: pilot warning", "pilot", pilotID, "kind", kind)
	s.RT.Publish(ctx, "admin:live", "pilot.flagged", map[string]any{"pilot_id": pilotID, "kind": kind})
	if s.recentFlags(ctx, pilotID) >= s.Settings.Int("pilots.location_flags_limit") {
		tag, err := s.Pool.Exec(ctx, `UPDATE pilots SET status = 'offline', status_changed_at = now() WHERE user_id::text = $1 AND status <> 'offline'`, pilotID)
		if err == nil && tag.RowsAffected() == 1 {
			_, _ = s.Pool.Exec(ctx, `INSERT INTO pilot_status_events (pilot_id, status) VALUES ($1, 'offline')`, pilotID)
			_ = s.Tracking.Remove(ctx, pilotID)
			s.RT.Publish(ctx, "pilot:"+pilotID, "pilot.paused", map[string]any{"message": "You were taken offline after location warnings. Please contact pilot support."})
		}
	}
}

// recentFlags counts uncleared warnings in the last 24 hours.
func (s *Service) recentFlags(ctx context.Context, pilotID string) int64 {
	var n int64
	_ = s.Pool.QueryRow(ctx, `SELECT count(*) FROM pilot_location_flags
		WHERE pilot_id::text = $1 AND cleared_at IS NULL AND created_at > now() - interval '24 hours'`, pilotID).Scan(&n)
	return n
}

// checkLocation refuses fake and impossible locations, writing down a warning for each.
func (s *Service) checkLocation(ctx context.Context, pilotID string, in LocationIn) error {
	lat, lng := in.Lat, in.Lng
	if in.Mocked {
		s.flagPilot(ctx, pilotID, "mock_location", nil, &lat, &lng, "the phone reported this location as fake")
		return errFakeLocation
	}
	prev, err := s.Tracking.Get(ctx, pilotID)
	if err != nil || prev == nil {
		return nil // nothing to compare with
	}
	dist := tracking.HaversineM(prev.Lat, prev.Lng, in.Lat, in.Lng)
	secs := time.Since(prev.At).Seconds()
	if dist < minJumpCheckM {
		return nil
	}
	maxMS := float64(s.Settings.Int("pilots.max_speed_kmh")) / 3.6
	if secs <= 0 || dist/secs > maxMS {
		s.flagPilot(ctx, pilotID, "impossible_jump", nil, &lat, &lng, "moved "+strconv.Itoa(int(dist))+" m in "+strconv.Itoa(int(secs))+" s")
		return errFakeLocation
	}
	return nil
}

// UpdateLocation handles one location from a pilot (HTTP or WebSocket). Only pilots on duty or
// carrying an order send locations. Customers see the pilot only from pickup to delivery; before
// pickup they and the store get the distance to the store only.
func (s *Service) UpdateLocation(ctx context.Context, pilotID string, in LocationIn) error {
	if !(geo.LatLng{Lat: in.Lat, Lng: in.Lng}).Valid() || in.AccuracyM < 0 || in.AccuracyM > 100000 {
		return httpx.Unprocessable("bad_location", "That location is not valid.")
	}
	if in.AccuracyM > maxAccuracyM {
		return nil // too rough to use; the app sends a better fix soon
	}
	type active struct {
		id, status, storeID string
		drop, store         geo.LatLng
	}
	var onDuty bool
	// Location is shared only while online or carrying an order (not on a break, not off duty).
	if err := s.Pool.QueryRow(ctx, `SELECT status = 'online' FROM pilots WHERE user_id::text = $1`, pilotID).Scan(&onDuty); err != nil {
		return err
	}
	rows, err := s.Pool.Query(ctx, `SELECT o.id::text, o.status, coalesce(o.store_id::text, ''), ST_Y(o.drop_location::geometry), ST_X(o.drop_location::geometry),
		ST_Y(coalesce(o.pickup_location, s.location)::geometry), ST_X(coalesce(o.pickup_location, s.location)::geometry)
		FROM orders o LEFT JOIN stores s ON s.id = o.store_id WHERE o.pilot_id::text = $1 AND o.status IN ('accepted','packing','ready','picked_up','arriving')`, pilotID)
	if err != nil {
		return err
	}
	jobs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (active, error) {
		var a active
		return a, r.Scan(&a.id, &a.status, &a.storeID, &a.drop.Lat, &a.drop.Lng, &a.store.Lat, &a.store.Lng)
	})
	if err != nil {
		return err
	}
	if !onDuty && len(jobs) == 0 {
		return httpx.Conflict("off_duty", "Go online to share your location.")
	}
	if err := s.checkLocation(ctx, pilotID, in); err != nil {
		return err
	}
	loc := tracking.Location{PilotID: pilotID, Lat: in.Lat, Lng: in.Lng, Heading: in.Heading, SpeedMS: in.SpeedMS, At: time.Now()}
	if err := s.Tracking.Update(ctx, loc); err != nil {
		return err
	}
	here := geo.LatLng{Lat: in.Lat, Lng: in.Lng}
	point := map[string]any{"lat": geo.Round(in.Lat, 5), "lng": geo.Round(in.Lng, 5), "heading": int(in.Heading), "at": loc.At.UnixMilli()}
	for _, j := range jobs {
		switch j.status {
		case "picked_up", "arriving":
			_ = s.Tracking.AppendTrail(ctx, j.id, loc)
			s.RT.Publish(ctx, "order:"+j.id, "pilot.location", point)
			if j.status == "picked_up" && geo.DistanceM(here, j.drop) <= float64(s.Settings.Int("delivery.arriving_m")) {
				if err := db.WithTx(ctx, s.Pool, func(tx pgx.Tx) error { return orders.MarkArriving(ctx, tx, pilotID, j.id) }); err != nil {
					slog.WarnContext(ctx, "could not mark arriving", "order", j.id, "err", err)
				}
			}
		default:
			// Heading to the store: the store may see the pilot coming; the customer gets the distance only.
			if j.storeID != "" {
				s.RT.Publish(ctx, "store:"+j.storeID, "pilot.location", map[string]any{"order_id": j.id, "lat": point["lat"], "lng": point["lng"], "at": point["at"]})
			}
			// Rounded to 100 m: enough for an estimate, not a position.
			s.RT.Publish(ctx, "order:"+j.id, "pilot.eta", map[string]any{"distance_to_store_m": (int(geo.DistanceM(here, j.store)) + 50) / 100 * 100})
		}
	}
	return nil
}

// LocationHandler adapts UpdateLocation to the WebSocket's location messages.
func (s *Service) LocationHandler(ctx context.Context, p auth.Principal, raw json.RawMessage) error {
	var in LocationIn
	if err := json.Unmarshal(raw, &in); err != nil {
		return err
	}
	return s.UpdateLocation(ctx, p.ID, in)
}

// postLocation is the HTTP way to send a location (when the socket is down).
func (s *Service) postLocation(w http.ResponseWriter, r *http.Request) {
	var in LocationIn
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := s.UpdateLocation(r.Context(), auth.MustPrincipal(r).ID, in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// OnPilotStatus forgets the live location of a pilot who went offline (location is shared only on duty).
func (s *Service) OnPilotStatus(ctx context.Context, pilotID, status string) {
	if status == "offline" {
		_ = s.Tracking.Remove(ctx, pilotID)
	}
}

// atDoor checks that the pilot is really at the drop before delivering or reporting a refusal: a
// fresh location close to the drop, and no warning in the last minutes. A delivery marked far away
// is refused and recorded. Returns the pilot's location and its distance from the drop.
func (s *Service) atDoor(ctx context.Context, pilotID, orderID string, drop geo.LatLng) (*tracking.Location, int, error) {
	var recent bool
	if err := s.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pilot_location_flags WHERE pilot_id::text = $1 AND cleared_at IS NULL
		AND created_at > now() - make_interval(mins => $2::int))`, pilotID, s.Settings.Int("delivery.block_after_flag_minutes")).Scan(&recent); err != nil {
		return nil, 0, err
	}
	if recent {
		return nil, 0, httpx.Conflict("location_check", "A location warning was just recorded. Please call pilot support to finish this delivery.")
	}
	loc, err := s.Tracking.Get(ctx, pilotID)
	if err != nil {
		return nil, 0, err
	}
	if loc == nil {
		return nil, 0, httpx.Conflict("location_needed", "We cannot see your location. Turn location on and try again.")
	}
	d := int(geo.DistanceM(geo.LatLng{Lat: loc.Lat, Lng: loc.Lng}, drop))
	if d > int(s.Settings.Int("delivery.handover_radius_m")) {
		lat, lng := loc.Lat, loc.Lng
		s.flagPilot(ctx, pilotID, "far_from_drop", &orderID, &lat, &lng, "tried to finish "+strconv.Itoa(d)+" m from the drop")
		return nil, 0, httpx.Conflict("far_from_drop", "You are not at the delivery address yet.")
	}
	return loc, d, nil
}

// ---------------------------------------------------------------- daily phone check

// deviceCheckMode is off, warn or required.
func (s *Service) deviceCheckMode() string { return s.Settings.Text("pilots.device_check") }

// verifier returns the Play Integrity checker (a test fake, or Google with the owner's key).
func (s *Service) verifier() (integrity.Verifier, error) {
	if s.Integrity != nil {
		return s.Integrity, nil
	}
	key := s.Settings.Secret("pilots.play_integrity_json")
	if key == "" {
		return nil, integrity.ErrNotSetUp
	}
	return integrity.NewGoogle([]byte(key))
}

// nonceKey is the cache key of a pilot's one-time phone-check number.
func nonceKey(pilotID string) string { return "pi-nonce:" + pilotID }

// deviceCheckStatus tells the pilot app whether a check is due, with a fresh one-time number.
func (s *Service) deviceCheckStatus(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	nonce := base64.RawURLEncoding.EncodeToString(b)
	if err := s.Cache.Set(r.Context(), nonceKey(p.ID), []byte(nonce), nonceValidFor); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var until *time.Time
	var verdict string
	_ = s.Pool.QueryRow(r.Context(), `SELECT device_ok_until, device_verdict FROM pilots WHERE user_id::text = $1`, p.ID).Scan(&until, &verdict)
	due := until == nil || time.Until(*until) < 4*time.Hour // refresh a little early, during the shift
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"mode": s.deviceCheckMode(), "nonce": nonce, "due": due, "valid_until": until, "last_result": verdict})
}

// submitDeviceCheck receives the app's Play Integrity statement and records the result.
func (s *Service) submitDeviceCheck(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var req struct {
		Platform string `json:"platform"` // android or ios
		Token    string `json:"token"`    // Play Integrity token (Android)
		Nonce    string `json:"nonce"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if !s.Limiter.Allow(r.Context(), "device-check:"+p.ID, 10, time.Hour) {
		httpx.WriteError(w, r, httpx.TooMany("Too many checks. Please wait a little."))
		return
	}
	// The one-time number must be the one just given to this pilot (stops replaying an old statement).
	stored, err := s.Cache.Get(r.Context(), nonceKey(p.ID))
	if err != nil || req.Nonce == "" || string(stored) != req.Nonce {
		httpx.WriteError(w, r, httpx.Conflict("nonce_expired", "The check took too long. Please try again."))
		return
	}
	_ = s.Cache.Delete(r.Context(), nonceKey(p.ID))

	var v integrity.Verdict
	notSetUp := false // the owner has not added the Google key: never the pilot's fault
	switch req.Platform {
	case "ios":
		// Apple's App Attest is not connected yet: iPhones get the location checks only.
		v = integrity.Verdict{OK: true, Detail: "iPhone: location checks only"}
	case "android":
		ver, err := s.verifier()
		if errors.Is(err, integrity.ErrNotSetUp) {
			v = integrity.Verdict{OK: s.deviceCheckMode() != "required", Detail: "not checked: Play Integrity is not set up on the server"}
			notSetUp = true
			break
		}
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		v, err = ver.Verify(r.Context(), s.Settings.Text("pilots.android_package"), req.Token, req.Nonce)
		if err != nil {
			// Google could not be reached: do not punish the pilot; ask them to retry later.
			slog.WarnContext(r.Context(), "play integrity check failed to run", "err", err)
			httpx.WriteError(w, r, &httpx.Error{Status: 503, Code: "check_unavailable", Message: "The phone check is not available right now. Try again in a few minutes."})
			return
		}
	default:
		httpx.WriteError(w, r, httpx.BadRequest("invalid_platform", "platform must be android or ios"))
		return
	}
	if v.OK {
		_, err = s.Pool.Exec(r.Context(), `UPDATE pilots SET device_ok_until = $2, device_verdict = $3, device_checked_at = now() WHERE user_id::text = $1`,
			p.ID, time.Now().Add(deviceCheckValidFor), v.Detail)
	} else {
		_, err = s.Pool.Exec(r.Context(), `UPDATE pilots SET device_ok_until = NULL, device_verdict = $2, device_checked_at = now() WHERE user_id::text = $1`, p.ID, v.Detail)
		if err == nil && !notSetUp {
			s.flagPilot(r.Context(), p.ID, "device_check_failed", nil, nil, nil, v.Detail)
		}
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"passed": v.OK, "result": v.Detail})
}

// truncate shortens s to at most n bytes without cutting a character in half.
func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && (s[n]&0xC0) == 0x80 {
		n--
	}
	return s[:n]
}
