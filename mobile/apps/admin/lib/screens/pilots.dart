// Pilots: a dense table with vehicle, onboarding, documents waiting and token columns, filters, and a
// detail sheet to check documents and approve, refuse, suspend or reinstate (reason written and
// logged), give a fee coupon, and see or set the pilot's own pay and token fee.

import 'dart:async';

import 'package:flutter/material.dart';
import 'package:hl_kit/hl_kit.dart';

import '../api.dart';
import '../session.dart';
import '../ui.dart';
import 'fee_coupon.dart';
import 'resource.dart';
import 'terms.dart';

/// PilotsPage lists pilots.
class PilotsPage extends StatefulWidget {
  /// Creates the page.
  const PilotsPage({super.key, required this.session, required this.search});

  /// session is who is signed in.
  final Session session;

  /// search is the top-bar text (matched against names on the server).
  final ValueNotifier<String> search;

  @override
  State<PilotsPage> createState() => _PilotsPageState();
}

class _PilotsPageState extends State<PilotsPage> {
  /// _onboarding and _vehicle filter the table ('' = all).
  String _onboarding = '';
  String _vehicle = '';

  List<Map<String, dynamic>> _rows = <Map<String, dynamic>>[];
  bool _loading = true;
  Object? _error;
  Timer? _debounce;

  @override
  void initState() {
    super.initState();
    widget.search.addListener(_onSearch);
    _load();
  }

  @override
  void dispose() {
    _debounce?.cancel();
    widget.search.removeListener(_onSearch);
    super.dispose();
  }

  void _onSearch() {
    _debounce?.cancel();
    _debounce = Timer(const Duration(milliseconds: 300), _load);
  }

