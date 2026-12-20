// The Studio block registry: one widget per block type (14) with every layout (slider, peek, cover
// flow, bento, quilted, grid, staggered, marquee) and the server-timed countdown. A block whose
// type or card variant this app does not know is skipped silently; a block whose list comes back
// empty collapses to nothing.

import 'dart:async';
import 'dart:math' as math;

import 'package:fluentui_system_icons/fluentui_system_icons.dart';
import 'package:flutter/material.dart';
import 'package:flutter/scheduler.dart';

import '../api/api_client.dart';
import '../api/models.dart';
import '../core/money.dart';
import '../i18n/strings.dart';
import '../mascot/mascot_view.dart';
import '../motion/device_tier.dart';
import '../motion/pressable.dart';
import '../theme/hl_theme.dart';
import '../widgets/hl_icons.dart';
import '../widgets/hl_media.dart';
import '../widgets/states.dart';
import 'glass_tile.dart';
import 'lego_section.dart';
import 'motion_pager.dart';
import 'product_card.dart';
import 'sdui_host.dart';
import 'sdui_models.dart';
import 'sdui_popups.dart' show insideLegos, mascotMotionOf;
import 'slide_colour.dart';
import 'studio_motion.dart';
import 'studio_splash.dart';

/// knownBlocks are the 14 block types this app draws, plus the lego-built custom section.
const Set<String> knownBlocks = <String>{
  'hero_carousel',
  'bento_spotlight_grid',
  'category_icon_matrix',
  'horizontal_product_rail',
  'buy_again_rail',
  'countdown_flash_strip',
  'price_point_strip',
  'value_savings_grid',
  'brand_spotlight_rail',
  'inline_contextual_banner',
  'quick_action_strip',
  'merchant_header_card',
  'recommendation_rail',
  'product_grid_section',
  'custom_section',
};

/// blockDrawable says whether this app can draw [b] (known type and, if given, known card variant).
bool blockDrawable(SduiBlock b) => knownBlocks.contains(b.type) && (b.cardVariant.isEmpty || cardVariants.contains(b.cardVariant));

const Set<String> _selfContained = <String>{'hero_carousel', 'bento_spotlight_grid', 'price_point_strip', 'inline_contextual_banner', 'quick_action_strip'};

/// SduiBlockView draws one block. [initial] is the screen's hydration for it, if any.
class SduiBlockView extends StatefulWidget {
  /// Creates a block view.
  const SduiBlockView({super.key, required this.block, this.initial});

  /// block is the Studio block.
  final SduiBlock block;

  /// initial is the hydration that came with the screen.
  final Hydration? initial;

  @override
  State<SduiBlockView> createState() => _SduiBlockViewState();
}

class _SduiBlockViewState extends State<SduiBlockView> {
  Future<Hydration>? _future;

  bool get _needsData => !_selfContained.contains(widget.block.type) && widget.block.dataRef != null;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (_needsData && widget.initial == null && _future == null) {
      final SduiHost host = SduiHost.of(context);
      _future = host.repo.hydrate(widget.block.dataRef!, host.place, tenantScope: host.tenantScope);
    }
  }

  @override
  Widget build(BuildContext context) {
    final SduiBlock b = widget.block;
    if (!blockDrawable(b)) {
      return const SizedBox.shrink();
    }
    if (!_needsData) {
      // A custom section without its own list may still bring its legos' lists (parts).
      return _draw(b, widget.initial ?? Hydration.empty);
    }
    if (widget.initial != null) {
      return _draw(b, widget.initial!);
    }
    return FutureBuilder<Hydration>(
      future: _future,
      builder: (BuildContext context, AsyncSnapshot<Hydration> snap) {
        if (snap.connectionState != ConnectionState.done) {
          return _Loading(type: b.type);
        }
        return _draw(b, snap.data ?? Hydration.empty);
      },
    );
  }

  Widget _draw(SduiBlock b, Hydration h) {
    final Widget w = switch (b.type) {
      'hero_carousel' => HeroCarousel(block: b),
      'bento_spotlight_grid' => BentoSpotlight(block: b),
      'category_icon_matrix' => _CategoryMatrix(block: b, data: h),
      'horizontal_product_rail' || 'buy_again_rail' || 'recommendation_rail' => _ProductRail(block: b, data: h),
      'countdown_flash_strip' => _FlashStrip(block: b, data: h),
      'price_point_strip' => _PricePoints(block: b),
      // Savings sections are one-line rails like every other product section.
      'value_savings_grid' => _ProductRail(block: b, data: h),
      'brand_spotlight_rail' => _BrandRail(block: b, data: h),
      'inline_contextual_banner' => ContextBanner(block: b, data: h),
      'quick_action_strip' => _QuickActions(block: b),
      'merchant_header_card' => _MerchantHeader(block: b, data: h),
      'product_grid_section' => _ProductGrid(block: b, data: h),
      'custom_section' => LegoSection(block: b, data: h),
      _ => const SizedBox.shrink(),
    };
    return BlockBox(block: b, child: w);
  }
}

class _Loading extends StatelessWidget {
  const _Loading({required this.type});
  final String type;

  @override
  Widget build(BuildContext context) {
    final double h = switch (type) {
      'category_icon_matrix' => 200,
      'product_grid_section' || 'value_savings_grid' => 420,
      'brand_spotlight_rail' => 110,
      'merchant_header_card' => 120,
      _ => 300,
    };
    return Padding(
      padding: const EdgeInsets.fromLTRB(16, 12, 16, 12),
      child: SkeletonBox(height: h, radius: 18),
    );
  }
}

/// heroAspect is a carousel's width:height from its "height" option (short, medium, tall).
double heroAspect(SduiBlock b, {double medium = 2.0}) => switch (b.str('height')) {
  'short' => medium * 1.3,
  'tall' => medium * 0.72,
  _ => medium,
};

/// cardWidthFor is a product card's width from the section's "card_size" option.
double cardWidthFor(SduiBlock b) => switch (b.str('card_size')) {
  'small' => 96,
  'large' => 158,
  _ => 118,
};

/// runStudioAction runs a Studio action (an unknown or empty one does nothing).
void runStudioAction(BuildContext context, SduiAction? a) => _run(context, a);

void _run(BuildContext context, SduiAction? a) {
  if (a == null || a.type == 'none') {
    return;
  }
  SduiHost.maybeOf(context)?.hooks.onAction(context, a);
}

/// BlockHeader is a block's title row with an optional "See all".
class BlockHeader extends StatelessWidget {
  /// Creates a header.
  const BlockHeader({super.key, required this.title, this.subtitle = '', this.onSeeAll, this.color});

  /// title is the block title.
  final String title;

  /// subtitle is the line under it.
  final String subtitle;

  /// onSeeAll opens the full list (null hides the link).
  final VoidCallback? onSeeAll;

  /// color overrides the title colour (on tinted panels).
  final Color? color;

  @override
  Widget build(BuildContext context) {
    if (title.isEmpty && subtitle.isEmpty) {
      return const SizedBox(height: 4);
    }
    final HlColors c = context.hl.colors;
    return Padding(
      padding: const EdgeInsets.fromLTRB(16, 18, 8, 10),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.end,
        children: <Widget>[
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: <Widget>[
                if (title.isNotEmpty)
                  Semantics(
                    header: true,
                    child: Text(
                      title,
                      style: TextStyle(color: color ?? c.ink, fontSize: 18, fontWeight: FontWeight.w800, letterSpacing: -0.3),
                    ),
                  ),
                if (subtitle.isNotEmpty)
                  Padding(
                    padding: const EdgeInsets.only(top: 2),
                    child: Text(subtitle, style: TextStyle(color: (color ?? c.muted).withValues(alpha: 0.85), fontSize: 12.5)),
                  ),
              ],
            ),
          ),
          if (onSeeAll != null)
            TextButton(
              onPressed: onSeeAll,
              style: TextButton.styleFrom(foregroundColor: color ?? c.link, padding: const EdgeInsets.symmetric(horizontal: 8)),
              child: Row(
                mainAxisSize: MainAxisSize.min,
                children: <Widget>[
                  Text(tr('See all'), style: const TextStyle(fontWeight: FontWeight.w800, fontSize: 13)),
                  const Icon(FluentIcons.chevron_right_24_regular, size: 16),
                ],
              ),
            ),
        ],
      ),
    );
  }
}

VoidCallback? _seeAll(BuildContext context, SduiBlock b, Hydration h) {
  final SduiAction? a = b.action ?? h.seeAll;
  return a == null ? null : () => _run(context, a);
}

// ---------------------------------------------------------------- hero carousel

/// HeroCarousel is the auto-scrolling banner strip: slider, peek or cover flow.
class HeroCarousel extends StatefulWidget {
  /// Creates a carousel.
  const HeroCarousel({super.key, required this.block});

  /// block is the hero block.
  final SduiBlock block;

  @override
  State<HeroCarousel> createState() => _HeroCarouselState();
}

class _HeroCarouselState extends State<HeroCarousel> {
  // Read from the block each time, so a change made in the Studio shows at once.
  List<Map<String, dynamic>> get _slides => widget.block.list('slides');
  String get _layout => const <String>{'slider', 'peek', 'cover_flow', 'fade', 'wipe', 'stack'}.contains(widget.block.str('layout')) ? widget.block.str('layout') : 'slider';

  /// _paged is true when the motion pager draws the slides: wipe, stacked cards, up-and-down
  /// travel or the slow zoom. The page view draws the other looks.
  bool get _paged =>
      _layout == 'wipe' ||
      _layout == 'stack' ||
      (widget.block.str('direction') == 'down' && (_layout == 'slider' || _layout == 'fade')) ||
      (widget.block.props['zoom'] == true && (_layout == 'slider' || _layout == 'fade'));
  late String _builtFor = _layout;
  late PageController _pc = _controller();
  Timer? _timer;
  int _page = 0;

