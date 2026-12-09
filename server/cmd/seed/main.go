// Command seed fills an empty database for staging or a first look (see internal/seed). Safe to run
// again: it only adds what is missing.
//
//	DATABASE_URL=... go run ./cmd/seed
//	docker compose -f deploy/compose.prod.yml exec api /app/seed     (staging)
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"hyperlocall/internal/db"
	"hyperlocall/internal/seed"
)

// main connects, migrates and seeds.
func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	pool, err := db.Open(ctx, os.Getenv("DATABASE_URL"), 2)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	report, err := seed.Run(ctx, pool)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	fmt.Println(report)
}
