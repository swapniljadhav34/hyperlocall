// Live tracking (MILESTONE2_DESIGN 4.8). A brand gradient header (back, the status, the arrival
// chip, help), the map, then a white sheet: the four-step bar (placed, packed, on the way,
// delivered), the rider card, the delivery code, the seller and the tracking slot. The deck card
// morphs into the header (Hero "deck-<id>"). The map is MapLibre over our own OpenStreetMap PMTiles
// on R2 (light style): the drop,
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

import '../router.dart';
import '../state.dart';
import '../ui/common.dart';
import 'help.dart';

/// barSteps are the four steps of the tracking bar, and the order statuses each one covers.
List<(String, Set<String>)> get barSteps => <(String, Set<String>)>[
      (tr('Placed'), <String>{'placed', 'accepted'}),
      (tr('Packed'), <String>{'packing', 'ready', 'assigned'}),
      (tr('On the way'), <String>{'picked_up', 'arriving'}),
      (tr('Delivered'), <String>{'delivered', 'rated', 'settled'}),
    ];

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
    ref.read(servicesProvider).mapStyle.style('light').then((String? style) {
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
        // With no rider position yet, "last updated" is when we last heard from the server.
        _track = <String, dynamic>{'last_updated': DateTime.now().toIso8601String(), ...both[0]};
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
    final int at = barSteps.indexWhere(((String, Set<String>) s) => s.$2.contains(status));
    final Map<String, dynamic> pilot = asMap(track['pilot']);
    final int? eta = track['eta_minutes'] is num ? asInt(track['eta_minutes']) : null;
    final Place? place = ref.watch(placeProvider);
    final HlColors c = t.colors;
    final double top = MediaQuery.paddingOf(context).top;
    final BoxDecoration card = BoxDecoration(color: c.surface, borderRadius: BorderRadius.circular(18), border: Border.all(color: c.isNight ? c.raised : HlBrand.lavenderLine));
    return Scaffold(
      backgroundColor: c.canvas,
      body: ListView(
        padding: EdgeInsets.only(bottom: MediaQuery.paddingOf(context).bottom + 28),
        children: <Widget>[
          // The header: back, what is happening, when it arrives, and help.
          Hero(
            tag: 'deck-${widget.orderId}',
            child: Material(
              type: MaterialType.transparency,
              child: Container(
                padding: EdgeInsets.fromLTRB(4, top + 4, 8, 16),
                decoration: const BoxDecoration(gradient: LinearGradient(begin: Alignment.topLeft, end: Alignment.bottomRight, colors: HlBrand.header)),
                child: Row(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                  HlIconButton(icon: FluentIcons.arrow_left_24_regular, label: tr('Back'), dark: true, onPressed: () => goBack(context, 'track')),
                  const SizedBox(width: 2),
                  Expanded(
                    child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                      const SizedBox(height: 6),
                      Text(statusWords(status), maxLines: 2, style: const TextStyle(color: Colors.white, fontSize: 20, fontWeight: FontWeight.w900, letterSpacing: -0.3)),
                      Text('#${asString(order['code'])}', style: TextStyle(color: Colors.white.withValues(alpha: 0.8), fontSize: 12.5)),
                      // No chip until the server has an estimate (a bare "…" says nothing).
                      if (status != 'delivered' && eta != null) ...<Widget>[
                        const SizedBox(height: 8),
                        Container(
                          padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 6),
                          decoration: BoxDecoration(color: Colors.white, borderRadius: BorderRadius.circular(20)),
                          child: Row(mainAxisSize: MainAxisSize.min, children: <Widget>[
                            const Icon(FluentIcons.flash_24_filled, color: HlBrand.headerEnd, size: 16),
                            const SizedBox(width: 4),
                            Text(eta <= 1 ? tr('Arriving now') : tr('Arriving in {n} mins', {'n': '$eta'}),
                                style: const TextStyle(color: HlBrand.headerEnd, fontWeight: FontWeight.w900, fontSize: 14)),
                          ]),
                        ),
                      ],
                    ]),
                  ),
                  MascotView(pose: mascotPoseForStatus(status), size: 72, motion: status == 'delivered' ? MascotMotion.bounce : MascotMotion.float),
                ]),
              ),
            ),
          ),
          // Quick actions under the header.
          Padding(
            padding: const EdgeInsets.fromLTRB(12, 10, 12, 0),
            child: Row(children: <Widget>[
              _Pill(icon: FluentIcons.chat_help_24_regular, label: tr('Help'), onTap: () => context.push('/support?order=${widget.orderId}')),
              const SizedBox(width: 8),
              _Pill(icon: FluentIcons.receipt_24_regular, label: tr('Details'), onTap: () => context.push('/order/${widget.orderId}')),
              const SizedBox(width: 8),
              _Pill(
                icon: FluentIcons.share_24_regular,
                label: tr('Share'),
                onTap: () async {
                  try {
                    final Map<String, dynamic> out = await ref.read(apiProvider).post('/v1/share', body: <String, dynamic>{'kind': 'order', 'id': widget.orderId});
                    if (context.mounted) {
                      await shareText(context, tr('Track my HyperLocall order live: {link}', {'link': '${ref.read(servicesProvider).config.apiBase}${asString(out['link'])}'}));
                    }
                  } catch (e) {
                    if (context.mounted) {
                      showHlToast(context, errorText(e), error: true);
                    }
                  }
                },
              ),
              const Spacer(),
              _Pill(icon: FluentIcons.alert_urgent_24_regular, label: tr('SOS'), danger: true, onTap: () => raiseSos(context, ref, widget.orderId)),
            ]),
          ),
          Padding(
            padding: const EdgeInsets.fromLTRB(12, 10, 12, 0),
            child: ClipRRect(
              borderRadius: BorderRadius.circular(20),
              child: SizedBox(
                height: 280,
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
          ),
          Padding(
            padding: const EdgeInsets.fromLTRB(16, 4, 16, 0),
            child: Text(
              tr('Last updated {track}', {'track': whenText(track['last_updated'] ?? asMap(track['location'])['updated_at'])}),
              style: TextStyle(color: c.muted, fontSize: 11.5),
            ),
          ),
          // The four steps.
          Container(
            margin: const EdgeInsets.fromLTRB(12, 12, 12, 0),
            padding: const EdgeInsets.fromLTRB(8, 14, 8, 12),
            decoration: card,
            child: _StepBar(at: at),
          ),
          if (pilot.isNotEmpty)
            Container(
              margin: const EdgeInsets.fromLTRB(12, 12, 12, 0),
              padding: const EdgeInsets.fromLTRB(10, 10, 10, 10),
              decoration: card,
              child: Row(children: <Widget>[
                Container(
                  width: 56,
                  height: 56,
                  decoration: const BoxDecoration(color: HlBrand.lavender, shape: BoxShape.circle),
                  child: const MascotView(pose: MascotPose.scooterRide, size: 52, motion: MascotMotion.still),
                ),
                const SizedBox(width: 12),
                Expanded(
                  child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                    Text(asString(pilot['first_name'], tr('Your rider')), style: TextStyle(color: c.ink, fontWeight: FontWeight.w900, fontSize: 16)),
                    Text(vehicleWords(asString(pilot['vehicle'])), style: TextStyle(color: c.muted, fontSize: 12.5)),
                  ]),
                ),
                if (_callable.contains(status)) ...<Widget>[
                  _RoundAction(icon: FluentIcons.call_24_filled, label: tr('Call the rider'), onTap: () => _call(context)),
                  const SizedBox(width: 8),
                ],
                _RoundAction(icon: FluentIcons.chat_24_filled, label: tr('Message the rider'), onTap: () => _openChat(context)),
              ]),
            ),
          if (asString(order['delivery_code']).isNotEmpty && status != 'delivered')
            Container(
              margin: const EdgeInsets.fromLTRB(12, 12, 12, 0),
              padding: const EdgeInsets.all(14),
              decoration: card,
              child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                Text(tr('Delivery code'), style: TextStyle(color: c.ink, fontWeight: FontWeight.w900, fontSize: 15)),
                Text(tr('Share it only when you have your order in hand.'), style: TextStyle(color: c.muted, fontSize: 12.5)),
                const SizedBox(height: 8),
                RevealStrip(code: asString(order['delivery_code']), ink: c.ink),
              ]),
            ),
          Padding(
            padding: const EdgeInsets.fromLTRB(16, 14, 16, 0),
            child: SellerLine(seller: asString(order['seller_name']), store: asString(order['store_name'])),
          ),
          SlotView(
            slotKey: 'slot:tracking:bottom_card',
            slotContext: <String, dynamic>{'order_id': widget.orderId},
            padding: const EdgeInsets.fromLTRB(0, 12, 0, 0),
          ),
        ],
      ),
    );
  }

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
      if (rider != null && onTheWay) MapMarker(at: rider, kind: MapMarkerKind.rider, heading: (asMap(track['location'])['heading'] as num?)?.toDouble() ?? 0),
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
    final Widget paint = _paint(context, east, north, hasRider, loc, metres);
    return Semantics(
      label: hasRider ? tr('Rider is {metres} away', {'metres': formatDistance(metres)}) : tr('Waiting for the rider position'),
      child: Container(
        decoration: BoxDecoration(color: t.colors.isNight ? t.colors.raised : HlBrand.lavender, borderRadius: BorderRadius.circular(t.radius.lg)),
        child: LayoutBuilder(
          builder: (BuildContext _, BoxConstraints box) {
            final Size size = Size(box.maxWidth, box.maxHeight);
            final Offset at = _RoutePainter.riderAt(size, east, north);
            final double a = ((loc['heading'] as num?)?.toDouble() ?? 0) * math.pi / 180;
            return Stack(clipBehavior: Clip.none, children: <Widget>[
              Positioned.fill(child: paint),
              // The rider is the mascot on the scooter, facing the way they ride.
              if (hasRider)
                AnimatedPositioned(
                  duration: const Duration(milliseconds: 900),
                  curve: Curves.easeInOut,
                  left: at.dx - 34,
                  top: at.dy - 58,
                  child: Transform.flip(
                    flipX: math.sin(a) < 0,
                    child: const MascotView(pose: MascotPose.scooterRide, size: 68, motion: MascotMotion.float, loop: true),
                  ),
                ),
            ]);
          },
        ),
      ),
    );
  }
}