  PageController _controller() => PageController(
    viewportFraction: switch (_layout) {
      'peek' => 0.88,
      'cover_flow' => 0.66,
      _ => 1.0,
    },
    initialPage: _slides.length > 2 && _layout == 'cover_flow' ? 1 : 0,
  );

  @override
  void didUpdateWidget(HeroCarousel old) {
    super.didUpdateWidget(old);
    if (_layout != _builtFor) {
      _pc.dispose();
      _pc = _controller();
      _builtFor = _layout;
      _page = 0;
    }
    if (_page >= _slides.length) {
      _page = 0;
    }
    _startTimer();
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    _startTimer();
  }

  void _startTimer() {
    _timer?.cancel();
    final int ms = widget.block.number('autoplay_ms', 4000).clamp(2000, 10000);
    // Banners turn on every phone, low-end ones too; only the phone's "remove animations" setting stops them.
    if (!_paged && _slides.length > 1 && !MediaQuery.disableAnimationsOf(context)) {
      _timer = Timer.periodic(Duration(milliseconds: ms), (_) {
        if (!mounted || !_pc.hasClients || !TickerMode.valuesOf(context).enabled) {
          return;
        }
        final int next = (_page + 1) % _slides.length;
        _pc.animateToPage(next, duration: const Duration(milliseconds: 520), curve: Curves.easeOutCubic);
      });
    }
  }

  @override
  void dispose() {
    _timer?.cancel();
    _pc.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    if (_slides.isEmpty) {
      return const SizedBox.shrink();
    }
    final double w = MediaQuery.sizeOf(context).width;
    final double? fill = SplashFill.of(context);
    final double h = fill ?? switch (_layout) {
      'cover_flow' => w * 0.62,
      'peek' => (w * 0.88 - 12) / heroAspect(widget.block),
      _ => w / heroAspect(widget.block),
    };
    // corners: curved (a curved bottom edge), rounded (all corners), square.
    final String corners = widget.block.str('corners');
    final BorderRadius? clip = switch (corners) {
      'curved' => const BorderRadius.vertical(bottom: Radius.circular(28)),
      'rounded' => BorderRadius.circular(20),
      _ => null,
    };
    final String dots = widget.block.str('dots');
    return Column(
      children: <Widget>[
        if (fill == null) BlockHeader(title: widget.block.text('title'), subtitle: widget.block.text('subtitle')),
        ClipRRect(
          borderRadius: clip ?? BorderRadius.zero,
          child: SizedBox(
            height: h,
            child: _paged
                ? MotionPager(
                    count: _slides.length,
                    motion: _layout == 'slider' ? 'slide' : _layout,
                    axis: widget.block.str('direction') == 'down' ? Axis.vertical : Axis.horizontal,
                    stepMs: widget.block.number('autoplay_ms', 4000).clamp(2000, 10000),
                    zoom: widget.block.props['zoom'] == true,
                    onIndex: (int i) => setState(() => _page = i),
                    itemBuilder: (BuildContext context, int i) => _Slide(slide: _slides[i], index: i, count: _slides.length, radius: 0),
                  )
                : PageView.builder(
              controller: _pc,
              itemCount: _slides.length,
              onPageChanged: (int i) => setState(() => _page = i),
              itemBuilder: (BuildContext context, int i) {
                // slider and fade are full width, one banner at a time (fade cross-fades instead of sliding).
                if (_layout == 'slider' || _layout == 'fade') {
                  final Widget one = _Slide(slide: _slides[i], index: i, count: _slides.length, radius: 0);
                  return _layout == 'fade'
                      ? AnimatedBuilder(
                          animation: _pc,
                          builder: (BuildContext context, Widget? child) {
                            final double page = _pc.hasClients && _pc.position.haveDimensions ? (_pc.page ?? _page.toDouble()) : _page.toDouble();
                            final double d = (i - page).clamp(-1.0, 1.0);
                            // Hold the slide in place while it fades, so it reads as a cross-fade.
                            return Transform.translate(
                              offset: Offset(-d * w, 0),
                              child: Opacity(opacity: 1 - d.abs(), child: child),
                            );
                          },
                          child: one,
                        )
                      : one;
                }
                final Widget slide = _Slide(slide: _slides[i], index: i, count: _slides.length);
                return AnimatedBuilder(
                  animation: _pc,
                  builder: (BuildContext context, Widget? child) {
                    final double page = _pc.hasClients && _pc.position.haveDimensions ? (_pc.page ?? _page.toDouble()) : _page.toDouble();
                    final double d = (i - page).clamp(-1.0, 1.0);
                    if (_layout == 'cover_flow') {
                      return Transform(
                        alignment: d > 0 ? Alignment.centerLeft : Alignment.centerRight,
                        transform: Matrix4.identity()
                          ..setEntry(3, 2, 0.0015)
                          ..rotateY(-d * 0.55)
                          ..scaleByDouble(1 - d.abs() * 0.12, 1 - d.abs() * 0.12, 1, 1),
                        child: Opacity(opacity: 1 - d.abs() * 0.35, child: child),
                      );
                    }
                    return Transform.scale(scale: 1 - d.abs() * 0.06, child: child);
                  },
                  child: Padding(padding: const EdgeInsets.symmetric(horizontal: 6), child: slide),
                );
              },
            ),
          ),
        ),
        if (fill == null && _slides.length > 1 && dots != 'none')
          Padding(
            padding: const EdgeInsets.only(top: 10),
            child: Row(
              mainAxisAlignment: MainAxisAlignment.center,
              children: <Widget>[
                for (int i = 0; i < _slides.length; i++)
                  AnimatedContainer(
                    duration: const Duration(milliseconds: 250),
                    margin: const EdgeInsets.symmetric(horizontal: 3),
                    width: i == _page ? 18 : 6,
                    height: 6,
                    decoration: BoxDecoration(
                      color: dots == 'light' ? Colors.white.withValues(alpha: i == _page ? 1 : 0.55) : (i == _page ? ctaEnd : context.hl.colors.muted.withValues(alpha: 0.3)),
                      borderRadius: BorderRadius.circular(3),
                    ),
                  ),
              ],
            ),
          ),
      ],
    );
  }
}

/// HeaderHero is the home page's first carousel drawn as the bottom of the header: full width, its
/// top fading into the header colour, the dots on the photo and a curved bottom edge. Each time a
/// slide shows, [onColour] gets its colour so the header behind the search bar can take it on.
class HeaderHero extends StatefulWidget {
  /// Creates the hero.
  const HeaderHero({super.key, required this.block, required this.onColour, required this.blend});

  /// block is the hero_carousel block.
  final SduiBlock block;

  /// onColour receives the shown slide's colour (null when it has none).
  final ValueChanged<Color?> onColour;

  /// blend is the header colour the photo's top fades from.
  final Color blend;

  @override
  State<HeaderHero> createState() => _HeaderHeroState();
}

class _HeaderHeroState extends State<HeaderHero> {
  List<Map<String, dynamic>> get _slides => widget.block.list('slides');
  final PageController _pc = PageController();
  Timer? _timer;
  int _page = 0;

  @override
  void initState() {
    super.initState();
    _report(0);
  }

  Future<void> _report(int i) async {
    if (_slides.isEmpty) {
      return;
    }
    final Color? c = await slideColour(_slides[i % _slides.length]);
    if (mounted && i == _page) {
      widget.onColour(c);
    }
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    _timer?.cancel();
    final int ms = widget.block.number('autoplay_ms', 4000).clamp(2000, 10000);
    if (_slides.length > 1 && !MediaQuery.disableAnimationsOf(context)) {
      _timer = Timer.periodic(Duration(milliseconds: ms), (_) {
        if (!mounted || !_pc.hasClients || !TickerMode.valuesOf(context).enabled) {
          return;
        }
        _pc.animateToPage((_page + 1) % _slides.length, duration: const Duration(milliseconds: 560), curve: Curves.easeOutCubic);
      });
    }
  }

  @override
  void dispose() {
    _timer?.cancel();
    _pc.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    if (_slides.isEmpty) {
      return const SizedBox.shrink();
    }
    final double w = MediaQuery.sizeOf(context).width;
    final String corners = widget.block.str('corners');
    final String dots = widget.block.str('dots');
    return ClipRRect(
      borderRadius: corners == 'square' ? BorderRadius.zero : const BorderRadius.vertical(bottom: Radius.circular(28)),
      child: SizedBox(
        height: w / heroAspect(widget.block, medium: 1.85),
        child: Stack(
          children: <Widget>[
            PageView.builder(
              controller: _pc,
              itemCount: _slides.length,
              onPageChanged: (int i) {
                setState(() => _page = i);
                _report(i);
              },
              itemBuilder: (BuildContext context, int i) => _Slide(slide: _slides[i], index: i, count: _slides.length, radius: 0),
            ),
            // The photo's top melts into the header over its top ~45%, eased, so header and banner
            // read as one block with no line between them.
            Positioned(
              left: 0,
              right: 0,
              top: 0,
              height: w / heroAspect(widget.block, medium: 1.85) * 0.45,
              child: IgnorePointer(
                child: AnimatedContainer(
                  duration: const Duration(milliseconds: 600),
                  decoration: BoxDecoration(
                    gradient: LinearGradient(
                      begin: Alignment.topCenter,
                      end: Alignment.bottomCenter,
                      colors: <Color>[widget.blend, widget.blend.withValues(alpha: 0.85), widget.blend.withValues(alpha: 0.45), widget.blend.withValues(alpha: 0)],
                      stops: const <double>[0, 0.2, 0.55, 1],
                    ),
                  ),
                ),
              ),
            ),
            if (_slides.length > 1 && dots != 'none')
              Positioned(
                left: 0,
                right: 0,
                bottom: 12,
                child: ExcludeSemantics(
                  child: Row(
                    mainAxisAlignment: MainAxisAlignment.center,
                    children: <Widget>[
                      for (int i = 0; i < _slides.length; i++)
                        AnimatedContainer(
                          duration: const Duration(milliseconds: 250),
                          margin: const EdgeInsets.symmetric(horizontal: 3),
                          width: i == _page ? 18 : 6,
                          height: 6,
                          decoration: BoxDecoration(
                            color: dots == 'dark' ? (i == _page ? ctaEnd : HlBrand.indigo.withValues(alpha: 0.3)) : Colors.white.withValues(alpha: i == _page ? 1 : 0.55),
                            borderRadius: BorderRadius.circular(3),
                          ),
                        ),
                    ],
                  ),
                ),
              ),
          ],
        ),
      ),
    );
  }
}

