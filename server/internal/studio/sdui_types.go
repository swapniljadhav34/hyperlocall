package studio

// The SDUI contract: what a Studio doc holds and what the apps receive. These types are the source
// of contracts/sdui_schema.json (cmd/contracts), so a field added here is a contract change.

import (
	"encoding/json"
	"regexp"
	"time"

	"hyperlocall/internal/catalog"
	"hyperlocall/internal/media"
)

// ScopeGlobal is the tenant scope of platform docs; merchant docs are scoped to a store's uuid.
const ScopeGlobal = "GLOBAL"

// Doc kinds.
const (
	KindGlobalHome       = "GLOBAL_HOME"
	KindVerticalHome     = "VERTICAL_HOME"
	KindFestival         = "FESTIVAL"
	KindCampaign         = "CAMPAIGN"
	KindMerchantStore    = "MERCHANT_STORE"
	KindMerchantFlagship = "MERCHANT_FLAGSHIP"
	KindHybridSlot       = "HYBRID_SLOT"
	KindNavTabs          = "NAV_TABS"
)

// DocKinds lists every doc kind.
var DocKinds = []string{KindGlobalHome, KindVerticalHome, KindFestival, KindCampaign, KindMerchantStore, KindMerchantFlagship,
	KindHybridSlot, KindNavTabs}

// isMerchantKind reports whether a kind belongs to one store.
func isMerchantKind(k string) bool { return k == KindMerchantStore || k == KindMerchantFlagship }

// Statuses of a doc's working copy.
const (
	StatusDraft     = "DRAFT"
	StatusInReview  = "IN_REVIEW"
	StatusScheduled = "APPROVED_SCHEDULED"
	StatusLive      = "LIVE"
	StatusArchived  = "ARCHIVED"
)

// DocStatuses lists every status, in workflow order.
var DocStatuses = []string{StatusDraft, StatusInReview, StatusScheduled, StatusLive, StatusArchived}

// The 14 canonical block types.
const (
	BlockHeroCarousel          = "hero_carousel"
	BlockBentoSpotlightGrid    = "bento_spotlight_grid"
	BlockCategoryIconMatrix    = "category_icon_matrix"
	BlockHorizontalProductRail = "horizontal_product_rail"
	BlockBuyAgainRail          = "buy_again_rail"
	BlockCountdownFlashStrip   = "countdown_flash_strip"
	BlockPricePointStrip       = "price_point_strip"
	BlockValueSavingsGrid      = "value_savings_grid"
	BlockBrandSpotlightRail    = "brand_spotlight_rail"
	BlockInlineContextBanner   = "inline_contextual_banner"
	BlockQuickActionStrip      = "quick_action_strip"
	BlockMerchantHeaderCard    = "merchant_header_card"
	BlockRecommendationRail    = "recommendation_rail"
	BlockProductGridSection    = "product_grid_section"
)

// BlockTypes lists the 14 canonical blocks and the lego-built custom section.
var BlockTypes = []string{BlockHeroCarousel, BlockBentoSpotlightGrid, BlockCategoryIconMatrix, BlockHorizontalProductRail,
	BlockBuyAgainRail, BlockCountdownFlashStrip, BlockPricePointStrip, BlockValueSavingsGrid, BlockBrandSpotlightRail,
	BlockInlineContextBanner, BlockQuickActionStrip, BlockMerchantHeaderCard, BlockRecommendationRail, BlockProductGridSection, BlockCustomSection}

// Card variants: how a product (or service) card is drawn inside a block.
const (
	CardZeptoCompact     = "zepto_compact"
	CardDmartValueBulk   = "dmart_value_bulk"
	CardFlipkartSpec     = "flipkart_spec"
	CardFashionPortrait  = "fashion_portrait"
	CardServicePackage   = "service_package"
	CardSubscriptionItem = "subscription_item"
)

