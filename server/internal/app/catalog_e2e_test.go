package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"
	"time"

	"hyperlocall/internal/auth"
)

// shopOwner signs a partner in, registers a business and a store, approves both directly in the
// database (the review journey has its own test) and returns the owner's client and store id.
func (e *env) shopOwner(phone, businessType string, cityID int64) (*client, string) {
	e.t.Helper()
	c := e.signIn("partner", phone)
	var reg map[string]any
	c.must(201, "POST", "/v1/partner/register", map[string]string{"business_type": businessType, "display_name": "Shop " + phone}, &reg)
	c.useTokens(reg)
	var made map[string]any
	c.must(201, "POST", "/v1/partner/stores", map[string]any{"name": "Shop " + phone, "address": "Shop 1, Main Road, Pune",
		"lat": 18.52, "lng": 73.85, "city_id": cityID}, &made)
	c.useTokens(made)
	storeID := made["store"].(map[string]any)["id"].(string)
	_, err := e.app.Pool.Exec(context.Background(), `UPDATE partners SET status = 'approved' WHERE id = (SELECT partner_id FROM stores WHERE id = $1)`, storeID)
	if err == nil {
		_, err = e.app.Pool.Exec(context.Background(), `UPDATE stores SET status = 'approved', can_sell = TRUE, sell_block_reason = '', is_open = TRUE,
			upi_vpa = 'shop@okhdfc' WHERE id = $1`, storeID)
	}
	if err == nil {
		// The licences the business type needs, already verified (the review journey has its own test).
		_, err = e.app.Pool.Exec(context.Background(), `INSERT INTO partner_licences (partner_id, kind, number, status)
			SELECT s.partner_id, k, 'TEST-LICENCE-1', 'verified' FROM stores s, unnest(ARRAY['fssai','gst_registration','bis_toys']) k WHERE s.id = $1`, storeID)
	}
	if err != nil {
		e.t.Fatal(err)
	}
	return c, storeID
}

// categoryID returns the id of a category by key.
func (e *env) categoryID(key string) int64 {
	var id int64
	if err := e.app.Pool.QueryRow(context.Background(), `SELECT id FROM categories WHERE key = $1`, key).Scan(&id); err != nil {
		e.t.Fatal(err)
	}
	return id
}

