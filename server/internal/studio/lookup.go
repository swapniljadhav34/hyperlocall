package studio

// GET /v1/admin/studio/lookup: every Studio pick list, live from the database, with counts of
// live, in-stock products near the chosen point (everywhere without one). Never typed ids or fixed
// lists in the Studio.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/catalog"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/listing"
	"hyperlocall/internal/media"
	"hyperlocall/internal/services"
)

// Item is one entry of a pick list.
type Item struct {
	ID          string      `json:"id"`
	Label       string      `json:"label"`
	Sub         string      `json:"sub,omitempty"`
	Image       *media.View `json:"image,omitempty"`
	Count       *int        `json:"count,omitempty"`
	HasChildren bool        `json:"has_children,omitempty"`
}

const countTTL = 60 * time.Second

// lookupArgs are the lookup's query parameters.
type lookupArgs struct {
	kind, vertical, parent, q string
	lat, lng                  float64
	near                      bool
	limit                     int
	// store limits products, stores and heroes to one store (the store owner's Studio).
	store string
}

// parseLookup reads lookup?kind&vertical&parent&q&lat&lng&limit.
func parseLookup(r *http.Request) (lookupArgs, error) {
	qv := r.URL.Query()
	a := lookupArgs{kind: qv.Get("kind"), vertical: qv.Get("vertical"), parent: qv.Get("parent"), q: strings.TrimSpace(qv.Get("q")),
		limit: httpx.QueryInt(r, "limit", 50, 1, 50)}
	lat, okLat := httpx.QueryFloat(r, "lat")
	lng, okLng := httpx.QueryFloat(r, "lng")
	a.lat, a.lng, a.near = lat, lng, okLat && okLng
	if len(a.q) > 60 || len(a.vertical) > 40 || len(a.parent) > 64 {
		return a, bad("The search is too long.")
	}
	return a, nil
}

// lookup answers GET lookup?kind&vertical&parent&q&lat&lng&limit.
func (s *Service) lookup(w http.ResponseWriter, r *http.Request) {
	a, err := parseLookup(r)
	if err == nil {
		s.writeLookup(w, r, a)
		return
	}
	httpx.WriteError(w, r, err)
}

