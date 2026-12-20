package pricing

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"time"
)

// IST is India Standard Time. It is a fixed offset, so no time-zone database is needed.
var IST = time.FixedZone("IST", 5*60*60+30*60)

// Errors returned by Calculate when the cart cannot be priced.
var (
	ErrEmptyCart     = errors.New("cart is empty")
	ErrBelowMinimum  = errors.New("item total is below the minimum order value")
	ErrAboveMaximum  = errors.New("order total is above the maximum allowed")
	ErrTipTooHigh    = errors.New("tip is higher than allowed")
	ErrInvalidItem   = errors.New("invalid item in cart")
	ErrCouponMinCart = errors.New("item total is below the coupon's minimum")
	ErrCashLimit     = errors.New("cash on delivery is not available for this order value")
	ErrTier          = errors.New("this delivery tier is not available")
	ErrPayMethod     = errors.New("unknown payment method")
	// ErrPlatformFreeDelivery means a free-delivery coupon funded by the platform was used while
	// pilots are paid directly: HyperLocall makes no payouts, so only a store may fund free delivery
	// (DECISIONS T46).
	ErrPlatformFreeDelivery = errors.New("free delivery must be funded by the store when pilots are paid directly")
)

// StoreInfo is the store data the engine needs, including its own partnership terms.
type StoreInfo struct {
	ID                 string         `json:"id"`
	CityID             string         `json:"city_id"`
	ZoneID             string         `json:"zone_id"`
	StateCode          string         `json:"state_code"`    // GST state code
	TaxInclusive       bool           `json:"tax_inclusive"` // prices already include GST (usual for groceries)
	CommissionBP       *int           `json:"commission_bp"` // nil = platform default
	TierCommissionBP   map[string]int `json:"tier_commission_bp,omitempty"`
	FixedPerOrderPaise *int64         `json:"fixed_per_order_paise"` // nil = platform default
	// FeeSlabs are the store's own token fee bands (store terms); nil = the platform's.
	FeeSlabs []ValueSlab `json:"fee_slabs,omitempty"`
	// Service is the store's service key (food, grocery…), for per-service token fees.
	Service string `json:"service,omitempty"`
	// Terms are the store's own customer charges (delivery, platform and small-cart fee); nil = the
	// published fee rules. Set with WithTerms, which also fills the commission fields above.
	Terms *StoreTerms `json:"terms,omitempty"`
}

// Item is one cart line.
type Item struct {
	ItemID         string `json:"item_id"`
	Name           string `json:"name"`
	UnitPricePaise int64  `json:"unit_price_paise"`
	MRPPaise       int64  `json:"mrp_paise"`
	Qty            int    `json:"qty"`
	GSTRateBP      *int   `json:"gst_rate_bp,omitempty"` // nil = default goods rate
	HSN            string `json:"hsn,omitempty"`
	// CommissionBP is the category's commission for this line (0 = not set: the store's or the
	// platform's rate applies).
	CommissionBP int `json:"commission_bp,omitempty"`
	// ListPricePaise is the unit price before automatic promotions (0 = no promotion on this line);
	// UnitPricePaise is then the promoted price. Shown so the customer sees the saving.
	ListPricePaise int64 `json:"list_price_paise,omitempty"`
	// PromotionTitle names the leading promotion on this line.
	PromotionTitle string `json:"promotion_title,omitempty"`
	// PromoPlatformPaise and PromoBrandPaise are the parts of this line's per-unit promotion saving
	// (for the whole line, GST included as in the price) that the platform and a brand fund. The
	// store is paid them at delivery; the rest of the saving is the store's own.
	PromoPlatformPaise int64 `json:"promo_platform_paise,omitempty"`
	PromoBrandPaise    int64 `json:"promo_brand_paise,omitempty"`
}

// CartPromo is a basket-level promotion (BOGO, bundle, basket tier, free gift) already worked out by
// package promo. It is taken off the item total before any coupon and shown as its own bill line.
type CartPromo struct {
	PromotionID   string `json:"promotion_id"`
	Title         string `json:"title"`
	Kind          string `json:"kind"`
	DiscountPaise int64  `json:"discount_paise"`
	// PlatformBP and BrandBP are the funded shares (the store pays the rest).
	PlatformBP int `json:"platform_bp"`
	BrandBP    int `json:"brand_bp"`
}

// Coupon is an already-validated coupon (dates, usage limits and owner checks are done elsewhere).
type Coupon struct {
	Code             string `json:"code"`
	Kind             string `json:"kind"` // percent, flat, free_delivery
	ValueBP          int    `json:"value_bp"`
	ValuePaise       int64  `json:"value_paise"`
	MaxDiscountPaise int64  `json:"max_discount_paise"`
	MinCartPaise     int64  `json:"min_cart_paise"`
	PlatformShareBP  int    `json:"platform_share_bp"` // how much of the discount the platform pays (rest: store)
}

// Input is everything needed to price one cart.
type Input struct {
	Config            *Config
	ConfigVersion     int64
	Store             StoreInfo
	CustomerStateCode string // for CGST+SGST vs IGST; empty = same state as the store
	// PlatformStateCode is the GST state of HyperLocall's own GSTIN (its first two digits). The GST on
	// the platform's fees is split by it against the customer's state; empty = the store's state.
	PlatformStateCode string
	SurgeActive       bool
	RainMode          bool
	Items             []Item
	Tier              string
	PaymentMethod     string // one of AllPaymentMethods ("" while still browsing)
	DistanceM         int
	Now               time.Time
	TipPaise          int64
	// CartPromos are the basket-level promotions, applied before the coupon.
	CartPromos []CartPromo
	Coupon     *Coupon
	// CoinsPaise is the value of HL coins the customer uses on this order. The caller checks the
	// customer's balance and the per-line caps; the engine only applies it. The platform pays for
	// coins, so they lower the store's dues by the same amount (5.16.9). GST treatment (CA).
	CoinsPaise int64
	// PreviousDuesPaise is an unpaid cancellation charge from an earlier order added to this bill
	// ("Previous cancellation fee", 5.16.6). It belongs to whoever was owed it and is passed through.
	PreviousDuesPaise int64
	// Kind is what is being sold: KindGoods ("" means goods) or KindBooking. A fee rule applies to
	// the kinds it names; a rule that names none applies to goods only.
	Kind string
	// DeliveryCapPaise, when set, is the most the delivery fee may be (a size exchange delivers the
	// new size free or for a reduced fee, 5.16.7). The full fee is still shown as the original.
	DeliveryCapPaise *int64
	// DirectPilotPay is the zero-money-handling model (DECISIONS T46): the pilot's own fees
	// (delivery, surge, rain, late night) and the tip are paid by the customer straight to the
	// pilot at the door, and a fee the store waived is paid by the store at pickup. HyperLocall
	// never holds or pays out the pilot's money. Applies to goods only.
	DirectPilotPay bool
	// StoreFreeDeliveryAbovePaise is the shop's own free delivery (its owner turned it on): at or
	// above this item total the customer pays no delivery fee and the shop pays the pilot at pickup.
	// 0 = off.
	StoreFreeDeliveryAbovePaise int64
	// PlatformFreeDeliveryAbovePaise is HyperLocall's free delivery (the admin turned it on): at or
	// above this item total HyperLocall pays the pilot from its own money. 0 = off.
	PlatformFreeDeliveryAbovePaise int64
	// Pickup is a store-pickup order: no pilot fees, pickup token-fee bands.
	Pickup bool
}

