// SOS: one slide sends an alert with the pilot's location to the HyperLocall team, then the
// emergency number is one tap away. Plain and serious: no decoration beyond a steady pulse.

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:hl_kit/hl_kit.dart';

import '../location.dart';
import '../state.dart';

/// fallbackEmergencyNumber is India's emergency number, used until the server names one.
const String fallbackEmergencyNumber = '112';

/// SosButton opens the SOS sheet; [orderId] attaches the current order when there is one.
class SosButton extends ConsumerWidget {
  /// Creates the button.
  const SosButton({super.key, this.orderId});

  /// orderId is the order the pilot is on, if any.
  final String? orderId;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final HlThemeData t = context.hl;
    return Semantics(
      button: true,
      label: tr('SOS: get help now'),
      child: Pressable(
        onTap: () => showHlSheet<void>(context, builder: (BuildContext c) => SosSheet(orderId: orderId)),
        child: Container(
          padding: EdgeInsets.symmetric(horizontal: t.space.md, vertical: t.space.sm),
          decoration: BoxDecoration(color: t.colors.danger, borderRadius: BorderRadius.circular(t.radius.pill)),
          child: Text('SOS', style: t.type.label.copyWith(color: t.colors.onColour(t.colors.danger), letterSpacing: 1.5)),
        ),
      ),
    );
  }
}

/// SosSheet sends the alert and then offers the emergency number.
class SosSheet extends ConsumerStatefulWidget {
  /// Creates the sheet.
  const SosSheet({super.key, this.orderId});

  /// orderId is the order the pilot is on, if any.
  final String? orderId;

  @override
  ConsumerState<SosSheet> createState() => _SosSheetState();
}

/// _SosSheetState remembers whether the alert went out.
class _SosSheetState extends ConsumerState<SosSheet> {
  /// _answer is the server's reply once the alert is sent.
  Map<String, dynamic>? _answer;

  /// _sending is true while the alert is being sent.
  bool _sending = false;

  /// _send raises the alert with the current location (the server falls back to the last known one).
  Future<void> _send() async {
    setState(() => _sending = true);
    try {
      final LocationFix? here = await ref.read(locationSourceProvider).current();
      final Map<String, dynamic> out = await ref.read(apiProvider).post('/v1/sos', body: <String, dynamic>{
        if (widget.orderId != null) 'order_id': widget.orderId,
        if (here != null) 'lat': here.lat,
        if (here != null) 'lng': here.lng,
      });
      if (mounted) {
        setState(() => _answer = out);
      }
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
    } finally {
      if (mounted) {
        setState(() => _sending = false);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final String number = asString(_answer?['emergency_number'], fallbackEmergencyNumber);
    return Padding(
      padding: EdgeInsets.all(t.space.xl),
      child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
        Center(child: HlLottie(catalogueKey: 'pilot.sos.active', size: 96, semanticLabel: tr('SOS'))),
        SizedBox(height: t.space.md),
        Text(_answer == null ? tr('Need help now?') : tr('Help is coming'), style: t.type.title, textAlign: TextAlign.center),
        SizedBox(height: t.space.sm),
        Text(
          _answer == null
              ? tr('This alerts the HyperLocall team at once and shares where you are.')
              : asString(_answer!['message'], tr('The HyperLocall team has your alert and location.')),
          style: t.type.body,
          textAlign: TextAlign.center,
        ),
        SizedBox(height: t.space.lg),
        if (_answer == null) SlideToConfirm(label: tr('Slide to send SOS'), danger: true, busy: _sending, onConfirmed: _send),
        SizedBox(height: t.space.sm),
        SecondaryButton(label: tr('Call {number}', {'number': number}), icon: FluentIcons.call_24_regular, danger: true, onPressed: () => openExternal('tel:$number')),
      ]),
    );
  }
}
