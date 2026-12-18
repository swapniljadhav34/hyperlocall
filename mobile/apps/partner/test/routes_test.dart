// Route contract: every full-screen page has a back target, and every page the app opens by a
// fixed path (context.push / context.go) is a route the router declares.

import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:hl_partner/router.dart';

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

/// matches says whether [location]'s path fits the route [pattern] ("/p/:a").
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

/// sources are the app's Dart files.
Iterable<File> sources() => Directory('lib').listSync(recursive: true).whereType<File>().where((File f) => f.path.endsWith('.dart'));

void main() {
  final List<(String, String)> routes = declared();
  final Set<String> tabs = <String>{'today', 'orders', 'stock', 'more'};
  final Set<String> pages = File('lib/router.dart')
      .readAsStringSync()
      .split('\n')
      .map((String l) => RegExp(r"_page\('[^']+',\s*'([^']+)'").firstMatch(l)?.group(1))
      .whereType<String>()
      .toSet();

  test('every full-screen page has a back target', () {
    final List<String> missing = pages.where((String p) => !routeParents.containsKey(p)).toList();
    expect(missing, isEmpty, reason: 'add these to routeParents');
    for (final String parent in routeParents.values) {
      expect(tabs.contains(parent) || pages.contains(parent), isTrue, reason: '$parent is not a page');
    }
  });

  test('every goBack names a known page', () {
    final RegExp back = RegExp(r"goBack\(context, '([^']+)'\)");
    for (final File f in sources()) {
      for (final RegExpMatch m in back.allMatches(f.readAsStringSync())) {
        expect(routeParents.containsKey(m.group(1)) || tabs.contains(m.group(1)), isTrue, reason: '${f.path}: ${m.group(1)}');
      }
    }
  });

  test('every fixed path the app opens is declared', () {
    final RegExp open = RegExp(r"context\.(?:push|go)\('([^'$]+)'\)");
    final List<String> unknown = <String>[];
    for (final File f in sources()) {
      for (final RegExpMatch m in open.allMatches(f.readAsStringSync())) {
        if (!routes.any(((String, String) r) => matches(r.$1, m.group(1)!))) {
          unknown.add('${f.path}: ${m.group(1)}');
        }
      }
    }
    expect(unknown, isEmpty);
  });

  test('the Grow tools are routed', () {
    final Set<String> names = routes.map(((String, String) r) => r.$2).toSet();
    expect(names, containsAll(<String>['grow', 'campaigns', 'campaign', 'deals', 'ads', 'store_page', 'consents', 'lists', 'stock_check', 'picklist', 'import']));
  });
}
