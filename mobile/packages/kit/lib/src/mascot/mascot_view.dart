// MascotView draws one exact mascot pose with code motion and an optional palette tint. The pose
// picture is never redrawn: motion moves, scales and squashes it; the tint shader moves only its
// purple parts to the screen's colour. Low-tier phones and "reduce motion" get the still pose.

import 'dart:math' as math;
import 'dart:ui' as ui;

import 'package:flutter/material.dart';

import '../theme/hl_theme.dart';
import 'mascot_library.dart';
import 'poses.dart';

/// MascotMotion is how a pose moves.
enum MascotMotion {
  /// still: no motion.
  still,

  /// float: a slow up-and-down drift.
  float,

  /// bounce: little hops with a squash on landing.
  bounce,

  /// wave: a gentle side-to-side wobble (for the waving poses).
  wave,

  /// popIn: grows in with a spring once.
  popIn,

  /// driveIn: rides in from the left with speed lines, brakes with a squash.
  driveIn,

  /// peek: rises from below, then floats (for corners of cards and banners).
  peek,

  /// wiggle: a quick shake (alerts, errors, empty states, the megaphone).
  wiggle,

  /// pulse: a soft grow-and-shrink (loading, payment processing, verified).
  pulse,

  /// zoom: a fast little rush with a lean (scooter, running, rocket).
  zoom,
}

/// MascotTint loads the recolour shader once.
class MascotTint {
  MascotTint._();

  static ui.FragmentProgram? _program;
  static bool _tried = false;

  /// ready is true when the shader can be used on this phone.
  static bool get ready => _program != null && ui.ImageFilter.isShaderFilterSupported;

  /// load reads the shader (call once at start-up; safe to call again).
  static Future<void> load() async {
    if (_tried) {
      return;
    }
    _tried = true;
    try {
      _program = await ui.FragmentProgram.fromAsset('packages/hl_kit/shaders/mascot_tint.frag');
    } on Object catch (e) {
      debugPrint('mascot tint shader: $e');
    }
  }

  /// filter is the image filter that moves the purple parts to [color]'s hue, or null.
  static ui.ImageFilter? filter(Color color) {
    final ui.FragmentProgram? p = _program;
    if (p == null || !ui.ImageFilter.isShaderFilterSupported) {
      return null;
    }
    final HSVColor hsv = HSVColor.fromColor(color);
    if (hsv.saturation < 0.15) {
      return null; // a grey palette: keep the brand purple
    }
    final ui.FragmentShader s = p.fragmentShader()
      ..setFloat(2, hsv.hue / 360)
      ..setFloat(3, 1);
    return ui.ImageFilter.shader(s);
  }
}

/// MascotView shows [pose] at [size] with [motion]; [tint] recolours the purple parts.
class MascotView extends StatefulWidget {
  /// Creates a view.
  const MascotView({super.key, required this.pose, this.size = 120, this.motion = MascotMotion.float, this.tint, this.hd = false, this.semanticLabel, this.loop = false});

  /// loop keeps the motion going (loading waits, the splash). By default a mascot moves only on an
  /// event: once when it appears, again when its motion changes (a tab picked) and when tapped, then
  /// it rests, so a page full of mascots never keeps jumping.
  final bool loop;

  /// pose is a [MascotPose] key (or an admin-added key).
  final String pose;

  /// size is the square box the pose fits in.
  final double size;

  /// motion is how it moves.
  final MascotMotion motion;

  /// tint is the palette colour for the purple parts (null keeps the brand purple).
  final Color? tint;

  /// hd uses the 1024 px copy when bundled.
  final bool hd;

  /// semanticLabel is read by screen readers (null hides the mascot from them: it is decoration).
  final String? semanticLabel;

  @override
  State<MascotView> createState() => _MascotViewState();
}

// TickerProviderStateMixin: a new motion (a tab picked, the Studio) makes a new controller.
class _MascotViewState extends State<MascotView> with TickerProviderStateMixin {
  AnimationController? _c;

