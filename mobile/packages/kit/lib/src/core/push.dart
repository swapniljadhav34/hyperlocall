// HlPush: FCM device-token registration and message handling, shared by the Customer, Partner and
// Pilot apps. Push is a convenience channel (order and job updates arrive by our own WebSocket
// first; see server/internal/notify) rather than a safety or money path, so a missing or
// placeholder Firebase project degrades silently to "no push" instead of blocking the app — unlike
// Play Integrity, OSRM or the WhatsApp verify token, which fail closed in production per CLAUDE.md
// section 5.

import 'package:firebase_core/firebase_core.dart';
import 'package:firebase_messaging/firebase_messaging.dart';
import 'package:flutter/foundation.dart';

import '../api/api_client.dart';

/// hlBackgroundMessageHandler must be a top-level function: the OS runs it in its own isolate while
/// the app is backgrounded or terminated. The server only ever sends a "notification" push (never a
/// silent data-only one), so there is nothing to do here beyond letting the OS show the tray entry.
@pragma('vm:entry-point')
Future<void> hlBackgroundMessageHandler(RemoteMessage message) async {}

/// HlPush starts Firebase, asks for notification permission and keeps the server's copy of this
/// phone's push token up to date.
class HlPush {
  /// Creates the service bound to [api] (used to call /v1/devices).
  HlPush({required this.api});

  /// api posts the token to the server.
  final HlApi api;

  /// _token is the last token sent to the server, so sign-out removes exactly that one.
  String? _token;

  /// _started stops a second start() (e.g. sign-in right after a cold start) from registering twice.
  bool _started = false;

  /// onForeground fires for a message that arrives while the app is open and on screen (the OS does
  /// not show a tray entry for these on its own). Takes the note's title and body.
  void Function(String title, String body)? onForeground;

  /// onTap fires with a message's data when the person opens the app from a tray notification,
  /// including a cold start. Data keys follow server/internal/notify (outside.go): "kind" (for
  /// example "order.delivered") and "notification_id".
  void Function(Map<String, String> data)? onTap;

  /// start sets up Firebase and push. Never throws: a placeholder or missing Firebase project
  /// (the owner has not dropped in the real google-services.json / GoogleService-Info.plist yet)
  /// must not block app start-up or sign-in.
  Future<void> start() async {
    if (_started) {
      return;
    }
    _started = true;
    try {
      await Firebase.initializeApp();
    } on Object catch (e) {
      debugPrint('HlPush: Firebase unavailable ($e); push notifications are off.');
      return;
    }
    FirebaseMessaging.onBackgroundMessage(hlBackgroundMessageHandler);
    final FirebaseMessaging messaging = FirebaseMessaging.instance;
    try {
      await messaging.requestPermission(alert: true, badge: true, sound: true);
      // The server's FCM sender (internal/notify/push.go) addresses a device by its classic
      // registration token, not the newer Firebase Installation ID from register()/onRegistered,
      // so this intentionally keeps using the deprecated token API.
      // ignore: deprecated_member_use
      final String? token = await messaging.getToken();
      if (token != null) {
        await _register(token);
      }
      // ignore: deprecated_member_use
      messaging.onTokenRefresh.listen(_register);
    } on Object catch (e) {
      debugPrint('HlPush: could not get a token ($e); push notifications are off.');
      return;
    }
    FirebaseMessaging.onMessage.listen((RemoteMessage m) {
      final RemoteNotification? n = m.notification;
      if (n != null) {
        onForeground?.call(n.title ?? '', n.body ?? '');
      }
    });
    FirebaseMessaging.onMessageOpenedApp.listen((RemoteMessage m) => onTap?.call(_stringData(m)));
    final RemoteMessage? initial = await messaging.getInitialMessage();
    if (initial != null) {
      onTap?.call(_stringData(initial));
    }
  }

  /// _stringData turns a message's data (keys are always strings, values arrive as dynamic over
  /// the platform channel) into the plain string map our data actually is.
  Map<String, String> _stringData(RemoteMessage m) => m.data.map((String k, dynamic v) => MapEntry(k, v.toString()));

  /// _register posts [token] to the server. Best effort: a failed call just means no push until the
  /// next app start or token refresh retries it, so nothing downstream depends on it succeeding.
  Future<void> _register(String token) async {
    _token = token;
    try {
      await api.post('/v1/devices', body: <String, dynamic>{'provider': 'fcm', 'token': token});
    } on Object {
      // offline, or not signed in yet: harmless to skip
    }
  }

  /// stop removes this phone's token from the server (call on sign-out).
  Future<void> stop() async {
    final String? token = _token;
    if (token == null) {
      return;
    }
    _token = null;
    try {
      await api.post('/v1/devices/remove', body: <String, dynamic>{'token': token});
    } on Object {
      // best effort
    }
  }
}
