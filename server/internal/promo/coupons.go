// Package promo holds platform coupons and automatic promotions (docs/BACKEND_MERCHANDISING.md).
//
// Coupons are codes the customer types; the pricing engine applies one and this package decides
// whether it may be used, records each use once per order, and gives it back if the order is
// cancelled (abuse checks: per-person limits, new-customer-only coupons, many accounts on one phone).
//
// Promotions need no code: stores propose their own within their cap, the admin creates platform
// and brand-funded ones (acting for brands), and approves every one. The engine (engine.go) picks the
// best per-unit promotion for each offer and works out basket deals; uses are recorded in the order
// transaction with exact budget and stock-cap checks and given back when an order is cancelled.
package promo

import (
	"context"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/perms"
	"hyperlocall/internal/places"
	"hyperlocall/internal/pricing"
	"hyperlocall/internal/settings"
)

// init registers the coupon abuse setting.
func init() {
	settings.Register(settings.Def{Key: "promo.max_accounts_per_device", Group: "Coupons", Kind: settings.KindNumber, Default: "2", Min: 1, Max: 20,
		Label: "Accounts on one phone that may use the same coupon", Help: "Stops one person collecting a coupon many times with new numbers."})
}

// Coupon is a platform coupon as the console sees it.
type Coupon struct {
	ID               string    `json:"id"`
	Code             string    `json:"code"`
	Title            string    `json:"title"`
	Kind             string    `json:"kind"`
	ValueBP          int       `json:"value_bp"`
	ValuePaise       int64     `json:"value_paise"`
	MaxDiscountPaise int64     `json:"max_discount_paise"`
	MinCartPaise     int64     `json:"min_cart_paise"`
	PlatformShareBP  int       `json:"platform_share_bp"`
	StartsAt         time.Time `json:"starts_at"`
	EndsAt           time.Time `json:"ends_at"`
	MaxUses          int       `json:"max_uses"`
	PerUserLimit     int       `json:"per_user_limit"`
	NewCustomersOnly bool      `json:"new_customers_only"`
	ServiceKeys      []string  `json:"service_keys"`
	CityIDs          []int64   `json:"city_ids"`
	IsActive         bool      `json:"is_active"`
	// IsListed shows the coupon in the customer app's Offers tab (GET /v1/coupons).
	IsListed bool `json:"is_listed"`
	Uses     int  `json:"uses"`
}

// couponColumns are the columns read into Coupon.
const couponColumns = `id, code, title, kind, value_bp, value_paise, max_discount_paise, min_cart_paise, platform_share_bp, starts_at, ends_at,
	max_uses, per_user_limit, new_customers_only, service_keys, city_ids, is_active, is_listed,
	(SELECT count(*) FROM coupon_uses u WHERE u.coupon_id = coupons.id AND u.reversed_at IS NULL)`

// scanCoupon reads one Coupon row.
func scanCoupon(row pgx.CollectableRow) (Coupon, error) {
	var c Coupon
	return c, row.Scan(&c.ID, &c.Code, &c.Title, &c.Kind, &c.ValueBP, &c.ValuePaise, &c.MaxDiscountPaise, &c.MinCartPaise, &c.PlatformShareBP,
		&c.StartsAt, &c.EndsAt, &c.MaxUses, &c.PerUserLimit, &c.NewCustomersOnly, &c.ServiceKeys, &c.CityIDs, &c.IsActive, &c.IsListed, &c.Uses)
}

// Use describes a planned use of a coupon (for checking).
type Use struct {
	Code       string
	UserID     string
	StoreID    string // the shop the order is from ("" = none)
	ServiceKey string
	CityID     int64
	DeviceHash string // a hash of the phone's install id ("" when unknown)
	Now        time.Time
}

// errNoCoupon is the single answer for an unknown, expired or used-up coupon.
var errNoCoupon = httpx.Unprocessable("coupon_not_valid", "This coupon cannot be used on this order.")

