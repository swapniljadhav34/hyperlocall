// Package merch is merchandising: #tags, campaigns (the business object behind promotions and brand
// funding; their screens are Studio docs), brand accounts with their wallet and reports (the admin
// acts for brands), and measurement: views, clicks and adds keyed by a hashed device only,
// attribution of orders and A/B variants. Screens themselves (heroes, sections, banners, themes,
// festivals) are Studio docs now (package studio).
//
// Prices, discounts and stock are never stored here: they come from offers and promotions when
// read (package catalog and listing). A service that is off is invisible here too.
package merch

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/cache"
	"hyperlocall/internal/catalog"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/media"
	"hyperlocall/internal/notify"
	"hyperlocall/internal/perms"
	"hyperlocall/internal/promo"
	"hyperlocall/internal/services"
	"hyperlocall/internal/settings"
)

// Service serves merchandising.
type Service struct {
	Pool     *pgxpool.Pool
	Tokens   *auth.Tokens
	Settings *settings.Store
	// Catalog applies the switchboard (an off service is invisible).
	Catalog *services.Catalog
	// Shop lists products (sorts, filters, effective prices, the seller).
	Shop *catalog.Service
	// Media describes pictures.
	Media *media.Service
	// Notify sends campaign notes (opt-in only; quiet hours are kept by the engine).
	Notify *notify.Engine
	// Cache keeps resolved pages for merch.page_cache_seconds and de-duplicates events.
	Cache cache.Cache
	// TrustProxy makes ClientIP read X-Forwarded-For (behind Caddy only).
	TrustProxy bool
	// DeviceKey hashes device ids before anything is stored (never the raw id).
	DeviceKey []byte
	// AdEvent records a view or click of a paid placement from its signed token (package ads) and
	// returns the ad campaign id; nil = no ads.
	AdEvent func(ctx context.Context, deviceHash, kind, slot, token string) (string, error)
	// OnChange is told after any change that shows on the home or tab screens (start-call cache).
	OnChange func(ctx context.Context)
}

// Routes registers the endpoints.
func (s *Service) Routes(mux *http.ServeMux) {
	// Customers (sign-in optional: it only adds audiences and "buy again").
	mux.HandleFunc("GET /v1/tags", s.tagSearch)
	mux.HandleFunc("GET /v1/tags/trending", s.trendingTags)
	mux.HandleFunc("GET /v1/tags/{slug}", s.tagPage)
	mux.HandleFunc("GET /v1/tags/{slug}/products", s.tagProducts)
	mux.Handle("GET /v1/me/audiences", s.Tokens.Require([]string{auth.KindCustomer})(http.HandlerFunc(s.myAudiences)))
	mux.HandleFunc("GET /v1/offers/zone", s.zoneOffers)
	mux.HandleFunc("POST /v1/events", s.events)

	// Stores (owner or manager, own store only).
	partner := s.Tokens.Require([]string{auth.KindPartner})
	mux.Handle("GET /v1/partner/tags", partner(http.HandlerFunc(s.partnerTags)))
	mux.Handle("PUT /v1/partner/products/{id}/tags", partner(http.HandlerFunc(s.partnerSetTags)))

	// The console.
	read := perms.AdminRoute(s.Tokens, perms.AdminReadOnly)
	look := perms.AdminRoute(s.Tokens, perms.AdminLookEdit)
	promoEdit := perms.AdminRoute(s.Tokens, perms.AdminPromoEdit)
	money := perms.AdminRoute(s.Tokens, perms.AdminMoneyView)
	mux.Handle("GET /v1/admin/tags", read(http.HandlerFunc(s.adminTags)))
	mux.Handle("POST /v1/admin/tags", look(http.HandlerFunc(s.adminCreateTag)))
	mux.Handle("PATCH /v1/admin/tags/{slug}", look(http.HandlerFunc(s.adminUpdateTag)))
	mux.Handle("PUT /v1/admin/products/{id}/tags", look(http.HandlerFunc(s.adminSetTags)))
	mux.Handle("GET /v1/admin/campaigns", read(http.HandlerFunc(s.adminCampaigns)))
	mux.Handle("POST /v1/admin/campaigns", promoEdit(http.HandlerFunc(s.adminCreateCampaign)))
	mux.Handle("PATCH /v1/admin/campaigns/{id}", promoEdit(http.HandlerFunc(s.adminUpdateCampaign)))
	mux.Handle("POST /v1/admin/campaigns/{id}/{decision}", promoEdit(http.HandlerFunc(s.adminDecideCampaign)))
	mux.Handle("POST /v1/admin/campaigns/{id}/notify", promoEdit(http.HandlerFunc(s.adminNotifyCampaign)))
	mux.Handle("GET /v1/admin/brand-accounts", read(http.HandlerFunc(s.adminBrandAccounts)))
	mux.Handle("POST /v1/admin/brand-accounts", promoEdit(http.HandlerFunc(s.adminCreateBrandAccount)))
	mux.Handle("PATCH /v1/admin/brand-accounts/{id}", promoEdit(http.HandlerFunc(s.adminUpdateBrandAccount)))
	mux.Handle("GET /v1/admin/brands/{id}/wallet", money(http.HandlerFunc(s.adminBrandWallet)))
	mux.Handle("GET /v1/admin/brands/{id}/report", money(http.HandlerFunc(s.adminBrandReport)))
	mux.Handle("GET /v1/admin/merch/report", read(http.HandlerFunc(s.adminReport)))
}

