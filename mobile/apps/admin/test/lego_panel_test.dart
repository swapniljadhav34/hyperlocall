// The Studio's Edit panel for "Build your own" sections: a piece changes right on the panel (no
// windows), sizes snap, buttons take any colour, and pieces move inside each other.

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hl_admin/api.dart';
import 'package:hl_admin/screens/studio_panel.dart';
import 'package:hl_admin/screens/studio_pieces.dart';
import 'package:hl_admin/session.dart';
import 'package:hl_kit/hl_kit.dart';
import 'package:http/http.dart' as http;

class _Quiet extends http.BaseClient {
  @override
  Future<http.StreamedResponse> send(http.BaseRequest request) async =>
      http.StreamedResponse(Stream<List<int>>.value('{"items":[]}'.codeUnits), 200, headers: <String, String>{'content-type': 'application/json'});
}

Map<String, dynamic> _section() => <String, dynamic>{
  'id': 'custom1',
  'type': 'custom_section',
  'props': <String, dynamic>{
    'root': <String, dynamic>{
      'kind': 'container',
      'children': <dynamic>[
        <String, dynamic>{'kind': 'text', 'text': <String, dynamic>{'en': 'Fresh today', 'hi': '', 'mr': ''}},
        <String, dynamic>{
          'kind': 'product_rail',
          'data_ref': <String, dynamic>{'kind': 'dynamic', 'rule': 'bestsellers', 'limit': 8},
          'children': <dynamic>[cardDesign('simple')],
        },
      ],
    },
  },
};

Future<void> _show(WidgetTester tester, Widget child) async {
  tester.view.physicalSize = const Size(600, 1600);
  tester.view.devicePixelRatio = 1;
  addTearDown(tester.view.reset);
  final HlThemeData theme = HlThemeData(tokens: builtInTokens, isNight: false, tier: DeviceTier.high, reduceMotion: true);
  await tester.pumpWidget(MaterialApp(
    theme: theme.material(),
    builder: (BuildContext context, Widget? c) => HlTheme(data: theme, child: c ?? const SizedBox.shrink()),
    home: Scaffold(body: child),
  ));
  await tester.pumpAndSettle();
}

