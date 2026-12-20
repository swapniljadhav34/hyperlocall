// The cart (the Cart tab, and a full page over the shell): "Saved ₹x" at the top, the cart goal slot,
// one card per store (each store is its own order and its own seller) with gradient steppers, the
// struck MRP and the "if it runs out" choice, "Missed something?" (the Studio's recommendations
// slot, else best sellers), the add-ons and offer slots, the coupon row, the bill summary with the
// savings line, where it goes and the Checkout button. The figures use listing prices and say so;
// the real bill is the server's, at checkout. Empty: the mascot and its slot.

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import '../router.dart';
import '../state.dart';
import '../ui/common.dart';
import '../ui/look.dart';
import '../ui/sdui_scope.dart';
import 'help.dart';
import 'printing.dart';

/// substitutionChoices are the "if it runs out" options and their words.
Map<String, String> get substitutionChoices => <String, String>{'similar': tr('Send similar'), 'call': tr('Call me'), 'none': tr('Skip it')};

/// BasketScreen lists the basket by store.
class BasketScreen extends ConsumerWidget {
  /// Creates the basket. [asTab] is the bottom bar's Cart tab (no Back button).
  const BasketScreen({super.key, this.asTab = false});

  /// asTab is true on the Cart tab.
  final bool asTab;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final HlColors c = context.hl.colors;
    final List<BasketLine> lines = ref.watch(basketProvider);
    final List<String> stores = <String>[];
    for (final BasketLine l in lines) {
      if (!stores.contains(l.storeId)) {
        stores.add(l.storeId);
      }
    }
    final int items = lines.fold(0, (int n, BasketLine l) => n + (l.isPrint ? 1 : l.qty));
    final int saved = lines.fold(0, (int n, BasketLine l) => n + l.savedPaise);
    final double top = MediaQuery.paddingOf(context).top;
    return SduiScope(
      child: Scaffold(
        backgroundColor: c.canvas,
        body: CustomScrollView(slivers: <Widget>[
          // A plain top bar over the page: back, "My cart" and what is in it, the mascot on the right.
          SliverToBoxAdapter(
            child: Container(
              padding: EdgeInsets.fromLTRB(4, top + 6, 12, 10),
              decoration: BoxDecoration(color: c.surface, border: Border(bottom: BorderSide(color: c.hairline))),
              child: Row(children: <Widget>[
                if (asTab)
                  const SizedBox(width: 12)
                else
                  IconButton(tooltip: tr('Back'), icon: Icon(FluentIcons.arrow_left_24_regular, color: c.ink), onPressed: () => goBack(context, 'basket')),
                Expanded(
                  child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                    Semantics(header: true, child: Text(tr('Your cart'), style: TextStyle(color: c.ink, fontSize: 19, fontWeight: FontWeight.w900, letterSpacing: -0.3))),
                    Text(
                      lines.isEmpty
                          ? tr('Nothing here yet')
                          : (stores.length == 1 ? (items == 1 ? tr('1 item from 1 store') : tr('{n} items from 1 store', {'n': '$items'})) : tr('From {count} stores — each is a separate order', {'count': stores.length})),
                      style: TextStyle(color: c.muted, fontSize: 12.5),
                    ),
                  ]),
                ),
                if (saved > 0)
                  Container(
                    margin: const EdgeInsets.only(right: 6),
                    padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 5),
                    decoration: BoxDecoration(color: HlBrand.saveTint, borderRadius: BorderRadius.circular(20)),
                    child: Text(tr('Saved {amount}', {'amount': formatRupees(saved)}),
                        style: const TextStyle(color: HlBrand.saveGreen, fontWeight: FontWeight.w800, fontSize: 13)),
                  ),
                MascotView(pose: lines.isEmpty ? MascotPose.emptyCart : MascotPose.cartCheckout, size: 48, motion: MascotMotion.bounce),
              ]),
            ),
          ),
          if (lines.isEmpty) ...<Widget>[
            SliverToBoxAdapter(
              child: Padding(
                padding: const EdgeInsets.only(top: 24),
                child: StateMessage(
                  lottieKey: 'cust.basket.empty',
                  title: tr('Your cart is empty.'),
                  body: tr('Add things from shops near you.'),
                  action: tr('Start shopping'),
                  onAction: () => context.go('/home'),
                ),
              ),
            ),
            const SliverToBoxAdapter(child: SlotView(slotKey: 'slot:cart:empty_state')),
          ] else
            SliverList.builder(
              itemCount: stores.length,
              itemBuilder: (BuildContext context, int i) => _StoreCart(lines: lines.where((BasketLine l) => l.storeId == stores[i]).toList()),
            ),
          SliverToBoxAdapter(child: SizedBox(height: MediaQuery.paddingOf(context).bottom + 32)),
        ]),
      ),
    );
  }
}

