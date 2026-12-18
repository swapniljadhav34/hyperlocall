// Pricing & commission: every amount the platform sets, as plain ₹, % and km fields grouped by
// topic. It edits the versioned pricing configuration (draft → test an order → publish), so a
// change never reaches customers until the owner publishes it, and an older version can be copied
// back. The commission per aisle is saved straight to the aisle's rules.

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:hl_kit/hl_kit.dart';

import '../session.dart';
import '../ui.dart';

/// PricingPage is the console's Pricing & commission page.
class PricingPage extends StatefulWidget {
  /// Creates the page.
  const PricingPage({super.key, required this.session});

  /// session is who is signed in.
  final Session session;

  @override
  State<PricingPage> createState() => _PricingPageState();
}

/// _Unit says how a stored number is shown: money in paise as ₹, basis points as %, metres as
/// km, grams as kg, or a plain count.
enum _Unit { rupees, percent, km, kg, count }

/// _tiers are the delivery options, in the order customers see them.
const Map<String, String> _tiers = <String, String>{
  'instant': 'Instant',
  'h1': 'Within 1 hour',
  'h4': 'Within 4 hours',
  'same_day': 'Today',
  'scheduled': 'Scheduled',
};

/// _feeTypes are the kinds of customer fee.
const Map<String, String> _feeTypes = <String, String>{
  'delivery': 'Delivery fee',
  'platform': 'Platform fee',
  'small_cart': 'Small cart fee',
  'surge': 'Busy-time fee',
  'rain': 'Rain fee',
  'late_night': 'Late-night fee',
};

/// _vehicles names the vehicle keys.
const Map<String, String> _vehicles = <String, String>{
  'bicycle': 'Bicycle',
  'bike': 'Bike or scooter',
  'three_wheeler': 'Three-wheeler',
  'mini_truck': 'Mini truck',
};

/// _sections are the page's topics, in rail order.
const List<(String, String, IconData)> _sections = <(String, String, IconData)>[
  ('commission', 'Commission & shop fees', FluentIcons.building_shop_24_regular),
  ('fees', 'Customer fees', FluentIcons.receipt_24_regular),
  ('riders', 'Rider pay', FluentIcons.vehicle_motorcycle_24_regular),
  ('tiers', 'Delivery options', FluentIcons.timer_24_regular),
  ('limits', 'Order limits', FluentIcons.shield_24_regular),
  ('tax', 'Taxes', FluentIcons.calculator_24_regular),
  ('parcel', 'Parcels', FluentIcons.box_24_regular),
  ('booking', 'Home services', FluentIcons.wrench_24_regular),
  ('history', 'Versions', FluentIcons.history_24_regular),
];

class _PricingPageState extends State<PricingPage> {
  Session get _s => widget.session;

  bool _loading = true;
  Object? _error;
  bool _busy = false;

  List<Map<String, dynamic>> _versions = <Map<String, dynamic>>[];
  int? _live;
  int? _draft;

  /// _cfg is the configuration on screen: the draft when there is one (editable), else the live one.
  Map<String, dynamic>? _cfg;
  bool _dirty = false;

  /// _gen changes on every load so the fields take the new values.
  int _gen = 0;
  String _section = 'commission';

  List<Map<String, dynamic>> _aisles = <Map<String, dynamic>>[];
  final Map<int, int> _aisleEdits = <int, int>{};

