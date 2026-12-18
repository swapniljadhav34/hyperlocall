// Slide to confirm (Pilot: Picked up, Delivered; Partner: Hand over; Customer: confirm a booking
// extra). It prevents a wrong tap while moving. A tap-and-hold alternative is always there for
// people who cannot drag (accessibility): hold the knob for 1.2 seconds.

import 'package:flutter/material.dart';
import 'package:fluentui_system_icons/fluentui_system_icons.dart';

import '../motion/pressable.dart';
import '../theme/hl_theme.dart';
import '../i18n/strings.dart';

/// SlideToConfirm calls [onConfirmed] when the knob is dragged to the end or held.
class SlideToConfirm extends StatefulWidget {
  /// Creates the control.
  const SlideToConfirm({super.key, required this.label, required this.onConfirmed, this.enabled = true, this.busy = false, this.danger = false});

  /// label is the instruction, like "Slide to confirm pickup".
  final String label;

  /// onConfirmed runs once when confirmed.
  final Future<void> Function() onConfirmed;

  /// enabled allows the gesture.
  final bool enabled;

  /// busy shows a loader while the action runs.
  final bool busy;

  /// danger uses the danger colour (Refused, SOS cancel).
  final bool danger;

  @override
  State<SlideToConfirm> createState() => _SlideToConfirmState();
}

/// _SlideToConfirmState tracks the drag and the hold.
class _SlideToConfirmState extends State<SlideToConfirm> with SingleTickerProviderStateMixin {
  /// _drag is the knob position from 0 (start) to 1 (end).
  double _drag = 0;

  /// _hold animates the hold-to-confirm ring.
  late final AnimationController _hold = AnimationController(vsync: this, duration: const Duration(milliseconds: 1200))
    ..addStatusListener((AnimationStatus s) {
      if (s == AnimationStatus.completed) {
        _confirm();
      }
    });

  /// _done stops a second confirmation.
  bool _done = false;

  @override
  void dispose() {
    _hold.dispose();
    super.dispose();
  }

  /// _confirm runs the action once and resets after it.
  Future<void> _confirm() async {
    if (_done || !widget.enabled) {
      return;
    }
    hlHaptic(context, strong: true);
    setState(() {
      _done = true;
      _drag = 1;
    });
    try {
      await widget.onConfirmed();
    } finally {
      if (mounted) {
        setState(() {
          _done = false;
          _drag = 0;
        });
        _hold.reset();
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final Color base = widget.danger ? t.colors.danger : t.colors.ink;
    final Color onBase = t.colors.onColour(base);
    const double knob = 56;
    return Semantics(
      button: true,
      label: tr('{label}. Or double tap and hold to confirm.', {'label': widget.label}),
      child: LayoutBuilder(builder: (BuildContext context, BoxConstraints c) {
        // track is how far the knob can travel.
        final double track = c.maxWidth - knob - 8;
        return Opacity(
          opacity: widget.enabled ? 1 : 0.45,
          child: Container(
            height: knob + 8,
            decoration: BoxDecoration(color: base, borderRadius: BorderRadius.circular(t.radius.pill)),
            child: Stack(
              alignment: Alignment.centerLeft,
              children: <Widget>[
                // The filled trail behind the knob.
                AnimatedContainer(
                  duration: _done ? t.motion.small : Duration.zero,
                  width: knob + 8 + track * _drag,
                  decoration: BoxDecoration(color: t.colors.accent.withValues(alpha: 0.9), borderRadius: BorderRadius.circular(t.radius.pill)),
                ),
                Center(
                  child: Padding(
                    padding: const EdgeInsets.only(left: knob),
                    child: Opacity(
                      opacity: (1 - _drag * 1.6).clamp(0.0, 1.0),
                      child: Text(t.labelText(widget.label), style: t.type.label.copyWith(color: onBase)),
                    ),
                  ),
                ),
                AnimatedPositioned(
                  duration: _done || _drag == 0 ? t.motion.small : Duration.zero,
                  curve: t.motion.emphasised,
                  left: 4 + track * _drag,
                  child: GestureDetector(
                    onHorizontalDragUpdate: !widget.enabled || _done
                        ? null
                        : (DragUpdateDetails d) => setState(() => _drag = (_drag + d.delta.dx / track).clamp(0.0, 1.0)),
                    onHorizontalDragEnd: !widget.enabled || _done
                        ? null
                        : (_) {
                            if (_drag > 0.85) {
                              _confirm();
                            } else {
                              setState(() => _drag = 0);
                            }
                          },
                    onLongPressStart: widget.enabled ? (_) => _hold.forward() : null,
                    onLongPressEnd: (_) {
                      if (!_done) {
                        _hold.reverse();
                      }
                    },
                    child: Container(
                      width: knob,
                      height: knob,
                      decoration: BoxDecoration(color: t.colors.surface, shape: BoxShape.circle),
                      child: Stack(alignment: Alignment.center, children: <Widget>[
                        AnimatedBuilder(
                          animation: _hold,
                          builder: (_, _) => SizedBox(
                            width: knob - 8,
                            height: knob - 8,
                            child: CircularProgressIndicator(value: _hold.value, strokeWidth: 3, color: t.colors.accent, backgroundColor: Colors.transparent),
                          ),
                        ),
                        if (widget.busy || _done)
                          SizedBox(width: 22, height: 22, child: CircularProgressIndicator(strokeWidth: 2.4, color: base))
                        else
                          Icon(FluentIcons.chevron_double_right_20_regular, color: base),
                      ]),
                    ),
                  ),
                ),
              ],
            ),
          ),
        );
      }),
    );
  }
}
