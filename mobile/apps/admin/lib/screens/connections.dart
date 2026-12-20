// Connections switchboard: every outside service HyperLocall uses on one page (Telegram, WhatsApp,
// Zoho Payments, Razorpay, Google/Ola address search, the map file, our own OSRM, Firebase push,
// Play Integrity, UPI and the public address). Each card says whether the service is off, ready or
// waiting for keys, what is missing and where to get it, and has: the on/off (or mode) control,
// "Keys" (a form of that service's settings; secrets are write-only and a blank field keeps the
// saved one), "Test" (the server talks to the service) and, for Zoho, "Connect" (paste the Self
// Client's one-time code). Saving goes through the platform settings: owner only, sealed, audited.
// The Master Service Switchboard (business services going live) is a different page.

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:hl_kit/hl_kit.dart';

import '../api.dart';
import '../session.dart';
import '../ui.dart';

/// ConnectionsPage is the Connections switchboard.
class ConnectionsPage extends StatefulWidget {
  /// Creates the page.
  const ConnectionsPage({super.key, required this.session, required this.search});

  /// session is who is signed in.
  final Session session;

  /// search filters the cards by name.
  final ValueNotifier<String> search;

  @override
  State<ConnectionsPage> createState() => _ConnectionsPageState();
}

class _ConnectionsPageState extends State<ConnectionsPage> {
  /// _data is the server's answer.
  Map<String, dynamic> _data = <String, dynamic>{};

  /// _loading and _error describe the last load.
  bool _loading = true;
  Object? _error;

  /// _busy is the service being changed or tested.
  String? _busy;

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

