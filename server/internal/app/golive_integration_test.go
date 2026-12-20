//go:build integration

// Go-live integration tests (Dec 2026 owner decisions): login codes and notifications by Telegram
// with no SMS, and the UPI app's own result instead of a typed UTR.
package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/dispatch"
	"hyperlocall/internal/integrations"
	"hyperlocall/internal/ledger"
	"hyperlocall/internal/notify"
	"hyperlocall/internal/settings"
	"hyperlocall/internal/telegram"
)

// fakeTelegram is a stand-in for api.telegram.org that records every sendMessage.
type fakeTelegram struct {
	mu   sync.Mutex
	sent []map[string]any
}

func (f *fakeTelegram) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	raw, _ := io.ReadAll(r.Body)
	_ = json.Unmarshal(raw, &body)
	if strings.HasSuffix(r.URL.Path, "/sendMessage") {
		f.mu.Lock()
		f.sent = append(f.sent, body)
		n := len(f.sent)
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": map[string]any{"message_id": n}})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": true})
}

// texts returns the texts sent to a chat.
func (f *fakeTelegram) texts(chat int64) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, m := range f.sent {
		if id, _ := m["chat_id"].(float64); int64(id) == chat {
			out = append(out, m["text"].(string))
		}
	}
	return out
}

// saveSettings saves console settings for a test and puts the old values back afterwards.
func saveSettings(t *testing.T, kv map[string]string) {
	t.Helper()
	ctx := context.Background()
	var changes, undo []settings.Change
	for k, v := range kv {
		changes = append(changes, settings.Change{Key: k, Value: v})
		undo = append(undo, settings.Change{Key: k, Clear: true})
	}
	if _, err := tApp.Settings.Save(ctx, tApp.Pool, changes, "integration test"); err != nil {
		t.Fatalf("save settings: %v", err)
	}
	tApp.Settings.Invalidate() // as the console does right after a save
	t.Cleanup(func() {
		if _, err := tApp.Settings.Save(ctx, tApp.Pool, undo, "integration test"); err != nil {
			t.Errorf("restore settings: %v", err)
		}
		tApp.Settings.Invalidate()
	})
}

var codeInText = regexp.MustCompile(`\b(\d{4,8})\b is your HyperLocall code`)

// TestTelegramSignInAndNotes: a new number gets a Telegram link and no code; sharing someone
// else's contact is refused; sharing your own links the phone and the code arrives; the code signs
// in; a linked number gets its code at once; notes reach the linked chat when push did not.
func TestTelegramSignInAndNotes(t *testing.T) {
	seedOnce(t)
	ctx := context.Background()
	api := &fakeTelegram{}
	srv := httptest.NewServer(api)
	defer srv.Close()
	tApp.Telegram.BaseURL = srv.URL
	defer func() { tApp.Telegram.BaseURL = "" }()
	saveSettings(t, map[string]string{"telegram.mode": telegram.ModePolling, "telegram.bot_token": "123456:TEST-token",
		"telegram.bot_username": "HyperLocallTestBot", "login.otp_channel": "telegram"})

	const phone, chat, tgUser = "+919876500001", int64(555001), int64(777001)
	exec(t, `DELETE FROM telegram_links WHERE phone = $1 OR telegram_user_id = $2`, phone, tgUser)
	send := func() map[string]any {
		t.Helper()
		a := do(t, call{method: "POST", path: "/v1/auth/otp/send", body: map[string]any{"phone": "98765 00001", "app": "customer", "platform": "android"}})
		if a.code != 200 {
			t.Fatalf("otp send: %d %s", a.code, a.raw)
		}
		return a.json(t)
	}

	// 1. Not linked: a link, no code, and no SMS (the SMS driver is fake here and must not be used).
	out := send()
	link, _ := out["telegram_link"].(string)
	if out["channel"] != "telegram" || !strings.HasPrefix(link, "https://t.me/HyperLocallTestBot?start=") {
		t.Fatalf("first send: %v", out)
	}
	if got := tApp.FakeSMS.Last(phone); got != "" {
		t.Fatalf("an SMS code went out (%q) although Telegram is the channel", got)
	}
	if n := len(api.texts(chat)); n != 0 {
		t.Fatalf("%d Telegram messages before linking", n)
	}
	u, _ := url.Parse(link)
	start := u.Query().Get("start")

	msg := func(text string, contact map[string]any) telegram.Update {
		m := map[string]any{"from": map[string]any{"id": tgUser}, "chat": map[string]any{"id": chat, "type": "private"}, "text": text}
		if contact != nil {
			m["contact"] = contact
		}
		raw, _ := json.Marshal(map[string]any{"update_id": 1, "message": m})
		var up telegram.Update
		if err := json.Unmarshal(raw, &up); err != nil {
			t.Fatal(err)
		}
		return up
	}

	// 2. The person opens the link: the bot offers "Share my number".
	tApp.Telegram.Handle(ctx, msg("/start "+start, nil))
	if texts := api.texts(chat); len(texts) != 1 || !strings.Contains(texts[0], "Share my number") {
		t.Fatalf("after /start: %v", texts)
	}

	// 3. A forwarded contact card (someone else's account) never links.
	tApp.Telegram.Handle(ctx, msg("", map[string]any{"phone_number": "919876500001", "user_id": 999999}))
	if n := scalar[int](t, `SELECT count(*) FROM telegram_links WHERE phone = $1`, phone); n != 0 {
		t.Fatal("someone else's contact card linked the phone")
	}

	// 4. Their own contact links the phone and the code arrives in the chat.
	tApp.Telegram.Handle(ctx, msg("", map[string]any{"phone_number": "919876500001", "user_id": tgUser}))
	if got := scalar[int64](t, `SELECT chat_id FROM telegram_links WHERE phone = $1`, phone); got != chat {
		t.Fatalf("linked chat %d, want %d", got, chat)
	}
	code := ""
	for _, text := range api.texts(chat) {
		if m := codeInText.FindStringSubmatch(text); m != nil {
			code = m[1]
		}
	}
	if code == "" {
		t.Fatalf("no code in the chat: %v", api.texts(chat))
	}

	// 5. The code signs in.
	v := do(t, call{method: "POST", path: "/v1/auth/otp/verify", body: map[string]any{"phone": phone, "app": "customer", "code": code}})
	if v.code != 200 {
		t.Fatalf("verify: %d %s", v.code, v.raw)
	}
	userID := scalar[string](t, `SELECT id::text FROM users WHERE phone = $1`, phone)

	// 6. Linked now: the next code goes straight to the chat, with the same answer shape.
	before := len(api.texts(chat))
	out = send()
	if out["channel"] != "telegram" || out["telegram_link"] == nil {
		t.Fatalf("linked send: %v", out)
	}
	if after := api.texts(chat); len(after) != before+1 || codeInText.FindStringSubmatch(after[len(after)-1]) == nil {
		t.Fatalf("linked send did not deliver a code: %v", after[before:])
	}

	// 7. A note reaches the chat when push reached nobody (push is off here).
	before = len(api.texts(chat))
	if err := tApp.Notify.Send(ctx, tApp.Pool, userID, "customer", notify.Note{Kind: "order.accepted", Title: "Order accepted", Body: "Test note",
		Priority: notify.PriorityHigh}); err != nil {
		t.Fatal(err)
	}
	// Run every ready job (earlier tests leave some), then the fallback without its wait.
	if _, err := tApp.Worker.RunReady(ctx, 10000); err != nil {
		t.Fatal(err)
	}
	exec(t, `UPDATE jobs SET run_at = now() WHERE kind = 'notify.fallback' AND status = 'queued'`)
	if _, err := tApp.Worker.RunReady(ctx, 10000); err != nil {
		t.Fatal(err)
	}
	if after := api.texts(chat); len(after) != before+1 || !strings.Contains(after[len(after)-1], "Order accepted") {
		t.Fatalf("note not on Telegram: %v", after[before:])
	}
	if n := scalar[int](t, `SELECT count(*) FROM message_log WHERE channel = 'telegram' AND status = 'sent'`); n < 1 {
		t.Fatal("the Telegram note was not logged")
	}

	// 8. /stop unlinks; the next request gets a link again and no code.
	tApp.Telegram.Handle(ctx, msg("/stop", nil))
	if n := scalar[int](t, `SELECT count(*) FROM telegram_links WHERE phone = $1`, phone); n != 0 {
		t.Fatal("/stop did not unlink")
	}
}