/// _RouteViewPaint is the painted part of the route view (kept apart so the mascot can sit above it).
extension on _RouteView {
  Widget _paint(BuildContext context, double east, double north, bool hasRider, Map<String, dynamic> loc, int metres) {
    final HlThemeData t = context.hl;
    return CustomPaint(
          painter: _RoutePainter(
            east: east,
            north: north,
            heading: (loc['heading'] as num?)?.toDouble() ?? 0,
            hasRider: hasRider,
            grid: HlBrand.lavenderLine,
            line: HlBrand.headerEnd,
            home: t.colors.ink,
            rider: HlBrand.headerEnd,
          ),
          child: Align(
            alignment: Alignment.bottomRight,
            child: Padding(
              padding: EdgeInsets.all(t.space.md),
              child: Text(
                hasRider
                    ? tr('Rider is {metres} away', {'metres': formatDistance(metres)})
                    // Picked up but no fresh position: say we are waiting, not that the rider has not left.
                    : (const <String>{'picked_up', 'arriving'}.contains(asString(track['status']))
                          ? tr('Waiting for the rider position')
                          : tr('Rider not on the way yet')),
                style: t.type.label.copyWith(color: t.colors.ink),
              ),
            ),
          ),
        );
  }
}

/// _RoutePainter draws the grid, home, the rider and a dashed line between.
class _RoutePainter extends CustomPainter {
  /// Creates the painter.
  _RoutePainter({
    required this.east,
    required this.north,
    required this.heading,
    required this.hasRider,
    required this.grid,
    required this.line,
    required this.home,
    required this.rider,
  });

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

