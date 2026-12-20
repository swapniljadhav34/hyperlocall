package studio

// The Studio's block settings form is built from this list: every setting of every block with its
// label, kind of control, choices, limits, example, note and usual value. Adding a setting here
// shows it in the Studio without a Studio update. A setting saved with its usual value blank
// ("" or empty words) means "the usual value" (see blanks.go).

// FieldOption is one choice of a choice field.
type FieldOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// FieldInfo is one setting of a block as the Studio form shows it.
type FieldInfo struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	// Kind is the control: choice, number, seconds (stored as milliseconds), toggle, colour, ink
	// (a words colour), picture, mascot, when, words, rupees (stored as paise), tap or list.
	Kind    string        `json:"kind"`
	Options []FieldOption `json:"options,omitempty"`
	// IntValues: the choice's values are saved as numbers.
	IntValues bool   `json:"int_values,omitempty"`
	Min       int    `json:"min,omitempty"`
	Max       int    `json:"max,omitempty"`
	Example   string `json:"example,omitempty"`
	Note      string `json:"note,omitempty"`
	// Default is the usual value written when the setting is left alone.
	Default any `json:"default"`
	// A list's items: their name, their fields and a new item's settings.
	One     string         `json:"one,omitempty"`
	Item    []FieldInfo    `json:"item,omitempty"`
	Starter map[string]any `json:"starter,omitempty"`
}

func opts(pairs ...string) []FieldOption {
	out := make([]FieldOption, 0, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		out = append(out, FieldOption{pairs[i], pairs[i+1]})
	}
	return out
}

func blankWords() map[string]any { return map[string]any{"en": "", "hi": "", "mr": ""} }

func openHome() map[string]any { return map[string]any{"type": ActOpenScreen, "target": "home"} }

var (
	cardSizeField = FieldInfo{Key: "card_size", Label: "Card size", Kind: "choice", Default: "medium",
		Options: opts("small", "Small (4 across)", "medium", "Medium (3 across)", "large", "Large (2 across)")}
	movement   = opts("static", "Still", "marquee", "Scrolls by itself (like a ticker)")
	tapField   = FieldInfo{Key: "action", Label: "When tapped, open", Kind: "tap", Default: openHome()}
	motionOpts = opts("none", "Still", "float", "Floats up and down", "pulse", "Pulses", "pop", "Pops in", "bounce", "Bounces in", "spin", "Spins in once")
)

// tileFields are the shared looks of small tiles: shape, size, colours, a picture behind each tile,
// the words colour and movement. [shape] is the usual shape.
func tileFields(shape string) []FieldInfo {
	return []FieldInfo{
		{Key: "tile_shape", Label: "Tile shape", Kind: "choice", Default: shape, Options: opts("rounded", "Rounded", "circle", "Circle", "square", "Square", "pill", "Pill", "none", "No tile (just the picture)")},
		{Key: "tile_size", Label: "Tile size", Kind: "choice", Default: "medium", Options: opts("small", "Small", "medium", "Medium", "large", "Large", "xl", "Extra large")},
		{Key: "tile_bg_color", Label: "Tile colour", Kind: "colour", Default: "", Note: "Empty: the usual soft colours."},
		{Key: "tile_bg_end_color", Label: "Tile gradient: second colour", Kind: "colour", Default: "", Note: "With a tile colour, each tile fades from the first colour to this one."},
		{Key: "tile_bg_media_id", Label: "Picture behind every tile", Kind: "picture", Default: "", Note: "A pattern or texture drawn behind each tile (png, webp, gif)."},
		{Key: "name_color", Label: "Words colour", Kind: "ink", Default: ""},
		{Key: "motion", Label: "Movement", Kind: "choice", Default: "none", Options: motionOpts},
	}
}