// writeLookup answers with one pick list.
func (s *Service) writeLookup(w http.ResponseWriter, r *http.Request, a lookupArgs) {
	items, err := s.lookupItems(r.Context(), a)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if items == nil {
		items = []Item{}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

// lookupItems returns one pick list.
func (s *Service) lookupItems(ctx context.Context, a lookupArgs) ([]Item, error) {
	switch a.kind {
	case "vertical":
		return s.lookupVerticals(ctx, a)
	case "category":
		return s.lookupCategories(ctx, a)
	case "brand":
		return s.lookupBrands(ctx, a)
	case "tag":
		return s.lookupTags(ctx, a)
	case "store":
		return s.lookupStores(ctx, a)
	case "campaign":
		return s.lookupCampaigns(ctx, a)
	case "rule":
		return s.lookupRules(ctx, a)
	case "sort":
		return s.lookupSorts(ctx, a)
	case "facet":
		return s.lookupFacets(ctx, a)
	case "product":
		return s.lookupProducts(ctx, a)
	case "offer":
		return s.lookupOffers(ctx, a)
	case "provider":
		return s.lookupProviders(ctx, a)
	case "zone", "city":
		return s.lookupPlaces(ctx, a)
	case "list":
		return s.lookupLists(ctx, a)
	case "any_category":
		return s.lookupAllCategories(ctx, a)
	case "any_brand":
		return s.lookupAllBrands(ctx, a)
	case "any_store":
		return s.lookupAllStores(ctx, a)
	case "pilot":
		return s.lookupPilots(ctx, a)
	case "any_city":
		return s.lookupCities(ctx, a)
	}
	return nil, bad("Unknown list kind.")
}

// lookupLists lists saved lists (G3/G4): all for admins, a store's own for stores.
func (s *Service) lookupLists(ctx context.Context, a lookupArgs) ([]Item, error) {
	rows, err := s.Pool.Query(ctx, `SELECT id::text, name, mode, last_count FROM saved_lists
		WHERE ($1 = '' OR store_id::text = $1) AND ($2 = '' OR name ILIKE '%' || $2 || '%') ORDER BY name LIMIT $3`, a.store, likeSafe(a.q), a.limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Item, error) {
		var it Item
		var n int
		err := row.Scan(&it.ID, &it.Label, &it.Sub, &n)
		it.Count = intp(n)
		return it, err
	})
}

// counts returns live, in-stock product counts grouped by one column ("service", "category",
// "brand" or "tag"), near the point or everywhere, from one grouped query cached for 60 seconds.
func (s *Service) counts(ctx context.Context, a lookupArgs, by string) (map[string]int, error) {
	key := fmt.Sprintf("studio:counts|%s|%v|%.2f,%.2f", by, a.near, a.lat, a.lng)
	out := map[string]int{}
	if s.Cache != nil {
		if b, err := s.Cache.Get(ctx, key); err == nil && json.Unmarshal(b, &out) == nil {
			return out, nil
		}
	}
	col := map[string]string{"service": "c.service_key", "category": "c.id::text", "brand": "p.brand_id::text", "tag": "pt.tag_slug"}[by]
	join := ""
	if by == "tag" {
		join = " JOIN product_tags pt ON pt.product_id = p.id"
	}
	args := []any{}
	near := ""
	if a.near {
		args = append(args, a.lat, a.lng)
		near = ` AND ST_DWithin(st.location, ST_SetSRID(ST_MakePoint($2, $1), 4326)::geography, st.delivery_radius_m)`
	}
	rows, err := s.Pool.Query(ctx, `SELECT `+col+`, count(DISTINCT p.id)::int FROM offers o JOIN stores st ON st.id = o.store_id
		JOIN products p ON p.id = o.product_id JOIN categories c ON c.id = p.category_id LEFT JOIN stock sk ON sk.offer_id = o.id`+join+`
		WHERE o.is_active AND st.can_sell AND p.status = 'approved' AND c.is_active AND `+listing.FreeSQL+` > 0`+near+`
		AND `+col+` IS NOT NULL GROUP BY 1`, args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var k string
		var n int
		if err := rows.Scan(&k, &n); err != nil {
			rows.Close()
			return nil, err
		}
		out[k] = n
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if by == "category" {
		// A parent counts its children's products too.
		parents := map[string]string{}
		prow, err := s.Pool.Query(ctx, `SELECT id::text, parent_id::text FROM categories WHERE parent_id IS NOT NULL`)
		if err != nil {
			return nil, err
		}
		for prow.Next() {
			var id, parent string
			if err := prow.Scan(&id, &parent); err != nil {
				prow.Close()
				return nil, err
			}
			parents[id] = parent
		}
		prow.Close()
		own := map[string]int{}
		for k, n := range out {
			own[k] = n
		}
		for id, n := range own {
			for p, ok := parents[id]; ok; p, ok = parents[p] {
				out[p] += n
			}
		}
	}
	if s.Cache != nil {
		if b, err := json.Marshal(out); err == nil {
			_ = s.Cache.Set(ctx, key, b, countTTL)
		}
	}
	return out, nil
}

func intp(n int) *int { return &n }

func (s *Service) lookupVerticals(ctx context.Context, a lookupArgs) ([]Item, error) {
	list, err := services.LoadServices(ctx, s.Pool)
	if err != nil {
		return nil, err
	}
	n, err := s.counts(ctx, a, "service")
	if err != nil {
		return nil, err
	}
	out := []Item{}
	for _, sv := range list {
		if sv.Status == "off" {
			continue // off is invisible everywhere, the Studio included
		}
		out = append(out, Item{ID: sv.Key, Label: sv.NameEN, Sub: sv.Status, Count: intp(n[sv.Key])})
	}
	return out, nil
}

func (s *Service) lookupCategories(ctx context.Context, a lookupArgs) ([]Item, error) {
	parent, _ := strconv.ParseInt(a.parent, 10, 64)
	// With no parent asked for, the list has the main categories first and then every sub-category
	// (its sub line names the category it sits in), so a search finds "Apples" as well as "Fruits".
	rows, err := s.Pool.Query(ctx, `SELECT c.id::text, c.name_en, COALESCE('in ' || pc.name_en, c.service_key),
		EXISTS (SELECT 1 FROM categories k WHERE k.parent_id = c.id AND k.is_active)
		FROM categories c JOIN services sv ON sv.key = c.service_key AND sv.status <> 'off'
		LEFT JOIN categories pc ON pc.id = c.parent_id
		WHERE c.is_active AND ($1 = 0 OR c.parent_id = $1) AND ($2 = '' OR c.service_key = $2)
		AND ($3 = '' OR c.name_en ILIKE '%' || $3 || '%')
		ORDER BY (c.parent_id IS NOT NULL), COALESCE(pc.sort_order, c.sort_order), c.sort_order, c.id LIMIT $4`, parent, a.vertical, likeSafe(a.q), a.limit)
	if err != nil {
		return nil, err
	}
	n, err := s.counts(ctx, a, "category")
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Item, error) {
		var it Item
		err := row.Scan(&it.ID, &it.Label, &it.Sub, &it.HasChildren)
		it.Count = intp(n[it.ID])
		return it, err
	})
}

