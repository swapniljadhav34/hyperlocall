package app

import (
	"context"
	"strings"
	"testing"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/services"
)

// liveStore creates an approved, selling store directly in the database (the full review journey is
// covered by TestPartnerJourneyAndStoreRoles) and returns its id.
func (e *env) liveStore(cityID int64, businessType string, lat, lng float64, items int) string {
	e.t.Helper()
	ctx := context.Background()
	var userID, partnerID, storeID string
	q := e.app.Pool
	if err := q.QueryRow(ctx, `INSERT INTO users (phone) VALUES ('+91'||(9100000000 + (random()*89999999)::bigint)::text) RETURNING id`).Scan(&userID); err != nil {
		e.t.Fatal(err)
	}
	if err := q.QueryRow(ctx, `INSERT INTO partners (kind, business_type, display_name, owner_user_id, status) VALUES ('store', $1, 'Test Store', $2, 'approved') RETURNING id`,
		businessType, userID).Scan(&partnerID); err != nil {
		e.t.Fatal(err)
	}
	if err := q.QueryRow(ctx, `INSERT INTO stores (partner_id, name, address, location, city_id, state_code, status, is_open, upi_vpa, can_sell, sell_block_reason, takes_scheduled)
		VALUES ($1, 'Test Store', 'Shop 1, Test Road', ST_SetSRID(ST_MakePoint($3, $2), 4326)::geography, $4, '27', 'approved', TRUE, 'test@okhdfc', TRUE, '', FALSE) RETURNING id`,
		partnerID, lat, lng, cityID).Scan(&storeID); err != nil {
		e.t.Fatal(err)
	}
	if _, err := q.Exec(ctx, `INSERT INTO store_services (store_id, service_key, item_count) VALUES ($1, $2, $3)`, storeID, businessType, items); err != nil {
		e.t.Fatal(err)
	}
	return storeID
}

// visibleKeys returns the service keys shown at a point to a client.
func visibleKeys(c *client, lat, lng string) []string {
	var out struct {
		Services []struct{ Key string }
		Served   bool
	}
	c.must(200, "GET", "/v1/services?lat="+lat+"&lng="+lng, nil, &out)
	keys := []string{}
	for _, s := range out.Services {
		keys = append(keys, s.Key)
	}
	return keys
}

