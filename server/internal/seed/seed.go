// Package seed fills an empty database with what staging (and a first look) needs (MASTER_PROMPT
// 5.19 step 14): Indore with one delivery zone, a demo kirana store with a few products, and the hidden
// synthetic test customer and store that Sentinel's order journey uses. Running it again changes
// nothing (fixed ids, "insert if missing"). The first owner admin comes from ADMIN_BOOTSTRAP_EMAIL.
//
// All names and products are made up; no real brand names (CLAUDE.md section 3).
package seed

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/db"
	"hyperlocall/internal/mascot"
	"hyperlocall/internal/studio"
)

// Fixed ids, so a second run finds what the first one made.
const (
	demoOwnerID      = "5eed0000-0000-4000-8000-000000000001"
	demoPartnerID    = "5eed0000-0000-4000-8000-000000000002"
	demoStoreID      = "5eed0000-0000-4000-8000-000000000003"
	synthUserID      = "5eed0000-0000-4000-8000-0000000000a1"
	synthOwnerID     = "5eed0000-0000-4000-8000-0000000000a2"
	synthPartnerID   = "5eed0000-0000-4000-8000-0000000000a3"
	synthStoreID     = "5eed0000-0000-4000-8000-0000000000a4"
	synthAddressID   = "5eed0000-0000-4000-8000-0000000000a5"
	synthProductID   = "5eed0000-0000-4000-8000-0000000000a6"
	synthOfferID     = "5eed0000-0000-4000-8000-0000000000a7"
	demoProductStart = 0x10 // demo product and offer ids end in 10, 11, 12 ...
)

// Where things are. The synthetic store stands in the Arabian Sea, west of the coast: no real
// customer's address is ever within its delivery radius.
const (
	indoreLat, indoreLng = 22.7196, 75.8577
	synthLat, synthLng   = 18.3000, 72.4000
)

// demoProducts are the demo store's items: name, unit, category key, price in paise.
var demoProducts = []struct {
	name, unit, category string
	pricePaise           int64
}{
	{"Basmati Rice", "1 kg", "groceries", 12_000},
	{"Toor Dal", "1 kg", "groceries", 16_500},
	{"Sunflower Oil", "1 litre", "groceries", 15_000},
	{"Whole Wheat Atta", "5 kg", "groceries", 26_000},
	{"Jaggery Powder", "500 g", "groceries", 9_900},
}

// printProducts are catalogue items any print shop can add to its menu (the shop sets its own
// price): name, unit, category key. A print line's quantity is pages × copies.
var printProducts = []struct{ name, unit, category string }{
	{"Black and White Print, A4", "1 page", "print_documents"},
	{"Colour Print, A4", "1 page", "print_documents"},
	{"Photo Print, 4x6", "1 print", "print_photos"},
}

// printProductStart: print product ids end in 20, 21, 22 ...
const printProductStart = 0x20

