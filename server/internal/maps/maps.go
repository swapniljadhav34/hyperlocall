// Package maps answers the few map questions the platform must pay for — road routes, address
// search and "what address is at this pin" — while spending as little as possible:
//
//  1. Every answer is cached (memory/Redis for speed, PostgreSQL so it survives restarts) and
//     looked up with rounded coordinates, so nearly identical questions are paid for once.
//  2. Identical questions arriving at the same moment share one upstream call (single-flight).
//  3. Each paid API has a daily budget set in the admin console. When it is used up, a free
//     fallback answers instead (straight-line estimates, or "drop a pin") — the app keeps working.
//  4. Fees, ETAs and dispatch use free distance estimates; live tracking uses the pilot's own GPS
//     drawn on the cached route. Google is never polled for tracking.
//
// Google's terms allow caching coordinates for up to 30 days, so no cached answer lives longer.
package maps

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/sync/singleflight"

	"hyperlocall/internal/cache"
	"hyperlocall/internal/geo"
	"hyperlocall/internal/routing"
)

// Route is a road route between two points.
type Route struct {
	Polyline  string `json:"polyline"` // Google-encoded path, simplified
	DistanceM int    `json:"distance_m"`
	DurationS int    `json:"duration_s"`
	Estimated bool   `json:"estimated"` // true = free estimate, not a real road route
}

// Place is one address-search suggestion.
type Place struct {
	ID        string `json:"id"`
	Primary   string `json:"primary"`
	Secondary string `json:"secondary"`
}

// Address is a resolved address.
type Address struct {
	Line      string  `json:"line"`     // full formatted address
	Locality  string  `json:"locality"` // area / sublocality
	City      string  `json:"city"`
	Pincode   string  `json:"pincode"`
	StateCode string  `json:"state_code"` // GST state code when known
	Lat       float64 `json:"lat"`
	Lng       float64 `json:"lng"`
}

// Provider is a maps company (Google) or the free fake used in development and tests.
type Provider interface {
	Name() string
	Route(ctx context.Context, from, to geo.LatLng, vehicle string) (Route, error)
	Reverse(ctx context.Context, at geo.LatLng) (Address, error)
	Autocomplete(ctx context.Context, input string, near geo.LatLng, session string) ([]Place, error)
	PlaceDetails(ctx context.Context, placeID, session string) (Address, error)
}

// Settings is the part of the platform settings the maps service reads.
type Settings interface {
	Text(key string) string
	Secret(key string) string
	Int(key string) int64
}

// The paid APIs, used for budgets and usage reports.
const (
	APIRoutes       = "routes"
	APIGeocode      = "geocode"
	APIAutocomplete = "autocomplete"
	APIPlaceDetails = "place_details"
)

// cacheTTL is how long answers are kept (Google allows at most 30 days for coordinates).
var cacheTTL = map[string]time.Duration{
	APIRoutes:       30 * 24 * time.Hour,
	APIGeocode:      30 * 24 * time.Hour,
	APIAutocomplete: 7 * 24 * time.Hour,
	APIPlaceDetails: 30 * 24 * time.Hour,
}

// Service is the cost-controlled maps front door used by the rest of the backend.
type Service struct {
	Pool     *pgxpool.Pool
	Cache    cache.Cache
	Settings Settings
	// Provider overrides the provider chosen from the settings (tests use the fake).
	Provider Provider
	// Roads is our own OSRM, used for routes before any paid provider (nil = not used).
	Roads *routing.Client

	group singleflight.Group

	// localMu and localCalls count paid calls per day when there is no database (unit tests only).
	localMu    sync.Mutex
	localCalls map[string]int64
}

// provider returns the maps company to use right now.
func (s *Service) provider() Provider {
	if s.Provider != nil {
		return s.Provider
	}
	if s.Settings == nil {
		return Fake{} // unit tests without settings
	}
	switch s.Settings.Text("maps.provider") {
	case "fake":
		return Fake{}
	case "ola":
		if key := s.Settings.Secret("maps.ola_api_key"); key != "" {
			return &Ola{APIKey: key}
		}
	case "google":
		if key := s.Settings.Secret("maps.google_api_key"); key != "" {
			return &Google{APIKey: key}
		}
	}
	// "own", or a paid company without its key: our own data only. Never the fake provider, which
	// makes up addresses.
	return Own{Pool: s.Pool}
}

// ErrBudget means today's budget for a paid API is used up.
var ErrBudget = errors.New("daily maps budget reached")