// PaidToPilot marks a fee line the customer pays straight to the pilot (FeeLine.PaidTo).
const PaidToPilot = "pilot"

// isPilotFee reports whether a fee type pays for the ride itself, so it belongs to the pilot when
// pilots are paid directly. The platform fee and the small-cart fee stay with HyperLocall.
func isPilotFee(ft FeeType) bool {
	return ft == FeeDelivery || ft == FeeSurge || ft == FeeRain || ft == FeeLateNight
}

// Order kinds the engine prices with Calculate (parcels use CalculateParcel).
const (
	KindGoods   = "goods"   // products from a store
	KindBooking = "booking" // a home service from a professional
)

// kindOf returns the input's kind, goods when none is given.
func kindOf(in Input) string {
	if in.Kind == "" {
		return KindGoods
	}
	return in.Kind
}

// Line is a priced cart line.
type Line struct {
	ItemID         string `json:"item_id"`
	Name           string `json:"name"`
	Qty            int    `json:"qty"`
	UnitPricePaise int64  `json:"unit_price_paise"`
	MRPPaise       int64  `json:"mrp_paise"`
	LinePaise      int64  `json:"line_paise"`
	GSTRateBP      int    `json:"gst_rate_bp"`
	HSN            string `json:"hsn,omitempty"`
	// ListPricePaise is the unit price before automatic promotions (absent when none applied).
	ListPricePaise int64  `json:"list_price_paise,omitempty"`
	PromotionTitle string `json:"promotion_title,omitempty"`
}

// FeeLine is one charge on the bill.
type FeeLine struct {
	Type          FeeType `json:"type"`
	Label         string  `json:"label"`
	SAC           string  `json:"sac,omitempty"`  // service code printed on the invoice
	GSTRateBP     int     `json:"gst_rate_bp"`    // GST on this fee (0 when paid to the pilot)
	AmountPaise   int64   `json:"amount_paise"`   // what the customer pays
	OriginalPaise int64   `json:"original_paise"` // before waivers, to show "₹25 → FREE"
	WaivedReason  string  `json:"waived_reason,omitempty"`
	RuleID        string  `json:"rule_id"`
	// PaidTo is "pilot" when the customer pays this fee straight to the pilot (direct pilot pay);
	// empty when it is part of what the customer pays the store.
	PaidTo string `json:"paid_to,omitempty"`
}

// TaxLine is one GST line on the bill.
type TaxLine struct {
	Kind         string `json:"kind"` // goods or service
	Label        string `json:"label"`
	RateBP       int    `json:"rate_bp"`
	TaxablePaise int64  `json:"taxable_paise"`
	CGSTPaise    int64  `json:"cgst_paise"`
	SGSTPaise    int64  `json:"sgst_paise"`
	IGSTPaise    int64  `json:"igst_paise"`
	TotalPaise   int64  `json:"total_paise"`
	Included     bool   `json:"included"` // true = already inside item prices
	SAC          string `json:"sac,omitempty"`
}

// Settlement shows where the customer's money goes. The customer pays Total to the STORE;
// VendorDuesPaise is the part of it that belongs to the platform.
type Settlement struct {
	GoodsTaxablePaise     int64 `json:"goods_taxable_paise"`     // goods value excluding GST, after discount
	GoodsGSTPaise         int64 `json:"goods_gst_paise"`         // GST on goods (the store's own GST)
	PlatformDiscountPaise int64 `json:"platform_discount_paise"` // coupon part the platform funds (excl. GST)
	// PromoPlatformPaise and PromoBrandPaise are the promotion parts the platform and brands fund
	// (excl. GST): the store is made whole for them, so they lower its dues. Tax treatment (CA).
	PromoPlatformPaise int64 `json:"promo_platform_paise"`
	PromoBrandPaise    int64 `json:"promo_brand_paise"`
	StoreGrossPaise    int64 `json:"store_gross_paise"` // value commission is charged on
	CommissionBP       int   `json:"commission_bp"`
	CommissionPaise    int64 `json:"commission_paise"`
	FixedFeePaise      int64 `json:"fixed_fee_paise"`
	// ShopFeePaise is the flat shop token fee inside FixedFeePaise (DECISIONS 2).
	ShopFeePaise       int64 `json:"shop_fee_paise"`
	CommissionGSTPaise int64 `json:"commission_gst_paise"`
	FeesPaise          int64 `json:"fees_paise"`     // delivery/platform fees (excl. GST) the store collected for us
	FeesGSTPaise       int64 `json:"fees_gst_paise"` // GST on those fees
	TipPaise           int64 `json:"tip_paise"`      // goes in full to the pilot
	TDSPaise           int64 `json:"tds_paise"`      // Section 194-O, deposited against the store's PAN
	TCSPaise           int64 `json:"tcs_paise"`      // Section 52, only if configured
	VendorDuesPaise    int64 `json:"vendor_dues_paise"`
	StoreNetPaise      int64 `json:"store_net_paise"` // what the store keeps of the customer's payment
	// PilotPayoutPaise is the pilot's pay for this order without the tip. With direct pilot pay it is
	// the pilot's fees (paid by the customer at the door, or by the store for a fee it waived) and
	// HyperLocall pays none of it; otherwise it is an estimate the platform pays.
	PilotPayoutPaise int64 `json:"pilot_payout_paise"`
	// DirectPilotPay is true when the pilot is paid directly (customer at the door, store at pickup).
	DirectPilotPay bool `json:"direct_pilot_pay,omitempty"`
	// PilotPaidByStorePaise is what the store pays the pilot at pickup for a fee it waived (direct only).
	PilotPaidByStorePaise int64 `json:"pilot_paid_by_store_paise,omitempty"`
	// PilotPaidByPlatformPaise is what HyperLocall pays the pilot (through the pilot payout) for a
	// delivery fee it waived: its own free delivery or its share of a free-delivery coupon.
	PilotPaidByPlatformPaise int64 `json:"pilot_paid_by_platform_paise,omitempty"`
	GSTPayablePaise          int64 `json:"gst_payable_paise"` // GST (and TCS) the platform must deposit
	PlatformMarginPaise      int64 `json:"platform_margin_paise"`
	CoinsPaise               int64 `json:"coins_paise"`         // coins the platform paid for (lower the dues)
	PreviousDuesPaise        int64 `json:"previous_dues_paise"` // passed on to whoever was owed the charge
}