// Run seeds the database inside one transaction and reports what it did.
func Run(ctx context.Context, pool *pgxpool.Pool) (string, error) {
	var report string
	err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		indoreID, err := city(ctx, tx, "Indore", "23", indoreLat, indoreLng, 0.12)
		if err != nil {
			return err
		}
		seaID, err := city(ctx, tx, "Hidden test area", "27", synthLat, synthLng, 0.02)
		if err != nil {
			return err
		}
		if err := store(ctx, tx, demoOwnerID, "+916000000001", false, demoPartnerID, demoStoreID, "HyperLocall Demo Kirana",
			"Shop 4, Vijay Nagar, Indore", indoreLat, indoreLng, indoreID, "23", 12000); err != nil {
			return err
		}
		for i, p := range printProducts {
			if err := product(ctx, tx, fmt.Sprintf("5eed0000-0000-4000-8000-0000000000%02x", printProductStart+i), p.name, p.unit, p.category); err != nil {
				return err
			}
		}
		for i, p := range demoProducts {
			productID := fmt.Sprintf("5eed0000-0000-4000-8000-0000000000%02x", demoProductStart+i)
			offerID := fmt.Sprintf("5eed0000-0000-4000-8000-0000000001%02x", demoProductStart+i)
			if err := item(ctx, tx, productID, offerID, demoStoreID, p.name, p.unit, p.category, p.pricePaise, 50); err != nil {
				return err
			}
		}
		// The synthetic test customer and store (never notified; left out of forecasts and reports).
		if err := store(ctx, tx, synthOwnerID, "+916000000098", true, synthPartnerID, synthStoreID, "Synthetic test store (hidden)",
			"Test point at sea (not a real place)", synthLat, synthLng, seaID, "27", 1000); err != nil {
			return err
		}
		if err := item(ctx, tx, synthProductID, synthOfferID, synthStoreID, "Synthetic test item", "1 piece", "groceries", 50_000, 100); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO users (id, phone, name, is_synthetic) VALUES ($1, '+916000000099', 'Synthetic journey', TRUE)
			ON CONFLICT (id) DO NOTHING`, synthUserID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO addresses (id, user_id, label, line1, location, plus_code, pin_confirmed, confidence, state_code, is_default)
			VALUES ($1, $2, 'Test', 'Test point at sea', ST_SetSRID(ST_MakePoint($4, $3), 4326)::geography, '7JCMWWWW+22', TRUE, 'high', '27', TRUE)
			ON CONFLICT (id) DO NOTHING`, synthAddressID, synthUserID, synthLat+0.001, synthLng+0.001); err != nil {
			return err
		}
		// Visibility counts each store's items per service, as the catalogue keeps it up to date.
		if _, err := tx.Exec(ctx, `UPDATE store_services ss SET item_count = (SELECT count(*) FROM offers o JOIN products p ON p.id = o.product_id
			JOIN categories c ON c.id = p.category_id WHERE o.store_id = ss.store_id AND o.is_active AND c.service_key = ss.service_key)
			WHERE ss.store_id IN ($1, $2)`, demoStoreID, synthStoreID); err != nil {
			return err
		}
		// Studio: the tab strip, home, a page per vertical, the hybrid slots and the demo store's pages.
		docs, err := studio.SeedDefaults(ctx, tx, demoStoreID)
		if err != nil {
			return err
		}
		// The mascot library: every bundled pose, none replaced yet.
		if _, err := mascot.Seed(ctx, tx); err != nil {
			return err
		}
		report = fmt.Sprintf("Seeded: Indore (city %d) with a demo store and %d items, %d print items in the catalogue; the hidden synthetic customer and store (city %d); %d new Studio pages.",
			indoreID, len(demoProducts), len(printProducts), seaID, docs)
		return nil
	})
	return report, err
}

// city makes a city (if missing) with one square delivery zone of half-width d degrees around a point.
func city(ctx context.Context, tx pgx.Tx, name, state string, lat, lng, d float64) (int64, error) {
	var id int64
	if _, err := tx.Exec(ctx, `INSERT INTO cities (name, state_code) VALUES ($1, $2) ON CONFLICT (name, state_code) DO NOTHING`, name, state); err != nil {
		return 0, err
	}
	if err := tx.QueryRow(ctx, `SELECT id FROM cities WHERE name = $1 AND state_code = $2`, name, state).Scan(&id); err != nil {
		return 0, err
	}
	polygon := fmt.Sprintf("POLYGON((%f %f, %f %f, %f %f, %f %f, %f %f))", lng-d, lat-d, lng+d, lat-d, lng+d, lat+d, lng-d, lat+d, lng-d, lat-d)
	_, err := tx.Exec(ctx, `INSERT INTO zones (city_id, name, area) SELECT $1, 'Central', ST_GeogFromText($2)
		WHERE NOT EXISTS (SELECT 1 FROM zones WHERE city_id = $1)`, id, "SRID=4326;"+polygon)
	return id, err
}

