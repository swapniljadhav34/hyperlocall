// Package dispatch decides which pilot carries each order, asking one pilot at a time.
//
// Who is asked, in order (see plan):
//
//  1. route      — pilots who announced "I travel A → B at this time" and whose road passes the
//     pickup and then the drop, within their corridor, in time. First chance for slower tiers.
//  2. same_route — pilots already riding with an order whose road passes both points ahead of them:
//     the new order rides along (stacking).
//  3. nearest    — the nearest free pilot. For slower tiers this only opens close to the promised time.
//
// Rules that hold in every path (MASTER_PROMPT 5.17 and 5.3):
//   - a pro-only order (high-value or open-box goods) is offered only to pro pilots, and
//     orders.AssignPilot refuses a standard pilot even for a manual assignment;
//   - a pro-only order rides with at most N other orders (setting);
//   - one live instant job per pilot: a pilot carrying an instant order gets no other offer;
//   - a pilot over the cash limit gets no cash order; a pilot with too many safety warnings, or
//     without a valid phone check when it is required, gets no offer;
//   - nobody delivers their own order;
//   - fairness: pilots who were asked very recently go behind others close by, and the number of
//     well-paid jobs one pilot may take per hour is capped.
//
// Every offer waits for an answer (accept, decline or timeout) before the next pilot is asked. The
// database refuses a second open offer for one order or one pilot.
package dispatch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/db"
	"hyperlocall/internal/geo"
	"hyperlocall/internal/jobs"
	"hyperlocall/internal/pricecfg"
	"hyperlocall/internal/pricing"
	"hyperlocall/internal/realtime"
	"hyperlocall/internal/routing"
	"hyperlocall/internal/settings"
	"hyperlocall/internal/tracking"
)

// init registers the dispatch settings (MASTER_PROMPT Appendix B, "Delivery" and "Pro pilots").
func init() {
	g := "Delivery"
	n := func(key, unit, def string, lo, hi int64, label, help string) settings.Def {
		return settings.Def{Key: key, Group: g, Kind: settings.KindNumber, Unit: unit, Default: def, Min: lo, Max: hi, Label: label, Help: help}
	}
	settings.Register(
		n("dispatch.offer_seconds", "seconds", "30", 10, 300, "Time a pilot has to answer an offer", ""),
		n("pilots.day_from_hour", "hour", "7", 0, 23, "Day-only pilots ride from", "Pilots who chose day only get offers from this hour (India time)."),
		n("pilots.day_until_hour", "hour", "20", 1, 24, "Day-only pilots ride until", "No offers to day-only pilots from this hour on."),
		n("dispatch.route_offer_minutes", "minutes", "5", 1, 60, "Time a route pilot has to answer", "Route pilots plan ahead, so they get longer."),
		n("dispatch.retry_seconds", "seconds", "30", 5, 600, "Look again after", "When nobody fits, dispatch looks again after this long."),
		n("dispatch.first_radius_m", "metres", "3000", 300, 30000, "First search radius", "How far from the store the nearest-pilot search starts."),
		n("dispatch.radius_step_m", "metres", "500", 0, 10000, "Radius step", "Each round without a pilot widens the search by this much."),
		n("dispatch.max_radius_m", "metres", "8000", 300, 50000, "Largest search radius", ""),
		n("dispatch.max_rounds", "rounds", "20", 1, 200, "Rounds before ops are alerted", "After this many rounds without a pilot, ops see the order on the live board (dispatch keeps trying slowly)."),
		n("dispatch.stack_detour_m", "metres", "800", 100, 5000, "Stacking distance", "An order may ride along when its pickup and drop are this close to a pilot's road."),
		n("dispatch.h1_route_minutes", "minutes", "15", 0, 60, "1-hour orders: route pilots only for", "For this long after the store accepts, only route and riding pilots are asked."),
		n("dispatch.fallback_lead_minutes", "minutes", "75", 10, 600, "Slower tiers: open to all pilots", "This long before the promised time, the nearest free pilot may be asked too."),
		n("dispatch.pro_stack_max", "orders", "1", 0, 10, "Other orders with a pro-only order", "A pro-only order rides with at most this many other orders (5.17)."),
		n("dispatch.best_job_paise", "paise", "6000", 0, 10_000_000, "A well-paid job pays at least", "Used by the fairness cap. 6000 paise = ₹60."),
		n("dispatch.best_jobs_per_hour", "jobs", "4", 1, 100, "Well-paid jobs per pilot per hour", "Fairness: after this many in an hour, the next well-paid job goes to someone else first."),
		n("dispatch.recent_offer_penalty_m", "metres", "300", 0, 5000, "Fairness: recently asked pilots wait", "A pilot asked in the last 5 minutes counts as this much further away."),
		n("pilots.cash_limit_paise", "paise", "300000", 0, 100_000_000, "Most cash a pilot may hold", "Above this a pilot gets no cash orders until they deposit. 300000 paise = ₹3,000."),
		n("pilots.location_flags_limit", "warnings", "3", 1, 50, "Warnings before a pilot is paused", "Uncleared fake-location or phone-check warnings in 24 hours."),
		n("dispatch.max_load_g_bicycle", "grams", "8000", 0, 100000, "Bicycle carries at most", ""),
		n("dispatch.max_load_g_bike", "grams", "20000", 0, 200000, "Bike carries at most", ""),
		n("dispatch.max_load_g_three_wheeler", "grams", "500000", 0, 2000000, "Three-wheeler carries at most", ""),
		n("dispatch.max_load_g_mini_truck", "grams", "750000", 0, 5000000, "Mini truck carries at most", ""),
		n("pilots.cancel_leg_pay_paise", "paise", "1500", 0, 100000, "Pay for a ride to the store that was cancelled", "Pilots are always paid for legs ridden (5.16.6)."),
		n("pilots.trip_back_pay_paise", "paise", "1500", 0, 100000, "Pay for taking a refused order back", "Added to the delivery pay when the customer refuses at the door."),
		settings.Def{Key: "dispatch.incompatible_goods", Group: g, Kind: settings.KindText, Default: "chemical:food,chemical:medicine",
			Pattern: `^([a-z]+:[a-z]+)?(,[a-z]+:[a-z]+)*$`, PatternHelp: "pairs like chemical:food,chemical:medicine",
			Label: "Goods that never ride together", Help: "Pairs of goods classes (general, food, chemical, medicine) never stacked on one trip."},
	)
}

