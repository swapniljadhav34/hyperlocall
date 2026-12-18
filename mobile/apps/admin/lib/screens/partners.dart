// Partners: a dense table of businesses with status, KYC, licence and token columns, filters, and a
// detail sheet to check licences and KYC, approve, refuse, suspend or reinstate (a reason is always
// written and logged), give a store a fee coupon, and see or set each shop's own pricing & commission.

import 'dart:async';

import 'package:flutter/material.dart';
import 'package:hl_kit/hl_kit.dart';

import '../api.dart';
import '../session.dart';
import '../ui.dart';
import 'fee_coupon.dart';
import 'resource.dart';
import 'terms.dart';

/// PartnersPage lists businesses.
class PartnersPage extends StatefulWidget {
  /// Creates the page.
  const PartnersPage({super.key, required this.session, required this.search});

  /// session is who is signed in.
  final Session session;

  /// search is the top-bar text (matched against business names on the server).
  final ValueNotifier<String> search;

  @override
  State<PartnersPage> createState() => _PartnersPageState();
}

class _PartnersPageState extends State<PartnersPage> {
  /// _status filters by review state ('' = all).
  String _status = '';

  /// _rows are the listed businesses.
  List<Map<String, dynamic>> _rows = <Map<String, dynamic>>[];

  bool _loading = true;
  Object? _error;

  /// _debounce waits for typing to pause before searching.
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

  /// _load reads the table.
  Future<void> _load() async {
    try {
      final List<Map<String, dynamic>> rows = asMapList(
        (await widget.session.api.get('/v1/admin/partners', query: <String, Object?>{'status': _status, 'q': widget.search.value, 'limit': 300}))['partners'],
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
          title: 'Partners',
          subtitle: 'Stores, professionals and dealers. Waiting reviews come first.',
          actions: <Widget>[
            DropdownButton<String>(
              key: const Key('partner-status'),
              value: _status,
              onChanged: (String? v) {
                setState(() => _status = v ?? '');
                _load();
              },
              items: const <(String, String)>[
                ('', 'All states'),
                ('submitted', 'Waiting review'),
                ('approved', 'Approved'),
                ('suspended', 'Suspended'),
                ('rejected', 'Refused'),
                ('draft', 'Draft'),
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
                    child: Text('No businesses match.', style: hl.type.body),
                  )
                : SingleChildScrollView(
                    scrollDirection: Axis.horizontal,
                    child: DataTable(
                      showCheckboxColumn: false,
                      headingTextStyle: hl.type.label,
                      dataTextStyle: hl.type.body,
                      columns: const <DataColumn>[
                        DataColumn(label: Text('Business')),
                        DataColumn(label: Text('Type')),
                        DataColumn(label: Text('State')),
                        DataColumn(label: Text('KYC')),
                        DataColumn(label: Text('Licences')),
                        DataColumn(label: Text('Stores'), numeric: true),
                        DataColumn(label: Text('Tokens (held)'), numeric: true),
                        DataColumn(label: Text('Dues'), numeric: true),
                        DataColumn(label: Text('')),
                      ],
                      rows: _rows.map((Map<String, dynamic> p) {
                        final String status = asString(p['status']);
                        final int waiting = asInt(p['licences_waiting']);
                        final int expiring = asInt(p['licences_expiring']);
                        return DataRow(
                          onSelectChanged: (_) => _openDetail(p),
                          cells: <DataCell>[
                            DataCell(Text(asString(p['display_name']))),
                            DataCell(Text(words(asString(p['business_type'])))),
                            DataCell(Pill(text: words(status), colour: statusColour(context, status))),
                            DataCell(Pill(text: words(asString(p['kyc_status'])), colour: statusColour(context, asString(p['kyc_status'])))),
                            DataCell(Text(waiting == 0 && expiring == 0 ? 'All checked' : <String>[if (waiting > 0) '$waiting to check', if (expiring > 0) '$expiring expiring'].join(' · '))),
                            DataCell(Text('${asInt(p['stores'])}')),
                            DataCell(Text('${rupees(asInt(p['tokens_paise']))} (${rupees(asInt(p['held_paise']))})')),
                            DataCell(Text(rupees(asInt(p['dues_paise'])))),
                            DataCell(TextButton(key: Key('partner-${asString(p['id'])}'), onPressed: () => _openDetail(p), child: const Text('Open'))),
                          ],
                        );
                      }).toList(),
                    ),
                  ),
          ),
      ],
    );
  }

  /// _openDetail opens a business's sheet and reloads after it closes.
  Future<void> _openDetail(Map<String, dynamic> row) async {
    await showDialog<void>(
      context: context,
      builder: (BuildContext context) => PartnerDetail(session: widget.session, row: row),
    );
    await _load();
  }
}

/// PartnerDetail shows one business with its KYC, stores and licences, and the review actions.
class PartnerDetail extends StatefulWidget {
  /// Creates the sheet.
  const PartnerDetail({super.key, required this.session, required this.row});