// blockFields are each block's own settings (title and subtitle are on every block).
var blockFields = map[string][]FieldInfo{
	BlockHeroCarousel: {
		{Key: "layout", Label: "How slides change", Kind: "choice", Default: "slider", Options: opts("slider", "Slide", "wipe", "Wipe in (next slides over)", "stack", "Stacked cards (top one flies off)", "fade", "Fade", "peek", "Next slide peeks in", "cover_flow", "Cover flow (3D)")},
		{Key: "direction", Label: "Which way they move", Kind: "choice", Default: "across", Options: opts("across", "Sideways", "down", "Up and down"), Note: "For Slide, Wipe in and Stacked cards."},
		{Key: "zoom", Label: "Slow zoom on each slide", Kind: "toggle", Default: false, Note: "Each photo grows a little while it shows."},
		{Key: "autoplay_ms", Label: "Seconds on each slide", Kind: "seconds", Min: 2, Max: 10, Example: "4", Default: 4000},
		{Key: "height", Label: "Height", Kind: "choice", Default: "medium", Options: opts("short", "Short", "medium", "Medium", "tall", "Tall")},
		{Key: "corners", Label: "Corners", Kind: "choice", Default: "rounded", Options: opts("curved", "Curved", "rounded", "Rounded", "square", "Square")},
		{Key: "dots", Label: "Page dots", Kind: "choice", Default: "light", Options: opts("light", "Light", "dark", "Dark", "none", "Hidden")},
		{Key: "blend_header", Label: "Blend into the top header", Kind: "toggle", Default: false, Note: "Only when it is the first block: the header takes each slide's colour."},
		{Key: "slides", Label: "Slides", Kind: "list", One: "slide", Min: 1, Max: 20, Default: []any{},
			Starter: map[string]any{"action": openHome()},
			Item: []FieldInfo{
				{Key: "media_id", Label: "Picture behind (photo, gif or video)", Kind: "picture", Default: ""},
				{Key: "bg", Label: "Colour behind it", Kind: "colour", Default: "", Note: "Empty: no colour, only the picture."},
				{Key: "bg_end_color", Label: "Gradient: second colour", Kind: "colour", Default: "", Note: "With a colour behind it, the slide fades from that colour to this one."},
				{Key: "fg_media_id", Label: "Picture in front (cut-out, sticker or gif)", Kind: "picture", Default: "", Note: "Drawn on top, on the side away from the words."},
				{Key: "mascot", Label: "Mascot", Kind: "mascot", Default: ""},
				{Key: "shade_color", Label: "Shade behind the words", Kind: "colour", Default: "", Note: "Empty: no shade. A dark shade helps light words read on a busy photo."},
				{Key: "title", Label: "Title", Kind: "words", Example: "Fresh deals today", Default: blankWords()},
				{Key: "subtitle", Label: "Second line", Kind: "words", Example: "Delivered in minutes", Default: blankWords()},
				{Key: "title_color", Label: "Words colour", Kind: "ink", Default: ""},
				{Key: "text_side", Label: "Words sit", Kind: "choice", Default: "left", Options: opts("left", "On the left", "center", "In the middle", "right", "On the right")},
				{Key: "cta", Label: "Button words", Kind: "words", Example: "Shop now", Default: blankWords()},
				{Key: "cta_bg_color", Label: "Button colour", Kind: "colour", Default: ""},
				{Key: "cta_text_color", Label: "Button words colour", Kind: "ink", Default: ""},
				tapField,
			}},
	},
	BlockBentoSpotlightGrid: {
		{Key: "layout", Label: "Layout", Kind: "choice", Default: "bento", Options: opts("bento", "Bento", "quilted", "Quilted")},
		{Key: "tiles", Label: "Tiles", Kind: "list", One: "tile", Min: 3, Max: 6, Default: []any{},
			Starter: map[string]any{"span": "1x1", "action": openHome()},
			Item: []FieldInfo{
				{Key: "media_id", Label: "Picture", Kind: "picture", Default: ""},
				{Key: "span", Label: "Size", Kind: "choice", Default: "1x1", Options: opts("1x1", "Small square", "2x1", "Wide", "1x2", "Tall", "2x2", "Big square")},
				{Key: "title", Label: "Title", Kind: "words", Example: "Snacks", Default: blankWords()},
				tapField,
			}},
	},
	BlockCategoryIconMatrix: append([]FieldInfo{
		{Key: "columns", Label: "Tiles in a row", Kind: "choice", IntValues: true, Default: 4, Options: opts("2", "2", "3", "3", "4", "4", "5", "5", "6", "6")},
		{Key: "style", Label: "Style", Kind: "choice", Default: "tiles", Options: opts("tiles", "Small tiles", "scroll", "One sideways row", "cards", "Big picture cards", "glass", "Frosted glass tiles")},
	}, append(tileFields("rounded"),
		FieldInfo{Key: "own_tiles", Label: "Change one category's tile", Kind: "list", One: "category", Min: 0, Max: 24, Default: []any{},
			Note: "Pick a category, then give it your own words, picture or colours. Categories not listed keep their own.",
			Item: []FieldInfo{
				{Key: "category_id", Label: "Category", Kind: "category", Default: ""},
				{Key: "label", Label: "Words instead of its name", Kind: "words", Example: "Fresh fruits", Default: blankWords()},
				{Key: "media_id", Label: "Picture instead of its own", Kind: "picture", Default: ""},
				{Key: "bg_media_id", Label: "Background picture", Kind: "picture", Default: ""},
				{Key: "bg_color", Label: "Tile colour", Kind: "colour", Default: ""},
				{Key: "bg_end_color", Label: "Gradient: second colour", Kind: "colour", Default: ""},
			}})...),
	BlockHorizontalProductRail: {
		cardSizeField,
		{Key: "style", Label: "Style", Kind: "choice", Default: "cards", Options: opts("cards", "Cards", "links", "Small shop links (for shops, under the banner)")},
	},
	BlockBuyAgainRail:       {cardSizeField},
	BlockRecommendationRail: {cardSizeField},
	BlockValueSavingsGrid:   {cardSizeField},
	BlockProductGridSection: {
		{Key: "columns", Label: "Items in a row", Kind: "choice", IntValues: true, Default: 3, Options: opts("2", "2", "3", "3", "4", "4", "5", "5")},
		{Key: "layout", Label: "Layout", Kind: "choice", Default: "grid", Options: opts("grid", "Even grid", "staggered", "Staggered (uneven heights)")},
		cardSizeField,
	},
	BlockCountdownFlashStrip: {
		{Key: "ends_at", Label: "Sale ends at", Kind: "when", Default: "", Note: "The clock counts down to this date and time."},
		cardSizeField,
	},
	BlockPricePointStrip: append(tileFields("rounded"),
		FieldInfo{Key: "points", Label: "Price points", Kind: "list", One: "price point", Min: 1, Max: 8, Default: []any{},
			Starter: map[string]any{"max_price_paise": 9900},
			Item: []FieldInfo{
				{Key: "max_price_paise", Label: "Up to (₹)", Kind: "rupees", Example: "99", Default: 9900},
				{Key: "label", Label: "Words (optional)", Kind: "words", Example: "Under 99", Note: `Empty shows "Under ₹99".`, Default: blankWords()},
				{Key: "media_id", Label: "Picture (optional)", Kind: "picture", Default: "", Note: "Drawn on the button (png, webp, gif)."},
				{Key: "bg_color", Label: "Colour", Kind: "colour", Default: "", Note: "Empty: the usual gradient."},
				{Key: "bg_end_color", Label: "Gradient: second colour", Kind: "colour", Default: ""},
				{Key: "text_color", Label: "Words colour", Kind: "ink", Default: ""},
			}}),
	BlockBrandSpotlightRail: append([]FieldInfo{
		{Key: "style", Label: "The row", Kind: "choice", Default: "static", Options: movement},
		{Key: "show_names", Label: "Show brand names", Kind: "toggle", Default: true},
	}, append(tileFields("circle"),
		FieldInfo{Key: "own_logos", Label: "Change one brand's logo", Kind: "list", One: "brand", Min: 0, Max: 24, Default: []any{},
			Note: "Pick a brand, then give it your own logo picture or words.",
			Item: []FieldInfo{
				{Key: "brand_id", Label: "Brand", Kind: "brand", Default: ""},
				{Key: "media_id", Label: "Logo picture", Kind: "picture", Default: ""},
				{Key: "label", Label: "Words instead of its name", Kind: "words", Example: "Desi Farm", Default: blankWords()},
				{Key: "bg_color", Label: "Tile colour", Kind: "colour", Default: ""},
			}})...),
	BlockInlineContextBanner: {
		{Key: "media_id", Label: "Picture or video", Kind: "picture", Default: "", Note: "A photo, an animated gif or webp, or a short mp4 video (plays muted on a loop)."},
		{Key: "mascot", Label: "Mascot", Kind: "mascot", Default: "", Note: "Our mascot in a pose, drawn on the banner."},
		{Key: "cta", Label: "Button words", Kind: "words", Example: "Shop the sale", Default: blankWords(), Note: `Empty: no button. The button opens "When tapped".`},
		{Key: "variant", Label: "Kind of banner", Kind: "choice", Default: "inline", Options: opts("inline", "In the page", "campaign_header", "Top of a campaign page", "popup", "Popup over the page", "tip", "Small tip card")},
		{Key: "frequency", Label: "How often the popup shows", Kind: "choice", Default: "once", Options: opts("once", "Once ever", "daily", "Once a day", "every_visit", "Every time the page opens"), Note: `Only for "Popup over the page".`},
		{Key: "style", Label: "Movement", Kind: "choice", Default: "static", Options: movement},
		{Key: "bg", Label: "Background colour", Kind: "colour", Default: ""},
		{Key: "bg_end", Label: "Gradient: second colour", Kind: "colour", Default: "", Note: "With a background colour, the banner fades from the first colour to this one."},
		{Key: "title_color", Label: "Title colour", Kind: "ink", Default: ""},
		{Key: "cta_bg", Label: "Button colour", Kind: "colour", Default: ""},
		{Key: "cta_text_color", Label: "Button words colour", Kind: "ink", Default: ""},
		{Key: "tile_label", Label: "Small tile words", Kind: "words", Example: "New", Default: blankWords()},
		{Key: "tile_sublabel", Label: "Small tile second line", Kind: "words", Example: "Today only", Default: blankWords()},
		{Key: "include_services", Label: "Also show bookable services", Kind: "toggle", Default: false},
		{Key: "enter", Label: "How it appears", Kind: "choice", Default: "fade", Options: opts("none", "Just there", "fade", "Fades in", "slide_up", "Slides up", "zoom", "Zooms in", "bounce", "Bounces in")},
		{Key: "motion", Label: "Mascot and picture movement", Kind: "choice", Default: "float", Options: motionOpts},
	},
	BlockQuickActionStrip: {
		// tile looks are added in init below.
		{Key: "actions", Label: "Shortcut buttons", Kind: "list", One: "button", Min: 2, Max: 8, Default: []any{},
			Starter: map[string]any{"label": map[string]any{"en": "New", "hi": "", "mr": ""}, "action": openHome()},
			Item: []FieldInfo{
				{Key: "label", Label: "Words", Kind: "words", Example: "Offers", Default: blankWords()},
				{Key: "icon_media_id", Label: "Picture instead of the icon", Kind: "picture", Default: "", Note: "Your own png, webp or gif replaces the drawn icon."},
				{Key: "bg_color", Label: "Button colour", Kind: "colour", Default: ""},
				{Key: "bg_end_color", Label: "Gradient: second colour", Kind: "colour", Default: ""},
				tapField,
			}},
	},
	BlockMerchantHeaderCard: {
		{Key: "size", Label: "Size", Kind: "choice", Default: "regular", Options: opts("compact", "Compact (name and rating)", "regular", "Regular (with details)", "tall", "Tall (with a cover photo)")},
		{Key: "cover_media_id", Label: "Cover photo", Kind: "picture", Default: ""},
	},
}

