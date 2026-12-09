// The card deck (CARD VIEW.mp4 + Loyalty Cards Wallet): live things (active orders, payment due,
// upcoming bookings) sit as a compact stack of glass cards; a tap fans them open; tapping a fanned
// card morphs it (Hero) into its full screen. Also the scroll fan (SCORL EFFECT): three cards that
// spread as the list scrolls — driven by scroll position only, never a timer.

import 'dart:math' as math;
import 'dart:ui' as ui;

import 'package:flutter/material.dart';

import '../motion/pressable.dart';
import '../theme/hl_theme.dart';
import '../i18n/strings.dart';

/// DeckCard is one card of the deck.
class DeckCard {
  /// Creates a card.
  const DeckCard({required this.id, required this.builder, required this.onOpen, required this.label});

  /// id is unique; it is also the Hero tag (`deck-<id>`) for the morph into the full screen.
  final String id;

  /// builder draws the card's face (it fills the card).
  final WidgetBuilder builder;

  /// onOpen opens the card's full screen.
  final VoidCallback onOpen;

  /// label is read by screen readers.
  final String label;
}

/// CardDeck shows cards stacked; a tap fans them out; a tap on a fanned card opens it.
class CardDeck extends StatefulWidget {
  /// Creates a deck.
  const CardDeck({super.key, required this.cards, this.cardHeight = 150});

  /// cards are shown front to back.
  final List<DeckCard> cards;

  /// cardHeight is each card's height.
  final double cardHeight;

  @override
  State<CardDeck> createState() => _CardDeckState();
}

/// _CardDeckState animates stacked ↔ fanned.
class _CardDeckState extends State<CardDeck> with SingleTickerProviderStateMixin {
  /// _fan runs from 0 (stacked) to 1 (fanned).
  late final AnimationController _fan = AnimationController(vsync: this, duration: const Duration(milliseconds: 480));

  @override
  void dispose() {
    _fan.dispose();
    super.dispose();
  }

  /// _toggle opens or closes the fan.
  void _toggle() {
    hlHaptic(context);
    _fan.duration = context.hl.motion.part * 1.4;
    if (_fan.value > 0.5) {
      _fan.reverse();
    } else {
      _fan.forward();
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final int n = widget.cards.length;
    if (n == 0) {
      return const SizedBox.shrink();
    }
    // peek is how much of each card shows behind the front one when stacked.
    const double peek = 12;
    // gap is the space between cards when fanned.
    final double gap = t.space.md;
    return AnimatedBuilder(
      animation: _fan,
      builder: (BuildContext context, _) {
        final double v = t.motion.reduced ? (_fan.value > 0.5 ? 1 : 0) : Curves.easeInOutCubic.transform(_fan.value);
        final double stackedH = widget.cardHeight + peek * math.min(n - 1, 2);
        final double fannedH = n * widget.cardHeight + (n - 1) * gap;
        return SizedBox(
          height: ui.lerpDouble(stackedH, fannedH, v),
          child: Stack(clipBehavior: Clip.none, children: <Widget>[
            for (int i = n - 1; i >= 0; i--) _card(context, t, i, v, peek, gap),
          ]),
        );
      },
    );
  }

  /// _card places card [i] between its stacked and fanned positions.
  Widget _card(BuildContext context, HlThemeData t, int i, double v, double peek, double gap) {
    final DeckCard card = widget.cards[i];
    // depth is how far back the card sits in the stack (0 = front), capped at 2 visible.
    final double depth = math.min(i, 2).toDouble();
    final double stackedTop = depth * peek;
    final double fannedTop = i * (widget.cardHeight + gap);
    final double top = ui.lerpDouble(stackedTop, fannedTop, v)!;
    final double scale = ui.lerpDouble(1 - depth * 0.05, 1, v)!;
    final double tilt = (1 - v) * 0 + math.sin(v * math.pi) * (i.isEven ? -0.025 : 0.025);
    final double opacity = i > 2 ? v : 1;
    return Positioned(
      top: top,
      left: 0,
      right: 0,
      height: widget.cardHeight,
      child: Opacity(
        opacity: opacity.clamp(0.0, 1.0),
        child: Transform.rotate(
          angle: t.motion.reduced ? 0 : tilt,
          child: Transform.scale(
            scale: scale,
            alignment: Alignment.topCenter,
            child: Pressable(
              onTap: v > 0.5 || widget.cards.length == 1 ? card.onOpen : _toggle,
              semanticLabel: v > 0.5 || widget.cards.length == 1 ? tr('Open {label}', {'label': card.label}) : tr('Show {count} live cards', {'count': widget.cards.length}),
              child: Hero(
                tag: 'deck-${card.id}',
                child: GlassCard(child: Builder(builder: card.builder)),
              ),
            ),
          ),
        ),
      ),
    );
  }
}

/// GlassCard is a frosted card: real blur on high-tier phones, a translucent solid colour elsewhere.
class GlassCard extends StatelessWidget {
  /// Creates a glass card.
  const GlassCard({super.key, required this.child, this.dark = true, this.padding});

