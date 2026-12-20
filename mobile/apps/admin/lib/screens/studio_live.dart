// The Studio's live phone: the real customer app, running. It is the same code the customer app
// ships (header, top tabs, bottom bar, scrolling, carousels, steppers, taps that open product and
// store pages), talking to the same server, with one difference: the page being edited is shown
// from the editor's draft instead of the published copy, so every change appears in the running
// app at once. Nothing here changes the customer app; it is only hosted inside the console.

import 'package:flutter/gestures.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:hl_customer/main.dart' show CustomerApp;
import 'package:hl_customer/screens/home.dart' show screenProvider, storeScreenProvider;
import 'package:hl_customer/state.dart' show Place, PlaceController, placeProvider, servicesProvider;
import 'package:hl_customer/ui/sdui_scope.dart' show sduiRepoProvider;
import 'package:hl_kit/hl_kit.dart';

import '../platform/store.dart';
import '../ui.dart' show words;
import 'studio_custom.dart' show legoName;

/// studioPhoneWidths are the phone sizes the editor can show.
const List<double> studioPhoneWidths = <double>[360, 390, 412];

/// _studioPlace is where the preview phone pretends to be (central Pune), like the server preview.
/// StudioSpot is the city the Studio shows the app for (chosen by hand in the Studio).
class StudioSpot {
  /// Creates a spot.
  const StudioSpot(this.cityId, this.name, this.lat, this.lng);

  /// cityId is the city (0 before one is chosen).
  final int cityId;

  /// name is the city's name.
  final String name;

  /// lat and lng are the middle of the city's areas.
  final double lat, lng;
}

/// studioSpot is where the Studio phone, previews and lego pictures are for. Changing it restarts
/// the phone there, so real items, shops and prices are that city's.
final ValueNotifier<StudioSpot> studioSpot = ValueNotifier<StudioSpot>(const StudioSpot(0, 'Pune', 18.5204, 73.8567));

/// spotOf reads a city from GET /v1/admin/studio/cities.
StudioSpot spotOf(Map<String, dynamic> c) {
  double n(Object? v) => v is num ? v.toDouble() : double.tryParse('$v') ?? 0;
  return StudioSpot(asInt(c['id']), asString(c['name']), n(c['lat']), n(c['lng']));
}

/// pickStudioCity is the city the Studio opens in: the one chosen last on this device, else the
/// city with the most selling shops (never a nearly empty test area).
Map<String, dynamic>? pickStudioCity(List<Map<String, dynamic>> cities) {
  if (cities.isEmpty) {
    return null;
  }
  final int last = int.tryParse(readStored('studio.city') ?? '') ?? 0;
  for (final Map<String, dynamic> c in cities) {
    if (asInt(c['id']) == last) {
      return c;
    }
  }
  final List<Map<String, dynamic>> byShops = List<Map<String, dynamic>>.of(cities)..sort((Map<String, dynamic> a, Map<String, dynamic> b) => asInt(b['shops']).compareTo(asInt(a['shops'])));
  return byShops.first;
}

/// rememberStudioCity keeps the chosen city for next time.
void rememberStudioCity(int id) => writeStored('studio.city', '$id');

/// studioPlace is [studioSpot] as an SDUI place.
SduiPlace get studioPlace => SduiPlace(studioSpot.value.lat, studioSpot.value.lng);

class _StudioPlaceController extends PlaceController {
  @override
  Place? build() => Place(lat: studioSpot.value.lat, lng: studioSpot.value.lng, label: studioSpot.value.name, detail: 'Studio location', addressId: '');
}

/// baseSlug is the page a city copy belongs to: "home:city3" → "home". Apps always ask for the
/// main slug; the server hands each city its copy.
String baseSlug(String slug) => slug.replaceFirst(RegExp(r':city[0-9]+$'), '');

/// startRouteFor is where the running app opens for a page: home for the home page and the tab
/// list, a service page for "v/…", a store page for a store's page, otherwise the campaign page.
String startRouteFor({required String slug, required String scope}) {
  slug = baseSlug(slug);
  if (scope.isNotEmpty && scope != 'GLOBAL') {
    return '/store/${Uri.encodeComponent(scope)}';
  }
  if (slug.isEmpty || slug == 'home' || slug == 'app_top_tabs' || slug == 'shell') {
    return '/home';
  }
  if (slug.startsWith('v/')) {
    return '/service/${slug.substring(2)}';
  }
  if (slug == splashSlug) {
    return '/splash-view';
  }
  return '/p/$slug';
}

/// studioScreens are the customer app's screens the Studio phone can open, in the order a customer
/// meets them. "{product}", "{store}" and "{category}" become real ids.
const List<(String, String)> studioScreens = <(String, String)>[
  ('This page', ''),
  ('Splash screen (stays, to edit)', '/splash-view'),
  ('App start (plays through)', '/'),
  ('Welcome', '/welcome'),
  ('Sign in', '/signin'),
  ('Choose location', '/location'),
  ('Home', '/home'),
  ('Categories tab', '/explore'),
  ('Chat tab', '/chat'),
  ('Offers tab', '/deals'),
  ('Cart tab', '/cart'),
  ('Search', '/search'),
  ('Category page', '/category/{category}'),
  ('Shop page', '/store/{store}'),
  ('Product page', '/product/{product}'),
  ('Cart page', '/basket'),
  ('Order again', '/again'),
  ('My orders', '/orders'),
  ('Account', '/account'),
  ('Wishlist', '/wishlist'),
  ('Notifications', '/notifications'),
  ('Addresses', '/addresses'),
  ('Coins', '/coins'),
  ('Refer a friend', '/refer'),
  ('Help & support', '/support'),
  ('Subscriptions', '/subscriptions'),
  ('Refunds', '/refunds'),
  ('Community', '/community'),
  ('Prescriptions', '/prescriptions'),
  ('Scrap pickup', '/scrap'),
];

