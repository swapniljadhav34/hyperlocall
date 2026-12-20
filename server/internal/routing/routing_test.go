package routing

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"hyperlocall/internal/geo"
)

// fakeOSRM answers like OSRM: a route for normal points, 400 NoSegment for points marked far
// (longitude 80.5), and 500 while broken is set.
func fakeOSRM(t *testing.T, broken *atomic.Bool, hits *atomic.Int32) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if !strings.Contains(r.URL.RawQuery, "radiuses=1000;1000") {
			t.Errorf("OSRM asked without the snap radius: %s", r.URL.RawQuery)
		}
		if broken.Load() {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		if strings.Contains(r.URL.Path, "80.500000,") { // OSRM takes longitude first
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"code":"NoSegment","message":"Could not find a matching segment for coordinate 1"}`))
			return
		}
		_, _ = w.Write([]byte(`{"code":"Ok","routes":[{"distance":9687.1,"duration":869.4,"geometry":"_p~iF~ps|U_ulLnnqC"}]}`))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestRouteNoRoadAndPause(t *testing.T) {
	var broken atomic.Bool
	var hits atomic.Int32
	srv := fakeOSRM(t, &broken, &hits)
	c := &Client{URL: srv.URL}
	ctx := context.Background()
	pune, door := geo.LatLng{Lat: 18.5204, Lng: 73.8567}, geo.LatLng{Lat: 18.5679, Lng: 73.9143}
	far := geo.LatLng{Lat: 21.0, Lng: 80.5}

	if leg := c.Route(ctx, pune, door, "bike"); leg.Estimated || leg.DistanceM != 9687 {
		t.Fatalf("normal route: %+v", leg)
	}
	if d, ok := c.RoadDistanceM(ctx, pune, door); !ok || d != 9687 {
		t.Fatalf("RoadDistanceM = %d, %v", d, ok)
	}

	// Points with no road nearby get the estimate, and many of them do not pause OSRM.
	for i := 0; i < 5; i++ {
		if leg := c.Route(ctx, pune, far, "bike"); !leg.Estimated {
			t.Fatalf("a point off the map must fall back to the estimate: %+v", leg)
		}
	}
	if _, ok := c.RoadDistanceM(ctx, pune, far); ok {
		t.Fatal("RoadDistanceM must say not ok for a point off the map")
	}
	before := hits.Load()
	if leg := c.Route(ctx, pune, door, "bike"); leg.Estimated || hits.Load() != before+1 {
		t.Fatalf("OSRM was paused by no-road answers: %+v", leg)
	}

	// Real failures still pause it: after three, OSRM is not asked for a while.
	broken.Store(true)
	for i := 0; i < 3; i++ {
		c.Route(ctx, pune, door, "bike")
	}
	before = hits.Load()
	if leg := c.Route(ctx, pune, door, "bike"); !leg.Estimated || hits.Load() != before {
		t.Fatalf("a broken OSRM should be paused (asked again: %v)", hits.Load() != before)
	}
}

func TestNotSetUp(t *testing.T) {
	c := &Client{}
	if c.Ready() {
		t.Fatal("no address: not ready")
	}
	if _, ok := c.RoadDistanceM(context.Background(), geo.LatLng{Lat: 18.5, Lng: 73.8}, geo.LatLng{Lat: 18.6, Lng: 73.9}); ok {
		t.Fatal("no OSRM: RoadDistanceM must not be ok")
	}
}