/// _StoreCart is one store's lines, its slots and its Checkout button.
class _StoreCart extends ConsumerWidget {
  const _StoreCart({required this.lines});
  final List<BasketLine> lines;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final HlColors c = context.hl.colors;
    final BasketLine first = lines.first;
    final int subtotal = lines.fold(0, (int n, BasketLine l) => n + l.pricePaise * l.qty);
    final int saved = lines.fold(0, (int n, BasketLine l) => n + l.savedPaise);
    final int count = lines.fold(0, (int n, BasketLine l) => n + (l.isPrint ? 1 : l.qty));
    final String coupon = ref.watch(pendingCouponProvider);
    final Place? place = ref.watch(placeProvider);
    final Map<String, dynamic> ctx = <String, dynamic>{
      'cart_sku_ids': <String>[for (final BasketLine l in lines) l.productId],
      'dark_store_id': first.storeId,
      'cart_total_paise': subtotal,
    };
    final BoxDecoration card = BoxDecoration(color: c.surface, borderRadius: BorderRadius.circular(20), border: Border.all(color: c.isNight ? c.raised : HlBrand.lavenderLine));
    return Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
      SlotView(slotKey: 'slot:checkout:goal_bar', slotContext: ctx),
      // The store's shipment: who sells it, how many items, each line with its stepper.
      Container(
        margin: const EdgeInsets.fromLTRB(12, 12, 12, 0),
        padding: const EdgeInsets.fromLTRB(14, 14, 14, 6),
        decoration: card,
        child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          Row(children: <Widget>[
            ShaderMask(
              shaderCallback: (Rect r) => const LinearGradient(colors: HlBrand.header).createShader(r),
              child: const Icon(FluentIcons.flash_24_filled, color: Colors.white, size: 30),
            ),
            const SizedBox(width: 10),
            Expanded(
              child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                Text(first.storeName, maxLines: 1, overflow: TextOverflow.ellipsis, style: TextStyle(color: c.ink, fontWeight: FontWeight.w900, fontSize: 16)),
                Text(count == 1 ? tr('Shipment of 1 item') : tr('Shipment of {n} items', {'n': '$count'}), style: TextStyle(color: c.muted, fontSize: 12.5)),
                SellerLine(seller: first.sellerName),
              ]),
            ),
          ]),
          Divider(height: 22, color: c.hairline),
          for (final BasketLine l in lines) _Line(line: l),
        ]),
      ),
      // "Missed something?": the Studio's recommendations, else this area's best sellers.
      SlotView(
        slotKey: 'slot:cart:recommendations',
        slotContext: ctx,
        fallback: SduiBlockView(
          block: SduiBlock(
            id: 'cart-missed-${first.storeId}',
            type: 'horizontal_product_rail',
            cardVariant: 'zepto_compact',
            props: <String, dynamic>{'title': tr('Missed something?')},
            dataRef: const <String, dynamic>{'kind': 'dynamic', 'rule': 'bestsellers', 'limit': 10},
          ),
        ),
      ),
      SlotView(slotKey: 'slot:checkout:addons_rail', slotContext: ctx),
      SlotView(slotKey: 'slot:checkout:promo_strip', slotContext: ctx),
      // Coupons: the Offers tab lists them; a picked one is applied at checkout.
      Semantics(
        button: true,
        label: tr('Apply coupon and offers'),
        child: Pressable(
          onTap: () => context.go('/deals'),
          child: Container(
            margin: const EdgeInsets.fromLTRB(12, 12, 12, 0),
            padding: const EdgeInsets.fromLTRB(14, 12, 10, 12),
            decoration: card,
            child: Row(children: <Widget>[
              Container(
                width: 40,
                height: 40,
                decoration: const BoxDecoration(gradient: LinearGradient(colors: HlBrand.header), shape: BoxShape.circle),
                child: const Icon(FluentIcons.ticket_diagonal_24_filled, color: Colors.white, size: 20),
              ),
              const SizedBox(width: 12),
              Expanded(
                child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                  Text(coupon.isEmpty ? tr('Apply coupon & offers') : tr('Coupon {code} picked', {'code': coupon}),
                      style: TextStyle(color: c.ink, fontWeight: FontWeight.w800, fontSize: 15)),
                  Text(coupon.isEmpty ? tr('Save more with coupons') : tr('It is applied at checkout'), style: TextStyle(color: c.muted, fontSize: 12.5)),
                ]),
              ),
              Icon(FluentIcons.chevron_right_24_regular, color: c.muted),
            ]),
          ),
        ),
      ),
      // Order together with neighbours (one trip, the delivery fee split).
      Container(
        margin: const EdgeInsets.fromLTRB(12, 12, 12, 0),
        padding: const EdgeInsets.fromLTRB(12, 8, 8, 8),
        decoration: BoxDecoration(color: HlBrand.lavender.withValues(alpha: 0.6), borderRadius: BorderRadius.circular(18)),
        child: Row(children: <Widget>[
          const MascotView(pose: MascotPose.community, size: 52, motion: MascotMotion.still),
          const SizedBox(width: 8),
          Expanded(
            child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
              Text(tr('Order with your society'), style: TextStyle(color: c.ink, fontWeight: FontWeight.w800)),
              Text(tr('One trip for everyone, delivery fee split.'), style: TextStyle(color: c.muted, fontSize: 12)),
            ]),
          ),
          TextButton(onPressed: () => openSocietyCart(context, ref, first.storeId), child: Text(tr('Start'))),
          TextButton(onPressed: () => joinSocietyCart(context), child: Text(tr('Join'))),
        ]),
      ),
      // The bill as far as the cart knows it; fees, taxes and coupons come from the server at checkout.
      Container(
        margin: const EdgeInsets.fromLTRB(12, 12, 12, 0),
        padding: const EdgeInsets.all(14),
        decoration: card,
        child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          Text(tr('Bill summary'), style: TextStyle(color: c.ink, fontWeight: FontWeight.w900, fontSize: 16)),
          const SizedBox(height: 10),
          if (saved > 0) ...<Widget>[
            _BillRow(label: tr('MRP total'), value: formatRupees(subtotal + saved)),
            _BillRow(label: tr('Discount on MRP'), value: '−${formatRupees(saved)}', valueColor: HlBrand.saveGreen),
          ],
          _BillRow(label: tr('Item total'), value: formatRupees(subtotal), strong: true),
          const SizedBox(height: 4),
          Text(tr('At listing prices. Fees, taxes and offers are worked out at checkout.'), style: TextStyle(color: c.muted, fontSize: 12)),
          if (saved > 0) ...<Widget>[
            const SizedBox(height: 10),
            Container(
              padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 9),
              decoration: BoxDecoration(color: const Color(0xFFE6F3FD), borderRadius: BorderRadius.circular(12)),
              child: Row(children: <Widget>[
                const Icon(FluentIcons.sparkle_24_filled, color: HlBrand.sky, size: 18),
                const SizedBox(width: 8),
                Expanded(
                  child: Text(tr('You save {amount} on this order!', {'amount': formatRupees(saved)}),
                      style: const TextStyle(color: HlBrand.indigo, fontWeight: FontWeight.w700, fontSize: 13)),
                ),
              ]),
            ),
          ],
        ]),
      ),
      if (place != null)
        Padding(
          padding: const EdgeInsets.fromLTRB(16, 14, 16, 0),
          child: Row(children: <Widget>[
            const Icon(FluentIcons.location_24_filled, color: HlBrand.sky, size: 18),
            const SizedBox(width: 6),
            Expanded(
              child: Text(tr('Delivering to {place}', {'place': placeLabel(place.label)}),
                  maxLines: 1, overflow: TextOverflow.ellipsis, style: TextStyle(color: c.ink, fontWeight: FontWeight.w700, fontSize: 13.5)),
            ),
          ]),
        ),
      Padding(
        padding: const EdgeInsets.fromLTRB(12, 10, 12, 0),
        child: Semantics(
          button: true,
          label: tr('Checkout'),
          child: Pressable(
            onTap: () => context.push('/checkout/${first.storeId}'),
            child: Container(
              height: 54,
              alignment: Alignment.center,
              decoration: BoxDecoration(
                gradient: const LinearGradient(colors: HlBrand.cta),
                borderRadius: BorderRadius.circular(16),
                boxShadow: <BoxShadow>[BoxShadow(color: ctaGlow.withValues(alpha: 0.55), blurRadius: 14, offset: const Offset(0, 6))],
              ),
              child: Row(mainAxisAlignment: MainAxisAlignment.center, children: <Widget>[
                const Icon(FluentIcons.lock_closed_24_filled, color: onCta, size: 18),
                const SizedBox(width: 8),
                Text('${tr('Checkout')}  •  ${formatRupees(subtotal)}', style: const TextStyle(color: onCta, fontWeight: FontWeight.w900, fontSize: 16)),
              ]),
            ),
          ),
        ),
      ),
      const SizedBox(height: 12),
    ]);
  }
}

