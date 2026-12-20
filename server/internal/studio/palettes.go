package studio

// The 16 Material 3 Expressive palettes a Studio doc picks from (theme_spec.palette_id), the
// festival presets that name one, and the WCAG checks.
//
// Each palette is built from a hue the way Material 3 builds tonal palettes: every role sits at a
// fixed tone (L* lightness), so primary is tone 40 in light mode and tone 80 in dark mode for every
// hue, and each text-on-colour pair keeps the same contrast whatever the hue. The tones are turned
// into sRGB by finding, along the hue's HSL line, the colour with that tone's relative luminance.
// The unit test checks every pair at 4.5:1 or more (outline against surface at 3:1, as it is not text).
//
// The conversion CTA (add to cart, pay) is the brand violet #5125D3 with white text (7.5:1) in every palette and
// both modes, and no doc can override it.

import (
	"encoding/hex"
	"fmt"
	"hash/fnv"
	"math"
	"regexp"
	"slices"
	"strings"
)

// hexColor is "#RRGGBB".
var hexColor = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

// CTA colours, locked: the brand palette's blue (colorhunt 6367FF-8494FF-C9BEFF-FFDBFD), as the
// owner's reference screens draw the Add and Pay buttons. The button runs #4447D9 to #5558F0, one
// step deeper than #6367FF, so white words read at 5.2:1 or more on both ends (#6367FF is 4.27:1,
// under AA); the apps add a periwinkle glow under it. CTAColor is its flat colour.
var CTAGradient = []string{"#4447D9", "#5558F0"}

// CTA colours, locked.
const (
	CTAColor   = "#5558F0"
	OnCTAColor = "#FFFFFF"
)

// lockedRoles can never be overridden by a doc.
var lockedRoles = map[string]bool{"cta": true, "on_cta": true}

// Palette is one Material 3 Expressive palette.
type Palette struct {
	ID    string            `json:"id"`
	Name  string            `json:"name"`
	Seed  string            `json:"seed"`
	Light map[string]string `json:"light"`
	Dark  map[string]string `json:"dark"`
	// Gradient is the header gradient (top to bottom), when the palette has one.
	Gradient []string `json:"gradient,omitempty"`
	// Accents are extra brand colours for badges and illustrations (never text on white).
	Accents []string `json:"accents,omitempty"`
	// Glow is a soft light drawn over a corner of the header (never under its words), so a light
	// palette shows while the words stay on the readable gradient.
	Glow []string `json:"glow,omitempty"`
}

// ResolvedTheme is a doc's theme as the apps get it: both modes' roles, overrides applied.
type ResolvedTheme struct {
	PaletteID  string            `json:"palette_id"`
	PresetID   string            `json:"preset_id,omitempty"`
	Mode       string            `json:"mode"`
	Decoration string            `json:"decoration,omitempty"`
	Light      map[string]string `json:"light"`
	Dark       map[string]string `json:"dark"`
	// Gradient is the header gradient and OnGradient the text colour on it (AA on both ends).
	Gradient   []string `json:"gradient,omitempty"`
	OnGradient string   `json:"on_gradient,omitempty"`
	// GradientScrim is a #RRGGBBAA wash the app lays over a bright gradient under its text, so
	// on_gradient stays readable (4.5:1 on both ends); empty when not needed.
	GradientScrim string   `json:"gradient_scrim,omitempty"`
	Accents       []string `json:"accents,omitempty"`
	// Glow is the header's corner light (the palette's), drawn away from its words.
	Glow []string `json:"glow,omitempty"`
}

// ThemePreset is a reusable theme (the old themes and festivals): a palette and a decoration.
type ThemePreset struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	PaletteID  string `json:"palette_id"`
	Decoration string `json:"decoration,omitempty"`
	// Gradient overrides the palette's header gradient (the brand gradients).
	Gradient []string `json:"gradient,omitempty"`
}

