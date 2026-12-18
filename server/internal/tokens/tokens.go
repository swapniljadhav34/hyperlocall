// Package tokens holds, uses and frees prepaid platform tokens (MASTER_PROMPT 5.16.2 and 5.20 step 2,
// DECISIONS T42 and T45).
//
// Tokens are prepaid platform-access credits that stores and pilots buy from HyperLocall (they are
// not a wallet: they cannot be sent to anyone or cashed out). Customers pay stores and pilots
// directly, so the platform never holds order money; what the platform is owed comes out of tokens.
//
// The life of the tokens for one order:
//  1. Accept: the store accepting the order (or the pilot accepting the job) puts the tokens the
//     order will use on hold. If the free tokens would fall below the minimum, the accept is refused
//     ("cut-off") and the store or pilot is told to top up.
//  2. Delivery code: when the customer's delivery code is accepted, the hold is consumed (inside the
//     same transaction as the delivery).
//  3. Cancel: a cancelled order frees its holds.
//
// Every function here runs inside the caller's transaction, so a hold is never left behind by a
// failed accept or delivery.
package tokens

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/ledger"
	"hyperlocall/internal/partners"
	"hyperlocall/internal/settings"
)

// Holder kinds, as stored in token_holds.holder_kind.
const (
	// KindStore is a hold on a store's tokens.
	KindStore = "store"
	// KindPilot is a hold on a pilot's tokens.
	KindPilot = "pilot"
)

// Memo of the ledger posting that takes a pilot's per-job fee from their tokens.
const memoPilotFee = "pilot tokens used"

// init registers the pilot token settings. Every value is an admin setting (CLAUDE.md 1, (CA)).
func init() {
	g := "Pilot tokens"
	settings.Register(
		settings.Def{Key: "pilots.token_fee_paise", Group: g, Kind: settings.KindNumber, Unit: "paise", Default: "300", Min: 0, Max: 100_000,
			Label: "Old flat fee per delivered job", Help: "Used only while no distance bands are set in Money and \"Use the old flat fee\" is on. 300 paise = ₹3. (CA)"},
		settings.Def{Key: "pilots.legacy_flat_fee", Group: g, Kind: settings.KindBool, Default: "false",
			Label: "Use the old flat fee", Help: "Off: pilots pay the distance token fee from Money. On: the old flat fee applies while no distance bands are set."},
		settings.Def{Key: "pilots.ride_gst_bp", Group: g, Kind: settings.KindNumber, Unit: "bp", Default: "500", Min: 0, Max: 2800,
			Label: "Section 9(5) GST on a directly paid ride", Help: "When the customer or store pays the pilot directly, HyperLocall still pays this GST on the ride's value and takes it from the pilot's tokens with the dispatch fee. 500 bp = 5%. Confirm the rate and whether it applies with your CA. (CA)"},
		settings.Def{Key: "pilots.min_credit_paise", Group: g, Kind: settings.KindNumber, Unit: "paise", Default: "0", Min: 0, Max: 10_000_000,
			Label: "Free tokens a pilot must keep", Help: "A pilot whose free tokens would fall below this after a job's hold cannot accept that job."},
		settings.Def{Key: "pilots.topup_min_paise", Group: g, Kind: settings.KindNumber, Unit: "paise", Default: "10000", Min: 100, Max: 100_000_000,
			Label: "Smallest pilot token top-up", Help: "10000 paise = ₹100."},
		settings.Def{Key: "pilots.topup_max_paise", Group: g, Kind: settings.KindNumber, Unit: "paise", Default: "500000", Min: 100, Max: 100_000_000,
			Label: "Largest pilot token top-up", Help: "500000 paise = ₹5,000."},
	)
}

// HeldPaise returns the tokens a store or pilot has on hold for orders not yet delivered.
func HeldPaise(ctx context.Context, q db.Querier, holderKind, holderID string) (int64, error) {
	var held int64
	err := q.QueryRow(ctx, `SELECT coalesce(sum(amount_paise), 0) FROM token_holds
		WHERE holder_kind = $1 AND holder_id::text = $2 AND status = 'held'`, holderKind, holderID).Scan(&held)
	return held, err
}

