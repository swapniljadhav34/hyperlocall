// Where the apps talk to, and the safety rules for that address.

import 'package:flutter/foundation.dart';

/// HlApp names which of the apps is running; the server uses it for sign-in and the start call.
enum HlApp {
  /// customer is the shopping app.
  customer,

  /// partner is the store and professional app.
  partner,

  /// pilot is the delivery app.
  pilot,
}

/// HlConfig holds the API address and the app's identity.
class HlConfig {
  /// Creates a configuration. [apiBase] is like "https://api.hyperlocall.in".
  const HlConfig({required this.app, required this.apiBase, required this.appVersion});

  /// app is which app this is.
  final HlApp app;

  /// apiBase is the server address without a trailing slash.
  final String apiBase;

  /// appVersion is this build's version, compared with the server's minimum version.
  final String appVersion;

  /// fromEnvironment reads the API address given at build time with
  /// `--dart-define=HL_API=https://...`. Debug builds default to the local server.
  factory HlConfig.fromEnvironment({required HlApp app, String appVersion = '0.1.0'}) {
    // given is the address passed to the build, if any.
    const String given = String.fromEnvironment('HL_API');
    // fallback is the Android emulator's address for the PC running the dev server.
    const String fallback = 'http://10.0.2.2:8080';
    return HlConfig(app: app, apiBase: given.isEmpty ? fallback : given, appVersion: appVersion);
  }

  /// checkSafe throws in release builds when the address is not https (CLAUDE.md section 5:
  /// production refuses plain-http URLs). Debug builds may use http for the local server.
  void checkSafe() {
    if (kReleaseMode && !apiBase.startsWith('https://')) {
      throw StateError('Release builds must use an https API address.');
    }
  }

  /// streamUrl is the WebSocket address of /v1/stream (wss for https, ws for http).
  Uri get streamUrl {
    // base is the API address parsed.
    final Uri base = Uri.parse(apiBase);
    return base.replace(scheme: base.scheme == 'https' ? 'wss' : 'ws', path: '/v1/stream');
  }
}

/// compareVersions compares "1.4.0"-style versions: negative when [a] is older than [b].
int compareVersions(String a, String b) {
  // parts turns "1.4.0" into [1, 4, 0], treating anything unreadable as 0.
  List<int> parts(String v) => v.split('.').map((String p) => int.tryParse(p) ?? 0).toList();
  final List<int> left = parts(a);
  final List<int> right = parts(b);
  for (int i = 0; i < 3; i++) {
    // l and r are the i-th parts (0 when missing).
    final int l = i < left.length ? left[i] : 0;
    final int r = i < right.length ? right[i] : 0;
    if (l != r) {
      return l - r;
    }
  }
  return 0;
}
