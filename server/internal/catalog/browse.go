package catalog

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/media"
	"hyperlocall/internal/partners"
	"hyperlocall/internal/services"
)

// lowStockShown is the stock level at and below which the real count is shown ("Only 3 left").
// Above it no count is shown: urgency comes only from real, low numbers (no dark patterns).
const lowStockShown = 5

// Offer is one seller's offer as the customer sees it. The seller is always named.
type Offer struct {
	OfferID       string `json:"offer_id"`
	StoreID       string `json:"store_id"`
	StoreName     string `json:"store_name"`
	SellerName    string `json:"seller_name"`
	PricePaise    int64  `json:"price_paise"`
	MRPPaise      int64  `json:"mrp_paise"`
	DiscountBP    int64  `json:"discount_bp"`
	Condition     string `json:"condition"`
	Grade         string `json:"grade,omitempty"`
	GradeMeaning  string `json:"grade_meaning,omitempty"`
	BatteryHealth *int   `json:"battery_health,omitempty"`
	MaxPerOrder   int    `json:"max_per_order"`
	InStock       bool   `json:"in_stock"`
	OnlyLeft      *int   `json:"only_left,omitempty"`
	DistanceM     int    `json:"distance_m"`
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
	raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || raw == "" {
		return ""
	}
	p, err := s.Tokens.Parse(raw)
	if err != nil || p.Kind != auth.KindCustomer {
		return ""
	}
	var phone *string
	_ = s.Pool.QueryRow(r.Context(), `SELECT phone FROM users WHERE id = $1 AND deleted_at IS NULL AND NOT is_blocked`, p.ID).Scan(&phone)
	if phone == nil {
		return ""
	}
	return *phone
}

// offerColumns reads offers near a point ($1 lat, $2 lng) with their store, seller and free stock.
const offerColumns = `o.id, o.store_id, st.name, CASE WHEN pa.legal_name <> '' THEN pa.legal_name ELSE pa.display_name END,
	o.price_paise, o.mrp_paise, o.condition, o.grade, o.battery_health, o.max_per_order, coalesce(sk.on_hand - sk.held, 0),
	ST_Distance(st.location, ST_SetSRID(ST_MakePoint($2, $1), 4326)::geography)::int`

// offerJoins joins offers to their store, seller and stock, keeping only stores that can sell and
// reach the point.
const offerJoins = ` FROM offers o JOIN stores st ON st.id = o.store_id JOIN partners pa ON pa.id = st.partner_id
	LEFT JOIN stock sk ON sk.offer_id = o.id
	WHERE o.is_active AND st.can_sell AND ST_DWithin(st.location, ST_SetSRID(ST_MakePoint($2, $1), 4326)::geography, st.delivery_radius_m)`

