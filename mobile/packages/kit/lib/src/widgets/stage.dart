// Product stages: the 360° orbit stage (refs SHOESFASHION / bcacf98 pedestal / FASION3) and the
// media image with its fallback chain. The orbit stage turns the product photo on a drag arc with
// a 2.5D perspective; a pedestal ring sits under it. Live GLB rendering (Thermion) is a later,
// lazily loaded step for high-tier phones (MASTER_PROMPT 6.4); until then every tier gets this
// 2.5D stage, which costs nothing when idle (it only repaints while dragged).

import 'dart:math' as math;

import 'package:flutter/material.dart';
import 'package:fluentui_system_icons/fluentui_system_icons.dart';

import '../api/models.dart';
import '../theme/hl_theme.dart';
import '../i18n/strings.dart';

/// HlImage shows a server picture at a sensible size with a soft placeholder and a calm fallback
/// (a tinted panel with an icon) when the file is missing or broken — never a broken-image icon.
class HlImage extends StatelessWidget {
  /// Creates an image from a media view or a plain url.
  const HlImage({super.key, this.media, this.url, this.fit = BoxFit.cover, this.width, this.height, this.fallbackIcon = FluentIcons.image_24_regular, this.radius});

  /// media is the server's media view (preferred: it carries sizes and a fallback).
  final MediaView? media;

  /// url is a plain address when there is no media view.
  final String? url;

  /// fit is how the picture fills its box.
  final BoxFit fit;

  /// width of the box.
  final double? width;

  /// height of the box.
  final double? height;

  /// fallbackIcon is shown when there is no picture.
  final IconData fallbackIcon;

  /// radius rounds the corners.
  final double? radius;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final double dpr = MediaQuery.devicePixelRatioOf(context);
    // address is the smallest copy at least as wide as shown (never larger than needed).
    final String? address = media?.sized(((width ?? 240) * dpr).round()) ?? url;
    final Widget fallback = Container(
      width: width,
      height: height,
      color: t.colors.recess,
      alignment: Alignment.center,
      child: Icon(fallbackIcon, color: t.colors.muted, size: 28),
    );
    Widget child;
    if (address == null || address.isEmpty) {
      child = fallback;
    } else {
      child = Image.network(
        address,
        width: width,
        height: height,
        fit: fit,
        cacheWidth: width == null ? null : (width! * dpr).round(),
        gaplessPlayback: true,
        frameBuilder: (BuildContext c, Widget img, int? frame, bool sync) => sync
            ? img
            : AnimatedOpacity(opacity: frame == null ? 0 : 1, duration: t.motion.small, child: frame == null ? fallback : img),
        errorBuilder: (BuildContext c, Object e, StackTrace? s) => fallback,
      );
    }
    return radius == null ? child : ClipRRect(borderRadius: BorderRadius.circular(radius!), child: child);
  }
}

/// OrbitStage shows a product on a stage the person can drag to turn (360° arc), with a pedestal
/// ring and a "Drag to turn" handle. [dark] draws the studio stage (electronics, furniture).
class OrbitStage extends StatefulWidget {
  /// Creates a stage.
  const OrbitStage({super.key, required this.child, this.height = 320, this.dark = false, this.field, this.heroTag});

  /// child is the product picture.
  final Widget child;

  /// height is the stage height.
  final double height;

  /// dark draws the studio stage.
  final bool dark;

  /// field is the soft colour field behind the product (shoe stage colour; changes with the swatch).
  final Color? field;

  /// heroTag morphs the picture from its card.
  final Object? heroTag;

  @override
  State<OrbitStage> createState() => _OrbitStageState();
}

/// _OrbitStageState tracks the turn angle and springs back when let go.
class _OrbitStageState extends State<OrbitStage> with SingleTickerProviderStateMixin {
  /// _angle is the current turn in radians (−0.9 … 0.9 shown as a perspective turn).
  double _angle = 0;

  /// _back springs the product back to face front.
  late final AnimationController _back = AnimationController(vsync: this, duration: const Duration(milliseconds: 600))
    ..addListener(() => setState(() => _angle = _from * (1 - Curves.easeOutBack.transform(_back.value))));

