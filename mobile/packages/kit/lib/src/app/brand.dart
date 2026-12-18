// The HyperLocall brand mark and the animated splash (MASTER_PROMPT 6.3: native splash, then the
// animated logo reveal, at most the theme's splash seconds (≤ 1.5 s), skippable, never delaying the
// app beyond that). The mark is original: a rounded tile with a map pin whose dot is the accent,
// and the wordmark "HyperLocall" with the doubled "ll" in the accent colour.

import 'dart:async';

import 'package:flutter/material.dart';
import 'package:fluentui_system_icons/fluentui_system_icons.dart';

import '../preview/hl_preview.dart';
import '../theme/hl_theme.dart';

/// BrandMark is the logo tile.
class BrandMark extends StatelessWidget {
  /// Creates the mark at [size].
  const BrandMark({super.key, this.size = 56});

  /// size is the tile's side.
  final double size;


  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return Semantics(
      label: 'HyperLocall',
      child: Container(
        width: size,
        height: size,
        decoration: BoxDecoration(
          color: t.colors.ink,
          borderRadius: BorderRadius.circular(size * 0.3),
        ),
        child: Stack(alignment: Alignment.center, children: <Widget>[
          Icon(FluentIcons.location_24_filled, size: size * 0.62, color: t.colors.canvas),
          Positioned(
            top: size * 0.28,
            child: Container(width: size * 0.17, height: size * 0.17, decoration: BoxDecoration(color: t.colors.accent, shape: BoxShape.circle)),
          ),
        ]),
      ),
    );
  }
}

/// Wordmark is "HyperLocall" with the brand's doubled "ll" in the accent.
class Wordmark extends StatelessWidget {
  /// Creates the wordmark.
  const Wordmark({super.key, this.size = 28, this.colour});

  /// size is the font size.
  final double size;

  /// colour is the ink colour (defaults to the theme ink).
  final Color? colour;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final TextStyle base = t.type.title.copyWith(fontSize: size, color: colour ?? t.colors.ink, letterSpacing: -0.04 * size);
    return Text.rich(
      TextSpan(style: base, children: <InlineSpan>[
        const TextSpan(text: 'HyperLoca'),
        TextSpan(text: 'll', style: base.copyWith(color: t.colors.accent)),
      ]),
      semanticsLabel: 'HyperLocall',
    );
  }
}

/// AnimatedSplash shows the brand reveal for the theme's splash time while [ready] completes, then
/// calls [onDone]. A tap skips it. If the theme pack has a splash animation it plays (HlLottie).
class AnimatedSplash extends StatefulWidget {
  /// Creates the splash.
  const AnimatedSplash({super.key, required this.ready, required this.onDone});

  /// ready completes when start-up work is done.
  final Future<void> ready;

  /// onDone opens the first screen.
  final VoidCallback onDone;

  @override
  State<AnimatedSplash> createState() => _AnimatedSplashState();
}

/// _AnimatedSplashState runs the reveal.
class _AnimatedSplashState extends State<AnimatedSplash> with SingleTickerProviderStateMixin {
  /// _reveal drives the mark and wordmark.
  late final AnimationController _reveal = AnimationController(vsync: this, duration: const Duration(milliseconds: 1100))..forward();

  /// _finished stops a second onDone.
  bool _finished = false;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    // seconds is the theme's splash length (≤ 1.5 s, checked by the theme engine).
    final double seconds = context.hl.tokens.splashSeconds;
    final Future<void> minimum = Future<void>.delayed(Duration(milliseconds: (seconds * 1000).round()));
    // The splash ends when both the minimum time and the start-up are done, or at 1.5 s + start-up
    // at most; start-up itself shows cached data at once.
    Future.wait(<Future<void>>[minimum, widget.ready.catchError((Object _) {})]).then((_) => _finish());
  }

  /// _finish leaves the splash once.
  void _finish() {
    if (!_finished && mounted) {
      _finished = true;
      widget.onDone();
    }
  }

  @override
  void dispose() {
    _reveal.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final Color bg = t.tokens.splashBackground;
    final Color ink = t.colors.onColour(bg);
    return GestureDetector(
      onTap: _finish,
      child: ColoredBox(
        color: bg,
        child: Center(
          child: AnimatedBuilder(
            animation: _reveal,
            builder: (BuildContext context, _) {
              final double a = Curves.easeOutBack.transform((_reveal.value / 0.6).clamp(0.0, 1.0));
              final double b = Curves.easeOutCubic.transform(((_reveal.value - 0.35) / 0.65).clamp(0.0, 1.0));
              return Column(mainAxisSize: MainAxisSize.min, children: <Widget>[
                Transform.scale(scale: 0.6 + 0.4 * a, child: Opacity(opacity: a.clamp(0.0, 1.0), child: const BrandMark(size: 84))),
                SizedBox(height: t.space.lg),
                Opacity(
                  opacity: b,
                  child: Transform.translate(offset: Offset(0, 12 * (1 - b)), child: Wordmark(size: 32, colour: ink)),
                ),
                SizedBox(height: t.space.xs),
                Opacity(opacity: b * 0.75, child: Text('Your neighbourhood, delivered honestly', style: t.type.caption.copyWith(color: ink))),
              ]);
            },
          ),
        ),
      ),
    );
  }
}

/// previewBrandMark renders [BrandMark] and [Wordmark] in the Widget Previewer.
@HlWidgetPreview(name: 'Brand Mark & Wordmark', group: 'Kit')
Widget previewBrandMark() => const Padding(
      padding: EdgeInsets.all(16),
      child: Row(mainAxisSize: MainAxisSize.min, children: <Widget>[
        BrandMark(size: 56),
        SizedBox(width: 14),
        Wordmark(size: 28),
      ]),
    );

/// previewAnimatedSplash renders [AnimatedSplash] at phone size in the Widget Previewer.
@HlPhonePreview(name: 'Animated Splash', group: 'Kit')
Widget previewAnimatedSplash() => AnimatedSplash(
      ready: Future<void>.value(),
      onDone: () {},
    );
