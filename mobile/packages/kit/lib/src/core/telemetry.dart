// Telemetry sends the few things the server learns from the app, in batches and never blocking a
// tap: browsing signals for "picked for you" (POST /v1/signals; the server keeps them anonymous
// unless the person turned on personalised picks), Studio and tag events for trending and
// merchandising reports (POST /v1/events), and crash reports (POST /v1/crash, scrubbed of personal
// data on the server). The device id is the install's own random id, never a hardware id.

import 'dart:async';
import 'dart:io' show Platform;

import 'package:flutter/foundation.dart';

import '../api/api_client.dart';

/// Telemetry batches signals and events and reports crashes.
class Telemetry {
  Telemetry._();

  /// instance is the app's one telemetry queue (inactive until [start]).
  static final Telemetry instance = Telemetry._();

  HlApi? _api;
  String _device = '';
  String _build = '';
  String _app = 'customer';
  final List<Map<String, dynamic>> _signals = <Map<String, dynamic>>[];
  final List<Map<String, dynamic>> _events = <Map<String, dynamic>>[];
  Timer? _timer;

  /// start turns telemetry on for [app] ("customer") with this install's [device] id.
  void start({required HlApi api, required String device, required String build, String app = 'customer'}) {
    _api = api;
    _device = device;
    _build = build;
    _app = app;
    _timer?.cancel();
    _timer = Timer.periodic(const Duration(seconds: 20), (_) => flush());
  }

  /// signal queues one browsing signal: kind is seen, click, add, remove, wishlist or search.
  void signal(String kind, {String page = '', String productId = '', String storeId = '', int? pricePaise, String name = '', String blockId = ''}) {
    if (_api == null) {
      return;
    }
    _signals.add(<String, dynamic>{
      'kind': kind,
      if (page.isNotEmpty) 'page': page,
      if (productId.isNotEmpty) 'product_id': productId,
      if (storeId.isNotEmpty) 'store_id': storeId,
      'price_paise': ?pricePaise,
      if (name.isNotEmpty) 'name': name,
      if (blockId.isNotEmpty) 'block_id': blockId,
    });
    if (_signals.length >= 40) {
      flush();
    }
  }

  /// event queues one merchandising event: kind view, click or add; entity hero, section, ad, tag,
  /// promotion or campaign; [slot] is a short place name ("search", "tag").
  void event(String kind, String entity, String id, {String slot = '', String productId = '', String token = ''}) {
    if (_api == null) {
      return;
    }
    _events.add(<String, dynamic>{
      'kind': kind,
      'entity': entity,
      'id': id,
      if (slot.isNotEmpty) 'slot': slot,
      if (productId.isNotEmpty) 'product_id': productId,
      if (token.isNotEmpty) 'token': token,
    });
    if (_events.length >= 25) {
      flush();
    }
  }

  /// flush sends what is queued; failures are dropped (telemetry never retries at the person's cost).
  Future<void> flush() async {
    final HlApi? api = _api;
    if (api == null) {
      return;
    }
    if (_signals.isNotEmpty) {
      final List<Map<String, dynamic>> batch = List<Map<String, dynamic>>.of(_signals.take(100));
      _signals.removeRange(0, batch.length);
      unawaited(api.post('/v1/signals', body: <String, dynamic>{'device': _device, 'build': _build, 'events': batch}).then((_) {}, onError: (Object _) {}));
    }
    if (_events.isNotEmpty) {
      final List<Map<String, dynamic>> batch = List<Map<String, dynamic>>.of(_events.take(50));
      _events.removeRange(0, batch.length);
      unawaited(api.post('/v1/events', body: <String, dynamic>{'device': _device, 'events': batch}).then((_) {}, onError: (Object _) {}));
    }
  }

  /// crash reports an uncaught error (release and profile builds only).
  void crash(Object error, StackTrace? stack) {
    final HlApi? api = _api;
    if (api == null || kDebugMode) {
      return;
    }
    final String platform = kIsWeb ? 'web' : (Platform.isIOS ? 'ios' : 'android');
    unawaited(api.post('/v1/crash', signedIn: false, body: <String, dynamic>{
      'app': _app,
      'version': _build,
      'platform': platform,
      'message': error.toString(),
      'stack': stack?.toString() ?? '',
    }).then((_) {}, onError: (Object _) {}));
  }

  /// catchCrashes sends Flutter and platform errors to [crash] (and keeps the default handling).
  void catchCrashes() {
    final FlutterExceptionHandler? before = FlutterError.onError;
    FlutterError.onError = (FlutterErrorDetails d) {
      crash(d.exception, d.stack);
      before?.call(d);
    };
    PlatformDispatcher.instance.onError = (Object e, StackTrace s) {
      crash(e, s);
      return false;
    };
  }
}
