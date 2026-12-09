// Tests for the touch motion: tiles that tilt towards the finger, neighbours that lean away from it
// (the touch field), the scroll lean, the spring menu and the >>> chevrons, and that all of it is
// switched off in reduce motion and on low-tier phones.

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hl_kit/hl_kit.dart';

/// wrap puts [child] inside a themed app with a lean scope (as HlPage and the app shells do).
Widget wrap(Widget child, {DeviceTier tier = DeviceTier.mid, bool reduce = false}) {
  final HlThemeData data = HlThemeData(tokens: builtInTokens, isNight: false, tier: tier, reduceMotion: reduce);
  return MaterialApp(
    theme: data.material(),
    home: MediaQuery(
      data: const MediaQueryData(size: Size(390, 844)),
      child: HlTheme(data: data, child: Scaffold(body: LeanScope(child: child))),
    ),
  );
}

/// grid is two tiles side by side and one below, each 160 × 120.
Widget grid({VoidCallback? onTap}) => Padding(
      padding: const EdgeInsets.all(20),
      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
        Row(children: <Widget>[
          SizedBox(width: 160, height: 120, child: BentoTile(key: const Key('a'), title: 'A', onTap: onTap ?? () {})),
          const SizedBox(width: 10),
          SizedBox(width: 160, height: 120, child: BentoTile(key: const Key('b'), title: 'B', onTap: onTap ?? () {})),
        ]),
        const SizedBox(height: 10),
        SizedBox(width: 160, height: 120, child: BentoTile(key: const Key('c'), title: 'C', onTap: onTap ?? () {})),
      ]),
    );

/// transformOf returns the matrix of the first Transform inside the widget with [key] that is not
/// the identity, or the identity when the widget is flat.
Matrix4 transformOf(WidgetTester tester, Key key) {
  for (final Transform t in tester.widgetList<Transform>(find.descendant(of: find.byKey(key), matching: find.byType(Transform), matchRoot: true))) {
    if (!t.transform.isIdentity()) {
      return t.transform;
    }
  }
  // The lean sits above the tile, so look at the Transforms that hold the tile too.
  for (final Transform t in tester.widgetList<Transform>(find.ancestor(of: find.byKey(key), matching: find.byType(Transform)))) {
    if (!t.transform.isIdentity()) {
      return t.transform;
    }
  }
  return Matrix4.identity();
}

/// tilted is true when any Transform at or around the tile [key] moves points of the flat surface.
bool tilted(WidgetTester tester, Key key) {
  final Matrix4 m = transformOf(tester, key);
  for (final Offset p in const <Offset>[Offset(10, 10), Offset(150, 110)]) {
    if ((MatrixUtils.transformPoint(m, p) - p).distance > 0.01) {
      return true;
    }
  }
  return false;
}

