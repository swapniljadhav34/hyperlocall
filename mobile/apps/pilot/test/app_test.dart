// Pilot app tests: the route contract and source rules, then the main flows against a fake server:
// going online asks for the location first; an offer shows over the tab and is accepted by sliding;
// pickup needs the store's code; delivery sends a fresh position before the customer's code; cash is
// handed over without the app ever sending an amount; SOS sends the location and offers 112; a
// joining pilot adds a document with a camera photo. S9: only the work types the server opens show;
// low tokens are flagged; offers say what tokens they use; return pickups are claimed, collected and
// handed over; a parcel goes back to its sender; a UPI code is shown at the door; a route is planned;
// every line has Hindi and Marathi, and each language lays out at 1.3x text.

import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hl_kit/hl_kit.dart';
import 'package:hl_pilot/location.dart';
import 'package:hl_pilot/l10n/pilot_texts.dart';
import 'package:hl_pilot/main.dart';
import 'package:hl_pilot/router.dart';
import 'package:hl_pilot/state.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:qr_flutter/qr_flutter.dart';

/// _FakeCamera returns a fixed photo instead of opening the camera.
class _FakeCamera implements PhotoTaker {
  /// taken counts the photos asked for.
  int taken = 0;

  @override
  Future<TakenPhoto?> take() async {
    taken++;
    return const TakenPhoto(bytes: <int>[0xFF, 0xD8, 0xFF, 0xD9], name: 'doc.jpg');
  }
}

/// _FakeLocation answers with a fixed position, or refuses when [access] says so.
class _FakeLocation implements LocationSource {
  /// Creates the fake.
  _FakeLocation({this.access = LocationAccess.granted});

  /// access is what ensureAccess answers.
  final LocationAccess access;

  /// asked counts the permission requests.
  int asked = 0;

  /// _fixes never emits on its own; tests do not need a moving pilot.
  final StreamController<LocationFix> _fixes = StreamController<LocationFix>.broadcast();

  @override
  Future<LocationAccess> ensureAccess() async {
    asked++;
    return access;
  }

  @override
  Future<LocationFix?> current() async => const LocationFix(lat: 18.52, lng: 73.85, accuracyM: 8);

  @override
  Stream<LocationFix> watch() => _fixes.stream;

  @override
  Future<void> openSettings() async {}
}

/// _Server is a fake HyperLocall server for one pilot, one offer and one order.
class _Server {
  /// requests are every request the app made, in order ("METHOD path").
  final List<String> calls = <String>[];

  /// bodies are the JSON bodies by "METHOD path" (the last one sent).
  final Map<String, Map<String, dynamic>> bodies = <String, Map<String, dynamic>>{};

  /// forms are the multipart text fields by path.
  final Map<String, Map<String, String>> forms = <String, Map<String, String>>{};

  /// onboarding is the pilot's review state.
  String onboarding = 'approved';

  /// status is the pilot's duty status.
  String status = 'offline';

  /// offerOpen is true while the offer waits for an answer.
  bool offerOpen = false;

  /// jobStatus is the order's status, or null when the pilot carries nothing.
  String? jobStatus;

  /// kind is the order's kind (goods or parcel).
  String kind = 'goods';

  /// upiToCollect is what the parcel receiver still owes by UPI (0 once the bank confirms).
  int upiToCollect = 0;

  /// jobTypes are the services whose deliveries the server opens to this pilot.
  List<Map<String, dynamic>> jobTypes = <Map<String, dynamic>>[
    <String, dynamic>{'key': 'essentials', 'name_en': 'Essentials', 'name_hi': 'ज़रूरी सामान', 'name_mr': 'गरजेच्या वस्तू'},
    <String, dynamic>{'key': 'parcel', 'name_en': 'Parcel', 'name_hi': 'पार्सल', 'name_mr': 'पार्सल'},
  ];

  /// tokensLow is the server's "too few tokens for another job" flag.
  bool tokensLow = false;

  /// legStatus is the claimed return's status (approved, picked_up), or null when none is claimed.
  String? legStatus;

  /// nearOpen is true while a return pickup near the pilot waits for someone.
  bool nearOpen = false;

  /// trips are the pilot's planned routes.
  final List<Map<String, dynamic>> trips = <Map<String, dynamic>>[];

  /// _service is the order's service as the server names it.
  static const Map<String, dynamic> _service = <String, dynamic>{'key': 'essentials', 'name_en': 'Essentials', 'name_hi': 'ज़रूरी सामान', 'name_mr': 'गरजेच्या वस्तू'};

  /// _leg is the pilot's view of the return pickup.
  Map<String, dynamic> _leg() => <String, dynamic>{
        'return_id': 'rt1',
        'order_code': 'B7',
        'status': legStatus,
        'service': _service,
        'store_name': 'Sai Kirana',
        'store_address': 'Shop 4, Paud Road',
        'store_location': <String, dynamic>{'lat': 18.51, 'lng': 73.81},
        'pickup_location': <String, dynamic>{'lat': 18.52, 'lng': 73.85},
        'pickup_address': <String, dynamic>{'receiver_name': 'Asha', 'line1': 'Flat 12', 'city': 'Pune'},
        'items': 1,
        'pay_paise': 3000,
        'paid_by': 'store',
        'dispatch_tokens_paise': 0,
      };