/// StudioLivePhone runs the customer app inside a phone frame and shows [draft] for [slug].
class StudioLivePhone extends StatefulWidget {
  /// Creates the phone. [apiBase] is the server the console uses.
  const StudioLivePhone({
    super.key,
    required this.apiBase,
    required this.slug,
    required this.scope,
    required this.draft,
    this.width = 390,
    this.route,
    this.picking = false,
    this.onPick,
    this.focusId,
    this.selectedId,
    this.frameless = false,
    this.onDrop,
    this.onResize,
    this.onResizeBlock,
    this.selectedLego = '',
    this.zoom,
  });

  /// apiBase is the server address.
  final String apiBase;

  /// slug and scope name the page being edited.
  final String slug, scope;

  /// draft is the server's preview of the unsaved page (null until the first preview comes back).
  final Map<String, dynamic>? draft;

  /// width is the phone's width in points (the height follows a 19.5:9 phone).
  final double width;

  /// route is the app screen to open (null: the edited page).
  final String? route;

  /// picking is true when a click on the phone picks a block instead of using the app.
  final bool picking;

  /// onPick gets the id and type of the block clicked while [picking], and for a custom section
  /// the position of the lego piece clicked inside it ('' for none).
  final void Function(String id, String type, String lego)? onPick;

  /// focusId is a block to scroll into view once it appears (a lego just added).
  final String? focusId;

  /// selectedId is the block outlined as chosen.
  final String? selectedId;

  /// frameless fills the space with the app and no phone frame (the Studio app on a phone).
  final bool frameless;

  /// onDrop takes a lego dragged onto the phone: [blockId] is the block it was dropped on ('' for
  /// none: the end of the page), [after] says whether it goes below that block, and [lego] is the
  /// piece under the mouse inside a block made of pieces ('' for none).
  final void Function(Object data, String blockId, bool after, String lego)? onDrop;

  /// onResize takes a size dragged with the handles of the chosen piece (in the app's points;
  /// height null when only the width was dragged).
  final void Function(String blockId, String lego, double width, double? height)? onResize;

  /// onResizeBlock takes a whole block dragged bigger or smaller with its handles: how many times
  /// its old height and width the new ones are (the Studio snaps it to the block's own sizes).
  final void Function(String blockId, double heightTimes, double widthTimes)? onResizeBlock;

  /// selectedLego is the chosen piece inside the chosen block ('' for the whole block).
  final String selectedLego;

  /// zoom draws the phone at this size (1 is real size) with the page scrolling to show all of it;
  /// null fits the whole phone in the space.
  final double? zoom;

  @override
  State<StudioLivePhone> createState() => _StudioLivePhoneState();
}

class _StudioLivePhoneState extends State<StudioLivePhone> {
  late HlServices _services;
  late ProviderContainer _container;

  /// _draft is the screen the app is given for the edited page.
  SduiScreen? _draft;

  /// _knobMoved is how far a size knob has been dragged, and _knobStart the piece's size when the
  /// drag began (kept here: the phone redraws while dragging).
  Offset _knobMoved = Offset.zero;
  Size _knobStart = Size.zero;

  /// _run changes to restart the app (a new key builds a fresh app at the start route).
  int _run = 0;

  /// _host is the app's box inside the frame; _stack the box the outlines are drawn in.
  final GlobalKey _host = GlobalKey(), _stack = GlobalKey();

  /// _hover is the block under the mouse while picking (rect in _stack's space and its words).
  (Rect, String)? _hover;

  /// _selected is the outline of the chosen block (or piece).
  Rect? _selected;

  /// _selBox is the chosen piece's box in the app (for its handles); _selPath its place.
  RenderBox? _selBox;
  String _selPath = '';

  /// _sizing is the outline while a handle is dragged, and its words (like 240 × 120).
  (Rect, String)? _sizing;

  @override
  void initState() {
    super.initState();
    _draft = _parse(widget.draft);
    _start();
    _previewSlot();
  }

  SduiScreen? _parse(Map<String, dynamic>? j) {
    if (j == null) {
      return null;
    }
    try {
      return SduiScreen.fromJson(j);
    } on Object {
      return null;
    }
  }

  /// _slot is true when the edited doc is a slot (its key starts with "slot:").
  bool get _slot => baseSlug(widget.slug).startsWith('slot:');

  void _previewSlot() {
    final SduiScreen? d = _draft;
    if (_slot && d != null) {
      _container.read(sduiRepoProvider).slotPreviews[baseSlug(widget.slug)] = d;
    }
  }

