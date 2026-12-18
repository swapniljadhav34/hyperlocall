// The trip's live map: our own OSM map (MapLibre over the PMTiles on R2) with the pilot, where to go
// next, and the road still to ride from the server's road engine. It refreshes every 15 seconds while
// open. When the map is not set up, only the time and distance line shows (Directions still opens
// the maps app).

import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:hl_kit/hl_kit.dart';

import '../state.dart';

/// JobMap shows the live road for one job.
class JobMap extends ConsumerStatefulWidget {
  /// Creates the map for [orderId].
  const JobMap({super.key, required this.orderId});

  /// orderId is the job.
  final String orderId;

  @override
  ConsumerState<JobMap> createState() => _JobMapState();
}

/// _JobMapState keeps the latest route and the map style.
class _JobMapState extends ConsumerState<JobMap> {
  /// _route is the latest answer ({target, target_location, location, route, eta_minutes, distance_m}).
  Map<String, dynamic>? _route;

  /// _style is the map style (null = no map set up).
  String? _style;

  /// _poll refreshes the road while the page is open.
  Timer? _poll;

  /// _styleAsked is true once the style was asked for (it needs the theme from the context).
  bool _styleAsked = false;

  @override
  void initState() {
    super.initState();
    _load();
    _poll = Timer.periodic(const Duration(seconds: 15), (_) => _load());
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (!_styleAsked) {
      _styleAsked = true;
      final String theme = Theme.of(context).brightness == Brightness.dark ? 'dark' : 'light';
      ref.read(servicesProvider).mapStyle.style(theme).then((String? style) {
        if (mounted && style != null) {
          setState(() => _style = style);
        }
      });
    }
  }

  @override
  void dispose() {
    _poll?.cancel();
    super.dispose();
  }

  /// _load reads the road from the pilot's last position to the next place.
  Future<void> _load() async {
    try {
      final Map<String, dynamic> r = await ref.read(apiProvider).get('/v1/pilot/jobs/${Uri.encodeComponent(widget.orderId)}/route');
      if (mounted) {
        setState(() => _route = r);
      }
    } on ApiError {
      // The page still has the addresses and the Directions button.
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final Map<String, dynamic>? r = _route;
    if (r == null) {
      return const SizedBox.shrink();
    }
    final bool toPickup = asString(r['target']) == 'pickup';
    final LatLng? target = latLngOf(r['target_location']);
    final LatLng? here = latLngOf(r['location']);
    final int minutes = asInt(r['eta_minutes']);
    final int metres = asInt(r['distance_m']);
    final String line = <String>[
      if (minutes > 0) tr('{m} min', {'m': minutes}),
      if (metres > 0) formatDistance(metres),
      toPickup ? tr('to the pickup') : tr('to the customer'),
    ].join(' · ');
    return Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
      if (_style != null && target != null)
        ClipRRect(
          borderRadius: BorderRadius.circular(t.radius.lg),
          child: SizedBox(
            height: 220,
            child: HlMap(
              styleJson: _style!,
              center: here ?? target,
              markers: <MapMarker>[
                if (here != null) MapMarker(at: here, kind: MapMarkerKind.rider, heading: asInt(asMap(r['location'])['heading']).toDouble()),
                MapMarker(at: target, kind: toPickup ? MapMarkerKind.pickup : MapMarkerKind.drop),
              ],
              route: decodePolyline(asString(r['route'])),
              semanticLabel: tr('Map of the road {line}', {'line': line}),
            ),
          ),
        ),
      if (here != null || minutes > 0)
        Padding(
          padding: EdgeInsets.only(top: t.space.xs),
          child: Row(children: <Widget>[
            Icon(FluentIcons.clock_24_regular, size: 18, color: t.colors.ink2),
            SizedBox(width: t.space.xs),
            Expanded(child: Text(line, style: t.type.caption)),
          ]),
        ),
      SizedBox(height: t.space.md),
    ]);
  }
}
