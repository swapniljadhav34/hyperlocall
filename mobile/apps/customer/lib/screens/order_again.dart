// Order Again: the products this customer has had delivered before, three to a row with ADD, so a
// usual order is a few taps. The list is the server's buy_again rule (orders delivered to this
// account, items still sold near the place); signed-out or first-time customers get a friendly
// empty page that leads back to shopping.

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import '../shell.dart';
import '../state.dart';
import '../ui/common.dart';
import '../ui/sdui_scope.dart';

/// OrderAgainScreen is the Order Again tab.
class OrderAgainScreen extends ConsumerWidget {
  /// Creates the tab.
  const OrderAgainScreen({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) => const SduiScope(child: _Body());
}

class _Body extends ConsumerStatefulWidget {
  const _Body();

  @override
  ConsumerState<_Body> createState() => _BodyState();
}

class _BodyState extends ConsumerState<_Body> {
  Future<Hydration>? _items;
  SduiPlace? _at;

  static const Map<String, dynamic> _ref = <String, dynamic>{'kind': 'dynamic', 'rule': 'buy_again', 'limit': 40};

  Future<Hydration> _load(SduiHost host) => host.repo.hydrate(_ref, host.place, tenantScope: host.tenantScope);

  @override
  Widget build(BuildContext context) {
    final HlColors c = context.hl.colors;
    final SduiHost host = SduiHost.of(context);
    final bool signedIn = ref.read(servicesProvider).signedIn;
    if (signedIn && (_items == null || _at != host.place)) {
      _at = host.place;
      _items = _load(host);
    }
    // Delivered orders change what belongs here: refresh when the order list changes.
    ref.listen(myOrdersProvider, (Object? _, Object? _) {
      host.repo.forgetHydrated();
      setState(() => _items = _load(host));
    });
    final double top = MediaQuery.paddingOf(context).top;
    return Scaffold(
      backgroundColor: c.canvas,
      body: RefreshIndicator(
        color: ctaEnd,
        onRefresh: () async {
          host.repo.forgetHydrated();
          final Future<Hydration> f = _load(host);
          setState(() => _items = f);
          await f.catchError((Object _) => const Hydration());
        },
        child: CustomScrollView(slivers: <Widget>[
          SliverToBoxAdapter(
            child: Container(
              padding: EdgeInsets.fromLTRB(16, top + 14, 12, 14),
              decoration: BoxDecoration(color: c.surface, border: Border(bottom: BorderSide(color: c.hairline))),
              child: Row(children: <Widget>[
                Expanded(
                  child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                    Semantics(header: true, child: Text(tr('Order Again'), style: TextStyle(color: c.ink, fontSize: 22, fontWeight: FontWeight.w900, letterSpacing: -0.4))),
                    const SizedBox(height: 2),
                    Text(tr('Your usuals, one tap away.'), style: TextStyle(color: c.muted, fontSize: 13)),
                  ]),
                ),
                const MascotView(pose: MascotPose.orderHistory, size: 64, motion: MascotMotion.float),
              ]),
            ),
          ),
          if (!signedIn)
            SliverToBoxAdapter(child: _empty(context, tr('Sign in to see what you ordered before.'), tr('Sign in'), () => context.push('/signin')))
          else
            SliverToBoxAdapter(
              child: FutureBuilder<Hydration>(
                future: _items,
                builder: (BuildContext context, AsyncSnapshot<Hydration> snap) {
                  if (snap.connectionState != ConnectionState.done) {
                    return const Padding(padding: EdgeInsets.all(16), child: ListSkeleton());
                  }
                  if (snap.hasError) {
                    return _empty(context, errorText(snap.error!), tr('Try again'), () {
                      host.repo.forgetHydrated();
                      setState(() => _items = _load(host));
                    });
                  }
                  final List<ProductCard> cards = snap.data?.products ?? const <ProductCard>[];
                  if (cards.isEmpty) {
                    return _empty(context, tr('Things you order will show up here, ready to add again.'), tr('Start shopping'), () => context.go('/home'));
                  }
                  return Padding(
                    padding: const EdgeInsets.fromLTRB(12, 14, 12, 0),
                    child: LayoutBuilder(builder: (BuildContext context, BoxConstraints box) {
                      final int cols = box.maxWidth > 560 ? 4 : 3;
                      const double gap = 10;
                      final double w = (box.maxWidth - gap * (cols - 1)) / cols;
                      return Wrap(spacing: gap, runSpacing: 18, children: <Widget>[for (final ProductCard p in cards) ProductTile(card: p, width: w)]);
                    }),
                  );
                },
              ),
            ),
          SliverToBoxAdapter(child: SizedBox(height: dockClearance(context) + 64)),
        ]),
      ),
    );
  }

  Widget _empty(BuildContext context, String text, String action, VoidCallback onAction) => Padding(
        padding: const EdgeInsets.only(top: 48),
        child: StateMessage(lottieKey: 'cust.basket.empty', title: text, action: action, onAction: onAction),
      );
}
