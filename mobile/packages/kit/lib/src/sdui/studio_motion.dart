// Movement and tile looks the Studio can give a piece: a mascot that floats, a logo that pulses, a
// banner that bounces in; and the shared look of small tiles (shortcut buttons, category tiles,
// price buttons, brand logos): shape, size, colours or a gradient, and a picture behind.
// "Reduce motion" on the phone turns every movement off.

import 'package:flutter/material.dart';

import '../api/api_client.dart';
import '../api/models.dart';
import '../widgets/hl_media.dart';
import 'sdui_models.dart';

/// StudioMotion moves [child]: "float" (up and down), "pulse" (grows a little and back), "pop",
/// "bounce" or "spin" (once, as it appears), "fade", "slide_up" or "zoom" (once, as it appears).
/// Anything else, or reduce motion, draws it still.
class StudioMotion extends StatefulWidget {
  /// Creates the movement.
  const StudioMotion({super.key, required this.kind, required this.child});

  /// kind is the movement's name.
  final String kind;

  /// child is what moves.
  final Widget child;

  /// loops are the movements that keep going; the rest play once.
  static const Set<String> loops = <String>{'float', 'pulse'};

  /// once are the movements that play once as the piece appears.
  static const Set<String> once = <String>{'pop', 'bounce', 'spin', 'fade', 'slide_up', 'zoom'};

  @override
  State<StudioMotion> createState() => _StudioMotionState();
}

// TickerProviderStateMixin (not the single one): changing the movement in the Studio, or turning
// reduce motion off and on, makes a new controller, and the single mixin allows only one ever.
class _StudioMotionState extends State<StudioMotion> with TickerProviderStateMixin {
  AnimationController? _c;

  bool get _moves => StudioMotion.loops.contains(widget.kind) || StudioMotion.once.contains(widget.kind);

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    _setUp();
  }

  @override
  void didUpdateWidget(StudioMotion old) {
    super.didUpdateWidget(old);
    if (old.kind != widget.kind) {
      _c?.dispose();
      _c = null;
      _setUp();
    }
  }

  void _setUp() {
    final bool still = MediaQuery.maybeDisableAnimationsOf(context) ?? false;
    if (!_moves || still) {
      _c?.dispose();
      _c = null;
      return;
    }
    if (_c != null) {
      return;
    }
    final bool loop = StudioMotion.loops.contains(widget.kind);
    _c = AnimationController(vsync: this, duration: Duration(milliseconds: loop ? 1800 : 650));
    if (loop) {
      _c!.repeat(reverse: true);
    } else {
      _c!.forward();
    }
  }

  @override
  void dispose() {
    _c?.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final AnimationController? c = _c;
    if (c == null) {
      return widget.child;
    }
    return AnimatedBuilder(
      animation: c,
      child: widget.child,
      builder: (BuildContext context, Widget? child) {
        final double t = c.value;
        switch (widget.kind) {
          case 'float':
            return Transform.translate(offset: Offset(0, -5 * Curves.easeInOut.transform(t)), child: child);
          case 'pulse':
            return Transform.scale(scale: 1 + 0.06 * Curves.easeInOut.transform(t), child: child);
          case 'pop':
            return Transform.scale(scale: Curves.easeOutBack.transform(t).clamp(0.0, 1.2), child: child);
          case 'bounce':
            return Transform.translate(offset: Offset(0, 40 * (1 - Curves.bounceOut.transform(t))), child: Opacity(opacity: t.clamp(0.0, 1.0), child: child));
          case 'spin':
            return Transform.rotate(angle: (1 - Curves.easeOutCubic.transform(t)) * 6.283, child: child);
          case 'fade':
            return Opacity(opacity: t, child: child);
          case 'slide_up':
            return Transform.translate(offset: Offset(0, 30 * (1 - Curves.easeOutCubic.transform(t))), child: Opacity(opacity: t, child: child));
          case 'zoom':
            return Transform.scale(scale: 0.85 + 0.15 * Curves.easeOutCubic.transform(t), child: Opacity(opacity: t, child: child));
        }
        return child!;
      },
    );
  }
}

/// TileLook is the look the Studio gave a block's small tiles (props tile_shape, tile_size,
/// tile_bg_color, tile_bg_end_color, tile_bg_media, name_color, motion).
class TileLook {
  /// Reads the look from [b], with [shape] as the usual shape.
  TileLook(SduiBlock b, {String shape = 'rounded'})
    : shape = b.str('tile_shape').isEmpty ? shape : b.str('tile_shape'),
      size = b.str('tile_size').isEmpty ? 'medium' : b.str('tile_size'),
      from = parseHex(b.str('tile_bg_color')),
      to = parseHex(b.str('tile_bg_end_color')),
      picture = MediaView.fromJson(b.props['tile_bg_media']),
      ink = parseHex(b.str('name_color')),
      motion = b.str('motion');

  /// shape is rounded, circle, square, pill or none.
  final String shape;

  /// size is small, medium, large or xl.
  final String size;

  /// from and to are the tile colour and its gradient's second colour (null: the usual).
  final Color? from, to;

  /// picture is drawn behind every tile.
  final MediaView? picture;

  /// ink is the words colour (null: the usual).
  final Color? ink;

  /// motion is the tiles' movement.
  final String motion;

  /// scale is the size as a factor of the medium tile.
  double get scale => switch (size) { 'small' => 0.8, 'large' => 1.25, 'xl' => 1.55, _ => 1.0 };

