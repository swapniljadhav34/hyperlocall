package maps

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/geo"
)

// ErrNoAddressSearch is returned by the own provider for address search: there is no paid address
// company, so the customer drops a pin and types house, street and landmark.
var ErrNoAddressSearch = errors.New("address search is not set up (no Google or Ola key)")

// Own is the provider for "our own maps only" (owner decision, Dec 2026): road routes come from our
// self-hosted OSRM (Service.Route asks it first), the city and GST state of a pin come from our own
// zones, and there are no address suggestions. It never makes up an address and costs nothing.
// Adding a Google or Ola key later (maps.provider google or ola) turns address search on.
type Own struct {
	// Pool reads the zones and cities (nil: no city or state is filled in).
	Pool *pgxpool.Pool
}

// Name implements Provider.
func (Own) Name() string { return "own" }

// Route implements Provider. It is only reached when OSRM did not answer: the caller then falls
// back to a straight-line estimate, marked as estimated.
func (Own) Route(context.Context, geo.LatLng, geo.LatLng, string) (Route, error) {
	return Route{}, errors.New("our road engine (OSRM) did not answer")
}

// Reverse implements Provider: the city and GST state of the zone that covers the pin. The house,
// street and landmark are typed by the customer.
func (o Own) Reverse(ctx context.Context, at geo.LatLng) (Address, error) {
	a := Address{Lat: at.Lat, Lng: at.Lng}
	if o.Pool == nil {
		return a, nil
	}
	var city, state, zone string
	err := o.Pool.QueryRow(ctx, `SELECT c.name, c.state_code, z.name FROM zones z JOIN cities c ON c.id = z.city_id
		WHERE z.is_active AND c.is_active AND ST_Covers(z.area, ST_SetSRID(ST_MakePoint($2, $1), 4326)::geography)
		ORDER BY ST_Area(z.area) LIMIT 1`, at.Lat, at.Lng).Scan(&city, &state, &zone)
	if err != nil {
		return a, nil // outside every zone (or the database is busy): the customer types it all
	}
	a.City, a.StateCode, a.Locality = city, state, zone
	return a, nil
}

// Autocomplete implements Provider: no suggestions without an address company.
func (Own) Autocomplete(context.Context, string, geo.LatLng, string) ([]Place, error) {
	return []Place{}, nil
}

// PlaceDetails implements Provider.
func (Own) PlaceDetails(context.Context, string, string) (Address, error) {
	return Address{}, ErrNoAddressSearch
}

// SearchAvailable reports whether typed address search can answer (a paid company with its key, or
// the test provider). With our own maps only, the app asks for a pin and a typed address instead.
func (s *Service) SearchAvailable() bool {
	_, own := s.provider().(Own)
	return !own
}

// CheckSearch asks the address provider about one Pune point (the console Connections switchboard's Test
// button). It returns the provider's name and what it answered, or its error.
func (s *Service) CheckSearch(ctx context.Context) (string, error) {
	p := s.provider()
	a, err := p.Reverse(ctx, geo.LatLng{Lat: 18.5204, Lng: 73.8567})
	if err != nil {
		return p.Name(), err
	}
	return p.Name(), errorIfEmpty(a)
}

// errorIfEmpty is nil when an address came back with something in it.
func errorIfEmpty(a Address) error {
	if a.Line == "" && a.City == "" && a.Locality == "" {
		return ErrNoAddressSearch
	}
	return nil
}
