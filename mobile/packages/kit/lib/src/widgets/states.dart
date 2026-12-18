// Loading, empty, error and progress states (MASTER_PROMPT 6.3 "speed feel"): a skeleton in the
// exact shape of the content with a soft shimmer, a thin progress streak, calm empty/error states
// with one sentence and one button, the undo bar after "Place order", the step line, and sheets.

import 'dart:async';

import 'package:flutter/material.dart';
import 'package:fluentui_system_icons/fluentui_system_icons.dart';

import '../motion/pressable.dart';
import '../theme/hl_theme.dart';
import 'buttons.dart';
import 'hl_lottie.dart';
import '../mascot/mascot_view.dart';
import '../mascot/poses.dart';
import '../i18n/strings.dart';

/// Shimmer runs one soft light sweep across its skeleton children (the theme's loader style).
class Shimmer extends StatefulWidget {
  /// Creates a shimmer.
  const Shimmer({super.key, required this.child});

  /// child is the skeleton.
  final Widget child;

  @override
  State<Shimmer> createState() => _ShimmerState();
}

/// _ShimmerState runs the sweep.
class _ShimmerState extends State<Shimmer> with SingleTickerProviderStateMixin {
  /// _sweep moves the light from left to right.
  late final AnimationController _sweep = AnimationController(vsync: this, duration: const Duration(milliseconds: 1300))..repeat();

  @override
  void dispose() {
    _sweep.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    if (t.motion.reduced || t.tokens.loader == 'pulse') {
      return FadeTransition(opacity: Tween<double>(begin: 0.55, end: 1).animate(CurvedAnimation(parent: _sweep, curve: Curves.easeInOut)), child: widget.child);
    }
    return AnimatedBuilder(
      animation: _sweep,
      child: widget.child,
      builder: (BuildContext context, Widget? child) => ShaderMask(
        blendMode: BlendMode.srcATop,
        shaderCallback: (Rect r) => LinearGradient(
          begin: Alignment(-1.5 + 3 * _sweep.value, -0.2),
          end: Alignment(-0.5 + 3 * _sweep.value, 0.2),
          colors: <Color>[t.colors.recess, t.colors.surface, t.colors.recess],
        ).createShader(r),
        child: child,
      ),
    );
  }
}

/// SkeletonBox is a grey block in a skeleton.
class SkeletonBox extends StatelessWidget {
  /// Creates a block.
  const SkeletonBox({super.key, this.width, required this.height, this.radius});

  /// width (null = fill).
  final double? width;

  /// height of the block.
  final double height;

  /// radius of the corners.
  final double? radius;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return Container(
      width: width,
      height: height,
      decoration: BoxDecoration(color: t.colors.recess, borderRadius: BorderRadius.circular(radius ?? t.radius.sm)),
    );
  }
}

/// DelayedSkeleton shows its skeleton only if loading takes longer than 250 ms, so fast answers
/// never flash a skeleton (MASTER_PROMPT 6.3: no artificial delay).
class DelayedSkeleton extends StatefulWidget {
  /// Creates the wrapper.
  const DelayedSkeleton({super.key, required this.skeleton});

  /// skeleton is the content-shaped placeholder.
  final Widget skeleton;

  @override
  State<DelayedSkeleton> createState() => _DelayedSkeletonState();
}

/// _DelayedSkeletonState waits 250 ms before showing.
class _DelayedSkeletonState extends State<DelayedSkeleton> {
  /// _show turns true after the wait.
  bool _show = false;

  /// _timer is the wait.
  late final Timer _timer = Timer(const Duration(milliseconds: 250), () {
    if (mounted) {
      setState(() => _show = true);
    }
  });

  @override
  void initState() {
    super.initState();
    _timer;
  }

  @override
  void dispose() {
    _timer.cancel();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return AnimatedOpacity(
      opacity: _show ? 1 : 0,
      duration: context.hl.motion.small,
      // Inside a scrolling list the height is open, so the skeleton takes its own height there;
      // on a page of fixed height it fills the space under the streak.
      child: LayoutBuilder(
        builder: (BuildContext context, BoxConstraints c) => c.hasBoundedHeight
            ? Column(children: <Widget>[const ProgressStreak(), Expanded(child: Shimmer(child: widget.skeleton))])
            : Column(mainAxisSize: MainAxisSize.min, children: <Widget>[const ProgressStreak(), Shimmer(child: widget.skeleton)]),
      ),
    );
  }
}

/// ProgressStreak is the thin streak at the top while a screen loads.
class ProgressStreak extends StatelessWidget {
  /// Creates the streak.
  const ProgressStreak({super.key});

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return SizedBox(height: 2.5, child: LinearProgressIndicator(backgroundColor: Colors.transparent, color: t.colors.accent));
  }
}