  /// _job is the pilot's view of the order.
  Map<String, dynamic> _job() => <String, dynamic>{
        'order_id': 'ord-1',
        'code': 'A1',
        'kind': kind,
        'service': _service,
        'status': jobStatus,
        'tier': 'instant',
        'store_name': 'Sai Kirana',
        'store_address': 'Shop 4, Paud Road',
        'store_location': <String, dynamic>{'lat': 18.51, 'lng': 73.81},
        'drop_location': <String, dynamic>{'lat': 18.52, 'lng': 73.85},
        'address': <String, dynamic>{'receiver_name': 'Asha', 'line1': 'Flat 12', 'line2': 'Kothrud', 'city': 'Pune'},
        'instructions': '',
        'pro_only': false,
        'cash_to_collect_paise': 26543,
        'earning_paise': 4500,
        'direct_pay': false,
        'collect_for_you_paise': 0,
        'from_store_paise': 0,
        'upi_to_collect_paise': upiToCollect,
        'rto_reason': jobStatus == 'returning_to_sender' ? 'receiver_refused' : null,
      };

  /// handle answers one request.
  Future<http.Response> handle(http.BaseRequest r, List<int> raw) async {
    final String key = '${r.method} ${r.url.path}';
    calls.add(key);
    if (r is http.MultipartRequest) {
      forms[r.url.path] = Map<String, String>.of(r.fields);
    } else if (raw.isNotEmpty) {
      bodies[key] = jsonDecode(utf8.decode(raw)) as Map<String, dynamic>;
    }
    Object? body;
    int code = 200;
    switch (key) {
      case 'GET /v1/pilot/me':
        body = <String, dynamic>{
          'pilot': <String, dynamic>{
            'user_id': 'pl1',
            'name': 'Ravi',
            'vehicle_class': 'bike',
            'tier': 'standard',
            'onboarding': onboarding,
            'status': status,
            'rating_avg_x100': 480,
            'delivered_trips': 12,
            'payout_vpa_hint': 'ra•••@okbank',
          },
          'documents': <Map<String, dynamic>>[
            <String, dynamic>{'kind': 'driving_licence', 'label': 'Driving licence', 'needs_expiry': true, 'status': 'missing'},
            <String, dynamic>{'kind': 'photo', 'label': 'Your photo', 'needs_expiry': false, 'status': 'verified'},
          ],
          'vehicle_on_file': true,
          'vehicle_classes': <String>['bicycle', 'bike', 'three_wheeler', 'mini_truck'],
          'job_types': jobTypes,
        };
      case 'GET /v1/pilot/zones':
        body = <String, dynamic>{
          'zones': <Map<String, dynamic>>[<String, dynamic>{'id': 7, 'name': 'Kothrud', 'city': 'Pune'}],
        };
      case 'GET /v1/pilot/device-check':
        body = <String, dynamic>{'mode': 'warn', 'due': true, 'nonce': 'n1'};
      case 'POST /v1/pilot/device-check':
        body = <String, dynamic>{'ok': true};
      case 'POST /v1/pilot/status':
        status = asString(bodies[key]?['status']);
        body = <String, dynamic>{'pilot': <String, dynamic>{'status': status}};
      case 'GET /v1/pilot/offers':
        body = <String, dynamic>{
          'offers': offerOpen
              ? <Map<String, dynamic>>[
                  <String, dynamic>{
                    'offer_id': 'of1',
                    'order_id': 'ord-1',
                    'earning_paise': 4500,
                    'store_name': 'Sai Kirana',
                    'drop_area': 'Kothrud',
                    'pilot_distance_m': 800,
                    'trip_distance_m': 2400,
                    'expires_in': 30,
                    'cash_to_collect_paise': 26543,
                    'pro_only': false,
                    'kind': 'goods',
                    'service': _service,
                    'dispatch_tokens_paise': 1000,
                  },
                ]
              : <Object>[],
        };
      case 'POST /v1/pilot/offers/of1/accept':
        offerOpen = false;
        jobStatus = 'ready';
        body = <String, dynamic>{'order_id': 'ord-1'};
      case 'GET /v1/pilot/jobs':
        body = <String, dynamic>{'jobs': jobStatus == null ? <Object>[] : <Object>[_job()], 'stops': <Object>[]};
      case 'GET /v1/pilot/jobs/ord-1':
        if (jobStatus == null) {
          return _error(404, 'Order not found.');
        }
        body = <String, dynamic>{'job': _job()};
      case 'POST /v1/pilot/jobs/ord-1/pickup':
        jobStatus = 'picked_up';
        code = 204;
      case 'POST /v1/pilot/location':
        code = 204;
      case 'POST /v1/pilot/jobs/ord-1/deliver':
        jobStatus = null;
        code = 204;
      case 'GET /v1/pilot/cash':
        body = <String, dynamic>{
          'held_paise': 26543,
          'limit_paise': 200000,
          'limit_reached': false,
          'to_deposit': <Map<String, dynamic>>[
            <String, dynamic>{'store_id': 's1', 'store_name': 'Sai Kirana', 'amount_paise': 26543, 'orders': 1},
          ],
          'deposits': <Object>[],
        };
      case 'POST /v1/pilot/cash/deposits':
        code = 201;
        body = <String, dynamic>{'deposit_id': 'd1', 'amount_paise': 26543};
      case 'GET /v1/pilot/direct-dues':
        body = <String, dynamic>{'dues': <Object>[]};
      case 'GET /v1/pilot/invoices':
        body = <String, dynamic>{'invoices': <Object>[]};
      case 'GET /v1/pilot/shift-slots':
        body = <String, dynamic>{
          'slots': <Map<String, dynamic>>[
            <String, dynamic>{'id': 3, 'zone_id': 7, 'starts_at': '2026-12-04T03:30:00Z', 'ends_at': '2026-12-04T07:30:00Z', 'capacity': 5, 'booked': 2, 'mine': false},
          ],
        };
      case 'POST /v1/sos':
        code = 201;
        body = <String, dynamic>{'sos_id': 'sos1', 'emergency_number': '112', 'message': 'The HyperLocall team has your alert and location.'};
      case 'POST /v1/pilot/documents':
        code = 201;
      case 'GET /v1/pilot/credits':
        body = <String, dynamic>{
          'credit_paise': tokensLow ? 500 : 50000,
          'held_paise': 0,
          'free_paise': tokensLow ? 500 : 50000,
          'fee_per_job_paise': 1000,
          'min_credit_paise': 0,
          'low': tokensLow,
          'topup_min_paise': 10000,
          'topup_max_paise': 500000,
          'topups': <Object>[],
        };
      case 'POST /v1/pilot/credits/topup':
        code = 201;
        body = <String, dynamic>{'reference': 'TP1', 'upi_link': ''};
      case 'GET /v1/pilot/returns':
        body = <String, dynamic>{'returns': legStatus == null ? <Object>[] : <Object>[_leg()]};
      case 'GET /v1/pilot/returns/available':
        body = <String, dynamic>{
          'returns': nearOpen
              ? <Object>[
                  <String, dynamic>{...(_leg()..remove('pickup_address')), 'pickup_area': 'Kothrud', 'distance_m': 600},
                ]
              : <Object>[],
        };
      case 'POST /v1/pilot/returns/rt1/claim':
        nearOpen = false;
        legStatus = 'approved';
        code = 204;
      case 'POST /v1/pilot/returns/rt1/pickup':
        legStatus = 'picked_up';
        code = 204;
      case 'POST /v1/pilot/returns/rt1/handover':
        legStatus = null;
        code = 204;
      case 'POST /v1/pilot/jobs/ord-1/rto':
        jobStatus = 'returning_to_sender';
        code = 204;
      case 'POST /v1/pilot/jobs/ord-1/rto/done':
        jobStatus = null;
        code = 204;
      case 'POST /v1/pilot/jobs/ord-1/collect':
        body = <String, dynamic>{'reference': 'HLP42', 'amount_paise': upiToCollect, 'upi_link': 'upi://pay?pa=hyperlocall@bank&am=120.00&tr=HLP42'};
      case 'GET /v1/pilot/jobs/ord-1/route':
        body = <String, dynamic>{
          'target': jobStatus == 'ready' ? 'pickup' : 'drop',
          'target_location': <String, dynamic>{'lat': 18.52, 'lng': 73.85},
          'distance_m': 2400,
          'eta_minutes': 9,
          'route': '',
        };
      case 'GET /v1/pilot/trips':
        body = <String, dynamic>{'trips': trips};
      case 'POST /v1/pilot/trips':
        code = 201;
        trips.add(<String, dynamic>{
          'trip_id': 'tr1',
          'kind': 'declared',
          'depart_at': bodies[key]?['depart_at'],
          'arrive_by': bodies[key]?['arrive_by'],
          'capacity_orders': bodies[key]?['capacity_orders'],
          'used_orders': 0,
        });
        body = <String, dynamic>{'trip_id': 'tr1'};
      case 'POST /v1/pilot/trips/tr1/cancel':
        trips.clear();
        code = 204;
      default:
        return _error(404, 'Not found.');
    }
    return http.Response(body == null ? '' : jsonEncode(body), code, headers: <String, String>{'content-type': 'application/json'});
  }

