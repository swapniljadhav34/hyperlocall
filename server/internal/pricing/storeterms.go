package pricing

import (
	"errors"
	"slices"
)

// StoreTerms are one store's own commission and customer charges, set by an admin on the store's
// page. A nil field uses the published pricing (the platform defaults), so a store with no terms
// is priced exactly as before.
type StoreTerms struct {
	// CommissionBP is the store's commission on goods value (100 bp = 1%).
	CommissionBP *int `json:"commission_bp"`
	// TierCommissionBP is an optional rate per delivery tier, beating CommissionBP for that tier.
	TierCommissionBP map[string]int `json:"tier_commission_bp,omitempty"`
	// FixedPerOrderPaise is a fixed amount the store pays the platform on every order.
	FixedPerOrderPaise *int64 `json:"fixed_per_order_paise"`
	// Delivery is the delivery fee the store's customers pay, the same for every delivery tier.
	Delivery *StoreDelivery `json:"delivery"`
	// PlatformFeePaise is the platform fee per order for this store's customers (0 = none).
	PlatformFeePaise *int64 `json:"platform_fee_paise"`
	// SmallCartFeePaise is charged when the item total is at or below SmallCartBelowPaise. The two
	// are set together; a fee of 0 means this store's customers never pay a small-cart fee.
	SmallCartFeePaise   *int64 `json:"small_cart_fee_paise"`
	SmallCartBelowPaise *int64 `json:"small_cart_below_paise"`
}

// StoreDelivery is a store's own delivery fee by distance.
type StoreDelivery struct {
	// Slabs are distance bands in ascending order: up to UpToM metres costs FeePaise.
	Slabs []Slab `json:"slabs"`
	// PerExtraKmPaise is added for each started km beyond the last band.
	PerExtraKmPaise int64 `json:"per_extra_km_paise"`
	// FreeAboveCartPaise makes delivery free at or above this item total (0 = never free).
	FreeAboveCartPaise int64 `json:"free_above_cart_paise"`
}

// Limits on a store's own terms: wide enough for any real deal, narrow enough to catch rupees typed
// where paise were meant.
const (
	maxStoreCommissionBP = 5000       // 50%
	maxStoreFeePaise     = 1_000_000  // ₹10,000
	maxStoreCartPaise    = 10_000_000 // ₹1,00,000
	maxStoreSlabs        = 10
	maxStoreSlabM        = 100_000 // 100 km
)

// Empty reports whether no field is set (the store uses the published pricing for everything).
func (t *StoreTerms) Empty() bool {
	return t == nil || (t.CommissionBP == nil && len(t.TierCommissionBP) == 0 && t.FixedPerOrderPaise == nil &&
		t.Delivery == nil && t.PlatformFeePaise == nil && t.SmallCartFeePaise == nil && t.SmallCartBelowPaise == nil)
}

// Validate checks a store's terms; the error message is shown to the admin as it is.
func (t *StoreTerms) Validate() error {
	if t == nil {
		return nil
	}
	if t.CommissionBP != nil && (*t.CommissionBP < 0 || *t.CommissionBP > maxStoreCommissionBP) {
		return errors.New("Commission must be between 0% and 50%.")
	}
	for tier, bp := range t.TierCommissionBP {
		if !slices.Contains(AllTiers, tier) {
			return errors.New("Unknown delivery tier in the commission by tier.")
		}
		if bp < 0 || bp > maxStoreCommissionBP {
			return errors.New("Commission by tier must be between 0% and 50%.")
		}
	}
	for _, v := range []*int64{t.FixedPerOrderPaise, t.PlatformFeePaise, t.SmallCartFeePaise} {
		if v != nil && (*v < 0 || *v > maxStoreFeePaise) {
			return errBadFee
		}
	}
	if (t.SmallCartFeePaise == nil) != (t.SmallCartBelowPaise == nil) {
		return errors.New("Give both the small-cart fee and the cart value it applies to, or neither.")
	}
	if t.SmallCartBelowPaise != nil && (*t.SmallCartBelowPaise < 0 || *t.SmallCartBelowPaise > maxStoreCartPaise) {
		return errors.New("The small-cart value must be between ₹0 and ₹1,00,000.")
	}
	if d := t.Delivery; d != nil {
		if err := validateDistanceSlabs("The delivery fee", d.Slabs, d.PerExtraKmPaise); err != nil {
			return err
		}
		if d.FreeAboveCartPaise < 0 || d.FreeAboveCartPaise > maxStoreCartPaise {
			return errors.New("Free delivery above must be between ₹0 and ₹1,00,000.")
		}
	}
	return nil
}