class _Slide extends StatelessWidget {
  const _Slide({required this.slide, required this.index, required this.count, this.radius = 20});
  final Map<String, dynamic> slide;
  final int index;
  final int count;
  final double radius;

  String _t(String k) {
    final Object? v = slide[k];
    return v is String ? v : (v is Map ? asString(v['en']) : '');
  }

  Color? _c(String k) => parseHex(asString(slide[k]));

  // Every colour is the Studio's: nothing is painted unless it was chosen. Words are white and the
  // button is a white pill until changed.
  @override
  Widget build(BuildContext context) {
    final String title = _t('title'), sub = _t('subtitle'), cta = _t('cta');
    final SduiAction? a = SduiAction.fromJson(slide['action']);
    final Color? bg = _c('bg'), bgEnd = bg == null ? null : _c('bg_end_color');
    final Color? shade = _c('shade_color');
    final Color ink = _c('title_color') ?? Colors.white;
    final Color ctaBg = _c('cta_bg_color') ?? Colors.white;
    final Color ctaInk = _c('cta_text_color') ?? const Color(0xFF1A1A2E);
    final MediaView? pic = MediaView.fromJson(slide['media']);
    final MediaView? front = MediaView.fromJson(slide['fg_media']);
    final String mascot = asString(slide['mascot']);
    final String side = const <String>{'left', 'center', 'right'}.contains(asString(slide['text_side'])) ? asString(slide['text_side']) : 'left';
    final bool hasWords = title.isNotEmpty || sub.isNotEmpty || cta.isNotEmpty;
    final CrossAxisAlignment cross = switch (side) {
      'center' => CrossAxisAlignment.center,
      'right' => CrossAxisAlignment.end,
      _ => CrossAxisAlignment.start,
    };
    final TextAlign align = switch (side) {
      'center' => TextAlign.center,
      'right' => TextAlign.right,
      _ => TextAlign.left,
    };
    // The front picture and mascot sit on the side away from the words.
    final Alignment frontAt = side == 'right' ? Alignment.bottomLeft : Alignment.bottomRight;
    return Semantics(
      button: a != null,
      label: '${title.isEmpty ? 'Banner' : title}, ${index + 1} of $count',
      child: Pressable(
        onTap: a == null ? null : () => _run(context, a),
        child: ClipRRect(
          borderRadius: BorderRadius.circular(radius),
          child: LayoutBuilder(
            builder: (BuildContext context, BoxConstraints box) {
              final double h = box.maxHeight.isFinite ? box.maxHeight : 160;
              return Stack(
                fit: StackFit.expand,
                children: <Widget>[
                  if (bg != null)
                    DecoratedBox(
                      decoration: BoxDecoration(
                        color: bgEnd == null ? bg : null,
                        gradient: bgEnd == null ? null : LinearGradient(begin: Alignment.topLeft, end: Alignment.bottomRight, colors: <Color>[bg, bgEnd]),
                      ),
                    ),
                  if (pic != null) HlMedia(pic, large: true),
                  if (shade != null && hasWords)
                    DecoratedBox(
                      decoration: BoxDecoration(
                        gradient: side == 'center'
                            ? LinearGradient(colors: <Color>[shade.withValues(alpha: 0.55), shade.withValues(alpha: 0.55)])
                            : LinearGradient(
                                begin: side == 'right' ? Alignment.centerRight : Alignment.centerLeft,
                                end: side == 'right' ? Alignment.centerLeft : Alignment.centerRight,
                                colors: <Color>[shade.withValues(alpha: 0.8), shade.withValues(alpha: 0)],
                                stops: const <double>[0, 0.75],
                              ),
                      ),
                    ),
                  if (front != null)
                    Align(
                      alignment: frontAt,
                      child: Padding(
                        padding: const EdgeInsets.all(8),
                        child: SizedBox(height: h * 0.8, width: h * 0.8, child: HlMedia(front, fit: BoxFit.contain)),
                      ),
                    ),
                  if (mascot.isNotEmpty)
                    Align(
                      alignment: front != null ? (side == 'right' ? Alignment.topLeft : Alignment.topRight) : frontAt,
                      child: Padding(
                        padding: const EdgeInsets.all(6),
                        child: MascotView(pose: mascot, size: (h * 0.55).clamp(40, 120), motion: MascotMotion.float),
                      ),
                    ),
                  if (hasWords)
                    Positioned(
                      left: side == 'right' ? 100 : 16,
                      right: side == 'left' ? 100 : 16,
                      top: 10,
                      bottom: 10,
                      child: FittedBox(
                        fit: BoxFit.scaleDown,
                        alignment: switch (side) {
                          'center' => Alignment.center,
                          'right' => Alignment.centerRight,
                          _ => Alignment.centerLeft,
                        },
                        child: ConstrainedBox(
                          constraints: BoxConstraints(maxWidth: (box.maxWidth.isFinite ? box.maxWidth : 360) - 116),
                          child: Column(
                            mainAxisSize: MainAxisSize.min,
                            crossAxisAlignment: cross,
                            children: <Widget>[
                              if (title.isNotEmpty)
                                Text(
                                  title,
                                  maxLines: 2,
                                  overflow: TextOverflow.ellipsis,
                                  textAlign: align,
                                  style: TextStyle(color: ink, fontSize: 20, fontWeight: FontWeight.w900, height: 1.1, letterSpacing: -0.4),
                                ),
                              if (sub.isNotEmpty)
                                Padding(
                                  padding: const EdgeInsets.only(top: 4),
                                  child: Text(
                                    sub,
                                    maxLines: 2,
                                    overflow: TextOverflow.ellipsis,
                                    textAlign: align,
                                    style: TextStyle(color: ink.withValues(alpha: 0.9), fontSize: 12.5),
                                  ),
                                ),
                              if (cta.isNotEmpty) ...<Widget>[
                                const SizedBox(height: 10),
                                Container(
                                  padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 6),
                                  decoration: BoxDecoration(color: ctaBg, borderRadius: BorderRadius.circular(999)),
                                  child: Text(
                                    cta,
                                    style: TextStyle(color: ctaInk, fontWeight: FontWeight.w800, fontSize: 12),
                                  ),
                                ),
                              ],
                            ],
                          ),
                        ),
                      ),
                    ),
                ],
              );
            },
          ),
        ),
      ),
    );
  }
}

// ---------------------------------------------------------------- bento / quilted

/// BentoSpotlight places 3-9 tiles on a 4-column grid: bento follows each tile's span; quilted uses
/// a repeating mosaic.
class BentoSpotlight extends StatelessWidget {
  /// Creates a grid.
  const BentoSpotlight({super.key, required this.block});

  /// block is the bento block.
  final SduiBlock block;

  static const List<String> _quilt = <String>['2x2', '2x1', '1x1', '1x1', '2x1', '2x2', '1x1', '1x1', '2x1'];

  @override
  Widget build(BuildContext context) {
    final List<Map<String, dynamic>> tiles = block.list('tiles');
    if (tiles.isEmpty) {
      return const SizedBox.shrink();
    }
    final bool quilted = block.str('layout') == 'quilted';
    final List<(int, int)> spans = <(int, int)>[for (int i = 0; i < tiles.length; i++) _span(quilted ? _quilt[i % _quilt.length] : asString(tiles[i]['span'], i == 0 ? '2x2' : '1x1'))];
    // pack onto 4 columns: each tile takes the first free place it fits
    final List<List<bool>> used = <List<bool>>[];
    final List<(int, int)> at = <(int, int)>[];
    bool free(int r, int c, int w, int h) {
      if (c + w > 4) {
        return false;
      }
      for (int y = r; y < r + h; y++) {
        while (used.length <= y) {
          used.add(List<bool>.filled(4, false));
        }
        for (int x = c; x < c + w; x++) {
          if (used[y][x]) {
            return false;
          }
        }
      }
      return true;
    }

    for (final (int w, int h) in spans) {
      bool placed = false;
      for (int r = 0; !placed; r++) {
        for (int c = 0; c < 4 && !placed; c++) {
          if (free(r, c, w, h)) {
            for (int y = r; y < r + h; y++) {
              for (int x = c; x < c + w; x++) {
                used[y][x] = true;
              }
            }
            at.add((r, c));
            placed = true;
          }
        }
      }
    }
    int rows = 0;
    for (int i = 0; i < at.length; i++) {
      rows = math.max(rows, at[i].$1 + spans[i].$2);
    }
    return Column(
      children: <Widget>[
        BlockHeader(title: block.text('title'), subtitle: block.text('subtitle')),
        Padding(
          padding: const EdgeInsets.symmetric(horizontal: 16),
          child: LayoutBuilder(
            builder: (BuildContext context, BoxConstraints box) {
              const double gap = 8;
              final double unit = (box.maxWidth - gap * 3) / 4;
              return SizedBox(
                height: rows * unit + (rows - 1) * gap,
                child: Stack(
                  children: <Widget>[
                    for (int i = 0; i < tiles.length; i++)
                      Positioned(
                        left: at[i].$2 * (unit + gap),
                        top: at[i].$1 * (unit + gap),
                        width: spans[i].$1 * unit + (spans[i].$1 - 1) * gap,
                        height: spans[i].$2 * unit + (spans[i].$2 - 1) * gap,
                        child: _BentoTile(tile: tiles[i], big: spans[i].$1 * spans[i].$2 >= 4),
                      ),
                  ],
                ),
              );
            },
          ),
        ),
      ],
    );
  }

