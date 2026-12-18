package services

import (
	"errors"
	"net/http/httptest"
	"testing"
	"time"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/httpx"
)

// A token that is sent but cannot be read (expired, forged) must answer 401, so the app refreshes
// its sign-in; with no token the caller is simply signed out.
func TestCallerPhoneRefusesBadToken(t *testing.T) {
	h := &HTTP{Tokens: auth.NewTokens(nil, []byte("test-secret-test-secret-test-secret"), nil, nil, time.Minute, time.Hour)}

	r := httptest.NewRequest("GET", "/v1/services/visible", nil)
	if phone, err := h.callerPhone(r); phone != "" || err != nil {
		t.Fatalf("no token: got %q, %v; want signed out", phone, err)
	}

	r.Header.Set("Authorization", "Bearer not-a-token")
	_, err := h.callerPhone(r)
	var he *httpx.Error
	if !errors.As(err, &he) || he.Status != 401 {
		t.Fatalf("bad token: got %v; want a 401", err)
	}
}