// Quote is the full, explained bill.
type Quote struct {
	ConfigVersion int64  `json:"config_version"`
	Tier          string `json:"tier"`
	PaymentMethod string `json:"payment_method"`
	TaxInclusive  bool   `json:"tax_inclusive"`
	Lines         []Line `json:"lines"`
	// AddForFreeDeliveryPaise is how much more makes the delivery fee free (0 = already free or no such rule).
	AddForFreeDeliveryPaise int64 `json:"add_for_free_delivery_paise,omitempty"`
	// Split is the bill-truth line (store, pilot, HyperLocall).
	Split                BillSplit `json:"split"`
	ItemTotalPaise       int64     `json:"item_total_paise"`
	MRPTotalPaise        int64     `json:"mrp_total_paise"`
	CouponCode           string    `json:"coupon_code,omitempty"`
	DiscountPaise        int64     `json:"discount_paise"`
	FreeDeliveryByCoupon bool      `json:"free_delivery_by_coupon"`
	// Promotions are the basket-level promotion lines; PromoDiscountPaise is their total, taken off
	// the item total before the coupon (DiscountPaise is the coupon's or voucher's part only).
	Promotions         []CartPromo `json:"promotions,omitempty"`
	PromoDiscountPaise int64       `json:"promo_discount_paise"`
	Fees               []FeeLine   `json:"fees"`
	Taxes              []TaxLine   `json:"taxes"`
	TaxPaise           int64       `json:"tax_paise"` // GST added on top (excludes "included" GST)
	TipPaise           int64       `json:"tip_paise"`
	RoundingPaise      int64       `json:"rounding_paise"`
	TotalPaise         int64       `json:"total_paise"`
	SavingsPaise       int64       `json:"savings_paise"`       // MRP savings + discount + waived fees
	CoinsPaise         int64       `json:"coins_paise"`         // HL coins used (paid for by the platform)
	PreviousDuesPaise  int64       `json:"previous_dues_paise"` // an earlier unpaid cancellation charge
	// StoreTotalPaise is what the customer pays the store. Without direct pilot pay it equals TotalPaise.
	StoreTotalPaise int64 `json:"store_total_paise"`
	// PilotAtDoorPaise is what the customer pays the pilot at the door: the pilot's fees and the tip
	// (direct pilot pay only; 0 otherwise). TotalPaise = StoreTotalPaise + PilotAtDoorPaise.
	PilotAtDoorPaise int64      `json:"pilot_at_door_paise"`
	Settlement       Settlement `json:"settlement"`
}

