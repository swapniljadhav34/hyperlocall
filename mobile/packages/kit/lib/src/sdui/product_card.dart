// Product cards for Studio rails and grids, and for native screens (category, search, wishlist).
// The default card (zepto_compact) is the quick-commerce arrangement: a square picture tile with
// the discount tag on its corner and the ADD button on its bottom edge (white with the violet line,
// a filled violet − 1 + stepper once added), then price with the struck MRP, the saving, the name
// and the pack size, three to a row. Every card shows the server's legal label (MRP, net quantity,
// veg mark).

import 'package:fluentui_system_icons/fluentui_system_icons.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../api/models.dart';
import '../core/money.dart';
import '../i18n/strings.dart';
import '../mascot/add_to_cart_fx.dart';
import '../motion/pressable.dart';
import '../theme/hl_theme.dart';
import '../widgets/hl_media.dart';
import 'sdui_host.dart';
import 'sdui_models.dart';

/// Brand colours used by the cards (the HyperLocall palette).
abstract final class HlBrand {
  /// lavender is the picture panel (a whisper of the palette's #C9BEFF).
  static const Color lavender = Color(0xFFF0EEFF);

  /// lavenderLine is the card border.
  static const Color lavenderLine = Color(0xFFDCD6FF);

  /// indigo is the deepest brand ink (navy, as in the reference screens).
  static const Color indigo = Color(0xFF1E1B4B);

  /// mascot is the mascot's purple (helmet, collar, shorts), measured from the pose art. White
  /// text on it is 5.2:1 (AA).
  static const Color mascot = Color(0xFF924EBD);

  /// violet is the brand primary: the palette blue, one step deeper so words on white read.
  static const Color violet = Color(0xFF5558F0);

  /// magenta is the flash accent.
  static const Color magenta = Color(0xFFE40068);

  /// mint is the fresh accent.
  static const Color mint = Color(0xFF10DCAC);

  /// saveGreen is the "Save ₹" text (AA on its tint).
  static const Color saveGreen = Color(0xFF0B7A3E);

  /// saveTint is the "Save ₹" chip.
  static const Color saveTint = Color(0xFFE3F6EA);

  /// header is the default header gradient under words: the palette blue, deep enough for white
  /// words (a Studio page may use its hero instead). The light palette shows as [glow].
  static const List<Color> header = <Color>[sky, headerEnd];

  /// sky is the header gradient's start (#4F52E6; white text on it reads at 5.7:1).
  static const Color sky = Color(0xFF4F52E6);

  /// headerEnd is the header gradient's end and the brand ink colour (#5558F0, 5.2:1 with white).
  static const Color headerEnd = Color(0xFF5558F0);

  /// The owner's palette (colorhunt 6367FF-8494FF-C9BEFF-FFDBFD).
  static const Color blue = Color(0xFF6367FF);

  /// periwinkle is the palette's second colour.
  static const Color periwinkle = Color(0xFF8494FF);

  /// lilac is the palette's third colour.
  static const Color lilac = Color(0xFFC9BEFF);

  /// blush is the palette's pink.
  static const Color blush = Color(0xFFFFDBFD);

  /// soft is the palette's 3-layer gradient, for decoration with no words on it (lines, fills,
  /// tiles under dark words).
  static const List<Color> soft = <Color>[blue, periwinkle, lilac];

  /// glow is the light drawn over a header's corner, away from its words.
  static const List<Color> glow = <Color>[periwinkle, lilac, blush];

  /// raised is the soft lift under white cards.
  static const List<BoxShadow> raised = <BoxShadow>[
    BoxShadow(color: Color(0x1A6367FF), blurRadius: 18, offset: Offset(0, 8)),
    BoxShadow(color: Color(0x0D1E1B4B), blurRadius: 3, offset: Offset(0, 1)),
  ];

  /// ctaLift is the glow under a raised Add or Pay button.
  static const List<BoxShadow> ctaLift = <BoxShadow>[
    BoxShadow(color: Color(0x738494FF), blurRadius: 16, offset: Offset(0, 6)),
  ];

