// Buttons (MILESTONE2_DESIGN section 3). Every button has five states: default, pressed (sink within
// 100 ms), disabled with a visible reason (never silent), loading (label stays, a small loader
// replaces the icon) and success.

import 'package:flutter/material.dart';

import '../motion/pressable.dart';
import '../theme/hl_theme.dart';

/// ButtonPhase is a button's working state.
enum ButtonPhase {
  /// idle is ready to press.
  idle,

  /// loading is working (the label stays, a loader replaces the icon).
  loading,

  /// success briefly shows a tick.
  success,
}

/// PrimaryPill is the main action: a full-width pill with the label and an icon at the end, e.g.
/// "Pay ₹540 · Place order →". When [disabledReason] is set the button is disabled and the reason
/// is shown under it.
class PrimaryPill extends StatelessWidget {
  /// Creates the main action button.
  const PrimaryPill({
    super.key,
    required this.label,
    required this.onPressed,
    this.icon = Icons.arrow_forward_rounded,
    this.phase = ButtonPhase.idle,
    this.disabledReason,
    this.leading,
    this.dark = false,
  });

  /// label is the action's words.
  final String label;

  /// onPressed runs on tap; null disables (give a [disabledReason] then).
  final VoidCallback? onPressed;

  /// icon sits at the end.
  final IconData icon;

  /// phase is idle, loading or success.
  final ButtonPhase phase;

  /// disabledReason explains why the button cannot be pressed now.
  final String? disabledReason;

  /// leading is an optional widget at the start (a price capsule).
  final Widget? leading;

  /// dark draws the charcoal "studio" pill (checkout, editorial pages) instead of the accent.
  final bool dark;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final bool enabled = onPressed != null && disabledReason == null && phase == ButtonPhase.idle;
    // background is the pill's fill: the action gradient, solid accent, or studio ink.
    final Color base = dark ? t.colors.ink : t.colors.accent;
    final Color text = dark ? t.colors.canvas : t.colors.onAccent;
    final bool gradient = !dark && (t.tokens.buttonStyle == 'gradient' || t.tokens.buttonStyle == 'raised');
    final double radius = t.tokens.buttonShape == 'pill' ? t.radius.pill : t.radius.md;
    final Widget body = AnimatedOpacity(
      duration: t.motion.small,
      opacity: enabled || phase != ButtonPhase.idle ? 1 : 0.45,
      child: Container(
        height: 58,
        padding: EdgeInsets.only(left: leading == null ? t.space.xl : t.space.sm, right: t.space.sm),
        decoration: BoxDecoration(
          color: gradient ? null : base,
          gradient: gradient
              ? LinearGradient(colors: <Color>[t.colors.actionStart, t.colors.actionEnd], begin: Alignment.centerLeft, end: Alignment.centerRight)
              : null,
          border: t.tokens.buttonStyle == 'outline' && !dark ? Border.all(color: t.colors.ink, width: 1.5) : null,
          borderRadius: BorderRadius.circular(radius),
          boxShadow: t.tokens.buttonStyle == 'raised' && enabled
              ? <BoxShadow>[BoxShadow(color: base.withValues(alpha: 0.35), blurRadius: 18, offset: const Offset(0, 8))]
              : const <BoxShadow>[],
        ),
        child: Row(
          children: <Widget>[
            ?leading,
            Expanded(
              child: Text(t.labelText(label),
                  textAlign: leading == null ? TextAlign.start : TextAlign.center,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: t.type.label.copyWith(color: text, fontSize: t.type.label.fontSize! * 1.08)),
            ),
            // The >>> chevrons sweep towards the end when the button becomes ready (refs DESIGN1, STYLING).
            if (phase == ButtonPhase.idle) ChevronFlow(colour: text, active: enabled),
            _EndBadge(phase: phase, icon: icon, colour: text, fill: text.withValues(alpha: 0.14)),
          ],
        ),
      ),
    );
    return Column(
      mainAxisSize: MainAxisSize.min,
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: <Widget>[
        Pressable(onTap: enabled ? onPressed : null, semanticLabel: label, child: body),
        if (disabledReason != null)
          Padding(
            padding: EdgeInsets.only(top: t.space.sm),
            child: Text(disabledReason!, textAlign: TextAlign.center, style: t.type.caption.copyWith(color: t.colors.ink2)),
          ),
      ],
    );
  }
}

