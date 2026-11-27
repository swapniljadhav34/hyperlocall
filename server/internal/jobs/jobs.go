// Package jobs is a small, reliable background job queue stored in PostgreSQL.
//
// Jobs are inserted with Enqueue using the SAME transaction as the change that causes them
// (for example "order paid" → "notify the store"). So a job is never lost, and never runs for
// a change that was rolled back. Many servers can run workers at once: FOR UPDATE SKIP LOCKED
// makes sure each job is picked up by only one of them.
package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/db"
)

// Handler processes one job. Returning an error retries the job later (with growing delays),
// unless the error is wrapped with Permanent.
type Handler func(ctx context.Context, payload json.RawMessage) error

// permanentError marks a failure that retrying cannot fix.
type permanentError struct{ err error }

// Error implements error.
func (p permanentError) Error() string { return p.err.Error() }

// Unwrap gives access to the original error.
func (p permanentError) Unwrap() error { return p.err }

// Permanent wraps err so the job is not retried.
func Permanent(err error) error { return permanentError{err} }

// options are optional settings for Enqueue.
type options struct {
	runAt       time.Time
	dedupeKey   string
	maxAttempts int
}

// Option changes how a job is enqueued.
type Option func(*options)

// At delays the job until t.
func At(t time.Time) Option { return func(o *options) { o.runAt = t } }

// After delays the job by d.
func After(d time.Duration) Option { return func(o *options) { o.runAt = time.Now().Add(d) } }

// Dedupe makes sure only one job with this key is ever queued.
func Dedupe(key string) Option { return func(o *options) { o.dedupeKey = key } }

// MaxAttempts sets how many times the job may be tried before it is marked dead.
func MaxAttempts(n int) Option { return func(o *options) { o.maxAttempts = n } }

// Enqueue adds a job. Pass the caller's transaction so the job commits together with the change.
func Enqueue(ctx context.Context, q db.Querier, kind string, payload any, opts ...Option) error {
	o := options{runAt: time.Now(), maxAttempts: 8}
	for _, opt := range opts {
		opt(&o)
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode job payload: %w", err)
	}
	var dedupe *string
	if o.dedupeKey != "" {
		dedupe = &o.dedupeKey
	}
	_, err = q.Exec(ctx, `INSERT INTO jobs (kind, payload, dedupe_key, run_at, max_attempts)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (dedupe_key) WHERE dedupe_key IS NOT NULL DO NOTHING`, kind, raw, dedupe, o.runAt, o.maxAttempts)
	return err
}

// Worker pulls jobs from the queue and runs their handlers.
type Worker struct {
	// pool is the database holding the jobs table.
	pool *pgxpool.Pool
	// handlers maps a job kind to the function that runs it.
	handlers map[string]Handler
	// concurrency is how many jobs may run at the same time.
	concurrency int
	// mu protects handlers.
	mu sync.RWMutex
	// JobTimeout is the longest one job may run (default 2 minutes).
	JobTimeout time.Duration
}

// NewWorker creates a worker that runs up to concurrency jobs at once.
func NewWorker(pool *pgxpool.Pool, concurrency int) *Worker {
	return &Worker{pool: pool, handlers: map[string]Handler{}, concurrency: concurrency}
}

// Handle registers the handler for a job kind.
func (w *Worker) Handle(kind string, h Handler) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.handlers[kind] = h
}

// claimed is a job taken from the queue.
type claimed struct {
	id          int64
	kind        string
	payload     json.RawMessage
	attempts    int
	maxAttempts int
}

// Run processes jobs until ctx is cancelled. It keeps up to `concurrency` jobs running and
// claims new ones as soon as a slot frees up, so one slow job never blocks the others.
func (w *Worker) Run(ctx context.Context) {
	slog.Info("job worker started", "concurrency", w.concurrency)
	slots := make(chan struct{}, w.concurrency) // one token per running job
	var wg sync.WaitGroup
	defer wg.Wait() // let running jobs finish saving their result before returning

	lastMaintenance := time.Time{}
	for ctx.Err() == nil {
		if time.Since(lastMaintenance) > time.Minute {
			w.maintenance(ctx)
			lastMaintenance = time.Now()
		}
		free := w.concurrency - len(slots)
		if free == 0 {
			sleep(ctx, 100*time.Millisecond)
			continue
		}
		batch, err := w.claim(ctx, free)
		if err != nil {
			if ctx.Err() == nil {
				slog.Error("claiming jobs failed", "err", err)
			}
			sleep(ctx, 2*time.Second)
			continue
		}
		if len(batch) == 0 {
			sleep(ctx, 500*time.Millisecond)
			continue
		}
		for _, j := range batch {
			slots <- struct{}{}
			wg.Add(1)
			go func(j claimed) {
				defer func() { <-slots; wg.Done() }()
				w.process(ctx, j)
			}(j)
		}
	}
}