// incompatible returns the goods classes that may not ride with any of classes (both ways round).
func (s *Service) incompatible(classes []string) map[string]bool {
	out := map[string]bool{}
	for _, pair := range strings.Split(s.Settings.Text("dispatch.incompatible_goods"), ",") {
		a, b, ok := strings.Cut(strings.TrimSpace(pair), ":")
		if !ok {
			continue
		}
		for _, c := range classes {
			if c == a {
				out[b] = true
			}
			if c == b {
				out[a] = true
			}
		}
	}
	return out
}

// Service runs dispatch.
type Service struct {
	// Pool is the database.
	Pool *pgxpool.Pool
	// Settings holds the dispatch settings.
	Settings *settings.Store
	// Pricing gives pilot pay rates.
	Pricing *pricecfg.Store
	// Tracking holds live pilot locations.
	Tracking tracking.Store
	// RT sends live updates to apps.
	RT realtime.Publisher
	// AfterStatus runs at the end of every order.status job (notifications, package notify).
	AfterStatus func(ctx context.Context, raw json.RawMessage) error
	// OnOffer tells a pilot about an offer outside the app when the app is closed (package notify).
	OnOffer func(ctx context.Context, pilotID, offerID string, payoutPaise int64, seconds int)
}

// Tiers of the search.
const (
	TierRoute     = "route"
	TierSameRoute = "same_route"
	TierNearest   = "nearest"
	TierAdmin     = "admin"
)

// activeStatuses are the order statuses in which a pilot is responsible for an order.
const activeStatuses = `('accepted','packing','ready','picked_up','arriving','returning_to_sender')`

// job is an order as dispatch sees it.
type job struct {
	ID, Code, Status, Tier, UserID, StoreID, PayMethod, PayStatus, StoreName, DropArea string
	// Kind is goods or parcel (bookings and scrap pickups never reach dispatch).
	Kind string
	// Vehicle is the vehicle class a parcel needs ("" for goods: any vehicle that can carry it).
	Vehicle string
	// ParcelPay is a parcel's pilot pay fixed by its bill (helpers included).
	ParcelPay int64
	// Vehicles are the vehicles a goods order's categories allow (empty = any); GoodsClasses which
	// goods it carries; PerishableMin the longest it may be on the road (0 = not perishable).
	Vehicles, GoodsClasses []string
	PerishableMin          int
	// Direct is true when the customer or store pays the pilot directly (DECISIONS T46); the pilot's
	// pay is then DirectFare, the pilot's fees on the bill (without the tip).
	Direct     bool
	DirectFare int64
	PilotID    *string
	// Total is the bill; Paid is what is already paid (a size exchange is partly paid by the returned item).
	Total, Paid, Tip                  int64
	Pickup, Drop                      geo.LatLng
	WindowStart, WindowEnd, CreatedAt time.Time
	AcceptedAt                        *time.Time
	DistanceM, WeightG                int
	ProOnly, Rain, Surge              bool
	// Fulfilment is delivery or pickup (a pickup order never needs a pilot).
	Fulfilment string
}

