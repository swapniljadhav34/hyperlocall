// SduiHost gives Studio blocks what only the app knows: how to open things, the basket, the
// wishlist and the delivery time. The app puts one above every Studio page and slot, and rebuilds it
// (with a new [SduiHooks.version]) when the basket or wishlist changes.

import 'package:flutter/widgets.dart';

import '../api/models.dart';
import 'sdui_models.dart';
import 'sdui_repo.dart';

/// SduiHooks are the app's answers to the blocks.
class SduiHooks {
  /// Creates hooks.
  const SduiHooks({
    required this.onAction,
    required this.qtyOf,
    required this.setQty,
    this.isWished,
    this.toggleWish,
    this.openProduct,
    this.eta = '',
    this.version = 0,
  });

  /// onAction runs a tap ([SduiAction]); unknown types are ignored by the app.
  final void Function(BuildContext context, SduiAction action) onAction;

  /// qtyOf is how many of a product's offer are in the basket.
  final int Function(ProductCard card) qtyOf;

  /// setQty changes the basket; [context] is the tapped control (for the add animation).
  final void Function(BuildContext context, ProductCard card, int qty) setQty;

  /// isWished says whether a product is on the wishlist (null hides the heart).
  final bool Function(String productId)? isWished;

  /// toggleWish adds or removes a product from the wishlist.
  final void Function(ProductCard card)? toggleWish;

  /// openProduct opens a product page (default: an open_product action).
  final void Function(BuildContext context, ProductCard card)? openProduct;

  /// eta is the delivery time label ("10 mins"); empty hides the chip.
  final String eta;

  /// version changes whenever the basket or wishlist changes, so cards redraw.
  final int version;
}

/// SduiHost is the inherited holder of the repo, the place and the hooks.
class SduiHost extends InheritedWidget {
  /// Creates a host.
  const SduiHost({super.key, required this.repo, required this.place, required this.hooks, this.tenantScope, this.theme = ScreenTheme.brand, required super.child});

  /// repo fetches screens, hydration and slots.
  final SduiRepo repo;

  /// place is where the customer is (zone of every list).
  final SduiPlace place;

  /// hooks are the app's answers.
  final SduiHooks hooks;

  /// tenantScope is the store id on store pages (lists stay inside that store).
  final String? tenantScope;

  /// theme is the page's resolved theme.
  final ScreenTheme theme;

  /// maybeOf is the nearest host, or null.
  static SduiHost? maybeOf(BuildContext context) => context.dependOnInheritedWidgetOfExactType<SduiHost>();

  /// of is the nearest host.
  static SduiHost of(BuildContext context) {
    final SduiHost? h = maybeOf(context);
    assert(h != null, 'SduiHost is missing above this Studio block.');
    return h!;
  }

  /// copyWith makes a nested host (a slot with its own theme).
  SduiHost copyWith({ScreenTheme? theme, String? tenantScope, required Widget child}) =>
      SduiHost(repo: repo, place: place, hooks: hooks, tenantScope: tenantScope ?? this.tenantScope, theme: theme ?? this.theme, child: child);

  @override
  bool updateShouldNotify(SduiHost old) =>
      old.hooks.version != hooks.version || old.place.key != place.key || old.theme != theme || old.tenantScope != tenantScope || old.hooks.eta != hooks.eta;
}
