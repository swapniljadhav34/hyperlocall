// Package tracking stores live pilot locations in memory or Redis — never in PostgreSQL,
// because thousands of pilots sending a location every few seconds would overload it.
package tracking

import (
	"context"
	"encoding/json"
	"math"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// staleAfter is how old a location may be before the pilot is treated as unreachable.
const staleAfter = 2 * time.Minute

// Location is one pilot position.
type Location struct {
	PilotID string    `json:"pilot_id"`
	Lat     float64   `json:"lat"`
	Lng     float64   `json:"lng"`
	Heading float64   `json:"heading"` // degrees, 0 = north
	SpeedMS float64   `json:"speed_ms"`
	At      time.Time `json:"at"`
}

// Nearby is a pilot with their distance from a point.
type Nearby struct {
	Location
	DistanceM int `json:"distance_m"`
}

// Store keeps the latest location per pilot.
type Store interface {
	Update(ctx context.Context, loc Location) error
	Get(ctx context.Context, pilotID string) (*Location, error)
	// Near returns pilots within radiusM of a point, nearest first (fresh locations only).
	Near(ctx context.Context, lat, lng float64, radiusM, limit int) ([]Nearby, error)
	Remove(ctx context.Context, pilotID string) error
	// AppendTrail adds a point to an order's live trail (kept at most trailTTL, maxTrail points).
	AppendTrail(ctx context.Context, orderID string, loc Location) error
	// Trail returns an order's live trail, oldest first.
	Trail(ctx context.Context, orderID string) ([]Location, error)
	// DropTrail deletes an order's live trail (after its route summary is saved).
	DropTrail(ctx context.Context, orderID string) error
}

// Trail limits: live points are deleted within a day; a route summary stays for disputes.
const (
	trailTTL = 24 * time.Hour
	maxTrail = 2000
)

// HaversineM returns the great-circle distance between two points in metres.
func HaversineM(lat1, lng1, lat2, lng2 float64) float64 {
	const r = 6371000.0
	toRad := func(d float64) float64 { return d * math.Pi / 180 }
	dLat, dLng := toRad(lat2-lat1), toRad(lng2-lng1)
	a := math.Sin(dLat/2)*math.Sin(dLat/2) + math.Cos(toRad(lat1))*math.Cos(toRad(lat2))*math.Sin(dLng/2)*math.Sin(dLng/2)
	return 2 * r * math.Asin(math.Sqrt(a))
}

// ---------------------------------------------------------------- memory

// Memory keeps locations in this process (single-server mode).
type Memory struct {
	// mu protects locs and trails.
	mu sync.RWMutex
	// locs is the latest location per pilot.
	locs map[string]Location
	// trails holds each live order's points (memory mode forgets old orders only when asked).
	trails map[string][]Location
}

// NewMemory creates an empty memory store.
func NewMemory() *Memory {
	return &Memory{locs: map[string]Location{}, trails: map[string][]Location{}}
}

// AppendTrail implements Store. Points older than trailTTL are dropped as new ones arrive.
func (m *Memory) AppendTrail(_ context.Context, orderID string, loc Location) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	t := m.trails[orderID]
	for len(t) > 0 && (time.Since(t[0].At) > trailTTL || len(t) >= maxTrail) {
		t = t[1:]
	}
	m.trails[orderID] = append(t, loc)
	return nil
}

// Trail implements Store.
func (m *Memory) Trail(_ context.Context, orderID string) ([]Location, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return append([]Location(nil), m.trails[orderID]...), nil
}

// DropTrail implements Store.
func (m *Memory) DropTrail(_ context.Context, orderID string) error {
	m.mu.Lock()
	delete(m.trails, orderID)
	m.mu.Unlock()
	return nil
}

// Update implements Store.
func (m *Memory) Update(_ context.Context, loc Location) error {
	m.mu.Lock()
	m.locs[loc.PilotID] = loc
	m.mu.Unlock()
	return nil
}

// Get implements Store.
func (m *Memory) Get(_ context.Context, pilotID string) (*Location, error) {
	m.mu.RLock()
	loc, ok := m.locs[pilotID]
	m.mu.RUnlock()
	if !ok || time.Since(loc.At) > staleAfter {
		return nil, nil
	}
	return &loc, nil
}

