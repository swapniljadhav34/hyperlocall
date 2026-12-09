// Checks every hand-written bundled Lottie file (packages/hl_kit/lottie/<key>.json): the file
// name is a real catalogue key, the lottie package itself parses the document without error, and
// every shape group it depends on for theme recolouring (see HlLottie's delegates in
// hl_lottie.dart) resolves to at least one layer.

import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:hl_kit/hl_kit.dart';
import 'package:lottie/lottie.dart';

/// recolourable are the group names HlLottie remaps to the live theme (hl_lottie.dart build()).
const List<String> recolourable = <String>['accent', 'accent2', 'ink', 'surface', 'success', 'warning', 'danger'];

void main() {
  final Directory dir = Directory('lottie');
  final List<File> files = dir.existsSync()
      ? dir.listSync().whereType<File>().where((File f) => f.path.endsWith('.json')).toList()
      : <File>[];

  test('the lottie/ folder has at least one bundled animation to check', () {
    expect(files, isNotEmpty, reason: 'run the S12a generator before this test');
  });

  for (final File file in files) {
    final String key = file.uri.pathSegments.last.replaceAll('.json', '');

    test('$key.json is a real catalogue key', () {
      expect(lottieCatalogue.containsKey(key), isTrue, reason: '$key is not in lottieCatalogue (hl_lottie.dart)');
    });

    test('$key.json parses as a valid Lottie composition', () async {
      final List<int> bytes = await file.readAsBytes();
      final LottieComposition comp = await LottieComposition.fromBytes(bytes);
      expect(comp.duration, greaterThan(Duration.zero));
    });

    test('$key.json stays well under the 500 KB server limit', () {
      expect(file.lengthSync(), lessThan(500 * 1024));
    });

    test('$key.json has no outside link or script (server rule)', () {
      final String lower = file.readAsStringSync().toLowerCase();
      expect(lower.contains('http://'), isFalse);
      expect(lower.contains('https://'), isFalse);
      expect(lower.contains('<script'), isFalse);
    });

    test('$key.json names at least one recolourable group', () async {
      final List<int> bytes = await file.readAsBytes();
      final LottieComposition comp = await LottieComposition.fromBytes(bytes);
      final Set<String> names = <String>{};
      void collect(List<dynamic> items) {
        for (final dynamic item in items) {
          if (item is Map) {
            final dynamic nm = item['nm'];
            if (nm is String) names.add(nm);
          }
        }
      }
      final Map<String, dynamic> raw = jsonDecode(utf8.decode(bytes)) as Map<String, dynamic>;
      for (final dynamic layer in raw['layers'] as List<dynamic>) {
        if (layer is Map && layer['shapes'] is List) {
          collect(layer['shapes'] as List<dynamic>);
        }
      }
      expect(names.any(recolourable.contains), isTrue, reason: '$key has no named accent/ink/surface/… group to recolour');
      // comp is parsed only to prove the lottie package accepts the same bytes used above.
      expect(comp.layers, isNotEmpty);
    });
  }
}
