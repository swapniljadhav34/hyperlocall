// The price-point list on the phone: settings in a sheet, a price point opened and its ₹ box typed
// into. It must draw without errors and send the amount in paise.

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hl_admin/api.dart';
import 'package:hl_admin/screens/studio_block_form.dart';
import 'package:hl_admin/session.dart';
import 'package:hl_kit/hl_kit.dart';
import 'package:http/http.dart' as http;

class _Quiet extends http.BaseClient {
  @override
  Future<http.StreamedResponse> send(http.BaseRequest request) async =>
      http.StreamedResponse(Stream<List<int>>.value('{}'.codeUnits), 200, headers: <String, String>{'content-type': 'application/json'});
}

const Map<String, dynamic> _catalogue = <String, dynamic>{
  'blocks': <dynamic>[
    <String, dynamic>{'type': 'price_point_strip', 'data_ref_kinds': <dynamic>[], 'card_variants': <dynamic>[], 'title_required': false, 'action_required': false},
  ],
  'fields': <String, dynamic>{
    'price_point_strip': <dynamic>[
      <String, dynamic>{
        'key': 'points',
        'label': 'Price points',
        'kind': 'list',
        'one': 'price point',
        'min': 1,
        'max': 8,
        'default': <dynamic>[],
        'starter': <String, dynamic>{'max_price_paise': 9900},
        'item': <dynamic>[
          <String, dynamic>{'key': 'max_price_paise', 'label': 'Up to (₹)', 'kind': 'rupees', 'example': '99', 'default': 9900},
          <String, dynamic>{'key': 'label', 'label': 'Words (optional)', 'kind': 'words', 'example': 'Under 99', 'default': <String, dynamic>{'en': '', 'hi': '', 'mr': ''}},
        ],
      },
    ],
  },
  'field_labels': <String, dynamic>{},
};

void main() {
  testWidgets('a price point opens and its ₹ box types in a sheet', (WidgetTester tester) async {
    tester.view.physicalSize = const Size(400, 860);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    final Session session = Session(AdminApi(base: 'https://test.local', web: true, client: _Quiet()))..state = SessionState.signedIn;
    final HlThemeData theme = HlThemeData(tokens: builtInTokens, isNight: false, tier: DeviceTier.high, reduceMotion: true);
    Map<String, dynamic> block = <String, dynamic>{
      'id': 'price1',
      'type': 'price_point_strip',
      'props': <String, dynamic>{
        'points': <dynamic>[
          for (final int p in <int>[4900, 9900, 19900, 49900]) <String, dynamic>{'max_price_paise': p},
        ],
      },
    };
    await tester.pumpWidget(MaterialApp(
      theme: theme.material(),
      builder: (BuildContext context, Widget? c) => HlTheme(data: theme, child: c ?? const SizedBox.shrink()),
      home: Builder(
        builder: (BuildContext context) => Scaffold(
          body: TextButton(
            onPressed: () => showModalBottomSheet<void>(
              context: context,
              isScrollControlled: true,
              builder: (BuildContext c) => DraggableScrollableSheet(
                expand: false,
                initialChildSize: 0.9,
                builder: (BuildContext c, ScrollController ctrl) => BlockSettingsPanel(
                  key: const ValueKey<String>('settings-price1'),
                  session: session,
                  block: block,
                  catalogue: _catalogue,
                  controller: ctrl,
                  takenIds: const <String>{},
                  onChanged: (Map<String, dynamic> b) => block = b,
                ),
              ),
            ),
            child: const Text('open'),
          ),
        ),
      ),
    ));
    await tester.tap(find.text('open'));
    await tester.pumpAndSettle();
    await tester.scrollUntilVisible(find.text('Price point 4'), 200, scrollable: find.byType(Scrollable).last);
    await tester.tap(find.text('Price point 4'));
    await tester.pumpAndSettle();
    expect(tester.takeException(), isNull);
    expect(find.textContaining('Up to (₹)', findRichText: true), findsOneWidget);
    final Finder box = find.widgetWithText(TextField, '499');
    expect(box, findsOneWidget);
    await tester.enterText(box, '599');
    await tester.pumpAndSettle();
    expect(tester.takeException(), isNull);
    expect(asMapList(asMap(block['props'])['points'])[3]['max_price_paise'], 59900);
    expect(find.textContaining('e.g. e.g.'), findsNothing);
  });
}
