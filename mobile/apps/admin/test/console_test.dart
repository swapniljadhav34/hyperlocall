// Console tests: the shared list page (rows, search, row actions call the right route), the form
// dialog's typed values (rupees to paise, percent to basis points, lists), and that every place in
// the menu opens for the owner without an error.

import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hl_admin/api.dart';
import 'package:hl_admin/screens/resource.dart';
import 'package:hl_admin/session.dart';
import 'package:hl_admin/shell.dart';
import 'package:hl_admin/tools.dart';
import 'package:hl_kit/hl_kit.dart';
import 'package:http/http.dart' as http;

/// _Recorder answers from [routes] by path (an empty object otherwise) and keeps every request.
class _Recorder extends http.BaseClient {
  _Recorder(this.routes);

  final Map<String, Object?> routes;
  final List<String> calls = <String>[];
  final List<Object?> bodies = <Object?>[];

  @override
  Future<http.StreamedResponse> send(http.BaseRequest request) async {
    calls.add('${request.method} ${request.url.path}');
    if (request is http.Request && request.body.isNotEmpty) {
      bodies.add(jsonDecode(request.body));
    }
    final List<int> out = utf8.encode(jsonEncode(routes[request.url.path] ?? <String, dynamic>{}));
    return http.StreamedResponse(Stream<List<int>>.value(out), 200, headers: <String, String>{'content-type': 'application/json'});
  }
}

Session _session(_Recorder client, {String role = 'owner'}) {
  final AdminApi api = AdminApi(base: 'https://test.local', web: true, client: client);
  return Session(api)
    ..state = SessionState.signedIn
    ..admin = <String, dynamic>{'id': 'admin-1', 'email': 'owner@test.local', 'name': 'Owner', 'role': role};
}

/// _theme is the console's Day theme.
final HlThemeData _theme = HlThemeData(tokens: builtInTokens, isNight: false, tier: DeviceTier.high, reduceMotion: true);

Widget _wrap(Widget home) => MaterialApp(
      theme: _theme.material(),
      builder: (BuildContext context, Widget? child) => HlTheme(data: _theme, child: child ?? const SizedBox.shrink()),
      home: home,
    );

Widget _app(Widget child) => _wrap(Scaffold(body: child));

void main() {
  testWidgets('a list page shows the rows and the search narrows them', (WidgetTester tester) async {
    final _Recorder client = _Recorder(<String, Object?>{
      '/v1/admin/things': <String, dynamic>{
        'things': <Map<String, dynamic>>[
          <String, dynamic>{'id': 'a', 'name': 'Apple', 'price_paise': 12500, 'status': 'approved'},
          <String, dynamic>{'id': 'b', 'name': 'Banana', 'price_paise': 4000, 'status': 'proposed'},
        ],
      },
    });
    final ValueNotifier<String> search = ValueNotifier<String>('');
    await tester.pumpWidget(_app(ResourcePage(session: _session(client), search: search, title: 'Things', path: '/v1/admin/things', listKey: 'things')));
    await tester.pumpAndSettle();
    expect(find.text('Apple'), findsOneWidget);
    expect(find.text('Banana'), findsOneWidget);
    expect(find.text('₹125'), findsOneWidget, reason: 'a *_paise field is shown in rupees');
    search.value = 'bana';
    await tester.pumpAndSettle();
    expect(find.text('Apple'), findsNothing);
    expect(find.text('Banana'), findsOneWidget);
  });

  testWidgets('a row action calls its route and reloads the list', (WidgetTester tester) async {
    final _Recorder client = _Recorder(<String, Object?>{
      '/v1/admin/things': <String, dynamic>{
        'things': <Map<String, dynamic>>[
          <String, dynamic>{'id': 'a', 'name': 'Apple', 'status': 'proposed'},
        ],
      },
    });
    final Session s = _session(client);
    await tester.pumpWidget(_app(ResourcePage(
      session: s,
      title: 'Things',
      path: '/v1/admin/things',
      listKey: 'things',
      actions: <RowAction>[
        RowAction('Approve', (BuildContext c, Map<String, dynamic> r) => act(c, () => s.api.post('/v1/admin/things/${asString(r['id'])}/approve'), done: 'Approved.'),
            when: (Map<String, dynamic> r) => asString(r['status']) == 'proposed'),
      ],
    )));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Approve'));
    await tester.pumpAndSettle();
    expect(client.calls, contains('POST /v1/admin/things/a/approve'));
    expect(client.calls.where((String c) => c == 'GET /v1/admin/things').length, 2, reason: 'the list reloads after the action');
  });

  testWidgets('the form returns paise, basis points and lists', (WidgetTester tester) async {
    Map<String, dynamic>? got;
    await tester.pumpWidget(_app(Builder(
      builder: (BuildContext context) => TextButton(
        onPressed: () async {
          got = await askForm(context, title: 'Offer', fields: const <Field>[
            Field('value_paise', 'Amount', kind: FieldKind.rupees),
            Field('value_bp', 'Percent', kind: FieldKind.percent),
            Field('tags', 'Tags', kind: FieldKind.words),
            Field('cities', 'Cities', kind: FieldKind.numbers),
            Field('on', 'On', kind: FieldKind.toggle, initial: true),
          ]);
        },
        child: const Text('open'),
      ),
    )));
    await tester.tap(find.text('open'));
    await tester.pumpAndSettle();
    final Finder boxes = find.byType(TextField);
    await tester.enterText(boxes.at(0), '49.50');
    await tester.enterText(boxes.at(1), '12.5');
    await tester.enterText(boxes.at(2), 'diwali, gifts ,');
    await tester.enterText(boxes.at(3), '1, 2');
    await tester.tap(find.byKey(const Key('form-confirm')));
    await tester.pumpAndSettle();
    expect(got, isNotNull);
    expect(got!['value_paise'], 4950);
    expect(got!['value_bp'], 1250);
    expect(got!['tags'], <String>['diwali', 'gifts']);
    expect(got!['cities'], <int>[1, 2]);
    expect(got!['on'], true);
  });

  testWidgets('a required field keeps the form open with a message', (WidgetTester tester) async {
    Map<String, dynamic>? got;
    await tester.pumpWidget(_app(Builder(
      builder: (BuildContext context) => TextButton(
        onPressed: () async => got = await askForm(context, title: 'Note', fields: const <Field>[Field('note', 'Note', required: true)]),
        child: const Text('open'),
      ),
    )));
    await tester.tap(find.text('open'));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('form-confirm')));
    await tester.pumpAndSettle();
    expect(find.text('Note is needed.'), findsOneWidget);
    expect(got, isNull);
  });

  testWidgets('every place in the menu opens for the owner', (WidgetTester tester) async {
    tester.view.physicalSize = const Size(1600, 1400);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    final _Recorder client = _Recorder(<String, Object?>{});
    final Session s = _session(client);
    const ConsoleTools tools = ConsoleTools(saveFile: _save, pickFile: _pick, animate: false);
    await tester.pumpWidget(_wrap(AdminShell(session: s, tools: tools)));
    await tester.pump(const Duration(milliseconds: 500));
    for (final String place in <String>[
      'Overview',
      'Orders',
      'Support',
      'Catalog',
      'Marketing',
      'Studio',
      'Money',
      'Pricing & commission',
      'Places',
      'System',
    ]) {
      await tester.tap(find.text(place).first);
      await tester.pump(const Duration(milliseconds: 500));
      expect(tester.takeException(), isNull, reason: '$place opened with an error');
    }
  });
}

Future<bool> _save(String filename, List<int> bytes, String mime) async => true;

Future<PickedFile?> _pick(List<String> accept) async => null;
