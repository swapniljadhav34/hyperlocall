package delivery

import (
	"testing"

	"hyperlocall/internal/geo"
)

func TestWithinRadius(t *testing.T) {
	store := geo.LatLng{Lat: 18.5204, Lng: 73.8567}
	// About 55 m north and about 150 m north.
	near := geo.LatLng{Lat: 18.5209, Lng: 73.8567}
	far := geo.LatLng{Lat: 18.5218, Lng: 73.8567}
	if ok, d := WithinRadius(store, near, 100); !ok || d < 40 || d > 70 {
		t.Errorf("near: ok=%v d=%d", ok, d)
	}
	if ok, d := WithinRadius(store, far, 100); ok || d < 140 || d > 170 {
		t.Errorf("far: ok=%v d=%d", ok, d)
	}
	if ok, _ := WithinRadius(store, store, 100); !ok {
		t.Error("same point refused")
	}
}
