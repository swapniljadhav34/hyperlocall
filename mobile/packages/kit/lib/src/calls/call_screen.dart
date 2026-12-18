// The call screen (studio/charcoal page) and the incoming-call listener shared by all three apps.
// Words are role names only ("Your rider", "Your customer", "The store"): no names or numbers.
// While ringing, soft rings pulse out from the avatar (a still ring with reduced motion).

import 'dart:async';

import 'package:flutter/material.dart';
import 'package:fluentui_system_icons/fluentui_system_icons.dart';

import '../api/api_client.dart';
import '../api/live_stream.dart';
import '../motion/pressable.dart';
import '../theme/hl_theme.dart';
import 'call_peer.dart';
import 'call_session.dart';
import '../i18n/strings.dart';

/// callRoleWords names the other person on the call screen.
String callRoleWords(String role) => switch (role) {
      'pilot' => tr('Your rider'),
      'customer' => tr('Your customer'),
      'store' => tr('The store'),
      _ => tr('HyperLocall call'),
    };

/// callEndWords says why a call ended.
String callEndWords(CallEnd? why) => switch (why) {
      CallEnd.declined => tr('Busy right now. Try again in a minute, or send a message.'),
      CallEnd.noAnswer => tr('No answer. Try again, or send a message.'),
      CallEnd.missed => tr('Missed call'),
      CallEnd.failed => tr('The call could not connect. Check your internet and try again.'),
      CallEnd.unavailable => tr('Calls are available only while the order is on its way.'),
      _ => tr('Call ended'),
    };

/// PeerFactory makes the audio connection for a call (tests pass a fake).
typedef PeerFactory = CallPeer Function();

/// placeCall rings [to] about an order and opens the call screen. Problems are shown as a calm
/// message instead of a call screen.
Future<void> placeCall(
  BuildContext context, {
  required HlApi api,
  required WatchChannel watch,
  required String me,
  required String orderId,
  required String to,
  PeerFactory peer = WebRtcCallPeer.new,
}) async {
  final NavigatorState nav = Navigator.of(context, rootNavigator: true);
  final ScaffoldMessengerState? messages = ScaffoldMessenger.maybeOf(context);
  try {
    final CallSession s = await CallSession.dial(api: api, watch: watch, peer: peer(), me: me, orderId: orderId, to: to);
    await nav.push(MaterialPageRoute<void>(fullscreenDialog: true, builder: (_) => CallScreen(session: s)));
  } on ApiError catch (e) {
    messages?.showSnackBar(SnackBar(content: Text(e.message)));
  }
}

/// CallScreen shows one call: ringing, connecting, the talk timer, and the end.
class CallScreen extends StatefulWidget {
  /// Creates the screen. The screen owns [session] and disposes it.
  const CallScreen({super.key, required this.session});

  /// session is the call.
  final CallSession session;

  @override
  State<CallScreen> createState() => _CallScreenState();
}

/// _CallScreenState follows the session and ticks the timer.
class _CallScreenState extends State<CallScreen> {
  /// _tick redraws the talk timer each second.
  Timer? _tick;

  /// _closing closes the screen a moment after the call ends.
  Timer? _closing;

  @override
  void initState() {
    super.initState();
    widget.session.addListener(_changed);
    _tick = Timer.periodic(const Duration(seconds: 1), (_) {
      if (widget.session.phase == CallPhase.live && mounted) {
        setState(() {});
      }
    });
  }

  @override
  void dispose() {
    _tick?.cancel();
    _closing?.cancel();
    widget.session.removeListener(_changed);
    widget.session.dispose();
    super.dispose();
  }

  /// _changed redraws, and closes the screen 2 s after the call ends (long enough to read why).
  void _changed() {
    if (!mounted) {
      return;
    }
    setState(() {});
    if (widget.session.phase == CallPhase.ended && _closing == null) {
      _closing = Timer(const Duration(seconds: 2), () {
        if (mounted) {
          Navigator.of(context).maybePop();
        }
      });
    }
  }

  /// _status is the line under the name.
  String _status() {
    final CallSession s = widget.session;
    return switch (s.phase) {
      CallPhase.ringingOut => tr('Ringing…'),
      CallPhase.ringingIn => tr('is calling you'),
      CallPhase.connecting => tr('Connecting…'),
      CallPhase.live => _clock(DateTime.now().difference(s.liveSince ?? DateTime.now())),
      CallPhase.ended => callEndWords(s.endReason),
    };
  }

