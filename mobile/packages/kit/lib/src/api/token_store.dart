// Keeps the sign-in tokens. The access token (minutes long) lives only in memory; the refresh token
// (long-lived) lives in the phone's secure storage (Android Keystore / iOS Keychain), never in plain
// preferences and never in logs.

import 'package:flutter_secure_storage/flutter_secure_storage.dart';

/// SecretBox is the small storage interface the token store needs, so tests can use memory.
abstract class SecretBox {
  /// read returns the value under [key], or null.
  Future<String?> read(String key);

  /// write stores [value] under [key].
  Future<void> write(String key, String value);

  /// remove deletes [key].
  Future<void> remove(String key);
}

/// SecureSecretBox stores values in the platform's secure storage.
class SecureSecretBox implements SecretBox {
  /// _storage is the platform secure storage.
  final FlutterSecureStorage _storage = const FlutterSecureStorage();

  @override
  Future<String?> read(String key) => _storage.read(key: key);

  @override
  Future<void> write(String key, String value) => _storage.write(key: key, value: value);

  @override
  Future<void> remove(String key) => _storage.delete(key: key);
}

/// MemorySecretBox keeps values in memory (tests only).
class MemorySecretBox implements SecretBox {
  /// _values holds the stored values.
  final Map<String, String> _values = <String, String>{};

  @override
  Future<String?> read(String key) async => _values[key];

  @override
  Future<void> write(String key, String value) async => _values[key] = value;

  @override
  Future<void> remove(String key) async => _values.remove(key);
}

/// TokenStore holds the current sign-in.
class TokenStore {
  /// Creates a store for one app; [app] keeps the three apps' tokens apart on a shared phone.
  TokenStore({required this.app, SecretBox? box}) : _box = box ?? SecureSecretBox();

  /// app is "customer", "partner" or "pilot".
  final String app;

  /// _box is where the refresh token is kept.
  final SecretBox _box;

  /// accessToken is the current short-lived token (memory only).
  String? accessToken;

  /// principal is who is signed in, as the server described them (id, kind, role, store).
  Map<String, dynamic> principal = <String, dynamic>{};

  /// _hasRefresh remembers whether a refresh token is stored, without reading storage each time.
  bool _hasRefresh = false;

  /// _refreshKey is the storage key of the refresh token.
  String get _refreshKey => 'hl.$app.refresh';

  /// hasRefresh is true when a refresh token is stored.
  bool get hasRefresh => _hasRefresh;

  /// isSignedIn is true when a refresh token is stored (the access token is renewed on demand).
  bool get isSignedIn => _hasRefresh;

  /// load reads the stored refresh token at start-up.
  Future<void> load() async {
    _hasRefresh = (await _box.read(_refreshKey)) != null;
  }

  /// readRefresh returns the stored refresh token.
  Future<String?> readRefresh() => _box.read(_refreshKey);

  /// savePair stores a token pair from sign-in or refresh:
  /// {"access_token","refresh_token","expires_in","principal"}.
  Future<void> savePair(Map<String, dynamic> pair) async {
    accessToken = pair['access_token'] as String?;
    if (pair['principal'] is Map<String, dynamic>) {
      principal = pair['principal'] as Map<String, dynamic>;
    }
    // refresh is the new long-lived token (refresh tokens rotate on every use).
    final String? refresh = pair['refresh_token'] as String?;
    if (refresh != null && refresh.isNotEmpty) {
      await _box.write(_refreshKey, refresh);
      _hasRefresh = true;
    }
  }

  /// clear forgets the sign-in (sign out, account deleted, or the server ended the session).
  Future<void> clear() async {
    accessToken = null;
    principal = <String, dynamic>{};
    _hasRefresh = false;
    await _box.remove(_refreshKey);
  }
}
