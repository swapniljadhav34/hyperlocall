import 'dart:async';
import 'dart:math' as math;

import 'package:flutter/material.dart';

/// The ways [MotionPager] changes from one page to the next.
///
/// slide: the next page pushes the shown one out. wipe: the next page slides in over the shown one,
/// like a curtain. stack: the pages sit in a pile, the front one flies off and the next comes
/// forward. fade: the next page fades in over the shown one.
const Set<String> pagerMotions = <String>{'slide', 'wipe', 'stack', 'fade'};

/// MotionPager shows one page at a time and moves to the next on a timer or a swipe.
///
/// [axis] is the way pages travel: horizontal (sideways) or vertical (up and down; a stack's front
/// page flies up). With [zoom] each page grows slowly while it shows. It holds still when [moving]
/// is false or the phone asks for less motion, but a swipe still turns it.
class MotionPager extends StatefulWidget {
  /// Creates the pager.
  const MotionPager({
    super.key,
    required this.count,
    required this.itemBuilder,
    this.motion = 'slide',
    this.axis = Axis.horizontal,
    this.stepMs = 0,
    this.zoom = false,
    this.moving = true,
    this.onIndex,
  });

  /// count is how many pages there are.
  final int count;

  /// itemBuilder draws page i.
  final IndexedWidgetBuilder itemBuilder;

  /// motion is one of [pagerMotions]; anything else slides.
  final String motion;

  /// axis is which way pages travel.
  final Axis axis;

  /// stepMs is how long each page shows before the next; 0 turns only on a swipe.
  final int stepMs;

  /// zoom grows each page a little while it shows.
  final bool zoom;

  /// moving lets the timer turn pages.
  final bool moving;

  /// onIndex hears the page now in front.
  final ValueChanged<int>? onIndex;

  @override
  State<MotionPager> createState() => MotionPagerState();
}

/// MotionPagerState runs the turns; tests and parents may call [turn].
class MotionPagerState extends State<MotionPager> with TickerProviderStateMixin {
  late final AnimationController _turn = AnimationController(vsync: this, duration: const Duration(milliseconds: 650));
  late final AnimationController _grow = AnimationController(vsync: this);
  Timer? _timer;
  int _at = 0;
  int _to = 0;
  int _sign = 1;
  double _drag = 0;

  /// index is the page in front.
  int get index => _at;

  String get _motion => pagerMotions.contains(widget.motion) ? widget.motion : 'slide';

