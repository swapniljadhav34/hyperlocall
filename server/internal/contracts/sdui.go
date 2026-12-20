package contracts

// The SDUI JSON Schema, reflected from the Studio's Go types and tightened with the Studio's own
// rule tables (block catalogue, enums, palettes), so it cannot disagree with the server.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"reflect"
	"strconv"
	"strings"

	"github.com/invopop/jsonschema"

	"hyperlocall/internal/mascot"
	"hyperlocall/internal/studio"
)

// strictDefs are the types the server decodes from clients with unknown fields refused.
var strictDefs = []string{"DocBody", "Block", "DataRef", "SduiAction", "NavTab", "ThemeSpec", "LocalizedText",
	"SlotIn", "SlotContext", "HydrateIn"}

func enumOf(list []string) []any {
	out := make([]any, len(list))
	for i, v := range list {
		out[i] = v
	}
	return out
}

func refTo(name string) *jsonschema.Schema { return &jsonschema.Schema{Ref: "#/$defs/" + name} }

// prop returns a property schema of a definition.
func prop(defs jsonschema.Definitions, def, name string) *jsonschema.Schema {
	d, ok := defs[def]
	if !ok || d.Properties == nil {
		panic(fmt.Sprintf("contracts: no $defs/%s", def))
	}
	p, ok := d.Properties.Get(name)
	if !ok {
		panic(fmt.Sprintf("contracts: no %s.%s", def, name))
	}
	return p
}

// setProp replaces a property schema of a definition, keeping its description.
func setProp(defs jsonschema.Definitions, def, name string, s *jsonschema.Schema) {
	old := prop(defs, def, name)
	if s.Description == "" {
		s.Description = old.Description
	}
	defs[def].Properties.Set(name, s)
}

