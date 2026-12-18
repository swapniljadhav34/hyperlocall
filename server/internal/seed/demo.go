package seed

// Demo data for every vertical, for local design work in the Studio (never staging or production):
// made-up brands, tags, products with pictures and discounts on the demo store, a demo home-services
// business with bookable services, banners for Home and each vertical, live coupons (one with a
// basket threshold for the reward bar) and sales and ratings for the best-seller and trending lists.
// What it adds is listed in demo/pictures.json; scripts/demo_images.py draws the pictures from it.
// Running it again adds only what is missing.

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/db"
	"hyperlocall/internal/studio"
)

//go:embed demo/pictures.json
var demoJSON []byte

const (
	demoSvcOwnerID   = "5eed0000-0000-4000-8000-0000000000b1"
	demoSvcPartnerID = "5eed0000-0000-4000-8000-0000000000b2"
	demoSvcStoreID   = "5eed0000-0000-4000-8000-0000000000b3"

	demoPrintOwnerID   = "5eed0000-0000-4000-8000-0000000000b4"
	demoPrintPartnerID = "5eed0000-0000-4000-8000-0000000000b5"
	demoPrintStoreID   = "5eed0000-0000-4000-8000-0000000000b6"
	demoScrapOwnerID   = "5eed0000-0000-4000-8000-0000000000b7"
	demoScrapPartnerID = "5eed0000-0000-4000-8000-0000000000b8"
	demoScrapStoreID   = "5eed0000-0000-4000-8000-0000000000b9"
)

// demoRiders are approved demo riders in the demo city: a bike for parcels and a mini truck for
// goods shifting (the parcel and transport services show only where such a rider works).
var demoRiders = []struct{ id, phone, name, vehicle string }{
	{"5eed0000-0000-4000-8000-0000000000c1", "+916000000078", "Demo Parcel Rider", "bike"},
	{"5eed0000-0000-4000-8000-0000000000c2", "+916000000079", "Demo Mini Truck", "mini_truck"},
}

// demoPrintPrices are the demo print shop's prices for the catalogue's print items, in the order of
// printProducts (paise per page or print).
var demoPrintPrices = []int64{200, 1000, 1500}

// demoScrapRates are the demo scrap dealer's rate card.
var demoScrapRates = []struct {
	material, name, unit string
	rate                 int64
}{
	{"newspaper", "Newspaper", "kg", 1400},
	{"cardboard", "Cardboard", "kg", 900},
	{"plastic", "Plastic", "kg", 1000},
	{"iron", "Iron", "kg", 2800},
	{"ewaste", "Old phone", "piece", 15000},
}