  /// flash is the flash-deal band gradient.
  static const List<Color> flash = <Color>[Color(0xFF5558F0), Color(0xFFE40068)];

  /// cta is the locked CTA gradient.
  static const List<Color> cta = <Color>[ctaStart, ctaEnd];
}

/// cardVariants are the card variants this app draws; any other variant skips its block.
const Set<String> cardVariants = <String>{'zepto_compact', 'dmart_value_bulk', 'flipkart_spec', 'fashion_portrait', 'service_package', 'subscription_item'};

/// ProductTile draws [card] as [variant] at [width].
class ProductTile extends StatelessWidget {
  /// Creates a tile.
  const ProductTile({super.key, required this.card, this.variant = 'zepto_compact', this.width = 156, this.flash = false});

  /// card is the product.
  final ProductCard card;

  /// variant is the card style.
  final String variant;

  /// width is the card width.
  final double width;

  /// flash marks a flash-deal card (gradient band and the waving mascot).
  final bool flash;

  @override
  Widget build(BuildContext context) {
    final SduiHost? host = SduiHost.maybeOf(context);
    final int qty = host?.hooks.qtyOf(card) ?? 0;
    return switch (variant) {
      // One card design everywhere (owner's decision): the older value, spec and portrait
      // variants draw as the compact card.
      'subscription_item' => _CompactCard(card: card, width: width, qty: qty, flash: flash, subscribe: true),
      _ => _CompactCard(card: card, width: width, qty: qty, flash: flash || card.dealLeft != null),
    };
  }
}

void _open(BuildContext context, ProductCard card) {
  final SduiHost? host = SduiHost.maybeOf(context);
  if (host == null) {
    return;
  }
  if (host.hooks.openProduct != null) {
    host.hooks.openProduct!(context, card);
  } else {
    host.hooks.onAction(context, SduiAction(type: 'open_product', target: card.productId));
  }
}

int _mrp(ProductCard c) {
  final int m = c.offer.mrpPaise > 0 ? c.offer.mrpPaise : (c.label?.mrpPaise ?? 0);
  return m > 0 ? m : c.offer.pricePaise;
}

int _save(ProductCard c) => (_mrp(c) - c.offer.pricePaise).clamp(0, 1 << 40);

int _offPct(ProductCard c) {
  final int mrp = _mrp(c);
  if (c.offer.discountBp > 0) {
    return (c.offer.discountBp / 100).round();
  }
  return mrp > 0 ? ((mrp - c.offer.pricePaise) * 100 / mrp).round() : 0;
}

String _pack(ProductCard c) => c.unitLabel.isNotEmpty ? c.unitLabel : (c.label?.netQty ?? '');

/// DietMark is the legal veg / non-veg / egg mark (green dot, brown triangle, yellow dot).
class DietMark extends StatelessWidget {
  /// Creates a mark.
  const DietMark(this.type, {super.key, this.size = 14});

  /// type is veg, non_veg, egg or na.
  final String type;

  /// size is the square size.
  final double size;

  @override
  Widget build(BuildContext context) {
    final Color c = switch (type) {
      'veg' => const Color(0xFF1B873F),
      'non_veg' => const Color(0xFF8B3A0F),
      'egg' => const Color(0xFFC79200),
      _ => Colors.transparent,
    };
    if (c == Colors.transparent) {
      return const SizedBox.shrink();
    }
    return Semantics(
      label: switch (type) { 'veg' => 'Vegetarian', 'non_veg' => 'Non-vegetarian', _ => 'Contains egg' },
      child: Container(
        width: size,
        height: size,
        padding: EdgeInsets.all(size * 0.18),
        decoration: BoxDecoration(color: Colors.white, border: Border.all(color: c, width: 1.4), borderRadius: BorderRadius.circular(2)),
        child: type == 'non_veg'
            ? CustomPaint(painter: _Triangle(c))
            : DecoratedBox(decoration: BoxDecoration(color: c, shape: BoxShape.circle)),
      ),
    );
  }
}

