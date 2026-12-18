package orders

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/coins"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/inventory"
	"hyperlocall/internal/media"
	"hyperlocall/internal/notify"
	"hyperlocall/internal/perms"
	"hyperlocall/internal/pilotdues"
	"hyperlocall/internal/pricing"
)

// jsonUnmarshal decodes JSON, ignoring errors the caller does not care about.
func jsonUnmarshal(raw []byte, v any) error { return json.Unmarshal(raw, v) }

// truncate shortens text to at most n characters.
func truncate(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > n {
		r = r[:n]
	}
	return string(r)
}

// lineValue reads one order line.
func lineValue(ctx context.Context, q db.Querier, orderID string, lineNo int) (offerID string, qty int, unit int64, status string, err error) {
	err = q.QueryRow(ctx, `SELECT offer_id::text, qty, unit_paise, status FROM order_items WHERE order_id::text = $1 AND line_no = $2 FOR UPDATE`,
		orderID, lineNo).Scan(&offerID, &qty, &unit, &status)
	if db.IsNoRows(err) {
		err = httpx.NotFound("No such line in this order.")
	}
	return
}

// reduceOrder lowers an order's total by a removed amount (before delivery): a prepaid order is
// refunded that amount (by the store, with direct pay), an unpaid one collects less. The store's dues
// fall by HyperLocall's share of the removed items: the commission, its GST and the TDS, in
// proportion to the bill (pricing.Reversal over the running total removed).
func (s *Service) reduceOrder(ctx context.Context, q db.Querier, o *Order, removedPaise int64) error {
	if removedPaise <= 0 {
		return nil
	}
	if err := s.reduceBill(ctx, q, o, removedPaise, true); err != nil {
		return err
	}
	return s.storeRefund(ctx, q, o.ID, "", "removed")
}

// reduceBill takes removedPaise off the order's bill and the store's dues. With refund, a paid
// order owes the customer that much back (refund_due); without, the caller gives it back another
// way (weight credits as coins).
func (s *Service) reduceBill(ctx context.Context, q db.Querier, o *Order, removedPaise int64, refund bool) error {
	var bill struct {
		ItemTotalPaise int64              `json:"item_total_paise"`
		Settlement     pricing.Settlement `json:"settlement"`
	}
	_ = jsonUnmarshal(o.Quote, &bill)
	var before int64
	if err := q.QueryRow(ctx, `SELECT removed_items_paise FROM orders WHERE id::text = $1`, o.ID).Scan(&before); err != nil {
		return err
	}
	cut := pricing.Reversal(bill.Settlement, bill.ItemTotalPaise, before+removedPaise).Minus(pricing.Reversal(bill.Settlement, bill.ItemTotalPaise, before))
	back := int64(0)
	if refund && (o.PaymentStatus == "paid" || o.PaymentStatus == "refund_due") {
		back = removedPaise
	}
	if _, err := q.Exec(ctx, `UPDATE orders SET total_paise = greatest(total_paise - $2, 0), item_total_paise = greatest(item_total_paise - $2, 0),
		store_dues_paise = store_dues_paise - $3, refund_due_paise = refund_due_paise + $4, removed_items_paise = removed_items_paise + $2,
		payment_status = CASE WHEN $4 > 0 THEN 'refund_due' ELSE payment_status END, updated_at = now() WHERE id::text = $1`,
		o.ID, removedPaise, cut.DuesPaise(), back); err != nil {
		return err
	}
	if back > 0 {
		o.PaymentStatus = "refund_due"
	}
	return nil
}

// MarkOutOfStock removes a line the store cannot supply: its hold is released and its value comes
// off the bill (refunded if already paid).
func (s *Service) MarkOutOfStock(ctx context.Context, tx pgx.Tx, p auth.Principal, orderID string, lineNo int) error {
	if err := perms.RequireStoreRole(p, perms.StoreRoles...); err != nil {
		return err
	}
	o, err := storeOrder(ctx, tx, p, orderID)
	if err != nil {
		return err
	}
	if !slices.Contains([]string{"accepted", "packing"}, o.Status) {
		return httpx.Conflict("too_late", "Items can only be changed while packing.")
	}
	offer, qty, unit, status, err := lineValue(ctx, tx, o.ID, lineNo)
	if err != nil {
		return err
	}
	if status != "ok" {
		return httpx.Conflict("line_changed", "This line was already changed.")
	}
	if _, err := tx.Exec(ctx, `UPDATE order_items SET status = 'out_of_stock' WHERE order_id::text = $1 AND line_no = $2`, o.ID, lineNo); err != nil {
		return err
	}
	if err := inventory.ReleaseOffer(ctx, tx, o.ID, offer); err != nil {
		return err
	}
	if err := s.reduceOrder(ctx, tx, o, unit*int64(qty)); err != nil {
		return err
	}
	return addEvent(ctx, tx, o.ID, o.Status, o.Status, "partner", p.ID, "an item was out of stock")
}

