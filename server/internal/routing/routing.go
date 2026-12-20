// Package routing is the free, self-hosted road engine (MASTER_PROMPT 5.12.1):
//
//   - OSRM (BSD-2) on OpenStreetMap data answers road routes and distance tables: the motor network
//     (motorbikes, three-wheelers, mini trucks) and, optionally, the bicycle network. It runs as a
//     sidecar container next to the API, so no paid maps call is made for routes;
//   - a network that fails three times in a row is skipped for 30 seconds (circuit breaker), so a
//     broken OSRM costs no waiting;
//   - when OSRM is not set up or does not answer within a second, the free straight-line estimate
//     (1.3 × the straight distance) is used, exactly as before;
//   - ETA = the OSRM riding time × a correction factor learned per zone and hour of day from real
//     trips (the median of actual ÷ predicted; a simple model to start with, replaced by gradient
//     boosting once there are 5,000+ trips).
//
// Sidecar addresses must be on the private network (a docker service name or localhost): they speak
// plain http and must never be reachable from the internet.
package routing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"hyperlocall/internal/db"
	"hyperlocall/internal/geo"
	"hyperlocall/internal/settings"
)

// sidecarURL is a private address: http(s)://<docker service or localhost>:<port>.
var sidecarURL = `^(https?://(localhost|127\.0\.0\.1|[a-z][a-z0-9-]{1,40})(:[0-9]{2,5})?)?$`

// init registers the routing settings.
func init() {
	g := "Routing"
	settings.Register(
		settings.Def{Key: "routing.osrm_url", Group: g, Kind: settings.KindText, Default: "", Pattern: sidecarURL,
			PatternHelp: "the OSRM sidecar, like http://osrm:5000", Label: "OSRM road engine", Help: "Empty = straight-line estimates."},
		settings.Def{Key: "routing.osrm_bicycle_url", Group: g, Kind: settings.KindText, Default: "", Pattern: sidecarURL,
			PatternHelp: "the bicycle OSRM sidecar, like http://osrm-bicycle:5000", Label: "OSRM bicycle network",
			Help: "Optional. Empty = bicycles use the motor roads at bicycle speed."},
		settings.Def{Key: "routing.vroom_url", Group: g, Kind: settings.KindText, Default: "", Pattern: sidecarURL,
			PatternHelp: "the VROOM sidecar, like http://vroom:3000", Label: "VROOM batching solver", Help: "Empty = rule dispatch only."},
	)
	// Startup check (production): the road engine must be set (straight-line estimates are for
	// development); batching needs the VROOM address.
	settings.RegisterCheck(func(get settings.Getter, production bool) []string {
		var p []string
		if production && get("routing.osrm_url") == "" {
			p = append(p, "the OSRM road engine address (routing.osrm_url) is not set")
		}
		if get("dispatch.batching_on") == "true" && get("routing.vroom_url") == "" {
			p = append(p, "batching is on but the VROOM address (routing.vroom_url) is not set")
		}
		return p
	})
}

// OSRM serves one road network per container. HyperLocall runs the motor network (OSRM's car
// profile: motorbikes, three-wheelers and mini trucks ride the same roads) and, optionally, the
// bicycle network. Without a bicycle network a bicycle uses the motor road's distance at bicycle
// speed. The profile word in the URL is only a label to OSRM.
const (
	networkMotor   = "driving"
	networkBicycle = "cycling"
)

// Leg is a road between two points.
type Leg struct {
	DistanceM int
	DurationS int
	// Polyline is the encoded road shape (empty for an estimate).
	Polyline string
	// Estimated is true when OSRM did not answer and the straight-line estimate was used.
	Estimated bool
}

// Circuit breaker: after breakerFailures failures in a row a network is skipped for breakerPause
// (the estimate is used at once instead of waiting a second on every call), then tried again.
const (
	breakerFailures = 3
	breakerPause    = 30 * time.Second
)

// breaker counts failures of one OSRM address.
type breaker struct {
	fails     int
	openUntil time.Time
}

// Client talks to OSRM.
type Client struct {
	// Settings holds the sidecar addresses.
	Settings *settings.Store
	// HTTP is the client (a 1-second timeout when nil: a slow answer falls back to the estimate).
	HTTP *http.Client
	// URL and BicycleURL, when set, are used instead of the settings (tests).
	URL, BicycleURL string

	mu       sync.Mutex
	breakers map[string]*breaker
}

// speedKmh are the fallback speeds for an estimate.
var speedKmh = map[string]int{"bicycle": 12, "bike": 25, "three_wheeler": 20, "mini_truck": 20}

// RideSeconds is a rough riding time for a distance by a vehicle class (the estimate's speed).
func RideSeconds(distanceM int, vehicle string) int {
	sp := speedKmh[vehicle]
	if sp == 0 {
		sp = 20
	}
	return distanceM * 36 / (sp * 10)
}

// estimate is the free straight-line fallback.
func estimate(from, to geo.LatLng, vehicle string) Leg {
	d := geo.RoadDistanceM(from, to)
	return Leg{DistanceM: d, DurationS: RideSeconds(d, vehicle), Estimated: true}
}