  bool get _editable => _draft != null && (_s.isOwner || _s.canFinance);

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<void> _load() async {
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final List<Map<String, dynamic>> versions = asMapList((await _s.api.get('/v1/admin/pricing/versions'))['versions']);
      versions.sort((Map<String, dynamic> a, Map<String, dynamic> b) => asInt(b['version']).compareTo(asInt(a['version'])));
      final int? live = versions.where((Map<String, dynamic> v) => asString(v['status']) == 'published').map((Map<String, dynamic> v) => asInt(v['version'])).firstOrNull;
      final int? draft = versions.where((Map<String, dynamic> v) => asString(v['status']) == 'draft').map((Map<String, dynamic> v) => asInt(v['version'])).firstOrNull;
      Map<String, dynamic>? cfg;
      final int? show = draft ?? live;
      if (show != null) {
        cfg = asMap((await _s.api.get('/v1/admin/pricing/versions/$show'))['config']);
      }
      List<Map<String, dynamic>> aisles = <Map<String, dynamic>>[];
      try {
        aisles = asMapList((await _s.api.get('/v1/admin/services'))['categories']);
      } on Object {
        // Without catalog access the aisle list stays empty; the rest of the page still works.
      }
      if (!mounted) {
        return;
      }
      setState(() {
        _versions = versions;
        _live = live;
        _draft = draft;
        _cfg = cfg;
        _aisles = aisles;
        _aisleEdits.clear();
        _dirty = false;
        _gen++;
        _loading = false;
      });
    } on Object catch (e) {
      if (mounted) {
        setState(() {
          _error = e;
          _loading = false;
        });
      }
    }
  }

  // ---- reading and writing values by path ----

  dynamic _get(List<Object> path) {
    dynamic cur = _cfg;
    for (final Object p in path) {
      if (cur is Map && p is String) {
        cur = cur[p];
      } else if (cur is List && p is int) {
        cur = p < cur.length ? cur[p] : null;
      } else {
        return null;
      }
    }
    return cur;
  }

  void _set(List<Object> path, dynamic value) {
    dynamic cur = _cfg;
    for (int i = 0; i < path.length - 1; i++) {
      final Object p = path[i];
      final Object next = path[i + 1];
      if (cur is Map && p is String) {
        cur[p] ??= next is int ? <dynamic>[] : <String, dynamic>{};
        cur = cur[p];
      } else if (cur is List && p is int) {
        cur = cur[p];
      }
    }
    final Object last = path.last;
    if (cur is Map && last is String) {
      if (value == null) {
        cur.remove(last);
      } else {
        cur[last] = value;
      }
    } else if (cur is List && last is int) {
      cur[last] = value;
    }
    if (!_dirty) {
      setState(() => _dirty = true);
    }
  }

  /// _change edits the structure (adds or removes rows) and redraws the fields.
  void _change(void Function() edit) {
    setState(() {
      edit();
      _dirty = true;
      _gen++;
    });
  }

  // ---- actions ----

  Future<void> _run(Future<void> Function() job, String done) async {
    setState(() => _busy = true);
    try {
      await job();
      if (mounted) {
        showDone(context, done);
      }
    } on Object catch (e) {
      if (mounted) {
        showError(context, e);
      }
    } finally {
      if (mounted) {
        setState(() => _busy = false);
      }
    }
  }

  Future<void> _startEditing() => _run(() async {
        if (_live != null) {
          await _s.api.post('/v1/admin/pricing/drafts', body: <String, dynamic>{'from_version': _live, 'note': 'Edited on the Pricing page'});
        } else {
          final Map<String, dynamic> d = await _s.api.get('/v1/admin/pricing/default');
          await _s.api.post('/v1/admin/pricing/drafts', body: <String, dynamic>{'config': d['config'], 'note': 'Suggested starting prices'});
        }
        await _load();
      }, 'Draft ready. Change what you need, then save.');

  Future<void> _saveDraft() async {
    if (_draft == null || _cfg == null) {
      return;
    }
    await _s.api.put('/v1/admin/pricing/drafts/$_draft', body: <String, dynamic>{'config': _cfg, 'note': 'Edited on the Pricing page'});
    if (mounted) {
      setState(() => _dirty = false);
    }
  }

  Future<void> _publish() async {
    if (_draft == null) {
      return;
    }
    if (!await confirmAction(
      context,
      title: 'Publish these prices?',
      lines: const <String>['New orders are priced with them from now on.', 'Orders already placed keep the prices they were placed with.'],
      confirmLabel: 'Publish',
    )) {
      return;
    }
    await _run(() async {
      if (_dirty) {
        await _saveDraft();
      }
      await _s.api.post('/v1/admin/pricing/versions/$_draft/publish');
      await _load();
    }, 'Published. New orders use these prices.');
  }

  Future<void> _copyToDraft(int version) => _run(() async {
        await _s.api.post('/v1/admin/pricing/drafts', body: <String, dynamic>{'from_version': version, 'note': 'Copied from v$version'});
        await _load();
      }, 'Draft made from v$version.');

  Future<void> _saveAisle(Map<String, dynamic> aisle) async {
    final int id = asInt(aisle['id']);
    final int? bp = _aisleEdits[id];
    if (bp == null) {
      return;
    }
    await _run(() async {
      final Map<String, dynamic> config = Map<String, dynamic>.of(asMap(aisle['config']));
      config['commission_bp'] = bp;
      await _s.api.put('/v1/admin/categories/$id/config', body: config);
      aisle['config'] = config;
      setState(() => _aisleEdits.remove(id));
    }, 'Commission saved for ${asString(aisle['name_en'])}.');
  }

  Future<void> _testOrder() async {
    if (_dirty) {
      try {
        await _saveDraft();
      } on Object catch (e) {
        if (mounted) {
          showError(context, e);
        }
        return;
      }
    }
    if (!mounted) {
      return;
    }
    await showDialog<void>(context: context, builder: (BuildContext c) => _TestOrderDialog(session: _s, version: _draft ?? _live ?? 0));
  }

  // ---- page ----

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    if (_loading) {
      return const Center(child: CircularProgressIndicator());
    }
    if (_error != null) {
      return Padding(padding: EdgeInsets.all(hl.space.xl), child: ErrorPanel(error: _error!, onRetry: _load));
    }
    return Padding(
      padding: EdgeInsets.all(hl.space.xl),
      child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
        PageHeader(
          title: 'Pricing & commission',
          subtitle: 'Every amount in ₹, % and km. Changes reach customers only after you publish.',
          actions: _actions(),
        ),
        _statusLine(hl),
        SizedBox(height: hl.space.lg),
        Expanded(
          child: Row(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
            SizedBox(
              width: 230,
              child: Panel(
                padding: EdgeInsets.symmetric(vertical: hl.space.sm),
                child: Column(mainAxisSize: MainAxisSize.min, children: <Widget>[
                  for (final (String key, String label, IconData icon) in _sections)
                    ListTile(
                      dense: true,
                      selected: _section == key,
                      leading: Icon(icon, size: 20),
                      title: Text(label),
                      onTap: () => setState(() => _section = key),
                    ),
                ]),
              ),
            ),
            SizedBox(width: hl.space.lg),
            Expanded(
              child: _cfg == null && _section != 'history'
                  ? Panel(child: Text('No prices yet. Press "Start editing" to begin from the suggested prices.', style: hl.type.body))
                  : ListView(key: ValueKey<String>('$_section/$_gen'), children: _sectionBody(hl)),
            ),
          ]),
        ),
      ]),
    );
  }

  List<Widget> _actions() {
    final bool canEdit = _s.isOwner || _s.canFinance;
    return <Widget>[
      if (canEdit && _draft == null)
        FilledButton.icon(onPressed: _busy ? null : _startEditing, icon: const Icon(FluentIcons.edit_24_regular), label: const Text('Start editing')),
      if (_editable)
        OutlinedButton.icon(
          onPressed: _busy || !_dirty ? null : () => _run(_saveDraft, 'Draft saved.'),
          icon: const Icon(FluentIcons.save_24_regular),
          label: const Text('Save draft'),
        ),
      if (_cfg != null)
        OutlinedButton.icon(onPressed: _busy ? null : _testOrder, icon: const Icon(FluentIcons.calculator_24_regular), label: const Text('Test an order')),
      if (_s.isOwner && _draft != null)
        FilledButton.icon(onPressed: _busy ? null : _publish, icon: const Icon(FluentIcons.rocket_24_regular), label: const Text('Publish')),
    ];
  }

  Widget _statusLine(HlThemeData hl) {
    final String text;
    if (_draft != null) {
      text = 'You are editing draft v$_draft${_live == null ? '' : ' (customers still see v$_live)'}.${_dirty ? ' Unsaved changes.' : ''}';
    } else if (_live != null) {
      text = 'Customers see v$_live. Press "Start editing" to change it: you work on a copy until you publish.';
    } else {
      text = 'Nothing published yet.';
    }
    return Panel(
      padding: EdgeInsets.symmetric(horizontal: hl.space.lg, vertical: hl.space.md),
      child: Row(children: <Widget>[
        Icon(_draft != null ? FluentIcons.edit_24_regular : FluentIcons.lock_closed_24_regular, size: 20, color: hl.colors.accent),
        SizedBox(width: hl.space.sm),
        Expanded(child: Text(text, style: hl.type.label)),
      ]),
    );
  }

  List<Widget> _sectionBody(HlThemeData hl) => switch (_section) {
        'commission' => _commission(hl),
        'fees' => _fees(hl),
        'riders' => _riders(hl),
        'tiers' => _tierOptions(hl),
        'limits' => _limits(hl),
        'tax' => _tax(hl),
        'parcel' => _parcel(hl),
        'booking' => _booking(hl),
        _ => _history(hl),
      };

  // ---- sections ----

  List<Widget> _commission(HlThemeData hl) {
    final Map<String, dynamic> tierBP = asMap(_get(<Object>['commission', 'tier_bp']));
    return <Widget>[
      _card(hl, 'Commission from shops', 'Taken from the shop on the value of goods sold. An aisle with its own rate (below) uses that instead.', <Widget>[
        _wrap(hl, <Widget>[
          _num('Default commission', <Object>['commission', 'default_bp'], _Unit.percent),
          _num('Fixed fee per order', <Object>['commission', 'fixed_per_order_paise'], _Unit.rupees),
        ]),
        SizedBox(height: hl.space.md),
        Text('Different rate for one delivery option (leave empty to use the default)', style: hl.type.label),
        SizedBox(height: hl.space.sm),
        _wrap(hl, <Widget>[
          for (final MapEntry<String, String> t in _tiers.entries)
            _num(t.value, <Object>['commission', 'tier_bp', t.key], _Unit.percent, optional: true, present: tierBP.containsKey(t.key)),
        ]),
      ]),
      _aisleCard(hl),
      _card(hl, 'Shop token fee per delivered order', 'What a shop pays for each delivered order, by order value.', <Widget>[
        _valueSlabs(hl, <Object>['shop_fee', 'slabs'], 'Orders up to'),
        SizedBox(height: hl.space.md),
        Text('When the customer collects from the shop', style: hl.type.label),
        _valueSlabs(hl, <Object>['shop_fee', 'pickup_slabs'], 'Orders up to'),
        if (asMap(_get(<Object>['shop_fee', 'by_service'])).isNotEmpty ||
            asMap(_get(<Object>['shop_fee', 'by_city'])).isNotEmpty ||
            asMap(_get(<Object>['shop_fee', 'by_zone'])).isNotEmpty)
          Padding(
            padding: EdgeInsets.only(top: hl.space.sm),
            child: Text('Some services, cities or zones have their own token fee. They are kept as they are.', style: hl.type.caption),
          ),
      ]),
    ];
  }

  Widget _aisleCard(HlThemeData hl) {
    final List<Map<String, dynamic>> rows = List<Map<String, dynamic>>.of(_aisles)
      ..sort((Map<String, dynamic> a, Map<String, dynamic> b) {
        final int s = asString(a['service_key']).compareTo(asString(b['service_key']));
        return s != 0 ? s : asString(a['name_en']).compareTo(asString(b['name_en']));
      });
    return _card(
      hl,
      'Commission by aisle',
      'Saved straight away (no publish needed). 0% means the aisle uses the default commission above.',
      <Widget>[
        if (rows.isEmpty) Text('No aisles to show.', style: hl.type.caption),
        for (final Map<String, dynamic> a in rows)
          Padding(
            padding: EdgeInsets.only(bottom: hl.space.xs),
            child: Row(children: <Widget>[
              SizedBox(width: 170, child: Text(words(asString(a['service_key'])), style: hl.type.caption)),
              Expanded(child: Text(asString(a['name_en']), style: hl.type.label)),
              SizedBox(
                width: 130,
                child: TextFormField(
                  key: ValueKey<String>('aisle-${asInt(a['id'])}-$_gen'),
                  initialValue: _show(asInt(asMap(a['config'])['commission_bp']), _Unit.percent),
                  enabled: _s.isOwner || _s.canFinance,
                  decoration: const InputDecoration(isDense: true, suffixText: '%'),
                  keyboardType: const TextInputType.numberWithOptions(decimal: true),
                  inputFormatters: <TextInputFormatter>[FilteringTextInputFormatter.allow(RegExp(r'[0-9.]'))],
                  onChanged: (String v) => setState(() => _aisleEdits[asInt(a['id'])] = _parse(v, _Unit.percent)),
                ),
              ),
              SizedBox(width: hl.space.sm),
              TextButton(
                onPressed: _busy || !_aisleEdits.containsKey(asInt(a['id'])) ? null : () => _saveAisle(a),
                child: const Text('Save'),
              ),
            ]),
          ),
      ],
    );
  }

  List<Widget> _fees(HlThemeData hl) {
    final List<dynamic> rules = (_get(<Object>['fee_rules']) as List<dynamic>?) ?? <dynamic>[];
    return <Widget>[
      for (int i = 0; i < rules.length; i++) _feeRule(hl, i),
      if (_editable)
        Align(
          alignment: Alignment.centerLeft,
          child: OutlinedButton.icon(
            onPressed: () => _change(() {
              _cfg!['fee_rules'] = <dynamic>[
                ...rules,
                <String, dynamic>{
                  'id': 'fee-${DateTime.now().millisecondsSinceEpoch}',
                  'name': 'New fee',
                  'type': 'platform',
                  'enabled': false,
                  'priority': 0,
                  'scope': <String, dynamic>{'level': 'global'},
                  'conditions': <String, dynamic>{},
                  'formula': <String, dynamic>{'kind': 'flat', 'flat_paise': 0},
                },
              ];
            }),
            icon: const Icon(FluentIcons.add_24_regular),
            label: const Text('Add a fee'),
          ),
        ),
    ];
  }

  Widget _feeRule(HlThemeData hl, int i) {
    final List<Object> base = <Object>['fee_rules', i];
    final Map<String, dynamic> rule = asMap(_get(base));
    final String kind = asString(asMap(rule['formula'])['kind'], 'flat');
    final List<String> tiers = _list(asMap(rule['conditions'])['tiers']).map((dynamic t) => '$t').toList();
    final Map<String, dynamic> scope = asMap(rule['scope']);
    final String level = asString(scope['level'], 'global');
    return _card(
      hl,
      asString(rule['name'], 'Fee'),
      level == 'global' ? 'Applies everywhere.' : 'Applies only to ${words(level)} ${asString(scope['id'])}.',
      <Widget>[
        Row(children: <Widget>[
          Switch(value: rule['enabled'] == true, onChanged: _editable ? (bool v) => _change(() => _set(<Object>[...base, 'enabled'], v)) : null),
          SizedBox(width: hl.space.sm),
          Text(rule['enabled'] == true ? 'On' : 'Off', style: hl.type.label),
          const Spacer(),
          if (_editable)
            TextButton.icon(
              onPressed: () => _change(() => (_cfg!['fee_rules'] as List<dynamic>).removeAt(i)),
              icon: const Icon(FluentIcons.delete_24_regular),
              label: const Text('Remove'),
            ),
        ]),
        _wrap(hl, <Widget>[
          _text('Name (only you see it)', <Object>[...base, 'name']),
          _text('Name customers see', <Object>[...base, 'label'], hint: _feeTypes[asString(rule['type'])]),
          _choice('Kind of fee', <Object>[...base, 'type'], _feeTypes),
        ]),
        SizedBox(height: hl.space.md),
        Text('How much', style: hl.type.label),
        SizedBox(height: hl.space.xs),
        Wrap(spacing: hl.space.sm, children: <Widget>[
          for (final (String k, String label) in const <(String, String)>[('flat', 'Fixed amount'), ('percent', '% of items'), ('distance_slabs', 'By distance')])
            ChoiceChip(
              label: Text(label),
              selected: kind == k,
              onSelected: _editable
                  ? (_) => _change(() {
                        _set(<Object>[...base, 'formula', 'kind'], k);
                        if (k == 'distance_slabs' && _list(_get(<Object>[...base, 'formula', 'slabs'])).isEmpty) {
                          _set(<Object>[...base, 'formula', 'slabs'], <dynamic>[
                            <String, dynamic>{'up_to_m': 2000, 'fee_paise': 2500},
                          ]);
                        }
                      })
                  : null,
            ),
        ]),
        SizedBox(height: hl.space.sm),
        if (kind == 'flat') _wrap(hl, <Widget>[_num('Amount', <Object>[...base, 'formula', 'flat_paise'], _Unit.rupees)]),
        if (kind == 'percent')
          _wrap(hl, <Widget>[
            _num('Percent of items', <Object>[...base, 'formula', 'percent_bp'], _Unit.percent),
            _num('At least', <Object>[...base, 'formula', 'min_paise'], _Unit.rupees, help: '0 = no minimum'),
            _num('At most', <Object>[...base, 'formula', 'max_paise'], _Unit.rupees, help: '0 = no maximum'),
          ]),
        if (kind == 'distance_slabs') ...<Widget>[
          _distanceSlabs(hl, <Object>[...base, 'formula', 'slabs']),
          _wrap(hl, <Widget>[_num('Each km after the last step', <Object>[...base, 'formula', 'per_extra_km_paise'], _Unit.rupees)]),
        ],
        _wrap(hl, <Widget>[
          _num('Free when items cost at least', <Object>[...base, 'formula', 'free_above_cart_paise'], _Unit.rupees, help: '0 = never free'),
        ]),
        SizedBox(height: hl.space.md),
        Text('When it applies', style: hl.type.label),
        SizedBox(height: hl.space.xs),
        Wrap(spacing: hl.space.sm, runSpacing: hl.space.xs, children: <Widget>[
          for (final MapEntry<String, String> t in _tiers.entries)
            FilterChip(
              label: Text(t.value),
              selected: tiers.contains(t.key),
              onSelected: _editable
                  ? (bool on) => _change(() {
                        final List<String> next = <String>[...tiers.where((String x) => x != t.key), if (on) t.key];
                        _set(<Object>[...base, 'conditions', 'tiers'], next.isEmpty ? null : next);
                      })
                  : null,
            ),
        ]),
        Padding(
          padding: EdgeInsets.only(top: hl.space.xs),
          child: Text(tiers.isEmpty ? 'No option picked: it applies to every delivery option.' : 'Only on the delivery options picked.', style: hl.type.caption),
        ),
        _wrap(hl, <Widget>[
          _num('Only when items cost at least', <Object>[...base, 'conditions', 'min_cart_paise'], _Unit.rupees, help: '0 = any'),
          _num('Only when items cost at most', <Object>[...base, 'conditions', 'max_cart_paise'], _Unit.rupees, help: '0 = any'),
        ]),
      ],
    );
  }

  List<Widget> _riders(HlThemeData hl) {
    final Map<String, dynamic> vehicles = asMap(_get(<Object>['pilot_pay', 'vehicles']));
    final Map<String, dynamic> tokenFees = asMap(_get(<Object>['pilot_token_fee']));
    return <Widget>[
      for (final String v in _ordered(vehicles.keys))
        _card(hl, _vehicles[v] ?? words(v), 'What a rider on this vehicle earns per delivery.', <Widget>[
          _wrap(hl, <Widget>[
            _num('Base pay', <Object>['pilot_pay', 'vehicles', v, 'base_paise'], _Unit.rupees),
            _num('Base covers the first', <Object>['pilot_pay', 'vehicles', v, 'free_distance_m'], _Unit.km),
            _num('Each km after that', <Object>['pilot_pay', 'vehicles', v, 'per_km_paise'], _Unit.rupees),
            _num('Each extra stop', <Object>['pilot_pay', 'vehicles', v, 'per_extra_stop_paise'], _Unit.rupees),
            _num('Route bonus', <Object>['pilot_pay', 'vehicles', v, 'route_bonus_paise'], _Unit.rupees),
            _num('Longest instant trip', <Object>['pilot_pay', 'vehicles', v, 'max_instant_m'], _Unit.km),
            _num('Average speed (km/h)', <Object>['pilot_pay', 'vehicles', v, 'speed_kmh'], _Unit.count),
          ]),
        ]),
      _card(hl, 'Bonuses', 'Added to every delivery while the zone has rain mode or busy time on.', <Widget>[
        _wrap(hl, <Widget>[
          _num('Rain bonus', <Object>['pilot_pay', 'rain_bonus_paise'], _Unit.rupees),
          _num('Busy-time bonus', <Object>['pilot_pay', 'surge_bonus_paise'], _Unit.rupees),
        ]),
      ]),
      for (final String v in _ordered(tokenFees.keys))
        _card(hl, 'Rider token fee: ${_vehicles[v] ?? words(v)}', 'What the rider pays the platform per delivery, by trip length.', <Widget>[
          _distanceSlabs(hl, <Object>['pilot_token_fee', v, 'slabs']),
          _wrap(hl, <Widget>[_num('Each km after the last step', <Object>['pilot_token_fee', v, 'per_extra_km_paise'], _Unit.rupees)]),
        ]),
      if (_editable && _vehicles.keys.any((String v) => !tokenFees.containsKey(v)))
        _card(hl, 'Rider token fee', 'What a rider pays the platform per delivery. None is set for these vehicles yet.', <Widget>[
          Wrap(spacing: hl.space.sm, runSpacing: hl.space.sm, children: <Widget>[
            for (final String v in _vehicles.keys.where((String v) => !tokenFees.containsKey(v)))
              OutlinedButton.icon(
                onPressed: () => _change(() => _set(<Object>['pilot_token_fee', v], <String, dynamic>{
                      'slabs': <dynamic>[
                        <String, dynamic>{'up_to_m': 3000, 'fee_paise': 0},
                      ],
                      'per_extra_km_paise': 0,
                    })),
                icon: const Icon(FluentIcons.add_24_regular),
                label: Text('Add for ${_vehicles[v]}'),
              ),
          ]),
        ]),
    ];
  }

  List<Widget> _tierOptions(HlThemeData hl) {
    final Map<String, dynamic> tiers = asMap(_get(<Object>['tiers']));
    return <Widget>[
      for (final String k in <String>[..._tiers.keys.where(tiers.containsKey), ...tiers.keys.where((String k) => !_tiers.containsKey(k))])
        _card(hl, _tiers[k] ?? words(k), 'What customers are promised for this option.', <Widget>[
          _toggle('Offered to customers', <Object>['tiers', k, 'enabled']),
          _wrap(hl, <Widget>[
            _text('Name customers see', <Object>['tiers', k, 'label']),
            _text('Line under the name', <Object>['tiers', k, 'subtitle'], wide: true),
          ]),
          _wrap(hl, <Widget>[
            _num('Delivered within (minutes)', <Object>['tiers', k, 'promise_minutes'], _Unit.count),
            _num('Not before (minutes)', <Object>['tiers', k, 'earliest_minutes'], _Unit.count),
            if (k == 'same_day') ...<Widget>[
              _num('Order cut-off (hour, 0–23)', <Object>['tiers', k, 'cutoff_hour'], _Unit.count),
              _num('Delivered by (hour, 0–23)', <Object>['tiers', k, 'deliver_by_hour'], _Unit.count),
            ],
          ]),
        ]),
    ];
  }

  List<Widget> _limits(HlThemeData hl) => <Widget>[
        _card(hl, 'Order limits', 'Safety limits on every order.', <Widget>[
          _wrap(hl, <Widget>[
            _num('Smallest order (items)', <Object>['min_order_paise'], _Unit.rupees),
            _num('Largest order', <Object>['max_order_paise'], _Unit.rupees),
            _num('Largest cash order', <Object>['max_cash_paise'], _Unit.rupees),
            _num('Largest tip', <Object>['max_tip_paise'], _Unit.rupees),
          ]),
          _toggle('Round the total to the nearest ₹1', <Object>['round_to_rupee']),
        ]),
      ];

  List<Widget> _tax(HlThemeData hl) => <Widget>[
        _card(hl, 'GST', 'Check every rate with your CA before publishing.', <Widget>[
          _wrap(hl, <Widget>[
            _num('Goods (when the product has no rate)', <Object>['tax', 'goods_rate_bp'], _Unit.percent),
            _num('Platform and small cart fees', <Object>['tax', 'service_rate_bp'], _Unit.percent),
            _num('Delivery fees', <Object>['tax', 'delivery_rate_bp'], _Unit.percent, help: '0 = same as platform fees'),
            _num('On commission', <Object>['tax', 'commission_gst_rate_bp'], _Unit.percent),
            _num('On token fees', <Object>['tax', 'token_fee_gst_bp'], _Unit.percent, help: '0 = same as commission'),
          ]),
          _toggle('Coupon discounts lower the taxable value', <Object>['tax', 'discount_reduces_goods_value']),
        ]),
        _card(hl, 'TDS and TCS', 'Recovered from shops with their dues.', <Widget>[
          _wrap(hl, <Widget>[
            _num('TDS (Section 194-O)', <Object>['tax', 'tds_rate_bp'], _Unit.percent),
            _num('TCS (Section 52)', <Object>['tax', 'tcs_rate_bp'], _Unit.percent),
          ]),
        ]),
        _card(hl, 'Service codes (SAC) on invoices', null, <Widget>[
          _wrap(hl, <Widget>[
            _text('Delivery', <Object>['tax', 'delivery_sac']),
            _text('Platform fee', <Object>['tax', 'platform_sac']),
            _text('Commission', <Object>['tax', 'commission_sac']),
          ]),
        ]),
      ];

  List<Widget> _parcel(HlThemeData hl) {
    final Map<String, dynamic> vehicles = asMap(_get(<Object>['parcel', 'vehicles']));
    final Map<String, dynamic> slots = asMap(_get(<Object>['parcel', 'slot_adjust_bp']));
    return <Widget>[
      _card(hl, 'Parcel pick-up and drop', 'Customers sending their own packages.', <Widget>[
        _toggle('Offered to customers', <Object>['parcel', 'enabled']),
        _wrap(hl, <Widget>[
          _num('Each loader', <Object>['parcel', 'helper_paise'], _Unit.rupees),
          _num('Most loaders', <Object>['parcel', 'max_helpers'], _Unit.count),
          _num('Each extra stop', <Object>['parcel', 'stop_paise'], _Unit.rupees),
          _num('Most stops', <Object>['parcel', 'max_stops'], _Unit.count),
          _num('Rider\'s share', <Object>['parcel', 'pilot_share_bp'], _Unit.percent),
          _num('GST', <Object>['parcel', 'gst_rate_bp'], _Unit.percent),
          _text('SAC', <Object>['parcel', 'sac']),
        ]),
        if (slots.isNotEmpty) ...<Widget>[
          SizedBox(height: hl.space.md),
          Text('Price change by time slot (negative = cheaper)', style: hl.type.label),
          _wrap(hl, <Widget>[for (final String k in slots.keys) _num(words(k), <Object>['parcel', 'slot_adjust_bp', k], _Unit.percent, signed: true)]),
        ],
      ]),
      for (final String v in _ordered(vehicles.keys))
        _card(hl, 'Parcel by ${_vehicles[v] ?? words(v)}', null, <Widget>[
          _wrap(hl, <Widget>[
            _num('Base price', <Object>['parcel', 'vehicles', v, 'base_paise'], _Unit.rupees),
            _num('Base covers the first', <Object>['parcel', 'vehicles', v, 'free_distance_m'], _Unit.km),
            _num('Each km after that', <Object>['parcel', 'vehicles', v, 'per_km_paise'], _Unit.rupees),
            _num('Heaviest parcel', <Object>['parcel', 'vehicles', v, 'max_weight_g'], _Unit.kg),
            _num('Longest trip', <Object>['parcel', 'vehicles', v, 'max_distance_m'], _Unit.km),
          ]),
          _toggle('Loaders can come along', <Object>['parcel', 'vehicles', v, 'helpers_allowed']),
        ]),
      _card(hl, 'Extra for weight', null, <Widget>[_weightSlabs(hl, <Object>['parcel', 'weight_slabs'])]),
    ];
  }

  List<Widget> _booking(HlThemeData hl) => <Widget>[
        _card(hl, 'Home services', 'The parts of a booking the platform prices. Job prices come from each service partner.', <Widget>[
          _wrap(hl, <Widget>[
            _num('Visit charge', <Object>['booking', 'visit_paise'], _Unit.rupees),
            _num('No visit charge when the job costs at least', <Object>['booking', 'free_visit_above_paise'], _Unit.rupees),
            _num('GST', <Object>['booking', 'gst_rate_bp'], _Unit.percent),
            _text('SAC', <Object>['booking', 'sac']),
          ]),
        ]),
      ];

  List<Widget> _history(HlThemeData hl) => <Widget>[
        _card(hl, 'Versions', 'Every published price list is kept. Copy an old one to a draft to go back to it.', <Widget>[
          for (final Map<String, dynamic> v in _versions)
            ListTile(
              contentPadding: EdgeInsets.zero,
              leading: Pill(text: words(asString(v['status'])), colour: asString(v['status']) == 'published' ? hl.colors.success : hl.colors.accent),
              title: Text('v${asInt(v['version'])}  ${asString(v['note'])}'),
              subtitle: Text('Made ${formatWhen(v['created_at'])}${v['published_at'] == null ? '' : ' · published ${formatWhen(v['published_at'])}'}'),
              trailing: (_s.isOwner || _s.canFinance) && asString(v['status']) != 'draft' && _draft == null
                  ? TextButton(onPressed: _busy ? null : () => _copyToDraft(asInt(v['version'])), child: const Text('Copy to draft'))
                  : null,
            ),
        ]),
      ];

  // ---- building blocks ----

  List<String> _ordered(Iterable<String> keys) => <String>[
        ..._vehicles.keys.where(keys.contains),
        ...keys.where((String k) => !_vehicles.containsKey(k)),
      ];

  Widget _card(HlThemeData hl, String title, String? note, List<Widget> children) => Padding(
        padding: EdgeInsets.only(bottom: hl.space.lg),
        child: Panel(
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
            Text(title, style: hl.type.heading),
            if (note != null) ...<Widget>[SizedBox(height: hl.space.xs), Text(note, style: hl.type.caption)],
            SizedBox(height: hl.space.md),
            ...children,
          ]),
        ),
      );

  Widget _wrap(HlThemeData hl, List<Widget> children) => Padding(
        padding: EdgeInsets.only(bottom: hl.space.sm),
        child: Wrap(spacing: hl.space.md, runSpacing: hl.space.md, children: children),
      );

  static String _show(int stored, _Unit unit) {
    String trim(double d) {
      final String s = d.toStringAsFixed(2);
      return s.contains('.') ? s.replaceFirst(RegExp(r'\.?0+$'), '') : s;
    }

    return switch (unit) {
      _Unit.rupees || _Unit.percent => trim(stored / 100),
      _Unit.km || _Unit.kg => trim(stored / 1000),
      _Unit.count => '$stored',
    };
  }

  static int _parse(String text, _Unit unit) {
    final double v = double.tryParse(text.trim()) ?? 0;
    return switch (unit) {
      _Unit.rupees || _Unit.percent => (v * 100).round(),
      _Unit.km || _Unit.kg => (v * 1000).round(),
      _Unit.count => v.round(),
    };
  }

  /// _num is a number field. optional fields show empty when [present] is false and remove the
  /// value when cleared (an empty per-option commission falls back to the default).
  Widget _num(String label, List<Object> path, _Unit unit, {String? help, bool optional = false, bool present = true, bool signed = false}) {
    final dynamic raw = _get(path);
    final String initial = optional && !present ? '' : _show(raw is num ? raw.round() : 0, unit);
    return SizedBox(
      width: 230,
      child: TextFormField(
        key: ValueKey<String>('${path.join('/')}-$_gen'),
        initialValue: initial,
        enabled: _editable,
        decoration: InputDecoration(
          labelText: label,
          helperText: help,
          prefixText: unit == _Unit.rupees ? '₹ ' : null,
          suffixText: switch (unit) { _Unit.percent => '%', _Unit.km => 'km', _Unit.kg => 'kg', _ => null },
        ),
        keyboardType: TextInputType.numberWithOptions(decimal: unit != _Unit.count, signed: signed),
        inputFormatters: <TextInputFormatter>[FilteringTextInputFormatter.allow(RegExp(signed ? r'[-0-9.]' : r'[0-9.]'))],
        onChanged: (String v) => _set(path, optional && v.trim().isEmpty ? null : _parse(v, unit)),
      ),
    );
  }

  Widget _text(String label, List<Object> path, {String? hint, bool wide = false}) => SizedBox(
        width: wide ? 476 : 230,
        child: TextFormField(
          key: ValueKey<String>('${path.join('/')}-$_gen'),
          initialValue: asString(_get(path)),
          enabled: _editable,
          decoration: InputDecoration(labelText: label, hintText: hint),
          onChanged: (String v) => _set(path, v),
        ),
      );

  Widget _choice(String label, List<Object> path, Map<String, String> options) {
    final String value = asString(_get(path));
    return SizedBox(
      width: 230,
      child: DropdownButtonFormField<String>(
        key: ValueKey<String>('${path.join('/')}-$_gen'),
        initialValue: options.containsKey(value) ? value : null,
        decoration: InputDecoration(labelText: label),
        items: <DropdownMenuItem<String>>[
          for (final MapEntry<String, String> o in options.entries) DropdownMenuItem<String>(value: o.key, child: Text(o.value)),
        ],
        onChanged: _editable ? (String? v) => _change(() => _set(path, v)) : null,
      ),
    );
  }

  Widget _toggle(String label, List<Object> path) => Row(mainAxisSize: MainAxisSize.min, children: <Widget>[
        Switch(value: _get(path) == true, onChanged: _editable ? (bool v) => _change(() => _set(path, v)) : null),
        const SizedBox(width: 8),
        Text(label),
      ]);

  /// _steps lists rows of a slab table with add and remove.
  Widget _steps(HlThemeData hl, List<Object> path, Widget Function(int i) row, Map<String, dynamic> Function(Map<String, dynamic>? last) fresh) {
    final List<dynamic> rows = _list(_get(path));
    return Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
      for (int i = 0; i < rows.length; i++)
        Padding(
          padding: EdgeInsets.only(bottom: hl.space.sm),
          child: Row(mainAxisSize: MainAxisSize.min, children: <Widget>[
            row(i),
            if (_editable)
              IconButton(
                tooltip: 'Remove this step',
                onPressed: () => _change(() => (_get(path) as List<dynamic>).removeAt(i)),
                icon: const Icon(FluentIcons.dismiss_24_regular),
              ),
          ]),
        ),
      if (rows.isEmpty) Padding(padding: EdgeInsets.only(bottom: hl.space.sm), child: Text('No steps: nothing is charged.', style: hl.type.caption)),
      if (_editable)
        TextButton.icon(
          onPressed: () => _change(() {
            final List<dynamic> list = List<dynamic>.of(rows)..add(fresh(rows.isEmpty ? null : asMap(rows.last)));
            _set(path, list);
          }),
          icon: const Icon(FluentIcons.add_24_regular),
          label: const Text('Add a step'),
        ),
    ]);
  }

  Widget _distanceSlabs(HlThemeData hl, List<Object> path) => _steps(
        hl,
        path,
        (int i) => Wrap(spacing: hl.space.md, children: <Widget>[
          _num('Up to', <Object>[...path, i, 'up_to_m'], _Unit.km),
          _num('Costs', <Object>[...path, i, 'fee_paise'], _Unit.rupees),
        ]),
        (Map<String, dynamic>? last) => <String, dynamic>{'up_to_m': asInt(last?['up_to_m']) + 2000, 'fee_paise': asInt(last?['fee_paise'])},
      );

  Widget _valueSlabs(HlThemeData hl, List<Object> path, String upTo) => _steps(
        hl,
        path,
        (int i) => Wrap(spacing: hl.space.md, children: <Widget>[
          _num(upTo, <Object>[...path, i, 'up_to_paise'], _Unit.rupees),
          _num('Fee', <Object>[...path, i, 'fee_paise'], _Unit.rupees),
        ]),
        (Map<String, dynamic>? last) => <String, dynamic>{'up_to_paise': asInt(last?['up_to_paise']) + 50000, 'fee_paise': asInt(last?['fee_paise'])},
      );

  Widget _weightSlabs(HlThemeData hl, List<Object> path) => _steps(
        hl,
        path,
        (int i) => Wrap(spacing: hl.space.md, children: <Widget>[
          _num('Up to', <Object>[...path, i, 'up_to_g'], _Unit.kg),
          _num('Extra', <Object>[...path, i, 'extra_paise'], _Unit.rupees),
        ]),
        (Map<String, dynamic>? last) => <String, dynamic>{'up_to_g': asInt(last?['up_to_g']) + 5000, 'extra_paise': asInt(last?['extra_paise'])},
      );
}