/// chevronOpacity is chevron [index]'s brightness at sweep [value] (pure, so it can be tested):
/// a light runs left to right; at rest every chevron is evenly lit.
double chevronOpacity(int index, double value, {required bool running}) {
  if (!running) {
    return 0.7;
  }
  final double place = value * 1.6 - index * 0.3;
  final double glow = (1 - (place - 0.4).abs() * 2.5).clamp(0.0, 1.0);
  return 0.3 + 0.7 * glow;
}

/// ChevronFlow is a row of three chevrons (>>>) that points the way. When [active] turns on, a
/// light runs along them twice and then they rest; they never loop, so they cost no battery and
/// never suggest false urgency. In reduce motion and on low-tier phones they simply rest.
class ChevronFlow extends StatefulWidget {
  /// Creates the chevrons in [colour].
  const ChevronFlow({super.key, required this.colour, required this.active});

  /// colour is the chevrons' colour.
  final Color colour;

  /// active is true when the button can be pressed (the sweep plays when it turns on).
  final bool active;

  @override
  State<ChevronFlow> createState() => _ChevronFlowState();
}

/// _ChevronFlowState plays the sweep.
class _ChevronFlowState extends State<ChevronFlow> with SingleTickerProviderStateMixin {
  /// _sweep runs 0 → 1 for one pass of light along the chevrons.
  late final AnimationController _sweep = AnimationController(vsync: this, duration: const Duration(milliseconds: 900));

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) => _play());
  }

  @override
  void didUpdateWidget(ChevronFlow old) {
    super.didUpdateWidget(old);
    if (widget.active && !old.active) {
      _play();
    }
  }

  @override
  void dispose() {
    _sweep.dispose();
    super.dispose();
  }

  /// _play runs two sweeps when the chevrons are active and motion is allowed.
  void _play() {
    if (!mounted || !widget.active || !context.hl.liveMotion) {
      return;
    }
    _sweep.repeat(count: 2);
  }

  @override
  Widget build(BuildContext context) {
    return ExcludeSemantics(
      child: AnimatedBuilder(
        animation: _sweep,
        builder: (BuildContext c, Widget? _) => Row(mainAxisSize: MainAxisSize.min, children: <Widget>[
          for (int i = 0; i < 3; i++)
            Align(
              widthFactor: 0.55,
              child: Icon(
                Icons.chevron_right_rounded,
                size: 20,
                color: widget.colour.withValues(alpha: chevronOpacity(i, _sweep.value, running: _sweep.isAnimating)),
              ),
            ),
          const SizedBox(width: 6),
        ]),
      ),
    );
  }
}

/// _EndBadge is the round end of the pill: an icon, a loader, or a tick.
class _EndBadge extends StatelessWidget {
  /// Creates the end badge.
  const _EndBadge({required this.phase, required this.icon, required this.colour, required this.fill});

  /// phase decides what is shown.
  final ButtonPhase phase;

  /// icon is the idle icon.
  final IconData icon;

  /// colour is the icon colour.
  final Color colour;

  /// fill is the badge background.
  final Color fill;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    // child is the content for the current phase.
    final Widget child = switch (phase) {
      ButtonPhase.loading => SizedBox(
          key: const ValueKey<String>('loading'),
          width: 20,
          height: 20,
          child: CircularProgressIndicator(strokeWidth: 2.4, color: colour),
        ),
      ButtonPhase.success => Icon(Icons.check_rounded, key: const ValueKey<String>('done'), color: colour),
      ButtonPhase.idle => Icon(icon, key: const ValueKey<String>('idle'), color: colour),
    };
    return Container(
      width: 44,
      height: 44,
      decoration: BoxDecoration(color: fill, shape: BoxShape.circle),
      alignment: Alignment.center,
      child: AnimatedSwitcher(
        duration: t.motion.small,
        transitionBuilder: (Widget c, Animation<double> a) => ScaleTransition(scale: a, child: FadeTransition(opacity: a, child: c)),
        child: child,
      ),
    );
  }
}

