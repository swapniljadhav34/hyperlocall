// Command seedimages gives catalogue products real photos from internal/seed/images (freely
// licensed; who made each one is in credits.json there). A file matches products by name:
// "toor-dal.jpg" goes to every product called "Toor Dal". Each photo goes through the same
// pipeline as an upload (re-encoded, WebP sizes, blur preview) into the API's media folder.
//
// Safe to run again: a product whose first photo is still in storage is left alone, so only
// products with no photo, or whose file has gone missing, change.
//
//	go run ./cmd/seedimages        (from server/, with the same DATABASE_URL and MEDIA_DIR as the API)
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/config"
	"hyperlocall/internal/db"
	"hyperlocall/internal/media"
)

// nonWord is everything a file name leaves out of a product name.
var nonWord = regexp.MustCompile(`[^a-z0-9]+`)

// slug turns "Photo Print, 4x6" into "photo-print-4x6".
func slug(name string) string {
	return strings.Trim(nonWord.ReplaceAllString(strings.ToLower(name), "-"), "-")
}

// main matches photos to products and saves them.
func main() {
	dir := flag.String("dir", filepath.Join("internal", "seed", "images"), "folder of <product-name>.jpg photos")
	flag.Parse()
	if err := run(*dir); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

// run does the work and prints what changed.
func run(dir string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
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

	rows, err := pool.Query(ctx, `SELECT p.id::text, p.name, coalesce(m.storage_key, '')
		FROM products p LEFT JOIN media_assets m ON m.id::text = p.image_ids[1] ORDER BY p.name`)
	if err != nil {
		return err
	}
	type product struct{ id, name, key string }
	products, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (product, error) {
		var p product
		return p, r.Scan(&p.id, &p.name, &p.key)
	})
	if err != nil {
		return err
	}

	saved := map[string]string{} // slug → media id made in this run (products that share a name share a photo)
	var added, kept, none int
	for _, p := range products {
		if p.key != "" {
			if ok, err := store.Exists(ctx, false, p.key); err == nil && ok {
				kept++
				continue
			}
		}
		s := slug(p.name)
		id, ok := saved[s]
		if !ok {
			raw, err := os.ReadFile(filepath.Join(dir, s+".jpg"))
			if errors.Is(err, os.ErrNotExist) {
				none++
				fmt.Printf("  no photo for %q (add %s.jpg)\n", p.name, s)
				continue
			}
			if err != nil {
				return err
			}
			proc, err := media.Process("image", raw)
			if err != nil {
				return fmt.Errorf("%s.jpg: %w", s, err)
			}
			if id, err = svc.Save(ctx, pool, proc, "product", "admin", "seed", nil, nil, false); err != nil {
				return fmt.Errorf("save %s.jpg: %w", s, err)
			}
			saved[s] = id
		}
		if _, err := pool.Exec(ctx, `UPDATE products SET image_ids = ARRAY[$2::text], updated_at = now() WHERE id::text = $1`, p.id, id); err != nil {
			return err
		}
		added++
		fmt.Printf("  photo for %q\n", p.name)
	}
	fmt.Printf("Done: %d products got a photo, %d already had one, %d have no photo file.\n", added, kept, none)
	return nil
}
