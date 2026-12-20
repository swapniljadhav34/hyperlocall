// Tests for the Studio's looks on ready-made blocks: a shortcut button shows the owner's own
// picture instead of the drawn icon, a category tile takes its own words, a grid takes up to five
// cards in a row, a popup carries its own pieces and scrolls instead of overflowing, and the tip
// piece draws its words.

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

ProductCard _product(String id) => ProductCard.fromJson(<String, dynamic>{
  'product_id': id,
  'name': 'Item $id',
  'unit_label': '1 kg',
  'best_offer': <String, dynamic>{'offer_id': 'o$id', 'price_paise': 9900, 'mrp_paise': 12000, 'in_stock': true, 'max_per_order': 5},
});

const Map<String, dynamic> _pic = <String, dynamic>{'id': 'm1', 'kind': 'image', 'url': 'https://test.local/m1.webp'};

Widget _host(Widget child) => HlTheme(
  data: HlThemeData(tokens: builtInTokens, isNight: false, tier: DeviceTier.high, reduceMotion: true),
  child: MaterialApp(
    home: SduiHost(
      repo: SduiRepo(api: _api(), cache: MemoryCache(), appVersion: '1'),
      place: const SduiPlace(22.7, 75.8),
      hooks: SduiHooks(onAction: (_, _) {}, qtyOf: (_) => 0, setQty: (_, _, _) {}, version: 0),
      child: Scaffold(body: child),
    ),
  ),
);

Future<void> _block(WidgetTester tester, Map<String, dynamic> json, Hydration data) async {
  await tester.pumpWidget(
    _host(
      SingleChildScrollView(
        child: SduiBlockView(block: SduiBlock.fromJson(json), initial: data),
      ),
    ),
  );
  await tester.pump(const Duration(milliseconds: 50));
}