// demoMoreSupply adds supply for the services that need more than a shop: a print shop with the
// print items on its menu, a scrap dealer with a rate card, and two approved riders. Running it again
// adds only what is missing.
func demoMoreSupply(ctx context.Context, tx pgx.Tx, cityID int64, lat, lng float64) error {
	if err := store(ctx, tx, demoPrintOwnerID, "+916000000003", false, demoPrintPartnerID, demoPrintStoreID, "HyperLocall Demo Print and Copy",
		"Shop 4, Palasia, Indore", lat-0.002, lng+0.001, cityID, "23", 8000); err != nil {
		return err
	}
	for i, price := range demoPrintPrices {
		pid := fmt.Sprintf("5eed0000-0000-4000-8000-0000000000%02x", printProductStart+i)
		oid := fmt.Sprintf("5eed0000-0000-4000-8000-0000000007%02x", i)
		if _, err := tx.Exec(ctx, `INSERT INTO offers (id, store_id, product_id, price_paise, mrp_paise) VALUES ($1, $2, $3, $4, $4)
			ON CONFLICT (id) DO NOTHING`, oid, demoPrintStoreID, pid, price); err != nil {
			return fmt.Errorf("print offer: %w", err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO stock (offer_id, on_hand) VALUES ($1, 100000) ON CONFLICT (offer_id) DO NOTHING`, oid); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO store_services (store_id, service_key, item_count)
		SELECT o.store_id, c.service_key, count(*) FROM offers o JOIN products p ON p.id = o.product_id JOIN categories c ON c.id = p.category_id
		WHERE o.store_id = $1 AND o.is_active GROUP BY o.store_id, c.service_key
		ON CONFLICT (store_id, service_key) DO UPDATE SET item_count = EXCLUDED.item_count`, demoPrintStoreID); err != nil {
		return err
	}

	if err := store(ctx, tx, demoScrapOwnerID, "+916000000004", false, demoScrapPartnerID, demoScrapStoreID, "HyperLocall Demo Scrap Dealer",
		"Shed 2, Sanwer Road, Indore", lat+0.003, lng-0.002, cityID, "23", 12000); err != nil {
		return err
	}
	for _, r := range demoScrapRates {
		if _, err := tx.Exec(ctx, `INSERT INTO scrap_rates (store_id, material, name, unit, rate_paise) VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (store_id, material) DO NOTHING`, demoScrapStoreID, r.material, r.name, r.unit, r.rate); err != nil {
			return fmt.Errorf("scrap rate %s: %w", r.material, err)
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO store_services (store_id, service_key, item_count) VALUES ($1, 'scrap', $2)
		ON CONFLICT (store_id, service_key) DO UPDATE SET item_count = EXCLUDED.item_count`, demoScrapStoreID, len(demoScrapRates)); err != nil {
		return err
	}

	for _, r := range demoRiders {
		if _, err := tx.Exec(ctx, `INSERT INTO users (id, phone, name) VALUES ($1, $2, $3) ON CONFLICT (id) DO NOTHING`, r.id, r.phone, r.name); err != nil {
			return fmt.Errorf("rider %s: %w", r.name, err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO pilots (user_id, name, vehicle_class, onboarding, city_id, training_done_at, reviewed_by, reviewed_at)
			VALUES ($1, $2, $3, 'approved', $4, now(), 'seed', now()) ON CONFLICT (user_id) DO NOTHING`, r.id, r.name, r.vehicle, cityID); err != nil {
			return fmt.Errorf("rider %s: %w", r.name, err)
		}
	}
	return nil
}

type demoProduct struct {
	Name, Unit, Category, Emoji, Colour, Brand string
	Price, MRP                                 int64
	Sold                                       int
	Tags                                       []string
}

type demoData struct {
	Brands   []string
	Tags     []struct{ Slug, Label, Kind string }
	Products []demoProduct
	Services []struct {
		Name, Category     string
		Price              int64
		Minutes, Guarantee int
	}
	Banners []struct {
		Key, Scope, Service, Headline, Sub, CTA, Target, Ref string
	}
	// Subcategories are added under a main category (Parent is its key) with the picture
	// demo/categories/<Picture>.jpg.
	Subcategories []struct{ Key, Parent, Name, Picture string }
	// CategoryPictures gives existing categories (by key) a picture from demo/categories.
	CategoryPictures map[string]string `json:"category_pictures"`
	Coupons          []struct {
		Code, Title, Kind string
		ValuePaise        int64 `json:"value_paise"`
		ValueBP           int   `json:"value_bp"`
		Max               int64
		MinCart           int64 `json:"min_cart"`
		NewOnly           bool  `json:"new_only"`
	}
}

// demoPack is a sibling pack size or clothing size of a demo product (same picture, its own price).
type demoPack struct {
	Variant    map[string]string
	Unit       string
	Price, MRP int64
}

// demoDetail is what a demo product's page shows beyond its card: the spec template and values,
// a description, its own size or pack (variant) and its siblings, so the product page's pack
// sizes, comparison table, highlights, specifications and nutrition have something to show.
type demoDetail struct {
	Template    string
	Specs       map[string]string
	Description string
	Variant     map[string]string
	Packs       []demoPack
}

var demoDetails = map[string]demoDetail{
	"Cotton Kurta": {Template: "fashion", Variant: map[string]string{"size": "M"},
		Description: "A breathable straight-cut kurta in soft cotton, for everyday wear and small celebrations.",
		Specs: map[string]string{"gender": "Men", "type": "Kurta", "size": "M", "colour": "Lime green", "material": "100% cotton", "fit": "Regular",
			"occasion": "Daily wear", "wash_care": "Machine wash cold, dry in shade.", "country_of_origin": "India"},
		Packs: []demoPack{{Variant: map[string]string{"size": "S"}}, {Variant: map[string]string{"size": "L"}}, {Variant: map[string]string{"size": "XL"}}}},
	"Denim Jeans": {Template: "fashion", Variant: map[string]string{"size": "32"},
		Specs: map[string]string{"gender": "Men", "type": "Jeans", "size": "32", "colour": "Mid blue", "material": "98% cotton, 2% elastane", "fit": "Slim",
			"occasion": "Casual", "wash_care": "Wash inside out.", "country_of_origin": "India"},
		Packs: []demoPack{{Variant: map[string]string{"size": "30"}}, {Variant: map[string]string{"size": "34"}}, {Variant: map[string]string{"size": "36"}}}},
	"Running Shoes": {Template: "fashion", Variant: map[string]string{"size": "UK 8"},
		Specs: map[string]string{"gender": "Unisex", "type": "Running shoes", "size": "UK 8", "colour": "Grey and orange", "material": "Mesh upper, EVA sole",
			"fit": "Regular", "occasion": "Sports", "country_of_origin": "India"},
		Packs: []demoPack{{Variant: map[string]string{"size": "UK 7"}}, {Variant: map[string]string{"size": "UK 9"}}, {Variant: map[string]string{"size": "UK 10"}}}},
	"Smart Watch Lite": {Template: "electronics_basic",
		Description: "Heart rate, steps and sleep on a bright 1.4-inch screen; calls and alerts from your phone.",
		Specs: map[string]string{"model": "HL Watch Lite", "colour": "Midnight black", "connectivity": "Bluetooth 5.3", "battery_mah": "300",
			"warranty_months": "12", "in_the_box": "Watch, magnetic charger, guide", "country_of_origin": "India"}},
	"Wireless Earbuds": {Template: "electronics_basic",
		Specs: map[string]string{"model": "HL Buds", "colour": "White", "connectivity": "Bluetooth 5.3", "battery_mah": "400", "warranty_months": "12",
			"in_the_box": "Earbuds, case, USB-C cable", "country_of_origin": "India"}},
	"Detergent Powder": {Variant: map[string]string{"pack": "1 kg"},
		Packs: []demoPack{
			{Variant: map[string]string{"pack": "500 g"}, Unit: "500 g", Price: 6_500, MRP: 7_500},
			{Variant: map[string]string{"pack": "2 kg"}, Unit: "2 kg", Price: 23_000, MRP: 27_000},
			{Variant: map[string]string{"pack": "4 kg"}, Unit: "4 kg", Price: 42_000, MRP: 52_000}}},
	"Masala Tea": {Template: "packaged_food", Variant: map[string]string{"pack": "250 g"},
		Description: "Assam tea leaves with cardamom, ginger and cloves. Brew strong with milk.",
		Specs: map[string]string{"diet": "Veg", "shelf_life": "12 months", "ingredients": "Black tea (94%), cardamom, ginger, cloves, black pepper.",
			"storage": "Keep airtight, away from moisture.", "energy_kcal": "312", "protein_g": "19.6", "carbs_g": "57", "sugar_g": "0", "fat_g": "0.7",
			"country_of_origin": "India"},
		Packs: []demoPack{
			{Variant: map[string]string{"pack": "100 g"}, Unit: "100 g", Price: 6_000, MRP: 6_500},
			{Variant: map[string]string{"pack": "500 g"}, Unit: "500 g", Price: 26_000, MRP: 30_000},
			{Variant: map[string]string{"pack": "1 kg"}, Unit: "1 kg", Price: 48_000, MRP: 58_000}}},
	"Instant Noodles": {Template: "packaged_food",
		Specs: map[string]string{"diet": "Veg", "shelf_life": "9 months", "ingredients": "Wheat flour, palm oil, salt, spices and condiments.",
			"energy_kcal": "427", "protein_g": "8.9", "carbs_g": "61", "sugar_g": "1.8", "fat_g": "16", "country_of_origin": "India"}},
}

// demoDetailIDs is the fixed id of pack j of demo product i (and its offer).
func demoDetailIDs(i, j int) (product, offer string) {
	return fmt.Sprintf("5eed0000-0000-4000-8000-00000000%04x", 0x1000+i*8+j), fmt.Sprintf("5eed0000-0000-4000-8000-00000000%04x", 0x3000+i*8+j)
}

// demoDetailsFor gives demo product i its details and makes its pack siblings with their offers.
func demoDetailsFor(ctx context.Context, tx pgx.Tx, i int, p demoProduct, pid string) error {
	d, ok := demoDetails[p.Name]
	if !ok {
		return nil
	}
	specs, _ := json.Marshal(d.Specs)
	variant, _ := json.Marshal(d.Variant)
	group := ""
	if len(d.Packs) > 0 {
		group = "demo-" + slugOf(p.Name)
	}
	set := `UPDATE products SET spec_template = $2, specs = $3::jsonb, description = $4, variant = $5::jsonb, style_group = $6 WHERE id = $1`
	if _, err := tx.Exec(ctx, set, pid, d.Template, string(specs), d.Description, string(variant), group); err != nil {
		return err
	}
	for j, pk := range d.Packs {
		vid, void := demoDetailIDs(i, j)
		unit, price, mrp := p.Unit, p.Price, p.MRP
		if pk.Unit != "" {
			unit, price, mrp = pk.Unit, pk.Price, pk.MRP
		}
		if err := product(ctx, tx, vid, p.Name, unit, p.Category); err != nil {
			return err
		}
		vs := map[string]string{}
		for k, v := range d.Specs {
			vs[k] = v
		}
		for k, v := range pk.Variant {
			if _, has := vs[k]; has {
				vs[k] = v
			}
		}
		vspecs, _ := json.Marshal(vs)
		vvar, _ := json.Marshal(pk.Variant)
		if _, err := tx.Exec(ctx, set, vid, d.Template, string(vspecs), d.Description, string(vvar), group); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE products v SET brand_id = m.brand_id FROM products m WHERE v.id = $1 AND m.id = $2 AND v.brand_id IS NULL`, vid, pid); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO offers (id, store_id, product_id, price_paise, mrp_paise) VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (id) DO NOTHING`, void, demoStoreID, vid, price, mrp); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO stock (offer_id, on_hand) VALUES ($1, 25) ON CONFLICT (offer_id) DO NOTHING`, void); err != nil {
			return err
		}
	}
	return nil
}

// SaveImage stores one picture through the media pipeline and returns its media id.
type SaveImage func(ctx context.Context, raw []byte, purpose string) (string, error)

var demoSlug = regexp.MustCompile(`[^a-z0-9]+`)

func slugOf(s string) string {
	return strings.Trim(demoSlug.ReplaceAllString(strings.ToLower(s), "-"), "-")
}

// DemoProductID is the fixed id of demo product i (its offer id ends in 3xx).
func demoIDs(i int) (product, offer string) {
	return fmt.Sprintf("5eed0000-0000-4000-8000-000000000%03x", 0x200+i), fmt.Sprintf("5eed0000-0000-4000-8000-000000000%03x", 0x400+i)
}

// RunDemo adds the demo data. dir holds products/<slug>.jpg and banners/<key>.jpg.
func RunDemo(ctx context.Context, pool *pgxpool.Pool, dir string, save SaveImage) (string, error) {
	var d demoData
	if err := json.Unmarshal(demoJSON, &d); err != nil {
		return "", err
	}
	exec := func(sql string, args ...any) error {
		_, err := pool.Exec(ctx, sql, args...)
		return err
	}
	var cityID int64
	if err := pool.QueryRow(ctx, `SELECT city_id FROM stores WHERE id = $1`, demoStoreID).Scan(&cityID); err != nil {
		return "", fmt.Errorf("run go run ./cmd/seed first (demo store missing): %w", err)
	}
	for _, b := range d.Brands {
		if err := exec(`INSERT INTO brands (name, is_verified) SELECT $1, TRUE WHERE NOT EXISTS (SELECT 1 FROM brands WHERE name = $1)`, b); err != nil {
			return "", err
		}
	}
	for _, t := range d.Tags {
		if err := exec(`INSERT INTO tags (slug, label_en, kind, created_by) VALUES ($1, $2, $3, 'seed') ON CONFLICT (slug) DO NOTHING`, t.Slug, t.Label, t.Kind); err != nil {
			return "", err
		}
	}

	// Products, the demo store's offers (with an MRP above the price) and stock.
	pics := 0
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		// Sub-categories first (products are filed under them). Each takes its main category's
		// set-up (sales mode, returns, payment options).
		for i, sc := range d.Subcategories {
			if _, err := tx.Exec(ctx, `INSERT INTO categories (service_key, parent_id, key, name_en, sort_order)
				SELECT p.service_key, p.id, $1, $2, $3 FROM categories p WHERE p.key = $4 ON CONFLICT (key) DO NOTHING`, sc.Key, sc.Name, i+1, sc.Parent); err != nil {
				return fmt.Errorf("sub-category %s: %w", sc.Key, err)
			}
			if _, err := tx.Exec(ctx, `INSERT INTO category_config
				SELECT r.* FROM category_config g,
				  jsonb_populate_record(NULL::category_config, to_jsonb(g) || jsonb_build_object('category_id', (SELECT id FROM categories WHERE key = $1))) r
				WHERE g.category_id = (SELECT id FROM categories WHERE key = $2)
				ON CONFLICT (category_id) DO NOTHING`, sc.Key, sc.Parent); err != nil {
				return fmt.Errorf("sub-category %s set-up: %w", sc.Key, err)
			}
		}
		for i, p := range d.Products {
			pid, oid := demoIDs(i)
			if err := product(ctx, tx, pid, p.Name, p.Unit, p.Category); err != nil {
				return fmt.Errorf("%s: %w", p.Name, err)
			}
			// A product seeded before its sub-category existed moves into it.
			if _, err := tx.Exec(ctx, `UPDATE products SET category_id = c.id FROM categories c
				WHERE products.id = $1 AND c.key = $2 AND products.category_id <> c.id`, pid, p.Category); err != nil {
				return err
			}
			stock := 40
			if p.Sold%7 == 6 || p.Name == "Smart Watch Lite" || p.Name == "Teddy Bear" {
				stock = 3 // "Only 3 left"
			}
			if _, err := tx.Exec(ctx, `INSERT INTO offers (id, store_id, product_id, price_paise, mrp_paise) VALUES ($1, $2, $3, $4, $5)
				ON CONFLICT (id) DO NOTHING`, oid, demoStoreID, pid, p.Price, p.MRP); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO stock (offer_id, on_hand) VALUES ($1, $2) ON CONFLICT (offer_id) DO NOTHING`, oid, stock); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE products SET brand_id = (SELECT id FROM brands WHERE name = $2 LIMIT 1) WHERE id = $1 AND brand_id IS NULL`, pid, p.Brand); err != nil {
				return err
			}
			if err := demoDetailsFor(ctx, tx, i, p, pid); err != nil {
				return fmt.Errorf("%s details: %w", p.Name, err)
			}
			for _, t := range p.Tags {
				if _, err := tx.Exec(ctx, `INSERT INTO product_tags (product_id, tag_slug, added_by) SELECT $1, $2, 'seed'
					WHERE NOT EXISTS (SELECT 1 FROM product_tags WHERE product_id = $1 AND tag_slug = $2)`, pid, t); err != nil {
					return err
				}
			}
		}
		// The demo store sells in every product vertical it now has items in.
		if _, err := tx.Exec(ctx, `INSERT INTO store_services (store_id, service_key, item_count)
			SELECT o.store_id, c.service_key, count(*) FROM offers o JOIN products p ON p.id = o.product_id JOIN categories c ON c.id = p.category_id
			WHERE o.store_id = $1 AND o.is_active GROUP BY o.store_id, c.service_key
			ON CONFLICT (store_id, service_key) DO UPDATE SET item_count = EXCLUDED.item_count`, demoStoreID); err != nil {
			return err
		}

		// The home-services business and its bookable services.
		var lat, lng float64
		if err := tx.QueryRow(ctx, `SELECT ST_Y(location::geometry), ST_X(location::geometry) FROM stores WHERE id = $1`, demoStoreID).Scan(&lat, &lng); err != nil {
			return err
		}
		if err := store(ctx, tx, demoSvcOwnerID, "+916000000002", false, demoSvcPartnerID, demoSvcStoreID, "HyperLocall Demo Home Services",
			"Shop 9, Vijay Nagar, Indore", lat+0.002, lng+0.002, cityID, "23", 15000); err != nil {
			return err
		}
		for i, s := range d.Services {
			id := fmt.Sprintf("5eed0000-0000-4000-8000-000000000%03x", 0x600+i)
			if _, err := tx.Exec(ctx, `INSERT INTO service_items (id, store_id, category_id, name, description, price_paise, duration_minutes,
				guarantee_days, sac, at_home, at_store, is_active)
				SELECT $1, $2, c.id, $3, '', $4, $5, $6, '9997', TRUE, FALSE, TRUE FROM categories c WHERE c.key = $7
				ON CONFLICT (id) DO NOTHING`, id, demoSvcStoreID, s.Name, s.Price, s.Minutes, s.Guarantee, s.Category); err != nil {
				return fmt.Errorf("%s: %w", s.Name, err)
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO store_services (store_id, service_key, item_count)
			SELECT i.store_id, c.service_key, count(*) FROM service_items i JOIN categories c ON c.id = i.category_id
			WHERE i.store_id = $1 AND i.is_active GROUP BY i.store_id, c.service_key
			ON CONFLICT (store_id, service_key) DO UPDATE SET item_count = EXCLUDED.item_count`, demoSvcStoreID); err != nil {
			return err
		}
		return demoMoreSupply(ctx, tx, cityID, lat, lng)
	})
	if err != nil {
		return "", err
	}

	// Pictures for demo products that have none.
	for i, p := range d.Products {
		pid, _ := demoIDs(i)
		var has bool
		if err := pool.QueryRow(ctx, `SELECT cardinality(image_ids) > 0 FROM products WHERE id = $1`, pid).Scan(&has); err != nil || has {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, "products", slugOf(p.Name)+".jpg"))
		if errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return "", err
		}
		id, err := save(ctx, raw, "product")
		if err != nil {
			return "", fmt.Errorf("picture %s: %w", p.Name, err)
		}
		if err := exec(`UPDATE products SET image_ids = ARRAY[$2::text], updated_at = now() WHERE id = $1`, pid, id); err != nil {
			return "", err
		}
		pics++
	}
	// Category pictures (the admin can change them later in the console).
	catPics := map[string]string{}
	for _, sc := range d.Subcategories {
		catPics[sc.Key] = sc.Picture
	}
	for k, v := range d.CategoryPictures {
		catPics[k] = v
	}
	saved := map[string]string{}
	for key, pic := range catPics {
		var has bool
		if err := pool.QueryRow(ctx, `SELECT image_id IS NOT NULL FROM categories WHERE key = $1`, key).Scan(&has); err != nil {
			if db.IsNoRows(err) {
				continue
			}
			return "", err
		}
		if has {
			continue
		}
		mid, ok := saved[pic]
		if !ok {
			raw, err := os.ReadFile(filepath.Join(dir, "categories", pic+".jpg"))
			if err != nil {
				return "", err
			}
			if mid, err = save(ctx, raw, "category"); err != nil {
				return "", fmt.Errorf("category picture %s: %w", pic, err)
			}
			saved[pic] = mid
		}
		if err := exec(`UPDATE categories SET image_id = $2::uuid WHERE key = $1`, key, mid); err != nil {
			return "", err
		}
	}

	// Pack and size siblings show their main product's picture.
	if err := exec(`UPDATE products v SET image_ids = m.image_ids FROM products m
		WHERE v.style_group LIKE 'demo-%' AND v.style_group = m.style_group AND v.id <> m.id
		  AND cardinality(v.image_ids) = 0 AND cardinality(m.image_ids) > 0`); err != nil {
		return "", err
	}

	// Banners for Home and each vertical: each picture becomes a slide of a hero carousel at the top
	// of that Studio page (published as a new version, so it shows at once). A page that already has
	// a carousel is left alone.
	slides := map[string][]map[string]any{}
	var order []string
	for _, b := range d.Banners {
		slug := "home"
		if b.Scope == "service" {
			slug = "v/" + b.Service
		}
		var has bool
		if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM studio_docs d, jsonb_array_elements(d.blocks) blk
			WHERE d.tenant_scope = 'GLOBAL' AND d.slug = $1 AND blk ->> 'type' = 'hero_carousel')`, slug).Scan(&has); err != nil {
			return "", err
		}
		if has {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, "banners", b.Key+".jpg"))
		if err != nil {
			return "", err
		}
		mid, err := save(ctx, raw, "hero")
		if err != nil {
			return "", fmt.Errorf("banner %s: %w", b.Key, err)
		}
		action := map[string]any{"type": "open_tag", "target": b.Ref}
		if b.Target == "category" {
			var cat int64
			if err := pool.QueryRow(ctx, `SELECT id FROM categories WHERE key = $1`, b.Ref).Scan(&cat); err != nil {
				return "", fmt.Errorf("banner %s: %w", b.Key, err)
			}
			action = map[string]any{"type": "open_category", "target": strconv.FormatInt(cat, 10)}
		}
		if _, ok := slides[slug]; !ok {
			order = append(order, slug)
		}
		slides[slug] = append(slides[slug], map[string]any{"media_id": mid, "title": b.Headline, "subtitle": b.Sub, "cta": b.CTA,
			"action": action})
	}
	banners := 0
	if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		for _, slug := range order {
			ok, err := studio.SeedHeroSlides(ctx, tx, slug, slides[slug])
			if err != nil {
				return fmt.Errorf("banners for %s: %w", slug, err)
			}
			if ok {
				banners += len(slides[slug])
			}
		}
		return nil
	}); err != nil {
		return "", err
	}

	for _, c := range d.Coupons {
		if err := exec(`INSERT INTO coupons (code, title, kind, value_bp, value_paise, max_discount_paise, min_cart_paise, starts_at, ends_at,
			per_user_limit, new_customers_only, created_by, is_listed) VALUES ($1, $2, $3, $4, $5, $6, $7, now() - interval '1 day', now() + interval '90 days', 3, $8, 'seed', TRUE)
			ON CONFLICT (code) DO UPDATE SET is_listed = TRUE`, c.Code, c.Title, c.Kind, c.ValueBP, c.ValuePaise, c.Max, c.MinCart, c.NewOnly); err != nil {
			return "", fmt.Errorf("coupon %s: %w", c.Code, err)
		}
	}
	if err := exec(`INSERT INTO listing_dirty (offer_id) SELECT id FROM offers WHERE store_id = $1 ON CONFLICT DO NOTHING`, demoStoreID); err != nil {
		return "", err
	}
	return fmt.Sprintf("Demo data: %d products in %d brands, %d services, %d new pictures, %d new banners, %d coupons.",
		len(d.Products), len(d.Brands), len(d.Services), pics, banners, len(d.Coupons)), nil
}

// DemoSales gives demo products sales in the last 14 days and star ratings, after the listing facts
// are worked out (best sellers and trending lists sort by them). A nightly refresh recounts real sales.
func DemoSales(ctx context.Context, pool *pgxpool.Pool) error {
	var d demoData
	if err := json.Unmarshal(demoJSON, &d); err != nil {
		return err
	}
	for i, p := range d.Products {
		pid, _ := demoIDs(i)
		stars := 380 + (p.Sold*7)%110
		if _, err := pool.Exec(ctx, `UPDATE listing_facts SET sold_14d = $2, rating_x100 = $3, rating_count = $4 WHERE product_id = $1`,
			pid, p.Sold, stars, p.Sold*13+20); err != nil {
			return err
		}
	}
	return nil
}
