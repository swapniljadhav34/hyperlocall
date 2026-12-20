package payments

// Razorpay hosted checkout (owner choice for S3): the customer app has no card SDK. When cards are
// switched on (payments.allow_platform_collection_for_retail), the app opens a short-lived signed
// link in the browser; our page posts to Razorpay's hosted checkout, and Razorpay sends the browser
// back to our callback, which checks Razorpay's HMAC signature on the server before the order counts
// as paid. The webhook confirms the same payment independently (whichever comes first wins; the
// other is a no-op). The page carries no sign-in token and shows only the amount and order code.

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"html/template"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/db"
)

// checkoutLinkTTL is how long a checkout link works (the app asks for a new one each time).
const checkoutLinkTTL = 30 * time.Minute

// razorpayHostedURL is where Razorpay's hosted checkout form is posted.
const razorpayHostedURL = "https://api.razorpay.com/v1/checkout/embedded"

// appReturnLink opens the customer app again (Android intent filter / iOS URL type "hyperlocall").
const appReturnLink = "hyperlocall://pay"

// linkSig signs a checkout link for one payment reference until exp (unix seconds).
func (s *Service) linkSig(ref string, exp int64) string {
	mac := hmac.New(sha256.New, s.LinkKey)
	mac.Write([]byte("razorpay-checkout|" + ref + "|" + strconv.FormatInt(exp, 10)))
	return hex.EncodeToString(mac.Sum(nil))
}

// checkoutURL is the signed browser link for a payment reference.
func (s *Service) checkoutURL(ref string) string {
	exp := time.Now().Add(checkoutLinkTTL).Unix()
	return s.PublicBaseURL + "/v1/pay/razorpay/" + ref + "?exp=" + strconv.FormatInt(exp, 10) + "&sig=" + s.linkSig(ref, exp)
}

// linkOK checks a link's signature and expiry (constant time).
func (s *Service) linkOK(r *http.Request) bool {
	if len(s.LinkKey) == 0 {
		return false
	}
	exp, err := strconv.ParseInt(r.URL.Query().Get("exp"), 10, 64)
	if err != nil || time.Now().Unix() > exp {
		return false
	}
	want := s.linkSig(r.PathValue("ref"), exp)
	return hmac.Equal([]byte(want), []byte(r.URL.Query().Get("sig")))
}

// checkoutPage is the one small page: either the pay button (a plain form, no script) or a result.
var checkoutPage = template.Must(template.New("checkout").Parse(`<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>HyperLocall payment</title>
<style>` + payPageCSS + `</style></head><body>
<header><div class="brand">HyperLocall</div><h1>{{if .Pay}}Pay for order {{.Code}}{{else}}{{.Title}}{{end}}</h1></header>
<main><div class="card">
{{if .Pay}}
<div class="amt">{{.Amount}}</div>
<p>Paid to {{.Payee}} through Razorpay. You choose card, UPI or netbanking on the next page.</p>
<form method="POST" action="{{.Action}}">
<input type="hidden" name="key_id" value="{{.KeyID}}">
<input type="hidden" name="order_id" value="{{.GatewayOrderID}}">
<input type="hidden" name="name" value="HyperLocall">
<input type="hidden" name="description" value="Order {{.Code}}">
<input type="hidden" name="callback_url" value="{{.Callback}}">
<input type="hidden" name="cancel_url" value="{{.Cancel}}">
<button type="submit">Continue to pay {{.Amount}}</button>
</form>
<a class="alt" href="{{.Back}}">Go back to the app</a>
{{else}}
<p>{{.Body}}</p>
<a class="btn" href="{{.Back}}">Back to HyperLocall</a>
{{end}}
</div></main></body></html>`))

