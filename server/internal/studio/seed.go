package studio

// Default Studio docs, published by the seed tools so a fresh install has every screen: the tab
// strip (app_top_tabs), home, one page per vertical (v/<service>), the 11 hybrid slots and, when a
// store is given, its store page and flagship page. Every doc is validated like an editor's save,
// written as version 1, made LIVE and queued for compiling. A doc that already exists (same scope
// and slug) is left alone, so running the seed again changes nothing.

import (
	"context"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/db"
)

// seedActor is who the seed docs are recorded as created and published by.
const seedActor = "seed"

// seedService is one vertical as the seed sees it.
type seedService struct {
	key, soldAs string
	name        LocalizedText
}

// tabLabels shortens names longer than a tab label allows (20 letters).
var tabLabels = map[string]string{"electronics": "Electronics", "stationery_toys": "Stationery", "transport": "Transport"}

// SeedDefaults publishes the default docs that are missing. storeID, when not empty, also gets a
// store page ("home") and a flagship page ("flagship"), and its flagship switch is turned on.
// It returns how many docs it created.
func SeedDefaults(ctx context.Context, tx pgx.Tx, storeID string) (int, error) {
	rows, err := tx.Query(ctx, `SELECT key, sold_as, name_en, name_hi, name_mr FROM services ORDER BY sort_order, key`)
	if err != nil {
		return 0, err
	}
	svcs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (seedService, error) {
		var s seedService
		err := r.Scan(&s.key, &s.soldAs, &s.name.EN, &s.name.HI, &s.name.MR)
		return s, err
	})
	if err != nil {
		return 0, err
	}
	keys := map[string]bool{}
	for _, s := range svcs {
		keys[s.key] = true
	}
	type seedDoc struct {
		kind, scope, slug string
		body              DocBody
	}
	var docs []seedDoc
	add := func(kind, scope, slug string, body DocBody) {
		docs = append(docs, seedDoc{kind, scope, slug, body})
	}

	// The tab strip: home, then every vertical (the Switchboard hides the ones not live).
	tabs := []NavTab{{ServiceKey: homeTabKey, Label: LocalizedText{EN: "All", HI: "सभी", MR: "सर्व"}, PaletteID: BrandPaletteID}}
	for i, s := range svcs {
		label := s.name
		if short, ok := tabLabels[s.key]; ok {
			label.EN = short
		}
		tabs = append(tabs, NavTab{ServiceKey: s.key, Label: label, PaletteID: Palettes[(i+1)%len(Palettes)].ID})
	}
	if len(tabs) > maxNavTabs {
		tabs = tabs[:maxNavTabs]
	}
	add(KindNavTabs, ScopeGlobal, navTabsSlug, DocBody{Name: "Top tabs", Tabs: tabs})

	add(KindGlobalHome, ScopeGlobal, homeSlug, DocBody{Name: "Home", ThemeSpec: ThemeSpec{PaletteID: BrandPaletteID}, Blocks: homeBlocks(svcs)})
	for i, s := range svcs {
		add(KindVerticalHome, ScopeGlobal, verticalSlugPrefix+s.key, DocBody{Name: s.name.EN,
			ThemeSpec: ThemeSpec{PaletteID: Palettes[(i+1)%len(Palettes)].ID}, Blocks: verticalBlocks(s)})
	}
	for _, key := range SlotKeys {
		add(KindHybridSlot, ScopeGlobal, key, DocBody{Name: key, Blocks: slotBlocks(key, svcs)})
	}
	camps := campaigns(svcs)
	for _, c := range camps {
		add(c.kind, ScopeGlobal, c.slug, DocBody{Name: c.name, ThemeSpec: c.theme, Blocks: c.blocks})
	}
	if storeID != "" {
		if _, err := tx.Exec(ctx, `UPDATE stores SET flagship_enabled = TRUE WHERE id = $1::uuid`, storeID); err != nil {
			return 0, err
		}
		add(KindMerchantStore, storeID, homeSlug, DocBody{Name: "Store page", Blocks: merchantBlocks(false)})
		add(KindMerchantFlagship, storeID, "flagship", DocBody{Name: "Flagship page", ThemeSpec: ThemeSpec{PaletteID: Palettes[5].ID},
			Blocks: merchantBlocks(true)})
	}

	made := 0
	for _, c := range camps {
		if _, err := seedTemplate(ctx, tx, c); err != nil {
			return made, err
		}
	}
	for _, d := range docs {
		ok, err := seedDocument(ctx, tx, d.kind, d.scope, d.slug, d.body, keys)
		if err != nil {
			return made, fmt.Errorf("studio seed %s %s: %w", d.scope, d.slug, err)
		}
		if ok {
			made++
		}
	}
	return made, nil
}

