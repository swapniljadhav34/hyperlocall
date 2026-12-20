package catalog

import (
	"context"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/httpx"
	"hyperlocall/internal/listing"
	"hyperlocall/internal/media"
	"hyperlocall/internal/services"
)

// Card is one product in a list, with its best offer here (the lowest effective price in stock).
type Card struct {
	ProductID string   `json:"product_id"`
	Name      string   `json:"name"`
	Brand     string   `json:"brand"`
	UnitLabel string   `json:"unit_label"`
	ImageIDs  []string `json:"-"`
	// Image is the first photo ready to show (CDN address, 320/1080 px copies, blurhash), so the app
	// needs no lookup per card. Absent when the product has no ready public photo.
	Image *media.View `json:"image,omitempty"`
	// Images are up to maxCardImages ready photos in the product's order (the first is Image), so a
	// card can swipe through them. Absent when there is at most one.
	Images  []*media.View `json:"images,omitempty"`
	Offer   Offer         `json:"best_offer"`
	Sellers int           `json:"sellers"`
	// Diet is the food veg mark ("Veg", "Non-veg", "Egg"); empty for anything that is not food.
	Diet string `json:"diet,omitempty"`
	// Promotion is the automatic deal behind the price, when there is one.
	Promotion *CardPromotion `json:"promotion,omitempty"`
	// StockNote is "Only 3 left" from real, low stock (or a deal's real cap); never invented.
	StockNote string `json:"stock_note,omitempty"`
	// Sponsored is always sent: true marks a paid placement, shown with AdLabel ("Ad").
	Sponsored bool   `json:"sponsored"`
	AdLabel   string `json:"ad_label,omitempty"`
	// AdToken is sent back with the ad's view and click events (signed by package ads).
	AdToken string `json:"ad_token,omitempty"`
	// Badge is a hand-set label on a hero item ("New", "Bestseller"); never a discount.
	Badge string `json:"badge,omitempty"`
	// RatingX100 is the product's visible review average x100 (from listing_facts; absent at 0).
	RatingX100 int `json:"rating_x100,omitempty"`
	// RatingCount is how many visible reviews make the average (absent at 0).
	RatingCount int `json:"rating_count,omitempty"`
	// GTIN is the pack barcode number (8, 12, 13 or 14 digits) when the catalogue has it.
	GTIN string `json:"gtin,omitempty"`
	// Label is the pack's legal facts (MRP, net quantity, expiry, origin, manufacturer, veg mark,
	// the seller's FSSAI number), always sent.
	Label LabelFacts `json:"label"`

	// k is the row's sort value, for the next page's cursor.
	k string
}

// CardPromotion is the deal shown on a card.
type CardPromotion struct {
	ID     string     `json:"id"`
	Title  string     `json:"title"`
	EndsAt *time.Time `json:"ends_at,omitempty"`
	// DealLeft is how many units a stock-capped deal still has (absent without a cap).
	DealLeft *int `json:"deal_left,omitempty"`
}

// Page is one page of a list.
type Page struct {
	Products   []Card `json:"products"`
	NextCursor string `json:"next_cursor,omitempty"`
	Sort       string `json:"sort"`
}

// Here is where the customer is: a point plus what is visible there. Get one with Locate.
type Here = where

// Visible returns the service keys visible here.
func (w where) Visible() []string { return w.visible }

// Point returns the latitude and longitude.
func (w where) Point() (float64, float64) { return w.lat, w.lng }

// Phone returns the signed-in customer's phone ("" for visitors).
func (w where) Phone() string { return w.phone }

// Locate reads ?lat=&lng= and works out the services visible there (for packages building lists).
func (s *Service) Locate(r *http.Request) (Here, error) { return s.locate(r) }