  /// riderAt is where the rider sits in a box of [size], scaled so it stays inside whatever the distance.
  static Offset riderAt(Size size, double east, double north) {
    final Offset centre = Offset(size.width / 2, size.height / 2);
    final double far = math.max(east.abs() / (size.width / 2 - 40), north.abs() / (size.height / 2 - 40));
    final double scale = far <= 0 ? 1 : 1 / math.max(far, 1e-6);
    return centre + Offset(east * scale, -north * scale);
  }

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
    final Offset at = riderAt(size, east, north);
    final Paint dash = Paint()
      ..color = line
      ..strokeWidth = 3
      ..strokeCap = StrokeCap.round;
    const int steps = 18;
    for (int i = 0; i < steps; i += 2) {
      canvas.drawLine(Offset.lerp(at, centre, i / steps)!, Offset.lerp(at, centre, (i + 1) / steps)!, dash);
    }
    // A soft shadow under the mascot rider (drawn above this painter).
    canvas.drawOval(Rect.fromCenter(center: at + const Offset(0, 6), width: 44, height: 12), Paint()..color = rider.withValues(alpha: 0.28));
  }

  @override
  bool shouldRepaint(_RoutePainter old) => old.east != east || old.north != north || old.heading != heading || old.hasRider != hasRider;
}

/// _StepBar is the four-step line: done steps ticked, the current one ringed with its icon.
class _StepBar extends StatelessWidget {
  const _StepBar({required this.at});
  final int at;

