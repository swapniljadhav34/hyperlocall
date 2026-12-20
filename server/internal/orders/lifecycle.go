package orders

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/coins"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/inventory"
	"hyperlocall/internal/jobs"
	"hyperlocall/internal/ledger"
	"hyperlocall/internal/perms"
	"hyperlocall/internal/pilotdues"
	"hyperlocall/internal/pricing"
	"hyperlocall/internal/promo"
	"hyperlocall/internal/storerefunds"
	"hyperlocall/internal/tokens"
)

// Order is the part of an order the lifecycle needs.
type Order struct {
	ID, Code, UserID, Status, Tier, PaymentMethod, PaymentStatus string
	// Kind is goods, booking, parcel or scrap (see kinds.go).
	Kind string
	// StoreID is the seller ("" for a parcel: the platform sells the delivery).
	StoreID string
	PilotID *string
	// DirectPilotPay is true when the pilot is paid directly by the customer or store (DECISIONS T46).
	DirectPilotPay                                                        bool
	TotalPaise, PaidPaise, RefundDuePaise, StoreDuesPaise, ItemTotalPaise int64
	HasHighValue, ProOnly                                                 bool
	DeliverySealed, PickupSealed                                          string
	DeliveryTries, PickupTries                                            int
	WindowEnd                                                             time.Time
	Quote                                                                 []byte
	// ExchangeReturnID is set on an order that delivers a new size for a returned item.
	ExchangeReturnID *string
}

// lockOrder reads and locks an order.
func lockOrder(ctx context.Context, q db.Querier, id string) (*Order, error) {
	var o Order
	err := q.QueryRow(ctx, `SELECT id::text, code, user_id::text, coalesce(store_id::text, ''), kind, status, tier, payment_method, payment_status, pilot_id::text,
		total_paise, paid_paise, refund_due_paise, store_dues_paise, item_total_paise, has_high_value, pro_only, delivery_code_sealed, pickup_code_sealed,
		delivery_code_tries, pickup_code_tries, window_end, quote, exchange_return_id::text, direct_pilot_pay FROM orders WHERE id::text = $1 FOR UPDATE`, id).
		Scan(&o.ID, &o.Code, &o.UserID, &o.StoreID, &o.Kind, &o.Status, &o.Tier, &o.PaymentMethod, &o.PaymentStatus, &o.PilotID, &o.TotalPaise, &o.PaidPaise,
			&o.RefundDuePaise, &o.StoreDuesPaise, &o.ItemTotalPaise, &o.HasHighValue, &o.ProOnly, &o.DeliverySealed, &o.PickupSealed,
			&o.DeliveryTries, &o.PickupTries, &o.WindowEnd, &o.Quote, &o.ExchangeReturnID, &o.DirectPilotPay)
	if db.IsNoRows(err) {
		return nil, httpx.NotFound("Order not found.")
	}
	return &o, err
}

// setStatus moves an order to a new status (refusing moves its kind's machine does not allow) and
// records it.
func setStatus(ctx context.Context, q db.Querier, o *Order, to, actorType, actorID, note string) error {
	if !slices.Contains(movesFor(o.Kind)[o.Status], to) {
		return httpx.Conflict("bad_status", fmt.Sprintf("This order is %s and cannot become %s.", o.Status, to))
	}
	stamp := map[string]string{"accepted": "accepted_at", "ready": "ready_at", "picked_up": "picked_up_at", "delivered": "delivered_at", "cancelled": "cancelled_at"}[to]
	sql := `UPDATE orders SET status = $2, updated_at = now() WHERE id::text = $1`
	if stamp != "" {
		// stamp is one of the fixed column names above, never request text.
		sql = `UPDATE orders SET status = $2, updated_at = now(), ` + stamp + ` = now() WHERE id::text = $1`
	}
	if _, err := q.Exec(ctx, sql, o.ID, to); err != nil {
		return err
	}
	if err := addEvent(ctx, q, o.ID, o.Status, to, actorType, actorID, note); err != nil {
		return err
	}
	// Free the order's token holds when it ends without a delivery: all of them on cancel; only the
	// store's when a refused order goes back (the pilot's job still happened and is settled by
	// dispatch when the goods are back).
	switch to {
	case "cancelled":
		if err := tokens.Release(ctx, q, o.ID, ""); err != nil {
			return err
		}
	case "returned_to_store":
		if err := tokens.Release(ctx, q, o.ID, tokens.KindStore); err != nil {
			return err
		}
	}
	if err := queueStatus(ctx, q, o.ID, o.Status, to); err != nil {
		return err
	}
	o.Status = to
	return nil
}

// queueStatus tells the rest of the system about a status in the same transaction (outbox):
// dispatch starts looking for a pilot, the apps get a live update, people get notes. A status
// happens once per order, so the key never repeats.
func queueStatus(ctx context.Context, q db.Querier, orderID, from, to string) error {
	return jobs.Enqueue(ctx, q, StatusJob, StatusChange{OrderID: orderID, From: from, To: to}, jobs.Dedupe("order.status:"+orderID+":"+to))
}

// StatusJob is the job kind queued whenever an order changes status.
const StatusJob = "order.status"

// StatusChange is the payload of a StatusJob.
type StatusChange struct {
	// OrderID is the order that changed.
	OrderID string `json:"order_id"`
	// From and To are the old and new status.
	From string `json:"from"`
	To   string `json:"to"`
}