// Query is what a list covers. Every set field must match.
type Query struct {
	StoreID string
	// CategoryID keeps one category's products, its sub-categories' included.
	CategoryID int64
	// ServiceKey keeps one service's products (a service tab's page).
	ServiceKey string
	// ProductIDs is a hand-picked list; with sort "position" it keeps this order.
	ProductIDs []string
	Tag        string
	BrandID    int64
	// Terms are search words (already safe for LIKE); they make "relevance" meaningful.
	Terms []string
	// Rule is a section rule (newest, on_promotion, ending_soon, top_discount, bestsellers, buy_again,
	// low_price, back_in_stock, clearance).
	Rule string
	// UserID is the customer, for buy_again.
	UserID string
	// BackInStockDays is how recent a restock counts for back_in_stock.
	BackInStockDays int
	// ZoneID is the viewer's zone, for trending.
	ZoneID int64
	// UserHash is the viewer's hashed id, for for_you (empty when not personalised).
	UserHash string
	// PairOf are the products bought_together starts from (the product page, or cart lines).
	PairOf []string
	// CategoryIDs keeps products of any of these categories (for_you).
	CategoryIDs []int64
}

// RuleSort is the natural order of a section rule.
func RuleSort(rule string) string {
	switch rule {
	case "newest", "back_in_stock":
		return "newest"
	case "on_promotion", "ending_soon":
		return "on_promotion"
	case "top_discount", "clearance":
		return "discount"
	case "low_price":
		return "price_low"
	case "trending", "bought_together":
		return "position"
	default:
		return "popular"
	}
}

// cond is the query as SQL over o, p, c, st, b and f.
func (q Query) cond(a *listing.Args) string {
	conds := []string{"TRUE"}
	if q.StoreID != "" {
		conds = append(conds, `o.store_id::text = `+a.Add(q.StoreID))
	}
	if q.CategoryID > 0 {
		// A category covers its sub-categories too (a main category's page lists them all).
		id := a.Add(q.CategoryID)
		conds = append(conds, `(p.category_id = `+id+` OR p.category_id IN (SELECT sc.id FROM categories sc WHERE sc.parent_id = `+id+`))`)
	}
	if len(q.CategoryIDs) > 0 {
		conds = append(conds, `p.category_id = ANY(`+a.Add(q.CategoryIDs)+`::bigint[])`)
	}
	if q.ServiceKey != "" {
		conds = append(conds, `c.service_key = `+a.Add(q.ServiceKey))
	}
	if q.ProductIDs != nil {
		conds = append(conds, `p.id::text = ANY(`+a.Add(q.ProductIDs)+`::text[])`)
	}
	if q.Tag != "" {
		conds = append(conds, `EXISTS (SELECT 1 FROM product_tags pt JOIN tags tg ON tg.slug = pt.tag_slug
			WHERE pt.product_id = p.id AND pt.tag_slug = `+a.Add(q.Tag)+` AND tg.is_active)`)
	}
	if q.BrandID > 0 {
		conds = append(conds, `p.brand_id = `+a.Add(q.BrandID))
	}
	if len(q.Terms) > 0 {
		conds = append(conds, `EXISTS (SELECT 1 FROM unnest(`+a.Add(q.Terms)+`::text[]) t(term)
			WHERE lower(p.name) LIKE '%' || t.term || '%' OR lower(coalesce(b.name, '')) LIKE '%' || t.term || '%'
			   OR word_similarity(t.term, lower(p.name)) > 0.45)`)
	}
	switch q.Rule {
	case "on_promotion":
		conds = append(conds, listing.PromoSQL+` IS NOT NULL`)
	case "ending_soon":
		// Offers whose deal ends within two days: a live promotion with an end time soon.
		conds = append(conds, listing.PromoSQL+` IS NOT NULL AND f.promo_ends_at > now() AND f.promo_ends_at <= now() + interval '48 hours'`)
	case "top_discount":
		conds = append(conds, listing.DiscountSQL+` > 0`)
	case "bestsellers":
		conds = append(conds, `coalesce(f.sold_14d, 0) > 0`)
	case "back_in_stock":
		conds = append(conds, `f.back_in_stock_at > now() - make_interval(days => `+a.Add(max(q.BackInStockDays, 1))+`::int)`)
	case "clearance":
		conds = append(conds, `coalesce(f.near_expiry, false)`)
	case "buy_again":
		if q.UserID == "" {
			conds = append(conds, "FALSE")
		} else {
			conds = append(conds, `EXISTS (SELECT 1 FROM order_items oi JOIN orders od ON od.id = oi.order_id
				WHERE od.user_id::text = `+a.Add(q.UserID)+` AND od.status IN ('delivered','rated','settled') AND oi.product_id = p.id)`)
		}
	}
	return strings.Join(conds, " AND ")
}

