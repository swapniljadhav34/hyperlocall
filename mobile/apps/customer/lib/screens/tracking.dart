// Live tracking (MILESTONE2_DESIGN 4.8). The deck card morphs into the top of this page (Hero
// "deck-<id>"). The map is MapLibre over our own OpenStreetMap PMTiles on R2 (dark style): the drop,
// the store until pickup, and after pickup the rider with their heading and the road still to ride
// (server polyline). Pushed positions move the rider at once; the road is refreshed with the poll.
// When the owner has not set up the map, the drawn route view shows instead. The rider can be called
// in the app (WebRTC, no numbers) or messaged. "Last updated" is always shown.

import 'dart:async';
import 'dart:math' as math;

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import '../state.dart';
import '../ui/common.dart';

/// trackSteps are the delivery steps in order, with their words.
List<(String, String)> trackSteps = <(String, String)>[
  ('placed', tr('Order placed')),
  ('accepted', tr('Store confirmed')),
  ('packing', tr('Being packed')),
  ('ready', tr('Packed')),
  ('picked_up', tr('On the way')),
  ('arriving', tr('Arriving')),
  ('delivered', tr('Delivered')),
];

/// TrackingScreen follows one order live.
class TrackingScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const TrackingScreen({super.key, required this.orderId});

  /// orderId is the order.
  final String orderId;

  @override
  ConsumerState<TrackingScreen> createState() => _TrackingScreenState();
}

/// _TrackingScreenState keeps the latest position and the order.
class _TrackingScreenState extends ConsumerState<TrackingScreen> {
  /// _track is the server's latest tracking answer.
  Map<String, dynamic>? _track;

  /// _order is the order (codes, store, seller).
  Map<String, dynamic>? _order;

  /// _error is the last failure (shown only when nothing loaded).
  Object? _error;

  /// _live listens to the order's channel.
  StreamSubscription<LiveEvent>? _live;

  /// _poll is the back-up check when the socket is quiet.
  Timer? _poll;

  /// _style is the dark map style (null = no map: the drawn route view shows).
  String? _style;

  /// _path is the order's address on the server.
  String get _path => '/v1/orders/${Uri.encodeComponent(widget.orderId)}';

  @override
  void initState() {
    super.initState();
    _refresh();
    _live = ref.read(servicesProvider).stream.watch('order:${widget.orderId}').listen(_onEvent);
    _poll = Timer.periodic(const Duration(seconds: 15), (_) => _refresh());
    ref.read(servicesProvider).mapStyle.style('dark').then((String? style) {
      if (mounted && style != null) {
        setState(() => _style = style);
      }
    });
  }

  @override
  void dispose() {
    _live?.cancel();
    _poll?.cancel();
    super.dispose();
  }

  /// _onEvent applies a pushed position at once, and re-reads the order for anything else.
  void _onEvent(LiveEvent e) {
    if (e.type.contains('location') && _track != null) {
      final Map<String, dynamic> data = asMap(e.data);
      if (data['lat'] is num && data['lng'] is num) {
        setState(() => _track = <String, dynamic>{..._track!, 'location': data, 'last_updated': e.at.toIso8601String()});
        return;
      }
    }
    _refresh();
  }