// Check decides whether a coupon may be used and returns it in the pricing engine's form. The
// minimum basket is checked by the engine (so the customer sees the exact shortfall).
func Check(ctx context.Context, q db.Querier, s *settings.Store, u Use) (*pricing.Coupon, error) {
	code := strings.ToUpper(strings.TrimSpace(u.Code))
	if !codePattern.MatchString(code) {
		return nil, errNoCoupon
	}
	rows, err := q.Query(ctx, `SELECT `+couponColumns+` FROM coupons WHERE code = $1`, code)
	if err != nil {
		return nil, err
	}
	c, err := pgx.CollectExactlyOneRow(rows, scanCoupon)
	if db.IsNoRows(err) {
		return nil, errNoCoupon
	}
	if err != nil {
		return nil, err
	}
	if !c.IsActive || u.Now.Before(c.StartsAt) || !u.Now.Before(c.EndsAt) || (c.MaxUses > 0 && c.Uses >= c.MaxUses) ||
		(len(c.ServiceKeys) > 0 && !slices.Contains(c.ServiceKeys, u.ServiceKey)) || (len(c.CityIDs) > 0 && !slices.Contains(c.CityIDs, u.CityID)) {
		return nil, errNoCoupon
	}
	// A coupon the shop pays (part of) works only on shops whose owner joined it.
	if c.PlatformShareBP < 10000 && u.StoreID != "" {
		var joined bool
		if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM coupon_stores WHERE coupon_id::text = $1 AND store_id::text = $2)`, c.ID, u.StoreID).Scan(&joined); err != nil {
			return nil, err
		}
		if !joined {
			return nil, httpx.Unprocessable("coupon_store_not_joined", "This shop has not joined this offer.")
		}
	}
	var mine int
	if err := q.QueryRow(ctx, `SELECT count(*) FROM coupon_uses WHERE coupon_id = $1 AND user_id::text = $2 AND reversed_at IS NULL`, c.ID, u.UserID).Scan(&mine); err != nil {
		return nil, err
	}
	if mine >= c.PerUserLimit {
		return nil, httpx.Unprocessable("coupon_used", "You have already used this coupon.")
	}
	if c.NewCustomersOnly {
		if n, err := ordersOf(ctx, q, u.UserID); err != nil {
			return nil, err
		} else if n > 0 {
			return nil, httpx.Unprocessable("coupon_new_customers", "This coupon is for your first order.")
		}
	}
	if u.DeviceHash != "" {
		var accounts int
		if err := q.QueryRow(ctx, `SELECT count(DISTINCT user_id) FROM coupon_uses WHERE coupon_id = $1 AND device_hash = $2 AND reversed_at IS NULL
			AND user_id::text <> $3`, c.ID, u.DeviceHash, u.UserID).Scan(&accounts); err != nil {
			return nil, err
		}
		if int64(accounts) >= s.Int("promo.max_accounts_per_device") {
			return nil, httpx.Unprocessable("coupon_device_limit", "This coupon has already been used on this phone.")
		}
	}
	return &pricing.Coupon{Code: c.Code, Kind: c.Kind, ValueBP: c.ValueBP, ValuePaise: c.ValuePaise, MaxDiscountPaise: c.MaxDiscountPaise,
		MinCartPaise: c.MinCartPaise, PlatformShareBP: c.PlatformShareBP}, nil
}

// ordersOf counts a person's orders that were placed and not cancelled. Step 7 replaces it with the
// orders module's own count.
var ordersOf = func(ctx context.Context, q db.Querier, userID string) (int, error) { return 0, nil }

// SetOrderCounter lets the orders module answer "how many orders has this person placed?".
func SetOrderCounter(f func(ctx context.Context, q db.Querier, userID string) (int, error)) {
	ordersOf = f
}

// Redeem records a coupon's use by an order, inside the order's transaction. A coupon used twice by
// the same order counts once. The coupon row is locked, so the overall limit holds under a rush.
func Redeem(ctx context.Context, q db.Querier, code, userID, orderRef, deviceHash string, discountPaise int64) error {
	var id string
	var maxUses, used int
	err := q.QueryRow(ctx, `SELECT id::text, max_uses FROM coupons WHERE code = $1 FOR UPDATE`, strings.ToUpper(code)).Scan(&id, &maxUses)
	if db.IsNoRows(err) {
		return errNoCoupon
	}
	if err != nil {
		return err
	}
	if err := q.QueryRow(ctx, `SELECT count(*) FROM coupon_uses WHERE coupon_id::text = $1 AND reversed_at IS NULL AND reference <> $2`, id, orderRef).Scan(&used); err != nil {
		return err
	}
	if maxUses > 0 && used >= maxUses {
		return httpx.Conflict("coupon_used_up", "This coupon has just run out.")
	}
	_, err = q.Exec(ctx, `INSERT INTO coupon_uses (coupon_id, user_id, reference, discount_paise, device_hash) VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (coupon_id, reference) DO NOTHING`, id, userID, orderRef, discountPaise, deviceHash)
	return err
}

// Reverse gives a coupon and the order's promotion uses back when its order is cancelled: the
// coupon use stops counting, and each promotion gets its budget and units back.
func Reverse(ctx context.Context, q db.Querier, orderRef string) error {
	if _, err := q.Exec(ctx, `UPDATE coupon_uses SET reversed_at = now() WHERE reference = $1 AND reversed_at IS NULL`, orderRef); err != nil {
		return err
	}
	return reverseUses(ctx, q, orderRef)
}

// codePattern is the shape of a coupon code.
var codePattern = regexp.MustCompile(`^[A-Z0-9]{3,20}$`)

// Admin serves the console's coupons and promotions, and the Partner app's promotions.
type Admin struct {
	// Pool is the database.
	Pool *pgxpool.Pool
	// Tokens checks sign-in.
	Tokens *auth.Tokens
	// Settings holds the merchandising caps.
	Settings *settings.Store
	// StoreServices lists the services a store may see (the switchboard); promotions for other
	// services are never shown to it. nil = no filter.
	StoreServices func(ctx context.Context, storeID string) ([]string, error)
	// Changed is called after a promotion changes, so cached pages are built again (nil = nothing).
	Changed func(ctx context.Context)
	// TrustProxy makes ClientIP read X-Forwarded-For (behind Caddy only).
	TrustProxy bool
}

// Routes registers the console and Partner app endpoints of this package.
func (a *Admin) Routes(mux *http.ServeMux) {
	edit := perms.AdminRoute(a.Tokens, perms.AdminPromoEdit)
	mux.Handle("GET /v1/admin/coupons", edit(http.HandlerFunc(a.listCoupons)))
	mux.Handle("POST /v1/admin/coupons", edit(http.HandlerFunc(a.saveCoupon)))
	mux.Handle("PATCH /v1/admin/coupons/{id}", edit(http.HandlerFunc(a.setCouponActive)))
	// The customer app's Offers tab: the coupons the admin listed, for the city at the point.
	mux.HandleFunc("GET /v1/coupons", a.listedCoupons)
	mux.Handle("GET /v1/admin/promotions", edit(http.HandlerFunc(a.adminList)))
	mux.Handle("POST /v1/admin/promotions", edit(http.HandlerFunc(a.adminCreate)))
	mux.Handle("PATCH /v1/admin/promotions/{id}", edit(http.HandlerFunc(a.adminUpdate)))
	mux.Handle("POST /v1/admin/promotions/{id}/{decision}", edit(http.HandlerFunc(a.adminDecide)))
	// The old store-offer review answers as an alias of promotions.
	mux.Handle("GET /v1/admin/store-offers", edit(http.HandlerFunc(a.listStoreOffersAlias)))
	mux.Handle("POST /v1/admin/store-offers/{id}/decision", edit(http.HandlerFunc(a.decideStoreOfferAlias)))

	partner := a.Tokens.Require([]string{auth.KindPartner})
	mux.Handle("GET /v1/partner/promotions", partner(http.HandlerFunc(a.myPromotions)))
	mux.Handle("POST /v1/partner/promotions", partner(http.HandlerFunc(a.createStorePromotion)))
	mux.Handle("PATCH /v1/partner/promotions/{id}", partner(http.HandlerFunc(a.updateStorePromotion)))
	mux.Handle("POST /v1/partner/promotions/{id}/opt-in", partner(http.HandlerFunc(a.optIn)))
	mux.Handle("DELETE /v1/partner/promotions/{id}/opt-in", partner(http.HandlerFunc(a.optIn)))
	// The old store-offer routes answer as aliases.
	mux.Handle("GET /v1/partner/offers/promotions", partner(http.HandlerFunc(a.myPromotions)))
	mux.Handle("POST /v1/partner/offers/promotions", partner(http.HandlerFunc(a.createStorePromotion)))
	mux.Handle("POST /v1/partner/offers/promotions/{id}/stop", partner(http.HandlerFunc(a.stopStorePromotionAlias)))
	a.shopRoutes(mux)
}

// listCoupons lists every coupon.
func (a *Admin) listCoupons(w http.ResponseWriter, r *http.Request) {
	rows, err := a.Pool.Query(r.Context(), `SELECT `+couponColumns+` FROM coupons ORDER BY created_at DESC LIMIT 500`)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, scanCoupon)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"coupons": list})
}

// saveCoupon creates a coupon. A coupon the platform pays for is a money decision: only the owner
// may create one with a platform share above zero.
func (a *Admin) saveCoupon(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var c Coupon
	if err := httpx.DecodeJSON(w, r, &c); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	c.Code = strings.ToUpper(strings.TrimSpace(c.Code))
	var v httpx.Validator
	v.Check(codePattern.MatchString(c.Code), "code", "3 to 20 capital letters and digits")
	c.Title = v.Text("title", c.Title, 2, 80)
	v.Check(c.Kind == "percent" || c.Kind == "flat" || c.Kind == "free_delivery", "kind", "must be percent, flat or free_delivery")
	v.Check(c.Kind != "percent" || (c.ValueBP > 0 && c.ValueBP <= 10000 && c.MaxDiscountPaise > 0), "value_bp", "a percent coupon needs a value and a maximum discount")
	v.Check(c.Kind != "flat" || c.ValuePaise > 0, "value_paise", "a flat coupon needs a value")
	v.Check(c.MinCartPaise >= 0 && c.MaxDiscountPaise >= 0 && c.ValuePaise >= 0, "min_cart_paise", "amounts cannot be negative")
	v.Check(c.PlatformShareBP >= 0 && c.PlatformShareBP <= 10000, "platform_share_bp", "must be 0 to 10000")
	v.Check(c.EndsAt.After(c.StartsAt) && c.EndsAt.After(time.Now()), "ends_at", "must end after it starts, in the future")
	v.Check(c.PerUserLimit >= 1 && c.PerUserLimit <= 100, "per_user_limit", "must be 1 to 100")
	v.Check(c.MaxUses >= 0, "max_uses", "cannot be negative")
	if err := v.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if c.PlatformShareBP > 0 && p.Role != auth.RoleOwner {
		httpx.WriteError(w, r, httpx.Forbidden("Only the owner can create a coupon the platform pays for."))
		return
	}
	if c.ServiceKeys == nil {
		c.ServiceKeys = []string{}
	}
	if c.CityIDs == nil {
		c.CityIDs = []int64{}
	}
	err := db.WithTx(r.Context(), a.Pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(r.Context(), `INSERT INTO coupons (code, title, kind, value_bp, value_paise, max_discount_paise, min_cart_paise, platform_share_bp,
			starts_at, ends_at, max_uses, per_user_limit, new_customers_only, service_keys, city_ids, created_by, is_listed)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17) RETURNING id::text`,
			c.Code, c.Title, c.Kind, c.ValueBP, c.ValuePaise, c.MaxDiscountPaise, c.MinCartPaise, c.PlatformShareBP, c.StartsAt, c.EndsAt,
			c.MaxUses, c.PerUserLimit, c.NewCustomersOnly, c.ServiceKeys, c.CityIDs, p.ID, c.IsListed).Scan(&c.ID)
		if db.IsUniqueViolation(err, "") {
			return httpx.Conflict("code_taken", "A coupon with this code exists.")
		}
		if err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: httpx.ClientIP(r, a.TrustProxy), Action: "create", Entity: "coupon", EntityID: c.Code, After: c})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"coupon": c})
}

// setCouponActive switches a coupon on or off, or lists it for customers. Body: {"is_active": false}
// and/or {"is_listed": true}.
func (a *Admin) setCouponActive(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var in struct {
		IsActive *bool `json:"is_active,omitempty"`
		IsListed *bool `json:"is_listed,omitempty"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.IsActive == nil && in.IsListed == nil {
		httpx.WriteError(w, r, httpx.BadRequest("nothing_to_change", "Send is_active or is_listed."))
		return
	}
	err := db.WithTx(r.Context(), a.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(r.Context(), `UPDATE coupons SET is_active = coalesce($2, is_active), is_listed = coalesce($3, is_listed) WHERE id::text = $1`,
			r.PathValue("id"), in.IsActive, in.IsListed)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return httpx.NotFound("No such coupon.")
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: httpx.ClientIP(r, a.TrustProxy), Action: "set_active", Entity: "coupon",
			EntityID: r.PathValue("id"), After: in})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ListedCoupon is a coupon as the customer app's Offers tab shows it.