// Cards lists one page of products for a query, sorted and filtered by p. Only approved products
// of visible services, from stores that can sell and deliver here, are listed.
func (s *Service) Cards(ctx context.Context, at Here, q Query, p listing.Params) (Page, error) {
	page := Page{Products: []Card{}, Sort: p.Sort}
	if len(at.visible) == 0 {
		return page, nil
	}
	forYou := q.Rule == "for_you"
	q, p, err := s.expandSmart(ctx, q, p)
	if err != nil {
		return page, err
	}
	a := &listing.Args{List: []any{at.lat, at.lng}}
	visible := a.Add(at.visible)
	cond := q.cond(a)
	filters := p.Where(a)
	rel, pos := "0", "0"
	if len(q.Terms) > 0 {
		rel = `(SELECT max(GREATEST(CASE WHEN lower(p.name) LIKE t.term || '%' THEN 1.0 WHEN lower(p.name) LIKE '%' || t.term || '%' THEN 0.8 ELSE 0 END,
			word_similarity(t.term, lower(p.name)))) FROM unnest(` + a.Add(q.Terms) + `::text[]) t(term))`
	}
	if q.ProductIDs != nil {
		pos = `coalesce(array_position(` + a.Add(q.ProductIDs) + `::text[], p.id::text), 0)`
	}
	after := p.AfterSQL(a)
	limit := p.Limit
	if limit <= 0 {
		limit = listing.DefaultLimit
	}
	dist := `ST_Distance(st.location, ST_SetSRID(ST_MakePoint($2, $1), 4326)::geography)::int`
	sql := `WITH cand AS (
		SELECT p.id AS pid, p.name AS pname, coalesce(b.name, '') AS bname, p.unit_label, p.image_ids, coalesce(p.gtin, '') AS gtin,
			o.id::text AS offer_id, o.store_id::text AS store_id, st.name AS store_name,
			CASE WHEN pa.legal_name <> '' THEN pa.legal_name ELSE pa.display_name END AS seller,
			o.price_paise AS base_price, o.mrp_paise, o.condition, o.grade, o.battery_health, o.max_per_order,
			` + listing.FreeSQL + ` AS free, ` + dist + ` AS dist, count(*) OVER w AS sellers, coalesce(p.specs ->> 'diet', '') AS diet,
			` + listing.PriceSQL + ` AS price, ` + listing.DiscountSQL + ` AS disc, ` + listing.PromoSQL + ` AS promo_id,
			pm.title_en AS promo_title, pm.ends_at AS promo_ends,
			CASE WHEN pm.stock_cap_units > 0 THEN pm.stock_cap_units - pm.units_used END AS deal_left,
			sum(coalesce(f.sold_14d, 0)) OVER w AS sold, min(` + listing.ListedSQL + `) OVER w AS listed,
			coalesce(f.rating_x100, 0) AS rating, coalesce(f.rating_count, 0) AS rating_n, ` + rel + ` AS rel, ` + pos + ` AS pos,
			row_number() OVER (PARTITION BY p.id ORDER BY (` + listing.FreeSQL + ` > 0) DESC, ` + listing.PriceSQL + `, ` + dist + `, o.id) AS rn
		FROM offers o JOIN stores st ON st.id = o.store_id JOIN partners pa ON pa.id = st.partner_id
		LEFT JOIN stock sk ON sk.offer_id = o.id
		JOIN products p ON p.id = o.product_id LEFT JOIN brands b ON b.id = p.brand_id JOIN categories c ON c.id = p.category_id
		` + listing.FactsJoin + `
		LEFT JOIN promotions pm ON pm.id = ` + listing.PromoSQL + `
		WHERE o.is_active AND st.can_sell AND ST_DWithin(st.location, ST_SetSRID(ST_MakePoint($2, $1), 4326)::geography, st.delivery_radius_m)
		AND ` + storeGate + ` AND p.status = 'approved' AND c.is_active AND c.service_key = ANY(` + visible + `)
		AND ` + cond + ` AND ` + filters + `
		WINDOW w AS (PARTITION BY p.id)
	), best AS (SELECT *, ` + p.KeySQL() + ` AS k FROM cand WHERE rn = 1)
	SELECT pid::text, pname, bname, unit_label, image_ids, offer_id, store_id, store_name, seller, base_price, mrp_paise, condition, grade,
		battery_health, max_per_order, free, dist, sellers, diet, price, disc, promo_id::text, promo_title, promo_ends, deal_left, rating, rating_n, gtin, k::text AS cursor_k
	FROM best WHERE ` + after + ` ORDER BY ` + p.OrderSQL() + ` LIMIT ` + itoaInt(limit+1)
	rows, err := s.Pool.Query(ctx, sql, a.List...)
	if err != nil {
		return page, err
	}
	cards, err := pgx.CollectRows(rows, scanCard)
	if err != nil {
		return page, err
	}
	if len(cards) > limit {
		last := cards[limit-1]
		page.NextCursor = listing.Next(true, last.k, last.ProductID)
		cards = cards[:limit]
	}
	if cards != nil {
		page.Products = cards
	}
	if forYou {
		page.Products = SpreadBrands(page.Products, 2)
	}
	if err := s.inlineImages(ctx, page.Products); err != nil {
		return page, err
	}
	return page, AttachLabels(ctx, s.Pool, page.Products)
}

