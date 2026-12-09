// Language tests: the lookup order (admin wording > bundled > admin English > code English),
// placeholders, two meanings of one word, the saved choice, the whole-app rebuild on a switch,
// the kit table's integrity, that every tr('…') line in the kit has a bundled translation, and the
// optional 3D viewer's gates (high tier only, https .glb only, escaped page).

import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hl_kit/hl_kit.dart';

/// _devanagari matches a Hindi/Marathi letter.
final RegExp _devanagari = RegExp(r'[ऀ-ॿ]');

/// _placeholders lists a line's {placeholders}, sorted.
List<String> _placeholders(String s) => RegExp(r'\{[a-z0-9_]+\}').allMatches(s).map((Match m) => m.group(0)!).toList()..sort();

/// trLiterals finds every tr('…') English line in the Dart files under [dir].
Set<String> trLiterals(String dir) {
  final RegExp call = RegExp(r"""(?<![\w.])tr\(\s*('(?:[^'\\]|\\.)*'|"(?:[^"\\]|\\.)*")""");
  final Set<String> out = <String>{};
  for (final FileSystemEntity f in Directory(dir).listSync(recursive: true)) {
    if (f is! File || !f.path.endsWith('.dart')) {
      continue;
    }
    // Comment lines (usage examples in docs) are not app text.
    final String code = f.readAsLinesSync().where((String l) => !l.trimLeft().startsWith('//')).join(' ');
    for (final Match m in call.allMatches(code)) {
      final String lit = m.group(1)!;
      out.add(lit.substring(1, lit.length - 1).replaceAll(r"\'", "'").replaceAll(r'\"', '"').replaceAll(r'\n', '\n').replaceAll(r'\$', r'$'));
    }
  }
  return out;
}

/// checkTable asserts a bundled table is whole: good unique keys, both languages written in
/// Devanagari, and the same placeholders as the English line.
void checkTable(List<HlText> table) {
  final Set<String> keys = <String>{};
  final Set<String> english = <String>{};
  for (final HlText t in table) {
    expect(RegExp(r'^[a-z0-9_.]{2,80}$').hasMatch(t.key), isTrue, reason: 'bad key ${t.key}');
    expect(keys.add(t.key), isTrue, reason: 'duplicate key ${t.key}');
    expect(english.add('${t.context}|${t.en}'), isTrue, reason: 'duplicate line ${t.en}');
    for (final String s in <String>[t.hi, t.mr]) {
      expect(s.trim(), isNotEmpty, reason: t.key);
      // Brand names and pure formats ("HL Coins", "{kind} · {when} · GST {amount}") stay as they are.
      if (s != t.en) {
        expect(_devanagari.hasMatch(s), isTrue, reason: '${t.key} is not in Devanagari: $s');
      }
      expect(_placeholders(s), _placeholders(t.en), reason: '${t.key} placeholders');
    }
  }
}

