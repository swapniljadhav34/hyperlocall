// Running the business: store settings (open/busy, prep time, delivery radius, cash, scheduled
// orders, holidays, the UPI ID customers pay, the directory contact for directory-only services, the
// shop's hero photo), staff and their shifts, licences and renewals, purchase orders and goods
// received, and stock counts. Owner/manager-only actions are refused by the server for staff too.

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import '../router.dart';
import '../state.dart';
import '../ui.dart';
import 'onboarding.dart';
import 'products.dart';

/// StoreSettingsScreen edits how the store takes orders.
class StoreSettingsScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const StoreSettingsScreen({super.key});

  @override
  ConsumerState<StoreSettingsScreen> createState() => _StoreSettingsScreenState();
}

/// _StoreSettingsScreenState holds the form (filled once the store loads).
class _StoreSettingsScreenState extends ConsumerState<StoreSettingsScreen> {
  /// _name, _about, _prep, _radius and _capacity are the typed settings.
  final TextEditingController _name = TextEditingController(),
      _about = TextEditingController(),
      _prep = TextEditingController(),
      _radius = TextEditingController(),
      _capacity = TextEditingController(),
      _phone = TextEditingController();

  /// _cash and _scheduled are the switches.
  bool _cash = false, _scheduled = false, _whatsapp = false;

  /// _holidays are the closed days (YYYY-MM-DD).
  List<String> _holidays = <String>[];

  /// _filled is true once the form holds the store's values.
  bool _filled = false;

  /// _busy is true while saving.
  bool _busy = false;

  @override
  void dispose() {
    for (final TextEditingController c in <TextEditingController>[_name, _about, _prep, _radius, _capacity, _phone]) {
      c.dispose();
    }
    super.dispose();
  }

  /// _fill copies the store into the form once.
  void _fill(Map<String, dynamic> s) {
    if (_filled) {
      return;
    }
    _filled = true;
    _name.text = asString(s['name']);
    _about.text = asString(s['description']);
    _prep.text = '${asInt(s['prep_minutes'])}';
    _radius.text = '${asInt(s['delivery_radius_m']) ~/ 100 / 10}';
    _capacity.text = '${asInt(s['capacity_per_hour'])}';
    _cash = asBool(s['accepts_cash']);
    _scheduled = asBool(s['takes_scheduled']);
    _holidays = (s['holidays'] as List<dynamic>? ?? <dynamic>[]).map((dynamic d) => '$d').toList()..sort();
  }

