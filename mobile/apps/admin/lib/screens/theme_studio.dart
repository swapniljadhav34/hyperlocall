// Theme Studio for one pack (admin.md): left, every animation slot grouped by screen with filters;
// centre, the live phone preview (Day/Night, customer/partner/pilot) playing the chosen slot; right,
// the pack's details, the server's check results and the token editor. Drafts are edited and saved;
// the workflow buttons follow the server's rules (a second admin approves a pack shown everywhere,
// publish replaces the pack it takes over from, roll back puts that one back).

import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:hl_kit/hl_kit.dart';

import '../session.dart';
import '../tools.dart';
import '../ui.dart';
import 'theme_preview.dart';
import 'theme_tokens.dart';
import 'themes.dart' show packStatusColour, packWhere;

/// maxAnimationBytes is the server's limit for one animation file (themes.maxAnimationBytes).
const int maxAnimationBytes = 500 << 10;

/// _areas names the screens in slot keys ("cust.pay.success" → Payment).
const Map<String, String> _areas = <String, String>{
  'onboard': 'Onboarding',
  'loc': 'Location',
  'tab': 'Service tabs',
  'pay': 'Payment',
  'track': 'Tracking',
  'after': 'After delivery',
  'acct': 'Account',
  'elec': 'Electronics',
  'print': 'Printing',
  'garden': 'Garden & Farm',
  'move': 'Transport & Shifting',
  'book': 'Bookings',
  'rx': 'Healthcare',
  'ai': 'Suggested orders',
  'pos': 'Shop counter',
  'kyc': 'KYC',
  'integrity': 'Phone check',
  'sos': 'SOS',
};

/// slotGroup is the screen group a slot is listed under.
String slotGroup(String key) {
  final List<String> parts = key.split('.');
  if (parts.length < 3) {
    return parts.first == 'all' ? 'Everywhere' : (parts.first == 'admin' ? 'Admin console' : 'Brand moments');
  }
  final String area = _areas[parts[1]] ?? words(parts[1]);
  return switch (parts.first) {
    'all' => 'Everywhere',
    'cust' => 'Customer · $area',
    'partner' => 'Partner · $area',
    'pilot' => 'Pilot · $area',
    _ => 'Admin console',
  };
}

/// slotApps reports whether a slot is played by [app] ("" = every app).
bool slotInApp(Map<String, dynamic> slot, String app) {
  final String apps = asString(slot['apps']);
  return app.isEmpty || apps == 'all' || apps.split(',').map((String a) => a.trim()).contains(app);
}

/// ThemeStudio edits one pack.
class ThemeStudio extends StatefulWidget {
  /// Creates the studio for [pack] (a list entry).
  const ThemeStudio({
    super.key,
    required this.session,
    required this.tools,
    required this.search,
    required this.pack,
    required this.slots,
    required this.onBack,
    required this.onChanged,
    required this.onCopy,
  });

  /// session is who is signed in.
  final Session session;

  /// tools choose files and say whether the preview animates.
  final ConsoleTools tools;

  /// search filters the slot list.
  final ValueNotifier<String> search;

  /// pack is the pack's list entry (status, schedule, who submitted and approved).
  final Map<String, dynamic> pack;

  /// slots are every animation slot (key, play, priority, apps).
  final List<Map<String, dynamic>> slots;

  /// onBack returns to the list.
  final VoidCallback onBack;

  /// onChanged reloads the list after a save or workflow step.
  final Future<void> Function() onChanged;

  /// onCopy makes a new draft from this pack with the given name.
  final Future<void> Function(String name) onCopy;

  @override
  State<ThemeStudio> createState() => _ThemeStudioState();
}

class _ThemeStudioState extends State<ThemeStudio> {
  /// _tokens is the token map being edited.
  Map<String, dynamic> _tokens = <String, dynamic>{};

  /// _assets are the pack's files by slot (media views: id, url, kind, fallback).
  Map<String, Map<String, dynamic>> _assets = <String, Map<String, dynamic>>{};

