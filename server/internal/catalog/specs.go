// Package catalog holds the master catalogue (products with GTIN, HSN/SAC, brand, unit, country of
// origin, specs and variants), the stores' offers on them (price, MRP, open-box grades, per-order
// limits), bulk import, and the customer's product, store and search views. The seller is always
// shown with each offer (Consumer Protection (E-Commerce) Rules, 2020). (Lawyer)
package catalog

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"hyperlocall/internal/httpx"
)

// Field is one product detail a spec template asks for.
type Field struct {
	Key      string   `json:"key"`
	Label    string   `json:"label"`
	Group    string   `json:"group,omitempty"`   // heading in the Technical Specs sheet
	Options  []string `json:"options,omitempty"` // a fixed list to choose from
	Number   bool     `json:"number,omitempty"`  // digits only
	Required bool     `json:"required,omitempty"`
	Long     bool     `json:"long,omitempty"` // up to 300 characters instead of 80
	KeyCard  bool     `json:"key_card,omitempty"`
	Help     string   `json:"help,omitempty"`
}

// Template is the list of details for one kind of product (chosen per category in the set-up).
type Template struct {
	Key    string  `json:"key"`
	Name   string  `json:"name"`
	Fields []Field `json:"fields"`
}

// country is on every non-food template (E-Commerce Rules 2020). (Lawyer)
var country = Field{Key: "country_of_origin", Label: "Country of origin", Group: "General", Required: true,
	Help: "The law asks for this on every listing, for example India."}

// ToyAgeGroups are the age groups of a toy, youngest first. "14+ years" needs no BIS licence.
var ToyAgeGroups = []string{"Under 1 year", "1-3 years", "3-5 years", "5-8 years", "8-12 years", "12-14 years", "14+ years"}

