package pilots

import (
	"testing"

	"hyperlocall/internal/pricing"
)

func ptr[T any](v T) *T { return &v }

func TestValidatePayTerms(t *testing.T) {
	cases := []struct {
		name    string
		terms   pricing.PilotTerms
		set, ok bool
	}{
		{"nothing set clears the terms", pricing.PilotTerms{}, false, true},
		{"base pay only", pricing.PilotTerms{BasePaise: ptr[int64](4000)}, true, true},
		{"zero is allowed", pricing.PilotTerms{RouteBonusPaise: ptr[int64](0)}, true, true},
		{"negative pay", pricing.PilotTerms{PerKmPaise: ptr[int64](-1)}, false, false},
		{"over ₹10,000", pricing.PilotTerms{BasePaise: ptr[int64](maxTermPaise + 1)}, false, false},
		{"distance over 100 km", pricing.PilotTerms{FreeDistanceM: ptr(maxFreeM + 1)}, false, false},
		{"distance only", pricing.PilotTerms{FreeDistanceM: ptr(5000)}, true, true},
	}
	for _, c := range cases {
		set, err := validatePayTerms(c.terms)
		if (err == nil) != c.ok || set != c.set {
			t.Errorf("%s: set=%v err=%v, want set=%v ok=%v", c.name, set, err, c.set, c.ok)
		}
	}
}

// A pilot's own terms replace only the fields they set; the rest stay the vehicle's pay.
func TestPilotPayUsesOwnTerms(t *testing.T) {
	cfg := pricing.Default()
	in := pricing.PayInput{DistanceM: 5000}
	plain := pricing.PilotPay(&cfg, "bike", nil, in)
	own := pricing.PilotPay(&cfg, "bike", &pricing.PilotTerms{BasePaise: ptr[int64](5000)}, in)
	if own-plain != 5000-cfg.PilotPay.Vehicles["bike"].BasePaise {
		t.Fatalf("own base pay not applied: plain %d, own %d", plain, own)
	}
}