  /// _run sends one change and reloads the store.
  Future<void> _run(Future<void> Function(HlApi api) call, String done) async {
    setState(() => _busy = true);
    try {
      await call(ref.read(apiProvider));
      ref.invalidate(storeProvider);
      if (mounted) {
        showHlToast(context, done);
      }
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

  /// _save sends the typed settings.
  Future<void> _save() {
    final double? km = double.tryParse(_radius.text.trim());
    return _run(
      (HlApi api) => api.patch('/v1/partner/store', body: <String, dynamic>{
        'name': _name.text.trim(),
        'description': _about.text.trim(),
        if (int.tryParse(_prep.text.trim()) != null) 'prep_minutes': int.parse(_prep.text.trim()),
        if (km != null) 'delivery_radius_m': (km * 1000).round(),
        if (int.tryParse(_capacity.text.trim()) != null) 'capacity_per_hour': int.parse(_capacity.text.trim()),
        'accepts_cash': _cash,
        'takes_scheduled': _scheduled,
      }),
      tr('Saved.'),
    );
  }

  /// _addHoliday picks a day the shop is closed.
  Future<void> _addHoliday() async {
    final DateTime now = DateTime.now();
    final DateTime? day = await showDatePicker(context: context, firstDate: now, lastDate: now.add(const Duration(days: 365)), initialDate: now);
    if (day == null) {
      return;
    }
    final String d = '${day.year.toString().padLeft(4, '0')}-${day.month.toString().padLeft(2, '0')}-${day.day.toString().padLeft(2, '0')}';
    if (_holidays.contains(d)) {
      return;
    }
    final List<String> next = <String>[..._holidays, d]..sort();
    await _setHolidays(next);
  }

  /// _setHolidays saves the closed days.
  Future<void> _setHolidays(List<String> days) async {
    await _run((HlApi api) => api.put('/v1/partner/store/holidays', body: <String, dynamic>{'days': days}), tr('Holidays saved.'));
    if (mounted) {
      setState(() => _holidays = days);
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final Map<String, dynamic> me = ref.watch(meProvider).value ?? <String, dynamic>{};
    final List<Map<String, dynamic>> services = ref.watch(myServicesProvider).value ?? <Map<String, dynamic>>[];
    final bool directory = services.any((Map<String, dynamic> s) => asString(s['mode']) == 'directory_lead_gen');
    return HlPage(
      title: tr('Store settings'),
      onBack: () => goBack(context, 'store_settings'),
      body: HlLoaded<Map<String, dynamic>>(
        future: ref.watch(storeProvider.future),
        onRetry: () => ref.invalidate(storeProvider),
        builder: (BuildContext c, Map<String, dynamic> s) {
          _fill(s);
          final bool open = asBool(s['is_open']);
          return ListView(padding: EdgeInsets.fromLTRB(t.space.lg, 0, t.space.lg, t.space.xxl), children: <Widget>[
            HlCard(
              child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
                SwitchRow(key: const ValueKey<String>('store-open'),
                  label: open ? tr('Open for orders') : tr('Closed for orders'), value: open, onChanged: _busy ? null : (bool v) => _run((HlApi api) => api.post('/v1/partner/store/open', body: <String, dynamic>{'open': v}), v ? tr('Open for orders.') : tr('Closed for orders.'))),
                if (open) ...<Widget>[
                  Text(tr('Too busy? Pause new orders for a while:'), style: t.type.caption),
                  SizedBox(height: t.space.xs),
                  Wrap(spacing: t.space.sm, children: <Widget>[
                    for (final int m in <int>[15, 30, 60])
                      HlChip(
                        label: tr('{m} min', {'m': m}),
                        selected: false,
                        onTap: _busy ? null : () => _run((HlApi api) => api.post('/v1/partner/store/busy', body: <String, dynamic>{'minutes': m}), tr('Paused for {m} minutes.', {'m': m})),
                      ),
                    if (asString(s['busy_until']).isNotEmpty)
                      HlChip(label: tr('Take orders again'), selected: false, onTap: _busy ? null : () => _run((HlApi api) => api.post('/v1/partner/store/busy', body: <String, dynamic>{'minutes': 0}), tr('Taking orders again.'))),
                  ]),
                ],
                if (!asBool(s['can_sell']) && asString(s['sell_block_reason']).isNotEmpty)
                  Padding(padding: EdgeInsets.only(top: t.space.sm), child: Text(asString(s['sell_block_reason']), style: t.type.caption.copyWith(color: t.colors.danger))),
              ]),
            ),
            SizedBox(height: t.space.lg),
            Text(tr('How you take orders'), style: t.type.heading),
            TextBox(controller: _name, label: tr('Shop name'), max: 80, example: 'Sharma General Store'),
            TextBox(controller: _about, label: tr('About the shop'), max: 300, example: tr('Fresh fruit, vegetables and daily needs')),
            TextBox(controller: _prep, label: tr('Minutes to pack an order'), example: '10', note: tr('How long you take to pack an order after it comes in.'), keyboard: TextInputType.number, max: 3),
            TextBox(controller: _radius, label: tr('Deliver up to (km)'), example: '3', note: tr('Customers farther away than this cannot order from you.'), keyboard: const TextInputType.numberWithOptions(decimal: true), max: 4),
            TextBox(controller: _capacity, label: tr('Orders you can pack in an hour'), example: '20', keyboard: TextInputType.number, max: 4),
            SwitchRow(label: tr('Take cash on delivery'), value: _cash, onChanged: (bool v) => setState(() => _cash = v)),
            SwitchRow(label: tr('Take orders for later slots'), value: _scheduled, onChanged: (bool v) => setState(() => _scheduled = v)),
            SizedBox(height: t.space.sm),
            PrimaryPill(key: const ValueKey<String>('store-save'), label: tr('Save'), phase: _busy ? ButtonPhase.loading : ButtonPhase.idle, onPressed: _busy || !isOwner(me) && !canManage(me) ? null : _save),
            SizedBox(height: t.space.xl),
            Text(tr('UPI for customer payments'), style: t.type.heading),
            Text(
              asString(s['upi_vpa']).isEmpty ? tr('Not set. Customers can only pay online through HyperLocall or in cash.') : tr('Customers pay {vpa} ({name}).', {'vpa': asString(s['upi_vpa']), 'name': asString(s['upi_payee_name'])}),
              style: t.type.caption,
            ),
            if (isOwner(me))
              Align(
                alignment: Alignment.centerLeft,
                child: SecondaryButton(
                  label: asString(s['upi_vpa']).isEmpty ? tr('Add UPI ID') : tr('Change UPI ID'),
                  compact: true,
                  onPressed: () async {
                    final bool? saved = await showHlSheet<bool>(context, builder: (BuildContext c) => const UpiForm());
                    if (saved == true) {
                      ref.invalidate(storeProvider);
                    }
                  },
                ),
              ),
            SizedBox(height: t.space.xl),
            Row(children: <Widget>[
              Expanded(child: Text(tr('Holidays'), style: t.type.heading)),
              SecondaryButton(key: const ValueKey<String>('holiday-add'), label: tr('Add a day'), compact: true, onPressed: _busy ? null : _addHoliday),
            ]),
            if (_holidays.isEmpty) Text(tr('No closed days planned.'), style: t.type.caption),
            Wrap(spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
              for (final String d in _holidays)
                HlChip(label: '$d ✕', selected: false, onTap: _busy ? null : () => _setHolidays(_holidays.where((String x) => x != d).toList())),
            ]),
            if (directory) ...<Widget>[
              SizedBox(height: t.space.xl),
              Text(tr('Contact in the directory'), style: t.type.heading),
              Text(tr('Customers see this number to call or message you.'), style: t.type.caption),
              TextBox(controller: _phone, label: tr('Phone number'), example: '9876543210', keyboard: TextInputType.phone, max: 13),
              SwitchRow(label: tr('This number has WhatsApp'), value: _whatsapp, onChanged: (bool v) => setState(() => _whatsapp = v)),
              Align(
                alignment: Alignment.centerLeft,
                child: SecondaryButton(
                  label: tr('Save contact'),
                  compact: true,
                  onPressed: _busy
                      ? null
                      : () => _run((HlApi api) => api.put('/v1/partner/store/directory-contact', body: <String, dynamic>{'phone': _phone.text.trim(), 'whatsapp': _whatsapp}), tr('Saved.')),
                ),
              ),
            ],
            SizedBox(height: t.space.xl),
            Text(tr('Store page'), style: t.type.heading),
            Text(tr('Photos, offers and best sellers on your shop page. HyperLocall checks it before it goes live.'), style: t.type.caption),
            SizedBox(height: t.space.sm),
            Align(
              alignment: Alignment.centerLeft,
              child: SecondaryButton(key: const ValueKey<String>('store-page'), label: tr('Design store page'), icon: FluentIcons.paint_brush_24_regular, compact: true, onPressed: () => context.push('/store-page')),
            ),
          ]);
        },
      ),
    );
  }
}

