import 'package:flutter/widgets.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hl_kit/hl_kit.dart';

// Changing a piece's movement in the Studio makes a new animation controller; this used to throw
// "is a SingleTickerProviderStateMixin but multiple tickers were created".
void main() {
  testWidgets('a Studio piece can change its movement again and again', (WidgetTester t) async {
    for (final String kind in <String>['float', 'pop', 'pulse', 'zoom', 'none', 'bounce']) {
      await t.pumpWidget(Directionality(textDirection: TextDirection.ltr, child: StudioMotion(kind: kind, child: const SizedBox(width: 10, height: 10))));
      await t.pump(const Duration(milliseconds: 100));
    }
    expect(t.takeException(), isNull);
  });
}
