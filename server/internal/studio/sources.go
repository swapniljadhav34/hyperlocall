package studio

// Loaders for the data refs that are not product lists: category tiles, stores, coupons, bookable
// services and brands.

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/catalog"
	"hyperlocall/internal/listing"
	"hyperlocall/internal/media"
	"hyperlocall/internal/services"
)

// india is the time zone dates are shown in.
var india = func() *time.Location {
	if l, err := time.LoadLocation("Asia/Kolkata"); err == nil {
		return l
	}
	return time.FixedZone("IST", 5*3600+1800)
}()

// categoryTiles lists the active sub-categories of parent, or a vertical's top categories.
func (s *Service) categoryTiles(ctx context.Context, v *viewer, parent int64, picked []int64, vertical string, limit int) ([]TileData, error) {
	var rows pgx.Rows
	var err error
	if len(picked) > 0 {
		// A hand-made shelf: exactly these categories, in the order the admin put them.
		rows, err = s.Pool.Query(ctx, `SELECT c.id, c.name_en, c.service_key, coalesce(c.image_id::text, '') FROM categories c WHERE c.id = ANY($1) AND c.is_active
			ORDER BY array_position($1::bigint[], c.id) LIMIT $2`, picked, limit)
	} else if parent > 0 {
		rows, err = s.Pool.Query(ctx, `SELECT c.id, c.name_en, c.service_key, coalesce(c.image_id::text, '') FROM categories c WHERE c.parent_id = $1 AND c.is_active
			ORDER BY c.sort_order, c.id LIMIT $2`, parent, limit)
	} else {
		rows, err = s.Pool.Query(ctx, `SELECT c.id, c.name_en, c.service_key, coalesce(c.image_id::text, '') FROM categories c WHERE c.parent_id IS NULL AND c.is_active
			AND ($1 = '' OR c.service_key = $1) ORDER BY c.sort_order, c.id LIMIT $2`, vertical, limit)
	}
	if err != nil {
		return nil, err
	}
	type cat struct {
		id                int64
		name, serv, image string
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (cat, error) {
		var c cat
		return c, row.Scan(&c.id, &c.name, &c.serv, &c.image)
	})
	if err != nil {
		return nil, err
	}
	// A category's own picture (set in the admin console) comes first; dressTiles fills the rest
	// with a product photo.
	pics := map[string]*media.View{}
	if s.Media != nil {
		ids := []string{}
		for _, c := range list {
			if c.image != "" {
				ids = append(ids, c.image)
			}
		}
		if len(ids) > 0 {
			if got, err := s.Media.Cards(ctx, s.Pool, ids); err == nil {
				pics = got
			}
		}
	}
	out := []TileData{}
	for _, c := range list {
		if !v.Visible(c.serv) {
			continue // an off or hidden service never shows
		}
		id := strconv.FormatInt(c.id, 10)
		out = append(out, TileData{ID: id, Title: c.name, Image: pics[c.image], Link: "/categories/" + id})
	}
	s.dressTiles(ctx, v, out)
	return out, nil
}

// tilesToDress caps how many tiles get a picture and badge (one small list query each).
const tilesToDress = 12

// dressTiles gives category tiles what a shopper expects to see: the photo of a product the
// category has here (the best deal first), and "Up to N% OFF" from the real deals here.
// Categories have no picture of their own, so without this every tile was text only. A tile
// whose category sells nothing here stays as it is. Failures leave the tile plain.
func (s *Service) dressTiles(ctx context.Context, v *viewer, tiles []TileData) {
	if s.Shop == nil || len(tiles) == 0 {
		return
	}
	n := min(len(tiles), tilesToDress)
	ids := make([]int64, 0, n)
	for _, t := range tiles[:n] {
		if id, err := strconv.ParseInt(t.ID, 10, 64); err == nil {
			ids = append(ids, id)
		}
	}
	// A tile stands for its category and the sub-categories under it.
	family := map[int64][]int64{}
	for _, id := range ids {
		family[id] = []int64{id}
	}
	rows, err := s.Pool.Query(ctx, `SELECT parent_id, id FROM categories WHERE parent_id = ANY($1) AND is_active`, ids)
	if err == nil {
		for rows.Next() {
			var parent, id int64
			if rows.Scan(&parent, &id) == nil {
				family[parent] = append(family[parent], id)
			}
		}
		rows.Close()
	}
	here := v.Here()
	for i := range tiles[:n] {
		id, err := strconv.ParseInt(tiles[i].ID, 10, 64)
		if err != nil {
			continue
		}
		pg, err := s.Shop.Cards(ctx, here, catalog.Query{CategoryIDs: family[id]},
			listing.Params{Sort: "discount", InStock: true, Limit: 6})
		if err != nil || len(pg.Products) == 0 {
			continue
		}
		if tiles[i].Image == nil {
			for _, c := range pg.Products {
				if c.Image != nil {
					tiles[i].Image = c.Image
					break
				}
			}
		}
		// Sorted by discount, the first card has the best deal here.
		if pct := pg.Products[0].Offer.DiscountBP / 100; pct >= 5 && tiles[i].Tag == "" {
			tiles[i].Tag = fmt.Sprintf("Up to %d%% OFF", pct)
		}
	}
}

