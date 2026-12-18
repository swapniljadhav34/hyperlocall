// Sentinel's AI settings (owner only): whether the manual analysis is allowed, the daily ₹ budget
// and token caps (platform settings sentinel.ai_*), and which provider and model answer. The API
// key is write-only: the server keeps it sealed and only ever shows its last characters.

import 'package:flutter/material.dart';
import 'package:hl_kit/hl_kit.dart';

import '../session.dart';
import '../ui.dart';

/// AiSettingsDialog edits the AI settings; it pops true after a save.
class AiSettingsDialog extends StatefulWidget {
  /// Creates the dialog.
  const AiSettingsDialog({super.key, required this.session});

  /// session is the signed-in owner.
  final Session session;

  @override
  State<AiSettingsDialog> createState() => _AiSettingsDialogState();
}

class _AiSettingsDialogState extends State<AiSettingsDialog> {
  /// _saved is the server's AI settings object (sent back whole, with the changes).
  Map<String, dynamic> _saved = <String, dynamic>{};

  /// _options are the choices the server offers (providers, default models, efforts).
  Map<String, dynamic> _options = <String, dynamic>{};

  /// _problem is a settings problem the server reported (like a key that no longer opens).
  String _problem = '';

  String _provider = '';
  String _effort = 'default';
  bool _enabled = true;
  final TextEditingController _model = TextEditingController();
  final TextEditingController _baseUrl = TextEditingController();
  final TextEditingController _key = TextEditingController();
  final TextEditingController _budget = TextEditingController();
  final TextEditingController _maxIn = TextEditingController();
  final TextEditingController _maxOut = TextEditingController();

  /// _models are the models the provider listed after "Load models".
  List<String> _models = <String>[];

  /// _test is the last connection test's result line.
  String _test = '';

  bool _loading = true;
  bool _busy = false;
  Object? _error;

  @override
  void initState() {
    super.initState();
    _load();
  }

  @override
  void dispose() {
    for (final TextEditingController c in <TextEditingController>[_model, _baseUrl, _key, _budget, _maxIn, _maxOut]) {
      c.dispose();
    }
    super.dispose();
  }

  /// _setting reads one platform setting's value from the settings list.
  String _setting(List<Map<String, dynamic>> all, String key) => asString(all.where((Map<String, dynamic> s) => s['key'] == key).firstOrNull?['value']);

