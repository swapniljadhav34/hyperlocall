// Theme tokens: the same schema as server/internal/themes (Palette, Tokens). The app reads them,
// checks them the same way the server does (colours, allowed values, WCAG AA contrast), and falls
// back to the built-in pack when anything is wrong. Screens never type a colour, size or duration:
// they read these tokens through HlTheme.

import 'dart:math' as math;
import 'dart:ui' show Color;

import '../api/api_client.dart';

/// HlPalette is the colours of one mode (Day or Night).
class HlPalette {
  /// Creates a palette.
  const HlPalette({
    required this.canvas,
    required this.surface,
    required this.raised,
    required this.recess,
    required this.ink,
    required this.ink2,
    required this.muted,
    required this.accent,
    required this.onAccent,
    required this.actionStart,
    required this.actionEnd,
    required this.success,
    required this.warning,
    required this.danger,
    required this.sale,
    required this.link,
  });

  /// canvas is the page background.
  final Color canvas;

  /// surface is the colour of cards.
  final Color surface;

  /// raised is the colour of cards that sit above others (sheets, the dock).
  final Color raised;

  /// recess is the colour of wells and pressed areas.
  final Color recess;

  /// ink is the main text colour.
  final Color ink;

  /// ink2 is secondary text.
  final Color ink2;

  /// muted is quiet text (hints, captions).
  final Color muted;

  /// accent is the brand colour (selected tabs, primary buttons).
  final Color accent;

  /// onAccent is text on the accent colour.
  final Color onAccent;

  /// actionStart and actionEnd are the gradient of the main action button.
  final Color actionStart;

  /// actionEnd is the gradient's end colour.
  final Color actionEnd;

  /// success is for confirmed and done states.
  final Color success;

  /// warning is for things that need attention.
  final Color warning;

  /// danger is for errors and destructive actions.
  final Color danger;

  /// sale is for real discounts.
  final Color sale;

  /// link is for tappable text.
  final Color link;

  /// fromJson reads a palette of "#RRGGBB" colours; throws FormatException when one is wrong.
  factory HlPalette.fromJson(Map<String, dynamic> j) {
    // c reads one named colour.
    Color c(String name) => parseHexColour(asString(j[name]), name);
    return HlPalette(
      canvas: c('canvas'),
      surface: c('surface'),
      raised: c('raised'),
      recess: c('recess'),
      ink: c('ink'),
      ink2: c('ink2'),
      muted: c('muted'),
      accent: c('accent'),
      onAccent: c('on_accent'),
      actionStart: c('action_start'),
      actionEnd: c('action_end'),
      success: c('success'),
      warning: c('warning'),
      danger: c('danger'),
      sale: c('sale'),
      link: c('link'),
    );
  }

  /// readablePairs lists the text-on-background pairs that must pass WCAG AA (as the server checks).
  Map<String, List<Color>> get readablePairs => <String, List<Color>>{
        'ink on canvas': <Color>[ink, canvas],
        'ink on surface': <Color>[ink, surface],
        'ink on raised': <Color>[ink, raised],
        'ink2 on surface': <Color>[ink2, surface],
        'muted on surface': <Color>[muted, surface],
        'button label on accent': <Color>[onAccent, accent],
        // The action gradient is the locked CTA, whose label is always white (onCta in hl_theme).
        'button label on gradient start': <Color>[const Color(0xFFFFFFFF), actionStart],
        'button label on gradient end': <Color>[const Color(0xFFFFFFFF), actionEnd],
        'link on surface': <Color>[link, surface],
        'success on surface': <Color>[success, surface],
        'warning on surface': <Color>[warning, surface],
        'danger on surface': <Color>[danger, surface],
        'sale on surface': <Color>[sale, surface],
      };
}

/// parseHexColour reads "#RRGGBB"; anything else is refused.
Color parseHexColour(String text, [String name = 'colour']) {
  if (!RegExp(r'^#[0-9A-Fa-f]{6}$').hasMatch(text)) {
    throw FormatException('$name must be a colour like #F4741C');
  }
  return Color(0xFF000000 | int.parse(text.substring(1), radix: 16));
}

/// relativeLuminance is the WCAG relative luminance of a colour (0 black – 1 white).
double relativeLuminance(Color c) {
  // channel turns one 0–1 channel into its linear value.
  double channel(double v) => v <= 0.03928 ? v / 12.92 : math.pow((v + 0.055) / 1.055, 2.4).toDouble();
  return 0.2126 * channel(c.r) + 0.7152 * channel(c.g) + 0.0722 * channel(c.b);
}

/// contrastRatio is the WCAG contrast ratio of two colours (1 to 21).
double contrastRatio(Color a, Color b) {
  // la is the lighter colour's luminance; lb the darker's.
  final double la = math.max(relativeLuminance(a), relativeLuminance(b));
  final double lb = math.min(relativeLuminance(a), relativeLuminance(b));
  return (la + 0.05) / (lb + 0.05);
}

