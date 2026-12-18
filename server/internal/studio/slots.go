package studio

// Hybrid slots: places inside app screens (checkout, product page, lists, search, tracking) whose
// blocks are a Studio doc (kind HYBRID_SLOT) filled with live context. POST /v1/slots/resolve
// takes the slot key and what the app knows (the product, the cart, the category, the basket's
// store, the search words, the order) and answers with the slot's blocks, their items, and the
// figures the slot needs (the free-delivery goal, live coupons, trending searches, the order).

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"hyperlocall/internal/catalog"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/listing"
	"hyperlocall/internal/pricing"
)

// SlotContext is what the app knows when it asks for a slot.
type SlotContext struct {
	SKUID       string   `json:"sku_id,omitempty"`
	CartSKUIDs  []string `json:"cart_sku_ids,omitempty"`
	CategoryID  int64    `json:"category_id,omitempty"`
	DarkStoreID string   `json:"dark_store_id,omitempty"`
	SearchQuery string   `json:"search_query,omitempty"`
	// CartTotalPaise is the cart's item total, for the goal bar (display only; checkout prices
	// everything again on the server).
	CartTotalPaise int64  `json:"cart_total_paise,omitempty"`
	OrderID        string `json:"order_id,omitempty"`
	// ServiceKey is the service screen asking (services top banner: parcel, print, scrap, health).
	ServiceKey string `json:"service_key,omitempty"`
}

// SlotIn is the body of POST /v1/slots/resolve.
type SlotIn struct {
	SlotKey string      `json:"slot_key"`
	Context SlotContext `json:"context"`
}

// SlotAnswer is a resolved slot. Blocks is empty when no slot doc is live (the app hides it).
type SlotAnswer struct {
	SlotKey  string               `json:"slot_key"`
	Doc      *ScreenDoc           `json:"doc,omitempty"`
	Theme    *ResolvedTheme       `json:"theme,omitempty"`
	Blocks   []Block              `json:"blocks"`
	Hydrated map[string]Hydration `json:"hydrated"`
	Data     map[string]any       `json:"data"`
}

// checkSlotContext checks the context's shape.
func checkSlotContext(c *SlotContext) error {
	if c.SKUID != "" && !uuidRe.MatchString(c.SKUID) {
		return httpx.BadRequest("bad_context", "sku_id is a product id.")
	}
	if len(c.CartSKUIDs) > 100 {
		return httpx.BadRequest("bad_context", "At most 100 cart lines.")
	}
	for _, id := range c.CartSKUIDs {
		if !uuidRe.MatchString(id) {
			return httpx.BadRequest("bad_context", "cart_sku_ids are product ids.")
		}
	}
	if c.CategoryID < 0 || c.CartTotalPaise < 0 || c.CartTotalPaise > 100_000_000 {
		return httpx.BadRequest("bad_context", "Numbers are out of range.")
	}
	if c.DarkStoreID != "" && !uuidRe.MatchString(c.DarkStoreID) {
		return httpx.BadRequest("bad_context", "dark_store_id is a store id.")
	}
	if c.OrderID != "" && !uuidRe.MatchString(c.OrderID) {
		return httpx.BadRequest("bad_context", "order_id is an order id.")
	}
	if c.ServiceKey != "" && !serviceKeyRe.MatchString(c.ServiceKey) {
		return httpx.BadRequest("bad_context", "service_key is a service key.")
	}
	c.SearchQuery = strings.TrimSpace(c.SearchQuery)
	if len(c.SearchQuery) > maxSearchLen {
		return httpx.BadRequest("bad_context", "The search is at most 60 letters.")
	}
	return nil
}