type ListedCoupon struct {
	Code             string    `json:"code"`
	Title            string    `json:"title"`
	Kind             string    `json:"kind"`
	ValueBP          int       `json:"value_bp"`
	ValuePaise       int64     `json:"value_paise"`
	MaxDiscountPaise int64     `json:"max_discount_paise"`
	MinCartPaise     int64     `json:"min_cart_paise"`
	EndsAt           time.Time `json:"ends_at"`
	NewCustomersOnly bool      `json:"new_customers_only"`
	ServiceKeys      []string  `json:"service_keys"`
}

// listedCoupons answers GET /v1/coupons?lat=&lng=: the coupons the admin listed that are on now,
// for the city at the point and not used up. Outside a served area the list is empty. Whether a
// coupon fits a cart is still decided when it is applied.
func (a *Admin) listedCoupons(w http.ResponseWriter, r *http.Request) {
	lat, okLat := httpx.QueryFloat(r, "lat")
	lng, okLng := httpx.QueryFloat(r, "lng")
	if !okLat || !okLng || lat < -90 || lat > 90 || lng < -180 || lng > 180 {
		httpx.WriteError(w, r, httpx.BadRequest("location_required", "Send lat and lng."))
		return
	}
	_, city, ok, err := places.ZoneAt(r.Context(), a.Pool, lat, lng)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list := []ListedCoupon{}
	if ok {
		rows, err := a.Pool.Query(r.Context(), `SELECT code, title, kind, value_bp, value_paise, max_discount_paise, min_cart_paise, ends_at,
			new_customers_only, service_keys FROM coupons c
			WHERE is_active AND is_listed AND now() BETWEEN starts_at AND ends_at
			  AND (cardinality(city_ids) = 0 OR $1 = ANY(city_ids))
			  AND (max_uses = 0 OR (SELECT count(*) FROM coupon_uses u WHERE u.coupon_id = c.id AND u.reversed_at IS NULL) < max_uses)
			ORDER BY ends_at, code LIMIT 50`, city)
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		if list, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (ListedCoupon, error) {
			var c ListedCoupon
			return c, row.Scan(&c.Code, &c.Title, &c.Kind, &c.ValueBP, &c.ValuePaise, &c.MaxDiscountPaise, &c.MinCartPaise, &c.EndsAt,
				&c.NewCustomersOnly, &c.ServiceKeys)
		}); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
	}
	w.Header().Set("Cache-Control", "private, max-age=60")
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"coupons": list})
}