/// minContrast is WCAG AA for normal text, the same rule as the server.
const double minContrast = 4.5;

/// HlTokens is a whole theme pack's tokens.
class HlTokens {
  /// Creates tokens.
  const HlTokens({
    required this.day,
    required this.night,
    required this.tabs,
    required this.family,
    required this.typeScale,
    required this.radiusScale,
    required this.depth,
    required this.buttonStyle,
    required this.buttonShape,
    required this.labelCase,
    required this.press,
    required this.icons,
    required this.motionSpeed,
    required this.transition,
    required this.spring,
    required this.loader,
    required this.haptics,
    required this.sound,
    required this.celebration,
    required this.splashBackground,
    required this.splashSeconds,
  });

  /// day is the light palette.
  final HlPalette day;

  /// night is the dark palette.
  final HlPalette night;

  /// tabs are per-service tab colours (service key → colour).
  final Map<String, Color> tabs;

  /// family is the font: "Montserrat", "Inter" or "Noto Sans Devanagari".
  final String family;

  /// typeScale multiplies every font size (0.8–1.4).
  final double typeScale;

  /// radiusScale multiplies every corner radius (0–3).
  final double radiusScale;

  /// depth is the surface style: flat, soft, studio or glass.
  final String depth;

  /// buttonStyle is solid, gradient, raised or outline.
  final String buttonStyle;

  /// buttonShape is pill or rounded.
  final String buttonShape;

  /// labelCase is sentence, upper or title.
  final String labelCase;

  /// press is how a pressed control reacts: sink, scale or none.
  final String press;

  /// icons is outline or 3d.
  final String icons;

  /// motionSpeed scales every duration (0.5 slower – 2 faster).
  final double motionSpeed;

  /// transition is the page transition: fade, slide, shared_axis or scale.
  final String transition;

  /// spring is the bounciness of springs (0–1).
  final double spring;

  /// loader is shimmer, pulse or brand.
  final String loader;

  /// haptics is off, light or medium.
  final String haptics;

  /// sound turns sounds on.
  final bool sound;

  /// celebration allows the celebration moment.
  final bool celebration;

  /// splashBackground is the animated splash's background.
  final Color splashBackground;

  /// splashSeconds is how long the animated splash lasts at most (≤ 1.5).
  final double splashSeconds;

  /// _families, _depths … are the allowed values, the same lists as the server.
  static const List<String> _families = <String>['Montserrat', 'Inter', 'Noto Sans Devanagari'];
  static const List<String> _depths = <String>['flat', 'soft', 'studio', 'glass'];
  static const List<String> _buttonStyles = <String>['solid', 'gradient', 'raised', 'outline'];
  static const List<String> _buttonShapes = <String>['pill', 'rounded'];
  static const List<String> _labelCases = <String>['sentence', 'upper', 'title'];
  static const List<String> _presses = <String>['sink', 'scale', 'none'];
  static const List<String> _iconStyles = <String>['outline', '3d'];
  static const List<String> _transitions = <String>['fade', 'slide', 'shared_axis', 'scale'];
  static const List<String> _loaders = <String>['shimmer', 'pulse', 'brand'];
  static const List<String> _haptics = <String>['off', 'light', 'medium'];

