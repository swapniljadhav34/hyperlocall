// Custom section ("Build your own"): a block the Studio team, or a shop, builds from legos.
// props.root is one tree of legos. Every lego is an object that can sit inside any other one, and
// every lego takes the same style settings: size (width, height), padding, margin, background
// (colour, a gradient of two colours, or a picture with a dark overlay), border, corner, shadow and
// words colour.
//
// Items: the section's data_ref is its own list. A row, grid, sliding banner, list or card can load
// its own list too (its data_ref); the screen brings those under the section's "parts", keyed by
// lego path, and a lego whose list is missing loads it itself. A row, grid, sliding banner or list
// holding one Product card (or Category tile, Shop card, Brand logo) repeats that card for every
// item; the card's parts (Item photo, Item name, Price, Add button…) draw that item.
//
// Unknown legos draw nothing, so an older app skips a piece it doesn't know instead of breaking.

import 'dart:async';
import 'dart:ui' as ui;

import 'package:fluentui_system_icons/fluentui_system_icons.dart';
import 'package:flutter/material.dart';
import 'package:flutter/scheduler.dart' show Ticker;

import '../api/api_client.dart';
import '../api/models.dart';
import '../core/money.dart';
import '../i18n/strings.dart';
import '../mascot/add_to_cart_fx.dart';
import '../mascot/mascot_view.dart';
import '../motion/pressable.dart';
import '../theme/hl_theme.dart';
import '../widgets/hl_media.dart';
import 'glass_tile.dart';
import 'motion_pager.dart';
import 'product_card.dart';
import 'sdui_blocks.dart' show StoreTile, cardWidthFor;
import 'sdui_host.dart';
import 'sdui_models.dart';
import 'sdui_popups.dart' show StudioQuiet;
import 'studio_motion.dart';

List<Object?> _asList(Object? v) => v is List ? v : const <Object?>[];

/// legoKinds are the pieces a custom section is made of (the server's LegoKinds).
const List<String> legoKinds = <String>[
  'container', 'text', 'picture', 'button', 'product_card', 'product_rail', 'grid', 'pager', 'list', 'tabs', 'search', 'input', //
  'chips', 'spacer', 'mascot', 'badge', 'divider', 'timer', 'category_tile', 'shop_card', 'brand_logo', //
  'item_photo', 'item_name', 'item_pack', 'item_price', 'item_mrp', 'item_discount', 'add_button',
];

/// legoItemKinds are the legos that draw one item (a product, shop, category or brand); one of them
/// alone inside a row, grid, sliding banner or list is repeated for every item of the list.
const List<String> legoItemKinds = <String>['product_card', 'category_tile', 'shop_card', 'brand_logo'];

/// legoWidths are the snap widths of a lego ("fit" and "fill" follow the content and the space).
const Map<String, double> legoWidths = <String, double>{'s': 120, 'm': 164, 'l': 220};

/// legoIcons are the small icons a button or badge may carry.
const Map<String, IconData> legoIcons = <String, IconData>{
  'cart': FluentIcons.cart_24_regular,
  'arrow': FluentIcons.arrow_right_24_regular,
  'star': FluentIcons.star_24_filled,
  'heart': FluentIcons.heart_24_filled,
  'gift': FluentIcons.gift_24_regular,
  'fire': FluentIcons.fire_24_filled,
  'clock': FluentIcons.clock_24_regular,
  'tag': FluentIcons.tag_24_regular,
  'bolt': FluentIcons.flash_24_filled,
  'check': FluentIcons.checkmark_24_regular,
  'search': FluentIcons.search_24_regular,
  'location': FluentIcons.location_24_regular,
};

/// LegoSection draws a custom section.
class LegoSection extends StatelessWidget {
  /// Creates a custom section.
  const LegoSection({super.key, required this.block, required this.data});

  /// block is the Studio block (props.root holds the legos).
  final SduiBlock block;

  /// data is the block's real items (and its legos' own lists under parts).
  final Hydration data;

  @override
  Widget build(BuildContext context) {
    final Map<String, dynamic> root = asMap(block.props['root']);
    if (root.isEmpty) {
      return const SizedBox.shrink();
    }
    // No space of its own: every gap is the owner's (margins and padding on the pieces).
    return Lego(node: root, block: block, data: data, path: 'r');
  }
}

/// LegoScope is what a lego inherits from the legos around it: the item a card's parts draw, the
/// list the nearest lego loaded, and the words colour of the box it sits in.
class LegoScope extends InheritedWidget {
  /// Creates a scope.
  const LegoScope({super.key, this.item, this.ink, this.data, required super.child});

  /// item is a ProductCard, SduiService, SduiStore, SduiTile or SduiBrand (null outside a card).
  final Object? item;

  /// ink is the words colour set on a box around.
  final Color? ink;

  /// data is the nearest lego's own list (null: the section's list).
  final Hydration? data;

  /// of is the nearest scope, if any.
  static LegoScope? of(BuildContext context) => context.dependOnInheritedWidgetOfExactType<LegoScope>();

  @override
  bool updateShouldNotify(LegoScope old) => old.item != item || old.ink != ink || old.data != data;
}

/// Lego draws one lego and the legos inside it.
class Lego extends StatelessWidget {
  /// Creates one lego.
  const Lego({super.key, required this.node, required this.block, required this.data, this.inRow = false, this.path = '', this.edge, this.cell = false, this.overlaid = false});

  /// node is the lego's settings.
  final Map<String, dynamic> node;

  /// block is the section it belongs to.
  final SduiBlock block;

  /// data is the section's real items.
  final Hydration data;

  /// inRow is true inside an "across" box or a row (pieces keep their own width).
  final bool inRow;

  /// path is where the lego sits in the section ("r", "r.0", "r.2.t1.0" for tab 2's first lego);
  /// the Studio uses it to open the exact piece that was tapped.
  final String path;

  /// edge is the side margin when the lego sets none (16 on the page, 0 inside a box or a row).
  final double? edge;

  /// cell is true inside a grid cell or a slide: the lego fills it whatever width it asks for.
  final bool cell;

  /// overlaid is true when the lego is drawn on top of the lego it sits in (its "over" spot);
  /// such a lego draws nothing in the normal flow.
  final bool overlaid;

  /// over is where this lego sits on top of the lego it is in ('' for in the normal flow).
  static String overOf(Map<String, dynamic> n) => asString(n['over']);

  double get _edge => edge ?? (inRow ? 0 : 16);
  String get _kind => asString(node['kind']);
  String _s(String k, [String fallback = '']) => asString(node[k], fallback);
  int _n(String k, int fallback) => asInt(node[k], fallback);
  bool _has(String k) => node[k] != null;
  String _text(String k) => legoText(node[k]);
  SduiAction? get _action => SduiAction.fromJson(node['action']);
  List<Map<String, dynamic>> _list(String k) => <Map<String, dynamic>>[for (final Object? it in _asList(node[k])) asMap(it)];

  @override
  Widget build(BuildContext context) {
    if (node['hidden'] == true || (overOf(node).isNotEmpty && !overlaid)) {
      return const SizedBox.shrink();
    }
    final Map<String, dynamic> ref = asMap(node['data_ref']);
    if (ref.isEmpty) {
      return _draw(context);
    }
    // The scope is read here, while this lego builds, never later from inside the loader.
    final LegoScope? sc = LegoScope.of(context);
    Widget withList(Hydration h) => LegoScope(
      item: sc?.item,
      ink: sc?.ink,
      data: h,
      child: Builder(builder: _draw),
    );
    final Hydration? part = data.parts[path];
    if (part != null) {
      return withList(part);
    }
    return _LegoLoad(ref: ref, builder: withList);
  }

  /// _listHere is the list this lego shows: its own, else the nearest lego's, else the section's.
  Hydration _listHere(BuildContext context) => LegoScope.of(context)?.data ?? data;

  /// _draw draws the lego, then the legos set to sit on top of it at their spots.
  Widget _draw(BuildContext context) {
    final String motion = _s('motion');
    final Widget drawn = _drawWithTops(context);
    return motion.isEmpty || motion == 'none' ? drawn : StudioMotion(kind: motion, child: drawn);
  }

  Widget _drawWithTops(BuildContext context) {
    final Widget own = _drawOwn(context);
    final List<(int, Map<String, dynamic>)> tops = <(int, Map<String, dynamic>)>[
      for (final (int i, Map<String, dynamic> c) in _list('children').indexed)
        if (overOf(c).isNotEmpty && c['hidden'] != true) (i, c),
    ];
    if (tops.isEmpty) {
      return own;
    }
    final EdgeInsets m = _sides('margin', EdgeInsets.symmetric(horizontal: _kind == 'container' && !_isBox ? 0 : _edge));
    return Stack(
      fit: StackFit.passthrough,
      clipBehavior: Clip.none,
      children: <Widget>[
        own,
        for (final (int i, Map<String, dynamic> c) in tops)
          Positioned.fill(
            child: Padding(
              padding: m + const EdgeInsets.all(6),
              child: Align(
                alignment: switch (overOf(c)) {
                  'top_left' => Alignment.topLeft,
                  'top' => Alignment.topCenter,
                  'top_right' => Alignment.topRight,
                  'bottom_left' => Alignment.bottomLeft,
                  'bottom' => Alignment.bottomCenter,
                  'bottom_right' => Alignment.bottomRight,
                  _ => Alignment.center,
                },
                child: Lego(node: c, block: block, data: data, path: '$path.$i', edge: 0, inRow: true, overlaid: true),
              ),
            ),
          ),
      ],
    );
  }

  Widget _drawOwn(BuildContext context) {
    return switch (_kind) {
      'container' => _container(context),
      'text' => _textLego(context),
      'picture' => _picture(context),
      'button' => _button(context),
      'product_card' || 'category_tile' || 'shop_card' || 'brand_logo' => _itemLego(context),
      'product_rail' => _rail(context),
      'grid' => _grid(context),
      'pager' => _pager(context),
      'list' => _listLego(context),
      'tabs' => _outer(
        context,
        _LegoTabs(node: node, block: block, data: data, path: path, edge: _isBox ? 0 : _edge),
        edge: _isBox ? _edge : 0,
      ),
      'search' => _search(context),
      'input' => _outer(context, _look(context, _LegoInput(node: node))),
      'chips' => _chips(context),
      'spacer' => SizedBox(height: _n('height', 12).toDouble(), width: _n('height', 12).toDouble()),
      'mascot' => _mascot(context),
      'badge' => _badge(context),
      'divider' => _divider(context),
      'timer' => _outer(context, _LegoTimer(node: node)),
      'tip' => _tip(context),
      'track' => _outer(
        context,
        _look(context, _LegoTrack(node: node, block: block, data: data, path: path, edge: _isBox ? 0 : _edge)),
        edge: _isBox ? _edge : 0,
      ),
      'item_photo' || 'item_name' || 'item_pack' || 'item_price' || 'item_mrp' || 'item_discount' || 'add_button' => _part(context),
      _ => const SizedBox.shrink(),
    };
  }