// scanOffer reads one Offer row.
func scanOffer(row pgx.CollectableRow) (Offer, error) {
	var o Offer
	var free int
	err := row.Scan(&o.OfferID, &o.StoreID, &o.StoreName, &o.SellerName, &o.PricePaise, &o.MRPPaise, &o.Condition, &o.Grade,
		&o.BatteryHealth, &o.MaxPerOrder, &free, &o.DistanceM)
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
		ORDER BY o.condition, o.price_paise LIMIT 20`, at.lat, at.lng, p.ID, cat.ServiceKey)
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
		vr, err := s.Pool.Query(r.Context(), `SELECT id::text, variant FROM products WHERE style_group = $1 AND status = 'approved' AND id::text <> $2 LIMIT 50`,
			p.StyleGroup, p.ID)
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		variants, err = pgx.CollectRows(vr, func(row pgx.CollectableRow) (map[string]any, error) {
			var id string
			var v map[string]string
			err := row.Scan(&id, &v)
			return map[string]any{"product_id": id, "variant": v}, err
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
	// The shape of the page follows the category's set-up (layout, returns, sales mode).
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"product": p, "specs": SpecRows(p.SpecTemplate, p.Specs), "offers": offers, "variants": variants, "licences": licences,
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

// productCard is one product in a list, with its best offer here.
type productCard struct {
	ProductID string `json:"product_id"`
	Name      string `json:"name"`
	Brand     string `json:"brand"`
	UnitLabel string `json:"unit_label"`
	ImageIDs  []string
	// Image is the first photo ready to show (CDN address, 320/1080 px copies, blurhash), so the app
	// needs no lookup per card. Absent when the product has no ready public photo.
	Image   *media.View `json:"image,omitempty"`
	Offer   Offer       `json:"best_offer"`
	Sellers int         `json:"sellers"`
	// Diet is the food veg mark ("Veg", "Non-veg", "Egg"); empty for anything that is not food.
	Diet string `json:"diet,omitempty"`
}

// listCards returns products (with their cheapest offer near the point) matching a fixed condition
// on products p and offers o. extra args continue from $3.
func (s *Service) listCards(ctx context.Context, at where, cond string, limit int, extra ...any) ([]productCard, error) {
	args := append([]any{at.lat, at.lng}, extra...)
	args = append(args, at.visible)
	visibleArg := len(args)
	rows, err := s.Pool.Query(ctx, `SELECT DISTINCT ON (p.id) p.id, p.name, coalesce(b.name, ''), p.unit_label, p.image_ids, `+offerColumns+`,
		count(*) OVER (PARTITION BY p.id), coalesce(p.specs ->> 'diet', '')`+cardJoins+`
		AND coalesce(sk.on_hand - sk.held, 0) > 0
		AND p.status = 'approved' AND c.is_active AND c.service_key = ANY($`+itoaInt(visibleArg)+`) AND `+cond+`
		ORDER BY p.id, o.price_paise LIMIT `+itoaInt(limit),
		args...)
	if err != nil {
		return nil, err
	}
	cards, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (productCard, error) {
		var c productCard
		var free int
		o := &c.Offer
		err := row.Scan(&c.ProductID, &c.Name, &c.Brand, &c.UnitLabel, &c.ImageIDs, &o.OfferID, &o.StoreID, &o.StoreName, &o.SellerName,
			&o.PricePaise, &o.MRPPaise, &o.Condition, &o.Grade, &o.BatteryHealth, &o.MaxPerOrder, &free, &o.DistanceM, &c.Sellers, &c.Diet)
		if o.MRPPaise > 0 {
			o.DiscountBP = (o.MRPPaise - o.PricePaise) * 10_000 / o.MRPPaise
		}
		o.InStock = free > 0
		if free > 0 && free <= lowStockShown {
			o.OnlyLeft = &free
		}
		return c, err
	})
	if cards == nil {
		cards = []productCard{}
	}
	if err != nil {
		return cards, err
	}
	return cards, s.inlineImages(ctx, cards)
}

// inlineImages fills each card's first photo in one query.
func (s *Service) inlineImages(ctx context.Context, cards []productCard) error {
	if s.Media == nil || len(cards) == 0 {
		return nil
	}
	ids := make([]string, 0, len(cards))
	for _, c := range cards {
		if len(c.ImageIDs) > 0 {
			ids = append(ids, c.ImageIDs[0])
		}
	}
	views, err := s.Media.Cards(ctx, s.Pool, ids)
	if err != nil {
		return err
	}
	for i := range cards {
		if len(cards[i].ImageIDs) > 0 {
			cards[i].Image = views[cards[i].ImageIDs[0]]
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

// cardJoins is offerJoins with the product, brand and category joined, so lists can filter on them.
var cardJoins = ` FROM offers o JOIN stores st ON st.id = o.store_id JOIN partners pa ON pa.id = st.partner_id
	LEFT JOIN stock sk ON sk.offer_id = o.id
	JOIN products p ON p.id = o.product_id LEFT JOIN brands b ON b.id = p.brand_id JOIN categories c ON c.id = p.category_id
	WHERE o.is_active AND st.can_sell AND ST_DWithin(st.location, ST_SetSRID(ST_MakePoint($2, $1), 4326)::geography, st.delivery_radius_m)
	AND ` + storeGate

// storeGate keeps only offers of stores allowed to sell the category's service (a testing service
// limited to other stores never shows their goods).
var storeGate = services.StoreAllowedSQL("st", "c.service_key")

// storeProducts lists a store's products that are on sale here (?category= optional).
func (s *Service) storeProducts(w http.ResponseWriter, r *http.Request) {
	at, err := s.locate(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	cat := int64(httpx.QueryInt(r, "category", 0, 0, 1<<31-1))
	cards, err := s.listCards(r.Context(), at, `o.store_id::text = $3 AND ($4 = 0 OR p.category_id = $4)`, 200, r.PathValue("id"), cat)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"products": cards})
}

// categoryProducts lists a category's products near the customer. In shop-wise mode it also lists
// the stores selling the category (each store card shows its hero in the app).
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
	cards, err := s.listCards(r.Context(), at, `p.category_id = $3`, 200, id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out := map[string]any{"category": cat, "products": cards}
	if cat.Config.SalesMode == "shop_wise" || cat.Config.SalesMode == "mixed" {
		seen := map[string]bool{}
		stores := []map[string]string{}
		for _, c := range cards {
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
// words (?q=). Hidden services never appear in results.
func (s *Service) search(w http.ResponseWriter, r *http.Request) {
	at, err := s.locate(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	q := strings.ToLower(strings.Join(strings.Fields(r.URL.Query().Get("q")), " "))
	if len([]rune(q)) < 2 || len(q) > 80 {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"products": []productCard{}, "query": q})
		return
	}
	terms := []string{q}
	rows, err := s.Pool.Query(r.Context(), `SELECT means FROM search_synonyms WHERE term = $1 OR term = ANY(string_to_array($1, ' '))`, q)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	means, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	terms = append(terms, means...)
	for i, t := range terms {
		terms[i] = likeEscaper.Replace(t) // a typed % or _ is a letter, not a wildcard
	}
	cards, err := s.listCards(r.Context(), at, `EXISTS (SELECT 1 FROM unnest($3::text[]) t(term)
		WHERE lower(p.name) LIKE '%' || t.term || '%' OR lower(coalesce(b.name, '')) LIKE '%' || t.term || '%'
		   OR word_similarity(t.term, lower(p.name)) > 0.45)`, 60, terms)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"products": cards, "query": q, "also_searched": means})
}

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
