package studio

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCustomSectionLegos(t *testing.T) {
	check := func(root string) error {
		var m map[string]any
		if err := json.Unmarshal([]byte(root), &m); err != nil {
			t.Fatal(err)
		}
		b := &Block{Type: BlockCustomSection, Props: map[string]any{"root": m}}
		return customSectionSpec.check("block 1", b, nil)
	}
	good := `{"kind":"container","dir":"down","pad":12,"children":[
		{"kind":"text","text":"Fresh today","size":"title"},
		{"kind":"product_rail","limit":8},
		{"kind":"tabs","tabs":[{"label":"Fruit","children":[{"kind":"grid","columns":3}]},{"label":"Milk","children":[{"kind":"list"}]}]},
		{"kind":"chips","chips":[{"label":"Under 99"}]},
		{"kind":"button","label":"See all","action":{"type":"deeplink","target":"/home"}}]}`
	if err := check(good); err != nil {
		t.Fatalf("good tree refused: %v", err)
	}
	for name, bad := range map[string]string{
		"unknown kind":  `{"kind":"video"}`,
		"text no words": `{"kind":"text"}`,
		"button no tap": `{"kind":"button","label":"Go"}`,
		"one tab":       `{"kind":"tabs","tabs":[{"label":"A"}]}`,
		"bad pad":       `{"kind":"container","pad":99}`,
		"too deep":      `{"kind":"container","children":[{"kind":"container","children":[{"kind":"container","children":[{"kind":"container","children":[{"kind":"container","children":[{"kind":"container","children":[{"kind":"container","children":[{"kind":"container","children":[{"kind":"container","children":[{"kind":"container","children":[{"kind":"spacer"}]}]}]}]}]}]}]}]}]}]}`,
		"bad over spot": `{"kind":"badge","text":"New","over":"left"}`,
		"empty tip":     `{"kind":"tip","label":"x"}`,
		"bad motion":    `{"kind":"mascot","mascot":"wave","motion":"wobble"}`,
		"too wide":      `{"kind":"container","w":900}`,
	} {
		if err := check(bad); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// TestCustomSectionInAPage runs the Studio's starter sections through the full page check, as a
// save does: nested taps, pictures, colours, words and the real-items choice.
func TestCustomSectionInAPage(t *testing.T) {
	pic := "11111111-2222-3333-4444-555555555555"
	blocks := `[
	 {"id":"c1","type":"custom_section","card_variant":"zepto_compact","data_ref":{"kind":"dynamic","rule":"bestsellers","limit":10},
	  "props":{"root":{"kind":"container","gap":8,"children":[{"kind":"text","text":{"en":"Bestsellers near you","hi":"","mr":""},"size":"title"},{"kind":"product_rail","limit":10}]}}},
	 {"id":"c2","type":"custom_section","props":{"root":{"kind":"container","children":[{"kind":"pager","height":170,"children":[
	  {"kind":"picture","media_id":"` + pic + `","height":170,"action":{"type":"open_search","target":"offers"}}]}]}}},
	 {"id":"c3","type":"custom_section","data_ref":{"kind":"categories","limit":8},"props":{"root":{"kind":"container","children":[{"kind":"grid","columns":4,"limit":8}]}}},
	 {"id":"c4","type":"custom_section","data_ref":{"kind":"stores","limit":5},"props":{"root":{"kind":"container","children":[{"kind":"list","limit":5}]}}},
	 {"id":"c5","type":"custom_section","props":{"root":{"kind":"container","children":[{"kind":"container","pad":12,"corner":20,"bg_color":"#F3EEFF","border_color":"#E4DCFA","children":[
	  {"kind":"search","hint":{"en":"Search for milk","hi":"","mr":""}},
	  {"kind":"chips","chips":[{"label":"Organic"},{"label":"Combo packs"}]},
	  {"kind":"button","label":{"en":"Shop now","hi":"","mr":""},"style":"filled","action":{"type":"open_search","target":"offers"}}]}]}}}
	]`
	var bs []Block
	if err := json.Unmarshal([]byte(blocks), &bs); err != nil {
		t.Fatal(err)
	}
	b := DocBody{Blocks: bs}
	if err := Validate(KindCampaign, "lego-test", ScopeGlobal, &b, testKeys()); err != nil {
		t.Fatalf("starter sections refused: %v", err)
	}
	for name, bad := range map[string]string{
		"typed price": `{"kind":"text","text":"Only ₹99"}`,
		"bad colour":  `{"kind":"container","bg_color":"blue"}`,
		"bad picture": `{"kind":"picture","media_id":"not-a-picture"}`,
		"bad tap":     `{"kind":"button","label":"Go","action":{"type":"open_url","target":"http://x"}}`,
	} {
		var root map[string]any
		if err := json.Unmarshal([]byte(bad), &root); err != nil {
			t.Fatal(err)
		}
		b := DocBody{Blocks: []Block{{ID: "x1", Type: BlockCustomSection, Props: map[string]any{"root": root}}}}
		if err := Validate(KindCampaign, "lego-test", ScopeGlobal, &b, testKeys()); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestCityCopySlugs(t *testing.T) {
	for in, want := range map[string]struct {
		base string
		city int64
	}{
		"home":              {"home", 0},
		"home:city3":        {"home", 3},
		"v/grocery:city12":  {"v/grocery", 12},
		"home:city0":        {"home:city0", 0},
		"slot:cart:x:city2": {"slot:cart:x", 2},
	} {
		if b, c := splitCitySlug(in); b != want.base || c != want.city {
			t.Errorf("%s = %s, %d", in, b, c)
		}
	}
	if citySlug("home", 7) != "home:city7" {
		t.Error("citySlug")
	}
	body := DocBody{Blocks: homeBlocks(testServices)}
	if err := Validate(KindGlobalHome, "home:city3", ScopeGlobal, &body, testKeys()); err != nil {
		t.Errorf("a city copy of home is refused: %v", err)
	}
	vb := DocBody{Blocks: verticalBlocks(testServices[0])}
	if err := Validate(KindVerticalHome, verticalSlugPrefix+testServices[0].key+":city3", ScopeGlobal, &vb, testKeys()); err != nil {
		t.Errorf("a city copy of a service page is refused: %v", err)
	}
	sb := DocBody{Blocks: slotBlocks(SlotKeys[0], testServices)}
	if err := Validate(KindHybridSlot, SlotKeys[0]+":city3", ScopeGlobal, &sb, testKeys()); err == nil {
		t.Error("a city copy of a slot is accepted")
	}
}

// TestLegoObjects covers the style settings every lego takes, the new legos, button colours and
// designs, and a lego that loads its own items.
func TestLegoObjects(t *testing.T) {
	pic := "11111111-2222-3333-4444-555555555555"
	root := `{"kind":"container","width":"full","pad_t":12,"pad_b":8,"margin":4,"bg_color":"#1F8BE0","bg_end_color":"#6D3BE6","bg_angle":"diagonal",
	 "bg_media_id":"` + pic + `","bg_fit":"cover","bg_overlay":30,"border_color":"#E4DCFA","border_width":2,"corner":20,"shadow":"soft","children":[
	  {"kind":"mascot","mascot":"wave","height":80},
	  {"kind":"badge","text":"New","bg_color":"#FFB800","text_color":"#1B1530"},
	  {"kind":"divider"},
	  {"kind":"timer","ends_at":"2030-01-01T10:00:00+05:30"},
	  {"kind":"product_rail","data_ref":{"kind":"dynamic","rule":"ending_soon","limit":8},"children":[
	    {"kind":"product_card","width":"m","bg_color":"#FFFFFF","corner":16,"shadow":"soft","children":[
	      {"kind":"item_photo","height":110},{"kind":"item_name"},{"kind":"item_pack"},
	      {"kind":"container","dir":"across","children":[{"kind":"item_price"},{"kind":"item_mrp"}]},
	      {"kind":"item_discount"},
	      {"kind":"add_button","style":"outline","shape":"pill","bg_color":"#0B8A3E","text_color":"#FFFFFF","icon":"cart"},
	      {"kind":"button","label":"Details","style":"text","action":{"type":"open_search","target":"milk"}}]}]},
	  {"kind":"grid","columns":2,"data_ref":{"kind":"categories","limit":8}},
	  {"kind":"button","label":"Shop","shape":"pill","width":"full","bg_color":"#E11D48","bg_end_color":"#F59E0B","icon":"arrow","action":{"type":"open_search","target":"offers"}}]}`
	var m map[string]any
	if err := json.Unmarshal([]byte(root), &m); err != nil {
		t.Fatal(err)
	}
	b := DocBody{Blocks: []Block{{ID: "o1", Type: BlockCustomSection, Props: map[string]any{"root": m}}}}
	if err := Validate(KindCampaign, "lego-test", ScopeGlobal, &b, testKeys()); err != nil {
		t.Fatalf("lego objects refused: %v", err)
	}
	refs := legoRefs(b.Blocks[0].Props)
	if len(refs) != 2 || refs["r.4"].Rule != "ending_soon" || refs["r.5"].Kind != RefCategories {
		t.Fatalf("lego lists = %+v", refs)
	}
	if refs["r.4"].Limit != 8 {
		t.Errorf("checked ref not written back: %+v", refs["r.4"])
	}
	for name, bad := range map[string]string{
		"bad width":       `{"kind":"container","width":"huge"}`,
		"bad shadow":      `{"kind":"container","shadow":"deep"}`,
		"bad gradient":    `{"kind":"button","label":"Go","bg_end_color":"red","action":{"type":"open_search","target":"x"}}`,
		"bad bg picture":  `{"kind":"container","bg_media_id":"nope"}`,
		"overlay too big": `{"kind":"container","bg_overlay":95}`,
		"mascot no pose":  `{"kind":"mascot"}`,
		"timer no end":    `{"kind":"timer"}`,
		"badge no words":  `{"kind":"badge"}`,
		"text has items":  `{"kind":"text","text":"Hi","data_ref":{"kind":"categories"}}`,
		"bad items kind":  `{"kind":"grid","data_ref":{"kind":"service_providers"}}`,
		"bad rule":        `{"kind":"grid","data_ref":{"kind":"dynamic","rule":"magic"}}`,
		"hidden not bool": `{"kind":"divider","hidden":"yes"}`,
		"bad icon":        `{"kind":"button","label":"Go","icon":"rocket","action":{"type":"open_search","target":"x"}}`,
		"too many lists": `{"kind":"container","children":[` + strings.Repeat(`{"kind":"grid","data_ref":{"kind":"categories"}},`, maxLegoLists) +
			`{"kind":"grid","data_ref":{"kind":"categories"}}]}`,
	} {
		var r map[string]any
		if err := json.Unmarshal([]byte(bad), &r); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		b := DocBody{Blocks: []Block{{ID: "x1", Type: BlockCustomSection, Props: map[string]any{"root": r}}}}
		if err := Validate(KindCampaign, "lego-test", ScopeGlobal, &b, testKeys()); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestLegoRefPathsInTabs(t *testing.T) {
	var m map[string]any
	_ = json.Unmarshal([]byte(`{"kind":"container","children":[{"kind":"tabs","tabs":[{"label":"A","children":[{"kind":"list"}]},
		{"label":"B","children":[{"kind":"text","text":"x"},{"kind":"grid","data_ref":{"kind":"brands"}}]}]}]}`), &m)
	refs := legoRefs(map[string]any{"root": m})
	if _, ok := refs["r.0.t1.1"]; !ok || len(refs) != 1 {
		t.Fatalf("paths = %v", refs)
	}
}

func TestPopupCarriesItsOwnLegos(t *testing.T) {
	c := &docCheck{kind: "page", slug: "home", scope: ScopeGlobal}
	popup := func(root any) *Block {
		p := map[string]any{"variant": "popup", "enter": "bounce", "motion": "float"}
		if root != nil {
			p["root"] = root
		}
		return &Block{Type: BlockInlineContextBanner, Props: p, Action: &SduiAction{Type: ActOpenScreen, Target: "home"}}
	}
	inside := map[string]any{"kind": "container", "children": []any{
		map[string]any{"kind": "tip", "text": "Tap a deal", "mascot": "waving_hello", "w": 200},
		map[string]any{"kind": "product_rail", "data_ref": map[string]any{"kind": "dynamic", "rule": "bestsellers", "limit": 6}},
	}}
	if err := c.block("block 1", popup(inside)); err != nil {
		t.Fatalf("a popup made of legos was refused: %v", err)
	}
	if err := c.block("block 1", popup(map[string]any{"kind": "text"})); err == nil {
		t.Fatal("a popup with a broken lego inside was accepted")
	}
	if err := c.block("block 1", popup(nil)); err == nil {
		t.Fatal("an empty popup (no picture, title, mascot or legos) was accepted")
	}
	if got := legoRefs(map[string]any{"root": inside}); len(got) != 1 || got["r.1"].Rule != "bestsellers" {
		t.Fatalf("the popup's own list was not found for loading: %v", got)
	}
}

func TestEveryBlockTakesABoxAndSlidesTakeTheirOwnColours(t *testing.T) {
	c := &docCheck{kind: "page", slug: "home", scope: ScopeGlobal}
	open := map[string]any{"type": ActOpenScreen, "target": "home"}
	hero := func(slide map[string]any, more map[string]any) *Block {
		slide["action"] = open
		p := map[string]any{"slides": []any{slide}}
		for k, v := range more {
			p[k] = v
		}
		return &Block{Type: BlockHeroCarousel, Props: p}
	}
	good := hero(map[string]any{"bg": "#123456", "bg_end_color": "#654321", "shade_color": "#000000", "title": "Deals",
		"title_color": "#FFFFFF", "text_side": "right", "mascot": "waving_hello", "cta_bg_color": "#6B00BE"},
		map[string]any{"box_bg_color": "#FFF4E5", "box_pad": 12, "box_margin": 8, "box_corner": 20, "box_border": 2, "box_border_color": "#6D3BE6", "box_shadow": "soft"})
	if err := c.block("block 1", good); err != nil {
		t.Fatalf("a slide with only colours and a boxed block was refused: %v", err)
	}
	for name, b := range map[string]*Block{
		"space too big":  hero(map[string]any{"bg": "#123456"}, map[string]any{"box_pad": 99}),
		"bad shadow":     hero(map[string]any{"bg": "#123456"}, map[string]any{"box_shadow": "glow"}),
		"empty slide":    hero(map[string]any{}, nil),
		"bad words side": hero(map[string]any{"bg": "#123456", "text_side": "up"}, nil),
		"bad colour":     hero(map[string]any{"bg": "#123456", "shade_color": "dark"}, nil),
	} {
		if err := c.block("block 1", b); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	for _, typ := range BlockTypes {
		if typ == BlockCustomSection {
			continue
		}
		has := false
		for _, f := range blockFields[typ] {
			has = has || f.Key == "box_bg_color"
		}
		if !has {
			t.Errorf("%s has no box settings in the Studio form", typ)
		}
	}
}

func TestFolderTabsWithChipsAndGrids(t *testing.T) {
	c := &docCheck{kind: "page", slug: "home", scope: ScopeGlobal}
	grid := func(extra string) string {
		return `{"kind":"grid","columns":3,"data_ref":{"kind":"dynamic","rule":"bestsellers","limit":9` + extra + `}}`
	}
	chips := func(extra string) string {
		return `{"kind":"tabs","tab_style":"chips","border_color":"#6367FF","tabs":[` +
			`{"label":"All","mascot":"intent_27","children":[` + grid(extra) + `]},` +
			`{"label":"Big deals","bg_color":"#FFDBFD","bg_end_color":"#C9BEFF","children":[` + grid(extra+`,"min_discount_bp":2000`) + `]},` +
			`{"label":"New","text_color":"#1E1B4B","children":[` + grid(extra) + `]}]}`
	}
	store := func(price string, paise string) string {
		return `{"price_paise":` + paise + `,"sublabel":"Store","bg_color":"#FFDBFD","panel_color":"#FFFFFF","children":[` + chips(`,"max_price_paise":`+paise) + `]}`
	}
	root := `{"kind":"container","children":[{"kind":"tabs","tab_style":"folder","border_color":"#6367FF","tabs":[` +
		`{"label":"Trending","mascot":"intent_05","children":[` + chips("") + `]},` +
		store("₹9", "900") + `,` + store("₹19", "1900") + `,` + store("₹29", "2900") + `]}]}`
	var node map[string]any
	if err := json.Unmarshal([]byte(root), &node); err != nil {
		t.Fatal(err)
	}
	b := &Block{Type: BlockCustomSection, Props: map[string]any{"root": node}}
	if err := c.block("block 1", b); err != nil {
		t.Fatalf("folder tabs with chips and grids were refused: %v", err)
	}
	if got := legoRefs(b.Props); len(got) != 12 || got["r.0.t1.0.t1.0"].MaxPricePaise != 900 || got["r.0.t1.0.t1.0"].MinDiscountBP != 2000 {
		t.Fatalf("each chip should load its own list: %d lists, %+v", len(got), got["r.0.t1.0.t1.0"])
	}
	typed := strings.Replace(root, `"price_paise":900,`, `"label":"₹9",`, 1)
	if err := json.Unmarshal([]byte(typed), &node); err != nil {
		t.Fatal(err)
	}
	if err := c.block("block 1", &Block{Type: BlockCustomSection, Props: map[string]any{"root": node}}); err == nil {
		t.Fatal("a typed price in a tab name was accepted")
	}
	bad := strings.Replace(root, `"tab_style":"folder"`, `"tab_style":"wavy"`, 1)
	if err := json.Unmarshal([]byte(bad), &node); err != nil {
		t.Fatal(err)
	}
	if err := c.block("block 1", &Block{Type: BlockCustomSection, Props: map[string]any{"root": node}}); err == nil {
		t.Fatal("an unknown tab look was accepted")
	}
}

func TestMovingCards(t *testing.T) {
	c := &docCheck{kind: "page", slug: "home", scope: ScopeGlobal}
	card := func(look string) string {
		return `{"kind":"container","w":130,"height":130,"corner":28,"pad":12,` + look + `"children":[` +
			`{"kind":"text","text":"FASTEST 100 M","size":"small"},{"kind":"text","text":"10.92s","size":"big","bold":true}]}`
	}
	root := func(track string) map[string]any {
		var m map[string]any
		raw := `{"kind":"container","bg_media_id":"3b8c5d04-80a6-4edb-ba8a-c25cf5fe0e78","bg_blur":12,"children":[` + track + `]}`
		if err := json.Unmarshal([]byte(raw), &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	good := `{"kind":"track","track_motion":"step","step_ms":2500,"gap":10,"children":[` +
		card(`"glass":true,`) + `,` + card(`"bg_color":"#FF4A1C",`) + `,` + card(`"bg_color":"#111111","text_color":"#FFFFFF",`) + `]}`
	if err := c.block("block 1", &Block{Type: BlockCustomSection, Props: map[string]any{"root": root(good)}}); err != nil {
		t.Fatalf("moving cards were refused: %v", err)
	}
	for _, motion := range []string{"wipe", "stack"} {
		for _, dir := range []string{"down", "across"} {
			ok := `{"kind":"track","track_motion":"` + motion + `","track_dir":"` + dir + `","height":200,"children":[` + card("") + `,` + card("") + `]}`
			if err := c.block("block 1", &Block{Type: BlockCustomSection, Props: map[string]any{"root": root(ok)}}); err != nil {
				t.Errorf("%s cards going %s were refused: %v", motion, dir, err)
			}
		}
	}
	for name, bad := range map[string]string{
		"one card":     `{"kind":"track","children":[` + card("") + `]}`,
		"bad motion":   `{"kind":"track","track_motion":"wobble","children":[` + card("") + `,` + card("") + `]}`,
		"bad way":      `{"kind":"track","track_motion":"stack","track_dir":"sideways","children":[` + card("") + `,` + card("") + `]}`,
		"too fast":     `{"kind":"track","step_ms":200,"children":[` + card("") + `,` + card("") + `]}`,
		"glass a word": `{"kind":"track","children":[` + card(`"glass":"yes",`) + `,` + card("") + `]}`,
	} {
		if err := c.block("block 1", &Block{Type: BlockCustomSection, Props: map[string]any{"root": root(bad)}}); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

// TestProductPhotoMotion: the product photos slot's banner may have no slides (it only sets how the
// product's own photos move); everywhere else a banner still needs slides, and every page checks
// the motion, direction and zoom.
func TestProductPhotoMotion(t *testing.T) {
	gallery := &docCheck{kind: "hybrid_slot", slug: SlotPDPGallery, scope: ScopeGlobal}
	for _, layout := range []string{"slider", "wipe", "stack", "fade"} {
		for _, dir := range []string{"across", "down"} {
			b := &Block{Type: BlockHeroCarousel, Props: map[string]any{"layout": layout, "direction": dir, "zoom": true, "autoplay_ms": 3000.0}}
			if err := gallery.block("block 1", b); err != nil {
				t.Errorf("%s going %s was refused: %v", layout, dir, err)
			}
		}
	}
	for name, props := range map[string]map[string]any{
		"bad motion":    {"layout": "spin"},
		"bad direction": {"direction": "sideways"},
		"zoom a word":   {"zoom": "yes"},
	} {
		if err := gallery.block("block 1", &Block{Type: BlockHeroCarousel, Props: props}); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	home := &docCheck{kind: "page", slug: "home", scope: ScopeGlobal}
	if err := home.block("block 1", &Block{Type: BlockHeroCarousel, Props: map[string]any{"layout": "wipe"}}); err == nil {
		t.Error("a home banner with no slides was accepted")
	}
}
