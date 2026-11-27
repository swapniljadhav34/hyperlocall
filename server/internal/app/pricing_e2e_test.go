package app

import (
	"context"
	"testing"
	"time"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/promo"
)

// TestPricingConfigAndPromotions covers the versioned pricing workflow (draft → simulate → publish →
// roll back, owner-only publishing, invalid drafts refused), coupons the platform pays for (owner
// only), store offers within the manager's cap with admin approval, and the coins page.
func TestPricingConfigAndPromotions(t *testing.T) {
	e := newEnv(t)
	owner, _ := e.adminSession(auth.RoleOwner, "owner@hl.test")
	finance, _ := e.adminSession(auth.RoleFinance, "finance@hl.test")
	marketing, _ := e.adminSession(auth.RoleMarketing, "marketing@hl.test")
	ops, _ := e.adminSession(auth.RoleOps, "ops@hl.test")

	var versions struct {
		Versions []struct {
			Version int64
			Status  string
		}
	}
	finance.must(200, "GET", "/v1/admin/pricing/versions", nil, &versions)
	if len(versions.Versions) != 1 || versions.Versions[0].Status != "published" {
		t.Fatalf("versions = %+v", versions.Versions)
	}
	first := versions.Versions[0].Version
	var draft map[string]any
	finance.must(201, "POST", "/v1/admin/pricing/drafts", map[string]any{"from_version": first, "note": "Lower platform fee"}, &draft)
	draftVersion := int64(draft["version"].(float64))

	// A broken draft is refused when edited.
	var current map[string]any
	finance.must(200, "GET", "/v1/admin/pricing/versions/"+itoa(draftVersion), nil, &current)
	cfg := current["config"].(map[string]any)
	cfg["max_tip_paise"] = -5
	if st := finance.do("PUT", "/v1/admin/pricing/drafts/"+itoa(draftVersion), map[string]any{"config": cfg, "note": "broken"}, nil); st != 422 {
		t.Fatalf("a broken draft was saved: %d", st)
	}
	cfg["max_tip_paise"] = 50000
	cfg["min_order_paise"] = 9900
	finance.must(204, "PUT", "/v1/admin/pricing/drafts/"+itoa(draftVersion), map[string]any{"config": cfg, "note": "Minimum ₹99"}, nil)

	// Simulate the draft: a ₹50 basket is below the new minimum.
	sim := map[string]any{"version": draftVersion, "tier": "h1", "payment_method": "upi_store", "distance_m": 1500,
		"items": []map[string]any{{"name": "Bread", "unit_price_paise": 5000, "mrp_paise": 5000, "qty": 1}}}
	if st := ops.do("POST", "/v1/admin/pricing/simulate", sim, nil); st != 422 {
		t.Fatalf("simulate below the minimum: %d", st)
	}
	sim["items"] = []map[string]any{{"name": "Rice", "unit_price_paise": 50000, "mrp_paise": 55000, "qty": 1}}
	var quote map[string]any
	ops.must(200, "POST", "/v1/admin/pricing/simulate", sim, &quote)
	if quote["total_paise"].(float64) <= 50000 {
		t.Fatalf("simulated total = %v", quote["total_paise"])
	}

	// Publishing is the owner's decision.
	if st := finance.do("POST", "/v1/admin/pricing/versions/"+itoa(draftVersion)+"/publish", nil, nil); st != 403 {
		t.Fatalf("SECURITY: finance published prices: %d", st)
	}
	owner.must(200, "POST", "/v1/admin/pricing/versions/"+itoa(draftVersion)+"/publish", nil, nil)
	live, v, _ := e.app.Pricing.Current(context.Background())
	if v != draftVersion || live.MinOrderPaise != 9900 {
		t.Fatalf("live version %d, min order %d", v, live.MinOrderPaise)
	}
	// One-click roll back: publish the old version again.
	owner.must(200, "POST", "/v1/admin/pricing/versions/"+itoa(first)+"/publish", nil, nil)
	live, v, _ = e.app.Pricing.Current(context.Background())
	if v != first || live.MinOrderPaise == 9900 {
		t.Fatal("roll back did not restore the old prices")
	}

	// Coupons: marketing may create store-funded coupons; platform-funded ones are the owner's.
	coupon := map[string]any{"code": "WELCOME50", "title": "₹50 off", "kind": "flat", "value_paise": 5000, "min_cart_paise": 30000,
		"platform_share_bp": 10000, "starts_at": time.Now(), "ends_at": time.Now().Add(24 * time.Hour), "per_user_limit": 1}
	if st := marketing.do("POST", "/v1/admin/coupons", coupon, nil); st != 403 {
		t.Fatalf("SECURITY: marketing created a platform-funded coupon: %d", st)
	}
	owner.must(201, "POST", "/v1/admin/coupons", coupon, nil)
	if st := ops.do("GET", "/v1/admin/coupons", nil, nil); st != 403 {
		t.Fatalf("ops reached coupons: %d", st)
	}

	// Store offers: within the manager's cap, shown only after approval.
	cityID, _ := e.newCity(ops)
	shop, storeID := e.shopOwner(phoneN(500), "essentials", cityID)
	var prod struct{ Product struct{ ID string } }
	shop.must(201, "POST", "/v1/partner/products", map[string]any{"category_id": e.categoryID("groceries"), "name": "Basmati Rice 1 kg", "brand": "Sona"}, &prod)
	var off struct {
		OfferID string `json:"offer_id"`
	}
	shop.must(201, "POST", "/v1/partner/offers", map[string]any{"product_id": prod.Product.ID, "price_paise": 10000, "mrp_paise": 12000, "initial_stock": 5}, &off)
	shop.must(201, "POST", "/v1/partner/staff", map[string]string{"phone": phoneN(501), "name": "Manager Mo", "role": "manager"}, nil)
	manager := e.signIn("partner", phoneN(501))
	big := map[string]any{"title": "Half price", "kind": "percent", "value_bp": 5000, "starts_at": time.Now(), "ends_at": time.Now().Add(48 * time.Hour)}
	if st := manager.do("POST", "/v1/partner/offers/promotions", big, nil); st != 403 {
		t.Fatalf("a manager ran an offer above the cap: %d", st)
	}
	flatAll := map[string]any{"title": "₹10 off all", "kind": "flat", "value_paise": 1000, "starts_at": time.Now(), "ends_at": time.Now().Add(48 * time.Hour)}
	if st := manager.do("POST", "/v1/partner/offers/promotions", flatAll, nil); st != 403 {
		t.Fatalf("a manager ran a store-wide flat offer: %d", st)
	}
	var made map[string]any
	manager.must(201, "POST", "/v1/partner/offers/promotions", map[string]any{"title": "10% off rice", "kind": "percent", "value_bp": 1000,
		"product_ids": []string{prod.Product.ID}, "starts_at": time.Now().Add(-time.Minute), "ends_at": time.Now().Add(48 * time.Hour)}, &made)
	offerID := made["offer"].(map[string]any)["id"].(string)
	price, _, _ := promo.OfferPrice(context.Background(), e.app.Pool, storeID, prod.Product.ID, 10000, time.Now())
	if price != 10000 {
		t.Fatal("an offer applied before approval")
	}
	marketing.must(204, "POST", "/v1/admin/store-offers/"+offerID+"/decision", map[string]string{"decision": "approve"}, nil)
	price, title, _ := promo.OfferPrice(context.Background(), e.app.Pool, storeID, prod.Product.ID, 10000, time.Now())
	if price != 9000 || title != "10% off rice" {
		t.Fatalf("offer price = %d %q, want 9000", price, title)
	}
	shop.must(204, "POST", "/v1/partner/offers/promotions/"+offerID+"/stop", nil, nil)
	if price, _, _ := promo.OfferPrice(context.Background(), e.app.Pool, storeID, prod.Product.ID, 10000, time.Now()); price != 10000 {
		t.Fatal("a stopped offer still applied")
	}

	// Coins page.
	c := e.signIn("customer", phoneN(502))
	var page struct {
		Balance int64 `json:"balance_paise"`
	}
	c.must(200, "GET", "/v1/me/coins", nil, &page)
	if page.Balance != 0 {
		t.Fatalf("new customer balance = %d", page.Balance)
	}
}
