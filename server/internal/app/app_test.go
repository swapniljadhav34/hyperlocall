package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hyperlocall/internal/config"
	"hyperlocall/internal/settings"
	"hyperlocall/internal/testdb"
)

// newTestApp builds the app on a fresh test database with development settings.
func newTestApp(t *testing.T) *App {
	t.Helper()
	pool := testdb.New(t)
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg.AppEnv = config.EnvTest
	cfg.DatabaseURL = pool.Config().ConnString()
	a, err := New(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	return a
}

// TestHealthAndUnknownRoutes checks the health endpoints, the JSON 404 and the security headers.
func TestHealthAndUnknownRoutes(t *testing.T) {
	a := newTestApp(t)
	srv := httptest.NewServer(a.Handler)
	defer srv.Close()

	for _, path := range []string{"/healthz", "/readyz"} {
		resp, err := http.Get(srv.URL + path)
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("%s: %v %v", path, resp, err)
		}
		resp.Body.Close()
	}
	resp, err := http.Get(srv.URL + "/v1/nothing-here")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 404 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") {
		t.Fatalf("unknown route: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	if resp.Header.Get("X-Content-Type-Options") != "nosniff" || resp.Header.Get("X-Request-Id") == "" {
		t.Fatal("security headers or request id missing")
	}
	// A forged cookie write from another site is refused before reaching any handler.
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/v1/auth/refresh", nil)
	req.Header.Set("Cookie", "hl_rt=stolen")
	forged, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	forged.Body.Close()
	if forged.StatusCode != 403 {
		t.Fatalf("forged cookie write: %d, want 403", forged.StatusCode)
	}
}

// TestProductionRefusesFakeSettings checks that a live server will not start while a saved
// console setting is test-only, even with a clean environment.
func TestProductionRefusesFakeSettings(t *testing.T) {
	a := newTestApp(t)
	a.Settings.Production = true
	// The development SMS driver prints codes: a live server must refuse it.
	problems := strings.Join(a.Settings.ProductionProblems(), " ")
	if !strings.Contains(problems, "sms.driver") {
		t.Fatalf("console SMS not reported: %q", problems)
	}
	// With a real SMS company and its keys, nothing is left to refuse.
	a.Settings.Production = false
	if _, err := a.Settings.Save(context.Background(), a.Pool, []settings.Change{
		{Key: "sms.driver", Value: "msg91"}, {Key: "sms.msg91_auth_key", Value: "key-0123456789abcdef"}, {Key: "sms.msg91_template_id", Value: "tpl123"},
		{Key: "kyc.penny_drop_provider", Value: "manual"},
		{Key: "maps.provider", Value: "google"}, {Key: "maps.google_api_key", Value: "maps-key-0123456789abcdef"},
		{Key: "payments.provider", Value: "live"}, {Key: "payments.platform_vpa", Value: "hyperlocall@icici"},
		{Key: "payments.bank_callback_secret", Value: "bank-callback-secret-0123456789"},
		{Key: "mandates.provider", Value: "bank"}, {Key: "payouts.provider", Value: "bank_file"},
	}, "test"); err != nil {
		t.Fatal(err)
	}
	a.Settings.Invalidate()
	a.Settings.Production = true
	if p := a.Settings.ProductionProblems(); len(p) != 0 {
		t.Fatalf("problems remain: %v", p)
	}
}
