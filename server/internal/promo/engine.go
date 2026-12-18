package promo

// The promotion engine: pure functions with no database, so the same rules price listings (via
// listing_facts) and the basket (live), and are unit-tested on their own. All money is int64 paise and
// rates are basis points; nothing here ever uses floats.

import (
	"errors"
	"slices"
	"sort"
	"time"

	"hyperlocall/internal/pricing"
)

// Promotion kinds.
const (
	KindPercent     = "percent"      // value_bp off each unit
	KindFlat        = "flat"         // value_paise off each unit
	KindPriceDrop   = "price_drop"   // each unit sells at rule.price_paise
	KindClearance   = "clearance"    // value_bp off units with a batch expiring soon
	KindBOGO        = "bogo"         // buy rule.buy, get rule.get of the same product free
	KindBundlePrice = "bundle_price" // rule.bundle_qty units for rule.bundle_paise
	KindCartTier    = "cart_tier"    // value_paise or value_bp off once the matched basket reaches rule.min_cart_paise
	KindFreeGift    = "free_gift"    // rule.gift_product_id free once the matched basket reaches rule.min_cart_paise
)

// UnitKinds lower the price of each unit; they show in lists and on product pages.
var UnitKinds = []string{KindPercent, KindFlat, KindPriceDrop, KindClearance}

// CartKinds are worked out on the basket and shown as their own lines on the bill.
var CartKinds = []string{KindBOGO, KindBundlePrice, KindCartTier, KindFreeGift}

// AllKinds lists every promotion kind.
var AllKinds = append(append([]string{}, UnitKinds...), CartKinds...)

// Audiences a promotion (or hero) may target. "all" reaches everyone.
const (
	AudienceAll       = "all"
	AudienceNew       = "new"       // no delivered order yet
	AudienceReturning = "returning" // at least one delivered order
	AudienceLapsed    = "lapsed"    // last delivered order longer ago than merch.lapsed_days
	AudienceMember    = "member"    // has an active morning subscription
)

// Rule holds the kind-specific values of a promotion (stored as JSON).
type Rule struct {
	// PricePaise is the new unit price of a price drop.
	PricePaise int64 `json:"price_paise,omitempty"`
	// Buy and Get: buy Buy units of a product, get Get more of it free (BOGO).
	Buy int `json:"buy,omitempty"`
	Get int `json:"get,omitempty"`
	// BundleQty units cost BundlePaise together ("2 for ₹99").
	BundleQty   int   `json:"bundle_qty,omitempty"`
	BundlePaise int64 `json:"bundle_paise,omitempty"`
	// MinCartPaise is the matched basket value a cart tier or free gift needs.
	MinCartPaise int64 `json:"min_cart_paise,omitempty"`
	// GiftProductID and GiftQty are the free gift (sold by the same store, from real stock).
	GiftProductID string `json:"gift_product_id,omitempty"`
	GiftQty       int    `json:"gift_qty,omitempty"`
	// ExpiryDays: clearance applies to units with a batch expiring within this many days.
	ExpiryDays int `json:"expiry_days,omitempty"`
}

// Promotion is one automatic discount as the engine sees it.
type Promotion struct {
	ID               string    `json:"id"`
	Title            string    `json:"title_en"`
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
	FunderBrandID    *int64    `json:"funder_brand_id,omitempty"`
	BudgetPaise      int64     `json:"budget_paise"`
	SpentPaise       int64     `json:"spent_paise"`
	StockCapUnits    int       `json:"stock_cap_units"`
	UnitsUsed        int       `json:"units_used"`
	PerUserLimit     int       `json:"per_user_limit"`
	Priority         int       `json:"priority"`
	Stackable        bool      `json:"stackable"`
	CampaignID       *string   `json:"campaign_id,omitempty"`
	CreatedByScope   string    `json:"created_by_scope"`
	StartsAt         time.Time `json:"starts_at"`
	EndsAt           time.Time `json:"ends_at"`
	Status           string    `json:"status"`
	StatusNote       string    `json:"status_note"`
	// OptIns are the stores that joined a promotion naming no stores.
	OptIns []string `json:"opt_ins,omitempty"`
	// MinPricePaise and MaxPricePaise limit it to offers priced in that range (0 = no limit) (G4).
	MinPricePaise int64 `json:"min_price_paise"`
	MaxPricePaise int64 `json:"max_price_paise"`
	// SavedListIDs limit it to the products in these saved lists; ListProducts holds them (loaded).
	SavedListIDs []string `json:"saved_list_ids"`
	ListProducts []string `json:"-"`
}

