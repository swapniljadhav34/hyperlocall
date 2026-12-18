// Package delivery is the pilot's side of an order and the safety around it (MASTER_PROMPT 3.1,
// 5.3, 5.6, 5.16.3 and 5.17):
//
//   - offers (accept, decline), jobs, pickup with the store's code, delivery with the customer's
//     code, refusal at the door, return pickups and the store taking refused goods back;
//   - live location over the WebSocket or HTTP, with fake-GPS and impossible-jump checks, the
//     "arriving" step, and the privacy window (customers see the pilot only from pickup to delivery);
//   - the daily phone check (Google Play Integrity);
//   - cash held by pilots, the cash limit and deposits confirmed by the store;
//   - SOS alerts for the ops team;
//   - in-app calls between the people of one live order, with no phone numbers shown;
//   - which live channels each person may join (realtime.Authorizer).
package delivery

import (
	"context"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/cache"
	"hyperlocall/internal/db"
	"hyperlocall/internal/dispatch"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/integrity"
	"hyperlocall/internal/logistics"
	"hyperlocall/internal/maps"
	"hyperlocall/internal/notify"
	"hyperlocall/internal/orders"
	"hyperlocall/internal/perms"
	"hyperlocall/internal/pilots"
	"hyperlocall/internal/pricecfg"
	"hyperlocall/internal/realtime"
	"hyperlocall/internal/routing"
	"hyperlocall/internal/settings"
	"hyperlocall/internal/tracking"
)

// init registers the delivery and pilot-safety settings, and the safety check for going online.
func init() {
	g := "Pilot safety"
	n := func(key, unit, def string, lo, hi int64, label, help string) settings.Def {
		return settings.Def{Key: key, Group: g, Kind: settings.KindNumber, Unit: unit, Default: def, Min: lo, Max: hi, Label: label, Help: help}
	}
	settings.Register(
		settings.Def{Key: "pilots.device_check", Group: g, Kind: settings.KindChoice, Default: "warn", Options: []string{"off", "warn", "required"},
			NotInProduction: []string{"off"},
			Label:           "Daily phone check (Play Integrity)", Help: "required: pilots must pass it to go online. warn: a failed check is recorded for support."},
		settings.Def{Key: "pilots.android_package", Group: g, Kind: settings.KindText, Default: "", Pattern: `^([a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)+)?$`,
			PatternHelp: "an Android package name like com.example.pilot", Label: "Pilot app package name",
			Help: "Set by the owner: the pilot app's applicationId on Google Play. Not built in."},
		settings.Def{Key: "pilots.play_integrity_json", Group: g, Kind: settings.KindSecret, Label: "Google service account for Play Integrity",
			Help: "The JSON key of a service account allowed to decode Play Integrity tokens."},
		n("pilots.max_speed_kmh", "km/h", "150", 30, 400, "Fastest believable speed", "A location further from the last one than this speed allows is refused as fake."),
		n("delivery.handover_radius_m", "metres", "100", 30, 5000, "Deliver only this close to the drop", "Marking delivered or refused further away is refused and recorded (ops can issue a one-time override)."),
		n("delivery.pickup_radius_m", "metres", "100", 30, 5000, "Pick up only this close to the store", "Marking picked up further from the store (or a parcel's pickup point) is refused and recorded (ops can issue a one-time override)."),
		settings.Def{Key: "delivery.otp_required_above_paise", Group: g, Kind: settings.KindNumber, Unit: "paise", Default: "100000", Min: 0, Max: 100_000_000,
			Label: "Delivery code always needed from", Help: "Orders worth this much or more always need the customer's 4-digit code at the door; below it a prepaid order may be left at the door with a photo. 100000 paise = ₹1,000."},
		n("delivery.arriving_m", "metres", "300", 50, 3000, "Arriving distance", "The customer sees \"arriving\" when the pilot is this close."),
		n("delivery.block_after_flag_minutes", "minutes", "10", 0, 240, "No delivery right after a location warning for", ""),
		n("pilots.location_flags_retention_days", "days", "90", 7, 3650, "Keep location warnings for", "Older cleared warnings are deleted (DPDP retention). (Lawyer)"),
		settings.Def{Key: "safety.emergency_number", Group: g, Kind: settings.KindText, Default: "112", Pattern: `^[0-9]{3,12}$`, PatternHelp: "digits only",
			Label: "Emergency number shown with SOS", Help: "112 is India's emergency number."},
		settings.Def{Key: "calls.turn_urls", Group: "Calls", Kind: settings.KindText, Default: "", MaxLength: 500,
			Pattern: `^((turns?|stun):[A-Za-z0-9.\-:?=_]+)?(,(turns?|stun):[A-Za-z0-9.\-:?=_]+)*$`, PatternHelp: "comma-separated turn:, turns: or stun: URLs",
			Label: "TURN servers for in-app calls", Help: "Our coturn on the VM, for example turns:turn.hyperlocall.in:5349."},
		settings.Def{Key: "calls.turn_secret", Group: "Calls", Kind: settings.KindSecret, Label: "TURN shared secret", Help: "The static-auth-secret of coturn (at least 16 characters)."},
		settings.Def{Key: "calls.max_minutes", Group: "Calls", Kind: settings.KindNumber, Unit: "minutes", Default: "15", Min: 1, Max: 120,
			Label: "Longest in-app call", Help: "Call credentials stop working after this long."},
	)
	pilots.RegisterOnlineCheck(onlineCheck)
}

