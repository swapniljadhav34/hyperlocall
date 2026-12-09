// Press feedback within 100 ms on every tappable thing, and touch that feels alive.
//
// Every tappable surface in the three apps goes through Pressable, so this one file decides how a
// finger feels everywhere:
// - Tiles and cards (anything larger than a button) lean in 3D towards the finger, a soft light
//   follows the finger across the surface, and on release they spring back to flat.
// - Buttons and chips lean a few pixels towards the finger, sink a little, and spring back.
// - Every tap ends with a soft light "bloom" that grows from the exact point the finger touched.
// The theme's press setting still applies ("none" switches all of this off). On low-tier phones and
// when the person asks for less motion, only the plain sink/scale is used: no tilt, light or bloom.
// The tilt follows the finger only while it rests; once the finger moves far enough to scroll, the
// press is cancelled and the surface relaxes, so scrolling never fights with the tilt.

import 'dart:math' as math;

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../theme/hl_theme.dart';
import 'flow_lean.dart';

/// hlHaptic plays the theme's haptic for a tap ("off", "light" or "medium").
void hlHaptic(BuildContext context, {bool strong = false}) {
  // level is the theme's haptic setting.
  final String level = context.hl.tokens.haptics;
  if (level == 'off') {
    return;
  }
  if (strong || level == 'medium') {
    HapticFeedback.mediumImpact();
  } else {
    HapticFeedback.lightImpact();
  }
}

/// PressFeel is how a surface answers the finger.
enum PressFeel {
  /// auto picks tile for large surfaces and button for small ones (decided at the touch).
  auto,

  /// tile leans in 3D towards the finger with a following light (cards, bento tiles).
  tile,

  /// button leans a few pixels towards the finger and sinks (pills, chips, icons).
  button,
}

/// tileMinWidth and tileMinHeight are the smallest size that counts as a tile in [PressFeel.auto].
const double tileMinWidth = 120;

/// tileMinHeight is the smallest tile height in [PressFeel.auto].
const double tileMinHeight = 88;

/// maxTiltRadians is the largest 3D lean of a tile (about 7 degrees).
const double maxTiltRadians = 0.12;

/// maxNudgePixels is how far a button leans towards the finger.
const double maxNudgePixels = 3;

/// releaseSpring is the settle after the finger lifts: one soft overshoot and a small echo.
const Curve releaseSpring = ElasticOutCurve(0.8);

/// TouchState is where the finger is on a surface and how far it is pressed, as one animatable value.
@immutable
class TouchState {
  /// Creates a touch state. [x] and [y] run from -1 (left/top) to 1 (right/bottom).
  const TouchState({this.x = 0, this.y = 0, this.press = 0});

  /// x is the finger's place across the surface (-1 left edge … 1 right edge).
  final double x;

  /// y is the finger's place down the surface (-1 top edge … 1 bottom edge).
  final double y;

  /// press is 0 at rest and 1 when fully pressed.
  final double press;

  /// rest is the flat, untouched state.
  static const TouchState rest = TouchState();

  /// lerp blends two states (used by the spring animation).
  static TouchState lerp(TouchState a, TouchState b, double t) =>
      TouchState(x: a.x + (b.x - a.x) * t, y: a.y + (b.y - a.y) * t, press: a.press + (b.press - a.press) * t);

  @override
  bool operator ==(Object other) => other is TouchState && other.x == x && other.y == y && other.press == press;

  @override
  int get hashCode => Object.hash(x, y, press);
}

/// _TouchTween animates between two touch states.
class _TouchTween extends Tween<TouchState> {
  /// Creates the tween.
  _TouchTween({super.end});

  @override
  TouchState lerp(double t) => TouchState.lerp(begin ?? TouchState.rest, end ?? TouchState.rest, t);
}

/// tileTransform is the 3D lean of a tile for a touch: the surface dips under the finger, as if the
/// finger pushed that spot down, and the whole tile sinks a little.
Matrix4 tileTransform(TouchState s) {
  if (s.press == 0) {
    return Matrix4.identity(); // at rest: no 3D work at all
  }
  final double scale = 1 - 0.035 * s.press;
  return Matrix4.identity()
    ..setEntry(3, 2, 0.0012) // perspective, so the lean looks 3D
    ..rotateX(s.y * maxTiltRadians * s.press)
    ..rotateY(-s.x * maxTiltRadians * s.press)
    ..scaleByDouble(scale, scale, 1, 1);
}