  /// fromJson reads and checks tokens. It throws FormatException listing what is wrong, so the
  /// caller can fall back to the built-in pack. [strict] false (the console's preview of a draft)
  /// draws the pack anyway when only contrast or ranges fail; a colour that is not #RRGGBB still
  /// throws, since it cannot be drawn.
  factory HlTokens.fromJson(Map<String, dynamic> j, {bool strict = true}) {
    // problems collects every failed check.
    final List<String> problems = <String>[];
    // pick reads an enum value and records a problem when it is not allowed.
    String pick(Object? v, List<String> allowed, String name) {
      final String s = asString(v);
      if (!allowed.contains(s)) {
        problems.add('$name must be one of ${allowed.join(', ')}');
        return allowed.first;
      }
      return s;
    }

    // num reads a number in a range.
    double number(Object? v, double lo, double hi, String name) {
      final double d = v is num ? v.toDouble() : double.nan;
      if (d.isNaN || d < lo || d > hi) {
        problems.add('$name must be $lo–$hi');
        return lo;
      }
      return d;
    }

    final HlPalette day = HlPalette.fromJson(asMap(j['day']));
    final HlPalette night = HlPalette.fromJson(asMap(j['night']));
    for (final MapEntry<String, HlPalette> mode in <String, HlPalette>{'day': day, 'night': night}.entries) {
      mode.value.readablePairs.forEach((String name, List<Color> pair) {
        if (contrastRatio(pair[0], pair[1]) < minContrast) {
          problems.add('${mode.key}: $name is hard to read');
        }
      });
    }
    // tabs reads the optional per-service colours.
    final Map<String, Color> tabs = <String, Color>{};
    asMap(j['tabs']).forEach((String key, dynamic value) {
      if (RegExp(r'^[a-z_]{2,40}$').hasMatch(key)) {
        tabs[key] = parseHexColour(asString(value), 'tabs.$key');
      }
    });
    final Map<String, dynamic> type = asMap(j['type']);
    final Map<String, dynamic> shape = asMap(j['shape']);
    final Map<String, dynamic> buttons = asMap(j['buttons']);
    final Map<String, dynamic> motion = asMap(j['motion']);
    final Map<String, dynamic> splash = asMap(j['splash']);
    final HlTokens t = HlTokens(
      day: day,
      night: night,
      tabs: tabs,
      family: pick(type['family'], _families, 'type.family'),
      typeScale: number(type['scale'], 0.8, 1.4, 'type.scale'),
      radiusScale: number(shape['radius_scale'], 0, 3, 'shape.radius_scale'),
      depth: pick(j['depth'], _depths, 'depth'),
      buttonStyle: pick(buttons['style'], _buttonStyles, 'buttons.style'),
      buttonShape: pick(buttons['shape'], _buttonShapes, 'buttons.shape'),
      labelCase: pick(buttons['label_case'], _labelCases, 'buttons.label_case'),
      press: pick(buttons['press'], _presses, 'buttons.press'),
      icons: pick(j['icons'], _iconStyles, 'icons'),
      motionSpeed: number(motion['speed'], 0.5, 2, 'motion.speed'),
      transition: pick(motion['transition'], _transitions, 'motion.transition'),
      spring: number(motion['spring'], 0, 1, 'motion.spring'),
      loader: pick(j['loader'], _loaders, 'loader'),
      haptics: pick(j['haptics'], _haptics, 'haptics'),
      sound: asBool(j['sound']),
      celebration: asBool(j['celebration']),
      splashBackground: parseHexColour(asString(splash['background']), 'splash.background'),
      splashSeconds: number(splash['seconds'], 0.01, 1.5, 'splash.seconds'),
    );
    if (strict && problems.isNotEmpty) {
      throw FormatException(problems.join('; '));
    }
    return t;
  }
}

/// builtInTokensJson is the HyperLocall brand pack (palette #17 "hyperlocall" in the server's
/// Studio palettes, from colorhunt 6367FF-8494FF-C9BEFF-FFDBFD): a soft lavender canvas, white
/// raised cards, deep navy ink, palette-blue accents and an indigo night mode. The action colours
/// are the locked conversion CTA (#4447D9 to #5558F0, white text). Every text pair passes WCAG AA.
const Map<String, dynamic> builtInTokensJson = <String, dynamic>{
  'day': <String, String>{
    'canvas': '#F5F4FF',
    'surface': '#FFFFFF',
    'raised': '#FFFFFF',
    'recess': '#ECEAFF',
    'ink': '#1E1B4B',
    'ink2': '#33306B',
    'muted': '#5A5780',
    'accent': '#5558F0',
    'on_accent': '#FFFFFF',
    'action_start': '#4447D9',
    'action_end': '#5558F0',
    'success': '#0B7A3E',
    'warning': '#8A5A00',
    'danger': '#B3261E',
    'sale': '#C2005A',
    'link': '#5558F0',
  },
  'night': <String, String>{
    'canvas': '#0F0A2E',
    'surface': '#1A1446',
    'raised': '#241C5A',
    'recess': '#0A0722',
    'ink': '#F3F0FF',
    'ink2': '#D3CCF2',
    'muted': '#A49CC8',
    'accent': '#C9BEFF',
    'on_accent': '#1E1B4B',
    'action_start': '#4447D9',
    'action_end': '#5558F0',
    'success': '#5BD08A',
    'warning': '#F2C14E',
    'danger': '#FF8A80',
    'sale': '#FF7AB6',
    'link': '#C9BEFF',
  },
  'tabs': <String, String>{
    'essentials': '#2E9D5B',
    'electronics': '#4F46E5',
    'fashion': '#C2417A',
    'home': '#8C4B2F',
    'stationery_toys': '#D97706',
    'parcel': '#F4741C',
    'printing': '#0E7490',
    'grooming': '#B4547A',
    'repairs': '#2563EB',
    'healthcare': '#0F766E',
    'garden_farm': '#4D7C0F',
    'transport': '#475569',
    'scrap': '#57534E',
  },
  'type': <String, dynamic>{'family': 'Montserrat', 'scale': 1.0},
  'shape': <String, dynamic>{'radius_scale': 1.0},
  'depth': 'glass',
  'buttons': <String, String>{'style': 'raised', 'shape': 'pill', 'label_case': 'sentence', 'press': 'sink'},
  'icons': '3d',
  'motion': <String, dynamic>{'speed': 1.0, 'transition': 'shared_axis', 'spring': 0.6},
  'loader': 'shimmer',
  'haptics': 'light',
  'sound': false,
  'celebration': true,
  'splash': <String, dynamic>{'background': '#4F52E6', 'seconds': 1.2},
};

/// builtInTokens is the parsed built-in pack.
final HlTokens builtInTokens = HlTokens.fromJson(builtInTokensJson);