// budget returns today's call limit for an API. 0 means no paid calls at all: there is no
// "unlimited" setting, so a paid maps bill can never run away (security review, step 14).
func (s *Service) budget(api string) int64 {
	if s.Settings == nil {
		return 0
	}
	return s.Settings.Int("maps.daily_limit_" + api)
}

// spend records one paid call and refuses it when the daily budget is used up. The counter is
// increased before the call, so many servers together can never overspend.
func (s *Service) spend(ctx context.Context, api string) error {
	switch s.provider().(type) {
	case Fake, Own:
		return nil // the test provider and our own data cost nothing
	}
	if s.Settings != nil && s.Settings.Text("maps.paid_paused") == "true" {
		return ErrBudget // paused: behave exactly as when the day's budget is used up
	}
	limit := s.budget(api)
	if limit <= 0 {
		return ErrBudget // no budget: no paid call
	}
	if s.Pool == nil {
		s.localMu.Lock()
		defer s.localMu.Unlock()
		if s.localCalls == nil {
			s.localCalls = map[string]int64{}
		}
		key := time.Now().Format("2006-01-02") + ":" + api
		s.localCalls[key]++
		if s.localCalls[key] > limit {
			return ErrBudget
		}
		return nil
	}
	var calls int64
	err := s.Pool.QueryRow(ctx, `INSERT INTO maps_usage (day, api, calls) VALUES ((now() AT TIME ZONE 'Asia/Kolkata')::date, $1, 1)
		ON CONFLICT (day, api) DO UPDATE SET calls = maps_usage.calls + 1 RETURNING calls`, api).Scan(&calls)
	if err != nil {
		return err
	}
	if calls > limit {
		return ErrBudget
	}
	return nil
}

// cached looks up key in the fast cache, then in the database, and otherwise calls fetch (once,
// even if many requests ask at the same moment), storing the answer in both places.
func cached[T any](ctx context.Context, s *Service, api, key string, fetch func() (T, error)) (T, bool, error) {
	var zero T
	fullKey := "maps:" + api + ":" + key
	if s.Cache != nil {
		if b, err := s.Cache.Get(ctx, fullKey); err == nil {
			var v T
			if json.Unmarshal(b, &v) == nil {
				return v, true, nil
			}
		}
	}
	if s.Pool != nil {
		var raw []byte
		err := s.Pool.QueryRow(ctx, `SELECT value FROM maps_cache WHERE key = $1 AND expires_at > now()`, fullKey).Scan(&raw)
		if err == nil {
			var v T
			if json.Unmarshal(raw, &v) == nil {
				if s.Cache != nil {
					_ = s.Cache.Set(ctx, fullKey, raw, time.Hour)
				}
				return v, true, nil
			}
		}
	}
	res, err, _ := s.group.Do(fullKey, func() (any, error) {
		if err := s.spend(ctx, api); err != nil {
			return zero, err
		}
		v, err := fetch()
		if err != nil {
			return zero, err
		}
		raw, err := json.Marshal(v)
		if err == nil {
			ttl := cacheTTL[api]
			if s.Cache != nil {
				_ = s.Cache.Set(ctx, fullKey, raw, min(ttl, 6*time.Hour))
			}
			if s.Pool != nil {
				_, _ = s.Pool.Exec(ctx, `INSERT INTO maps_cache (key, kind, value, expires_at) VALUES ($1, $2, $3, now() + $4::interval)
					ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, expires_at = EXCLUDED.expires_at, created_at = now()`,
					fullKey, api, raw, fmt.Sprintf("%d seconds", int(ttl.Seconds())))
			}
		}
		return v, nil
	})
	if err != nil {
		return zero, false, err
	}
	return res.(T), false, nil
}

