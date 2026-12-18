package dispatch

// The batching optimiser (MASTER_PROMPT 5.12.1). Every 20 seconds, per zone, the orders still
// waiting for a pilot and the free online pilots near them are solved together by VROOM (a
// pickup-and-delivery solver with time windows, vehicle capacities and skills), so one pilot carries
// orders that share a road. The solver only suggests: each pilot's first order is offered through
// the normal one-offer-at-a-time path (tier "batch"), and the orders after it join the same trip
// through same-route stacking once the pilot accepts.
//
// Safety:
//   - a 2-second limit; if VROOM is off, fails or times out, nothing changes and the rule dispatch
//     keeps working as before;
//   - an accepted job is never moved (only orders with no pilot are sent);
//   - Instant orders are never batched (they are never stacked);
//   - every pilot still passes the same eligibility rules (pro-only, cash limit, warnings, own order)
//     before an offer is made;
//   - each run is logged with the distance before and after, for the console.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/geo"
	"hyperlocall/internal/jobs"
	"hyperlocall/internal/routing"
	"hyperlocall/internal/settings"
)

// TierBatch is an offer suggested by the batching solver.
const TierBatch = "batch"

// init registers the batching settings.
func init() {
	g := "Dispatch"
	settings.Register(
		settings.Def{Key: "dispatch.batching_on", Group: g, Kind: settings.KindBool, Default: "false",
			Label: "Batch orders with the VROOM solver", Help: "Needs the VROOM sidecar. If it fails, rule dispatch carries on."},
		settings.Def{Key: "dispatch.batch_max_stops", Group: g, Kind: settings.KindNumber, Unit: "stops", Default: "4", Min: 2, Max: 12,
			Label: "Most stops on one batched trip", Help: "Pickups and drops together: 4 = two orders."},
		settings.Def{Key: "dispatch.batch_max_orders", Group: g, Kind: settings.KindNumber, Unit: "orders", Default: "60", Min: 2, Max: 200,
			Label: "Orders solved together in one zone", Help: ""},
		settings.Def{Key: "dispatch.batch_max_stops_heavy", Group: g, Kind: settings.KindNumber, Unit: "stops", Default: "6", Min: 2, Max: 16,
			Label: "Most stops on one heavy-vehicle plan", Help: "Three-wheelers and mini trucks: shifting and bulk goods often have several drops."},
		settings.Def{Key: "dispatch.stop_seconds_light", Group: g, Kind: settings.KindNumber, Unit: "seconds", Default: "120", Min: 30, Max: 1800,
			Label: "Time at each stop (two-wheelers)", Help: "Handing over a bag."},
		settings.Def{Key: "dispatch.stop_seconds_heavy", Group: g, Kind: settings.KindNumber, Unit: "seconds", Default: "600", Min: 60, Max: 7200,
			Label: "Time at each stop (heavy goods)", Help: "Loading or unloading a three-wheeler or mini truck; plans use it so heavy jobs are not promised too early."},
	)
}

// Batch is the optimiser.
type Batch struct {
	// Dispatch makes the offers and checks eligibility.
	Dispatch *Service
	// Routing gives road times between the points.
	Routing *routing.Client
	// HTTP talks to VROOM (the 2-second limit is applied per run).
	HTTP *http.Client
}

// RegisterJobs runs the optimiser every 20 seconds.
func (b *Batch) RegisterJobs(w *jobs.Worker) []jobs.Periodic {
	w.Handle("dispatch.batch", func(ctx context.Context, _ json.RawMessage) error { return b.Run(ctx) })
	return []jobs.Periodic{{Kind: "dispatch.batch", Every: 20 * time.Second}}
}