  // ---- Style: every lego's size, padding, margin, background, border, corner and shadow. ----

  /// _isBox is true when the lego draws a box of its own (a background, border, padding or shadow).
  bool get _isBox => _glass || _has('bg_color') || _has('bg_end_color') || node['bg_media'] is Map || _has('border_color') || _hasPad || (_s('shadow', 'none') != 'none');

  /// _glass is a frosted-glass box: it blurs what is behind it and lays a soft white veil over it.
  bool get _glass => node['glass'] == true;

  bool get _hasPad => _has('pad') || _has('pad_t') || _has('pad_r') || _has('pad_b') || _has('pad_l');

  EdgeInsets _sides(String base, EdgeInsets fallback) {
    if (!_has(base) && !_has('${base}_t') && !_has('${base}_r') && !_has('${base}_b') && !_has('${base}_l')) {
      return fallback;
    }
    final double all = _n(base, 0).toDouble();
    double side(String s) => _has('${base}_$s') ? _n('${base}_$s', 0).toDouble() : all;
    return EdgeInsets.fromLTRB(side('l'), side('t'), side('r'), side('b'));
  }

  /// _width is the snapped width ("full" and "fill" take the whole line; null follows the content).
  double? get _width {
    if (cell) {
      return null;
    }
    // A width dragged in the Studio (in points) wins over the snapped sizes.
    if (_has('w')) {
      return _n('w', 160).toDouble();
    }
    final String w = _s('width');
    if (w == 'full' || w == 'fill') {
      return double.infinity;
    }
    return legoWidths[w];
  }

  /// _shadow is the lego's shadow.
  List<BoxShadow>? get _shadow => switch (_s('shadow')) {
    'soft' => const <BoxShadow>[BoxShadow(color: Color(0x1F1B1530), blurRadius: 12, offset: Offset(0, 4))],
    'strong' => const <BoxShadow>[BoxShadow(color: Color(0x401B1530), blurRadius: 24, offset: Offset(0, 10))],
    _ => null,
  };

  /// _ink is the words colour here: the lego's own, else the box's around it.
  Color? _ink(BuildContext context) => legoColour(node['text_color']) ?? LegoScope.of(context)?.ink;

  /// _look draws the lego's box around [child]: padding, background, border, corner and shadow.
  /// The defaults are what the lego looks like when the owner set nothing.
  Widget _look(BuildContext context, Widget child, {Color? bg, Color? line, double corner = 0, EdgeInsets pad = EdgeInsets.zero, List<BoxShadow>? shadow}) {
    final Color? from = legoColour(node['bg_color']) ?? bg;
    final Color? to = legoColour(node['bg_end_color']);
    final Color? border = legoColour(node['border_color']) ?? line;
    final MediaView? picture = node['bg_media'] is Map ? MediaView.fromJson(node['bg_media']) : null;
    final double r = _has('corner') ? _n('corner', 0).toDouble() : corner;
    final List<BoxShadow>? sh = _has('shadow') ? _shadow : shadow;
    Widget body = Padding(padding: _sides('pad', pad), child: child);
    final Color? ink = legoColour(node['text_color']);
    if (ink != null) {
      final LegoScope? sc = LegoScope.of(context);
      body = LegoScope(item: sc?.item, data: sc?.data, ink: ink, child: body);
    }
    if (from == null && to == null && border == null && picture == null && sh == null && !_glass) {
      return body;
    }
    final Gradient? gradient = from != null && to != null
        ? LinearGradient(
            colors: <Color>[from, to],
            begin: switch (_s('bg_angle', 'diagonal')) {
              'down' => Alignment.topCenter,
              'across' => Alignment.centerLeft,
              _ => Alignment.topLeft,
            },
            end: switch (_s('bg_angle', 'diagonal')) {
              'down' => Alignment.bottomCenter,
              'across' => Alignment.centerRight,
              _ => Alignment.bottomRight,
            },
          )
        : null;
    if (picture != null) {
      final int dark = _n('bg_overlay', 0);
      final double blur = _n('bg_blur', 0).toDouble();
      final Widget photo = HlMedia(picture, fit: _s('bg_fit') == 'contain' ? BoxFit.contain : BoxFit.cover, large: true);
      body = Stack(
        children: <Widget>[
          Positioned.fill(child: blur > 0 ? ImageFiltered(imageFilter: ui.ImageFilter.blur(sigmaX: blur, sigmaY: blur), child: photo) : photo),
          if (dark > 0)
            Positioned.fill(
              child: ColoredBox(color: Colors.black.withValues(alpha: dark / 100)),
            ),
          body,
        ],
      );
    }
    final Widget box = Container(
      clipBehavior: picture != null || r > 0 ? Clip.antiAlias : Clip.none,
      decoration: BoxDecoration(
        color: gradient == null ? (from ?? to ?? (_glass ? Colors.white.withValues(alpha: 0.18) : null)) : null,
        gradient: gradient,
        borderRadius: BorderRadius.circular(r),
        border: border == null
            ? (_glass ? Border.all(color: Colors.white.withValues(alpha: 0.38)) : null)
            : Border.all(color: border, width: _has('border_width') ? _n('border_width', 1).toDouble() : 1),
        boxShadow: sh,
      ),
      child: body,
    );
    if (!_glass) {
      return box;
    }
    return ClipRRect(
      borderRadius: BorderRadius.circular(r),
      child: BackdropFilter(filter: ui.ImageFilter.blur(sigmaX: 14, sigmaY: 14), child: box),
    );
  }

  /// _outer places the lego: its tap, its snapped width and height, and its margin. [edge] is the
  /// side margin when none is set.
  Widget _outer(BuildContext context, Widget child, {double? edge, bool height = false, SduiAction? tap}) {
    Widget w = child;
    final SduiAction? a = tap ?? _action;
    if (a != null) {
      w = Pressable(onTap: () => runLegoAction(context, a), child: w);
    }
    final double? width = _width;
    if (height && _has('height')) {
      w = SizedBox(height: _n('height', 40).toDouble(), child: w);
    }
    if (width != null) {
      w = width.isInfinite
          ? SizedBox(width: double.infinity, child: w)
          : Align(
              alignment: Alignment.topLeft,
              widthFactor: 1,
              heightFactor: 1,
              child: SizedBox(width: width, child: w),
            );
    }
    if (width == null && fitsContent(node)) {
      w = Align(alignment: alignOf(node), widthFactor: 1, heightFactor: 1, child: w);
    }
    final double side = edge ?? _edge;
    final EdgeInsets m = _sides('margin', EdgeInsets.symmetric(horizontal: side));
    return m == EdgeInsets.zero ? w : Padding(padding: m, child: w);
  }

  /// fitsContent is true for the small pieces (badge, mascot, sale timer, discount, tip) that are
  /// only as wide as what they show unless a width is set.
  static bool fitsContent(Map<String, dynamic> n) => n['width'] == null && n['w'] == null && const <String>{'badge', 'mascot', 'timer', 'item_discount', 'tip'}.contains(asString(n['kind']));

  /// alignOf is where a fit-content piece sits on its line.
  static Alignment alignOf(Map<String, dynamic> n) => switch (asString(n['align'])) {
    'center' => Alignment.center,
    'end' => Alignment.centerRight,
    _ => Alignment.centerLeft,
  };

  /// _box is a lego's box and place together.
  Widget _box(BuildContext context, Widget child, {bool height = false}) => _outer(context, _look(context, child), height: height);

  // ---- Basics ----

  Widget _container(BuildContext context) {
    final bool across = _s('dir') == 'across';
    final double gap = _n('gap', 8).toDouble();
    final bool box = _isBox;
    // A plain box passes the page margin to its pieces; a coloured box keeps it outside itself.
    final double inner = box || across ? 0 : _edge;
    final List<Map<String, dynamic>> nodes = _list('children');
    final CrossAxisAlignment cross = switch (_s('align')) {
      'center' => CrossAxisAlignment.center,
      'end' => CrossAxisAlignment.end,
      _ => CrossAxisAlignment.stretch,
    };
    Widget body;
    if (across) {
      final bool fills = nodes.any((Map<String, dynamic> n) => asString(n['width']) == 'fill');
      final List<Widget> kids = <Widget>[
        for (final (int i, Map<String, dynamic> c) in nodes.indexed)
          if (overOf(c).isNotEmpty)
            const SizedBox.shrink()
          else if (fills && asString(c['width']) == 'fill')
            Expanded(
              child: Lego(node: c, block: block, data: data, inRow: true, path: '$path.$i', edge: 0, cell: true),
            )
          else
            Lego(node: c, block: block, data: data, inRow: true, path: '$path.$i', edge: 0),
      ];
      final Widget row = Row(
        crossAxisAlignment: cross == CrossAxisAlignment.stretch ? CrossAxisAlignment.center : cross,
        mainAxisSize: fills ? MainAxisSize.max : MainAxisSize.min,
        children: <Widget>[
          for (int i = 0; i < kids.length; i++) ...<Widget>[if (i > 0) SizedBox(width: gap), kids[i]],
        ],
      );
      body = fills
          ? row
          : SingleChildScrollView(
              scrollDirection: Axis.horizontal,
              padding: EdgeInsets.symmetric(horizontal: box ? 0 : _edge),
              child: row,
            );
    } else {
      final List<Widget> kids = <Widget>[
        for (final (int i, Map<String, dynamic> c) in nodes.indexed)
          if (overOf(c).isEmpty)
            Lego.fitsContent(c) && cross == CrossAxisAlignment.stretch
                ? Align(
                    alignment: Lego.alignOf(c),
                    child: Lego(node: c, block: block, data: data, path: '$path.$i', edge: inner),
                  )
                : Lego(node: c, block: block, data: data, path: '$path.$i', edge: inner),
      ];
      body = Column(
        crossAxisAlignment: cross,
        mainAxisSize: MainAxisSize.min,
        children: <Widget>[
          for (int i = 0; i < kids.length; i++) ...<Widget>[if (i > 0) SizedBox(height: gap), kids[i]],
        ],
      );
    }
    return _outer(context, _look(context, body, corner: box ? 16 : 0), edge: box ? _edge : 0, height: true);
  }