// paletteSeeds are the 16 palettes: hue (degrees) and saturation of the primary colour.
var paletteSeeds = []struct {
	id, name string
	hue, sat float64
}{
	{"fresh_green", "Fresh Green", 135, 0.55},
	{"ocean_blue", "Ocean Blue", 208, 0.75},
	{"royal_indigo", "Royal Indigo", 236, 0.60},
	{"grape_purple", "Grape Purple", 272, 0.55},
	{"orchid_pink", "Orchid Pink", 318, 0.55},
	{"festive_rose", "Festive Rose", 345, 0.70},
	{"chili_red", "Chili Red", 4, 0.70},
	{"saffron_orange", "Saffron Orange", 26, 0.85},
	{"mango_yellow", "Mango Yellow", 45, 0.90},
	{"lime_zest", "Lime Zest", 78, 0.60},
	{"mint_teal", "Mint Teal", 165, 0.55},
	{"lagoon_cyan", "Lagoon Cyan", 188, 0.70},
	{"slate_steel", "Slate Steel", 212, 0.18},
	{"cocoa_brown", "Cocoa Brown", 24, 0.35},
	{"plum_wine", "Plum Wine", 300, 0.35},
	{"midnight_navy", "Midnight Navy", 224, 0.45},
}

// ThemePresets are the reusable themes, festivals included.
var ThemePresets = []ThemePreset{
	{ID: "everyday", Name: "Everyday", PaletteID: "fresh_green"},
	{ID: "diwali", Name: "Diwali", PaletteID: "saffron_orange", Decoration: "diyas"},
	{ID: "holi", Name: "Holi", PaletteID: "orchid_pink", Decoration: "colours"},
	{ID: "ganesh_chaturthi", Name: "Ganesh Chaturthi", PaletteID: "mango_yellow", Decoration: "marigold"},
	{ID: "navratri", Name: "Navratri", PaletteID: "festive_rose", Decoration: "garba"},
	{ID: "eid", Name: "Eid", PaletteID: "mint_teal", Decoration: "crescent"},
	{ID: "christmas", Name: "Christmas", PaletteID: "chili_red", Decoration: "snow"},
	{ID: "independence_day", Name: "Independence Day", PaletteID: "saffron_orange", Decoration: "tricolour"},
	{ID: "monsoon", Name: "Monsoon", PaletteID: "lagoon_cyan", Decoration: "rain"},
	{ID: "gudi_padwa", Name: "Gudi Padwa", PaletteID: "grape_purple", Decoration: "gudi"},
	{ID: "night_sale", Name: "Night Sale", PaletteID: "midnight_navy"},
	{ID: "raksha_bandhan", Name: "Raksha Bandhan", PaletteID: "festive_rose", Decoration: "rakhi"},
	// The brand gradients (muscket/color pellete).
	{ID: "hl_pink_violet", Name: "Pink to Violet", PaletteID: BrandPaletteID, Gradient: []string{"#E40068", "#6B00BE"}},
	{ID: "hl_mint_indigo", Name: "Mint to Indigo", PaletteID: BrandPaletteID, Gradient: []string{"#10DCAC", "#5125D3"}},
	{ID: "hl_yellow_red", Name: "Yellow to Red", PaletteID: BrandPaletteID, Gradient: []string{"#ECD82D", "#E40068"}},
	{ID: "hl_cyan_magenta", Name: "Cyan to Magenta", PaletteID: BrandPaletteID, Gradient: []string{"#14B2C1", "#DC14CA"}},
	{ID: "big_sale_days", Name: "Big Sale Days", PaletteID: BrandPaletteID, Decoration: "confetti", Gradient: []string{"#E40068", "#6B00BE"}},
}

// BrandPaletteID is HyperLocall's own palette, the default of every app screen.
const BrandPaletteID = "hyperlocall"

