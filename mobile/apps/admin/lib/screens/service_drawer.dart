// A service's detail drawer on the switchboard: readiness checklist, tester allowlists (phones,
// stores, pilots as chips; zones as a geofence list with an outline preview) and the change history.

import 'package:flutter/material.dart';
import 'package:hl_kit/hl_kit.dart';

import '../api.dart';
import '../session.dart';
import '../ui.dart';

/// ServiceDrawer shows and edits one service's testers and shows its readiness and history.
class ServiceDrawer extends StatefulWidget {
  /// Creates the drawer.
  const ServiceDrawer({super.key, required this.session, required this.service, required this.readiness, required this.onChanged});

  /// session is who is signed in.
  final Session session;

  /// service is the switchboard row.
  final Map<String, dynamic> service;

  /// readiness is its readiness list.
  final Map<String, dynamic> readiness;

  /// onChanged reloads the switchboard after a save.
  final Future<void> Function() onChanged;

  @override
  State<ServiceDrawer> createState() => _ServiceDrawerState();
}

class _ServiceDrawerState extends State<ServiceDrawer> {
  /// The allowlists being edited.
  late List<String> _phones;
  late List<String> _stores;
  late List<String> _pilots;
  late Set<int> _zones;

  /// _allZones are every delivery zone (for the geofence list).
  List<Map<String, dynamic>> _allZones = <Map<String, dynamic>>[];

  /// _history is the service's change history, newest first.
  List<Map<String, dynamic>> _history = <Map<String, dynamic>>[];

  /// _saving is true while the allowlists are saved.
  bool _saving = false;

  AdminApi get _api => widget.session.api;
  String get _key => asString(widget.service['key']);

  @override
  void initState() {
    super.initState();
    List<String> list(String k) => (widget.service[k] as List<dynamic>? ?? <dynamic>[]).map((dynamic e) => e.toString()).toList();
    _phones = list('test_phones');
    _stores = list('test_store_ids');
    _pilots = list('test_pilot_ids');
    _zones = (widget.service['test_zone_ids'] as List<dynamic>? ?? <dynamic>[]).map((dynamic e) => asInt(e)).toSet();
    _loadExtras();
  }

  /// _loadExtras reads the zones and the history.
  Future<void> _loadExtras() async {
    try {
      final List<Map<String, dynamic>> zones = asMapList((await _api.get('/v1/admin/zones'))['zones']);
      final List<Map<String, dynamic>> hist = asMapList((await _api.get('/v1/admin/services/$_key/audit'))['changes']);
      if (mounted) {
        setState(() {
          _allZones = zones;
          _history = hist;
        });
      }
    } on Object catch (e) {
      if (mounted) {
        showError(context, e);
      }
    }
  }

