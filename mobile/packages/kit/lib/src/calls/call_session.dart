// CallSession: one in-app voice call between the people of a live order (server/internal/delivery/
// calls.go). No phone number is ever shown or sent. Signalling runs over our own server:
//
//   caller                                    callee
//   POST /v1/calls ─► rings "user:/pilot:/store:" (and a push)
//   joins "call:<id>"                         joins "call:<id>" while ringing
//                                             taps Answer: GET .../ice, opens the mic, sends "accept"
//   on "accept": opens the mic, sends "offer" ─► on "offer": sends "answer"
//   on "answer"                  ◄─ "ice" both ways ─►
//   audio connects: the timer starts. "decline" or "hangup" from either side ends the call.
//
// The other side's candidates that arrive before its offer/answer are held and added afterwards.
// Every event on "call:<id>" comes back to its sender too, so only the other side's are used.

import 'dart:async';

import 'package:flutter/foundation.dart';

import '../api/api_client.dart';
import '../api/live_stream.dart';
import 'call_peer.dart';

/// CallPhase is where a call is.
enum CallPhase {
  /// ringingOut: we are calling; the other phone is ringing.
  ringingOut,

  /// ringingIn: someone is calling us.
  ringingIn,

  /// connecting: answered; the audio is being set up.
  connecting,

  /// live: talking.
  live,

  /// ended: over (see [CallSession.endReason]).
  ended,
}

/// CallEnd says why a call ended, for the words on the call screen.
enum CallEnd {
  /// hungUp: one side hung up after talking.
  hungUp,

  /// declined: the other side said no.
  declined,

  /// noAnswer: nobody answered in time.
  noAnswer,

  /// missed: the caller gave up before we answered.
  missed,

  /// failed: the audio could not connect (network), or the server refused.
  failed,

  /// unavailable: calls are not possible now (the order is no longer on its way).
  unavailable,
}

/// WatchChannel listens to a live channel (LiveStream.watch, or a fake in tests).
typedef WatchChannel = Stream<LiveEvent> Function(String channel);

/// CallSession runs one call and tells the screen when anything changes.
class CallSession extends ChangeNotifier {
  CallSession._({
    required this.api,
    required this.peer,
    required this.me,
    required this.other,
    required this.orderId,
    required this.callId,
    required this._phase,
    this.ringFor = const Duration(seconds: 45),
    this.connectFor = const Duration(seconds: 30),
  });

  /// api sends the signalling messages.
  final HlApi api;

  /// peer is the audio connection.
  final CallPeer peer;

  /// me is our role on the order: "customer", "pilot" or "store".
  final String me;

  /// other is the other person's role.
  final String other;

  /// orderId is the order the call is about.
  final String orderId;

  /// callId is the server's call id.
  final String callId;

  /// ringFor is how long a call rings before it gives up.
  final Duration ringFor;

  /// connectFor is how long the audio may take to connect after answering.
  final Duration connectFor;

  /// _phase is the current phase.
  CallPhase _phase;

  /// phase is where the call is.
  CallPhase get phase => _phase;

  /// endReason is why the call ended (null until it does).
  CallEnd? endReason;

  /// liveSince is when the audio connected (for the timer).
  DateTime? liveSince;

  /// muted is true while our microphone is off.
  bool muted = false;

  /// speaker is true while the sound goes to the loudspeaker.
  bool speaker = false;

  /// _iceServers are the TURN/STUN servers with this call's credentials.
  List<Map<String, dynamic>> _iceServers = <Map<String, dynamic>>[];

  /// _events is our subscription to `call:<id>`.
  StreamSubscription<LiveEvent>? _events;

  /// _timer ends a call that rings or connects for too long.
  Timer? _timer;

  /// _remoteSet is true once the other side's offer/answer is applied (candidates can be added).
  bool _remoteSet = false;

  /// _heldIce are candidates that arrived before that.
  final List<Map<String, dynamic>> _heldIce = <Map<String, dynamic>>[];

  /// _peerOpen is true once the microphone and connection are prepared.
  bool _peerOpen = false;