// liveSQL keeps rows of alias inside their schedule now.
func liveSQL(alias string) string {
	return `(` + alias + `.starts_at IS NULL OR ` + alias + `.starts_at <= now()) AND (` + alias + `.ends_at IS NULL OR ` + alias + `.ends_at > now())`
}

// campaignLiveSQL keeps rows of alias that belong to no campaign or to a live, approved one.
func campaignLiveSQL(alias string) string {
	return `(` + alias + `.campaign_id IS NULL OR EXISTS (SELECT 1 FROM campaigns cp WHERE cp.id = ` + alias + `.campaign_id
		AND cp.status = 'approved' AND cp.starts_at <= now() AND cp.ends_at > now()))`
}

// viewer is who is looking: their place, visible services and audiences.
type viewer struct {
	here      catalog.Here
	place     services.Place
	userID    string
	audiences []string
	// seed assigns A/B variants: the hashed device, else the user, else nothing (the original).
	seed string
}

// look works out the viewer from ?lat=&lng= and an optional sign-in.
func (s *Service) look(r *http.Request) (viewer, error) {
	here, err := s.Shop.Locate(r)
	if err != nil {
		return viewer{}, err
	}
	lat, lng := here.Point()
	place, err := services.Locate(r.Context(), s.Pool, lat, lng)
	if err != nil {
		return viewer{}, err
	}
	v := viewer{here: here, place: place, userID: s.Shop.CallerID(r)}
	if v.audiences, err = promo.Audiences(r.Context(), s.Pool, s.Settings, v.userID); err != nil {
		return viewer{}, err
	}
	if d := strings.TrimSpace(r.Header.Get("X-Device-Id")); d != "" && len(d) <= 128 {
		v.seed = s.hashDevice(d)
	} else if v.userID != "" {
		v.seed = "user:" + v.userID
	}
	return v, nil
}

// visible reports whether a service is visible to the viewer.
func (v viewer) visible(key string) bool {
	for _, k := range v.here.Visible() {
		if k == key {
			return true
		}
	}
	return false
}

// HashID turns a device or user id into the only form ever stored: HMAC-SHA256 with a server key,
// first 32 hex characters. Signals and measurement use it, so nothing raw is kept.
func (s *Service) HashID(id string) string {
	mac := hmac.New(sha256.New, s.DeviceKey)
	mac.Write([]byte(id))
	return hex.EncodeToString(mac.Sum(nil))[:32]
}

// hashDevice is HashID for device ids.
func (s *Service) hashDevice(device string) string { return s.HashID(device) }

// Variant is one choice in an A/B test: an id and its share of traffic in basis points.
type Variant struct {
	ID        string
	TrafficBP int
}

