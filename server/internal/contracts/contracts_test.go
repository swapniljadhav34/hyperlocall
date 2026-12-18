package contracts

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"hyperlocall/internal/studio"
)

// The generated files and the server must agree: run `go run ./cmd/contracts` after changing a
// route, a request or answer type, or a Studio rule.
func generated(t *testing.T) Files {
	t.Helper()
	files, _, err := Generate(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestContractFilesAreUpToDate(t *testing.T) {
	for name, want := range generated(t) {
		have, err := os.ReadFile(filepath.Join("..", "..", "..", "contracts", name))
		if err != nil {
			t.Fatalf("%s: %v (run go run ./cmd/contracts)", name, err)
		}
		// Git on Windows may check the files out with CRLF.
		have = bytes.ReplaceAll(have, []byte("\r\n"), []byte("\n"))
		if !bytes.Equal(have, want) {
			t.Errorf("contracts/%s is out of date: run go run ./cmd/contracts from server/", name)
		}
	}
}

func TestGenerateIsDeterministic(t *testing.T) {
	a, b := generated(t), generated(t)
	for name := range a {
		if !bytes.Equal(a[name], b[name]) {
			t.Errorf("%s differs between two runs", name)
		}
	}
}

func TestOpenAPIIsConsistent(t *testing.T) {
	var doc map[string]any
	if err := yaml.Unmarshal(generated(t)["openapi.yaml"], &doc); err != nil {
		t.Fatalf("openapi.yaml is not YAML: %v", err)
	}
	if doc["openapi"] != "3.1.0" {
		t.Fatalf("openapi = %v", doc["openapi"])
	}
	comps := doc["components"].(map[string]any)
	schemas := comps["schemas"].(map[string]any)
	params := comps["parameters"].(map[string]any)
	responses := comps["responses"].(map[string]any)

	// Every $ref points at something.
	var walk func(v any, at string)
	walk = func(v any, at string) {
		switch x := v.(type) {
		case map[string]any:
			if r, ok := x["$ref"].(string); ok {
				parts := strings.Split(strings.TrimPrefix(r, "#/components/"), "/")
				var table map[string]any
				switch parts[0] {
				case "schemas":
					table = schemas
				case "parameters":
					table = params
				case "responses":
					table = responses
				}
				if len(parts) != 2 || table == nil || table[parts[1]] == nil {
					t.Errorf("%s: dangling $ref %s", at, r)
				}
			}
			for k, e := range x {
				walk(e, at+"/"+k)
			}
		case []any:
			for _, e := range x {
				walk(e, at)
			}
		}
	}
	walk(doc, "#")

	tmpl := regexp.MustCompile(`\{([^}]+)\}`)
	ids := map[string]string{}
	counts := map[string]int{}
	for path, item := range doc["paths"].(map[string]any) {
		for method, raw := range item.(map[string]any) {
			op := raw.(map[string]any)
			at := strings.ToUpper(method) + " " + path
			id, _ := op["operationId"].(string)
			if prev, dup := ids[id]; dup || id == "" {
				t.Errorf("%s: operationId %q not unique (also %s)", at, id, prev)
			}
			ids[id] = at
			tags := op["tags"].([]any)
			counts[tags[0].(string)]++
			declared := map[string]bool{}
			for _, p := range asSlice(op["parameters"]) {
				pm := p.(map[string]any)
				if pm["in"] == "path" {
					declared[pm["name"].(string)] = true
				}
			}
			for _, m := range tmpl.FindAllStringSubmatch(path, -1) {
				if !declared[m[1]] {
					t.Errorf("%s: path parameter %s not declared", at, m[1])
				}
				delete(declared, m[1])
			}
			if len(declared) > 0 {
				t.Errorf("%s: path parameters %v not in the path", at, declared)
			}
			if _, ok := op["responses"].(map[string]any)["default"]; !ok {
				t.Errorf("%s: no default error answer", at)
			}
			if tags[0] != "Public" && tags[0] != "Webhooks" && tags[0] != "Ops" && len(asSlice(op["security"])) == 0 {
				t.Errorf("%s: signed-in route without security", at)
			}
		}
	}
	for _, tag := range []string{"Customer", "Partner", "Pilot", "Admin", "Public", "Webhooks"} {
		if counts[tag] == 0 {
			t.Errorf("no %s routes", tag)
		}
	}

	// The Stage 1 routes are in the contract; the removed ones are not.
	paths := doc["paths"].(map[string]any)
	for _, p := range []string{"/v1/screens/{slug}", "/v1/mascot", "/v1/admin/mascot/{key}", "/v1/stores/{store_id}/screens/{slug}", "/v1/discovery/hydrate",
		"/v1/slots/resolve", "/v1/partner/consents/otp", "/v1/partner/consents/verify",
		"/v1/admin/orders/{id}/geofence-override", "/v1/admin/studio/docs", "/v1/admin/studio/palettes", "/v1/admin/studio/blocks",
		// Direct-to-store UPI with UTR, store/finance confirmation, prepaid tokens and pilot dues stay.
		"/v1/orders/{id}/pay/utr", "/v1/partner/payments/{id}/received", "/v1/admin/payments/{id}/confirm",
		"/v1/partner/credits/topup", "/v1/pilot/credits/topup", "/v1/pilot/collect-upi", "/v1/me/pilot-dues",
		"/v1/partner/pilot-dues", "/v1/admin/pilot-dues/{id}/waive"} {
		if paths[p] == nil {
			t.Errorf("missing %s", p)
		}
	}
	for p := range paths {
		for _, gone := range []string{"/garage", "media3d", "/3d", "/v1/heroes", "/v1/layouts", "/v1/festivals",
			"/v1/admin/banners", "/v1/admin/themes", "/v1/admin/sections", "/v1/tabs/", "/v1/basket/suggestion"} {
			if strings.Contains(p, gone) {
				t.Errorf("removed route still registered: %s", p)
			}
		}
	}
}

func asSlice(v any) []any {
	s, _ := v.([]any)
	return s
}

func TestSDUISchemaMatchesStudio(t *testing.T) {
	var s struct {
		Defs  map[string]map[string]any `json:"$defs"`
		CTA   map[string]any            `json:"x-cta"`
		Pals  []studio.Palette          `json:"x-palettes"`
		Specs []studio.BlockInfo        `json:"x-block-specs"`
	}
	if err := json.Unmarshal(generated(t)["sdui_schema.json"], &s); err != nil {
		t.Fatal(err)
	}
	enum := func(def string) []string {
		var out []string
		for _, v := range s.Defs[def]["enum"].([]any) {
			out = append(out, v.(string))
		}
		return out
	}
	check := func(def string, want []string) {
		got := enum(def)
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("%s = %v, want %v", def, got, want)
		}
	}
	check("BlockType", studio.BlockTypes)
	check("CardVariant", studio.CardVariants)
	check("DocKind", studio.DocKinds)
	check("SlotKey", studio.SlotKeys)
	if len(studio.BlockTypes) != 14 || len(s.Specs) != 14 {
		t.Errorf("want 14 blocks, have %d / %d", len(studio.BlockTypes), len(s.Specs))
	}
	if len(s.Pals) != 17 {
		t.Errorf("want 16 palettes and the brand palette, have %d", len(s.Pals))
	}
	if s.CTA["color"] != "#5125D3" || s.CTA["locked"] != true {
		t.Errorf("CTA = %v", s.CTA)
	}
	for _, name := range []string{"Block", "DataRef", "SduiAction", "ThemeSpec", "DocBody", "Screen", "SlotAnswer", "Hydration", "NavTab"} {
		if s.Defs[name] == nil {
			t.Errorf("no $defs/%s", name)
		}
	}
	// Product cards carry the legal metrology label.
	label, ok := s.Defs["LabelFacts"]["properties"].(map[string]any)
	if !ok {
		t.Fatal("no LabelFacts")
	}
	for _, k := range []string{"mrp_paise", "net_qty", "expiry_or_best_before", "country_of_origin", "manufacturer", "veg_type", "fssai_number"} {
		if label[k] == nil {
			t.Errorf("LabelFacts has no %s", k)
		}
	}
}