/// ListSkeleton is a skeleton of a list of cards (rows of picture + two lines).
class ListSkeleton extends StatelessWidget {
  /// Creates the skeleton with [rows] rows.
  const ListSkeleton({super.key, this.rows = 6});

  /// rows is how many rows.
  final int rows;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return ListView.builder(
      // shrinkWrap lets the skeleton sit inside another scroll view (pages show it in place of content).
      shrinkWrap: true,
      physics: const NeverScrollableScrollPhysics(),
      padding: EdgeInsets.all(t.space.lg),
      itemCount: rows,
      itemBuilder: (_, _) => Padding(
        padding: EdgeInsets.only(bottom: t.space.lg),
        child: Row(children: <Widget>[
          SkeletonBox(width: 72, height: 72, radius: t.radius.md),
          SizedBox(width: t.space.md),
          Expanded(
            child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
              const SkeletonBox(height: 14),
              SizedBox(height: t.space.sm),
              const SkeletonBox(width: 120, height: 12),
            ]),
          ),
        ]),
      ),
    );
  }
}

/// GridSkeleton is a skeleton of a two-column product grid.
class GridSkeleton extends StatelessWidget {
  /// Creates the skeleton.
  const GridSkeleton({super.key});

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return GridView.count(
      // shrinkWrap lets the skeleton sit inside another scroll view.
      shrinkWrap: true,
      physics: const NeverScrollableScrollPhysics(),
      padding: EdgeInsets.all(t.space.lg),
      crossAxisCount: 2,
      mainAxisSpacing: t.space.md,
      crossAxisSpacing: t.space.md,
      childAspectRatio: 0.68,
      children: List<Widget>.generate(6, (_) => SkeletonBox(height: 220, radius: t.radius.lg)),
    );
  }
}

/// StateMessage is the calm empty or error state: an animation, one sentence and one button.
class StateMessage extends StatelessWidget {
  /// Creates a message. [lottieKey] is a catalogue key like "all.error".
  const StateMessage({super.key, required this.lottieKey, required this.title, this.body, this.action, this.onAction});

  /// lottieKey is the animation to show.
  final String lottieKey;

  /// title is the one sentence.
  final String title;

  /// body is an optional quieter line.
  final String? body;

  /// action is the button's words.
  final String? action;

  /// onAction runs the button.
  final VoidCallback? onAction;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return Center(
      child: Padding(
        padding: EdgeInsets.all(t.space.xl),
        child: Column(mainAxisSize: MainAxisSize.min, children: <Widget>[
          HlLottie(catalogueKey: lottieKey, size: 160),
          SizedBox(height: t.space.lg),
          Text(title, textAlign: TextAlign.center, style: t.type.heading),
          if (body != null) ...<Widget>[SizedBox(height: t.space.xs), Text(body!, textAlign: TextAlign.center, style: t.type.body.copyWith(color: t.colors.ink2))],
          if (action != null) ...<Widget>[
            SizedBox(height: t.space.lg),
            SecondaryButton(label: action!, onPressed: onAction),
          ],
        ]),
      ),
    );
  }
}

/// UndoBar fills for [seconds] with a Cancel button; when it ends [onDone] runs (the order is sent
/// then — never before). Cancel calls [onCancel]. It is real and useful: it prevents mistakes.
class UndoBar extends StatefulWidget {
  /// Creates the bar.
  const UndoBar({super.key, required this.seconds, required this.label, required this.onDone, required this.onCancel});

  /// seconds is the undo window (admin setting, 0–8).
  final int seconds;

  /// label is like "Placing your order…".
  final String label;

  /// onDone runs when the window ends.
  final VoidCallback onDone;

  /// onCancel runs when the person cancels.
  final VoidCallback onCancel;

  @override
  State<UndoBar> createState() => _UndoBarState();
}

/// _UndoBarState runs the fill.
class _UndoBarState extends State<UndoBar> with SingleTickerProviderStateMixin {
  /// _fill runs from 0 to 1 over the window.
  late final AnimationController _fill = AnimationController(vsync: this, duration: Duration(seconds: widget.seconds.clamp(0, 8)))
    ..addStatusListener((AnimationStatus s) {
      if (s == AnimationStatus.completed) {
        widget.onDone();
      }
    });

  @override
  void initState() {
    super.initState();
    if (widget.seconds <= 0) {
      WidgetsBinding.instance.addPostFrameCallback((_) => widget.onDone());
    } else {
      _fill.forward();
    }
  }

