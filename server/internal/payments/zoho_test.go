package payments

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// TestZohoAmounts: paise go out as decimal rupees and come back exactly.
func TestZohoAmounts(t *testing.T) {
	for paise, want := range map[int64]string{12345: "123.45", 100: "1.00", 5: "0.05", 99999900: "999999.00"} {
		if got := string(rupees(paise)); got != want {
			t.Errorf("rupees(%d) = %s, want %s", paise, got, want)
		}
	}
	for in, want := range map[any]int64{"123.45": 12345, "100.5": 10050, "7": 700, 123.45: 12345, json.Number("0.01"): 1} {
		if got, ok := paiseOf(in); !ok || got != want {
			t.Errorf("paiseOf(%v) = %d %v, want %d", in, got, ok, want)
		}
	}
	for _, bad := range []any{"", "-1.00", "1.234", "abc", nil, true} {
		if _, ok := paiseOf(bad); ok {
			t.Errorf("paiseOf(%v) accepted", bad)
		}
	}
}

// TestZohoWebhookSignature: HMAC-SHA256 of "<t>.<raw body>", fresh timestamps only.
func TestZohoWebhookSignature(t *testing.T) {
	key, body, now := "whsec-test", []byte(`{"event_type":"payment.succeeded"}`), time.Now()
	sign := func(at time.Time, k string, b []byte) string {
		ts := strconv.FormatInt(at.UnixMilli(), 10)
		m := hmac.New(sha256.New, []byte(k))
		m.Write([]byte(ts + "."))
		m.Write(b)
		return "t=" + ts + ",v=" + hex.EncodeToString(m.Sum(nil))
	}
	if !VerifyZohoWebhook(key, body, sign(now, key, body), now, 10*time.Minute) {
		t.Fatal("a good signature was refused")
	}
	cases := map[string]string{
		"wrong key":    sign(now, "other", body),
		"changed body": sign(now, key, []byte(`{"event_type":"payment.failed"}`)),
		"old":          sign(now.Add(-time.Hour), key, body),
		"future":       sign(now.Add(time.Hour), key, body),
		"no signature": "",
		"no timestamp": "v=abcd",
		"garbled":      "t=abc,v=def",
	}
	for name, h := range cases {
		if VerifyZohoWebhook(key, body, h, now, 10*time.Minute) {
			t.Errorf("%s: accepted", name)
		}
	}
	if VerifyZohoWebhook("", body, sign(now, "", body), now, 10*time.Minute) {
		t.Error("an empty key accepted a signature")
	}

	// Zoho does not say hex or base64, or ms or seconds: base64 and a 10-digit time also verify,
	// with the header name in any case and spaces after the comma.
	mac := func(ts string) []byte {
		m := hmac.New(sha256.New, []byte(key))
		m.Write([]byte(ts + "."))
		m.Write(body)
		return m.Sum(nil)
	}
	ms := strconv.FormatInt(now.UnixMilli(), 10)
	sec := strconv.FormatInt(now.Unix(), 10)
	good := map[string]string{
		"base64":           "t=" + ms + ",v=" + base64.StdEncoding.EncodeToString(mac(ms)),
		"url-safe base64":  "t=" + ms + ",v=" + base64.RawURLEncoding.EncodeToString(mac(ms)),
		"seconds":          "t=" + sec + ",v=" + hex.EncodeToString(mac(sec)),
		"upper hex, space": "T=" + ms + ", V=" + strings.ToUpper(hex.EncodeToString(mac(ms))),
	}
	for name, h := range good {
		if !VerifyZohoWebhook(key, body, h, now, 10*time.Minute) {
			t.Errorf("%s: refused", name)
		}
	}
	oldSec := strconv.FormatInt(now.Add(-time.Hour).Unix(), 10)
	if VerifyZohoWebhook(key, body, "t="+oldSec+",v="+hex.EncodeToString(mac(oldSec)), now, 10*time.Minute) {
		t.Error("an hour-old time in seconds was accepted")
	}
}

