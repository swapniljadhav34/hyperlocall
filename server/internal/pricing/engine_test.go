package pricing

import (
	"errors"
	"math/rand/v2"
	"testing"
	"time"
)

// ptr returns a pointer to v (handy for optional fields in tests).
func ptr[T any](v T) *T { return &v }

// baseInput is a typical grocery cart at a tax-inclusive store: milk (GST exempt) and atta (5%).
func baseInput(cfg *Config) Input {
	return Input{
		Config: cfg, ConfigVersion: 1,
		Store: StoreInfo{ID: "s1", CityID: "1", StateCode: "27", TaxInclusive: true},
		Items: []Item{
			{ItemID: "milk", Name: "Milk 1 L", UnitPricePaise: 6800, MRPPaise: 7000, Qty: 2, GSTRateBP: ptr(0)},
			{ItemID: "atta", Name: "Atta 5 kg", UnitPricePaise: 26000, MRPPaise: 29500, Qty: 1, GSTRateBP: ptr(500)},
		},
		Tier: TierH1, PaymentMethod: PayUPIStore, DistanceM: 2500,
		Now: time.Date(2026, 11, 23, 10, 0, 0, 0, IST),
	}
}

// TestCalculateGroceryBill checks every number of a realistic bill against values worked out by hand.
func TestCalculateGroceryBill(t *testing.T) {
	cfg := Default()
	q, err := Calculate(baseInput(&cfg))
	if err != nil {
		t.Fatal(err)
	}
	check := func(name string, got, want int64) {
		t.Helper()
		if got != want {
			t.Errorf("%s = %d, want %d", name, got, want)
		}
	}
	check("item total", q.ItemTotalPaise, 39600)
	check("mrp total", q.MRPTotalPaise, 43500)
	check("tax added", q.TaxPaise, 522) // 18% of ₹29 fees; goods GST is inside the prices
	check("rounding", q.RoundingPaise, -22)
	check("total", q.TotalPaise, 43000)
	check("savings", q.SavingsPaise, 3900)
	if len(q.Fees) != 2 || q.Fees[0].AmountPaise != 2500 || q.Fees[1].AmountPaise != 400 {
		t.Fatalf("fees = %+v, want delivery ₹25 and platform ₹4", q.Fees)
	}

	s := q.Settlement
	check("goods taxable", s.GoodsTaxablePaise, 38362)
	check("goods GST", s.GoodsGSTPaise, 1238)
	check("commission", s.CommissionPaise, 4603)
	check("commission GST", s.CommissionGSTPaise, 829)
	check("TDS", s.TDSPaise, 40)
	check("vendor dues", s.VendorDuesPaise, 8894)
	check("store net", s.StoreNetPaise, 34106)
	check("GST payable", s.GSTPayablePaise, 1351)
	check("pilot payout", s.PilotPayoutPaise, 3000)
	check("margin", s.PlatformMarginPaise, 4503)
}

// TestSettlementAlwaysBalances runs many random carts and checks the money identities that the
// ledger depends on. If any of these ever fails, someone could lose or invent money.
func TestSettlementAlwaysBalances(t *testing.T) {
	cfg := Default()
	rng := rand.New(rand.NewPCG(1, 2))
	tiers := AllTiers
	methods := []string{PayUPIStore, PayUPIAtDoor, PayCash}
	for i := 0; i < 3000; i++ {
		in := baseInput(&cfg)
		in.Store.TaxInclusive = rng.IntN(2) == 0
		in.Tier = tiers[rng.IntN(len(tiers))]
		in.PaymentMethod = methods[rng.IntN(len(methods))]
		in.DistanceM = rng.IntN(9000)
		in.TipPaise = int64(rng.IntN(5000))
		in.RainMode = rng.IntN(4) == 0
		in.SurgeActive = rng.IntN(4) == 0
		in.Items = nil
		for n := 1 + rng.IntN(6); n > 0; n-- {
			rates := []int{0, 500, 1200, 1800, 2800}
			price := int64(1000 + rng.IntN(40000))
			in.Items = append(in.Items, Item{ItemID: "x", Name: "x", UnitPricePaise: price, MRPPaise: price + int64(rng.IntN(3000)),
				Qty: 1 + rng.IntN(5), GSTRateBP: ptr(rates[rng.IntN(len(rates))])})
		}
		if rng.IntN(3) == 0 {
			in.Coupon = &Coupon{Code: "SAVE", Kind: "percent", ValueBP: 1000, MaxDiscountPaise: 10000, PlatformShareBP: rng.IntN(10001)}
		}
		q, err := Calculate(in)
		if errors.Is(err, ErrCashLimit) || errors.Is(err, ErrBelowMinimum) || errors.Is(err, ErrAboveMaximum) {
			continue
		}
		if err != nil {
			t.Fatalf("case %d: %v", i, err)
		}
		s := q.Settlement
		if s.StoreNetPaise+s.VendorDuesPaise != q.TotalPaise {
			t.Fatalf("case %d: store net %d + dues %d != total %d", i, s.StoreNetPaise, s.VendorDuesPaise, q.TotalPaise)
		}
		wantMargin := s.CommissionPaise + s.FixedFeePaise + s.FeesPaise - s.PlatformDiscountPaise - s.PilotPayoutPaise
		if s.PlatformMarginPaise != wantMargin {
			t.Fatalf("case %d: margin %d, want %d", i, s.PlatformMarginPaise, wantMargin)
		}
		if q.TotalPaise%100 != 0 {
			t.Fatalf("case %d: total %d not rounded to a rupee", i, q.TotalPaise)
		}
	}
}