  /// _refresh reads tracking and the order.
  Future<void> _refresh() async {
    final HlApi api = ref.read(apiProvider);
    try {
      final List<Map<String, dynamic>> both = await Future.wait(<Future<Map<String, dynamic>>>[api.get('$_path/track'), api.get(_path)]);
      if (!mounted) {
        return;
      }
      setState(() {
        _track = both[0];
        _order = asMap(both[1]['order']);
        _error = null;
      });
      if (<String>{'delivered', 'cancelled', 'rated', 'settled'}.contains(asString(_order!['status']))) {
        _poll?.cancel();
        ref.invalidate(myOrdersProvider);
      }
    } on ApiError catch (e) {
      if (mounted && _track == null) {
        setState(() => _error = e);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final Map<String, dynamic>? track = _track;
    final Map<String, dynamic>? order = _order;
    if (track == null || order == null) {
      return PageFrame(
        title: tr('Tracking'),
        routeName: 'track',
        body: _error != null ? ErrorMessage(error: _error, onRetry: _refresh) : const ListSkeleton(rows: 5),
      );
    }
    final String status = asString(order['status']);
    final int at = trackSteps.indexWhere(((String, String) s) => s.$1 == status);
    final Map<String, dynamic> pilot = asMap(track['pilot']);
    final int? eta = track['eta_minutes'] is num ? asInt(track['eta_minutes']) : null;
    final Place? place = ref.watch(placeProvider);
    return PageFrame(
      title: '#${asString(order['code'])}',
      routeName: 'track',
      dark: true,
      actions: <Widget>[HlIconButton(icon: Icons.receipt_long_rounded, label: tr('Order details'), dark: true, onPressed: () => context.push('/order/${widget.orderId}'))],
      body: ListView(padding: EdgeInsets.fromLTRB(t.space.lg, 0, t.space.lg, t.space.xxl), children: <Widget>[
        Hero(
          tag: 'deck-${widget.orderId}',
          child: GlassCard(
            child: Row(children: <Widget>[
              HlLottie(catalogueKey: _lottieFor(status, asString(pilot['vehicle'])), size: 84),
              SizedBox(width: t.space.md),
              Expanded(
                child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                  Text(statusWords(status), style: t.type.title.copyWith(color: t.colors.onStudio)),
                  if (status != 'delivered') EtaChip(minutes: eta, onDark: true),
                ]),
              ),
            ]),
          ),
        ),
        SizedBox(height: t.space.lg),
        ClipRRect(
          borderRadius: BorderRadius.circular(t.radius.lg),
          child: SizedBox(
            height: 260,
            child: _style != null && _drop(track, place) != null
                ? HlMap(
                    styleJson: _style!,
                    center: _drop(track, place)!,
                    markers: _markers(track, status, place),
                    route: decodePolyline(asString(track['route'])),
                    semanticLabel: _mapWords(track, place),
                  )
                : _RouteView(track: track, place: place),
          ),
        ),
        Padding(
          padding: EdgeInsets.only(top: t.space.xs),
          child: Text(tr('Last updated {track}', {'track': whenText(track['last_updated'] ?? asMap(track['location'])['updated_at'])}),
              style: t.type.caption.copyWith(color: t.colors.onStudio.withValues(alpha: 0.6))),
        ),
        if (pilot.isNotEmpty) ...<Widget>[
          SizedBox(height: t.space.lg),
          GlassCard(
            child: Row(children: <Widget>[
              Glyph3D(icon: Icons.two_wheeler_rounded, colour: t.colors.accent, size: 44),
              SizedBox(width: t.space.md),
              Expanded(
                child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                  Text(asString(pilot['first_name'], tr('Your rider')), style: t.type.label.copyWith(color: t.colors.onStudio)),
                  Text(vehicleWords(asString(pilot['vehicle'])), style: t.type.caption.copyWith(color: t.colors.onStudio.withValues(alpha: 0.7))),
                ]),
              ),
              if (_callable.contains(status)) ...<Widget>[
                HlIconButton(icon: Icons.call_rounded, label: tr('Call the rider'), dark: true, onPressed: () => _call(context)),
                SizedBox(width: t.space.sm),
              ],
              HlIconButton(icon: Icons.chat_bubble_outline_rounded, label: tr('Message the rider'), dark: true, onPressed: () => _openChat(context)),
            ]),
          ),
        ],
        if (asString(order['delivery_code']).isNotEmpty && status != 'delivered') ...<Widget>[
          SizedBox(height: t.space.lg),
          Text(tr('Delivery code'), style: t.type.label.copyWith(color: t.colors.onStudio)),
          Text(tr('Share it only when you have your order in hand.'), style: t.type.caption.copyWith(color: t.colors.onStudio.withValues(alpha: 0.7))),
          SizedBox(height: t.space.sm),
          RevealStrip(code: asString(order['delivery_code']), ink: t.colors.onStudio),
        ],
        SizedBox(height: t.space.xl),
        DefaultTextStyle.merge(
          style: TextStyle(color: t.colors.onStudio),
          child: StepLine(steps: <StepItem>[
            for (int i = 0; i < trackSteps.length; i++)
              StepItem(
                title: trackSteps[i].$2,
                state: at < 0 ? StepPhase.future : (i < at ? StepPhase.done : (i == at ? StepPhase.current : StepPhase.future)),
              ),
          ]),
        ),
        SizedBox(height: t.space.lg),
        SellerLine(seller: asString(order['seller_name']), store: asString(order['store_name']), onDark: true),
      ]),
    );
  }

  /// _lottieFor picks the status animation (the ride matches the rider's vehicle).
  static String _lottieFor(String status, String vehicle) => switch (status) {
        'packing' || 'ready' => 'cust.track.packing',
        'picked_up' => switch (vehicle) {
            'bicycle' => 'cust.track.ride_bicycle',
            'three_wheeler' => 'cust.track.ride_three_wheeler',
            'mini_truck' => 'cust.track.ride_mini_truck',
            _ => 'cust.track.ride_bike',
          },
        'arriving' => 'cust.track.arriving',
        'delivered' => 'cust.track.delivered',
        _ => 'cust.track.confirmed',
      };

  /// _callable are the statuses in which the server lets the customer call the rider.
  static const Set<String> _callable = <String>{'accepted', 'packing', 'ready', 'picked_up', 'arriving'};

  /// _call rings the rider in the app (no phone numbers either way).
  void _call(BuildContext context) {
    final HlServices s = ref.read(servicesProvider);
    placeCall(context, api: s.api, watch: s.stream.watch, me: 'customer', orderId: widget.orderId, to: 'pilot');
  }

  /// _point reads {"lat","lng"} into a map point.
  static LatLng? _point(Object? v) {
    final Map<String, dynamic> m = asMap(v);
    return m['lat'] is num && m['lng'] is num ? LatLng((m['lat'] as num).toDouble(), (m['lng'] as num).toDouble()) : null;
  }

  /// _drop is where the order goes: the server's drop point, else the chosen place.
  static LatLng? _drop(Map<String, dynamic> track, Place? place) => _point(track['drop']) ?? (place == null ? null : LatLng(place.lat, place.lng));

  /// _markers are the drop, the store until pickup, and the rider once they are on the way.
  static List<MapMarker> _markers(Map<String, dynamic> track, String status, Place? place) {
    final LatLng? drop = _drop(track, place);
    final LatLng? pickup = _point(track['pickup']);
    final LatLng? rider = _point(track['location']);
    final bool onTheWay = status == 'picked_up' || status == 'arriving';
    return <MapMarker>[
      if (drop != null) MapMarker(at: drop, kind: MapMarkerKind.drop),
      if (pickup != null && !onTheWay && status != 'delivered') MapMarker(at: pickup, kind: MapMarkerKind.pickup),
      if (rider != null && onTheWay)
        MapMarker(at: rider, kind: MapMarkerKind.rider, heading: (asMap(track['location'])['heading'] as num?)?.toDouble() ?? 0),
    ];
  }

  /// _mapWords describes the map for screen readers.
  static String _mapWords(Map<String, dynamic> track, Place? place) {
    final LatLng? drop = _drop(track, place);
    final LatLng? rider = _point(track['location']);
    if (drop == null || rider == null) {
      return tr('Map of your delivery. Waiting for the rider position.');
    }
    final int m = _metres(rider, drop);
    return tr('Map of your delivery. Rider is {m} away.', {'m': formatDistance(m)});
  }

  /// _metres is the straight distance between two points.
  static int _metres(LatLng a, LatLng b) {
    const double earth = 6371000;
    final double lat0 = a.latitude * math.pi / 180;
    final double east = (b.longitude - a.longitude) * math.pi / 180 * earth * math.cos(lat0);
    final double north = (b.latitude - a.latitude) * math.pi / 180 * earth;
    return math.sqrt(east * east + north * north).round();
  }

  /// _openChat opens the order chat with the rider (numbers are never shared).
  void _openChat(BuildContext context) {
    showHlSheet<void>(
      context,
      builder: (BuildContext c) => OrderChatSheet(
        api: ref.read(apiProvider),
        orderId: widget.orderId,
        me: 'customer',
        quickReplies: <String>[tr('I am at the gate'), tr('Please call on arrival'), tr('Leave with security')],
      ),
    );
  }
}

