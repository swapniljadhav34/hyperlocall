// Tests for legos as objects: a card made of legos repeats for every item, a button sits inside a
// card, backgrounds draw a gradient or a picture, every lego can be resized, a lego's own list
// comes from the section's parts, and the Add button takes the owner's colours.

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hl_kit/hl_kit.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';

HlApi _api() => HlApi(
      config: HlConfig(app: HlApp.customer, apiBase: 'https://test.local', appVersion: '1.0.0'),
      tokens: TokenStore(app: 'customer', box: MemorySecretBox()),
      httpClient: MockClient((http.Request r) async => http.Response('{}', 200, headers: <String, String>{'content-type': 'application/json'})),
    );

ProductCard _product(String id, String name, int price, int mrp) => ProductCard.fromJson(<String, dynamic>{
      'product_id': id,
      'name': name,
      'unit_label': '1 kg',
      'best_offer': <String, dynamic>{'offer_id': 'o$id', 'price_paise': price, 'mrp_paise': mrp, 'in_stock': true, 'max_per_order': 5},
    });

Map<String, dynamic> _l(String kind, [Map<String, dynamic> more = const <String, dynamic>{}]) => <String, dynamic>{'kind': kind, ...more};

Future<List<String>> _pump(WidgetTester tester, Map<String, dynamic> root, Hydration data, {Map<String, int>? basket}) async {
  final List<String> said = <String>[];
  final Map<String, int> qty = basket ?? <String, int>{};
  final SduiBlock block = SduiBlock.fromJson(<String, dynamic>{'id': 'b1', 'type': 'custom_section', 'props': <String, dynamic>{'root': root}});
  await tester.pumpWidget(
    HlTheme(
      data: HlThemeData(tokens: builtInTokens, isNight: false, tier: DeviceTier.high, reduceMotion: true),
      child: MaterialApp(
        home: StatefulBuilder(
          builder: (BuildContext context, StateSetter set) => SduiHost(
            repo: SduiRepo(api: _api(), cache: MemoryCache(), appVersion: '1'),
            place: const SduiPlace(22.7, 75.8),
            hooks: SduiHooks(
              onAction: (_, SduiAction a) => said.add('${a.type}:${a.target}'),
              qtyOf: (ProductCard c) => qty[c.productId] ?? 0,
              setQty: (_, ProductCard c, int q) => set(() => qty[c.productId] = q),
              version: qty.values.fold(0, (int a, int b) => a + b),
            ),
            child: Scaffold(body: SingleChildScrollView(child: SduiBlockView(block: block, initial: data))),
          ),
        ),
      ),
    ),
  );
  await tester.pump(const Duration(milliseconds: 50));
  return said;
}

