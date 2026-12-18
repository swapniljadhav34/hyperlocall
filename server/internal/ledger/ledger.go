// Package ledger records every money movement as a balanced double-entry transaction.
//
// Positive amounts are debits, negative amounts are credits, and every transaction sums to zero:
// the database refuses anything else at commit, and refuses to edit or delete entries. Accounts are
// text:
//
//	store:<id>:dues        what a store owes the platform (debit balance = owes)
//	store:<id>:credit      a store's prepaid platform credits (credit balance = credits left)
//	pilot:<id>:payable     what the platform owes a pilot (credit balance = owed)
//	pilot:<id>:cash        cash a pilot is holding for a store or the platform (debit = holding)
//	brand:<id>:wallet      a brand's prepaid wallet (credit balance = money left); funds brand
//	                       promotions and its ads
//	customer:refunds       refunds owed to customers, until paid from the bank
//	platform:bank          the platform's bank account
//	platform:coins         HL coins the platform has promised (a liability; credit balance)
//	platform:revenue:commission | platform:revenue:fees | platform:revenue:cancellation | platform:revenue:ads
//	platform:gst:output | platform:tds:payable | platform:tcs:payable
//	platform:expense:delivery | platform:expense:discounts | platform:expense:coins
//
// Money paid by customers straight to a store's UPI ID never passes through the platform's bank:
// the ledger records only what the store then owes the platform (its dues).
package ledger

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/db"
)

// Entry is one line of a transaction.
type Entry struct {
	Account     string
	AmountPaise int64 // + debit, - credit
	Memo        string
}

// StoreDues is what a store owes the platform.
func StoreDues(id string) string { return "store:" + id + ":dues" }

// StoreCredit is a store's prepaid platform credits.
func StoreCredit(id string) string { return "store:" + id + ":credit" }

// PilotPayable is what the platform owes a pilot.
func PilotPayable(id string) string { return "pilot:" + id + ":payable" }

// PilotCash is cash a pilot is holding.
func PilotCash(id string) string { return "pilot:" + id + ":cash" }

// PilotCredit is a pilot's prepaid platform tokens (a credit balance means tokens left).
func PilotCredit(id string) string { return "pilot:" + id + ":credit" }

// BrandWallet is a brand's prepaid wallet (a credit balance means money left).
func BrandWallet(id int64) string { return fmt.Sprintf("brand:%d:wallet", id) }

// Platform accounts.
const (
	Bank              = "platform:bank"
	Unearned          = "platform:unearned"
	RevenueCommission = "platform:revenue:commission"
	RevenueFees       = "platform:revenue:fees"
	RevenueParcel     = "platform:revenue:parcel"
	GSTOutput         = "platform:gst:output"
	TDSPayable        = "platform:tds:payable"
	TCSPayable        = "platform:tcs:payable"
	ExpenseDelivery   = "platform:expense:delivery"
	ExpenseDiscounts  = "platform:expense:discounts"
	CustomerRefunds   = "customer:refunds"
	Coins             = "platform:coins"
	ExpenseCoins      = "platform:expense:coins"
	RevenueCancel     = "platform:revenue:cancellation"
	// RevenueAds is ad income (sponsored products, heroes, keywords, store boosts), without GST.
	RevenueAds = "platform:revenue:ads"
	// TDSReceivable is tax a brand withheld when paying for ads (claimed back against the platform's
	// own tax; the rate is the (CA) setting brands.tds_rate_bp).
	TDSReceivable = "platform:tds:receivable"
	// RevenuePilotTokens is the platform-access fee taken from a pilot's tokens per delivered job.
	RevenuePilotTokens = "platform:revenue:pilot_tokens"
)

// ErrUnbalanced means the entries do not add up to zero.
var ErrUnbalanced = errors.New("ledger transaction is not balanced")

