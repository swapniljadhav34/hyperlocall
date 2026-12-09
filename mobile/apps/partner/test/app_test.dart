// Partner app tests: the route contract, the no-colour-literals rule, the no-rentals rule, the
// translation tables, and the main store flows against a fake server: the board shows a new order;
// the store confirms a UPI payment only by sliding, accepts (an equal choice with rejecting), packs,
// substitutes and weighs, has the pharmacist check a prescription, marks ready (a slide) and then
// sees the pickup code; a booked job starts with the customer's code and a camera photo; joining
// lists only services the switchboard offers with nothing chosen for the owner; a switched-off
// service leaves no tile, page or request behind; tokens, refunds (UTR + proof), returns and new
// products with camera photos; Pro mode (pass cards, confirm or turn down with a reason as equal
// choices, extras the customer answers, finishing only after the customer paid, the job menu with
// nothing chosen, guarantee claims) and scrap (scale photo for every kg weighing, re-weigh requests,
// paying the customer by slide, equal accept/turn down, the rate card).

import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';
import 'package:hl_partner/l10n/partner_texts.dart';
import 'package:hl_partner/main.dart';
import 'package:hl_partner/router.dart';
import 'package:hl_partner/screens/money.dart';
import 'package:hl_partner/screens/onboarding.dart';
import 'package:hl_partner/screens/print_jobs.dart';
import 'package:hl_partner/state.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';

/// _FakeCamera returns a fixed photo instead of opening the camera.
class _FakeCamera implements PhotoTaker {
  /// taken counts how many photos were asked for.
  int taken = 0;

  @override
  Future<TakenPhoto?> take() async {
    taken++;
    return const TakenPhoto(bytes: <int>[0xFF, 0xD8, 0xFF, 0xD9], name: 'proof.jpg');
  }
}

/// _Server is a fake HyperLocall server for one store, with one goods order and one booking whose
/// states move as the app acts on them. It records every request the app made.
class _Server {
  /// requests are every request the app made (multipart uploads are recorded by path only).
  final List<http.BaseRequest> requests = <http.BaseRequest>[];

  /// bodies are the JSON bodies of the requests, by "METHOD path".
  final Map<String, Map<String, dynamic>> bodies = <String, Map<String, dynamic>>{};

  /// orderStatus is the goods order's current status.
  String orderStatus = 'placed';

  /// paymentPending is true until the store confirms the UPI payment.
  bool paymentPending = true;

  /// bookingStatus is the booked job's current status.
  String bookingStatus = 'accepted';

  /// extras are the booking's proposed extras' statuses (empty = none proposed).
  List<String> extras = <String>[];

  /// staff are the business's people (the owner and one professional).
  List<Map<String, dynamic>> staff = <Map<String, dynamic>>[
    <String, dynamic>{'id': 'st-1', 'name': 'Meera', 'role': 'owner', 'is_active': true},
    <String, dynamic>{'id': 'st-2', 'name': 'Ravi', 'role': 'professional', 'is_active': true},
  ];

  /// scrapStatus, weighed, approved and reweigh are the scrap pickup's state.
  String scrapStatus = 'started';
  bool weighed = false, approved = false, reweigh = false;

  /// _booking is the business's view of the booked job.
  Map<String, dynamic> _booking() => <String, dynamic>{
        'order_id': 'bk-1', 'code': 'B7', 'status': bookingStatus, 'service_key': 'grooming', 'total_paise': 49900, 'payment_method': 'upi_at_door',
        'instructions': 'Ring the bell twice', 'at_store': false, 'slot_start': '2026-12-03T11:00:00Z', 'slot_end': '2026-12-03T12:00:00Z',
        'address': bookingStatus == 'placed' ? <String, dynamic>{'line2': 'Kothrud', 'city': 'Pune'} : <String, dynamic>{'line1': 'Flat 4, Lane 3', 'line2': 'Kothrud', 'city': 'Pune'},
        'professional_id': bookingStatus == 'placed' ? null : 'st-2', 'professional_first_name': bookingStatus == 'placed' ? null : 'Ravi',
        'preferred_pro_id': 'st-2', 'preferred_pro_first_name': 'Ravi', 'before_photo_ids': <String>[], 'after_photo_ids': <String>[],
        'start_code_required': true, 'has_prescription': false, 'documents': <Object>[], 'claims': <Object>[],
        'lines': <Map<String, dynamic>>[
          <String, dynamic>{'line_no': 1, 'name': 'Haircut at home', 'qty': 1, 'unit_paise': 45000, 'is_extra': false, 'status': 'ok'},
          <String, dynamic>{'line_no': 2, 'name': 'Visit charge', 'qty': 1, 'unit_paise': 4900, 'is_extra': false, 'status': 'ok'},
          for (int i = 0; i < extras.length; i++)
            <String, dynamic>{'line_no': 3 + i, 'name': 'Hair spa', 'qty': 1, 'unit_paise': 15000, 'is_extra': true, 'status': extras[i]},
        ],
      };

  /// _pickup is the dealer's view of the scrap pickup.
  Map<String, dynamic> _pickup() => <String, dynamic>{
        'order_id': 'sp-1', 'code': 'S4', 'status': scrapStatus, 'payout_method': 'upi', 'estimate': 'You may get ₹120–₹750',
        'slot_start': '2026-12-03T11:00:00Z', 'address': <String, dynamic>{'line1': 'Flat 9', 'city': 'Pune'},
        'materials': <String>['paper', 'iron'], 'weight_band': '10_25', 'photo_ids': <String>['ph1'], 'value_paise': weighed ? 12000 : 0,
        'rates': <Map<String, dynamic>>[
          <String, dynamic>{'material': 'paper', 'name': 'Newspaper', 'unit': 'kg', 'rate_paise': 1200},
          <String, dynamic>{'material': 'fridge', 'name': 'Old fridge', 'unit': 'piece', 'rate_paise': 50000},
        ],
        'lines': weighed
            ? <Map<String, dynamic>>[<String, dynamic>{'material': 'paper', 'name': 'Newspaper', 'unit': 'kg', 'quantity': 10000, 'rate_paise': 1200, 'amount_paise': 12000, 'scale_photo_id': 'm-1'}]
            : <Object>[],
        'weighed_at': weighed ? '2026-12-03T11:10:00Z' : null,
        'approved_at': approved ? '2026-12-03T11:12:00Z' : null,
        'reweigh_asked_at': reweigh ? '2026-12-03T11:11:00Z' : null,
        if (approved) 'pay_to_upi_id': 'asha@okaxis',
      };

  /// prescription is the order's prescription status ('' when none is needed).
  String prescription = '';

  /// services are the services the switchboard lets this store work in (an off one is never listed).
  List<Map<String, dynamic>> services = <Map<String, dynamic>>[
    <String, dynamic>{'key': 'essentials', 'name_en': 'Essentials', 'name_hi': 'ज़रूरी सामान', 'name_mr': 'जीवनावश्यक', 'sold_as': 'goods', 'mode': 'transactional', 'categories': <Map<String, dynamic>>[
      <String, dynamic>{'id': 11, 'key': 'staples', 'name_en': 'Staples', 'name_hi': 'राशन', 'name_mr': 'धान्य'},
    ]},
    <String, dynamic>{'key': 'grooming', 'name_en': 'Grooming', 'name_hi': 'ग्रूमिंग', 'name_mr': 'ग्रूमिंग', 'sold_as': 'booking', 'mode': 'transactional', 'categories': <Object>[]},
    <String, dynamic>{'key': 'scrap', 'name_en': 'Scrap', 'name_hi': 'कबाड़', 'name_mr': 'भंगार', 'sold_as': 'scrap', 'mode': 'transactional', 'categories': <Object>[]},
  ];

  /// refundStatus is the owed refund's status.
  String refundStatus = 'owed';

  /// returnStatus is the return's status.
  String returnStatus = 'at_store';

