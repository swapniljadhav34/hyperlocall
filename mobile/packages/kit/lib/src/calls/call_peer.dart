// CallPeer is the audio connection of an in-app call, behind a small interface so the signalling
// (CallSession) can be tested without a phone. WebRtcCallPeer is the real one (flutter_webrtc): audio
// only, media through our TURN server when phones cannot reach each other directly.

import 'package:flutter_webrtc/flutter_webrtc.dart';

/// CallPeer is one side of a call's audio connection.
abstract class CallPeer {
  /// onIce receives each local network candidate to send to the other side.
  void Function(Map<String, dynamic> candidate)? onIce;

  /// onLink is told when the audio connects (true) or is lost for good (false).
  void Function(bool connected)? onLink;

  /// open asks for the microphone and prepares the connection with the call's ICE servers.
  Future<void> open(List<Map<String, dynamic>> iceServers);

  /// offer makes the caller's offer ({"sdp","type"}).
  Future<Map<String, dynamic>> offer();

  /// answer takes the caller's offer and makes the answer.
  Future<Map<String, dynamic>> answer(Map<String, dynamic> offer);

  /// accept takes the callee's answer.
  Future<void> accept(Map<String, dynamic> answer);

  /// addIce adds one of the other side's candidates.
  Future<void> addIce(Map<String, dynamic> candidate);

  /// setMuted turns the microphone off or on.
  Future<void> setMuted(bool muted);

  /// setSpeaker sends the sound to the loudspeaker or the earpiece.
  Future<void> setSpeaker(bool on);

  /// close ends the connection and frees the microphone.
  Future<void> close();
}

/// WebRtcCallPeer is the real audio connection.
class WebRtcCallPeer extends CallPeer {
  /// _pc is the peer connection.
  RTCPeerConnection? _pc;

  /// _mic is the local microphone stream.
  MediaStream? _mic;

  @override
  Future<void> open(List<Map<String, dynamic>> iceServers) async {
    final RTCPeerConnection pc = await createPeerConnection(<String, dynamic>{'iceServers': iceServers, 'sdpSemantics': 'unified-plan'});
    _pc = pc;
    pc.onIceCandidate = (RTCIceCandidate c) {
      if (c.candidate != null) {
        onIce?.call(<String, dynamic>{'candidate': c.candidate, 'sdpMid': c.sdpMid, 'sdpMLineIndex': c.sdpMLineIndex});
      }
    };
    pc.onConnectionState = (RTCPeerConnectionState s) {
      switch (s) {
        case RTCPeerConnectionState.RTCPeerConnectionStateConnected:
          onLink?.call(true);
        case RTCPeerConnectionState.RTCPeerConnectionStateFailed:
        case RTCPeerConnectionState.RTCPeerConnectionStateClosed:
          onLink?.call(false);
        default:
          break; // "disconnected" often heals by itself; "failed" is final
      }
    };
    final MediaStream mic = await navigator.mediaDevices.getUserMedia(<String, dynamic>{'audio': true, 'video': false});
    _mic = mic;
    for (final MediaStreamTrack track in mic.getAudioTracks()) {
      await pc.addTrack(track, mic);
    }
  }

  @override
  Future<Map<String, dynamic>> offer() async {
    final RTCSessionDescription d = await _pc!.createOffer(<String, dynamic>{'offerToReceiveAudio': true, 'offerToReceiveVideo': false});
    await _pc!.setLocalDescription(d);
    return <String, dynamic>{'sdp': d.sdp, 'type': d.type};
  }

  @override
  Future<Map<String, dynamic>> answer(Map<String, dynamic> offer) async {
    await _pc!.setRemoteDescription(RTCSessionDescription(offer['sdp'] as String?, offer['type'] as String?));
    final RTCSessionDescription d = await _pc!.createAnswer(<String, dynamic>{});
    await _pc!.setLocalDescription(d);
    return <String, dynamic>{'sdp': d.sdp, 'type': d.type};
  }

  @override
  Future<void> accept(Map<String, dynamic> answer) =>
      _pc!.setRemoteDescription(RTCSessionDescription(answer['sdp'] as String?, answer['type'] as String?));

  @override
  Future<void> addIce(Map<String, dynamic> c) async {
    final int? index = c['sdpMLineIndex'] is num ? (c['sdpMLineIndex'] as num).toInt() : null;
    await _pc?.addCandidate(RTCIceCandidate(c['candidate'] as String?, c['sdpMid'] as String?, index));
  }

  @override
  Future<void> setMuted(bool muted) async {
    for (final MediaStreamTrack t in _mic?.getAudioTracks() ?? <MediaStreamTrack>[]) {
      t.enabled = !muted;
    }
  }

  @override
  Future<void> setSpeaker(bool on) => Helper.setSpeakerphoneOn(on);

  @override
  Future<void> close() async {
    onIce = null;
    onLink = null;
    for (final MediaStreamTrack t in _mic?.getTracks() ?? <MediaStreamTrack>[]) {
      await t.stop();
    }
    await _mic?.dispose();
    await _pc?.close();
    _mic = null;
    _pc = null;
  }
}