  TextStyle _words(BuildContext context, {double? size, FontWeight? weight, Color? colour}) {
    final HlColors c = context.hl.colors;
    final String s = _s('size', 'body');
    final double fs =
        size ??
        switch (s) {
          'small' => 12,
          'title' => 18,
          'big' => 24,
          _ => 14,
        };
    final bool bold = node['bold'] is bool ? node['bold'] as bool : (s == 'title' || s == 'big');
    return TextStyle(
      color: _ink(context) ?? colour ?? (s == 'small' ? c.muted : c.ink),
      fontSize: fs,
      fontWeight: weight ?? (bold ? FontWeight.w800 : FontWeight.w500),
      letterSpacing: fs >= 18 ? -0.3 : 0,
    );
  }

  TextAlign get _align => switch (_s('align')) {
    'center' => TextAlign.center,
    'end' => TextAlign.end,
    _ => TextAlign.start,
  };

  Widget _textLego(BuildContext context) => _box(context, Text(_text('text'), textAlign: _align, style: _words(context)));

  Widget _picture(BuildContext context) {
    final double h = _n('height', 160).toDouble();
    final double corner = _n('corner', 16).toDouble();
    final double? w = _width ?? (inRow && !cell ? h * 1.6 : null);
    final Widget pic = HlMedia(
      MediaView.fromJson(node['media']),
      height: h,
      width: w != null && w.isFinite ? w : null,
      radius: corner,
      large: !inRow,
      fit: _s('fit') == 'contain' ? BoxFit.contain : BoxFit.cover,
    );
    final List<Map<String, dynamic>> kids = _list('children');
    if (kids.isEmpty) {
      return _outer(context, pic);
    }
    // A banner: pieces (words, a button, a badge, the mascot) laid over the picture, at its foot.
    final int dark = _n('bg_overlay', 0);
    final Widget over = Stack(
      children: <Widget>[
        pic,
        if (dark > 0)
          Positioned.fill(
            child: ColoredBox(color: Colors.black.withValues(alpha: dark / 100)),
          ),
        Positioned.fill(
          child: _look(
            context,
            Column(
              mainAxisAlignment: switch (_s('align')) {
                'start' => MainAxisAlignment.start,
                'center' => MainAxisAlignment.center,
                _ => MainAxisAlignment.end,
              },
              crossAxisAlignment: CrossAxisAlignment.start,
              children: <Widget>[
                for (final (int i, Map<String, dynamic> c) in kids.indexed)
                  if (overOf(c).isEmpty)
                    Padding(
                      padding: EdgeInsets.only(top: i == 0 ? 0 : _n('gap', 6).toDouble()),
                      child: Lego(node: c, block: block, data: data, path: '$path.$i', edge: 0, inRow: true),
                    ),
              ],
            ),
            pad: EdgeInsets.zero,
          ),
        ),
      ],
    );
    return _outer(context, ClipRRect(borderRadius: BorderRadius.circular(corner), child: over));
  }

  Widget _button(BuildContext context) {
    final _ButtonLook look = _ButtonLook.of(this, context);
    final Widget label = Row(
      mainAxisSize: MainAxisSize.min,
      mainAxisAlignment: MainAxisAlignment.center,
      children: <Widget>[
        if (_has('mascot'))
          Padding(
            padding: const EdgeInsets.only(right: 6),
            child: MascotView(pose: _s('mascot'), size: look.font + 10),
          ),
        if (legoIcons[_s('icon')] != null && _s('icon') != 'arrow')
          Padding(
            padding: const EdgeInsets.only(right: 6),
            child: Icon(legoIcons[_s('icon')], size: look.font + 2, color: look.ink),
          ),
        Flexible(
          child: Text(
            _text('label'),
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: TextStyle(color: look.ink, fontSize: look.font, fontWeight: FontWeight.w800),
          ),
        ),
        if (_s('icon') == 'arrow')
          Padding(
            padding: const EdgeInsets.only(left: 6),
            child: Icon(legoIcons['arrow'], size: look.font + 2, color: look.ink),
          ),
      ],
    );
    final Widget box = Container(
      height: _has('height') ? _n('height', 44).toDouble() : null,
      padding: _sides('pad', look.pad),
      alignment: _width != null ? Alignment.center : null,
      decoration: look.decoration,
      child: label,
    );
    return Semantics(button: true, child: _outer(context, box));
  }

  // ---- Items: cards, rows, grids, sliding banners and lists. ----

  /// _items are the list's items: products, services, shops, categories and brands.
  static List<Object> itemsOf(Hydration d) => <Object>[...d.products, ...d.services, ...d.stores, ...d.categories, ...d.brands];

  /// _template is the one card a row, grid, sliding banner or list repeats for every item.
  Map<String, dynamic>? get _template {
    final List<Map<String, dynamic>> kids = _list('children').where((Map<String, dynamic> k) => k['hidden'] != true).toList();
    return kids.length == 1 && legoItemKinds.contains(asString(kids.first['kind'])) ? kids.first : null;
  }

  /// _itemsHere is the list this lego shows, at most its limit.
  List<Object> _itemsHere(BuildContext context, {int fallback = 40}) => itemsOf(_listHere(context)).take(_n('limit', fallback)).toList();

  /// _repeat draws [tpl] (the lego at [tplPath]) once for [item].
  Widget _repeat(Map<String, dynamic> tpl, String tplPath, Object item, {bool cell = false}) {
    return LegoScope(
      item: item,
      child: Builder(
        builder: (BuildContext context) => Lego(node: tpl, block: block, data: data, path: tplPath, inRow: true, edge: 0, cell: cell),
      ),
    );
  }

  /// _defaultTile is an item drawn the usual way (when a card has no legos of its own).
  Widget _defaultTile(BuildContext context, Object item, double width) => switch (item) {
    final ProductCard p => ProductTile(card: p, variant: block.cardVariant.isEmpty ? 'zepto_compact' : block.cardVariant, width: width),
    final SduiService s => ServicePackageCard(service: s, width: width),
    final SduiStore s => StoreTile(store: s, width: width),
    final SduiTile t => SizedBox(
      width: width,
      child: GlassTile(tile: t, onTap: () => runLegoAction(context, SduiAction.fromLink(t.link))),
    ),
    final SduiBrand b => _BrandChip(brand: b, width: width),
    _ => const SizedBox.shrink(),
  };

  /// _itemLego is a Product card, Category tile, Shop card or Brand logo: one item (the card's own,
  /// inside a repeat) or, standing alone, the item at its index (cards) or all its items (tiles).
  Widget _itemLego(BuildContext context) {
    final Object? mine = LegoScope.of(context)?.item;
    if (mine != null && _fits(mine)) {
      return _card(context, mine);
    }
    final List<Object> all = _itemsHere(context).where(_fits).toList();
    if (all.isEmpty) {
      return const SizedBox.shrink();
    }
    if (_kind == 'product_card') {
      final int i = _n('index', 0);
      return i < all.length ? _card(context, all[i]) : const SizedBox.shrink();
    }
    // A standing tile lego shows all its items: category tiles as a grid, shops and brands as a row.
    if (_kind == 'category_tile') {
      return _gridOf(context, <Widget>[for (final Object it in all) _card(context, it, inGrid: true)], columns: _n('columns', 4));
    }
    return _rowOf(context, <Widget>[for (final Object it in all) _card(context, it, inGrid: true)]);
  }

  bool _fits(Object item) => switch (_kind) {
    'product_card' => item is ProductCard || item is SduiService,
    'category_tile' => item is SduiTile,
    'shop_card' => item is SduiStore,
    'brand_logo' => item is SduiBrand,
    _ => false,
  };

  /// _openItem is the tap of a card: the product, shop, category or brand.
  static SduiAction? openItem(Object item) => switch (item) {
    final ProductCard p => SduiAction(type: 'open_product', target: p.productId),
    final SduiStore s => SduiAction.fromLink('/stores/${s.id}'),
    final SduiTile t => SduiAction.fromLink(t.link),
    final SduiBrand b => SduiAction.fromLink(b.link) ?? SduiAction(type: 'open_search', target: b.name),
    _ => null,
  };

