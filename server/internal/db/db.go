// Package db opens the PostgreSQL connection pool, applies the numbered SQL migrations and
// provides small helpers for transactions and common error checks.
//
// Migrations are the files in migrations/ named NNNN_name.sql. They are built into the binary,
// applied in name order, each in its own transaction, and never edited once applied: the
// checksum of every applied file is stored, and the server refuses to start if an applied file
// has changed since (add a new migration instead).
package db

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// migrationFiles holds every .sql file in the migrations folder, baked into the binary so the
// server can upgrade its own database without extra files on the VM.
//
//go:embed migrations/*.sql
var migrationFiles embed.FS

// migrationLockID is a fixed number used for a PostgreSQL advisory lock, so two servers starting
// at the same time never run migrations together.
const migrationLockID = 727_274_001

// migrationName is the required file-name shape: four digits, an underscore, lower-case words.
var migrationName = regexp.MustCompile(`^\d{4}_[a-z0-9_]+$`)

// Open creates a connection pool and checks that the database answers.
func Open(ctx context.Context, url string, maxConns int32) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("parse DATABASE_URL: %w", err)
	}
	cfg.MaxConns = maxConns
	cfg.MaxConnIdleTime = 5 * time.Minute
	cfg.HealthCheckPeriod = 30 * time.Second
	// Every session works in India time for "business day" questions, and a single statement may
	// never run longer than 30 seconds (protects the server from a runaway query).
	cfg.ConnConfig.RuntimeParams["timezone"] = "Asia/Kolkata"
	cfg.ConnConfig.RuntimeParams["statement_timeout"] = "30000"

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	pingCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("database not reachable: %w", err)
	}
	return pool, nil
}

// Migration is one migration file.
type Migration struct {
	// Version is the file name without ".sql", for example "0001_foundation".
	Version string
	// SQL is the file's text.
	SQL string
	// Checksum is the SHA-256 of the text, used to detect edits to applied files.
	Checksum string
}

// Migrations returns every built-in migration in the order they are applied.
func Migrations() ([]Migration, error) {
	names, err := fs.Glob(migrationFiles, "migrations/*.sql")
	if err != nil {
		return nil, err
	}
	sort.Strings(names)
	out := make([]Migration, 0, len(names))
	for _, name := range names {
		version := strings.TrimSuffix(strings.TrimPrefix(name, "migrations/"), ".sql")
		if !migrationName.MatchString(version) {
			return nil, fmt.Errorf("migration file %q must be named NNNN_lower_case_name.sql", name)
		}
		raw, err := migrationFiles.ReadFile(name)
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(raw)
		out = append(out, Migration{Version: version, SQL: string(raw), Checksum: hex.EncodeToString(sum[:])})
	}
	return out, nil
}

// Migrate applies every migration that has not been applied yet, in name order. Each file runs
// inside its own transaction, so a failing file leaves no half-applied changes.
func Migrate(ctx context.Context, pool *pgxpool.Pool) error {
	migrations, err := Migrations()
	if err != nil {
		return err
	}
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()

	// Hold the advisory lock for the whole migration run.
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", migrationLockID); err != nil {
		return fmt.Errorf("take migration lock: %w", err)
	}
	defer conn.Exec(context.Background(), "SELECT pg_advisory_unlock($1)", migrationLockID) //nolint:errcheck

	if _, err := conn.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version    TEXT PRIMARY KEY,
		checksum   TEXT NOT NULL,
		applied_at TIMESTAMPTZ NOT NULL DEFAULT now())`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	applied := map[string]string{}
	rows, err := conn.Query(ctx, `SELECT version, checksum FROM schema_migrations`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var v, sum string
		if err := rows.Scan(&v, &sum); err != nil {
			rows.Close()
			return err
		}
		applied[v] = sum
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	for _, m := range migrations {
		if sum, done := applied[m.Version]; done {
			if sum != m.Checksum {
				return fmt.Errorf("migration %s was changed after it was applied; never edit an applied migration, add a new one", m.Version)
			}
			continue
		}
		tx, err := conn.Begin(ctx)
		if err != nil {
			return err
		}
		// A migration may build large indexes, so the normal 30-second statement limit is lifted
		// for this transaction only.
		if _, err := tx.Exec(ctx, "SET LOCAL statement_timeout = 0"); err != nil {
			_ = tx.Rollback(ctx)
			return err
		}
		if _, err := tx.Exec(ctx, m.SQL); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("migration %s failed: %w", m.Version, err)
		}
		if _, err := tx.Exec(ctx, "INSERT INTO schema_migrations (version, checksum) VALUES ($1, $2)", m.Version, m.Checksum); err != nil {
			_ = tx.Rollback(ctx)
			return err
		}
		if err := tx.Commit(ctx); err != nil {
			return fmt.Errorf("commit migration %s: %w", m.Version, err)
		}
	}
	return nil
}

// Querier is the set of methods shared by a pool and a transaction, so data-access functions
// can work with either.
type Querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// TxStarter is anything that can begin a transaction (a pool, or a transaction for a savepoint).
type TxStarter interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

// WithTx runs fn inside a transaction. If fn returns an error (or panics) the transaction is
// rolled back; otherwise it is committed.
func WithTx(ctx context.Context, starter TxStarter, fn func(tx pgx.Tx) error) (err error) {
	tx, err := starter.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback(context.Background())
			panic(p)
		}
		if err != nil {
			_ = tx.Rollback(context.Background())
		}
	}()
	if err = fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// IsUniqueViolation reports whether err is a PostgreSQL "duplicate key" error, optionally for one
// named constraint or unique index.
func IsUniqueViolation(err error, constraint string) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return constraint == "" || pgErr.ConstraintName == constraint
	}
	return false
}

// IsCheckViolation reports whether err is a PostgreSQL CHECK or trigger refusal (code 23514 for
// a CHECK constraint, 42501 for the append-only and ledger-balance triggers).
func IsCheckViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && (pgErr.Code == "23514" || pgErr.Code == "42501")
}

// IsNoRows reports whether err means "the query found nothing".
func IsNoRows(err error) bool { return errors.Is(err, pgx.ErrNoRows) }

// IsCode reports whether err is a PostgreSQL error with this SQLSTATE code (for example 23503 for
// a foreign key, 23P01 for an exclusion constraint).
func IsCode(err error, code string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == code
}
