// Package inventory holds each store's stock: holds at checkout (released on timeout), batches with
// expiry (first to expire is sold first), purchase orders, goods received with shortages, stock
// counts, wastage, low-stock and expiry lists, and POS sales at the counter that share stock with
// online orders (offline sales sync once, by their client id).
//
// Holds live in PostgreSQL: one conditional UPDATE reserves stock only if enough is free, so two
// customers can never both buy the last item, and nothing drifts if a cache restarts (decision T11).
package inventory

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
)

// ErrNotEnoughStock means fewer items are free than were asked for.
var ErrNotEnoughStock = httpx.Conflict("not_enough_stock", "Sorry, there is not enough stock of this item right now.")

// Line is one offer and quantity.
type Line struct {
	OfferID string
	Qty     int
}

// Hold reserves stock for a checkout or order (reference) until it expires. Either every line is
// held or none is.
func Hold(ctx context.Context, starter db.TxStarter, reference string, lines []Line, ttl time.Duration) error {
	if reference == "" || len(reference) > 100 || ttl <= 0 || ttl > 2*time.Hour {
		return errors.New("bad hold request")
	}
	return db.WithTx(ctx, starter, func(tx pgx.Tx) error {
		for _, l := range lines {
			if l.Qty <= 0 {
				return errors.New("hold quantity must be positive")
			}
			tag, err := tx.Exec(ctx, `UPDATE stock SET held = held + $2, updated_at = now() WHERE offer_id::text = $1 AND on_hand - held >= $2`, l.OfferID, l.Qty)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return ErrNotEnoughStock
			}
			if _, err := tx.Exec(ctx, `INSERT INTO stock_holds (offer_id, qty, reference, expires_at) VALUES ($1, $2, $3, now() + $4::interval)`,
				l.OfferID, l.Qty, reference, fmt.Sprintf("%d seconds", int(ttl.Seconds()))); err != nil {
				return err
			}
		}
		return nil
	})
}

// releaseWhere frees held stock for the holds matching a fixed condition.
func releaseWhere(ctx context.Context, q db.Querier, where string, args ...any) (int, error) {
	rows, err := q.Query(ctx, `UPDATE stock_holds SET status = 'released' WHERE status = 'held' AND `+where+` RETURNING offer_id, qty`, args...)
	if err != nil {
		return 0, err
	}
	type freed struct {
		offer string
		qty   int
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (freed, error) {
		var f freed
		return f, row.Scan(&f.offer, &f.qty)
	})
	if err != nil {
		return 0, err
	}
	for _, f := range list {
		if _, err := q.Exec(ctx, `UPDATE stock SET held = greatest(held - $2, 0), updated_at = now() WHERE offer_id = $1`, f.offer, f.qty); err != nil {
			return 0, err
		}
	}
	return len(list), nil
}

// Release frees every hold of a reference (a checkout abandoned or cancelled).
func Release(ctx context.Context, q db.Querier, reference string) error {
	_, err := releaseWhere(ctx, q, `reference = $1`, reference)
	return err
}

// ReleaseExpired frees holds whose time has passed (run every minute by a background job).
func ReleaseExpired(ctx context.Context, starter db.TxStarter) (int, error) {
	n := 0
	err := db.WithTx(ctx, starter, func(tx pgx.Tx) error {
		var err error
		n, err = releaseWhere(ctx, tx, `expires_at < now() AND id IN (SELECT id FROM stock_holds WHERE status = 'held' AND expires_at < now() LIMIT 1000 FOR UPDATE SKIP LOCKED)`)
		return err
	})
	return n, err
}

// Sell turns a reference's holds into a sale (an order was confirmed): the stock leaves the shelf,
// batches are used first-to-expire-first, and each line is recorded as a movement. Call it inside the
// order's own transaction.
func Sell(ctx context.Context, q db.Querier, reference, actor string) error {
	rows, err := q.Query(ctx, `UPDATE stock_holds SET status = 'sold' WHERE reference = $1 AND status = 'held' RETURNING offer_id::text, qty`, reference)
	if err != nil {
		return err
	}
	type sold struct {
		offer string
		qty   int
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (sold, error) {
		var s sold
		return s, row.Scan(&s.offer, &s.qty)
	})
	if err != nil {
		return err
	}
	if len(list) == 0 {
		return errors.New("nothing is held for this order (the hold may have expired)")
	}
	for _, s := range list {
		if _, err := q.Exec(ctx, `UPDATE stock SET held = held - $2, on_hand = on_hand - $2, updated_at = now() WHERE offer_id::text = $1`, s.offer, s.qty); err != nil {
			return err
		}
		if err := takeFromBatches(ctx, q, s.offer, s.qty, "sale_online", reference, actor); err != nil {
			return err
		}
	}
	return nil
}

