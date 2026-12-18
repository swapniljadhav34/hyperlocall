package catalog

import (
	"context"
	"hyperlocall/internal/media"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/listing"
	"hyperlocall/internal/partners"
	"hyperlocall/internal/services"
)

// lowStockShown is the stock level at and below which the real count is shown ("Only 3 left").
// Above it no count is shown: urgency comes only from real, low numbers (no dark patterns).
const lowStockShown = 5

// Offer is one seller's offer as the customer sees it. The seller is always named.
type Offer struct {
	OfferID    string `json:"offer_id"`
	StoreID    string `json:"store_id"`
	StoreName  string `json:"store_name"`
	SellerName string `json:"seller_name"`
	// PricePaise is the effective price: the store's price less the best automatic promotion.
	PricePaise int64 `json:"price_paise"`
	// ListPricePaise is the store's own price, sent only when a promotion lowers it.
	ListPricePaise int64  `json:"list_price_paise,omitempty"`
	MRPPaise       int64  `json:"mrp_paise"`
	DiscountBP     int64  `json:"discount_bp"`
	Condition      string `json:"condition"`
	Grade          string `json:"grade,omitempty"`
	GradeMeaning   string `json:"grade_meaning,omitempty"`
	BatteryHealth  *int   `json:"battery_health,omitempty"`
	MaxPerOrder    int    `json:"max_per_order"`
	InStock        bool   `json:"in_stock"`
	OnlyLeft       *int   `json:"only_left,omitempty"`
	DistanceM      int    `json:"distance_m"`
}

// where is the customer: a point plus what is visible there.
type where struct {
	lat, lng float64
	visible  []string // visible service keys
	phone    string
}

// locate reads ?lat=&lng= and works out the visible services (the visibility rule applies to every
// browse and search answer, so a hidden service never shows anywhere).
func (s *Service) locate(r *http.Request) (where, error) {
	lat, ok1 := httpx.QueryFloat(r, "lat")
	lng, ok2 := httpx.QueryFloat(r, "lng")
	if !ok1 || !ok2 || lat < -90 || lat > 90 || lng < -180 || lng > 180 {
		return where{}, httpx.BadRequest("location_required", "Send lat and lng.")
	}
	w := where{lat: lat, lng: lng, phone: s.callerPhone(r)}
	place, err := services.Locate(r.Context(), s.Pool, lat, lng)
	if err != nil {
		return w, err
	}
	list, err := s.Catalog.VisibleAt(r.Context(), place, w.phone)
	if err != nil {
		return w, err
	}
	for _, v := range list {
		w.visible = append(w.visible, v.Key)
	}
	return w, nil
}

// callerPhone returns the signed-in customer's phone ("" for visitors).
func (s *Service) callerPhone(r *http.Request) string {
	_, phone := s.caller(r)
	return phone
}

// caller returns the signed-in customer's id and phone ("", "" for visitors).
func (s *Service) caller(r *http.Request) (string, string) {
	raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || raw == "" {
		return "", ""
	}
	p, err := s.Tokens.Parse(raw)
	if err != nil || p.Kind != auth.KindCustomer {
		return "", ""
	}
	var phone *string
	_ = s.Pool.QueryRow(r.Context(), `SELECT phone FROM users WHERE id = $1 AND deleted_at IS NULL AND NOT is_blocked`, p.ID).Scan(&phone)
	if phone == nil {
		return "", ""
	}
	return p.ID, *phone
}

// CallerID returns the signed-in customer's id ("" for visitors), for packages building pages.
func (s *Service) CallerID(r *http.Request) string {
	id, _ := s.caller(r)
	return id
}

// offerColumns reads offers near a point ($1 lat, $2 lng) with their store, seller, effective price
// (after automatic promotions, see package listing), list price and free stock.
const offerColumns = `o.id, o.store_id, st.name, CASE WHEN pa.legal_name <> '' THEN pa.legal_name ELSE pa.display_name END,
	` + listing.PriceSQL + `, o.price_paise, o.mrp_paise, o.condition, o.grade, o.battery_health, o.max_per_order, coalesce(sk.on_hand - sk.held, 0),
	ST_Distance(st.location, ST_SetSRID(ST_MakePoint($2, $1), 4326)::geography)::int`

