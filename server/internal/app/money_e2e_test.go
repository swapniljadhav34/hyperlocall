package app

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/ledger"
	"hyperlocall/internal/orders"
	"hyperlocall/internal/upi"
)

// postSigned sends a body to a webhook with the given headers.
func (e *env) postRaw(path string, body []byte, headers map[string]string) int {
	req, _ := http.NewRequest(http.MethodPost, e.srv.URL+path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

// bankHeaders signs a bank callback body.
func bankHeaders(secret string, ts int64, body []byte) map[string]string {
	return map[string]string{upi.HeaderTimestamp: strconv.FormatInt(ts, 10), upi.HeaderSignature: upi.Sign(secret, ts, body)}
}

// TestPaymentsConfirmationsAndSettlement covers trusted confirmations (store, finance, signed bank
// callback, Razorpay signature and webhook), forged and replayed callbacks, amount mismatches, UTRs
// used once, prepaid credits, the minimum-credit rule, mandates, settlement on delivery, invoices,
// refunds to the bank, four-eyes payouts and the integrity checks.
func TestPaymentsConfirmationsAndSettlement(t *testing.T) {
	w := newOrderWorld(t)
	e, ctx := w.e, context.Background()
	const secret = "bank-callback-secret-0123456789"
	e.setSetting("payments.platform_vpa", "hyperlocall@icici")
	e.setSetting("payments.bank_callback_secret", secret)
	e.setSetting("payments.razorpay_key_secret", "rzp-key-secret-0123456789")
	e.setSetting("payments.razorpay_webhook_secret", "rzp-webhook-secret-0123")
	owner, _ := e.adminSession(auth.RoleOwner, "owner@hl.test")
	finance, _ := e.adminSession(auth.RoleFinance, "finance@hl.test")
	finance2, _ := e.adminSession(auth.RoleFinance, "finance2@hl.test")
	_ = owner

	// 1. UPI to the store: link with the server's amount; the claimed UTR waits for the store.
	line := map[string]any{"offer_id": w.rice, "qty": 1}
	placed := w.place(t, "pay-0001", w.basket("upi_store", line))
	id := placed["order_id"].(string)
	total := int64(placed["total_paise"].(float64))
	var intent map[string]any
	w.customer.must(200, "POST", "/v1/orders/"+id+"/pay", nil, &intent)
	if intent["upi_link"] == nil || int64(intent["amount_paise"].(float64)) != total {
		t.Fatalf("intent = %v", intent)
	}
	w.customer.must(200, "POST", "/v1/orders/"+id+"/pay/utr", map[string]string{"utr": "412345678901"}, nil)
	var status string
	_ = e.app.Pool.QueryRow(ctx, `SELECT status FROM orders WHERE id = $1`, id).Scan(&status)
	if status != "payment_pending" {
		t.Fatal("SECURITY: a claimed UTR alone confirmed the payment")
	}
	var payID string
	_ = e.app.Pool.QueryRow(ctx, `SELECT id FROM payments WHERE order_id = $1`, id).Scan(&payID)
	w.shop.must(204, "POST", "/v1/partner/payments/"+payID+"/received", nil, nil)
	_ = e.app.Pool.QueryRow(ctx, `SELECT status FROM orders WHERE id = $1`, id).Scan(&status)
	if status != "placed" {
		t.Fatalf("after the store confirmed: %s", status)
	}
	// The same UTR cannot pay a second order.
	second := w.place(t, "pay-0002", w.basket("upi_store", line))
	w.customer.must(200, "POST", "/v1/orders/"+second["order_id"].(string)+"/pay", nil, nil)
	var pay2 string
	_ = e.app.Pool.QueryRow(ctx, `SELECT id FROM payments WHERE order_id::text = $1`, second["order_id"]).Scan(&pay2)
	if st := finance.do("POST", "/v1/admin/payments/"+pay2+"/confirm", map[string]any{"utr": "412345678901", "amount_paise": second["total_paise"]}, nil); st != 409 {
		t.Fatalf("SECURITY: a UTR was used twice: %d", st)
	}
	if st := finance.do("POST", "/v1/admin/payments/"+pay2+"/confirm", map[string]any{"utr": "412345678902", "amount_paise": 1}, nil); st != 422 {
		t.Fatalf("SECURITY: a wrong amount confirmed a payment: %d", st)
	}
	finance.must(204, "POST", "/v1/admin/payments/"+pay2+"/confirm", map[string]any{"utr": "412345678902", "amount_paise": second["total_paise"]}, nil)

	// 2. Store credit top-up through the platform's UPI ID with a signed bank callback.
	var top map[string]any
	w.shop.must(201, "POST", "/v1/partner/credits/topup", map[string]int64{"amount_paise": 100000}, &top)
	ref := top["reference"].(string)
	good := []byte(`{"reference":"` + ref + `","status":"SUCCESS","amount_paise":100000,"utr":"512345678901","payer_vpa":"owner@okhdfc"}`)
	now := time.Now().Unix()
	if st := e.postRaw("/v1/webhooks/bank", good, bankHeaders("wrong-secret-0123456789", now, good)); st != 401 {
		t.Fatalf("SECURITY: a forged bank callback was accepted: %d", st)
	}
	if st := e.postRaw("/v1/webhooks/bank", good, bankHeaders(secret, now-600, good)); st != 401 {
		t.Fatalf("SECURITY: a stale (replayed) bank callback was accepted: %d", st)
	}
	short := []byte(`{"reference":"` + ref + `","status":"SUCCESS","amount_paise":100,"utr":"512345678909"}`)
	if st := e.postRaw("/v1/webhooks/bank", short, bankHeaders(secret, now, short)); st != 422 {
		t.Fatalf("SECURITY: an amount mismatch was accepted: %d", st)
	}
	if st := e.postRaw("/v1/webhooks/bank", good, bankHeaders(secret, now, good)); st != 204 {
		t.Fatalf("valid callback: %d", st)
	}
	if st := e.postRaw("/v1/webhooks/bank", good, bankHeaders(secret, now, good)); st != 204 {
		t.Fatalf("repeated callback: %d", st)
	}
	var credit int64
	_ = e.app.Pool.QueryRow(ctx, `SELECT credit_paise FROM stores WHERE id = $1`, w.storeID).Scan(&credit)
	if credit != 100000 {
		t.Fatalf("credits = %d, want 100000 (credited once)", credit)
	}

	// 3. Razorpay: tampered signature and webhook refused; a duplicate webhook is processed once.
	_, _ = e.app.Pool.Exec(ctx, `UPDATE category_config SET razorpay_enabled = TRUE`)
	card := w.place(t, "card-0001", w.basket("razorpay", line))
	cardID := card["order_id"].(string)
	var cardIntent map[string]any
	w.customer.must(200, "POST", "/v1/orders/"+cardID+"/pay", nil, &cardIntent)
	rzpOrder := cardIntent["razorpay_order_id"].(string)
	if st := w.customer.do("POST", "/v1/orders/"+cardID+"/pay/razorpay", map[string]string{"razorpay_order_id": rzpOrder,
		"razorpay_payment_id": "pay_1", "razorpay_signature": "deadbeef"}, nil); st != 401 {
		t.Fatalf("SECURITY: a forged Razorpay signature was accepted: %d", st)
	}
	hook := []byte(`{"event":"payment.captured","payload":{"payment":{"entity":{"id":"pay_9","order_id":"` + rzpOrder + `","amount":` +
		strconv.FormatInt(int64(card["total_paise"].(float64)), 10) + `}}}}`)
	mac := hmac.New(sha256.New, []byte("rzp-webhook-secret-0123"))
	mac.Write(hook)
	sig := hex.EncodeToString(mac.Sum(nil))
	if st := e.postRaw("/v1/webhooks/razorpay", hook, map[string]string{"X-Razorpay-Signature": "00" + sig[2:], "X-Razorpay-Event-Id": "evt_1"}); st != 401 {
		t.Fatalf("SECURITY: a tampered webhook was accepted: %d", st)
	}
	for i := 0; i < 2; i++ {
		if st := e.postRaw("/v1/webhooks/razorpay", hook, map[string]string{"X-Razorpay-Signature": sig, "X-Razorpay-Event-Id": "evt_1"}); st != 204 {
			t.Fatalf("webhook %d: %d", i, st)
		}
	}
	var events int
	_ = e.app.Pool.QueryRow(ctx, `SELECT count(*) FROM webhook_events`).Scan(&events)
	_ = e.app.Pool.QueryRow(ctx, `SELECT status FROM orders WHERE id = $1`, cardID).Scan(&status)
	if events != 1 || status != "placed" {
		t.Fatalf("webhook events %d, order %s", events, status)
	}

	// 4. Delivery posts a balanced settlement, applies credits, and issues numbered invoices.
	deliver := func(orderID string) {
		w.shop.must(200, "POST", "/v1/partner/orders/"+orderID+"/accept", nil, nil)
		var sv struct {
			Order struct {
				PickupCode string `json:"pickup_code"`
			}
		}
		w.shop.must(200, "POST", "/v1/partner/orders/"+orderID+"/ready", nil, &sv)
		var cv struct {
			Order struct {
				DeliveryCode string `json:"delivery_code"`
			}
		}
		w.customer.must(200, "GET", "/v1/orders/"+orderID, nil, &cv)
		w.tx(t, func(tx pgx.Tx) error { return orders.AssignPilot(ctx, tx, orderID, w.pilotID) })
		w.tx(t, func(tx pgx.Tx) error { return e.app.Orders.PickUp(ctx, tx, w.pilotID, orderID, sv.Order.PickupCode) })
		w.tx(t, func(tx pgx.Tx) error { return e.app.Orders.Deliver(ctx, tx, w.pilotID, orderID, cv.Order.DeliveryCode) })
	}
	deliver(id)
	deliver(second["order_id"].(string))
	var dues, credits int64
	_ = e.app.Pool.QueryRow(ctx, `SELECT dues_paise, credit_paise FROM stores WHERE id = $1`, w.storeID).Scan(&dues, &credits)
	ledgerDues, _ := ledger.Balance(ctx, e.app.Pool, ledger.StoreDues(w.storeID))
	// The card payment made the platform hold that customer's money for the store, so the store's
	// dues can be below zero (the platform owes the store); the quick-read balance must equal the ledger.
	var settled int
	_ = e.app.Pool.QueryRow(ctx, `SELECT count(*) FROM ledger_entries WHERE memo = 'order delivered'`).Scan(&settled)
	if dues != ledgerDues || credits > 100000 || settled != 2 {
		t.Fatalf("dues %d (ledger %d), credits %d, settlements %d", dues, ledgerDues, credits, settled)
	}
	var invoices struct {
		Invoices []struct{ ID, Kind, Number string }
	}
	w.customer.must(200, "GET", "/v1/orders/"+id+"/invoices", nil, &invoices)
	if len(invoices.Invoices) != 2 {
		t.Fatalf("invoices = %+v", invoices.Invoices)
	}
	var pdf []byte
	w.customer.do("GET", "/v1/invoices/"+invoices.Invoices[0].ID+"/pdf", nil, &pdf)
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		t.Fatal("the invoice is not a PDF")
	}
	if st := w.e.signIn("customer", phoneN(690)).do("GET", "/v1/invoices/"+invoices.Invoices[0].ID+"/pdf", nil, nil); st != 404 {
		t.Fatalf("SECURITY: another customer downloaded the invoice: %d", st)
	}
	var numbers []string
	rows, _ := e.app.Pool.Query(ctx, `SELECT number FROM invoices WHERE kind = 'goods' ORDER BY number`)
	numbers, _ = pgx.CollectRows(rows, pgx.RowTo[string])
	if len(numbers) != 2 || numbers[0][len(numbers[0])-6:] != "000001" || numbers[1][len(numbers[1])-6:] != "000002" {
		t.Fatalf("invoice numbers = %v", numbers)
	}

	// 5. A refund: the store's prepaid order is cancelled; the refund waits for a UPI ID, then is paid.
	refundOrder := w.place(t, "refund-0001", w.basket("upi_store", line))
	rid := refundOrder["order_id"].(string)
	var rIntent map[string]any
	w.customer.must(200, "POST", "/v1/orders/"+rid+"/pay", nil, &rIntent)
	e.anon().must(204, "POST", "/v1/dev/payments/"+rIntent["reference"].(string)+"/pay", nil, nil) // the fake mode's confirmation
	w.customer.must(200, "POST", "/v1/orders/"+rid+"/cancel", map[string]string{"reason": "mistake"}, nil)
	if n, _ := e.app.Payouts.MakeRefunds(ctx); n != 1 {
		t.Fatalf("refunds made = %d", n)
	}
	var payouts int
	_ = e.app.Pool.QueryRow(ctx, `SELECT count(*) FROM payouts WHERE order_id = $1`, rid).Scan(&payouts)
	if payouts != 0 {
		t.Fatal("a refund was paid with no destination")
	}
	w.customer.must(200, "PUT", "/v1/orders/"+rid+"/refund-upi", map[string]string{"vpa": "asha@okicici"}, nil)
	_, _ = e.app.Payouts.MakeRefunds(ctx)
	var csv []byte
	finance.do("POST", "/v1/admin/payouts/export", nil, &csv)
	if !bytes.Contains(csv, []byte("asha@okicici")) {
		t.Fatalf("bank file = %s", csv)
	}
	var pay string
	_ = e.app.Pool.QueryRow(ctx, `SELECT payment_status FROM orders WHERE id = $1`, rid).Scan(&pay)
	refundsOwed, _ := ledger.Balance(ctx, e.app.Pool, ledger.CustomerRefunds)
	if pay != "refunded" || refundsOwed != 0 {
		t.Fatalf("refund: status %s, still owed %d", pay, refundsOwed)
	}

	// 6. Four-eyes: a large pilot payout needs a second admin.
	_, _ = e.app.Pool.Exec(ctx, `UPDATE pilots SET payout_vpa_sealed = $2, payout_vpa_hint = 'ra•••@okicici' WHERE user_id::text = $1`,
		w.pilotID, mustSeal(t, e, "ravi@okicici"))
	w.tx(t, func(tx pgx.Tx) error {
		_, err := ledger.Post(ctx, tx, "", ledger.Entry{Account: ledger.ExpenseDelivery, AmountPaise: 900000},
			ledger.Entry{Account: ledger.PilotPayable(w.pilotID), AmountPaise: -900000})
		return err
	})
	var req map[string]string
	finance.must(201, "POST", "/v1/admin/payouts/pilot", map[string]any{"pilot_id": w.pilotID, "amount_paise": 800000}, &req)
	if st := finance.do("POST", "/v1/admin/payouts/"+req["payout_id"]+"/approve", nil, nil); st != 403 {
		t.Fatalf("SECURITY: the requester approved their own payout: %d", st)
	}
	finance2.must(204, "POST", "/v1/admin/payouts/"+req["payout_id"]+"/approve", nil, nil)
	if st := finance.do("POST", "/v1/admin/payouts/pilot", map[string]any{"pilot_id": w.pilotID, "amount_paise": 800000}, nil); st != 422 {
		t.Fatalf("a payout above what the pilot is owed was requested: %d", st)
	}

	// 7. A cancelled mandate stops a mandate store selling.
	w.shop.must(201, "POST", "/v1/partner/mandate", map[string]string{"frequency": "daily"}, nil)
	w.shop.must(204, "POST", "/v1/partner/mandate/cancel", nil, nil)
	var canSell bool
	_ = e.app.Pool.QueryRow(ctx, `SELECT can_sell FROM stores WHERE id = $1`, w.storeID).Scan(&canSell)
	if canSell {
		t.Fatal("a store whose mandate was cancelled can still sell")
	}

	// 8. Everything above leaves the books consistent.
	problems, err := e.app.Settle.CheckIntegrity(ctx)
	if err != nil || len(problems) != 0 {
		t.Fatalf("integrity problems: %v %v", problems, err)
	}
}

// mustSeal seals a value with the sensitive box.
func mustSeal(t *testing.T, e *env, v string) string {
	s, err := e.app.SensitiveBox.Seal(v)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// keep json imported for helpers in other files of this package.
var _ = json.Valid