  /// dial calls [to] ("pilot", "customer" or "store") about an order. Throws the server's ApiError
  /// when the call cannot be made (for example the order is no longer on its way).
  static Future<CallSession> dial({
    required HlApi api,
    required WatchChannel watch,
    required CallPeer peer,
    required String me,
    required String orderId,
    required String to,
    Duration ringFor = const Duration(seconds: 45),
    Duration connectFor = const Duration(seconds: 30),
  }) async {
    final Map<String, dynamic> out = await api.post('/v1/calls', body: <String, dynamic>{'order_id': orderId, 'to': to});
    final CallSession s = CallSession._(
        api: api, peer: peer, me: me, other: to, orderId: orderId, callId: asString(out['call_id']), phase: CallPhase.ringingOut, ringFor: ringFor, connectFor: connectFor);
    s._iceServers = asMapList(out['ice_servers']);
    s._listen(watch, asString(out['channel'], 'call:${s.callId}'));
    return s;
  }

  /// incoming is a call ringing on our phone ("call.incoming": {call_id, order_id, from}).
  factory CallSession.incoming({
    required HlApi api,
    required WatchChannel watch,
    required CallPeer peer,
    required String me,
    required Map<String, dynamic> ring,
    Duration ringFor = const Duration(seconds: 45),
    Duration connectFor = const Duration(seconds: 30),
  }) {
    final CallSession s = CallSession._(
        api: api,
        peer: peer,
        me: me,
        other: asString(ring['from']),
        orderId: asString(ring['order_id']),
        callId: asString(ring['call_id']),
        phase: CallPhase.ringingIn,
        ringFor: ringFor,
        connectFor: connectFor);
    // Listen while ringing, so a caller who gives up stops our ringing at once.
    s._listen(watch, 'call:${s.callId}');
    return s;
  }

  /// _listen joins the call's channel and starts the ring timer.
  void _listen(WatchChannel watch, String channel) {
    _events = watch(channel).listen(_onEvent);
    _timer = Timer(ringFor, () => _finish(_phase == CallPhase.ringingOut ? CallEnd.noAnswer : CallEnd.missed, tell: _phase == CallPhase.ringingOut));
  }

  /// _onEvent handles one message from the other side.
  Future<void> _onEvent(LiveEvent e) async {
    if (e.type != 'call.signal' || _phase == CallPhase.ended) {
      return;
    }
    final Map<String, dynamic> d = e.data;
    if (asString(d['from']) == me) {
      return; // our own message, echoed back
    }
    final Map<String, dynamic> payload = asMap(d['payload']);
    try {
      switch (asString(d['type'])) {
        case 'accept':
          if (_phase == CallPhase.ringingOut) {
            _setPhase(CallPhase.connecting);
            _restartTimer(connectFor);
            await _openPeer();
            await _send('offer', await peer.offer());
          }
        case 'offer':
          if (_phase == CallPhase.connecting) {
            final Map<String, dynamic> answer = await peer.answer(payload);
            await _remoteReady();
            await _send('answer', answer);
          }
        case 'answer':
          if (_phase == CallPhase.connecting) {
            await peer.accept(payload);
            await _remoteReady();
          }
        case 'ice':
          if (_remoteSet) {
            await peer.addIce(payload);
          } else {
            _heldIce.add(payload);
          }
        case 'decline':
          await _finish(CallEnd.declined, tell: false);
        case 'hangup':
          await _finish(_phase == CallPhase.ringingIn ? CallEnd.missed : CallEnd.hungUp, tell: false);
      }
    } on Object {
      await _finish(CallEnd.failed, tell: true);
    }
  }

  /// _remoteReady adds the candidates held back until the other side's description was set.
  Future<void> _remoteReady() async {
    _remoteSet = true;
    final List<Map<String, dynamic>> held = List<Map<String, dynamic>>.of(_heldIce);
    _heldIce.clear();
    for (final Map<String, dynamic> c in held) {
      await peer.addIce(c);
    }
  }