/// buttonTransform is the small lean of a button towards the finger, with a sink.
Matrix4 buttonTransform(TouchState s) {
  final double scale = 1 - 0.04 * s.press;
  return Matrix4.translationValues(s.x * maxNudgePixels * s.press, s.y * maxNudgePixels * s.press + 1.2 * s.press, 0)..scaleByDouble(scale, scale, 1, 1);
}

/// Pressable wraps a child so it answers the finger and calls [onTap].
class Pressable extends StatefulWidget {
  /// Creates a pressable area. [semanticLabel] is read by screen readers.
  const Pressable({
    super.key,
    required this.child,
    this.onTap,
    this.onLongPress,
    this.semanticLabel,
    this.haptic = true,
    this.button = true,
    this.feel = PressFeel.auto,
    this.radius,
  });

  /// child is what is shown.
  final Widget child;

  /// onTap runs on tap; null disables the press effect.
  final VoidCallback? onTap;

  /// onLongPress runs on a long press.
  final VoidCallback? onLongPress;

  /// semanticLabel names the action for screen readers.
  final String? semanticLabel;

  /// haptic plays the theme's tap haptic.
  final bool haptic;

  /// button marks this as a button for screen readers.
  final bool button;

  /// feel is how the surface answers the finger (auto by size unless set).
  final PressFeel feel;

  /// radius is the surface's corner radius, so the light stays inside its shape (default: the
  /// theme's large radius for tiles, a pill for buttons).
  final double? radius;

  @override
  State<Pressable> createState() => _PressableState();
}

/// _PressableState tracks the finger.
class _PressableState extends State<Pressable> {
  /// _target is the touch state the surface is moving towards.
  TouchState _target = TouchState.rest;

  /// _down is true while the finger is on the surface.
  bool _down = false;

  /// _tile is true when this touch uses the tile feel (decided when the finger lands).
  bool _tile = false;

  /// _bloomAt is where the last tap's light bloom starts (in the surface's own pixels).
  Offset? _bloomAt;

  /// _bloomCount changes on each tap so the bloom animation restarts.
  int _bloomCount = 0;

  /// _enabled is true when the surface does something on tap or long press.
  bool get _enabled => widget.onTap != null || widget.onLongPress != null;

  /// _focused is true while a keyboard/switch user has this surface focused (web, admin console,
  /// external keyboards); it draws a visible ring since there is no finger to show where "here" is.
  bool _focused = false;

  /// _place turns a finger position into the -1…1 place across the surface.
  TouchState _place(Offset local, {required double press}) {
    final Size size = context.size ?? Size.zero;
    if (size.isEmpty) {
      return TouchState(press: press);
    }
    final double x = (local.dx / size.width * 2 - 1).clamp(-1.0, 1.0);
    final double y = (local.dy / size.height * 2 - 1).clamp(-1.0, 1.0);
    return TouchState(x: x, y: y, press: press);
  }

  /// _decideFeel picks tile or button for this touch.
  bool _decideFeel() {
    switch (widget.feel) {
      case PressFeel.tile:
        return true;
      case PressFeel.button:
        return false;
      case PressFeel.auto:
        final Size size = context.size ?? Size.zero;
        return size.width >= tileMinWidth && size.height >= tileMinHeight;
    }
  }

  /// _press starts a touch at [local]; [global] is told to the touch field so neighbours lean away.
  void _press(Offset local, Offset global, bool live) {
    if (!mounted) {
      return;
    }
    if (live) {
      reportTouch(context, global);
    }
    setState(() {
      _down = true;
      _tile = _decideFeel();
      _target = _place(local, press: 1);
    });
  }

  /// _follow moves the lean (and the touch field) with the finger while it rests on the surface.
  void _follow(Offset local, Offset global) {
    if (_down && mounted) {
      reportTouch(context, global);
      setState(() => _target = _place(local, press: 1));
    }
  }

  /// _release lets the surface spring back to flat.
  void _release() {
    if (_down && mounted) {
      reportTouch(context, null);
      setState(() {
        _down = false;
        _target = TouchState(x: _target.x, y: _target.y);
      });
    }
  }