// Post writes one balanced transaction inside tx and updates the store balance mirrors
// (stores.dues_paise / stores.credit_paise) in the same transaction. Zero-amount lines are dropped.
// It returns the transaction id ("" if every line was zero).
func Post(ctx context.Context, tx pgx.Tx, orderID string, entries ...Entry) (string, error) {
	var sum int64
	var lines []Entry
	for _, e := range entries {
		if e.AmountPaise == 0 {
			continue
		}
		if e.Account == "" || len(e.Account) > 120 {
			return "", fmt.Errorf("invalid ledger account %q", e.Account)
		}
		sum += e.AmountPaise
		lines = append(lines, e)
	}
	if sum != 0 {
		return "", fmt.Errorf("%w (sum %d)", ErrUnbalanced, sum)
	}
	if len(lines) == 0 {
		return "", nil
	}
	var txnID string
	if err := tx.QueryRow(ctx, `SELECT gen_random_uuid()::text`).Scan(&txnID); err != nil {
		return "", err
	}
	var order *string
	if orderID != "" {
		order = &orderID
	}
	for _, e := range lines {
		if _, err := tx.Exec(ctx, `INSERT INTO ledger_entries (txn_id, order_id, account, amount_paise, memo) VALUES ($1, $2, $3, $4, $5)`,
			txnID, order, e.Account, e.AmountPaise, e.Memo); err != nil {
			return "", err
		}
		if err := mirror(ctx, tx, e); err != nil {
			return "", err
		}
	}
	return txnID, nil
}

// mirror keeps the quick-read balances on the stores and pilots tables in step with the ledger.
func mirror(ctx context.Context, tx pgx.Tx, e Entry) error {
	if rest, ok := strings.CutPrefix(e.Account, "pilot:"); ok {
		id, kind, _ := strings.Cut(rest, ":")
		if kind == "credit" { // credit (negative) = more tokens
			_, err := tx.Exec(ctx, `UPDATE pilots SET credit_paise = credit_paise - $2 WHERE user_id::text = $1`, id, e.AmountPaise)
			return err
		}
		return nil
	}
	rest, ok := strings.CutPrefix(e.Account, "store:")
	if !ok {
		return nil
	}
	id, kind, ok := strings.Cut(rest, ":")
	if !ok {
		return nil
	}
	switch kind {
	case "dues": // debit = the store owes more
		_, err := tx.Exec(ctx, `UPDATE stores SET dues_paise = dues_paise + $2 WHERE id::text = $1`, id, e.AmountPaise)
		return err
	case "credit": // credit (negative) = more prepaid credits
		_, err := tx.Exec(ctx, `UPDATE stores SET credit_paise = credit_paise - $2 WHERE id::text = $1`, id, e.AmountPaise)
		return err
	}
	return nil
}

// Balance returns the sum of an account (positive = debit balance).
func Balance(ctx context.Context, q db.Querier, account string) (int64, error) {
	var b int64
	err := q.QueryRow(ctx, `SELECT COALESCE(SUM(amount_paise), 0) FROM ledger_entries WHERE account = $1`, account).Scan(&b)
	return b, err
}

// ApplyCredits moves prepaid credits against a store's outstanding dues (as much as both allow)
// and returns how much was applied. Call it inside the transaction that added the dues.
func ApplyCredits(ctx context.Context, tx pgx.Tx, storeID, orderID string) (int64, error) {
	var credit, dues int64
	// Lock the store row so two deliveries finishing together cannot spend the same credits twice.
	if err := tx.QueryRow(ctx, `SELECT credit_paise, dues_paise FROM stores WHERE id::text = $1 FOR UPDATE`, storeID).Scan(&credit, &dues); err != nil {
		return 0, err
	}
	use := min(credit, dues)
	if use <= 0 {
		return 0, nil
	}
	_, err := Post(ctx, tx, orderID,
		Entry{Account: StoreCredit(storeID), AmountPaise: use, Memo: "prepaid credits used"},
		Entry{Account: StoreDues(storeID), AmountPaise: -use, Memo: "dues paid from prepaid credits"},
	)
	return use, err
}
