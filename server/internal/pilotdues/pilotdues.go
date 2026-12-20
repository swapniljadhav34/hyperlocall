// Package pilotdues records what a store or a customer owes a pilot directly (MASTER_PROMPT 5.20
// step 2b, DECISIONS T46). HyperLocall never pays a pilot and never touches this money: the payer
// pays the pilot by cash or by the pilot's own UPI ID, and the pilot marks it received. The record
// exists so that nobody can quietly skip paying a pilot:
//   - a store with a due older than the grace period cannot accept new orders;
//   - a customer with an open due cannot choose to pay at the door.
//
// Dues are made for: a delivery fee the store waived (store-funded free delivery, paid at pickup),
// the trip back with refused goods (store), and a ride to the store that was cancelled (whoever
// cancelled). The customer's normal fare and tip are paid at the door and are on the order itself.
package pilotdues

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/settings"
	"hyperlocall/internal/upi"
)

// Who pays (pilot_direct_dues.payer_kind).
const (
	PayerStore    = "store"
	PayerCustomer = "customer"
)

// Why the pilot is owed (pilot_direct_dues.reason).
const (
	ReasonFreeDelivery  = "free_delivery"
	ReasonTripBack      = "trip_back"
	ReasonCancelledRide = "cancelled_ride"
	// ReasonReturnPickup is a return pickup leg: the store pays for its own fault (wrong, damaged,
	// defective, missing part) on the Return OTP; the customer pays at pickup for their own choice.
	ReasonReturnPickup = "return_pickup"
	// ReasonRTO is a parcel taken back to its sender (receiver unreachable or refused).
	ReasonRTO = "rto"
	// ReasonRefusedAtDoor is the door charge (when switched on) for a goods order refused at the
	// door: the store pays it from the prepaid money it kept, the customer when nothing was paid.
	ReasonRefusedAtDoor = "refused_at_door"
)

// init registers the setting for how long a store may take to pay a pilot.
func init() {
	settings.Register(settings.Def{Key: "pilots.due_grace_hours", Group: "Pilot tokens", Kind: settings.KindNumber, Unit: "hours",
		Default: "24", Min: 1, Max: 168, Label: "A store must pay a pilot within",
		Help: "A store that still owes a pilot after this long cannot accept new orders until the pilot marks the money received."})
}

// Owe records that a store (payerID = store id) or a customer (payerID = user id) owes a pilot for
// an order. Nothing is recorded for a zero amount or a missing pilot. Recording twice for the same
// order and reason changes nothing. Runs inside the caller's transaction.
func Owe(ctx context.Context, tx pgx.Tx, orderID, pilotID, payerKind, payerID, reason string, amountPaise int64) error {
	if amountPaise <= 0 || pilotID == "" || payerID == "" {
		return nil
	}
	var storeID, userID *string
	switch payerKind {
	case PayerStore:
		storeID = &payerID
	case PayerCustomer:
		userID = &payerID
	default:
		return fmt.Errorf("unknown payer kind %q", payerKind)
	}
	_, err := tx.Exec(ctx, `INSERT INTO pilot_direct_dues (order_id, pilot_id, payer_kind, store_id, user_id, reason, amount_paise)
		VALUES ($1, $2, $3, $4, $5, $6, $7) ON CONFLICT (order_id, reason) WHERE return_id IS NULL DO NOTHING`,
		orderID, pilotID, payerKind, storeID, userID, reason, amountPaise)
	return err
}

// OweForReturn records what a return pickup leg owes its pilot (one due per return; recording twice
// changes nothing). Return legs never hold or use pilot dispatch tokens.
func OweForReturn(ctx context.Context, tx pgx.Tx, orderID, returnID, pilotID, payerKind, payerID string, amountPaise int64) error {
	if amountPaise <= 0 || pilotID == "" || payerID == "" {
		return nil
	}
	var storeID, userID *string
	switch payerKind {
	case PayerStore:
		storeID = &payerID
	case PayerCustomer:
		userID = &payerID
	default:
		return fmt.Errorf("unknown payer kind %q", payerKind)
	}
	_, err := tx.Exec(ctx, `INSERT INTO pilot_direct_dues (order_id, return_id, pilot_id, payer_kind, store_id, user_id, reason, amount_paise)
		VALUES ($1, $2, $3, $4, $5, $6, 'return_pickup', $7) ON CONFLICT (return_id) WHERE return_id IS NOT NULL DO NOTHING`,
		orderID, returnID, pilotID, payerKind, storeID, userID, amountPaise)
	return err
}

// CheckStore refuses (409 pilot_dues_overdue) when the store owes a pilot money older than
// graceHours. Used when the store accepts an order.
func CheckStore(ctx context.Context, q db.Querier, storeID string, graceHours int64) error {
	var owed int64
	if err := q.QueryRow(ctx, `SELECT coalesce(sum(amount_paise), 0) FROM pilot_direct_dues
		WHERE store_id::text = $1 AND status = 'owed' AND created_at < now() - make_interval(hours => $2::int)`, storeID, graceHours).Scan(&owed); err != nil {
		return err
	}
	if owed > 0 {
		return httpx.Conflict("pilot_dues_overdue", fmt.Sprintf("Pay the ₹%d.%02d you owe pilots (see Pilot dues) before accepting new orders.", owed/100, owed%100))
	}
	return nil
}