void main() {
  late HlStrings strings;

  setUp(() {
    strings = HlStrings(cache: MemoryCache())
      ..register(kitTexts)
      ..register(const <HlText>[
        HlText('test.only_left', 'Only {n} left', 'सिर्फ़ {n} बचे', 'फक्त {n} उरले'),
        HlText('test.home_tab', 'Home', 'होम', 'होम'),
        HlText('test.home_address', 'Home', 'घर', 'घर', context: 'address'),
      ]);
    HlStrings.current = strings;
  });

  tearDown(() => HlStrings.current = HlStrings());

  test('English by default; unknown text comes back as written', () {
    expect(tr('Send'), 'Send');
    expect(tr('A line nobody bundled'), 'A line nobody bundled');
    expect(tr('Only {n} left', <String, Object?>{'n': 3}), 'Only 3 left');
  });

  test('Hindi and Marathi use the bundled spoken wording with placeholders filled', () async {
    await strings.setLang(HlLang.hi);
    expect(tr('Send'), 'भेजें');
    expect(tr('Only {n} left', <String, Object?>{'n': 3}), 'सिर्फ़ 3 बचे');
    await strings.setLang(HlLang.mr);
    expect(tr('Only {n} left', <String, Object?>{'n': 3}), 'फक्त 3 उरले');
    expect(langCode, 'mr');
  });

  test('one English word with two meanings: the tab and the address label', () async {
    await strings.setLang(HlLang.hi);
    expect(tr('Home'), 'होम');
    expect(trIn('address', 'Home'), 'घर');
    expect(trIn('address', 'Mummy ka ghar'), 'Mummy ka ghar', reason: 'a typed label stays as typed');
  });

  test('admin wording wins; an English stand-in from the server does not replace bundled Hindi', () async {
    await strings.setLang(HlLang.hi);
    strings.applyAdmin(const TextsAnswer(
      texts: <String, String>{'order_chat.send': 'भेज दो', 'test.only_left': 'Only {n} left!'},
      missing: <String>{'test.only_left'},
    ));
    expect(tr('Send'), 'भेज दो');
    expect(tr('Only {n} left', <String, Object?>{'n': 2}), 'सिर्फ़ 2 बचे');
    await strings.setLang(HlLang.en);
    strings.applyAdmin(const TextsAnswer(texts: <String, String>{'test.only_left': 'Just {n} left'}));
    expect(tr('Only {n} left', <String, Object?>{'n': 2}), 'Just 2 left');
    expect(strings.textByKey('test.only_left', 'x'), 'Just {n} left');
  });

  test('the choice is kept on the phone', () async {
    final MemoryCache cache = MemoryCache();
    await HlStrings(cache: cache).setLang(HlLang.mr);
    final HlStrings again = HlStrings(cache: cache);
    await again.loadSaved();
    expect(again.lang, HlLang.mr);
  });

  testWidgets('switching the language rebuilds even const widgets at once', (WidgetTester tester) async {
    await tester.pumpWidget(LanguageRebuilder(
      strings: strings,
      builder: (BuildContext c, HlLang lang) => MaterialApp(locale: lang.locale, home: const Scaffold(body: _SendLabel())),
    ));
    expect(find.text('Send'), findsOneWidget);
    await strings.setLang(HlLang.hi);
    await tester.pump();
    expect(find.text('भेजें'), findsOneWidget);
    await strings.setLang(HlLang.mr);
    await tester.pump();
    expect(find.text('पाठवा'), findsOneWidget);
  });

  testWidgets('the picker lists each language in its own script and switches', (WidgetTester tester) async {
    await tester.pumpWidget(_wrap(LanguagePicker(strings: strings)));
    expect(find.text('हिंदी'), findsOneWidget);
    expect(find.text('मराठी'), findsOneWidget);
    await tester.tap(find.text('मराठी'));
    await tester.pump();
    expect(strings.lang, HlLang.mr);
  });

  test('the kit table is whole and every kit tr() line is in it', () {
    checkTable(kitTexts);
    final Set<String> bundled = kitTexts.map((HlText t) => t.en).toSet();
    final Set<String> missing = trLiterals('lib/src').difference(bundled);
    expect(missing, isEmpty, reason: 'kit lines without Hindi/Marathi: $missing');
  });

  group('3D viewer', () {
    const MediaView photo = MediaView(id: 'p', kind: 'image', url: 'https://cdn.example.in/p.webp');
    const MediaView model = MediaView(id: 'm', kind: 'model', url: 'https://cdn.example.in/m/chair.glb', fallback: photo);

    test('offered only for a https GLB on a high-tier phone', () {
      expect(canShow3d(model, DeviceTier.high), isTrue);
      expect(canShow3d(model, DeviceTier.mid), isFalse);
      expect(canShow3d(model, DeviceTier.low), isFalse);
      expect(canShow3d(photo, DeviceTier.high), isFalse);
      expect(canShow3d(null, DeviceTier.high), isFalse);
      expect(safeModelUrl('https://cdn.example.in/a.GLB'), isTrue);
      expect(safeModelUrl('https://cdn.example.in/a.gltf'), isFalse);
      expect(safeModelUrl('javascript:alert(1)//.glb'), isFalse);
      expect(safeModelUrl('file:///sdcard/a.glb'), isFalse);
    });

    test('the page escapes the address and the script cannot close its tag', () {
      final String html = viewerHtml(
        script: 'let a = "</script><script>bad()</script>";',
        modelUrl: 'https://cdn.example.in/m.glb";alert(1);"',
        poster: 'https://cdn.example.in/p.webp',
        background: const Color(0xFF101418),
        autoRotate: false,
      );
      expect(html, contains(r'm.src = "https://cdn.example.in/m.glb\";alert(1);\"";'));
      expect(html.contains('</script><script>bad()'), isFalse);
      expect(html, contains('background:#101418'));
      expect(html.contains('auto-rotate'), isFalse, reason: 'reduced motion keeps the model still');
    });

    testWidgets('without a WebView the product photo shows with a calm line', (WidgetTester tester) async {
      await tester.pumpWidget(_wrap(const ModelView(model: model, background: Color(0xFFFFFFFF), label: 'Chair')));
      expect(find.text('The 3D view could not open here. This is the product photo.'), findsOneWidget);
      expect(find.byType(HlImage), findsOneWidget);
    });
  });
}

/// _wrap puts [child] in a themed page.
Widget _wrap(Widget child) => MaterialApp(
      home: HlTheme(data: HlThemeData(tokens: builtInTokens, isNight: false, tier: DeviceTier.high, reduceMotion: false), child: Scaffold(body: child)),
    );

/// _SendLabel is a const widget whose text must still change with the language.
class _SendLabel extends StatelessWidget {
  const _SendLabel();

  @override
  Widget build(BuildContext context) => Text(tr('Send'));
}
