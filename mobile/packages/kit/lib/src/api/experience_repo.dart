// The single app start call (GET /v1/experience), cached per area so the app opens at once.
// Stale-while-revalidate: the cached answer is shown first; the server's answer (or its 304)
// replaces it quietly.

import 'dart:convert';

import '../core/cache.dart';
import '../core/config.dart';
import 'api_client.dart';
import 'models.dart';

/// ExperienceRepo loads and caches the start call and the editable texts.
class ExperienceRepo {
  /// Creates a repository.
  ExperienceRepo({required this.api, required this.cache});

  /// api calls the server.
  final HlApi api;

  /// cache keeps answers on the phone.
  final KeyValueCache cache;

  /// _key is the cache key for an area (geohash, never the exact point).
  String _key(double lat, double lng) => 'hl.exp.${api.config.app.name}.${geohash6(lat, lng)}';

  /// cached returns the last answer for this area, or null.
  Future<Experience?> cached(double lat, double lng) async {
    final String? raw = await cache.read(_key(lat, lng));
    if (raw == null) {
      return null;
    }
    try {
      return Experience.fromJson(asMap(asMap(jsonDecode(raw))['body']));
    } on FormatException {
      return null;
    }
  }

  /// fetch asks the server (sending the cached ETag) and stores a changed answer.
  Future<Experience> fetch(double lat, double lng) async {
    final String key = _key(lat, lng);
    // saved is the cached {etag, body}, if any.
    final Map<String, dynamic> saved = asMap(jsonDecode(await cache.read(key) ?? '{}'));
    final bool hasBody = saved['body'] is Map<String, dynamic>;
    final EtagResult res = await api.getWithEtag('/v1/experience',
        query: <String, Object?>{
          'app': api.config.app.name,
          if (api.config.app == HlApp.customer) 'lat': lat.toStringAsFixed(5),
          if (api.config.app == HlApp.customer) 'lng': lng.toStringAsFixed(5),
        },
        etag: hasBody ? asString(saved['etag']) : null);
    if (res.notModified && hasBody) {
      return Experience.fromJson(saved['body'] as Map<String, dynamic>);
    }
    final Map<String, dynamic> body = res.body ?? <String, dynamic>{};
    await cache.write(key, jsonEncode(<String, dynamic>{'etag': res.etag, 'body': body}));
    return Experience.fromJson(body);
  }

  /// texts returns the admin-editable texts in [lang], cached by the server's version. Keys the
  /// server filled in from English (no line in [lang] yet) are listed in [TextsAnswer.missing].
  Future<TextsAnswer> texts(String lang, int version) async {
    final String key = 'hl.texts.$lang';
    final Map<String, dynamic> saved = asMap(jsonDecode(await cache.read(key) ?? '{}'));
    if (asInt(saved['version'], -1) == version && version != 0) {
      return TextsAnswer.fromJson(saved);
    }
    try {
      final Map<String, dynamic> body = await api.get('/v1/texts', query: <String, Object?>{'lang': lang}, signedIn: false);
      await cache.write(key, jsonEncode(body));
      return TextsAnswer.fromJson(body);
    } on ApiError {
      return TextsAnswer.fromJson(saved);
    }
  }
}

/// TextsAnswer is the server's texts in one language.
class TextsAnswer {
  /// Creates an answer.
  const TextsAnswer({required this.texts, this.missing = const <String>{}});

  /// fromJson reads GET /v1/texts.
  factory TextsAnswer.fromJson(Map<String, dynamic> j) => TextsAnswer(
        texts: asMap(j['texts']).map((String k, dynamic v) => MapEntry<String, String>(k, asString(v))),
        missing: (j['missing'] as List<dynamic>? ?? <dynamic>[]).map((Object? e) => asString(e)).toSet(),
      );

  /// texts maps a key to its line.
  final Map<String, String> texts;

  /// missing are keys whose line is the English stand-in (no wording in the asked language yet).
  final Set<String> missing;
}
