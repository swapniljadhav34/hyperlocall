// Shared customer pieces: each service's symbol, a picture loaded by media id, and the product card
// templates chosen by the category's layout (MILESTONE2_DESIGN 4.3):
//   aisle    — dense white grocery cards (Design2 / TABS), pack size, real "Only X left", ADD → stepper;
//   pedestal — dark studio card with the product on a plinth (electronics), open-box grade badge;
//   rows     — shoe stage: angled photo on a soft colour field (footwear);
//   frosted  — tall editorial photo card with a frosted price strip (home, clothes, stationery, printing).

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:hl_kit/hl_kit.dart';

import '../state.dart';

/// serviceIcon is the symbol for a service key.
IconData serviceIcon(String key) => switch (key) {
  'all' => Icons.apps_rounded,
  'essentials' => Icons.local_grocery_store_rounded,
  'electronics' => Icons.devices_other_rounded,
  'fashion' => Icons.checkroom_rounded,
  'home' => Icons.chair_rounded,
  'stationery_toys' => Icons.toys_rounded,
  'parcel' => Icons.local_shipping_rounded,
  'printing' => Icons.print_rounded,
  'garden_farm' => Icons.yard_rounded,
  'grooming' => Icons.content_cut_rounded,
  'repairs' => Icons.home_repair_service_rounded,
  'transport' => Icons.airport_shuttle_rounded,
  'pet_care' => Icons.pets_rounded,
  'scrap' => Icons.recycling_rounded,
  'legal_docs' => Icons.gavel_rounded,
  'healthcare' => Icons.medication_rounded,
  'community' => Icons.diversity_3_rounded,
  'food' => Icons.restaurant_rounded,
  _ => Icons.storefront_rounded,
};

/// serviceColour is the service's colour from the theme, then the admin's tab colour.
Color serviceColour(BuildContext context, ServiceTab? tab, [String? key]) => context.hl.colors.tab(tab?.key ?? key ?? '', tab?.accentColor ?? '');

/// MediaById shows the picture of a media id (looked up once and cached). When the server already
/// described the picture inline ([media], as on product cards), no lookup is made.
class MediaById extends ConsumerWidget {
  /// Creates the picture.
  const MediaById({super.key, required this.id, this.media, this.width, this.height, this.fit = BoxFit.cover, this.icon = Icons.image_outlined});

  /// id is the media id (null shows the calm fallback).
  final String? id;

  /// media is the picture as the server described it inline, if it did.
  final MediaView? media;

  /// width of the box.
  final double? width;

  /// height of the box.
  final double? height;

  /// fit of the picture.
  final BoxFit fit;

  /// icon is the fallback symbol.
  final IconData icon;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    if (media != null) {
      return HlImage(media: media, width: width, height: height, fit: fit, fallbackIcon: icon);
    }
    if (id == null || id!.isEmpty) {
      return HlImage(width: width, height: height, fallbackIcon: icon);
    }
    return FutureBuilder<MediaView?>(
      future: ref.read(mediaCacheProvider).view(id!),
      builder: (BuildContext c, AsyncSnapshot<MediaView?> s) => HlImage(media: s.data, width: width, height: height, fit: fit, fallbackIcon: icon),
    );
  }
}

/// ProductTile draws a product card in its category's layout, with ADD → stepper wired to the basket.
class ProductTile extends ConsumerWidget {
  /// Creates a tile.
  const ProductTile({super.key, required this.card, required this.layout, required this.onOpen, this.index = 0});

  /// card is the product with its best offer.
  final ProductCard card;

  /// layout is aisle, pedestal, rows or frosted.
  final String layout;

  /// onOpen opens the product page.
  final VoidCallback onOpen;

  /// index varies the shoe-stage colour field.
  final int index;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final int qty = ref.watch(
      basketProvider.select((List<BasketLine> b) {
        for (final BasketLine l in b) {
          if (l.offerId == card.offer.offerId) {
            return l.qty;
          }
        }
        return 0;
      }),
    );
    // change puts the new quantity in the basket.
    void change(int n) => ref.read(basketProvider.notifier).set(BasketLine.fromCard(card, n));
    return ScrollReveal(
      child: switch (layout) {
        'pedestal' => _Pedestal(card: card, qty: qty, onChange: change, onOpen: onOpen),
        'rows' => _ShoeStage(card: card, qty: qty, onChange: change, onOpen: onOpen, index: index),
        'frosted' => _Frosted(card: card, qty: qty, onChange: change, onOpen: onOpen),
        _ => _Aisle(card: card, qty: qty, onChange: change, onOpen: onOpen),
      },
    );
  }
}

