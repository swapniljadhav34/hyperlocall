// The full-screen add-to-cart moment: the product picture arcs from the tapped card into the
// mascot's toy trolley (the exact cart_checkout pose), the trolley bounces with sparkles and a
// "+1" ticks. About 0.8 s. It never blocks taps; quick repeated adds join the same moment (one more
// item flies in and the trolley bounces again). Low-tier phones and "reduce motion" get a short pop.

import 'dart:math' as math;

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:fluentui_system_icons/fluentui_system_icons.dart';

import '../theme/hl_theme.dart';
import 'mascot_view.dart';
import 'poses.dart';

/// AddToCartFx plays the add moment. Put an [AddToCartFxHost] above the app's navigator.
abstract final class AddToCartFx {
  /// play starts (or joins) the moment. [from] is the tapped card's box in global coordinates,
  /// [image] the product picture (null flies a plain bubble).
  static void play(BuildContext context, {Rect? from, ImageProvider? image, Color? tint}) {
    final _AddToCartFxHostState? host = context.findAncestorStateOfType<_AddToCartFxHostState>() ?? _AddToCartFxHostState._current;
    host?._play(from, image, tint);
  }

  /// playFrom finds [context]'s own box and plays from it (call from the ADD button's context).
  static void playFrom(BuildContext context, {ImageProvider? image, Color? tint}) {
    final RenderObject? ro = context.findRenderObject();
    Rect? from;
    if (ro is RenderBox && ro.hasSize) {
      from = ro.localToGlobal(Offset.zero) & ro.size;
    }
    play(context, from: from, image: image, tint: tint);
  }
}

/// AddToCartFxHost draws the add moment above [child].
class AddToCartFxHost extends StatefulWidget {
  /// Creates a host.
  const AddToCartFxHost({super.key, required this.child});

  /// child is the app.
  final Widget child;

  @override
  State<AddToCartFxHost> createState() => _AddToCartFxHostState();
}

class _Flight {
  _Flight(this.controller, this.from, this.image);
  final AnimationController controller;
  final Rect? from;
  final ImageProvider? image;
}

class _AddToCartFxHostState extends State<AddToCartFxHost> with TickerProviderStateMixin {
  static _AddToCartFxHostState? _current;

  /// stage runs the mascot in (0-0.25), stays, and leaves (0.85-1).
  late final AnimationController _stage = AnimationController(vsync: this, duration: const Duration(milliseconds: 1300));

  /// bounce plays each time an item lands.
  late final AnimationController _bounce = AnimationController(vsync: this, duration: const Duration(milliseconds: 380));
  final List<_Flight> _flights = <_Flight>[];
  int _count = 0;
  Color? _tint;

  @override
  void initState() {
    super.initState();
    _current = this;
  }

  @override
  void dispose() {
    if (_current == this) {
      _current = null;
    }
    for (final _Flight f in _flights) {
      f.controller.dispose();
    }
    _stage.dispose();
    _bounce.dispose();
    super.dispose();
  }

  void _play(Rect? from, ImageProvider? image, Color? tint) {
    HapticFeedback.lightImpact();
    _tint = tint;
    final bool live = context.hl.liveMotion;
    final bool joining = _stage.isAnimating && _stage.value < 0.85;
    _count = joining ? _count + 1 : 1;
    if (!joining) {
      _stage.forward(from: 0);
    } else {
      _stage.value = math.min(_stage.value, 0.4); // keep the mascot on screen a little longer
      _stage.forward();
    }
    if (!live) {
      _bounce.forward(from: 0);
      setState(() {});
      return;
    }
    final AnimationController c = AnimationController(vsync: this, duration: const Duration(milliseconds: 560));
    final _Flight f = _Flight(c, from, image);
    c.forward().whenComplete(() {
      if (!mounted) {
        return;
      }
      _bounce.forward(from: 0);
      setState(() => _flights.remove(f));
      c.dispose();
    });
    setState(() => _flights.add(f));
  }

  @override
  Widget build(BuildContext context) {
    return Stack(
      textDirection: TextDirection.ltr,
      children: <Widget>[
        widget.child,
        Positioned.fill(
          child: IgnorePointer(
            child: AnimatedBuilder(
              animation: Listenable.merge(<Listenable>[_stage, _bounce]),
              builder: (BuildContext context, _) {
                if (_stage.value == 0 || _stage.value == 1) {
                  return const SizedBox.shrink();
                }
                return LayoutBuilder(builder: (BuildContext context, BoxConstraints box) => _scene(box.biggest));
              },
            ),
          ),
        ),
      ],
    );
  }

