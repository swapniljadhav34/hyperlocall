// Terms: one shop's or one pilot's own pricing and commission, shown and edited on that shop's or
// pilot's page (bands are typed as table rows, never as "2=20, 4=30"). Each row says whether the value is the shop's or pilot's own or the platform default
// from Pricing & commission. Saving needs a reason and is logged.

import 'dart:async';

import 'package:flutter/material.dart';
import 'package:hl_kit/hl_kit.dart';

import '../api.dart';
import '../ui.dart';
import 'resource.dart';

/// percentText formats basis points as a percent (1250 → 12.5%).
String percentText(int bp) => '${(bp / 100).toStringAsFixed(bp % 100 == 0 ? 0 : (bp % 10 == 0 ? 1 : 2))}%';

/// kmText formats metres as km (2500 → 2.5 km).
String kmText(int m) => '${(m / 1000).toString().replaceFirst(RegExp(r'\.0$'), '')} km';

/// tierName is a delivery tier's name for people.
String tierName(String tier, [String label = '']) {
  if (label.isNotEmpty) {
    return label;
  }
  const Map<String, String> names = <String, String>{'instant': 'Instant', 'h1': 'Within 1 hour', 'h4': 'Within 4 hours', 'same_day': 'Same day', 'scheduled': 'Scheduled'};
  return names[tier] ?? (tier.isEmpty ? 'Every delivery speed' : words(tier));
}

/// distanceText lists distance bands: "up to 2 km ₹20 · up to 4 km ₹30 · then ₹5 per km".
String distanceText(List<Map<String, dynamic>> slabs, int perExtraKm) {
  if (slabs.isEmpty) {
    return 'None';
  }
  final List<String> parts = slabs.map((Map<String, dynamic> s) => 'up to ${kmText(asInt(s['up_to_m']))} ${rupees(asInt(s['fee_paise']))}').toList();
  if (perExtraKm > 0) {
    parts.add('then ${rupees(perExtraKm)} per km');
  }
  return parts.join(' · ');
}

/// formulaText describes a fee formula from the server.
String formulaText(Map<String, dynamic> f) {
  final String text = switch (asString(f['kind'])) {
    'flat' => rupees(asInt(f['flat_paise'])),
    'percent' => '${percentText(asInt(f['percent_bp']))} of items',
    'distance_slabs' => distanceText(asMapList(f['slabs']), asInt(f['per_extra_km_paise'])),
    _ => 'None',
  };
  final int free = asInt(f['free_above_cart_paise']);
  return free > 0 ? '$text · free from ${rupees(free)}' : text;
}

/// valueSlabsText lists token fee bands by item value: "up to ₹199: ₹4 · above: ₹18".
String valueSlabsText(List<Map<String, dynamic>> slabs) {
  if (slabs.isEmpty) {
    return 'None';
  }
  return slabs
      .map((Map<String, dynamic> s) => asInt(s['up_to_paise']) == 0 ? 'above: ${rupees(asInt(s['fee_paise']))}' : 'up to ${rupees(asInt(s['up_to_paise']))}: ${rupees(asInt(s['fee_paise']))}')
      .join(' · ');
}

/// _TermRow is one line of a terms card: what it is, the value and whose value it is.
class _TermRow extends StatelessWidget {
  const _TermRow({required this.label, required this.value, required this.own, this.ownLabel = 'This shop'});

  final String label;
  final String value;
  final bool own;
  final String ownLabel;

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    return Padding(
      padding: EdgeInsets.symmetric(vertical: hl.space.xs),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          SizedBox(width: 260, child: Text(label, style: hl.type.label)),
          Expanded(child: Text(value, style: hl.type.body)),
          SizedBox(width: hl.space.sm),
          Pill(text: own ? ownLabel : 'Default', colour: own ? hl.colors.accent : hl.colors.muted),
        ],
      ),
    );
  }
}

/// _TermsFrame is the card around a terms list: title, edit buttons and the rows.
class _TermsFrame extends StatelessWidget {
  const _TermsFrame({required this.title, required this.note, required this.actions, required this.child});

