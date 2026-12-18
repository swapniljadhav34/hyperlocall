// Scrap dealer mode: pickups booked by customers (confirm or turn down with a reason — equal
// choices — start at the door with the customer's code, weigh each material against the posted rate
// card with a photo of the scale for every weighing by the kg, weigh again when the customer asks,
// pay the customer once they approve, and see a "money not received" dispute), and the rate card
// itself. The money arrow is reversed here: the dealer pays the customer. Every page here exists only
// while Scrap is visible to the store (the router gates them).

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import '../router.dart';
import '../state.dart';
import '../ui.dart';
import 'pro.dart';

/// pickupStage names where a pickup is, from the server's status and weighing times.
String pickupStage(Map<String, dynamic> p) {
  final String status = asString(p['status']);
  switch (status) {
    case 'placed':
      return tr('New');
    case 'accepted':
      return tr('Confirmed');
    case 'started':
      if (parseTime(p['disputed_at']) != null) {
        return tr('Customer disputes payment');
      }
      if (parseTime(p['reweigh_asked_at']) != null) {
        return tr('Weigh again');
      }
      if (parseTime(p['paid_at']) != null) {
        return tr('Waiting for the customer to confirm');
      }
      if (parseTime(p['approved_at']) != null) {
        return tr('Pay the customer');
      }
      if (parseTime(p['weighed_at']) != null) {
        return tr('Waiting for approval');
      }
      return tr('Weighing');
    case 'delivered' || 'rated' || 'settled':
      return tr('Done');
    case 'cancelled':
      return tr('Cancelled');
  }
  return status;
}

/// pickupColour is a pickup's colour on its pill.
Color pickupColour(HlThemeData t, Map<String, dynamic> p) {
  final String status = asString(p['status']);
  if (status == 'cancelled' || parseTime(p['disputed_at']) != null) {
    return t.colors.danger;
  }
  if (status == 'placed' || parseTime(p['reweigh_asked_at']) != null || (parseTime(p['approved_at']) != null && parseTime(p['paid_at']) == null)) {
    return t.colors.accent;
  }
  return doneJobStatuses.contains(status) ? t.colors.success : t.colors.link;
}

/// bandWords is the customer's rough weight in words.
String bandWords(String band) => switch (band) {
      'up_to_10' => tr('Up to 10 kg'),
      '10_25' => tr('10 to 25 kg'),
      '25_50' => tr('25 to 50 kg'),
      '50_100' => tr('50 to 100 kg'),
      'over_100' => tr('Over 100 kg'),
      _ => '',
    };

/// ScrapPickupsScreen lists the dealer's pickups, the ones needing the dealer first.
class ScrapPickupsScreen extends ConsumerWidget {
  /// Creates the page.
  const ScrapPickupsScreen({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final HlThemeData t = context.hl;
    return HlPage(
      title: tr('Scrap pickups'),
      onBack: () => goBack(context, 'scrap'),
      actions: <Widget>[
        HlIconButton(key: const ValueKey<String>('to-rates'), icon: FluentIcons.tag_24_regular, label: tr('Rate card'), filled: false, onPressed: () => context.push('/scrap/rates')),
      ],
      body: RefreshIndicator(
        onRefresh: () async {
          ref.invalidate(scrapPickupsProvider);
          await ref.read(scrapPickupsProvider.future);
        },
        child: ref.watch(scrapPickupsProvider).when(
              loading: () => const ListSkeleton(),
              error: (Object e, _) => HlErrorMessage(error: e, onRetry: () => ref.invalidate(scrapPickupsProvider)),
              data: (List<Map<String, dynamic>> list) => list.isEmpty
                  ? ListView(children: <Widget>[
                      SizedBox(height: t.space.xxl),
                      StateMessage(lottieKey: 'cust.tab.scrap', title: tr('No pickups booked.')),
                    ])
                  : ListView(padding: EdgeInsets.fromLTRB(t.space.lg, 0, t.space.lg, t.space.xxl), children: <Widget>[
                      for (final Map<String, dynamic> p in list)
                        Padding(
                          padding: EdgeInsets.only(bottom: t.space.sm),
                          child: HlCard(
                            onTap: () => context.push('/scrap/${asString(p['order_id'])}'),
                            semanticLabel: tr('Pickup {code}', {'code': asString(p['code'])}),
                            child: Row(children: <Widget>[
                              IconBadge(icon: FluentIcons.bin_recycle_24_regular, colour: pickupColour(t, p), size: 40),
                              SizedBox(width: t.space.md),
                              Expanded(
                                child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                                  Text('#${asString(p['code'])}', style: t.type.heading),
                                  Text(whenText(p['slot_start']), style: t.type.caption),
                                  if (addressLine(p['address']).isNotEmpty)
                                    Text(addressLine(p['address']), maxLines: 1, overflow: TextOverflow.ellipsis, style: t.type.caption),
                                  if (asInt(p['value_paise']) > 0) Text(tr('Customer gets {amount}', {'amount': formatRupees(asInt(p['value_paise']))}), style: t.type.label),
                                ]),
                              ),
                              Flexible(child: StatusPill(text: pickupStage(p), colour: pickupColour(t, p))),
                            ]),
                          ),
                        ),
                    ]),
            ),
      ),
    );
  }
}

