// Terms rows: how the partner and pilot apps show a shop's or pilot's own pricing and commission
// (from GET /v1/partner/terms and GET /v1/pilot/terms). Amounts come from the server in paise and
// basis points; these helpers only format them.

import 'package:flutter/material.dart';

import '../api/api_client.dart';
import '../core/money.dart';
import '../i18n/strings.dart';
import '../theme/hl_theme.dart';
import 'cards.dart';

/// chargePercent formats basis points as a percent (1250 → 12.5%).
String chargePercent(int bp) => '${(bp / 100).toStringAsFixed(bp % 100 == 0 ? 0 : (bp % 10 == 0 ? 1 : 2))}%';

/// chargeKm formats metres as km (2500 → 2.5 km).
String chargeKm(int m) => '${(m / 1000).toString().replaceFirst(RegExp(r'\.0$'), '')} km';

/// chargeTier names a delivery tier ("" = every delivery speed); a server label wins.
String chargeTier(String tier, [String label = '']) {
  if (label.isNotEmpty) {
    return label;
  }
  return switch (tier) {
    'instant' => tr('Instant'),
    'h1' => tr('Within 1 hour'),
    'h4' => tr('Within 4 hours'),
    'same_day' => tr('Same day'),
    'scheduled' => tr('Scheduled'),
    _ => tr('Every delivery speed'),
  };
}

/// chargeDistance lists distance bands: "up to 2 km ₹20 · up to 4 km ₹30 · then ₹5 per km".
String chargeDistance(List<Map<String, dynamic>> slabs, int perExtraKm) {
  if (slabs.isEmpty) {
    return tr('No fee');
  }
  final List<String> parts = <String>[
    for (final Map<String, dynamic> s in slabs) tr('up to {km} {fee}', {'km': chargeKm(asInt(s['up_to_m'])), 'fee': formatRupees(asInt(s['fee_paise']))}),
    if (perExtraKm > 0) tr('then {fee} per km', {'fee': formatRupees(perExtraKm)}),
  ];
  return parts.join(' · ');
}

/// chargeFormula describes a fee formula (flat, percent or distance bands, with free-above).
String chargeFormula(Map<String, dynamic> f) {
  final String text = switch (asString(f['kind'])) {
    'flat' => formatRupees(asInt(f['flat_paise'])),
    'percent' => tr('{pct} of items', {'pct': chargePercent(asInt(f['percent_bp']))}),
    'distance_slabs' => chargeDistance(asMapList(f['slabs']), asInt(f['per_extra_km_paise'])),
    _ => tr('No fee'),
  };
  final int free = asInt(f['free_above_cart_paise']);
  return free > 0 ? '$text · ${tr('free from {amount}', {'amount': formatRupees(free)})}' : text;
}

/// chargeValueBands lists token fee bands by order value: "up to ₹199: ₹4 · above: ₹18".
String chargeValueBands(List<Map<String, dynamic>> slabs) {
  if (slabs.isEmpty) {
    return tr('No fee');
  }
  return slabs
      .map((Map<String, dynamic> s) => asInt(s['up_to_paise']) == 0
          ? tr('above: {fee}', {'fee': formatRupees(asInt(s['fee_paise']))})
          : tr('up to {value}: {fee}', {'value': formatRupees(asInt(s['up_to_paise'])), 'fee': formatRupees(asInt(s['fee_paise']))}))
      .join(' · ');
}

/// chargeOwn reads the server's "own" list (fields set just for this shop or pilot).
Set<String> chargeOwn(Map<String, dynamic> charges) {
  final Object? own = charges['own'];
  return own is List ? own.map((Object? e) => asString(e)).toSet() : <String>{};
}

/// HlTermRow is one line of terms: what it is, the value, and a pill when it is a personal deal.
class HlTermRow extends StatelessWidget {
  /// Creates a row.
  const HlTermRow({super.key, required this.label, required this.value, this.own = false});

  /// label says what the charge is.
  final String label;

  /// value is the formatted amount.
  final String value;

  /// own marks a value set just for this shop or pilot (others are the standard rate).
  final bool own;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return Padding(
      padding: EdgeInsets.symmetric(vertical: t.space.xs),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Row(
            children: <Widget>[
              Expanded(child: Text(label, style: t.type.label)),
              StatusPill(text: own ? tr('Your deal') : tr('Standard'), colour: own ? t.colors.accent : t.colors.muted),
            ],
          ),
          SizedBox(height: t.space.xs / 2),
          Text(value, style: t.type.body),
        ],
      ),
    );
  }
}