  static (int, int) _span(String s) => switch (s) {
    '2x2' => (2, 2),
    '2x1' => (2, 1),
    '1x2' => (1, 2),
    _ => (1, 1),
  };
}

class _BentoTile extends StatelessWidget {
  const _BentoTile({required this.tile, required this.big});
  final Map<String, dynamic> tile;
  final bool big;

  @override
  Widget build(BuildContext context) {
    final Object? t = tile['title'];
    final String title = t is String ? t : (t is Map ? asString(t['en']) : '');
    final SduiAction? a = SduiAction.fromJson(tile['action']);
    return Semantics(
      button: a != null,
      label: title,
      child: Pressable(
        onTap: a == null ? null : () => _run(context, a),
        child: ClipRRect(
          borderRadius: BorderRadius.circular(16),
          child: Stack(
            fit: StackFit.expand,
            children: <Widget>[
              HlMedia(MediaView.fromJson(tile['media']), large: big),
              if (title.isNotEmpty)
                Align(
                  alignment: Alignment.bottomLeft,
                  child: Container(
                    width: double.infinity,
                    padding: const EdgeInsets.fromLTRB(10, 18, 10, 8),
                    decoration: BoxDecoration(
                      gradient: LinearGradient(begin: Alignment.topCenter, end: Alignment.bottomCenter, colors: <Color>[Colors.transparent, HlBrand.indigo.withValues(alpha: 0.75)]),
                    ),
                    child: Text(
                      title,
                      maxLines: 2,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(color: Colors.white, fontWeight: FontWeight.w800, fontSize: big ? 16 : 12),
                    ),
                  ),
                ),
            ],
          ),
        ),
      ),
    );
  }
}

// ---------------------------------------------------------------- categories

/// _Initial stands in for a category with no photo yet: its first letter, large and soft.
class _Initial extends StatelessWidget {
  const _Initial({required this.name});
  final String name;

  @override
  Widget build(BuildContext context) => Center(
    child: Text(
      name.isEmpty ? '?' : name.characters.first.toUpperCase(),
      style: TextStyle(color: HlBrand.violet.withValues(alpha: 0.55), fontSize: 34, fontWeight: FontWeight.w900),
    ),
  );
}

class _CategoryMatrix extends StatelessWidget {
  const _CategoryMatrix({required this.block, required this.data});
  final SduiBlock block;
  final Hydration data;

  static const List<Color> _tints = <Color>[Color(0xFFF1ECFF), Color(0xFFE4F8F2), Color(0xFFFFEAF2), Color(0xFFFFF7D6), Color(0xFFE3F5F8), Color(0xFFF9E6FB)];

  /// _own is the Studio's own words, picture and colours for category [i] (empty: its own).
  Map<String, dynamic> _own(int i) => ownFor(block, 'own_tiles', 'category_id', data.categories[i].id);

  /// _shown is category [i] with the Studio's words and picture in place of its own.
  SduiTile _shown(int i) {
    final SduiTile t = data.categories[i];
    final Map<String, dynamic> o = _own(i);
    final String label = wordsOf(o['label']);
    return SduiTile(id: t.id, title: label.isEmpty ? t.title : label, image: MediaView.fromJson(o['media']) ?? t.image, link: t.link, tag: t.tag);
  }

  @override
  Widget build(BuildContext context) {
    if (data.categories.isEmpty) {
      return const SizedBox.shrink();
    }
    final int cols = block.number('columns', 4).clamp(2, 6);
    final HlColors c = context.hl.colors;
    final String style = block.str('style');
    final TileLook look = TileLook(block);
    final Widget header = BlockHeader(title: block.text('title'), subtitle: block.text('subtitle'), onSeeAll: _seeAll(context, block, data));
    Widget grid(double Function(double w) height, Widget Function(int i, double w) one, {double gap = 10, double run = 10}) => Padding(
      padding: const EdgeInsets.symmetric(horizontal: 12),
      child: LayoutBuilder(
        builder: (BuildContext context, BoxConstraints box) {
          final int n = style == 'cards' ? 2 : cols;
          final double w = (box.maxWidth - (n - 1) * gap) / n;
          return Wrap(spacing: gap, runSpacing: run, children: <Widget>[
            for (int i = 0; i < data.categories.length; i++) SizedBox(width: w, height: height(w) <= 0 ? null : height(w), child: StudioMotion(kind: look.motion, child: one(i, w))),
          ]);
        },
      ),
    );
    if (style == 'scroll') {
      final double w = 78 * look.scale;
      return Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
        header,
        HorizontalRow(gap: 10, children: <Widget>[for (int i = 0; i < data.categories.length; i++) SizedBox(width: w, child: StudioMotion(kind: look.motion, child: _tile(context, c, look, i, 11)))]),
      ]);
    }
    if (style == 'glass') {
      return Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
        header,
        grid((double w) => 0, (int i, double w) => GlassTile(tile: _shown(i), onTap: () => _run(context, SduiAction.fromLink(data.categories[i].link)))),
      ]);
    }
    if (style == 'cards') {
      return Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
        header,
        grid((double w) => w * 0.62 * look.scale.clamp(0.8, 1.4), (int i, double w) => _card(context, c, look, i)),
      ]);
    }
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: <Widget>[
        header,
        grid((double w) => 0, (int i, double w) => _tile(context, c, look, i, 11.5), gap: 8, run: 12),
      ],
    );
  }

  /// _tile is one small tile: a tinted square picture with the name under it.
  Widget _tile(BuildContext context, HlColors c, TileLook look, int i, double font) {
    final SduiTile t = _shown(i);
    final Map<String, dynamic> o = _own(i);
    return Semantics(
      button: true,
      label: t.title,
      child: Pressable(
        onTap: () => _run(context, SduiAction.fromLink(t.link)),
        child: Column(
          children: <Widget>[
            AspectRatio(
              aspectRatio: 1,
              child: LayoutBuilder(
                builder: (BuildContext context, BoxConstraints box) => look.tile(
                  w: box.maxWidth,
                  h: box.maxWidth,
                  usual: c.isNight ? c.raised : _tints[i % _tints.length],
                  fromHere: parseHex(asString(o['bg_color'])),
                  toHere: parseHex(asString(o['bg_end_color'])),
                  pictureHere: MediaView.fromJson(o['bg_media']),
                  pad: EdgeInsets.all(look.shape == 'none' ? 0 : 8),
                  child: t.image == null ? _Initial(name: t.title) : HlMedia(t.image, fit: BoxFit.contain, background: Colors.transparent),
                ),
              ),
            ),
            const SizedBox(height: 6),
            Text(
              t.title,
              maxLines: 2,
              textAlign: TextAlign.center,
              overflow: TextOverflow.ellipsis,
              style: TextStyle(color: look.ink ?? c.ink, fontSize: font, fontWeight: FontWeight.w600, height: 1.15),
            ),
          ],
        ),
      ),
    );
  }

  /// _card is one big card: the name and deal on a tint, the picture in the corner.
  Widget _card(BuildContext context, HlColors c, TileLook look, int i) {
    final SduiTile t = _shown(i);
    final Map<String, dynamic> o = _own(i);
    return Semantics(
      button: true,
      label: t.title,
      child: Pressable(
        onTap: () => _run(context, SduiAction.fromLink(t.link)),
        child: LayoutBuilder(
          builder: (BuildContext context, BoxConstraints box) => look.tile(
            w: box.maxWidth,
            h: box.maxHeight,
            usual: c.isNight ? c.raised : _tints[i % _tints.length],
            fromHere: parseHex(asString(o['bg_color'])),
            toHere: parseHex(asString(o['bg_end_color'])),
            pictureHere: MediaView.fromJson(o['bg_media']),
            child: Stack(children: <Widget>[
              Positioned(right: -6, bottom: -6, width: 96 * look.scale, height: 96 * look.scale,
                  child: t.image == null ? _Initial(name: t.title) : HlMedia(t.image, fit: BoxFit.contain, background: Colors.transparent)),
              Padding(
                padding: const EdgeInsets.fromLTRB(12, 12, 70, 8),
                child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                  Text(t.title, maxLines: 2, overflow: TextOverflow.ellipsis, style: TextStyle(color: look.ink ?? c.ink, fontSize: 14, fontWeight: FontWeight.w800, height: 1.15)),
                  if (t.tag.isNotEmpty) ...<Widget>[
                    const SizedBox(height: 4),
                    Text(t.tag, style: const TextStyle(color: Color(0xFF0C831F), fontSize: 11.5, fontWeight: FontWeight.w800)),
                  ],
                ]),
              ),
            ]),
          ),
        ),
      ),
    );
  }
}

// ---------------------------------------------------------------- product rails

class _ProductRail extends StatelessWidget {
  const _ProductRail({required this.block, required this.data, this.flash = false});
  final SduiBlock block;
  final Hydration data;
  final bool flash;