  /// _load reads every connection.
  Future<void> _load() async {
    try {
      final Map<String, dynamic> out = await _api.get('/v1/admin/connections');
      if (mounted) {
        setState(() {
          _data = out;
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

  /// _save writes settings (owner only) and reloads.
  Future<bool> _save(String key, Map<String, String> values, String done) async {
    setState(() => _busy = key);
    try {
      await _api.put('/v1/admin/platform-settings', body: <String, dynamic>{'values': values});
      await _load();
      if (mounted) {
        showDone(context, done);
      }
      return true;
    } on Object catch (e) {
      if (mounted) {
        showError(context, e);
      }
      return false;
    } finally {
      if (mounted) {
        setState(() => _busy = null);
      }
    }
  }

  /// _switch asks, then changes a service's on/off or mode setting.
  Future<void> _switch(Map<String, dynamic> svc, Map<String, dynamic> setting, String to) async {
    final String name = asString(svc['name']);
    final bool ok = await confirmAction(
      context,
      title: '$name: ${_choiceWords(to)}?',
      lines: <String>[
        asString(svc['what']),
        if (asString(svc['state']) == 'needs_keys' || (svc['missing'] as List<dynamic>? ?? <dynamic>[]).isNotEmpty) 'Keys still missing: ${_missing(svc)}. The server refuses turning it on until they are saved.',
      ],
      blockers: const <String>[],
      confirmLabel: 'Change to ${_choiceWords(to)}',
    );
    if (ok) {
      await _save(asString(svc['key']), <String, String>{asString(setting['key']): to}, '$name: ${_choiceWords(to)}.');
    }
  }

  /// _test runs a service's Test.
  Future<void> _test(Map<String, dynamic> svc) async {
    final String key = asString(svc['key']);
    setState(() => _busy = key);
    try {
      final Map<String, dynamic> r = await _api.post('/v1/admin/connections/$key/test');
      await _load();
      if (mounted) {
        showDone(context, '${asString(svc['name'])}: ${asBool(r['ok']) ? 'working' : 'not working'} — ${asString(r['message'])}');
      }
    } on Object catch (e) {
      if (mounted) {
        showError(context, e);
      }
    } finally {
      if (mounted) {
        setState(() => _busy = null);
      }
    }
  }

  /// _keys opens the service's settings form.
  Future<void> _keys(Map<String, dynamic> svc) async {
    final Map<String, String>? values = await showDialog<Map<String, String>>(
      context: context,
      builder: (BuildContext c) => _KeysDialog(service: svc, canEdit: widget.session.isOwner),
    );
    if (values != null && values.isNotEmpty) {
      await _save(asString(svc['key']), values, '${asString(svc['name'])}: keys saved.');
    }
  }

  /// _connectZoho connects Zoho Payments: "Sign in with Zoho" opens Zoho's page, and Zoho sends the
  /// answer straight to the server (needs the public https address); or a Self Client code is pasted.
  Future<void> _connectZoho(Map<String, dynamic> svc) async {
    final String? code = await showDialog<String>(context: context, builder: (BuildContext c) => const _ZohoCodeDialog());
    if (code == null || code.trim().isEmpty) {
      return;
    }
    if (code == _ZohoCodeDialog.signIn) {
      await _zohoSignIn();
      return;
    }
    setState(() => _busy = 'zoho');
    try {
      final Map<String, dynamic> out = await _api.post('/v1/admin/connections/zoho/connect', body: <String, dynamic>{'code': code.trim()});
      if (mounted) {
        setState(() => _data = out);
        showDone(context, 'Zoho connected: the refresh token is saved. Press Test to check.');
      }
    } on Object catch (e) {
      if (mounted) {
        showError(context, e);
      }
    } finally {
      if (mounted) {
        setState(() => _busy = null);
      }
    }
  }

  /// _zohoSignIn asks the server for Zoho's sign-in page and opens it in a new tab.
  Future<void> _zohoSignIn() async {
    setState(() => _busy = 'zoho');
    try {
      final Map<String, dynamic> out = await _api.post('/v1/admin/connections/zoho/start', body: <String, dynamic>{});
      final bool opened = await openExternal(asString(out['url']));
      if (mounted) {
        if (opened) {
          showDone(context, 'Zoho opened in a new tab. Press Accept there, then come back and press Reload (top right).');
        } else {
          showError(context, 'The Zoho page could not be opened. Allow pop-ups for this site and try again.');
        }
      }
    } on Object catch (e) {
      if (mounted) {
        showError(context, e);
      }
    } finally {
      if (mounted) {
        setState(() => _busy = null);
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
    final List<Map<String, dynamic>> all = asMapList(_data['services']);
    final String q = widget.search.value.toLowerCase();
    final List<Map<String, dynamic>> shown = all.where((Map<String, dynamic> s) => q.isEmpty || asString(s['name']).toLowerCase().contains(q) || asString(s['key']).contains(q)).toList();
    int count(String st) => all.where((Map<String, dynamic> s) => asString(s['state']) == st).length;
    return ListView(
      padding: EdgeInsets.all(hl.space.xl),
      children: <Widget>[
        PageHeader(
          title: 'Connections switchboard',
          subtitle: '${all.length} outside services · ${count('ready')} ready · ${count('needs_keys')} waiting for keys · ${count('off')} off. '
              'Keys are saved sealed; only the owner can change them.',
          actions: <Widget>[IconButton(tooltip: 'Reload', onPressed: _load, icon: const Icon(FluentIcons.arrow_clockwise_24_regular))],
        ),
        if (!asBool(_data['encryption_ready']))
          Padding(
            padding: EdgeInsets.only(bottom: hl.space.lg),
            child: BrandCard(
              child: Row(children: <Widget>[
                Icon(FluentIcons.warning_24_filled, color: hl.colors.warning),
                SizedBox(width: hl.space.md),
                const Expanded(child: Text('Keys cannot be saved yet: set SETTINGS_ENCRYPTION_KEY in deploy/.env on the server and restart it.')),
              ]),
            ),
          ),
        if (shown.isEmpty) Text('No connection matches “${widget.search.value}”.', style: hl.type.body),
        LayoutBuilder(
          builder: (BuildContext context, BoxConstraints box) {
            final int columns = box.maxWidth >= 1100 ? 3 : (box.maxWidth >= 720 ? 2 : 1);
            final double width = (box.maxWidth - hl.space.lg * (columns - 1)) / columns;
            return Wrap(
              spacing: hl.space.lg,
              runSpacing: hl.space.lg,
              children: <Widget>[
                for (final Map<String, dynamic> s in shown)
                  SizedBox(
                    width: width,
                    child: _ConnectionCard(
                      service: s,
                      busy: _busy == asString(s['key']),
                      canEdit: widget.session.isOwner,
                      canTest: widget.session.canSwitch,
                      onSwitch: (Map<String, dynamic> setting, String to) => _switch(s, setting, to),
                      onKeys: () => _keys(s),
                      onTest: () => _test(s),
                      onConnect: () => _connectZoho(s),
                    ),
                  ),
              ],
            );
          },
        ),
      ],
    );
  }
}

/// _missing joins what a service still needs.
String _missing(Map<String, dynamic> svc) => (svc['missing'] as List<dynamic>? ?? <dynamic>[]).map((dynamic e) => e.toString()).join(', ');

/// _choiceWords names a setting value for people.
String _choiceWords(String v) => switch (v) {
      'true' => 'On',
      'false' => 'Off',
      'off' => 'Off',
      'own' => 'Own (no paid service)',
      'meta' => 'Meta (WhatsApp Cloud API)',
      'sandbox' => 'Sandbox (test money)',
      'live' => 'Live',
      'fake' => 'Fake (development)',
      'webhook' => 'Webhook',
      'polling' => 'Polling (no public address)',
      'warn' => 'Warn',
      'required' => 'Required',
      'google' => 'Google',
      'ola' => 'Ola',
      _ => words(v),
    };

/// _ConnectionCard is one service on the Connections switchboard.
class _ConnectionCard extends StatelessWidget {
  const _ConnectionCard({
    required this.service,
    required this.busy,
    required this.canEdit,
    required this.canTest,
    required this.onSwitch,
    required this.onKeys,
    required this.onTest,
    required this.onConnect,
  });

  final Map<String, dynamic> service;
  final bool busy, canEdit, canTest;
  final void Function(Map<String, dynamic> setting, String to) onSwitch;
  final VoidCallback onKeys, onTest, onConnect;

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    final String state = asString(service['state']);
    final (Color colour, String label, IconData icon) = switch (state) {
      'ready' => (hl.colors.success, 'Ready', FluentIcons.checkmark_circle_24_filled),
      'needs_keys' => (hl.colors.warning, 'Waiting for keys', FluentIcons.key_24_filled),
      _ => (hl.colors.muted, 'Off', FluentIcons.power_24_regular),
    };
    final List<Map<String, dynamic>> settings = asMapList(service['settings']);
    final String switchKey = asString(service['switch']);
    final Map<String, dynamic> sw = settings.firstWhere((Map<String, dynamic> s) => asString(s['key']) == switchKey, orElse: () => <String, dynamic>{});
    final Map<String, dynamic> last = asMap(service['last_test']);
    final Map<String, dynamic> links = asMap(service['links']);
    final String missing = _missing(service);
    return BrandCard(
      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
        Row(children: <Widget>[
          Expanded(child: Text(asString(service['name']), style: hl.type.heading)),
          Pill(text: label, colour: colour, icon: icon),
        ]),
        SizedBox(height: hl.space.xs),
        Text(asString(service['what']), style: hl.type.caption),
        if (asString(service['note']).isNotEmpty) ...<Widget>[
          SizedBox(height: hl.space.xs),
          Text(asString(service['note']), style: hl.type.caption.copyWith(color: hl.colors.ink)),
        ],
        if (missing.isNotEmpty) ...<Widget>[
          SizedBox(height: hl.space.sm),
          Text('Needs: $missing', style: hl.type.label.copyWith(color: hl.colors.warning)),
        ],
        if (sw.isNotEmpty) ...<Widget>[
          SizedBox(height: hl.space.md),
          _SwitchControl(setting: sw, enabled: canEdit && !busy, onChanged: (String to) => onSwitch(sw, to)),
        ],
        if (links.isNotEmpty) ...<Widget>[
          SizedBox(height: hl.space.md),
          for (final MapEntry<String, dynamic> l in links.entries) _LinkLine(label: words(l.key), url: asString(l.value)),
        ],
        if (last.isNotEmpty) ...<Widget>[
          SizedBox(height: hl.space.sm),
          Row(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
            Icon(asBool(last['ok']) ? FluentIcons.checkmark_24_regular : FluentIcons.dismiss_24_regular, size: 18, color: asBool(last['ok']) ? hl.colors.success : hl.colors.danger),
            SizedBox(width: hl.space.xs),
            Expanded(child: Text('Last test ${formatWhen(last['at'])}: ${asString(last['message'])}', style: hl.type.caption)),
          ]),
        ],
        SizedBox(height: hl.space.md),
        Wrap(spacing: hl.space.sm, runSpacing: hl.space.sm, children: <Widget>[
          if (settings.length > (sw.isEmpty ? 0 : 1))
            OutlinedButton.icon(onPressed: busy ? null : onKeys, icon: const Icon(FluentIcons.key_24_regular, size: 18), label: Text(canEdit ? 'Keys' : 'See keys')),
          if (asBool(service['testable']))
            OutlinedButton.icon(
              onPressed: busy || !canTest ? null : onTest,
              icon: busy ? const SizedBox(width: 16, height: 16, child: CircularProgressIndicator(strokeWidth: 2)) : const Icon(FluentIcons.plug_connected_24_regular, size: 18),
              label: const Text('Test'),
            ),
          if (asBool(service['connect']))
            OutlinedButton.icon(onPressed: busy || !canEdit ? null : onConnect, icon: const Icon(FluentIcons.link_24_regular, size: 18), label: const Text('Connect')),
        ]),
        SizedBox(height: hl.space.sm),
        ExpansionTile(
          tilePadding: EdgeInsets.zero,
          childrenPadding: EdgeInsets.only(bottom: hl.space.sm),
          title: Text('Where to get the keys', style: hl.type.label),
          children: <Widget>[Align(alignment: Alignment.centerLeft, child: SelectableText(asString(service['where']), style: hl.type.caption))],
        ),
      ]),
    );
  }
}

/// _SwitchControl is a service's on/off switch or mode choice.
class _SwitchControl extends StatelessWidget {
  const _SwitchControl({required this.setting, required this.enabled, required this.onChanged});

  final Map<String, dynamic> setting;
  final bool enabled;
  final ValueChanged<String> onChanged;

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    final String value = asString(setting['value']);
    if (asString(setting['kind']) == 'bool') {
      return Row(children: <Widget>[
        Expanded(child: Text(asString(setting['label']), style: hl.type.label)),
        Switch(value: value == 'true', onChanged: enabled ? (bool v) => onChanged(v ? 'true' : 'false') : null),
      ]);
    }
    final List<String> options = (setting['options'] as List<dynamic>? ?? <dynamic>[]).map((dynamic e) => e.toString()).toList();
    final Set<String> hidden = (setting['not_in_production'] as List<dynamic>? ?? <dynamic>[]).map((dynamic e) => e.toString()).toSet();
    return Row(children: <Widget>[
      Expanded(child: Text(asString(setting['label']), style: hl.type.label)),
      DropdownButton<String>(
        value: options.contains(value) ? value : null,
        hint: Text(_choiceWords(value)),
        onChanged: enabled ? (String? v) => v == null || v == value ? null : onChanged(v) : null,
        items: <DropdownMenuItem<String>>[
          for (final String o in options)
            DropdownMenuItem<String>(value: o, child: Text(hidden.contains(o) ? '${_choiceWords(o)} (not in production)' : _choiceWords(o))),
        ],
      ),
    ]);
  }
}

/// _LinkLine is an address to paste somewhere (a webhook), with a copy button.
class _LinkLine extends StatelessWidget {
  const _LinkLine({required this.label, required this.url});

  final String label, url;

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    return Row(children: <Widget>[
      SizedBox(width: 92, child: Text(label, style: hl.type.caption)),
      Expanded(child: SelectableText(url, style: hl.type.caption.copyWith(color: hl.colors.ink))),
      IconButton(
        tooltip: 'Copy',
        iconSize: 18,
        onPressed: () async {
          await Clipboard.setData(ClipboardData(text: url));
          if (context.mounted) {
            showDone(context, 'Copied.');
          }
        },
        icon: const Icon(FluentIcons.copy_24_regular),
      ),
    ]);
  }
}

/// _KeysDialog edits a service's settings. It returns only the changed values (a blank secret keeps
/// the saved one).
class _KeysDialog extends StatefulWidget {
  const _KeysDialog({required this.service, required this.canEdit});

