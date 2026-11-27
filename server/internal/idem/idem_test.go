package idem

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/testdb"
)

// TestDoRunsOnce checks replay, concurrent retries, failure and key reuse.
func TestDoRunsOnce(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	_, _ = pool.Exec(ctx, `CREATE TABLE test_orders (id BIGSERIAL PRIMARY KEY, note TEXT)`)

	var runs atomic.Int32
	place := func(tx pgx.Tx) (Result, error) {
		runs.Add(1)
		time.Sleep(100 * time.Millisecond) // long enough for the concurrent retries to overlap
		var id int64
		if err := tx.QueryRow(ctx, `INSERT INTO test_orders (note) VALUES ('x') RETURNING id`).Scan(&id); err != nil {
			return Result{}, err
		}
		return Result{Status: 201, Body: map[string]int64{"order_id": id}}, nil
	}
	hash, _ := HashRequest(map[string]any{"items": []int{1, 2}})

	// Five copies of the same request at the same time: the action runs once and all get one answer.
	var wg sync.WaitGroup
	answers := make([]Saved, 5)
	errs := make([]error, 5)
	for i := range answers {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			answers[i], errs[i] = Do(ctx, pool, "customer:1:place_order", "key-00000001", hash, place)
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("request %d: %v", i, err)
		}
		if string(answers[i].Body) != string(answers[0].Body) || answers[i].Status != 201 {
			t.Fatalf("request %d got a different answer: %s vs %s", i, answers[i].Body, answers[0].Body)
		}
	}
	if runs.Load() != 1 {
		t.Fatalf("action ran %d times, want 1", runs.Load())
	}
	var orders int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM test_orders`).Scan(&orders)
	if orders != 1 {
		t.Fatalf("%d orders created, want 1", orders)
	}

	// The same key with another body is refused.
	other, _ := HashRequest(map[string]any{"items": []int{9}})
	if _, err := Do(ctx, pool, "customer:1:place_order", "key-00000001", other, place); !errors.Is(err, ErrKeyReused) {
		t.Fatalf("reused key accepted: %v", err)
	}
	// Another customer may use the same key text: scopes keep them apart.
	if s, err := Do(ctx, pool, "customer:2:place_order", "key-00000001", hash, place); err != nil || s.Replayed {
		t.Fatalf("another scope was blocked: %v %v", s, err)
	}

	// A failed action saves nothing, so the retry runs.
	failing := func(tx pgx.Tx) (Result, error) { return Result{}, errors.New("store closed") }
	if _, err := Do(ctx, pool, "customer:1:place_order", "key-00000002", hash, failing); err == nil {
		t.Fatal("failure not returned")
	}
	before := runs.Load()
	if s, err := Do(ctx, pool, "customer:1:place_order", "key-00000002", hash, place); err != nil || s.Replayed {
		t.Fatalf("retry after failure: %v %v", s, err)
	}
	if runs.Load() != before+1 {
		t.Fatal("retry after failure did not run the action")
	}

	if _, err := DeleteOlderThan(ctx, pool, time.Minute); err == nil {
		t.Fatal("deleted records younger than an hour")
	}
	if n, err := DeleteOlderThan(ctx, pool, 24*time.Hour); err != nil || n != 0 {
		t.Fatalf("delete = %d, %v", n, err)
	}
}