  @override
  void dispose() {
    _fill.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return Container(
      height: 60,
      decoration: BoxDecoration(color: t.colors.ink, borderRadius: BorderRadius.circular(t.radius.pill)),
      clipBehavior: Clip.antiAlias,
      child: Stack(children: <Widget>[
        AnimatedBuilder(
          animation: _fill,
          builder: (BuildContext context, _) => FractionallySizedBox(
            widthFactor: _fill.value,
            child: Container(color: t.colors.accent.withValues(alpha: 0.35)),
          ),
        ),
        Padding(
          padding: EdgeInsets.only(left: t.space.xl, right: 6),
          child: Row(children: <Widget>[
            Expanded(child: Semantics(liveRegion: true, child: Text(widget.label, style: t.type.label.copyWith(color: t.colors.canvas)))),
            Pressable(
              onTap: () {
                _fill.stop();
                widget.onCancel();
              },
              semanticLabel: tr('Cancel placing the order'),
              child: Container(
                height: 48,
                padding: EdgeInsets.symmetric(horizontal: t.space.xl),
                alignment: Alignment.center,
                decoration: BoxDecoration(color: t.colors.canvas, borderRadius: BorderRadius.circular(t.radius.pill)),
                child: Text(tr('Cancel'), style: t.type.label),
              ),
            ),
          ]),
        ),
      ]),
    );
  }
}

/// StepPhase is one step's state on a step line.
enum StepPhase {
  /// done steps are filled.
  done,

  /// current pulses.
  current,

  /// future steps are outlined.
  future,
}

/// StepItem is one step of a timeline.
class StepItem {
  /// Creates a step.
  const StepItem({required this.title, required this.state, this.time, this.detail});

  /// title is the step's name.
  final String title;

  /// state is done, current or future.
  final StepPhase state;

  /// time is when it happened, as text.
  final String? time;

  /// detail is an optional line.
  final String? detail;
}

/// StepLine is the vertical timeline (tracking, returns, KYC): done steps filled, the current step
/// pulsing, future steps outlined.
class StepLine extends StatelessWidget {
  /// Creates the timeline.
  const StepLine({super.key, required this.steps, this.onDark = false});

  /// steps are in order.
  final List<StepItem> steps;

  /// onDark draws the words for a dark stage (tracking): paper white instead of ink.
  final bool onDark;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final Color strong = onDark ? t.colors.ink : t.colors.ink;
    final Color soft = onDark ? t.colors.ink.withValues(alpha: 0.6) : t.colors.muted;
    return Column(children: <Widget>[
      for (int i = 0; i < steps.length; i++)
        IntrinsicHeight(
          child: Row(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
            SizedBox(
              width: 28,
              child: Column(children: <Widget>[
                _Dot(state: steps[i].state),
                if (i < steps.length - 1)
                  Expanded(
                    child: Container(
                      width: 2,
                      margin: const EdgeInsets.symmetric(vertical: 2),
                      color: steps[i].state == StepPhase.done ? t.colors.success : t.colors.hairline,
                    ),
                  ),
              ]),
            ),
            SizedBox(width: t.space.sm),
            Expanded(
              child: Padding(
                padding: EdgeInsets.only(bottom: t.space.lg),
                child: Row(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                  Expanded(
                    child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                      Text(steps[i].title,
                          style: t.type.label.copyWith(color: steps[i].state == StepPhase.future ? soft : strong)),
                      if (steps[i].detail != null) Text(steps[i].detail!, style: t.type.caption.copyWith(color: onDark ? soft : null)),
                    ]),
                  ),
                  if (steps[i].time != null) Text(steps[i].time!, style: t.type.caption.copyWith(color: onDark ? soft : null)),
                ]),
              ),
            ),
          ]),
        ),
    ]);
  }
}

/// _Dot is a step's marker.
class _Dot extends StatefulWidget {
  /// Creates a marker.
  const _Dot({required this.state});

  /// state decides the look.
  final StepPhase state;

  @override
  State<_Dot> createState() => _DotState();
}

/// _DotState pulses the current step.
class _DotState extends State<_Dot> with SingleTickerProviderStateMixin {
  /// _pulse breathes for the current step only.
  late final AnimationController _pulse = AnimationController(vsync: this, duration: const Duration(milliseconds: 1100));

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (widget.state == StepPhase.current && !context.hl.motion.reduced) {
      _pulse.repeat(reverse: true);
    } else {
      _pulse.stop();
    }
  }

  @override
  void dispose() {
    _pulse.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final Color c = widget.state == StepPhase.future ? t.colors.hairline : (widget.state == StepPhase.done ? t.colors.success : t.colors.accent);
    return AnimatedBuilder(
      animation: _pulse,
      builder: (BuildContext context, _) => Container(
        width: 22,
        height: 22,
        decoration: BoxDecoration(
          shape: BoxShape.circle,
          color: widget.state == StepPhase.future ? t.colors.surface : c,
          border: Border.all(color: c, width: 2),
          boxShadow: widget.state == StepPhase.current
              ? <BoxShadow>[BoxShadow(color: c.withValues(alpha: 0.45 * (1 - _pulse.value)), blurRadius: 2, spreadRadius: 8 * _pulse.value)]
              : null,
        ),
        child: widget.state == StepPhase.done ? Icon(FluentIcons.checkmark_24_regular, size: 14, color: t.colors.onColour(c)) : null,
      ),
    );
  }
}

