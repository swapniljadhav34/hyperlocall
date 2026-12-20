// The one HTTP client every app uses. It adds the sign-in token, refreshes it once when it has
// expired, adds an Idempotency-Key to money actions, reads the server's error shape and never
// writes request or response bodies to logs (they can hold personal data; CLAUDE.md section 5).

import 'dart:async';
import 'dart:convert';

import 'package:http/http.dart' as http;

import '../core/config.dart';
import '../core/ids.dart';
import 'token_store.dart';

/// ApiError is a failed request as the server explains it: {"error":{"code","message","details"}}.
class ApiError implements Exception {
  /// Creates an error. [status] 0 means the phone could not reach the server.
  const ApiError({required this.status, required this.code, required this.message, this.details = const <String, dynamic>{}});

  /// status is the HTTP status (0 when offline or timed out).
  final int status;

  /// code is the server's short machine code, like "tokens_low" or "price_changed".
  final String code;

  /// message is the server's sentence for people (already plain and calm).
  final String message;

  /// details holds extra facts, like the new bill when a price changed.
  final Map<String, dynamic> details;

  /// isOffline is true when the server could not be reached.
  bool get isOffline => status == 0;

  /// isAuth is true when the sign-in has ended and the person must sign in again.
  bool get isAuth => status == 401;

  @override
  String toString() => 'ApiError($status, $code)';
}

/// EtagResult is the answer of a GET that may be "not changed" (304).
class EtagResult {
  /// Creates a result.
  const EtagResult({required this.notModified, this.body, this.etag});

  /// notModified is true when the server said the cached copy is still current.
  final bool notModified;

  /// body is the new answer (null when not modified).
  final Map<String, dynamic>? body;

  /// etag is the new version tag to send next time.
  final String? etag;
}

/// HlApi talks to the HyperLocall server.
class HlApi {
  /// Creates a client. [httpClient] can be replaced in tests.
  HlApi({required this.config, required this.tokens, http.Client? httpClient}) : _http = httpClient ?? http.Client() {
    config.checkSafe();
  }

  /// config holds the server address and app name.
  final HlConfig config;

  /// tokens keeps the sign-in tokens.
  final TokenStore tokens;

  /// _http is the underlying keep-alive HTTP client.
  final http.Client _http;

  /// _refreshing is the refresh in progress, shared so that many failing calls refresh only once.
  Future<bool>? _refreshing;

  /// onSignedOut is called when the sign-in cannot be renewed (the app shows the sign-in screen).
  void Function()? onSignedOut;

  /// timeout is how long one request may take before it counts as failed.
  static const Duration timeout = Duration(seconds: 15);

  /// uri builds a full address from a path like "/v1/me" and optional query values.
  Uri uri(String path, [Map<String, Object?>? query]) {
    // cleaned drops empty query values and turns the rest into text.
    final Map<String, String> cleaned = <String, String>{};
    query?.forEach((String key, Object? value) {
      if (value != null && value.toString().isNotEmpty) {
        cleaned[key] = value.toString();
      }
    });
    return Uri.parse('${config.apiBase}$path').replace(queryParameters: cleaned.isEmpty ? null : cleaned);
  }

  /// get reads JSON from [path].
  Future<Map<String, dynamic>> get(String path, {Map<String, Object?>? query, bool signedIn = true}) async {
    final http.Response res = await _send('GET', uri(path, query), signedIn: signedIn);
    return _decode(res);
  }

  /// getList reads a JSON answer and returns the list under [key] (empty when missing).
  Future<List<Map<String, dynamic>>> getList(String path, String key, {Map<String, Object?>? query, bool signedIn = true}) async {
    final Map<String, dynamic> body = await get(path, query: query, signedIn: signedIn);
    return asMapList(body[key]);
  }

  /// getText reads [path] and returns the body exactly as sent (theme manifests are hash-checked
  /// over the exact bytes). Throws the server's error on failure.
  Future<String> getText(String path, {bool signedIn = false}) async {
    final http.Response res = await _send('GET', uri(path), signedIn: signedIn);
    if (res.statusCode >= 400) {
      _decode(res);
    }
    return utf8.decode(res.bodyBytes);
  }