  /// _card draws one item with this lego: its own legos around the item, else the usual tile.
  Widget _card(BuildContext context, Object item, {bool inGrid = false}) {
    final List<Map<String, dynamic>> kids = _list('children');
    final double fallback = switch (_kind) {
      'shop_card' => 220,
      'brand_logo' || 'category_tile' => 88,
      _ => inRow ? 150 : 170,
    };
    final double? w = _width;
    if (kids.isEmpty) {
      final double tileW = w != null && w.isFinite ? w : fallback;
      return _outer(context, _defaultTile(context, item, tileW), edge: cell || inGrid ? 0 : null);
    }
    final Widget body = LegoScope(
      item: item,
      ink: LegoScope.of(context)?.ink,
      data: LegoScope.of(context)?.data,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        mainAxisSize: MainAxisSize.min,
        children: <Widget>[
          for (final (int i, Map<String, dynamic> c) in kids.indexed)
            Padding(
              padding: EdgeInsets.only(top: i == 0 ? 0 : _n('gap', 4).toDouble()),
              child: Lego(node: c, block: block, data: data, path: '$path.$i', edge: 0, inRow: true),
            ),
        ],
      ),
    );
    Widget card = _look(context, body, bg: Colors.white, line: HlBrand.lavenderLine, corner: 16);
    if (!cell && !inGrid && w == null) {
      card = SizedBox(width: _kind == 'shop_card' ? 220 : 164, child: card);
    }
    if (_has('height')) {
      card = SizedBox(height: _n('height', 200).toDouble(), child: card);
    }
    return _outer(context, card, tap: _action ?? openItem(item), edge: cell || inGrid ? 0 : null);
  }

  /// _rowOf lays pieces out in a sideways row with the page margin at both ends.
  Widget _rowOf(BuildContext context, List<Widget> kids) {
    final double gap = _n('gap', 10).toDouble();
    return SingleChildScrollView(
      scrollDirection: Axis.horizontal,
      padding: EdgeInsets.fromLTRB(_edge, 4, _edge, 4),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          for (int i = 0; i < kids.length; i++) ...<Widget>[if (i > 0) SizedBox(width: gap), kids[i]],
        ],
      ),
    );
  }

  /// _gridOf lays pieces out in columns that share the width.
  Widget _gridOf(BuildContext context, List<Widget> kids, {required int columns}) {
    final double gap = _n('gap', 10).toDouble();
    return LayoutBuilder(
      builder: (BuildContext context, BoxConstraints box) {
        final double w = ((box.maxWidth.isFinite ? box.maxWidth : 360) - 2 * _edge - gap * (columns - 1)) / columns;
        return Padding(
          padding: EdgeInsets.symmetric(horizontal: _edge),
          child: Wrap(
            spacing: gap,
            runSpacing: gap,
            children: <Widget>[for (final Widget k in kids) SizedBox(width: w, child: k)],
          ),
        );
      },
    );
  }

  Widget _rail(BuildContext context) {
    final Map<String, dynamic>? tpl = _template;
    final List<Map<String, dynamic>> kids = _list('children');
    List<Widget> pieces;
    if (tpl != null) {
      pieces = <Widget>[for (final Object it in _itemsHere(context)) _repeat(tpl, '$path.${kids.indexOf(tpl)}', it)];
    } else if (kids.isNotEmpty) {
      pieces = <Widget>[for (final (int i, Map<String, dynamic> c) in kids.indexed) Lego(node: c, block: block, data: data, inRow: true, path: '$path.$i', edge: 0)];
    } else {
      final double w = cardWidthFor(block);
      pieces = <Widget>[for (final Object it in _itemsHere(context)) _defaultTile(context, it, it is SduiStore ? w * 1.6 : w)];
    }
    if (pieces.isEmpty) {
      return const SizedBox.shrink();
    }
    return _look(context, _rowOf(context, pieces));
  }

  Widget _grid(BuildContext context) {
    final Map<String, dynamic>? tpl = _template;
    final List<Map<String, dynamic>> kids = _list('children');
    final int cols = _n('columns', 3);
    List<Widget> pieces;
    if (tpl != null) {
      pieces = <Widget>[for (final Object it in _itemsHere(context)) _repeat(tpl, '$path.${kids.indexOf(tpl)}', it, cell: true)];
    } else if (kids.isNotEmpty) {
      pieces = <Widget>[for (final (int i, Map<String, dynamic> c) in kids.indexed) Lego(node: c, block: block, data: data, inRow: true, path: '$path.$i', edge: 0, cell: true)];
    } else {
      pieces = <Widget>[for (final Object it in _itemsHere(context)) _GridCell(builder: (double w) => _defaultTile(context, it, w))];
    }
    if (pieces.isEmpty) {
      return const SizedBox.shrink();
    }
    return _look(context, _gridOf(context, pieces, columns: cols));
  }

  Widget _pager(BuildContext context) {
    final Map<String, dynamic>? tpl = _template;
    final List<Map<String, dynamic>> kids = _list('children');
    final List<Widget> pages;
    if (tpl != null) {
      pages = <Widget>[for (final Object it in _itemsHere(context)) _repeat(tpl, '$path.${kids.indexOf(tpl)}', it, cell: true)];
    } else if (kids.isNotEmpty) {
      pages = <Widget>[for (final (int i, Map<String, dynamic> c) in kids.indexed) Lego(node: c, block: block, data: data, inRow: true, path: '$path.$i', edge: 0, cell: true)];
    } else {
      pages = <Widget>[
        for (final Object it in _itemsHere(context))
          switch (it) {
            final SduiStore s => StoreTile(store: s, width: double.infinity),
            final SduiTile t => Pressable(onTap: () => runLegoAction(context, SduiAction.fromLink(t.link)), child: HlMedia(t.image, radius: 18, large: true)),
            final ProductCard p => Pressable(
              onTap: () => runLegoAction(context, SduiAction(type: 'open_product', target: p.productId)),
              child: HlMedia(p.image, radius: 18, fit: BoxFit.contain, background: Colors.white),
            ),
            final Object o => _defaultTile(context, o, 300),
          },
      ];
    }
    if (pages.isEmpty) {
      return const SizedBox.shrink();
    }
    return _look(context, _LegoPager(pages: pages, height: _n('height', 170).toDouble(), auto: node['auto'] != false, corner: _n('corner', 18).toDouble(), gap: _n('gap', 10).toDouble()));
  }

  Widget _listLego(BuildContext context) {
    final Map<String, dynamic>? tpl = _template;
    final List<Map<String, dynamic>> kids = _list('children');
    final List<Object> items = _itemsHere(context, fallback: 10);
    if (tpl != null) {
      if (items.isEmpty) {
        return const SizedBox.shrink();
      }
      return _outer(
        context,
        _look(
          context,
          Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            mainAxisSize: MainAxisSize.min,
            children: <Widget>[
              for (final Object it in items)
                Padding(
                  padding: EdgeInsets.only(bottom: _n('gap', 8).toDouble()),
                  child: _repeat(tpl, '$path.${kids.indexOf(tpl)}', it, cell: true),
                ),
            ],
          ),
        ),
      );
    }
    final HlColors c = context.hl.colors;
    Widget row(String title, String sub, MediaView? pic, SduiAction? a) => Pressable(
      onTap: () => runLegoAction(context, a),
      child: Container(
        padding: const EdgeInsets.all(10),
        decoration: BoxDecoration(
          color: Colors.white,
          borderRadius: BorderRadius.circular(14),
          border: Border.all(color: HlBrand.lavenderLine),
        ),
        child: Row(
          children: <Widget>[
            HlMedia(pic, width: 48, height: 48, radius: 10),
            const SizedBox(width: 12),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: <Widget>[
                  Text(
                    title,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(color: c.ink, fontSize: 14, fontWeight: FontWeight.w700),
                  ),
                  if (sub.isNotEmpty)
                    Text(
                      sub,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(color: c.muted, fontSize: 12),
                    ),
                ],
              ),
            ),
            Icon(FluentIcons.chevron_right_24_regular, size: 18, color: c.muted),
          ],
        ),
      ),
    );
    final List<Widget> rows = <Widget>[
      for (final Object it in items)
        switch (it) {
          final ProductCard p => row(p.name, p.unitLabel, p.image, openItem(p)),
          final SduiStore s => row(s.name, s.tagline, s.image, openItem(s)),
          final SduiTile t => row(t.title, '', t.image, openItem(t)),
          final SduiBrand b => row(b.name, '', b.logo, openItem(b)),
          _ => const SizedBox.shrink(),
        },
    ];
    if (rows.isEmpty) {
      return const SizedBox.shrink();
    }
    return _box(
      context,
      Column(
        children: <Widget>[
          for (final Widget r in rows)
            Padding(
              padding: EdgeInsets.only(bottom: _n('gap', 8).toDouble()),
              child: r,
            ),
        ],
      ),
    );
  }

  // ---- Item parts: what a card shows of its item. ----

  Widget _part(BuildContext context) {
    final Object? item = LegoScope.of(context)?.item;
    if (item == null) {
      return const SizedBox.shrink();
    }
    final HlColors c = context.hl.colors;
    final ProductCard? p = item is ProductCard ? item : null;
    switch (_kind) {
      case 'item_photo':
        final MediaView? pic = switch (item) {
          final ProductCard p => p.image,
          final SduiStore s => s.image,
          final SduiTile t => t.image,
          final SduiBrand b => b.logo,
          final SduiService s => s.image,
          _ => null,
        };
        return _outer(
          context,
          HlMedia(
            pic,
            height: _n('height', 110).toDouble(),
            radius: _n('corner', 12).toDouble(),
            fit: _s('fit', p != null ? 'contain' : 'cover') == 'contain' ? BoxFit.contain : BoxFit.cover,
            background: Colors.white,
          ),
          edge: 0,
        );
      case 'item_name':
        final String name = switch (item) {
          final ProductCard p => p.name,
          final SduiStore s => s.name,
          final SduiTile t => t.title,
          final SduiBrand b => b.name,
          final SduiService s => s.name,
          _ => '',
        };
        return _box(
          context,
          Text(
            name,
            maxLines: 2,
            overflow: TextOverflow.ellipsis,
            textAlign: _align,
            style: _words(context, size: _has('size') ? null : 13, weight: FontWeight.w700),
          ),
        );
      case 'item_pack':
        final String pack = switch (item) {
          final ProductCard p => p.unitLabel.isNotEmpty ? p.unitLabel : (p.label?.netQty ?? ''),
          final SduiStore s => s.tagline,
          _ => '',
        };
        return pack.isEmpty
            ? const SizedBox.shrink()
            : _box(
                context,
                Text(
                  pack,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: _words(context, size: _has('size') ? null : 12, colour: c.muted),
                ),
              );
      case 'item_price':
        if (p == null) {
          return const SizedBox.shrink();
        }
        return _box(
          context,
          Text(
            rupeesShort(p.offer.pricePaise),
            style: _words(context, size: _has('size') ? null : 15, weight: FontWeight.w900),
          ),
        );
      case 'item_mrp':
        if (p == null || mrpOf(p) <= p.offer.pricePaise) {
          return const SizedBox.shrink();
        }
        return _box(
          context,
          Text(
            rupeesShort(mrpOf(p)),
            style: _words(context, size: _has('size') ? null : 12, colour: c.muted).copyWith(decoration: TextDecoration.lineThrough),
          ),
        );
      case 'item_discount':
        final int off = p == null ? 0 : offPercent(p);
        if (off <= 0) {
          return const SizedBox.shrink();
        }
        return _outer(
          context,
          _look(
            context,
            Text(
              tr('{pct}% OFF', <String, Object>{'pct': off}),
              style: TextStyle(color: _ink(context) ?? Colors.white, fontSize: 11, fontWeight: FontWeight.w800),
            ),
            bg: HlBrand.saveGreen,
            corner: 999,
            pad: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
          ),
        );
      case 'add_button':
        if (p == null) {
          return const SizedBox.shrink();
        }
        return _outer(context, _LegoAddButton(lego: this, card: p), edge: 0);
    }
    return const SizedBox.shrink();
  }

  // ---- Shop by, navigation and small pieces. ----

  Widget _search(BuildContext context) {
    final HlColors c = context.hl.colors;
    final String hint = _text('hint');
    return _outer(
      context,
      _look(
        context,
        SizedBox(
          height: 46,
          child: Row(
            children: <Widget>[
              Icon(FluentIcons.search_24_regular, size: 20, color: _ink(context) ?? HlBrand.indigo),
              const SizedBox(width: 10),
              Expanded(
                child: Text(
                  hint.isEmpty ? tr('Search products and stores') : hint,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(color: _ink(context) ?? c.muted, fontSize: 14),
                ),
              ),
            ],
          ),
        ),
        bg: Colors.white,
        line: HlBrand.lavenderLine,
        corner: 14,
        pad: const EdgeInsets.symmetric(horizontal: 14),
      ),
      tap: _action ?? SduiAction(type: 'open_search', target: _text('text')),
    );
  }

  Widget _chips(BuildContext context) {
    final List<Map<String, dynamic>> chips = _list('chips');
    final Color bg = legoColour(node['bg_color']) ?? HlBrand.lavender;
    final Color ink = _ink(context) ?? HlBrand.indigo;
    final Color line = legoColour(node['border_color']) ?? HlBrand.lavenderLine;
    return SingleChildScrollView(
      scrollDirection: Axis.horizontal,
      padding: _sides('margin', EdgeInsets.symmetric(horizontal: _edge)),
      child: Row(
        children: <Widget>[
          for (final Map<String, dynamic> chip in chips)
            Padding(
              padding: const EdgeInsets.only(right: 8),
              child: Pressable(
                onTap: () => runLegoAction(context, SduiAction.fromJson(chip['action']) ?? SduiAction(type: 'open_search', target: legoText(chip['label']))),
                child: Container(
                  padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 8),
                  decoration: BoxDecoration(
                    color: bg,
                    borderRadius: BorderRadius.circular(_has('corner') ? _n('corner', 999).toDouble() : 999),
                    border: Border.all(color: line),
                  ),
                  child: Text(
                    legoText(chip['label']),
                    style: TextStyle(color: ink, fontSize: 13, fontWeight: FontWeight.w700),
                  ),
                ),
              ),
            ),
        ],
      ),
    );
  }

  /// _tip is a small tip card: words (text, a second line in label) and a mascot, in a soft card.
  /// Its size follows its words unless a width or height is set.
  Widget _tip(BuildContext context) {
    final Color ink = _ink(context) ?? HlBrand.indigo;
    final String pose = _s('mascot');
    final String words = _text('text');
    final String more = _text('label');
    final MediaView? pic = node['media'] is Map ? MediaView.fromJson(node['media']) : null;
    final double size = _n('mascot_size', 44).toDouble();
    final double picSize = _n('media_size', 48).toDouble();
    final String shape = _s('shape', 'rounded');
    final bool round = shape == 'circle';
    final double fontSize = switch (_s('size')) {
      'small' => 12,
      'title' => 16,
      'big' => 20,
      _ => 13.5,
    };
    final List<Widget> wordsCol = <Widget>[
      if (words.isNotEmpty)
        Text(words, textAlign: round ? TextAlign.center : TextAlign.start, style: TextStyle(color: ink, fontSize: fontSize, fontWeight: FontWeight.w800, height: 1.2)),
      if (more.isNotEmpty)
        Text(more, textAlign: round ? TextAlign.center : TextAlign.start, style: TextStyle(color: ink.withValues(alpha: 0.75), fontSize: fontSize - 1.5, height: 1.2)),
    ];
    final List<Widget> parts = <Widget>[
      if (pic != null) SizedBox(width: picSize, height: picSize, child: HlMedia(pic, fit: BoxFit.contain)),
      if (wordsCol.isNotEmpty)
        Flexible(
          child: Column(
            crossAxisAlignment: round ? CrossAxisAlignment.center : CrossAxisAlignment.start,
            mainAxisSize: MainAxisSize.min,
            children: wordsCol,
          ),
        ),
      if (pose.isNotEmpty) MascotView(pose: pose, size: size, motion: MascotMotion.float),
    ];
    final List<Widget> spaced = <Widget>[
      for (int i = 0; i < parts.length; i++) ...<Widget>[if (i > 0) SizedBox(width: round ? 0 : 8, height: round ? 4 : 0), parts[i]],
    ];
    Widget body = round
        ? Column(mainAxisSize: MainAxisSize.min, children: spaced)
        : Row(mainAxisSize: MainAxisSize.min, children: spaced);
    final double corner = switch (shape) {
      'pill' || 'circle' => 999,
      'square' => 0,
      _ => 16,
    };
    if (round) {
      body = SizedBox.square(dimension: _has('w') ? _n('w', 120).toDouble() - 24 : 96, child: Center(child: FittedBox(fit: BoxFit.scaleDown, child: body)));
    }
    Widget card = _look(
      context,
      body,
      bg: HlBrand.lavender,
      line: HlBrand.lavenderLine,
      corner: corner,
      pad: round ? const EdgeInsets.all(12) : const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
    );
    if (shape == 'bubble') {
      // A speech bubble: the card with a small point under its left side, in the card's colour.
      final Color tail = legoColour(node['bg_color']) ?? HlBrand.lavender;
      card = Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          card,
          Padding(
            padding: const EdgeInsets.only(left: 18),
            child: CustomPaint(size: const Size(14, 8), painter: _TailPainter(tail)),
          ),
        ],
      );
    }
    return _outer(context, card, height: true);
  }

  Widget _mascot(BuildContext context) {
    final double size = _n('height', 80).toDouble();
    return _box(context, MascotView(pose: _s('mascot'), size: size));
  }

  Widget _badge(BuildContext context) {
    final Color ink = _ink(context) ?? HlBrand.indigo;
    final IconData? icon = legoIcons[_s('icon')];
    final Widget pill = _look(
      context,
      Row(
        mainAxisSize: MainAxisSize.min,
        children: <Widget>[
          if (icon != null)
            Padding(
              padding: const EdgeInsets.only(right: 4),
              child: Icon(icon, size: 13, color: ink),
            ),
          Text(
            _text('text'),
            style: TextStyle(color: ink, fontSize: _s('size') == 'title' ? 14 : 11.5, fontWeight: FontWeight.w800),
          ),
        ],
      ),
      bg: HlBrand.lavender,
      corner: 999,
      pad: const EdgeInsets.symmetric(horizontal: 10, vertical: 4),
    );
    return _outer(context, pill);
  }

  Widget _divider(BuildContext context) {
    final Widget line = Container(height: _has('border_width') ? _n('border_width', 1).toDouble() : 1, color: legoColour(node['border_color']) ?? HlBrand.lavenderLine);
    return _outer(context, Padding(padding: const EdgeInsets.symmetric(vertical: 4), child: line));
  }
}