  /// _clock writes a duration as m:ss.
  static String _clock(Duration d) => '${d.inMinutes}:${(d.inSeconds % 60).toString().padLeft(2, '0')}';

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final CallSession s = widget.session;
    final Color ink = t.colors.ink;
    final bool ringing = s.phase == CallPhase.ringingOut || s.phase == CallPhase.ringingIn;
    return PopScope(
      // Leaving the screen mid-call would leave the line open: the back button hangs up instead.
      canPop: s.phase == CallPhase.ended,
      onPopInvokedWithResult: (bool didPop, Object? _) {
        if (!didPop) {
          s.phase == CallPhase.ringingIn ? s.decline() : s.hangUp();
        }
      },
      child: Scaffold(
        backgroundColor: t.colors.surface,
        body: SafeArea(
          child: Padding(
            padding: EdgeInsets.all(t.space.xl),
            child: Column(children: <Widget>[
              const Spacer(),
              _Rings(active: ringing, colour: t.colors.accent, child: Icon(_iconFor(s.other), size: 44, color: t.colors.onAccent)),
              SizedBox(height: t.space.xl),
              Text(callRoleWords(s.other), style: t.type.title.copyWith(color: ink), textAlign: TextAlign.center),
              SizedBox(height: t.space.sm),
              Semantics(
                liveRegion: true,
                child: Text(_status(), style: t.type.body.copyWith(color: ink.withValues(alpha: 0.75)), textAlign: TextAlign.center),
              ),
              SizedBox(height: t.space.md),
              Text(tr('In-app call. Your number stays private.'), style: t.type.caption.copyWith(color: ink.withValues(alpha: 0.55))),
              const Spacer(flex: 2),
              _controls(t, s),
            ]),
          ),
        ),
      ),
    );
  }

  /// _controls are Answer/Decline while ringing in, otherwise Mute, Hang up and Speaker.
  Widget _controls(HlThemeData t, CallSession s) {
    if (s.phase == CallPhase.ended) {
      return const SizedBox(height: 88);
    }
    if (s.phase == CallPhase.ringingIn) {
      return Row(mainAxisAlignment: MainAxisAlignment.spaceEvenly, children: <Widget>[
        _RoundButton(icon: FluentIcons.call_end_24_filled, label: tr('Decline'), colour: t.colors.danger, onTap: s.decline),
        _RoundButton(icon: FluentIcons.call_24_filled, label: tr('Answer'), colour: t.colors.success, onTap: s.accept),
      ]);
    }
    final bool talking = s.phase == CallPhase.live;
    return Row(mainAxisAlignment: MainAxisAlignment.spaceEvenly, children: <Widget>[
      _RoundButton(
          icon: s.muted ? FluentIcons.mic_off_24_filled : FluentIcons.mic_24_filled,
          label: s.muted ? tr('Unmute') : tr('Mute'),
          colour: t.colors.ink.withValues(alpha: s.muted ? 0.35 : 0.14),
          onTap: talking ? s.toggleMute : null),
      _RoundButton(icon: FluentIcons.call_end_24_filled, label: tr('Hang up'), colour: t.colors.danger, onTap: s.hangUp),
      _RoundButton(
          icon: s.speaker ? FluentIcons.speaker_2_24_filled : FluentIcons.speaker_1_24_regular,
          label: s.speaker ? tr('Earpiece') : tr('Speaker'),
          colour: t.colors.ink.withValues(alpha: s.speaker ? 0.35 : 0.14),
          onTap: talking ? s.toggleSpeaker : null),
    ]);
  }

  /// _iconFor is the avatar symbol for a role.
  static IconData _iconFor(String role) => switch (role) {
        'pilot' => FluentIcons.vehicle_motorcycle_24_filled,
        'store' => FluentIcons.building_shop_24_regular,
        _ => FluentIcons.person_24_filled,
      };
}

/// _RoundButton is one big round call button with its word under it.
class _RoundButton extends StatelessWidget {
  /// Creates the button.
  const _RoundButton({required this.icon, required this.label, required this.colour, required this.onTap});

  /// icon is the symbol.
  final IconData icon;

  /// label is the word under it (and the screen-reader name).
  final String label;

  /// colour fills the circle.
  final Color colour;

  /// onTap runs on tap (null = not available yet).
  final VoidCallback? onTap;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return Opacity(
      opacity: onTap == null ? 0.45 : 1,
      child: Column(mainAxisSize: MainAxisSize.min, children: <Widget>[
        Pressable(
          onTap: onTap,
          semanticLabel: label,
          radius: 40,
          child: Container(
            width: 68,
            height: 68,
            decoration: BoxDecoration(color: colour, shape: BoxShape.circle),
            child: Icon(icon, color: t.colors.ink, size: 30),
          ),
        ),
        SizedBox(height: t.space.xs),
        ExcludeSemantics(child: Text(label, style: t.type.caption.copyWith(color: t.colors.ink.withValues(alpha: 0.8)))),
      ]),
    );
  }
}

/// _Rings pulses soft rings out from the avatar while ringing.
class _Rings extends StatefulWidget {
  /// Creates the rings.
  const _Rings({required this.active, required this.colour, required this.child});

