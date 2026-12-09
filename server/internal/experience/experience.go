// Package experience is the single app start call and the admin-managed content (MASTER_PROMPT 5.4
// and 5.10):
//
//   - GET /v1/experience?app=customer&lat=..&lng=.. returns the theme (version, manifest address and
//     hash), the service tabs visible here with their names, icons (with fallbacks) and colours, the
//     banners of each tab filtered by schedule, city and audience, the feature switches, the
//     minimum app version, the text pack version and the support contacts. The answer is cached per
//     area (geohash-6) for 60 seconds and carries an ETag (an unchanged answer is a 304);
//   - GET /v1/tabs/{key}/feed: a tab's banners and the nearby stores with their approved heroes;
//   - the console's tabs, banners, store heroes (stores propose, the admin approves) and texts in
//     English, Hindi and Marathi (cms.go).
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

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/cache"
	"hyperlocall/internal/db"
	"hyperlocall/internal/flags"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/media"
	"hyperlocall/internal/services"
	"hyperlocall/internal/settings"
	"hyperlocall/internal/support"
	"hyperlocall/internal/themes"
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
	// Themes chooses the theme.
	Themes *themes.Service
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
	mux.HandleFunc("GET /v1/tabs/{key}/feed", s.feed)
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

// Tab is one service tab as the app shows it.
type Tab struct {
	Key         string            `json:"key"`
	Title       map[string]string `json:"title"`
	AccentColor string            `json:"accent_color"`
	SoldAs      string            `json:"sold_as"`
	// Mode is "transactional" (orders and payment) or "directory_lead_gen" (listing with Call and
	// WhatsApp only); the app opens the Directory shell for the second.
	Mode       string              `json:"mode"`
	Icon       *media.View         `json:"icon,omitempty"`
	Testing    bool                `json:"testing,omitempty"`
	Categories []services.Category `json:"categories"`
	Banners    []Banner            `json:"banners"`
}

// Banner is one banner as the app shows it.
type Banner struct {
	ID    string            `json:"id"`
	Title map[string]string `json:"title"`
	Media *media.View       `json:"media"`
	Link  string            `json:"link,omitempty"`
}

