// Package storerefunds records refunds a store owes a customer directly (MASTER_PROMPT 5.20 step 4,
// DECISIONS T50). With direct pay the customer paid the store, so HyperLocall never holds the money
// and never pays the refund. The store pays it, in one of four ways:
//   - UPI: the store pays the customer's UPI ID and enters the UTR (a UTR can be used once) with a
//     proof photo; the customer is told at once and reminded after a day, and confirms, or it
//     counts as paid after a while (returns.upi_confirm_hours, 48 h) unless they dispute it (Lawyer);
//   - cash: the store hands over the cash and types the code from the customer's app;
//   - a replacement or a voucher for the same store: only if the customer accepts it (a refund in
//     money is always the customer's right; no dark patterns).
//
// A store that leaves a refund unpaid past the deadline, or a picked-up return uninspected, cannot
// accept new orders until it catches up.
package storerefunds

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"math/big"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/inventory"
	"hyperlocall/internal/media"
	"hyperlocall/internal/notify"
	"hyperlocall/internal/perms"
	"hyperlocall/internal/secretbox"
	"hyperlocall/internal/settings"
)

// Why a refund is owed (store_refunds.reason).
const (
	ReasonReturn    = "return"    // items returned after delivery
	ReasonRemoved   = "removed"   // items taken off a paid order before delivery
	ReasonCancelled = "cancelled" // a paid order was cancelled
	ReasonOther     = "other"
)

// init registers the refund deadlines.
func init() {
	g := "Returns"
	settings.Register(
		settings.Def{Key: "returns.store_refund_hours", Group: g, Kind: settings.KindNumber, Unit: "hours", Default: "24", Min: 1, Max: 168,
			Label: "A store must refund within", Help: "A store with a refund still unpaid after this long cannot accept new orders."},
		settings.Def{Key: "returns.inspect_hours", Group: g, Kind: settings.KindNumber, Unit: "hours", Default: "24", Min: 1, Max: 168,
			Label: "A store must inspect a returned item within", Help: "A store that has not inspected a picked-up return after this long cannot accept new orders."},
		settings.Def{Key: "returns.upi_confirm_hours", Group: g, Kind: settings.KindNumber, Unit: "hours", Default: "48", Min: 1, Max: 720,
			Label: "A UPI refund counts as received after",
			Help:  "Counted from when the store gives the UTR and a proof photo. If the customer neither confirms nor disputes a UPI refund in this time, it counts as received. (Lawyer)"},
		settings.Def{Key: "returns.upi_reminder_hours", Group: g, Kind: settings.KindNumber, Unit: "hours", Default: "24", Min: 1, Max: 168,
			Label: "Remind the customer to check a UPI refund after",
			Help:  "The customer is told at once when the store sends a UPI refund, and reminded once after this long if they have not answered."},
		settings.Def{Key: "returns.voucher_days", Group: g, Kind: settings.KindNumber, Unit: "days", Default: "365", Min: 30, Max: 3650,
			Label: "A store voucher is valid for", Help: "A voucher the customer chose instead of a refund can be spent at that store for this long."},
	)
}

// utrPattern is a UPI transaction reference: 12 digits.
var utrPattern = regexp.MustCompile(`^[0-9]{12}$`)

// Service records and settles store refunds.
type Service struct {
	// Pool is the database.
	Pool *pgxpool.Pool
	// Settings holds the deadlines.
	Settings *settings.Store
	// Box seals the customer's cash code.
	Box *secretbox.Box
	// Tokens checks who is calling.
	Tokens *auth.Tokens
	// TrustProxy makes ClientIP read X-Forwarded-For (behind Caddy only).
	TrustProxy bool
	// Notify tells the customer about a UPI refund (nil in some tests: nothing is sent).
	Notify *notify.Engine
	// PIIBox opens the customer's sealed refund UPI ID (payments seals it) for the store that owes
	// the refund; nil leaves pay_to out.
	PIIBox *secretbox.Box
	// Media reads the store's private proof photo for the customer.
	Media *media.Service
	// OnReturnSettled runs, in the same transaction, when a refund for a return is settled (money,
	// replacement or voucher): HyperLocall's share of the returned items goes back to the store.
	OnReturnSettled func(ctx context.Context, tx pgx.Tx, returnID string) error
}

