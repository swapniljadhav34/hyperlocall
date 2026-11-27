package promo

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"hyperlocall/internal/settings"
	"hyperlocall/internal/testdb"
)

// TestCouponLimits covers validity, per-person and overall limits under a rush, the device limit,
// and giving a coupon back when its order is cancelled.
func TestCouponLimits(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	s := &settings.Store{Pool: pool}
	now := time.Now()
	_, err := pool.Exec(ctx, `INSERT INTO coupons (code, title, kind, value_bp, max_discount_paise, starts_at, ends_at, max_uses, per_user_limit, service_keys)
		VALUES ('SAVE10', 'Save 10%', 'percent', 1000, 5000, $1, $2, 3, 1, '{essentials}')`, now.Add(-time.Hour), now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	users := make([]string, 6)
	for i := range users {
		if err := pool.QueryRow(ctx, `INSERT INTO users (phone) VALUES ($1) RETURNING id::text`, "+9199000001"+string(rune('0'+i))+"0").Scan(&users[i]); err != nil {
			t.Fatal(err)
		}
	}
	if c, err := Check(ctx, pool, s, Use{Code: "save10", UserID: users[0], ServiceKey: "essentials", Now: now}); err != nil || c.ValueBP != 1000 {
		t.Fatalf("valid coupon refused: %v", err)
	}
	if _, err := Check(ctx, pool, s, Use{Code: "SAVE10", UserID: users[0], ServiceKey: "fashion", Now: now}); err == nil {
		t.Fatal("coupon accepted for another service")
	}
	if _, err := Check(ctx, pool, s, Use{Code: "SAVE10", UserID: users[0], ServiceKey: "essentials", Now: now.Add(2 * time.Hour)}); err == nil {
		t.Fatal("expired coupon accepted")
	}
	// Six customers race for a coupon with 3 uses: exactly 3 succeed.
	var ok atomic.Int32
	var wg sync.WaitGroup
	for i, u := range users {
		wg.Add(1)
		go func(i int, u string) {
			defer wg.Done()
			tx, _ := pool.Begin(ctx)
			defer tx.Rollback(ctx)
			if Redeem(ctx, tx, "SAVE10", u, "order-"+string(rune('a'+i)), "", 500) == nil && tx.Commit(ctx) == nil {
				ok.Add(1)
			}
		}(i, u)
	}
	wg.Wait()
	if ok.Load() != 3 {
		t.Fatalf("%d uses recorded, want 3", ok.Load())
	}
	// One of them uses it again: refused by the per-person limit.
	var used string
	_ = pool.QueryRow(ctx, `SELECT user_id::text FROM coupon_uses LIMIT 1`).Scan(&used)
	if _, err := Check(ctx, pool, s, Use{Code: "SAVE10", UserID: used, ServiceKey: "essentials", Now: now}); err == nil {
		t.Fatal("per-person limit not applied")
	}
	// Cancelling an order gives the coupon back.
	var ref string
	_ = pool.QueryRow(ctx, `SELECT reference FROM coupon_uses WHERE user_id::text = $1`, used).Scan(&ref)
	if err := Reverse(ctx, pool, ref); err != nil {
		t.Fatal(err)
	}
	if _, err := Check(ctx, pool, s, Use{Code: "SAVE10", UserID: used, ServiceKey: "essentials", Now: now}); err != nil {
		t.Fatalf("coupon not given back after cancellation: %v", err)
	}
	// Device limit: two other accounts already used it on this phone.
	_, _ = pool.Exec(ctx, `UPDATE coupon_uses SET device_hash = 'phone-1'`)
	if _, err := Check(ctx, pool, s, Use{Code: "SAVE10", UserID: users[5], ServiceKey: "essentials", Now: now, DeviceHash: "phone-1"}); err == nil {
		t.Fatal("device limit not applied")
	}
}