/// mrpOf is a product's MRP (its price when it has none).
int mrpOf(ProductCard c) {
  final int m = c.offer.mrpPaise > 0 ? c.offer.mrpPaise : (c.label?.mrpPaise ?? 0);
  return m > 0 ? m : c.offer.pricePaise;
}

/// offPercent is a product's discount in whole percent.
int offPercent(ProductCard c) {
  if (c.offer.discountBp > 0) {
    return (c.offer.discountBp / 100).round();
  }
  final int mrp = mrpOf(c);
  return mrp > 0 ? ((mrp - c.offer.pricePaise) * 100 / mrp).round() : 0;
}

/// _ButtonLook is a button's design: its fill (colour or gradient), words colour, corner and size.
/// With no colour set it is the purple gradient #5558F0 → #4447D9; the owner may change it.
class _ButtonLook {
  const _ButtonLook({required this.decoration, required this.ink, required this.font, required this.pad, required this.tint, required this.solid});
  final BoxDecoration decoration;

  /// tint is the button's main colour; solid is true when it is filled (colour or gradient).
  final Color tint;
  final bool solid;
  final Color ink;
  final double font;
  final EdgeInsets pad;

  static _ButtonLook of(Lego l, BuildContext context) {
    final Map<String, dynamic> n = l.node;
    final String style = asString(n['style'], 'filled');
    final Color? from = legoColour(n['bg_color']);
    final Color? to = legoColour(n['bg_end_color']);
    final Color tint = from ?? HlBrand.cta.last;
    final List<Color>? fill = style == 'filled' ? (from == null && to == null ? HlBrand.cta : (from != null && to != null ? <Color>[from, to] : null)) : null;
    final double radius = switch (asString(n['shape'], 'rounded')) {
      'square' => 6,
      'pill' => 999,
      _ => n['corner'] != null ? asInt(n['corner'], 14).toDouble() : 14,
    };
    final Color? line = legoColour(n['border_color']);
    final double font = switch (asString(n['size'])) {
      'small' => 12,
      'title' => 16,
      'big' => 18,
      _ => 14,
    };
    return _ButtonLook(
      tint: tint,
      solid: style == 'filled',
      font: font,
      pad: EdgeInsets.symmetric(horizontal: font + 4, vertical: font - 2),
      ink: legoColour(n['text_color']) ?? (style == 'filled' ? Colors.white : tint),
      decoration: BoxDecoration(
        gradient: fill == null ? null : LinearGradient(colors: fill),
        color: fill != null
            ? null
            : switch (style) {
                'filled' => tint,
                'soft' => tint.withValues(alpha: 0.12),
                'outline' => Colors.white,
                _ => null,
              },
        borderRadius: BorderRadius.circular(radius),
        border: style == 'outline' || line != null ? Border.all(color: line ?? tint, width: n['border_width'] != null ? asInt(n['border_width'], 1).toDouble() : 1.4) : null,
        boxShadow: l._shadow,
      ),
    );
  }
}

/// _LegoAddButton is the Add button of a card: its own design and colours (the purple gradient
/// until the owner changes it), and − n + once the item is in the basket.
class _LegoAddButton extends StatelessWidget {
  const _LegoAddButton({required this.lego, required this.card});
  final Lego lego;
  final ProductCard card;

