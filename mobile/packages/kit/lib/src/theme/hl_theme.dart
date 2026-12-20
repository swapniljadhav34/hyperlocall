// HlTheme gives screens everything visual from the tokens: colours, type, radii, spacing, durations,
// depth. Screens write `context.hl.colors.ink`, `context.hl.space.md`, `context.hl.motion.small` and
// never a literal colour, size or duration (a test fails the build if a screen holds a colour).


import 'package:flutter/material.dart';

import '../motion/device_tier.dart';
import 'tokens.dart';

/// HlSpace is the spacing scale (logical pixels).
class HlSpace {
  /// Creates the scale.
  const HlSpace();

  /// xs is 4: hairline gaps.
  double get xs => 4;

  /// sm is 8: between related items.
  double get sm => 8;

  /// md is 12: inside small cards.
  double get md => 12;

  /// lg is 16: page padding.
  double get lg => 16;

  /// xl is 24: between sections.
  double get xl => 24;

  /// xxl is 32: big breaks.
  double get xxl => 32;

  /// touch is the minimum touch target (48 dp, accessibility).
  double get touch => 48;

  /// dockHeight is the floating dock's height.
  double get dockHeight => 68;
}

/// HlRadius is the corner scale, multiplied by the theme's radius scale.
class HlRadius {
  /// Creates the scale with the theme's multiplier.
  const HlRadius(this.scale);

  /// scale is the theme's radius_scale.
  final double scale;

  /// sm is for chips and small controls.
  double get sm => 10 * scale;

  /// md is for product cards.
  double get md => 18 * scale;

  /// lg is for big cards and sheets.
  double get lg => 26 * scale;

  /// xl is for hero surfaces.
  double get xl => 34 * scale;

  /// pill is fully round ends.
  double get pill => 999;
}

/// HlMotion is the motion timing of MASTER_PROMPT 6.3, scaled by the theme speed, and short fades
/// only when the person asked for less motion.
class HlMotion {
  /// Creates motion timings.
  const HlMotion({required this.speed, required this.reduced, required this.spring});

  /// speed is the theme's motion speed (higher = faster).
  final double speed;

  /// reduced is true in reduce-motion mode or on low-tier phones.
  final bool reduced;

  /// spring is the theme's bounciness (0–1).
  final double spring;

  /// _ms scales a base duration; reduce motion caps everything at a 150 ms fade.
  Duration _ms(int base) => Duration(milliseconds: reduced ? (base < 150 ? base : 150) : (base / speed).round());

  /// press is the press feedback (120 ms).
  Duration get press => _ms(120);

  /// small is a small change (200 ms).
  Duration get small => _ms(200);

  /// part is a screen part moving (320 ms).
  Duration get part => _ms(320);

  /// fly is fly-to-basket (450 ms).
  Duration get fly => _ms(450);

  /// tick is a success tick (500 ms).
  Duration get tick => _ms(500);

  /// celebrate is the celebration moment (600 ms).
  Duration get celebrate => _ms(600);

  /// standard is the calm ease used for most moves.
  Curve get standard => Curves.easeOutCubic;

  /// emphasised is a springy ease for things that land (blob, ADD), softer when spring is low.
  Curve get emphasised => reduced ? Curves.easeOut : (spring > 0.5 ? Curves.easeOutBack : Curves.easeOutQuart);
}

/// ctaStart, ctaEnd and onCta are the locked conversion CTA (Add, stepper, Checkout, Pay, Place
/// order, Book): the brand palette's blue (colorhunt 6367FF-8494FF-C9BEFF-FFDBFD), one step deeper
/// so white words read at 5.2:1 or more, with white text in every palette, mode and theme. No theme
/// pack or Studio doc can change them (CLAUDE.md).
const Color ctaStart = Color(0xFF4447D9);

/// ctaEnd is the CTA gradient's end and its flat colour (#5558F0, 5.2:1 with white).
const Color ctaEnd = Color(0xFF5558F0);

/// ctaGlow is the soft periwinkle light under a raised CTA (the palette's #8494FF).
const Color ctaGlow = Color(0xFF8494FF);

/// onCta is the CTA text colour.
const Color onCta = Color(0xFFFFFFFF);

/// HlColors is the active palette plus derived tints.
class HlColors {
  /// Creates colours from a palette and the tab colours.
  const HlColors(this.p, this.tabs, this.isNight);

  /// p is the palette of the current mode.
  final HlPalette p;

  /// tabs are the per-service colours.
  final Map<String, Color> tabs;

  /// isNight is true in Night mode.
  final bool isNight;

  /// canvas is the page background.
  Color get canvas => p.canvas;