/// roleWords names a staff role.
String roleWords(String r) => switch (r) {
      'owner' => tr('Owner'),
      'manager' => tr('Manager'),
      'staff' => tr('Staff'),
      _ => r,
    };

/// weekdayWords are Monday..Sunday, short.
List<String> get weekdayWords => <String>[tr('Mon'), tr('Tue'), tr('Wed'), tr('Thu'), tr('Fri'), tr('Sat'), tr('Sun')];

/// StaffScreen lists the people who work at the store and their shifts.
class StaffScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const StaffScreen({super.key});

  @override
  ConsumerState<StaffScreen> createState() => _StaffScreenState();
}

/// _StaffScreenState reloads after a change.
class _StaffScreenState extends ConsumerState<StaffScreen> {
  /// _load is the staff request.
  late Future<Map<String, dynamic>> _load = ref.read(apiProvider).get('/v1/partner/staff');

  /// _reload reads the list again.
  void _reload() => setState(() { _load = ref.read(apiProvider).get('/v1/partner/staff'); });

  /// _sheet opens a form and reloads when it saved.
  Future<void> _sheet(Widget form) async {
    final bool? saved = await showHlSheet<bool>(context, builder: (BuildContext c) => form);
    if (saved == true) {
      _reload();
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return HlPage(
      title: tr('Staff'),
      onBack: () => goBack(context, 'staff'),
      body: HlLoaded<Map<String, dynamic>>(
        future: _load,
        onRetry: _reload,
        builder: (BuildContext c, Map<String, dynamic> out) => ListView(padding: EdgeInsets.fromLTRB(t.space.lg, 0, t.space.lg, t.space.xxl), children: <Widget>[
          if (asBool(out['can_add']))
            PrimaryPill(key: const ValueKey<String>('staff-add'), label: tr('Add a person'), icon: FluentIcons.person_add_24_regular, onPressed: () => _sheet(const _StaffSheet())),
          SizedBox(height: t.space.md),
          for (final Map<String, dynamic> p in asMapList(out['staff']))
            Padding(
              padding: EdgeInsets.only(bottom: t.space.sm),
              child: HlCard(
                key: ValueKey<String>('staff-${asString(p['id'])}'),
                child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
                  Row(children: <Widget>[
                    Expanded(
                      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                        Text(asString(p['name'], tr('No name')), style: t.type.label),
                        Text('${roleWords(asString(p['role']))} · ${asString(p['phone'])}', style: t.type.caption),
                      ]),
                    ),
                    if (asString(p['role']) != 'owner')
                      Switch(
                        value: asBool(p['is_active']),
                        onChanged: (bool v) async {
                          try {
                            await ref.read(apiProvider).patch('/v1/partner/staff/${Uri.encodeComponent(asString(p['id']))}', body: <String, dynamic>{'is_active': v});
                            _reload();
                          } on ApiError catch (e) {
                            if (context.mounted) {
                              showHlToast(context, e.message, error: true);
                            }
                          }
                        },
                      ),
                  ]),
                  if (asString(p['role']) != 'owner')
                    Align(
                      alignment: Alignment.centerLeft,
                      child: TextButton(
                        onPressed: () => _sheet(_ShiftsSheet(staffId: asString(p['id']), name: asString(p['name']))),
                        child: Text(tr('Set shifts'), style: t.type.label.copyWith(color: t.colors.link)),
                      ),
                    ),
                ]),
              ),
            ),
        ]),
      ),
    );
  }
}

/// _StaffSheet adds a person by phone with a role (no role is chosen for the owner).
class _StaffSheet extends ConsumerStatefulWidget {
  /// Creates the sheet.
  const _StaffSheet();