  /// session is who is signed in.
  final Session session;

  /// row is the business's table row (tokens and dues come from it).
  final Map<String, dynamic> row;

  @override
  State<PartnerDetail> createState() => _PartnerDetailState();
}

class _PartnerDetailState extends State<PartnerDetail> {
  Map<String, dynamic>? _data;
  Object? _error;
  bool _busy = false;

  AdminApi get _api => widget.session.api;
  String get _id => asString(widget.row['id']);

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<void> _load() async {
    try {
      final Map<String, dynamic> d = await _api.get('/v1/admin/partners/$_id');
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

  /// _decide posts a decision; refusals and suspensions ask for the reason first.
  /// _storeAction runs one action on a shop of this business.
  Future<void> _storeAction(Map<String, dynamic> st, String action) async {
    final String id = asString(st['id']);
    switch (action) {
      case 'approve':
      case 'reject':
      case 'suspend':
        String reason = '';
        if (action != 'approve') {
          final String? r = await askReason(context, title: '${words(action)} ${asString(st['name'])}', confirmLabel: words(action));
          if (r == null) {
            return;
          }
          reason = r;
        } else if (!await confirmAction(
          context,
          title: 'Approve ${asString(st['name'])}?',
          lines: const <String>['The shop can start selling once its licences are checked.'],
          confirmLabel: 'Approve',
        )) {
          return;
        }
        if (!mounted) {
          return;
        }
        if (await act(context, () => _api.post('/v1/admin/stores/$id/decision', body: <String, dynamic>{'decision': action, 'reason': reason}), done: 'Saved.')) {
          await _load();
        }
      case 'flagship':
        final Map<String, dynamic>? v = await askForm(
          context,
          title: 'Flagship page for ${asString(st['name'])}',
          confirm: 'Save',
          note: 'A flagship shop gets a bigger designed page in the customer app.',
          fields: <Field>[Field('enabled', 'Flagship page on', kind: FieldKind.toggle, initial: st['flagship'])],
        );
        if (v == null || !mounted) {
          return;
        }
        if (await act(context, () => _api.put('/v1/admin/stores/$id/flagship', body: v), done: 'Saved.')) {
          await _load();
        }
      case 'powers':
        final Map<String, dynamic> cur = asMap(st['permissions']);
        bool on(String k, {bool fallback = true}) => cur[k] is bool ? cur[k] as bool : fallback;
        final Map<String, dynamic>? v = await askForm(
          context,
          title: 'What managers may do at ${asString(st['name'])}',
          confirm: 'Save',
          note: 'Owners can always do everything.',
          fields: <Field>[
            Field('edit_products', 'Add and change products', kind: FieldKind.toggle, initial: on('edit_products')),
            Field('edit_prices', 'Change prices', kind: FieldKind.toggle, initial: on('edit_prices')),
            Field('run_offers', 'Run offers', kind: FieldKind.toggle, initial: on('run_offers')),
            Field('max_offer_bp', 'Largest offer', kind: FieldKind.percent, initial: cur['max_offer_bp'] ?? 2500, hint: 'At most 50%.'),
            Field('list_open_box', 'List open-box and graded items', kind: FieldKind.toggle, initial: on('list_open_box')),
            Field('accept_high_value', 'Accept high-value orders', kind: FieldKind.toggle, initial: on('accept_high_value', fallback: false)),
            Field('start_stop_store', 'Open or close the shop', kind: FieldKind.toggle, initial: on('start_stop_store')),
            Field('run_ads', 'Design and send ads', kind: FieldKind.toggle, initial: on('run_ads')),
            Field('design_store', 'Change the shop page', kind: FieldKind.toggle, initial: on('design_store')),
            Field('manage_staff', 'Add and remove staff', kind: FieldKind.toggle, initial: on('manage_staff')),
            Field('edit_hours', 'Change opening hours', kind: FieldKind.toggle, initial: on('edit_hours')),
          ],
        );
        if (v == null || !mounted) {
          return;
        }
        v['max_offer_bp'] = (v['max_offer_bp'] as int?) ?? 2500;
        if (await act(context, () => _api.put('/v1/admin/stores/$id/permissions', body: v), done: 'Manager powers saved.')) {
          await _load();
        }
      case 'coupon':
        await showDialog<void>(
          context: context,
          builder: (BuildContext context) => FeeCouponDialog(api: _api, holderKind: 'store', holderId: id, holderName: asString(st['name'])),
        );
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

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    final Map<String, dynamic> p = asMap(_data?['partner']);
    final String status = asString(p['status'], asString(widget.row['status']));
    final bool review = widget.session.canReview && !_busy;
    return Dialog(
      child: ConstrainedBox(
        constraints: const BoxConstraints(maxWidth: 820, maxHeight: 760),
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
                      Expanded(child: Text(asString(p['display_name']), style: hl.type.title)),
                      Pill(text: words(status), colour: statusColour(context, status)),
                      IconButton(tooltip: 'Close', onPressed: () => Navigator.of(context).pop(), icon: const Icon(FluentIcons.dismiss_24_regular)),
                    ],
                  ),
                  Text('${words(asString(p['business_type']))} · ${asString(p['legal_name'])}', style: hl.type.caption),
                  if (asString(p['status_reason']).isNotEmpty) Text('Reason on file: ${asString(p['status_reason'])}', style: hl.type.caption),
                  SizedBox(height: hl.space.md),
                  Wrap(
                    spacing: hl.space.sm,
                    runSpacing: hl.space.sm,
                    children: <Widget>[
                      if (status == 'submitted')
                        FilledButton(
                          key: const Key('partner-approve'),
                          onPressed: review ? () => _decide('/v1/admin/partners/$_id/decision', 'approve', 'Approve this business?') : null,
                          child: const Text('Approve'),
                        ),
                      if (status == 'submitted')
                        OutlinedButton(onPressed: review ? () => _decide('/v1/admin/partners/$_id/decision', 'reject', 'Refuse this business') : null, child: const Text('Refuse')),
                      if (status == 'approved')
                        OutlinedButton(
                          key: const Key('partner-suspend'),
                          onPressed: review ? () => _decide('/v1/admin/partners/$_id/decision', 'suspend', 'Suspend this business') : null,
                          child: const Text('Suspend'),
                        ),
                      if (status == 'suspended')
                        FilledButton(onPressed: review ? () => _decide('/v1/admin/partners/$_id/decision', 'reinstate', 'Reinstate this business?') : null, child: const Text('Reinstate')),
                    ],
                  ),
                  SizedBox(height: hl.space.xl),
                  Text('Tokens', style: hl.type.heading),
                  SizedBox(height: hl.space.xs),
                  Text(
                    'Balance ${rupees(asInt(widget.row['tokens_paise']))} · on hold ${rupees(asInt(widget.row['held_paise']))} · dues ${rupees(asInt(widget.row['dues_paise']))}',
                    style: hl.type.body,
                  ),
                  SizedBox(height: hl.space.xl),
                  _kyc(hl, asMap(_data!['kyc']), review),
                  SizedBox(height: hl.space.xl),
                  Text('Stores', style: hl.type.heading),
                  ...asMapList(_data!['stores']).map(
                    (Map<String, dynamic> s) => Column(
                      crossAxisAlignment: CrossAxisAlignment.stretch,
                      children: <Widget>[
                        ListTile(
                          contentPadding: EdgeInsets.zero,
                          title: Text(asString(s['name'])),
                          subtitle: Text('${words(asString(s['status']))} · ${asBool(s['can_sell']) ? 'selling' : 'not selling'} · ${asString(s['id'])}'),
                          trailing: PopupMenuButton<String>(
                            tooltip: 'Shop actions',
                            onSelected: (String v) => _storeAction(s, v),
                            itemBuilder: (_) => <PopupMenuEntry<String>>[
                              if (widget.session.canReview) ...<PopupMenuEntry<String>>[
                                if (asString(s['status']) != 'approved') const PopupMenuItem<String>(value: 'approve', child: Text('Approve shop')),
                                if (asString(s['status']) != 'rejected' && asString(s['status']) != 'approved') const PopupMenuItem<String>(value: 'reject', child: Text('Refuse shop')),
                                if (asString(s['status']) == 'approved') const PopupMenuItem<String>(value: 'suspend', child: Text('Suspend shop')),
                                const PopupMenuItem<String>(value: 'powers', child: Text('Manager powers')),
                              ],
                              if (widget.session.isOwner) const PopupMenuItem<String>(value: 'flagship', child: Text('Flagship page on or off')),
                              if (widget.session.canFinance) const PopupMenuItem<String>(value: 'coupon', child: Text('Give fee coupon')),
                            ],
                          ),
                        ),
                        StoreTermsCard(key: ValueKey<String>('terms-${asString(s['id'])}'), api: _api, storeId: asString(s['id']), storeName: asString(s['name']), canEdit: widget.session.canFinance),
                        SizedBox(height: hl.space.md),
                      ],
                    ),
                  ),
                  SizedBox(height: hl.space.xl),
                  Text('Licences', style: hl.type.heading),
                  if (asMapList(_data!['licences']).isEmpty) Text('None uploaded.', style: hl.type.caption),
                  ...asMapList(_data!['licences']).map((Map<String, dynamic> l) {
                    final String ls = asString(l['status']);
                    return ListTile(
                      contentPadding: EdgeInsets.zero,
                      title: Text('${words(asString(l['kind']))} · ${asString(l['number'])}'),
                      subtitle: Text(
                        <String>[if (asString(l['expires_on']).isNotEmpty) 'Expires ${asString(l['expires_on'])}', if (asString(l['status_note']).isNotEmpty) asString(l['status_note'])].join(' · '),
                      ),
                      trailing: ls == 'submitted'
                          ? Wrap(
                              spacing: hl.space.xs,
                              children: <Widget>[
                                TextButton(
                                  key: Key('licence-verify-${asString(l['id'])}'),
                                  onPressed: review ? () => _decide('/v1/admin/licences/${asString(l['id'])}/decision', 'verify', 'Mark this licence checked?') : null,
                                  child: const Text('Verify'),
                                ),
                                TextButton(onPressed: review ? () => _decide('/v1/admin/licences/${asString(l['id'])}/decision', 'reject', 'Refuse this licence') : null, child: const Text('Refuse')),
                              ],
                            )
                          : Pill(text: words(ls), colour: statusColour(context, ls)),
                    );
                  }),
                ],
              ),
      ),
    );
  }

