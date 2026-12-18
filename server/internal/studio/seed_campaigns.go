package studio

// Seeded campaigns: ready pages for the kinds of sale the business runs (price-cap stores, flash
// sales, big sale days, festivals, combos, brand weeks, launches, clearance, monthly ration,
// welcome offers, category days, weekend and payday specials, gifting, services weeks). Each is
// also a Studio template, so marketing clones one, changes the copy and dates, and schedules it.
// Every page opens with a campaign header (its palette's gradient and a mascot pose) and lists
// live items through data refs with campaign filters (price caps, minimum discount).

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5"
)

// seedCampaign is one seeded campaign page.
type seedCampaign struct {
	kind, slug, name string
	theme            ThemeSpec
	blocks           []Block
}

// priceCaps are the price-cap stores ("everything under ₹99").
var priceCaps = []int64{4900, 9900, 19900, 49900}

// campaignHeader is the top banner of a campaign page: copy, a mascot pose and where a tap goes.
func campaignHeader(title, sub map[string]any, pose string, a SduiAction) Block {
	return Block{ID: "header", Type: BlockInlineContextBanner, Props: map[string]any{"title": title, "subtitle": sub, "mascot": pose,
		"variant": "campaign_header"}, Action: &a}
}

// pricePoints is the strip of price-cap stores, each opening its own page.
func pricePoints() Block {
	pts := make([]any, len(priceCaps))
	for i, p := range priceCaps {
		pts[i] = map[string]any{"max_price_paise": p, "action": act(ActOpenScreen, capSlug(p))}
	}
	return Block{ID: "price-caps", Type: BlockPricePointStrip, Props: map[string]any{"title": text("Shop by budget", "बजट के हिसाब से", "बजेटनुसार"),
		"points": pts}}
}

func capSlug(p int64) string { return "campaign/under-" + strconv.FormatInt(p/100, 10) }

// filtered is a product list narrowed by campaign filters.
func filtered(rule, vertical string, limit int, f func(*DataRef)) *DataRef {
	r := dyn(rule, vertical, limit)
	f(r)
	return r
}

