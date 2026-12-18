// Package listing sorts, filters and pages every product list (category, store, search, #tag, hero
// landing, page sections) the same way, and keeps listing_facts (effective price, discount, best
// promotion, sales, rating) fresh so those lists are fast. The basket quote never reads the facts: it
// re-prices live (package orders).
package listing

import (
	"encoding/base64"
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"hyperlocall/internal/httpx"
	"hyperlocall/internal/services"
)

// Page sizes: 24 by default, never more than 60.
const (
	DefaultLimit = 24
	MaxLimit     = 60
)

// DiscountSteps are the "x% or more" choices offered as a filter (basis points).
var DiscountSteps = []int{1000, 2000, 3000, 5000}

// Params are a list request's sort, filters and page.
type Params struct {
	// Sort is a key from services.Sorts, or "position" for a hand-ordered list (hero, section).
	Sort          string
	OnPromotion   bool
	MinDiscountBP int
	BrandIDs      []int64
	Tag           string
	PriceMin      int64
	PriceMax      int64
	// InStock keeps only offers with free stock (on unless ?in_stock=0).
	InStock bool
	NewDays int
	StoreID string
	Veg     bool
	// Facets are spec filters (size=M), already checked against the category's spec template.
	Facets map[string]string
	Cursor *Cursor
	Limit  int
}

// Cursor is where the next page starts: the sort value and product id of the last item.
type Cursor struct {
	K  string `json:"k"`
	ID string `json:"id"`
}

var (
	numberPattern = regexp.MustCompile(`^-?[0-9]{1,30}(\.[0-9]{1,12})?$`)
	uuidPattern   = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	tagPattern    = regexp.MustCompile(`^[a-z0-9_]{2,30}$`)
	facetValue    = regexp.MustCompile(`^[\pL\pN .,+/&()'-]{1,40}$`)
)

// Encode turns a cursor into the opaque next_cursor string.
func (c Cursor) Encode() string {
	b, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(b)
}

// DecodeCursor reads a next_cursor string; a tampered or malformed one is refused.
func DecodeCursor(s string) (*Cursor, error) {
	bad := httpx.BadRequest("bad_cursor", "This list has changed; start again from the top.")
	if len(s) > 200 {
		return nil, bad
	}
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return nil, bad
	}
	var c Cursor
	if json.Unmarshal(b, &c) != nil || !numberPattern.MatchString(c.K) || !uuidPattern.MatchString(c.ID) {
		return nil, bad
	}
	return &c, nil
}