// TestFreeDeliveryAboveCart checks the waiver is shown as "₹9 → FREE" and counted as a saving.
func TestFreeDeliveryAboveCart(t *testing.T) {
	cfg := Default()
	in := baseInput(&cfg)
	in.Tier = TierH4
	q, err := Calculate(in)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, f := range q.Fees {
		if f.Type == FeeDelivery {
			found = true
			if f.AmountPaise != 0 || f.OriginalPaise != 900 || f.WaivedReason != "free_above_cart" {
				t.Fatalf("delivery fee line = %+v", f)
			}
		}
	}
	if !found {
		t.Fatal("waived delivery fee should still be listed")
	}
	if q.SavingsPaise != 3900+900 {
		t.Fatalf("savings = %d, want MRP savings + waived fee", q.SavingsPaise)
	}
}

// TestPlatformFundedCouponLowersDues checks that a platform-paid discount is credited to the store.
func TestPlatformFundedCouponLowersDues(t *testing.T) {
	cfg := Default()
	in := baseInput(&cfg)
	plain, err := Calculate(in)
	if err != nil {
		t.Fatal(err)
	}
	in.Coupon = &Coupon{Code: "WELCOME", Kind: "flat", ValuePaise: 5000, PlatformShareBP: 10000}
	with, err := Calculate(in)
	if err != nil {
		t.Fatal(err)
	}
	if with.DiscountPaise != 5000 {
		t.Fatalf("discount = %d", with.DiscountPaise)
	}
	if with.Settlement.PlatformDiscountPaise <= 0 {
		t.Fatal("platform should fund the discount")
	}
	if with.Settlement.StoreNetPaise+with.Settlement.VendorDuesPaise != with.TotalPaise {
		t.Fatal("settlement does not balance")
	}
	// The store is made whole: its net (goods it sold) barely moves although the customer paid less.
	diff := plain.Settlement.StoreNetPaise - with.Settlement.StoreNetPaise
	if diff < -200 || diff > 1200 {
		t.Fatalf("store net moved by %d paise for a platform-funded coupon", diff)
	}
}

// TestCommissionPrecedence checks the order store tier rate > store rate > platform tier > default.
func TestCommissionPrecedence(t *testing.T) {
	cfg := Default()
	st := StoreInfo{}
	if got := CommissionRate(&cfg, st, TierSameDay); got != 1200 {
		t.Fatalf("default = %d", got)
	}
	if got := CommissionRate(&cfg, st, TierInstant); got != 1500 {
		t.Fatalf("platform tier = %d", got)
	}
	st.CommissionBP = ptr(900)
	if got := CommissionRate(&cfg, st, TierInstant); got != 900 {
		t.Fatalf("store rate = %d", got)
	}
	st.TierCommissionBP = map[string]int{TierInstant: 1100}
	if got := CommissionRate(&cfg, st, TierInstant); got != 1100 {
		t.Fatalf("store tier rate = %d", got)
	}
}

// TestCashLimitAndUnknownMethod checks payment guards.
func TestCashLimitAndUnknownMethod(t *testing.T) {
	cfg := Default()
	in := baseInput(&cfg)
	in.PaymentMethod = PayCash
	in.Items = []Item{{ItemID: "tv", Name: "Big order", UnitPricePaise: 250000, MRPPaise: 250000, Qty: 1}}
	if _, err := Calculate(in); !errors.Is(err, ErrCashLimit) {
		t.Fatalf("err = %v, want cash limit", err)
	}
	in.PaymentMethod = "card"
	if _, err := Calculate(in); !errors.Is(err, ErrPayMethod) {
		t.Fatalf("err = %v, want unknown method", err)
	}
	in.PaymentMethod = PayUPIStore
	in.Tier = "yesterday"
	if _, err := Calculate(in); !errors.Is(err, ErrTier) {
		t.Fatalf("err = %v, want tier error", err)
	}
}