// FieldLabels are the plain names the Studio form shows for data sources, smart lists, card
// designs and orders.
var FieldLabels = map[string][]FieldOption{
	"sources": opts(
		RefDynamic, "A smart list (bestsellers, newest…)",
		"product", "Products I pick",
		"sku", "Products I pick (best nearby offer)",
		"category", "Products of one category",
		"brand", "Products of one brand",
		"tag", "Products with a #tag",
		"collection", "A saved list of products",
		"categories", "Categories (as tiles)",
		"stores", "Shops",
		"brands", "Brands",
		RefServiceProvider, "Bookable services",
	),
	"rules": opts(
		"bestsellers", "Everyone's favourites", "newest", "New arrivals", "ending_soon", "Ending soon",
		"for_you", "Picked for you", "trending", "Trending now", "on_promotion", "On offer",
		"top_discount", "Biggest discounts", "low_price", "Lowest prices",
		"buy_again", "Buy again (their past orders)", "bought_together", "Bought together", "similar", "Similar items",
		"back_in_stock", "Back in stock", "clearance", "Clearance",
	),
	// blocks are the everyday names of the ready-made blocks.
	"blocks": opts(
		BlockHeroCarousel, "Sliding banner", BlockBentoSpotlightGrid, "Picture tiles", BlockCategoryIconMatrix, "Category tiles",
		BlockHorizontalProductRail, "Product row", BlockCountdownFlashStrip, "Sale timer", BlockPricePointStrip, "Price buttons",
		BlockInlineContextBanner, "Banner / Popup", BlockQuickActionStrip, "Shortcut buttons", BlockMerchantHeaderCard, "Shop header",
		BlockCustomSection, "Build your own", BlockProductGridSection, "Product grid", BlockRecommendationRail, "Suggestions row",
		BlockBuyAgainRail, "Buy again row", BlockValueSavingsGrid, "Savings grid", BlockBrandSpotlightRail, "Brand row",
	),
	// legos are the everyday names of the legos.
	"legos": opts(
		"container", "Box", "text", "Text", "picture", "Picture", "button", "Button", "product_card", "Product card",
		"product_rail", "Product row", "grid", "Grid", "pager", "Sliding banner", "list", "List", "tabs", "Tabs",
		"search", "Search box", "input", "Type box", "chips", "Chips", "spacer", "Space", "mascot", "Mascot",
		"badge", "Badge", "divider", "Line", "timer", "Sale timer", "category_tile", "Category tiles", "shop_card", "Shop cards",
		"brand_logo", "Brand logos", "item_photo", "Item photo", "item_name", "Item name", "item_pack", "Pack size",
		"item_price", "Price", "item_mrp", "Crossed-out MRP", "item_discount", "Discount badge", "add_button", "Add button",
	),
	"cards": opts(
		"zepto_compact", "Compact (photo, price, Add)", "dmart_value_bulk", "Value (shows savings)",
		"flipkart_spec", "Details (key facts)", "fashion_portrait", "Tall photo (fashion)",
		"subscription_item", "Daily delivery", "service_package", "Service package",
	),
	"sorts": opts(
		"", "Usual order", "popular", "Most popular", "newest", "Newest first", "price_low", "Cheapest first",
		"price_high", "Dearest first", "discount", "Biggest discount first", "rating", "Best rated first",
		"fastest", "Fastest delivery first",
	),
}

