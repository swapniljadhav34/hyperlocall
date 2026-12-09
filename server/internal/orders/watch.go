package orders

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/db"
	"hyperlocall/internal/jobs"
	"hyperlocall/internal/notify"
	"hyperlocall/internal/perms"
	"hyperlocall/internal/settings"
)

// Watching stores that miss or drop orders (MASTER_PROMPT 5.20 step 5): a store that has not
// accepted a new order is reminded before the order is cancelled; the team is told when a store
// keeps missing orders, or cancels too many after accepting them.

// init registers the settings.
func init() {
	g := "Orders"
	settings.Register(
		settings.Def{Key: "orders.nudge_before_seconds", Group: g, Kind: settings.KindNumber, Unit: "seconds", Default: "120", Min: 0, Max: 3600,
			Label: "Remind the store this long before an order is cancelled", Help: "0 = no reminder. The reminder goes to the owner and managers, with SMS if the app is not reachable."},
		settings.Def{Key: "orders.missed_alert_count", Group: g, Kind: settings.KindNumber, Unit: "orders", Default: "3", Min: 1, Max: 100,
			Label: "Tell the team when a store misses this many orders in a day", Help: "Orders cancelled because the store did not accept in time."},
		settings.Def{Key: "orders.store_cancel_flag_bp", Group: g, Kind: settings.KindNumber, Unit: "basis points", Default: "1000", Min: 100, Max: 10000,
			Label: "Flag a store that cancels this share of accepted orders", Help: "Over the last 30 days, with at least 3 such cancellations. 1000 = 10%."},
	)
}

// NudgeUnaccepted reminds stores about orders close to being cancelled for not being accepted,
// once per order. Returns how many reminders were sent.
func (s *Service) NudgeUnaccepted(ctx context.Context) (int, error) {
	before := s.Settings.Int("orders.nudge_before_seconds")
	if before <= 0 || s.Notify == nil {
		return 0, nil
	}
	rows, err := s.Pool.Query(ctx, `UPDATE orders SET nudged_at = now() WHERE id IN (SELECT id FROM orders WHERE status = 'placed' AND nudged_at IS NULL
		AND accept_by IS NOT NULL AND accept_by > now() AND accept_by < now() + make_interval(secs => $1::int) LIMIT 200)
		RETURNING id::text, code, store_id::text`, before)
	if err != nil {
		return 0, err
	}
	type waiting struct{ id, code, store string }
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (waiting, error) {
		var w waiting
		return w, r.Scan(&w.id, &w.code, &w.store)
	})
	if err != nil {
		return 0, err
	}
	for _, w := range list {
		note := notify.Note{Kind: "order.waiting", Title: "New order waiting", Priority: "high", SMS: true, Collapse: "waiting:" + w.id,
			Body: fmt.Sprintf("Order %s will be cancelled soon if you do not accept it.", w.code), Data: map[string]string{"order_id": w.id}}
		if err := s.Notify.ToStore(ctx, s.Pool, w.store, []string{perms.RoleOwner, perms.RoleManager}, note); err != nil {
			return 0, err
		}
	}
	return len(list), nil
}

// AlertMissedStores tells the team (owner console inbox) about stores that missed many orders in
// the last day, once a day per store. Returns how many stores were reported.
func (s *Service) AlertMissedStores(ctx context.Context) (int, error) {
	rows, err := s.Pool.Query(ctx, `UPDATE stores SET missed_alert_at = now() WHERE id IN (
			SELECT o.store_id FROM orders o JOIN stores st ON st.id = o.store_id
			WHERE o.status = 'cancelled' AND o.cancel_reason = 'the store did not accept in time' AND o.cancelled_at > now() - interval '24 hours'
			  AND (st.missed_alert_at IS NULL OR st.missed_alert_at < now() - interval '24 hours')
			GROUP BY o.store_id HAVING count(*) >= $1)
		RETURNING name`, s.Settings.Int("orders.missed_alert_count"))
	if err != nil {
		return 0, err
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return 0, err
	}
	for _, name := range names {
		if err := alertTeam(ctx, s.Pool, fmt.Sprintf("Store missing orders: %s did not accept %d or more orders in the last day.", name,
			s.Settings.Int("orders.missed_alert_count"))); err != nil {
			return 0, err
		}
	}
	return len(names), nil
}

// flagStoreCancels runs when a store cancels an order it had accepted: a store that does this too
// often (share of accepted orders over 30 days, at least 3 times) is flagged and the team told, at
// most once a week.
func (s *Service) flagStoreCancels(ctx context.Context, tx pgx.Tx, storeID string) error {
	var accepted, cancelled int64
	var name string
	if err := tx.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE status = 'cancelled' AND cancelled_by = 'store'),
			(SELECT name FROM stores WHERE id::text = $1)
		FROM orders WHERE store_id::text = $1 AND accepted_at > now() - interval '30 days'`, storeID).Scan(&accepted, &cancelled, &name); err != nil {
		return err
	}
	if cancelled < 3 || accepted == 0 || cancelled*10_000 < accepted*s.Settings.Int("orders.store_cancel_flag_bp") {
		return nil
	}
	tag, err := tx.Exec(ctx, `UPDATE stores SET cancel_flagged_at = now() WHERE id::text = $1
		AND (cancel_flagged_at IS NULL OR cancel_flagged_at < now() - interval '7 days')`, storeID)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	return alertTeam(ctx, tx, fmt.Sprintf("Store cancelling accepted orders: %s cancelled %d of %d accepted orders in 30 days.", name, cancelled, accepted))
}

// alertTeam queues a message for the owners' console inbox (job ops.alert; personal data is
// scrubbed there too).
func alertTeam(ctx context.Context, q db.Querier, text string) error {
	return jobs.Enqueue(ctx, q, "ops.alert", map[string]any{"text": text, "inbox": true})
}