/// ScrapPickupScreen is one pickup and its next step.
class ScrapPickupScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const ScrapPickupScreen({super.key, required this.pickupId});

  /// pickupId is the pickup's order id.
  final String pickupId;

  @override
  ConsumerState<ScrapPickupScreen> createState() => _ScrapPickupScreenState();
}

/// _ScrapPickupScreenState holds the weights and scale photos being entered.
class _ScrapPickupScreenState extends ConsumerState<ScrapPickupScreen> {
  /// _weights are the typed quantities per material (kilograms for kg materials, else pieces).
  final Map<String, TextEditingController> _weights = <String, TextEditingController>{};

  /// _scales are the scale photo ids per material.
  final Map<String, String> _scales = <String, String>{};

  /// _reference is the payment reference (UTR for UPI).
  final TextEditingController _reference = TextEditingController();

  /// _working is true while an action runs.
  bool _working = false;

  /// _weighAgain shows the weighing form again before the customer approves.
  bool _weighAgain = false;

  /// _path is the pickup's partner address.
  String get _path => '/v1/partner/scrap/pickups/${Uri.encodeComponent(widget.pickupId)}';

  @override
  void dispose() {
    for (final TextEditingController c in _weights.values) {
      c.dispose();
    }
    _reference.dispose();
    super.dispose();
  }

  /// _reload reads the pickup and the list again.
  void _reload() {
    ref.invalidate(scrapPickupProvider(widget.pickupId));
    ref.invalidate(scrapPickupsProvider);
  }

  /// _post runs one action and reloads. Returns true when it worked.
  Future<bool> _post(String action, Map<String, dynamic> body, String done) async {
    setState(() => _working = true);
    try {
      await ref.read(apiProvider).post('$_path/$action', body: body);
      _reload();
      if (mounted) {
        showHlToast(context, done);
      }
      return true;
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
      return false;
    } finally {
      if (mounted) {
        setState(() => _working = false);
      }
    }
  }

  /// _start asks for the customer's code.
  Future<void> _start() async {
    final String? code = await showHlSheet<String>(context, builder: (BuildContext c) => CodeSheet(title: tr('Start the pickup'), hint: tr('Customer’s start code')));
    if (code != null) {
      await _post('start', <String, dynamic>{'code': code}, tr('Pickup started.'));
    }
  }

  /// _decline turns the pickup down with a reason the customer sees.
  Future<void> _decline() async {
    final String? reason = await showHlSheet<String>(
      context,
      builder: (BuildContext c) => ReasonSheet(
        title: tr('Turn down this pickup'),
        note: tr('The customer is told at once and pays nothing.'),
        reasons: <String>[tr('No team free at that time'), tr('Too far from us'), tr('We do not buy these materials')],
        confirm: tr('Turn down'),
      ),
    );
    if (reason != null && mounted && await _post('decline', <String, dynamic>{'reason': reason}, tr('Pickup turned down.')) && mounted) {
      goBack(context, 'scrap_pickup');
    }
  }

