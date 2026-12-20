// Console sign-in: email + password + a second step (authenticator, recovery code or a code from
// the HyperLocall Telegram bot to the phone on the account).
// The first sign-in of a new admin sets up the authenticator, shows the recovery codes once, and
// replaces a temporary password, all with the short set-up pass the server hands out.

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:hl_kit/hl_kit.dart';
import 'package:qr_flutter/qr_flutter.dart';

import '../api.dart';
import '../session.dart';
import '../ui.dart';

/// _Step is where the sign-in is.
enum _Step { credentials, setup, codes, password }

/// SignInPage signs an admin in.
class SignInPage extends StatefulWidget {
  /// Creates the page.
  const SignInPage({super.key, required this.session});

  /// session receives the finished sign-in.
  final Session session;

  @override
  State<SignInPage> createState() => _SignInPageState();
}

class _SignInPageState extends State<SignInPage> {
  /// _step is the current step.
  _Step _step = _Step.credentials;

  /// The form fields.
  final TextEditingController _email = TextEditingController();
  final TextEditingController _password = TextEditingController();
  final TextEditingController _code = TextEditingController();
  final TextEditingController _newPassword = TextEditingController();

  /// _second is the kind of second step typed: totp, recovery_code or sms_code.
  String _second = 'totp';

  /// _busy is true while a request runs.
  bool _busy = false;

  /// _error is the last problem, shown under the form.
  String? _error;

  /// _setupToken is the short pass for authenticator set-up or the password change.
  String? _setupToken;

  /// _secret and _otpauth are the new authenticator's key (shown once, to type or paste).
  String _secret = '';
  String _otpauth = '';

  /// _recoveryCodes are shown once after set-up.
  List<String> _recoveryCodes = <String>[];

  /// _after is what follows the recovery codes: tokens, or a password change.
  Map<String, dynamic> _after = <String, dynamic>{};

  AdminApi get _api => widget.session.api;

  @override
  void dispose() {
    _email.dispose();
    _password.dispose();
    _code.dispose();
    _newPassword.dispose();
    super.dispose();
  }

