// Package testdb gives tests a real, empty, fully migrated PostgreSQL + PostGIS database.
//
// It connects to the server named by TEST_DATABASE_URL (default: the development container from
// deploy/compose.dev.yml), builds a template database once per set of migrations, and clones a
// fresh database from it for each call to New. The clone is dropped when the test ends.
//
// When no database server is reachable, tests are skipped with a clear message, unless
// TEST_REQUIRE_DB=1 is set (as in CI), in which case they fail.
package testdb

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/db"
)

// defaultAdminURL is the development container's maintenance database.
const defaultAdminURL = "postgres://hyperlocall:hyperlocall@localhost:55440/postgres?sslmode=disable"

// templateLockID serialises template creation between test processes that run in parallel.
const templateLockID = 727_274_900

// AdminURL returns the URL of the database server used for tests.
func AdminURL() string {
	if v := strings.TrimSpace(os.Getenv("TEST_DATABASE_URL")); v != "" {
		return v
	}
	return defaultAdminURL
}

// New returns a pool connected to a brand-new migrated database for this test.
func New(t testing.TB) *pgxpool.Pool {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	admin, err := pgx.Connect(ctx, AdminURL())
	if err != nil {
		if os.Getenv("TEST_REQUIRE_DB") == "1" {
			t.Fatalf("test database not reachable: %v", err)
		}
		t.Skipf("test database not reachable (%v); start it with: docker compose -f deploy/compose.dev.yml up -d", err)
	}
	defer admin.Close(context.Background())

	template, err := ensureTemplate(ctx, admin)
	if err != nil {
		t.Fatalf("build template database: %v", err)
	}

	name := "hltest_" + randomHex(6)
	if _, err := admin.Exec(ctx, fmt.Sprintf(`CREATE DATABASE %s TEMPLATE %s`, name, template)); err != nil {
		t.Fatalf("create test database: %v", err)
	}
	pool, err := db.Open(ctx, withDatabase(AdminURL(), name), 10)
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	t.Cleanup(func() {
		pool.Close()
		dropCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if c, err := pgx.Connect(dropCtx, AdminURL()); err == nil {
			_, _ = c.Exec(dropCtx, fmt.Sprintf(`DROP DATABASE IF EXISTS %s WITH (FORCE)`, name))
			_ = c.Close(dropCtx)
		}
	})
	return pool
}

// ensureTemplate creates (once) a migrated template database named after the migrations' checksum,
// and returns its name.
func ensureTemplate(ctx context.Context, admin *pgx.Conn) (string, error) {
	migrations, err := db.Migrations()
	if err != nil {
		return "", err
	}
	h := sha256.New()
	for _, m := range migrations {
		h.Write([]byte(m.Version + m.Checksum))
	}
	name := "hltemplate_" + hex.EncodeToString(h.Sum(nil))[:16]

	if _, err := admin.Exec(ctx, `SELECT pg_advisory_lock($1)`, templateLockID); err != nil {
		return "", err
	}
	defer admin.Exec(context.Background(), `SELECT pg_advisory_unlock($1)`, templateLockID) //nolint:errcheck

	var exists bool
	if err := admin.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)`, name).Scan(&exists); err != nil {
		return "", err
	}
	if exists {
		return name, nil
	}
	building := name + "_build"
	_, _ = admin.Exec(ctx, fmt.Sprintf(`DROP DATABASE IF EXISTS %s WITH (FORCE)`, building))
	if _, err := admin.Exec(ctx, fmt.Sprintf(`CREATE DATABASE %s`, building)); err != nil {
		return "", err
	}
	pool, err := db.Open(ctx, withDatabase(AdminURL(), building), 2)
	if err != nil {
		return "", err
	}
	err = db.Migrate(ctx, pool)
	pool.Close()
	if err != nil {
		_, _ = admin.Exec(context.Background(), fmt.Sprintf(`DROP DATABASE IF EXISTS %s WITH (FORCE)`, building))
		return "", err
	}
	// Rename only after a complete migration, so a half-built template is never used.
	if _, err := admin.Exec(ctx, fmt.Sprintf(`ALTER DATABASE %s RENAME TO %s`, building, name)); err != nil {
		return "", err
	}
	return name, nil
}

// withDatabase returns url with its database name replaced.
func withDatabase(raw, name string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	u.Path = "/" + name
	return u.String()
}

// randomHex returns 2n random lower-case hex characters (safe inside an SQL identifier).
func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