// WeighLine records the packed weight of a loose item (MASTER_PROMPT 5.20 step 4). The customer pays
// for what was packed, never more than ordered: a lighter weight lowers the line's price (rounded
// down, in the customer's favour) and HyperLocall's share falls with it; a heavier weight changes
// nothing (no basket sneaking). Each line is weighed once, while packing.
func (s *Service) WeighLine(ctx context.Context, tx pgx.Tx, p auth.Principal, orderID string, lineNo, weighedG int) error {
	if err := perms.RequireStoreRole(p, perms.StoreRoles...); err != nil {
		return err
	}
	o, err := storeOrder(ctx, tx, p, orderID)
	if err != nil {
		return err
	}
	if !slices.Contains([]string{"accepted", "packing"}, o.Status) {
		return httpx.Conflict("too_late", "Items can only be weighed while packing.")
	}
	var qty int
	var linePaise int64
	var status string
	var unitG *int
	var loose bool
	var already *int
	err = tx.QueryRow(ctx, `SELECT i.qty, i.line_paise, i.status, pr.weight_g, pr.sold_loose, i.weighed_g FROM order_items i
		JOIN offers f ON f.id = i.offer_id JOIN products pr ON pr.id = f.product_id
		WHERE i.order_id::text = $1 AND i.line_no = $2 FOR UPDATE OF i`, o.ID, lineNo).Scan(&qty, &linePaise, &status, &unitG, &loose, &already)
	if db.IsNoRows(err) {
		return httpx.NotFound("No such line in this order.")
	}
	if err != nil {
		return err
	}
	if !loose || unitG == nil {
		return httpx.Unprocessable("not_loose", "Only items sold loose are weighed.")
	}
	if status != "ok" || already != nil {
		return httpx.Conflict("line_changed", "This line was already changed or weighed.")
	}
	ordered := *unitG * qty
	if weighedG < 1 || weighedG > 2*ordered {
		return httpx.Unprocessable("bad_weight", "Enter the packed weight in grams.")
	}
	newLine := linePaise - WeightDelta(linePaise, ordered, weighedG)
	if _, err := tx.Exec(ctx, `UPDATE order_items SET weighed_g = $3, line_paise = $4 WHERE order_id::text = $1 AND line_no = $2`,
		o.ID, lineNo, weighedG, newLine); err != nil {
		return err
	}
	if err := s.reduceForWeight(ctx, tx, o, lineNo, linePaise-newLine); err != nil {
		return err
	}
	return addEvent(ctx, tx, o.ID, o.Status, o.Status, "partner", p.ID, fmt.Sprintf("line %d weighed: %d g of %d g", lineNo, weighedG, ordered))
}

// ProposeSubstitution offers the customer a replacement for a line (another item of this store, or
// fewer of the same). The customer never pays more than the original line.
func (s *Service) ProposeSubstitution(ctx context.Context, tx pgx.Tx, p auth.Principal, orderID string, lineNo int, newOfferID string, newQty int) error {
	if err := perms.RequireStoreRole(p, perms.StoreRoles...); err != nil {
		return err
	}
	o, err := storeOrder(ctx, tx, p, orderID)
	if err != nil {
		return err
	}
	if !slices.Contains([]string{"accepted", "packing"}, o.Status) {
		return httpx.Conflict("too_late", "Items can only be changed while packing.")
	}
	offer, qty, unit, status, err := lineValue(ctx, tx, o.ID, lineNo)
	if err != nil {
		return err
	}
	var pref string
	_ = tx.QueryRow(ctx, `SELECT substitution_pref FROM order_items WHERE order_id::text = $1 AND line_no = $2`, o.ID, lineNo).Scan(&pref)
	if status != "ok" || pref == "none" {
		return httpx.Conflict("no_substitutes", "The customer asked for no substitutes on this item.")
	}
	name := ""
	newUnit := unit
	if newOfferID == "" || newOfferID == offer {
		if newQty < 1 || newQty >= qty {
			return httpx.Unprocessable("bad_qty", "Offer fewer than were ordered.")
		}
		newOfferID = ""
		_ = tx.QueryRow(ctx, `SELECT name FROM order_items WHERE order_id::text = $1 AND line_no = $2`, o.ID, lineNo).Scan(&name)
	} else {
		var free int
		err := tx.QueryRow(ctx, `SELECT p.name, o.price_paise, coalesce(sk.on_hand - sk.held, 0) FROM offers o JOIN products p ON p.id = o.product_id
			LEFT JOIN stock sk ON sk.offer_id = o.id WHERE o.id::text = $1 AND o.store_id::text = $2 AND o.is_active AND p.status = 'approved'`,
			newOfferID, o.StoreID).Scan(&name, &newUnit, &free)
		if db.IsNoRows(err) {
			return httpx.NotFound("That replacement is not sold by your store.")
		}
		if err != nil {
			return err
		}
		if newQty < 1 || newQty > free {
			return httpx.Conflict("not_enough_stock", "Not enough of the replacement in stock.")
		}
		// The customer pays at most the original line: the store keeps the price promise.
		if newUnit*int64(newQty) > unit*int64(qty) {
			newUnit = unit * int64(qty) / int64(newQty)
		}
	}
	var newOffer *string
	if newOfferID != "" {
		newOffer = &newOfferID
	}
	expires := s.now().Add(time.Duration(s.Settings.Int("orders.substitution_reply_minutes")) * time.Minute)
	_, err = tx.Exec(ctx, `INSERT INTO substitutions (order_id, line_no, new_offer_id, new_name, new_qty, new_unit_paise, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`, o.ID, lineNo, newOffer, name, newQty, max(newUnit, 1), expires)
	if db.IsUniqueViolation(err, "") {
		return httpx.Conflict("already_proposed", "A substitution for this item is waiting for the customer.")
	}
	if err != nil {
		return err
	}
	return s.Notify.Send(ctx, tx, o.UserID, "customer", notify.Note{Kind: "order.substitution", Title: "Please answer: a replacement",
		Body: "The store offers " + name + " instead. No answer in time means the item is removed and refunded.",
		Data: map[string]string{"order_id": o.ID, "screen": "order"}, Priority: notify.PriorityHigh, Collapse: "substitution:" + o.ID})
}

