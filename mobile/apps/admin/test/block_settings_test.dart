// The block settings panel: its rows come from the server's field list, every setting is written
// at its usual value, and a change is sent back as the whole block.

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
    <String, dynamic>{'type': 'inline_contextual_banner', 'data_ref_kinds': <dynamic>[], 'card_variants': <dynamic>[], 'title_required': false, 'action_required': false},
  ],
  'fields': <String, dynamic>{
    'inline_contextual_banner': <dynamic>[
      <String, dynamic>{'key': 'title', 'label': 'Title', 'kind': 'words', 'default': <String, dynamic>{'en': '', 'hi': '', 'mr': ''}},
      <String, dynamic>{
        'key': 'variant',
        'label': 'Kind of banner',
        'kind': 'choice',
        'default': 'inline',
        'options': <dynamic>[
          <String, dynamic>{'value': 'inline', 'label': 'In the page'},
          <String, dynamic>{'value': 'popup', 'label': 'Popup over the page'},
        ],
      },
      <String, dynamic>{'key': 'bg', 'label': 'Background colour', 'kind': 'colour', 'default': ''},
      <String, dynamic>{'key': 'include_services', 'label': 'Also show bookable services', 'kind': 'toggle', 'default': false},
    ],
  },
  'field_labels': <String, dynamic>{},
};

void main() {
  test('fillBlock writes every setting at its usual value and keeps set ones', () {
    final Map<String, dynamic> b = fillBlock(<String, dynamic>{
      'id': 'inline1',
      'type': 'inline_contextual_banner',
      'props': <String, dynamic>{'variant': 'popup'},
    }, _catalogue);
    final Map<String, dynamic> p = b['props'] as Map<String, dynamic>;
    expect(p['variant'], 'popup');
    expect(p['bg'], '');
    expect(p['include_services'], false);
    expect(p['title'], <String, dynamic>{'en': '', 'hi': '', 'mr': ''});
  });

  testWidgets('the panel shows the server settings inline and sends the whole block on a change', (WidgetTester tester) async {
    final Session session = Session(AdminApi(base: 'https://test.local', web: true, client: _Quiet()))..state = SessionState.signedIn;
    final HlThemeData theme = HlThemeData(tokens: builtInTokens, isNight: false, tier: DeviceTier.high, reduceMotion: true);
    Map<String, dynamic>? sent;
    await tester.pumpWidget(MaterialApp(
      theme: theme.material(),
      builder: (BuildContext context, Widget? child) => HlTheme(data: theme, child: child ?? const SizedBox.shrink()),
      home: Scaffold(
        body: BlockSettingsPanel(
          session: session,
          block: const <String, dynamic>{'id': 'inline1', 'type': 'inline_contextual_banner', 'props': <String, dynamic>{}},
          catalogue: _catalogue,
          takenIds: const <String>{},
          onChanged: (Map<String, dynamic> b) => sent = b,
        ),
      ),
    ));
    await tester.pumpAndSettle();
    // The look settings are on the Style tab, as controls on the panel (no windows).
    await tester.tap(find.text('Style'));
    await tester.pumpAndSettle();
    expect(find.text('Kind of banner'), findsOneWidget);
    expect(find.text('In the page'), findsOneWidget);
    await tester.tap(find.text('Popup over the page'));
    await tester.pumpAndSettle();
    expect(find.byType(Dialog), findsNothing);
    expect((sent!['props'] as Map<String, dynamic>)['variant'], 'popup');
    await tester.tap(find.text('Also show bookable services'));
    await tester.pumpAndSettle();
    final Map<String, dynamic> p = sent!['props'] as Map<String, dynamic>;
    expect(p['include_services'], true);
    expect(p['variant'], 'popup');
    expect(p['bg'], '');
  });
}
