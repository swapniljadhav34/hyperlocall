package delivery

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/geo"
	"hyperlocall/internal/httpx"
)

// DemandCell is one geohash-6 cell with orders placed in the last 30 minutes (G11 demand glow).
// Only counts are shown: never a customer, an address or a store's sales.
type DemandCell struct {
	Cell   string  `json:"cell"`
	Lat    float64 `json:"lat"`
	Lng    float64 `json:"lng"`
	Orders int     `json:"orders"`
}

// demand returns busy cells within 5 km of the pilot (their live location, or ?lat&lng). Answers
// are cached for a minute per geohash-5 area, so many pilots nearby share one query.
func (s *Service) demand(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var at geo.LatLng
	if lat, err1 := strconv.ParseFloat(r.URL.Query().Get("lat"), 64); err1 == nil {
		lng, _ := strconv.ParseFloat(r.URL.Query().Get("lng"), 64)
		at = geo.LatLng{Lat: lat, Lng: lng}
	} else if loc, _ := s.Tracking.Get(r.Context(), p.ID); loc != nil {
		at = geo.LatLng{Lat: loc.Lat, Lng: loc.Lng}
	}
	if !at.Valid() {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_location", "Turn on location to see busy areas."))
		return
	}
	area := geo.Geohash(at, 5)
	key := "demand:" + area + ":" + time.Now().UTC().Format("200601021504")
	if b, err := s.Cache.Get(r.Context(), key); err == nil && len(b) > 0 {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "private, max-age=60")
		_, _ = w.Write(b)
		return
	}
	center := geo.GeohashCenter(area)
	rows, err := s.Pool.Query(r.Context(), `SELECT ST_Y(coalesce(o.pickup_location, st.location)::geometry), ST_X(coalesce(o.pickup_location, st.location)::geometry)
		FROM orders o LEFT JOIN stores st ON st.id = o.store_id
		WHERE o.created_at > now() - interval '30 minutes' AND o.fulfilment = 'delivery'
		  AND coalesce(o.pickup_location, st.location) IS NOT NULL
		  AND ST_DWithin(coalesce(o.pickup_location, st.location), ST_SetSRID(ST_MakePoint($2, $1), 4326)::geography, 7500)`,
		center.Lat, center.Lng)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	defer rows.Close()
	counts := map[string]int{}
	for rows.Next() {
		var pt geo.LatLng
		if err := rows.Scan(&pt.Lat, &pt.Lng); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		// The area answer reaches 7.5 km from the area's middle, so every pilot in it sees 5 km.
		counts[geo.Geohash(pt, 6)]++
	}
	if err := rows.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	cells := make([]DemandCell, 0, len(counts))
	for c, n := range counts {
		m := geo.GeohashCenter(c)
		cells = append(cells, DemandCell{Cell: c, Lat: m.Lat, Lng: m.Lng, Orders: n})
	}
	b, _ := json.Marshal(map[string]any{"cells": cells, "minutes": 30, "updated_at": time.Now().UTC()})
	_ = s.Cache.Set(r.Context(), key, b, 70*time.Second)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "private, max-age=60")
	_, _ = w.Write(b)
}