// RoadDistanceM is the motorbike road distance between two points (orders price deliveries on it).
// ok is false when OSRM is not set up or did not answer.
func (c *Client) RoadDistanceM(ctx context.Context, from, to geo.LatLng) (int, bool) {
	if !c.Ready() {
		return 0, false
	}
	leg := c.Route(ctx, from, to, "bike")
	return leg.DistanceM, !leg.Estimated
}

// Ready reports whether OSRM is set up.
func (c *Client) Ready() bool { return c.motorBase() != "" }

// motorBase returns the motor network's address ("" when not set).
func (c *Client) motorBase() string {
	if c == nil {
		return ""
	}
	if c.URL != "" {
		return strings.TrimRight(c.URL, "/")
	}
	if c.Settings == nil {
		return ""
	}
	return strings.TrimRight(c.Settings.Text("routing.osrm_url"), "/")
}

// network returns the address and label for a vehicle class, and whether the riding time must be
// worked out from the distance at bicycle speed (a bicycle on the motor network).
func (c *Client) network(vehicle string) (base, label string, bicycleSpeed bool) {
	if _, known := speedKmh[vehicle]; !known {
		return "", "", false
	}
	if vehicle == "bicycle" {
		b := c.BicycleURL
		if b == "" && c.Settings != nil {
			b = c.Settings.Text("routing.osrm_bicycle_url")
		}
		if b != "" {
			return strings.TrimRight(b, "/"), networkBicycle, false
		}
		return c.motorBase(), networkMotor, true
	}
	return c.motorBase(), networkMotor, false
}

// allowed reports whether a network may be called now (its breaker is not open).
func (c *Client) allowed(base string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	b := c.breakers[base]
	return b == nil || time.Now().After(b.openUntil)
}

// record notes a call's result: a success closes the breaker, enough failures open it.
func (c *Client) record(base string, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.breakers == nil {
		c.breakers = map[string]*breaker{}
	}
	b := c.breakers[base]
	if b == nil {
		b = &breaker{}
		c.breakers[base] = b
	}
	if ok {
		b.fails = 0
		return
	}
	b.fails++
	if b.fails >= breakerFailures {
		b.openUntil = time.Now().Add(breakerPause)
		b.fails = 0
	}
}

// get fetches and decodes one OSRM answer, through the network's breaker.
// snapRadiusM is how far OSRM may look for a road from each point. A point farther from every
// road it knows (outside the built map, or in a gap in it) gets no route, and the estimate is used,
// instead of being snapped to some road kilometres away and priced on that.
const snapRadiusM = 1000

// errNoRoad means OSRM answered but has no road for these points (outside the map, no road within
// snapRadiusM, or no connection). The engine is healthy, so it does not count towards the pause.
var errNoRoad = errors.New("osrm found no road for these points")

// radiuses is the OSRM query part that limits snapping for n points.
func radiuses(n int) string {
	r := make([]string, n)
	for i := range r {
		r[i] = strconv.Itoa(snapRadiusM)
	}
	return "&radiuses=" + strings.Join(r, ";")
}

func (c *Client) get(ctx context.Context, base, path string, out any) error {
	if base == "" {
		return errors.New("osrm is not set up")
	}
	if !c.allowed(base) {
		return errors.New("osrm is paused after failures")
	}
	err := c.fetch(ctx, base+path, out)
	c.record(base, err == nil || errors.Is(err, errNoRoad))
	return err
}

