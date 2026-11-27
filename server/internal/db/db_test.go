package db_test

import (
	"context"
	"strings"
	"testing"

	"hyperlocall/internal/db"
	"hyperlocall/internal/testdb"
)

// TestMigrateIsRepeatableAndGuardsEdits checks that running migrations again does nothing, and
// that an applied migration whose file changed stops the server.
func TestMigrateIsRepeatableAndGuardsEdits(t *testing.T) {
	pool := testdb.New(t) // already migrated once
	ctx := context.Background()
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatalf("second run: %v", err)
	}
	ms, err := db.Migrations()
	if err != nil || len(ms) == 0 {
		t.Fatalf("migrations: %v", err)
	}
	var n int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM schema_migrations`).Scan(&n)
	if n != len(ms) {
		t.Fatalf("%d recorded, %d files", n, len(ms))
	}
	// Pretend the first file was edited after being applied.
	if _, err := pool.Exec(ctx, `UPDATE schema_migrations SET checksum = 'old' WHERE version = $1`, ms[0].Version); err != nil {
		t.Fatal(err)
	}
	err = db.Migrate(ctx, pool)
	if err == nil || !strings.Contains(err.Error(), "never edit an applied migration") {
		t.Fatalf("edited migration not refused: %v", err)
	}
}

// TestPostGISIsInstalled checks the spatial extension the delivery code depends on.
func TestPostGISIsInstalled(t *testing.T) {
	pool := testdb.New(t)
	var metres float64
	// Pune station to Shaniwar Wada is roughly 2.3 km.
	err := pool.QueryRow(context.Background(), `SELECT ST_Distance(
		ST_MakePoint(73.8743, 18.5286)::geography, ST_MakePoint(73.8553, 18.5195)::geography)`).Scan(&metres)
	if err != nil || metres < 1500 || metres > 3000 {
		t.Fatalf("distance = %.0f m, %v", metres, err)
	}
}
