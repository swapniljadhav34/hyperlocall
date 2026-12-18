// The animated splash: on the brand indigo the mascot rides in on the scooter (exact pose) with
// speed lines, brakes with a squash, turns into the waving pose, and the HyperLocall wordmark rises
// in. About 2 s; it hands over as soon as start-up is ready after the ride, and a tap skips it.
// Low-tier phones and "reduce motion" get the waving pose and the wordmark at once.

import 'dart:math' as math;

import 'package:flutter/material.dart';

import '../theme/hl_theme.dart';
import 'mascot_view.dart';
import 'poses.dart';

/// MascotSplash plays the start-up moment while [ready] completes, then calls [onDone].
class MascotSplash extends StatefulWidget {
  /// Creates the splash.
  const MascotSplash({super.key, required this.ready, required this.onDone, this.tagline = 'Your neighbourhood, delivered'});

  /// ready completes when start-up work is done.
  final Future<void> ready;

  /// onDone opens the first screen.
  final VoidCallback onDone;

  /// tagline is the line under the wordmark.
  final String tagline;

  @override
  State<MascotSplash> createState() => _MascotSplashState();
}

class _MascotSplashState extends State<MascotSplash> with SingleTickerProviderStateMixin {
  late final AnimationController _c = AnimationController(vsync: this, duration: const Duration(milliseconds: 2000));
  bool _finished = false;
  bool _started = false;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (_started) {
      return;
    }
    _started = true;
    final bool live = context.hl.liveMotion;
    if (live) {
      _c.forward();
    } else {
      _c.value = 1;
    }
    final Future<void> minimum = Future<void>.delayed(Duration(milliseconds: live ? 1900 : 600));
    Future.wait(<Future<void>>[minimum, widget.ready.catchError((Object _) {})]).then((_) => _finish());
  }

  void _finish() {
    if (!_finished && mounted) {
      _finished = true;
      widget.onDone();
    }
  }

  @override
  void dispose() {
    _c.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final Size screen = MediaQuery.sizeOf(context);
    final double size = math.min(screen.width * 0.62, 280);
    return GestureDetector(
      onTap: _finish,
      child: Semantics(
        label: 'HyperLocall',
        child: DecoratedBox(
          decoration: const BoxDecoration(
            gradient: LinearGradient(begin: Alignment.topCenter, end: Alignment.bottomCenter, colors: <Color>[Color(0xFF180D60), Color(0xFF2A1878), Color(0xFF4A2F9B)]),
          ),
          child: AnimatedBuilder(
            animation: _c,
            builder: (BuildContext context, _) {
              final double t = _c.value;
              // 0.00-0.45 ride in · 0.45-0.55 brake · 0.50-0.72 morph to waving · 0.60-1.0 wordmark
              final double ride = Curves.easeOutCubic.transform((t / 0.45).clamp(0, 1));
              final double brake = math.sin(((t - 0.42) / 0.16).clamp(0, 1) * math.pi);
              final double morph = Curves.easeInOut.transform(((t - 0.5) / 0.22).clamp(0, 1));
              final double word = Curves.easeOutBack.transform(((t - 0.6) / 0.35).clamp(0, 1));
              final double lines = (1 - ride).clamp(0, 1);
              final double dx = (1 - ride) * -screen.width * 0.9;
              return Stack(children: <Widget>[
                // soft glow under the mascot
                Positioned(
                  left: screen.width / 2 - size * 0.7,
                  top: screen.height * 0.42 - size * 0.55,
                  child: Opacity(
                    opacity: 0.55 * ride,
                    child: Container(
                      width: size * 1.4,
                      height: size * 1.4,
                      decoration: BoxDecoration(shape: BoxShape.circle, gradient: RadialGradient(colors: <Color>[const Color(0xFF6B00BE).withValues(alpha: 0.7), const Color(0xFF6B00BE).withValues(alpha: 0)])),
                    ),
                  ),
                ),
                if (lines > 0.02)
                  for (int i = 0; i < 5; i++)
                    Positioned(
                      left: screen.width / 2 + dx - size * (0.7 + (i.isEven ? 0.25 : 0)),
                      top: screen.height * 0.42 - size * 0.25 + i * size * 0.12,
                      child: Opacity(
                        opacity: lines * 0.8,
                        child: Container(width: size * (i.isEven ? 0.5 : 0.32), height: 4, decoration: BoxDecoration(color: Colors.white.withValues(alpha: 0.6), borderRadius: BorderRadius.circular(2))),
                      ),
                    ),
                Positioned(
                  left: screen.width / 2 - size / 2 + dx,
                  top: screen.height * 0.42 - size / 2,
                  child: Transform(
                    alignment: Alignment.bottomCenter,
                    transform: Matrix4.diagonal3Values(1 + brake * 0.07, 1 - brake * 0.07, 1)..rotateZ(-brake * 0.05),
                    child: MascotMorph(from: MascotPose.scooterRide, to: MascotPose.wavingHello, progress: morph, size: size, hd: true),
                  ),
                ),
                Positioned(
                  left: 24,
                  right: 24,
                  top: screen.height * 0.42 + size / 2 + 12,
                  child: Opacity(
                    opacity: word.clamp(0, 1),
                    child: Transform.translate(
                      offset: Offset(0, (1 - word) * 24),
                      child: Column(children: <Widget>[
                        ShaderMask(
                          shaderCallback: (Rect r) => const LinearGradient(colors: <Color>[Color(0xFFFFFFFF), Color(0xFFDCD2FF), Color(0xFF10DCAC)]).createShader(r),
                          child: const Text('HyperLocall', style: TextStyle(fontFamily: 'Montserrat', fontFamilyFallback: <String>['NotoSansDevanagari'], package: 'hl_kit', color: Colors.white, fontSize: 38, fontWeight: FontWeight.w900, letterSpacing: -1.2, decoration: TextDecoration.none)),
                        ),
                        const SizedBox(height: 6),
                        Text(widget.tagline, textAlign: TextAlign.center, style: TextStyle(fontFamily: 'Montserrat', fontFamilyFallback: const <String>['NotoSansDevanagari'], package: 'hl_kit', color: Colors.white.withValues(alpha: 0.85), fontSize: 15, fontWeight: FontWeight.w600, decoration: TextDecoration.none)),
                      ]),
                    ),
                  ),
                ),
              ]);
            },
          ),
        ),
      ),
    );
  }
}