/// _RouteView draws the drop and the rider from real coordinates (north up, scaled to fit), when the
/// map is not set up.
class _RouteView extends StatelessWidget {
  /// Creates the view.
  const _RouteView({required this.track, required this.place});

  /// track is the server's tracking answer.
  final Map<String, dynamic> track;

  /// place is where the order is going.
  final Place? place;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final Map<String, dynamic> loc = asMap(track['location']);
    final LatLng? drop = _TrackingScreenState._drop(track, place);
    final bool hasRider = loc['lat'] is num && loc['lng'] is num && drop != null;
    // metres east and north of the customer, from the real coordinates.
    double east = 0;
    double north = 0;
    if (hasRider) {
      const double earth = 6371000;
      final double lat0 = drop.latitude * math.pi / 180;
      east = ((loc['lng'] as num).toDouble() - drop.longitude) * math.pi / 180 * earth * math.cos(lat0);
      north = ((loc['lat'] as num).toDouble() - drop.latitude) * math.pi / 180 * earth;
    }
    final int metres = math.sqrt(east * east + north * north).round();
    return Semantics(
      label: hasRider ? tr('Rider is {metres} away', {'metres': formatDistance(metres)}) : tr('Waiting for the rider position'),
      child: Container(
        decoration: BoxDecoration(color: t.colors.onStudio.withValues(alpha: 0.05), borderRadius: BorderRadius.circular(t.radius.lg)),
        child: CustomPaint(
          painter: _RoutePainter(
            east: east,
            north: north,
            heading: (loc['heading'] as num?)?.toDouble() ?? 0,
            hasRider: hasRider,
            grid: t.colors.onStudio.withValues(alpha: 0.08),
            line: t.colors.accent,
            home: t.colors.onStudio,
            rider: t.colors.accent,
          ),
          child: Align(
            alignment: Alignment.bottomRight,
            child: Padding(
              padding: EdgeInsets.all(t.space.md),
              child: Text(hasRider ? '${formatDistance(metres)} away' : tr('Rider not on the way yet'), style: t.type.label.copyWith(color: t.colors.onStudio)),
            ),
          ),
        ),
      ),
    );
  }
}

