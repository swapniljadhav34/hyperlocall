package studio

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"hyperlocall/internal/httpx"
)

var testServices = []seedService{
	{key: "essentials", soldAs: "product", name: LocalizedText{EN: "Essentials"}},
	{key: "grocery", soldAs: "product", name: LocalizedText{EN: "Grocery", HI: "किराना", MR: "किराणा"}},
	{key: "fashion", soldAs: "product", name: LocalizedText{EN: "Fashion"}},
	{key: "electronics", soldAs: "product", name: LocalizedText{EN: "Electronics & Appliances"}},
	{key: "salon", soldAs: "booking", name: LocalizedText{EN: "Salon at home"}},
	{key: "parcel", soldAs: "logistics", name: LocalizedText{EN: "Parcel"}},
}

func testKeys() map[string]bool {
	m := map[string]bool{}
	for _, s := range testServices {
		m[s.key] = true
	}
	return m
}

const testStore = "6f1c1a2e-1111-4222-8333-944455556666"

func errCode(err error) string {
	var e *httpx.Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

func TestSeededDocsValidate(t *testing.T) {
	keys := testKeys()
	check := func(kind, scope, slug string, body DocBody) {
		t.Helper()
		if err := Validate(kind, slug, scope, &body, keys); err != nil {
			t.Errorf("%s %s: %v", kind, slug, err)
		}
	}
	check(KindGlobalHome, ScopeGlobal, homeSlug, DocBody{Blocks: homeBlocks(testServices)})
	for _, s := range testServices {
		check(KindVerticalHome, ScopeGlobal, verticalSlugPrefix+s.key, DocBody{Blocks: verticalBlocks(s)})
	}
	for _, key := range SlotKeys {
		check(KindHybridSlot, ScopeGlobal, key, DocBody{Blocks: slotBlocks(key, testServices)})
	}
	check(KindMerchantStore, testStore, homeSlug, DocBody{Blocks: merchantBlocks(false)})
	check(KindMerchantFlagship, testStore, "flagship", DocBody{Blocks: merchantBlocks(true)})
	tabs := []NavTab{{ServiceKey: homeTabKey, Label: LocalizedText{EN: "All"}, PaletteID: Palettes[0].ID}}
	for i, s := range testServices {
		tabs = append(tabs, NavTab{ServiceKey: s.key, Label: LocalizedText{EN: "Tab " + s.key}, PaletteID: Palettes[i+1].ID})
	}
	check(KindNavTabs, ScopeGlobal, navTabsSlug, DocBody{Tabs: tabs})
}

// mediaBlocks are the two picture blocks; the seed adds them only once pictures are uploaded.
func mediaBlocks() []Block {
	slide := func(id string) map[string]any {
		return map[string]any{"media_id": id, "title": "Diwali sale", "action": map[string]any{"type": ActOpenTag, "target": "diwali"}}
	}
	return []Block{
		{ID: "hero", Type: BlockHeroCarousel, Props: map[string]any{"slides": []any{slide("0b1c1a2e-1111-4222-8333-944455550001"), slide("0b1c1a2e-1111-4222-8333-944455550002")}, "autoplay_ms": 4000}},
		{ID: "bento", Type: BlockBentoSpotlightGrid, Props: map[string]any{"tiles": []any{slide("0b1c1a2e-1111-4222-8333-944455550001"), slide("0b1c1a2e-1111-4222-8333-944455550002"),
			map[string]any{"media_id": "0b1c1a2e-1111-4222-8333-944455550003", "span": "2x1", "action": map[string]any{"type": ActOpenCategory, "target": "12"}}}}},
	}
}

func TestMediaBlocksValidate(t *testing.T) {
	b := DocBody{Blocks: mediaBlocks()}
	if err := Validate(KindCampaign, "diwali", ScopeGlobal, &b, testKeys()); err != nil {
		t.Fatal(err)
	}
	b = DocBody{Blocks: mediaBlocks()[:1]}
	b.Blocks[0].Props["slides"] = []any{map[string]any{"title": "no picture"}}
	if err := Validate(KindCampaign, "diwali", ScopeGlobal, &b, testKeys()); errCode(err) != "bad_doc" {
		t.Errorf("slide without media: %v", err)
	}
}

func TestSeedCoversEveryBlockAndVariant(t *testing.T) {
	seenBlock, seenCard := map[string]bool{}, map[string]bool{}
	collect := func(bs []Block) {
		for _, b := range bs {
			seenBlock[b.Type] = true
			if b.CardVariant != "" {
				seenCard[b.CardVariant] = true
			}
		}
	}
	collect(homeBlocks(testServices))
	for _, s := range testServices {
		collect(verticalBlocks(s))
	}
	for _, k := range SlotKeys {
		collect(slotBlocks(k, testServices))
	}
	collect(merchantBlocks(false))
	collect(merchantBlocks(true))
	collect(mediaBlocks())
	for _, b := range BlockTypes {
		// Custom sections are built by the Studio team from legos; the default pages use none.
		if !seenBlock[b] && b != BlockCustomSection {
			t.Errorf("no seeded doc uses block %s", b)
		}
	}
	// The default pages use one card design throughout (owner's decision, 2026-12-16); the other
	// variants stay valid for docs the Studio team builds.
	for _, c := range []string{CardZeptoCompact} {
		if !seenCard[c] {
			t.Errorf("no seeded doc uses card %s", c)
		}
	}
}

func TestCanonicalLists(t *testing.T) {
	if len(BlockTypes) != 15 {
		t.Errorf("%d block types, want 15", len(BlockTypes))
	}
	for _, v := range []string{"zepto_compact", "dmart_value_bulk", "flipkart_spec", "fashion_portrait", "service_package", "subscription_item"} {
		if !contains(CardVariants, v) {
			t.Errorf("card variant %s missing", v)
		}
	}
	if len(DocKinds) != 8 {
		t.Errorf("%d doc kinds, want 8", len(DocKinds))
	}
	if len(SlotKeys) != 30 {
		t.Errorf("%d slot keys, want 30", len(SlotKeys))
	}
	for _, k := range SlotKeys {
		if !strings.HasPrefix(k, "slot:") {
			t.Errorf("slot key %s", k)
		}
	}
	if got := BlockCatalogue(); len(got) != 15 || got[0].Type != BlockTypes[0] {
		t.Errorf("catalogue = %d blocks", len(got))
	}
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func TestValidateRefusals(t *testing.T) {
	keys := testKeys()
	good := func() DocBody {
		return DocBody{Blocks: []Block{{ID: "grid", Type: BlockProductGridSection, CardVariant: CardZeptoCompact,
			Props: map[string]any{"title": "Fresh picks"}, DataRef: &DataRef{Kind: RefDynamic, Rule: "bestsellers"}}}}
	}
	cases := []struct {
		name              string
		kind, scope, slug string
		edit              func(*DocBody)
	}{
		{"unknown block", KindGlobalHome, ScopeGlobal, "home", func(b *DocBody) { b.Blocks[0].Type = "carousel_3d" }},
		{"unknown card", KindGlobalHome, ScopeGlobal, "home", func(b *DocBody) { b.Blocks[0].CardVariant = "huge" }},
		{"duplicate id", KindGlobalHome, ScopeGlobal, "home", func(b *DocBody) { b.Blocks = append(b.Blocks, b.Blocks[0]) }},
		{"bad version", KindGlobalHome, ScopeGlobal, "home", func(b *DocBody) { b.Blocks[0].MinAppVersion = "1.x" }},
		{"typed price", KindGlobalHome, ScopeGlobal, "home", func(b *DocBody) { b.Blocks[0].Props["title"] = "Only ₹99" }},
		{"cta override", KindGlobalHome, ScopeGlobal, "home", func(b *DocBody) { b.ThemeSpec.Overrides = map[string]string{"cta": "#FF0000"} }},
		{"unknown palette", KindGlobalHome, ScopeGlobal, "home", func(b *DocBody) { b.ThemeSpec.PaletteID = "neon" }},
		{"slot slug", KindHybridSlot, ScopeGlobal, "slot:cart:other", func(b *DocBody) {}},
		{"store doc global", KindMerchantStore, ScopeGlobal, "home", func(b *DocBody) {}},
		{"global doc in store", KindGlobalHome, testStore, "home", func(b *DocBody) {}},
		{"vertical unknown", KindVerticalHome, ScopeGlobal, "v/rockets", func(b *DocBody) {}},
		{"tabs with blocks", KindNavTabs, ScopeGlobal, navTabsSlug, func(b *DocBody) {}},
		{"no blocks", KindGlobalHome, ScopeGlobal, "home", func(b *DocBody) { b.Blocks = nil }},
	}
	for _, c := range cases {
		b := good()
		c.edit(&b)
		err := Validate(c.kind, c.slug, c.scope, &b, keys)
		if err == nil || errCode(err) != "bad_doc" {
			t.Errorf("%s: err = %v, want bad_doc", c.name, err)
		}
	}
	b := good()
	if err := Validate(KindGlobalHome, "home", ScopeGlobal, &b, keys); err != nil {
		t.Fatalf("good doc refused: %v", err)
	}
}

func TestPalettesAreAccessible(t *testing.T) {
	if len(Palettes) != 17 || Palettes[16].ID != BrandPaletteID {
		t.Fatalf("%d palettes, want 16 + the brand palette last", len(Palettes))
	}
	if c := Contrast(CTAColor, OnCTAColor); c < 4.5 {
		t.Errorf("CTA contrast %.2f", c)
	}
	ids := map[string]bool{}
	for _, p := range Palettes {
		if ids[p.ID] {
			t.Errorf("duplicate palette %s", p.ID)
		}
		ids[p.ID] = true
		for mode, roles := range map[string]map[string]string{"light": p.Light, "dark": p.Dark} {
			if roles["cta"] != CTAColor || roles["on_cta"] != OnCTAColor {
				t.Errorf("%s %s: cta %s/%s", p.ID, mode, roles["cta"], roles["on_cta"])
			}
			for _, pair := range ContrastPairs {
				fg, bg := roles[pair[0]], roles[pair[1]]
				if fg == "" || bg == "" {
					t.Errorf("%s %s: missing %v", p.ID, mode, pair)
					continue
				}
				if c := Contrast(fg, bg); c < 4.5 {
					t.Errorf("%s %s: %s on %s = %.2f", p.ID, mode, pair[0], pair[1], c)
				}
			}
		}
	}
	for _, pr := range ThemePresets {
		if _, ok := PaletteByID(pr.PaletteID); !ok {
			t.Errorf("preset %s names unknown palette %s", pr.ID, pr.PaletteID)
		}
	}
	// Overrides never reach the CTA.
	th := ResolveTheme(ThemeSpec{PaletteID: Palettes[3].ID, Overrides: map[string]string{"cta": "#000000", "primary": "#123456"}})
	if th.Light["cta"] != CTAColor || th.Dark["cta"] != CTAColor {
		t.Errorf("cta overridden: %s / %s", th.Light["cta"], th.Dark["cta"])
	}
	a, b := ShufflePalette(Palettes[0].ID, "x"), ShufflePalette(Palettes[0].ID, "x")
	if a.ID != b.ID || a.ID == Palettes[0].ID {
		t.Errorf("shuffle: %s, %s", a.ID, b.ID)
	}
}

func TestVersionsAndLanguage(t *testing.T) {
	v := parseVersion("1.4.2")
	for want, ok := range map[string]bool{"": true, "1.4.2": true, "1.4.0": true, "1.5.0": false, "2.0.0": false, "0.9.9": true} {
		if versionAtLeast(v, want) != ok {
			t.Errorf("1.4.2 >= %q: want %v", want, ok)
		}
	}
	for h, want := range map[string]string{"": "en", "hi": "hi", "mr-IN,en;q=0.8": "mr", "fr": "en", "hi-IN": "hi"} {
		if got := langOf(h); got != want {
			t.Errorf("langOf(%q) = %s, want %s", h, got, want)
		}
	}
	props := map[string]any{"title": map[string]any{"en": "Fresh", "hi": "ताज़ा"}, "slides": []any{map[string]any{"title": map[string]any{"en": "A"}}}}
	got := localize(props, "hi").(map[string]any)
	if got["title"] != "ताज़ा" {
		t.Errorf("title = %v", got["title"])
	}
	if got["slides"].([]any)[0].(map[string]any)["title"] != "A" {
		t.Errorf("fallback to English failed: %v", got["slides"])
	}
}

func TestRenderPrunesForViewer(t *testing.T) {
	c := &Compiled{Slug: "home", DocKind: KindGlobalHome, TenantScope: ScopeGlobal, Version: 3, Etag: "e",
		Tabs: []NavTab{
			{ServiceKey: homeTabKey, Label: LocalizedText{EN: "All", HI: "सभी"}},
			{ServiceKey: "grocery", Label: LocalizedText{EN: "Grocery"}, Action: SduiAction{Type: ActOpenScreen, Target: "v/grocery"}},
			{ServiceKey: "salon", Label: LocalizedText{EN: "Salon"}},
			{ServiceKey: "parcel", Label: LocalizedText{EN: "Parcel"}},
		},
		Blocks: []Block{
			{ID: "a", Type: BlockQuickActionStrip, Props: map[string]any{"title": map[string]any{"en": "Hi", "hi": "नमस्ते"}}},
			{ID: "new", Type: BlockQuickActionStrip, MinAppVersion: "9.0.0", Props: map[string]any{}},
			{ID: "salon", Type: BlockQuickActionStrip, ServiceKey: "salon", Props: map[string]any{}},
			{ID: "parcel-link", Type: BlockInlineContextBanner, Action: &SduiAction{Type: ActOpenService, Target: "parcel"}, Props: map[string]any{}},
		}}
	// grocery live, salon testing (caller is a tester), parcel off.
	v := &viewer{lang: "hi", appVer: [3]int{1, 0, 0}, visible: map[string]bool{"grocery": true, "salon": true}, testing: map[string]bool{"salon": true}}
	scr, err := (&Service{}).render(context.Background(), v, c, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	var tabs []string
	for _, tb := range scr.Tabs {
		tabs = append(tabs, tb.ServiceKey)
	}
	if strings.Join(tabs, ",") != "all,grocery,salon" {
		t.Errorf("tabs = %v", tabs)
	}
	if scr.Tabs[0].Label != "सभी" || !scr.Tabs[2].Testing {
		t.Errorf("tab label/testing: %+v", scr.Tabs)
	}
	var ids []string
	for _, b := range scr.Blocks {
		ids = append(ids, b.ID)
	}
	if strings.Join(ids, ",") != "a,salon" {
		t.Errorf("blocks = %v", ids)
	}
	if scr.Blocks[0].Props["title"] != "नमस्ते" {
		t.Errorf("not localised: %v", scr.Blocks[0].Props)
	}
	// The compiled doc is untouched (other callers share it).
	if _, ok := c.Blocks[0].Props["title"].(map[string]any); !ok {
		t.Error("render changed the compiled doc")
	}

	// Same doc, not a tester: salon disappears.
	v2 := &viewer{lang: "en", appVer: [3]int{1, 0, 0}, visible: map[string]bool{"grocery": true}}
	scr2, _ := (&Service{}).render(context.Background(), v2, c, 0, nil)
	if len(scr2.Tabs) != 2 || len(scr2.Blocks) != 1 {
		t.Errorf("non-tester sees %d tabs, %d blocks", len(scr2.Tabs), len(scr2.Blocks))
	}
}

func TestWriteTaggedAnswers304(t *testing.T) {
	body := map[string]any{"x": 1}
	rec := httptest.NewRecorder()
	writeTagged(rec, httptest.NewRequest(http.MethodGet, "/v1/screens/home", nil), body)
	tag := rec.Header().Get("ETag")
	if rec.Code != 200 || tag == "" {
		t.Fatalf("first answer %d, etag %q", rec.Code, tag)
	}
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got["x"] != float64(1) {
		t.Fatalf("body %s", rec.Body.String())
	}
	for _, inm := range []string{tag, "W/" + tag, `"other", ` + tag, "*"} {
		req := httptest.NewRequest(http.MethodGet, "/v1/screens/home", nil)
		req.Header.Set("If-None-Match", inm)
		rec2 := httptest.NewRecorder()
		writeTagged(rec2, req, body)
		if rec2.Code != http.StatusNotModified || rec2.Body.Len() != 0 {
			t.Errorf("If-None-Match %s: %d", inm, rec2.Code)
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/v1/screens/home", nil)
	req.Header.Set("If-None-Match", `"stale"`)
	rec3 := httptest.NewRecorder()
	writeTagged(rec3, req, map[string]any{"x": 2})
	if rec3.Code != 200 || rec3.Header().Get("ETag") == tag {
		t.Errorf("changed body: %d %s", rec3.Code, rec3.Header().Get("ETag"))
	}
}

func TestGradientText(t *testing.T) {
	for _, pr := range ThemePresets {
		th := ResolveTheme(ThemeSpec{PresetID: pr.ID})
		alpha := 0.0
		if th.GradientScrim != "" {
			n, _ := strconv.ParseUint(th.GradientScrim[7:], 16, 8)
			alpha = float64(n) / 255
		}
		for _, e := range th.Gradient {
			if c := Contrast(th.OnGradient, blend(e, brandInk, alpha)); c < 4.4 {
				t.Errorf("preset %s: %s on %s (scrim %q) is %.2f:1", pr.ID, th.OnGradient, e, th.GradientScrim, c)
			}
		}
	}
	if th := ResolveTheme(ThemeSpec{PaletteID: BrandPaletteID}); len(th.Gradient) != 2 || th.OnGradient != "#FFFFFF" || th.GradientScrim != "" {
		t.Errorf("brand theme gradient %v on %s", th.Gradient, th.OnGradient)
	}
}

func TestCTAGradientReadable(t *testing.T) {
	for _, c := range CTAGradient {
		if r := Contrast(OnCTAColor, c); r < 4.5 {
			t.Errorf("white on CTA gradient end %s is %.2f:1", c, r)
		}
	}
}

func TestEveryPaletteHasAReadableHeader(t *testing.T) {
	for _, p := range Palettes {
		th := ResolveTheme(ThemeSpec{PaletteID: p.ID})
		if len(th.Gradient) != 2 || th.OnGradient == "" {
			t.Errorf("%s: gradient %v on %q", p.ID, th.Gradient, th.OnGradient)
		}
	}
}
