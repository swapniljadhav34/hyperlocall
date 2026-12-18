// The wallet (refs ANIMATION.mp4, SCROLL AND REVIL.mp4, Loyalty Cards Wallet): HL Coins and other
// cards as a stack; the front card has a slide-to-reveal strip that uncovers its code (a referral
// code or a coupon code) — the code is only drawn after the slide, so it is not shown by accident on
// a shared screen. Coins are reward points, not money (MASTER_PROMPT 8.8); the card says so.

import 'dart:math' as math;

import 'package:flutter/material.dart';
import 'package:fluentui_system_icons/fluentui_system_icons.dart';

import '../core/money.dart';
import '../motion/pressable.dart';
import '../theme/hl_theme.dart';
import 'cards.dart';
import '../i18n/strings.dart';

/// WalletCardData is one card in the wallet.
class WalletCardData {
  /// Creates a card.
  const WalletCardData({required this.title, required this.value, required this.caption, required this.colour, this.icon = FluentIcons.coin_multiple_24_regular, this.code});

  /// title is the card's name ("HL Coins").
  final String title;

  /// value is the big line ("1,240 coins").
  final String value;

  /// caption explains it ("Worth ₹12.40 off platform fees").
  final String caption;

  /// colour is the card's colour.
  final Color colour;

  /// icon is the card's 3D glyph.
  final IconData icon;

  /// code is revealed by sliding (null = nothing to reveal).
  final String? code;
}

/// WalletStack shows cards stacked; tapping the stack brings the next card to the front.
class WalletStack extends StatefulWidget {
  /// Creates the stack.
  const WalletStack({super.key, required this.cards, this.height = 210});

  /// cards are shown front to back.
  final List<WalletCardData> cards;

  /// height is a card's height.
  final double height;

  @override
  State<WalletStack> createState() => _WalletStackState();
}

/// _WalletStackState rotates which card is in front.
class _WalletStackState extends State<WalletStack> {
  /// _front is the index of the front card.
  int _front = 0;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final int n = widget.cards.length;
    if (n == 0) {
      return const SizedBox.shrink();
    }
    return SizedBox(
      height: widget.height + 22.0 * math.min(n - 1, 2),
      child: Stack(children: <Widget>[
        for (int d = math.min(n - 1, 2); d >= 0; d--)
          AnimatedPositioned(
            key: ValueKey<int>((_front + d) % n),
            duration: t.motion.part,
            curve: t.motion.emphasised,
            top: (math.min(n - 1, 2) - d) * 0.0 + d * 22.0,
            left: d * 10.0,
            right: d * 10.0,
            height: widget.height,
            child: AnimatedOpacity(
              duration: t.motion.part,
              opacity: 1 - d * 0.18,
              child: Pressable(
                onTap: n > 1 && d == 0 ? () => setState(() => _front = (_front + 1) % n) : null,
                semanticLabel: n > 1 ? tr('Show next card') : null,
                child: _WalletFace(data: widget.cards[(_front + d) % n], front: d == 0),
              ),
            ),
          ),
      ]),
    );
  }
}

/// _WalletFace draws one wallet card.
class _WalletFace extends StatelessWidget {
  /// Creates a face.
  const _WalletFace({required this.data, required this.front});

  /// data is the card.
  final WalletCardData data;

  /// front is true for the front card (only it shows the reveal strip).
  final bool front;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final Color ink = t.colors.onColour(data.colour);
    return Container(
      padding: EdgeInsets.all(t.space.lg),
      decoration: BoxDecoration(
        gradient: LinearGradient(
          begin: Alignment.topLeft,
          end: Alignment.bottomRight,
          colors: <Color>[data.colour, Color.lerp(data.colour, t.colors.ink, 0.35)!],
        ),
        borderRadius: BorderRadius.circular(t.radius.lg),
        boxShadow: <BoxShadow>[BoxShadow(color: data.colour.withValues(alpha: 0.35), blurRadius: 24, offset: const Offset(0, 12))],
      ),
      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
        Row(children: <Widget>[
          Text(data.title, style: t.type.label.copyWith(color: ink)),
          const Spacer(),
          IconBadge(icon: data.icon, colour: Color.lerp(data.colour, t.colors.accent, 0.5)!, size: 40),
        ]),
        const Spacer(),
        Text(data.value, style: t.type.title.copyWith(color: ink)),
        Text(data.caption, style: t.type.caption.copyWith(color: ink.withValues(alpha: 0.8))),
        if (front && data.code != null) ...<Widget>[SizedBox(height: t.space.sm), RevealStrip(code: data.code!, ink: ink)],
      ]),
    );
  }
}