// loadJob reads what dispatch needs about an order.
func loadJob(ctx context.Context, q db.Querier, id string) (*job, error) {
	var j job
	var addr, quote []byte
	// A parcel has no store: it is picked up from the sender's address with the vehicle they chose.
	err := q.QueryRow(ctx, `SELECT o.id::text, o.code, o.kind, o.status, o.tier, o.user_id::text, coalesce(o.store_id::text, ''), o.payment_method, o.payment_status,
			coalesce(s.name, 'Parcel pickup'), o.pilot_id::text, o.total_paise, o.paid_paise, o.tip_paise,
			ST_Y(coalesce(o.pickup_location, s.location)::geometry), ST_X(coalesce(o.pickup_location, s.location)::geometry),
			ST_Y(o.drop_location::geometry), ST_X(o.drop_location::geometry),
			o.window_start, o.window_end, o.created_at, o.accepted_at, o.distance_m, o.pro_only, o.address, o.quote,
			coalesce(l.weight_g, (SELECT sum(coalesce(p.weight_g, 0) * i.qty) FROM order_items i JOIN products p ON p.id = i.product_id
				WHERE i.order_id = o.id AND i.status IN ('ok','substituted')), 0)::int,
			coalesce(o.vehicle_class, ''), coalesce(l.pilot_pay_paise, 0),
			o.direct_pilot_pay, coalesce((o.quote->'settlement'->>'pilot_payout_paise')::bigint, 0),
			o.allowed_vehicles, o.goods_classes, o.perishable_minutes, o.fulfilment
		FROM orders o LEFT JOIN stores s ON s.id = o.store_id LEFT JOIN logistics_jobs l ON l.order_id = o.id
		WHERE o.id::text = $1 AND o.kind IN ('goods','parcel')`, id).
		Scan(&j.ID, &j.Code, &j.Kind, &j.Status, &j.Tier, &j.UserID, &j.StoreID, &j.PayMethod, &j.PayStatus, &j.StoreName, &j.PilotID, &j.Total, &j.Paid, &j.Tip,
			&j.Pickup.Lat, &j.Pickup.Lng, &j.Drop.Lat, &j.Drop.Lng, &j.WindowStart, &j.WindowEnd, &j.CreatedAt, &j.AcceptedAt, &j.DistanceM,
			&j.ProOnly, &addr, &quote, &j.WeightG, &j.Vehicle, &j.ParcelPay, &j.Direct, &j.DirectFare,
			&j.Vehicles, &j.GoodsClasses, &j.PerishableMin, &j.Fulfilment)
	if err != nil {
		return nil, err
	}
	if j.Kind == "parcel" && j.Direct {
		j.DirectFare = j.ParcelPay // a directly paid parcel: the pilot keeps the whole fare
	}
	// Only the area is shown on an offer: the full address (and never the phone) after accepting.
	var a struct {
		Line2 string `json:"line2"`
		City  string `json:"city"`
	}
	_ = json.Unmarshal(addr, &a)
	j.DropArea = a.Line2
	if j.DropArea == "" {
		j.DropArea = a.City
	}
	// Rain and surge pay follow the fees the customer was charged.
	var qt struct {
		Fees []struct {
			Type string `json:"type"`
		} `json:"fees"`
	}
	_ = json.Unmarshal(quote, &qt)
	for _, f := range qt.Fees {
		j.Rain = j.Rain || f.Type == string(pricing.FeeRain)
		j.Surge = j.Surge || f.Type == string(pricing.FeeSurge)
	}
	return &j, nil
}

// needsPilot reports whether an order is still waiting for a pilot.
func (j *job) needsPilot() bool {
	return j.PilotID == nil && j.Fulfilment != "pickup" && (j.Status == "accepted" || j.Status == "packing" || j.Status == "ready")
}

// cashToCollect is the cash a pilot will hold for this order (0 if not paid in cash). Part of a
// size exchange is already paid by the returned item.
func (j *job) cashToCollect() int64 {
	if j.PayMethod == pricing.PayCash && j.PayStatus == "collect_on_delivery" {
		return max(j.Total-j.Paid, 0)
	}
	return 0
}

// vehicleFits reports whether a pilot's vehicle may carry this order: a parcel goes on the class
// the customer chose and paid for (a bicycle parcel may also go by bike); goods go on a vehicle every
// item's category allows (bulky goods never on a bicycle), and a perishable order only on a vehicle
// fast enough to ride the distance within its time. The weight is checked separately.
func (j *job) vehicleFits(vehicle string) bool {
	if j.Vehicle != "" {
		return vehicle == j.Vehicle || (j.Vehicle == "bicycle" && vehicle == "bike")
	}
	if len(j.Vehicles) > 0 && !slices.Contains(j.Vehicles, vehicle) {
		return false
	}
	if j.PerishableMin > 0 && routing.RideSeconds(j.DistanceM, vehicle) > j.PerishableMin*60 {
		return false
	}
	return true
}

// plan returns which tiers may be asked right now, and when to look again if nobody fits.
func (s *Service) plan(j *job, now time.Time) (tiers []string, retry time.Duration) {
	fast := time.Duration(s.Settings.Int("dispatch.retry_seconds")) * time.Second
	if j.PerishableMin > 0 {
		// Perishable goods are never stacked or left waiting for a route: the nearest free pilot only.
		return []string{TierNearest}, fast
	}
	switch j.Tier {
	case pricing.TierInstant:
		// Instant orders are never stacked: the nearest free pilot only.
		return []string{TierNearest}, fast
	case pricing.TierH1:
		start := j.CreatedAt
		if j.AcceptedAt != nil {
			start = *j.AcceptedAt
		}
		window := time.Duration(s.Settings.Int("dispatch.h1_route_minutes")) * time.Minute
		if now.Sub(start) < window {
			return []string{TierRoute, TierSameRoute}, min(fast, window-now.Sub(start)+time.Second)
		}
		return []string{TierRoute, TierSameRoute, TierNearest}, fast
	default: // h4, same_day, scheduled: route pilots first; anyone close to the promised time
		openAt := j.WindowEnd.Add(-time.Duration(s.Settings.Int("dispatch.fallback_lead_minutes")) * time.Minute)
		if now.Before(openAt) {
			return []string{TierRoute, TierSameRoute}, min(5*time.Minute, openAt.Sub(now)+time.Second)
		}
		return []string{TierRoute, TierSameRoute, TierNearest}, fast
	}
}

