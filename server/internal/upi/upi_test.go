package upi

import (
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestLink checks the UPI link has every field, fixed amount and %20 spaces.
func TestLink(t *testing.T) {
	link, err := Link(LinkParams{PayeeVPA: "freshmart@okicici", PayeeName: "Fresh Mart", Reference: "HLOABC123",
		Note: "HyperLocall order HL7K3Q", AmountPaise: 43000, MCC: MCCGrocery})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"upi://pay?", "pa=freshmart%40okicici", "am=430.00", "tr=HLOABC123", "pn=Fresh%20Mart", "mc=5411", "cu=INR"} {
		if !strings.Contains(link, want) {
			t.Errorf("link %q missing %q", link, want)
		}
	}
	if _, err := Link(LinkParams{PayeeVPA: "not a vpa", Reference: "X", AmountPaise: 100}); err == nil {
		t.Error("bad VPA must be refused")
	}
	if _, err := Link(LinkParams{PayeeVPA: "a@ok", Reference: "X", AmountPaise: 0}); err == nil {
		t.Error("zero amount must be refused")
	}
}

// TestReferenceIsUnique checks references look right and do not repeat.
func TestReferenceIsUnique(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 5000; i++ {
		r := NewReference("HLO")
		if len(r) != 20 || seen[r] {
			t.Fatalf("bad or repeated reference %q", r)
		}
		seen[r] = true
	}
}

// TestVerifyCallback checks signature, replay and tampering protection.
func TestVerifyCallback(t *testing.T) {
	secret := "a-very-long-bank-secret"
	body := []byte(`{"reference":"HLOABC","status":"SUCCESS","amount_paise":43000,"utr":"412345678901"}`)
	req := httptest.NewRequest("POST", "/cb", nil)
	now := time.Now().Unix()
	req.Header.Set(HeaderTimestamp, strconv.FormatInt(now, 10))
	req.Header.Set(HeaderSignature, Sign(secret, now, body))
	c, err := Verify(req, body, secret)
	if err != nil || !c.Paid() || c.AmountPaise != 43000 {
		t.Fatalf("valid callback refused: %+v %v", c, err)
	}
	// Tampered amount.
	if _, err := Verify(req, []byte(strings.Replace(string(body), "43000", "1", 1)), secret); err == nil {
		t.Error("tampered body accepted")
	}
	// Replayed after 10 minutes.
	old := now - 600
	req.Header.Set(HeaderTimestamp, strconv.FormatInt(old, 10))
	req.Header.Set(HeaderSignature, Sign(secret, old, body))
	if _, err := Verify(req, body, secret); err == nil {
		t.Error("old callback accepted")
	}
	// Wrong secret / no secret configured.
	req.Header.Set(HeaderTimestamp, strconv.FormatInt(now, 10))
	req.Header.Set(HeaderSignature, Sign("another-long-secret-123", now, body))
	if _, err := Verify(req, body, secret); err == nil {
		t.Error("wrong secret accepted")
	}
	if _, err := Verify(req, body, ""); err == nil {
		t.Error("callbacks without a configured secret must be refused")
	}
	// A paid callback without a real UTR.
	noUTR := []byte(`{"reference":"HLOABC","status":"SUCCESS","amount_paise":43000}`)
	req.Header.Set(HeaderSignature, Sign(secret, now, noUTR))
	if _, err := Verify(req, noUTR, secret); err == nil {
		t.Error("paid callback without UTR accepted")
	}
}