// brandPalette is palette #17, picked by hand from the brand palette (not generated from a hue).
func brandPalette() Palette {
	return Palette{ID: BrandPaletteID, Name: "HyperLocall", Seed: "#4A2F9B",
		// The words sit on the deep blue; the owner's palette (#6367FF #8494FF #C9BEFF #FFDBFD)
		// is the glow and the accents.
		Gradient: []string{"#4F52E6", "#5558F0"},
		Glow:     []string{"#8494FF", "#C9BEFF", "#FFDBFD"},
		Accents:  []string{"#6367FF", "#8494FF", "#C9BEFF", "#FFDBFD", "#E40068", "#10DCAC", "#14B2C1", "#ECD82D"},
		Light: map[string]string{
			"primary": "#4A2F9B", "on_primary": "#FFFFFF", "primary_container": "#E9E1FF", "on_primary_container": "#180D60",
			"secondary": "#5125D3", "on_secondary": "#FFFFFF", "secondary_container": "#FFD9DE", "on_secondary_container": "#280053",
			"tertiary": "#6B00BE", "on_tertiary": "#FFFFFF", "tertiary_container": "#B8F5E4", "on_tertiary_container": "#1A1A4A",
			"error": "#BA1A1A", "on_error": "#FFFFFF",
			"surface": "#FCFAFF", "on_surface": "#1A1A4A", "surface_container": "#F3EFFC", "surface_container_high": "#ECE6F8",
			"on_surface_variant": "#4A4566", "outline": "#7A7592",
		},
		Dark: map[string]string{
			"primary": "#CBBEFF", "on_primary": "#180D60", "primary_container": "#4A2F9B", "on_primary_container": "#E9E1FF",
			"secondary": "#C8B6FF", "on_secondary": "#16066A", "secondary_container": "#5125D3", "on_secondary_container": "#FFFFFF",
			"tertiary": "#7FF0D2", "on_tertiary": "#1A1A4A", "tertiary_container": "#6B00BE", "on_tertiary_container": "#FFFFFF",
			"error": "#FFB4AB", "on_error": "#690005",
			"surface": "#120A33", "on_surface": "#ECE6F8", "surface_container": "#1C1442", "surface_container_high": "#261D4F",
			"on_surface_variant": "#CBC4E0", "outline": "#958FAD",
		},
	}
}

// onGradient is the text colour for a gradient, and the scrim the text needs: white or the brand
// ink when either reads at 4.5:1 on both ends, else white over the lightest ink wash that makes it.
func onGradient(g []string) (text, scrim string) {
	if len(g) == 0 {
		return "", ""
	}
	minOn := func(c string, alpha float64) float64 {
		m := math.Inf(1)
		for _, e := range g {
			m = math.Min(m, Contrast(c, blend(e, brandInk, alpha)))
		}
		return m
	}
	for _, c := range []string{"#FFFFFF", brandInk} {
		if minOn(c, 0) >= 4.5 {
			return c, ""
		}
	}
	for a := 10; a <= 90; a += 5 {
		if minOn("#FFFFFF", float64(a)/100) >= 4.5 {
			return "#FFFFFF", fmt.Sprintf("%s%02X", brandInk, int(math.Round(float64(a)/100*255)))
		}
	}
	return "#FFFFFF", brandInk + "E6"
}

// brandInk is the brand's darkest tone, used for text and scrims.
const brandInk = "#180D60"

// blend lays colour over at alpha on top of base (both "#RRGGBB").
func blend(base, over string, alpha float64) string {
	b, _ := hex.DecodeString(strings.TrimPrefix(base, "#"))
	o, _ := hex.DecodeString(strings.TrimPrefix(over, "#"))
	if len(b) != 3 || len(o) != 3 {
		return base
	}
	out := make([]byte, 3)
	for i := range out {
		out[i] = byte(math.Round(float64(b[i])*(1-alpha) + float64(o[i])*alpha))
	}
	return "#" + strings.ToUpper(hex.EncodeToString(out))
}

// Palettes are the 16 generated palettes in the order above, then the brand palette (#17).
var Palettes = append(buildPalettes(), withCTA(brandPalette()))

func withCTA(p Palette) Palette {
	for _, m := range []map[string]string{p.Light, p.Dark} {
		m["cta"], m["on_cta"] = CTAColor, OnCTAColor
	}
	return p
}

var paletteByID = func() map[string]Palette {
	m := map[string]Palette{}
	for _, p := range Palettes {
		m[p.ID] = p
	}
	return m
}()

// PaletteByID finds a palette.
func PaletteByID(id string) (Palette, bool) {
	p, ok := paletteByID[id]
	return p, ok
}

// presetByID finds a theme preset.
func presetByID(id string) (ThemePreset, bool) {
	for _, p := range ThemePresets {
		if p.ID == id {
			return p, true
		}
	}
	return ThemePreset{}, false
}