/// tileAspect is the card's width ÷ height per layout (grids use it).
double tileAspect(String layout) => switch (layout) {
  'pedestal' => 0.62,
  'rows' => 0.66,
  'frosted' => 0.58,
  _ => 0.64,
};

/// _PriceLine shows the price, the MRP struck through and the real discount.
class _PriceLine extends StatelessWidget {
  /// Creates the line.
  const _PriceLine({required this.offer, this.onDark = false});

  /// offer is the priced offer.
  final Offer offer;

  /// onDark draws it on a studio card.
  final bool onDark;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final Color ink = onDark ? t.colors.onStudio : t.colors.ink;
    return Wrap(
      crossAxisAlignment: WrapCrossAlignment.end,
      spacing: 6,
      children: <Widget>[
        Text(formatRupees(offer.pricePaise), style: t.type.price.copyWith(color: ink)),
        if (offer.mrpPaise > offer.pricePaise)
          Text(
            formatRupees(offer.mrpPaise),
            style: t.type.caption.copyWith(decoration: TextDecoration.lineThrough, color: onDark ? t.colors.onStudio.withValues(alpha: 0.6) : t.colors.muted),
          ),
      ],
    );
  }
}

/// _StockNote is the real low-stock note ("Only 3 left") or nothing.
class _StockNote extends StatelessWidget {
  /// Creates the note.
  const _StockNote({required this.offer});

  /// offer carries the real count.
  final Offer offer;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    if (offer.onlyLeft == null) {
      return const SizedBox.shrink();
    }
    return StatusPill(text: tr('Only {only_left} left', {'only_left': offer.onlyLeft}), colour: t.colors.warning);
  }
}

/// _Aisle is the dense grocery card.
class _Aisle extends StatelessWidget {
  /// Creates the card.
  const _Aisle({required this.card, required this.qty, required this.onChange, required this.onOpen});

  /// card is the product.
  final ProductCard card;

  /// qty is in the basket.
  final int qty;

  /// onChange sets the quantity.
  final ValueChanged<int> onChange;

  /// onOpen opens the product.
  final VoidCallback onOpen;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return HlCard(
      onTap: onOpen,
      semanticLabel: card.name,
      padding: EdgeInsets.all(t.space.md),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Expanded(
            child: Stack(
              children: <Widget>[
                Positioned.fill(
                  child: Container(
                    decoration: BoxDecoration(color: t.colors.recess, borderRadius: BorderRadius.circular(t.radius.md)),
                    padding: EdgeInsets.all(t.space.sm),
                    child: Hero(
                      tag: 'product-${card.productId}',
                      child: MediaById(id: card.imageIds.firstOrNull, media: card.image, fit: BoxFit.contain),
                    ),
                  ),
                ),
                if (card.offer.discountBp >= 100)
                  Positioned(
                    top: 6,
                    left: 6,
                    child: StatusPill(text: '${formatBasisPoints(card.offer.discountBp)} off', colour: t.colors.sale),
                  ),
                // Food cards carry the veg mark (from the server's food details).
                if (card.diet.isNotEmpty) Positioned(top: 6, right: 6, child: VegMark(diet: card.diet)),
              ],
            ),
          ),
          SizedBox(height: t.space.sm),
          Text(card.name, maxLines: 2, overflow: TextOverflow.ellipsis, style: t.type.label),
          Row(
            children: <Widget>[
              if (card.unitLabel.isNotEmpty)
                Container(
                  margin: const EdgeInsets.only(top: 4, right: 6),
                  padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
                  decoration: BoxDecoration(color: t.colors.recess, borderRadius: BorderRadius.circular(t.radius.sm)),
                  child: Text(card.unitLabel, style: t.type.caption.copyWith(color: t.colors.ink2)),
                ),
              Flexible(child: _StockNote(offer: card.offer)),
            ],
          ),
          SellerLine(seller: card.offer.sellerName),
          SizedBox(height: t.space.xs),
          Row(
            crossAxisAlignment: CrossAxisAlignment.end,
            children: <Widget>[
              Expanded(child: _PriceLine(offer: card.offer)),
              AddStepper(qty: qty, maxQty: card.offer.maxPerOrder, onChanged: onChange, productName: card.name, compact: true),
            ],
          ),
        ],
      ),
    );
  }
}

/// _Pedestal is the dark studio electronics card: product on a lit plinth.
class _Pedestal extends StatelessWidget {
  /// Creates the card.
  const _Pedestal({required this.card, required this.qty, required this.onChange, required this.onOpen});

  /// card is the product.
  final ProductCard card;

  /// qty is in the basket.
  final int qty;

  /// onChange sets the quantity.
  final ValueChanged<int> onChange;

