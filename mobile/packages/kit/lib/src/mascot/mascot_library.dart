// The mascot library: which picture each pose uses. Bundled poses are used by default; when an
// admin uploads a new picture for a pose (GET /v1/mascot, bundled: false) the app downloads it once,
// keeps it on the phone and uses it from then on. A screen never waits for the download.

import 'dart:convert';

import 'package:flutter/foundation.dart';
import 'package:flutter/widgets.dart';
import 'package:http/http.dart' as http;

import '../api/api_client.dart';
import '../core/cache.dart';
import 'intents.dart';
import 'poses.dart';

/// MascotEntry is one pose from the server manifest.
class MascotEntry {
  /// Creates an entry.
  const MascotEntry({required this.key, this.url = '', this.url1080 = '', this.recolor = true, this.bundled = true});

  /// key is the pose name.
  final String key;

  /// url is the admin's picture (empty when bundled).
  final String url;

  /// url1080 is its large copy.
  final String url1080;

  /// recolor says whether the purple parts may follow the screen palette.
  final bool recolor;

  /// bundled is true when the app's own file is used.
  final bool bundled;

  /// fromJson reads one manifest entry.
  factory MascotEntry.fromJson(String key, Map<String, dynamic> j) => MascotEntry(
        key: key,
        url: asString(j['url']),
        url1080: asString(j['url_1080']),
        recolor: j['recolor'] != false,
        bundled: j['bundled'] != false || asString(j['url']).isEmpty,
      );
}

/// MascotLibrary resolves a pose key to a picture. One per app ([instance]).
class MascotLibrary extends ChangeNotifier {
  MascotLibrary._();

  /// instance is the app's library.
  static final MascotLibrary instance = MascotLibrary._();

  final Map<String, MascotEntry> _entries = <String, MascotEntry>{};
  final Map<String, Uint8List> _bytes = <String, Uint8List>{};
  KeyValueCache? _cache;
  int version = 0;

  static const String _manifestKey = 'hl.mascot.manifest';

  /// load restores the saved manifest and pictures, then checks the server in the background.
  Future<void> load(HlApi api, KeyValueCache cache) async {
    _cache = cache;
    final String? raw = await cache.read(_manifestKey);
    String? etag;
    if (raw != null) {
      try {
        final Map<String, dynamic> saved = asMap(jsonDecode(raw));
        etag = asString(saved['etag']);
        await _use(asMap(saved['body']), notify: false);
      } on FormatException {
        // a broken saved copy: start from the bundled poses
      }
    }
    notifyListeners();
    _refresh(api, etag);
  }

  Future<void> _refresh(HlApi api, String? etag) async {
    try {
      final EtagResult r = await api.getWithEtag('/v1/mascot', etag: etag == '' ? null : etag, signedIn: false);
      if (r.notModified || r.body == null) {
        return;
      }
      await _use(r.body!, notify: true);
      await _cache?.write(_manifestKey, jsonEncode(<String, Object?>{'etag': r.etag ?? '', 'body': r.body}));
    } on ApiError {
      // offline: keep what we have
    } on Object catch (e) {
      debugPrint('mascot manifest: $e');
    }
  }

  Future<void> _use(Map<String, dynamic> body, {required bool notify}) async {
    version = asInt(body['version']);
    _entries.clear();
    asMap(body['poses']).forEach((String k, dynamic v) => _entries[k] = MascotEntry.fromJson(k, asMap(v)));
    for (final MascotEntry e in _entries.values) {
      if (e.bundled || e.url.isEmpty) {
        continue;
      }
      final String fileKey = 'hl.mascot.img.${e.key}.${e.url.hashCode}';
      final String? have = await _cache?.read(fileKey);
      if (have != null) {
        _bytes[e.key] = base64Decode(have);
        continue;
      }
      try {
        final http.Response res = await http.get(Uri.parse(e.url));
        if (res.statusCode == 200 && res.bodyBytes.isNotEmpty) {
          _bytes[e.key] = res.bodyBytes;
          await _cache?.write(fileKey, base64Encode(res.bodyBytes));
        }
      } on Object {
        // keep the bundled pose until the next start
      }
    }
    if (notify) {
      notifyListeners();
    }
  }

  /// recolor says whether [key]'s purple parts may follow the palette.
  bool recolor(String key) => _entries[key]?.recolor ?? true;

  /// image is the picture for [key]: the admin's download when there is one, else the bundled file.
  ImageProvider image(String key, {bool hd = false}) {
    final Uint8List? b = _bytes[key];
    if (b != null) {
      return MemoryImage(b);
    }
    if (MascotIntent.keys.contains(key)) {
      return AssetImage(mascotIntentAsset(key));
    }
    if (MascotPose.all.contains(key)) {
      return AssetImage(mascotAsset(key, hd: hd));
    }
    return AssetImage(mascotAsset(MascotPose.wavingHello, hd: hd));
  }

  /// setForTest replaces the manifest (tests only).
  @visibleForTesting
  Future<void> setForTest(Map<String, dynamic> body) => _use(body, notify: true);
}
