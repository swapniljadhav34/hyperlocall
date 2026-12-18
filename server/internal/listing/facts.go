package listing

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/db"
	"hyperlocall/internal/promo"
	"hyperlocall/internal/settings"
)

// Job kinds run by package jobs.
const (
	// JobRefresh works out the facts of offers marked dirty (every few seconds).
	JobRefresh = "listing.refresh_facts"
	// JobTick re-marks offers whose promotion ended or started (every minute).
	JobTick = "listing.tick"
	// JobNightly re-marks every offer, so sales counts and ratings move (daily).
	JobNightly = "listing.nightly"
)

// batchSize is how many offers one refresh round takes.
const batchSize = 500

// maxRounds bounds one refresh run, so a huge backlog is worked through over several runs.
const maxRounds = 20

// lowStockAt is the free stock at and below which lists show the real count ("Only 3 left"), the
// same level the product page uses.
const lowStockAt = 5

// Refresher keeps listing_facts up to date.
type Refresher struct {
	Pool     *pgxpool.Pool
	Settings *settings.Store
	// Changed is told which stores' offers changed (to drop cached pages); nil = nothing.
	Changed func(ctx context.Context, storeIDs []string)
}

// Refresh works out the facts of dirty offers, batch by batch, and returns how many it did.
func (r *Refresher) Refresh(ctx context.Context) (int, error) {
	total := 0
	for range maxRounds {
		n, stores, err := r.round(ctx)
		if err != nil {
			return total, err
		}
		total += n
		if len(stores) > 0 && r.Changed != nil {
			r.Changed(ctx, stores)
		}
		if n < batchSize {
			break
		}
	}
	return total, nil
}

// fact is one offer's row of facts.
type fact struct {
	offerID, productID, storeID string
	categoryID                  int64
	brandID                     *int64
	serviceKey                  string
	effective, mrp              int64
	discountBP                  int
	promotionID                 *string
	promoEnds                   *time.Time
	inStock                     bool
	free                        int
	listed                      time.Time
	backInStock                 *time.Time
	nearExpiry                  bool
	sold14d, ratingX100         int
	// ratingCount is how many visible reviews make the average.
	ratingCount int
}

// round claims one batch of dirty offers and rewrites their facts in one transaction. Claiming is a
// delete: an offer changed again meanwhile marks itself dirty again after this commits.
func (r *Refresher) round(ctx context.Context) (int, []string, error) {
	var n int
	var stores []string
	err := db.WithTx(ctx, r.Pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `DELETE FROM listing_dirty WHERE offer_id IN (
			SELECT offer_id FROM listing_dirty ORDER BY marked_at LIMIT $1 FOR UPDATE SKIP LOCKED) RETURNING offer_id::text`, batchSize)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil || len(ids) == 0 {
			return err
		}
		n = len(ids)
		facts, gone, err := r.work(ctx, tx, ids)
		if err != nil {
			return err
		}
		if len(gone) > 0 {
			if _, err := tx.Exec(ctx, `DELETE FROM listing_facts WHERE offer_id::text = ANY($1)`, gone); err != nil {
				return err
			}
		}
		seen := map[string]bool{}
		b := &pgx.Batch{}
		for _, f := range facts {
			if !seen[f.storeID] {
				seen[f.storeID] = true
				stores = append(stores, f.storeID)
			}
			b.Queue(`INSERT INTO listing_facts (offer_id, product_id, store_id, category_id, brand_id, service_key, effective_price_paise,
				mrp_paise, discount_bp, best_promotion_id, promo_ends_at, in_stock, free_units, low_stock_at, first_listed_at, back_in_stock_at,
				near_expiry, sold_14d, rating_x100, rating_count, updated_at)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, now())
				ON CONFLICT (offer_id) DO UPDATE SET product_id = EXCLUDED.product_id, store_id = EXCLUDED.store_id,
				category_id = EXCLUDED.category_id, brand_id = EXCLUDED.brand_id, service_key = EXCLUDED.service_key,
				effective_price_paise = EXCLUDED.effective_price_paise, mrp_paise = EXCLUDED.mrp_paise, discount_bp = EXCLUDED.discount_bp,
				best_promotion_id = EXCLUDED.best_promotion_id, promo_ends_at = EXCLUDED.promo_ends_at, in_stock = EXCLUDED.in_stock,
				free_units = EXCLUDED.free_units, low_stock_at = EXCLUDED.low_stock_at, back_in_stock_at = EXCLUDED.back_in_stock_at,
				near_expiry = EXCLUDED.near_expiry, sold_14d = EXCLUDED.sold_14d, rating_x100 = EXCLUDED.rating_x100, rating_count = EXCLUDED.rating_count, updated_at = now()`,
				f.offerID, f.productID, f.storeID, f.categoryID, f.brandID, f.serviceKey, f.effective, f.mrp, f.discountBP, f.promotionID,
				f.promoEnds, f.inStock, f.free, lowStockAt, f.listed, f.backInStock, f.nearExpiry, f.sold14d, f.ratingX100, f.ratingCount)
		}
		if b.Len() == 0 {
			return nil
		}
		return tx.SendBatch(ctx, b).Close()
	})
	return n, stores, err
}

