// ADD → "✓ Added" → − n + (ref 1.mp4 / GourmetGrove). The pill morphs in width; at the server's
// per-order limit "+" is disabled and a calm note says why (never silent).

import 'dart:async';

import 'package:flutter/material.dart';
import 'package:fluentui_system_icons/fluentui_system_icons.dart';

import '../motion/pressable.dart';
import '../theme/hl_theme.dart';
import '../i18n/strings.dart';

/// AddStepper shows ADD when [qty] is 0, otherwise a stepper.
class AddStepper extends StatefulWidget {
  /// Creates the control. [maxQty] is the server's per-order limit.
  const AddStepper({
    super.key,
    required this.qty,
    required this.onChanged,
    required this.maxQty,
    this.productName = '',
    this.compact = false,
    this.dark = false,
  });

  /// qty is how many are in the basket.
  final int qty;

  /// onChanged receives the new quantity.
  final ValueChanged<int> onChanged;

  /// maxQty is the most one order may hold.
  final int maxQty;

  /// productName is read by screen readers ("Add Atta 5 kg").
  final String productName;

  /// compact is the small card version.
  final bool compact;

  /// dark draws it for a dark studio card.
  final bool dark;

  @override
  State<AddStepper> createState() => _AddStepperState();
}

/// _AddStepperState shows the short "✓ Added" moment after the first add.
class _AddStepperState extends State<AddStepper> {
  /// _justAdded is true for a moment after ADD was pressed.
  bool _justAdded = false;

  /// _timer ends the "Added" moment.
  Timer? _timer;

  @override
  void dispose() {
    _timer?.cancel();
    super.dispose();
  }

  /// _add puts the first one in the basket and shows "Added" briefly.
  void _add() {
    widget.onChanged(1);
    setState(() => _justAdded = true);
    _timer?.cancel();
    _timer = Timer(const Duration(milliseconds: 650), () {
      if (mounted) {
        setState(() => _justAdded = false);
      }
    });
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final double height = widget.compact ? 36 : 44;
    final Color fill = widget.dark ? t.colors.ink : t.colors.ink;
    final Color text = widget.dark ? t.colors.surface : t.colors.canvas;
    final bool atLimit = widget.qty >= widget.maxQty;
    // child is the ADD label, the Added tick, or the stepper.
    Widget child;
    if (widget.qty == 0) {
      child = Pressable(
        key: const ValueKey<String>('add'),
        onTap: _add,
        semanticLabel: tr('Add {product_name}', {'product_name': widget.productName}),
        child: Container(
          height: height,
          padding: EdgeInsets.symmetric(horizontal: t.space.lg),
          alignment: Alignment.center,
          decoration: BoxDecoration(color: fill, borderRadius: BorderRadius.circular(t.radius.pill)),
          child: Row(mainAxisSize: MainAxisSize.min, children: <Widget>[
            Icon(FluentIcons.add_24_regular, size: 18, color: text),
            SizedBox(width: t.space.xs),
            Text(t.labelText(tr('Add')), style: t.type.label.copyWith(color: text)),
          ]),
        ),
      );
    } else if (_justAdded) {
      child = Container(
        key: const ValueKey<String>('added'),
        height: height,
        padding: EdgeInsets.symmetric(horizontal: t.space.md),
        alignment: Alignment.center,
        decoration: BoxDecoration(color: t.colors.success, borderRadius: BorderRadius.circular(t.radius.pill)),
        child: Semantics(
          liveRegion: true,
          child: Row(mainAxisSize: MainAxisSize.min, children: <Widget>[
            Icon(FluentIcons.checkmark_24_regular, size: 18, color: t.colors.onColour(t.colors.success)),
            SizedBox(width: t.space.xs),
            Text(tr('Added'), style: t.type.label.copyWith(color: t.colors.onColour(t.colors.success))),
          ]),
        ),
      );
    } else {
      child = Container(
        key: const ValueKey<String>('stepper'),
        height: height,
        decoration: BoxDecoration(color: fill, borderRadius: BorderRadius.circular(t.radius.pill)),
        child: Row(mainAxisSize: MainAxisSize.min, children: <Widget>[
          _StepButton(icon: FluentIcons.subtract_24_regular, label: tr('One less {product_name}', {'product_name': widget.productName}), colour: text, onTap: () => widget.onChanged(widget.qty - 1)),
          AnimatedSwitcher(
            duration: t.motion.small,
            transitionBuilder: (Widget c, Animation<double> a) =>
                SlideTransition(position: Tween<Offset>(begin: const Offset(0, 0.4), end: Offset.zero).animate(a), child: FadeTransition(opacity: a, child: c)),
            child: SizedBox(
              key: ValueKey<int>(widget.qty),
              width: 22,
              child: Text('${widget.qty}', textAlign: TextAlign.center, style: t.type.label.copyWith(color: text)),
            ),
          ),
          _StepButton(
            icon: FluentIcons.add_24_regular,
            label: tr('One more {product_name}', {'product_name': widget.productName}),
            colour: text.withValues(alpha: atLimit ? 0.35 : 1),
            onTap: atLimit ? null : () => widget.onChanged(widget.qty + 1),
          ),
        ]),
      );
    }
    return Column(
      mainAxisSize: MainAxisSize.min,
      crossAxisAlignment: CrossAxisAlignment.end,
      children: <Widget>[
        AnimatedSize(
          duration: t.motion.small,
          curve: t.motion.emphasised,
          child: AnimatedSwitcher(duration: t.motion.small, child: child),
        ),
        if (atLimit && widget.qty > 0)
          Padding(
            padding: EdgeInsets.only(top: t.space.xs),
            child: Text(tr('Limit {max_qty} per order', {'max_qty': widget.maxQty}), style: t.type.caption),
          ),
      ],
    );
  }
}

/// _StepButton is the − or + inside the stepper.
class _StepButton extends StatelessWidget {
  /// Creates a step button.
  const _StepButton({required this.icon, required this.label, required this.colour, required this.onTap});

  /// icon is − or +.
  final IconData icon;

  /// label is for screen readers.
  final String label;

  /// colour is the icon colour.
  final Color colour;

  /// onTap changes the quantity; null when not allowed.
  final VoidCallback? onTap;

  @override
  Widget build(BuildContext context) {
    return Pressable(
      onTap: onTap,
      semanticLabel: label,
      child: SizedBox(width: 40, height: 44, child: Icon(icon, size: 18, color: colour)),
    );
  }
}
