// Sign in with a phone number and a one-time code (customer, partner and pilot apps). The deep-blue
// glow header carries the brand; a raised white card holds the form. The code comes from the
// HyperLocall Telegram bot (no SMS): the first time, the person taps "Open Telegram" and then "Share
// my number" there, and the code arrives in that chat. When the owner switches WhatsApp on, a code
// may come by WhatsApp instead, with Telegram one tap away. Resend waits for a cool-down; the
// server's own limit message is shown when it refuses. "Change number" always goes back one step.

import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:fluentui_system_icons/fluentui_system_icons.dart';

import '../api/api_client.dart';
import '../core/config.dart';
import '../core/launch.dart';
import '../i18n/strings.dart';
import '../preview/hl_preview.dart';
import '../sdui/product_card.dart' show HlBrand;
import '../theme/hl_theme.dart';
import '../widgets/buttons.dart';
import '../widgets/card_deck.dart' show BrandCard;
import '../widgets/controls.dart';
import '../widgets/hl_lottie.dart';
import '../widgets/page.dart';
import 'brand.dart';
import 'services.dart';

/// SignInScreen asks for the phone, then the code, then calls [onSignedIn].
class SignInScreen extends StatefulWidget {
  /// Creates the screen. [headline] is the app's welcome line.
  const SignInScreen({super.key, required this.services, required this.onSignedIn, this.headline = 'Shops you know.\nDelivered honestly.'});

  /// services signs in.
  final HlServices services;

  /// onSignedIn runs after a successful sign-in with whether the account is new.
  final void Function(bool newAccount) onSignedIn;

  /// headline is the big welcome line.
  final String headline;

  @override
  State<SignInScreen> createState() => _SignInScreenState();
}

/// _SignInScreenState holds the two steps.
class _SignInScreenState extends State<SignInScreen> {
  /// _phone is the typed number (10 digits, India).
  final TextEditingController _phone = TextEditingController();

  /// _codeLength is the server's code length once a code was asked for (null = phone step).
  int? _codeLength;

  /// _channel is how the last code went: "telegram", "whatsapp" or "sms".
  String _channel = 'telegram';

  /// _telegramLink opens the bot for this number ("" when Telegram is off).
  String _telegramLink = '';

  /// _busy is true while a request runs.
  bool _busy = false;

  /// _error is the last problem in plain words.
  String? _error;

  /// _wait counts down the resend cool-down.
  int _wait = 0;

  /// _timer runs the cool-down.
  Timer? _timer;

  /// _resendCooldown is how long before "Resend" is allowed.
  static const int _resendCooldown = 30;

  @override
  void dispose() {
    _phone.dispose();
    _timer?.cancel();
    super.dispose();
  }

  /// _fullPhone adds the country code.
  String get _fullPhone => '+91${_phone.text.trim()}';