  /// onOpen opens the product.
  final VoidCallback onOpen;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final bool openBox = card.offer.condition != 'new';
    // The card leans with the scroll and away from a finger pressing a neighbour.
    return Lean(
      child: Pressable(
        feel: PressFeel.tile,
        onTap: onOpen,
        semanticLabel: card.name,
        child: Container(
          padding: EdgeInsets.all(t.space.md),
          decoration: BoxDecoration(
            gradient: LinearGradient(
              begin: Alignment.topCenter,
              end: Alignment.bottomCenter,
              colors: <Color>[Color.lerp(t.colors.studio, t.colors.accent, 0.08)!, t.colors.studio],
            ),
            borderRadius: BorderRadius.circular(t.radius.lg),
            boxShadow: t.softShadow,
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              Row(
                children: <Widget>[
                  if (openBox) StatusPill(text: card.offer.grade.isEmpty ? tr('Open box') : tr('Grade {grade}', {'grade': card.offer.grade}), colour: t.colors.warning),
                  if (!openBox && card.offer.discountBp >= 100) StatusPill(text: '${formatBasisPoints(card.offer.discountBp)} off', colour: t.colors.sale),
                  const Spacer(),
                ],
              ),
              Expanded(
                child: Stack(
                  alignment: Alignment.bottomCenter,
                  children: <Widget>[
                    // The plinth: a lit ellipse under the product.
                    Positioned(
                      bottom: 4,
                      child: Container(
                        width: 110,
                        height: 22,
                        decoration: BoxDecoration(
                          borderRadius: const BorderRadius.all(Radius.elliptical(110, 22)),
                          gradient: RadialGradient(colors: <Color>[t.colors.accent.withValues(alpha: 0.45), t.colors.studio.withValues(alpha: 0)]),
                          border: Border.all(color: t.colors.onStudio.withValues(alpha: 0.15)),
                        ),
                      ),
                    ),
                    Padding(
                      padding: const EdgeInsets.only(bottom: 14),
                      child: Hero(
                        tag: 'product-${card.productId}',
                        child: MediaById(id: card.imageIds.firstOrNull, media: card.image, fit: BoxFit.contain, icon: Icons.devices_other_rounded),
                      ),
                    ),
                  ],
                ),
              ),
              SizedBox(height: t.space.sm),
              Text(
                card.name,
                maxLines: 2,
                overflow: TextOverflow.ellipsis,
                style: t.type.label.copyWith(color: t.colors.onStudio),
              ),
              if (card.offer.batteryHealth != null)
                Text(tr('Battery health {battery_health}%', {'battery_health': card.offer.batteryHealth}), style: t.type.caption.copyWith(color: t.colors.onStudio.withValues(alpha: 0.7))),
              SellerLine(seller: card.offer.sellerName, onDark: true),
              SizedBox(height: t.space.xs),
              Row(
                crossAxisAlignment: CrossAxisAlignment.end,
                children: <Widget>[
                  Expanded(child: _PriceLine(offer: card.offer, onDark: true)),
                  AddStepper(qty: qty, maxQty: card.offer.maxPerOrder, onChanged: onChange, productName: card.name, compact: true, dark: true),
                ],
              ),
            ],
          ),
        ),
      ),
    );
  }
}

/// _ShoeStage is the footwear card: the product angled on a soft colour field.
class _ShoeStage extends StatelessWidget {
  /// Creates the card.
  const _ShoeStage({required this.card, required this.qty, required this.onChange, required this.onOpen, required this.index});

  /// card is the product.
  final ProductCard card;

  /// qty is in the basket.
  final int qty;

  /// onChange sets the quantity.
  final ValueChanged<int> onChange;

  /// onOpen opens the product.
  final VoidCallback onOpen;