func (s *Service) lookupBrands(ctx context.Context, a lookupArgs) ([]Item, error) {
	parent, _ := strconv.ParseInt(a.parent, 10, 64)
	rows, err := s.Pool.Query(ctx, `SELECT b.id::text, b.name, b.is_verified FROM brands b
		WHERE ($3 = '' OR b.name ILIKE '%' || $3 || '%') AND EXISTS (SELECT 1 FROM products p JOIN categories c ON c.id = p.category_id
			WHERE p.brand_id = b.id AND p.status = 'approved' AND ($1 = '' OR c.service_key = $1) AND ($2 = 0 OR c.id = $2 OR c.parent_id = $2))
		ORDER BY b.name LIMIT $4`, a.vertical, parent, likeSafe(a.q), a.limit)
	if err != nil {
		return nil, err
	}
	n, err := s.counts(ctx, a, "brand")
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Item, error) {
		var it Item
		var verified bool
		err := row.Scan(&it.ID, &it.Label, &verified)
		if verified {
			it.Sub = "verified"
		}
		it.Count = intp(n[it.ID])
		return it, err
	})
	sortByCount(out)
	return out, err
}

func (s *Service) lookupTags(ctx context.Context, a lookupArgs) ([]Item, error) {
	rows, err := s.Pool.Query(ctx, `SELECT slug, label_en, kind FROM tags WHERE is_active AND ($1 = '' OR slug LIKE '%' || lower($1) || '%' OR label_en ILIKE '%' || $1 || '%')
		AND ($2 = '' OR service_key IS NULL OR service_key = $2) ORDER BY slug LIMIT $3`, likeSafe(a.q), a.vertical, a.limit)
	if err != nil {
		return nil, err
	}
	n, err := s.counts(ctx, a, "tag")
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Item, error) {
		var it Item
		err := row.Scan(&it.ID, &it.Label, &it.Sub)
		it.Label = "#" + it.ID + " · " + it.Label
		it.Count = intp(n[it.ID])
		return it, err
	})
	sortByCount(out)
	return out, err
}

