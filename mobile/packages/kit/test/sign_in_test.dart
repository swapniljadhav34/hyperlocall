// Tests for asking for a login code: an Android app sends a Play Integrity statement bound to the
// server's one-time number; other platforms send none; "Send by SMS instead" asks for SMS; the
// screen says how the code went.

import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hl_kit/hl_kit.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';

/// _FakeCheck is an AppCheck with a chosen platform and statement.
class _FakeCheck extends AppCheck {
  /// Creates the fake.
  const _FakeCheck(this._platform, this._token);

  /// _platform is the platform word to report.
  final String _platform;

  /// _token is the statement to return (null = none can be made).
  final String? _token;

  @override
  String get platform => _platform;

  @override
  Future<String?> token(String nonce) async => nonce == 'n-123' ? _token : null;
}

/// _Server is a fake server that records the code requests.
class _Server {
  /// sends holds each /v1/auth/otp/send body.
  final List<Map<String, dynamic>> sends = <Map<String, dynamic>>[];

  /// nonces counts the one-time numbers handed out.
  int nonces = 0;

  /// handle answers one request.
  Future<http.Response> handle(http.Request r) async {
    if (r.url.path == '/v1/auth/otp/nonce') {
      nonces++;
      return http.Response(jsonEncode(<String, dynamic>{'nonce': 'n-123', 'mode': 'required'}), 200);
    }
    if (r.url.path == '/v1/auth/otp/send') {
      final Map<String, dynamic> body = jsonDecode(r.body) as Map<String, dynamic>;
      sends.add(body);
      final String channel = body['channel'] == 'sms' ? 'sms' : 'whatsapp';
      return http.Response(jsonEncode(<String, dynamic>{'sent': true, 'channel': channel, 'code_length': 6}), 200);
    }
    return http.Response('{"error":{"code":"not_found","message":"Not found."}}', 404);
  }
}

/// _services builds signed-out services over [server] with [check].
HlServices _services(_Server server, AppCheck check) {
  final TokenStore tokens = TokenStore(app: 'customer', box: MemorySecretBox());
  const HlConfig config = HlConfig(app: HlApp.customer, apiBase: 'http://test', appVersion: '1.0.0');
  final HlApi api = HlApi(config: config, tokens: tokens, httpClient: MockClient(server.handle));
  return HlServices(config: config, tokens: tokens, api: api, cache: MemoryCache(), tier: DeviceTier.mid, appCheck: check, liveUpdates: false);
}

void main() {
  test('Android sends the statement for the one-time number; SMS only when asked', () async {
    final _Server server = _Server();
    final HlServices s = _services(server, const _FakeCheck('android', 'statement-1'));
    final OtpSent first = await s.sendOtp('+919876543210');
    expect(first.channel, 'whatsapp');
    expect(first.codeLength, 6);
    expect(server.sends.last['platform'], 'android');
    expect(server.sends.last['nonce'], 'n-123');
    expect(server.sends.last['integrity_token'], 'statement-1');
    expect(server.sends.last.containsKey('channel'), isFalse);
    final OtpSent sms = await s.sendOtp('+919876543210', bySms: true);
    expect(sms.channel, 'sms');
    expect(server.sends.last['channel'], 'sms');
    expect(server.nonces, 2, reason: 'each request gets a fresh one-time number');
  });

  test('without a statement (no Play services) the request goes without one', () async {
    final _Server server = _Server();
    await _services(server, const _FakeCheck('android', null)).sendOtp('+919876543210');
    expect(server.sends.last.containsKey('integrity_token'), isFalse);
    expect(server.sends.last.containsKey('nonce'), isFalse);
  });

  test('an iPhone asks for no one-time number and sends no statement', () async {
    final _Server server = _Server();
    await _services(server, const _FakeCheck('ios', 'never-used')).sendOtp('+919876543210');
    expect(server.nonces, 0);
    expect(server.sends.last['platform'], 'ios');
    expect(server.sends.last.containsKey('integrity_token'), isFalse);
  });

  testWidgets('the screen says the code went on WhatsApp and offers SMS after the wait', (WidgetTester tester) async {
    final _Server server = _Server();
    final HlServices s = _services(server, const _FakeCheck('ios', null));
    final HlThemeData data = HlThemeData(tokens: builtInTokens, isNight: false, tier: DeviceTier.mid, reduceMotion: true);
    await tester.binding.setSurfaceSize(const Size(390, 1200));
    await tester.pumpWidget(MaterialApp(theme: data.material(), home: HlTheme(data: data, child: SignInScreen(services: s, onSignedIn: (_) {}))));
    await tester.enterText(find.byType(TextField), '9876543210');
    await tester.pump();
    await tester.tap(find.text('Send code'));
    await tester.pump();
    await tester.pump();
    expect(find.text('Sent on WhatsApp to +91 9876543210'), findsOneWidget);
    expect(find.text('Send by SMS in 30s'), findsOneWidget);
    // After the cool-down the SMS button works and asks for SMS.
    for (int i = 0; i < 31; i++) {
      await tester.pump(const Duration(seconds: 1));
    }
    await tester.tap(find.text('Send by SMS instead'));
    await tester.pump();
    await tester.pump();
    expect(server.sends.last['channel'], 'sms');
    expect(find.text('Sent by SMS to +91 9876543210'), findsOneWidget);
    expect(find.text('Send by SMS instead'), findsNothing);
    await tester.binding.setSurfaceSize(null);
  });
}
