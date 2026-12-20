package studio

import (
	"encoding/json"
	"testing"
)

// filled is b with every setting of its form written: missing ones take their usual value
// (list items too), as the Studio saves them.
func filled(b Block) Block {
	var c Block
	raw, _ := json.Marshal(b)
	_ = json.Unmarshal(raw, &c)
	if c.Props == nil {
		c.Props = map[string]any{}
	}
	for _, f := range BlockFields()[c.Type] {
		if f.Kind == "list" {
			items, _ := c.Props[f.Key].([]any)
			for _, it := range items {
				m, _ := it.(map[string]any)
				for _, g := range f.Item {
					if _, ok := m[g.Key]; !ok && m != nil {
						m[g.Key] = g.Default
					}
				}
			}
			continue
		}
		if _, ok := c.Props[f.Key]; !ok {
			c.Props[f.Key] = f.Default
		}
	}
	return c
}

type placed struct {
	kind, scope, slug string
	b                 Block
}

// examples is one seeded block of every type, with the page it lives on.
func examples() []placed {
	var out []placed
	seen := map[string]bool{}
	add := func(kind, scope, slug string, bs []Block) {
		for _, b := range bs {
			if !seen[b.Type] {
				seen[b.Type] = true
				out = append(out, placed{kind, scope, slug, b})
			}
		}
	}
	add(KindGlobalHome, ScopeGlobal, homeSlug, homeBlocks(testServices))
	for _, s := range testServices {
		add(KindVerticalHome, ScopeGlobal, verticalSlugPrefix+s.key, verticalBlocks(s))
	}
	for _, k := range SlotKeys {
		add(KindHybridSlot, ScopeGlobal, k, slotBlocks(k, testServices))
	}
	add(KindMerchantStore, testStore, homeSlug, merchantBlocks(false))
	add(KindMerchantFlagship, testStore, "flagship", merchantBlocks(true))
	add(KindCampaign, ScopeGlobal, "diwali", mediaBlocks())
	return out
}

// Every block saved with every setting at its usual value is accepted, and so is every choice.
func TestEverySettingAtItsUsualValueIsValid(t *testing.T) {
	keys := testKeys()
	ex := examples()
	if len(ex) < len(BlockTypes)-1 {
		t.Fatalf("examples cover %d of %d blocks", len(ex), len(BlockTypes))
	}
	try := func(p placed, b Block, what string) {
		t.Helper()
		body := DocBody{Blocks: []Block{b}}
		if err := Validate(p.kind, p.slug, p.scope, &body, keys); err != nil {
			t.Errorf("%s %s: %v", b.Type, what, err)
			return
		}
		// Blanks stay in the saved page.
		if v, ok := body.Blocks[0].Props["title"]; !ok || v == nil {
			t.Errorf("%s %s: title dropped from the saved page", b.Type, what)
		}
	}
	for _, p := range ex {
		full := filled(p.b)
		try(p, full, "all usual values")
		for _, f := range BlockFields()[p.b.Type] {
			for _, o := range f.Options {
				c := filled(p.b)
				var v any = o.Value
				if f.IntValues {
					n := 0
					for _, r := range o.Value {
						n = n*10 + int(r-'0')
					}
					v = float64(n)
				}
				c.Props[f.Key] = v
				try(p, c, f.Key+"="+o.Value)
			}
		}
	}
}

// Apps never get blank settings.
func TestCompiledBlocksHaveNoBlanks(t *testing.T) {
	b := []Block{filled(Block{ID: "x", Type: BlockInlineContextBanner, Props: map[string]any{"title": "Hi"}})}
	dropBlanks(b)
	for k, v := range b[0].Props {
		if isBlank(v) {
			t.Errorf("%s is blank", k)
		}
	}
	if b[0].Props["title"] != "Hi" || b[0].Props["variant"] != "inline" {
		t.Errorf("real values lost: %v", b[0].Props)
	}
}