// offerTTL is how long a pilot has to answer an offer of a tier.
func (s *Service) offerTTL(tier string) time.Duration {
	if tier == TierRoute {
		return time.Duration(s.Settings.Int("dispatch.route_offer_minutes")) * time.Minute
	}
	return time.Duration(s.Settings.Int("dispatch.offer_seconds")) * time.Second
}

// candidate is one pilot who could take the order.
type candidate struct {
	PilotID   string
	Vehicle   string
	TripID    string // "" = no trip yet (nearest tier)
	Tier      string
	TripUsed  int
	DistanceM int // nearest: pilot to pickup; route: the detour
	Score     float64
}

// eligibleSQL keeps pilots who may be asked about this order at all. Parameters:
// $1 order id, $2 cash to collect, $3 cash limit, $4 warnings limit, $5 the order's customer,
// $6 pro-only, $7 phone check required.
const eligibleSQL = `p.onboarding = 'approved'
	AND p.user_id::text <> $5
	AND (p.tier = 'pro' OR NOT $6::bool)
	AND NOT EXISTS (SELECT 1 FROM dispatch_offers d WHERE d.order_id::text = $1 AND d.pilot_id = p.user_id)
	AND NOT EXISTS (SELECT 1 FROM dispatch_offers d WHERE d.pilot_id = p.user_id AND d.status = 'offered')
	AND ($2::bigint = 0 OR ` + pilotCashSQL + ` + $2::bigint <= $3::bigint)
	AND (SELECT count(*) FROM pilot_location_flags f WHERE f.pilot_id = p.user_id AND f.cleared_at IS NULL
		AND f.created_at > now() - interval '24 hours') < $4::int
	AND (NOT $7::bool OR p.device_ok_until > now())
	AND NOT EXISTS (SELECT 1 FROM orders busy WHERE busy.pilot_id = p.user_id AND busy.tier = 'instant' AND busy.status IN ` + activeStatuses + `)
	AND ` + pilotServiceSQL

// pilotCashSQL is the cash a pilot (p.user_id) holds or will hold: cash collected and not yet
// confirmed as deposited, plus the cash still to collect on cash orders already assigned to them
// (otherwise a pilot could take several cash orders at once and pass the limit).
const pilotCashSQL = `((SELECT coalesce(sum(c.amount_paise), 0) FROM cash_collections c LEFT JOIN cash_deposits dep ON dep.id = c.deposit_id
		WHERE c.pilot_id = p.user_id AND (c.deposit_id IS NULL OR dep.status <> 'confirmed'))
	+ (SELECT coalesce(sum(greatest(a.total_paise - a.paid_paise, 0)), 0) FROM orders a
		WHERE a.pilot_id = p.user_id AND a.payment_method = 'cash' AND a.payment_status = 'collect_on_delivery' AND a.status IN ` + activeStatuses + `))`

// eligible returns eligibleSQL plus the token cut-off: when a job costs tokens (dispatch fee plus,
// for a directly paid ride, its GST), a pilot whose free tokens (tokens − holds) would fall below the
// minimum after this job's hold is not asked. A fee coupon is applied only on accept, so here the
// full fee is counted. The numbers are int64 values written in as plain integers, never as text.
func (s *Service) eligible(j *job) string {
	fee, minimum := s.jobTokens(j, ""), s.Settings.Int("pilots.min_credit_paise")
	sql := eligibleSQL + choiceSQL(j, time.Now(), int(s.Settings.Int("pilots.day_from_hour")), int(s.Settings.Int("pilots.day_until_hour")))
	if fee <= 0 {
		return sql
	}
	return sql + fmt.Sprintf(`
	AND p.credit_paise - (SELECT coalesce(sum(h.amount_paise), 0) FROM token_holds h
		WHERE h.holder_kind = 'pilot' AND h.holder_id = p.user_id AND h.status = 'held') - %d >= %d`, fee, minimum)
}

// choiceSQL adds the pilot's own ride choices (G11): day only (no offers outside the day hours,
// India time), shop to home only (no parcels, returns or scrap) and heading home (only a job whose
// drop is nearer home than its pickup, where the pilot will be). Numbers are written as literals.
func choiceSQL(j *job, now time.Time, dayFrom, dayUntil int) string {
	var b strings.Builder
	if h := now.In(time.FixedZone("IST", 5*3600+1800)).Hour(); h < dayFrom || h >= dayUntil {
		b.WriteString("\n\tAND NOT p.day_only")
	}
	if j.Kind != "goods" {
		b.WriteString("\n\tAND NOT p.shop_to_home_only")
	}
	if j.Pickup.Valid() && j.Drop.Valid() {
		home := `ST_SetSRID(ST_MakePoint(p.home_lng, p.home_lat), 4326)::geography`
		fmt.Fprintf(&b, "\n\tAND (NOT p.heading_home OR p.home_lat IS NULL OR ST_Distance(%s, ST_SetSRID(ST_MakePoint(%f, %f), 4326)::geography) < ST_Distance(%s, ST_SetSRID(ST_MakePoint(%f, %f), 4326)::geography))",
			home, j.Drop.Lng, j.Drop.Lat, home, j.Pickup.Lng, j.Pickup.Lat)
	}
	return b.String()
}