// payPageCSS is the pay pages' look (the new design): the deep-blue header with the palette glow in
// its top-right corner, a white raised card with a lavender border, and the locked pay gradient
// #4447D9 → #5558F0 with a #8494FF glow (white words at 5.2:1 or more).
const payPageCSS = `
*{box-sizing:border-box}
body{font-family:system-ui,-apple-system,"Segoe UI",Roboto,sans-serif;background:#F6F5FF;color:#1B1D3A;margin:0;min-height:100vh}
header{position:relative;overflow:hidden;background:linear-gradient(135deg,#4F52E6,#5558F0);color:#fff;padding:28px 24px 64px;border-radius:0 0 28px 28px}
header:after{content:"";position:absolute;top:-80px;right:-80px;width:240px;height:240px;border-radius:50%;
 background:radial-gradient(circle,rgba(201,190,255,.75),rgba(132,148,255,.45) 45%,rgba(255,219,253,0) 70%)}
.brand{font-weight:800;letter-spacing:.3px;font-size:15px;opacity:.95;position:relative}
h1{font-size:22px;margin:10px 0 0;position:relative}
main{max-width:420px;margin:-40px auto 0;padding:0 16px 32px}
.card{background:#fff;border:1px solid #DCD6FF;border-radius:20px;padding:24px;box-shadow:0 10px 28px rgba(85,88,240,.14);text-align:center}
.amt{font-size:38px;font-weight:800;margin:4px 0 8px;color:#1B1D3A}
p{color:#4A4E6E;line-height:1.5;margin:0 0 18px}
.note{background:#FFDBFD;color:#5B2A63;border-radius:12px;padding:8px 12px;font-size:14px}
.msg{color:#B42318;min-height:1.5em;margin:12px 0 0}
button,a.btn{display:block;width:100%;border:0;border-radius:28px;padding:16px;font-size:16px;font-weight:700;color:#fff;text-decoration:none;cursor:pointer;
 background:linear-gradient(135deg,#4447D9,#5558F0);box-shadow:0 8px 20px rgba(132,148,255,.55)}
button:disabled{opacity:.6;cursor:wait}
a.alt{display:block;margin-top:18px;color:#4447D9;text-align:center;font-weight:600}
`

// pageData fills checkoutPage.
type pageData struct {
	Pay                                      bool
	Title, Body                              string
	Code, Amount, Payee, KeyID               string
	GatewayOrderID, Action, Callback, Cancel string
	Back                                     template.URL
}

