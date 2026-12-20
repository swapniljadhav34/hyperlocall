package studio

import (
	"context"
	"testing"
	"time"
)

func TestBlockWhen(t *testing.T) {
	ok := map[string]any{"show_from": "2030-01-01T09:00:00+05:30", "show_until": "2030-01-02T09:00:00+05:30", "show_hours": []any{float64(18), float64(2)},
		"show_to": "returning", "hide_empty": true}
	if err := checkWhen("b", ok); err != nil {
		t.Fatalf("good When refused: %v", err)
	}
	for name, p := range map[string]map[string]any{
		"bad time":     {"show_from": "tomorrow"},
		"ends first":   {"show_from": "2030-01-02T09:00:00Z", "show_until": "2030-01-01T09:00:00Z"},
		"bad hours":    {"show_hours": []any{float64(5)}},
		"hour 25":      {"show_hours": []any{float64(1), float64(25)}},
		"bad audience": {"show_to": "vip"},
		"bad hide":     {"hide_empty": "yes"},
	} {
		if checkWhen("b", p) == nil {
			t.Errorf("%s: accepted", name)
		}
	}

	s := &Service{}
	yes, no := true, false
	buyer := &viewer{buyer: &yes}
	newcomer := &viewer{buyer: &no}
	at := func(s string) time.Time { tm, _ := time.Parse(time.RFC3339, s); return tm }
	ctx := context.Background()
	cases := []struct {
		name string
		p    map[string]any
		v    *viewer
		now  string
		want bool
	}{
		{"before window", map[string]any{"show_from": "2030-01-01T09:00:00+05:30"}, buyer, "2030-01-01T08:00:00+05:30", false},
		{"inside window", map[string]any{"show_from": "2030-01-01T09:00:00+05:30", "show_until": "2030-01-01T10:00:00+05:30"}, buyer, "2030-01-01T09:30:00+05:30", true},
		{"after window", map[string]any{"show_until": "2030-01-01T10:00:00+05:30"}, buyer, "2030-01-01T10:00:00+05:30", false},
		{"evening hours", map[string]any{"show_hours": []any{float64(18), float64(23)}}, buyer, "2030-01-01T19:00:00+05:30", true},
		{"outside hours", map[string]any{"show_hours": []any{float64(18), float64(23)}}, buyer, "2030-01-01T09:00:00+05:30", false},
		{"past midnight", map[string]any{"show_hours": []any{float64(22), float64(2)}}, buyer, "2030-01-01T01:00:00+05:30", true},
		{"new only, buyer", map[string]any{"show_to": "new"}, buyer, "2030-01-01T01:00:00+05:30", false},
		{"new only, newcomer", map[string]any{"show_to": "new"}, newcomer, "2030-01-01T01:00:00+05:30", true},
		{"returning, newcomer", map[string]any{"show_to": "returning"}, newcomer, "2030-01-01T01:00:00+05:30", false},
		{"preview sees all", map[string]any{"show_until": "2000-01-01T00:00:00Z", "show_to": "returning"}, &viewer{preview: true, buyer: &no}, "2030-01-01T01:00:00+05:30", true},
	}
	for _, c := range cases {
		if got := s.showNow(ctx, c.v, c.p, at(c.now)); got != c.want {
			t.Errorf("%s: showNow = %v", c.name, got)
		}
	}
	if !(Hydration{Parts: map[string]Hydration{"r.0": {}}}).empty() {
		t.Error("empty parts are empty")
	}
	if (Hydration{Parts: map[string]Hydration{"r.0": {Brands: []BrandData{{}}}}}).empty() {
		t.Error("a part with items is not empty")
	}
}