  /// _run performs [action], showing its error under the form.
  Future<void> _run(Future<void> Function() action) async {
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      await action();
    } on Object catch (e) {
      if (mounted) {
        setState(() => _error = errorText(e));
      }
    } finally {
      if (mounted) {
        setState(() => _busy = false);
      }
    }
  }

  /// _signIn sends the credentials with the chosen second step.
  Future<void> _signIn() => _run(() async {
    final Map<String, dynamic> body = <String, dynamic>{
      'email': _email.text.trim(),
      'password': _password.text,
      'device_name': 'Console',
      if (_code.text.trim().isNotEmpty) _second: _code.text.trim(),
    };
    await _handle(await _api.post('/v1/admin/auth/login', body: body, signedIn: false));
  });

  /// _textMe asks the server to text a sign-in code to the admin's phone.
  Future<void> _textMe() => _run(() async {
    await _api.post('/v1/admin/auth/login/sms', body: <String, String>{'email': _email.text.trim(), 'password': _password.text}, signedIn: false);
    setState(() => _second = 'sms_code');
    if (mounted) {
      showDone(context, 'If the details are right, a code was sent to your Telegram.');
    }
  });

  /// _handle moves on from a sign-in answer.
  Future<void> _handle(Map<String, dynamic> res) async {
    if (res['tokens'] is Map<String, dynamic>) {
      await widget.session.signedInWith(res['tokens'] as Map<String, dynamic>);
      return;
    }
    _setupToken = asString(res['setup_token']);
    if (asBool(res['setup_required'])) {
      final Map<String, dynamic> s = await _api.post('/v1/admin/auth/totp/setup', bearer: _setupToken);
      setState(() {
        _secret = asString(s['secret']);
        _otpauth = asString(s['otpauth_url']);
        _code.clear();
        _step = _Step.setup;
      });
    } else if (asBool(res['password_change_required'])) {
      setState(() {
        _code.clear();
        _step = _Step.password;
      });
    }
  }

  /// _enable switches the new authenticator on with a code from it.
  Future<void> _enable() => _run(() async {
    final Map<String, dynamic> res = await _api.post('/v1/admin/auth/totp/enable', body: <String, String>{'code': _code.text.trim(), 'device_name': 'Console'}, bearer: _setupToken);
    setState(() {
      _recoveryCodes = (res['recovery_codes'] as List<dynamic>? ?? <dynamic>[]).map((dynamic c) => c.toString()).toList();
      _after = res;
      _code.clear();
      _step = _Step.codes;
    });
  });

  /// _savedCodes continues after the recovery codes were saved.
  Future<void> _savedCodes() => _run(() => _handle(_after));

  /// _changePassword replaces the temporary password.
  Future<void> _changePassword() => _run(() async {
    final Map<String, dynamic> res = await _api.post(
      '/v1/admin/auth/password',
      body: <String, String>{'current_password': _password.text, 'new_password': _newPassword.text, 'totp': _code.text.trim()},
      bearer: _setupToken,
    );
    await _handle(res);
  });

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    return Scaffold(
      body: Center(
        child: SingleChildScrollView(
          padding: EdgeInsets.all(hl.space.xl),
          child: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 440),
            child: Panel(
              padding: EdgeInsets.all(hl.space.xl),
              child: AutofillGroup(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  mainAxisSize: MainAxisSize.min,
                  children: <Widget>[
                    Text('HyperLocall Console', style: hl.type.title),
                    SizedBox(height: hl.space.lg),
                    ...switch (_step) {
                      _Step.credentials => _credentials(hl),
                      _Step.setup => _setup(hl),
                      _Step.codes => _codes(hl),
                      _Step.password => _passwordStep(hl),
                    },
                    if (_error != null) ...<Widget>[
                      SizedBox(height: hl.space.md),
                      Text(
                        _error!,
                        key: const Key('sign-in-error'),
                        style: hl.type.body.copyWith(color: hl.colors.danger),
                      ),
                    ],
                  ],
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }

  /// _field is one text box.
  Widget _field(String key, String label, TextEditingController c, {bool secret = false, Iterable<String>? autofill, VoidCallback? onDone}) {
    return Padding(
      padding: EdgeInsets.only(bottom: context.hl.space.md),
      child: TextField(
        key: Key(key),
        controller: c,
        obscureText: secret,
        autofillHints: autofill,
        onSubmitted: onDone == null ? null : (_) => onDone(),
        decoration: InputDecoration(labelText: label, border: const OutlineInputBorder()),
      ),
    );
  }

  List<Widget> _credentials(HlThemeData hl) {
    final String codeLabel = switch (_second) {
      'recovery_code' => 'Recovery code',
      'sms_code' => 'Code from Telegram',
      _ => 'Authenticator code (leave empty the first time)',
    };
    return <Widget>[
      _field('email', 'Email', _email, autofill: const <String>[AutofillHints.email]),
      _field('password', 'Password', _password, secret: true, autofill: const <String>[AutofillHints.password]),
      _field('code', codeLabel, _code, onDone: _busy ? null : _signIn),
      Wrap(
        spacing: hl.space.sm,
        children: <Widget>[
          TextButton(
            onPressed: () => setState(() => _second = _second == 'recovery_code' ? 'totp' : 'recovery_code'),
            child: Text(_second == 'recovery_code' ? 'Use the authenticator' : 'Use a recovery code'),
          ),
          TextButton(onPressed: _busy ? null : _textMe, child: const Text('Send a code to my Telegram')),
        ],
      ),
      SizedBox(height: hl.space.sm),
      FilledButton(key: const Key('sign-in'), onPressed: _busy ? null : _signIn, child: const Text('Sign in')),
    ];
  }

  List<Widget> _setup(HlThemeData hl) => <Widget>[
    Text('Set up your authenticator', style: hl.type.heading),
    SizedBox(height: hl.space.sm),
    Text('Scan this code with your authenticator app, then enter the 6-digit code it shows.', style: hl.type.body),
    SizedBox(height: hl.space.md),
    if (_otpauth.isNotEmpty)
      Center(
        child: Container(
          key: const Key('totp-qr'),
          padding: EdgeInsets.all(hl.space.md),
          decoration: BoxDecoration(
            color: Colors.white,
            borderRadius: BorderRadius.circular(hl.radius.md),
            border: Border.all(color: hl.colors.accent.withValues(alpha: 0.25)),
          ),
          child: Semantics(
            label: 'Authenticator QR code',
            child: QrImageView(
              data: _otpauth,
              size: 200,
              backgroundColor: Colors.white,
              eyeStyle: const QrEyeStyle(eyeShape: QrEyeShape.square, color: Color(0xFF111111)),
              dataModuleStyle: const QrDataModuleStyle(dataModuleShape: QrDataModuleShape.square, color: Color(0xFF111111)),
            ),
          ),
        ),
      ),
    SizedBox(height: hl.space.sm),
    Text("Can't scan? Type this key instead:", style: hl.type.caption, textAlign: TextAlign.center),
    Row(
      mainAxisAlignment: MainAxisAlignment.center,
      children: <Widget>[
        Flexible(child: SelectableText(_secret, key: const Key('totp-secret'), style: hl.type.label)),
        IconButton(
          tooltip: 'Copy key',
          icon: const Icon(FluentIcons.copy_24_regular),
          onPressed: () => Clipboard.setData(ClipboardData(text: _secret)),
        ),
      ],
    ),
    SizedBox(height: hl.space.md),
    _field('setup-code', 'Code from the authenticator', _code, onDone: _busy ? null : _enable),
    FilledButton(key: const Key('enable'), onPressed: _busy ? null : _enable, child: const Text('Turn on')),
  ];

  List<Widget> _codes(HlThemeData hl) => <Widget>[
    Text('Save your recovery codes', style: hl.type.heading),
    SizedBox(height: hl.space.sm),
    Text('Each code signs you in once if you lose your phone. They are shown only now.', style: hl.type.body),
    SizedBox(height: hl.space.md),
    Container(
      padding: EdgeInsets.all(hl.space.md),
      decoration: BoxDecoration(color: hl.colors.recess, borderRadius: BorderRadius.circular(hl.radius.sm)),
      child: SelectableText(_recoveryCodes.join('\n'), key: const Key('recovery-codes'), style: hl.type.label),
    ),
    SizedBox(height: hl.space.sm),
    Align(
      alignment: Alignment.centerLeft,
      child: TextButton.icon(
        onPressed: () => Clipboard.setData(ClipboardData(text: _recoveryCodes.join('\n'))),
        icon: const Icon(FluentIcons.copy_24_regular),
        label: const Text('Copy codes'),
      ),
    ),
    FilledButton(key: const Key('codes-saved'), onPressed: _busy ? null : _savedCodes, child: const Text('I have saved them')),
  ];

  List<Widget> _passwordStep(HlThemeData hl) => <Widget>[
    Text('Choose a new password', style: hl.type.heading),
    SizedBox(height: hl.space.sm),
    Text('Your password was set by the owner. Choose your own (at least 12 characters).', style: hl.type.body),
    SizedBox(height: hl.space.md),
    _field('new-password', 'New password', _newPassword, secret: true, autofill: const <String>[AutofillHints.newPassword]),
    _field('password-code', 'Authenticator code', _code, onDone: _busy ? null : _changePassword),
    FilledButton(key: const Key('change-password'), onPressed: _busy ? null : _changePassword, child: const Text('Save and sign in')),
  ];
}