// Optional layout props: how a block arranges its items. Absent = the first value.
var (
	// wipe: the next slide slides in over the one showing (a curtain), sideways or downwards.
	// stack: slides sit in a pile; the front one flies off and the next comes forward.
	HeroLayouts = []string{"slider", "cover_flow", "peek", "fade", "wipe", "stack"}
	// HeroDirections is which way slides travel: sideways (across) or up and down (down).
	HeroDirections = []string{"across", "down"}
	// HeroHeights, HeroCorners and HeroDots shape a carousel: how tall it is, how its corners are
	// drawn (curved: a curved bottom edge; rounded: all corners; square) and its dots.
	HeroHeights = []string{"short", "medium", "tall"}
	HeroCorners = []string{"curved", "rounded", "square"}
	HeroDots    = []string{"light", "dark", "none"}
	// CardSizes is how big the cards of a product section are: small fits four on a phone width,
	// medium three, large two.
	CardSizes = []string{"small", "medium", "large"}
	// BannerVariants are how a banner is drawn: inline (the default), a campaign page header, a
	// popup over the page (full image, headline, a big button: for merchandising and promotions)
	// or a small tip card.
	BannerVariants = []string{"inline", "campaign_header", "popup", "tip"}
	// PopupFrequencies is how often a popup shows to one person: once ever, once a day, or every
	// time the page opens.
	PopupFrequencies = []string{"once", "daily", "every_visit"}
	BentoLayouts     = []string{"bento", "quilted"}
	GridLayouts      = []string{"grid", "staggered"}
	// RailStyles is the style of brand rails and banners: marquee scrolls endlessly (a ticker).
	RailStyles = []string{"static", "marquee"}
	// ShelfStyles are how a category_icon_matrix draws its tiles: a grid of small tiles, one
	// sideways row, two big picture cards a row, or frosted glass tiles with the name inside.
	ShelfStyles = []string{"tiles", "scroll", "cards", "glass"}
	// StoreRailStyles are how a rail of stores is drawn: "cards" (store cards) or "links" (small
	// tiles that open each store's page, for the strip under the hero).
	StoreRailStyles = []string{"cards", "links"}
	// HeaderSizes are how tall a store's shop card is: compact (name and rating), regular (with
	// the details) or tall (a big cover photo above the details).
	HeaderSizes = []string{"compact", "regular", "tall"}
)

// MascotKeyRe is a mascot pose key.
var MascotKeyRe = regexp.MustCompile(`^[a-z0-9_]{2,40}$`)

// CardVariants lists every card variant.
var CardVariants = []string{CardZeptoCompact, CardDmartValueBulk, CardFlipkartSpec, CardFashionPortrait, CardServicePackage, CardSubscriptionItem}