  /// _scale takes the photo of the scale for one material.
  Future<void> _scale(String material) async {
    final String? id = await takePhoto(context, ref);
    if (id != null && mounted) {
      setState(() => _scales[material] = id);
    }
  }

  /// _weigh sends the typed weights (kilograms are sent in grams) with their scale photos.
  Future<void> _weigh(List<Map<String, dynamic>> rates) async {
    final List<Map<String, dynamic>> lines = <Map<String, dynamic>>[];
    for (final Map<String, dynamic> r in rates) {
      final String material = asString(r['material']);
      final double? n = double.tryParse(_weights[material]?.text.trim() ?? '');
      if (n == null || n <= 0) {
        continue;
      }
      final bool kg = asString(r['unit']) == 'kg';
      if (kg && (_scales[material] ?? '').isEmpty) {
        showHlToast(context, tr('Take a photo of the scale for {name}.', {'name': asString(r['name'])}), error: true);
        return;
      }
      lines.add(<String, dynamic>{
        'material': material,
        'quantity': kg ? (n * 1000).round() : n.round(),
        if ((_scales[material] ?? '').isNotEmpty) 'scale_photo_id': _scales[material],
      });
    }
    if (lines.isEmpty) {
      showHlToast(context, tr('Enter at least one weight.'), error: true);
      return;
    }
    if (await _post('weigh', <String, dynamic>{'lines': lines}, tr('Weighed. The customer approves the bill on their phone.')) && mounted) {
      setState(() {
        _weighAgain = false;
        _scales.clear();
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return HlPage(
      title: tr('Scrap pickup'),
      onBack: () => goBack(context, 'scrap_pickup'),
      body: ref.watch(scrapPickupProvider(widget.pickupId)).when(
            loading: () => const ListSkeleton(),
            error: (Object e, _) => HlErrorMessage(error: e, onRetry: _reload),
            data: (Map<String, dynamic> p) => _body(t, p),
          ),
    );
  }

  /// _body is the pickup's page.
  Widget _body(HlThemeData t, Map<String, dynamic> p) {
    final String status = asString(p['status']);
    final List<Map<String, dynamic>> rates = asMapList(p['rates']);
    final List<Map<String, dynamic>> lines = asMapList(p['lines']);
    final bool weighed = parseTime(p['weighed_at']) != null;
    final bool approved = parseTime(p['approved_at']) != null;
    final bool paid = parseTime(p['paid_at']) != null;
    final bool reweigh = parseTime(p['reweigh_asked_at']) != null;
    final bool disputed = parseTime(p['disputed_at']) != null;
    final bool upi = asString(p['payout_method']) == 'upi';
    final DateTime? start = parseTime(p['slot_start']);
    final Map<String, String> names = <String, String>{for (final Map<String, dynamic> r in rates) asString(r['material']): asString(r['name'])};
    final String photoBase = '$_path/photos/';
    return ListView(padding: EdgeInsets.fromLTRB(t.space.lg, 0, t.space.lg, t.space.xxl), children: <Widget>[
      Row(children: <Widget>[
        Expanded(child: Text('#${asString(p['code'])}', style: t.type.display)),
        Flexible(child: StatusPill(text: pickupStage(p), colour: pickupColour(t, p))),
      ]),
      if (start != null) Text('${formatDate(start)} · ${formatTime(start)}', style: t.type.label),
      if (addressLine(p['address']).isNotEmpty)
        Text(status == 'placed' ? tr('Area: {area}. The full address shows once you confirm.', {'area': addressLine(p['address'])}) : addressLine(p['address']), style: t.type.body),
      Text(upi ? tr('You pay the customer by UPI') : tr('You pay the customer in cash'), style: t.type.caption),
      SizedBox(height: t.space.md),
      StepLine(steps: <StepItem>[
        StepItem(title: tr('Booked'), state: StepPhase.done),
        StepItem(title: tr('Confirmed'), state: status == 'placed' ? StepPhase.current : StepPhase.done),
        StepItem(title: tr('Weighed and approved'), state: approved ? StepPhase.done : (status == 'started' ? StepPhase.current : StepPhase.future)),
        StepItem(title: tr('Customer paid'), state: doneJobStatuses.contains(status) && status != 'cancelled' ? StepPhase.done : (approved ? StepPhase.current : StepPhase.future)),
      ]),
      SizedBox(height: t.space.md),
      Text(tr('The customer said'), style: t.type.heading),
      if (asStrings(p['materials']).isNotEmpty)
        Wrap(spacing: t.space.sm, runSpacing: t.space.xs, children: <Widget>[
          for (final String m in asStrings(p['materials'])) HlChip(label: names[m] ?? m.replaceAll('_', ' '), selected: false, onTap: null),
        ]),
      if (bandWords(asString(p['weight_band'])).isNotEmpty) Text(tr('Rough weight: {band}', {'band': bandWords(asString(p['weight_band']))}), style: t.type.body),
      if (asString(p['estimate']).isNotEmpty) Text(asString(p['estimate']), style: t.type.caption),
      if (asStrings(p['photo_ids']).isNotEmpty) ...<Widget>[
        SizedBox(height: t.space.sm),
        Wrap(spacing: t.space.sm, children: <Widget>[
          for (final String id in asStrings(p['photo_ids'])) ApiPhoto(path: '$photoBase${Uri.encodeComponent(id)}', label: tr('Customer’s photo'), size: 72),
        ]),
      ],
      SizedBox(height: t.space.lg),
      if (status == 'placed')
        EqualChoices(
          first: SecondaryButton(key: const ValueKey<String>('scrap-accept'), label: tr('Accept pickup'), icon: FluentIcons.checkmark_24_regular, onPressed: _working ? null : () => _post('accept', <String, dynamic>{}, tr('Accepted.'))),
          second: SecondaryButton(key: const ValueKey<String>('scrap-decline'), label: tr('Turn down'), icon: FluentIcons.dismiss_24_regular, onPressed: _working ? null : _decline),
        ),
      if (status == 'accepted') ...<Widget>[
        PrimaryPill(key: const ValueKey<String>('scrap-start'), label: tr('Start (customer’s code)'), icon: FluentIcons.number_symbol_24_regular, onPressed: _working ? null : _start),
        SizedBox(height: t.space.sm),
        SecondaryButton(key: const ValueKey<String>('scrap-cancel'), label: tr('Cannot come — cancel'), danger: true, onPressed: _working ? null : _decline),
      ],
      if (status == 'started' && reweigh)
        HlCard(
          key: const ValueKey<String>('reweigh-banner'),
          colour: t.colors.warning.withValues(alpha: 0.12),
          child: Text(tr('The customer asked you to weigh again. Weigh in front of them and take fresh scale photos.'), style: t.type.label),
        ),
      if (status == 'started' && !approved && (!weighed || _weighAgain)) ..._weighForm(t, rates),
      if (weighed && lines.isNotEmpty && !(_weighAgain && !approved)) ...<Widget>[
        Text(tr('Weighed bill'), style: t.type.heading),
        for (final Map<String, dynamic> l in lines)
          Padding(
            padding: EdgeInsets.symmetric(vertical: t.space.xs),
            child: Row(children: <Widget>[
              if (asString(l['scale_photo_id']).isNotEmpty) ...<Widget>[
                ApiPhoto(path: '$photoBase${Uri.encodeComponent(asString(l['scale_photo_id']))}', label: tr('Scale photo'), size: 48),
                SizedBox(width: t.space.sm),
              ],
              Expanded(
                child: Text(
                  asString(l['unit']) == 'kg'
                      ? '${asString(l['name'])} · ${(asInt(l['quantity']) / 1000).toStringAsFixed(2)} kg × ${formatRupees(asInt(l['rate_paise']))}'
                      : '${asString(l['name'])} · ${asInt(l['quantity'])} × ${formatRupees(asInt(l['rate_paise']))}',
                  style: t.type.body,
                ),
              ),
              Text(formatRupees(asInt(l['amount_paise'])), style: t.type.label),
            ]),
          ),
        Row(children: <Widget>[
          Expanded(child: Text(tr('Customer gets'), style: t.type.heading)),
          Text(formatRupees(asInt(p['value_paise'])), style: t.type.price),
        ]),
        if (!approved && status == 'started') ...<Widget>[
          Text(tr('Waiting for the customer to approve the bill on their phone.'), style: t.type.caption),
          SizedBox(height: t.space.sm),
          SecondaryButton(key: const ValueKey<String>('scrap-weigh-again'), label: tr('Weigh again'), icon: FluentIcons.scales_24_regular, onPressed: _working ? null : () => setState(() => _weighAgain = true)),
        ],
      ],
      if (status == 'started' && approved && !paid) ...<Widget>[
        SizedBox(height: t.space.lg),
        Text(tr('Pay the customer {amount}', {'amount': formatRupees(asInt(p['value_paise']))}), style: t.type.title),
        if (asString(p['pay_to_upi_id']).isNotEmpty) Text(tr('Pay to UPI ID: {upi}', {'upi': asString(p['pay_to_upi_id'])}), style: t.type.label),
        TextBox(
          key: const ValueKey<String>('scrap-ref'),
          controller: _reference,
          label: upi ? tr('UPI reference (UTR) from your bank app') : tr('Note (optional)'),
          keyboard: upi ? TextInputType.number : null,
          max: 40,
          example: upi ? '412345678901' : null,
        ),
        SizedBox(height: t.space.md),
        SlideToConfirm(
          label: tr('I have paid the customer'),
          busy: _working,
          onConfirmed: () => _post('paid', <String, dynamic>{'reference': _reference.text.trim()}, tr('Marked paid. The customer confirms receipt.')),
        ),
      ],
      if (status == 'started' && paid && !disputed)
        Text(tr('Waiting for the customer to confirm the money arrived.'), style: t.type.body),
      if (disputed) ...<Widget>[
        SizedBox(height: t.space.md),
        HlCard(
          key: const ValueKey<String>('dispute-card'),
          colour: t.colors.danger.withValues(alpha: 0.10),
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
            Text(tr('The customer says the money did not arrive.'), style: t.type.label),
            if (asString(p['dispute_note']).isNotEmpty) Text('“${asString(p['dispute_note'])}”', style: t.type.body),
            Text(tr('HyperLocall support will call you. Keep your payment proof ready.'), style: t.type.caption),
            if (asStrings(p['dispute_photo_ids']).isNotEmpty)
              Wrap(spacing: t.space.sm, children: <Widget>[
                for (final String id in asStrings(p['dispute_photo_ids'])) ApiPhoto(path: '$photoBase${Uri.encodeComponent(id)}', label: tr('Customer’s photo'), size: 64),
              ]),
          ]),
        ),
      ],
      if (doneJobStatuses.contains(status) && status != 'cancelled') Text(tr('The customer confirmed the money arrived.'), style: t.type.body),
    ]);
  }

  /// _weighForm is the weighing entry: one row per material on the rate card, with the scale photo.
  List<Widget> _weighForm(HlThemeData t, List<Map<String, dynamic>> rates) => <Widget>[
        Text(tr('Weigh at the door'), style: t.type.heading),
        Text(tr('Kilograms for kg items, pieces for the rest. The rates are your posted rate card. Every kg weighing needs a photo of the scale.'), style: t.type.caption),
        for (final Map<String, dynamic> r in rates) _weighRow(t, r),
        SizedBox(height: t.space.lg),
        PrimaryPill(key: const ValueKey<String>('scrap-send-weights'), label: tr('Send weights'), phase: _working ? ButtonPhase.loading : ButtonPhase.idle, onPressed: _working ? null : () => _weigh(rates)),
        SizedBox(height: t.space.lg),
      ];

  /// _weighRow is one material: its rate, the quantity and the scale photo button.
  Widget _weighRow(HlThemeData t, Map<String, dynamic> r) {
    final String material = asString(r['material']);
    final bool kg = asString(r['unit']) == 'kg';
    final bool photo = (_scales[material] ?? '').isNotEmpty;
    return Padding(
      padding: EdgeInsets.only(top: t.space.sm),
      child: Row(children: <Widget>[
        Expanded(child: Text('${asString(r['name'])} · ${formatRupees(asInt(r['rate_paise']))}/${kg ? 'kg' : tr('piece')}', style: t.type.label)),
        SizedBox(
          width: 96,
          child: HlField(
            key: ValueKey<String>('weight-$material'),
            controller: _weights.putIfAbsent(material, TextEditingController.new),
            hint: kg ? 'kg' : tr('pieces'),
            keyboard: const TextInputType.numberWithOptions(decimal: true),
            formatters: <TextInputFormatter>[FilteringTextInputFormatter.allow(RegExp(r'[0-9.]'))],
            maxLength: 7,
          ),
        ),
        if (kg)
          HlIconButton(
            key: ValueKey<String>('scale-$material'),
            icon: photo ? FluentIcons.checkmark_circle_24_filled : FluentIcons.camera_24_regular,
            label: photo ? tr('Scale photo taken') : tr('Photo of the scale'),
            filled: photo,
            onPressed: _working ? null : () => _scale(material),
          ),
      ]),
    );
  }
}

/// ScrapRatesScreen is the dealer's posted rate card: what it pays per kg or per piece. Customers see
/// these rates when booking and the weighing uses the rates copied at booking. Owners and managers
/// with the price power change it; others only read it.
class ScrapRatesScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const ScrapRatesScreen({super.key});

