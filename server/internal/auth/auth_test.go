package auth

import (
	"testing"
	"time"
)

// TestNormalizePhone covers accepted and refused phone formats.
func TestNormalizePhone(t *testing.T) {
	ok := map[string]string{"9876543210": "+919876543210", "+91 98765-43210": "+919876543210", "098765 43210": "+919876543210", "919876543210": "+919876543210"}
	for in, want := range ok {
		if got, valid := NormalizePhone(in); !valid || got != want {
			t.Errorf("NormalizePhone(%q) = %q %v, want %q", in, got, valid, want)
		}
	}
	for _, bad := range []string{"", "12345", "5876543210", "98765432101", "+1 415 555 0100", "abcdefghij"} {
		if _, valid := NormalizePhone(bad); valid {
			t.Errorf("NormalizePhone(%q) should be invalid", bad)
		}
	}
	if MaskPhone("+919876543210") != "+91******3210" {
		t.Error("mask")
	}
}

// TestPasswordHashing covers Argon2id hashing, salting, tampered parameters and the policy.
func TestPasswordHashing(t *testing.T) {
	h, err := HashPassword("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if !CheckPassword("correct horse battery", h) || CheckPassword("wrong", h) {
		t.Fatal("password check wrong")
	}
	if h2, _ := HashPassword("correct horse battery"); h == h2 {
		t.Fatal("hashes must be salted")
	}
	if CheckPassword("x", "$argon2id$v=19$m=999999999,t=1,p=1$AAAA$AAAA") {
		t.Fatal("SECURITY: tampered hash parameters accepted")
	}
	if ValidatePassword("short") == nil || ValidatePassword("Password1234") == nil {
		t.Fatal("weak password accepted")
	}
}

// TestTOTP covers the RFC 6238 vector, clock drift and old codes.
func TestTOTP(t *testing.T) {
	secret, _ := NewTOTPSecret()
	now := time.Now()
	code, _ := TOTPCode(secret, now)
	if _, ok := CheckTOTP(secret, code, now); !ok {
		t.Fatal("current code rejected")
	}
	if _, ok := CheckTOTP(secret, code, now.Add(5*time.Minute)); ok {
		t.Fatal("SECURITY: a 5-minute-old code was accepted")
	}
	// RFC 6238 test vector (SHA-1, T = 59 s → 94287082, last 6 digits 287082).
	if got := totpAt([]byte("12345678901234567890"), 59/30); got != "287082" {
		t.Fatalf("RFC 6238 vector: got %s", got)
	}
}

// TestTokensRejectForgeries covers wrong secrets, "alg: none", and tokens without a session.
func TestTokensRejectForgeries(t *testing.T) {
	tk := NewTokens(nil, []byte("a-very-long-test-secret-for-jwt-signing"), nil, nil, time.Minute, time.Hour)
	tok, err := tk.signed(Principal{Kind: KindCustomer, ID: "u1", SessionID: "s1"}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if p, err := tk.Parse(tok); err != nil || p.ID != "u1" || p.SessionID != "s1" {
		t.Fatalf("own token rejected: %v", err)
	}
	other := NewTokens(nil, []byte("another-long-secret-that-is-different!!"), nil, nil, time.Minute, time.Hour)
	if _, err := other.Parse(tok); err == nil {
		t.Fatal("SECURITY: token signed with another secret accepted")
	}
	none := "eyJhbGciOiJub25lIiwidHlwIjoiSldUIn0.eyJrbmQiOiJhZG1pbiIsInN1YiI6InUxIiwiaXNzIjoiaHlwZXJsb2NhbGwiLCJzZXMiOiJzMSIsImV4cCI6OTk5OTk5OTk5OX0."
	if _, err := tk.Parse(none); err == nil {
		t.Fatal("SECURITY: alg=none token accepted")
	}
	noSession, _ := tk.signed(Principal{Kind: KindAdmin, ID: "a1"}, time.Minute)
	if _, err := tk.Parse(noSession); err == nil {
		t.Fatal("SECURITY: a token without a session was accepted")
	}
	expired, _ := tk.signed(Principal{Kind: KindCustomer, ID: "u1", SessionID: "s1"}, -2*time.Minute)
	if _, err := tk.Parse(expired); err == nil {
		t.Fatal("SECURITY: an expired token was accepted")
	}
}

// TestRandomCodeLength covers code lengths from the settings range.
func TestRandomCodeLength(t *testing.T) {
	for n := 4; n <= 8; n++ {
		c, err := randomCode(n)
		if err != nil || len(c) != n {
			t.Fatalf("randomCode(%d) = %q, %v", n, c, err)
		}
	}
}
