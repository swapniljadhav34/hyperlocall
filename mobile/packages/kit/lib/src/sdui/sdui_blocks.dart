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
import 'product_card.dart';
import 'sdui_host.dart';
import 'sdui_models.dart';
import 'slide_colour.dart';

/// knownBlocks are the 14 block types this app draws.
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
      return _draw(b, Hydration.empty);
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
      'inline_contextual_banner' => ContextBanner(block: b),
      'quick_action_strip' => _QuickActions(block: b),
      'merchant_header_card' => _MerchantHeader(block: b, data: h),
      'product_grid_section' => _ProductGrid(block: b, data: h),
      _ => const SizedBox.shrink(),
    };
    return w;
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
  late final List<Map<String, dynamic>> _slides = widget.block.list('slides');
  late final String _layout = const <String>{'slider', 'peek', 'cover_flow', 'fade'}.contains(widget.block.str('layout')) ? widget.block.str('layout') : 'slider';
  late final PageController _pc = PageController(
    viewportFraction: switch (_layout) {
      'peek' => 0.88,
      'cover_flow' => 0.66,
      _ => 1.0,
    },
    initialPage: _slides.length > 2 && _layout == 'cover_flow' ? 1 : 0,
  );
  Timer? _timer;
  int _page = 0;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    _timer?.cancel();
    final int ms = widget.block.number('autoplay_ms', 4000).clamp(2000, 10000);
    // Banners turn on every phone, low-end ones too; only the phone's "remove animations" setting stops them.
    if (_slides.length > 1 && !MediaQuery.disableAnimationsOf(context)) {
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
    final double h = switch (_layout) {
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
        BlockHeader(title: widget.block.text('title'), subtitle: widget.block.text('subtitle')),
        ClipRRect(
          borderRadius: clip ?? BorderRadius.zero,
          child: SizedBox(
            height: h,
            child: PageView.builder(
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
        if (_slides.length > 1 && dots != 'none')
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
  late final List<Map<String, dynamic>> _slides = widget.block.list('slides');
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

  @override
  Widget build(BuildContext context) {
    final String title = _t('title'), sub = _t('subtitle'), cta = _t('cta');
    final SduiAction? a = SduiAction.fromJson(slide['action']);
    return Semantics(
      button: a != null,
      label: '${title.isEmpty ? 'Banner' : title}, ${index + 1} of $count',
      child: Pressable(
        onTap: a == null ? null : () => _run(context, a),
        child: ClipRRect(
          borderRadius: BorderRadius.circular(radius),
          child: Stack(
            fit: StackFit.expand,
            children: <Widget>[
              HlMedia(MediaView.fromJson(slide['media']), large: true),
              if (title.isNotEmpty || sub.isNotEmpty)
                DecoratedBox(
                  decoration: BoxDecoration(
                    gradient: LinearGradient(
                      begin: Alignment.centerLeft,
                      end: Alignment.centerRight,
                      colors: <Color>[HlBrand.indigo.withValues(alpha: 0.78), HlBrand.indigo.withValues(alpha: 0)],
                      stops: const <double>[0, 0.75],
                    ),
                  ),
                ),
              if (title.isNotEmpty || sub.isNotEmpty)
                Positioned(
                  left: 16,
                  top: 14,
                  bottom: 14,
                  right: 100,
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    mainAxisAlignment: MainAxisAlignment.center,
                    children: <Widget>[
                      if (title.isNotEmpty)
                        Text(
                          title,
                          maxLines: 2,
                          overflow: TextOverflow.ellipsis,
                          style: const TextStyle(color: Colors.white, fontSize: 20, fontWeight: FontWeight.w900, height: 1.1, letterSpacing: -0.4),
                        ),
                      if (sub.isNotEmpty)
                        Padding(
                          padding: const EdgeInsets.only(top: 4),
                          child: Text(
                            sub,
                            maxLines: 2,
                            overflow: TextOverflow.ellipsis,
                            style: TextStyle(color: Colors.white.withValues(alpha: 0.9), fontSize: 12.5),
                          ),
                        ),
                      if (cta.isNotEmpty) ...<Widget>[
                        const SizedBox(height: 10),
                        Container(
                          padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 6),
                          decoration: BoxDecoration(color: Colors.white, borderRadius: BorderRadius.circular(999)),
                          child: Text(
                            cta,
                            style: const TextStyle(color: HlBrand.indigo, fontWeight: FontWeight.w800, fontSize: 12),
                          ),
                        ),
                      ],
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

  @override
  Widget build(BuildContext context) {
    if (data.categories.isEmpty) {
      return const SizedBox.shrink();
    }
    final int cols = block.number('columns', 4).clamp(3, 5);
    final HlColors c = context.hl.colors;
    final String style = block.str('style');
    final Widget header = BlockHeader(title: block.text('title'), subtitle: block.text('subtitle'), onSeeAll: _seeAll(context, block, data));
    if (style == 'scroll') {
      return Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
        header,
        HorizontalRow(gap: 10, children: <Widget>[for (int i = 0; i < data.categories.length; i++) SizedBox(width: 78, child: _tile(context, c, i, 11))]),
      ]);
    }
    if (style == 'glass') {
      return Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
        header,
        Padding(
          padding: const EdgeInsets.symmetric(horizontal: 12),
          child: LayoutBuilder(
            builder: (BuildContext context, BoxConstraints box) {
              final double w = (box.maxWidth - (cols - 1) * 10) / cols;
              return Wrap(spacing: 10, runSpacing: 10, children: <Widget>[
                for (int i = 0; i < data.categories.length; i++) SizedBox(width: w, child: GlassTile(tile: data.categories[i], onTap: () => _run(context, SduiAction.fromLink(data.categories[i].link)))),
              ]);
            },
          ),
        ),
      ]);
    }
    if (style == 'cards') {
      return Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
        header,
        Padding(
          padding: const EdgeInsets.symmetric(horizontal: 12),
          child: LayoutBuilder(
            builder: (BuildContext context, BoxConstraints box) {
              final double w = (box.maxWidth - 10) / 2;
              return Wrap(spacing: 10, runSpacing: 10, children: <Widget>[
                for (int i = 0; i < data.categories.length; i++) SizedBox(width: w, height: w * 0.62, child: _card(context, c, i)),
              ]);
            },
          ),
        ),
      ]);
    }
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: <Widget>[
        header,
        Padding(
          padding: const EdgeInsets.symmetric(horizontal: 12),
          child: LayoutBuilder(
            builder: (BuildContext context, BoxConstraints box) {
              final double w = (box.maxWidth - (cols - 1) * 8) / cols;
              return Wrap(
                spacing: 8,
                runSpacing: 12,
                children: <Widget>[for (int i = 0; i < data.categories.length; i++) SizedBox(width: w, child: _tile(context, c, i, 11.5))],
              );
            },
          ),
        ),
      ],
    );
  }

  /// _tile is one small tile: a tinted square picture with the name under it.
  Widget _tile(BuildContext context, HlColors c, int i, double font) => Semantics(
    button: true,
    label: data.categories[i].title,
    child: Pressable(
      onTap: () => _run(context, SduiAction.fromLink(data.categories[i].link)),
      child: Column(
        children: <Widget>[
          AspectRatio(
            aspectRatio: 1,
            child: Container(
              decoration: BoxDecoration(color: c.isNight ? c.raised : _tints[i % _tints.length], borderRadius: BorderRadius.circular(18)),
              padding: const EdgeInsets.all(8),
              child: data.categories[i].image == null
                  ? _Initial(name: data.categories[i].title)
                  : HlMedia(data.categories[i].image, fit: BoxFit.contain, background: Colors.transparent),
            ),
          ),
          const SizedBox(height: 6),
          Text(
            data.categories[i].title,
            maxLines: 2,
            textAlign: TextAlign.center,
            overflow: TextOverflow.ellipsis,
            style: TextStyle(color: c.ink, fontSize: font, fontWeight: FontWeight.w600, height: 1.15),
          ),
        ],
      ),
    ),
  );

  /// _card is one big card: the name and deal on a tint, the picture in the corner.
  Widget _card(BuildContext context, HlColors c, int i) {
    final SduiTile t = data.categories[i];
    return Semantics(
      button: true,
      label: t.title,
      child: Pressable(
        onTap: () => _run(context, SduiAction.fromLink(t.link)),
        child: Container(
          clipBehavior: Clip.antiAlias,
          decoration: BoxDecoration(color: c.isNight ? c.raised : _tints[i % _tints.length], borderRadius: BorderRadius.circular(20)),
          child: Stack(children: <Widget>[
            Positioned(right: -6, bottom: -6, width: 96, height: 96,
                child: t.image == null ? _Initial(name: t.title) : HlMedia(t.image, fit: BoxFit.contain, background: Colors.transparent)),
            Padding(
              padding: const EdgeInsets.fromLTRB(12, 12, 70, 8),
              child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                Text(t.title, maxLines: 2, overflow: TextOverflow.ellipsis, style: TextStyle(color: c.ink, fontSize: 14, fontWeight: FontWeight.w800, height: 1.15)),
                if (t.tag.isNotEmpty) ...<Widget>[
                  const SizedBox(height: 4),
                  Text(t.tag, style: const TextStyle(color: Color(0xFF0C831F), fontSize: 11.5, fontWeight: FontWeight.w800)),
                ],
              ]),
            ),
          ]),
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
            gradient: const LinearGradient(colors: <Color>[Color(0xFF6B00BE), Color(0xFFE40068)]),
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
    <Color>[Color(0xFFE40068), Color(0xFF6B00BE)],
    <Color>[Color(0xFF10DCAC), Color(0xFF5125D3)],
    <Color>[Color(0xFFECD82D), Color(0xFFE40068)],
    <Color>[Color(0xFF14B2C1), Color(0xFFDC14CA)],
  ];

  @override
  Widget build(BuildContext context) {
    final List<Map<String, dynamic>> pts = block.list('points');
    if (pts.isEmpty) {
      return const SizedBox.shrink();
    }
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
                  final int cap = asInt(pts[i]['max_price_paise']);
                  final Object? l = pts[i]['label'];
                  final String label = l is String && l.isNotEmpty ? l : (l is Map ? asString(l['en']) : '');
                  final List<Color> g = _grads[i % _grads.length];
                  return Semantics(
                    button: true,
                    label: label.isNotEmpty ? label : 'Under ${rupeesShort(cap)}',
                    child: Pressable(
                      onTap: () => _run(context, SduiAction.fromJson(pts[i]['action'])),
                      child: Container(
                        width: 92,
                        height: 92,
                        decoration: BoxDecoration(
                          gradient: LinearGradient(begin: Alignment.topLeft, end: Alignment.bottomRight, colors: g),
                          borderRadius: BorderRadius.circular(24),
                          boxShadow: <BoxShadow>[BoxShadow(color: g.last.withValues(alpha: 0.3), blurRadius: 10, offset: const Offset(0, 4))],
                        ),
                        child: Column(
                          mainAxisAlignment: MainAxisAlignment.center,
                          children: <Widget>[
                            Text(
                              label.isNotEmpty ? label : 'UNDER',
                              textAlign: TextAlign.center,
                              maxLines: 2,
                              style: const TextStyle(color: Colors.white, fontSize: 10.5, fontWeight: FontWeight.w800, letterSpacing: 1),
                            ),
                            if (label.isEmpty)
                              Text(
                                rupeesShort(cap),
                                style: const TextStyle(color: Colors.white, fontSize: 24, fontWeight: FontWeight.w900, height: 1.05),
                              ),
                          ],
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
    Widget logo(SduiBrand b) => Semantics(
      button: true,
      label: b.name,
      child: Pressable(
        onTap: () => _run(context, SduiAction.fromLink(b.link) ?? SduiAction(type: 'open_search', target: b.name)),
        child: SizedBox(
          width: 84,
          child: Column(
            children: <Widget>[
              Container(
                width: 72,
                height: 72,
                padding: const EdgeInsets.all(10),
                decoration: BoxDecoration(
                  color: Colors.white,
                  shape: BoxShape.circle,
                  border: Border.all(color: HlBrand.lavenderLine),
                  boxShadow: <BoxShadow>[BoxShadow(color: HlBrand.indigo.withValues(alpha: 0.06), blurRadius: 8)],
                ),
                child: ClipOval(
                  child: b.logo == null || (b.logo!.id.isEmpty && b.logo!.url.isEmpty)
                      ? _Initials(name: b.name) // no logo uploaded yet: the brand's initials
                      : HlMedia(b.logo, fit: BoxFit.contain, background: Colors.white),
                ),
              ),
              const SizedBox(height: 6),
              Text(
                b.name,
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: TextStyle(color: c.ink2, fontSize: 11.5, fontWeight: FontWeight.w700),
              ),
            ],
          ),
        ),
      ),
    );
    final List<Widget> items = <Widget>[for (final SduiBrand b in data.brands) logo(b)];
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: <Widget>[
        BlockHeader(title: block.text('title'), subtitle: block.text('subtitle'), onSeeAll: _seeAll(context, block, data)),
        if (block.str('style') == 'marquee') SizedBox(height: 104, child: Marquee(children: items)) else HorizontalRow(padding: const EdgeInsets.symmetric(horizontal: 16), children: items),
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
  const ContextBanner({super.key, required this.block});

  /// block is the banner block.
  final SduiBlock block;

  @override
  Widget build(BuildContext context) {
    final SduiHost? host = SduiHost.maybeOf(context);
    final ScreenTheme theme = host?.theme ?? ScreenTheme.brand;
    final String title = block.text('title'), sub = block.text('subtitle'), mascot = block.str('mascot');
    final MediaView? media = MediaView.fromJson(block.props['media']);
    if (block.str('variant') == 'campaign_header') {
      return CampaignHeader(title: title, subtitle: sub, mascot: mascot, theme: theme, media: media);
    }
    final List<Color> g = theme.gradient.length >= 2 ? theme.gradient : HlBrand.header;
    final Color ink = theme.headerText;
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
                  child: MascotView(pose: mascot, size: 100, motion: MascotMotion.float),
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
                  final Object? l = a['label'];
                  final String label = l is String ? l : (l is Map ? asString(l['en']) : '');
                  final MediaView? icon = MediaView.fromJson(a['media']);
                  final String key = act?.serviceKey.isNotEmpty == true ? act!.serviceKey : (act?.target ?? '');
                  return Semantics(
                    button: true,
                    label: label,
                    child: Pressable(
                      onTap: () => _run(context, act),
                      child: Container(
                        width: 84,
                        padding: const EdgeInsets.symmetric(vertical: 10, horizontal: 6),
                        decoration: BoxDecoration(
                          color: c.surface,
                          borderRadius: BorderRadius.circular(18),
                          border: Border.all(color: c.isNight ? c.raised : HlBrand.lavenderLine),
                        ),
                        child: Column(
                          children: <Widget>[
                            SizedBox(
                              width: 40,
                              height: 40,
                              child: icon != null ? HlMedia(icon, fit: BoxFit.contain, background: Colors.transparent) : FluentColorIcon(FluentColor.forService(key), size: 36),
                            ),
                            const SizedBox(height: 6),
                            Text(
                              label,
                              maxLines: 2,
                              textAlign: TextAlign.center,
                              overflow: TextOverflow.ellipsis,
                              style: TextStyle(color: c.ink, fontSize: 11.5, fontWeight: FontWeight.w700, height: 1.15),
                            ),
                          ],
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
              final int cols = compact ? (box.maxWidth > 560 ? 4 : 3) : block.number('columns', 2).clamp(2, 3);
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
