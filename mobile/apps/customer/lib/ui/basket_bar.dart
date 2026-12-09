// The floating basket pill on browse pages: item count and the listing-price running figure. It opens
// the basket; the real bill is always the server's, shown at checkout.

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import '../state.dart';

/// BasketBar shows the basket pill when the basket has items ([storeId] limits it to one store).
class BasketBar extends ConsumerWidget {
  /// Creates the bar.
  const BasketBar({super.key, this.storeId});

  /// storeId, when set, counts only that store's lines and opens its checkout.
  final String? storeId;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final HlThemeData t = context.hl;
    final List<BasketLine> lines = ref.watch(basketProvider).where((BasketLine l) => storeId == null || l.storeId == storeId).toList();
    final int items = lines.fold(0, (int n, BasketLine l) => n + l.qty);
    // subtotal is the listing-price figure (display only; the server bills).
    final int subtotal = lines.fold(0, (int n, BasketLine l) => n + l.pricePaise * l.qty);
    return AnimatedSwitcher(
      duration: t.motion.part,
      transitionBuilder: (Widget c, Animation<double> a) =>
          SlideTransition(position: Tween<Offset>(begin: const Offset(0, 1.2), end: Offset.zero).animate(a), child: c),
      child: items == 0
          ? const SizedBox.shrink()
          : Padding(
              key: const ValueKey<String>('basket-bar'),
              padding: EdgeInsets.fromLTRB(t.space.lg, 0, t.space.lg, t.space.md + MediaQuery.paddingOf(context).bottom),
              child: BasketPill(
                items: items,
                subtotalPaise: subtotal,
                storeName: lines.first.storeName,
                onTap: () => context.go(storeId == null ? '/basket' : '/checkout/$storeId'),
              ),
            ),
    );
  }
}
