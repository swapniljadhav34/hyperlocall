package payments

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/perms"
	"hyperlocall/internal/upi"
)

// Routes registers the payment endpoints.
func (s *Service) Routes(mux *http.ServeMux, tokens *auth.Tokens) {
	c := tokens.Require([]string{auth.KindCustomer})
	mux.Handle("POST /v1/orders/{id}/pay", c(http.HandlerFunc(s.intent)))
	mux.Handle("POST /v1/orders/{id}/pay/utr", c(http.HandlerFunc(s.claimUTR))) // older apps; the app now sends the UPI app's answer
	mux.Handle("POST /v1/orders/{id}/pay/upi-result", c(http.HandlerFunc(s.upiResult)))
	mux.Handle("POST /v1/orders/{id}/pay/razorpay", c(http.HandlerFunc(s.razorpayReturn)))
	mux.Handle("PUT /v1/orders/{id}/refund-upi", c(http.HandlerFunc(s.refundVPA)))

	p := tokens.Require([]string{auth.KindPartner})
	mux.Handle("POST /v1/partner/payments/{id}/received", p(http.HandlerFunc(s.storeConfirm)))
	mux.Handle("POST /v1/partner/payments/{id}/not-received", p(http.HandlerFunc(s.storeNotReceived)))
	mux.Handle("POST /v1/partner/credits/topup", p(http.HandlerFunc(s.topupIntent)))
	mux.Handle("GET /v1/partner/credits", p(http.HandlerFunc(s.storeCredits)))

	pilot := tokens.Require([]string{auth.KindPilot})
	mux.Handle("GET /v1/pilot/credits", pilot(http.HandlerFunc(s.pilotCredits)))
	mux.Handle("POST /v1/pilot/credits/topup", pilot(http.HandlerFunc(s.pilotTopupIntent)))

	finance := tokens.Require([]string{auth.KindAdmin}, auth.RoleFinance)
	mux.Handle("POST /v1/admin/payments/{id}/confirm", finance(http.HandlerFunc(s.financeConfirm)))
	// Brands have no login: finance starts a wallet top-up for a brand and sends it the UPI link.
	mux.Handle("POST /v1/admin/brands/{id}/wallet/topup", finance(http.HandlerFunc(s.brandTopupIntent)))

	mux.HandleFunc("POST /v1/webhooks/bank", s.bankCallback)
	mux.HandleFunc("POST /v1/webhooks/razorpay", s.razorpayWebhook)
	mux.HandleFunc("POST /v1/webhooks/zoho", s.zohoWebhook)
	mux.HandleFunc("GET /v1/pay/zoho/{ref}", s.zohoOpen)
	mux.HandleFunc("POST /v1/pay/zoho/{ref}/done", s.zohoDone)
	// Hosted checkout in the browser (signed link, no sign-in): see checkout.go.
	mux.HandleFunc("GET /v1/pay/razorpay/{ref}", s.checkoutOpen)
	mux.HandleFunc("GET /v1/pay/razorpay/{ref}/done", s.checkoutDone)
	mux.HandleFunc("POST /v1/pay/razorpay/{ref}/done", s.checkoutDone)
	mux.HandleFunc("POST /v1/dev/payments/{reference}/pay", s.fakePay)
}