  @override
  Widget build(BuildContext context) {
    final SduiHooks? h = SduiHost.maybeOf(context)?.hooks;
    final int qty = h?.qtyOf(card) ?? 0;
    final int max = card.offer.maxPerOrder > 0 ? card.offer.maxPerOrder : 20;
    final _ButtonLook look = _ButtonLook.of(lego, context);
    final double height = lego.node['height'] != null ? asInt(lego.node['height'], 34).toDouble() : look.font * 2 + 6;
    final bool full = asString(lego.node['width']) == 'full' || asString(lego.node['width']) == 'fill';
    if (!card.offer.inStock) {
      return Container(
        height: height,
        alignment: Alignment.center,
        padding: const EdgeInsets.symmetric(horizontal: 10),
        decoration: BoxDecoration(color: context.hl.colors.recess, borderRadius: look.decoration.borderRadius),
        child: Text(
          tr('Sold out'),
          style: TextStyle(color: context.hl.colors.muted, fontSize: 12, fontWeight: FontWeight.w700),
        ),
      );
    }
    void set(BuildContext c, int q) => h?.setQty(c, card, q.clamp(0, max));
    final String word = legoText(lego.node['label']);
    final IconData? icon = legoIcons[asString(lego.node['icon'])];
    if (qty <= 0) {
      return Semantics(
        button: true,
        label: tr('Add {name}', <String, Object>{'name': card.name}),
        child: Pressable(
          onTap: () {
            AddToCartFx.playFrom(context, image: HlMedia.provider(card.image));
            set(context, 1);
          },
          child: Container(
            height: height,
            width: full ? double.infinity : null,
            constraints: const BoxConstraints(minWidth: 64),
            padding: EdgeInsets.symmetric(horizontal: look.font),
            alignment: Alignment.center,
            decoration: look.decoration,
            child: Row(
              mainAxisSize: MainAxisSize.min,
              children: <Widget>[
                if (icon != null)
                  Padding(
                    padding: const EdgeInsets.only(right: 4),
                    child: Icon(icon, size: look.font + 1, color: look.ink),
                  ),
                Text(
                  word.isEmpty ? tr('ADD') : word,
                  style: TextStyle(color: look.ink, fontWeight: FontWeight.w900, fontSize: look.font - 1, letterSpacing: 0.4),
                ),
              ],
            ),
          ),
        ),
      );
    }
    // Once added, the stepper is filled with the button's colour so − and + stand out.
    final BoxDecoration filled = look.solid ? look.decoration : look.decoration.copyWith(color: look.tint);
    final Color stepInk = look.solid ? look.ink : Colors.white;
    Widget step(IconData i, String label, int to) => Semantics(
      button: true,
      label: label,
      child: Pressable(
        onTap: () => set(context, to),
        child: SizedBox(
          width: height,
          height: height,
          child: Icon(i, size: 16, color: stepInk),
        ),
      ),
    );
    return Container(
      height: height,
      width: full ? double.infinity : null,
      decoration: filled,
      child: Row(
        mainAxisSize: MainAxisSize.min,
        mainAxisAlignment: MainAxisAlignment.spaceBetween,
        children: <Widget>[
          step(FluentIcons.subtract_24_regular, tr('Remove one {name}', <String, Object>{'name': card.name}), qty - 1),
          Text(
            '$qty',
            style: TextStyle(color: stepInk, fontWeight: FontWeight.w900, fontSize: look.font),
          ),
          step(FluentIcons.add_24_regular, tr('Add one more {name}', <String, Object>{'name': card.name}), qty + 1),
        ],
      ),
    );
  }
}

/// _GridCell hands a grid cell's width to a tile that needs a number.
class _GridCell extends StatelessWidget {
  const _GridCell({required this.builder});
  final Widget Function(double width) builder;

  @override
  Widget build(BuildContext context) => LayoutBuilder(builder: (BuildContext context, BoxConstraints box) => builder(box.maxWidth.isFinite ? box.maxWidth : 150));
}

/// _LegoLoad loads a lego's own list when the screen didn't bring it.
class _LegoLoad extends StatefulWidget {
  const _LegoLoad({required this.ref, required this.builder});
  final Map<String, dynamic> ref;
  final Widget Function(Hydration h) builder;

  @override
  State<_LegoLoad> createState() => _LegoLoadState();
}

class _LegoLoadState extends State<_LegoLoad> {
  Future<Hydration>? _future;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final SduiHost? host = SduiHost.maybeOf(context);
    if (_future == null && host != null) {
      _future = host.repo.hydrate(widget.ref, host.place, tenantScope: host.tenantScope).catchError((Object _) => Hydration.empty);
    }
  }

  @override
  Widget build(BuildContext context) {
    if (_future == null) {
      return widget.builder(Hydration.empty);
    }
    return FutureBuilder<Hydration>(
      future: _future,
      builder: (BuildContext context, AsyncSnapshot<Hydration> snap) => snap.connectionState == ConnectionState.done ? widget.builder(snap.data ?? Hydration.empty) : const SizedBox(height: 24),
    );
  }
}

/// legoText reads a lego's words: plain, or one per language ({"en": …, "hi": …}).
String legoText(Object? v) {
  if (v is String) {
    return v;
  }
  if (v is Map) {
    final String mine = asString(v[langCode]);
    return mine.isNotEmpty ? mine : asString(v['en']);
  }
  return '';
}

/// legoColour reads "#RRGGBB" (null when absent or not a colour).
Color? legoColour(Object? v) {
  final String s = asString(v);
  if (!RegExp(r'^#[0-9A-Fa-f]{6}$').hasMatch(s)) {
    return null;
  }
  return Color(0xFF000000 | int.parse(s.substring(1), radix: 16));
}

/// runLegoAction runs a tap through the app.
void runLegoAction(BuildContext context, SduiAction? a) {
  if (a == null || a.type == 'none') {
    return;
  }
  SduiHost.maybeOf(context)?.hooks.onAction(context, a);
}

class _BrandChip extends StatelessWidget {
  const _BrandChip({required this.brand, required this.width});
  final SduiBrand brand;
  final double width;

  @override
  Widget build(BuildContext context) {
    final HlColors c = context.hl.colors;
    return Pressable(
      onTap: () => runLegoAction(context, SduiAction.fromLink(brand.link) ?? SduiAction(type: 'open_search', target: brand.name)),
      child: SizedBox(
        width: width,
        child: Column(
          children: <Widget>[
            Container(
              width: width * 0.8,
              height: width * 0.8,
              padding: const EdgeInsets.all(10),
              decoration: BoxDecoration(
                color: Colors.white,
                shape: BoxShape.circle,
                border: Border.all(color: HlBrand.lavenderLine),
              ),
              child: ClipOval(
                child: HlMedia(brand.logo, fit: BoxFit.contain, background: Colors.white),
              ),
            ),
            const SizedBox(height: 6),
            Text(
              brand.name,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: TextStyle(color: c.ink, fontSize: 12, fontWeight: FontWeight.w600),
            ),
          ],
        ),
      ),
    );
  }
}

/// _LegoTimer counts down to its end time ("Ends in 02:14:09").
class _LegoTimer extends StatefulWidget {
  const _LegoTimer({required this.node});
  final Map<String, dynamic> node;

  @override
  State<_LegoTimer> createState() => _LegoTimerState();
}

class _LegoTimerState extends State<_LegoTimer> {
  Timer? _tick;

  @override
  void initState() {
    super.initState();
    _tick = Timer.periodic(const Duration(seconds: 1), (_) {
      if (mounted) {
        setState(() {});
      }
    });
  }

  @override
  void dispose() {
    _tick?.cancel();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final DateTime? end = DateTime.tryParse(asString(widget.node['ends_at']));
    final Duration left = end == null ? Duration.zero : end.difference(DateTime.now());
    String two(int n) => n.toString().padLeft(2, '0');
    final String clock = left.isNegative || left == Duration.zero
        ? tr('Ended')
        : '${left.inDays > 0 ? '${left.inDays}d ' : ''}${two(left.inHours % 24)}:${two(left.inMinutes % 60)}:${two(left.inSeconds % 60)}';
    final String said = legoText(widget.node['text']);
    final Color ink = legoColour(widget.node['text_color']) ?? LegoScope.of(context)?.ink ?? HlBrand.magenta;
    final Color bg = legoColour(widget.node['bg_color']) ?? const Color(0xFFFFEEF5);
    final Color? end2 = legoColour(widget.node['bg_end_color']);
    return Align(
      alignment: Alignment.centerLeft,
      widthFactor: 1,
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 6),
        decoration: BoxDecoration(
          color: end2 == null ? bg : null,
          gradient: end2 == null ? null : LinearGradient(colors: <Color>[bg, end2]),
          borderRadius: BorderRadius.circular(widget.node['corner'] != null ? asInt(widget.node['corner'], 999).toDouble() : 999),
        ),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: <Widget>[
            Icon(FluentIcons.clock_24_regular, size: 15, color: ink),
            const SizedBox(width: 6),
            Flexible(
              child: Text(
                '${said.isEmpty ? tr('Ends in') : said} $clock',
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: TextStyle(color: ink, fontSize: 13, fontWeight: FontWeight.w800, fontFeatures: const <FontFeature>[FontFeature.tabularFigures()]),
              ),
            ),
          ],
        ),
      ),
    );
  }
}

/// _LegoPager is a sliding banner: its pages slide by themselves, with dots under them.
class _LegoPager extends StatefulWidget {
  const _LegoPager({required this.pages, required this.height, required this.auto, required this.corner, required this.gap});
  final List<Widget> pages;
  final double height;
  final bool auto;
  final double corner;

  /// gap is the space between slides; 0 shows one slide edge to edge, with no next slide peeking in.
  final double gap;

  @override
  State<_LegoPager> createState() => _LegoPagerState();
}

class _LegoPagerState extends State<_LegoPager> {
  late PageController _pages = PageController(viewportFraction: widget.gap == 0 ? 1 : 0.9);
  Timer? _timer;
  int _page = 0;

  @override
  void initState() {
    super.initState();
    if (widget.auto) {
      _timer = Timer.periodic(const Duration(seconds: 4), (_) {
        final int n = widget.pages.length;
        if (!mounted || n < 2 || !_pages.hasClients) {
          return;
        }
        _pages.animateToPage((_page + 1) % n, duration: const Duration(milliseconds: 450), curve: Curves.easeOutCubic);
      });
    }
  }

