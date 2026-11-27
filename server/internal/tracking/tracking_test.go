package tracking

import (
	"context"
	"testing"
	"time"
)

// TestMemoryNearStaleAndTrail checks the nearest search (nearest first, within the radius, fresh
// locations only) and the order trail.
func TestMemoryNearStaleAndTrail(t *testing.T) {
	ctx := context.Background()
	m := NewMemory()
	now := time.Now()
	_ = m.Update(ctx, Location{PilotID: "near", Lat: 18.5201, Lng: 73.8501, At: now})
	_ = m.Update(ctx, Location{PilotID: "mid", Lat: 18.5300, Lng: 73.8500, At: now})
	_ = m.Update(ctx, Location{PilotID: "far", Lat: 18.6500, Lng: 73.8500, At: now})
	_ = m.Update(ctx, Location{PilotID: "stale", Lat: 18.5200, Lng: 73.8500, At: now.Add(-10 * time.Minute)})

	got, err := m.Near(ctx, 18.52, 73.85, 3000, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].PilotID != "near" || got[1].PilotID != "mid" {
		t.Fatalf("near = %+v", got)
	}
	if loc, _ := m.Get(ctx, "stale"); loc != nil {
		t.Fatal("a stale location was returned")
	}
	_ = m.Remove(ctx, "near")
	if loc, _ := m.Get(ctx, "near"); loc != nil {
		t.Fatal("a removed pilot is still tracked")
	}

	for i := range 3 {
		_ = m.AppendTrail(ctx, "order-1", Location{PilotID: "mid", Lat: 18.52 + float64(i)*0.001, Lng: 73.85, At: now})
	}
	trail, _ := m.Trail(ctx, "order-1")
	if len(trail) != 3 || trail[0].Lat != 18.52 {
		t.Fatalf("trail = %+v", trail)
	}
	_ = m.DropTrail(ctx, "order-1")
	if trail, _ := m.Trail(ctx, "order-1"); len(trail) != 0 {
		t.Fatal("the trail was not deleted")
	}
}

// TestHaversine checks the distance formula against a known value (about 1.11 km per 0.01° of latitude).
func TestHaversine(t *testing.T) {
	d := HaversineM(18.52, 73.85, 18.53, 73.85)
	if d < 1100 || d > 1125 {
		t.Fatalf("distance = %.0f m", d)
	}
}
