// Page pieces every app shares: the full-screen page frame with its back button and action bar, the
// loader that shows a skeleton (only after 250 ms) and a calm message with Try again on failure.

import 'package:flutter/material.dart';
import 'package:fluentui_system_icons/fluentui_system_icons.dart';
import 'package:flutter/services.dart';

import '../api/api_client.dart';
import '../motion/flow_lean.dart';
import '../theme/hl_theme.dart';
import 'buttons.dart';
import '../mascot/mascot_view.dart';
import 'states.dart';
import 'brand_glow.dart';
import '../sdui/product_card.dart' show HlBrand;
import '../i18n/strings.dart';

/// HlPage is a full-screen page: the brand gradient header with a curved bottom (back button, title,
/// the page's actions drawn white, or its mascot pose), the body, and an optional rounded bar at the
/// bottom for the main action (kept above the system bar).
class HlPage extends StatelessWidget {
  /// Creates a page. [onBack] runs when Back is pressed.
  const HlPage({super.key, required this.title, required this.onBack, required this.body, this.actions = const <Widget>[], this.bottom, this.dark = false, this.mascot, this.subtitle = ''});

  /// title is the page's name.
  final String title;

  /// onBack leaves the page.
  final VoidCallback onBack;

  /// body is the page content.
  final Widget body;

  /// actions sit at the end of the top bar.
  final List<Widget> actions;

  /// bottom is the action bar.
  final Widget? bottom;

  /// dark draws the studio (charcoal) page body.
  final bool dark;

  /// mascot is the pose shown at the end of the header when there are no actions.
  final String? mascot;

  /// subtitle is a short line under the title.
  final String subtitle;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final double top = MediaQuery.paddingOf(context).top;
    return Scaffold(
      backgroundColor: dark ? t.colors.surface : t.colors.canvas,
      body: Column(children: <Widget>[
        GlowHeader(
          padding: EdgeInsets.fromLTRB(6, top + 4, 14, 12),
          radius: 24,
          child: HlOnGradient(
            child: Row(children: <Widget>[
              HlIconButton(icon: FluentIcons.arrow_left_24_regular, label: tr('Back'), onPressed: onBack),
              const SizedBox(width: 4),
              Expanded(
                child: Column(crossAxisAlignment: CrossAxisAlignment.start, mainAxisSize: MainAxisSize.min, children: <Widget>[
                  Text(title, maxLines: 2, overflow: TextOverflow.ellipsis, style: const TextStyle(color: Colors.white, fontSize: 20, fontWeight: FontWeight.w900, height: 1.15, letterSpacing: -0.3)),
                  if (subtitle.isNotEmpty)
                    Text(subtitle, maxLines: 1, overflow: TextOverflow.ellipsis, style: TextStyle(color: Colors.white.withValues(alpha: 0.8), fontSize: 12.5)),
                ]),
              ),
              if (actions.isNotEmpty)
                IconTheme(
                  data: const IconThemeData(color: Colors.white),
                  child: DefaultTextStyle.merge(style: const TextStyle(color: Colors.white), child: Row(mainAxisSize: MainAxisSize.min, children: actions)),
                )
              else if (mascot != null)
                SizedBox(height: 56, width: 56, child: MascotView(pose: mascot!, size: 56, motion: MascotMotion.popIn)),
            ]),
          ),
        ),
        // Cards in the body lean with the finger while it scrolls (see flow_lean.dart).
        Expanded(child: LeanScope(child: body)),
      ]),
      bottomNavigationBar: bottom == null
          ? null
          : Container(
              padding: EdgeInsets.fromLTRB(t.space.lg, t.space.md, t.space.lg, t.space.md + MediaQuery.paddingOf(context).bottom),
              decoration: BoxDecoration(
                color: dark ? t.colors.surface : t.colors.surface,
                borderRadius: const BorderRadius.vertical(top: Radius.circular(24)),
                boxShadow: <BoxShadow>[BoxShadow(color: hlHeaderGradient.first.withValues(alpha: 0.08), blurRadius: 16, offset: const Offset(0, -4))],
              ),
              child: bottom,
            ),
    );
  }
}

