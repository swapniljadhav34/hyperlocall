package geo

const geohashBase32 = "0123456789bcdefghjkmnpqrstuvwxyz"

// Geohash returns the geohash of a point with the given number of characters (6 ≈ 1.2 km × 0.6 km).
func Geohash(p LatLng, chars int) string {
	latLo, latHi, lngLo, lngHi := -90.0, 90.0, -180.0, 180.0
	out := make([]byte, 0, chars)
	bit, ch, even := 0, 0, true
	for len(out) < chars {
		if even {
			mid := (lngLo + lngHi) / 2
			if p.Lng >= mid {
				ch, lngLo = ch<<1|1, mid
			} else {
				ch, lngHi = ch<<1, mid
			}
		} else {
			mid := (latLo + latHi) / 2
			if p.Lat >= mid {
				ch, latLo = ch<<1|1, mid
			} else {
				ch, latHi = ch<<1, mid
			}
		}
		even = !even
		if bit++; bit == 5 {
			out = append(out, geohashBase32[ch])
			bit, ch = 0, 0
		}
	}
	return string(out)
}

// GeohashCenter returns the middle of a geohash cell.
func GeohashCenter(hash string) LatLng {
	latLo, latHi, lngLo, lngHi := -90.0, 90.0, -180.0, 180.0
	even := true
	for i := 0; i < len(hash); i++ {
		v := -1
		for k := 0; k < 32; k++ {
			if geohashBase32[k] == hash[i] {
				v = k
				break
			}
		}
		for b := 4; b >= 0; b-- {
			on := v>>b&1 == 1
			if even {
				if mid := (lngLo + lngHi) / 2; on {
					lngLo = mid
				} else {
					lngHi = mid
				}
			} else {
				if mid := (latLo + latHi) / 2; on {
					latLo = mid
				} else {
					latHi = mid
				}
			}
			even = !even
		}
	}
	return LatLng{Lat: (latLo + latHi) / 2, Lng: (lngLo + lngHi) / 2}
}
