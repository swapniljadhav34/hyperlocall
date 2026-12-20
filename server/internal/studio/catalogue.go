package studio

// BlockInfo describes one canonical block: what it may hold. The Studio console, the screen
// validation and the frozen contract (contracts/sdui_schema.json) all read it from here.
type BlockInfo struct {
	Type string `json:"type"`
	// DataRefKinds are the data_ref kinds the block accepts (empty: it holds no live items).
	DataRefKinds    []string `json:"data_ref_kinds"`
	DataRefRequired bool     `json:"data_ref_required"`
	// CardVariants are the card looks it may use (empty: it draws no cards).
	CardVariants        []string `json:"card_variants"`
	CardVariantRequired bool     `json:"card_variant_required"`
	TitleRequired       bool     `json:"title_required"`
	ActionRequired      bool     `json:"action_required"`
	// Rules limits a dynamic data_ref to these rules (empty: any dynamic rule).
	Rules []string `json:"rules,omitempty"`
	// Props names the block's own settings and whether each is required.
	Props []PropInfo `json:"props"`
}

// PropInfo is one setting of a block.
type PropInfo struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"` // text, int, time, list, media, action, bool
	Required bool   `json:"required"`
	Note     string `json:"note,omitempty"`
}

// blockProps are the block-specific settings (title and subtitle are allowed on every block).
var blockProps = map[string][]PropInfo{
	BlockHeroCarousel: {{"slides", "list", true, "1-20 of {media_id, bg? (#RRGGBB), title?, subtitle?, cta?, action}"},
		{"autoplay_ms", "int", false, "2000-10000"},
		{"layout", "text", false, "slider | cover_flow | peek | fade"},
		{"height", "text", false, "short | medium | tall"},
		{"corners", "text", false, "curved | rounded | square"},
		{"dots", "text", false, "light | dark | none"},
		{"blend_header", "bool", false, "true: as the page's first block it is drawn inside the header, which takes each slide's colour (bg, else the photo's)"}},
	BlockBentoSpotlightGrid:  {{"tiles", "list", true, "3-6 of {media_id, span? (1x1|2x1|1x2|2x2), title?, action}"}},
	BlockCategoryIconMatrix:  {{"columns", "int", false, "3-5"}, {"style", "text", false, "tiles | scroll | cards | glass"}},
	BlockCountdownFlashStrip: {{"ends_at", "time", true, "RFC 3339 with offset"}},
	BlockPricePointStrip:     {{"points", "list", true, "1-8 of {max_price_paise (1..10000000), label?}"}},
	BlockInlineContextBanner: {{"media_id", "media", false, "a media id, or a title"}},
	BlockQuickActionStrip:    {{"actions", "list", true, "2-8 of {label, icon_media_id?, action}"}},
	BlockProductGridSection:  {{"columns", "int", false, "2-3"}},
	BlockCustomSection:       {{"root", "lego", true, "one lego tree: {kind: one of LegoKinds, children?, data_ref?, style settings (width, height, pad, margin, bg_color, bg_end_color, bg_angle, bg_media_id, border_color, border_width, corner, shadow, text_color), …}"}},
	BlockMerchantHeaderCard: {{"size", "text", false, "compact | regular | tall"},
		{"cover_media_id", "media", false, "a photo of the shop drawn behind the card"}},
}

// BlockCatalogue lists the 14 canonical blocks in their fixed order.
func BlockCatalogue() []BlockInfo {
	out := make([]BlockInfo, 0, len(BlockTypes))
	for _, t := range BlockTypes {
		sp := blockSpecs[t]
		props := []PropInfo{{"title", "text", sp.titleReq, "LocalizedText or string, at most 60 letters"}, {"subtitle", "text", false, "LocalizedText or string"}}
		props = append(props, blockProps[t]...)
		b := BlockInfo{Type: t, DataRefKinds: nonNil(sp.refKinds), DataRefRequired: sp.refRequired, CardVariants: nonNil(sp.variants),
			CardVariantRequired: sp.variantReq, TitleRequired: sp.titleReq, ActionRequired: sp.actionReq, Rules: sp.rules, Props: props}
		out = append(out, b)
	}
	return out
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
