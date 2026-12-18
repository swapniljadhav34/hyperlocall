package signals

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/jobs"
)

var ist = time.FixedZone("IST", 5*3600+1800)

// RegisterJobs adds the partition, rollup, pairs and affinity jobs.
func (s *Service) RegisterJobs(w *jobs.Worker) []jobs.Periodic {
	w.Handle(JobPartitions, func(ctx context.Context, _ json.RawMessage) error { return s.Partitions(ctx) })
	w.Handle(JobRollup, func(ctx context.Context, _ json.RawMessage) error { return s.Rollup(ctx) })
	w.Handle(JobPairs, func(ctx context.Context, _ json.RawMessage) error { return s.Pairs(ctx) })
	w.Handle(JobAffinity, func(ctx context.Context, _ json.RawMessage) error { return s.Affinity(ctx) })
	return []jobs.Periodic{{Kind: JobPartitions, Every: 24 * time.Hour}, {Kind: JobRollup, Every: time.Hour},
		{Kind: JobPairs, Every: 24 * time.Hour}, {Kind: JobAffinity, Every: 24 * time.Hour}}
}

var partName = regexp.MustCompile(`^signal_events_(\d{8})$`)

// Partitions creates the daily partitions for the next three UTC days and drops those older than
// signals.keep_days, deleting old rows from the default partition too.
func (s *Service) Partitions(ctx context.Context) error {
	today := time.Now().UTC().Truncate(24 * time.Hour)
	for i := 0; i <= 3; i++ {
		d := today.AddDate(0, 0, i)
		name := "signal_events_" + d.Format("20060102")
		var exists, stray bool
		if err := s.Pool.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, name).Scan(&exists); err != nil {
			return err
		}
		if exists {
			continue
		}
		if err := s.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM signal_events_default WHERE at >= $1 AND at < $2)`,
			d, d.AddDate(0, 0, 1)).Scan(&stray); err != nil {
			return err
		}
		if stray {
			slog.Warn("signals partition skipped: rows already in the default partition", "day", d.Format("2006-01-02"))
			continue
		}
		sql := fmt.Sprintf(`CREATE TABLE %s PARTITION OF signal_events FOR VALUES FROM ('%s') TO ('%s')`,
			pgx.Identifier{name}.Sanitize(), d.Format(time.RFC3339), d.AddDate(0, 0, 1).Format(time.RFC3339))
		if _, err := s.Pool.Exec(ctx, sql); err != nil {
			return err
		}
	}
	keep := max(s.Settings.Int("signals.keep_days"), 7)
	cutoff := today.AddDate(0, 0, -int(keep))
	rows, err := s.Pool.Query(ctx, `SELECT c.relname FROM pg_inherits i JOIN pg_class c ON c.oid = i.inhrelid
		WHERE i.inhparent = 'signal_events'::regclass`)
	if err != nil {
		return err
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, n := range names {
		m := partName.FindStringSubmatch(n)
		if m == nil {
			continue
		}
		d, err := time.Parse("20060102", m[1])
		if err != nil || !d.Before(cutoff) {
			continue
		}
		if _, err := s.Pool.Exec(ctx, `DROP TABLE `+pgx.Identifier{n}.Sanitize()); err != nil {
			return err
		}
	}
	_, err = s.Pool.Exec(ctx, `DELETE FROM signal_events_default WHERE at < $1`, cutoff)
	return err
}

// Rollup recomputes today and yesterday (Asia/Kolkata) into product_stats_daily and
// block_stats_daily by upsert, so a rerun gives the same numbers.
func (s *Service) Rollup(ctx context.Context) error {
	day := time.Now().In(ist)
	from := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, ist).AddDate(0, 0, -1)
	to := from.AddDate(0, 0, 2)
	if _, err := s.Pool.Exec(ctx, `
		WITH ev AS (
			SELECT (at AT TIME ZONE 'Asia/Kolkata')::date AS d, zone_id AS z, product_id AS p,
				count(*) FILTER (WHERE kind = 'seen') AS seen, count(*) FILTER (WHERE kind = 'click') AS clicks,
				count(*) FILTER (WHERE kind = 'add') AS adds, 0::bigint AS orders
			FROM signal_events WHERE at >= $1 AND at < $2 AND zone_id IS NOT NULL AND product_id IS NOT NULL
			GROUP BY 1, 2, 3
			UNION ALL
			SELECT (o.delivered_at AT TIME ZONE 'Asia/Kolkata')::date, o.zone_id, i.product_id, 0, 0, 0, count(DISTINCT o.id)
			FROM order_items i JOIN orders o ON o.id = i.order_id
			WHERE o.delivered_at >= $1 AND o.delivered_at < $2 AND o.status IN ('delivered','rated','settled')
			  AND o.zone_id IS NOT NULL AND i.product_id IS NOT NULL
			GROUP BY 1, 2, 3)
		INSERT INTO product_stats_daily (day, zone_id, product_id, seen, clicks, adds, orders)
		SELECT ev.d, ev.z, ev.p, sum(seen)::int, sum(clicks)::int, sum(adds)::int, sum(orders)::int
		FROM ev JOIN products pr ON pr.id = ev.p JOIN zones zn ON zn.id = ev.z
		GROUP BY 1, 2, 3
		ON CONFLICT (day, zone_id, product_id) DO UPDATE SET seen = excluded.seen, clicks = excluded.clicks,
			adds = excluded.adds, orders = excluded.orders`, from, to); err != nil {
		return err
	}
	_, err := s.Pool.Exec(ctx, `
		INSERT INTO block_stats_daily (day, page, ref, block_id, seen, clicks, adds)
		SELECT (at AT TIME ZONE 'Asia/Kolkata')::date, page, ref, block_id,
			count(*) FILTER (WHERE kind = 'seen')::int, count(*) FILTER (WHERE kind = 'click')::int, count(*) FILTER (WHERE kind = 'add')::int
		FROM signal_events WHERE at >= $1 AND at < $2 AND block_id <> '' AND page <> ''
		GROUP BY 1, 2, 3, 4
		ON CONFLICT (page, ref, block_id, day) DO UPDATE SET seen = excluded.seen, clicks = excluded.clicks, adds = excluded.adds`, from, to)
	if err != nil {
		return err
	}
	// Search signals fold into search_terms_daily (P13): the term is the signal's name, lowercased
	// and trimmed; value is the result count, and 0 adds to results_zero (the buying team's gaps).
	_, err = s.Pool.Exec(ctx, `
		INSERT INTO search_terms_daily (day, zone_id, term, searches, devices, results_zero)
		SELECT (at AT TIME ZONE 'Asia/Kolkata')::date, zone_id, left(lower(btrim(name)), 60),
			count(*)::int, count(DISTINCT device_hash)::int, count(*) FILTER (WHERE value = 0)::int
		FROM signal_events WHERE at >= $1 AND at < $2 AND kind = 'search' AND zone_id IS NOT NULL AND btrim(name) <> ''
		GROUP BY 1, 2, 3
		ON CONFLICT (day, zone_id, term) DO UPDATE SET searches = excluded.searches, devices = excluded.devices,
			results_zero = excluded.results_zero`, from, to)
	return err
}

// Pairs rebuilds product_pairs: products bought together in at least 3 orders in the last 90 days,
// the top 30 per product, both directions.
func (s *Service) Pairs(ctx context.Context) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM product_pairs`); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			WITH lines AS (
				SELECT DISTINCT i.order_id, i.product_id FROM order_items i JOIN orders o ON o.id = i.order_id
				WHERE o.status IN ('delivered','rated','settled') AND o.created_at > now() - interval '90 days' AND i.product_id IS NOT NULL),
			pairs AS (
				SELECT a.product_id AS p, b.product_id AS q, count(*)::int AS n FROM lines a JOIN lines b
				ON a.order_id = b.order_id AND a.product_id <> b.product_id GROUP BY 1, 2 HAVING count(*) >= 3),
			ranked AS (SELECT p, q, n, row_number() OVER (PARTITION BY p ORDER BY n DESC, q) AS rn FROM pairs)
			INSERT INTO product_pairs (product_id, other_id, orders) SELECT p, q, n FROM ranked WHERE rn <= 30`)
		return err
	})
}

// Points per signal for affinity.
var points = map[string]int{"seen": 1, "click": 3, "add": 8, "order": 20}

// Decayed is points × 1000, halved for every full 14 days of age (integer maths).
func Decayed(pts, ageDays int) int {
	if ageDays < 0 {
		ageDays = 0
	}
	halvings := ageDays / 14
	if halvings > 30 {
		return 0
	}
	return (pts * 1000) >> halvings
}

// affinityKey is one person's score for a category or brand.
type affinityKey struct {
	hash, kind string
	ref        int64
}

// Affinity rebuilds user_affinity for people with personalisation on: category and brand scores
// from their last 60 days (seen 1, click 3, add 8, order 20 points, halved every 14 days), the top
// 20 of each kind. Everyone else, including people who turned it off, has no rows.
func (s *Service) Affinity(ctx context.Context) error {
	rows, err := s.Pool.Query(ctx, `SELECT id::text FROM users WHERE coalesce(personalise, $1) AND NOT is_synthetic`,
		s.Settings.Bool("signals.personalise_default"))
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	hashes := make([]string, len(ids))
	for i, id := range ids {
		hashes[i] = s.Hash(id)
	}
	rows, err = s.Pool.Query(ctx, `
		WITH m AS (SELECT * FROM unnest($1::text[], $2::text[]) AS m(uid, uh)),
		ev AS (
			SELECT e.user_hash AS uh, e.product_id, e.kind, (now()::date - (e.at AT TIME ZONE 'Asia/Kolkata')::date) AS age
			FROM signal_events e WHERE e.user_hash = ANY($2::text[]) AND e.at > now() - interval '60 days'
			  AND e.kind IN ('seen','click','add') AND e.product_id IS NOT NULL
			UNION ALL
			SELECT m.uh, i.product_id, 'order', (now()::date - (o.created_at AT TIME ZONE 'Asia/Kolkata')::date)
			FROM orders o JOIN m ON m.uid = o.user_id::text JOIN order_items i ON i.order_id = o.id
			WHERE o.created_at > now() - interval '60 days' AND o.status IN ('delivered','rated','settled') AND i.product_id IS NOT NULL)
		SELECT ev.uh, ev.kind, ev.age, p.category_id, coalesce(p.brand_id, 0), count(*)::int
		FROM ev JOIN products p ON p.id = ev.product_id GROUP BY 1, 2, 3, 4, 5`, ids, hashes)
	if err != nil {
		return err
	}
	scores := map[affinityKey]int{}
	for rows.Next() {
		var uh, kind string
		var age, n int
		var cat, brand int64
		if err := rows.Scan(&uh, &kind, &age, &cat, &brand, &n); err != nil {
			rows.Close()
			return err
		}
		v := Decayed(points[kind], age) * n
		scores[affinityKey{uh, "category", cat}] += v
		if brand > 0 {
			scores[affinityKey{uh, "brand", brand}] += v
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM user_affinity`); err != nil {
			return err
		}
		out := TopAffinity(scores, 20)
		if len(out) == 0 {
			return nil
		}
		_, err := tx.CopyFrom(ctx, pgx.Identifier{"user_affinity"}, []string{"user_hash", "kind", "ref_id", "score_x1000"}, pgx.CopyFromRows(out))
		return err
	})
}

// TopAffinity keeps the n best scores per person and kind, as rows for user_affinity.
func TopAffinity(scores map[affinityKey]int, n int) [][]any {
	groups := map[[2]string][]affinityKey{}
	for k, v := range scores {
		if v > 0 {
			g := [2]string{k.hash, k.kind}
			groups[g] = append(groups[g], k)
		}
	}
	var out [][]any
	for _, keys := range groups {
		slices.SortFunc(keys, func(a, b affinityKey) int {
			if scores[a] != scores[b] {
				return scores[b] - scores[a]
			}
			return int(a.ref - b.ref)
		})
		for _, k := range keys[:min(n, len(keys))] {
			out = append(out, []any{k.hash, k.kind, k.ref, int32(min(scores[k], 2_000_000_000))})
		}
	}
	return out
}