  final Map<String, dynamic> service;
  final bool canEdit;

  @override
  State<_KeysDialog> createState() => _KeysDialogState();
}

class _KeysDialogState extends State<_KeysDialog> {
  /// _text holds the typed values of text, number and secret settings.
  final Map<String, TextEditingController> _text = <String, TextEditingController>{};

  /// _picked holds the chosen values of choice and bool settings.
  final Map<String, String> _picked = <String, String>{};

  /// _shown are the secrets being shown while typed.
  final Set<String> _shown = <String>{};

  List<Map<String, dynamic>> get _settings {
    final String sw = asString(widget.service['switch']);
    return asMapList(widget.service['settings']).where((Map<String, dynamic> s) => asString(s['key']) != sw).toList();
  }

  @override
  void initState() {
    super.initState();
    for (final Map<String, dynamic> s in _settings) {
      final String key = asString(s['key']);
      switch (asString(s['kind'])) {
        case 'choice' || 'bool':
          _picked[key] = asString(s['value']);
        case 'secret':
          _text[key] = TextEditingController();
        default:
          _text[key] = TextEditingController(text: asString(s['value']));
      }
    }
  }

  @override
  void dispose() {
    for (final TextEditingController c in _text.values) {
      c.dispose();
    }
    super.dispose();
  }