// Calculate prices a cart. It returns a clear error when the cart cannot be ordered.
func Calculate(in Input) (*Quote, error) {
	cfg := in.Config
	if cfg == nil {
		return nil, errors.New("pricing config is missing")
	}
	if len(in.Items) == 0 {
		return nil, ErrEmptyCart
	}
	if in.TipPaise < 0 || (cfg.MaxTipPaise > 0 && in.TipPaise > cfg.MaxTipPaise) {
		return nil, ErrTipTooHigh
	}
	if sc, ok := cfg.Tiers[in.Tier]; !ok || !sc.Enabled {
		return nil, ErrTier
	}
	switch in.PaymentMethod {
	case "", PayUPIStore, PayUPIAtDoor, PayCash, PayRazorpay, PayZoho, PayUPIPlatform:
	default:
		return nil, ErrPayMethod
	}

	q := &Quote{
		ConfigVersion: in.ConfigVersion,
		Tier:          in.Tier,
		PaymentMethod: in.PaymentMethod,
		TaxInclusive:  in.Store.TaxInclusive,
		TipPaise:      in.TipPaise,
	}

	// ---- 1. Item lines, grouped into GST rate "buckets".
	type bucket struct {
		rate       int
		gross      int64 // item value in this rate (before discount)
		discount   int64 // discount allocated to this bucket
		taxable    int64
		tax        int64
		discountEx int64 // discount excluding GST (for settlement)
	}
	buckets := map[int]*bucket{}
	var unitPromoPlatformEx, unitPromoBrandEx int64
	for _, it := range in.Items {
		if it.Qty <= 0 || it.Qty > 100 || it.UnitPricePaise <= 0 || it.MRPPaise < 0 {
			return nil, fmt.Errorf("%w: %s", ErrInvalidItem, it.Name)
		}
		rate := cfg.Tax.GoodsRateBP
		if it.GSTRateBP != nil {
			rate = *it.GSTRateBP
		}
		if rate < 0 || rate > 4000 {
			return nil, fmt.Errorf("%w: bad GST rate on %s", ErrInvalidItem, it.Name)
		}
		mrp := it.MRPPaise
		if mrp < it.UnitPricePaise {
			mrp = it.UnitPricePaise // MRP is never shown below the selling price
		}
		line := Line{
			ItemID: it.ItemID, Name: it.Name, Qty: it.Qty, UnitPricePaise: it.UnitPricePaise, MRPPaise: mrp,
			LinePaise: it.UnitPricePaise * int64(it.Qty), GSTRateBP: rate, HSN: it.HSN, PromotionTitle: it.PromotionTitle,
		}
		if it.ListPricePaise > it.UnitPricePaise {
			line.ListPricePaise = it.ListPricePaise
		}
		if it.PromoPlatformPaise < 0 || it.PromoBrandPaise < 0 {
			return nil, fmt.Errorf("%w: %s", ErrInvalidItem, it.Name)
		}
		// The funded parts of a per-unit promotion, without GST (as the coupon's platform share).
		unitPromoPlatformEx += exGST(it.PromoPlatformPaise, rate, in.Store.TaxInclusive)
		unitPromoBrandEx += exGST(it.PromoBrandPaise, rate, in.Store.TaxInclusive)
		q.Lines = append(q.Lines, line)
		q.ItemTotalPaise += line.LinePaise
		q.MRPTotalPaise += mrp * int64(it.Qty)
		b := buckets[rate]
		if b == nil {
			b = &bucket{rate: rate}
			buckets[rate] = b
		}
		b.gross += line.LinePaise
	}
	if q.ItemTotalPaise < cfg.MinOrderPaise {
		return nil, &BelowMinimumError{ShortPaise: cfg.MinOrderPaise - q.ItemTotalPaise}
	}

	// Sorted rates make results deterministic (same input → same output, always).
	rates := make([]int, 0, len(buckets))
	for r := range buckets {
		rates = append(rates, r)
	}
	sort.Ints(rates)

	// ---- 2. Basket promotions, then the coupon (both on the item total only).
	for _, cp := range in.CartPromos {
		if cp.DiscountPaise < 0 || cp.PlatformBP < 0 || cp.BrandBP < 0 || cp.PlatformBP+cp.BrandBP > 10000 {
			return nil, ErrInvalidItem
		}
		cp.DiscountPaise = min(cp.DiscountPaise, q.ItemTotalPaise-q.PromoDiscountPaise)
		if cp.DiscountPaise <= 0 {
			continue
		}
		q.PromoDiscountPaise += cp.DiscountPaise
		q.Promotions = append(q.Promotions, cp)
	}
	// afterPromos is what the items cost after the promotions: the coupon works on it.
	afterPromos := q.ItemTotalPaise - q.PromoDiscountPaise
	// direct: the pilot is paid straight by the customer or the store (goods only).
	direct := in.DirectPilotPay && kindOf(in) == KindGoods
	var platformShareBP int
	if c := in.Coupon; c != nil {
		if afterPromos < c.MinCartPaise {
			return nil, ErrCouponMinCart
		}
		q.CouponCode = c.Code
		platformShareBP = clampInt(c.PlatformShareBP, 0, 10000)
		switch c.Kind {
		case "percent":
			q.DiscountPaise = mulBP(afterPromos, clampInt(c.ValueBP, 0, 10000))
		case "flat":
			q.DiscountPaise = c.ValuePaise
		case "free_delivery":
			// With direct pilot pay whoever funds the coupon pays the pilot the waived fee: the
			// store at pickup, HyperLocall (its share) through the pilot payout.
			q.FreeDeliveryByCoupon = true
		default:
			return nil, fmt.Errorf("unknown coupon kind %q", c.Kind)
		}
		if c.MaxDiscountPaise > 0 && q.DiscountPaise > c.MaxDiscountPaise {
			q.DiscountPaise = c.MaxDiscountPaise
		}
		q.DiscountPaise = max(0, min(q.DiscountPaise, afterPromos))
	}
	// Spread the discounts (promotions and coupon) over the rate buckets in proportion to their value.
	weights := make([]int64, len(rates))
	for i, r := range rates {
		weights[i] = buckets[r].gross
	}
	for i, share := range allocate(q.PromoDiscountPaise+q.DiscountPaise, weights) {
		buckets[rates[i]].discount = share
	}

	// ---- 3. Fees from the admin rules.
	ctx := ruleContext{in: in, itemTotal: q.ItemTotalPaise}
	for _, ft := range allFeeTypes {
		if ft == FeeSurge && !in.SurgeActive {
			continue
		}
		if ft == FeeRain && !in.RainMode {
			continue
		}
		if in.Pickup && isPilotFee(ft) {
			continue // the customer collects it: no ride to pay for
		}
		rule := storeRule(pickRule(cfg.FeeRules, ft, ctx), ft, ctx)
		if rule == nil {
			continue
		}
		amount := computeFormula(rule.Formula, q.ItemTotalPaise, in.DistanceM)
		line := FeeLine{Type: ft, Label: rule.Label, AmountPaise: amount, OriginalPaise: amount, RuleID: rule.ID}
		if line.Label == "" {
			line.Label = defaultFeeLabels[ft]
		}
		toPilot := direct && isPilotFee(ft)
		if toPilot {
			line.PaidTo = PaidToPilot
		}
		// Waivers: free above a cart value, or a free-delivery coupon. With direct pilot pay the
		// admin's "free above a cart value" rule does not waive a pilot's fee: nobody would pay the
		// pilot (only a store-funded coupon or a size exchange may, and then the store pays).
		if ft == FeeDelivery && rule.Formula.FreeAboveCartPaise > q.ItemTotalPaise && !toPilot && line.AmountPaise > 0 {
			// The cart bar's "Add ₹X for free delivery" (the server owns the amount).
			if add := rule.Formula.FreeAboveCartPaise - q.ItemTotalPaise; q.AddForFreeDeliveryPaise == 0 || add < q.AddForFreeDeliveryPaise {
				q.AddForFreeDeliveryPaise = add
			}
		}
		if rule.Formula.FreeAboveCartPaise > 0 && q.ItemTotalPaise >= rule.Formula.FreeAboveCartPaise && !toPilot {
			line.AmountPaise, line.WaivedReason = 0, "free_above_cart"
		} else if ft == FeeDelivery && q.FreeDeliveryByCoupon {
			line.AmountPaise, line.WaivedReason = 0, "coupon"
		} else if ft == FeeDelivery && in.DeliveryCapPaise != nil && line.AmountPaise > max(*in.DeliveryCapPaise, 0) {
			line.AmountPaise, line.WaivedReason = max(*in.DeliveryCapPaise, 0), "size_exchange"
		}
		// With direct pilot pay the delivery fee is free only when someone pays the pilot instead:
		// the shop (its own free delivery) or HyperLocall (its free delivery).
		if ft == FeeDelivery && toPilot && line.AmountPaise > 0 {
			for _, free := range []struct {
				above  int64
				reason string
			}{{in.StoreFreeDeliveryAbovePaise, "store_free_delivery"}, {in.PlatformFreeDeliveryAbovePaise, "platform_free_delivery"}} {
				if free.above <= 0 {
					continue
				}
				if q.ItemTotalPaise >= free.above {
					line.AmountPaise, line.WaivedReason = 0, free.reason
					break
				}
				if add := free.above - q.ItemTotalPaise; q.AddForFreeDeliveryPaise == 0 || add < q.AddForFreeDeliveryPaise {
					q.AddForFreeDeliveryPaise = add
				}
			}
		}
		if line.AmountPaise == 0 && line.OriginalPaise == 0 {
			continue // nothing to show
		}
		q.Fees = append(q.Fees, line)
	}

	// ---- 4. GST on goods (the store's) and on the platform's fees.
	sameState := in.CustomerStateCode == "" || in.CustomerStateCode == in.Store.StateCode
	var goodsGST, goodsGSTAdded, goodsTaxable, discountEx int64
	for _, r := range rates {
		b := buckets[r]
		net := b.gross
		if cfg.Tax.DiscountReducesGoodsValue {
			net -= b.discount
		}
		if in.Store.TaxInclusive {
			// Prices already contain GST: take the GST portion out of the price.
			b.tax = divRound(net*int64(r), int64(10000+r))
			b.taxable = net - b.tax
			b.discountEx = b.discount - divRound(b.discount*int64(r), int64(10000+r))
		} else {
			b.taxable = net
			b.tax = mulBP(net, r)
			b.discountEx = b.discount
		}
		if !cfg.Tax.DiscountReducesGoodsValue {
			b.taxable -= b.discountEx
		}
		goodsTaxable += b.taxable
		goodsGST += b.tax
		discountEx += b.discountEx
		if r == 0 {
			continue // exempt goods get no tax line
		}
		tl := taxLine("goods", fmt.Sprintf("GST on items %s", pct(r)), r, net, b.tax, sameState)
		if in.Store.TaxInclusive {
			tl.TaxablePaise = net - b.tax
			tl.Included = true
		} else {
			goodsGSTAdded += b.tax
		}
		q.Taxes = append(q.Taxes, tl)
	}

	// feesTaxable is the platform's fees on the store's bill. With direct pilot pay the pilot's fees
	// are kept apart: pilotAtDoor is what the customer pays the pilot, pilotByStore what the store
	// pays the pilot for a fee it waived. No GST is added to the pilot's fees on the bill; the
	// section 9(5) GST on the ride is recovered from the pilot's tokens (T46, CA).
	// Each fee has its own SAC and GST rate (delivery-type fees may differ from the platform fee);
	// GST is worked out per rate and split by HyperLocall's own state against the customer's.
	feeState := sameState
	if in.PlatformStateCode != "" {
		feeState = in.CustomerStateCode == "" || in.CustomerStateCode == in.PlatformStateCode
	}
	var feesTaxable, pilotAtDoor, pilotByStore, pilotByPlatform int64
	feeByRate := map[int]int64{}
	sacByRate := map[int]string{}
	for i := range q.Fees {
		f := &q.Fees[i]
		if f.PaidTo == PaidToPilot {
			pilotAtDoor += f.AmountPaise
			waived := f.OriginalPaise - f.AmountPaise
			byPlatform := int64(0)
			switch f.WaivedReason {
			case "platform_free_delivery":
				byPlatform = waived
			case "coupon":
				byPlatform = mulBP(waived, platformShareBP)
			}
			pilotByPlatform += byPlatform
			pilotByStore += waived - byPlatform
			continue
		}
		f.SAC, f.GSTRateBP = cfg.Tax.PlatformSAC, cfg.Tax.ServiceRateBP
		if isPilotFee(f.Type) {
			f.SAC = cfg.Tax.DeliverySAC
			if cfg.Tax.DeliveryRateBP > 0 {
				f.GSTRateBP = cfg.Tax.DeliveryRateBP
			}
		}
		feesTaxable += f.AmountPaise
		feeByRate[f.GSTRateBP] += f.AmountPaise
		if _, seen := sacByRate[f.GSTRateBP]; !seen {
			sacByRate[f.GSTRateBP] = f.SAC
		}
	}
	feeRates := make([]int, 0, len(feeByRate))
	for r := range feeByRate {
		feeRates = append(feeRates, r)
	}
	sort.Ints(feeRates)
	var feesGST int64
	for _, r := range feeRates {
		tax := mulBP(feeByRate[r], r)
		if tax <= 0 {
			continue
		}
		feesGST += tax
		tl := taxLine("service", fmt.Sprintf("GST on fees %s", pct(r)), r, feeByRate[r], tax, feeState)
		tl.SAC = sacByRate[r]
		q.Taxes = append(q.Taxes, tl)
	}
	q.TaxPaise = goodsGSTAdded + feesGST

	// ---- 5. Total.
	if in.CoinsPaise < 0 || in.PreviousDuesPaise < 0 {
		return nil, ErrInvalidItem
	}
	// total is the store's part of the bill. The tip is in it unless the pilot is paid directly.
	total := q.ItemTotalPaise - q.PromoDiscountPaise - q.DiscountPaise + feesTaxable + q.TaxPaise + in.PreviousDuesPaise
	if direct {
		pilotAtDoor += q.TipPaise
	} else {
		total += q.TipPaise
	}
	// Coins never make the bill negative.
	q.CoinsPaise = min(in.CoinsPaise, max(total, 0))
	q.PreviousDuesPaise = in.PreviousDuesPaise
	total -= q.CoinsPaise
	if total < 0 {
		total = 0
	}
	if cfg.RoundToRupee {
		rounded := divRound(total, 100) * 100
		q.RoundingPaise = rounded - total
		total = rounded
	}
	q.StoreTotalPaise, q.PilotAtDoorPaise = total, pilotAtDoor
	q.TotalPaise = total + pilotAtDoor
	if cfg.MaxOrderPaise > 0 && q.TotalPaise > cfg.MaxOrderPaise {
		return nil, ErrAboveMaximum
	}
	if in.PaymentMethod == PayCash && cfg.MaxCashPaise > 0 && q.TotalPaise > cfg.MaxCashPaise {
		return nil, ErrCashLimit
	}

	q.SavingsPaise = (q.MRPTotalPaise - q.ItemTotalPaise) + q.PromoDiscountPaise + q.DiscountPaise
	for _, f := range q.Fees {
		q.SavingsPaise += f.OriginalPaise - f.AmountPaise
	}

	// ---- 6. Settlement: who gets what.
	// The discounts without GST are split between the basket promotions and the coupon in proportion
	// to their amounts; each basket promotion's funded shares come out of its own part.
	parts := allocate(discountEx, []int64{q.PromoDiscountPaise, q.DiscountPaise})
	promoEx, couponEx := parts[0], parts[1]
	promoPlatformEx, promoBrandEx := unitPromoPlatformEx, unitPromoBrandEx
	if len(q.Promotions) > 0 {
		w := make([]int64, len(q.Promotions))
		for i, cp := range q.Promotions {
			w[i] = cp.DiscountPaise
		}
		for i, ex := range allocate(promoEx, w) {
			promoPlatformEx += mulBP(ex, q.Promotions[i].PlatformBP)
			promoBrandEx += mulBP(ex, q.Promotions[i].BrandBP)
		}
	}
	q.Settlement = settle(cfg, in, q, goodsTaxable, goodsGST, couponEx, platformShareBP, promoPlatformEx, promoBrandEx, feesTaxable, feesGST)
	if direct {
		// The pilot is paid outside HyperLocall: the customer pays the pilot's fees and tip at the
		// door, the store pays a fee it waived at pickup. None of it is in the store's dues.
		s := &q.Settlement
		s.DirectPilotPay = true
		s.VendorDuesPaise -= s.TipPaise
		s.TipPaise = 0
		s.PilotPayoutPaise = pilotAtDoor - q.TipPaise + pilotByStore + pilotByPlatform
		s.PilotPaidByStorePaise = pilotByStore
		s.PilotPaidByPlatformPaise = pilotByPlatform
		s.StoreNetPaise = q.StoreTotalPaise - s.VendorDuesPaise - pilotByStore
		s.PlatformMarginPaise = s.VendorDuesPaise - s.TDSPaise - s.GSTPayablePaise - s.PreviousDuesPaise + s.PromoBrandPaise - pilotByPlatform
	}
	q.Split = billSplit(q)
	return q, nil
}

