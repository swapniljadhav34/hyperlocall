package studio

// Hydration turns a block's data ref into live items for the caller's place: product cards (with
// the legal-metrology facts and the seller's FSSAI number), category tiles, stores, bookable
// services or brands. Items are read through Valkey (sdui:hyd:{place}:{services}:{ref}, 60
// seconds); lists that depend on the person (buy again, for you) are never shared.
//
// POST /v1/discovery/hydrate hydrates the refs below the fold; the screen API embeds the first
// blocks' items itself.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"

	"hyperlocall/internal/catalog"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/listing"
	"hyperlocall/internal/lists"
)

// slotContext is what a hybrid slot knows about the moment (nil outside slots).
type slotContext struct {
	pairOf     []string // bought_together: the product, or the cart lines
	similarOf  string   // similar: the product
	categoryID int64
	storeID    string // the basket's store (checkout)
}

// HydrateIn is the body of POST /v1/discovery/hydrate.
type HydrateIn struct {
	// TenantScope is the screen's scope: GLOBAL, or the store of a store page (its lists stay
	// inside that store).
	TenantScope string    `json:"tenant_scope,omitempty"`
	Refs        []DataRef `json:"refs"`
}

// hydrateRoute answers POST /v1/discovery/hydrate: one result per ref, in the same order.
func (s *Service) hydrateRoute(w http.ResponseWriter, r *http.Request) {
	var in HydrateIn
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.TenantScope == "" {
		in.TenantScope = ScopeGlobal
	}
	if in.TenantScope != ScopeGlobal && !uuidRe.MatchString(in.TenantScope) {
		httpx.WriteError(w, r, httpx.BadRequest("bad_scope", "tenant_scope is GLOBAL or a store id."))
		return
	}
	if len(in.Refs) == 0 || len(in.Refs) > maxHydrateRefs {
		httpx.WriteError(w, r, httpx.BadRequest("bad_refs", "Send 1 to 40 refs."))
		return
	}
	keys, err := s.serviceKeys(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	kind := KindGlobalHome
	if in.TenantScope != ScopeGlobal {
		kind = KindMerchantStore
	}
	c := &docCheck{kind: kind, scope: in.TenantScope, services: keys}
	for i := range in.Refs {
		if err := c.dataRef("Ref "+strconv.Itoa(i+1), &in.Refs[i]); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
	}
	v, err := s.viewerOf(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out := make([]Hydration, 0, len(in.Refs))
	for _, ref := range in.Refs {
		h, err := s.hydrate(r.Context(), v, in.TenantScope, ref, nil)
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		out = append(out, h)
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"results": out})
}

// hydrate resolves one ref for a viewer, through the cache when the answer is shared.
func (s *Service) hydrate(ctx context.Context, v *viewer, scope string, ref DataRef, sc *slotContext) (Hydration, error) {
	shared := !personalRules[ref.Rule] && s.Cache != nil
	var key string
	if shared {
		sum := sha256.Sum256(rawJSON(struct {
			Scope string       `json:"s"`
			Ref   DataRef      `json:"r"`
			Ctx   *slotContext `json:"c,omitempty"`
		}{scope, ref, nil}))
		ctxPart := ""
		if sc != nil {
			ctxSum := sha256.Sum256([]byte(slotCtxKey(sc)))
			ctxPart = ":" + hex.EncodeToString(ctxSum[:6])
		}
		vs := sha256.Sum256([]byte(v.visibleSig))
		key = "sdui:hyd:" + v.placeKey() + ":" + hex.EncodeToString(vs[:4]) + ":" + hex.EncodeToString(sum[:10]) + ctxPart
		if raw, err := s.Cache.Get(ctx, key); err == nil {
			var h Hydration
			if json.Unmarshal(raw, &h) == nil {
				return s.previewSample(ctx, v, scope, ref, h), nil
			}
		}
	}
	h, err := s.load(ctx, v, scope, ref, sc)
	if err != nil {
		return h, err
	}
	if shared {
		_ = s.Cache.Set(ctx, key, rawJSON(h), hydrateTTL)
	}
	return s.previewSample(ctx, v, scope, ref, h), nil
}

// sampleRules are the smart lists that are often empty while designing: buy again needs a
// signed-in customer with orders, the others need sales.
var sampleRules = map[string]bool{"buy_again": true, "bestsellers": true, "for_you": true, "trending": true, "bought_together": true, "similar": true}

// previewSample fills an empty smart list with a few real products from here, only in the
// Studio's own preview, so the designer sees cards to style. Customers never get samples (the
// sample is added after the shared cache, so it is never cached).
func (s *Service) previewSample(ctx context.Context, v *viewer, scope string, ref DataRef, h Hydration) Hydration {
	if !v.preview || ref.Kind != RefDynamic || !sampleRules[ref.Rule] || len(h.Products) > 0 || s.Shop == nil {
		return h
	}
	q := catalog.Query{ServiceKey: ref.Vertical}
	if scope != ScopeGlobal {
		q.StoreID = scope
	}
	limit := min(max(ref.Limit, 1), 8)
	page, err := s.Shop.Cards(ctx, v.Here(), q, listing.Params{Sort: "popular", InStock: true, Limit: limit})
	if err != nil {
		return h
	}
	h.Products = page.Products
	return h
}

func slotCtxKey(sc *slotContext) string {
	return string(rawJSON([]any{sc.pairOf, sc.similarOf, sc.categoryID, sc.storeID}))
}

// load reads a ref's items from the database.
func (s *Service) load(ctx context.Context, v *viewer, scope string, ref DataRef, sc *slotContext) (Hydration, error) {
	h := Hydration{Ref: ref}
	limit := ref.Limit
	if limit <= 0 || limit > maxRefLimit {
		limit = defaultRefLimit
	}
	if ref.Vertical != "" && !v.Visible(ref.Vertical) {
		return h, nil // an off vertical shows nothing
	}
	switch ref.Kind {
	case RefCategories:
		var parent int64
		var picked []int64
		if len(ref.IDs) == 1 {
			parent, _ = strconv.ParseInt(ref.IDs[0], 10, 64)
		} else {
			for _, id := range ref.IDs {
				if n, err := strconv.ParseInt(id, 10, 64); err == nil {
					picked = append(picked, n)
				}
			}
		}
		tiles, err := s.categoryTiles(ctx, v, parent, picked, ref.Vertical, limit)
		h.Categories = tiles
		return h, err
	case RefStores:
		stores, err := s.NearbyStores(ctx, v, ref.Vertical, ref.IDs, limit)
		if err == nil {
			err = s.withFSSAI(ctx, stores)
		}
		if err == nil && scope == ScopeGlobal && len(ref.IDs) == 0 && ref.Vertical != "" {
			stores = s.boost(ctx, v, ref.Vertical, stores)
		}
		h.Stores = stores
		return h, err
	case RefServiceProvider:
		list, err := s.BookableServices(ctx, v, ref.Vertical, limit)
		h.Services = list
		return h, err
	case RefBrands:
		var ids []int64
		for _, id := range ref.IDs {
			if n, err := strconv.ParseInt(id, 10, 64); err == nil {
				ids = append(ids, n)
			}
		}
		var category int64
		if sc != nil && len(ids) == 0 {
			category = sc.categoryID
		}
		list, err := s.brandChips(ctx, v, ids, ref.Vertical, category, limit)
		h.Brands = list
		return h, err
	}
	q, sort, ok, err := s.productQuery(ctx, v, ref, sc, limit)
	if err != nil || !ok {
		h.Products = []catalog.Card{}
		return h, err
	}
	if scope != ScopeGlobal {
		q.StoreID = scope // a store page sells only its own goods
	}
	if ref.Sort != "" {
		sort = ref.Sort
	}
	page, err := s.Shop.Cards(ctx, v.Here(), q, listing.Params{Sort: sort, InStock: true, Limit: limit,
		PriceMin: ref.MinPricePaise, PriceMax: ref.MaxPricePaise, MinDiscountBP: ref.MinDiscountBP,
		OnPromotion: ref.OnPromotion, Tag: ref.Tag, BrandIDs: ref.BrandIDs})
	if err != nil {
		return h, err
	}
	h.Products = page.Products
	if sc != nil && sc.similarOf != "" {
		h.Products = slices.DeleteFunc(h.Products, func(c catalog.Card) bool { return c.ProductID == sc.similarOf })
	}
	if (len(ref.IDs) == 0 || ref.Kind != RefDynamic) && !ref.hasFilters() {
		h.SeeAll = seeAllOf(ref, scope)
	}
	return h, nil
}

// productQuery turns a product ref into a catalogue query and its natural sort (ok false: nothing
// to show, such as buy again for a visitor).
func (s *Service) productQuery(ctx context.Context, v *viewer, ref DataRef, sc *slotContext, limit int) (catalog.Query, string, bool, error) {
	q := catalog.Query{ServiceKey: ref.Vertical}
	switch ref.Kind {
	case RefSKU, RefProduct:
		q.ProductIDs = slices.Clone(ref.IDs)
		return q, "position", len(q.ProductIDs) > 0, nil
	case RefCollection:
		ids, err := lists.Items(ctx, s.Pool, ref.IDs[0], limit)
		if err != nil || len(ids) == 0 {
			return q, "", false, err
		}
		q.ProductIDs = ids
		return q, "position", true, nil
	case RefTag:
		q.Tag = ref.IDs[0]
		return q, "popular", true, nil
	case RefCategory:
		q.CategoryID, _ = strconv.ParseInt(ref.IDs[0], 10, 64)
		q.ServiceKey = ""
		return q, "popular", q.CategoryID > 0, nil
	case RefBrand:
		q.BrandID, _ = strconv.ParseInt(ref.IDs[0], 10, 64)
		return q, "popular", q.BrandID > 0, nil
	case RefDynamic:
	default:
		return q, "", false, nil
	}
	rule := ref.Rule
	q.Rule, q.UserID, q.BackInStockDays, q.ZoneID = rule, v.UserID(), backInStockDays, v.ZoneID()
	switch rule {
	case "buy_again":
		if v.UserID() == "" {
			return q, "", false, nil
		}
	case "for_you":
		if v.UserID() == "" {
			q.Rule = "bestsellers" // a visitor gets what sells here
		} else if s.Merch != nil {
			q.UserHash = s.Merch.HashID(v.UserID())
		}
	case "bought_together":
		q.PairOf = slices.Clone(ref.IDs)
		if sc != nil && len(sc.pairOf) > 0 {
			q.PairOf = sc.pairOf
		}
		if len(q.PairOf) == 0 {
			return q, "", false, nil
		}
	case "similar":
		of := ""
		if len(ref.IDs) > 0 {
			of = ref.IDs[0]
		}
		if sc != nil && sc.similarOf != "" {
			of = sc.similarOf
		}
		if !uuidRe.MatchString(of) {
			return q, "", false, nil
		}
		if err := s.Pool.QueryRow(ctx, `SELECT category_id FROM products WHERE id = $1::uuid`, of).Scan(&q.CategoryID); err != nil {
			return q, "", false, nil
		}
		q.Rule, q.ServiceKey = "", ""
		return q, "popular", true, nil
	}
	if sc != nil && sc.categoryID > 0 {
		q.CategoryID = sc.categoryID
	}
	return q, catalog.RuleSort(q.Rule), true, nil
}

// seeAllOf is the "See all" action of a list, when it has a page of its own.
func seeAllOf(ref DataRef, scope string) *SduiAction {
	switch {
	case scope != ScopeGlobal:
		return &SduiAction{Type: ActOpenStore, Target: scope}
	case ref.Kind == RefCategory:
		return &SduiAction{Type: ActOpenCategory, Target: ref.IDs[0]}
	case ref.Kind == RefTag:
		return &SduiAction{Type: ActOpenTag, Target: ref.IDs[0]}
	case ref.Kind == RefCollection:
		return &SduiAction{Type: ActOpenCollection, Target: ref.IDs[0]}
	case ref.Kind == RefBrand:
		return &SduiAction{Type: ActDeeplink, Target: "/brands/" + ref.IDs[0]}
	}
	return nil
}

// withFSSAI puts each store's verified, unexpired FSSAI number on its card.
func (s *Service) withFSSAI(ctx context.Context, stores []StoreData) error {
	if len(stores) == 0 {
		return nil
	}
	ids := make([]string, 0, len(stores))
	for _, st := range stores {
		ids = append(ids, st.ID)
	}
	nums, err := catalog.FSSAINumbers(ctx, s.Pool, ids)
	if err != nil {
		return err
	}
	for i := range stores {
		stores[i].FSSAINumber = nums[stores[i].ID]
	}
	return nil
}

// boost puts the stores paying for a boost first (they still had to deliver here), marked "Ad".
func (s *Service) boost(ctx context.Context, v *viewer, vertical string, stores []StoreData) []StoreData {
	if s.Boosted == nil || len(stores) == 0 {
		return stores
	}
	tokens, err := s.Boosted(ctx, v.lat, v.lng, vertical)
	if err != nil || len(tokens) == 0 {
		return stores // an ad problem never breaks a list
	}
	paid, rest := []StoreData{}, []StoreData{}
	for _, st := range stores {
		if t, ok := tokens[st.ID]; ok {
			st.Sponsored, st.AdLabel, st.AdToken = true, "Ad", t
			paid = append(paid, st)
			continue
		}
		rest = append(rest, st)
	}
	return append(paid, rest...)
}
