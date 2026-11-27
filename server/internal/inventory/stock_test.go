package inventory

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"hyperlocall/internal/testdb"
)

// TestHoldsNeverOversell races many checkouts for the last items and checks the rules for holds,
// release, expiry, sale and batches.
func TestHoldsNeverOversell(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	var offerID string
	err := pool.QueryRow(ctx, `WITH u AS (INSERT INTO users (phone) VALUES ('+919900000001') RETURNING id),
		c AS (INSERT INTO cities (name, state_code) VALUES ('Pune', '27') RETURNING id),
		pa AS (INSERT INTO partners (kind, business_type, display_name, owner_user_id) SELECT 'store', 'essentials', 'Shop', id FROM u RETURNING id),
		st AS (INSERT INTO stores (partner_id, name, address, location, city_id, state_code)
		       SELECT pa.id, 'Store', 'Road 1, Pune', ST_MakePoint(73.85, 18.52)::geography, c.id, '27' FROM pa, c RETURNING id),
		pr AS (INSERT INTO products (category_id, name, status) SELECT id, 'Milk 1 L', 'approved' FROM categories WHERE key = 'dairy_bread' RETURNING id)
		INSERT INTO offers (store_id, product_id, price_paise, mrp_paise) SELECT st.id, pr.id, 6800, 7000 FROM st, pr RETURNING id::text`).Scan(&offerID)
	if err != nil {
		t.Fatal(err)
	}
	soon := "2026-12-01"
	later := "2027-01-01"
	if err := Receive(ctx, pool, offerID, 3, "LATE", &later, "test", "t"); err != nil {
		t.Fatal(err)
	}
	if err := Receive(ctx, pool, offerID, 2, "SOON", &soon, "test", "t"); err != nil {
		t.Fatal(err)
	}

	// 20 customers try to hold 1 each of the 5 in stock at the same moment: exactly 5 succeed.
	var ok, refused atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			err := Hold(ctx, pool, "checkout-"+string(rune('a'+i)), []Line{{OfferID: offerID, Qty: 1}}, time.Minute)
			switch {
			case err == nil:
				ok.Add(1)
			case errors.Is(err, ErrNotEnoughStock):
				refused.Add(1)
			default:
				t.Errorf("hold: %v", err)
			}
		}(i)
	}
	wg.Wait()
	if ok.Load() != 5 || refused.Load() != 15 {
		t.Fatalf("held %d, refused %d; want 5 and 15", ok.Load(), refused.Load())
	}
	var held int
	_ = pool.QueryRow(ctx, `SELECT held FROM stock WHERE offer_id = $1`, offerID).Scan(&held)
	if held != 5 {
		t.Fatalf("held = %d", held)
	}

	// Find one successful reference, sell it; release another; expire the rest.
	var sold, released string
	_ = pool.QueryRow(ctx, `SELECT reference FROM stock_holds ORDER BY reference LIMIT 1`).Scan(&sold)
	_ = pool.QueryRow(ctx, `SELECT reference FROM stock_holds ORDER BY reference DESC LIMIT 1`).Scan(&released)
	if err := Sell(ctx, pool, sold, "order"); err != nil {
		t.Fatal(err)
	}
	if err := Sell(ctx, pool, sold, "order"); err == nil {
		t.Fatal("a hold was sold twice")
	}
	if err := Release(ctx, pool, released); err != nil {
		t.Fatal(err)
	}
	_, _ = pool.Exec(ctx, `UPDATE stock_holds SET expires_at = now() - interval '1 second' WHERE status = 'held'`)
	n, err := ReleaseExpired(ctx, pool)
	if err != nil || n != 3 {
		t.Fatalf("expired released = %d, %v", n, err)
	}
	var onHand int
	_ = pool.QueryRow(ctx, `SELECT on_hand, held FROM stock WHERE offer_id = $1`, offerID).Scan(&onHand, &held)
	if onHand != 4 || held != 0 {
		t.Fatalf("on_hand=%d held=%d; want 4 and 0", onHand, held)
	}
	// The sale came out of the batch that expires first.
	var soonLeft int
	_ = pool.QueryRow(ctx, `SELECT qty_left FROM batches WHERE batch_code = 'SOON'`).Scan(&soonLeft)
	if soonLeft != 1 {
		t.Fatalf("first-expiring batch has %d left, want 1", soonLeft)
	}
	// Stock cannot be adjusted below what is held, and movements explain every change.
	_ = Hold(ctx, pool, "late-buyer", []Line{{OfferID: offerID, Qty: 4}}, time.Minute)
	if err := Adjust(ctx, pool, offerID, -1, "wastage", "", "t"); err == nil {
		t.Fatal("stock held by an order was written off")
	}
	var sum int
	_ = pool.QueryRow(ctx, `SELECT sum(delta) FROM stock_movements WHERE offer_id = $1`, offerID).Scan(&sum)
	if sum != onHand {
		t.Fatalf("movements sum to %d, stock is %d", sum, onHand)
	}
}
