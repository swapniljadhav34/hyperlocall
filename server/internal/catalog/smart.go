package catalog

// Smart lists that need no ML, built from the signal tables with integer maths only:
// trending (what people near you add and buy for how often it is seen), bought together (from
// product_pairs) and for you (bestsellers in the viewer's favourite categories).

import (
	"context"
	"slices"
	"time"

	"hyperlocall/internal/listing"
)

// SmartRules are the smart list rules; each turns into a product id list before the query runs.
var SmartRules = []string{"trending", "bought_together", "for_you"}

// trendingMinSeen is how often a product must be seen in three days to trend.
const trendingMinSeen = 20

// TrendingScore is (adds + 2 × orders + 1) × 1000 / (seen + 50): integer maths, so a handful of
// views cannot make a product trend.
func TrendingScore(seen, adds, orders int) int {
	return (adds + 2*orders + 1) * 1000 / (seen + 50)
}

// RankTrending orders products by TrendingScore (ties by product id), keeping only those seen at
// least 20 times.
func RankTrending(stats []ProductStat) []string {
	kept := make([]ProductStat, 0, len(stats))
	for _, st := range stats {
		if st.Seen >= trendingMinSeen {
			kept = append(kept, st)
		}
	}
	slices.SortFunc(kept, func(a, b ProductStat) int {
		sa, sb := TrendingScore(a.Seen, a.Adds, a.Orders), TrendingScore(b.Seen, b.Adds, b.Orders)
		if sa != sb {
			return sb - sa
		}
		if a.ProductID < b.ProductID {
			return -1
		}
		return 1
	})
	ids := make([]string, len(kept))
	for i, st := range kept {
		ids[i] = st.ProductID
	}
	return ids
}

// ProductStat is a product's counts over the trending window.
type ProductStat struct {
	ProductID          string
	Seen, Adds, Orders int
}

// SpreadBrands reorders cards so no more than maxRun in a row share a brand, keeping the order
// otherwise. When only one brand is left, the rest follow as they are.
func SpreadBrands(cards []Card, maxRun int) []Card {
	rest := slices.Clone(cards)
	out := make([]Card, 0, len(cards))
	for len(rest) > 0 {
		pick := 0
		if n := len(out); n >= maxRun && sameBrandRun(out[n-maxRun:], rest[0].Brand) {
			for i := 1; i < len(rest); i++ {
				if rest[i].Brand != rest[0].Brand {
					pick = i
					break
				}
			}
		}
		out = append(out, rest[pick])
		rest = slices.Delete(rest, pick, pick+1)
	}
	return out
}

// sameBrandRun reports whether every card in run has this brand.
func sameBrandRun(run []Card, brand string) bool {
	if brand == "" {
		return false
	}
	for _, c := range run {
		if c.Brand != brand {
			return false
		}
	}
	return true
}

// expandSmart turns a smart rule into a plain query: a ranked id list (sort "position") or the
// bestsellers fallback.
func (s *Service) expandSmart(ctx context.Context, q Query, p listing.Params) (Query, listing.Params, error) {
	fallback := func() {
		q.Rule = "bestsellers"
		if p.Sort == "position" {
			p.Sort = "popular"
		}
	}
	switch q.Rule {
	case "trending":
		ids, err := s.trendingIDs(ctx, q.ZoneID)
		if err != nil {
			return q, p, err
		}
		if len(ids) < 4 {
			fallback()
			return q, p, nil
		}
		q.Rule, q.ProductIDs = "", ids
	case "bought_together":
		ids, err := s.pairIDs(ctx, q.PairOf)
		if err != nil {
			return q, p, err
		}
		q.Rule, q.ProductIDs = "", ids
	case "for_you":
		cats, err := s.affinityCategories(ctx, q.UserHash)
		if err != nil {
			return q, p, err
		}
		fallback()
		if len(cats) > 0 {
			q.CategoryIDs = cats
		}
	}
	return q, p, nil
}

// trendingIDs ranks the zone's products over the last three Asia/Kolkata days.
func (s *Service) trendingIDs(ctx context.Context, zoneID int64) ([]string, error) {
	if zoneID <= 0 {
		return nil, nil
	}
	ist := time.FixedZone("IST", 5*3600+1800)
	from := time.Now().In(ist).AddDate(0, 0, -2).Format("2006-01-02")
	rows, err := s.Pool.Query(ctx, `SELECT product_id::text, sum(seen)::int, sum(adds)::int, sum(orders)::int
		FROM product_stats_daily WHERE zone_id = $1 AND day >= $2::date
		GROUP BY product_id HAVING sum(seen) >= $3 ORDER BY sum(adds) + 2 * sum(orders) DESC LIMIT 2000`, zoneID, from, trendingMinSeen)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var stats []ProductStat
	for rows.Next() {
		var st ProductStat
		if err := rows.Scan(&st.ProductID, &st.Seen, &st.Adds, &st.Orders); err != nil {
			return nil, err
		}
		stats = append(stats, st)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	ids := RankTrending(stats)
	if len(ids) > 200 {
		ids = ids[:200]
	}
	return ids, nil
}

// pairIDs are the products bought with any of of, most pair orders first, leaving out of itself.
func (s *Service) pairIDs(ctx context.Context, of []string) ([]string, error) {
	if len(of) == 0 {
		return []string{}, nil
	}
	ids := []string{}
	rows, err := s.Pool.Query(ctx, `SELECT other_id::text FROM product_pairs
		WHERE product_id::text = ANY($1::text[]) AND NOT other_id::text = ANY($1::text[])
		GROUP BY other_id ORDER BY sum(orders) DESC, other_id LIMIT 100`, of)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// affinityCategories are the viewer's top five categories (none when signed out or not
// personalised: such users have no affinity rows).
func (s *Service) affinityCategories(ctx context.Context, userHash string) ([]int64, error) {
	if userHash == "" {
		return nil, nil
	}
	rows, err := s.Pool.Query(ctx, `SELECT ref_id FROM user_affinity WHERE user_hash = $1 AND kind = 'category'
		ORDER BY score_x1000 DESC, ref_id LIMIT 5`, userHash)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
