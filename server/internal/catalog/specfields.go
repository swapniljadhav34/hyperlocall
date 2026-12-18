package catalog

import (
	"net/http"
	"strconv"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/perms"
)

// specExamples are the "e.g." hints shown under each product detail box in the console and the
// partner app, so nobody has to guess what to type. A field's own Help wins when it has one.
var specExamples = map[string]string{
	"model": "Galaxy M34 5G", "colour": "Grey and orange", "display": "6.7 inch AMOLED, 120 Hz", "resolution": "2400 x 1080",
	"processor": "Snapdragon 7 Gen 1", "ram_gb": "8", "storage_gb": "128", "rear_camera": "50 MP + 8 MP", "front_camera": "16 MP",
	"battery_mah": "5000", "charging": "33 W fast charging", "connectivity": "Wi-Fi, Bluetooth 5.3, USB-C", "os": "Android 14",
	"build": "Glass back, aluminium frame", "water_rating": "IP54", "weight_g": "190", "dimensions": "163 x 76 x 8",
	"warranty_months": "12", "warranty_note": "1 year on phone, 6 months on charger", "in_the_box": "Phone, charger, cable, SIM tool",
	"power_w": "750", "type": "Running shoes", "size": "UK 9", "material": "Mesh upper, EVA sole", "wash_care": "Hand wash in cold water",
	"size_chart": "UK 7 = 25 cm, UK 8 = 26 cm, UK 9 = 27 cm", "toy_type": "Building blocks", "pieces": "120",
	"bis_licence": "CM/L-1234567", "safety_note": "Small parts. Not for children under 3.", "pack_of": "2", "care": "Wipe with a dry cloth",
	"shelf_life": "6 months", "ingredients": "Wheat flour, sugar, palm oil, milk solids", "storage": "Keep in a cool, dry place",
	"energy_kcal": "480", "protein_g": "7", "carbs_g": "65", "sugar_g": "22", "fat_g": "20", "serves": "2",
	"contains": "Milk, nuts, gluten", "country_of_origin": "India",
}

// SpecField is one detail box: the template's field plus an example of what to type.
type SpecField struct {
	Field
	Example string `json:"example,omitempty"`
}

// SpecFields is what a category's products are asked for.
type SpecFields struct {
	CategoryID   int64       `json:"category_id"`
	TemplateKey  string      `json:"template_key"`
	TemplateName string      `json:"template_name"`
	Fields       []SpecField `json:"fields"`
}

// specRoutes registers the detail-box lists for the console and the partner app.
func (s *Service) specRoutes(mux *http.ServeMux) {
	mux.Handle("GET /v1/admin/catalog/spec-fields", perms.AdminRoute(s.Tokens, perms.AdminReadOnly)(http.HandlerFunc(s.specFields)))
	mux.Handle("GET /v1/partner/catalog/spec-fields", s.Tokens.Require([]string{auth.KindPartner})(http.HandlerFunc(s.specFields)))
}

// specFields answers GET spec-fields?category_id=: the product details this category asks for,
// in order, with choices, whether each is needed and an example. A category with no template
// answers an empty list.
func (s *Service) specFields(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.URL.Query().Get("category_id"), 10, 64)
	if err != nil || id <= 0 {
		httpx.WriteError(w, r, httpx.BadRequest("bad_category", "Pick a category first."))
		return
	}
	cat, ok, err := s.Catalog.CategoryByID(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if !ok {
		httpx.WriteError(w, r, httpx.NotFound("Category not found."))
		return
	}
	tpl, _ := TemplateByKey(cat.Config.SpecTemplate)
	out := SpecFields{CategoryID: id, TemplateKey: tpl.Key, TemplateName: tpl.Name, Fields: make([]SpecField, 0, len(tpl.Fields))}
	for _, f := range tpl.Fields {
		sf := SpecField{Field: f, Example: specExamples[f.Key]}
		if len(f.Options) > 0 {
			sf.Example = ""
		}
		out.Fields = append(out.Fields, sf)
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}
