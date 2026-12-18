package dispatch

import "testing"

func TestOverCashLimit(t *testing.T) {
	cases := []struct {
		held, cash, limit int64
		want              bool
	}{
		{0, 50000, 200000, false},
		{150000, 50000, 200000, false}, // exactly at the limit is still allowed
		{150001, 50000, 200000, true},
		{250000, 0, 200000, false}, // prepaid jobs are never blocked by cash
		{200000, 1, 200000, true},
	}
	for _, c := range cases {
		if got := OverCashLimit(c.held, c.cash, c.limit); got != c.want {
			t.Errorf("OverCashLimit(%d, %d, %d) = %v, want %v", c.held, c.cash, c.limit, got, c.want)
		}
	}
}
