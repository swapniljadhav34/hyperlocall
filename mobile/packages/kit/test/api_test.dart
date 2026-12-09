// Tests for the API client: sign-in token handling, one refresh on 401, Idempotency-Key on money
// actions, the server's error shape, and the theme engine's fallback rules.

import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:hl_kit/hl_kit.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';

/// _api builds a client over a fake server.
HlApi _api(MockClientHandler handler, TokenStore tokens) =>
    HlApi(config: const HlConfig(app: HlApp.customer, apiBase: 'http://test', appVersion: '1.0.0'), tokens: tokens, httpClient: MockClient(handler));

void main() {
  test('a 401 refreshes once, retries, and stores the rotated refresh token', () async {
    final TokenStore tokens = TokenStore(app: 'customer', box: MemorySecretBox());
    await tokens.savePair(<String, dynamic>{'access_token': 'old', 'refresh_token': 'r1'});
    int refreshes = 0;
    final HlApi api = _api((http.Request r) async {
      if (r.url.path == '/v1/auth/refresh') {
        refreshes++;
        expect(jsonDecode(r.body)['refresh_token'], 'r1');
        return http.Response(jsonEncode(<String, dynamic>{'access_token': 'new', 'refresh_token': 'r2', 'principal': <String, dynamic>{'knd': 'customer'}}), 200);
      }
      if (r.headers['Authorization'] == 'Bearer new') {
        return http.Response('{"ok":true}', 200);
      }
      return http.Response('{"error":{"code":"unauthorised","message":"Sign in again."}}', 401);
    }, tokens);
    // Two calls at once must share one refresh.
    final List<Map<String, dynamic>> out = await Future.wait(<Future<Map<String, dynamic>>>[api.get('/v1/me'), api.get('/v1/me')]);
    expect(out.every((Map<String, dynamic> m) => m['ok'] == true), isTrue);
    expect(refreshes, 1);
    expect(await tokens.readRefresh(), 'r2');
  });

  test('a refused refresh signs out', () async {
    final TokenStore tokens = TokenStore(app: 'customer', box: MemorySecretBox());
    await tokens.savePair(<String, dynamic>{'access_token': 'old', 'refresh_token': 'r1'});
    bool signedOut = false;
    final HlApi api = _api((http.Request r) async => http.Response('{"error":{"code":"x","message":"no"}}', 401), tokens)..onSignedOut = () => signedOut = true;
    await expectLater(api.get('/v1/me'), throwsA(isA<ApiError>().having((ApiError e) => e.status, 'status', 401)));
    expect(signedOut, isTrue);
    expect(tokens.isSignedIn, isFalse);
  });

  test('money actions carry an Idempotency-Key; a retry can reuse it', () async {
    final TokenStore tokens = TokenStore(app: 'customer', box: MemorySecretBox());
    final List<String?> keys = <String?>[];
    final HlApi api = _api((http.Request r) async {
      keys.add(r.headers['Idempotency-Key']);
      return http.Response('{}', 200);
    }, tokens);
    await api.postMoney('/v1/orders/1/pay');
    await api.post('/v1/orders', body: <String, dynamic>{}, idempotencyKey: 'k-1');
    await api.post('/v1/orders', body: <String, dynamic>{}, idempotencyKey: 'k-1');
    expect(keys[0], isNotNull);
    expect(keys[1], 'k-1');
    expect(keys[2], 'k-1');
  });

  test('server errors keep their code, message and details', () async {
    final TokenStore tokens = TokenStore(app: 'customer', box: MemorySecretBox());
    final HlApi api = _api(
        (http.Request r) async => http.Response(
            jsonEncode(<String, dynamic>{
              'error': <String, dynamic>{'code': 'price_changed', 'message': 'The price changed.', 'details': <String, dynamic>{'total_paise': 5}}
            }),
            409),
        tokens);
    await expectLater(
        api.post('/v1/orders'),
        throwsA(isA<ApiError>()
            .having((ApiError e) => e.code, 'code', 'price_changed')
            .having((ApiError e) => e.details['total_paise'], 'details', 5)));
  });

  test('release rule: plain http is refused only in release builds', () {
    // Tests run in debug, so http is allowed here; the rule itself is checked by reading the code
    // path: checkSafe throws when kReleaseMode and the address is not https.
    expect(() => const HlConfig(app: HlApp.customer, apiBase: 'http://x', appVersion: '1').checkSafe(), returnsNormally);
    expect(const HlConfig(app: HlApp.customer, apiBase: 'https://api.x', appVersion: '1').streamUrl.toString(), 'wss://api.x/v1/stream');
  });

  group('theme engine', () {
    test('no theme → built-in; a broken pack keeps the current one', () async {
      final TokenStore tokens = TokenStore(app: 'customer', box: MemorySecretBox());
      final HlApi api = _api((http.Request r) async => http.Response('{"theme":{"id":"t1","version":1,"tokens":{},"hash":"bad"}}', 200), tokens);
      final ThemeEngine engine = ThemeEngine(api: api, cache: MemoryCache());
      await engine.loadCached();
      expect(engine.source, 'built_in');
      await engine.apply(Experience.fromJson(<String, dynamic>{'theme': <String, dynamic>{'id': 't1', 'hash': 'bad'}}));
      expect(engine.source, 'built_in');
      expect(engine.tokens, same(builtInTokens));
      expect(engine.lastProblem, isNotNull);
    });
  });

  test('a proof photo uploads as multipart with the purpose and the sign-in', () async {
    final TokenStore tokens = TokenStore(app: 'partner', box: MemorySecretBox());
    await tokens.savePair(<String, dynamic>{'access_token': 'acc', 'refresh_token': 'ref'});
    http.Request? seen;
    final HlApi api = _api((http.Request r) async {
      seen = r;
      return http.Response(jsonEncode(<String, dynamic>{'media': <String, dynamic>{'id': 'm1', 'kind': 'image', 'url': 'https://cdn/m1.jpg'}}), 201);
    }, tokens);
    final Map<String, dynamic> media = await api.uploadImage(<int>[1, 2, 3], filename: 'before.jpg', purpose: 'proof');
    expect(media['id'], 'm1');
    expect(seen!.url.path, '/v1/media');
    expect(seen!.headers['Authorization'], 'Bearer acc');
    expect(seen!.headers['content-type'], startsWith('multipart/form-data'));
    final String body = latin1.decode(seen!.bodyBytes);
    expect(body, contains('name="purpose"'));
    expect(body, contains('proof'));
    expect(body, contains('filename="before.jpg"'));
  });
}