void main() {
  final Hydration two = Hydration(products: <ProductCard>[_product('p1', 'Apples', 9900, 12000), _product('p2', 'Bananas', 4900, 4900)]);

  testWidgets('a product row repeats its lego card for every item, with a button inside', (WidgetTester tester) async {
    final Map<String, dynamic> card = _l('product_card', <String, dynamic>{
      'bg_color': '#FFF7E6',
      'corner': 20,
      'children': <Object>[
        _l('item_name'),
        _l('item_pack'),
        _l('item_price'),
        _l('item_mrp'),
        _l('item_discount'),
        _l('button', <String, dynamic>{'label': 'Details', 'style': 'text', 'action': <String, dynamic>{'type': 'open_search', 'target': 'fruit'}}),
        _l('add_button', <String, dynamic>{'label': 'Buy', 'bg_color': '#0B8A3E', 'shape': 'pill'}),
      ],
    });
    final List<String> said = await _pump(tester, _l('container', <String, dynamic>{'children': <Object>[_l('product_rail', <String, dynamic>{'children': <Object>[card]})]}), two);
    expect(find.text('Apples'), findsOneWidget);
    expect(find.text('Bananas'), findsOneWidget);
    expect(find.text('₹99'), findsOneWidget);
    expect(find.text('₹120'), findsOneWidget, reason: 'the crossed-out MRP shows only when it is above the price');
    expect(find.text('₹49'), findsOneWidget);
    expect(find.text('18% OFF'), findsOneWidget);
    expect(find.text('Details'), findsNWidgets(2), reason: 'the button inside the card repeats with it');
    expect(find.text('Buy'), findsNWidgets(2));
    // The Add button takes the owner's colour, not the default purple.
    final Container buy = tester.widget<Container>(find.ancestor(of: find.text('Buy').first, matching: find.byType(Container)).first);
    expect((buy.decoration! as BoxDecoration).color, const Color(0xFF0B8A3E));
    await tester.tap(find.text('Buy').first);
    await tester.pump(const Duration(milliseconds: 300));
    expect(find.text('1'), findsOneWidget, reason: 'the Add button turns into − 1 +');
    await tester.tap(find.text('Details').first);
    expect(said, contains('open_search:fruit'));
    expect(tester.takeException(), isNull);
  });

  testWidgets('a box draws a gradient, a picture background and a snapped width', (WidgetTester tester) async {
    await _pump(
      tester,
      _l('container', <String, dynamic>{
        'children': <Object>[
          _l('container', <String, dynamic>{
            'bg_color': '#1F8BE0',
            'bg_end_color': '#6D3BE6',
            'bg_angle': 'across',
            'width': 's',
            'shadow': 'soft',
            'children': <Object>[_l('text', <String, dynamic>{'text': 'Gradient box'})],
          }),
          _l('container', <String, dynamic>{
            'bg_media': <String, dynamic>{'id': 'm1', 'url': 'https://test.local/m1.webp'},
            'bg_overlay': 40,
            'pad_t': 20,
            'children': <Object>[_l('badge', <String, dynamic>{'text': 'New', 'icon': 'star'}), _l('divider'), _l('mascot', <String, dynamic>{'mascot': 'waving_hello', 'height': 60})],
          }),
        ],
      }),
      Hydration.empty,
    );
    expect(find.text('Gradient box'), findsOneWidget);
    final Finder grad = find.ancestor(of: find.text('Gradient box'), matching: find.byWidgetPredicate((Widget w) => w is Container && w.decoration is BoxDecoration && (w.decoration! as BoxDecoration).gradient != null));
    expect(grad, findsOneWidget);
    expect(tester.getSize(grad).width, 120, reason: 'width "s" snaps to 120');
    expect(find.text('New'), findsOneWidget);
    expect(find.byType(MascotView), findsOneWidget);
    expect(find.byWidgetPredicate((Widget w) => w is ColoredBox && w.color.a > 0.3 && w.color.a < 0.5), findsOneWidget, reason: 'the dark overlay on the picture');
    expect(tester.takeException(), isNull);
  });

  testWidgets("a lego's own list comes from the section's parts", (WidgetTester tester) async {
    final Hydration data = Hydration(
      products: <ProductCard>[_product('p9', 'Section item', 1000, 1000)],
      parts: <String, Hydration>{'r.1': two},
    );
    await _pump(
      tester,
      _l('container', <String, dynamic>{
        'children': <Object>[
          _l('product_card'),
          _l('grid', <String, dynamic>{
            'columns': 2,
            'data_ref': <String, dynamic>{'kind': 'dynamic', 'rule': 'ending_soon'},
            'children': <Object>[_l('product_card', <String, dynamic>{'children': <Object>[_l('item_name')]})],
          }),
          _l('text', <String, dynamic>{'text': 'Hidden words', 'hidden': true}),
        ],
      }),
      data,
    );
    expect(find.text('Section item'), findsOneWidget, reason: 'a card standing alone shows the section list');
    expect(find.text('Apples'), findsOneWidget, reason: 'the grid shows its own list');
    expect(find.text('Bananas'), findsOneWidget);
    expect(find.text('Hidden words'), findsNothing);
    expect(tester.takeException(), isNull);
  });

  testWidgets('every lego kind draws without breaking, inside a card too', (WidgetTester tester) async {
    final List<Object> all = <Object>[
      for (final String k in legoKinds)
        _l(k, <String, dynamic>{
          'text': 'w',
          'label': 'w',
          'mascot': 'waving_hello',
          'ends_at': DateTime.now().add(const Duration(hours: 3)).toIso8601String(),
          'chips': <Object>[<String, dynamic>{'label': 'c'}],
          'tabs': <Object>[<String, dynamic>{'label': 'a'}, <String, dynamic>{'label': 'b'}],
          'action': <String, dynamic>{'type': 'open_search', 'target': 'x'},
        }),
    ];
    await _pump(
      tester,
      _l('container', <String, dynamic>{
        'children': <Object>[
          ...all,
          _l('product_rail', <String, dynamic>{'children': <Object>[_l('product_card', <String, dynamic>{'children': all})]}),
        ],
      }),
      two,
    );
    expect(tester.takeException(), isNull);
  });

  testWidgets('a lego that loads its own list later can be redrawn and removed cleanly', (WidgetTester tester) async {
    final Map<String, dynamic> root = _l('container', <String, dynamic>{
      'text_color': '#1B1530',
      'children': <dynamic>[
        _l('product_rail', <String, dynamic>{
          'data_ref': <String, dynamic>{'kind': 'dynamic', 'rule': 'newest', 'limit': 4},
          'children': <dynamic>[_l('product_card', <String, dynamic>{'children': <dynamic>[_l('item_name'), _l('add_button')]})],
        }),
      ],
    });
    await _pump(tester, root, Hydration.empty);
    await tester.pump(const Duration(milliseconds: 200));
    expect(tester.takeException(), isNull);
    // The page changes (a new draft) and then goes away, as when the Studio phone restarts.
    await _pump(tester, <String, dynamic>{...root, 'pad': 8}, Hydration.empty);
    await tester.pump(const Duration(milliseconds: 200));
    await tester.pumpWidget(const SizedBox.shrink());
    expect(tester.takeException(), isNull);
  });

  testWidgets('a badge sits on top of a card at its corner and is only as wide as its words', (WidgetTester tester) async {
    final Map<String, dynamic> root = _l('container', <String, dynamic>{
      'children': <dynamic>[
        _l('container', <String, dynamic>{
          'bg_color': '#FFFFFF',
          'pad': 12,
          'children': <dynamic>[
            _l('text', <String, dynamic>{'text': 'A big card with room for a badge'}),
            _l('badge', <String, dynamic>{'text': 'SALE', 'over': 'top_right'}),
          ],
        }),
        _l('timer', <String, dynamic>{'ends_at': DateTime.now().add(const Duration(hours: 2)).toIso8601String()}),
      ],
    });
    await _pump(tester, root, Hydration.empty);
    expect(tester.takeException(), isNull);
    final Rect card = tester.getRect(find.byWidgetPredicate((Widget w) => w is Lego && w.path == 'r.0'));
    final Rect badge = tester.getRect(find.byWidgetPredicate((Widget w) => w is Lego && w.path == 'r.0.1' && w.overlaid));
    expect(badge.width, lessThan(card.width / 2));
    expect(badge.right, closeTo(card.right - 16 - 6, 2));
    expect(badge.top, lessThan(card.top + 20));
    final Rect timer = tester.getRect(find.byWidgetPredicate((Widget w) => w is Lego && w.path == 'r.1'));
    expect(timer.width, lessThan(card.width));
  });
}