  /// _changes are the values that differ from what is saved.
  Map<String, String> _changes() {
    final Map<String, String> out = <String, String>{};
    for (final Map<String, dynamic> s in _settings) {
      final String key = asString(s['key']);
      final String kind = asString(s['kind']);
      final String now = kind == 'choice' || kind == 'bool' ? _picked[key] ?? '' : _text[key]!.text.trim();
      if (kind == 'secret') {
        if (now.isNotEmpty) {
          out[key] = now;
        }
      } else if (now != asString(s['value'])) {
        out[key] = now;
      }
    }
    return out;
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    return AlertDialog(
      title: Text('${asString(widget.service['name'])}: keys'),
      content: SizedBox(
        width: 560,
        child: SingleChildScrollView(
          child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, mainAxisSize: MainAxisSize.min, children: <Widget>[
            Text(asString(widget.service['where']), style: hl.type.caption),
            SizedBox(height: hl.space.lg),
            for (final Map<String, dynamic> s in _settings) ...<Widget>[_field(hl, s), SizedBox(height: hl.space.md)],
          ]),
        ),
      ),
      actions: <Widget>[
        TextButton(onPressed: () => Navigator.of(context).pop(), child: const Text('Close')),
        if (widget.canEdit) FilledButton(onPressed: () => Navigator.of(context).pop(_changes()), child: const Text('Save')),
      ],
    );
  }