// MarkPaid records a trusted payment confirmation (a signed bank callback, a verified gateway webhook,
// the store confirming its own UPI receipt, or finance entering the UTR — step 8 decides which). The
// order moves on to the store, and its stock stays held until the store accepts.
func (s *Service) MarkPaid(ctx context.Context, tx pgx.Tx, orderID string, amountPaise int64, by string) error {
	o, err := lockOrder(ctx, tx, orderID)
	if err != nil {
		return err
	}
	if o.PaymentStatus == "paid" {
		return nil // a second confirmation changes nothing
	}
	if o.Status != "payment_pending" {
		return httpx.Conflict("not_awaiting_payment", "This order is not waiting for payment.")
	}
	if amountPaise != o.TotalPaise {
		return httpx.Unprocessable("amount_mismatch", "The amount paid does not match the order.")
	}
	acceptBy := s.now().Add(time.Duration(s.Settings.Int("orders.accept_minutes")) * time.Minute)
	if _, err := tx.Exec(ctx, `UPDATE orders SET payment_status = 'paid', paid_paise = $2, accept_by = $3 WHERE id::text = $1`, o.ID, amountPaise, acceptBy); err != nil {
		return err
	}
	if err := inventory.Extend(ctx, tx, o.ID, acceptBy.Add(5*time.Minute)); err != nil {
		return err
	}
	if err := setStatus(ctx, tx, o, "placed", "payment", by, "payment confirmed"); err != nil {
		return err
	}
	return advanceParcel(ctx, tx, o)
}

// MarkPlatformPaid records a trusted confirmation of a payment to the platform's own UPI ID: a
// prepaid order waiting for payment moves on (MarkPaid), and a parcel whose receiver pays at the door
// counts as paid only now (the pilot cannot deliver before).
func (s *Service) MarkPlatformPaid(ctx context.Context, tx pgx.Tx, orderID string, amountPaise int64, by string) error {
	o, err := lockOrder(ctx, tx, orderID)
	if err != nil {
		return err
	}
	if o.Status == "payment_pending" || o.PaymentStatus == "paid" {
		return s.MarkPaid(ctx, tx, orderID, amountPaise, by)
	}
	if o.PaymentMethod != "upi_platform" || o.PaymentStatus != "collect_on_delivery" || (o.Status != "picked_up" && o.Status != "arriving") {
		return httpx.Conflict("not_awaiting_payment", "This order is not waiting for payment.")
	}
	if amountPaise != o.TotalPaise {
		return httpx.Unprocessable("amount_mismatch", "The amount paid does not match the order.")
	}
	if _, err := tx.Exec(ctx, `UPDATE orders SET payment_status = 'paid', paid_paise = $2, updated_at = now() WHERE id::text = $1`, o.ID, amountPaise); err != nil {
		return err
	}
	return addEvent(ctx, tx, o.ID, o.Status, o.Status, "payment", by, "paid at the door")
}

// advanceParcel moves a just-placed parcel straight to "ready": the platform accepts its own
// service and there is nothing to pack, so dispatch starts at once.
func advanceParcel(ctx context.Context, tx pgx.Tx, o *Order) error {
	if o.Kind != KindParcel || o.Status != "placed" {
		return nil
	}
	if err := setStatus(ctx, tx, o, "accepted", "system", "", ""); err != nil {
		return err
	}
	return setStatus(ctx, tx, o, "ready", "system", "", "")
}

// storeOrder locks a goods order and checks it belongs to the caller's current store. (Bookings and
// scrap pickups have their own actions in their packages.)
func storeOrder(ctx context.Context, tx pgx.Tx, p auth.Principal, orderID string) (*Order, error) {
	o, err := lockOrder(ctx, tx, orderID)
	if err != nil {
		return nil, err
	}
	if p.Kind != auth.KindPartner || o.StoreID != p.StoreID || o.Kind != KindGoods {
		return nil, httpx.NotFound("Order not found.")
	}
	return o, nil
}

// Accept is the store taking an order. Orders with high-value goods need the "accept high-value
// orders" power (the owner always has it; a manager only if the admin allows; staff never). A
// prepaid store's tokens for the order are held at the same time.
func (s *Service) Accept(ctx context.Context, tx pgx.Tx, p auth.Principal, orderID string) error {
	if err := perms.RequireStoreRole(p, perms.RoleOwner, perms.RoleManager, perms.RoleStaff); err != nil {
		return err
	}
	o, err := storeOrder(ctx, tx, p, orderID)
	if err != nil {
		return err
	}
	if err := paymentConfirmed(o); err != nil {
		return err
	}
	if o.HasHighValue {
		if err := perms.Require(ctx, tx, p, perms.AcceptHighValue); err != nil {
			return err
		}
	}
	if err := setStatus(ctx, tx, o, "accepted", "partner", p.ID, ""); err != nil {
		return err
	}
	// A store that has not paid a pilot it owes (past the grace period) cannot take new orders.
	if err := pilotdues.CheckStore(ctx, tx, o.StoreID, s.Settings.Int("pilots.due_grace_hours")); err != nil {
		return err
	}
	// Nor can a store with a customer refund past its deadline or a return it has not inspected.
	if err := storerefunds.CheckStore(ctx, tx, o.StoreID, s.Settings.Int("returns.inspect_hours")); err != nil {
		return err
	}
	// Cut-off: the tokens this order will cost the store are held now; a store without enough free
	// tokens cannot accept (package tokens). The whole accept rolls back if the hold is refused.
	if err := tokens.HoldStore(ctx, tx, o.ID, o.StoreID, o.StoreDuesPaise, s.Settings.Int("vendor.min_credit_paise")); err != nil {
		return err
	}
	return inventory.Extend(ctx, tx, o.ID, o.WindowEnd.Add(24*time.Hour))
}

// StartPacking marks that packing has begun (any store role).
func (s *Service) StartPacking(ctx context.Context, tx pgx.Tx, p auth.Principal, orderID string) error {
	if err := perms.RequireStoreRole(p, perms.StoreRoles...); err != nil {
		return err
	}
	o, err := storeOrder(ctx, tx, p, orderID)
	if err != nil {
		return err
	}
	if err := paymentConfirmed(o); err != nil {
		return err
	}
	if err := prescriptionCleared(ctx, tx, o.ID); err != nil {
		return err
	}
	return setStatus(ctx, tx, o, "packing", "partner", p.ID, "")
}

