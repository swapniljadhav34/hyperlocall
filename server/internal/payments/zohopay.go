package payments

// Zoho Payments pay page. The customer app opens a short-lived signed link in the browser; the page
// makes a fresh Zoho payment session (sessions last 15 minutes) and shows Zoho's checkout widget
// (UPI, card, net banking). When the widget says paid, the browser posts the payment id back here and
// the server reads that payment from Zoho itself: only "succeeded", our own reference and the exact
// amount make the order paid. Zoho's webhook confirms the same payment independently (whichever comes
// first wins; the other changes nothing). The page carries no sign-in token.

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"html/template"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
)

// zohoWidgetScript is Zoho's checkout widget.
const zohoWidgetScript = "https://static.zohocdn.com/zpay/zpay-js/v1/zpayments.js"

// zohoWebhookMaxAge is how far a webhook's signed time may be from ours.
const zohoWebhookMaxAge = 10 * time.Minute

// zohoURL is the signed browser link for a Zoho payment reference.
func (s *Service) zohoURL(ref string) string {
	exp := time.Now().Add(checkoutLinkTTL).Unix()
	return s.PublicBaseURL + "/v1/pay/zoho/" + ref + "?exp=" + strconv.FormatInt(exp, 10) + "&sig=" + s.linkSig(ref, exp)
}

// zohoPage is the Zoho pay page: the pay button starts Zoho's widget, then posts the payment id back.
var zohoPage = template.Must(template.New("zoho").Parse(`<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>HyperLocall payment</title>
<style nonce="{{.Nonce}}">` + payPageCSS + `</style></head><body>
<header><div class="brand">HyperLocall</div><h1>Pay for order {{.Code}}</h1></header>
<main>
<div class="card">
<div class="amt">{{.Amount}}</div>
<p>To {{.Payee}}, through HyperLocall. Choose UPI, card or net banking on the next step.</p>
{{if .Fake}}<p class="note">Test mode: no real money moves.</p>{{end}}
<button id="pay" type="button">Pay {{.Amount}}</button>
<p id="msg" class="msg" role="status"></p>
</div>
<form id="done" method="POST" action="{{.Done}}"><input type="hidden" id="pid" name="payment_id" value="{{.FakeID}}"></form>
<a class="alt" href="{{.Back}}">Go back to the app</a>
</main>
<div id="cfg" hidden data-account="{{.AccountID}}" data-key="{{.APIKey}}" data-session="{{.Session}}" data-amount="{{.AmountRupees}}"
 data-ref="{{.Reference}}" data-code="{{.Code}}" data-test="{{.Test}}" data-fake="{{.Fake}}"></div>
{{if not .Fake}}<script src="` + zohoWidgetScript + `"></script>{{end}}
<script nonce="{{.Nonce}}">
(function () {
  var c = document.getElementById('cfg').dataset, btn = document.getElementById('pay'), msg = document.getElementById('msg');
  btn.addEventListener('click', async function () {
    btn.disabled = true; msg.textContent = '';
    if (c.fake === 'true') { document.getElementById('done').submit(); return; }
    var instance = null;
    try {
      instance = new window.ZPayments({ account_id: c.account, domain: 'IN', otherOptions: { api_key: c.key, is_test_mode: c.test === 'true' } });
      var data = await instance.requestPaymentMethod({ amount: c.amount, currency_code: 'INR', currency_symbol: '\u20b9',
        payments_session_id: c.session, description: 'HyperLocall order ' + c.code, business: 'HyperLocall', reference_number: c.ref, invoice_number: c.code });
      document.getElementById('pid').value = (data && data.payment_id) || '';
      document.getElementById('done').submit();
    } catch (err) {
      var code = err && err.code;
      msg.textContent = code === 'widget_closed' ? 'Payment not finished. Tap Pay to try again.'
        : (code === 'session_expired' || code === 'invalid_payment_session') ? 'This page has expired. Go back to the app and tap Pay again.'
        : 'The payment did not go through. Try again, or go back and pay the shop by UPI.';
      btn.disabled = false;
    } finally {
      if (instance) { try { instance.close(); } catch (e) {} }
    }
  });
})();
</script>
</body></html>`))

