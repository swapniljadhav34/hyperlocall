// Clicking a page block on the Studio phone while editing picks that block.

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hl_admin/screens/studio_live.dart';
import 'package:hl_kit/hl_kit.dart';

void main() {
  testWidgets('a click on a page block picks it', (WidgetTester tester) async {
    tester.view.physicalSize = const Size(1600, 1000);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    final HlThemeData theme = HlThemeData(tokens: builtInTokens, isNight: false, tier: DeviceTier.high, reduceMotion: true);
    final List<String> picked = <String>[];
    final Map<String, dynamic> draft = <String, dynamic>{
      'doc': <String, dynamic>{'slug': 'home', 'version': 1},
      'blocks': <dynamic>[
        <String, dynamic>{
          'id': 'b1',
          'type': 'custom_section',
          'props': <String, dynamic>{
            'root': <String, dynamic>{
              'kind': 'container',
              'children': <dynamic>[<String, dynamic>{'kind': 'text', 'text': 'Hello studio', 'size': 'big'}],
            },
          },
        },
      ],
    };
    await tester.pumpWidget(MaterialApp(
      theme: theme.material(),
      builder: (BuildContext context, Widget? child) => HlTheme(data: theme, child: child ?? const SizedBox.shrink()),
      home: Scaffold(
        body: SizedBox(
          width: 500,
          height: 900,
          child: StudioLivePhone(apiBase: 'http://localhost:1', slug: 'home', scope: 'GLOBAL', draft: draft, picking: true, frameless: true, onPick: (String id, String type, String lego) => picked.add('$id|$type')),
        ),
      ),
    ));
    for (int i = 0; i < 30; i++) {
      await tester.pump(const Duration(milliseconds: 100));
    }
    expect(find.text('Hello studio'), findsOneWidget);
    await tester.tapAt(tester.getCenter(find.text('Hello studio')));
    await tester.pump(const Duration(milliseconds: 100));
    expect(picked, <String>['b1|custom_section']);
  });
}
