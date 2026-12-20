package studio

// The store's own Studio (partner app and web): the owner, or a manager whose design_store switch
// is on, designs the store's MERCHANT_STORE page (and its MERCHANT_FLAGSHIP page once HyperLocall
// turns that on for the store), previews it and sends it for review. Stores never publish and
// never see or touch platform (GLOBAL) pages; an admin approves and publishes.

import (
	"net/http"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/perms"
)

// partnerRoutes registers the store's Studio.
func (s *Service) partnerRoutes(mux *http.ServeMux) {
	partner := s.Tokens.Require([]string{auth.KindPartner})
	guarded := func(h func(http.ResponseWriter, *http.Request, *docFilter)) http.Handler {
		return partner(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			f, err := s.storeFilter(r)
			if err != nil {
				httpx.WriteError(w, r, err)
				return
			}
			h(w, r, f)
		}))
	}
	const p = "/v1/partner/studio/"
	mux.Handle("GET "+p+"docs", guarded(s.listDocsWith))
	mux.Handle("POST "+p+"docs", guarded(s.createWith))
	mux.Handle("GET "+p+"docs/{id}", guarded(s.getDocWith))
	mux.Handle("PUT "+p+"docs/{id}", guarded(s.saveWith))
	mux.Handle("POST "+p+"docs/{id}/submit", guarded(s.submitWith))
	mux.Handle("POST "+p+"docs/{id}/preview-link", guarded(s.previewLinkWith))
	mux.Handle("POST "+p+"preview", guarded(s.previewWith))
	// The block and lego catalogue with every setting's form, the same list the team's Studio uses.
	mux.Handle("GET "+p+"blocks", guarded(func(w http.ResponseWriter, r *http.Request, _ *docFilter) { s.blocksCatalogue(w, r) }))
	mux.Handle("GET "+p+"lookup", guarded(func(w http.ResponseWriter, r *http.Request, f *docFilter) {
		a, err := parseLookup(r)
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		if !partnerLookups[a.kind] {
			httpx.WriteError(w, r, httpx.Forbidden("Stores pick from their own products, lists and the catalogue's groups."))
			return
		}
		a.store = f.scope
		s.writeLookup(w, r, a)
	}))
}

// partnerLookups are the pick lists a store may use.
var partnerLookups = map[string]bool{"vertical": true, "category": true, "brand": true, "tag": true, "sort": true, "facet": true,
	"rule": true, "product": true, "list": true}

// storeFilter checks the caller may design their store's pages and returns what they may touch:
// their own store's scope, the store page, and the flagship page when it is turned on.
func (s *Service) storeFilter(r *http.Request) (*docFilter, error) {
	p := auth.MustPrincipal(r)
	if err := perms.RequireManage(p); err != nil {
		return nil, err
	}
	if err := perms.Require(r.Context(), s.Pool, p, perms.DesignStore); err != nil {
		return nil, err
	}
	f := &docFilter{scope: p.StoreID, kinds: []string{KindMerchantStore}}
	var flagship bool
	if err := s.Pool.QueryRow(r.Context(), `SELECT flagship_enabled FROM stores WHERE id::text = $1`, p.StoreID).Scan(&flagship); err != nil {
		return nil, err
	}
	if flagship {
		f.kinds = append(f.kinds, KindMerchantFlagship)
	}
	return f, nil
}