// TestCatalogInventoryJourney covers proposing and approving products, offers, specs rules, open-box
// rules, the customer's views with the seller shown, real low-stock counts, search with Hinglish,
// hidden services, bulk import, goods received, counts and POS sales.
func TestCatalogInventoryJourney(t *testing.T) {
	e := newEnv(t)
	ops, _ := e.adminSession(auth.RoleOps, "ops@hl.test")
	catalog, _ := e.adminSession(auth.RoleCatalog, "catalog@hl.test")
	cityID, _ := e.newCity(ops)
	shop, _ := e.shopOwner(phoneN(400), "essentials", cityID)
	visitor := e.anon()

	// Propose a grocery product; it cannot be sold until approved.
	var prop struct{ Product struct{ ID, Status string } }
	shop.must(201, "POST", "/v1/partner/products", map[string]any{"category_id": e.categoryID("dairy_bread"), "name": "Gokul Fresh Milk",
		"brand": "Gokul Farms", "unit_label": "1 L", "gtin": "8901030865275"}, &prop)
	if prop.Product.Status != "proposed" {
		t.Fatalf("status = %s", prop.Product.Status)
	}
	var offer struct {
		OfferID string `json:"offer_id"`
	}
	shop.must(201, "POST", "/v1/partner/offers", map[string]any{"product_id": prop.Product.ID, "price_paise": 6800, "mrp_paise": 7000,
		"initial_stock": 10, "batch_code": "B1", "expires_on": time.Now().AddDate(0, 0, 3).Format("2006-01-02")}, &offer)
	if st := visitor.do("GET", "/v1/products/"+prop.Product.ID+"?lat=18.52&lng=73.85", nil, nil); st != 404 {
		t.Fatalf("an unapproved product was shown: %d", st)
	}
	catalog.must(200, "PATCH", "/v1/admin/products/"+prop.Product.ID, map[string]string{"status": "approved"}, nil)

	var page struct {
		Offers []struct {
			SellerName string `json:"seller_name"`
			OnlyLeft   *int   `json:"only_left"`
			DiscountBP int64  `json:"discount_bp"`
		}
	}
	visitor.must(200, "GET", "/v1/products/"+prop.Product.ID+"?lat=18.52&lng=73.85", nil, &page)
	if len(page.Offers) != 1 || page.Offers[0].SellerName == "" || page.Offers[0].OnlyLeft != nil || page.Offers[0].DiscountBP != 285 {
		t.Fatalf("product page offers = %+v", page.Offers)
	}
	// Real low stock is shown; nothing invented above it.
	shop.must(204, "POST", "/v1/partner/stock/"+offer.OfferID+"/adjust", map[string]any{"delta": -7, "reason": "wastage"}, nil)
	visitor.must(200, "GET", "/v1/products/"+prop.Product.ID+"?lat=18.52&lng=73.85", nil, &page)
	if page.Offers[0].OnlyLeft == nil || *page.Offers[0].OnlyLeft != 3 {
		t.Fatalf("only_left = %v, want 3", page.Offers[0].OnlyLeft)
	}
	var vis struct{ Services []struct{ Key string } }
	visitor.must(200, "GET", "/v1/services?lat=18.52&lng=73.85", nil, &vis)
	if len(vis.Services) != 1 || vis.Services[0].Key != "essentials" {
		t.Fatalf("visible = %+v", vis.Services)
	}

	// Search forgives Hinglish; hidden services never appear.
	var found struct {
		Products []struct{ Name string }
	}
	visitor.must(200, "GET", "/v1/search?q=doodh&lat=18.52&lng=73.85", nil, &found)
	if len(found.Products) != 1 {
		t.Fatalf("Hinglish search found %d products", len(found.Products))
	}
	visitor.must(200, "GET", "/v1/search?q=gokul%25&lat=18.52&lng=73.85", nil, &found)
	ops.must(200, "PATCH", "/v1/admin/services/essentials", map[string]string{"status": "off"}, nil)
	visitor.must(200, "GET", "/v1/search?q=milk&lat=18.52&lng=73.85", nil, &found)
	if len(found.Products) != 0 {
		t.Fatal("a switched-off service appeared in search")
	}
	if st := visitor.do("GET", "/v1/products/"+prop.Product.ID+"?lat=18.52&lng=73.85", nil, nil); st != 404 {
		t.Fatalf("a switched-off service's product page opened: %d", st)
	}
	ops.must(200, "PATCH", "/v1/admin/services/essentials", map[string]string{"status": "live"}, nil)

	// Another store cannot touch this store's offer.
	other, _ := e.shopOwner(phoneN(401), "essentials", cityID)
	if st := other.do("POST", "/v1/partner/stock/"+offer.OfferID+"/adjust", map[string]any{"delta": -1, "reason": "wastage"}, nil); st != 404 {
		t.Fatalf("SECURITY: another store adjusted this stock: %d", st)
	}
	if st := other.do("PATCH", "/v1/partner/offers/"+offer.OfferID, map[string]any{"price_paise": 100}, nil); st != 404 {
		t.Fatalf("SECURITY: another store changed this price: %d", st)
	}

	// Goods received with a shortage, then a stock count.
	var grn map[string]any
	shop.must(201, "POST", "/v1/partner/goods-received", map[string]any{"lines": []map[string]any{
		{"offer_id": offer.OfferID, "qty": 8, "expected": 10, "batch_code": "B2", "expires_on": time.Now().AddDate(0, 0, 5).Format("2006-01-02")}}}, &grn)
	if grn["shortages"].(float64) != 1 {
		t.Fatalf("shortage not recorded: %v", grn)
	}
	var cnt map[string]string
	shop.must(201, "POST", "/v1/partner/stock-counts", nil, &cnt)
	shop.must(204, "PUT", "/v1/partner/stock-counts/"+cnt["count_id"]+"/lines", map[string]any{"lines": []map[string]any{{"offer_id": offer.OfferID, "counted": 9}}}, nil)
	shop.must(200, "POST", "/v1/partner/stock-counts/"+cnt["count_id"]+"/close", nil, nil)
	var stock struct {
		Stock []struct {
			OnHand int `json:"on_hand"`
		}
	}
	shop.must(200, "GET", "/v1/partner/stock", nil, &stock)
	if len(stock.Stock) != 1 || stock.Stock[0].OnHand != 9 {
		t.Fatalf("stock after count = %+v", stock.Stock)
	}

	// POS: staff get no discount; a sale sent twice counts once; prices come from the server.
	shop.must(201, "POST", "/v1/partner/staff", map[string]string{"phone": phoneN(402), "name": "Counter Kiran", "role": "staff"}, nil)
	staff := e.signIn("partner", phoneN(402))
	sale := map[string]any{"client_sale_id": "sale-0001-abcd", "sold_at": time.Now().Add(-time.Hour), "payment_method": "cash",
		"was_offline": true, "client_total_paise": 13600, "lines": []map[string]any{{"offer_id": offer.OfferID, "qty": 2}}}
	discounted := map[string]any{"client_sale_id": "sale-0002-abcd", "sold_at": time.Now(), "payment_method": "cash", "discount_bp": 500,
		"lines": []map[string]any{{"offer_id": offer.OfferID, "qty": 1}}}
	var pos struct {
		Results []struct {
			Status     string
			TotalPaise int64 `json:"total_paise"`
		}
	}
	staff.must(200, "POST", "/v1/partner/pos/sales", map[string]any{"sales": []any{sale, sale, discounted}}, &pos)
	if pos.Results[0].Status != "recorded" || pos.Results[0].TotalPaise != 13600 || pos.Results[1].Status != "already_recorded" || pos.Results[2].Status != "refused" {
		t.Fatalf("pos results = %+v", pos.Results)
	}
	shop.must(200, "GET", "/v1/partner/stock", nil, &stock)
	if stock.Stock[0].OnHand != 7 {
		t.Fatalf("stock after POS = %d, want 7 (the repeated sale must count once)", stock.Stock[0].OnHand)
	}
	var day struct {
		ByMethod map[string]map[string]int64 `json:"by_method"`
	}
	shop.must(200, "GET", "/v1/partner/pos/day", nil, &day)
	if day.ByMethod["cash"]["total_paise"] != 13600 {
		t.Fatalf("cash tally = %v", day.ByMethod)
	}
	if st := staff.do("GET", "/v1/partner/pos/day", nil, nil); st != 403 {
		t.Fatalf("staff saw the cash tally: %d", st)
	}

	// Bulk import: one good row, one bad row; nothing is saved on a dry run.
	sheet := "Product Name,Category,Selling Price,MRP,Qty,Brand,Unit\nTata Salt,groceries,25,28,40,Tata,1 kg\nBad Row,groceries,30,20,1,X,1 kg\n"
	st, out := shop.uploadSheet("/v1/partner/catalog/import", sheet)
	if st != 200 || out["committed"] != false {
		t.Fatalf("dry run: %d %v", st, out)
	}
	counts := out["counts"].(map[string]any)
	if counts["new_proposed"] != float64(1) || counts["error"] != float64(1) {
		t.Fatalf("dry-run counts = %v", counts)
	}
	var proposed int
	_ = e.app.Pool.QueryRow(context.Background(), `SELECT count(*) FROM products WHERE name = 'Tata Salt'`).Scan(&proposed)
	if proposed != 0 {
		t.Fatal("a dry run saved a product")
	}
	st, out = shop.uploadSheet("/v1/partner/catalog/import?commit=true", sheet)
	if st != 200 || out["counts"].(map[string]any)["new_proposed"] != float64(1) {
		t.Fatalf("commit: %d %v", st, out)
	}
	_ = e.app.Pool.QueryRow(context.Background(), `SELECT count(*) FROM products WHERE name = 'Tata Salt' AND status = 'proposed'`).Scan(&proposed)
	if proposed != 1 {
		t.Fatal("import did not propose the product")
	}

	// Electronics: full specs are required; open-box items must be graded, cheaper and serial-tracked.
	tech, _ := e.shopOwner(phoneN(403), "electronics", cityID)
	if st := tech.do("POST", "/v1/partner/products", map[string]any{"category_id": e.categoryID("mobiles"), "name": "Nova 5", "brand": "Nova"}, nil); st != 422 {
		t.Fatalf("a phone without specs was accepted: %d", st)
	}
	var phone struct{ Product struct{ ID string } }
	tech.must(201, "POST", "/v1/partner/products", map[string]any{"category_id": e.categoryID("mobiles"), "name": "Nova 5 (6 GB, 128 GB)",
		"brand": "Nova", "country_of_origin": "India", "specs": map[string]string{"model": "Nova 5", "display": "6.6 inch LCD", "processor": "Octa-core",
			"ram_gb": "6", "storage_gb": "128", "battery_mah": "5000", "warranty_months": "12", "in_the_box": "Phone, charger"}}, &phone)
	catalog.must(200, "PATCH", "/v1/admin/products/"+phone.Product.ID, map[string]any{"status": "approved", "is_high_value": true}, nil)
	if st := tech.do("POST", "/v1/partner/offers", map[string]any{"product_id": phone.Product.ID, "condition": "open_box", "grade": "A",
		"price_paise": 1500000, "mrp_paise": 1600000, "initial_stock": 1, "serials": []string{"356938035643809"}}, nil); st != 422 {
		t.Fatalf("an open-box item priced like new was accepted: %d", st)
	}
	tech.must(201, "POST", "/v1/partner/offers", map[string]any{"product_id": phone.Product.ID, "condition": "open_box", "grade": "A",
		"battery_health": 90, "price_paise": 1300000, "mrp_paise": 1600000, "initial_stock": 1, "serials": []string{"356938035643809"}}, nil)
	var specPage struct {
		Specs   []struct{ Label string }
		Product struct {
			IsHighValue bool `json:"is_high_value"`
		}
	}
	visitor.must(200, "GET", "/v1/products/"+phone.Product.ID+"?lat=18.52&lng=73.85", nil, &specPage)
	if len(specPage.Specs) < 8 || !specPage.Product.IsHighValue {
		t.Fatalf("spec page = %+v", specPage)
	}
	// A store cannot mark its own goods high-value.
	if st := tech.do("POST", "/v1/partner/products", map[string]any{"category_id": e.categoryID("accessories"), "name": "Cable", "is_high_value": true}, nil); st != 400 {
		t.Fatalf("SECURITY: a store set the high-value flag: %d", st)
	}
	if strings.Contains(strings.ToLower(page.Offers[0].SellerName), "test") {
		t.Log("seller shown:", page.Offers[0].SellerName)
	}
}

// uploadSheet sends a CSV as the multipart field "file".
func (c *client) uploadSheet(path, csv string) (int, map[string]any) {
	c.e.t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("file", "products.csv")
	_, _ = fw.Write([]byte(csv))
	_ = mw.Close()
	req, _ := http.NewRequest(http.MethodPost, c.e.srv.URL+path, &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+c.token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.e.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	out := map[string]any{}
	_ = json.Unmarshal(raw, &out)
	return resp.StatusCode, out
}