  /// _problems are the server's check results for the saved pack.
  List<String> _problems = <String>[];

  /// Pack details being edited.
  final TextEditingController _name = TextEditingController();
  final TextEditingController _festival = TextEditingController();
  final TextEditingController _cities = TextEditingController();
  String _scope = 'all';
  int _priority = 0;
  DateTime? _starts;
  DateTime? _ends;

  /// _loads counts loads, so the token editor starts fresh after each one.
  int _loads = 0;

  /// _dirty is true after an unsaved edit.
  bool _dirty = false;

  /// Preview choices.
  bool _night = false;
  String _app = 'customer';
  String? _slot;
  int _replay = 0;

  /// Slot filters.
  String _appFilter = '';
  int _priorityFilter = -1;
  bool _onlyCustom = false;

  bool _loading = true;
  bool _busy = false;
  Object? _error;

  String get _id => asString(widget.pack['id']);
  String get _status => asString(widget.pack['status']);

  /// _editable is true for a draft the admin may change.
  bool get _editable => _status == 'draft' && widget.session.canEditLook;

  @override
  void initState() {
    super.initState();
    _load();
  }

  @override
  void dispose() {
    _name.dispose();
    _festival.dispose();
    _cities.dispose();
    super.dispose();
  }

  /// _load reads the pack's tokens, files and check results, and fills the details.
  Future<void> _load() async {
    try {
      final Map<String, dynamic> res = await widget.session.api.get('/v1/admin/themes/$_id/preview');
      final Map<String, dynamic> theme = asMap(res['theme']);
      if (!mounted) {
        return;
      }
      final Map<String, dynamic> p = widget.pack;
      setState(() {
        _tokens = jsonDecode(jsonEncode(asMap(theme['tokens']))) as Map<String, dynamic>;
        _assets = asMap(theme['assets']).map((String k, dynamic v) => MapEntry<String, Map<String, dynamic>>(k, asMap(v)));
        _problems = (res['problems'] is List) ? (res['problems'] as List<dynamic>).map((dynamic e) => e.toString()).toList() : <String>[];
        _name.text = asString(p['name']);
        _festival.text = asString(p['festival']);
        _scope = asString(p['scope']).isEmpty ? 'all' : asString(p['scope']);
        _priority = asInt(p['priority']);
        _starts = DateTime.tryParse(asString(p['starts_at']))?.toLocal();
        _ends = DateTime.tryParse(asString(p['ends_at']))?.toLocal();
        _cities.text = (p['city_ids'] is List) ? (p['city_ids'] as List<dynamic>).join(', ') : '';
        _loads++;
        _dirty = false;
        _loading = false;
        _error = null;
      });
    } on Object catch (e) {
      if (mounted) {
        setState(() {
          _loading = false;
          _error = e;
        });
      }
    }
  }

  /// _changed marks an edit.
  void _changed() => setState(() => _dirty = true);

  /// _cityIds reads the city list; null when a value is not a number.
  List<int>? _cityIds() {
    final List<String> parts = _cities.text.split(',').map((String s) => s.trim()).where((String s) => s.isNotEmpty).toList();
    final List<int> ids = parts.map(int.tryParse).whereType<int>().toList();
    return ids.length == parts.length ? ids : null;
  }

  /// _save stores the draft. Returns true when saved.
  Future<bool> _save() async {
    final List<int>? cities = _cityIds();
    if (cities == null) {
      showError(context, const ApiError(status: 0, code: 'cities', message: 'Cities are city numbers separated by commas.'));
      return false;
    }
    setState(() => _busy = true);
    try {
      await widget.session.api.put('/v1/admin/themes/$_id', body: <String, dynamic>{
        'name': _name.text.trim(),
        'scope': _scope,
        'festival': _festival.text.trim(),
        'tokens': _tokens,
        'assets': _assets.map((String k, Map<String, dynamic> v) => MapEntry<String, String>(k, asString(v['id']))),
        'starts_at': _starts == null ? null : rfc3339(_starts!),
        'ends_at': _ends == null ? null : rfc3339(_ends!),
        'city_ids': cities,
        'priority': _priority,
      });
      await widget.onChanged();
      await _load();
      if (mounted) {
        showDone(context, 'Draft saved.');
      }
      return true;
    } on Object catch (e) {
      if (mounted) {
        showError(context, e);
      }
      return false;
    } finally {
      if (mounted) {
        setState(() => _busy = false);
      }
    }
  }