// eligibleArgs returns the parameters $1–$7 of eligibleSQL for a job.
func (s *Service) eligibleArgs(j *job) []any {
	return []any{j.ID, j.cashToCollect(), s.Settings.Int("pilots.cash_limit_paise"), s.Settings.Int("pilots.location_flags_limit"),
		j.UserID, j.ProOnly, s.Settings.Text("pilots.device_check") == "required"}
}

// maxLoad is the most a vehicle class may carry, in grams.
func (s *Service) maxLoad(vehicle string) int {
	return int(s.Settings.Int("dispatch.max_load_g_" + vehicle))
}

// routeCandidates finds trips whose road passes the pickup and then the drop: announced routes
// (tier route) or pilots already riding with orders (tier same_route).
func (s *Service) routeCandidates(ctx context.Context, j *job, tier string) ([]candidate, error) {
	filter := `t.kind = 'declared' AND ST_DWithin(t.path, pick.g, t.corridor_m) AND ST_DWithin(t.path, dropp.g, t.corridor_m)`
	if tier == TierSameRoute {
		filter = `t.kind = 'live' AND t.used_orders > 0 AND p.status = 'online'
			AND ST_DWithin(t.path, pick.g, $12::int) AND ST_DWithin(t.path, dropp.g, $12::int)`
	}
	args := append(s.eligibleArgs(j), j.Pickup.Lat, j.Pickup.Lng, j.Drop.Lat, j.Drop.Lng, s.Settings.Int("dispatch.stack_detour_m"))
	rows, err := s.Pool.Query(ctx, `WITH pick AS (SELECT ST_SetSRID(ST_MakePoint($9, $8), 4326)::geography AS g),
			dropp AS (SELECT ST_SetSRID(ST_MakePoint($11, $10), 4326)::geography AS g)
		SELECT t.id::text, t.pilot_id::text, p.vehicle_class, t.kind, t.depart_at, t.arrive_by, t.used_orders, t.path_polyline,
			ST_Distance(t.path, pick.g)::int, ST_Distance(t.path, dropp.g)::int,
			ST_LineLocatePoint(t.path::geometry, pick.g::geometry), ST_LineLocatePoint(t.path::geometry, dropp.g::geometry),
			EXISTS (SELECT 1 FROM orders x WHERE x.trip_id = t.id AND x.pro_only AND x.status IN `+activeStatuses+`),
			p.rating_avg_x100,
			EXISTS (SELECT 1 FROM orders x WHERE x.trip_id = t.id AND x.perishable_minutes > 0 AND x.status IN `+activeStatuses+`),
			coalesce((SELECT array_agg(DISTINCT c) FROM orders x, unnest(x.goods_classes) c WHERE x.trip_id = t.id AND x.status IN `+activeStatuses+`), '{}')
		FROM trips t JOIN pilots p ON p.user_id = t.pilot_id, pick, dropp
		WHERE t.status IN ('planned','active') AND t.arrive_by > now() AND t.used_orders < t.capacity_orders
		  AND $12::int > 0 -- the stacking distance; named here too so its type is known for the route tier
		  AND `+filter+` AND `+s.eligible(j)+`
		ORDER BY ST_Distance(t.path, pick.g) + ST_Distance(t.path, dropp.g) LIMIT 40`, args...)
	if err != nil {
		return nil, err
	}
	type row struct {
		c                  candidate
		kind, polyline     string
		depart, arrive     time.Time
		dPick, dDrop       int
		pickFrac, dropFrac float64
		hasPro             bool
		rating             int
		hasPerishable      bool
		classes            []string
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
		var x row
		return x, r.Scan(&x.c.TripID, &x.c.PilotID, &x.c.Vehicle, &x.kind, &x.depart, &x.arrive, &x.c.TripUsed, &x.polyline,
			&x.dPick, &x.dDrop, &x.pickFrac, &x.dropFrac, &x.hasPro, &x.rating, &x.hasPerishable, &x.classes)
	})
	if err != nil {
		return nil, err
	}
	now := time.Now()
	proMax := int(s.Settings.Int("dispatch.pro_stack_max"))
	avoid := s.incompatible(j.GoodsClasses)
	var out []candidate
	for _, x := range list {
		// Perishable goods on the trip ride alone; incompatible goods never share a trip.
		if x.hasPerishable || slices.ContainsFunc(x.classes, func(c string) bool { return avoid[c] }) {
			continue
		}
		// The road must reach the pickup before the drop.
		if x.dropFrac <= x.pickFrac {
			continue
		}
		// A pro-only order rides with at most proMax other orders, either way round.
		if (j.ProOnly || x.hasPro) && x.c.TripUsed > proMax {
			continue
		}
		if j.WeightG > s.maxLoad(x.c.Vehicle) || !j.vehicleFits(x.c.Vehicle) {
			continue
		}
		if x.kind == "declared" {
			// When will the pilot pass each point? Linear along the trip's time window.
			span := x.arrive.Sub(x.depart)
			passPick := x.depart.Add(time.Duration(float64(span) * x.pickFrac))
			passDrop := x.depart.Add(time.Duration(float64(span) * x.dropFrac))
			if passPick.Before(now.Add(-2*time.Minute)) || passDrop.After(j.WindowEnd) || passDrop.Before(j.WindowStart.Add(-30*time.Minute)) {
				continue
			}
		} else if s.Tracking != nil {
			// A riding pilot must not already be past the pickup.
			if loc, _ := s.Tracking.Get(ctx, x.c.PilotID); loc != nil {
				if path, err := geo.DecodePolyline(x.polyline); err == nil && len(path) > 1 &&
					geo.Project(geo.LatLng{Lat: loc.Lat, Lng: loc.Lng}, path).Fraction > x.pickFrac+0.02 {
					continue
				}
			}
		}
		x.c.Tier = tier
		x.c.DistanceM = 2 * (x.dPick + x.dDrop) // there and back to the road, at both points
		// Lower is better: the detour first, a nudge towards well-rated pilots and emptier trips.
		x.c.Score = float64(x.c.DistanceM) - float64(x.rating)*0.6 + float64(x.c.TripUsed)*50
		out = append(out, x.c)
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].Score < out[b].Score })
	return out, nil
}