// Near implements Store with a simple scan (fast enough for tens of thousands of pilots).
func (m *Memory) Near(_ context.Context, lat, lng float64, radiusM, limit int) ([]Nearby, error) {
	m.mu.RLock()
	var out []Nearby
	for _, loc := range m.locs {
		if time.Since(loc.At) > staleAfter {
			continue
		}
		if d := HaversineM(lat, lng, loc.Lat, loc.Lng); d <= float64(radiusM) {
			out = append(out, Nearby{Location: loc, DistanceM: int(d)})
		}
	}
	m.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool { return out[i].DistanceM < out[j].DistanceM })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// Remove implements Store.
func (m *Memory) Remove(_ context.Context, pilotID string) error {
	m.mu.Lock()
	delete(m.locs, pilotID)
	m.mu.Unlock()
	return nil
}

// ---------------------------------------------------------------- redis

// Redis uses Redis GEO commands, shared by all servers.
type Redis struct {
	client *redis.Client
}

// NewRedis creates a Redis-backed store.
func NewRedis(c *redis.Client) *Redis { return &Redis{client: c} }

// Redis keys used by the store.
const (
	geoKey     = "hl:pilots:geo"
	detailsKey = "hl:pilots:loc:"
)

// Update implements Store.
func (r *Redis) Update(ctx context.Context, loc Location) error {
	raw, _ := json.Marshal(loc)
	pipe := r.client.TxPipeline()
	pipe.GeoAdd(ctx, geoKey, &redis.GeoLocation{Name: loc.PilotID, Longitude: loc.Lng, Latitude: loc.Lat})
	pipe.Set(ctx, detailsKey+loc.PilotID, raw, staleAfter)
	_, err := pipe.Exec(ctx)
	return err
}

// Get implements Store.
func (r *Redis) Get(ctx context.Context, pilotID string) (*Location, error) {
	raw, err := r.client.Get(ctx, detailsKey+pilotID).Bytes()
	if err == redis.Nil {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var loc Location
	if err := json.Unmarshal(raw, &loc); err != nil {
		return nil, err
	}
	return &loc, nil
}

// Near implements Store.
func (r *Redis) Near(ctx context.Context, lat, lng float64, radiusM, limit int) ([]Nearby, error) {
	res, err := r.client.GeoSearchLocation(ctx, geoKey, &redis.GeoSearchLocationQuery{
		GeoSearchQuery: redis.GeoSearchQuery{Longitude: lng, Latitude: lat, Radius: float64(radiusM), RadiusUnit: "m", Sort: "ASC", Count: limit * 2},
		WithDist:       true,
	}).Result()
	if err != nil {
		return nil, err
	}
	var out []Nearby
	for _, g := range res {
		loc, err := r.Get(ctx, g.Name)
		if err != nil || loc == nil {
			// Details expired: the pilot has gone quiet. Clean up the GEO entry too.
			_ = r.client.ZRem(ctx, geoKey, g.Name).Err()
			continue
		}
		out = append(out, Nearby{Location: *loc, DistanceM: int(g.Dist)})
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

// Remove implements Store.
func (r *Redis) Remove(ctx context.Context, pilotID string) error {
	pipe := r.client.TxPipeline()
	pipe.ZRem(ctx, geoKey, pilotID)
	pipe.Del(ctx, detailsKey+pilotID)
	_, err := pipe.Exec(ctx)
	return err
}

// trailKey is the Redis list holding an order's live trail.
func trailKey(orderID string) string { return "hl:trail:" + orderID }

// AppendTrail implements Store: a capped list that expires a day after the last point.
func (r *Redis) AppendTrail(ctx context.Context, orderID string, loc Location) error {
	raw, _ := json.Marshal(loc)
	pipe := r.client.TxPipeline()
	pipe.RPush(ctx, trailKey(orderID), raw)
	pipe.LTrim(ctx, trailKey(orderID), -maxTrail, -1)
	pipe.Expire(ctx, trailKey(orderID), trailTTL)
	_, err := pipe.Exec(ctx)
	return err
}

// Trail implements Store.
func (r *Redis) Trail(ctx context.Context, orderID string) ([]Location, error) {
	items, err := r.client.LRange(ctx, trailKey(orderID), 0, -1).Result()
	if err != nil {
		return nil, err
	}
	out := make([]Location, 0, len(items))
	for _, it := range items {
		var loc Location
		if json.Unmarshal([]byte(it), &loc) == nil {
			out = append(out, loc)
		}
	}
	return out, nil
}

// DropTrail implements Store.
func (r *Redis) DropTrail(ctx context.Context, orderID string) error {
	return r.client.Del(ctx, trailKey(orderID)).Err()
}

// FormatCoord prints a coordinate with ~1 m precision (enough, and avoids leaking more than needed).
func FormatCoord(v float64) string { return strconv.FormatFloat(v, 'f', 5, 64) }