  /// _from is the angle the spring started at.
  double _from = 0;

  @override
  void dispose() {
    _back.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final Color ink = widget.dark ? t.colors.ink : t.colors.ink;
    final Color field = widget.field ?? (widget.dark ? t.colors.surface : t.colors.recess);
    // turn is how far the product is turned, used for the ring highlight and the handle.
    final double turn = _angle / 0.9;
    Widget product = widget.child;
    if (widget.heroTag != null) {
      product = Hero(tag: widget.heroTag!, child: product);
    }
    return Semantics(
      label: tr('Product picture. Drag sideways to turn it.'),
      child: GestureDetector(
        onHorizontalDragStart: (_) => _back.stop(),
        onHorizontalDragUpdate: (DragUpdateDetails d) => setState(() => _angle = (_angle + d.delta.dx / 180).clamp(-0.9, 0.9)),
        onHorizontalDragEnd: (_) {
          _from = _angle;
          _back.forward(from: 0);
        },
        child: SizedBox(
          height: widget.height,
          child: Stack(alignment: Alignment.center, children: <Widget>[
            // The soft field: a radial glow on the studio, a tinted wash otherwise.
            Positioned.fill(
              child: DecoratedBox(
                decoration: BoxDecoration(
                  gradient: RadialGradient(
                    center: const Alignment(0, -0.1),
                    radius: 0.85,
                    colors: <Color>[Color.lerp(field, widget.dark ? t.colors.accent : t.colors.surface, 0.22)!, field],
                  ),
                ),
              ),
            ),
            // The pedestal ring with a bright arc that follows the turn.
            Positioned(
              bottom: widget.height * 0.1,
              child: CustomPaint(
                size: Size(widget.height * 0.95, widget.height * 0.22),
                painter: _RingPainter(turn: turn, ring: ink.withValues(alpha: 0.18), glow: t.colors.accent),
              ),
            ),
            // The product, turned with perspective.
            Transform(
              alignment: Alignment.center,
              transform: Matrix4.identity()
                ..setEntry(3, 2, 0.0012)
                ..rotateY(_angle)
                ..rotateZ(-0.04 + _angle * 0.03),
              child: SizedBox(height: widget.height * 0.72, child: product),
            ),
            // The handle: a small pill with arrows, like a dial knob on the ring.
            Positioned(
              bottom: widget.height * 0.07,
              child: Transform.translate(
                offset: Offset(turn * widget.height * 0.3, 0),
                child: Container(
                  padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 6),
                  decoration: BoxDecoration(color: t.colors.accent, borderRadius: BorderRadius.circular(t.radius.pill), boxShadow: t.softShadow),
                  child: Row(mainAxisSize: MainAxisSize.min, children: <Widget>[
                    Icon(FluentIcons.chevron_left_24_regular, size: 16, color: t.colors.onAccent),
                    Text('360°', style: t.type.caption.copyWith(color: t.colors.onAccent, fontWeight: FontWeight.w800)),
                    Icon(FluentIcons.chevron_right_24_regular, size: 16, color: t.colors.onAccent),
                  ]),
                ),
              ),
            ),
          ]),
        ),
      ),
    );
  }
}

/// _RingPainter draws the pedestal ellipse and the travelling glow arc.
class _RingPainter extends CustomPainter {
  /// Creates the painter.
  _RingPainter({required this.turn, required this.ring, required this.glow});

  /// turn is −1 … 1.
  final double turn;

  /// ring is the ellipse colour.
  final Color ring;

  /// glow is the arc colour.
  final Color glow;

  @override
  void paint(Canvas canvas, Size size) {
    final Rect r = Offset.zero & size;
    canvas.drawOval(r, Paint()
      ..style = PaintingStyle.stroke
      ..strokeWidth = 1.6
      ..color = ring);
    final double start = math.pi * 0.35 - turn * math.pi * 0.45;
    canvas.drawArc(r, start, math.pi * 0.3, false, Paint()
      ..style = PaintingStyle.stroke
      ..strokeWidth = 3
      ..strokeCap = StrokeCap.round
      ..color = glow);
  }

  @override
  bool shouldRepaint(_RingPainter old) => old.turn != turn || old.ring != ring;
}