/// GlowHeader is a header's background: the brand gradient with a curved bottom and the palette's
/// glow over its top-right corner, behind [child].
class GlowHeader extends StatelessWidget {
  /// Creates the background.
  const GlowHeader({super.key, required this.child, this.padding = EdgeInsets.zero, this.radius = 24, this.gradient = hlHeaderGradient, this.glow = HlBrand.glow});

  /// child is the header's content.
  final Widget child;

  /// padding is the space inside.
  final EdgeInsets padding;

  /// radius rounds the bottom corners.
  final double radius;

  /// gradient is under the words; glow is the light over the corner.
  final List<Color> gradient, glow;

  @override
  Widget build(BuildContext context) => Container(
    clipBehavior: Clip.antiAlias,
    decoration: BoxDecoration(
      gradient: LinearGradient(begin: Alignment.topLeft, end: Alignment.bottomRight, colors: gradient),
      borderRadius: BorderRadius.vertical(bottom: Radius.circular(radius)),
    ),
    child: BrandGlow(glow: glow, child: Padding(padding: padding, child: child)),
  );
}

/// hlHeaderGradient is the brand header gradient under words (the palette blue, deep enough for
/// white words), the same as the customer app; [BrandGlow] adds the light palette over its corner.
const List<Color> hlHeaderGradient = <Color>[Color(0xFF4F52E6), Color(0xFF5558F0)];

/// HlTabHeader is the top of a tab page in the work apps (partner, pilot, admin): the brand gradient
/// with a curved bottom, a big title, a line under it, optional chips or a status row, and a mascot
/// pose on the right that pops in once.
class HlTabHeader extends StatelessWidget {
  /// Creates the header.
  const HlTabHeader({super.key, required this.title, this.subtitle = '', this.mascot, this.trailing, this.child});

  /// title is the tab's name.
  final String title;

  /// subtitle is the line under it (the shop's or rider's name).
  final String subtitle;

  /// mascot is the pose on the right.
  final String? mascot;

  /// trailing replaces the mascot (a button or a badge).
  final Widget? trailing;

  /// child sits under the title, inside the gradient (a status card, chips).
  final Widget? child;

  @override
  Widget build(BuildContext context) {
    final double top = MediaQuery.paddingOf(context).top;
    return GlowHeader(
      padding: EdgeInsets.fromLTRB(18, top + 10, 14, child == null ? 18 : 16),
      radius: 28,
      child: HlOnGradient(
        child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          Row(children: <Widget>[
            Expanded(
              child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                Text(title, maxLines: 1, overflow: TextOverflow.ellipsis, style: const TextStyle(color: Colors.white, fontSize: 26, fontWeight: FontWeight.w900, height: 1.1, letterSpacing: -0.5)),
                if (subtitle.isNotEmpty)
                  Padding(
                    padding: const EdgeInsets.only(top: 3),
                    child: Text(subtitle, maxLines: 1, overflow: TextOverflow.ellipsis, style: TextStyle(color: Colors.white.withValues(alpha: 0.82), fontSize: 13.5)),
                  ),
              ]),
            ),
            if (trailing != null)
              trailing!
            else if (mascot != null)
              SizedBox(width: 64, height: 64, child: MascotView(pose: mascot!, size: 64, motion: MascotMotion.popIn)),
          ]),
          if (child != null) ...<Widget>[const SizedBox(height: 14), child!],
        ]),
      ),
    );
  }
}

/// HlLoaded shows a future's answer: a skeleton while waiting (only after 250 ms), a calm message
/// with Try again on failure, and the builder's page on success.
class HlLoaded<T> extends StatelessWidget {
  /// Creates the loader.
  const HlLoaded({super.key, required this.future, required this.builder, required this.onRetry, this.skeleton = const Center(child: MascotLoading())});

  /// future is the request.
  final Future<T>? future;

  /// builder draws the answer.
  final Widget Function(BuildContext context, T value) builder;

  /// onRetry asks again.
  final VoidCallback onRetry;

  /// skeleton is the waiting shape.
  final Widget skeleton;