  /// _order is the store's view of the goods order.
  Map<String, dynamic> _order() => <String, dynamic>{
        'id': 'ord-1',
        'code': 'A1',
        'status': orderStatus,
        'tier': 'instant',
        'payment_method': 'upi_store',
        'payment_status': paymentPending ? 'claimed' : 'paid',
        'total_paise': 26543,
        'created_at': '2026-12-03T10:00:00Z',
        'lines': <Map<String, dynamic>>[
          <String, dynamic>{'line_no': 1, 'name': 'Atta 5 kg', 'unit': '5 kg', 'qty': 1, 'unit_paise': 24000, 'status': 'ok', 'substitution_pref': 'similar', 'product_id': 'p1'},
          <String, dynamic>{'line_no': 2, 'name': 'Onions', 'unit': '1 kg', 'qty': 1, 'unit_paise': 2543, 'status': 'ok', 'substitution_pref': 'none', 'sold_loose': true, 'weight_g': 1000},
        ],
        'substitutions': <Object>[],
        'seller_name': 'Sai Traders',
        'prescription_status': prescription,
        'pending_payments': paymentPending
            ? <Map<String, dynamic>>[
                <String, dynamic>{'id': 'pay-1', 'method': 'upi_store', 'amount_paise': 26543, 'claimed_utr': '123456789012', 'status': 'claimed'},
              ]
            : <Object>[],
        if (orderStatus == 'ready') 'pickup_code': '4821',
      };

  /// handle answers one request.
  Future<http.Response> handle(http.BaseRequest r) async {
    requests.add(r);
    final String p = r.url.path;
    final String key = '${r.method} $p';
    if (r is http.Request && r.body.isNotEmpty) {
      bodies[key] = jsonDecode(r.body) as Map<String, dynamic>;
    }
    Object body;
    switch (key) {
      case 'GET /v1/partner/me':
        body = <String, dynamic>{
          'current': <String, dynamic>{'partner_id': 'pt1', 'store_id': 's1', 'role': 'owner', 'business_name': 'Sai Traders', 'store_name': 'Sai Kirana', 'store_status': 'live'},
        };
      case 'GET /v1/partner/store':
        body = <String, dynamic>{
          'store': <String, dynamic>{'id': 's1', 'name': 'Sai Kirana', 'is_open': true, 'can_sell': true, 'sell_block_reason': ''},
        };
      case 'GET /v1/partner/orders':
        body = <String, dynamic>{
          'orders': <Map<String, dynamic>>[
            <String, dynamic>{'id': 'ord-1', 'code': 'A1', 'status': orderStatus, 'total_paise': 26543, 'payment_status': 'claimed', 'created_at': '2026-12-03T10:00:00Z'},
          ],
        };
      case 'GET /v1/partner/pos/day':
        body = <String, dynamic>{
          'date': '2026-12-03',
          'by_method': <String, dynamic>{
            'cash': <String, dynamic>{'sales': 2, 'total_paise': 15000},
            'upi': <String, dynamic>{'sales': 1, 'total_paise': 5000},
          },
        };
      case 'GET /v1/partner/stock':
        body = <String, dynamic>{
          'stock': <Map<String, dynamic>>[
            <String, dynamic>{'offer_id': 'o2', 'product_id': 'p2', 'name': 'Atta 10 kg', 'unit': '10 kg', 'price_paise': 46000, 'on_hand': 6, 'held': 1, 'free': 5, 'low_stock_at': 2, 'product_status': 'approved', 'is_active': true},
          ],
        };
      case 'GET /v1/partner/services':
        body = <String, dynamic>{'services': services};
      case 'GET /v1/partner/business-types':
        body = <String, dynamic>{
          'business_types': <Map<String, dynamic>>[
            for (final Map<String, dynamic> s in services) <String, dynamic>{...s, 'licences': <Object>[]},
          ],
        };
      case 'POST /v1/partner/register':
        body = <String, dynamic>{'kind': 'store', 'partner_id': 'pt2', 'tokens': <String, dynamic>{'access_token': 'a2', 'refresh_token': 'r2', 'expires_in': 900}};
      case 'GET /v1/partner/credits':
        body = <String, dynamic>{'credit_paise': 120000, 'dues_paise': 0, 'topup_min_paise': 50000, 'topup_max_paise': 5000000, 'topups': <Object>[]};
      case 'POST /v1/partner/credits/topup':
        body = <String, dynamic>{'reference': 'HLT-9', 'amount_paise': bodies[key]!['amount_paise'], 'upi_link': 'upi://pay?pa=hyperlocall@bank&tr=HLT-9'};
      case 'GET /v1/partner/refunds':
        body = <String, dynamic>{
          'refunds': <Map<String, dynamic>>[
            <String, dynamic>{
              'id': 'rf1', 'order_id': 'ord-1', 'order_code': 'A1', 'amount_paise': 2543, 'reason': 'removed', 'status': refundStatus, 'offer': '', 'utr': '',
              'due_by': DateTime.now().add(const Duration(hours: 20)).toUtc().toIso8601String(), 'pay_to': 'asha@okaxis', 'return_id': '',
            },
          ],
        };
      case 'POST /v1/partner/refunds/rf1/upi':
        refundStatus = 'upi_sent';
        body = <String, dynamic>{'ok': true};
      case 'GET /v1/partner/returns':
        body = <String, dynamic>{
          'returns': <Map<String, dynamic>>[
            <String, dynamic>{
              'id': 'r1', 'order_id': 'ord-1', 'order_code': 'A1', 'status': returnStatus, 'reason': 'damaged', 'note': 'Torn pack', 'photo_ids': <String>['ph1'],
              'customer_fault': false, 'pickup_fee_paise': 0, 'item_value_paise': 24000, 'refund_paise': 24000, 'created_at': '2026-12-03T10:00:00Z',
              'lines': <Map<String, dynamic>>[<String, dynamic>{'line_no': 1, 'name': 'Atta 5 kg', 'qty': 1, 'serial': ''}],
            },
          ],
        };
      case 'GET /v1/partner/returns/r1/photo':
        return http.Response.bytes(<int>[0xFF, 0xD8, 0xFF, 0xD9], 200, headers: <String, String>{'content-type': 'image/jpeg'});
      case 'POST /v1/partner/returns/r1/inspect':
        returnStatus = bodies[key]!['approve'] == true ? 'accepted' : 'disputed';
        body = <String, dynamic>{'refund_paise': 24000};
      case 'GET /v1/partner/cash-deposits':
        body = <String, dynamic>{'deposits': <Object>[]};
      case 'GET /v1/partner/pilot-dues':
        body = <String, dynamic>{'dues': <Object>[]};
      case 'GET /v1/partner/invoices':
        body = <String, dynamic>{'invoices': <Object>[]};
      case 'GET /v1/partner/catalog/lookup':
        body = <String, dynamic>{'found': false};
      case 'POST /v1/partner/products':
        body = <String, dynamic>{'product': <String, dynamic>{'id': 'p9'}};
      case 'POST /v1/partner/offers':
        body = <String, dynamic>{'offer_id': 'o9'};
      case 'GET /v1/media/m-1/file':
        return http.Response.bytes(<int>[0xFF, 0xD8, 0xFF, 0xD9], 200, headers: <String, String>{'content-type': 'image/jpeg'});
      case 'GET /v1/partner/orders/ord-1/prescription':
        return http.Response.bytes(<int>[37, 80, 68, 70], 200, headers: <String, String>{'content-type': 'application/pdf'});
      case 'POST /v1/partner/orders/ord-1/prescription/decision':
        prescription = bodies[key]!['approve'] == true ? 'approved' : 'rejected';
        body = <String, dynamic>{'prescription_status': prescription};
      case 'POST /v1/partner/orders/ord-1/lines/1/substitute' || 'POST /v1/partner/orders/ord-1/lines/2/weight':
        body = <String, dynamic>{'order': _order()};
      case 'GET /v1/partner/orders/ord-1':
        body = <String, dynamic>{'order': _order()};
      case 'GET /v1/partner/orders/ord-1/print-jobs':
        body = <String, dynamic>{
          'print_jobs': <Map<String, dynamic>>[
            <String, dynamic>{
              'id': 'j1', 'copies': 2, 'sides': 'double', 'note': 'Staple please', 'pages': 3, 'billable_pages': 6,
              'files': <Map<String, dynamic>>[
                <String, dynamic>{'id': 'f1', 'file_name': 'notes.pdf', 'content_type': 'application/pdf', 'page_range': '1-2', 'pages': 3, 'available': true},
              ],
            },
          ],
        };
      case 'GET /v1/partner/print-files/f1':
        return http.Response.bytes(<int>[37, 80, 68, 70], 200, headers: <String, String>{'content-type': 'application/pdf'});
      case 'POST /v1/partner/payments/pay-1/received':
        paymentPending = false;
        body = <String, dynamic>{'payment': <String, dynamic>{'id': 'pay-1', 'status': 'paid'}};
      case 'POST /v1/partner/orders/ord-1/accept':
        orderStatus = 'accepted';
        body = <String, dynamic>{'order': _order()};
      case 'POST /v1/partner/orders/ord-1/packing':
        orderStatus = 'packing';
        body = <String, dynamic>{'order': _order()};
      case 'POST /v1/partner/orders/ord-1/ready':
        orderStatus = 'ready';
        body = <String, dynamic>{'order': _order()};
      case 'GET /v1/partner/bookings':
        body = <String, dynamic>{
          'bookings': <Map<String, dynamic>>[
            <String, dynamic>{
              'order_id': 'bk-1', 'code': 'B7', 'status': bookingStatus, 'slot_start': DateTime.now().toUtc().toIso8601String(), 'at_store': false, 'total_paise': 49900,
              'service_key': 'grooming', 'item': 'Haircut at home', 'item_count': 2, 'extras_waiting': extras.where((String e) => e == 'proposed').length,
            },
          ],
        };
      case 'GET /v1/partner/bookings/bk-1':
        body = <String, dynamic>{'booking': _booking()};
      case 'POST /v1/partner/bookings/bk-1/accept':
        bookingStatus = 'accepted';
        return http.Response('', 204);
      case 'POST /v1/partner/bookings/bk-1/decline':
        bookingStatus = 'cancelled';
        return http.Response('', 204);
      case 'POST /v1/partner/bookings/bk-1/extras':
        extras = <String>[...extras, 'proposed'];
        body = <String, dynamic>{'line_no': 2 + extras.length};
      case 'POST /v1/partner/bookings/bk-1/complete':
        bookingStatus = 'delivered';
        return http.Response('', 204);
      case 'GET /v1/partner/staff':
        body = <String, dynamic>{'staff': staff, 'can_add': <String>['manager', 'staff', 'professional']};
      case 'GET /v1/partner/service-items':
        body = <String, dynamic>{'items': <Object>[]};
      case 'POST /v1/partner/service-items':
        body = <String, dynamic>{'id': 'si-1'};
      case 'GET /v1/partner/claims':
        body = <String, dynamic>{
          'claims': <Map<String, dynamic>>[
            <String, dynamic>{'id': 'cl-1', 'order_id': 'bk-1', 'code': 'B7', 'status': 'open', 'note': 'Uneven cut at the back', 'photo_ids': <String>['ph1'], 'created_at': '2026-12-03T10:00:00Z', 'response_note': ''},
          ],
        };
      case 'POST /v1/partner/claims/cl-1/respond':
        return http.Response('', 204);
      case 'GET /v1/partner/bookings/bk-1/photo' || 'GET /v1/partner/scrap/pickups/sp-1/photos/ph1' || 'GET /v1/partner/scrap/pickups/sp-1/photos/m-1':
        return http.Response.bytes(<int>[0xFF, 0xD8, 0xFF, 0xD9], 200, headers: <String, String>{'content-type': 'image/jpeg'});
      case 'GET /v1/partner/scrap/pickups':
        body = <String, dynamic>{'pickups': <Map<String, dynamic>>[_pickup()]};
      case 'GET /v1/partner/scrap/pickups/sp-1':
        body = <String, dynamic>{'pickup': _pickup()};
      case 'POST /v1/partner/scrap/pickups/sp-1/accept':
        scrapStatus = 'accepted';
        body = <String, dynamic>{'pickup': _pickup()};
      case 'POST /v1/partner/scrap/pickups/sp-1/decline':
        scrapStatus = 'cancelled';
        body = <String, dynamic>{'pickup': _pickup()};
      case 'POST /v1/partner/scrap/pickups/sp-1/weigh':
        weighed = true;
        reweigh = false;
        body = <String, dynamic>{'pickup': _pickup()};
      case 'POST /v1/partner/scrap/pickups/sp-1/paid':
        body = <String, dynamic>{'pickup': _pickup()};
      case 'GET /v1/partner/scrap/rates':
        body = <String, dynamic>{
          'rates': <Map<String, dynamic>>[<String, dynamic>{'material': 'paper', 'name': 'Newspaper', 'unit': 'kg', 'rate_paise': 1200, 'is_active': true}],
        };
      case 'PUT /v1/partner/scrap/rates':
        return http.Response('', 204);
      case 'POST /v1/media':
        body = <String, dynamic>{'media': <String, dynamic>{'id': 'm-1'}};
      case 'POST /v1/partner/bookings/bk-1/start':
        bookingStatus = 'started';
        body = <String, dynamic>{'ok': true};
      default:
        return http.Response(jsonEncode(<String, dynamic>{'error': <String, String>{'code': 'not_found', 'message': 'Not found.'}}), 404);
    }
    return http.Response(jsonEncode(body), 200, headers: <String, String>{'content-type': 'application/json'});
  }
}

