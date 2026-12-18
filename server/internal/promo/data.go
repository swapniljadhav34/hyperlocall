package promo

// The database side of promotions: the live list (cached for a few seconds), offer targets,
// customer audiences, recording and reversing uses in the order transaction, the MRP-inflation guard,
// and marking listing facts stale when a promotion changes.

import (
	"context"
	"encoding/json"
	"strconv"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/ledger"
	"hyperlocall/internal/settings"
)

// promotionColumns are the columns read into Promotion (with its opt-ins).
const promotionColumns = `p.id::text, p.title_en, p.kind, p.rule, p.value_bp, p.value_paise, p.max_discount_paise, p.store_ids::text[], p.product_ids::text[],
	p.category_ids, p.brand_ids, p.tag_slugs, p.service_keys, p.city_ids, p.audience, p.funder_platform_bp, p.funder_store_bp, p.funder_brand_bp,
	p.funder_brand_id, p.budget_paise, p.spent_paise, p.stock_cap_units, p.units_used, p.per_user_limit, p.priority, p.stackable,
	p.campaign_id::text, p.created_by_scope, p.starts_at, p.ends_at, p.status, p.status_note,
	ARRAY(SELECT o.store_id::text FROM store_promotion_optins o WHERE o.promotion_id = p.id),
	p.min_price_paise, p.max_price_paise, p.saved_list_ids::text[],
	ARRAY(SELECT DISTINCT li.product_id::text FROM saved_list_items li WHERE li.list_id = ANY(p.saved_list_ids))`

// scanPromotion reads one Promotion row.
func scanPromotion(row pgx.CollectableRow) (Promotion, error) {
	var p Promotion
	var rule []byte
	err := row.Scan(&p.ID, &p.Title, &p.Kind, &rule, &p.ValueBP, &p.ValuePaise, &p.MaxDiscountPaise, &p.StoreIDs, &p.ProductIDs,
		&p.CategoryIDs, &p.BrandIDs, &p.TagSlugs, &p.ServiceKeys, &p.CityIDs, &p.Audience, &p.FunderPlatformBP, &p.FunderStoreBP, &p.FunderBrandBP,
		&p.FunderBrandID, &p.BudgetPaise, &p.SpentPaise, &p.StockCapUnits, &p.UnitsUsed, &p.PerUserLimit, &p.Priority, &p.Stackable,
		&p.CampaignID, &p.CreatedByScope, &p.StartsAt, &p.EndsAt, &p.Status, &p.StatusNote, &p.OptIns,
		&p.MinPricePaise, &p.MaxPricePaise, &p.SavedListIDs, &p.ListProducts)
	if err == nil && len(rule) > 0 {
		err = json.Unmarshal(rule, &p.Rule)
	}
	return p, err
}

// LoadPromotion reads one promotion.
func LoadPromotion(ctx context.Context, q db.Querier, id string) (Promotion, error) {
	rows, err := q.Query(ctx, `SELECT `+promotionColumns+` FROM promotions p WHERE p.id::text = $1`, id)
	if err != nil {
		return Promotion{}, err
	}
	p, err := pgx.CollectExactlyOneRow(rows, scanPromotion)
	if db.IsNoRows(err) {
		return p, httpx.NotFound("No such promotion.")
	}
	return p, err
}

// liveCache keeps the running promotions for a few seconds: lists and baskets read them on every
// request. Budgets and stock caps are checked again, exactly, when an order is placed.
var liveCache struct {
	mu     sync.Mutex
	list   []Promotion
	at     time.Time
	loaded bool
}

// liveFor is how long the cached list is trusted.
const liveFor = 10 * time.Second

// Invalidate makes the next Live call read the database again (after any promotion change).
func Invalidate() {
	liveCache.mu.Lock()
	liveCache.loaded = false
	liveCache.mu.Unlock()
}

// Live returns the promotions that are approved and inside their dates now, with brand-funded ones
// left out once the brand's wallet has nothing left.
func Live(ctx context.Context, q db.Querier) ([]Promotion, error) {
	liveCache.mu.Lock()
	if liveCache.loaded && time.Since(liveCache.at) < liveFor {
		list := liveCache.list
		liveCache.mu.Unlock()
		return list, nil
	}
	liveCache.mu.Unlock()
	rows, err := q.Query(ctx, `SELECT `+promotionColumns+` FROM promotions p WHERE p.status = 'approved' AND p.starts_at <= now() AND p.ends_at > now()
		AND (p.funder_brand_bp = 0 OR `+brandHasFunds("p.funder_brand_id")+`)`)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, scanPromotion)
	if err != nil {
		return nil, err
	}
	liveCache.mu.Lock()
	liveCache.list, liveCache.at, liveCache.loaded = list, time.Now(), true
	liveCache.mu.Unlock()
	return list, nil
}