// ShufflePalette picks another palette for the Studio's Shuffle button: a stable pick from seed
// that is never the current one.
func ShufflePalette(current, seed string) Palette {
	h := fnv.New32a()
	_, _ = h.Write([]byte(seed))
	n := len(Palettes)
	i := int(h.Sum32() % uint32(n))
	if Palettes[i].ID == current {
		i = (i + 1) % n
	}
	return Palettes[i]
}

// role tones: light and dark tone of each role, as Material 3 sets them.
type roleTone struct {
	role        string
	light, dark float64
	// family picks the hue: p primary, s secondary, t tertiary, n neutral, v neutral variant, e error.
	family byte
}

var roleTones = []roleTone{
	{"primary", 40, 80, 'p'}, {"on_primary", 100, 20, 'p'},
	{"primary_container", 90, 30, 'p'}, {"on_primary_container", 10, 90, 'p'},
	{"secondary", 40, 80, 's'}, {"on_secondary", 100, 20, 's'},
	{"secondary_container", 90, 30, 's'}, {"on_secondary_container", 10, 90, 's'},
	{"tertiary", 40, 80, 't'}, {"on_tertiary", 100, 20, 't'},
	{"tertiary_container", 90, 30, 't'}, {"on_tertiary_container", 10, 90, 't'},
	{"error", 40, 80, 'e'}, {"on_error", 100, 20, 'e'},
	{"surface", 98, 6, 'n'}, {"on_surface", 10, 90, 'n'},
	{"surface_container", 94, 12, 'n'}, {"surface_container_high", 92, 17, 'n'},
	{"on_surface_variant", 30, 80, 'v'}, {"outline", 50, 60, 'v'},
}

// ContrastPairs are the (text, background) pairs that must reach 4.5:1.
var ContrastPairs = [][2]string{
	{"on_primary", "primary"}, {"on_primary_container", "primary_container"},
	{"on_secondary", "secondary"}, {"on_secondary_container", "secondary_container"},
	{"on_tertiary", "tertiary"}, {"on_tertiary_container", "tertiary_container"},
	{"on_error", "error"}, {"on_surface", "surface"}, {"on_surface", "surface_container"},
	{"on_surface", "surface_container_high"}, {"on_surface_variant", "surface"}, {"on_surface_variant", "surface_container"},
	{"primary", "surface"}, {"on_cta", "cta"},
}

// buildPalettes turns the seeds into role colours.
func buildPalettes() []Palette {
	out := make([]Palette, 0, len(paletteSeeds))
	for _, s := range paletteSeeds {
		hues := map[byte][2]float64{
			'p': {s.hue, s.sat},
			's': {s.hue, s.sat * 0.35},
			't': {math.Mod(s.hue+60, 360), math.Min(s.sat*0.7+0.1, 0.8)},
			'n': {s.hue, 0.06},
			'v': {s.hue, 0.12},
			'e': {4, 0.70},
		}
		p := Palette{ID: s.id, Name: s.name, Light: map[string]string{}, Dark: map[string]string{}}
		for _, rt := range roleTones {
			h := hues[rt.family]
			p.Light[rt.role] = toneColor(h[0], h[1], rt.light)
			p.Dark[rt.role] = toneColor(h[0], h[1], rt.dark)
		}
		p.Seed = p.Light["primary"]
		// The header gradient: the primary hue, deep to medium (white text reads on it).
		p.Gradient = []string{toneColor(s.hue, s.sat, 25), toneColor(s.hue, s.sat, 42)}
		for _, m := range []map[string]string{p.Light, p.Dark} {
			m["cta"], m["on_cta"] = CTAColor, OnCTAColor
		}
		out = append(out, p)
	}
	return out
}

// toneColor is the sRGB colour of hue and saturation whose relative luminance matches tone (L*).
func toneColor(hue, sat, tone float64) string {
	if tone >= 100 {
		return "#FFFFFF"
	}
	if tone <= 0 {
		return "#000000"
	}
	want := toneLuminance(tone)
	lo, hi := 0.0, 1.0
	for range 40 {
		mid := (lo + hi) / 2
		r, g, b := hslToRGB(hue, sat, mid)
		if rgbLuminance(r, g, b) < want {
			lo = mid
		} else {
			hi = mid
		}
	}
	r, g, b := hslToRGB(hue, sat, (lo+hi)/2)
	return fmt.Sprintf("#%02X%02X%02X", to255(r), to255(g), to255(b))
}

