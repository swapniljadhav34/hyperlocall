package maps

import (
	"context"
	"net/http"
	"strings"
	"time"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/geo"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/settings"
)

// init registers the maps settings (MASTER_PROMPT Appendix B, "Maps").
func init() {
	g := "Maps"
	settings.Register(
		settings.Def{Key: "maps.provider", Group: g, Kind: settings.KindChoice, Default: "fake", Options: []string{"own", "ola", "google", "fake"},
			NotInProduction: []string{"fake"},
			Label:           "Address search company", Help: "own: no paid company; the customer drops a pin and types the address, and the city comes from our zones. ola or google: address suggestions and \"what is at this pin\" (optional, needs the key). Map pictures come from our own PMTiles file and road routes from our self-hosted OSRM in every case. fake answers without the internet and is for testing only."},
		settings.Def{Key: "maps.ola_api_key", Group: g, Kind: settings.KindSecret,
			Label: "Ola Maps API key", Help: "The Ola Maps (Krutrim) key, used only for address search, place details and \"what is at this pin\"."},
		settings.Def{Key: "maps.pmtiles_url", Group: g, Kind: settings.KindText, Default: "", MaxLength: 300,
			Pattern: `^(https://\S+\.pmtiles)?$`, PatternHelp: "an https:// address ending in .pmtiles",
			Label: "Map tiles file (PMTiles)", Help: "The https address of the city's OpenStreetMap PMTiles file on Cloudflare R2 (made by deploy/maps/build_pmtiles.sh). Phones read only the parts they need with range requests, so no tile server runs. Empty = the apps show the simple route view without streets."},
		settings.Def{Key: "maps.glyphs_url", Group: g, Kind: settings.KindText, Default: "", MaxLength: 300,
			Pattern: `^(https://\S*\{fontstack\}\S*\{range\}\.pbf)?$`, PatternHelp: "an https:// address containing {fontstack} and {range}.pbf",
			Label: "Map label fonts", Help: "The https address of the map's label font files on R2, with {fontstack} and {range} in it. Empty = the map has no street or area names."},
		settings.Def{Key: "maps.attribution", Group: g, Kind: settings.KindText, Default: "© OpenStreetMap contributors", MaxLength: 200,
			Label: "Map credit line", Help: "Shown on every map. OpenStreetMap's licence (ODbL) requires this credit."},
		settings.Def{Key: "maps.google_api_key", Group: g, Kind: settings.KindSecret,
			Label: "Google Maps server key", Help: "A server key restricted to the Geocoding and Places APIs and to the server's address."},
		settings.Def{Key: "maps.daily_limit_geocode", Group: g, Kind: settings.KindNumber, Unit: "calls a day", Default: "300", Min: 0, Max: 1_000_000,
			Label: "Pin-to-address lookups a day", Help: "After this the app asks the customer to type the address. 0 = no paid lookups (there is no unlimited)."},
		settings.Def{Key: "maps.daily_limit_autocomplete", Group: g, Kind: settings.KindNumber, Unit: "calls a day", Default: "500", Min: 0, Max: 1_000_000,
			Label: "Address searches a day", Help: "After this, search falls back to dropping a pin. 0 = no paid searches (there is no unlimited)."},
		settings.Def{Key: "maps.daily_limit_place_details", Group: g, Kind: settings.KindNumber, Unit: "calls a day", Default: "300", Min: 0, Max: 1_000_000,
			Label: "Address detail lookups a day", Help: "0 = no paid lookups (there is no unlimited)."},
		settings.Def{Key: "maps.paid_paused", Group: g, Kind: settings.KindBool, Default: "false",
			Label: "Pause paid maps", Help: "When on, no paid maps call is made: address search falls back to dropping a pin and routes use the free road engine. The AI engineer may switch this on when the maps company fails or costs too much."},
		settings.Def{Key: "maps.daily_limit_routes", Group: g, Kind: settings.KindNumber, Unit: "calls a day", Default: "0", Min: 0, Max: 1_000_000,
			Label: "Paid road routes a day", Help: "Paid routes are not used at launch (OSRM is free). 0 = no paid routes are budgeted."},
	)
	settings.RegisterCheck(func(get settings.Getter, _ bool) []string {
		switch {
		case get("maps.provider") == "google" && get("maps.google_api_key") == "":
			return []string{"Google Maps needs a server key"}
		case get("maps.provider") == "ola" && get("maps.ola_api_key") == "":
			return []string{"Ola Maps needs an API key"}
		}
		return nil
	})
}