  Duration get _period => switch (widget.motion) {
        MascotMotion.float || MascotMotion.peek => const Duration(milliseconds: 2600),
        MascotMotion.bounce => const Duration(milliseconds: 900),
        MascotMotion.wave => const Duration(milliseconds: 1400),
        MascotMotion.popIn => const Duration(milliseconds: 650),
        MascotMotion.driveIn => const Duration(milliseconds: 1100),
        MascotMotion.wiggle => const Duration(milliseconds: 900),
        MascotMotion.pulse => const Duration(milliseconds: 1500),
        MascotMotion.zoom => const Duration(milliseconds: 900),
        MascotMotion.still => Duration.zero,
      };

  bool get _once => widget.motion == MascotMotion.popIn || widget.motion == MascotMotion.driveIn;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    _setup();
  }

  @override
  void didUpdateWidget(MascotView old) {
    super.didUpdateWidget(old);
    if (old.motion != widget.motion) {
      _c?.dispose();
      _c = null;
      _setup();
    }
  }

  void _setup() {
    final bool live = context.hl.liveMotion && widget.motion != MascotMotion.still;
    if (!live) {
      _c?.dispose();
      _c = null;
      return;
    }
    if (_c != null) {
      return;
    }
    _c = AnimationController(vsync: this, duration: _period);
    if (_once || !widget.loop) {
      _c!.forward();
    } else {
      _c!.repeat();
    }
  }

  @override
  void dispose() {
    _c?.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final MascotLibrary lib = MascotLibrary.instance;
    return ListenableBuilder(
      listenable: lib,
      builder: (BuildContext context, _) {
        Widget img = Image(
          image: lib.image(widget.pose, hd: widget.hd),
          width: widget.size,
          height: widget.size,
          fit: BoxFit.contain,
          filterQuality: FilterQuality.medium,
          gaplessPlayback: true,
          excludeFromSemantics: true,
          errorBuilder: (_, _, _) => SizedBox.square(dimension: widget.size),
        );
        final Color? tint = widget.tint;
        if (tint != null && lib.recolor(widget.pose)) {
          final ui.ImageFilter? f = MascotTint.filter(tint);
          if (f != null) {
            img = ImageFiltered(imageFilter: f, child: img);
          }
        }
        final AnimationController? c = _c;
        Widget out = c == null ? img : AnimatedBuilder(animation: c, child: img, builder: (BuildContext context, Widget? child) => _moved(c.value, child!));
        if (c != null && widget.motion == MascotMotion.peek) {
          final Widget floating = out;
          out = TweenAnimationBuilder<double>(
            tween: Tween<double>(begin: 0, end: 1),
            duration: const Duration(milliseconds: 650),
            curve: Curves.easeOutBack,
            builder: (BuildContext context, double k, Widget? child) => Transform.translate(offset: Offset(0, (1 - k) * widget.size * 0.6), child: child),
            child: floating,
          );
        }
        out = SizedBox.square(dimension: widget.size, child: out);
        // A tap on the mascot is an event: it plays its motion once more (the tap still reaches the
        // button or card around it).
        if (c != null && !widget.loop && !_once) {
          out = Listener(
            onPointerDown: (_) {
              if (!c.isAnimating) {
                c.forward(from: 0);
              }
            },
            child: out,
          );
        }
        if (widget.semanticLabel != null) {
          return Semantics(image: true, label: widget.semanticLabel, child: out);
        }
        return ExcludeSemantics(child: out);
      },
    );
  }

  Widget _moved(double t, Widget child) {
    final double s = widget.size;
    switch (widget.motion) {
      case MascotMotion.still:
        return child;
      case MascotMotion.float:
        return Transform.translate(offset: Offset(0, math.sin(t * 2 * math.pi) * s * 0.035), child: child);
      case MascotMotion.bounce:
        // up for 70% of the beat, then a squash on landing
        final double up = t < 0.7 ? math.sin(t / 0.7 * math.pi) : 0;
        final double squash = t >= 0.7 ? math.sin((t - 0.7) / 0.3 * math.pi) * 0.08 : 0;
        return Transform.translate(
          offset: Offset(0, -up * s * 0.1),
          child: Transform(alignment: Alignment.bottomCenter, transform: Matrix4.diagonal3Values(1 + squash, 1 - squash, 1), child: child),
        );
      case MascotMotion.wave:
        return Transform.rotate(alignment: Alignment.bottomCenter, angle: math.sin(t * 2 * math.pi) * 0.05, child: child);
      case MascotMotion.popIn:
        final double k = Curves.elasticOut.transform(t);
        return Opacity(opacity: t.clamp(0, 0.3) / 0.3, child: Transform.scale(scale: 0.4 + 0.6 * k, alignment: Alignment.bottomCenter, child: child));
      case MascotMotion.driveIn:
        return _drive(t, child);
      case MascotMotion.peek:
        return Transform.translate(offset: Offset(0, math.sin(t * 2 * math.pi) * s * 0.03), child: child);
      case MascotMotion.wiggle:
        // two quick shakes that die away, so a single play (an event) ends at rest
        final double decay = 1 - t;
        return Transform.rotate(alignment: Alignment.bottomCenter, angle: math.sin(t * 4 * math.pi) * 0.09 * decay, child: child);
      case MascotMotion.pulse:
        return Transform.scale(scale: 1 + math.sin(t * 2 * math.pi) * 0.06, alignment: Alignment.bottomCenter, child: child);
      case MascotMotion.zoom:
        final double a = t * 2 * math.pi;
        return Transform.translate(
          offset: Offset(math.sin(a) * s * 0.04, math.cos(a * 2) * s * 0.025),
          child: Transform.rotate(alignment: Alignment.bottomCenter, angle: 0.04 * math.sin(a), child: child),
        );
    }
  }

  Widget _drive(double t, Widget child) {
    final double s = widget.size;
    // 0-0.65 ride in (ease out), 0.65-1 brake squash and settle
    final double ride = Curves.easeOutCubic.transform((t / 0.65).clamp(0, 1));
    final double dx = (1 - ride) * -s * 1.6;
    final double brake = t > 0.6 ? math.sin(((t - 0.6) / 0.4).clamp(0, 1) * math.pi) : 0;
    final double lines = (1 - ride).clamp(0, 1);
    return Stack(
      clipBehavior: Clip.none,
      children: <Widget>[
        if (lines > 0.02)
          Positioned(
            left: dx - s * 0.5,
            top: s * 0.35,
            child: Opacity(opacity: lines, child: CustomPaint(size: Size(s * 0.6, s * 0.4), painter: _SpeedLines(context.hl.colors.ink.withValues(alpha: 0.35)))),
          ),
        Transform.translate(
          offset: Offset(dx, 0),
          child: Transform(
            alignment: Alignment.bottomCenter,
            transform: Matrix4.diagonal3Values(1 + brake * 0.06, 1 - brake * 0.06, 1)..rotateZ(-brake * 0.04),
            child: child,
          ),
        ),
      ],
    );
  }
}

