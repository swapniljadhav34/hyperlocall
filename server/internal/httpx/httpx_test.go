package httpx

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"hyperlocall/internal/cache"
)

// decodeInto runs DecodeJSON on a request with the given body and content type.
func decodeInto(t *testing.T, body, contentType string, dst any) error {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(body))
	if contentType != "" {
		r.Header.Set("Content-Type", contentType)
	}
	return DecodeJSON(httptest.NewRecorder(), r, dst)
}

// TestDecodeJSONRejectsBadBodies covers every way a body is refused.
func TestDecodeJSONRejectsBadBodies(t *testing.T) {
	type in struct {
		Name string `json:"name"`
		Qty  int    `json:"qty"`
	}
	cases := []struct {
		name, body, ctype, code string
	}{
		{"unknown field", `{"name":"a","price":1}`, "application/json", "invalid_json"},
		{"wrong type", `{"qty":"two"}`, "application/json", "invalid_json"},
		{"trailing data", `{"name":"a"}{"name":"b"}`, "application/json", "invalid_json"},
		{"empty", ``, "application/json", "empty_body"},
		{"not json type", `{"name":"a"}`, "text/plain", "unsupported_media_type"},
		{"too large", `{"name":"` + strings.Repeat("a", maxBodyBytes) + `"}`, "application/json", "body_too_large"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var dst in
			err := decodeInto(t, tc.body, tc.ctype, &dst)
			var apiErr *Error
			if !errors.As(err, &apiErr) || apiErr.Code != tc.code {
				t.Fatalf("got %v, want code %s", err, tc.code)
			}
		})
	}
	var ok in
	if err := decodeInto(t, `{"name":"tea","qty":2}`, "application/json", &ok); err != nil || ok.Qty != 2 {
		t.Fatalf("valid body refused: %v", err)
	}
}

// TestWriteErrorHidesInternalDetails checks that an unexpected error never reaches the client.
func TestWriteErrorHidesInternalDetails(t *testing.T) {
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/x", nil)
	WriteError(w, r, errors.New("pq: password authentication failed for user secret_admin"))
	if w.Code != 500 {
		t.Fatalf("status %d", w.Code)
	}
	if strings.Contains(w.Body.String(), "secret_admin") {
		t.Fatal("internal error text leaked to the client")
	}
	w = httptest.NewRecorder()
	WriteError(w, r, Conflict("already_accepted", "Order already accepted."))
	if w.Code != 409 || !strings.Contains(w.Body.String(), "already_accepted") {
		t.Fatalf("api error not passed through: %d %s", w.Code, w.Body)
	}
}

