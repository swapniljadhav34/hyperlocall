// Charges: what this shop pays HyperLocall (commission, fixed fee, token fee) and what its
// customers are charged (delivery, platform and small-cart fee), from GET /v1/partner/terms.
// Read-only: only HyperLocall sets a shop's terms. "Your deal" marks a value set just for this shop.

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:hl_kit/hl_kit.dart';

import '../router.dart';
import '../state.dart';

/// chargesProvider is the signed-in store's charges.
final FutureProvider<Map<String, dynamic>> chargesProvider = FutureProvider.autoDispose<Map<String, dynamic>>((Ref ref) async {
  final Map<String, dynamic> out = await ref.watch(apiProvider).get('/v1/partner/terms');
  return asMap(out['charges']);
});

/// ChargesScreen shows the shop's commission and fees.
class ChargesScreen extends ConsumerWidget {
  /// Creates the page.
  const ChargesScreen({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final HlThemeData t = context.hl;
    return HlPage(
      title: tr('Charges'),
      onBack: () => goBack(context, 'charges'),
      body: HlLoaded<Map<String, dynamic>>(
        future: ref.watch(chargesProvider.future),
        onRetry: () => ref.invalidate(chargesProvider),
        builder: (BuildContext c, Map<String, dynamic> ch) {
          final Set<String> own = chargeOwn(ch);
          final Map<String, dynamic> tiers = asMap(ch['tier_commission_bp']);
          final List<Map<String, dynamic>> delivery = asMapList(ch['delivery']);
          final Map<String, dynamic> small = asMap(ch['small_cart_fee']);
          return RefreshIndicator(
            onRefresh: () => ref.refresh(chargesProvider.future),
            child: ListView(
              padding: EdgeInsets.fromLTRB(t.space.lg, 0, t.space.lg, t.space.xxl),
              children: <Widget>[
                _Section(
                  key: const ValueKey<String>('charges-you-pay'),
                  icon: FluentIcons.building_shop_24_regular,
                  title: tr('What you pay HyperLocall'),
                  children: <Widget>[
                    HlTermRow(label: tr('Commission on goods'), value: chargePercent(asInt(ch['commission_bp'])), own: own.contains('commission')),
                    if (tiers.isNotEmpty)
                      HlTermRow(
                        label: tr('Commission by delivery speed'),
                        value: tiers.entries.map((MapEntry<String, dynamic> e) => '${chargeTier(e.key)} ${chargePercent(asInt(e.value))}').join(' · '),
                        own: own.contains('tier_commission'),
                      ),
                    HlTermRow(label: tr('Fixed fee per order'), value: formatRupees(asInt(ch['fixed_per_order_paise'])), own: own.contains('fixed_fee')),
                    HlTermRow(label: tr('Token fee by order value'), value: chargeValueBands(asMapList(ch['token_fee'])), own: own.contains('token_fee')),
                  ],
                ),
                SizedBox(height: t.space.md),
                _Section(
                  key: const ValueKey<String>('charges-customers-pay'),
                  icon: FluentIcons.person_24_regular,
                  title: tr('What your customers pay'),
                  children: <Widget>[
                    if (delivery.isEmpty) HlTermRow(label: tr('Delivery fee'), value: tr('No fee'), own: own.contains('delivery')),
                    for (final Map<String, dynamic> d in delivery)
                      HlTermRow(
                        label: tr('Delivery fee · {speed}', {'speed': chargeTier(asString(d['tier']), asString(d['label']))}),
                        value: chargeFormula(asMap(d['formula'])),
                        own: own.contains('delivery'),
                      ),
                    HlTermRow(label: tr('Platform fee'), value: ch['platform_fee'] == null ? tr('No fee') : chargeFormula(asMap(ch['platform_fee'])), own: own.contains('platform_fee')),
                    HlTermRow(
                      label: tr('Small-cart fee'),
                      value: small.isEmpty ? tr('No fee') : tr('{fee} when items total {amount} or less', {'fee': chargeFormula(small), 'amount': formatRupees(asInt(ch['small_cart_below_paise']))}),
                      own: own.contains('small_cart'),
                    ),
                  ],
                ),
                SizedBox(height: t.space.md),
                Text(tr('Only HyperLocall can change these. If something looks wrong, ask support.'), style: t.type.caption, textAlign: TextAlign.center),
              ],
            ),
          );
        },
      ),
    );
  }
}

/// _Section is a white card with a title and its rows.
class _Section extends StatelessWidget {
  const _Section({super.key, required this.icon, required this.title, required this.children});

  final IconData icon;
  final String title;
  final List<Widget> children;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return HlCard(
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: <Widget>[
          Row(children: <Widget>[
            Icon(icon, color: HlBrand.violet),
            SizedBox(width: t.space.sm),
            Expanded(child: Text(title, style: t.type.heading)),
          ]),
          SizedBox(height: t.space.sm),
          ...children,
        ],
      ),
    );
  }
}