class _SpeedLines extends CustomPainter {
  _SpeedLines(this.color);

  final Color color;

  @override
  void paint(Canvas canvas, Size size) {
    final Paint p = Paint()
      ..color = color
      ..strokeWidth = 3
      ..strokeCap = StrokeCap.round;
    for (int i = 0; i < 4; i++) {
      final double y = size.height * (0.15 + i * 0.22);
      final double w = size.width * (i.isEven ? 1 : 0.65);
      canvas.drawLine(Offset(size.width - w, y), Offset(size.width, y), p);
    }
  }

  @override
  bool shouldRepaint(_SpeedLines old) => old.color != color;
}

/// MascotMorph cross-fades from one pose to another with a small squash between them
/// (welcome → scooter → delivered). [progress] runs 0..1.
class MascotMorph extends StatelessWidget {
  /// Creates a morph.
  const MascotMorph({super.key, required this.from, required this.to, required this.progress, this.size = 160, this.tint, this.hd = false});

  /// from is the first pose.
  final String from;

  /// to is the second pose.
  final String to;

  /// progress is 0 (all [from]) to 1 (all [to]).
  final double progress;

  /// size is the box size.
  final double size;

  /// tint recolours the purple parts.
  final Color? tint;

  /// hd uses the large copies.
  final bool hd;