  void _start() {
    // HlServices makes its strings the current ones; keep the console's and put them back after.
    final HlStrings console = HlStrings.current;
    final HlConfig config = HlConfig(app: HlApp.customer, apiBase: widget.apiBase, appVersion: '9.9.9');
    final TokenStore tokens = TokenStore(app: 'studio-live', box: MemorySecretBox());
    _services = HlServices(
      config: config,
      tokens: tokens,
      api: HlApi(config: config, tokens: tokens),
      cache: MemoryCache(),
      tier: DeviceTier.high,
      liveUpdates: false,
    );
    HlStrings.current = console;
    _container = ProviderContainer(
      overrides: [
        servicesProvider.overrideWithValue(_services),
        placeProvider.overrideWith(_StudioPlaceController.new),
        screenProvider.overrideWith((Ref ref, String slug) async {
          final SduiScreen? d = _draft;
          final bool global = widget.scope.isEmpty || widget.scope == 'GLOBAL';
          if (d != null && global && slug == baseSlug(widget.slug)) {
            return d;
          }
          return ref.watch(sduiRepoProvider).screen(slug, studioPlace);
        }),
        storeScreenProvider.overrideWith((Ref ref, String storeId) async {
          final SduiScreen? d = _draft;
          if (d != null && storeId == widget.scope) {
            return d;
          }
          return ref.watch(sduiRepoProvider).screen('home', studioPlace, storeId: storeId);
        }),
      ],
    );
  }

  @override
  void didUpdateWidget(StudioLivePhone old) {
    super.didUpdateWidget(old);
    if (old.route != widget.route) {
      _run++;
    }
    if (widget.focusId != null && widget.focusId != old.focusId) {
      _scrollTo(widget.focusId!, 0);
    }
    if (widget.selectedId != old.selectedId || widget.selectedLego != old.selectedLego) {
      _refreshOutlines();
      _syncOverlay();
    }
    if (old.apiBase != widget.apiBase || old.slug != widget.slug || old.scope != widget.scope) {
      _container.dispose();
      _services.dispose();
      _draft = _parse(widget.draft);
      _start();
      _previewSlot();
      _run++;
      return;
    }
    if (!identical(old.draft, widget.draft)) {
      final SduiScreen? next = _parse(widget.draft);
      if (next != null && _slot) {
        // A slot draft (like Product photos) shows wherever the app asks for that slot; the app
        // restarts on the screen it was on so the slot is asked again.
        _draft = next;
        _previewSlot();
        _run++;
        return;
      }
      if (next != null) {
        _draft = next;
        Future<void>.delayed(const Duration(milliseconds: 600), () {
          _refreshOutlines();
          _syncOverlay();
        });
        // The running app swaps in the new draft where it stands (scroll and tab stay).
        if (widget.scope.isEmpty || widget.scope == 'GLOBAL') {
          _container.invalidate(screenProvider(baseSlug(widget.slug)));
        } else {
          _container.invalidate(storeScreenProvider(widget.scope));
        }
      }
    }
  }

  /// _blocks lists the Studio blocks now drawn in the app with their boxes.
  List<(SduiBlock, RenderBox, Element)> _blocks() {
    final List<(SduiBlock, RenderBox, Element)> out = <(SduiBlock, RenderBox, Element)>[];
    final BuildContext? c = _host.currentContext;
    if (c == null) {
      return out;
    }
    void visit(Element e) {
      final Widget w = e.widget;
      final SduiBlock? b = switch (w) {
        final SduiBlockView v => v.block,
        // A popup or tip opened over the page is its block too, so its pieces can be picked.
        final StudioPopupCard p => p.group.first,
        final StudioTip t => t.group.first,
        _ => null,
      };
      if (b != null) {
        final RenderObject? ro = e.renderObject;
        if (ro is RenderBox && ro.attached && ro.hasSize) {
          out.add((b, ro, e));
        }
      }
      e.visitChildren(visit);
    }

    (c as Element).visitChildren(visit);
    return out;
  }

  /// _rectIn turns a box into a rectangle in the outline layer's space.
  Rect? _rectIn(RenderBox b) {
    final RenderBox? stack = _stack.currentContext?.findRenderObject() as RenderBox?;
    if (stack == null) {
      return null;
    }
    final Offset a = stack.globalToLocal(b.localToGlobal(Offset.zero)), z = stack.globalToLocal(b.localToGlobal(b.size.bottomRight(Offset.zero)));
    return Rect.fromPoints(a, z).intersect(Offset.zero & stack.size);
  }

  /// _legoAt is the smallest lego piece under the point inside [block]'s box: its path, box and
  /// kind; null when there is none (a block not made of pieces).
  (String, RenderBox, String)? _legoAt(Offset global, RenderBox block) {
    (String, RenderBox, String)? best;
    double area = double.infinity;
    void visit(Element e) {
      final Widget w = e.widget;
      if (w is Lego && w.path.isNotEmpty) {
        final RenderObject? ro = e.renderObject;
        if (ro is RenderBox && ro.attached && ro.hasSize) {
          final Rect r = Rect.fromPoints(ro.localToGlobal(Offset.zero), ro.localToGlobal(ro.size.bottomRight(Offset.zero)));
          if (r.contains(global) && r.width * r.height < area) {
            best = (w.path, ro, asString(w.node['kind']));
            area = r.width * r.height;
          }
        }
      }
      e.visitChildren(visit);
    }

    for (final (SduiBlock _, RenderBox box, Element el) in _blocks()) {
      if (identical(box, block)) {
        el.visitChildren(visit);
      }
    }
    return best;
  }