class _Triangle extends CustomPainter {
  _Triangle(this.c);
  final Color c;
  @override
  void paint(Canvas canvas, Size s) => canvas.drawPath(Path()..moveTo(s.width / 2, 0)..lineTo(s.width, s.height)..lineTo(0, s.height)..close(), Paint()..color = c);
  @override
  bool shouldRepaint(_Triangle o) => o.c != c;
}

/// OffPill is the "20% OFF" pill.
class OffPill extends StatelessWidget {
  /// Creates a pill.
  const OffPill(this.pct, {super.key, this.small = false});

  /// pct is the whole percentage.
  final int pct;

  /// small is the narrow-card size.
  final bool small;

  @override
  Widget build(BuildContext context) => Container(
        padding: EdgeInsets.symmetric(horizontal: small ? 6 : 8, vertical: small ? 2 : 3),
        decoration: BoxDecoration(gradient: const LinearGradient(colors: HlBrand.cta), borderRadius: BorderRadius.circular(999)),
        child: Text(tr('{pct}% OFF', {'pct': pct}), style: TextStyle(color: onCta, fontSize: small ? 9.5 : 11, fontWeight: FontWeight.w800, letterSpacing: 0.2)),
      );
}

/// HeartButton is the wishlist heart in a white circle.
class HeartButton extends StatelessWidget {
  /// Creates a heart for [card].
  const HeartButton({super.key, required this.card, this.size = 30});

  /// card is the product.
  final ProductCard card;

  /// size is the circle size.
  final double size;

  @override
  Widget build(BuildContext context) {
    final SduiHooks? h = SduiHost.maybeOf(context)?.hooks;
    if (h?.isWished == null || h?.toggleWish == null) {
      return const SizedBox.shrink();
    }
    final bool on = h!.isWished!(card.productId);
    return Semantics(
      button: true,
      toggled: on,
      label: on ? 'Remove ${card.name} from wishlist' : 'Save ${card.name} to wishlist',
      child: Pressable(
        onTap: () {
          HapticFeedback.selectionClick();
          h.toggleWish!(card);
        },
        child: Container(
          width: size,
          height: size,
          decoration: BoxDecoration(color: Colors.white, shape: BoxShape.circle, boxShadow: <BoxShadow>[BoxShadow(color: HlBrand.indigo.withValues(alpha: 0.12), blurRadius: 6, offset: const Offset(0, 2))]),
          child: AnimatedSwitcher(
            duration: const Duration(milliseconds: 220),
            transitionBuilder: (Widget c, Animation<double> a) => ScaleTransition(scale: a, child: c),
            child: Icon(on ? FluentIcons.heart_24_filled : FluentIcons.heart_24_regular, key: ValueKey<bool>(on), size: size * 0.55, color: on ? HlBrand.magenta : HlBrand.violet),
          ),
        ),
      ),
    );
  }
}

/// CtaStepper is the violet ADD + button that becomes − n + once added.
class CtaStepper extends StatelessWidget {
  /// Creates the control for [card] with [qty] in the basket.
  const CtaStepper({super.key, required this.card, required this.qty, this.height = 34, this.minWidth = 76, this.label = '', this.outlined = false});

  /// card is the product.
  final ProductCard card;

  /// qty is how many are in the basket.
  final int qty;

  /// height is the control height.
  final double height;

  /// minWidth is the narrowest it gets.
  final double minWidth;

  /// label is the button word.
  final String label;

  /// outlined draws ADD as a white button with the violet line and word (product cards); once added
  /// it becomes the filled violet stepper like everywhere else.
  final bool outlined;

