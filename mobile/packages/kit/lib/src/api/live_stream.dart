// Live updates over /v1/stream (order status, substitutions, chat, payment, pilot location, offers).
// Protocol (server/internal/realtime): connect → {"type":"auth","token":..} → {"type":"subscribe",
// "channel":"order:<id>"} → events {"id","channel","type","data","at"}. The client reconnects with a
// growing pause and subscribes again with the last event id it saw ("after"), so the server sends
// what was missed. When the server cannot be sure nothing was missed it answers "resync"; listeners
// then get a LiveEvent of type [LiveEvent.resync] and should read their data again.

import 'dart:async';
import 'dart:convert';
import 'dart:math';

import 'package:web_socket_channel/web_socket_channel.dart';

import 'api_client.dart';

/// LiveEvent is one pushed update.
class LiveEvent {
  /// Creates an event.
  const LiveEvent({required this.channel, required this.type, required this.data, required this.at});

  /// channel is like `order:<id>` or "pilot:offers".
  final String channel;

  /// type is like "status", "location", "substitution", "chat", "payment".
  final String type;

  /// data is the event's details.
  final Map<String, dynamic> data;

  /// at is when the server sent it.
  final DateTime at;

  /// resync is the type of the event a listener gets when updates may have been missed while the
  /// socket was down (fetch the data again).
  static const String resync = 'resync';
}

/// ChannelConnector opens a WebSocket; replaced in tests.
typedef ChannelConnector = WebSocketChannel Function(Uri url);

/// LiveStream keeps one WebSocket open while the app needs live data.
class LiveStream {
  /// Creates a stream for an API client (it reads the address and the access token from it).
  LiveStream(this.api, {ChannelConnector? connector, this.enabled = true}) : _connect = connector ?? WebSocketChannel.connect;

  /// api gives the address and the sign-in token.
  final HlApi api;

  /// enabled is false when no socket may be opened (widget tests); screens then rely on their
  /// polls and refreshes, exactly as when the socket is down.
  final bool enabled;

  /// _connect opens the socket.
  final ChannelConnector _connect;

  /// _socket is the open connection, if any.
  WebSocketChannel? _socket;

  /// _events fans incoming events out to listeners.
  final StreamController<LiveEvent> _events = StreamController<LiveEvent>.broadcast();

  /// _channels are the subscriptions to restore after a reconnect, with how many listeners each has.
  final Map<String, int> _channels = <String, int>{};

  /// _lastId is the id of the last event seen on each channel (sent as "after" on a resubscribe).
  final Map<String, int> _lastId = <String, int>{};

  /// _dropped is true after the socket went down; the next connection is a reconnect.
  bool _dropped = false;

  /// _needResync are channels resubscribed after a drop with no event id to catch up from: their
  /// listeners are told to fetch again once the server confirms the subscription.
  final Set<String> _needResync = <String>{};

  /// _attempt counts reconnect attempts since the last good connection (for the growing pause).
  int _attempt = 0;

  /// _closed is true after close(); no more reconnects happen.
  bool _closed = false;

  /// _reconnect is the pending reconnect timer.
  Timer? _reconnect;

  /// connected tells listeners whether the socket is up ("last updated" banners use it).
  final StreamController<bool> _connected = StreamController<bool>.broadcast();

  /// isConnected is the latest connection state.
  bool isConnected = false;

  /// connection reports connection changes.
  Stream<bool> get connection => _connected.stream;

  /// events of one [channel]; subscribing starts the socket when needed. Cancel the listener to
  /// unsubscribe.
  Stream<LiveEvent> watch(String channel) {
    // controller wraps the shared stream so the subscription is counted and released.
    late final StreamController<LiveEvent> controller;
    StreamSubscription<LiveEvent>? inner;
    controller = StreamController<LiveEvent>(
      onListen: () {
        _channels[channel] = (_channels[channel] ?? 0) + 1;
        if (_channels[channel] == 1) {
          _sendJson(_subscribeMessage(channel));
        }
        _ensureOpen();
        inner = _events.stream.where((LiveEvent e) => e.channel == channel).listen(controller.add);
      },
      onCancel: () async {
        await inner?.cancel();
        // left is how many listeners still want this channel.
        final int left = (_channels[channel] ?? 1) - 1;
        if (left <= 0) {
          _channels.remove(channel);
          _lastId.remove(channel);
          _sendJson(<String, dynamic>{'type': 'unsubscribe', 'channel': channel});
        } else {
          _channels[channel] = left;
        }
      },
    );
    return controller.stream;
  }

  /// sendLocation sends a pilot's position over the socket (cheaper than an HTTP call).
  void sendLocation(Map<String, dynamic> data) => _sendJson(<String, dynamic>{'type': 'location', 'data': data});

  /// reauth sends a fresh access token so the server keeps the socket open past the old token's life.
  void reauth() {
    final String? token = api.tokens.accessToken;
    if (token != null) {
      _sendJson(<String, dynamic>{'type': 'auth', 'token': token});
    }
  }