// Hybrid slot keys: places in the apps where a HYBRID_SLOT doc is resolved with live context.
const (
	SlotCheckoutGoalBar     = "slot:checkout:goal_bar"
	SlotCheckoutAddonsRail  = "slot:checkout:addons_rail"
	SlotCheckoutPromoStrip  = "slot:checkout:promo_strip"
	SlotPDPOfferStrip       = "slot:pdp:offer_strip"
	SlotPDPFrequentlyBought = "slot:pdp:frequently_bought"
	SlotPDPSimilarProducts  = "slot:pdp:similar_products"
	SlotPLPTopBanner        = "slot:plp:top_banner"
	SlotPLPMidSponsored     = "slot:plp:mid_sponsored"
	SlotSearchPreTrending   = "slot:search:pre_trending"
	SlotSearchZeroResults   = "slot:search:zero_results"
	SlotTrackingBottomCard  = "slot:tracking:bottom_card"
	SlotCartEmptyState      = "slot:cart:empty_state"
	SlotPaymentWaitingCard  = "slot:payment:waiting_card"
	SlotOrdersTopBanner     = "slot:orders:top_banner"
	SlotOrderDetailBottom   = "slot:order_detail:bottom_card"
	SlotAccountTopBanner    = "slot:account:top_banner"
	SlotWishlistBottomRail  = "slot:wishlist:bottom_rail"
	SlotCoinsBanner         = "slot:coins:banner"
	SlotBookingBottomCard   = "slot:booking:bottom_card"
	SlotServicesTopBanner   = "slot:services:top_banner"
	// SlotHomePopup is the full-screen ad shown over home when the app opens (once a day per ad).
	SlotHomePopup = "slot:home:popup"
	// SlotHomeTip is the small info card that points at the bar's "More" tile.
	SlotHomeTip = "slot:home:tip"
	// SlotPLPTip is the small info card on a category page.
	SlotPLPTip = "slot:plp:tip"
	// SlotNavMore is the bottom bar's "More" tile and the card it opens: a merchandising place. Its
	// tip banner sets the tile (tile_label, tile_sublabel, mascot or media, bg / bg_end colours) and
	// the card heading; include_services lists the visible verticals first; a quick_action_strip adds
	// any pages (festival, campaign, store); further blocks (products, offers) show inside the card.
	SlotNavMore = "slot:nav:more"
	// SlotCartRecommendations is the cart's lower part: similar items and "you may also like",
	// worked out from what is in the cart.
	SlotCartRecommendations = "slot:cart:recommendations"
	// SlotExploreShelves is the top of the Categories tab: titled shelves of category tiles
	// ("Grocery & Kitchen", "Daily needs", "Personal care"), banners and rails the Studio arranges.
	SlotExploreShelves = "slot:explore:shelves"
	// SlotSupportTopBanner sits at the top of Help and support.
	SlotSupportTopBanner = "slot:support:top_banner"
	// SlotOffersTopBanner sits at the top of Offers near you.
	SlotOffersTopBanner = "slot:offers:top_banner"
	// SlotPLPBrandShelf sits under a category page's banner: brand tiles or a hand-made shelf of
	// this category's aisles, so an admin can split an aisle by brand or need.
	SlotPLPBrandShelf = "slot:plp:brand_shelf"
	// SlotPDPGallery sets how a product page's own photos move: its sliding banner (with no slides
	// of its own) gives the motion, direction, seconds per photo and slow zoom.
	SlotPDPGallery = "slot:pdp:gallery"
	navTabsSlug    = "app_top_tabs"
	homeSlug       = "home"
	// homeTabKey is the tab strip entry for the home page (not a service: "home" is the Home & More vertical).
	homeTabKey               = "all"
	verticalSlugPrefix       = "v/"
	maxBlocks                = 60
	maxNavTabs               = 20
	aboveFoldBlocks          = 5
	defaultRefLimit          = 12
	maxRefLimit              = 40
	maxHydrateRefs           = 40
	compiledTTL              = 30 * 24 * time.Hour
	hydrateTTL               = 60 * time.Second
	previewFor               = 30 * time.Minute
	backInStockDays          = 14
	maxPropsBytes            = 16 << 10
	maxTextLen               = 120
	maxSearchLen             = 60
	maxSlides                = 20
	maxShelfCategories       = 24
	maxShelves               = 16
	maxQuickActions          = 8
	maxPricePoints           = 8
	minAppVersionUnspecified = "0.0.0"
)

// SlotKeys lists every hybrid slot.
var SlotKeys = []string{SlotCheckoutGoalBar, SlotCheckoutAddonsRail, SlotCheckoutPromoStrip, SlotPDPOfferStrip, SlotPDPFrequentlyBought,
	SlotPDPSimilarProducts, SlotPLPTopBanner, SlotPLPMidSponsored, SlotSearchPreTrending, SlotSearchZeroResults, SlotTrackingBottomCard,
	SlotCartEmptyState, SlotPaymentWaitingCard, SlotOrdersTopBanner, SlotOrderDetailBottom, SlotAccountTopBanner, SlotWishlistBottomRail,
	SlotCoinsBanner, SlotBookingBottomCard, SlotServicesTopBanner, SlotHomePopup, SlotHomeTip, SlotPLPTip, SlotNavMore, SlotCartRecommendations,
	SlotExploreShelves, SlotSupportTopBanner, SlotOffersTopBanner, SlotPLPBrandShelf, SlotPDPGallery}

