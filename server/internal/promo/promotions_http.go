package promo

// Promotion routes: stores propose their own (within their cap) and join platform or brand
// promotions; the admin creates platform and brand promotions (acting for brands) and approves
// every one. The old store-offer routes answer as aliases.

import (
	"context"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/perms"
	"hyperlocall/internal/pricing"
)

// promotionIn is a promotion as the console or the Partner app sends it.
type promotionIn struct {
	TitleEN string `json:"title_en"`
	// Title is the old store-offer field name (alias of title_en).
	Title            string    `json:"title"`
	Kind             string    `json:"kind"`
	Rule             Rule      `json:"rule"`
	ValueBP          int       `json:"value_bp"`
	ValuePaise       int64     `json:"value_paise"`
	MaxDiscountPaise int64     `json:"max_discount_paise"`
	StoreIDs         []string  `json:"store_ids"`
	ProductIDs       []string  `json:"product_ids"`
	CategoryIDs      []int64   `json:"category_ids"`
	BrandIDs         []int64   `json:"brand_ids"`
	TagSlugs         []string  `json:"tag_slugs"`
	ServiceKeys      []string  `json:"service_keys"`
	CityIDs          []int64   `json:"city_ids"`
	Audience         string    `json:"audience"`
	FunderPlatformBP int       `json:"funder_platform_bp"`
	FunderStoreBP    int       `json:"funder_store_bp"`
	FunderBrandBP    int       `json:"funder_brand_bp"`
	FunderBrandID    *int64    `json:"funder_brand_id"`
	BudgetPaise      int64     `json:"budget_paise"`
	StockCapUnits    int       `json:"stock_cap_units"`
	PerUserLimit     int       `json:"per_user_limit"`
	Priority         *int      `json:"priority"`
	Stackable        bool      `json:"stackable"`
	CampaignID       *string   `json:"campaign_id"`
	CreatedByScope   string    `json:"created_by_scope"`
	StartsAt         time.Time `json:"starts_at"`
	EndsAt           time.Time `json:"ends_at"`
	// MinPricePaise, MaxPricePaise and SavedListIDs scope it by price range and saved list (G4).
	MinPricePaise int64    `json:"min_price_paise"`
	MaxPricePaise int64    `json:"max_price_paise"`
	SavedListIDs  []string `json:"saved_list_ids"`
	// Draft keeps it as a draft instead of sending it for review.
	Draft bool `json:"draft"`
	// Status alone (in a PATCH) pauses or ends a running promotion.
	Status string `json:"status"`
}

// uuidPattern is the shape of a UUID.
var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// slugPattern is the shape of a #tag slug.
var slugPattern = regexp.MustCompile(`^[a-z0-9_]{2,30}$`)

// audiences lists the audiences a promotion may target.
var audiences = []string{AudienceAll, AudienceNew, AudienceReturning, AudienceLapsed, AudienceMember}