  @override
  ConsumerState<_StaffSheet> createState() => _StaffSheetState();
}

/// _StaffSheetState holds the form.
class _StaffSheetState extends ConsumerState<_StaffSheet> {
  /// _phone and _name are typed.
  final TextEditingController _phone = TextEditingController(), _name = TextEditingController();

  /// _role is manager or staff (none until chosen).
  String? _role;

  /// _busy is true while sending.
  bool _busy = false;

  @override
  void dispose() {
    _phone.dispose();
    _name.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final bool phoneOk = RegExp(r'^[6-9][0-9]{9}$').hasMatch(_phone.text.trim());
    final String? problem = !phoneOk ? tr('Enter a 10-digit mobile number') : (_role == null ? tr('Choose a role') : null);
    return Padding(
      padding: EdgeInsets.fromLTRB(t.space.xl, t.space.lg, t.space.xl, t.space.xl + MediaQuery.viewInsetsOf(context).bottom),
      child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
        Text(tr('Add a person'), style: t.type.title),
        Text(tr('They sign in with this number. Managers can change stock and prices; staff pack orders.'), style: t.type.caption),
        TextBox(key: const ValueKey<String>('staff-phone'), controller: _phone, label: tr('Mobile number'), example: '9876543210', note: tr('Your staff member signs in with this number.'), keyboard: TextInputType.phone, max: 10, onChanged: (_) => setState(() {})),
        TextBox(controller: _name, label: tr('Name'), max: 60, example: 'Ravi'),
        SizedBox(height: t.space.sm),
        Wrap(spacing: t.space.sm, children: <Widget>[
          HlChip(label: tr('Manager'), selected: _role == 'manager', onTap: () => setState(() => _role = 'manager')),
          HlChip(label: tr('Staff'), selected: _role == 'staff', onTap: () => setState(() => _role = 'staff')),
        ]),
        SizedBox(height: t.space.lg),
        PrimaryPill(
          label: tr('Add'),
          phase: _busy ? ButtonPhase.loading : ButtonPhase.idle,
          disabledReason: problem,
          onPressed: problem != null || _busy
              ? null
              : () async {
                  setState(() => _busy = true);
                  try {
                    await ref.read(apiProvider).post('/v1/partner/staff', body: <String, dynamic>{'phone': _phone.text.trim(), 'name': _name.text.trim(), 'role': _role});
                    if (context.mounted) {
                      Navigator.of(context).pop(true);
                    }
                  } on ApiError catch (e) {
                    if (context.mounted) {
                      setState(() => _busy = false);
                      showHlToast(context, e.message, error: true);
                    }
                  }
                },
        ),
      ]),
    );
  }
}

/// _ShiftsSheet sets one person's weekly shifts: the days they work and the hours.
class _ShiftsSheet extends ConsumerStatefulWidget {
  /// Creates the sheet.
  const _ShiftsSheet({required this.staffId, required this.name});

  /// staffId is the person.
  final String staffId;

  /// name is shown in the title.
  final String name;

  @override
  ConsumerState<_ShiftsSheet> createState() => _ShiftsSheetState();
}

/// _ShiftsSheetState holds the days and hours.
class _ShiftsSheetState extends ConsumerState<_ShiftsSheet> {
  /// _days are the chosen weekdays (1 Monday … 7 Sunday).
  final Set<int> _days = <int>{};

  /// _starts and _ends are "09:00" style times.
  final TextEditingController _starts = TextEditingController(text: '09:00'), _ends = TextEditingController(text: '18:00');

  /// _busy is true while saving.
  bool _busy = false;

  @override
  void dispose() {
    _starts.dispose();
    _ends.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final RegExp time = RegExp(r'^([01][0-9]|2[0-3]):[0-5][0-9]$');
    final bool ok = time.hasMatch(_starts.text.trim()) && time.hasMatch(_ends.text.trim());
    return Padding(
      padding: EdgeInsets.fromLTRB(t.space.xl, t.space.lg, t.space.xl, t.space.xl + MediaQuery.viewInsetsOf(context).bottom),
      child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
        Text(tr('Shifts for {name}', {'name': widget.name}), style: t.type.title),
        SizedBox(height: t.space.sm),
        Wrap(spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
          for (int d = 1; d <= 7; d++)
            HlChip(label: weekdayWords[d - 1], selected: _days.contains(d), onTap: () => setState(() => _days.contains(d) ? _days.remove(d) : _days.add(d))),
        ]),
        Row(children: <Widget>[
          Expanded(child: TextBox(controller: _starts, label: tr('From (24h)'), example: '09:00', keyboard: TextInputType.datetime, max: 5, onChanged: (_) => setState(() {}))),
          SizedBox(width: t.space.sm),
          Expanded(child: TextBox(controller: _ends, label: tr('To (24h)'), example: '21:00', keyboard: TextInputType.datetime, max: 5, onChanged: (_) => setState(() {}))),
        ]),
        SizedBox(height: t.space.lg),
        PrimaryPill(
          label: tr('Save shifts'),
          phase: _busy ? ButtonPhase.loading : ButtonPhase.idle,
          disabledReason: ok ? null : tr('Times look like 09:00'),
          onPressed: !ok || _busy
              ? null
              : () async {
                  setState(() => _busy = true);
                  try {
                    await ref.read(apiProvider).put('/v1/partner/staff/${Uri.encodeComponent(widget.staffId)}/shifts', body: <String, dynamic>{
                      'shifts': <Map<String, dynamic>>[
                        for (final int d in (_days.toList()..sort())) <String, dynamic>{'weekday': d, 'starts': _starts.text.trim(), 'ends': _ends.text.trim()},
                      ],
                    });
                    if (context.mounted) {
                      Navigator.of(context).pop(true);
                    }
                  } on ApiError catch (e) {
                    if (context.mounted) {
                      setState(() => _busy = false);
                      showHlToast(context, e.message, error: true);
                    }
                  }
                },
        ),
      ]),
    );
  }
}