  /// _field is one setting's input.
  Widget _field(HlThemeData hl, Map<String, dynamic> s) {
    final String key = asString(s['key']);
    final String kind = asString(s['kind']);
    final String help = asString(s['help']);
    final String label = asString(s['label']);
    switch (kind) {
      case 'bool':
        return SwitchListTile(
          contentPadding: EdgeInsets.zero,
          title: Text(label),
          subtitle: help.isEmpty ? null : Text(help),
          value: _picked[key] == 'true',
          onChanged: widget.canEdit ? (bool v) => setState(() => _picked[key] = v ? 'true' : 'false') : null,
        );
      case 'choice':
        final List<String> options = (s['options'] as List<dynamic>? ?? <dynamic>[]).map((dynamic e) => e.toString()).toList();
        return DropdownButtonFormField<String>(
          initialValue: options.contains(_picked[key]) ? _picked[key] : null,
          decoration: InputDecoration(labelText: label, helperText: help.isEmpty ? null : help, helperMaxLines: 4, border: const OutlineInputBorder()),
          items: <DropdownMenuItem<String>>[for (final String o in options) DropdownMenuItem<String>(value: o, child: Text(_choiceWords(o)))],
          onChanged: widget.canEdit ? (String? v) => setState(() => _picked[key] = v ?? '') : null,
        );
      case 'secret':
        final bool saved = asBool(s['saved']);
        final String hint = asString(s['hint']);
        final bool multi = key.endsWith('_json') || key.endsWith('_p8');
        return TextField(
          controller: _text[key],
          enabled: widget.canEdit,
          obscureText: !multi && !_shown.contains(key),
          maxLines: multi ? 4 : 1,
          decoration: InputDecoration(
            labelText: label,
            hintText: saved ? 'Saved${hint.isEmpty ? '' : ' ($hint)'} — leave blank to keep it' : 'Not saved yet',
            helperText: help.isEmpty ? null : help,
            helperMaxLines: 4,
            border: const OutlineInputBorder(),
            suffixIcon: multi
                ? null
                : IconButton(
                    tooltip: _shown.contains(key) ? 'Hide' : 'Show while typing',
                    onPressed: () => setState(() => _shown.contains(key) ? _shown.remove(key) : _shown.add(key)),
                    icon: Icon(_shown.contains(key) ? FluentIcons.eye_off_24_regular : FluentIcons.eye_24_regular),
                  ),
          ),
        );
      default:
        return TextField(
          controller: _text[key],
          enabled: widget.canEdit,
          keyboardType: kind == 'number' ? TextInputType.number : TextInputType.text,
          decoration: InputDecoration(
            labelText: label,
            suffixText: asString(s['unit']).isEmpty ? null : asString(s['unit']),
            helperText: help.isEmpty ? null : help,
            helperMaxLines: 4,
            border: const OutlineInputBorder(),
          ),
        );
    }
  }
}

