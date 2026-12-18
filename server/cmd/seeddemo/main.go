// Command seeddemo adds demo data across every vertical for local design work in the Studio (see
// internal/seed/demo.go). Draw the pictures first, then run it with the API's DATABASE_URL and
// MEDIA_DIR. Never for staging or production.
//
//	python scripts/demo_images.py
//	go run ./cmd/seeddemo
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"hyperlocall/internal/config"
	"hyperlocall/internal/db"
	"hyperlocall/internal/listing"
	"hyperlocall/internal/media"
	"hyperlocall/internal/seed"
	"hyperlocall/internal/settings"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if cfg.IsProduction() {
		return fmt.Errorf("demo data is for local work only")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	pool, err := db.Open(ctx, cfg.DatabaseURL, 2)
	if err != nil {
		return err
	}
	defer pool.Close()
	store := media.Local{Dir: cfg.MediaDir}
	svc := &media.Service{LocalDir: cfg.MediaDir, Override: store}
	save := func(ctx context.Context, raw []byte, purpose string) (string, error) {
		proc, err := media.Process("image", raw)
		if err != nil {
			return "", err
		}
		return svc.Save(ctx, pool, proc, purpose, "admin", "seed", nil, nil, false)
	}
	report, err := seed.RunDemo(ctx, pool, filepath.Join("internal", "seed", "demo"), save)
	if err != nil {
		return err
	}
	fmt.Println(report)
	n, err := (&listing.Refresher{Pool: pool, Settings: &settings.Store{Pool: pool}}).Refresh(ctx)
	if err != nil {
		return err
	}
	if err := seed.DemoSales(ctx, pool); err != nil {
		return err
	}
	fmt.Printf("Listing facts worked out for %d offers; demo sales and ratings set.\n", n)
	return nil
}
