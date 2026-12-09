// Page pieces every app shares: the full-screen page frame with its back button and action bar, the
// loader that shows a skeleton (only after 250 ms) and a calm message with Try again on failure.

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../api/api_client.dart';
import '../motion/flow_lean.dart';
import '../theme/hl_theme.dart';
import 'buttons.dart';
import 'states.dart';
import '../i18n/strings.dart';

/// HlPage is a full-screen page: a back button with the title, the body, and an optional bar at the
/// bottom for the main action (kept above the system bar).
class HlPage extends StatelessWidget {
  /// Creates a page. [onBack] runs when Back is pressed.
  const HlPage({super.key, required this.title, required this.onBack, required this.body, this.actions = const <Widget>[], this.bottom, this.dark = false});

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

  /// dark draws the studio (charcoal) page.
  final bool dark;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final Color ink = dark ? t.colors.onStudio : t.colors.ink;
    return Scaffold(
      backgroundColor: dark ? t.colors.studio : t.colors.canvas,
      body: SafeArea(
        bottom: false,
        child: Column(children: <Widget>[
          Padding(
            padding: EdgeInsets.fromLTRB(t.space.md, t.space.sm, t.space.md, t.space.sm),
            child: Row(children: <Widget>[
              HlIconButton(icon: Icons.arrow_back_rounded, label: tr('Back'), dark: dark, onPressed: onBack),
              SizedBox(width: t.space.md),
              Expanded(child: Text(title, maxLines: 1, overflow: TextOverflow.ellipsis, style: t.type.heading.copyWith(color: ink))),
              ...actions,
            ]),
          ),
          // Cards in the body lean with the finger while it scrolls (see flow_lean.dart).
          Expanded(child: LeanScope(child: body)),
        ]),
      ),
      bottomNavigationBar: bottom == null
          ? null
          : Container(
              padding: EdgeInsets.fromLTRB(t.space.lg, t.space.md, t.space.lg, t.space.md + MediaQuery.paddingOf(context).bottom),
              decoration: BoxDecoration(
                color: dark ? t.colors.studio : t.colors.surface,
                border: Border(top: BorderSide(color: dark ? t.colors.onStudio.withValues(alpha: 0.1) : t.colors.hairline)),
              ),
              child: bottom,
            ),
    );
  }
}

/// HlLoaded shows a future's answer: a skeleton while waiting (only after 250 ms), a calm message
/// with Try again on failure, and the builder's page on success.
class HlLoaded<T> extends StatelessWidget {
  /// Creates the loader.
  const HlLoaded({super.key, required this.future, required this.builder, required this.onRetry, this.skeleton = const ListSkeleton()});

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
  const HlField({super.key, required this.controller, required this.hint, this.keyboard, this.formatters, this.maxLength = 120, this.onSubmitted});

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

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return Container(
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
  }
}
