package merch

import (
	"net/http"
	"sort"
	"time"

	"hyperlocall/internal/httpx"
	"hyperlocall/internal/listing"
	"hyperlocall/internal/services"
)

// zoneOffers answers GET /v1/offers/zone?lat=&lng=: every live deal near the customer, grouped by
// store, brand and category, with the deals themselves. Only goods in stock, in visible services,
// from stores that deliver here; every store is named with its seller.
func (s *Service) zoneOffers(w http.ResponseWriter, r *http.Request) {
	v, err := s.look(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	lat, lng := v.here.Point()
	rows, err := s.Pool.Query(r.Context(), `SELECT o.store_id::text, st.name, CASE WHEN pa.legal_name <> '' THEN pa.legal_name ELSE pa.display_name END,
		p.brand_id, coalesce(b.name, ''), c.id, c.name_en, `+listing.PromoSQL+`::text, pm.title_en, pm.kind, pm.ends_at, `+listing.DiscountSQL+`
		FROM offers o JOIN stores st ON st.id = o.store_id JOIN partners pa ON pa.id = st.partner_id LEFT JOIN stock sk ON sk.offer_id = o.id
		JOIN products p ON p.id = o.product_id LEFT JOIN brands b ON b.id = p.brand_id JOIN categories c ON c.id = p.category_id`+listing.FactsJoin+`
		JOIN promotions pm ON pm.id = `+listing.PromoSQL+`
		WHERE o.is_active AND st.can_sell AND p.status = 'approved' AND c.is_active AND c.service_key = ANY($3)
		AND ST_DWithin(st.location, ST_SetSRID(ST_MakePoint($2, $1), 4326)::geography, st.delivery_radius_m)
		AND `+services.StoreAllowedSQL("st", "c.service_key")+` AND `+listing.FreeSQL+` > 0
		LIMIT 3000`, lat, lng, v.here.Visible())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	type group struct {
		ID       any    `json:"id"`
		Name     string `json:"name"`
		Seller   string `json:"seller_name,omitempty"`
		Deals    int    `json:"deals"`
		BestBP   int    `json:"best_discount_bp"`
		promoIDs map[string]bool
	}
	stores, brands, cats := map[string]*group{}, map[int64]*group{}, map[int64]*group{}
	type deal struct {
		ID     string    `json:"id"`
		Title  string    `json:"title"`
		Kind   string    `json:"kind"`
		EndsAt time.Time `json:"ends_at"`
		Items  int       `json:"items"`
	}
	deals := map[string]*deal{}
	add := func(g *group, disc int) {
		g.Deals++
		g.BestBP = max(g.BestBP, disc)
	}
	for rows.Next() {
		var storeID, storeName, seller, brandName, catName, promoID, title, kind string
		var brandID *int64
		var catID int64
		var ends time.Time
		var disc int
		if err := rows.Scan(&storeID, &storeName, &seller, &brandID, &brandName, &catID, &catName, &promoID, &title, &kind, &ends, &disc); err != nil {
			rows.Close()
			httpx.WriteError(w, r, err)
			return
		}
		if stores[storeID] == nil {
			stores[storeID] = &group{ID: storeID, Name: storeName, Seller: seller}
		}
		add(stores[storeID], disc)
		if brandID != nil {
			if brands[*brandID] == nil {
				brands[*brandID] = &group{ID: *brandID, Name: brandName}
			}
			add(brands[*brandID], disc)
		}
		if cats[catID] == nil {
			cats[catID] = &group{ID: catID, Name: catName}
		}
		add(cats[catID], disc)
		if deals[promoID] == nil {
			deals[promoID] = &deal{ID: promoID, Title: title, Kind: kind, EndsAt: ends}
		}
		deals[promoID].Items++
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list := func(m []*group) []*group {
		sort.Slice(m, func(i, j int) bool {
			if m[i].BestBP != m[j].BestBP {
				return m[i].BestBP > m[j].BestBP
			}
			return m[i].Deals > m[j].Deals
		})
		if len(m) > 50 {
			m = m[:50]
		}
		return m
	}
	var sl, bl, cl []*group
	for _, g := range stores {
		sl = append(sl, g)
	}
	for _, g := range brands {
		bl = append(bl, g)
	}
	for _, g := range cats {
		cl = append(cl, g)
	}
	var dl []*deal
	for _, d := range deals {
		dl = append(dl, d)
	}
	sort.Slice(dl, func(i, j int) bool { return dl[i].EndsAt.Before(dl[j].EndsAt) })
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"stores": orEmpty(list(sl)), "brands": orEmpty(list(bl)), "categories": orEmpty(list(cl)),
		"deals": orEmpty(dl)})
}
