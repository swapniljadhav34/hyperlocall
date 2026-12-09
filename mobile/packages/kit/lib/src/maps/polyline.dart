// Road shapes from the server: OSRM's encoded polyline (Google's algorithm, 5 decimal places).
// The tracking answer sends the rider's remaining road this way, which is ~10x smaller than a list
// of points.

import 'package:maplibre_gl/maplibre_gl.dart';

/// decodePolyline turns an encoded polyline into points. A broken or empty text gives the points
/// read so far (never throws), so a bad shape only shortens the drawn line.
List<LatLng> decodePolyline(String encoded, {int precision = 5}) {
  final List<LatLng> points = <LatLng>[];
  final double factor = _pow10(precision);
  int index = 0;
  int lat = 0;
  int lng = 0;
  // next reads one signed number, or null at a broken end.
  int? next() {
    int result = 0;
    int shift = 0;
    while (index < encoded.length) {
      final int b = encoded.codeUnitAt(index++) - 63;
      if (b < 0 || b > 63) {
        return null;
      }
      result |= (b & 0x1f) << shift;
      shift += 5;
      if (b < 0x20) {
        return (result & 1) != 0 ? ~(result >> 1) : result >> 1;
      }
    }
    return null;
  }

  while (index < encoded.length) {
    final int? dLat = next();
    final int? dLng = next();
    if (dLat == null || dLng == null) {
      break;
    }
    lat += dLat;
    lng += dLng;
    points.add(LatLng(lat / factor, lng / factor));
  }
  return points;
}

/// _pow10 is 10 to the power n.
double _pow10(int n) {
  double v = 1;
  for (int i = 0; i < n; i++) {
    v *= 10;
  }
  return v;
}