// Route returns the road route between two points for a vehicle: from our own OSRM when it is set
// up, otherwise from the cache or the paid provider.
// If the provider fails or the budget is used up, a free estimate is returned instead.
func (s *Service) Route(ctx context.Context, from, to geo.LatLng, vehicle string) Route {
	// The road is the same for bikes and bicycles, so both share one cached (two-wheeler) route;
	// only the riding time differs.
	key := fmt.Sprintf("%.4f,%.4f:%.4f,%.4f", geo.Round(from.Lat, 4), geo.Round(from.Lng, 4), geo.Round(to.Lat, 4), geo.Round(to.Lng, 4))
	// Our own OSRM first (free, no budget used); the paid provider only when it is not set up.
	if s.Roads.Ready() {
		if leg := s.Roads.Route(ctx, from, to, vehicle); !leg.Estimated {
			return simplifyRoute(Route{Polyline: leg.Polyline, DistanceM: leg.DistanceM, DurationS: leg.DurationS})
		}
	}
	p := s.provider()
	r, _, err := cached(ctx, s, APIRoutes, p.Name()+":"+key, func() (Route, error) {
		r, err := p.Route(ctx, from, to, "bike")
		if err != nil {
			return Route{}, err
		}
		return simplifyRoute(r), nil
	})
	if err != nil {
		if !errors.Is(err, ErrBudget) {
			slog.WarnContext(ctx, "maps route failed; using an estimate", "provider", p.Name(), "err", err)
		}
		r, _ = Fake{}.Route(ctx, from, to, "bike")
		r.Estimated = true
	}
	if vehicle == "bicycle" {
		r.DurationS = r.DurationS * 25 / 12 // a bicycle averages ~12 km/h against ~25 km/h on a bike
	}
	return r
}

// simplifyRoute trims a provider's detailed path to ~15 m precision (much smaller to store,
// send to phones and search in PostGIS) while keeping its length.
func simplifyRoute(r Route) Route {
	pts, err := geo.DecodePolyline(r.Polyline)
	if err != nil || len(pts) < 3 {
		return r
	}
	r.Polyline = geo.EncodePolyline(geo.Simplify(pts, 15))
	return r
}

// Reverse returns the address at a map pin (rounded to ~11 m for caching). On failure it
// returns an empty address with the coordinates, and the customer types the details.
func (s *Service) Reverse(ctx context.Context, at geo.LatLng) Address {
	key := fmt.Sprintf("%.4f,%.4f", geo.Round(at.Lat, 4), geo.Round(at.Lng, 4))
	p := s.provider()
	a, _, err := cached(ctx, s, APIGeocode, p.Name()+":"+key, func() (Address, error) { return p.Reverse(ctx, at) })
	if err != nil {
		return Address{Lat: at.Lat, Lng: at.Lng}
	}
	a.Lat, a.Lng = at.Lat, at.Lng // keep the exact pin the customer chose
	return a
}

// Autocomplete returns address suggestions. Queries shorter than 3 letters are never sent
// (each keystroke would cost money); results are cached per text and neighbourhood.
func (s *Service) Autocomplete(ctx context.Context, input string, near geo.LatLng, session string) []Place {
	q := strings.ToLower(strings.Join(strings.Fields(input), " "))
	if len([]rune(q)) < 3 || len(q) > 120 {
		return []Place{}
	}
	key := fmt.Sprintf("%.2f,%.2f:%s", geo.Round(near.Lat, 2), geo.Round(near.Lng, 2), q)
	p := s.provider()
	list, _, err := cached(ctx, s, APIAutocomplete, p.Name()+":"+key, func() ([]Place, error) {
		return p.Autocomplete(ctx, q, near, session)
	})
	if err != nil || list == nil {
		return []Place{}
	}
	return list
}

// PlaceDetails resolves a suggestion into an address with coordinates.
func (s *Service) PlaceDetails(ctx context.Context, placeID, session string) (Address, error) {
	if placeID == "" || len(placeID) > 300 {
		return Address{}, errors.New("invalid place")
	}
	p := s.provider()
	a, _, err := cached(ctx, s, APIPlaceDetails, p.Name()+":"+placeID, func() (Address, error) {
		return p.PlaceDetails(ctx, placeID, session)
	})
	return a, err
}

// Usage returns paid calls per API for the last n days (for the admin cost dashboard).
func (s *Service) Usage(ctx context.Context, days int) (map[string][]map[string]any, error) {
	rows, err := s.Pool.Query(ctx, `SELECT day::text, api, calls FROM maps_usage
		WHERE day > (now() AT TIME ZONE 'Asia/Kolkata')::date - $1 ORDER BY day`, days)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]map[string]any{}
	for rows.Next() {
		var day, api string
		var calls int
		if err := rows.Scan(&day, &api, &calls); err != nil {
			return nil, err
		}
		out[api] = append(out[api], map[string]any{"day": day, "calls": calls, "limit": s.budget(api)})
	}
	return out, rows.Err()
}

// Sweep deletes expired cache rows (run daily by a background job).
func (s *Service) Sweep(ctx context.Context) error {
	_, err := s.Pool.Exec(ctx, `DELETE FROM maps_cache WHERE expires_at < now()`)
	return err
}
