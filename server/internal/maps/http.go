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
		settings.Def{Key: "maps.provider", Group: g, Kind: settings.KindChoice, Default: "fake", Options: []string{"fake", "google"},
			NotInProduction: []string{"fake"},
			Label:           "Address search company", Help: "Used only for address search and \"what is at this pin\". Road routes come from the free self-hosted OSRM. fake answers without the internet and is for testing only."},
		settings.Def{Key: "maps.google_api_key", Group: g, Kind: settings.KindSecret,
			Label: "Google Maps server key", Help: "A server key restricted to the Geocoding and Places APIs and to the server's address."},
		settings.Def{Key: "maps.daily_limit_geocode", Group: g, Kind: settings.KindNumber, Unit: "calls a day", Default: "300", Min: 0, Max: 1_000_000,
			Label: "Pin-to-address lookups a day", Help: "After this the app asks the customer to type the address. 0 = no limit."},
		settings.Def{Key: "maps.daily_limit_autocomplete", Group: g, Kind: settings.KindNumber, Unit: "calls a day", Default: "500", Min: 0, Max: 1_000_000,
			Label: "Address searches a day", Help: "After this, search falls back to dropping a pin. 0 = no limit."},
		settings.Def{Key: "maps.daily_limit_place_details", Group: g, Kind: settings.KindNumber, Unit: "calls a day", Default: "300", Min: 0, Max: 1_000_000,
			Label: "Address detail lookups a day", Help: "0 = no limit."},
		settings.Def{Key: "maps.daily_limit_routes", Group: g, Kind: settings.KindNumber, Unit: "calls a day", Default: "0", Min: 0, Max: 1_000_000,
			Label: "Paid road routes a day", Help: "Paid routes are not used at launch (OSRM is free). 0 = no paid routes are budgeted."},
	)
	settings.RegisterCheck(func(get settings.Getter, _ bool) []string {
		if get("maps.provider") == "google" && get("maps.google_api_key") == "" {
			return []string{"Google Maps needs a server key"}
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

// search returns address suggestions for typed text near a point (?q=&lat=&lng=&session=).
func (h *HTTP) search(w http.ResponseWriter, r *http.Request) {
	p, ok := point(r)
	if !ok {
		httpx.WriteError(w, r, httpx.BadRequest("location_required", "Send lat and lng."))
		return
	}
	if err := h.limit(r, "search", 120); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	session := r.URL.Query().Get("session")
	if len(session) > 64 {
		session = session[:64]
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"places": h.Maps.Autocomplete(r.Context(), r.URL.Query().Get("q"), p, session)})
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