// store makes an owner, a business and one approved, open store that may sell, with verified
// licences for groceries. state is the store's GST state code (23 Madhya Pradesh, 27 Maharashtra).
func store(ctx context.Context, tx pgx.Tx, ownerID, phone string, synthetic bool, partnerID, storeID, name, address string,
	lat, lng float64, cityID int64, state string, radius int) error {
	steps := []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO users (id, phone, name, is_synthetic) VALUES ($1, $2, $3, $4) ON CONFLICT (id) DO NOTHING`,
			[]any{ownerID, phone, "Owner of " + name, synthetic}},
		{`INSERT INTO partners (id, kind, business_type, display_name, owner_user_id, status) VALUES ($1, 'store', 'essentials', $2, $3, 'approved')
			ON CONFLICT (id) DO NOTHING`, []any{partnerID, name, ownerID}},
		// Partner sign-up always makes the KYC row (partners/service.go); invoices join on it, so a
		// seeded store without one could never finish a delivery.
		{`INSERT INTO partner_kyc (partner_id) VALUES ($1) ON CONFLICT (partner_id) DO NOTHING`, []any{partnerID}},
		{`INSERT INTO stores (id, partner_id, name, address, location, city_id, state_code, status, is_open, upi_vpa, can_sell, sell_block_reason,
			takes_scheduled, delivery_radius_m, is_synthetic)
			VALUES ($1, $2, $3, $4, ST_SetSRID(ST_MakePoint($6, $5), 4326)::geography, $7, $10, 'approved', TRUE, 'demo.store@okaxis', TRUE, '', FALSE, $8, $9)
			ON CONFLICT (id) DO NOTHING`, []any{storeID, partnerID, name, address, lat, lng, cityID, radius, synthetic, state}},
		{`INSERT INTO store_services (store_id, service_key) VALUES ($1, 'essentials') ON CONFLICT DO NOTHING`, []any{storeID}},
		{`INSERT INTO partner_licences (partner_id, store_id, kind, number, status)
			SELECT $1, $2, k, 'DEMO-' || upper(k), 'verified' FROM unnest(ARRAY['fssai','gst_registration']) k
			WHERE NOT EXISTS (SELECT 1 FROM partner_licences WHERE partner_id = $1)`, []any{partnerID, storeID}},
	}
	if !synthetic {
		// Real stores have their owner on the staff list; the synthetic store has nobody to notify.
		steps = append(steps, struct {
			sql  string
			args []any
		}{`INSERT INTO partner_staff (partner_id, store_id, user_id, role, name)
			SELECT $1, $2, $3, 'owner', 'Owner' WHERE NOT EXISTS (SELECT 1 FROM partner_staff WHERE partner_id = $1)`, []any{partnerID, storeID, ownerID}})
	}
	for _, s := range steps {
		if _, err := tx.Exec(ctx, s.sql, s.args...); err != nil {
			return fmt.Errorf("seed store %s: %w", name, err)
		}
	}
	return nil
}

// product makes an approved catalogue product (no store sells it yet).
func product(ctx context.Context, tx pgx.Tx, productID, name, unit, category string) error {
	_, err := tx.Exec(ctx, `INSERT INTO products (id, category_id, name, unit_label, country_of_origin, status, created_by)
		SELECT $1, c.id, $2, $3, 'India', 'approved', 'seed' FROM categories c WHERE c.key = $4
		ON CONFLICT (id) DO NOTHING`, productID, name, unit, category)
	return err
}

// item makes an approved product, the store's offer for it and its stock.
func item(ctx context.Context, tx pgx.Tx, productID, offerID, storeID, name, unit, category string, price int64, stock int) error {
	if err := product(ctx, tx, productID, name, unit, category); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO offers (id, store_id, product_id, price_paise, mrp_paise) VALUES ($1, $2, $3, $4, $4)
		ON CONFLICT (id) DO NOTHING`, offerID, storeID, productID, price); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO stock (offer_id, on_hand) VALUES ($1, $2) ON CONFLICT (offer_id) DO NOTHING`, offerID, stock)
	return err
}
