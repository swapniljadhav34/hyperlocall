// Unit tests for the kit's pure logic: money text, ids, versions, geohash, device tiers, theme token
// checks and the theme manifest hash.

import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:hl_kit/hl_kit.dart';

void main() {
  group('money', () {
    test('Indian grouping and paise', () {
      expect(formatRupees(0), '₹0');
      expect(formatRupees(54000), '₹540');
      expect(formatRupees(54050), '₹540.50');
      expect(formatRupees(12345600), '₹1,23,456');
      expect(formatRupees(1000000000), '₹1,00,00,000');
      expect(formatRupees(-2500), '−₹25');
      expect(formatRupees(105), '₹1.05');
      expect(groupIndian(999), '999');
      expect(groupIndian(1000), '1,000');
      expect(groupIndian(1234567), '12,34,567');
    });

    test('basis points, distance and rating', () {
      expect(formatBasisPoints(500), '5%');
      expect(formatBasisPoints(1250), '12.5%');
      expect(formatBasisPoints(1805), '18.05%');
      expect(formatDistance(850), '850 m');
      expect(formatDistance(2349), '2.3 km');
      expect(formatRating(0), 'New');
      expect(formatRating(462), '4.6');
      expect(formatRating(495), '5.0');
    });
  });

  test('ids are unique version-4 UUIDs', () {
    final Set<String> seen = <String>{};
    for (int i = 0; i < 2000; i++) {
      final String id = newId();
      expect(RegExp(r'^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$').hasMatch(id), isTrue, reason: id);
      expect(seen.add(id), isTrue);
    }
  });

  test('versions compare', () {
    expect(compareVersions('1.4.0', '1.10.0') < 0, isTrue);
    expect(compareVersions('2.0.0', '1.99.99') > 0, isTrue);
    expect(compareVersions('1.0', '1.0.0'), 0);
  });

  test('geohash matches the reference algorithm', () {
    expect(geohash6(57.64911, 10.40744), 'u4pruy'); // the well-known example point
    expect(geohash6(18.5204, 73.8567).length, 6);
  });

  test('device tier from facts', () {
    expect(tierFromFacts(ramMb: 7800, is64Bit: true, lowRamFlag: false), DeviceTier.high);
    expect(tierFromFacts(ramMb: 5700, is64Bit: true, lowRamFlag: false), DeviceTier.high);
    expect(tierFromFacts(ramMb: 7800, is64Bit: false, lowRamFlag: false), DeviceTier.mid);
    expect(tierFromFacts(ramMb: 4000, is64Bit: true, lowRamFlag: false), DeviceTier.mid);
    expect(tierFromFacts(ramMb: 3000, is64Bit: true, lowRamFlag: false), DeviceTier.low);
    expect(tierFromFacts(ramMb: 8000, is64Bit: true, lowRamFlag: true), DeviceTier.low);
  });

  group('theme tokens', () {
    test('the built-in pack passes every WCAG AA pair in Day and Night', () {
      for (final HlPalette p in <HlPalette>[builtInTokens.day, builtInTokens.night]) {
        p.readablePairs.forEach((String name, List<dynamic> pair) {
          expect(contrastRatio(pair[0], pair[1]) >= minContrast, isTrue, reason: name);
        });
      }
    });

    test('the server presets parse (Saffron & Navy shape)', () {
      final Map<String, dynamic> j = jsonDecode(jsonEncode(builtInTokensJson)) as Map<String, dynamic>;
      expect(() => HlTokens.fromJson(j), returnsNormally);
    });

    test('unreadable text, bad colours and unknown values are refused', () {
      final Map<String, dynamic> bad = jsonDecode(jsonEncode(builtInTokensJson)) as Map<String, dynamic>;
      (bad['day'] as Map<String, dynamic>)['ink'] = '#EEEEEE';
      expect(() => HlTokens.fromJson(bad), throwsFormatException);
      final Map<String, dynamic> bad2 = jsonDecode(jsonEncode(builtInTokensJson)) as Map<String, dynamic>;
      (bad2['night'] as Map<String, dynamic>)['accent'] = 'orange';
      expect(() => HlTokens.fromJson(bad2), throwsFormatException);
      final Map<String, dynamic> bad3 = jsonDecode(jsonEncode(builtInTokensJson)) as Map<String, dynamic>;
      bad3['depth'] = 'neon';
      expect(() => HlTokens.fromJson(bad3), throwsFormatException);
      final Map<String, dynamic> bad4 = jsonDecode(jsonEncode(builtInTokensJson)) as Map<String, dynamic>;
      (bad4['splash'] as Map<String, dynamic>)['seconds'] = 4;
      expect(() => HlTokens.fromJson(bad4), throwsFormatException);
    });

    test('the console preview draws a draft with faint text, but never a colour it cannot read', () {
      final Map<String, dynamic> faint = jsonDecode(jsonEncode(builtInTokensJson)) as Map<String, dynamic>;
      (faint['day'] as Map<String, dynamic>)['ink'] = '#EEEEEE';
      expect(HlTokens.fromJson(faint, strict: false).day.ink, parseHexColour('#EEEEEE'));
      final Map<String, dynamic> broken = jsonDecode(jsonEncode(builtInTokensJson)) as Map<String, dynamic>;
      (broken['night'] as Map<String, dynamic>)['accent'] = 'orange';
      expect(() => HlTokens.fromJson(broken, strict: false), throwsFormatException);
    });
  });

  group('manifest', () {
    // body is a manifest as the server writes it; its hash was computed independently (Python
    // hashlib over the server's documented recipe), not with the app's own code.
    const String tokens = '{"day":{"ink":"#141416"},"depth":"glass","motion":{"speed":1.0}}';
    const String body = '{"theme":{"id":"abc-123","name":"T","version":3,"tokens":$tokens,'
        '"assets":{"celebration":{"id":"m2","kind":"lottie","url":"https://cdn.example/c.json"},'
        '"splash":{"id":"m1","kind":"lottie","url":"https://cdn.example/s.json"}},'
        '"hash":"215a60438174531d44bc94f6192c79b7d788e312df096bcfb801ea0ab524a2fd"}}';

    test('raw value extraction keeps the exact text', () {
      expect(rawJsonValue(body, <String>['theme'], 'tokens'), tokens);
      expect(rawJsonValue('{"a":{"b":"x}{\\"y","c":[1,{"d":2}]},"tokens":7}', <String>[], 'tokens'), '7');
      expect(rawJsonValue('{"a":{"tokens":{"z":1}}}', <String>['a'], 'tokens'), '{"z":1}');
      expect(rawJsonValue('{"a":1}', <String>['theme'], 'tokens'), isNull);
    });

    test('a matching hash is accepted, a changed byte is refused', () {
      expect(manifestHashOk(body), isTrue);
      expect(manifestHashOk(body.replaceFirst('#141416', '#141417')), isFalse);
      expect(manifestHashOk(body.replaceFirst('s.json', 'x.json')), isFalse);
      expect(manifestHashOk('not json'), isFalse);
    });
  });

  test('rental services are never shown', () {
    final Experience e = Experience.fromJson(<String, dynamic>{
      'served': true,
      'tabs': <Map<String, dynamic>>[
        <String, dynamic>{'key': 'essentials', 'sold_as': 'goods'},
        <String, dynamic>{'key': 'events_rental', 'sold_as': 'rental'},
        <String, dynamic>{'key': 'other', 'sold_as': 'rental'},
      ],
    });
    expect(e.tabs.map((ServiceTab t) => t.key), <String>['essentials']);
    expect(e.has('events_rental'), isFalse);
  });

  test('product cards read both image spellings and real low stock only', () {
    final ProductCard c = ProductCard.fromJson(<String, dynamic>{
      'product_id': 'p1',
      'ImageIDs': <String>['m1'],
      'best_offer': <String, dynamic>{'price_paise': 4500, 'in_stock': true, 'only_left': 3, 'seller_name': 'Ram Stores LLP'},
    });
    expect(c.imageIds, <String>['m1']);
    expect(c.offer.onlyLeft, 3);
    expect(c.offer.sellerName, 'Ram Stores LLP');
  });
}