/// LicencesScreen shows each licence the store's services need, its state and expiry, and renews.
class LicencesScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const LicencesScreen({super.key});

  @override
  ConsumerState<LicencesScreen> createState() => _LicencesScreenState();
}

/// _LicencesScreenState reloads after an upload.
class _LicencesScreenState extends ConsumerState<LicencesScreen> {
  /// _load reads the needs and the licences.
  late Future<List<Object>> _load = _fetch();

  /// _fetch reads both lists.
  Future<List<Object>> _fetch() {
    final HlApi api = ref.read(apiProvider);
    return Future.wait(<Future<Object>>[api.get('/v1/partner/requirements'), api.getList('/v1/partner/licences', 'licences')]);
  }

  /// _add opens the licence form.
  Future<void> _add(Map<String, dynamic> need) async {
    final bool? saved = await showHlSheet<bool>(context, builder: (BuildContext c) => LicenceForm(requirement: need));
    if (saved == true) {
      setState(() { _load = _fetch(); });
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return HlPage(
      title: tr('Licences'),
      onBack: () => goBack(context, 'licences'),
      body: HlLoaded<List<Object>>(
        future: _load,
        onRetry: () => setState(() { _load = _fetch(); }),
        builder: (BuildContext c, List<Object> out) {
          final List<Map<String, dynamic>> needs = asMapList((out[0] as Map<String, dynamic>)['licences']);
          final List<Map<String, dynamic>> have = out[1] as List<Map<String, dynamic>>;
          if (needs.isEmpty) {
            return StateMessage(lottieKey: 'all.empty_search', title: tr('No licences needed for your services.'));
          }
          return ListView(padding: EdgeInsets.fromLTRB(t.space.lg, 0, t.space.lg, t.space.xxl), children: <Widget>[
            for (final Map<String, dynamic> n in needs) ...<Widget>[
              Builder(builder: (BuildContext c) {
                final Map<String, dynamic>? l = have.where((Map<String, dynamic> x) => asString(x['kind']) == asString(n['kind'])).firstOrNull;
                final DateTime? expires = DateTime.tryParse(asString(l?['expires_on']));
                final bool soon = expires != null && expires.difference(DateTime.now()).inDays <= 30;
                return Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
                  LicenceRow(requirement: n, licence: l, onAdd: () => _add(n)),
                  if (expires != null)
                    Padding(
                      padding: EdgeInsets.only(top: t.space.xs),
                      child: Row(children: <Widget>[
                        Expanded(
                          child: Text(
                            soon ? tr('Expires {d} — renew it now', {'d': formatDate(expires)}) : tr('Valid till {d}', {'d': formatDate(expires)}),
                            style: t.type.caption.copyWith(color: soon ? t.colors.warning : t.colors.ink2),
                          ),
                        ),
                        if (soon && asString(l?['status']) == 'verified') SecondaryButton(label: tr('Renew'), compact: true, onPressed: () => _add(n)),
                      ]),
                    ),
                  SizedBox(height: t.space.md),
                ]);
              }),
            ],
          ]);
        },
      ),
    );
  }
}

/// poWords names a purchase order's state.
String poWords(String s) => switch (s) {
      'draft' => tr('Draft'),
      'sent' => tr('Sent to supplier'),
      'received' => tr('Received'),
      'cancelled' => tr('Cancelled'),
      _ => s.replaceAll('_', ' '),
    };

/// PurchaseOrdersScreen lists orders to suppliers, makes new ones (or from suggestions), sends them
/// and records goods received.
class PurchaseOrdersScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const PurchaseOrdersScreen({super.key});

  @override
  ConsumerState<PurchaseOrdersScreen> createState() => _PurchaseOrdersScreenState();
}

/// _PurchaseOrdersScreenState reloads after a change.
class _PurchaseOrdersScreenState extends ConsumerState<PurchaseOrdersScreen> {
  /// _load is the list request.
  late Future<List<Map<String, dynamic>>> _load = _fetch();

  /// _fetch reads the purchase orders.
  Future<List<Map<String, dynamic>>> _fetch() => ref.read(apiProvider).getList('/v1/partner/purchase-orders', 'purchase_orders');

