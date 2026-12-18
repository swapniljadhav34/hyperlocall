// Route contract: every route has a back target, Studio actions open real routes, and every
// action in the seeded pages lands on a page the app has.

import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:hl_customer/router.dart';
import 'package:hl_customer/ui/sdui_scope.dart';
import 'package:hl_kit/hl_kit.dart';

/// declared reads the (path, name) pairs from router.dart.
List<(String, String)> declared() {
  final String src = File('lib/router.dart').readAsStringSync();
  final RegExp page = RegExp(r"_page\('([^']+)',\s*'([^']+)'");
  final RegExp route = RegExp(r"GoRoute\(path: '([^']+)', name: '([^']+)'");
  return <(String, String)>[
    for (final RegExpMatch m in page.allMatches(src)) (m.group(1)!, m.group(2)!),
    for (final RegExpMatch m in route.allMatches(src)) (m.group(1)!, m.group(2)!),
  ];
}

/// matches says whether [location]'s path fits the route [pattern] ("/p/:a/:b").
bool matches(String pattern, String location) {
  final List<String> want = pattern.split('/').where((String s) => s.isNotEmpty).toList();
  final List<String> got = Uri.parse(location).path.split('/').where((String s) => s.isNotEmpty).toList();
  if (want.length != got.length) {
    return false;
  }
  for (int i = 0; i < want.length; i++) {
    if (!want[i].startsWith(':') && want[i] != got[i]) {
      return false;
    }
  }
  return true;
}

/// actionsIn walks a page answer and collects every action object.
void actionsIn(Object? node, List<Map<String, dynamic>> out, [String key = '']) {
  if (node is Map<String, dynamic>) {
    if ((key == 'action' || key == 'see_all' || key == 'cta') && node['type'] is String) {
      out.add(node);
    }
    node.forEach((String k, dynamic v) => actionsIn(v, out, k));
  } else if (node is List) {
    for (final Object? v in node) {
      actionsIn(v, out, key);
    }
  }
}

void main() {
  final List<(String, String)> routes = declared();
  final Set<String> names = routes.map(((String, String) r) => r.$2).toSet();
  final List<String> patterns = routes.map(((String, String) r) => r.$1).toList();
  bool known(String location) => patterns.any((String p) => matches(p, location));

  test('the router declares the campaign, list and service pages', () {
    expect(names, containsAll(<String>['campaign', 'campaign2', 'list', 'service', 'store', 'category', 'product']));
  });

  test('every page route has a back target that exists', () {
    const Set<String> entry = <String>{'splash', 'welcome', 'signin', 'location', 'location_pick', 'otp'};
    for (final String n in names.difference(entry)) {
      if (!routeParents.containsKey(n)) {
        // Shell tabs and entry screens are top level.
        continue;
      }
      final String parent = routeParents[n]!;
      expect(parent.isEmpty || routeParents.containsKey(parent), isTrue, reason: '$n goes back to unknown $parent');
    }
    for (final String n in routeParents.keys) {
      expect(names.contains(n), isTrue, reason: 'routeParents names $n, which the router does not declare');
    }
  });

  group('routeForAction', () {
    test('screens', () {
      expect(routeForAction(const SduiAction(type: 'open_screen')), '/home');
      expect(routeForAction(const SduiAction(type: 'open_screen', target: 'home')), '/home');
      expect(routeForAction(const SduiAction(type: 'open_screen', target: 'v/fashion')), '/service/fashion');
      expect(routeForAction(const SduiAction(type: 'open_screen', target: 'campaign/under-99')), '/p/campaign/under-99');
      expect(routeForAction(const SduiAction(type: 'open_screen', target: 'festival/diwali')), '/p/festival/diwali');
    });

    test('things', () {
      expect(routeForAction(const SduiAction(type: 'open_product', target: 'abc')), '/product/abc');
      expect(routeForAction(const SduiAction(type: 'open_store', target: 's1')), '/store/s1');
      expect(routeForAction(const SduiAction(type: 'open_category', target: '12')), '/category/12');
      expect(routeForAction(const SduiAction(type: 'open_collection', target: 'summer')), '/list/collection/summer');
      expect(routeForAction(const SduiAction(type: 'open_tag', target: 'organic')), '/list/tag/organic');
      expect(routeForAction(const SduiAction(type: 'add_to_cart', target: 'p9')), '/product/p9');
    });

    test('search keeps words and brand', () {
      expect(routeForAction(const SduiAction(type: 'open_search', target: 'atta')), '/search?q=atta');
      expect(routeForAction(const SduiAction(type: 'open_search', params: <String, String>{'brand': '7'})), '/search?brand=7');
    });

    test('services go to their own flows', () {
      expect(routeForAction(const SduiAction(type: 'open_service', target: 'scrap')), '/scrap');
      expect(routeForAction(const SduiAction(type: 'open_service', serviceKey: 'community')), '/community');
      expect(routeForAction(const SduiAction(type: 'open_service', target: 'essentials')), '/service/essentials');
    });

    test('unknown, empty and unsafe actions do nothing', () {
      expect(routeForAction(const SduiAction(type: 'teleport', target: 'x')), isNull);
      expect(routeForAction(const SduiAction(type: 'none')), isNull);
      expect(routeForAction(const SduiAction(type: 'open_product')), isNull);
      expect(routeForAction(const SduiAction(type: 'deeplink', target: 'https://evil.example')), isNull);
      expect(routeForAction(const SduiAction(type: 'open_url', target: 'https://example.com')), isNull);
    });

    test('every produced route is a declared page', () {
      for (final SduiAction a in const <SduiAction>[
        SduiAction(type: 'open_screen', target: 'campaign/flash-sale'),
        SduiAction(type: 'open_screen', target: 'welcome'),
        SduiAction(type: 'open_product', target: 'x'),
        SduiAction(type: 'open_store', target: 'x'),
        SduiAction(type: 'open_category', target: '1'),
        SduiAction(type: 'open_collection', target: 'x'),
        SduiAction(type: 'open_tag', target: 'x'),
        SduiAction(type: 'open_search', target: 'x'),
        SduiAction(type: 'open_service', target: 'printing'),
        SduiAction(type: 'open_service', target: 'parcel'),
      ]) {
        final String? r = routeForAction(a);
        expect(r != null && known(r), isTrue, reason: '${a.type} ${a.target} → $r');
      }
    });
  });

  test('every action in the seeded Studio pages opens a page the app has', () {
    final Directory dir = Directory('../../packages/kit/test/fixtures/screens');
    expect(dir.existsSync(), isTrue);
    int seen = 0;
    for (final File f in dir.listSync().whereType<File>().where((File f) => f.path.endsWith('.json'))) {
      final List<Map<String, dynamic>> found = <Map<String, dynamic>>[];
      actionsIn(jsonDecode(f.readAsStringSync()), found);
      for (final Map<String, dynamic> j in found) {
        final SduiAction? a = SduiAction.fromJson(j);
        if (a == null || a.type == 'none' || a.type == 'open_url') {
          continue;
        }
        seen++;
        final String? r = routeForAction(a);
        expect(r, isNotNull, reason: '${f.uri.pathSegments.last}: ${a.type} ${a.target} has no route');
        expect(known(r!), isTrue, reason: '${f.uri.pathSegments.last}: ${a.type} ${a.target} → $r is not a page');
      }
    }
    expect(seen, greaterThan(50));
  });
}