// DecideSubstitution is the customer's answer. Accepting changes the line (refunding any lower
// price); rejecting (or no answer in time) removes the item and refunds it.
func (s *Service) DecideSubstitution(ctx context.Context, tx pgx.Tx, userID, orderID, substitutionID string, accept bool) error {
	o, err := lockOrder(ctx, tx, orderID)
	if err != nil {
		return err
	}
	if o.UserID != userID {
		return httpx.NotFound("Order not found.")
	}
	return s.decide(ctx, tx, o, substitutionID, accept, "customer", userID)
}

// decide applies a substitution answer.
func (s *Service) decide(ctx context.Context, tx pgx.Tx, o *Order, substitutionID string, accept bool, actor, actorID string) error {
	var lineNo, newQty int
	var newOffer *string
	var newUnit int64
	var name string
	err := tx.QueryRow(ctx, `SELECT line_no, new_offer_id::text, new_qty, new_unit_paise, new_name FROM substitutions
		WHERE id::text = $1 AND order_id::text = $2 AND status = 'proposed' FOR UPDATE`, substitutionID, o.ID).Scan(&lineNo, &newOffer, &newQty, &newUnit, &name)
	if db.IsNoRows(err) {
		return httpx.NotFound("No such open substitution.")
	}
	if err != nil {
		return err
	}
	offer, qty, unit, _, err := lineValue(ctx, tx, o.ID, lineNo)
	if err != nil {
		return err
	}
	status := "rejected"
	if accept {
		status = "accepted"
	}
	if _, err := tx.Exec(ctx, `UPDATE substitutions SET status = $2, decided_at = now() WHERE id::text = $1`, substitutionID, status); err != nil {
		return err
	}
	if !accept {
		if _, err := tx.Exec(ctx, `UPDATE order_items SET status = 'removed' WHERE order_id::text = $1 AND line_no = $2`, o.ID, lineNo); err != nil {
			return err
		}
		if err := inventory.ReleaseOffer(ctx, tx, o.ID, offer); err != nil {
			return err
		}
		return s.reduceOrder(ctx, tx, o, unit*int64(qty))
	}
	// Swap the hold to the replacement (or keep fewer of the same), then change the line.
	if err := inventory.ReleaseOffer(ctx, tx, o.ID, offer); err != nil {
		return err
	}
	target := offer
	if newOffer != nil {
		target = *newOffer
	}
	if err := inventory.Hold(ctx, tx, o.ID, []inventory.Line{{OfferID: target, Qty: newQty}}, 2*time.Hour); err != nil {
		return err
	}
	if err := inventory.Extend(ctx, tx, o.ID, o.WindowEnd.Add(24*time.Hour)); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE order_items SET status = 'substituted', offer_id = $3, name = $4, qty = $5, unit_paise = $6, line_paise = $5::int * $6::bigint
		WHERE order_id::text = $1 AND line_no = $2`, o.ID, lineNo, target, name, newQty, newUnit); err != nil {
		return err
	}
	if err := s.reduceOrder(ctx, tx, o, unit*int64(qty)-newUnit*int64(newQty)); err != nil {
		return err
	}
	return addEvent(ctx, tx, o.ID, o.Status, o.Status, actor, actorID, "substitution "+status)
}

// ExpireSubstitutions treats unanswered substitutions as "no" (the item is removed and refunded).
func (s *Service) ExpireSubstitutions(ctx context.Context) (int, error) {
	rows, err := s.Pool.Query(ctx, `SELECT id::text, order_id::text FROM substitutions WHERE status = 'proposed' AND expires_at < now() LIMIT 200`)
	if err != nil {
		return 0, err
	}
	type open struct{ id, order string }
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (open, error) {
		var o open
		return o, row.Scan(&o.id, &o.order)
	})
	if err != nil {
		return 0, err
	}
	n := 0
	for _, it := range list {
		err := db.WithTx(ctx, s.Pool, func(tx pgx.Tx) error {
			o, err := lockOrder(ctx, tx, it.order)
			if err != nil {
				return err
			}
			if err := s.decide(ctx, tx, o, it.id, false, "system", ""); err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `UPDATE substitutions SET status = 'expired' WHERE id::text = $1`, it.id)
			return err
		})
		if err == nil {
			n++
		}
	}
	return n, nil
}

// ---------------------------------------------------------------- returns

// ReturnLine is one line the customer wants to return.
type ReturnLine struct {
	LineNo int    `json:"line_no"`
	Qty    int    `json:"qty"`
	Serial string `json:"serial"`
}

// customerFault reports whether a reason is the customer's choice (the pickup fee applies).
func customerFault(reason string) bool { return reason == "size" || reason == "changed_mind" }

// allowedReasons lists the reasons each return condition accepts.
var allowedReasons = map[string][]string{
	"reported_at_delivery": {"wrong_item", "damaged", "missing_part"},
	"defects_only":         {"wrong_item", "damaged", "defective", "missing_part"},
	"size_or_defect":       {"wrong_item", "damaged", "defective", "size", "missing_part"},
	"unopened":             {"wrong_item", "damaged", "defective", "changed_mind", "missing_part"},
}

// RequestReturn opens a return for a delivered order, checking each line's window and condition. It
// returns the return id and the pickup code the customer gives the pilot.
func (s *Service) RequestReturn(ctx context.Context, tx pgx.Tx, userID, orderID, reason, note string, lines []ReturnLine, photoIDs []string) (string, string, error) {
	o, err := lockOrder(ctx, tx, orderID)
	if err != nil {
		return "", "", err
	}
	if o.UserID != userID {
		return "", "", httpx.NotFound("Order not found.")
	}
	if o.Status != "delivered" && o.Status != "rated" && o.Status != "settled" {
		return "", "", httpx.Conflict("not_delivered", "Returns open after delivery.")
	}
	if len(lines) == 0 || len(lines) > 100 || len(photoIDs) > 6 {
		return "", "", httpx.Unprocessable("bad_return", "Choose the items to return (and up to 6 photos).")
	}
	if err := media.Owned(ctx, tx, photoIDs, auth.Principal{Kind: auth.KindCustomer, ID: userID}); err != nil {
		return "", "", err
	}
	var deliveredAt time.Time
	if err := tx.QueryRow(ctx, `SELECT delivered_at FROM orders WHERE id::text = $1`, o.ID).Scan(&deliveredAt); err != nil {
		return "", "", err
	}
	now := s.now()
	value := int64(0)
	for _, l := range lines {
		var qty int
		var linePaise int64
		var hours int
		var condition, status string
		err := tx.QueryRow(ctx, `SELECT qty, line_paise, return_window_hours, return_condition, status FROM order_items WHERE order_id::text = $1 AND line_no = $2`,
			o.ID, l.LineNo).Scan(&qty, &linePaise, &hours, &condition, &status)
		if db.IsNoRows(err) || (status != "ok" && status != "substituted") {
			return "", "", httpx.NotFound("No such item in this order.")
		}
		if err != nil {
			return "", "", err
		}
		if l.Qty < 1 || l.Qty > qty {
			return "", "", httpx.Unprocessable("bad_qty", "You can return up to the number delivered.")
		}
		if condition == "reported_at_delivery" {
			hours = int(s.Settings.Int("returns.fresh_report_hours"))
		}
		if condition == "none" || now.After(deliveredAt.Add(time.Duration(hours)*time.Hour)) {
			return "", "", httpx.Unprocessable("return_window_closed", "The return window for this item has closed, or it cannot be returned.")
		}
		if !slices.Contains(allowedReasons[condition], reason) {
			return "", "", httpx.Unprocessable("reason_not_allowed", "This item can be returned only if it is wrong, damaged or defective.")
		}
		value += linePaise * int64(l.Qty) / int64(qty) // the line's own value (a weighed line may be worth less)
	}
	var direct bool
	if err := tx.QueryRow(ctx, `SELECT direct_pilot_pay FROM orders WHERE id::text = $1`, o.ID).Scan(&direct); err != nil {
		return "", "", err
	}
	fee := int64(0)
	if customerFault(reason) {
		fee = min(s.Settings.Int("returns.pickup_fee_paise"), value)
	}
	// The pickup leg's pilot is paid directly (DECISIONS): by the customer at pickup for their own
	// choice, by the store on the Return OTP for its fault. With direct pilot pay the customer pays
	// the pilot at the door instead of having a pickup fee taken from the refund.
	pilotPay, payer := s.Settings.Int("returns.pilot_pay_paise"), "store"
	if customerFault(reason) {
		payer = "customer"
		if direct {
			fee = 0
		}
	}
	status := "approved"
	if value > s.Settings.Int("returns.review_above_paise") {
		status = "needs_review"
	}
	code := randomFrom("0123456789", 4)
	sealed, err := s.seal(code)
	if err != nil {
		return "", "", err
	}
	if photoIDs == nil {
		photoIDs = []string{}
	}
	var id string
	err = tx.QueryRow(ctx, `INSERT INTO returns (order_id, user_id, store_id, status, reason, note, photo_ids, customer_fault, pickup_fee_paise, item_value_paise, pickup_code_sealed,
		pilot_pay_paise, pilot_payer)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13) RETURNING id::text`,
		o.ID, userID, o.StoreID, status, reason, truncate(note, 500), photoIDs, customerFault(reason), fee, value, sealed, pilotPay, payer).Scan(&id)
	if db.IsUniqueViolation(err, "") {
		return "", "", httpx.Conflict("return_open", "A return is already open for this order.")
	}
	if err != nil {
		return "", "", err
	}
	for _, l := range lines {
		if _, err := tx.Exec(ctx, `INSERT INTO return_items (return_id, line_no, qty, serial) VALUES ($1, $2, $3, $4)`, id, l.LineNo, l.Qty, truncate(l.Serial, 40)); err != nil {
			return "", "", err
		}
	}
	return id, code, returnEvent(ctx, tx, id, status, "customer", userID, reason)
}

// returnEvent records one step of a return's timeline.
func returnEvent(ctx context.Context, q db.Querier, id, status, actor, actorID, note string) error {
	_, err := q.Exec(ctx, `INSERT INTO return_events (return_id, status, actor_type, actor_id, note) VALUES ($1, $2, $3, $4, $5)`, id, status, actor, actorID, note)
	return err
}

// returnRow is a locked return.
type returnRow struct {
	Status, StoreID, OrderID, UserID, Sealed string
	Tries                                    int
	Fault                                    bool
	Value, Fee                               int64
	// Credit is the part of the item's value that paid for a new size (an exchange).
	Credit int64
	// ExchangeOrderID is the order delivering the new size, if this is an exchange.
	ExchangeOrderID *string
	// PilotID is the pilot of the pickup leg (nil until claimed or picked up); PilotPay and Payer are
	// what that pilot is owed and by whom (store or customer).
	PilotID        *string
	PilotPay       int64
	Payer          string
	HandoverSealed string
	HandoverTries  int
}

// lockReturn reads and locks a return.
func lockReturn(ctx context.Context, q db.Querier, id string) (returnRow, error) {
	var r returnRow
	err := q.QueryRow(ctx, `SELECT status, store_id::text, order_id::text, user_id::text, pickup_code_sealed, pickup_code_tries, customer_fault, item_value_paise,
		pickup_fee_paise, exchange_credit_paise, exchange_order_id::text, pilot_id::text, pilot_pay_paise, pilot_payer, handover_code_sealed, handover_code_tries
		FROM returns WHERE id::text = $1 FOR UPDATE`, id).
		Scan(&r.Status, &r.StoreID, &r.OrderID, &r.UserID, &r.Sealed, &r.Tries, &r.Fault, &r.Value, &r.Fee, &r.Credit, &r.ExchangeOrderID,
			&r.PilotID, &r.PilotPay, &r.Payer, &r.HandoverSealed, &r.HandoverTries)
	if db.IsNoRows(err) {
		err = httpx.NotFound("No such return.")
	}
	return r, err
}

// ReviewReturn is the store's manager approving or rejecting a return above the review amount.
func (s *Service) ReviewReturn(ctx context.Context, tx pgx.Tx, p auth.Principal, returnID string, approve bool, note string) error {
	if err := perms.RequireManage(p); err != nil {
		return err
	}
	rr, err := lockReturn(ctx, tx, returnID)
	if err != nil {
		return err
	}
	if rr.StoreID != p.StoreID || rr.Status != "needs_review" {
		return httpx.NotFound("No such return waiting for review.")
	}
	next := "approved"
	if !approve {
		next = "disputed" // a store's refusal goes to support, who decides (5.16.7)
	}
	if _, err := tx.Exec(ctx, `UPDATE returns SET status = $2, decision_note = $3, decided_by = $4, updated_at = now() WHERE id::text = $1`,
		returnID, next, truncate(note, 300), "user:"+p.ID); err != nil {
		return err
	}
	return returnEvent(ctx, tx, returnID, next, "partner", p.ID, note)
}

// ClaimReturn is a pilot taking an approved return's pickup leg. Only one pilot holds it; the leg
// holds no dispatch tokens (return legs are free of the dispatch fee).
func (s *Service) ClaimReturn(ctx context.Context, tx pgx.Tx, pilotID, returnID string) error {
	rr, err := lockReturn(ctx, tx, returnID)
	if err != nil {
		return err
	}
	if rr.Status != "approved" || (rr.PilotID != nil && *rr.PilotID != pilotID) {
		return httpx.Conflict("not_available", "This return pickup is not available.")
	}
	if rr.PilotID != nil {
		return nil // already this pilot's
	}
	if _, err := tx.Exec(ctx, `UPDATE returns SET pilot_id = $2, claimed_at = now(), updated_at = now() WHERE id::text = $1`, returnID, pilotID); err != nil {
		return err
	}
	return returnEvent(ctx, tx, returnID, "approved", "pilot", pilotID, "pickup claimed")
}

// PickUpReturn is the pilot collecting a return with the customer's code. A Return OTP is made for
// the hand-over at the store. When the return was the customer's choice, the customer pays the pilot
// for the leg now (recorded as a direct due; HyperLocall never handles it).
func (s *Service) PickUpReturn(ctx context.Context, tx pgx.Tx, pilotID, returnID, code string) error {
	rr, err := lockReturn(ctx, tx, returnID)
	if err != nil {
		return err
	}
	if rr.Status != "approved" {
		return httpx.Conflict("not_ready", "This return is not ready for pickup.")
	}
	if rr.PilotID != nil && *rr.PilotID != pilotID {
		return httpx.NotFound("No such return.")
	}
	if int64(rr.Tries) >= s.Settings.Int("orders.code_tries") {
		return httpx.TooMany("Too many wrong codes. Please call support.")
	}
	if !s.codeMatches(rr.Sealed, code) {
		if _, err := tx.Exec(ctx, `UPDATE returns SET pickup_code_tries = pickup_code_tries + 1 WHERE id::text = $1`, returnID); err != nil {
			return err
		}
		return &codeError{}
	}
	handover, err := s.seal(randomFrom("0123456789", 4))
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE returns SET status = 'picked_up', pilot_id = $2, claimed_at = coalesce(claimed_at, now()), handover_code_sealed = $3,
		handover_code_tries = 0, updated_at = now() WHERE id::text = $1`, returnID, pilotID, handover); err != nil {
		return err
	}
	if rr.Payer == "customer" {
		if err := pilotdues.OweForReturn(ctx, tx, rr.OrderID, returnID, pilotID, pilotdues.PayerCustomer, rr.UserID, rr.PilotPay); err != nil {
			return err
		}
	}
	return returnEvent(ctx, tx, returnID, "picked_up", "pilot", pilotID, "")
}