// TestPilotPay checks vehicle defaults, personal terms, stacking and the route bonus.
func TestPilotPay(t *testing.T) {
	cfg := Default()
	if got := PilotPay(&cfg, "bicycle", nil, PayInput{DistanceM: 3000}); got != 3400 {
		t.Fatalf("bicycle 3 km = %d, want 3400", got)
	}
	if got := PilotPay(&cfg, "bike", nil, PayInput{DistanceM: 5000, RouteTrip: true}); got != 4900 {
		t.Fatalf("bike route 5 km = %d, want 4900", got)
	}
	if got := PilotPay(&cfg, "bike", nil, PayInput{DistanceM: 5000, ExtraStop: true}); got != 1200 {
		t.Fatalf("stacked stop = %d, want 1200", got)
	}
	terms := &PilotTerms{BasePaise: ptr(int64(4000))}
	if got := PilotPay(&cfg, "bike", terms, PayInput{DistanceM: 1000, Rain: true}); got != 6000 {
		t.Fatalf("personal base + rain = %d, want 6000", got)
	}
}

// TestWindow checks the delivery promise for each tier.
func TestWindow(t *testing.T) {
	cfg := Default()
	now := time.Date(2026, 11, 23, 10, 0, 0, 0, IST)
	_, by, err := Window(&cfg, TierInstant, now, 8, 10)
	if err != nil || by.Sub(now) != 23*time.Minute {
		t.Fatalf("immediate by %v err %v, want +23m", by.Sub(now), err)
	}
	after, by, _ := Window(&cfg, TierH4, now, 8, 10)
	if after.Sub(now) != 30*time.Minute || by.Sub(now) != 4*time.Hour {
		t.Fatalf("h4 window %v–%v", after.Sub(now), by.Sub(now))
	}
	after, by, err = Window(&cfg, TierSameDay, now, 8, 10)
	if err != nil || !after.Equal(now) || !by.Equal(time.Date(2026, 11, 23, 21, 0, 0, 0, IST)) {
		t.Fatalf("same-day window %v–%v %v", after, by, err)
	}
	// After the cut-off the same-day tier cannot be met, so it is hidden (an error here).
	late := time.Date(2026, 11, 23, 17, 30, 0, 0, IST)
	if _, _, err := Window(&cfg, TierSameDay, late, 8, 10); err != ErrTier {
		t.Fatalf("same day offered after the cut-off: %v", err)
	}
	// Scheduled slots are checked separately.
	if _, _, err := Window(&cfg, TierScheduled, now, 8, 10); err != ErrTier {
		t.Fatal("Window must not answer for scheduled slots")
	}
	if ScheduledWindow(&cfg, now, now.Add(2*time.Hour), now.Add(3*time.Hour)) != nil {
		t.Fatal("a fine scheduled slot was refused")
	}
	if ScheduledWindow(&cfg, now, now.Add(10*time.Minute), now.Add(time.Hour)) == nil ||
		ScheduledWindow(&cfg, now, now.Add(8*24*time.Hour), now.Add(8*24*time.Hour+time.Hour)) == nil {
		t.Fatal("a scheduled slot too soon or too far was accepted")
	}
}

// TestAllocateNeverLosesPaise checks the discount split always adds up exactly.
func TestAllocateNeverLosesPaise(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 9))
	for i := 0; i < 2000; i++ {
		total := int64(rng.IntN(100000))
		w := make([]int64, 1+rng.IntN(6))
		for j := range w {
			w[j] = int64(1 + rng.IntN(50000))
		}
		var sum int64
		for _, p := range allocate(total, w) {
			sum += p
		}
		if sum != total {
			t.Fatalf("allocate(%d, %v) sums to %d", total, w, sum)
		}
	}
}

// TestDefaultConfigIsValid makes sure a fresh install starts with a publishable configuration.
func TestDefaultConfigIsValid(t *testing.T) {
	cfg := Default()
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	cfg.Commission.TierBP["someday"] = 100
	if cfg.Validate() == nil {
		t.Fatal("unknown tier in commission should be rejected")
	}
}