func (s *Service) lookupStores(ctx context.Context, a lookupArgs) ([]Item, error) {
	args := []any{a.vertical, likeSafe(a.q), a.limit, a.store}
	near, order := "", "st.name"
	if a.near {
		args = append(args, a.lat, a.lng)
		near = ` AND ST_DWithin(st.location, ST_SetSRID(ST_MakePoint($6, $5), 4326)::geography, st.delivery_radius_m)`
		order = `ST_Distance(st.location, ST_SetSRID(ST_MakePoint($6, $5), 4326)::geography)`
	}
	rows, err := s.Pool.Query(ctx, `SELECT st.id::text, st.name, coalesce((SELECT string_agg(ss.service_key, ', ' ORDER BY ss.service_key) FROM store_services ss
			JOIN services sv ON sv.key = ss.service_key AND sv.status <> 'off' WHERE ss.store_id = st.id), '')
		FROM stores st WHERE st.status = 'approved' AND ($1 = '' OR EXISTS (SELECT 1 FROM store_services ss WHERE ss.store_id = st.id AND ss.service_key = $1))
		AND ($2 = '' OR st.name ILIKE '%' || $2 || '%') AND ($4 = '' OR st.id::text = $4)`+near+` ORDER BY `+order+` LIMIT $3`, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Item, error) {
		var it Item
		return it, row.Scan(&it.ID, &it.Label, &it.Sub)
	})
}

func (s *Service) lookupCampaigns(ctx context.Context, a lookupArgs) ([]Item, error) {
	rows, err := s.Pool.Query(ctx, `SELECT slug, name, starts_at, ends_at FROM campaigns WHERE status = 'approved' AND ends_at > now()
		AND ($1 = '' OR name ILIKE '%' || $1 || '%') ORDER BY starts_at LIMIT $2`, likeSafe(a.q), a.limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Item, error) {
		var it Item
		var from, to time.Time
		err := row.Scan(&it.ID, &it.Label, &from, &to)
		if from.After(time.Now()) {
			it.Sub = "from " + from.In(india).Format("2 Jan")
		} else {
			it.Sub = "live till " + to.In(india).Format("2 Jan")
		}
		return it, err
	})
}

var ruleLabels = map[string]string{"newest": "Newest", "on_promotion": "On offer", "top_discount": "Top discount", "bestsellers": "Bestsellers",
	"buy_again": "Buy again (per customer)", "low_price": "Low price", "back_in_stock": "Back in stock", "clearance": "Clearance",
	"trending": "Trending", "bought_together": "Bought together", "for_you": "For you (per customer)", "similar": "Similar products", "ending_soon": "Ending soon (offers ending in 48 hours)"}

func (s *Service) lookupRules(ctx context.Context, a lookupArgs) ([]Item, error) {
	var here catalog.Here
	var err error
	if a.near {
		if here, err = s.Shop.HereAt(ctx, a.lat, a.lng, ""); err != nil {
			return nil, err
		}
	}
	out := []Item{}
	for _, rule := range DynamicRules {
		it := Item{ID: rule, Label: ruleLabels[rule]}
		if a.near && rule != "buy_again" && rule != "for_you" && rule != "bought_together" && rule != "similar" {
			n, err := s.Shop.Count(ctx, here, catalog.Query{Rule: rule, ServiceKey: a.vertical, BackInStockDays: backInStockDays},
				listing.Params{Sort: catalog.RuleSort(rule), InStock: true})
			if err != nil {
				return nil, err
			}
			it.Count = intp(n)
		}
		out = append(out, it)
	}
	return out, nil
}

func (s *Service) lookupSorts(ctx context.Context, a lookupArgs) ([]Item, error) {
	var allowed []string
	if id, _ := strconv.ParseInt(a.parent, 10, 64); id > 0 {
		cat, ok, err := s.Catalog.CategoryByID(ctx, id)
		if err != nil {
			return nil, err
		}
		if ok {
			allowed = cat.Config.Sorts
		}
	}
	out := []Item{{ID: "position", Label: "Hand-picked order"}}
	for _, so := range services.Sorts {
		if len(allowed) == 0 || slices.Contains(allowed, so.Key) {
			out = append(out, Item{ID: so.Key, Label: so.LabelEN})
		}
	}
	return out, nil
}

