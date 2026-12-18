// ThemeHost rebuilds the app when the theme engine changes (new pack, Day/Night switch) and puts
// HlTheme above every screen, following the system's reduce-motion setting.

import 'package:flutter/material.dart';

import '../motion/device_tier.dart';
import '../theme/hl_theme.dart';
import '../theme/theme_engine.dart';

/// ThemeHost builds [builder] with the current Day and Night theme data.
class ThemeHost extends StatelessWidget {
  /// Creates the host.
  const ThemeHost({super.key, required this.engine, required this.tier, required this.builder});

  /// engine is the theme engine.
  final ThemeEngine engine;

  /// tier is the device tier.
  final DeviceTier tier;

  /// builder makes the MaterialApp from the two themes and the mode.
  final Widget Function(BuildContext context, HlThemeData day, HlThemeData night, ThemeMode mode) builder;

  @override
  Widget build(BuildContext context) {
    return ListenableBuilder(
      listenable: engine,
      builder: (BuildContext context, _) {
        // reduce is the system's "remove animations" setting.
        final bool reduce = MediaQuery.maybeDisableAnimationsOf(context) ?? false;
        final HlThemeData day = HlThemeData(tokens: engine.tokens, isNight: false, tier: tier, reduceMotion: reduce);
        final HlThemeData night = HlThemeData(tokens: engine.tokens, isNight: true, tier: tier, reduceMotion: reduce);
        return builder(context, day, night, engine.mode);
      },
    );
  }
}

/// HlThemeSwitch puts the right theme data (Day or Night) above a subtree, following the platform
/// brightness the MaterialApp resolved. Use it in MaterialApp.builder.
class HlThemeSwitch extends StatelessWidget {
  /// Creates the switch.
  const HlThemeSwitch({super.key, required this.day, required this.night, required this.child});

  /// day is the Day theme.
  final HlThemeData day;

  /// night is the Night theme.
  final HlThemeData night;

  /// child is the app.
  final Widget child;

  @override
  Widget build(BuildContext context) {
    final bool isNight = Theme.of(context).brightness == Brightness.dark;
    final HlThemeData t = isNight ? night : day;
    // Android draws apps behind the system navigation bar (edge to edge). Every page, sheet and
    // dialog is kept above it here, once for all apps: the strip behind the bar takes the surface
    // colour, so it reads as part of the bottom bar.
    return HlTheme(
      data: t,
      child: ColoredBox(
        color: t.colors.surface,
        child: SafeArea(top: false, left: false, right: false, child: child),
      ),
    );
  }
}