  @override
  Widget build(BuildContext context) {
    final SduiHooks? h = SduiHost.maybeOf(context)?.hooks;
    final int max = card.offer.maxPerOrder > 0 ? card.offer.maxPerOrder : 20;
    if (!card.offer.inStock) {
      return Container(
        height: height,
        constraints: BoxConstraints(minWidth: minWidth),
        alignment: Alignment.center,
        padding: const EdgeInsets.symmetric(horizontal: 10),
        decoration: BoxDecoration(color: context.hl.colors.recess, borderRadius: BorderRadius.circular(12)),
        child: Text(tr('Sold out'), style: TextStyle(color: context.hl.colors.muted, fontSize: 12, fontWeight: FontWeight.w700)),
      );
    }
    void set(BuildContext c, int q) => h?.setQty(c, card, q.clamp(0, max));
    return AnimatedSwitcher(
      duration: const Duration(milliseconds: 220),
      switchInCurve: Curves.easeOutBack,
      transitionBuilder: (Widget c, Animation<double> a) => ScaleTransition(scale: a, child: c),
      child: qty <= 0
          ? Builder(
              key: const ValueKey<String>('add'),
              builder: (BuildContext bc) => Semantics(
                button: true,
                label: tr('Add {name}', {'name': card.name}),
                child: Pressable(
                  onTap: () {
                    AddToCartFx.playFrom(bc, image: HlMedia.provider(card.image));
                    set(bc, 1);
                  },
                  child: Container(
                    height: height,
                    constraints: BoxConstraints(minWidth: minWidth),
                    padding: const EdgeInsets.symmetric(horizontal: 12),
                    alignment: Alignment.center,
                    decoration: outlined
                        ? BoxDecoration(
                            color: Colors.white,
                            borderRadius: BorderRadius.circular(8),
                            border: Border.all(color: ctaEnd, width: 1.3),
                            boxShadow: <BoxShadow>[BoxShadow(color: HlBrand.indigo.withValues(alpha: 0.10), blurRadius: 6, offset: const Offset(0, 2))],
                          )
                        : BoxDecoration(
                            gradient: const LinearGradient(colors: HlBrand.cta),
                            borderRadius: BorderRadius.circular(12),
                            boxShadow: <BoxShadow>[BoxShadow(color: ctaGlow.withValues(alpha: 0.55), blurRadius: 10, offset: const Offset(0, 4))],
                          ),
                    child: outlined
                        ? Text(label.isEmpty ? tr('ADD') : label, style: const TextStyle(color: ctaEnd, fontWeight: FontWeight.w900, fontSize: 13, letterSpacing: 0.5))
                        : Row(mainAxisSize: MainAxisSize.min, children: <Widget>[
                            Text(label.isEmpty ? tr('ADD') : label, style: const TextStyle(color: onCta, fontWeight: FontWeight.w800, fontSize: 13, letterSpacing: 0.4)),
                            const SizedBox(width: 4),
                            const Icon(FluentIcons.add_24_filled, color: onCta, size: 14),
                          ]),
                  ),
                ),
              ),
            )
          : Container(
              key: const ValueKey<String>('stepper'),
              height: height,
              constraints: BoxConstraints(minWidth: minWidth),
              decoration: BoxDecoration(
                gradient: const LinearGradient(colors: HlBrand.cta),
                borderRadius: BorderRadius.circular(outlined ? 8 : 12),
                boxShadow: <BoxShadow>[BoxShadow(color: ctaGlow.withValues(alpha: 0.55), blurRadius: 10, offset: const Offset(0, 4))],
              ),
              child: Row(mainAxisSize: MainAxisSize.min, mainAxisAlignment: MainAxisAlignment.spaceBetween, children: <Widget>[
                _StepBtn(icon: FluentIcons.subtract_24_regular, label: tr('Remove one {name}', {'name': card.name}), onTap: (BuildContext c) => set(c, qty - 1), height: height),
                AnimatedSwitcher(
                  duration: const Duration(milliseconds: 180),
                  transitionBuilder: (Widget c, Animation<double> a) => SlideTransition(position: Tween<Offset>(begin: const Offset(0, 0.6), end: Offset.zero).animate(a), child: FadeTransition(opacity: a, child: c)),
                  child: Text('$qty', key: ValueKey<int>(qty), style: const TextStyle(color: onCta, fontWeight: FontWeight.w800, fontSize: 14)),
                ),
                _StepBtn(
                  icon: FluentIcons.add_24_filled,
                  label: tr('Add one more {name}', {'name': card.name}),
                  onTap: qty >= max
                      ? null
                      : (BuildContext c) {
                          AddToCartFx.playFrom(c, image: HlMedia.provider(card.image));
                          set(c, qty + 1);
                        },
                  height: height,
                ),
              ]),
            ),
    );
  }
}

