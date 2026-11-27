package geo

import (
	"math"
	"testing"
)

// TestPolylineRoundTrip checks encoding against Google's documented example and back.
func TestPolylineRoundTrip(t *testing.T) {
	// Example from Google's "Encoded Polyline Algorithm Format" documentation.
	path := []LatLng{{38.5, -120.2}, {40.7, -120.95}, {43.252, -126.453}}
	enc := EncodePolyline(path)
	if enc != "_p~iF~ps|U_ulLnnqC_mqNvxq`@" {
		t.Fatalf("encoded = %q", enc)
	}
	dec, err := DecodePolyline(enc)
	if err != nil {
		t.Fatal(err)
	}
	for i := range path {
		if math.Abs(dec[i].Lat-path[i].Lat) > 1e-5 || math.Abs(dec[i].Lng-path[i].Lng) > 1e-5 {
			t.Fatalf("point %d = %v, want %v", i, dec[i], path[i])
		}
	}
}

// TestDecodeRejectsGarbage makes sure bad input from an app can never crash the server.
func TestDecodeRejectsGarbage(t *testing.T) {
	for _, s := range []string{"\x00\x01", "~~~~~~~~~~~~~~~", "_p~iF~ps|U_ulLnnqC_mqNvxq"} {
		if _, err := DecodePolyline(s); err == nil {
			t.Errorf("DecodePolyline(%q) should fail", s)
		}
	}
}

// TestProjectAlongPath checks distance-from-path and fraction-along-path on a straight road.
func TestProjectAlongPath(t *testing.T) {
	// A road heading east in Pune, about 5.5 km long.
	path := []LatLng{{18.5204, 73.8000}, {18.5204, 73.8250}, {18.5204, 73.8520}}
	pr := Project(LatLng{18.5249, 73.8260}, path) // ~500 m north of the road, ~half way
	if pr.DistanceM < 450 || pr.DistanceM > 550 {
		t.Fatalf("distance = %.0f m, want ~500", pr.DistanceM)
	}
	if pr.Fraction < 0.45 || pr.Fraction > 0.55 {
		t.Fatalf("fraction = %.2f, want ~0.5", pr.Fraction)
	}
	start := Project(LatLng{18.5204, 73.7990}, path)
	if start.Fraction != 0 {
		t.Fatalf("a point before the start should project to 0, got %.3f", start.Fraction)
	}
}

// TestSimplifyKeepsShape checks that simplification drops only redundant points.
func TestSimplifyKeepsShape(t *testing.T) {
	var path []LatLng
	for i := 0; i <= 100; i++ {
		path = append(path, LatLng{18.52, 73.80 + float64(i)*0.0005})
	}
	path = append(path, LatLng{18.53, 73.85}) // a real turn north
	s := Simplify(path, 10)
	if len(s) != 3 {
		t.Fatalf("simplified to %d points, want 3 (start, corner, end)", len(s))
	}
	if math.Abs(PathLengthM(s)-PathLengthM(path)) > 5 {
		t.Fatal("simplification changed the path length")
	}
}

// TestWKT checks the PostGIS text forms.
func TestWKT(t *testing.T) {
	if got := WKTPoint(LatLng{18.5, 73.8}); got != "SRID=4326;POINT(73.800000 18.500000)" {
		t.Fatalf("WKTPoint = %q", got)
	}
	if _, err := WKTLine([]LatLng{{18.5, 73.8}}); err == nil {
		t.Fatal("a one-point line should be rejected")
	}
}
