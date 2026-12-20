// The console's API client. The short access token lives only in memory; in the browser the refresh
// token is an HttpOnly cookie the page can never read (the server sets it for the "admin" web app),
// so a reload signs back in through /v1/auth/refresh without storing any secret in the page.

import 'dart:async';
import 'dart:convert';

import 'package:flutter/foundation.dart';
import 'package:hl_kit/hl_kit.dart' show ApiError;
import 'package:http/http.dart' as http;

import 'platform/client.dart';

export 'package:hl_kit/hl_kit.dart' show ApiError, asBool, asInt, asMap, asMapList, asString;

/// AdminApi talks to the HyperLocall API for the console.
class AdminApi {
  /// Creates a client for [base] (like "https://api.hyperlocall.in"). [web] says whether this runs
  /// in a browser (then the web-app headers are sent and the refresh token stays in its cookie).
  AdminApi({required this.base, http.Client? client, bool? web})
      : web = web ?? kIsWeb,
        _http = client ?? makeClient();

  /// fromEnvironment reads the API address given at build time with `--dart-define=HL_API=...`;
  /// debug builds default to the local server.
  factory AdminApi.fromEnvironment() {
    const String given = String.fromEnvironment('HL_API');
    // address is the API to call; release builds refuse plain http (CLAUDE.md section 5).
    final String address = given.isEmpty ? 'http://localhost:8080' : given;
    if (kReleaseMode && !address.startsWith('https://')) {
      throw StateError('Release builds must use an https API address.');
    }
    return AdminApi(base: address);
  }

  /// base is the server address without a trailing slash.
  final String base;

  /// app is whose account is signed in: "admin" (the HyperLocall team) or "partner" (a shop in the
  /// Studio's shop mode). In the browser it is the web app the session belongs to.
  String app = 'admin';

  /// web is true in the browser.
  final bool web;

  /// _http sends requests.
  final http.Client _http;

  /// _access is the short-lived sign-in token (memory only).
  String? _access;

  /// _refresh is the refresh token off the web (tests, desktop debugging); null in the browser.
  String? _refresh;

  /// _refreshing is the refresh in progress, so two 401s share one refresh.
  Future<bool>? _refreshing;

  /// onSignedOut is called when the server ends the session.
  VoidCallback? onSignedOut;

  /// timeout is how long one request may take.
  static const Duration timeout = Duration(seconds: 30);

  /// signedIn is true while an access token is held.
  bool get signedIn => _access != null;

  /// uri builds the address of [path] with [query] (null values dropped).
  Uri uri(String path, [Map<String, Object?>? query]) {
    final Map<String, String> q = <String, String>{};
    query?.forEach((String k, Object? v) {
      if (v != null && v.toString().isNotEmpty) {
        q[k] = v.toString();
      }
    });
    return Uri.parse('$base$path').replace(queryParameters: q.isEmpty ? null : q);
  }

  /// _headers are sent with every request; the web-app pair lets the server bind the session to
  /// the console's own site (and satisfies its CSRF guard on cookie-carrying calls).
  Map<String, String> _headers({String? bearer, bool json = false}) => <String, String>{
        'Accept': 'application/json',
        if (json) 'Content-Type': 'application/json',
        if (web) 'X-HL-Client': 'web',
        if (web) 'X-HL-App': app,
        if (bearer != null) 'Authorization': 'Bearer $bearer',
      };

  /// usePair keeps a token pair from sign-in or refresh.
  void usePair(Map<String, dynamic> pair) {
    _access = pair['access_token'] as String?;
    final Object? refresh = pair['refresh_token'];
    if (refresh is String && refresh.isNotEmpty) {
      _refresh = refresh;
    }
  }

  /// forget drops the tokens held in memory.
  void forget() {
    _access = null;
    _refresh = null;
  }

  /// get reads JSON.
  Future<Map<String, dynamic>> get(String path, {Map<String, Object?>? query}) => _json('GET', uri(path, query));

  /// post sends JSON. [bearer] overrides the session token (the set-up pass during first sign-in).
  Future<Map<String, dynamic>> post(String path, {Object? body, String? bearer, bool signedIn = true}) =>
      _json('POST', uri(path), body: body ?? <String, dynamic>{}, bearer: bearer, signedIn: signedIn);

  /// put sends JSON.
  Future<Map<String, dynamic>> put(String path, {Object? body}) => _json('PUT', uri(path), body: body ?? <String, dynamic>{});

  /// patch sends JSON.
  Future<Map<String, dynamic>> patch(String path, {Object? body}) => _json('PATCH', uri(path), body: body ?? <String, dynamic>{});

  /// delete removes a record.
  Future<Map<String, dynamic>> delete(String path) => _json('DELETE', uri(path));

  /// getBytes downloads a file (a CSV export).
  Future<List<int>> getBytes(String path, {Map<String, Object?>? query}) async {
    final http.Response res = await _send('GET', uri(path, query));
    if (res.statusCode != 200) {
      _decode(res);
    }
    return res.bodyBytes;
  }