// PickVariant assigns a viewer to one variant of a test by a stable hash of (seed, test), so the
// same viewer always sees the same one. options[0] is the original; it gets whatever share the
// variants leave. An empty seed always gets the original.
func PickVariant(seed, test string, options []Variant) string {
	if len(options) == 0 {
		return ""
	}
	if seed == "" || len(options) == 1 {
		return options[0].ID
	}
	sum := sha256.Sum256([]byte(seed + "|" + test))
	bucket := int(binary.BigEndian.Uint32(sum[:4]) % 10_000)
	at := 0
	for _, o := range options[1:] {
		at += max(o.TrafficBP, 0)
		if bucket < at {
			return o.ID
		}
	}
	return options[0].ID
}

// Cache keys and versions. A change to any hero, section, promotion or campaign bumps the global
// version; a change to a store's offers bumps that store's version.
const versionKey = "merch:v"

// version reads a version counter ("0" before any change).
func (s *Service) version(ctx context.Context, key string) string {
	if s.Cache == nil {
		return "0"
	}
	v, err := s.Cache.Get(ctx, key)
	if err != nil || len(v) == 0 {
		return "0"
	}
	return string(v)
}

// bump changes a version counter, so cached pages built before are never served again.
func (s *Service) bump(ctx context.Context, key string) {
	if s.Cache != nil {
		_ = s.Cache.Set(ctx, key, []byte(strconv.FormatInt(time.Now().UnixNano(), 36)), 30*24*time.Hour)
	}
}

// Changed drops every cached merchandising page (after a hero, section, promotion or campaign
// change) and the apps' start answers.
func (s *Service) Changed(ctx context.Context) {
	s.bump(ctx, versionKey)
	if s.OnChange != nil {
		s.OnChange(ctx)
	}
}

// StoresChanged drops the cached pages of stores whose offers changed (package listing calls it).
func (s *Service) StoresChanged(ctx context.Context, storeIDs []string) {
	for _, id := range storeIDs {
		s.bump(ctx, "merch:v:store:"+id)
	}
}

// cached returns a cached value or builds and stores it for merch.page_cache_seconds.
func cached[T any](ctx context.Context, s *Service, key string, build func() (T, error)) (T, error) {
	var out T
	if s.Cache != nil {
		if b, err := s.Cache.Get(ctx, key); err == nil && json.Unmarshal(b, &out) == nil {
			return out, nil
		}
	}
	out, err := build()
	if err != nil {
		return out, err
	}
	if s.Cache != nil {
		if b, err := json.Marshal(out); err == nil {
			_ = s.Cache.Set(ctx, key, b, time.Duration(s.Settings.Int(promo.SettingPageCacheSeconds))*time.Second)
		}
	}
	return out, nil
}

// pageKey is the cache key of a resolved page or carousel: versions, page, place and audiences.
func (s *Service) pageKey(ctx context.Context, kind, ref string, v viewer, storeID string) string {
	lat, lng := v.here.Point()
	parts := []string{"merch:page", s.version(ctx, versionKey), kind, ref, geohash6(lat, lng), strconv.FormatInt(v.place.ZoneID, 10),
		strings.Join(v.audiences, ","), strings.Join(v.here.Visible(), ",")}
	if storeID != "" {
		parts = append(parts, s.version(ctx, "merch:v:store:"+storeID))
	}
	return strings.Join(parts, "|")
}

// geohash6 is a ~1 km cell (pages are cached per cell, never per person).
func geohash6(lat, lng float64) string {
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

// orEmpty turns nil slices into empty ones for JSON.
func orEmpty[T any](in []T) []T {
	if in == nil {
		return []T{}
	}
	return in
}

// itoa formats a whole number.
func itoa(n int) string { return strconv.Itoa(n) }

// myAudiences answers GET /v1/me/audiences: which promo audiences the signed-in customer is in
// ("all", then "new" or "returning", "lapsed", "member"), for promo sheets in the app. It names
// groups only, never order details.
func (s *Service) myAudiences(w http.ResponseWriter, r *http.Request) {
	list, err := promo.Audiences(r.Context(), s.Pool, s.Settings, auth.MustPrincipal(r).ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"audiences": list})
}