// Templates are the spec templates. The four fields marked KeyCard in electronics are the key spec
// cards on the product page (display, processor, camera, battery).
var Templates = []Template{
	{Key: "", Name: "No details (groceries, fresh)"},
	{Key: "electronics_full", Name: "Electronics and mobiles (full specs)", Fields: []Field{
		{Key: "model", Label: "Model", Group: "General", Required: true},
		{Key: "colour", Label: "Colour", Group: "General"},
		{Key: "display", Label: "Display", Group: "Display", Required: true, KeyCard: true, Help: "For example 6.7 inch AMOLED, 120 Hz."},
		{Key: "resolution", Label: "Resolution", Group: "Display"},
		{Key: "processor", Label: "Processor", Group: "Performance", Required: true, KeyCard: true},
		{Key: "ram_gb", Label: "RAM (GB)", Group: "Performance", Number: true, Required: true},
		{Key: "storage_gb", Label: "Storage (GB)", Group: "Performance", Number: true, Required: true},
		{Key: "expandable_storage", Label: "Expandable storage", Group: "Performance", Options: []string{"Yes", "No"}},
		{Key: "rear_camera", Label: "Rear camera", Group: "Camera", KeyCard: true, Help: "For example 50 MP + 8 MP."},
		{Key: "front_camera", Label: "Front camera", Group: "Camera"},
		{Key: "battery_mah", Label: "Battery (mAh)", Group: "Battery", Number: true, Required: true, KeyCard: true},
		{Key: "charging", Label: "Charging", Group: "Battery", Help: "For example 33 W fast charging."},
		{Key: "network", Label: "Network", Group: "Connectivity", Options: []string{"5G", "4G", "Wi-Fi only", "None"}},
		{Key: "sim", Label: "SIM", Group: "Connectivity", Options: []string{"Dual SIM", "Single SIM", "eSIM", "None"}},
		{Key: "connectivity", Label: "Other connectivity", Group: "Connectivity", Long: true, Help: "Wi-Fi, Bluetooth, NFC, USB-C ..."},
		{Key: "os", Label: "Operating system", Group: "General"},
		{Key: "build", Label: "Build", Group: "Design", Help: "For example glass back, aluminium frame."},
		{Key: "water_rating", Label: "Water and dust rating", Group: "Design", Help: "For example IP54."},
		{Key: "weight_g", Label: "Weight (g)", Group: "Design", Number: true},
		{Key: "dimensions", Label: "Size (mm)", Group: "Design", Help: "Height x width x depth."},
		{Key: "warranty_months", Label: "Warranty (months)", Group: "Warranty", Number: true, Required: true},
		{Key: "warranty_note", Label: "Warranty details", Group: "Warranty", Long: true},
		{Key: "in_the_box", Label: "In the box", Group: "Warranty", Long: true, Required: true},
		country,
	}},
	{Key: "electronics_basic", Name: "Electronics accessories and appliances", Fields: []Field{
		{Key: "model", Label: "Model", Group: "General", Required: true},
		{Key: "colour", Label: "Colour", Group: "General", KeyCard: true},
		{Key: "power_w", Label: "Power (W)", Group: "General", Number: true},
		{Key: "connectivity", Label: "Connectivity", Group: "General", Long: true, KeyCard: true},
		{Key: "battery_mah", Label: "Battery (mAh)", Group: "General", Number: true, KeyCard: true},
		{Key: "warranty_months", Label: "Warranty (months)", Group: "Warranty", Number: true, Required: true, KeyCard: true},
		{Key: "in_the_box", Label: "In the box", Group: "Warranty", Long: true},
		country,
	}},
	{Key: "fashion", Name: "Clothes and footwear", Fields: []Field{
		{Key: "gender", Label: "For", Required: true, Options: []string{"Men", "Women", "Boys", "Girls", "Unisex", "Infants"}},
		{Key: "type", Label: "Type", Required: true},
		{Key: "size", Label: "Size", Required: true, Help: "For example M, 32, UK 8 or 2-3 years."},
		{Key: "colour", Label: "Colour", Required: true, KeyCard: true},
		{Key: "material", Label: "Fabric or material", Required: true, Help: "For example 100% cotton.", KeyCard: true},
		{Key: "fit", Label: "Fit", Options: []string{"Regular", "Slim", "Relaxed", "Oversized"}, KeyCard: true},
		{Key: "occasion", KeyCard: true, Label: "Occasion", Options: []string{"Casual", "Formal", "Party", "Festive", "Sports", "School", "Daily wear"}},
		{Key: "wash_care", Label: "Wash care", Long: true},
		{Key: "size_chart", Label: "Size chart", Long: true},
		country,
	}},
	{Key: "toys", Name: "Toys", Fields: []Field{
		{Key: "age_group", Label: "Age group", Required: true, Options: ToyAgeGroups},
		{Key: "toy_type", Label: "Type", Required: true},
		{Key: "material", Label: "Material"},
		{Key: "pieces", Label: "Number of pieces", Number: true},
		{Key: "battery", Label: "Batteries", Options: []string{"None", "Batteries included", "Batteries needed (not included)", "Rechargeable"}},
		{Key: "bis_licence", Label: "BIS licence number (CM/L)", Help: "Needed for every toy for children under 14; printed beside the ISI mark."},
		{Key: "safety_note", Label: "Safety note", Long: true},
		country,
	}},
	{Key: "general", Name: "General goods (stationery, home)", Fields: []Field{
		{Key: "type", Label: "What it is", Required: true},
		{Key: "material", Label: "Material"},
		{Key: "colour", Label: "Colour"},
		{Key: "size", Label: "Size"},
		{Key: "pack_of", Label: "Pack of", Number: true},
		{Key: "warranty_months", Label: "Warranty (months)", Number: true},
		{Key: "care", Label: "Care", Long: true},
		country,
	}},
	// food is cooked food and sweets: the veg mark is required (FSSAI labelling) and shown on every
	// card; size tiles come from the product's variants (Small / Medium / Large), not from here.
	{Key: "packaged_food", Name: "Packaged food and drinks (with nutrition)", Fields: []Field{
		{Key: "diet", Label: "Diet", Options: []string{"Veg", "Non-veg", "Egg", "Vegan"}, KeyCard: true},
		{Key: "shelf_life", Label: "Shelf life", KeyCard: true},
		{Key: "ingredients", Label: "Ingredients", Long: true},
		{Key: "storage", Label: "Storage", Long: true},
		{Key: "energy_kcal", Label: "Energy (kcal)", Group: "Nutrition (per 100 g)", Number: true},
		{Key: "protein_g", Label: "Protein (g)", Group: "Nutrition (per 100 g)", Number: true},
		{Key: "carbs_g", Label: "Carbohydrates (g)", Group: "Nutrition (per 100 g)", Number: true},
		{Key: "sugar_g", Label: "Sugar (g)", Group: "Nutrition (per 100 g)", Number: true},
		{Key: "fat_g", Label: "Fat (g)", Group: "Nutrition (per 100 g)", Number: true},
		country,
	}},
	{Key: "food", Name: "Cooked food and sweets", Fields: []Field{
		{Key: "diet", Label: "Veg or non-veg", Required: true, KeyCard: true, Options: []string{"Veg", "Non-veg", "Egg"}},
		{Key: "serves", Label: "Serves", Number: true, KeyCard: true},
		{Key: "spice", Label: "Spice level", KeyCard: true, Options: []string{"Mild", "Medium", "Hot"}},
		{Key: "contains", Label: "Contains (allergens)", Long: true, Help: "For example milk, nuts, gluten."},
	}},
}

