package upi

import "testing"

func TestNormalizeUTR(t *testing.T) {
	for in, want := range map[string]string{
		"123456789012":     "123456789012",
		" 1234 5678 9012 ": "123456789012",
		"1234-5678-9012":   "123456789012",
		"1234.5678.9012\n": "123456789012",
		"":                 "",
		"UTR123456789012":  "UTR123456789012", // not a UTR: left as typed, ValidUTR refuses it
		"12345678901a":     "12345678901a",
		"१२३४५६७८९०१२":     "१२३४५६७८९०१२",
	} {
		if got := NormalizeUTR(in); got != want {
			t.Errorf("NormalizeUTR(%q) = %q, want %q", in, got, want)
		}
	}
	for in, ok := range map[string]bool{"4321 8765-2109": true, "12345": false, "1234567890123": false, "UTR123456789012": false} {
		if got := ValidUTR(NormalizeUTR(in)); got != ok {
			t.Errorf("ValidUTR(NormalizeUTR(%q)) = %v, want %v", in, got, ok)
		}
	}
}
