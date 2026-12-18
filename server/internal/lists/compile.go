// Package lists is the saved-list query engine (G3): a visual builder for everyone and a read-only
// SQL mode for the owner. Lists are run by a job into saved_list_items; pages read the items and
// never run a list's query.
package lists

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
)

// MaxItems is the most products one list holds.
const MaxItems = 500

// Spec is a visual list: every non-empty filter must match.
type Spec struct {
	CategoryIDs  []int64  `json:"category_ids,omitempty"` // with their children
	BrandIDs     []int64  `json:"brand_ids,omitempty"`
	TagSlugs     []string `json:"tag_slugs,omitempty"`
	StoreIDs     []string `json:"store_ids,omitempty"`
	Services     []string `json:"services,omitempty"`
	PriceFrom    int64    `json:"price_from_paise,omitempty"`
	PriceTo      int64    `json:"price_to_paise,omitempty"`
	MRPFrom      int64    `json:"mrp_from_paise,omitempty"`
	MRPTo        int64    `json:"mrp_to_paise,omitempty"`
	DiscountFrom int      `json:"discount_from_bp,omitempty"`
	DiscountTo   int      `json:"discount_to_bp,omitempty"`
	RatingMin    int      `json:"rating_min_x100,omitempty"`
	InStock      bool     `json:"in_stock,omitempty"`
	StockMin     int      `json:"stock_min,omitempty"`
	NewDays      int      `json:"new_days,omitempty"`
	SoldDays     int      `json:"sold_days,omitempty"`
	SoldMin      int      `json:"sold_min,omitempty"`
	Veg          bool     `json:"veg,omitempty"`
	NameContains string   `json:"name_contains,omitempty"`
	Sort         string   `json:"sort,omitempty"`
	Limit        int      `json:"limit,omitempty"`
}

// sortSQL maps the nine listing sorts to an ORDER BY over the visual query's columns.
var sortSQL = map[string]string{
	"relevance":    "l.sold_14d DESC",
	"popular":      "l.sold_14d DESC",
	"newest":       "l.first_listed_at DESC NULLS LAST",
	"on_promotion": "l.discount_bp DESC",
	"discount":     "l.discount_bp DESC",
	"price_low":    "l.effective_price_paise ASC",
	"price_high":   "l.effective_price_paise DESC",
	"fastest":      "l.free_units DESC",
	"rating":       "l.rating_x100 DESC",
}

// Errors from checks.
var (
	ErrBadSort  = errors.New("unknown sort")
	ErrBadRange = errors.New("a from value is above its to value")
)

