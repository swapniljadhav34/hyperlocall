package maps

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"

	"hyperlocall/internal/cache"
	"hyperlocall/internal/geo"
)

// fakeSettings is a tiny in-memory settings source.
type fakeSettings map[string]string

func (f fakeSettings) Text(k string) string   { return f[k] }
func (f fakeSettings) Secret(k string) string { return f[k] }
func (f fakeSettings) Int(k string) int64 {
	var n int64
	_ = json.Unmarshal([]byte(f[k]), &n)
	return n
}

// TestGoogleRouteIsCachedAndShared checks the most important cost rule: many identical (and
// nearly identical) route questions cost exactly one paid call.
func TestGoogleRouteIsCachedAndShared(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("X-Goog-Api-Key") != "k" || r.Header.Get("X-Goog-FieldMask") == "" {
			t.Errorf("missing key or field mask")
		}
		path := []geo.LatLng{{Lat: 18.52, Lng: 73.85}, {Lat: 18.525, Lng: 73.855}, {Lat: 18.53, Lng: 73.86}}
		_ = json.NewEncoder(w).Encode(map[string]any{"routes": []any{map[string]any{
			"distanceMeters": 1800, "duration": "300s", "polyline": map[string]string{"encodedPolyline": geo.EncodePolyline(path)}}}})
	}))
	defer srv.Close()

	s := &Service{Cache: cache.NewMemory(), Provider: &Google{APIKey: "k", RoutesURL: srv.URL}}
	from, to := geo.LatLng{Lat: 18.520001, Lng: 73.850001}, geo.LatLng{Lat: 18.53, Lng: 73.86}
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := s.Route(context.Background(), from, to, "bike")
			if r.DistanceM != 1800 || r.Estimated {
				t.Errorf("route = %+v", r)
			}
		}()
	}
	wg.Wait()
	// A pin a couple of metres away is the same question after rounding.
	_ = s.Route(context.Background(), geo.LatLng{Lat: 18.52002, Lng: 73.85002}, to, "bicycle")
	if n := calls.Load(); n != 1 {
		t.Fatalf("paid calls = %d, want 1", n)
	}
}

// TestRouteFallsBackWhenProviderFails checks the app keeps working (with an estimate) when
// Google is down or the key is wrong.
func TestRouteFallsBackWhenProviderFails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"error":"denied"}`, http.StatusForbidden)
	}))
	defer srv.Close()
	s := &Service{Cache: cache.NewMemory(), Provider: &Google{APIKey: "bad", RoutesURL: srv.URL}}
	r := s.Route(context.Background(), geo.LatLng{Lat: 18.52, Lng: 73.85}, geo.LatLng{Lat: 18.54, Lng: 73.87}, "bike")
	if !r.Estimated || r.DistanceM <= 0 || r.Polyline == "" {
		t.Fatalf("fallback route = %+v", r)
	}
}

// TestAutocompleteSkipsShortInput checks that one- and two-letter queries are never paid for.
func TestAutocompleteSkipsShortInput(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		_, _ = w.Write([]byte(`{"suggestions":[]}`))
	}))
	defer srv.Close()
	s := &Service{Cache: cache.NewMemory(), Provider: &Google{APIKey: "k", PlacesURL: srv.URL}}
	for _, q := range []string{"k", "ko", "  k "} {
		if got := s.Autocomplete(context.Background(), q, geo.LatLng{}, "sess"); len(got) != 0 {
			t.Fatalf("got %v", got)
		}
	}
	_ = s.Autocomplete(context.Background(), "Koregaon Park", geo.LatLng{Lat: 18.53, Lng: 73.89}, "sess")
	_ = s.Autocomplete(context.Background(), "koregaon   park", geo.LatLng{Lat: 18.531, Lng: 73.891}, "sess2")
	if n := calls.Load(); n != 1 {
		t.Fatalf("paid calls = %d, want 1 (short input skipped, repeat cached)", n)
	}
}

// TestFakeProviderRoundTrip checks the free provider used in development.
func TestFakeProviderRoundTrip(t *testing.T) {
	ctx := context.Background()
	list, _ := Fake{}.Autocomplete(ctx, "baner", geo.LatLng{Lat: 18.55, Lng: 73.78}, "")
	if len(list) != 3 {
		t.Fatalf("suggestions = %v", list)
	}
	a, err := Fake{}.PlaceDetails(ctx, list[0].ID, "")
	if err != nil || a.Lat == 0 || a.StateCode != "27" {
		t.Fatalf("details = %+v err %v", a, err)
	}
	if StateCode("Tamil Nadu") != "33" || StateCode("Jammu & Kashmir") != "01" {
		t.Fatal("state codes wrong")
	}
}
