// Package pricing calculates every customer bill, what each store owes the platform, pilot pay
// and the platform margin.
//
// It is "pure": it never touches the database or network. The same Calculate function is used
// by the cart, checkout, invoices and the admin bill simulator, so they can never disagree.
//
// Money model (no payment gateway):
//   - The customer pays the WHOLE bill straight to the store's UPI ID (or cash at the door).
//   - The store therefore holds money that belongs to the platform: commission, the delivery and
//     platform fees, GST on them, TDS (Section 194-O) and the pilot's tip. Settlement.VendorDues is
//     that amount; it is recovered from the store through its UPI AutoPay mandate.
//   - The platform pays pilots from its own bank account.
//
// Money is in whole paise (int64). Rates are in basis points (bp): 100 bp = 1%.
//
// IMPORTANT: the default tax values below are sensible starting points for India, but tax law
// changes. Every value is editable in the admin console and must be confirmed by a CA.
package pricing

import (
	"errors"
	"fmt"
	"time"
)

// Delivery tiers a customer can choose (MASTER_PROMPT 4.4). A tier that cannot be met right now is
// hidden, never greyed out. No tier promises a fixed number of minutes: Instant shows the live ETA
// worked out for each order.
const (
	TierInstant   = "instant"   // usually within the hour, with the live ETA
	TierH1        = "h1"        // within 1 hour
	TierH4        = "h4"        // within 4 hours (route pilots first)
	TierSameDay   = "same_day"  // today, if ordered before the cut-off
	TierScheduled = "scheduled" // a slot the customer picks
)

// AllTiers lists the tiers in display order.
var AllTiers = []string{TierInstant, TierH1, TierH4, TierSameDay, TierScheduled}

// Payment methods (MASTER_PROMPT 5.16.1). Goods are paid straight to the store; platform services
// to the platform's own UPI ID; cards and EMI through Razorpay where the category allows it.
const (
	PayUPIStore    = "upi_store"    // pay the store's UPI ID before delivery
	PayUPIAtDoor   = "upi_at_door"  // scan the store's QR at the door
	PayCash        = "cash"         // cash to the pilot, handed to the store (goods) or the platform
	PayRazorpay    = "razorpay"     // card, EMI or net banking through Razorpay Checkout
	PayZoho        = "zoho"         // UPI, card or net banking through Zoho Payments (the switchboard turns it on)
	PayUPIPlatform = "upi_platform" // the platform's own UPI ID (parcels and platform services)
)

// AllPaymentMethods lists every payment method.
var AllPaymentMethods = []string{PayUPIStore, PayUPIAtDoor, PayCash, PayRazorpay, PayZoho, PayUPIPlatform}

// IsGateway reports whether a method is paid through an online gateway (Razorpay or Zoho): the money
// reaches the platform first, the gateway confirms it, and the shop is paid in its payout.
func IsGateway(method string) bool { return method == PayRazorpay || method == PayZoho }

// FeeType names a kind of charge on the customer's bill.
type FeeType string

// All supported fee types.
const (
	FeeDelivery  FeeType = "delivery"   // delivery charge (by tier and distance, free above X, ...)
	FeePlatform  FeeType = "platform"   // platform fee per order
	FeeSmallCart FeeType = "small_cart" // extra charge for very small orders
	FeeSurge     FeeType = "surge"      // high-demand charge (only when the zone has surge on)
	FeeRain      FeeType = "rain"       // bad-weather charge (only when the zone has rain mode on)
	FeeLateNight FeeType = "late_night" // late-night charge (use time conditions)
)

// allFeeTypes is the fixed order in which fees are calculated and shown on the bill.
var allFeeTypes = []FeeType{FeeDelivery, FeePlatform, FeeSmallCart, FeeSurge, FeeRain, FeeLateNight}

// defaultFeeLabels are the customer-facing names used when a rule has no label of its own.
var defaultFeeLabels = map[FeeType]string{
	FeeDelivery:  "Delivery fee",
	FeePlatform:  "Platform fee",
	FeeSmallCart: "Small cart fee",
	FeeSurge:     "High demand fee",
	FeeRain:      "Rain fee (goes to your pilot)",
	FeeLateNight: "Late night fee",
}