// FromDue turns a direct order's refund due into a refund the store owes, and clears the due so
// HyperLocall never pays it. Nothing happens for an order where the platform collected the money (its
// refunds are paid by the platform, package settle) or with nothing due. returnID may be "". Runs
// inside the caller's transaction; safe to call twice (the second call finds nothing due).
func (s *Service) FromDue(ctx context.Context, q db.Querier, orderID, returnID, reason string) error {
	var direct bool
	var due int64
	var storeID *string
	var userID string
	if err := q.QueryRow(ctx, `SELECT direct_pilot_pay, refund_due_paise, store_id::text, user_id::text FROM orders WHERE id::text = $1 FOR UPDATE`,
		orderID).Scan(&direct, &due, &storeID, &userID); err != nil {
		return err
	}
	if !direct || due <= 0 || storeID == nil {
		return nil
	}
	// Money taken online (Zoho, Razorpay) is held by the platform, not the shop: the platform returns
	// it through the gateway (package settle), so the shop never owes it.
	var online bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM payments WHERE order_id::text = $1 AND status = 'paid' AND provider IN ('razorpay','zoho'))`,
		orderID).Scan(&online); err != nil {
		return err
	}
	if online {
		return nil
	}
	sealed, err := s.Box.Seal(randomDigits(6))
	if err != nil {
		return err
	}
	var ret *string
	if returnID != "" {
		ret = &returnID
	}
	hours := s.Settings.Int("returns.store_refund_hours")
	if _, err := q.Exec(ctx, `INSERT INTO store_refunds (order_id, return_id, store_id, user_id, amount_paise, reason, cash_code_sealed, due_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, now() + make_interval(hours => $8::int))`, orderID, ret, *storeID, userID, due, reason, sealed, hours); err != nil {
		return err
	}
	_, err = q.Exec(ctx, `UPDATE orders SET refund_due_paise = 0 WHERE id::text = $1`, orderID)
	return err
}

// CheckStore refuses a new order for a store that has a refund unpaid past its deadline, or a
// returned item it has not inspected in time.
func CheckStore(ctx context.Context, q db.Querier, storeID string, inspectHours int64) error {
	var refundLate, inspectLate bool
	if err := q.QueryRow(ctx, `SELECT
			EXISTS (SELECT 1 FROM store_refunds WHERE store_id::text = $1 AND status = 'owed' AND due_by < now()),
			EXISTS (SELECT 1 FROM returns WHERE store_id::text = $1 AND status IN ('picked_up','at_store') AND updated_at < now() - make_interval(hours => $2::int))`,
		storeID, inspectHours).Scan(&refundLate, &inspectLate); err != nil {
		return err
	}
	if refundLate {
		return httpx.Conflict("refunds_overdue", "Pay the customer refunds that are past their deadline before accepting new orders.")
	}
	if inspectLate {
		return httpx.Conflict("returns_overdue", "Inspect the returned items waiting at your store before accepting new orders.")
	}
	return nil
}

// randomDigits returns n random digits from a secure source.
func randomDigits(n int) string {
	b := make([]byte, n)
	for i := range b {
		k, _ := rand.Int(rand.Reader, big.NewInt(10))
		b[i] = byte('0' + k.Int64())
	}
	return string(b)
}

// ---------------------------------------------------------------- settling

// refundRow is a locked refund.
type refundRow struct {
	ID, OrderID, StoreID, UserID, Status, Sealed string
	ReturnID                                     *string
	Offer                                        *string
	Amount                                       int64
	Tries                                        int
}

// lock reads and locks a refund that belongs to the caller (filter is "store_id" or "user_id").
func lock(ctx context.Context, tx pgx.Tx, id, column, ownerID string) (refundRow, error) {
	var r refundRow
	err := tx.QueryRow(ctx, `SELECT id::text, order_id::text, store_id::text, user_id::text, status, cash_code_sealed, return_id::text, offer,
		amount_paise, cash_code_tries FROM store_refunds WHERE id::text = $1 AND `+column+`::text = $2 FOR UPDATE`, id, ownerID).
		Scan(&r.ID, &r.OrderID, &r.StoreID, &r.UserID, &r.Status, &r.Sealed, &r.ReturnID, &r.Offer, &r.Amount, &r.Tries)
	if db.IsNoRows(err) {
		err = httpx.NotFound("No such refund.")
	}
	return r, err
}

// settle marks a refund paid; when nothing else is owed on the order, the order counts as refunded
// and its return as refunded (and HyperLocall's share of the returned items goes back to the store).
func (s *Service) settle(ctx context.Context, tx pgx.Tx, r refundRow, method, note string) error {
	if _, err := tx.Exec(ctx, `UPDATE store_refunds SET status = 'settled', method = $2, settled_at = now(), note = $3, updated_at = now() WHERE id::text = $1`,
		r.ID, method, truncate(note, 300)); err != nil {
		return err
	}
	if r.ReturnID != nil {
		if _, err := tx.Exec(ctx, `UPDATE returns SET status = 'refunded', updated_at = now() WHERE id::text = $1 AND status = 'accepted'`, *r.ReturnID); err != nil {
			return err
		}
		if s.OnReturnSettled != nil {
			if err := s.OnReturnSettled(ctx, tx, *r.ReturnID); err != nil {
				return err
			}
		}
	}
	_, err := tx.Exec(ctx, `UPDATE orders SET payment_status = 'refunded' WHERE id::text = $1 AND payment_status = 'refund_due' AND refund_due_paise = 0
		AND NOT EXISTS (SELECT 1 FROM store_refunds x WHERE x.order_id = orders.id AND x.status <> 'settled')`, r.OrderID)
	return err
}

// truncate trims s and cuts it to at most n characters.
func truncate(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > n {
		r = r[:n]
	}
	return string(r)
}

// errWrongCode marks a wrong cash code (the counted try is kept, then the caller answers 401).
var errWrongCode = errors.New("wrong cash code")

// PaidByUPI is the store saying it paid the customer by UPI. The UTR must be new (not used by any
// refund or payment) and a proof photo the store uploaded is required. The customer is told at once
// and then confirms (or disputes); the auto-confirm clock starts now.
func (s *Service) PaidByUPI(ctx context.Context, tx pgx.Tx, p auth.Principal, refundID, utr, proofID string) error {
	r, err := lock(ctx, tx, refundID, "store_id", p.StoreID)
	if err != nil {
		return err
	}
	if r.Status != "owed" {
		return httpx.Conflict("not_owed", "This refund is not waiting for payment.")
	}
	utr = strings.TrimSpace(utr)
	if !utrPattern.MatchString(utr) {
		return httpx.Unprocessable("bad_utr", "Enter the 12-digit UPI reference (UTR) from your bank app.")
	}
	var used bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM payments WHERE utr = $1 OR claimed_utr = $1)
		OR EXISTS (SELECT 1 FROM store_refunds WHERE utr = $1)`, utr).Scan(&used); err != nil {
		return err
	}
	if used {
		return httpx.Conflict("utr_used", "This UPI reference was already used.")
	}
	proofID = strings.TrimSpace(proofID)
	if proofID == "" {
		return httpx.Unprocessable("proof_required", "Add a screenshot of the UPI payment as proof.")
	}
	if err := media.Owned(ctx, tx, []string{proofID}, p); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE store_refunds SET status = 'upi_sent', method = 'upi', utr = $2, proof_media_id = $3, upi_sent_at = now(), reminded_at = NULL,
		updated_at = now() WHERE id::text = $1`, r.ID, utr, proofID)
	if db.IsUniqueViolation(err, "") {
		return httpx.Conflict("utr_used", "This UPI reference was already used.")
	}
	if err != nil {
		return err
	}
	// The 0 h note: check your bank now (the 24 h reminder is sent by Remind).
	hours := s.Settings.Int("returns.upi_confirm_hours")
	return s.Notify.Send(ctx, tx, r.UserID, "customer", notify.Note{Kind: "refund.upi_sent", Title: "Your refund of " + rupees(r.Amount) + " was sent",
		Body: "The store sent it by UPI (ref " + utr + "). Check your bank and tap I got it, or tell us if it has not come. It counts as received after " +
			itoa(hours) + " hours.", Data: map[string]string{"refund_id": r.ID, "order_id": r.OrderID}, Collapse: "refund:" + r.ID, SMS: true})
}

// rupees formats paise as ₹ with paise only when needed (for notes).
func rupees(paise int64) string {
	whole, part := paise/100, paise%100
	if part == 0 {
		return "₹" + itoa(whole)
	}
	return "₹" + itoa(whole) + "." + string(rune('0'+part/10)) + string(rune('0'+part%10))
}

// itoa formats a whole number.
func itoa(n int64) string { return big.NewInt(n).String() }

// PaidInCash is the store handing over cash: the customer's code proves they received it.
func (s *Service) PaidInCash(ctx context.Context, tx pgx.Tx, p auth.Principal, refundID, code string) error {
	r, err := lock(ctx, tx, refundID, "store_id", p.StoreID)
	if err != nil {
		return err
	}
	if r.Status != "owed" {
		return httpx.Conflict("not_owed", "This refund is not waiting for payment.")
	}
	if int64(r.Tries) >= s.Settings.Int("orders.code_tries") {
		return httpx.TooMany("Too many wrong codes. Please call support.")
	}
	want, err := s.Box.Open(r.Sealed)
	if err != nil {
		return err
	}
	if subtle.ConstantTimeCompare([]byte(want), []byte(strings.TrimSpace(code))) != 1 {
		if _, err := tx.Exec(ctx, `UPDATE store_refunds SET cash_code_tries = cash_code_tries + 1 WHERE id::text = $1`, r.ID); err != nil {
			return err
		}
		return errWrongCode
	}
	return s.settle(ctx, tx, r, "cash", "cash handed over")
}

// Offer is the store offering a replacement (returns only) or a voucher for its store instead of
// money. The refund stays owed (and its deadline runs) until the customer accepts.
func (s *Service) Offer(ctx context.Context, tx pgx.Tx, p auth.Principal, refundID, offer string) error {
	r, err := lock(ctx, tx, refundID, "store_id", p.StoreID)
	if err != nil {
		return err
	}
	if r.Status != "owed" {
		return httpx.Conflict("not_owed", "This refund is not waiting for payment.")
	}
	if offer != "replacement" && offer != "voucher" {
		return httpx.Unprocessable("bad_offer", "Offer a replacement or a voucher.")
	}
	if offer == "replacement" && r.ReturnID == nil {
		return httpx.Unprocessable("no_items", "A replacement can be offered only for returned items.")
	}
	_, err = tx.Exec(ctx, `UPDATE store_refunds SET status = 'offered', offer = $2, updated_at = now() WHERE id::text = $1`, r.ID, offer)
	return err
}

// Answer is the customer's answer to a store's offer. Accepting a voucher creates it; accepting a
// replacement takes the same items from the store's stock again. Declining puts the refund back to
// owed in money.
func (s *Service) Answer(ctx context.Context, tx pgx.Tx, userID, refundID string, accept bool) error {
	r, err := lock(ctx, tx, refundID, "user_id", userID)
	if err != nil {
		return err
	}
	if r.Status != "offered" || r.Offer == nil {
		return httpx.Conflict("no_offer", "There is no offer waiting for your answer.")
	}
	if !accept {
		_, err := tx.Exec(ctx, `UPDATE store_refunds SET status = 'owed', offer = NULL, updated_at = now() WHERE id::text = $1`, r.ID)
		return err
	}
	switch *r.Offer {
	case "voucher":
		days := s.Settings.Int("returns.voucher_days")
		if _, err := tx.Exec(ctx, `INSERT INTO store_vouchers (store_id, user_id, refund_id, amount_paise, balance_paise, expires_at)
			VALUES ($1, $2, $3, $4, $4, now() + make_interval(days => $5::int))`, r.StoreID, r.UserID, r.ID, r.Amount, days); err != nil {
			return err
		}
	case "replacement":
		rows, err := tx.Query(ctx, `SELECT oi.offer_id::text, ri.qty FROM return_items ri JOIN returns rt ON rt.id = ri.return_id
			JOIN order_items oi ON oi.order_id = rt.order_id AND oi.line_no = ri.line_no WHERE ri.return_id::text = $1`, *r.ReturnID)
		if err != nil {
			return err
		}
		type item struct {
			offer string
			qty   int
		}
		items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (item, error) {
			var it item
			return it, row.Scan(&it.offer, &it.qty)
		})
		if err != nil {
			return err
		}
		for _, it := range items {
			if err := inventory.Adjust(ctx, tx, it.offer, -it.qty, "manual", "replacement:"+r.ID, "store_refund"); err != nil {
				return httpx.Conflict("replacement_unavailable", "The store no longer has this item in stock; choose a refund instead.")
			}
		}
		if err := inventory.RecountStore(ctx, tx, r.StoreID); err != nil {
			return err
		}
	}
	return s.settle(ctx, tx, r, *r.Offer, "the customer accepted a "+*r.Offer)
}

// Confirm is the customer saying the UPI refund arrived.
func (s *Service) Confirm(ctx context.Context, tx pgx.Tx, userID, refundID string) error {
	r, err := lock(ctx, tx, refundID, "user_id", userID)
	if err != nil {
		return err
	}
	if r.Status != "upi_sent" {
		return httpx.Conflict("not_sent", "The store has not said it paid this refund yet.")
	}
	return s.settle(ctx, tx, r, "upi", "the customer confirmed")
}

// Dispute is the customer saying the UPI refund did not arrive; support decides.
func (s *Service) Dispute(ctx context.Context, tx pgx.Tx, userID, refundID, note string) error {
	r, err := lock(ctx, tx, refundID, "user_id", userID)
	if err != nil {
		return err
	}
	if r.Status != "upi_sent" {
		return httpx.Conflict("not_sent", "Only a refund the store says it paid can be disputed.")
	}
	if len(strings.TrimSpace(note)) < 3 {
		return httpx.Unprocessable("reason_required", "Say what is wrong (for example, the money has not arrived).")
	}
	_, err = tx.Exec(ctx, `UPDATE store_refunds SET status = 'disputed', note = $2, updated_at = now() WHERE id::text = $1`, r.ID, truncate(note, 300))
	return err
}

// Resolve is support's decision on a disputed refund: paid (it counts as settled) or not paid (it is
// owed again, its deadline already passed, and the UTR is released).
func (s *Service) Resolve(ctx context.Context, tx pgx.Tx, refundID string, paid bool, note string) error {
	var r refundRow
	err := tx.QueryRow(ctx, `SELECT id::text, order_id::text, store_id::text, user_id::text, status, return_id::text FROM store_refunds WHERE id::text = $1 FOR UPDATE`,
		refundID).Scan(&r.ID, &r.OrderID, &r.StoreID, &r.UserID, &r.Status, &r.ReturnID)
	if db.IsNoRows(err) {
		return httpx.NotFound("No such refund.")
	}
	if err != nil {
		return err
	}
	if r.Status != "disputed" {
		return httpx.Conflict("not_disputed", "Only a disputed refund can be decided.")
	}
	if len(strings.TrimSpace(note)) < 3 {
		return httpx.Unprocessable("reason_required", "Write the decision; both sides will see it.")
	}
	if paid {
		return s.settle(ctx, tx, r, "upi", "support: "+note)
	}
	_, err = tx.Exec(ctx, `UPDATE store_refunds SET status = 'owed', method = NULL, utr = NULL, proof_media_id = NULL, upi_sent_at = NULL, reminded_at = NULL, note = $2, updated_at = now() WHERE id::text = $1`,
		r.ID, truncate("support: "+note, 300))
	return err
}

// AutoConfirm counts UPI refunds as received when the customer neither confirmed nor disputed them
// in time. Returns how many.
func (s *Service) AutoConfirm(ctx context.Context) (int, error) {
	rows, err := s.Pool.Query(ctx, `SELECT id::text FROM store_refunds WHERE status = 'upi_sent' AND upi_sent_at < now() - make_interval(hours => $1::int) LIMIT 200`,
		s.Settings.Int("returns.upi_confirm_hours"))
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
			var r refundRow
			if err := tx.QueryRow(ctx, `SELECT id::text, order_id::text, store_id::text, user_id::text, status, return_id::text FROM store_refunds
				WHERE id::text = $1 AND status = 'upi_sent' FOR UPDATE`, id).Scan(&r.ID, &r.OrderID, &r.StoreID, &r.UserID, &r.Status, &r.ReturnID); err != nil {
				return err
			}
			return s.settle(ctx, tx, r, "upi", "counted as received (no answer from the customer)")
		})
		if err == nil {
			n++
		}
	}
	return n, nil
}

// Remind sends the one reminder for UPI refunds the customer has not answered after
// returns.upi_reminder_hours (and that will not count as received in the same hour). Returns how
// many were sent.
func (s *Service) Remind(ctx context.Context) (int, error) {
	remind, confirm := s.Settings.Int("returns.upi_reminder_hours"), s.Settings.Int("returns.upi_confirm_hours")
	if remind >= confirm {
		return 0, nil // the refund counts as received first; a reminder would only confuse
	}
	n := 0
	err := db.WithTx(ctx, s.Pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `UPDATE store_refunds SET reminded_at = now() WHERE id IN (SELECT id FROM store_refunds WHERE status = 'upi_sent'
			AND reminded_at IS NULL AND upi_sent_at < now() - make_interval(hours => $1::int) ORDER BY upi_sent_at LIMIT 200 FOR UPDATE SKIP LOCKED)
			RETURNING id::text, order_id::text, user_id::text, amount_paise, upi_sent_at`, remind)
		if err != nil {
			return err
		}
		type due struct {
			id, order, user string
			amount          int64
			sent            time.Time
		}
		list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (due, error) {
			var d due
			return d, row.Scan(&d.id, &d.order, &d.user, &d.amount, &d.sent)
		})
		if err != nil {
			return err
		}
		for _, d := range list {
			left := max(int64(time.Until(d.sent.Add(time.Duration(confirm)*time.Hour)).Hours()), 1)
			if err := s.Notify.Send(ctx, tx, d.user, "customer", notify.Note{Kind: "refund.reminder", Title: "Did your refund of " + rupees(d.amount) + " arrive?",
				Body: "Please check your bank. If it has not come, tell us within about " + itoa(left) + " hours; after that it counts as received.",
				Data: map[string]string{"refund_id": d.id, "order_id": d.order}, Collapse: "refund:" + d.id, SMS: true}); err != nil {
				return err
			}
			n++
		}
		return nil
	})
	return n, err
}

// ---------------------------------------------------------------- vouchers

// Voucher returns the balance of a customer's voucher for a store, refusing one that is not theirs,
// for another store, used up or expired.
func Voucher(ctx context.Context, q db.Querier, voucherID, userID, storeID string) (int64, error) {
	var balance int64
	err := q.QueryRow(ctx, `SELECT balance_paise FROM store_vouchers WHERE id::text = $1 AND user_id::text = $2 AND store_id::text = $3
		AND expires_at > now() AND balance_paise > 0`, voucherID, userID, storeID).Scan(&balance)
	if db.IsNoRows(err) {
		return 0, httpx.Unprocessable("voucher_not_usable", "This voucher cannot be used here (another store, used up or expired).")
	}
	return balance, err
}

// UseVoucher takes an order's discount from the voucher's balance, once per order. The balance must
// still cover it (a parallel order may have used it).
func UseVoucher(ctx context.Context, tx pgx.Tx, voucherID, orderID string, amountPaise int64) error {
	if amountPaise <= 0 {
		return nil
	}
	tag, err := tx.Exec(ctx, `UPDATE store_vouchers SET balance_paise = balance_paise - $2 WHERE id::text = $1 AND balance_paise >= $2 AND expires_at > now()`,
		voucherID, amountPaise)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return httpx.Conflict("voucher_changed", "Your voucher's balance changed. Please check the bill again.")
	}
	if _, err := tx.Exec(ctx, `INSERT INTO voucher_uses (voucher_id, order_id, amount_paise) VALUES ($1, $2, $3)`, voucherID, orderID, amountPaise); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE orders SET voucher_id = $2 WHERE id::text = $1`, orderID, voucherID)
	return err
}

