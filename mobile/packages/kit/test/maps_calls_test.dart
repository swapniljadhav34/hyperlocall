// Tests for S2: the road-shape decoder, the cached map style (fast first, quiet refresh, 404 =
// no map), and the in-app call signalling (both sides, held candidates, decline, ring timeout,
// and that a call never carries a phone number).

import 'dart:async';
import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:hl_kit/hl_kit.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';

/// _api builds a signed-in client over a fake server.
Future<HlApi> _api(MockClientHandler handler) async {
  final TokenStore tokens = TokenStore(app: 'customer', box: MemorySecretBox());
  await tokens.savePair(<String, dynamic>{'access_token': 'a', 'refresh_token': 'r'});
  return HlApi(config: const HlConfig(app: HlApp.customer, apiBase: 'http://test', appVersion: '1.0.0'), tokens: tokens, httpClient: MockClient(handler));
}

/// _FakePeer records what the session asked of the audio connection.
class _FakePeer extends CallPeer {
  /// calls lists the methods used, in order.
  final List<String> calls = <String>[];

  /// added are the candidates added.
  final List<Map<String, dynamic>> added = <Map<String, dynamic>>[];

  /// ice are the ICE servers given to open.
  List<Map<String, dynamic>> ice = <Map<String, dynamic>>[];

  @override
  Future<void> open(List<Map<String, dynamic>> iceServers) async {
    ice = iceServers;
    calls.add('open');
  }

  @override
  Future<Map<String, dynamic>> offer() async {
    calls.add('offer');
    return <String, dynamic>{'sdp': 'v=0 offer', 'type': 'offer'};
  }

  @override
  Future<Map<String, dynamic>> answer(Map<String, dynamic> offer) async {
    calls.add('answer:${offer['type']}');
    return <String, dynamic>{'sdp': 'v=0 answer', 'type': 'answer'};
  }

  @override
  Future<void> accept(Map<String, dynamic> answer) async => calls.add('accept:${answer['type']}');

  @override
  Future<void> addIce(Map<String, dynamic> candidate) async => added.add(candidate);

  @override
  Future<void> setMuted(bool muted) async => calls.add('muted:$muted');

  @override
  Future<void> setSpeaker(bool on) async => calls.add('speaker:$on');

  @override
  Future<void> close() async => calls.add('close');
}

/// _Wire is a fake live connection: events pushed to a channel reach its listeners.
class _Wire {
  /// _controllers are the channels being listened to.
  final Map<String, StreamController<LiveEvent>> _controllers = <String, StreamController<LiveEvent>>{};

  /// watch listens to a channel.
  Stream<LiveEvent> watch(String channel) => _controllers.putIfAbsent(channel, StreamController<LiveEvent>.broadcast).stream;

  /// signal sends a call message from [from].
  void signal(String callId, String from, String type, [Map<String, dynamic> payload = const <String, dynamic>{}]) {
    _controllers['call:$callId']?.add(LiveEvent(
        channel: 'call:$callId', type: 'call.signal', data: <String, dynamic>{'from': from, 'type': type, 'payload': payload}, at: DateTime.now()));
  }
}

/// _settle lets the queued futures run.
Future<void> _settle() => Future<void>.delayed(const Duration(milliseconds: 10));