// campaigns are the seeded campaign pages. keys are the services that exist and soldAs how each sells.
func campaigns(svcs []seedService) []seedCampaign {
	has := map[string]seedService{}
	for _, s := range svcs {
		has[s.key] = s
	}
	self := func(slug string) SduiAction { return SduiAction{Type: ActOpenScreen, Target: slug} }
	grid := func(id string, title map[string]any, card string, r *DataRef) Block {
		return Block{ID: id, Type: BlockProductGridSection, CardVariant: card, Props: map[string]any{"title": title, "columns": 3, "layout": "grid"}, DataRef: r}
	}
	railB := func(id string, title map[string]any, card string, r *DataRef) Block {
		return Block{ID: id, Type: BlockHorizontalProductRail, CardVariant: card, Props: map[string]any{"title": title}, DataRef: r}
	}
	flash := func(ends string, r *DataRef) Block {
		return Block{ID: "flash", Type: BlockCountdownFlashStrip, CardVariant: CardZeptoCompact,
			Props: map[string]any{"title": text("Ends soon", "जल्द ख़त्म", "लवकरच संपेल"), "ends_at": ends}, DataRef: r}
	}
	var out []seedCampaign

	// Price-cap stores. Copy never types a price: "{cap}" is drawn by the app from cap_paise.
	for _, p := range priceCaps {
		slug := capSlug(p)
		head := campaignHeader(text("Everything under {cap}", "सब कुछ {cap} से कम", "सर्व काही {cap} पेक्षा कमी"),
			text("Fresh picks, small prices", "छोटी क़ीमत, बड़ी पसंद", "कमी किंमत, मोठी निवड"), "best_deals", self(slug))
		head.Props["cap_paise"] = p
		all := grid("all", text("All under {cap}", "{cap} से कम सब", "{cap} पेक्षा कमी सर्व"), CardZeptoCompact,
			filtered("low_price", "", 40, func(r *DataRef) { r.MaxPricePaise = p }))
		all.Props["cap_paise"] = p
		out = append(out, seedCampaign{KindCampaign, slug, "Under " + strconv.FormatInt(p/100, 10) + " store", ThemeSpec{PresetID: "hl_yellow_red"}, []Block{
			head,
			pricePoints(),
			railB("deals", text("Biggest discounts", "सबसे बड़ी छूट", "सर्वात मोठी सूट"), CardZeptoCompact,
				filtered("top_discount", "", 12, func(r *DataRef) { r.MaxPricePaise = p })),
			all,
		}})
	}

	// Flash sale.
	out = append(out, seedCampaign{KindCampaign, "campaign/flash-sale", "Flash sale", ThemeSpec{PresetID: "hl_pink_violet"}, []Block{
		campaignHeader(text("Flash sale", "फ़्लैश सेल", "फ्लॅश सेल"), text("Prices drop for a few hours only", "कुछ घंटों के लिए कम दाम", "काही तासांसाठी कमी दर"),
			"flash_sale", self("campaign/flash-sale")),
		flash("2027-12-31T23:59:00+05:30", filtered("top_discount", "", 12, func(r *DataRef) { r.MinDiscountBP = 2000 })),
		grid("all", text("All flash deals", "सभी फ़्लैश ऑफ़र", "सर्व फ्लॅश ऑफर"), CardZeptoCompact,
			filtered("top_discount", "", 40, func(r *DataRef) { r.MinDiscountBP = 1000 })),
	}})

	// Big sale days: a multi-day sale with early access, every category, half price and more.
	bigBlocks := []Block{
		campaignHeader(text("Big Sale Days", "बिग सेल डेज़", "बिग सेल डेज"), text("The biggest prices drops of the season", "सीज़न की सबसे बड़ी छूट", "हंगामातील सर्वात मोठी सूट"),
			"festive_sale", self("festival/big-sale-days")),
		flash("2027-12-31T23:59:00+05:30", filtered("top_discount", "", 12, func(r *DataRef) { r.MinDiscountBP = 3000 })),
		pricePoints(),
		railB("half", text("50% off and more", "50% या ज़्यादा छूट", "50% किंवा जास्त सूट"), CardZeptoCompact,
			filtered("top_discount", "", 12, func(r *DataRef) { r.MinDiscountBP = 5000 })),
		{ID: "brands", Type: BlockBrandSpotlightRail, Props: map[string]any{"title": text("Brand deals", "ब्रांड ऑफ़र", "ब्रँड ऑफर"), "style": "marquee"},
			DataRef: &DataRef{Kind: RefBrands, Limit: 12}},
	}
	for _, k := range []string{"electronics", "fashion", "home"} {
		if s, ok := has[k]; ok {
			card := map[string]string{"electronics": CardFlipkartSpec, "fashion": CardFashionPortrait}[k]
			if card == "" {
				card = CardZeptoCompact
			}
			bigBlocks = append(bigBlocks, railB("deals-"+k, text(s.name.EN+" deals", s.name.HI+" ऑफ़र", s.name.MR+" ऑफर"), card,
				filtered("top_discount", k, 12, func(r *DataRef) {})))
		}
	}
	bigBlocks = append(bigBlocks, Block{ID: "all", Type: BlockProductGridSection, CardVariant: CardZeptoCompact,
		Props:   map[string]any{"title": text("Everything on sale", "सेल पर सब कुछ", "सेलवरील सर्व"), "columns": 2, "layout": "staggered"},
		DataRef: filtered("top_discount", "", 40, func(r *DataRef) {})})
	out = append(out, seedCampaign{KindFestival, "festival/big-sale-days", "Big Sale Days", ThemeSpec{PresetID: "big_sale_days"}, bigBlocks})

	// Festival hubs.
	for _, f := range []struct{ slug, preset, en, hi, mr string }{
		{"diwali", "diwali", "Diwali", "दिवाली", "दिवाळी"},
		{"holi", "holi", "Holi", "होली", "होळी"},
		{"eid", "eid", "Eid", "ईद", "ईद"},
		{"christmas", "christmas", "Christmas", "क्रिसमस", "ख्रिसमस"},
		{"raksha-bandhan", "raksha_bandhan", "Raksha Bandhan", "रक्षा बंधन", "रक्षाबंधन"},
		{"navratri", "navratri", "Navratri", "नवरात्रि", "नवरात्री"},
	} {
		slug := "festival/" + f.slug
		out = append(out, seedCampaign{KindFestival, slug, f.en, ThemeSpec{PresetID: f.preset}, []Block{
			campaignHeader(text(f.en+" store", f.hi+" स्टोर", f.mr+" स्टोअर"), text("Gifts, sweets and everything festive", "तोहफ़े, मिठाई और त्योहार का सामान", "भेटवस्तू, मिठाई आणि सणाचे सर्व"),
				"festive_sale", self(slug)),
			flash("2027-12-31T23:59:00+05:30", filtered("top_discount", "", 12, func(r *DataRef) { r.MinDiscountBP = 1500 })),
			railB("gifts", text("Gifts they'll love", "पसंद आने वाले तोहफ़े", "आवडतील अशा भेटवस्तू"), CardFashionPortrait, dyn("newest", "", 12)),
			grid("all", text(f.en+" specials", f.hi+" स्पेशल", f.mr+" स्पेशल"), CardZeptoCompact, dyn("top_discount", "", 40)),
		}})
	}

	// Combos, brand week, launches, clearance, ration, welcome, weekend, payday, gifting.
	simple := []struct {
		slug, name, preset, pose string
		title, sub               map[string]any
		rule                     string
		card                     string
		f                        func(*DataRef)
	}{
		{"campaign/combo-deals", "Buy 1 get 1 and combos", "hl_cyan_magenta", "offers_coupons", text("Buy 1 get 1 and combos", "1 के साथ 1 फ्री और कॉम्बो", "1 वर 1 फ्री आणि कॉम्बो"),
			text("More in every basket", "हर टोकरी में ज़्यादा", "प्रत्येक टोपलीत जास्त"), "on_promotion", CardZeptoCompact, func(r *DataRef) {}},
		{"campaign/brand-week", "Brand week", "hl_mint_indigo", "best_deals", text("Brand week", "ब्रांड वीक", "ब्रँड वीक"),
			text("Top brands, best prices", "टॉप ब्रांड, बेहतरीन दाम", "टॉप ब्रँड, सर्वोत्तम दर"), "top_discount", CardZeptoCompact, func(r *DataRef) {}},
		{"campaign/new-launches", "New launches", "hl_cyan_magenta", "pre_order", text("Just launched", "अभी लॉन्च हुआ", "नुकतेच आले"),
			text("Be the first to try", "सबसे पहले आज़माएँ", "सर्वात आधी वापरा"), "newest", CardFlipkartSpec, func(r *DataRef) {}},
		{"campaign/clearance", "Clearance", "hl_yellow_red", "out_of_stock", text("Last chance", "आख़िरी मौक़ा", "शेवटची संधी"),
			text("Clearance prices while stocks last", "स्टॉक रहने तक क्लीयरेंस दाम", "साठा असेपर्यंत क्लिअरन्स दर"), "top_discount", CardZeptoCompact, func(r *DataRef) { r.MinDiscountBP = 3000 }},
		{"campaign/monthly-ration", "Monthly ration", "hl_mint_indigo", "bulk_order", text("Monthly ration, bigger savings", "महीने का राशन, ज़्यादा बचत", "महिन्याचे रेशन, जास्त बचत"),
			text("Stock up on family packs", "फ़ैमिली पैक लें", "फॅमिली पॅक घ्या"), "low_price", CardDmartValueBulk, func(r *DataRef) {}},
		{"campaign/welcome", "Welcome offers", "hl_pink_violet", "login_welcome", text("Welcome to HyperLocall", "HyperLocall में स्वागत है", "HyperLocall मध्ये स्वागत"),
			text("Offers for your first order", "पहले ऑर्डर पर ऑफ़र", "पहिल्या ऑर्डरवर ऑफर"), "top_discount", CardZeptoCompact, func(r *DataRef) {}},
		{"campaign/weekend-specials", "Weekend specials", "hl_cyan_magenta", "promo_applied", text("Weekend specials", "वीकेंड स्पेशल", "वीकेंड स्पेशल"),
			text("Treats for the weekend", "वीकेंड के लिए ख़ास", "वीकेंडसाठी खास"), "top_discount", CardZeptoCompact, func(r *DataRef) {}},
		{"campaign/payday", "Payday sale", "hl_mint_indigo", "promo_applied", text("Payday sale", "पे-डे सेल", "पे-डे सेल"),
			text("Stock up, save more", "भरकर लें, ज़्यादा बचाएँ", "भरून घ्या, जास्त वाचवा"), "top_discount", CardDmartValueBulk, func(r *DataRef) {}},
		{"campaign/gifting", "Gifting", "hl_pink_violet", "send_as_gift", text("Gifts for every occasion", "हर मौक़े के तोहफ़े", "प्रत्येक प्रसंगासाठी भेटवस्तू"),
			text("Delivered to their door", "उनके दरवाज़े तक", "त्यांच्या दारात"), "newest", CardFashionPortrait, func(r *DataRef) {}},
	}
	for _, c := range simple {
		out = append(out, seedCampaign{KindCampaign, c.slug, c.name, ThemeSpec{PresetID: c.preset}, []Block{
			campaignHeader(c.title, c.sub, c.pose, self(c.slug)),
			railB("top", text("Top picks", "टॉप पसंद", "टॉप निवड"), c.card, filtered(c.rule, "", 12, c.f)),
			grid("all", text("Shop all", "सब देखें", "सर्व पाहा"), c.card, filtered(c.rule, "", 40, c.f)),
		}})
	}

	// Category days.
	for _, d := range []struct{ key, pose, card string }{
		{"fashion", "fashion_store", CardFashionPortrait}, {"electronics", "electronics_store", CardFlipkartSpec},
		{"home", "home_decor", CardZeptoCompact}, {"grooming", "beauty_store", CardZeptoCompact},
		{"stationery_toys", "toy_store", CardZeptoCompact}, {"pet_care", "pet_store", CardZeptoCompact},
	} {
		s, ok := has[d.key]
		if !ok || s.soldAs != "product" {
			continue
		}
		slug := "campaign/" + d.key + "-days"
		out = append(out, seedCampaign{KindCampaign, slug, s.name.EN + " days", ThemeSpec{PresetID: "hl_cyan_magenta"}, []Block{
			campaignHeader(text(s.name.EN+" days", s.name.HI+" डेज़", s.name.MR+" डेज"), text("The best of "+s.name.EN+" near you", "आपके पास बेहतरीन "+s.name.HI, "जवळपास सर्वोत्तम "+s.name.MR),
				d.pose, SduiAction{Type: ActOpenService, Target: d.key, ServiceKey: d.key}),
			{ID: "categories", Type: BlockCategoryIconMatrix, Props: map[string]any{"columns": 4}, DataRef: &DataRef{Kind: RefCategories, Vertical: d.key, Limit: 8}},
			railB("deals", text("Top deals", "बेहतरीन ऑफ़र", "सर्वोत्तम ऑफर"), d.card, dyn("top_discount", d.key, 12)),
			{ID: "all", Type: BlockProductGridSection, CardVariant: d.card, Props: map[string]any{"title": text("Shop all", "सब देखें", "सर्व पाहा"), "columns": 2,
				"layout": "staggered"}, DataRef: dyn("newest", d.key, 40)},
		}})
	}

	// Services week: every bookable service.
	var svcBlocks []Block
	for _, s := range svcs {
		if s.soldAs != "booking" || len(svcBlocks) >= 6 {
			continue
		}
		svcBlocks = append(svcBlocks, Block{ID: "svc-" + s.key, Type: BlockHorizontalProductRail, CardVariant: CardServicePackage, ServiceKey: s.key,
			Props: map[string]any{"title": text(s.name.EN, s.name.HI, s.name.MR)}, DataRef: &DataRef{Kind: RefServiceProvider, Vertical: s.key, Limit: 10}})
	}
	if len(svcBlocks) > 0 {
		out = append(out, seedCampaign{KindCampaign, "campaign/services-week", "Services week", ThemeSpec{PresetID: "hl_mint_indigo"},
			append([]Block{campaignHeader(text("Services week", "सर्विस वीक", "सर्व्हिस वीक"), text("Salon, cleaning and repairs at home", "घर पर सैलून, सफ़ाई और मरम्मत", "घरी सलून, स्वच्छता आणि दुरुस्ती"),
				"home_cleaning", SduiAction{Type: ActDeeplink, Target: "/orders"})}, svcBlocks...)})
	}
	return out
}

// seedTemplate saves a campaign as a Studio template unless one with its name exists.
func seedTemplate(ctx context.Context, tx pgx.Tx, c seedCampaign) (bool, error) {
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM studio_templates WHERE name = $1)`, c.name).Scan(&exists); err != nil || exists {
		return false, err
	}
	body, err := json.Marshal(DocBody{Name: c.name, ThemeSpec: c.theme, Blocks: c.blocks})
	if err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO studio_templates (name, doc_kind, doc, created_by) VALUES ($1, $2, $3, $4)`, c.name, c.kind, body, seedActor); err != nil {
		return false, fmt.Errorf("template %s: %w", c.name, err)
	}
	return true, nil
}