// Compile turns a spec into one parameterised SELECT over the q schema returning product_id and
// offer_id. storeID, when set, limits the list to that store (a store's own lists).
func Compile(sp Spec, storeID string) (string, []any, error) {
	if sp.Sort == "" {
		sp.Sort = "popular"
	}
	order, ok := sortSQL[sp.Sort]
	if !ok {
		return "", nil, ErrBadSort
	}
	if (sp.PriceTo > 0 && sp.PriceFrom > sp.PriceTo) || (sp.MRPTo > 0 && sp.MRPFrom > sp.MRPTo) || (sp.DiscountTo > 0 && sp.DiscountFrom > sp.DiscountTo) {
		return "", nil, ErrBadRange
	}
	limit := sp.Limit
	if limit <= 0 || limit > MaxItems {
		limit = MaxItems
	}
	var args []any
	add := func(v any) string {
		args = append(args, v)
		return "$" + strconv.Itoa(len(args))
	}
	conds := []string{"TRUE"}
	if storeID != "" {
		conds = append(conds, "l.store_id = "+add(storeID)+"::uuid")
	}
	if len(sp.CategoryIDs) > 0 {
		conds = append(conds, `l.category_id IN (WITH RECURSIVE c AS (SELECT id FROM q.categories WHERE id = ANY(`+add(sp.CategoryIDs)+`::bigint[])
			UNION SELECT k.id FROM q.categories k JOIN c ON k.parent_id = c.id) SELECT id FROM c)`)
	}
	if len(sp.BrandIDs) > 0 {
		conds = append(conds, "l.brand_id = ANY("+add(sp.BrandIDs)+"::bigint[])")
	}
	if len(sp.TagSlugs) > 0 {
		conds = append(conds, "EXISTS (SELECT 1 FROM q.product_tags pt WHERE pt.product_id = l.product_id AND pt.tag_slug = ANY("+add(sp.TagSlugs)+"::text[]))")
	}
	if len(sp.StoreIDs) > 0 {
		conds = append(conds, "l.store_id = ANY("+add(sp.StoreIDs)+"::uuid[])")
	}
	if len(sp.Services) > 0 {
		conds = append(conds, "l.service_key = ANY("+add(sp.Services)+"::text[])")
	}
	rng := func(col string, from, to int64) {
		if from > 0 {
			conds = append(conds, col+" >= "+add(from))
		}
		if to > 0 {
			conds = append(conds, col+" <= "+add(to))
		}
	}
	rng("l.effective_price_paise", sp.PriceFrom, sp.PriceTo)
	rng("l.mrp_paise", sp.MRPFrom, sp.MRPTo)
	rng("l.discount_bp", int64(sp.DiscountFrom), int64(sp.DiscountTo))
	if sp.RatingMin > 0 {
		conds = append(conds, "l.rating_x100 >= "+add(sp.RatingMin))
	}
	if sp.InStock {
		conds = append(conds, "l.in_stock")
	}
	if sp.StockMin > 0 {
		conds = append(conds, "l.free_units >= "+add(sp.StockMin))
	}
	if sp.NewDays > 0 {
		conds = append(conds, "l.first_listed_at > now() - make_interval(days => "+add(sp.NewDays)+"::int)")
	}
	if sp.SoldDays > 0 && sp.SoldMin > 0 {
		conds = append(conds, "(SELECT coalesce(sum(ps.orders), 0) FROM q.product_stats_daily ps WHERE ps.product_id = l.product_id AND ps.day > current_date - "+
			add(sp.SoldDays)+"::int) >= "+add(sp.SoldMin))
	}
	if sp.Veg {
		conds = append(conds, "p.specs ->> 'diet' = 'Veg'")
	}
	if s := strings.TrimSpace(sp.NameContains); s != "" {
		conds = append(conds, "p.name ILIKE "+add("%"+likeEscaper.Replace(s)+"%"))
	}
	sql := "SELECT l.product_id, l.offer_id FROM q.listing l JOIN q.products p ON p.id = l.product_id WHERE " + strings.Join(conds, " AND ") +
		" ORDER BY " + order + ", l.product_id LIMIT " + strconv.Itoa(limit)
	return sql, args, nil
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// writeWords are refused anywhere in an SQL list, even inside a SELECT (belt and braces: the query
// also runs read-only as a role that can only read the q schema).
var writeWords = regexp.MustCompile(`(?i)\b(insert|update|delete|merge|drop|alter|create|truncate|grant|revoke|copy|vacuum|analyze|call|do|execute|prepare|listen|notify|set|reset|lock|comment|security|pg_sleep|pg_read|lo_import|lo_export|dblink)\b`)

// productIDCol finds a product_id column in the select list.
var productIDCol = regexp.MustCompile(`(?i)\bproduct_id\b`)

// CheckSQL refuses an owner's SQL that is not one plain SELECT returning product_id.
func CheckSQL(sql string) error {
	s := strings.TrimSpace(sql)
	s = strings.TrimSuffix(s, ";")
	if s == "" {
		return errors.New("write a SELECT")
	}
	if strings.Contains(s, ";") {
		return errors.New("one statement only: remove the ;")
	}
	if strings.Contains(s, "--") || strings.Contains(s, "/*") {
		return errors.New("comments are not allowed")
	}
	low := strings.ToLower(s)
	if !strings.HasPrefix(low, "select") && !strings.HasPrefix(low, "with") {
		return errors.New("it must start with SELECT or WITH")
	}
	if m := writeWords.FindString(s); m != "" {
		return errors.New("only reading is allowed: \"" + strings.ToUpper(m) + "\" is refused")
	}
	if !productIDCol.MatchString(s) {
		return errors.New("the query must return a product_id column")
	}
	return nil
}

// WrapSQL is the statement Go runs for an owner's SQL: the first 500 products of it.
func WrapSQL(sql string, hasOffer bool) string {
	s := strings.TrimSuffix(strings.TrimSpace(sql), ";")
	if hasOffer {
		return "SELECT product_id::uuid, offer_id::uuid FROM (" + s + ") t LIMIT " + strconv.Itoa(MaxItems)
	}
	return "SELECT product_id::uuid, NULL::uuid FROM (" + s + ") t LIMIT " + strconv.Itoa(MaxItems)
}

// HasOfferCol reports whether the SQL names an offer_id column.
func HasOfferCol(sql string) bool { return regexp.MustCompile(`(?i)\boffer_id\b`).MatchString(sql) }