// HTTP serves the maps routes to signed-in app users.
type HTTP struct {
	// Maps is the cost-controlled maps service.
	Maps *Service
	// Tokens checks sign-in.
	Tokens *auth.Tokens
	// Limiter applies per-person limits so one account cannot spend the day's budget.
	Limiter *httpx.Limiter
}

// Routes registers the endpoints.
func (h *HTTP) Routes(mux *http.ServeMux) {
	anyone := h.Tokens.Require([]string{auth.KindCustomer, auth.KindPartner, auth.KindPilot})
	mux.Handle("GET /v1/geo/reverse", anyone(http.HandlerFunc(h.reverse)))
	mux.Handle("GET /v1/geo/search", anyone(http.HandlerFunc(h.search)))
	mux.Handle("GET /v1/geo/place/{id}", anyone(http.HandlerFunc(h.place)))
	// The map style is public: it holds only the tiles address and colours, and the apps show a map
	// on the location screen before sign-in.
	mux.HandleFunc("GET /v1/map/style", h.style)
}

// limit applies a per-person limit for one kind of lookup.
func (h *HTTP) limit(r *http.Request, kind string, n int) error {
	if !h.Limiter.Allow(r.Context(), "geo-"+kind+":"+auth.MustPrincipal(r).ID, n, time.Hour) {
		return httpx.TooMany("Too many address lookups. Please type the address or try later.")
	}
	return nil
}

// point reads ?lat=&lng= and checks it is a real point.
func point(r *http.Request) (geo.LatLng, bool) {
	lat, ok1 := httpx.QueryFloat(r, "lat")
	lng, ok2 := httpx.QueryFloat(r, "lng")
	p := geo.LatLng{Lat: lat, Lng: lng}
	return p, ok1 && ok2 && lat >= -90 && lat <= 90 && lng >= -180 && lng <= 180
}

// reverse answers "what address is at this pin?".
func (h *HTTP) reverse(w http.ResponseWriter, r *http.Request) {
	p, ok := point(r)
	if !ok {
		httpx.WriteError(w, r, httpx.BadRequest("location_required", "Send lat and lng."))
		return
	}
	if err := h.limit(r, "reverse", 60); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	a := h.Maps.Reverse(r.Context(), p)
	h.Maps.FixLocality(r.Context(), &a)
	code, _ := geo.PlusCode(p, 11)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"address": a, "plus_code": code})
}

// search returns address suggestions for typed text, near a point when one is sent
// (?q=&lat=&lng=&session=). The point only ranks nearby places first; a first-time customer who
// has not shared a location can still search.
func (h *HTTP) search(w http.ResponseWriter, r *http.Request) {
	p, ok := point(r)
	if !ok {
		if r.URL.Query().Has("lat") || r.URL.Query().Has("lng") {
			httpx.WriteError(w, r, httpx.BadRequest("location_required", "Send a real lat and lng, or neither."))
			return
		}
		p = geo.LatLng{}
	}
	if err := h.limit(r, "search", 120); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	session := r.URL.Query().Get("session")
	if len(session) > 64 {
		session = session[:64]
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"places": h.Maps.Autocomplete(r.Context(), r.URL.Query().Get("q"), p, session),
		"search_available": h.Maps.SearchAvailable()})
}

// place resolves a suggestion into an address with coordinates.
func (h *HTTP) place(w http.ResponseWriter, r *http.Request) {
	if err := h.limit(r, "place", 60); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	a, err := h.Maps.PlaceDetails(r.Context(), r.PathValue("id"), r.URL.Query().Get("session"))
	if err != nil {
		httpx.WriteError(w, r, httpx.NotFound("This place could not be found. Drop a pin instead."))
		return
	}
	h.Maps.FixLocality(r.Context(), &a)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"address": a})
}

// FixLocality applies the admin's locality dictionary to an address (village and area names the
// maps provider gets wrong).
func (s *Service) FixLocality(ctx context.Context, a *Address) {
	if s.Pool == nil || strings.TrimSpace(a.Locality) == "" {
		return
	}
	var correct string
	if err := s.Pool.QueryRow(ctx, `SELECT correct FROM locality_fixes WHERE lower(wrong) = lower($1) ORDER BY city_id NULLS LAST LIMIT 1`,
		strings.TrimSpace(a.Locality)).Scan(&correct); err == nil {
		a.Line = strings.ReplaceAll(a.Line, a.Locality, correct)
		a.Locality = correct
	}
}

// The settings store satisfies the small Settings interface the maps service reads.
var _ Settings = (*settings.Store)(nil)