// BillSplit is the bill-truth line: where each rupee the customer pays goes.
type BillSplit struct {
	StorePaise    int64 `json:"store_paise"`
	PilotPaise    int64 `json:"pilot_paise"`
	PlatformPaise int64 `json:"platform_paise"`
}

// billSplit divides the customer's total between the store, the pilot and HyperLocall. The
// platform's part is only its own customer fees (platform fee, small cart) with their GST; the
// shop's token fee is paid by the shop, not by the customer.
func billSplit(q *Quote) BillSplit {
	var sp BillSplit
	for _, f := range q.Fees {
		switch {
		case isPilotFee(f.Type):
			sp.PilotPaise += f.AmountPaise
		default:
			sp.PlatformPaise += f.AmountPaise
		}
	}
	sp.PilotPaise += q.TipPaise
	sp.StorePaise = max(q.TotalPaise-sp.PilotPaise-sp.PlatformPaise, 0)
	return sp
}

// settle works out what the store owes the platform, pilot pay, taxes and the platform margin.
// discountEx is the coupon's discount without GST; promoPlatformEx and promoBrandEx are the promotion
// parts the platform and brands fund (without GST).
func settle(cfg *Config, in Input, q *Quote, goodsTaxable, goodsGST, discountEx int64, platformShareBP int, promoPlatformEx, promoBrandEx, fees, feesGST int64) Settlement {
	s := Settlement{GoodsTaxablePaise: goodsTaxable, GoodsGSTPaise: goodsGST, FeesPaise: fees, FeesGSTPaise: feesGST, TipPaise: q.TipPaise}

	// The platform tops up the part of the coupon it agreed to fund, and the platform and brands the
	// promotion parts they fund: the store is made whole for them (they count in its gross, as sales
	// value, for commission and TDS) and they lower its dues. Tax treatment of each share (CA).
	s.PlatformDiscountPaise = mulBP(discountEx, platformShareBP)
	s.PromoPlatformPaise, s.PromoBrandPaise = promoPlatformEx, promoBrandEx
	s.StoreGrossPaise = goodsTaxable + s.PlatformDiscountPaise + promoPlatformEx + promoBrandEx

	s.CommissionBP = CommissionRate(cfg, in.Store, in.Tier)
	s.CommissionPaise = mulBP(s.StoreGrossPaise, s.CommissionBP)
	if storeRate := storeOwnRate(in.Store, in.Tier); storeRate == nil && hasCategoryRates(in.Items) && q.ItemTotalPaise > 0 {
		// Category rates: each line's share of the commissionable value at its own rate. The last
		// line takes what is left of the value, so the shares always add up exactly.
		var sum, given int64
		for i, it := range in.Items {
			line := it.UnitPricePaise * int64(it.Qty)
			share := s.StoreGrossPaise * line / q.ItemTotalPaise
			if i == len(in.Items)-1 {
				share = s.StoreGrossPaise - given
			}
			given += share
			rate := it.CommissionBP
			if rate <= 0 {
				rate = s.CommissionBP
			}
			sum += mulBP(share, rate)
		}
		s.CommissionPaise = sum
		if s.StoreGrossPaise > 0 {
			s.CommissionBP = int(sum * 10_000 / s.StoreGrossPaise)
		}
	}
	s.FixedFeePaise = cfg.Commission.FixedPerOrderPaise
	if in.Store.FixedPerOrderPaise != nil {
		s.FixedFeePaise = *in.Store.FixedPerOrderPaise
	}
	// The flat shop token fee by item value (DECISIONS 2) goes on the same fixed-fee line, with its
	// own GST rate (tax.token_fee_gst_bp, CA).
	s.ShopFeePaise = ShopFee(cfg, ShopFeeInput{ItemValuePaise: goodsTaxable, Service: in.Store.Service, CityID: in.Store.CityID,
		ZoneID: in.Store.ZoneID, Pickup: in.Pickup, StoreSlabs: in.Store.FeeSlabs})
	if kindOf(in) != KindGoods {
		s.ShopFeePaise = 0
	}
	feeGST := cfg.Tax.TokenFeeGSTBP
	if feeGST <= 0 {
		feeGST = cfg.Tax.CommissionGSTRateBP
	}
	s.CommissionGSTPaise = mulBP(s.CommissionPaise+s.FixedFeePaise, cfg.Tax.CommissionGSTRateBP) + mulBP(s.ShopFeePaise, feeGST)
	s.FixedFeePaise += s.ShopFeePaise
	// TDS (194-O) is on the gross amount of goods sold, i.e. including GST.
	s.TDSPaise = mulBP(s.StoreGrossPaise+goodsGST, cfg.Tax.TDSRateBP)
	// TCS under section 52 applies only when HyperLocall itself collects the money (card or the
	// platform's UPI); with direct payment to the store nothing is collected, so nothing is due. (CA)
	if IsGateway(in.PaymentMethod) || in.PaymentMethod == PayUPIPlatform {
		s.TCSPaise = mulBP(s.StoreGrossPaise, cfg.Tax.TCSRateBP)
	}

	// The store collects the whole bill. It passes on the platform's share (fees, commission, taxes,
	// the tip, an earlier cancellation charge) and is made whole for coins the platform paid for.
	s.CoinsPaise, s.PreviousDuesPaise = q.CoinsPaise, q.PreviousDuesPaise
	s.VendorDuesPaise = s.CommissionPaise + s.FixedFeePaise + s.CommissionGSTPaise + s.FeesPaise + s.FeesGSTPaise +
		s.TipPaise + s.TDSPaise + s.TCSPaise - s.PlatformDiscountPaise - s.PromoPlatformPaise - s.PromoBrandPaise + s.PreviousDuesPaise - s.CoinsPaise
	s.StoreNetPaise = q.StoreTotalPaise - s.VendorDuesPaise
	s.GSTPayablePaise = s.CommissionGSTPaise + s.FeesGSTPaise + s.TCSPaise

	// Estimated pilot pay for a bike over this distance. The real amount is fixed when a pilot is
	// assigned (their own vehicle and terms, stacking and route bonuses). Bookings have no pilot.
	if kindOf(in) == KindGoods && !in.Pickup {
		s.PilotPayoutPaise = PilotPay(cfg, "bike", nil, PayInput{DistanceM: in.DistanceM, Rain: in.RainMode, Surge: in.SurgeActive})
	}

	// Margin = what the platform keeps after passing on taxes, TDS, the tip and the pilot's pay. A
	// brand's funding lowers the dues but is paid from the brand's wallet, not by the platform.
	s.PlatformMarginPaise = s.VendorDuesPaise - s.TDSPaise - s.GSTPayablePaise - s.TipPaise - s.PilotPayoutPaise - s.PreviousDuesPaise + s.PromoBrandPaise
	return s
}

