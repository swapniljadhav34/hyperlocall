package jobs

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"hyperlocall/internal/db"
)

// DeadJob is a job that failed for good, as shown on the console's "Failed jobs" page.
type DeadJob struct {
	ID        int64           `json:"id"`
	Kind      string          `json:"kind"`
	Payload   json.RawMessage `json:"payload"`
	Attempts  int             `json:"attempts"`
	LastError string          `json:"last_error"`
	CreatedAt time.Time       `json:"created_at"`
	// FinishedAt is when the job was given up on.
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}

// ListDead returns up to limit failed jobs, newest first, starting below beforeID (0 = from the top).
func ListDead(ctx context.Context, q db.Querier, beforeID int64, limit int) ([]DeadJob, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if beforeID <= 0 {
		beforeID = 1<<63 - 1
	}
	rows, err := q.Query(ctx, `SELECT id, kind, payload, attempts, last_error, created_at, finished_at
		FROM jobs WHERE status = 'dead' AND id < $1 ORDER BY id DESC LIMIT $2`, beforeID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DeadJob{}
	for rows.Next() {
		var j DeadJob
		if err := rows.Scan(&j.ID, &j.Kind, &j.Payload, &j.Attempts, &j.LastError, &j.CreatedAt, &j.FinishedAt); err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

// RetryDead puts one failed job back in the queue with a fresh set of attempts.
// It reports false when the job does not exist or is not dead.
func RetryDead(ctx context.Context, q db.Querier, id int64) (bool, error) {
	tag, err := q.Exec(ctx, `UPDATE jobs SET status = 'queued', attempts = 0, run_at = now(), finished_at = NULL
		WHERE id = $1 AND status = 'dead'`, id)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// CountByStatus returns how many jobs are in each state (for the Health page and Sentinel).
func CountByStatus(ctx context.Context, q db.Querier) (map[string]int64, error) {
	rows, err := q.Query(ctx, `SELECT status, count(*) FROM jobs GROUP BY status`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{"queued": 0, "running": 0, "done": 0, "dead": 0}
	for rows.Next() {
		var s string
		var n int64
		if err := rows.Scan(&s, &n); err != nil {
			return nil, err
		}
		out[s] = n
	}
	return out, rows.Err()
}

// Periodic describes a job that should run on a fixed interval (for example the nightly money
// check, or the 5-minute synthetic journey).
type Periodic struct {
	// Kind is the job kind to enqueue.
	Kind string
	// Every is the interval between runs.
	Every time.Duration
	// Payload is passed to the handler (optional).
	Payload any
}

// RunScheduler enqueues each periodic job once per interval until ctx is cancelled. The dedupe
// key contains the interval number, so several processes running the scheduler at once still
// enqueue each run only once.
func RunScheduler(ctx context.Context, q db.Querier, periodic []Periodic) {
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	for {
		now := time.Now()
		for _, p := range periodic {
			if p.Every <= 0 {
				continue
			}
			slot := now.UnixNano() / int64(p.Every)
			key := fmt.Sprintf("periodic:%s:%d", p.Kind, slot)
			if err := Enqueue(ctx, q, p.Kind, p.Payload, Dedupe(key), MaxAttempts(3)); err != nil && ctx.Err() == nil {
				slog.Error("scheduler could not enqueue a periodic job", "kind", p.Kind, "err", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