  bool get _still => MediaQuery.maybeDisableAnimationsOf(context) ?? false;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    _restart();
  }

  @override
  void didUpdateWidget(MotionPager oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (_at >= widget.count) {
      _at = 0;
      _to = 0;
    }
    if (oldWidget.stepMs != widget.stepMs || oldWidget.moving != widget.moving || oldWidget.zoom != widget.zoom || oldWidget.count != widget.count) {
      _restart();
    }
  }

  void _restart() {
    _timer?.cancel();
    _timer = null;
    final bool runs = widget.moving && widget.stepMs > 0 && widget.count > 1 && !_still;
    if (runs) {
      _timer = Timer.periodic(Duration(milliseconds: widget.stepMs), (_) {
        if (mounted && TickerMode.valuesOf(context).enabled && _drag == 0) {
          turn(1);
        }
      });
    }
    _growNow();
  }

  void _growNow() {
    if (!widget.zoom || _still) {
      _grow.value = 0;
      return;
    }
    _grow.duration = Duration(milliseconds: widget.stepMs > 0 ? widget.stepMs + 650 : 6000);
    _grow.forward(from: 0);
  }

  /// turn moves one page on (sign 1) or back (sign -1).
  Future<void> turn(int sign) async {
    if (widget.count < 2 || _turn.isAnimating) {
      return;
    }
    setState(() {
      _sign = sign;
      _to = (_at + sign) % widget.count;
      if (_to < 0) {
        _to += widget.count;
      }
    });
    await _turn.forward(from: _drag.abs().clamp(0.0, 0.9));
    if (!mounted) {
      return;
    }
    setState(() {
      _at = _to;
      _drag = 0;
      _turn.value = 0;
    });
    widget.onIndex?.call(_at);
    _growNow();
  }

  void _dragBy(double delta, double size) {
    if (widget.count < 2 || _turn.isAnimating || size <= 0) {
      return;
    }
    final double next = (_drag - delta / size).clamp(-1.0, 1.0);
    if (next == 0) {
      return;
    }
    setState(() {
      _drag = next;
      _sign = next > 0 ? 1 : -1;
      _to = (_at + _sign) % widget.count;
      if (_to < 0) {
        _to += widget.count;
      }
      _turn.value = next.abs();
    });
  }

  Future<void> _dragEnd(double velocity) async {
    if (_drag == 0) {
      return;
    }
    final bool go = _drag.abs() > 0.25 || velocity.abs() > 400;
    if (go) {
      await turn(_sign);
      _restart();
      return;
    }
    await _turn.animateBack(0, duration: const Duration(milliseconds: 220));
    if (mounted) {
      setState(() => _drag = 0);
    }
  }

  @override
  void dispose() {
    _timer?.cancel();
    _turn.dispose();
    _grow.dispose();
    super.dispose();
  }

  Widget _page(int i, {bool growing = false, double grown = 0}) {
    final Widget page = KeyedSubtree(key: ValueKey<int>(i), child: widget.itemBuilder(context, i));
    if (!widget.zoom) {
      return page;
    }
    if (!growing) {
      return grown == 0 ? page : Transform.scale(scale: 1 + 0.08 * grown, child: page);
    }
    return AnimatedBuilder(
      animation: _grow,
      child: page,
      builder: (BuildContext context, Widget? child) => Transform.scale(scale: 1 + 0.08 * Curves.easeOut.transform(_grow.value), child: child),
    );
  }

  Offset _along(double f) => widget.axis == Axis.horizontal ? Offset(f, 0) : Offset(0, f);

  @override
  Widget build(BuildContext context) {
    if (widget.count == 0) {
      return const SizedBox.shrink();
    }
    return LayoutBuilder(
      builder: (BuildContext context, BoxConstraints box) {
        final double size = widget.axis == Axis.horizontal ? box.maxWidth : box.maxHeight;
        final Widget body = AnimatedBuilder(
          animation: _turn,
          builder: (BuildContext context, _) => _motion == 'stack' ? _stack(box) : _flat(),
        );
        final bool across = widget.axis == Axis.horizontal;
        return GestureDetector(
          behavior: HitTestBehavior.translucent,
          onHorizontalDragUpdate: across ? (DragUpdateDetails d) => _dragBy(d.delta.dx, size) : null,
          onHorizontalDragEnd: across ? (DragEndDetails d) => _dragEnd(d.velocity.pixelsPerSecond.dx) : null,
          onVerticalDragUpdate: across ? null : (DragUpdateDetails d) => _dragBy(d.delta.dy, size),
          onVerticalDragEnd: across ? null : (DragEndDetails d) => _dragEnd(d.velocity.pixelsPerSecond.dy),
          child: body,
        );
      },
    );
  }

  /// _flat draws slide, wipe and fade: the shown page and, while turning, the coming one.
  Widget _flat() {
    final double t = Curves.easeInOutCubic.transform(_turn.value);
    final Widget shown = _page(_at, growing: _turn.value == 0, grown: _grow.value);
    if (_turn.value == 0 || _to == _at) {
      return ClipRect(child: shown);
    }
    final Widget coming = _page(_to);
    final double s = _sign.toDouble();
    final List<Widget> layers = switch (_motion) {
      'wipe' => <Widget>[
        Transform.scale(scale: 1 - 0.05 * t, child: Opacity(opacity: 1 - 0.35 * t, child: shown)),
        FractionalTranslation(translation: _along(s * (1 - t)), child: _shadowed(coming)),
      ],
      'fade' => <Widget>[shown, Opacity(opacity: t, child: coming)],
      _ => <Widget>[
        FractionalTranslation(translation: _along(-s * t), child: shown),
        FractionalTranslation(translation: _along(s * (1 - t)), child: coming),
      ],
    };
    return ClipRect(child: Stack(fit: StackFit.expand, children: layers));
  }

  Widget _shadowed(Widget child) => DecoratedBox(
    decoration: const BoxDecoration(boxShadow: <BoxShadow>[BoxShadow(color: Color(0x40000000), blurRadius: 18)]),
    child: child,
  );

  /// _stack draws the pile: up to three pages behind the front one peek out at the far edge.
  Widget _stack(BoxConstraints box) {
    const double peek = 9;
    final int behind = math.min(widget.count - 1, 2);
    final double room = peek * behind;
    final bool across = widget.axis == Axis.horizontal;
    final double t = Curves.easeInOutCubic.transform(_turn.value);
    final double s = _sign.toDouble();
    final bool turning = _turn.value > 0 && _to != _at;

    Widget card(int i, double depth, {double fly = 0, bool growing = false}) {
      final double scale = 1 - 0.06 * depth;
      final double shift = peek * depth;
      final double angle = fly * 0.14 * (across ? -1 : 1);
      final Offset away = across ? Offset(-fly * box.maxWidth * 1.15, -fly * 24) : Offset(fly * 30, -fly * box.maxHeight * 1.15);
      return Transform.translate(
        offset: (across ? Offset(shift, 0) : Offset(0, shift)) + away,
        child: Transform.rotate(
          angle: angle,
          child: Transform.scale(
            scale: scale,
            alignment: across ? Alignment.centerRight : Alignment.bottomCenter,
            child: Opacity(
              opacity: (1 - 0.25 * depth - 0.4 * fly.abs()).clamp(0.0, 1.0),
              child: ClipRRect(borderRadius: BorderRadius.circular(16), child: _page(i, growing: growing, grown: depth == 0 ? _grow.value : 0)),
            ),
          ),
        ),
      );
    }

    int at(int k) => ((_at + k) % widget.count + widget.count) % widget.count;
    final List<Widget> pile = <Widget>[];
    if (!turning || s > 0) {
      // Forward: the front page flies off, the pile moves up one place.
      final double lift = turning ? t : 0;
      // The page coming into the pile from the back joins only when it is not already showing.
      for (int k = behind + (turning && behind + 1 < widget.count ? 1 : 0); k >= 1; k--) {
        final double depth = (k - lift).clamp(0.0, behind.toDouble());
        pile.add(Opacity(opacity: k > behind ? lift : 1, child: card(at(k), depth)));
      }
      pile.add(card(_at, 0, fly: lift, growing: !turning));
    } else {
      // Back: the previous page flies back onto the top, the pile moves down one place.
      for (int k = behind - 1; k >= 0; k--) {
        pile.add(Opacity(opacity: k + 1 > behind - 1 ? 1 - t * 0.5 : 1, child: card(at(k), (k + t).clamp(0.0, behind.toDouble()))));
      }
      pile.add(card(_to, 0, fly: 1 - t));
    }
    return Padding(
      padding: across ? EdgeInsets.only(right: room) : EdgeInsets.only(bottom: room),
      child: Stack(clipBehavior: Clip.none, fit: StackFit.expand, children: pile),
    );
  }
}