void main() {
  final Session session = Session(AdminApi(base: 'https://test.local', web: true, client: _Quiet()))..state = SessionState.signedIn;

  testWidgets('words and size change on the panel, with no windows', (WidgetTester tester) async {
    Map<String, dynamic> block = _section();
    String path = 'r.0';
    await _show(
      tester,
      StatefulBuilder(
        builder: (BuildContext context, StateSetter again) => LegoPanel(
          session: session,
          block: block,
          path: path,
          onSelect: (String p) => again(() => path = p),
          onChanged: (Map<String, dynamic> next, {String? select}) => again(() {
            block = next;
            if (select != null) {
              path = select;
            }
          }),
        ),
      ),
    );
    expect(find.text('Text · Fresh today'), findsWidgets);
    await tester.enterText(find.byType(TextField).first, 'Fresh fruit today');
    await tester.pumpAndSettle();
    Map<String, dynamic> text() => legoAt(asMap(asMap(block['props'])['root']), 'r.0')!;
    expect(legoText(text()['text']), 'Fresh fruit today');

    await tester.tap(find.text('Style'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Large'));
    await tester.pumpAndSettle();
    expect(text()['width'], 'l', reason: 'sizes snap to Small / Medium / Large / Full');
    expect(find.byType(Dialog), findsNothing);
  });

  testWidgets('a button inside a card takes its own colour', (WidgetTester tester) async {
    Map<String, dynamic> block = _section();
    // r.1 is the product row, r.1.0 its card, the card's last part a row with the Add button.
    final Map<String, dynamic> root = asMap(asMap(block['props'])['root']);
    final String add = legoTreeRows(root).firstWhere(((String, int, Map<String, dynamic>) r) => r.$3['kind'] == 'add_button').$1;
    await _show(
      tester,
      StatefulBuilder(
        builder: (BuildContext context, StateSetter again) => LegoPanel(
          session: session,
          block: block,
          path: add,
          onSelect: (_) {},
          onChanged: (Map<String, dynamic> next, {String? select}) => again(() => block = next),
        ),
      ),
    );
    await tester.tap(find.text('Style'));
    await tester.pumpAndSettle();
    expect(find.text('Purple (usual)'), findsOneWidget, reason: 'buttons start in the purple gradient');
    await tester.tap(find.text('One colour'));
    await tester.pumpAndSettle();
    final Map<String, dynamic> b = legoAt(asMap(asMap(block['props'])['root']), add)!;
    expect(b['bg_color'], isNotEmpty);
    expect(b['bg_end_color'], isNull);
  });

  test('pieces add, move inside each other and come out again', () {
    final Map<String, dynamic> root = legoCopy(asMap(asMap(_section()['props'])['root']));
    expect(legoCount(root), greaterThan(5));
    expect(legoListCount(root), 1);
    // A Box after the text, then the text moved into the box.
    final String? box = legoInsert(root, 'r', <String, dynamic>{'kind': 'container', 'children': <dynamic>[]}, index: 1);
    expect(box, 'r.1');
    final String? moved = legoMove(root, 'r.0', 'r.1', 'inside');
    expect(moved, 'r.0.0');
    expect(legoAt(root, 'r.0')!['kind'], 'container');
    expect(legoText(legoAt(root, 'r.0.0')!['text']), 'Fresh today');
    // A piece can't go inside itself.
    expect(legoMove(root, 'r.0', 'r.0.0', 'inside'), isNull);
    final Map<String, dynamic>? gone = legoRemove(root, 'r.0.0');
    expect(gone?['kind'], 'text');
    expect(legoDepth('r.1.0.2.1'), 5);
  });

  test('the six starting cards are made of card parts', () {
    for (final (String id, String _, String _) in cardDesigns) {
      final Map<String, dynamic> c = cardDesign(id);
      expect(c['kind'], 'product_card');
      final List<String> kinds = <String>[for (final (String _, int _, Map<String, dynamic> n) in legoTreeRows(c)) asString(n['kind'])];
      expect(kinds, contains('item_photo'), reason: id);
      expect(kinds.any((String k) => k == 'item_price'), isTrue, reason: id);
    }
    expect(legoPieces.map((LegoPiece p) => p.group).toSet(), pieceGroups.toSet());
  });

  testWidgets('in a slide-up sheet, tapping a piece it sits in opens that piece', (WidgetTester tester) async {
    final Map<String, dynamic> block = _section();
    String path = 'r.1.0';
    final ValueNotifier<int> redraw = ValueNotifier<int>(0);
    addTearDown(redraw.dispose);
    await _show(
      tester,
      Builder(
        builder: (BuildContext page) => TextButton(
          onPressed: () => showModalBottomSheet<void>(
            context: page,
            isScrollControlled: true,
            builder: (BuildContext c) => ValueListenableBuilder<int>(
              valueListenable: redraw,
              builder: (BuildContext c, int _, Widget? _) => LegoPanel(
                session: session,
                block: block,
                path: path,
                onSelect: (String p) {
                  path = p;
                  redraw.value++;
                },
                onChanged: (Map<String, dynamic> next, {String? select}) {},
              ),
            ),
          ),
          child: const Text('open'),
        ),
      ),
    );
    await tester.tap(find.text('open'));
    await tester.pumpAndSettle();
    expect(find.text('Whole section'), findsOneWidget);
    await tester.tap(find.text('Whole section'));
    await tester.pumpAndSettle();
    expect(path, 'r');
    expect(find.text('Whole section'), findsWidgets);
    await tester.tap(find.text('Style'));
    await tester.pumpAndSettle();
    expect(tester.takeException(), isNull);
  });

  testWidgets('No space takes away all spacing, and 0 stays 0', (WidgetTester tester) async {
    Map<String, dynamic> block = _section();
    await _show(
      tester,
      StatefulBuilder(
        builder: (BuildContext context, StateSetter again) => LegoPanel(
          session: session,
          block: block,
          path: 'r',
          onSelect: (_) {},
          onChanged: (Map<String, dynamic> next, {String? select}) => again(() => block = next),
        ),
      ),
    );
    await tester.tap(find.text('Style'));
    await tester.pumpAndSettle();
    await tester.ensureVisible(find.text('No space anywhere in this section'));
    await tester.tap(find.text('No space anywhere in this section'));
    await tester.pumpAndSettle();
    final Map<String, dynamic> root = asMap(asMap(block['props'])['root']);
    for (final String p in <String>['r', 'r.0', 'r.1', 'r.1.0']) {
      final Map<String, dynamic> n = legoAt(root, p)!;
      expect(<Object?>[n['pad'], n['margin'], n['gap']], <Object?>[0, 0, 0], reason: p);
    }
    expect(tester.takeException(), isNull);
  });

  testWidgets('Add inside, Where it sits and A smart list work on the Edit panel', (WidgetTester tester) async {
    Map<String, dynamic> block = _section();
    String path = 'r';
    final List<String> added = <String>[];
    await _show(
      tester,
      StatefulBuilder(
        builder: (BuildContext context, StateSetter again) => LegoPanel(
          session: session,
          block: block,
          path: path,
          onAdd: (LegoPiece p) => added.add(p.id),
          onSelect: (String p) => again(() => path = p),
          onChanged: (Map<String, dynamic> next, {String? select}) => again(() => block = next),
        ),
      ),
    );
    // The whole section holds pieces: its Content ends with Add inside, without card parts.
    await tester.ensureVisible(find.text('Add inside'));
    expect(find.text('Item name'), findsNothing);
    await tester.tap(find.text('Badge'));
    expect(added, <String>['badge']);

    // A text piece: put it on top of the box, at the top right.
    path = 'r.0';
    await _show(
      tester,
      StatefulBuilder(
        builder: (BuildContext context, StateSetter again) => LegoPanel(
          session: session,
          block: block,
          path: path,
          onAdd: (LegoPiece p) => added.add(p.id),
          onSelect: (String p) => again(() => path = p),
          onChanged: (Map<String, dynamic> next, {String? select}) => again(() => block = next),
        ),
      ),
    );
    expect(find.text('Add next to it'), findsOneWidget);
    await tester.tap(find.text('Style'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('On top · top right'));
    await tester.pumpAndSettle();
    expect(legoAt(asMap(asMap(block['props'])['root']), 'r.0')!['over'], 'top_right');
    // Words get no picture background; boxes and cards do.
    expect(find.text('Picture'), findsNothing);

    // The product row: A smart list, then pick which one.
    path = 'r.1';
    await _show(
      tester,
      StatefulBuilder(
        builder: (BuildContext context, StateSetter set) => LegoPanel(
          session: session,
          block: block,
          path: path,
          onSelect: (_) {},
          onChanged: (Map<String, dynamic> next, {String? select}) => set(() => block = next),
        ),
      ),
    );
    await tester.tap(find.text('Content'));
    await tester.pumpAndSettle();
    await tester.ensureVisible(find.text('A smart list'));
    await tester.tap(find.text('A smart list'));
    await tester.pumpAndSettle();
    await tester.ensureVisible(find.text('Biggest discounts'));
    await tester.tap(find.text('Biggest discounts'));
    await tester.pumpAndSettle();
    expect(asMap(legoAt(asMap(asMap(block['props'])['root']), 'r.1')!['data_ref'])['rule'], 'top_discount');
    expect(tester.takeException(), isNull);
  });

  testWidgets('pieces can be dragged from the panel, a tip card has its words, and a piece gets an exact width and movement', (WidgetTester tester) async {
    Map<String, dynamic> block = _section();
    final Map<String, dynamic> root = asMap(asMap(block['props'])['root']);
    (root['children'] as List<dynamic>).add(<String, dynamic>{'kind': 'tip', 'text': <String, dynamic>{'en': 'Tap a deal', 'hi': '', 'mr': ''}});
    final String tip = 'r.${(root['children'] as List<dynamic>).length - 1}';
    String path = 'r';
    Widget panel() => StatefulBuilder(
          builder: (BuildContext context, StateSetter again) => LegoPanel(
            session: session,
            block: block,
            path: path,
            onAdd: (_) {},
            onSelect: (String p) => again(() => path = p),
            onChanged: (Map<String, dynamic> next, {String? select}) => again(() => block = next),
          ),
        );
    await _show(tester, panel());
    // Every piece in Add inside can be dragged onto the phone; the Tip card is one of them.
    await tester.ensureVisible(find.text('Add inside'));
    expect(find.byType(Draggable<LegoPiece>), findsWidgets);
    expect(find.text('Tip card'), findsWidgets);

    path = tip;
    await _show(tester, panel());
    expect(find.text('Tip words'), findsOneWidget);
    await tester.tap(find.text('Style'));
    await tester.pumpAndSettle();
    await tester.ensureVisible(find.text('Exact'));
    await tester.tap(find.text('Exact'));
    await tester.pumpAndSettle();
    Map<String, dynamic> piece() => legoAt(asMap(asMap(block['props'])['root']), tip)!;
    expect(piece()['w'], 160);
    await tester.ensureVisible(find.text('Pulses'));
    await tester.tap(find.text('Pulses'));
    await tester.pumpAndSettle();
    expect(piece()['motion'], 'pulse');
    expect(tester.takeException(), isNull);
  });
}