// ReturnHandoverCode is the Return OTP the store shows the pilot who brings a return back (owner,
// manager or staff of the return's store), until the goods are handed over.
func (s *Service) ReturnHandoverCode(ctx context.Context, q db.Querier, p auth.Principal, returnID string) (string, error) {
	if err := perms.RequireStoreRole(p, perms.RoleOwner, perms.RoleManager, perms.RoleStaff); err != nil {
		return "", err
	}
	var sealed, status string
	err := q.QueryRow(ctx, `SELECT handover_code_sealed, status FROM returns WHERE id::text = $1 AND store_id::text = $2`, returnID, p.StoreID).Scan(&sealed, &status)
	if db.IsNoRows(err) || (err == nil && (status != "picked_up" || sealed == "")) {
		return "", httpx.NotFound("No return on its way to this store.")
	}
	if err != nil {
		return "", err
	}
	return s.Box.Open(sealed)
}

// HandOverReturn is the pilot handing a return to the store with the store's Return OTP. The goods
// are then at the store for inspection; for the store's own fault the store now owes the pilot.
func (s *Service) HandOverReturn(ctx context.Context, tx pgx.Tx, pilotID, returnID, code string) error {
	rr, err := lockReturn(ctx, tx, returnID)
	if err != nil {
		return err
	}
	if rr.Status != "picked_up" || rr.PilotID == nil || *rr.PilotID != pilotID {
		return httpx.NotFound("No such return on its way.")
	}
	if int64(rr.HandoverTries) >= s.Settings.Int("orders.code_tries") {
		return httpx.TooMany("Too many wrong codes. Please call support.")
	}
	if !s.codeMatches(rr.HandoverSealed, code) {
		if _, err := tx.Exec(ctx, `UPDATE returns SET handover_code_tries = handover_code_tries + 1 WHERE id::text = $1`, returnID); err != nil {
			return err
		}
		return &codeError{}
	}
	return s.atStore(ctx, tx, returnID, rr, "pilot", pilotID)
}

