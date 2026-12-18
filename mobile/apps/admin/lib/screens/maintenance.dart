// Maintenance mode: one switch, the message customers see, and when it should end. While on, new
// orders, bookings, parcels and pickups are refused with the message; orders already placed carry on.

import 'package:flutter/material.dart';
import 'package:hl_kit/hl_kit.dart';

import '../session.dart';
import '../ui.dart';

/// MaintenancePage switches maintenance mode.
class MaintenancePage extends StatefulWidget {
  /// Creates the page.
  const MaintenancePage({super.key, required this.session});

  /// session is who is signed in.
  final Session session;

  @override
  State<MaintenancePage> createState() => _MaintenancePageState();
}

class _MaintenancePageState extends State<MaintenancePage> {
  /// _enabled is the switch as saved on the server.
  bool _enabled = false;

  /// _message is the text box; _default the built-in line shown as its placeholder.
  final TextEditingController _message = TextEditingController();
  String _default = '';

  /// _until is the expected end (local time), or null for none.
  DateTime? _until;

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
    _message.dispose();
    super.dispose();
  }

  Future<void> _load() async {
    try {
      _apply(await widget.session.api.get('/v1/admin/maintenance'));
    } on Object catch (e) {
      if (mounted) {
        setState(() {
          _loading = false;
          _error = e;
        });
      }
    }
  }

  /// _apply shows a maintenance answer.
  void _apply(Map<String, dynamic> res) {
    final Map<String, dynamic> m = asMap(res['maintenance']);
    if (!mounted) {
      return;
    }
    setState(() {
      _enabled = asBool(m['enabled']);
      _message.text = asString(m['message']);
      _default = asString(m['default_message']);
      _until = DateTime.tryParse(asString(m['until']))?.toLocal();
      _loading = false;
      _error = null;
    });
  }

  /// _pickUntil chooses the expected end (date, then time).
  Future<void> _pickUntil() async {
    final DateTime now = DateTime.now();
    final DateTime? until = await pickDateTime(context, initial: _until ?? now.add(const Duration(hours: 1)), first: now, last: now.add(const Duration(days: 7)));
    if (until != null && mounted) {
      setState(() => _until = until);
    }
  }

  /// _save asks, then saves the switch with its message and end time.
  Future<void> _save(bool enabled) async {
    final String msg = _message.text.trim().isEmpty ? _default : _message.text.trim();
    final bool ok = await confirmAction(
      context,
      title: enabled ? 'Turn maintenance on?' : (_enabled ? 'Turn maintenance off?' : 'Save maintenance message?'),
      lines: enabled
          ? <String>[
              'New orders, bookings, parcels and scrap pickups are refused at once.',
              'Customers see: “$msg”${_until == null ? '' : ' (until ${formatWhen(_until!.toIso8601String())})'}',
              'Orders already placed are delivered and paid as usual.',
            ]
          : <String>['Customers can order again at once.'],
      confirmLabel: enabled ? 'Turn on' : (_enabled ? 'Turn off' : 'Save'),
    );
    if (!ok) {
      return;
    }
    setState(() => _busy = true);
    try {
      _apply(await widget.session.api.put('/v1/admin/maintenance', body: <String, dynamic>{'enabled': enabled, 'message': _message.text.trim(), 'until': _until == null ? '' : rfc3339(_until!)}));
      if (mounted) {
        showDone(context, enabled ? 'Maintenance is on.' : 'Saved.');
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
    final bool can = widget.session.canSwitch && !_busy;
    return ListView(
      padding: EdgeInsets.all(hl.space.xl),
      children: <Widget>[
        const PageHeader(title: 'Maintenance mode', subtitle: 'Pause new work while something is fixed. Nothing already placed is abandoned.'),
        Panel(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              Row(
                children: <Widget>[
                  Expanded(child: Text('Maintenance', style: hl.type.heading)),
                  Pill(
                    key: const Key('maintenance-state'),
                    text: _enabled ? 'On — new orders paused' : 'Off',
                    colour: _enabled ? hl.colors.danger : hl.colors.success,
                    icon: _enabled ? FluentIcons.pause_circle_24_regular : FluentIcons.checkmark_circle_24_regular,
                  ),
                  SizedBox(width: hl.space.md),
                  Switch(key: const Key('maintenance-switch'), value: _enabled, onChanged: can ? _save : null),
                ],
              ),
              SizedBox(height: hl.space.lg),
              TextField(
                key: const Key('maintenance-message'),
                controller: _message,
                enabled: widget.session.canSwitch,
                maxLength: 200,
                decoration: InputDecoration(labelText: 'Message customers see', hintText: _default, border: const OutlineInputBorder()),
              ),
              SizedBox(height: hl.space.sm),
              Row(
                children: <Widget>[
                  Text('Expected to end: ${_until == null ? 'not given' : formatWhen(_until!.toIso8601String())}', style: hl.type.body),
                  SizedBox(width: hl.space.sm),
                  TextButton(onPressed: widget.session.canSwitch ? _pickUntil : null, child: const Text('Choose')),
                  if (_until != null) TextButton(onPressed: widget.session.canSwitch ? () => setState(() => _until = null) : null, child: const Text('Clear')),
                ],
              ),
              Text('Maintenance never ends by itself: switch it off when done.', style: hl.type.caption),
              if (_enabled) ...<Widget>[SizedBox(height: hl.space.md), OutlinedButton(onPressed: can ? () => _save(true) : null, child: const Text('Update message'))],
              if (!widget.session.canSwitch) ...<Widget>[SizedBox(height: hl.space.md), Text('Only the owner and operations can change this.', style: hl.type.caption)],
            ],
          ),
        ),
      ],
    );
  }
}
