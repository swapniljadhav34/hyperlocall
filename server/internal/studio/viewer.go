package studio

// Who is asking for a screen: their place (?lat=&lng=, else the centre of X-Zone-Id), the services
// the Switchboard lets them see there (live for everyone, testing for listed testers only, off for
// nobody), their language and their app version.

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/catalog"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/services"
)

// viewer is the caller of a screen, hydrate or slot request.
type viewer struct {
	here           catalog.Here
	userID, phone  string
	zoneID, cityID int64
	lat, lng       float64
	// fromZone is true when the place is the zone's centre (no ?lat=&lng= sent).
	fromZone bool
	lang     string
	appVer   [3]int
	visible  map[string]bool
	testing  map[string]bool
	// visibleSig is the sorted visible service keys, for cache keys and etags.
	visibleSig string
	// preview is true for the Studio's own copy: every block shows, whatever its "When" says.
	preview bool
	// buyer caches whether the viewer has a delivered order (nil: not asked yet).
	buyer *bool
}

// Methods the data loaders use.
func (v *viewer) Here() catalog.Here      { return v.here }
func (v *viewer) Visible(key string) bool { return v.visible[key] }
func (v *viewer) CityID() int64           { return v.cityID }
func (v *viewer) ZoneID() int64           { return v.zoneID }
func (v *viewer) UserID() string          { return v.userID }
func (v *viewer) VisibleKeys() []string   { return v.here.Visible() }
func (v *viewer) actionShown(a SduiAction) bool {
	if a.ServiceKey != "" && !v.visible[a.ServiceKey] {
		return false
	}
	return a.Type != ActOpenService || v.visible[a.Target]
}

// viewerOf works out the caller of a request.
func (s *Service) viewerOf(r *http.Request) (*viewer, error) {
	ctx := r.Context()
	v := &viewer{lang: langOf(r.Header.Get("Accept-Language")), appVer: parseVersion(r.Header.Get("X-App-Version"))}
	v.userID, v.phone = s.caller(r)
	lat, okLat := httpx.QueryFloat(r, "lat")
	lng, okLng := httpx.QueryFloat(r, "lng")
	switch {
	case okLat && okLng:
		if lat < -90 || lat > 90 || lng < -180 || lng > 180 {
			return nil, httpx.BadRequest("bad_location", "lat and lng are out of range.")
		}
		v.lat, v.lng = lat, lng
	case r.Header.Get("X-Zone-Id") != "":
		zone, err := strconv.ParseInt(r.Header.Get("X-Zone-Id"), 10, 64)
		if err != nil || zone <= 0 {
			return nil, httpx.BadRequest("bad_zone", "X-Zone-Id is a zone number.")
		}
		var ok bool
		if v.lat, v.lng, ok = s.zonePoint(ctx, zone); !ok {
			return nil, httpx.NotFound("This zone is not served.")
		}
		v.fromZone = true
	default:
		return nil, httpx.BadRequest("location_required", "Send X-Zone-Id, or lat and lng.")
	}
	return v, s.locateViewer(ctx, v)
}

// viewerAt is a viewer at a chosen point (the Studio's preview), as a visitor.
func (s *Service) viewerAt(ctx context.Context, lat, lng float64, lang string) (*viewer, error) {
	v := &viewer{lat: lat, lng: lng, lang: lang, appVer: [3]int{999, 999, 999}}
	return v, s.locateViewer(ctx, v)
}

// locateViewer fills the zone, the visible services and the catalogue's view of the point.
func (s *Service) locateViewer(ctx context.Context, v *viewer) error {
	place, err := services.Locate(ctx, s.Pool, v.lat, v.lng)
	if err != nil {
		return err
	}
	v.zoneID, v.cityID = place.ZoneID, place.CityID
	list, err := s.Catalog.VisibleAt(ctx, place, v.phone)
	if err != nil {
		return err
	}
	v.visible, v.testing = map[string]bool{}, map[string]bool{}
	keys := make([]string, 0, len(list))
	for _, x := range list {
		v.visible[x.Key] = true
		v.testing[x.Key] = x.Testing
		keys = append(keys, x.Key)
	}
	slices.Sort(keys)
	v.visibleSig = strings.Join(keys, ",")
	v.here, err = s.Shop.HereAt(ctx, v.lat, v.lng, v.phone)
	return err
}