// fetch does the HTTP call.
func (c *Client) fetch(ctx context.Context, address string, out any) error {
	client := c.HTTP
	if client == nil {
		client = &http.Client{Timeout: time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusBadRequest {
		// OSRM answers 400 with a code such as NoSegment or NoRoute when it has no road for the points.
		var e struct {
			Code string `json:"code"`
		}
		if json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&e) == nil && strings.HasPrefix(e.Code, "No") {
			return fmt.Errorf("%w (%s)", errNoRoad, e.Code)
		}
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("osrm returned %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(out)
}

// coords writes points as OSRM wants them: lng,lat;lng,lat.
func coords(points []geo.LatLng) string {
	parts := make([]string, len(points))
	for i, p := range points {
		parts[i] = fmt.Sprintf("%.6f,%.6f", p.Lng, p.Lat)
	}
	return url.PathEscape(strings.Join(parts, ";"))
}

// Route returns the road from one point to another for a vehicle (the estimate when OSRM fails).
func (c *Client) Route(ctx context.Context, from, to geo.LatLng, vehicle string) Leg {
	var out struct {
		Code   string `json:"code"`
		Routes []struct {
			Distance float64 `json:"distance"`
			Duration float64 `json:"duration"`
			Geometry string  `json:"geometry"`
		} `json:"routes"`
	}
	base, label, bicycleSpeed := c.network(vehicle)
	path := "/route/v1/" + label + "/" + coords([]geo.LatLng{from, to}) + "?overview=simplified&geometries=polyline" + radiuses(2)
	if c.get(ctx, base, path, &out) != nil || out.Code != "Ok" || len(out.Routes) == 0 {
		return estimate(from, to, vehicle)
	}
	leg := Leg{DistanceM: int(out.Routes[0].Distance), DurationS: int(out.Routes[0].Duration), Polyline: out.Routes[0].Geometry}
	if bicycleSpeed {
		leg.DurationS = RideSeconds(leg.DistanceM, vehicle)
	}
	return leg
}

// Table returns riding times (seconds) and distances (metres) between every pair of points, for the
// batching solver. Without OSRM it fills the table with estimates.
func (c *Client) Table(ctx context.Context, points []geo.LatLng, vehicle string) (durations, distances [][]int, estimated bool) {
	var out struct {
		Code      string      `json:"code"`
		Durations [][]float64 `json:"durations"`
		Distances [][]float64 `json:"distances"`
	}
	n := len(points)
	base, label, bicycleSpeed := c.network(vehicle)
	path := "/table/v1/" + label + "/" + coords(points) + "?annotations=duration,distance" + radiuses(n)
	if n > 1 && n <= 200 && c.get(ctx, base, path, &out) == nil && out.Code == "Ok" && len(out.Durations) == n && len(out.Distances) == n {
		durations, distances = make([][]int, n), make([][]int, n)
		for i := 0; i < n; i++ {
			durations[i], distances[i] = make([]int, n), make([]int, n)
			for j := 0; j < n; j++ {
				if j < len(out.Durations[i]) && j < len(out.Distances[i]) {
					durations[i][j], distances[i][j] = int(out.Durations[i][j]), int(out.Distances[i][j])
					if bicycleSpeed {
						durations[i][j] = RideSeconds(distances[i][j], vehicle)
					}
				}
			}
		}
		return durations, distances, false
	}
	durations, distances = make([][]int, n), make([][]int, n)
	for i := 0; i < n; i++ {
		durations[i], distances[i] = make([]int, n), make([]int, n)
		for j := 0; j < n; j++ {
			if i != j {
				l := estimate(points[i], points[j], vehicle)
				durations[i][j], distances[i][j] = l.DurationS, l.DistanceM
			}
		}
	}
	return durations, distances, true
}

// ---------------------------------------------------------------- ETA correction (learned)

// Factor returns the learned correction for a zone at an hour (India time), 1.0 when there is not
// enough history. Zone 0 is the city-wide fallback.
func Factor(ctx context.Context, q db.Querier, zoneID int64, at time.Time) float64 {
	hour := at.In(time.FixedZone("IST", 5*3600+1800)).Hour()
	var x1000 int
	err := q.QueryRow(ctx, `SELECT factor_x1000 FROM eta_factors WHERE hour = $2 AND zone_id IN ($1, 0) ORDER BY zone_id = $1 DESC LIMIT 1`, zoneID, hour).Scan(&x1000)
	if err != nil || x1000 <= 0 {
		return 1
	}
	return float64(x1000) / 1000
}

// ETA is a riding time corrected for the zone and hour, in whole minutes (at least 1).
func ETA(ctx context.Context, q db.Querier, zoneID int64, durationS int, at time.Time) int {
	return max(1, int(float64(durationS)*Factor(ctx, q, zoneID, at)/60+0.5))
}

// minTrips is how many trips a zone-hour needs before its factor is trusted.
const minTrips = 20

// Learn recomputes the factors from the last 60 days of delivered trips that recorded a predicted
// riding time: per zone and hour, the median of actual ÷ predicted, kept between 0.5 and 3. Zone 0
// collects every zone. Returns how many factors were saved.
func Learn(ctx context.Context, q db.Querier) (int, error) {
	tag, err := q.Exec(ctx, `WITH trips AS (
			SELECT coalesce(o.zone_id, 0) AS zone_id, extract(hour FROM o.picked_up_at AT TIME ZONE 'Asia/Kolkata')::smallint AS hour,
			       extract(epoch FROM o.delivered_at - o.picked_up_at) / o.predicted_ride_seconds AS ratio
			FROM orders o WHERE o.delivered_at > now() - interval '60 days' AND o.picked_up_at IS NOT NULL AND o.predicted_ride_seconds > 60
			  AND o.delivered_at > o.picked_up_at),
		per AS (
			SELECT zone_id, hour, percentile_cont(0.5) WITHIN GROUP (ORDER BY ratio) AS med, count(*) AS n FROM trips WHERE zone_id <> 0 GROUP BY zone_id, hour
			UNION ALL
			SELECT 0, hour, percentile_cont(0.5) WITHIN GROUP (ORDER BY ratio), count(*) FROM trips GROUP BY hour)
		INSERT INTO eta_factors (zone_id, hour, factor_x1000, trips, updated_at)
		SELECT zone_id, hour, (least(3, greatest(0.5, med)) * 1000)::int, n, now() FROM per WHERE n >= $1
		ON CONFLICT (zone_id, hour) DO UPDATE SET factor_x1000 = EXCLUDED.factor_x1000, trips = EXCLUDED.trips, updated_at = now()`, minTrips)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

// ValidSidecar reports whether an address is a private sidecar address (used by tests and checks).
func ValidSidecar(u string) bool { return regexp.MustCompile(sidecarURL).MatchString(u) }
