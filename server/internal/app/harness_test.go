package app

// Test harness: runs the real HTTP API against a real PostgreSQL + PostGIS database (a fresh
// database per test, see package testdb), with the fake SMS driver so tests can read login codes.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/config"
	"hyperlocall/internal/settings"
	"hyperlocall/internal/testdb"
)

// init keeps test output readable: only warnings and errors are logged.
func init() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn})))
}

// setSetting saves a platform setting directly (as if the owner had saved it).
func (e *env) setSetting(key, value string) {
	e.t.Helper()
	if _, err := e.app.Settings.Save(context.Background(), e.app.Pool, []settings.Change{{Key: key, Value: value}}, "test"); err != nil {
		e.t.Fatal(err)
	}
	e.app.Settings.Invalidate()
}

// env is one running test server.
type env struct {
	t   *testing.T
	app *App
	srv *httptest.Server
}

// newEnv starts the API on a fresh database.
func newEnv(t *testing.T) *env {
	t.Helper()
	pool := testdb.New(t)
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg.AppEnv = config.EnvTest
	cfg.DatabaseURL = pool.Config().ConnString()
	cfg.SMSDriver = "fake"
	cfg.RunWorkers = false
	cfg.WebAppOrigins = map[string]string{"customer": "https://shop.test", "admin": "https://console.test"}
	cfg.AllowedOrigins = []string{"https://shop.test", "https://console.test"}
	a, err := New(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(a.Handler)
	t.Cleanup(func() { srv.Close(); a.Close() })
	return &env{t: t, app: a, srv: srv}
}

// client is a small JSON API client for tests.
type client struct {
	e       *env
	token   string
	refresh string
	headers map[string]string
	cookies []*http.Cookie
}

// anon returns a client with no sign-in.
func (e *env) anon() *client { return &client{e: e, headers: map[string]string{}} }

// do sends a request, decodes the JSON reply into out (if not nil) and returns the status.
func (c *client) do(method, path string, body, out any) int {
	c.e.t.Helper()
	var rd io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		rd = bytes.NewReader(raw)
	}
	req, _ := http.NewRequest(method, c.e.srv.URL+path, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	for k, v := range c.headers {
		req.Header.Set(k, v)
	}
	for _, ck := range c.cookies {
		req.AddCookie(ck)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.e.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	for _, ck := range resp.Cookies() {
		c.setCookie(ck)
	}
	raw, _ := io.ReadAll(resp.Body)
	if b, ok := out.(*[]byte); ok {
		*b = raw // the caller wants the raw body (for example a ZIP file)
		return resp.StatusCode
	}
	if out != nil && len(raw) > 0 && strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") {
		if err := json.Unmarshal(raw, out); err != nil {
			c.e.t.Fatalf("%s %s: decode %q: %v", method, path, raw, err)
		}
	}
	return resp.StatusCode
}

// setCookie stores (or removes) a cookie the server set.
func (c *client) setCookie(ck *http.Cookie) {
	kept := c.cookies[:0]
	for _, old := range c.cookies {
		if old.Name != ck.Name {
			kept = append(kept, old)
		}
	}
	c.cookies = kept
	if ck.MaxAge >= 0 && ck.Value != "" {
		c.cookies = append(c.cookies, ck)
	}
}

// must fails the test unless the status is want.
func (c *client) must(want int, method, path string, body, out any) {
	c.e.t.Helper()
	var raw json.RawMessage
	got := c.do(method, path, body, &raw)
	if got != want {
		c.e.t.Fatalf("%s %s: status %d, want %d; body %s", method, path, got, want, raw)
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			c.e.t.Fatalf("decode: %v", err)
		}
	}
}

// tokenReply is the shape of a sign-in answer.
type tokenReply struct {
	Tokens     auth.TokenPair `json:"tokens"`
	NewAccount bool           `json:"new_account"`
}

// phoneN makes a distinct valid Indian mobile number for test n.
func phoneN(n int) string { return fmt.Sprintf("98%08d", n) }

// signIn signs a phone in to one app through the real OTP flow and returns the client.
func (e *env) signIn(app, phone string) *client {
	e.t.Helper()
	c := e.anon()
	c.must(200, "POST", "/v1/auth/otp/send", map[string]string{"phone": phone, "app": app}, nil)
	norm, _ := auth.NormalizePhone(phone)
	code := e.app.FakeSMS.Last(norm)
	if code == "" {
		e.t.Fatal("no code captured")
	}
	var out tokenReply
	c.must(200, "POST", "/v1/auth/otp/verify", map[string]string{"phone": phone, "app": app, "code": code, "device_name": "Test phone", "platform": "android"}, &out)
	c.token, c.refresh = out.Tokens.AccessToken, out.Tokens.RefreshToken
	return c
}

// adminSession creates an admin with a role and signs them in through the full two-step flow.
// It returns the client and the admin's authenticator secret.
func (e *env) adminSession(role, email string) (*client, string) {
	e.t.Helper()
	ctx := context.Background()
	hash, _ := auth.HashPassword("Correct-Horse-42!")
	if _, err := e.app.Pool.Exec(ctx, `INSERT INTO admin_users (email, name, role, password_hash) VALUES ($1, 'Test', $2, $3)`, email, role, hash); err != nil {
		e.t.Fatal(err)
	}
	c := e.anon()
	var login map[string]any
	c.must(200, "POST", "/v1/admin/auth/login", map[string]string{"email": email, "password": "Correct-Horse-42!"}, &login)
	c.token = login["setup_token"].(string)
	var setup map[string]string
	c.must(200, "POST", "/v1/admin/auth/totp/setup", nil, &setup)
	code, _ := auth.TOTPCode(setup["secret"], time.Now())
	var enabled struct {
		Tokens        auth.TokenPair `json:"tokens"`
		RecoveryCodes []string       `json:"recovery_codes"`
	}
	c.must(200, "POST", "/v1/admin/auth/totp/enable", map[string]string{"code": code}, &enabled)
	if len(enabled.RecoveryCodes) != 10 || enabled.Tokens.AccessToken == "" {
		e.t.Fatalf("totp enable: %+v", enabled)
	}
	c.token, c.refresh = enabled.Tokens.AccessToken, enabled.Tokens.RefreshToken
	return c, setup["secret"]
}

// refreshVia swaps the client's refresh token and stores the new pair; returns the status.
func (c *client) refreshVia() int {
	var pair auth.TokenPair
	status := c.do("POST", "/v1/auth/refresh", map[string]string{"refresh_token": c.refresh}, &pair)
	if status == 200 {
		c.token, c.refresh = pair.AccessToken, pair.RefreshToken
	}
	return status
}
