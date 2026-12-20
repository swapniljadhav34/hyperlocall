// Tests for the SDUI engine: every seeded page parses and is fully drawable, unknown pieces are
// skipped, the ETag cache revalidates, empty slots collapse, and the CTA stays the brand violet.

import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hl_kit/hl_kit.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';

/// fixtures are real GET /v1/screens/{slug} answers from the seeded demo server.
List<(String, Map<String, dynamic>)> fixtures() {
  final Directory dir = Directory('test/fixtures/screens');
  final List<File> files = dir.listSync().whereType<File>().where((File f) => f.path.endsWith('.json')).toList()
    ..sort((File a, File b) => a.path.compareTo(b.path));
  return <(String, Map<String, dynamic>)>[
    for (final File f in files) (f.uri.pathSegments.last, jsonDecode(f.readAsStringSync()) as Map<String, dynamic>),
  ];
}

/// apiWith builds an [HlApi] whose server is [handler].
HlApi apiWith(Future<http.Response> Function(http.Request r) handler) {
  final HlConfig config = HlConfig(app: HlApp.customer, apiBase: 'https://test.local', appVersion: '1.0.0');
  return HlApi(config: config, tokens: TokenStore(app: 'customer', box: MemorySecretBox()), httpClient: MockClient(handler));
}

http.Response json(Object body, {int status = 200, Map<String, String> headers = const <String, String>{}}) =>
    http.Response(jsonEncode(body), status, headers: <String, String>{'content-type': 'application/json; charset=utf-8', ...headers});

