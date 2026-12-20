// SduiRepo fetches Studio screens, hydrates below-the-fold blocks and resolves slots.
//
// Screens are cached on the phone per slug, place, language and app version, and revalidated with
// If-None-Match (a 304 keeps the cached copy). Hydrated items (prices, stock) are kept in memory
// for this session only, never on disk (contracts/CLAUDE.md §5).

import 'dart:async';
import 'dart:convert';

import '../api/api_client.dart';
import '../core/cache.dart';
import '../i18n/strings.dart';
import 'sdui_models.dart';

/// SduiPlace is where the screen is for.
class SduiPlace {
  /// Creates a place.
  const SduiPlace(this.lat, this.lng);

  /// lat is the latitude.
  final double lat;

  /// lng is the longitude.
  final double lng;

  /// query is the place as query parameters.
  Map<String, Object?> get query => <String, Object?>{'lat': lat.toStringAsFixed(5), 'lng': lng.toStringAsFixed(5)};

  /// key is a short cache key (about 100 m).
  String get key => '${lat.toStringAsFixed(3)},${lng.toStringAsFixed(3)}';
}

/// SduiRepo is the screen, hydrate and slot client.
class SduiRepo {
  /// Creates a repo.
  SduiRepo({required this.api, required this.cache, required this.appVersion});

  /// api calls the server.
  final HlApi api;

  /// cache keeps screens on the phone.
  final KeyValueCache cache;

  /// appVersion goes in X-App-Version (blocks above it are left out by the server).
  final String appVersion;

  /// _hydrated keeps hydrated items for this session.
  final Map<String, Hydration> _hydrated = <String, Hydration>{};

  /// slotPreviews are unsaved slot drafts the Studio phone shows in place of the live slot, by
  /// slot key. Customer phones never fill it.
  final Map<String, SduiScreen> slotPreviews = <String, SduiScreen>{};

  /// _pending batches hydrate requests made in the same frame.
  final List<_PendingRef> _pending = <_PendingRef>[];
  Timer? _flush;

  Map<String, String> get _headers => <String, String>{'X-App-Version': appVersion, 'Accept-Language': HlStrings.current.lang.name};

  String _key(String path, SduiPlace place) => 'sdui.v1.$path.${place.key}.${HlStrings.current.lang.name}.$appVersion';

  /// cached returns the screen stored on the phone (null when none).
  Future<SduiScreen?> cached(String slug, SduiPlace place, {String? storeId}) async {
    final String? raw = await cache.read(_key(_path(slug, storeId), place));
    if (raw == null) {
      return null;
    }
    try {
      return SduiScreen.fromJson(asMap(asMap(jsonDecode(raw))['body']));
    } on FormatException {
      return null;
    }
  }

  String _path(String slug, String? storeId) => storeId == null ? '/v1/screens/$slug' : '/v1/stores/$storeId/screens/$slug';

  /// rawScreen fetches a page's answer as it came, without the stored copy; null when the Studio
  /// has no such page.
  Future<Map<String, dynamic>?> rawScreen(String slug, SduiPlace place) async {
    try {
      final EtagResult res = await api.getWithEtag(_path(slug, null), query: place.query, headers: _headers);
      return res.body;
    } on ApiError catch (e) {
      if (e.status == 404) {
        return null;
      }
      rethrow;
    }
  }

  /// screen fetches a screen, revalidating the stored copy.
  Future<SduiScreen> screen(String slug, SduiPlace place, {String? storeId}) async {
    final String path = _path(slug, storeId);
    final String key = _key(path, place);
    Map<String, dynamic>? stored;
    final String? raw = await cache.read(key);
    if (raw != null) {
      try {
        stored = asMap(jsonDecode(raw));
      } on FormatException {
        stored = null;
      }
    }
    final EtagResult res = await api.getWithEtag(path, query: place.query, etag: stored == null ? null : asString(stored['etag']), headers: _headers);
    if (res.notModified && stored != null) {
      return SduiScreen.fromJson(asMap(stored['body']));
    }
    final Map<String, dynamic> body = res.body ?? <String, dynamic>{};
    if (res.etag != null) {
      await cache.write(key, jsonEncode(<String, dynamic>{'etag': res.etag, 'body': body}));
    }
    return SduiScreen.fromJson(body);
  }

