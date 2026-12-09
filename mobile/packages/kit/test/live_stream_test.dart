// LiveStream catch-up: after a dropped socket the app resubscribes with the last event id it saw, so
// the server replays what was missed; a "resync" answer (or nothing to catch up from) tells the
// listeners to read their data again.

import 'dart:async';
import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:hl_kit/hl_kit.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:web_socket_channel/web_socket_channel.dart';

/// _FakeSink records what the app sends.
class _FakeSink implements WebSocketSink {
  /// sent are the decoded messages, in order.
  final List<Map<String, dynamic>> sent = <Map<String, dynamic>>[];

  @override
  void add(Object? data) => sent.add(jsonDecode(data! as String) as Map<String, dynamic>);

  @override
  Future<void> close([int? closeCode, String? closeReason]) async {}

  @override
  dynamic noSuchMethod(Invocation invocation) => null;
}

/// _FakeSocket is one connection the server side of the test controls.
class _FakeSocket implements WebSocketChannel {
  /// incoming is what the "server" sends.
  final StreamController<Object?> incoming = StreamController<Object?>();

  @override
  final _FakeSink sink = _FakeSink();

  @override
  Stream<Object?> get stream => incoming.stream;

  /// send pushes one server message.
  void send(Map<String, dynamic> m) => incoming.add(jsonEncode(m));

  @override
  dynamic noSuchMethod(Invocation invocation) => null;
}

void main() {
  test('a reconnect catches up from the last event id; resync asks listeners to refetch', () async {
    final TokenStore tokens = TokenStore(app: 'pilot', box: MemorySecretBox());
    await tokens.savePair(<String, dynamic>{'access_token': 'acc', 'refresh_token': 'ref'});
    final HlApi api = HlApi(
      config: const HlConfig(app: HlApp.pilot, apiBase: 'http://test', appVersion: '1.0.0'),
      tokens: tokens,
      httpClient: MockClient((http.Request r) async => http.Response('{}', 200)),
    );
    final List<_FakeSocket> sockets = <_FakeSocket>[];
    final LiveStream live = LiveStream(api, connector: (Uri _) {
      final _FakeSocket s = _FakeSocket();
      sockets.add(s);
      return s;
    });
    final List<LiveEvent> got = <LiveEvent>[];
    final StreamSubscription<LiveEvent> sub = live.watch('pilot:p1').listen(got.add);
    await Future<void>.delayed(Duration.zero);

    // First connection: auth, then a plain subscribe (nothing seen yet).
    expect(sockets.length, 1);
    expect(sockets[0].sink.sent.map((Map<String, dynamic> m) => m['type']), <String>['auth', 'subscribe']);
    expect(sockets[0].sink.sent[1].containsKey('after'), isFalse);
    sockets[0].send(<String, dynamic>{'type': 'subscribed', 'channel': 'pilot:p1'});
    sockets[0].send(<String, dynamic>{'id': 41, 'channel': 'pilot:p1', 'type': 'offer.new', 'data': <String, dynamic>{}});
    await Future<void>.delayed(Duration.zero);
    expect(got.map((LiveEvent e) => e.type), <String>['offer.new']);

    // The socket drops; the reconnect resubscribes with after = 41.
    await sockets[0].incoming.close();
    await Future<void>.delayed(const Duration(milliseconds: 2200)); // first reconnect waits 1–2 s
    expect(sockets.length, 2);
    final Map<String, dynamic> again = sockets[1].sink.sent.firstWhere((Map<String, dynamic> m) => m['type'] == 'subscribe');
    expect(again['after'], 41);
    sockets[1].send(<String, dynamic>{'type': 'subscribed', 'channel': 'pilot:p1'});
    sockets[1].send(<String, dynamic>{'id': 42, 'channel': 'pilot:p1', 'type': 'order.status', 'data': <String, dynamic>{}});
    await Future<void>.delayed(Duration.zero);
    expect(got.map((LiveEvent e) => e.type), <String>['offer.new', 'order.status']);

    // The server could not replay everything: listeners are told to read again.
    sockets[1].send(<String, dynamic>{'type': 'resync', 'channel': 'pilot:p1'});
    await Future<void>.delayed(Duration.zero);
    expect(got.last.type, LiveEvent.resync);

    await sub.cancel();
    await live.close();
  });

  test('a reconnect with no event to catch up from also asks listeners to refetch', () async {
    final TokenStore tokens = TokenStore(app: 'pilot', box: MemorySecretBox());
    await tokens.savePair(<String, dynamic>{'access_token': 'acc', 'refresh_token': 'ref'});
    final HlApi api = HlApi(
      config: const HlConfig(app: HlApp.pilot, apiBase: 'http://test', appVersion: '1.0.0'),
      tokens: tokens,
      httpClient: MockClient((http.Request r) async => http.Response('{}', 200)),
    );
    final List<_FakeSocket> sockets = <_FakeSocket>[];
    final LiveStream live = LiveStream(api, connector: (Uri _) {
      final _FakeSocket s = _FakeSocket();
      sockets.add(s);
      return s;
    });
    final List<LiveEvent> got = <LiveEvent>[];
    final StreamSubscription<LiveEvent> sub = live.watch('order:o1').listen(got.add);
    await Future<void>.delayed(Duration.zero);
    sockets[0].send(<String, dynamic>{'type': 'subscribed', 'channel': 'order:o1'});
    await Future<void>.delayed(Duration.zero);
    expect(got, isEmpty, reason: 'the first subscription is not a resync');
    await sockets[0].incoming.close();
    await Future<void>.delayed(const Duration(milliseconds: 2200)); // first reconnect waits 1–2 s
    sockets[1].send(<String, dynamic>{'type': 'subscribed', 'channel': 'order:o1'});
    await Future<void>.delayed(Duration.zero);
    expect(got.map((LiveEvent e) => e.type), <String>[LiveEvent.resync]);
    await sub.cancel();
    await live.close();
  });
}
