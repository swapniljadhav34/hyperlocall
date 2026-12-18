// Sign in with a phone number and a one-time code (all three apps). The editorial dark top carries
// the brand; the white sheet holds the form. The code goes by WhatsApp first; "Send by SMS instead"
// is always offered then. Resend waits for a cool-down; the server's own limit message is shown when
// it refuses. "Change number" always goes back one step.

import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../api/api_client.dart';
import '../core/config.dart';
import '../i18n/strings.dart';
import '../preview/hl_preview.dart';
import '../theme/hl_theme.dart';
import '../widgets/buttons.dart';
import '../widgets/controls.dart';
import '../widgets/hl_lottie.dart';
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

  /// _codeLength is the server's code length once a code was sent (null = phone step).
  int? _codeLength;

  /// _channel is how the last code went: "whatsapp" or "sms".
  String _channel = 'sms';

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

  /// _send asks for a code (by SMS when [bySms] is true).
  Future<void> _send({bool bySms = false}) async {
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      final OtpSent sent = await widget.services.sendOtp(_fullPhone, bySms: bySms);
      setState(() {
        _codeLength = sent.codeLength;
        _channel = sent.channel;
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
    return Scaffold(
      backgroundColor: t.colors.surface,
      body: SafeArea(
        bottom: false,
        child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          Padding(
            padding: EdgeInsets.fromLTRB(t.space.xl, t.space.xl, t.space.xl, t.space.xl),
            child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
              Row(children: <Widget>[
                const BrandMark(size: 44),
                SizedBox(width: t.space.md),
                Wordmark(size: 24, colour: t.colors.ink),
              ]),
              SizedBox(height: t.space.xxl),
              Text(tr(widget.headline), style: t.type.display.copyWith(color: t.colors.ink)),
            ]),
          ),
          Expanded(
            child: Container(
              decoration: BoxDecoration(color: t.colors.canvas, borderRadius: BorderRadius.vertical(top: Radius.circular(t.radius.xl))),
              padding: EdgeInsets.fromLTRB(t.space.xl, t.space.xl, t.space.xl, t.space.lg),
              child: SingleChildScrollView(
                child: AnimatedSwitcher(
                  duration: t.motion.part,
                  child: codeStep ? _codeStep(t) : _phoneStep(t, phoneOk),
                ),
              ),
            ),
          ),
        ]),
      ),
    );
  }

  /// _phoneStep is the number form.
  Widget _phoneStep(HlThemeData t, bool phoneOk) {
    return Column(key: const ValueKey<String>('phone'), crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
      Text(tr('Sign in with your phone'), style: t.type.heading),
      SizedBox(height: t.space.xs),
      Text(tr('We send you a one-time code on WhatsApp or by SMS. Your number is never shown to stores or riders.'),
          style: t.type.body.copyWith(color: t.colors.ink2)),
      SizedBox(height: t.space.xl),
      Container(
        height: 60,
        padding: EdgeInsets.symmetric(horizontal: t.space.lg),
        decoration: BoxDecoration(color: t.colors.surface, borderRadius: BorderRadius.circular(t.radius.md), boxShadow: t.softShadow),
        child: Row(children: <Widget>[
          Text('+91', style: t.type.heading),
          SizedBox(width: t.space.md),
          Container(width: 1, height: 28, color: t.colors.hairline),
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
        label: tr('Send code'),
        onPressed: phoneOk ? _send : null,
        disabledReason: phoneOk || _phone.text.isEmpty ? null : tr('Enter a 10-digit mobile number'),
        phase: _busy ? ButtonPhase.loading : ButtonPhase.idle,
      ),
      SizedBox(height: t.space.lg),
      Text(tr('By continuing you agree to the Terms and Privacy Policy. You can export or delete your data any time in Account.'),
          textAlign: TextAlign.center, style: t.type.caption),
    ]);
  }

  /// _codeStep is the code form.
  Widget _codeStep(HlThemeData t) {
    return Column(key: const ValueKey<String>('code'), crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
      const Center(child: HlLottie(catalogueKey: 'all.otp_sent', size: 96)),
      Text(tr('Enter the code'), style: t.type.heading),
      SizedBox(height: t.space.xs),
      Text(_channel == 'whatsapp' ? tr('Sent on WhatsApp to +91 {text}', {'text': _phone.text}) : tr('Sent by SMS to +91 {text}', {'text': _phone.text}),
          style: t.type.body.copyWith(color: t.colors.ink2)),
      SizedBox(height: t.space.xl),
      OtpBoxes(length: _codeLength!, onCompleted: _verify, error: _error != null),
      if (_error != null) _errorLine(t),
      SizedBox(height: t.space.xl),
      if (_busy) const Center(child: CircularProgressIndicator()),
      // Wrap, not Row: on narrow phones or with large text the two buttons go on two lines.
      Wrap(alignment: WrapAlignment.spaceBetween, spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
        SecondaryButton(label: tr('Change number'), compact: true, onPressed: () => setState(() => _codeLength = null)),
        SecondaryButton(label: _wait > 0 ? tr('Resend in {wait}s', {'wait': _wait}) : tr('Resend code'), compact: true, onPressed: _wait > 0 || _busy ? null : _send),
      ]),
      // No WhatsApp on this number, or the message is slow: an SMS is one tap away (after the cool-down).
      if (_channel == 'whatsapp') ...<Widget>[
        SizedBox(height: t.space.sm),
        Center(
          child: SecondaryButton(
              label: _wait > 0 ? tr('Send by SMS in {wait}s', {'wait': _wait}) : tr('Send by SMS instead'), compact: true, onPressed: _wait > 0 || _busy ? null : () => _send(bySms: true)),
        ),
      ],
    ]);
  }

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