  /// _ensureOpen opens the socket if it is not open and someone is listening.
  void _ensureOpen() {
    if (!enabled || _socket != null || _closed || _channels.isEmpty) {
      return;
    }
    // token is needed for the first message; without it we wait for sign-in.
    final String? token = api.tokens.accessToken;
    if (token == null) {
      _scheduleReconnect();
      return;
    }
    try {
      final WebSocketChannel socket = _connect(api.config.streamUrl);
      _socket = socket;
      socket.sink.add(jsonEncode(<String, dynamic>{'type': 'auth', 'token': token}));
      for (final String ch in _channels.keys) {
        if (_dropped && !_lastId.containsKey(ch)) {
          _needResync.add(ch);
        }
        socket.sink.add(jsonEncode(_subscribeMessage(ch)));
      }
      _dropped = false;
      socket.stream.listen(_onMessage, onError: (Object _) => _onDropped(), onDone: _onDropped, cancelOnError: true);
    } on Object {
      _onDropped();
    }
  }

  /// _onMessage handles one message from the server.
  void _onMessage(Object? raw) {
    if (raw is! String) {
      return;
    }
    Map<String, dynamic> msg;
    try {
      msg = asMap(jsonDecode(raw));
    } on FormatException {
      return;
    }
    // type is the message kind; "ready"/"subscribed" mean the connection works.
    final String type = asString(msg['type']);
    if (type == 'ready' || type == 'subscribed') {
      _attempt = 0;
      _setConnected(true);
      // A channel resubscribed after a drop with nothing to catch up from may have missed events.
      final String ch = asString(msg['channel']);
      if (type == 'subscribed' && _needResync.remove(ch)) {
        _emitResync(ch);
      }
      return;
    }
    if (type == LiveEvent.resync) {
      // The server could not replay everything missed: listeners read their data again.
      _emitResync(asString(msg['channel']));
      return;
    }
    if (type == 'error' || type == 'unsubscribed') {
      return;
    }
    // channel is where the event belongs; events without one are ignored.
    final String channel = asString(msg['channel']);
    if (channel.isEmpty) {
      return;
    }
    _setConnected(true);
    // id orders the events of a channel; the newest one seen is where a reconnect catches up from.
    final int id = asInt(msg['id']);
    if (id > (_lastId[channel] ?? 0)) {
      _lastId[channel] = id;
    }
    _events.add(LiveEvent(
      channel: channel,
      type: type,
      data: asMap(msg['data']),
      at: DateTime.fromMillisecondsSinceEpoch(asInt(msg['at'], DateTime.now().millisecondsSinceEpoch)),
    ));
  }

  /// _subscribeMessage asks for a channel, with the last event id seen so missed events come too.
  Map<String, dynamic> _subscribeMessage(String channel) => <String, dynamic>{
        'type': 'subscribe',
        'channel': channel,
        if (_lastId[channel] != null) 'after': _lastId[channel],
      };

  /// _emitResync tells a channel's listeners to read their data again.
  void _emitResync(String channel) {
    if (channel.isNotEmpty && _channels.containsKey(channel)) {
      _events.add(LiveEvent(channel: channel, type: LiveEvent.resync, data: const <String, dynamic>{}, at: DateTime.now()));
    }
  }

  /// _onDropped forgets the socket and plans a reconnect.
  void _onDropped() {
    if (_socket != null) {
      _dropped = true;
    }
    _socket = null;
    _setConnected(false);
    _scheduleReconnect();
  }

  /// _scheduleReconnect waits 1, 2, 4 … up to 30 seconds (with a little randomness so thousands of
  /// phones do not reconnect at the same moment) and tries again.
  void _scheduleReconnect() {
    if (_closed || _channels.isEmpty || _reconnect != null) {
      return;
    }
    // pauseSeconds doubles each attempt, capped at 30.
    final int pauseSeconds = min(30, 1 << min(_attempt, 5));
    _attempt++;
    // jitterMs spreads reconnects over up to one second.
    final int jitterMs = Random().nextInt(1000);
    _reconnect = Timer(Duration(seconds: pauseSeconds, milliseconds: jitterMs), () {
      _reconnect = null;
      _ensureOpen();
    });
  }

  /// _sendJson sends a message if the socket is open (subscriptions are replayed on reconnect).
  void _sendJson(Map<String, dynamic> msg) {
    try {
      _socket?.sink.add(jsonEncode(msg));
    } on Object {
      _onDropped();
    }
  }

  /// _setConnected publishes a connection change.
  void _setConnected(bool value) {
    if (isConnected != value) {
      isConnected = value;
      _connected.add(value);
    }
  }

  /// close shuts the socket for good (sign-out).
  Future<void> close() async {
    _closed = true;
    _reconnect?.cancel();
    await _socket?.sink.close();
    _socket = null;
    _channels.clear();
  }
}
