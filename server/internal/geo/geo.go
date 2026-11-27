// Package geo holds small, dependency-free geometry helpers: distances on the earth, Google's
// encoded-polyline format, path simplification, and "where along this path is that point".
//
// Everything here is pure maths, so it is fast and easy to test. The database (PostGIS) does
// the heavy spatial searching; these helpers prepare data for it and double-check its answers.
package geo

import (
	"errors"
	"fmt"
	"math"
	"strings"
)

// LatLng is a point on the earth in degrees.
type LatLng struct {
	Lat float64 `json:"lat"`
	Lng float64 `json:"lng"`
}

// Valid reports whether the point is a real coordinate (and not the 0,0 "null island").
func (p LatLng) Valid() bool {
	return p.Lat >= -90 && p.Lat <= 90 && p.Lng >= -180 && p.Lng <= 180 && !(p.Lat == 0 && p.Lng == 0) &&
		!math.IsNaN(p.Lat) && !math.IsNaN(p.Lng)
}

// earthRadiusM is the mean radius of the earth in metres.
const earthRadiusM = 6371000.0

// toRad converts degrees to radians.
func toRad(d float64) float64 { return d * math.Pi / 180 }

// DistanceM returns the great-circle (haversine) distance between two points in metres.
func DistanceM(a, b LatLng) float64 {
	dLat, dLng := toRad(b.Lat-a.Lat), toRad(b.Lng-a.Lng)
	h := math.Sin(dLat/2)*math.Sin(dLat/2) + math.Cos(toRad(a.Lat))*math.Cos(toRad(b.Lat))*math.Sin(dLng/2)*math.Sin(dLng/2)
	return 2 * earthRadiusM * math.Asin(math.Sqrt(h))
}

// RoadFactor turns a straight-line distance into a typical city road distance without paying
// for a maps call. 1.3 is a well-known average for Indian cities; good enough for fees and ETAs.
const RoadFactor = 1.3

// RoadDistanceM estimates the road distance between two points.
func RoadDistanceM(a, b LatLng) int { return int(DistanceM(a, b) * RoadFactor) }

// PathLengthM returns the length of a path in metres.
func PathLengthM(path []LatLng) float64 {
	var total float64
	for i := 1; i < len(path); i++ {
		total += DistanceM(path[i-1], path[i])
	}
	return total
}

// ---------------------------------------------------------------- encoded polylines

// EncodePolyline turns a path into Google's compact "encoded polyline" text (5 decimal places).
// The apps draw this directly, so routes travel over the network in a few hundred bytes.
func EncodePolyline(path []LatLng) string {
	var b strings.Builder
	var prevLat, prevLng int64
	for _, p := range path {
		lat, lng := int64(math.Round(p.Lat*1e5)), int64(math.Round(p.Lng*1e5))
		encodeValue(&b, lat-prevLat)
		encodeValue(&b, lng-prevLng)
		prevLat, prevLng = lat, lng
	}
	return b.String()
}

// encodeValue writes one signed number in the polyline alphabet.
func encodeValue(b *strings.Builder, v int64) {
	v <<= 1
	if v < 0 {
		v = ^v
	}
	for v >= 0x20 {
		b.WriteByte(byte((0x20 | (v & 0x1f)) + 63))
		v >>= 5
	}
	b.WriteByte(byte(v + 63))
}

// ErrBadPolyline is returned for text that is not a valid encoded polyline.
var ErrBadPolyline = errors.New("invalid encoded polyline")

// maxPolylinePoints protects the server from absurdly large inputs.
const maxPolylinePoints = 20000

// DecodePolyline turns Google's encoded polyline text back into points.
func DecodePolyline(s string) ([]LatLng, error) {
	var out []LatLng
	var lat, lng int64
	i := 0
	next := func() (int64, error) {
		var result int64
		var shift uint
		for {
			if i >= len(s) {
				return 0, ErrBadPolyline
			}
			c := int64(s[i]) - 63
			i++
			if c < 0 || c > 0x3f || shift > 60 {
				return 0, ErrBadPolyline
			}
			result |= (c & 0x1f) << shift
			shift += 5
			if c < 0x20 {
				break
			}
		}
		if result&1 != 0 {
			return ^(result >> 1), nil
		}
		return result >> 1, nil
	}
	for i < len(s) {
		dLat, err := next()
		if err != nil {
			return nil, err
		}
		dLng, err := next()
		if err != nil {
			return nil, err
		}
		lat += dLat
		lng += dLng
		p := LatLng{Lat: float64(lat) / 1e5, Lng: float64(lng) / 1e5}
		if p.Lat < -90 || p.Lat > 90 || p.Lng < -180 || p.Lng > 180 {
			return nil, ErrBadPolyline
		}
		out = append(out, p)
		if len(out) > maxPolylinePoints {
			return nil, ErrBadPolyline
		}
	}
	return out, nil
}

// ---------------------------------------------------------------- local flat projection

// local projects points onto a flat plane (metres) around a reference latitude. Over city
// distances (tens of km) the error is tiny and the maths stays simple and fast.
type local struct{ cosLat float64 }

