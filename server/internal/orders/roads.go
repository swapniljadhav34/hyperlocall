package orders

import (
	"context"
	"fmt"
	"sync"
	"time"

	"hyperlocall/internal/geo"
)

// RoadDistancer gives the road distance between two points from our own OSRM (package routing).
// ok is false when OSRM is not set up or did not answer.
type RoadDistancer interface {
	RoadDistanceM(ctx context.Context, from, to geo.LatLng) (meters int, ok bool)
}

// roadKeep is how long a shop-to-door road distance is remembered. The basket quote warms it, so
// placing the order a moment later uses the same distance (the same delivery fee and pilot pay)
// and does not wait on OSRM inside its database transaction.
const roadKeep = 30 * time.Minute

type roadMemo struct {
	meters int
	at     time.Time
}

// roadCache remembers road distances per shop and door (rounded to ~11 m).
type roadCache struct {
	mu sync.Mutex
	m  map[string]roadMemo
}

// deliveryDistanceM is the distance a delivery is priced on: the road distance from our own OSRM
// when it answers, otherwise the straight line × 1.3 (a road is about 1.3 times the straight line).
// The road is never shorter than the straight line (OSRM snaps both ends to the nearest road).
func (s *Service) deliveryDistanceM(ctx context.Context, storeID string, store, door geo.LatLng, straightM float64) int {
	fallback := int(straightM * 13 / 10)
	if s.Roads == nil {
		return fallback
	}
	key := fmt.Sprintf("%s|%.4f,%.4f", storeID, geo.Round(door.Lat, 4), geo.Round(door.Lng, 4))
	now := time.Now()
	s.roads.mu.Lock()
	if v, ok := s.roads.m[key]; ok && now.Sub(v.at) < roadKeep {
		s.roads.mu.Unlock()
		return v.meters
	}
	s.roads.mu.Unlock()

	meters, ok := s.Roads.RoadDistanceM(ctx, store, door)
	if !ok {
		return fallback // not remembered: the next quote asks OSRM again
	}
	if meters < int(straightM) {
		meters = int(straightM)
	}
	s.roads.mu.Lock()
	if s.roads.m == nil || len(s.roads.m) > 50000 {
		s.roads.m = map[string]roadMemo{} // a simple bound; entries are cheap to ask for again
	}
	s.roads.m[key] = roadMemo{meters: meters, at: now}
	s.roads.mu.Unlock()
	return meters
}