// Action types: what a tap does. The app maps each to a screen; never free code.
const (
	ActOpenScreen     = "open_screen"     // target: a doc slug ("home", "v/grocery", "campaign/diwali")
	ActOpenProduct    = "open_product"    // target: product uuid
	ActOpenStore      = "open_store"      // target: store uuid
	ActOpenCategory   = "open_category"   // target: category id
	ActOpenCollection = "open_collection" // target: saved list uuid
	ActOpenTag        = "open_tag"        // target: #tag slug
	ActOpenSearch     = "open_search"     // target: the search words
	ActOpenURL        = "open_url"        // target: https address (opened outside the app)
	ActAddToCart      = "add_to_cart"     // target: product uuid
	ActOpenService    = "open_service"    // target: service key (a vertical)
	ActDeeplink       = "deeplink"        // target: an in-app route "/orders"
	ActNone           = "none"
)

// ActionTypes lists every action type.
var ActionTypes = []string{ActOpenScreen, ActOpenProduct, ActOpenStore, ActOpenCategory, ActOpenCollection, ActOpenTag, ActOpenSearch,
	ActOpenURL, ActAddToCart, ActOpenService, ActDeeplink, ActNone}

// Data ref kinds: what a block's items are. Product kinds yield product cards; the others yield
// category tiles, stores, bookable services or brands.
const (
	RefSKU             = "sku"        // ids: product uuids (a SKU is a product; the best nearby offer is shown)
	RefProduct         = "product"    // ids: product uuids
	RefCollection      = "collection" // ids[0]: a saved list uuid (package lists)
	RefTag             = "tag"        // ids[0]: a #tag slug
	RefCategory        = "category"   // ids[0]: a category id (its products)
	RefBrand           = "brand"      // ids[0]: a brand id (its products)
	RefDynamic         = "dynamic"    // rule: newest, bestsellers, buy_again, for_you, trending, bought_together, similar…
	RefCategories      = "categories" // ids[0]: a parent category id, else vertical's top categories (tiles)
	RefStores          = "stores"     // ids: store uuids (optional), else the nearest in vertical
	RefServiceProvider = "service_providers"
	RefBrands          = "brands" // ids: brand ids (optional), else brands selling in vertical
)

// DataRefKinds lists every data ref kind.
var DataRefKinds = []string{RefSKU, RefProduct, RefCollection, RefTag, RefCategory, RefBrand, RefDynamic, RefCategories, RefStores,
	RefServiceProvider, RefBrands}

// productRefKinds are the kinds that yield product cards.
var productRefKinds = []string{RefSKU, RefProduct, RefCollection, RefTag, RefCategory, RefBrand, RefDynamic}

// DynamicRules are the rules a dynamic data ref may use.
var DynamicRules = []string{"newest", "on_promotion", "top_discount", "bestsellers", "buy_again", "low_price", "back_in_stock", "clearance",
	"trending", "bought_together", "for_you", "similar", "ending_soon"}

// personalRules depend on who is looking, so their items are never shared in the cache.
var personalRules = map[string]bool{"buy_again": true, "for_you": true}

// LocalizedText is copy in English (required), Hindi and Marathi. In a doc's props any text may be
// a plain string or this object; the screen API answers with the caller's language only.
type LocalizedText struct {
	EN string `json:"en"`
	HI string `json:"hi,omitempty"`
	MR string `json:"mr,omitempty"`
}

// In returns the text in lang, falling back to English.
func (t LocalizedText) In(lang string) string {
	switch {
	case lang == "hi" && t.HI != "":
		return t.HI
	case lang == "mr" && t.MR != "":
		return t.MR
	}
	return t.EN
}

// SduiAction is what a tap does.
type SduiAction struct {
	Type   string            `json:"type"`
	Target string            `json:"target,omitempty"`
	Params map[string]string `json:"params,omitempty"`
	// ServiceKey ties the action to a vertical: when that vertical is off (or testing and the
	// caller is not a tester) the element carrying this action is removed from the answer.
	ServiceKey string `json:"service_key,omitempty"`
}

