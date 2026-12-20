// Two live phones at once (the Studio's Live app tab under a page opened on top) must not clash.

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hl_admin/screens/studio_live.dart';
import 'package:hl_kit/hl_kit.dart';

void main() {
  testWidgets('two running copies of the customer app can live side by side', (WidgetTester tester) async {
    tester.view.physicalSize = const Size(1600, 1000);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    final HlThemeData theme = HlThemeData(tokens: builtInTokens, isNight: false, tier: DeviceTier.high, reduceMotion: true);
    Widget phone(String slug) => SizedBox(
      width: 500,
      height: 900,
      child: StudioLivePhone(apiBase: 'http://localhost:1', slug: slug, scope: 'GLOBAL', draft: null),
    );
    await tester.pumpWidget(MaterialApp(
      theme: theme.material(),
      builder: (BuildContext context, Widget? child) => HlTheme(data: theme, child: child ?? const SizedBox.shrink()),
      home: Scaffold(body: Row(children: <Widget>[phone('home'), phone('slot:home:popup')])),
    ));
    await tester.pump(const Duration(seconds: 1));
    expect(tester.takeException(), isNull);
  });
}