/// _services builds signed-in partner services over the fake server.
Future<HlServices> _services(_Server server, {PhotoTaker? camera}) async {
  final TokenStore tokens = TokenStore(app: 'partner', box: MemorySecretBox());
  await tokens.savePair(<String, dynamic>{'access_token': 'a', 'refresh_token': 'r', 'expires_in': 900});
  const HlConfig config = HlConfig(app: HlApp.partner, apiBase: 'http://test', appVersion: '1.0.0');
  // MockClient.streaming lets the fake answer multipart uploads as well as JSON calls.
  final HlApi api = HlApi(
    config: config,
    tokens: tokens,
    httpClient: MockClient.streaming((http.BaseRequest r, http.ByteStream body) async {
      final List<int> bytes = await body.toBytes();
      http.BaseRequest seen = r;
      if (r is http.Request) {
        seen = http.Request(r.method, r.url)
          ..headers.addAll(r.headers)
          ..bodyBytes = bytes;
      }
      final http.Response res = await server.handle(seen);
      return http.StreamedResponse(Stream<List<int>>.value(res.bodyBytes), res.statusCode, headers: res.headers);
    }),
  );
  return HlServices(config: config, tokens: tokens, api: api, cache: MemoryCache(), tier: DeviceTier.mid, camera: camera, liveUpdates: false);
}

/// _pumpApp starts the app at [start] on a phone-sized screen. [links] records payment links opened.
Future<void> _pumpApp(WidgetTester tester, HlServices services, String start, {_FakePrinter? printer, List<String>? links}) async {
  tester.view.physicalSize = const Size(1170, 2532);
  tester.view.devicePixelRatio = 3;
  addTearDown(tester.view.reset);
  await tester.pumpWidget(ProviderScope(
    overrides: [
      servicesProvider.overrideWithValue(services),
      printSenderProvider.overrideWithValue(printer ?? _FakePrinter()),
      shopLocatorProvider.overrideWithValue(_FakeLocator()),
      linkOpenerProvider.overrideWithValue((String link) async {
        links?.add(link);
        return true;
      }),
    ],
    child: PartnerApp(services: services, start: start),
  ));
  await tester.pump();
  await tester.pump(const Duration(seconds: 1));
}

/// _FakePrinter records what would have gone to the print dialog.
class _FakePrinter implements PrintSender {
  /// sent are the file names sent, with their byte counts.
  final List<String> sent = <String>[];

  @override
  Future<void> send(List<int> bytes, {required String name, required String contentType}) async => sent.add('$name:${bytes.length}:$contentType');
}

/// _settle lets a sheet or page open or close and its request answer.
Future<void> _settle(WidgetTester tester) async {
  for (int i = 0; i < 6; i++) {
    await tester.pump(const Duration(milliseconds: 250));
  }
}

/// _FakeLocator puts the shop at a fixed point instead of asking the GPS.
class _FakeLocator implements ShopLocator {
  @override
  Future<(double, double)?> locate() async => (19.07, 72.87);
}

/// _slide drags the knob of the SlideToConfirm labelled [label] all the way to the end.
Future<void> _slide(WidgetTester tester, String label) async {
  final Finder slider = find.ancestor(of: find.text(label), matching: find.byType(SlideToConfirm));
  expect(slider, findsOneWidget, reason: 'no slider "$label"');
  final Finder knob = find.descendant(of: slider, matching: find.byIcon(Icons.keyboard_double_arrow_right_rounded));
  await tester.drag(knob, const Offset(600, 0));
  await tester.pump();
  await tester.pump(const Duration(seconds: 1));
}

