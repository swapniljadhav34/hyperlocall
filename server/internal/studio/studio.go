// Package studio is the server-driven UI (SDUI) engine: every screen the apps draw is a Studio
// doc (one of 8 kinds) made of the 14 canonical blocks, edited in the Web Studio, approved,
// published as immutable versions, compiled by the worker into Valkey and served per caller (zone,
// app version, language, Switchboard visibility) with ETags. Blocks hold choices only (data refs:
// which list, how many, which sort), never products, prices or stock; those are hydrated live.
package studio

import (
	"context"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/sync/singleflight"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/cache"
	"hyperlocall/internal/catalog"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/media"
	"hyperlocall/internal/merch"
	"hyperlocall/internal/perms"
	"hyperlocall/internal/pricecfg"
	"hyperlocall/internal/services"
	"hyperlocall/internal/settings"
)

// Service serves Studio docs and screens.
type Service struct {
	Pool    *pgxpool.Pool
	Tokens  *auth.Tokens
	Catalog *services.Catalog
	Shop    *catalog.Service
	// Merch hashes user ids for the for_you list.
	Merch *merch.Service
	Media *media.Service
	// Cache is Valkey: compiled docs (sdui:doc:*) and hydrated items (sdui:hyd:*).
	Cache cache.Cache
	// Limiter rate-limits the public screen, hydrate and slot routes.
	Limiter *httpx.Limiter
	// TrustProxy makes ClientIP read X-Forwarded-For (behind Caddy only).
	TrustProxy bool
	// Pricing is the live pricing configuration (the checkout goal bar).
	Pricing *pricecfg.Store
	// Settings holds studio.require_two_admins and the public rate limit.
	Settings *settings.Store
	// Sponsor picks paid products for list slots (package ads).
	Sponsor func(ctx context.Context, req catalog.SponsorRequest) ([]catalog.Sponsored, error)
	// Boosted returns the stores paying for a boost in a service's store lists here, with their ad
	// tokens (package ads).
	Boosted func(ctx context.Context, lat, lng float64, serviceKey string) (map[string]string, error)
	// Basket picks the paid add-on for a basket (package ads).
	Basket func(ctx context.Context, here catalog.Here, storeID string, exclude []string) (*catalog.Card, error)

	// copies remembers which city copies of pages are live (citycopy.go).
	copies cityCopies

	flight singleflight.Group
}

func init() {
	settings.Register(settings.Def{Key: "studio.require_two_admins", Group: "Studio", Kind: settings.KindBool, Default: "true",
		Label: "A second admin approves Studio pages",
		Help:  "On: whoever made or submitted a page cannot approve or publish it. Turn off only while one person runs the Studio."})
	settings.Register(settings.Def{Key: "studio.public_per_minute", Group: "Studio", Kind: settings.KindNumber, Default: "240", Min: 30, Max: 6000,
		Label: "Screen requests per minute per address",
		Help:  "How many screen, hydrate and slot requests one address may make each minute."})
}

// Routes registers the public SDUI API, the admin Studio and the store's Studio.
func (s *Service) Routes(mux *http.ServeMux) {
	public := func(h http.HandlerFunc) http.Handler { return h }
	if s.Limiter != nil {
		limit := s.Limiter.PerIPFunc("sdui", func() int {
			if s.Settings == nil {
				return 240
			}
			return int(s.Settings.Int("studio.public_per_minute"))
		}, time.Minute)
		public = func(h http.HandlerFunc) http.Handler { return limit(h) }
	}
	mux.Handle("GET /v1/screens/{slug...}", public(s.screen))
	mux.Handle("GET /v1/stores/{store_id}/screens/{slug...}", public(s.storeScreen))
	mux.Handle("POST /v1/discovery/hydrate", public(s.hydrateRoute))
	mux.Handle("POST /v1/slots/resolve", public(s.resolveSlot))
	s.partnerRoutes(mux)
	s.templateRoutes(mux)

	read := perms.AdminRoute(s.Tokens, perms.AdminReadOnly)
	look := perms.AdminRoute(s.Tokens, perms.AdminLookEdit)
	publish := perms.AdminRoute(s.Tokens, perms.AdminStudioPublish)
	admin := func(h func(http.ResponseWriter, *http.Request, *docFilter)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) { h(w, r, nil) }
	}
	const p = "/v1/admin/studio/"
	mux.Handle("GET "+p+"docs", read(admin(s.listDocsWith)))
	mux.Handle("POST "+p+"docs", look(admin(s.createWith)))
	mux.Handle("GET "+p+"docs/{id}", read(admin(s.getDocWith)))
	mux.Handle("PUT "+p+"docs/{id}", look(admin(s.saveWith)))
	mux.Handle("POST "+p+"docs/{id}/submit", look(admin(s.submitWith)))
	mux.Handle("POST "+p+"docs/{id}/approve", publish(http.HandlerFunc(s.approve)))
	mux.Handle("POST "+p+"docs/{id}/reject", publish(http.HandlerFunc(s.reject)))
	mux.Handle("POST "+p+"docs/{id}/publish", publish(http.HandlerFunc(s.publish)))
	mux.Handle("POST "+p+"docs/{id}/schedule", publish(http.HandlerFunc(s.schedule)))
	mux.Handle("POST "+p+"docs/{id}/rollback", publish(http.HandlerFunc(s.rollback)))
	mux.Handle("POST "+p+"docs/{id}/archive", look(http.HandlerFunc(s.archive)))
	mux.Handle("POST "+p+"docs/{id}/preview-link", read(admin(s.previewLinkWith)))
	mux.Handle("POST "+p+"preview", read(admin(s.previewWith)))
	mux.Handle("GET "+p+"blocks", read(http.HandlerFunc(s.blocksCatalogue)))
	mux.Handle("GET "+p+"palettes", read(http.HandlerFunc(s.palettes)))
	mux.Handle("GET "+p+"palettes/shuffle", read(http.HandlerFunc(s.shuffle)))
	mux.Handle("GET "+p+"lookup", read(http.HandlerFunc(s.lookup)))
	mux.Handle("GET "+p+"cities", read(http.HandlerFunc(s.studioCities)))
	mux.Handle("GET "+p+"stats", read(http.HandlerFunc(s.stats)))
	zones := perms.AdminRoute(s.Tokens, perms.AdminPlacesEdit)
	mux.Handle("GET "+p+"zone-switches", read(http.HandlerFunc(s.listZoneSwitches)))
	mux.Handle("PUT "+p+"zone-switches/{zone_id}/{key}", zones(http.HandlerFunc(s.setZoneSwitch)))
	mux.Handle("PUT /v1/admin/stores/{id}/flagship", perms.AdminRoute(s.Tokens, perms.AdminStoreSwitches)(http.HandlerFunc(s.setFlagship)))
}