  @override
  Widget build(BuildContext context) {
    final String variant = block.cardVariant.isEmpty ? 'zepto_compact' : block.cardVariant;
    // A rail of stores in the "links" style is the strip of partner pages under the hero.
    if (block.str('style') == 'links' && data.stores.isNotEmpty) {
      return StoreLinks(stores: data.stores);
    }
    final List<Widget> items = <Widget>[
      for (final ProductCard p in data.products) ProductTile(card: p, variant: variant, width: cardWidthFor(block), flash: flash),
      for (final SduiService s in data.services) ServicePackageCard(service: s),
      for (final SduiStore s in data.stores) StoreTile(store: s),
    ];
    if (items.isEmpty) {
      return const SizedBox.shrink();
    }
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: <Widget>[
        if (!flash) BlockHeader(title: block.text('title'), subtitle: block.text('subtitle'), onSeeAll: _seeAll(context, block, data)),
        HorizontalRow(children: items),
      ],
    );
  }
}

/// HorizontalRow is a sideways list whose items size themselves (cards of any height).
class HorizontalRow extends StatelessWidget {
  /// Creates a row.
  const HorizontalRow({super.key, required this.children, this.gap = 10, this.padding = const EdgeInsets.fromLTRB(16, 18, 16, 6)});

  /// children are the items.
  final List<Widget> children;

  /// gap is the space between items.
  final double gap;

  /// padding is the room around the row (top room lets the mascot hop above a card).
  final EdgeInsets padding;

  @override
  Widget build(BuildContext context) => SingleChildScrollView(
    scrollDirection: Axis.horizontal,
    clipBehavior: Clip.none,
    padding: padding,
    child: Row(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: <Widget>[
        for (int i = 0; i < children.length; i++) ...<Widget>[if (i > 0) SizedBox(width: gap), children[i]],
      ],
    ),
  );
}

/// StoreLinks is a sideways strip of small tiles, one per partner store, each opening its page.
class StoreLinks extends StatelessWidget {
  /// Creates the strip.
  const StoreLinks({super.key, required this.stores});

  /// stores are the stores, nearest first.
  final List<SduiStore> stores;

  // Tile washes from the palette, in turn, behind a store with no photo.
  static const List<Color> _washes = <Color>[Color(0xFFF1ECFF), Color(0xFFFFE9F1), Color(0xFFE3FAF4), Color(0xFFE6F7FA), Color(0xFFFFF8D9)];

  @override
  Widget build(BuildContext context) {
    final HlColors c = context.hl.colors;
    return SizedBox(
      height: 132,
      child: ListView.separated(
        scrollDirection: Axis.horizontal,
        padding: const EdgeInsets.fromLTRB(12, 14, 12, 4),
        itemCount: stores.length,
        separatorBuilder: (_, _) => const SizedBox(width: 10),
        itemBuilder: (BuildContext context, int i) {
          final SduiStore st = stores[i];
          final String initial = st.name.trim().isEmpty ? '?' : st.name.trim().characters.first.toUpperCase();
          return Semantics(
            button: true,
            label: st.name,
            child: Pressable(
              onTap: () => _run(context, SduiAction(type: 'open_store', target: st.id)),
              child: SizedBox(
                width: 84,
                child: Column(
                  children: <Widget>[
                    Container(
                      width: 84,
                      height: 76,
                      decoration: BoxDecoration(
                        color: c.surface,
                        borderRadius: BorderRadius.circular(18),
                        border: Border.all(color: HlBrand.lavenderLine),
                        boxShadow: <BoxShadow>[BoxShadow(color: HlBrand.indigo.withValues(alpha: 0.06), blurRadius: 10, offset: const Offset(0, 4))],
                      ),
                      clipBehavior: Clip.antiAlias,
                      child: st.image != null
                          ? HlMedia(st.image, fit: BoxFit.cover)
                          : ColoredBox(
                              color: _washes[i % _washes.length],
                              child: Center(
                                child: Text(
                                  initial,
                                  style: const TextStyle(color: HlBrand.violet, fontSize: 30, fontWeight: FontWeight.w900),
                                ),
                              ),
                            ),
                    ),
                    const SizedBox(height: 6),
                    Text(
                      st.name,
                      maxLines: 2,
                      textAlign: TextAlign.center,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(color: c.ink, fontSize: 11.5, fontWeight: FontWeight.w800, height: 1.15),
                    ),
                  ],
                ),
              ),
            ),
          );
        },
      ),
    );
  }
}

/// StoreTile is a store in a rail (store lists, service providers).
class StoreTile extends StatelessWidget {
  /// Creates a tile.
  const StoreTile({super.key, required this.store, this.width = 220});

  /// store is the store.
  final SduiStore store;

  /// width is the tile width.
  final double width;