  /// _sheet opens a form and reloads when it saved.
  Future<void> _sheet(Widget form) async {
    final bool? saved = await showHlSheet<bool>(context, builder: (BuildContext c) => form);
    if (saved == true) {
      ref.invalidate(stockListProvider);
      setState(() { _load = _fetch(); });
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return HlPage(
      title: tr('Purchase orders'),
      onBack: () => goBack(context, 'purchase_orders'),
      body: HlLoaded<List<Map<String, dynamic>>>(
        future: _load,
        onRetry: () => setState(() { _load = _fetch(); }),
        builder: (BuildContext c, List<Map<String, dynamic>> list) => ListView(padding: EdgeInsets.fromLTRB(t.space.lg, 0, t.space.lg, t.space.xxl), children: <Widget>[
          Row(children: <Widget>[
            Expanded(child: SecondaryButton(key: const ValueKey<String>('po-new'), label: tr('New order'), compact: true, onPressed: () => _sheet(const _LinesSheet(mode: _LinesMode.order)))),
            SizedBox(width: t.space.sm),
            Expanded(child: SecondaryButton(key: const ValueKey<String>('po-suggest'), label: tr('Suggest for me'), compact: true, onPressed: () => _sheet(const _LinesSheet(mode: _LinesMode.suggested)))),
          ]),
          SizedBox(height: t.space.sm),
          SecondaryButton(
            key: const ValueKey<String>('grn-new'),
            label: tr('Goods arrived'),
            icon: FluentIcons.mail_inbox_24_regular,
            compact: true,
            onPressed: () => _sheet(_LinesSheet(mode: _LinesMode.received, orders: list.where((Map<String, dynamic> p) => asString(p['status']) == 'sent').toList())),
          ),
          SizedBox(height: t.space.md),
          if (list.isEmpty) Text(tr('No purchase orders yet.'), style: t.type.caption),
          for (final Map<String, dynamic> po in list)
            Padding(
              padding: EdgeInsets.only(bottom: t.space.sm),
              child: HlCard(
                child: Row(children: <Widget>[
                  Expanded(
                    child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                      Text(asString(po['supplier'], tr('Supplier')), style: t.type.label),
                      Text(tr('{n} lines · {total} · {when}', {'n': asInt(po['lines']), 'total': formatRupees(asInt(po['total_paise'])), 'when': whenText(po['created_at'])}), style: t.type.caption),
                      StatusPill(text: poWords(asString(po['status'])), colour: t.colors.link),
                    ]),
                  ),
                  if (asString(po['status']) == 'draft')
                    SecondaryButton(
                      label: tr('Mark sent'),
                      compact: true,
                      onPressed: () async {
                        try {
                          await ref.read(apiProvider).post('/v1/partner/purchase-orders/${Uri.encodeComponent(asString(po['id']))}/send');
                          setState(() { _load = _fetch(); });
                        } on ApiError catch (e) {
                          if (context.mounted) {
                            showHlToast(context, e.message, error: true);
                          }
                        }
                      },
                    ),
                ]),
              ),
            ),
        ]),
      ),
    );
  }
}

/// _LinesMode is what the lines sheet makes.
enum _LinesMode {
  /// order makes a draft purchase order.
  order,

  /// suggested starts from the stock forecast's suggestions.
  suggested,

  /// received records goods that arrived.
  received,
}

/// _LinesSheet picks items with quantities (and cost for an order) and sends them.
class _LinesSheet extends ConsumerStatefulWidget {
  /// Creates the sheet.
  const _LinesSheet({required this.mode, this.orders = const <Map<String, dynamic>>[]});

  /// mode is what the sheet makes.
  final _LinesMode mode;

  /// orders are sent purchase orders the goods may be against.
  final List<Map<String, dynamic>> orders;

  @override
  ConsumerState<_LinesSheet> createState() => _LinesSheetState();
}

/// _LinesSheetState holds the quantities.
class _LinesSheetState extends ConsumerState<_LinesSheet> {
  /// _supplier is the supplier's name.
  final TextEditingController _supplier = TextEditingController();

  /// _qty and _cost are typed per offer id.
  final Map<String, TextEditingController> _qty = <String, TextEditingController>{}, _cost = <String, TextEditingController>{};

  /// _po is the purchase order the goods are against (optional).
  String? _po;

  /// _rows is the list to choose from.
  late Future<List<Map<String, dynamic>>> _rows = _fetchRows();

  /// _fetchRows reads the suggestions or the shelf.
  Future<List<Map<String, dynamic>>> _fetchRows() => widget.mode == _LinesMode.suggested
      ? ref.read(apiProvider).getList('/v1/partner/suggested-po', 'lines')
      : ref.read(apiProvider).getList('/v1/partner/stock', 'stock');

  /// _busy is true while sending.
  bool _busy = false;

  @override
  void dispose() {
    _supplier.dispose();
    for (final TextEditingController c in <TextEditingController>[..._qty.values, ..._cost.values]) {
      c.dispose();
    }
    super.dispose();
  }

