// HlMap: the one map widget of all three apps (MapLibre drawing our own OpenStreetMap PMTiles from
// R2; owner decision). It has two uses:
//  * live view: markers (rider with heading, drop, pickup) and the rider's remaining road, kept in
//    two GeoJSON sources that are updated in place (no flicker, no re-adding layers). The camera
//    follows the content until the person pans; then a "Recentre" button brings it back.
//  * pin mode ([onPinMoved] set): a pin stays in the centre while the person drags the map under
//    it. The pin lifts while the map moves and drops with a spring when it stops; the point under
//    it is reported once per stop (so address lookups are not spent on every frame).
// The style JSON comes from MapStyleRepo. Screens show their own fallback when there is none.

import 'dart:math' as math;
import 'dart:ui' as ui;

import 'package:flutter/foundation.dart';
import 'package:fluentui_system_icons/fluentui_system_icons.dart';
import 'package:flutter/gestures.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:maplibre_gl/maplibre_gl.dart';

import '../mascot/poses.dart';
import '../theme/hl_theme.dart';
import '../i18n/strings.dart';

export 'package:maplibre_gl/maplibre_gl.dart' show LatLng;

/// MapMarkerKind is what a marker stands for.
enum MapMarkerKind {
  /// rider is the pilot, drawn larger, in the accent colour, with a heading tick.
  rider,

  /// drop is where the order goes.
  drop,

  /// pickup is the store or the sender.
  pickup,
}

/// MapMarker is one point on the live map.
@immutable
class MapMarker {
  /// Creates a marker.
  const MapMarker({required this.at, required this.kind, this.heading = 0});

  /// at is the point.
  final LatLng at;

  /// kind sets the look.
  final MapMarkerKind kind;

  /// heading is the direction of travel in degrees (0 = north), riders only.
  final double heading;

  @override
  bool operator ==(Object other) => other is MapMarker && other.at == at && other.kind == kind && other.heading == heading;

  @override
  int get hashCode => Object.hash(at, kind, heading);
}

/// HlMap draws the map.
class HlMap extends StatefulWidget {
  /// Creates a map. [styleJson] is a MapLibre style (from MapStyleRepo).
  const HlMap({
    super.key,
    required this.styleJson,
    required this.center,
    this.zoom = 15,
    this.markers = const <MapMarker>[],
    this.route = const <LatLng>[],
    this.onPinMoved,
    this.semanticLabel = 'Map',
  });

  /// styleJson is the MapLibre style.
  final String styleJson;

  /// center is where the map opens.
  final LatLng center;

  /// zoom is the opening zoom level.
  final double zoom;

  /// markers are the live points (ignored in pin mode).
  final List<MapMarker> markers;

  /// route is the road still to ride.
  final List<LatLng> route;

  /// onPinMoved turns on pin mode and receives the point under the pin each time the map stops.
  final ValueChanged<LatLng>? onPinMoved;

  /// semanticLabel describes the map to screen readers.
  final String semanticLabel;

  @override
  State<HlMap> createState() => _HlMapState();
}

/// _HlMapState keeps the controller and whether the camera follows the content.
class _HlMapState extends State<HlMap> {
  /// _map is the controller, once the platform map is created.
  MapLibreMapController? _map;

  /// _styled is true once our sources and layers are on the style.
  bool _styled = false;

  /// _follow is true until the person pans the live view.
  bool _follow = true;

  /// _moving is true while the map moves under the pin (the pin lifts).
  bool _moving = false;

  /// _pinMode is true when the map picks a point.
  bool get _pinMode => widget.onPinMoved != null;

  /// Source and layer ids (prefixed so they never clash with the base style).
  static const String _routeSrc = 'hl-route';
  static const String _pointSrc = 'hl-points';

  /// _onlyPoints keeps the circle layers to the marker points (not the heading lines).
  static const List<Object> _onlyPoints = <Object>['==', <Object>['geometry-type'], 'Point'];

  @override
  void didUpdateWidget(HlMap old) {
    super.didUpdateWidget(old);
    if (!_styled) {
      return;
    }
    final bool changed = !_same(old.markers, widget.markers) || !_same(old.route, widget.route);
    if (changed) {
      _push();
      if (_follow) {
        _frame(animate: true);
      }
    }
  }

  /// _same compares two lists item by item.
  static bool _same<T>(List<T> a, List<T> b) {
    if (identical(a, b)) {
      return true;
    }
    if (a.length != b.length) {
      return false;
    }
    for (int i = 0; i < a.length; i++) {
      if (a[i] != b[i]) {
        return false;
      }
    }
    return true;
  }

  /// _hex writes a colour as "#RRGGBB" for the style.
  static String _hex(Color c) {
    final int v = c.toARGB32() & 0xFFFFFF;
    return '#${v.toRadixString(16).padLeft(6, '0')}';
  }

