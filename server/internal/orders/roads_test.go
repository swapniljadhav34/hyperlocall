package orders

import (
	"context"
	"testing"

	"hyperlocall/internal/geo"
)

type fakeRoads struct {
	meters int
	ok     bool
	calls  int
}

func (f *fakeRoads) RoadDistanceM(context.Context, geo.LatLng, geo.LatLng) (int, bool) {
	f.calls++
	return f.meters, f.ok
}

func TestDeliveryDistance(t *testing.T) {
	ctx := context.Background()
	store, door := geo.LatLng{Lat: 18.5204, Lng: 73.8567}, geo.LatLng{Lat: 18.5679, Lng: 73.9143}

	// No road engine: the straight line × 1.3.
	s := &Service{}
	if got := s.deliveryDistanceM(ctx, "st1", store, door, 8000); got != 10400 {
		t.Fatalf("without OSRM got %d, want 10400", got)
	}

	// OSRM answers: its road distance is used, and remembered for the same shop and door, so the
	// order placed after the quote is priced on the same distance.
	roads := &fakeRoads{meters: 9687, ok: true}
	s = &Service{Roads: roads}
	if got := s.deliveryDistanceM(ctx, "st1", store, door, 8047); got != 9687 {
		t.Fatalf("with OSRM got %d, want 9687", got)
	}
	roads.meters = 1 // a later answer would differ; the remembered one is used
	if got := s.deliveryDistanceM(ctx, "st1", store, door, 8047); got != 9687 || roads.calls != 1 {
		t.Fatalf("second quote got %d after %d calls, want 9687 from memory", got, roads.calls)
	}
	// A door ~5 m away rounds to the same key; another shop asks again.
	if got := s.deliveryDistanceM(ctx, "st1", store, geo.LatLng{Lat: 18.56792, Lng: 73.91432}, 8047); got != 9687 {
		t.Fatalf("a door 5 m away got %d", got)
	}
	if got := s.deliveryDistanceM(ctx, "st2", store, door, 8047); got != 8047 || roads.calls != 2 {
		t.Fatalf("another shop got %d after %d calls (the road is never shorter than the straight line)", got, roads.calls)
	}

	// OSRM down: the estimate is used and not remembered, so the next quote tries OSRM again.
	down := &fakeRoads{ok: false}
	s = &Service{Roads: down}
	if got := s.deliveryDistanceM(ctx, "st1", store, door, 1000); got != 1300 {
		t.Fatalf("OSRM down got %d, want 1300", got)
	}
	down.ok, down.meters = true, 1500
	if got := s.deliveryDistanceM(ctx, "st1", store, door, 1000); got != 1500 {
		t.Fatalf("OSRM back got %d, want 1500", got)
	}
}