// TestZohoAuthURL: the sign-in link names the account (soid), the sandbox scopes and the return address.
func TestZohoAuthURL(t *testing.T) {
	u, err := url.Parse(ZohoAuthURL("", "cid", "6000123", "sandbox", "https://api.hyperlocall.in/v1/connections/zoho/callback", "st8"))
	if err != nil || u.Host != "accounts.zoho.in" || u.Path != "/oauth/v2/org/auth" {
		t.Fatalf("bad link %v %v", u, err)
	}
	q := u.Query()
	want := map[string]string{"soid": "zohopaysandbox.6000123", "client_id": "cid", "response_type": "code", "access_type": "offline",
		"state": "st8", "redirect_uri": "https://api.hyperlocall.in/v1/connections/zoho/callback",
		"scope": "ZohoPaySandbox.payments.CREATE,ZohoPaySandbox.payments.READ,ZohoPaySandbox.refunds.CREATE,ZohoPaySandbox.refunds.READ"}
	for k, v := range want {
		if q.Get(k) != v {
			t.Errorf("%s = %q, want %q", k, q.Get(k), v)
		}
	}
	live, _ := url.Parse(ZohoAuthURL("https://accounts.zoho.in/", "cid", "9", "live", "https://x/cb", "s"))
	if live.Query().Get("soid") != "zohopay.9" || !strings.HasPrefix(live.Query().Get("scope"), "ZohoPay.payments.CREATE") {
		t.Errorf("live link: %v", live.Query())
	}
}

// fakeZoho stands in for accounts.zoho.in and payments.zoho.in.
type fakeZoho struct {
	tokens   atomic.Int32
	refuse   atomic.Bool // refuse the next API call with 401 (an expired token)
	sessions []map[string]any
	refunds  []map[string]any
}

func (f *fakeZoho) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	switch {
	case r.URL.Path == "/oauth/v2/token":
		_ = r.ParseForm()
		if r.PostForm.Get("client_secret") != "cs" {
			_, _ = w.Write([]byte(`{"error":"invalid_client"}`))
			return
		}
		if r.PostForm.Get("grant_type") == "authorization_code" {
			if r.PostForm.Get("code") == "1000.signin" && r.PostForm.Get("redirect_uri") != "https://api.example.in/cb" {
				_, _ = w.Write([]byte(`{"error":"invalid_redirect_uri"}`))
				return
			}
			_, _ = w.Write([]byte(`{"access_token":"a0","refresh_token":"rt-new","expires_in":3600}`))
			return
		}
		n := f.tokens.Add(1)
		_, _ = w.Write([]byte(`{"access_token":"tok` + strconv.Itoa(int(n)) + `","expires_in":3600}`))
		return
	case r.URL.Query().Get("account_id") != "777":
		w.WriteHeader(400)
		_, _ = w.Write([]byte(`{"code":1,"message":"no account"}`))
		return
	case !strings.HasPrefix(r.Header.Get("Authorization"), "Zoho-oauthtoken tok"):
		w.WriteHeader(401)
		return
	case f.refuse.CompareAndSwap(true, false):
		w.WriteHeader(401)
		_, _ = w.Write([]byte(`{"code":57,"message":"expired"}`))
		return
	}
	raw, _ := io.ReadAll(r.Body)
	var in map[string]any
	_ = json.Unmarshal(raw, &in)
	switch {
	case r.Method == "POST" && r.URL.Path == "/api/v1/paymentsessions":
		f.sessions = append(f.sessions, in)
		w.WriteHeader(201)
		_, _ = w.Write([]byte(`{"code":0,"message":"success","payments_session":{"payments_session_id":"S1","amount":"123.45"}}`))
	case r.Method == "GET" && r.URL.Path == "/api/v1/payments/P1":
		_, _ = w.Write([]byte(`{"code":0,"payment":{"payment_id":"P1","status":"succeeded","amount":"123.45","amount_refunded":"0.00",
			"payments_session_id":"S1","reference_number":"HLOREF1","payment_method":{"type":"upi"}}}`))
	case r.Method == "POST" && r.URL.Path == "/api/v1/payments/P1/refunds":
		f.refunds = append(f.refunds, in)
		w.WriteHeader(201)
		_, _ = w.Write([]byte(`{"code":0,"message":"Refund initiated","refund":{"refund_id":"R1","status":"initiated"}}`))
	case r.Method == "GET" && r.URL.Path == "/api/v1/payments":
		_, _ = w.Write([]byte(`{"code":0,"payments":[]}`))
	default:
		w.WriteHeader(404)
		_, _ = w.Write([]byte(`{"code":5,"message":"not found"}`))
	}
}

