package app

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/orders"
)

// orderWorld is a city with a shop selling two products and a signed-in customer with an address.
type orderWorld struct {
	e                   *env
	ops                 *client
	shop                *client
	storeID             string
	rice, cup           string // offer ids: groceries (₹100) and kitchen (₹250, returnable unopened)
	customer            *client
	addressID           string
	pilotID, proPilotID string
}

// newOrderWorld builds the world for order tests.
func newOrderWorld(t *testing.T) *orderWorld {
	e := newEnv(t)
	e.setSetting("login.otp_per_phone_10min", "10")
	e.setSetting("vendor.min_credit_paise", "-10000000") // shops in these tests run a tab instead of buying credits
	w := &orderWorld{e: e}
	w.ops, _ = e.adminSession(auth.RoleOps, "ops@hl.test")
	cityID, _ := e.newCity(w.ops)
	w.shop, w.storeID = e.shopOwner(phoneN(600), "essentials", cityID)
	catalog, _ := e.adminSession(auth.RoleCatalog, "catalog@hl.test")
	addOffer := func(cat, name string, price int64) string {
		var prod struct{ Product struct{ ID string } }
		specs := map[string]string{}
		if cat == "kitchen" {
			specs["type"] = "Cup"
		}
		w.shop.must(201, "POST", "/v1/partner/products", map[string]any{"category_id": e.categoryID(cat), "name": name, "brand": "Test",
			"specs": specs, "country_of_origin": "India"}, &prod)
		catalog.must(200, "PATCH", "/v1/admin/products/"+prod.Product.ID, map[string]string{"status": "approved"}, nil)
		var off struct {
			OfferID string `json:"offer_id"`
		}
		w.shop.must(201, "POST", "/v1/partner/offers", map[string]any{"product_id": prod.Product.ID, "price_paise": price, "mrp_paise": price, "initial_stock": 20}, &off)
		return off.OfferID
	}
	w.rice = addOffer("groceries", "Rice 1 kg", 10_000)
	// Kitchen is a Home & More category; the essentials store also sells it (store_services row added by the catalogue).
	_, _ = e.app.Pool.Exec(context.Background(), `INSERT INTO store_services (store_id, service_key) VALUES ($1, 'home') ON CONFLICT DO NOTHING`, w.storeID)
	w.cup = addOffer("kitchen", "Steel Cup", 25_000)
	w.customer = e.signIn("customer", phoneN(601))
	var addr struct{ Address struct{ ID string } }
	w.customer.must(201, "POST", "/v1/me/addresses", map[string]any{"line1": "Flat 2, Lane 3", "lat": 18.521, "lng": 73.851, "pin_confirmed": true,
		"gps_accuracy_m": 10, "state_code": "27"}, &addr)
	w.addressID = addr.Address.ID
	pilot := e.signIn("pilot", phoneN(602))
	_ = pilot
	pro := e.signIn("pilot", phoneN(603))
	_ = pro
	_ = e.app.Pool.QueryRow(context.Background(), `SELECT user_id::text FROM pilots p JOIN users u ON u.id = p.user_id WHERE u.phone = $1`, "+91"+phoneN(602)).Scan(&w.pilotID)
	_ = e.app.Pool.QueryRow(context.Background(), `SELECT user_id::text FROM pilots p JOIN users u ON u.id = p.user_id WHERE u.phone = $1`, "+91"+phoneN(603)).Scan(&w.proPilotID)
	_, _ = e.app.Pool.Exec(context.Background(), `UPDATE pilots SET tier = 'pro' WHERE user_id::text = $1`, w.proPilotID)
	return w
}

// basket is a quote/place body for the world's shop.
func (w *orderWorld) basket(method string, items ...map[string]any) map[string]any {
	return map[string]any{"store_id": w.storeID, "address_id": w.addressID, "items": items, "tier": "h1", "payment_method": method}
}

// place places an order and returns its id.
func (w *orderWorld) place(t *testing.T, key string, body map[string]any) map[string]any {
	t.Helper()
	body["client_order_id"] = "client-" + key
	var out map[string]any
	w.customer.headers["Idempotency-Key"] = "idem-" + key
	w.customer.must(201, "POST", "/v1/orders", body, &out)
	delete(w.customer.headers, "Idempotency-Key")
	return out
}