// NearbyStores lists stores that deliver to the point in a vertical ("" = any visible one), nearest
// first, mapped for store cards. With ids (hand-picked in the Studio) only those stores show, in
// the picked order, and still only when they deliver to the point.
func (s *Service) NearbyStores(ctx context.Context, v *viewer, vertical string, ids []string, limit int) ([]StoreData, error) {
	picked := []string{}
	for _, id := range ids {
		if uuidRe.MatchString(id) {
			picked = append(picked, id)
		}
	}
	if len(ids) > 0 && len(picked) == 0 {
		return []StoreData{}, nil
	}
	lat, lng := v.Here().Point()
	keys := v.Here().Visible()
	if vertical != "" {
		if !v.Visible(vertical) {
			return []StoreData{}, nil
		}
		keys = []string{vertical}
	}
	rows, err := s.Pool.Query(ctx, `SELECT st.id::text, st.name, st.rating_avg_x100, st.rating_count,
		round(ST_Distance(st.location, ST_SetSRID(ST_MakePoint($2, $1), 4326)::geography))::int, left(st.description, 80)
		FROM stores st WHERE st.can_sell
		AND EXISTS (SELECT 1 FROM store_services ss WHERE ss.store_id = st.id AND ss.service_key = ANY($3) AND `+services.StoreAllowedSQL("st", "ss.service_key")+`)
		AND ST_DWithin(st.location, ST_SetSRID(ST_MakePoint($2, $1), 4326)::geography, st.delivery_radius_m)
		AND (cardinality($5::text[]) = 0 OR st.id::text = ANY($5))
		ORDER BY array_position($5::text[], st.id::text), 5 LIMIT $4`, lat, lng, keys, limit, picked)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (StoreData, error) {
		var d StoreData
		err := row.Scan(&d.ID, &d.Name, &d.RatingX100, &d.RatingCount, &d.DistanceM, &d.Tagline)
		d.Link = "/stores/" + d.ID
		return d, err
	})
}

// LiveOffers lists the coupons running now in the viewer's city, for services they can see.
func (s *Service) LiveOffers(ctx context.Context, v *viewer, limit int) ([]OfferData, error) {
	rows, err := s.Pool.Query(ctx, `SELECT id::text, code, title, min_cart_paise, new_customers_only, ends_at FROM coupons
		WHERE is_active AND starts_at <= now() AND ends_at > now()
		AND (cardinality(city_ids) = 0 OR $1 = ANY(city_ids)) AND (cardinality(service_keys) = 0 OR service_keys && $2)
		ORDER BY ends_at LIMIT $3`, v.CityID(), v.Here().Visible(), limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (OfferData, error) {
		var d OfferData
		var newOnly bool
		var ends time.Time
		err := row.Scan(&d.ID, &d.Code, &d.Title, &d.ThresholdPaise, &newOnly, &ends)
		d.Kind = "coupon"
		d.Terms = []string{"Valid till " + ends.In(india).Format("2 Jan")}
		if newOnly {
			d.Terms = append(d.Terms, "New customers only")
		}
		return d, err
	})
}

// BookableServices lists the services offered near the viewer in a vertical.
func (s *Service) BookableServices(ctx context.Context, v *viewer, vertical string, limit int) ([]ServiceData, error) {
	if vertical == "" || !v.Visible(vertical) {
		return []ServiceData{}, nil
	}
	lat, lng := v.Here().Point()
	rows, err := s.Pool.Query(ctx, `SELECT i.id::text, i.name, i.duration_minutes, i.price_paise, i.guarantee_days
		FROM service_items i JOIN stores st ON st.id = i.store_id JOIN categories c ON c.id = i.category_id AND c.is_active AND c.service_key = $3
		WHERE i.is_active AND st.can_sell AND `+services.StoreAllowedSQL("st", "$3")+`
		AND ST_DWithin(st.location, ST_SetSRID(ST_MakePoint($2, $1), 4326)::geography, st.delivery_radius_m)
		ORDER BY st.rating_avg_x100 DESC, i.price_paise LIMIT $4`, lat, lng, vertical, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (ServiceData, error) {
		var d ServiceData
		var guarantee int
		err := row.Scan(&d.ID, &d.Name, &d.DurationMin, &d.PricePaise, &guarantee)
		if guarantee > 0 {
			d.Warranty = fmt.Sprintf("%d days", guarantee)
		}
		d.Action = "book"
		return d, err
	})
}

// brandChips lists brands with approved products in the viewer's visible services (one vertical
// when given), hand-picked ones first in their order.
// brandChips lists brands with approved products in the visible verticals. A category page's slot
// passes its category, so the shelf shows only brands sold in that aisle (or its sub-aisles).
func (s *Service) brandChips(ctx context.Context, v *viewer, ids []int64, vertical string, category int64, limit int) ([]BrandData, error) {
	keys := v.VisibleKeys()
	if vertical != "" {
		if !v.Visible(vertical) {
			return []BrandData{}, nil
		}
		keys = []string{vertical}
	}
	if ids == nil {
		ids = []int64{}
	}
	rows, err := s.Pool.Query(ctx, `SELECT b.id::text, b.name FROM brands b
		WHERE (cardinality($1::bigint[]) = 0 OR b.id = ANY($1))
		AND EXISTS (SELECT 1 FROM products p JOIN categories c ON c.id = p.category_id
			WHERE p.brand_id = b.id AND p.status = 'approved' AND c.is_active AND c.service_key = ANY($2)
			AND ($4 = 0 OR c.id = $4 OR c.parent_id = $4))
		ORDER BY array_position($1::bigint[], b.id), b.is_verified DESC, b.name LIMIT $3`, ids, keys, limit, category)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (BrandData, error) {
		var d BrandData
		err := row.Scan(&d.ID, &d.Name)
		d.Link = "/brands/" + d.ID
		return d, err
	})
	if out == nil {
		out = []BrandData{}
	}
	return out, err
}