// resolveSlot answers POST /v1/slots/resolve.
func (s *Service) resolveSlot(w http.ResponseWriter, r *http.Request) {
	var in SlotIn
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if !slices.Contains(SlotKeys, in.SlotKey) {
		httpx.WriteError(w, r, httpx.BadRequest("bad_slot", "Unknown slot key."))
		return
	}
	if err := checkSlotContext(&in.Context); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	v, err := s.viewerOf(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	ans, err := s.slot(r.Context(), v, in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	writeTagged(w, r, ans)
}

// slot resolves one slot for a viewer.
func (s *Service) slot(ctx context.Context, v *viewer, in SlotIn) (SlotAnswer, error) {
	ans := SlotAnswer{SlotKey: in.SlotKey, Blocks: []Block{}, Hydrated: map[string]Hydration{}, Data: map[string]any{}}
	sc := &slotContext{categoryID: in.Context.CategoryID, storeID: in.Context.DarkStoreID}
	switch in.SlotKey {
	case SlotPDPFrequentlyBought, SlotPDPSimilarProducts, SlotPDPOfferStrip:
		if in.Context.SKUID != "" {
			sc.pairOf, sc.similarOf = []string{in.Context.SKUID}, in.Context.SKUID
		}
	case SlotCheckoutAddonsRail, SlotCheckoutGoalBar, SlotCheckoutPromoStrip, SlotCartEmptyState:
		sc.pairOf = in.Context.CartSKUIDs
	case SlotCartRecommendations:
		sc.pairOf = in.Context.CartSKUIDs
		if len(in.Context.CartSKUIDs) > 0 {
			sc.similarOf = in.Context.CartSKUIDs[0]
		}
	case SlotServicesTopBanner:
		if in.Context.ServiceKey != "" && !v.Visible(in.Context.ServiceKey) {
			return ans, nil // a service that is off shows nothing
		}
	}
	c, err := s.compiled(ctx, ScopeGlobal, in.SlotKey, v.zoneID)
	if err != nil {
		return ans, err
	}
	if c != nil {
		scr, err := s.render(ctx, v, c, len(c.Blocks), sc)
		if err != nil {
			return ans, err
		}
		ans.Doc, ans.Theme, ans.Blocks, ans.Hydrated = &scr.Doc, &scr.Theme, scr.Blocks, scr.Hydrated
	}
	if err := s.slotData(ctx, v, in, &ans); err != nil {
		return ans, err
	}
	return ans, nil
}

// slotData adds the live figures and paid placements a slot needs.
func (s *Service) slotData(ctx context.Context, v *viewer, in SlotIn, ans *SlotAnswer) error {
	sc := in.Context
	switch in.SlotKey {
	case SlotCheckoutGoalBar:
		goal := s.goal(ctx, v, sc.CartTotalPaise)
		ans.Data["goal"] = goal
	case SlotCheckoutPromoStrip, SlotPDPOfferStrip:
		offers, err := s.LiveOffers(ctx, v, 6)
		if err != nil {
			return err
		}
		ans.Data["offers"] = offers
	case SlotCheckoutAddonsRail:
		if s.Basket != nil && sc.DarkStoreID != "" {
			card, err := s.Basket(ctx, v.Here(), sc.DarkStoreID, sc.CartSKUIDs)
			if err != nil {
				return err
			}
			if card != nil {
				ans.Data["sponsored"] = []catalog.Card{*card}
			}
		}
	case SlotPLPMidSponsored, SlotPLPTopBanner:
		cards, err := s.sponsored(ctx, v, sc.CategoryID, 4)
		if err != nil {
			return err
		}
		ans.Data["sponsored"] = cards
	case SlotSearchPreTrending:
		terms, err := s.trendingTerms(ctx, v.zoneID, 10)
		if err != nil {
			return err
		}
		ans.Data["terms"] = terms
	case SlotSearchZeroResults:
		ans.Data["query"] = sc.SearchQuery
		terms, err := s.trendingTerms(ctx, v.zoneID, 6)
		if err != nil {
			return err
		}
		ans.Data["try_instead"] = terms
	case SlotCoinsBanner, SlotAccountTopBanner:
		offers, err := s.LiveOffers(ctx, v, 3)
		if err != nil {
			return err
		}
		ans.Data["offers"] = offers
	case SlotServicesTopBanner:
		ans.Data["service_key"] = sc.ServiceKey
	case SlotTrackingBottomCard, SlotOrderDetailBottom, SlotPaymentWaitingCard:
		if sc.OrderID != "" && v.userID != "" {
			var status string
			var placed time.Time
			err := s.Pool.QueryRow(ctx, `SELECT status, created_at FROM orders WHERE id = $1::uuid AND user_id::text = $2`, sc.OrderID, v.userID).
				Scan(&status, &placed)
			if err == nil {
				ans.Data["order"] = map[string]any{"id": sc.OrderID, "status": status, "placed_at": placed}
			}
		}
	}
	return nil
}

// Goal is the free-delivery goal bar: how far the cart is from free delivery (paise).
type Goal struct {
	CartTotalPaise         int64 `json:"cart_total_paise"`
	FreeDeliveryAbovePaise int64 `json:"free_delivery_above_paise"`
	RemainingPaise         int64 `json:"remaining_paise"`
	MinOrderPaise          int64 `json:"min_order_paise"`
	// ProgressBP is 0 to 10000.
	ProgressBP int64 `json:"progress_bp"`
}

// goal works the goal bar out from the live pricing configuration for the viewer's city and zone.
func (s *Service) goal(ctx context.Context, v *viewer, cart int64) Goal {
	g := Goal{CartTotalPaise: cart}
	if s.Pricing == nil {
		return g
	}
	cfg, _, err := s.Pricing.Current(ctx)
	if err != nil || cfg == nil {
		return g
	}
	g.MinOrderPaise = cfg.MinOrderPaise
	if rule := feeRule(cfg, pricing.FeeDelivery, v.cityID, v.zoneID); rule != nil {
		g.FreeDeliveryAbovePaise = rule.Formula.FreeAboveCartPaise
	}
	if g.FreeDeliveryAbovePaise > 0 {
		g.RemainingPaise = max(0, g.FreeDeliveryAbovePaise-cart)
		g.ProgressBP = min(10_000, cart*10_000/g.FreeDeliveryAbovePaise)
	}
	return g
}

// feeRule is the most specific enabled platform fee rule of a type for a city and zone (the
// express tier for delivery); store-level rules differ by store and are left out.
func feeRule(cfg *pricing.Config, ft pricing.FeeType, cityID, zoneID int64) *pricing.FeeRule {
	city, zone := strconv.FormatInt(cityID, 10), strconv.FormatInt(zoneID, 10)
	rank := map[pricing.ScopeLevel]int{pricing.ScopeGlobal: 1, pricing.ScopeCity: 2, pricing.ScopeZone: 3}
	var best *pricing.FeeRule
	for i := range cfg.FeeRules {
		r := &cfg.FeeRules[i]
		if !r.Enabled || r.Type != ft {
			continue
		}
		switch r.Scope.Level {
		case pricing.ScopeGlobal:
		case pricing.ScopeCity:
			if r.Scope.ID != city {
				continue
			}
		case pricing.ScopeZone:
			if r.Scope.ID != zone {
				continue
			}
		default:
			continue
		}
		if ft == pricing.FeeDelivery && len(r.Conditions.Tiers) > 0 && !slices.Contains(r.Conditions.Tiers, pricing.TierInstant) {
			continue
		}
		if best == nil || rank[r.Scope.Level] > rank[best.Scope.Level] {
			best = r
		}
	}
	return best
}

// sponsored is the paid products for a list slot (the category's auction), labelled "Ad".
func (s *Service) sponsored(ctx context.Context, v *viewer, categoryID int64, most int) ([]catalog.Card, error) {
	out := []catalog.Card{}
	if s.Sponsor == nil {
		return out, nil
	}
	lat, lng := v.Here().Point()
	ads, err := s.Sponsor(ctx, catalog.SponsorRequest{Slot: "category", Lat: lat, Lng: lng, Visible: v.VisibleKeys(), CategoryID: categoryID, Max: most})
	if err != nil || len(ads) == 0 {
		return out, err
	}
	for _, ad := range ads {
		q := catalog.Query{ProductIDs: []string{ad.ProductID}, StoreID: ad.StoreID}
		page, err := s.Shop.Cards(ctx, v.Here(), q, listing.Params{Sort: "position", InStock: true, Limit: 1})
		if err != nil {
			return nil, err
		}
		if len(page.Products) == 0 {
			continue
		}
		c := page.Products[0]
		c.Sponsored, c.AdLabel, c.AdToken = true, "Ad", ad.Token
		out = append(out, c)
	}
	return out, nil
}

// trendingTerms are the most searched words in the zone this week, counted only when at least
// five different devices searched them (no one person's search is ever shown).
func (s *Service) trendingTerms(ctx context.Context, zoneID int64, most int) ([]string, error) {
	rows, err := s.Pool.Query(ctx, `SELECT lower(name) FROM signal_events
		WHERE kind = 'search' AND name <> '' AND at > now() - interval '7 days' AND ($1 = 0 OR zone_id = $1)
		GROUP BY lower(name) HAVING count(DISTINCT device_hash) >= 5 ORDER BY count(*) DESC LIMIT $2`, zoneID, most)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