// tx runs fn in a transaction and fails the test on error.
func (w *orderWorld) tx(t *testing.T, fn func(tx pgx.Tx) error) {
	t.Helper()
	if err := db.WithTx(context.Background(), w.e.app.Pool, fn); err != nil {
		t.Fatal(err)
	}
}

// freeStock returns an offer's free stock.
func (w *orderWorld) freeStock(offer string) int {
	var n int
	_ = w.e.app.Pool.QueryRow(context.Background(), `SELECT on_hand - held FROM stock WHERE offer_id::text = $1`, offer).Scan(&n)
	return n
}

// TestGoodsOrderCashJourney covers quote, place (idempotent), store actions, pickup and delivery
// codes, payment at the door, rating, and that nobody else can see or change the order.
func TestGoodsOrderCashJourney(t *testing.T) {
	w := newOrderWorld(t)
	line := map[string]any{"offer_id": w.rice, "qty": 2}
	var q struct {
		Bill struct {
			TotalPaise int64 `json:"total_paise"`
		}
		Tiers          []struct{ Tier string }
		PaymentMethods []string `json:"payment_methods"`
		SellerName     string   `json:"seller_name"`
		Policy         []string
	}
	w.customer.must(200, "POST", "/v1/cart/quote", w.basket("cash", line), &q)
	if q.Bill.TotalPaise < 20_000 || len(q.Tiers) == 0 || q.SellerName == "" || len(q.Policy) == 0 {
		t.Fatalf("quote = %+v", q)
	}
	// The app cannot set a price: a stale total is refused with the new bill.
	body := w.basket("cash", line)
	body["expected_total_paise"] = 100
	body["client_order_id"] = "client-stale-0001"
	w.customer.headers["Idempotency-Key"] = "idem-stale-0001"
	if st := w.customer.do("POST", "/v1/orders", body, nil); st != 409 {
		t.Fatalf("SECURITY: an order placed at a total the server did not compute: %d", st)
	}
	delete(w.customer.headers, "Idempotency-Key")
	if st := w.customer.do("POST", "/v1/orders", w.basket("cash", line), nil); st != 400 {
		t.Fatalf("order placed without an Idempotency-Key: %d", st)
	}

	placed := w.place(t, "cash-0001", w.basket("cash", line))
	id := placed["order_id"].(string)
	if placed["status"] != "placed" || placed["payment_status"] != "collect_on_delivery" {
		t.Fatalf("placed = %v", placed)
	}
	if w.freeStock(w.rice) != 18 {
		t.Fatalf("stock not held: free = %d", w.freeStock(w.rice))
	}
	// The same request again (same key) gives the same order, not a second one.
	again := w.place(t, "cash-0001", w.basket("cash", line))
	if again["order_id"] != id {
		t.Fatal("a retried order made a second order")
	}
	var count int
	_ = w.e.app.Pool.QueryRow(context.Background(), `SELECT count(*) FROM orders`).Scan(&count)
	if count != 1 {
		t.Fatalf("%d orders, want 1", count)
	}

	// Privacy: another customer, another store.
	stranger := w.e.signIn("customer", phoneN(610))
	if st := stranger.do("GET", "/v1/orders/"+id, nil, nil); st != 404 {
		t.Fatalf("SECURITY: another customer read the order: %d", st)
	}
	other, _ := w.e.shopOwner(phoneN(611), "essentials", 1)
	if st := other.do("POST", "/v1/partner/orders/"+id+"/accept", nil, nil); st != 404 {
		t.Fatalf("SECURITY: another store accepted the order: %d", st)
	}

	var detail struct {
		Order struct {
			DeliveryCode string `json:"delivery_code"`
			PickupCode   string `json:"pickup_code"`
		}
	}
	w.customer.must(200, "GET", "/v1/orders/"+id, nil, &detail)
	deliveryCode := detail.Order.DeliveryCode
	if len(deliveryCode) != 4 {
		t.Fatal("the customer cannot see the delivery code")
	}
	w.shop.must(200, "POST", "/v1/partner/orders/"+id+"/accept", nil, nil)
	w.shop.must(200, "POST", "/v1/partner/orders/"+id+"/packing", nil, nil)
	var storeView struct {
		Order struct {
			DeliveryCode string `json:"delivery_code"`
			PickupCode   string `json:"pickup_code"`
		}
	}
	w.shop.must(200, "POST", "/v1/partner/orders/"+id+"/ready", nil, &storeView)
	pickupCode := storeView.Order.PickupCode
	if len(pickupCode) != 4 || storeView.Order.DeliveryCode != "" {
		t.Fatalf("store view: pickup %q, delivery %q (the store must never see the delivery code)", pickupCode, storeView.Order.DeliveryCode)
	}
	ctx := context.Background()
	w.tx(t, func(tx pgx.Tx) error { return orders.AssignPilot(ctx, tx, id, w.pilotID) })
	// A wrong code is refused and counted (the count is kept even though the attempt failed).
	err := db.WithTx(ctx, w.e.app.Pool, func(tx pgx.Tx) error {
		err := w.e.app.Orders.PickUp(ctx, tx, w.pilotID, id, "0000")
		if orders.IsWrongCode(err) {
			return nil
		}
		return err
	})
	if err != nil && pickupCode != "0000" {
		t.Fatal(err)
	}
	var tries int
	_ = w.e.app.Pool.QueryRow(ctx, `SELECT pickup_code_tries FROM orders WHERE id = $1`, id).Scan(&tries)
	if pickupCode != "0000" && tries != 1 {
		t.Fatalf("wrong code tries = %d", tries)
	}
	w.tx(t, func(tx pgx.Tx) error { return w.e.app.Orders.PickUp(ctx, tx, w.pilotID, id, pickupCode) })
	if err := db.WithTx(ctx, w.e.app.Pool, func(tx pgx.Tx) error { return w.e.app.Orders.Deliver(ctx, tx, w.proPilotID, id, deliveryCode) }); err == nil {
		t.Fatal("SECURITY: a pilot not on the order delivered it")
	}
	w.tx(t, func(tx pgx.Tx) error { return w.e.app.Orders.Deliver(ctx, tx, w.pilotID, id, deliveryCode) })
	var status, pay string
	_ = w.e.app.Pool.QueryRow(ctx, `SELECT status, payment_status FROM orders WHERE id = $1`, id).Scan(&status, &pay)
	if status != "delivered" || pay != "paid" {
		t.Fatalf("after delivery: %s %s", status, pay)
	}
	w.customer.must(201, "POST", "/v1/orders/"+id+"/reviews", map[string]any{"target": "store", "rating": 4, "body": "Good"}, nil)
	if st := w.customer.do("POST", "/v1/orders/"+id+"/reviews", map[string]any{"target": "store", "rating": 1}, nil); st != 409 {
		t.Fatalf("rated twice: %d", st)
	}
	var rating int
	_ = w.e.app.Pool.QueryRow(ctx, `SELECT rating_avg_x100 FROM stores WHERE id = $1`, w.storeID).Scan(&rating)
	if rating != 400 {
		t.Fatalf("store rating = %d", rating)
	}
	if st := w.customer.do("POST", "/v1/orders/"+id+"/cancel", map[string]string{"reason": "late"}, nil); st != 409 {
		t.Fatalf("a delivered order was cancelled: %d", st)
	}
}