  @override
  ConsumerState<ScrapRatesScreen> createState() => _ScrapRatesScreenState();
}

/// _RateRow is one material being edited.
class _RateRow {
  /// Creates a row.
  _RateRow({required this.material, required String name, required this.unit, required String rate, required this.active})
      : name = TextEditingController(text: name),
        rate = TextEditingController(text: rate);

  /// material is the material's key ('' for a new row: made from the name).
  String material;

  /// name and rate are the fields (the rate in rupees).
  final TextEditingController name, rate;

  /// unit is kg or piece.
  String unit;

  /// active shows the material to customers.
  bool active;
}

/// _ScrapRatesScreenState loads and edits the card.
class _ScrapRatesScreenState extends ConsumerState<ScrapRatesScreen> {
  /// _rows are the materials (null until loaded).
  List<_RateRow>? _rows;

  /// _error is the load failure, if any.
  Object? _error;

  /// _busy is true while saving.
  bool _busy = false;

  @override
  void initState() {
    super.initState();
    _load();
  }

  @override
  void dispose() {
    for (final _RateRow r in _rows ?? <_RateRow>[]) {
      r.name.dispose();
      r.rate.dispose();
    }
    super.dispose();
  }

  /// _load reads the card.
  Future<void> _load() async {
    setState(() => _error = null);
    try {
      final List<Map<String, dynamic>> list = await ref.read(apiProvider).getList('/v1/partner/scrap/rates', 'rates');
      if (mounted) {
        setState(() => _rows = <_RateRow>[
              for (final Map<String, dynamic> r in list)
                _RateRow(
                  material: asString(r['material']),
                  name: asString(r['name']),
                  unit: asString(r['unit'], 'kg'),
                  rate: (asInt(r['rate_paise']) / 100).toStringAsFixed(2).replaceFirst(RegExp(r'\.00$'), ''),
                  active: asBool(r['is_active']),
                ),
            ]);
      }
    } on ApiError catch (e) {
      if (mounted) {
        setState(() => _error = e);
      }
    }
  }

