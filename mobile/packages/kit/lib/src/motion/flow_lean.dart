// Flow lean and touch field: cards that answer the moving finger.
//
// Two effects share one scope:
// 1. Flow lean — while a finger drags a list, the cards on screen lean back slightly in the
//    direction of travel and trail a few pixels, as if the content had weight; when the finger slows
//    or lets go they settle flat. Driven by the real scroll speed only (never a timer); no work at
//    all while the list is still.
// 2. Touch field — while a finger presses one card, the cards around it lean gently away from the
//    finger, strongest for the nearest and fading with distance, like a ripple through the grid. As
//    the finger moves the field moves with it; when it lifts, the cards spring back.
// Both are off in reduce motion and on low-tier phones.
//
// Use: a page (HlPage and the app shells do this already) wraps its body in [LeanScope]; cards wrap
// themselves in [Lean] (HlCard and BentoTile do). Pressable reports the finger with [reportTouch].
// A [Lean] outside any scope simply shows its child.

import 'package:flutter/material.dart';
import 'package:flutter/scheduler.dart';

import '../theme/hl_theme.dart';

/// fullLeanPixels is the scroll travel in one frame that gives the full lean.
const double fullLeanPixels = 36;

/// maxLeanRadians is the largest scroll lean of a card (about 5 degrees).
const double maxLeanRadians = 0.09;

/// maxShiftPixels is how far a card trails the scroll at full lean.
const double maxShiftPixels = 5;

/// fieldReachPixels is how far from the finger the touch field reaches.
const double fieldReachPixels = 300;

/// maxFieldRadians is the largest lean of a neighbour card away from the finger (about 4 degrees).
const double maxFieldRadians = 0.07;

/// leanFor turns one frame's scroll travel into a lean from -1 to 1 (pure, so it can be tested).
double leanFor(double scrollDelta) => (scrollDelta / fullLeanPixels).clamp(-1.0, 1.0);

/// FieldPush is how a card answers the touch field: the direction away from the finger (unit
/// vector) and the strength (0 = untouched, 1 = right next to the finger).
@immutable
class FieldPush {
  /// Creates a push.
  const FieldPush({this.dx = 0, this.dy = 0, this.strength = 0});

  /// dx is the sideways direction away from the finger (-1 … 1).
  final double dx;

  /// dy is the up/down direction away from the finger (-1 … 1).
  final double dy;

  /// strength is how strongly the card leans (0 … 1).
  final double strength;

  /// none is no push.
  static const FieldPush none = FieldPush();

  /// lerp blends two pushes (for the smooth follow and the spring back).
  static FieldPush lerp(FieldPush a, FieldPush b, double t) =>
      FieldPush(dx: a.dx + (b.dx - a.dx) * t, dy: a.dy + (b.dy - a.dy) * t, strength: a.strength + (b.strength - a.strength) * t);

  @override
  bool operator ==(Object other) => other is FieldPush && other.dx == dx && other.dy == dy && other.strength == strength;

  @override
  int get hashCode => Object.hash(dx, dy, strength);
}

/// fieldPushFor works out a card's push from the finger (pure, so it can be tested). A card under
/// the finger gets no push (the card itself answers the finger through Pressable).
FieldPush fieldPushFor({required Rect card, required Offset? finger}) {
  if (finger == null || card.isEmpty || card.contains(finger)) {
    return FieldPush.none;
  }
  final Offset away = card.center - finger;
  final double distance = away.distance;
  if (distance <= 0 || distance >= fieldReachPixels) {
    return FieldPush.none;
  }
  final double strength = 1 - distance / fieldReachPixels;
  return FieldPush(dx: away.dx / distance, dy: away.dy / distance, strength: strength * strength);
}

/// leanTransform is a card's transform for a scroll [lean] (-1 … 1) and a touch-field [push].
Matrix4 leanTransform(double lean, double strength, FieldPush push) {
  if (lean == 0 && push.strength == 0) {
    return Matrix4.identity(); // still: no 3D work at all
  }
  final double sink = 1 - 0.02 * push.strength;
  return Matrix4.identity()
    ..setEntry(3, 2, 0.0012)
    ..translateByDouble(0, lean * maxShiftPixels * strength, 0, 1)
    // The near edge (towards the finger) dips, so the card tips away from it.
    ..rotateX(lean * maxLeanRadians * strength - push.dy * maxFieldRadians * push.strength)
    ..rotateY(push.dx * maxFieldRadians * push.strength)
    ..scaleByDouble(sink, sink, 1, 1);
}

/// reportTouch tells the nearest [LeanScope] where a pressing finger is on screen (null when it lifts).
void reportTouch(BuildContext context, Offset? globalFinger) {
  final _LeanShare? share = context.getInheritedWidgetOfExactType<_LeanShare>();
  if (share != null && share.touch.value != globalFinger) {
    share.touch.value = globalFinger;
  }
}

/// LeanScope measures the scroll speed and the pressing finger and shares them with the [Lean] cards inside.
class LeanScope extends StatefulWidget {
  /// Creates a scope around [child] (usually a page body).
  const LeanScope({super.key, required this.child});