func (s *Service) lookupFacets(ctx context.Context, a lookupArgs) ([]Item, error) {
	id, _ := strconv.ParseInt(a.parent, 10, 64)
	if id <= 0 {
		return []Item{}, nil
	}
	cat, ok, err := s.Catalog.CategoryByID(ctx, id)
	if err != nil || !ok {
		return []Item{}, err
	}
	out := []Item{}
	for _, t := range catalog.Templates {
		if t.Key != cat.Config.SpecTemplate {
			continue
		}
		for _, f := range t.Fields {
			if len(f.Options) > 0 {
				out = append(out, Item{ID: f.Key, Label: f.Label, Sub: strings.Join(f.Options, ", ")})
			}
		}
	}
	return out, nil
}

func (s *Service) lookupProducts(ctx context.Context, a lookupArgs) ([]Item, error) {
	parent, _ := strconv.ParseInt(a.parent, 10, 64)
	rows, err := s.Pool.Query(ctx, `SELECT p.id::text, p.name, p.unit_label, coalesce(p.image_ids[1], ''),
		(SELECT min(o.price_paise) FROM offers o WHERE o.product_id = p.id AND o.is_active AND ($5 = '' OR o.store_id::text = $5))
		FROM products p JOIN categories c ON c.id = p.category_id
		WHERE p.status = 'approved' AND ($1 = '' OR c.service_key = $1) AND ($2 = 0 OR c.id = $2 OR c.parent_id = $2)
		AND ($3 = '' OR p.name ILIKE '%' || $3 || '%')
		AND ($5 = '' OR EXISTS (SELECT 1 FROM offers so WHERE so.product_id = p.id AND so.store_id::text = $5 AND so.is_active))
		ORDER BY p.name LIMIT $4`, a.vertical, parent, likeSafe(a.q), a.limit, a.store)
	if err != nil {
		return nil, err
	}
	type prod struct {
		it    Item
		image string
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (prod, error) {
		var p prod
		var unit string
		var price *int64
		err := row.Scan(&p.it.ID, &p.it.Label, &unit, &p.image, &price)
		parts := []string{}
		if unit != "" {
			parts = append(parts, unit)
		}
		if price != nil {
			parts = append(parts, formatRupees(*price))
		}
		p.it.Sub = strings.Join(parts, " · ")
		return p, err
	})
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for _, p := range list {
		if p.image != "" {
			ids = append(ids, p.image)
		}
	}
	views := map[string]*media.View{}
	if s.Media != nil && len(ids) > 0 {
		if views, err = s.Media.Cards(ctx, s.Pool, ids); err != nil {
			return nil, err
		}
	}
	out := make([]Item, 0, len(list))
	for _, p := range list {
		p.it.Image = views[p.image]
		out = append(out, p.it)
	}
	return out, nil
}

func (s *Service) lookupOffers(ctx context.Context, a lookupArgs) ([]Item, error) {
	rows, err := s.Pool.Query(ctx, `SELECT id::text, title, code FROM coupons WHERE is_active AND starts_at <= now() AND ends_at > now()
		AND ($1 = '' OR cardinality(service_keys) = 0 OR $1 = ANY(service_keys)) ORDER BY ends_at LIMIT $2`, a.vertical, a.limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Item, error) {
		var it Item
		return it, row.Scan(&it.ID, &it.Label, &it.Sub)
	})
}