// nearestCandidates finds free online pilots near the pickup, widening the search each round.
func (s *Service) nearestCandidates(ctx context.Context, j *job, round int) ([]candidate, error) {
	if s.Tracking == nil {
		return nil, nil
	}
	radius := min(s.Settings.Int("dispatch.first_radius_m")+int64(round)*s.Settings.Int("dispatch.radius_step_m"), s.Settings.Int("dispatch.max_radius_m"))
	near, err := s.Tracking.Near(ctx, j.Pickup.Lat, j.Pickup.Lng, int(radius), 50)
	if err != nil || len(near) == 0 {
		return nil, err
	}
	ids := make([]string, 0, len(near))
	for _, n := range near {
		ids = append(ids, n.PilotID)
	}
	args := append(s.eligibleArgs(j), ids)
	rows, err := s.Pool.Query(ctx, `SELECT p.user_id::text, p.vehicle_class, coalesce(p.last_offer_at > now() - interval '5 minutes', false),
			(SELECT count(*) FROM dispatch_offers d WHERE d.pilot_id = p.user_id AND d.status = 'accepted' AND d.is_best
				AND d.responded_at > now() - interval '1 hour')
		FROM pilots p WHERE p.user_id::text = ANY($8) AND p.status = 'online'
		  AND NOT EXISTS (SELECT 1 FROM orders busy WHERE busy.pilot_id = p.user_id AND busy.status IN `+activeStatuses+`)
		  AND `+s.eligible(j), args...)
	if err != nil {
		return nil, err
	}
	type row struct {
		c          candidate
		recent     bool
		bestInHour int
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
		var x row
		return x, r.Scan(&x.c.PilotID, &x.c.Vehicle, &x.recent, &x.bestInHour)
	})
	if err != nil {
		return nil, err
	}
	cfg, _, err := s.Pricing.Current(ctx)
	if err != nil {
		return nil, err
	}
	byID := map[string]row{}
	for _, x := range list {
		byID[x.c.PilotID] = x
	}
	penalty := float64(s.Settings.Int("dispatch.recent_offer_penalty_m"))
	terms := newPayTerms(ctx, s.Pool)
	var out []candidate
	var capped []candidate // pilots over the best-jobs cap are asked only after everyone else
	for _, n := range near {
		x, ok := byID[n.PilotID]
		if !ok || j.WeightG > s.maxLoad(x.c.Vehicle) || !j.vehicleFits(x.c.Vehicle) {
			continue
		}
		// Short-range vehicles (bicycles) only take short trips (a parcel's vehicle was checked when priced).
		if vp, found := cfg.PilotPay.Vehicles[x.c.Vehicle]; found && j.Kind != "parcel" && vp.MaxInstantM > 0 && j.DistanceM > vp.MaxInstantM {
			continue
		}
		c := x.c
		c.Tier, c.DistanceM, c.Score = TierNearest, n.DistanceM, float64(n.DistanceM)
		if x.recent {
			c.Score += penalty
		}
		pt, err := terms.of(c.PilotID)
		if err != nil {
			return nil, err
		}
		if s.isBest(s.payFor(cfg, pt, j, c)+j.Tip) && x.bestInHour >= int(s.Settings.Int("dispatch.best_jobs_per_hour")) {
			capped = append(capped, c)
			continue
		}
		out = append(out, c)
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].Score < out[b].Score })
	return append(out, capped...), nil
}