// banners returns the banners of a tab ("" = home) live now in a city for an audience.
func (s *Service) banners(ctx context.Context, q db.Querier, serviceKey string, cityID int64, audience string, now time.Time, visible []string) ([]Banner, error) {
	allKeys, err := s.Catalog.Keys(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT id::text, title_en, title_hi, title_mr, media_id::text, link FROM banners
		WHERE is_active AND coalesce(service_key, '') = $1 AND (cardinality(city_ids) = 0 OR $2 = ANY(city_ids))
		  AND (audience = 'all' OR audience = $3) AND (starts_at IS NULL OR starts_at <= $4) AND (ends_at IS NULL OR ends_at > $4)
		ORDER BY sort_order, created_at LIMIT 10`, serviceKey, cityID, audience, now)
	if err != nil {
		return nil, err
	}
	type raw struct{ id, en, hi, mr, mediaID, link string }
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (raw, error) {
		var b raw
		return b, r.Scan(&b.id, &b.en, &b.hi, &b.mr, &b.mediaID, &b.link)
	})
	if err != nil {
		return nil, err
	}
	out := []Banner{}
	for _, b := range list {
		if services.LinkHidden(b.link, allKeys, visible) {
			continue // never point anyone into a service they cannot see (off = invisible)
		}
		v, err := s.Media.Describe(ctx, q, b.mediaID)
		if err != nil {
			return nil, err
		}
		if v == nil {
			continue // broken with no fallback: leave it out rather than show a broken picture
		}
		out = append(out, Banner{ID: b.id, Title: map[string]string{"en": b.en, "hi": b.hi, "mr": b.mr}, Media: v, Link: b.link})
	}
	return out, nil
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

// Changed makes the next start calls build fresh answers (a theme, tab, banner, hero or text
// changed), so a publish or a roll back shows at once instead of after the 60-second cache.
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
	now := time.Now()
	place := services.Place{Lat: lat, Lng: lng}
	if app == "customer" {
		var err error
		if place, err = services.Locate(ctx, s.Pool, lat, lng); err != nil {
			return nil, err
		}
	}
	out := map[string]any{"app": app, "served": place.CityID != 0, "city_id": place.CityID,
		"min_app_version": s.Settings.Text("experience.min_version_" + app), "support": s.Support.Contacts()}
	theme, err := s.Themes.Current(ctx, s.Pool, app, place.CityID, now)
	if err != nil {
		return nil, err
	}
	if theme != nil {
		out["theme"] = map[string]any{"id": theme.ID, "version": theme.Version, "hash": theme.Hash, "manifest_url": "/v1/themes/" + theme.ID + "/manifest"}
	}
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
		visible, err := s.Catalog.VisibleAt(ctx, place, phone)
		if err != nil {
			return nil, err
		}
		visibleKeys := visibleKeysOf(visible)
		tabs := []Tab{}
		for _, v := range visible {
			t := Tab{Key: v.Key, Title: map[string]string{"en": v.NameEN, "hi": v.NameHI, "mr": v.NameMR}, AccentColor: v.AccentColor, SoldAs: v.SoldAs,
				Mode: v.Mode, Testing: v.Testing, Categories: v.Categories}
			var icon *string
			var en, hi, mr string
			if err := s.Pool.QueryRow(ctx, `SELECT icon_media_id::text, tab_title_en, tab_title_hi, tab_title_mr FROM services WHERE key = $1`, v.Key).
				Scan(&icon, &en, &hi, &mr); err != nil {
				return nil, err
			}
			for lang, title := range map[string]string{"en": en, "hi": hi, "mr": mr} {
				if title != "" {
					t.Title[lang] = title // the admin's tab title beats the service's name
				}
			}
			if icon != nil {
				if t.Icon, err = s.Media.Describe(ctx, s.Pool, *icon); err != nil {
					return nil, err
				}
			}
			if t.Banners, err = s.banners(ctx, s.Pool, v.Key, place.CityID, audience, now, visibleKeys); err != nil {
				return nil, err
			}
			tabs = append(tabs, t)
		}
		out["tabs"] = tabs
		home, err := s.banners(ctx, s.Pool, "", place.CityID, audience, now, visibleKeys)
		if err != nil {
			return nil, err
		}
		out["home_banners"] = home
	}
	return json.Marshal(out)
}

// feed is one tab's content at a place: its banners and the nearby stores that serve it, each with
// its approved hero and the seller's name (?lat=&lng=).
func (s *Service) feed(w http.ResponseWriter, r *http.Request) {
	lat, okLat := httpx.QueryFloat(r, "lat")
	lng, okLng := httpx.QueryFloat(r, "lng")
	if !okLat || !okLng {
		httpx.WriteError(w, r, httpx.BadRequest("location_required", "Send lat and lng."))
		return
	}
	key := r.PathValue("key")
	phone, audience := s.caller(r)
	place, err := services.Locate(r.Context(), s.Pool, lat, lng)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	visible, err := s.Catalog.VisibleAt(r.Context(), place, phone)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	shown := false
	for _, v := range visible {
		shown = shown || v.Key == key
	}
	if !shown {
		httpx.WriteError(w, r, httpx.NotFound("This service is not available here."))
		return
	}
	banners, err := s.banners(r.Context(), s.Pool, key, place.CityID, audience, time.Now(), visibleKeysOf(visible))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	rows, err := s.Pool.Query(r.Context(), `SELECT st.id::text, st.name, CASE WHEN pa.legal_name <> '' THEN pa.legal_name ELSE pa.display_name END, st.rating_avg_x100,
		h.media_id::text, coalesce(h.headline, ''),
		round(ST_Distance(st.location, ST_SetSRID(ST_MakePoint($2, $1), 4326)::geography))::int
		FROM stores st JOIN partners pa ON pa.id = st.partner_id JOIN store_services ss ON ss.store_id = st.id AND ss.service_key = $3
		LEFT JOIN store_heroes h ON h.store_id = st.id AND h.status = 'approved'
		WHERE st.can_sell AND `+services.StoreAllowedSQL("st", "$3")+`
		  AND ST_DWithin(st.location, ST_SetSRID(ST_MakePoint($2, $1), 4326)::geography, st.delivery_radius_m)
		ORDER BY 7 LIMIT 40`, lat, lng, key)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	type store struct {
		id, name, seller, headline string
		rating, distance           int
		hero                       *string
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (store, error) {
		var st store
		return st, row.Scan(&st.id, &st.name, &st.seller, &st.rating, &st.hero, &st.headline, &st.distance)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	stores := []map[string]any{}
	for _, st := range list {
		item := map[string]any{"store_id": st.id, "name": st.name, "seller_name": st.seller, "rating_x100": st.rating, "distance_m": st.distance}
		if st.hero != nil {
			v, err := s.Media.Describe(r.Context(), s.Pool, *st.hero)
			if err != nil {
				httpx.WriteError(w, r, err)
				return
			}
			if v != nil {
				item["hero"] = map[string]any{"media": v, "headline": st.headline}
			}
		}
		stores = append(stores, item)
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"tab": key, "banners": banners, "stores": stores})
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

// visibleKeysOf lists the keys of visible services.
func visibleKeysOf(list []services.Visible) []string {
	keys := make([]string, 0, len(list))
	for _, v := range list {
		keys = append(keys, v.Key)
	}
	return keys
}