  final String title;
  final String note;
  final List<Widget> actions;
  final Widget child;

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    return Panel(
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Row(
            children: <Widget>[
              Icon(FluentIcons.money_24_regular, color: hl.colors.accent),
              SizedBox(width: hl.space.sm),
              Expanded(child: Text(title, style: hl.type.heading)),
              ...actions,
            ],
          ),
          Text(note, style: hl.type.caption),
          SizedBox(height: hl.space.sm),
          child,
        ],
      ),
    );
  }
}

/// StoreTermsCard shows one shop's commission and charges on its page, with an editor for finance.
class StoreTermsCard extends StatefulWidget {
  /// Creates the card.
  const StoreTermsCard({super.key, required this.api, required this.storeId, required this.storeName, required this.canEdit});

  /// api calls the server.
  final AdminApi api;

  /// storeId and storeName say which shop.
  final String storeId;
  final String storeName;

  /// canEdit shows the edit button (owner and finance).
  final bool canEdit;

  @override
  State<StoreTermsCard> createState() => _StoreTermsCardState();
}

class _StoreTermsCardState extends State<StoreTermsCard> {
  Map<String, dynamic>? _data;
  Object? _error;

  @override
  void initState() {
    super.initState();
    unawaited(_load());
  }

  Future<void> _load() async {
    try {
      final Map<String, dynamic> d = await widget.api.get('/v1/admin/stores/${widget.storeId}/terms');
      if (mounted) {
        setState(() {
          _data = d;
          _error = null;
        });
      }
    } on Object catch (e) {
      if (mounted) {
        setState(() => _error = e);
      }
    }
  }

