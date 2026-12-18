// Sentinel AI Centre (S11): the zero-AI watchdog's heartbeat, today's ₹ budget meter for the one
// manual Big-AI analysis, the incident list, and an incident's redacted bundle. The owner may run
// one AI analysis (disabled at the budget cap, with the reason) and take the three safe actions;
// nothing the AI suggests is applied by itself. Operations staff can watch but not act.

import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:hl_kit/hl_kit.dart';

import '../session.dart';
import '../tools.dart';
import '../ui.dart';
import 'ai_settings.dart';

/// severityColour colours an incident's severity.
Color severityColour(BuildContext context, String severity) {
  final HlColors c = context.hl.colors;
  return switch (severity) {
    'critical' || 'high' => c.danger,
    'warning' || 'medium' => c.warning,
    _ => c.link,
  };
}

/// blockedText explains why the analysis button is disabled.
String blockedText(String code) => switch (code) {
  'ai_off' => 'Big-AI analysis is switched off in the AI settings.',
  'no_ai_model' => 'Choose an AI provider and model in the AI settings first.',
  'ai_budget_reached' => 'Today’s budget cannot cover one more analysis. Raise it in the AI settings or try tomorrow.',
  _ => '',
};

/// SentinelPage is the AI Centre.
class SentinelPage extends StatefulWidget {
  /// Creates the page.
  const SentinelPage({super.key, required this.session, required this.search, required this.tools});

  /// session is who is signed in.
  final Session session;

  /// search filters incidents by check and summary.
  final ValueNotifier<String> search;

  /// tools say whether the heartbeat animates.
  final ConsoleTools tools;

  @override
  State<SentinelPage> createState() => _SentinelPageState();
}

class _SentinelPageState extends State<SentinelPage> {
  /// _status is the watchdog's heartbeat and counts.
  Map<String, dynamic> _status = <String, dynamic>{};

  /// _spend is the AI spend with today's budget meter.
  Map<String, dynamic> _spend = <String, dynamic>{};

  /// _incidents are the recent incidents, newest first.
  List<Map<String, dynamic>> _incidents = <Map<String, dynamic>>[];

  /// _flags are the feature switches (owner only; for the safe actions).
  List<Map<String, dynamic>> _flags = <Map<String, dynamic>>[];

  /// _openId is the incident shown on the right.
  int? _openId;

  /// _detail is that incident with its bundle and analysis.
  Map<String, dynamic>? _detail;

  /// _onlyOpen hides resolved incidents.
  bool _onlyOpen = true;

  bool _loading = true;
  bool _busy = false;
  Object? _error;

  Map<String, dynamic> get _today => asMap(_spend['today']);

  @override
  void initState() {
    super.initState();
    _load();
  }