// Run solves every zone with orders waiting (when batching is on and VROOM is set up).
func (b *Batch) Run(ctx context.Context) error {
	s := b.Dispatch
	if !s.Settings.Bool("dispatch.batching_on") || s.Settings.Text("routing.vroom_url") == "" || s.Tracking == nil {
		return nil
	}
	rows, err := s.Pool.Query(ctx, `SELECT coalesce(zone_id, 0), array_agg(id::text ORDER BY window_end) FROM orders
		WHERE pilot_id IS NULL AND kind IN ('goods','parcel') AND fulfilment = 'delivery' AND status IN ('accepted','packing','ready') AND tier <> 'instant'
		  AND NOT EXISTS (SELECT 1 FROM dispatch_offers d WHERE d.order_id = orders.id AND d.status = 'offered')
		GROUP BY coalesce(zone_id, 0)`)
	if err != nil {
		return err
	}
	type zone struct {
		id     int64
		orders []string
	}
	zones, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (zone, error) {
		var z zone
		return z, r.Scan(&z.id, &z.orders)
	})
	if err != nil {
		return err
	}
	for _, z := range zones {
		limit := int(s.Settings.Int("dispatch.batch_max_orders"))
		if len(z.orders) > limit {
			z.orders = z.orders[:limit]
		}
		if err := b.solveZone(ctx, z.id, z.orders); err != nil {
			slog.WarnContext(ctx, "batching failed; rule dispatch continues", "zone", z.id, "err", err)
		}
	}
	return nil
}

// vroomVehicle and the rest are VROOM's problem format.
type vroomVehicle struct {
	ID int `json:"id"`
	// Profile names the matrix this vehicle's travel times come from ("car" or "bicycle").
	Profile     string `json:"profile"`
	StartIndex  int    `json:"start_index"`
	Capacity    []int  `json:"capacity"`
	Skills      []int  `json:"skills,omitempty"`
	MaxTasks    int    `json:"max_tasks"`
	TimeWindow  [2]int `json:"time_window"`
	Description string `json:"description"`
}

// vroomStep is a pickup or a delivery.
type vroomStep struct {
	ID          int      `json:"id"`
	Index       int      `json:"location_index"`
	Service     int      `json:"service"`
	TimeWindows [][2]int `json:"time_windows"`
}

// vroomShipment is one order: picked up, then delivered.
type vroomShipment struct {
	Amount   []int     `json:"amount"`
	Skills   []int     `json:"skills,omitempty"`
	Pickup   vroomStep `json:"pickup"`
	Delivery vroomStep `json:"delivery"`
}

// vroomProblem is the whole request.
type vroomProblem struct {
	Vehicles  []vroomVehicle  `json:"vehicles"`
	Shipments []vroomShipment `json:"shipments"`
	Matrices  map[string]struct {
		Durations [][]int `json:"durations"`
		Distances [][]int `json:"distances"`
	} `json:"matrices"`
}

// vroomAnswer is VROOM's solution.
type vroomAnswer struct {
	Code    int `json:"code"`
	Summary struct {
		Distance int `json:"distance"`
	} `json:"summary"`
	Routes []struct {
		Vehicle int `json:"vehicle"`
		Steps   []struct {
			Type string `json:"type"`
			ID   int    `json:"id"`
		} `json:"steps"`
	} `json:"routes"`
}

// VROOM profile names: each names one travel table in the problem.
const (
	profileCar     = "car"     // the motor network: motorbike, three-wheeler, mini truck
	profileBicycle = "bicycle" // bicycle speed (and the bicycle network when one is set)
)

// profileOf is the VROOM profile for a pilot's vehicle.
func profileOf(vehicle string) string {
	if vehicle == "bicycle" {
		return profileBicycle
	}
	return profileCar
}

// skill numbers: 1 = pro pilot; 10+ = a vehicle class.
const skillPro = 1

// vehicleSkill is the skill of a vehicle class.
func vehicleSkill(v string) int {
	return 10 + slices.Index([]string{"bicycle", "bike", "three_wheeler", "mini_truck"}, v)
}