  /// _edit asks for the shop's own values; an empty box goes back to the platform default.
  Future<void> _edit() async {
    final Map<String, dynamic> t = asMap(_data?['terms']);
    final Map<String, dynamic> d = asMap(t['delivery']);
    final Map<String, dynamic> tiers = asMap(t['tier_commission_bp']);
    const Map<String, String> speeds = <String, String>{'instant': 'Instant', 'h1': 'Within 1 hour', 'h4': 'Within 4 hours', 'same_day': 'Same day', 'scheduled': 'Scheduled'};
    final Map<String, dynamic>? v = await askForm(
      context,
      title: 'Pricing & commission for ${widget.storeName}',
      note: 'Leave a box empty to use the platform default (shown on the card). New carts at this shop use what you save; placed orders keep their bill.',
      confirm: 'Save',
      fields: <Field>[
        Field('commission_bp', 'Commission on goods', kind: FieldKind.percent, who: Pays.shopToUs, initial: t['commission_bp'], example: '8', hint: 'HyperLocall\'s share of the goods value. At most 50%.'),
        for (final MapEntry<String, String> e in speeds.entries)
          Field('tier_${e.key}', 'Commission for ${e.value} orders (optional)', kind: FieldKind.percent, who: Pays.shopToUs, initial: tiers[e.key], example: '10', hint: e.key == 'instant' ? 'Only if this speed should differ from the commission above.' : null),
        Field('fixed_fee', 'Fixed fee per order', kind: FieldKind.rupees, who: Pays.shopToUs, initial: t['fixed_per_order_paise'], example: '5'),
        Field(
          'token_fee',
          'Token fee by order value',
          kind: FieldKind.rows,
          who: Pays.shopToUs,
          initial: asMapList(_data?['token_fee']),
          columns: const <RowCol>[RowCol('up_to_paise', 'Order value up to', RowUnit.rupees, example: '199'), RowCol('fee_paise', 'Fee', RowUnit.rupees, example: '4')],
          hint: 'One row per band, smallest first. For the last band ("and above") write 0 as the value. e.g. up to ₹199 → ₹4, up to ₹499 → ₹8, 0 → ₹18.',
        ),
        Field(
          'delivery',
          'Delivery fee by distance',
          kind: FieldKind.rows,
          who: Pays.customerToPilot,
          initial: asMapList(d['slabs']),
          columns: const <RowCol>[RowCol('up_to_m', 'Up to', RowUnit.km, example: '2'), RowCol('fee_paise', 'Fee', RowUnit.rupees, example: '20')],
          hint: 'One row per distance band, nearest first. e.g. up to 2 km → ₹20, up to 4 km → ₹30. Same for every delivery speed.',
        ),
        Field('per_extra_km', 'Each km after the last band', kind: FieldKind.rupees, who: Pays.customerToPilot, initial: d.isEmpty ? null : d['per_extra_km_paise'], example: '8'),
        Field('free_above', 'Free delivery when items total at least', kind: FieldKind.rupees, who: 'Customer pays no delivery fee from this amount', initial: d.isEmpty ? null : d['free_above_cart_paise'], example: '499', hint: 'Leave empty for never free.'),
        Field('platform_fee', 'Platform fee per order', kind: FieldKind.rupees, who: Pays.customerToUs, initial: t['platform_fee_paise'], example: '4', hint: 'Write 0 for no platform fee.'),
        Field('small_cart_fee', 'Small-cart fee', kind: FieldKind.rupees, who: Pays.customerToUs, initial: t['small_cart_fee_paise'], example: '15', hint: 'Fill both small-cart boxes, or neither.'),
        Field('small_cart_below', 'Charge it when items total is up to', kind: FieldKind.rupees, who: 'Rule: small-cart fee applies up to this amount', initial: t['small_cart_below_paise'], example: '99'),
        const Field('reason', 'Why are you changing this?', kind: FieldKind.multiline, required: true, example: 'New partner deal signed on 18 Dec'),
      ],
    );
    if (v == null || !mounted) {
      return;
    }
    final Map<String, int> tierBP = <String, int>{
      for (final String k in speeds.keys)
        if (v['tier_$k'] != null) k: v['tier_$k'] as int,
    };
    final List<Map<String, Object?>> tokenFee = (v['token_fee'] as List<Object>)
        .cast<Map<String, num>>()
        .map((Map<String, num> r) => <String, Object?>{'up_to_paise': r['up_to_paise']!.round(), 'fee_paise': r['fee_paise']!.round()})
        .toList();
    final List<Map<String, Object?>> bands = (v['delivery'] as List<Object>)
        .cast<Map<String, num>>()
        .map((Map<String, num> r) => <String, Object?>{'up_to_m': r['up_to_m']!.round(), 'fee_paise': r['fee_paise']!.round()})
        .toList();
    final Map<String, dynamic> terms = <String, dynamic>{
      'commission_bp': v['commission_bp'],
      if (tierBP.isNotEmpty) 'tier_commission_bp': tierBP,
      'fixed_per_order_paise': v['fixed_fee'],
      'delivery': bands.isEmpty ? null : <String, dynamic>{'slabs': bands, 'per_extra_km_paise': v['per_extra_km'] ?? 0, 'free_above_cart_paise': v['free_above'] ?? 0},
      'platform_fee_paise': v['platform_fee'],
      'small_cart_fee_paise': v['small_cart_fee'],
      'small_cart_below_paise': v['small_cart_below'],
    };
    final Map<String, dynamic> body = <String, dynamic>{'terms': terms, 'token_fee': tokenFee, 'reason': v['reason']};
    if (await act(context, () => widget.api.put('/v1/admin/stores/${widget.storeId}/terms', body: body), done: 'Saved. New carts at this shop use it.')) {
      await _load();
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    final Map<String, dynamic> c = asMap(_data?['charges']);
    final Set<String> own = (c['own'] is List ? (c['own'] as List<Object?>) : const <Object?>[]).map((Object? e) => asString(e)).toSet();
    final Map<String, dynamic> tiers = asMap(c['tier_commission_bp']);
    final List<Map<String, dynamic>> delivery = asMapList(c['delivery']);
    final Map<String, dynamic> small = asMap(c['small_cart_fee']);
    return _TermsFrame(
      title: 'Pricing & commission',
      note: 'What this shop pays and what its customers are charged.',
      actions: <Widget>[if (widget.canEdit && _data != null) TextButton.icon(onPressed: _edit, icon: const Icon(FluentIcons.edit_24_regular, size: 18), label: const Text('Edit'))],
      child: _error != null
          ? ErrorPanel(error: _error!, onRetry: _load)
          : _data == null
          ? Padding(
              padding: EdgeInsets.all(hl.space.md),
              child: const Center(child: CircularProgressIndicator()),
            )
          : Column(
              children: <Widget>[
                _TermRow(label: 'Commission · shop → HyperLocall', value: percentText(asInt(c['commission_bp'])), own: own.contains('commission')),
                if (tiers.isNotEmpty)
                  _TermRow(
                    label: 'Commission by speed · shop → HyperLocall',
                    value: tiers.entries.map((MapEntry<String, dynamic> e) => '${tierName(e.key)} ${percentText(asInt(e.value))}').join(' · '),
                    own: own.contains('tier_commission'),
                  ),
                _TermRow(label: 'Fixed fee per order · shop → HyperLocall', value: rupees(asInt(c['fixed_per_order_paise'])), own: own.contains('fixed_fee')),
                _TermRow(label: 'Token fee · shop → HyperLocall', value: valueSlabsText(asMapList(c['token_fee'])), own: own.contains('token_fee')),
                const Divider(),
                if (delivery.isEmpty) _TermRow(label: 'Delivery fee · customer → pilot', value: 'None', own: own.contains('delivery')),
                ...delivery.map(
                  (Map<String, dynamic> d) =>
                      _TermRow(label: 'Delivery (${tierName(asString(d['tier']), asString(d['label']))}) · customer → pilot', value: formulaText(asMap(d['formula'])), own: own.contains('delivery')),
                ),
                _TermRow(label: 'Platform fee · customer → HyperLocall', value: c['platform_fee'] == null ? 'None' : formulaText(asMap(c['platform_fee'])), own: own.contains('platform_fee')),
                _TermRow(
                  label: 'Small-cart fee · customer → HyperLocall',
                  value: small.isEmpty ? 'None' : '${formulaText(small)} when items total ${rupees(asInt(c['small_cart_below_paise']))} or less',
                  own: own.contains('small_cart'),
                ),
              ],
            ),
    );
  }
}

/// PilotTermsCard shows one pilot's pay and token fee on the pilot's page, with editors for finance.
class PilotTermsCard extends StatefulWidget {
  /// Creates the card.
  const PilotTermsCard({super.key, required this.api, required this.pilotId, required this.canEdit, required this.onEditPay});

