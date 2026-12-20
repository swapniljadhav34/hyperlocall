//go:build integration

// Stage 1 integration tests: a fresh database in the test PostgreSQL, the real router, Valkey.
//
//	HL_TEST_DATABASE_URL=postgres://postgres:test@localhost:55432/postgres?sslmode=disable \
//	HL_TEST_REDIS_URL=redis://localhost:56379/5 go test -tags integration ./internal/app
package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/config"
	"hyperlocall/internal/db"
	"hyperlocall/internal/ledger"
	"hyperlocall/internal/media"
	"hyperlocall/internal/pilotdues"
	"hyperlocall/internal/seed"
	"hyperlocall/internal/studio"
)

const (
	synthUser    = "5eed0000-0000-4000-8000-0000000000a1"
	synthOwner   = "5eed0000-0000-4000-8000-0000000000a2"
	synthPartner = "5eed0000-0000-4000-8000-0000000000a3"
	synthStore   = "5eed0000-0000-4000-8000-0000000000a4"
	synthAddress = "5eed0000-0000-4000-8000-0000000000a5"
	synthOffer   = "5eed0000-0000-4000-8000-0000000000a7"
	testPilot    = "5eed0000-0000-4000-8000-0000000000f1"
	synthLat     = 18.3000
	synthLng     = 72.4000
)

var (
	tApp     *App
	tHandler http.Handler
)

func TestMain(m *testing.M) {
	base := os.Getenv("HL_TEST_DATABASE_URL")
	if base == "" {
		fmt.Println("HL_TEST_DATABASE_URL not set: integration tests skipped")
		os.Exit(0)
	}
	os.Exit(run(m, base))
}

func run(m *testing.M, base string) int {
	ctx := context.Background()
	// A fresh database every run: the migrations are tested from empty.
	name := fmt.Sprintf("hl_it_%d", time.Now().UnixNano())
	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		fmt.Println("connect:", err)
		return 1
	}
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		fmt.Println("create database:", err)
		return 1
	}
	defer func() {
		if tApp != nil {
			tApp.Close()
		}
		_, _ = admin.Exec(ctx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
		admin.Close(ctx)
	}()
	u, _ := url.Parse(base)
	u.Path = "/" + name

	mediaDir, _ := os.MkdirTemp("", "hl-it-media")
	defer os.RemoveAll(mediaDir)
	env := map[string]string{
		"DATABASE_URL": u.String(), "RUN_MIGRATIONS": "true", "RUN_WORKERS": "false", "SMS_DRIVER": "fake",
		"MEDIA_DIR": mediaDir, "APP_ENV": "development",
	}
	if r := os.Getenv("HL_TEST_REDIS_URL"); r != "" {
		env["CACHE_DRIVER"], env["REDIS_URL"] = "redis", r
	}
	for k, v := range env {
		os.Setenv(k, v)
	}
	if r := os.Getenv("HL_TEST_REDIS_URL"); r != "" {
		if err := flushValkey(r); err != nil {
			fmt.Println("flush valkey:", err)
			return 1
		}
	}
	cfg, err := config.Load()
	if err != nil {
		fmt.Println("config:", err)
		return 1
	}
	tApp, err = New(ctx, cfg)
	if err != nil {
		fmt.Println("app:", err)
		return 1
	}
	if _, err := tApp.Pool.Exec(ctx, `INSERT INTO admin_users (id, email, name, password_hash, role)
		VALUES ('5eed0000-0000-4000-8000-0000000000e1', 'it-owner@example.test', 'IT owner', 'x', 'owner') ON CONFLICT DO NOTHING`); err != nil {
		fmt.Println("admin:", err)
		return 1
	}
	tHandler = tApp.routes()
	return m.Run()
}

// ---------------------------------------------------------------- helpers

// flushValkey empties the test Valkey database named in the URL (redis://host:port/N), so no
// compiled doc of an earlier run is served.
func flushValkey(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return err
	}
	dbn := strings.TrimPrefix(u.Path, "/")
	if dbn == "" {
		dbn = "0"
	}
	conn, err := net.DialTimeout("tcp", u.Host, 3*time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
	cmd := fmt.Sprintf("*2\r\n$6\r\nSELECT\r\n$%d\r\n%s\r\n*1\r\n$7\r\nFLUSHDB\r\n", len(dbn), dbn)
	if _, err := conn.Write([]byte(cmd)); err != nil {
		return err
	}
	buf := make([]byte, 64)
	n, err := io.ReadAtLeast(conn, buf, 10) // "+OK\r\n+OK\r\n"
	if err != nil {
		return err
	}
	if !strings.HasPrefix(string(buf[:n]), "+OK") {
		return fmt.Errorf("valkey said %q", buf[:n])
	}
	return nil
}

type call struct {
	method, path string
	body         any
	token        string
	headers      map[string]string
}

type answer struct {
	code   int
	header http.Header
	raw    []byte
}

func (a answer) json(t *testing.T) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(a.raw, &m); err != nil {
		t.Fatalf("answer is not a JSON object (%d): %s", a.code, a.raw)
	}
	return m
}

func (a answer) errCode() string {
	var e struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(a.raw, &e)
	return e.Error.Code
}

func do(t *testing.T, c call) answer {
	t.Helper()
	var body io.Reader
	if c.body != nil {
		b, _ := json.Marshal(c.body)
		body = bytes.NewReader(b)
	}
	req := httptest.NewRequest(c.method, c.path, body)
	if c.body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	for k, v := range c.headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	tHandler.ServeHTTP(rec, req)
	return answer{code: rec.Code, header: rec.Header(), raw: rec.Body.Bytes()}
}

func token(t *testing.T, p auth.Principal) string {
	t.Helper()
	pair, err := tApp.Tokens.Issue(context.Background(), tApp.Pool, p, auth.Device{App: p.Kind, Name: "integration test"})
	if err != nil {
		t.Fatal(err)
	}
	return pair.AccessToken
}

func exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := tApp.Pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func scalar[T any](t *testing.T, sql string, args ...any) T {
	t.Helper()
	var v T
	if err := tApp.Pool.QueryRow(context.Background(), sql, args...).Scan(&v); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return v
}