  /// child is the scrolling content.
  final Widget child;

  @override
  State<LeanScope> createState() => _LeanScopeState();
}

/// _LeanScopeState turns scroll updates into a smooth lean value and holds the finger place.
class _LeanScopeState extends State<LeanScope> with SingleTickerProviderStateMixin {
  /// _lean is the shared scroll lean (-1 … 1); 0 when still.
  final ValueNotifier<double> _lean = ValueNotifier<double>(0);

  /// _touch is the pressing finger's place on screen, or null.
  final ValueNotifier<Offset?> _touch = ValueNotifier<Offset?>(null);

  /// _target is where the lean is heading; it fades to 0 when the scroll stops.
  double _target = 0;

  /// _ticker smooths the lean frame by frame; it runs only while something moves.
  late final Ticker _ticker = createTicker(_tick);

  @override
  void dispose() {
    _ticker.dispose();
    _lean.dispose();
    _touch.dispose();
    super.dispose();
  }

  /// _onScroll reads each vertical scroll step. A scroll also ends any touch field (the press was
  /// cancelled by the scroll).
  bool _onScroll(ScrollNotification n) {
    if (n.metrics.axis == Axis.vertical && n is ScrollUpdateNotification && n.scrollDelta != null) {
      _target = leanFor(n.scrollDelta!);
      _touch.value = null;
      if (!_ticker.isActive) {
        _ticker.start();
      }
    }
    return false; // let other listeners see the scroll too
  }

  /// _tick moves the lean a quarter of the way to its target each frame, and lets the target fade.
  void _tick(Duration _) {
    final double next = _lean.value + (_target - _lean.value) * 0.25;
    _target *= 0.82;
    if (next.abs() < 0.002 && _target.abs() < 0.002) {
      _lean.value = 0;
      _ticker.stop();
      return;
    }
    _lean.value = next;
  }

  @override
  Widget build(BuildContext context) {
    if (!context.hl.liveMotion) {
      return widget.child;
    }
    return NotificationListener<ScrollNotification>(
      onNotification: _onScroll,
      child: _LeanShare(lean: _lean, touch: _touch, child: widget.child),
    );
  }
}

/// _LeanShare hands the lean and the finger down to the cards (they listen; this never rebuilds them).
class _LeanShare extends InheritedWidget {
  /// Creates the share.
  const _LeanShare({required this.lean, required this.touch, required super.child});

  /// lean is the shared scroll lean.
  final ValueNotifier<double> lean;

  /// touch is the pressing finger's place on screen.
  final ValueNotifier<Offset?> touch;

  @override
  bool updateShouldNotify(_LeanShare old) => old.lean != lean || old.touch != touch;
}

/// Lean makes a card lean with the scroll and away from a nearby pressing finger inside a [LeanScope].
class Lean extends StatelessWidget {
  /// Creates a leaning card. [strength] scales the scroll lean (1 = normal; smaller for big cards).
  const Lean({super.key, required this.child, this.strength = 1});

  /// child is the card.
  final Widget child;

  /// strength scales the scroll lean.
  final double strength;

  @override
  Widget build(BuildContext context) {
    final _LeanShare? share = context.dependOnInheritedWidgetOfExactType<_LeanShare>();
    if (share == null) {
      return child;
    }
    return ListenableBuilder(
      listenable: Listenable.merge(<Listenable>[share.lean, share.touch]),
      child: child,
      builder: (BuildContext c, Widget? child) {
        // Where the card sits only matters while a finger is down; asking a card the list has not
        // laid out yet (below the fold) for its place would fail, so it is not asked otherwise.
        final Offset? finger = share.touch.value;
        final FieldPush push = finger == null ? FieldPush.none : fieldPushFor(card: _screenRect(c), finger: finger);
        return TweenAnimationBuilder<FieldPush>(
          tween: _FieldTween(end: push),
          // The field follows the finger quickly and springs back when it lifts.
          duration: share.touch.value == null ? const Duration(milliseconds: 520) : const Duration(milliseconds: 160),
          curve: share.touch.value == null ? const ElasticOutCurve(0.8) : Curves.easeOut,
          child: child,
          builder: (BuildContext c2, FieldPush p, Widget? child) =>
              Transform(alignment: Alignment.center, transform: leanTransform(share.lean.value, strength, p), child: child),
        );
      },
    );
  }

  /// _screenRect is where this card was drawn on screen in the last frame (empty before the first).
  Rect _screenRect(BuildContext context) {
    final RenderObject? box = context.findRenderObject();
    if (box is! RenderBox || !box.attached || !box.hasSize) {
      return Rect.zero;
    }
    return box.localToGlobal(Offset.zero) & box.size;
  }
}

/// _FieldTween animates between two pushes.
class _FieldTween extends Tween<FieldPush> {
  /// Creates the tween.
  _FieldTween({super.end});

  @override
  FieldPush lerp(double t) => FieldPush.lerp(begin ?? FieldPush.none, end ?? FieldPush.none, t);
}