  /// _openPeer opens the microphone and the connection once.
  Future<void> _openPeer() async {
    if (_peerOpen) {
      return;
    }
    _peerOpen = true;
    peer.onIce = (Map<String, dynamic> c) => _send('ice', c);
    peer.onLink = (bool connected) {
      if (connected && _phase == CallPhase.connecting) {
        _timer?.cancel();
        liveSince = DateTime.now();
        _setPhase(CallPhase.live);
      } else if (!connected && _phase != CallPhase.ended) {
        _finish(CallEnd.failed, tell: true);
      }
    };
    await peer.open(_iceServers);
  }

  /// accept answers a ringing call.
  Future<void> accept() async {
    if (_phase != CallPhase.ringingIn) {
      return;
    }
    _setPhase(CallPhase.connecting);
    _restartTimer(connectFor);
    try {
      final Map<String, dynamic> ice = await api.get('/v1/calls/${Uri.encodeComponent(callId)}/ice');
      _iceServers = asMapList(ice['ice_servers']);
      await _openPeer();
      await _send('accept', const <String, dynamic>{});
    } on ApiError catch (e) {
      await _finish(e.code == 'call_over' ? CallEnd.missed : CallEnd.failed, tell: false);
    } on Object {
      await _finish(CallEnd.failed, tell: true);
    }
  }

  /// decline says no to a ringing call.
  Future<void> decline() async {
    if (_phase != CallPhase.ringingIn) {
      return;
    }
    await _send('decline', const <String, dynamic>{});
    await _finish(CallEnd.declined, tell: false);
  }

  /// hangUp ends the call from our side.
  Future<void> hangUp() => _finish(_phase == CallPhase.live ? CallEnd.hungUp : CallEnd.noAnswer, tell: true);

  /// toggleMute turns our microphone off or on.
  Future<void> toggleMute() async {
    muted = !muted;
    _tell();
    await peer.setMuted(muted);
  }

  /// toggleSpeaker switches between loudspeaker and earpiece.
  Future<void> toggleSpeaker() async {
    speaker = !speaker;
    _tell();
    await peer.setSpeaker(speaker);
  }

  /// _send relays one message to the other side. A "call over" answer ends the call here too.
  Future<void> _send(String type, Map<String, dynamic> payload) async {
    if (_phase == CallPhase.ended && type != 'hangup' && type != 'decline') {
      return;
    }
    try {
      await api.post('/v1/calls/${Uri.encodeComponent(callId)}/signal', body: <String, dynamic>{'type': type, 'payload': payload});
    } on ApiError catch (e) {
      if (type != 'hangup' && type != 'decline') {
        await _finish(e.status == 409 ? CallEnd.unavailable : CallEnd.failed, tell: false);
      }
    }
  }

  /// _finish ends the call once: stops the timers and the audio, and tells the other side when
  /// [tell] is true.
  Future<void> _finish(CallEnd why, {required bool tell}) async {
    if (_phase == CallPhase.ended) {
      return;
    }
    endReason = why;
    _setPhase(CallPhase.ended);
    _timer?.cancel();
    if (tell) {
      await _send('hangup', const <String, dynamic>{});
    }
    await _events?.cancel();
    _events = null;
    await peer.close();
  }

  /// _restartTimer starts a fresh time limit for the current phase.
  void _restartTimer(Duration d) {
    _timer?.cancel();
    _timer = Timer(d, () => _finish(CallEnd.failed, tell: true));
  }

  /// _setPhase changes the phase and tells the screen.
  void _setPhase(CallPhase p) {
    _phase = p;
    _tell();
  }

  /// _disposed is true once the screen let go of the session (late network answers are ignored).
  bool _disposed = false;

  /// _tell notifies the screen unless it is gone.
  void _tell() {
    if (!_disposed) {
      notifyListeners();
    }
  }

  @override
  void dispose() {
    _disposed = true;
    _timer?.cancel();
    _events?.cancel();
    if (_phase != CallPhase.ended) {
      // The screen went away mid-call (app closed): end it properly.
      _phase = CallPhase.ended;
      endReason = CallEnd.hungUp;
      unawaited(api.post('/v1/calls/${Uri.encodeComponent(callId)}/signal', body: const <String, dynamic>{'type': 'hangup', 'payload': <String, dynamic>{}}).then((_) {}, onError: (Object _) {}));
      unawaited(peer.close());
    }
    super.dispose();
  }
}
