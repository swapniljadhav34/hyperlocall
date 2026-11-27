package geo

import (
	"errors"
	"math"
)

// Plus Codes (Open Location Code) give every spot on earth a short code such as "7JCMHRV4+9X".
// India Post and Google Maps understand them, and a pilot can type one into any maps app. Every
// saved address pin gets one (MASTER_PROMPT 3.2), which helps in villages and new colonies
// where street addresses are vague.
//
// This is a small, dependency-free implementation of the encoder from the open specification
// (github.com/google/open-location-code, Apache 2.0).

// plusAlphabet is the 20 characters used by Plus Codes (no vowels, so no accidental words).
const plusAlphabet = "23456789CFGHJMPQRVWX"

// Plus Code constants from the specification.
const (
	plusPairLength     = 10         // digits encoded in lat/lng pairs
	plusGridRows       = 5          // rows in each grid step after the pairs
	plusGridCols       = 4          // columns in each grid step after the pairs
	plusMaxGridDigits  = 5          // the specification's grid digits (15 digits in all)
	plusFinalLatPrec   = 25_000_000 // 8000 × 5⁵: steps per degree of latitude at full length
	plusFinalLngPrec   = 8_192_000  // 8000 × 4⁵: steps per degree of longitude at full length
	plusSeparatorIndex = 8          // the "+" goes after the 8th character
)

// ErrBadPlusLength is returned for a code length other than 10 or 11.
var ErrBadPlusLength = errors.New("plus code length must be 10 or 11")

// PlusCode returns the Plus Code of a point. length 10 is about 14 × 14 m (enough for a house);
// length 11 is about 3 × 3 m (a door).
func PlusCode(p LatLng, length int) (string, error) {
	if length != 10 && length != 11 {
		return "", ErrBadPlusLength
	}
	lat := math.Min(math.Max(p.Lat, -90), 90)
	lng := p.Lng
	for lng < -180 {
		lng += 360
	}
	for lng >= 180 {
		lng -= 360
	}

	// Whole-number steps from the south-west corner of the world, at full precision.
	latVal := int64(math.Round((lat+90)*plusFinalLatPrec*1e6) / 1e6)
	lngVal := int64(math.Round((lng+180)*plusFinalLngPrec*1e6) / 1e6)
	// The north pole belongs to the cell just below it.
	if latVal >= 180*plusFinalLatPrec {
		latVal = 180*plusFinalLatPrec - 1
	}

	code := make([]byte, 0, 12)
	// Grid digits (only the 11th digit is used here); the others are discarded by division.
	gridDigits := length - plusPairLength
	var grid []byte
	for i := 0; i < plusMaxGridDigits; i++ {
		latDigit := latVal % plusGridRows
		lngDigit := lngVal % plusGridCols
		latVal /= plusGridRows
		lngVal /= plusGridCols
		if i >= plusMaxGridDigits-gridDigits {
			grid = append([]byte{plusAlphabet[latDigit*plusGridCols+lngDigit]}, grid...)
		}
	}
	// Pair digits, built from the last pair to the first.
	pairs := make([]byte, plusPairLength)
	for i := plusPairLength/2 - 1; i >= 0; i-- {
		pairs[2*i+1] = plusAlphabet[lngVal%20]
		pairs[2*i] = plusAlphabet[latVal%20]
		latVal /= 20
		lngVal /= 20
	}
	code = append(code, pairs[:plusSeparatorIndex]...)
	code = append(code, '+')
	code = append(code, pairs[plusSeparatorIndex:]...)
	code = append(code, grid...)
	return string(code), nil
}