  /// _blockAt is the smallest Studio block under the point (global coordinates).
  (SduiBlock, RenderBox)? _blockAt(Offset global) {
    final List<(SduiBlock, RenderBox, Element)> all = _blocks();
    (SduiBlock, RenderBox)? smallest(Iterable<(SduiBlock, RenderBox, Element)> from) {
      (SduiBlock, RenderBox)? best;
      double area = double.infinity;
      for (final (SduiBlock b, RenderBox box, Element _) in from) {
        final Rect r = Rect.fromPoints(box.localToGlobal(Offset.zero), box.localToGlobal(box.size.bottomRight(Offset.zero)));
        final double a = r.width * r.height;
        if (r.contains(global) && a < area) {
          best = (b, box);
          area = a;
        }
      }
      return best;
    }

    // An open popup or tip sits over the page: it wins when the mouse is on it; anywhere else the
    // page's own blocks are picked as usual (a small tip must not hide the rest of the page).
    return smallest(<(SduiBlock, RenderBox, Element)>[
          for (final (SduiBlock, RenderBox, Element) x in all)
            if (x.$3.widget is StudioPopupCard || x.$3.widget is StudioTip) x,
        ]) ??
        smallest(all);
  }

  /// _scrollAt is the innermost scrolling list under the point in [axis].
  ScrollPosition? _scrollAt(Offset global, Axis axis) {
    final BuildContext? c = _host.currentContext;
    if (c == null) {
      return null;
    }
    ScrollPosition? best;
    double area = double.infinity;
    void visit(Element e) {
      if (e is StatefulElement && e.state is ScrollableState) {
        final ScrollableState st = e.state as ScrollableState;
        final RenderObject? ro = e.renderObject;
        if (st.position.axis == axis && ro is RenderBox && ro.attached && ro.hasSize) {
          final Offset o = ro.localToGlobal(Offset.zero);
          final Rect r = Rect.fromPoints(o, ro.localToGlobal(ro.size.bottomRight(Offset.zero)));
          if (r.contains(global) && r.width * r.height < area) {
            best = st.position;
            area = r.width * r.height;
          }
        }
      }
      e.visitChildren(visit);
    }

    (c as Element).visitChildren(visit);
    return best;
  }

  void _scrollBy(Offset global, double dy, {Axis axis = Axis.vertical}) {
    final ScrollPosition? p = _scrollAt(global, axis);
    if (p != null && p.hasContentDimensions) {
      p.jumpTo((p.pixels + dy).clamp(p.minScrollExtent, p.maxScrollExtent));
      _refreshOutlines();
    }
  }

  /// _scrollTo brings block [id] into view once the app has drawn it (tries for about 3 seconds).
  void _scrollTo(String id, int tries) {
    WidgetsBinding.instance.addPostFrameCallback((_) async {
      if (!mounted) {
        return;
      }
      for (final (SduiBlock b, RenderBox _, Element e) in _blocks()) {
        if (b.id == id) {
          await Scrollable.ensureVisible(e, duration: const Duration(milliseconds: 350), alignment: 0.15);
          _refreshOutlines();
          return;
        }
      }
      if (tries < 30) {
        await Future<void>.delayed(const Duration(milliseconds: 100));
        _scrollTo(id, tries + 1);
      }
    });
  }