  /// getWithEtag reads [path] sending the last version tag; a 304 means "use your cached copy".
  Future<EtagResult> getWithEtag(String path,
      {Map<String, Object?>? query, String? etag, bool signedIn = true, Map<String, String> headers = const <String, String>{}}) async {
    final http.Response res = await _send('GET', uri(path, query), signedIn: signedIn, extraHeaders: <String, String>{
      ...headers,
      'If-None-Match': ?etag,
    });
    if (res.statusCode == 304) {
      return EtagResult(notModified: true, etag: etag);
    }
    return EtagResult(notModified: false, body: _decode(res), etag: res.headers['etag']);
  }

  /// post sends JSON to [path]. [idempotencyKey] makes a money action safe to retry: give the same
  /// key for a retry of the same action. Money actions should always pass one.
  Future<Map<String, dynamic>> post(String path,
      {Object? body, String? idempotencyKey, bool signedIn = true, Map<String, String> headers = const <String, String>{}}) async {
    final http.Response res = await _send('POST', uri(path), body: body, signedIn: signedIn, extraHeaders: <String, String>{
      ...headers,
      'Idempotency-Key': ?idempotencyKey,
    });
    return _decode(res);
  }

  /// postMoney is post with a fresh Idempotency-Key when the caller did not keep one.
  Future<Map<String, dynamic>> postMoney(String path, {Object? body, String? idempotencyKey}) {
    return post(path, body: body, idempotencyKey: idempotencyKey ?? newId());
  }

  /// put replaces a resource at [path].
  Future<Map<String, dynamic>> put(String path, {Object? body, Map<String, String> headers = const <String, String>{}}) async {
    final http.Response res = await _send('PUT', uri(path), body: body, extraHeaders: headers);
    return _decode(res);
  }

  /// patch changes some fields of a resource at [path] (fields left out stay as they are).
  Future<Map<String, dynamic>> patch(String path, {Object? body, Map<String, String> headers = const <String, String>{}}) async {
    final http.Response res = await _send('PATCH', uri(path), body: body, extraHeaders: headers);
    return _decode(res);
  }

  /// postForm sends one file with text [fields] as multipart form data to [path] (a pilot's
  /// licence photo, for example). The file goes under the form name "file".
  Future<Map<String, dynamic>> postForm(String path, {required Map<String, String> fields, required List<int> bytes, required String filename}) async {
    final http.Response res = await _sendBuilt(() {
      final http.MultipartRequest req = http.MultipartRequest('POST', uri(path));
      req.fields.addAll(fields);
      req.files.add(http.MultipartFile.fromBytes('file', bytes, filename: filename));
      return req;
    });
    return _decode(res);
  }

  /// delete removes a resource at [path].
  Future<Map<String, dynamic>> delete(String path, {Map<String, String> headers = const <String, String>{}}) async {
    final http.Response res = await _send('DELETE', uri(path), extraHeaders: headers);
    return _decode(res);
  }

  /// getBytes downloads a file (an invoice PDF) and returns its bytes.
  Future<List<int>> getBytes(String path) async {
    final http.Response res = await _send('GET', uri(path));
    if (res.statusCode >= 400) {
      _decode(res); // throws the server's error
    }
    return res.bodyBytes;
  }

  /// uploadImage sends a photo (proof of work, a review picture) as multipart form data and returns
  /// the server's media view ({id, url, ...}). [purpose] is one the server allows for this app.
  Future<Map<String, dynamic>> uploadImage(List<int> bytes, {required String filename, required String purpose}) async {
    final http.Response res = await _sendBuilt(() {
      final http.MultipartRequest req = http.MultipartRequest('POST', uri('/v1/media'));
      req.fields['kind'] = 'image';
      req.fields['purpose'] = purpose;
      req.files.add(http.MultipartFile.fromBytes('file', bytes, filename: filename));
      return req;
    });
    return asMap(_decode(res)['media']);
  }

  /// _send performs one JSON request, refreshing the sign-in once on a 401.
  Future<http.Response> _send(String method, Uri url,
      {Object? body, bool signedIn = true, Map<String, String> extraHeaders = const <String, String>{}}) {
    return _sendBuilt(() {
      final http.Request req = http.Request(method, url);
      req.headers.addAll(extraHeaders);
      if (body != null) {
        req.headers['Content-Type'] = 'application/json';
        req.body = jsonEncode(body);
      }
      return req;
    }, signedIn: signedIn);
  }

