package maps

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"hyperlocall/internal/geo"
)

// httpClient is shared by the Google provider; short timeouts keep a slow API from piling up requests.
var httpClient = &http.Client{Timeout: 8 * time.Second}

// Google talks to Google Maps Platform: Routes API (two-wheeler routes), Geocoding API (reverse
// geocoding) and Places API (New) (address search). Map display in the apps uses the Maps SDK
// for Android/iOS, which Google does not charge for.
type Google struct {
	APIKey string
	// BaseURLs can be pointed at a test server.
	RoutesURL, GeocodeURL, PlacesURL string
}

// Name implements Provider.
func (g *Google) Name() string { return "google" }

// url returns a configured base URL or Google's default.
func pick(custom, def string) string {
	if custom != "" {
		return custom
	}
	return def
}

// doJSON sends a request and decodes a JSON answer, turning HTTP errors into Go errors.
func doJSON(req *http.Request, out any) error {
	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("maps API returned %d: %.200s", resp.StatusCode, body)
	}
	return json.Unmarshal(body, out)
}

// Route implements Provider using the Routes API with the cheapest options (no live traffic,
// overview-quality path). Two-wheeler routing is used for bikes and bicycles alike: the road is
// the same, and bicycle times are worked out from speed by the caller.
func (g *Google) Route(ctx context.Context, from, to geo.LatLng, _ string) (Route, error) {
	body := map[string]any{
		"origin":            map[string]any{"location": map[string]any{"latLng": map[string]float64{"latitude": from.Lat, "longitude": from.Lng}}},
		"destination":       map[string]any{"location": map[string]any{"latLng": map[string]float64{"latitude": to.Lat, "longitude": to.Lng}}},
		"travelMode":        "TWO_WHEELER",
		"routingPreference": "TRAFFIC_UNAWARE",
		"polylineQuality":   "OVERVIEW",
		"polylineEncoding":  "ENCODED_POLYLINE",
	}
	raw, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, pick(g.RoutesURL, "https://routes.googleapis.com/directions/v2:computeRoutes"), bytes.NewReader(raw))
	if err != nil {
		return Route{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Goog-Api-Key", g.APIKey)
	req.Header.Set("X-Goog-FieldMask", "routes.distanceMeters,routes.duration,routes.polyline.encodedPolyline")
	var out struct {
		Routes []struct {
			DistanceMeters int    `json:"distanceMeters"`
			Duration       string `json:"duration"`
			Polyline       struct {
				EncodedPolyline string `json:"encodedPolyline"`
			} `json:"polyline"`
		} `json:"routes"`
	}
	if err := doJSON(req, &out); err != nil {
		return Route{}, err
	}
	if len(out.Routes) == 0 {
		return Route{}, errors.New("no route found")
	}
	r := out.Routes[0]
	secs, _ := strconv.Atoi(strings.TrimSuffix(r.Duration, "s"))
	return Route{Polyline: r.Polyline.EncodedPolyline, DistanceM: r.DistanceMeters, DurationS: secs}, nil
}

// addressComponent is one part of a Google address (old and new API field names).
type addressComponent struct {
	LongName  string   `json:"long_name"`
	ShortName string   `json:"short_name"`
	LongText  string   `json:"longText"`
	ShortText string   `json:"shortText"`
	Types     []string `json:"types"`
}

// fillAddress copies the useful parts of Google's address components into a.
func fillAddress(a *Address, comps []addressComponent) {
	for _, c := range comps {
		name := c.LongName
		if name == "" {
			name = c.LongText
		}
		for _, t := range c.Types {
			switch t {
			case "postal_code":
				a.Pincode = name
			case "locality":
				a.City = name
			case "sublocality_level_1", "sublocality", "neighborhood":
				if a.Locality == "" {
					a.Locality = name
				}
			case "administrative_area_level_1":
				a.StateCode = StateCode(name)
			}
		}
	}
}

// Reverse implements Provider using the Geocoding API.
func (g *Google) Reverse(ctx context.Context, at geo.LatLng) (Address, error) {
	q := url.Values{}
	q.Set("latlng", fmt.Sprintf("%.6f,%.6f", at.Lat, at.Lng))
	q.Set("key", g.APIKey)
	q.Set("language", "en")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pick(g.GeocodeURL, "https://maps.googleapis.com/maps/api/geocode/json")+"?"+q.Encode(), nil)
	if err != nil {
		return Address{}, err
	}
	var out struct {
		Status  string `json:"status"`
		Results []struct {
			FormattedAddress  string             `json:"formatted_address"`
			AddressComponents []addressComponent `json:"address_components"`
		} `json:"results"`
	}
	if err := doJSON(req, &out); err != nil {
		return Address{}, err
	}
	if out.Status != "OK" || len(out.Results) == 0 {
		return Address{}, fmt.Errorf("geocoding status %s", out.Status)
	}
	a := Address{Line: out.Results[0].FormattedAddress, Lat: at.Lat, Lng: at.Lng}
	fillAddress(&a, out.Results[0].AddressComponents)
	return a, nil
}