  /// _load reads the heartbeat, spend, incidents and (owner) switches together.
  Future<void> _load() async {
    try {
      final List<Map<String, dynamic>> res = await Future.wait(<Future<Map<String, dynamic>>>[
        widget.session.api.get('/v1/admin/ai/status'),
        widget.session.api.get('/v1/admin/ai/spend'),
        widget.session.api.get('/v1/admin/ai/incidents'),
        if (widget.session.isOwner) widget.session.api.get('/v1/admin/flags'),
      ]);
      if (!mounted) {
        return;
      }
      setState(() {
        _status = res[0];
        _spend = res[1];
        _incidents = asMapList(res[2]['incidents']);
        _flags = res.length > 3 ? asMapList(res[3]['flags']) : <Map<String, dynamic>>[];
        _loading = false;
        _error = null;
      });
      if (_openId != null) {
        await _open(_openId!);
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

  /// _open shows one incident.
  Future<void> _open(int id) async {
    setState(() => _openId = id);
    try {
      final Map<String, dynamic> d = await widget.session.api.get('/v1/admin/incidents/$id');
      if (mounted && _openId == id) {
        setState(() => _detail = d);
      }
    } on Object catch (e) {
      if (mounted) {
        showError(context, e);
      }
    }
  }

  /// _run does one owner action on the open incident after [confirm], then reloads.
  Future<void> _run(String path, {Object? body, required String done}) async {
    setState(() => _busy = true);
    try {
      await widget.session.api.post('/v1/admin/incidents/$_openId/$path', body: body);
      if (mounted) {
        showDone(context, done);
      }
      await _load();
    } on Object catch (e) {
      if (mounted) {
        showError(context, e);
      }
      await _load();
    } finally {
      if (mounted) {
        setState(() => _busy = false);
      }
    }
  }

  /// _analyze confirms the cost and runs the one AI analysis.
  Future<void> _analyze() async {
    final Map<String, dynamic> t = _today;
    final int left = asInt(t['daily_budget_paise']) - asInt(t['spent_today_paise']);
    final bool ok = await confirmAction(
      context,
      title: 'Run AI analysis?',
      lines: <String>[
        'Sends this incident’s redacted bundle to ${asString(t['model'])} once. Secrets and personal data were removed before it was saved.',
        'Costs at most ${rupees(asInt(t['analysis_worst_case_paise']))} of today’s ${rupees(left < 0 ? 0 : left)} left.',
        'The AI only suggests. Nothing is changed unless you press a button.',
      ],
      confirmLabel: 'Run analysis',
    );
    if (ok) {
      await _run('analyze-ai', done: 'Analysis ready.');
    }
  }

  /// _maintenance turns maintenance mode on or off from the incident.
  Future<void> _maintenance(bool on) async {
    final bool ok = await confirmAction(
      context,
      title: on ? 'Pause new orders?' : 'Resume new orders?',
      lines: on
          ? <String>['Maintenance mode turns on: new orders, bookings, parcels and pickups are refused.', 'Orders already placed carry on.']
          : <String>['Maintenance mode turns off: customers can order again at once.'],
      confirmLabel: on ? 'Turn on' : 'Turn off',
    );
    if (ok) {
      await _run('enable-maintenance-mode', body: <String, bool>{'enabled': on}, done: on ? 'Maintenance is on.' : 'Maintenance is off.');
    }
  }

  /// _switchFlag asks which feature switch to change and changes it.
  Future<void> _switchFlag() async {
    final List<Map<String, dynamic>> flags = _flags.where((Map<String, dynamic> f) => asString(f['key']) != 'maintenance_mode').toList();
    String? key;
    final bool? enable = await showDialog<bool>(
      context: context,
      builder: (BuildContext context) => StatefulBuilder(
        builder: (BuildContext context, StateSetter setState) {
          final Map<String, dynamic>? f = flags.where((Map<String, dynamic> x) => x['key'] == key).firstOrNull;
          return AlertDialog(
            title: const Text('Change a feature switch'),
            content: SizedBox(
              width: 460,
              child: Column(
                mainAxisSize: MainAxisSize.min,
                crossAxisAlignment: CrossAxisAlignment.start,
                children: <Widget>[
                  DropdownButtonFormField<String>(
                    key: const Key('flag-key'),
                    isExpanded: true,
                    initialValue: key,
                    decoration: const InputDecoration(labelText: 'Switch', border: OutlineInputBorder()),
                    items: flags
                        .map(
                          (Map<String, dynamic> x) => DropdownMenuItem<String>(
                            value: asString(x['key']),
                            child: Text('${asString(x['key'])} (${asBool(x['enabled']) ? 'on' : 'off'})', overflow: TextOverflow.ellipsis),
                          ),
                        )
                        .toList(),
                    onChanged: (String? v) => setState(() => key = v),
                  ),
                  if (f != null && asString(f['description']).isNotEmpty) ...<Widget>[const SizedBox(height: 8), Text(asString(f['description']))],
                ],
              ),
            ),
            actions: <Widget>[
              TextButton(onPressed: () => Navigator.of(context).pop(), child: const Text('Cancel')),
              if (f != null) FilledButton(key: const Key('flag-apply'), onPressed: () => Navigator.of(context).pop(!asBool(f['enabled'])), child: Text(asBool(f['enabled']) ? 'Turn off' : 'Turn on')),
            ],
          );
        },
      ),
    );
    if (enable != null && key != null) {
      await _run('toggle-service-flag', body: <String, dynamic>{'key': key, 'enabled': enable}, done: '$key is ${enable ? 'on' : 'off'}.');
    }
  }

  /// _resolve marks the incident resolved after confirming.
  Future<void> _resolve() async {
    final bool ok = await confirmAction(context, title: 'Mark resolved?', lines: <String>['The incident closes. If the check keeps failing, Sentinel opens a new one.'], confirmLabel: 'Mark resolved');
    if (ok) {
      await _run('mark-incident-resolved', done: 'Marked resolved.');
    }
  }

  /// _settings opens the AI settings (owner).
  Future<void> _settings() async {
    final bool? saved = await showDialog<bool>(
      context: context,
      builder: (BuildContext context) => AiSettingsDialog(session: widget.session),
    );
    if (saved ?? false) {
      await _load();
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
      padding: EdgeInsets.all(hl.space.xl),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: <Widget>[
          PageHeader(
            title: 'Sentinel',
            subtitle: 'A watchdog with no AI checks the platform every 30 seconds. AI runs only when the owner asks, within a daily budget.',
            actions: <Widget>[
              IconButton(key: const Key('sentinel-refresh'), tooltip: 'Refresh', onPressed: _busy ? null : _load, icon: const Icon(FluentIcons.arrow_clockwise_24_regular)),
              if (widget.session.isOwner) OutlinedButton.icon(key: const Key('ai-settings'), onPressed: _settings, icon: const Icon(FluentIcons.options_24_regular), label: const Text('AI settings')),
            ],
          ),
          Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              Expanded(child: _watchdog(hl)),
              SizedBox(width: hl.space.md),
              Expanded(child: _meter(hl)),
            ],
          ),
          SizedBox(height: hl.space.md),
          Expanded(
            child: Row(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: <Widget>[
                SizedBox(width: 380, child: _list(hl)),
                SizedBox(width: hl.space.md),
                Expanded(child: _detailPane(hl)),
              ],
            ),
          ),
        ],
      ),
    );
  }

