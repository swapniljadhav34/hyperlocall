package tax

import (
	"context"
	"testing"

	"hyperlocall/internal/testdb"
)

// TestRateFor covers longest-prefix matching and the price step for clothes.
func TestRateFor(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	cases := []struct {
		hsn   string
		price int64
		want  int
	}{
		{"61091000", 99900, 500}, {"61091000", 250000, 500}, {"61091000", 250001, 1800}, {"64029990", 300000, 1800}, {"85171300", 1500000, 1800},
	}
	for _, c := range cases {
		got, err := RateFor(ctx, pool, c.hsn, c.price)
		if err != nil || got == nil || *got != c.want {
			t.Errorf("RateFor(%s, %d) = %v, %v; want %d", c.hsn, c.price, got, err, c.want)
		}
	}
	if got, _ := RateFor(ctx, pool, "99999999", 100); got != nil {
		t.Error("an unknown HSN got a rate")
	}
}