// paymentConfirmed refuses to accept or pack a prepaid order (UPI to the store, Razorpay) whose
// payment has no trusted confirmation yet: the store's 1-tap "money received", finance with the bank
// statement, the bank callback or the gateway webhook (MarkPaid). The status machine already keeps
// such an order in payment_pending; this is the second lock on the same door.
func paymentConfirmed(o *Order) error {
	if o.PaymentMethod != pricing.PayUPIStore && !pricing.IsGateway(o.PaymentMethod) {
		return nil
	}
	if o.PaymentStatus == "paid" || o.PaymentStatus == "refund_due" || o.PaymentStatus == "refunded" {
		return nil
	}
	return httpx.Conflict("payment_unconfirmed", "The payment is not confirmed yet. Check your UPI account, then tap Amount received · Accept.")
}

// Ready marks the order packed: every substitution must be answered, the stock leaves the shelf, and
// a pickup code is made for the pilot. It returns the pickup code to show at the counter.
func (s *Service) Ready(ctx context.Context, tx pgx.Tx, p auth.Principal, orderID string, bagQRs []string) (string, error) {
	if err := perms.RequireStoreRole(p, perms.StoreRoles...); err != nil {
		return "", err
	}
	o, err := storeOrder(ctx, tx, p, orderID)
	if err != nil {
		return "", err
	}
	// Every bag of an order a pilot carries is labelled, so the pilot can be made to scan them all.
	var fulfilment string
	if err := tx.QueryRow(ctx, `SELECT fulfilment FROM orders WHERE id::text = $1`, o.ID).Scan(&fulfilment); err != nil {
		return "", err
	}
	bags, err := NormalizeBags(bagQRs, o.Kind == KindGoods && fulfilment != "pickup")
	if err != nil {
		return "", err
	}
	if err := prescriptionCleared(ctx, tx, o.ID); err != nil {
		return "", err
	}
	var open int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM substitutions WHERE order_id::text = $1 AND status = 'proposed'`, o.ID).Scan(&open); err != nil {
		return "", err
	}
	if open > 0 {
		return "", httpx.Conflict("substitution_waiting", "Wait for the customer to answer the substitution first.")
	}
	var lines int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM order_items WHERE order_id::text = $1 AND status IN ('ok','substituted')`, o.ID).Scan(&lines); err != nil {
		return "", err
	}
	if lines == 0 {
		return "", httpx.Conflict("nothing_to_send", "Every item is out of stock: cancel the order instead.")
	}
	if err := inventory.Sell(ctx, tx, o.ID, "user:"+p.ID); err != nil {
		return "", err
	}
	code := randomFrom("0123456789", 4)
	sealed, err := s.seal(code)
	if err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `UPDATE orders SET pickup_code_sealed = $2, bag_qrs = $3 WHERE id::text = $1`, o.ID, sealed, bags); err != nil {
		return "", err
	}
	if err := inventory.RecountStore(ctx, tx, o.StoreID); err != nil {
		return "", err
	}
	return code, setStatus(ctx, tx, o, "ready", "partner", p.ID, "")
}

// checkCode compares a typed code with an order's sealed code, counting wrong tries.
func (s *Service) checkCode(ctx context.Context, tx pgx.Tx, o *Order, which, typed string) error {
	sealed, tries, column := o.DeliverySealed, o.DeliveryTries, "delivery_code_tries"
	if which == "pickup" {
		sealed, tries, column = o.PickupSealed, o.PickupTries, "pickup_code_tries"
	}
	if int64(tries) >= s.Settings.Int("orders.code_tries") {
		return httpx.TooMany("Too many wrong codes. Please call support.")
	}
	if !s.codeMatches(sealed, typed) {
		// column is one of the two fixed names above.
		_, err := tx.Exec(ctx, `UPDATE orders SET `+column+` = `+column+` + 1 WHERE id::text = $1`, o.ID)
		if err != nil {
			return err
		}
		return &codeError{}
	}
	return nil
}

// codeError is a wrong code. It is returned only after the wrong try is saved (callers commit).
type codeError struct{}

// Error implements error.
func (*codeError) Error() string { return "That code is not right." }

// IsWrongCode reports whether err is a wrong delivery or pickup code (the caller commits the
// transaction so the counted try is kept, then answers 401).
func IsWrongCode(err error) bool { _, ok := err.(*codeError); return ok }

// AssignPilot records the pilot dispatch chose (step 9). A pro-only order is refused for a
// standard pilot in every path (5.17).
func AssignPilot(ctx context.Context, tx pgx.Tx, orderID, pilotID string) error {
	o, err := lockOrder(ctx, tx, orderID)
	if err != nil {
		return err
	}
	if o.Kind != KindGoods && o.Kind != KindParcel {
		return httpx.Conflict("no_pilot_needed", "This order is done by the business itself, not a pilot.")
	}
	if o.ProOnly {
		var tier string
		if err := tx.QueryRow(ctx, `SELECT tier FROM pilots WHERE user_id::text = $1`, pilotID).Scan(&tier); err != nil {
			return err
		}
		if tier != "pro" {
			return httpx.Forbidden("This order carries high-value goods: only a pro pilot may take it.")
		}
	}
	if !slices.Contains([]string{"accepted", "packing", "ready"}, o.Status) || o.PilotID != nil {
		return httpx.Conflict("cannot_assign", "This order cannot take a pilot now.")
	}
	_, err = tx.Exec(ctx, `UPDATE orders SET pilot_id = $2, updated_at = now() WHERE id::text = $1`, o.ID, pilotID)
	if err == nil {
		err = addEvent(ctx, tx, o.ID, o.Status, o.Status, "dispatch", pilotID, "pilot assigned")
	}
	return err
}