// atStore marks a return's goods as back at the store (Return OTP, or the store inspecting them),
// and records the store's due to the pilot when the store was at fault. Recorded once.
func (s *Service) atStore(ctx context.Context, tx pgx.Tx, returnID string, rr returnRow, actor, actorID string) error {
	if _, err := tx.Exec(ctx, `UPDATE returns SET status = 'at_store', at_store_at = now(), updated_at = now() WHERE id::text = $1`, returnID); err != nil {
		return err
	}
	if rr.Payer == "store" && rr.PilotID != nil {
		if err := pilotdues.OweForReturn(ctx, tx, rr.OrderID, returnID, *rr.PilotID, pilotdues.PayerStore, rr.StoreID, rr.PilotPay); err != nil {
			return err
		}
	}
	return returnEvent(ctx, tx, returnID, "at_store", actor, actorID, "")
}

// InspectReturn is the store checking the returned items. Accepting puts the stock back (a serial-
// tracked item must come back with the same serial) and records the refund due: the item value, less
// the pickup fee when the return was the customer's choice. Disputing sends it to support.
func (s *Service) InspectReturn(ctx context.Context, tx pgx.Tx, p auth.Principal, returnID string, accept bool, note string) (int64, error) {
	if err := perms.RequireStoreRole(p, perms.RoleOwner, perms.RoleManager, perms.RoleStaff); err != nil {
		return 0, err
	}
	rr, err := lockReturn(ctx, tx, returnID)
	if err != nil {
		return 0, err
	}
	if rr.StoreID != p.StoreID || (rr.Status != "picked_up" && rr.Status != "at_store") {
		return 0, httpx.NotFound("No such return waiting for inspection.")
	}
	// Inspecting goods the pilot brought without the Return OTP still proves they are back: the pilot
	// is owed the same as with the OTP.
	if rr.Status == "picked_up" {
		if err := s.atStore(ctx, tx, returnID, rr, "partner", p.ID); err != nil {
			return 0, err
		}
	}
	if !accept {
		if len(strings.TrimSpace(note)) < 3 {
			return 0, httpx.Unprocessable("reason_required", "Say what is wrong with the returned item.")
		}
		if _, err := tx.Exec(ctx, `UPDATE returns SET status = 'disputed', decision_note = $2, updated_at = now() WHERE id::text = $1`, returnID, truncate(note, 300)); err != nil {
			return 0, err
		}
		return 0, returnEvent(ctx, tx, returnID, "disputed", "partner", p.ID, note)
	}
	return s.acceptReturn(ctx, tx, returnID, rr, "partner", p.ID, note)
}