class _StepBtn extends StatelessWidget {
  const _StepBtn({required this.icon, required this.label, required this.onTap, required this.height});
  final IconData icon;
  final String label;
  final void Function(BuildContext)? onTap;
  final double height;

  @override
  Widget build(BuildContext context) => Semantics(
        button: true,
        enabled: onTap != null,
        label: label,
        child: InkResponse(
          onTap: onTap == null ? null : () => onTap!(context),
          radius: height * 0.6,
          child: SizedBox(width: height, height: height, child: Icon(icon, color: onTap == null ? onCta.withValues(alpha: 0.45) : onCta, size: 16)),
        ),
      );
}

/// _CompactCard is the default card (zepto_compact / subscription_item), in the quick-commerce
/// arrangement: a square picture tile with the discount tag on its top-left corner and the ADD
/// button sitting on its bottom-right edge, then the price with the struck MRP, the saving in
/// green, the name (two lines) and the pack size, on a raised white card with a lavender border.
/// Flash deals swap the discount tag for a flash tag.
class _CompactCard extends StatelessWidget {
  const _CompactCard({required this.card, required this.width, required this.qty, this.flash = false, this.subscribe = false});
  final ProductCard card;
  final double width;
  final int qty;
  final bool flash;
  final bool subscribe;

  @override
  Widget build(BuildContext context) {
    final HlColors c = context.hl.colors;
    final int pct = _offPct(card);
    final int save = _save(card);
    final int mrp = _mrp(card);
    final String eta = SduiHost.maybeOf(context)?.hooks.eta ?? '';
    final String veg = card.label?.vegType ?? card.diet;
    final double addW = (width * 0.56).clamp(58, 84);
    return Semantics(
      container: true,
      label: card.name,
      child: Pressable(
        onTap: () => _open(context, card),
        child: Container(
          width: width,
          padding: const EdgeInsets.all(6),
          decoration: BoxDecoration(
            color: c.isNight ? c.raised : Colors.white,
            borderRadius: BorderRadius.circular(16),
            border: Border.all(color: c.isNight ? c.hairline : HlBrand.lavenderLine),
            boxShadow: c.isNight ? null : HlBrand.raised,
          ),
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, mainAxisSize: MainAxisSize.min, children: <Widget>[
            Stack(clipBehavior: Clip.none, children: <Widget>[
              AspectRatio(
                aspectRatio: 1,
                child: Container(
                  decoration: BoxDecoration(
                    color: c.isNight ? c.raised : HlBrand.lavender,
                    borderRadius: BorderRadius.circular(12),
                    border: Border.all(color: qty > 0 ? ctaEnd.withValues(alpha: 0.55) : (c.isNight ? c.raised : const Color(0xFFECE9F4))),
                  ),
                  padding: const EdgeInsets.fromLTRB(8, 12, 8, 14),
                  child: Opacity(opacity: card.offer.inStock ? 1 : 0.4, child: CardImages(card: card)),
                ),
              ),
              if (flash)
                Positioned(left: 0, top: 0, child: _CornerTag(text: card.promoTitle.isNotEmpty ? card.promoTitle.toUpperCase() : tr('FLASH DEAL'), colors: HlBrand.flash))
              else if (pct >= 1)
                Positioned(left: 0, top: 0, child: _CornerTag(text: tr('{pct}% OFF', {'pct': pct}), colors: HlBrand.cta)),
              if (veg == 'veg' || veg == 'non_veg' || veg == 'egg') Positioned(right: 6, top: 6, child: DietMark(veg, size: 12)),
              if (!card.offer.inStock)
                Positioned(
                  left: 0,
                  right: 0,
                  top: width * 0.42,
                  child: Center(
                    child: Container(
                      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
                      decoration: BoxDecoration(color: c.ink.withValues(alpha: 0.75), borderRadius: BorderRadius.circular(6)),
                      child: Text(tr('Sold out'), style: TextStyle(color: c.canvas, fontSize: 10.5, fontWeight: FontWeight.w800)),
                    ),
                  ),
                ),
              if (card.offer.inStock) Positioned(right: 4, bottom: -14, child: CtaStepper(card: card, qty: qty, height: 30, minWidth: addW, outlined: true)),
            ]),
            const SizedBox(height: 18),
            Wrap(crossAxisAlignment: WrapCrossAlignment.end, spacing: 4, children: <Widget>[
              Text(formatRupees(card.offer.pricePaise), style: TextStyle(color: c.ink, fontSize: 14, fontWeight: FontWeight.w800, height: 1.15)),
              if (mrp > card.offer.pricePaise)
                Text(formatRupees(mrp),
                    semanticsLabel: 'MRP ${formatRupees(mrp)}',
                    style: TextStyle(color: c.muted, fontSize: 11, decoration: TextDecoration.lineThrough, height: 1.3)),
            ]),
            if (save > 0)
              Text(tr('{amount} OFF', {'amount': formatRupees(save)}), style: const TextStyle(color: HlBrand.saveGreen, fontSize: 11, fontWeight: FontWeight.w800, height: 1.4)),
            const SizedBox(height: 3),
            Text(card.name, maxLines: 2, overflow: TextOverflow.ellipsis, style: TextStyle(color: c.ink, fontSize: 12.5, fontWeight: FontWeight.w600, height: 1.25)),
            if (_pack(card).isNotEmpty)
              Padding(
                padding: const EdgeInsets.only(top: 2),
                child: Text(_pack(card), maxLines: 1, overflow: TextOverflow.ellipsis, style: TextStyle(color: c.muted, fontSize: 11)),
              ),
            if (subscribe)
              Padding(
                padding: const EdgeInsets.only(top: 2),
                child: Text(tr('Subscribe & save'), style: TextStyle(color: c.link, fontSize: 11, fontWeight: FontWeight.w700)),
              ),
            if (eta.isNotEmpty)
              Padding(
                padding: const EdgeInsets.only(top: 3),
                child: Row(mainAxisSize: MainAxisSize.min, children: <Widget>[
                  Icon(FluentIcons.timer_24_regular, size: 11, color: c.muted),
                  const SizedBox(width: 2),
                  Flexible(child: Text(eta, maxLines: 1, overflow: TextOverflow.ellipsis, style: TextStyle(color: c.muted, fontSize: 10.5, fontWeight: FontWeight.w700))),
                ]),
              ),
          ]),
        ),
      ),
    );
  }
}