// HoldStore puts a prepaid store's tokens on hold for an order it is accepting. amountPaise is what
// the order will cost the store (its dues). The store row is locked first, so two accepts at the
// same moment cannot both use the same tokens. The free tokens are credits − dues − holds; after
// this hold they must stay at or above minCreditPaise, otherwise the accept is refused. A store on
// AutoPay, or an order that costs the store nothing, needs no hold. Holding twice for the same order
// changes nothing.
func HoldStore(ctx context.Context, tx pgx.Tx, orderID, storeID string, amountPaise, minCreditPaise int64) error {
	if storeID == "" || amountPaise <= 0 {
		return nil
	}
	var mode string
	var credit, dues int64
	if err := tx.QueryRow(ctx, `SELECT settlement_mode, credit_paise, dues_paise FROM stores WHERE id::text = $1 FOR UPDATE`, storeID).
		Scan(&mode, &credit, &dues); err != nil {
		return err
	}
	if mode != "prepaid" {
		return nil // AutoPay stores are limited by their dues limit instead (package settle).
	}
	if err := hold(ctx, tx, holdRow{orderID: orderID, kind: KindStore, holderID: storeID, amount: amountPaise}, credit-dues, minCreditPaise,
		"Top up your platform credits to accept this order."); err != nil {
		return err
	}
	// With less free credit the store may now be below the minimum: hide it before more orders come.
	return partners.RefreshCanSell(ctx, tx, storeID)
}

// CheckStoreHeadroom refuses extra dues a prepaid store cannot cover with its free tokens (credits −
// dues − holds, staying at or above minCreditPaise) on an order it already accepted, such as an
// approved booking extra. It makes no hold of its own (an order's hold is made once and never
// changes); the store row is locked so two answers cannot both use the same tokens. AutoPay stores
// and extras that do not raise the dues pass.
func CheckStoreHeadroom(ctx context.Context, tx pgx.Tx, storeID string, extraPaise, minCreditPaise int64) error {
	if storeID == "" || extraPaise <= 0 {
		return nil
	}
	var mode string
	var credit, dues int64
	if err := tx.QueryRow(ctx, `SELECT settlement_mode, credit_paise, dues_paise FROM stores WHERE id::text = $1 FOR UPDATE`, storeID).
		Scan(&mode, &credit, &dues); err != nil {
		return err
	}
	if mode != "prepaid" {
		return nil
	}
	held, err := HeldPaise(ctx, tx, KindStore, storeID)
	if err != nil {
		return err
	}
	if free := credit - dues - held; free-extraPaise < minCreditPaise {
		return httpx.Conflict("tokens_low", fmt.Sprintf("The business needs to top up its platform credits first. Free: %s, this extra needs %s.",
			rupees(free-minCreditPaise), rupees(extraPaise)))
	}
	return nil
}

// HoldPilot puts a pilot's tokens on hold for a job they are accepting: the dispatch fee (setting
// pilots.token_fee_paise, lowered by the pilot's fee coupon if they have one) plus gstPaise, the
// section 9(5) GST on a directly paid ride (0 when HyperLocall pays the pilot). Nothing is held when
// both are 0. The pilot row must already be locked by the caller (dispatch locks it for the cash
// limit). After this hold the pilot's free tokens must stay at or above minCreditPaise.
func HoldPilot(ctx context.Context, tx pgx.Tx, orderID, pilotID string, feePaise, gstPaise, minCreditPaise int64) error {
	feePaise, gstPaise = max(feePaise, 0), max(gstPaise, 0)
	var credit int64
	if err := tx.QueryRow(ctx, `SELECT credit_paise FROM pilots WHERE user_id::text = $1 FOR UPDATE`, pilotID).Scan(&credit); err != nil {
		return err
	}
	// A fee coupon lowers the dispatch fee only; the GST is owed to the government in full.
	couponID, discount, err := pickCoupon(ctx, tx, KindPilot, pilotID, feePaise)
	if err != nil {
		return err
	}
	amount := feePaise - discount + gstPaise
	if amount <= 0 {
		return nil
	}
	return hold(ctx, tx, holdRow{orderID: orderID, kind: KindPilot, holderID: pilotID, amount: amount, gst: gstPaise,
		couponID: couponID, discount: discount}, credit, minCreditPaise, "Top up your tokens to accept this job.")
}

// holdRow is one token hold to write.
type holdRow struct {
	orderID, kind, holderID string
	amount                  int64   // total held
	gst                     int64   // part of amount that is GST payable (pilot holds only)
	couponID                *string // fee coupon that lowered the fee (nil = none)
	discount                int64   // what the coupon took off the fee
}

