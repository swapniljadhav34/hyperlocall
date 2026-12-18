// Fee coupon dialog: HyperLocall lowers its own fee for a store or pilot (percent or a flat amount,
// limited uses and days). Nothing is preselected except the safest limits (1 use, 30 days).

import 'package:flutter/material.dart';
import 'package:hl_kit/hl_kit.dart';

import '../api.dart';
import '../ui.dart';

/// FeeCouponDialog gives one store or pilot a fee coupon.
class FeeCouponDialog extends StatefulWidget {
  /// Creates the dialog.
  const FeeCouponDialog({super.key, required this.api, required this.holderKind, required this.holderId, required this.holderName});

  /// api is the server client.
  final AdminApi api;

  /// holderKind is "store" or "pilot"; holderId its id; holderName is shown.
  final String holderKind;
  final String holderId;
  final String holderName;

  @override
  State<FeeCouponDialog> createState() => _FeeCouponDialogState();
}

class _FeeCouponDialogState extends State<FeeCouponDialog> {
  /// _kind is percent or flat (nothing chosen at first).
  String? _kind;
  final TextEditingController _value = TextEditingController();
  final TextEditingController _uses = TextEditingController(text: '1');
  final TextEditingController _days = TextEditingController(text: '30');
  final TextEditingController _note = TextEditingController();
  bool _busy = false;

  @override
  void dispose() {
    _value.dispose();
    _uses.dispose();
    _days.dispose();
    _note.dispose();
    super.dispose();
  }

  /// _amount reads the value: percent → basis points, flat rupees → paise (no floats: whole and
  /// two-decimal parts are read separately).
  int? _amount() {
    final RegExpMatch? m = RegExp(r'^(\d{1,7})(?:\.(\d{1,2}))?$').firstMatch(_value.text.trim());
    if (m == null) {
      return null;
    }
    final int whole = int.parse(m.group(1)!);
    final int part = int.parse((m.group(2) ?? '0').padRight(2, '0'));
    return whole * 100 + part;
  }

  Future<void> _give() async {
    final int? amount = _amount();
    if (_kind == null || amount == null || amount <= 0) {
      showError(context, const ApiError(status: 0, code: 'form', message: 'Choose percent or flat and enter the value.'));
      return;
    }
    setState(() => _busy = true);
    try {
      await widget.api.post(
        '/v1/admin/fee-coupons',
        body: <String, dynamic>{
          'holder_kind': widget.holderKind,
          'holder_id': widget.holderId,
          'kind': _kind,
          'value_bp': _kind == 'percent' ? amount : 0,
          'value_paise': _kind == 'flat' ? amount : 0,
          'max_uses': int.tryParse(_uses.text.trim()) ?? 0,
          'valid_days': int.tryParse(_days.text.trim()) ?? 0,
          'note': _note.text.trim(),
        },
      );
      if (mounted) {
        Navigator.of(context).pop();
        showDone(context, 'Fee coupon given to ${widget.holderName}.');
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
    return AlertDialog(
      title: Text('Fee coupon for ${widget.holderName}'),
      content: SizedBox(
        width: 420,
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: <Widget>[
            Text('Lowers HyperLocall\'s own fee only; customers\' prices do not change.', style: hl.type.caption),
            SizedBox(height: hl.space.md),
            SegmentedButton<String>(
              emptySelectionAllowed: true,
              segments: const <ButtonSegment<String>>[
                ButtonSegment<String>(value: 'percent', label: Text('Percent off')),
                ButtonSegment<String>(value: 'flat', label: Text('Flat ₹ off')),
              ],
              selected: _kind == null ? <String>{} : <String>{_kind!},
              onSelectionChanged: (Set<String> v) => setState(() => _kind = v.isEmpty ? null : v.first),
            ),
            SizedBox(height: hl.space.md),
            TextField(
              controller: _value,
              decoration: InputDecoration(labelText: _kind == 'flat' ? 'Rupees off per order' : 'Percent off (like 12.5)', border: const OutlineInputBorder()),
            ),
            SizedBox(height: hl.space.md),
            Row(
              children: <Widget>[
                Expanded(
                  child: TextField(
                    controller: _uses,
                    decoration: const InputDecoration(labelText: 'Uses', border: OutlineInputBorder()),
                  ),
                ),
                SizedBox(width: hl.space.md),
                Expanded(
                  child: TextField(
                    controller: _days,
                    decoration: const InputDecoration(labelText: 'Valid days', border: OutlineInputBorder()),
                  ),
                ),
              ],
            ),
            SizedBox(height: hl.space.md),
            TextField(
              controller: _note,
              maxLength: 200,
              decoration: const InputDecoration(labelText: 'Note (why)', border: OutlineInputBorder()),
            ),
          ],
        ),
      ),
      actions: <Widget>[
        TextButton(onPressed: () => Navigator.of(context).pop(), child: const Text('Cancel')),
        FilledButton(onPressed: _busy ? null : _give, child: const Text('Give coupon')),
      ],
    );
  }
}