// toneLuminance is CIE L* (tone 0-100) as relative luminance Y.
func toneLuminance(tone float64) float64 {
	f := (tone + 16) / 116
	if f*f*f > 0.008856 {
		return f * f * f
	}
	return tone / 903.3
}

func to255(x float64) int { return int(math.Round(math.Max(0, math.Min(1, x)) * 255)) }

func hslToRGB(h, s, l float64) (float64, float64, float64) {
	c := (1 - math.Abs(2*l-1)) * s
	hp := math.Mod(h, 360) / 60
	x := c * (1 - math.Abs(math.Mod(hp, 2)-1))
	var r, g, b float64
	switch {
	case hp < 1:
		r, g = c, x
	case hp < 2:
		r, g = x, c
	case hp < 3:
		g, b = c, x
	case hp < 4:
		g, b = x, c
	case hp < 5:
		r, b = x, c
	default:
		r, b = c, x
	}
	m := l - c/2
	return r + m, g + m, b + m
}

func channel(x float64) float64 {
	if x <= 0.03928 {
		return x / 12.92
	}
	return math.Pow((x+0.055)/1.055, 2.4)
}

func rgbLuminance(r, g, b float64) float64 {
	return 0.2126*channel(r) + 0.7152*channel(g) + 0.0722*channel(b)
}

// luminance is the relative luminance of "#RRGGBB" (0 for anything else).
func luminance(c string) float64 {
	if !hexColor.MatchString(c) {
		return 0
	}
	raw, err := hex.DecodeString(c[1:])
	if err != nil {
		return 0
	}
	return rgbLuminance(float64(raw[0])/255, float64(raw[1])/255, float64(raw[2])/255)
}

// Contrast is the WCAG contrast ratio of two colours (1 to 21).
func Contrast(a, b string) float64 {
	la, lb := luminance(a), luminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// checkRoles reports the first pair below 4.5:1 ("" when all pass).
func checkRoles(roles map[string]string) string {
	for _, p := range ContrastPairs {
		if c := Contrast(roles[p[0]], roles[p[1]]); c < 4.5 {
			return fmt.Sprintf("%s on %s is %.2f:1 (needs 4.5:1)", p[0], p[1], c)
		}
	}
	if c := Contrast(roles["outline"], roles["surface"]); c < 3 {
		return fmt.Sprintf("outline on surface is %.2f:1 (needs 3:1)", c)
	}
	return ""
}

// ResolveTheme turns a theme spec into both modes' roles. The spec must have been validated.
func ResolveTheme(t ThemeSpec) ResolvedTheme {
	paletteID := t.PaletteID
	out := ResolvedTheme{PresetID: t.PresetID, Mode: t.Mode, Decoration: t.Decoration}
	if pr, ok := presetByID(t.PresetID); ok {
		if paletteID == "" {
			paletteID = pr.PaletteID
		}
		if out.Decoration == "" {
			out.Decoration = pr.Decoration
		}
		out.Gradient = slices.Clone(pr.Gradient)
	}
	p, ok := PaletteByID(paletteID)
	if !ok {
		p = Palettes[0]
	}
	out.PaletteID = p.ID
	if len(out.Gradient) == 0 {
		out.Gradient = slices.Clone(p.Gradient)
		out.Glow = slices.Clone(p.Glow) // a preset's own gradient has no glow
	}
	out.OnGradient, out.GradientScrim = onGradient(out.Gradient)
	out.Accents = slices.Clone(p.Accents)
	if out.Mode == "" {
		out.Mode = "system"
	}
	out.Light, out.Dark = map[string]string{}, map[string]string{}
	for k, v := range p.Light {
		out.Light[k] = v
	}
	for k, v := range p.Dark {
		out.Dark[k] = v
	}
	for k, v := range t.Overrides {
		role, mode, _ := strings.Cut(k, ".") // "primary" (both modes) or "primary.dark"
		if lockedRoles[role] {
			continue
		}
		v = strings.ToUpper(v)
		if mode == "" || mode == "light" {
			out.Light[role] = v
		}
		if mode == "" || mode == "dark" {
			out.Dark[role] = v
		}
	}
	return out
}