  Widget _scene(Size screen) {
    final double v = _stage.value;
    final double enter = Curves.easeOutBack.transform((v / 0.22).clamp(0, 1));
    final double leave = Curves.easeIn.transform(((v - 0.85) / 0.15).clamp(0, 1));
    final double show = (enter * (1 - leave)).clamp(0, 1);
    // A small moment: the mascot (about a quarter of the width) pops up near the bottom right, by
    // the cart pill, catches the product in its trolley and leaves. The big poses are kept for the
    // vertical pages.
    final double size = math.min(screen.width * 0.26, 116);
    final Offset mascotAt = Offset(screen.width - size - 18, screen.height - size - MediaQuery.paddingOf(context).bottom - 150 + (1 - show) * 90);
    final Offset trolley = mascotAt + Offset(size * 0.62, size * 0.58);
    final double b = math.sin(_bounce.value * math.pi);
    return Stack(
      children: <Widget>[
        // a soft wash that never hides the screen
        Positioned.fill(
          child: DecoratedBox(
            decoration: BoxDecoration(
              gradient: RadialGradient(
                center: const Alignment(0, 0.24),
                radius: 1.1,
                colors: <Color>[ctaEnd.withValues(alpha: 0.42 * show), ctaStart.withValues(alpha: 0.12 * show)],
              ),
            ),
          ),
        ),
        Positioned(
          left: mascotAt.dx,
          top: mascotAt.dy,
          child: Opacity(
            opacity: show,
            child: Transform(
              alignment: Alignment.bottomCenter,
              transform: Matrix4.diagonal3Values(1 + b * 0.07, 1 - b * 0.07, 1)..translateByDouble(0, -b * 10, 0, 1),
              child: MascotView(pose: MascotPose.cartCheckout, size: size, motion: MascotMotion.still, tint: _tint, hd: false),
            ),
          ),
        ),
        if (b > 0) ..._sparkles(trolley, b),
        Positioned(
          left: trolley.dx + 6,
          top: trolley.dy - size * 0.55 - b * 12,
          child: Opacity(
            opacity: show,
            child: Container(
              padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 4),
              decoration: BoxDecoration(
                gradient: const LinearGradient(colors: <Color>[ctaStart, ctaEnd]),
                borderRadius: BorderRadius.circular(999),
                boxShadow: <BoxShadow>[BoxShadow(color: ctaGlow.withValues(alpha: 0.55), blurRadius: 12, offset: const Offset(0, 4))],
              ),
              child: Text('+$_count', style: const TextStyle(fontFamily: 'Montserrat', package: 'hl_kit', color: onCta, fontWeight: FontWeight.w800, fontSize: 15, decoration: TextDecoration.none)),
            ),
          ),
        ),
        for (final _Flight f in _flights) _flight(f, trolley, screen),
      ],
    );
  }

  Widget _flight(_Flight f, Offset to, Size screen) {
    final double t = Curves.easeInOutCubic.transform(f.controller.value);
    final Offset start = f.from?.center ?? Offset(screen.width / 2, screen.height * 0.4);
    // a quadratic arc that rises above both ends
    final Offset ctrl = Offset((start.dx + to.dx) / 2, math.min(start.dy, to.dy) - 140);
    final Offset p = Offset(
      (1 - t) * (1 - t) * start.dx + 2 * (1 - t) * t * ctrl.dx + t * t * to.dx,
      (1 - t) * (1 - t) * start.dy + 2 * (1 - t) * t * ctrl.dy + t * t * to.dy,
    );
    final double d = 64 * (1 - 0.65 * t);
    return Positioned(
      left: p.dx - d / 2,
      top: p.dy - d / 2,
      child: Transform.rotate(
        angle: t * 0.6,
        child: Container(
          width: d,
          height: d,
          decoration: BoxDecoration(
            color: Colors.white,
            shape: BoxShape.circle,
            border: Border.all(color: ctaEnd, width: 2),
            boxShadow: <BoxShadow>[BoxShadow(color: ctaGlow.withValues(alpha: 0.55), blurRadius: 10)],
            image: f.image == null ? null : DecorationImage(image: f.image!, fit: BoxFit.cover),
          ),
          child: f.image == null ? const Icon(FluentIcons.add_24_filled, color: ctaEnd) : null,
        ),
      ),
    );
  }

  List<Widget> _sparkles(Offset at, double b) {
    const List<Color> colors = <Color>[Color(0xFFECD82D), Color(0xFFE40068), Color(0xFF10DCAC), Color(0xFF14B2C1), Color(0xFF5558F0), Color(0xFFDC14CA)];
    return <Widget>[
      for (int i = 0; i < 6; i++)
        Positioned(
          left: at.dx + math.cos(i * math.pi / 3) * 34 * b - 5,
          top: at.dy - 20 + math.sin(i * math.pi / 3) * 34 * b - 5,
          child: Opacity(opacity: b, child: Icon(FluentIcons.sparkle_24_filled, size: 12 + 6 * b, color: colors[i])),
        ),
    ];
  }
}