  /// _sendBuilt sends the request [build] makes (a new one per attempt, since a request can be sent
  /// only once), adding the sign-in, and refreshes the sign-in once on a 401.
  Future<http.Response> _sendBuilt(http.BaseRequest Function() build, {bool signedIn = true}) async {
    // attempt sends a fresh request with the current access token.
    Future<http.Response> attempt() {
      final http.BaseRequest req = build();
      req.headers['Accept'] = 'application/json';
      // access is the short-lived sign-in token, if signed in.
      final String? access = tokens.accessToken;
      if (signedIn && access != null) {
        req.headers['Authorization'] = 'Bearer $access';
      }
      return _http.send(req).then(http.Response.fromStream).timeout(timeout);
    }

    try {
      http.Response res = await attempt();
      if (res.statusCode == 401 && signedIn && tokens.hasRefresh) {
        if (await refresh()) {
          res = await attempt();
        }
      }
      return res;
    } on TimeoutException {
      throw const ApiError(status: 0, code: 'timeout', message: 'The server is taking too long. Please try again.');
    } on http.ClientException {
      throw const ApiError(status: 0, code: 'offline', message: 'No internet connection. Please check and try again.');
    }
  }

  /// refresh swaps the refresh token for a new pair. Only one refresh runs at a time.
  Future<bool> refresh() {
    return _refreshing ??= _doRefresh().whenComplete(() => _refreshing = null);
  }

  /// _doRefresh calls /v1/auth/refresh and stores the new pair; on failure it signs out.
  Future<bool> _doRefresh() async {
    // refreshToken is the long-lived token kept in secure storage.
    final String? refreshToken = await tokens.readRefresh();
    if (refreshToken == null) {
      return false;
    }
    try {
      final http.Response res = await _http
          .post(uri('/v1/auth/refresh'),
              headers: <String, String>{'Content-Type': 'application/json', 'Accept': 'application/json'},
              body: jsonEncode(<String, String>{'refresh_token': refreshToken}))
          .timeout(timeout);
      if (res.statusCode == 200) {
        await tokens.savePair(jsonDecode(res.body) as Map<String, dynamic>);
        return true;
      }
      if (res.statusCode == 401 || res.statusCode == 403) {
        await tokens.clear();
        onSignedOut?.call();
      }
      return false;
    } on Object {
      return false; // offline: keep the tokens and try again later
    }
  }

  /// _decode turns a response into a map, or throws the server's error.
  Map<String, dynamic> _decode(http.Response res) {
    // parsed is the JSON body, or null when there is none.
    Object? parsed;
    if (res.body.isNotEmpty) {
      try {
        parsed = jsonDecode(utf8.decode(res.bodyBytes));
      } on FormatException {
        parsed = null;
      }
    }
    if (res.statusCode >= 200 && res.statusCode < 300) {
      if (parsed is Map<String, dynamic>) {
        return parsed;
      }
      return <String, dynamic>{};
    }
    // err is the server's error object, when it sent one.
    final Map<String, dynamic> err = parsed is Map<String, dynamic> && parsed['error'] is Map<String, dynamic>
        ? parsed['error'] as Map<String, dynamic>
        : <String, dynamic>{};
    throw ApiError(
      status: res.statusCode,
      code: (err['code'] as String?) ?? 'http_${res.statusCode}',
      message: (err['message'] as String?) ?? 'Something went wrong. Please try again.',
      details: err['details'] is Map<String, dynamic> ? err['details'] as Map<String, dynamic> : const <String, dynamic>{},
    );
  }
}

/// asMapList reads a JSON list of objects safely (anything else gives an empty list).
List<Map<String, dynamic>> asMapList(Object? value) {
  if (value is! List) {
    return <Map<String, dynamic>>[];
  }
  return value.whereType<Map<String, dynamic>>().toList();
}

/// asMap reads a JSON object safely (anything else gives an empty map).
Map<String, dynamic> asMap(Object? value) => value is Map<String, dynamic> ? value : <String, dynamic>{};

/// asInt reads a whole number safely (paise, counts); a JSON double is truncated, text is parsed.
int asInt(Object? value, [int fallback = 0]) {
  if (value is int) {
    return value;
  }
  if (value is num) {
    return value.toInt();
  }
  if (value is String) {
    return int.tryParse(value) ?? fallback;
  }
  return fallback;
}

/// asString reads text safely.
String asString(Object? value, [String fallback = '']) => value is String ? value : (value == null ? fallback : value.toString());

/// asBool reads a yes/no value safely.
bool asBool(Object? value) => value == true;