/// SecondaryButton is an outline or text-only button for second actions.
class SecondaryButton extends StatelessWidget {
  /// Creates a secondary button.
  const SecondaryButton({super.key, required this.label, required this.onPressed, this.icon, this.danger = false, this.compact = false});

  /// label is the action's words.
  final String label;

  /// onPressed runs on tap; null disables.
  final VoidCallback? onPressed;

  /// icon is an optional leading icon.
  final IconData? icon;

  /// danger colours it for destructive actions (cancel, delete) — still plain and calm.
  final bool danger;

  /// compact makes it a small chip-sized button.
  final bool compact;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final Color colour = danger ? t.colors.danger : t.colors.ink;
    return Pressable(
      onTap: onPressed,
      semanticLabel: label,
      child: Opacity(
        opacity: onPressed == null ? 0.45 : 1,
        child: Container(
          constraints: BoxConstraints(minHeight: compact ? 40 : t.space.touch),
          padding: EdgeInsets.symmetric(horizontal: compact ? t.space.md : t.space.lg),
          decoration: BoxDecoration(
            color: t.colors.surface,
            border: Border.all(color: colour.withValues(alpha: 0.18), width: 1.2),
            borderRadius: BorderRadius.circular(t.tokens.buttonShape == 'pill' ? t.radius.pill : t.radius.sm),
          ),
          child: Row(
            mainAxisSize: MainAxisSize.min,
            mainAxisAlignment: MainAxisAlignment.center,
            children: <Widget>[
              if (icon != null) ...<Widget>[Icon(icon, size: 18, color: colour), SizedBox(width: t.space.sm)],
              Flexible(child: Text(t.labelText(label), style: t.type.label.copyWith(color: colour), overflow: TextOverflow.ellipsis)),
            ],
          ),
        ),
      ),
    );
  }
}

/// HlIconButton is a round icon button with a 48 dp touch area and a screen-reader label.
class HlIconButton extends StatelessWidget {
  /// Creates an icon button. [label] is required for screen readers.
  const HlIconButton({super.key, required this.icon, required this.label, required this.onPressed, this.badge, this.filled = true, this.dark = false});

  /// icon is the symbol.
  final IconData icon;

  /// label names the action for screen readers.
  final String label;

  /// onPressed runs on tap.
  final VoidCallback? onPressed;

  /// badge is an optional count (unread notifications).
  final int? badge;

  /// filled draws a surface circle behind the icon.
  final bool filled;

  /// dark draws it for a dark studio stage.
  final bool dark;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final Color fill = dark ? t.colors.onStudio.withValues(alpha: 0.12) : t.colors.surface;
    final Color ink = dark ? t.colors.onStudio : t.colors.ink;
    return Pressable(
      onTap: onPressed,
      semanticLabel: label,
      child: SizedBox(
        width: t.space.touch,
        height: t.space.touch,
        child: Stack(
          clipBehavior: Clip.none,
          alignment: Alignment.center,
          children: <Widget>[
            Container(
              width: 44,
              height: 44,
              decoration: BoxDecoration(
                color: filled ? fill : null,
                shape: BoxShape.circle,
                boxShadow: filled && !dark ? t.softShadow : null,
              ),
              child: Icon(icon, size: 21, color: ink),
            ),
            if (badge != null && badge! > 0)
              Positioned(
                top: 2,
                right: 2,
                child: Container(
                  padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 1),
                  decoration: BoxDecoration(color: t.colors.accent, borderRadius: BorderRadius.circular(t.radius.pill)),
                  child: Text(badge! > 99 ? '99+' : '$badge', style: t.type.caption.copyWith(color: t.colors.onAccent, fontWeight: FontWeight.w800, fontSize: 10)),
                ),
              ),
          ],
        ),
      ),
    );
  }
}
