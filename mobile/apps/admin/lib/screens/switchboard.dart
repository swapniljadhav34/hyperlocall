// Master Service Switchboard (S10): every service as a card, grouped by family, with an
// Off / Testing / Live control and a Transactional ↔ Directory toggle where allowed. Each change
// opens a confirm dialog saying what customers will see and listing blockers (platform licence,
// Section 9(5), CA/Lawyer sign-offs); a blocker disables the change. The server enforces the same.

import 'package:flutter/material.dart';
import 'package:hl_kit/hl_kit.dart';

import '../api.dart';
import '../session.dart';
import '../ui.dart';
import 'service_drawer.dart';

/// families are the switchboard groups in page order, with their headings.
const List<(String, String)> families = <(String, String)>[
  ('retail', 'Retail'),
  ('home_services', 'Home services'),
  ('mobility', 'Mobility'),
  ('business', 'Business'),
  ('health', 'Health'),
  ('food', 'Food'),
];

/// SwitchboardPage is the switchboard.
class SwitchboardPage extends StatefulWidget {
  /// Creates the page.
  const SwitchboardPage({super.key, required this.session, required this.search});

  /// session is who is signed in.
  final Session session;

  /// search filters the cards by name.
  final ValueNotifier<String> search;

  @override
  State<SwitchboardPage> createState() => _SwitchboardPageState();
}

class _SwitchboardPageState extends State<SwitchboardPage> {
  /// _services are the services with their switchboard state, in server order.
  List<Map<String, dynamic>> _services = <Map<String, dynamic>>[];

  /// _ready is each service's readiness by key.
  Map<String, Map<String, dynamic>> _ready = <String, Map<String, dynamic>>{};

  /// _signoffs are the outside sign-offs; _cleared the ones the owner has marked done.
  List<Map<String, dynamic>> _signoffs = <Map<String, dynamic>>[];
  Set<String> _cleared = <String>{};

  /// _loading and _error describe the last load.
  bool _loading = true;
  Object? _error;

  /// _busyKey is the service being changed (its controls are disabled meanwhile).
  String? _busyKey;

  /// _open is the service whose detail drawer is open.
  String? _open;

  /// _scaffold opens the detail drawer.
  final GlobalKey<ScaffoldState> _scaffold = GlobalKey<ScaffoldState>();

  AdminApi get _api => widget.session.api;

  @override
  void initState() {
    super.initState();
    widget.search.addListener(_onSearch);
    _load();
  }

  @override
  void dispose() {
    widget.search.removeListener(_onSearch);
    super.dispose();
  }

  void _onSearch() => setState(() {});