// ExGST takes the GST out of an amount when prices include it (see exGST).
func ExGST(amount int64, rate int, inclusive bool) int64 { return exGST(amount, rate, inclusive) }

// exGST takes the GST out of an amount when prices include it.
func exGST(amount int64, rate int, inclusive bool) int64 {
	if !inclusive || amount <= 0 {
		return amount
	}
	return amount - divRound(amount*int64(rate), int64(10000+rate))
}

// storeOwnRate returns the store's own commission terms for a tier, if it has any.
func storeOwnRate(st StoreInfo, tier string) *int {
	if bp, ok := st.TierCommissionBP[tier]; ok {
		return &bp
	}
	return st.CommissionBP
}

// hasCategoryRates reports whether any line carries its category's commission.
func hasCategoryRates(items []Item) bool {
	for _, it := range items {
		if it.CommissionBP > 0 {
			return true
		}
	}
	return false
}

// CommissionRate picks the commission for a store and tier: the store's own tier rate, then its
// own general rate, then the platform's tier rate, then the platform default.
func CommissionRate(cfg *Config, st StoreInfo, tier string) int {
	if bp, ok := st.TierCommissionBP[tier]; ok {
		return bp
	}
	if st.CommissionBP != nil {
		return *st.CommissionBP
	}
	if bp, ok := cfg.Commission.TierBP[tier]; ok {
		return bp
	}
	return cfg.Commission.DefaultBP
}