  /// api calls the server.
  final AdminApi api;

  /// pilotId says which pilot.
  final String pilotId;

  /// canEdit shows the edit buttons (owner and finance).
  final bool canEdit;

  /// onEditPay opens the pilot's pay form; the card reloads when it closes.
  final Future<void> Function() onEditPay;

  @override
  State<PilotTermsCard> createState() => _PilotTermsCardState();
}

class _PilotTermsCardState extends State<PilotTermsCard> {
  Map<String, dynamic>? _data;
  Object? _error;

  @override
  void initState() {
    super.initState();
    unawaited(_load());
  }

  Future<void> _load() async {
    try {
      final Map<String, dynamic> d = await widget.api.get('/v1/admin/pilots/${widget.pilotId}/terms');
      if (mounted) {
        setState(() {
          _data = d;
          _error = null;
        });
      }
    } on Object catch (e) {
      if (mounted) {
        setState(() => _error = e);
      }
    }
  }

  Future<void> _editPay() async {
    await widget.onEditPay();
    await _load();
  }

  /// _editFee sets the pilot's own token fee; no rows goes back to the vehicle's fee.
  Future<void> _editFee() async {
    final Map<String, dynamic> f = asMap(_data?['token_fee']);
    final Map<String, dynamic>? v = await askForm(
      context,
      title: 'Token fee for this pilot',
      note: 'What the pilot pays HyperLocall per delivered job, by distance. Remove every row to use the vehicle\'s fee from Pricing & commission. Tokens already on hold keep their amount.',
      confirm: 'Save',
      fields: <Field>[
        Field(
          'bands',
          'Token fee by distance',
          kind: FieldKind.rows,
          who: Pays.pilotToUs,
          initial: asMapList(f['slabs']),
          columns: const <RowCol>[RowCol('up_to_m', 'Up to', RowUnit.km, example: '2'), RowCol('fee_paise', 'Fee', RowUnit.rupees, example: '2')],
          hint: 'One row per distance band, nearest first. e.g. up to 2 km → ₹2, up to 4 km → ₹3.',
        ),
        Field('per_extra_km', 'Each km after the last band', kind: FieldKind.rupees, who: Pays.pilotToUs, initial: f.isEmpty ? null : f['per_extra_km_paise'], example: '1'),
        const Field('reason', 'Why are you changing this?', kind: FieldKind.multiline, required: true, example: 'Long-route pilot, agreed lower fee'),
      ],
    );
    if (v == null || !mounted) {
      return;
    }
    final List<Map<String, Object?>> bands = (v['bands'] as List<Object>)
        .cast<Map<String, num>>()
        .map((Map<String, num> r) => <String, Object?>{'up_to_m': r['up_to_m']!.round(), 'fee_paise': r['fee_paise']!.round()})
        .toList();
    final Map<String, dynamic> body = <String, dynamic>{
      'token_fee': bands.isEmpty ? null : <String, dynamic>{'slabs': bands, 'per_extra_km_paise': v['per_extra_km'] ?? 0},
      'reason': v['reason'],
    };
    if (await act(context, () => widget.api.put('/v1/admin/pilots/${widget.pilotId}/token-fee', body: body), done: 'Saved. New jobs use it.')) {
      await _load();
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    final Map<String, dynamic> c = asMap(_data?['charges']);
    final Map<String, dynamic> pay = asMap(c['pay']);
    final Map<String, dynamic> fee = asMap(c['token_fee']);
    final Set<String> own = (c['own'] is List ? (c['own'] as List<Object?>) : const <Object?>[]).map((Object? e) => asString(e)).toSet();
    Widget row(String label, String value, String key) => _TermRow(label: label, value: value, own: own.contains(key), ownLabel: 'This pilot');
    return _TermsFrame(
      title: 'Pay & commission',
      note: 'What this pilot earns per delivery on a ${words(asString(c['vehicle'], 'bike')).toLowerCase()} and the token fee they pay.',
      actions: <Widget>[
        if (widget.canEdit && _data != null) ...<Widget>[
          TextButton.icon(onPressed: _editPay, icon: const Icon(FluentIcons.edit_24_regular, size: 18), label: const Text('Pay')),
          TextButton.icon(onPressed: _editFee, icon: const Icon(FluentIcons.edit_24_regular, size: 18), label: const Text('Token fee')),
        ],
      ],
      child: _error != null
          ? ErrorPanel(error: _error!, onRetry: _load)
          : _data == null
          ? Padding(
              padding: EdgeInsets.all(hl.space.md),
              child: const Center(child: CircularProgressIndicator()),
            )
          : Column(
              children: <Widget>[
                row('Base pay per delivery · HyperLocall → pilot', rupees(asInt(pay['base_paise'])), 'base'),
                row('Base covers the first', kmText(asInt(pay['free_distance_m'])), 'free_distance'),
                row('Each km after that', rupees(asInt(pay['per_km_paise'])), 'per_km'),
                row('Each extra stop', rupees(asInt(pay['per_extra_stop_paise'])), 'extra_stop'),
                row('Route bonus', rupees(asInt(pay['route_bonus_paise'])), 'route_bonus'),
                row('Rain / high-demand bonus · HyperLocall → pilot', '${rupees(asInt(c['rain_bonus_paise']))} / ${rupees(asInt(c['surge_bonus_paise']))}', '-'),
                const Divider(),
                row('Token fee · pilot → HyperLocall', distanceText(asMapList(fee['slabs']), asInt(fee['per_extra_km_paise'])), 'token_fee'),
              ],
            ),
    );
  }
}