  /// _error is a server error answer.
  http.Response _error(int code, String message) =>
      http.Response(jsonEncode(<String, dynamic>{'error': <String, String>{'code': 'x', 'message': message}}), code, headers: <String, String>{'content-type': 'application/json'});

  /// saw tells whether the app sent "METHOD path".
  bool saw(String key) => calls.contains(key);
}

/// _services builds signed-in pilot services over the fake server.
Future<HlServices> _services(_Server server, {PhotoTaker? camera}) async {
  final TokenStore tokens = TokenStore(app: 'pilot', box: MemorySecretBox());
  await tokens.savePair(<String, dynamic>{'access_token': 'a', 'refresh_token': 'r', 'expires_in': 900});
  const HlConfig config = HlConfig(app: HlApp.pilot, apiBase: 'http://test', appVersion: '1.0.0');
  final HlApi api = HlApi(
    config: config,
    tokens: tokens,
    httpClient: MockClient.streaming((http.BaseRequest r, http.ByteStream body) async {
      final List<int> bytes = await body.toBytes();
      final http.Response res = await server.handle(r, r is http.MultipartRequest ? const <int>[] : bytes);
      return http.StreamedResponse(Stream<List<int>>.value(res.bodyBytes), res.statusCode, headers: res.headers);
    }),
  );
  return HlServices(
      config: config, tokens: tokens, api: api, cache: MemoryCache(), tier: DeviceTier.mid, camera: camera, appCheck: const _FakeCheck(), liveUpdates: false);
}

