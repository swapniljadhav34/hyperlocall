// Wishlist: products the customer saved, with the cheapest offer that delivers here now (seller
// always named). The server lists only products of services shown to this customer at this place,
// so a service switched off leaves nothing here — no empty cards, no dead buttons. A product no
// store nearby has in stock says so plainly (no fake urgency).

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import '../state.dart';
import '../ui/common.dart';
import '../ui/look.dart';

/// WishlistScreen lists the saved products.
class WishlistScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const WishlistScreen({super.key});

  @override
  ConsumerState<WishlistScreen> createState() => _WishlistScreenState();
}

/// _WishlistScreenState loads the saved products.
class _WishlistScreenState extends ConsumerState<WishlistScreen> {
  /// _load is the request.
  late Future<List<Map<String, dynamic>>> _load = ref.read(wishlistProvider.notifier).load(force: true);

  /// _reload reads the list again.
  void _reload() => setState(() { _load = ref.read(wishlistProvider.notifier).load(force: true); });

  /// _remove takes a product off the list.
  Future<void> _remove(String productId) async {
    try {
      await ref.read(wishlistProvider.notifier).toggle(productId);
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final Set<String> saved = ref.watch(wishlistProvider);
    return PageFrame(
      title: tr('Wishlist'),
      routeName: 'wishlist',
      body: ref.watch(placeProvider) == null
          ? Center(
              child: StateMessage(
                lottieKey: 'cust.wishlist.heart',
                title: tr('Choose where to deliver first.'),
                body: tr('We show what is available near that place.'),
                action: tr('Choose location'),
                onAction: () => context.push('/location'),
              ),
            )
          : Loaded<List<Map<String, dynamic>>>(
              future: _load,
              onRetry: _reload,
              builder: (BuildContext c, List<Map<String, dynamic>> all) {
                // Removed items leave at once (the server already forgot them).
                final List<Map<String, dynamic>> items = all.where((Map<String, dynamic> i) => saved.contains(asString(i['product_id']))).toList();
                if (items.isEmpty) {
                  return Center(
                    child: StateMessage(
                      lottieKey: 'cust.wishlist.heart',
                      title: tr('Nothing saved yet.'),
                      body: tr('Tap the heart on a product to keep it here.'),
                      action: tr('Start shopping'),
                      onAction: () => context.go('/home'),
                    ),
                  );
                }
                return RefreshIndicator(
                  onRefresh: () async => _reload(),
                  child: ListView.separated(
                    padding: EdgeInsets.fromLTRB(t.space.lg, 0, t.space.lg, t.space.xxl),
                    // The last row is the Studio rail; it collapses when empty.
                    itemCount: items.length + 1,
                    separatorBuilder: (_, _) => SizedBox(height: t.space.sm),
                    itemBuilder: (BuildContext c, int i) => i == items.length
                        ? const SlotView(slotKey: 'slot:wishlist:bottom_rail')
                        : _item(t, items[i]),
                  ),
                );
              },
            ),
    );
  }

  /// _item draws one saved product.
  Widget _item(HlThemeData t, Map<String, dynamic> it) {
    final String id = asString(it['product_id']);
    final Map<String, dynamic> best = asMap(it['best_offer']);
    final List<String> images = (it['image_ids'] as List<dynamic>? ?? <dynamic>[]).map((Object? e) => asString(e)).toList();
    final bool available = best.isNotEmpty;
    return HlCard(
      onTap: () => context.push('/product/$id'),
      semanticLabel: asString(it['name']),
      child: Row(children: <Widget>[
        ClipRRect(
          borderRadius: BorderRadius.circular(t.radius.sm),
          child: Container(
            color: t.colors.recess,
            width: 64,
            height: 64,
            child: MediaById(id: images.firstOrNull, media: MediaView.fromJson(it['image']), width: 64, height: 64, fit: BoxFit.contain),
          ),
        ),
        SizedBox(width: t.space.md),
        Expanded(
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
            Text(asString(it['name']), maxLines: 2, overflow: TextOverflow.ellipsis, style: t.type.label),
            if (asString(it['brand']).isNotEmpty || asString(it['unit_label']).isNotEmpty)
              Text(<String>[asString(it['brand']), asString(it['unit_label'])].where((String s) => s.isNotEmpty).join(' · '), style: t.type.caption),
            SizedBox(height: t.space.xs),
            if (available) ...<Widget>[
              Text(formatRupees(asInt(best['price_paise'])), style: t.type.price),
              // The seller is always named (E-Commerce Rules 2020).
              Text(tr('Sold by {best}', {'best': asString(best['seller_name'], asString(best['store_name']))}), maxLines: 1, overflow: TextOverflow.ellipsis, style: t.type.caption),
            ] else
              Text(tr('Not available near you right now'), style: t.type.caption.copyWith(color: t.colors.muted)),
          ]),
        ),
        HlIconButton(icon: FluentIcons.heart_24_filled, label: tr('Remove from wishlist'), filled: false, onPressed: () => _remove(id)),
      ]),
    );
  }
}

/// WishlistHeart saves or removes a product (shown on the product page).
class WishlistHeart extends ConsumerStatefulWidget {
  /// Creates the heart.
  const WishlistHeart({super.key, required this.productId, this.dark = false});

  /// productId is the product.
  final String productId;

  /// dark draws it for a dark page.
  final bool dark;

  @override
  ConsumerState<WishlistHeart> createState() => _WishlistHeartState();
}

/// _WishlistHeartState reads the saved list once.
class _WishlistHeartState extends ConsumerState<WishlistHeart> {
  @override
  void initState() {
    super.initState();
    ref.read(wishlistProvider.notifier).ensureLoaded();
  }

  @override
  Widget build(BuildContext context) {
    final bool saved = ref.watch(wishlistProvider.select((Set<String> s) => s.contains(widget.productId)));
    return HlIconButton(
      icon: saved ? FluentIcons.heart_24_filled : FluentIcons.heart_24_regular,
      label: saved ? tr('Remove from wishlist') : tr('Save to wishlist'),
      dark: widget.dark,
      onPressed: () async {
        try {
          await ref.read(wishlistProvider.notifier).toggle(widget.productId);
        } on ApiError catch (e) {
          if (context.mounted) {
            showHlToast(context, e.message, error: true);
          }
        }
      },
    );
  }
}
