// The owner's own splash screen from the Studio. The Studio page "splash" can be a video or a
// picture (a sliding banner whose slide holds it; it then fills the whole screen) or legos the
// owner built (shown in the middle of the screen). The app keeps the last published splash on the
// phone and shows it at the next launch, so the splash never waits for the network; with none kept,
// the app shows its built-in mascot splash.

import 'dart:async';
import 'dart:convert';

import 'package:flutter/material.dart';

import '../api/api_client.dart';
import '../core/cache.dart';
import '../widgets/brand_glow.dart';
import 'sdui_blocks.dart';
import 'sdui_models.dart';
import 'sdui_repo.dart';

/// splashSlug is the Studio page the app uses as its splash screen.
const String splashSlug = 'splash';

/// _splashKey keeps the last published splash page on the phone.
const String _splashKey = 'hl.splash.v1';

/// SplashFill tells a sliding banner under it to fill [height] (the whole screen) instead of its
/// usual banner height.
class SplashFill extends InheritedWidget {
  /// Creates the marker.
  const SplashFill({super.key, required this.height, required super.child});

  /// height is the height to fill.
  final double height;

  /// of is the height to fill, or null outside a splash.
  static double? of(BuildContext context) => context.dependOnInheritedWidgetOfExactType<SplashFill>()?.height;

  @override
  bool updateShouldNotify(SplashFill old) => old.height != height;
}

/// keptSplash is the splash page kept on the phone, or null when there is none (or it holds
/// nothing to draw).
Future<SduiScreen?> keptSplash(KeyValueCache cache) async {
  final String? raw = await cache.read(_splashKey);
  if (raw == null || raw.isEmpty) {
    return null;
  }
  try {
    final SduiScreen s = SduiScreen.fromJson(asMap(jsonDecode(raw)));
    return s.blocks.any(blockDrawable) ? s : null;
  } on FormatException {
    return null;
  }
}

/// refreshSplash fetches the live splash page for [place] and keeps it for the next launch. When
/// the Studio has no splash page (or it is empty) the kept one is dropped, so the built-in splash
/// comes back. Errors (no network) keep what is there.
Future<void> refreshSplash(SduiRepo repo, KeyValueCache cache, SduiPlace place) async {
  try {
    final Map<String, dynamic>? body = await repo.rawScreen(splashSlug, place);
    if (body == null) {
      await cache.write(_splashKey, '');
      return;
    }
    final SduiScreen s = SduiScreen.fromJson(body);
    await cache.write(_splashKey, s.blocks.any(blockDrawable) ? jsonEncode(body) : '');
  } on ApiError {
    return;
  }
}

/// StudioSplash draws a splash page, then calls [onDone] once [ready] has finished and the splash
/// has played (2.2 s; a video 4 s; slides as long as they take, at most 8 s). A tap skips it once
/// the app is ready.
class StudioSplash extends StatefulWidget {
  /// Creates the splash.
  const StudioSplash({super.key, required this.screen, required this.ready, required this.onDone, this.still = false});

  /// screen is the splash page.
  final SduiScreen screen;

  /// ready finishes when the app's start-up is done.
  final Future<void> ready;

  /// onDone opens the first screen.
  final VoidCallback onDone;

  /// still keeps the splash on screen and never moves on (the Studio shows it this way to edit).
  final bool still;

  @override
  State<StudioSplash> createState() => _StudioSplashState();
}

class _StudioSplashState extends State<StudioSplash> {
  bool _isReady = false, _done = false;

  List<SduiBlock> get _blocks => <SduiBlock>[for (final SduiBlock b in widget.screen.blocks) if (blockDrawable(b)) b];

  /// _hero is the first block when it is a sliding banner: it then fills the screen.
  SduiBlock? get _hero {
    final List<SduiBlock> b = _blocks;
    return b.isNotEmpty && b.first.type == 'hero_carousel' ? b.first : null;
  }

  int get _holdMs {
    final SduiBlock? h = _hero;
    if (h == null) {
      return 2200;
    }
    final List<Object?> slides = h.list('slides');
    final bool video = slides.any((Object? s) => asString(asMap(asMap(s)['media'])['kind']) == 'video');
    final int each = h.props['autoplay_ms'] is num ? (h.props['autoplay_ms'] as num).toInt() : 3000;
    return (slides.length > 1 ? slides.length * each : (video ? 4000 : 2200)).clamp(1500, 8000);
  }

  @override
  void initState() {
    super.initState();
    if (widget.still) {
      return;
    }
    widget.ready.whenComplete(() => _isReady = true);
    Future.wait(<Future<void>>[widget.ready.catchError((Object _) {}), Future<void>.delayed(Duration(milliseconds: _holdMs))]).then((_) => _finish());
  }

  void _finish() {
    if (!_done && mounted) {
      _done = true;
      widget.onDone();
    }
  }

  @override
  Widget build(BuildContext context) {
    final ScreenTheme th = widget.screen.theme;
    final SduiBlock? hero = _hero;
    final List<SduiBlock> rest = <SduiBlock>[for (final SduiBlock b in _blocks) if (b != hero) b];
    Widget view(SduiBlock b) => SduiBlockView(key: ValueKey<String>('splash-${b.id}'), block: b, initial: widget.screen.hydrated[b.id]);
    return Scaffold(
      body: GestureDetector(
        behavior: HitTestBehavior.opaque,
        onTap: () => _isReady ? _finish() : null,
        child: IgnorePointer(
          child: DecoratedBox(
            decoration: BoxDecoration(gradient: LinearGradient(begin: Alignment.topCenter, end: Alignment.bottomCenter, colors: th.gradient.length >= 2 ? th.gradient : ScreenTheme.brand.gradient)),
            child: BrandGlow(
              glow: th.glow,
              child: Stack(
                fit: StackFit.expand,
                children: <Widget>[
                  // The banner fills the space the splash really has (inside the Studio phone that
                  // is less than the screen), never more.
                  if (hero != null)
                    LayoutBuilder(
                      builder: (BuildContext c, BoxConstraints box) => ClipRect(
                        child: OverflowBox(
                          alignment: Alignment.topCenter,
                          maxHeight: double.infinity,
                          child: SplashFill(height: box.maxHeight, child: view(hero)),
                        ),
                      ),
                    ),
                  if (rest.isNotEmpty)
                    SafeArea(
                      child: Center(
                        child: SingleChildScrollView(
                          child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[for (final SduiBlock b in rest) view(b)]),
                        ),
                      ),
                    ),
                ],
              ),
            ),
          ),
        ),
      ),
    );
  }
}