/// _CornerTag is the tag on a picture's top-left corner (discount or flash).
class _CornerTag extends StatelessWidget {
  const _CornerTag({required this.text, required this.colors});
  final String text;
  final List<Color> colors;

  @override
  Widget build(BuildContext context) => Container(
        constraints: const BoxConstraints(maxWidth: 96),
        padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 3),
        decoration: BoxDecoration(
          gradient: LinearGradient(colors: colors),
          borderRadius: const BorderRadius.only(topLeft: Radius.circular(12), bottomRight: Radius.circular(10)),
        ),
        child: Text(text, maxLines: 1, overflow: TextOverflow.ellipsis, style: const TextStyle(color: onCta, fontSize: 9.5, fontWeight: FontWeight.w900, letterSpacing: 0.2)),
      );
}

/// ServicePackageCard is a home-service package (service_package): picture, name, time, price, Book.
class ServicePackageCard extends StatelessWidget {
  /// Creates a card.
  const ServicePackageCard({super.key, required this.service, this.width = 220});

  /// service is the package.
  final SduiService service;

  /// width is the card width.
  final double width;

  @override
  Widget build(BuildContext context) {
    final HlColors c = context.hl.colors;
    final SduiHost? host = SduiHost.maybeOf(context);
    void open() {
      final SduiAction? a = SduiAction.fromLink(service.action);
      if (a != null) {
        host?.hooks.onAction(context, a);
      }
    }

    return Semantics(
      container: true,
      label: service.name,
      child: Pressable(
        onTap: open,
        child: Container(
          width: width,
          decoration: BoxDecoration(color: c.surface, borderRadius: BorderRadius.circular(18), border: Border.all(color: c.isNight ? c.raised : HlBrand.lavenderLine)),
          clipBehavior: Clip.antiAlias,
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, mainAxisSize: MainAxisSize.min, children: <Widget>[
            AspectRatio(aspectRatio: 16 / 9, child: HlMedia(service.image, large: true)),
            Padding(
              padding: const EdgeInsets.all(10),
              child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                Text(service.name, maxLines: 2, overflow: TextOverflow.ellipsis, style: TextStyle(color: c.ink, fontSize: 14, fontWeight: FontWeight.w700)),
                const SizedBox(height: 4),
                Row(children: <Widget>[
                  if (service.durationMin > 0) ...<Widget>[
                    Icon(FluentIcons.clock_24_regular, size: 13, color: c.muted),
                    const SizedBox(width: 3),
                    Text(tr('{n} min', {'n': service.durationMin}), style: TextStyle(color: c.muted, fontSize: 12)),
                    const SizedBox(width: 8),
                  ],
                  if (service.warranty.isNotEmpty) Flexible(child: Text(service.warranty, maxLines: 1, overflow: TextOverflow.ellipsis, style: TextStyle(color: c.success, fontSize: 12, fontWeight: FontWeight.w600))),
                ]),
                const SizedBox(height: 8),
                Row(children: <Widget>[
                  Expanded(child: Text(service.pricePaise > 0 ? formatRupees(service.pricePaise) : '', style: TextStyle(color: c.ink, fontSize: 16, fontWeight: FontWeight.w800))),
                  Pressable(
                    onTap: open,
                    child: Container(
                      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 7),
                      decoration: BoxDecoration(gradient: const LinearGradient(colors: HlBrand.cta), borderRadius: BorderRadius.circular(12)),
                      child: Text(tr('Book'), style: TextStyle(color: onCta, fontWeight: FontWeight.w800, fontSize: 13)),
                    ),
                  ),
                ]),
              ]),
            ),
          ]),
        ),
      ),
    );
  }
}

