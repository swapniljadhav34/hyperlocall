// AppCheck asks Android for a Google Play Integrity statement bound to a one-time number from the
// server. The server sends it to Google and decides; the app never judges it. Used before a
// login code is sent and for the pilot's daily phone check. On iPhones, the web and anywhere the
// statement cannot be made, it answers null and the server's own setting decides.

import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';

/// AppCheck makes Play Integrity statements (tests pass a fake).
class AppCheck {
  /// Creates the real checker.
  const AppCheck();

  /// _channel is answered by each app's Android MainActivity.
  static const MethodChannel _channel = MethodChannel('hl/integrity');

  /// _timeout stops a slow Google service from holding up sign-in.
  static const Duration _timeout = Duration(seconds: 8);

  /// platform is the word the server expects: android, ios or web.
  String get platform {
    if (kIsWeb) {
      return 'web';
    }
    return defaultTargetPlatform == TargetPlatform.android ? 'android' : 'ios';
  }

  /// token returns a statement for [nonce], or null when none can be made.
  Future<String?> token(String nonce) async {
    if (kIsWeb || defaultTargetPlatform != TargetPlatform.android || nonce.isEmpty) {
      return null;
    }
    try {
      final String? t = await _channel.invokeMethod<String>('token', <String, String>{'nonce': nonce}).timeout(_timeout);
      return (t == null || t.isEmpty) ? null : t;
    } on Object {
      // No Google Play services, an old build without the channel, or a timeout: the server decides.
      return null;
    }
  }
}
