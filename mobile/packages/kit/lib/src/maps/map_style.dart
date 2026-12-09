// The map style (GET /v1/map/style): which PMTiles file on R2 to read and the colours. Fast first:
// the style kept on the phone is used at once and refreshed quietly with its version tag, so the
// map never waits for the server. A 404 means the owner has not set up the map yet; screens then
// draw their simple route view.

import 'dart:async';
import 'dart:convert';

import '../api/api_client.dart';
import '../core/cache.dart';

/// MapStyleRepo loads and keeps the map style for each theme.
class MapStyleRepo {
  /// Creates the repo.
  MapStyleRepo({required this.api, required this.cache});

  /// api reads the style from the server.
  final HlApi api;

  /// cache keeps the last style on the phone.
  final KeyValueCache cache;

  /// _memory holds the styles read in this run (theme -> style JSON, "" = no map).
  final Map<String, String> _memory = <String, String>{};

  /// _key is where a theme's style is kept on the phone.
  static String _key(String theme) => 'hl.map.style.$theme';

  /// style returns the MapLibre style JSON for [theme] ("light" or "dark"), or null when the map is
  /// not set up (or has never loaded and the phone is offline).
  Future<String?> style(String theme) async {
    final String? known = _memory[theme];
    if (known != null) {
      return known.isEmpty ? null : known;
    }
    final Map<String, dynamic>? kept = _read(await cache.read(_key(theme)));
    if (kept != null) {
      _memory[theme] = kept['style'] as String;
      unawaited(_refresh(theme, kept['etag'] as String?));
      return _memory[theme];
    }
    await _refresh(theme, null);
    final String got = _memory[theme] ?? '';
    return got.isEmpty ? null : got;
  }

  /// _refresh asks the server for a newer style and keeps it. It never throws.
  Future<void> _refresh(String theme, String? etag) async {
    try {
      final EtagResult r = await api.getWithEtag('/v1/map/style', query: <String, Object?>{'theme': theme}, etag: etag, signedIn: false);
      if (r.notModified || r.body == null) {
        return;
      }
      final String json = jsonEncode(r.body);
      _memory[theme] = json;
      await cache.write(_key(theme), jsonEncode(<String, dynamic>{'style': json, 'etag': r.etag}));
    } on ApiError catch (e) {
      if (e.status == 404) {
        // The owner switched the map off (or never set it up): forget the old style.
        _memory[theme] = '';
        await cache.remove(_key(theme));
      }
      // offline or a server error: keep whatever we had
    }
  }

  /// _read decodes a kept style, or null when there is none or it is damaged.
  static Map<String, dynamic>? _read(String? raw) {
    if (raw == null) {
      return null;
    }
    try {
      final Object? v = jsonDecode(raw);
      if (v is Map<String, dynamic> && v['style'] is String && (v['style'] as String).isNotEmpty) {
        return v;
      }
    } on FormatException {
      // damaged: load again
    }
    return null;
  }
}