  @override
  Widget build(BuildContext context) {
    final double t = progress.clamp(0, 1);
    final double squash = math.sin(t * math.pi) * 0.08;
    return Transform(
      alignment: Alignment.bottomCenter,
      transform: Matrix4.diagonal3Values(1 + squash, 1 - squash, 1),
      child: Stack(
        alignment: Alignment.bottomCenter,
        children: <Widget>[
          Opacity(opacity: 1 - Curves.easeIn.transform(t), child: MascotView(pose: from, size: size, motion: MascotMotion.still, tint: tint, hd: hd)),
          Opacity(opacity: Curves.easeOut.transform(t), child: MascotView(pose: to, size: size, motion: MascotMotion.still, tint: tint, hd: hd)),
        ],
      ),
    );
  }
}

/// Confetti draws a one-shot burst of brand-coloured pieces (celebrations, delivered, flash deals).
class Confetti extends StatefulWidget {
  /// Creates a burst.
  const Confetti({super.key, this.pieces = 28, this.colors = const <Color>[Color(0xFF5558F0), Color(0xFFE40068), Color(0xFF10DCAC), Color(0xFFECD82D), Color(0xFF14B2C1)], this.loop = false});

  /// pieces is how many bits fly.
  final int pieces;

  /// colors are their colours (the brand accents).
  final List<Color> colors;

  /// loop repeats the burst gently (decorative headers).
  final bool loop;

  @override
  State<Confetti> createState() => _ConfettiState();
}

class _ConfettiState extends State<Confetti> with SingleTickerProviderStateMixin {
  late final AnimationController _c = AnimationController(vsync: this, duration: const Duration(milliseconds: 1600));
  late final List<_Bit> _bits;

  @override
  void initState() {
    super.initState();
    final math.Random r = math.Random(7);
    _bits = List<_Bit>.generate(widget.pieces, (int i) => _Bit(r.nextDouble(), 0.4 + r.nextDouble() * 0.6, r.nextDouble() * 6.28, widget.colors[i % widget.colors.length], r.nextBool()));
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (!context.hl.liveMotion) {
      _c.value = 0.6;
      return;
    }
    if (widget.loop) {
      _c.repeat();
    } else if (!_c.isAnimating && _c.value == 0) {
      _c.forward();
    }
  }

  @override
  void dispose() {
    _c.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => IgnorePointer(
        child: RepaintBoundary(child: AnimatedBuilder(animation: _c, builder: (_, _) => CustomPaint(painter: _ConfettiPainter(_bits, _c.value), size: Size.infinite))),
      );
}

class _Bit {
  _Bit(this.x, this.speed, this.spin, this.color, this.round);
  final double x, speed, spin;
  final Color color;
  final bool round;
}

class _ConfettiPainter extends CustomPainter {
  _ConfettiPainter(this.bits, this.t);
  final List<_Bit> bits;
  final double t;

  @override
  void paint(Canvas canvas, Size size) {
    if (t <= 0 || t >= 1) {
      return;
    }
    final Paint p = Paint();
    for (final _Bit b in bits) {
      final double y = -10 + (size.height + 20) * t * b.speed;
      final double x = size.width * b.x + math.sin(t * 6 + b.spin) * 10;
      p.color = b.color.withValues(alpha: (1 - t).clamp(0, 1));
      canvas.save();
      canvas.translate(x, y);
      canvas.rotate(b.spin + t * 8);
      if (b.round) {
        canvas.drawCircle(Offset.zero, 3, p);
      } else {
        canvas.drawRect(const Rect.fromLTWH(-3, -1.5, 6, 3), p);
      }
      canvas.restore();
    }
  }

  @override
  bool shouldRepaint(_ConfettiPainter old) => old.t != t;
}

/// mascotPoseFor helps screens pick a pose for an order status.
String mascotPoseForStatus(String status) => switch (status) {
      'payment_pending' => MascotPose.upiPayment,
      'placed' => MascotPose.orderPlaced,
      'accepted' => MascotPose.orderPlaced,
      'packing' => MascotPose.packingOrder,
      'ready' => MascotPose.packingOrder,
      'started' => MascotPose.orderInTransit,
      'picked_up' => MascotPose.outForDelivery,
      'arriving' => MascotPose.liveTracking,
      'delivered' || 'rated' || 'settled' => MascotPose.orderDelivered,
      'cancelled' => MascotPose.orderCancelled,
      _ => MascotPose.orderInTransit,
    };