  @override
  void didUpdateWidget(_LegoPager old) {
    super.didUpdateWidget(old);
    if ((old.gap == 0) != (widget.gap == 0)) {
      final PageController before = _pages;
      _pages = PageController(viewportFraction: widget.gap == 0 ? 1 : 0.9, initialPage: _page);
      WidgetsBinding.instance.addPostFrameCallback((_) => before.dispose());
    }
  }

  @override
  void dispose() {
    _timer?.cancel();
    _pages.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final List<Widget> pages = widget.pages;
    return Column(
      mainAxisSize: MainAxisSize.min,
      children: <Widget>[
        SizedBox(
          height: widget.height,
          child: PageView.builder(
            controller: _pages,
            itemCount: pages.length,
            onPageChanged: (int i) => setState(() => _page = i),
            itemBuilder: (BuildContext context, int i) => Padding(
              padding: EdgeInsets.symmetric(horizontal: widget.gap / 2),
              child: ClipRRect(
                borderRadius: BorderRadius.circular(widget.corner),
                child: SizedBox.expand(child: pages[i]),
              ),
            ),
          ),
        ),
        if (pages.length > 1)
          Padding(
            padding: const EdgeInsets.only(top: 8),
            child: Row(
              mainAxisAlignment: MainAxisAlignment.center,
              children: <Widget>[
                for (int i = 0; i < pages.length; i++)
                  AnimatedContainer(
                    duration: const Duration(milliseconds: 200),
                    margin: const EdgeInsets.symmetric(horizontal: 3),
                    width: i == _page ? 18 : 6,
                    height: 6,
                    decoration: BoxDecoration(color: i == _page ? HlBrand.indigo : HlBrand.lavenderLine, borderRadius: BorderRadius.circular(3)),
                  ),
              ],
            ),
          ),
      ],
    );
  }
}

/// _LegoTabs shows one tab's legos at a time.
class _LegoTabs extends StatefulWidget {
  const _LegoTabs({required this.node, required this.block, required this.data, required this.path, required this.edge});
  final String path;
  final Map<String, dynamic> node;
  final SduiBlock block;
  final Hydration data;
  final double edge;

  @override
  State<_LegoTabs> createState() => _LegoTabsState();
}

class _LegoTabsState extends State<_LegoTabs> {
  int _on = 0;
  final List<GlobalKey> _keys = <GlobalKey>[];

  /// _pick chooses tab [i] and slides the row so the tab sits in view, with the next ones showing
  /// (tapping the 3rd or 4th of a long row moves the row along).
  void _pick(int i) {
    setState(() => _on = i);
    WidgetsBinding.instance.addPostFrameCallback((_) {
      final BuildContext? c = i < _keys.length ? _keys[i].currentContext : null;
      final RenderObject? box = c != null && c.mounted ? c.findRenderObject() : null;
      final ScrollPosition? row = c != null && c.mounted ? Scrollable.maybeOf(c)?.position : null;
      // Only the tab row slides; the page itself stays where it is.
      if (box != null && row != null) {
        row.ensureVisible(box, alignment: 0.5, duration: const Duration(milliseconds: 320), curve: Curves.easeOutCubic);
      }
    });
  }

  @override
  Widget build(BuildContext context) {
    final HlColors c = context.hl.colors;
    final List<Map<String, dynamic>> tabs = <Map<String, dynamic>>[for (final Object? t in _asList(widget.node['tabs'])) asMap(t)];
    if (tabs.isEmpty) {
      return const SizedBox.shrink();
    }
    while (_keys.length < tabs.length) {
      _keys.add(GlobalKey());
    }
    final int on = _on.clamp(0, tabs.length - 1);
    final String style = const <String>{'pills', 'folder', 'chips'}.contains(asString(widget.node['tab_style'])) ? asString(widget.node['tab_style']) : 'pills';
    final Color accent = legoColour(widget.node['border_color']) ?? legoColour(tabs[on]['bg_color']) ?? HlBrand.blue;
    final List<Widget> kids = <Widget>[
      for (final (int i, Object? k) in _asList(tabs[on]['children']).indexed)
        Padding(
          padding: const EdgeInsets.only(bottom: 8),
          child: Lego(node: asMap(k), block: widget.block, data: widget.data, path: '${widget.path}.t$on.$i', edge: style == 'folder' ? 8 : widget.edge),
        ),
    ];
    final Widget row = SingleChildScrollView(
      scrollDirection: Axis.horizontal,
      padding: EdgeInsets.symmetric(horizontal: widget.edge),
      child: Row(
        crossAxisAlignment: style == 'folder' ? CrossAxisAlignment.end : CrossAxisAlignment.center,
        children: <Widget>[
          for (int i = 0; i < tabs.length; i++)
            Padding(
              key: _keys[i],
              padding: EdgeInsets.only(right: style == 'folder' ? 4 : 8),
              child: Pressable(
                onTap: () => _pick(i),
                child: switch (style) {
                  'folder' => _folderTab(context, tabs[i], i == on, accent),
                  'chips' => _chip(context, tabs[i], i == on, accent),
                  _ => _pill(context, tabs[i], i == on),
                },
              ),
            ),
        ],
      ),
    );
    if (style != 'folder') {
      return Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        mainAxisSize: MainAxisSize.min,
        children: <Widget>[row, const SizedBox(height: 10), ...kids],
      );
    }
    // Folder: the chosen tab is joined to the panel under it (same colour, no line between). The
    // row is drawn after the panel and pulled down over its top line.
    final Color panel = legoColour(tabs[on]['panel_color']) ?? (c.isNight ? c.raised : Colors.white);
    return Column(
      verticalDirection: VerticalDirection.up,
      crossAxisAlignment: CrossAxisAlignment.stretch,
      mainAxisSize: MainAxisSize.min,
      children: <Widget>[
        Padding(
          padding: EdgeInsets.symmetric(horizontal: widget.edge),
          child: Container(
            padding: const EdgeInsets.only(top: 10, bottom: 2),
            decoration: BoxDecoration(
              color: panel,
              border: Border.all(color: accent, width: 1.5),
              borderRadius: BorderRadius.only(
                topLeft: Radius.circular(on == 0 ? 0 : 16),
                topRight: const Radius.circular(16),
                bottomLeft: const Radius.circular(16),
                bottomRight: const Radius.circular(16),
              ),
              boxShadow: c.isNight ? null : HlBrand.raised,
            ),
            child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, mainAxisSize: MainAxisSize.min, children: kids),
          ),
        ),
        Transform.translate(offset: const Offset(0, 1.5), child: row),
      ],
    );
  }

  /// _name is a tab's words, or its price ("₹9") for a price tab.
  String _name(Map<String, dynamic> t) {
    final String words = legoText(t['label']);
    final int paise = asInt(t['price_paise']);
    return words.isEmpty && paise > 0 ? formatRupees(paise).replaceAll('.00', '') : words;
  }

  Color _ink(Map<String, dynamic> t, Color fallback) => legoColour(t['text_color']) ?? legoColour(widget.node['text_color']) ?? fallback;

  /// _face is a tab's picture or mascot ([size] high), or nothing.
  Widget? _face(Map<String, dynamic> t, double size) {
    final MediaView? pic = t['media'] is Map ? MediaView.fromJson(t['media']) : null;
    if (pic != null) {
      return SizedBox(width: size, height: size, child: HlMedia(pic, fit: BoxFit.contain));
    }
    final String pose = asString(t['mascot']);
    return pose.isEmpty ? null : MascotView(pose: pose, size: size, motion: MascotMotion.float);
  }

  Widget _pill(BuildContext context, Map<String, dynamic> t, bool on) {
    final Color? pick = legoColour(t['bg_color']) ?? legoColour(widget.node['bg_color']);
    final Color? pickEnd = legoColour(t['bg_end_color']) ?? legoColour(widget.node['bg_end_color']);
    final Widget? face = _face(t, 20);
    return AnimatedContainer(
      duration: const Duration(milliseconds: 180),
      padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 9),
      decoration: BoxDecoration(
        gradient: on ? LinearGradient(colors: pick != null ? <Color>[pick, pickEnd ?? pick] : HlBrand.header) : null,
        color: on ? null : Colors.white,
        borderRadius: BorderRadius.circular(999),
        border: Border.all(color: on ? Colors.transparent : HlBrand.lavenderLine),
        boxShadow: on ? HlBrand.ctaLift : null,
      ),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: <Widget>[
          if (face != null) ...<Widget>[face, const SizedBox(width: 6)],
          Text(_name(t), style: TextStyle(color: on ? _ink(t, Colors.white) : context.hl.colors.ink, fontSize: 13, fontWeight: FontWeight.w700)),
        ],
      ),
    );
  }

  /// _folderTab is one folder tab: a picture or mascot over its name (or a big first line and a
  /// small second line, like "₹9" over "Store"). The chosen one has the panel's colour and the line
  /// on three sides; the others wear their own colour or gradient.
  Widget _folderTab(BuildContext context, Map<String, dynamic> t, bool on, Color accent) {
    final HlColors c = context.hl.colors;
    final Color? from = legoColour(t['bg_color']);
    final Color? to = legoColour(t['bg_end_color']);
    final Color panel = legoColour(t['panel_color']) ?? (c.isNight ? c.raised : Colors.white);
    final Widget? face = _face(t, 30);
    final String sub = legoText(t['sublabel']);
    final Color ink = _ink(t, on ? accent : c.ink);
    return AnimatedContainer(
      duration: const Duration(milliseconds: 200),
      constraints: const BoxConstraints(minWidth: 74),
      padding: EdgeInsets.fromLTRB(12, on ? 10 : 8, 12, on ? 10 : 8),
      decoration: BoxDecoration(
        color: on ? panel : (to == null ? (from ?? HlBrand.lavender) : null),
        gradient: !on && from != null && to != null ? LinearGradient(begin: Alignment.topCenter, end: Alignment.bottomCenter, colors: <Color>[from, to]) : null,
        borderRadius: const BorderRadius.vertical(top: Radius.circular(14)),
        border: on ? Border(top: BorderSide(color: accent, width: 1.5), left: BorderSide(color: accent, width: 1.5), right: BorderSide(color: accent, width: 1.5)) : null,
      ),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: <Widget>[
          ?face,
          if (face != null) const SizedBox(height: 2),
          Text(
            _name(t),
            style: TextStyle(color: ink, fontSize: sub.isEmpty ? 12.5 : 18, fontWeight: FontWeight.w800, height: 1.1),
          ),
          if (sub.isNotEmpty) Text(sub, style: TextStyle(color: ink.withValues(alpha: 0.8), fontSize: 11.5, fontWeight: FontWeight.w600)),
        ],
      ),
    );
  }

  /// _chip is one filter chip: a small picture or mascot and its name; the chosen one has the
  /// accent line and a soft tint.
  Widget _chip(BuildContext context, Map<String, dynamic> t, bool on, Color accent) {
    final HlColors c = context.hl.colors;
    final Color? from = legoColour(t['bg_color']);
    final Color? to = legoColour(t['bg_end_color']);
    final Widget? face = _face(t, 26);
    return AnimatedContainer(
      duration: const Duration(milliseconds: 180),
      padding: EdgeInsets.fromLTRB(face == null ? 14 : 6, 6, 12, 6),
      decoration: BoxDecoration(
        color: to == null ? (from ?? (on ? Color.lerp(Colors.white, accent, 0.10) : Colors.white)) : null,
        gradient: from != null && to != null ? LinearGradient(colors: <Color>[from, to]) : null,
        borderRadius: BorderRadius.circular(12),
        border: Border.all(color: on ? accent : HlBrand.lavenderLine, width: on ? 1.6 : 1),
        boxShadow: on && !c.isNight ? HlBrand.raised : null,
      ),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: <Widget>[
          if (face != null) ...<Widget>[
            ClipRRect(borderRadius: BorderRadius.circular(8), child: face),
            const SizedBox(width: 6),
          ],
          Text(_name(t), style: TextStyle(color: _ink(t, on ? accent : c.ink), fontSize: 13, fontWeight: on ? FontWeight.w800 : FontWeight.w600)),
        ],
      ),
    );
  }
}