func sduiSchema(src *source) ([]byte, error) {
	r := &jsonschema.Reflector{AllowAdditionalProperties: true, Anonymous: true}
	defs := jsonschema.Definitions{}
	roots := []any{studio.DocBody{}, studio.Doc{}, studio.Screen{}, studio.SlotIn{}, studio.SlotAnswer{},
		studio.HydrateIn{}, studio.Hydration{}, studio.Palette{}, studio.ThemePreset{}, studio.BlockInfo{}}
	for _, v := range roots {
		s := r.Reflect(v)
		for k, d := range s.Definitions {
			if prev, ok := defs[k]; ok && !reflect.DeepEqual(prev, d) {
				return nil, fmt.Errorf("contracts: two Go types named %s in the SDUI schema", k)
			}
			defs[k] = d
		}
	}
	describeDefs(src, defs)
	for _, name := range strictDefs {
		d, ok := defs[name]
		if !ok {
			return nil, fmt.Errorf("contracts: no $defs/%s", name)
		}
		d.AdditionalProperties = jsonschema.FalseSchema
	}

	// Enums, named so clients can generate them.
	paletteIDs := make([]string, len(studio.Palettes))
	for i, p := range studio.Palettes {
		paletteIDs[i] = p.ID
	}
	presetIDs := make([]string, len(studio.ThemePresets))
	for i, p := range studio.ThemePresets {
		presetIDs[i] = p.ID
	}
	enums := map[string]struct {
		list []string
		desc string
	}{
		"DocKind":     {studio.DocKinds, "What a Studio doc is."},
		"DocStatus":   {studio.DocStatuses, "Workflow: DRAFT -> IN_REVIEW -> APPROVED_SCHEDULED -> LIVE -> ARCHIVED (reject returns to DRAFT)."},
		"BlockType":   {studio.BlockTypes, "The 14 canonical blocks and the lego-built custom section."},
		"CardVariant": {studio.CardVariants, "How cards inside a block are drawn."},
		"SlotKey":     {studio.SlotKeys, "Hybrid slots resolved by POST /v1/slots/resolve."},
		"ActionType":  {studio.ActionTypes, "What a tap does."},
		"DataRefKind": {studio.DataRefKinds, "What kind of live items a data_ref names."},
		"DynamicRule": {studio.DynamicRules, "Rules of a dynamic data_ref."},
		"PaletteId":   {paletteIDs, "The 16 WCAG-checked Material 3 Expressive palettes (data in x-palettes)."},
		"PresetId":    {presetIDs, "Theme presets (old themes and festivals), data in x-theme-presets."},
		"ThemeMode":   {[]string{"system", "light", "dark"}, "Light or dark; system follows the phone."},
	}
	for name, e := range enums {
		defs[name] = &jsonschema.Schema{Type: "string", Enum: enumOf(e.list), Description: e.desc}
	}
	defs["Text"] = &jsonschema.Schema{
		Description: "Copy: a plain string (English) or a LocalizedText.",
		OneOf:       []*jsonschema.Schema{{Type: "string"}, refTo("LocalizedText")},
	}

	setProp(defs, "Block", "type", refTo("BlockType"))
	setProp(defs, "Block", "card_variant", refTo("CardVariant"))
	setProp(defs, "DataRef", "kind", refTo("DataRefKind"))
	setProp(defs, "DataRef", "rule", refTo("DynamicRule"))
	lim := prop(defs, "DataRef", "limit")
	lim.Minimum, lim.Maximum = json.Number("1"), json.Number("40")
	setProp(defs, "SduiAction", "type", refTo("ActionType"))
	setProp(defs, "Doc", "doc_kind", refTo("DocKind"))
	setProp(defs, "Doc", "status", refTo("DocStatus"))
	setProp(defs, "ScreenDoc", "doc_kind", refTo("DocKind"))
	setProp(defs, "SlotIn", "slot_key", refTo("SlotKey"))
	setProp(defs, "ThemeSpec", "palette_id", refTo("PaletteId"))
	setProp(defs, "ThemeSpec", "preset_id", refTo("PresetId"))
	setProp(defs, "ThemeSpec", "mode", refTo("ThemeMode"))
	ov := prop(defs, "ThemeSpec", "overrides")
	ov.PropertyNames = &jsonschema.Schema{Not: &jsonschema.Schema{Enum: []any{"cta", "on_cta"}}}
	ov.AdditionalProperties = &jsonschema.Schema{Type: "string", Pattern: "^#[0-9A-Fa-f]{6}$"}
	ov.Description = "Role colour overrides (#RRGGBB). cta and on_cta are locked and refused."
	setProp(defs, "NavTab", "palette_id", refTo("PaletteId"))
	setProp(defs, "NavTab", "label", refTo("Text"))
	mav := prop(defs, "Block", "min_app_version")
	mav.Pattern = `^\d+\.\d+\.\d+$`
	hyd := prop(defs, "HydrateIn", "refs")
	max := uint64(40)
	hyd.MaxItems = &max

	// Per-block rules from the Studio's own catalogue.
	var rules []*jsonschema.Schema
	for _, b := range studio.BlockCatalogue() {
		then := &jsonschema.Schema{Properties: jsonschema.NewProperties()}
		var req []string
		propsSchema := &jsonschema.Schema{Type: "object", Properties: jsonschema.NewProperties()}
		var propReq []string
		for _, p := range b.Props {
			propsSchema.Properties.Set(p.Name, &jsonschema.Schema{Description: p.Kind + ifNote(p.Note)})
			if p.Required {
				propReq = append(propReq, p.Name)
			}
		}
		propsSchema.Required = propReq
		then.Properties.Set("props", propsSchema)
		if len(b.CardVariants) > 0 {
			then.Properties.Set("card_variant", &jsonschema.Schema{Enum: enumOf(b.CardVariants)})
		} else {
			then.Properties.Set("card_variant", &jsonschema.Schema{Not: &jsonschema.Schema{}})
		}
		if b.CardVariantRequired {
			req = append(req, "card_variant")
		}
		if len(b.DataRefKinds) > 0 {
			dr := &jsonschema.Schema{Properties: jsonschema.NewProperties()}
			dr.Properties.Set("kind", &jsonschema.Schema{Enum: enumOf(b.DataRefKinds)})
			if len(b.Rules) > 0 {
				dr.Properties.Set("rule", &jsonschema.Schema{Enum: enumOf(b.Rules)})
			}
			then.Properties.Set("data_ref", dr)
		} else {
			then.Properties.Set("data_ref", &jsonschema.Schema{Not: &jsonschema.Schema{}})
		}
		if b.DataRefRequired {
			req = append(req, "data_ref")
		}
		if b.ActionRequired {
			req = append(req, "action")
		}
		then.Required = req
		ifs := &jsonschema.Schema{Properties: jsonschema.NewProperties(), Required: []string{"type"}}
		ifs.Properties.Set("type", &jsonschema.Schema{Const: b.Type})
		rules = append(rules, &jsonschema.Schema{If: ifs, Then: then})
	}
	defs["Block"].AllOf = rules

	root := &jsonschema.Schema{
		Version:     "https://json-schema.org/draft/2020-12/schema",
		ID:          "https://api.hyperlocall.in/contracts/sdui_schema.json",
		Title:       "HyperLocall SDUI contract",
		Description: "Generated from internal/studio by `go run ./cmd/contracts`; do not edit by hand. The root validates a doc body an editor saves (PUT /v1/admin/studio/docs/{id}); every other shape is under $defs.",
		Ref:         "#/$defs/DocBody",
		Definitions: defs,
		Extras: map[string]any{
			"x-block-specs":    studio.BlockCatalogue(),
			"x-palettes":       studio.Palettes,
			"x-theme-presets":  studio.ThemePresets,
			"x-contrast-pairs": studio.ContrastPairs,
			"x-cta":            map[string]any{"color": studio.CTAColor, "on_color": studio.OnCTAColor, "gradient": studio.CTAGradient, "locked": true},
			"x-slot-keys":      studio.SlotKeys,
			"x-layouts": map[string]any{"hero_carousel.layout": studio.HeroLayouts, "bento_spotlight_grid.layout": studio.BentoLayouts,
				"product_grid_section.layout": studio.GridLayouts, "brand_spotlight_rail.style": studio.RailStyles,
				"inline_contextual_banner.style": studio.RailStyles, "hero_carousel.height": studio.HeroHeights,
				"category_icon_matrix.style": studio.ShelfStyles, "merchant_header_card.size": studio.HeaderSizes,
				"hero_carousel.corners": studio.HeroCorners, "hero_carousel.dots": studio.HeroDots,
				"horizontal_product_rail.style (stores only)": studio.StoreRailStyles, "card_size (product sections)": studio.CardSizes,
				"inline_contextual_banner.variant": studio.BannerVariants, "inline_contextual_banner.frequency": studio.PopupFrequencies},
			"x-mascot-keys":   mascot.Keys,
			"x-brand-palette": studio.BrandPaletteID,
			"x-cache": map[string]any{
				"compiled_key":   "sdui:doc:{tenant_scope}:{slug}:{zone_id|all}",
				"hydration_key":  "sdui:hyd:{zone}:{kind}:{id}",
				"hydration_ttl":  "60s",
				"above_the_fold": 5,
				"max_refs":       40,
			},
		},
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(root); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// describeDefs copies Go doc comments of the reflected types (and their fields) into the schema.
// It reads the parsed source, so the output does not depend on the working directory.
func describeDefs(src *source, defs jsonschema.Definitions) {
	var pkgs []*pkg
	for _, path := range []string{"studio", "catalog", "media"} {
		if p := src.pkgs[modulePath+"/internal/"+path]; p != nil {
			pkgs = append(pkgs, p)
		}
	}
	for name, d := range defs {
		for _, p := range pkgs {
			spec := p.types[name]
			if spec == nil {
				continue
			}
			if d.Description == "" {
				d.Description = genDeclDoc(p, spec)
			}
			st, ok := spec.Type.(*ast.StructType)
			if !ok || d.Properties == nil {
				break
			}
			for _, f := range st.Fields.List {
				doc := docText(f.Doc)
				if doc == "" {
					doc = docText(f.Comment)
				}
				if doc == "" || f.Tag == nil {
					continue
				}
				raw, _ := strconv.Unquote(f.Tag.Value)
				key, _, _ := strings.Cut(reflect.StructTag(raw).Get("json"), ",")
				if ps, ok := d.Properties.Get(key); ok && ps.Description == "" {
					ps.Description = doc
				}
			}
			break
		}
	}
}

func ifNote(n string) string {
	if n == "" {
		return ""
	}
	return ": " + n
}