// TestPrepaidCancelChargesAndDues covers prepaid confirmation (amount checked), free cancellation
// before acceptance, a stage charge after it, unpaid charges carried to the next bill, cash switched
// off above the dues limit, and the store's cancellation giving a matching credit.
func TestPrepaidCancelChargesAndDues(t *testing.T) {
	w := newOrderWorld(t)
	ctx := context.Background()
	line := map[string]any{"offer_id": w.rice, "qty": 1}
	placed := w.place(t, "upi-0001", w.basket("upi_store", line))
	id := placed["order_id"].(string)
	total := int64(placed["total_paise"].(float64))
	if placed["status"] != "payment_pending" {
		t.Fatalf("prepaid order status = %v", placed["status"])
	}
	if st := w.shop.do("POST", "/v1/partner/orders/"+id+"/accept", nil, nil); st != 409 {
		t.Fatalf("an unpaid order was accepted: %d", st)
	}
	if err := db.WithTx(ctx, w.e.app.Pool, func(tx pgx.Tx) error { return w.e.app.Orders.MarkPaid(ctx, tx, id, total-100, "test") }); err == nil {
		t.Fatal("SECURITY: a short payment confirmed the order")
	}
	w.tx(t, func(tx pgx.Tx) error { return w.e.app.Orders.MarkPaid(ctx, tx, id, total, "test") })
	w.tx(t, func(tx pgx.Tx) error { return w.e.app.Orders.MarkPaid(ctx, tx, id, total, "test") }) // a second confirmation changes nothing
	var preview struct{ Terms orders.Terms }
	w.customer.must(200, "GET", "/v1/orders/"+id+"/cancel", nil, &preview)
	if preview.Terms.ChargePaise != 0 || preview.Terms.RefundPaise != total {
		t.Fatalf("cancel before acceptance must be free: %+v", preview.Terms)
	}
	w.customer.must(200, "POST", "/v1/orders/"+id+"/cancel", map[string]string{"reason": "changed my mind"}, nil)
	if w.freeStock(w.rice) != 20 {
		t.Fatal("stock not released after cancellation")
	}

	// Switch the packing charge on: cancelling after acceptance now costs ₹10.
	w.e.setSetting("cancel.packing_charge_on", "true")
	w.e.setSetting("cancel.packing_charge_paise", "1000")
	w.e.setSetting("cancel.dues_limit_paise", "500")
	cod := w.place(t, "cod-0002", w.basket("cash", line))
	codID := cod["order_id"].(string)
	w.shop.must(200, "POST", "/v1/partner/orders/"+codID+"/accept", nil, nil)
	w.customer.must(200, "GET", "/v1/orders/"+codID+"/cancel", nil, &preview)
	if preview.Terms.ChargePaise != 1000 || preview.Terms.DuesPaise != 1000 {
		t.Fatalf("packing charge preview = %+v", preview.Terms)
	}
	w.customer.must(200, "POST", "/v1/orders/"+codID+"/cancel", map[string]string{"reason": "found it cheaper"}, nil)
	// The unpaid charge is on the next bill, and cash is off above the dues limit.
	var q struct {
		Bill struct {
			PreviousDues int64 `json:"previous_dues_paise"`
		}
		PaymentMethods []string `json:"payment_methods"`
	}
	w.customer.must(200, "POST", "/v1/cart/quote", w.basket("", line), &q)
	if q.Bill.PreviousDues != 1000 {
		t.Fatalf("previous dues on the next bill = %d", q.Bill.PreviousDues)
	}
	for _, m := range q.PaymentMethods {
		if m == "cash" {
			t.Fatal("cash offered above the dues limit")
		}
	}
	// Paying the next order in advance settles the dues.
	next := w.place(t, "upi-0003", w.basket("upi_store", line))
	var dueStatus string
	_ = w.e.app.Pool.QueryRow(ctx, `SELECT status FROM customer_dues LIMIT 1`).Scan(&dueStatus)
	if dueStatus != "settled" {
		t.Fatalf("dues status = %s", dueStatus)
	}
	nextID := next["order_id"].(string)
	w.tx(t, func(tx pgx.Tx) error {
		return w.e.app.Orders.MarkPaid(ctx, tx, nextID, int64(next["total_paise"].(float64)), "test")
	})
	// The store cancels after accepting: full refund, and the customer gets the matching credit.
	w.shop.must(200, "POST", "/v1/partner/orders/"+nextID+"/accept", nil, nil)
	w.shop.must(200, "POST", "/v1/partner/orders/"+nextID+"/reject", map[string]string{"reason": "shop closing"}, nil)
	var refund, paid int64
	_ = w.e.app.Pool.QueryRow(ctx, `SELECT refund_due_paise, paid_paise FROM orders WHERE id = $1`, nextID).Scan(&refund, &paid)
	if refund != paid {
		t.Fatalf("store cancellation refund %d of %d", refund, paid)
	}
	var credit int64
	_ = w.e.app.Pool.QueryRow(ctx, `SELECT coalesce(sum(delta_paise), 0) FROM coins_entries WHERE note = 'cancellation credit'`).Scan(&credit)
	if credit != 1000 {
		t.Fatalf("matching credit = %d, want 1000", credit)
	}
	// The dues the cancelled order had settled are open again.
	_ = w.e.app.Pool.QueryRow(ctx, `SELECT status FROM customer_dues LIMIT 1`).Scan(&dueStatus)
	if dueStatus != "open" {
		t.Fatalf("dues after the settling order was cancelled = %s", dueStatus)
	}
}