  /// surface is the card colour.
  Color get surface => p.surface;

  /// raised is the colour of sheets and floating bars.
  Color get raised => p.raised;

  /// recess is the colour of wells.
  Color get recess => p.recess;

  /// ink is the main text.
  Color get ink => p.ink;

  /// ink2 is secondary text.
  Color get ink2 => p.ink2;

  /// muted is quiet text.
  Color get muted => p.muted;

  /// accent is the brand colour.
  Color get accent => p.accent;

  /// onAccent is text on the accent.
  Color get onAccent => p.onAccent;

  /// actionStart is the action gradient start.
  Color get actionStart => ctaStart;

  /// actionEnd is the action gradient end.
  Color get actionEnd => ctaEnd;

  /// success, warning, danger, sale, link are the status colours.
  Color get success => p.success;

  /// warning colour.
  Color get warning => p.warning;

  /// danger colour.
  Color get danger => p.danger;

  /// sale colour.
  Color get sale => p.sale;

  /// link colour.
  Color get link => p.link;

  /// hairline is a thin divider.
  Color get hairline => ink.withValues(alpha: 0.08);

  /// shadow is the soft depth shadow.
  Color get shadow => (isNight ? studioInk : ink).withValues(alpha: isNight ? 0.5 : 0.08);

  /// glass is the frosted dock tint.
  Color get glass => raised.withValues(alpha: isNight ? 0.72 : 0.68);

  /// glassSolid is the dock colour on phones without real blur.
  Color get glassSolid => raised.withValues(alpha: 0.96);

  /// tab returns a service's colour: the theme's, then the admin's [adminHex], then the accent.
  Color tab(String key, [String adminHex = '']) {
    final Color? own = tabs[key];
    if (own != null) {
      return own;
    }
    if (RegExp(r'^#[0-9A-Fa-f]{6}$').hasMatch(adminHex)) {
      return parseHexColour(adminHex);
    }
    return accent;
  }

  /// onColour picks ink or paper, whichever reads better on [background] (WCAG ratio).
  Color onColour(Color background) {
    return contrastRatio(studioPaper, background) >= contrastRatio(studioInk, background) ? studioPaper : studioInk;
  }

  /// tint is a soft wash of [c] for chip and tile backgrounds.
  Color tint(Color c, [double alpha = 0.12]) => Color.alphaBlend(c.withValues(alpha: alpha), surface);
}

/// studioInk is the deep stage colour (tracking, sign-in, electronics and furniture detail): the
/// palette's brand indigo #180D60, the same as the splash.
const Color studioInk = Color(0xFF180D60);

/// studioPaper is the warm paper white used on studio stages and on deep colours.
const Color studioPaper = Color(0xFFFAF9F6);

/// HlType is the type scale.
class HlType {
  /// Creates type styles with a font family, scale and ink.
  HlType(this.family, this.scale, this.ink, this.muted);

  /// family is the bundled font family.
  final String family;

  /// scale is the theme's type scale.
  final double scale;

  /// ink is the default text colour.
  final Color ink;

  /// muted is quiet text.
  final Color muted;

  /// _s builds a style.
  TextStyle _s(double size, FontWeight w, {double height = 1.25, double spacing = 0, Color? colour}) => TextStyle(
      fontFamily: family,
      // Hindi and Marathi letters come from the bundled Noto Sans Devanagari.
      fontFamilyFallback: const <String>['NotoSansDevanagari'],
      package: 'hl_kit',
      fontSize: size * scale,
      fontWeight: w,
      height: height,
      letterSpacing: spacing,
      color: colour ?? ink);

  /// display is the editorial headline ("Good morning!").
  TextStyle get display => _s(34, FontWeight.w800, height: 1.05, spacing: -1.0);

  /// title is a screen title.
  TextStyle get title => _s(24, FontWeight.w800, height: 1.1, spacing: -0.5);

  /// heading is a section heading.
  TextStyle get heading => _s(18, FontWeight.w700, spacing: -0.2);

  /// body is normal text.
  TextStyle get body => _s(15, FontWeight.w500, height: 1.4);

  /// label is button and chip text.
  TextStyle get label => _s(14, FontWeight.w700, spacing: 0.1);

  /// caption is small text.
  TextStyle get caption => _s(12, FontWeight.w500, colour: muted);

  /// price is a price.
  TextStyle get price => _s(17, FontWeight.w800, spacing: -0.3);

  /// bigNumber is a big stat number (dashboards, totals).
  TextStyle get bigNumber => _s(40, FontWeight.w800, height: 1.0, spacing: -1.5);
}