  /// _save sends the allowlists.
  Future<void> _save() async {
    setState(() => _saving = true);
    try {
      await _api.patch('/v1/admin/services/$_key', body: <String, dynamic>{'test_phones': _phones, 'test_store_ids': _stores, 'test_pilot_ids': _pilots, 'test_zone_ids': _zones.toList()..sort()});
      await widget.onChanged();
      await _loadExtras();
      if (mounted) {
        showDone(context, 'Testers saved.');
      }
    } on Object catch (e) {
      if (mounted) {
        showError(context, e);
      }
    } finally {
      if (mounted) {
        setState(() => _saving = false);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    final bool canEdit = widget.session.canSwitch;
    final Map<String, dynamic> r = widget.readiness;
    return SafeArea(
      child: ListView(
        padding: EdgeInsets.all(hl.space.xl),
        children: <Widget>[
          Row(
            children: <Widget>[
              Icon(serviceIcon(_key), color: hl.colors.ink),
              SizedBox(width: hl.space.sm),
              Expanded(child: Text(asString(widget.service['name_en']), style: hl.type.title)),
              ModeChip(status: asString(widget.service['status'])),
              IconButton(tooltip: 'Close', onPressed: () => Navigator.of(context).maybePop(), icon: const Icon(FluentIcons.dismiss_24_regular)),
            ],
          ),
          SizedBox(height: hl.space.xl),
          Text('Readiness', style: hl.type.heading),
          SizedBox(height: hl.space.xs),
          Text(
            '${asInt(r['businesses_ready'])} of ${asInt(r['businesses_total'])} businesses ready'
            '${asBool(r['needs_pilots']) ? ' · ${asInt(r['pilots_ready'])} pilots ready' : ''}'
            '${(r['vehicles'] as List<dynamic>? ?? <dynamic>[]).isNotEmpty ? ' (${(r['vehicles'] as List<dynamic>).map((dynamic v) => words(v.toString())).join(', ')})' : ''}',
            style: hl.type.caption,
          ),
          SizedBox(height: hl.space.sm),
          ...asMapList(r['checks']).map((Map<String, dynamic> c) => _CheckRow(check: c)),
          SizedBox(height: hl.space.xl),
          Text('Testers', style: hl.type.heading),
          SizedBox(height: hl.space.xs),
          Text('A testing service shows only to these phones and zones. Empty store or pilot lists let any approved one serve testers.', style: hl.type.caption),
          SizedBox(height: hl.space.md),
          ChipList(
            key: const Key('testers-phones'),
            label: 'Tester phones',
            hint: '10-digit mobile number',
            values: _phones,
            enabled: canEdit,
            validate: (String v) => RegExp(r'^(\+91)?[6-9]\d{9}$').hasMatch(v.replaceAll(' ', '')) ? null : 'Enter a 10-digit mobile number',
            onChanged: (List<String> v) => setState(() => _phones = v),
          ),
          ChipList(
            key: const Key('testers-stores'),
            label: 'Stores (ids)',
            hint: 'Store id',
            values: _stores,
            enabled: canEdit,
            validate: _uuid,
            onChanged: (List<String> v) => setState(() => _stores = v),
          ),
          ChipList(
            key: const Key('testers-pilots'),
            label: 'Pilots (ids)',
            hint: 'Pilot id',
            values: _pilots,
            enabled: canEdit,
            validate: _uuid,
            onChanged: (List<String> v) => setState(() => _pilots = v),
          ),
          SizedBox(height: hl.space.sm),
          Text('Geofences (zones)', style: hl.type.label),
          SizedBox(height: hl.space.xs),
          if (_allZones.isEmpty) Text('No zones yet. Add zones under Places.', style: hl.type.caption),
          if (_allZones.isNotEmpty)
            Panel(
              padding: EdgeInsets.all(hl.space.sm),
              child: Column(
                children: <Widget>[
                  SizedBox(
                    height: 160,
                    child: ZonePreview(zones: _allZones, selected: _zones, line: hl.colors.muted, fill: hl.colors.tint(hl.colors.warning, 0.35), selectedLine: hl.colors.warning),
                  ),
                  ..._allZones.map((Map<String, dynamic> z) {
                    final int id = asInt(z['id']);
                    return CheckboxListTile(
                      key: Key('zone-$id'),
                      dense: true,
                      value: _zones.contains(id),
                      onChanged: canEdit ? (bool? v) => setState(() => v == true ? _zones.add(id) : _zones.remove(id)) : null,
                      title: Text(asString(z['name'])),
                      subtitle: Text('City ${asInt(z['city_id'])}${asBool(z['is_active']) ? '' : ' · inactive'}'),
                    );
                  }),
                ],
              ),
            ),
          SizedBox(height: hl.space.md),
          if (canEdit) FilledButton(key: const Key('save-testers'), onPressed: _saving ? null : _save, child: const Text('Save testers')),
          SizedBox(height: hl.space.xl),
          Text('Change history', style: hl.type.heading),
          SizedBox(height: hl.space.sm),
          if (_history.isEmpty) Text('No changes yet.', style: hl.type.caption),
          ..._history.map((Map<String, dynamic> h) => _HistoryRow(change: h)),
        ],
      ),
    );
  }

  /// _uuid checks a store or pilot id.
  String? _uuid(String v) => RegExp(r'^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$').hasMatch(v) ? null : 'Paste the full id';
}

/// _CheckRow is one readiness line.
class _CheckRow extends StatelessWidget {
  const _CheckRow({required this.check});

  final Map<String, dynamic> check;

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    final bool ok = asBool(check['ok']);
    final bool blocks = asBool(check['blocks_live']);
    final Color colour = ok ? hl.colors.success : (blocks ? hl.colors.danger : hl.colors.warning);
    final String state = ok ? 'Done' : (blocks ? 'Blocks Live' : 'Note');
    return Padding(
      padding: EdgeInsets.only(bottom: hl.space.sm),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Icon(ok ? FluentIcons.checkmark_circle_24_filled : (blocks ? FluentIcons.prohibited_24_regular : FluentIcons.info_24_regular), color: colour, size: 20),
          SizedBox(width: hl.space.sm),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: <Widget>[
                Text(asString(check['label']), style: hl.type.body),
                if (!ok && asString(check['detail']).isNotEmpty) Text(asString(check['detail']), style: hl.type.caption),
              ],
            ),
          ),
          Pill(text: state, colour: colour),
        ],
      ),
    );
  }
}