// offerJoins joins offers to their store, seller and stock, keeping only stores that can sell and
// reach the point.
const offerJoins = ` FROM offers o JOIN stores st ON st.id = o.store_id JOIN partners pa ON pa.id = st.partner_id
	LEFT JOIN stock sk ON sk.offer_id = o.id` + listing.FactsJoin + `
	WHERE o.is_active AND st.can_sell AND ST_DWithin(st.location, ST_SetSRID(ST_MakePoint($2, $1), 4326)::geography, st.delivery_radius_m)`

// scanOffer reads one Offer row.
func scanOffer(row pgx.CollectableRow) (Offer, error) {
	var o Offer
	var free int
	var base int64
	err := row.Scan(&o.OfferID, &o.StoreID, &o.StoreName, &o.SellerName, &o.PricePaise, &base, &o.MRPPaise, &o.Condition, &o.Grade,
		&o.BatteryHealth, &o.MaxPerOrder, &free, &o.DistanceM)
	if base > o.PricePaise {
		o.ListPricePaise = base
	}
	if o.MRPPaise > 0 {
		o.DiscountBP = (o.MRPPaise - o.PricePaise) * 10_000 / o.MRPPaise
	}
	o.InStock = free > 0
	if free > 0 && free <= lowStockShown {
		o.OnlyLeft = &free
	}
	o.GradeMeaning = GradeMeaning[o.Grade]
	return o, err
}

// serviceOf returns the service key of a category.
func (s *Service) serviceOf(ctx context.Context, categoryID int64) (services.Category, bool, error) {
	return s.Catalog.CategoryByID(ctx, categoryID)
}

