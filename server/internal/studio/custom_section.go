package studio

// Custom section ("Build your own"): a block the Studio team, or a shop, builds from legos. Its
// props hold one tree under "root". Every lego is an object that can sit inside any other lego, and
// every lego takes the same style settings: size, padding, margin, background (colour, gradient or
// picture), border, corner, shadow and text colour.
//
// Items: the block's data_ref (optional) is the section's own items. A row, grid, sliding banner,
// list or card can also have its own data_ref ("what it shows"), up to maxLegoLists per section;
// the screen answer carries those items under the block's hydration "parts", keyed by lego path.
//
// The generic prop walk already checks every nested action, picture id (*media_id), colour
// (*_color) and text; this file checks the tree's shape and the lego settings.

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"time"
)

// BlockCustomSection is the lego-built block.
const BlockCustomSection = "custom_section"

// LegoKinds are the pieces a custom section is made of. The item_* parts and add_button draw one
// item of the list around them (inside a product card or a repeated card); alone they draw nothing.
var LegoKinds = []string{"container", "text", "picture", "button", "product_card", "product_rail", "grid", "pager", "list", "tabs",
	"search", "input", "chips", "spacer", "mascot", "badge", "divider", "timer", "category_tile", "shop_card", "brand_logo",
	"item_photo", "item_name", "item_pack", "item_price", "item_mrp", "item_discount", "add_button", "tip", "track"}

// legoDataKinds are the legos that may have their own items.
var legoDataKinds = []string{"product_card", "product_rail", "grid", "pager", "list", "category_tile", "shop_card", "brand_logo"}

// LegoIcons are the small icons a button or badge may carry.
var LegoIcons = []string{"cart", "arrow", "star", "heart", "gift", "fire", "clock", "tag", "bolt", "check", "search", "location"}

const (
	maxLegoDepth = 10
	maxLegoNodes = 150
	// maxLegoLists is how many legos of one section may have their own items.
	maxLegoLists = 24
	// maxTabs is how many tabs one tabs lego may have.
	maxTabs = 8
)

// legoEnums are the settings that take one of a few words.
var legoEnums = []struct {
	key  string
	vals []string
}{
	{"dir", []string{"down", "across"}},
	{"align", []string{"start", "center", "end"}},
	{"size", []string{"small", "body", "title", "big"}},
	{"style", []string{"filled", "outline", "soft", "text"}},
	{"shape", []string{"square", "rounded", "pill", "circle", "bubble"}},
	{"fit", []string{"cover", "contain"}},
	{"bg_fit", []string{"cover", "contain"}},
	{"bg_angle", []string{"down", "across", "diagonal"}},
	{"width", []string{"fit", "fill", "s", "m", "l", "full"}},
	{"shadow", []string{"none", "soft", "strong"}},
	{"icon", LegoIcons},
	{"card_size", CardSizes},
	// over puts a lego on top of the lego it sits in (a badge or mascot on a card's corner)
	// instead of below the one before it.
	{"over", LegoOverSpots},
	// motion makes a lego move: float up and down, pulse, pop in, bounce, or spin once.
	{"motion", Motions},
	// tab_style is how tabs look: pills, folder tabs joined to the panel under them, or chips with
	// a small picture (a filter row).
	{"tab_style", TabStyles},
	// track_motion is how moving cards travel: one card at a time (step), a slow endless glide, or
	// the next card wiping in over the shown one, or a stack whose front card flies off.
	{"track_motion", TrackMotions},
	// track_dir is which way wipe and stack cards travel: up and down (a stack.s front card flies up)
	// or sideways.
	{"track_dir", HeroDirections},
}

// TrackMotions are the ways a row of moving cards travels.
var TrackMotions = []string{"step", "glide", "wipe", "stack"}

// maxTrackCards is how many cards one moving row may hold.
const maxTrackCards = 12

// TabStyles are the looks of a tabs lego.
var TabStyles = []string{"pills", "folder", "chips"}

// Motions are the ways a lego, a brand logo or a banner may move.
var Motions = []string{"none", "float", "pulse", "pop", "bounce", "spin"}

// LegoOverSpots are where a lego can sit on top of the lego it is in.
var LegoOverSpots = []string{"top_left", "top", "top_right", "middle", "bottom_left", "bottom", "bottom_right"}

// legoInts are the number settings and their limits.
var legoInts = []struct {
	key    string
	lo, hi int64
}{
	{"pad", 0, 48}, {"pad_t", 0, 48}, {"pad_r", 0, 48}, {"pad_b", 0, 48}, {"pad_l", 0, 48},
	{"margin", 0, 48}, {"margin_t", 0, 48}, {"margin_r", 0, 48}, {"margin_b", 0, 48}, {"margin_l", 0, 48},
	{"gap", 0, 32}, {"corner", 0, 40}, {"border_width", 0, 6}, {"bg_overlay", 0, 80},
	{"height", 4, 600}, {"w", 16, 600}, {"step_ms", 1200, 10000}, {"bg_blur", 0, 30}, {"item_w", 60, 320}, {"mascot_size", 20, 160}, {"media_size", 16, 160}, {"columns", 2, 6}, {"limit", 1, 40}, {"index", 0, 39},
}