// TestTelegramWebhookSecret: the webhook refuses posts without Telegram's secret header.
func TestTelegramWebhookSecret(t *testing.T) {
	saveSettings(t, map[string]string{"telegram.mode": telegram.ModeWebhook, "telegram.bot_token": "123456:TEST-token",
		"telegram.bot_username": "HyperLocallTestBot", "telegram.webhook_secret": "it-webhook-secret-0123456789"})
	body := map[string]any{"update_id": 1}
	if a := do(t, call{method: "POST", path: "/v1/webhooks/telegram", body: body}); a.code != 403 {
		t.Fatalf("no secret: %d", a.code)
	}
	if a := do(t, call{method: "POST", path: "/v1/webhooks/telegram", body: body, headers: map[string]string{"X-Telegram-Bot-Api-Secret-Token": "wrong-secret-0123456789"}}); a.code != 403 {
		t.Fatalf("wrong secret: %d", a.code)
	}
	if a := do(t, call{method: "POST", path: "/v1/webhooks/telegram", body: body, headers: map[string]string{"X-Telegram-Bot-Api-Secret-Token": "it-webhook-secret-0123456789"}}); a.code != 200 {
		t.Fatalf("right secret: %d %s", a.code, a.raw)
	}
}

// TestUPIAppResult: the customer's UPI app answer is recorded without typing; failure leaves the
// payment open; success records the reference for the store and never marks the payment paid; an
// answer about another reference is ignored; a UTR another payment has is not stored; the store's
// "Amount received" moves the order on.
func TestUPIAppResult(t *testing.T) {
	seedOnce(t)
	exec(t, `INSERT INTO stock (offer_id, on_hand) VALUES ($1, 100) ON CONFLICT (offer_id) DO UPDATE SET on_hand = 100`, synthOffer)
	exec(t, `UPDATE stores SET upi_vpa = 'itstore@okaxis', upi_payee_name = 'IT Store' WHERE id = $1`, synthStore)
	topUp(t, ledger.StoreCredit(synthStore), 10000000)
	cust := token(t, auth.Principal{Kind: auth.KindCustomer, ID: synthUser})
	owner := token(t, auth.Principal{Kind: auth.KindPartner, ID: synthOwner, PartnerID: synthPartner, StoreID: synthStore, Role: "owner"})

	orderID, payID := placeUPIOrder(t, cust, "app1")
	ref := scalar[string](t, `SELECT reference FROM payments WHERE id = $1`, payID)
	post := func(body map[string]any) answer {
		t.Helper()
		return do(t, call{method: "POST", path: "/v1/orders/" + orderID + "/pay/upi-result", token: cust, body: body})
	}

	if a := post(map[string]any{"status": "paid"}); a.code != 400 {
		t.Fatalf("unknown status: %d %s", a.code, a.raw)
	}
	// Failure: recorded, the payment stays open for another try.
	if a := post(map[string]any{"status": "FAILURE", "txn_ref": ref, "txn_id": "AXI123"}); a.code != 200 {
		t.Fatalf("failure: %d %s", a.code, a.raw)
	}
	if st, res := scalar[string](t, `SELECT status FROM payments WHERE id = $1`, payID), scalar[string](t, `SELECT app_result FROM payments WHERE id = $1`, payID); st != "created" || res != "failure" {
		t.Fatalf("after failure: %s %s", st, res)
	}
	// An answer about another reference is not about this payment.
	if a := post(map[string]any{"status": "success", "txn_ref": "HLOTHERREF123", "utr": "111122223333"}); a.code != 200 {
		t.Fatalf("other ref: %d %s", a.code, a.raw)
	}
	if utr := scalar[*string](t, `SELECT claimed_utr FROM payments WHERE id = $1`, payID); utr != nil {
		t.Fatalf("a UTR from another reference was stored: %v", *utr)
	}
	// Success: claimed with the UPI app's reference, but not paid until the store checks.
	if a := post(map[string]any{"status": "success", "txn_ref": ref, "txn_id": "AXI124", "utr": "2222 3333 4444"}); a.code != 200 {
		t.Fatalf("success: %d %s", a.code, a.raw)
	}
	if st, utr := scalar[string](t, `SELECT status FROM payments WHERE id = $1`, payID), scalar[string](t, `SELECT claimed_utr FROM payments WHERE id = $1`, payID); st != "claimed" || utr != "222233334444" {
		t.Fatalf("after success: %s %s", st, utr)
	}
	if st := scalar[string](t, `SELECT status FROM orders WHERE id = $1`, orderID); st != "payment_pending" {
		t.Fatalf("the UPI app's answer moved the order to %s", st)
	}
	// The store sees the answer next to the amount.
	d := do(t, call{method: "GET", path: "/v1/partner/orders/" + orderID, token: owner})
	if d.code != 200 || !strings.Contains(string(d.raw), `"app_result":"success"`) || !strings.Contains(string(d.raw), `"app_txn_id":"AXI124"`) {
		t.Fatalf("store order detail: %d %s", d.code, d.raw)
	}

	// A second order cannot take the first order's UPI reference.
	second, secondPay := placeUPIOrder(t, cust, "app2")
	if a := do(t, call{method: "POST", path: "/v1/orders/" + second + "/pay/upi-result", token: cust,
		body: map[string]any{"status": "success", "utr": "222233334444"}}); a.code != 200 {
		t.Fatalf("second success: %d %s", a.code, a.raw)
	}
	if utr := scalar[*string](t, `SELECT claimed_utr FROM payments WHERE id = $1`, secondPay); utr != nil {
		t.Fatalf("a used UTR was stored again: %v", *utr)
	}

	// The store checks its bank app and confirms: the order moves on with the UPI app's reference.
	if a := do(t, call{method: "POST", path: "/v1/partner/payments/" + payID + "/received", token: owner}); a.code != 204 {
		t.Fatalf("store confirm: %d %s", a.code, a.raw)
	}
	if st, utr := scalar[string](t, `SELECT status FROM orders WHERE id = $1`, orderID), scalar[string](t, `SELECT utr FROM payments WHERE id = $1`, payID); st != "placed" || utr != "222233334444" {
		t.Fatalf("after store confirm: order %s, utr %q", st, utr)
	}
}