/// _list reads a JSON list (empty when missing).
List<dynamic> _list(Object? v) => v is List<dynamic> ? v : <dynamic>[];

/// _TestOrderDialog prices a sample order with the draft (or live) prices and shows the bill and
/// who earns what.
class _TestOrderDialog extends StatefulWidget {
  const _TestOrderDialog({required this.session, required this.version});

  final Session session;
  final int version;

  @override
  State<_TestOrderDialog> createState() => _TestOrderDialogState();
}

class _TestOrderDialogState extends State<_TestOrderDialog> {
  final TextEditingController _price = TextEditingController(text: '199');
  final TextEditingController _mrp = TextEditingController(text: '249');
  final TextEditingController _qty = TextEditingController(text: '2');
  final TextEditingController _km = TextEditingController(text: '2.5');
  final TextEditingController _tip = TextEditingController(text: '0');
  String _tier = 'instant';
  String _pay = 'upi_store';
  String _vehicle = 'bike';
  bool _rain = false;
  bool _busyTime = false;
  bool _working = false;
  Map<String, dynamic>? _bill;
  Object? _error;

  @override
  void dispose() {
    for (final TextEditingController c in <TextEditingController>[_price, _mrp, _qty, _km, _tip]) {
      c.dispose();
    }
    super.dispose();
  }

