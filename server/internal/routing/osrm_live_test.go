package routing

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"hyperlocall/internal/geo"
)

// TestOSRMLive checks a real OSRM built by deploy/osrm/prepare.sh (it is skipped without one):
//
//	HL_TEST_OSRM_URL=http://127.0.0.1:55000 go test ./internal/routing -run TestOSRMLive -v
//
// The points are in Pune (the launch area is Maharashtra); with a network built for another city,
// set HL_TEST_OSRM_FROM and HL_TEST_OSRM_TO as "lat,lng".
func TestOSRMLive(t *testing.T) {
	base := os.Getenv("HL_TEST_OSRM_URL")
	if base == "" {
		t.Skip("HL_TEST_OSRM_URL is not set")
	}
	from, to := geo.LatLng{Lat: 18.5204, Lng: 73.8567}, geo.LatLng{Lat: 18.5679, Lng: 73.9143}
	if v := os.Getenv("HL_TEST_OSRM_FROM"); v != "" {
		from = mustPoint(t, v)
	}
	if v := os.Getenv("HL_TEST_OSRM_TO"); v != "" {
		to = mustPoint(t, v)
	}
	c := &Client{URL: base, HTTP: &http.Client{Timeout: 5 * time.Second}}
	ctx := context.Background()

	leg := c.Route(ctx, from, to, "bike")
	if leg.Estimated {
		t.Fatalf("the route fell back to the straight-line estimate: OSRM at %s did not answer", base)
	}
	straight := int(geo.DistanceM(from, to))
	if leg.DistanceM < straight || leg.DistanceM > straight*3 {
		t.Fatalf("road distance %d m is not plausible for %d m in a straight line", leg.DistanceM, straight)
	}
	if leg.DurationS <= 0 || leg.Polyline == "" {
		t.Fatalf("route without a time or a road shape: %+v", leg)
	}
	t.Logf("road %d m (straight %d m), %d s by motorbike", leg.DistanceM, straight, leg.DurationS)

	// A point far outside the built map gets no route (the estimate), not a road snapped to
	// somewhere else on the map. Indore is outside Maharashtra.
	if leg := c.Route(ctx, from, geo.LatLng{Lat: 22.7196, Lng: 75.8577}, "bike"); !leg.Estimated {
		t.Fatalf("a point off the map was routed (%d m): it must fall back to the estimate", leg.DistanceM)
	}

	durations, distances, estimated := c.Table(ctx, []geo.LatLng{from, to}, "bike")
	if estimated || len(durations) != 2 || len(distances) != 2 || durations[0][1] <= 0 {
		t.Fatalf("distance table fell back or is empty: estimated=%v durations=%v", estimated, durations)
	}
}

func mustPoint(t *testing.T, v string) geo.LatLng {
	t.Helper()
	var p geo.LatLng
	if _, err := fmt.Sscanf(strings.ReplaceAll(v, " ", ""), "%f,%f", &p.Lat, &p.Lng); err != nil {
		t.Fatalf("%q is not lat,lng", v)
	}
	return p
}
