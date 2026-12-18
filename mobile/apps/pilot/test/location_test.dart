// The location sharer: a pilot already on duty when the app opens, before location was allowed,
// must start sharing once a later refresh finds the position stream working.

import 'dart:async';

import 'package:flutter_test/flutter_test.dart';
import 'package:hl_kit/hl_kit.dart';
import 'package:hl_pilot/location.dart';

class _Source implements LocationSource {
  int asked = 0;
  int watched = 0;
  bool fail = true;
  final List<StreamController<LocationFix>> streams = <StreamController<LocationFix>>[];

  @override
  Future<LocationAccess> ensureAccess() async {
    asked++;
    return LocationAccess.denied;
  }

  @override
  Future<LocationFix?> current() async => null;

  @override
  Stream<LocationFix> watch() {
    watched++;
    final StreamController<LocationFix> c = StreamController<LocationFix>();
    streams.add(c);
    if (fail) {
      scheduleMicrotask(() => c.addError(StateError('no permission')));
    }
    return c.stream;
  }

  @override
  Future<void> openSettings() async {}
}

HlServices _services() {
  const HlConfig config = HlConfig(app: HlApp.pilot, apiBase: 'http://localhost:1', appVersion: '0.1.0');
  final TokenStore tokens = TokenStore(app: 'pilot-test', box: MemorySecretBox());
  return HlServices(config: config, tokens: tokens, api: HlApi(config: config, tokens: tokens), cache: MemoryCache(), tier: DeviceTier.high, liveUpdates: false);
}

void main() {
  test('a failed position stream is retried on the next start, and permission is asked once', () async {
    final _Source src = _Source();
    final LocationSharer sharer = LocationSharer(source: src, services: _services());

    sharer.start();
    await pumpEventQueue();
    expect(src.asked, 1);
    expect(src.watched, 1);
    expect(sharer.sharing, isFalse, reason: 'the failed stream is dropped');

    src.fail = false;
    sharer.start();
    await pumpEventQueue();
    expect(src.asked, 1, reason: 'a pilot who said no is not asked on every refresh');
    expect(src.watched, 2);
    expect(sharer.sharing, isTrue);

    sharer.start();
    await pumpEventQueue();
    expect(src.watched, 2, reason: 'no second stream while one works');

    await sharer.stop();
    expect(sharer.sharing, isFalse);
  });

  test('stop during the permission question keeps sharing off', () async {
    final _Source src = _Source()..fail = false;
    final LocationSharer sharer = LocationSharer(source: src, services: _services());
    sharer.start();
    await sharer.stop();
    await pumpEventQueue();
    expect(src.watched, 0);
    expect(sharer.sharing, isFalse);
  });
}
