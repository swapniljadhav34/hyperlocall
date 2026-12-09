// A small on-phone cache for start-up data (the experience answer, the theme manifest, texts and
// feeds), so cached content shows at once and live data replaces it quietly (CLAUDE.md section 6).
// It never holds tokens or personal data beyond what the screens already showed.

import 'package:shared_preferences/shared_preferences.dart';

/// KeyValueCache stores short text values by key.
abstract class KeyValueCache {
  /// read returns the value under [key], or null.
  Future<String?> read(String key);

  /// write stores [value] under [key].
  Future<void> write(String key, String value);

  /// remove deletes [key].
  Future<void> remove(String key);
}

/// PrefsCache keeps values in the platform's preferences store.
class PrefsCache implements KeyValueCache {
  /// _prefs is the platform store.
  final SharedPreferencesAsync _prefs = SharedPreferencesAsync();

  @override
  Future<String?> read(String key) => _prefs.getString(key);

  @override
  Future<void> write(String key, String value) => _prefs.setString(key, value);

  @override
  Future<void> remove(String key) => _prefs.remove(key);
}

/// MemoryCache keeps values in memory (tests, and as a stand-in when storage fails).
class MemoryCache implements KeyValueCache {
  /// _values holds the values.
  final Map<String, String> _values = <String, String>{};

  @override
  Future<String?> read(String key) async => _values[key];

  @override
  Future<void> write(String key, String value) async => _values[key] = value;

  @override
  Future<void> remove(String key) async => _values.remove(key);
}

/// geohash6 encodes a point to a 6-letter geohash (about 1.2 km × 0.6 km), the same area the server
/// caches the start call by. Used as the cache key, so the exact location is never stored.
String geohash6(double lat, double lng) {
  // base32 is the geohash alphabet.
  const String base32 = '0123456789bcdefghjkmnpqrstuvwxyz';
  double latLo = -90, latHi = 90, lngLo = -180, lngHi = 180;
  final StringBuffer out = StringBuffer();
  // bit counts bits in the current letter; ch is the letter's value; even alternates lng/lat.
  int bit = 0, ch = 0;
  bool even = true;
  while (out.length < 6) {
    if (even) {
      final double mid = (lngLo + lngHi) / 2;
      if (lng >= mid) {
        ch = ch << 1 | 1;
        lngLo = mid;
      } else {
        ch = ch << 1;
        lngHi = mid;
      }
    } else {
      final double mid = (latLo + latHi) / 2;
      if (lat >= mid) {
        ch = ch << 1 | 1;
        latLo = mid;
      } else {
        ch = ch << 1;
        latHi = mid;
      }
    }
    even = !even;
    if (++bit == 5) {
      out.write(base32[ch]);
      bit = 0;
      ch = 0;
    }
  }
  return out.toString();
}
