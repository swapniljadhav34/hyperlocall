package maps

// Ola Maps (Ola Krutrim) for address search and "what is at this pin" (owner, 2026-12-03). Map
// pictures come from our own OpenStreetMap PMTiles file on R2 and road routes from our own OSRM, so
// Ola is used only for these three lookups. All calls are GET on https://api.olamaps.io with the key
// in the api_key query parameter and a fresh X-Request-Id header.
//
// Field names come from two published Ola Maps clients (autocomplete and reverse geocode are typed
// there); the place-details answer is read loosely (a "result" object, or the first of "results")
// because no client types it. The settings page's Test button checks a live answer before launch.

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"hyperlocall/internal/geo"
)

// Ola talks to Ola Maps' Places APIs.
type Ola struct {
	// APIKey is the Ola Maps API key (sealed in the settings).
	APIKey string
	// BaseURL can be pointed at a test server ("" = https://api.olamaps.io).
	BaseURL string
}

// Name implements Provider.
func (o *Ola) Name() string { return "ola" }

// errOlaNoRoutes says road routes never come from Ola (our OSRM is used; the caller falls back).
var errOlaNoRoutes = errors.New("road routes are not taken from Ola Maps")

// Route implements Provider: Ola is not used for routes.
func (o *Ola) Route(context.Context, geo.LatLng, geo.LatLng, string) (Route, error) {
	return Route{}, errOlaNoRoutes
}

// olaLatLng is a point in an Ola answer.
type olaLatLng struct {
	Lat float64 `json:"lat"`
	Lng float64 `json:"lng"`
}

// olaComponent is one part of an Ola address. "types" is a list in some answers and a single
// string in others, so it is read raw and turned into a list.
type olaComponent struct {
	LongName  string          `json:"long_name"`
	ShortName string          `json:"short_name"`
	Types     json.RawMessage `json:"types"`
}

// olaPlace is a geocoding result or place detail.
type olaPlace struct {
	FormattedAddress string `json:"formatted_address"`
	Name             string `json:"name"`
	Geometry         struct {
		Location olaLatLng `json:"location"`
	} `json:"geometry"`
	AddressComponents []olaComponent `json:"address_components"`
}

// typesOf reads a component's types whether Ola sent a list or one string.
func typesOf(raw json.RawMessage) []string {
	var list []string
	if json.Unmarshal(raw, &list) == nil {
		return list
	}
	var one string
	if json.Unmarshal(raw, &one) == nil && one != "" {
		return []string{one}
	}
	return nil
}

// address turns an Ola place into our Address (same component names as Google's).
func (p olaPlace) address() Address {
	a := Address{Line: p.FormattedAddress, Lat: p.Geometry.Location.Lat, Lng: p.Geometry.Location.Lng}
	if a.Line == "" {
		a.Line = p.Name
	}
	comps := make([]addressComponent, 0, len(p.AddressComponents))
	for _, c := range p.AddressComponents {
		comps = append(comps, addressComponent{LongName: c.LongName, ShortName: c.ShortName, Types: typesOf(c.Types)})
	}
	fillAddress(&a, comps)
	return a
}

// get calls one Ola API path with the query and decodes the answer into out.
func (o *Ola) get(ctx context.Context, path string, q url.Values, out any) error {
	q.Set("api_key", o.APIKey)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pick(o.BaseURL, "https://api.olamaps.io")+path+"?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-Request-Id", rand.Text()) // a fresh random id per call
	return doJSON(req, out)
}

// latlngText writes a point the way Ola reads it: "lat,lng".
func latlngText(p geo.LatLng) string {
	return strconv.FormatFloat(p.Lat, 'f', 6, 64) + "," + strconv.FormatFloat(p.Lng, 'f', 6, 64)
}

// Reverse implements Provider with GET /places/v1/reverse-geocode?latlng=lat,lng.
func (o *Ola) Reverse(ctx context.Context, at geo.LatLng) (Address, error) {
	var out struct {
		Status  string     `json:"status"`
		Results []olaPlace `json:"results"`
	}
	if err := o.get(ctx, "/places/v1/reverse-geocode", url.Values{"latlng": {latlngText(at)}}, &out); err != nil {
		return Address{}, err
	}
	if len(out.Results) == 0 {
		return Address{}, fmt.Errorf("no address at this pin (%s)", out.Status)
	}
	a := out.Results[0].address()
	// The pin is where the person is; keep it rather than the address's centre point.
	a.Lat, a.Lng = at.Lat, at.Lng
	return a, nil
}

// Autocomplete implements Provider with GET /places/v1/autocomplete?input=…&location=lat,lng.
func (o *Ola) Autocomplete(ctx context.Context, input string, near geo.LatLng, _ string) ([]Place, error) {
	q := url.Values{"input": {input}}
	if near.Valid() {
		q.Set("location", latlngText(near))
	}
	var out struct {
		Status      string `json:"status"`
		Predictions []struct {
			PlaceID              string `json:"place_id"`
			Description          string `json:"description"`
			StructuredFormatting struct {
				MainText      string `json:"main_text"`
				SecondaryText string `json:"secondary_text"`
			} `json:"structured_formatting"`
		} `json:"predictions"`
	}
	if err := o.get(ctx, "/places/v1/autocomplete", q, &out); err != nil {
		return nil, err
	}
	places := make([]Place, 0, len(out.Predictions))
	for _, p := range out.Predictions {
		primary := p.StructuredFormatting.MainText
		if primary == "" {
			primary = p.Description
		}
		places = append(places, Place{ID: p.PlaceID, Primary: primary, Secondary: p.StructuredFormatting.SecondaryText})
	}
	return places, nil
}

// PlaceDetails implements Provider with GET /places/v1/details?place_id=….
func (o *Ola) PlaceDetails(ctx context.Context, placeID, _ string) (Address, error) {
	var out struct {
		Status  string     `json:"status"`
		Result  *olaPlace  `json:"result"`
		Results []olaPlace `json:"results"`
	}
	if err := o.get(ctx, "/places/v1/details", url.Values{"place_id": {placeID}}, &out); err != nil {
		return Address{}, err
	}
	place := out.Result
	if place == nil && len(out.Results) > 0 {
		place = &out.Results[0]
	}
	if place == nil || (place.Geometry.Location.Lat == 0 && place.Geometry.Location.Lng == 0) {
		return Address{}, fmt.Errorf("place not found (%s)", out.Status)
	}
	return place.address(), nil
}