// takeFromBatches records stock leaving the shelf, using batches first-to-expire-first. Stock without
// a batch (no expiry tracked) is recorded without one.
func takeFromBatches(ctx context.Context, q db.Querier, offerID string, qty int, reason, reference, actor string) error {
	left := qty
	rows, err := q.Query(ctx, `SELECT id::text, qty_left FROM batches WHERE offer_id::text = $1 AND qty_left > 0
		ORDER BY expires_on NULLS LAST, received_at FOR UPDATE`, offerID)
	if err != nil {
		return err
	}
	type batch struct {
		id  string
		qty int
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (batch, error) {
		var b batch
		return b, row.Scan(&b.id, &b.qty)
	})
	if err != nil {
		return err
	}
	for _, b := range list {
		if left == 0 {
			break
		}
		take := min(left, b.qty)
		if _, err := q.Exec(ctx, `UPDATE batches SET qty_left = qty_left - $2 WHERE id::text = $1`, b.id, take); err != nil {
			return err
		}
		if _, err := q.Exec(ctx, `INSERT INTO stock_movements (offer_id, delta, reason, reference, batch_id, actor) VALUES ($1, $2, $3, $4, $5, $6)`,
			offerID, -take, reason, reference, b.id, actor); err != nil {
			return err
		}
		left -= take
	}
	if left > 0 {
		if _, err := q.Exec(ctx, `INSERT INTO stock_movements (offer_id, delta, reason, reference, actor) VALUES ($1, $2, $3, $4, $5)`,
			offerID, -left, reason, reference, actor); err != nil {
			return err
		}
	}
	return nil
}

// Adjust changes stock on hand by delta for a reason (count difference, wastage, return, manual),
// recording the movement. Stock never goes below what is held.
func Adjust(ctx context.Context, q db.Querier, offerID string, delta int, reason, reference, actor string) error {
	if delta == 0 {
		return nil
	}
	tag, err := q.Exec(ctx, `UPDATE stock SET on_hand = on_hand + $2, updated_at = now() WHERE offer_id::text = $1 AND on_hand + $2 >= held`, offerID, delta)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return httpx.Conflict("stock_in_use", "Some of this stock is held by orders; it cannot go that low.")
	}
	if delta < 0 {
		return takeFromBatches(ctx, q, offerID, -delta, reason, reference, actor)
	}
	_, err = q.Exec(ctx, `INSERT INTO stock_movements (offer_id, delta, reason, reference, actor) VALUES ($1, $2, $3, $4, $5)`,
		offerID, delta, reason, reference, actor)
	return err
}

// Receive adds received goods as a batch (with an optional expiry) and records the movement.
func Receive(ctx context.Context, q db.Querier, offerID string, qty int, batchCode string, expiresOn *string, reference, actor string) error {
	if qty <= 0 {
		return nil
	}
	if _, err := q.Exec(ctx, `INSERT INTO stock (offer_id, on_hand) VALUES ($1, $2)
		ON CONFLICT (offer_id) DO UPDATE SET on_hand = stock.on_hand + $2, updated_at = now()`, offerID, qty); err != nil {
		return err
	}
	var batchID string
	if err := q.QueryRow(ctx, `INSERT INTO batches (offer_id, batch_code, expires_on, qty_left) VALUES ($1, $2, $3, $4) RETURNING id::text`,
		offerID, batchCode, expiresOn, qty).Scan(&batchID); err != nil {
		return err
	}
	_, err := q.Exec(ctx, `INSERT INTO stock_movements (offer_id, delta, reason, reference, batch_id, actor) VALUES ($1, $2, 'goods_received', $3, $4, $5)`,
		offerID, qty, reference, batchID, actor)
	return err
}

// RecountStore works out again how many things a store has on sale in each service (active offers
// on approved products with free stock), and saves it for the visibility rule.
func RecountStore(ctx context.Context, q db.Querier, storeID string) error {
	if _, err := q.Exec(ctx, `UPDATE store_services SET item_count = 0 WHERE store_id::text = $1`, storeID); err != nil {
		return err
	}
	_, err := q.Exec(ctx, `INSERT INTO store_services (store_id, service_key, item_count)
		SELECT o.store_id, c.service_key, count(*)
		FROM offers o JOIN products p ON p.id = o.product_id JOIN categories c ON c.id = p.category_id
		JOIN stock s ON s.offer_id = o.id
		WHERE o.store_id::text = $1 AND o.is_active AND p.status = 'approved' AND s.on_hand - s.held > 0
		GROUP BY o.store_id, c.service_key
		ON CONFLICT (store_id, service_key) DO UPDATE SET item_count = EXCLUDED.item_count`, storeID)
	return err
}

// Extend keeps a reference's holds until a later time (an accepted order keeps its stock until it is
// packed, however far away its delivery slot is).
func Extend(ctx context.Context, q db.Querier, reference string, until time.Time) error {
	_, err := q.Exec(ctx, `UPDATE stock_holds SET expires_at = greatest(expires_at, $2) WHERE reference = $1 AND status = 'held'`, reference, until)
	return err
}

// ReleaseOffer frees one offer's hold within a reference (an order line removed or substituted).
func ReleaseOffer(ctx context.Context, q db.Querier, reference, offerID string) error {
	_, err := releaseWhere(ctx, q, `reference = $1 AND offer_id::text = $2`, reference, offerID)
	return err
}