  /// _load reads the services and their readiness.
  Future<void> _load() async {
    try {
      final List<Map<String, dynamic>> svcs = asMapList((await _api.get('/v1/admin/services'))['services']);
      final Map<String, dynamic> ready = await _api.get('/v1/admin/services/readiness');
      if (!mounted) {
        return;
      }
      setState(() {
        _services = svcs;
        _ready = <String, Map<String, dynamic>>{for (final Map<String, dynamic> r in asMapList(ready['services'])) asString(r['key']): r};
        _signoffs = asMapList(ready['signoffs']);
        _cleared = (ready['cleared_signoffs'] as List<dynamic>? ?? <dynamic>[]).map((dynamic e) => e.toString()).toSet();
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

  /// _failing lists the failing checks of a service that block [status] (or only warn when
  /// [blocking] is false).
  List<String> _failing(String key, String status, {required bool blocking}) {
    final List<Map<String, dynamic>> checks = asMapList(_ready[key]?['checks']);
    return checks
        .where((Map<String, dynamic> c) {
          if (asBool(c['ok'])) {
            return false;
          }
          final bool blocks = status == 'live' ? asBool(c['blocks_live']) : (status == 'testing' && asBool(c['blocks_testing']));
          return blocking ? blocks : !blocks;
        })
        .map((Map<String, dynamic> c) {
          final String detail = asString(c['detail']);
          return detail.isEmpty ? asString(c['label']) : '${asString(c['label'])}: $detail';
        })
        .toList();
  }

  /// _whatChanges says in plain words what moving [s] to [to] does.
  List<String> _whatChanges(Map<String, dynamic> s, String to) {
    final String name = asString(s['name_en']);
    final List<dynamic> cities = s['city_ids'] as List<dynamic>? ?? <dynamic>[];
    switch (to) {
      case 'live':
        return <String>[
          'Customers ${cities.isEmpty ? 'in every city' : 'in ${cities.length} chosen ${cities.length == 1 ? 'city' : 'cities'}'} will see $name wherever a ready business serves them.',
          if (asString(s['mode']) == 'directory_lead_gen') 'It runs as a directory: Call and WhatsApp only, nothing is ordered or paid in the app.',
          'Partners and pilots can take its work.',
        ];
      case 'testing':
        final int phones = (s['test_phones'] as List<dynamic>? ?? <dynamic>[]).length;
        final int zones = (s['test_zone_ids'] as List<dynamic>? ?? <dynamic>[]).length;
        final int stores = (s['test_store_ids'] as List<dynamic>? ?? <dynamic>[]).length;
        final int pilots = (s['test_pilot_ids'] as List<dynamic>? ?? <dynamic>[]).length;
        return <String>[
          'Hidden from everyone except testers: $phones tester ${phones == 1 ? 'phone' : 'phones'} and $zones ${zones == 1 ? 'zone' : 'zones'}.',
          'Served by ${stores == 0 ? 'any approved store' : '$stores listed ${stores == 1 ? 'store' : 'stores'}'} and ${pilots == 0 ? 'any pilot' : '$pilots listed ${pilots == 1 ? 'pilot' : 'pilots'}'}.',
        ];
      default:
        return <String>['Hidden from everyone at once: no tile, search result, banner, menu, onboarding option or notification.', 'Orders and bookings already placed are still finished.'];
    }
  }

  /// _setStatus asks, then moves a service to off, testing or live.
  Future<void> _setStatus(Map<String, dynamic> s, String to) async {
    final String key = asString(s['key']);
    if (to == asString(s['status'])) {
      return;
    }
    final List<String> lines = <String>[..._whatChanges(s, to), ..._failing(key, to, blocking: false).map((String w) => 'Note — $w')];
    final bool ok = await confirmAction(
      context,
      title: '${modeLabel(to)}: ${asString(s['name_en'])}?',
      lines: lines,
      blockers: _failing(key, to, blocking: true),
      confirmLabel: 'Switch to ${modeLabel(to)}',
    );
    if (ok) {
      await _patch(key, <String, dynamic>{'status': to}, 'Switched to ${modeLabel(to)}.');
    }
  }

  /// _setMode asks, then switches between transactional and directory.
  Future<void> _setMode(Map<String, dynamic> s, bool directory) async {
    final String key = asString(s['key']);
    final String name = asString(s['name_en']);
    final List<String> blockers = <String>[];
    if (!directory && asString(s['status']) == 'live') {
      // Going back to selling while live is a step to Live: the sign-offs apply.
      blockers.addAll(_failing(key, 'live', blocking: true));
    }
    final bool ok = await confirmAction(
      context,
      title: directory ? 'Run $name as a directory?' : 'Take orders for $name in the app?',
      lines: directory
          ? <String>['Businesses are listed with equal Call and WhatsApp buttons.', 'Nothing is ordered or paid through HyperLocall.']
          : <String>['Customers order and book in the app again.', 'Licence, tax and sign-off rules apply.'],
      blockers: blockers,
      confirmLabel: directory ? 'Switch to directory' : 'Switch to transactional',
    );
    if (ok) {
      await _patch(key, <String, dynamic>{'mode': directory ? 'directory_lead_gen' : 'transactional'}, 'Mode changed.');
    }
  }

  /// _patch sends a switchboard change and reloads.
  Future<void> _patch(String key, Map<String, dynamic> body, String done) async {
    setState(() => _busyKey = key);
    try {
      await _api.patch('/v1/admin/services/$key', body: body);
      await _load();
      if (mounted) {
        showDone(context, done);
      }
    } on Object catch (e) {
      if (mounted) {
        showError(context, e);
      }
    } finally {
      if (mounted) {
        setState(() => _busyKey = null);
      }
    }
  }

  /// _toggleSignoff marks an outside sign-off cleared or open again (owner only).
  Future<void> _toggleSignoff(String key, bool cleared) async {
    final Set<String> next = <String>{..._cleared};
    cleared ? next.add(key) : next.remove(key);
    try {
      await _api.put(
        '/v1/admin/platform-settings',
        body: <String, dynamic>{
          'values': <String, String>{'compliance.cleared_signoffs': next.join(',')},
        },
      );
      await _load();
    } on Object catch (e) {
      if (mounted) {
        showError(context, e);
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
      return ErrorPanel(
        error: _error!,
        onRetry: () {
          setState(() => _loading = true);
          _load();
        },
      );
    }
    final String q = widget.search.value.toLowerCase();
    final List<Map<String, dynamic>> shown = _services.where((Map<String, dynamic> s) => q.isEmpty || asString(s['name_en']).toLowerCase().contains(q) || asString(s['key']).contains(q)).toList();
    int count(String st) => _services.where((Map<String, dynamic> s) => asString(s['status']) == st).length;
    final Map<String, dynamic>? open = _open == null ? null : _services.cast<Map<String, dynamic>?>().firstWhere((Map<String, dynamic>? s) => asString(s?['key']) == _open, orElse: () => null);
    return Scaffold(
      key: _scaffold,
      backgroundColor: hl.colors.canvas,
      endDrawer: open == null
          ? null
          : Drawer(
              width: 560,
              child: ServiceDrawer(key: ValueKey<String>(_open!), session: widget.session, service: open, readiness: _ready[_open] ?? <String, dynamic>{}, onChanged: _load),
            ),
      onEndDrawerChanged: (bool opened) {
        if (!opened) {
          setState(() => _open = null);
        }
      },
      body: ListView(
        padding: EdgeInsets.all(hl.space.xl),
        children: <Widget>[
          PageHeader(
            title: 'Master Service Switchboard',
            subtitle:
                '${_services.length} services · ${count('live')} live · ${count('testing')} testing · ${count('off')} off. '
                'Off means invisible everywhere, checked by the server.',
            actions: <Widget>[IconButton(tooltip: 'Reload', onPressed: _load, icon: const Icon(FluentIcons.arrow_clockwise_24_regular))],
          ),
          _SignoffPanel(signoffs: _signoffs, cleared: _cleared, canEdit: widget.session.isOwner, onToggle: _toggleSignoff),
          SizedBox(height: hl.space.xl),
          if (shown.isEmpty) Text('No service matches “${widget.search.value}”.', style: hl.type.body),
          for (final (String family, String heading) in families)
            if (shown.any((Map<String, dynamic> s) => asString(s['group_key']) == family)) ...<Widget>[
              Text(heading, style: hl.type.heading),
              SizedBox(height: hl.space.md),
              LayoutBuilder(
                builder: (BuildContext context, BoxConstraints box) {
                  final int columns = box.maxWidth >= 1180 ? 4 : (box.maxWidth >= 860 ? 3 : (box.maxWidth >= 560 ? 2 : 1));
                  final double width = (box.maxWidth - hl.space.lg * (columns - 1)) / columns;
                  return Wrap(
                    spacing: hl.space.lg,
                    runSpacing: hl.space.lg,
                    children: shown
                        .where((Map<String, dynamic> s) => asString(s['group_key']) == family)
                        .map(
                          (Map<String, dynamic> s) => SizedBox(
                            width: width,
                            child: ServiceCard(
                              service: s,
                              readiness: _ready[asString(s['key'])] ?? <String, dynamic>{},
                              canSwitch: widget.session.canSwitch,
                              canChangeMode: widget.session.isOwner,
                              busy: _busyKey == asString(s['key']),
                              onStatus: (String to) => _setStatus(s, to),
                              onMode: (bool directory) => _setMode(s, directory),
                              onDetails: () {
                                setState(() => _open = asString(s['key']));
                                WidgetsBinding.instance.addPostFrameCallback((_) => _scaffold.currentState?.openEndDrawer());
                              },
                            ),
                          ),
                        )
                        .toList(),
                  );
                },
              ),
              SizedBox(height: hl.space.xl),
            ],
        ],
      ),
    );
  }
}

/// ServiceCard is one service on the switchboard.
class ServiceCard extends StatelessWidget {
  /// Creates a card.
  const ServiceCard({
    super.key,
    required this.service,
    required this.readiness,
    required this.canSwitch,
    required this.canChangeMode,
    required this.busy,
    required this.onStatus,
    required this.onMode,
    required this.onDetails,
  });

  /// service is the switchboard row.
  final Map<String, dynamic> service;

  /// readiness is its readiness list.
  final Map<String, dynamic> readiness;

  /// canSwitch may change the state (owner, ops); canChangeMode may change the mode (owner).
  final bool canSwitch;
  final bool canChangeMode;

  /// busy is true while a change is being saved.
  final bool busy;

  /// onStatus, onMode and onDetails are the card's actions.
  final ValueChanged<String> onStatus;
  final ValueChanged<bool> onMode;
  final VoidCallback onDetails;

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    final String key = asString(service['key']);
    final String status = asString(service['status']);
    final Color accent = hl.colors.tab(key, asString(service['accent_color']));
    final List<Map<String, dynamic>> failing = asMapList(readiness['checks']).where((Map<String, dynamic> c) => !asBool(c['ok'])).toList();
    final int blockers = failing.where((Map<String, dynamic> c) => asBool(c['blocks_live'])).length;
    final bool directory = asString(service['mode']) == 'directory_lead_gen';
    return Panel(
      key: Key('service-$key'),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Row(
            children: <Widget>[
              Container(
                padding: EdgeInsets.all(hl.space.sm),
                decoration: BoxDecoration(color: hl.colors.tint(accent, 0.16), borderRadius: BorderRadius.circular(hl.radius.sm)),
                child: Icon(serviceIcon(key), color: hl.colors.ink),
              ),
              SizedBox(width: hl.space.md),
              Expanded(
                child: Text(asString(service['name_en']), style: hl.type.label, maxLines: 2, overflow: TextOverflow.ellipsis),
              ),
              ModeChip(key: Key('mode-$key'), status: status),
            ],
          ),
          SizedBox(height: hl.space.md),
          SizedBox(
            width: double.infinity,
            child: SegmentedButton<String>(
              key: Key('switch-$key'),
              showSelectedIcon: false,
              segments: const <ButtonSegment<String>>[
                ButtonSegment<String>(value: 'off', label: Text('Off')),
                ButtonSegment<String>(value: 'testing', label: Text('Testing')),
                ButtonSegment<String>(value: 'live', label: Text('Live')),
              ],
              selected: <String>{status},
              onSelectionChanged: canSwitch && !busy ? (Set<String> v) => onStatus(v.first) : null,
            ),
          ),
          if (asBool(service['directory_allowed'])) ...<Widget>[
            SizedBox(height: hl.space.sm),
            Wrap(
              crossAxisAlignment: WrapCrossAlignment.center,
              children: <Widget>[
                Text('Transactional', style: hl.type.caption.copyWith(color: directory ? hl.colors.muted : hl.colors.ink)),
                Tooltip(
                  message: canChangeMode ? '' : 'Only the owner can change the mode.',
                  child: Switch(key: Key('directory-$key'), value: directory, onChanged: canChangeMode && !busy ? onMode : null),
                ),
                Text('Directory', style: hl.type.caption.copyWith(color: directory ? hl.colors.ink : hl.colors.muted)),
              ],
            ),
          ],
          SizedBox(height: hl.space.sm),
          Row(
            children: <Widget>[
              Expanded(
                child: failing.isEmpty
                    ? Pill(text: 'Ready', colour: hl.colors.success, icon: FluentIcons.checkmark_24_regular)
                    : Pill(
                        text: blockers > 0 ? '$blockers ${blockers == 1 ? 'blocker' : 'blockers'} for Live' : '${failing.length} to note',
                        colour: blockers > 0 ? hl.colors.danger : hl.colors.warning,
                        icon: blockers > 0 ? FluentIcons.prohibited_24_regular : FluentIcons.info_24_regular,
                      ),
              ),
              TextButton(key: Key('details-$key'), onPressed: onDetails, child: const Text('Details')),
            ],
          ),
        ],
      ),
    );
  }
}

/// _SignoffPanel lists the outside CA/Lawyer sign-offs; the owner ticks one only after the adviser
/// has signed it off.
class _SignoffPanel extends StatelessWidget {
  const _SignoffPanel({required this.signoffs, required this.cleared, required this.canEdit, required this.onToggle});

  final List<Map<String, dynamic>> signoffs;
  final Set<String> cleared;
  final bool canEdit;
  final void Function(String key, bool cleared) onToggle;

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    final int open = signoffs.where((Map<String, dynamic> s) => !cleared.contains(asString(s['key']))).length;
    return Panel(
      padding: EdgeInsets.zero,
      child: ExpansionTile(
        key: const Key('signoffs'),
        shape: const Border(),
        title: Text('Outside sign-offs (CA / Lawyer)', style: hl.type.label),
        subtitle: Text(open == 0 ? 'All cleared.' : '$open waiting. A transactional service waiting for one cannot go live.', style: hl.type.caption),
        children: signoffs.map((Map<String, dynamic> s) {
          final String key = asString(s['key']);
          final List<dynamic> svcs = s['services'] as List<dynamic>? ?? <dynamic>[];
          return CheckboxListTile(
            key: Key('signoff-$key'),
            value: cleared.contains(key),
            onChanged: canEdit ? (bool? v) => onToggle(key, v ?? false) : null,
            title: Text('${asString(s['text'])} (${asString(s['who'])})', style: hl.type.body),
            subtitle: Text('For: ${svcs.map((dynamic k) => words(k.toString())).join(', ')}${canEdit ? '' : ' · only the owner can mark this'}', style: hl.type.caption),
          );
        }).toList(),
      ),
    );
  }
}