  /// child is the face.
  final Widget child;

  /// dark uses the charcoal glass (default), else the light glass.
  final bool dark;

  /// padding inside.
  final EdgeInsets? padding;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final Color base = dark ? t.colors.studio : t.colors.raised;
    final Widget body = Container(
      padding: padding ?? EdgeInsets.all(t.space.lg),
      decoration: BoxDecoration(
        gradient: LinearGradient(
          begin: Alignment.topLeft,
          end: Alignment.bottomRight,
          colors: <Color>[base.withValues(alpha: t.glassBlur ? 0.82 : 0.97), Color.lerp(base, t.colors.accent, 0.18)!.withValues(alpha: t.glassBlur ? 0.78 : 0.97)],
        ),
        borderRadius: BorderRadius.circular(t.radius.lg),
        border: Border.all(color: (dark ? t.colors.onStudio : t.colors.ink).withValues(alpha: 0.1)),
        boxShadow: t.softShadow,
      ),
      child: DefaultTextStyle.merge(style: TextStyle(color: dark ? t.colors.onStudio : t.colors.ink), child: child),
    );
    return Material(
      type: MaterialType.transparency,
      child: ClipRRect(
        borderRadius: BorderRadius.circular(t.radius.lg),
        child: t.glassBlur ? BackdropFilter(filter: ui.ImageFilter.blur(sigmaX: 16, sigmaY: 16), child: body) : body,
      ),
    );
  }
}

/// ScrollFan spreads three cards as the page scrolls (SCORL EFFECT): stacked while the fan is
/// below the screen's middle, fully spread when it reaches the upper third. Off in reduce motion
/// and on low-tier phones (shown spread).
class ScrollFan extends StatefulWidget {
  /// Creates a fan of up to three [children].
  const ScrollFan({super.key, required this.children, this.height = 200});

  /// children are the cards (up to three are fanned).
  final List<Widget> children;

  /// height is the fan's height.
  final double height;

  @override
  State<ScrollFan> createState() => _ScrollFanState();
}

/// _ScrollFanState follows the scroll position.
class _ScrollFanState extends State<ScrollFan> {
  /// _position is the nearest scroll position.
  ScrollPosition? _position;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final ScrollPosition? next = Scrollable.maybeOf(context)?.position;
    if (next != _position) {
      _position?.removeListener(_redraw);
      _position = next;
      _position?.addListener(_redraw);
    }
    WidgetsBinding.instance.addPostFrameCallback((_) => _redraw());
  }

  /// _redraw rebuilds on scroll.
  void _redraw() {
    if (mounted) {
      setState(() {});
    }
  }

  @override
  void dispose() {
    _position?.removeListener(_redraw);
    super.dispose();
  }

  /// _spread is 0 (stacked) to 1 (spread) from the fan's place on screen.
  double _spread() {
    final RenderObject? box = context.findRenderObject();
    if (box is! RenderBox || !box.hasSize || !box.attached) {
      return 0;
    }
    final double screen = MediaQuery.sizeOf(context).height;
    final double centre = box.localToGlobal(Offset(0, box.size.height / 2)).dy;
    return ((screen * 0.85 - centre) / (screen * 0.45)).clamp(0.0, 1.0);
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final List<Widget> cards = widget.children.take(3).toList();
    final double s = t.liveMotion ? Curves.easeOutCubic.transform(_spread()) : 1;
    return SizedBox(
      height: widget.height,
      child: LayoutBuilder(builder: (BuildContext context, BoxConstraints c) {
        final double w = c.maxWidth * 0.56;
        return Stack(alignment: Alignment.center, children: <Widget>[
          for (int i = 0; i < cards.length; i++)
            Transform.translate(
              offset: Offset((i - (cards.length - 1) / 2) * (c.maxWidth - w) / 2 * s, (i == 1 ? -10 : 6) * s),
              child: Transform.rotate(
                angle: (i - (cards.length - 1) / 2) * 0.14 * s,
                child: SizedBox(width: w, height: widget.height * 0.9, child: cards[i]),
              ),
            ),
        ]);
      }),
    );
  }
}
