package merch

// The bridge exports only what package studio needs to resolve saved pages: who is looking, hero
// carousels, a campaign's product query, and the brands and tags of a page's scope.

import (
	"context"
	"net/http"

	"hyperlocall/internal/catalog"
	"hyperlocall/internal/promo"
	"hyperlocall/internal/services"
)

// Viewer is who is looking: their place, visible services, audiences and A/B seed.
type Viewer = viewer

// Here is where the viewer is and what they can see.
func (v Viewer) Here() catalog.Here { return v.here }

// CityID and ZoneID are the served city and zone at the viewer's point (0 outside every zone).
func (v Viewer) CityID() int64 { return v.place.CityID }

// ZoneID is the served zone at the viewer's point.
func (v Viewer) ZoneID() int64 { return v.place.ZoneID }

// UserID is the signed-in customer ("" for a visitor).
func (v Viewer) UserID() string { return v.userID }

// Audiences are the viewer's audiences (all, new, returning, lapsed, member).
func (v Viewer) Audiences() []string { return v.audiences }

// Seed is the stable A/B key: the hashed device, else the user, else "".
func (v Viewer) Seed() string { return v.seed }

// Visible reports whether a service is visible to the viewer.
func (v Viewer) Visible(key string) bool { return v.visible(key) }

// ViewerOf works out the viewer of a request (?lat=&lng=, optional sign-in and X-Device-Id).
func (s *Service) ViewerOf(r *http.Request) (Viewer, error) { return s.look(r) }

// ViewerAt builds a viewer for a chosen point (the Studio's preview): no device, the given user.
func (s *Service) ViewerAt(ctx context.Context, here catalog.Here, userID string) (Viewer, error) {
	lat, lng := here.Point()
	place, err := services.Locate(ctx, s.Pool, lat, lng)
	if err != nil {
		return Viewer{}, err
	}
	v := viewer{here: here, place: place, userID: userID}
	if v.audiences, err = promo.Audiences(ctx, s.Pool, s.Settings, userID); err != nil {
		return Viewer{}, err
	}
	if userID != "" {
		v.seed = "user:" + userID
	}
	return v, nil
}