// intent creates (or returns) the payment for one of the caller's orders: a fixed-amount UPI link to
// the store's UPI ID, or a Razorpay order made with the server's amount. The Razorpay call is made
// between two short transactions, never while a database row is locked.
func (s *Service) intent(w http.ResponseWriter, r *http.Request) {
	userID, orderID := auth.MustPrincipal(r).ID, r.PathValue("id")
	var out map[string]any
	var paymentID, ref string
	var total int64
	needGatewayOrder := false
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		var storeID, method, status, code, vpa, payee string
		err := tx.QueryRow(r.Context(), `SELECT coalesce(o.store_id::text, ''), o.payment_method, o.status, o.code, o.total_paise,
			coalesce(s.upi_vpa, ''), coalesce(s.upi_payee_name, '')
			FROM orders o LEFT JOIN stores s ON s.id = o.store_id WHERE o.id::text = $1 AND o.user_id::text = $2 FOR UPDATE OF o`, orderID, userID).
			Scan(&storeID, &method, &status, &code, &total, &vpa, &payee)
		if db.IsNoRows(err) {
			return httpx.NotFound("Order not found.")
		}
		if err != nil {
			return err
		}
		if status != "payment_pending" {
			return httpx.Conflict("not_awaiting_payment", "This order is not waiting for payment.")
		}
		if method == "razorpay" && storeID != "" && !s.Settings.Bool("payments.allow_platform_collection_for_retail") {
			return httpx.Unprocessable("cards_unavailable", "Card payments are switched off. Pay the store by UPI instead.")
		}
		if method == "zoho" && !s.Zoho.Ready() {
			return httpx.Unprocessable("online_unavailable", "Online payment is switched off. Pay the shop by UPI instead.")
		}
		mcc := upi.MCCGrocery
		if method == "upi_platform" {
			// A platform service (a parcel) is paid to the platform's own UPI ID.
			vpa, payee, mcc = s.Settings.Text("payments.platform_vpa"), s.Settings.Text("payments.platform_payee_name"), upi.MCCServices
		}
		var gatewayID *string
		err = tx.QueryRow(r.Context(), `SELECT id::text, reference, gateway_order_id FROM payments WHERE order_id::text = $1 AND status IN ('created','claimed')`,
			orderID).Scan(&paymentID, &ref, &gatewayID)
		if db.IsNoRows(err) {
			ref = upi.NewReference("HLO")
			err = tx.QueryRow(r.Context(), `INSERT INTO payments (kind, order_id, store_id, provider, reference, amount_paise, payee_vpa)
				VALUES ('order', $1, nullif($2, '')::uuid, $3, $4, $5, $6) RETURNING id::text`, orderID, storeID, method, ref, total, vpa).Scan(&paymentID)
		}
		if err != nil {
			return err
		}
		out = map[string]any{"reference": ref, "amount_paise": total, "method": method}
		if method == "zoho" {
			// The customer app opens Zoho's pay page in the browser; the session is made when it opens.
			out["checkout_url"] = s.zohoURL(ref)
			return nil
		}
		if method == "razorpay" {
			if gatewayID == nil {
				needGatewayOrder = true // asked for after this transaction ends
			} else {
				out["razorpay_order_id"] = *gatewayID
			}
			out["razorpay_key_id"] = s.Settings.Text("payments.razorpay_key_id")
			// The customer app opens this in the browser (no card SDK in the app).
			out["checkout_url"] = s.checkoutURL(ref)
			return nil
		}
		link, err := upi.Link(upi.LinkParams{PayeeVPA: vpa, PayeeName: payee, Reference: ref, Note: "Order " + code, AmountPaise: total, MCC: mcc})
		if err != nil {
			return httpx.Unprocessable("store_upi_missing", "UPI cannot be taken for this order right now.")
		}
		out["upi_link"] = link
		return nil
	})
	if err == nil && needGatewayOrder {
		out["razorpay_order_id"], err = s.gatewayOrder(r, paymentID, total, ref)
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// gatewayOrder asks Razorpay for an order (outside any transaction) and stores its id on the payment.
// When two requests race, the first stored id wins and both answer with it; the other Razorpay order
// is simply never paid.
func (s *Service) gatewayOrder(r *http.Request, paymentID string, total int64, ref string) (string, error) {
	if s.Gateway == nil {
		return "", httpx.Unprocessable("cards_unavailable", "Card payments are not set up yet.")
	}
	id, err := s.Gateway.CreateOrder(r.Context(), total, ref)
	if err != nil {
		return "", &httpx.Error{Status: 503, Code: "gateway_unavailable", Message: "Card payments are not answering. Try UPI or try again."}
	}
	var stored string
	err = s.Pool.QueryRow(r.Context(), `UPDATE payments SET gateway_order_id = coalesce(gateway_order_id, $2) WHERE id::text = $1 RETURNING gateway_order_id`,
		paymentID, id).Scan(&stored)
	return stored, err
}

// claimUTR records the UPI transaction number the customer sees in their app after paying the
// store's (or the platform's) UPI ID. It does not confirm the payment: the order stays waiting for
// payment until the store taps "money received", finance checks the bank statement, or the bank
// callback arrives. A UTR backs one payment only: one already claimed or used elsewhere is refused
// (409 utr_used). Sending the same UTR again for the same payment changes nothing.
// Body: {"utr":"123456789012"} (spaces and dashes are ignored).
func (s *Service) claimUTR(w http.ResponseWriter, r *http.Request) {
	var req struct {
		UTR string `json:"utr"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	userID := auth.MustPrincipal(r).ID
	// Typing UTRs is rate-limited per customer, so nobody can probe which numbers are taken.
	if s.Limiter != nil && !s.Limiter.Allow(r.Context(), "utr:"+userID, int(s.Settings.Int("payments.utr_claims_per_hour")), time.Hour) {
		httpx.WriteError(w, r, &httpx.Error{Status: http.StatusTooManyRequests, Code: "rate_limited", Message: "Too many tries. Please wait and try again."})
		return
	}
	utr := upi.NormalizeUTR(req.UTR)
	if !upi.ValidUTR(utr) {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_utr", "A UPI transaction number has 12 digits."))
		return
	}
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		var paymentID string
		err := tx.QueryRow(r.Context(), `SELECT p.id::text FROM payments p JOIN orders o ON o.id = p.order_id
			WHERE o.id::text = $1 AND o.user_id::text = $2 AND p.status IN ('created','claimed') AND p.provider IN ('upi_store','upi_platform')
			ORDER BY p.created_at DESC LIMIT 1 FOR UPDATE OF p`, r.PathValue("id"), userID).Scan(&paymentID)
		if db.IsNoRows(err) {
			return httpx.NotFound("No UPI payment waiting for this order.")
		}
		if err != nil {
			return err
		}
		if err := utrFree(r.Context(), tx, paymentID, utr, true); err != nil {
			return err
		}
		_, err = tx.Exec(r.Context(), `UPDATE payments SET claimed_utr = $2, status = 'claimed' WHERE id::text = $1`, paymentID, utr)
		if db.IsUniqueViolation(err, "payments_claimed_utr_once") {
			return ErrUTRUsed
		}
		if err != nil {
			return err
		}
		if err := s.Orders.KeepForCheck(r.Context(), tx, r.PathValue("id")); err != nil {
			return err
		}
		return event(r.Context(), tx, paymentID, "utr_claimed", map[string]any{"by": "customer"})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"status": "claimed", "message": "The store will confirm when the money reaches them."})
}

// storeConfirm is the store saying the money reached its own UPI account (only for payments to
// that store: owner or manager).
func (s *Service) storeConfirm(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	if err := perms.RequireManage(p); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		pay, err := lockPayment(r.Context(), tx, "id::text", r.PathValue("id"))
		if err != nil {
			return err
		}
		if pay.StoreID == nil || *pay.StoreID != p.StoreID || (pay.Provider != "upi_store" && pay.Provider != "upi_at_door") {
			return httpx.NotFound("Payment not found.")
		}
		var claimed *string
		_ = tx.QueryRow(r.Context(), `SELECT claimed_utr FROM payments WHERE id::text = $1`, pay.ID).Scan(&claimed)
		utr := ""
		if claimed != nil {
			utr = *claimed
		}
		if err := s.confirm(r.Context(), tx, pay, "store", p.ID, utr, pay.AmountPaise, ""); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "confirm_payment", Entity: "payment", EntityID: pay.ID})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// financeConfirm is finance confirming a payment against the bank statement. Body:
// {"utr":"...","amount_paise":12300}. Both may be left out (1-tap) when the payer already typed a UTR:
// the claimed UTR and the payment's own amount are used, and the audit log says so.
func (s *Service) financeConfirm(w http.ResponseWriter, r *http.Request) {
	a := auth.MustPrincipal(r)
	var req struct {
		UTR         string `json:"utr"`
		AmountPaise int64  `json:"amount_paise"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		pay, err := lockPayment(r.Context(), tx, "id::text", r.PathValue("id"))
		if err != nil {
			return err
		}
		utr, oneTap := upi.NormalizeUTR(req.UTR), false
		if utr == "" {
			var claimed *string
			if err := tx.QueryRow(r.Context(), `SELECT claimed_utr FROM payments WHERE id::text = $1`, pay.ID).Scan(&claimed); err != nil {
				return err
			}
			if claimed != nil {
				utr, oneTap = *claimed, true
			}
		}
		if !upi.ValidUTR(utr) {
			return httpx.Unprocessable("bad_utr", "Enter the 12-digit UTR from the bank statement.")
		}
		amount := req.AmountPaise
		if amount == 0 {
			amount = pay.AmountPaise
		}
		if err := s.confirm(r.Context(), tx, pay, "finance", a.ID, utr, amount, ""); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "confirm_payment", Entity: "payment",
			EntityID: pay.ID, Details: map[string]any{"utr": utr, "amount_paise": amount, "one_tap": oneTap, "amount_given": req.AmountPaise != 0}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// readBody reads a webhook's raw body (at most 64 KB): signatures are checked over these exact bytes.
func readBody(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	return io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
}

// bankCallback is the signed payment notice for the platform's UPI ID.
func (s *Service) bankCallback(w http.ResponseWriter, r *http.Request) {
	body, err := readBody(w, r)
	if err != nil {
		httpx.WriteError(w, r, httpx.BadRequest("bad_body", "Unreadable body."))
		return
	}
	cb, err := upi.Verify(r, body, s.Settings.Secret("payments.bank_callback_secret"))
	if err != nil {
		httpx.WriteError(w, r, httpx.Unauthorized("Callback refused."))
		return
	}
	err = db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		pay, err := lockPayment(r.Context(), tx, "reference", cb.Reference)
		if err != nil {
			return err
		}
		if pay.Provider != "upi_platform" {
			return httpx.NotFound("Payment not found.")
		}
		if cb.Failed() {
			_, err := tx.Exec(r.Context(), `UPDATE payments SET status = 'failed' WHERE id::text = $1 AND status IN ('created','claimed')`, pay.ID)
			return err
		}
		if !cb.Paid() {
			return nil
		}
		return s.confirm(r.Context(), tx, pay, "bank", "", cb.UTR, cb.AmountPaise, cb.PayerVPA)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// razorpayReturn is Razorpay Checkout's answer, passed on by the app; its signature is checked.
func (s *Service) razorpayReturn(w http.ResponseWriter, r *http.Request) {
	var req struct {
		OrderID   string `json:"razorpay_order_id"`
		PaymentID string `json:"razorpay_payment_id"`
		Signature string `json:"razorpay_signature"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if !VerifyRazorpaySignature(s.Settings.Secret("payments.razorpay_key_secret"), req.OrderID, req.PaymentID, req.Signature) {
		httpx.WriteError(w, r, httpx.Unauthorized("The payment could not be verified."))
		return
	}
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		pay, err := lockPayment(r.Context(), tx, "gateway_order_id", req.OrderID)
		if err != nil {
			return err
		}
		var owner string
		if pay.OrderID == nil || *pay.OrderID != r.PathValue("id") {
			return errNotThisPayment
		}
		if err := tx.QueryRow(r.Context(), `SELECT user_id::text FROM orders WHERE id::text = $1`, *pay.OrderID).Scan(&owner); err != nil || owner != auth.MustPrincipal(r).ID {
			return httpx.NotFound("Payment not found.")
		}
		if _, err := tx.Exec(r.Context(), `UPDATE payments SET gateway_payment_id = $2 WHERE id::text = $1 AND gateway_payment_id IS NULL`, pay.ID, req.PaymentID); err != nil {
			return err
		}
		return s.confirm(r.Context(), tx, pay, "gateway", req.PaymentID, "", pay.AmountPaise, "")
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// razorpayWebhook handles Razorpay's server-to-server events: signature over the raw body, each
// event id once, the amount checked against our own payment.
func (s *Service) razorpayWebhook(w http.ResponseWriter, r *http.Request) {
	body, err := readBody(w, r)
	if err != nil {
		httpx.WriteError(w, r, httpx.BadRequest("bad_body", "Unreadable body."))
		return
	}
	if !VerifyRazorpayWebhook(s.Settings.Secret("payments.razorpay_webhook_secret"), body, r.Header.Get("X-Razorpay-Signature")) {
		httpx.WriteError(w, r, httpx.Unauthorized("Webhook refused."))
		return
	}
	var ev struct {
		Event   string `json:"event"`
		Payload struct {
			Payment struct {
				Entity struct {
					ID      string `json:"id"`
					OrderID string `json:"order_id"`
					Amount  int64  `json:"amount"`
				} `json:"entity"`
			} `json:"payment"`
		} `json:"payload"`
	}
	if json.Unmarshal(body, &ev) != nil {
		httpx.WriteError(w, r, httpx.BadRequest("bad_body", "Unreadable event."))
		return
	}
	eventID := r.Header.Get("X-Razorpay-Event-Id")
	if eventID == "" || len(eventID) > 100 {
		httpx.WriteError(w, r, httpx.BadRequest("no_event_id", "Missing event id."))
		return
	}
	err = db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(r.Context(), `INSERT INTO webhook_events (provider, event_id) VALUES ('razorpay', $1) ON CONFLICT DO NOTHING`, eventID)
		if err != nil || tag.RowsAffected() == 0 {
			return err // seen before: nothing to do
		}
		if ev.Event != "payment.captured" {
			return nil
		}
		e := ev.Payload.Payment.Entity
		pay, err := lockPayment(r.Context(), tx, "gateway_order_id", e.OrderID)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `UPDATE payments SET gateway_payment_id = coalesce(gateway_payment_id, $2) WHERE id::text = $1`, pay.ID, e.ID); err != nil {
			return err
		}
		return s.confirm(r.Context(), tx, pay, "gateway", e.ID, "", e.Amount, "")
	})
	if errors.Is(err, ErrAmount) {
		httpx.WriteError(w, r, err)
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// fakePay confirms a payment in the fake payments mode (tests and staging). Production refuses it.
func (s *Service) fakePay(w http.ResponseWriter, r *http.Request) {
	if s.Settings.IsProduction() || s.Settings.Text("payments.provider") != "fake" {
		httpx.WriteError(w, r, httpx.NotFound("No such endpoint."))
		return
	}
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		pay, err := lockPayment(r.Context(), tx, "reference", r.PathValue("reference"))
		if err != nil {
			return err
		}
		return s.confirm(r.Context(), tx, pay, "fake", "", upi.FakeUTR(), pay.AmountPaise, "")
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// topupIntent starts a prepaid-credit top-up for the caller's store (owner only: a money decision).
// Body: {"amount_paise": 100000}.
func (s *Service) topupIntent(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	if err := perms.RequireOwner(p, "buy platform credits"); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	s.startTopup(w, r, topupFor{kind: "topup", storeID: p.StoreID, minKey: "vendor.topup_min_paise", maxKey: "vendor.topup_max_paise", note: "Platform credits"})
}

// storeCredits shows the current store's prepaid tokens: the balance and dues (the ledger's
// mirror on the store), the top-up limits, and the last 20 top-ups with their status. A top-up
// counts only once the bank callback or finance confirms it, so a pending one adds nothing yet.
func (s *Service) storeCredits(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	if p.StoreID == "" {
		httpx.WriteError(w, r, httpx.Forbidden("Choose a store first."))
		return
	}
	var credit, dues int64
	if err := s.Pool.QueryRow(r.Context(), `SELECT credit_paise, dues_paise FROM stores WHERE id::text = $1`, p.StoreID).Scan(&credit, &dues); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	rows, err := s.Pool.Query(r.Context(), `SELECT t.id::text, t.amount_paise, t.status, t.created_at, p.reference
		FROM credit_topups t JOIN payments p ON p.id = t.payment_id WHERE t.store_id::text = $1 ORDER BY t.created_at DESC LIMIT 20`, p.StoreID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	type topup struct {
		ID          string    `json:"id"`
		AmountPaise int64     `json:"amount_paise"`
		Status      string    `json:"status"`
		CreatedAt   time.Time `json:"created_at"`
		Reference   string    `json:"reference"`
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (topup, error) {
		var t topup
		return t, row.Scan(&t.ID, &t.AmountPaise, &t.Status, &t.CreatedAt, &t.Reference)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"credit_paise": credit, "dues_paise": dues,
		"topup_min_paise": s.Settings.Int("vendor.topup_min_paise"), "topup_max_paise": s.Settings.Int("vendor.topup_max_paise"), "topups": list})
}

// pilotCredits is the pilot's dispatch tokens: the balance, what is held for jobs being carried, what
// is free, the fee one delivered job uses (return legs use none), the least free tokens to keep, the
// top-up limits and the last 20 top-ups. A pilot whose free tokens are below one job's fee plus the
// minimum is not offered paid jobs (dispatch checks the same numbers).
func (s *Service) pilotCredits(w http.ResponseWriter, r *http.Request) {
	id := auth.MustPrincipal(r).ID
	var credit, held int64
	err := s.Pool.QueryRow(r.Context(), `SELECT p.credit_paise, coalesce((SELECT sum(h.amount_paise) FROM token_holds h
		WHERE h.holder_kind = 'pilot' AND h.holder_id = p.user_id AND h.status = 'held'), 0)::bigint FROM pilots p WHERE p.user_id::text = $1`, id).Scan(&credit, &held)
	if db.IsNoRows(err) {
		httpx.WriteError(w, r, httpx.NotFound("Pilot not found."))
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	rows, err := s.Pool.Query(r.Context(), `SELECT t.id::text, t.amount_paise, t.status, t.created_at, p.reference
		FROM credit_topups t JOIN payments p ON p.id = t.payment_id WHERE t.pilot_id::text = $1 ORDER BY t.created_at DESC LIMIT 20`, id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	type topup struct {
		ID          string    `json:"id"`
		AmountPaise int64     `json:"amount_paise"`
		Status      string    `json:"status"`
		CreatedAt   time.Time `json:"created_at"`
		Reference   string    `json:"reference"`
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (topup, error) {
		var t topup
		return t, row.Scan(&t.ID, &t.AmountPaise, &t.Status, &t.CreatedAt, &t.Reference)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if list == nil {
		list = []topup{}
	}
	fee, minimum := max(s.Settings.Int("pilots.token_fee_paise"), 0), s.Settings.Int("pilots.min_credit_paise")
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"credit_paise": credit, "held_paise": held, "free_paise": credit - held,
		"fee_per_job_paise": fee, "min_credit_paise": minimum, "low": fee > 0 && credit-held-fee < minimum,
		"topup_min_paise": s.Settings.Int("pilots.topup_min_paise"), "topup_max_paise": s.Settings.Int("pilots.topup_max_paise"), "topups": list})
}

// pilotTopupIntent starts a token top-up for the calling pilot (approved pilots only). Body:
// {"amount_paise": 20000}. Tokens count only after a trusted confirmation (bank callback or the UTR
// entered by finance), exactly like a store's credits.
func (s *Service) pilotTopupIntent(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var approved bool
	if err := s.Pool.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM pilots WHERE user_id::text = $1 AND onboarding = 'approved')`, p.ID).Scan(&approved); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if !approved {
		httpx.WriteError(w, r, httpx.Forbidden("Tokens can be bought once your pilot account is approved."))
		return
	}
	s.startTopup(w, r, topupFor{kind: "pilot_topup", pilotID: p.ID, minKey: "pilots.topup_min_paise", maxKey: "pilots.topup_max_paise", note: "Pilot tokens"})
}

// brandTopupIntent starts a brand wallet top-up (admin acting for the brand). Body:
// {"amount_paise":N}. The brand needs an active brand account.
func (s *Service) brandTopupIntent(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathInt64(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var active bool
	if err := s.Pool.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM brand_accounts WHERE brand_id = $1 AND status = 'active')`, id).Scan(&active); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if !active {
		httpx.WriteError(w, r, httpx.Unprocessable("no_brand_account", "Open an active brand account for this brand first."))
		return
	}
	s.startTopup(w, r, topupFor{kind: "brand_topup", brandID: &id, minKey: "brands.topup_min_paise", maxKey: "brands.topup_max_paise", note: "Brand wallet"})
}

// topupFor says who is buying tokens and within which limits.
type topupFor struct {
	// kind is the payment kind: "topup" (a store), "pilot_topup" or "brand_topup".
	kind string
	// storeID, pilotID or brandID is the buyer (exactly one is set).
	storeID, pilotID string
	brandID          *int64
	// minKey and maxKey name the settings with the smallest and largest top-up.
	minKey, maxKey string
	// note is shown in the UPI app.
	note string
}

// startTopup records a top-up payment to the platform's UPI ID and answers with its reference and a
// fixed-amount UPI link. Nothing is credited here: see confirm.
func (s *Service) startTopup(w http.ResponseWriter, r *http.Request, f topupFor) {
	var req struct {
		AmountPaise int64 `json:"amount_paise"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if req.AmountPaise < s.Settings.Int(f.minKey) || req.AmountPaise > s.Settings.Int(f.maxKey) {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_amount", "Top up between the minimum and the maximum shown."))
		return
	}
	// nullable turns "" into SQL NULL for the buyer column that is not used.
	nullable := func(v string) *string {
		if v == "" {
			return nil
		}
		return &v
	}
	vpa := s.Settings.Text("payments.platform_vpa")
	ref := upi.NewReference("HLT")
	var id string
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `INSERT INTO payments (kind, store_id, pilot_id, brand_id, provider, reference, amount_paise, payee_vpa)
			VALUES ($1, $2, $3, $4, 'upi_platform', $5, $6, $7) RETURNING id::text`,
			f.kind, nullable(f.storeID), nullable(f.pilotID), f.brandID, ref, req.AmountPaise, vpa).Scan(&id); err != nil {
			return err
		}
		_, err := tx.Exec(r.Context(), `INSERT INTO credit_topups (store_id, pilot_id, brand_id, payment_id, amount_paise) VALUES ($1, $2, $3, $4, $5)`,
			nullable(f.storeID), nullable(f.pilotID), f.brandID, id, req.AmountPaise)
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out := map[string]any{"reference": ref, "amount_paise": req.AmountPaise}
	if link, err := upi.Link(upi.LinkParams{PayeeVPA: vpa, PayeeName: s.Settings.Text("payments.platform_payee_name"), Reference: ref,
		Note: f.note, AmountPaise: req.AmountPaise, MCC: upi.MCCServices}); err == nil {
		out["upi_link"] = link
	}
	httpx.WriteJSON(w, http.StatusCreated, out)
}

// refundVPA records the UPI ID a refund should go to when it cannot go back to the source. Body:
// {"vpa":"name@bank"}. It is sealed; only a hint is kept in the clear.
func (s *Service) refundVPA(w http.ResponseWriter, r *http.Request) {
	var req struct {
		VPA string `json:"vpa"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	vpa := strings.TrimSpace(req.VPA)
	if !upi.ValidVPA(vpa) {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_upi", "Enter a UPI ID like name@okicici."))
		return
	}
	sealed, err := s.Box.Seal(vpa)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	at := strings.IndexByte(vpa, '@')
	hint := vpa[:min(2, at)] + "•••" + vpa[at:]
	tag, err := s.Pool.Exec(r.Context(), `INSERT INTO refund_destinations (order_id, vpa_sealed, vpa_hint)
		SELECT id, $3, $4 FROM orders WHERE id::text = $1 AND user_id::text = $2
		ON CONFLICT (order_id) DO UPDATE SET vpa_sealed = EXCLUDED.vpa_sealed, vpa_hint = EXCLUDED.vpa_hint`,
		r.PathValue("id"), auth.MustPrincipal(r).ID, sealed, hint)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.WriteError(w, r, httpx.NotFound("Order not found."))
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"refund_to": hint})
}