/// _ZohoCodeDialog asks for the Zoho Self Client's one-time code.
class _ZohoCodeDialog extends StatefulWidget {
  const _ZohoCodeDialog();

  /// signIn is returned instead of a code when "Sign in with Zoho" is chosen.
  static const String signIn = '__sign_in__';

  @override
  State<_ZohoCodeDialog> createState() => _ZohoCodeDialogState();
}

class _ZohoCodeDialogState extends State<_ZohoCodeDialog> {
  final TextEditingController _code = TextEditingController();

  @override
  void dispose() {
    _code.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    return AlertDialog(
      title: const Text('Connect Zoho Payments'),
      content: SizedBox(
        width: 520,
        child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          Text(
            'Save the account ID, client ID and client secret under Keys first.\n\n'
            'Easiest: press "Sign in with Zoho". Zoho opens in a new tab; press Accept there. This needs the '
            'public https address (the Cloudflare Tunnel) and a Server-based client whose redirect URI is the '
            '"return address" shown on this card. Sandbox is used unless live is already chosen.\n\n'
            'Without the public address: in api-console.zoho.in open your Self Client → Generate Code. Scope for the sandbox: '
            'ZohoPaySandbox.payments.CREATE,ZohoPaySandbox.payments.READ,ZohoPaySandbox.refunds.CREATE,ZohoPaySandbox.refunds.READ '
            '(live: the same with ZohoPay.). Time: 10 minutes. Paste the code below at once and press Connect.',
            style: hl.type.caption,
          ),
          SizedBox(height: hl.space.lg),
          FilledButton(onPressed: () => Navigator.of(context).pop(_ZohoCodeDialog.signIn), child: const Text('Sign in with Zoho')),
          SizedBox(height: hl.space.lg),
          TextField(controller: _code, autofocus: true, decoration: const InputDecoration(labelText: 'One-time code', hintText: '1000.xxxxxxxx.xxxxxxxx', border: OutlineInputBorder())),
        ]),
      ),
      actions: <Widget>[
        TextButton(onPressed: () => Navigator.of(context).pop(), child: const Text('Cancel')),
        OutlinedButton(onPressed: () => Navigator.of(context).pop(_code.text), child: const Text('Connect with code')),
      ],
    );
  }
}