  /// _watchdog shows whether the watchdog is alive.
  Widget _watchdog(HlThemeData hl) {
    final bool alive = asBool(_status['alive']);
    final String seen = asString(_status['seen_at']);
    return Panel(
      key: const Key('watchdog'),
      child: Row(
        children: <Widget>[
          TickerMode(
            enabled: widget.tools.animate && alive,
            child: const HlLottie(catalogueKey: 'admin.sentinel.heartbeat', size: 56),
          ),
          SizedBox(width: hl.space.md),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: <Widget>[
                Row(
                  children: <Widget>[
                    Text('Watchdog', style: hl.type.heading),
                    SizedBox(width: hl.space.sm),
                    alive
                        ? Pill(text: 'Watching', colour: hl.colors.success, icon: FluentIcons.heart_24_filled)
                        : Pill(text: 'Not reporting', colour: hl.colors.danger, icon: FluentIcons.heart_broken_24_regular),
                  ],
                ),
                SizedBox(height: hl.space.xs),
                Text(
                  seen.isEmpty ? 'No heartbeat yet.' : 'Last seen ${formatWhen(seen)}${asString(_status['host']).isEmpty ? '' : ' on ${_status['host']}'} · ${words(asString(_status['state']))}',
                  style: hl.type.caption,
                ),
                Text('${asInt(_status['open_incidents'])} open ${asInt(_status['open_incidents']) == 1 ? 'incident' : 'incidents'}', style: hl.type.body),
              ],
            ),
          ),
        ],
      ),
    );
  }

  /// _meter is today's ₹ budget meter for the AI analysis.
  Widget _meter(HlThemeData hl) {
    final Map<String, dynamic> t = _today;
    final int budget = asInt(t['daily_budget_paise']);
    final int spent = asInt(t['spent_today_paise']);
    final double used = budget <= 0 ? 1 : (spent / budget).clamp(0, 1).toDouble();
    final String blocked = asString(t['blocked']);
    final Color colour = blocked == 'ai_budget_reached' ? hl.colors.danger : (used >= 0.8 ? hl.colors.warning : hl.colors.success);
    return Panel(
      key: const Key('budget-meter'),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Row(
            children: <Widget>[
              Expanded(child: Text('Today’s AI budget', style: hl.type.heading)),
              Text('${rupees(spent)} of ${rupees(budget)}', key: const Key('budget-text'), style: hl.type.label),
            ],
          ),
          SizedBox(height: hl.space.sm),
          Semantics(
            label: 'AI budget used today',
            value: '${(used * 100).round()} percent',
            child: ClipRRect(
              borderRadius: BorderRadius.circular(hl.radius.pill),
              child: LinearProgressIndicator(value: used, minHeight: 10, color: colour, backgroundColor: hl.colors.recess),
            ),
          ),
          SizedBox(height: hl.space.sm),
          Text(
            'One analysis costs at most ${rupees(asInt(t['analysis_worst_case_paise']))}'
            '${asString(t['model']).isEmpty ? '' : ' with ${t['model']}'} · this month ${rupees(asInt(_spend['spent_this_month_paise']))}',
            style: hl.type.caption,
          ),
          if (blocked.isNotEmpty) ...<Widget>[
            SizedBox(height: hl.space.xs),
            Text(
              blockedText(blocked),
              key: const Key('budget-blocked'),
              style: hl.type.caption.copyWith(color: colour == hl.colors.success ? hl.colors.ink2 : colour),
            ),
          ],
        ],
      ),
    );
  }

  /// _list is the incident list with the open/all filter.
  Widget _list(HlThemeData hl) {
    return Panel(
      padding: EdgeInsets.zero,
      child: ValueListenableBuilder<String>(
        valueListenable: widget.search,
        builder: (BuildContext context, String q, _) {
          final String needle = q.toLowerCase();
          final List<Map<String, dynamic>> shown = _incidents
              .where((Map<String, dynamic> i) => (!_onlyOpen || asString(i['status']) == 'open') && (needle.isEmpty || '${i['check']} ${i['summary']}'.toLowerCase().contains(needle)))
              .toList();
          return Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: <Widget>[
              Padding(
                padding: EdgeInsets.all(hl.space.md),
                child: Row(
                  children: <Widget>[
                    Expanded(child: Text('Incidents', style: hl.type.label)),
                    SegmentedButton<bool>(
                      key: const Key('incident-filter'),
                      showSelectedIcon: false,
                      segments: const <ButtonSegment<bool>>[
                        ButtonSegment<bool>(value: true, label: Text('Open')),
                        ButtonSegment<bool>(value: false, label: Text('All')),
                      ],
                      selected: <bool>{_onlyOpen},
                      onSelectionChanged: (Set<bool> v) => setState(() => _onlyOpen = v.first),
                    ),
                  ],
                ),
              ),
              Divider(height: 1, color: hl.colors.hairline),
              Expanded(
                child: shown.isEmpty
                    ? Center(child: Text(_onlyOpen ? 'Nothing open. All checks are passing.' : 'No incidents yet.', style: hl.type.caption))
                    : ListView.separated(
                        itemCount: shown.length,
                        separatorBuilder: (BuildContext context, int _) => Divider(height: 1, color: hl.colors.hairline),
                        itemBuilder: (BuildContext context, int n) => _incidentRow(hl, shown[n]),
                      ),
              ),
            ],
          );
        },
      ),
    );
  }

  /// _incidentRow is one incident in the list.
  Widget _incidentRow(HlThemeData hl, Map<String, dynamic> i) {
    final int id = asInt(i['id']);
    final String severity = asString(i['severity']);
    final bool open = asString(i['status']) == 'open';
    return Material(
      color: id == _openId ? hl.colors.tint(hl.colors.accent, 0.16) : hl.colors.surface,
      child: InkWell(
        key: Key('incident-$id'),
        onTap: () => _open(id),
        child: Padding(
          padding: EdgeInsets.all(hl.space.md),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              Row(
                children: <Widget>[
                  Pill(text: words(severity.isEmpty ? 'info' : severity), colour: severityColour(context, severity)),
                  SizedBox(width: hl.space.xs),
                  Expanded(
                    child: Text(asString(i['check']), style: hl.type.label, overflow: TextOverflow.ellipsis),
                  ),
                  if (!open) Pill(text: 'Resolved', colour: hl.colors.muted),
                  if (asBool(i['analyzed'])) ...<Widget>[SizedBox(width: hl.space.xs), Pill(text: 'AI read', colour: hl.colors.link, icon: FluentIcons.sparkle_24_regular)],
                ],
              ),
              SizedBox(height: hl.space.xs),
              Text(asString(i['summary']), style: hl.type.body, maxLines: 2, overflow: TextOverflow.ellipsis),
              Text('${formatWhen(i['opened_at'])} · failed ${asInt(i['failures'])}×', style: hl.type.caption),
            ],
          ),
        ),
      ),
    );
  }

  /// _detailPane shows the open incident.
  Widget _detailPane(HlThemeData hl) {
    final Map<String, dynamic>? d = _detail;
    if (_openId == null || d == null || asInt(d['id']) != _openId) {
      return Panel(
        child: Center(child: Text(_openId == null ? 'Choose an incident to see its evidence.' : 'Loading…', style: hl.type.caption)),
      );
    }
    final bool owner = widget.session.isOwner;
    final bool open = asString(d['status']) == 'open';
    final Map<String, dynamic> t = _today;
    final bool canRun = owner && asBool(t['can_analyze']) && !_busy;
    final bool maintenanceOn = asBool(_flags.where((Map<String, dynamic> f) => f['key'] == 'maintenance_mode').firstOrNull?['enabled']);
    final Object? bundle = d['bundle'];
    final String rootCause = asString(d['root_cause']);
    return Panel(
      key: const Key('incident-detail'),
      padding: EdgeInsets.zero,
      child: ListView(
        padding: EdgeInsets.all(hl.space.lg),
        children: <Widget>[
          Row(
            children: <Widget>[
              Pill(text: words(asString(d['severity']).isEmpty ? 'info' : asString(d['severity'])), colour: severityColour(context, asString(d['severity']))),
              SizedBox(width: hl.space.sm),
              Expanded(child: Text(asString(d['check']), style: hl.type.heading)),
              Pill(text: open ? 'Open' : 'Resolved', colour: open ? hl.colors.warning : hl.colors.success),
            ],
          ),
          SizedBox(height: hl.space.sm),
          Text(asString(d['summary']), style: hl.type.body),
          Text(
            'Opened ${formatWhen(d['opened_at'])} · last seen ${formatWhen(d['last_seen_at'])}'
            '${d['resolved_at'] == null ? '' : ' · resolved ${formatWhen(d['resolved_at'])}'} · failed ${asInt(d['failures'])}×',
            style: hl.type.caption,
          ),
          if (asString(d['evidence'])
              .isNotEmpty) ...<Widget>[SizedBox(height: hl.space.md), Text('Evidence', style: hl.type.label), SizedBox(height: hl.space.xs), MonoText(asString(d['evidence']), maxHeight: 160)],
          SizedBox(height: hl.space.md),
          Text('Redacted bundle', style: hl.type.label),
          Text('Secrets and personal data were removed before it was saved (at most 50 KB).', style: hl.type.caption),
          SizedBox(height: hl.space.xs),
          MonoText(bundle == null ? 'No bundle was saved for this incident.' : const JsonEncoder.withIndent('  ').convert(bundle), maxHeight: 280),
          SizedBox(height: hl.space.lg),
          Row(
            children: <Widget>[
              Expanded(child: Text('AI analysis', style: hl.type.heading)),
              if (owner)
                Tooltip(
                  message: blockedText(asString(t['blocked'])),
                  child: FilledButton.icon(
                    key: const Key('run-ai'),
                    onPressed: canRun ? _analyze : null,
                    icon: const Icon(FluentIcons.sparkle_24_regular),
                    label: Text(rootCause.isEmpty ? 'Run AI analysis' : 'Run again'),
                  ),
                ),
            ],
          ),
          SizedBox(height: hl.space.xs),
          Text(
            owner
                ? (asBool(t['can_analyze'])
                      ? 'At most ${rupees(asInt(t['analysis_worst_case_paise']))} of today’s ${rupees(asInt(t['daily_budget_paise']) - asInt(t['spent_today_paise']))} left.'
                      : blockedText(asString(t['blocked'])))
                : 'Only the owner can run the analysis or act on an incident.',
            key: const Key('run-ai-note'),
            style: hl.type.caption,
          ),
          if (rootCause.isNotEmpty) ...<Widget>[
            SizedBox(height: hl.space.md),
            Text('Likely cause', style: hl.type.label),
            SizedBox(height: hl.space.xs),
            Text(rootCause, key: const Key('root-cause'), style: hl.type.body),
            if (asString(d['suggested_diff']).isNotEmpty) ...<Widget>[
              SizedBox(height: hl.space.md),
              Text('Suggested change (for an engineer to review)', style: hl.type.label),
              SizedBox(height: hl.space.xs),
              MonoText(asString(d['suggested_diff'])),
            ],
            SizedBox(height: hl.space.sm),
            Text(
              'Suggested action: ${words(asString(d['safe_action']).isEmpty ? 'none' : asString(d['safe_action']))} · '
              '${asInt(d['tokens_used'])} tokens · ${formatWhen(d['analyzed_at'])}',
              style: hl.type.caption,
            ),
          ],
          if (owner) ...<Widget>[
            SizedBox(height: hl.space.lg),
            Text('Safe actions', style: hl.type.heading),
            Text('A person decides. Each action is written to the audit log.', style: hl.type.caption),
            SizedBox(height: hl.space.sm),
            Wrap(
              spacing: hl.space.sm,
              runSpacing: hl.space.sm,
              children: <Widget>[
                OutlinedButton.icon(
                  key: const Key('incident-maintenance'),
                  onPressed: _busy ? null : () => _maintenance(!maintenanceOn),
                  icon: Icon(maintenanceOn ? FluentIcons.play_circle_24_regular : FluentIcons.pause_circle_24_regular),
                  label: Text(maintenanceOn ? 'Resume new orders' : 'Pause new orders'),
                ),
                OutlinedButton.icon(
                  key: const Key('incident-flag'),
                  onPressed: _busy || _flags.isEmpty ? null : _switchFlag,
                  icon: const Icon(FluentIcons.toggle_right_24_regular),
                  label: const Text('Change a switch'),
                ),
                if (open)
                  FilledButton.tonalIcon(
                    key: const Key('incident-resolve'),
                    onPressed: _busy ? null : _resolve,
                    icon: const Icon(FluentIcons.checkmark_24_regular),
                    label: const Text('Mark resolved'),
                  ),
              ],
            ),
          ],
        ],
      ),
    );
  }
}