void main() {
  test('decodePolyline reads OSRM shapes and survives a broken end', () {
    // Google's documented example.
    final List<LatLng> pts = decodePolyline('_p~iF~ps|U_ulLnnqC_mqNvxq`@');
    expect(pts.length, 3);
    expect(pts[0].latitude, closeTo(38.5, 1e-5));
    expect(pts[0].longitude, closeTo(-120.2, 1e-5));
    expect(pts[2].latitude, closeTo(43.252, 1e-5));
    expect(pts[2].longitude, closeTo(-126.453, 1e-5));
    expect(decodePolyline(''), isEmpty);
    expect(decodePolyline('_p~iF~ps|U_ulL').length, 1); // cut off mid-point: keeps what was whole
  });

  test('map style: kept copy first, quiet refresh with the tag, 404 forgets it', () async {
    int calls = 0;
    String? sentTag;
    int status = 200;
    final HlApi api = await _api((http.Request r) async {
      calls++;
      expect(r.url.path, '/v1/map/style');
      expect(r.url.queryParameters['theme'], 'dark');
      sentTag = r.headers['If-None-Match'];
      if (status == 404) {
        return http.Response('{"error":{"code":"not_found","message":"The map is not set up yet."}}', 404);
      }
      return http.Response(jsonEncode(<String, dynamic>{'version': 8, 'sources': <String, dynamic>{}}), 200, headers: <String, String>{'etag': '"v1"'});
    });
    final MemoryCache cache = MemoryCache();
    final String? first = await MapStyleRepo(api: api, cache: cache).style('dark');
    expect(jsonDecode(first!)['version'], 8);
    expect(calls, 1);

    // A new run: the kept style comes back at once, and the refresh sends the tag.
    final String? again = await MapStyleRepo(api: api, cache: cache).style('dark');
    expect(again, first);
    await _settle();
    expect(sentTag, '"v1"');

    // The owner turns the map off: the next run finds nothing, and screens draw the route view.
    status = 404;
    await MapStyleRepo(api: api, cache: cache).style('dark'); // kept copy, refresh learns of the 404
    await _settle();
    expect(await MapStyleRepo(api: api, cache: cache).style('dark'), isNull);
  });

  test('a call: caller and callee signal in order, hold early candidates, and never send numbers', () async {
    final List<Map<String, dynamic>> sent = <Map<String, dynamic>>[];
    final HlApi api = await _api((http.Request r) async {
      if (r.url.path == '/v1/calls') {
        expect(jsonDecode(r.body), <String, dynamic>{'order_id': 'o1', 'to': 'pilot'});
        return http.Response(
            jsonEncode(<String, dynamic>{
              'call_id': 'c1',
              'channel': 'call:c1',
              'ice_servers': <Map<String, dynamic>>[
                <String, dynamic>{'urls': <String>['turn:t:3478'], 'username': 'u', 'credential': 'p'}
              ]
            }),
            201);
      }
      if (r.url.path == '/v1/calls/c1/ice') {
        return http.Response(jsonEncode(<String, dynamic>{'ice_servers': <Map<String, dynamic>>[], 'channel': 'call:c1'}), 200);
      }
      if (r.url.path == '/v1/calls/c1/signal') {
        sent.add(jsonDecode(r.body) as Map<String, dynamic>);
        return http.Response('', 204);
      }
      return http.Response('{}', 404);
    });
    final _Wire wire = _Wire();

    // The customer calls the rider.
    final _FakePeer callerPeer = _FakePeer();
    final CallSession caller = await CallSession.dial(api: api, watch: wire.watch, peer: callerPeer, me: 'customer', orderId: 'o1', to: 'pilot');
    expect(caller.phase, CallPhase.ringingOut);

    // The rider's phone rings and answers.
    final _FakePeer calleePeer = _FakePeer();
    final CallSession callee = CallSession.incoming(
        api: api, watch: wire.watch, peer: calleePeer, me: 'pilot', ring: <String, dynamic>{'call_id': 'c1', 'order_id': 'o1', 'from': 'customer'});
    expect(callee.phase, CallPhase.ringingIn);
    await callee.accept();
    expect(callee.phase, CallPhase.connecting);
    expect(sent.last['type'], 'accept');

    // The relay: the server echoes each message to both sides.
    wire.signal('c1', 'pilot', 'accept');
    await _settle();
    expect(caller.phase, CallPhase.connecting);
    expect(callerPeer.ice.single['credential'], 'p');
    expect(callerPeer.calls, <String>['open', 'offer']);
    expect(sent.last['type'], 'offer');

    // A candidate before the offer is held, then added once the offer is applied.
    wire.signal('c1', 'customer', 'ice', <String, dynamic>{'candidate': 'cand-1', 'sdpMid': '0', 'sdpMLineIndex': 0});
    await _settle();
    expect(calleePeer.added, isEmpty);
    wire.signal('c1', 'customer', 'offer', sent.last['payload'] as Map<String, dynamic>);
    await _settle();
    expect(calleePeer.calls, contains('answer:offer'));
    expect(calleePeer.added.single['candidate'], 'cand-1');
    expect(sent.last['type'], 'answer');

    wire.signal('c1', 'pilot', 'answer', sent.last['payload'] as Map<String, dynamic>);
    await _settle();
    expect(callerPeer.calls, contains('accept:answer'));

    // Audio connects; mute works; the caller hangs up and the rider's side ends too.
    callerPeer.onLink!(true);
    expect(caller.phase, CallPhase.live);
    expect(caller.liveSince, isNotNull);
    await caller.toggleMute();
    expect(callerPeer.calls, contains('muted:true'));
    await caller.hangUp();
    expect(caller.phase, CallPhase.ended);
    expect(caller.endReason, CallEnd.hungUp);
    expect(callerPeer.calls.last, 'close');
    wire.signal('c1', 'customer', 'hangup');
    await _settle();
    expect(callee.phase, CallPhase.ended);
    expect(calleePeer.calls.last, 'close');

    // Nothing sent ever holds a phone number.
    expect(jsonEncode(sent).contains('+91'), isFalse);
    caller.dispose();
    callee.dispose();
  });

  test('a declined call and an unanswered call end with the right words', () async {
    final List<String> types = <String>[];
    final HlApi api = await _api((http.Request r) async {
      if (r.url.path == '/v1/calls') {
        return http.Response(jsonEncode(<String, dynamic>{'call_id': 'c2', 'channel': 'call:c2', 'ice_servers': <Object>[]}), 201);
      }
      types.add(asString((jsonDecode(r.body) as Map<String, dynamic>)['type']));
      return http.Response('', 204);
    });
    final _Wire wire = _Wire();
    final CallSession a = await CallSession.dial(api: api, watch: wire.watch, peer: _FakePeer(), me: 'customer', orderId: 'o1', to: 'pilot');
    wire.signal('c2', 'pilot', 'decline');
    await _settle();
    expect(a.endReason, CallEnd.declined);
    expect(callEndWords(a.endReason), contains('Busy'));

    final CallSession b = await CallSession.dial(
        api: api, watch: wire.watch, peer: _FakePeer(), me: 'customer', orderId: 'o1', to: 'pilot', ringFor: const Duration(milliseconds: 20));
    await Future<void>.delayed(const Duration(milliseconds: 60));
    expect(b.endReason, CallEnd.noAnswer);
    expect(types, contains('hangup')); // the server marks it missed for the rider
    a.dispose();
    b.dispose();
  });

  test('a call the server refuses shows the server reason, not a call screen', () async {
    final HlApi api = await _api((http.Request r) async =>
        http.Response('{"error":{"code":"call_not_available","message":"Calls are available only while the order is on its way."}}', 409));
    expect(
        () => CallSession.dial(api: api, watch: _Wire().watch, peer: _FakePeer(), me: 'customer', orderId: 'o1', to: 'pilot'),
        throwsA(isA<ApiError>().having((ApiError e) => e.code, 'code', 'call_not_available')));
  });
}