  /// _load reads the AI settings and the sentinel.ai_* platform settings.
  Future<void> _load() async {
    try {
      final Map<String, dynamic> ai = await widget.session.api.get('/v1/admin/ai/settings');
      final List<Map<String, dynamic>> platform = asMapList((await widget.session.api.get('/v1/admin/platform-settings'))['settings']);
      if (!mounted) {
        return;
      }
      setState(() {
        _saved = asMap(ai['settings']);
        _options = asMap(ai['options']);
        _problem = asString(ai['problem']);
        _provider = asString(_saved['provider']);
        _effort = asString(_saved['effort']).isEmpty ? 'default' : asString(_saved['effort']);
        _model.text = asString(_saved['model']);
        _baseUrl.text = asString(_saved['base_url']);
        _enabled = _setting(platform, 'sentinel.ai_mode') != 'off';
        final int paise = int.tryParse(_setting(platform, 'sentinel.ai_daily_budget_paise')) ?? 0;
        _budget.text = (paise / 100).toStringAsFixed(paise % 100 == 0 ? 0 : 2);
        _maxIn.text = _setting(platform, 'sentinel.ai_max_input_tokens');
        _maxOut.text = _setting(platform, 'sentinel.ai_max_output_tokens');
        _loading = false;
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

  /// _strings reads a list of strings from the options.
  List<String> _strings(String key) => (_options[key] is List) ? (_options[key] as List<dynamic>).map((dynamic e) => e.toString()).toList() : <String>[];

  /// _budgetPaise reads the rupee budget as paise (null when not a number).
  int? _budgetPaise() {
    final String t = _budget.text.trim();
    if (!RegExp(r'^\d{1,6}(\.\d{1,2})?$').hasMatch(t)) {
      return null;
    }
    final List<String> parts = t.split('.');
    final int rupees = int.parse(parts[0]);
    final int paise = parts.length > 1 ? int.parse(parts[1].padRight(2, '0')) : 0;
    return rupees * 100 + paise;
  }

  /// _loadModels asks the provider which models it has.
  Future<void> _loadModels() async {
    setState(() => _busy = true);
    try {
      final Map<String, dynamic> res = await widget.session.api.post(
        '/v1/admin/ai/models',
        body: <String, String>{'provider': _provider, 'base_url': _baseUrl.text.trim(), 'api_key': _key.text.trim()},
      );
      if (mounted) {
        setState(() {
          _models = (res['models'] is List) ? (res['models'] as List<dynamic>).map((dynamic e) => e.toString()).toList() : <String>[];
          _test = asString(res['error']).isNotEmpty ? asString(res['error']) : '${_models.length} models found.';
        });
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

  /// _discover looks for model servers (Ollama, LM Studio, OpenAI-compatible) on a host the
  /// server can reach, and fills the address and model list from the one picked.
  Future<void> _discover() async {
    final TextEditingController host = TextEditingController(text: 'localhost');
    final String? h = await showDialog<String>(
      context: context,
      builder: (BuildContext c) => AlertDialog(
        title: const Text('Find local servers'),
        content: TextField(
          controller: host,
          autofocus: true,
          decoration: const InputDecoration(labelText: 'Host the server should look on', helperText: 'For example localhost or 192.168.1.20'),
        ),
        actions: <Widget>[
          TextButton(onPressed: () => Navigator.pop(c), child: const Text('Cancel')),
          FilledButton(onPressed: () => Navigator.pop(c, host.text.trim()), child: const Text('Look')),
        ],
      ),
    );
    host.dispose();
    if (h == null || h.isEmpty || !mounted) {
      return;
    }
    setState(() => _busy = true);
    try {
      final Map<String, dynamic> res = await widget.session.api.post('/v1/admin/ai/discover', body: <String, String>{'host': h});
      final List<Map<String, dynamic>> found = (res['servers'] is List) ? (res['servers'] as List<dynamic>).map(asMap).toList() : <Map<String, dynamic>>[];
      if (!mounted) {
        return;
      }
      if (found.isEmpty) {
        setState(() => _test = 'No model server answered on $h.');
        return;
      }
      final Map<String, dynamic>? pick = await showDialog<Map<String, dynamic>>(
        context: context,
        builder: (BuildContext c) => SimpleDialog(
          title: Text('Servers on $h'),
          children: found
              .map(
                (Map<String, dynamic> f) => SimpleDialogOption(
                  onPressed: () => Navigator.pop(c, f),
                  child: Text('${words(asString(f['kind']))} at ${asString(f['base_url'])} (${(f['models'] is List) ? (f['models'] as List<dynamic>).length : 0} models)'),
                ),
              )
              .toList(),
        ),
      );
      if (pick != null && mounted) {
        setState(() {
          _provider = 'local';
          _baseUrl.text = asString(pick['base_url']);
          _models = (pick['models'] is List) ? (pick['models'] as List<dynamic>).map((dynamic e) => e.toString()).toList() : <String>[];
          _test = '${_models.length} models found.';
        });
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

  /// _testSaved sends one tiny request with the saved settings.
  Future<void> _testSaved() async {
    setState(() => _busy = true);
    try {
      final Map<String, dynamic> res = await widget.session.api.post('/v1/admin/ai/test');
      if (mounted) {
        setState(() => _test = asBool(res['ok']) ? 'Connected to ${asString(res['model'])} in ${asInt(res['latency_ms'])} ms.' : 'Did not connect: ${asString(res['error'])}');
      }
    } on Object catch (e) {
      if (mounted) {
        setState(() => _test = errorText(e));
      }
    } finally {
      if (mounted) {
        setState(() => _busy = false);
      }
    }
  }

  /// _save stores both the AI settings and the budget settings.
  Future<void> _save() async {
    final int? paise = _budgetPaise();
    if (paise == null) {
      showError(context, const ApiError(status: 0, code: 'budget', message: 'Write the daily budget in rupees, like 100 or 99.50.'));
      return;
    }
    setState(() => _busy = true);
    try {
      final String key = _key.text.trim();
      await widget.session.api.put(
        '/v1/admin/ai/settings',
        body: <String, dynamic>{..._saved, 'provider': _provider, 'model': _model.text.trim(), 'base_url': _baseUrl.text.trim(), 'effort': _effort, if (key.isNotEmpty) 'api_key': key},
      );
      await widget.session.api.put(
        '/v1/admin/platform-settings',
        body: <String, dynamic>{
          'values': <String, String>{
            'sentinel.ai_mode': _enabled ? 'manual_only' : 'off',
            'sentinel.ai_daily_budget_paise': '$paise',
            'sentinel.ai_max_input_tokens': _maxIn.text.trim(),
            'sentinel.ai_max_output_tokens': _maxOut.text.trim(),
          },
        },
      );
      if (mounted) {
        showDone(context, 'AI settings saved.');
        Navigator.of(context).pop(true);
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
    final List<String> providers = _strings('providers');
    final List<String> efforts = _strings('efforts');
    final Map<String, dynamic> defaults = asMap(_options['default_models']);
    final String hint = asString(_saved['api_key_hint']);
    return AlertDialog(
      title: const Text('AI settings'),
      content: SizedBox(
        width: 560,
        child: _loading
            ? const SizedBox(height: 120, child: Center(child: CircularProgressIndicator()))
            : _error != null
            ? Text(errorText(_error!), style: hl.type.body)
            : SingleChildScrollView(
                child: Column(
                  mainAxisSize: MainAxisSize.min,
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: <Widget>[
                    if (_problem.isNotEmpty) ...<Widget>[Text(_problem, style: hl.type.body.copyWith(color: hl.colors.danger)), SizedBox(height: hl.space.sm)],
                    SwitchListTile(
                      key: const Key('ai-enabled'),
                      contentPadding: EdgeInsets.zero,
                      value: _enabled,
                      onChanged: (bool v) => setState(() => _enabled = v),
                      title: const Text('Allow the manual AI analysis'),
                      subtitle: const Text('Off: the Run AI analysis button stays disabled. The watchdog never uses AI.'),
                    ),
                    Row(
                      children: <Widget>[
                        Expanded(
                          child: TextField(
                            key: const Key('ai-budget'),
                            controller: _budget,
                            decoration: const InputDecoration(labelText: 'Daily budget (₹)', prefixText: '₹ ', border: OutlineInputBorder()),
                          ),
                        ),
                        SizedBox(width: hl.space.sm),
                        Expanded(
                          child: TextField(
                            key: const Key('ai-max-in'),
                            controller: _maxIn,
                            decoration: const InputDecoration(labelText: 'Max tokens in', border: OutlineInputBorder()),
                          ),
                        ),
                        SizedBox(width: hl.space.sm),
                        Expanded(
                          child: TextField(
                            key: const Key('ai-max-out'),
                            controller: _maxOut,
                            decoration: const InputDecoration(labelText: 'Max tokens out', border: OutlineInputBorder()),
                          ),
                        ),
                      ],
                    ),
                    SizedBox(height: hl.space.md),
                    DropdownButtonFormField<String>(
                      key: const Key('ai-provider'),
                      initialValue: providers.contains(_provider) ? _provider : null,
                      decoration: const InputDecoration(labelText: 'Provider', border: OutlineInputBorder()),
                      items: providers.map((String p) => DropdownMenuItem<String>(value: p, child: Text(words(p)))).toList(),
                      onChanged: (String? v) => setState(() {
                        _provider = v ?? '';
                        _models = <String>[];
                        if (_model.text.trim().isEmpty) {
                          _model.text = asString(defaults[_provider]);
                        }
                      }),
                    ),
                    SizedBox(height: hl.space.sm),
                    Row(
                      children: <Widget>[
                        Expanded(
                          child: _models.isEmpty
                              ? TextField(
                                  key: const Key('ai-model'),
                                  controller: _model,
                                  decoration: const InputDecoration(labelText: 'Model', border: OutlineInputBorder()),
                                )
                              : DropdownButtonFormField<String>(
                                  key: const Key('ai-model-list'),
                                  isExpanded: true,
                                  initialValue: _models.contains(_model.text) ? _model.text : null,
                                  decoration: const InputDecoration(labelText: 'Model', border: OutlineInputBorder()),
                                  items: _models
                                      .map(
                                        (String m) => DropdownMenuItem<String>(
                                          value: m,
                                          child: Text(m, overflow: TextOverflow.ellipsis),
                                        ),
                                      )
                                      .toList(),
                                  onChanged: (String? v) => setState(() => _model.text = v ?? ''),
                                ),
                        ),
                        SizedBox(width: hl.space.sm),
                        OutlinedButton(onPressed: _busy || _provider.isEmpty ? null : _loadModels, child: const Text('Load models')),
                      ],
                    ),
                    SizedBox(height: hl.space.sm),
                    Row(
                      children: <Widget>[
                        Expanded(
                          child: TextField(
                            key: const Key('ai-base-url'),
                            controller: _baseUrl,
                            decoration: const InputDecoration(labelText: 'Address (only for a local or custom server)', border: OutlineInputBorder()),
                          ),
                        ),
                        SizedBox(width: hl.space.sm),
                        OutlinedButton(onPressed: _busy ? null : _discover, child: const Text('Find local servers')),
                      ],
                    ),
                    SizedBox(height: hl.space.sm),
                    TextField(
                      key: const Key('ai-key'),
                      controller: _key,
                      obscureText: true,
                      autocorrect: false,
                      enableSuggestions: false,
                      decoration: InputDecoration(
                        labelText: 'API key',
                        helperText: hint.isEmpty ? 'Kept sealed on the server; never shown again.' : 'Saved key ends $hint. Leave empty to keep it.',
                        border: const OutlineInputBorder(),
                      ),
                    ),
                    SizedBox(height: hl.space.sm),
                    DropdownButtonFormField<String>(
                      key: const Key('ai-effort'),
                      initialValue: efforts.contains(_effort) ? _effort : null,
                      decoration: const InputDecoration(labelText: 'Thinking effort', border: OutlineInputBorder()),
                      items: efforts.map((String e) => DropdownMenuItem<String>(value: e, child: Text(words(e)))).toList(),
                      onChanged: (String? v) => setState(() => _effort = v ?? 'default'),
                    ),
                    SizedBox(height: hl.space.sm),
                    Row(
                      children: <Widget>[
                        TextButton(onPressed: _busy ? null : _testSaved, child: const Text('Test saved settings')),
                        Expanded(
                          child: Text(_test, key: const Key('ai-test-result'), style: hl.type.caption),
                        ),
                      ],
                    ),
                  ],
                ),
              ),
      ),
      actions: <Widget>[
        TextButton(onPressed: () => Navigator.of(context).pop(false), child: const Text('Cancel')),
        FilledButton(key: const Key('ai-save'), onPressed: _busy || _loading || _error != null ? null : _save, child: const Text('Save')),
      ],
    );
  }
}