/// _FakeCheck stands in for Android's Play Integrity: its statement names the one-time number.
class _FakeCheck extends AppCheck {
  /// Creates the fake.
  const _FakeCheck();

  @override
  String get platform => 'android';

  @override
  Future<String?> token(String nonce) async => 'statement-$nonce';
}

/// _pumpApp starts the app at [start] on a phone-sized screen.
Future<void> _pumpApp(WidgetTester tester, HlServices services, String start, {LocationSource? location}) async {
  tester.view.physicalSize = const Size(1170, 2532);
  tester.view.devicePixelRatio = 3;
  addTearDown(tester.view.reset);
  await tester.pumpWidget(ProviderScope(
    overrides: [
      servicesProvider.overrideWithValue(services),
      locationSourceProvider.overrideWithValue(location ?? _FakeLocation()),
    ],
    child: PilotApp(services: services, start: start),
  ));
  await tester.pump();
  await tester.pump(const Duration(seconds: 1));
}

/// _slide drags the knob of the SlideToConfirm labelled [label] to the end.
Future<void> _slide(WidgetTester tester, String label) async {
  final Finder slider = find.ancestor(of: find.text(label), matching: find.byType(SlideToConfirm));
  expect(slider, findsOneWidget, reason: 'no slider "$label"');
  await tester.ensureVisible(slider);
  await tester.pump();
  final Finder knob = find.descendant(of: slider, matching: find.byIcon(Icons.keyboard_double_arrow_right_rounded));
  await tester.drag(knob, const Offset(600, 0));
  await tester.pump();
  await tester.pump(const Duration(seconds: 1));
}

/// _lib lists the app's Dart source files.
Iterable<File> _lib() => Directory('lib').listSync(recursive: true).whereType<File>().where((File f) => f.path.endsWith('.dart'));