void main() {
  test('the touch field pushes neighbours away from the finger, fading with distance', () {
    const Rect card = Rect.fromLTWH(200, 0, 100, 100);
    expect(fieldPushFor(card: card, finger: null), FieldPush.none);
    expect(fieldPushFor(card: card, finger: const Offset(250, 50)), FieldPush.none, reason: 'the card under the finger answers it itself');
    final FieldPush near = fieldPushFor(card: card, finger: const Offset(150, 50));
    final FieldPush far = fieldPushFor(card: card, finger: const Offset(20, 50));
    expect(near.dx, closeTo(1, 0.001), reason: 'a card right of the finger leans to the right, away from it');
    expect(near.strength, greaterThan(far.strength));
    expect(fieldPushFor(card: card, finger: const Offset(-400, 50)), FieldPush.none, reason: 'beyond the reach nothing moves');
  });

  test('scroll lean grows with speed and is capped', () {
    expect(leanFor(0), 0);
    expect(leanFor(fullLeanPixels / 2), closeTo(0.5, 0.001));
    expect(leanFor(1000), 1);
    expect(leanFor(-1000), -1);
  });

  test('menu finger position maps to items', () {
    expect(menuIndexAt(-1, 3), isNull);
    expect(menuIndexAt(10, 3), 0);
    expect(menuIndexAt(springMenuItemHeight + 1, 3), 1);
    expect(menuIndexAt(springMenuItemHeight * 3 + 1, 3), isNull);
  });

  testWidgets('a pressed tile tilts towards the finger and its neighbours lean away; all spring back', (WidgetTester tester) async {
    await tester.pumpWidget(wrap(grid()));
    await tester.pump();
    expect(tilted(tester, const Key('a')), isFalse);
    expect(tilted(tester, const Key('b')), isFalse);

    // Press near tile A's top-left corner and hold.
    final Offset corner = tester.getTopLeft(find.byKey(const Key('a'))) + const Offset(20, 20);
    final TestGesture finger = await tester.startGesture(corner);
    await tester.pump(const Duration(milliseconds: 150));
    await tester.pump(const Duration(milliseconds: 200));
    expect(tilted(tester, const Key('a')), isTrue, reason: 'the pressed tile leans towards the finger');
    expect(tilted(tester, const Key('b')), isTrue, reason: 'the neighbour leans away from the finger');
    expect(tilted(tester, const Key('c')), isTrue, reason: 'the tile below leans away too');

    await finger.up();
    await tester.pumpAndSettle();
    expect(tilted(tester, const Key('a')), isFalse, reason: 'released tiles settle flat');
    expect(tilted(tester, const Key('b')), isFalse);
  });

  testWidgets('tap still works through the motion', (WidgetTester tester) async {
    int taps = 0;
    await tester.pumpWidget(wrap(grid(onTap: () => taps++)));
    await tester.tap(find.byKey(const Key('b')));
    await tester.pumpAndSettle();
    expect(taps, 1);
  });

  for (final (String name, DeviceTier tier, bool reduce) in <(String, DeviceTier, bool)>[
    ('reduce motion', DeviceTier.high, true),
    ('a low-tier phone', DeviceTier.low, false),
  ]) {
    testWidgets('no tilt or touch field with $name', (WidgetTester tester) async {
      await tester.pumpWidget(wrap(grid(), tier: tier, reduce: reduce));
      final TestGesture finger = await tester.startGesture(tester.getTopLeft(find.byKey(const Key('a'))) + const Offset(20, 20));
      await tester.pump(const Duration(milliseconds: 300));
      expect(tilted(tester, const Key('b')), isFalse, reason: 'neighbours stay still');
      // The pressed tile may only sink or scale (no 3D lean): its matrix has no perspective entry.
      expect(transformOf(tester, const Key('a')).entry(3, 2), 0);
      await finger.up();
      await tester.pumpAndSettle();
    });
  }

  testWidgets('spring menu: tap an item to choose it; slide and lift to choose another', (WidgetTester tester) async {
    String? chosen;
    await tester.pumpWidget(wrap(Builder(
      builder: (BuildContext c) => Center(
        child: TextButton(
          onPressed: () async {
            chosen = await showSpringMenu<String>(c, items: const <SpringMenuItem<String>>[
              SpringMenuItem<String>(value: 'share', label: 'Share', icon: Icons.share_rounded),
              SpringMenuItem<String>(value: 'invoice', label: 'Invoice'),
              SpringMenuItem<String>(value: 'help', label: 'Get help'),
            ]);
          },
          child: const Text('More'),
        ),
      ),
    )));
    await tester.tap(find.text('More'));
    await tester.pumpAndSettle();
    expect(find.text('Invoice'), findsOneWidget);
    await tester.tap(find.text('Invoice'));
    await tester.pumpAndSettle();
    expect(chosen, 'invoice');
    expect(find.text('Invoice'), findsNothing, reason: 'the menu closes after a choice');

    // Press on the first item, slide to the last, lift: the last is chosen.
    await tester.tap(find.text('More'));
    await tester.pumpAndSettle();
    final TestGesture finger = await tester.startGesture(tester.getCenter(find.text('Share')));
    await tester.pump();
    await finger.moveTo(tester.getCenter(find.text('Get help')));
    await tester.pump(const Duration(milliseconds: 200));
    await finger.up();
    await tester.pumpAndSettle();
    expect(chosen, 'help');
  });

  test('chevrons rest evenly lit and light up one after another while sweeping', () {
    expect(chevronOpacity(0, 0.5, running: false), 0.7);
    final double first = chevronOpacity(0, 0.25, running: true);
    final double last = chevronOpacity(2, 0.25, running: true);
    expect(first, greaterThan(last), reason: 'the light reaches the first chevron before the last');
  });

  testWidgets('the main button sweeps its chevrons and then rests (no endless animation)', (WidgetTester tester) async {
    await tester.pumpWidget(wrap(Padding(padding: const EdgeInsets.all(20), child: PrimaryPill(label: 'Place order', onPressed: () {}))));
    await tester.pump();
    expect(find.byType(ChevronFlow), findsOneWidget);
    // pumpAndSettle would time out if anything looped forever.
    await tester.pumpAndSettle();
  });
}