/// _RoutePainter draws the grid, home, the rider and a dashed line between.
class _RoutePainter extends CustomPainter {
  /// Creates the painter.
  _RoutePainter({required this.east, required this.north, required this.heading, required this.hasRider, required this.grid, required this.line, required this.home, required this.rider});

  /// east and north are the rider's offset from home in metres.
  final double east;

  /// north is the northward offset in metres.
  final double north;

  /// heading is the rider's heading in degrees (0 = north).
  final double heading;

  /// hasRider is false before a position is known.
  final bool hasRider;

  /// grid, line, home and rider are the colours.
  final Color grid;

  /// line is the route colour.
  final Color line;

  /// home is the home pin colour.
  final Color home;

  /// rider is the rider dot colour.
  final Color rider;

  @override
  void paint(Canvas canvas, Size size) {
    final Paint g = Paint()
      ..color = grid
      ..strokeWidth = 1;
    for (double x = 0; x < size.width; x += 28) {
      canvas.drawLine(Offset(x, 0), Offset(x, size.height), g);
    }
    for (double y = 0; y < size.height; y += 28) {
      canvas.drawLine(Offset(0, y), Offset(size.width, y), g);
    }
    final Offset centre = Offset(size.width / 2, size.height / 2);
    canvas.drawCircle(centre, 10, Paint()..color = home);
    canvas.drawCircle(centre, 18, Paint()..color = home.withValues(alpha: 0.15));
    if (!hasRider) {
      return;
    }
    // Scale so the rider sits inside the box whatever the distance.
    final double far = math.max(east.abs() / (size.width / 2 - 24), north.abs() / (size.height / 2 - 24));
    final double scale = far <= 0 ? 1 : 1 / math.max(far, 1e-6);
    final Offset at = centre + Offset(east * scale, -north * scale);
    final Paint dash = Paint()
      ..color = line
      ..strokeWidth = 3
      ..strokeCap = StrokeCap.round;
    const int steps = 18;
    for (int i = 0; i < steps; i += 2) {
      canvas.drawLine(Offset.lerp(at, centre, i / steps)!, Offset.lerp(at, centre, (i + 1) / steps)!, dash);
    }
    canvas.drawCircle(at, 14, Paint()..color = rider.withValues(alpha: 0.25));
    canvas.drawCircle(at, 8, Paint()..color = rider);
    final double a = heading * math.pi / 180;
    final Offset tip = at + Offset(math.sin(a), -math.cos(a)) * 20;
    canvas.drawLine(at, tip, dash);
  }

  @override
  bool shouldRepaint(_RoutePainter old) => old.east != east || old.north != north || old.heading != heading || old.hasRider != hasRider;
}