// onlineCheck refuses going online with too many uncleared warnings, or without a valid phone check
// when it is required.
func onlineCheck(ctx context.Context, q db.Querier, pilotID string) (string, error) {
	var flags, limit int64
	var mode string
	var deviceOK bool
	if err := q.QueryRow(ctx, `SELECT (SELECT count(*) FROM pilot_location_flags WHERE pilot_id::text = $1 AND cleared_at IS NULL AND created_at > now() - interval '24 hours'),
		coalesce((SELECT value FROM platform_settings WHERE key = 'pilots.location_flags_limit'), '3')::bigint,
		coalesce((SELECT value FROM platform_settings WHERE key = 'pilots.device_check'), 'warn'),
		coalesce((SELECT device_ok_until > now() FROM pilots WHERE user_id::text = $1), false)`, pilotID).Scan(&flags, &limit, &mode, &deviceOK); err != nil {
		return "", err
	}
	if flags >= limit {
		return "Your account is paused after location warnings. Please contact pilot support.", nil
	}
	if mode == "required" && !deviceOK {
		return "Do the daily phone check in the pilot app before going online.", nil
	}
	return "", nil
}

// Service holds what delivery needs.
type Service struct {
	// Pool is the database.
	Pool *pgxpool.Pool
	// Settings holds the delivery settings.
	Settings *settings.Store
	// Tokens checks sign-in.
	Tokens *auth.Tokens
	// Notify sends the "incoming call" push so a call rings with the app in the background (nil = live channel only).
	Notify *notify.Engine
	// Orders runs the order lifecycle (pickup, delivery, refusal).
	Orders *orders.Service
	// Dispatch answers offers and assigns pilots.
	Dispatch *dispatch.Service
	// Logistics handles a parcel's pickup photos and helpers, its stops and payment at the door.
	Logistics *logistics.Service
	// Tracking holds live locations and trails.
	Tracking tracking.Store
	// RT sends live updates.
	RT realtime.Publisher
	// Cache keeps phone-check nonces.
	Cache cache.Cache
	// Limiter limits SOS, calls and phone checks per person.
	Limiter *httpx.Limiter
	// Maps draws the road of a declared route.
	Maps *maps.Service
	// Roads gives riding times (OSRM, or the estimate) for ETAs and the learning of ETA factors.
	Roads *routing.Client
	// Pricing gives travel speeds for ETAs.
	Pricing *pricecfg.Store
	// Integrity checks Play Integrity tokens (nil = Google with the key from the settings).
	Integrity integrity.Verifier
	// TrustProxy makes ClientIP read X-Forwarded-For (behind Caddy only).
	TrustProxy bool
}