// DataRef names the live items a block shows; they are hydrated per caller, never stored.
type DataRef struct {
	Kind string   `json:"kind"`
	IDs  []string `json:"ids,omitempty"`
	// Rule is the dynamic rule (kind dynamic).
	Rule string `json:"rule,omitempty"`
	// Vertical limits the items to one service key.
	Vertical string `json:"vertical,omitempty"`
	// Limit is how many items (1-40, default 12).
	Limit int `json:"limit,omitempty"`
	// Sort is a catalogue sort key ("popular", "discount", "price_low"…); empty = the natural one.
	Sort string `json:"sort,omitempty"`
	// Campaign filters, for product lists of any kind: price-cap stores (max 9900 = "₹99 store"),
	// "50% off and more" (min_discount_bp 5000), and a list narrowed to a #tag, brands or live deals.
	MinPricePaise int64   `json:"min_price_paise,omitempty"`
	MaxPricePaise int64   `json:"max_price_paise,omitempty"`
	MinDiscountBP int     `json:"min_discount_bp,omitempty"`
	OnPromotion   bool    `json:"on_promotion,omitempty"`
	Tag           string  `json:"tag,omitempty"`
	BrandIDs      []int64 `json:"brand_ids,omitempty"`
}

// hasFilters reports whether the ref narrows its list with campaign filters.
func (r DataRef) hasFilters() bool {
	return r.MinPricePaise > 0 || r.MaxPricePaise > 0 || r.MinDiscountBP > 0 || r.OnPromotion || r.Tag != "" || len(r.BrandIDs) > 0
}

// Block is one of the 14 canonical blocks.
type Block struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	// MinAppVersion hides the block from apps older than this (semver, e.g. "1.4.0").
	MinAppVersion string `json:"min_app_version,omitempty"`
	// CardVariant is how product or service cards are drawn (blocks with cards only).
	CardVariant string `json:"card_variant,omitempty"`
	// ServiceKey ties the whole block to a vertical (removed when the vertical is not visible).
	ServiceKey string         `json:"service_key,omitempty"`
	Props      map[string]any `json:"props"`
	Action     *SduiAction    `json:"action,omitempty"`
	DataRef    *DataRef       `json:"data_ref,omitempty"`
}

// NavTab is one entry of the top vertical switcher (doc kind NAV_TABS).
type NavTab struct {
	// ServiceKey is the vertical ("all" for the home tab). Off verticals are stripped, testing
	// ones show only to testers.
	ServiceKey  string        `json:"service_key"`
	Label       LocalizedText `json:"label"`
	IconMediaID string        `json:"icon_media_id,omitempty"`
	// Icon is filled in when the doc is compiled.
	Icon      *media.View `json:"icon,omitempty"`
	PaletteID string      `json:"palette_id"`
	Action    SduiAction  `json:"action"`
}

// ThemeSpec is the look of a doc: a palette (or a festival preset that names one), light or dark,
// and optional role overrides. The conversion CTA colour can never be overridden.
type ThemeSpec struct {
	PresetID  string            `json:"preset_id,omitempty"`
	PaletteID string            `json:"palette_id,omitempty"`
	Mode      string            `json:"mode,omitempty"` // "system" (default), "light" or "dark"
	Overrides map[string]string `json:"overrides,omitempty"`
	// Decoration is a festival touch the app draws from its own assets ("diyas", "rangoli"…).
	Decoration string `json:"decoration,omitempty"`
}

// DocBody is what an editor saves: everything a doc shows.
type DocBody struct {
	Name      string    `json:"name,omitempty"`
	ZoneIDs   []int64   `json:"zone_ids"`
	ThemeSpec ThemeSpec `json:"theme_spec"`
	Blocks    []Block   `json:"blocks"`
	Tabs      []NavTab  `json:"tabs,omitempty"`
}

