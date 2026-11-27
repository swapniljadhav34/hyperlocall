package partners

import "testing"

// TestKYCFormats covers PAN, IFSC, account numbers and the GSTIN check digit.
func TestKYCFormats(t *testing.T) {
	if p, ok := CleanPAN(" abcde1234f "); !ok || p != "ABCDE1234F" || PANHint(p) != "ABCxxxx4F" {
		t.Fatalf("pan = %s %v %s", p, ok, PANHint(p))
	}
	if _, ok := CleanPAN("ABCD1234F"); ok {
		t.Fatal("short PAN accepted")
	}
	if _, ok := CleanIFSC("hdfc0001234"); !ok {
		t.Fatal("IFSC refused")
	}
	if _, ok := CleanIFSC("HDFC1001234"); ok {
		t.Fatal("IFSC without the zero accepted")
	}
	if a, ok := CleanAccount("1234 5678 9012"); !ok || AccountHint(a) != "xxxx9012" {
		t.Fatal("account")
	}
	if !ValidGSTIN("27AAPFU0939F1ZV") {
		t.Fatal("a valid GSTIN was refused")
	}
	for _, bad := range []string{"27AAPFU0939F1ZX", "99AAPFU0939F1ZV", "27AAPFU0939F1Z", ""} {
		if ValidGSTIN(bad) {
			t.Fatalf("invalid GSTIN %q accepted", bad)
		}
	}
}