  /// _onStyle adds our sources and layers once the base style is drawn.
  Future<void> _onStyle() async {
    final MapLibreMapController? m = _map;
    if (m == null || !mounted || _pinMode) {
      return;
    }
    final HlThemeData t = context.hl;
    final String accent = _hex(t.colors.accent);
    final String ink = _hex(t.colors.ink);
    final String success = _hex(t.colors.success);
    await m.addGeoJsonSource(_routeSrc, _routeGeoJson());
    await m.addLineLayer(_routeSrc, 'hl-route-casing',
        const LineLayerProperties(lineColor: '#FFFFFF', lineWidth: 8, lineCap: 'round', lineJoin: 'round', lineOpacity: 0.9));
    await m.addLineLayer(_routeSrc, 'hl-route-line', LineLayerProperties(lineColor: accent, lineWidth: 4.5, lineCap: 'round', lineJoin: 'round'));
    await m.addGeoJsonSource(_pointSrc, _pointsGeoJson());
    // colourOf picks a marker colour by kind.
    final List<Object> colourOf = <Object>['match', <Object>['get', 'kind'], 'rider', accent, 'pickup', success, ink];
    await m.addCircleLayer(_pointSrc, 'hl-points-halo', CircleLayerProperties(
      circleRadius: <Object>['match', <Object>['get', 'kind'], 'rider', 20, 13],
      circleColor: colourOf,
      circleOpacity: 0.18,
    ), filter: _onlyPoints, enableInteraction: false);
    // The rider is the mascot on its scooter; the other points are dots.
    final bool mascot = await _addRiderImage(m);
    await m.addCircleLayer(_pointSrc, 'hl-points-dot', CircleLayerProperties(
      circleRadius: <Object>['match', <Object>['get', 'kind'], 'rider', 9, 7],
      circleColor: colourOf,
      circleStrokeColor: '#FFFFFF',
      circleStrokeWidth: 3,
    ), filter: mascot ? <Object>['all', _onlyPoints, <Object>['!=', <Object>['get', 'kind'], 'rider']] : _onlyPoints, enableInteraction: false);
    if (mascot) {
      await m.addSymbolLayer(_pointSrc, 'hl-rider', const SymbolLayerProperties(
        iconImage: 'hl-rider',
        iconSize: 1.0,
        iconAnchor: 'bottom',
        iconAllowOverlap: true,
        iconIgnorePlacement: true,
      ), filter: <Object>['==', <Object>['get', 'kind'], 'rider'], enableInteraction: false);
    }
    // The rider's heading: a short line from the dot (drawn from a point ahead of the rider).
    await m.addLineLayer(_pointSrc, 'hl-heading',
        LineLayerProperties(lineColor: accent, lineWidth: 3, lineCap: 'round'),
        belowLayerId: 'hl-points-dot', filter: <Object>['==', <Object>['get', 'kind'], 'heading'], enableInteraction: false);
    _styled = true;
    _frame(animate: false);
  }

  /// _addRiderImage gives the map the mascot-on-scooter picture (72 px PNG). False when it cannot.
  Future<bool> _addRiderImage(MapLibreMapController m) async {
    try {
      final ByteData raw = await rootBundle.load(mascotAsset(MascotPose.scooterRide));
      final ui.Codec codec = await ui.instantiateImageCodec(raw.buffer.asUint8List(), targetWidth: 72);
      final ui.FrameInfo f = await codec.getNextFrame();
      final ByteData? png = await f.image.toByteData(format: ui.ImageByteFormat.png);
      if (png == null) {
        return false;
      }
      await m.addImage('hl-rider', png.buffer.asUint8List());
      return true;
    } catch (_) {
      return false;
    }
  }

  /// _push sends the current markers and route to the map.
  void _push() {
    final MapLibreMapController? m = _map;
    if (m == null) {
      return;
    }
    m.setGeoJsonSource(_routeSrc, _routeGeoJson());
    m.setGeoJsonSource(_pointSrc, _pointsGeoJson());
  }

  /// _routeGeoJson is the route as a line (empty when there is none).
  Map<String, dynamic> _routeGeoJson() => <String, dynamic>{
        'type': 'FeatureCollection',
        'features': <Map<String, dynamic>>[
          if (widget.route.length >= 2)
            <String, dynamic>{
              'type': 'Feature',
              'properties': <String, dynamic>{},
              'geometry': <String, dynamic>{
                'type': 'LineString',
                'coordinates': <List<double>>[for (final LatLng p in widget.route) <double>[p.longitude, p.latitude]],
              },
            },
        ],
      };

  /// _pointsGeoJson is the markers as points, plus each rider's heading tick as a short line.
  Map<String, dynamic> _pointsGeoJson() => <String, dynamic>{
        'type': 'FeatureCollection',
        'features': <Map<String, dynamic>>[
          for (final MapMarker mk in widget.markers) ...<Map<String, dynamic>>[
            <String, dynamic>{
              'type': 'Feature',
              'properties': <String, dynamic>{'kind': mk.kind.name},
              'geometry': <String, dynamic>{'type': 'Point', 'coordinates': <double>[mk.at.longitude, mk.at.latitude]},
            },
            if (mk.kind == MapMarkerKind.rider)
              <String, dynamic>{
                'type': 'Feature',
                'properties': <String, dynamic>{'kind': 'heading'},
                'geometry': <String, dynamic>{
                  'type': 'LineString',
                  'coordinates': <List<double>>[
                    <double>[mk.at.longitude, mk.at.latitude],
                    _ahead(mk.at, mk.heading, 35),
                  ],
                },
              },
          ],
        ],
      };

