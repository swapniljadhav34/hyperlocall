// Your pay: what this pilot earns per delivery and the token fee they pay, from GET /v1/pilot/terms.
// Read-only: only HyperLocall sets a pilot's terms. "Your deal" marks a value set just for this pilot.

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:hl_kit/hl_kit.dart';

import '../state.dart';

/// payTermsProvider is the signed-in pilot's pay and token fee.
final FutureProvider<Map<String, dynamic>> payTermsProvider = FutureProvider<Map<String, dynamic>>((Ref ref) async {
  final Map<String, dynamic> out = await ref.watch(apiProvider).get('/v1/pilot/terms');
  return asMap(out['charges']);
});

/// PayTermsSection is the Money tab's "Your pay" card.
class PayTermsSection extends ConsumerWidget {
  /// Creates the section.
  const PayTermsSection({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final HlThemeData t = context.hl;
    return ref.watch(payTermsProvider).when(
          loading: () => const SkeletonBox(height: 200),
          error: (Object e, _) => HlErrorMessage(error: e, onRetry: () => ref.invalidate(payTermsProvider)),
          data: (Map<String, dynamic> c) {
            final Set<String> own = chargeOwn(c);
            final Map<String, dynamic> pay = asMap(c['pay']);
            final Map<String, dynamic> fee = asMap(c['token_fee']);
            return HlCard(
              key: const ValueKey<String>('pay-terms'),
              child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
                Row(children: <Widget>[
                  Icon(FluentIcons.money_24_regular, color: HlBrand.violet),
                  SizedBox(width: t.space.sm),
                  Expanded(child: Text(tr('Your pay'), style: t.type.heading)),
                ]),
                SizedBox(height: t.space.sm),
                HlTermRow(label: tr('Base pay per delivery'), value: formatRupees(asInt(pay['base_paise'])), own: own.contains('base')),
                HlTermRow(label: tr('Base pay covers the first'), value: chargeKm(asInt(pay['free_distance_m'])), own: own.contains('free_distance')),
                HlTermRow(label: tr('Each km after that'), value: formatRupees(asInt(pay['per_km_paise'])), own: own.contains('per_km')),
                HlTermRow(label: tr('Each extra stop'), value: formatRupees(asInt(pay['per_extra_stop_paise'])), own: own.contains('extra_stop')),
                HlTermRow(label: tr('Route bonus'), value: formatRupees(asInt(pay['route_bonus_paise'])), own: own.contains('route_bonus')),
                HlTermRow(
                  label: tr('Rain bonus · high-demand bonus'),
                  value: '${formatRupees(asInt(c['rain_bonus_paise']))} · ${formatRupees(asInt(c['surge_bonus_paise']))}',
                ),
                const Divider(),
                HlTermRow(
                  label: tr('Token fee you pay per job'),
                  value: chargeDistance(asMapList(fee['slabs']), asInt(fee['per_extra_km_paise'])),
                  own: own.contains('token_fee'),
                ),
                SizedBox(height: t.space.xs),
                Text(tr('Tips are all yours. Only HyperLocall can change these rates.'), style: t.type.caption),
              ]),
            );
          },
        );
  }
}