  /// _refreshOutlines redraws the chosen block's outline after a scroll or an update.
  void _refreshOutlines() {
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted) {
        return;
      }
      Rect? sel;
      RenderBox? selBox;
      String selPath = '';
      for (final (SduiBlock b, RenderBox box, Element el) in _blocks()) {
        if (b.id == widget.selectedId) {
          sel = _rectIn(box);
          selBox = box;
          final String want = widget.selectedLego;
          if (want.isNotEmpty) {
            void visit(Element e) {
              final Widget w = e.widget;
              if (w is Lego && w.path == want && e.renderObject is RenderBox && (e.renderObject! as RenderBox).hasSize) {
                selBox = e.renderObject! as RenderBox;
                return;
              }
              e.visitChildren(visit);
            }

            final RenderBox blockBox = box;
            selBox = null;
            el.visitChildren(visit);
            if (selBox != null) {
              sel = _rectIn(selBox!);
              selPath = want;
            } else {
              selBox = blockBox;
            }
          }
        }
      }
      setState(() {
        _selected = sel;
        _selBox = selBox;
        _selPath = selPath;
        _hover = null;
      });
    });
  }

  Widget _outline(Rect r, Color c, {String? label, bool filled = false}) {
    final HlThemeData hl = context.hl;
    return Positioned.fromRect(
      rect: r,
      child: IgnorePointer(
        child: Container(
          decoration: BoxDecoration(
            border: Border.all(color: c, width: 2),
            color: filled ? c.withValues(alpha: 0.08) : null,
            borderRadius: BorderRadius.circular(8),
          ),
          alignment: Alignment.topLeft,
          child: label == null
              ? null
              : Container(
                  padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
                  decoration: BoxDecoration(
                    color: c,
                    borderRadius: const BorderRadius.only(bottomRight: Radius.circular(8)),
                  ),
                  child: Text(
                    label,
                    style: hl.type.caption.copyWith(color: Colors.white, fontWeight: FontWeight.w700),
                  ),
                ),
        ),
      ),
    );
  }

  // ---- Handles on the chosen piece: drag the grip to move it, drag a side or the corner to size it.

  List<Widget> _handles(BuildContext context) {
    final Rect? r = _selected;
    final RenderBox? box = _selBox;
    if (!widget.picking || r == null || box == null || !box.attached || (widget.selectedId ?? '').isEmpty) {
      return const <Widget>[];
    }
    if (_selPath.isEmpty || _selPath == 'r') {
      return _blockHandles(r, box);
    }
    if (widget.onResize == null) {
      return const <Widget>[];
    }
    final String blockId = widget.selectedId ?? '';
    // The phone may be drawn smaller or bigger than the app's points.
    final double scale = box.size.width <= 0 ? 1 : r.width / box.size.width;
    const Color ink = Color(0xFF5558F0);
    Widget knob(double size, {double radius = 4}) => Container(
      width: size,
      height: size,
      decoration: BoxDecoration(
        color: Colors.white,
        border: Border.all(color: ink, width: 2),
        borderRadius: BorderRadius.circular(radius),
      ),
    );
    Widget sizer({required double left, required double top, required MouseCursor cursor, required bool w, required bool h, required String tip}) {
      return Positioned(
        left: left - 7,
        top: top - 7,
        child: Tooltip(
          message: tip,
          child: MouseRegion(
            cursor: cursor,
            child: GestureDetector(
              behavior: HitTestBehavior.opaque,
              onPanStart: (_) {
                _knobStart = box.hasSize ? box.size : Size.zero;
                _knobMoved = Offset.zero;
              },
              onPanUpdate: (DragUpdateDetails d) {
                _knobMoved += d.delta;
                final double nw = (_knobStart.width + (w ? _knobMoved.dx / scale : 0)).clamp(16, 600);
                final double nh = (_knobStart.height + (h ? _knobMoved.dy / scale : 0)).clamp(4, 600);
                setState(() => _sizing = (Rect.fromLTWH(r.left, r.top, nw * scale, nh * scale), '${nw.round()} × ${nh.round()}'));
              },
              onPanEnd: (_) {
                final double nw = (_knobStart.width + (w ? _knobMoved.dx / scale : 0)).clamp(16, 600);
                final double nh = (_knobStart.height + (h ? _knobMoved.dy / scale : 0)).clamp(4, 600);
                setState(() => _sizing = null);
                widget.onResize!(blockId, _selPath, nw, h ? nh : null);
              },
              child: knob(14),
            ),
          ),
        ),
      );
    }

    return <Widget>[
      // Move: drag this grip onto another piece or box.
      Positioned(
        left: r.left,
        top: r.top - 26 < 0 ? r.top : r.top - 26,
        child: Draggable<(String, String)>(
          dragAnchorStrategy: pointerDragAnchorStrategy,
          data: (blockId, _selPath),
          feedback: Material(
            color: Colors.transparent,
            child: Container(
              padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 6),
              decoration: BoxDecoration(color: ink, borderRadius: BorderRadius.circular(14)),
              child: const Text(
                'Moving: drop on a box or after a piece',
                style: TextStyle(color: Colors.white, fontWeight: FontWeight.w700, fontSize: 12),
              ),
            ),
          ),
          child: Tooltip(
            message: 'Drag to move this piece',
            child: MouseRegion(
              cursor: SystemMouseCursors.grab,
              child: Container(
                padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
                decoration: BoxDecoration(color: ink, borderRadius: BorderRadius.circular(10)),
                child: const Row(
                  mainAxisSize: MainAxisSize.min,
                  children: <Widget>[
                    Icon(FluentIcons.arrow_move_20_regular, size: 14, color: Colors.white),
                    SizedBox(width: 4),
                    Text(
                      'Move',
                      style: TextStyle(color: Colors.white, fontSize: 11, fontWeight: FontWeight.w700),
                    ),
                  ],
                ),
              ),
            ),
          ),
        ),
      ),
      sizer(left: r.right, top: r.center.dy, cursor: SystemMouseCursors.resizeLeftRight, w: true, h: false, tip: 'Drag to change the width'),
      sizer(left: r.center.dx, top: r.bottom, cursor: SystemMouseCursors.resizeUpDown, w: false, h: true, tip: 'Drag to change the height'),
      sizer(left: r.right, top: r.bottom, cursor: SystemMouseCursors.resizeUpLeftDownRight, w: true, h: true, tip: 'Drag to change the size'),
    ];
  }

  /// _blockHandles are the handles of a whole chosen block: a grip to drag it above or below
  /// another block, and knobs to drag it taller, shorter, wider or narrower (it snaps to the
  /// block's own sizes, like Short / Medium / Tall or the number of cards in a row).
  List<Widget> _blockHandles(Rect r, RenderBox box) {
    final String blockId = widget.selectedId ?? '';
    const Color ink = Color(0xFF5558F0);
    final List<Widget> out = <Widget>[];
    if (widget.onDrop != null) {
      out.add(
        Positioned(
          left: r.left + 4,
          top: r.top + 4,
          child: Draggable<(String, String)>(
            dragAnchorStrategy: pointerDragAnchorStrategy,
            data: (blockId, ''),
            feedback: Material(
              color: Colors.transparent,
              child: Container(
                padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 6),
                decoration: BoxDecoration(color: ink, borderRadius: BorderRadius.circular(14)),
                child: const Text(
                  'Moving the block: drop it above or below another',
                  style: TextStyle(color: Colors.white, fontWeight: FontWeight.w700, fontSize: 12),
                ),
              ),
            ),
            child: Tooltip(
              message: 'Drag to move this block up or down the page',
              child: MouseRegion(
                cursor: SystemMouseCursors.grab,
                child: Container(
                  padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
                  decoration: BoxDecoration(color: ink, borderRadius: BorderRadius.circular(10)),
                  child: const Row(
                    mainAxisSize: MainAxisSize.min,
                    children: <Widget>[
                      Icon(FluentIcons.arrow_move_20_regular, size: 14, color: Colors.white),
                      SizedBox(width: 4),
                      Text(
                        'Move block',
                        style: TextStyle(color: Colors.white, fontSize: 11, fontWeight: FontWeight.w700),
                      ),
                    ],
                  ),
                ),
              ),
            ),
          ),
        ),
      );
    }
    if (widget.onResizeBlock == null) {
      return out;
    }
    Widget sizer({required double left, required double top, required MouseCursor cursor, required bool w, required bool h, required String tip}) {
      // How far the knob moved is kept on the phone's state: the phone redraws while dragging.
      (double, double) times() => (
        h ? ((r.height + _knobMoved.dy) / r.height).clamp(0.2, 5.0) : 1.0,
        w ? ((r.width + _knobMoved.dx) / r.width).clamp(0.2, 5.0) : 1.0,
      );
      return Positioned(
        left: left - 7,
        top: top - 7,
        child: Tooltip(
          message: tip,
          child: MouseRegion(
            cursor: cursor,
            child: GestureDetector(
              behavior: HitTestBehavior.opaque,
              onPanStart: (_) => _knobMoved = Offset.zero,
              onPanUpdate: (DragUpdateDetails d) {
                _knobMoved += d.delta;
                final (double th, double tw) = times();
                setState(() => _sizing = (Rect.fromLTWH(r.left, r.top, r.width * tw, r.height * th), th > 1.12 || tw > 1.12 ? 'Bigger' : (th < 0.88 || tw < 0.88 ? 'Smaller' : 'Same size')));
              },
              onPanEnd: (_) {
                final (double th, double tw) = times();
                setState(() => _sizing = null);
                widget.onResizeBlock!(blockId, th, tw);
              },
              child: Container(
                width: 14,
                height: 14,
                decoration: BoxDecoration(
                  color: Colors.white,
                  border: Border.all(color: ink, width: 2),
                  borderRadius: BorderRadius.circular(4),
                ),
              ),
            ),
          ),
        ),
      );
    }

    out.addAll(<Widget>[
      sizer(left: r.center.dx, top: r.bottom, cursor: SystemMouseCursors.resizeUpDown, w: false, h: true, tip: 'Drag down to make it taller, up to make it shorter'),
      sizer(left: r.right - 8, top: r.center.dy, cursor: SystemMouseCursors.resizeLeftRight, w: true, h: false, tip: 'Drag left for smaller cards (more in a row), right for bigger ones'),
      sizer(left: r.right - 8, top: r.bottom, cursor: SystemMouseCursors.resizeUpLeftDownRight, w: true, h: true, tip: 'Drag to make it bigger or smaller'),
    ]);
    return out;
  }

  // ---- A chosen popup or tip opens on the phone, so its pieces can be seen and picked.

  /// _shownOverlay names the popup or tip open on the phone (its id and settings), '' for none.
  String _shownOverlay = '';
  NavigatorState? _overlayNav;

  void _syncOverlay() {
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted) {
        return;
      }
      final SduiScreen? d = _draft;
      SduiBlock? want;
      for (final SduiBlock b in d?.blocks ?? const <SduiBlock>[]) {
        if (b.id == widget.selectedId && isOverlayBlock(b)) {
          want = b;
        }
      }
      final String key = want == null ? '' : '${want.id}:${want.props.toString().hashCode}';
      if (key == _shownOverlay) {
        return;
      }
      if (_shownOverlay.isNotEmpty && (_overlayNav?.mounted ?? false)) {
        _overlayNav!.pop();
      }
      _shownOverlay = '';
      _overlayNav = null;
      if (want == null || d == null) {
        return;
      }
      // Any page block's place inside the app has the app's navigator and Studio host.
      BuildContext? inside;
      void visit(Element e) {
        if (inside != null) {
          return;
        }
        if (e.widget is SduiBlockView) {
          inside = e;
          return;
        }
        e.visitChildren(visit);
      }

      final BuildContext? host = _host.currentContext;
      if (host != null) {
        (host as Element).visitChildren(visit);
      }
      final BuildContext? at = inside;
      if (at == null) {
        return;
      }
      _shownOverlay = key;
      _overlayNav = Navigator.of(appNavigatorContext(at));
      final SduiBlock b = want;
      void closed(Object? _) {
        if (mounted && _shownOverlay == key) {
          _shownOverlay = '';
          _overlayNav = null;
        }
      }

      if (b.str('variant') == 'popup') {
        showStudioPopup(at, <SduiBlock>[b], hydrated: d.hydrated).then(closed);
      } else {
        final SduiHost? sh = SduiHost.maybeOf(at);
        showGeneralDialog<void>(
          context: appNavigatorContext(at),
          useRootNavigator: false,
          barrierDismissible: true,
          barrierLabel: 'Close',
          barrierColor: Colors.black12,
          pageBuilder: (BuildContext ctx, _, _) {
            final Widget tip = Align(
              alignment: Alignment.bottomCenter,
              child: Padding(
                padding: const EdgeInsets.fromLTRB(16, 0, 16, 90),
                child: Material(
                  type: MaterialType.transparency,
                  child: StudioTip(group: <SduiBlock>[b], hydrated: d.hydrated, onClose: () => Navigator.of(ctx).pop()),
                ),
              ),
            );
            return sh == null ? tip : sh.copyWith(child: tip);
          },
        ).then(closed);
      }
      Future<void>.delayed(const Duration(milliseconds: 450), _refreshOutlines);
    });
  }

  @override
  void dispose() {
    _container.dispose();
    _services.dispose();
    _zoomScroll.dispose();
    super.dispose();
  }

  /// _dropLine is where a dragged lego would land: the line's (or box's) rectangle, its words, and
  /// whether it is a whole box (dropping inside a piece) rather than a line.
  (Rect, String, bool)? _dropLine;
  (String, bool, String) _dropSpot = ('', true, '');

  void _dragOver(Offset global, {bool blockOnly = false}) {
    final (SduiBlock, RenderBox)? hit = _blockAt(global);
    if (hit == null) {
      setState(() {
        _dropSpot = ('', true, '');
        _dropLine = null;
      });
      return;
    }
    final Rect? r = _rectIn(hit.$2);
    final Offset local = hit.$2.globalToLocal(global);
    final bool after = local.dy > hit.$2.size.height / 2;
    // Over a piece of a block made of pieces: inside it when it holds pieces, else after it.
    final (String, RenderBox, String)? lego = blockOnly ? null : _legoAt(global, hit.$2);
    if (lego != null) {
      final Rect? lr = _rectIn(lego.$2);
      final String name = legoName(lego.$1, hit.$1);
      final bool inside = lego.$1 == 'r' || _holders.contains(lego.$3);
      setState(() {
        _dropSpot = (hit.$1.id, after, lego.$1);
        _dropLine = lr == null ? null : (inside ? (lr, 'Drop: inside $name', true) : (Rect.fromLTWH(lr.left, lr.bottom - 3, lr.width, 6), 'Drop: after $name', false));
      });
      return;
    }
    setState(() {
      _dropSpot = (hit.$1.id, after, '');
      _dropLine = r == null ? null : (Rect.fromLTWH(r.left, (after ? r.bottom : r.top) - 3, r.width, 6), after ? 'Drop: below ${words(hit.$1.type)}' : 'Drop: above ${words(hit.$1.type)}', false);
    });
  }

  /// _holders are the pieces that hold other pieces (a drop goes inside them).
  static const Set<String> _holders = <String>{'container', 'product_card', 'category_tile', 'shop_card', 'brand_logo', 'product_rail', 'grid', 'pager', 'list', 'picture'};

  Widget _dropTarget(Widget child) {
    if (widget.onDrop == null) {
      return child;
    }
    return DragTarget<Object>(
      onWillAcceptWithDetails: (_) => true,
      onMove: (DragTargetDetails<Object> d) {
        final Object data = d.data;
        _dragOver(d.offset, blockOnly: data is (String, String) && data.$2.isEmpty);
      },
      onLeave: (_) => setState(() => _dropLine = null),
      onAcceptWithDetails: (DragTargetDetails<Object> d) {
        final (String id, bool after, String lego) = _dropSpot;
        setState(() => _dropLine = null);
        widget.onDrop!(d.data, id, after, lego);
      },
      builder: (BuildContext c, List<Object?> over, List<dynamic> _) => Stack(
        children: <Widget>[
          Positioned.fill(child: child),
          if (over.isNotEmpty && _dropLine == null)
            Positioned(
              left: 0,
              right: 0,
              bottom: 12,
              child: Center(
                child: Container(
                  padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 6),
                  decoration: BoxDecoration(color: const Color(0xFF5558F0), borderRadius: BorderRadius.circular(20)),
                  child: Text(
                    'Drop: at the end of the page',
                    style: c.hl.type.caption.copyWith(color: Colors.white, fontWeight: FontWeight.w700),
                  ),
                ),
              ),
            ),
          if (over.isNotEmpty && _dropLine != null && _dropLine!.$3)
            Positioned.fromRect(
              rect: _dropLine!.$1,
              child: IgnorePointer(
                child: Container(
                  alignment: Alignment.topLeft,
                  decoration: BoxDecoration(
                    color: const Color(0xFF5558F0).withValues(alpha: 0.10),
                    border: Border.all(color: const Color(0xFF5558F0), width: 2),
                    borderRadius: BorderRadius.circular(8),
                  ),
                  child: Container(
                    padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 2),
                    decoration: const BoxDecoration(
                      color: Color(0xFF5558F0),
                      borderRadius: BorderRadius.only(bottomRight: Radius.circular(8)),
                    ),
                    child: Text(
                      _dropLine!.$2,
                      style: c.hl.type.caption.copyWith(color: Colors.white, fontWeight: FontWeight.w700),
                    ),
                  ),
                ),
              ),
            ),
          if (over.isNotEmpty && _dropLine != null && !_dropLine!.$3)
            Positioned.fromRect(
              rect: _dropLine!.$1,
              child: IgnorePointer(
                child: OverflowBox(
                  maxHeight: 40,
                  alignment: Alignment.topLeft,
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    mainAxisSize: MainAxisSize.min,
                    children: <Widget>[
                      Container(
                        height: 6,
                        decoration: BoxDecoration(
                          gradient: const LinearGradient(colors: HlBrand.header),
                          borderRadius: BorderRadius.circular(3),
                        ),
                      ),
                      Container(
                        margin: const EdgeInsets.only(top: 2, left: 8),
                        padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 2),
                        decoration: BoxDecoration(color: const Color(0xFF5558F0), borderRadius: BorderRadius.circular(10)),
                        child: Text(
                          _dropLine!.$2,
                          style: c.hl.type.caption.copyWith(color: Colors.white, fontWeight: FontWeight.w700),
                        ),
                      ),
                    ],
                  ),
                ),
              ),
            ),
        ],
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final double w = widget.width, h = w * 19.5 / 9;
    final HlThemeData hl = context.hl;
    if (widget.selectedId == null && _selected != null) {
      _selected = null;
    }
    final double? z = widget.frameless ? null : widget.zoom;
    final Widget phone = _dropTarget(
      Stack(
        key: _stack,
        children: <Widget>[
          Positioned.fill(child: _frame(context, hl, w, h)),
          if (_selected != null) _outline(_selected!, const Color(0xFF5558F0), filled: true),
          if (widget.picking)
            Positioned.fill(
              child: MouseRegion(
                cursor: SystemMouseCursors.click,
                onExit: (_) => setState(() => _hover = null),
                onHover: (PointerHoverEvent e) {
                  final (SduiBlock, RenderBox)? hit = _blockAt(e.position);
                  final (String, RenderBox, String)? lego = hit == null ? null : _legoAt(e.position, hit.$2);
                  final Rect? r = hit == null ? null : _rectIn(lego?.$2 ?? hit.$2);
                  setState(() => _hover = r == null ? null : (r, lego != null ? 'Lego · ${legoName(lego.$1, hit!.$1)}' : '${hit!.$1.id} · ${words(hit.$1.type)}'));
                },
                child: Listener(
                  behavior: HitTestBehavior.opaque,
                  onPointerSignal: (PointerSignalEvent e) {
                    if (e is PointerScrollEvent) {
                      final bool sideways = e.scrollDelta.dx.abs() > e.scrollDelta.dy.abs();
                      _scrollBy(e.position, sideways ? e.scrollDelta.dx : e.scrollDelta.dy, axis: sideways ? Axis.horizontal : Axis.vertical);
                    }
                  },
                  child: GestureDetector(
                    behavior: HitTestBehavior.opaque,
                    onVerticalDragUpdate: (DragUpdateDetails d) => _scrollBy(d.globalPosition, -d.delta.dy),
                    onHorizontalDragUpdate: (DragUpdateDetails d) => _scrollBy(d.globalPosition, -d.delta.dx, axis: Axis.horizontal),
                    onTapUp: (TapUpDetails d) {
                      final (SduiBlock, RenderBox)? hit = _blockAt(d.globalPosition);
                      if (hit != null) {
                        final (String, RenderBox, String)? lego = _legoAt(d.globalPosition, hit.$2);
                        setState(() {
                          _selected = _rectIn(lego?.$2 ?? hit.$2);
                          _selBox = lego?.$2 ?? hit.$2;
                          _selPath = lego?.$1 ?? '';
                        });
                        widget.onPick?.call(hit.$1.id, hit.$1.type, lego?.$1 ?? '');
                      } else {
                        widget.onPick?.call('', '', '');
                      }
                    },
                  ),
                ),
              ),
            ),
          if (widget.picking && _hover != null) _outline(_hover!.$1, const Color(0xFF6367FF), label: _hover!.$2),
          if (_sizing != null) _outline(_sizing!.$1, const Color(0xFF5558F0), label: _sizing!.$2),
          ..._handles(context),
        ],
      ),
    );
    if (z == null) {
      return phone;
    }
    // Zoomed: the phone is bigger than the space, so the page scrolls (scroll beside the phone, or
    // drag the bar on the right) while the mouse wheel over the phone still scrolls the app.
    return Scrollbar(
      controller: _zoomScroll,
      thumbVisibility: true,
      child: SingleChildScrollView(
        controller: _zoomScroll,
        child: Center(
          child: SizedBox(width: (w + 10) * z, height: (h + 10) * z, child: phone),
        ),
      ),
    );
  }

  final ScrollController _zoomScroll = ScrollController();

  Widget _app() => KeyedSubtree(
    key: _host,
    child: UncontrolledProviderScope(
      container: _container,
      // While editing, ads don't pop up by themselves; choosing one opens it.
      child: StudioQuiet(
        quiet: widget.picking,
        child: CustomerApp(
          key: ValueKey<int>(_run),
          services: _services,
          start: (widget.route == null || widget.route!.isEmpty) ? startRouteFor(slug: widget.slug, scope: widget.scope) : widget.route!,
        ),
      ),
    ),
  );

  Widget _frame(BuildContext context, HlThemeData hl, double w, double h) {
    if (widget.frameless) {
      return _app();
    }
    return Column(
      children: <Widget>[
        Expanded(
          child: FittedBox(
            fit: BoxFit.contain,
            child: Container(
              width: w + 10,
              height: h + 10,
              padding: const EdgeInsets.all(5),
              decoration: BoxDecoration(
                color: const Color(0xFF1A1A2E),
                borderRadius: BorderRadius.circular(42),
                boxShadow: <BoxShadow>[BoxShadow(color: hl.colors.accent.withValues(alpha: 0.18), blurRadius: 24, offset: const Offset(0, 8))],
              ),
              child: ClipRRect(
                borderRadius: BorderRadius.circular(38),
                child: SizedBox(
                  width: w,
                  height: h,
                  child: MediaQuery(
                    data: MediaQuery.of(context)
                        .copyWith(size: Size(w, h), padding: const EdgeInsets.only(top: 24, bottom: 12), viewPadding: const EdgeInsets.only(top: 24, bottom: 12), devicePixelRatio: 3),
                    child: _app(),
                  ),
                ),
              ),
            ),
          ),
        ),
      ],
    );
  }
}
