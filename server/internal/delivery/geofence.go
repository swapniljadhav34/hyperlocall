package delivery

// Geofences for the two handovers. A pilot may pick an order up only within
// delivery.pickup_radius_m of the store (or a parcel's pickup point), and finish it only within
// delivery.handover_radius_m of the drop (both 100 m by default); further away is refused and
// recorded as a location warning. When GPS is wrong but the pilot is really there, an ops admin
// issues a single-use override for that order, pilot and leg
// (POST /v1/admin/orders/{id}/geofence-override); the pilot sends it as geofence_override_token and
// it is used up in the same transaction as the handover.

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/geo"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/tracking"
)

// Handover legs.
const (
	LegPickup = "pickup"
	LegDrop   = "drop"
)

// overrideTTL is how long an override token works.
const overrideTTL = 15 * time.Minute

var overrideTokenRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

// hashOverride is how an override token is stored.
func hashOverride(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// WithinRadius reports whether two points are at most radius metres apart, and the distance.
func WithinRadius(a, b geo.LatLng, radiusM int64) (bool, int) {
	d := int(geo.DistanceM(a, b))
	return int64(d) <= radiusM, d
}

// near checks that the pilot is close to a point: a fresh location within the radius setting, and
// no warning in the last minutes. Further away is refused and recorded with flagKind.
func (s *Service) near(ctx context.Context, pilotID, orderID string, point geo.LatLng, radiusKey, flagKind, refusal string) (*tracking.Location, int, error) {
	var recent bool
	if err := s.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pilot_location_flags WHERE pilot_id::text = $1 AND cleared_at IS NULL
		AND created_at > now() - make_interval(mins => $2::int))`, pilotID, s.Settings.Int("delivery.block_after_flag_minutes")).Scan(&recent); err != nil {
		return nil, 0, err
	}
	if recent {
		return nil, 0, httpx.Conflict("location_check", "A location warning was just recorded. Please call pilot support to finish this.")
	}
	loc, err := s.Tracking.Get(ctx, pilotID)
	if err != nil {
		return nil, 0, err
	}
	if loc == nil {
		return nil, 0, httpx.Conflict("location_needed", "We cannot see your location. Turn location on and try again.")
	}
	ok, d := WithinRadius(geo.LatLng{Lat: loc.Lat, Lng: loc.Lng}, point, s.Settings.Int(radiusKey))
	if !ok {
		lat, lng := loc.Lat, loc.Lng
		s.flagPilot(ctx, pilotID, flagKind, &orderID, &lat, &lng, "tried to hand over "+strconv.Itoa(d)+" m away")
		return nil, 0, httpx.Conflict(flagKind, refusal)
	}
	return loc, d, nil
}

// atPickup checks the pilot is at the store (or a parcel's pickup point).
func (s *Service) atPickup(ctx context.Context, pilotID, orderID string) error {
	var p geo.LatLng
	err := s.Pool.QueryRow(ctx, `SELECT ST_Y(coalesce(o.pickup_location, st.location)::geometry), ST_X(coalesce(o.pickup_location, st.location)::geometry)
		FROM orders o LEFT JOIN stores st ON st.id = o.store_id WHERE o.id::text = $1 AND o.pilot_id::text = $2`, orderID, pilotID).Scan(&p.Lat, &p.Lng)
	if db.IsNoRows(err) {
		return httpx.NotFound("Order not found.")
	}
	if err != nil {
		return err
	}
	_, _, err = s.near(ctx, pilotID, orderID, p, "delivery.pickup_radius_m", "far_from_pickup", "You are not at the pickup point yet.")
	return err
}

// useOverride uses up an override token for this order, pilot and leg inside tx.
func useOverride(ctx context.Context, tx pgx.Tx, pilotID, orderID, leg, token string) error {
	token = strings.TrimSpace(token)
	bad := httpx.Forbidden("This location override is not valid. Ask pilot support for a new one.")
	if !overrideTokenRe.MatchString(token) {
		return bad
	}
	tag, err := tx.Exec(ctx, `UPDATE geofence_overrides SET used_at = now() WHERE token_hash = $1 AND order_id::text = $2 AND pilot_id::text = $3
		AND leg = $4 AND used_at IS NULL AND expires_at > now()`, hashOverride(token), orderID, pilotID, leg)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return bad
	}
	return nil
}

// GeofenceOverrideIn is the body of POST /v1/admin/orders/{id}/geofence-override.
type GeofenceOverrideIn struct {
	// Leg is pickup or drop.
	Leg string `json:"leg"`
	// Reason is why GPS is not trusted this time (kept in the audit log).
	Reason string `json:"reason"`
}

// GeofenceOverride is an issued override (the token is shown once).
type GeofenceOverride struct {
	GeofenceOverrideToken string    `json:"geofence_override_token"`
	OrderID               string    `json:"order_id"`
	PilotID               string    `json:"pilot_id"`
	Leg                   string    `json:"leg"`
	ExpiresAt             time.Time `json:"expires_at"`
}

// adminGeofenceOverride issues a single-use override for the order's current pilot. The token is
// also pushed to the pilot's app.
func (s *Service) adminGeofenceOverride(w http.ResponseWriter, r *http.Request) {
	var in GeofenceOverrideIn
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if in.Leg != LegPickup && in.Leg != LegDrop {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_leg", "leg is pickup or drop."))
		return
	}
	if len(in.Reason) < 3 || len(in.Reason) > 300 {
		httpx.WriteError(w, r, httpx.Unprocessable("reason_required", "Say why the location check is overridden."))
		return
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	a := auth.MustPrincipal(r)
	out := GeofenceOverride{GeofenceOverrideToken: hex.EncodeToString(raw), OrderID: r.PathValue("id"), Leg: in.Leg,
		ExpiresAt: time.Now().Add(overrideTTL).UTC().Truncate(time.Second)}
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		var pilot *string
		var status string
		err := tx.QueryRow(r.Context(), `SELECT pilot_id::text, status FROM orders WHERE id::text = $1 FOR UPDATE`, out.OrderID).Scan(&pilot, &status)
		if db.IsNoRows(err) {
			return httpx.NotFound("Order not found.")
		}
		if err != nil {
			return err
		}
		if pilot == nil {
			return httpx.Conflict("no_pilot", "No pilot has this order.")
		}
		open := (in.Leg == LegPickup && status == "ready") || (in.Leg == LegDrop && (status == "picked_up" || status == "arriving"))
		if !open {
			return httpx.Conflict("wrong_stage", "The order is not at that handover now.")
		}
		out.PilotID = *pilot
		if _, err := tx.Exec(r.Context(), `INSERT INTO geofence_overrides (token_hash, order_id, pilot_id, leg, reason, issued_by, expires_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`, hashOverride(out.GeofenceOverrideToken), out.OrderID, out.PilotID, in.Leg, in.Reason,
			"admin:"+a.ID, out.ExpiresAt); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "geofence_override", Entity: "order",
			EntityID: out.OrderID, After: map[string]any{"leg": in.Leg, "pilot_id": out.PilotID, "reason": in.Reason, "expires_at": out.ExpiresAt}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	s.RT.Publish(r.Context(), "pilot:"+out.PilotID, "geofence.override", out)
	httpx.WriteJSON(w, http.StatusCreated, out)
}
