// The theme engine: the app's design tokens (the built-in HyperLocall brand pack) and the person's
// Day/Night choice. Screen colours come from Studio themes (sdui ScreenTheme), not from downloads.

import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart' show ThemeMode;

import '../core/cache.dart';
import 'tokens.dart';

/// ThemeEngine holds the tokens the app shows and tells widgets when they change.
class ThemeEngine extends ChangeNotifier {
  /// Creates an engine.
  ThemeEngine({required this.cache});

  /// cache keeps the Day/Night choice.
  final KeyValueCache cache;

  /// tokens are the current design tokens.
  HlTokens tokens = builtInTokens;

  /// mode is the person's Day/Night choice (system follows the phone).
  ThemeMode mode = ThemeMode.system;

  /// _modeKey is where the Day/Night choice is stored.
  static const String _modeKey = 'hl.theme.mode';

  /// loadCached restores the Day/Night choice (start-up, before any network call).
  Future<void> loadCached() async {
    final String? savedMode = await cache.read(_modeKey);
    mode = ThemeMode.values.firstWhere((ThemeMode m) => m.name == savedMode, orElse: () => ThemeMode.system);
    notifyListeners();
  }

  /// setMode changes Day/Night and remembers it.
  Future<void> setMode(ThemeMode value) async {
    mode = value;
    notifyListeners();
    await cache.write(_modeKey, value.name);
  }

  /// useTokens switches to another token pack (the admin app's preview).
  void useTokens(HlTokens value) {
    tokens = value;
    notifyListeners();
  }
}