// Target is one offer (a store's price for a product) as the engine sees it.
type Target struct {
	OfferID    string
	StoreID    string
	ProductID  string
	CategoryID int64
	BrandID    *int64
	Tags       []string
	ServiceKey string
	CityID     int64
	// PricePaise is the offer's own price (the base); MRPPaise its MRP.
	PricePaise int64
	MRPPaise   int64
	// ExpiresInDays is how soon the first batch with stock expires (nil = no dated batch).
	ExpiresInDays *int
}

// Limits are the admin's caps on all promotions together.
type Limits struct {
	// MaxTotalBP caps the total per-unit discount as a share of the base price (0 = no cap).
	MaxTotalBP int
	// FloorPaise is the lowest price any promotion may leave.
	FloorPaise int64
}

// Part is one promotion's share of a discount, with who funds it.
type Part struct {
	PromotionID string `json:"promotion_id"`
	Title       string `json:"title"`
	Kind        string `json:"kind"`
	// Paise is the discount per unit (per-unit kinds) or in total (cart kinds).
	Paise      int64     `json:"paise"`
	PlatformBP int       `json:"platform_bp"`
	StoreBP    int       `json:"store_bp"`
	BrandBP    int       `json:"brand_bp"`
	BrandID    *int64    `json:"brand_id,omitempty"`
	EndsAt     time.Time `json:"ends_at"`
}

// Priced is an offer's price after per-unit promotions.
type Priced struct {
	BasePaise      int64 `json:"base_paise"`
	EffectivePaise int64 `json:"effective_paise"`
	DiscountPaise  int64 `json:"discount_paise"` // per unit, from promotions only
	Parts          []Part
}

// Best returns the first part (the leading promotion), or nil.
func (p Priced) Best() *Part {
	if len(p.Parts) == 0 {
		return nil
	}
	return &p.Parts[0]
}

// DiscountBP is the honest discount shown to customers: (MRP − effective) / MRP, never typed by hand.
func DiscountBP(mrpPaise, effectivePaise int64) int {
	if mrpPaise <= 0 || effectivePaise >= mrpPaise {
		return 0
	}
	return int((mrpPaise - effectivePaise) * 10_000 / mrpPaise)
}

// Running reports whether a promotion is approved, inside its dates and within its budget and stock cap.
func (p Promotion) Running(now time.Time) bool {
	if p.Status != "approved" || now.Before(p.StartsAt) || !now.Before(p.EndsAt) {
		return false
	}
	if p.BudgetPaise > 0 && p.SpentPaise >= p.BudgetPaise {
		return false
	}
	if p.StockCapUnits > 0 && p.UnitsUsed >= p.StockCapUnits {
		return false
	}
	return true
}

// UnitsLeft is how many units a stock-capped deal still has (-1 = no cap).
func (p Promotion) UnitsLeft() int {
	if p.StockCapUnits == 0 {
		return -1
	}
	return max(p.StockCapUnits-p.UnitsUsed, 0)
}

// Matches reports whether a promotion covers an offer for a customer in these audiences. Every
// non-empty filter must match; a promotion naming no stores covers only stores that opted in.
func (p Promotion) Matches(t Target, audiences []string) bool {
	if len(p.StoreIDs) > 0 {
		if !slices.Contains(p.StoreIDs, t.StoreID) {
			return false
		}
	} else if !slices.Contains(p.OptIns, t.StoreID) {
		return false
	}
	if len(p.ProductIDs) > 0 && !slices.Contains(p.ProductIDs, t.ProductID) {
		return false
	}
	if len(p.CategoryIDs) > 0 && !slices.Contains(p.CategoryIDs, t.CategoryID) {
		return false
	}
	if len(p.BrandIDs) > 0 && (t.BrandID == nil || !slices.Contains(p.BrandIDs, *t.BrandID)) {
		return false
	}
	if len(p.TagSlugs) > 0 && !slices.ContainsFunc(p.TagSlugs, func(s string) bool { return slices.Contains(t.Tags, s) }) {
		return false
	}
	if len(p.ServiceKeys) > 0 && !slices.Contains(p.ServiceKeys, t.ServiceKey) {
		return false
	}
	if len(p.CityIDs) > 0 && !slices.Contains(p.CityIDs, t.CityID) {
		return false
	}
	if !p.InPriceRange(t.PricePaise) {
		return false
	}
	if len(p.SavedListIDs) > 0 && !slices.Contains(p.ListProducts, t.ProductID) {
		return false
	}
	audience := p.Audience
	if audience == "" {
		audience = AudienceAll
	}
	return audience == AudienceAll || slices.Contains(audiences, audience)
}

