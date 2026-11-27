package pricing

import (
	"errors"
	"testing"
)

// TestParcelQuote checks a typical parcel price worked out by hand.
func TestParcelQuote(t *testing.T) {
	cfg := Default()
	// 6.4 km, 3 kg, within 4 hours: base ₹49 + 5 started km × ₹10 + ₹20 weight = ₹119, no tier change.
	q, err := CalculateParcel(ParcelInput{Config: &cfg, Tier: TierH4, DistanceM: 6400, WeightG: 3000, PaymentMethod: "upi_platform", SameState: true})
	if err != nil {
		t.Fatal(err)
	}
	if q.ChargePaise != 11900 || q.DistancePaise != 5000 || q.WeightPaise != 2000 {
		t.Fatalf("charge %d distance %d weight %d", q.ChargePaise, q.DistancePaise, q.WeightPaise)
	}
	if q.GSTPaise != 2142 || q.TotalPaise != 14000 || q.RoundingPaise != -42 {
		t.Fatalf("gst %d total %d rounding %d", q.GSTPaise, q.TotalPaise, q.RoundingPaise)
	}
	if q.PilotPayoutPaise != 8330 || q.PlatformMarginPaise != 11900-42-8330 {
		t.Fatalf("pilot %d margin %d", q.PilotPayoutPaise, q.PlatformMarginPaise)
	}
	if q.Taxes[0].CGSTPaise+q.Taxes[0].SGSTPaise != q.GSTPaise {
		t.Fatal("CGST + SGST must equal the GST")
	}
}

// TestParcelSlotsAndLimits checks tier surcharges/discounts and the safety limits.
func TestParcelSlotsAndLimits(t *testing.T) {
	cfg := Default()
	in := ParcelInput{Config: &cfg, DistanceM: 1500, WeightG: 500}
	in.Tier = TierInstant
	fast, err := CalculateParcel(in)
	if err != nil {
		t.Fatal(err)
	}
	in.Tier = TierSameDay
	slow, err := CalculateParcel(in)
	if err != nil {
		t.Fatal(err)
	}
	if fast.ChargePaise != 5880 || slow.ChargePaise != 3920 {
		t.Fatalf("immediate %d / next day %d, want 5880 / 3920", fast.ChargePaise, slow.ChargePaise)
	}
	in.WeightG = 25000
	if _, err := CalculateParcel(in); !errors.Is(err, ErrParcelTooHeavy) {
		t.Fatalf("err = %v", err)
	}
	in.WeightG, in.DistanceM = 1000, 40000
	if _, err := CalculateParcel(in); !errors.Is(err, ErrParcelTooFar) {
		t.Fatalf("err = %v", err)
	}
	in.DistanceM, in.PaymentMethod = 1000, "upi_store"
	if _, err := CalculateParcel(in); !errors.Is(err, ErrPayMethod) {
		t.Fatalf("parcels must be paid to the platform, err = %v", err)
	}
	cfg.Parcel.Enabled = false
	in.PaymentMethod = "cash"
	if _, err := CalculateParcel(in); !errors.Is(err, ErrParcelOff) {
		t.Fatalf("err = %v", err)
	}
}