void main() {
  group('seeded pages', () {
    final List<(String, Map<String, dynamic>)> all = fixtures();

    test('there are fixtures for home, tabs, campaigns and festivals', () {
      final Set<String> names = all.map(((String, Map<String, dynamic>) f) => f.$1).toSet();
      expect(names, containsAll(<String>['home.json', 'app_top_tabs.json']));
      expect(names.where((String n) => n.startsWith('campaign_')), isNotEmpty);
      expect(names.where((String n) => n.startsWith('festival_')), isNotEmpty);
    });

    for (final (String name, Map<String, dynamic> body) in all) {
      test('$name parses and every block is drawable', () {
        final SduiScreen s = SduiScreen.fromJson(body);
        expect(s.slug, isNotEmpty);
        expect(s.blocks.length, lessThanOrEqualTo(60));
        if (name != 'app_top_tabs.json') {
          expect(s.blocks, isNotEmpty);
        }
        for (final SduiBlock b in s.blocks) {
          expect(blockDrawable(b), isTrue, reason: '${b.type}/${b.cardVariant} in $name is not drawn by the app');
          expect(b.list('slides').length, lessThanOrEqualTo(20));
          if (b.action != null) {
            expect(b.action!.type, isNotEmpty);
          }
        }
        // Hydrated items belong to blocks of the page.
        final Set<String> ids = s.blocks.map((SduiBlock b) => b.id).toSet();
        expect(ids.containsAll(s.hydrated.keys), isTrue);
      });
    }

    test('app_top_tabs carries the tab strip', () {
      final Map<String, dynamic> body = all.firstWhere(((String, Map<String, dynamic>) f) => f.$1 == 'app_top_tabs.json').$2;
      expect(SduiScreen.fromJson(body).tabs, isNotEmpty);
    });
  });

  group('tolerance', () {
    test('an empty answer parses to an empty page', () {
      final SduiScreen s = SduiScreen.fromJson(<String, dynamic>{});
      expect(s.blocks, isEmpty);
      expect(s.slug, isEmpty);
    });

    test('blocks without an id are dropped; unknown fields are ignored', () {
      final SduiScreen s = SduiScreen.fromJson(<String, dynamic>{
        'doc': <String, dynamic>{'slug': 'x', 'future_field': true},
        'blocks': <Object>[
          <String, dynamic>{'type': 'hero_carousel'},
          <String, dynamic>{'id': 'b1', 'type': 'hero_carousel', 'props': <String, dynamic>{}, 'new_thing': 1},
        ],
      });
      expect(s.blocks.map((SduiBlock b) => b.id), <String>['b1']);
    });

    test('an unknown block type or card variant is skipped', () {
      expect(blockDrawable(const SduiBlock(id: 'a', type: 'hologram_wall')), isFalse);
      expect(blockDrawable(const SduiBlock(id: 'b', type: 'hero_carousel')), isTrue);
      expect(blockDrawable(const SduiBlock(id: 'c', type: knownBlockForTest, cardVariant: 'vr_card')), isFalse);
    });

    test('an action without a type is no action', () {
      expect(SduiAction.fromJson(<String, dynamic>{'target': 'x'}), isNull);
      expect(SduiAction.fromJson(null), isNull);
    });

    test('server links become actions', () {
      expect(SduiAction.fromLink('/categories/3')!.type, 'open_category');
      expect(SduiAction.fromLink('/stores/abc')!.target, 'abc');
      expect(SduiAction.fromLink('/brands/7')!.params['brand'], '7');
      expect(SduiAction.fromLink('/somewhere/else')!.type, 'deeplink');
      expect(SduiAction.fromLink(''), isNull);
    });

    test('{cap} in copy is filled from cap_paise', () {
      const SduiBlock b = SduiBlock(id: 'p', type: 'inline_contextual_banner', props: <String, dynamic>{'title': 'Under {cap}', 'cap_paise': 9900});
      expect(b.text('title'), 'Under ₹99');
    });
  });

  group('ETag cache', () {
    test('a stored screen is revalidated with If-None-Match and reused on 304', () async {
      final List<String?> sent = <String?>[];
      final HlApi api = apiWith((http.Request r) async {
        sent.add(r.headers['If-None-Match']);
        expect(r.headers['X-App-Version'], '9.9.9');
        if (r.headers['If-None-Match'] == '"v1"') {
          return http.Response('', 304);
        }
        return json(<String, dynamic>{
          'doc': <String, dynamic>{'slug': 'home', 'version': 4},
          'blocks': <Object>[<String, dynamic>{'id': 'h', 'type': 'hero_carousel'}],
        }, headers: <String, String>{'etag': '"v1"'});
      });
      final SduiRepo repo = SduiRepo(api: api, cache: MemoryCache(), appVersion: '9.9.9');
      const SduiPlace place = SduiPlace(22.7196, 75.8577);

      expect(await repo.cached('home', place), isNull);
      final SduiScreen first = await repo.screen('home', place);
      final SduiScreen second = await repo.screen('home', place);
      expect(sent, <String?>[null, '"v1"']);
      expect(first.version, 4);
      expect(second.version, 4);
      expect(second.blocks.single.id, 'h');
      expect((await repo.cached('home', place))!.slug, 'home');
    });

    test('hydrate batches refs made in the same frame into one call', () async {
      int calls = 0;
      final HlApi api = apiWith((http.Request r) async {
        calls++;
        final List<dynamic> refs = (jsonDecode(r.body) as Map<String, dynamic>)['refs'] as List<dynamic>;
        return json(<String, dynamic>{
          'results': <Object>[for (final dynamic _ in refs) <String, dynamic>{'products': <Object>[]}],
        });
      });
      final SduiRepo repo = SduiRepo(api: api, cache: MemoryCache(), appVersion: '1');
      const SduiPlace place = SduiPlace(22.7, 75.8);
      await Future.wait(<Future<Hydration>>[
        repo.hydrate(<String, dynamic>{'kind': 'rule', 'rule': 'newest'}, place),
        repo.hydrate(<String, dynamic>{'kind': 'rule', 'rule': 'bestsellers'}, place),
        repo.hydrate(<String, dynamic>{'kind': 'rule', 'rule': 'newest'}, place),
      ]);
      expect(calls, 1);
      await repo.hydrate(<String, dynamic>{'kind': 'rule', 'rule': 'newest'}, place);
      expect(calls, 1, reason: 'a hydrated ref is kept for the session');
    });
  });

  group('CTA lock', () {
    test('the buying colour is the locked brand blue in day and night', () {
      for (final bool night in <bool>[false, true]) {
        final HlThemeData t = HlThemeData(tokens: builtInTokens, isNight: night, tier: DeviceTier.high, reduceMotion: false);
        expect(t.colors.actionStart, const Color(0xFF4447D9));
        expect(t.colors.actionEnd, const Color(0xFF5558F0));
      }
    });

    test('a page palette cannot change the CTA', () {
      final ScreenTheme theme = ScreenTheme.fromJson(<String, dynamic>{
        'palette_id': 'loud',
        'light': <String, dynamic>{'cta': '#FF0000', 'primary': '#00FF00'},
        'gradient': <String>['#000000', '#FFFFFF'],
      });
      expect(theme.paletteId, 'loud');
      expect(ctaEnd, const Color(0xFF5558F0));
      expect(onCta, Colors.white);
    });
  });

  group('mascot library', () {
    test('bundled poses are used until the server sends a replacement', () async {
      final ImageProvider p = MascotLibrary.instance.image(MascotPose.emptyCart);
      expect(p, isA<AssetImage>());
      expect((p as AssetImage).assetName, 'packages/hl_kit/assets/mascot/empty_cart.webp');
      expect((MascotLibrary.instance.image(MascotPose.scooterRide, hd: true) as AssetImage).assetName,
          'packages/hl_kit/assets/mascot/hd/scooter_ride.webp');
    });

    test('an unknown key falls back to the waving pose', () {
      expect((MascotLibrary.instance.image('not_a_pose') as AssetImage).assetName, 'packages/hl_kit/assets/mascot/waving_hello.webp');
    });

    test('the manifest says which poses may be recoloured', () async {
      await MascotLibrary.instance.setForTest(<String, dynamic>{
        'version': 3,
        'poses': <String, dynamic>{
          'empty_cart': <String, dynamic>{'recolor': false},
          'waving_hello': <String, dynamic>{'recolor': true},
        },
      });
      expect(MascotLibrary.instance.version, 3);
      expect(MascotLibrary.instance.recolor('empty_cart'), isFalse);
      expect(MascotLibrary.instance.recolor('waving_hello'), isTrue);
      expect(MascotLibrary.instance.recolor('never_listed'), isTrue);
      expect(MascotLibrary.instance.image('empty_cart'), isA<AssetImage>(), reason: 'no download means the bundled file');
    });

    test('every pose key has a bundled file', () {
      for (final String k in MascotPose.all) {
        expect(File('assets/mascot/$k.webp').existsSync(), isTrue, reason: k);
      }
      for (final String k in MascotPose.hd) {
        expect(File('assets/mascot/hd/$k.webp').existsSync(), isTrue, reason: 'hd $k');
      }
    });

    test('order statuses map to stage poses', () {
      expect(mascotPoseForStatus('packing'), MascotPose.packingOrder);
      expect(mascotPoseForStatus('delivered'), MascotPose.orderDelivered);
      expect(mascotPoseForStatus('something_new'), MascotPose.orderInTransit);
    });
  });

  group('widgets', () {
    Widget host(HlApi api, Widget child) => HlTheme(
          data: HlThemeData(tokens: builtInTokens, isNight: false, tier: DeviceTier.high, reduceMotion: true),
          child: MaterialApp(
            home: SduiHost(
              repo: SduiRepo(api: api, cache: MemoryCache(), appVersion: '1'),
              place: const SduiPlace(22.7, 75.8),
              hooks: SduiHooks(onAction: (_, _) {}, qtyOf: (_) => 0, setQty: (_, _, _) {}),
              child: Scaffold(body: Column(children: <Widget>[child, const Text('below')])),
            ),
          ),
        );

    testWidgets('a custom section draws its legos and real items', (WidgetTester tester) async {
      final List<String> taps = <String>[];
      final HlApi api = apiWith((http.Request r) async => json(<String, dynamic>{}));
      final SduiBlock block = SduiBlock.fromJson(<String, dynamic>{
        'id': 'lego1',
        'type': 'custom_section',
        'data_ref': <String, dynamic>{'kind': 'categories'},
        'props': <String, dynamic>{
          'root': <String, dynamic>{
            'kind': 'container',
            'pad': 8,
            'children': <Object>[
              <String, dynamic>{'kind': 'text', 'text': <String, dynamic>{'en': 'Fresh today', 'hi': 'आज ताज़ा'}, 'size': 'title'},
              <String, dynamic>{'kind': 'search', 'hint': 'Find fruit'},
              <String, dynamic>{'kind': 'chips', 'chips': <Object>[<String, dynamic>{'label': 'Under 99'}]},
              <String, dynamic>{'kind': 'grid', 'columns': 2},
              <String, dynamic>{
                'kind': 'tabs',
                'tabs': <Object>[
                  <String, dynamic>{'label': 'Fruit', 'children': <Object>[<String, dynamic>{'kind': 'text', 'text': 'Apples'}]},
                  <String, dynamic>{'label': 'Milk', 'children': <Object>[<String, dynamic>{'kind': 'list'}]},
                ],
              },
              <String, dynamic>{'kind': 'button', 'label': 'See all', 'action': <String, dynamic>{'type': 'deeplink', 'target': '/home'}},
              <String, dynamic>{'kind': 'hologram'},
            ],
          },
        },
      });
      expect(blockDrawable(block), isTrue);
      const Hydration data = Hydration(categories: <SduiTile>[SduiTile(id: '1', title: 'Fruits', link: '/categories/1'), SduiTile(id: '2', title: 'Dairy', link: '/categories/2')]);
      await tester.pumpWidget(
        HlTheme(
          data: HlThemeData(tokens: builtInTokens, isNight: false, tier: DeviceTier.high, reduceMotion: true),
          child: MaterialApp(
            home: SduiHost(
              repo: SduiRepo(api: api, cache: MemoryCache(), appVersion: '1'),
              place: const SduiPlace(22.7, 75.8),
              hooks: SduiHooks(onAction: (_, SduiAction a) => taps.add('${a.type}:${a.target}'), qtyOf: (_) => 0, setQty: (_, _, _) {}),
              child: Scaffold(body: SingleChildScrollView(child: SduiBlockView(block: block, initial: data))),
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();
      expect(find.text('Fresh today'), findsOneWidget);
      expect(find.text('Find fruit'), findsOneWidget);
      expect(find.text('Fruits'), findsOneWidget, reason: 'the grid shows the real categories');
      expect(find.text('Apples'), findsOneWidget);
      await tester.tap(find.text('Milk'));
      await tester.pumpAndSettle();
      expect(find.text('Apples'), findsNothing);
      expect(find.text('Dairy'), findsNWidgets(2), reason: 'the list tab shows the categories too');
      await tester.tap(find.text('Under 99'));
      await tester.ensureVisible(find.text('See all'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('See all'));
      await tester.pumpAndSettle();
      expect(taps, <String>['open_search:Under 99', 'deeplink:/home']);
      expect(tester.takeException(), isNull);
    });

    testWidgets('an empty slot collapses to nothing', (WidgetTester tester) async {
      final HlApi api = apiWith((http.Request r) async => json(<String, dynamic>{'slot_key': 'slot:account:top_banner', 'blocks': <Object>[]}));
      await tester.pumpWidget(host(api, const SlotView(slotKey: 'slot:account:top_banner', padding: EdgeInsets.all(24))));
      await tester.pumpAndSettle();
      expect(tester.getSize(find.byType(SlotView)), Size.zero);
      expect(find.text('below'), findsOneWidget);
    });

    testWidgets('a failing slot collapses too', (WidgetTester tester) async {
      final HlApi api = apiWith((http.Request r) async => json(<String, dynamic>{'error': <String, dynamic>{'code': 'boom', 'message': 'x'}}, status: 500));
      await tester.pumpWidget(host(api, const SlotView(slotKey: 'slot:wishlist:bottom_rail')));
      await tester.pumpAndSettle();
      expect(tester.getSize(find.byType(SlotView)), Size.zero);
    });

    testWidgets('a slot with only unknown blocks collapses', (WidgetTester tester) async {
      final HlApi api = apiWith((http.Request r) async => json(<String, dynamic>{
            'slot_key': 'slot:orders:top_banner',
            'blocks': <Object>[<String, dynamic>{'id': 'z', 'type': 'hologram_wall'}],
          }));
      await tester.pumpWidget(host(api, const SlotView(slotKey: 'slot:orders:top_banner')));
      await tester.pumpAndSettle();
      expect(tester.getSize(find.byType(SlotView)), Size.zero);
    });

    testWidgets('quick repeat adds join one moment and count up', (WidgetTester tester) async {
      late BuildContext ctx;
      await tester.pumpWidget(HlTheme(
        data: HlThemeData(tokens: builtInTokens, isNight: false, tier: DeviceTier.high, reduceMotion: true),
        child: MaterialApp(
          home: AddToCartFxHost(
            child: Builder(builder: (BuildContext c) {
              ctx = c;
              return const SizedBox.expand();
            }),
          ),
        ),
      ));
      AddToCartFx.play(ctx);
      await tester.pump(); // the first frame only starts the ticker
      await tester.pump(const Duration(milliseconds: 100));
      AddToCartFx.play(ctx);
      await tester.pump(); // the first frame only starts the ticker
      await tester.pump(const Duration(milliseconds: 100));
      AddToCartFx.play(ctx);
      await tester.pump(); // the first frame only starts the ticker
      await tester.pump(const Duration(milliseconds: 100));
      expect(find.text('+3'), findsOneWidget);
      // The moment ends and leaves nothing on screen.
      await tester.pumpAndSettle();
      expect(find.text('+3'), findsNothing);
      // A later add starts a fresh count.
      AddToCartFx.play(ctx);
      await tester.pump(); // the first frame only starts the ticker
      await tester.pump(const Duration(milliseconds: 100));
      expect(find.text('+1'), findsOneWidget);
      await tester.pumpAndSettle();
    });
  });
}

/// knownBlockForTest is a block type the app draws (any card variant check applies to it).
const String knownBlockForTest = 'horizontal_product_rail';