void main() {
  test('every page has a back target, and every back target is a tab', () {
    final String source = File('lib/router.dart').readAsStringSync();
    final Iterable<String> pages = RegExp(r"_page\('[^']+', '([a-z_]+)'").allMatches(source).map((RegExpMatch m) => m.group(1)!);
    const Set<String> tabs = <String>{'duty', 'money', 'me'};
    for (final String name in pages) {
      expect(routeParents.containsKey(name), isTrue, reason: '$name has no back target');
      expect(tabs.contains(routeParents[name]), isTrue, reason: '$name goes back to a page that is not a tab');
    }
    expect(pages.length, 4);
  });

  test('screens use theme colours only (no colour literals)', () {
    final RegExp literal = RegExp(r'Color\(0x|Colors\.[a-z]|Color\.from(ARGB|RGBO)');
    for (final File f in _lib()) {
      final List<String> lines = f.readAsLinesSync();
      for (int i = 0; i < lines.length; i++) {
        expect(literal.hasMatch(lines[i]), isFalse, reason: '${f.path}:${i + 1} has a colour literal');
      }
    }
  });

  test('no rental wording anywhere in the pilot app', () {
    final RegExp rent = RegExp(r'\b(rent|rental|lease|deposit held)\b', caseSensitive: false);
    for (final File f in _lib()) {
      for (final String line in f.readAsLinesSync()) {
        if (!line.trimLeft().startsWith('//')) {
          expect(rent.hasMatch(line), isFalse, reason: '${f.path}: $line');
        }
      }
    }
  });

  test('no setState callback returns a Future (reloads assign inside a block)', () {
    final RegExp futureField = RegExp(r'Future<[^;=]*?>\??\s+(_\w+)\s*[=;]');
    for (final File f in _lib()) {
      final String source = f.readAsStringSync();
      for (final RegExpMatch m in futureField.allMatches(source)) {
        expect(source.contains('setState(() => ${m.group(1)} ='), isFalse, reason: '${f.path}: ${m.group(1)} is set in an arrow setState');
      }
    }
  });

  test('the app never sends a customer phone number or a cash amount it worked out itself', () {
    for (final File f in _lib()) {
      final String source = f.readAsStringSync();
      expect(source.contains("'phone'"), isFalse, reason: '${f.path} mentions a phone field');
      // The one amount the pilot sends is the token top-up they type themselves.
      if (f.uri.pathSegments.last != 'tokens.dart') {
        expect(RegExp(r"'amount_paise':").hasMatch(source), isFalse, reason: '${f.path} sends an amount');
      }
    }
  });

  testWidgets('going online asks for the location first, then goes online', (WidgetTester tester) async {
    final _Server server = _Server();
    final _FakeLocation location = _FakeLocation();
    await _pumpApp(tester, await _services(server), '/duty', location: location);
    expect(find.text('You are offline'), findsOneWidget);

    await tester.tap(find.text('Go online'));
    await tester.pump();
    await tester.pump(const Duration(seconds: 1));
    expect(location.asked, 1);
    expect(server.saw('GET /v1/pilot/device-check'), isTrue);
    // The daily phone check carries the Android statement for the server's one-time number.
    expect(server.bodies['POST /v1/pilot/device-check'], <String, dynamic>{'platform': 'android', 'nonce': 'n1', 'token': 'statement-n1'});
    expect(server.bodies['POST /v1/pilot/status'], <String, dynamic>{'status': 'online'});
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('You are online'), findsOneWidget);
    expect(find.text('Slide to end shift'), findsOneWidget, reason: 'ending a shift is a slide, never a stray tap');
    await tester.pump(const Duration(seconds: 4));
  });

  testWidgets('without location permission the pilot stays offline and is told why', (WidgetTester tester) async {
    final _Server server = _Server();
    await _pumpApp(tester, await _services(server), '/duty', location: _FakeLocation(access: LocationAccess.deniedForever));
    await tester.tap(find.text('Go online'));
    await tester.pump();
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('Allow location to go online'), findsOneWidget);
    expect(server.saw('POST /v1/pilot/status'), isFalse);
    await tester.tap(find.text('Not now'));
    await tester.pump(const Duration(seconds: 1));
  });

  testWidgets('an offer shows the real time left and is accepted by sliding; the trip opens', (WidgetTester tester) async {
    final _Server server = _Server()
      ..status = 'online'
      ..offerOpen = true;
    await _pumpApp(tester, await _services(server), '/money');
    await tester.pump(const Duration(seconds: 1));
    // The offer shows over any tab.
    expect(find.text('₹45'), findsOneWidget);
    expect(find.textContaining('Answer in 0:'), findsOneWidget);
    expect(find.text('Collect ₹265.43 cash'), findsOneWidget);

    await _slide(tester, 'Slide to accept');
    expect(server.saw('POST /v1/pilot/offers/of1/accept'), isTrue);
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('#A1'), findsOneWidget, reason: 'the trip page opens');
    expect(find.text('Pick up'), findsOneWidget);
    await tester.pump(const Duration(seconds: 4));
  });

  testWidgets('pickup needs the store code; delivery sends a fresh position before the customer code', (WidgetTester tester) async {
    final _Server server = _Server()
      ..status = 'online'
      ..jobStatus = 'ready';
    await _pumpApp(tester, await _services(server), '/job/ord-1');
    await tester.pump(const Duration(seconds: 1));

    await tester.enterText(find.byType(TextField).first, '1234');
    await _slide(tester, 'Slide when picked up');
    expect(server.bodies['POST /v1/pilot/jobs/ord-1/pickup'], <String, dynamic>{'code': '1234'});
    // Let the "Picked up" message fade so it does not cover the slider at the bottom (its timer
    // starts once it has slid in).
    await tester.pump(const Duration(seconds: 1));
    await tester.pump(const Duration(seconds: 5));
    await tester.pump(const Duration(seconds: 1));

    // At the customer: the address and the cash to collect, never a phone number.
    expect(find.text('Asha'), findsOneWidget);
    expect(find.text('Collect ₹265.43 cash'), findsOneWidget);
    await tester.enterText(find.byType(TextField).first, '5678');
    await _slide(tester, 'Slide when delivered');
    final int located = server.calls.lastIndexOf('POST /v1/pilot/location');
    final int delivered = server.calls.indexOf('POST /v1/pilot/jobs/ord-1/deliver');
    expect(located, greaterThanOrEqualTo(0), reason: 'the position is sent before delivering');
    expect(located, lessThan(delivered));
    expect(server.bodies['POST /v1/pilot/jobs/ord-1/deliver'], <String, dynamic>{'code': '5678'});
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('Delivered. Well done!'), findsOneWidget);
    await tester.tap(find.text('Back to duty'));
    await tester.pump(const Duration(seconds: 2));
  });

  testWidgets('cash is handed over by slide; the server works out the amount', (WidgetTester tester) async {
    final _Server server = _Server();
    await _pumpApp(tester, await _services(server), '/money');
    await tester.pump(const Duration(seconds: 1));
    await _slide(tester, 'I handed over ₹265.43');
    expect(server.bodies['POST /v1/pilot/cash/deposits'], <String, dynamic>{'store_id': 's1'});
    await tester.pump(const Duration(seconds: 4));
  });

  testWidgets('SOS sends the location and then offers the emergency number', (WidgetTester tester) async {
    final _Server server = _Server();
    await _pumpApp(tester, await _services(server), '/duty');
    await tester.tap(find.text('SOS'));
    await tester.pump();
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('Call 112'), findsOneWidget, reason: 'the emergency number is there even before sending');
    await _slide(tester, 'Slide to send SOS');
    final Map<String, dynamic>? sos = server.bodies['POST /v1/sos'];
    expect(sos?['lat'], 18.52);
    expect(sos?['lng'], 73.85);
    expect(find.text('Help is coming'), findsOneWidget);
  });

  testWidgets('a joining pilot adds a document with a camera photo', (WidgetTester tester) async {
    final _Server server = _Server()..onboarding = 'applying';
    final _FakeCamera camera = _FakeCamera();
    await _pumpApp(tester, await _services(server, camera: camera), '/join');
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('Join as a pilot'), findsOneWidget);
    expect(find.text('Kothrud, Pune'), findsOneWidget, reason: 'the home zones come from the server');

    await tester.scrollUntilVisible(find.text('Driving licence'), 300, scrollable: find.byType(Scrollable).first);
    await tester.tap(find.text('Driving licence'));
    await tester.pump();
    await tester.pump(const Duration(seconds: 1));
    await tester.enterText(find.byType(TextField).last, 'MH1420110012345');
    await tester.tap(find.text('Choose expiry date'));
    await tester.pump(const Duration(seconds: 1));
    await tester.tap(find.text('OK'));
    await tester.pump(const Duration(seconds: 1));
    await tester.tap(find.text('Take photo and add'));
    await tester.pump();
    await tester.pump(const Duration(seconds: 1));

    expect(camera.taken, 1);
    final Map<String, String>? form = server.forms['/v1/pilot/documents'];
    expect(form?['kind'], 'driving_licence');
    expect(form?['number'], 'MH1420110012345');
    expect(form?['expires_on'], matches(RegExp(r'^\d{4}-\d{2}-\d{2}$')));
    await tester.pump(const Duration(seconds: 4));
  });

  testWidgets('only the work types the server opens are shown (an off service leaves no trace)', (WidgetTester tester) async {
    final _Server server = _Server();
    await _pumpApp(tester, await _services(server), '/duty');
    await tester.pump(const Duration(seconds: 1));
    expect(find.byKey(const ValueKey<String>('work-essentials')), findsOneWidget);
    expect(find.byKey(const ValueKey<String>('work-parcel')), findsOneWidget);
    // Food is switched off on the server, so the pilot sees nothing of it.
    expect(find.byKey(const ValueKey<String>('work-food')), findsNothing);
    expect(find.textContaining('Food'), findsNothing);
  });

  testWidgets('with no work type open the pilot is told so, with no empty chips', (WidgetTester tester) async {
    final _Server server = _Server()..jobTypes = <Map<String, dynamic>>[];
    await _pumpApp(tester, await _services(server), '/duty');
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('No deliveries are open for you right now.'), findsOneWidget);
    expect(find.text('You get work from'), findsNothing);
  });

  testWidgets('low tokens are flagged on Duty, and an offer says the service and the tokens it uses', (WidgetTester tester) async {
    final _Server server = _Server()
      ..status = 'online'
      ..tokensLow = true
      ..offerOpen = true;
    await _pumpApp(tester, await _services(server), '/duty');
    await tester.pump(const Duration(seconds: 1));
    expect(find.byKey(const ValueKey<String>('tokens-low')), findsOneWidget);
    expect(find.text('Uses ₹10 of your tokens on delivery'), findsOneWidget);
    expect(find.textContaining('Essentials'), findsWidgets);
    await tester.pump(const Duration(seconds: 4));
  });

  testWidgets('tokens are topped up with the amount the pilot types; nothing is suggested', (WidgetTester tester) async {
    final _Server server = _Server();
    await _pumpApp(tester, await _services(server), '/money');
    await tester.pump(const Duration(seconds: 1));
    await tester.tap(find.byKey(const ValueKey<String>('top-up')));
    await tester.pump();
    await tester.pump(const Duration(seconds: 1));
    final Finder field = find.descendant(of: find.byType(BottomSheet), matching: find.byType(TextField));
    expect(tester.widget<TextField>(field).controller?.text, isEmpty, reason: 'no amount is preselected');
    await tester.enterText(field, '50');
    await tester.tap(find.text('Pay by UPI'));
    await tester.pump();
    expect(server.saw('POST /v1/pilot/credits/topup'), isFalse, reason: 'below the minimum is refused in the app');
    await tester.pump(const Duration(seconds: 4));
    await tester.enterText(field, '200');
    await tester.tap(find.text('Pay by UPI'));
    await tester.pump();
    await tester.pump(const Duration(seconds: 1));
    expect(server.bodies['POST /v1/pilot/credits/topup'], <String, dynamic>{'amount_paise': 20000});
    await tester.pump(const Duration(seconds: 4));
  });

  testWidgets('a return near the pilot is taken, collected with the customer code and handed over with the store OTP', (WidgetTester tester) async {
    final _Server server = _Server()
      ..status = 'online'
      ..nearOpen = true;
    await _pumpApp(tester, await _services(server), '/duty');
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('Kothrud to Sai Kirana'), findsOneWidget);
    expect(find.text('Uses no tokens'), findsOneWidget, reason: 'return legs never use tokens');
    await tester.ensureVisible(find.text('Take this return'));
    await tester.tap(find.text('Take this return'));
    await tester.pump();
    await tester.pump(const Duration(seconds: 1));
    expect(server.saw('POST /v1/pilot/returns/rt1/claim'), isTrue);
    // Taking the return opens it.
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('#B7'), findsOneWidget);
    expect(find.text('The store pays you ₹30 at handover'), findsOneWidget);
    await tester.enterText(find.byType(TextField).first, '4321');
    await _slide(tester, 'Slide when collected');
    expect(server.bodies['POST /v1/pilot/returns/rt1/pickup'], <String, dynamic>{'code': '4321'});
    await tester.pump(const Duration(seconds: 1));
    await tester.pump(const Duration(seconds: 5));
    await tester.pump(const Duration(seconds: 1));

    await tester.enterText(find.byType(TextField).first, '9876');
    await _slide(tester, 'Slide when handed to the store');
    expect(server.bodies['POST /v1/pilot/returns/rt1/handover'], <String, dynamic>{'code': '9876'});
    await tester.pump(const Duration(seconds: 4));
  });

  testWidgets('a parcel that cannot be delivered goes back to its sender with their return code', (WidgetTester tester) async {
    final _Server server = _Server()
      ..status = 'online'
      ..kind = 'parcel'
      ..jobStatus = 'picked_up';
    await _pumpApp(tester, await _services(server), '/job/ord-1');
    await tester.pump(const Duration(seconds: 1));
    await tester.ensureVisible(find.byKey(const ValueKey<String>('rto')));
    await tester.tap(find.byKey(const ValueKey<String>('rto')));
    await tester.pump();
    await tester.pump(const Duration(seconds: 1));
    // No reason is preselected: the pilot picks one.
    await tester.tap(find.byKey(const ValueKey<String>('rto-receiver_refused')));
    await tester.pump();
    await tester.pump(const Duration(seconds: 1));
    final int located = server.calls.lastIndexOf('POST /v1/pilot/location');
    expect(located, lessThan(server.calls.indexOf('POST /v1/pilot/jobs/ord-1/rto')), reason: 'the position is sent first');
    expect(server.bodies['POST /v1/pilot/jobs/ord-1/rto'], <String, dynamic>{'reason': 'receiver_refused'});
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('Why: Receiver refused the parcel'), findsOneWidget);
    await tester.pump(const Duration(seconds: 5));
    await tester.pump(const Duration(seconds: 1));

    await tester.enterText(find.byType(TextField).first, '2468');
    await _slide(tester, 'Slide when handed back');
    expect(server.bodies['POST /v1/pilot/jobs/ord-1/rto/done'], <String, dynamic>{'code': '2468'});
    await tester.pump(const Duration(seconds: 4));
  });

  testWidgets('the receiver pays by UPI with a code on the pilot phone; the app waits for the bank', (WidgetTester tester) async {
    final _Server server = _Server()
      ..status = 'online'
      ..kind = 'parcel'
      ..jobStatus = 'picked_up'
      ..upiToCollect = 12000;
    await _pumpApp(tester, await _services(server), '/job/ord-1');
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('Collect ₹120 by UPI'), findsOneWidget);
    await tester.ensureVisible(find.byKey(const ValueKey<String>('show-upi')));
    await tester.tap(find.byKey(const ValueKey<String>('show-upi')));
    await tester.pump();
    await tester.pump(const Duration(seconds: 1));
    expect(server.saw('POST /v1/pilot/jobs/ord-1/collect'), isTrue);
    expect(find.byType(QrImageView), findsOneWidget);
    expect(find.text('Reference HLP42'), findsOneWidget);
    expect(find.text('Payment received. You can hand over now.'), findsNothing, reason: 'never trusted from a payment screen');

    server.upiToCollect = 0;
    await tester.pump(const Duration(seconds: 5));
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('Payment received. You can hand over now.'), findsOneWidget);
    await tester.pump(const Duration(seconds: 4));
  });

  testWidgets('a route is planned from where the pilot is, with picked times, and can be cancelled', (WidgetTester tester) async {
    final _Server server = _Server();
    await _pumpApp(tester, await _services(server), '/routes');
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('No routes planned.'), findsOneWidget);
    await tester.tap(find.byKey(const ValueKey<String>('plan-route')));
    await tester.pump();
    await tester.pump(const Duration(seconds: 1));

    for (final String end in <String>['route-from', 'route-to']) {
      await tester.tap(find.byKey(ValueKey<String>(end)));
      await tester.pump();
      await tester.pump(const Duration(seconds: 1));
      await tester.tap(find.byKey(const ValueKey<String>('here')));
      await tester.pump();
      await tester.pump(const Duration(seconds: 1));
    }
    await tester.tap(find.text('Save route'));
    await tester.pump();
    expect(server.saw('POST /v1/pilot/trips'), isFalse, reason: 'both times are needed first');
    // Let the message fade so it does not sit over the pickers' buttons.
    await tester.pump(const Duration(seconds: 1));
    await tester.pump(const Duration(seconds: 5));
    await tester.pump(const Duration(seconds: 1));

    for (final String label in <String>['Leave at', 'Arrive by']) {
      await tester.tap(find.text(label));
      await tester.pump();
      await tester.pump(const Duration(seconds: 1));
      await tester.tap(find.text('OK'));
      await tester.pump();
      await tester.pump(const Duration(seconds: 1));
      await tester.tap(find.text('OK'));
      await tester.pump();
      await tester.pump(const Duration(seconds: 1));
    }
    await tester.tap(find.text('Save route'));
    await tester.pump();
    await tester.pump(const Duration(seconds: 1));
    final Map<String, dynamic>? sent = server.bodies['POST /v1/pilot/trips'];
    expect(sent?['from'], <String, dynamic>{'lat': 18.52, 'lng': 73.85});
    expect(sent?['capacity_orders'], 1, reason: 'the smallest load, nothing upsold');
    expect(sent?['depart_at'], isA<String>());
    expect(sent?['arrive_by'], isA<String>());
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('0 of 1 orders on it'), findsOneWidget);
    await tester.tap(find.text('Cancel'));
    await tester.pump();
    await tester.pump(const Duration(seconds: 1));
    expect(server.saw('POST /v1/pilot/trips/tr1/cancel'), isTrue);
    await tester.pump(const Duration(seconds: 4));
  });

  test('every pilot line has spoken Hindi and Marathi, and the table is whole', () {
    final RegExp call = RegExp(r"""(?<![\w.])tr\(\s*('(?:[^'\\]|\\.)*'|"(?:[^"\\]|\\.)*")""");
    final Set<String> used = <String>{};
    for (final File f in _lib()) {
      final String code = f.readAsLinesSync().where((String l) => !l.trimLeft().startsWith('//')).join(' ').replaceAll(RegExp(r"'\s+'"), '');
      for (final Match m in call.allMatches(code)) {
        final String lit = m.group(1)!;
        used.add(lit.substring(1, lit.length - 1).replaceAll(r"\'", "'").replaceAll(r'\"', '"').replaceAll(r'\n', '\n').replaceAll(r'\$', r'$'));
      }
    }
    final Set<String> bundled = <String>{...pilotTexts.map((HlText t) => t.en), ...kitTexts.map((HlText t) => t.en)};
    expect(used.difference(bundled), isEmpty, reason: 'lines without Hindi/Marathi');
    final RegExp placeholder = RegExp(r'\{[a-z0-9_]+\}');
    List<String> holes(String s) => placeholder.allMatches(s).map((Match m) => m.group(0)!).toList()..sort();
    final Set<String> keys = kitTexts.map((HlText t) => t.key).toSet();
    final Set<String> lines = kitTexts.map((HlText t) => '${t.context}|${t.en}').toSet();
    for (final HlText t in pilotTexts) {
      expect(RegExp(r'^[a-z0-9_.]{2,80}$').hasMatch(t.key), isTrue, reason: t.key);
      expect(keys.add(t.key), isTrue, reason: 'duplicate key ${t.key}');
      expect(lines.add('${t.context}|${t.en}'), isTrue, reason: 'line in two tables: ${t.en}');
      for (final String s in <String>[t.hi, t.mr]) {
        expect(s.trim(), isNotEmpty, reason: t.key);
        expect(holes(s), holes(t.en), reason: '${t.key}: placeholders differ');
      }
    }
  });

  testWidgets('the app speaks Hindi when the pilot picks it', (WidgetTester tester) async {
    final _Server server = _Server();
    final HlServices services = await _services(server);
    await services.strings.setLang(HlLang.hi);
    addTearDown(() => services.strings.setLang(HlLang.en));
    await _pumpApp(tester, services, '/duty');
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('आप ऑफ़लाइन हैं'), findsOneWidget);
    expect(find.text('You are offline'), findsNothing);
    // Service names come from the server in each language.
    expect(find.text('ज़रूरी सामान'), findsOneWidget);
  });

  // Hindi and Marathi lines run longer than English, so each language is laid out too.
  for (final HlLang lang in HlLang.values) {
    for (final String route in <String>['/duty', '/money', '/me', '/job/ord-1', '/join', '/shifts', '/return/rt1', '/routes']) {
      testWidgets('$route lays out at 1.3x text without overflow (${lang.code})', (WidgetTester tester) async {
        tester.platformDispatcher.textScaleFactorTestValue = 1.3;
        addTearDown(tester.platformDispatcher.clearTextScaleFactorTestValue);
        final _Server server = _Server()
          ..onboarding = route == '/join' ? 'applying' : 'approved'
          ..status = 'online'
          ..offerOpen = route == '/duty'
          ..tokensLow = true
          ..nearOpen = true
          ..legStatus = 'approved'
          ..kind = 'parcel'
          ..upiToCollect = 12000
          ..jobStatus = 'picked_up';
        server.trips.add(<String, dynamic>{
          'trip_id': 'tr1', 'kind': 'declared', 'depart_at': '2026-12-05T10:00:00Z', 'arrive_by': '2026-12-05T11:00:00Z', 'capacity_orders': 3, 'used_orders': 0,
        });
        final HlServices services = await _services(server);
        await services.strings.setLang(lang);
        addTearDown(() => services.strings.setLang(HlLang.en));
        await _pumpApp(tester, services, route);
        await tester.pump(const Duration(seconds: 1));
        expect(tester.takeException(), isNull);
        await tester.pump(const Duration(seconds: 4));
      });
    }
  }
}