// countCap is the most Count ever reports (a "10000+" list needs no exact number).
const countCap = 10000

// Count is how many products Cards would list for q and p across every page, capped at 10000.
func (s *Service) Count(ctx context.Context, at Here, q Query, p listing.Params) (int, error) {
	if len(at.visible) == 0 {
		return 0, nil
	}
	q, p, err := s.expandSmart(ctx, q, p)
	if err != nil {
		return 0, err
	}
	a := &listing.Args{List: []any{at.lat, at.lng}}
	visible := a.Add(at.visible)
	cond := q.cond(a)
	filters := p.Where(a)
	var n int
	err = s.Pool.QueryRow(ctx, `SELECT count(*) FROM (SELECT DISTINCT p.id
		FROM offers o JOIN stores st ON st.id = o.store_id JOIN partners pa ON pa.id = st.partner_id
		LEFT JOIN stock sk ON sk.offer_id = o.id
		JOIN products p ON p.id = o.product_id LEFT JOIN brands b ON b.id = p.brand_id JOIN categories c ON c.id = p.category_id
		`+listing.FactsJoin+`
		WHERE o.is_active AND st.can_sell AND ST_DWithin(st.location, ST_SetSRID(ST_MakePoint($2, $1), 4326)::geography, st.delivery_radius_m)
		AND `+storeGate+` AND p.status = 'approved' AND c.is_active AND c.service_key = ANY(`+visible+`)
		AND `+cond+` AND `+filters+` LIMIT `+itoaInt(countCap)+`) x`, a.List...).Scan(&n)
	return n, err
}

// HereAt works out what is visible at a point for a caller's phone ("" for a visitor), without a
// request (the Studio previews a page at a chosen point).
func (s *Service) HereAt(ctx context.Context, lat, lng float64, phone string) (Here, error) {
	w := where{lat: lat, lng: lng, phone: phone}
	place, err := services.Locate(ctx, s.Pool, lat, lng)
	if err != nil {
		return w, err
	}
	list, err := s.Catalog.VisibleAt(ctx, place, phone)
	if err != nil {
		return w, err
	}
	for _, v := range list {
		w.visible = append(w.visible, v.Key)
	}
	return w, nil
}