// TestEnvSettingSeeds: HL_SET_ variables seed console settings, refuse unknown keys and bad values,
// and read _FILE values from a file.
func TestEnvSettingSeeds(t *testing.T) {
	file := t.TempDir() + "/fcm.json"
	if err := os.WriteFile(file, []byte("{\"type\":\"service_account\"}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := settings.EnvSeeds([]string{"HL_SET_TELEGRAM__MODE=webhook", "HL_SET_PUSH__FCM_SERVICE_ACCOUNT_JSON_FILE=" + file, "PATH=x"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if got["telegram.mode"] != "webhook" || got["push.fcm_service_account_json"] != `{"type":"service_account"}` {
		t.Fatalf("seeds: %v", got)
	}
	if _, err := settings.EnvSeeds([]string{"HL_SET_TELEGRAM__MOOD=webhook"}, false); err == nil {
		t.Fatal("an unknown key was accepted")
	}
	if _, err := settings.EnvSeeds([]string{"HL_SET_TELEGRAM__MODE=fake"}, true); err == nil {
		t.Fatal("a test-only value was accepted in production")
	}
}

// TestUPINotReceived: a later failed try never hides an earlier "paid" answer; only owners and
// managers can say the money did not arrive; that clears the claim and tells the customer; a
// confirmed payment cannot be undone that way.
func TestUPINotReceived(t *testing.T) {
	seedOnce(t)
	exec(t, `INSERT INTO stock (offer_id, on_hand) VALUES ($1, 100) ON CONFLICT (offer_id) DO UPDATE SET on_hand = 100`, synthOffer)
	exec(t, `UPDATE stores SET upi_vpa = 'itstore@okaxis', upi_payee_name = 'IT Store' WHERE id = $1`, synthStore)
	topUp(t, ledger.StoreCredit(synthStore), 10000000)
	cust := token(t, auth.Principal{Kind: auth.KindCustomer, ID: synthUser})
	owner := token(t, auth.Principal{Kind: auth.KindPartner, ID: synthOwner, PartnerID: synthPartner, StoreID: synthStore, Role: "owner"})
	staff := token(t, auth.Principal{Kind: auth.KindPartner, ID: synthOwner, PartnerID: synthPartner, StoreID: synthStore, Role: "staff"})

	// The synthetic journey account is never notified; it counts as a real person for this test.
	exec(t, `UPDATE users SET is_synthetic = FALSE WHERE id::text = $1`, synthUser)
	t.Cleanup(func() { exec(t, `UPDATE users SET is_synthetic = TRUE WHERE id::text = $1`, synthUser) })
	orderID, payID := placeUPIOrder(t, cust, "nr1")
	ref := scalar[string](t, `SELECT reference FROM payments WHERE id = $1`, payID)
	utr := fmt.Sprintf("%012d", time.Now().UnixNano()%1_000_000_000_000)
	for _, body := range []map[string]any{
		{"status": "success", "txn_ref": ref, "txn_id": "OK1", "utr": utr},
		{"status": "failure", "txn_ref": ref, "txn_id": "BAD2"},
	} {
		if a := do(t, call{method: "POST", path: "/v1/orders/" + orderID + "/pay/upi-result", token: cust, body: body}); a.code != 200 {
			t.Fatalf("upi-result %v: %d %s", body["status"], a.code, a.raw)
		}
	}
	if res, txn := scalar[string](t, `SELECT app_result FROM payments WHERE id = $1`, payID), scalar[string](t, `SELECT app_txn_id FROM payments WHERE id = $1`, payID); res != "success" || txn != "OK1" {
		t.Fatalf("a later failure replaced the paid answer: %s %s", res, txn)
	}
	if a := do(t, call{method: "POST", path: "/v1/partner/payments/" + payID + "/not-received", token: staff}); a.code != 403 {
		t.Fatalf("staff may not decide money: %d %s", a.code, a.raw)
	}
	if a := do(t, call{method: "POST", path: "/v1/partner/payments/" + payID + "/not-received", token: owner}); a.code != 204 {
		t.Fatalf("not received: %d %s", a.code, a.raw)
	}
	if st, claimed := scalar[string](t, `SELECT status FROM payments WHERE id = $1`, payID), scalar[*string](t, `SELECT claimed_utr FROM payments WHERE id = $1`, payID); st != "created" || claimed != nil {
		t.Fatalf("after not received: %s %v", st, claimed)
	}
	if n := scalar[int64](t, `SELECT count(*) FROM notifications WHERE user_id::text = $1 AND kind = 'order.payment_not_received'`, synthUser); n == 0 {
		t.Fatal("the customer was not told")
	}
	if n := scalar[int64](t, `SELECT count(*) FROM payment_events WHERE payment_id = $1 AND kind = 'store_not_received'`, payID); n != 1 {
		t.Fatalf("store_not_received events: %d", n)
	}
	// Paid again and confirmed: "not received" can no longer undo it.
	if a := do(t, call{method: "POST", path: "/v1/partner/payments/" + payID + "/received", token: owner}); a.code != 204 {
		t.Fatalf("confirm: %d %s", a.code, a.raw)
	}
	if a := do(t, call{method: "POST", path: "/v1/partner/payments/" + payID + "/not-received", token: owner}); a.code != 409 {
		t.Fatalf("not received after confirm: %d %s", a.code, a.raw)
	}
}

// TestZohoFakePayment: with Zoho switched on (fake mode), checkout offers it beside direct UPI, the
// pay page opens from a signed link, and the return confirms the order with the platform holding the
// money for the store. Switched off, it is no longer offered.
func TestZohoFakePayment(t *testing.T) {
	seedOnce(t)
	exec(t, `INSERT INTO stock (offer_id, on_hand) VALUES ($1, 100) ON CONFLICT (offer_id) DO UPDATE SET on_hand = 100`, synthOffer)
	exec(t, `UPDATE stores SET upi_vpa = 'itstore@okaxis', upi_payee_name = 'IT Store' WHERE id = $1`, synthStore)
	topUp(t, ledger.StoreCredit(synthStore), 10000000)
	cust := token(t, auth.Principal{Kind: auth.KindCustomer, ID: synthUser})
	quote := map[string]any{"store_id": synthStore, "address_id": synthAddress, "items": []any{map[string]any{"offer_id": synthOffer, "qty": 1}}, "tier": "instant"}

	if q := do(t, call{method: "POST", path: "/v1/cart/quote", token: cust, body: quote}); q.code != 200 || strings.Contains(string(q.raw), `"zoho"`) {
		t.Fatalf("zoho offered while off: %d %s", q.code, q.raw)
	}
	saveSettings(t, map[string]string{"payments.zoho_mode": "fake"})
	quote["payment_method"] = "zoho"
	q := do(t, call{method: "POST", path: "/v1/cart/quote", token: cust, body: quote})
	if q.code != 200 || !strings.Contains(string(q.raw), `"zoho"`) {
		t.Fatalf("quote with zoho: %d %s", q.code, q.raw)
	}
	place := map[string]any{"client_order_id": fmt.Sprintf("it-zoho-%d", time.Now().UnixNano()), "expected_total_paise": q.json(t)["total_paise"]}
	for k, v := range quote {
		place[k] = v
	}
	pl := do(t, call{method: "POST", path: "/v1/orders", token: cust, body: place, headers: map[string]string{"Idempotency-Key": place["client_order_id"].(string)}})
	if pl.code != 201 && pl.code != 200 {
		t.Fatalf("place: %d %s", pl.code, pl.raw)
	}
	orderID := pl.json(t)["order_id"].(string)
	if st := scalar[string](t, `SELECT status FROM orders WHERE id = $1`, orderID); st != "payment_pending" {
		t.Fatalf("a Zoho order starts as %s", st)
	}
	in := do(t, call{method: "POST", path: "/v1/orders/" + orderID + "/pay", token: cust})
	link, _ := in.json(t)["checkout_url"].(string)
	if in.code != 200 || !strings.Contains(link, "/v1/pay/zoho/") {
		t.Fatalf("pay intent: %d %s", in.code, in.raw)
	}
	path := link[strings.Index(link, "/v1/pay/zoho/"):]
	page := do(t, call{method: "GET", path: path})
	if page.code != 200 || !strings.Contains(string(page.raw), "Test mode") || !strings.Contains(page.header.Get("Content-Security-Policy"), "zohocdn.com") {
		t.Fatalf("pay page: %d %s", page.code, page.raw)
	}
	ref := scalar[string](t, `SELECT reference FROM payments WHERE order_id = $1`, orderID)
	form := func(pid string) answer {
		donePath := strings.Replace(path, "?", "/done?", 1)
		req := httptest.NewRequest("POST", donePath, strings.NewReader("payment_id="+pid))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		tHandler.ServeHTTP(rec, req)
		return answer{code: rec.Code, header: rec.Header(), raw: rec.Body.Bytes()}
	}
	if a := form("fake-zoho-SOMEONEELSE"); a.code != 400 {
		t.Fatalf("another payment id: %d %s", a.code, a.raw)
	}
	if a := form("fake-zoho-" + ref); a.code != 200 || !strings.Contains(string(a.raw), "Payment received") {
		t.Fatalf("done: %d %s", a.code, a.raw)
	}
	if st, ps := scalar[string](t, `SELECT status FROM orders WHERE id = $1`, orderID), scalar[string](t, `SELECT status FROM payments WHERE order_id = $1`, orderID); st != "placed" || ps != "paid" {
		t.Fatalf("after Zoho: order %s, payment %s", st, ps)
	}
	if n := scalar[int64](t, `SELECT count(*) FROM ledger_entries WHERE order_id = $1 AND memo = 'card payment held for the store'`, orderID); n != 1 {
		t.Fatalf("store holding entries: %d", n)
	}
	// Opening the link again says it is paid; the return a second time changes nothing.
	if a := form("fake-zoho-" + ref); a.code != 200 {
		t.Fatalf("second done: %d %s", a.code, a.raw)
	}
	saveSettings(t, map[string]string{"payments.zoho_mode": "off"})
	if q := do(t, call{method: "POST", path: "/v1/cart/quote", token: cust, body: quote}); q.code != 422 {
		t.Fatalf("zoho quoted while off: %d %s", q.code, q.raw)
	}
}

// TestConnectionsSwitchboard: the console lists every outside service with its state and keys
// (secrets never shown), refuses turning Zoho on without its keys, and needs an admin.
func TestConnectionsSwitchboard(t *testing.T) {
	seedOnce(t)
	admin := adminToken(t)
	if a := do(t, call{method: "GET", path: "/v1/admin/connections"}); a.code != 401 {
		t.Fatalf("no sign-in: %d", a.code)
	}
	saveSettings(t, map[string]string{"telegram.mode": "polling", "telegram.bot_token": "123456:SECRET-TOKEN-VALUE", "telegram.bot_username": "hl_it_bot",
		"push.fcm_on": "true"})
	a := do(t, call{method: "GET", path: "/v1/admin/connections", token: admin})
	if a.code != 200 {
		t.Fatalf("list: %d %s", a.code, a.raw)
	}
	if strings.Contains(string(a.raw), "SECRET-TOKEN-VALUE") {
		t.Fatal("a secret was shown")
	}
	var out struct {
		Services []struct {
			Key, State string
			Missing    []string
		} `json:"services"`
	}
	_ = json.Unmarshal(a.raw, &out)
	states := map[string]string{}
	for _, s := range out.Services {
		states[s.Key] = s.State
		if s.Key == "push" && len(s.Missing) == 0 {
			t.Fatal("push without the service account shows nothing missing")
		}
	}
	for _, k := range []string{"telegram", "whatsapp", "zoho", "address_search", "osrm", "push", "integrity", "upi", "domain", "map_file", "razorpay"} {
		if states[k] == "" {
			t.Errorf("%s missing from the switchboard", k)
		}
	}
	if states["telegram"] != "ready" || states["push"] != "needs_keys" || states["zoho"] != "off" {
		t.Fatalf("states: %v", states)
	}
	// Zoho cannot be switched on without its keys.
	put := do(t, call{method: "PUT", path: "/v1/admin/platform-settings", token: admin, body: map[string]any{"values": map[string]string{"payments.zoho_mode": "sandbox"}}})
	if put.code != 422 || !strings.Contains(string(put.raw), "Zoho") {
		t.Fatalf("zoho on without keys: %d %s", put.code, put.raw)
	}
	// Test runs (fake Zoho needs no call) and is remembered.
	saveSettings(t, map[string]string{"payments.zoho_mode": "fake"})
	if r := do(t, call{method: "POST", path: "/v1/admin/connections/zoho/test", token: admin}); r.code != 200 || !strings.Contains(string(r.raw), `"ok":true`) {
		t.Fatalf("zoho test: %d %s", r.code, r.raw)
	}
	if r := do(t, call{method: "POST", path: "/v1/admin/connections/domain/test", token: admin}); r.code != 404 {
		t.Fatalf("domain has no test: %d", r.code)
	}
}

// roundTrip sends every outside call to one handler (a fake Zoho), whatever the address.
type roundTrip struct{ h http.Handler }

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) {
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	return w.Result(), nil
}