  @override
  Widget build(BuildContext context) {
    final HlColors c = context.hl.colors;
    return Semantics(
      button: true,
      label: store.name,
      child: Pressable(
        onTap: () => _run(context, SduiAction(type: 'open_store', target: store.id)),
        child: Container(
          width: width,
          decoration: BoxDecoration(
            color: c.surface,
            borderRadius: BorderRadius.circular(18),
            border: Border.all(color: c.isNight ? c.raised : HlBrand.lavenderLine),
          ),
          clipBehavior: Clip.antiAlias,
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              AspectRatio(aspectRatio: 16 / 9, child: HlMedia(store.image, large: true)),
              Padding(
                padding: const EdgeInsets.all(10),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: <Widget>[
                    Row(
                      children: <Widget>[
                        Expanded(
                          child: Text(
                            store.name,
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: TextStyle(color: c.ink, fontWeight: FontWeight.w800, fontSize: 14),
                          ),
                        ),
                        if (store.sponsored)
                          Text(
                            store.adLabel.isEmpty ? tr('Ad') : store.adLabel,
                            style: TextStyle(color: c.muted, fontSize: 10, fontWeight: FontWeight.w700),
                          ),
                      ],
                    ),
                    const SizedBox(height: 3),
                    Row(
                      children: <Widget>[
                        if (store.ratingCount > 0) ...<Widget>[
                          const Icon(FluentIcons.star_24_filled, size: 13, color: Color(0xFFE8A400)),
                          const SizedBox(width: 2),
                          Text(
                            formatRating(store.ratingX100),
                            style: TextStyle(color: c.ink2, fontSize: 12, fontWeight: FontWeight.w700),
                          ),
                          const SizedBox(width: 8),
                        ],
                        if (store.distanceM > 0) Text(formatDistance(store.distanceM), style: TextStyle(color: c.muted, fontSize: 12)),
                      ],
                    ),
                    if (store.tagline.isNotEmpty)
                      Padding(
                        padding: const EdgeInsets.only(top: 3),
                        child: Text(
                          store.tagline,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: TextStyle(color: c.muted, fontSize: 12),
                        ),
                      ),
                  ],
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

// ---------------------------------------------------------------- flash strip + countdown

class _FlashStrip extends StatelessWidget {
  const _FlashStrip({required this.block, required this.data});
  final SduiBlock block;
  final Hydration data;

  @override
  Widget build(BuildContext context) {
    final DateTime? ends = DateTime.tryParse(block.str('ends_at'));
    if (ends == null) {
      return const SizedBox.shrink();
    }
    return Countdown(
      endsAt: ends,
      builder: (BuildContext context, Duration left) {
        if (left <= Duration.zero) {
          return const SizedBox.shrink(); // collapses on expiry
        }
        return Container(
          margin: const EdgeInsets.fromLTRB(12, 14, 12, 4),
          decoration: BoxDecoration(
            gradient: const LinearGradient(colors: <Color>[Color(0xFF5558F0), Color(0xFFE40068)]),
            borderRadius: BorderRadius.circular(22),
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              Padding(
                padding: const EdgeInsets.fromLTRB(14, 12, 8, 0),
                child: Row(
                  children: <Widget>[
                    const Icon(FluentIcons.flash_24_filled, color: Color(0xFFECD82D), size: 22),
                    const SizedBox(width: 6),
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: <Widget>[
                          Text(
                            block.text('title'),
                            style: const TextStyle(color: Colors.white, fontSize: 17, fontWeight: FontWeight.w900),
                          ),
                          if (block.text('subtitle').isNotEmpty) Text(block.text('subtitle'), style: TextStyle(color: Colors.white.withValues(alpha: 0.9), fontSize: 12)),
                        ],
                      ),
                    ),
                    _Clock(left: left),
                    const MascotView(pose: 'flash_sale', size: 54, motion: MascotMotion.bounce),
                  ],
                ),
              ),
              if (data.products.isNotEmpty) _ProductRail(block: block, data: data, flash: true),
              const SizedBox(height: 8),
            ],
          ),
        );
      },
    );
  }
}

class _Clock extends StatelessWidget {
  const _Clock({required this.left});
  final Duration left;

  @override
  Widget build(BuildContext context) {
    String two(int n) => n.toString().padLeft(2, '0');
    final int h = left.inHours, m = left.inMinutes % 60, s = left.inSeconds % 60;
    Widget box(String t) => Container(
      margin: const EdgeInsets.symmetric(horizontal: 1.5),
      padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 3),
      decoration: BoxDecoration(color: Colors.white, borderRadius: BorderRadius.circular(6)),
      child: Text(
        t,
        style: const TextStyle(color: HlBrand.indigo, fontWeight: FontWeight.w900, fontSize: 13, fontFeatures: <FontFeature>[FontFeature.tabularFigures()]),
      ),
    );
    return Semantics(
      label: tr('Ends in {h} hours {m} minutes', {'h': h, 'm': m}),
      child: ExcludeSemantics(
        child: Row(mainAxisSize: MainAxisSize.min, children: <Widget>[box(h > 99 ? '99+' : two(h)), box(two(m)), box(two(s))]),
      ),
    );
  }
}

/// Countdown rebuilds every second with the time left until [endsAt] (server time when the app
/// knows the offset: set [Countdown.serverOffset] from the server's Date header).
class Countdown extends StatefulWidget {
  /// Creates a countdown.
  const Countdown({super.key, required this.endsAt, required this.builder});

  /// endsAt is the end time.
  final DateTime endsAt;

  /// builder draws the time left.
  final Widget Function(BuildContext context, Duration left) builder;

  /// serverOffset is server time minus phone time (keeps every countdown honest on a wrong clock).
  static Duration serverOffset = Duration.zero;

  @override
  State<Countdown> createState() => _CountdownState();
}

class _CountdownState extends State<Countdown> {
  Timer? _t;

  Duration get _left => widget.endsAt.difference(DateTime.now().add(Countdown.serverOffset));

  @override
  void initState() {
    super.initState();
    _t = Timer.periodic(const Duration(seconds: 1), (_) {
      if (mounted) {
        setState(() {});
        if (_left <= Duration.zero) {
          _t?.cancel();
        }
      }
    });
  }

  @override
  void dispose() {
    _t?.cancel();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => widget.builder(context, _left);
}

// ---------------------------------------------------------------- price points

class _PricePoints extends StatelessWidget {
  const _PricePoints({required this.block});
  final SduiBlock block;

  static const List<List<Color>> _grads = <List<Color>>[
    <Color>[Color(0xFFE40068), Color(0xFF5558F0)],
    <Color>[Color(0xFF10DCAC), Color(0xFF4447D9)],
    <Color>[Color(0xFFECD82D), Color(0xFFE40068)],
    <Color>[Color(0xFF14B2C1), Color(0xFFDC14CA)],
  ];

  @override
  Widget build(BuildContext context) {
    final List<Map<String, dynamic>> pts = block.list('points');
    if (pts.isEmpty) {
      return const SizedBox.shrink();
    }
    final TileLook look = TileLook(block);
    final double side = 92 * look.scale;
    final bool pill = look.shape == 'pill';
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: <Widget>[
        BlockHeader(title: block.text('title'), subtitle: block.text('subtitle')),
        HorizontalRow(
          padding: const EdgeInsets.symmetric(horizontal: 16),
          children: <Widget>[
            for (int i = 0; i < pts.length; i++)
              Builder(
                builder: (BuildContext context) {
                  final Map<String, dynamic> pt = pts[i];
                  final int cap = asInt(pt['max_price_paise']);
                  final String label = wordsOf(pt['label']);
                  final List<Color> g = _grads[i % _grads.length];
                  // This button's colours, else the block's, else the usual gradient.
                  final Color? a = parseHex(asString(pt['bg_color'])) ?? look.from;
                  final Color? z = parseHex(asString(pt['bg_color'])) != null ? parseHex(asString(pt['bg_end_color'])) : (parseHex(asString(pt['bg_end_color'])) ?? look.to);
                  final Color ink = parseHex(asString(pt['text_color'])) ?? look.ink ?? Colors.white;
                  final MediaView? pic = MediaView.fromJson(pt['media']);
                  final List<Color> colours = a == null ? g : <Color>[a, z ?? a];
                  final Widget words = Column(
                    mainAxisAlignment: MainAxisAlignment.center,
                    mainAxisSize: MainAxisSize.min,
                    children: <Widget>[
                      Text(
                        label.isNotEmpty ? label : 'UNDER',
                        textAlign: TextAlign.center,
                        maxLines: 2,
                        style: TextStyle(color: ink, fontSize: 10.5 * look.scale.clamp(0.9, 1.3), fontWeight: FontWeight.w800, letterSpacing: 1),
                      ),
                      if (label.isEmpty)
                        Text(
                          rupeesShort(cap),
                          style: TextStyle(color: ink, fontSize: 24 * look.scale.clamp(0.8, 1.4), fontWeight: FontWeight.w900, height: 1.05),
                        ),
                    ],
                  );
                  return Semantics(
                    button: true,
                    label: label.isNotEmpty ? label : 'Under ${rupeesShort(cap)}',
                    child: Pressable(
                      onTap: () => _run(context, SduiAction.fromJson(pt['action'])),
                      child: StudioMotion(
                        kind: look.motion,
                        child: look.tile(
                          w: pill ? side * 1.6 : side,
                          h: pill ? side * 0.6 : side,
                          fromHere: colours.first,
                          toHere: colours.last,
                          shadow: <BoxShadow>[BoxShadow(color: colours.last.withValues(alpha: 0.3), blurRadius: 10, offset: const Offset(0, 4))],
                          child: pic == null
                              ? words
                              : Stack(fit: StackFit.expand, children: <Widget>[
                                  Padding(padding: EdgeInsets.all(side * 0.08), child: HlMedia(pic, fit: BoxFit.contain, background: Colors.transparent)),
                                  Align(alignment: Alignment.bottomCenter, child: Padding(padding: const EdgeInsets.only(bottom: 6), child: words)),
                                ]),
                        ),
                      ),
                    ),
                  );
                },
              ),
          ],
        ),
      ],
    );
  }
}

// ---------------------------------------------------------------- value grid

class _BrandRail extends StatelessWidget {
  const _BrandRail({required this.block, required this.data});
  final SduiBlock block;
  final Hydration data;

  @override
  Widget build(BuildContext context) {
    if (data.brands.isEmpty) {
      return const SizedBox.shrink();
    }
    final HlColors c = context.hl.colors;
    final TileLook look = TileLook(block, shape: 'circle');
    final double side = 72 * look.scale;
    final bool names = block.props['show_names'] != false;
    Widget logo(SduiBrand b) {
      final Map<String, dynamic> own = ownFor(block, 'own_logos', 'brand_id', b.id);
      final String name = wordsOf(own['label']).isEmpty ? b.name : wordsOf(own['label']);
      final MediaView? pic = MediaView.fromJson(own['media']) ?? (b.logo == null || (b.logo!.id.isEmpty && b.logo!.url.isEmpty) ? null : b.logo);
      return Semantics(
        button: true,
        label: name,
        child: Pressable(
          onTap: () => _run(context, SduiAction.fromLink(b.link) ?? SduiAction(type: 'open_search', target: b.name)),
          child: SizedBox(
            width: side + 12,
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: <Widget>[
                StudioMotion(
                  kind: look.motion,
                  child: look.tile(
                    w: side,
                    h: side,
                    usual: Colors.white,
                    fromHere: parseHex(asString(own['bg_color'])),
                    pad: EdgeInsets.all(look.shape == 'none' ? 0 : side * 0.14),
                    border: Border.all(color: HlBrand.lavenderLine),
                    shadow: <BoxShadow>[BoxShadow(color: HlBrand.indigo.withValues(alpha: 0.06), blurRadius: 8)],
                    // No logo uploaded yet: the brand's initials.
                    child: pic == null ? _Initials(name: name) : HlMedia(pic, fit: BoxFit.contain, background: Colors.transparent),
                  ),
                ),
                if (names) ...<Widget>[
                  const SizedBox(height: 6),
                  Text(
                    name,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(color: look.ink ?? c.ink2, fontSize: 11.5, fontWeight: FontWeight.w700),
                  ),
                ],
              ],
            ),
          ),
        ),
      );
    }

    final List<Widget> items = <Widget>[for (final SduiBrand b in data.brands) logo(b)];
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: <Widget>[
        BlockHeader(title: block.text('title'), subtitle: block.text('subtitle'), onSeeAll: _seeAll(context, block, data)),
        if (block.str('style') == 'marquee')
          SizedBox(height: side + (names ? 40 : 16), child: Marquee(children: items))
        else
          HorizontalRow(padding: const EdgeInsets.symmetric(horizontal: 16), children: items),
      ],
    );
  }
}

/// Marquee scrolls [children] sideways forever (brand logos, offer tickers). A finger can still
/// drag it; it stops on "reduce motion".
class Marquee extends StatefulWidget {
  /// Creates a ticker.
  const Marquee({super.key, required this.children, this.speed = 30, this.gap = 12});

  /// children repeat end to end.
  final List<Widget> children;

  /// speed is pixels per second.
  final double speed;

  /// gap is the space between items.
  final double gap;

  @override
  State<Marquee> createState() => _MarqueeState();
}

class _MarqueeState extends State<Marquee> with SingleTickerProviderStateMixin {
  final ScrollController _sc = ScrollController();
  Ticker? _ticker;
  Duration _last = Duration.zero;
  bool _held = false;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (context.hl.liveMotion && _ticker == null) {
      _ticker = createTicker((Duration now) {
        final double dt = (now - _last).inMicroseconds / 1e6;
        _last = now;
        if (_held || !_sc.hasClients || dt > 0.2) {
          return;
        }
        _sc.jumpTo(_sc.offset + widget.speed * dt);
      })..start();
    }
  }

  @override
  void dispose() {
    _ticker?.dispose();
    _sc.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    if (widget.children.isEmpty) {
      return const SizedBox.shrink();
    }
    return Listener(
      onPointerDown: (_) => _held = true,
      onPointerUp: (_) => _held = false,
      onPointerCancel: (_) => _held = false,
      child: ListView.builder(
        controller: _sc,
        scrollDirection: Axis.horizontal,
        padding: const EdgeInsets.symmetric(horizontal: 16),
        itemBuilder: (BuildContext context, int i) => Padding(
          padding: EdgeInsets.only(right: widget.gap),
          child: widget.children[i % widget.children.length],
        ),
      ),
    );
  }
}

// ---------------------------------------------------------------- banners + campaign header

/// ContextBanner is the slim offer banner, a marquee ticker, or (variant campaign_header) the big
/// header of a campaign or festival page with its mascot pose.
class ContextBanner extends StatelessWidget {
  /// Creates a banner.
  const ContextBanner({super.key, required this.block, this.data = Hydration.empty});

  /// block is the banner block.
  final SduiBlock block;

  /// data carries the lists of the pieces inside it (parts).
  final Hydration data;