// PickUp is the pilot collecting the order with the store's pickup code.
func (s *Service) PickUp(ctx context.Context, tx pgx.Tx, pilotID, orderID, code string) error {
	o, err := lockOrder(ctx, tx, orderID)
	if err != nil {
		return err
	}
	if o.PilotID == nil || *o.PilotID != pilotID || (o.Kind != KindGoods && o.Kind != KindParcel) {
		return httpx.NotFound("Order not found.")
	}
	if o.Status != "ready" {
		return httpx.Conflict("not_ready", "The store has not marked this order packed yet.")
	}
	if err := s.checkCode(ctx, tx, o, "pickup", code); err != nil {
		return err
	}
	return setStatus(ctx, tx, o, "picked_up", "pilot", pilotID, "")
}

// MarkArriving moves a picked-up order to "arriving" when the pilot comes within the arriving
// distance of the drop (package delivery decides that from the live location). Any other status is
// left alone.
func MarkArriving(ctx context.Context, tx pgx.Tx, pilotID, orderID string) error {
	o, err := lockOrder(ctx, tx, orderID)
	if err != nil {
		return err
	}
	if o.PilotID == nil || *o.PilotID != pilotID || o.Status != "picked_up" {
		return nil
	}
	return setStatus(ctx, tx, o, "arriving", "pilot", pilotID, "")
}