// ScopeLevel says how widely a fee rule applies. More specific scopes win.
type ScopeLevel string

// Scope levels from least to most specific.
const (
	ScopeGlobal ScopeLevel = "global"
	ScopeCity   ScopeLevel = "city"
	ScopeZone   ScopeLevel = "zone"
	ScopeStore  ScopeLevel = "store"
)

// specificity ranks scope levels: a store rule beats a zone rule, and so on.
var specificity = map[ScopeLevel]int{ScopeGlobal: 1, ScopeCity: 2, ScopeZone: 3, ScopeStore: 4}

// Scope says where a rule applies. ID is the city/zone/store id (empty for global).
type Scope struct {
	Level ScopeLevel `json:"level"`
	ID    string     `json:"id,omitempty"`
}

// Conditions must all be true for a rule to apply. Empty/zero values mean "no restriction".
type Conditions struct {
	Kinds          []string   `json:"kinds,omitempty"`           // goods, booking (none = goods only)
	Tiers          []string   `json:"tiers,omitempty"`           // immediate, h1, h4, d1
	PaymentMethods []string   `json:"payment_methods,omitempty"` // upi_vendor, upi_on_delivery, cash
	DaysOfWeek     []int      `json:"days_of_week,omitempty"`    // 0 = Sunday ... 6 = Saturday (India time)
	StartMinute    *int       `json:"start_minute,omitempty"`    // minutes after midnight, India time
	EndMinute      *int       `json:"end_minute,omitempty"`      // the window may cross midnight
	MinCartPaise   int64      `json:"min_cart_paise,omitempty"`
	MaxCartPaise   int64      `json:"max_cart_paise,omitempty"`
	MinDistanceM   int        `json:"min_distance_m,omitempty"`
	MaxDistanceM   int        `json:"max_distance_m,omitempty"`
	ValidFrom      *time.Time `json:"valid_from,omitempty"`
	ValidTo        *time.Time `json:"valid_to,omitempty"`
}

// FormulaKind says how a fee amount is worked out.
type FormulaKind string

// Supported formula kinds.
const (
	FormulaFlat          FormulaKind = "flat"           // a fixed amount
	FormulaPercent       FormulaKind = "percent"        // a percentage of the item total
	FormulaDistanceSlabs FormulaKind = "distance_slabs" // amount depends on delivery distance
)

// Slab is one distance band: up to UpToM metres costs FeePaise.
type Slab struct {
	UpToM    int   `json:"up_to_m"`
	FeePaise int64 `json:"fee_paise"`
}

// Formula describes how to calculate the fee amount.
type Formula struct {
	Kind               FormulaKind `json:"kind"`
	FlatPaise          int64       `json:"flat_paise,omitempty"`
	PercentBP          int         `json:"percent_bp,omitempty"`
	MinPaise           int64       `json:"min_paise,omitempty"` // 0 = no minimum
	MaxPaise           int64       `json:"max_paise,omitempty"` // 0 = no maximum
	Slabs              []Slab      `json:"slabs,omitempty"`
	PerExtraKmPaise    int64       `json:"per_extra_km_paise,omitempty"`    // each started km beyond the last slab
	FreeAboveCartPaise int64       `json:"free_above_cart_paise,omitempty"` // fee becomes 0 at/above this item total
}

