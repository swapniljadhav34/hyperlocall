package ledger

import (
	"context"
	"errors"
	"math/rand"
	"testing"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/db"
	"hyperlocall/internal/testdb"
)

// TestEveryTransactionSumsToZero is the property test of MASTER_PROMPT 5.14: whatever is posted,
// the ledger as a whole and each transaction sum to zero, and the database refuses anything else.
func TestEveryTransactionSumsToZero(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	rng := rand.New(rand.NewSource(7))
	accounts := []string{Bank, RevenueCommission, GSTOutput, Coins, CustomerRefunds, "pilot:p1:payable", "store:s1:dues"}
	for i := 0; i < 1000; i++ {
		n := 2 + rng.Intn(4)
		lines := make([]Entry, n)
		var sum int64
		for j := 0; j < n-1; j++ {
			amt := int64(rng.Intn(200000) - 100000)
			lines[j] = Entry{Account: accounts[rng.Intn(len(accounts))], AmountPaise: amt}
			sum += amt
		}
		lines[n-1] = Entry{Account: accounts[rng.Intn(len(accounts))], AmountPaise: -sum}
		if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error { _, err := Post(ctx, tx, "", lines...); return err }); err != nil {
			t.Fatalf("balanced transaction %d refused: %v", i, err)
		}
	}
	var total int64
	var unbalanced int
	_ = pool.QueryRow(ctx, `SELECT coalesce(sum(amount_paise), 0) FROM ledger_entries`).Scan(&total)
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM (SELECT txn_id FROM ledger_entries GROUP BY txn_id HAVING sum(amount_paise) <> 0) x`).Scan(&unbalanced)
	if total != 0 || unbalanced != 0 {
		t.Fatalf("ledger total %d, unbalanced transactions %d", total, unbalanced)
	}
	// The code refuses an unbalanced transaction...
	err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		_, err := Post(ctx, tx, "", Entry{Account: Bank, AmountPaise: 100}, Entry{Account: RevenueFees, AmountPaise: -99})
		return err
	})
	if !errors.Is(err, ErrUnbalanced) {
		t.Fatalf("unbalanced post: %v", err)
	}
	// ...and so does the database, even if someone writes SQL by hand.
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO ledger_entries (txn_id, account, amount_paise) VALUES (gen_random_uuid(), 'platform:bank', 500)`)
		return err
	})
	if err == nil {
		t.Fatal("SECURITY: the database accepted an unbalanced ledger entry")
	}
	if _, err := pool.Exec(ctx, `UPDATE ledger_entries SET amount_paise = amount_paise + 1`); err == nil {
		t.Fatal("SECURITY: a ledger entry was edited")
	}
	if _, err := pool.Exec(ctx, `DELETE FROM ledger_entries`); err == nil {
		t.Fatal("SECURITY: ledger entries were deleted")
	}
}