// TestCSRFGuard checks that cookie-carrying writes need the app header and an allowed origin.
func TestCSRFGuard(t *testing.T) {
	h := CSRFGuard([]string{"https://admin.example.in"})(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	send := func(method string, headers map[string]string) int {
		r := httptest.NewRequest(method, "/v1/auth/refresh", nil)
		for k, v := range headers {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	if got := send("POST", map[string]string{"Cookie": "hl_rt=x"}); got != 403 {
		t.Errorf("cookie write without app header: %d, want 403", got)
	}
	if got := send("POST", map[string]string{"Cookie": "hl_rt=x", ClientHeader: "admin", "Origin": "https://evil.example"}); got != 403 {
		t.Errorf("cookie write from a foreign origin: %d, want 403", got)
	}
	if got := send("POST", map[string]string{"Cookie": "hl_rt=x", ClientHeader: "admin", "Origin": "https://admin.example.in"}); got != 204 {
		t.Errorf("valid cookie write refused: %d", got)
	}
	if got := send("POST", map[string]string{"Authorization": "Bearer t"}); got != 204 {
		t.Errorf("bearer write without cookie refused: %d", got)
	}
	if got := send("GET", map[string]string{"Cookie": "hl_rt=x"}); got != 204 {
		t.Errorf("cookie read refused: %d", got)
	}
}

// TestCORSOnlyAllowsListedOrigins checks that unknown origins get no CORS headers.
func TestCORSOnlyAllowsListedOrigins(t *testing.T) {
	h := CORS([]string{"https://admin.example.in"})(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	r := httptest.NewRequest(http.MethodOptions, "/x", nil)
	r.Header.Set("Origin", "https://evil.example")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("foreign origin got CORS headers")
	}
	r.Header.Set("Origin", "https://admin.example.in")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Header().Get("Access-Control-Allow-Origin") != "https://admin.example.in" || w.Code != 204 {
		t.Fatalf("allowed origin pre-flight failed: %d %v", w.Code, w.Header())
	}
}

// TestClientIPIgnoresForgedHeaderWithoutProxy checks that X-Forwarded-For is trusted only behind a proxy.
func TestClientIPIgnoresForgedHeaderWithoutProxy(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/x", nil)
	r.RemoteAddr = "10.0.0.5:4444"
	r.Header.Set("X-Forwarded-For", "1.2.3.4, 5.6.7.8")
	if got := ClientIP(r, false); got != "10.0.0.5" {
		t.Errorf("without proxy: %s", got)
	}
	if got := ClientIP(r, true); got != "5.6.7.8" {
		t.Errorf("behind proxy: %s", got)
	}
	r.Header.Set("X-Forwarded-For", "not-an-ip")
	if got := ClientIP(r, true); got != "10.0.0.5" {
		t.Errorf("bad header behind proxy: %s", got)
	}
}

// TestLimiterCountsPerWindow checks the fixed-window rate limit.
func TestLimiterCountsPerWindow(t *testing.T) {
	m := cache.NewMemory()
	defer m.Close()
	l := &Limiter{Cache: m}
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		if !l.Allow(ctx, "otp:9999", 3, time.Hour) {
			t.Fatalf("attempt %d refused", i+1)
		}
	}
	if l.Allow(ctx, "otp:9999", 3, time.Hour) {
		t.Fatal("fourth attempt allowed")
	}
	if !l.Allow(ctx, "otp:8888", 3, time.Hour) {
		t.Fatal("another key was limited")
	}
}

// TestIdempotencyKey checks the key format rules.
func TestIdempotencyKey(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/x", nil)
	if _, err := RequireIdempotencyKey(r); err == nil {
		t.Error("missing key accepted")
	}
	r.Header.Set(IdempotencyHeader, "short")
	if _, err := RequireIdempotencyKey(r); err == nil {
		t.Error("short key accepted")
	}
	r.Header.Set(IdempotencyHeader, "abc'; DROP TABLE x;--")
	if _, err := RequireIdempotencyKey(r); err == nil {
		t.Error("key with symbols accepted")
	}
	r.Header.Set(IdempotencyHeader, "3f1c2a7e-4b7d-4d2a-9c11-2f0a6b8e9d10")
	if k, err := RequireIdempotencyKey(r); err != nil || k == "" {
		t.Errorf("uuid key refused: %v", err)
	}
}

// TestSecurityHeadersAndValidator checks the protective headers and the field validator.
func TestSecurityHeadersAndValidator(t *testing.T) {
	h := SecurityHeaders(true)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/x", nil))
	for _, k := range []string{"X-Content-Type-Options", "Content-Security-Policy", "Strict-Transport-Security", "X-Frame-Options"} {
		if w.Header().Get(k) == "" {
			t.Errorf("missing header %s", k)
		}
	}

	var v Validator
	v.Text("name", "  ", 1, 10)
	v.URL("link", "javascript:alert(1)")
	err := v.Err()
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.Status != 422 {
		t.Fatalf("validator error: %v", err)
	}
	raw, _ := json.Marshal(apiErr)
	if !strings.Contains(string(raw), "name") || !strings.Contains(string(raw), "link") {
		t.Fatalf("validator did not list both fields: %s", raw)
	}
}