// work prices each offer with the promotions everyone gets (audience "all"; a customer's own
// audiences are applied in the basket) and reads its stock, sales and rating. Offers no longer
// on sale come back in gone.
func (r *Refresher) work(ctx context.Context, q db.Querier, ids []string) ([]fact, []string, error) {
	rows, err := q.Query(ctx, `SELECT o.id::text, o.is_active AND p.status = 'approved', o.created_at, coalesce(sk.on_hand - sk.held, 0),
		coalesce((SELECT sum(oi.qty) FROM order_items oi JOIN orders od ON od.id = oi.order_id
			WHERE oi.offer_id = o.id AND oi.status <> 'removed' AND od.created_at > now() - interval '14 days'
			AND od.status NOT IN ('cancelled','payment_pending')), 0)::int,
		coalesce((SELECT round(avg(rv.rating) * 100) FROM reviews rv
			WHERE rv.target_type = 'product' AND rv.target_id = p.id::text AND rv.status = 'visible'), 0)::int,
		(SELECT count(*) FROM reviews rv WHERE rv.target_type = 'product' AND rv.target_id = p.id::text AND rv.status = 'visible')::int,
		f.in_stock, f.back_in_stock_at
		FROM offers o JOIN products p ON p.id = o.product_id LEFT JOIN stock sk ON sk.offer_id = o.id
		LEFT JOIN listing_facts f ON f.offer_id = o.id
		WHERE o.id::text = ANY($1)`, ids)
	if err != nil {
		return nil, nil, err
	}
	type extra struct {
		onSale      bool
		listed      time.Time
		free        int
		sold, stars int
		reviews     int
		wasInStock  *bool
		backInStock *time.Time
	}
	extras := map[string]extra{}
	for rows.Next() {
		var id string
		var e extra
		if err := rows.Scan(&id, &e.onSale, &e.listed, &e.free, &e.sold, &e.stars, &e.reviews, &e.wasInStock, &e.backInStock); err != nil {
			rows.Close()
			return nil, nil, err
		}
		extras[id] = e
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	targets, err := promo.LoadTargets(ctx, q, ids)
	if err != nil {
		return nil, nil, err
	}
	live, err := promo.Live(ctx, q)
	if err != nil {
		return nil, nil, err
	}
	lim := promo.LimitsFrom(r.Settings)
	clearanceDays := int(r.Settings.Int(promo.SettingClearanceExpiryDays))
	now := time.Now()
	var out []fact
	var gone []string
	for _, id := range ids {
		e, ok := extras[id]
		t, ok2 := targets[id]
		if !ok || !ok2 || !e.onSale {
			gone = append(gone, id)
			continue
		}
		priced := promo.Best(live, t, 1, []string{promo.AudienceAll}, now, lim)
		f := fact{offerID: id, productID: t.ProductID, storeID: t.StoreID, categoryID: t.CategoryID, brandID: t.BrandID,
			serviceKey: t.ServiceKey, effective: priced.EffectivePaise, mrp: t.MRPPaise,
			discountBP: promo.DiscountBP(t.MRPPaise, priced.EffectivePaise), inStock: e.free > 0, free: max(e.free, 0),
			listed: e.listed, backInStock: e.backInStock, sold14d: e.sold, ratingX100: e.stars, ratingCount: e.reviews,
			nearExpiry: t.ExpiresInDays != nil && *t.ExpiresInDays <= clearanceDays}
		if best := priced.Best(); best != nil {
			pid := best.PromotionID
			f.promotionID = &pid
			ends := best.EndsAt
			f.promoEnds = &ends
		}
		// Back in stock: it was out and now has stock again (kept while it stays in stock).
		switch {
		case !f.inStock:
			f.backInStock = nil
		case e.wasInStock != nil && !*e.wasInStock:
			f.backInStock = &now
		}
		out = append(out, f)
	}
	return out, gone, nil
}

// Tick re-marks offers whose best promotion has ended and the offers of promotions that started
// since the last tick (a promotion approved ahead of its start date).
func (r *Refresher) Tick(ctx context.Context) error {
	if _, err := r.Pool.Exec(ctx, `INSERT INTO listing_dirty (offer_id)
		SELECT offer_id FROM listing_facts WHERE promo_ends_at <= now() ON CONFLICT (offer_id) DO NOTHING`); err != nil {
		return err
	}
	return db.WithTx(ctx, r.Pool, func(tx pgx.Tx) error {
		var since time.Time
		err := tx.QueryRow(ctx, `SELECT at FROM merch_state WHERE key = 'listing.promo_starts' FOR UPDATE`).Scan(&since)
		if db.IsNoRows(err) {
			since = time.Now().Add(-time.Hour)
		} else if err != nil {
			return err
		}
		now := time.Now()
		rows, err := tx.Query(ctx, `SELECT id::text FROM promotions WHERE status = 'approved' AND starts_at > $1 AND starts_at <= $2`, since, now)
		if err != nil {
			return err
		}
		started, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for _, id := range started {
			if err := promo.MarkStale(ctx, tx, id); err != nil {
				return err
			}
		}
		if len(started) > 0 {
			promo.Invalidate()
		}
		_, err = tx.Exec(ctx, `INSERT INTO merch_state (key, at) VALUES ('listing.promo_starts', $1)
			ON CONFLICT (key) DO UPDATE SET at = EXCLUDED.at`, now)
		return err
	})
}

// Nightly re-marks every offer on sale (sales counts and ratings change without an offer changing)
// and drops facts of offers no longer on sale.
func (r *Refresher) Nightly(ctx context.Context) error {
	if _, err := r.Pool.Exec(ctx, `INSERT INTO listing_dirty (offer_id) SELECT id FROM offers WHERE is_active
		ON CONFLICT (offer_id) DO NOTHING`); err != nil {
		return err
	}
	_, err := r.Pool.Exec(ctx, `DELETE FROM listing_facts f USING offers o WHERE o.id = f.offer_id AND NOT o.is_active`)
	return err
}