// vehicleSetSkill is the skill of a set of allowed vehicles (100 + one bit per class), so a pilot
// whose vehicle is in the set has it.
func vehicleSetSkill(set []string) int {
	bits := 0
	for i, v := range []string{"bicycle", "bike", "three_wheeler", "mini_truck"} {
		if slices.Contains(set, v) {
			bits |= 1 << i
		}
	}
	return 100 + bits
}

// solveZone sends one zone's orders and pilots to VROOM and offers each pilot their first order.
func (b *Batch) solveZone(ctx context.Context, zoneID int64, orderIDs []string) error {
	s := b.Dispatch
	started := time.Now()
	run := struct {
		status                  string
		orders, pilots, offered int
		before, after           int
		detail                  string
	}{status: "ok", orders: len(orderIDs)}
	defer func() {
		_, err := s.Pool.Exec(ctx, `INSERT INTO solver_runs (zone_id, started_at, duration_ms, status, orders, pilots, offered, distance_before_m, distance_after_m, detail)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`, zoneID, started, time.Since(started).Milliseconds(), run.status, run.orders, run.pilots, run.offered,
			run.before, run.after, truncateText(run.detail, 300))
		if err != nil {
			slog.WarnContext(ctx, "solver log failed", "err", err)
		}
	}()
	var loaded []*job
	for _, id := range orderIDs {
		j, err := loadJob(ctx, s.Pool, id)
		// Perishable goods ride alone (rule dispatch, nearest free pilot), never in a batch.
		if err == nil && j.needsPilot() && j.PerishableMin == 0 {
			loaded = append(loaded, j)
		}
	}
	// VROOM cannot say "never together", so an order whose goods clash with another order's in this
	// batch is left to rule dispatch, which checks every trip.
	var list []*job
	for _, j := range loaded {
		avoid := s.incompatible(j.GoodsClasses)
		clash := false
		for _, other := range loaded {
			if other != j && slices.ContainsFunc(other.GoodsClasses, func(c string) bool { return avoid[c] }) {
				clash = true
			}
		}
		if !clash {
			list = append(list, j)
		}
	}
	if len(list) < 2 {
		run.status, run.detail = "skipped", "fewer than two orders"
		return nil
	}
	// Free online pilots near the orders, each once.
	radius := int(s.Settings.Int("dispatch.max_radius_m"))
	type pilot struct {
		id, vehicle string
		pro         bool
		at          geo.LatLng
	}
	seen := map[string]bool{}
	var pilots []pilot
	for _, j := range list {
		near, err := s.Tracking.Near(ctx, j.Pickup.Lat, j.Pickup.Lng, radius, 30)
		if err != nil {
			return err
		}
		for _, n := range near {
			if seen[n.PilotID] {
				continue
			}
			seen[n.PilotID] = true
			var p pilot
			err := s.Pool.QueryRow(ctx, `SELECT p.vehicle_class, p.tier = 'pro' FROM pilots p WHERE p.user_id::text = $1 AND p.status = 'online' AND p.onboarding = 'approved'
				AND NOT EXISTS (SELECT 1 FROM orders busy WHERE busy.pilot_id = p.user_id AND busy.status IN `+activeStatuses+`)
				AND NOT EXISTS (SELECT 1 FROM dispatch_offers d WHERE d.pilot_id = p.user_id AND d.status = 'offered')`, n.PilotID).Scan(&p.vehicle, &p.pro)
			if err != nil {
				continue // offline, busy or being asked about something else
			}
			loc, _ := s.Tracking.Get(ctx, n.PilotID)
			if loc == nil {
				continue
			}
			p.id, p.at = n.PilotID, geo.LatLng{Lat: loc.Lat, Lng: loc.Lng}
			pilots = append(pilots, p)
		}
	}
	run.pilots = len(pilots)
	if len(pilots) == 0 {
		run.status, run.detail = "skipped", "no free pilots"
		return nil
	}
	// Points: each pilot's position, then each order's pickup and drop.
	var points []geo.LatLng
	for _, p := range pilots {
		points = append(points, p.at)
	}
	for _, j := range list {
		points = append(points, j.Pickup, j.Drop)
	}
	// One travel table per road profile: motorbikes, three-wheelers and mini trucks share the motor
	// network ("car", VROOM's default profile name); bicycles get their own table, at bicycle speed,
	// only when a bicycle pilot is in the run. Each VROOM vehicle names its profile, so a bicycle is
	// never planned with motorbike times.
	type matrix = struct {
		Durations [][]int `json:"durations"`
		Distances [][]int `json:"distances"`
	}
	now := time.Now()
	horizon := 8 * 3600
	problem := vroomProblem{Matrices: map[string]matrix{}}
	carDurations, carDistances, _ := b.Routing.Table(ctx, points, "bike")
	problem.Matrices[profileCar] = matrix{Durations: carDurations, Distances: carDistances}
	if slices.ContainsFunc(pilots, func(p pilot) bool { return p.vehicle == "bicycle" }) {
		bikeDurations, bikeDistances, _ := b.Routing.Table(ctx, points, "bicycle")
		problem.Matrices[profileBicycle] = matrix{Durations: bikeDurations, Distances: bikeDistances}
	}
	// distanceFrom is the road distance in metres from pilot i to point k on the pilot's own profile.
	distanceFrom := func(i, k int) int {
		return problem.Matrices[profileOf(pilots[i].vehicle)].Distances[i][k]
	}
	// distances is the motor table, used for the pickup-to-drop leg of the "before" estimate.
	distances := carDistances
	maxStops := int(s.Settings.Int("dispatch.batch_max_stops"))
	maxStopsHeavy := int(s.Settings.Int("dispatch.batch_max_stops_heavy"))
	lightStop, heavyStop := int(s.Settings.Int("dispatch.stop_seconds_light")), int(s.Settings.Int("dispatch.stop_seconds_heavy"))
	for i, p := range pilots {
		skills := []int{vehicleSkill(p.vehicle)}
		if p.pro {
			skills = append(skills, skillPro)
		}
		if p.vehicle == "bike" {
			skills = append(skills, vehicleSkill("bicycle")) // a bike may carry a bicycle parcel
		}
		// Goods allow a set of vehicles: the pilot has the skill of every set that includes theirs.
		if mine := vehicleSetSkill([]string{p.vehicle}) - 100; mine > 0 {
			for bits := 1; bits < 16; bits++ {
				if bits&mine != 0 {
					skills = append(skills, 100+bits)
				}
			}
		}
		stops := maxStops
		if heavyVehicle(p.vehicle) {
			stops = maxStopsHeavy
		}
		problem.Vehicles = append(problem.Vehicles, vroomVehicle{ID: i, Profile: profileOf(p.vehicle), StartIndex: i, Capacity: []int{s.maxLoad(p.vehicle) / 1000}, Skills: skills,
			MaxTasks: stops, TimeWindow: [2]int{0, horizon}, Description: p.id})
	}
	offset := len(pilots)
	for k, j := range list {
		end := int(j.WindowEnd.Sub(now).Seconds())
		if end < 600 {
			end = 600 // late already: still deliver as soon as possible
		}
		end = min(end, horizon)
		var skills []int
		if j.ProOnly {
			skills = append(skills, skillPro)
		}
		if j.Vehicle != "" {
			skills = append(skills, vehicleSkill(j.Vehicle))
		} else if len(j.Vehicles) > 0 {
			skills = append(skills, vehicleSetSkill(j.Vehicles))
		}
		service := stopSeconds(j, s.maxLoad("bike"), lightStop, heavyStop)
		problem.Shipments = append(problem.Shipments, vroomShipment{Amount: []int{max(j.WeightG/1000, 1)}, Skills: skills,
			Pickup:   vroomStep{ID: 2 * k, Index: offset + 2*k, Service: service, TimeWindows: [][2]int{{0, end}}},
			Delivery: vroomStep{ID: 2*k + 1, Index: offset + 2*k + 1, Service: service, TimeWindows: [][2]int{{0, end}}}})
		// Before: each order on its own trip, from the nearest pilot.
		nearest := -1
		for i := range pilots {
			if d := distanceFrom(i, offset+2*k); nearest < 0 || d < nearest {
				nearest = d
			}
		}
		run.before += nearest + distances[offset+2*k][offset+2*k+1]
	}
	answer, err := b.solve(ctx, problem)
	if err != nil {
		run.status, run.detail = "error", err.Error()
		if errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "Client.Timeout") {
			run.status = "timeout"
		}
		return nil // rule dispatch carries on unchanged
	}
	run.after = answer.Summary.Distance
	cfg, _, err := s.Pricing.Current(ctx)
	if err != nil {
		return err
	}
	terms := newPayTerms(ctx, s.Pool)
	for _, route := range answer.Routes {
		if route.Vehicle < 0 || route.Vehicle >= len(pilots) {
			continue
		}
		p := pilots[route.Vehicle]
		for _, step := range route.Steps {
			if step.Type != "pickup" || step.ID/2 >= len(list) {
				continue
			}
			j := list[step.ID/2]
			// The same rules as every other offer: this pilot may be asked about this order.
			var ok bool
			args := append(s.eligibleArgs(j), p.id)
			if err := s.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pilots p WHERE p.user_id::text = $8 AND `+s.eligible(j)+`)`, args...).Scan(&ok); err != nil {
				return err
			}
			if !ok || !j.vehicleFits(p.vehicle) || j.WeightG > s.maxLoad(p.vehicle) {
				break
			}
			c := candidate{PilotID: p.id, Vehicle: p.vehicle, Tier: TierBatch, DistanceM: distanceFrom(route.Vehicle, offset+2*(step.ID/2))}
			pt, err := terms.of(c.PilotID)
			if err != nil {
				return err
			}
			if err := s.offer(ctx, j, c, s.payFor(cfg, pt, j, c), 0); err == nil {
				run.offered++
			} else if !errors.Is(err, errNoOffer) {
				return err
			}
			break // one offer per pilot at a time; the rest of the route rides along once accepted
		}
	}
	run.detail = fmt.Sprintf("%d routes", len(answer.Routes))
	return nil
}

// solve asks VROOM with a 2-second limit.
func (b *Batch) solve(ctx context.Context, problem vroomProblem) (*vroomAnswer, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	raw, _ := json.Marshal(problem)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(b.Dispatch.Settings.Text("routing.vroom_url"), "/"), bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	client := b.HTTP
	if client == nil {
		client = &http.Client{Timeout: 2 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var out vroomAnswer
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&out); err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK || out.Code != 0 {
		return nil, fmt.Errorf("vroom returned %d (code %d)", resp.StatusCode, out.Code)
	}
	return &out, nil
}

// truncateText shortens text to at most n characters.
func truncateText(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		r = r[:n]
	}
	return string(r)
}

// heavyVehicle reports whether a vehicle class carries heavy goods (three-wheeler, mini truck).
func heavyVehicle(v string) bool { return v == "three_wheeler" || v == "mini_truck" }

// stopSeconds is the time a plan allows at each stop of a job: a heavy job (booked on a heavy
// vehicle, allowed only on heavy vehicles, or heavier than a bike may carry) needs loading and
// unloading time; everything else is a quick hand-over.
func stopSeconds(j *job, bikeMaxG, light, heavy int) int {
	if heavyVehicle(j.Vehicle) || j.WeightG > bikeMaxG {
		return heavy
	}
	if len(j.Vehicles) > 0 && !slices.ContainsFunc(j.Vehicles, func(v string) bool { return !heavyVehicle(v) }) {
		return heavy
	}
	return light
}
