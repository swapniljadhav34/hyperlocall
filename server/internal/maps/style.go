package maps

// The map style the apps hand to MapLibre (owner decision: self-hosted OpenStreetMap PMTiles on
// Cloudflare R2, read with HTTP range requests, no tile server). The tiles follow the open Protomaps
// basemap layout (layers earth, landuse, water, roads, buildings, places), which
// deploy/maps/build_pmtiles.sh cuts for the city. The colours here are our own.
//
// GET /v1/map/style?theme=light|dark answers the MapLibre style JSON, or 404 "map_not_ready" while
// the owner has not set maps.pmtiles_url (the apps then draw the simple route view instead).

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"

	"hyperlocall/internal/httpx"
)

// mapPalette is one set of map colours.
type mapPalette struct {
	Background, Earth, Park, Water, Building, Minor, Major, Highway, Casing, Label, Halo string
}

// palettes are the light (day) and dark (tracking screen) map colours.
var palettes = map[string]mapPalette{
	"light": {Background: "#EEF1F4", Earth: "#F6F4EF", Park: "#D9EBD3", Water: "#BFDDF2", Building: "#E4E0D8",
		Minor: "#FFFFFF", Major: "#FFF3D6", Highway: "#FFD98A", Casing: "#D8D3C8", Label: "#4A4F57", Halo: "#FFFFFF"},
	"dark": {Background: "#0E1116", Earth: "#151A21", Park: "#18261D", Water: "#0F2236", Building: "#1D232C",
		Minor: "#262E39", Major: "#33404F", Highway: "#4A5A6E", Casing: "#0B0E12", Label: "#B7C0CC", Halo: "#0E1116"},
}

// labelFont is the font stack the label layers ask for (one of the glyph sets the build script uploads).
var labelFont = []string{"Noto Sans Regular"}

// zoomWidth makes a line width that grows with the zoom level (exponential, like real roads).
func zoomWidth(z1, w1, z2, w2 float64) []any {
	return []any{"interpolate", []any{"exponential", 1.6}, []any{"zoom"}, z1, w1, z2, w2}
}

// roadLayer draws one class of road (kinds as in the Protomaps layout).
func roadLayer(id string, kinds []string, colour string, minZoom, w1, w2 float64) map[string]any {
	k := []any{"in", []any{"get", "kind"}, []any{"literal", kinds}}
	return map[string]any{
		"id": id, "type": "line", "source": "osm", "source-layer": "roads", "minzoom": minZoom, "filter": k,
		"layout": map[string]any{"line-cap": "round", "line-join": "round"},
		"paint":  map[string]any{"line-color": colour, "line-width": zoomWidth(minZoom, w1, 18, w2)},
	}
}

// BuildStyle returns the MapLibre style for a tiles file. glyphs may be "" (then no name labels are
// drawn, since text needs glyph files).
func BuildStyle(pmtilesURL, glyphsURL, attribution, theme string) map[string]any {
	p, ok := palettes[theme]
	if !ok {
		p = palettes["light"]
	}
	name := []any{"coalesce", []any{"get", "name:en"}, []any{"get", "name"}}
	layers := []any{
		map[string]any{"id": "background", "type": "background", "paint": map[string]any{"background-color": p.Background}},
		map[string]any{"id": "earth", "type": "fill", "source": "osm", "source-layer": "earth", "paint": map[string]any{"fill-color": p.Earth}},
		map[string]any{"id": "parks", "type": "fill", "source": "osm", "source-layer": "landuse",
			"filter": []any{"in", []any{"get", "kind"}, []any{"literal", []string{"park", "garden", "forest", "wood", "grass", "nature_reserve", "playground", "golf_course", "cemetery", "farmland"}}},
			"paint":  map[string]any{"fill-color": p.Park}},
		map[string]any{"id": "water", "type": "fill", "source": "osm", "source-layer": "water", "paint": map[string]any{"fill-color": p.Water}},
		map[string]any{"id": "buildings", "type": "fill", "source": "osm", "source-layer": "buildings", "minzoom": 14,
			"paint": map[string]any{"fill-color": p.Building, "fill-opacity": 0.9}},
		map[string]any{"id": "roads-casing", "type": "line", "source": "osm", "source-layer": "roads", "minzoom": 12,
			"filter": []any{"in", []any{"get", "kind"}, []any{"literal", []string{"highway", "major_road", "minor_road"}}},
			"layout": map[string]any{"line-cap": "round", "line-join": "round"},
			"paint":  map[string]any{"line-color": p.Casing, "line-width": zoomWidth(12, 1.5, 18, 22)}},
		roadLayer("roads-minor", []string{"minor_road", "other"}, p.Minor, 12, 0.6, 16),
		roadLayer("roads-path", []string{"path"}, p.Minor, 15, 0.5, 4),
		roadLayer("roads-major", []string{"major_road"}, p.Major, 8, 0.8, 20),
		roadLayer("roads-highway", []string{"highway"}, p.Highway, 5, 1, 24),
	}
	style := map[string]any{
		"version": 8,
		"name":    "HyperLocall " + theme,
		"sources": map[string]any{
			"osm": map[string]any{"type": "vector", "url": "pmtiles://" + pmtilesURL, "attribution": attribution},
		},
	}
	if glyphsURL != "" {
		style["glyphs"] = glyphsURL
		text := map[string]any{"text-color": p.Label, "text-halo-color": p.Halo, "text-halo-width": 1.4}
		layers = append(layers,
			map[string]any{"id": "road-names", "type": "symbol", "source": "osm", "source-layer": "roads", "minzoom": 14,
				"filter": []any{"in", []any{"get", "kind"}, []any{"literal", []string{"highway", "major_road", "minor_road"}}},
				"layout": map[string]any{"symbol-placement": "line", "text-field": name, "text-font": labelFont, "text-size": 11},
				"paint":  text},
			map[string]any{"id": "place-names", "type": "symbol", "source": "osm", "source-layer": "places",
				"filter": []any{"in", []any{"get", "kind"}, []any{"literal", []string{"locality", "neighbourhood", "macrohood"}}},
				"layout": map[string]any{"text-field": name, "text-font": labelFont, "text-size": []any{"interpolate", []any{"linear"}, []any{"zoom"}, 10, 11, 16, 15}},
				"paint":  text},
		)
	}
	style["layers"] = layers
	return style
}

// style answers the MapLibre style for the apps (cached by phones for an hour; the ETag lets them
// check cheaply after that).
func (h *HTTP) style(w http.ResponseWriter, r *http.Request) {
	settings := h.Maps.Settings
	if settings == nil || strings.TrimSpace(settings.Text("maps.pmtiles_url")) == "" {
		httpx.WriteError(w, r, httpx.NotFound("The map is not set up yet."))
		return
	}
	theme := r.URL.Query().Get("theme")
	if theme != "dark" {
		theme = "light"
	}
	body, err := json.Marshal(BuildStyle(strings.TrimSpace(settings.Text("maps.pmtiles_url")), strings.TrimSpace(settings.Text("maps.glyphs_url")),
		settings.Text("maps.attribution"), theme))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	sum := sha256.Sum256(body)
	etag := `"` + hex.EncodeToString(sum[:8]) + `"`
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "public, max-age=3600")
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(body)
}