// brandHasFunds is a SQL condition: the brand's wallet has money left after what pending orders will
// draw from it.
func brandHasFunds(brandExpr string) string {
	return `(-(SELECT coalesce(sum(amount_paise), 0) FROM ledger_entries WHERE account = 'brand:' || ` + brandExpr + ` || ':wallet')
		- (SELECT coalesce(sum(u.brand_paise), 0) FROM promotion_uses u JOIN orders o ON o.id = u.order_id
		   WHERE u.brand_id = ` + brandExpr + ` AND u.reversed_at IS NULL AND o.delivered_at IS NULL AND o.status <> 'cancelled')) > 0`
}

// BrandAvailable is a brand wallet's money left: top-ups less what was spent, less what pending
// orders will draw when they are delivered.
func BrandAvailable(ctx context.Context, q db.Querier, brandID int64) (int64, error) {
	bal, err := ledger.Balance(ctx, q, ledger.BrandWallet(brandID))
	if err != nil {
		return 0, err
	}
	var pending int64
	if err := q.QueryRow(ctx, `SELECT coalesce(sum(u.brand_paise), 0) FROM promotion_uses u JOIN orders o ON o.id = u.order_id
		WHERE u.brand_id = $1 AND u.reversed_at IS NULL AND o.delivered_at IS NULL AND o.status <> 'cancelled'`, brandID).Scan(&pending); err != nil {
		return 0, err
	}
	return -bal - pending, nil
}

// LimitsFrom reads the admin's caps.
func LimitsFrom(s *settings.Store) Limits {
	return Limits{MaxTotalBP: int(s.Int(SettingMaxTotalDiscountBP)), FloorPaise: s.Int(SettingMinPriceFloorPaise)}
}

// LoadTargets reads what the engine needs about offers: store, product, category, brand, #tags,
// service, city, price, MRP and how soon the first batch with stock expires.
func LoadTargets(ctx context.Context, q db.Querier, offerIDs []string) (map[string]Target, error) {
	rows, err := q.Query(ctx, `SELECT o.id::text, o.store_id::text, o.product_id::text, p.category_id, p.brand_id,
		ARRAY(SELECT t.tag_slug FROM product_tags t WHERE t.product_id = p.id), c.service_key, coalesce(st.city_id, 0), o.price_paise, o.mrp_paise,
		(SELECT (min(b.expires_on) - current_date)::int FROM batches b WHERE b.offer_id = o.id AND b.qty_left > 0 AND b.expires_on IS NOT NULL)
		FROM offers o JOIN products p ON p.id = o.product_id JOIN categories c ON c.id = p.category_id JOIN stores st ON st.id = o.store_id
		WHERE o.id::text = ANY($1)`, offerIDs)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Target, error) {
		var t Target
		err := row.Scan(&t.OfferID, &t.StoreID, &t.ProductID, &t.CategoryID, &t.BrandID, &t.Tags, &t.ServiceKey, &t.CityID, &t.PricePaise, &t.MRPPaise,
			&t.ExpiresInDays)
		return t, err
	})
	if err != nil {
		return nil, err
	}
	out := make(map[string]Target, len(list))
	for _, t := range list {
		out[t.OfferID] = t
	}
	return out, nil
}

// Audiences works out who a customer is for audience targeting: always "all"; "new" before the first
// delivered order, then "returning"; "lapsed" when the last delivered order is older than
// merch.lapsed_days; "member" with an active morning subscription. userID "" is a visitor ("new").
func Audiences(ctx context.Context, q db.Querier, s *settings.Store, userID string) ([]string, error) {
	out := []string{AudienceAll}
	if userID == "" {
		return append(out, AudienceNew), nil
	}
	var last *time.Time
	var member bool
	if err := q.QueryRow(ctx, `SELECT (SELECT max(delivered_at) FROM orders WHERE user_id::text = $1 AND delivered_at IS NOT NULL),
		EXISTS (SELECT 1 FROM subscriptions WHERE user_id::text = $1 AND status = 'active')`, userID).Scan(&last, &member); err != nil {
		return nil, err
	}
	switch {
	case last == nil:
		out = append(out, AudienceNew)
	case time.Since(*last) > time.Duration(s.Int(SettingLapsedDays))*24*time.Hour:
		out = append(out, AudienceReturning, AudienceLapsed)
	default:
		out = append(out, AudienceReturning)
	}
	if member {
		out = append(out, AudienceMember)
	}
	return out, nil
}

