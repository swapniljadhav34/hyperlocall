// Package experience is the single app start call and the admin-managed texts:
//
//   - GET /v1/experience?app=customer&lat=..&lng=.. returns whether the place is served (its city
//     and zone, which the app sends as X-Zone-Id to the screen API), the Studio screens to open
//     (the app_top_tabs strip and the home screen; their look, tabs and banners are Studio docs),
//     the feature switches, the minimum app version, the text pack version and the support
//     contacts. The answer is cached per area (geohash-6) for 60 seconds and carries an ETag (an
//     unchanged answer is a 304);
//   - the console's texts in English, Hindi and Marathi (cms.go).
package experience

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/cache"
	"hyperlocall/internal/flags"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/media"
	"hyperlocall/internal/services"
	"hyperlocall/internal/settings"
	"hyperlocall/internal/support"
)

// init registers the minimum app versions.
func init() {
	for _, app := range []string{"customer", "partner", "pilot", "admin"} {
		settings.Register(settings.Def{Key: "experience.min_version_" + app, Group: "Apps", Kind: settings.KindText, Default: "1.0.0",
			Pattern: `^[0-9]{1,3}\.[0-9]{1,3}\.[0-9]{1,3}$`, PatternHelp: "like 1.4.0", Label: "Oldest " + app + " app version allowed",
			Help: "Older apps are asked to update."})
	}
}

// Service serves the start call, feeds and content.
type Service struct {
	// Pool is the database.
	Pool *pgxpool.Pool
	// Settings holds the app versions.
	Settings *settings.Store
	// Tokens reads an optional sign-in (testing phones, audiences) and guards the console.
	Tokens *auth.Tokens
	// Catalog applies the visibility rule.
	Catalog *services.Catalog
	// Media describes pictures.
	Media *media.Service
	// Flags are the feature switches.
	Flags *flags.Flags
	// Support gives the contacts.
	Support *support.Service
	// Cache keeps answers per area for 60 seconds.
	Cache cache.Cache
	// TrustProxy makes ClientIP read X-Forwarded-For (behind Caddy only).
	TrustProxy bool
}

// Routes registers the public and console endpoints.
func (s *Service) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/experience", s.start)
	mux.HandleFunc("GET /v1/texts", s.texts)
	s.cmsRoutes(mux)
}

// geohash encodes a point to precision 6 (about 1.2 km × 0.6 km), the cache's area.
func geohash(lat, lng float64) string {
	const base32 = "0123456789bcdefghjkmnpqrstuvwxyz"
	latLo, latHi, lngLo, lngHi := -90.0, 90.0, -180.0, 180.0
	var out strings.Builder
	bit, ch, even := 0, 0, true
	for out.Len() < 6 {
		if even {
			mid := (lngLo + lngHi) / 2
			if lng >= mid {
				ch, lngLo = ch<<1|1, mid
			} else {
				ch, lngHi = ch<<1, mid
			}
		} else {
			mid := (latLo + latHi) / 2
			if lat >= mid {
				ch, latLo = ch<<1|1, mid
			} else {
				ch, latHi = ch<<1, mid
			}
		}
		even = !even
		if bit++; bit == 5 {
			out.WriteByte(base32[ch])
			bit, ch = 0, 0
		}
	}
	return out.String()
}

// caller reads an optional customer sign-in: the phone (for testing services) and whether they have
// ordered before (for "new" and "returning" banners). A missing or bad token is a visitor.
func (s *Service) caller(r *http.Request) (phone, audience string) {
	audience = "new"
	raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || raw == "" {
		return "", audience
	}
	p, _, err := s.Tokens.Check(r.Context(), raw)
	if err != nil || p.Kind != auth.KindCustomer {
		return "", audience
	}
	var ph *string
	var delivered bool
	_ = s.Pool.QueryRow(r.Context(), `SELECT phone, EXISTS (SELECT 1 FROM orders o WHERE o.user_id = users.id AND o.delivered_at IS NOT NULL)
		FROM users WHERE id::text = $1 AND deleted_at IS NULL AND NOT is_blocked`, p.ID).Scan(&ph, &delivered)
	if delivered {
		audience = "returning"
	}
	if ph != nil {
		phone = *ph
	}
	return phone, audience
}

// versionKey holds the content version, part of every start call's cache key.
const versionKey = "exp:version"

// version returns the current content version ("0" before any change).
func (s *Service) version(ctx context.Context) string {
	v, err := s.Cache.Get(ctx, versionKey)
	if err != nil || len(v) == 0 {
		return "0"
	}
	return string(v)
}