// productPage returns one product with its specs, its variants and the sellers who deliver here.
func (s *Service) productPage(w http.ResponseWriter, r *http.Request) {
	at, err := s.locate(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	p, err := loadProduct(r.Context(), s.Pool, r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	cat, ok, err := s.serviceOf(r.Context(), p.CategoryID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if p.Status != "approved" || !ok || !cat.IsActive || !slices.Contains(at.visible, cat.ServiceKey) {
		httpx.WriteError(w, r, httpx.NotFound("This product is not available here."))
		return
	}
	rows, err := s.Pool.Query(r.Context(), `SELECT `+offerColumns+offerJoins+` AND o.product_id::text = $3 AND `+services.StoreAllowedSQL("st", "$4")+`
		ORDER BY o.condition, 5 LIMIT 20`, at.lat, at.lng, p.ID, cat.ServiceKey)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	offers, err := pgx.CollectRows(rows, scanOffer)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	variants := []map[string]any{}
	if p.StyleGroup != "" {
		// Each pack size carries its best price near the customer (paise, after automatic
		// promotions) and MRP, for the pack comparison table; both are absent when no store near
		// here sells it.
		vr, err := s.Pool.Query(r.Context(), `SELECT p2.id::text, p2.variant, p2.unit_label, best.price, best.mrp
			FROM products p2
			LEFT JOIN LATERAL (SELECT `+listing.PriceSQL+` AS price, o.mrp_paise AS mrp
				FROM offers o JOIN stores st ON st.id = o.store_id`+listing.FactsJoin+`
				WHERE o.product_id = p2.id AND o.is_active AND st.can_sell
				  AND ST_DWithin(st.location, ST_SetSRID(ST_MakePoint($4, $3), 4326)::geography, st.delivery_radius_m)
				ORDER BY 1 LIMIT 1) best ON true
			WHERE p2.style_group = $1 AND p2.status = 'approved' AND p2.id::text <> $2 LIMIT 50`,
			p.StyleGroup, p.ID, at.lat, at.lng)
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		variants, err = pgx.CollectRows(vr, func(row pgx.CollectableRow) (map[string]any, error) {
			var id, unit string
			var v map[string]string
			var price, mrp *int64
			err := row.Scan(&id, &v, &unit, &price, &mrp)
			out := map[string]any{"product_id": id, "variant": v, "unit_label": unit}
			if price != nil {
				out["price_paise"] = *price
			}
			if mrp != nil {
				out["mrp_paise"] = *mrp
			}
			return out, err
		})
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
	}
	licences, err := offerLicences(r.Context(), s.Pool, offers, cat.ServiceKey)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	// Label facts: for the product with its first (best) offer, and for each offer (expiry, MRP and
	// the seller's FSSAI number differ per seller).
	keys := []LabelKey{{ProductID: p.ID}}
	for _, o := range offers {
		keys = append(keys, LabelKey{ProductID: p.ID, OfferID: o.OfferID, StoreID: o.StoreID})
	}
	labels, err := LabelsFor(r.Context(), s.Pool, keys)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	label := labels[keys[0]]
	if len(offers) > 0 {
		label = labels[keys[1]]
	}
	offerLabels := map[string]LabelFacts{}
	for _, k := range keys[1:] {
		offerLabels[k.OfferID] = labels[k]
	}
	// The shape of the page follows the category's set-up (layout, returns, sales mode).
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"product": p, "specs": SpecRows(p.SpecTemplate, p.Specs), "offers": offers, "variants": variants, "licences": licences,
		// label is the legal pack facts with the best offer; offer_labels has them per offer id.
		"label": label, "offer_labels": offerLabels,
		// goods_class "chemical" makes the app show the pesticide/fertiliser safety notice.
		"goods_class": cat.Config.GoodsClass,
		// service_key tells the app which flow to open (Printing products open the print screen).
		"category": map[string]any{"id": cat.ID, "key": cat.Key, "service_key": cat.ServiceKey, "layout": cat.Config.Layout, "sales_mode": cat.Config.SalesMode,
			"return_window_hours": cat.Config.ReturnWindowHours, "return_condition": cat.Config.ReturnCondition,
			"prescription_required": cat.Config.PrescriptionRequired},
	})
}

// productLicenceKinds are the seller licences a product page shows per service (Garden & Farm
// shows its seed, fertiliser and pesticide dealer licences; Food its FSSAI; toys their BIS licence).
var productLicenceKinds = map[string][]string{
	"garden_farm":     {"seed_dealer", "fertiliser_dealer", "pesticide_dealer"},
	"food":            {"fssai"},
	"essentials":      {"fssai"},
	"stationery_toys": {"bis_toys"},
	"healthcare":      {"drug_licence"},
}

// offerLicences lists the verified, unexpired licences of the sellers in [offers] that matter for
// [serviceKey], each with the seller it belongs to. Only numbers are shown, never the documents.
func offerLicences(ctx context.Context, q db.Querier, offers []Offer, serviceKey string) ([]map[string]string, error) {
	kinds := productLicenceKinds[serviceKey]
	out := []map[string]string{}
	if len(kinds) == 0 || len(offers) == 0 {
		return out, nil
	}
	ids := make([]string, 0, len(offers))
	for _, o := range offers {
		ids = append(ids, o.StoreID)
	}
	rows, err := q.Query(ctx, `SELECT DISTINCT l.kind, l.number, st.id::text,
		CASE WHEN pa.legal_name <> '' THEN pa.legal_name ELSE pa.display_name END
		FROM partner_licences l JOIN stores st ON st.partner_id = l.partner_id AND (l.store_id IS NULL OR l.store_id = st.id)
		JOIN partners pa ON pa.id = st.partner_id
		WHERE st.id::text = ANY($1) AND l.kind = ANY($2) AND l.status = 'verified' AND (l.expires_on IS NULL OR l.expires_on > current_date)
		ORDER BY 1, 3 LIMIT 40`, ids, kinds)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]string, error) {
		var kind, number, store, seller string
		err := row.Scan(&kind, &number, &store, &seller)
		return map[string]string{"kind": kind, "number": number, "store_id": store, "seller": seller}, err
	})
}

