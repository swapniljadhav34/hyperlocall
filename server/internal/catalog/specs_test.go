package catalog

import "testing"

// TestGTINAndSpecs covers barcode check digits, required specs, the toy BIS rule and rupee formatting.
func TestGTINAndSpecs(t *testing.T) {
	for _, ok := range []string{"8901030865275", "4006381333931", "96385074", "036000291452"} {
		if !ValidGTIN(ok) {
			t.Errorf("valid GTIN %s refused", ok)
		}
	}
	for _, bad := range []string{"8901030865278", "123", "89010308652a8", ""} {
		if ValidGTIN(bad) {
			t.Errorf("invalid GTIN %q accepted", bad)
		}
	}
	if _, err := CleanSpecs("electronics_full", map[string]string{"model": "X1"}); err == nil {
		t.Error("a phone without its key specs was accepted")
	}
	full := map[string]string{"model": "Nova 5", "display": "6.6 inch LCD", "processor": "Octa-core 2.2 GHz", "ram_gb": "6", "storage_gb": "128",
		"battery_mah": "5000", "warranty_months": "12", "in_the_box": "Phone, charger, cable", "country_of_origin": "India"}
	if _, err := CleanSpecs("electronics_full", full); err != nil {
		t.Errorf("full phone specs refused: %v", err)
	}
	full["ram_gb"] = "six"
	if _, err := CleanSpecs("electronics_full", full); err == nil {
		t.Error("a non-number RAM was accepted")
	}
	toy := map[string]string{"age_group": "3-5 years", "toy_type": "Blocks", "country_of_origin": "India"}
	if _, err := CleanSpecs("toys", toy); err == nil {
		t.Error("a toy for under-14s without a BIS licence was accepted")
	}
	toy["bis_licence"] = "CM/L-1234567"
	if _, err := CleanSpecs("toys", toy); err != nil {
		t.Errorf("toy with BIS licence refused: %v", err)
	}
	if _, err := CleanSpecs("", map[string]string{"anything": "x"}); err == nil {
		t.Error("unknown detail accepted for groceries")
	}
	rows := SpecRows("electronics_full", map[string]string{"display": "6.6", "processor": "P", "model": "M"})
	if len(rows) != 3 || !rows[1].KeyCard {
		t.Errorf("spec rows = %+v", rows)
	}
	if rupees(12345678) != "₹1,23,456.78" || rupees(4500) != "₹45" || rupees(10000000) != "₹1,00,000" {
		t.Errorf("rupees = %s %s %s", rupees(12345678), rupees(4500), rupees(10000000))
	}
}