// InPriceRange reports whether a price is inside the promotion's price range (G4).
func (p Promotion) InPriceRange(price int64) bool {
	if p.MinPricePaise > 0 && price < p.MinPricePaise {
		return false
	}
	return p.MaxPricePaise <= 0 || price <= p.MaxPricePaise
}

// unitDiscount is a per-unit promotion's discount on one unit of an offer (0 = it does not apply).
func (p Promotion) unitDiscount(t Target) int64 {
	price := t.PricePaise
	var d int64
	switch p.Kind {
	case KindPercent:
		d = pricing.MulBP(price, p.ValueBP)
	case KindFlat:
		d = p.ValuePaise
	case KindPriceDrop:
		if p.Rule.PricePaise > 0 {
			d = price - p.Rule.PricePaise
		}
	case KindClearance:
		if t.ExpiresInDays != nil && *t.ExpiresInDays <= p.Rule.ExpiryDays {
			d = pricing.MulBP(price, p.ValueBP)
		}
	}
	if p.MaxDiscountPaise > 0 {
		d = min(d, p.MaxDiscountPaise)
	}
	return max(0, min(d, price))
}

// part turns a promotion and an amount into a funded part.
func (p Promotion) part(paise int64) Part {
	return Part{PromotionID: p.ID, Title: p.Title, Kind: p.Kind, Paise: paise, PlatformBP: p.FunderPlatformBP, StoreBP: p.FunderStoreBP,
		BrandBP: p.FunderBrandBP, BrandID: p.FunderBrandID, EndsAt: p.EndsAt}
}

// better orders candidates: the bigger discount first, then the lower priority number, then the id
// (so the same input always gives the same answer).
func better(a, b Promotion, da, db int64) bool {
	if da != db {
		return da > db
	}
	if a.Priority != b.Priority {
		return a.Priority < b.Priority
	}
	return a.ID < b.ID
}

// Best prices qty units of an offer: the best non-stackable per-unit promotion, plus every stackable
// one, all measured on the base price, then held to the total cap and the price floor. A
// stock-capped deal applies only when it has at least qty units left.
func Best(promos []Promotion, t Target, qty int, audiences []string, now time.Time, lim Limits) Priced {
	out := Priced{BasePaise: t.PricePaise, EffectivePaise: t.PricePaise}
	if t.PricePaise <= 0 {
		return out
	}
	qty = max(qty, 1)
	var lead *Promotion
	var leadD int64
	type cand struct {
		p Promotion
		d int64
	}
	var stack []cand
	for _, p := range promos {
		if !slices.Contains(UnitKinds, p.Kind) || !p.Running(now) || !p.Matches(t, audiences) {
			continue
		}
		if left := p.UnitsLeft(); left >= 0 && left < qty {
			continue
		}
		d := p.unitDiscount(t)
		if d <= 0 {
			continue
		}
		if p.Stackable {
			stack = append(stack, cand{p, d})
			continue
		}
		if lead == nil || better(p, *lead, d, leadD) {
			pp := p
			lead, leadD = &pp, d
		}
	}
	sort.SliceStable(stack, func(i, j int) bool { return better(stack[i].p, stack[j].p, stack[i].d, stack[j].d) })
	var parts []Part
	if lead != nil {
		parts = append(parts, lead.part(leadD))
	}
	for _, c := range stack {
		parts = append(parts, c.p.part(c.d))
	}
	// The cap: a share of the base price, and never below the floor.
	limit := t.PricePaise - max(lim.FloorPaise, 0)
	if lim.MaxTotalBP > 0 {
		limit = min(limit, pricing.MulBP(t.PricePaise, lim.MaxTotalBP))
	}
	limit = max(limit, 0)
	var total int64
	kept := parts[:0]
	for _, pt := range parts {
		if total+pt.Paise > limit {
			pt.Paise = limit - total
		}
		if pt.Paise <= 0 {
			continue
		}
		total += pt.Paise
		kept = append(kept, pt)
	}
	out.Parts = kept
	out.DiscountPaise = total
	out.EffectivePaise = t.PricePaise - total
	return out
}