// legoBools are the on/off settings.
var legoBools = []string{"bold", "hidden", "auto", "glass"}

// customRefKinds are the items a section, or one of its legos, may show.
var customRefKinds = append(slices.Clone(productRefKinds), RefCategories, RefStores, RefBrands)

// customSectionSpec is the block's rules: any product list, categories, stores or brands as data.
var customSectionSpec = blockSpec{
	refKinds: customRefKinds,
	variants: productCardVariants,
	check: func(w string, b *Block, c *docCheck) error {
		root, ok := b.Props["root"].(map[string]any)
		if !ok {
			return bad(w + ": a custom section needs its legos (root).")
		}
		t := &legoTree{c: c}
		return t.check(w+" lego", root, 1)
	},
}

// checkInsideLegos checks the legos a banner or popup carries inside it (props.root), if any.
func checkInsideLegos(w string, b *Block, c *docCheck) error {
	raw, ok := b.Props["root"]
	if !ok {
		return nil
	}
	root, ok := raw.(map[string]any)
	if !ok {
		return bad(w + ": root is a lego.")
	}
	t := &legoTree{c: c}
	return t.check(w+" lego", root, 1)
}

// legoTree carries the counts while one section's legos are checked.
type legoTree struct {
	c     *docCheck
	nodes int
	lists int
}

// check checks one lego and the legos inside it.
func (t *legoTree) check(w string, node map[string]any, depth int) error {
	t.nodes++
	if t.nodes > maxLegoNodes {
		return bad(fmt.Sprintf("%s: a custom section holds at most %d legos.", w, maxLegoNodes))
	}
	if depth > maxLegoDepth {
		return bad(fmt.Sprintf("%s: legos go at most %d deep.", w, maxLegoDepth))
	}
	kind, _ := node["kind"].(string)
	if !slices.Contains(LegoKinds, kind) {
		return bad(w + ": unknown lego " + fmt.Sprintf("%q", kind) + ".")
	}
	w = w + " (" + kind + ")"
	for _, e := range legoEnums {
		if err := enumProp(w, node, e.key, e.vals); err != nil {
			return err
		}
	}
	for _, e := range legoInts {
		if err := intProp(w, node, e.key, e.lo, e.hi); err != nil {
			return err
		}
	}
	for _, k := range legoBools {
		if v, ok := node[k]; ok {
			if _, isBool := v.(bool); !isBool {
				return bad(w + ": " + k + " is on or off.")
			}
		}
	}
	for _, tk := range []string{"text", "label", "hint"} {
		if v, ok := node[tk]; ok {
			if err := checkTextValue(w+" "+tk, v, 200); err != nil {
				return err
			}
		}
	}
	if err := mascotProp(w, node); err != nil {
		return err
	}
	if err := t.dataRef(w, kind, node); err != nil {
		return err
	}
	switch kind {
	case "text":
		if _, ok := node["text"]; !ok {
			return bad(w + ": type the words.")
		}
	case "badge":
		if _, ok := node["text"]; !ok {
			return bad(w + ": type the badge words.")
		}
	case "tip":
		_, words := node["text"]
		_, pic := node["media_id"]
		_, pose := node["mascot"]
		if !words && !pic && !pose {
			return bad(w + ": give the tip words, a picture or the mascot.")
		}
	case "picture":
		if _, ok := node["media_id"]; !ok {
			return bad(w + ": choose a picture.")
		}
	case "mascot":
		if _, ok := node["mascot"]; !ok {
			return bad(w + ": choose a mascot pose.")
		}
	case "timer":
		s, _ := node["ends_at"].(string)
		if _, err := time.Parse(time.RFC3339, s); err != nil {
			return bad(w + ": choose when the timer ends.")
		}
	case "button":
		if _, ok := node["label"]; !ok {
			return bad(w + ": give the button words.")
		}
		if _, ok := node["action"]; !ok {
			return bad(w + ": choose what the button opens.")
		}
	case "track":
		list, _ := node["children"].([]any)
		if len(list) < 2 || len(list) > maxTrackCards {
			return bad(fmt.Sprintf("%s: moving cards hold 2 to %d cards.", w, maxTrackCards))
		}
	case "chips":
		list, ok := node["chips"].([]any)
		if !ok || len(list) < 1 || len(list) > 12 {
			return bad(w + ": chips holds 1 to 12 chips.")
		}
		for i, raw := range list {
			c, ok := raw.(map[string]any)
			if !ok {
				return bad(fmt.Sprintf("%s chip %d: each chip is an object.", w, i+1))
			}
			if err := checkTextValue(fmt.Sprintf("%s chip %d label", w, i+1), c["label"], 40); err != nil {
				return err
			}
		}
	case "tabs":
		list, ok := node["tabs"].([]any)
		if !ok || len(list) < 2 || len(list) > maxTabs {
			return bad(fmt.Sprintf("%s: tabs holds 2 to %d tabs.", w, maxTabs))
		}
		for i, raw := range list {
			tab, ok := raw.(map[string]any)
			if !ok {
				return bad(fmt.Sprintf("%s tab %d: each tab is an object.", w, i+1))
			}
			tw := fmt.Sprintf("%s tab %d", w, i+1)
			// A price tab ("₹9 Store") keeps its price as a number; the app writes the ₹.
			if err := intProp(tw, tab, "price_paise", 100, 10_000_000); err != nil {
				return err
			}
			if _, priced := tab["price_paise"]; !priced || tab["label"] != nil {
				if err := checkTextValue(tw+" label", tab["label"], 40); err != nil {
					return err
				}
			}
			if v, ok := tab["sublabel"]; ok {
				if err := checkTextValue(tw+" second line", v, 40); err != nil {
					return err
				}
			}
			if err := mascotProp(tw, tab); err != nil {
				return err
			}
			if err := t.children(tw, tab, depth); err != nil {
				return err
			}
		}
		return nil
	}
	return t.children(w, node, depth)
}