  /// radius is the corner for a tile [side] wide.
  BorderRadius radius(double side) => switch (shape) {
    'circle' || 'pill' => BorderRadius.circular(side),
    'square' => BorderRadius.circular(4),
    'none' => BorderRadius.zero,
    _ => BorderRadius.circular(side * 0.24),
  };

  /// tile draws [child] on a tile [w] by [h]: its colours ([fromHere]/[toHere] for this tile first,
  /// then the block's, then [usual]), its picture ([pictureHere] first) and its shape.
  Widget tile({
    required Widget child,
    double? w,
    double? h,
    Color? usual,
    Color? fromHere,
    Color? toHere,
    MediaView? pictureHere,
    EdgeInsets pad = EdgeInsets.zero,
    BoxBorder? border,
    List<BoxShadow>? shadow,
  }) {
    final Color? a = fromHere ?? from;
    final Color? z = fromHere != null ? toHere : (toHere ?? to);
    final MediaView? pic = pictureHere ?? picture;
    final bool bare = shape == 'none';
    final BorderRadius r = radius((w ?? h ?? 80));
    final BoxShape boxShape = shape == 'circle' ? BoxShape.circle : BoxShape.rectangle;
    final Gradient? g = !bare && a != null && z != null ? LinearGradient(begin: Alignment.topLeft, end: Alignment.bottomRight, colors: <Color>[a, z]) : null;
    Widget body = Padding(padding: pad, child: child);
    if (pic != null && !bare) {
      body = Stack(fit: StackFit.expand, children: <Widget>[HlMedia(pic, fit: BoxFit.cover, background: Colors.transparent), body]);
    }
    return Container(
      width: w,
      height: h,
      clipBehavior: Clip.antiAlias,
      decoration: BoxDecoration(
        shape: boxShape,
        borderRadius: boxShape == BoxShape.circle ? null : r,
        color: bare ? null : (g == null ? (a ?? usual) : null),
        gradient: g,
        border: bare ? null : border,
        boxShadow: bare ? null : shadow,
      ),
      child: body,
    );
  }
}

/// ownFor is the Studio's own settings for one item of a list prop ([key], e.g. own_tiles) whose
/// [idKey] (category_id, brand_id) is [id]; empty when none.
Map<String, dynamic> ownFor(SduiBlock b, String key, String idKey, String id) {
  for (final Map<String, dynamic> m in b.list(key)) {
    if (asString(m[idKey]) == id && id.isNotEmpty) {
      return m;
    }
  }
  return const <String, dynamic>{};
}

/// wordsOf reads words that may be a plain string or {en, hi, mr}.
String wordsOf(Object? v) => v is String ? v : (v is Map ? asString(v['en']) : '');

/// BlockBox draws the box the Studio can put around any block: a background (a colour, a
/// gradient or a picture), the space inside and outside, corners, a border and a shadow. With none
/// of them set it returns [child] as it is.
class BlockBox extends StatelessWidget {
  /// Creates the box.
  const BlockBox({super.key, required this.block, required this.child});

  /// block holds the box_* settings.
  final SduiBlock block;

  /// child is the block itself.
  final Widget child;

  /// isSet says whether [b] has any box setting worth drawing.
  static bool isSet(SduiBlock b) {
    final Map<String, dynamic> p = b.props;
    double n(String k) => (p[k] is num) ? (p[k] as num).toDouble() : 0;
    return parseHex(asString(p['box_bg_color'])) != null ||
        MediaView.fromJson(p['box_bg_media']) != null ||
        parseHex(asString(p['box_border_color'])) != null && n('box_border') > 0 ||
        n('box_pad') > 0 ||
        n('box_margin') > 0 ||
        n('box_corner') > 0 ||
        const <String>{'soft', 'strong'}.contains(asString(p['box_shadow']));
  }

  @override
  Widget build(BuildContext context) {
    if (!isSet(block)) {
      return child;
    }
    final Map<String, dynamic> p = block.props;
    double n(String k, double hi) => ((p[k] is num) ? (p[k] as num).toDouble() : 0).clamp(0, hi).toDouble();
    final Color? from = parseHex(asString(p['box_bg_color']));
    final Color? to = from == null ? null : parseHex(asString(p['box_bg_end_color']));
    final MediaView? pic = MediaView.fromJson(p['box_bg_media']);
    final Color? line = parseHex(asString(p['box_border_color']));
    final double border = line == null ? 0 : n('box_border', 6);
    final BorderRadius radius = BorderRadius.circular(n('box_corner', 40));
    final String shadow = asString(p['box_shadow']);
    return Padding(
      padding: EdgeInsets.all(n('box_margin', 32)),
      child: Container(
        clipBehavior: Clip.antiAlias,
        decoration: BoxDecoration(
          color: to == null ? from : null,
          gradient: to == null ? null : LinearGradient(begin: Alignment.topLeft, end: Alignment.bottomRight, colors: <Color>[from!, to]),
          borderRadius: radius,
          border: border > 0 ? Border.all(color: line!, width: border) : null,
          boxShadow: switch (shadow) {
            'soft' => const <BoxShadow>[BoxShadow(color: Color(0x1A2A1B5E), blurRadius: 12, offset: Offset(0, 4))],
            'strong' => const <BoxShadow>[BoxShadow(color: Color(0x332A1B5E), blurRadius: 24, offset: Offset(0, 10))],
            _ => null,
          },
        ),
        child: Stack(
          fit: StackFit.passthrough,
          children: <Widget>[
            if (pic != null) Positioned.fill(child: HlMedia(pic)),
            Padding(padding: EdgeInsets.all(n('box_pad', 32)), child: child),
          ],
        ),
      ),
    );
  }
}