// Errors shared by the band checks.
var (
	errBadFee        = errors.New("Each fee must be between ₹0 and ₹10,000.")
	errBadValueSlabs = errors.New("Token fee bands must go up in item value (up to ₹1,00,000), with at most 10 bands; only the last may be \"and above\".")
)

// validateDistanceSlabs checks distance bands and the per-km amount beyond them.
func validateDistanceSlabs(what string, slabs []Slab, perExtraKm int64) error {
	if len(slabs) == 0 || len(slabs) > maxStoreSlabs {
		return errors.New(what + " needs 1 to 10 distance bands.")
	}
	last := 0
	for _, s := range slabs {
		if s.UpToM <= last || s.UpToM > maxStoreSlabM {
			return errors.New(what + ": bands must go up in distance, up to 100 km.")
		}
		if s.FeePaise < 0 || s.FeePaise > maxStoreFeePaise {
			return errBadFee
		}
		last = s.UpToM
	}
	if perExtraKm < 0 || perExtraKm > maxStoreFeePaise {
		return errBadFee
	}
	return nil
}

// WithTerms returns the store with its own terms attached: the commission and fixed fee feed the
// settlement, the customer charges replace the published fee rules on the bill.
func (st StoreInfo) WithTerms(t *StoreTerms) StoreInfo {
	if t.Empty() {
		return st
	}
	st.Terms = t
	if t.CommissionBP != nil {
		st.CommissionBP = t.CommissionBP
	}
	if len(t.TierCommissionBP) > 0 {
		st.TierCommissionBP = t.TierCommissionBP
	}
	if t.FixedPerOrderPaise != nil {
		st.FixedPerOrderPaise = t.FixedPerOrderPaise
	}
	return st
}

// storeRule returns the store's own rule for a fee type when its terms set one, else the published
// rule. Only goods orders use store charges (bookings and parcels have their own pricing).
func storeRule(published *FeeRule, ft FeeType, ctx ruleContext) *FeeRule {
	t := ctx.in.Store.Terms
	if t == nil || kindOf(ctx.in) != KindGoods {
		return published
	}
	own := func(f Formula) *FeeRule {
		r := FeeRule{ID: "store:" + ctx.in.Store.ID + ":" + string(ft), Name: "Store terms", Type: ft, Enabled: true,
			Scope: Scope{Level: ScopeStore, ID: ctx.in.Store.ID}, Formula: f}
		if published != nil {
			r.Label = published.Label
		}
		return &r
	}
	switch ft {
	case FeeDelivery:
		if d := t.Delivery; d != nil {
			return own(Formula{Kind: FormulaDistanceSlabs, Slabs: d.Slabs, PerExtraKmPaise: d.PerExtraKmPaise, FreeAboveCartPaise: d.FreeAboveCartPaise})
		}
	case FeePlatform:
		if t.PlatformFeePaise != nil {
			return own(Formula{Kind: FormulaFlat, FlatPaise: *t.PlatformFeePaise})
		}
	case FeeSmallCart:
		if t.SmallCartFeePaise != nil && t.SmallCartBelowPaise != nil {
			if ctx.itemTotal > *t.SmallCartBelowPaise {
				return nil
			}
			return own(Formula{Kind: FormulaFlat, FlatPaise: *t.SmallCartFeePaise})
		}
	}
	return published
}