  Future<void> _load() async {
    try {
      final List<Map<String, dynamic>> rows = asMapList(
        (await widget.session.api.get('/v1/admin/pilots', query: <String, Object?>{'onboarding': _onboarding, 'vehicle_class': _vehicle, 'q': widget.search.value, 'limit': 300}))['pilots'],
      );
      if (mounted) {
        setState(() {
          _rows = rows;
          _loading = false;
          _error = null;
        });
      }
    } on Object catch (e) {
      if (mounted) {
        setState(() {
          _loading = false;
          _error = e;
        });
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    return ListView(
      padding: EdgeInsets.all(hl.space.xl),
      children: <Widget>[
        PageHeader(
          title: 'Pilots',
          subtitle: 'Delivery partners: bicycle, bike, three-wheeler and mini truck. Waiting reviews come first.',
          actions: <Widget>[
            DropdownButton<String>(
              key: const Key('pilot-onboarding'),
              value: _onboarding,
              onChanged: (String? v) {
                setState(() => _onboarding = v ?? '');
                _load();
              },
              items: const <(String, String)>[
                ('', 'All states'),
                ('submitted', 'Waiting review'),
                ('approved', 'Approved'),
                ('suspended', 'Suspended'),
                ('rejected', 'Refused'),
                ('applying', 'Applying'),
              ].map(((String, String) o) => DropdownMenuItem<String>(value: o.$1, child: Text(o.$2))).toList(),
            ),
            DropdownButton<String>(
              key: const Key('pilot-vehicle'),
              value: _vehicle,
              onChanged: (String? v) {
                setState(() => _vehicle = v ?? '');
                _load();
              },
              items: const <(String, String)>[
                ('', 'All vehicles'),
                ('bicycle', 'Bicycle'),
                ('bike', 'Bike'),
                ('three_wheeler', 'Three-wheeler'),
                ('mini_truck', 'Mini truck'),
              ].map(((String, String) o) => DropdownMenuItem<String>(value: o.$1, child: Text(o.$2))).toList(),
            ),
            IconButton(tooltip: 'Reload', onPressed: _load, icon: const Icon(FluentIcons.arrow_clockwise_24_regular)),
          ],
        ),
        if (_loading) const Center(child: CircularProgressIndicator()),
        if (_error != null) ErrorPanel(error: _error!, onRetry: _load),
        if (!_loading && _error == null)
          Panel(
            padding: EdgeInsets.zero,
            child: _rows.isEmpty
                ? Padding(
                    padding: EdgeInsets.all(hl.space.xl),
                    child: Text('No pilots match.', style: hl.type.body),
                  )
                : SingleChildScrollView(
                    scrollDirection: Axis.horizontal,
                    child: DataTable(
                      showCheckboxColumn: false,
                      headingTextStyle: hl.type.label,
                      dataTextStyle: hl.type.body,
                      columns: const <DataColumn>[
                        DataColumn(label: Text('Name')),
                        DataColumn(label: Text('Vehicle')),
                        DataColumn(label: Text('Tier')),
                        DataColumn(label: Text('Onboarding')),
                        DataColumn(label: Text('Now')),
                        DataColumn(label: Text('Docs to check'), numeric: true),
                        DataColumn(label: Text('Tokens (held)'), numeric: true),
                        DataColumn(label: Text('Trips'), numeric: true),
                        DataColumn(label: Text('')),
                      ],
                      rows: _rows.map((Map<String, dynamic> p) {
                        final String ob = asString(p['onboarding']);
                        return DataRow(
                          onSelectChanged: (_) => _openDetail(p),
                          cells: <DataCell>[
                            DataCell(Text(asString(p['name']).ifEmptyText('(no name yet)'))),
                            DataCell(Text(words(asString(p['vehicle_class'])))),
                            DataCell(Text(words(asString(p['tier'])))),
                            DataCell(Pill(text: words(ob), colour: statusColour(context, ob))),
                            DataCell(Text(words(asString(p['status'])))),
                            DataCell(Text('${asInt(p['docs_waiting'])}')),
                            DataCell(Text('${rupees(asInt(p['tokens_paise']))} (${rupees(asInt(p['held_paise']))})')),
                            DataCell(Text('${asInt(p['delivered_trips'])}')),
                            DataCell(TextButton(key: Key('pilot-${asString(p['user_id'])}'), onPressed: () => _openDetail(p), child: const Text('Open'))),
                          ],
                        );
                      }).toList(),
                    ),
                  ),
          ),
      ],
    );
  }

  Future<void> _openDetail(Map<String, dynamic> row) async {
    await showDialog<void>(
      context: context,
      builder: (BuildContext context) => PilotDetail(session: widget.session, row: row),
    );
    await _load();
  }
}

/// PilotDetail shows one pilot's documents and the review actions.
class PilotDetail extends StatefulWidget {
  /// Creates the sheet.
  const PilotDetail({super.key, required this.session, required this.row});

  /// session is who is signed in.
  final Session session;

  /// row is the pilot's table row (tokens come from it).
  final Map<String, dynamic> row;

  @override
  State<PilotDetail> createState() => _PilotDetailState();
}

class _PilotDetailState extends State<PilotDetail> {
  Map<String, dynamic>? _data;
  Object? _error;
  bool _busy = false;

  AdminApi get _api => widget.session.api;
  String get _id => asString(widget.row['user_id']);

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<void> _load() async {
    try {
      final Map<String, dynamic> d = await _api.get('/v1/admin/pilots/$_id');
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

  Future<void> _decide(String path, String decision, String title) async {
    String reason = '';
    if (decision != 'approve' && decision != 'verify' && decision != 'reinstate') {
      final String? r = await askReason(context, title: title, confirmLabel: words(decision));
      if (r == null) {
        return;
      }
      reason = r;
    } else if (!await confirmAction(context, title: title, lines: const <String>['This is logged with your name.'], confirmLabel: words(decision))) {
      return;
    }
    setState(() => _busy = true);
    try {
      await _api.post(path, body: <String, String>{'decision': decision, 'reason': reason});
      await _load();
      if (mounted) {
        showDone(context, 'Saved.');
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

  /// _tier grants or removes the pro tier (pro needs police verification and accident cover).
  Future<void> _tier(String current) async {
    final Map<String, dynamic>? v = await askForm(
      context,
      title: 'Change the tier',
      confirm: 'Save',
      fields: <Field>[
        Field('tier', 'Tier', kind: FieldKind.choice, initial: current == 'pro' ? 'pro' : 'standard', options: const <String, String>{'standard': 'Standard', 'pro': 'Pro (high-value orders)'}),
        const Field('reason', 'Reason', example: 'Agreed new pay for night shifts', kind: FieldKind.multiline, required: true),
      ],
    );
    if (v == null || !mounted) {
      return;
    }
    if (await act(context, () => _api.post('/v1/admin/pilots/$_id/tier', body: v), done: 'Tier saved.')) {
      await _load();
    }
  }

  /// _pay sets this pilot's own pay. An empty box uses the vehicle's pay from Pricing & commission;
  /// all empty goes back to the vehicle's pay. Offers made from now on use it.
  Future<void> _pay() async {
    final Map<String, dynamic> t = asMap(_data?['pay_terms']);
    String km(Object? m) => m == null ? '' : ((asInt(m) / 1000).toString().replaceFirst(RegExp(r'\.0$'), ''));
    final Map<String, dynamic>? v = await askForm(
      context,
      title: 'Pay for this pilot',
      note: 'Leave a box empty to use the vehicle\'s pay from Pricing & commission. Jobs already offered keep their pay.',
      confirm: 'Save',
      fields: <Field>[
        Field('base_paise', 'Base pay per delivery', kind: FieldKind.rupees, who: Pays.usToPilot, initial: t['base_paise']),
        Field('free_km', 'Base covers the first (km)', example: '3 (km)', initial: km(t['free_distance_m'])),
        Field('per_km_paise', 'Each km after that', kind: FieldKind.rupees, who: Pays.usToPilot, initial: t['per_km_paise']),
        Field('per_extra_stop_paise', 'Each extra stop', kind: FieldKind.rupees, who: Pays.usToPilot, initial: t['per_extra_stop_paise']),
        Field('route_bonus_paise', 'Route bonus', kind: FieldKind.rupees, who: Pays.usToPilot, initial: t['route_bonus_paise']),
        const Field('reason', 'Reason', example: 'Agreed new pay for night shifts', kind: FieldKind.multiline, required: true),
      ],
    );
    if (v == null || !mounted) {
      return;
    }
    final String rawKm = asString(v['free_km']).trim();
    final double? freeKm = rawKm.isEmpty ? null : double.tryParse(rawKm);
    if (rawKm.isNotEmpty && freeKm == null) {
      showError(context, 'Write the distance in km, like 3 or 2.5.');
      return;
    }
    final Map<String, dynamic> body = <String, dynamic>{
      'base_paise': v['base_paise'],
      'free_distance_m': freeKm == null ? null : (freeKm * 1000).round(),
      'per_km_paise': v['per_km_paise'],
      'per_extra_stop_paise': v['per_extra_stop_paise'],
      'route_bonus_paise': v['route_bonus_paise'],
      'reason': v['reason'],
    };
    if (await act(context, () => _api.put('/v1/admin/pilots/$_id/pay-terms', body: body), done: 'Pay saved. New offers use it.')) {
      await _load();
    }
  }

  /// _checks records the police verification and the accident cover end date.
  Future<void> _checks() async {
    final Map<String, dynamic> p = asMap(_data?['pilot']);
    final Map<String, dynamic>? v = await askForm(
      context,
      title: 'Safety checks',
      confirm: 'Save',
      fields: <Field>[
        Field('police_verified', 'Police verification done', kind: FieldKind.toggle, initial: p['police_verified']),
        Field('accident_cover_until', 'Accident cover valid until', kind: FieldKind.when, initial: p['accident_cover_until']),
      ],
    );
    if (v == null || !mounted) {
      return;
    }
    v.removeWhere((String k, dynamic x) => x == null);
    if (await act(context, () => _api.post('/v1/admin/pilots/$_id/checks', body: v), done: 'Checks saved.')) {
      await _load();
    }
  }

  /// _flags lists the pilot's location warnings (impossible jumps, mock locations) to clear.
  Future<void> _flags() async {
    List<Map<String, dynamic>> flags;
    try {
      flags = asMapList((await _api.get('/v1/admin/pilots/$_id/flags'))['flags']);
    } on Object catch (e) {
      if (mounted) {
        showError(context, e);
      }
      return;
    }
    if (!mounted) {
      return;
    }
    if (flags.isEmpty) {
      showDone(context, 'No location warnings for this pilot.');
      return;
    }
    await showDialog<void>(
      context: context,
      builder: (BuildContext c) => SimpleDialog(
        title: const Text('Location warnings'),
        children: <Widget>[
          for (final Map<String, dynamic> f in flags)
            ListTile(
              title: Text(words(asString(f['kind'], asString(f['reason'])))),
              subtitle: Text('${formatWhen(f['created_at'])}${f['cleared_at'] == null ? '' : ' · cleared'}'),
              trailing: f['cleared_at'] == null && widget.session.canReview
                  ? TextButton(
                      onPressed: () async {
                        final String? note = await askNote(c, title: 'Clear this warning', label: 'What you checked');
                        if (note == null || !c.mounted) {
                          return;
                        }
                        if (await act(c, () => _api.post('/v1/admin/pilot-flags/${asString(f['id'])}/clear', body: <String, dynamic>{'note': note}), done: 'Warning cleared.') && c.mounted) {
                          Navigator.of(c).pop();
                        }
                      },
                      child: const Text('Clear'),
                    )
                  : null,
            ),
        ],
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    final Map<String, dynamic> p = asMap(_data?['pilot']);
    final String ob = asString(p['onboarding'], asString(widget.row['onboarding']));
    final bool review = widget.session.canReview && !_busy;
    final List<dynamic> missing = _data?['missing'] as List<dynamic>? ?? <dynamic>[];
    return Dialog(
      child: ConstrainedBox(
        constraints: const BoxConstraints(maxWidth: 760, maxHeight: 720),
        child: _error != null
            ? ErrorPanel(error: _error!, onRetry: _load)
            : _data == null
            ? const Padding(
                padding: EdgeInsets.all(48),
                child: Center(child: CircularProgressIndicator()),
              )
            : ListView(
                padding: EdgeInsets.all(hl.space.xl),
                shrinkWrap: true,
                children: <Widget>[
                  Row(
                    children: <Widget>[
                      Expanded(child: Text(asString(p['name']).ifEmptyText('Pilot'), style: hl.type.title)),
                      Pill(text: words(ob), colour: statusColour(context, ob)),
                      IconButton(tooltip: 'Close', onPressed: () => Navigator.of(context).pop(), icon: const Icon(FluentIcons.dismiss_24_regular)),
                    ],
                  ),
                  Text(
                    '${words(asString(p['vehicle_class']))} · ${words(asString(p['tier']))} tier · ${asInt(p['delivered_trips'])} trips · rating ${formatRating(asInt(p['rating_avg_x100']))}',
                    style: hl.type.caption,
                  ),
                  if (asString(p['onboarding_note']).isNotEmpty) Text('Note on file: ${asString(p['onboarding_note'])}', style: hl.type.caption),
                  SizedBox(height: hl.space.md),
                  if (missing.isNotEmpty) Text('Still missing: ${missing.map((dynamic m) => m.toString()).join(', ')}', style: hl.type.body.copyWith(color: hl.colors.warning)),
                  SizedBox(height: hl.space.sm),
                  Wrap(
                    spacing: hl.space.sm,
                    runSpacing: hl.space.sm,
                    children: <Widget>[
                      if (ob == 'submitted')
                        FilledButton(
                          key: const Key('pilot-approve'),
                          onPressed: review && missing.isEmpty ? () => _decide('/v1/admin/pilots/$_id/decision', 'approve', 'Approve this pilot?') : null,
                          child: const Text('Approve'),
                        ),
                      if (ob == 'submitted') OutlinedButton(onPressed: review ? () => _decide('/v1/admin/pilots/$_id/decision', 'reject', 'Refuse this pilot') : null, child: const Text('Refuse')),
                      if (ob == 'approved')
                        OutlinedButton(
                          key: const Key('pilot-suspend'),
                          onPressed: review ? () => _decide('/v1/admin/pilots/$_id/decision', 'suspend', 'Suspend this pilot') : null,
                          child: const Text('Suspend'),
                        ),
                      if (ob == 'suspended')
                        FilledButton(onPressed: review ? () => _decide('/v1/admin/pilots/$_id/decision', 'reinstate', 'Reinstate this pilot?') : null, child: const Text('Reinstate')),
                      if (widget.session.canFinance)
                        TextButton(
                          onPressed: () => showDialog<void>(
                            context: context,
                            builder: (BuildContext context) => FeeCouponDialog(api: _api, holderKind: 'pilot', holderId: _id, holderName: asString(p['name']).ifEmptyText('this pilot')),
                          ),
                          child: const Text('Give fee coupon'),
                        ),
                      if (widget.session.canReview) ...<Widget>[
                        OutlinedButton(onPressed: _busy ? null : () => _tier(asString(p['tier'])), child: const Text('Change tier')),
                        OutlinedButton(onPressed: _busy ? null : _checks, child: const Text('Safety checks')),
                      ],
                      OutlinedButton(onPressed: _flags, child: const Text('Location warnings')),
                    ],
                  ),
                  SizedBox(height: hl.space.xl),
                  PilotTermsCard(api: _api, pilotId: _id, canEdit: widget.session.canFinance, onEditPay: _pay),
                  SizedBox(height: hl.space.xl),
                  Text('Tokens', style: hl.type.heading),
                  Text('Balance ${rupees(asInt(widget.row['tokens_paise']))} · on hold ${rupees(asInt(widget.row['held_paise']))}', style: hl.type.body),
                  SizedBox(height: hl.space.xl),
                  Text('Documents and licences', style: hl.type.heading),
                  if (asMapList(_data!['uploads']).isEmpty) Text('None uploaded.', style: hl.type.caption),
                  ...asMapList(_data!['uploads']).map((Map<String, dynamic> d) {
                    final String ds = asString(d['status']);
                    return ListTile(
                      contentPadding: EdgeInsets.zero,
                      title: Text('${words(asString(d['kind']))}${asString(d['number_hint']).isEmpty ? '' : ' · ${asString(d['number_hint'])}'}'),
                      subtitle: Text(
                        <String>[if (asString(d['expires_on']).isNotEmpty) 'Expires ${asString(d['expires_on'])}', if (asString(d['status_note']).isNotEmpty) asString(d['status_note'])].join(' · '),
                      ),
                      trailing: ds == 'submitted'
                          ? Wrap(
                              spacing: hl.space.xs,
                              children: <Widget>[
                                TextButton(
                                  onPressed: review ? () => _decide('/v1/admin/pilot-documents/${asString(d['id'])}/decision', 'verify', 'Mark this document checked?') : null,
                                  child: const Text('Verify'),
                                ),
                                TextButton(
                                  onPressed: review ? () => _decide('/v1/admin/pilot-documents/${asString(d['id'])}/decision', 'reject', 'Refuse this document') : null,
                                  child: const Text('Refuse'),
                                ),
                              ],
                            )
                          : Pill(text: words(ds), colour: statusColour(context, ds)),
                    );
                  }),
                ],
              ),
      ),
    );
  }
}

/// IfEmptyText adds a fallback for empty text.
extension IfEmptyText on String {
  /// ifEmptyText returns [fallback] when this text is empty.
  String ifEmptyText(String fallback) => isEmpty ? fallback : this;
}