// Autocomplete implements Provider using Places API (New), limited to India and biased to the
// customer's area. The session token groups keystrokes so Google bills them as one search.
func (g *Google) Autocomplete(ctx context.Context, input string, near geo.LatLng, session string) ([]Place, error) {
	body := map[string]any{"input": input, "includedRegionCodes": []string{"in"}}
	if session != "" {
		body["sessionToken"] = session
	}
	if near.Valid() {
		body["locationBias"] = map[string]any{"circle": map[string]any{
			"center": map[string]float64{"latitude": near.Lat, "longitude": near.Lng}, "radius": 20000.0}}
	}
	raw, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, pick(g.PlacesURL, "https://places.googleapis.com/v1")+"/places:autocomplete", bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Goog-Api-Key", g.APIKey)
	var out struct {
		Suggestions []struct {
			PlacePrediction *struct {
				PlaceID          string `json:"placeId"`
				StructuredFormat struct {
					MainText      struct{ Text string } `json:"mainText"`
					SecondaryText struct{ Text string } `json:"secondaryText"`
				} `json:"structuredFormat"`
			} `json:"placePrediction"`
		} `json:"suggestions"`
	}
	if err := doJSON(req, &out); err != nil {
		return nil, err
	}
	list := []Place{}
	for _, s := range out.Suggestions {
		if p := s.PlacePrediction; p != nil {
			list = append(list, Place{ID: p.PlaceID, Primary: p.StructuredFormat.MainText.Text, Secondary: p.StructuredFormat.SecondaryText.Text})
		}
	}
	return list, nil
}

// PlaceDetails implements Provider using Places API (New), asking only for the fields we use
// (a smaller field mask is a cheaper SKU).
func (g *Google) PlaceDetails(ctx context.Context, placeID, session string) (Address, error) {
	u := pick(g.PlacesURL, "https://places.googleapis.com/v1") + "/places/" + url.PathEscape(placeID)
	if session != "" {
		u += "?sessionToken=" + url.QueryEscape(session)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return Address{}, err
	}
	req.Header.Set("X-Goog-Api-Key", g.APIKey)
	req.Header.Set("X-Goog-FieldMask", "formattedAddress,location,addressComponents")
	var out struct {
		FormattedAddress string `json:"formattedAddress"`
		Location         struct {
			Latitude  float64 `json:"latitude"`
			Longitude float64 `json:"longitude"`
		} `json:"location"`
		AddressComponents []addressComponent `json:"addressComponents"`
	}
	if err := doJSON(req, &out); err != nil {
		return Address{}, err
	}
	a := Address{Line: out.FormattedAddress, Lat: out.Location.Latitude, Lng: out.Location.Longitude}
	fillAddress(&a, out.AddressComponents)
	return a, nil
}

// ---------------------------------------------------------------- fake (free) provider

// Fake answers map questions without any network call. It is used in development and tests,
// and as the free fallback when a budget is used up. Routes are gentle curves between the two
// points with a realistic road-distance estimate.
type Fake struct{}

// Name implements Provider.
func (Fake) Name() string { return "fake" }