/// _saw tells whether the app sent "METHOD path".
bool _saw(_Server s, String method, String path) => s.requests.any((http.BaseRequest r) => r.method == method && r.url.path == path);

void main() {
  test('every page has a back target, and every back target is a tab', () {
    final String source = File('lib/router.dart').readAsStringSync();
    final Iterable<String> pages = RegExp(r"_page\('[^']+', '([a-z_]+)'").allMatches(source).map((RegExpMatch m) => m.group(1)!);
    const Set<String> tabs = <String>{'today', 'orders', 'stock', 'more'};
    for (final String name in pages) {
      expect(routeParents.containsKey(name), isTrue, reason: '$name has no back target');
      expect(tabs.contains(routeParents[name]), isTrue, reason: '$name goes back to a page that is not a tab');
    }
    expect(pages.length, 19);
  });

  test('no setState callback returns a Future (reloads assign inside a block)', () {
    // A Future field set with `setState(() => _f = load())` makes the callback return the Future,
    // which Flutter rejects at run time; the block form `setState(() { _f = load(); })` is required.
    final RegExp futureField = RegExp(r'Future<[^;=]*?>\??\s+(_\w+)\s*[=;]');
    for (final FileSystemEntity f in Directory('lib').listSync(recursive: true)) {
      if (f is File && f.path.endsWith('.dart')) {
        final String source = f.readAsStringSync();
        for (final RegExpMatch m in futureField.allMatches(source)) {
          expect(source.contains('setState(() => ${m.group(1)} ='), isFalse, reason: '${f.path}: ${m.group(1)} is set in an arrow setState');
        }
      }
    }
  });

  test('screens use theme colours only (no colour literals)', () {
    final RegExp literal = RegExp(r'Color\(0x|Colors\.[a-z]|Color\.from(ARGB|RGBO)');
    for (final FileSystemEntity f in Directory('lib').listSync(recursive: true)) {
      if (f is File && f.path.endsWith('.dart')) {
        final List<String> lines = f.readAsLinesSync();
        for (int i = 0; i < lines.length; i++) {
          expect(literal.hasMatch(lines[i]), isFalse, reason: '${f.path}:${i + 1} has a colour literal');
        }
      }
    }
  });

  test('no rental wording anywhere in the partner app', () {
    final RegExp rent = RegExp(r'\b(rent|rental|lease|deposit held)\b', caseSensitive: false);
    for (final FileSystemEntity f in Directory('lib').listSync(recursive: true)) {
      if (f is File && f.path.endsWith('.dart')) {
        for (final String line in f.readAsLinesSync()) {
          if (!line.trimLeft().startsWith('//')) {
            expect(rent.hasMatch(line), isFalse, reason: '${f.path}: $line');
          }
        }
      }
    }
  });

  testWidgets('Today shows the live numbers from the server', (WidgetTester tester) async {
    final _Server server = _Server();
    await _pumpApp(tester, await _services(server), '/today');
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('Sai Kirana'), findsWidgets);
    expect(find.text('Open for orders'), findsOneWidget);
    expect(find.text('Slide to close the shop'), findsOneWidget, reason: 'closing the shop is a slide, never a tap');
    // Counter sales are the server's per-method totals added up (₹150 + ₹50).
    expect(find.text('₹200'), findsOneWidget);
    await tester.scrollUntilVisible(find.text('#A1'), 300, scrollable: find.byType(Scrollable).first);
    expect(find.text('#A1'), findsOneWidget, reason: 'the new order waits on Today');
  });

  testWidgets('order: confirm UPI by slide, accept, pack, ready, then the pickup code shows', (WidgetTester tester) async {
    final _Server server = _Server();
    await _pumpApp(tester, await _services(server), '/order/ord-1');
    await tester.pump(const Duration(seconds: 1));

    // The store sees the claimed UTR and must check its own bank app; nothing is confirmed by a tap.
    expect(find.textContaining('UTR 123456789012'), findsOneWidget);
    expect(_saw(server, 'POST', '/v1/partner/payments/pay-1/received'), isFalse);
    await _slide(tester, 'Money is in my bank');
    expect(_saw(server, 'POST', '/v1/partner/payments/pay-1/received'), isTrue);
    expect(find.textContaining('UTR 123456789012'), findsNothing);

    await tester.tap(find.text('Accept order'));
    await tester.pump();
    await tester.pump(const Duration(seconds: 1));
    expect(_saw(server, 'POST', '/v1/partner/orders/ord-1/accept'), isTrue);

    await tester.tap(find.text('Start packing'));
    await tester.pump();
    await tester.pump(const Duration(seconds: 1));
    expect(_saw(server, 'POST', '/v1/partner/orders/ord-1/packing'), isTrue);

    // No pickup code before the order is ready.
    expect(find.text('4821'), findsNothing);
    await _slide(tester, 'Slide when packed');
    expect(_saw(server, 'POST', '/v1/partner/orders/ord-1/ready'), isTrue);
    expect(find.text('Pickup code'), findsOneWidget);
    expect(find.text('4821'), findsOneWidget);
    await tester.pump(const Duration(seconds: 4));
  });

  testWidgets('a booked job starts only with the customer code and a camera photo', (WidgetTester tester) async {
    final _Server server = _Server();
    final _FakeCamera camera = _FakeCamera();
    await _pumpApp(tester, await _services(server, camera: camera), '/bookings/bk-1');
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('#B7'), findsOneWidget);
    await tester.scrollUntilVisible(find.text('Start (code + photo)'), 200, scrollable: find.byType(Scrollable).first);

    await tester.tap(find.text('Start (code + photo)'));
    await tester.pump();
    await tester.pump(const Duration(seconds: 1));
    await tester.enterText(find.byType(TextField), '5309');
    await tester.tap(find.text('Continue'));
    await tester.pump();
    await tester.pump(const Duration(seconds: 1));

    expect(camera.taken, 1, reason: 'the proof photo comes from the camera');
    expect(_saw(server, 'POST', '/v1/media'), isTrue, reason: 'the photo is uploaded first');
    final Map<String, dynamic>? start = server.bodies['POST /v1/partner/bookings/bk-1/start'];
    expect(start, isNotNull);
    expect(start!['code'], '5309');
    expect(start['photo_ids'], <String>['m-1']);
    await tester.pump(const Duration(seconds: 4));
  });

  testWidgets('Pro: today\'s jobs show as pass cards with the job and the service', (WidgetTester tester) async {
    final _Server server = _Server();
    await _pumpApp(tester, await _services(server), '/bookings');
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('#B7'), findsOneWidget);
    expect(find.text('Haircut at home + 1 more'), findsOneWidget);
    expect(find.text('Grooming'), findsOneWidget);
    expect(find.byKey(const ValueKey<String>('to-menu')), findsOneWidget, reason: 'the owner reaches the job menu');
    await tester.tap(find.text('#B7'));
    await _settle(tester);
    expect(find.text('Ring the bell twice'), findsOneWidget, reason: 'the customer\'s note is on the job');
    expect(find.text('Flat 4, Lane 3, Kothrud, Pune'), findsWidgets);
    await tester.pump(const Duration(seconds: 4));
  });

  testWidgets('Pro: a new booking is confirmed or turned down with equal weight; turning down needs a reason', (WidgetTester tester) async {
    final _Server server = _Server()..bookingStatus = 'placed';
    await _pumpApp(tester, await _services(server), '/bookings/bk-1');
    await tester.pump(const Duration(seconds: 1));
    expect(find.textContaining('The full address shows once you confirm'), findsOneWidget);
    expect(find.textContaining('Flat 4'), findsNothing, reason: 'no full address before confirming');
    await tester.scrollUntilVisible(find.byKey(const ValueKey<String>('job-decline')), 200, scrollable: find.byType(Scrollable).first);
    await tester.ensureVisible(find.byKey(const ValueKey<String>('job-decline')));
    await tester.pump();
    final Widget accept = tester.widget(find.byKey(const ValueKey<String>('job-accept')));
    final Widget decline = tester.widget(find.byKey(const ValueKey<String>('job-decline')));
    expect(accept.runtimeType, decline.runtimeType);
    expect(tester.getSize(find.byKey(const ValueKey<String>('job-accept'))), tester.getSize(find.byKey(const ValueKey<String>('job-decline'))));

    await tester.tap(find.byKey(const ValueKey<String>('job-decline')));
    await _settle(tester);
    PrimaryPill confirm() => tester.widget<PrimaryPill>(find.byKey(const ValueKey<String>('reason-confirm')));
    expect(confirm().onPressed, isNull, reason: 'no reason is chosen for the business');
    await tester.tap(find.text('Too far from us'));
    await tester.pump();
    expect(confirm().onPressed, isNotNull);
    await tester.tap(find.byKey(const ValueKey<String>('reason-confirm')));
    await _settle(tester);
    expect(server.bodies['POST /v1/partner/bookings/bk-1/decline'], <String, dynamic>{'reason': 'Too far from us'});
    await tester.pump(const Duration(seconds: 4));
  });

  testWidgets('Pro: the owner confirms with "Anyone free" unless they pick someone; the customer\'s choice is marked', (WidgetTester tester) async {
    final _Server server = _Server()..bookingStatus = 'placed';
    await _pumpApp(tester, await _services(server), '/bookings/bk-1');
    await tester.pump(const Duration(seconds: 1));
    await tester.scrollUntilVisible(find.byKey(const ValueKey<String>('job-accept')), 200, scrollable: find.byType(Scrollable).first);
    await tester.tap(find.byKey(const ValueKey<String>('job-accept')));
    await _settle(tester);
    expect(find.text('Ravi (customer’s choice)'), findsOneWidget);
    await tester.tap(find.byKey(const ValueKey<String>('pro-any')));
    await tester.pump();
    await tester.tap(find.byKey(const ValueKey<String>('pro-confirm')));
    await _settle(tester);
    expect(_saw(server, 'POST', '/v1/partner/bookings/bk-1/accept'), isTrue);
    expect(server.bodies['POST /v1/partner/bookings/bk-1/accept']?['professional_id'], isNull, reason: 'nobody is chosen for the owner');
    await tester.pump(const Duration(seconds: 4));
  });

  testWidgets('Pro: an extra goes to the customer, and the job cannot finish until they answer', (WidgetTester tester) async {
    final _Server server = _Server()..bookingStatus = 'started';
    await _pumpApp(tester, await _services(server), '/bookings/bk-1');
    await tester.pump(const Duration(seconds: 1));
    await tester.scrollUntilVisible(find.byKey(const ValueKey<String>('job-extra')), 200, scrollable: find.byType(Scrollable).first);
    await tester.tap(find.byKey(const ValueKey<String>('job-extra')));
    await _settle(tester);
    PrimaryPill send() => tester.widget<PrimaryPill>(find.byKey(const ValueKey<String>('extra-send')));
    expect(send().onPressed, isNull, reason: 'nothing is filled in for the professional');
    await tester.enterText(find.byKey(const ValueKey<String>('extra-name')).last, 'Hair spa');
    await tester.enterText(find.byKey(const ValueKey<String>('extra-price')).last, '150');
    await tester.pump();
    await tester.tap(find.byKey(const ValueKey<String>('extra-send')));
    await _settle(tester);
    expect(server.bodies['POST /v1/partner/bookings/bk-1/extras'], <String, dynamic>{'name': 'Hair spa', 'price_paise': 15000, 'qty': 1});
    await tester.scrollUntilVisible(find.byKey(const ValueKey<String>('job-finish')), 200, scrollable: find.byType(Scrollable).first);
    expect(find.text('Extra · waiting for the customer'), findsOneWidget);
    expect(tester.widget<PrimaryPill>(find.byKey(const ValueKey<String>('job-finish'))).onPressed, isNull);
    await tester.pump(const Duration(seconds: 4));
  });

  testWidgets('Pro: finishing needs the customer\'s payment confirmed by a slide, then an after photo', (WidgetTester tester) async {
    final _Server server = _Server()
      ..bookingStatus = 'started'
      ..extras = <String>['rejected'];
    final _FakeCamera camera = _FakeCamera();
    await _pumpApp(tester, await _services(server, camera: camera), '/bookings/bk-1');
    await tester.pump(const Duration(seconds: 1));
    await tester.scrollUntilVisible(find.byKey(const ValueKey<String>('job-finish')), 200, scrollable: find.byType(Scrollable).first);
    expect(find.text('Extra · declined by the customer'), findsOneWidget);
    await tester.tap(find.byKey(const ValueKey<String>('job-finish')));
    await _settle(tester);
    expect(find.textContaining('Collect ₹499 from the customer'), findsOneWidget);
    expect(_saw(server, 'POST', '/v1/partner/bookings/bk-1/complete'), isFalse);
    await _slide(tester, 'Paid by customer — finish');
    await _settle(tester);
    expect(camera.taken, 1);
    expect(server.bodies['POST /v1/partner/bookings/bk-1/complete'], <String, dynamic>{'photo_ids': <String>['m-1'], 'payment_received': true});
    await tester.pump(const Duration(seconds: 4));
  });

  testWidgets('Pro: a new job on the menu has no place chosen for the owner', (WidgetTester tester) async {
    final _Server server = _Server();
    server.services[1]['categories'] = <Map<String, dynamic>>[
      <String, dynamic>{'id': 21, 'key': 'salon', 'name_en': 'Salon & Grooming', 'name_hi': 'सैलून', 'name_mr': 'सलून'},
    ];
    await _pumpApp(tester, await _services(server), '/service-menu');
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('No jobs on your menu yet.'), findsOneWidget);
    await tester.tap(find.byKey(const ValueKey<String>('menu-add')));
    await _settle(tester);
    PrimaryPill save() => tester.widget<PrimaryPill>(find.byKey(const ValueKey<String>('item-save')));
    await tester.tap(find.text('Salon & Grooming'));
    await tester.enterText(find.byKey(const ValueKey<String>('item-name')).last, 'Haircut at home');
    await tester.enterText(find.byKey(const ValueKey<String>('item-price')).last, '300');
    await tester.enterText(find.byKey(const ValueKey<String>('item-minutes')).last, '45');
    await tester.pump();
    expect(save().onPressed, isNull, reason: 'where the job is done is the owner\'s choice');
    await tester.tap(find.byType(Switch).first);
    await tester.pump();
    await tester.ensureVisible(find.byKey(const ValueKey<String>('item-save')));
    await tester.tap(find.byKey(const ValueKey<String>('item-save')));
    await _settle(tester);
    final Map<String, dynamic>? body = server.bodies['POST /v1/partner/service-items'];
    expect(body, isNotNull);
    expect(body!['category_id'], 21);
    expect(body['price_paise'], 30000);
    expect(body['duration_minutes'], 45);
    expect(body['at_home'], isTrue);
    expect(body['at_store'], isFalse);
    await tester.pump(const Duration(seconds: 4));
  });

  testWidgets('Pro: a guarantee claim shows the customer\'s note and is turned down only with a reason', (WidgetTester tester) async {
    final _Server server = _Server();
    await _pumpApp(tester, await _services(server), '/claims');
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('Uneven cut at the back'), findsOneWidget);
    expect(find.text('Offer a revisit'), findsOneWidget);
    await tester.tap(find.text('Turn down'));
    await _settle(tester);
    await tester.enterText(find.byKey(const ValueKey<String>('reason')).last, 'Customer cut it again at home');
    await tester.pump();
    await tester.tap(find.byKey(const ValueKey<String>('reason-confirm')));
    await _settle(tester);
    expect(server.bodies['POST /v1/partner/claims/cl-1/respond'], <String, dynamic>{'action': 'reject', 'note': 'Customer cut it again at home'});
    await tester.pump(const Duration(seconds: 4));
  });

  testWidgets('scrap: every kg weighing needs a scale photo, sent with the grams', (WidgetTester tester) async {
    final _Server server = _Server();
    final _FakeCamera camera = _FakeCamera();
    await _pumpApp(tester, await _services(server, camera: camera), '/scrap/sp-1');
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('Newspaper'), findsWidgets, reason: 'the customer\'s materials are named from the rate card');
    expect(find.text('Rough weight: 10 to 25 kg'), findsOneWidget);
    await tester.scrollUntilVisible(find.byKey(const ValueKey<String>('weight-paper')), 200, scrollable: find.byType(Scrollable).first);
    await tester.enterText(find.byKey(const ValueKey<String>('weight-paper')), '10');
    await tester.scrollUntilVisible(find.byKey(const ValueKey<String>('scrap-send-weights')), 200, scrollable: find.byType(Scrollable).first);
    await tester.tap(find.byKey(const ValueKey<String>('scrap-send-weights')));
    await _settle(tester);
    expect(_saw(server, 'POST', '/v1/partner/scrap/pickups/sp-1/weigh'), isFalse, reason: 'no scale photo, nothing sent');
    expect(find.text('Take a photo of the scale for Newspaper.'), findsOneWidget);
    await tester.pump(const Duration(seconds: 4));
    await tester.scrollUntilVisible(find.byKey(const ValueKey<String>('scale-paper')), -200, scrollable: find.byType(Scrollable).first);
    await tester.tap(find.byKey(const ValueKey<String>('scale-paper')));
    await _settle(tester);
    expect(camera.taken, 1);
    await tester.scrollUntilVisible(find.byKey(const ValueKey<String>('scrap-send-weights')), 200, scrollable: find.byType(Scrollable).first);
    await tester.tap(find.byKey(const ValueKey<String>('scrap-send-weights')));
    await _settle(tester);
    expect(server.bodies['POST /v1/partner/scrap/pickups/sp-1/weigh'], <String, dynamic>{
      'lines': <Map<String, dynamic>>[<String, dynamic>{'material': 'paper', 'quantity': 10000, 'scale_photo_id': 'm-1'}],
    });
    await tester.pump(const Duration(seconds: 4));
  });

  testWidgets('scrap: a re-weigh request shows on the pickup and the weighing opens again', (WidgetTester tester) async {
    final _Server server = _Server()..reweigh = true;
    await _pumpApp(tester, await _services(server), '/scrap/sp-1');
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('Weigh again'), findsWidgets);
    expect(find.byKey(const ValueKey<String>('reweigh-banner')), findsOneWidget);
    await tester.scrollUntilVisible(find.byKey(const ValueKey<String>('scrap-send-weights')), 200, scrollable: find.byType(Scrollable).first);
    expect(find.byKey(const ValueKey<String>('scrap-send-weights')), findsOneWidget);
    await tester.pump(const Duration(seconds: 4));
  });

  testWidgets('scrap: paying the customer is a slide after they approve, with their UPI ID shown', (WidgetTester tester) async {
    final _Server server = _Server()
      ..weighed = true
      ..approved = true;
    await _pumpApp(tester, await _services(server), '/scrap/sp-1');
    await tester.pump(const Duration(seconds: 1));
    await tester.scrollUntilVisible(find.text('I have paid the customer'), 200, scrollable: find.byType(Scrollable).first);
    expect(find.text('Pay to UPI ID: asha@okaxis'), findsOneWidget);
    expect(find.text('Pay the customer ₹120'), findsOneWidget);
    await tester.enterText(find.byKey(const ValueKey<String>('scrap-ref')), '123456789012');
    await _slide(tester, 'I have paid the customer');
    await _settle(tester);
    expect(server.bodies['POST /v1/partner/scrap/pickups/sp-1/paid'], <String, dynamic>{'reference': '123456789012'});
    await tester.pump(const Duration(seconds: 4));
  });

  testWidgets('scrap: accept and turn down are equal choices; turning down sends the reason', (WidgetTester tester) async {
    final _Server server = _Server()..scrapStatus = 'placed';
    await _pumpApp(tester, await _services(server), '/scrap/sp-1');
    await tester.pump(const Duration(seconds: 1));
    await tester.scrollUntilVisible(find.byKey(const ValueKey<String>('scrap-accept')), 200, scrollable: find.byType(Scrollable).first);
    expect(tester.getSize(find.byKey(const ValueKey<String>('scrap-accept'))), tester.getSize(find.byKey(const ValueKey<String>('scrap-decline'))));
    await tester.tap(find.byKey(const ValueKey<String>('scrap-decline')));
    await _settle(tester);
    await tester.tap(find.text('We do not buy these materials'));
    await tester.pump();
    await tester.tap(find.byKey(const ValueKey<String>('reason-confirm')));
    await _settle(tester);
    expect(server.bodies['POST /v1/partner/scrap/pickups/sp-1/decline'], <String, dynamic>{'reason': 'We do not buy these materials'});
    await tester.pump(const Duration(seconds: 4));
  });

  testWidgets('scrap: a new material on the rate card gets its key from the name', (WidgetTester tester) async {
    final _Server server = _Server();
    await _pumpApp(tester, await _services(server), '/scrap/rates');
    await tester.pump(const Duration(seconds: 1));
    await tester.scrollUntilVisible(find.byKey(const ValueKey<String>('rates-add')), 200, scrollable: find.byType(Scrollable).first);
    await tester.tap(find.byKey(const ValueKey<String>('rates-add')));
    await tester.pump();
    final Finder fields = find.byType(TextField);
    await tester.enterText(fields.at(2), 'Old fridge');
    await tester.enterText(fields.at(3), '500');
    await tester.pump();
    await tester.tap(find.text('By piece').last);
    await tester.pump();
    await tester.tap(find.byKey(const ValueKey<String>('rates-save')));
    await _settle(tester);
    final List<dynamic> rates = server.bodies['PUT /v1/partner/scrap/rates']!['rates'] as List<dynamic>;
    expect(rates, hasLength(2));
    expect(rates.last, <String, dynamic>{'material': 'old_fridge', 'name': 'Old fridge', 'unit': 'piece', 'rate_paise': 50000, 'is_active': true});
    await tester.pump(const Duration(seconds: 4));
  });

  testWidgets('Today counts today\'s jobs and open scrap pickups when those services are on', (WidgetTester tester) async {
    final _Server server = _Server()..bookingStatus = 'placed';
    await _pumpApp(tester, await _services(server), '/today');
    await tester.pump(const Duration(seconds: 1));
    await tester.scrollUntilVisible(find.byKey(const ValueKey<String>('tile-jobs')), 200, scrollable: find.byType(Scrollable).first);
    expect(find.text('Jobs today'), findsOneWidget);
    expect(find.text('1 new to confirm'), findsOneWidget);
    expect(find.byKey(const ValueKey<String>('tile-scrap')), findsOneWidget);
    await tester.pump(const Duration(seconds: 4));
  });

  testWidgets('a print order shows its files, pages, copies and note, and Print sends the file', (WidgetTester tester) async {
    final _Server server = _Server();
    final _FakePrinter printer = _FakePrinter();
    await _pumpApp(tester, await _services(server), '/order/ord-1', printer: printer);
    await tester.pump(const Duration(seconds: 1));
    await tester.scrollUntilVisible(find.text('notes.pdf'), 200, scrollable: find.byType(Scrollable).first);
    expect(find.textContaining('3 pages × 2 copies · both sides'), findsOneWidget);
    expect(find.text('Note: Staple please'), findsOneWidget);
    expect(find.textContaining('Pages 1-2 only'), findsOneWidget);
    await tester.tap(find.text('Print'));
    await tester.pump();
    await tester.pump(const Duration(seconds: 1));
    expect(printer.sent, <String>['notes.pdf:4:application/pdf']);
    await tester.pump(const Duration(seconds: 4));
  });

  testWidgets('joining lists only the services on offer, and nothing is chosen for the owner', (WidgetTester tester) async {
    // The switchboard has grooming off: the server leaves it out, so the app has nothing to show.
    final _Server server = _Server()..services = <Map<String, dynamic>>[_Server().services.first];
    await _pumpApp(tester, await _services(server), '/join');
    await tester.pump(const Duration(seconds: 1));
    expect(find.byKey(const ValueKey<String>('type-essentials')), findsOneWidget);
    expect(find.byKey(const ValueKey<String>('type-grooming')), findsNothing);
    expect(find.text('Grooming'), findsNothing);
    // No business type and no legal form is chosen in advance: Register stays off until the owner picks.
    PrimaryPill register() => tester.widget<PrimaryPill>(find.ancestor(of: find.text('Register my business'), matching: find.byType(PrimaryPill)));
    expect(register().onPressed, isNull);
    await tester.tap(find.byKey(const ValueKey<String>('type-essentials')));
    await tester.enterText(find.widgetWithText(TextField, 'Business name customers see'), 'Sai Traders');
    await tester.pump();
    expect(register().onPressed, isNull, reason: 'the legal form is the owner\'s choice');
    await tester.scrollUntilVisible(find.text('Partnership firm'), 200, scrollable: find.byType(Scrollable).first);
    await tester.tap(find.text('Partnership firm'));
    await tester.pump();
    await tester.tap(find.text('Register my business'));
    await tester.pump();
    await tester.pump(const Duration(seconds: 1));
    final Map<String, dynamic>? body = server.bodies['POST /v1/partner/register'];
    expect(body, isNotNull);
    expect(body!['business_type'], 'essentials');
    expect(body['entity_type'], 'firm');
    await tester.pump(const Duration(seconds: 4));
  });

  testWidgets('a switched-off service leaves no tile, no page and asks the server for nothing', (WidgetTester tester) async {
    // Grooming (booking) and scrap are off: /v1/partner/services lists only essentials.
    final _Server server = _Server()..services = <Map<String, dynamic>>[_Server().services.first];
    final HlServices services = await _services(server);
    await _pumpApp(tester, services, '/more');
    await tester.pump(const Duration(seconds: 1));
    expect(find.byKey(const ValueKey<String>('more-money')), findsOneWidget, reason: 'the hub itself is there');
    expect(find.byKey(const ValueKey<String>('more-bookings')), findsNothing);
    expect(find.byKey(const ValueKey<String>('more-scrap')), findsNothing);
    expect(find.text('Bookings'), findsNothing);
    expect(find.text('Scrap pickups'), findsNothing);
    expect(find.textContaining('Grooming'), findsNothing);

    // Today's shortcuts leave them out too.
    final GoRouter router = tester.widget<MaterialApp>(find.byType(MaterialApp)).routerConfig! as GoRouter;
    router.go('/today');
    await tester.pump();
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('Bookings'), findsNothing);
    expect(find.text('Scrap pickups'), findsNothing);
    expect(find.byKey(const ValueKey<String>('tile-jobs')), findsNothing);
    expect(find.byKey(const ValueKey<String>('tile-scrap')), findsNothing);

    // An old link opens the plain not-found view and nothing is asked of the server.
    for (final String link in <String>['/bookings', '/bookings/bk-1', '/service-menu', '/claims', '/scrap', '/scrap/sp-1', '/scrap/rates']) {
      router.go(link);
      await tester.pump();
      await tester.pump(const Duration(seconds: 1));
      expect(find.byKey(const ValueKey<String>('not-found')), findsOneWidget, reason: link);
    }
    expect(
        server.requests.where((http.BaseRequest r) => <String>['/bookings', '/scrap', '/service-items', '/claims'].any(r.url.path.contains)), isEmpty);
    await tester.pump(const Duration(seconds: 4));
  });

  testWidgets('accept and reject are equal choices', (WidgetTester tester) async {
    final _Server server = _Server()..paymentPending = false;
    await _pumpApp(tester, await _services(server), '/order/ord-1');
    await tester.pump(const Duration(seconds: 1));
    await tester.scrollUntilVisible(find.byKey(const ValueKey<String>('accept')), 200, scrollable: find.byType(Scrollable).first);
    final Widget accept = tester.widget(find.byKey(const ValueKey<String>('accept')));
    final Widget reject = tester.widget(find.byKey(const ValueKey<String>('reject')));
    expect(accept.runtimeType, reject.runtimeType, reason: 'neither choice is styled to push the store');
    expect(tester.getSize(find.byKey(const ValueKey<String>('accept'))), tester.getSize(find.byKey(const ValueKey<String>('reject'))));
    expect(find.text('Sold by Sai Traders'), findsOneWidget, reason: 'the seller is always shown');
    await tester.pump(const Duration(seconds: 4));
  });

  testWidgets('packing: weigh a loose item and offer a substitute the customer must agree to', (WidgetTester tester) async {
    final _Server server = _Server()
      ..paymentPending = false
      ..orderStatus = 'accepted';
    await _pumpApp(tester, await _services(server), '/order/ord-1');
    await tester.pump(const Duration(seconds: 1));

    await tester.scrollUntilVisible(find.byKey(const ValueKey<String>('weigh-2')), 200, scrollable: find.byType(Scrollable).first);
    expect(find.byKey(const ValueKey<String>('sub-2')), findsNothing, reason: 'the customer said do not replace');
    await tester.tap(find.byKey(const ValueKey<String>('weigh-2')));
    await _settle(tester);
    await tester.enterText(find.descendant(of: find.byKey(const ValueKey<String>('weigh-grams')), matching: find.byType(TextField)), '950');
    await tester.pump();
    await tester.tap(find.byKey(const ValueKey<String>('weigh-save')));
    await _settle(tester);
    expect(server.bodies['POST /v1/partner/orders/ord-1/lines/2/weight'], <String, dynamic>{'weighed_g': 950});

    await tester.scrollUntilVisible(find.byKey(const ValueKey<String>('sub-1')), 200, scrollable: find.byType(Scrollable).first);
    await tester.tap(find.byKey(const ValueKey<String>('sub-1')));
    await _settle(tester);
    // Nothing is picked for the store: Offer stays off until an item is chosen.
    expect(tester.widget<PrimaryPill>(find.byKey(const ValueKey<String>('sub-send'))).onPressed, isNull);
    await tester.tap(find.byKey(const ValueKey<String>('sub-pick-o2')));
    await tester.pump();
    await tester.tap(find.byKey(const ValueKey<String>('sub-send')));
    await _settle(tester);
    expect(server.bodies['POST /v1/partner/orders/ord-1/lines/1/substitute'], <String, dynamic>{'offer_id': 'o2', 'qty': 1});
    await tester.pump(const Duration(seconds: 4));
  });

  testWidgets('the pharmacist checks the prescription on a screen kept out of screenshots', (WidgetTester tester) async {
    final _Server server = _Server()
      ..paymentPending = false
      ..orderStatus = 'accepted'
      ..prescription = 'pending';
    await _pumpApp(tester, await _services(server), '/order/ord-1');
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('Pharmacist to check'), findsOneWidget);
    expect(_saw(server, 'GET', '/v1/partner/orders/ord-1/prescription'), isFalse, reason: 'the file is read only when opened');
    await tester.tap(find.byKey(const ValueKey<String>('rx-open')));
    await _settle(tester);
    expect(find.byType(SecureScreen), findsOneWidget);
    expect(_saw(server, 'GET', '/v1/partner/orders/ord-1/prescription'), isTrue);
    // Accept without a registration number is refused on the phone.
    await tester.tap(find.byKey(const ValueKey<String>('rx-approve')));
    await tester.pump();
    expect(server.bodies.containsKey('POST /v1/partner/orders/ord-1/prescription/decision'), isFalse);
    await tester.enterText(find.descendant(of: find.byKey(const ValueKey<String>('rx-reg')), matching: find.byType(TextField)), 'MH-PH-12345');
    await tester.tap(find.byKey(const ValueKey<String>('rx-approve')));
    await _settle(tester);
    final Map<String, dynamic>? body = server.bodies['POST /v1/partner/orders/ord-1/prescription/decision'];
    expect(body, isNotNull);
    expect(body!['approve'], isTrue);
    expect(body['pharmacist_reg'], 'MH-PH-12345');
    expect(find.descendant(of: find.byKey(const ValueKey<String>('prescription')), matching: find.text('Accepted')), findsOneWidget);
    await tester.pump(const Duration(seconds: 4));
  });

  testWidgets('tokens: nothing is chosen, the top-up opens the UPI app with HyperLocall\'s link', (WidgetTester tester) async {
    final _Server server = _Server();
    final List<String> links = <String>[];
    await _pumpApp(tester, await _services(server), '/money', links: links);
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('₹1,200'), findsOneWidget);
    expect(tester.widget<PrimaryPill>(find.byKey(const ValueKey<String>('top-up'))).onPressed, isNull, reason: 'no amount is chosen in advance');
    await tester.tap(find.text('₹1,000'));
    await tester.pump();
    await tester.tap(find.byKey(const ValueKey<String>('top-up')));
    await _settle(tester);
    expect(server.bodies['POST /v1/partner/credits/topup'], <String, dynamic>{'amount_paise': 100000});
    expect(links, <String>['upi://pay?pa=hyperlocall@bank&tr=HLT-9']);
    await tester.pump(const Duration(seconds: 4));
  });

  testWidgets('a refund by UPI needs the 12-digit UTR and a payment photo', (WidgetTester tester) async {
    final _Server server = _Server();
    final _FakeCamera camera = _FakeCamera();
    await _pumpApp(tester, await _services(server, camera: camera), '/money?lane=1');
    await tester.pump(const Duration(seconds: 1));
    expect(find.textContaining('asha@okaxis'), findsOneWidget, reason: 'the customer\'s refund UPI ID is shown to the store that owes it');
    expect(find.byKey(const ValueKey<String>('refund-due-rf1')), findsOneWidget);
    await tester.tap(find.text('Paid by UPI'));
    await _settle(tester);
    await tester.enterText(find.widgetWithText(TextField, 'UTR (12 digits)'), '4321');
    await tester.pump();
    PrimaryPill send() => tester.widget<PrimaryPill>(find.ancestor(of: find.text('Send'), matching: find.byType(PrimaryPill)));
    expect(send().onPressed, isNull, reason: 'a UTR is 12 digits');
    await tester.enterText(find.widgetWithText(TextField, 'UTR (12 digits)'), '987654321012');
    await tester.pump();
    expect(send().onPressed, isNull, reason: 'the payment photo comes first');
    await tester.tap(find.byKey(const ValueKey<String>('refund-proof')));
    await _settle(tester);
    expect(camera.taken, 1);
    await tester.tap(find.text('Send'));
    await _settle(tester);
    expect(server.bodies['POST /v1/partner/refunds/rf1/upi'], <String, dynamic>{'utr': '987654321012', 'proof_photo_id': 'm-1'});
    await tester.pump(const Duration(seconds: 4));
  });

  testWidgets('a returned item is checked against the customer\'s photos; a dispute needs a note', (WidgetTester tester) async {
    final _Server server = _Server();
    await _pumpApp(tester, await _services(server), '/returns');
    await tester.pump(const Duration(seconds: 1));
    expect(find.byKey(const ValueKey<String>('return-photo-ph1')), findsOneWidget);
    expect(_saw(server, 'GET', '/v1/partner/returns/r1/photo'), isTrue);
    await tester.tap(find.byKey(const ValueKey<String>('return-dispute-r1')));
    await _settle(tester);
    expect(tester.widget<PrimaryPill>(find.byKey(const ValueKey<String>('note-send'))).onPressed, isNull);
    await tester.enterText(find.descendant(of: find.byKey(const ValueKey<String>('note')), matching: find.byType(TextField)), 'Seal broken, half used');
    await tester.pump();
    await tester.tap(find.byKey(const ValueKey<String>('note-send')));
    await _settle(tester);
    expect(server.bodies['POST /v1/partner/returns/r1/inspect'], <String, dynamic>{'approve': false, 'note': 'Seal broken, half used'});
    await tester.pump(const Duration(seconds: 4));
  });

  testWidgets('a new product goes for checking with the shop\'s own camera photos', (WidgetTester tester) async {
    final _Server server = _Server();
    final _FakeCamera camera = _FakeCamera();
    await _pumpApp(tester, await _services(server, camera: camera), '/products/new');
    await tester.pump(const Duration(seconds: 1));
    PrimaryPill save() => tester.widget<PrimaryPill>(find.byKey(const ValueKey<String>('product-save')));
    expect(save().onPressed, isNull);
    await tester.tap(find.byKey(const ValueKey<String>('cat-11')));
    await tester.enterText(find.descendant(of: find.byKey(const ValueKey<String>('product-name')), matching: find.byType(TextField)), 'Poha thick');
    await tester.enterText(find.descendant(of: find.byKey(const ValueKey<String>('product-unit')), matching: find.byType(TextField)), '500 g');
    await tester.pump();
    await tester.scrollUntilVisible(find.byKey(const ValueKey<String>('product-photo')), 200, scrollable: find.byType(Scrollable).first);
    await tester.tap(find.byKey(const ValueKey<String>('product-photo')));
    await _settle(tester);
    await tester.scrollUntilVisible(find.byKey(const ValueKey<String>('new-mrp')), 200, scrollable: find.byType(Scrollable).first);
    await tester.enterText(find.descendant(of: find.byKey(const ValueKey<String>('new-price')), matching: find.byType(TextField)), '42');
    await tester.enterText(find.descendant(of: find.byKey(const ValueKey<String>('new-mrp')), matching: find.byType(TextField)), '45.50');
    await tester.pump();
    expect(save().onPressed, isNotNull);
    await tester.tap(find.byKey(const ValueKey<String>('product-save')));
    await _settle(tester);
    final Map<String, dynamic>? product = server.bodies['POST /v1/partner/products'];
    expect(product, isNotNull);
    expect(product!['image_ids'], <String>['m-1']);
    expect(product['category_id'], 11);
    expect(server.bodies['POST /v1/partner/offers'], <String, dynamic>{'product_id': 'p9', 'price_paise': 4200, 'mrp_paise': 4550, 'initial_stock': 0});
    await tester.pump(const Duration(seconds: 4));
  });

  test('every partner line has spoken Hindi and Marathi, and the table is whole', () {
    final RegExp call = RegExp(r"""(?<![\w.])tr\(\s*('(?:[^'\\]|\\.)*'|"(?:[^"\\]|\\.)*")""");
    final Set<String> used = <String>{};
    for (final FileSystemEntity f in Directory('lib').listSync(recursive: true)) {
      if (f is! File || !f.path.endsWith('.dart')) {
        continue;
      }
      final String code = f.readAsLinesSync().where((String l) => !l.trimLeft().startsWith('//')).join(' ');
      for (final Match m in call.allMatches(code)) {
        final String lit = m.group(1)!;
        used.add(lit.substring(1, lit.length - 1).replaceAll(r"\'", "'").replaceAll(r'\"', '"').replaceAll(r'\n', '\n').replaceAll(r'\$', r'$'));
      }
    }
    final Set<String> bundled = <String>{...partnerTexts.map((HlText t) => t.en), ...kitTexts.map((HlText t) => t.en)};
    expect(used.difference(bundled), isEmpty, reason: 'lines without Hindi/Marathi');
    final RegExp placeholder = RegExp(r'\{[a-z0-9_]+\}');
    List<String> holes(String s) => placeholder.allMatches(s).map((Match m) => m.group(0)!).toList()..sort();
    final Set<String> keys = kitTexts.map((HlText t) => t.key).toSet();
    final Set<String> lines = kitTexts.map((HlText t) => '${t.context}|${t.en}').toSet();
    for (final HlText t in partnerTexts) {
      expect(RegExp(r'^[a-z0-9_.]{2,80}$').hasMatch(t.key), isTrue, reason: t.key);
      expect(keys.add(t.key), isTrue, reason: 'duplicate key ${t.key}');
      expect(lines.add('${t.context}|${t.en}'), isTrue, reason: 'line in two tables: ${t.en}');
      for (final String s in <String>[t.hi, t.mr]) {
        expect(s.trim(), isNotEmpty, reason: t.key);
        expect(holes(s), holes(t.en), reason: '${t.key}: placeholders differ');
      }
    }
  });

  testWidgets('the app speaks Hindi when the owner picks it', (WidgetTester tester) async {
    final _Server server = _Server();
    final HlServices services = await _services(server);
    await services.strings.setLang(HlLang.hi);
    addTearDown(() => services.strings.setLang(HlLang.en));
    await _pumpApp(tester, services, '/today');
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('नए ऑर्डर'), findsOneWidget);
    expect(find.text('New orders'), findsNothing);
  });

  // Hindi and Marathi lines run longer than English, so each language is laid out too.
  for (final HlLang lang in HlLang.values) {
    for (final String route in <String>[
      '/today', '/orders', '/stock', '/more', '/order/ord-1', '/bookings', '/bookings/bk-1', '/service-menu', '/claims', '/scrap', '/scrap/sp-1', '/scrap/rates',
      '/join', '/money', '/money?lane=1', '/returns', '/products', '/products/new', '/promotions', '/store-settings', '/staff', '/licences', '/purchase-orders',
      '/stock-count',
    ]) {
      testWidgets('$route lays out at 1.3x text without overflow (${lang.code})', (WidgetTester tester) async {
        tester.platformDispatcher.textScaleFactorTestValue = 1.3;
        addTearDown(tester.platformDispatcher.clearTextScaleFactorTestValue);
        final _Server server = _Server();
        final HlServices services = await _services(server);
        await services.strings.setLang(lang);
        await _pumpApp(tester, services, route);
        await tester.pump(const Duration(seconds: 1));
        expect(tester.takeException(), isNull);
        await tester.pump(const Duration(seconds: 4));
      });
    }
  }
}