  /// _tapped plays the haptic and the bloom, then runs the action.
  void _tapped(BuildContext context, bool live) {
    if (widget.haptic) {
      hlHaptic(context);
    }
    if (live) {
      final Size size = this.context.size ?? Size.zero;
      setState(() {
        _bloomAt = Offset((_target.x + 1) / 2 * size.width, (_target.y + 1) / 2 * size.height);
        _bloomCount++;
      });
    }
    widget.onTap!();
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final bool enabled = _enabled;
    // style is the theme's press reaction ("sink", "scale" or "none").
    final String style = t.tokens.press;
    // live is true when the full touch motion may run (not in reduce motion or on low-tier phones).
    final bool live = enabled && style != 'none' && t.liveMotion;

    Widget surface;
    if (!live) {
      // The plain press: a sink or scale as the theme says.
      final double scale = !_down || style == 'none' ? 1 : (style == 'scale' ? 0.95 : 0.975);
      final double sink = !_down || style != 'sink' ? 0 : 1.5;
      surface = AnimatedContainer(
        duration: t.motion.press,
        curve: Curves.easeOut,
        transform: Matrix4.translationValues(0, sink, 0)..scaleByDouble(scale, scale, 1, 1),
        transformAlignment: Alignment.center,
        child: widget.child,
      );
    } else {
      // radius keeps the light inside the surface's corners.
      final double radius = widget.radius ?? (_tile ? t.radius.lg : t.radius.pill);
      surface = TweenAnimationBuilder<TouchState>(
        tween: _TouchTween(end: _target),
        // Following the finger is quick; letting go is a springy settle.
        duration: _down ? const Duration(milliseconds: 90) : const Duration(milliseconds: 520),
        curve: _down ? Curves.easeOut : releaseSpring,
        child: widget.child,
        builder: (BuildContext c, TouchState s, Widget? child) {
          return Transform(
            alignment: Alignment.center,
            transform: _tile ? tileTransform(s) : buttonTransform(s),
            child: Stack(
              fit: StackFit.passthrough,
              children: <Widget>[
                child!,
                // The light layers exist only while touched or blooming, so resting lists stay cheap.
                // They come after the child, so adding them never rebuilds the child itself.
                if (s.press.abs() > 0.001 || _bloomAt != null)
                  Positioned.fill(
                    child: IgnorePointer(
                      child: ClipRRect(
                        borderRadius: BorderRadius.circular(radius),
                        child: CustomPaint(
                          painter: _TouchLightPainter(touch: s, glow: _tile, light: t.colors.surface, shade: t.colors.ink, night: t.isNight),
                          child: _bloomAt == null
                              ? null
                              : TweenAnimationBuilder<double>(
                                  key: ValueKey<int>(_bloomCount),
                                  tween: Tween<double>(begin: 0, end: 1),
                                  duration: const Duration(milliseconds: 480),
                                  curve: Curves.easeOutCubic,
                                  onEnd: () {
                                    if (mounted) {
                                      setState(() => _bloomAt = null);
                                    }
                                  },
                                  builder: (BuildContext c2, double p, Widget? _) => CustomPaint(
                                    painter: _BloomPainter(at: _bloomAt!, progress: p, light: t.colors.surface, night: t.isNight),
                                  ),
                                ),
                        ),
                      ),
                    ),
                  ),
              ],
            ),
          );
        },
      );
    }

    return FocusableActionDetector(
      // Lets a keyboard or switch-control user (notably the admin web console, which has no
      // finger) reach and activate every Pressable, not just tap/mouse users.
      enabled: enabled,
      onShowFocusHighlight: (bool v) => setState(() => _focused = v),
      actions: <Type, Action<Intent>>{
        ActivateIntent: CallbackAction<ActivateIntent>(onInvoke: (_) {
          if (widget.onTap != null) {
            _tapped(context, live);
          }
          return null;
        }),
      },
      child: Semantics(
        button: widget.button && enabled,
        enabled: enabled,
        label: widget.semanticLabel,
        child: Container(
          foregroundDecoration: _focused
              ? BoxDecoration(
                  border: Border.all(color: t.colors.accent, width: 2),
                  borderRadius: BorderRadius.circular(widget.radius ?? (_tile ? t.radius.lg : t.radius.pill)),
                )
              : null,
          child: Listener(
            // The Listener follows the finger without joining the gesture arena, so scrolling still wins.
            onPointerMove: live ? (PointerMoveEvent e) => _follow(e.localPosition, e.position) : null,
            child: GestureDetector(
              behavior: HitTestBehavior.opaque,
              onTapDown: enabled ? (TapDownDetails d) => _press(d.localPosition, d.globalPosition, live) : null,
              onTapUp: enabled ? (_) => _release() : null,
              onTapCancel: _release,
              onTap: widget.onTap == null ? null : () => _tapped(context, live),
              onLongPress: widget.onLongPress,
              child: surface,
            ),
          ),
        ),
      ),
    );
  }
}