// writePage sends the page with a policy that allows only its own styles and the post to Razorpay.
func writePage(w http.ResponseWriter, status int, d pageData) {
	if d.Back == "" {
		d.Back = template.URL(appReturnLink)
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action https://api.razorpay.com; frame-ancestors 'none'")
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = checkoutPage.Execute(w, d)
}

// result writes a result page (no pay button).
func result(w http.ResponseWriter, status int, title, body string) {
	writePage(w, status, pageData{Title: title, Body: body})
}

// rupeesText formats paise for the page.
func rupeesText(paise int64) string {
	s := "₹" + strconv.FormatInt(paise/100, 10)
	if p := paise % 100; p != 0 {
		s += "." + strconv.FormatInt(p/10, 10) + strconv.FormatInt(p%10, 10)
	}
	return s
}

// checkoutOpen shows the pay button for a signed link.
func (s *Service) checkoutOpen(w http.ResponseWriter, r *http.Request) {
	if !s.linkOK(r) {
		result(w, http.StatusNotFound, "This payment link has expired", "Go back to the app and tap Pay again.")
		return
	}
	var code, payee, status string
	var storeID, gatewayOrderID *string
	var amount int64
	err := s.Pool.QueryRow(r.Context(), `SELECT o.code, coalesce(st.name, 'HyperLocall'), p.status, p.store_id::text, p.gateway_order_id, p.amount_paise
		FROM payments p JOIN orders o ON o.id = p.order_id LEFT JOIN stores st ON st.id = p.store_id
		WHERE p.reference = $1 AND p.kind = 'order' AND p.provider = 'razorpay'`, r.PathValue("ref")).
		Scan(&code, &payee, &status, &storeID, &gatewayOrderID, &amount)
	if db.IsNoRows(err) {
		result(w, http.StatusNotFound, "Payment not found", "Go back to the app and tap Pay again.")
		return
	}
	if err != nil {
		result(w, http.StatusInternalServerError, "Something went wrong", "Please try again in a moment.")
		return
	}
	switch {
	case status == "paid":
		result(w, http.StatusOK, "Already paid", "This order is paid. Go back to the app to follow it.")
		return
	case status != "created" && status != "claimed":
		result(w, http.StatusConflict, "This payment is closed", "Go back to the app to see your order.")
		return
	case storeID != nil && !s.Settings.Bool("payments.allow_platform_collection_for_retail"):
		result(w, http.StatusConflict, "Card payments are switched off", "Pay the store by UPI from the app instead.")
		return
	case gatewayOrderID == nil || s.Settings.Text("payments.razorpay_key_id") == "":
		result(w, http.StatusServiceUnavailable, "Card payments are not ready", "Go back to the app and try UPI.")
		return
	}
	q := "?exp=" + r.URL.Query().Get("exp") + "&sig=" + r.URL.Query().Get("sig")
	done := s.PublicBaseURL + "/v1/pay/razorpay/" + r.PathValue("ref") + "/done" + q
	writePage(w, http.StatusOK, pageData{Pay: true, Code: code, Amount: rupeesText(amount), Payee: payee,
		KeyID: s.Settings.Text("payments.razorpay_key_id"), GatewayOrderID: *gatewayOrderID, Action: razorpayHostedURL,
		Callback: done, Cancel: done + "&cancel=1"})
}

// checkoutDone is where Razorpay sends the browser back: POST with the signed payment on success, or
// a GET (cancel_url) / POST with error fields when it did not go through. The order counts as paid
// only when Razorpay's HMAC over order_id|payment_id checks out with our key secret.
func (s *Service) checkoutDone(w http.ResponseWriter, r *http.Request) {
	if !s.linkOK(r) {
		result(w, http.StatusNotFound, "This payment link has expired",
			"If money left your account, the order updates by itself within a few minutes. Otherwise tap Pay again in the app.")
		return
	}
	if r.Method == http.MethodGet || r.URL.Query().Get("cancel") == "1" {
		result(w, http.StatusOK, "Payment not completed", "Nothing was charged by us. Go back to the app to try again or pay by UPI.")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := r.ParseForm(); err != nil {
		result(w, http.StatusBadRequest, "Payment not completed", "Go back to the app and try again.")
		return
	}
	orderID, paymentID, sig := r.PostForm.Get("razorpay_order_id"), r.PostForm.Get("razorpay_payment_id"), r.PostForm.Get("razorpay_signature")
	if paymentID == "" || orderID == "" || sig == "" {
		result(w, http.StatusOK, "Payment not completed", "The payment did not go through. Go back to the app to try again or pay by UPI.")
		return
	}
	if !VerifyRazorpaySignature(s.Settings.Secret("payments.razorpay_key_secret"), orderID, paymentID, sig) {
		result(w, http.StatusUnauthorized, "We could not verify this payment",
			"If money left your account, the order updates by itself once Razorpay tells us. Otherwise try again.")
		return
	}
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		pay, err := lockPayment(r.Context(), tx, "gateway_order_id", orderID)
		if err != nil {
			return err
		}
		if pay.Reference != r.PathValue("ref") {
			return errNotThisPayment
		}
		if _, err := tx.Exec(r.Context(), `UPDATE payments SET gateway_payment_id = coalesce(gateway_payment_id, $2) WHERE id::text = $1`, pay.ID, paymentID); err != nil {
			return err
		}
		return s.confirm(r.Context(), tx, pay, "gateway", paymentID, "", pay.AmountPaise, "")
	})
	if err != nil {
		result(w, http.StatusConflict, "We could not finish this payment",
			"If money left your account, it is either confirmed shortly or returned. Go back to the app to check your order.")
		return
	}
	result(w, http.StatusOK, "Payment received", "Thank you. Go back to the app to follow your order.")
}