// Routes registers the delivery endpoints.
func (s *Service) Routes(mux *http.ServeMux) {
	pilot := s.Tokens.Require([]string{auth.KindPilot})
	h := func(f http.HandlerFunc) http.Handler { return pilot(f) }
	mux.Handle("GET /v1/pilot/offers", h(s.listOffers))
	mux.Handle("GET /v1/pilot/demand", h(s.demand))
	mux.Handle("POST /v1/pilot/offers/{id}/accept", h(s.acceptOffer))
	mux.Handle("POST /v1/pilot/offers/{id}/decline", h(s.declineOffer))
	mux.Handle("GET /v1/pilot/jobs", h(s.listJobs))
	mux.Handle("GET /v1/pilot/jobs/{id}", h(s.jobDetail))
	mux.Handle("GET /v1/pilot/jobs/{id}/route", h(s.jobRoute))
	mux.Handle("POST /v1/pilot/jobs/{id}/pickup", h(s.pickUp))
	mux.Handle("POST /v1/pilot/jobs/{id}/deliver", h(s.deliver))
	mux.Handle("POST /v1/pilot/jobs/{id}/refused", h(s.refused))
	mux.Handle("POST /v1/pilot/jobs/{id}/back-at-store", h(s.pilotBackAtStore))
	mux.Handle("POST /v1/pilot/jobs/{id}/stops/{seq}", h(s.stopDone))
	mux.Handle("POST /v1/pilot/jobs/{id}/rto", h(s.rtoStart))
	mux.Handle("POST /v1/pilot/jobs/{id}/rto/done", h(s.rtoDone))
	mux.Handle("POST /v1/pilot/jobs/{id}/collect", h(s.collectAtDoor))
	mux.Handle("GET /v1/pilot/returns", h(s.myReturns))
	mux.Handle("GET /v1/pilot/returns/available", h(s.availableReturns))
	mux.Handle("POST /v1/pilot/returns/{id}/claim", h(s.claimReturn))
	mux.Handle("POST /v1/pilot/returns/{id}/pickup", h(s.pickUpReturn))
	mux.Handle("POST /v1/pilot/returns/{id}/handover", h(s.handOverReturn))
	mux.Handle("POST /v1/pilot/location", h(s.postLocation))
	mux.Handle("GET /v1/pilot/device-check", h(s.deviceCheckStatus))
	mux.Handle("POST /v1/pilot/device-check", h(s.submitDeviceCheck))
	mux.Handle("GET /v1/pilot/cash", h(s.myCash))
	mux.Handle("POST /v1/pilot/cash/deposits", h(s.createDeposit))
	mux.Handle("GET /v1/pilot/trips", h(s.listTrips))
	mux.Handle("POST /v1/pilot/trips", h(s.declareTrip))
	mux.Handle("POST /v1/pilot/trips/{id}/cancel", h(s.cancelTrip))

	partner := s.Tokens.Require([]string{auth.KindPartner})
	mux.Handle("GET /v1/partner/cash-deposits", partner(http.HandlerFunc(s.storeDeposits)))
	mux.Handle("POST /v1/partner/cash-deposits/{id}/{decision}", partner(http.HandlerFunc(s.decideDeposit)))
	mux.Handle("POST /v1/partner/orders/{id}/back-at-store", partner(http.HandlerFunc(s.backAtStore)))

	customer := s.Tokens.Require([]string{auth.KindCustomer})
	mux.Handle("GET /v1/orders/{id}/track", customer(http.HandlerFunc(s.track)))

	anyone := s.Tokens.Require([]string{auth.KindCustomer, auth.KindPilot, auth.KindPartner})
	mux.Handle("POST /v1/sos", anyone(http.HandlerFunc(s.raiseSOS)))
	mux.Handle("POST /v1/pilot/sos", s.Tokens.Require([]string{auth.KindPilot})(http.HandlerFunc(s.raiseSOS)))
	mux.Handle("GET /v1/me/safety-contacts", anyone(http.HandlerFunc(s.safetyContacts)))
	mux.Handle("PUT /v1/me/safety-contacts", anyone(http.HandlerFunc(s.setSafetyContacts)))
	mux.Handle("POST /v1/calls", anyone(http.HandlerFunc(s.startCall)))
	mux.Handle("POST /v1/calls/{id}/signal", anyone(http.HandlerFunc(s.signalCall)))
	mux.Handle("GET /v1/calls/{id}/ice", anyone(http.HandlerFunc(s.callICE)))

	mux.Handle("POST /v1/admin/orders/{id}/assign", perms.AdminRoute(s.Tokens, perms.AdminDispatchAct)(http.HandlerFunc(s.adminAssign)))
	mux.Handle("POST /v1/admin/orders/{id}/geofence-override", perms.AdminRoute(s.Tokens, perms.AdminDispatchAct)(http.HandlerFunc(s.adminGeofenceOverride)))
	mux.Handle("GET /v1/admin/live/pilots", perms.AdminRoute(s.Tokens, perms.AdminReadOnly)(http.HandlerFunc(s.adminLivePilots)))
	mux.Handle("GET /v1/admin/sos", perms.AdminRoute(s.Tokens, perms.AdminReadOnly)(http.HandlerFunc(s.adminListSOS)))
	mux.Handle("POST /v1/admin/sos/{id}/{action}", perms.AdminRoute(s.Tokens, perms.AdminDispatchAct)(http.HandlerFunc(s.adminSOSAction)))
	mux.Handle("GET /v1/admin/pilots/{id}/flags", perms.AdminRoute(s.Tokens, perms.AdminReadOnly)(http.HandlerFunc(s.adminFlags)))
	mux.Handle("POST /v1/admin/pilot-flags/{id}/clear", perms.AdminRoute(s.Tokens, perms.AdminPilotSafety)(http.HandlerFunc(s.adminClearFlag)))
	mux.Handle("GET /v1/admin/cash-deposits", perms.AdminRoute(s.Tokens, perms.AdminMoneyView)(http.HandlerFunc(s.adminDeposits)))
	mux.Handle("POST /v1/admin/cash-deposits/{id}/{decision}", s.Tokens.Require([]string{auth.KindAdmin}, auth.RoleFinance)(http.HandlerFunc(s.financeDecideDeposit)))
}