  static const List<IconData> _icons = <IconData>[
    FluentIcons.receipt_24_filled,
    FluentIcons.box_24_filled,
    FluentIcons.vehicle_motorcycle_24_filled,
    FluentIcons.home_24_filled,
  ];

  @override
  Widget build(BuildContext context) {
    final HlColors c = context.hl.colors;
    final List<(String, Set<String>)> steps = barSteps;
    return Semantics(
      label: at < 0 ? '' : tr('Step {n} of {total}: {name}', {'n': '${at + 1}', 'total': '${steps.length}', 'name': steps[at].$1}),
      child: ExcludeSemantics(
        child: Row(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
          for (int i = 0; i < steps.length; i++) ...<Widget>[
            Expanded(
              child: Column(children: <Widget>[
                Row(children: <Widget>[
                  Expanded(child: i == 0 ? const SizedBox() : _line(c, i <= at)),
                  _dot(c, i),
                  Expanded(child: i == steps.length - 1 ? const SizedBox() : _line(c, i < at)),
                ]),
                const SizedBox(height: 6),
                Text(steps[i].$1,
                    textAlign: TextAlign.center,
                    style: TextStyle(
                      color: i == at ? HlBrand.headerEnd : (i < at ? c.ink : c.muted),
                      fontSize: 12,
                      fontWeight: i == at ? FontWeight.w900 : FontWeight.w600,
                    )),
              ]),
            ),
          ],
        ]),
      ),
    );
  }

  Widget _line(HlColors c, bool done) => Container(
        height: 3,
        decoration: BoxDecoration(
          gradient: done ? const LinearGradient(colors: HlBrand.header) : null,
          color: done ? null : HlBrand.lavenderLine,
          borderRadius: BorderRadius.circular(2),
        ),
      );

  Widget _dot(HlColors c, int i) {
    if (i < at) {
      return Container(
        width: 26,
        height: 26,
        decoration: const BoxDecoration(color: HlBrand.saveGreen, shape: BoxShape.circle),
        child: const Icon(FluentIcons.checkmark_24_filled, color: Colors.white, size: 15),
      );
    }
    if (i == at) {
      return Container(
        width: 36,
        height: 36,
        padding: const EdgeInsets.all(3),
        decoration: BoxDecoration(shape: BoxShape.circle, border: Border.all(color: HlBrand.headerEnd.withValues(alpha: 0.35), width: 3)),
        child: Container(
          decoration: const BoxDecoration(gradient: LinearGradient(colors: HlBrand.header), shape: BoxShape.circle),
          child: Icon(_icons[i], color: Colors.white, size: 15),
        ),
      );
    }
    return Container(
      width: 22,
      height: 22,
      decoration: BoxDecoration(shape: BoxShape.circle, border: Border.all(color: HlBrand.lavenderLine, width: 2), color: c.surface),
    );
  }
}

/// _Pill is a small outlined action under the header.
class _Pill extends StatelessWidget {
  const _Pill({required this.icon, required this.label, required this.onTap, this.danger = false});
  final IconData icon;
  final String label;
  final VoidCallback onTap;
  final bool danger;

  @override
  Widget build(BuildContext context) {
    final HlColors c = context.hl.colors;
    final Color ink = danger ? c.danger : HlBrand.headerEnd;
    return Semantics(
      button: true,
      label: label,
      child: Pressable(
        onTap: onTap,
        child: Container(
          padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 7),
          decoration: BoxDecoration(color: c.surface, borderRadius: BorderRadius.circular(20), border: Border.all(color: danger ? c.danger.withValues(alpha: 0.4) : HlBrand.lavenderLine)),
          child: Row(mainAxisSize: MainAxisSize.min, children: <Widget>[
            Icon(icon, size: 16, color: ink),
            const SizedBox(width: 5),
            Text(label, style: TextStyle(color: ink, fontWeight: FontWeight.w800, fontSize: 12.5)),
          ]),
        ),
      ),
    );
  }
}

/// _RoundAction is a round gradient button (call, message).
class _RoundAction extends StatelessWidget {
  const _RoundAction({required this.icon, required this.label, required this.onTap});
  final IconData icon;
  final String label;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) => Semantics(
        button: true,
        label: label,
        child: Pressable(
          onTap: onTap,
          child: Container(
            width: 44,
            height: 44,
            decoration: const BoxDecoration(gradient: LinearGradient(colors: HlBrand.header), shape: BoxShape.circle),
            child: Icon(icon, color: Colors.white, size: 20),
          ),
        ),
      );
}