// scanCard reads one row of Cards.
func scanCard(row pgx.CollectableRow) (Card, error) {
	var c Card
	var free int
	var base int64
	var disc int
	var promoID, promoTitle *string
	var promoEnds *time.Time
	var dealLeft *int
	o := &c.Offer
	err := row.Scan(&c.ProductID, &c.Name, &c.Brand, &c.UnitLabel, &c.ImageIDs, &o.OfferID, &o.StoreID, &o.StoreName, &o.SellerName,
		&base, &o.MRPPaise, &o.Condition, &o.Grade, &o.BatteryHealth, &o.MaxPerOrder, &free, &o.DistanceM, &c.Sellers, &c.Diet,
		&o.PricePaise, &disc, &promoID, &promoTitle, &promoEnds, &dealLeft, &c.RatingX100, &c.RatingCount, &c.GTIN, &c.k)
	if err != nil {
		return c, err
	}
	o.DiscountBP = int64(disc)
	if base > o.PricePaise {
		o.ListPricePaise = base
	}
	o.InStock = free > 0
	o.GradeMeaning = GradeMeaning[o.Grade]
	if free > 0 && free <= lowStockShown {
		o.OnlyLeft = &free
		c.StockNote = "Only " + itoaInt(free) + " left"
	}
	if promoID != nil && promoTitle != nil {
		c.Promotion = &CardPromotion{ID: *promoID, Title: *promoTitle, EndsAt: promoEnds, DealLeft: dealLeft}
		if dealLeft != nil && *dealLeft > 0 && *dealLeft <= lowStockShown && (o.OnlyLeft == nil || *dealLeft < free) {
			c.StockNote = "Only " + itoaInt(*dealLeft) + " left at this price"
		}
	}
	return c, nil
}

// SponsorRequest asks package ads for paid placements on a list.
type SponsorRequest struct {
	// Slot is "category", "search" or "tag".
	Slot       string
	Lat, Lng   float64
	Visible    []string
	CategoryID int64
	Tag        string
	// Words are the searched words (search only).
	Words []string
	// Max is the most placements this page may carry.
	Max int
}

// Sponsored is one paid placement: a product (from the advertising store, when it is a store).
type Sponsored struct {
	ProductID string
	StoreID   string
	Token     string
}

// withAds puts paid placements at the top of a list's first page (positions 1 and 6), each labelled
// "Ad". An ad only shows a product in stock here, in a visible service, at its normal price.
func (s *Service) withAds(ctx context.Context, at Here, p listing.Params, page *Page, req SponsorRequest) {
	if s.Sponsor == nil || s.Settings == nil || p.Cursor != nil || len(page.Products) == 0 {
		return
	}
	req.Max = int(s.Settings.Int("merch.max_sponsored_per_page")) * max(p.Limit, 1) / 24
	if req.Max <= 0 {
		return
	}
	lat, lng := at.Point()
	req.Lat, req.Lng, req.Visible = lat, lng, at.visible
	ads, err := s.Sponsor(ctx, req)
	if err != nil || len(ads) == 0 {
		return
	}
	slots := []int{0, 5, 11, 17}
	placed := 0
	for _, ad := range ads {
		if placed >= req.Max || placed >= len(slots) {
			break
		}
		one, err := s.Cards(ctx, at, Query{ProductIDs: []string{ad.ProductID}, StoreID: ad.StoreID}, listing.Params{Sort: "position", InStock: true, Limit: 1})
		if err != nil || len(one.Products) == 0 {
			continue
		}
		c := one.Products[0]
		c.Sponsored, c.AdLabel, c.AdToken = true, "Ad", ad.Token
		// The product shows once: the paid slot replaces its unpaid place on this page (the cursor
		// was already taken from the unpaid list, so paging is unchanged).
		page.Products = slices.DeleteFunc(page.Products, func(o Card) bool { return !o.Sponsored && o.ProductID == c.ProductID })
		i := min(slots[placed], len(page.Products))
		page.Products = slices.Insert(page.Products, i, c)
		placed++
	}
}