func (s *Service) lookupProviders(ctx context.Context, a lookupArgs) ([]Item, error) {
	if a.vertical == "" {
		return []Item{}, nil
	}
	args := []any{a.vertical, a.limit}
	near := ""
	if a.near {
		args = append(args, a.lat, a.lng)
		near = ` AND ST_DWithin(st.location, ST_SetSRID(ST_MakePoint($4, $3), 4326)::geography, st.delivery_radius_m)`
	}
	rows, err := s.Pool.Query(ctx, `SELECT DISTINCT st.id::text, st.name, st.rating_avg_x100 FROM stores st
		JOIN service_items i ON i.store_id = st.id AND i.is_active JOIN categories c ON c.id = i.category_id AND c.is_active AND c.service_key = $1
		WHERE st.status = 'approved'`+near+` ORDER BY st.rating_avg_x100 DESC LIMIT $2`, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Item, error) {
		var it Item
		var rating int
		err := row.Scan(&it.ID, &it.Label, &rating)
		if rating > 0 {
			it.Sub = fmt.Sprintf("%d.%d★", rating/100, rating%100/10)
		}
		return it, err
	})
}

func (s *Service) lookupPlaces(ctx context.Context, a lookupArgs) ([]Item, error) {
	// Zones with stores that can sell come first (the Studio previews the first one by default);
	// the city is in the label, as zone names repeat across cities ("Central").
	sql := `SELECT z.id::text, z.name || coalesce(' · ' || ci.name, ''), ST_Y(ST_Centroid(z.area::geometry)), ST_X(ST_Centroid(z.area::geometry))
		FROM zones z LEFT JOIN cities ci ON ci.id = z.city_id
		WHERE z.is_active AND ($1 = '' OR z.city_id::text = $1)
		ORDER BY (SELECT count(*) FROM stores s WHERE s.zone_id = z.id AND s.can_sell AND NOT s.is_synthetic) DESC, z.name
		LIMIT $2`
	args := []any{a.parent, a.limit}
	if a.kind == "city" {
		sql = `SELECT ci.id::text, ci.name, coalesce(ST_Y(ST_Centroid(ST_Collect(z.area::geometry))), 0), coalesce(ST_X(ST_Centroid(ST_Collect(z.area::geometry))), 0)
			FROM cities ci LEFT JOIN zones z ON z.city_id = ci.id AND z.is_active WHERE ci.is_active GROUP BY ci.id ORDER BY ci.name LIMIT $1`
		args = []any{a.limit}
	}
	rows, err := s.Pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Item, error) {
		var it Item
		var lat, lng float64
		err := row.Scan(&it.ID, &it.Label, &lat, &lng)
		it.Sub = fmt.Sprintf("%.6f,%.6f", lat, lng)
		return it, err
	})
}

// sortByCount puts the items with the most products first (stable).
func sortByCount(items []Item) {
	slices.SortStableFunc(items, func(a, b Item) int {
		ca, cb := 0, 0
		if a.Count != nil {
			ca = *a.Count
		}
		if b.Count != nil {
			cb = *b.Count
		}
		return cb - ca
	})
}

// likeSafe removes LIKE wildcards from typed search text.
func likeSafe(s string) string {
	return strings.NewReplacer("%", "", "_", "", `\`, "").Replace(s)
}

// formatRupees shows paise as rupees with Indian grouping (₹1,29,999 or ₹149.50); for labels only.
func formatRupees(paise int64) string {
	neg := paise < 0
	if neg {
		paise = -paise
	}
	r, p := paise/100, paise%100
	s := strconv.FormatInt(r, 10)
	if len(s) > 3 {
		head, tail := s[:len(s)-3], s[len(s)-3:]
		var parts []string
		for len(head) > 2 {
			parts = append([]string{head[len(head)-2:]}, parts...)
			head = head[:len(head)-2]
		}
		if head != "" {
			parts = append([]string{head}, parts...)
		}
		s = strings.Join(parts, ",") + "," + tail
	}
	out := "₹" + s
	if p > 0 {
		out += fmt.Sprintf(".%02d", p)
	}
	if neg {
		out = "−" + out
	}
	return out
}