// TestZohoConnectSignIn: Connect gives Zoho's sign-in link (sandbox soid, our return address);
// Zoho's answer with the state saves the refresh token sealed and switches Zoho on; the state works
// once; a made-up state, or Zoho's "denied", saves nothing.
func TestZohoConnectSignIn(t *testing.T) {
	seedOnce(t)
	admin := adminToken(t)
	ctx := context.Background()
	const ret = "https://api.example.in/v1/connections/zoho/callback"
	var gotRedirect string
	fake := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/oauth/v2/token" || r.PostForm.Get("client_secret") != "zoho-cs-test-secret" || r.PostForm.Get("code") != "1000.good" {
			_, _ = w.Write([]byte(`{"error":"invalid_code"}`))
			return
		}
		gotRedirect = r.PostForm.Get("redirect_uri")
		_, _ = w.Write([]byte(`{"access_token":"a1","refresh_token":"rt-from-signin","expires_in":3600}`))
	})
	saveSettings(t, map[string]string{"payments.zoho_account_id": "6000123", "payments.zoho_api_key": "zk-test-api-key", "payments.zoho_client_id": "1000.TESTCLIENT",
		"payments.zoho_client_secret": "zoho-cs-test-secret", "payments.zoho_webhook_key": "whk-test-signing-key"})
	t.Cleanup(func() { // the sign-in saved these two itself
		_, _ = tApp.Settings.Save(ctx, tApp.Pool, []settings.Change{{Key: "payments.zoho_mode", Clear: true}, {Key: "payments.zoho_refresh_token", Clear: true}}, "integration test")
		tApp.Settings.Invalidate()
	})
	mux := http.NewServeMux()
	(&integrations.Board{Pool: tApp.Pool, Settings: tApp.Settings, Tokens: tApp.Tokens, Telegram: tApp.Telegram, Zoho: tApp.Payments.Zoho,
		Maps: tApp.Maps, PublicBaseURL: "https://api.example.in", Client: &http.Client{Transport: roundTrip{fake}}}).Routes(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	send := func(method, path, token string) (int, string) {
		req, _ := http.NewRequest(method, srv.URL+path, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	if code, _ := send("POST", "/v1/admin/connections/zoho/start", ""); code != 401 {
		t.Fatalf("start without sign-in: %d", code)
	}
	code, body := send("POST", "/v1/admin/connections/zoho/start", admin)
	if code != 200 {
		t.Fatalf("start: %d %s", code, body)
	}
	var raw struct {
		URL string `json:"url"`
	}
	_ = json.Unmarshal([]byte(body), &raw)
	link, err := url.Parse(raw.URL)
	if err != nil || link.Query().Get("soid") != "zohopaysandbox.6000123" || link.Query().Get("redirect_uri") != ret || link.Query().Get("state") == "" {
		t.Fatalf("sign-in link: %s", raw.URL)
	}
	state := link.Query().Get("state")
	if code, body := send("GET", "/v1/connections/zoho/callback?state=made-up&code=1000.good", ""); code != 400 || strings.Contains(body, ">Connected<") {
		t.Fatalf("made-up state: %d", code)
	}
	if tApp.Settings.Secret("payments.zoho_refresh_token") != "" {
		t.Fatal("a made-up state saved a token")
	}
	code, body = send("GET", "/v1/connections/zoho/callback?state="+state+"&code=1000.good", "")
	if code != 200 || !strings.Contains(body, ">Connected<") || !strings.Contains(body, "switched on") {
		t.Fatalf("callback: %d %s", code, body)
	}
	if gotRedirect != ret {
		t.Fatalf("code exchanged with redirect_uri %q", gotRedirect)
	}
	tApp.Settings.Invalidate()
	if tApp.Settings.Secret("payments.zoho_refresh_token") != "rt-from-signin" || tApp.Settings.Text("payments.zoho_mode") != "sandbox" {
		t.Fatalf("after sign-in: mode %q", tApp.Settings.Text("payments.zoho_mode"))
	}
	var stored string
	_ = tApp.Pool.QueryRow(ctx, `SELECT coalesce(value::text,'') FROM platform_settings WHERE key='payments.zoho_refresh_token'`).Scan(&stored)
	if strings.Contains(stored, "rt-from-signin") {
		t.Fatal("refresh token stored in the clear")
	}
	var audited int
	_ = tApp.Pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action IN ('zoho_connect','zoho_switch_on')`).Scan(&audited)
	if audited < 2 {
		t.Fatalf("audit rows: %d", audited)
	}
	if code, _ := send("GET", "/v1/connections/zoho/callback?state="+state+"&code=1000.good", ""); code != 400 {
		t.Fatalf("state used twice: %d", code)
	}
	// Zoho's "denied" answer saves nothing and says so.
	_, body = send("POST", "/v1/admin/connections/zoho/start", admin)
	_ = json.Unmarshal([]byte(body), &raw)
	link, _ = url.Parse(raw.URL)
	if _, body := send("GET", "/v1/connections/zoho/callback?state="+link.Query().Get("state")+"&error=access_denied", ""); !strings.Contains(body, "Not connected") {
		t.Fatalf("denied: %s", body)
	}
}

// TestLatePayments: money that reached someone is never lost when the clock runs out.
//   - A UPI payment the customer's UPI app reported as paid is not cancelled at the normal payment
//     time: the shop has orders.payment_claim_minutes to check it, and can then accept it.
//   - Past that, the order is cancelled; if the shop later says the money did arrive, the shop owes
//     it back (a store refund), and the order does not go ahead.
//   - A UPI payment with no answer from the UPI app is cancelled at the normal time, as before.
//   - An online (Zoho) payment that lands after its order was cancelled is recorded and refunded
//     through Zoho by the platform (which holds that money), never charged to the shop.
func TestLatePayments(t *testing.T) {
	seedOnce(t)
	ctx := context.Background()
	exec(t, `INSERT INTO stock (offer_id, on_hand) VALUES ($1, 100) ON CONFLICT (offer_id) DO UPDATE SET on_hand = 100`, synthOffer)
	exec(t, `UPDATE stores SET upi_vpa = 'itstore@okaxis', upi_payee_name = 'IT Store' WHERE id = $1`, synthStore)
	topUp(t, ledger.StoreCredit(synthStore), 10000000)
	cust := token(t, auth.Principal{Kind: auth.KindCustomer, ID: synthUser})
	owner := token(t, auth.Principal{Kind: auth.KindPartner, ID: synthOwner, PartnerID: synthPartner, StoreID: synthStore, Role: "owner"})
	paidByApp := func(orderID, payID string) {
		t.Helper()
		ref := scalar[string](t, `SELECT reference FROM payments WHERE id = $1`, payID)
		utr := fmt.Sprintf("%012d", time.Now().UnixNano()%1_000_000_000_000)
		if a := do(t, call{method: "POST", path: "/v1/orders/" + orderID + "/pay/upi-result", token: cust,
			body: map[string]any{"status": "success", "txn_ref": ref, "txn_id": "T" + payID[:8], "utr": utr}}); a.code != 200 {
			t.Fatalf("upi-result: %d %s", a.code, a.raw)
		}
	}
	age := func(orderID string, minutes int) {
		exec(t, `UPDATE orders SET created_at = now() - make_interval(mins => $2::int) WHERE id = $1`, orderID, minutes)
	}
	status := func(orderID string) (string, string) {
		return scalar[string](t, `SELECT status FROM orders WHERE id = $1`, orderID), scalar[string](t, `SELECT payment_status FROM orders WHERE id = $1`, orderID)
	}

	// 1. Paid in the UPI app, shop slow: still waiting after the normal 15 minutes, then accepted.
	slow, slowPay := placeUPIOrder(t, cust, "late1")
	paidByApp(slow, slowPay)
	age(slow, 20)
	if _, err := tApp.Orders.ExpireUnpaid(ctx); err != nil {
		t.Fatal(err)
	}
	if st, _ := status(slow); st != "payment_pending" {
		t.Fatalf("an order the UPI app said was paid was cancelled after 20 minutes: %s", st)
	}
	if a := do(t, call{method: "POST", path: "/v1/partner/payments/" + slowPay + "/received", token: owner}); a.code != 204 {
		t.Fatalf("shop confirms late: %d %s", a.code, a.raw)
	}
	if a := do(t, call{method: "POST", path: "/v1/partner/orders/" + slow + "/accept", token: owner}); a.code != 200 && a.code != 204 {
		t.Fatalf("accept after a late confirm: %d %s", a.code, a.raw)
	}

	// 2. Paid in the UPI app, shop never checks: cancelled after the claim window; a confirm after
	// that makes the shop owe the money back.
	never, neverPay := placeUPIOrder(t, cust, "late2")
	paidByApp(never, neverPay)
	age(never, int(tApp.Settings.Int("orders.payment_claim_minutes"))+5)
	if _, err := tApp.Orders.ExpireUnpaid(ctx); err != nil {
		t.Fatal(err)
	}
	if st, _ := status(never); st != "cancelled" {
		t.Fatalf("past the claim window: %s", st)
	}
	if a := do(t, call{method: "POST", path: "/v1/partner/payments/" + neverPay + "/received", token: owner}); a.code != 204 {
		t.Fatalf("shop confirms after the cancel: %d %s", a.code, a.raw)
	}
	if st, ps := status(never); st != "cancelled" || (ps != "refund_due" && ps != "refunded") {
		t.Fatalf("after a confirm on a cancelled order: %s %s", st, ps)
	}
	total := scalar[int64](t, `SELECT total_paise FROM orders WHERE id = $1`, never)
	if owed := scalar[int64](t, `SELECT coalesce(sum(amount_paise), 0) FROM store_refunds WHERE order_id = $1 AND status = 'owed'`, never); owed != total {
		t.Fatalf("store refund owed %d, want %d", owed, total)
	}

	// 3. No answer from the UPI app: cancelled at the normal time.
	quiet, _ := placeUPIOrder(t, cust, "late3")
	age(quiet, 20)
	if _, err := tApp.Orders.ExpireUnpaid(ctx); err != nil {
		t.Fatal(err)
	}
	if st, _ := status(quiet); st != "cancelled" {
		t.Fatalf("an unpaid order was kept: %s", st)
	}

	// 4. Zoho money after the cancel: recorded, refunded through Zoho, not charged to the shop.
	saveSettings(t, map[string]string{"payments.zoho_mode": "fake"})
	quote := map[string]any{"store_id": synthStore, "address_id": synthAddress, "items": []any{map[string]any{"offer_id": synthOffer, "qty": 1}},
		"tier": "instant", "payment_method": "zoho"}
	q := do(t, call{method: "POST", path: "/v1/cart/quote", token: cust, body: quote})
	place := map[string]any{"client_order_id": fmt.Sprintf("it-latez-%d", time.Now().UnixNano()), "expected_total_paise": q.json(t)["total_paise"]}
	for k, v := range quote {
		place[k] = v
	}
	pl := do(t, call{method: "POST", path: "/v1/orders", token: cust, body: place, headers: map[string]string{"Idempotency-Key": place["client_order_id"].(string)}})
	if pl.code != 201 && pl.code != 200 {
		t.Fatalf("place zoho: %d %s", pl.code, pl.raw)
	}
	zOrder := pl.json(t)["order_id"].(string)
	in := do(t, call{method: "POST", path: "/v1/orders/" + zOrder + "/pay", token: cust})
	link, _ := in.json(t)["checkout_url"].(string)
	path := link[strings.Index(link, "/v1/pay/zoho/"):]
	age(zOrder, 20)
	if _, err := tApp.Orders.ExpireUnpaid(ctx); err != nil {
		t.Fatal(err)
	}
	if st, _ := status(zOrder); st != "cancelled" {
		t.Fatalf("unpaid zoho order: %s", st)
	}
	zRef := scalar[string](t, `SELECT reference FROM payments WHERE order_id = $1`, zOrder)
	req := httptest.NewRequest("POST", strings.Replace(path, "?", "/done?", 1), strings.NewReader("payment_id=fake-zoho-"+zRef))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	tHandler.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "refund") {
		t.Fatalf("zoho done after the cancel: %d %s", rec.Code, rec.Body.String())
	}
	if ps := scalar[string](t, `SELECT status FROM payments WHERE order_id = $1`, zOrder); ps != "paid" {
		t.Fatalf("late zoho payment not recorded: %s", ps)
	}
	if _, err := tApp.Payouts.MakeRefunds(ctx); err != nil {
		t.Fatal(err)
	}
	if n := scalar[int64](t, `SELECT count(*) FROM store_refunds WHERE order_id = $1`, zOrder); n != 0 {
		t.Fatal("the shop was asked to refund money the platform holds")
	}
	zTotal := scalar[int64](t, `SELECT total_paise FROM orders WHERE id = $1`, zOrder)
	if got := scalar[int64](t, `SELECT coalesce(sum(amount_paise), 0) FROM card_refunds WHERE order_id = $1 AND provider = 'zoho'`, zOrder); got != zTotal {
		t.Fatalf("zoho refund %d, want %d", got, zTotal)
	}
	if ps := scalar[string](t, `SELECT payment_status FROM orders WHERE id = $1`, zOrder); ps != "refunded" {
		t.Fatalf("after the zoho refund: %s", ps)
	}
	// The platform's books for this order net to zero: money in, money back.
	if bank := scalar[int64](t, `SELECT coalesce(sum(amount_paise), 0) FROM ledger_entries WHERE order_id = $1 AND account = 'platform:bank'`, zOrder); bank != 0 {
		t.Fatalf("bank for the refunded zoho order: %d", bank)
	}
}

// TestChargesGoToTheRightPerson: cancellation and refusal charges never become HyperLocall's money
// with direct pay, and AutoPay is refused while no provider can really debit.
//   - Refused at the door, prepaid: the shop keeps the door charge from the refund and owes it to the
//     pilot; nothing goes on the customer's next bill.
//   - Refused at the door, unpaid: the customer owes the door charge to the pilot directly.
//   - Packing charge, unpaid: the order cancels free (no charge on the next bill).
//   - Packing charge, prepaid: the shop keeps it from the refund.
//   - AutoPay with the bank provider (not built yet): shown as unavailable, and setting it up is refused.
func TestChargesGoToTheRightPerson(t *testing.T) {
	seedOnce(t)
	ctx := context.Background()
	exec(t, `INSERT INTO stock (offer_id, on_hand) VALUES ($1, 100) ON CONFLICT (offer_id) DO UPDATE SET on_hand = 100`, synthOffer)
	exec(t, `UPDATE stores SET upi_vpa = 'itstore@okaxis', upi_payee_name = 'IT Store' WHERE id = $1`, synthStore)
	topUp(t, ledger.StoreCredit(synthStore), 10000000)
	exec(t, `INSERT INTO users (id, phone, name) VALUES ($1, '+916000000077', 'Integration pilot') ON CONFLICT DO NOTHING`, testPilot)
	exec(t, `INSERT INTO pilots (user_id, name, onboarding, status) VALUES ($1, 'Integration pilot', 'approved', 'online')
		ON CONFLICT (user_id) DO UPDATE SET onboarding = 'approved', status = 'online'`, testPilot)
	// Its own customer: refusing at the door flags the customer and leaves dues (append-only), which
	// must not change what the shared synthetic customer can do in other tests.
	const chargeUser, chargeAddr = "5eed0000-0000-4000-8000-0000000000c1", "5eed0000-0000-4000-8000-0000000000c2"
	exec(t, `INSERT INTO users (id, phone, name, is_synthetic) VALUES ($1, '+916000000088', 'Charges customer', TRUE) ON CONFLICT DO NOTHING`, chargeUser)
	exec(t, `INSERT INTO addresses (id, user_id, label, line1, location, plus_code, pin_confirmed, confidence, state_code, is_default)
		SELECT $1, $2, label, line1, location, plus_code, pin_confirmed, confidence, state_code, TRUE FROM addresses WHERE id = $3
		ON CONFLICT (id) DO NOTHING`, chargeAddr, chargeUser, synthAddress)
	cust := token(t, auth.Principal{Kind: auth.KindCustomer, ID: chargeUser})
	owner := token(t, auth.Principal{Kind: auth.KindPartner, ID: synthOwner, PartnerID: synthPartner, StoreID: synthStore, Role: "owner"})
	saveSettings(t, map[string]string{"cancel.door_charge_on": "true", "cancel.door_store_paise": "1000", "cancel.door_platform_paise": "500",
		"cancel.packing_charge_on": "true", "cancel.packing_charge_paise": "1500", "cancel.one_free_per_customer": "false"})
	place := func(tag, method string) string {
		t.Helper()
		quote := map[string]any{"store_id": synthStore, "address_id": chargeAddr, "items": []any{map[string]any{"offer_id": synthOffer, "qty": 1}},
			"tier": "instant", "payment_method": method}
		q := do(t, call{method: "POST", path: "/v1/cart/quote", token: cust, body: quote})
		if q.code != 200 {
			t.Fatalf("quote: %d %s", q.code, q.raw)
		}
		body := map[string]any{"client_order_id": fmt.Sprintf("it-%s-%d", tag, time.Now().UnixNano()), "expected_total_paise": q.json(t)["total_paise"]}
		for k, v := range quote {
			body[k] = v
		}
		pl := do(t, call{method: "POST", path: "/v1/orders", token: cust, body: body, headers: map[string]string{"Idempotency-Key": body["client_order_id"].(string)}})
		if pl.code != 201 && pl.code != 200 {
			t.Fatalf("place: %d %s", pl.code, pl.raw)
		}
		return pl.json(t)["order_id"].(string)
	}
	paid := func(tag string) string {
		t.Helper()
		orderID := place(tag, "upi_store")
		if in := do(t, call{method: "POST", path: "/v1/orders/" + orderID + "/pay", token: cust}); in.code != 200 {
			t.Fatalf("pay intent: %d %s", in.code, in.raw)
		}
		payID := scalar[string](t, `SELECT id::text FROM payments WHERE order_id = $1`, orderID)
		ref := scalar[string](t, `SELECT reference FROM payments WHERE id = $1`, payID)
		utr := fmt.Sprintf("%012d", time.Now().UnixNano()%1_000_000_000_000)
		if a := do(t, call{method: "POST", path: "/v1/orders/" + orderID + "/pay/upi-result", token: cust,
			body: map[string]any{"status": "success", "txn_ref": ref, "txn_id": "T" + payID[:8], "utr": utr}}); a.code != 200 {
			t.Fatalf("upi-result: %d %s", a.code, a.raw)
		}
		if a := do(t, call{method: "POST", path: "/v1/partner/payments/" + payID + "/received", token: owner}); a.code != 204 {
			t.Fatalf("shop confirms: %d %s", a.code, a.raw)
		}
		return orderID
	}
	unpaid := func(tag string) string { return place(tag, "upi_at_door") }
	accept := func(orderID string) {
		t.Helper()
		if a := do(t, call{method: "POST", path: "/v1/partner/orders/" + orderID + "/accept", token: owner}); a.code >= 300 {
			t.Fatalf("accept: %d %s", a.code, a.raw)
		}
	}
	nextBill := func(orderID string) int64 {
		return scalar[int64](t, `SELECT coalesce(sum(amount_paise), 0) FROM customer_dues WHERE order_id = $1`, orderID)
	}

	// Packing charge first, while the customer may still pay at the door.
	// 1. Unpaid, accepted, cancelled by the customer: free, nothing on the next bill.
	pu := unpaid("pack-unpaid")
	accept(pu)
	if a := do(t, call{method: "GET", path: "/v1/orders/" + pu + "/cancel", token: cust}); a.code != 200 || a.json(t)["terms"].(map[string]any)["charge_paise"] != float64(0) {
		t.Fatalf("unpaid packing preview: %d %s", a.code, a.raw)
	}
	if a := do(t, call{method: "POST", path: "/v1/orders/" + pu + "/cancel", token: cust, body: map[string]any{"reason": "changed my mind"}}); a.code != 200 {
		t.Fatalf("cancel unpaid: %d %s", a.code, a.raw)
	}
	if got := nextBill(pu); got != 0 {
		t.Fatalf("an unpaid packing charge went on the customer's next bill (HyperLocall's money): %d", got)
	}
	// 2. Prepaid, accepted, cancelled: the shop keeps the charge from its refund.
	pp := paid("pack-paid")
	accept(pp)
	if a := do(t, call{method: "POST", path: "/v1/orders/" + pp + "/cancel", token: cust, body: map[string]any{"reason": "changed my mind"}}); a.code != 200 {
		t.Fatalf("cancel prepaid: %d %s", a.code, a.raw)
	}
	ppPaid := scalar[int64](t, `SELECT paid_paise FROM orders WHERE id = $1`, pp)
	if got := scalar[int64](t, `SELECT coalesce(sum(amount_paise), 0) FROM store_refunds WHERE order_id = $1`, pp); got != ppPaid-1500 {
		t.Fatalf("prepaid packing: shop refunds %d, want %d", got, ppPaid-1500)
	}

	// Refused at the door: the order is out with the pilot.
	outForDelivery := func(orderID string) {
		exec(t, `UPDATE orders SET status = 'arriving', pilot_id = $2 WHERE id = $1`, orderID, testPilot)
	}
	refuse := func(orderID string) {
		t.Helper()
		if err := db.WithTx(ctx, tApp.Pool, func(tx pgx.Tx) error { return tApp.Orders.RefuseAtDoor(ctx, tx, testPilot, orderID) }); err != nil {
			t.Fatalf("refuse: %v", err)
		}
	}
	due := func(orderID string) (payer string, amount int64) {
		t.Helper()
		var n int
		_ = tApp.Pool.QueryRow(ctx, `SELECT count(*) FROM pilot_direct_dues WHERE order_id = $1 AND reason = 'refused_at_door'`, orderID).Scan(&n)
		if n != 1 {
			t.Fatalf("%d door-charge dues for the pilot, want 1", n)
		}
		_ = tApp.Pool.QueryRow(ctx, `SELECT payer_kind, amount_paise FROM pilot_direct_dues WHERE order_id = $1 AND reason = 'refused_at_door'`, orderID).Scan(&payer, &amount)
		return payer, amount
	}
	// 3. Prepaid: refund = paid − charge, the charge split by work: the shop pays the pilot the
	// delivery fee plus the trip back, keeps its own ₹10, and HyperLocall's ₹5 goes on its dues.
	tripBack := tApp.Settings.Int("pilots.trip_back_pay_paise")
	rp := paid("door-paid")
	accept(rp)
	outForDelivery(rp)
	refuse(rp)
	charge := scalar[int64](t, `SELECT cancel_charge_paise FROM orders WHERE id = $1`, rp)
	pilotPart := charge - 1000 - 500
	if pilotPart < tripBack {
		t.Fatalf("door charge %d: the pilot's part %d is less than the trip back %d", charge, pilotPart, tripBack)
	}
	if payer, amount := due(rp); payer != "store" || amount != pilotPart {
		t.Fatalf("prepaid refusal: pilot due %s %d, want store %d", payer, amount, pilotPart)
	}
	if got := scalar[int64](t, `SELECT coalesce(sum(amount_paise), 0) FROM ledger_entries WHERE order_id = $1 AND account = $2`, rp, ledger.RevenueCancel); got != -500 {
		t.Fatalf("HyperLocall's part of the door charge: %d, want -500", got)
	}
	// The goods back at the store: no separate trip back (the door charge paid it).
	exec(t, `UPDATE orders SET status = 'returned_to_store' WHERE id = $1`, rp)
	if err := db.WithTx(ctx, tApp.Pool, func(tx pgx.Tx) error { return tApp.Dispatch.BackAtStore(ctx, tx, rp) }); err != nil {
		t.Fatalf("back at store: %v", err)
	}
	if n := scalar[int64](t, `SELECT count(*) FROM pilot_direct_dues WHERE order_id = $1 AND reason = 'trip_back'`, rp); n != 0 {
		t.Fatal("the shop was charged the trip back twice")
	}
	if got := nextBill(rp); got != 0 {
		t.Fatalf("prepaid refusal put %d on the customer's next bill", got)
	}
	if _, err := tApp.Payouts.MakeRefunds(ctx); err != nil {
		t.Fatal(err)
	}
	rpPaid := scalar[int64](t, `SELECT paid_paise FROM orders WHERE id = $1`, rp)
	if got := scalar[int64](t, `SELECT coalesce(sum(amount_paise), 0) FROM store_refunds WHERE order_id = $1`, rp); got != rpPaid-charge {
		t.Fatalf("prepaid refusal: shop refunds %d, want %d", got, rpPaid-charge)
	}
	// 4. Unpaid: the customer owes the pilot; nothing goes on the next bill.
	exec(t, `DELETE FROM customer_flags WHERE user_id = $1`, chargeUser) // support clears the refusal flag
	exec(t, `UPDATE pilot_direct_dues SET status = 'received', closed_at = now() WHERE user_id = $1 AND status = 'owed'`, chargeUser)
	ru := unpaid("door-unpaid")
	accept(ru)
	outForDelivery(ru)
	refuse(ru)
	// The shop's part is dropped (it holds nothing); the customer pays the pilot directly and only
	// HyperLocall's own ₹5 goes on the next bill.
	if payer, amount := due(ru); payer != "customer" || amount != scalar[int64](t, `SELECT cancel_charge_paise FROM orders WHERE id = $1`, ru)-500 {
		t.Fatalf("unpaid refusal: pilot due %s %d", payer, amount)
	}
	if got := nextBill(ru); got != 500 {
		t.Fatalf("unpaid refusal: next bill %d, want HyperLocall's 500", got)
	}

	// 5. AutoPay with the bank provider, which is not built: unavailable and refused.
	saveSettings(t, map[string]string{"mandates.provider": "bank"})
	exec(t, `DELETE FROM mandates WHERE store_id = $1`, synthStore)
	if a := do(t, call{method: "GET", path: "/v1/partner/mandate", token: owner}); a.code != 200 || a.json(t)["available"] != false {
		t.Fatalf("mandate read: %d %s", a.code, a.raw)
	}
	if a := do(t, call{method: "POST", path: "/v1/partner/mandate", token: owner, body: map[string]any{"frequency": "weekly"}}); a.errCode() != "autopay_unavailable" {
		t.Fatalf("AutoPay set up without a provider: %d %s", a.code, a.raw)
	}
	if mode := scalar[string](t, `SELECT settlement_mode FROM stores WHERE id = $1`, synthStore); mode == "mandate" {
		t.Fatal("the store was switched to AutoPay")
	}
}

// TestFreeDeliveryWhoPays: free delivery is paid by whoever turned it on, and a coupon the shop pays
// works only where the shop's owner joined it.
//   - The shop's own free delivery (owner's code needed): no delivery fee for the customer, the shop
//     pays the pilot at pickup.
//   - HyperLocall's free delivery (admin setting): HyperLocall owes the pilot the fee at delivery,
//     paid in the pilot payout.
//   - An admin coupon with the shop paying is refused until the shop's owner joins it.
func TestFreeDeliveryWhoPays(t *testing.T) {
	seedOnce(t)
	ctx := context.Background()
	exec(t, `INSERT INTO stock (offer_id, on_hand) VALUES ($1, 100) ON CONFLICT (offer_id) DO UPDATE SET on_hand = 100`, synthOffer)
	topUp(t, ledger.StoreCredit(synthStore), 10000000)
	exec(t, `INSERT INTO users (id, phone, name) VALUES ($1, '+916000000077', 'Integration pilot') ON CONFLICT DO NOTHING`, testPilot)
	exec(t, `INSERT INTO pilots (user_id, name, onboarding, status) VALUES ($1, 'Integration pilot', 'approved', 'online')
		ON CONFLICT (user_id) DO UPDATE SET onboarding = 'approved', status = 'online'`, testPilot)
	const freeUser, freeAddr = "5eed0000-0000-4000-8000-0000000000d1", "5eed0000-0000-4000-8000-0000000000d2"
	exec(t, `INSERT INTO users (id, phone, name, is_synthetic) VALUES ($1, '+916000000066', 'Free delivery customer', TRUE) ON CONFLICT DO NOTHING`, freeUser)
	exec(t, `INSERT INTO addresses (id, user_id, label, line1, location, plus_code, pin_confirmed, confidence, state_code, is_default)
		SELECT $1, $2, label, line1, location, plus_code, pin_confirmed, confidence, state_code, TRUE FROM addresses WHERE id = $3
		ON CONFLICT (id) DO NOTHING`, freeAddr, freeUser, synthAddress)
	cust := token(t, auth.Principal{Kind: auth.KindCustomer, ID: freeUser})
	owner := token(t, auth.Principal{Kind: auth.KindPartner, ID: synthOwner, PartnerID: synthPartner, StoreID: synthStore, Role: "owner"})
	t.Cleanup(func() { exec(t, `UPDATE stores SET free_delivery_above_paise = 0 WHERE id = $1`, synthStore) })

	consent := func(action, subject string) string {
		t.Helper()
		phone := scalar[string](t, `SELECT phone FROM users WHERE id = $1`, synthOwner)
		if a := do(t, call{method: "POST", path: "/v1/partner/consents/otp", token: owner, body: map[string]any{"action": action, "subject_id": subject}}); a.code >= 300 {
			t.Fatalf("consent otp: %d %s", a.code, a.raw)
		}
		v := do(t, call{method: "POST", path: "/v1/partner/consents/verify", token: owner,
			body: map[string]any{"action": action, "subject_id": subject, "code": tApp.FakeSMS.Last(phone)}})
		if v.code >= 300 {
			t.Fatalf("consent verify: %d %s", v.code, v.raw)
		}
		return v.json(t)["consent_otp_token"].(string)
	}
	quote := func(coupon string) answer {
		method := "upi_at_door"
		if coupon != "" {
			method = "upi_store" // the customer already has orders to pay at the door
		}
		body := map[string]any{"store_id": synthStore, "address_id": freeAddr, "items": []any{map[string]any{"offer_id": synthOffer, "qty": 1}},
			"tier": "instant", "payment_method": method, "coupon_code": coupon}
		return do(t, call{method: "POST", path: "/v1/cart/quote", token: cust, body: body})
	}
	place := func(tag string) string {
		t.Helper()
		q := quote("")
		if q.code != 200 {
			t.Fatalf("quote: %d %s", q.code, q.raw)
		}
		body := map[string]any{"store_id": synthStore, "address_id": freeAddr, "items": []any{map[string]any{"offer_id": synthOffer, "qty": 1}},
			"tier": "instant", "payment_method": "upi_at_door", "client_order_id": fmt.Sprintf("it-%s-%d", tag, time.Now().UnixNano()),
			"expected_total_paise": q.json(t)["total_paise"]}
		pl := do(t, call{method: "POST", path: "/v1/orders", token: cust, body: body, headers: map[string]string{"Idempotency-Key": body["client_order_id"].(string)}})
		if pl.code != 201 && pl.code != 200 {
			t.Fatalf("place: %d %s", pl.code, pl.raw)
		}
		return pl.json(t)["order_id"].(string)
	}
	settled := func(orderID, field string) int64 {
		return scalar[int64](t, `SELECT coalesce((quote->'settlement'->>$2)::bigint, 0) FROM orders WHERE id = $1`, orderID, field)
	}

	// 1. The shop's own free delivery needs the owner's code; then the shop pays the pilot.
	if a := do(t, call{method: "PUT", path: "/v1/partner/free-delivery", token: owner, body: map[string]any{"above_paise": 100}}); a.code < 400 {
		t.Fatalf("free delivery turned on without the owner's code: %d", a.code)
	}
	tok := consent("free_delivery", "")
	if a := do(t, call{method: "PUT", path: "/v1/partner/free-delivery", token: owner, body: map[string]any{"above_paise": 100},
		headers: map[string]string{"X-Consent-Token": tok}}); a.code != 204 {
		t.Fatalf("shop free delivery: %d %s", a.code, a.raw)
	}
	shopFree := place("free-shop")
	if settled(shopFree, "pilot_paid_by_store_paise") <= 0 || settled(shopFree, "pilot_paid_by_platform_paise") != 0 {
		t.Fatalf("shop free delivery: by store %d, by HyperLocall %d", settled(shopFree, "pilot_paid_by_store_paise"), settled(shopFree, "pilot_paid_by_platform_paise"))
	}
	if a := do(t, call{method: "PUT", path: "/v1/partner/free-delivery", token: owner, body: map[string]any{"above_paise": 0}}); a.code != 204 {
		t.Fatalf("turning it off: %d %s", a.code, a.raw)
	}

	// 2. HyperLocall's free delivery: HyperLocall owes the pilot the fee when the order is delivered.
	saveSettings(t, map[string]string{"delivery.platform_free_above_paise": "100"})
	ourFree := place("free-platform")
	fee := settled(ourFree, "pilot_paid_by_platform_paise")
	if fee <= 0 || settled(ourFree, "pilot_paid_by_store_paise") != 0 {
		t.Fatalf("HyperLocall free delivery: by HyperLocall %d, by store %d", fee, settled(ourFree, "pilot_paid_by_store_paise"))
	}
	exec(t, `UPDATE orders SET pilot_id = $2 WHERE id = $1`, ourFree, testPilot)
	if err := db.WithTx(ctx, tApp.Pool, func(tx pgx.Tx) error { return dispatch.Delivered(ctx, tx, ourFree) }); err != nil {
		t.Fatalf("delivered: %v", err)
	}
	if got := scalar[int64](t, `SELECT coalesce(sum(amount_paise), 0) FROM ledger_entries WHERE order_id = $1 AND account = $2`, ourFree, ledger.PilotPayable(testPilot)); got != -fee {
		t.Fatalf("HyperLocall owes the pilot %d, want %d", -got, fee)
	}
	saveSettings(t, map[string]string{"delivery.platform_free_above_paise": "0"})

	// 3. An admin coupon the shop pays: refused until the owner joins it with the code.
	admin := adminToken(t)
	cp := do(t, call{method: "POST", path: "/v1/admin/coupons", token: admin, body: map[string]any{"code": "SHOP10", "title": "₹10 off", "kind": "flat",
		"value_paise": 1000, "platform_share_bp": 0, "starts_at": time.Now().Add(-time.Hour), "ends_at": time.Now().Add(24 * time.Hour), "per_user_limit": 5}})
	if cp.code != 201 {
		t.Fatalf("coupon: %d %s", cp.code, cp.raw)
	}
	couponID := cp.json(t)["coupon"].(map[string]any)["id"].(string)
	if a := quote("SHOP10"); a.errCode() != "coupon_store_not_joined" {
		t.Fatalf("a coupon the shop pays worked without the shop joining: %d %s", a.code, a.raw)
	}
	if a := do(t, call{method: "POST", path: "/v1/partner/coupons/" + couponID + "/join", token: owner}); a.code < 400 {
		t.Fatalf("joined without the owner's code: %d", a.code)
	}
	list := do(t, call{method: "GET", path: "/v1/partner/coupons", token: owner})
	if list.code != 200 || !strings.Contains(string(list.raw), "SHOP10") {
		t.Fatalf("partner coupon list: %d %s", list.code, list.raw)
	}
	if a := do(t, call{method: "POST", path: "/v1/partner/coupons/" + couponID + "/join", token: owner,
		headers: map[string]string{"X-Consent-Token": consent("coupon_opt_in", couponID)}}); a.code != 204 {
		t.Fatalf("join: %d %s", a.code, a.raw)
	}
	if a := quote("SHOP10"); a.code != 200 {
		t.Fatalf("coupon after joining: %d %s", a.code, a.raw)
	}
}