// CartLine is one basket line for the cart-level kinds.
type CartLine struct {
	Target Target
	Qty    int
	// UnitPaise is the price after per-unit promotions.
	UnitPaise int64
	// NonStackableUnit is true when a non-stackable per-unit promotion already lowered this line:
	// then BOGO and bundle deals (also per product) do not apply on top.
	NonStackableUnit bool
}

// Gift is a free gift a cart promotion adds.
type Gift struct {
	ProductID string `json:"product_id"`
	Qty       int    `json:"qty"`
}

// CartPromo is one cart-level promotion applied to a basket.
type CartPromo struct {
	Part
	// Units is how many units the deal used (for stock caps).
	Units int `json:"units"`
	// Gift is set for a free gift; the caller adds the gift line and sets Paise to its value.
	Gift *Gift `json:"gift,omitempty"`
}

// ApplyCart works out the cart-level promotions on a basket: BOGO and bundles per product, then the
// basket tiers and free gifts on what the matched lines cost. The total of all promotions (per-unit
// and cart) never passes the cap on the basket's base value.
func ApplyCart(promos []Promotion, lines []CartLine, audiences []string, now time.Time, lim Limits) []CartPromo {
	var out []CartPromo
	var base, unitOff int64
	for _, l := range lines {
		base += l.Target.PricePaise * int64(l.Qty)
		unitOff += (l.Target.PricePaise - l.UnitPaise) * int64(l.Qty)
	}
	sorted := slices.Clone(promos)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Priority != sorted[j].Priority {
			return sorted[i].Priority < sorted[j].Priority
		}
		return sorted[i].ID < sorted[j].ID
	})
	for _, p := range sorted {
		if !slices.Contains(CartKinds, p.Kind) || !p.Running(now) {
			continue
		}
		var matched []CartLine
		var subtotal int64
		for _, l := range lines {
			if p.Matches(l.Target, audiences) {
				matched = append(matched, l)
				subtotal += l.UnitPaise * int64(l.Qty)
			}
		}
		if len(matched) == 0 {
			continue
		}
		cp := CartPromo{Part: p.part(0)}
		switch p.Kind {
		case KindBOGO:
			cp.Paise, cp.Units = bogo(p, matched)
		case KindBundlePrice:
			cp.Paise, cp.Units = bundle(p, matched)
		case KindCartTier:
			if p.Rule.MinCartPaise > 0 && subtotal >= p.Rule.MinCartPaise {
				if p.ValueBP > 0 {
					cp.Paise = pricing.MulBP(subtotal, p.ValueBP)
				} else {
					cp.Paise = p.ValuePaise
				}
				if p.MaxDiscountPaise > 0 {
					cp.Paise = min(cp.Paise, p.MaxDiscountPaise)
				}
				cp.Paise = min(cp.Paise, subtotal)
			}
		case KindFreeGift:
			if p.Rule.GiftProductID != "" && subtotal >= p.Rule.MinCartPaise {
				qty := max(p.Rule.GiftQty, 1)
				if left := p.UnitsLeft(); left >= 0 && left < qty {
					continue
				}
				cp.Gift, cp.Units = &Gift{ProductID: p.Rule.GiftProductID, Qty: qty}, qty
				out = append(out, cp) // its value is set by the caller once the gift's price is known
				continue
			}
		}
		if left := p.UnitsLeft(); left >= 0 && cp.Units > left {
			continue // a flash deal never goes past its real units
		}
		if cp.Paise > 0 {
			out = append(out, cp)
		}
	}
	return CapCart(out, base, unitOff, lim)
}

// CapCart holds the cart promotions to the total cap: per-unit savings already taken (unitOff) plus
// the cart lines may not pass lim.MaxTotalBP of the basket's base value. Later lines are trimmed first.
// Gifts (whose value is not known yet) are not trimmed here.
func CapCart(cart []CartPromo, base, unitOff int64, lim Limits) []CartPromo {
	if lim.MaxTotalBP <= 0 {
		return cart
	}
	room := max(pricing.MulBP(base, lim.MaxTotalBP)-unitOff, 0)
	out := cart[:0]
	for _, c := range cart {
		if c.Gift == nil {
			c.Paise = min(c.Paise, room)
			if c.Paise <= 0 {
				continue
			}
			room -= c.Paise
		}
		out = append(out, c)
	}
	return out
}