// ReverseVoucher gives a cancelled order's voucher amount back, once.
func ReverseVoucher(ctx context.Context, tx pgx.Tx, orderID string) error {
	var voucherID string
	var amount int64
	err := tx.QueryRow(ctx, `UPDATE voucher_uses SET reversed = TRUE WHERE order_id::text = $1 AND NOT reversed RETURNING voucher_id::text, amount_paise`, orderID).
		Scan(&voucherID, &amount)
	if db.IsNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE store_vouchers SET balance_paise = least(balance_paise + $2, amount_paise) WHERE id::text = $1`, voucherID, amount)
	return err
}

// ---------------------------------------------------------------- HTTP

// Routes adds the store, customer and support endpoints.
func (s *Service) Routes(mux *http.ServeMux) {
	partner := s.Tokens.Require([]string{auth.KindPartner})
	mux.Handle("GET /v1/partner/refunds", partner(http.HandlerFunc(s.storeList)))
	mux.Handle("POST /v1/partner/refunds/{id}/upi", partner(http.HandlerFunc(s.storeUPI)))
	mux.Handle("POST /v1/partner/refunds/{id}/cash", partner(http.HandlerFunc(s.storeCash)))
	mux.Handle("POST /v1/partner/refunds/{id}/offer", partner(http.HandlerFunc(s.storeOffer)))

	customer := s.Tokens.Require([]string{auth.KindCustomer})
	mux.Handle("GET /v1/me/refunds", customer(http.HandlerFunc(s.customerList)))
	mux.Handle("GET /v1/me/refunds/{id}/proof", customer(http.HandlerFunc(s.customerProof)))
	mux.Handle("POST /v1/me/refunds/{id}/confirm", customer(http.HandlerFunc(s.customerConfirm)))
	mux.Handle("POST /v1/me/refunds/{id}/dispute", customer(http.HandlerFunc(s.customerDispute)))
	mux.Handle("POST /v1/me/refunds/{id}/offer", customer(http.HandlerFunc(s.customerAnswer)))
	mux.Handle("GET /v1/me/vouchers", customer(http.HandlerFunc(s.vouchers)))

	support := s.Tokens.Require([]string{auth.KindAdmin}, auth.RoleSupport, auth.RoleOps)
	mux.Handle("GET /v1/admin/refunds", support(http.HandlerFunc(s.adminList)))
	mux.Handle("POST /v1/admin/refunds/{id}/resolve", support(http.HandlerFunc(s.adminResolve)))
}

// list reads refunds for one owner column ("" = every disputed refund, for support). The cash code
// is shown only to the customer, and only while the refund is owed.
func (s *Service) list(r *http.Request, column, ownerID string, forCustomer bool) ([]map[string]any, error) {
	where, args := `status = 'disputed'`, []any{}
	if column != "" {
		where, args = column+`::text = $1`, []any{ownerID}
	}
	rows, err := s.Pool.Query(r.Context(), `SELECT r.id::text, r.order_id::text, o.code, r.return_id::text, r.amount_paise, r.reason, r.status,
		coalesce(r.method, ''), coalesce(r.offer, ''), coalesce(r.utr, ''), r.cash_code_sealed, r.due_by, r.created_at, r.note,
		r.upi_sent_at, r.proof_media_id IS NOT NULL, coalesce(st.name, ''), coalesce(rd.vpa_sealed, '')
		FROM store_refunds r JOIN orders o ON o.id = r.order_id JOIN stores st ON st.id = r.store_id
		LEFT JOIN refund_destinations rd ON rd.order_id = r.order_id WHERE r.`+where+` ORDER BY r.created_at DESC LIMIT 200`, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var id, orderID, code, reason, status, method, offer, utr, sealed, note string
		var returnID *string
		var amount int64
		var due, created time.Time
		var sentAt *time.Time
		var hasProof bool
		var storeName, vpaSealed string
		if err := row.Scan(&id, &orderID, &code, &returnID, &amount, &reason, &status, &method, &offer, &utr, &sealed, &due, &created, &note,
			&sentAt, &hasProof, &storeName, &vpaSealed); err != nil {
			return nil, err
		}
		out := map[string]any{"id": id, "order_id": orderID, "order_code": code, "return_id": returnID, "amount_paise": amount, "reason": reason,
			"status": status, "method": method, "offer": offer, "utr": utr, "due_by": due, "created_at": created, "note": note,
			"store_name": storeName, "has_proof": hasProof}
		if sentAt != nil {
			out["upi_sent_at"] = *sentAt
			if status == "upi_sent" {
				// When it counts as received if the customer does nothing (shown as a plain date, no countdown pressure).
				out["auto_confirm_at"] = sentAt.Add(time.Duration(s.Settings.Int("returns.upi_confirm_hours")) * time.Hour)
			}
		}
		// The store that owes the refund sees where the customer asked for it to go (a UPI ID they
		// typed for this order); otherwise it pays back to the UPI ID the money came from.
		if column == "store_id" && status == "owed" && vpaSealed != "" && s.PIIBox != nil {
			if v, err := s.PIIBox.Open(vpaSealed); err == nil {
				out["pay_to"] = v
			}
		}
		if forCustomer && status == "owed" {
			if c, err := s.Box.Open(sealed); err == nil {
				out["cash_code"] = c // the customer reads this out only when the store hands over cash
			}
		}
		return out, nil
	})
}

// storeList lists the caller's store's refunds.
func (s *Service) storeList(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	if p.StoreID == "" {
		httpx.WriteError(w, r, httpx.Forbidden("Choose a store first."))
		return
	}
	list, err := s.list(r, "store_id", p.StoreID, false)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"refunds": list})
}

// customerList lists the caller's refunds (with the cash code while one is owed).
func (s *Service) customerList(w http.ResponseWriter, r *http.Request) {
	list, err := s.list(r, "user_id", auth.MustPrincipal(r).ID, true)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"refunds": list})
}

// adminList lists disputed refunds for support.
func (s *Service) adminList(w http.ResponseWriter, r *http.Request) {
	list, err := s.list(r, "", "", false)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"refunds": list})
}

// storeAction runs one store action in a transaction, after checking the store role, and writes the
// audit log. A wrong cash code keeps its counted try and answers 401.
func (s *Service) storeAction(w http.ResponseWriter, r *http.Request, action string, fn func(tx pgx.Tx, p auth.Principal) error) {
	p := auth.MustPrincipal(r)
	if err := perms.RequireStoreRole(p, perms.RoleOwner, perms.RoleManager); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	wrong := false
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		err := fn(tx, p)
		if errors.Is(err, errWrongCode) {
			wrong = true
			return nil // keep the counted try
		}
		if err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: action,
			Entity: "store_refund", EntityID: r.PathValue("id")})
	})
	if wrong {
		err = httpx.Unauthorized("That code is not right.")
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// storeUPI records a UPI refund. Body: {"utr":"123456789012","proof_photo_id":"<media id>"}.
func (s *Service) storeUPI(w http.ResponseWriter, r *http.Request) {
	var req struct {
		UTR     string `json:"utr"`
		ProofID string `json:"proof_photo_id"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	s.storeAction(w, r, "refund_upi", func(tx pgx.Tx, p auth.Principal) error {
		return s.PaidByUPI(r.Context(), tx, p, r.PathValue("id"), req.UTR, req.ProofID)
	})
}

