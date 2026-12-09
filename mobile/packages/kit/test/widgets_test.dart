// Widget tests for the kit components, in Day and Night, at text scales 1.0 and 1.3.

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hl_kit/hl_kit.dart';

/// wrap puts [child] inside a themed app (Day or Night, chosen text scale, chosen tier).
Widget wrap(Widget child, {bool night = false, double scale = 1.0, DeviceTier tier = DeviceTier.mid, bool reduce = false}) {
  final HlThemeData data = HlThemeData(tokens: builtInTokens, isNight: night, tier: tier, reduceMotion: reduce);
  return MaterialApp(
    theme: data.material(),
    home: MediaQuery(
      data: MediaQueryData(size: const Size(390, 844), textScaler: TextScaler.linear(scale)),
      child: HlTheme(data: data, child: Scaffold(body: child)),
    ),
  );
}

void main() {
  for (final bool night in <bool>[false, true]) {
    for (final double scale in <double>[1.0, 1.3]) {
      testWidgets('kit gallery renders without overflow (night=$night, scale=$scale)', (WidgetTester tester) async {
        await tester.binding.setSurfaceSize(const Size(390, 1600));
        await tester.pumpWidget(wrap(
          ListView(padding: const EdgeInsets.all(16), children: <Widget>[
            PrimaryPill(label: 'Pay ₹540 · Place order', onPressed: () {}),
            const SizedBox(height: 8),
            const PrimaryPill(label: 'Continue', onPressed: null, disabledReason: 'Choose a size first'),
            const SizedBox(height: 8),
            SecondaryButton(label: 'Cancel order', danger: true, onPressed: () {}),
            AddStepper(qty: 0, maxQty: 3, onChanged: (_) {}),
            AddStepper(qty: 3, maxQty: 3, onChanged: (_) {}),
            SizeGrid(options: const <SizeOption>[SizeOption(label: 'UK 7', available: true), SizeOption(label: 'UK 8', available: false)], selected: 'UK 7', onSelected: (_) {}),
            const EtaChip(minutes: 12),
            const StatCard(label: 'Open orders', value: '12', unit: 'orders', progress: 0.4),
            const DocumentCard(title: 'Driving licence', status: DocStatus.review),
            const PolicyTile(icon: Icons.assignment_return_rounded, title: '7-day returns', body: 'Size or defect, with a photo.'),
            const StepLine(steps: <StepItem>[
              StepItem(title: 'Confirmed', state: StepPhase.done, time: '6:20 pm'),
              StepItem(title: 'Packing', state: StepPhase.current),
              StepItem(title: 'Delivered', state: StepPhase.future),
            ]),
            SizedBox(height: 120, child: BasketPill(items: 3, subtotalPaise: 54000, onTap: () {}, storeName: 'Ram Stores')),
          ]),
          night: night,
          scale: scale,
        ));
        await tester.pump(const Duration(milliseconds: 400));
        final Object? problem = tester.takeException();
        if (problem is FlutterError) {
          debugPrint(problem.diagnostics.map((DiagnosticsNode d) => d.toString()).join(' | '));
        }
        expect(problem, isNull);
        expect(find.text('Choose a size first'), findsOneWidget);
        expect(find.text('Limit 3 per order'), findsOneWidget);
        await tester.binding.setSurfaceSize(null);
      });
    }
  }

  testWidgets('ADD becomes Added, then the stepper', (WidgetTester tester) async {
    int qty = 0;
    await tester.pumpWidget(wrap(StatefulBuilder(
      builder: (BuildContext c, StateSetter set) => Center(child: AddStepper(qty: qty, maxQty: 5, onChanged: (int v) => set(() => qty = v), productName: 'Atta')),
    )));
    await tester.tap(find.text('Add'));
    await tester.pump();
    expect(qty, 1);
    expect(find.text('Added'), findsOneWidget);
    await tester.pump(const Duration(milliseconds: 900));
    await tester.pumpAndSettle();
    expect(find.text('1'), findsOneWidget);
  });

  testWidgets('glass dock selects tabs and takes a new Basket tab', (WidgetTester tester) async {
    String selected = 'home';
    List<DockItem> items = const <DockItem>[
      DockItem(id: 'home', icon: Icons.home_outlined, activeIcon: Icons.home_rounded, label: 'Home'),
      DockItem(id: 'orders', icon: Icons.receipt_long_outlined, activeIcon: Icons.receipt_long_rounded, label: 'Orders'),
    ];
    late StateSetter setOuter;
    await tester.pumpWidget(wrap(StatefulBuilder(builder: (BuildContext c, StateSetter set) {
      setOuter = set;
      return Align(alignment: Alignment.bottomCenter, child: GlassDock(items: items, selectedId: selected, onSelected: (String id) => set(() => selected = id)));
    }), tier: DeviceTier.high));
    await tester.tap(find.text('Orders'));
    await tester.pumpAndSettle();
    expect(selected, 'orders');
    setOuter(() => items = <DockItem>[...items, const DockItem(id: 'basket', icon: Icons.shopping_bag_outlined, activeIcon: Icons.shopping_bag, label: 'Basket', badge: 2)]);
    await tester.pumpAndSettle();
    expect(find.text('Basket'), findsOneWidget);
    expect(find.text('2'), findsOneWidget);
  });

  testWidgets('slide to confirm runs once when dragged to the end', (WidgetTester tester) async {
    int runs = 0;
    await tester.pumpWidget(wrap(Padding(
      padding: const EdgeInsets.all(16),
      child: SlideToConfirm(label: 'Slide to confirm pickup', onConfirmed: () async => runs++),
    )));
    final TestGesture g = await tester.startGesture(tester.getCenter(find.byIcon(Icons.keyboard_double_arrow_right_rounded)));
    for (int i = 0; i < 30; i++) {
      await g.moveBy(const Offset(30, 0));
      await tester.pump(const Duration(milliseconds: 16));
    }
    await g.up();
    await tester.pumpAndSettle();
    expect(runs, 1);
  });

  testWidgets('a short drag does not confirm', (WidgetTester tester) async {
    int runs = 0;
    await tester.pumpWidget(wrap(Padding(
      padding: const EdgeInsets.all(16),
      child: SlideToConfirm(label: 'Slide to deliver', onConfirmed: () async => runs++),
    )));
    await tester.drag(find.byIcon(Icons.keyboard_double_arrow_right_rounded), const Offset(60, 0));
    await tester.pumpAndSettle();
    expect(runs, 0);
  });

  testWidgets('undo bar: cancel stops the order being sent', (WidgetTester tester) async {
    bool sent = false, cancelled = false;
    await tester.pumpWidget(wrap(UndoBar(seconds: 5, label: 'Placing your order…', onDone: () => sent = true, onCancel: () => cancelled = true)));
    await tester.pump(const Duration(seconds: 2));
    await tester.tap(find.text('Cancel'));
    await tester.pump(const Duration(seconds: 5));
    expect(cancelled, isTrue);
    expect(sent, isFalse);
  });

  testWidgets('undo bar sends when the window ends', (WidgetTester tester) async {
    bool sent = false;
    await tester.pumpWidget(wrap(UndoBar(seconds: 3, label: 'Placing your order…', onDone: () => sent = true, onCancel: () {})));
    await tester.pump(const Duration(seconds: 3, milliseconds: 50));
    expect(sent, isTrue);
  });

  testWidgets('reduce motion and low tier show the Lottie still frame (no ticking)', (WidgetTester tester) async {
    await tester.pumpWidget(wrap(const Center(child: HlLottie(catalogueKey: 'cust.pay.processing')), reduce: true));
    await tester.pump();
    expect(tester.hasRunningAnimations, isFalse);
  });

  testWidgets('card deck fans open on tap and opens a card on the second tap', (WidgetTester tester) async {
    String? opened;
    await tester.pumpWidget(wrap(SingleChildScrollView(
      child: CardDeck(cards: <DeckCard>[
        for (final String id in <String>['a', 'b', 'c']) DeckCard(id: id, label: 'Order $id', onOpen: () => opened = id, builder: (_) => Text('Card $id')),
      ]),
    )));
    await tester.tap(find.text('Card a'));
    await tester.pumpAndSettle();
    expect(opened, isNull);
    await tester.tap(find.text('Card b'));
    await tester.pumpAndSettle();
    expect(opened, 'b');
  });

  test('verticalOf: directory mode wins; scrap, docs, booking, mobility and retail by what the service sells', () {
    ServiceTab tab(String key, String soldAs, [String mode = 'transactional']) => ServiceTab.fromJson(<String, dynamic>{'key': key, 'sold_as': soldAs, 'mode': mode});
    expect(verticalOf(tab('food', 'product', 'directory_lead_gen')), Vertical.directory);
    expect(verticalOf(tab('food', 'product')), Vertical.retail);
    expect(verticalOf(tab('garden_farm', 'product')), Vertical.retail);
    expect(verticalOf(tab('scrap', 'logistics')), Vertical.scrap);
    expect(verticalOf(tab('legal_docs', 'booking')), Vertical.docs);
    expect(verticalOf(tab('community', 'booking')), Vertical.booking);
    expect(verticalOf(tab('transport', 'logistics')), Vertical.mobility);
    expect(verticalOf(tab('parcel', 'logistics')), Vertical.mobility);
    expect(tab('essentials', 'product').isDirectory, isFalse);
  });

  test('a directory business never sends the customer\'s details: neutral WhatsApp text, plain dialler link', () {
    final DirectoryBusiness b = DirectoryBusiness.fromJson(<String, dynamic>{'store_id': 's1', 'store_name': 'Mess', 'phone': '9800000007', 'whatsapp': true});
    expect(b.telLink, 'tel:+919800000007');
    expect(b.whatsappLink('Hello'), 'https://wa.me/919800000007?text=Hello');
  });
}