/// _BillRow is one line of the bill summary.
class _BillRow extends StatelessWidget {
  const _BillRow({required this.label, required this.value, this.valueColor, this.strong = false});
  final String label;
  final String value;
  final Color? valueColor;
  final bool strong;

  @override
  Widget build(BuildContext context) {
    final HlColors c = context.hl.colors;
    return Padding(
      padding: const EdgeInsets.only(bottom: 6),
      child: Row(children: <Widget>[
        Text(label, style: TextStyle(color: strong ? c.ink : c.ink2, fontWeight: strong ? FontWeight.w900 : FontWeight.w600, fontSize: strong ? 15.5 : 14)),
        const Spacer(),
        Text(value, style: TextStyle(color: valueColor ?? c.ink, fontWeight: strong ? FontWeight.w900 : FontWeight.w700, fontSize: strong ? 16 : 14)),
      ]),
    );
  }
}

/// _Line is one cart line with its stepper and the run-out choice.
class _Line extends ConsumerWidget {
  const _Line({required this.line});
  final BasketLine line;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final HlColors c = context.hl.colors;
    final BasketController basket = ref.read(basketProvider.notifier);
    return Padding(
      padding: const EdgeInsets.only(bottom: 12),
      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
        Row(children: <Widget>[
          Container(
            width: 62,
            height: 62,
            padding: const EdgeInsets.all(4),
            decoration: BoxDecoration(color: HlBrand.lavender, borderRadius: BorderRadius.circular(14)),
            child: ClipRRect(borderRadius: BorderRadius.circular(10), child: MediaById(id: line.imageId, width: 54, height: 54, fit: BoxFit.contain)),
          ),
          const SizedBox(width: 10),
          Expanded(
            child: Pressable(
              onTap: () => context.push('/product/${line.productId}'),
              semanticLabel: line.name,
              child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                Text(line.name, maxLines: 2, overflow: TextOverflow.ellipsis, style: TextStyle(color: c.ink, fontWeight: FontWeight.w700, fontSize: 14)),
                const SizedBox(height: 2),
                Text(line.isPrint ? tr('{qty} pages · {amount} a page', {'qty': line.qty, 'amount': formatRupees(line.pricePaise)}) : line.unitLabel, style: TextStyle(color: c.muted, fontSize: 12)),
              ]),
            ),
          ),
          if (line.isPrint)
            TextButton(onPressed: () => basket.setQty(line.offerId, 0), child: Text(tr('Remove'), style: const TextStyle(color: ctaEnd, fontWeight: FontWeight.w800)))
          else
            _MiniStepper(qty: line.qty, max: line.maxPerOrder, name: line.name, onChanged: (int n) => basket.setQty(line.offerId, n)),
          const SizedBox(width: 10),
          // The price, with the MRP struck under it when the listing price is lower.
          ConstrainedBox(
            constraints: const BoxConstraints(minWidth: 52),
            child: Column(crossAxisAlignment: CrossAxisAlignment.end, children: <Widget>[
              Text(formatRupees(line.pricePaise * line.qty), style: TextStyle(color: c.ink, fontWeight: FontWeight.w900, fontSize: 15)),
              if (line.savedPaise > 0)
                Text(formatRupees(line.mrpPaise * line.qty),
                    semanticsLabel: tr('MRP {amount}', {'amount': formatRupees(line.mrpPaise * line.qty)}),
                    style: TextStyle(color: c.muted, fontSize: 12, decoration: TextDecoration.lineThrough)),
            ]),
          ),
        ]),
        const SizedBox(height: 6),
        if (line.isPrint)
          Row(children: <Widget>[
            Expanded(child: Text(line.printSummary, style: TextStyle(color: c.muted, fontSize: 12))),
            if ((line.printJobId ?? '').isNotEmpty)
              Consumer(
                builder: (BuildContext cx, WidgetRef ref, Widget? _) => TextButton(
                  onPressed: () => showPrintJob(cx, ref, line.printJobId!),
                  child: Text(tr('Check files'), style: const TextStyle(color: ctaEnd, fontWeight: FontWeight.w800)),
                ),
              ),
          ])
        else
          Wrap(spacing: 6, runSpacing: 4, crossAxisAlignment: WrapCrossAlignment.center, children: <Widget>[
            Text(tr('If it runs out:'), style: TextStyle(color: c.muted, fontSize: 12)),
            for (final MapEntry<String, String> e in substitutionChoices.entries)
              ChoiceChip(
                label: Text(e.value,
                    style: TextStyle(fontSize: 12, fontWeight: FontWeight.w700, color: line.substitution == e.key ? ctaEnd : context.hl.colors.ink2)),
                visualDensity: VisualDensity.compact,
                selected: line.substitution == e.key,
                selectedColor: HlBrand.lavender,
                checkmarkColor: ctaEnd,
                backgroundColor: context.hl.colors.surface,
                side: BorderSide(color: line.substitution == e.key ? ctaEnd : HlBrand.lavenderLine),
                onSelected: (_) => basket.setSubstitution(line.offerId, e.key),
              ),
          ]),
      ]),
    );
  }
}

