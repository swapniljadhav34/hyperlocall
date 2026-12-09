// A store in a list: its hero picture, name, the legal seller (always shown), rating and distance.

import 'package:flutter/material.dart';
import 'package:hl_kit/hl_kit.dart';

/// StoreCard is one store row with a wide picture.
class StoreCard extends StatelessWidget {
  /// Creates the card.
  const StoreCard({super.key, required this.store, required this.colour, required this.onTap});

  /// store is the feed's store.
  final FeedStore store;

  /// colour is the service colour (used for the fallback field).
  final Color colour;

  /// onTap opens the store.
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return HlCard(
      padding: EdgeInsets.zero,
      onTap: onTap,
      semanticLabel: tr('{store}, sold by {seller_name}', {'store': store.name, 'seller_name': store.sellerName}),
      child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
        ClipRRect(
          borderRadius: BorderRadius.vertical(top: Radius.circular(t.radius.lg)),
          child: Container(
            height: 128,
            color: t.colors.tint(colour, 0.18),
            child: store.hero == null
                ? Center(child: Glyph3D(icon: Icons.storefront_rounded, colour: colour, size: 56))
                : HlImage(media: store.hero, fallbackIcon: Icons.storefront_rounded),
          ),
        ),
        Padding(
          padding: EdgeInsets.all(t.space.md),
          child: Row(children: <Widget>[
            Expanded(
              child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                Text(store.name, maxLines: 1, overflow: TextOverflow.ellipsis, style: t.type.heading),
                if (store.headline.isNotEmpty)
                  Text(store.headline, maxLines: 1, overflow: TextOverflow.ellipsis, style: t.type.body.copyWith(color: t.colors.ink2)),
                SizedBox(height: t.space.xs),
                SellerLine(seller: store.sellerName),
              ]),
            ),
            SizedBox(width: t.space.sm),
            Column(crossAxisAlignment: CrossAxisAlignment.end, children: <Widget>[
              Row(mainAxisSize: MainAxisSize.min, children: <Widget>[
                Icon(Icons.star_rounded, size: 16, color: t.colors.accent),
                Text(formatRating(store.ratingX100), style: t.type.label),
              ]),
              Text(formatDistance(store.distanceM), style: t.type.caption),
            ]),
          ]),
        ),
      ]),
    );
  }
}
