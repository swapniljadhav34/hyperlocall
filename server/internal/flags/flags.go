// Package flags reads the on/off feature switches from the feature_flags table (managed in the
// admin console). Answers are kept in memory for 15 seconds, so checking a switch on every
// request costs nothing and a change in the console applies within seconds.
//
// Unknown switches are off. If the database cannot be reached the last known values are used;
// if nothing was ever loaded, every switch reads as off (fail closed).
package flags

import (
	"context"
	"errors"
	"sort"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/db"
)

// ttl is how long switch values are reused before being read again.
const ttl = 15 * time.Second

// Default is a switch that must exist, with its starting state and a plain description.
type Default struct {
	// Key is the switch name, for example "gift_cards".
	Key string
	// Enabled is the starting state on a fresh install.
	Enabled bool
	// Description explains the switch to the owner.
	Description string
}

// Flags is the feature-switch reader.
type Flags struct {
	// Pool is the database holding feature_flags.
	Pool *pgxpool.Pool

	// mu protects values and fetched.
	mu sync.Mutex
	// values is the cached copy of every switch.
	values map[string]bool
	// fetched is when values was last read from the database.
	fetched time.Time
}

// Enabled reports whether a switch is on. Unknown switches are off.
func (f *Flags) Enabled(ctx context.Context, key string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.values == nil || time.Since(f.fetched) > ttl {
		if values, err := f.load(ctx); err == nil {
			f.values, f.fetched = values, time.Now()
		}
		if f.values == nil {
			return false // database unreachable and nothing cached: fail closed
		}
	}
	return f.values[key]
}

// load reads every switch from the database.
func (f *Flags) load(ctx context.Context) (map[string]bool, error) {
	rows, err := f.Pool.Query(ctx, `SELECT key, enabled FROM feature_flags`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := map[string]bool{}
	for rows.Next() {
		var k string
		var on bool
		if err := rows.Scan(&k, &on); err != nil {
			return nil, err
		}
		values[k] = on
	}
	return values, rows.Err()
}

// Invalidate forgets cached values (called after an admin changes a switch).
func (f *Flags) Invalidate() {
	f.mu.Lock()
	f.values = nil
	f.mu.Unlock()
}

// EnsureDefaults adds any missing switches with their starting state. Existing switches keep
// whatever the owner set.
func EnsureDefaults(ctx context.Context, q db.Querier, defaults []Default) error {
	for _, d := range defaults {
		if _, err := q.Exec(ctx, `INSERT INTO feature_flags (key, enabled, description) VALUES ($1, $2, $3)
			ON CONFLICT (key) DO UPDATE SET description = EXCLUDED.description`, d.Key, d.Enabled, d.Description); err != nil {
			return err
		}
	}
	return nil
}

// Flag is one switch as shown in the console.
type Flag struct {
	Key         string    `json:"key"`
	Enabled     bool      `json:"enabled"`
	Description string    `json:"description"`
	UpdatedBy   string    `json:"updated_by"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// List returns every switch, sorted by key.
func (f *Flags) List(ctx context.Context) ([]Flag, error) {
	rows, err := f.Pool.Query(ctx, `SELECT key, enabled, description, updated_by, updated_at FROM feature_flags`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Flag{}
	for rows.Next() {
		var fl Flag
		if err := rows.Scan(&fl.Key, &fl.Enabled, &fl.Description, &fl.UpdatedBy, &fl.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, fl)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, rows.Err()
}

// ErrUnknownFlag is returned when changing a switch that does not exist.
var ErrUnknownFlag = errors.New("unknown feature switch")

// Set turns a switch on or off and writes the audit record in the same transaction.
func (f *Flags) Set(ctx context.Context, key string, enabled bool, by audit.Actor, ip string) error {
	err := db.WithTx(ctx, f.Pool, func(tx pgx.Tx) error {
		var was bool
		err := tx.QueryRow(ctx, `SELECT enabled FROM feature_flags WHERE key = $1 FOR UPDATE`, key).Scan(&was)
		if db.IsNoRows(err) {
			return ErrUnknownFlag
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE feature_flags SET enabled = $2, updated_by = $3, updated_at = now() WHERE key = $1`,
			key, enabled, by.ID); err != nil {
			return err
		}
		return audit.Log(ctx, tx, audit.Entry{Actor: by, IP: ip, Action: "update", Entity: "feature_flag", EntityID: key,
			Before: map[string]bool{"enabled": was}, After: map[string]bool{"enabled": enabled}})
	})
	if err == nil {
		f.Invalidate()
	}
	return err
}
