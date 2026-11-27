package coins

import (
	"context"
	"testing"
	"time"

	"hyperlocall/internal/settings"
	"hyperlocall/internal/testdb"
)

// TestCoinsRules covers earning once, spending no more than the balance, expiry oldest first,
// giving back on cancellation, taking back on refund, and the line caps.
func TestCoinsRules(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	s := &settings.Store{Pool: pool, MaxAge: time.Millisecond}
	var user string
	if err := pool.QueryRow(ctx, `INSERT INTO users (phone) VALUES ('+919900000002') RETURNING id::text`).Scan(&user); err != nil {
		t.Fatal(err)
	}
	if EarnAmount(s, 50000, true) != 0 {
		t.Fatal("coins earned while earning is off")
	}
	_, _ = s.Save(ctx, pool, []settings.Change{{Key: "coins.earn_bp", Value: "10000"}, {Key: "coins.max_earn_paise", Value: "20000"}}, "t")
	s.Invalidate()
	if got := EarnAmount(s, 50000, true); got != 20000 {
		t.Fatalf("earn = %d, want the 20000 cap", got)
	}
	if EarnAmount(s, 50000, false) != 0 {
		t.Fatal("a second order this month earned under the first-order rule")
	}

	old := time.Now().AddDate(-1, -1, 0)
	if err := Earn(ctx, pool, s, user, "order-1", 10000, old); err != nil { // expired a month ago
		t.Fatal(err)
	}
	if err := Earn(ctx, pool, s, user, "order-1", 10000, old); err != ErrAlready {
		t.Fatal("the same order earned twice")
	}
	if err := Earn(ctx, pool, s, user, "order-2", 5000, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := Spend(ctx, pool, user, "order-3", 20000); err == nil {
		t.Fatal("spent more coins than the balance")
	}
	if err := Spend(ctx, pool, user, "order-3", 4000); err != nil { // uses the oldest coins first
		t.Fatal(err)
	}
	if err := Spend(ctx, pool, user, "order-3", 4000); err != ErrAlready {
		t.Fatal("the same order spent twice")
	}
	n, err := Expire(ctx, pool, time.Now())
	if err != nil || n != 1 {
		t.Fatalf("expired %d, %v", n, err)
	}
	bal, _ := Balance(ctx, pool, user)
	if bal != 5000 { // 10000 old − 4000 spent from it = 6000 expired; 5000 new remain
		t.Fatalf("balance after expiry = %d, want 5000", bal)
	}
	if n, _ := Expire(ctx, pool, time.Now()); n != 0 {
		t.Fatal("expired the same coins twice")
	}
	if err := RefundSpend(ctx, pool, user, "order-3"); err != nil {
		t.Fatal(err)
	}
	if err := ReverseEarn(ctx, pool, user, "order-2"); err != nil {
		t.Fatal(err)
	}
	bal, _ = Balance(ctx, pool, user)
	if bal != 4000 {
		t.Fatalf("balance = %d, want 4000 (the cancelled order's coins back, the refunded order's earn taken)", bal)
	}
	if _, err := pool.Exec(ctx, `UPDATE coins_entries SET delta_paise = 999999`); err == nil {
		t.Fatal("SECURITY: the coins ledger could be edited")
	}
	// Line caps: the smaller of the store's and the admin's.
	got := MaxSpend(s, []LineCap{{LinePaise: 100000, StoreMaxBP: 5000}, {LinePaise: 100000, StoreMaxBP: 1000}, {LinePaise: 100000, StoreMaxBP: 0}})
	if got != 20000+10000 {
		t.Fatalf("max spend = %d, want 30000", got)
	}
}