// check validates the fields every promotion shares and returns the clean promotion.
func (in promotionIn) check(maxDays int) (Promotion, error) {
	var v httpx.Validator
	title := in.TitleEN
	if title == "" {
		title = in.Title
	}
	p := Promotion{Title: v.Text("title_en", title, 2, 60), Kind: in.Kind, Rule: in.Rule, ValueBP: in.ValueBP, ValuePaise: in.ValuePaise,
		MaxDiscountPaise: in.MaxDiscountPaise, StoreIDs: nonNilS(in.StoreIDs), ProductIDs: nonNilS(in.ProductIDs), CategoryIDs: nonNilI(in.CategoryIDs),
		BrandIDs: nonNilI(in.BrandIDs), TagSlugs: nonNilS(in.TagSlugs), ServiceKeys: nonNilS(in.ServiceKeys), CityIDs: nonNilI(in.CityIDs),
		Audience: in.Audience, FunderPlatformBP: in.FunderPlatformBP, FunderStoreBP: in.FunderStoreBP, FunderBrandBP: in.FunderBrandBP,
		FunderBrandID: in.FunderBrandID, BudgetPaise: in.BudgetPaise, StockCapUnits: in.StockCapUnits, PerUserLimit: in.PerUserLimit, Priority: 100,
		Stackable: in.Stackable, CampaignID: in.CampaignID, CreatedByScope: in.CreatedByScope, StartsAt: in.StartsAt, EndsAt: in.EndsAt}
	if in.Priority != nil {
		p.Priority = *in.Priority
	}
	p.MinPricePaise, p.MaxPricePaise, p.SavedListIDs = in.MinPricePaise, in.MaxPricePaise, nonNilS(in.SavedListIDs)
	v.Check(p.MinPricePaise >= 0 && p.MaxPricePaise >= 0 && (p.MaxPricePaise == 0 || p.MinPricePaise <= p.MaxPricePaise), "min_price_paise",
		"price from must be at most price to")
	v.Check(len(p.SavedListIDs) <= 20, "saved_list_ids", "at most 20 lists")
	for _, id := range p.SavedListIDs {
		v.Check(uuidPattern.MatchString(id), "saved_list_ids", "ids must be UUIDs")
	}
	if p.Audience == "" {
		p.Audience = AudienceAll
	}
	if field, msg := CheckRule(p.Kind, p.Rule, p.ValueBP, p.ValuePaise); field != "" {
		v.Check(false, field, msg)
	}
	v.Check(slices.Contains(audiences, p.Audience), "audience", "all, new, returning, lapsed or member")
	v.Check(p.MaxDiscountPaise >= 0 && p.BudgetPaise >= 0 && p.StockCapUnits >= 0, "budget_paise", "amounts cannot be negative")
	v.Check(p.PerUserLimit >= 0 && p.PerUserLimit <= 100, "per_user_limit", "0 (no limit) to 100")
	v.Check(p.Priority >= 0 && p.Priority <= 1000, "priority", "0 to 1000 (lower wins a tie)")
	v.Check(!p.EndsAt.IsZero() && p.EndsAt.After(p.StartsAt) && p.EndsAt.After(time.Now()) && p.EndsAt.Sub(p.StartsAt) <= time.Duration(maxDays)*24*time.Hour,
		"ends_at", "ends after it starts and in the future, within the longest run allowed")
	v.Check(len(p.StoreIDs) <= 500 && len(p.ProductIDs) <= 500 && len(p.CategoryIDs) <= 100 && len(p.BrandIDs) <= 50 && len(p.TagSlugs) <= 20 &&
		len(p.ServiceKeys) <= 20 && len(p.CityIDs) <= 50, "product_ids", "too many items in a filter")
	for _, id := range append(slices.Clone(p.StoreIDs), p.ProductIDs...) {
		v.Check(uuidPattern.MatchString(id), "product_ids", "ids must be UUIDs")
	}
	for _, s := range p.TagSlugs {
		v.Check(slugPattern.MatchString(s), "tag_slugs", "#tags are lower-case letters, digits and _")
	}
	v.Check(p.Rule.GiftProductID == "" || uuidPattern.MatchString(p.Rule.GiftProductID), "rule.gift_product_id", "a product id")
	v.Check(p.FunderPlatformBP >= 0 && p.FunderStoreBP >= 0 && p.FunderBrandBP >= 0 && p.FunderPlatformBP+p.FunderStoreBP+p.FunderBrandBP == 10_000,
		"funder_store_bp", "the platform, store and brand shares add up to 10000")
	v.Check(p.FunderBrandBP == 0 || p.FunderBrandID != nil, "funder_brand_id", "name the brand that funds its share")
	return p, v.Err()
}