class _MiniStepper extends StatelessWidget {
  const _MiniStepper({required this.qty, required this.max, required this.name, required this.onChanged});
  final int qty;
  final int max;
  final String name;
  final ValueChanged<int> onChanged;

  @override
  Widget build(BuildContext context) => Container(
        height: 36,
        decoration: BoxDecoration(gradient: const LinearGradient(colors: HlBrand.cta), borderRadius: BorderRadius.circular(12)),
        child: Row(mainAxisSize: MainAxisSize.min, children: <Widget>[
          IconButton(
            tooltip: tr('Remove one {name}', {'name': name}),
            visualDensity: VisualDensity.compact,
            onPressed: () => onChanged(qty - 1),
            icon: Icon(qty == 1 ? FluentIcons.delete_24_regular : FluentIcons.subtract_24_regular, color: onCta, size: 16),
          ),
          Text('$qty', style: const TextStyle(color: onCta, fontWeight: FontWeight.w900)),
          IconButton(
            tooltip: tr('Add one more {name}', {'name': name}),
            visualDensity: VisualDensity.compact,
            onPressed: qty >= max ? null : () => onChanged(qty + 1),
            icon: Icon(FluentIcons.add_24_filled, color: qty >= max ? onCta.withValues(alpha: 0.4) : onCta, size: 16),
          ),
        ]),
      );
}