// newLocal builds a projection centred on lat.
func newLocal(lat float64) local { return local{cosLat: math.Cos(toRad(lat))} }

// xy returns the point in metres on the flat plane.
func (l local) xy(p LatLng) (float64, float64) {
	return toRad(p.Lng) * earthRadiusM * l.cosLat, toRad(p.Lat) * earthRadiusM
}

// ---------------------------------------------------------------- simplification

// Simplify removes points that change the path by less than toleranceM (Douglas–Peucker).
// Road paths from maps providers often have hundreds of points; 10–20 m tolerance keeps the
// shape while making storage and spatial queries much cheaper.
func Simplify(path []LatLng, toleranceM float64) []LatLng {
	if len(path) <= 2 || toleranceM <= 0 {
		return path
	}
	proj := newLocal(path[0].Lat)
	keep := make([]bool, len(path))
	keep[0], keep[len(path)-1] = true, true
	type span struct{ a, b int }
	stack := []span{{0, len(path) - 1}}
	for len(stack) > 0 {
		s := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		ax, ay := proj.xy(path[s.a])
		bx, by := proj.xy(path[s.b])
		maxD, idx := -1.0, -1
		for i := s.a + 1; i < s.b; i++ {
			px, py := proj.xy(path[i])
			if d := segmentDistance(px, py, ax, ay, bx, by); d > maxD {
				maxD, idx = d, i
			}
		}
		if idx >= 0 && maxD > toleranceM {
			keep[idx] = true
			stack = append(stack, span{s.a, idx}, span{idx, s.b})
		}
	}
	out := make([]LatLng, 0, len(path))
	for i, k := range keep {
		if k {
			out = append(out, path[i])
		}
	}
	return out
}

// segmentDistance returns the distance from point P to segment AB on the flat plane, in metres.
func segmentDistance(px, py, ax, ay, bx, by float64) float64 {
	d, _ := segmentProject(px, py, ax, ay, bx, by)
	return d
}

// segmentProject returns the distance from P to segment AB and how far along AB (0..1) the
// closest point lies.
func segmentProject(px, py, ax, ay, bx, by float64) (dist, t float64) {
	dx, dy := bx-ax, by-ay
	l2 := dx*dx + dy*dy
	if l2 > 0 {
		t = ((px-ax)*dx + (py-ay)*dy) / l2
		t = math.Max(0, math.Min(1, t))
	}
	cx, cy := ax+t*dx, ay+t*dy
	return math.Hypot(px-cx, py-cy), t
}

// ---------------------------------------------------------------- point on path

// Projection says where a point lies relative to a path.
type Projection struct {
	DistanceM float64 // how far the point is from the path
	Fraction  float64 // how far along the path the closest point is (0 = start, 1 = end)
}

// Project finds the closest point of the path to p. It is the Go twin of PostGIS
// ST_LineLocatePoint + ST_Distance, used to rank route pilots and in tests.
func Project(p LatLng, path []LatLng) Projection {
	if len(path) == 0 {
		return Projection{DistanceM: math.Inf(1)}
	}
	if len(path) == 1 {
		return Projection{DistanceM: DistanceM(p, path[0])}
	}
	proj := newLocal(p.Lat)
	px, py := proj.xy(p)
	total := 0.0
	segLen := make([]float64, len(path)-1)
	for i := range segLen {
		ax, ay := proj.xy(path[i])
		bx, by := proj.xy(path[i+1])
		segLen[i] = math.Hypot(bx-ax, by-ay)
		total += segLen[i]
	}
	best := Projection{DistanceM: math.Inf(1)}
	walked := 0.0
	for i := range segLen {
		ax, ay := proj.xy(path[i])
		bx, by := proj.xy(path[i+1])
		d, t := segmentProject(px, py, ax, ay, bx, by)
		if d < best.DistanceM {
			best.DistanceM = d
			if total > 0 {
				best.Fraction = (walked + t*segLen[i]) / total
			}
		}
		walked += segLen[i]
	}
	return best
}

// ---------------------------------------------------------------- PostGIS text

// WKTPoint returns a point in the text form PostGIS reads ("POINT(lng lat)").
func WKTPoint(p LatLng) string { return fmt.Sprintf("SRID=4326;POINT(%.6f %.6f)", p.Lng, p.Lat) }

// WKTLine returns a path in the text form PostGIS reads ("LINESTRING(lng lat, ...)").
func WKTLine(path []LatLng) (string, error) {
	if len(path) < 2 {
		return "", errors.New("a path needs at least two points")
	}
	var b strings.Builder
	b.WriteString("SRID=4326;LINESTRING(")
	for i, p := range path {
		if !p.Valid() {
			return "", errors.New("path contains an invalid point")
		}
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, "%.6f %.6f", p.Lng, p.Lat)
	}
	b.WriteByte(')')
	return b.String(), nil
}

// Round rounds a coordinate to n decimal places (4 ≈ 11 m), used to build cache keys so that
// nearly identical questions share one cached answer.
func Round(v float64, n int) float64 {
	f := math.Pow(10, float64(n))
	return math.Round(v*f) / f
}