  /// _kyc shows the masked KYC hints and the manual check when the bank check needs a person.
  Widget _kyc(HlThemeData hl, Map<String, dynamic> k, bool review) {
    final String state = asString(k['penny_drop_status'], 'not_started');
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: <Widget>[
        Row(
          children: <Widget>[
            Text('KYC', style: hl.type.heading),
            SizedBox(width: hl.space.sm),
            Pill(text: words(state), colour: statusColour(context, state)),
          ],
        ),
        SizedBox(height: hl.space.xs),
        Text(
          <String>[
            if (asString(k['pan_hint']).isNotEmpty) 'PAN ${asString(k['pan_hint'])}',
            if (asString(k['gstin']).isNotEmpty) 'GSTIN ${asString(k['gstin'])}',
            if (asString(k['account_hint']).isNotEmpty) 'Bank ${asString(k['account_hint'])} · ${asString(k['ifsc'])}',
            if (asString(k['penny_drop_name']).isNotEmpty) 'Bank name match: ${asString(k['penny_drop_name'])}',
          ].join('\n').ifEmpty('Not filled yet.'),
          style: hl.type.body,
        ),
        if (state == 'manual_review' || state == 'pending')
          Wrap(
            spacing: hl.space.sm,
            children: <Widget>[
              TextButton(onPressed: review ? () => _decide('/v1/admin/partners/$_id/kyc/decision', 'verify', 'Mark KYC verified?') : null, child: const Text('Verify KYC')),
              TextButton(onPressed: review ? () => _decide('/v1/admin/partners/$_id/kyc/decision', 'fail', 'KYC does not match') : null, child: const Text('Mark failed')),
            ],
          ),
      ],
    );
  }
}

/// IfEmpty adds a fallback for empty text.
extension IfEmpty on String {
  /// ifEmpty returns [fallback] when this text is empty.
  String ifEmpty(String fallback) => isEmpty ? fallback : this;
}
