// The theme engine client (MASTER_PROMPT 5.9 / 6.2): shows the last good pack at once, then checks
// the server's pack for this place. A pack is used only when its hash matches and its tokens pass
// every check; otherwise the last good pack, or the built-in one, stays.

import 'dart:convert';

import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart' show ThemeMode;

import '../api/api_client.dart';
import '../api/models.dart';
import '../core/cache.dart';
import 'manifest.dart';
import 'tokens.dart';

/// ThemeEngine holds the tokens the app shows now and tells widgets when they change.
class ThemeEngine extends ChangeNotifier {
  /// Creates an engine.
  ThemeEngine({required this.api, required this.cache});

  /// api downloads manifests.
  final HlApi api;

  /// cache keeps the last good manifest.
  final KeyValueCache cache;

  /// tokens are the current design tokens (built-in until a pack is loaded).
  HlTokens tokens = builtInTokens;

  /// source says where the tokens came from: built_in, cached or server.
  String source = 'built_in';

  /// hash is the current pack's hash ('' for the built-in pack).
  String hash = '';

  /// mode is the person's Day/Night choice (system follows the phone).
  ThemeMode mode = ThemeMode.system;

  /// lastProblem is why the last pack was refused (for the console's broken-pack report).
  String? lastProblem;

  /// _cacheKey is where the last good manifest is stored.
  static const String _cacheKey = 'hl.theme.manifest';

  /// _modeKey is where the Day/Night choice is stored.
  static const String _modeKey = 'hl.theme.mode';

  /// loadCached shows the last good pack at once (start-up, before any network call).
  Future<void> loadCached() async {
    final String? savedMode = await cache.read(_modeKey);
    mode = ThemeMode.values.firstWhere((ThemeMode m) => m.name == savedMode, orElse: () => ThemeMode.system);
    final String? body = await cache.read(_cacheKey);
    if (body != null && _use(body, expectHash: null)) {
      source = 'cached';
    }
    notifyListeners();
  }

  /// apply follows the start call: no theme → built-in; a new hash → download and check.
  Future<void> apply(Experience exp) async {
    if (exp.themeId.isEmpty) {
      if (source != 'built_in') {
        tokens = builtInTokens;
        hash = '';
        source = 'built_in';
        notifyListeners();
      }
      return;
    }
    if (exp.themeHash == hash) {
      return; // already showing this pack
    }
    try {
      final String body = await api.getText('/v1/themes/${Uri.encodeComponent(exp.themeId)}/manifest');
      if (_use(body, expectHash: exp.themeHash)) {
        source = 'server';
        await cache.write(_cacheKey, body);
        notifyListeners();
      }
    } on ApiError {
      // offline or not found: keep the current pack
    }
  }

  /// setMode changes Day/Night and remembers it.
  Future<void> setMode(ThemeMode value) async {
    mode = value;
    notifyListeners();
    await cache.write(_modeKey, value.name);
  }

  /// _use checks a manifest body and switches to it when it passes. Returns whether it was used.
  bool _use(String body, {required String? expectHash}) {
    if (!manifestHashOk(body)) {
      lastProblem = 'The theme file did not match its hash.';
      return false;
    }
    try {
      final Map<String, dynamic> theme = asMap(asMap(jsonDecode(body))['theme']);
      if (expectHash != null && asString(theme['hash']) != expectHash) {
        lastProblem = 'The theme file is not the one the server named.';
        return false;
      }
      tokens = HlTokens.fromJson(asMap(theme['tokens']));
      hash = asString(theme['hash']);
      lastProblem = null;
      return true;
    } on FormatException catch (e) {
      lastProblem = e.message;
      return false;
    }
  }
}