// Changed makes the next start calls build fresh answers (a service, flag or text changed), so a
// change shows at once instead of after the 60-second cache.
func (s *Service) Changed(ctx context.Context) {
	_ = s.Cache.Set(ctx, versionKey, []byte(strconv.FormatInt(time.Now().UnixNano(), 36)), 30*24*time.Hour)
}

// start is the single app start call.
func (s *Service) start(w http.ResponseWriter, r *http.Request) {
	app := r.URL.Query().Get("app")
	if !slices.Contains([]string{"customer", "partner", "pilot", "admin"}, app) {
		httpx.WriteError(w, r, httpx.BadRequest("app_required", "Send app=customer, partner, pilot or admin."))
		return
	}
	lat, okLat := httpx.QueryFloat(r, "lat")
	lng, okLng := httpx.QueryFloat(r, "lng")
	if app == "customer" && (!okLat || !okLng || lat < -90 || lat > 90 || lng < -180 || lng > 180) {
		httpx.WriteError(w, r, httpx.BadRequest("location_required", "Send lat and lng."))
		return
	}
	phone, audience := "", "new"
	if app == "customer" {
		phone, audience = s.caller(r)
	}
	who := "visitor"
	if phone != "" {
		sum := sha256.Sum256([]byte(phone)) // the phone itself never goes into the cache key
		who = hex.EncodeToString(sum[:6])
	}
	key := "exp:" + s.version(r.Context()) + ":" + app + ":" + geohash(lat, lng) + ":" + audience + ":" + who
	body, err := s.Cache.Get(r.Context(), key)
	if err != nil {
		if body, err = s.build(r.Context(), app, lat, lng, phone, audience); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		_ = s.Cache.Set(r.Context(), key, body, 60*time.Second)
	}
	sum := sha256.Sum256(body)
	etag := `"` + hex.EncodeToString(sum[:12]) + `"`
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "private, max-age=60")
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write(body)
}

// build makes the start call's answer.
func (s *Service) build(ctx context.Context, app string, lat, lng float64, phone, audience string) ([]byte, error) {
	place := services.Place{Lat: lat, Lng: lng}
	if app == "customer" {
		var err error
		if place, err = services.Locate(ctx, s.Pool, lat, lng); err != nil {
			return nil, err
		}
	}
	out := map[string]any{"app": app, "served": place.CityID != 0, "city_id": place.CityID,
		"min_app_version": s.Settings.Text("experience.min_version_" + app), "support": s.Support.Contacts()}
	var textsVersion time.Time
	_ = s.Pool.QueryRow(ctx, `SELECT coalesce(max(updated_at), 'epoch') FROM texts`).Scan(&textsVersion)
	out["texts_version"] = textsVersion.Unix()
	fl, err := s.Flags.List(ctx)
	if err != nil {
		return nil, err
	}
	switches := map[string]bool{}
	for _, f := range fl {
		switches[f.Key] = f.Enabled
	}
	out["flags"] = switches
	if app == "customer" {
		out["zone_id"] = place.ZoneID
		// The screens are Studio docs: the top tab strip (filtered per caller by the Switchboard) and
		// the home screen, read from GET /v1/screens/{slug}.
		out["screens"] = map[string]string{"tabs": "app_top_tabs", "home": "home"}
	}
	return json.Marshal(out)
}

// texts returns the editable texts in one language (?lang=en|hi|mr, English when a translation is
// missing), with the pack's version.
func (s *Service) texts(w http.ResponseWriter, r *http.Request) {
	lang := r.URL.Query().Get("lang")
	if lang != "hi" && lang != "mr" {
		lang = "en"
	}
	// lang is one of three fixed column names. A key with no line in lang gets the English line and
	// is listed in "missing", so the app can prefer its own bundled Hindi/Marathi wording over an
	// English stand-in.
	rows, err := s.Pool.Query(r.Context(), `SELECT key, coalesce(nullif(`+lang+`, ''), en), `+lang+` = '', updated_at FROM texts ORDER BY key`)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out := map[string]string{}
	missing := []string{}
	var version time.Time
	for rows.Next() {
		var k, v string
		var fellBack bool
		var at time.Time
		if err := rows.Scan(&k, &v, &fellBack, &at); err != nil {
			rows.Close()
			httpx.WriteError(w, r, err)
			return
		}
		out[k] = v
		if fellBack {
			missing = append(missing, k)
		}
		if at.After(version) {
			version = at
		}
	}
	rows.Close()
	w.Header().Set("Cache-Control", "public, max-age=300")
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"lang": lang, "version": version.Unix(), "texts": out, "missing": missing})
}