  /// _field returns the controller for one offer (made once).
  TextEditingController _field(Map<String, TextEditingController> m, String id, [String text = '']) => m.putIfAbsent(id, () => TextEditingController(text: text));

  /// _lines are the typed lines with a quantity above zero.
  List<Map<String, dynamic>> get _lines => <Map<String, dynamic>>[
        for (final MapEntry<String, TextEditingController> e in _qty.entries)
          if ((int.tryParse(e.value.text.trim()) ?? 0) > 0)
            <String, dynamic>{
              'offer_id': e.key,
              'qty': int.parse(e.value.text.trim()),
              if (widget.mode == _LinesMode.order) 'cost_paise': rupeesToPaise(_cost[e.key]?.text ?? '') ?? 0,
            },
      ];

  /// _send makes the order, the suggested order or the goods received.
  Future<void> _send() async {
    setState(() => _busy = true);
    final HlApi api = ref.read(apiProvider);
    try {
      switch (widget.mode) {
        case _LinesMode.order:
          await api.post('/v1/partner/purchase-orders', body: <String, dynamic>{'supplier': _supplier.text.trim(), 'note': '', 'lines': _lines});
        case _LinesMode.suggested:
          await api.post('/v1/partner/suggested-po', body: <String, dynamic>{'supplier': _supplier.text.trim(), 'lines': _lines});
        case _LinesMode.received:
          final Map<String, dynamic> out = await api.post('/v1/partner/goods-received', body: <String, dynamic>{if (_po != null) 'po_id': _po, 'lines': _lines});
          if (asMapList(out['shortages']).isNotEmpty && mounted) {
            showHlToast(context, tr('Some items came short. They are noted for the supplier.'));
          }
      }
      if (mounted) {
        Navigator.of(context).pop(true);
      }
    } on ApiError catch (e) {
      if (mounted) {
        setState(() => _busy = false);
        showHlToast(context, e.message, error: true);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final bool needsSupplier = widget.mode != _LinesMode.received;
    final String? problem = needsSupplier && _supplier.text.trim().length < 2 ? tr('Enter the supplier') : (_lines.isEmpty ? tr('Enter at least one quantity') : null);
    return Padding(
      padding: EdgeInsets.fromLTRB(t.space.xl, t.space.lg, t.space.xl, t.space.xl + MediaQuery.viewInsetsOf(context).bottom),
      child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
        Text(
          switch (widget.mode) { _LinesMode.order => tr('New purchase order'), _LinesMode.suggested => tr('Suggested order'), _LinesMode.received => tr('Goods arrived') },
          style: t.type.title,
        ),
        if (widget.mode == _LinesMode.suggested) Text(tr('Suggestions only: change the numbers as you like. Nothing is ordered automatically.'), style: t.type.caption),
        if (needsSupplier) TextBox(key: const ValueKey<String>('po-supplier'), controller: _supplier, label: tr('Supplier'), example: 'Gupta Traders', max: 80, onChanged: (_) => setState(() {})),
        if (widget.mode == _LinesMode.received && widget.orders.isNotEmpty) ...<Widget>[
          SizedBox(height: t.space.sm),
          Text(tr('Against a purchase order? (optional)'), style: t.type.caption),
          Wrap(spacing: t.space.sm, children: <Widget>[
            for (final Map<String, dynamic> po in widget.orders)
              HlChip(label: asString(po['supplier']), selected: _po == asString(po['id']), onTap: () => setState(() => _po = _po == asString(po['id']) ? null : asString(po['id']))),
          ]),
        ],
        SizedBox(height: t.space.sm),
        ConstrainedBox(
          constraints: const BoxConstraints(maxHeight: 320),
          child: HlLoaded<List<Map<String, dynamic>>>(
            future: _rows,
            onRetry: () => setState(() { _rows = _fetchRows(); }),
            builder: (BuildContext c, List<Map<String, dynamic>> rows) {
              if (rows.isEmpty) {
                return Text(tr('Nothing to show yet.'), style: t.type.caption);
              }
              return ListView(shrinkWrap: true, children: <Widget>[
                for (final Map<String, dynamic> r in rows)
                  Padding(
                    padding: EdgeInsets.only(bottom: t.space.xs),
                    child: Row(children: <Widget>[
                      Expanded(
                        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                          Text(asString(r['name']), maxLines: 2, overflow: TextOverflow.ellipsis, style: t.type.label),
                          Text(tr('{n} in stock', {'n': asInt(r['free'], asInt(r['in_stock']))}), style: t.type.caption),
                        ]),
                      ),
                      SizedBox(
                        width: 72,
                        child: TextBox(
                          key: ValueKey<String>('qty-${asString(r['offer_id'])}'),
                          controller: _field(_qty, asString(r['offer_id']), widget.mode == _LinesMode.suggested && asInt(r['suggested_qty']) > 0 ? '${asInt(r['suggested_qty'])}' : ''),
                          label: tr('Qty'),
                          keyboard: TextInputType.number,
                          max: 6,
                          onChanged: (_) => setState(() {}),
                        ),
                      ),
                      if (widget.mode == _LinesMode.order) ...<Widget>[
                        SizedBox(width: t.space.xs),
                        SizedBox(width: 88, child: TextBox(controller: _field(_cost, asString(r['offer_id'])), label: tr('Cost ₹'), keyboard: const TextInputType.numberWithOptions(decimal: true), max: 9)),
                      ],
                    ]),
                  ),
              ]);
            },
          ),
        ),
        SizedBox(height: t.space.md),
        PrimaryPill(
          key: const ValueKey<String>('lines-send'),
          label: widget.mode == _LinesMode.received ? tr('Add to stock') : tr('Save order'),
          phase: _busy ? ButtonPhase.loading : ButtonPhase.idle,
          disabledReason: problem,
          onPressed: problem != null || _busy ? null : _send,
        ),
      ]),
    );
  }
}