// ForUser drops promotions this customer has already used up to their per-person limit.
func ForUser(ctx context.Context, q db.Querier, userID string, list []Promotion) ([]Promotion, error) {
	var limited []string
	for _, p := range list {
		if p.PerUserLimit > 0 {
			limited = append(limited, p.ID)
		}
	}
	if len(limited) == 0 || userID == "" {
		return list, nil
	}
	rows, err := q.Query(ctx, `SELECT promotion_id::text, count(*) FROM promotion_uses WHERE user_id::text = $1 AND promotion_id::text = ANY($2)
		AND reversed_at IS NULL GROUP BY 1`, userID, limited)
	if err != nil {
		return nil, err
	}
	used := map[string]int{}
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			rows.Close()
			return nil, err
		}
		used[id] = n
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]Promotion, 0, len(list))
	for _, p := range list {
		if p.PerUserLimit == 0 || used[p.ID] < p.PerUserLimit {
			out = append(out, p)
		}
	}
	return out, nil
}

// PromoUse is what one promotion gave one order.
type PromoUse struct {
	PromotionID   string
	DiscountPaise int64
	Units         int
	// PlatformPaise and BrandPaise are the funded parts of the discount as priced (GST included).
	PlatformPaise int64
	BrandPaise    int64
	BrandID       *int64
}

// ErrDealChanged is returned when a promotion ran out (budget, stock cap, per-person limit) or ended
// between the quote and the order.
var ErrDealChanged = httpx.Conflict("deal_changed", "A deal in your basket has just changed. Check the new price before ordering.")

// RecordUses saves each promotion's use inside the order's transaction. The budget and the stock cap
// are checked and taken in one statement per promotion, so a flash deal never sells past its real
// units under a rush; a promotion that runs out is marked exhausted at once.
func RecordUses(ctx context.Context, tx pgx.Tx, orderID, userID string, uses []PromoUse) error {
	for _, u := range uses {
		var limit int
		var status string
		err := tx.QueryRow(ctx, `UPDATE promotions SET spent_paise = spent_paise + $2, units_used = units_used + $3,
			status = CASE WHEN (budget_paise > 0 AND spent_paise + $2 >= budget_paise) OR (stock_cap_units > 0 AND units_used + $3 >= stock_cap_units)
			         THEN 'exhausted' ELSE status END, updated_at = now()
			WHERE id::text = $1 AND status = 'approved' AND starts_at <= now() AND ends_at > now()
			  AND (budget_paise = 0 OR spent_paise + $2 <= budget_paise) AND (stock_cap_units = 0 OR units_used + $3 <= stock_cap_units)
			RETURNING per_user_limit, status`, u.PromotionID, u.DiscountPaise, u.Units).Scan(&limit, &status)
		if db.IsNoRows(err) {
			return ErrDealChanged
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO promotion_uses (promotion_id, order_id, user_id, discount_paise, units, platform_paise, brand_paise, brand_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`, u.PromotionID, orderID, userID, u.DiscountPaise, u.Units, u.PlatformPaise, u.BrandPaise, u.BrandID); err != nil {
			return err
		}
		if limit > 0 {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM promotion_uses WHERE promotion_id::text = $1 AND user_id::text = $2 AND reversed_at IS NULL`,
				u.PromotionID, userID).Scan(&n); err != nil {
				return err
			}
			if n > limit {
				return ErrDealChanged
			}
		}
		if status == "exhausted" {
			if err := MarkStale(ctx, tx, u.PromotionID); err != nil {
				return err
			}
		}
	}
	if len(uses) > 0 {
		Invalidate()
	}
	return nil
}

// reverseUses gives back an order's promotion uses (a cancelled order): budget and units return, and
// a promotion exhausted by them runs again while it is still inside its dates.
func reverseUses(ctx context.Context, q db.Querier, orderID string) error {
	rows, err := q.Query(ctx, `UPDATE promotion_uses SET reversed_at = now() WHERE order_id::text = $1 AND reversed_at IS NULL
		RETURNING promotion_id::text, discount_paise, units`, orderID)
	if err != nil {
		return err
	}
	type back struct {
		id    string
		paise int64
		units int
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (back, error) {
		var b back
		return b, row.Scan(&b.id, &b.paise, &b.units)
	})
	if err != nil {
		return err
	}
	for _, b := range list {
		if _, err := q.Exec(ctx, `UPDATE promotions SET spent_paise = greatest(spent_paise - $2, 0), units_used = greatest(units_used - $3, 0),
			status = CASE WHEN status = 'exhausted' AND ends_at > now() THEN 'approved' ELSE status END, updated_at = now() WHERE id::text = $1`,
			b.id, b.paise, b.units); err != nil {
			return err
		}
		if err := MarkStale(ctx, q, b.id); err != nil {
			return err
		}
	}
	if len(list) > 0 {
		Invalidate()
	}
	return nil
}