// Deliver is the pilot handing over the order with the customer's delivery code. For cash and pay at
// the door the pilot confirms the money (step 8 adds the store's confirmation for UPI at the door).
func (s *Service) Deliver(ctx context.Context, tx pgx.Tx, pilotID, orderID, code string) error {
	o, err := lockOrder(ctx, tx, orderID)
	if err != nil {
		return err
	}
	if o.PilotID == nil || *o.PilotID != pilotID || (o.Kind != KindGoods && o.Kind != KindParcel) {
		return httpx.NotFound("Order not found.")
	}
	if o.Kind == KindParcel {
		var open int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM logistics_stops WHERE order_id::text = $1 AND done_at IS NULL`, o.ID).Scan(&open); err != nil {
			return err
		}
		if open > 0 {
			return httpx.Conflict("stops_open", "Finish the stops on the way first.")
		}
		// A receiver paying the platform by UPI counts only after the bank confirms it, never on the
		// pilot's word.
		if o.PaymentMethod == "upi_platform" && o.PaymentStatus != "paid" {
			return httpx.Conflict("payment_waiting", "Wait until the receiver's UPI payment is confirmed.")
		}
	}
	if err := s.checkCode(ctx, tx, o, "delivery", code); err != nil {
		return err
	}
	return s.finishDelivery(ctx, tx, o, pilotID, "")
}

// finishDelivery marks a handed-over order delivered: money due at the door counts as paid, and the
// order is settled.
func (s *Service) finishDelivery(ctx context.Context, tx pgx.Tx, o *Order, pilotID, note string) error {
	if o.PaymentStatus == "collect_on_delivery" {
		if _, err := tx.Exec(ctx, `UPDATE orders SET payment_status = 'paid', paid_paise = total_paise WHERE id::text = $1`, o.ID); err != nil {
			return err
		}
	}
	if err := setStatus(ctx, tx, o, "delivered", "pilot", pilotID, note); err != nil {
		return err
	}
	if s.OnDelivered != nil {
		return s.OnDelivered(ctx, tx, o.ID)
	}
	return nil
}

// PickedUpAtStore ends a store-pickup order: the customer shows their code at the counter and the
// store types it (POST /v1/partner/orders/{id}/picked-up). Payment at the counter counts as paid.
func (s *Service) PickedUpAtStore(ctx context.Context, tx pgx.Tx, p auth.Principal, orderID, code string) error {
	if err := perms.RequireStoreRole(p, perms.StoreRoles...); err != nil {
		return err
	}
	o, err := storeOrder(ctx, tx, p, orderID)
	if err != nil {
		return err
	}
	var fulfilment string
	if err := tx.QueryRow(ctx, `SELECT fulfilment FROM orders WHERE id::text = $1`, o.ID).Scan(&fulfilment); err != nil {
		return err
	}
	if fulfilment != "pickup" {
		return httpx.Conflict("not_pickup", "This order is delivered by a pilot.")
	}
	if o.Status != "ready" {
		return httpx.Conflict("not_ready", "Mark the order ready first.")
	}
	if err := s.checkCode(ctx, tx, o, "delivery", code); err != nil {
		return err
	}
	if o.PaymentStatus == "collect_on_delivery" {
		if _, err := tx.Exec(ctx, `UPDATE orders SET payment_status = 'paid', paid_paise = total_paise WHERE id::text = $1`, o.ID); err != nil {
			return err
		}
	}
	if err := setStatus(ctx, tx, o, "delivered", "partner", p.ID, "picked up at the store"); err != nil {
		return fmt.Errorf("picked up: status: %w", err)
	}
	if s.OnDelivered != nil {
		if err := s.OnDelivered(ctx, tx, o.ID); err != nil {
			return fmt.Errorf("picked up: settle: %w", err)
		}
	}
	return nil
}

// Terms are what a cancellation costs and who receives it.
type Terms struct {
	Stage       string `json:"stage"`
	ChargePaise int64  `json:"charge_paise"`
	ChargeTo    string `json:"charge_to,omitempty"` // store or pilot
	RefundPaise int64  `json:"refund_paise"`        // back to the customer now (prepaid)
	DuesPaise   int64  `json:"dues_paise"`          // added to the next bill (unpaid)
	CreditPaise int64  `json:"credit_paise"`        // matching credit when the store or platform cancels
	Allowed     bool   `json:"allowed"`
	Message     string `json:"message"`
}

// Causes of a cancellation (support picks one; the server applies the rule).
const (
	CauseCustomer = "customer"
	CauseStore    = "store"
	CausePlatform = "platform"
)

// terms works out a cancellation's money in plain rules (5.16.6). waive removes the charge (support).
func (s *Service) terms(ctx context.Context, q db.Querier, o *Order, cause string, waive bool) (Terms, error) {
	t := Terms{Allowed: true}
	switch {
	case o.Status == "payment_pending" || o.Status == "placed":
		t.Stage = "before_accept"
	case o.Kind == KindBooking && o.Status == "accepted":
		// The business has set a professional's time aside.
		t.Stage = "accepted"
		if s.Settings.Bool("cancel.booking_charge_on") {
			t.ChargePaise, t.ChargeTo = s.Settings.Int("cancel.booking_charge_paise"), "store"
		}
	case o.Kind == KindScrap && (o.Status == "accepted" || o.Status == "started"):
		// Selling scrap is the customer's choice to the end: turning down the weighed price is free.
		t.Stage = o.Status
	case o.Kind == KindParcel && slices.Contains([]string{"accepted", "ready"}, o.Status) && o.PilotID == nil:
		t.Stage = "no_pilot_yet"
	case o.Kind == KindGoods && slices.Contains([]string{"accepted", "packing", "ready"}, o.Status) && o.PilotID == nil:
		t.Stage = "accepted"
		if s.Settings.Bool("cancel.packing_charge_on") {
			t.ChargePaise, t.ChargeTo = s.Settings.Int("cancel.packing_charge_paise"), "store"
		}
	case (o.Kind == KindGoods || o.Kind == KindParcel) && slices.Contains([]string{"accepted", "packing", "ready"}, o.Status):
		t.Stage = "pilot_assigned"
		if s.Settings.Bool("cancel.first_leg_charge_on") {
			t.ChargePaise, t.ChargeTo = s.Settings.Int("cancel.first_leg_charge_paise"), "pilot"
		}
	case o.Kind == KindBooking:
		return Terms{Allowed: false, Stage: o.Status, Message: "The job has already started, so it cannot be cancelled. Talk to support if something is wrong."}, nil
	default:
		return Terms{Allowed: false, Stage: o.Status,
			Message: "The order is already on its way, so it cannot be cancelled. You can refuse it at the door or return eligible items."}, nil
	}
	wouldCharge := t.ChargePaise
	if cause != CauseCustomer || waive {
		t.ChargePaise, t.ChargeTo = 0, ""
	}
	if t.ChargePaise > 0 && s.Settings.Bool("cancel.one_free_per_customer") {
		var before int
		if err := q.QueryRow(ctx, `SELECT count(*) FROM orders WHERE user_id::text = $1 AND status = 'cancelled' AND cancelled_by = 'customer'`, o.UserID).Scan(&before); err != nil {
			return t, err
		}
		if before == 0 {
			t.ChargePaise, t.ChargeTo = 0, ""
		}
	}
	// The part paid by a returned item (a size exchange) is not money to refund: it goes back to the
	// return, which refunds it once the store has inspected the item.
	exchangeCredit := int64(0)
	if o.ExchangeReturnID != nil {
		if err := q.QueryRow(ctx, `SELECT exchange_credit_paise FROM returns WHERE id::text = $1`, *o.ExchangeReturnID).Scan(&exchangeCredit); err != nil {
			return t, err
		}
		exchangeCredit = min(exchangeCredit, o.PaidPaise)
	}
	if o.PaymentStatus == "paid" {
		t.ChargePaise = min(t.ChargePaise, o.PaidPaise-exchangeCredit) // never more than was paid in money
		t.RefundPaise = o.PaidPaise - exchangeCredit - t.ChargePaise
	} else if t.ChargeTo == "store" {
		// A store's charge can only come out of money the store already holds. Added to the
		// customer's next bill it would be HyperLocall's money, so an unpaid order cancels free.
		t.ChargePaise, t.ChargeTo = 0, ""
	} else {
		t.DuesPaise = t.ChargePaise
	}
	if (cause == CauseStore || cause == CausePlatform) && t.Stage != "before_accept" && s.Settings.Bool("cancel.matching_credit") {
		t.CreditPaise = wouldCharge
	}
	t.Message = "Free cancellation."
	if t.ChargePaise > 0 {
		t.Message = fmt.Sprintf("Cancelling now costs ₹%d.%02d.", t.ChargePaise/100, t.ChargePaise%100)
	}
	return t, nil
}

// Cancel cancels an order for a cause, applying the terms: stock goes back, the coupon and coins are
// given back, any refund is recorded as due (paid by step 8), an unpaid charge goes to the customer's
// next bill, and the matching credit is given as coins.
func (s *Service) Cancel(ctx context.Context, tx pgx.Tx, orderID, cause, actorType, actorID, reason string, waive bool) (Terms, error) {
	o, err := lockOrder(ctx, tx, orderID)
	if err != nil {
		return Terms{}, err
	}
	if o.Status == "cancelled" {
		return Terms{}, httpx.Conflict("already_cancelled", "This order is already cancelled.")
	}
	t, err := s.terms(ctx, tx, o, cause, waive)
	if err != nil {
		return t, err
	}
	if !t.Allowed {
		return t, httpx.Conflict("cannot_cancel", t.Message)
	}
	soldFromShelf := o.Status == "ready"
	afterAccept := o.Status == "accepted" || o.Status == "packing" || o.Status == "ready"
	if err := setStatus(ctx, tx, o, "cancelled", actorType, actorID, cause+": "+reason); err != nil {
		return t, err
	}
	payStatus := o.PaymentStatus
	if t.RefundPaise > 0 {
		payStatus = "refund_due"
	}
	if payStatus == "collect_on_delivery" || payStatus == "pending" {
		payStatus = "failed" // nothing will be collected
	}
	if _, err := tx.Exec(ctx, `UPDATE orders SET cancel_reason = $2, cancel_stage = $3, cancelled_by = $4, cancel_charge_paise = $5,
		refund_due_paise = $6, payment_status = $7 WHERE id::text = $1`,
		o.ID, truncate(reason, 200), t.Stage, cause, t.ChargePaise, t.RefundPaise, payStatus); err != nil {
		return t, err
	}
	// A store that cancels orders it accepted too often is flagged for the team.
	if cause == CauseStore && afterAccept && o.StoreID != "" {
		if err := s.flagStoreCancels(ctx, tx, o.StoreID); err != nil {
			return t, err
		}
	}
	if o.Kind == KindBooking {
		// The professional's time is free again (the database's no-double-booking rule ignores it).
		if _, err := tx.Exec(ctx, `UPDATE bookings SET active = FALSE WHERE order_id::text = $1`, o.ID); err != nil {
			return t, err
		}
	}
	if o.ExchangeReturnID != nil {
		// The new size will not come: the returned item is refunded in full once the store accepts it.
		if _, err := tx.Exec(ctx, `UPDATE returns SET exchange_credit_paise = 0, updated_at = now() WHERE id::text = $1`, *o.ExchangeReturnID); err != nil {
			return t, err
		}
	}
	if o.Kind == KindGoods {
		if err := s.giveStockBack(ctx, tx, o, soldFromShelf); err != nil {
			return t, err
		}
	}
	if err := promo.Reverse(ctx, tx, o.ID); err != nil {
		return t, err
	}
	if s.AfterCancel != nil {
		if err := s.AfterCancel(ctx, tx, o.ID); err != nil {
			return t, err
		}
	}
	if err := coins.RefundSpend(ctx, tx, o.UserID, o.ID); err != nil {
		return t, err
	}
	if err := storerefunds.ReverseVoucher(ctx, tx, o.ID); err != nil {
		return t, err
	}
	// With direct pay the store refunds what the customer paid it (never HyperLocall).
	if err := s.storeRefund(ctx, tx, o.ID, "", "cancelled"); err != nil {
		return t, err
	}
	// Dues this order had settled become open again (they were never paid).
	if _, err := tx.Exec(ctx, `UPDATE customer_dues SET status = 'open', settled_by = NULL WHERE settled_by::text = $1`, o.ID); err != nil {
		return t, err
	}
	// With direct pilot pay a charge for the pilot's ride is owed to the pilot, never to HyperLocall:
	// the store owes it when it kept it from a prepaid refund, the customer when nothing was paid.
	if o.DirectPilotPay && t.ChargeTo == "pilot" && t.ChargePaise > 0 && o.PilotID != nil {
		payerKind, payerID := pilotdues.PayerCustomer, o.UserID
		if t.DuesPaise == 0 {
			payerKind, payerID = pilotdues.PayerStore, o.StoreID
		}
		if err := pilotdues.Owe(ctx, tx, o.ID, *o.PilotID, payerKind, payerID, pilotdues.ReasonCancelledRide, t.ChargePaise); err != nil {
			return t, err
		}
		t.DuesPaise = 0 // not added to the customer's next bill
	}
	if t.DuesPaise > 0 {
		if _, err := tx.Exec(ctx, `INSERT INTO customer_dues (user_id, order_id, amount_paise, reason) VALUES ($1, $2, $3, 'Previous cancellation fee')`,
			o.UserID, o.ID, t.DuesPaise); err != nil {
			return t, err
		}
	}
	if t.CreditPaise > 0 {
		if _, err := tx.Exec(ctx, `INSERT INTO coins_entries (user_id, delta_paise, reason, reference, note) VALUES ($1, $2, 'adjust', $3, 'cancellation credit')`,
			o.UserID, t.CreditPaise, "credit:"+o.ID); err != nil {
			return t, err
		}
	}
	return t, nil
}

// giveStockBack returns a cancelled goods order's stock: held stock is released; stock already taken
// off the shelf for packing goes back.
func (s *Service) giveStockBack(ctx context.Context, tx pgx.Tx, o *Order, soldFromShelf bool) error {
	if soldFromShelf {
		rows, err := tx.Query(ctx, `SELECT offer_id::text, qty FROM order_items WHERE order_id::text = $1 AND status IN ('ok','substituted')`, o.ID)
		if err != nil {
			return err
		}
		type back struct {
			offer string
			qty   int
		}
		items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (back, error) {
			var b back
			return b, row.Scan(&b.offer, &b.qty)
		})
		if err != nil {
			return err
		}
		for _, it := range items {
			if err := inventory.Adjust(ctx, tx, it.offer, it.qty, "return", "cancel:"+o.ID, "system"); err != nil {
				return err
			}
		}
	} else if err := inventory.Release(ctx, tx, o.ID); err != nil {
		return err
	}
	return inventory.RecountStore(ctx, tx, o.StoreID)
}

// RefuseAtDoor is the customer refusing the order at the door: it goes back to the store, the door
// charge (if switched on) goes to the pilot (with direct pay: the store pays it from a prepaid
// refund it keeps, the customer when nothing was paid), and the customer loses cash and pay at the
// door until support clears it (5.16.3).
func (s *Service) RefuseAtDoor(ctx context.Context, tx pgx.Tx, pilotID, orderID string) error {
	o, err := lockOrder(ctx, tx, orderID)
	if err != nil {
		return err
	}
	if o.PilotID == nil || *o.PilotID != pilotID {
		return httpx.NotFound("Order not found.")
	}
	if o.Kind != KindGoods {
		return httpx.Conflict("refusal_not_available", "For a parcel the receiver refuses, start the RTO to take it back to the sender.")
	}
	if err := setStatus(ctx, tx, o, "returned_to_store", "pilot", pilotID, "refused at the door"); err != nil {
		return err
	}
	// The store's app shows a return code; the pilot types it when handing the goods back, so the
	// trip back is proven (and paid) only when the goods really are back.
	sealed, err := s.seal(randomFrom("0123456789", 4))
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE orders SET return_code_sealed = $2, return_code_tries = 0 WHERE id::text = $1`, o.ID, sealed); err != nil {
		return err
	}
	// The door charge is split by work: the pilot (delivery fee plus the trip back), the shop and
	// HyperLocall (their parts from settings).
	var pilotPart, storePart, platformPart int64
	if s.Settings.Bool("cancel.door_charge_on") {
		pilotPart = s.deliveryFee(o) + s.Settings.Int("pilots.trip_back_pay_paise")
		storePart = s.Settings.Int("cancel.door_store_paise")
		platformPart = s.Settings.Int("cancel.door_platform_paise")
	}
	charge := pilotPart + storePart + platformPart
	if o.PaymentStatus == "paid" {
		// Never more than was paid; the pilot is paid first, then HyperLocall, then the shop.
		charge = min(charge, o.PaidPaise)
		pilotPart = min(pilotPart, charge)
		platformPart = min(platformPart, charge-pilotPart)
		if _, err := tx.Exec(ctx, `UPDATE orders SET refund_due_paise = paid_paise - $2, payment_status = 'refund_due', cancel_charge_paise = $2,
			cancelled_by = 'customer', cancel_stage = 'at_door' WHERE id::text = $1`, o.ID, charge); err != nil {
			return err
		}
		// With direct pay the shop holds the customer's money and keeps the charge from the refund:
		// it pays the pilot's part, and HyperLocall's part is added to the shop's dues.
		if o.DirectPilotPay {
			if err := pilotdues.Owe(ctx, tx, o.ID, pilotID, pilotdues.PayerStore, o.StoreID, pilotdues.ReasonRefusedAtDoor, pilotPart); err != nil {
				return err
			}
			if platformPart > 0 {
				if _, err := ledger.Post(ctx, tx, o.ID, ledger.Entry{Account: ledger.StoreDues(o.StoreID), AmountPaise: platformPart, Memo: "door charge: HyperLocall's part"},
					ledger.Entry{Account: ledger.RevenueCancel, AmountPaise: -platformPart, Memo: "door charge: HyperLocall's part"}); err != nil {
					return err
				}
				if _, err := ledger.ApplyCredits(ctx, tx, o.StoreID, o.ID); err != nil {
					return err
				}
			}
		}
	} else {
		if o.DirectPilotPay {
			// The shop's part only comes out of money the shop holds: nothing was paid, so it is dropped.
			charge = pilotPart + platformPart
		}
		if _, err := tx.Exec(ctx, `UPDATE orders SET payment_status = 'failed', cancel_charge_paise = $2, cancelled_by = 'customer', cancel_stage = 'at_door'
			WHERE id::text = $1`, o.ID, charge); err != nil {
			return err
		}
		due := charge
		if o.DirectPilotPay {
			// The customer pays the pilot's part to the pilot directly (an open pilot due also keeps
			// their pay at the door off); only HyperLocall's own part goes on their next bill.
			if err := pilotdues.Owe(ctx, tx, o.ID, pilotID, pilotdues.PayerCustomer, o.UserID, pilotdues.ReasonRefusedAtDoor, pilotPart); err != nil {
				return err
			}
			due = platformPart
		}
		if due > 0 {
			if _, err := tx.Exec(ctx, `INSERT INTO customer_dues (user_id, order_id, amount_paise, reason) VALUES ($1, $2, $3, 'Refused at the door')`,
				o.UserID, o.ID, due); err != nil {
				return err
			}
		}
	}
	_, err = tx.Exec(ctx, `INSERT INTO customer_flags (user_id, refused_at_door_count, pay_at_door_blocked) VALUES ($1, 1, TRUE)
		ON CONFLICT (user_id) DO UPDATE SET refused_at_door_count = customer_flags.refused_at_door_count + 1, pay_at_door_blocked = TRUE, updated_at = now()`, o.UserID)
	return err
}