// Route implements Provider.
func (Fake) Route(_ context.Context, from, to geo.LatLng, vehicle string) (Route, error) {
	const n = 16
	straight := geo.DistanceM(from, to)
	// A control point pushed sideways by 8% of the distance makes the line look like a road.
	midLat, midLng := (from.Lat+to.Lat)/2, (from.Lng+to.Lng)/2
	dLat, dLng := to.Lat-from.Lat, to.Lng-from.Lng
	ctrl := geo.LatLng{Lat: midLat - dLng*0.08, Lng: midLng + dLat*0.08}
	path := make([]geo.LatLng, 0, n+1)
	for i := 0; i <= n; i++ {
		t := float64(i) / n
		u := 1 - t
		path = append(path, geo.LatLng{
			Lat: u*u*from.Lat + 2*u*t*ctrl.Lat + t*t*to.Lat,
			Lng: u*u*from.Lng + 2*u*t*ctrl.Lng + t*t*to.Lng,
		})
	}
	dist := int(math.Max(geo.PathLengthM(path), straight) * 1.2)
	speed := 25.0
	if vehicle == "bicycle" {
		speed = 12
	}
	return Route{Polyline: geo.EncodePolyline(path), DistanceM: dist, DurationS: int(float64(dist) / (speed * 1000 / 3600))}, nil
}

// Reverse implements Provider.
func (Fake) Reverse(_ context.Context, at geo.LatLng) (Address, error) {
	return Address{Line: fmt.Sprintf("Pinned location (%.5f, %.5f)", at.Lat, at.Lng), Locality: "Pinned location",
		City: "Indore", StateCode: "23", Lat: at.Lat, Lng: at.Lng}, nil
}

// Autocomplete implements Provider with three made-up places near the customer.
func (Fake) Autocomplete(_ context.Context, input string, near geo.LatLng, _ string) ([]Place, error) {
	if !near.Valid() {
		near = geo.LatLng{Lat: 22.7196, Lng: 75.8577} // Indore
	}
	title := strings.ToUpper(input[:1]) + input[1:]
	var out []Place
	for i, suffix := range []string{"Road", "Society", "Market"} {
		lat, lng := near.Lat+0.004*float64(i+1), near.Lng+0.003*float64(i+1)
		out = append(out, Place{ID: fmt.Sprintf("fake:%.5f:%.5f:%s %s", lat, lng, title, suffix),
			Primary: title + " " + suffix, Secondary: "Indore, Madhya Pradesh"})
	}
	return out, nil
}

// PlaceDetails implements Provider by reading the coordinates packed into a fake place id.
func (Fake) PlaceDetails(_ context.Context, placeID, _ string) (Address, error) {
	parts := strings.SplitN(placeID, ":", 4)
	if len(parts) != 4 || parts[0] != "fake" {
		return Address{}, errors.New("unknown place")
	}
	lat, err1 := strconv.ParseFloat(parts[1], 64)
	lng, err2 := strconv.ParseFloat(parts[2], 64)
	if err1 != nil || err2 != nil {
		return Address{}, errors.New("unknown place")
	}
	return Address{Line: parts[3] + ", Indore, Madhya Pradesh", Locality: parts[3], City: "Indore", StateCode: "23", Lat: lat, Lng: lng}, nil
}

// ---------------------------------------------------------------- GST state codes

// stateCodes maps Indian state / union territory names to their GST state codes.
var stateCodes = map[string]string{
	"jammu and kashmir": "01", "himachal pradesh": "02", "punjab": "03", "chandigarh": "04", "uttarakhand": "05",
	"haryana": "06", "delhi": "07", "rajasthan": "08", "uttar pradesh": "09", "bihar": "10", "sikkim": "11",
	"arunachal pradesh": "12", "nagaland": "13", "manipur": "14", "mizoram": "15", "tripura": "16", "meghalaya": "17",
	"assam": "18", "west bengal": "19", "jharkhand": "20", "odisha": "21", "chhattisgarh": "22", "madhya pradesh": "23",
	"gujarat": "24", "dadra and nagar haveli and daman and diu": "26", "maharashtra": "27", "karnataka": "29",
	"goa": "30", "lakshadweep": "31", "kerala": "32", "tamil nadu": "33", "puducherry": "34",
	"andaman and nicobar islands": "35", "telangana": "36", "andhra pradesh": "37", "ladakh": "38",
}

// StateCode returns the GST state code for a state name ("" when unknown).
func StateCode(name string) string {
	return stateCodes[strings.ToLower(strings.TrimSpace(strings.ReplaceAll(name, "&", "and")))]
}