  /// _act runs one workflow step after confirming it.
  Future<void> _act(String action) async {
    final bool everywhere = (_cityIds() ?? <int>[]).isEmpty;
    final (String title, List<String> lines, String label) = switch (action) {
      'submit' => ('Submit for review?', <String>['The server checks every colour pair, value and file again.', 'After this the pack cannot be edited; copy it to change it.'], 'Submit'),
      'approve' => ('Approve this pack?', <String>['You are the second admin: your name is recorded as the approver.'], 'Approve'),
      'publish' => (
          'Publish “${_name.text.trim()}”?',
          <String>[
            'Phones in ${everywhere ? 'every city' : 'the chosen cities'} switch to it on their next start (${packWhere(widget.pack)}).',
            'A published pack with the same app, cities and priority is retired and kept for roll back.',
          ],
          'Publish'
        ),
      'rollback' => ('Roll back?', <String>['This pack is retired at once.', 'The pack it replaced, if any, is published again; otherwise the apps use their built-in look.'], 'Roll back'),
      _ => ('Retire this pack?', <String>['It stops showing anywhere. It stays listed and can be copied.'], 'Retire'),
    };
    if (action == 'submit' && _dirty && !await _save()) {
      return;
    }
    if (!mounted || !await confirmAction(context, title: title, lines: lines, confirmLabel: label)) {
      return;
    }
    setState(() => _busy = true);
    try {
      await widget.session.api.post('/v1/admin/themes/$_id/$action');
      await widget.onChanged();
      if (mounted) {
        showDone(context, switch (action) {
          'submit' => 'Submitted for review.',
          'approve' => 'Approved.',
          'publish' => 'Published.',
          'rollback' => 'Rolled back.',
          _ => 'Retired.',
        });
      }
    } on ApiError catch (e) {
      if (mounted) {
        if (e.code == 'theme_checks_failed' && e.details['problems'] is List) {
          setState(() => _problems = (e.details['problems'] as List<dynamic>).map((dynamic x) => x.toString()).toList());
        }
        showError(context, e);
      }
    } finally {
      if (mounted) {
        setState(() => _busy = false);
      }
    }
  }

  /// _back leaves the studio, asking first when there are unsaved edits.
  Future<void> _back() async {
    if (_dirty &&
        !await confirmAction(context, title: 'Leave without saving?', lines: <String>['Your changes to this draft are lost.'], confirmLabel: 'Leave')) {
      return;
    }
    widget.onBack();
  }

  /// _copy makes a new draft from this pack.
  Future<void> _copy() async {
    final String base = _name.text.trim().isEmpty ? 'Theme' : _name.text.trim();
    await widget.onCopy(base.length > 53 ? '${base.substring(0, 53)} (copy)' : '$base (copy)');
  }