// TestSubstitutionReturnAndProRules covers a substitution, an out-of-stock line, a return with pickup
// and inspection, the pro-only rule and the store-acceptance timeout.
func TestSubstitutionReturnAndProRules(t *testing.T) {
	w := newOrderWorld(t)
	ctx := context.Background()
	placed := w.place(t, "sub-0001", w.basket("cash", map[string]any{"offer_id": w.rice, "qty": 3}, map[string]any{"offer_id": w.cup, "qty": 1}))
	id := placed["order_id"].(string)
	total := int64(placed["total_paise"].(float64))
	w.shop.must(200, "POST", "/v1/partner/orders/"+id+"/accept", nil, nil)
	w.shop.must(200, "POST", "/v1/partner/orders/"+id+"/lines/1/substitute", map[string]any{"qty": 2}, nil)
	var detail struct {
		Order struct {
			Substitutions []struct{ ID string }
			DeliveryCode  string `json:"delivery_code"`
			PickupCode    string `json:"pickup_code"`
		}
	}
	w.customer.must(200, "GET", "/v1/orders/"+id, nil, &detail)
	if len(detail.Order.Substitutions) != 1 {
		t.Fatal("substitution not shown to the customer")
	}
	if st := w.shop.do("POST", "/v1/partner/orders/"+id+"/ready", nil, nil); st != 409 {
		t.Fatalf("packed before the customer answered: %d", st)
	}
	w.customer.must(204, "POST", "/v1/orders/"+id+"/substitutions/"+detail.Order.Substitutions[0].ID, map[string]bool{"accept": true}, nil)
	var newTotal int64
	_ = w.e.app.Pool.QueryRow(ctx, `SELECT total_paise FROM orders WHERE id = $1`, id).Scan(&newTotal)
	if newTotal != total-10_000 {
		t.Fatalf("total after substitution %d, want %d", newTotal, total-10_000)
	}
	if w.freeStock(w.rice) != 18 {
		t.Fatalf("substitution hold wrong: free rice = %d", w.freeStock(w.rice))
	}
	w.shop.must(200, "POST", "/v1/partner/orders/"+id+"/ready", nil, &detail)
	pickup := detail.Order.PickupCode
	w.customer.must(200, "GET", "/v1/orders/"+id, nil, &detail)
	w.tx(t, func(tx pgx.Tx) error { return orders.AssignPilot(ctx, tx, id, w.pilotID) })
	w.tx(t, func(tx pgx.Tx) error { return w.e.app.Orders.PickUp(ctx, tx, w.pilotID, id, pickup) })
	w.tx(t, func(tx pgx.Tx) error {
		return w.e.app.Orders.Deliver(ctx, tx, w.pilotID, id, detail.Order.DeliveryCode)
	})

	// Rice (groceries) cannot be returned for a change of mind; the cup (unopened) can.
	if st := w.customer.do("POST", "/v1/orders/"+id+"/returns", map[string]any{"reason": "changed_mind", "lines": []map[string]int{{"line_no": 1, "qty": 1}}}, nil); st != 422 {
		t.Fatalf("groceries returned for a change of mind: %d", st)
	}
	var ret struct {
		ReturnID   string `json:"return_id"`
		PickupCode string `json:"pickup_code"`
	}
	w.customer.must(201, "POST", "/v1/orders/"+id+"/returns", map[string]any{"reason": "changed_mind", "lines": []map[string]int{{"line_no": 2, "qty": 1}}}, &ret)
	cupBefore := w.freeStock(w.cup)
	w.tx(t, func(tx pgx.Tx) error {
		return w.e.app.Orders.PickUpReturn(ctx, tx, w.pilotID, ret.ReturnID, ret.PickupCode)
	})
	if w.freeStock(w.cup) != cupBefore {
		t.Fatal("stock came back before the store accepted the return")
	}
	var refund struct {
		RefundPaise int64 `json:"refund_paise"`
	}
	w.shop.must(200, "POST", "/v1/partner/returns/"+ret.ReturnID+"/inspect", map[string]any{"approve": true, "note": "unopened"}, &refund)
	if refund.RefundPaise != 25_000 || w.freeStock(w.cup) != cupBefore+1 {
		t.Fatalf("return refund %d, cup stock %d", refund.RefundPaise, w.freeStock(w.cup))
	}

	// Pro-only: a high-value item cannot go to a standard pilot, and a manager may not accept it
	// until the admin allows.
	_, _ = w.e.app.Pool.Exec(ctx, `UPDATE products SET is_high_value = TRUE WHERE id = (SELECT product_id FROM offers WHERE id = $1)`, w.cup)
	hv := w.place(t, "hv-0001", w.basket("upi_store", map[string]any{"offer_id": w.cup, "qty": 1}))
	hvID := hv["order_id"].(string)
	w.tx(t, func(tx pgx.Tx) error {
		return w.e.app.Orders.MarkPaid(ctx, tx, hvID, int64(hv["total_paise"].(float64)), "test")
	})
	w.shop.must(201, "POST", "/v1/partner/staff", map[string]string{"phone": phoneN(620), "name": "Manager", "role": "manager"}, nil)
	manager := w.e.signIn("partner", phoneN(620))
	if st := manager.do("POST", "/v1/partner/orders/"+hvID+"/accept", nil, nil); st != 403 {
		t.Fatalf("a manager accepted a high-value order without permission: %d", st)
	}
	w.shop.must(200, "POST", "/v1/partner/orders/"+hvID+"/accept", nil, nil)
	if err := db.WithTx(ctx, w.e.app.Pool, func(tx pgx.Tx) error { return orders.AssignPilot(ctx, tx, hvID, w.pilotID) }); err == nil {
		t.Fatal("SECURITY: a pro-only order was assigned to a standard pilot")
	}
	w.tx(t, func(tx pgx.Tx) error { return orders.AssignPilot(ctx, tx, hvID, w.proPilotID) })

	// A store that does not accept in time: the order is cancelled with a full refund.
	late := w.place(t, "late-0001", w.basket("cash", map[string]any{"offer_id": w.rice, "qty": 1}))
	_, _ = w.e.app.Pool.Exec(ctx, `UPDATE orders SET accept_by = now() - interval '1 minute' WHERE id::text = $1`, late["order_id"])
	n, err := w.e.app.Orders.ExpireUnaccepted(ctx)
	if err != nil || n != 1 {
		t.Fatalf("expired %d, %v", n, err)
	}
	var lateStatus, by string
	_ = w.e.app.Pool.QueryRow(ctx, `SELECT status, cancelled_by FROM orders WHERE id::text = $1`, late["order_id"]).Scan(&lateStatus, &by)
	if lateStatus != "cancelled" || by != "store" {
		t.Fatalf("late order: %s by %s", lateStatus, by)
	}
	// Account deletion waits while an order is on its way.
	w.customer.must(200, "POST", "/v1/me/delete/code", nil, nil)
	if st := w.customer.do("POST", "/v1/me/delete", map[string]string{"code": w.e.app.FakeSMS.Last("+91" + phoneN(601))}, nil); st != 409 {
		t.Fatalf("account deleted with an order on its way: %d", st)
	}
}