// PilotTerms are a pilot's personal pay terms; nil fields use the vehicle defaults.
type PilotTerms struct {
	BasePaise         *int64 `json:"base_paise"`
	FreeDistanceM     *int   `json:"free_distance_m"`
	PerKmPaise        *int64 `json:"per_km_paise"`
	PerExtraStopPaise *int64 `json:"per_extra_stop_paise"`
	RouteBonusPaise   *int64 `json:"route_bonus_paise"`
}

// PayInput describes one delivery for pilot pay.
type PayInput struct {
	DistanceM int  // pickup → drop distance
	ExtraStop bool // stacked onto a trip that already carries another order
	RouteTrip bool // carried along an announced route
	Rain      bool
	Surge     bool
}

// PilotPay works out what a pilot earns for one delivery (tips are added separately).
func PilotPay(cfg *Config, vehicle string, t *PilotTerms, in PayInput) int64 {
	vp := EffectiveVehiclePay(cfg, vehicle, t)
	pay := vp.BasePaise
	if in.ExtraStop {
		// A stacked order costs the pilot a short stop, not a whole new trip.
		pay = vp.PerExtraStopPaise
	}
	if extra := in.DistanceM - vp.FreeDistanceM; extra > 0 && !in.ExtraStop {
		pay += int64((extra+999)/1000) * vp.PerKmPaise
	}
	if in.RouteTrip {
		pay += vp.RouteBonusPaise
	}
	if in.Rain {
		pay += cfg.PilotPay.RainBonusPaise
	}
	if in.Surge {
		pay += cfg.PilotPay.SurgeBonusPaise
	}
	return pay
}

// EffectiveVehiclePay is the pay a pilot gets on vehicle: the vehicle's published pay with the
// pilot's own terms laid over it (nil terms = the vehicle's pay).
func EffectiveVehiclePay(cfg *Config, vehicle string, t *PilotTerms) VehiclePay {
	vp, ok := cfg.PilotPay.Vehicles[vehicle]
	if !ok {
		vp = cfg.PilotPay.Vehicles["bike"]
	}
	if t != nil {
		if t.BasePaise != nil {
			vp.BasePaise = *t.BasePaise
		}
		if t.FreeDistanceM != nil {
			vp.FreeDistanceM = *t.FreeDistanceM
		}
		if t.PerKmPaise != nil {
			vp.PerKmPaise = *t.PerKmPaise
		}
		if t.PerExtraStopPaise != nil {
			vp.PerExtraStopPaise = *t.PerExtraStopPaise
		}
		if t.RouteBonusPaise != nil {
			vp.RouteBonusPaise = *t.RouteBonusPaise
		}
	}
	return vp
}

// TravelMinutes estimates riding time for a distance on a vehicle (used for promises and ETAs
// without paying for a maps call).
func TravelMinutes(cfg *Config, vehicle string, distanceM int) int {
	vp, ok := cfg.PilotPay.Vehicles[vehicle]
	if !ok || vp.SpeedKmh <= 0 {
		vp.SpeedKmh = 20
	}
	return int(float64(distanceM)/1000/float64(vp.SpeedKmh)*60) + 1
}

// Window returns the delivery window [after, by] promised for a tier ordered at now. Same-day orders
// after the cut-off are refused (the tier is hidden). Scheduled windows come from ScheduledWindow.
func Window(cfg *Config, tier string, now time.Time, prepMin, travelMin int) (time.Time, time.Time, error) {
	sc, ok := cfg.Tiers[tier]
	if !ok || !sc.Enabled || tier == TierScheduled {
		return time.Time{}, time.Time{}, ErrTier
	}
	if tier == TierSameDay {
		local := now.In(IST)
		if sc.CutoffHour > 0 && local.Hour() >= sc.CutoffHour {
			return time.Time{}, time.Time{}, ErrTier
		}
		end := time.Date(local.Year(), local.Month(), local.Day(), sc.DeliverByHour, 0, 0, 0, IST)
		if !end.After(now) {
			return time.Time{}, time.Time{}, ErrTier
		}
		return now, end, nil
	}
	by := now.Add(time.Duration(sc.PromiseMinutes) * time.Minute)
	if tier == TierInstant {
		// The real promise is preparation plus riding time, never more than the tier's limit.
		if est := now.Add(time.Duration(prepMin+travelMin+5) * time.Minute); est.Before(by) {
			by = est
		}
	}
	return now.Add(time.Duration(sc.EarliestMin) * time.Minute), by, nil
}

// ScheduledWindow checks a slot the customer picked: it must start at least an hour from now and
// within 7 days, and last between 30 minutes and 4 hours.
func ScheduledWindow(cfg *Config, now, start, end time.Time) error {
	sc, ok := cfg.Tiers[TierScheduled]
	if !ok || !sc.Enabled {
		return ErrTier
	}
	if start.Before(now.Add(time.Hour)) || start.After(now.Add(7*24*time.Hour)) || end.Sub(start) < 30*time.Minute || end.Sub(start) > 4*time.Hour {
		return ErrTier
	}
	return nil
}

// ruleContext is the information fee rule conditions are checked against.
type ruleContext struct {
	in        Input
	itemTotal int64
}

// pickRule finds the single best rule of a type: most specific scope first, then highest priority.
func pickRule(rules []FeeRule, ft FeeType, ctx ruleContext) *FeeRule {
	var best *FeeRule
	for i := range rules {
		r := &rules[i]
		if !r.Enabled || r.Type != ft || !scopeMatches(r.Scope, ctx.in.Store) || !conditionsMatch(r.Conditions, ctx) {
			continue
		}
		if best == nil || better(r, best) {
			best = r
		}
	}
	return best
}