  /// index picks the field colour.
  final int index;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final List<Color> fields = <Color>[t.colors.tab('fashion'), t.colors.link, t.colors.accent, t.colors.success];
    final Color field = fields[index % fields.length];
    return HlCard(
      onTap: onOpen,
      semanticLabel: card.name,
      padding: EdgeInsets.zero,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Expanded(
            child: Container(
              margin: EdgeInsets.all(t.space.sm),
              decoration: BoxDecoration(color: t.colors.tint(field, 0.16), borderRadius: BorderRadius.circular(t.radius.md)),
              child: Stack(
                children: <Widget>[
                  // The oval track the shoe sits on.
                  Positioned(
                    left: 14,
                    right: 14,
                    bottom: 18,
                    child: Container(
                      height: 26,
                      decoration: BoxDecoration(
                        border: Border.all(color: field.withValues(alpha: 0.6), width: 1.5),
                        borderRadius: const BorderRadius.all(Radius.elliptical(140, 26)),
                      ),
                    ),
                  ),
                  Positioned.fill(
                    child: Transform.rotate(
                      angle: -0.22,
                      child: Padding(
                        padding: const EdgeInsets.all(8),
                        child: Hero(
                          tag: 'product-${card.productId}',
                          child: MediaById(id: card.imageIds.firstOrNull, media: card.image, fit: BoxFit.contain, icon: Icons.ice_skating_rounded),
                        ),
                      ),
                    ),
                  ),
                ],
              ),
            ),
          ),
          Padding(
            padding: EdgeInsets.fromLTRB(t.space.md, 0, t.space.md, t.space.md),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: <Widget>[
                Text(card.name, maxLines: 1, overflow: TextOverflow.ellipsis, style: t.type.label),
                if (card.brand.isNotEmpty) Text(card.brand, style: t.type.caption),
                SellerLine(seller: card.offer.sellerName),
                SizedBox(height: t.space.xs),
                Row(
                  children: <Widget>[
                    Expanded(child: _PriceLine(offer: card.offer)),
                    Pressable(
                      onTap: onOpen,
                      semanticLabel: tr('Choose a size for {card}', {'card': card.name}),
                      child: Container(
                        width: 40,
                        height: 40,
                        decoration: BoxDecoration(color: t.colors.ink, shape: BoxShape.circle),
                        child: Icon(Icons.arrow_outward_rounded, color: t.colors.canvas, size: 18),
                      ),
                    ),
                  ],
                ),
              ],
            ),
          ),
        ],
      ),
    );
  }
}

/// _Frosted is the tall editorial card: big photo with a frosted price strip.
class _Frosted extends StatelessWidget {
  /// Creates the card.
  const _Frosted({required this.card, required this.qty, required this.onChange, required this.onOpen});

  /// card is the product.
  final ProductCard card;

  /// qty is in the basket.
  final int qty;

  /// onChange sets the quantity.
  final ValueChanged<int> onChange;

  /// onOpen opens the product.
  final VoidCallback onOpen;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    // The card leans with the scroll and away from a finger pressing a neighbour.
    return Lean(
      child: Pressable(
        feel: PressFeel.tile,
        onTap: onOpen,
        semanticLabel: card.name,
        child: ClipRRect(
          borderRadius: BorderRadius.circular(t.radius.lg),
          child: Stack(
            fit: StackFit.expand,
            children: <Widget>[
              ColoredBox(color: t.colors.recess),
              Hero(
                tag: 'product-${card.productId}',
                child: MediaById(id: card.imageIds.firstOrNull, media: card.image),
              ),
              Positioned(
                left: 8,
                right: 8,
                bottom: 8,
                child: GlassCard(
                  dark: false,
                  padding: EdgeInsets.all(t.space.sm + 2),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: <Widget>[
                      Text(card.name, maxLines: 1, overflow: TextOverflow.ellipsis, style: t.type.label),
                      SellerLine(seller: card.offer.sellerName),
                      const SizedBox(height: 4),
                      Row(
                        children: <Widget>[
                          Expanded(child: _PriceLine(offer: card.offer)),
                          AddStepper(qty: qty, maxQty: card.offer.maxPerOrder, onChanged: onChange, productName: card.name, compact: true),
                        ],
                      ),
                    ],
                  ),
                ),
              ),
              Positioned(top: 10, left: 10, child: _StockNote(offer: card.offer)),
            ],
          ),
        ),
      ),
    );
  }
}

/// ProductGrid lays tiles in two columns with the layout's proportions.
class ProductGrid extends StatelessWidget {
  /// Creates a grid (as a sliver).
  const ProductGrid({super.key, required this.cards, required this.layout, required this.onOpen});

  /// cards are the products.
  final List<ProductCard> cards;

  /// layout is the category layout.
  final String layout;

  /// onOpen opens a product.
  final void Function(ProductCard card) onOpen;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return SliverPadding(
      padding: EdgeInsets.symmetric(horizontal: t.space.lg),
      sliver: SliverGrid.builder(
        itemCount: cards.length,
        gridDelegate: SliverGridDelegateWithFixedCrossAxisCount(
          crossAxisCount: 2,
          mainAxisSpacing: t.space.md,
          crossAxisSpacing: t.space.md,
          childAspectRatio: tileAspect(layout) / MediaQuery.textScalerOf(context).scale(1).clamp(1.0, 1.3),
        ),
        itemBuilder: (BuildContext c, int i) => ProductTile(card: cards[i], layout: layout, index: i, onOpen: () => onOpen(cards[i])),
      ),
    );
  }
}