// storePage returns a store's public details: name, rating, open now, licences and seller details.
func (s *Service) storePage(w http.ResponseWriter, r *http.Request) {
	st, err := partners.LoadStore(r.Context(), s.Pool, r.PathValue("id"))
	if err != nil || !st.CanSell {
		httpx.WriteError(w, r, httpx.NotFound("This store is not available."))
		return
	}
	// A store is shown only through a service the customer can see: with ?lat=&lng= the services
	// visible there; without, any service live (or testing for this phone). A store whose services
	// are all off answers exactly like an unknown one.
	if shown, err := s.storeShown(r, st.ID); err != nil || !shown {
		httpx.WriteError(w, r, httpx.NotFound("This store is not available."))
		return
	}
	var display, legal, gstin string
	var ratingX100, ratingCount int
	if err := s.Pool.QueryRow(r.Context(), `SELECT p.display_name, p.legal_name, coalesce(k.gstin, ''), s.rating_avg_x100, s.rating_count FROM stores s
		JOIN partners p ON p.id = s.partner_id LEFT JOIN partner_kyc k ON k.partner_id = p.id WHERE s.id = $1`, st.ID).
		Scan(&display, &legal, &gstin, &ratingX100, &ratingCount); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	lrows, err := s.Pool.Query(r.Context(), `SELECT kind, number FROM partner_licences WHERE partner_id = $1 AND status = 'verified'
		AND kind IN ('fssai','drug_licence','gst_registration','bis_toys') AND (expires_on IS NULL OR expires_on > current_date)`, st.PartnerID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	licences, err := pgx.CollectRows(lrows, func(row pgx.CollectableRow) (map[string]string, error) {
		var kind, number string
		err := row.Scan(&kind, &number)
		return map[string]string{"kind": kind, "number": number}, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	seller := legal
	if seller == "" {
		seller = display
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"store": map[string]any{
		"id": st.ID, "name": st.Name, "description": st.Description, "address": st.Address, "open_now": st.OpenNow,
		"takes_scheduled": st.TakesScheduled, "rating_avg_x100": ratingX100, "rating_count": ratingCount, "lat": st.Lat, "lng": st.Lng,
	}, "seller": map[string]string{"name": seller, "address": st.Address, "gstin": gstin}, "licences": licences})
}

// maxCardImages is how many photos a card carries for its swipeable image strip.
const maxCardImages = 4

// inlineImages fills each card's photos (the first as Image, up to maxCardImages as Images) in one
// query. Photos that are not ready are skipped.
func (s *Service) inlineImages(ctx context.Context, cards []Card) error {
	if s.Media == nil || len(cards) == 0 {
		return nil
	}
	ids := make([]string, 0, len(cards))
	for _, c := range cards {
		ids = append(ids, c.ImageIDs[:min(len(c.ImageIDs), maxCardImages)]...)
	}
	views, err := s.Media.Cards(ctx, s.Pool, ids)
	if err != nil {
		return err
	}
	for i := range cards {
		var ready []*media.View
		for _, id := range cards[i].ImageIDs[:min(len(cards[i].ImageIDs), maxCardImages)] {
			if v := views[id]; v != nil {
				ready = append(ready, v)
			}
		}
		if len(ready) > 0 {
			cards[i].Image = ready[0]
		}
		if len(ready) > 1 {
			cards[i].Images = ready
		}
	}
	return nil
}

// backslash is LIKE's escape character.
var backslash = string(rune(92))

// likeEscaper makes text safe inside a LIKE pattern: a typed backslash, % or _ is matched as itself.
var likeEscaper = strings.NewReplacer(backslash, backslash+backslash, "%", backslash+"%", "_", backslash+"_")

// itoaInt formats a small whole number for SQL placeholders and limits (never user text).
func itoaInt(n int) string { return strconv.Itoa(n) }

// storeGate keeps only offers of stores allowed to sell the category's service (a testing service
// limited to other stores never shows their goods).
var storeGate = services.StoreAllowedSQL("st", "c.service_key")

// storeShown reports whether a store may be shown to this caller: it must serve a service the
// caller can see (at ?lat=&lng= when sent) and be allowed to fulfil it (testing store lists).
func (s *Service) storeShown(r *http.Request, storeID string) (bool, error) {
	rows, err := s.Pool.Query(r.Context(), `SELECT service_key FROM store_services ss JOIN stores st ON st.id = ss.store_id
		WHERE ss.store_id::text = $1 AND `+services.StoreAllowedSQL("st", "ss.service_key"), storeID)
	if err != nil {
		return false, err
	}
	keys, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(keys) == 0 {
		return false, err
	}
	if r.URL.Query().Has("lat") {
		at, err := s.locate(r)
		if err != nil {
			return false, err
		}
		return slices.ContainsFunc(keys, func(k string) bool { return slices.Contains(at.visible, k) }), nil
	}
	phone := s.callerPhone(r)
	for _, k := range keys {
		if ok, err := s.Catalog.ShownToCustomerPhone(r.Context(), k, phone); err != nil || ok {
			return ok, err
		}
	}
	return false, nil
}

// listParams parses the sort, filters and page of a list request.
func listParams(r *http.Request, defaultSort string, allowed, facets []string) (listing.Params, error) {
	return listing.Parse(r.URL.Query(), defaultSort, allowed, facets)
}

// storeProducts lists a store's products on sale here (?category=, ?section= and the list
// parameters of package listing).
func (s *Service) storeProducts(w http.ResponseWriter, r *http.Request) {
	at, err := s.locate(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	q := Query{StoreID: r.PathValue("id"), CategoryID: int64(httpx.QueryInt(r, "category", 0, 0, 1<<31-1))}
	def := "popular"
	p, err := listParams(r, def, nil, nil)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	page, err := s.Cards(r.Context(), at, q, p)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, page)
}

// categoryProducts lists a category's products near the customer, sorted and filtered (package
// listing), with paid placements on the first page. In shop-wise mode it also lists the stores on
// the page (each store card shows its hero in the app).
func (s *Service) categoryProducts(w http.ResponseWriter, r *http.Request) {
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
	p, err := listParams(r, "popular", cat.Config.Sorts, facetKeys(cat))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	page, err := s.Cards(r.Context(), at, Query{CategoryID: id}, p)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	s.withAds(r.Context(), at, p, &page, SponsorRequest{Slot: "category", CategoryID: id})
	out := map[string]any{"category": cat, "products": page.Products, "next_cursor": page.NextCursor, "sort": page.Sort}
	if cat.Config.SalesMode == "shop_wise" || cat.Config.SalesMode == "mixed" {
		seen := map[string]bool{}
		stores := []map[string]string{}
		for _, c := range page.Products {
			if !seen[c.Offer.StoreID] {
				seen[c.Offer.StoreID] = true
				stores = append(stores, map[string]string{"store_id": c.Offer.StoreID, "store_name": c.Offer.StoreName, "seller_name": c.Offer.SellerName})
			}
		}
		out["stores"] = stores
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// search finds products near the customer by name or brand, forgiving typos and common Hinglish
// words (?q=). A #slug in the text (or ?tag=) narrows to that tag; "#monsoon" alone lists the tag.
// Hidden services never appear in results.
func (s *Service) search(w http.ResponseWriter, r *http.Request) {
	at, err := s.locate(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	q := strings.ToLower(strings.Join(strings.Fields(r.URL.Query().Get("q")), " "))
	if len(q) > 80 {
		q = ""
	}
	tag := strings.TrimPrefix(strings.ToLower(r.URL.Query().Get("tag")), "#")
	if m := tagInQuery.FindStringSubmatch(q); m != nil {
		tag = m[1]
	}
	text := strings.TrimSpace(strings.Join(strings.Fields(tagInQuery.ReplaceAllString(q, " ")), " "))
	if len([]rune(text)) < 2 {
		text = ""
	}
	if text == "" && tag == "" {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"products": []Card{}, "query": q, "sort": "relevance"})
		return
	}
	query := Query{Tag: tag}
	var means []string
	if text != "" {
		terms := []string{text}
		rows, err := s.Pool.Query(r.Context(), `SELECT DISTINCT m FROM (SELECT means AS m FROM search_synonyms WHERE term = $1 OR term = ANY(string_to_array($1, ' '))
			UNION ALL SELECT unnest(means) FROM search_words WHERE word = $1 OR word = ANY(string_to_array($1, ' '))) x`, text)
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		if means, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		terms = append(terms, means...)
		for i, t := range terms {
			terms[i] = likeEscaper.Replace(t) // a typed % or _ is a letter, not a wildcard
		}
		query.Terms = terms
	}
	def := "relevance"
	if text == "" {
		def = "popular"
	}
	values := r.URL.Query()
	values.Del("tag") // the tag is the query's own scope here
	p, err := listing.Parse(values, def, nil, nil)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	page, err := s.Cards(r.Context(), at, query, p)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if tag != "" && s.TagSearched != nil && p.Cursor == nil {
		s.TagSearched(r.Context(), tag)
	}
	req := SponsorRequest{Slot: "search", Tag: tag, Words: strings.Fields(text)}
	if text == "" {
		req.Slot = "tag"
	}
	s.withAds(r.Context(), at, p, &page, req)
	if means == nil {
		means = []string{}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"products": page.Products, "next_cursor": page.NextCursor, "sort": page.Sort,
		"query": q, "tag": tag, "also_searched": means})
}