/// RevealStrip hides a code under a strip that slides away when dragged (or tapped twice).
class RevealStrip extends StatefulWidget {
  /// Creates a strip.
  const RevealStrip({super.key, required this.code, required this.ink});

  /// code is revealed.
  final String code;

  /// ink is the text colour.
  final Color ink;

  @override
  State<RevealStrip> createState() => _RevealStripState();
}

/// _RevealStripState tracks the slide.
class _RevealStripState extends State<RevealStrip> {
  /// _open is 0 (covered) to 1 (shown).
  double _open = 0;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return LayoutBuilder(builder: (BuildContext context, BoxConstraints c) {
      return GestureDetector(
        onHorizontalDragUpdate: (DragUpdateDetails d) => setState(() => _open = (_open + d.delta.dx / c.maxWidth).clamp(0.0, 1.0)),
        onHorizontalDragEnd: (_) => setState(() => _open = _open > 0.5 ? 1 : 0),
        onDoubleTap: () => setState(() => _open = _open > 0.5 ? 0 : 1),
        child: Semantics(
          label: _open > 0.5 ? tr('Code {code}', {'code': widget.code}) : tr('Code hidden. Double tap to reveal.'),
          // A screen reader's "activate" gesture sends one semantic tap, not a literal double-tap,
          // so the reveal must also be reachable through this callback.
          onTap: () => setState(() => _open = _open > 0.5 ? 0 : 1),
          child: Container(
            height: 40,
            decoration: BoxDecoration(color: widget.ink.withValues(alpha: 0.12), borderRadius: BorderRadius.circular(t.radius.pill)),
            clipBehavior: Clip.antiAlias,
            child: Stack(children: <Widget>[
              if (_open > 0.05)
                Center(child: Text(widget.code, style: t.type.label.copyWith(color: widget.ink, letterSpacing: 3, fontFeatures: const <FontFeature>[FontFeature.tabularFigures()]))),
              AnimatedPositioned(
                duration: t.motion.small,
                left: c.maxWidth * _open,
                top: 0,
                bottom: 0,
                width: c.maxWidth,
                child: Container(
                  decoration: BoxDecoration(color: widget.ink.withValues(alpha: 0.9), borderRadius: BorderRadius.circular(t.radius.pill)),
                  padding: EdgeInsets.only(left: t.space.md),
                  alignment: Alignment.centerLeft,
                  child: Row(children: <Widget>[
                    Icon(FluentIcons.chevron_double_right_20_regular, size: 18, color: t.colors.onColour(widget.ink)),
                    SizedBox(width: t.space.xs),
                    Flexible(
                      child: Text(tr('Slide to reveal code'),
                          maxLines: 1, overflow: TextOverflow.ellipsis, style: t.type.caption.copyWith(color: t.colors.onColour(widget.ink), fontWeight: FontWeight.w700)),
                    ),
                  ]),
                ),
              ),
            ]),
          ),
        ),
      );
    });
  }
}

/// coinsCard builds the HL Coins wallet card from the server's balance (coins are worth paise only
/// as a fee coupon; the server decides how much they waive).
WalletCardData coinsCard(BuildContext context, {required int coins, required int worthPaise, String? code}) {
  final HlThemeData t = context.hl;
  return WalletCardData(
    title: tr('HL Coins'),
    value: '${groupIndian(coins)} coins',
    caption: worthPaise > 0 ? tr('Can take up to {amount} off HyperLocall fees', {'amount': formatRupees(worthPaise)}) : tr('Reward points. Not cash, not transferable.'),
    colour: t.colors.surface,
    icon: FluentIcons.coin_multiple_24_regular,
    code: code,
  );
}