/// _TouchLightPainter draws the light that follows the finger: on a tile, a soft highlight under
/// the finger and a faint shade on the far side (as if lit from the finger); on a button, only a
/// small highlight. Nothing is drawn at rest.
class _TouchLightPainter extends CustomPainter {
  /// Creates the painter.
  _TouchLightPainter({required this.touch, required this.glow, required this.light, required this.shade, required this.night});

  /// touch is the finger place and press depth.
  final TouchState touch;

  /// glow is true for tiles (full light and shade).
  final bool glow;

  /// light is the highlight colour (the theme's surface colour).
  final Color light;

  /// shade is the far-side shade colour (the theme's ink colour).
  final Color shade;

  /// night is true in the night palette (the light is softer there).
  final bool night;

  @override
  void paint(Canvas canvas, Size size) {
    if (touch.press < 0.01 || size.isEmpty) {
      return;
    }
    final Offset finger = Offset((touch.x + 1) / 2 * size.width, (touch.y + 1) / 2 * size.height);
    final double reach = size.longestSide * (glow ? 0.75 : 0.6);
    final double strength = (night ? 0.16 : 0.34) * touch.press;
    final Paint highlight = Paint()
      ..shader = RadialGradient(
        colors: <Color>[
          light.withValues(alpha: strength),
          light.withValues(alpha: 0),
        ],
      ).createShader(Rect.fromCircle(center: finger, radius: reach));
    canvas.drawRect(Offset.zero & size, highlight);
    if (glow) {
      // The far side of the tile turns slightly away from the light.
      final Offset far = Offset(size.width - finger.dx, size.height - finger.dy);
      final Paint dim = Paint()
        ..shader = RadialGradient(
          colors: <Color>[
            shade.withValues(alpha: 0.07 * touch.press),
            shade.withValues(alpha: 0),
          ],
        ).createShader(Rect.fromCircle(center: far, radius: reach));
      canvas.drawRect(Offset.zero & size, dim);
    }
  }

  @override
  bool shouldRepaint(_TouchLightPainter old) => old.touch != touch || old.glow != glow || old.light != light || old.night != night;
}

/// _BloomPainter draws the tap's light bloom: a soft ring of light growing from the touch point and
/// fading as it spreads across the surface.
class _BloomPainter extends CustomPainter {
  /// Creates the painter.
  _BloomPainter({required this.at, required this.progress, required this.light, required this.night});

  /// at is where the finger touched.
  final Offset at;

  /// progress runs 0 → 1 over the bloom.
  final double progress;

  /// light is the bloom colour (the theme's surface colour).
  final Color light;

  /// night is true in the night palette.
  final bool night;

  @override
  void paint(Canvas canvas, Size size) {
    if (progress >= 1 || size.isEmpty) {
      return;
    }
    // radius reaches the farthest corner, so the bloom covers the whole surface.
    final double far = <double>[
      at.distance,
      (at - Offset(size.width, 0)).distance,
      (at - Offset(0, size.height)).distance,
      (at - Offset(size.width, size.height)).distance,
    ].reduce(math.max);
    final double radius = math.max(1, far * progress);
    final double alpha = (night ? 0.18 : 0.32) * (1 - progress);
    final Paint ring = Paint()
      ..shader = RadialGradient(
        colors: <Color>[
          light.withValues(alpha: 0),
          light.withValues(alpha: alpha),
          light.withValues(alpha: 0),
        ],
        stops: const <double>[0.55, 0.85, 1],
      ).createShader(Rect.fromCircle(center: at, radius: radius));
    canvas.drawRect(Offset.zero & size, ring);
  }

  @override
  bool shouldRepaint(_BloomPainter old) => old.progress != progress || old.at != at;
}
