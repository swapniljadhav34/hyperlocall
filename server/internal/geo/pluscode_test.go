package geo

import "testing"

// TestPlusCodeMatchesSpecification checks examples from the Open Location Code test data.
func TestPlusCodeMatchesSpecification(t *testing.T) {
	cases := []struct {
		lat, lng float64
		length   int
		want     string
	}{
		{20.3700625, 2.7821875, 10, "7FG49QCJ+2V"},
		{20.3701125, 2.782234375, 11, "7FG49QCJ+2VX"},
		{47.0000625, 8.0000625, 10, "8FVC2222+22"},
		{-41.2730625, 174.7859375, 10, "4VCPPQGP+Q9"},
	}
	for _, c := range cases {
		got, err := PlusCode(LatLng{Lat: c.lat, Lng: c.lng}, c.length)
		if err != nil || got != c.want {
			t.Errorf("PlusCode(%v,%v,%d) = %q, %v; want %q", c.lat, c.lng, c.length, got, err, c.want)
		}
	}
	if _, err := PlusCode(LatLng{Lat: 18.5, Lng: 73.8}, 8); err == nil {
		t.Error("accepted length 8")
	}
	// Edge cases must not panic and must give a well-formed code.
	for _, p := range []LatLng{{90, 180}, {-90, -180}, {0, 540}} {
		if got, err := PlusCode(p, 10); err != nil || len(got) != 11 || got[8] != '+' {
			t.Errorf("edge %v: %q %v", p, got, err)
		}
	}
}