/// HlThemeData is everything a screen reads.
class HlThemeData {
  /// Creates theme data from tokens, mode and device tier.
  HlThemeData({required this.tokens, required this.isNight, required this.tier, required bool reduceMotion})
      : colors = HlColors(isNight ? tokens.night : tokens.day, tokens.tabs, isNight),
        radius = HlRadius(tokens.radiusScale),
        motion = HlMotion(speed: tokens.motionSpeed, reduced: reduceMotion || tier == DeviceTier.low, spring: tokens.spring) {
    type = HlType(fontFamily(tokens.family), tokens.typeScale, colors.ink, colors.muted);
  }

  /// tokens are the source tokens.
  final HlTokens tokens;

  /// isNight is true in Night mode.
  final bool isNight;

  /// tier is the phone's device tier.
  final DeviceTier tier;

  /// colors are the active colours.
  final HlColors colors;

  /// radius is the corner scale.
  final HlRadius radius;

  /// motion is the timing.
  final HlMotion motion;

  /// space is the spacing scale.
  final HlSpace space = const HlSpace();

  /// type is the type scale.
  late final HlType type;

  /// glassBlur is true when real blur may be drawn (glass depth on a high-tier phone, motion allowed).
  bool get glassBlur => tokens.depth == 'glass' && tier == DeviceTier.high && !motion.reduced;

  /// liveMotion is true when scroll reveal and fans may run (off in reduce motion and on low tier).
  bool get liveMotion => !motion.reduced;

  /// softShadow is the theme's depth shadow for cards.
  List<BoxShadow> get softShadow => tokens.depth == 'flat'
      ? const <BoxShadow>[]
      : <BoxShadow>[
          BoxShadow(color: colors.shadow, blurRadius: 24, offset: const Offset(0, 10)),
          BoxShadow(color: colors.shadow.withValues(alpha: colors.shadow.a * 0.5), blurRadius: 4, offset: const Offset(0, 1)),
        ];

  /// labelText applies the theme's label case to a button label.
  String labelText(String text) {
    switch (tokens.labelCase) {
      case 'upper':
        return text.toUpperCase();
      case 'title':
        return text.split(' ').map((String w) => w.isEmpty ? w : '${w[0].toUpperCase()}${w.substring(1)}').join(' ');
      default:
        return text;
    }
  }

  /// material builds Flutter's ThemeData so built-in widgets match.
  ThemeData material() {
    final ColorScheme scheme = ColorScheme(
      brightness: isNight ? Brightness.dark : Brightness.light,
      primary: colors.accent,
      onPrimary: colors.onAccent,
      secondary: colors.link,
      onSecondary: colors.surface,
      error: colors.danger,
      onError: colors.surface,
      surface: colors.surface,
      onSurface: colors.ink,
    );
    return ThemeData(
      useMaterial3: true,
      colorScheme: scheme,
      scaffoldBackgroundColor: colors.canvas,
      fontFamily: type.family,
      textTheme: TextTheme(bodyMedium: type.body, titleLarge: type.title, labelLarge: type.label),
      splashFactory: NoSplash.splashFactory,
      pageTransitionsTheme: PageTransitionsTheme(builders: <TargetPlatform, PageTransitionsBuilder>{
        TargetPlatform.android: motion.reduced ? const FadeForwardsPageTransitionsBuilder() : const PredictiveBackPageTransitionsBuilder(),
      }),
    );
  }
}

/// fontFamily maps the theme's family name to the bundled font's name.
String fontFamily(String name) {
  switch (name) {
    case 'Inter':
      return 'Inter';
    case 'Noto Sans Devanagari':
      return 'NotoSansDevanagari';
    default:
      return 'Montserrat';
  }
}

/// HlTheme puts HlThemeData in the widget tree.
class HlTheme extends InheritedWidget {
  /// Creates the holder.
  const HlTheme({super.key, required this.data, required super.child});

  /// data is the theme.
  final HlThemeData data;

  /// of reads the nearest theme.
  static HlThemeData of(BuildContext context) {
    final HlTheme? found = context.dependOnInheritedWidgetOfExactType<HlTheme>();
    assert(found != null, 'HlTheme is missing above this widget.');
    return found!.data;
  }

  @override
  bool updateShouldNotify(HlTheme oldWidget) =>
      oldWidget.data.tokens != data.tokens || oldWidget.data.isNight != data.isNight || oldWidget.data.motion.reduced != data.motion.reduced;
}

/// HlContext adds `context.hl` for short access.
extension HlContext on BuildContext {
  /// hl is the current HyperLocall theme.
  HlThemeData get hl => HlTheme.of(this);
}