// CustomerOwes returns what a customer still owes pilots.
func CustomerOwes(ctx context.Context, q db.Querier, userID string) (int64, error) {
	var owed int64
	err := q.QueryRow(ctx, `SELECT coalesce(sum(amount_paise), 0) FROM pilot_direct_dues WHERE user_id::text = $1 AND status = 'owed'`, userID).Scan(&owed)
	return owed, err
}

// CollectVPA returns the UPI ID a pilot collects with ("" when not set).
func CollectVPA(ctx context.Context, q db.Querier, pilotID string) (string, error) {
	var vpa string
	err := q.QueryRow(ctx, `SELECT collect_vpa FROM pilots WHERE user_id::text = $1`, pilotID).Scan(&vpa)
	if db.IsNoRows(err) {
		return "", nil
	}
	return vpa, err
}

// ---------------------------------------------------------------- HTTP

// HTTP serves the pilot-dues endpoints.
type HTTP struct {
	// Pool is the database.
	Pool *pgxpool.Pool
	// Tokens checks sign-in.
	Tokens *auth.Tokens
	// TrustProxy says whether to read the client address from proxy headers (for the audit log).
	TrustProxy bool
}

// Routes registers the endpoints for pilots, stores, customers and support.
func (h *HTTP) Routes(mux *http.ServeMux) {
	pilot := h.Tokens.Require([]string{auth.KindPilot})
	mux.Handle("PUT /v1/pilot/collect-upi", pilot(http.HandlerFunc(h.setCollectVPA)))
	mux.Handle("GET /v1/pilot/direct-dues", pilot(http.HandlerFunc(h.pilotList)))
	mux.Handle("POST /v1/pilot/direct-dues/{id}/received", pilot(http.HandlerFunc(h.received)))

	partner := h.Tokens.Require([]string{auth.KindPartner})
	mux.Handle("GET /v1/partner/pilot-dues", partner(http.HandlerFunc(h.storeList)))

	customer := h.Tokens.Require([]string{auth.KindCustomer})
	mux.Handle("GET /v1/me/pilot-dues", customer(http.HandlerFunc(h.customerList)))

	support := h.Tokens.Require([]string{auth.KindAdmin}, auth.RoleSupport, auth.RoleOps)
	mux.Handle("POST /v1/admin/pilot-dues/{id}/waive", support(http.HandlerFunc(h.waive)))
	mux.Handle("GET /v1/admin/pilot-dues", support(http.HandlerFunc(h.adminList)))
}

// adminDue is one due in support's list: who owes which pilot, for which order.
type adminDue struct {
	ID          string     `json:"id"`
	OrderID     string     `json:"order_id"`
	OrderCode   string     `json:"order_code"`
	PilotName   string     `json:"pilot_name"`
	PayerKind   string     `json:"payer_kind"`
	Reason      string     `json:"reason"`
	AmountPaise int64      `json:"amount_paise"`
	Status      string     `json:"status"`
	CreatedAt   time.Time  `json:"created_at"`
	ClosedAt    *time.Time `json:"closed_at,omitempty"`
}

// adminList lists pilots' direct dues for support (?status=owed by default, newest first), so a
// due can be found and waived with POST /v1/admin/pilot-dues/{id}/waive.
func (h *HTTP) adminList(w http.ResponseWriter, r *http.Request) {
	status := r.URL.Query().Get("status")
	if status == "" {
		status = "owed"
	}
	if status != "owed" && status != "received" && status != "waived" {
		httpx.WriteError(w, r, httpx.BadRequest("bad_status", "Status is owed, received or waived."))
		return
	}
	rows, err := h.Pool.Query(r.Context(), `SELECT d.id::text, d.order_id::text, o.code, coalesce(u.name, ''), d.payer_kind, d.reason, d.amount_paise, d.status,
			d.created_at, d.closed_at
		FROM pilot_direct_dues d JOIN orders o ON o.id = d.order_id JOIN users u ON u.id = d.pilot_id
		WHERE d.status = $1 ORDER BY d.created_at DESC LIMIT 200`, status)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[adminDue])
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"dues": list})
}

// due is one due as an app sees it. PilotVPA is shown only to the payer, and only while owed.
type due struct {
	ID          string     `json:"id"`
	OrderID     string     `json:"order_id"`
	OrderCode   string     `json:"order_code"`
	Reason      string     `json:"reason"`
	AmountPaise int64      `json:"amount_paise"`
	Status      string     `json:"status"`
	CreatedAt   time.Time  `json:"created_at"`
	ClosedAt    *time.Time `json:"closed_at,omitempty"`
	PilotName   string     `json:"pilot_name,omitempty"`
	PilotVPA    string     `json:"pilot_upi_id,omitempty"`
}