// acceptReturn puts the stock back and records the refund: the item's value less the pickup fee and
// less the part that already paid for a new size (an exchange; a credit note covers that part).
func (s *Service) acceptReturn(ctx context.Context, tx pgx.Tx, returnID string, rr returnRow, actor, actorID, note string) (int64, error) {
	orderID, userID, storeID := rr.OrderID, rr.UserID, rr.StoreID
	rows, err := tx.Query(ctx, `SELECT ri.qty, ri.serial, oi.offer_id::text, oi.serial, o.serial_tracked FROM return_items ri
		JOIN order_items oi ON oi.order_id::text = $2 AND oi.line_no = ri.line_no JOIN offers o ON o.id = oi.offer_id WHERE ri.return_id::text = $1`, returnID, orderID)
	if err != nil {
		return 0, err
	}
	type item struct {
		qty                 int
		serial, offer, sold string
		tracked             bool
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (item, error) {
		var it item
		return it, row.Scan(&it.qty, &it.serial, &it.offer, &it.sold, &it.tracked)
	})
	if err != nil {
		return 0, err
	}
	for _, it := range items {
		if it.tracked && (it.serial == "" || (it.sold != "" && it.serial != it.sold)) {
			return 0, httpx.Unprocessable("serial_mismatch", "The serial or IMEI of the returned item does not match the one sold.")
		}
		if err := inventory.Adjust(ctx, tx, it.offer, it.qty, "return", "return:"+returnID, actor+":"+actorID); err != nil {
			return 0, err
		}
	}
	refund := max(rr.Value-rr.Fee-rr.Credit, 0)
	if rr.Credit > 0 && s.CreditNote != nil {
		if err := s.CreditNote(ctx, tx, orderID, rr.Credit, "size exchange", "exchange:"+returnID); err != nil {
			return 0, err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE returns SET status = 'accepted', refund_paise = $2, decision_note = $3, updated_at = now() WHERE id::text = $1`,
		returnID, refund, truncate(note, 300)); err != nil {
		return 0, err
	}
	var direct bool
	if err := tx.QueryRow(ctx, `SELECT direct_pilot_pay FROM orders WHERE id::text = $1`, orderID).Scan(&direct); err != nil {
		return 0, err
	}
	// HyperLocall gives back its share of the returned items (commission, its GST, TDS): at once when
	// it collected the money (it pays the refund itself); with direct pay only once the store's refund
	// or replacement reaches the customer (RestoreCommission, called when the refund is settled).
	if !direct && s.ReturnReversal != nil {
		if err := s.ReturnReversal(ctx, tx, orderID, returnID, rr.Value); err != nil {
			return 0, err
		}
	}
	if refund > 0 {
		if _, err := tx.Exec(ctx, `UPDATE orders SET refund_due_paise = least(refund_due_paise + $2, paid_paise), payment_status = 'refund_due' WHERE id::text = $1`,
			orderID, refund); err != nil {
			return 0, err
		}
	}
	if direct {
		// The store refunds the customer itself, and its credit note is issued now (the platform's
		// refunds issue theirs when paid).
		if refund > 0 && s.CreditNote != nil {
			if err := s.CreditNote(ctx, tx, orderID, refund, "return", "return:"+returnID); err != nil {
				return 0, err
			}
		}
		if err := s.storeRefund(ctx, tx, orderID, returnID, "return"); err != nil {
			return 0, err
		}
		if refund == 0 {
			// Nothing to pay back (the pickup fee or a new size took it all): the return is done.
			if _, err := tx.Exec(ctx, `UPDATE returns SET status = 'refunded' WHERE id::text = $1`, returnID); err != nil {
				return 0, err
			}
			if s.RestoreCommission != nil {
				if err := s.RestoreCommission(ctx, tx, returnID); err != nil {
					return 0, err
				}
			}
		}
	}
	// Coins earned on this order are taken back for the returned part (whole order, kept simple).
	if err := coins.ReverseEarn(ctx, tx, userID, orderID); err != nil {
		return 0, err
	}
	if err := inventory.RecountStore(ctx, tx, storeID); err != nil {
		return 0, err
	}
	return refund, returnEvent(ctx, tx, returnID, "accepted", actor, actorID, note)
}

// DecideDispute is support's decision on a disputed return (with the timeline already recorded).
func (s *Service) DecideDispute(ctx context.Context, tx pgx.Tx, admin auth.Principal, returnID string, refund bool, note string) (int64, error) {
	rr, err := lockReturn(ctx, tx, returnID)
	if err != nil {
		return 0, err
	}
	if rr.Status != "disputed" {
		return 0, httpx.Conflict("not_disputed", "Only a disputed return can be decided.")
	}
	if len(strings.TrimSpace(note)) < 3 {
		return 0, httpx.Unprocessable("reason_required", "Write the decision; both sides will see it.")
	}
	if !refund {
		if _, err := tx.Exec(ctx, `UPDATE returns SET status = 'rejected', decision_note = $2, decided_by = $3, updated_at = now() WHERE id::text = $1`,
			returnID, truncate(note, 300), "admin:"+admin.ID); err != nil {
			return 0, err
		}
		// An exchange whose returned item is not accepted: the new size was paid with that item, so
		// its value becomes the customer's dues on the next bill.
		if rr.Credit > 0 && rr.ExchangeOrderID != nil {
			if _, err := tx.Exec(ctx, `INSERT INTO customer_dues (user_id, order_id, amount_paise, reason) VALUES ($1, $2, $3, 'Exchange: returned item not accepted')
				ON CONFLICT (order_id) DO NOTHING`, rr.UserID, *rr.ExchangeOrderID, rr.Credit); err != nil {
				return 0, err
			}
		}
		return 0, returnEvent(ctx, tx, returnID, "rejected", "admin", admin.ID, note)
	}
	return s.acceptReturn(ctx, tx, returnID, rr, "admin", admin.ID, note)
}

// ---------------------------------------------------------------- reviews

// Review leaves (or replaces nothing: one per target per order) a rating for a delivered order. The
// first review moves the order to "rated"; ratings are averaged onto the store and the pilot.
func (s *Service) Review(ctx context.Context, tx pgx.Tx, userID, orderID, targetType string, rating int, body string) error {
	o, err := lockOrder(ctx, tx, orderID)
	if err != nil {
		return err
	}
	if o.UserID != userID {
		return httpx.NotFound("Order not found.")
	}
	if o.Status != "delivered" && o.Status != "rated" && o.Status != "settled" {
		return httpx.Conflict("not_delivered", "You can rate an order once it is delivered.")
	}
	if rating < 1 || rating > 5 || !slices.Contains([]string{"store", "pilot", "professional"}, targetType) {
		return httpx.Unprocessable("bad_review", "Rate the store, the pilot or the professional from 1 to 5.")
	}
	target := o.StoreID
	switch targetType {
	case "store":
		if o.StoreID == "" {
			return httpx.Unprocessable("no_store", "A parcel has no store to rate; rate the pilot instead.")
		}
	case "pilot":
		if o.PilotID == nil {
			return httpx.Unprocessable("no_pilot", "This order had no pilot.")
		}
		target = *o.PilotID
	case "professional":
		var pro *string
		if err := tx.QueryRow(ctx, `SELECT professional_id::text FROM bookings WHERE order_id::text = $1`, o.ID).Scan(&pro); err != nil && !db.IsNoRows(err) {
			return err
		}
		if pro == nil {
			return httpx.Unprocessable("no_professional", "This order had no professional.")
		}
		target = *pro
	}
	_, err = tx.Exec(ctx, `INSERT INTO reviews (order_id, user_id, target_type, target_id, rating, body) VALUES ($1, $2, $3, $4, $5, $6)`,
		o.ID, userID, targetType, target, rating, truncate(body, 1000))
	if db.IsUniqueViolation(err, "") {
		return httpx.Conflict("already_reviewed", "You have already rated this.")
	}
	if err != nil {
		return err
	}
	table, key := "stores", "id"
	switch targetType {
	case "pilot":
		table, key = "pilots", "user_id"
	case "professional":
		table, key = "partner_staff", "id"
	}
	// table and key are fixed names chosen above.
	if _, err := tx.Exec(ctx, `UPDATE `+table+` SET rating_count = rating_count + 1,
		rating_avg_x100 = (rating_avg_x100 * rating_count + $2 * 100) / (rating_count + 1) WHERE `+key+`::text = $1`, target, rating); err != nil {
		return err
	}
	if o.Status == "delivered" {
		return setStatus(ctx, tx, o, "rated", "customer", userID, "")
	}
	return nil
}