// CheckReturnCode checks the return code the pilot types at the store for a refused order (the
// order's pilot only). A wrong code counts a try (the caller commits, then answers 401).
func (s *Service) CheckReturnCode(ctx context.Context, tx pgx.Tx, pilotID, orderID, code string) error {
	var sealed string
	var tries int
	err := tx.QueryRow(ctx, `SELECT return_code_sealed, return_code_tries FROM orders WHERE id::text = $1 AND pilot_id::text = $2
		AND status = 'returned_to_store' FOR UPDATE`, orderID, pilotID).Scan(&sealed, &tries)
	if db.IsNoRows(err) || (err == nil && sealed == "") {
		return httpx.NotFound("Order not found.")
	}
	if err != nil {
		return err
	}
	if int64(tries) >= s.Settings.Int("orders.code_tries") {
		return httpx.TooMany("Too many wrong codes. Please call support.")
	}
	if !s.codeMatches(sealed, code) {
		if _, err := tx.Exec(ctx, `UPDATE orders SET return_code_tries = return_code_tries + 1 WHERE id::text = $1`, orderID); err != nil {
			return err
		}
		return &codeError{}
	}
	return nil
}

// BackAtStore puts a refused order's goods back on the shelf once the pilot returns them.
func BackAtStore(ctx context.Context, tx pgx.Tx, orderID string) error {
	rows, err := tx.Query(ctx, `SELECT i.offer_id::text, i.qty, o.store_id::text FROM order_items i JOIN orders o ON o.id = i.order_id
		WHERE i.order_id::text = $1 AND o.status = 'returned_to_store' AND i.status IN ('ok','substituted')`, orderID)
	if err != nil {
		return err
	}
	type back struct {
		offer, store string
		qty          int
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (back, error) {
		var b back
		return b, row.Scan(&b.offer, &b.qty, &b.store)
	})
	if err != nil {
		return err
	}
	for _, it := range items {
		if err := inventory.Adjust(ctx, tx, it.offer, it.qty, "return", "rto:"+orderID, "pilot"); err != nil {
			return err
		}
	}
	if len(items) > 0 {
		return inventory.RecountStore(ctx, tx, items[0].store)
	}
	return nil
}