// storeCash records a cash refund. Body: {"code":"123456"} (from the customer's app).
func (s *Service) storeCash(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code string `json:"code"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	s.storeAction(w, r, "refund_cash", func(tx pgx.Tx, p auth.Principal) error {
		return s.PaidInCash(r.Context(), tx, p, r.PathValue("id"), req.Code)
	})
}

// storeOffer offers a replacement or a voucher. Body: {"offer":"replacement"|"voucher"}.
func (s *Service) storeOffer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Offer string `json:"offer"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	s.storeAction(w, r, "refund_offer", func(tx pgx.Tx, p auth.Principal) error {
		return s.Offer(r.Context(), tx, p, r.PathValue("id"), req.Offer)
	})
}

// customerAction runs one customer action in a transaction and writes the audit log.
func (s *Service) customerAction(w http.ResponseWriter, r *http.Request, action string, fn func(tx pgx.Tx, userID string) error) {
	p := auth.MustPrincipal(r)
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if err := fn(tx, p.ID); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: action,
			Entity: "store_refund", EntityID: r.PathValue("id")})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// customerProof sends the store's proof photo of a UPI refund to the customer it was paid to.
func (s *Service) customerProof(w http.ResponseWriter, r *http.Request) {
	var proof *string
	err := s.Pool.QueryRow(r.Context(), `SELECT proof_media_id::text FROM store_refunds WHERE id::text = $1 AND user_id::text = $2`,
		r.PathValue("id"), auth.MustPrincipal(r).ID).Scan(&proof)
	if db.IsNoRows(err) || (err == nil && (proof == nil || s.Media == nil)) {
		httpx.WriteError(w, r, httpx.NotFound("No proof for this refund."))
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	data, contentType, err := s.Media.Read(r.Context(), s.Pool, *proof)
	if err != nil {
		httpx.WriteError(w, r, httpx.NotFound("No proof for this refund."))
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "private, max-age=3600")
	_, _ = w.Write(data)
}

// customerConfirm confirms a UPI refund arrived.
func (s *Service) customerConfirm(w http.ResponseWriter, r *http.Request) {
	s.customerAction(w, r, "refund_confirm", func(tx pgx.Tx, userID string) error { return s.Confirm(r.Context(), tx, userID, r.PathValue("id")) })
}

// customerDispute says a UPI refund did not arrive. Body: {"note":"..."}.
func (s *Service) customerDispute(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Note string `json:"note"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	s.customerAction(w, r, "refund_dispute", func(tx pgx.Tx, userID string) error {
		return s.Dispute(r.Context(), tx, userID, r.PathValue("id"), req.Note)
	})
}

// customerAnswer accepts or declines a store's offer. Body: {"accept":true}.
func (s *Service) customerAnswer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Accept bool `json:"accept"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	s.customerAction(w, r, "refund_offer_answer", func(tx pgx.Tx, userID string) error {
		return s.Answer(r.Context(), tx, userID, r.PathValue("id"), req.Accept)
	})
}

// vouchers lists the caller's store vouchers.
func (s *Service) vouchers(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Pool.Query(r.Context(), `SELECT v.id::text, v.store_id::text, s.name, v.amount_paise, v.balance_paise, v.expires_at
		FROM store_vouchers v JOIN stores s ON s.id = v.store_id WHERE v.user_id::text = $1 ORDER BY v.created_at DESC LIMIT 100`, auth.MustPrincipal(r).ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var id, storeID, name string
		var amount, balance int64
		var expires time.Time
		err := row.Scan(&id, &storeID, &name, &amount, &balance, &expires)
		return map[string]any{"id": id, "store_id": storeID, "store_name": name, "amount_paise": amount, "balance_paise": balance, "expires_at": expires}, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"vouchers": list})
}

// adminResolve decides a disputed refund. Body: {"paid":true,"note":"..."}.
func (s *Service) adminResolve(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var req struct {
		Paid bool   `json:"paid"`
		Note string `json:"note"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if err := s.Resolve(r.Context(), tx, r.PathValue("id"), req.Paid, req.Note); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "refund_resolve",
			Entity: "store_refund", EntityID: r.PathValue("id"), Details: map[string]any{"paid": req.Paid, "note": truncate(req.Note, 300)}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