// isBest reports whether an offer counts as a well-paid job for the fairness cap.
func (s *Service) isBest(payout int64) bool {
	best := s.Settings.Int("dispatch.best_job_paise")
	return best > 0 && payout >= best
}

// payFor works out what a pilot earns for carrying this order (the tip is added separately).
// terms are the pilot's own pay terms (nil = the vehicle's pay).
func (s *Service) payFor(cfg *pricing.Config, terms *pricing.PilotTerms, j *job, c candidate) int64 {
	if j.Kind == "parcel" {
		return j.ParcelPay // fixed by the parcel's bill, which the customer paid for
	}
	if j.Direct {
		return max(j.DirectFare, 0) // the fees the customer (or store) pays the pilot directly
	}
	return pricing.PilotPay(cfg, c.Vehicle, terms, pricing.PayInput{DistanceM: j.DistanceM, ExtraStop: c.TripUsed > 0,
		RouteTrip: c.Tier == TierRoute, Rain: j.Rain, Surge: j.Surge})
}

// ---------------------------------------------------------------- the search loop

// Job kinds.
const (
	jobNext   = "dispatch.next"
	jobExpire = "dispatch.expire"
)

// nextPayload asks dispatch to look for a pilot for an order.
type nextPayload struct {
	OrderID string `json:"order_id"`
	Round   int    `json:"round"`
}

// expirePayload closes an offer nobody answered.
type expirePayload struct {
	OfferID string `json:"offer_id"`
	OrderID string `json:"order_id"`
	Round   int    `json:"round"`
}

// RegisterJobs connects the dispatch jobs to the worker.
func (s *Service) RegisterJobs(w *jobs.Worker) {
	w.Handle(jobNext, func(ctx context.Context, raw json.RawMessage) error {
		var p nextPayload
		if err := json.Unmarshal(raw, &p); err != nil {
			return jobs.Permanent(err)
		}
		return s.Next(ctx, p.OrderID, p.Round)
	})
	w.Handle(jobExpire, func(ctx context.Context, raw json.RawMessage) error {
		var p expirePayload
		if err := json.Unmarshal(raw, &p); err != nil {
			return jobs.Permanent(err)
		}
		return s.expire(ctx, p)
	})
	w.Handle("order.status", s.onStatus)
}

// kick queues a search for an order (deduplicated by key).
func kick(ctx context.Context, q db.Querier, orderID string, round int, key string, after time.Duration) error {
	return jobs.Enqueue(ctx, q, jobNext, nextPayload{OrderID: orderID, Round: round}, jobs.After(after), jobs.Dedupe("dispatch:"+orderID+":"+key))
}

// expire closes an unanswered offer and asks the next pilot.
func (s *Service) expire(ctx context.Context, p expirePayload) error {
	var pilotID string
	err := s.Pool.QueryRow(ctx, `UPDATE dispatch_offers SET status = 'expired', responded_at = now()
		WHERE id::text = $1 AND status = 'offered' RETURNING pilot_id::text`, p.OfferID).Scan(&pilotID)
	if db.IsNoRows(err) {
		return nil // already answered
	}
	if err != nil {
		return err
	}
	s.RT.Publish(ctx, "pilot:"+pilotID, "offer.expired", map[string]any{"offer_id": p.OfferID})
	return s.Next(ctx, p.OrderID, p.Round+1)
}

// errNoOffer means the chosen pilot could not be asked (someone else was faster); try the next.
var errNoOffer = errors.New("pilot could not be asked")