/// showHlSheet opens a bottom sheet with a drag handle; Android back closes it.
Future<T?> showHlSheet<T>(BuildContext context, {required WidgetBuilder builder, bool dark = false}) {
  final HlThemeData t = context.hl;
  return showModalBottomSheet<T>(
    context: context,
    // The sheet opens above everything, so the floating dock never covers its buttons.
    useRootNavigator: true,
    isScrollControlled: true,
    useSafeArea: true,
    backgroundColor: dark ? t.colors.surface : t.colors.raised,
    shape: RoundedRectangleBorder(borderRadius: BorderRadius.vertical(top: Radius.circular(t.radius.xl))),
    builder: (BuildContext c) => HlTheme(
      data: t,
      child: Padding(
        padding: EdgeInsets.only(bottom: MediaQuery.viewInsetsOf(c).bottom),
        child: Column(mainAxisSize: MainAxisSize.min, children: <Widget>[
          Container(
            margin: EdgeInsets.only(top: t.space.sm, bottom: t.space.xs),
            width: 44,
            height: 5,
            decoration: BoxDecoration(color: (dark ? t.colors.ink : t.colors.ink).withValues(alpha: 0.2), borderRadius: BorderRadius.circular(t.radius.pill)),
          ),
          // Builder hands the sheet a context below HlTheme, so c.hl works even
          // when the root navigator sits above the app's theme (e.g. previews).
          Flexible(child: Builder(builder: builder)),
        ]),
      ),
    ),
  );
}

/// showHlToast shows a short message at the bottom (errors, confirmations).
void showHlToast(BuildContext context, String message, {bool error = false}) {
  final HlThemeData t = context.hl;
  ScaffoldMessenger.maybeOf(context)
    ?..hideCurrentSnackBar()
    ..showSnackBar(SnackBar(
      behavior: SnackBarBehavior.floating,
      backgroundColor: error ? t.colors.danger : t.colors.ink,
      shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(t.radius.md)),
      margin: EdgeInsets.fromLTRB(t.space.lg, 0, t.space.lg, t.space.dockHeight + t.space.xl),
      content: Text(message, style: t.type.label.copyWith(color: t.colors.onColour(error ? t.colors.danger : t.colors.ink))),
    ));
}

/// MascotLoading is what a page shows while it loads: the mascot riding in on its scooter, bobbing
/// on the spot, with three dots that pulse in turn. On low-end phones and with reduced motion it
/// stands still.
class MascotLoading extends StatefulWidget {
  /// Creates the loader.
  const MascotLoading({super.key, this.size = 120});

  /// size is the mascot's box.
  final double size;

  @override
  State<MascotLoading> createState() => _MascotLoadingState();
}

class _MascotLoadingState extends State<MascotLoading> with SingleTickerProviderStateMixin {
  late final AnimationController _dots = AnimationController(vsync: this, duration: const Duration(milliseconds: 1100));

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (context.hl.liveMotion && !_dots.isAnimating) {
      _dots.repeat();
    }
  }

  @override
  void dispose() {
    _dots.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return Semantics(
      label: tr('Loading'),
      child: Padding(
        padding: const EdgeInsets.symmetric(vertical: 48),
        child: Column(mainAxisSize: MainAxisSize.min, children: <Widget>[
          MascotView(pose: MascotPose.scooterRide, size: widget.size, motion: MascotMotion.bounce, loop: true),
          const SizedBox(height: 10),
          AnimatedBuilder(
            animation: _dots,
            builder: (BuildContext context, Widget? _) => Row(mainAxisSize: MainAxisSize.min, children: <Widget>[
              for (int i = 0; i < 3; i++)
                Container(
                  width: 8,
                  height: 8,
                  margin: const EdgeInsets.symmetric(horizontal: 3),
                  decoration: BoxDecoration(
                    color: ctaEnd.withValues(alpha: 0.25 + 0.75 * (1 - ((_dots.value * 3 - i) % 3).clamp(0.0, 1.0))),
                    shape: BoxShape.circle,
                  ),
                ),
            ]),
          ),
        ]),
      ),
    );
  }
}
