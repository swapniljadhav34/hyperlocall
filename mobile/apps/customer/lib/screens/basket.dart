// The basket tab (MILESTONE2_DESIGN 4.6): one card per store (each store is its own order and its own
// seller), each line with the stepper and the "if it runs out" choice. The figure here uses listing
// prices and says so; the real bill is the server's, at checkout.

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import '../shell.dart';
import '../state.dart';
import '../ui/look.dart';

/// substitutionChoices are the "if it runs out" options and their words.
Map<String, String> get substitutionChoices => <String, String>{'similar': tr('Send similar'), 'call': tr('Call me'), 'none': tr('Skip it')};

/// BasketScreen lists the basket by store.
class BasketScreen extends ConsumerWidget {
  /// Creates the basket.
  const BasketScreen({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final HlThemeData t = context.hl;
    final List<BasketLine> lines = ref.watch(basketProvider);
    // stores keeps the store order as lines were added.
    final List<String> stores = <String>[];
    for (final BasketLine l in lines) {
      if (!stores.contains(l.storeId)) {
        stores.add(l.storeId);
      }
    }
    return Scaffold(
      body: lines.isEmpty
          ? Center(
              child: StateMessage(
                lottieKey: 'cust.basket.empty',
                title: tr('Your basket is empty.'),
                body: tr('Add things from shops near you.'),
                action: tr('Start shopping'),
                onAction: () => context.go('/home'),
              ),
            )
          : CustomScrollView(slivers: <Widget>[
              SliverSafeArea(
                bottom: false,
                sliver: SliverToBoxAdapter(
                  child: Padding(
                    padding: EdgeInsets.fromLTRB(t.space.lg, t.space.lg, t.space.lg, t.space.sm),
                    child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                      Text(tr('Basket'), style: t.type.display),
                      Text(stores.length == 1 ? tr('From 1 store') : tr('From {count} stores — each is a separate order', {'count': stores.length}),
                          style: t.type.body.copyWith(color: t.colors.ink2)),
                    ]),
                  ),
                ),
              ),
              SliverPadding(
                padding: EdgeInsets.symmetric(horizontal: t.space.lg),
                sliver: SliverList.separated(
                  itemCount: stores.length,
                  separatorBuilder: (_, _) => SizedBox(height: t.space.lg),
                  itemBuilder: (BuildContext c, int i) => _StoreBasket(lines: lines.where((BasketLine l) => l.storeId == stores[i]).toList()),
                ),
              ),
              SliverToBoxAdapter(child: SizedBox(height: dockClearance(context))),
            ]),
    );
  }
}

/// _StoreBasket is one store's lines and its checkout button.
class _StoreBasket extends ConsumerWidget {
  /// Creates the card.
  const _StoreBasket({required this.lines});

  /// lines are this store's lines.
  final List<BasketLine> lines;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final HlThemeData t = context.hl;
    final BasketLine first = lines.first;
    final int subtotal = lines.fold(0, (int n, BasketLine l) => n + l.pricePaise * l.qty);
    return HlCard(
      child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
        Text(first.storeName, style: t.type.heading),
        SellerLine(seller: first.sellerName),
        Divider(height: t.space.xl, color: t.colors.hairline),
        for (final BasketLine l in lines) _Line(line: l),
        SizedBox(height: t.space.sm),
        Text(tr('About {amount} at listing prices. Fees, taxes and offers are worked out at checkout.', {'amount': formatRupees(subtotal)}), style: t.type.caption),
        SizedBox(height: t.space.md),
        PrimaryPill(label: tr('Checkout'), dark: true, onPressed: () => context.push('/checkout/${first.storeId}')),
      ]),
    );
  }
}

/// _Line is one basket line with its stepper and the run-out choice.
class _Line extends ConsumerWidget {
  /// Creates the line.
  const _Line({required this.line});

  /// line is the basket line.
  final BasketLine line;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final HlThemeData t = context.hl;
    final BasketController basket = ref.read(basketProvider.notifier);
    return Padding(
      padding: EdgeInsets.only(bottom: t.space.md),
      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
        Row(children: <Widget>[
          ClipRRect(
            borderRadius: BorderRadius.circular(t.radius.sm),
            child: Container(color: t.colors.recess, width: 56, height: 56, child: MediaById(id: line.imageId, width: 56, height: 56)),
          ),
          SizedBox(width: t.space.md),
          Expanded(
            child: Pressable(
              onTap: () => context.push('/product/${line.productId}'),
              semanticLabel: line.name,
              child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                Text(line.name, maxLines: 2, overflow: TextOverflow.ellipsis, style: t.type.label),
                Text(line.isPrint ? tr('{qty} pages · {amount} a page', {'qty': line.qty, 'amount': formatRupees(line.pricePaise)}) : '${line.unitLabel} · ${formatRupees(line.pricePaise)}',
                    style: t.type.caption),
              ]),
            ),
          ),
          // A print job's page count comes from the server, so it has Remove instead of a stepper.
          if (line.isPrint)
            SecondaryButton(label: tr('Remove'), compact: true, onPressed: () => basket.setQty(line.offerId, 0))
          else
            SizedBox(
              width: 112,
              child: AddStepper(qty: line.qty, maxQty: line.maxPerOrder, productName: line.name, compact: true, onChanged: (int n) => basket.setQty(line.offerId, n)),
            ),
        ]),
        SizedBox(height: t.space.xs),
        if (line.isPrint)
          Text(line.printSummary, style: t.type.caption)
        else
          Wrap(spacing: t.space.xs, crossAxisAlignment: WrapCrossAlignment.center, children: <Widget>[
            Text(tr('If it runs out:'), style: t.type.caption),
            for (final MapEntry<String, String> e in substitutionChoices.entries)
              HlChip(label: e.value, selected: line.substitution == e.key, onTap: () => basket.setSubstitution(line.offerId, e.key)),
          ]),
      ]),
    );
  }
}