  /// keyFor makes a material key from its name ("Old fridge" → "old_fridge").
  static String keyFor(String name) {
    final String k = name.toLowerCase().replaceAll(RegExp(r'[^a-z]+'), '_').replaceAll(RegExp(r'^_+|_+$'), '');
    return k.length > 30 ? k.substring(0, 30) : k;
  }

  /// _problem says what is wrong with the card (null when it can be saved).
  String? get _problem {
    final List<_RateRow> rows = _rows ?? <_RateRow>[];
    if (rows.isEmpty) {
      return tr('Add at least one material.');
    }
    final Set<String> seen = <String>{};
    for (final _RateRow r in rows) {
      final String key = r.material.isEmpty ? keyFor(r.name.text) : r.material;
      if (r.name.text.trim().length < 2 || key.length < 2) {
        return tr('Name every material (English letters for new ones).');
      }
      if (rupeesToPaise(r.rate.text) == null) {
        return tr('Enter every rate in rupees.');
      }
      if (!seen.add(key)) {
        return tr('Each material once.');
      }
    }
    return null;
  }

  /// _save replaces the card.
  Future<void> _save() async {
    setState(() => _busy = true);
    try {
      await ref.read(apiProvider).put('/v1/partner/scrap/rates', body: <String, dynamic>{
        'rates': <Map<String, dynamic>>[
          for (final _RateRow r in _rows!)
            <String, dynamic>{
              'material': r.material.isEmpty ? keyFor(r.name.text) : r.material,
              'name': r.name.text.trim(),
              'unit': r.unit,
              'rate_paise': rupeesToPaise(r.rate.text),
              'is_active': r.active,
            },
        ],
      });
      if (mounted) {
        showHlToast(context, tr('Rate card saved. New bookings use these rates.'));
      }
      await _load();
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
    } finally {
      if (mounted) {
        setState(() => _busy = false);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final bool manage = canManage(ref.watch(meProvider).value ?? <String, dynamic>{});
    final List<_RateRow>? rows = _rows;
    final String? problem = _problem;
    return HlPage(
      title: tr('Rate card'),
      onBack: () => goBack(context, 'scrap_rates'),
      bottom: manage && rows != null
          ? PrimaryPill(
              key: const ValueKey<String>('rates-save'),
              label: tr('Save rate card'),
              phase: _busy ? ButtonPhase.loading : ButtonPhase.idle,
              disabledReason: problem,
              onPressed: problem != null || _busy ? null : _save,
            )
          : null,
      body: _error != null
          ? HlErrorMessage(error: _error!, onRetry: _load)
          : rows == null
              ? const ListSkeleton()
              : ListView(padding: EdgeInsets.fromLTRB(t.space.lg, 0, t.space.lg, t.space.xxl), children: <Widget>[
                  Text(tr('What you pay customers. Customers see these rates before booking; a booked pickup keeps the rates it was booked at.'), style: t.type.caption),
                  for (final _RateRow r in rows)
                    Padding(
                      padding: EdgeInsets.only(top: t.space.md),
                      child: HlCard(
                        child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
                          TextBox(controller: r.name, label: tr('Material'), example: tr('Newspaper'), max: 60, onChanged: (_) => setState(() {})),
                          TextBox(controller: r.rate, label: r.unit == 'kg' ? tr('₹ per kg') : tr('₹ per piece'), example: '14', note: tr('You pay the customer this.'), keyboard: const TextInputType.numberWithOptions(decimal: true), max: 9, onChanged: (_) => setState(() {})),
                          SizedBox(height: t.space.sm),
                          SegmentTabs(labels: <String>[tr('By kg'), tr('By piece')], index: r.unit == 'kg' ? 0 : 1, onChanged: manage ? (int i) => setState(() => r.unit = i == 0 ? 'kg' : 'piece') : (_) {}),
                          SwitchRow(label: tr('Customers can sell this'), value: r.active, onChanged: manage ? (bool v) => setState(() => r.active = v) : null),
                        ]),
                      ),
                    ),
                  if (manage) ...<Widget>[
                    SizedBox(height: t.space.md),
                    SecondaryButton(
                      key: const ValueKey<String>('rates-add'),
                      label: tr('Add a material'),
                      icon: FluentIcons.add_24_regular,
                      onPressed: () => setState(() => rows.add(_RateRow(material: '', name: '', unit: 'kg', rate: '', active: true))),
                    ),
                  ],
                ]),
    );
  }
}