// hold checks the free balance and writes the hold. balance is the holder's tokens before any holds.
func hold(ctx context.Context, tx pgx.Tx, h holdRow, balance, minCreditPaise int64, message string) error {
	orderID, kind, holderID, amountPaise := h.orderID, h.kind, h.holderID, h.amount
	var status string
	err := tx.QueryRow(ctx, `SELECT status FROM token_holds WHERE order_id::text = $1 AND holder_kind = $2`, orderID, kind).Scan(&status)
	switch {
	case err == nil && status == "held":
		return nil // already held: a retried accept changes nothing
	case err == nil:
		// The hold was already used or freed; a second hold is never made for the same order.
		return httpx.Conflict("tokens_already_settled", "Tokens for this order were already settled.")
	case !db.IsNoRows(err):
		return err
	}
	held, err := HeldPaise(ctx, tx, kind, holderID)
	if err != nil {
		return err
	}
	free := balance - held
	if free-amountPaise < minCreditPaise {
		return httpx.Conflict("tokens_low", fmt.Sprintf("%s Free: %s, this order needs %s.", message, rupees(free-minCreditPaise), rupees(amountPaise)))
	}
	// The holder's row is locked by the caller, so no other hold for this holder can slip in between.
	_, err = tx.Exec(ctx, `INSERT INTO token_holds (order_id, holder_kind, holder_id, amount_paise, gst_paise, coupon_id, discount_paise)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`, orderID, kind, holderID, amountPaise, h.gst, h.couponID, h.discount)
	return err
}

// Release frees an order's open holds (all holders, or only holderKind when it is not empty). Used
// when an order is cancelled, or when a refused order goes back to the store. A store whose hold is
// freed may be able to sell again, so its "can sell" flag is refreshed. Safe to run twice.
func Release(ctx context.Context, q db.Querier, orderID, holderKind string) error {
	rows, err := q.Query(ctx, `UPDATE token_holds SET status = 'released', closed_at = now()
		WHERE order_id::text = $1 AND status = 'held' AND ($2 = '' OR holder_kind = $2)
		RETURNING holder_kind, holder_id::text`, orderID, holderKind)
	if err != nil {
		return err
	}
	type freed struct{ Kind, ID string }
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[freed])
	if err != nil {
		return err
	}
	for _, f := range list {
		if f.Kind == KindStore {
			if err := partners.RefreshCanSell(ctx, q, f.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

// ConsumeStore marks a store's hold for a delivered order as used. The money itself moves when
// settlement applies the store's credits to its dues (ledger.ApplyCredits), in the same transaction.
func ConsumeStore(ctx context.Context, tx pgx.Tx, orderID string) error {
	_, err := tx.Exec(ctx, `UPDATE token_holds SET status = 'consumed', closed_at = now()
		WHERE order_id::text = $1 AND holder_kind = 'store' AND status = 'held'`, orderID)
	return err
}

// ConsumePilot takes the held tokens from the pilot for a finished job: the dispatch fee becomes
// platform revenue and the section 9(5) GST part becomes GST payable. A fee coupon used by the hold
// is counted as used now. It runs inside the delivery's transaction; a job with no open hold costs
// nothing, so running it twice takes the tokens once. Returns the total taken.
func ConsumePilot(ctx context.Context, tx pgx.Tx, orderID string) (int64, error) {
	var pilotID string
	var amount, gst int64
	var couponID *string
	err := tx.QueryRow(ctx, `UPDATE token_holds SET status = 'consumed', closed_at = now()
		WHERE order_id::text = $1 AND holder_kind = 'pilot' AND status = 'held'
		RETURNING holder_id::text, amount_paise, gst_paise, coupon_id::text`, orderID).Scan(&pilotID, &amount, &gst, &couponID)
	if db.IsNoRows(err) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if couponID != nil {
		if err := useCoupon(ctx, tx, *couponID); err != nil {
			return 0, err
		}
	}
	// The dispatch fee includes HyperLocall's own GST (setting tax.pilot_fee_gst_bp, CA): it is split
	// out of the fee here, apart from the ride's section 9(5) GST.
	var feeGSTBP int64
	if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT value FROM platform_settings WHERE key = 'tax.pilot_fee_gst_bp'), '1800')::bigint`).Scan(&feeGSTBP); err != nil {
		return 0, err
	}
	fee := amount - gst
	feeGST := fee - fee*10_000/(10_000+max(feeGSTBP, 0))
	_, err = ledger.Post(ctx, tx, orderID,
		ledger.Entry{Account: ledger.PilotCredit(pilotID), AmountPaise: amount, Memo: memoPilotFee},
		ledger.Entry{Account: ledger.RevenuePilotTokens, AmountPaise: -(fee - feeGST), Memo: "pilot dispatch fee"},
		ledger.Entry{Account: ledger.GSTOutput, AmountPaise: -feeGST, Memo: "GST on the pilot dispatch fee"},
		ledger.Entry{Account: ledger.GSTOutput, AmountPaise: -gst, Memo: "GST s.9(5) on a directly paid ride"})
	return amount, err
}

// rupees writes paise as rupees for a message, e.g. 12345 → "₹123.45".
func rupees(paise int64) string {
	sign := ""
	if paise < 0 {
		sign, paise = "-", -paise
	}
	return fmt.Sprintf("%s₹%d.%02d", sign, paise/100, paise%100)
}