  int _paise(TextEditingController c) => ((double.tryParse(c.text.trim()) ?? 0) * 100).round();

  Future<void> _price_() async {
    setState(() {
      _working = true;
      _error = null;
    });
    try {
      final Map<String, dynamic> out = await widget.session.api.post('/v1/admin/pricing/simulate', body: <String, dynamic>{
        'version': widget.version,
        'items': <Map<String, dynamic>>[
          <String, dynamic>{'name': 'Sample item', 'unit_price_paise': _paise(_price), 'mrp_paise': _paise(_mrp), 'qty': int.tryParse(_qty.text.trim()) ?? 1, 'commission_bp': 0},
        ],
        'tier': _tier,
        'payment_method': _pay,
        'distance_m': ((double.tryParse(_km.text.trim()) ?? 0) * 1000).round(),
        'tip_paise': _paise(_tip),
        'surge_active': _busyTime,
        'rain_mode': _rain,
        'customer_state_code': '23',
        'vehicle': _vehicle,
        'service': '',
        'pickup': false,
      });
      if (mounted) {
        setState(() => _bill = out);
      }
    } on Object catch (e) {
      if (mounted) {
        setState(() => _error = e);
      }
    } finally {
      if (mounted) {
        setState(() => _working = false);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    Widget field(String label, TextEditingController c, {String? prefix, String? suffix}) => SizedBox(
          width: 150,
          child: TextField(
            controller: c,
            decoration: InputDecoration(labelText: label, prefixText: prefix, suffixText: suffix),
            keyboardType: const TextInputType.numberWithOptions(decimal: true),
            inputFormatters: <TextInputFormatter>[FilteringTextInputFormatter.allow(RegExp(r'[0-9.]'))],
          ),
        );
    Widget pick(String label, String value, Map<String, String> options, ValueChanged<String> on) => SizedBox(
          width: 200,
          child: DropdownButtonFormField<String>(
            initialValue: value,
            decoration: InputDecoration(labelText: label),
            items: <DropdownMenuItem<String>>[for (final MapEntry<String, String> o in options.entries) DropdownMenuItem<String>(value: o.key, child: Text(o.value))],
            onChanged: (String? v) => setState(() => on(v ?? value)),
          ),
        );
    return AlertDialog(
      title: Text(widget.version == 0 ? 'Test an order' : 'Test an order on v${widget.version}'),
      content: SizedBox(
        width: 720,
        child: SingleChildScrollView(
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, mainAxisSize: MainAxisSize.min, children: <Widget>[
            Wrap(spacing: hl.space.md, runSpacing: hl.space.md, children: <Widget>[
              field('Item price', _price, prefix: '₹ '),
              field('Item MRP', _mrp, prefix: '₹ '),
              field('Quantity', _qty),
              field('Distance', _km, suffix: 'km'),
              field('Tip', _tip, prefix: '₹ '),
              pick('Delivery option', _tier, _tiers, (String v) => _tier = v),
              pick('Payment', _pay, const <String, String>{'upi_store': 'UPI to shop', 'upi_at_door': 'UPI at door', 'cash': 'Cash', 'razorpay': 'Card or net banking'}, (String v) => _pay = v),
              pick('Rider vehicle', _vehicle, _vehicles, (String v) => _vehicle = v),
            ]),
            Row(children: <Widget>[
              Checkbox(value: _rain, onChanged: (bool? v) => setState(() => _rain = v == true)),
              const Text('Raining'),
              SizedBox(width: hl.space.lg),
              Checkbox(value: _busyTime, onChanged: (bool? v) => setState(() => _busyTime = v == true)),
              const Text('Busy time'),
            ]),
            if (_error != null) Text(errorText(_error!), style: hl.type.label.copyWith(color: hl.colors.danger)),
            if (_bill != null) ...<Widget>[SizedBox(height: hl.space.md), _BillView(bill: _bill!)],
          ]),
        ),
      ),
      actions: <Widget>[
        TextButton(onPressed: () => Navigator.of(context).pop(), child: const Text('Close')),
        FilledButton.icon(onPressed: _working ? null : _price_, icon: const Icon(FluentIcons.calculator_24_regular), label: const Text('Work out the bill')),
      ],
    );
  }
}

/// _BillView shows a priced sample order: what the customer pays, and who gets what.
class _BillView extends StatelessWidget {
  const _BillView({required this.bill});