/// StockCountScreen counts the shelf: start a count, type what is there, close it to correct stock.
class StockCountScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const StockCountScreen({super.key});

  @override
  ConsumerState<StockCountScreen> createState() => _StockCountScreenState();
}

/// _StockCountScreenState holds the open count and the typed numbers.
class _StockCountScreenState extends ConsumerState<StockCountScreen> {
  /// _countId is the open count (null until started).
  String? _countId;

  /// _counted are the typed numbers per offer id.
  final Map<String, TextEditingController> _counted = <String, TextEditingController>{};

  /// _busy is true while working.
  bool _busy = false;

  @override
  void dispose() {
    for (final TextEditingController c in _counted.values) {
      c.dispose();
    }
    super.dispose();
  }

  /// _start opens a count.
  Future<void> _start() async {
    setState(() => _busy = true);
    try {
      final Map<String, dynamic> out = await ref.read(apiProvider).post('/v1/partner/stock-counts');
      setState(() => _countId = asString(out['count_id']));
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

  /// _close saves the typed numbers and closes the count; stock is corrected to them.
  Future<void> _close() async {
    final String id = Uri.encodeComponent(_countId!);
    setState(() => _busy = true);
    try {
      final HlApi api = ref.read(apiProvider);
      await api.put('/v1/partner/stock-counts/$id/lines', body: <String, dynamic>{
        'lines': <Map<String, dynamic>>[
          for (final MapEntry<String, TextEditingController> e in _counted.entries)
            if (int.tryParse(e.value.text.trim()) != null) <String, dynamic>{'offer_id': e.key, 'counted': int.parse(e.value.text.trim())},
        ],
      });
      final Map<String, dynamic> out = await api.post('/v1/partner/stock-counts/$id/close');
      ref.invalidate(stockListProvider);
      if (mounted) {
        showHlToast(context, tr('Count closed. {n} items corrected.', {'n': asInt(out['lines_changed'])}));
        goBack(context, 'stock_count');
      }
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
    final bool any = _counted.values.any((TextEditingController c) => int.tryParse(c.text.trim()) != null);
    return HlPage(
      title: tr('Stock count'),
      onBack: () => goBack(context, 'stock_count'),
      bottom: _countId == null
          ? PrimaryPill(key: const ValueKey<String>('count-start'), label: tr('Start a count'), phase: _busy ? ButtonPhase.loading : ButtonPhase.idle, onPressed: _busy ? null : _start)
          : PrimaryPill(
              key: const ValueKey<String>('count-close'),
              label: tr('Finish and correct stock'),
              phase: _busy ? ButtonPhase.loading : ButtonPhase.idle,
              disabledReason: any ? null : tr('Type at least one count'),
              onPressed: !any || _busy ? null : _close,
            ),
      body: _countId == null
          ? Padding(
              padding: EdgeInsets.all(t.space.lg),
              child: Text(tr('Count what is on the shelf. Items held for orders are counted separately, so count only loose stock. Items you leave blank stay as they are.'), style: t.type.body),
            )
          : HlLoaded<List<Map<String, dynamic>>>(
              future: ref.watch(stockListProvider.future),
              onRetry: () => ref.invalidate(stockListProvider),
              builder: (BuildContext c, List<Map<String, dynamic>> rows) => ListView(padding: EdgeInsets.fromLTRB(t.space.lg, 0, t.space.lg, t.space.xxl), children: <Widget>[
                for (final Map<String, dynamic> r in rows)
                  Row(children: <Widget>[
                    Expanded(
                      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                        Text(asString(r['name']), maxLines: 2, overflow: TextOverflow.ellipsis, style: t.type.label),
                        Text(tr('System says {n}', {'n': asInt(r['on_hand'])}), style: t.type.caption),
                      ]),
                    ),
                    SizedBox(
                      width: 88,
                      child: TextBox(
                        key: ValueKey<String>('count-${asString(r['offer_id'])}'),
                        controller: _counted.putIfAbsent(asString(r['offer_id']), TextEditingController.new),
                        label: tr('Counted'),
                        keyboard: TextInputType.number,
                        max: 6,
                        onChanged: (_) => setState(() {}),
                      ),
                    ),
                  ]),
              ]),
            ),
    );
  }
}