// deliveryFee reads the delivery fee charged on an order's bill.
func (s *Service) deliveryFee(o *Order) int64 {
	var q struct {
		Fees []struct {
			Type        string `json:"type"`
			AmountPaise int64  `json:"amount_paise"`
		} `json:"fees"`
	}
	_ = jsonUnmarshal(o.Quote, &q)
	for _, f := range q.Fees {
		if f.Type == "delivery" {
			return f.AmountPaise
		}
	}
	return 0
}

// ExpireUnpaid cancels prepaid orders whose payment window passed (stock released, coupon and coins
// given back). An order whose UPI payment is claimed (the customer's UPI app said it went through, or
// a UTR was given) waits longer, orders.payment_claim_minutes, for the shop or finance to check it:
// that money may already be in the shop's account. Returns how many were cancelled.
func (s *Service) ExpireUnpaid(ctx context.Context) (int, error) {
	pay := s.Settings.Int("orders.payment_minutes")
	claim := max(s.Settings.Int("orders.payment_claim_minutes"), pay)
	return s.sweep(ctx, `SELECT o.id::text FROM orders o WHERE o.status = 'payment_pending'
		AND o.created_at < now() - make_interval(mins => $1::int)
		AND (o.created_at < now() - make_interval(mins => `+strconv.FormatInt(claim, 10)+`)
		  OR NOT EXISTS (SELECT 1 FROM payments p WHERE p.order_id = o.id AND p.status = 'claimed'))
		LIMIT 200`, pay, CausePlatform, "payment not received in time")
}