// zohoData fills zohoPage.
type zohoData struct {
	Nonce, Code, Amount, AmountRupees, Payee, Reference string
	AccountID, APIKey, Session, Done, FakeID            string
	Test, Fake                                          bool
	Back                                                template.URL
}

// nonce makes a one-time script nonce.
func nonce() string {
	b := make([]byte, 18)
	_, _ = rand.Read(b)
	return base64.RawStdEncoding.EncodeToString(b)
}

// writeZohoPage sends the pay page with a policy that allows only Zoho's widget besides itself.
func writeZohoPage(w http.ResponseWriter, d zohoData) {
	if d.Back == "" {
		d.Back = template.URL(appReturnLink)
	}
	zoho := "https://*.zoho.in https://*.zohocdn.com https://*.zohostatic.com https://*.zoho.com"
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", "default-src 'none'; script-src 'nonce-"+d.Nonce+"' "+zoho+"; style-src 'unsafe-inline' "+zoho+
		"; img-src https: data:; font-src https: data:; connect-src "+zoho+"; frame-src https:; form-action 'self' https:; frame-ancestors 'none'; base-uri 'none'")
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	w.WriteHeader(http.StatusOK)
	_ = zohoPage.Execute(w, d)
}

// zohoOpen shows the Zoho pay page for a signed link (a new payment session each time it opens).
func (s *Service) zohoOpen(w http.ResponseWriter, r *http.Request) {
	if !s.linkOK(r) {
		result(w, http.StatusNotFound, "This payment link has expired", "Go back to the app and tap Pay again.")
		return
	}
	ref := r.PathValue("ref")
	var code, payee, status, payID string
	var amount int64
	err := s.Pool.QueryRow(r.Context(), `SELECT p.id::text, o.code, coalesce(st.name, 'HyperLocall'), p.status, p.amount_paise
		FROM payments p JOIN orders o ON o.id = p.order_id LEFT JOIN stores st ON st.id = p.store_id
		WHERE p.reference = $1 AND p.kind = 'order' AND p.provider = 'zoho'`, ref).Scan(&payID, &code, &payee, &status, &amount)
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
	case !s.Zoho.Ready():
		result(w, http.StatusServiceUnavailable, "Online payment is switched off", "Go back to the app and pay the shop by UPI.")
		return
	}
	q := "?exp=" + r.URL.Query().Get("exp") + "&sig=" + r.URL.Query().Get("sig")
	d := zohoData{Nonce: nonce(), Code: code, Amount: rupeesText(amount), AmountRupees: string(rupees(amount)), Payee: payee, Reference: ref,
		Done: s.PublicBaseURL + "/v1/pay/zoho/" + ref + "/done" + q}
	if s.Zoho.Mode() == "fake" {
		d.Fake, d.FakeID = true, "fake-zoho-"+ref
		writeZohoPage(w, d)
		return
	}
	z := s.Zoho.API()
	session, err := z.CreateSession(r.Context(), amount, ref, code, "HyperLocall order "+code)
	if err != nil {
		slog.Warn("zoho session failed", "err", err)
		result(w, http.StatusServiceUnavailable, "Online payment is not answering", "Go back to the app and pay the shop by UPI, or try again in a minute.")
		return
	}
	// The latest session is kept on the payment (for support); the proof of payment is Zoho's own
	// record with our reference, read back on return and by the webhook.
	if _, err := s.Pool.Exec(r.Context(), `UPDATE payments SET gateway_order_id = $2 WHERE id::text = $1 AND status IN ('created','claimed')`, payID, session); err != nil {
		result(w, http.StatusInternalServerError, "Something went wrong", "Please try again in a moment.")
		return
	}
	d.AccountID, d.APIKey, d.Session, d.Test = s.Settings.Text(ZohoAccountID), s.Settings.Text(ZohoAPIKey), session, s.Zoho.Mode() == "sandbox"
	writeZohoPage(w, d)
}

