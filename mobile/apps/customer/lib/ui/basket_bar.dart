// The floating cart pill: it pops up from the bottom as soon as something is in the basket, with
// the mascot, the item pictures stacked, "View cart", the count and the listing-price figure. The
// real bill is always the server's, shown at checkout.

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import '../state.dart';
import 'look.dart';

/// CartBar shows the cart bar when the basket has items ([storeId] limits it to one store).
/// [aboveDock] places it over the shell's bottom bar.
class CartBar extends ConsumerWidget {
  /// Creates the bar.
  const CartBar({super.key, this.storeId, this.aboveDock = false});

  /// storeId, when set, counts only that store's lines and opens its checkout.
  final String? storeId;

  /// aboveDock is true inside the shell (the bottom bar is under it).
  final bool aboveDock;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final List<BasketLine> lines = ref.watch(basketProvider).where((BasketLine l) => storeId == null || l.storeId == storeId).toList();
    final int items = lines.fold(0, (int n, BasketLine l) => n + (l.isPrint ? 1 : l.qty));
    final int subtotal = lines.fold(0, (int n, BasketLine l) => n + l.pricePaise * l.qty);
    final int saved = lines.fold(0, (int n, BasketLine l) => n + l.savedPaise);
    // Over the shell the bottom bar already clears the system inset; on full pages leave it here.
    final double bottom = aboveDock ? 10 : MediaQuery.paddingOf(context).bottom + 12;
    final String count = items == 1 ? tr('1 item') : tr('{n} items', {'n': items});
    return AnimatedSwitcher(
      duration: const Duration(milliseconds: 320),
      switchInCurve: Curves.easeOutBack,
      transitionBuilder: (Widget c, Animation<double> a) => SlideTransition(position: Tween<Offset>(begin: const Offset(0, 1.4), end: Offset.zero).animate(a), child: c),
      child: items == 0
          ? const SizedBox.shrink()
          : Padding(
              key: const ValueKey<String>('cart-bar'),
              padding: EdgeInsets.fromLTRB(16, 0, 16, bottom),
              child: Center(
                child: Semantics(
                  button: true,
                  label: tr('View cart, {count}, {total}', {'count': count, 'total': formatRupees(subtotal)}),
                  child: Pressable(
                    onTap: () => storeId == null ? context.push('/basket') : context.push('/checkout/$storeId'),
                    // A wide bar: our mascot pushing the trolley, the item pictures, the count with the
                    // listing total and the saving, and a white "View cart" button.
                    child: Container(
                      height: 58,
                      constraints: const BoxConstraints(maxWidth: 520),
                      padding: const EdgeInsets.fromLTRB(4, 4, 6, 4),
                      decoration: BoxDecoration(
                        gradient: const LinearGradient(colors: HlBrand.cta),
                        borderRadius: BorderRadius.circular(18),
                        boxShadow: <BoxShadow>[BoxShadow(color: ctaGlow.withValues(alpha: 0.55), blurRadius: 16, offset: const Offset(0, 6))],
                      ),
                      child: Row(children: <Widget>[
                        const MascotView(pose: MascotPose.cartCheckout, size: 48, motion: MascotMotion.bounce),
                        _Thumbs(lines: lines),
                        const SizedBox(width: 8),
                        Expanded(
                          child: Column(crossAxisAlignment: CrossAxisAlignment.start, mainAxisAlignment: MainAxisAlignment.center, children: <Widget>[
                            TweenAnimationBuilder<double>(
                              tween: Tween<double>(begin: 1.25, end: 1),
                              key: ValueKey<int>(items),
                              duration: const Duration(milliseconds: 300),
                              curve: Curves.easeOutBack,
                              builder: (BuildContext context, double s, Widget? child) => Transform.scale(scale: s, alignment: Alignment.centerLeft, child: child),
                              child: Text('$count · ${formatRupees(subtotal)}', maxLines: 1, overflow: TextOverflow.ellipsis,
                                  style: const TextStyle(color: onCta, fontWeight: FontWeight.w900, fontSize: 15)),
                            ),
                            if (saved > 0)
                              Text(tr('Saved {amount}', {'amount': formatRupees(saved)}), maxLines: 1, overflow: TextOverflow.ellipsis,
                                  style: TextStyle(color: onCta.withValues(alpha: 0.9), fontSize: 12, fontWeight: FontWeight.w700)),
                          ]),
                        ),
                        const SizedBox(width: 8),
                        // "View cart" on a white button, as the bar's one clear action.
                        Container(
                          height: 42,
                          padding: const EdgeInsets.symmetric(horizontal: 14),
                          decoration: BoxDecoration(color: Colors.white, borderRadius: BorderRadius.circular(13)),
                          child: Row(mainAxisSize: MainAxisSize.min, children: <Widget>[
                            Text(storeId == null ? tr('View cart') : tr('Checkout'), style: const TextStyle(color: HlBrand.indigo, fontWeight: FontWeight.w900, fontSize: 14.5)),
                            const SizedBox(width: 4),
                            const Icon(FluentIcons.arrow_right_24_filled, color: HlBrand.indigo, size: 18),
                          ]),
                        ),
                      ]),
                    ),
                  ),
                ),
              ),
            ),
    );
  }
}

class _Thumbs extends StatelessWidget {
  const _Thumbs({required this.lines});
  final List<BasketLine> lines;

  @override
  Widget build(BuildContext context) {
    final List<BasketLine> show = lines.take(3).toList();
    return SizedBox(
      width: 30.0 + (show.length - 1) * 18,
      height: 36,
      child: Stack(children: <Widget>[
        for (int i = 0; i < show.length; i++)
          Positioned(
            left: i * 18.0,
            child: Container(
              width: 34,
              height: 34,
              padding: const EdgeInsets.all(2),
              decoration: BoxDecoration(color: Colors.white, borderRadius: BorderRadius.circular(10), border: Border.all(color: ctaEnd, width: 1.5)),
              child: ClipRRect(borderRadius: BorderRadius.circular(8), child: MediaById(id: show[i].imageId, width: 30, height: 30)),
            ),
          ),
      ]),
    );
  }
}