// nonNilS turns a nil list into an empty one.
func nonNilS(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

// nonNilI turns a nil list into an empty one.
func nonNilI(in []int64) []int64 {
	if in == nil {
		return []int64{}
	}
	return in
}

// insertPromotion saves a new promotion and returns its id.
func insertPromotion(ctx context.Context, q db.Querier, p Promotion, status, by string) (string, error) {
	var id string
	err := q.QueryRow(ctx, `INSERT INTO promotions (title_en, kind, rule, value_bp, value_paise, max_discount_paise, store_ids, product_ids, category_ids,
		brand_ids, tag_slugs, service_keys, city_ids, audience, funder_platform_bp, funder_store_bp, funder_brand_bp, funder_brand_id, budget_paise,
		stock_cap_units, per_user_limit, priority, stackable, campaign_id, created_by_scope, starts_at, ends_at, status, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7::uuid[],$8::uuid[],$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24::uuid,$25,$26,$27,$28,$29)
		RETURNING id::text`,
		p.Title, p.Kind, p.Rule, p.ValueBP, p.ValuePaise, p.MaxDiscountPaise, p.StoreIDs, p.ProductIDs, p.CategoryIDs, p.BrandIDs, p.TagSlugs,
		p.ServiceKeys, p.CityIDs, p.Audience, p.FunderPlatformBP, p.FunderStoreBP, p.FunderBrandBP, p.FunderBrandID, p.BudgetPaise, p.StockCapUnits,
		p.PerUserLimit, p.Priority, p.Stackable, p.CampaignID, p.CreatedByScope, p.StartsAt, p.EndsAt, status, by).Scan(&id)
	if db.IsCheckViolation(err) || (err != nil && db.IsCode(err, "23503")) {
		return "", httpx.Unprocessable("bad_promotion", "Check the discount, the funding shares, the brand and the campaign.")
	}
	if err != nil {
		return "", err
	}
	return id, setScope(ctx, q, id, p)
}

// setScope saves the price range and saved lists (G4). A store may use only its own lists.
func setScope(ctx context.Context, q db.Querier, id string, p Promotion) error {
	if p.CreatedByScope == "store" && len(p.SavedListIDs) > 0 {
		var foreign int
		if err := q.QueryRow(ctx, `SELECT count(*) FROM saved_lists WHERE id::text = ANY($1) AND (store_id IS NULL OR NOT (store_id::text = ANY($2)))`,
			p.SavedListIDs, p.StoreIDs).Scan(&foreign); err != nil {
			return err
		}
		if foreign > 0 {
			return httpx.Unprocessable("bad_list", "A store's offer may use only the store's own lists.")
		}
	}
	_, err := q.Exec(ctx, `UPDATE promotions SET min_price_paise = $2, max_price_paise = $3, saved_list_ids = $4::uuid[] WHERE id::text = $1`,
		id, p.MinPricePaise, p.MaxPricePaise, nonNilS(p.SavedListIDs))
	return err
}

// updatePromotion replaces a promotion's editable fields and sets its status.
func updatePromotion(ctx context.Context, q db.Querier, id string, p Promotion, status string) error {
	_, err := q.Exec(ctx, `UPDATE promotions SET title_en=$2, kind=$3, rule=$4, value_bp=$5, value_paise=$6, max_discount_paise=$7, store_ids=$8::uuid[],
		product_ids=$9::uuid[], category_ids=$10, brand_ids=$11, tag_slugs=$12, service_keys=$13, city_ids=$14, audience=$15, funder_platform_bp=$16,
		funder_store_bp=$17, funder_brand_bp=$18, funder_brand_id=$19, budget_paise=$20, stock_cap_units=$21, per_user_limit=$22, priority=$23,
		stackable=$24, campaign_id=$25::uuid, starts_at=$26, ends_at=$27, status=$28, status_note='', updated_at=now() WHERE id::text = $1`,
		id, p.Title, p.Kind, p.Rule, p.ValueBP, p.ValuePaise, p.MaxDiscountPaise, p.StoreIDs, p.ProductIDs, p.CategoryIDs, p.BrandIDs, p.TagSlugs,
		p.ServiceKeys, p.CityIDs, p.Audience, p.FunderPlatformBP, p.FunderStoreBP, p.FunderBrandBP, p.FunderBrandID, p.BudgetPaise, p.StockCapUnits,
		p.PerUserLimit, p.Priority, p.Stackable, p.CampaignID, p.StartsAt, p.EndsAt, status)
	if db.IsCheckViolation(err) || (err != nil && db.IsCode(err, "23503")) {
		return httpx.Unprocessable("bad_promotion", "Check the discount, the funding shares, the brand and the campaign.")
	}
	if err != nil {
		return err
	}
	return setScope(ctx, q, id, p)
}

// ---------------------------------------------------------------- stores

// storeCap is the largest discount the caller may give: the admin's cap for store promotions and the
// manager's own offer limit, whichever is smaller.
func (a *Admin) storeCap(ctx context.Context, q db.Querier, p auth.Principal) (int, error) {
	limit, err := perms.OfferLimitBP(ctx, q, p)
	if err != nil {
		return 0, err
	}
	return min(limit, int(a.Settings.Int(SettingStoreMaxDiscountBP))), nil
}

// checkStorePromotion holds a store's own promotion to its cap and to the products it sells.
func checkStorePromotion(ctx context.Context, q db.Querier, storeID string, p Promotion, capBP int) error {
	tooBig := httpx.Forbidden("This promotion is bigger than you may run here.")
	// Every named product (and the gift) must be sold by this store.
	ids := slices.Clone(p.ProductIDs)
	if p.Rule.GiftProductID != "" {
		ids = append(ids, p.Rule.GiftProductID)
	}
	var foreign int
	if err := q.QueryRow(ctx, `SELECT count(*) FROM unnest($1::uuid[]) pid WHERE NOT EXISTS
		(SELECT 1 FROM offers o WHERE o.product_id = pid AND o.store_id::text = $2 AND o.is_active)`, ids, storeID).Scan(&foreign); err != nil {
		return err
	}
	if foreign > 0 {
		return httpx.Unprocessable("bad_products", "Choose products your store sells.")
	}
	// The prices it covers, to hold amounts off to the same cap as percentages.
	args := []any{}
	cond := TargetSQL(p, &args)
	var cheapest, dearest int64
	if err := q.QueryRow(ctx, `SELECT coalesce(min(o.price_paise), 0), coalesce(max(o.price_paise), 0)`+targetJoins+` WHERE o.is_active AND `+cond,
		args...).Scan(&cheapest, &dearest); err != nil {
		return err
	}
	if cheapest == 0 && slices.Contains(UnitKinds, p.Kind) {
		return httpx.Unprocessable("nothing_covered", "This promotion covers nothing your store sells.")
	}
	switch p.Kind {
	case KindPercent, KindClearance:
		if p.ValueBP > capBP {
			return tooBig
		}
	case KindFlat:
		if p.ValuePaise > pricing.MulBP(cheapest, capBP) {
			return tooBig
		}
	case KindPriceDrop:
		if dearest-p.Rule.PricePaise > pricing.MulBP(dearest, capBP) || p.Rule.PricePaise >= dearest {
			return tooBig
		}
	case KindBOGO:
		if p.Rule.Get*10_000/(p.Rule.Buy+p.Rule.Get) > capBP {
			return tooBig
		}
	case KindBundlePrice:
		if dearest > 0 && int64(p.Rule.BundleQty)*dearest-p.Rule.BundlePaise > pricing.MulBP(int64(p.Rule.BundleQty)*dearest, capBP) {
			return tooBig
		}
	case KindCartTier:
		if p.ValueBP > capBP || p.ValuePaise > pricing.MulBP(p.Rule.MinCartPaise, capBP) {
			return tooBig
		}
	case KindFreeGift:
		var gift int64
		if err := q.QueryRow(ctx, `SELECT coalesce(max(price_paise), 0) FROM offers WHERE product_id::text = $1 AND store_id::text = $2`,
			p.Rule.GiftProductID, storeID).Scan(&gift); err != nil {
			return err
		}
		if int64(max(p.Rule.GiftQty, 1))*gift > pricing.MulBP(p.Rule.MinCartPaise, capBP) {
			return tooBig
		}
	}
	return nil
}

// createStorePromotion proposes a promotion for the caller's store. The store funds all of it; the
// admin approves it before it shows.
func (a *Admin) createStorePromotion(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var in promotionIn
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	in.StoreIDs, in.CreatedByScope = []string{p.StoreID}, "store"
	in.FunderPlatformBP, in.FunderStoreBP, in.FunderBrandBP, in.FunderBrandID = 0, 10_000, 0, nil
	pr, err := in.check(92)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	status := "proposed"
	if in.Draft {
		status = "draft"
	}
	var id string
	err = db.WithTx(r.Context(), a.Pool, func(tx pgx.Tx) error {
		if err := perms.Require(r.Context(), tx, p, perms.RunOffers); err != nil {
			return err
		}
		capBP, err := a.storeCap(r.Context(), tx, p)
		if err != nil {
			return err
		}
		if err := checkStorePromotion(r.Context(), tx, p.StoreID, pr, capBP); err != nil {
			return err
		}
		// A merchant-funded offer sent for review commits the store's money: the owner approves it.
		if status == "proposed" {
			if err := perms.RequireOwnerConsent(r.Context(), tx, p, perms.ConsentPromotion, "", r.Header.Get(perms.ConsentHeader)); err != nil {
				return err
			}
		}
		if id, err = insertPromotion(r.Context(), tx, pr, status, "user:"+p.ID); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: httpx.ClientIP(r, a.TrustProxy), Action: "create", Entity: "promotion", EntityID: id,
			After: pr})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	pr.ID, pr.Status = id, status
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"promotion": pr, "offer": pr, "note": "HyperLocall will check the promotion before it shows."})
}