// BrandFunding returns what each brand funds on an order (not reversed), from its promotion uses.
func BrandFunding(ctx context.Context, q db.Querier, orderID string) (map[int64]int64, error) {
	rows, err := q.Query(ctx, `SELECT brand_id, sum(brand_paise) FROM promotion_uses WHERE order_id::text = $1 AND reversed_at IS NULL
		AND brand_id IS NOT NULL AND brand_paise > 0 GROUP BY brand_id ORDER BY brand_id`, orderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]int64{}
	for rows.Next() {
		var id, paise int64
		if err := rows.Scan(&id, &paise); err != nil {
			return nil, err
		}
		out[id] = paise
	}
	return out, rows.Err()
}

// TargetSQL is a SQL condition over offers o, products pr, categories c and stores st: the offers a
// promotion covers. Arguments are appended to args.
func TargetSQL(p Promotion, args *[]any) string {
	arg := func(v any) string {
		*args = append(*args, v)
		return "$" + strconv.Itoa(len(*args))
	}
	cond := "TRUE"
	if len(p.StoreIDs) > 0 {
		cond += ` AND o.store_id::text = ANY(` + arg(p.StoreIDs) + `)`
	} else {
		cond += ` AND o.store_id IN (SELECT store_id FROM store_promotion_optins WHERE promotion_id::text = ` + arg(p.ID) + `)`
	}
	if len(p.ProductIDs) > 0 {
		cond += ` AND o.product_id::text = ANY(` + arg(p.ProductIDs) + `)`
	}
	if len(p.CategoryIDs) > 0 {
		cond += ` AND pr.category_id = ANY(` + arg(p.CategoryIDs) + `)`
	}
	if len(p.BrandIDs) > 0 {
		cond += ` AND pr.brand_id = ANY(` + arg(p.BrandIDs) + `)`
	}
	if len(p.TagSlugs) > 0 {
		cond += ` AND EXISTS (SELECT 1 FROM product_tags t WHERE t.product_id = pr.id AND t.tag_slug = ANY(` + arg(p.TagSlugs) + `))`
	}
	if len(p.ServiceKeys) > 0 {
		cond += ` AND c.service_key = ANY(` + arg(p.ServiceKeys) + `)`
	}
	if len(p.CityIDs) > 0 {
		cond += ` AND st.city_id = ANY(` + arg(p.CityIDs) + `)`
	}
	return cond
}

// targetJoins joins offers to what TargetSQL reads.
const targetJoins = ` FROM offers o JOIN products pr ON pr.id = o.product_id JOIN categories c ON c.id = pr.category_id JOIN stores st ON st.id = o.store_id`

// MarkStale queues the listing facts of every offer a promotion covers to be worked out again (a
// promotion was approved, paused, ended, ran out or came back).
func MarkStale(ctx context.Context, q db.Querier, promotionID string) error {
	p, err := LoadPromotion(ctx, q, promotionID)
	if err != nil {
		return err
	}
	var args []any
	cond := TargetSQL(p, &args)
	_, err = q.Exec(ctx, `INSERT INTO listing_dirty (offer_id) SELECT o.id`+targetJoins+` WHERE `+cond+` ON CONFLICT (offer_id) DO NOTHING`, args...)
	return err
}

// MRPRaised reports whether the MRP of any offer a promotion covers went up within lockDays before
// it starts (no MRP inflation before a sale: CCPA 2023, Legal Metrology, Lawyer). It returns how
// many offers did.
func MRPRaised(ctx context.Context, q db.Querier, p Promotion, lockDays int) (int, error) {
	if lockDays <= 0 {
		return 0, nil
	}
	args := []any{p.StartsAt, lockDays}
	cond := TargetSQL(p, &args)
	var n int
	err := q.QueryRow(ctx, `SELECT count(DISTINCT o.id)`+targetJoins+`
		JOIN offer_price_history h ON h.offer_id = o.id
		WHERE h.old_mrp_paise IS NOT NULL AND h.mrp_paise > h.old_mrp_paise
		  AND h.changed_at >= $1::timestamptz - make_interval(days => $2::int) AND h.changed_at <= greatest($1::timestamptz, now())
		  AND `+cond, args...).Scan(&n)
	return n, err
}

// CoveredOffers counts the offers a promotion covers right now (shown to the admin before approving).
func CoveredOffers(ctx context.Context, q db.Querier, p Promotion) (int, error) {
	var args []any
	cond := TargetSQL(p, &args)
	var n int
	err := q.QueryRow(ctx, `SELECT count(*)`+targetJoins+` WHERE o.is_active AND `+cond, args...).Scan(&n)
	return n, err
}