  @override
  Widget build(BuildContext context) {
    return FutureBuilder<T>(
      future: future,
      builder: (BuildContext c, AsyncSnapshot<T> s) {
        if (s.hasError) {
          return HlErrorMessage(error: s.error, onRetry: onRetry);
        }
        if (!s.hasData) {
          return DelayedSkeleton(skeleton: skeleton);
        }
        return builder(c, s.data as T);
      },
    );
  }
}

/// HlErrorMessage turns any failure into one calm sentence with Try again.
class HlErrorMessage extends StatelessWidget {
  /// Creates the message.
  const HlErrorMessage({super.key, required this.error, required this.onRetry});

  /// error is what went wrong.
  final Object? error;

  /// onRetry asks again.
  final VoidCallback onRetry;

  @override
  Widget build(BuildContext context) {
    final ApiError? e = error is ApiError ? error as ApiError : null;
    final bool offline = e?.isOffline ?? false;
    return Center(
      child: StateMessage(
        lottieKey: offline ? 'all.offline' : 'all.error',
        title: offline ? tr('You are offline.') : tr('Something went wrong.'),
        body: offline ? tr('We will show this as soon as you are back online.') : (e?.message ?? tr('Please try again.')),
        action: tr('Try again'),
        onAction: onRetry,
      ),
    );
  }
}

/// HlField is the plain rounded text input used on forms.
class HlField extends StatelessWidget {
  /// Creates a field.
  const HlField({super.key, required this.controller, required this.hint, this.keyboard, this.formatters, this.maxLength = 120, this.onSubmitted, this.example, this.note});

  /// controller holds the text.
  final TextEditingController controller;

  /// hint is shown when empty.
  final String hint;

  /// keyboard is the keyboard type.
  final TextInputType? keyboard;

  /// formatters limit what can be typed.
  final List<TextInputFormatter>? formatters;

  /// maxLength caps the text.
  final int maxLength;

  /// onSubmitted runs on the keyboard's done key.
  final ValueChanged<String>? onSubmitted;

  /// example is a sample answer shown under the box as "e.g. …" (already translated).
  final String? example;

  /// note is a short line under the box saying what it is for (already translated).
  final String? note;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final Widget box = Container(
      margin: EdgeInsets.only(top: t.space.sm),
      padding: EdgeInsets.symmetric(horizontal: t.space.lg),
      decoration: BoxDecoration(color: t.colors.surface, borderRadius: BorderRadius.circular(t.radius.md), border: Border.all(color: t.colors.hairline)),
      child: TextField(
        controller: controller,
        keyboardType: keyboard,
        inputFormatters: formatters,
        maxLength: maxLength,
        onSubmitted: onSubmitted,
        style: t.type.body,
        decoration: InputDecoration(border: InputBorder.none, hintText: hint, counterText: ''),
      ),
    );
    if (example == null && note == null) {
      return box;
    }
    return Column(crossAxisAlignment: CrossAxisAlignment.stretch, mainAxisSize: MainAxisSize.min, children: <Widget>[box, HlFieldNote(example: example, note: note)]);
  }
}

/// HlFieldNote is the small line under a form box: what the box is for and a sample answer
/// ("e.g. 1 kg"), so anyone can fill it in without guessing.
class HlFieldNote extends StatelessWidget {
  /// Creates the line. Both texts are already translated; either may be null.
  const HlFieldNote({super.key, this.example, this.note});

  /// example is a sample answer, shown after "e.g.".
  final String? example;

  /// note says what the box is for or who pays whom.
  final String? note;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final String n = (note ?? '').trim(), e = (example ?? '').trim();
    if (n.isEmpty && e.isEmpty) {
      return const SizedBox.shrink();
    }
    return Padding(
      padding: EdgeInsets.only(top: t.space.xs, left: t.space.xs),
      child: Row(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
        Padding(padding: const EdgeInsets.only(top: 2), child: Icon(FluentIcons.lightbulb_24_regular, size: 14, color: t.colors.muted)),
        SizedBox(width: t.space.xs),
        Expanded(
          child: Text(
            <String>[if (n.isNotEmpty) n, if (e.isNotEmpty) tr('e.g. {x}', <String, Object?>{'x': e})].join('  ·  '),
            style: t.type.caption.copyWith(color: t.colors.muted),
          ),
        ),
      ]),
    );
  }
}