// dataRef checks a lego's own items ("what it shows") and writes back the checked ref.
func (t *legoTree) dataRef(w, kind string, node map[string]any) error {
	raw, ok := node["data_ref"]
	if !ok {
		return nil
	}
	if !slices.Contains(legoDataKinds, kind) {
		return bad(w + ": only rows, grids, sliding banners, lists and cards show items.")
	}
	t.lists++
	if t.lists > maxLegoLists {
		return bad(fmt.Sprintf("%s: a section may load at most %d lists of its own.", w, maxLegoLists))
	}
	ref, err := legoRef(raw)
	if err != nil {
		return bad(w + ": what it shows is not readable.")
	}
	if !slices.Contains(customRefKinds, ref.Kind) {
		return bad(w + ": this lego can't show " + ref.Kind + ".")
	}
	if t.c != nil {
		if err := t.c.dataRef(w+" items", &ref); err != nil {
			return err
		}
	}
	var back map[string]any
	_ = json.Unmarshal(rawJSON(ref), &back)
	node["data_ref"] = back
	return nil
}

// children checks a lego's "children" list, if it has one.
func (t *legoTree) children(w string, node map[string]any, depth int) error {
	raw, ok := node["children"]
	if !ok {
		return nil
	}
	list, ok := raw.([]any)
	if !ok {
		return bad(w + ": children is a list of legos.")
	}
	for i, it := range list {
		child, ok := it.(map[string]any)
		if !ok {
			return bad(fmt.Sprintf("%s child %d: each lego is an object.", w, i+1))
		}
		if err := t.check(fmt.Sprintf("%s › %d", w, i+1), child, depth+1); err != nil {
			return err
		}
	}
	return nil
}

// legoRef reads a lego's data_ref.
func legoRef(raw any) (DataRef, error) {
	var ref DataRef
	b, err := json.Marshal(raw)
	if err != nil {
		return ref, err
	}
	err = json.Unmarshal(b, &ref)
	return ref, err
}

// legoRefs lists the legos of a section that have their own items, keyed by lego path ("r",
// "r.0", "r.2.t1.0"), the same paths the app draws them under.
func legoRefs(props map[string]any) map[string]DataRef {
	out := map[string]DataRef{}
	root, ok := props["root"].(map[string]any)
	if !ok {
		return out
	}
	var walk func(node map[string]any, path string)
	walk = func(node map[string]any, path string) {
		if raw, ok := node["data_ref"]; ok {
			if ref, err := legoRef(raw); err == nil && ref.Kind != "" {
				out[path] = ref
			}
		}
		if kids, ok := node["children"].([]any); ok {
			for i, k := range kids {
				if m, ok := k.(map[string]any); ok {
					walk(m, path+"."+strconv.Itoa(i))
				}
			}
		}
		if tabs, ok := node["tabs"].([]any); ok {
			for ti, tr := range tabs {
				tab, ok := tr.(map[string]any)
				if !ok {
					continue
				}
				if kids, ok := tab["children"].([]any); ok {
					for i, k := range kids {
						if m, ok := k.(map[string]any); ok {
							walk(m, path+".t"+strconv.Itoa(ti)+"."+strconv.Itoa(i))
						}
					}
				}
			}
		}
	}
	walk(root, "r")
	return out
}