// updateStorePromotion edits one of the store's promotions that is not running yet (it goes back for
// review), or pauses or ends a running one (body {"status":"paused"|"ended"}).
func (a *Admin) updateStorePromotion(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var in promotionIn
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	id := r.PathValue("id")
	err := db.WithTx(r.Context(), a.Pool, func(tx pgx.Tx) error {
		if err := perms.Require(r.Context(), tx, p, perms.RunOffers); err != nil {
			return err
		}
		cur, err := LoadPromotion(r.Context(), tx, id)
		if err != nil {
			return err
		}
		if cur.CreatedByScope != "store" || !slices.Equal(cur.StoreIDs, []string{p.StoreID}) {
			return httpx.NotFound("No such promotion.") // another store's promotion is not even named
		}
		if in.Kind == "" && in.Status != "" {
			return a.stopPromotion(r, tx, p, cur, in.Status)
		}
		if !slices.Contains([]string{"draft", "proposed", "rejected"}, cur.Status) {
			return httpx.Conflict("promotion_running", "A running promotion cannot be changed: end it and start a new one.")
		}
		in.StoreIDs, in.CreatedByScope = []string{p.StoreID}, "store"
		in.FunderPlatformBP, in.FunderStoreBP, in.FunderBrandBP, in.FunderBrandID = 0, 10_000, 0, nil
		pr, err := in.check(92)
		if err != nil {
			return err
		}
		capBP, err := a.storeCap(r.Context(), tx, p)
		if err != nil {
			return err
		}
		if err := checkStorePromotion(r.Context(), tx, p.StoreID, pr, capBP); err != nil {
			return err
		}
		status := "proposed"
		if in.Draft {
			status = "draft"
		}
		if status == "proposed" {
			if err := perms.RequireOwnerConsent(r.Context(), tx, p, perms.ConsentPromotion, id, r.Header.Get(perms.ConsentHeader)); err != nil {
				return err
			}
		}
		if err := updatePromotion(r.Context(), tx, id, pr, status); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: httpx.ClientIP(r, a.TrustProxy), Action: "update", Entity: "promotion", EntityID: id,
			Before: cur, After: pr})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	a.changed(r.Context())
	w.WriteHeader(http.StatusNoContent)
}