// BlockFields is every block's form: title and subtitle, then its own settings.
func BlockFields() map[string][]FieldInfo {
	out := make(map[string][]FieldInfo, len(BlockTypes))
	for _, t := range BlockTypes {
		f := []FieldInfo{
			{Key: "title", Label: "Title", Kind: "words", Example: "Festive deals", Default: blankWords()},
			{Key: "subtitle", Label: "Second line", Kind: "words", Example: "Up to 40% off sweets", Default: blankWords()},
		}
		out[t] = append(f, blockFields[t]...)
	}
	return out
}

// boxFields are the box drawn around any block: its background (a colour, a gradient or a
// picture), the space inside and outside it, corners, a border and a shadow. Left alone, the block
// looks as it always did.
var boxFields = []FieldInfo{
	{Key: "box_bg_color", Label: "Background colour", Kind: "colour", Default: "", Note: "Empty: no background."},
	{Key: "box_bg_end_color", Label: "Background gradient: second colour", Kind: "colour", Default: "", Note: "With a background colour, it fades from the first colour to this one."},
	{Key: "box_bg_media_id", Label: "Background picture", Kind: "picture", Default: "", Note: "A photo, pattern or gif behind the whole block (png, webp, gif)."},
	{Key: "box_pad", Label: "Space inside", Kind: "number", Min: 0, Max: BoxMaxSpace, Default: 0},
	{Key: "box_margin", Label: "Space outside", Kind: "number", Min: 0, Max: BoxMaxSpace, Default: 0},
	{Key: "box_corner", Label: "Corner roundness", Kind: "number", Min: 0, Max: BoxMaxCorner, Default: 0},
	{Key: "box_border_color", Label: "Border colour", Kind: "colour", Default: ""},
	{Key: "box_border", Label: "Border width", Kind: "number", Min: 0, Max: BoxMaxBorder, Default: 0},
	{Key: "box_shadow", Label: "Shadow", Kind: "choice", Default: "none", Options: opts("none", "None", "soft", "Soft", "strong", "Strong")},
}

func init() {
	// Shortcut buttons share the tile looks, before their list of buttons.
	blockFields[BlockQuickActionStrip] = append(tileFields("rounded"), blockFields[BlockQuickActionStrip]...)
	// Every block can sit in its own box ("Build your own" styles its pieces instead).
	for _, t := range BlockTypes {
		if t == BlockCustomSection {
			continue
		}
		blockFields[t] = append(blockFields[t], boxFields...)
	}
}