/// _HistoryRow is one switchboard change: when, who and what changed.
class _HistoryRow extends StatelessWidget {
  const _HistoryRow({required this.change});

  final Map<String, dynamic> change;

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    final Map<String, dynamic> before = asMap(change['before']);
    final Map<String, dynamic> after = asMap(change['after']);
    final List<String> diffs = <String>[
      for (final String k in after.keys)
        if (before[k].toString() != after[k].toString()) '${_fieldName(k)}: ${_show(before[k])} → ${_show(after[k])}',
    ];
    return Padding(
      padding: EdgeInsets.only(bottom: hl.space.md),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Text('${formatWhen(change['created_at'])} · ${asString(change['by'])}', style: hl.type.caption),
          Text(diffs.isEmpty ? 'Saved without changes' : diffs.join('\n'), style: hl.type.body),
        ],
      ),
    );
  }

  /// _fieldName names an audited field.
  static String _fieldName(String k) =>
      const <String, String>{
        'status': 'State',
        'mode': 'Mode',
        'test_phones': 'Tester phones',
        'test_stores': 'Tester stores',
        'test_pilots': 'Tester pilots',
        'test_zones': 'Zones',
        'city_ids': 'Cities',
        'licence_confirmed': 'Platform licence',
        'sec95': 'Section 9(5)',
      }[k] ??
      words(k);

  /// _show writes an audited value.
  static String _show(Object? v) {
    if (v is List) {
      return v.isEmpty ? 'none' : v.join(', ');
    }
    if (v == 'directory_lead_gen') {
      return 'directory';
    }
    return v == null ? '—' : v.toString();
  }
}

/// ChipList edits a list of short values as removable chips plus an add box.
class ChipList extends StatefulWidget {
  /// Creates the editor.
  const ChipList({super.key, required this.label, required this.hint, required this.values, required this.enabled, required this.validate, required this.onChanged});

  /// label names the list; hint is the add box's placeholder.
  final String label;
  final String hint;

  /// values are the current entries.
  final List<String> values;

  /// enabled allows changes.
  final bool enabled;

  /// validate returns a problem with a new entry, or null.
  final String? Function(String value) validate;

  /// onChanged receives the new list.
  final ValueChanged<List<String>> onChanged;

  @override
  State<ChipList> createState() => _ChipListState();
}

class _ChipListState extends State<ChipList> {
  final TextEditingController _text = TextEditingController();

  /// _problem is the last refused entry's problem.
  String? _problem;

  @override
  void dispose() {
    _text.dispose();
    super.dispose();
  }