// Parse reads ?sort=, the filters, ?cursor= and ?limit=. defaultSort applies when no sort is sent;
// allowed (from the category set-up) narrows the sorts when not empty. facetKeys are the spec
// filters this list accepts (?size=M); other unknown parameters are ignored.
func Parse(v url.Values, defaultSort string, allowed []string, facetKeys []string) (Params, error) {
	p := Params{Sort: strings.TrimSpace(v.Get("sort")), InStock: v.Get("in_stock") != "0", Limit: DefaultLimit}
	var val httpx.Validator
	if p.Sort == "" {
		p.Sort = defaultSort
	}
	if p.Sort != "position" || defaultSort != "position" {
		val.Check(services.IsSortKey(p.Sort) && (len(allowed) == 0 || slices.Contains(allowed, p.Sort) || p.Sort == defaultSort),
			"sort", "this sort is not offered here")
	}
	p.OnPromotion = v.Get("on_promotion") == "1"
	if s := v.Get("min_discount_bp"); s != "" {
		n, err := strconv.Atoi(s)
		val.Check(err == nil && n >= 0 && n <= 9000, "min_discount_bp", "must be 0 to 9000")
		p.MinDiscountBP = n
	}
	if s := v.Get("brand"); s != "" {
		for _, part := range strings.Split(s, ",") {
			n, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64)
			val.Check(err == nil && n > 0, "brand", "must be brand ids separated by commas")
			p.BrandIDs = append(p.BrandIDs, n)
		}
		val.Check(len(p.BrandIDs) <= 20, "brand", "at most 20 brands")
	}
	if s := strings.TrimPrefix(strings.ToLower(v.Get("tag")), "#"); s != "" {
		val.Check(tagPattern.MatchString(s), "tag", "unknown tag")
		p.Tag = s
	}
	p.PriceMin = money(&val, v, "price_min")
	p.PriceMax = money(&val, v, "price_max")
	val.Check(p.PriceMax == 0 || p.PriceMax >= p.PriceMin, "price_max", "must not be below price_min")
	if s := v.Get("new_days"); s != "" {
		n, err := strconv.Atoi(s)
		val.Check(err == nil && n >= 1 && n <= 365, "new_days", "must be 1 to 365")
		p.NewDays = n
	}
	if s := v.Get("store"); s != "" {
		val.Check(uuidPattern.MatchString(s), "store", "unknown store")
		p.StoreID = s
	}
	p.Veg = v.Get("veg") == "1"
	for _, k := range facetKeys {
		if s := strings.TrimSpace(v.Get(k)); s != "" {
			val.Check(facetValue.MatchString(s), k, "unknown value")
			if p.Facets == nil {
				p.Facets = map[string]string{}
			}
			p.Facets[k] = s
		}
	}
	if s := v.Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		val.Check(err == nil && n >= 1, "limit", "must be a positive number")
		p.Limit = min(max(n, 1), MaxLimit)
	}
	if err := val.Err(); err != nil {
		return p, err
	}
	if s := v.Get("cursor"); s != "" {
		c, err := DecodeCursor(s)
		if err != nil {
			return p, err
		}
		p.Cursor = c
	}
	return p, nil
}

// money reads a paise amount (0 when absent).
func money(val *httpx.Validator, v url.Values, key string) int64 {
	s := v.Get(key)
	if s == "" {
		return 0
	}
	n, err := strconv.ParseInt(s, 10, 64)
	val.Check(err == nil && n >= 0 && n <= 1_000_000_000, key, "must be an amount in paise")
	return n
}

// Args collects SQL arguments and hands out their $n placeholders.
type Args struct{ List []any }

// Add appends a value and returns its placeholder.
func (a *Args) Add(v any) string {
	a.List = append(a.List, v)
	return "$" + strconv.Itoa(len(a.List))
}

// SQL over offers o, stock sk, products p and listing_facts f (joined with FactsJoin). An offer whose
// facts are missing, or whose promotion has just ended, falls back to its own price, so a list never
// shows a deal that is no longer there.
const (
	// FactsJoin joins an offer's facts (a new offer may have none yet).
	FactsJoin = ` LEFT JOIN listing_facts f ON f.offer_id = o.id`
	// PromoSQL is the live best promotion of the offer (NULL = none).
	PromoSQL = `(CASE WHEN f.promo_ends_at <= now() THEN NULL ELSE f.best_promotion_id END)`
	// PriceSQL is the effective price: the offer price less its best promotion.
	PriceSQL = `(CASE WHEN f.offer_id IS NULL OR f.promo_ends_at <= now() THEN o.price_paise ELSE f.effective_price_paise END)`
	// DiscountSQL is the discount on MRP in basis points, from the effective price.
	DiscountSQL = `(CASE WHEN o.mrp_paise > 0 AND o.mrp_paise > ` + PriceSQL + ` THEN ((o.mrp_paise - ` + PriceSQL + `) * 10000 / o.mrp_paise)::int ELSE 0 END)`
	// FreeSQL is the stock that can still be sold.
	FreeSQL = `coalesce(sk.on_hand - sk.held, 0)`
	// ListedSQL is when the offer was first listed.
	ListedSQL = `coalesce(f.first_listed_at, o.created_at)`
)