// TestZohoClient: sign-in once (token cached), session with our reference and decimal rupees, the
// payment read back, a refund, a refused token renewed once, and the code exchange.
func TestZohoClient(t *testing.T) {
	f := &fakeZoho{}
	srv := httptest.NewTLSServer(f)
	defer srv.Close()
	z := &Zoho{AccountID: "777", ClientID: "cid", ClientSecret: "cs", RefreshToken: "rt-" + strconv.FormatInt(time.Now().UnixNano(), 10),
		APIBase: srv.URL + "/api/v1", AccountsBase: srv.URL, Client: srv.Client()}
	ctx := context.Background()

	id, err := z.CreateSession(ctx, 12345, "HLOREF1", "ORD-1", "HyperLocall order ORD-1")
	if err != nil || id != "S1" {
		t.Fatalf("session: %q %v", id, err)
	}
	s := f.sessions[0]
	if s["amount"] != 123.45 || s["currency"] != "INR" || s["reference_number"] != "HLOREF1" || s["invoice_number"] != "ORD-1" {
		t.Fatalf("session body: %v", s)
	}
	p, err := z.Payment(ctx, "P1")
	if err != nil || p.Status != "succeeded" || p.AmountPaise != 12345 || p.Reference != "HLOREF1" || p.SessionID != "S1" || p.Method != "upi" {
		t.Fatalf("payment: %+v %v", p, err)
	}
	if n := f.tokens.Load(); n != 1 {
		t.Fatalf("signed in %d times, want once (cached)", n)
	}
	f.refuse.Store(true)
	if err := z.Check(ctx); err != nil {
		t.Fatalf("check after an expired token: %v", err)
	}
	if n := f.tokens.Load(); n != 2 {
		t.Fatalf("a refused token was not renewed once: %d sign-ins", n)
	}
	rid, err := z.Refund(ctx, "P1", 5000, "card-refund-1")
	if err != nil || rid != "R1" || f.refunds[0]["amount"] != 50.0 || f.refunds[0]["type"] != "initiated_by_merchant" {
		t.Fatalf("refund: %q %v %v", rid, err, f.refunds)
	}
	if _, found, err := z.FindRefund(ctx, "P1", "card-refund-1"); err != nil || found {
		t.Fatalf("find refund on an unrefunded payment: %v %v", found, err)
	}
	if _, err := z.Payment(ctx, "NOPE"); err == nil {
		t.Fatal("an unknown payment was read")
	}
	if rt, err := z.ExchangeCode(ctx, "1000.signin", "https://api.example.in/cb"); err != nil || rt != "rt-new" {
		t.Fatalf("sign-in code with its return address: %q %v", rt, err)
	}
	if _, err := z.ExchangeCode(ctx, "1000.signin", ""); err == nil {
		t.Fatal("a sign-in code without its return address must fail (Zoho needs redirect_uri)")
	}
	if rt, err := z.ExchangeCode(ctx, "1000.code", ""); err != nil || rt != "rt-new" {
		t.Fatalf("exchange: %q %v", rt, err)
	}
	bad := &Zoho{AccountID: "777", ClientID: "cid", ClientSecret: "wrong", RefreshToken: "rt-x", APIBase: srv.URL + "/api/v1", AccountsBase: srv.URL, Client: srv.Client()}
	if err := bad.Check(ctx); err == nil || strings.Contains(err.Error(), "wrong") {
		t.Fatalf("bad secret: %v (the secret must never appear in errors)", err)
	}
}