// listQuery returns dues filtered by one column; payer lists include the pilot's name and UPI ID
// for dues still owed.
func (h *HTTP) listQuery(r *http.Request, column, id string, forPayer bool) ([]due, error) {
	rows, err := h.Pool.Query(r.Context(), `SELECT d.id::text, d.order_id::text, o.code, d.reason, d.amount_paise, d.status, d.created_at, d.closed_at,
			CASE WHEN $3 THEN coalesce(u.name, '') ELSE '' END,
			CASE WHEN $3 AND d.status = 'owed' THEN p.collect_vpa ELSE '' END
		FROM pilot_direct_dues d JOIN orders o ON o.id = d.order_id JOIN pilots p ON p.user_id = d.pilot_id JOIN users u ON u.id = d.pilot_id
		WHERE d.`+column+`::text = $1 AND ($2 = '' OR d.status = $2)
		ORDER BY d.created_at DESC LIMIT 200`, id, r.URL.Query().Get("status"), forPayer)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[due])
}

// writeList answers a list request.
func (h *HTTP) writeList(w http.ResponseWriter, r *http.Request, column, id string, forPayer bool) {
	if s := r.URL.Query().Get("status"); s != "" && s != "owed" && s != "received" && s != "waived" {
		httpx.WriteError(w, r, httpx.BadRequest("bad_status", "Status is owed, received or waived."))
		return
	}
	list, err := h.listQuery(r, column, id, forPayer)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"dues": list})
}

// pilotList lists what is owed to the calling pilot.
func (h *HTTP) pilotList(w http.ResponseWriter, r *http.Request) {
	h.writeList(w, r, "pilot_id", auth.MustPrincipal(r).ID, false)
}

// storeList lists what the caller's store owes pilots, with each pilot's UPI ID to pay.
func (h *HTTP) storeList(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	if p.StoreID == "" {
		httpx.WriteError(w, r, httpx.Forbidden("Choose a store first."))
		return
	}
	h.writeList(w, r, "store_id", p.StoreID, true)
}

// customerList lists what the calling customer owes pilots, with each pilot's UPI ID to pay.
func (h *HTTP) customerList(w http.ResponseWriter, r *http.Request) {
	h.writeList(w, r, "user_id", auth.MustPrincipal(r).ID, true)
}

// setCollectVPA sets the UPI ID the calling pilot collects fares with. Body: {"upi_id":"name@bank"}.
// An empty value removes it (customers then pay the pilot in cash).
func (h *HTTP) setCollectVPA(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var req struct {
		UPIID string `json:"upi_id"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	vpa := strings.TrimSpace(req.UPIID)
	if vpa != "" && !upi.ValidVPA(vpa) {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_upi_id", "Enter a UPI ID like name@bank."))
		return
	}
	err := db.WithTx(r.Context(), h.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(r.Context(), `UPDATE pilots SET collect_vpa = $2 WHERE user_id::text = $1`, p.ID, vpa)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return httpx.NotFound("Pilot profile not found.")
		}
		// The UPI ID itself is personal data: the audit log records only that it changed.
		return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: httpx.ClientIP(r, h.TrustProxy), Action: "update",
			Entity: "pilot_collect_upi", EntityID: p.ID, Details: map[string]bool{"set": vpa != ""}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// received is the pilot confirming they were paid. Only the pilot owed can do this, once.
func (h *HTTP) received(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	h.close(w, r, `pilot_id::text = $2`, p.ID, "received", "pilot", p.Actor())
}

// waive is support cancelling a due (for example, a dispute settled outside the app). Body:
// {"reason":"..."} — required, written to the audit log.
func (h *HTTP) waive(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var req struct {
		Reason string `json:"reason"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if l := len(strings.TrimSpace(req.Reason)); l < 5 || l > 300 {
		httpx.WriteError(w, r, httpx.Unprocessable("reason_required", "Write why the due is waived (5–300 characters)."))
		return
	}
	h.closeWithReason(w, r, `TRUE AND $2 <> ''`, p.ID, "waived", "support", p.Actor(), req.Reason)
}

// close marks one owed due as received or waived. filter limits which dues the caller may close.
func (h *HTTP) close(w http.ResponseWriter, r *http.Request, filter, callerID, status, by string, actor audit.Actor) {
	h.closeWithReason(w, r, filter, callerID, status, by, actor, "")
}

// closeWithReason is close with an audit reason.
func (h *HTTP) closeWithReason(w http.ResponseWriter, r *http.Request, filter, callerID, status, by string, actor audit.Actor, reason string) {
	id := r.PathValue("id")
	err := db.WithTx(r.Context(), h.Pool, func(tx pgx.Tx) error {
		var storeID *string
		err := tx.QueryRow(r.Context(), `UPDATE pilot_direct_dues SET status = $3, closed_at = now(), closed_by = $4
			WHERE id::text = $1 AND status = 'owed' AND `+filter+` RETURNING store_id::text`, id, callerID, status, by).Scan(&storeID)
		if db.IsNoRows(err) {
			return httpx.NotFound("Open due not found.")
		}
		if err != nil {
			return err
		}
		var details any
		if reason != "" {
			details = map[string]string{"reason": reason}
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: actor, IP: httpx.ClientIP(r, h.TrustProxy), Action: status,
			Entity: "pilot_direct_due", EntityID: id, Details: details})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
