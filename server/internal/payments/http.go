package payments

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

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
	mux.Handle("POST /v1/orders/{id}/pay/utr", c(http.HandlerFunc(s.claimUTR)))
	mux.Handle("POST /v1/orders/{id}/pay/razorpay", c(http.HandlerFunc(s.razorpayReturn)))
	mux.Handle("PUT /v1/orders/{id}/refund-upi", c(http.HandlerFunc(s.refundVPA)))

	p := tokens.Require([]string{auth.KindPartner})
	mux.Handle("POST /v1/partner/payments/{id}/received", p(http.HandlerFunc(s.storeConfirm)))
	mux.Handle("POST /v1/partner/credits/topup", p(http.HandlerFunc(s.topupIntent)))

	finance := tokens.Require([]string{auth.KindAdmin}, auth.RoleFinance)
	mux.Handle("POST /v1/admin/payments/{id}/confirm", finance(http.HandlerFunc(s.financeConfirm)))

	mux.HandleFunc("POST /v1/webhooks/bank", s.bankCallback)
	mux.HandleFunc("POST /v1/webhooks/razorpay", s.razorpayWebhook)
	mux.HandleFunc("POST /v1/dev/payments/{reference}/pay", s.fakePay)
}

// intent creates (or returns) the payment for one of the caller's orders: a fixed-amount UPI link to
// the store's UPI ID, or a Razorpay order made with the server's amount.
func (s *Service) intent(w http.ResponseWriter, r *http.Request) {
	userID := auth.MustPrincipal(r).ID
	var out map[string]any
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		var storeID, method, status, code, vpa, payee string
		var total int64
		err := tx.QueryRow(r.Context(), `SELECT o.store_id::text, o.payment_method, o.status, o.code, o.total_paise, s.upi_vpa, s.upi_payee_name
			FROM orders o JOIN stores s ON s.id = o.store_id WHERE o.id::text = $1 AND o.user_id::text = $2 FOR UPDATE OF o`, r.PathValue("id"), userID).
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
		var existing Payment
		err = tx.QueryRow(r.Context(), `SELECT id::text, reference, provider, gateway_order_id FROM payments WHERE order_id::text = $1 AND status IN ('created','claimed')`,
			r.PathValue("id")).Scan(&existing.ID, &existing.Reference, &existing.Provider, &existing.GatewayOrderID)
		if err != nil && !db.IsNoRows(err) {
			return err
		}
		ref, gatewayID := existing.Reference, existing.GatewayOrderID
		if db.IsNoRows(err) {
			ref = upi.NewReference("HLO")
			provider := method
			if method == "razorpay" {
				if s.Gateway == nil {
					return httpx.Unprocessable("cards_unavailable", "Card payments are not set up yet.")
				}
				id, err := s.Gateway.CreateOrder(r.Context(), total, ref)
				if err != nil {
					return &httpx.Error{Status: 503, Code: "gateway_unavailable", Message: "Card payments are not answering. Try UPI or try again."}
				}
				gatewayID = &id
			}
			if _, err := tx.Exec(r.Context(), `INSERT INTO payments (kind, order_id, store_id, provider, reference, amount_paise, payee_vpa, gateway_order_id)
				VALUES ('order', $1, $2, $3, $4, $5, $6, $7)`, r.PathValue("id"), storeID, provider, ref, total, vpa, gatewayID); err != nil {
				return err
			}
		}
		out = map[string]any{"reference": ref, "amount_paise": total, "method": method}
		if method == "razorpay" {
			out["razorpay_order_id"], out["razorpay_key_id"] = gatewayID, s.Settings.Text("payments.razorpay_key_id")
			return nil
		}
		link, err := upi.Link(upi.LinkParams{PayeeVPA: vpa, PayeeName: payee, Reference: ref, Note: "Order " + code, AmountPaise: total, MCC: upi.MCCGrocery})
		if err != nil {
			return httpx.Unprocessable("store_upi_missing", "This store cannot take UPI right now.")
		}
		out["upi_link"] = link
		return nil
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// claimUTR records the UPI transaction number the customer sees in their app. It does not confirm
// the payment: the store (or finance) checks it against their bank. Body: {"utr":"123456789012"}.
func (s *Service) claimUTR(w http.ResponseWriter, r *http.Request) {
	var req struct {
		UTR string `json:"utr"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if !upi.ValidUTR(strings.TrimSpace(req.UTR)) {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_utr", "A UPI transaction number has 12 digits."))
		return
	}
	tag, err := s.Pool.Exec(r.Context(), `UPDATE payments p SET claimed_utr = $3, status = 'claimed' FROM orders o
		WHERE p.order_id = o.id AND o.id::text = $1 AND o.user_id::text = $2 AND p.status IN ('created','claimed')`,
		r.PathValue("id"), auth.MustPrincipal(r).ID, strings.TrimSpace(req.UTR))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.WriteError(w, r, httpx.NotFound("No payment waiting for this order."))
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

// financeConfirm is finance entering the UTR from the bank statement. Body: {"utr":"...","amount_paise":12300}.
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
		if !upi.ValidUTR(req.UTR) {
			return httpx.Unprocessable("bad_utr", "Enter the 12-digit UTR from the bank statement.")
		}
		if err := s.confirm(r.Context(), tx, pay, "finance", a.ID, req.UTR, req.AmountPaise, ""); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "confirm_payment", Entity: "payment",
			EntityID: pay.ID, Details: map[string]any{"utr": req.UTR, "amount_paise": req.AmountPaise}})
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
	var req struct {
		AmountPaise int64 `json:"amount_paise"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if req.AmountPaise < s.Settings.Int("vendor.topup_min_paise") || req.AmountPaise > s.Settings.Int("vendor.topup_max_paise") {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_amount", "Top up between the minimum and the maximum shown."))
		return
	}
	vpa := s.Settings.Text("payments.platform_vpa")
	ref := upi.NewReference("HLT")
	var id string
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `INSERT INTO payments (kind, store_id, provider, reference, amount_paise, payee_vpa) VALUES ('topup', $1, 'upi_platform', $2, $3, $4)
			RETURNING id::text`, p.StoreID, ref, req.AmountPaise, vpa).Scan(&id); err != nil {
			return err
		}
		_, err := tx.Exec(r.Context(), `INSERT INTO credit_topups (store_id, payment_id, amount_paise) VALUES ($1, $2, $3)`, p.StoreID, id, req.AmountPaise)
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out := map[string]any{"reference": ref, "amount_paise": req.AmountPaise}
	if link, err := upi.Link(upi.LinkParams{PayeeVPA: vpa, PayeeName: s.Settings.Text("payments.platform_payee_name"), Reference: ref,
		Note: "Platform credits", AmountPaise: req.AmountPaise, MCC: upi.MCCServices}); err == nil {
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
