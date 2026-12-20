package studio

// Validation of a Studio doc before it is saved: every block is one of the 14 canonical types with
// the props, card variant and data ref that type takes; every action and theme is checked; no
// price is ever typed by hand (prices come from the live catalogue, in paise).

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"hyperlocall/internal/httpx"
	"hyperlocall/internal/services"
)

var (
	blockIDRe    = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,39}$`)
	slugRe       = regexp.MustCompile(`^[a-z0-9][a-z0-9_:/-]{0,63}$`)
	semverRe     = regexp.MustCompile(`^\d{1,3}\.\d{1,3}\.\d{1,3}$`)
	uuidRe       = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	tagSlugRe    = regexp.MustCompile(`^[a-z0-9_]{2,30}$`) // as the tags table: slug ~ ^[a-z0-9_]{2,30}$
	serviceKeyRe = regexp.MustCompile(`^[a-z0-9_]{2,30}$`)
	routeRe      = regexp.MustCompile(`^/[a-z0-9/_-]{0,120}$`)
	decorRe      = regexp.MustCompile(`^[a-z_]{0,24}$`)
	paramKeyRe   = regexp.MustCompile(`^[a-z_]{1,24}$`)
	serviceKeyR  = regexp.MustCompile(`^[a-z0-9_]{2,40}$`)
	// priceText catches a hand-typed price ("₹99", "Rs. 99", "INR 99"): prices are live, in paise.
	priceText = regexp.MustCompile(`(?i)(₹|\brs\.?|\binr)\s*\d`)
)

// bad is a validation error (422).
func bad(msg string) error { return httpx.Unprocessable("bad_doc", msg) }

// productCardVariants are the variants a product list may use.
var productCardVariants = []string{CardZeptoCompact, CardDmartValueBulk, CardFlipkartSpec, CardFashionPortrait, CardSubscriptionItem}

// blockSpec is what one block type takes.
type blockSpec struct {
	refKinds    []string // allowed data ref kinds (nil: no data ref)
	refRequired bool
	variants    []string // allowed card variants (nil: none)
	variantReq  bool
	titleReq    bool
	actionReq   bool
	rules       []string // allowed dynamic rules (nil: any)
	check       func(where string, b *Block, c *docCheck) error
}

var blockSpecs = map[string]blockSpec{
	BlockHeroCarousel: {check: func(w string, b *Block, c *docCheck) error {
		// On the product photos slot the banner only sets how the product's own photos move.
		list, _ := b.Props["slides"].([]any)
		photosOnly := c.slug == SlotPDPGallery && len(list) == 0
		if err := enumProp(w, b.Props, "direction", HeroDirections); err != nil {
			return err
		}
		if v, ok := b.Props["zoom"]; ok {
			if _, isBool := v.(bool); !isBool {
				return bad(w + ": zoom is on or off.")
			}
		}
		if photosOnly {
			return enumProp(w, b.Props, "layout", HeroLayouts)
		}
		if err := c.items(w, b.Props, "slides", 1, maxSlides, true, func(iw string, it map[string]any) error {
			_, pic := it["media_id"]
			_, bg := it["bg"]
			_, title := it["title"]
			if !pic && !bg && !title {
				return bad(iw + ": a slide needs a picture, a colour or a title.")
			}
			if v, ok := it["bg"]; ok {
				if s, _ := v.(string); !hexColor.MatchString(s) {
					return bad(iw + ": bg is a colour like #4A2F9B.")
				}
			}
			if err := mascotProp(iw, it); err != nil {
				return err
			}
			return enumProp(iw, it, "text_side", SlideTextSides)
		}); err != nil {
			return err
		}
		for _, e := range []struct {
			key  string
			vals []string
		}{{"layout", HeroLayouts}, {"height", HeroHeights}, {"corners", HeroCorners}, {"dots", HeroDots}} {
			if err := enumProp(w, b.Props, e.key, e.vals); err != nil {
				return err
			}
		}
		if v, ok := b.Props["blend_header"]; ok {
			if _, isBool := v.(bool); !isBool {
				return bad(w + ": blend_header is true or false.")
			}
		}
		if v, ok := b.Props["autoplay_ms"]; ok {
			if n, ok := asInt(v); !ok || n < 2000 || n > 10000 {
				return bad(w + ": autoplay_ms is 2000 to 10000.")
			}
		}
		return nil
	}},
	BlockBentoSpotlightGrid: {check: func(w string, b *Block, c *docCheck) error {
		if err := enumProp(w, b.Props, "layout", BentoLayouts); err != nil {
			return err
		}
		return c.items(w, b.Props, "tiles", 3, 9, true, func(iw string, it map[string]any) error {
			if _, ok := it["media_id"]; !ok {
				return bad(iw + ": a tile needs media_id.")
			}
			if s, ok := it["span"]; ok && !slices.Contains([]string{"1x1", "2x1", "1x2", "2x2"}, fmt.Sprint(s)) {
				return bad(iw + ": span is 1x1, 2x1, 1x2 or 2x2.")
			}
			return nil
		})
	}},
	BlockCategoryIconMatrix: {refKinds: []string{RefCategories}, refRequired: true, check: func(w string, b *Block, _ *docCheck) error {
		if err := intProp(w, b.Props, "columns", 2, 6); err != nil {
			return err
		}
		if err := tileLook(w, b.Props); err != nil {
			return err
		}
		return enumProp(w, b.Props, "style", ShelfStyles)
	}},
	// A rail can also list stores ("Stores near you"): each opens the store's own page.
	BlockHorizontalProductRail: {refKinds: append(slices.Clone(productRefKinds), RefServiceProvider, RefStores), refRequired: true,
		variants: CardVariants, variantReq: true, titleReq: true, check: func(w string, b *Block, _ *docCheck) error {
			if _, ok := b.Props["style"]; ok && (b.DataRef == nil || b.DataRef.Kind != RefStores) {
				return bad(w + ": style is only for a rail of stores.")
			}
			return enumProp(w, b.Props, "style", StoreRailStyles)
		}},
	BlockBuyAgainRail: {refKinds: []string{RefDynamic}, variants: productCardVariants, titleReq: true, rules: []string{"buy_again"}},
	BlockCountdownFlashStrip: {refKinds: productRefKinds, variants: productCardVariants, titleReq: true, check: func(w string, b *Block, _ *docCheck) error {
		s, _ := b.Props["ends_at"].(string)
		if _, err := time.Parse(time.RFC3339, s); err != nil {
			return bad(w + ": ends_at is a time like 2026-10-20T23:59:00+05:30.")
		}
		return nil
	}},
	BlockPricePointStrip: {check: func(w string, b *Block, c *docCheck) error {
		if err := tileLook(w, b.Props); err != nil {
			return err
		}
		return c.items(w, b.Props, "points", 1, maxPricePoints, false, func(iw string, it map[string]any) error {
			n, ok := asInt(it["max_price_paise"])
			if !ok || n <= 0 || n > 10_000_000 {
				return bad(iw + ": max_price_paise is a whole number of paise from 1 to 1,00,00,000.")
			}
			return nil
		})
	}},
	BlockValueSavingsGrid: {refKinds: productRefKinds, refRequired: true, variants: productCardVariants, titleReq: true},
	BlockBrandSpotlightRail: {refKinds: []string{RefBrands}, refRequired: true, titleReq: true, check: func(w string, b *Block, _ *docCheck) error {
		if err := tileLook(w, b.Props); err != nil {
			return err
		}
		return enumProp(w, b.Props, "style", RailStyles)
	}},
	BlockInlineContextBanner: {actionReq: true, check: func(w string, b *Block, c *docCheck) error {
		if err := enumProp(w, b.Props, "style", RailStyles); err != nil {
			return err
		}
		if err := enumProp(w, b.Props, "variant", BannerVariants); err != nil {
			return err
		}
		if err := enumProp(w, b.Props, "frequency", PopupFrequencies); err != nil {
			return err
		}
		if v, ok := b.Props["include_services"]; ok {
			if _, isBool := v.(bool); !isBool {
				return bad(w + ": include_services is true or false.")
			}
		}
		for _, k := range []string{"tile_label", "tile_sublabel"} {
			if v, ok := b.Props[k]; ok {
				if err := checkTextValue(w+" "+k, v, 24); err != nil {
					return err
				}
			}
		}
		for _, k := range []string{"cta_bg", "cta_text_color", "title_color", "bg", "bg_end"} {
			if v, ok := b.Props[k]; ok {
				if s, _ := v.(string); !hexColor.MatchString(s) {
					return bad(w + ": " + k + " is a colour like #4A2F9B.")
				}
			}
		}
		if err := mascotProp(w, b.Props); err != nil {
			return err
		}
		for _, e := range []struct {
			key  string
			vals []string
		}{{"enter", BannerEnters}, {"motion", Motions}, {"size", BannerSizes}} {
			if err := enumProp(w, b.Props, e.key, e.vals); err != nil {
				return err
			}
		}
		if err := checkInsideLegos(w, b, c); err != nil {
			return err
		}
		_, m := b.Props["media_id"]
		_, t := b.Props["title"]
		_, r := b.Props["root"]
		if !m && !t && !r && b.Props["mascot"] == nil {
			return bad(w + ": a banner needs a picture, a title, a mascot or pieces inside.")
		}
		return nil
	}},
	BlockQuickActionStrip: {check: func(w string, b *Block, c *docCheck) error {
		if err := mascotProp(w, b.Props); err != nil {
			return err
		}
		if err := tileLook(w, b.Props); err != nil {
			return err
		}
		return c.items(w, b.Props, "actions", 2, maxQuickActions, true, func(iw string, it map[string]any) error {
			if _, ok := it["label"]; !ok {
				return bad(iw + ": a quick action needs a label.")
			}
			return nil
		})
	}},
	BlockMerchantHeaderCard: {refKinds: []string{RefStores}, check: func(w string, b *Block, c *docCheck) error {
		if !isMerchantKind(c.kind) {
			return bad(w + ": the merchant header is for store pages only.")
		}
		// size is how tall the card is; cover_media_id is a photo drawn behind it (checked as an
		// uploaded picture with every other *_media_id).
		if err := enumProp(w, b.Props, "size", HeaderSizes); err != nil {
			return err
		}
		b.DataRef = &DataRef{Kind: RefStores, IDs: []string{c.scope}, Limit: 1}
		return nil
	}},
	BlockRecommendationRail: {refKinds: []string{RefDynamic}, refRequired: true, variants: productCardVariants, titleReq: true,
		rules: []string{"for_you", "trending", "bought_together", "bestsellers", "similar"}},
	BlockProductGridSection: {refKinds: productRefKinds, refRequired: true, variants: productCardVariants, check: func(w string, b *Block, _ *docCheck) error {
		if err := enumProp(w, b.Props, "layout", GridLayouts); err != nil {
			return err
		}
		return intProp(w, b.Props, "columns", 2, 5)
	}},
	BlockCustomSection: customSectionSpec,
}

// TileShapes, TileSizes, BannerEnters and BannerSizes are the looks of tiles (shortcut buttons,
// category tiles, price buttons, brand logos) and banners.
var (
	TileShapes   = []string{"rounded", "circle", "square", "pill", "none"}
	TileSizes    = []string{"small", "medium", "large", "xl"}
	BannerEnters = []string{"none", "fade", "slide_up", "zoom", "bounce"}
	BannerSizes  = []string{"small", "medium", "large", "full"}
)

// tileLook checks the shared tile settings: shape, size and movement (colours and pictures are
// checked with every *_color and *_media_id).
func tileLook(w string, p map[string]any) error {
	for _, e := range []struct {
		key  string
		vals []string
	}{{"tile_shape", TileShapes}, {"tile_size", TileSizes}, {"motion", Motions}} {
		if err := enumProp(w, p, e.key, e.vals); err != nil {
			return err
		}
	}
	return nil
}

// docCheck carries what a doc is checked against.
type docCheck struct {
	kind, slug, scope string
	// services are the service keys that exist (nil skips the check).
	services map[string]bool
}

// Validate checks and normalises a doc body for its kind, slug and scope.
func Validate(kind, slug, scope string, body *DocBody, services map[string]bool) error {
	c := &docCheck{kind: kind, slug: slug, scope: scope, services: services}
	if err := c.head(); err != nil {
		return err
	}
	body.Name = strings.TrimSpace(body.Name)
	if len(body.Name) > 80 {
		return bad("The name is at most 80 letters.")
	}
	if body.ZoneIDs == nil {
		body.ZoneIDs = []int64{}
	}
	if len(body.ZoneIDs) > 50 {
		return bad("Pick at most 50 zones (none = every zone).")
	}
	seenZone := map[int64]bool{}
	for _, z := range body.ZoneIDs {
		if z <= 0 || seenZone[z] {
			return bad("Zones are listed once each.")
		}
		seenZone[z] = true
	}
	slices.Sort(body.ZoneIDs)
	if err := checkTheme(&body.ThemeSpec); err != nil {
		return err
	}
	if body.Blocks == nil {
		body.Blocks = []Block{}
	}
	if body.Tabs == nil {
		body.Tabs = []NavTab{}
	}
	if kind == KindNavTabs {
		if len(body.Blocks) > 0 {
			return bad("The tab strip holds tabs only, no blocks.")
		}
		return c.tabs(body.Tabs)
	}
	if len(body.Tabs) > 0 {
		return bad("Only the tab strip (NAV_TABS) holds tabs.")
	}
	most := maxBlocks
	if kind == KindHybridSlot {
		most = 3
		if slug == SlotExploreShelves {
			most = maxShelves // the Categories tab stacks many titled shelves
		}
	}
	if len(body.Blocks) == 0 || len(body.Blocks) > most {
		return bad(fmt.Sprintf("A page has 1 to %d blocks.", most))
	}
	ids := map[string]bool{}
	for i := range body.Blocks {
		b := &body.Blocks[i]
		where := fmt.Sprintf("Block %d", i+1)
		if !blockIDRe.MatchString(b.ID) || ids[b.ID] {
			return bad(where + ": give it a unique id (a-z, 0-9, _ and -, up to 40).")
		}
		ids[b.ID] = true
		// Blank settings mean "the usual value": check the block without them, then keep them.
		full := b.Props
		b.Props = propsWithoutBlanks(full)
		if err := c.block(where+" ("+b.ID+")", b); err != nil {
			return err
		}
		if err := checkWhen(where+" ("+b.ID+")", b.Props); err != nil {
			return err
		}
		putBlanksBack(b.Props, full)
	}
	return nil
}

// head checks the kind, slug and scope together.
func (c *docCheck) head() error {
	if !slices.Contains(DocKinds, c.kind) {
		return bad("Unknown page kind.")
	}
	if !slugRe.MatchString(c.slug) {
		return bad("The slug is a-z, 0-9, _, :, / and -, up to 64.")
	}
	if isMerchantKind(c.kind) != (c.scope != ScopeGlobal) {
		return bad("Store pages belong to one store; every other page is GLOBAL.")
	}
	if c.scope != ScopeGlobal && !uuidRe.MatchString(c.scope) {
		return bad("Unknown store.")
	}
	// A city copy (home:city3) follows its main page's rules; slots are the same everywhere.
	slug, city := splitCitySlug(c.slug)
	if city > 0 && (c.kind == KindHybridSlot || strings.HasPrefix(slug, "slot:")) {
		return bad("Slots are the same in every city; only pages have city copies.")
	}
	switch c.kind {
	case KindHybridSlot:
		if !slices.Contains(SlotKeys, c.slug) {
			return bad("A hybrid slot's slug is one of the slot keys (slot:checkout:goal_bar…).")
		}
	case KindVerticalHome:
		key, ok := strings.CutPrefix(slug, verticalSlugPrefix)
		if !ok || !c.serviceKnown(key) {
			return bad("A vertical page's slug is v/ and a service key (v/grocery).")
		}
	case KindNavTabs:
		if slug != navTabsSlug {
			return bad("The tab strip's slug is " + navTabsSlug + ".")
		}
	default:
		if strings.HasPrefix(slug, "slot:") || strings.HasPrefix(slug, verticalSlugPrefix) || slug == navTabsSlug {
			return bad("That slug belongs to another kind of page.")
		}
	}
	return nil
}

func (c *docCheck) serviceKnown(key string) bool {
	if !serviceKeyR.MatchString(key) {
		return false
	}
	return c.services == nil || c.services[key]
}

// tabs checks the NAV_TABS entries.
func (c *docCheck) tabs(tabs []NavTab) error {
	if len(tabs) == 0 || len(tabs) > maxNavTabs {
		return bad(fmt.Sprintf("The tab strip has 1 to %d tabs.", maxNavTabs))
	}
	seen := map[string]bool{}
	for i := range tabs {
		t := &tabs[i]
		where := fmt.Sprintf("Tab %d", i+1)
		if seen[t.ServiceKey] || (t.ServiceKey != homeTabKey && !c.serviceKnown(t.ServiceKey)) {
			return bad(where + ": pick all (home) or a service, once each.")
		}
		seen[t.ServiceKey] = true
		if err := checkText(where+" label", t.Label, 20, true); err != nil {
			return err
		}
		if _, ok := PaletteByID(t.PaletteID); !ok {
			return bad(where + ": pick one of the 16 palettes.")
		}
		if t.IconMediaID != "" && !uuidRe.MatchString(t.IconMediaID) {
			return bad(where + ": the icon is an uploaded picture.")
		}
		t.Icon = nil
		if t.Action.Type == "" {
			t.Action = SduiAction{Type: ActOpenScreen, Target: homeSlug}
			if t.ServiceKey != homeTabKey {
				t.Action = SduiAction{Type: ActOpenScreen, Target: verticalSlugPrefix + t.ServiceKey}
			}
		}
		if t.ServiceKey != homeTabKey {
			t.Action.ServiceKey = t.ServiceKey
		}
		if err := c.action(where, &t.Action); err != nil {
			return err
		}
	}
	return nil
}

// block checks one block.
func (c *docCheck) block(where string, b *Block) error {
	spec, ok := blockSpecs[b.Type]
	if !ok {
		return bad(where + ": unknown block type " + strconv.Quote(b.Type) + ".")
	}
	if b.MinAppVersion != "" && !semverRe.MatchString(b.MinAppVersion) {
		return bad(where + ": min_app_version is like 1.4.0.")
	}
	if b.ServiceKey != "" && !c.serviceKnown(b.ServiceKey) {
		return bad(where + ": unknown service.")
	}
	if b.Props == nil {
		b.Props = map[string]any{}
	}
	if len(rawJSON(b.Props)) > maxPropsBytes {
		return bad(where + ": its settings are too big.")
	}
	if err := c.props(where, b.Props); err != nil {
		return err
	}
	if err := boxCheck(where, b.Props); err != nil {
		return err
	}
	if t, ok := b.Props["title"]; ok {
		if err := checkTextValue(where+" title", t, 60); err != nil {
			return err
		}
	} else if spec.titleReq {
		return bad(where + ": give it a title.")
	}
	// Card size, for blocks that draw product cards.
	if len(spec.variants) > 0 {
		if err := enumProp(where, b.Props, "card_size", CardSizes); err != nil {
			return err
		}
	}
	// Card variant.
	if b.CardVariant != "" && !slices.Contains(spec.variants, b.CardVariant) {
		return bad(where + ": this block cannot use card variant " + strconv.Quote(b.CardVariant) + ".")
	}
	if b.CardVariant == "" && spec.variantReq {
		return bad(where + ": pick a card variant.")
	}
	if b.CardVariant == "" && len(spec.variants) > 0 {
		b.CardVariant = spec.variants[0]
		if b.Type == BlockValueSavingsGrid {
			b.CardVariant = CardDmartValueBulk
		}
	}
	// Data ref.
	if b.Type == BlockBuyAgainRail && b.DataRef == nil {
		b.DataRef = &DataRef{Kind: RefDynamic, Rule: "buy_again"}
	}
	if spec.check != nil {
		if err := spec.check(where, b, c); err != nil {
			return err
		}
	}
	if b.DataRef == nil {
		if spec.refRequired {
			return bad(where + ": choose what it shows (data_ref).")
		}
	} else {
		if spec.refKinds == nil || !slices.Contains(spec.refKinds, b.DataRef.Kind) {
			return bad(where + ": this block cannot show " + strconv.Quote(b.DataRef.Kind) + ".")
		}
		if spec.rules != nil && !slices.Contains(spec.rules, b.DataRef.Rule) {
			return bad(where + ": pick one of " + strings.Join(spec.rules, ", ") + ".")
		}
		if err := c.dataRef(where, b.DataRef); err != nil {
			return err
		}
		if (b.DataRef.Kind == RefServiceProvider) != (b.CardVariant == CardServicePackage) {
			return bad(where + ": bookable services use the service_package card, and only they do.")
		}
	}
	// Action.
	if b.Action == nil && spec.actionReq {
		return bad(where + ": choose what a tap opens.")
	}
	if b.Action != nil {
		if err := c.action(where, b.Action); err != nil {
			return err
		}
	}
	return nil
}

// dataRef checks and normalises a data ref.
func (c *docCheck) dataRef(where string, r *DataRef) error {
	if r.Limit == 0 {
		r.Limit = defaultRefLimit
	}
	if r.Limit < 1 || r.Limit > maxRefLimit {
		return bad(fmt.Sprintf("%s: show 1 to %d items.", where, maxRefLimit))
	}
	if len(r.IDs) > maxRefLimit {
		return bad(fmt.Sprintf("%s: pick at most %d items.", where, maxRefLimit))
	}
	if r.Vertical != "" && !c.serviceKnown(r.Vertical) {
		return bad(where + ": unknown service.")
	}
	if r.Sort != "" && !sortKnown(r.Sort) {
		return bad(where + ": unknown sort.")
	}
	if r.Kind != RefDynamic && r.Rule != "" {
		return bad(where + ": only a dynamic list has a rule.")
	}
	if err := c.filters(where, r); err != nil {
		return err
	}
	one := func(ok func(string) bool, what string) error {
		if len(r.IDs) != 1 || !ok(r.IDs[0]) {
			return bad(where + ": pick one " + what + ".")
		}
		return nil
	}
	all := func(ok func(string) bool, what string, need bool) error {
		if need && len(r.IDs) == 0 {
			return bad(where + ": pick at least one " + what + ".")
		}
		for _, id := range r.IDs {
			if !ok(id) {
				return bad(where + ": " + strconv.Quote(id) + " is not a " + what + ".")
			}
		}
		return nil
	}
	isUUID := uuidRe.MatchString
	isNum := func(s string) bool { n, err := strconv.ParseInt(s, 10, 64); return err == nil && n > 0 }
	switch r.Kind {
	case RefSKU, RefProduct:
		return all(isUUID, "product", true)
	case RefCollection:
		return one(isUUID, "saved list")
	case RefTag:
		return one(tagSlugRe.MatchString, "#tag")
	case RefCategory:
		return one(isNum, "category")
	case RefBrand:
		return one(isNum, "brand")
	case RefDynamic:
		if !slices.Contains(DynamicRules, r.Rule) {
			return bad(where + ": pick a rule (" + strings.Join(DynamicRules, ", ") + ").")
		}
		return all(isUUID, "product", false) // bought_together and similar may start from fixed products
	case RefCategories:
		// One id: that category's aisles. Several: exactly those categories in that order (a
		// hand-made shelf such as "Daily needs"). None: the vertical's top categories.
		if len(r.IDs) > maxShelfCategories {
			return bad(fmt.Sprintf("%s: a shelf holds at most %d categories.", where, maxShelfCategories))
		}
		return all(isNum, "category", false)
	case RefStores:
		if err := all(isUUID, "store", false); err != nil {
			return err
		}
		if c.scope != ScopeGlobal {
			for _, id := range r.IDs {
				if id != c.scope {
					return bad(where + ": a store page shows only its own store.")
				}
			}
		}
		return nil
	case RefServiceProvider:
		if c.scope != ScopeGlobal {
			return bad(where + ": bookable services are listed on platform pages.")
		}
		if r.Vertical == "" {
			return bad(where + ": pick the service the providers offer.")
		}
		return nil
	case RefBrands:
		return all(isNum, "brand", false)
	}
	return bad(where + ": unknown data_ref kind.")
}

// filters checks a ref's campaign filters (product lists only).
func (c *docCheck) filters(where string, r *DataRef) error {
	if !r.hasFilters() {
		return nil
	}
	if !slices.Contains(productRefKinds, r.Kind) {
		return bad(where + ": price, discount, tag and brand filters are for product lists.")
	}
	const most = 10_000_000 // ₹1,00,000
	if r.MinPricePaise < 0 || r.MaxPricePaise < 0 || r.MinPricePaise > most || r.MaxPricePaise > most {
		return bad(where + ": prices are whole paise from 1 to 1,00,00,000.")
	}
	if r.MaxPricePaise > 0 && r.MinPricePaise > r.MaxPricePaise {
		return bad(where + ": the lowest price is above the highest.")
	}
	if r.MinDiscountBP < 0 || r.MinDiscountBP > 9000 {
		return bad(where + ": min_discount_bp is 0 to 9000 (90%).")
	}
	if r.Tag != "" && !tagSlugRe.MatchString(r.Tag) {
		return bad(where + ": tag is a #tag slug.")
	}
	if len(r.BrandIDs) > 20 {
		return bad(where + ": pick at most 20 brands.")
	}
	for _, id := range r.BrandIDs {
		if id <= 0 {
			return bad(where + ": brand ids are positive numbers.")
		}
	}
	return nil
}

// action checks a tap action.
func (c *docCheck) action(where string, a *SduiAction) error {
	where += " action"
	if len(a.Params) > 8 {
		return bad(where + ": at most 8 params.")
	}
	for k, v := range a.Params {
		if !paramKeyRe.MatchString(k) || len(v) > 120 {
			return bad(where + ": params are short a-z keys and values.")
		}
	}
	if a.ServiceKey != "" && !c.serviceKnown(a.ServiceKey) {
		return bad(where + ": unknown service.")
	}
	t := a.Target
	merchant := c.scope != ScopeGlobal
	switch a.Type {
	case ActOpenScreen:
		if !slugRe.MatchString(t) || strings.HasPrefix(t, "slot:") {
			return bad(where + ": open a page by its slug.")
		}
		if k, ok := strings.CutPrefix(t, verticalSlugPrefix); ok && a.ServiceKey == "" && c.serviceKnown(k) {
			a.ServiceKey = k
		}
	case ActOpenProduct, ActAddToCart:
		if !uuidRe.MatchString(t) {
			return bad(where + ": pick a product.")
		}
	case ActOpenStore:
		if !uuidRe.MatchString(t) || (merchant && t != c.scope) {
			return bad(where + ": pick a store (a store page links only to itself).")
		}
	case ActOpenCategory:
		if n, err := strconv.ParseInt(t, 10, 64); err != nil || n <= 0 {
			return bad(where + ": pick a category.")
		}
	case ActOpenCollection:
		if !uuidRe.MatchString(t) {
			return bad(where + ": pick a saved list.")
		}
	case ActOpenTag:
		if !tagSlugRe.MatchString(t) {
			return bad(where + ": pick a #tag.")
		}
	case ActOpenSearch:
		if strings.TrimSpace(t) == "" || len(t) > maxSearchLen {
			return bad(where + ": search for 1 to 60 letters.")
		}
	case ActOpenURL:
		if merchant || !strings.HasPrefix(t, "https://") || len(t) > 300 || strings.ContainsAny(t, " \"'<>") {
			return bad(where + ": an outside link is an https address (platform pages only).")
		}
	case ActOpenService:
		if !c.serviceKnown(t) {
			return bad(where + ": pick a service.")
		}
		a.ServiceKey = t
	case ActDeeplink:
		if !routeRe.MatchString(t) {
			return bad(where + ": an app route starts with / (a-z, 0-9, _, / and -).")
		}
	case ActNone:
		a.Target = ""
	default:
		return bad(where + ": unknown action type.")
	}
	return nil
}

// props walks a block's props: text length and hand-typed prices, colours, pictures and nested
// actions ("action" objects inside slides, tiles and quick actions).
func (c *docCheck) props(where string, v any) error {
	switch x := v.(type) {
	case string:
		if len(x) > 300 {
			return bad(where + ": a text is at most 300 letters.")
		}
		if priceText.MatchString(x) {
			return bad(where + ": don't type prices; they come from the live catalogue.")
		}
	case []any:
		if len(x) > 40 {
			return bad(where + ": a list holds at most 40 entries.")
		}
		for _, it := range x {
			if err := c.props(where, it); err != nil {
				return err
			}
		}
	case map[string]any:
		for k, val := range x {
			switch {
			case k == "action":
				a, err := asAction(val)
				if err != nil {
					return bad(where + ": " + err.Error())
				}
				if err := c.action(where, &a); err != nil {
					return err
				}
				x[k] = actionMap(a)
				continue
			case k == "media_id" || strings.HasSuffix(k, "_media_id"):
				if s, ok := val.(string); !ok || !uuidRe.MatchString(s) {
					return bad(where + ": " + k + " is an uploaded picture.")
				}
			case strings.HasSuffix(k, "_color"):
				if s, ok := val.(string); !ok || !hexColor.MatchString(s) {
					return bad(where + ": " + k + " is a colour like #1A73E8.")
				}
			}
			if err := c.props(where, val); err != nil {
				return err
			}
		}
	}
	return nil
}

// items checks a list prop of objects (slides, tiles, actions, points).
func (c *docCheck) items(where string, props map[string]any, key string, lo, hi int, needAction bool, each func(string, map[string]any) error) error {
	list, ok := props[key].([]any)
	if !ok || len(list) < lo || len(list) > hi {
		return bad(fmt.Sprintf("%s: %s holds %d to %d entries.", where, key, lo, hi))
	}
	for i, raw := range list {
		it, ok := raw.(map[string]any)
		iw := fmt.Sprintf("%s %s %d", where, key, i+1)
		if !ok {
			return bad(iw + ": each entry is an object.")
		}
		if needAction {
			if _, ok := it["action"]; !ok {
				return bad(iw + ": choose what a tap opens.")
			}
		}
		for _, tk := range []string{"title", "subtitle", "label"} {
			if t, ok := it[tk]; ok {
				if err := checkTextValue(iw+" "+tk, t, 60); err != nil {
					return err
				}
			}
		}
		if err := each(iw, it); err != nil {
			return err
		}
	}
	return nil
}

// checkTheme checks a theme spec; overrides must keep every pair readable.
func checkTheme(t *ThemeSpec) error {
	if t.PresetID != "" {
		if _, ok := presetByID(t.PresetID); !ok {
			return bad("Unknown theme preset.")
		}
	}
	if t.PaletteID != "" {
		if _, ok := PaletteByID(t.PaletteID); !ok {
			return bad("Pick one of the 16 palettes.")
		}
	}
	if !slices.Contains([]string{"", "system", "light", "dark"}, t.Mode) {
		return bad("The mode is system, light or dark.")
	}
	if !decorRe.MatchString(t.Decoration) {
		return bad("Unknown decoration.")
	}
	if len(t.Overrides) > 12 {
		return bad("At most 12 colour overrides.")
	}
	for k, v := range t.Overrides {
		role, mode, _ := strings.Cut(k, ".")
		if lockedRoles[role] {
			return bad("The add-to-cart and pay colour " + CTAColor + " is locked.")
		}
		known := slices.ContainsFunc(roleTones, func(r roleTone) bool { return r.role == role })
		if !known || (mode != "" && mode != "light" && mode != "dark") || !hexColor.MatchString(v) {
			return bad("Overrides are a colour role (primary, primary.dark…) and a colour like #1A73E8.")
		}
	}
	rt := ResolveTheme(*t)
	if msg := checkRoles(rt.Light); msg != "" {
		return bad("Light mode: " + msg + ".")
	}
	if msg := checkRoles(rt.Dark); msg != "" {
		return bad("Dark mode: " + msg + ".")
	}
	return nil
}

// checkText checks localized copy.
func checkText(where string, t LocalizedText, most int, required bool) error {
	if required && strings.TrimSpace(t.EN) == "" {
		return bad(where + ": write it in English at least.")
	}
	for _, s := range []string{t.EN, t.HI, t.MR} {
		if len([]rune(s)) > most {
			return bad(fmt.Sprintf("%s: at most %d letters.", where, most))
		}
		if priceText.MatchString(s) {
			return bad(where + ": don't type prices; they come from the live catalogue.")
		}
	}
	return nil
}

// checkTextValue checks a prop that is a string or {en, hi, mr}.
func checkTextValue(where string, v any, most int) error {
	switch x := v.(type) {
	case string:
		return checkText(where, LocalizedText{EN: x}, most, true)
	case map[string]any:
		t := LocalizedText{}
		for k, val := range x {
			s, ok := val.(string)
			if !ok {
				return bad(where + ": texts are words.")
			}
			switch k {
			case "en":
				t.EN = s
			case "hi":
				t.HI = s
			case "mr":
				t.MR = s
			default:
				return bad(where + ": languages are en, hi and mr.")
			}
		}
		return checkText(where, t, most, true)
	}
	return bad(where + ": write words, or {en, hi, mr}.")
}

// intProp checks an optional whole-number prop.
func intProp(where string, props map[string]any, key string, lo, hi int64) error {
	v, ok := props[key]
	if !ok {
		return nil
	}
	if n, ok := asInt(v); !ok || n < lo || n > hi {
		return bad(fmt.Sprintf("%s: %s is %d to %d.", where, key, lo, hi))
	}
	return nil
}

// asInt reads a whole JSON number.
// enumProp checks an optional string prop against its allowed values.
func enumProp(where string, props map[string]any, key string, allowed []string) error {
	v, ok := props[key]
	if !ok {
		return nil
	}
	if s, _ := v.(string); !slices.Contains(allowed, s) {
		return bad(where + ": " + key + " is one of " + strings.Join(allowed, ", ") + ".")
	}
	return nil
}

// The box drawn around any block (boxFields): spaces, corners and border widths in points.
const (
	BoxMaxSpace  = 32
	BoxMaxCorner = 40
	BoxMaxBorder = 6
)

// BoxShadows and SlideTextSides are the box shadows and where a slide's words sit.
var (
	BoxShadows     = []string{"none", "soft", "strong"}
	SlideTextSides = []string{"left", "center", "right"}
)

// boxCheck checks the box drawn around a block (colours and the picture are checked with every
// *_color and *_media_id).
func boxCheck(where string, props map[string]any) error {
	for _, e := range []struct {
		key string
		max int64
	}{{"box_pad", BoxMaxSpace}, {"box_margin", BoxMaxSpace}, {"box_corner", BoxMaxCorner}, {"box_border", BoxMaxBorder}} {
		v, ok := props[e.key]
		if !ok {
			continue
		}
		if n, isInt := asInt(v); !isInt || n < 0 || n > e.max {
			return bad(fmt.Sprintf("%s: %s is a whole number from 0 to %d.", where, e.key, e.max))
		}
	}
	return enumProp(where, props, "box_shadow", BoxShadows)
}

// mascotProp checks an optional mascot pose key (a key of GET /v1/mascot).
func mascotProp(where string, props map[string]any) error {
	v, ok := props["mascot"]
	if !ok {
		return nil
	}
	if s, _ := v.(string); !MascotKeyRe.MatchString(s) {
		return bad(where + ": mascot is a pose key (a-z, 0-9 and _, 2 to 40).")
	}
	return nil
}

func asInt(v any) (int64, bool) {
	switch x := v.(type) {
	case float64:
		if x != float64(int64(x)) {
			return 0, false
		}
		return int64(x), true
	case int64:
		return x, true
	case int:
		return int64(x), true
	}
	return 0, false
}

// asAction reads an action object from props.
func asAction(v any) (SduiAction, error) {
	m, ok := v.(map[string]any)
	if !ok {
		return SduiAction{}, fmt.Errorf("an action is an object {type, target}")
	}
	a := SduiAction{}
	for k, val := range m {
		switch k {
		case "type", "target", "service_key":
			s, ok := val.(string)
			if !ok {
				return a, fmt.Errorf("action %s is words", k)
			}
			switch k {
			case "type":
				a.Type = s
			case "target":
				a.Target = s
			default:
				a.ServiceKey = s
			}
		case "params":
			pm, ok := val.(map[string]any)
			if !ok {
				return a, fmt.Errorf("action params is an object")
			}
			a.Params = map[string]string{}
			for pk, pv := range pm {
				s, ok := pv.(string)
				if !ok {
					return a, fmt.Errorf("action params are words")
				}
				a.Params[pk] = s
			}
		default:
			return a, fmt.Errorf("unknown action field %s", k)
		}
	}
	return a, nil
}

// actionMap writes a checked action back into props.
func actionMap(a SduiAction) map[string]any {
	m := map[string]any{"type": a.Type}
	if a.Target != "" {
		m["target"] = a.Target
	}
	if a.ServiceKey != "" {
		m["service_key"] = a.ServiceKey
	}
	if len(a.Params) > 0 {
		p := map[string]any{}
		for k, v := range a.Params {
			p[k] = v
		}
		m["params"] = p
	}
	return m
}

// sortKnown reports whether a sort key exists.
func sortKnown(k string) bool {
	return k == "position" || services.IsSortKey(k)
}