  /// _upload asks for an animation (Lottie JSON, under 500 KB) and a still image fallback, uploads
  /// both and puts the animation in the selected slot.
  Future<void> _upload(String slot) async {
    final PickedFile? anim = await widget.tools.pickFile(const <String>['.json', 'application/json']);
    if (anim == null || !mounted) {
      return;
    }
    String? problem;
    if (anim.bytes.length > maxAnimationBytes) {
      problem = 'An animation must be under 500 KB (this one is ${(anim.bytes.length / 1024).ceil()} KB).';
    } else {
      try {
        final Object? json = jsonDecode(utf8.decode(anim.bytes));
        if (json is! Map<String, dynamic> || json['layers'] is! List) {
          problem = 'That file is not a Lottie animation (it has no layers).';
        }
      } on FormatException {
        problem = 'That file is not a Lottie animation (it is not JSON).';
      }
    }
    if (problem != null) {
      showError(context, ApiError(status: 0, code: 'bad_file', message: problem));
      return;
    }
    final bool go = await confirmAction(context,
        title: 'Choose the still picture',
        lines: <String>[
          'Low-end phones, Reduce Motion and a failed download show a still picture instead of the animation.',
          'Next, choose a PNG, JPG or WebP for “$slot”.',
        ],
        confirmLabel: 'Choose picture');
    if (!go || !mounted) {
      return;
    }
    final PickedFile? still = await widget.tools.pickFile(const <String>['.png', '.jpg', '.jpeg', '.webp']);
    if (still == null || !mounted) {
      return;
    }
    setState(() => _busy = true);
    try {
      final Map<String, dynamic> image = asMap((await widget.session.api.upload('/v1/media',
          fields: <String, String>{'kind': 'image', 'purpose': 'theme'}, filename: still.name, bytes: still.bytes))['media']);
      final Map<String, dynamic> lottie = asMap((await widget.session.api.upload('/v1/media',
          fields: <String, String>{'kind': 'lottie', 'purpose': 'theme', 'fallback_id': asString(image['id'])},
          filename: anim.name,
          bytes: anim.bytes))['media']);
      if (mounted) {
        setState(() {
          _assets[slot] = lottie;
          _dirty = true;
          _replay++;
        });
        showDone(context, 'Animation added to $slot. Save the draft to keep it.');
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
    if (_loading) {
      return const Center(child: CircularProgressIndicator());
    }
    if (_error != null) {
      return ErrorPanel(error: _error!, onRetry: _load);
    }
    return Padding(
      padding: EdgeInsets.all(hl.space.lg),
      child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
        _header(hl),
        SizedBox(height: hl.space.md),
        Expanded(
          child: LayoutBuilder(builder: (BuildContext context, BoxConstraints box) {
            final bool roomy = box.maxWidth >= 1100;
            return Row(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
              SizedBox(width: roomy ? 300 : 240, child: _slotPane(hl)),
              SizedBox(width: hl.space.md),
              Expanded(child: _previewPane(hl)),
              SizedBox(width: hl.space.md),
              SizedBox(width: roomy ? 400 : 330, child: _editorPane(hl)),
            ]);
          }),
        ),
      ]),
    );
  }

  /// _header is the pack's name, state and workflow buttons.
  Widget _header(HlThemeData hl) {
    final Map<String, dynamic> p = widget.pack;
    final bool can = widget.session.canEditLook && !_busy;
    final String submittedBy = asString(p['submitted_by']);
    final String approvedBy = asString(p['approved_by']);
    final bool mine = submittedBy == 'admin:${widget.session.adminId}';
    final bool everywhere = (_cityIds() ?? <int>[]).isEmpty;
    final bool needsApproval = everywhere && approvedBy.isEmpty;
    return Row(children: <Widget>[
      IconButton(key: const Key('theme-back'), tooltip: 'All packs', onPressed: _back, icon: const Icon(Icons.arrow_back)),
      SizedBox(width: hl.space.xs),
      Flexible(child: Text(_name.text.isEmpty ? 'Theme pack' : _name.text, style: hl.type.title, overflow: TextOverflow.ellipsis)),
      SizedBox(width: hl.space.sm),
      Pill(key: const Key('theme-status'), text: words(_status), colour: packStatusColour(context, _status)),
      SizedBox(width: hl.space.sm),
      Text('v${asInt(p['version'])}', style: hl.type.caption),
      if (_dirty) ...<Widget>[SizedBox(width: hl.space.sm), Pill(text: 'Unsaved', colour: hl.colors.warning, icon: Icons.edit_outlined)],
      if (_status == 'submitted' && approvedBy.isNotEmpty) ...<Widget>[
        SizedBox(width: hl.space.sm),
        Pill(text: 'Approved', colour: hl.colors.success, icon: Icons.verified_outlined),
      ],
      const Spacer(),
      if (widget.session.canEditLook) ...<Widget>[
        if (_status == 'draft') ...<Widget>[
          OutlinedButton(key: const Key('theme-save'), onPressed: can && _dirty ? _save : null, child: const Text('Save draft')),
          SizedBox(width: hl.space.sm),
          FilledButton(key: const Key('theme-submit'), onPressed: can ? () => _act('submit') : null, child: const Text('Submit for review')),
        ],
        if (_status == 'submitted') ...<Widget>[
          if (!mine && approvedBy.isEmpty) ...<Widget>[
            OutlinedButton(key: const Key('theme-approve'), onPressed: can ? () => _act('approve') : null, child: const Text('Approve')),
            SizedBox(width: hl.space.sm),
          ],
          Tooltip(
            message: needsApproval ? 'A pack shown in every city needs a second admin’s approval first.' : '',
            child: FilledButton(key: const Key('theme-publish'), onPressed: can && !needsApproval ? () => _act('publish') : null, child: const Text('Publish')),
          ),
        ],
        if (_status == 'published')
          OutlinedButton(key: const Key('theme-rollback'), onPressed: can ? () => _act('rollback') : null, child: const Text('Roll back')),
        PopupMenuButton<String>(
          key: const Key('theme-more'),
          tooltip: 'More',
          enabled: can,
          onSelected: (String v) => v == 'copy' ? _copy() : _act('retire'),
          itemBuilder: (BuildContext context) => <PopupMenuEntry<String>>[
            const PopupMenuItem<String>(value: 'copy', child: Text('Copy to a new draft')),
            if (_status != 'retired') const PopupMenuItem<String>(value: 'retire', child: Text('Retire')),
          ],
        ),
      ],
    ]);
  }

  /// _slotPane lists every animation slot by screen, with filters.
  Widget _slotPane(HlThemeData hl) {
    return Panel(
      padding: EdgeInsets.zero,
      child: ValueListenableBuilder<String>(
        valueListenable: widget.search,
        builder: (BuildContext context, String q, _) {
          final String needle = q.toLowerCase();
          final List<Map<String, dynamic>> shown = widget.slots.where((Map<String, dynamic> s) {
            final String key = asString(s['key']);
            return slotInApp(s, _appFilter) &&
                (_priorityFilter < 0 || asInt(s['priority']) == _priorityFilter) &&
                (!_onlyCustom || _assets.containsKey(key)) &&
                (needle.isEmpty || key.contains(needle) || slotGroup(key).toLowerCase().contains(needle));
          }).toList();
          final Map<String, List<Map<String, dynamic>>> groups = <String, List<Map<String, dynamic>>>{};
          for (final Map<String, dynamic> s in shown) {
            groups.putIfAbsent(slotGroup(asString(s['key'])), () => <Map<String, dynamic>>[]).add(s);
          }
          final int custom = widget.slots.where((Map<String, dynamic> s) => _assets.containsKey(asString(s['key']))).length;
          return Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
            Padding(
              padding: EdgeInsets.fromLTRB(hl.space.md, hl.space.md, hl.space.md, hl.space.xs),
              child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                Text('Animation slots', style: hl.type.label),
                Text('$custom of ${widget.slots.length} use this pack’s own file', key: const Key('slot-count'), style: hl.type.caption),
                SizedBox(height: hl.space.sm),
                Row(children: <Widget>[
                  Expanded(
                    child: DropdownButton<String>(
                      key: const Key('slot-app'),
                      isExpanded: true,
                      isDense: true,
                      value: _appFilter,
                      items: const <DropdownMenuItem<String>>[
                        DropdownMenuItem<String>(value: '', child: Text('All apps')),
                        DropdownMenuItem<String>(value: 'customer', child: Text('Customer')),
                        DropdownMenuItem<String>(value: 'partner', child: Text('Partner')),
                        DropdownMenuItem<String>(value: 'pilot', child: Text('Pilot')),
                        DropdownMenuItem<String>(value: 'admin', child: Text('Admin')),
                      ],
                      onChanged: (String? v) => setState(() => _appFilter = v ?? ''),
                    ),
                  ),
                  SizedBox(width: hl.space.sm),
                  DropdownButton<int>(
                    key: const Key('slot-priority'),
                    isDense: true,
                    value: _priorityFilter,
                    items: const <DropdownMenuItem<int>>[
                      DropdownMenuItem<int>(value: -1, child: Text('Any')),
                      DropdownMenuItem<int>(value: 0, child: Text('P0')),
                      DropdownMenuItem<int>(value: 1, child: Text('P1')),
                      DropdownMenuItem<int>(value: 2, child: Text('P2')),
                    ],
                    onChanged: (int? v) => setState(() => _priorityFilter = v ?? -1),
                  ),
                ]),
                CheckboxListTile(
                  key: const Key('slot-only-custom'),
                  dense: true,
                  contentPadding: EdgeInsets.zero,
                  controlAffinity: ListTileControlAffinity.leading,
                  value: _onlyCustom,
                  onChanged: (bool? v) => setState(() => _onlyCustom = v ?? false),
                  title: Text('Only this pack’s files', style: hl.type.body),
                ),
              ]),
            ),
            Divider(height: 1, color: hl.colors.hairline),
            Expanded(
              child: shown.isEmpty
                  ? Center(child: Text('No slot matches.', style: hl.type.caption))
                  : ListView(
                      children: <Widget>[
                        for (final MapEntry<String, List<Map<String, dynamic>>> g in groups.entries) ...<Widget>[
                          Padding(
                            padding: EdgeInsets.fromLTRB(hl.space.md, hl.space.md, hl.space.md, hl.space.xs),
                            child: Text(g.key, style: hl.type.caption.copyWith(fontWeight: FontWeight.w700)),
                          ),
                          for (final Map<String, dynamic> s in g.value) _slotRow(hl, s),
                        ],
                      ],
                    ),
            ),
          ]);
        },
      ),
    );
  }

  /// _slotRow is one slot in the list.
  Widget _slotRow(HlThemeData hl, Map<String, dynamic> s) {
    final String key = asString(s['key']);
    final bool selected = key == _slot;
    final bool own = _assets.containsKey(key);
    return Material(
      color: selected ? hl.colors.tint(hl.colors.accent, 0.16) : hl.colors.surface,
      child: InkWell(
        key: Key('slot-$key'),
        onTap: () => setState(() {
          _slot = key;
          _replay++;
          final String apps = asString(s['apps']);
          if (apps != 'all' && !slotInApp(s, _app)) {
            _app = <String>['customer', 'partner', 'pilot'].firstWhere((String a) => apps.contains(a), orElse: () => _app);
          }
        }),
        child: Padding(
          padding: EdgeInsets.symmetric(horizontal: hl.space.md, vertical: hl.space.xs + 2),
          child: Row(children: <Widget>[
            Icon(own ? Icons.check_circle : Icons.circle_outlined, size: 16, color: own ? hl.colors.success : hl.colors.muted),
            SizedBox(width: hl.space.sm),
            Expanded(child: Text(key, style: hl.type.caption.copyWith(color: hl.colors.ink), overflow: TextOverflow.ellipsis)),
            Text('${words(asString(s['play']))} · P${asInt(s['priority'])}', style: hl.type.caption),
          ]),
        ),
      ),
    );
  }

  /// _previewPane is the phone and the selected slot's details.
  Widget _previewPane(HlThemeData hl) {
    final Map<String, String> urls = _assets.map((String k, Map<String, dynamic> v) => MapEntry<String, String>(k, asString(v['url'])));
    final Map<String, dynamic>? slot = _slot == null ? null : widget.slots.where((Map<String, dynamic> s) => s['key'] == _slot).firstOrNull;
    return Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
      Wrap(alignment: WrapAlignment.center, spacing: hl.space.sm, runSpacing: hl.space.xs, children: <Widget>[
        SegmentedButton<String>(
          key: const Key('preview-app'),
          showSelectedIcon: false,
          segments: previewApps.map(((String, String) a) => ButtonSegment<String>(value: a.$1, label: Text(a.$2))).toList(),
          selected: <String>{_app},
          onSelectionChanged: (Set<String> v) => setState(() => _app = v.first),
        ),
        IconButton(
          key: const Key('preview-night'),
          tooltip: _night ? 'Show Day' : 'Show Night',
          onPressed: () => setState(() => _night = !_night),
          icon: Icon(_night ? Icons.dark_mode : Icons.light_mode_outlined),
        ),
      ]),
      SizedBox(height: hl.space.sm),
      Expanded(
        child: PhonePreview(
          tokens: _tokens,
          night: _night,
          app: _app,
          slot: _slot,
          overrides: urls,
          animate: widget.tools.animate,
          replay: _replay,
        ),
      ),
      SizedBox(height: hl.space.sm),
      Panel(
        key: const Key('slot-detail'),
        padding: EdgeInsets.all(hl.space.md),
        child: slot == null
            ? Text('Choose a slot on the left to play it in the phone.', style: hl.type.caption, textAlign: TextAlign.center)
            : Row(children: <Widget>[
                Expanded(
                  child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                    Text(_slot!, style: hl.type.label, overflow: TextOverflow.ellipsis),
                    Text(
                      '${words(asString(slot['play']))} · P${asInt(slot['priority'])} · ${asString(slot['apps'])} · '
                      '${_assets.containsKey(_slot) ? 'this pack’s file' : 'built-in art'}',
                      style: hl.type.caption,
                    ),
                  ]),
                ),
                IconButton(key: const Key('slot-replay'), tooltip: 'Play again', onPressed: () => setState(() => _replay++), icon: const Icon(Icons.replay)),
                if (_editable) ...<Widget>[
                  if (_assets.containsKey(_slot))
                    TextButton(
                      key: const Key('slot-remove'),
                      onPressed: _busy
                          ? null
                          : () => setState(() {
                                _assets.remove(_slot);
                                _dirty = true;
                                _replay++;
                              }),
                      child: const Text('Use built-in'),
                    ),
                  SizedBox(width: hl.space.xs),
                  FilledButton.tonal(
                    key: const Key('slot-upload'),
                    onPressed: _busy ? null : () => _upload(_slot!),
                    child: Text(_assets.containsKey(_slot) ? 'Replace file' : 'Upload animation'),
                  ),
                ],
              ]),
      ),
    ]);
  }

  /// _editorPane holds the pack's details, the check results and the token editor.
  Widget _editorPane(HlThemeData hl) {
    final bool on = _editable && !_busy;
    return ListView(children: <Widget>[
      if (!_editable)
        Padding(
          padding: EdgeInsets.only(bottom: hl.space.md),
          child: Panel(
            child: Text(
              widget.session.canEditLook
                  ? 'Only a draft can be changed. Use “Copy to a new draft” in the ⋮ menu to change this pack.'
                  : 'Your role can look at themes but not change them.',
              style: hl.type.body,
            ),
          ),
        ),
      Padding(
        padding: EdgeInsets.only(bottom: hl.space.md),
        child: Panel(
          key: const Key('theme-problems'),
          child: _problems.isEmpty
              ? Row(children: <Widget>[
                  Icon(Icons.check_circle_outline, color: hl.colors.success),
                  SizedBox(width: hl.space.sm),
                  Expanded(child: Text('The saved pack passes every server check.', style: hl.type.body)),
                ])
              : Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                  Text('Fix before publishing (${_problems.length})', style: hl.type.label.copyWith(color: hl.colors.danger)),
                  SizedBox(height: hl.space.xs),
                  for (final String p in _problems)
                    Padding(
                      padding: EdgeInsets.only(bottom: hl.space.xs),
                      child: Row(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                        Icon(Icons.error_outline, size: 18, color: hl.colors.danger),
                        SizedBox(width: hl.space.xs),
                        Expanded(child: Text(p, style: hl.type.body)),
                      ]),
                    ),
                  Text('These are for the saved version; save again after fixing.', style: hl.type.caption),
                ]),
        ),
      ),
      Padding(
        padding: EdgeInsets.only(bottom: hl.space.md),
        child: Panel(
          child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
            Text('Pack', style: hl.type.label),
            SizedBox(height: hl.space.sm),
            TextField(
              key: const Key('theme-name'),
              controller: _name,
              enabled: on,
              maxLength: 60,
              onChanged: (_) => _changed(),
              decoration: const InputDecoration(labelText: 'Name', isDense: true, border: OutlineInputBorder()),
            ),
            TextField(
              key: const Key('theme-festival'),
              controller: _festival,
              enabled: on,
              maxLength: 60,
              onChanged: (_) => _changed(),
              decoration: const InputDecoration(labelText: 'Festival (optional)', isDense: true, border: OutlineInputBorder()),
            ),
            Row(children: <Widget>[
              Expanded(
                child: DropdownButtonFormField<String>(
                  key: const Key('theme-scope'),
                  isExpanded: true,
                  initialValue: _scope,
                  isDense: true,
                  decoration: const InputDecoration(labelText: 'Apps', border: OutlineInputBorder()),
                  items: const <String>['all', 'customer', 'partner', 'pilot', 'admin']
                      .map((String s) => DropdownMenuItem<String>(value: s, child: Text(s == 'all' ? 'All apps' : words(s))))
                      .toList(),
                  onChanged: on
                      ? (String? v) {
                          _scope = v ?? 'all';
                          _changed();
                        }
                      : null,
                ),
              ),
              SizedBox(width: hl.space.sm),
              SizedBox(
                width: 110,
                child: DropdownButtonFormField<int>(
                  key: const Key('theme-priority'),
                  isExpanded: true,
                  initialValue: <int>[0, 10, 20, 50, 100].contains(_priority) ? _priority : null,
                  isDense: true,
                  decoration: const InputDecoration(labelText: 'Priority', border: OutlineInputBorder()),
                  items: <int>[0, 10, 20, 50, 100].map((int p) => DropdownMenuItem<int>(value: p, child: Text('$p'))).toList(),
                  onChanged: on
                      ? (int? v) {
                          _priority = v ?? 0;
                          _changed();
                        }
                      : null,
                ),
              ),
            ]),
            SizedBox(height: hl.space.sm),
            TextField(
              key: const Key('theme-cities'),
              controller: _cities,
              enabled: on,
              onChanged: (_) => _changed(),
              decoration: const InputDecoration(
                labelText: 'City numbers (empty = every city)',
                helperText: 'A pack for every city needs a second admin’s approval.',
                isDense: true,
                border: OutlineInputBorder(),
              ),
            ),
            SizedBox(height: hl.space.sm),
            _when(hl, 'Starts', _starts, on, (DateTime? v) => _starts = v, 'now'),
            _when(hl, 'Ends', _ends, on, (DateTime? v) => _ends = v, 'no end'),
          ]),
        ),
      ),
      TokenEditor(
        key: ValueKey<String>('tokens-$_loads'),
        tokens: _tokens,
        enabled: on,
        night: _night,
        onNight: (bool v) => setState(() => _night = v),
        onChanged: _changed,
      ),
    ]);
  }

  /// _when is one schedule line with Choose and Clear.
  Widget _when(HlThemeData hl, String label, DateTime? value, bool on, ValueChanged<DateTime?> set, String none) {
    return Row(children: <Widget>[
      Expanded(child: Text('$label: ${value == null ? none : formatWhen(value.toIso8601String())}', style: hl.type.body)),
      TextButton(
        onPressed: on
            ? () async {
                final DateTime now = DateTime.now();
                final DateTime? picked = await pickDateTime(context, initial: value ?? now, first: now.subtract(const Duration(days: 1)), last: now.add(const Duration(days: 366)));
                if (picked != null && mounted) {
                  set(picked);
                  _changed();
                }
              }
            : null,
        child: const Text('Choose'),
      ),
      if (value != null)
        TextButton(
          onPressed: on
              ? () {
                  set(null);
                  _changed();
                }
              : null,
          child: const Text('Clear'),
        ),
    ]);
  }
}