// zohoDone is where the page posts Zoho's payment id after the widget says paid.
func (s *Service) zohoDone(w http.ResponseWriter, r *http.Request) {
	if !s.linkOK(r) {
		result(w, http.StatusNotFound, "This payment link has expired",
			"If money left your account, the order updates by itself within a few minutes. Otherwise tap Pay again in the app.")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := r.ParseForm(); err != nil {
		result(w, http.StatusBadRequest, "Payment not completed", "Go back to the app and try again.")
		return
	}
	ref, pid := r.PathValue("ref"), strings.TrimSpace(r.PostForm.Get("payment_id"))
	if pid == "" || len(pid) > 100 {
		result(w, http.StatusOK, "Payment not completed", "Nothing was charged by us. Go back to the app to try again or pay by UPI.")
		return
	}
	var zp ZohoPayment
	switch s.Zoho.Mode() {
	case "fake":
		if pid != "fake-zoho-"+ref {
			result(w, http.StatusBadRequest, "Payment not completed", "Go back to the app and try again.")
			return
		}
		var amount int64
		if err := s.Pool.QueryRow(r.Context(), `SELECT amount_paise FROM payments WHERE reference = $1 AND provider = 'zoho'`, ref).Scan(&amount); err != nil {
			result(w, http.StatusNotFound, "Payment not found", "Go back to the app and tap Pay again.")
			return
		}
		zp = ZohoPayment{ID: pid, Status: "succeeded", Reference: ref, AmountPaise: amount}
	case "sandbox", "live":
		var err error
		if zp, err = s.Zoho.API().Payment(r.Context(), pid); err != nil {
			slog.Warn("zoho payment read failed", "err", err)
			result(w, http.StatusOK, "Payment is being checked",
				"If money left your account, the order updates by itself once Zoho confirms it. Go back to the app to follow it.")
			return
		}
	default:
		result(w, http.StatusServiceUnavailable, "Online payment is switched off", "If money left your account, contact support from the app.")
		return
	}
	switch err := s.confirmZoho(r.Context(), ref, zp); {
	case err == nil && s.orderCancelled(r.Context(), ref):
		result(w, http.StatusOK, "Payment received, order already closed",
			"The time to pay ran out before this payment arrived, so the order was cancelled. Your money is on its way back through Zoho: we have started the refund.")
	case err == nil:
		result(w, http.StatusOK, "Payment received", "Thank you. Go back to the app to follow your order.")
	case errors.Is(err, errZohoNotYet):
		result(w, http.StatusOK, "Payment is processing", "Your bank is still working on it. The order updates by itself once Zoho confirms it.")
	default:
		slog.Warn("zoho confirm refused", "err", err)
		result(w, http.StatusConflict, "We could not finish this payment",
			"If money left your account, it is either confirmed shortly or returned. Go back to the app to check your order.")
	}
}

// orderCancelled reports whether the order behind a payment reference is cancelled.
func (s *Service) orderCancelled(ctx context.Context, ref string) bool {
	var cancelled bool
	_ = s.Pool.QueryRow(ctx, `SELECT o.status = 'cancelled' FROM payments p JOIN orders o ON o.id = p.order_id WHERE p.reference = $1`, ref).Scan(&cancelled)
	return cancelled
}

// errZohoNotYet is a Zoho payment that has not succeeded (yet).
var errZohoNotYet = errors.New("zoho payment not succeeded")

// confirmZoho marks our payment paid from Zoho's own record of it: status succeeded, our reference
// (unless Zoho dropped it, then the session we made for it) and the exact amount.
func (s *Service) confirmZoho(ctx context.Context, ref string, zp ZohoPayment) error {
	if zp.Status != "succeeded" {
		return errZohoNotYet
	}
	return db.WithTx(ctx, s.Pool, func(tx pgx.Tx) error {
		pay, err := lockPayment(ctx, tx, "reference", ref)
		if err != nil {
			return err
		}
		if pay.Provider != "zoho" || pay.Kind != "order" {
			return errNotThisPayment
		}
		if zp.Reference != ref && (zp.Reference != "" || pay.GatewayOrderID == nil || zp.SessionID != *pay.GatewayOrderID) {
			_ = event(ctx, tx, pay.ID, "zoho_reference_mismatch", map[string]any{"zoho_payment": zp.ID})
			return errNotThisPayment
		}
		if _, err := tx.Exec(ctx, `UPDATE payments SET gateway_payment_id = coalesce(gateway_payment_id, $2) WHERE id::text = $1`, pay.ID, zp.ID); err != nil {
			if db.IsUniqueViolation(err, "") {
				return errNotThisPayment // this Zoho payment already paid another order
			}
			return err
		}
		return s.confirm(ctx, tx, pay, "gateway", zp.ID, "", zp.AmountPaise, "")
	})
}

// zohoWebhook handles Zoho's events: signature over "<t>.<raw body>", each event once, and the
// payment read back from Zoho before anything counts.
func (s *Service) zohoWebhook(w http.ResponseWriter, r *http.Request) {
	body, err := readBody(w, r)
	if err != nil {
		httpx.WriteError(w, r, httpx.BadRequest("bad_body", "Unreadable body."))
		return
	}
	if !VerifyZohoWebhook(s.Settings.Secret(ZohoWebhookKey), body, r.Header.Get("X-Zoho-Webhook-Signature"), time.Now(), zohoWebhookMaxAge) {
		httpx.WriteError(w, r, httpx.Unauthorized("Webhook refused."))
		return
	}
	var ev struct {
		EventID    json.Number `json:"event_id"`
		EventIDStr string      `json:"event_id_str"`
		Type       string      `json:"event_type"`
		Object     struct {
			Payment map[string]any `json:"payment"`
		} `json:"event_object"`
	}
	dec := json.NewDecoder(strings.NewReader(string(body)))
	dec.UseNumber()
	if dec.Decode(&ev) != nil {
		httpx.WriteError(w, r, httpx.BadRequest("bad_body", "Unreadable event."))
		return
	}
	eventID := ev.EventIDStr
	if eventID == "" {
		eventID = ev.EventID.String()
	}
	if eventID == "" || len(eventID) > 100 {
		httpx.WriteError(w, r, httpx.BadRequest("no_event_id", "Missing event id."))
		return
	}
	var zp ZohoPayment
	paid := ev.Type == "payment.succeeded" || ev.Type == "payment.success"
	if paid {
		pid, _ := ev.Object.Payment["payment_id"].(string)
		api := s.Zoho.API()
		if pid == "" || api == nil {
			w.WriteHeader(http.StatusNoContent) // Zoho is off here: nothing to confirm
			return
		}
		// The event only says where to look: the payment is read back from Zoho.
		if zp, err = api.Payment(r.Context(), pid); err != nil {
			slog.Warn("zoho webhook payment read failed", "err", err)
			httpx.WriteError(w, r, &httpx.Error{Status: http.StatusServiceUnavailable, Code: "zoho_unavailable", Message: "Try again later."})
			return
		}
	}
	// Confirming first: it changes nothing when already paid, and a passing database problem answers
	// 503 so Zoho sends the event again. A refusal (wrong amount, another order's payment) is final.
	if paid && zp.Reference != "" {
		if err := s.confirmZoho(r.Context(), zp.Reference, zp); err != nil && !errors.Is(err, errZohoNotYet) {
			var final *httpx.Error
			if !errors.As(err, &final) {
				slog.Warn("zoho webhook confirm failed", "err", err)
				httpx.WriteError(w, r, &httpx.Error{Status: http.StatusServiceUnavailable, Code: "retry", Message: "Try again later."})
				return
			}
			slog.Warn("zoho webhook confirm refused", "err", err)
		}
	}
	err = db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(r.Context(), `INSERT INTO webhook_events (provider, event_id) VALUES ('zoho', $1) ON CONFLICT DO NOTHING`, eventID)
		if err != nil || tag.RowsAffected() == 0 {
			return err // seen before: nothing to do
		}
		if ev.Type == "payment.failed" {
			if ref, _ := ev.Object.Payment["reference_number"].(string); ref != "" {
				var id string
				if tx.QueryRow(r.Context(), `SELECT id::text FROM payments WHERE reference = $1 AND provider = 'zoho'`, ref).Scan(&id) == nil {
					return event(r.Context(), tx, id, "zoho_payment_failed", map[string]any{"code": ev.Object.Payment["failure_code"]})
				}
			}
		}
		return nil
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