// Where returns the filters as SQL conditions joined by AND ("TRUE" when there are none).
func (p Params) Where(a *Args) string {
	conds := []string{"TRUE"}
	if p.InStock {
		conds = append(conds, FreeSQL+` > 0`)
	}
	if p.OnPromotion {
		conds = append(conds, PromoSQL+` IS NOT NULL`)
	}
	if p.MinDiscountBP > 0 {
		conds = append(conds, DiscountSQL+` >= `+a.Add(p.MinDiscountBP))
	}
	if len(p.BrandIDs) > 0 {
		conds = append(conds, `p.brand_id = ANY(`+a.Add(p.BrandIDs)+`::bigint[])`)
	}
	if p.Tag != "" {
		conds = append(conds, `EXISTS (SELECT 1 FROM product_tags pt JOIN tags tg ON tg.slug = pt.tag_slug
			WHERE pt.product_id = p.id AND pt.tag_slug = `+a.Add(p.Tag)+` AND tg.is_active)`)
	}
	if p.PriceMin > 0 {
		conds = append(conds, PriceSQL+` >= `+a.Add(p.PriceMin))
	}
	if p.PriceMax > 0 {
		conds = append(conds, PriceSQL+` <= `+a.Add(p.PriceMax))
	}
	if p.NewDays > 0 {
		conds = append(conds, ListedSQL+` > now() - make_interval(days => `+a.Add(p.NewDays)+`::int)`)
	}
	if p.StoreID != "" {
		conds = append(conds, `o.store_id = `+a.Add(p.StoreID)+`::uuid`)
	}
	if p.Veg {
		conds = append(conds, `p.specs ->> 'diet' = 'Veg'`)
	}
	keys := make([]string, 0, len(p.Facets))
	for k := range p.Facets {
		keys = append(keys, k)
	}
	slices.Sort(keys) // stable SQL text for the same request
	for _, k := range keys {
		conds = append(conds, `p.specs ->> `+a.Add(k)+` = `+a.Add(p.Facets[k]))
	}
	return strings.Join(conds, " AND ")
}

// Columns a list's candidate rows must carry under these names, for KeySQL: sold (units sold
// nearby, 14 days), listed (first listed), promo_id, disc, price, dist (metres), rating (x100),
// rel (search match, 0 outside search) and pos (hand-picked order, 0 when none).

// ascending reports whether a sort runs low to high.
func ascending(sort string) bool {
	return sort == "price_low" || sort == "fastest" || sort == "position"
}

// KeySQL is the one numeric value a list is ordered by, over the candidate columns above. Ties are
// broken by product id, so paging never repeats or skips an item.
func (p Params) KeySQL() string {
	switch p.Sort {
	case "newest":
		return `floor(extract(epoch FROM listed))::numeric`
	case "on_promotion":
		return `((CASE WHEN promo_id IS NOT NULL THEN 100000 ELSE 0 END) + disc)::numeric`
	case "discount":
		return `disc::numeric`
	case "price_low", "price_high":
		return `price::numeric`
	case "fastest":
		return `dist::numeric`
	case "rating":
		return `rating::numeric`
	case "position":
		return `pos::numeric`
	case "relevance":
		return `(round(rel::numeric, 4) * 1000000 + least(sold, 999999))`
	default: // popular
		return `sold::numeric`
	}
}

// OrderSQL orders the candidates by k (KeySQL) and product id pid. The select list must not
// output a column named k (ORDER BY would sort that output, for example as text, instead).
func (p Params) OrderSQL() string {
	if ascending(p.Sort) {
		return `k ASC, pid ASC`
	}
	return `k DESC, pid ASC`
}

// AfterSQL keeps the rows after the cursor ("TRUE" on the first page).
func (p Params) AfterSQL(a *Args) string {
	if p.Cursor == nil {
		return "TRUE"
	}
	k, id := a.Add(p.Cursor.K), a.Add(p.Cursor.ID)
	if ascending(p.Sort) {
		return `(k > ` + k + `::numeric OR (k = ` + k + `::numeric AND pid > ` + id + `::uuid))`
	}
	return `(k < ` + k + `::numeric OR (k = ` + k + `::numeric AND pid > ` + id + `::uuid))`
}

// Next returns the next page's cursor from the last row shown, or "" when there is no next page.
func Next(more bool, lastK, lastID string) string {
	if !more {
		return ""
	}
	return Cursor{K: lastK, ID: lastID}.Encode()
}