// placeKey names the viewer's place in hydration cache keys: the zone when the zone's centre is
// used, else the point rounded to about 100 metres.
func (v *viewer) placeKey() string {
	if v.fromZone {
		return "z" + strconv.FormatInt(v.zoneID, 10)
	}
	return "p" + strconv.FormatFloat(v.lat, 'f', 3, 64) + "," + strconv.FormatFloat(v.lng, 'f', 3, 64)
}

// caller is the signed-in customer's id and phone ("", "" for a visitor).
func (s *Service) caller(r *http.Request) (string, string) {
	raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || raw == "" || s.Tokens == nil {
		return "", ""
	}
	p, err := s.Tokens.Parse(raw)
	if err != nil || p.Kind != auth.KindCustomer {
		return "", ""
	}
	var phone *string
	_ = s.Pool.QueryRow(r.Context(), `SELECT phone FROM users WHERE id = $1 AND deleted_at IS NULL AND NOT is_blocked`, p.ID).Scan(&phone)
	if phone == nil {
		return "", ""
	}
	return p.ID, *phone
}

// zonePoints remembers each zone's centre (a point inside it) for ten minutes.
var zonePoints sync.Map // int64 → zonePointEntry

type zonePointEntry struct {
	lat, lng float64
	ok       bool
	at       time.Time
}

// zonePoint is a point inside an active zone.
func (s *Service) zonePoint(ctx context.Context, zone int64) (float64, float64, bool) {
	if e, ok := zonePoints.Load(zone); ok {
		if x := e.(zonePointEntry); time.Since(x.at) < 10*time.Minute {
			return x.lat, x.lng, x.ok
		}
	}
	var e zonePointEntry
	err := s.Pool.QueryRow(ctx, `SELECT ST_Y(p), ST_X(p) FROM (SELECT ST_PointOnSurface(area::geometry) AS p FROM zones
		WHERE id = $1 AND is_active) x`, zone).Scan(&e.lat, &e.lng)
	e.ok, e.at = err == nil, time.Now()
	zonePoints.Store(zone, e)
	return e.lat, e.lng, e.ok
}

// langOf picks en, hi or mr from Accept-Language (first supported one, else en).
func langOf(h string) string {
	for _, part := range strings.Split(h, ",") {
		tag, _, _ := strings.Cut(strings.TrimSpace(part), ";")
		base, _, _ := strings.Cut(strings.ToLower(tag), "-")
		if base == "en" || base == "hi" || base == "mr" {
			return base
		}
	}
	return "en"
}

// parseVersion reads "1.4.0" (missing or bad = 0.0.0, so version-gated blocks stay hidden).
func parseVersion(s string) [3]int {
	var out [3]int
	s = strings.TrimPrefix(strings.TrimSpace(s), "v")
	if base, _, ok := strings.Cut(s, "+"); ok {
		s = base
	}
	if base, _, ok := strings.Cut(s, "-"); ok {
		s = base
	}
	parts := strings.Split(s, ".")
	for i := 0; i < 3 && i < len(parts); i++ {
		n, err := strconv.Atoi(parts[i])
		if err != nil || n < 0 {
			return [3]int{}
		}
		out[i] = n
	}
	return out
}

// versionAtLeast reports whether app version have is at least want ("" = no minimum).
func versionAtLeast(have [3]int, want string) bool {
	if want == "" {
		return true
	}
	w := parseVersion(want)
	for i := range 3 {
		if have[i] != w[i] {
			return have[i] > w[i]
		}
	}
	return true
}
