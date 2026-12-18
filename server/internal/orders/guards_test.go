package orders

import (
	"errors"
	"testing"

	"hyperlocall/internal/httpx"
	"hyperlocall/internal/pricing"
)

func code(err error) string {
	var e *httpx.Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

func TestNormalizeBags(t *testing.T) {
	got, err := NormalizeBags([]string{" bag-000002 ", "BAG-000001"}, true)
	if err != nil || len(got) != 2 || got[0] != "BAG-000001" || got[1] != "BAG-000002" {
		t.Fatalf("got %v, %v", got, err)
	}
	for name, in := range map[string][]string{
		"short":     {"AB1"},
		"symbols":   {"BAG_0001!"},
		"duplicate": {"BAG-000001", "bag-000001"},
	} {
		if _, err := NormalizeBags(in, true); code(err) != "bad_bags" {
			t.Errorf("%s: %v", name, err)
		}
	}
	many := make([]string, MaxBags+1)
	for i := range many {
		many[i] = "BAG-" + string(rune('A'+i)) + "00000"
	}
	if _, err := NormalizeBags(many, true); code(err) != "bad_bags" {
		t.Errorf("21 bags: %v", err)
	}
	if _, err := NormalizeBags(nil, true); code(err) != "bags_needed" {
		t.Errorf("no bags: %v", err)
	}
	if got, err := NormalizeBags(nil, false); err != nil || len(got) != 0 {
		t.Errorf("no bags, not needed: %v %v", got, err)
	}
}

func TestCompareBags(t *testing.T) {
	want := []string{"BAG-000001", "BAG-000002", "BAG-000003"}
	if s := CompareBags(want, []string{"BAG-000003", "BAG-000001", "BAG-000002"}); !s.Complete() {
		t.Errorf("full scan: %+v", s)
	}
	s := CompareBags(want, []string{"BAG-000001"})
	if s.Complete() || s.Missing != 2 || s.Expected != 3 || s.Scanned != 1 {
		t.Errorf("partial: %+v", s)
	}
	s = CompareBags(want, []string{"BAG-000001", "BAG-000002", "BAG-000003", "BAG-999999"})
	if s.Complete() || len(s.Unknown) != 1 {
		t.Errorf("extra bag: %+v", s)
	}
}

func TestWeightDelta(t *testing.T) {
	cases := []struct {
		line         int64
		ordered, got int
		want         int64
	}{
		{10000, 1000, 900, 1000}, // 10% lighter, 10% back
		{10000, 1000, 1000, 0},   // exact
		{10000, 1000, 1100, 0},   // heavier: never charged more
		{9999, 1000, 333, 6670},  // rounds in the customer's favour
		{10000, 0, 500, 0},       // not a weighed line
		{10000, 1000, 0, 0},      // no weight recorded
	}
	for _, c := range cases {
		if got := WeightDelta(c.line, c.ordered, c.got); got != c.want {
			t.Errorf("WeightDelta(%d, %d, %d) = %d, want %d", c.line, c.ordered, c.got, got, c.want)
		}
		if d := WeightDelta(c.line, c.ordered, c.got); d < 0 || d > c.line {
			t.Errorf("delta %d out of range", d)
		}
	}
}

func TestLeaveAtDoorAllowed(t *testing.T) {
	ok := DoorFacts{TotalPaise: 50000, PaymentMethod: pricing.PayRazorpay}
	if why := LeaveAtDoorAllowed(ok, 100000); why != "" {
		t.Errorf("prepaid small order refused: %s", why)
	}
	refuse := map[string]DoorFacts{
		"cash":       {TotalPaise: 50000, PaymentMethod: pricing.PayCash},
		"high total": {TotalPaise: 100000, PaymentMethod: pricing.PayRazorpay},
		"pro only":   {TotalPaise: 50000, PaymentMethod: pricing.PayRazorpay, ProOnly: true},
		"rx":         {TotalPaise: 50000, PaymentMethod: pricing.PayUPIStore, Prescription: true},
		"pickup":     {TotalPaise: 50000, PaymentMethod: pricing.PayRazorpay, Pickup: true},
	}
	for name, f := range refuse {
		if LeaveAtDoorAllowed(f, 100000) == "" {
			t.Errorf("%s allowed", name)
		}
	}
}

func TestPaymentConfirmed(t *testing.T) {
	cases := []struct {
		method, status string
		ok             bool
	}{
		{pricing.PayUPIStore, "pending", false},
		{pricing.PayUPIStore, "failed", false},
		{pricing.PayUPIStore, "paid", true},
		{pricing.PayUPIStore, "refund_due", true},
		{pricing.PayRazorpay, "pending", false},
		{pricing.PayRazorpay, "paid", true},
		{pricing.PayCash, "collect_on_delivery", true},
		{pricing.PayUPIAtDoor, "collect_on_delivery", true},
	}
	for _, c := range cases {
		err := paymentConfirmed(&Order{PaymentMethod: c.method, PaymentStatus: c.status})
		if (err == nil) != c.ok {
			t.Errorf("%s/%s: err = %v, want ok=%v", c.method, c.status, err, c.ok)
		}
	}
}
