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
      final Map<String, dynamic> saved = asMap(jsonDecode(raw));
      return Experience.fromJson(_withServices(asMap(saved['body']), saved['services'] is List ? saved['services'] as List<dynamic> : null));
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
    final Map<String, dynamic> body =
        res.notModified && hasBody ? Map<String, dynamic>.of(saved['body'] as Map<String, dynamic>) : (res.body ?? <String, dynamic>{});
    // The start call no longer lists the services (the Studio's app_top_tabs page draws the tabs),
    // but the service pages, the Categories tab and the prescription check still need the zone's
    // services and their categories: they come from /v1/services/visible on every start (also after
    // a 304) and are kept apart from the server's answer. If that call fails the last list is kept.
    List<dynamic>? services = saved['services'] is List ? saved['services'] as List<dynamic> : null;
    if (api.config.app == HlApp.customer && body['tabs'] is! List) {
      try {
        // Signed in when possible: a service on trial shows to its test customers.
        final Map<String, dynamic> visible =
            await api.get('/v1/services/visible', query: <String, Object?>{'lat': lat.toStringAsFixed(5), 'lng': lng.toStringAsFixed(5)});
        services = asMapList(visible['services']);
      } on Object {
        // keep the last list
      }
    }
    await cache.write(key, jsonEncode(<String, dynamic>{'etag': res.etag ?? saved['etag'], 'body': body, 'services': ?services}));
    return Experience.fromJson(_withServices(body, services));
  }

  /// _withServices puts the services list in as the tabs when the start call has none.
  static Map<String, dynamic> _withServices(Map<String, dynamic> body, List<dynamic>? services) =>
      body['tabs'] is List || services == null ? body : <String, dynamic>{...body, 'tabs': services};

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