// Doc is a studio doc (its working copy) as the console sees it.
type Doc struct {
	ID          string     `json:"id"`
	Slug        string     `json:"slug"`
	DocKind     string     `json:"doc_kind"`
	TenantScope string     `json:"tenant_scope"`
	Name        string     `json:"name"`
	ZoneIDs     []int64    `json:"zone_ids"`
	ThemeSpec   ThemeSpec  `json:"theme_spec"`
	Blocks      []Block    `json:"blocks"`
	Tabs        []NavTab   `json:"tabs"`
	Status      string     `json:"status"`
	PublishAt   *time.Time `json:"publish_at,omitempty"`
	ExpireAt    *time.Time `json:"expire_at,omitempty"`
	Version     int        `json:"version"`
	Etag        string     `json:"etag"`
	LiveVersion *int       `json:"live_version,omitempty"`
	Note        string     `json:"note"`
	CreatedBy   string     `json:"created_by"`
	SubmittedBy *string    `json:"submitted_by,omitempty"`
	DecidedBy   *string    `json:"decided_by,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// Body returns the doc's editable part.
func (d Doc) Body() DocBody {
	return DocBody{Name: d.Name, ZoneIDs: d.ZoneIDs, ThemeSpec: d.ThemeSpec, Blocks: d.Blocks, Tabs: d.Tabs}
}

// Compiled is a published version as the worker stores it in Valkey: media expanded, the palette
// resolved, all three languages kept.
type Compiled struct {
	DocID       string        `json:"doc_id"`
	Slug        string        `json:"slug"`
	DocKind     string        `json:"doc_kind"`
	TenantScope string        `json:"tenant_scope"`
	Version     int           `json:"version"`
	Etag        string        `json:"etag"`
	ZoneIDs     []int64       `json:"zone_ids"`
	ExpireAt    *time.Time    `json:"expire_at,omitempty"`
	Theme       ResolvedTheme `json:"theme"`
	Blocks      []Block       `json:"blocks"`
	Tabs        []NavTab      `json:"tabs,omitempty"`
}

// ScreenDoc names the doc a screen came from.
type ScreenDoc struct {
	Slug        string `json:"slug"`
	DocKind     string `json:"doc_kind"`
	TenantScope string `json:"tenant_scope"`
	Version     int    `json:"version"`
	Etag        string `json:"etag"`
}

// ScreenTab is a NAV_TABS entry in the caller's language.
type ScreenTab struct {
	ServiceKey string      `json:"service_key"`
	Label      string      `json:"label"`
	Icon       *media.View `json:"icon,omitempty"`
	PaletteID  string      `json:"palette_id"`
	Testing    bool        `json:"testing,omitempty"`
	Action     SduiAction  `json:"action"`
}

// Screen is the answer of GET /v1/screens/{slug}: the blocks the caller's app may draw, in their
// language, with the first blocks' items already hydrated (keyed by block id).
type Screen struct {
	Doc      ScreenDoc            `json:"doc"`
	Theme    ResolvedTheme        `json:"theme"`
	Tabs     []ScreenTab          `json:"tabs,omitempty"`
	Blocks   []Block              `json:"blocks"`
	Hydrated map[string]Hydration `json:"hydrated"`
}

// Hydration is the live items of one data ref.
type Hydration struct {
	Ref        DataRef        `json:"ref"`
	Products   []catalog.Card `json:"products,omitempty"`
	Categories []TileData     `json:"categories,omitempty"`
	Stores     []StoreData    `json:"stores,omitempty"`
	Services   []ServiceData  `json:"services,omitempty"`
	Brands     []BrandData    `json:"brands,omitempty"`
	// SeeAll is the action behind "See all" when the list has more.
	SeeAll *SduiAction `json:"see_all,omitempty"`
	// Parts are the items of a custom section's legos that have their own list, keyed by lego path.
	Parts map[string]Hydration `json:"parts,omitempty"`
}

// rawJSON marshals v, for etags and cache values (map keys are sorted, so the bytes are stable).
func rawJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
