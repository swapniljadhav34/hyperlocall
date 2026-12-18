// The customer app's bridge to Studio pages: one SduiRepo, the action runner (Studio taps → routes)
// and SduiScope, which puts the basket, the wishlist and the place above every Studio page and slot.

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import '../state.dart';
import 'routes.dart';

/// sduiRepoProvider is the app's Studio client (screens, hydration, slots).
final Provider<SduiRepo> sduiRepoProvider = Provider<SduiRepo>((Ref ref) {
  final HlServices s = ref.watch(servicesProvider);
  return SduiRepo(api: s.api, cache: s.cache, appVersion: s.config.appVersion);
});

/// routeForAction is where a Studio tap goes, or null when this app does not know the action
/// (the tap is then ignored, as the contract asks).
String? routeForAction(SduiAction a) {
  final String t = a.target;
  switch (a.type) {
    case 'open_screen':
      if (t.isEmpty || t == 'home') {
        return '/home';
      }
      if (t.startsWith('v/')) {
        return '/service/${t.substring(2)}';
      }
      return '/p/$t';
    case 'open_product':
      return t.isEmpty ? null : '/product/${Uri.encodeComponent(t)}';
    case 'open_store':
      return t.isEmpty ? null : '/store/${Uri.encodeComponent(t)}';
    case 'open_category':
      return t.isEmpty ? null : '/category/$t';
    case 'open_collection':
      return t.isEmpty ? null : '/list/collection/${Uri.encodeComponent(t)}';
    case 'open_tag':
      return t.isEmpty ? null : '/list/tag/${Uri.encodeComponent(t)}';
    case 'open_search':
      final String brand = a.params['brand'] ?? '';
      return Uri(path: '/search', queryParameters: <String, String>{if (t.isNotEmpty) 'q': t, if (brand.isNotEmpty) 'brand': brand}).toString();
    case 'open_service':
      final String key = a.serviceKey.isNotEmpty ? a.serviceKey : t;
      return key.isEmpty ? null : serviceRoute(key);
    case 'add_to_cart':
      return t.isEmpty ? null : '/product/${Uri.encodeComponent(t)}';
    case 'deeplink':
      return t.startsWith('/') ? t : null;
    default:
      return null;
  }
}

/// runSduiAction opens a Studio tap.
void runSduiAction(BuildContext context, SduiAction a) {
  if (a.type == 'open_url') {
    if (a.target.startsWith('https://')) {
      openExternal(a.target);
    }
    return;
  }
  final String? route = routeForAction(a);
  if (route != null) {
    context.push(route);
  }
}

/// SduiScope gives [child] (a Studio page or a native page with slots) the repo, the place and
/// the basket/wishlist hooks. [theme] is the page's theme; [storeId] keeps lists inside one store.
class SduiScope extends ConsumerWidget {
  /// Creates a scope.
  const SduiScope({super.key, required this.child, this.theme = ScreenTheme.brand, this.storeId});

  /// child is the page.
  final Widget child;

  /// theme is the page's resolved theme.
  final ScreenTheme theme;

  /// storeId is the store on store pages.
  final String? storeId;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final List<BasketLine> basket = ref.watch(basketProvider);
    final Set<String> wished = ref.watch(wishlistProvider);
    final Place? place = ref.watch(placeProvider);
    final bool signedIn = ref.read(servicesProvider).signedIn;
    if (signedIn) {
      ref.read(wishlistProvider.notifier).ensureLoaded();
    }
    return SduiHost(
      repo: ref.watch(sduiRepoProvider),
      place: SduiPlace(place?.lat ?? 0, place?.lng ?? 0),
      tenantScope: storeId,
      theme: theme,
      hooks: SduiHooks(
        version: Object.hash(identityHashCode(basket), identityHashCode(wished)),
        onAction: runSduiAction,
        qtyOf: (ProductCard c) => ref.read(basketProvider.notifier).qtyOf(c.offer.offerId),
        setQty: (BuildContext c, ProductCard card, int qty) => ref.read(basketProvider.notifier).set(BasketLine.fromCard(card, qty)),
        isWished: signedIn ? (String id) => wished.contains(id) : null,
        toggleWish: signedIn
            ? (ProductCard card) async {
                try {
                  await ref.read(wishlistProvider.notifier).toggle(card.productId);
                } on ApiError catch (e) {
                  if (context.mounted) {
                    showHlToast(context, e.message);
                  }
                }
              }
            : null,
        openProduct: (BuildContext c, ProductCard card) => c.push('/product/${Uri.encodeComponent(card.productId)}'),
      ),
      child: child,
    );
  }
}