  @override
  Widget build(BuildContext context) {
    if (block.str('variant') == 'campaign_header') {
      return _build(context);
    }
    return StudioMotion(kind: block.str('enter'), child: _build(context));
  }

  Widget _build(BuildContext context) {
    final SduiHost? host = SduiHost.maybeOf(context);
    final ScreenTheme theme = host?.theme ?? ScreenTheme.brand;
    final String title = block.text('title'), sub = block.text('subtitle'), mascot = block.str('mascot');
    final MediaView? media = MediaView.fromJson(block.props['media']);
    if (block.str('variant') == 'campaign_header') {
      return CampaignHeader(title: title, subtitle: sub, mascot: mascot, theme: theme, media: media);
    }
    final Color? bg = parseHex(block.str('bg')), bgEnd = parseHex(block.str('bg_end'));
    final List<Color> g = bg != null ? <Color>[bg, bgEnd ?? bg] : (theme.gradient.length >= 2 ? theme.gradient : HlBrand.header);
    final Color ink = parseHex(block.str('title_color')) ?? theme.headerText;
    final Widget? legos = insideLegos(block, data);
    if (legos != null) {
      // A banner made of the Studio's own pieces: its colours or picture behind, its words and
      // mascot on top, then the pieces.
      return Container(
        margin: const EdgeInsets.fromLTRB(12, 14, 12, 0),
        clipBehavior: Clip.antiAlias,
        decoration: BoxDecoration(gradient: LinearGradient(begin: Alignment.topLeft, end: Alignment.bottomRight, colors: g), borderRadius: BorderRadius.circular(20)),
        child: Stack(children: <Widget>[
          if (media != null) Positioned.fill(child: HlMedia(media, large: true, fit: BoxFit.cover)),
          Column(crossAxisAlignment: CrossAxisAlignment.stretch, mainAxisSize: MainAxisSize.min, children: <Widget>[
            if (title.isNotEmpty || mascot.isNotEmpty)
              Pressable(
                onTap: () => _run(context, block.action),
                child: Padding(
                  padding: const EdgeInsets.fromLTRB(16, 12, 8, 4),
                  child: Row(children: <Widget>[
                    Expanded(
                      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                        if (title.isNotEmpty) Text(title, maxLines: 2, overflow: TextOverflow.ellipsis, style: TextStyle(color: ink, fontSize: 16.5, height: 1.15, fontWeight: FontWeight.w900)),
                        if (sub.isNotEmpty) Text(sub, maxLines: 2, overflow: TextOverflow.ellipsis, style: TextStyle(color: ink.withValues(alpha: 0.9), fontSize: 12.5)),
                      ]),
                    ),
                    if (mascot.isNotEmpty) MascotView(pose: mascot, size: 72, motion: mascotMotionOf(block.str('motion'))),
                  ]),
                ),
              ),
            legos,
          ]),
        ]),
      );
    }
    if (block.str('style') == 'marquee') {
      final String line = <String>[title, sub].where((String s) => s.isNotEmpty).join('  •  ');
      return Semantics(
        button: true,
        label: line,
        child: Pressable(
          onTap: () => _run(context, block.action),
          child: Container(
            height: 40,
            margin: const EdgeInsets.fromLTRB(12, 14, 12, 0),
            decoration: BoxDecoration(
              gradient: LinearGradient(colors: g),
              borderRadius: BorderRadius.circular(12),
            ),
            child: ClipRRect(
              borderRadius: BorderRadius.circular(12),
              child: ExcludeSemantics(
                child: Marquee(
                  speed: 40,
                  gap: 28,
                  children: <Widget>[
                    Center(
                      child: Row(
                        mainAxisSize: MainAxisSize.min,
                        children: <Widget>[
                          const Icon(FluentIcons.flash_24_filled, color: Color(0xFFECD82D), size: 16),
                          const SizedBox(width: 6),
                          Text(
                            line,
                            style: TextStyle(color: ink, fontWeight: FontWeight.w800, fontSize: 13),
                          ),
                        ],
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
    if (media != null && title.isEmpty) {
      return Padding(
        padding: const EdgeInsets.fromLTRB(16, 14, 16, 0),
        child: Pressable(
          onTap: () => _run(context, block.action),
          child: AspectRatio(aspectRatio: 3.2, child: HlMedia(media, large: true, radius: 16)),
        ),
      );
    }
    return Semantics(
      button: true,
      label: '$title. $sub',
      child: Pressable(
        onTap: () => _run(context, block.action),
        child: Container(
          margin: const EdgeInsets.fromLTRB(12, 14, 12, 0),
          height: 92,
          decoration: BoxDecoration(
            gradient: LinearGradient(begin: Alignment.topLeft, end: Alignment.bottomRight, colors: g),
            borderRadius: BorderRadius.circular(20),
          ),
          child: Stack(
            clipBehavior: Clip.none,
            children: <Widget>[
              if (theme.scrim != null)
                Positioned.fill(
                  child: DecoratedBox(
                    decoration: BoxDecoration(color: theme.scrim, borderRadius: BorderRadius.circular(20)),
                  ),
                ),
              Positioned(
                left: 16,
                top: 0,
                bottom: 0,
                right: mascot.isEmpty ? 40 : 108,
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  mainAxisAlignment: MainAxisAlignment.center,
                  children: <Widget>[
                    // Two lines for the title so longer copy (and Hindi/Marathi) is never cut mid-word.
                    Text(
                      title,
                      maxLines: 2,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(color: ink, fontSize: 16.5, height: 1.15, fontWeight: FontWeight.w900),
                    ),
                    if (sub.isNotEmpty)
                      Text(
                        sub,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: TextStyle(color: ink.withValues(alpha: 0.9), fontSize: 12.5),
                      ),
                  ],
                ),
              ),
              if (mascot.isNotEmpty)
                Positioned(
                  right: 6,
                  bottom: 0,
                  child: MascotView(pose: mascot, size: 100, motion: mascotMotionOf(block.str('motion'))),
                )
              else
                Positioned(right: 12, top: 0, bottom: 0, child: Icon(FluentIcons.chevron_right_24_regular, color: ink)),
            ],
          ),
        ),
      ),
    );
  }
}

/// CampaignHeader is the big themed header of a campaign or festival page.
class CampaignHeader extends StatelessWidget {
  /// Creates a header.
  const CampaignHeader({super.key, required this.title, this.subtitle = '', this.mascot = '', this.theme = ScreenTheme.brand, this.media, this.topPadding = 0});

  /// title is the page title.
  final String title;

  /// subtitle is the line under it.
  final String subtitle;

  /// mascot is the pose key.
  final String mascot;

  /// theme gives the gradient and text colour.
  final ScreenTheme theme;

  /// media is an optional backdrop picture.
  final MediaView? media;

  /// topPadding keeps the text below the status bar when the header runs under it.
  final double topPadding;

  @override
  Widget build(BuildContext context) {
    final List<Color> g = theme.gradient.length >= 2 ? theme.gradient : HlBrand.header;
    final Color ink = theme.headerText;
    return Container(
      height: 210 + topPadding,
      decoration: BoxDecoration(
        gradient: LinearGradient(begin: Alignment.topCenter, end: Alignment.bottomCenter, colors: g),
      ),
      child: Stack(
        clipBehavior: Clip.hardEdge,
        children: <Widget>[
          if (media != null)
            Positioned.fill(
              child: Opacity(opacity: 0.35, child: HlMedia(media, large: true, background: Colors.transparent)),
            ),
          if (theme.scrim != null) Positioned.fill(child: ColoredBox(color: theme.scrim!)),
          if (context.hl.tier != DeviceTier.low) const Positioned.fill(child: Confetti(pieces: 22, loop: true)),
          Positioned(
            left: 20,
            right: mascot.isEmpty ? 20 : 150,
            top: topPadding + 24,
            bottom: 20,
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              mainAxisAlignment: MainAxisAlignment.center,
              children: <Widget>[
                Semantics(
                  header: true,
                  child: Text(
                    title,
                    maxLines: 3,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(color: ink, fontSize: 28, fontWeight: FontWeight.w900, height: 1.05, letterSpacing: -0.6),
                  ),
                ),
                if (subtitle.isNotEmpty)
                  Padding(
                    padding: const EdgeInsets.only(top: 8),
                    child: Text(
                      subtitle,
                      maxLines: 2,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(color: ink.withValues(alpha: 0.92), fontSize: 14),
                    ),
                  ),
              ],
            ),
          ),
          if (mascot.isNotEmpty)
            Positioned(
              right: 4,
              bottom: -6,
              child: MascotView(pose: mascot, size: 160, motion: MascotMotion.popIn, hd: true),
            ),
        ],
      ),
    );
  }
}

// ---------------------------------------------------------------- quick actions

class _QuickActions extends StatelessWidget {
  const _QuickActions({required this.block});
  final SduiBlock block;

  @override
  Widget build(BuildContext context) {
    final List<Map<String, dynamic>> acts = block.list('actions');
    if (acts.isEmpty) {
      return const SizedBox.shrink();
    }
    final HlColors c = context.hl.colors;
    final String mascot = block.str('mascot');
    final TileLook look = TileLook(block);
    final double w = 84 * look.scale, icon = 40 * look.scale;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: <Widget>[
        BlockHeader(title: block.text('title'), subtitle: block.text('subtitle')),
        HorizontalRow(
          padding: const EdgeInsets.fromLTRB(16, 4, 16, 4),
          gap: 10,
          children: <Widget>[
            if (mascot.isNotEmpty) MascotView(pose: mascot, size: 76, motion: MascotMotion.wave),
            for (final Map<String, dynamic> a in acts)
              Builder(
                builder: (BuildContext context) {
                  final SduiAction? act = SduiAction.fromJson(a['action']);
                  final String label = wordsOf(a['label']);
                  // The Studio saves icon_media_id; the page carries it as icon_media.
                  final MediaView? pic = MediaView.fromJson(a['icon_media']) ?? MediaView.fromJson(a['media']);
                  final String key = act?.serviceKey.isNotEmpty == true ? act!.serviceKey : (act?.target ?? '');
                  final bool round = look.shape == 'circle';
                  final Widget picture = SizedBox(
                    width: icon,
                    height: icon,
                    child: pic != null ? HlMedia(pic, fit: BoxFit.contain, background: Colors.transparent) : FluentColorIcon(FluentColor.forService(key), size: icon * 0.9),
                  );
                  final Widget name = Text(
                    label,
                    maxLines: 2,
                    textAlign: TextAlign.center,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(color: look.ink ?? c.ink, fontSize: 11.5 * look.scale.clamp(0.9, 1.2), fontWeight: FontWeight.w700, height: 1.15),
                  );
                  final Widget tile = look.tile(
                    w: w,
                    h: round ? w : null,
                    usual: c.surface,
                    fromHere: parseHex(asString(a['bg_color'])),
                    toHere: parseHex(asString(a['bg_end_color'])),
                    pad: EdgeInsets.symmetric(vertical: round ? 0 : 10, horizontal: 6),
                    border: Border.all(color: c.isNight ? c.raised : HlBrand.lavenderLine),
                    // A circle holds just the picture; the words go under it.
                    child: round ? Center(child: picture) : Column(mainAxisSize: MainAxisSize.min, children: <Widget>[picture, const SizedBox(height: 6), name]),
                  );
                  return Semantics(
                    button: true,
                    label: label,
                    child: Pressable(
                      onTap: () => _run(context, act),
                      child: StudioMotion(
                        kind: look.motion,
                        child: round ? SizedBox(width: w, child: Column(mainAxisSize: MainAxisSize.min, children: <Widget>[tile, const SizedBox(height: 6), name])) : tile,
                      ),
                    ),
                  );
                },
              ),
          ],
        ),
      ],
    );
  }
}

// ---------------------------------------------------------------- merchant header

/// _MerchantHeader is a store page's shop card. "size" (Studio or the shop's own page designer):
/// compact (logo, name and rating in one card), regular (a cover band above) or tall (a big cover).
/// "cover_media_id" is a photo of the shop for the cover; without one the cover is the brand gradient.
class _MerchantHeader extends StatelessWidget {
  const _MerchantHeader({required this.block, required this.data});
  final SduiBlock block;
  final Hydration data;

  @override
  Widget build(BuildContext context) {
    if (data.stores.isEmpty) {
      return const SizedBox.shrink();
    }
    final SduiStore s = data.stores.first;
    final HlColors c = context.hl.colors;
    final String size = block.str('size');
    final MediaView? cover = MediaView.fromJson(block.props['cover_media']);
    final double coverHeight = switch (size) { 'compact' => 0, 'tall' => 190, _ => 112 };
    final Widget logo = Container(
      width: 68,
      height: 68,
      padding: const EdgeInsets.all(3),
      decoration: BoxDecoration(color: c.surface, borderRadius: BorderRadius.circular(18), boxShadow: context.hl.softShadow),
      child: ClipRRect(borderRadius: BorderRadius.circular(15), child: HlMedia(s.image, width: 62, height: 62)),
    );
    final Widget details = Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: <Widget>[
        Row(children: <Widget>[
          Flexible(child: Text(s.name, maxLines: 1, overflow: TextOverflow.ellipsis, style: TextStyle(color: c.ink, fontSize: 18, fontWeight: FontWeight.w900))),
          const SizedBox(width: 4),
          const Icon(FluentIcons.checkmark_starburst_24_filled, size: 16, color: HlBrand.headerEnd),
        ]),
        if (s.tagline.isNotEmpty) Text(s.tagline, maxLines: 2, overflow: TextOverflow.ellipsis, style: TextStyle(color: c.muted, fontSize: 12.5)),
        const SizedBox(height: 6),
        Wrap(spacing: 6, runSpacing: 6, children: <Widget>[
          if (s.ratingCount > 0) _chip(c, FluentIcons.star_24_filled, '${formatRating(s.ratingX100)} (${s.ratingCount})'),
          if (s.distanceM > 0) _chip(c, FluentIcons.location_24_regular, formatDistance(s.distanceM)),
          if (s.fssaiNumber.isNotEmpty) _chip(c, FluentIcons.shield_checkmark_24_regular, 'FSSAI ${s.fssaiNumber}'),
        ]),
      ],
    );
    final BoxDecoration card = BoxDecoration(
      color: c.surface,
      borderRadius: BorderRadius.circular(22),
      border: Border.all(color: c.isNight ? c.hairline : HlBrand.lavenderLine),
      boxShadow: context.hl.softShadow,
    );
    if (coverHeight == 0) {
      return Container(
        margin: const EdgeInsets.fromLTRB(12, 12, 12, 0),
        padding: const EdgeInsets.all(12),
        decoration: card,
        child: Row(children: <Widget>[logo, const SizedBox(width: 12), Expanded(child: details)]),
      );
    }
    return Container(
      margin: const EdgeInsets.fromLTRB(12, 12, 12, 0),
      clipBehavior: Clip.antiAlias,
      decoration: card,
      child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
        // The cover, with the logo sitting on its bottom edge.
        SizedBox(
          height: coverHeight + 34,
          child: Stack(clipBehavior: Clip.none, children: <Widget>[
            Positioned(
              left: 0,
              right: 0,
              top: 0,
              height: coverHeight,
              child: cover != null
                  ? HlMedia(cover, fit: BoxFit.cover, large: size == 'tall')
                  : const DecoratedBox(decoration: BoxDecoration(gradient: LinearGradient(begin: Alignment.topLeft, end: Alignment.bottomRight, colors: HlBrand.header))),
            ),
            Positioned(left: 14, bottom: 0, child: logo),
          ]),
        ),
        Padding(padding: const EdgeInsets.fromLTRB(14, 8, 14, 14), child: details),
      ]),
    );
  }

  static Widget _chip(HlColors c, IconData icon, String text) => Container(
        padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
        decoration: BoxDecoration(color: c.isNight ? c.raised : HlBrand.lavender, borderRadius: BorderRadius.circular(10)),
        child: Row(mainAxisSize: MainAxisSize.min, children: <Widget>[
          Icon(icon, size: 13, color: HlBrand.headerEnd),
          const SizedBox(width: 4),
          Text(text, style: TextStyle(color: c.ink2, fontSize: 11.5, fontWeight: FontWeight.w700)),
        ]),
      );
}

// ---------------------------------------------------------------- product grid

class _ProductGrid extends StatelessWidget {
  const _ProductGrid({required this.block, required this.data});
  final SduiBlock block;
  final Hydration data;

  @override
  Widget build(BuildContext context) {
    if (data.products.isEmpty) {
      return const SizedBox.shrink();
    }
    final String variant = block.cardVariant.isEmpty ? 'zepto_compact' : block.cardVariant;
    // The compact card is drawn for three to a row (four on wide screens), the quick-commerce grid;
    // the other card styles follow the page's "columns".
    final bool compact = variant == 'zepto_compact' || variant == 'subscription_item';
    final bool staggered = block.str('layout') == 'staggered';
    return Column(
      children: <Widget>[
        BlockHeader(title: block.text('title'), subtitle: block.text('subtitle'), onSeeAll: _seeAll(context, block, data)),
        Padding(
          padding: const EdgeInsets.fromLTRB(12, 6, 12, 0),
          child: LayoutBuilder(
            builder: (BuildContext context, BoxConstraints box) {
              // The Studio's "Items in a row" (2 to 5); without one, compact cards go three to a row
              // (four on wide screens) and the other styles two.
              final int cols = block.props['columns'] != null ? block.number('columns', 3).clamp(2, 5) : (compact ? (box.maxWidth > 560 ? 4 : 3) : 2);
              final double gap = compact ? 10 : 8;
              final double w = (box.maxWidth - gap * (cols - 1)) / cols;
              if (!staggered) {
                return Wrap(
                  spacing: gap,
                  runSpacing: compact ? 18 : 14,
                  children: <Widget>[for (final ProductCard p in data.products) ProductTile(card: p, variant: variant, width: w)],
                );
              }
              // staggered: columns fill in turn, the second starts lower (offset grid)
              return Row(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: <Widget>[
                  for (int col = 0; col < cols; col++) ...<Widget>[
                    if (col > 0) SizedBox(width: gap),
                    SizedBox(
                      width: w,
                      child: Column(
                        children: <Widget>[
                          if (col.isOdd) const SizedBox(height: 36),
                          for (int i = col; i < data.products.length; i += cols) ...<Widget>[ProductTile(card: data.products[i], variant: variant, width: w), const SizedBox(height: 14)],
                        ],
                      ),
                    ),
                  ],
                ],
              );
            },
          ),
        ),
      ],
    );
  }
}

/// _Initials stands in for a brand logo that has not been uploaded: one or two letters on a tint.
class _Initials extends StatelessWidget {
  const _Initials({required this.name});
  final String name;

  @override
  Widget build(BuildContext context) {
    final List<String> words = name.trim().split(RegExp(r'\s+')).where((String w) => w.isNotEmpty).toList();
    final String letters = words.isEmpty ? '?' : (words.length == 1 ? words.first.substring(0, 1) : '${words[0][0]}${words[1][0]}').toUpperCase();
    return Container(
      alignment: Alignment.center,
      color: HlBrand.lavender,
      child: Text(
        letters,
        style: const TextStyle(color: HlBrand.violet, fontWeight: FontWeight.w900, fontSize: 20, letterSpacing: -0.5),
      ),
    );
  }
}