  final Map<String, dynamic> bill;

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    final Map<String, dynamic> settle = asMap(bill['settlement']);
    final Map<String, dynamic> split = asMap(bill['split']);
    Widget line(String label, int paise, {bool strong = false}) => Padding(
          padding: EdgeInsets.symmetric(vertical: hl.space.xs / 2),
          child: Row(children: <Widget>[
            Expanded(child: Text(label, style: strong ? hl.type.heading : hl.type.body)),
            Text(rupees(paise), style: strong ? hl.type.heading : hl.type.label),
          ]),
        );
    final int taxOnTop = asInt(bill['tax_paise']);
    return Row(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
      Expanded(
        child: Panel(
          child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
            Text('Customer pays', style: hl.type.label),
            SizedBox(height: hl.space.sm),
            line('Items', asInt(bill['item_total_paise'])),
            if (asInt(bill['discount_paise']) > 0) line('Discount', -asInt(bill['discount_paise'])),
            for (final Map<String, dynamic> f in asMapList(bill['fees']))
              line(
                asInt(f['amount_paise']) == 0 && asInt(f['original_paise']) > 0
                    ? '${asString(f['label'])} (free, was ${rupees(asInt(f['original_paise']))})'
                    : asString(f['label']),
                asInt(f['amount_paise']),
              ),
            if (taxOnTop > 0) line('GST on fees', taxOnTop),
            if (asInt(bill['tip_paise']) > 0) line('Tip', asInt(bill['tip_paise'])),
            if (asInt(bill['rounding_paise']) != 0) line('Rounding', asInt(bill['rounding_paise'])),
            const Divider(),
            line('Total', asInt(bill['total_paise']), strong: true),
          ]),
        ),
      ),
      SizedBox(width: hl.space.md),
      Expanded(
        child: Panel(
          child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
            Text('Who gets what', style: hl.type.label),
            SizedBox(height: hl.space.sm),
            line('Shop', asInt(split['store_paise'])),
            line('Rider', asInt(split['pilot_paise'])),
            line('Platform (fees paid by the customer)', asInt(split['platform_paise'])),
            const Divider(),
            line('Commission (${(asInt(settle['commission_bp']) / 100).toStringAsFixed(1)}%)', asInt(settle['commission_paise'])),
            if (asInt(settle['fixed_fee_paise']) > 0) line('Fixed fee per order', asInt(settle['fixed_fee_paise'])),
            line('Shop token fee', asInt(bill['shop_fee_paise'])),
            line('Rider token fee', asInt(bill['pilot_token_fee_paise'])),
            line('GST on token fees', asInt(bill['gst_on_fees_paise'])),
            const Divider(),
            line('Platform earns', asInt(bill['platform_earning_paise']), strong: true),
          ]),
        ),
      ),
    ]);
  }
}
