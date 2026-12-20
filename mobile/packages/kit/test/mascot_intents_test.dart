import 'dart:io';

import 'package:flutter/widgets.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hl_kit/hl_kit.dart';

void main() {
  test('96 intents with unique keys and names, numbered in sheet order', () {
    expect(MascotIntent.all.length, 96);
    expect(MascotIntent.keys.length, 96);
    expect(MascotIntent.all.map((MascotIntent i) => i.name).toSet().length, 96);
    for (int n = 0; n < 96; n++) {
      expect(MascotIntent.all[n].key, 'intent_${(n + 1).toString().padLeft(2, '0')}');
    }
  });

  test('every intent has its bundled 512 px file', () {
    for (final MascotIntent i in MascotIntent.all) {
      expect(File('assets/mascot/intents/${i.key}.webp').existsSync(), isTrue, reason: i.key);
    }
  });

  test('an intent is found by key or by name', () {
    expect(MascotIntent.of('intent_52')?.name, 'scooter_delivery');
    expect(MascotIntent.of('scooter_delivery')?.motion, MascotMotion.zoom);
    expect(MascotIntent.of('nope'), isNull);
  });

  test('the library serves an intent from its own folder', () {
    final AssetImage img = MascotLibrary.instance.image('intent_28') as AssetImage;
    expect(img.assetName, 'packages/hl_kit/assets/mascot/intents/intent_28.webp');
  });
}