// Next asks the best remaining pilot about an order, or schedules another look.
func (s *Service) Next(ctx context.Context, orderID string, round int) error {
	j, err := loadJob(ctx, s.Pool, orderID)
	if db.IsNoRows(err) {
		return jobs.Permanent(err)
	}
	if err != nil {
		return err
	}
	if !j.needsPilot() {
		return nil
	}
	var open bool
	if err := s.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM dispatch_offers WHERE order_id::text = $1 AND status = 'offered')`, orderID).Scan(&open); err != nil {
		return err
	}
	if open {
		return nil // one question at a time: the open offer's answer or expiry continues the search
	}
	now := time.Now()
	tiers, retry := s.plan(j, now)
	cfg, _, err := s.Pricing.Current(ctx)
	if err != nil {
		return err
	}
	terms := newPayTerms(ctx, s.Pool)
	for _, tier := range tiers {
		var list []candidate
		if tier == TierNearest {
			list, err = s.nearestCandidates(ctx, j, round)
		} else {
			list, err = s.routeCandidates(ctx, j, tier)
		}
		if err != nil {
			return err
		}
		for _, c := range list {
			pt, err := terms.of(c.PilotID)
			if err != nil {
				return err
			}
			err = s.offer(ctx, j, c, s.payFor(cfg, pt, j, c), round)
			if errors.Is(err, errNoOffer) {
				continue
			}
			return err
		}
	}
	// Nobody fits right now.
	if round >= int(s.Settings.Int("dispatch.max_rounds")) {
		tag, err := s.Pool.Exec(ctx, `UPDATE orders SET dispatch_failed_at = now() WHERE id::text = $1 AND dispatch_failed_at IS NULL`, orderID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 1 {
			slog.WarnContext(ctx, "no pilot found", "order", orderID, "rounds", round)
			s.RT.Publish(ctx, "admin:live", "dispatch.failed", map[string]any{"order_id": orderID, "code": j.Code})
		}
		retry = 2 * time.Minute // keep trying slowly; ops can assign by hand meanwhile
	}
	return kick(ctx, s.Pool, orderID, round+1, "empty:"+strconv.Itoa(round+1), retry)
}

// offer asks one pilot. It returns errNoOffer when the order or the pilot was taken meanwhile.
func (s *Service) offer(ctx context.Context, j *job, c candidate, pay int64, round int) error {
	ttl := s.offerTTL(c.Tier)
	payout := pay + j.Tip
	var offerID string
	err := db.WithTx(ctx, s.Pool, func(tx pgx.Tx) error {
		var trip *string
		if c.TripID != "" {
			trip = &c.TripID
		}
		err := tx.QueryRow(ctx, `INSERT INTO dispatch_offers (order_id, pilot_id, trip_id, tier, payout_paise, distance_m, is_best, expires_at)
			SELECT $1::uuid, $2::uuid, $3::uuid, $4, $5, $6, $7, now() + make_interval(secs => $8)
			WHERE EXISTS (SELECT 1 FROM orders WHERE id = $1::uuid AND pilot_id IS NULL AND fulfilment = 'delivery' AND status IN ('accepted','packing','ready'))
			RETURNING id::text`, j.ID, c.PilotID, trip, c.Tier, payout, c.DistanceM, s.isBest(payout), ttl.Seconds()).Scan(&offerID)
		if db.IsNoRows(err) || db.IsUniqueViolation(err, "") {
			return errNoOffer // the order found a pilot, or this pilot or order has an open offer
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE pilots SET offers_received = offers_received + 1, last_offer_at = now() WHERE user_id::text = $1`, c.PilotID); err != nil {
			return err
		}
		return jobs.Enqueue(ctx, tx, jobExpire, expirePayload{OfferID: offerID, OrderID: j.ID, Round: round}, jobs.After(ttl+2*time.Second))
	})
	if err != nil {
		return err
	}
	view := offerView(j, c, offerID, payout, ttl)
	fee := s.jobTokens(j, c.Vehicle)
	view["earn_paise"], view["token_fee_paise"] = payout+j.Tip, fee
	view["pickup_m"], view["drop_m"] = c.DistanceM, j.DistanceM
	view["why"] = offerWhy(c)
	s.RT.Publish(ctx, "pilot:"+c.PilotID, "offer.new", view)
	if s.OnOffer != nil {
		s.OnOffer(ctx, c.PilotID, offerID, payout, int(ttl.Seconds()))
	}
	return nil
}

// offerWhy says in plain words why this pilot got the offer.
func offerWhy(c candidate) string {
	d := fmt.Sprintf("%d m", c.DistanceM)
	if c.DistanceM >= 1000 {
		d = fmt.Sprintf("%.1f km", float64(c.DistanceM)/1000)
	}
	switch c.Tier {
	case TierRoute:
		return "on your route, " + d + " detour"
	case TierSameRoute, TierBatch:
		return "fits your current trip"
	}
	return "closest free pilot, " + d
}

// offerView is what a pilot sees on an offer: the earning, the store, the drop area (never the full
// address or anyone's phone), the distance and the time left.
func offerView(j *job, c candidate, offerID string, payout int64, ttl time.Duration) map[string]any {
	title := fmt.Sprintf("New delivery · ₹%d", payout/100)
	switch c.Tier {
	case TierRoute:
		title = fmt.Sprintf("On your way? · ₹%d", payout/100)
	case TierSameRoute:
		title = fmt.Sprintf("Add a stop? · ₹%d", payout/100)
	case TierBatch:
		title = fmt.Sprintf("Batched delivery · ₹%d", payout/100)
	}
	v := map[string]any{"offer_id": offerID, "order_id": j.ID, "tier": c.Tier, "title": title, "earning_paise": payout,
		"store_name": j.StoreName, "drop_area": j.DropArea, "trip_distance_m": j.DistanceM, "pilot_distance_m": c.DistanceM,
		"expires_in": int(ttl.Seconds()), "cash_to_collect_paise": j.cashToCollect(), "pro_only": j.ProOnly, "kind": j.Kind, "vehicle": j.Vehicle}
	if j.ProOnly {
		v["instructions"] = "High-value goods: scan the tamper-evident bag's seal at pickup, take a photo at handover, and the customer checks the seal before accepting."
	}
	return v
}

// pilotServiceSQL keeps a pilot (p.user_id) only when the job's service ($1 is the order) may be
// offered to them: a testing service with a pilot allow-list goes to listed pilots only, so a
// testing service never shows up in another pilot's app. Orders already placed in a service that is
// later switched off are still delivered (never abandoned); no new order can be placed in it.
const pilotServiceSQL = `EXISTS (SELECT 1 FROM orders oj JOIN services sv ON sv.key = oj.service_key WHERE oj.id::text = $1
		AND (sv.status <> 'testing' OR cardinality(sv.test_pilot_ids) = 0 OR p.user_id = ANY(sv.test_pilot_ids)))`