// TemplateByKey finds a spec template.
func TemplateByKey(key string) (Template, bool) {
	for _, t := range Templates {
		if t.Key == key {
			return t, true
		}
	}
	return Template{}, false
}

// digits matches a whole number of up to six digits.
var digits = regexp.MustCompile(`^[0-9]{1,6}$`)

// bisLicence matches a BIS licence number.
var bisLicence = regexp.MustCompile(`^[A-Za-z0-9/\-]{5,24}$`)

// CleanSpecs checks the details typed for a product against its template and returns them trimmed.
func CleanSpecs(template string, in map[string]string) (map[string]string, error) {
	tpl, ok := TemplateByKey(template)
	if !ok {
		return nil, httpx.BadRequest("bad_template", "Unknown spec template.")
	}
	out := map[string]string{}
	var v httpx.Validator
	known := map[string]bool{}
	for _, f := range tpl.Fields {
		known[f.Key] = true
	}
	for key := range in {
		v.Check(known[key], "specs."+key, "is not a detail for "+tpl.Name)
	}
	for _, f := range tpl.Fields {
		val := strings.TrimSpace(in[f.Key])
		name := "specs." + f.Key
		if val == "" {
			v.Check(!f.Required, name, f.Label+" is needed")
			continue
		}
		limit := 80
		if f.Long {
			limit = 300
		}
		v.Check(len([]rune(val)) <= limit, name, fmt.Sprintf("%s can be at most %d characters", f.Label, limit))
		switch {
		case len(f.Options) > 0:
			v.Check(slices.Contains(f.Options, val), name, f.Label+" must be one of the listed choices")
		case f.Number:
			v.Check(digits.MatchString(val), name, f.Label+" must be a whole number")
		}
		out[f.Key] = val
	}
	if template == "toys" {
		age, lic := out["age_group"], out["bis_licence"]
		v.Check(age == "" || age == "14+ years" || lic != "", "specs.bis_licence", "Toys for children under 14 need a BIS licence number")
		v.Check(lic == "" || bisLicence.MatchString(lic), "specs.bis_licence", "does not look like a BIS licence number")
	}
	if err := v.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// SpecRow is one line of the Technical Specs sheet.
type SpecRow struct {
	Group   string `json:"group"`
	Label   string `json:"label"`
	Value   string `json:"value"`
	KeyCard bool   `json:"key_card,omitempty"`
}

// SpecRows turns a product's details into the sheet's lines, in the template's order.
func SpecRows(template string, specs map[string]string) []SpecRow {
	tpl, _ := TemplateByKey(template)
	rows := []SpecRow{}
	for _, f := range tpl.Fields {
		if val := strings.TrimSpace(specs[f.Key]); val != "" {
			rows = append(rows, SpecRow{Group: f.Group, Label: f.Label, Value: val, KeyCard: f.KeyCard})
		}
	}
	return rows
}

// ValidGTIN checks the length (8, 12, 13 or 14 digits) and the check digit of a barcode number.
func ValidGTIN(s string) bool {
	if n := len(s); n != 8 && n != 12 && n != 13 && n != 14 {
		return false
	}
	sum := 0
	// Weights 3,1,3,1... from the digit just left of the check digit.
	for i := len(s) - 2; i >= 0; i-- {
		d := int(s[i] - '0')
		if d < 0 || d > 9 {
			return false
		}
		if (len(s)-2-i)%2 == 0 {
			d *= 3
		}
		sum += d
	}
	check := int(s[len(s)-1] - '0')
	return check >= 0 && check <= 9 && (10-sum%10)%10 == check
}

// GradeMeaning explains each open-box grade in plain words.
var GradeMeaning = map[string]string{
	"A": "Like new. Looks and works like new, no visible marks. Battery health 85% or more.",
	"B": "Light marks. Works perfectly, with small marks you may notice up close. Battery health 80% or more.",
	"C": "Visible marks. Works perfectly, with clear marks or scratches. Battery health 75% or more.",
}

// minBatteryByGrade is the lowest battery health each grade allows.
var minBatteryByGrade = map[string]int{"A": 85, "B": 80, "C": 75}