  /// _send asks for a code ([channel] "telegram" asks for Telegram even when WhatsApp is on).
  Future<void> _send({String? channel}) async {
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      final OtpSent sent = await widget.services.sendOtp(_fullPhone, channel: channel);
      setState(() {
        _codeLength = sent.codeLength;
        _channel = sent.channel;
        _telegramLink = sent.telegramLink;
      });
      _startWait();
    } on ApiError catch (e) {
      setState(() => _error = e.message);
    } finally {
      if (mounted) {
        setState(() => _busy = false);
      }
    }
  }

  /// _openTelegram opens the bot; it says so when Telegram cannot be opened.
  Future<void> _openTelegram() async {
    if (_telegramLink.isEmpty) {
      return;
    }
    final bool opened = await openExternal(_telegramLink);
    if (!opened && mounted) {
      setState(() => _error = tr('Telegram could not be opened. Install Telegram from the Play Store, then tap Open Telegram again.'));
    }
  }

  /// _startWait starts the resend cool-down.
  void _startWait() {
    _timer?.cancel();
    setState(() => _wait = _resendCooldown);
    _timer = Timer.periodic(const Duration(seconds: 1), (Timer t) {
      if (!mounted || _wait <= 1) {
        t.cancel();
      }
      if (mounted) {
        setState(() => _wait = _wait > 0 ? _wait - 1 : 0);
      }
    });
  }

  /// _verify checks the code.
  Future<void> _verify(String code) async {
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      final bool isNew = await widget.services.verifyOtp(_fullPhone, code);
      widget.onSignedIn(isNew);
    } on ApiError catch (e) {
      setState(() => _error = e.message);
    } finally {
      if (mounted) {
        setState(() => _busy = false);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final bool codeStep = _codeLength != null;
    final bool phoneOk = RegExp(r'^[6-9]\d{9}$').hasMatch(_phone.text.trim());
    final double top = MediaQuery.paddingOf(context).top;
    return Scaffold(
      backgroundColor: t.colors.canvas,
      body: SingleChildScrollView(
        child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          GlowHeader(
            radius: 32,
            padding: EdgeInsets.fromLTRB(t.space.xl, top + t.space.xl, t.space.xl, t.space.xxl + t.space.lg),
            child: HlOnGradient(
              child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                Row(children: <Widget>[
                  const BrandMark(size: 44),
                  SizedBox(width: t.space.md),
                  const Wordmark(size: 24, colour: Colors.white),
                ]),
                SizedBox(height: t.space.xxl),
                Text(tr(widget.headline), style: t.type.display.copyWith(color: Colors.white)),
              ]),
            ),
          ),
          Transform.translate(
            offset: Offset(0, -t.space.xl),
            child: Padding(
              padding: EdgeInsets.symmetric(horizontal: t.space.lg),
              child: BrandCard(
                padding: EdgeInsets.fromLTRB(t.space.xl, t.space.xl, t.space.xl, t.space.lg),
                child: AnimatedSwitcher(
                  duration: t.motion.part,
                  child: codeStep ? _codeStep(t) : _phoneStep(t, phoneOk),
                ),
              ),
            ),
          ),
          SizedBox(height: MediaQuery.paddingOf(context).bottom + t.space.lg),
        ]),
      ),
    );
  }

  /// _phoneStep is the number form.
  Widget _phoneStep(HlThemeData t, bool phoneOk) {
    return Column(key: const ValueKey<String>('phone'), crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
      Text(tr('Sign in with your phone'), style: t.type.heading),
      SizedBox(height: t.space.xs),
      Text(tr('Your one-time code comes on Telegram. Your number is never shown to stores or riders.'),
          style: t.type.body.copyWith(color: t.colors.ink2)),
      SizedBox(height: t.space.xl),
      Container(
        height: 60,
        padding: EdgeInsets.symmetric(horizontal: t.space.lg),
        decoration: BoxDecoration(
          color: t.colors.isNight ? t.colors.surface : HlBrand.lavender,
          borderRadius: BorderRadius.circular(t.radius.md),
          border: Border.all(color: t.colors.isNight ? t.colors.hairline : HlBrand.lavenderLine),
        ),
        child: Row(children: <Widget>[
          Text('+91', style: t.type.heading),
          SizedBox(width: t.space.md),
          Container(width: 1, height: 28, color: HlBrand.lavenderLine),
          SizedBox(width: t.space.md),
          Expanded(
            child: TextField(
              controller: _phone,
              keyboardType: TextInputType.phone,
              autofillHints: const <String>[AutofillHints.telephoneNumberNational],
              inputFormatters: <TextInputFormatter>[FilteringTextInputFormatter.digitsOnly, LengthLimitingTextInputFormatter(10)],
              style: t.type.heading.copyWith(letterSpacing: 1.5),
              onChanged: (_) => setState(() {}),
              decoration: InputDecoration(border: InputBorder.none, hintText: '98765 43210', hintStyle: t.type.heading.copyWith(color: t.colors.muted)),
            ),
          ),
        ]),
      ),
      if (_error != null) _errorLine(t),
      SizedBox(height: t.space.xl),
      PrimaryPill(
        label: tr('Get code'),
        onPressed: phoneOk ? _send : null,
        disabledReason: phoneOk || _phone.text.isEmpty ? null : tr('Enter a 10-digit mobile number'),
        phase: _busy ? ButtonPhase.loading : ButtonPhase.idle,
      ),
      SizedBox(height: t.space.lg),
      Text(tr('By continuing you agree to the Terms and Privacy Policy. You can export or delete your data any time in Account.'),
          textAlign: TextAlign.center, style: t.type.caption),
    ]);
  }

  /// _codeStep is the code form: open Telegram (share the number the first time), then type the code.
  Widget _codeStep(HlThemeData t) {
    final bool telegram = _channel == 'telegram' && _telegramLink.isNotEmpty;
    return Column(key: const ValueKey<String>('code'), crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
      const Center(child: HlLottie(catalogueKey: 'all.otp_sent', size: 96)),
      Text(telegram ? tr('Get your code on Telegram') : tr('Enter the code'), style: t.type.heading),
      SizedBox(height: t.space.xs),
      if (telegram) ...<Widget>[
        _stepLine(t, '1', tr('Tap Open Telegram below.')),
        _stepLine(t, '2', tr('First time only: tap "Share my number" in the HyperLocall chat.')),
        _stepLine(t, '3', tr('Come back and type the code for +91 {text}.', {'text': _phone.text})),
        SizedBox(height: t.space.lg),
        PrimaryPill(label: tr('Open Telegram'), icon: FluentIcons.send_24_filled, onPressed: _busy ? null : _openTelegram),
      ] else
        Text(
            _channel == 'whatsapp'
                ? tr('Sent on WhatsApp to +91 {text}', {'text': _phone.text})
                : tr('Sent to +91 {text}', {'text': _phone.text}),
            style: t.type.body.copyWith(color: t.colors.ink2)),
      SizedBox(height: t.space.xl),
      OtpBoxes(length: _codeLength!, onCompleted: _verify, error: _error != null),
      if (_error != null) _errorLine(t),
      SizedBox(height: t.space.lg),
      if (_busy) const Center(child: CircularProgressIndicator()),
      // Wrap, not Row: on narrow phones or with large text the two buttons go on two lines.
      Wrap(alignment: WrapAlignment.spaceBetween, spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
        SecondaryButton(label: tr('Change number'), icon: FluentIcons.edit_24_regular, compact: true, onPressed: () => setState(() => _codeLength = null)),
        SecondaryButton(
            label: _wait > 0 ? tr('Resend in {wait}s', {'wait': _wait}) : tr('Resend code'),
            icon: FluentIcons.arrow_sync_24_regular,
            compact: true,
            onPressed: _wait > 0 || _busy ? null : _send),
      ]),
      // The code went by WhatsApp: Telegram is one tap away (after the cool-down).
      if (_channel == 'whatsapp' && _telegramLink.isNotEmpty) ...<Widget>[
        SizedBox(height: t.space.sm),
        Center(
          child: SecondaryButton(
              label: _wait > 0 ? tr('Get it on Telegram in {wait}s', {'wait': _wait}) : tr('Get it on Telegram instead'),
              icon: FluentIcons.send_24_regular,
              compact: true,
              onPressed: _wait > 0 || _busy ? null : () => _send(channel: 'telegram')),
        ),
      ],
    ]);
  }

  /// _stepLine is one numbered step.
  Widget _stepLine(HlThemeData t, String n, String text) => Padding(
    padding: EdgeInsets.only(top: t.space.sm),
    child: Row(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
      Container(
        width: 24,
        height: 24,
        alignment: Alignment.center,
        decoration: const BoxDecoration(color: HlBrand.headerEnd, shape: BoxShape.circle),
        child: Text(n, style: const TextStyle(color: Colors.white, fontSize: 12.5, fontWeight: FontWeight.w800)),
      ),
      SizedBox(width: t.space.md),
      Expanded(child: Text(text, style: t.type.body.copyWith(color: t.colors.ink))),
    ]),
  );

  /// _errorLine shows the last problem.
  Widget _errorLine(HlThemeData t) => Padding(
        padding: EdgeInsets.only(top: t.space.sm),
        child: Semantics(liveRegion: true, child: Text(_error!, style: t.type.caption.copyWith(color: t.colors.danger))),
      );
}

/// previewSignInScreen renders [SignInScreen] at phone size in the Widget Previewer.
@HlPhonePreview(name: 'Sign In Screen', group: 'Kit')
Widget previewSignInScreen() => SignInScreen(
      services: previewServices(HlApp.customer, signedIn: false),
      onSignedIn: (_) {},
    );