  /// active is true while ringing.
  final bool active;

  /// colour is the avatar and ring colour.
  final Color colour;

  /// child is the avatar symbol.
  final Widget child;

  @override
  State<_Rings> createState() => _RingsState();
}

/// _RingsState runs the pulse.
class _RingsState extends State<_Rings> with SingleTickerProviderStateMixin {
  /// _c drives one pulse cycle.
  late final AnimationController _c = AnimationController(vsync: this, duration: const Duration(milliseconds: 1600));

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    _sync();
  }

  @override
  void didUpdateWidget(_Rings old) {
    super.didUpdateWidget(old);
    _sync();
  }

  /// _sync runs the pulse only while ringing and when motion is allowed.
  void _sync() {
    if (widget.active && !context.hl.motion.reduced) {
      if (!_c.isAnimating) {
        _c.repeat();
      }
    } else {
      _c.stop();
    }
  }

  @override
  void dispose() {
    _c.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return SizedBox(
      width: 180,
      height: 180,
      child: AnimatedBuilder(
        animation: _c,
        builder: (BuildContext context, Widget? child) => Stack(alignment: Alignment.center, children: <Widget>[
          if (widget.active)
            for (final double phase in <double>[0, 0.5])
              Builder(builder: (BuildContext _) {
                final double v = (_c.value + phase) % 1;
                return Container(
                  width: 96 + 84 * v,
                  height: 96 + 84 * v,
                  decoration: BoxDecoration(shape: BoxShape.circle, border: Border.all(color: widget.colour.withValues(alpha: 0.5 * (1 - v)), width: 2)),
                );
              }),
          child!,
        ]),
        child: Container(
          width: 96,
          height: 96,
          decoration: BoxDecoration(color: widget.colour, shape: BoxShape.circle),
          child: Center(child: widget.child),
        ),
      ),
    );
  }
}

/// IncomingCallListener rings the person when a call arrives on their own channel (`user:<id>`,
/// `pilot:<id>` or `store:<id>`) and opens the call screen over everything. One call at a time: a
/// second call while one is open is declined as busy.
class IncomingCallListener extends StatefulWidget {
  /// Creates the listener. [channel] is null while nobody is signed in.
  const IncomingCallListener({
    super.key,
    required this.api,
    required this.watch,
    required this.channel,
    required this.me,
    required this.navigatorKey,
    required this.child,
    this.peer = WebRtcCallPeer.new,
  });

  /// api answers the call.
  final HlApi api;

  /// watch listens to live channels.
  final WatchChannel watch;

  /// channel is where calls ring for this person.
  final String? channel;

  /// me is this app's role on an order ("customer", "pilot", "store").
  final String me;

  /// navigatorKey is the root navigator the call screen opens on.
  final GlobalKey<NavigatorState> navigatorKey;

  /// child is the app.
  final Widget child;

  /// peer makes the audio connection.
  final PeerFactory peer;

  @override
  State<IncomingCallListener> createState() => _IncomingCallListenerState();
}

/// _IncomingCallListenerState keeps the subscription and whether a call is open.
class _IncomingCallListenerState extends State<IncomingCallListener> {
  /// _sub listens to the personal channel.
  StreamSubscription<LiveEvent>? _sub;

  /// _inCall is true while a call screen is open.
  bool _inCall = false;

  @override
  void initState() {
    super.initState();
    _subscribe();
  }

  @override
  void didUpdateWidget(IncomingCallListener old) {
    super.didUpdateWidget(old);
    if (old.channel != widget.channel) {
      _sub?.cancel();
      _subscribe();
    }
  }

  @override
  void dispose() {
    _sub?.cancel();
    super.dispose();
  }

  /// _subscribe listens for "call.incoming" on the personal channel.
  void _subscribe() {
    final String? ch = widget.channel;
    _sub = ch == null || ch.isEmpty ? null : widget.watch(ch).listen(_onEvent);
  }

  /// _onEvent opens the ringing screen (or says busy when a call is already open).
  Future<void> _onEvent(LiveEvent e) async {
    if (e.type != 'call.incoming') {
      return;
    }
    final Map<String, dynamic> ring = e.data;
    if (asString(ring['call_id']).isEmpty) {
      return;
    }
    final CallSession s = CallSession.incoming(api: widget.api, watch: widget.watch, peer: widget.peer(), me: widget.me, ring: ring);
    final NavigatorState? nav = widget.navigatorKey.currentState;
    if (_inCall || nav == null) {
      await s.decline();
      s.dispose();
      return;
    }
    _inCall = true;
    try {
      await nav.push(MaterialPageRoute<void>(fullscreenDialog: true, builder: (_) => CallScreen(session: s)));
    } finally {
      _inCall = false;
    }
  }

  @override
  Widget build(BuildContext context) => widget.child;
}