/// CardImages is a card's photo: with more than one, a swipeable strip with small dots under it.
class CardImages extends StatefulWidget {
  /// Creates the strip.
  const CardImages({super.key, required this.card});

  /// card is the product.
  final ProductCard card;

  @override
  State<CardImages> createState() => _CardImagesState();
}

class _CardImagesState extends State<CardImages> {
  int _at = 0;

  @override
  Widget build(BuildContext context) {
    final List<MediaView> all = widget.card.images;
    if (all.length < 2) {
      return HlMedia(widget.card.image, fit: BoxFit.contain, background: Colors.transparent);
    }
    return Stack(children: <Widget>[
      Positioned.fill(
        bottom: 8,
        child: PageView.builder(
          itemCount: all.length,
          onPageChanged: (int i) => setState(() => _at = i),
          itemBuilder: (BuildContext context, int i) => HlMedia(all[i], fit: BoxFit.contain, background: Colors.transparent),
        ),
      ),
      Positioned(
        left: 0,
        right: 0,
        bottom: 0,
        child: ExcludeSemantics(
          child: Row(mainAxisAlignment: MainAxisAlignment.center, children: <Widget>[
            for (int i = 0; i < all.length; i++)
              AnimatedContainer(
                duration: const Duration(milliseconds: 200),
                width: i == _at ? 10 : 4,
                height: 4,
                margin: const EdgeInsets.symmetric(horizontal: 1.5),
                decoration: BoxDecoration(color: i == _at ? ctaEnd : const Color(0xFFC9C3DD), borderRadius: BorderRadius.circular(2)),
              ),
          ]),
        ),
      ),
    ]);
  }
}