// FeeRule is one admin-defined charge rule.
type FeeRule struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`            // internal name shown in admin
	Label      string     `json:"label,omitempty"` // name shown to customers
	Type       FeeType    `json:"type"`
	Enabled    bool       `json:"enabled"`
	Priority   int        `json:"priority"` // higher wins when two rules have the same scope level
	Scope      Scope      `json:"scope"`
	Conditions Conditions `json:"conditions"`
	Formula    Formula    `json:"formula"`
}

// TaxConfig holds GST, TDS and TCS settings. All rates are in basis points.
type TaxConfig struct {
	// GoodsRateBP is the GST used for a product that has no rate of its own or from its category.
	GoodsRateBP int `json:"goods_rate_bp"`
	// ServiceRateBP is GST on the platform's own charges to the customer (platform fee, small cart).
	ServiceRateBP int `json:"service_rate_bp"`
	// DeliveryRateBP is GST on the delivery-type fees (delivery, surge, rain, late night) when the
	// platform sells the delivery itself. 0 = use ServiceRateBP. (CA)
	DeliveryRateBP int `json:"delivery_rate_bp"`
	// CommissionGSTRateBP is GST the platform charges the store on its commission.
	CommissionGSTRateBP int `json:"commission_gst_rate_bp"`
	// TDSRateBP is income-tax TDS under Section 194-O on the gross value of goods sold through the
	// platform. It is recovered from the store with its dues and deposited against the store's PAN.
	TDSRateBP int `json:"tds_rate_bp"`
	// TCSRateBP is GST TCS under Section 52. It normally applies only when the platform collects
	// the money itself, which it does not here, so the default is 0. Confirm with your CA.
	TCSRateBP int `json:"tcs_rate_bp"`
	// DiscountReducesGoodsValue = true means coupon discounts lower the taxable goods value.
	DiscountReducesGoodsValue bool `json:"discount_reduces_goods_value"`
	// SAC codes printed on the platform's invoices.
	DeliverySAC   string `json:"delivery_sac"`
	PlatformSAC   string `json:"platform_sac"`
	CommissionSAC string `json:"commission_sac"`
	// TokenFeeGSTBP is GST on the shop and pilot token fees, added on top (CA). 0 = CommissionGSTRateBP.
	TokenFeeGSTBP int `json:"token_fee_gst_bp"`
}

// CommissionConfig holds the platform's default commission from stores. A store's own
// partnership terms (store_terms) override these.
type CommissionConfig struct {
	DefaultBP          int            `json:"default_bp"`            // % of goods value
	TierBP             map[string]int `json:"tier_bp,omitempty"`     // optional per-tier rate, e.g. immediate: 1500
	FixedPerOrderPaise int64          `json:"fixed_per_order_paise"` // optional fixed fee per order
}

// VehiclePay is how much a pilot earns per delivery on one kind of vehicle.
type VehiclePay struct {
	BasePaise         int64 `json:"base_paise"`
	FreeDistanceM     int   `json:"free_distance_m"`      // distance covered by the base amount
	PerKmPaise        int64 `json:"per_km_paise"`         // each started km beyond FreeDistanceM
	PerExtraStopPaise int64 `json:"per_extra_stop_paise"` // stacked orders on one trip
	RouteBonusPaise   int64 `json:"route_bonus_paise"`    // extra for taking a parcel along an announced route
	MaxInstantM       int   `json:"max_instant_m"`        // longest immediate trip this vehicle is offered
	SpeedKmh          int   `json:"speed_kmh"`            // used for time estimates
}

// PilotPayConfig holds the default pilot pay by vehicle. A pilot's own terms override these.
type PilotPayConfig struct {
	Vehicles        map[string]VehiclePay `json:"vehicles"` // bike, bicycle
	RainBonusPaise  int64                 `json:"rain_bonus_paise"`
	SurgeBonusPaise int64                 `json:"surge_bonus_paise"`
}

// TierConfig is the promise made for one delivery tier.
type TierConfig struct {
	Enabled        bool   `json:"enabled"`
	Label          string `json:"label"`
	Subtitle       string `json:"subtitle"`
	PromiseMinutes int    `json:"promise_minutes"`           // latest delivery = order time + this
	EarliestMin    int    `json:"earliest_minutes"`          // earliest delivery = order time + this
	CutoffHour     int    `json:"cutoff_hour,omitempty"`     // d1 only: orders after this hour (IST) roll a day further
	DeliverByHour  int    `json:"deliver_by_hour,omitempty"` // d1 only: deliver by this hour (IST) on the delivery day
}

// Config is one complete, versioned pricing configuration edited in the admin console.
type Config struct {
	FeeRules      []FeeRule             `json:"fee_rules"`
	Tax           TaxConfig             `json:"tax"`
	Commission    CommissionConfig      `json:"commission"`
	PilotPay      PilotPayConfig        `json:"pilot_pay"`
	Tiers         map[string]TierConfig `json:"tiers"`
	RoundToRupee  bool                  `json:"round_to_rupee"`  // round the final total to the nearest ₹1
	MinOrderPaise int64                 `json:"min_order_paise"` // smallest item total allowed
	MaxTipPaise   int64                 `json:"max_tip_paise"`   // safety cap on tips
	MaxOrderPaise int64                 `json:"max_order_paise"` // largest total allowed (fraud protection)
	MaxCashPaise  int64                 `json:"max_cash_paise"`  // largest cash-on-delivery order
	Parcel        ParcelConfig          `json:"parcel"`          // pick-up and drop of customers' own packages
	Booking       BookingConfig         `json:"booking"`         // home services
	// ShopFee is the flat token fee a shop pays per delivered order (DECISIONS 2). Empty = no fee.
	ShopFee ShopFeeConfig `json:"shop_fee"`
	// PilotTokenFee is the pilot's token fee by route distance, per vehicle. Empty = no fee.
	PilotTokenFee map[string]DistanceFee `json:"pilot_token_fee"`
}

// BookingConfig prices the parts of a home-service booking the platform sets. The job prices
// themselves are the business's own (its job menu).
type BookingConfig struct {
	// VisitPaise is the visit charge for a home visit, paid to the business like its job prices.
	VisitPaise int64 `json:"visit_paise"`
	// FreeVisitAbovePaise waives the visit charge when the jobs come to at least this much (0 = never).
	FreeVisitAbovePaise int64 `json:"free_visit_above_paise"`
	// GSTRateBP is GST on services whose job has no rate of its own (CA).
	GSTRateBP int `json:"gst_rate_bp"`
	// SAC is printed on lines whose job has no SAC of its own (CA).
	SAC string `json:"sac"`
}

// DefaultBooking returns sensible starting booking values (the CA confirms GST and SAC).
func DefaultBooking() BookingConfig {
	return BookingConfig{VisitPaise: 4900, FreeVisitAbovePaise: 49900, GSTRateBP: 1800, SAC: "9997"}
}

// validate checks a booking configuration.
func (b BookingConfig) validate() error {
	if b.VisitPaise < 0 || b.FreeVisitAbovePaise < 0 || b.VisitPaise > 1_000_000 {
		return errors.New("booking: the visit charge must be between ₹0 and ₹10,000")
	}
	if b.GSTRateBP < 0 || b.GSTRateBP > 4000 {
		return errors.New("booking: GST must be between 0 and 40%")
	}
	if len(b.SAC) < 4 || len(b.SAC) > 8 {
		return errors.New("booking: the SAC needs 4 to 8 digits")
	}
	for _, r := range b.SAC {
		if r < '0' || r > '9' {
			return errors.New("booking: the SAC needs 4 to 8 digits")
		}
	}
	return nil
}

// Default returns a sensible starting configuration for a new installation.
// Admins should review every number before going live.
func Default() Config {
	return Config{
		FeeRules: []FeeRule{
			{
				ID: "delivery-immediate", Name: "Immediate delivery", Label: "Express delivery", Type: FeeDelivery, Enabled: true,
				Scope: Scope{Level: ScopeGlobal}, Conditions: Conditions{Tiers: []string{TierInstant}},
				Formula: Formula{Kind: FormulaDistanceSlabs,
					Slabs:           []Slab{{UpToM: 2000, FeePaise: 2500}, {UpToM: 4000, FeePaise: 3500}},
					PerExtraKmPaise: 800, FreeAboveCartPaise: 59900},
			},
			{
				ID: "delivery-h1", Name: "Within 1 hour", Type: FeeDelivery, Enabled: true,
				Scope: Scope{Level: ScopeGlobal}, Conditions: Conditions{Tiers: []string{TierH1}},
				Formula: Formula{Kind: FormulaDistanceSlabs,
					Slabs:           []Slab{{UpToM: 2000, FeePaise: 1500}, {UpToM: 4000, FeePaise: 2500}},
					PerExtraKmPaise: 600, FreeAboveCartPaise: 39900},
			},
			{
				ID: "delivery-h4", Name: "Within 4 hours", Type: FeeDelivery, Enabled: true,
				Scope: Scope{Level: ScopeGlobal}, Conditions: Conditions{Tiers: []string{TierH4}},
				Formula: Formula{Kind: FormulaFlat, FlatPaise: 900, FreeAboveCartPaise: 24900},
			},
			{
				ID: "delivery-d1", Name: "Next day", Type: FeeDelivery, Enabled: true,
				Scope: Scope{Level: ScopeGlobal}, Conditions: Conditions{Tiers: []string{TierSameDay}},
				Formula: Formula{Kind: FormulaFlat, FlatPaise: 0},
			},
			{
				ID: "platform", Name: "Platform fee", Type: FeePlatform, Enabled: false,
				Scope: Scope{Level: ScopeGlobal}, Formula: Formula{Kind: FormulaFlat, FlatPaise: 400},
			},
			{
				ID: "small-cart", Name: "Small cart", Type: FeeSmallCart, Enabled: false,
				Scope: Scope{Level: ScopeGlobal}, Conditions: Conditions{MaxCartPaise: 9900},
				Formula: Formula{Kind: FormulaFlat, FlatPaise: 1500},
			},
			{
				ID: "rain", Name: "Rain mode", Label: "Rain fee (goes to your pilot)", Type: FeeRain, Enabled: true,
				Scope: Scope{Level: ScopeGlobal}, Conditions: Conditions{Tiers: []string{TierInstant, TierH1}},
				Formula: Formula{Kind: FormulaFlat, FlatPaise: 2000},
			},
			{
				ID: "surge", Name: "Peak demand", Type: FeeSurge, Enabled: false, // surge is off at launch (4.4)
				Scope: Scope{Level: ScopeGlobal}, Conditions: Conditions{Tiers: []string{TierInstant}},
				Formula: Formula{Kind: FormulaFlat, FlatPaise: 1500},
			},
		},
		Tax: TaxConfig{
			GoodsRateBP:               500,
			ServiceRateBP:             1800,
			CommissionGSTRateBP:       1800,
			TDSRateBP:                 10, // 0.1% (Section 194-O, as of 2026 — confirm with your CA)
			TCSRateBP:                 0,
			DiscountReducesGoodsValue: true,
			DeliverySAC:               "996813",
			PlatformSAC:               "998599",
			CommissionSAC:             "998599",
			TokenFeeGSTBP:             1800,
		},
		Commission: CommissionConfig{DefaultBP: 0},
		PilotPay: PilotPayConfig{
			Vehicles: map[string]VehiclePay{
				"bike":          {BasePaise: 3000, FreeDistanceM: 3000, PerKmPaise: 700, PerExtraStopPaise: 1200, RouteBonusPaise: 500, MaxInstantM: 8000, SpeedKmh: 25},
				"bicycle":       {BasePaise: 2500, FreeDistanceM: 2000, PerKmPaise: 900, PerExtraStopPaise: 1000, RouteBonusPaise: 500, MaxInstantM: 3500, SpeedKmh: 12},
				"three_wheeler": {BasePaise: 8000, FreeDistanceM: 3000, PerKmPaise: 1500, PerExtraStopPaise: 2000, MaxInstantM: 15000, SpeedKmh: 20},
				"mini_truck":    {BasePaise: 15000, FreeDistanceM: 3000, PerKmPaise: 2200, PerExtraStopPaise: 3000, MaxInstantM: 25000, SpeedKmh: 20},
			},
			RainBonusPaise: 2000, SurgeBonusPaise: 1000,
		},
		Tiers: map[string]TierConfig{
			TierInstant:   {Enabled: true, Label: "Instant", Subtitle: "Usually within the hour", PromiseMinutes: 60},
			TierH1:        {Enabled: true, Label: "Within 1 hour", Subtitle: "Arrives within the hour", PromiseMinutes: 60},
			TierH4:        {Enabled: true, Label: "Within 4 hours", Subtitle: "Lower fee, rides with a route pilot", PromiseMinutes: 240, EarliestMin: 30},
			TierSameDay:   {Enabled: true, Label: "Today", Subtitle: "Order before the cut-off for delivery today", CutoffHour: 17, DeliverByHour: 21},
			TierScheduled: {Enabled: true, Label: "Schedule", Subtitle: "Pick a delivery slot"},
		},
		RoundToRupee:  true,
		MinOrderPaise: 4900,
		MaxTipPaise:   50000,
		MaxOrderPaise: 2500000,
		MaxCashPaise:  200000,
		Parcel:        DefaultParcel(),
		Booking:       DefaultBooking(),
	}
}

// Validate checks that a configuration makes sense before an admin can save or publish it.
func (c *Config) Validate() error {
	var errs []error
	seen := map[string]bool{}

	for i, r := range c.FeeRules {
		where := fmt.Sprintf("fee rule #%d (%s)", i+1, r.Name)
		if r.ID == "" {
			errs = append(errs, fmt.Errorf("%s: id is required", where))
		} else if seen[r.ID] {
			errs = append(errs, fmt.Errorf("%s: duplicate id %q", where, r.ID))
		}
		seen[r.ID] = true

		if _, ok := defaultFeeLabels[r.Type]; !ok {
			errs = append(errs, fmt.Errorf("%s: unknown type %q", where, r.Type))
		}
		if _, ok := specificity[r.Scope.Level]; !ok {
			errs = append(errs, fmt.Errorf("%s: unknown scope level %q", where, r.Scope.Level))
		}
		if r.Scope.Level != ScopeGlobal && r.Scope.ID == "" {
			errs = append(errs, fmt.Errorf("%s: scope id is required for %s rules", where, r.Scope.Level))
		}
		f := r.Formula
		if f.FlatPaise < 0 || f.MinPaise < 0 || f.MaxPaise < 0 || f.PerExtraKmPaise < 0 || f.FreeAboveCartPaise < 0 {
			errs = append(errs, fmt.Errorf("%s: amounts cannot be negative", where))
		}
		if f.PercentBP < 0 || f.PercentBP > 10000 {
			errs = append(errs, fmt.Errorf("%s: percent must be between 0 and 100%%", where))
		}
		if f.MaxPaise > 0 && f.MinPaise > f.MaxPaise {
			errs = append(errs, fmt.Errorf("%s: minimum is larger than maximum", where))
		}
		switch f.Kind {
		case FormulaFlat, FormulaPercent:
		case FormulaDistanceSlabs:
			if len(f.Slabs) == 0 {
				errs = append(errs, fmt.Errorf("%s: distance slabs need at least one slab", where))
			}
			for j := range f.Slabs {
				if f.Slabs[j].FeePaise < 0 || f.Slabs[j].UpToM <= 0 {
					errs = append(errs, fmt.Errorf("%s: slab %d must have positive distance and non-negative fee", where, j+1))
				}
				if j > 0 && f.Slabs[j].UpToM <= f.Slabs[j-1].UpToM {
					errs = append(errs, fmt.Errorf("%s: slabs must be in increasing distance order", where))
				}
			}
		default:
			errs = append(errs, fmt.Errorf("%s: unknown formula kind %q", where, f.Kind))
		}
		cd := r.Conditions
		for _, k := range cd.Kinds {
			if k != KindGoods && k != KindBooking {
				errs = append(errs, fmt.Errorf("%s: unknown kind %q (goods or booking)", where, k))
			}
		}
		for _, sl := range cd.Tiers {
			if !isSlot(sl) {
				errs = append(errs, fmt.Errorf("%s: unknown tier %q", where, sl))
			}
		}
		if cd.StartMinute != nil && (*cd.StartMinute < 0 || *cd.StartMinute >= 1440) {
			errs = append(errs, fmt.Errorf("%s: start minute must be 0–1439", where))
		}
		if cd.EndMinute != nil && (*cd.EndMinute < 0 || *cd.EndMinute > 1440) {
			errs = append(errs, fmt.Errorf("%s: end minute must be 0–1440", where))
		}
		if (cd.StartMinute == nil) != (cd.EndMinute == nil) {
			errs = append(errs, fmt.Errorf("%s: set both start and end time, or neither", where))
		}
		for _, d := range cd.DaysOfWeek {
			if d < 0 || d > 6 {
				errs = append(errs, fmt.Errorf("%s: day of week must be 0 (Sunday) to 6 (Saturday)", where))
			}
		}
	}

	t := c.Tax
	for name, v := range map[string]int{"goods GST": t.GoodsRateBP, "service GST": t.ServiceRateBP, "delivery GST": t.DeliveryRateBP, "commission GST": t.CommissionGSTRateBP} {
		if v < 0 || v > 4000 {
			errs = append(errs, fmt.Errorf("tax: %s rate must be between 0 and 40%%", name))
		}
	}
	if t.TDSRateBP < 0 || t.TDSRateBP > 1000 || t.TCSRateBP < 0 || t.TCSRateBP > 1000 {
		errs = append(errs, errors.New("tax: TDS/TCS rates must be between 0 and 10%"))
	}
	errs = append(errs, c.validateTokenFees()...)
	if c.Commission.DefaultBP < 0 || c.Commission.DefaultBP > 5000 {
		errs = append(errs, errors.New("commission: default rate must be between 0 and 50%"))
	}
	for sl, bp := range c.Commission.TierBP {
		if !isSlot(sl) || bp < 0 || bp > 5000 {
			errs = append(errs, fmt.Errorf("commission: tier %q must be a known tier with a rate between 0 and 50%%", sl))
		}
	}
	if c.Commission.FixedPerOrderPaise < 0 {
		errs = append(errs, errors.New("commission: fixed fee cannot be negative"))
	}
	for _, v := range []string{"bike", "bicycle"} {
		vp, ok := c.PilotPay.Vehicles[v]
		if !ok {
			errs = append(errs, fmt.Errorf("pilot pay: missing %s rates", v))
			continue
		}
		if vp.BasePaise < 0 || vp.PerKmPaise < 0 || vp.PerExtraStopPaise < 0 || vp.RouteBonusPaise < 0 || vp.FreeDistanceM < 0 {
			errs = append(errs, fmt.Errorf("pilot pay: %s values cannot be negative", v))
		}
		if vp.SpeedKmh <= 0 || vp.SpeedKmh > 80 {
			errs = append(errs, fmt.Errorf("pilot pay: %s speed must be 1–80 km/h", v))
		}
	}
	if c.PilotPay.RainBonusPaise < 0 || c.PilotPay.SurgeBonusPaise < 0 {
		errs = append(errs, errors.New("pilot pay: bonuses cannot be negative"))
	}
	for _, sl := range AllTiers {
		sc, ok := c.Tiers[sl]
		if !ok {
			errs = append(errs, fmt.Errorf("tiers: missing %s", sl))
			continue
		}
		timed := sl != TierSameDay && sl != TierScheduled // these two have no "within N minutes" promise
		if timed && (sc.PromiseMinutes <= 0 || sc.PromiseMinutes > 24*60) {
			errs = append(errs, fmt.Errorf("tiers: %s promise must be 1–1440 minutes", sl))
		}
		if sc.EarliestMin < 0 || (timed && sc.EarliestMin >= sc.PromiseMinutes) {
			errs = append(errs, fmt.Errorf("tiers: %s earliest time must be before its promise", sl))
		}
		if sl == TierSameDay && (sc.DeliverByHour < 8 || sc.DeliverByHour > 23 || sc.CutoffHour < 0 || sc.CutoffHour > 24) {
			errs = append(errs, errors.New("tiers: next-day delivery hour must be 8–23 and the cut-off 0–24"))
		}
	}
	if c.MinOrderPaise < 0 || c.MaxTipPaise < 0 || c.MaxOrderPaise <= 0 || c.MaxCashPaise < 0 {
		errs = append(errs, errors.New("limits: min order, max tip and max cash cannot be negative; max order must be positive"))
	}
	if err := c.Parcel.validate(); err != nil {
		errs = append(errs, err)
	}
	if err := c.Booking.validate(); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// isSlot reports whether s is a known tier name.
func isSlot(s string) bool {
	for _, x := range AllTiers {
		if x == s {
			return true
		}
	}
	return false
}

// IsSlot is the exported form of isSlot, for request validation elsewhere.
func IsSlot(s string) bool { return isSlot(s) }