// bogo: for each matched line, every Buy+Get units give Get units free (at the line's price).
func bogo(p Promotion, lines []CartLine) (int64, int) {
	set := p.Rule.Buy + p.Rule.Get
	if p.Rule.Buy < 1 || p.Rule.Get < 1 {
		return 0, 0
	}
	var off int64
	var units int
	for _, l := range lines {
		if l.NonStackableUnit && !p.Stackable {
			continue
		}
		free := (l.Qty / set) * p.Rule.Get
		off += int64(free) * l.UnitPaise
		units += free
	}
	return off, units
}

// bundle: the matched units, dearest first, are grouped BundleQty at a time; each full group costs
// BundlePaise (when that is less than the group's price), which gives the customer the most.
func bundle(p Promotion, lines []CartLine) (int64, int) {
	n := p.Rule.BundleQty
	if n < 2 || p.Rule.BundlePaise <= 0 {
		return 0, 0
	}
	var prices []int64
	for _, l := range lines {
		if l.NonStackableUnit && !p.Stackable {
			continue
		}
		for range l.Qty {
			prices = append(prices, l.UnitPaise)
		}
	}
	sort.Slice(prices, func(i, j int) bool { return prices[i] > prices[j] })
	var off int64
	var units int
	for i := 0; i+n <= len(prices); i += n {
		var group int64
		for _, v := range prices[i : i+n] {
			group += v
		}
		if group > p.Rule.BundlePaise {
			off += group - p.Rule.BundlePaise
			units += n
		}
	}
	return off, units
}

// Split divides a discount between its funders; the parts always add up to amount exactly (the store
// takes what is left after the platform's and the brand's shares).
func Split(amount int64, platformBP, brandBP int) (platform, store, brand int64) {
	platform = pricing.MulBP(amount, platformBP)
	brand = pricing.MulBP(amount, brandBP)
	if platform+brand > amount {
		brand = amount - platform
	}
	return platform, amount - platform - brand, brand
}

// Rule errors.
var (
	ErrBadKind  = errors.New("unknown promotion kind")
	ErrBadValue = errors.New("the discount does not fit the kind")
)

// CheckRule checks that a promotion's values fit its kind. It returns a field name and a message.
func CheckRule(kind string, r Rule, valueBP int, valuePaise int64) (field, msg string) {
	switch kind {
	case KindPercent:
		if valueBP < 1 || valueBP > 9000 {
			return "value_bp", "1 to 9000 basis points"
		}
	case KindFlat:
		if valuePaise <= 0 {
			return "value_paise", "enter the amount off each unit"
		}
	case KindPriceDrop:
		if r.PricePaise <= 0 {
			return "rule.price_paise", "enter the new price"
		}
	case KindClearance:
		if valueBP < 1 || valueBP > 9000 {
			return "value_bp", "1 to 9000 basis points"
		}
		if r.ExpiryDays < 1 || r.ExpiryDays > 90 {
			return "rule.expiry_days", "batches expiring within 1 to 90 days"
		}
	case KindBOGO:
		if r.Buy < 1 || r.Get < 1 || r.Buy+r.Get > 20 {
			return "rule", "buy and get at least 1 each, 20 units at most"
		}
	case KindBundlePrice:
		if r.BundleQty < 2 || r.BundleQty > 20 || r.BundlePaise <= 0 {
			return "rule", "a bundle of 2 to 20 units with its price"
		}
	case KindCartTier:
		if r.MinCartPaise <= 0 {
			return "rule.min_cart_paise", "enter the basket value it starts at"
		}
		if (valueBP > 0) == (valuePaise > 0) {
			return "value_bp", "either a percentage or an amount off"
		}
		if valueBP > 9000 {
			return "value_bp", "at most 9000 basis points"
		}
	case KindFreeGift:
		if r.GiftProductID == "" || r.GiftQty < 1 || r.GiftQty > 5 || r.MinCartPaise < 0 {
			return "rule", "choose the gift (1 to 5 units) and the basket value"
		}
	default:
		return "kind", "unknown kind"
	}
	return "", ""
}