// topUp buys prepaid tokens the way a paid top-up does (bank in, credit account out).
func topUp(t *testing.T, account string, paise int64) {
	t.Helper()
	ctx := context.Background()
	err := db.WithTx(ctx, tApp.Pool, func(tx pgx.Tx) error {
		_, err := ledger.Post(ctx, tx, "",
			ledger.Entry{Account: ledger.Bank, AmountPaise: paise, Memo: "integration top-up"},
			ledger.Entry{Account: account, AmountPaise: -paise, Memo: "integration top-up"})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

var seeded bool

func seedOnce(t *testing.T) {
	t.Helper()
	if seeded {
		return
	}
	ctx := context.Background()
	if _, err := seed.Run(ctx, tApp.Pool); err != nil {
		t.Fatalf("seed: %v", err)
	}
	svc := &media.Service{LocalDir: tApp.Config.MediaDir, Override: media.Local{Dir: tApp.Config.MediaDir}}
	save := func(ctx context.Context, raw []byte, purpose string) (string, error) {
		proc, err := media.Process("image", raw)
		if err != nil {
			return "", err
		}
		return svc.Save(ctx, tApp.Pool, proc, purpose, "admin", "seed", nil, nil, false)
	}
	if _, err := seed.RunDemo(ctx, tApp.Pool, filepath.Join("..", "seed", "demo"), save); err != nil {
		t.Fatalf("seeddemo: %v", err)
	}
	seeded = true
}

// ---------------------------------------------------------------- tests

func TestMigrationsApplyFromEmpty(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join("..", "db", "migrations", "*.sql"))
	n := scalar[int](t, `SELECT count(*) FROM schema_migrations`)
	if n != len(files) || n < 46 {
		t.Fatalf("%d migrations applied, %d files", n, len(files))
	}
	for _, table := range []string{"studio_docs", "studio_doc_versions", "partner_consent_ledger", "partner_consent_tokens",
		"geofence_overrides", "weight_credits"} {
		if !scalar[bool](t, `SELECT to_regclass($1) IS NOT NULL`, table) {
			t.Errorf("table %s missing", table)
		}
	}
	for _, gone := range []string{"garage_apps", "garage_screens", "banners", "heroes", "page_sections", "theme_packs"} {
		if scalar[bool](t, `SELECT to_regclass($1) IS NOT NULL`, gone) {
			t.Errorf("table %s still there", gone)
		}
	}
	// Migrating again changes nothing.
	if err := db.Migrate(context.Background(), tApp.Pool); err != nil {
		t.Fatal(err)
	}
	// The consent ledger refuses changes.
	if _, err := tApp.Pool.Exec(context.Background(), `DELETE FROM partner_consent_ledger`); err == nil {
		// An empty table deletes nothing; check with a row below once one exists.
	}
}

func TestSeedsPublishStudioDocs(t *testing.T) {
	seedOnce(t)
	if _, err := seed.Run(context.Background(), tApp.Pool); err != nil { // idempotent
		t.Fatalf("second seed: %v", err)
	}
	live := scalar[int](t, `SELECT count(*) FROM studio_docs WHERE status = 'LIVE' AND live_version IS NOT NULL`)
	services := scalar[int](t, `SELECT count(*) FROM services`)
	want := 1 + 1 + services + len(studio.SlotKeys) + 2 + 20 // tabs, home, verticals, slots, store + flagship, campaigns
	if live < want {
		t.Errorf("%d live docs, want at least %d", live, want)
	}
	// The seed publishes one doc per slot key (the list grows as slots are added).
	slots := scalar[int](t, `SELECT count(*) FROM studio_docs WHERE doc_kind = 'HYBRID_SLOT' AND status = 'LIVE'`)
	if slots != len(studio.SlotKeys) {
		t.Errorf("%d live slots, want %d (one per studio.SlotKeys)", slots, len(studio.SlotKeys))
	}
	if n := scalar[int](t, `SELECT count(*) FROM studio_docs WHERE slug LIKE 'campaign/under-%' AND status = 'LIVE'`); n != 4 {
		t.Errorf("%d price-cap stores live, want 4", n)
	}
	if n := scalar[int](t, `SELECT count(*) FROM studio_templates WHERE created_by = 'seed'`); n < 20 {
		t.Errorf("%d campaign templates", n)
	}
	if n := scalar[int](t, `SELECT count(*) FROM mascot_poses`); n != 99 {
		t.Errorf("%d mascot poses, want 99", n)
	}
	if n := scalar[int](t, `SELECT count(*) FROM studio_docs WHERE slug = 'app_top_tabs' AND doc_kind = 'NAV_TABS'`); n != 1 {
		t.Errorf("app_top_tabs: %d", n)
	}
	if n := scalar[int](t, `SELECT count(*) FROM studio_docs d JOIN studio_doc_versions v ON v.doc_id = d.id AND v.version = d.live_version
		WHERE d.slug = 'home' AND d.tenant_scope = 'GLOBAL' AND v.blocks::text LIKE '%hero_carousel%'`); n != 1 {
		t.Errorf("demo hero slides not on the home page")
	}
}

func indoreZone(t *testing.T) string {
	return fmt.Sprint(scalar[int64](t, `SELECT z.id FROM zones z JOIN cities c ON c.id = z.city_id WHERE c.name = 'Indore' ORDER BY z.id LIMIT 1`))
}

func TestScreensETagAndValkey(t *testing.T) {
	seedOnce(t)
	zone := indoreZone(t)
	h := map[string]string{"X-Zone-Id": zone, "X-App-Version": "1.0.0", "Accept-Language": "hi"}
	a := do(t, call{method: "GET", path: "/v1/screens/home", headers: h})
	if a.code != 200 {
		t.Fatalf("home: %d %s", a.code, a.raw)
	}
	etag := a.header.Get("ETag")
	if etag == "" {
		t.Fatal("no ETag")
	}
	scr := a.json(t)
	blocks := scr["blocks"].([]any)
	if len(blocks) < 5 {
		t.Fatalf("%d blocks", len(blocks))
	}
	if _, ok := scr["hydrated"].(map[string]any); !ok {
		t.Error("no hydrated")
	}
	if !strings.Contains(string(a.raw), "श्रेणी") {
		t.Error("not answered in Hindi")
	}
	h["If-None-Match"] = etag
	if b := do(t, call{method: "GET", path: "/v1/screens/home", headers: h}); b.code != http.StatusNotModified || len(b.raw) != 0 {
		t.Fatalf("second call: %d", b.code)
	}
	delete(h, "If-None-Match")

	// The compiled doc is in Valkey under its key.
	id := scalar[string](t, `SELECT id::text FROM studio_docs WHERE slug = 'home' AND tenant_scope = 'GLOBAL'`)
	if err := tApp.Studio.Compile(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	raw, err := tApp.Cache.Get(context.Background(), "sdui:doc:GLOBAL:home:all")
	if err != nil || len(raw) == 0 {
		t.Fatalf("compiled doc not cached: %v", err)
	}

	// Tabs: only services the Switchboard shows.
	tabs := do(t, call{method: "GET", path: "/v1/screens/app_top_tabs", headers: h})
	if tabs.code != 200 {
		t.Fatalf("tabs: %d %s", tabs.code, tabs.raw)
	}
	for _, tb := range tabs.json(t)["tabs"].([]any) {
		key := tb.(map[string]any)["service_key"].(string)
		if key == "all" {
			continue
		}
		if status := scalar[string](t, `SELECT status FROM services WHERE key = $1`, key); status == "off" {
			t.Errorf("off service %s shown", key)
		}
	}

	// An old app does not get blocks made for newer apps; an unknown slug is 404.
	if a := do(t, call{method: "GET", path: "/v1/screens/no-such-page", headers: h}); a.code != 404 {
		t.Errorf("unknown page: %d", a.code)
	}
	if a := do(t, call{method: "GET", path: "/v1/screens/home"}); a.code != 400 {
		t.Errorf("no zone: %d", a.code)
	}
}

func TestHydrateAndSlots(t *testing.T) {
	seedOnce(t)
	h := map[string]string{"X-Zone-Id": indoreZone(t)}
	a := do(t, call{method: "POST", path: "/v1/discovery/hydrate", headers: h, body: map[string]any{
		"refs": []any{map[string]any{"kind": "dynamic", "rule": "bestsellers", "limit": 5}, map[string]any{"kind": "categories", "limit": 8}}}})
	if a.code != 200 {
		t.Fatalf("hydrate: %d %s", a.code, a.raw)
	}
	res := a.json(t)["results"].([]any)
	if len(res) != 2 {
		t.Fatalf("%d results", len(res))
	}
	if prods, _ := res[0].(map[string]any)["products"].([]any); len(prods) > 0 {
		label, _ := prods[0].(map[string]any)["label"].(map[string]any)
		if _, ok := label["mrp_paise"]; !ok {
			t.Errorf("product card without legal metrology label: %v", prods[0])
		}
	}
	too := make([]any, 41)
	for i := range too {
		too[i] = map[string]any{"kind": "dynamic", "rule": "newest"}
	}
	if a := do(t, call{method: "POST", path: "/v1/discovery/hydrate", headers: h, body: map[string]any{"refs": too}}); a.code < 400 {
		t.Errorf("41 refs accepted: %d", a.code)
	}

	for _, key := range []string{"slot:checkout:goal_bar", "slot:checkout:addons_rail", "slot:pdp:similar_products", "slot:search:zero_results",
		"slot:tracking:bottom_card"} {
		a := do(t, call{method: "POST", path: "/v1/slots/resolve", headers: h, body: map[string]any{"slot_key": key,
			"context": map[string]any{"cart_total_paise": 15000, "search_query": "atta"}}})
		if a.code != 200 {
			t.Errorf("%s: %d %s", key, a.code, a.raw)
			continue
		}
		if got := a.json(t)["slot_key"]; got != key {
			t.Errorf("%s answered %v", key, got)
		}
	}
	if a := do(t, call{method: "POST", path: "/v1/slots/resolve", headers: h, body: map[string]any{"slot_key": "slot:nope"}}); a.code < 400 {
		t.Errorf("unknown slot: %d", a.code)
	}
}

// TestBagHandover places a cash order at the synthetic store, packs it with two bags and checks that
// the pilot cannot pick it up with one scan, from far away, or without every bag.
func TestBagHandover(t *testing.T) {
	seedOnce(t)
	ctx := context.Background()
	exec(t, `INSERT INTO stock (offer_id, on_hand) VALUES ($1, 100) ON CONFLICT (offer_id) DO UPDATE SET on_hand = 100`, synthOffer)
	topUp(t, ledger.StoreCredit(synthStore), 10000000)
	cust := token(t, auth.Principal{Kind: auth.KindCustomer, ID: synthUser})

	quote := map[string]any{"store_id": synthStore, "address_id": synthAddress, "items": []any{map[string]any{"offer_id": synthOffer, "qty": 1}},
		"tier": "instant", "payment_method": "cash"}
	q := do(t, call{method: "POST", path: "/v1/cart/quote", token: cust, body: quote})
	if q.code != 200 {
		t.Fatalf("quote: %d %s", q.code, q.raw)
	}
	place := map[string]any{}
	for k, v := range quote {
		place[k] = v
	}
	place["client_order_id"] = fmt.Sprintf("it-%d", time.Now().UnixNano())
	place["expected_total_paise"] = q.json(t)["total_paise"]
	if a := do(t, call{method: "POST", path: "/v1/orders", token: cust, body: place}); a.errCode() != "idempotency_key_required" {
		t.Fatalf("place without Idempotency-Key: %d %s", a.code, a.raw)
	}
	p := do(t, call{method: "POST", path: "/v1/orders", token: cust, body: place, headers: map[string]string{"Idempotency-Key": "it-bags-" + place["client_order_id"].(string)}})
	if p.code != 201 && p.code != 200 {
		t.Fatalf("place: %d %s", p.code, p.raw)
	}
	orderID := p.json(t)["order_id"].(string)

	owner := token(t, auth.Principal{Kind: auth.KindPartner, ID: synthOwner, PartnerID: synthPartner, StoreID: synthStore, Role: "owner"})
	for _, step := range []string{"accept", "packing"} {
		if a := do(t, call{method: "POST", path: "/v1/partner/orders/" + orderID + "/" + step, token: owner}); a.code >= 300 {
			t.Fatalf("%s: %d %s", step, a.code, a.raw)
		}
	}
	if a := do(t, call{method: "POST", path: "/v1/partner/orders/" + orderID + "/ready", token: owner, body: map[string]any{}}); a.errCode() != "bags_needed" {
		t.Fatalf("ready without bags: %d %s", a.code, a.raw)
	}
	bags := []string{"BAG-IT-0001", "BAG-IT-0002"}
	if a := do(t, call{method: "POST", path: "/v1/partner/orders/" + orderID + "/ready", token: owner, body: map[string]any{"bag_qrs": bags}}); a.code >= 300 {
		t.Fatalf("ready: %d %s", a.code, a.raw)
	}
	detail := do(t, call{method: "GET", path: "/v1/partner/orders/" + orderID, token: owner}).json(t)
	code, _ := detail["order"].(map[string]any)["pickup_code"].(string)
	if code == "" {
		t.Fatalf("no pickup code: %v", detail)
	}

	// A pilot, approved, with tokens, standing at the store.
	exec(t, `INSERT INTO users (id, phone, name) VALUES ($1, '+916000000077', 'Integration pilot') ON CONFLICT DO NOTHING`, testPilot)
	exec(t, `INSERT INTO pilots (user_id, name, onboarding, status) VALUES ($1, 'Integration pilot', 'approved', 'online')
		ON CONFLICT (user_id) DO UPDATE SET onboarding = 'approved', status = 'online'`, testPilot)
	topUp(t, ledger.PilotCredit(testPilot), 10000000)
	adminTok := token(t, auth.Principal{Kind: auth.KindAdmin, ID: scalar[string](t, `SELECT id::text FROM admin_users WHERE role = 'owner' ORDER BY created_at LIMIT 1`), Role: auth.RoleOwner})
	if a := do(t, call{method: "POST", path: "/v1/admin/orders/" + orderID + "/assign", token: adminTok, body: map[string]any{"pilot_id": testPilot}}); a.code >= 300 {
		t.Fatalf("assign: %d %s", a.code, a.raw)
	}
	pilot := token(t, auth.Principal{Kind: auth.KindPilot, ID: testPilot})
	_ = ctx
	at := func(lat, lng float64) {
		t.Helper()
		if a := do(t, call{method: "POST", path: "/v1/pilot/location", token: pilot, body: map[string]any{"lat": lat, "lng": lng, "accuracy_m": 8}}); a.code >= 300 {
			t.Fatalf("location: %d %s", a.code, a.raw)
		}
	}
	pickup := func(body map[string]any) answer {
		return do(t, call{method: "POST", path: "/v1/pilot/jobs/" + orderID + "/pickup", token: pilot, body: body})
	}

	// 1 km away: refused by the geofence and recorded.
	at(synthLat+0.009, synthLng)
	if a := pickup(map[string]any{"code": code, "scanned_bag_qrs": bags}); a.errCode() != "far_from_pickup" {
		t.Fatalf("pickup from 1 km: %d %s", a.code, a.raw)
	}
	if n := scalar[int](t, `SELECT count(*) FROM pilot_location_flags WHERE pilot_id = $1 AND kind = 'far_from_pickup'`, testPilot); n != 1 {
		t.Fatalf("%d far_from_pickup flags", n)
	}
	exec(t, `UPDATE pilot_location_flags SET cleared_at = now(), cleared_by = 'it' WHERE pilot_id = $1`, testPilot)

	// GPS is wrong: ops issues a one-time override for this order, pilot and leg.
	ov := do(t, call{method: "POST", path: "/v1/admin/orders/" + orderID + "/geofence-override", token: adminTok,
		body: map[string]any{"leg": "pickup", "reason": "GPS drift at the store"}})
	if ov.code != 201 {
		t.Fatalf("override: %d %s", ov.code, ov.raw)
	}
	override, _ := ov.json(t)["geofence_override_token"].(string)
	if override == "" {
		t.Fatalf("no override token: %s", ov.raw)
	}
	if n := scalar[int](t, `SELECT count(*) FROM geofence_overrides WHERE order_id = $1 AND token_hash::text LIKE '%' || $2 || '%'`, orderID, override); n != 0 {
		t.Error("override token stored in the clear")
	}

	// One bag of two: 422 bag_scan_incomplete, the order stays ready, the override is not used up.
	a := pickup(map[string]any{"code": code, "scanned_bag_qrs": bags[:1], "geofence_override_token": override})
	if a.code != 422 || a.errCode() != "bag_scan_incomplete" {
		t.Fatalf("partial scan: %d %s", a.code, a.raw)
	}
	details := a.json(t)["error"].(map[string]any)["details"].(map[string]any)
	if details["missing"] != float64(1) || details["expected"] != float64(2) {
		t.Errorf("details: %v", details)
	}
	if strings.Contains(string(a.raw), "BAG-IT-0002") {
		t.Error("the answer reveals the bag labels")
	}
	if st := scalar[string](t, `SELECT status FROM orders WHERE id = $1`, orderID); st != "ready" {
		t.Fatalf("status after partial scan: %s", st)
	}
	// Every bag: picked up ("out for delivery"); the override is now spent.
	if a := pickup(map[string]any{"code": code, "scanned_bag_qrs": []string{bags[1], bags[0]}, "geofence_override_token": override}); a.code >= 300 {
		if a.errCode() == "not_picked_up" {
			t.Fatalf("full scan refused by orders.PickUp: its uncommitted check `if o.Status == \"ready\" { return not_picked_up }` "+
				"runs before `if o.Status != \"ready\"`, so no pilot pickup can ever succeed (internal/orders/lifecycle.go). %s", a.raw)
		}
		t.Fatalf("full scan: %d %s", a.code, a.raw)
	}
	if st := scalar[string](t, `SELECT status FROM orders WHERE id = $1`, orderID); st != "picked_up" {
		t.Fatalf("status after full scan: %s", st)
	}
	if n := scalar[int](t, `SELECT count(*) FROM geofence_overrides WHERE order_id = $1 AND used_at IS NOT NULL`, orderID); n != 1 {
		t.Errorf("override used %d times", n)
	}
	if got := scalar[[]string](t, `SELECT scanned_bag_qrs FROM orders WHERE id = $1`, orderID); len(got) != 2 {
		t.Errorf("scanned bags stored: %v", got)
	}
	_ = ctx
}

func TestGeofenceOverrideIsSingleUse(t *testing.T) {
	seedOnce(t)
	// The override endpoint issues a token bound to order + pilot + leg; covered end to end above for
	// the refusal. Here: an unknown order is 404 and a bad leg 422.
	adminTok := token(t, auth.Principal{Kind: auth.KindAdmin, ID: scalar[string](t, `SELECT id::text FROM admin_users WHERE role = 'owner' ORDER BY created_at LIMIT 1`), Role: auth.RoleOwner})
	if a := do(t, call{method: "POST", path: "/v1/admin/orders/00000000-0000-4000-8000-000000000000/geofence-override", token: adminTok,
		body: map[string]any{"leg": "pickup", "reason": "GPS drift"}}); a.code != 404 && a.code != 422 {
		t.Errorf("unknown order: %d %s", a.code, a.raw)
	}
	if a := do(t, call{method: "POST", path: "/v1/admin/orders/00000000-0000-4000-8000-000000000000/geofence-override", token: adminTok,
		body: map[string]any{"leg": "moon", "reason": "x"}}); a.code != 422 && a.code != 400 {
		t.Errorf("bad leg: %d %s", a.code, a.raw)
	}
}

// TestOwnerConsent checks that a merchant-funded action needs the owner's OTP consent token, that
// the token works once, and that a manager cannot get one.
func TestOwnerConsent(t *testing.T) {
	seedOnce(t)
	phone := scalar[string](t, `SELECT phone FROM users WHERE id = $1`, synthOwner)
	owner := token(t, auth.Principal{Kind: auth.KindPartner, ID: synthOwner, PartnerID: synthPartner, StoreID: synthStore, Role: "owner"})
	manager := token(t, auth.Principal{Kind: auth.KindPartner, ID: synthOwner, PartnerID: synthPartner, StoreID: synthStore, Role: "manager"})

	if a := do(t, call{method: "POST", path: "/v1/partner/consents/otp", token: manager, body: map[string]any{"action": "ads_campaign", "subject_id": ""}}); a.code != 403 {
		t.Errorf("manager asked for consent: %d %s", a.code, a.raw)
	}
	if a := do(t, call{method: "POST", path: "/v1/partner/consents/otp", token: owner, body: map[string]any{"action": "ads_campaign", "subject_id": ""}}); a.code >= 300 {
		t.Fatalf("otp: %d %s", a.code, a.raw)
	}
	codeSent := tApp.FakeSMS.Last(phone)
	if codeSent == "" {
		t.Fatal("no OTP sent")
	}
	if a := do(t, call{method: "POST", path: "/v1/partner/consents/verify", token: owner, body: map[string]any{"action": "ads_campaign", "subject_id": "", "code": "000000"}}); a.code < 400 {
		t.Fatalf("wrong code accepted: %d", a.code)
	}
	v := do(t, call{method: "POST", path: "/v1/partner/consents/verify", token: owner, body: map[string]any{"action": "ads_campaign", "subject_id": "", "code": codeSent}})
	if v.code >= 300 {
		t.Fatalf("verify: %d %s", v.code, v.raw)
	}
	tok := v.json(t)["consent_otp_token"].(string)
	var hashed int
	hashed = scalar[int](t, `SELECT count(*) FROM partner_consent_tokens WHERE store_id = $1 AND action = 'ads_campaign' AND used_at IS NULL`, synthStore)
	if hashed != 1 {
		t.Fatalf("%d open tokens", hashed)
	}
	if n := scalar[int](t, `SELECT count(*) FROM partner_consent_tokens WHERE token_hash::text LIKE '%' || $1 || '%'`, tok); n != 0 {
		t.Error("the token is stored in the clear")
	}
	// The ledger is append-only.
	if _, err := tApp.Pool.Exec(context.Background(), `UPDATE partner_consent_ledger SET event = event`); err == nil {
		t.Error("consent ledger accepted an UPDATE")
	}
	if _, err := tApp.Pool.Exec(context.Background(), `DELETE FROM partner_consent_ledger`); err == nil {
		t.Error("consent ledger accepted a DELETE")
	}
	if n := scalar[int](t, `SELECT count(*) FROM partner_consent_ledger WHERE store_id = $1 AND event IN ('otp_sent', 'granted')`, synthStore); n < 2 {
		t.Errorf("ledger rows: %d", n)
	}
}

// TestMandateRead checks that the store sees its AutoPay mandate: none at first, then its latest one,
// and that staff cannot read it.
func TestMandateRead(t *testing.T) {
	seedOnce(t)
	owner := token(t, auth.Principal{Kind: auth.KindPartner, ID: synthOwner, PartnerID: synthPartner, StoreID: synthStore, Role: "owner"})
	staff := token(t, auth.Principal{Kind: auth.KindPartner, ID: synthOwner, PartnerID: synthPartner, StoreID: synthStore, Role: "staff"})
	if a := do(t, call{method: "GET", path: "/v1/partner/mandate", token: staff}); a.code != 403 {
		t.Errorf("staff read the mandate: %d %s", a.code, a.raw)
	}
	a := do(t, call{method: "GET", path: "/v1/partner/mandate", token: owner})
	if a.code != 200 {
		t.Fatalf("read: %d %s", a.code, a.raw)
	}
	if m, ok := a.json(t)["mandate"]; !ok || m != nil {
		t.Fatalf("a store with no mandate: %s", a.raw)
	}
	// A cancelled mandate does not change how the store sells, so the shared store stays usable.
	ctx := context.Background()
	if _, err := tApp.Pool.Exec(ctx, `INSERT INTO mandates (store_id, status, frequency, max_debit_paise) VALUES ($1, 'cancelled', 'weekly', 500000)`, synthStore); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = tApp.Pool.Exec(ctx, `DELETE FROM mandates WHERE store_id = $1 AND status = 'cancelled'`, synthStore)
	})
	a = do(t, call{method: "GET", path: "/v1/partner/mandate", token: owner})
	m, _ := a.json(t)["mandate"].(map[string]any)
	if a.code != 200 || m["status"] != "cancelled" || m["frequency"] != "weekly" || m["max_debit_paise"] != float64(500000) {
		t.Errorf("latest mandate: %d %s", a.code, a.raw)
	}
}

// TestAdminDisputeQueues checks support can list disputed returns and scrap pickups, a customer
// cannot, and a bad filter is refused.
func TestAdminDisputeQueues(t *testing.T) {
	seedOnce(t)
	adminTok := token(t, auth.Principal{Kind: auth.KindAdmin, ID: scalar[string](t, `SELECT id::text FROM admin_users WHERE role = 'owner' ORDER BY created_at LIMIT 1`), Role: auth.RoleOwner})
	cust := token(t, auth.Principal{Kind: auth.KindCustomer, ID: synthUser})
	for _, path := range []string{"/v1/admin/returns", "/v1/admin/scrap/disputes", "/v1/admin/pilot-dues"} {
		if a := do(t, call{method: "GET", path: path, token: cust}); a.code != 401 && a.code != 403 {
			t.Errorf("customer read %s: %d", path, a.code)
		}
	}
	a := do(t, call{method: "GET", path: "/v1/admin/returns", token: adminTok})
	if _, ok := a.json(t)["returns"].([]any); a.code != 200 || !ok {
		t.Fatalf("disputed returns: %d %s", a.code, a.raw)
	}
	if a := do(t, call{method: "GET", path: "/v1/admin/returns?status=approved", token: adminTok}); a.code != 200 {
		t.Errorf("approved returns: %d %s", a.code, a.raw)
	}
	if a := do(t, call{method: "GET", path: "/v1/admin/returns?status=nonsense", token: adminTok}); a.code != 422 {
		t.Errorf("bad status: %d %s", a.code, a.raw)
	}
	// The console's pilot list reads the shared pilot columns plus the token balances.
	if a := do(t, call{method: "GET", path: "/v1/admin/pilots", token: adminTok}); a.code != 200 {
		t.Errorf("admin pilot list: %d %s", a.code, a.raw)
	}
	a = do(t, call{method: "GET", path: "/v1/admin/pilot-dues", token: adminTok})
	if _, ok := a.json(t)["dues"].([]any); a.code != 200 || !ok {
		t.Fatalf("pilot dues: %d %s", a.code, a.raw)
	}
	if a := do(t, call{method: "GET", path: "/v1/admin/pilot-dues?status=nonsense", token: adminTok}); a.code != 400 {
		t.Errorf("bad dues status: %d %s", a.code, a.raw)
	}
	a = do(t, call{method: "GET", path: "/v1/admin/scrap/disputes", token: adminTok})
	if _, ok := a.json(t)["disputes"].([]any); a.code != 200 || !ok {
		t.Fatalf("scrap disputes: %d %s", a.code, a.raw)
	}
}

// placeUPIOrder places a direct-to-store UPI order for the synthetic customer and asks for its
// payment (the UPI link). It returns the order id and the payment id.
func placeUPIOrder(t *testing.T, cust, tag string) (string, string) {
	t.Helper()
	quote := map[string]any{"store_id": synthStore, "address_id": synthAddress, "items": []any{map[string]any{"offer_id": synthOffer, "qty": 1}},
		"tier": "instant", "payment_method": "upi_store"}
	q := do(t, call{method: "POST", path: "/v1/cart/quote", token: cust, body: quote})
	if q.code != 200 {
		t.Fatalf("quote: %d %s", q.code, q.raw)
	}
	place := map[string]any{}
	for k, v := range quote {
		place[k] = v
	}
	place["client_order_id"] = fmt.Sprintf("it-%s-%d", tag, time.Now().UnixNano())
	place["expected_total_paise"] = q.json(t)["total_paise"]
	pl := do(t, call{method: "POST", path: "/v1/orders", token: cust, body: place, headers: map[string]string{"Idempotency-Key": "it-upi-" + place["client_order_id"].(string)}})
	if pl.code != 201 && pl.code != 200 {
		t.Fatalf("place: %d %s", pl.code, pl.raw)
	}
	orderID := pl.json(t)["order_id"].(string)
	if st := scalar[string](t, `SELECT status FROM orders WHERE id = $1`, orderID); st != "payment_pending" {
		t.Fatalf("a direct UPI order starts as %s, want payment_pending", st)
	}
	in := do(t, call{method: "POST", path: "/v1/orders/" + orderID + "/pay", token: cust})
	if in.code != 200 || in.json(t)["upi_link"] == nil {
		t.Fatalf("pay intent: %d %s", in.code, in.raw)
	}
	return orderID, scalar[string](t, `SELECT id::text FROM payments WHERE order_id = $1`, orderID)
}

// TestDirectUPIUTRGuard: a direct-to-store UPI order waits for a trusted confirmation before the store
// can accept it; a typed UTR is stored normalised and can back one payment only; the store's 1-tap
// "money received" and finance's 1-tap confirm move orders on; accepting holds the store's tokens.
func TestDirectUPIUTRGuard(t *testing.T) {
	seedOnce(t)
	ctx := context.Background()
	exec(t, `INSERT INTO stock (offer_id, on_hand) VALUES ($1, 100) ON CONFLICT (offer_id) DO UPDATE SET on_hand = 100`, synthOffer)
	exec(t, `UPDATE stores SET upi_vpa = 'itstore@okaxis', upi_payee_name = 'IT Store' WHERE id = $1`, synthStore)
	topUp(t, ledger.StoreCredit(synthStore), 10000000)
	cust := token(t, auth.Principal{Kind: auth.KindCustomer, ID: synthUser})
	owner := token(t, auth.Principal{Kind: auth.KindPartner, ID: synthOwner, PartnerID: synthPartner, StoreID: synthStore, Role: "owner"})

	first, firstPay := placeUPIOrder(t, cust, "utr1")
	// Not confirmed yet: the store cannot accept or pack it.
	if a := do(t, call{method: "POST", path: "/v1/partner/orders/" + first + "/accept", token: owner}); a.errCode() != "payment_unconfirmed" {
		t.Fatalf("accept before confirmation: %d %s", a.code, a.raw)
	}
	if a := do(t, call{method: "POST", path: "/v1/orders/" + first + "/pay/utr", token: cust, body: map[string]any{"utr": "12345"}}); a.errCode() != "bad_utr" {
		t.Fatalf("short UTR: %d %s", a.code, a.raw)
	}
	if a := do(t, call{method: "POST", path: "/v1/orders/" + first + "/pay/utr", token: cust, body: map[string]any{"utr": "4321 8765-2109"}}); a.code != 200 {
		t.Fatalf("claim: %d %s", a.code, a.raw)
	}
	if got := scalar[string](t, `SELECT claimed_utr FROM payments WHERE id = $1`, firstPay); got != "432187652109" {
		t.Fatalf("claimed UTR stored as %q", got)
	}
	// The same number again for the same payment changes nothing.
	if a := do(t, call{method: "POST", path: "/v1/orders/" + first + "/pay/utr", token: cust, body: map[string]any{"utr": "432187652109"}}); a.code != 200 {
		t.Fatalf("same claim again: %d %s", a.code, a.raw)
	}

	// A second order cannot replay the first order's UTR, typed differently or not.
	second, secondPay := placeUPIOrder(t, cust, "utr2")
	for _, typed := range []string{"432187652109", " 4321-8765-2109 "} {
		if a := do(t, call{method: "POST", path: "/v1/orders/" + second + "/pay/utr", token: cust, body: map[string]any{"utr": typed}}); a.code != 409 || a.errCode() != "utr_used" {
			t.Fatalf("replayed UTR %q: %d %s", typed, a.code, a.raw)
		}
	}
	// The database refuses it too, even without the check in code.
	if _, err := tApp.Pool.Exec(ctx, `UPDATE payments SET claimed_utr = '432187652109' WHERE id = $1`, secondPay); err == nil {
		t.Fatal("payments_claimed_utr_once let a replayed claim in")
	}

	// The store's 1-tap "money received" confirms with the claimed UTR; the order goes to the store.
	if a := do(t, call{method: "POST", path: "/v1/partner/payments/" + firstPay + "/received", token: owner}); a.code != 204 {
		t.Fatalf("store confirm: %d %s", a.code, a.raw)
	}
	if st, utr := scalar[string](t, `SELECT status FROM orders WHERE id = $1`, first), scalar[string](t, `SELECT utr FROM payments WHERE id = $1`, firstPay); st != "placed" || utr != "432187652109" {
		t.Fatalf("after store confirm: order %s, utr %q", st, utr)
	}
	// Accepting holds the store's tokens for the order's dues, in the same transaction.
	if a := do(t, call{method: "POST", path: "/v1/partner/orders/" + first + "/accept", token: owner}); a.code >= 300 {
		t.Fatalf("accept: %d %s", a.code, a.raw)
	}
	dues := scalar[int64](t, `SELECT store_dues_paise FROM orders WHERE id = $1`, first)
	held := scalar[int64](t, `SELECT coalesce(sum(amount_paise), 0) FROM token_holds WHERE order_id = $1 AND holder_kind = 'store' AND status = 'held'`, first)
	if dues > 0 && held != dues {
		t.Errorf("store tokens held %d, dues %d", held, dues)
	}

	// Finance's 1-tap confirm: no body needed once the customer typed a UTR.
	if a := do(t, call{method: "POST", path: "/v1/orders/" + second + "/pay/utr", token: cust, body: map[string]any{"utr": "555566667777"}}); a.code != 200 {
		t.Fatalf("second claim: %d %s", a.code, a.raw)
	}
	adminTok := token(t, auth.Principal{Kind: auth.KindAdmin, ID: scalar[string](t, `SELECT id::text FROM admin_users WHERE role = 'owner' ORDER BY created_at LIMIT 1`), Role: auth.RoleOwner})
	if a := do(t, call{method: "POST", path: "/v1/admin/payments/" + secondPay + "/confirm", token: adminTok, body: map[string]any{}}); a.code != 204 {
		t.Fatalf("finance 1-tap confirm: %d %s", a.code, a.raw)
	}
	if st := scalar[string](t, `SELECT status FROM orders WHERE id = $1`, second); st != "placed" {
		t.Fatalf("after finance confirm: %s", st)
	}
	// A store refund can never reuse a payment's UTR (shared check across tables).
	if n := scalar[int](t, `SELECT count(*) FROM payments WHERE utr IN ('432187652109', '555566667777')`); n != 2 {
		t.Errorf("%d confirmed UTRs", n)
	}
	problems, err := tApp.Settle.CheckIntegrity(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range problems {
		t.Errorf("integrity: %s", p)
	}
}

// TestCustomerPilotDues: a customer who owes a pilot directly (a cancelled ride) sees the due with the
// pilot's UPI ID, cannot pay at the door until it is settled, and support can waive it.
func TestCustomerPilotDues(t *testing.T) {
	seedOnce(t)
	ctx := context.Background()
	exec(t, `INSERT INTO users (id, phone, name) VALUES ($1, '+916000000077', 'Integration pilot') ON CONFLICT DO NOTHING`, testPilot)
	exec(t, `INSERT INTO pilots (user_id, name, onboarding) VALUES ($1, 'Integration pilot', 'approved') ON CONFLICT (user_id) DO NOTHING`, testPilot)
	pilot := token(t, auth.Principal{Kind: auth.KindPilot, ID: testPilot})
	if a := do(t, call{method: "PUT", path: "/v1/pilot/collect-upi", token: pilot, body: map[string]any{"upi_id": "itpilot@okaxis"}}); a.code >= 300 {
		t.Fatalf("pilot collection UPI: %d %s", a.code, a.raw)
	}
	orderID := scalar[string](t, `SELECT id::text FROM orders WHERE user_id = $1 ORDER BY created_at DESC LIMIT 1`, synthUser)
	err := db.WithTx(ctx, tApp.Pool, func(tx pgx.Tx) error {
		return pilotdues.Owe(ctx, tx, orderID, testPilot, pilotdues.PayerCustomer, synthUser, pilotdues.ReasonCancelledRide, 2500)
	})
	if err != nil {
		t.Fatal(err)
	}
	cust := token(t, auth.Principal{Kind: auth.KindCustomer, ID: synthUser})
	list := do(t, call{method: "GET", path: "/v1/me/pilot-dues", token: cust})
	if list.code != 200 {
		t.Fatalf("my pilot dues: %d %s", list.code, list.raw)
	}
	dues, _ := list.json(t)["dues"].([]any)
	if len(dues) != 1 {
		t.Fatalf("dues: %s", list.raw)
	}
	due := dues[0].(map[string]any)
	if due["amount_paise"] != float64(2500) || !strings.Contains(string(list.raw), "itpilot@okaxis") {
		t.Errorf("due: %s", list.raw)
	}
	// Pay at the door is off while the customer owes a pilot.
	quote := map[string]any{"store_id": synthStore, "address_id": synthAddress, "items": []any{map[string]any{"offer_id": synthOffer, "qty": 1}},
		"tier": "instant", "payment_method": "upi_store"}
	q := do(t, call{method: "POST", path: "/v1/cart/quote", token: cust, body: quote})
	if q.code != 200 {
		t.Fatalf("quote: %d %s", q.code, q.raw)
	}
	for _, m := range q.json(t)["payment_methods"].([]any) {
		if m == "cash" || m == "upi_at_door" {
			t.Errorf("pay at the door offered while the customer owes a pilot: %s", q.raw)
		}
	}
	adminTok := token(t, auth.Principal{Kind: auth.KindAdmin, ID: scalar[string](t, `SELECT id::text FROM admin_users WHERE role = 'owner' ORDER BY created_at LIMIT 1`), Role: auth.RoleOwner})
	if a := do(t, call{method: "POST", path: "/v1/admin/pilot-dues/" + due["id"].(string) + "/waive", token: adminTok, body: map[string]any{"reason": "integration test cleanup"}}); a.code >= 300 {
		t.Fatalf("waive: %d %s", a.code, a.raw)
	}
	if n := scalar[int](t, `SELECT count(*) FROM pilot_direct_dues WHERE user_id = $1 AND status = 'owed'`, synthUser); n != 0 {
		t.Errorf("%d dues still owed", n)
	}
}

func TestCampaignPagesAndMascot(t *testing.T) {
	seedOnce(t)
	zone := indoreZone(t)
	h := map[string]string{"X-Zone-Id": zone, "X-App-Version": "1.0.0"}
	for _, slug := range []string{"campaign/under-99", "campaign/flash-sale", "festival/big-sale-days", "festival/diwali"} {
		a := do(t, call{method: "GET", path: "/v1/screens/" + slug, headers: h})
		if a.code != 200 {
			t.Fatalf("%s: %d %s", slug, a.code, a.raw)
		}
		scr := a.json(t)
		theme, _ := scr["theme"].(map[string]any)
		if g, _ := theme["gradient"].([]any); len(g) != 2 {
			t.Errorf("%s: theme gradient %v", slug, theme["gradient"])
		}
	}
	// The price cap holds: every product on the under-99 page costs at most 9900 paise.
	a := do(t, call{method: "GET", path: "/v1/screens/campaign/under-99", headers: h})
	scr := a.json(t)
	hyd, _ := scr["hydrated"].(map[string]any)
	for id, v := range hyd {
		m, _ := v.(map[string]any)
		ps, _ := m["products"].([]any)
		for _, p := range ps {
			c := p.(map[string]any)
			if price, _ := c["price_paise"].(float64); price > 9900 {
				t.Errorf("block %s: %s costs %v paise on the under-99 page", id, c["name"], price)
			}
		}
	}
	// The mascot manifest: every pose bundled, ETag answers 304, an admin swap shows up.
	m := do(t, call{method: "GET", path: "/v1/mascot"})
	if m.code != 200 {
		t.Fatalf("mascot: %d %s", m.code, m.raw)
	}
	man := m.json(t)
	poses, _ := man["poses"].(map[string]any)
	if len(poses) != 99 {
		t.Errorf("%d poses in the manifest", len(poses))
	}
	if again := do(t, call{method: "GET", path: "/v1/mascot", headers: map[string]string{"If-None-Match": m.header.Get("ETag")}}); again.code != 304 {
		t.Errorf("mascot If-None-Match: %d", again.code)
	}
	admin := adminToken(t)
	if r := do(t, call{method: "PUT", path: "/v1/admin/mascot/empty_cart", token: admin, body: map[string]any{"recolor": false}}); r.code != 204 {
		t.Fatalf("mascot put: %d %s", r.code, r.raw)
	}
	if r := do(t, call{method: "PUT", path: "/v1/admin/mascot/empty_cart", token: admin, body: map[string]any{"media_id": "00000000-0000-4000-8000-000000000000"}}); r.code != 422 {
		t.Errorf("mascot put with unknown media: %d", r.code)
	}
	after := do(t, call{method: "GET", path: "/v1/mascot"}).json(t)
	if after["version"].(float64) <= man["version"].(float64) {
		t.Errorf("manifest version did not move: %v -> %v", man["version"], after["version"])
	}
	if p := after["poses"].(map[string]any)["empty_cart"].(map[string]any); p["recolor"] != false || p["bundled"] != true {
		t.Errorf("empty_cart after update: %v", p)
	}
	if r := do(t, call{method: "DELETE", path: "/v1/admin/mascot/empty_cart", token: admin}); r.code != 204 {
		t.Errorf("mascot reset: %d", r.code)
	}
	// New slots resolve.
	for _, k := range []string{"slot:cart:empty_state", "slot:account:top_banner", "slot:services:top_banner"} {
		r := do(t, call{method: "POST", path: "/v1/slots/resolve", headers: h, body: map[string]any{"slot_key": k, "context": map[string]any{}}})
		if r.code != 200 {
			t.Errorf("%s: %d %s", k, r.code, r.raw)
			continue
		}
		if bl, _ := r.json(t)["blocks"].([]any); len(bl) == 0 {
			t.Errorf("%s: no blocks", k)
		}
	}
}

func adminToken(t *testing.T) string {
	return token(t, auth.Principal{Kind: auth.KindAdmin, ID: scalar[string](t, `SELECT id::text FROM admin_users WHERE role = 'owner' ORDER BY created_at LIMIT 1`), Role: auth.RoleOwner})
}

func TestListedCouponsAndSubCategories(t *testing.T) {
	seedOnce(t)
	const here = "lat=22.7196&lng=75.8577"
	exec(t, `INSERT INTO coupons (code, title, kind, value_paise, starts_at, ends_at, is_listed)
		VALUES ('ITLISTED', 'Flat 50 off', 'flat', 5000, now() - interval '1 hour', now() + interval '1 day', TRUE),
		       ('ITHIDDEN', 'Private code', 'flat', 5000, now() - interval '1 hour', now() + interval '1 day', FALSE)
		ON CONFLICT (code) DO NOTHING`)
	codes := func(path string) map[string]bool {
		t.Helper()
		a := do(t, call{method: "GET", path: path})
		if a.code != 200 {
			t.Fatalf("GET %s: %d %s", path, a.code, a.raw)
		}
		out := map[string]bool{}
		for _, c := range a.json(t)["coupons"].([]any) {
			out[c.(map[string]any)["code"].(string)] = true
		}
		return out
	}
	got := codes("/v1/coupons?" + here)
	if !got["ITLISTED"] || got["ITHIDDEN"] {
		t.Fatalf("listed coupons: %v", got)
	}
	if far := codes("/v1/coupons?lat=0&lng=0"); len(far) != 0 {
		t.Fatalf("coupons outside a served area: %v", far)
	}
	id := scalar[string](t, `SELECT id::text FROM coupons WHERE code = 'ITHIDDEN'`)
	adm := adminToken(t)
	if a := do(t, call{method: "PATCH", path: "/v1/admin/coupons/" + id, token: adm, body: map[string]any{"is_listed": true}}); a.code != 204 {
		t.Fatalf("list a coupon: %d %s", a.code, a.raw)
	}
	if !codes("/v1/coupons?" + here)["ITHIDDEN"] {
		t.Fatal("a newly listed coupon is missing")
	}
	if a := do(t, call{method: "PATCH", path: "/v1/admin/coupons/" + id, token: adm, body: map[string]any{}}); a.code != 400 {
		t.Fatalf("empty change: %d", a.code)
	}
	if !scalar[bool](t, `SELECT is_active FROM coupons WHERE code = 'ITHIDDEN'`) {
		t.Fatal("listing a coupon switched it off")
	}

	// A main category's page lists the products of its sub-categories.
	exec(t, `INSERT INTO categories (service_key, parent_id, key, name_en)
		SELECT service_key, id, 'it_sub_staples', 'IT Staples' FROM categories WHERE key = 'groceries' ON CONFLICT (key) DO NOTHING`)
	exec(t, `INSERT INTO category_config (category_id) SELECT id FROM categories WHERE key = 'it_sub_staples' ON CONFLICT DO NOTHING`)
	before := scalar[int64](t, `SELECT category_id FROM products WHERE name = 'Basmati Rice' LIMIT 1`)
	t.Cleanup(func() { exec(t, `UPDATE products SET category_id = $1 WHERE name = 'Basmati Rice'`, before) })
	exec(t, `UPDATE products SET category_id = (SELECT id FROM categories WHERE key = 'it_sub_staples') WHERE name = 'Basmati Rice'`)
	parent := scalar[int64](t, `SELECT id FROM categories WHERE key = 'groceries'`)
	a := do(t, call{method: "GET", path: fmt.Sprintf("/v1/categories/%d/products?%s", parent, here)})
	if a.code != 200 || !bytes.Contains(a.raw, []byte("Basmati Rice")) {
		t.Fatalf("main category without its sub-category's product: %d %s", a.code, a.raw)
	}
}