/// _LegoTrack is a row of moving cards (its children, each usually a Box). "step" slides one card
/// along every step_ms; "glide" drifts on without stopping. The next card fades in and grows a
/// little as it comes in, and the first fades as it leaves; the row never ends. It holds still in
/// the Studio while editing (so each card can be clicked), with reduced motion, and with one card.
class _LegoTrack extends StatefulWidget {
  const _LegoTrack({required this.node, required this.block, required this.data, required this.path, required this.edge});

  final Map<String, dynamic> node;
  final SduiBlock block;
  final Hydration data;
  final String path;
  final double edge;

  @override
  State<_LegoTrack> createState() => _LegoTrackState();
}

class _LegoTrackState extends State<_LegoTrack> with SingleTickerProviderStateMixin {
  final ScrollController _sc = ScrollController();
  Timer? _timer;
  late final Ticker _ticker = createTicker(_glide);
  Duration _last = Duration.zero;
  bool _moving = false;

  double get _w => asInt(widget.node['item_w'], 130).toDouble();
  double get _gap => asInt(widget.node['gap'], 10).toDouble();
  double get _extent => _w + _gap;
  int get _stepMs => asInt(widget.node['step_ms'], 2600);
  bool get _glides => asString(widget.node['track_motion']) == 'glide';

  void _sync(bool move) {
    if (move == _moving && (_timer != null || _ticker.isActive || !move)) {
      return;
    }
    _moving = move;
    _timer?.cancel();
    _timer = null;
    if (_ticker.isActive) {
      _ticker.stop();
    }
    if (!move) {
      if (_sc.hasClients && _sc.offset != 0) {
        _sc.jumpTo(0);
      }
      return;
    }
    if (_glides) {
      _last = Duration.zero;
      _ticker.start();
    } else {
      _timer = Timer.periodic(Duration(milliseconds: _stepMs), (_) {
        if (_sc.hasClients) {
          final double next = ((_sc.offset / _extent).round() + 1) * _extent;
          _sc.animateTo(next, duration: const Duration(milliseconds: 700), curve: Curves.easeOutCubic);
        }
      });
    }
  }

  void _glide(Duration now) {
    final double dt = _last == Duration.zero ? 0 : (now - _last).inMicroseconds / 1e6;
    _last = now;
    if (_sc.hasClients) {
      _sc.jumpTo(_sc.offset + dt * _extent / (_stepMs / 1000));
    }
  }

  @override
  void didUpdateWidget(_LegoTrack old) {
    super.didUpdateWidget(old);
    if (old.node['track_motion'] != widget.node['track_motion'] || old.node['step_ms'] != widget.node['step_ms']) {
      _timer?.cancel();
      _timer = null;
      if (_ticker.isActive) {
        _ticker.stop();
      }
      _moving = !_moving;
    }
  }

  @override
  void dispose() {
    _timer?.cancel();
    _ticker.dispose();
    _sc.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final List<Map<String, dynamic>> cards = <Map<String, dynamic>>[for (final Object? c in _asList(widget.node['children'])) asMap(c)];
    if (cards.isEmpty) {
      return const SizedBox.shrink();
    }
    final bool move = cards.length > 1 && context.hl.liveMotion && !StudioQuiet.of(context);
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) {
        _sync(move && !const <String>{'stack', 'wipe'}.contains(asString(widget.node['track_motion'])));
      }
    });
    final double h = asInt(widget.node['height'], _w.round()).toDouble();
    final String paged = asString(widget.node['track_motion']);
    if (paged == 'stack' || paged == 'wipe') {
      // Stacked cards: one card in front, the rest in a pile behind it; the front one flies off.
      // Wipe in: one card at a time, the next one slides in over it.
      return Padding(
        padding: EdgeInsets.symmetric(horizontal: widget.edge),
        child: SizedBox(
          height: h,
          child: MotionPager(
            count: cards.length,
            motion: paged,
            axis: asString(widget.node['track_dir'], paged == 'stack' ? 'down' : 'across') == 'across' ? Axis.horizontal : Axis.vertical,
            stepMs: _stepMs,
            moving: move,
            itemBuilder: (BuildContext context, int i) =>
                Lego(node: cards[i], block: widget.block, data: widget.data, path: '${widget.path}.$i', edge: 0, inRow: true),
          ),
        ),
      );
    }
    return SizedBox(
      height: h,
      child: LayoutBuilder(
        builder: (BuildContext context, BoxConstraints box) => ListView.builder(
          controller: _sc,
          scrollDirection: Axis.horizontal,
          physics: move ? const NeverScrollableScrollPhysics() : null,
          padding: EdgeInsets.symmetric(horizontal: widget.edge),
          itemExtent: _extent,
          itemCount: move ? null : cards.length,
          itemBuilder: (BuildContext context, int i) {
            final int at = i % cards.length;
            final Widget card = Padding(
              padding: EdgeInsets.only(right: _gap),
              child: SizedBox(
                width: _w,
                height: h,
                child: Lego(node: cards[at], block: widget.block, data: widget.data, path: '${widget.path}.$at', edge: 0, inRow: true),
              ),
            );
            if (!move) {
              return card;
            }
            return AnimatedBuilder(
              animation: _sc,
              child: card,
              builder: (BuildContext context, Widget? child) {
                final double x = widget.edge + i * _extent - (_sc.hasClients ? _sc.offset : 0);
                final double coming = ((box.maxWidth - x) / _extent).clamp(0.0, 1.0);
                final double going = ((x + _extent) / _extent).clamp(0.0, 1.0);
                final double seen = coming * going;
                return Opacity(
                  opacity: (0.25 + 0.75 * seen).clamp(0.0, 1.0),
                  child: Transform.scale(scale: 0.86 + 0.14 * coming, alignment: Alignment.centerLeft, child: child),
                );
              },
            );
          },
        ),
      ),
    );
  }
}

/// _LegoInput is a text box; pressing enter runs its tap with what was typed (a search by default).
class _LegoInput extends StatefulWidget {
  const _LegoInput({required this.node});
  final Map<String, dynamic> node;

  @override
  State<_LegoInput> createState() => _LegoInputState();
}

class _LegoInputState extends State<_LegoInput> {
  final TextEditingController _text = TextEditingController();

  @override
  void dispose() {
    _text.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final HlColors c = context.hl.colors;
    final String label = legoText(widget.node['label']);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      mainAxisSize: MainAxisSize.min,
      children: <Widget>[
        if (label.isNotEmpty)
          Padding(
            padding: const EdgeInsets.only(bottom: 6),
            child: Text(
              label,
              style: TextStyle(color: c.ink, fontSize: 13, fontWeight: FontWeight.w700),
            ),
          ),
        TextField(
          controller: _text,
          textInputAction: TextInputAction.go,
          decoration: InputDecoration(
            hintText: legoText(widget.node['hint']),
            filled: true,
            fillColor: Colors.white,
            contentPadding: const EdgeInsets.symmetric(horizontal: 14, vertical: 12),
            border: OutlineInputBorder(
              borderRadius: BorderRadius.circular(14),
              borderSide: const BorderSide(color: HlBrand.lavenderLine),
            ),
            enabledBorder: OutlineInputBorder(
              borderRadius: BorderRadius.circular(14),
              borderSide: const BorderSide(color: HlBrand.lavenderLine),
            ),
          ),
          onSubmitted: (String v) {
            final String q = v.trim();
            if (q.isEmpty) {
              return;
            }
            final SduiAction? a = SduiAction.fromJson(widget.node['action']);
            runLegoAction(
              context,
              a == null ? SduiAction(type: 'open_search', target: q) : SduiAction(type: a.type, target: a.target, params: <String, String>{...a.params, 'q': q}, serviceKey: a.serviceKey),
            );
          },
        ),
      ],
    );
  }
}

/// _TailPainter draws the small point under a speech-bubble tip.
class _TailPainter extends CustomPainter {
  _TailPainter(this.colour);
  final Color colour;

  @override
  void paint(Canvas canvas, Size size) {
    final Path p = Path()
      ..moveTo(0, 0)
      ..lineTo(size.width, 0)
      ..lineTo(size.width * 0.3, size.height)
      ..close();
    canvas.drawPath(p, Paint()..color = colour);
  }

  @override
  bool shouldRepaint(_TailPainter old) => old.colour != colour;
}