// RunReady runs every job that is ready now, one after another, including jobs those jobs queue
// for now, until none is left (at most limit jobs). It returns how many ran. Tests use it instead
// of the background worker; the admin tool may use it to drain a queue by hand.
func (w *Worker) RunReady(ctx context.Context, limit int) (int, error) {
	n := 0
	for n < limit {
		batch, err := w.claim(ctx, 1)
		if err != nil {
			return n, err
		}
		if len(batch) == 0 {
			return n, nil
		}
		w.process(ctx, batch[0])
		n++
	}
	return n, nil
}

// claim locks up to n ready jobs for this worker.
func (w *Worker) claim(ctx context.Context, n int) ([]claimed, error) {
	rows, err := w.pool.Query(ctx, `UPDATE jobs SET status = 'running', locked_at = now(), attempts = attempts + 1
		WHERE id IN (SELECT id FROM jobs WHERE status = 'queued' AND run_at <= now()
		             ORDER BY run_at LIMIT $1 FOR UPDATE SKIP LOCKED)
		RETURNING id, kind, payload, attempts, max_attempts`, n)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []claimed
	for rows.Next() {
		var j claimed
		if err := rows.Scan(&j.id, &j.kind, &j.payload, &j.attempts, &j.maxAttempts); err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

// process runs one job and records the result.
func (w *Worker) process(ctx context.Context, j claimed) {
	w.mu.RLock()
	h, ok := w.handlers[j.kind]
	w.mu.RUnlock()

	var err error
	if !ok {
		err = Permanent(fmt.Errorf("no handler for job kind %q", j.kind))
	} else {
		timeout := w.JobTimeout
		if timeout <= 0 {
			timeout = 2 * time.Minute
		}
		jobCtx, cancel := context.WithTimeout(ctx, timeout)
		err = safeRun(jobCtx, h, j.payload)
		cancel()
	}

	// Use a fresh context so results are saved even during shutdown.
	saveCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err == nil {
		_, _ = w.pool.Exec(saveCtx, `UPDATE jobs SET status = 'done', locked_at = NULL, last_error = '', finished_at = now() WHERE id = $1`, j.id)
		return
	}
	var perm permanentError
	if errors.As(err, &perm) || j.attempts >= j.maxAttempts {
		slog.Error("job failed permanently", "id", j.id, "kind", j.kind, "attempts", j.attempts, "err", err)
		_, _ = w.pool.Exec(saveCtx, `UPDATE jobs SET status = 'dead', locked_at = NULL, last_error = $2, finished_at = now() WHERE id = $1`, j.id, truncate(err.Error()))
		return
	}
	delay := backoff(j.attempts)
	slog.Warn("job failed, will retry", "id", j.id, "kind", j.kind, "attempt", j.attempts, "retry_in", delay.String(), "err", err)
	_, _ = w.pool.Exec(saveCtx, `UPDATE jobs SET status = 'queued', locked_at = NULL, last_error = $2, run_at = now() + $3::interval WHERE id = $1`,
		j.id, truncate(err.Error()), fmt.Sprintf("%d milliseconds", delay.Milliseconds()))
}

// safeRun calls a handler and converts a panic into an error, so one bad job cannot kill the worker.
func safeRun(ctx context.Context, h Handler, payload json.RawMessage) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("job panicked: %v", p)
		}
	}()
	return h(ctx, payload)
}

// maintenance re-queues jobs stuck in 'running' (their server crashed) and deletes old finished jobs.
func (w *Worker) maintenance(ctx context.Context) {
	// A job counts as stuck after twice its time limit (at least 5 minutes), so a job that is
	// still running normally is never started a second time.
	stuckAfter := max(5*time.Minute, 2*w.JobTimeout)
	_, err := w.pool.Exec(ctx, `UPDATE jobs SET status = 'queued', locked_at = NULL
		WHERE status = 'running' AND locked_at < now() - $1::interval`, fmt.Sprintf("%d seconds", int(stuckAfter.Seconds())))
	if err != nil && ctx.Err() == nil {
		slog.Error("job maintenance failed", "err", err)
	}
	// Keep finished jobs for a week for debugging. Jobs with a dedupe key are kept 30 days so the
	// "only once" protection outlives any realistic retry. Dead jobs are kept for admin review.
	_, _ = w.pool.Exec(ctx, `DELETE FROM jobs WHERE status = 'done' AND (
		(dedupe_key IS NULL AND created_at < now() - interval '7 days') OR created_at < now() - interval '30 days')`)
}

// backoff returns the wait before retry n: 5s, 10s, 20s ... capped at 30 minutes.
func backoff(attempt int) time.Duration {
	d := time.Duration(5*math.Pow(2, float64(attempt-1))) * time.Second
	return min(d, 30*time.Minute)
}

// sleep waits for d or until ctx is cancelled.
func sleep(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

// truncate keeps stored error messages short.
func truncate(s string) string {
	if len(s) > 1000 {
		return s[:1000]
	}
	return s
}