// better reports whether rule a should win over rule b.
func better(a, b *FeeRule) bool {
	if sa, sb := specificity[a.Scope.Level], specificity[b.Scope.Level]; sa != sb {
		return sa > sb
	}
	if a.Priority != b.Priority {
		return a.Priority > b.Priority
	}
	return a.ID < b.ID // stable tie-break
}

// scopeMatches checks that a rule's scope covers this store.
func scopeMatches(s Scope, st StoreInfo) bool {
	switch s.Level {
	case ScopeGlobal:
		return true
	case ScopeCity:
		return s.ID == st.CityID
	case ScopeZone:
		return s.ID == st.ZoneID && st.ZoneID != ""
	case ScopeStore:
		return s.ID == st.ID
	}
	return false
}

// conditionsMatch checks every condition of a rule against the current order.
func conditionsMatch(c Conditions, ctx ruleContext) bool {
	in := ctx.in
	now := in.Now.In(IST)
	if kinds := c.Kinds; (len(kinds) == 0 && kindOf(in) != KindGoods) || (len(kinds) > 0 && !slices.Contains(kinds, kindOf(in))) {
		return false
	}
	if len(c.Tiers) > 0 && !slices.Contains(c.Tiers, in.Tier) {
		return false
	}
	if len(c.PaymentMethods) > 0 && !slices.Contains(c.PaymentMethods, in.PaymentMethod) {
		return false
	}
	if len(c.DaysOfWeek) > 0 && !slices.Contains(c.DaysOfWeek, int(now.Weekday())) {
		return false
	}
	if c.StartMinute != nil && c.EndMinute != nil {
		m := now.Hour()*60 + now.Minute()
		s, e := *c.StartMinute, *c.EndMinute
		if s <= e {
			if m < s || m >= e {
				return false
			}
		} else if m < s && m >= e { // window crosses midnight
			return false
		}
	}
	if c.MinCartPaise > 0 && ctx.itemTotal < c.MinCartPaise {
		return false
	}
	if c.MaxCartPaise > 0 && ctx.itemTotal > c.MaxCartPaise {
		return false
	}
	if c.MinDistanceM > 0 && in.DistanceM < c.MinDistanceM {
		return false
	}
	if c.MaxDistanceM > 0 && in.DistanceM > c.MaxDistanceM {
		return false
	}
	if c.ValidFrom != nil && in.Now.Before(*c.ValidFrom) {
		return false
	}
	if c.ValidTo != nil && !in.Now.Before(*c.ValidTo) {
		return false
	}
	return true
}

// computeFormula returns the fee amount for a formula, before any waivers.
func computeFormula(f Formula, base int64, distanceM int) int64 {
	var amount int64
	switch f.Kind {
	case FormulaFlat:
		amount = f.FlatPaise
	case FormulaPercent:
		amount = mulBP(base, f.PercentBP)
	case FormulaDistanceSlabs:
		amount = slabFee(f, distanceM)
	}
	if f.MinPaise > 0 && amount < f.MinPaise {
		amount = f.MinPaise
	}
	if f.MaxPaise > 0 && amount > f.MaxPaise {
		amount = f.MaxPaise
	}
	return amount
}

// slabFee finds the distance band for distanceM; beyond the last band each started km costs extra.
func slabFee(f Formula, distanceM int) int64 {
	if len(f.Slabs) == 0 {
		return 0
	}
	for _, s := range f.Slabs {
		if distanceM <= s.UpToM {
			return s.FeePaise
		}
	}
	last := f.Slabs[len(f.Slabs)-1]
	extraKm := int64((distanceM - last.UpToM + 999) / 1000)
	return last.FeePaise + extraKm*f.PerExtraKmPaise
}

// taxLine builds a GST line, splitting into CGST+SGST (same state) or IGST (different states).
func taxLine(kind, label string, rate int, taxable, tax int64, sameState bool) TaxLine {
	tl := TaxLine{Kind: kind, Label: label, RateBP: rate, TaxablePaise: taxable, TotalPaise: tax}
	if sameState {
		tl.CGSTPaise = tax / 2
		tl.SGSTPaise = tax - tl.CGSTPaise
	} else {
		tl.IGSTPaise = tax
	}
	return tl
}

// MulBP multiplies an amount by a basis-point rate, rounding half away from zero.
func MulBP(amount int64, bp int) int64 { return mulBP(amount, bp) }

// mulBP multiplies an amount by a basis-point rate, rounding half up. Works for negative amounts too.
func mulBP(amount int64, bp int) int64 {
	return divRound(amount*int64(bp), 10000)
}

// divRound divides a by b (b > 0), rounding to the nearest whole number (halves away from zero).
func divRound(a, b int64) int64 {
	if a >= 0 {
		return (a + b/2) / b
	}
	return -((-a + b/2) / b)
}

// Allocate splits total into parts proportional to weights, adding up exactly (see allocate).
func Allocate(total int64, weights []int64) []int64 { return allocate(total, weights) }

// allocate splits total into parts proportional to weights. The parts always add up exactly to
// total (the "largest remainder" method), so no paisa is ever lost or created.
func allocate(total int64, weights []int64) []int64 {
	out := make([]int64, len(weights))
	var sum int64
	for _, w := range weights {
		sum += w
	}
	if total == 0 || sum == 0 {
		return out
	}
	type rem struct {
		idx int
		r   int64
	}
	rems := make([]rem, len(weights))
	var given int64
	for i, w := range weights {
		out[i] = total * w / sum
		rems[i] = rem{i, total * w % sum}
		given += out[i]
	}
	sort.SliceStable(rems, func(a, b int) bool { return rems[a].r > rems[b].r })
	for i := int64(0); i < total-given; i++ {
		out[rems[i%int64(len(rems))].idx]++
	}
	return out
}

// pct formats a basis-point rate as a percentage label, e.g. 500 → "5%", 250 → "2.5%".
func pct(bp int) string {
	if bp%100 == 0 {
		return fmt.Sprintf("%d%%", bp/100)
	}
	return fmt.Sprintf("%.2g%%", float64(bp)/100)
}

// clampInt keeps v between lo and hi.
func clampInt(v, lo, hi int) int {
	return max(lo, min(v, hi))
}

// BelowMinimumError is a cart under the minimum order value; ShortPaise is how much more is needed.
// errors.Is(err, ErrBelowMinimum) still holds.
type BelowMinimumError struct{ ShortPaise int64 }

func (e *BelowMinimumError) Error() string        { return ErrBelowMinimum.Error() }
func (e *BelowMinimumError) Is(target error) bool { return target == ErrBelowMinimum }