  /// _ahead is the point [metres] ahead of [at] on [heading], as [lng, lat].
  static List<double> _ahead(LatLng at, double heading, double metres) {
    final double a = heading * math.pi / 180;
    final double dLat = metres * math.cos(a) / 111320;
    final double dLng = metres * math.sin(a) / (111320 * math.cos(at.latitude * math.pi / 180));
    return <double>[at.longitude + dLng, at.latitude + dLat];
  }

  /// _frame moves the camera to show every marker and the route.
  void _frame({required bool animate}) {
    final MapLibreMapController? m = _map;
    final List<LatLng> all = <LatLng>[for (final MapMarker mk in widget.markers) mk.at, ...widget.route];
    if (m == null || all.isEmpty) {
      return;
    }
    final CameraUpdate update;
    if (all.length == 1) {
      update = CameraUpdate.newLatLngZoom(all.first, widget.zoom);
    } else {
      double s = all.first.latitude, n = s, w = all.first.longitude, e = w;
      for (final LatLng p in all) {
        s = math.min(s, p.latitude);
        n = math.max(n, p.latitude);
        w = math.min(w, p.longitude);
        e = math.max(e, p.longitude);
      }
      update = CameraUpdate.newLatLngBounds(LatLngBounds(southwest: LatLng(s, w), northeast: LatLng(n, e)), left: 48, top: 48, right: 48, bottom: 48);
    }
    if (animate && !context.hl.motion.reduced) {
      m.animateCamera(update, duration: context.hl.motion.part);
    } else {
      m.moveCamera(update);
    }
  }

  /// _recentre brings the camera back to the content and follows again.
  void _recentre() {
    setState(() => _follow = true);
    _frame(animate: true);
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final Widget map = MapLibreMap(
      styleString: widget.styleJson,
      // The map sits inside scrolling pages: it takes drags that start on it, so the pin can move.
      gestureRecognizers: <Factory<OneSequenceGestureRecognizer>>{Factory<OneSequenceGestureRecognizer>(EagerGestureRecognizer.new)},
      initialCameraPosition: CameraPosition(target: widget.center, zoom: widget.zoom),
      onMapCreated: (MapLibreMapController c) => _map = c,
      onStyleLoadedCallback: _onStyle,
      trackCameraPosition: _pinMode,
      compassEnabled: false,
      rotateGesturesEnabled: false,
      tiltGesturesEnabled: false,
      attributionEnabled: true,
      onCameraMoveStarted: (CameraMoveReason reason) {
        if (_pinMode) {
          setState(() => _moving = true);
        } else if (reason == CameraMoveReason.gesture && _follow) {
          setState(() => _follow = false);
        }
      },
      onCameraIdle: () {
        if (!_pinMode) {
          return;
        }
        setState(() => _moving = false);
        final LatLng? at = _map?.cameraPosition?.target;
        if (at != null) {
          widget.onPinMoved!(at);
        }
      },
    );
    return Semantics(
      label: widget.semanticLabel,
      child: Stack(children: <Widget>[
        Positioned.fill(child: map),
        if (_pinMode) Center(child: IgnorePointer(child: _Pin(lifted: _moving, colour: t.colors.accent))),
        if (!_pinMode && !_follow)
          Positioned(
            right: t.space.md,
            bottom: t.space.md,
            child: FloatingActionButton.small(
              heroTag: null,
              tooltip: tr('Recentre'),
              backgroundColor: t.colors.surface,
              foregroundColor: t.colors.ink,
              onPressed: _recentre,
              child: const Icon(FluentIcons.my_location_24_regular),
            ),
          ),
      ]),
    );
  }
}

/// _Pin is the centre pin of pin mode: it lifts (with a growing shadow gap) while the map moves and
/// lands with the theme's spring when it stops.
class _Pin extends StatelessWidget {
  /// Creates the pin.
  const _Pin({required this.lifted, required this.colour});

  /// lifted is true while the map moves.
  final bool lifted;

  /// colour is the pin colour.
  final Color colour;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final Duration d = t.motion.small;
    // The pin's tip sits on the centre: the column is shifted up by the pin's height.
    return Transform.translate(
      offset: const Offset(0, -22),
      child: Column(mainAxisSize: MainAxisSize.min, children: <Widget>[
        AnimatedSlide(
          duration: d,
          curve: lifted ? t.motion.standard : t.motion.emphasised,
          offset: lifted ? const Offset(0, -0.35) : Offset.zero,
          child: Icon(FluentIcons.location_24_filled, size: 48, color: colour, shadows: const <Shadow>[Shadow(blurRadius: 6, color: Color(0x40000000))]),
        ),
        AnimatedContainer(
          duration: d,
          width: lifted ? 10 : 16,
          height: lifted ? 4 : 6,
          decoration: BoxDecoration(color: const Color(0x33000000), borderRadius: BorderRadius.circular(8)),
        ),
      ]),
    );
  }
}