// ip returns the caller's address.
func (s *Service) ip(r *http.Request) string { return httpx.ClientIP(r, s.TrustProxy) }

// uuidPattern matches a UUID in text form (channel ids are checked before any query).
var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// Authorize decides whether p may listen to a live channel. Each person may join only their own
// channels: their pilot, store or user channel, their own orders (customer, assigned pilot), and
// calls they are in.
// Admins with console access may watch orders and the live board.
func (s *Service) Authorize(ctx context.Context, p auth.Principal, channel string) bool {
	kind, id, ok := strings.Cut(channel, ":")
	if !ok {
		return false
	}
	if kind == "admin" {
		return id == "live" && p.Kind == auth.KindAdmin && (p.Role == auth.RoleOwner || slices.Contains(perms.AdminRolesFor(perms.AdminReadOnly), p.Role))
	}
	if !uuidPattern.MatchString(id) {
		return false
	}
	switch kind {
	case "pilot":
		return p.Kind == auth.KindPilot && p.ID == id
	case "store":
		return p.Kind == auth.KindPartner && p.StoreID == id
	case "user":
		return p.Kind != auth.KindAdmin && p.ID == id
	case "order":
		if p.Kind == auth.KindAdmin {
			return p.Role == auth.RoleOwner || slices.Contains(perms.AdminRolesFor(perms.AdminReadOnly), p.Role)
		}
		// The store follows its orders on its own store channel (which never carries the pilot's
		// position after pickup), so only the customer and the assigned pilot join an order channel.
		var yes bool
		err := s.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM orders WHERE id::text = $1 AND (
			($2 = 'customer' AND user_id::text = $3) OR ($2 = 'pilot' AND pilot_id::text = $3)))`,
			id, p.Kind, p.ID).Scan(&yes)
		return err == nil && yes
	case "call":
		_, _, err := s.callParty(ctx, p, id)
		return err == nil
	}
	return false
}