void main() {
  testWidgets('a shortcut button with its own picture shows the picture, not the drawn icon', (WidgetTester tester) async {
    await _block(tester, <String, dynamic>{
      'id': 'q1',
      'type': 'quick_action_strip',
      'props': <String, dynamic>{
        'tile_shape': 'circle',
        'tile_size': 'large',
        'actions': <dynamic>[
          <String, dynamic>{
            'label': 'Offers',
            'icon_media': _pic,
            'bg_color': '#FFE4F0',
            'bg_end_color': '#E40068',
            'action': <String, dynamic>{'type': 'open_screen', 'target': 'home'},
          },
          <String, dynamic>{
            'label': 'Food',
            'action': <String, dynamic>{'type': 'open_screen', 'target': 'home'},
          },
        ],
      },
    }, Hydration.empty);
    expect(find.text('Offers'), findsOneWidget);
    expect(find.byType(HlMedia), findsOneWidget, reason: 'the own picture replaces the icon on the first button');
    expect(find.byType(FluentColorIcon), findsOneWidget, reason: 'the second button keeps its drawn icon');
    expect(tester.takeException(), isNull);
  });

  testWidgets('a category tile takes the words the Studio gave it', (WidgetTester tester) async {
    await _block(
      tester,
      <String, dynamic>{
        'id': 'c1',
        'type': 'category_icon_matrix',
        'props': <String, dynamic>{
          'columns': 2,
          'tile_bg_color': '#FFF7D6',
          'tile_bg_end_color': '#FFD6E0',
          'own_tiles': <dynamic>[
            <String, dynamic>{'category_id': '7', 'label': 'Fresh fruits'},
          ],
        },
      },
      const Hydration(
        categories: <SduiTile>[
          SduiTile(id: '7', title: 'Fruits'),
          SduiTile(id: '8', title: 'Milk'),
        ],
      ),
    );
    expect(find.text('Fresh fruits'), findsOneWidget);
    expect(find.text('Fruits'), findsNothing);
    expect(find.text('Milk'), findsOneWidget);
    expect(tester.takeException(), isNull);
  });

  testWidgets('a product grid puts five cards in a row when asked', (WidgetTester tester) async {
    await _block(tester, <String, dynamic>{
      'id': 'g1',
      'type': 'product_grid_section',
      'card_variant': 'zepto_compact',
      'props': <String, dynamic>{'columns': 5},
    }, Hydration(products: <ProductCard>[for (int i = 0; i < 10; i++) _product('p$i')]));
    final List<double> tops = <double>[for (int i = 0; i < 5; i++) tester.getTopLeft(find.text('Item p$i')).dy];
    expect(tops.toSet().length, 1, reason: 'the first five cards share one row');
    expect(tester.getTopLeft(find.text('Item p5')).dy, greaterThan(tops.first), reason: 'the sixth starts the next row');
    expect(tester.takeException(), isNull);
  });

  testWidgets('a popup carries its own pieces and scrolls instead of overflowing', (WidgetTester tester) async {
    final SduiBlock popup = SduiBlock.fromJson(<String, dynamic>{
      'id': 'pop',
      'type': 'inline_contextual_banner',
      'props': <String, dynamic>{
        'variant': 'popup',
        'title': 'Big Sale Days',
        'enter': 'bounce',
        'root': <String, dynamic>{
          'kind': 'container',
          'children': <dynamic>[
            <String, dynamic>{'kind': 'tip', 'text': 'Early access for you', 'mascot': 'waving_hello'},
            for (int i = 0; i < 12; i++) <String, dynamic>{'kind': 'text', 'text': 'Deal line $i', 'size': 'title'},
          ],
        },
      },
      'action': <String, dynamic>{'type': 'open_screen', 'target': 'home'},
    });
    // The sections after a popup stay in the page.
    final SduiBlock after = SduiBlock.fromJson(<String, dynamic>{'id': 'rail', 'type': 'horizontal_product_rail'});
    expect(overlayGroups(<SduiBlock>[popup, after], 'popup'), <List<SduiBlock>>[
      <SduiBlock>[popup],
    ]);
    await tester.binding.setSurfaceSize(const Size(390, 700));
    addTearDown(() => tester.binding.setSurfaceSize(null));
    await tester.pumpWidget(_host(StudioPopupCard(group: <SduiBlock>[popup], onClose: () {})));
    await tester.pump(const Duration(milliseconds: 700));
    expect(find.text('Early access for you'), findsOneWidget);
    expect(find.text('Deal line 0'), findsOneWidget);
    expect(tester.takeException(), isNull, reason: 'a tall popup scrolls; it never overflows');
  });

  testWidgets('a tip piece is a small card with its words, as wide as they are', (WidgetTester tester) async {
    await _block(tester, <String, dynamic>{
      'id': 't1',
      'type': 'custom_section',
      'props': <String, dynamic>{
        'root': <String, dynamic>{
          'kind': 'container',
          'children': <dynamic>[
            <String, dynamic>{'kind': 'tip', 'text': 'Tap a deal', 'label': 'Ends tonight'},
            <String, dynamic>{'kind': 'tip', 'text': 'Wide tip', 'w': 300, 'motion': 'pulse'},
          ],
        },
      },
    }, Hydration.empty);
    expect(find.text('Tap a deal'), findsOneWidget);
    expect(find.text('Ends tonight'), findsOneWidget);
    final double narrow = tester.getSize(find.ancestor(of: find.text('Tap a deal'), matching: find.byType(Lego)).first).width;
    expect(narrow, lessThan(300), reason: 'a tip without a width is as wide as its words');
    expect(tester.takeException(), isNull);
  });

  testWidgets('a tip can be a circle or a speech bubble with a picture, and no words', (WidgetTester tester) async {
    await _block(tester, <String, dynamic>{
      'id': 't2',
      'type': 'custom_section',
      'props': <String, dynamic>{
        'root': <String, dynamic>{
          'kind': 'container',
          'children': <dynamic>[
            <String, dynamic>{'kind': 'tip', 'text': 'Round', 'shape': 'circle', 'size': 'big'},
            <String, dynamic>{'kind': 'tip', 'media': _pic, 'shape': 'bubble', 'media_size': 40},
          ],
        },
      },
    }, Hydration.empty);
    final Size round = tester.getSize(find.ancestor(of: find.text('Round'), matching: find.byType(Container)).first);
    expect(round.width, round.height, reason: 'a circle tip is as tall as it is wide');
    expect(find.byType(HlMedia), findsOneWidget, reason: 'the bubble shows its picture');
    expect(tester.takeException(), isNull);
  });

  testWidgets('any block can sit in its own box, and is untouched without one', (WidgetTester tester) async {
    Map<String, dynamic> grid(Map<String, dynamic> more) => <String, dynamic>{
      'id': 'g1',
      'type': 'product_grid_section',
      'props': <String, dynamic>{'columns': 2, ...more},
    };
    final Hydration data = Hydration(products: <ProductCard>[_product('1'), _product('2')]);
    await _block(tester, grid(<String, dynamic>{}), data);
    expect(find.byType(BlockBox), findsOneWidget);
    expect(BlockBox.isSet(SduiBlock.fromJson(grid(<String, dynamic>{'box_pad': 0, 'box_shadow': 'none', 'box_bg_color': ''}))), isFalse, reason: 'left alone, nothing is drawn');
    await _block(
      tester,
      grid(<String, dynamic>{'box_bg_color': '#FFF4E5', 'box_bg_end_color': '#FFE0F0', 'box_pad': 12, 'box_corner': 20, 'box_shadow': 'soft', 'box_border': 2, 'box_border_color': '#6D3BE6'}),
      data,
    );
    final BoxDecoration d = tester.widget<Container>(find.descendant(of: find.byType(BlockBox), matching: find.byType(Container)).first).decoration! as BoxDecoration;
    expect(d.gradient, isNotNull, reason: 'two colours make a gradient');
    expect(d.borderRadius, BorderRadius.circular(20));
    expect(d.boxShadow, isNotEmpty);
    expect(tester.takeException(), isNull);
  });

  testWidgets('a sliding banner paints no colour of its own', (WidgetTester tester) async {
    Map<String, dynamic> hero(Map<String, dynamic> slide) => <String, dynamic>{
      'id': 'h1',
      'type': 'hero_carousel',
      'props': <String, dynamic>{
        'slides': <dynamic>[
          <String, dynamic>{
            'title': 'Deals',
            'action': <String, dynamic>{'type': 'open_screen', 'target': 'home'},
            ...slide,
          },
        ],
      },
    };
    await _block(tester, hero(<String, dynamic>{}), Hydration.empty);
    Iterable<BoxDecoration> paints() => tester
        .widgetList<DecoratedBox>(find.descendant(of: find.byType(HeroCarousel), matching: find.byType(DecoratedBox)))
        .map((DecoratedBox b) => b.decoration)
        .whereType<BoxDecoration>()
        .where((BoxDecoration d) => d.gradient != null);
    expect(paints(), isEmpty, reason: 'no shade or colour unless chosen');
    await _block(tester, hero(<String, dynamic>{'bg': '#123456', 'bg_end_color': '#654321', 'shade_color': '#000000', 'title_color': '#FFEE00', 'text_side': 'right'}), Hydration.empty);
    expect(paints().length, 2, reason: 'the chosen gradient and shade');
    expect(tester.widget<Text>(find.text('Deals')).style!.color, const Color(0xFFFFEE00));
    expect(tester.takeException(), isNull);
  });

  testWidgets('folder tabs hold chips that hold grids; a price tab shows ₹, and a far tab slides into view', (WidgetTester tester) async {
    Map<String, dynamic> chips(String tag) => <String, dynamic>{
      'kind': 'tabs',
      'tab_style': 'chips',
      'tabs': <dynamic>[
        <String, dynamic>{
          'label': 'All $tag',
          'children': <dynamic>[
            <String, dynamic>{
              'kind': 'grid',
              'columns': 3,
              'data_ref': <String, dynamic>{'kind': 'dynamic'},
            },
          ],
        },
        <String, dynamic>{
          'label': 'Deals $tag',
          'children': <dynamic>[
            <String, dynamic>{
              'kind': 'grid',
              'columns': 3,
              'data_ref': <String, dynamic>{'kind': 'dynamic'},
            },
          ],
        },
      ],
    };
    final Hydration data = Hydration(
      parts: <String, Hydration>{
        'r.0.t0.0.t0.0': Hydration(products: <ProductCard>[_product('trend')]),
        'r.0.t5.0.t1.0': Hydration(products: <ProductCard>[_product('cheap')]),
      },
    );
    await _block(tester, <String, dynamic>{
      'id': 'f1',
      'type': 'custom_section',
      'props': <String, dynamic>{
        'root': <String, dynamic>{
          'kind': 'container',
          'children': <dynamic>[
            <String, dynamic>{
              'kind': 'tabs',
              'tab_style': 'folder',
              'border_color': '#6367FF',
              'tabs': <dynamic>[
                <String, dynamic>{
                  'label': 'Trending',
                  'children': <dynamic>[chips('a')],
                },
                for (final int p in <int>[900, 1900, 2900, 4900, 14900])
                  <String, dynamic>{
                    'price_paise': p,
                    'sublabel': 'Store',
                    'bg_color': '#FFDBFD',
                    'bg_end_color': '#C9BEFF',
                    'children': <dynamic>[chips('$p')],
                  },
              ],
            },
          ],
        },
      },
    }, data);
    expect(find.text('₹9'), findsOneWidget, reason: 'a price tab writes its own price');
    expect(find.text('Store'), findsNWidgets(5));
    expect(find.text('Item trend'), findsOneWidget, reason: 'the first chip of the first tab shows its own list');
    final Finder far = find.text('₹149');
    final double before = tester.getCenter(far).dx;
    await tester.tap(far, warnIfMissed: false);
    await tester.pumpAndSettle();
    expect(tester.getCenter(far).dx, lessThan(before), reason: 'the tapped tab slides towards the middle');
    expect(find.text('All 14900'), findsOneWidget, reason: 'the tapped tab shows its own chips');
    await tester.tap(find.text('Deals 14900'));
    await tester.pumpAndSettle();
    expect(find.text('Item cheap'), findsOneWidget, reason: 'each chip loads its own list');
    expect(tester.takeException(), isNull);
  });

  testWidgets('a Studio splash with a banner fills the screen, then opens the app', (WidgetTester tester) async {
    final MemoryCache cache = MemoryCache();
    expect(await keptSplash(cache), isNull, reason: 'with nothing kept the app uses its own splash');
    final SduiScreen screen = SduiScreen.fromJson(<String, dynamic>{
      'doc': <String, dynamic>{'slug': 'splash'},
      'blocks': <dynamic>[
        <String, dynamic>{
          'id': 'splash-hero',
          'type': 'hero_carousel',
          'props': <String, dynamic>{
            'layout': 'fade',
            'slides': <dynamic>[
              <String, dynamic>{
                'title': 'Hello Pune',
                'bg': '#4F52E6',
                'action': <String, dynamic>{'type': 'none'},
              },
            ],
          },
        },
      ],
    });
    bool done = false;
    await tester.pumpWidget(_host(StudioSplash(screen: screen, ready: Future<void>.value(), onDone: () => done = true)));
    await tester.pump(const Duration(milliseconds: 50));
    expect(find.text('Hello Pune'), findsOneWidget);
    final double screenH = tester.view.physicalSize.height / tester.view.devicePixelRatio;
    expect(tester.getSize(find.byType(PageView)).height, closeTo(screenH, 1), reason: 'the banner fills the whole screen');
    expect(done, isFalse);
    await tester.pump(const Duration(milliseconds: 2300));
    expect(done, isTrue, reason: 'it opens the app once it has played');
    expect(tester.takeException(), isNull);
  });

  testWidgets('moving cards step along one card at a time, stand still in the Studio, and glass frosts', (WidgetTester tester) async {
    Map<String, dynamic> card(String word, {bool glass = false}) => <String, dynamic>{
          'kind': 'container',
          'pad': 12,
          'corner': 26,
          if (glass) 'glass': true else 'bg_color': '#1E1B4B',
          'text_color': '#FFFFFF',
          'children': <dynamic>[<String, dynamic>{'kind': 'text', 'text': word, 'size': 'big'}],
        };
    final Map<String, dynamic> json = <String, dynamic>{
      'id': 't1',
      'type': 'custom_section',
      'props': <String, dynamic>{
        'root': <String, dynamic>{
          'kind': 'container',
          'children': <dynamic>[
            <String, dynamic>{
              'kind': 'track',
              'item_w': 130,
              'height': 130,
              'gap': 10,
              'step_ms': 2000,
              'children': <dynamic>[card('One', glass: true), card('Two'), card('Three'), card('Four')],
            },
          ],
        },
      },
    };
    Future<void> show({required bool quiet}) async {
      await tester.pumpWidget(HlTheme(
        data: HlThemeData(tokens: builtInTokens, isNight: false, tier: DeviceTier.high, reduceMotion: false),
        child: MaterialApp(
          home: StudioQuiet(
            quiet: quiet,
            child: SduiHost(
              repo: SduiRepo(api: _api(), cache: MemoryCache(), appVersion: '1'),
              place: const SduiPlace(22.7, 75.8),
              hooks: SduiHooks(onAction: (_, _) {}, qtyOf: (_) => 0, setQty: (_, _, _) {}, version: 0),
              child: Scaffold(body: SingleChildScrollView(child: SduiBlockView(block: SduiBlock.fromJson(json), initial: Hydration.empty))),
            ),
          ),
        ),
      ));
      await tester.pump(const Duration(milliseconds: 50));
    }

    await show(quiet: true);
    expect(find.text('One'), findsOneWidget);
    expect(find.byType(BackdropFilter), findsOneWidget, reason: 'the glass card frosts what is behind it');
    final double still = tester.getTopLeft(find.text('One')).dx;
    await tester.pump(const Duration(milliseconds: 2600));
    expect(tester.getTopLeft(find.text('One')).dx, still, reason: 'in the Studio editor the cards stand still');

    await show(quiet: false);
    final double start = tester.getTopLeft(find.text('Two').first).dx;
    await tester.pump(const Duration(milliseconds: 2100));
    await tester.pump(const Duration(milliseconds: 800));
    expect(tester.getTopLeft(find.text('Two').first).dx, closeTo(start - 140, 2), reason: 'one card (130 + 10 gap) slides along per step');
    expect(tester.takeException(), isNull);
    await tester.pumpWidget(const SizedBox());
  });

  Widget pager(MotionPager p) => HlTheme(
        data: HlThemeData(tokens: builtInTokens, isNight: false, tier: DeviceTier.high, reduceMotion: false),
        child: MaterialApp(home: Scaffold(body: Center(child: SizedBox(width: 300, height: 200, child: p)))),
      );
  Widget page(BuildContext _, int i) => ColoredBox(color: const Color(0xFFEEEEFF), child: Center(child: Text('Photo $i')));

  testWidgets('wipe in: the next photo slides over the shown one from the side, then from below', (WidgetTester tester) async {
    await tester.pumpWidget(pager(MotionPager(count: 3, motion: 'wipe', stepMs: 2000, itemBuilder: page)));
    expect(find.text('Photo 0'), findsOneWidget);
    await tester.pump(const Duration(milliseconds: 2000));
    await tester.pump(const Duration(milliseconds: 325));
    expect(find.text('Photo 1'), findsOneWidget, reason: 'halfway, the coming photo is on its way in');
    expect(tester.getCenter(find.text('Photo 1')).dx, greaterThan(tester.getCenter(find.text('Photo 0')).dx));
    await tester.pump(const Duration(milliseconds: 400));
    expect(find.text('Photo 0'), findsNothing);
    expect(find.text('Photo 1'), findsOneWidget);

    await tester.pumpWidget(pager(MotionPager(key: const ValueKey<String>('down'), count: 3, motion: 'wipe', axis: Axis.vertical, stepMs: 2000, itemBuilder: page)));
    await tester.pump(const Duration(milliseconds: 2000));
    await tester.pump(const Duration(milliseconds: 325));
    expect(tester.getCenter(find.text('Photo 1')).dy, greaterThan(tester.getCenter(find.text('Photo 0')).dy), reason: 'up and down: it comes in from below');
    await tester.pumpWidget(const SizedBox());
  });

  testWidgets('stacked cards: the front one flies off, the next comes forward, two photos never clash', (WidgetTester tester) async {
    final GlobalKey<MotionPagerState> k = GlobalKey<MotionPagerState>();
    await tester.pumpWidget(pager(MotionPager(key: k, count: 2, motion: 'stack', axis: Axis.vertical, itemBuilder: page)));
    expect(find.text('Photo 0'), findsOneWidget);
    expect(find.text('Photo 1'), findsOneWidget, reason: 'the next card peeks out of the pile');
    final double front = tester.getCenter(find.text('Photo 0')).dy;
    k.currentState!.turn(1);
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 325));
    expect(tester.getCenter(find.text('Photo 0')).dy, lessThan(front - 40), reason: 'the front card flies up');
    await tester.pump(const Duration(milliseconds: 400));
    expect(k.currentState!.index, 1);
    expect(tester.takeException(), isNull);

    // A swipe up turns it too, and a swipe sideways does nothing when it travels up and down.
    await tester.drag(find.byType(MotionPager), const Offset(0, -150));
    await tester.pumpAndSettle();
    expect(k.currentState!.index, 0);
    await tester.drag(find.byType(MotionPager), const Offset(-150, 0));
    await tester.pumpAndSettle();
    expect(k.currentState!.index, 0);
    await tester.pumpWidget(const SizedBox());
  });

  testWidgets('build your own: moving cards can be stacked cards', (WidgetTester tester) async {
    final Map<String, dynamic> json = <String, dynamic>{
      'id': 's1',
      'type': 'custom_section',
      'props': <String, dynamic>{
        'root': <String, dynamic>{
          'kind': 'track',
          'track_motion': 'stack',
          'height': 200,
          'step_ms': 2000,
          'children': <dynamic>[
            for (final String w in <String>['One', 'Two', 'Three'])
              <String, dynamic>{'kind': 'container', 'bg_color': '#1E1B4B', 'text_color': '#FFFFFF', 'children': <dynamic>[<String, dynamic>{'kind': 'text', 'text': w}]},
          ],
        },
      },
    };
    await tester.pumpWidget(HlTheme(
      data: HlThemeData(tokens: builtInTokens, isNight: false, tier: DeviceTier.high, reduceMotion: false),
      child: MaterialApp(
        home: SduiHost(
          repo: SduiRepo(api: _api(), cache: MemoryCache(), appVersion: '1'),
          place: const SduiPlace(22.7, 75.8),
          hooks: SduiHooks(onAction: (_, _) {}, qtyOf: (_) => 0, setQty: (_, _, _) {}, version: 0),
          child: Scaffold(body: SingleChildScrollView(child: SduiBlockView(block: SduiBlock.fromJson(json), initial: Hydration.empty))),
        ),
      ),
    ));
    await tester.pump(const Duration(milliseconds: 50));
    expect(find.byType(MotionPager), findsOneWidget);
    final MotionPagerState s = tester.state<MotionPagerState>(find.byType(MotionPager));
    expect(s.index, 0);
    await tester.pump(const Duration(milliseconds: 2000));
    await tester.pump(const Duration(milliseconds: 800));
    expect(s.index, 1, reason: 'after its seconds the front card has flown off');
    expect(tester.takeException(), isNull);
    await tester.pumpWidget(const SizedBox());
  });
}
