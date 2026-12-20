package payments

import (
	"fmt"
	"hyperlocall/internal/audit"
	"hyperlocall/internal/perms"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/notify"
	"hyperlocall/internal/upi"
)

// txnIDPattern is what we keep of a UPI app's own transaction id (shown to the store, never trusted).
var txnIDPattern = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,64}$`)

// UPIResultIn is the body of POST /v1/orders/{id}/pay/upi-result: what the customer's UPI app said
// after paying (Android returns "Status=SUCCESS&txnId=...&txnRef=...&ApprovalRefNo=..." to the app).
type UPIResultIn struct {
	// Status is success, failure, submitted (the UPI app says pending) or no_result (the app returned
	// nothing: back button, an app that gives no answer, or an iPhone).
	Status string `json:"status"`
	// TxnID is the UPI app's own transaction id.
	TxnID string `json:"txn_id"`
	// TxnRef is the reference the UPI app echoes back; it must be this payment's reference.
	TxnRef string `json:"txn_ref"`
	// UTR is the 12-digit UPI reference (ApprovalRefNo), when the UPI app gave one.
	UTR string `json:"utr"`
}

// upiResult records the UPI app's answer for the customer's waiting UPI payment and tells the store
// to check its bank app. It never marks the payment paid: only the store's confirmation
// (POST /v1/partner/payments/{id}/received), finance, or a signed bank notice does that. The customer
// types nothing: this replaces typing the UTR.
func (s *Service) upiResult(w http.ResponseWriter, r *http.Request) {
	var req UPIResultIn
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	status := strings.ToLower(strings.TrimSpace(req.Status))
	switch status {
	case "success", "failure", "submitted", "no_result":
	default:
		httpx.WriteError(w, r, httpx.BadRequest("invalid_status", "status must be success, failure, submitted or no_result"))
		return
	}
	userID := auth.MustPrincipal(r).ID
	if s.Limiter != nil && !s.Limiter.Allow(r.Context(), "upi-result:"+userID, int(s.Settings.Int("payments.utr_claims_per_hour")), time.Hour) {
		httpx.WriteError(w, r, &httpx.Error{Status: http.StatusTooManyRequests, Code: "rate_limited", Message: "Too many tries. Please wait and try again."})
		return
	}
	utr := upi.NormalizeUTR(req.UTR)
	if !upi.ValidUTR(utr) {
		utr = "" // some UPI apps give no UTR; the store still finds the amount in its bank app
	}
	txnID := strings.TrimSpace(req.TxnID)
	if !txnIDPattern.MatchString(txnID) {
		txnID = ""
	}

	message := ""
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		var paymentID, ref, payStatus, provider, code, claimed string
		var storeID *string
		var amount int64
		err := tx.QueryRow(r.Context(), `SELECT p.id::text, p.reference, p.status, p.provider, p.store_id::text, p.amount_paise, o.code, coalesce(p.claimed_utr, '')
			FROM payments p JOIN orders o ON o.id = p.order_id
			WHERE o.id::text = $1 AND o.user_id::text = $2 AND p.status IN ('created','claimed') AND p.provider IN ('upi_store','upi_platform')
			ORDER BY p.created_at DESC LIMIT 1 FOR UPDATE OF p`, r.PathValue("id"), userID).
			Scan(&paymentID, &ref, &payStatus, &provider, &storeID, &amount, &code, &claimed)
		if db.IsNoRows(err) {
			return httpx.NotFound("No UPI payment waiting for this order.")
		}
		if err != nil {
			return err
		}
		detail := map[string]any{"status": status, "by": "upi_app"}
		// The UPI app echoes our reference: another reference means the answer is not about this payment.
		if req.TxnRef != "" && !strings.EqualFold(strings.TrimSpace(req.TxnRef), ref) {
			detail["reference_mismatch"] = true
			status, utr = "no_result", ""
		}
		if utr != "" {
			if err := utrFree(r.Context(), tx, paymentID, utr, true); err != nil {
				// A number another payment already has: keep the answer but not the number.
				detail["utr_refused"] = true
				utr = ""
			}
		}
		newStatus := payStatus
		if status == "success" || status == "submitted" {
			newStatus = "claimed"
		}
		var utrArg *string
		if utr != "" && claimed == "" {
			utrArg = &utr
		}
		// A later failed or unanswered try never hides an earlier "paid" answer from the shop.
		_, err = tx.Exec(r.Context(), `UPDATE payments SET
			app_result = CASE WHEN status = 'claimed' AND $2 IN ('failure','no_result') THEN app_result ELSE $2 END,
			app_txn_id = CASE WHEN status = 'claimed' AND $2 IN ('failure','no_result') THEN app_txn_id ELSE nullif($3, '') END,
			app_result_at = now(), status = $4, claimed_utr = coalesce(claimed_utr, $5) WHERE id::text = $1`, paymentID, status, txnID, newStatus, utrArg)
		if db.IsUniqueViolation(err, "payments_claimed_utr_once") {
			return ErrUTRUsed
		}
		if err != nil {
			return err
		}
		if err := event(r.Context(), tx, paymentID, "upi_app_"+status, detail); err != nil {
			return err
		}
		if newStatus == "claimed" {
			// The order now waits the longer check window: keep its stock held that long.
			if err := s.Orders.KeepForCheck(r.Context(), tx, r.PathValue("id")); err != nil {
				return err
			}
		}
		if status == "failure" {
			message = "The UPI app says the payment failed. No money was taken. Try again or choose another way to pay."
			return nil
		}
		message = "The shop will confirm when the money shows in their bank. This usually takes a minute."
		if provider != "upi_store" || storeID == nil {
			message = "HyperLocall will confirm when the money shows in our bank."
			return nil // platform payments: finance confirms from the console
		}
		title := "Check UPI payment · " + rupeesText(amount)
		body := fmt.Sprintf("Order %s: the customer's UPI app says paid", code)
		if status == "no_result" {
			body = fmt.Sprintf("Order %s: the customer may have paid by UPI", code)
		}
		if u := utr; u != "" {
			body += " (UPI ref ending " + u[len(u)-4:] + ")"
		}
		body += ". Check your bank app, then tap Amount received."
		return s.Notify.ToStore(r.Context(), tx, *storeID, []string{"owner", "manager"}, notify.Note{Kind: "store.payment_check", Title: title, Body: body,
			Data: map[string]string{"order_id": r.PathValue("id"), "payment_id": paymentID, "screen": "order"}, Priority: notify.PriorityHigh,
			Collapse: "pay-check:" + paymentID})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"status": status, "message": message})
}

// storeNotReceived is the shop saying the UPI money is not in its bank (owner or manager only). The
// claim is cleared so the payment waits again, the customer is told to check their bank or pay again,
// and the event stays on the payment for finance. A confirmed payment cannot be undone here.
func (s *Service) storeNotReceived(w http.ResponseWriter, r *http.Request) {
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
		if pay.StoreID == nil || *pay.StoreID != p.StoreID || pay.Provider != "upi_store" || pay.OrderID == nil {
			return httpx.NotFound("Payment not found.")
		}
		if pay.Status == "paid" {
			return httpx.Conflict("already_confirmed", "This payment is already confirmed.")
		}
		if pay.Status != "created" && pay.Status != "claimed" {
			return httpx.Unprocessable("not_waiting", "This payment is not waiting for a check.")
		}
		var userID, code string
		var claimed, result *string
		if err := tx.QueryRow(r.Context(), `SELECT o.user_id::text, o.code, p.claimed_utr, p.app_result FROM payments p JOIN orders o ON o.id = p.order_id
			WHERE p.id::text = $1`, pay.ID).Scan(&userID, &code, &claimed, &result); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `UPDATE payments SET status = 'created', claimed_utr = NULL, app_result = NULL, app_txn_id = NULL,
			app_result_at = NULL WHERE id::text = $1`, pay.ID); err != nil {
			return err
		}
		detail := map[string]any{"by": "store"}
		if claimed != nil {
			detail["claimed_utr"] = *claimed
		}
		if result != nil {
			detail["app_result"] = *result
		}
		if err := event(r.Context(), tx, pay.ID, "store_not_received", detail); err != nil {
			return err
		}
		if err := audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "payment_not_received", Entity: "payment", EntityID: pay.ID}); err != nil {
			return err
		}
		return s.Notify.Send(r.Context(), tx, userID, "customer", notify.Note{Kind: "order.payment_not_received",
			Title: "The shop has not received your UPI payment",
			Body:  fmt.Sprintf("Order %s: %s has not reached the shop. If money left your account, your bank returns it, usually within 3 working days. You can pay again from the order page.", code, rupeesText(pay.AmountPaise)),
			Data:  map[string]string{"order_id": *pay.OrderID, "screen": "pay"}, Priority: notify.PriorityHigh, Collapse: "pay-check:" + pay.ID})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
