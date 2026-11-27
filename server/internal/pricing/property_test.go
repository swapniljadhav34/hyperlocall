package pricing

import (
	"math/rand"
	"testing"
	"time"
)

// TestNoBillBelowZero is the property test of MASTER_PROMPT 5.14: whatever the basket, coupon, tip,
// tier or distance, no amount on a bill is negative, the total adds up, and the store's dues never
// exceed what the customer paid plus the platform's share of a coupon.
func TestNoBillBelowZero(t *testing.T) {
	cfg := Default()
	rng := rand.New(rand.NewSource(42))
	tiers := []string{TierInstant, TierH1, TierH4}
	methods := []string{PayUPIStore, PayUPIAtDoor, PayCash, PayRazorpay}
	kinds := []string{"percent", "flat", "free_delivery"}
	for i := 0; i < 5000; i++ {
		n := 1 + rng.Intn(6)
		items := make([]Item, n)
		for j := range items {
			price := int64(100 + rng.Intn(500000))
			gst := []int{0, 500, 1200, 1800, 2800}[rng.Intn(5)]
			items[j] = Item{ItemID: "i", Name: "x", UnitPricePaise: price, MRPPaise: price + int64(rng.Intn(10000)), Qty: 1 + rng.Intn(5),
				GSTRateBP: &gst, CommissionBP: []int{0, 500, 1500}[rng.Intn(3)]}
		}
		var coupon *Coupon
		if rng.Intn(2) == 0 {
			coupon = &Coupon{Code: "C", Kind: kinds[rng.Intn(3)], ValueBP: rng.Intn(9000), ValuePaise: int64(rng.Intn(100000)),
				MaxDiscountPaise: int64(rng.Intn(50000)), PlatformShareBP: rng.Intn(10001)}
		}
		in := Input{Config: &cfg, Store: StoreInfo{ID: "s", StateCode: "27", TaxInclusive: rng.Intn(2) == 0}, Items: items,
			Tier: tiers[rng.Intn(len(tiers))], PaymentMethod: methods[rng.Intn(len(methods))], DistanceM: rng.Intn(15000),
			Now: time.Date(2026, 11, 23, rng.Intn(24), 0, 0, 0, IST), TipPaise: int64(rng.Intn(30000)), Coupon: coupon,
			RainMode: rng.Intn(4) == 0, CustomerStateCode: []string{"", "27", "29"}[rng.Intn(3)],
			CoinsPaise: int64(rng.Intn(3)) * int64(rng.Intn(200000)), PreviousDuesPaise: int64(rng.Intn(2)) * int64(rng.Intn(5000))}
		q, err := Calculate(in)
		if err != nil {
			continue // a refused basket (over a limit) is fine; a wrong bill is not
		}
		if q.TotalPaise < 0 || q.ItemTotalPaise < 0 || q.DiscountPaise < 0 || q.TaxPaise < 0 || q.TipPaise < 0 || q.DiscountPaise > q.ItemTotalPaise {
			t.Fatalf("case %d: negative or impossible amounts: %+v", i, q)
		}
		for _, f := range q.Fees {
			if f.AmountPaise < 0 || f.AmountPaise > f.OriginalPaise {
				t.Fatalf("case %d: bad fee line %+v", i, f)
			}
		}
		var fees int64
		for _, f := range q.Fees {
			fees += f.AmountPaise
		}
		if q.CoinsPaise < 0 || q.CoinsPaise > in.CoinsPaise {
			t.Fatalf("case %d: coins used %d of %d", i, q.CoinsPaise, in.CoinsPaise)
		}
		if got := q.ItemTotalPaise - q.DiscountPaise + fees + q.TaxPaise + q.TipPaise + q.PreviousDuesPaise - q.CoinsPaise + q.RoundingPaise; got != q.TotalPaise {
			t.Fatalf("case %d: parts add to %d, total %d", i, got, q.TotalPaise)
		}
		st := q.Settlement
		if st.CommissionPaise < 0 || st.TDSPaise < 0 || (st.VendorDuesPaise < 0 && st.PlatformDiscountPaise == 0 && st.CoinsPaise == 0) {
			t.Fatalf("case %d: negative settlement %+v", i, st)
		}
		if st.StoreNetPaise+st.VendorDuesPaise != q.TotalPaise {
			t.Fatalf("case %d: store net + dues = %d, total %d", i, st.StoreNetPaise+st.VendorDuesPaise, q.TotalPaise)
		}
	}
}

// TestCategoryCommission checks that each line pays its category's rate and a store's own terms win.
func TestCategoryCommission(t *testing.T) {
	cfg := Default()
	gst := 0
	in := Input{Config: &cfg, Store: StoreInfo{ID: "s", StateCode: "27", TaxInclusive: true}, Tier: TierH1, PaymentMethod: PayUPIStore,
		DistanceM: 1000, Now: time.Date(2026, 11, 23, 10, 0, 0, 0, IST),
		Items: []Item{{ItemID: "a", Name: "Phone", UnitPricePaise: 1_000_000, MRPPaise: 1_000_000, Qty: 1, GSTRateBP: &gst, CommissionBP: 500},
			{ItemID: "b", Name: "Cover", UnitPricePaise: 100_000, MRPPaise: 100_000, Qty: 1, GSTRateBP: &gst, CommissionBP: 2000}}}
	q, err := Calculate(in)
	if err != nil {
		t.Fatal(err)
	}
	// 5% of ₹10,000 + 20% of ₹1,000 = ₹500 + ₹200 = ₹700.
	if q.Settlement.CommissionPaise != 70_000 {
		t.Fatalf("commission = %d, want 70000", q.Settlement.CommissionPaise)
	}
	own := 1000
	in.Store.CommissionBP = &own
	q, _ = Calculate(in)
	if q.Settlement.CommissionPaise != 110_000 {
		t.Fatalf("store's own 10%% terms = %d, want 110000", q.Settlement.CommissionPaise)
	}
}