  void _add() {
    final String v = _text.text.trim();
    if (v.isEmpty) {
      return;
    }
    final String? problem = widget.validate(v);
    setState(() => _problem = problem);
    if (problem != null || widget.values.contains(v)) {
      return;
    }
    widget.onChanged(<String>[...widget.values, v]);
    _text.clear();
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    return Padding(
      padding: EdgeInsets.only(bottom: hl.space.md),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Text(widget.label, style: hl.type.label),
          SizedBox(height: hl.space.xs),
          Wrap(
            spacing: hl.space.xs,
            runSpacing: hl.space.xs,
            children: <Widget>[
              if (widget.values.isEmpty) Text('None', style: hl.type.caption),
              ...widget.values.map((String v) => InputChip(label: Text(v), onDeleted: widget.enabled ? () => widget.onChanged(widget.values.where((String x) => x != v).toList()) : null)),
            ],
          ),
          if (widget.enabled)
            TextField(
              controller: _text,
              onSubmitted: (_) => _add(),
              decoration: InputDecoration(
                isDense: true,
                hintText: widget.hint,
                errorText: _problem,
                suffixIcon: IconButton(tooltip: 'Add', icon: const Icon(FluentIcons.add_24_regular), onPressed: _add),
              ),
            ),
        ],
      ),
    );
  }
}

/// ZonePreview draws the zone outlines, scaled to fit, with the selected ones filled. Zones are
/// [lat, lng] corner lists; north is up.
class ZonePreview extends StatelessWidget {
  /// Creates the preview.
  const ZonePreview({super.key, required this.zones, required this.selected, required this.line, required this.fill, required this.selectedLine});

  final List<Map<String, dynamic>> zones;
  final Set<int> selected;
  final Color line;
  final Color fill;
  final Color selectedLine;

  @override
  Widget build(BuildContext context) => CustomPaint(
    size: Size.infinite,
    painter: _ZonePainter(
      shapes: zones
          .map(
            (Map<String, dynamic> z) => (
              selected.contains(asInt(z['id'])),
              (z['area'] as List<dynamic>? ?? <dynamic>[])
                  .whereType<List<dynamic>>()
                  .where((List<dynamic> p) => p.length == 2)
                  .map((List<dynamic> p) => Offset((p[1] as num).toDouble(), (p[0] as num).toDouble()))
                  .toList(),
            ),
          )
          .toList(),
      line: line,
      fill: fill,
      selectedLine: selectedLine,
    ),
  );
}

class _ZonePainter extends CustomPainter {
  _ZonePainter({required this.shapes, required this.line, required this.fill, required this.selectedLine});

  /// shapes are (selected, points as (lng, lat)).
  final List<(bool, List<Offset>)> shapes;
  final Color line;
  final Color fill;
  final Color selectedLine;

  @override
  void paint(Canvas canvas, Size size) {
    final List<Offset> all = shapes.expand(((bool, List<Offset>) s) => s.$2).toList();
    if (all.isEmpty) {
      return;
    }
    double minX = all.first.dx, maxX = all.first.dx, minY = all.first.dy, maxY = all.first.dy;
    for (final Offset p in all) {
      minX = p.dx < minX ? p.dx : minX;
      maxX = p.dx > maxX ? p.dx : maxX;
      minY = p.dy < minY ? p.dy : minY;
      maxY = p.dy > maxY ? p.dy : maxY;
    }
    const double pad = 8;
    final double spanX = (maxX - minX).abs() < 1e-9 ? 1e-9 : maxX - minX;
    final double spanY = (maxY - minY).abs() < 1e-9 ? 1e-9 : maxY - minY;
    final double scale = [(size.width - 2 * pad) / spanX, (size.height - 2 * pad) / spanY].reduce((double a, double b) => a < b ? a : b);
    Offset map(Offset p) => Offset(pad + (p.dx - minX) * scale, size.height - pad - (p.dy - minY) * scale);
    for (final (bool sel, List<Offset> pts) in shapes) {
      if (pts.length < 3) {
        continue;
      }
      final Path path = Path()..addPolygon(pts.map(map).toList(), true);
      if (sel) {
        canvas.drawPath(path, Paint()..color = fill);
      }
      canvas.drawPath(
        path,
        Paint()
          ..style = PaintingStyle.stroke
          ..strokeWidth = sel ? 2 : 1
          ..color = sel ? selectedLine : line,
      );
    }
  }

  @override
  bool shouldRepaint(_ZonePainter old) => old.shapes != shapes || old.fill != fill;
}