  /// hydrate returns a block's items, batching every request made within a frame into one call
  /// (at most 40 refs).
  Future<Hydration> hydrate(Map<String, dynamic> ref, SduiPlace place, {String? tenantScope}) {
    final String key = '${place.key}|${tenantScope ?? ''}|${jsonEncode(ref)}';
    final Hydration? have = _hydrated[key];
    if (have != null) {
      return Future<Hydration>.value(have);
    }
    for (final _PendingRef p in _pending) {
      if (p.key == key) {
        return p.done.future;
      }
    }
    final _PendingRef p = _PendingRef(key, ref, place, tenantScope);
    _pending.add(p);
    _flush ??= Timer(const Duration(milliseconds: 16), _send);
    return p.done.future;
  }

  Future<void> _send() async {
    _flush = null;
    final List<_PendingRef> batch = List<_PendingRef>.of(_pending);
    _pending.clear();
    // One call per place and scope, 40 refs at a time.
    final Map<String, List<_PendingRef>> groups = <String, List<_PendingRef>>{};
    for (final _PendingRef p in batch) {
      groups.putIfAbsent('${p.place.key}|${p.scope ?? ''}', () => <_PendingRef>[]).add(p);
    }
    for (final List<_PendingRef> g in groups.values) {
      for (int i = 0; i < g.length; i += 40) {
        final List<_PendingRef> part = g.sublist(i, i + 40 > g.length ? g.length : i + 40);
        try {
          final SduiPlace place = part.first.place;
          final String q = 'lat=${place.lat.toStringAsFixed(5)}&lng=${place.lng.toStringAsFixed(5)}';
          final Map<String, dynamic> out = await api.post('/v1/discovery/hydrate?$q',
              body: <String, dynamic>{'refs': part.map((_PendingRef p) => p.ref).toList(), 'tenant_scope': ?part.first.scope}, headers: _headers);
          final List<Map<String, dynamic>> results = asMapList(out['results']);
          for (int k = 0; k < part.length; k++) {
            final Hydration h = k < results.length ? Hydration.fromJson(results[k]) : Hydration.empty;
            _hydrated[part[k].key] = h;
            part[k].done.complete(h);
          }
        } on ApiError catch (e) {
          for (final _PendingRef p in part) {
            p.done.completeError(e);
          }
        }
      }
    }
  }

  /// slot resolves a hybrid slot with what the screen knows.
  Future<SlotAnswer> slot(String slotKey, SduiPlace place, Map<String, dynamic> context) async {
    final SduiScreen? preview = slotPreviews[slotKey];
    if (preview != null) {
      return SlotAnswer(slotKey: slotKey, theme: preview.theme, blocks: preview.blocks, hydrated: preview.hydrated);
    }
    final String q = 'lat=${place.lat.toStringAsFixed(5)}&lng=${place.lng.toStringAsFixed(5)}';
    final Map<String, dynamic> out =
        await api.post('/v1/slots/resolve?$q', body: <String, dynamic>{'slot_key': slotKey, 'context': context}, headers: _headers);
    return SlotAnswer.fromJson(out);
  }

  /// forgetHydrated drops the session's items (pull to refresh, after an order).
  void forgetHydrated() => _hydrated.clear();
}

class _PendingRef {
  _PendingRef(this.key, this.ref, this.place, this.scope);
  final String key;
  final Map<String, dynamic> ref;
  final SduiPlace place;
  final String? scope;
  final Completer<Hydration> done = Completer<Hydration>();
}
