package pricing

import (
	"testing"
	"time"
)

// TestStoreTermsOnBill checks that a store's own terms replace the published commission, fixed fee,
// delivery, platform and small-cart fee, and that a store without terms is priced as before.
func TestStoreTermsOnBill(t *testing.T) {
	def := Default()
	cfg := &def
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, IST)
	in := func(st StoreInfo, unitPaise int64) Input {
		return Input{Config: cfg, Store: st, Items: []Item{{ItemID: "1", Name: "Rice", UnitPricePaise: unitPaise, MRPPaise: unitPaise, Qty: 1}},
			Tier: TierInstant, PaymentMethod: PayUPIStore, DistanceM: 2500, Now: now}
	}
	base := StoreInfo{ID: "s1", StateCode: "27", TaxInclusive: true}
	fee := func(q *Quote, ft FeeType) (int64, bool) {
		for _, f := range q.Fees {
			if f.Type == ft {
				return f.AmountPaise, true
			}
		}
		return 0, false
	}

	plain, err := Calculate(in(base, 50000))
	if err != nil {
		t.Fatal(err)
	}
	if got := plain.Settlement.CommissionBP; got != cfg.Commission.DefaultBP {
		t.Fatalf("no terms: commission %d, want platform default %d", got, cfg.Commission.DefaultBP)
	}

	commission, fixed, platform, small, below := 1200, int64(500), int64(0), int64(1500), int64(20000)
	terms := &StoreTerms{CommissionBP: &commission, FixedPerOrderPaise: &fixed, PlatformFeePaise: &platform,
		SmallCartFeePaise: &small, SmallCartBelowPaise: &below,
		Delivery: &StoreDelivery{Slabs: []Slab{{UpToM: 2000, FeePaise: 1000}, {UpToM: 3000, FeePaise: 2500}}, FreeAboveCartPaise: 100000}}
	if err := terms.Validate(); err != nil {
		t.Fatal(err)
	}
	own, err := Calculate(in(base.WithTerms(terms), 15000))
	if err != nil {
		t.Fatal(err)
	}
	if own.Settlement.CommissionBP != 1200 || own.Settlement.FixedFeePaise != 500 {
		t.Fatalf("own terms: commission %d bp, fixed %d; want 1200 bp, 500", own.Settlement.CommissionBP, own.Settlement.FixedFeePaise)
	}
	if got, _ := fee(own, FeeDelivery); got != 2500 {
		t.Fatalf("own delivery fee at 2.5 km = %d, want 2500", got)
	}
	if _, ok := fee(own, FeePlatform); ok {
		t.Fatal("platform fee set to ₹0 must not appear on the bill")
	}
	if got, _ := fee(own, FeeSmallCart); got != 1500 {
		t.Fatalf("small-cart fee on ₹150 = %d, want 1500", got)
	}
	big, err := Calculate(in(base.WithTerms(terms), 120000))
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := fee(big, FeeDelivery); got != 0 {
		t.Fatalf("delivery above the store's free-delivery value = %d, want 0", got)
	}
	if _, ok := fee(big, FeeSmallCart); ok {
		t.Fatal("small-cart fee must not apply above the store's value")
	}

	ch := StoreChargesFor(cfg, base.WithTerms(terms), nil)
	if ch.CommissionBP != 1200 || len(ch.Delivery) != 1 || ch.PlatformFee != nil {
		t.Fatalf("charges view = %+v", ch)
	}
	if len(ch.Own) != 5 {
		t.Fatalf("own fields = %v, want commission, fixed_fee, delivery, platform_fee, small_cart", ch.Own)
	}

	bad := 6000
	if (&StoreTerms{CommissionBP: &bad}).Validate() == nil {
		t.Fatal("60% commission must be refused")
	}
	if (&StoreTerms{SmallCartFeePaise: &small}).Validate() == nil {
		t.Fatal("small-cart fee without its value must be refused")
	}
}