// KeepForCheck keeps a waiting order's stock held while the shop checks a claimed UPI payment
// (until the claim window ends).
func (s *Service) KeepForCheck(ctx context.Context, tx pgx.Tx, orderID string) error {
	minutes := max(s.Settings.Int("orders.payment_claim_minutes"), s.Settings.Int("orders.payment_minutes"))
	var created time.Time
	if err := tx.QueryRow(ctx, `SELECT created_at FROM orders WHERE id::text = $1 AND status = 'payment_pending'`, orderID).Scan(&created); err != nil {
		if db.IsNoRows(err) {
			return nil
		}
		return err
	}
	return inventory.Extend(ctx, tx, orderID, created.Add(time.Duration(minutes+5)*time.Minute))
}

// MarkPaidAfterCancel records a trusted payment for an order that was already cancelled (the money
// arrived, or was checked, too late). The order does not go ahead: the whole amount becomes a refund
// due. Who returns it follows where the money is: the shop for UPI paid straight to it (a store
// refund), the platform for online and platform-UPI payments (the payout worker).
func (s *Service) MarkPaidAfterCancel(ctx context.Context, tx pgx.Tx, orderID string, amountPaise int64, toStore bool, by string) error {
	o, err := lockOrder(ctx, tx, orderID)
	if err != nil {
		return err
	}
	if o.Status != "cancelled" {
		return httpx.Conflict("not_cancelled", "This order is not cancelled.")
	}
	if o.PaymentStatus == "paid" || o.PaymentStatus == "refund_due" || o.PaymentStatus == "refunded" {
		return httpx.Conflict("already_paid", "A payment is already recorded for this order.")
	}
	if amountPaise <= 0 || amountPaise != o.TotalPaise {
		return httpx.Unprocessable("amount_mismatch", "The amount paid does not match the order.")
	}
	if _, err := tx.Exec(ctx, `UPDATE orders SET paid_paise = $2, refund_due_paise = $2, payment_status = 'refund_due', updated_at = now() WHERE id::text = $1`,
		o.ID, amountPaise); err != nil {
		return err
	}
	if err := addEvent(ctx, tx, o.ID, o.Status, o.Status, "payment", by, "paid after the order was cancelled: full refund due"); err != nil {
		return err
	}
	if toStore {
		return s.storeRefund(ctx, tx, o.ID, "", storerefunds.ReasonCancelled)
	}
	return nil
}

// ExpireUnaccepted cancels orders the store did not accept in time, with a full refund.
func (s *Service) ExpireUnaccepted(ctx context.Context) (int, error) {
	return s.sweep(ctx, `SELECT id::text FROM orders WHERE status = 'placed' AND accept_by < now() AND $1::int >= 0 LIMIT 200`, 0, CauseStore, "the store did not accept in time")
}

// sweep cancels the orders a fixed query finds, each in its own transaction.
func (s *Service) sweep(ctx context.Context, query string, arg int64, cause, reason string) (int, error) {
	rows, err := s.Pool.Query(ctx, query, arg)
	if err != nil {
		return 0, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return 0, err
	}
	n := 0
	for _, id := range ids {
		err := db.WithTx(ctx, s.Pool, func(tx pgx.Tx) error {
			_, err := s.Cancel(ctx, tx, id, cause, "system", "", reason, false)
			return err
		})
		if err == nil {
			n++
		}
	}
	return n, nil
}

// prescriptionCleared refuses packing an order whose prescription the pharmacist has not approved.
func prescriptionCleared(ctx context.Context, q db.Querier, orderID string) error {
	var status string
	if err := q.QueryRow(ctx, `SELECT prescription_status FROM orders WHERE id::text = $1`, orderID).Scan(&status); err != nil {
		return err
	}
	switch status {
	case "pending":
		return httpx.Conflict("prescription_unchecked", "The pharmacist must check the prescription before packing.")
	case "rejected":
		return httpx.Conflict("prescription_rejected", "The prescription was not accepted: cancel the order with the reason.")
	}
	return nil
}