// seedDocument validates, writes and publishes one doc unless one with its scope and slug exists.
func seedDocument(ctx context.Context, tx pgx.Tx, kind, scope, slug string, body DocBody, keys map[string]bool) (bool, error) {
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM studio_docs WHERE tenant_scope = $1 AND slug = $2)`, scope, slug).
		Scan(&exists); err != nil || exists {
		return false, err
	}
	if err := Validate(kind, slug, scope, &body, keys); err != nil {
		return false, err
	}
	if err := checkStoreScope(ctx, tx, kind, scope); err != nil {
		return false, err
	}
	var id string
	if err := tx.QueryRow(ctx, `INSERT INTO studio_docs (slug, doc_kind, tenant_scope, name, zone_ids, theme_spec, blocks, tabs, status,
		version, etag, created_by, submitted_by, decided_by) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'APPROVED_SCHEDULED', 1, $9, $10, $10, $10)
		RETURNING id::text`, slug, kind, scope, body.Name, body.ZoneIDs, rawJSON(body.ThemeSpec), rawJSON(body.Blocks), rawJSON(body.Tabs),
		bodyEtag(body, 1), seedActor).Scan(&id); err != nil {
		return false, err
	}
	d, err := loadDoc(ctx, tx, id)
	if err != nil {
		return false, err
	}
	return true, goLive(ctx, tx, d, seedActor, nil)
}

// SeedHeroSlides puts a hero carousel at the top of a live GLOBAL doc that has none, as a new
// published version (the demo seed uses it once its banner pictures are uploaded).
func SeedHeroSlides(ctx context.Context, tx pgx.Tx, slug string, slides []map[string]any) (bool, error) {
	if len(slides) == 0 {
		return false, nil
	}
	var id string
	err := tx.QueryRow(ctx, `SELECT id::text FROM studio_docs WHERE tenant_scope = $1 AND slug = $2 AND status = 'LIVE'`, ScopeGlobal, slug).Scan(&id)
	if db.IsNoRows(err) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	d, err := lockDoc(ctx, tx, id)
	if err != nil {
		return false, err
	}
	if slices.ContainsFunc(d.Blocks, func(b Block) bool { return b.Type == BlockHeroCarousel }) {
		return false, nil
	}
	if len(slides) > maxSlides {
		slides = slides[:maxSlides]
	}
	list := make([]any, len(slides))
	for i, s := range slides {
		list[i] = s
	}
	b := d.Body()
	b.Blocks = append([]Block{{ID: "hero", Type: BlockHeroCarousel, Props: map[string]any{"slides": list, "autoplay_ms": 4000, "layout": "slider"}}}, b.Blocks...)
	if err := Validate(d.DocKind, d.Slug, d.TenantScope, &b, nil); err != nil {
		return false, err
	}
	if err := checkMedia(ctx, tx, b); err != nil {
		return false, err
	}
	if d, err = writeBody(ctx, tx, d, b, StatusScheduled); err != nil {
		return false, err
	}
	return true, goLive(ctx, tx, d, seedActor, nil)
}

// text is copy in the three languages.
func text(en, hi, mr string) map[string]any { return map[string]any{"en": en, "hi": hi, "mr": mr} }

func act(kind, target string) map[string]any { return map[string]any{"type": kind, "target": target} }

func dyn(rule, vertical string, limit int) *DataRef {
	return &DataRef{Kind: RefDynamic, Rule: rule, Vertical: vertical, Limit: limit}
}

// homeBlocks is the default home page. The service tabs already sit in the header strip and the
// shell's "More" card, so the page never lists the services again; every product section is a
// one-line rail of the same compact card.
func homeBlocks(_ []seedService) []Block {
	rail := func(id, rule string, title map[string]any) Block {
		return Block{ID: id, Type: BlockHorizontalProductRail, CardVariant: CardZeptoCompact, Props: map[string]any{"title": title}, DataRef: dyn(rule, "", 12)}
	}
	return []Block{
		// Partner store pages, one tap away, in the strip right under the hero.
		{ID: "stores", Type: BlockHorizontalProductRail, CardVariant: CardZeptoCompact,
			Props:   map[string]any{"title": text("Stores near you", "आपके पास की दुकानें", "जवळची दुकाने"), "style": "links"},
			DataRef: &DataRef{Kind: RefStores, Limit: 16}},
		{ID: "categories", Type: BlockCategoryIconMatrix, Props: map[string]any{"title": text("Shop by category", "श्रेणी से खरीदें", "श्रेणीनुसार खरेदी"),
			"columns": 4}, DataRef: &DataRef{Kind: RefCategories, Vertical: "essentials", Limit: 12}},
		{ID: "buy-again", Type: BlockBuyAgainRail, Props: map[string]any{"title": text("Buy again", "फिर से खरीदें", "पुन्हा खरेदी करा")}},
		rail("bestsellers", "bestsellers", text("Bestsellers near you", "आपके पास सबसे ज़्यादा बिकने वाले", "जवळपास सर्वाधिक विक्री")),
		pricePoints(),
		{ID: "flash-sale", Type: BlockInlineContextBanner, Props: map[string]any{"title": text("Flash sale is live", "फ़्लैश सेल चालू है", "फ्लॅश सेल सुरू"),
			"subtitle": text("Prices drop for a few hours", "कुछ घंटों के लिए कम दाम", "काही तासांसाठी कमी दर"), "mascot": "flash_sale"},
			Action: &SduiAction{Type: ActOpenScreen, Target: "campaign/flash-sale"}},
		rail("top-deals", "top_discount", text("Top deals", "बेहतरीन ऑफ़र", "सर्वोत्तम ऑफर")),
		{ID: "brands", Type: BlockBrandSpotlightRail, Props: map[string]any{"title": text("Brands you love", "पसंदीदा ब्रांड", "आवडते ब्रँड"), "style": "marquee"},
			DataRef: &DataRef{Kind: RefBrands, Limit: 10}},
		rail("for-you", "for_you", text("Picked for you", "आपके लिए", "तुमच्यासाठी")),
		rail("new-arrivals", "newest", text("New arrivals", "नए आए", "नवीन आलेले")),
	}
}

// verticalBlocks is the default page of one vertical, shaped by how it sells.
func verticalBlocks(s seedService) []Block {
	k := s.key
	switch s.soldAs {
	case "product":
		// One card design everywhere, one-line rails.
		rail := func(id, rule string, title map[string]any) Block {
			return Block{ID: id, Type: BlockHorizontalProductRail, CardVariant: CardZeptoCompact, Props: map[string]any{"title": title}, DataRef: dyn(rule, k, 12)}
		}
		return []Block{
			{ID: "categories", Type: BlockCategoryIconMatrix, Props: map[string]any{"columns": 4}, DataRef: &DataRef{Kind: RefCategories, Vertical: k, Limit: 12}},
			rail("bestsellers", "bestsellers", text("Bestsellers", "सबसे ज़्यादा बिकने वाले", "सर्वाधिक विक्री")),
			{ID: "brands", Type: BlockBrandSpotlightRail, Props: map[string]any{"title": text("Shop by brand", "ब्रांड से खरीदें", "ब्रँडनुसार खरेदी")},
				DataRef: &DataRef{Kind: RefBrands, Vertical: k, Limit: 12}},
			rail("deals", "top_discount", text("Top deals", "बेहतरीन ऑफ़र", "सर्वोत्तम ऑफर")),
			rail("trending", "trending", text("Trending now", "अभी ट्रेंड में", "सध्या ट्रेंडमध्ये")),
			rail("all", "newest", text("New in "+s.name.EN, "नया: "+s.name.HI, "नवीन: "+s.name.MR)),
		}
	case "booking":
		return []Block{
			{ID: "intro", Type: BlockInlineContextBanner, Props: map[string]any{"title": text(s.name.EN+" at home", s.name.HI+" घर पर", s.name.MR+" घरी"),
				"subtitle": text("Verified professionals", "सत्यापित पेशेवर", "सत्यापित व्यावसायिक")}, Action: &SduiAction{Type: ActOpenService, Target: k}},
			{ID: "providers", Type: BlockHorizontalProductRail, CardVariant: CardServicePackage,
				Props: map[string]any{"title": text("Book a slot", "समय बुक करें", "वेळ बुक करा")}, DataRef: &DataRef{Kind: RefServiceProvider, Vertical: k, Limit: 12}},
		}
	default: // logistics
		return []Block{
			{ID: "start", Type: BlockInlineContextBanner, Props: map[string]any{"title": text(s.name.EN, s.name.HI, s.name.MR),
				"subtitle": text("Book a pickup now", "अभी पिकअप बुक करें", "आता पिकअप बुक करा")}, Action: &SduiAction{Type: ActOpenService, Target: k}},
			{ID: "shortcuts", Type: BlockQuickActionStrip, Props: map[string]any{"actions": []any{
				map[string]any{"label": text("Book now", "अभी बुक करें", "आता बुक करा"), "action": act(ActOpenService, k)},
				map[string]any{"label": text("My orders", "मेरे ऑर्डर", "माझे ऑर्डर"), "action": act(ActDeeplink, "/orders")},
			}}},
		}
	}
}

// shelfTitles are the Categories tab's shelf names for verticals whose own name reads badly there.
var shelfTitles = map[string]LocalizedText{
	"essentials":  {EN: "Grocery & Kitchen", HI: "किराना और रसोई", MR: "किराणा आणि स्वयंपाकघर"},
	"grocery":     {EN: "Grocery & Kitchen", HI: "किराना और रसोई", MR: "किराणा आणि स्वयंपाकघर"},
	"food":        {EN: "Snacks & Meals", HI: "स्नैक्स और खाना", MR: "स्नॅक्स आणि जेवण"},
	"healthcare":  {EN: "Health & Wellness", HI: "सेहत और देखभाल", MR: "आरोग्य आणि काळजी"},
	"home":        {EN: "Home & Living", HI: "घर और सजावट", MR: "घर आणि सजावट"},
	"electronics": {EN: "Electronics", HI: "इलेक्ट्रॉनिक्स", MR: "इलेक्ट्रॉनिक्स"},
}

// exploreShelves is the Categories tab's default: one titled shelf of category tiles per vertical
// that sells products (Zepto-style grouped tiles). Admins re-split them in the Studio: any
// categories in any order under any title ("Daily needs", "Personal care", "Monsoon must-haves").
func exploreShelves(svcs []seedService) []Block {
	out := []Block{}
	for _, sv := range svcs {
		if sv.soldAs != "product" || len(out) == maxShelves {
			continue
		}
		title, ok := shelfTitles[sv.key]
		if !ok {
			title = sv.name
		}
		out = append(out, Block{ID: "shelf-" + sv.key, Type: BlockCategoryIconMatrix, Props: map[string]any{"title": text(title.EN, title.HI, title.MR), "columns": 4},
			DataRef: &DataRef{Kind: RefCategories, Vertical: sv.key, Limit: 12}})
	}
	if len(out) == 0 {
		out = append(out, Block{ID: "shelf-all", Type: BlockCategoryIconMatrix, Props: map[string]any{"columns": 4},
			DataRef: &DataRef{Kind: RefCategories, Limit: 12}})
	}
	return out
}

// slotBlocks is the default content of one hybrid slot.
func slotBlocks(key string, svcs []seedService) []Block {
	banner := func(id string, title, sub map[string]any, a SduiAction) []Block {
		p := map[string]any{"title": title}
		if sub != nil {
			p["subtitle"] = sub
		}
		return []Block{{ID: id, Type: BlockInlineContextBanner, Props: p, Action: &a}}
	}
	rail := func(id, typ, rule string, title map[string]any) []Block {
		return []Block{{ID: id, Type: typ, CardVariant: CardZeptoCompact, Props: map[string]any{"title": title}, DataRef: dyn(rule, "", 10)}}
	}
	switch key {
	case SlotPDPGallery:
		return []Block{{ID: "pdp-gallery", Type: BlockHeroCarousel, Props: map[string]any{"layout": "slider", "direction": "across", "autoplay_ms": 0, "zoom": false}}}
	case SlotCheckoutGoalBar:
		// Our own touch instead of a free-delivery bar: every order earns HL Coins.
		return []Block{withMascot(banner("coins", text("This order earns you HL Coins", "इस ऑर्डर पर HL कॉइन मिलेंगे", "या ऑर्डरवर HL कॉइन मिळतील"),
			text("Spend them on your next order", "अगले ऑर्डर पर खर्च करें", "पुढच्या ऑर्डरवर वापरा"), SduiAction{Type: ActDeeplink, Target: "/coins"})[0], "wallet")}
	case SlotCartRecommendations:
		return []Block{
			rail("similar", BlockHorizontalProductRail, "similar", text("Similar items", "मिलते-जुलते सामान", "सारख्या वस्तू"))[0],
			rail("for-you", BlockRecommendationRail, "for_you", text("You may also like", "आपको यह भी पसंद आ सकता है", "तुम्हाला हेही आवडेल"))[0],
		}
	case SlotExploreShelves:
		return exploreShelves(svcs)
	case SlotSupportTopBanner:
		return []Block{withMascot(banner("help", text("We are here 8 AM to 11 PM", "हम सुबह 8 से रात 11 तक हैं", "आम्ही सकाळी 8 ते रात्री 11 आहोत"),
			text("Most issues are solved in one reply", "ज़्यादातर समस्याएँ एक जवाब में हल", "बहुतेक समस्या एका उत्तरात सुटतात"), SduiAction{Type: ActDeeplink, Target: "/orders"})[0], "customer_support")}
	case SlotOffersTopBanner:
		return []Block{withMascot(banner("deals", text("Today's best prices near you", "आज आपके पास सबसे अच्छे दाम", "आज जवळपासच्या सर्वोत्तम किमती"), nil,
			SduiAction{Type: ActOpenScreen, Target: homeSlug})[0], "best_deals")}
	case SlotPLPBrandShelf:
		return []Block{{ID: "brands", Type: BlockBrandSpotlightRail, Props: map[string]any{"title": text("Shop by brand", "ब्रांड से खरीदें", "ब्रँडनुसार खरेदी")},
			DataRef: &DataRef{Kind: RefBrands, Limit: 12}}}
	case SlotCheckoutAddonsRail:
		return rail("addons", BlockHorizontalProductRail, "bought_together", text("Add to your order", "ऑर्डर में जोड़ें", "ऑर्डरमध्ये जोडा"))
	case SlotCheckoutPromoStrip:
		return banner("promo", text("Offers for you", "आपके लिए ऑफ़र", "तुमच्यासाठी ऑफर"), nil, SduiAction{Type: ActDeeplink, Target: "/offers"})
	case SlotPDPOfferStrip:
		return banner("offers", text("Offers on this item", "इस पर ऑफ़र", "यावर ऑफर"), nil, SduiAction{Type: ActDeeplink, Target: "/offers"})
	case SlotPDPFrequentlyBought:
		return rail("together", BlockRecommendationRail, "bought_together", text("Often bought together", "अक्सर साथ खरीदे जाते हैं", "सहसा एकत्र खरेदी"))
	case SlotPDPSimilarProducts:
		return rail("similar", BlockRecommendationRail, "similar", text("Similar items", "मिलते-जुलते सामान", "सारख्या वस्तू"))
	case SlotPLPTopBanner:
		return banner("aisle", text("Fresh deals in this aisle", "इस श्रेणी में नए ऑफ़र", "या विभागात नवीन ऑफर"), nil, SduiAction{Type: ActDeeplink, Target: "/offers"})
	case SlotPLPMidSponsored:
		return rail("featured", BlockHorizontalProductRail, "on_promotion", text("Featured", "विशेष", "विशेष"))
	case SlotSearchPreTrending:
		return rail("trending", BlockRecommendationRail, "trending", text("Trending near you", "आपके पास ट्रेंड में", "जवळपास ट्रेंडमध्ये"))
	case SlotSearchZeroResults:
		return rail("popular", BlockRecommendationRail, "bestsellers", text("Popular near you", "आपके पास लोकप्रिय", "जवळपास लोकप्रिय"))
	case SlotCartEmptyState:
		return []Block{withMascot(banner("empty", text("Your cart is waiting", "आपकी कार्ट खाली है", "तुमची कार्ट रिकामी आहे"),
			text("Fresh deals are a tap away", "ताज़ा ऑफ़र बस एक टैप दूर", "ताज्या ऑफर एका टॅपवर"), SduiAction{Type: ActOpenScreen, Target: homeSlug})[0], "empty_cart"),
			rail("popular", BlockRecommendationRail, "bestsellers", text("Popular near you", "आपके पास लोकप्रिय", "जवळपास लोकप्रिय"))[0]}
	case SlotPaymentWaitingCard:
		return []Block{withMascot(banner("waiting", text("Checking your payment", "भुगतान जाँच रहे हैं", "पेमेंट तपासत आहोत"),
			text("The store confirms it in a moment", "दुकान थोड़ी देर में पुष्टि करेगा", "दुकान लवकरच खात्री करेल"), SduiAction{Type: ActDeeplink, Target: "/orders"})[0], "loading_please_wait")}
	case SlotOrdersTopBanner:
		return []Block{withMascot(banner("again", text("Running low? Order again", "फिर से मँगाएँ", "पुन्हा मागवा"), nil,
			SduiAction{Type: ActDeeplink, Target: "/orders"})[0], "buy_again")}
	case SlotOrderDetailBottom:
		return []Block{withMascot(banner("help", text("Need help with this order?", "इस ऑर्डर में मदद चाहिए?", "या ऑर्डरसाठी मदत हवी?"),
			text("We reply in minutes", "हम मिनटों में जवाब देते हैं", "आम्ही काही मिनिटांत उत्तर देतो"), SduiAction{Type: ActDeeplink, Target: "/support"})[0], "customer_support")}
	case SlotAccountTopBanner:
		return []Block{withMascot(banner("refer", text("Invite friends, earn coins", "दोस्तों को बुलाएँ, कॉइन पाएँ", "मित्रांना बोलवा, कॉइन मिळवा"), nil,
			SduiAction{Type: ActDeeplink, Target: "/coins"})[0], "refer_earn")}
	case SlotWishlistBottomRail:
		return rail("more", BlockRecommendationRail, "for_you", text("You may also like", "आपको यह भी पसंद आ सकता है", "तुम्हाला हेही आवडेल"))
	case SlotCoinsBanner:
		return []Block{withMascot(banner("spend", text("Spend coins on your next order", "अगले ऑर्डर पर कॉइन खर्च करें", "पुढच्या ऑर्डरवर कॉइन वापरा"), nil,
			SduiAction{Type: ActOpenScreen, Target: homeSlug})[0], "wallet")}
	case SlotBookingBottomCard:
		return []Block{withMascot(banner("rate", text("Happy with the service?", "सेवा पसंद आई?", "सेवा आवडली?"),
			text("Book again in two taps", "दो टैप में फिर बुक करें", "दोन टॅपमध्ये पुन्हा बुक करा"), SduiAction{Type: ActDeeplink, Target: "/orders"})[0], "rate_review")}
	case SlotServicesTopBanner:
		return []Block{withMascot(banner("services", text("Done for you, near you", "आपके पास, आपके लिए", "तुमच्या जवळ, तुमच्यासाठी"),
			text("Verified local partners", "सत्यापित स्थानीय साथी", "सत्यापित स्थानिक भागीदार"), SduiAction{Type: ActDeeplink, Target: "/orders"})[0], "courier_service")}
	case SlotHomePopup:
		b := withMascot(banner("popup", text("Big Sale Days are here", "बिग सेल डेज़ आ गए", "बिग सेल डेज आले"),
			text("Early access to the best prices near you", "आपके पास सबसे अच्छे दामों पर जल्दी एक्सेस", "जवळच्या सर्वोत्तम किमतींवर लवकर प्रवेश"),
			SduiAction{Type: ActOpenScreen, Target: "festival/big-sale-days"})[0], "festive_sale")
		b.Props["cta"] = text("Shop the sale", "सेल देखें", "सेल पाहा")
		b.Props["variant"] = "popup"
		b.Props["frequency"] = "daily"
		return []Block{b}
	case SlotHomeTip:
		tip := []Block{withMascot(banner("tip", text("More than groceries", "किराने से ज़्यादा", "किराण्यापेक्षा जास्त"),
			text("Food, printing, salon and more: tap More", "खाना, प्रिंटिंग, सैलून और भी: More दबाएँ", "जेवण, प्रिंटिंग, सलून आणि बरेच: More दाबा"),
			SduiAction{Type: ActDeeplink, Target: "/explore"})[0], "waving_hello")}
		tip[0].Props["variant"] = "tip"
		return tip
	case SlotPLPTip:
		tip := []Block{withMascot(banner("tip", text("Spot the best value", "सबसे किफ़ायती चुनें", "सर्वोत्तम किंमत निवडा"),
			text("Open a product to compare its pack sizes", "पैक साइज़ की तुलना के लिए सामान खोलें", "पॅक आकारांची तुलना करण्यासाठी वस्तू उघडा"),
			SduiAction{Type: ActDeeplink, Target: "/offers"})[0], "best_deals")}
		tip[0].Props["variant"] = "tip"
		return tip
	case SlotNavMore:
		tile := withMascot(banner("more", text("Beyond groceries", "किराने से आगे", "किराण्यापलीकडे"),
			text("Food, services, printing and more near you", "आपके पास खाना, सेवाएँ, प्रिंटिंग और बहुत कुछ", "तुमच्या जवळ जेवण, सेवा, प्रिंटिंग आणि बरेच काही"),
			SduiAction{Type: ActDeeplink, Target: "/explore"})[0], "waving_hello")
		tile.Props["variant"] = "tip"
		tile.Props["tile_label"] = text("More", "और", "आणखी")
		tile.Props["include_services"] = true
		tile.Props["bg"], tile.Props["bg_end"] = "#6B00BE", "#E40068"
		pages := Block{ID: "pages", Type: BlockQuickActionStrip, Props: map[string]any{"actions": []any{
			map[string]any{"label": text("Big Sale Days", "बिग सेल डेज़", "बिग सेल डेज"), "mascot": "festive_sale", "action": act(ActOpenScreen, "festival/big-sale-days")},
			map[string]any{"label": text("Flash sale", "फ़्लैश सेल", "फ्लॅश सेल"), "mascot": "flash_sale", "action": act(ActOpenScreen, "campaign/flash-sale")},
		}}}
		return []Block{tile, pages}
	default: // SlotTrackingBottomCard
		return banner("more", text("Forgot something?", "कुछ भूल गए?", "काही विसरलात?"),
			text("Add it to a new order", "नए ऑर्डर में जोड़ें", "नवीन ऑर्डरमध्ये जोडा"), SduiAction{Type: ActOpenScreen, Target: homeSlug})
	}
}

// withMascot puts a mascot pose on a banner.
func withMascot(b Block, pose string) Block {
	b.Props["mascot"] = pose
	return b
}

// merchantBlocks is a store's default page (flagship adds a flash strip and deals).
func merchantBlocks(flagship bool) []Block {
	blocks := []Block{{ID: "header", Type: BlockMerchantHeaderCard, Props: map[string]any{}}}
	if flagship {
		blocks = append(blocks,
			Block{ID: "flash", Type: BlockCountdownFlashStrip, CardVariant: CardZeptoCompact,
				Props:   map[string]any{"title": text("Flash deals", "फ़्लैश ऑफ़र", "फ्लॅश ऑफर"), "ends_at": "2027-12-31T23:59:00+05:30"},
				DataRef: dyn("on_promotion", "", 10)},
			Block{ID: "savings", Type: BlockValueSavingsGrid, CardVariant: CardDmartValueBulk,
				Props: map[string]any{"title": text("Best value", "सबसे किफ़ायती", "सर्वोत्तम किंमत")}, DataRef: dyn("top_discount", "", 6)})
	}
	return append(blocks,
		Block{ID: "bestsellers", Type: BlockHorizontalProductRail, CardVariant: CardZeptoCompact,
			Props: map[string]any{"title": text("Our bestsellers", "हमारे सबसे ज़्यादा बिकने वाले", "आमची सर्वाधिक विक्री")}, DataRef: dyn("bestsellers", "", 12)},
		Block{ID: "all", Type: BlockProductGridSection, CardVariant: CardZeptoCompact,
			Props: map[string]any{"title": text("Everything in store", "दुकान का सारा सामान", "दुकानातील सर्व"), "columns": 3}, DataRef: dyn("newest", "", 40)},
	)
}
