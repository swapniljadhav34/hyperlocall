package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/db"
	"hyperlocall/internal/testdb"
)

// waitUntil polls fn until it is true or the time runs out.
func waitUntil(t *testing.T, what string, fn func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if fn() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// status returns a job's state.
func status(t *testing.T, q db.Querier, kind string) string {
	t.Helper()
	var s string
	if err := q.QueryRow(context.Background(), `SELECT status FROM jobs WHERE kind = $1`, kind).Scan(&s); err != nil {
		return "missing"
	}
	return s
}

// TestOutboxCommitsWithTheChange checks that a job enqueued in a rolled-back transaction never exists.
func TestOutboxCommitsWithTheChange(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	_ = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		if err := Enqueue(ctx, tx, "rolled_back", map[string]int{"n": 1}); err != nil {
			t.Fatal(err)
		}
		return errors.New("roll back")
	})
	if s := status(t, pool, "rolled_back"); s != "missing" {
		t.Fatalf("job from a rolled-back change exists: %s", s)
	}
	if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error { return Enqueue(ctx, tx, "committed", nil) }); err != nil {
		t.Fatal(err)
	}
	if s := status(t, pool, "committed"); s != "queued" {
		t.Fatalf("committed job state = %s", s)
	}
}

// TestDedupeQueuesOnce checks that a dedupe key queues the job only once.
func TestDedupeQueuesOnce(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		if err := Enqueue(ctx, pool, "once", nil, Dedupe("order:7:notify")); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind = 'once'`).Scan(&n)
	if n != 1 {
		t.Fatalf("%d jobs queued, want 1", n)
	}
}

// TestWorkerRunsRetriesAndGivesUp checks success, retry after failure, permanent failure, panics
// and the dead-job retry from the console.
func TestWorkerRunsRetriesAndGivesUp(t *testing.T) {
	pool := testdb.New(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var okRuns, flakyRuns atomic.Int32
	w := NewWorker(pool, 4)
	w.Handle("ok", func(_ context.Context, p json.RawMessage) error {
		var in struct{ N int }
		if err := json.Unmarshal(p, &in); err != nil || in.N != 5 {
			return Permanent(errors.New("bad payload"))
		}
		okRuns.Add(1)
		return nil
	})
	w.Handle("flaky", func(context.Context, json.RawMessage) error {
		if flakyRuns.Add(1) == 1 {
			return errors.New("temporary")
		}
		return nil
	})
	w.Handle("broken", func(context.Context, json.RawMessage) error { return Permanent(errors.New("cannot work")) })
	w.Handle("panics", func(context.Context, json.RawMessage) error { panic("boom") })

	_ = Enqueue(ctx, pool, "ok", map[string]int{"N": 5})
	_ = Enqueue(ctx, pool, "flaky", nil)
	_ = Enqueue(ctx, pool, "broken", nil)
	_ = Enqueue(ctx, pool, "panics", nil, MaxAttempts(1))
	_ = Enqueue(ctx, pool, "unknown_kind", nil)
	go w.Run(ctx)

	waitUntil(t, "ok job done", func() bool { return status(t, pool, "ok") == "done" })
	waitUntil(t, "broken job dead", func() bool { return status(t, pool, "broken") == "dead" })
	waitUntil(t, "panicking job dead", func() bool { return status(t, pool, "panics") == "dead" })
	waitUntil(t, "unknown job dead", func() bool { return status(t, pool, "unknown_kind") == "dead" })
	if okRuns.Load() != 1 {
		t.Fatalf("ok job ran %d times", okRuns.Load())
	}

	// The flaky job failed once and is waiting for its retry (5 s back-off). Pull it forward.
	waitUntil(t, "flaky job failed once", func() bool { return flakyRuns.Load() == 1 && status(t, pool, "flaky") == "queued" })
	_, _ = pool.Exec(ctx, `UPDATE jobs SET run_at = now() WHERE kind = 'flaky'`)
	waitUntil(t, "flaky job done", func() bool { return status(t, pool, "flaky") == "done" })

	dead, err := ListDead(ctx, pool, 0, 10)
	if err != nil || len(dead) != 3 {
		t.Fatalf("dead jobs = %d, %v; want 3", len(dead), err)
	}
	counts, _ := CountByStatus(ctx, pool)
	if counts["dead"] != 3 || counts["done"] != 2 {
		t.Fatalf("counts = %v", counts)
	}

	// Retry from the console: the broken job runs again (and fails again).
	var brokenID int64
	_ = pool.QueryRow(ctx, `SELECT id FROM jobs WHERE kind = 'broken'`).Scan(&brokenID)
	if ok, err := RetryDead(ctx, pool, brokenID); !ok || err != nil {
		t.Fatalf("retry = %v, %v", ok, err)
	}
	if ok, _ := RetryDead(ctx, pool, brokenID+10_000); ok {
		t.Fatal("retried a job that does not exist")
	}
}

// TestSchedulerEnqueuesOncePerInterval checks that two schedulers do not double a periodic job.
func TestSchedulerEnqueuesOncePerInterval(t *testing.T) {
	pool := testdb.New(t)
	ctx, cancel := context.WithCancel(context.Background())
	p := []Periodic{{Kind: "nightly_check", Every: time.Hour}}
	go RunScheduler(ctx, pool, p)
	go RunScheduler(ctx, pool, p)
	waitUntil(t, "periodic job queued", func() bool { return status(t, pool, "nightly_check") == "queued" })
	time.Sleep(200 * time.Millisecond)
	cancel()
	var n int
	_ = pool.QueryRow(context.Background(), `SELECT count(*) FROM jobs WHERE kind = 'nightly_check'`).Scan(&n)
	if n != 1 {
		t.Fatalf("%d periodic jobs queued, want 1", n)
	}
}