  /// postBytes sends JSON and downloads the file the server answers with (a bank CSV).
  Future<List<int>> postBytes(String path, {Object? body}) async {
    final http.Response res = await _send('POST', uri(path), body: body ?? <String, dynamic>{});
    if (res.statusCode != 200) {
      _decode(res);
    }
    return res.bodyBytes;
  }

  /// upload sends one file as multipart/form-data (POST /v1/media): [fields] are the form values
  /// (kind, purpose, fallback_id) and the file goes in the "file" field.
  /// [field] names the file part ("file" for media, "dist" for app update bundles).
  Future<Map<String, dynamic>> upload(String path, {required Map<String, String> fields, required String filename, required List<int> bytes, String field = 'file'}) async {
    http.BaseRequest build() => http.MultipartRequest('POST', uri(path))
      ..headers.addAll(_headers(bearer: _access))
      ..fields.addAll(fields)
      ..files.add(http.MultipartFile.fromBytes(field, bytes, filename: filename));
    return _decode(await _sendBuilt(build, retry: true));
  }

  /// _json sends a request and decodes the answer.
  Future<Map<String, dynamic>> _json(String method, Uri url, {Object? body, String? bearer, bool signedIn = true}) async =>
      _decode(await _send(method, url, body: body, bearer: bearer, signedIn: signedIn));

  /// _send performs one request and, on a 401 with a session, refreshes once and retries.
  Future<http.Response> _send(String method, Uri url, {Object? body, String? bearer, bool signedIn = true}) {
    http.BaseRequest build() {
      final http.Request req = http.Request(method, url)
        ..headers.addAll(_headers(bearer: bearer ?? (signedIn ? _access : null), json: body != null));
      if (body != null) {
        req.body = jsonEncode(body);
      }
      return req;
    }

    return _sendBuilt(build, retry: signedIn && bearer == null);
  }

  /// _sendBuilt sends the request [build] makes (a fresh one per attempt, so the new access token
  /// is used) and, when [retry], refreshes once after a 401 and tries again.
  Future<http.Response> _sendBuilt(http.BaseRequest Function() build, {required bool retry}) async {
    Future<http.Response> attempt() => _http.send(build()).then(http.Response.fromStream).timeout(timeout);
    try {
      http.Response res = await attempt();
      if (res.statusCode == 401 && retry && _access != null && await refresh()) {
        res = await attempt();
      }
      return res;
    } on TimeoutException {
      throw const ApiError(status: 0, code: 'timeout', message: 'The server is taking too long. Please try again.');
    } on http.ClientException {
      throw const ApiError(status: 0, code: 'offline', message: 'Cannot reach the server. Check the connection and try again.');
    }
  }

  /// refresh swaps the refresh cookie (or token) for a new access token. One runs at a time.
  Future<bool> refresh() => _refreshing ??= _doRefresh().whenComplete(() => _refreshing = null);

  /// _doRefresh calls /v1/auth/refresh; a refusal ends the session.
  Future<bool> _doRefresh() async {
    if (!web && _refresh == null) {
      return false;
    }
    try {
      final http.Response res = await _http
          .post(uri('/v1/auth/refresh'),
              headers: _headers(json: true), body: jsonEncode(<String, String>{'refresh_token': ?_refresh}))
          .timeout(timeout);
      if (res.statusCode == 200) {
        usePair(jsonDecode(utf8.decode(res.bodyBytes)) as Map<String, dynamic>);
        return true;
      }
      if (res.statusCode == 401 || res.statusCode == 403) {
        final bool had = _access != null;
        forget();
        if (had) {
          onSignedOut?.call();
        }
      }
      return false;
    } on Object {
      return false;
    }
  }

  /// signOut ends the session on the server (clearing the cookie) and forgets it here.
  Future<void> signOut() async {
    try {
      await _http
          .post(uri('/v1/auth/logout'),
              headers: _headers(json: true), body: jsonEncode(<String, String>{'refresh_token': ?_refresh}))
          .timeout(timeout);
    } on Object {
      // Signed out here anyway; the session ends on the server when it expires.
    }
    forget();
  }

  /// _decode turns a response into a map, or throws the server's error.
  Map<String, dynamic> _decode(http.Response res) {
    Object? parsed;
    if (res.body.isNotEmpty) {
      try {
        parsed = jsonDecode(utf8.decode(res.bodyBytes));
      } on FormatException {
        parsed = null;
      }
    }
    if (res.statusCode >= 200 && res.statusCode < 300) {
      return parsed is Map<String, dynamic> ? parsed : <String, dynamic>{};
    }
    final Map<String, dynamic> err =
        parsed is Map<String, dynamic> && parsed['error'] is Map<String, dynamic> ? parsed['error'] as Map<String, dynamic> : <String, dynamic>{};
    throw ApiError(
      status: res.statusCode,
      code: (err['code'] as String?) ?? 'http_${res.statusCode}',
      message: (err['message'] as String?) ?? 'Something went wrong. Please try again.',
      details: err['details'] is Map<String, dynamic> ? err['details'] as Map<String, dynamic> : const <String, dynamic>{},
    );
  }
}