// stopPromotion pauses or ends a promotion (as easy as starting it).
func (a *Admin) stopPromotion(r *http.Request, tx pgx.Tx, p auth.Principal, cur Promotion, status string) error {
	if status != "paused" && status != "ended" {
		return httpx.Unprocessable("bad_status", "A promotion can be paused or ended here.")
	}
	if !slices.Contains([]string{"draft", "proposed", "approved", "paused", "exhausted"}, cur.Status) {
		return httpx.Conflict("promotion_closed", "This promotion has already finished.")
	}
	if _, err := tx.Exec(r.Context(), `UPDATE promotions SET status = $2, updated_at = now() WHERE id::text = $1`, cur.ID, status); err != nil {
		return err
	}
	if err := MarkStale(r.Context(), tx, cur.ID); err != nil {
		return err
	}
	return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: httpx.ClientIP(r, a.TrustProxy), Action: status, Entity: "promotion", EntityID: cur.ID})
}

// stopStorePromotionAlias is the old "stop a store offer" route: it ends the promotion.
func (a *Admin) stopStorePromotionAlias(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	err := db.WithTx(r.Context(), a.Pool, func(tx pgx.Tx) error {
		if err := perms.Require(r.Context(), tx, p, perms.RunOffers); err != nil {
			return err
		}
		cur, err := LoadPromotion(r.Context(), tx, r.PathValue("id"))
		if err != nil {
			return err
		}
		if cur.CreatedByScope != "store" || !slices.Equal(cur.StoreIDs, []string{p.StoreID}) {
			return httpx.NotFound("No such running offer.")
		}
		return a.stopPromotion(r, tx, p, cur, "ended")
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	a.changed(r.Context())
	w.WriteHeader(http.StatusNoContent)
}

// myPromotions lists the store's own promotions and the platform and brand promotions it may join
// (only those for services the store may see; an off service's promotion is never named).
func (a *Admin) myPromotions(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	if err := perms.RequireManage(p); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	rows, err := a.Pool.Query(r.Context(), `SELECT `+promotionColumns+` FROM promotions p WHERE $1::uuid = ANY(p.store_ids) AND p.created_by_scope = 'store'
		ORDER BY p.created_at DESC LIMIT 200`, p.StoreID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	own, err := pgx.CollectRows(rows, scanPromotion)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	rows, err = a.Pool.Query(r.Context(), `SELECT `+promotionColumns+` FROM promotions p WHERE cardinality(p.store_ids) = 0
		AND p.status IN ('approved','proposed') AND p.ends_at > now() ORDER BY p.starts_at LIMIT 200`)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	open, err := pgx.CollectRows(rows, scanPromotion)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var allowed []string
	if a.StoreServices != nil {
		if allowed, err = a.StoreServices(r.Context(), p.StoreID); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
	}
	joinable := []map[string]any{}
	for _, pr := range open {
		if len(pr.ServiceKeys) > 0 && !slices.ContainsFunc(pr.ServiceKeys, func(k string) bool { return slices.Contains(allowed, k) }) {
			continue
		}
		joinable = append(joinable, map[string]any{"promotion": pr, "opted_in": slices.Contains(pr.OptIns, p.StoreID)})
	}
	if own == nil {
		own = []Promotion{}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"promotions": own, "offers": own, "joinable": joinable})
}

// optIn joins (POST) or leaves (DELETE) a platform or brand promotion that names no stores. Joining
// one the store helps fund is a money decision: the owner's alone.
func (a *Admin) optIn(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	id := r.PathValue("id")
	join := r.Method == http.MethodPost
	err := db.WithTx(r.Context(), a.Pool, func(tx pgx.Tx) error {
		if err := perms.Require(r.Context(), tx, p, perms.RunOffers); err != nil {
			return err
		}
		cur, err := LoadPromotion(r.Context(), tx, id)
		if err != nil {
			return err
		}
		if len(cur.StoreIDs) > 0 || cur.CreatedByScope == "store" || !slices.Contains([]string{"approved", "proposed"}, cur.Status) || !cur.EndsAt.After(time.Now()) {
			return httpx.NotFound("No such promotion to join.")
		}
		if a.StoreServices != nil && len(cur.ServiceKeys) > 0 {
			allowed, err := a.StoreServices(r.Context(), p.StoreID)
			if err != nil {
				return err
			}
			if !slices.ContainsFunc(cur.ServiceKeys, func(k string) bool { return slices.Contains(allowed, k) }) {
				return httpx.NotFound("No such promotion to join.")
			}
		}
		// Joining a platform promotion changes the store's prices (and may cost it a share): the
		// owner approves it by code.
		if join {
			if err := perms.RequireOwnerConsent(r.Context(), tx, p, perms.ConsentPromotionOptIn, id, r.Header.Get(perms.ConsentHeader)); err != nil {
				return err
			}
		}
		if join {
			_, err = tx.Exec(r.Context(), `INSERT INTO store_promotion_optins (promotion_id, store_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, id, p.StoreID)
		} else {
			_, err = tx.Exec(r.Context(), `DELETE FROM store_promotion_optins WHERE promotion_id::text = $1 AND store_id::text = $2`, id, p.StoreID)
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `INSERT INTO listing_dirty (offer_id) SELECT id FROM offers WHERE store_id::text = $1 ON CONFLICT DO NOTHING`, p.StoreID); err != nil {
			return err
		}
		action := "opt_in"
		if !join {
			action = "opt_out"
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: httpx.ClientIP(r, a.TrustProxy), Action: action, Entity: "promotion", EntityID: id,
			Details: map[string]string{"store_id": p.StoreID}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	Invalidate()
	a.changed(r.Context())
	w.WriteHeader(http.StatusNoContent)
}

// ---------------------------------------------------------------- the console

// checkPlatformPromotion checks what only platform and brand promotions have: the scope, and that a
// brand funds only promotions on its own products from an active brand account.
func checkPlatformPromotion(ctx context.Context, q db.Querier, p Promotion) error {
	if p.CreatedByScope != "platform" && p.CreatedByScope != "brand" {
		return httpx.Unprocessable("bad_scope", "created_by_scope is platform or brand.")
	}
	if p.CreatedByScope == "brand" && p.FunderBrandBP == 0 {
		return httpx.Unprocessable("brand_share", "A brand promotion is funded at least in part by the brand.")
	}
	if p.FunderBrandBP > 0 {
		if !slices.Equal(p.BrandIDs, []int64{*p.FunderBrandID}) {
			return httpx.Unprocessable("brand_products", "A brand funds promotions only on its own products: set brand_ids to the funding brand.")
		}
		var active bool
		if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM brand_accounts WHERE brand_id = $1 AND status = 'active')`, *p.FunderBrandID).Scan(&active); err != nil {
			return err
		}
		if !active {
			return httpx.Unprocessable("brand_account", "This brand has no active brand account.")
		}
	}
	if p.Kind == KindFreeGift {
		var ok bool
		if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM products WHERE id::text = $1 AND status = 'approved')`, p.Rule.GiftProductID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return httpx.Unprocessable("bad_gift", "Choose an approved product as the gift.")
		}
	}
	return nil
}

// adminCreate creates a platform or brand promotion (the admin acts for brands). It starts as a
// proposal (or a draft) and runs once approved.
func (a *Admin) adminCreate(w http.ResponseWriter, r *http.Request) {
	adm := auth.MustPrincipal(r)
	var in promotionIn
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.CreatedByScope == "" {
		in.CreatedByScope = "platform"
	}
	pr, err := in.check(366)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	status := "proposed"
	if in.Draft {
		status = "draft"
	}
	var id string
	err = db.WithTx(r.Context(), a.Pool, func(tx pgx.Tx) error {
		if err := checkPlatformPromotion(r.Context(), tx, pr); err != nil {
			return err
		}
		var err error
		if id, err = insertPromotion(r.Context(), tx, pr, status, "admin:"+adm.ID); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: adm.Actor(), IP: httpx.ClientIP(r, a.TrustProxy), Action: "create", Entity: "promotion", EntityID: id, After: pr})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	pr.ID, pr.Status = id, status
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"promotion": pr})
}

// adminUpdate edits a promotion that is not running (draft, proposed, rejected or paused), or pauses
// or ends one (body {"status":"paused"|"ended"}).
func (a *Admin) adminUpdate(w http.ResponseWriter, r *http.Request) {
	adm := auth.MustPrincipal(r)
	var in promotionIn
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	id := r.PathValue("id")
	err := db.WithTx(r.Context(), a.Pool, func(tx pgx.Tx) error {
		cur, err := LoadPromotion(r.Context(), tx, id)
		if err != nil {
			return err
		}
		if in.Kind == "" && in.Status != "" {
			return a.stopPromotion(r, tx, adm, cur, in.Status)
		}
		if !slices.Contains([]string{"draft", "proposed", "rejected", "paused"}, cur.Status) {
			return httpx.Conflict("promotion_running", "Pause the promotion before changing it.")
		}
		if cur.CreatedByScope == "store" {
			in.StoreIDs, in.CreatedByScope = cur.StoreIDs, "store" // a store's own promotion stays the store's
			in.FunderPlatformBP, in.FunderStoreBP, in.FunderBrandBP, in.FunderBrandID = 0, 10_000, 0, nil
		} else if in.CreatedByScope == "" {
			in.CreatedByScope = cur.CreatedByScope
		}
		pr, err := in.check(366)
		if err != nil {
			return err
		}
		if pr.CreatedByScope != "store" {
			if err := checkPlatformPromotion(r.Context(), tx, pr); err != nil {
				return err
			}
		}
		status := "proposed"
		if in.Draft {
			status = "draft"
		}
		if err := updatePromotion(r.Context(), tx, id, pr, status); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: adm.Actor(), IP: httpx.ClientIP(r, a.TrustProxy), Action: "update", Entity: "promotion", EntityID: id,
			Before: cur, After: pr})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	a.changed(r.Context())
	w.WriteHeader(http.StatusNoContent)
}

// adminList lists promotions (?status=, ?scope=platform|store|brand, ?store_id=).
func (a *Admin) adminList(w http.ResponseWriter, r *http.Request) {
	qs := r.URL.Query()
	rows, err := a.Pool.Query(r.Context(), `SELECT `+promotionColumns+` FROM promotions p
		WHERE ($1 = '' OR p.status = $1) AND ($2 = '' OR p.created_by_scope = $2) AND ($3 = '' OR $3 = ANY(p.store_ids::text[]))
		ORDER BY p.created_at DESC LIMIT 500`, qs.Get("status"), qs.Get("scope"), qs.Get("store_id"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, scanPromotion)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if list == nil {
		list = []Promotion{}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"promotions": list})
}

// adminDecide approves, rejects or pauses a promotion (/v1/admin/promotions/{id}/{decision}).
// Approving runs the honesty guards: no MRP rise inside the lock window, a real gift, and money in
// the brand's wallet for a brand-funded share.
func (a *Admin) adminDecide(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Note string `json:"note"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := a.decide(r, r.PathValue("id"), r.PathValue("decision"), in.Note); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// decide applies one decision.
func (a *Admin) decide(r *http.Request, id, decision, note string) error {
	adm := auth.MustPrincipal(r)
	next := map[string]string{"approve": "approved", "reject": "rejected", "pause": "paused"}[decision]
	if next == "" {
		return httpx.NotFound("No such decision.")
	}
	note = strings.TrimSpace(note)
	if next == "rejected" && len([]rune(note)) < 3 {
		return httpx.Unprocessable("note_needed", "Say why, so it can be fixed.")
	}
	err := db.WithTx(r.Context(), a.Pool, func(tx pgx.Tx) error {
		cur, err := LoadPromotion(r.Context(), tx, id)
		if err != nil {
			return err
		}
		allowedFrom := map[string][]string{"approved": {"proposed", "paused", "exhausted"}, "rejected": {"proposed", "draft"}, "paused": {"approved", "exhausted"}}
		if !slices.Contains(allowedFrom[next], cur.Status) {
			return httpx.Conflict("bad_state", "This promotion is "+cur.Status+".")
		}
		if next == "approved" {
			if !cur.EndsAt.After(time.Now()) {
				return httpx.Conflict("ended", "This promotion's end date has passed.")
			}
			n, err := MRPRaised(r.Context(), tx, cur, int(a.Settings.Int(SettingMRPLockDays)))
			if err != nil {
				return err
			}
			if n > 0 {
				return &httpx.Error{Status: 422, Code: "mrp_raised", Message: "The MRP of something this promotion covers went up shortly before it starts. That is not allowed before a sale.",
					Details: map[string]any{"offers": n, "lock_days": a.Settings.Int(SettingMRPLockDays)}}
			}
			if cur.CreatedByScope != "store" {
				if err := checkPlatformPromotion(r.Context(), tx, cur); err != nil {
					return err
				}
			}
			if cur.FunderBrandBP > 0 {
				left, err := BrandAvailable(r.Context(), tx, *cur.FunderBrandID)
				if err != nil {
					return err
				}
				if left <= 0 {
					return httpx.Unprocessable("brand_wallet_empty", "The brand's wallet is empty. Top it up before approving.")
				}
			}
		}
		if _, err := tx.Exec(r.Context(), `UPDATE promotions SET status = $2, status_note = $3, decided_by = $4, updated_at = now() WHERE id::text = $1`,
			id, next, note, "admin:"+adm.ID); err != nil {
			return err
		}
		if err := MarkStale(r.Context(), tx, id); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: adm.Actor(), IP: httpx.ClientIP(r, a.TrustProxy), Action: decision, Entity: "promotion", EntityID: id,
			Details: map[string]string{"note": note}})
	})
	if err == nil {
		Invalidate()
		a.changed(r.Context())
	}
	return err
}

// listStoreOffersAlias is the old store-offer review list (?status=pending → proposed).
func (a *Admin) listStoreOffersAlias(w http.ResponseWriter, r *http.Request) {
	status := r.URL.Query().Get("status")
	switch status {
	case "", "pending":
		status = "proposed"
	case "stopped":
		status = "ended"
	}
	rows, err := a.Pool.Query(r.Context(), `SELECT `+promotionColumns+` FROM promotions p WHERE p.created_by_scope = 'store' AND p.status = $1
		ORDER BY p.created_at LIMIT 500`, status)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, scanPromotion)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if list == nil {
		list = []Promotion{}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"offers": list, "promotions": list})
}

// decideStoreOfferAlias is the old store-offer decision: {"decision":"approve"|"reject","note":"..."}.
func (a *Admin) decideStoreOfferAlias(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Decision string `json:"decision"`
		Note     string `json:"note"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.Decision != "approve" && in.Decision != "reject" {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_decision", "Approve, or reject with a reason."))
		return
	}
	if err := a.decide(r, r.PathValue("id"), in.Decision, in.Note); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// changed clears the cached promotions and the merchandising pages after a change.
func (a *Admin) changed(ctx context.Context) {
	Invalidate()
	if a.Changed != nil {
		a.Changed(ctx)
	}
}