// FacetKeys are the spec filters a category offers (for packages building lists).
func FacetKeys(cat services.Category) []string { return facetKeys(cat) }

// facetKeys are the spec filters a category offers: its template's fields with a fixed list.
func facetKeys(cat services.Category) []string {
	var keys []string
	for _, t := range Templates {
		if t.Key != cat.Config.SpecTemplate {
			continue
		}
		for _, f := range t.Fields {
			if len(f.Options) > 0 {
				keys = append(keys, f.Key)
			}
		}
	}
	return keys
}

// tagInQuery finds a #slug in typed search text.
var tagInQuery = regexp.MustCompile(`#([a-z0-9_]{2,30})`)

// sortsPage answers GET /v1/categories/{id}/sorts: the sorts and filters offered in a category near
// the customer, with live counts. Clients draw their sort and filter sheets from it.
func (s *Service) sortsPage(w http.ResponseWriter, r *http.Request) {
	at, err := s.locate(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	id, err := httpx.PathInt64(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	cat, ok, err := s.Catalog.CategoryByID(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if !ok || !cat.IsActive || !slices.Contains(at.visible, cat.ServiceKey) {
		httpx.WriteError(w, r, httpx.NotFound("This category is not available here."))
		return
	}
	near := `FROM offers o JOIN stores st ON st.id = o.store_id LEFT JOIN stock sk ON sk.offer_id = o.id
		JOIN products p ON p.id = o.product_id LEFT JOIN brands b ON b.id = p.brand_id JOIN categories c ON c.id = p.category_id` + listing.FactsJoin + `
		WHERE o.is_active AND st.can_sell AND ST_DWithin(st.location, ST_SetSRID(ST_MakePoint($2, $1), 4326)::geography, st.delivery_radius_m)
		AND ` + storeGate + ` AND p.status = 'approved' AND p.category_id = $3 AND ` + listing.FreeSQL + ` > 0`
	var onPromo, veg, total int
	if err := s.Pool.QueryRow(r.Context(), `SELECT count(DISTINCT p.id) FILTER (WHERE `+listing.PromoSQL+` IS NOT NULL),
		count(DISTINCT p.id) FILTER (WHERE p.specs ->> 'diet' = 'Veg'), count(DISTINCT p.id) `+near, at.lat, at.lng, id).Scan(&onPromo, &veg, &total); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	rows, err := s.Pool.Query(r.Context(), `SELECT b.id, b.name, count(DISTINCT p.id) `+near+` AND b.id IS NOT NULL
		GROUP BY b.id, b.name ORDER BY 3 DESC, b.name LIMIT 30`, at.lat, at.lng, id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	brands, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var bid int64
		var name string
		var n int
		err := row.Scan(&bid, &name, &n)
		return map[string]any{"id": bid, "label": name, "count": n}, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	sorts := []map[string]any{}
	for _, st := range services.Sorts {
		if st.Key == "relevance" || (len(cat.Config.Sorts) > 0 && !slices.Contains(cat.Config.Sorts, st.Key)) {
			continue
		}
		item := map[string]any{"key": st.Key, "label": st.LabelEN, "label_hi": st.LabelHI, "label_mr": st.LabelMR}
		if st.Key == "on_promotion" {
			item["count"] = onPromo
		}
		sorts = append(sorts, item)
	}
	filters := []map[string]any{
		{"key": "brand", "options": brands},
		{"key": "min_discount_bp", "options": listing.DiscountSteps},
		{"key": "on_promotion", "count": onPromo},
		{"key": "price_min"}, {"key": "price_max"}, {"key": "new_days", "options": []int{7, 14, 30}},
	}
	if veg > 0 {
		filters = append(filters, map[string]any{"key": "veg", "count": veg})
	}
	for _, t := range Templates {
		if t.Key != cat.Config.SpecTemplate {
			continue
		}
		for _, f := range t.Fields {
			if len(f.Options) > 0 {
				filters = append(filters, map[string]any{"key": f.Key, "label": f.Label, "options": f.Options})
			}
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"sorts": sorts, "filters": filters, "default_sort": "popular", "total": total})
}