// TestVisibilityRuleAndSwitchboard covers every part of the rule in MASTER_PROMPT 4.2.
func TestVisibilityRuleAndSwitchboard(t *testing.T) {
	e := newEnv(t)
	owner, _ := e.adminSession(auth.RoleOwner, "owner@hl.test")
	ops, _ := e.adminSession(auth.RoleOps, "ops@hl.test")
	viewer, _ := e.adminSession(auth.RoleViewer, "viewer@hl.test")
	cityID, _ := e.newCity(ops)
	visitor := e.anon()
	in, out := "18.52", "18.60" // inside and outside the zone (same longitude 73.85)

	// Live services with no business nearby are hidden.
	if keys := visibleKeys(visitor, in, "73.85"); len(keys) != 0 {
		t.Fatalf("services shown with no business: %v", keys)
	}
	storeID := e.liveStore(cityID, "essentials", 18.521, 73.851, 5)
	empty := e.liveStore(cityID, "fashion", 18.521, 73.851, 0) // a store with nothing to sell
	_ = empty
	if keys := visibleKeys(visitor, in, "73.85"); strings.Join(keys, ",") != "essentials" {
		t.Fatalf("visible = %v, want essentials only", keys)
	}
	// Outside every zone nothing is shown, even near a store.
	if keys := visibleKeys(visitor, out, "73.85"); len(keys) != 0 {
		t.Fatalf("services shown outside the served area: %v", keys)
	}
	// Out of the store's delivery radius.
	_, _ = e.app.Pool.Exec(context.Background(), `UPDATE stores SET delivery_radius_m = 300 WHERE id = $1`, storeID)
	if keys := visibleKeys(visitor, "18.53", "73.85"); len(keys) != 0 {
		t.Fatalf("shown outside the store's radius: %v", keys)
	}
	_, _ = e.app.Pool.Exec(context.Background(), `UPDATE stores SET delivery_radius_m = 4000 WHERE id = $1`, storeID)
	// Closed and not taking scheduled orders: hidden. Taking scheduled orders: shown.
	_, _ = e.app.Pool.Exec(context.Background(), `UPDATE stores SET is_open = FALSE WHERE id = $1`, storeID)
	if keys := visibleKeys(visitor, in, "73.85"); len(keys) != 0 {
		t.Fatalf("closed store's service shown: %v", keys)
	}
	_, _ = e.app.Pool.Exec(context.Background(), `UPDATE stores SET takes_scheduled = TRUE WHERE id = $1`, storeID)
	if keys := visibleKeys(visitor, in, "73.85"); len(keys) != 1 {
		t.Fatalf("store taking scheduled orders hidden: %v", keys)
	}
	// A store that cannot sell (for example a suspended business) does not count.
	_, _ = e.app.Pool.Exec(context.Background(), `UPDATE stores SET can_sell = FALSE WHERE id = $1`, storeID)
	if keys := visibleKeys(visitor, in, "73.85"); len(keys) != 0 {
		t.Fatalf("store that cannot sell counted: %v", keys)
	}
	_, _ = e.app.Pool.Exec(context.Background(), `UPDATE stores SET can_sell = TRUE WHERE id = $1`, storeID)

	// Switchboard off: hidden, and orders are refused.
	if st := viewer.do("PATCH", "/v1/admin/services/essentials", map[string]string{"status": "off"}, nil); st != 403 {
		t.Fatalf("SECURITY: a viewer changed the switchboard: %d", st)
	}
	ops.must(200, "PATCH", "/v1/admin/services/essentials", map[string]string{"status": "off"}, nil)
	if keys := visibleKeys(visitor, in, "73.85"); len(keys) != 0 {
		t.Fatalf("switched-off service shown: %v", keys)
	}
	if err := e.app.Catalog.RequireOrderable(context.Background(), "essentials", cityID, ""); err != services.ErrNotOrderable {
		t.Fatalf("order allowed for a switched-off service: %v", err)
	}
	// Live in other cities only.
	ops.must(200, "PATCH", "/v1/admin/services/essentials", map[string]any{"status": "live", "city_ids": []int64{cityID + 99}}, nil)
	if keys := visibleKeys(visitor, in, "73.85"); len(keys) != 0 {
		t.Fatalf("service shown in a city it is not live in: %v", keys)
	}
	ops.must(200, "PATCH", "/v1/admin/services/essentials", map[string]any{"status": "live", "city_ids": []int64{}}, nil)

	// Testing: only the listed phones see it.
	e.liveStore(cityID, "garden_farm", 18.522, 73.852, 3)
	tester := e.signIn("customer", phoneN(300))
	stranger := e.signIn("customer", phoneN(301))
	ops.must(200, "PATCH", "/v1/admin/services/garden_farm", map[string]any{"status": "testing", "test_phones": []string{phoneN(300)}}, nil)
	if keys := visibleKeys(tester, in, "73.85"); !strings.Contains(strings.Join(keys, ","), "garden_farm") {
		t.Fatalf("test phone does not see the testing service: %v", keys)
	}
	if keys := visibleKeys(stranger, in, "73.85"); strings.Contains(strings.Join(keys, ","), "garden_farm") {
		t.Fatalf("a testing service leaked to another phone: %v", keys)
	}
	if keys := visibleKeys(visitor, in, "73.85"); strings.Contains(strings.Join(keys, ","), "garden_farm") {
		t.Fatalf("a testing service leaked to a visitor: %v", keys)
	}

	// Licence gate: cabs need the platform's licence, confirmed by the owner only.
	if st := ops.do("PATCH", "/v1/admin/services/cabs", map[string]string{"status": "live"}, nil); st != 422 {
		t.Fatalf("cabs went live without the licence: %d", st)
	}
	if st := ops.do("PATCH", "/v1/admin/services/cabs", map[string]bool{"licence_confirmed": true}, nil); st != 403 {
		t.Fatalf("SECURITY: ops confirmed a platform licence: %d", st)
	}
	owner.must(200, "PATCH", "/v1/admin/services/cabs", map[string]any{"licence_confirmed": true, "status": "testing"}, nil)

	// Category set-up and categories in the visible list.
	var adminList struct {
		Categories []struct {
			ID  int64
			Key string
		}
	}
	ops.must(200, "GET", "/v1/admin/services", nil, &adminList)
	var groceries int64
	for _, c := range adminList.Categories {
		if c.Key == "groceries" {
			groceries = c.ID
		}
	}
	if st := ops.do("PUT", "/v1/admin/categories/"+itoa(groceries)+"/config", map[string]any{"sales_mode": "auction", "layout": "aisle",
		"return_condition": "none", "max_radius_m": 5000, "who_can_fulfil": []string{"bike"}}, nil); st != 422 {
		t.Fatalf("unknown sales mode accepted: %d", st)
	}
	ops.must(200, "PUT", "/v1/admin/categories/"+itoa(groceries)+"/config", map[string]any{"sales_mode": "pooled", "layout": "aisle",
		"return_condition": "reported_at_delivery", "max_radius_m": 5000, "who_can_fulfil": []string{"bicycle", "bike"}, "commission_bp": 800, "cod_enabled": true}, nil)
	ops.must(200, "PATCH", "/v1/admin/categories/"+itoa(groceries), map[string]bool{"is_active": false}, nil)
	var vis struct {
		Services []struct {
			Key        string
			Categories []struct{ Key string }
		}
	}
	visitor.must(200, "GET", "/v1/services?lat="+in+"&lng=73.85", nil, &vis)
	for _, s := range vis.Services {
		for _, c := range s.Categories {
			if c.Key == "groceries" {
				t.Fatal("a switched-off category is shown")
			}
		}
	}

	// Maps: the pin lookup works for signed-in people only, and returns a Plus Code.
	if st := visitor.do("GET", "/v1/geo/reverse?lat=18.52&lng=73.85", nil, nil); st != 401 {
		t.Fatalf("anonymous maps lookup allowed: %d", st)
	}
	_, _ = e.app.Pool.Exec(context.Background(), `INSERT INTO locality_fixes (wrong, correct) VALUES ('Pinned location', 'Kothrud Gaothan')`)
	var rev struct {
		Address  struct{ Locality string }
		PlusCode string `json:"plus_code"`
	}
	tester.must(200, "GET", "/v1/geo/reverse?lat=18.52&lng=73.85", nil, &rev)
	if rev.Address.Locality != "Kothrud Gaothan" || len(rev.PlusCode) != 12 {
		t.Fatalf("reverse = %+v", rev)
	}
}
