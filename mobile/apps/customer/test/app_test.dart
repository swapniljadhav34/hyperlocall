// Customer app tests: the route contract, the no-colour-literals rule, the no-rentals rule, and the
// main flows against a fake server (Home → product → ADD → basket tab → checkout with the server's
// bill → order placed with an Idempotency-Key, a client order id and the total that was shown).

import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_customer/l10n/customer_texts.dart';
import 'package:hl_customer/main.dart';
import 'package:hl_customer/router.dart';
import 'package:hl_customer/screens/printing.dart';
import 'package:hl_customer/ui/files.dart';
import 'package:hl_customer/ui/photos.dart';
import 'package:hl_customer/state.dart';
import 'package:hl_kit/hl_kit.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';

/// _place is the test's delivery place (a saved address, so checkout can run).
const Place _place = Place(lat: 18.52, lng: 73.85, label: 'Home', detail: 'Kothrud, Pune', addressId: 'addr-1');

/// _FixedPlace starts with the test place instead of reading the phone.
class _FixedPlace extends PlaceController {
  @override
  Place? build() => _place;
}

/// _experience is the fake start call: two shop tabs, one booking tab, and a rental tab that the
/// app must never show.
Map<String, dynamic> _experience([List<Map<String, dynamic>> extra = const <Map<String, dynamic>>[], Set<String> off = const <String>{}]) =>
    <String, dynamic>{
      'served': true,
      'city_id': 1,
      'theme': <String, dynamic>{},
      'tabs': <Map<String, dynamic>>[
        <String, dynamic>{'key': 'essentials', 'title': <String, String>{'en': 'Essentials', 'hi': 'रोज़ का सामान'}, 'sold_as': 'goods', 'categories': <Object>[]},
        <String, dynamic>{'key': 'grooming', 'title': <String, String>{'en': 'Grooming'}, 'sold_as': 'service', 'categories': <Object>[]},
        <String, dynamic>{'key': 'events_rental', 'title': <String, String>{'en': 'Event rentals'}, 'sold_as': 'rental', 'categories': <Object>[]},
        ...extra,
      ].where((Map<String, dynamic> t) => !off.contains(t['key'])).toList(),
      'home_banners': <Object>[],
    };

/// _product is the fake product page answer.
Map<String, dynamic> _product() => <String, dynamic>{
      'product': <String, dynamic>{'id': 'p1', 'name': 'Atta 5 kg', 'brand': 'Mill Fresh', 'unit_label': '5 kg', 'image_ids': <Object>[]},
      'specs': <Object>[],
      'variants': <Object>[],
      'category': <String, dynamic>{'id': 3, 'key': 'staples', 'layout': 'aisle', 'return_window_hours': 0},
      'offers': <Map<String, dynamic>>[
        <String, dynamic>{
          'offer_id': 'o1',
          'store_id': 's1',
          'store_name': 'Sai Kirana',
          'seller_name': 'Sai Traders',
          'price_paise': 24000,
          'mrp_paise': 26000,
          'max_per_order': 3,
          'in_stock': true,
          'distance_m': 600,
        },
      ],
    };

/// _printProduct is the fake product page of a print shop's "Print A4" offer (₹2 a page).
Map<String, dynamic> _printProduct() => <String, dynamic>{
      'product': <String, dynamic>{'id': 'p2', 'name': 'Print A4 black & white', 'brand': 'Shop', 'unit_label': 'A4 page', 'image_ids': <Object>[]},
      'specs': <Object>[],
      'variants': <Object>[],
      'category': <String, dynamic>{'id': 9, 'key': 'print_documents', 'service_key': 'printing', 'layout': 'aisle', 'return_window_hours': 0},
      'offers': <Map<String, dynamic>>[
        <String, dynamic>{
          'offer_id': 'o2',
          'store_id': 's2',
          'store_name': 'Copy Corner',
          'seller_name': 'Copy Corner LLP',
          'price_paise': 200,
          'mrp_paise': 200,
          'max_per_order': 5,
          'in_stock': true,
          'distance_m': 400,
        },
      ],
    };

/// _OnePdf is a fake file chooser that always gives one PDF.
class _OnePdf implements PrintFilePicker {
  @override
  Future<List<PickedPrintFile>> pick() async => const <PickedPrintFile>[PickedPrintFile(bytes: <int>[37, 80, 68, 70], name: 'notes.pdf')];
}

/// _SavedFiles is a fake "Save as" that records what was saved.
class _SavedFiles implements FileSaver {
  /// saved are the names and sizes saved.
  final List<(String, String, int)> saved = <(String, String, int)>[];

  @override
  Future<bool> save({required String name, required String mimeType, required List<int> bytes}) async {
    saved.add((name, mimeType, bytes.length));
    return true;
  }
}

/// _refunds is the fake refunds list: one sent by UPI with proof, one owed (cash code), one offer.
List<Map<String, dynamic>> _refunds() => <Map<String, dynamic>>[
      <String, dynamic>{
        'id': 'r1', 'order_id': 'ord-1', 'order_code': 'A1', 'store_name': 'Sai Kirana', 'amount_paise': 25000, 'reason': 'return', 'status': 'upi_sent',
        'utr': '512345670001', 'has_proof': true, 'upi_sent_at': '2026-12-03T10:00:00Z', 'auto_confirm_at': '2026-12-05T10:00:00Z', 'note': '',
      },
      <String, dynamic>{
        'id': 'r2', 'order_id': 'ord-2', 'order_code': 'B2', 'store_name': 'Sai Kirana', 'amount_paise': 9900, 'reason': 'removed', 'status': 'owed',
        'cash_code': '482913', 'due_by': '2026-12-05T10:00:00Z', 'note': '',
      },
      <String, dynamic>{
        'id': 'r3', 'order_id': 'ord-3', 'order_code': 'C3', 'store_name': 'Trend Wear', 'amount_paise': 129900, 'reason': 'return', 'status': 'offered',
        'offer': 'voucher', 'due_by': '2026-12-05T10:00:00Z', 'note': '',
      },
    ];

/// _quote is the fake server bill: the total is the server's own figure.
Map<String, dynamic> _quote() => <String, dynamic>{
      'bill': <String, dynamic>{
        'lines': <Object>[],
        'fees': <Object>[],
        'taxes': <Object>[],
        'item_total_paise': 24000,
        'total_paise': 26543,
      },
      'tiers': <Map<String, dynamic>>[
        <String, dynamic>{'tier': 'instant', 'label': 'Now', 'eta_minutes': 25, 'delivery_fee_paise': 2543},
      ],
      'payment_methods': <String>['upi_store', 'cash', 'razorpay'],
      'store_name': 'Sai Kirana',
      'seller_name': 'Sai Traders',
      'policy': <String>['Cancel free until the store accepts.'],
      'coins_available_paise': 0,
    };

/// _Server is a fake HyperLocall server that records what the app sent.
class _Server {
  /// requests are every request the app made.
  final List<http.Request> requests = <http.Request>[];

  /// orderStatus is the status of order ord-1 (tracking tests change it).
  String orderStatus = 'placed';

  /// paymentMethod is order ord-1's payment method.
  String paymentMethod = 'cash';

  /// wishlist is what the server lists as saved (a switched-off service's products are never in it).
  List<Map<String, dynamic>> wishlist = <Map<String, dynamic>>[];

  /// extraTabs are more services the start call lists (vertical shell tests).
  List<Map<String, dynamic>> extraTabs = <Map<String, dynamic>>[];

  /// rxNeeded makes the quote say the basket needs a prescription.
  bool rxNeeded = false;

  /// rxStatus is order ord-1's prescription check ('' = none needed).
  String rxStatus = '';

  /// consent is the customer's health-data consent.
  bool consent = false;

  /// prescriptions are the customer's prescriptions.
  List<Map<String, dynamic>> prescriptions = <Map<String, dynamic>>[];

  /// off are services switched off (the start call leaves them out, like the server does).
  Set<String> off = <String>{};

  /// scrap is pickup sp1 as the server sends it (scrap pass tests change it).
  Map<String, dynamic> scrap = <String, dynamic>{};

  /// bookingStatus is booking b2's status.
  String bookingStatus = 'started';

  /// extraStatus is booking b2's proposed extra line status.
  String extraStatus = 'proposed';

  /// _json is a 200 answer with [body].
  static http.Response _json(Map<String, dynamic> body) => http.Response(jsonEncode(body), 200, headers: <String, String>{'content-type': 'application/json'});

  /// _s6 answers the home-services and mobility calls (S6), or null for the rest.
  http.Response? _s6(http.Request r) {
    final String p = r.url.path;
    final String service = r.url.queryParameters['service'] ?? '';
    if (p == '/v1/bookings/providers' && service == 'grooming') {
      return _json(<String, dynamic>{'providers': <Map<String, dynamic>>[
        <String, dynamic>{'store_id': 'g1', 'name': 'Glow Salon', 'seller_name': 'Glow Beauty LLP', 'rating_x100': 470, 'menu': <Map<String, dynamic>>[
          <String, dynamic>{'id': 'i1', 'name': 'Haircut', 'price_paise': 29900, 'duration_minutes': 30, 'at_home': true, 'at_store': true},
          <String, dynamic>{'id': 'i2', 'name': 'Beard trim at salon', 'price_paise': 15000, 'duration_minutes': 15, 'at_home': false, 'at_store': true},
        ]},
      ]});
    }
    if (p == '/v1/bookings/providers' && service == 'pet_care') {
      return _json(<String, dynamic>{'providers': <Map<String, dynamic>>[
        <String, dynamic>{'store_id': 'pc1', 'name': 'Paws Spa', 'seller_name': 'Paws Care Pvt Ltd', 'menu': <Map<String, dynamic>>[
          <String, dynamic>{'id': 'i5', 'name': 'Bath and dry', 'price_paise': 49900, 'duration_minutes': 60, 'at_home': true},
          <String, dynamic>{'id': 'i6', 'name': 'Nail trim (extra)', 'price_paise': 9900, 'duration_minutes': 15, 'at_home': true},
        ]},
      ]});
    }
    if (p.startsWith('/v1/bookings/providers/') && p.endsWith('/professionals') && !p.contains('st9')) {
      return _json(<String, dynamic>{'professionals': <Object>[]});
    }
    if (p == '/v1/bookings/slots') {
      final DateTime at = DateTime.now().add(const Duration(days: 1));
      return _json(<String, dynamic>{'slots': <String>[DateTime(at.year, at.month, at.day, 11).toUtc().toIso8601String()]});
    }
    if (p == '/v1/bookings/quote' && r.method == 'POST') {
      return _json(<String, dynamic>{
        'bill': <String, dynamic>{'lines': <Object>[], 'fees': <Object>[], 'taxes': <Object>[], 'item_total_paise': 29900, 'total_paise': 29900},
        'payment_methods': <String>['cash', 'upi_at_door'],
        'seller_name': 'Glow Beauty LLP',
        'policy': <String>['Free to cancel until 2 hours before.'],
      });
    }
    if (p == '/v1/bookings/b2') {
      return _json(<String, dynamic>{'booking': <String, dynamic>{
        'order_id': 'b2', 'status': bookingStatus, 'store_name': 'Glow Salon', 'total_paise': 39800, 'professional_first_name': 'Asha',
        'guarantee_until': DateTime.now().add(const Duration(days: 5)).toUtc().toIso8601String(),
        'before_photo_ids': <String>['ph1'], 'after_photo_ids': <String>['ph2'],
        'lines': <Map<String, dynamic>>[
          <String, dynamic>{'line_no': 1, 'name': 'Haircut', 'qty': 1, 'unit_paise': 29900, 'status': 'approved'},
          <String, dynamic>{'line_no': 2, 'name': 'Hair spa', 'qty': 1, 'unit_paise': 9900, 'is_extra': true, 'status': extraStatus},
        ],
      }});
    }
    if (p == '/v1/bookings/b2/extras/2' && r.method == 'POST') {
      extraStatus = (jsonDecode(r.body) as Map<String, dynamic>)['approve'] == true ? 'approved' : 'declined';
      return _json(<String, dynamic>{});
    }
    if (p == '/v1/bookings/b2/claims' && r.method == 'POST') {
      return _json(<String, dynamic>{'claim': <String, dynamic>{'id': 'c1'}});
    }
    if ((p == '/v1/bookings/b2/photo' && r.url.queryParameters['photo_id'] != null) || p.startsWith('/v1/scrap/pickups/sp1/photos/')) {
      return http.Response.bytes(base64Decode(_pixel), 200, headers: <String, String>{'content-type': 'image/png'});
    }
    if (p == '/v1/media' && r.method == 'POST') {
      return _json(<String, dynamic>{'media': <String, dynamic>{'id': 'ph9', 'kind': 'image'}});
    }
    if (p == '/v1/me/addresses') {
      return _json(<String, dynamic>{'addresses': <Map<String, dynamic>>[
        <String, dynamic>{'id': 'addr-1', 'label': 'Home', 'line1': 'Flat 4', 'line2': 'Kothrud'},
        <String, dynamic>{'id': 'addr-2', 'label': 'Work', 'line1': 'Office 2', 'line2': 'Baner'},
        <String, dynamic>{'id': 'addr-3', 'label': 'Other', 'line1': 'House 9', 'line2': 'Aundh'},
      ]});
    }
    if (p == '/v1/parcels/options') {
      return _json(<String, dynamic>{
        'service': service,
        'vehicles': <Map<String, dynamic>>[
          <String, dynamic>{'vehicle': 'three_wheeler', 'max_weight_g': 500000, 'max_distance_m': 40000, 'helpers_allowed': true},
          <String, dynamic>{'vehicle': 'mini_truck', 'max_weight_g': 750000, 'max_distance_m': 60000, 'helpers_allowed': true},
        ],
        'max_stops': 2, 'max_helpers': 2, 'helper_paise': 30000, 'stop_paise': 5000,
      });
    }
    if (p == '/v1/parcels/quote' && r.method == 'POST') {
      return _json(<String, dynamic>{
        'bill': <String, dynamic>{'lines': <Object>[], 'fees': <Object>[], 'taxes': <Object>[], 'item_total_paise': 0, 'total_paise': 89900},
        'tiers': <Map<String, dynamic>>[<String, dynamic>{'tier': 'standard', 'label': 'Today', 'total_paise': 89900}],
        'payment_methods': <String>['cash'],
        'seller_name': 'HyperLocall',
      });
    }
    if (p == '/v1/scrap/dealers') {
      return _json(<String, dynamic>{'dealers': <Map<String, dynamic>>[
        <String, dynamic>{
          'store_id': 'sd1', 'name': 'Kabadi Point', 'seller_name': 'Kabadi Point Recyclers', 'rating_x100': 450,
          'scale_verified': true, 'scale_verified_until': '2027-06-30T00:00:00Z', 'ewaste_authorised': true,
          'rates': <Map<String, dynamic>>[
            <String, dynamic>{'material': 'paper', 'name': 'Newspaper', 'unit': 'kg', 'rate_paise': 1200},
            <String, dynamic>{'material': 'plastic', 'name': 'Plastic', 'unit': 'kg', 'rate_paise': 1000},
            <String, dynamic>{'material': 'iron', 'name': 'Iron', 'unit': 'kg', 'rate_paise': 2600},
            <String, dynamic>{'material': 'e_waste_fridge', 'name': 'Old fridge', 'unit': 'piece', 'rate_paise': 150000},
          ],
        },
      ]});
    }
    if (p == '/v1/scrap/estimate' && r.method == 'POST') {
      return _json(<String, dynamic>{'min_paise': 12000, 'max_paise': 30000});
    }
    if (p == '/v1/scrap/pickups' && r.method == 'POST') {
      scrap = <String, dynamic>{'order_id': 'sp1', 'status': 'placed', 'store_name': 'Kabadi Point', 'code': 'S1', 'materials': <String>['paper']};
      return http.Response(jsonEncode(<String, dynamic>{'order_id': 'sp1', 'status': 'placed'}), 201, headers: <String, String>{'content-type': 'application/json'});
    }
    if (p == '/v1/scrap/pickups/sp1') {
      return _json(<String, dynamic>{'pickup': scrap});
    }
    if (p.startsWith('/v1/scrap/pickups/sp1/') && r.method == 'POST') {
      final String now = DateTime.now().toUtc().toIso8601String();
      final Map<String, dynamic> b = r.body.isEmpty ? <String, dynamic>{} : jsonDecode(r.body) as Map<String, dynamic>;
      switch (p.split('/').last) {
        case 'approve' when b['reweigh'] == true:
          scrap = <String, dynamic>{...scrap, 'weighed_at': null, 'reweigh_asked_at': now};
        case 'approve':
          scrap = <String, dynamic>{...scrap, 'approved_at': now};
        case 'dispute':
          scrap = <String, dynamic>{...scrap, 'disputed_at': now};
        case 'received':
          scrap = <String, dynamic>{...scrap, 'received_at': now};
      }
      return _json(<String, dynamic>{});
    }
    return null;
  }

  /// handle answers one request.
  Future<http.Response> handle(http.Request r) async {
    requests.add(r);
    final String p = r.url.path;
    Map<String, dynamic> body = <String, dynamic>{};
    if (p == '/v1/experience') {
      body = _experience(extraTabs, off);
    } else if (_s6(r) case final http.Response res) {
      return res;
    } else if (p == '/v1/me/prescriptions' && r.method == 'GET') {
      body = <String, dynamic>{'prescriptions': prescriptions, 'consent_granted': consent, 'purpose_text': 'I agree that HyperLocall keeps this prescription.'};
    } else if (p == '/v1/me/consents' && r.method == 'POST') {
      consent = true;
      body = <String, dynamic>{'consent': <String, dynamic>{'purpose': 'health_data', 'granted': true}};
    } else if (p == '/v1/me/prescriptions' && r.method == 'POST') {
      final Map<String, dynamic> rx = <String, dynamic>{'id': 'r9', 'patient_label': 'Self', 'created_at': '2026-12-04T10:00:00Z'};
      prescriptions = <Map<String, dynamic>>[rx, ...prescriptions];
      return http.Response(jsonEncode(<String, dynamic>{'prescription': rx}), 201, headers: <String, String>{'content-type': 'application/json'});
    } else if (p == '/v1/bookings/providers') {
      body = <String, dynamic>{'providers': <Map<String, dynamic>>[
        <String, dynamic>{'store_id': 'st9', 'name': 'Lex Notary Desk', 'seller_name': 'Lex Legal LLP', 'rating_x100': 460, 'licences': 'BAR/MH/1234',
          'menu': <Map<String, dynamic>>[<String, dynamic>{'id': 'i1', 'name': 'Affidavit with notary', 'price_paise': 50000, 'duration_minutes': 60, 'at_home': true}]},
      ]};
    } else if (p == '/v1/bookings/providers/st9/professionals') {
      body = <String, dynamic>{'professionals': <Map<String, dynamic>>[
        <String, dynamic>{'professional_id': 'pr1', 'first_name': 'Asha', 'jobs_done': 12},
        <String, dynamic>{'professional_id': 'pr2', 'first_name': 'Imran', 'jobs_done': 0},
      ]};
    } else if (p == '/v1/bookings/slots') {
      body = <String, dynamic>{'slots': <Object>[]};
    } else if (p == '/v1/me/booking-documents' && r.method == 'POST') {
      return http.Response(jsonEncode(<String, dynamic>{'document': <String, dynamic>{'id': 'd1', 'kind': 'affidavit', 'content_type': 'application/pdf',
        'size_bytes': 4, 'pages': 3, 'added_by': 'customer'}}), 201, headers: <String, String>{'content-type': 'application/json'});
    } else if (p == '/v1/bookings/b1') {
      body = <String, dynamic>{'booking': <String, dynamic>{'order_id': 'b1', 'status': 'delivered', 'store_name': 'Lex Notary Desk', 'total_paise': 50000,
        'lines': <Object>[], 'documents': <Map<String, dynamic>>[
          <String, dynamic>{'id': 'd1', 'kind': 'affidavit', 'content_type': 'application/pdf', 'pages': 3, 'added_by': 'customer', 'added_at': '2026-12-04T10:00:00Z'},
          <String, dynamic>{'id': 'd2', 'kind': 'signed_copy', 'content_type': 'application/pdf', 'pages': 3, 'added_by': 'professional', 'added_at': '2026-12-05T10:00:00Z'},
        ]}};
    } else if (p == '/v1/directory/food' && r.method == 'GET') {
      body = <String, dynamic>{'service': 'food', 'mode': 'directory_lead_gen', 'businesses': <Map<String, dynamic>>[
        <String, dynamic>{'store_id': 's7', 'store_name': 'Annapurna Mess', 'seller_name': 'Annapurna Foods', 'address': 'Lane 4, Kothrud',
          'phone': '9800000007', 'whatsapp': true, 'distance_m': 800, 'open_now': true, 'licences': 'FSSAI 11521998000123'},
      ]};
    } else if (p.startsWith('/v1/directory/food/stores/') && r.method == 'POST') {
      return http.Response('', 204);
    } else if (p == '/v1/products/p4') {
      // A pesticide from a licensed agri store.
      body = _product();
      body['product'] = <String, dynamic>{...asMap(body['product']), 'id': 'p4', 'name': 'Neem oil spray 500 ml'};
      body['goods_class'] = 'chemical';
      body['licences'] = <Map<String, dynamic>>[<String, dynamic>{'kind': 'pesticide_dealer', 'number': 'PD-2291', 'seller': 'Sai Agro'}];
    } else if (p == '/v1/products/p5') {
      // A veg thali.
      body = _product();
      body['product'] = <String, dynamic>{...asMap(body['product']), 'id': 'p5', 'name': 'Veg thali', 'specs': <String, String>{'diet': 'Veg'}};
    } else if (p.startsWith('/v1/tabs/')) {
      body = <String, dynamic>{'stores': <Object>[]};
    } else if (p == '/v1/orders' && r.method == 'GET') {
      body = <String, dynamic>{'orders': <Object>[]};
    } else if (p == '/v1/products/p1') {
      body = _product();
    } else if (p == '/v1/products/p2') {
      body = _printProduct();
    } else if (p == '/v1/products/p3') {
      // A chair with a photo and a hand-uploaded GLB model.
      body = _product();
      body['product'] = <String, dynamic>{...asMap(body['product']), 'id': 'p3', 'name': 'Teak chair', 'image_ids': <String>['img1', 'm1']};
    } else if (p == '/v1/media/m1') {
      body = <String, dynamic>{
        'media': <String, dynamic>{
          'id': 'm1', 'kind': 'model', 'url': 'https://cdn.test/models/chair.glb',
          'fallback': <String, dynamic>{'id': 'img1', 'kind': 'image', 'url': 'https://cdn.test/img1.webp'},
        },
      };
    } else if (p == '/v1/printing/files' && r.method == 'POST') {
      body = <String, dynamic>{'id': 'f1', 'file_name': 'notes.pdf', 'content_type': 'application/pdf', 'size_bytes': 4, 'pages': 3};
    } else if (p == '/v1/printing/jobs' && r.method == 'POST') {
      body = <String, dynamic>{'id': 'j1', 'pages': 2, 'copies': 2, 'billable_pages': 4};
    } else if (p == '/v1/cart/quote') {
      body = _quote();
      body['prescription_needed'] = rxNeeded;
    } else if (p == '/v1/orders' && r.method == 'POST') {
      body = <String, dynamic>{'order_id': 'ord-1', 'code': 'A1', 'status': 'placed', 'payment_status': 'collect_on_delivery', 'total_paise': 26543};
    } else if (p == '/v1/orders/ord-1/track') {
      body = <String, dynamic>{
        'status': orderStatus,
        'tier': 'instant',
        'drop': <String, double>{'lat': 18.5204, 'lng': 73.8567},
        'pickup': <String, double>{'lat': 18.5304, 'lng': 73.8467},
        'pilot': <String, dynamic>{'first_name': 'Ravi', 'vehicle': 'bike', 'pro': false},
        'eta_minutes': 12,
      };
    } else if (p == '/v1/calls' && r.method == 'POST') {
      return http.Response(
          jsonEncode(<String, dynamic>{'error': <String, String>{'code': 'call_not_available', 'message': 'Calls are available only while the order is on its way.'}}), 409);
    } else if (p == '/v1/orders/ord-1') {
      body = <String, dynamic>{
        'order': <String, dynamic>{
          'id': 'ord-1', 'code': 'A1', 'status': orderStatus, 'payment_method': paymentMethod, 'payment_status': orderStatus == 'payment_pending' ? 'pending' : 'collect_on_delivery',
          'store_id': 's1', 'store_name': 'Sai Kirana', 'seller_name': 'Sai Traders', 'history': <Object>[], 'prescription_status': rxStatus,
          'lines': <Map<String, dynamic>>[
            <String, dynamic>{'line_no': 1, 'name': 'Kurta M', 'unit': 'M', 'qty': 1, 'unit_paise': 99900, 'line_paise': 99900, 'product_id': 'p9', 'exchangeable': true},
          ],
        },
      };
    } else if (p == '/v1/orders/ord-1/pay' && r.method == 'POST') {
      body = <String, dynamic>{'reference': 'HLO123', 'amount_paise': 26543, 'method': 'razorpay', 'razorpay_order_id': 'order_x', 'checkout_url': 'https://api.test/v1/pay/razorpay/HLO123?exp=1&sig=a'};
    } else if (p == '/v1/me/refunds' && r.method == 'GET') {
      body = <String, dynamic>{'refunds': _refunds()};
    } else if (p == '/v1/me/vouchers') {
      body = <String, dynamic>{'vouchers': <Map<String, dynamic>>[
        <String, dynamic>{'id': 'v1', 'store_id': 's3', 'store_name': 'Trend Wear', 'amount_paise': 50000, 'balance_paise': 20000, 'expires_at': '2027-12-01T00:00:00Z'},
      ]};
    } else if (p.startsWith('/v1/me/refunds/') && r.method == 'POST') {
      return http.Response('', 204);
    } else if (p == '/v1/me/wishlist') {
      body = <String, dynamic>{'items': wishlist};
    } else if (p.startsWith('/v1/me/wishlist/') && r.method == 'DELETE') {
      wishlist = wishlist.where((Map<String, dynamic> i) => i['product_id'] != p.split('/').last).toList();
      return http.Response('', 204);
    } else if (p == '/v1/me/consents') {
      body = <String, dynamic>{'consents': <Object>[]};
    } else if (p == '/v1/me/export') {
      return http.Response.bytes(<int>[80, 75, 3, 4, 1, 2, 3], 200, headers: <String, String>{'content-type': 'application/zip'});
    } else {
      return http.Response(jsonEncode(<String, dynamic>{'error': <String, String>{'code': 'not_found', 'message': 'Not found.'}}), 404);
    }
    return http.Response(jsonEncode(body), 200, headers: <String, String>{'content-type': 'application/json'});
  }
}

/// _pixel is a 1×1 PNG (the fake private photo).
const String _pixel = 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==';

/// _FakeCamera always takes the same photo.
class _FakeCamera implements PhotoTaker {
  @override
  Future<TakenPhoto?> take() async => TakenPhoto(bytes: base64Decode(_pixel), name: 'scrap.jpg');
}

/// _services builds signed-in services over the fake server.
Future<HlServices> _services(_Server server, {DeviceTier tier = DeviceTier.mid}) async {
  final TokenStore tokens = TokenStore(app: 'customer', box: MemorySecretBox());
  await tokens.savePair(<String, dynamic>{'access_token': 'a', 'refresh_token': 'r', 'expires_in': 900});
  const HlConfig config = HlConfig(app: HlApp.customer, apiBase: 'http://test', appVersion: '1.0.0');
  final HlApi api = HlApi(config: config, tokens: tokens, httpClient: MockClient(server.handle));
  return HlServices(config: config, tokens: tokens, api: api, cache: MemoryCache(), tier: tier, liveUpdates: false);
}

/// _pumpApp starts the app at [start].
Future<void> _pumpApp(WidgetTester tester, HlServices services, String start, {FileSaver? saver}) async {
  tester.view.physicalSize = const Size(1170, 2532);
  tester.view.devicePixelRatio = 3;
  addTearDown(tester.view.reset);
  await tester.pumpWidget(ProviderScope(
    overrides: [
      servicesProvider.overrideWithValue(services),
      placeProvider.overrideWith(_FixedPlace.new),
      printFilePickerProvider.overrideWithValue(_OnePdf()),
      fileSaverProvider.overrideWithValue(saver ?? _SavedFiles()),
      photoTakerProvider.overrideWithValue(_FakeCamera()),
    ],
    child: CustomerApp(services: services, start: start),
  ));
  await tester.pump();
  await tester.pump(const Duration(milliseconds: 600));
}

/// _tab is a start-call tab for the vertical shell tests.
Map<String, dynamic> _tab(String key, String name, String soldAs, {String mode = 'transactional', List<Map<String, dynamic>> categories = const <Map<String, dynamic>>[]}) =>
    <String, dynamic>{'key': key, 'title': <String, String>{'en': name}, 'sold_as': soldAs, 'mode': mode, 'categories': categories};

/// _settle lets a tap's sheet or page open fully (a route animates from the frame after it is
/// pushed; looping animations mean pumpAndSettle would never return).
Future<void> _settle(WidgetTester tester) async {
  await tester.pump();
  await tester.pump(const Duration(milliseconds: 400));
  await tester.pump(const Duration(seconds: 1));
}

/// _iconButton finds a kit icon button by its screen-reader label.
Finder _iconButton(String label) => find.byWidgetPredicate((Widget w) => w is HlIconButton && w.label == label);

void main() {
  test('every route has a back target, and every back target is a tab', () {
    final String source = File('lib/router.dart').readAsStringSync();
    final Iterable<String> pages = RegExp(r"_page\('[^']+', '([a-z_]+)'").allMatches(source).map((RegExpMatch m) => m.group(1)!);
    const Set<String> tabs = <String>{'home', 'explore', 'basket', 'orders', 'account'};
    for (final String name in pages) {
      expect(routeParents.containsKey(name), isTrue, reason: '$name has no back target');
      expect(tabs.contains(routeParents[name]), isTrue, reason: '$name goes back to a page that is not a tab');
    }
    expect(pages.length, greaterThan(15));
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

  test('no rental wording anywhere in the customer app', () {
    final RegExp rent = RegExp(r'\b(rent|rental|lease|deposit held)\b', caseSensitive: false);
    for (final FileSystemEntity f in Directory('lib').listSync(recursive: true)) {
      if (f is File && f.path.endsWith('.dart')) {
        for (final String line in f.readAsLinesSync()) {
          // Comments may say that rentals are not offered; code and screen text may not mention them.
          if (!line.trimLeft().startsWith('//')) {
            expect(rent.hasMatch(line), isFalse, reason: '${f.path}: $line');
          }
        }
      }
    }
  });

  testWidgets('Home shows only the listed services, never rentals', (WidgetTester tester) async {
    final _Server server = _Server();
    await _pumpApp(tester, await _services(server), '/home');
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('Essentials'), findsWidgets);
    expect(find.text('Grooming'), findsWidgets);
    expect(find.text('Event rentals'), findsNothing);
    expect(find.text('Basket'), findsNothing, reason: 'the Basket tab appears only when the basket has items');
  });

  testWidgets('ADD puts the product in the basket; checkout shows the server bill and places with idempotency', (WidgetTester tester) async {
    final _Server server = _Server();
    await _pumpApp(tester, await _services(server), '/product/p1');
    await tester.pump(const Duration(seconds: 1));
    expect(find.textContaining('Sai Traders'), findsWidgets, reason: 'the seller is always shown');

    await tester.tap(find.text('Add').first);
    await tester.pump(const Duration(seconds: 1));

    // Open checkout for the store directly (the basket pill path is covered by the shell).
    final BuildContext ctx = tester.element(find.byType(Scaffold).first);
    GoRouterHelper(ctx).go('/checkout/s1');
    await tester.pump();
    await tester.pump(const Duration(seconds: 1));

    // The total shown is the server's figure, not anything worked out on the phone.
    expect(find.textContaining('₹265.43'), findsWidgets);
    // Razorpay is offered because the server listed it (only when the admin switched cards on).
    expect(find.text('Card or net banking'), findsOneWidget);
    // The quote request carries ids and quantities only.
    final http.Request quote = server.requests.lastWhere((http.Request r) => r.url.path == '/v1/cart/quote');
    final Map<String, dynamic> qBody = jsonDecode(quote.body) as Map<String, dynamic>;
    expect(qBody['items'], <Map<String, dynamic>>[<String, dynamic>{'offer_id': 'o1', 'qty': 1, 'substitution_pref': 'similar'}]);
    expect(qBody.containsKey('total_paise'), isFalse);
    expect(qBody['tip_paise'], 0, reason: 'no tip is pre-selected');
    expect(qBody['use_coins'], isFalse, reason: 'coins are opt-in');

    await tester.tap(find.text('Cash on delivery'));
    await tester.pump(const Duration(seconds: 1));
    await tester.tap(find.textContaining('Place order'));
    await tester.pump();
    // The undo window runs, then the order is sent.
    await tester.pump(const Duration(seconds: 5));
    await tester.pump(const Duration(seconds: 1));

    final http.Request place = server.requests.lastWhere((http.Request r) => r.url.path == '/v1/orders' && r.method == 'POST');
    expect(place.headers['Idempotency-Key'], isNotEmpty);
    final Map<String, dynamic> pBody = jsonDecode(place.body) as Map<String, dynamic>;
    expect(pBody['client_order_id'], isNotEmpty);
    expect(pBody['expected_total_paise'], 26543);
    expect(pBody['payment_method'], 'cash');
    await tester.pump(const Duration(seconds: 2));
  });

  test('page ranges follow the server rule', () {
    expect(countPages('', 3), 3, reason: 'empty is every page');
    expect(countPages('1-2', 3), 2);
    expect(countPages('1-3, 5', 5), 4);
    for (final String bad in <String>['0-1', '2-1', '1,1', '4', 'a']) {
      expect(countPages(bad, 3), isNull, reason: '$bad must be refused like the server does');
    }
  });

  testWidgets('Printing: choose a file, pages and copies; the basket line carries the print job', (WidgetTester tester) async {
    final _Server server = _Server();
    await _pumpApp(tester, await _services(server), '/product/p2');
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('Choose files to print'), findsOneWidget, reason: 'a print product opens the print screen, not a stepper');

    await tester.tap(find.text('Choose files to print'));
    await tester.pump();
    await tester.pump(const Duration(seconds: 1));
    expect(find.textContaining('Copy Corner LLP'), findsWidgets, reason: 'the seller is always shown');

    await tester.tap(find.text('Choose PDF, JPG or PNG'));
    await tester.pump();
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('notes.pdf'), findsOneWidget);

    await tester.enterText(find.byType(TextField).first, '9');
    await tester.pump();
    expect(find.textContaining('Write pages like'), findsOneWidget, reason: 'a page outside the file is refused on screen');
    await tester.enterText(find.byType(TextField).first, '1-2');
    await tester.tap(find.bySemanticsLabel('One copy more'));
    await tester.pump();
    await tester.scrollUntilVisible(find.textContaining('2 pages × 2 copies'), 200, scrollable: find.byType(Scrollable).last);
    expect(find.textContaining('2 pages × 2 copies'), findsOneWidget);

    await tester.tap(find.textContaining('Add to basket'));
    await tester.pump();
    await tester.pump(const Duration(seconds: 1));
    final http.Request job = server.requests.lastWhere((http.Request r) => r.url.path == '/v1/printing/jobs');
    final Map<String, dynamic> jBody = jsonDecode(job.body) as Map<String, dynamic>;
    expect(jBody['files'], <Map<String, String>>[<String, String>{'file_id': 'f1', 'page_range': '1-2'}]);
    expect(jBody['copies'], 2);
    expect(jBody['sides'], 'single');

    final BuildContext ctx = tester.element(find.byType(Scaffold).first);
    GoRouterHelper(ctx).go('/checkout/s2');
    await tester.pump();
    await tester.pump(const Duration(seconds: 1));
    final http.Request quote = server.requests.lastWhere((http.Request r) => r.url.path == '/v1/cart/quote');
    final Map<String, dynamic> qBody = jsonDecode(quote.body) as Map<String, dynamic>;
    expect(qBody['items'], <Map<String, dynamic>>[
      <String, dynamic>{'offer_id': 'o2', 'qty': 4, 'substitution_pref': 'similar', 'print_job_id': 'j1'},
    ]);
    await tester.pump(const Duration(seconds: 2));
  });

  testWidgets('Tracking without a map set up draws the route view; the rider can be called only while on the way', (WidgetTester tester) async {
    final _Server server = _Server()..orderStatus = 'accepted';
    await _pumpApp(tester, await _services(server), '/track/ord-1');
    await tester.pump(const Duration(seconds: 1));
    // The map style answered 404 (not set up): no MapLibre view, the drawn route view instead.
    expect(server.requests.any((http.Request r) => r.url.path == '/v1/map/style'), isTrue);
    expect(find.byType(HlMap), findsNothing);
    expect(find.text('Rider not on the way yet'), findsOneWidget);
    // Call the rider: the server's refusal shows as a calm message and no call screen opens.
    await tester.tap(_iconButton('Call the rider'));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 300));
    final http.Request call = server.requests.lastWhere((http.Request r) => r.url.path == '/v1/calls');
    expect(jsonDecode(call.body), <String, dynamic>{'order_id': 'ord-1', 'to': 'pilot'});
    expect(find.text('Calls are available only while the order is on its way.'), findsOneWidget);
    expect(find.byType(CallScreen), findsNothing);
    await tester.pump(const Duration(seconds: 5));
  });

  testWidgets('A delivered order has no call button', (WidgetTester tester) async {
    final _Server server = _Server()..orderStatus = 'delivered';
    await _pumpApp(tester, await _services(server), '/track/ord-1');
    await tester.pump(const Duration(seconds: 1));
    expect(_iconButton('Message the rider'), findsOneWidget);
    expect(_iconButton('Call the rider'), findsNothing);
  });

  testWidgets('Refunds: a UPI refund is confirmed, a cash code is shown, a store offer keeps money back as an equal choice', (WidgetTester tester) async {
    final _Server server = _Server();
    await _pumpApp(tester, await _services(server), '/refunds');
    await tester.pump(const Duration(seconds: 1));
    expect(find.textContaining('UTR) 512345670001'), findsOneWidget);
    expect(find.text('See the store\'s proof'), findsOneWidget);
    expect(find.textContaining('counts as received on'), findsOneWidget, reason: 'the auto-confirm date is shown, not hidden');
    await tester.tap(find.text('I got it'));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 500));
    expect(server.requests.any((http.Request r) => r.method == 'POST' && r.url.path == '/v1/me/refunds/r1/confirm'), isTrue);
    await tester.scrollUntilVisible(find.byType(RevealStrip), 200, scrollable: find.byType(Scrollable).last);
    expect(find.byType(RevealStrip), findsOneWidget, reason: 'the cash code for the owed refund');
    await tester.scrollUntilVisible(find.text('Take the voucher'), 200, scrollable: find.byType(Scrollable).last);
    expect(find.text('Keep my money refund'), findsOneWidget);
    expect(find.textContaining('Money back is always your right'), findsOneWidget);
    await tester.tap(find.text('Keep my money refund'));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 500));
    final http.Request answer = server.requests.lastWhere((http.Request r) => r.url.path == '/v1/me/refunds/r3/offer');
    expect(jsonDecode(answer.body), <String, dynamic>{'accept': false});
    await tester.scrollUntilVisible(find.text('Store vouchers'), 200, scrollable: find.byType(Scrollable).last);
    expect(find.textContaining('₹200 left of ₹500'), findsOneWidget);
    await tester.pump(const Duration(seconds: 3));
  });

  testWidgets('Wishlist: inline photos (no lookups), seller named, removal; an off service leaves nothing', (WidgetTester tester) async {
    final _Server server = _Server()
      ..wishlist = <Map<String, dynamic>>[
        <String, dynamic>{
          'product_id': 'p1', 'name': 'Atta 5 kg', 'brand': 'Mill Fresh', 'unit_label': '5 kg', 'image_ids': <String>['m1'],
          'image': <String, dynamic>{'id': 'm1', 'kind': 'image', 'url': 'https://cdn.test/m1.webp', 'sizes': <String, String>{'320': 'https://cdn.test/m1-320.webp'}},
          'best_offer': <String, dynamic>{'offer_id': 'o1', 'store_id': 's1', 'store_name': 'Sai Kirana', 'seller_name': 'Sai Traders', 'price_paise': 24000},
        },
        <String, dynamic>{'product_id': 'p5', 'name': 'Steel bottle', 'brand': '', 'unit_label': '1 l', 'image_ids': <String>[], 'best_offer': null},
      ];
    await _pumpApp(tester, await _services(server), '/wishlist');
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('Atta 5 kg'), findsOneWidget);
    expect(find.text('Sold by Sai Traders'), findsOneWidget, reason: 'the seller is always shown');
    expect(find.text('Not available near you right now'), findsOneWidget);
    expect(server.requests.where((http.Request r) => r.url.path.startsWith('/v1/media/')), isEmpty, reason: 'the photo came inline');
    await tester.tap(find.bySemanticsLabel('Remove from wishlist').first);
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 500));
    expect(server.requests.any((http.Request r) => r.method == 'DELETE' && r.url.path == '/v1/me/wishlist/p1'), isTrue);
    expect(find.text('Atta 5 kg'), findsNothing);

    // The server hides an off service's products: the page then shows no card, chip or button for them.
    server.wishlist = <Map<String, dynamic>>[];
    await tester.fling(find.byType(Scrollable).last, const Offset(0, 400), 1000);
    await tester.pump();
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('Steel bottle'), findsNothing);
    expect(find.text('Nothing saved yet.'), findsOneWidget);
    await tester.pump(const Duration(seconds: 3));
  });

  testWidgets('Privacy: the data download is saved to the phone\'s files', (WidgetTester tester) async {
    final _Server server = _Server();
    final _SavedFiles saver = _SavedFiles();
    await _pumpApp(tester, await _services(server), '/privacy', saver: saver);
    await tester.pump(const Duration(seconds: 1));
    await tester.scrollUntilVisible(find.text('Download my data'), 200, scrollable: find.byType(Scrollable).last);
    await tester.tap(find.text('Download my data'));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 500));
    expect(saver.saved, hasLength(1));
    expect(saver.saved.single.$1, matches(RegExp(r'^hyperlocall-my-data-\d{4}-\d{2}-\d{2}\.zip$')));
    expect(saver.saved.single.$2, 'application/zip');
    expect(saver.saved.single.$3, 7);
    await tester.pump(const Duration(seconds: 3));
  });

  testWidgets('Card payment opens Razorpay\'s page from a fresh link; nothing counts as paid until the server says so', (WidgetTester tester) async {
    final _Server server = _Server()
      ..orderStatus = 'payment_pending'
      ..paymentMethod = 'razorpay';
    await _pumpApp(tester, await _services(server), '/pay/ord-1');
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('Pay by card, UPI or net banking'), findsOneWidget);
    expect(find.text('Payment confirmed.'), findsNothing);
    expect(find.text('12-digit UTR'), findsNothing, reason: 'a card payment needs no UTR');
    await tester.pump(const Duration(seconds: 3));
  });

  testWidgets('A delivered order offers a size exchange and shows the store\'s refund', (WidgetTester tester) async {
    final _Server server = _Server()..orderStatus = 'delivered';
    await _pumpApp(tester, await _services(server), '/order/ord-1');
    await tester.pump(const Duration(seconds: 1));
    await tester.scrollUntilVisible(find.text('Exchange for another size'), 200, scrollable: find.byType(Scrollable).last);
    expect(find.text('Exchange for another size'), findsOneWidget);
    expect(find.text('Refund of ₹250 from the store'), findsOneWidget);
    await tester.pump(const Duration(seconds: 3));
  });

  // Hindi and Marathi lines run longer than English, so each language is laid out too.
  for (final HlLang lang in HlLang.values) {
    for (final String route in <String>['/home', '/explore', '/orders', '/account', '/product/p1', '/print/p2?offer=o2', '/refunds', '/wishlist', '/basket']) {
      testWidgets('$route lays out at 1.3x text without overflow (${lang.code})', (WidgetTester tester) async {
        tester.platformDispatcher.textScaleFactorTestValue = 1.3;
        addTearDown(tester.platformDispatcher.clearTextScaleFactorTestValue);
        final _Server server = _Server();
        final HlServices services = await _services(server);
        await services.strings.setLang(lang);
        await _pumpApp(tester, services, route);
        await tester.pump(const Duration(seconds: 1));
        expect(tester.takeException(), isNull);
      });
    }
  }

  test('every customer line has spoken Hindi and Marathi, and the tables are whole', () {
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
    final Set<String> bundled = <String>{...customerTexts.map((HlText t) => t.en), ...kitTexts.map((HlText t) => t.en)};
    expect(used.difference(bundled), isEmpty, reason: 'lines without Hindi/Marathi');
    final RegExp placeholder = RegExp(r'\{[a-z0-9_]+\}');
    List<String> holes(String s) => placeholder.allMatches(s).map((Match m) => m.group(0)!).toList()..sort();
    final Set<String> keys = kitTexts.map((HlText t) => t.key).toSet();
    final Set<String> lines = kitTexts.map((HlText t) => '${t.context}|${t.en}').toSet();
    for (final HlText t in customerTexts) {
      expect(RegExp(r'^[a-z0-9_.]{2,80}$').hasMatch(t.key), isTrue, reason: t.key);
      expect(keys.add(t.key), isTrue, reason: 'duplicate key ${t.key}');
      expect(lines.add('${t.context}|${t.en}'), isTrue, reason: 'line in two tables: ${t.en}');
      for (final String s in <String>[t.hi, t.mr]) {
        expect(s.trim(), isNotEmpty, reason: t.key);
        expect(holes(s), holes(t.en), reason: '${t.key} placeholders');
        if (s != t.en) {
          expect(RegExp(r'[\u0900-\u097F]').hasMatch(s), isTrue, reason: '${t.key} not in Devanagari');
        }
      }
    }
    // The admin edits the home greeting by the server's seeded key.
    expect(customerTexts.any((HlText t) => t.key == 'home.greeting' && t.en == 'What do you need today?'), isTrue);
  });

  testWidgets('Language: हिंदी switches every screen at once; saved address labels stay English data', (WidgetTester tester) async {
    final _Server server = _Server();
    final HlServices services = await _services(server);
    await _pumpApp(tester, services, '/account');
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('Account'), findsWidgets);
    await tester.ensureVisible(find.text('हिंदी'));
    await tester.tap(find.text('हिंदी'));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 600));
    expect(services.strings.lang, HlLang.hi);
    expect(find.text('अकाउंट'), findsWidgets);
    expect(find.text('Account'), findsNothing);
    expect(find.text('होम'), findsOneWidget, reason: 'the dock follows the language too');
    expect(find.text('साइन आउट'), findsOneWidget);
    expect(trIn('address', 'Home'), 'घर', reason: 'an address label is shown in Hindi but stored in English');
    // Server names in three languages follow the choice; English fills any gap.
    expect(Localised.fromJson(<String, String>{'en': 'Essentials', 'hi': 'रोज़ का सामान'}).of(langCode), 'रोज़ का सामान');
    await tester.tap(find.text('English'));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 600));
    expect(find.text('Account'), findsWidgets);
  });

  testWidgets('3D: a high-tier phone offers "View in 3D" for a product with a GLB model', (WidgetTester tester) async {
    final _Server server = _Server();
    await _pumpApp(tester, await _services(server, tier: DeviceTier.high), '/product/p3');
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('View in 3D'), findsOneWidget);
    await tester.tap(find.text('View in 3D'));
    await tester.pumpAndSettle();
    // No WebView in tests: the viewer falls back to the product photo with a calm line.
    expect(find.text('The 3D view could not open here. This is the product photo.'), findsOneWidget);
    expect(server.requests.where((http.Request r) => r.url.path.endsWith('.glb')), isEmpty, reason: 'the model file is fetched by the viewer only');
  });

  testWidgets('3D: mid and low phones see only the picture and look nothing up', (WidgetTester tester) async {
    final _Server server = _Server();
    await _pumpApp(tester, await _services(server, tier: DeviceTier.mid), '/product/p3');
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('Teak chair'), findsWidgets);
    expect(find.text('View in 3D'), findsNothing);
    expect(server.requests.where((http.Request r) => r.url.path == '/v1/media/m1'), isEmpty);
  });

  // ---------------------------------------------------------------- S5a vertical shells

  testWidgets('Directory mode: shops with equal Call and WhatsApp, no basket; a tap is counted then the phone app opens', (WidgetTester tester) async {
    final _Server server = _Server()..extraTabs = <Map<String, dynamic>>[_tab('food', 'Food', 'product', mode: 'directory_lead_gen')];
    await _pumpApp(tester, await _services(server), '/home');
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('Call or WhatsApp shops near you'), findsWidgets, reason: 'the Food tile says it is a directory');
    final GoRouter router = GoRouter.of(tester.element(find.byType(Scaffold).first));
    // The shop address of the service opens the Directory, never a basket.
    router.push('/service/food');
    await tester.pump();
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('Annapurna Mess'), findsOneWidget);
    expect(find.text('Run by Annapurna Foods'), findsOneWidget, reason: 'the legal business is always named');
    expect(find.text('FSSAI 11521998000123'), findsOneWidget);
    expect(find.byType(DirectoryNote), findsOneWidget);
    expect(find.byType(AddStepper), findsNothing);
    final Finder call = find.widgetWithText(SecondaryButton, 'Call');
    final Finder whatsapp = find.widgetWithText(SecondaryButton, 'WhatsApp');
    expect(call, findsOneWidget);
    expect(whatsapp, findsOneWidget);
    expect(tester.getSize(call).width, closeTo(tester.getSize(whatsapp).width, 1), reason: 'two equal pills');
    await tester.tap(call);
    await tester.pump(const Duration(milliseconds: 300));
    final http.Request lead = server.requests.lastWhere((http.Request r) => r.url.path.contains('/lead'));
    expect(lead.method, 'POST');
    expect(lead.url.queryParameters['channel'], 'call');
    expect(lead.body, isEmpty, reason: 'nothing about the person is sent');
  });

  testWidgets('OFF = invisible: Garden, Food and Community leave no tile, text or icon, and their links open the plain not-found view',
      (WidgetTester tester) async {
    final _Server server = _Server();
    await _pumpApp(tester, await _services(server), '/home');
    await tester.pump(const Duration(seconds: 1));
    for (final String name in <String>['Garden & Farm', 'Food', 'Community']) {
      expect(find.textContaining(name), findsNothing, reason: '$name leaked on Home');
    }
    for (final IconData icon in <IconData>[Icons.yard_rounded, Icons.restaurant_rounded, Icons.diversity_3_rounded]) {
      expect(find.byIcon(icon), findsNothing);
    }
    final GoRouter router = GoRouter.of(tester.element(find.byType(Scaffold).first));
    for (final String link in <String>['/service/garden_farm', '/directory/food', '/service/food', '/community', '/book/community', '/scrap', '/parcel/transport']) {
      router.push(link);
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 400));
      expect(find.byKey(const ValueKey<String>('not-found')), findsOneWidget, reason: '$link did not fail plainly');
      expect(find.textContaining('off'), findsNothing, reason: 'the page never says a service is switched off');
      expect(server.requests.where((http.Request r) => r.url.path.startsWith('/v1/directory') || r.url.path.startsWith('/v1/bookings')), isEmpty);
      router.pop();
      await tester.pump(const Duration(milliseconds: 400));
    }
  });

  testWidgets('Garden & Farm: a pesticide shows the seller licence and the safety notice; a thali shows the veg mark', (WidgetTester tester) async {
    final _Server server = _Server()..extraTabs = <Map<String, dynamic>>[_tab('garden_farm', 'Garden & Farm', 'product'), _tab('food', 'Food', 'product')];
    await _pumpApp(tester, await _services(server), '/product/p4');
    await tester.pump(const Duration(seconds: 1));
    expect(find.byKey(const ValueKey<String>('safety-notice')), findsOneWidget);
    expect(find.byKey(const ValueKey<String>('licence-rows')), findsOneWidget);
    expect(find.text('Pesticide dealer licence · PD-2291 — Sai Agro'), findsOneWidget);
    expect(find.byType(VegMark), findsNothing);

    final GoRouter router = GoRouter.of(tester.element(find.byType(Scaffold).first));
    router.push('/product/p5');
    await tester.pump();
    await tester.pump(const Duration(seconds: 1));
    expect(find.byType(VegMark), findsOneWidget);
    expect(tester.widget<VegMark>(find.byType(VegMark)).diet, 'Veg');
    expect(find.byKey(const ValueKey<String>('safety-notice')), findsNothing);
  });

  testWidgets('Community: book a coordinator and the supplies aisle, from the visible tab only', (WidgetTester tester) async {
    final _Server server = _Server()
      ..extraTabs = <Map<String, dynamic>>[
        _tab('community', 'Community', 'booking', categories: <Map<String, dynamic>>[
          <String, dynamic>{'id': 41, 'service_key': 'community', 'key': 'community_supplies', 'name_en': 'Community Supplies', 'layout': 'aisle'},
        ]),
      ];
    await _pumpApp(tester, await _services(server), '/home');
    await tester.pump(const Duration(seconds: 1));
    final GoRouter router = GoRouter.of(tester.element(find.byType(Scaffold).first));
    router.push('/community');
    await tester.pump();
    await tester.pump(const Duration(seconds: 1));
    expect(find.byKey(const ValueKey<String>('community-coordinator')), findsOneWidget);
    expect(find.text('Supplies'), findsOneWidget);
    expect(find.text('Community Supplies'), findsOneWidget);
  });

  // ---------------------------------------------------------------- S5b Healthcare and Legal & Docs

  testWidgets('Healthcare: quick actions on the pharmacy page; the prescription upload asks consent with an unticked box first',
      (WidgetTester tester) async {
    final _Server server = _Server()..extraTabs = <Map<String, dynamic>>[_tab('healthcare', 'Healthcare', 'product')];
    await _pumpApp(tester, await _services(server), '/service/healthcare');
    await tester.pump(const Duration(seconds: 1));
    expect(find.byKey(const ValueKey<String>('health-actions')), findsOneWidget);
    expect(find.text('Consult'), findsNothing, reason: 'doctor consults are deferred');

    final GoRouter router = GoRouter.of(tester.element(find.byType(Scaffold).first));
    router.push('/prescriptions');
    await tester.pump();
    await tester.pump(const Duration(seconds: 1));
    expect(find.byType(SecureScreen), findsOneWidget, reason: 'prescriptions stay out of screenshots and the app switcher');
    expect(find.text('No prescriptions yet.'), findsOneWidget);
    await tester.tap(find.widgetWithText(PrimaryPill, 'Upload a prescription'));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 100));
    await tester.pump(const Duration(seconds: 1));
    final Finder box = find.byKey(const ValueKey<String>('rx-consent'));
    expect(box, findsOneWidget);
    expect(tester.widget<CheckboxListTile>(box).value, isFalse, reason: 'consent is never pre-ticked');
    expect(tester.widget<PrimaryPill>(find.widgetWithText(PrimaryPill, 'Choose photo or PDF')).onPressed, isNull);
    await tester.ensureVisible(box);
    await tester.pump();
    await tester.tap(box);
    await tester.pump();
    await tester.ensureVisible(find.widgetWithText(PrimaryPill, 'Choose photo or PDF'));
    await tester.pump();
    await tester.tap(find.widgetWithText(PrimaryPill, 'Choose photo or PDF'));
    await tester.pump(const Duration(seconds: 2));
    final List<String> calls = server.requests.where((http.Request r) => r.method == 'POST').map((http.Request r) => r.url.path).toList();
    expect(calls, containsAllInOrder(<String>['/v1/me/consents', '/v1/me/prescriptions']), reason: 'consent is recorded before the file is sent');
    final http.Request consent = server.requests.firstWhere((http.Request r) => r.url.path == '/v1/me/consents');
    expect(jsonDecode(consent.body), <String, dynamic>{'purpose': 'health_data', 'granted': true});
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('Prescription for Self'), findsOneWidget);
    expect(find.widgetWithText(SecondaryButton, 'Erase'), findsOneWidget, reason: 'erase is as easy to find as upload');
  });

  testWidgets('Healthcare checkout: medicines that need a prescription cannot be placed until one is chosen; the order shows the pharmacist check',
      (WidgetTester tester) async {
    final _Server server = _Server()
      ..extraTabs = <Map<String, dynamic>>[_tab('healthcare', 'Healthcare', 'product')]
      ..rxNeeded = true
      ..consent = true
      ..prescriptions = <Map<String, dynamic>>[<String, dynamic>{'id': 'r1', 'patient_label': 'Mother', 'created_at': '2026-12-01T10:00:00Z'}];
    await _pumpApp(tester, await _services(server), '/product/p1');
    await tester.pump(const Duration(seconds: 1));
    await tester.tap(find.text('Add').first);
    await tester.pump(const Duration(seconds: 1));
    GoRouterHelper(tester.element(find.byType(Scaffold).first)).go('/checkout/s1');
    await tester.pump();
    await tester.pump(const Duration(seconds: 1));
    expect(find.byKey(const ValueKey<String>('rx-step')), findsOneWidget);
    await tester.ensureVisible(find.text('Cash on delivery'));
    await tester.pump();
    await tester.tap(find.text('Cash on delivery'));
    await tester.pump(const Duration(seconds: 1));
    expect(tester.widget<PrimaryPill>(find.byType(PrimaryPill).last).onPressed, isNull, reason: 'no prescription chosen yet');
    await tester.scrollUntilVisible(find.text('Prescription for Mother'), -200, scrollable: find.byType(Scrollable).first);
    await tester.pump();
    await tester.tap(find.text('Prescription for Mother'));
    await tester.pump(const Duration(seconds: 1));
    server.rxStatus = 'pending'; // the server holds the order for the pharmacist once it is placed
    await tester.tap(find.textContaining('Place order'));
    await tester.pump();
    await tester.pump(const Duration(seconds: 5));
    await tester.pump(const Duration(seconds: 1));
    final http.Request place = server.requests.lastWhere((http.Request r) => r.url.path == '/v1/orders' && r.method == 'POST');
    expect((jsonDecode(place.body) as Map<String, dynamic>)['prescription_id'], 'r1');
    await tester.pump(const Duration(seconds: 2));

    GoRouterHelper(tester.element(find.byType(Scaffold).first)).go('/order/ord-1');
    await tester.pump();
    await tester.pump(const Duration(seconds: 1));
    expect(find.byKey(const ValueKey<String>('rx-status')), findsOneWidget);
    expect(find.text('Pharmacist is checking your prescription. Packing starts once it is checked.'), findsOneWidget);
  });

  testWidgets('Legal & Docs: registration number, optional professional, papers uploaded sealed with their kind; the pass lists papers and the signed copy',
      (WidgetTester tester) async {
    final _Server server = _Server()..extraTabs = <Map<String, dynamic>>[_tab('legal_docs', 'Legal & Docs', 'booking')];
    await _pumpApp(tester, await _services(server), '/home');
    await tester.pump(const Duration(seconds: 1));
    final GoRouter router = GoRouter.of(tester.element(find.byType(Scaffold).first));
    router.push('/book/legal_docs');
    await tester.pump();
    await tester.pump(const Duration(seconds: 1));
    expect(find.byType(SecureScreen), findsOneWidget);
    expect(find.text('Reg. no. BAR/MH/1234'), findsOneWidget);
    await tester.tap(find.text('Lex Notary Desk'));
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('Choose a professional (optional)'), findsOneWidget);
    expect(tester.widget<HlChip>(find.widgetWithText(HlChip, 'Anyone free')).selected, isTrue, reason: 'nobody is pre-chosen');
    expect(find.text('Asha · 12 jobs'), findsOneWidget);
    await tester.scrollUntilVisible(find.byKey(const ValueKey<String>('add-paper')), 200, scrollable: find.byType(Scrollable).first);
    await tester.pump();
    await tester.tap(find.byKey(const ValueKey<String>('add-paper')));
    await tester.pump(const Duration(seconds: 1));
    final http.Request up = server.requests.lastWhere((http.Request r) => r.url.path == '/v1/me/booking-documents');
    expect(utf8.decode(up.bodyBytes, allowMalformed: true), contains('affidavit'));
    expect(find.text('Affidavit'), findsWidgets);
    expect(find.textContaining('3 pages'), findsOneWidget, reason: 'the page count is the server\'s');
    await tester.scrollUntilVisible(find.byType(EncryptionNote), 100, scrollable: find.byType(Scrollable).first);
    expect(find.text('Only you and your chosen professional can open this.'), findsOneWidget);

    router.push('/booking/b1');
    await tester.pump();
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('Papers (2)'), findsOneWidget);
    expect(find.text('Signed copy'), findsOneWidget);
  });

  testWidgets('OFF = invisible: Healthcare and Legal & Docs leave no account row, quick action or request, and their links fail plainly',
      (WidgetTester tester) async {
    final _Server server = _Server();
    await _pumpApp(tester, await _services(server), '/account');
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('My prescriptions'), findsNothing);
    final GoRouter router = GoRouter.of(tester.element(find.byType(Scaffold).first));
    for (final String link in <String>['/prescriptions', '/book/legal_docs', '/service/healthcare']) {
      router.push(link);
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 400));
      expect(find.byKey(const ValueKey<String>('not-found')), findsOneWidget, reason: link);
      expect(find.byKey(const ValueKey<String>('health-actions')), findsNothing);
      router.pop();
      await tester.pump(const Duration(milliseconds: 400));
    }
    expect(server.requests.where((http.Request r) => r.url.path.contains('prescription') || r.url.path.startsWith('/v1/bookings')), isEmpty,
        reason: 'nothing of a switched-off service is even asked for');
  });

  // ---------------------------------------------------------------- S6 home services and mobility

  testWidgets('Grooming: at home or at their place, a profile sheet, Book now; the bill names the time and price; pay after the job',
      (WidgetTester tester) async {
    final _Server server = _Server();
    await _pumpApp(tester, await _services(server), '/home');
    await _settle(tester);
    final GoRouter router = GoRouter.of(tester.element(find.byType(Scaffold).first));
    router.push('/book/grooming');
    await tester.pump();
    await _settle(tester);
    expect(find.byKey(const ValueKey<String>('book-place')), findsOneWidget, reason: 'the salon works at home and at its place');
    expect(find.text('Glow Salon'), findsWidgets);
    await tester.tap(find.widgetWithText(SecondaryButton, 'View profile'));
    await _settle(tester);
    expect(find.text('Beard trim at salon'), findsWidgets, reason: 'the profile lists every service');
    await tester.tapAt(const Offset(20, 40));
    await _settle(tester);
    await tester.tap(find.widgetWithText(SecondaryButton, 'Book now').first);
    await _settle(tester);
    expect(find.widgetWithText(SecondaryButton, 'Chosen'), findsOneWidget);
    expect(find.widgetWithText(CheckboxListTile, 'Beard trim at salon'), findsNothing, reason: 'a salon-only service is not offered at home');
    await tester.tap(find.text('At their place'));
    await _settle(tester);
    final Finder beard = find.widgetWithText(CheckboxListTile, 'Beard trim at salon');
    expect(beard, findsOneWidget);
    expect(tester.widget<CheckboxListTile>(beard).value, isFalse, reason: 'nothing is ticked for you');
    await tester.tap(beard);
    await _settle(tester);
    await tester.scrollUntilVisible(find.byType(TimeChips), 200, scrollable: find.byType(Scrollable).first);
    final TimeChips times = tester.widget<TimeChips>(find.byType(TimeChips));
    times.onSelected(times.slots.first);
    await _settle(tester);
    final http.Request quote = server.requests.lastWhere((http.Request r) => r.url.path == '/v1/bookings/quote');
    final Map<String, dynamic> q = jsonDecode(quote.body) as Map<String, dynamic>;
    expect(q['at_store'], isTrue);
    expect(q['items'], <Map<String, dynamic>>[<String, dynamic>{'service_item_id': 'i2', 'qty': 1}]);
    expect(q.containsKey('preferred_pro_id'), isFalse, reason: 'no professional is pre-chosen');
    await tester.scrollUntilVisible(find.byKey(const ValueKey<String>('pay-after-job')), 200, scrollable: find.byType(Scrollable).first);
    expect(find.byKey(const ValueKey<String>('pay-after-job')), findsOneWidget);
    await tester.scrollUntilVisible(find.text('Cash on delivery'), -200, scrollable: find.byType(Scrollable).first);
    await tester.tap(find.text('Cash on delivery'));
    await _settle(tester);
    expect(find.textContaining('Book for '), findsOneWidget);
    expect(find.textContaining('₹299'), findsWidgets);
  });

  testWidgets('Pet Care: a pet is chosen before the time; the profile stays on the phone and goes with the booking as a note',
      (WidgetTester tester) async {
    final _Server server = _Server()..extraTabs = <Map<String, dynamic>>[_tab('pet_care', 'Pet Care', 'service')];
    final HlServices services = await _services(server);
    await _pumpApp(tester, services, '/home');
    await _settle(tester);
    final GoRouter router = GoRouter.of(tester.element(find.byType(Scaffold).first));
    router.push('/book/pet_care');
    await tester.pump();
    await _settle(tester);
    await tester.tap(find.widgetWithText(SecondaryButton, 'Book now'));
    await _settle(tester);
    expect(find.text('Services and extras'), findsOneWidget);
    expect(find.text('Extras are optional. Nothing is ticked for you.'), findsOneWidget);
    for (final CheckboxListTile c in tester.widgetList<CheckboxListTile>(find.byType(CheckboxListTile))) {
      expect(c.value, isFalse);
    }
    await tester.tap(find.widgetWithText(CheckboxListTile, 'Bath and dry'));
    await _settle(tester);
    expect(find.text('Which pet'), findsOneWidget);
    expect(find.byType(DateStrip), findsNothing, reason: 'the time comes after the pet');
    await tester.scrollUntilVisible(find.byKey(const ValueKey<String>('add-pet')), 200, scrollable: find.byType(Scrollable).first);
    await tester.tap(find.byKey(const ValueKey<String>('add-pet')));
    await _settle(tester);
    await tester.enterText(find.byKey(const ValueKey<String>('pet-name')), 'Bruno');
    await tester.tap(find.text('Dog').last);
    await tester.enterText(find.byKey(const ValueKey<String>('pet-weight')), '12');
    await tester.pump();
    await tester.tap(find.text('Save pet'));
    await _settle(tester);
    expect(find.textContaining('Bruno'), findsWidgets);
    expect(await services.cache.read('customer.pets.v1'), contains('Bruno'), reason: 'saved on this phone');
    await tester.scrollUntilVisible(find.byType(TimeChips), 200, scrollable: find.byType(Scrollable).first);
    final TimeChips times = tester.widget<TimeChips>(find.byType(TimeChips));
    times.onSelected(times.slots.first);
    await _settle(tester);
    final http.Request quote = server.requests.lastWhere((http.Request r) => r.url.path == '/v1/bookings/quote');
    expect((jsonDecode(quote.body) as Map<String, dynamic>)['instructions'], 'Pet: Bruno (dog, 12 kg)');
  });

  testWidgets('Booking pass: a proposed extra asks with equal Decline and Approve; before and after photos; a guarantee claim', (WidgetTester tester) async {
    final _Server server = _Server();
    await _pumpApp(tester, await _services(server), '/booking/b2');
    await _settle(tester);
    await _settle(tester);
    final Finder decline = find.widgetWithText(SecondaryButton, 'Decline');
    final Finder approve = find.widgetWithText(SecondaryButton, 'Approve');
    expect(decline, findsWidgets, reason: 'the sheet and the line both ask');
    expect(tester.getSize(decline.last).width, closeTo(tester.getSize(approve.last).width, 1), reason: 'two equal choices');
    await tester.tap(approve.last);
    await _settle(tester);
    final http.Request extra = server.requests.lastWhere((http.Request r) => r.url.path == '/v1/bookings/b2/extras/2');
    expect(jsonDecode(extra.body), <String, dynamic>{'approve': true});
    final List<String> photos = server.requests.where((http.Request r) => r.url.path == '/v1/bookings/b2/photo').map((http.Request r) => r.url.queryParameters['photo_id']!).toList();
    expect(photos, containsAll(<String>['ph1', 'ph2']));

    server.bookingStatus = 'delivered';
    final GoRouter router = GoRouter.of(tester.element(find.byType(Scaffold).first));
    router.go('/orders');
    await _settle(tester);
    router.push('/booking/b2');
    await tester.pump();
    await _settle(tester);
    await tester.scrollUntilVisible(find.byKey(const ValueKey<String>('raise-claim')), 200, scrollable: find.byType(Scrollable).first);
    await tester.tap(find.byKey(const ValueKey<String>('raise-claim')));
    await _settle(tester);
    await tester.enterText(find.byKey(const ValueKey<String>('claim-note')), 'The colour faded in a week');
    await tester.pump();
    await tester.tap(find.text('Send claim'));
    await _settle(tester);
    final http.Request claim = server.requests.lastWhere((http.Request r) => r.url.path == '/v1/bookings/b2/claims');
    expect((jsonDecode(claim.body) as Map<String, dynamic>)['note'], 'The colour faded in a week');
    expect(find.textContaining('Claim sent.'), findsOneWidget);
    await tester.pump(const Duration(seconds: 4));
  });

  testWidgets('Transport: vehicles from the server, helpers only when asked, stops in order; the price request carries them', (WidgetTester tester) async {
    final _Server server = _Server()..extraTabs = <Map<String, dynamic>>[_tab('transport', 'Transport & Shifting', 'service')];
    await _pumpApp(tester, await _services(server), '/home');
    await _settle(tester);
    final GoRouter router = GoRouter.of(tester.element(find.byType(Scaffold).first));
    router.push('/parcel/transport');
    await tester.pump();
    await _settle(tester);
    final http.Request options = server.requests.lastWhere((http.Request r) => r.url.path == '/v1/parcels/options');
    expect(options.url.queryParameters['service'], 'transport');
    await tester.tap(find.textContaining('Kothrud').first);
    await tester.pump(const Duration(milliseconds: 300));
    await tester.tap(find.byKey(const ValueKey<String>('add-stop')));
    await tester.pump(const Duration(milliseconds: 300));
    expect(find.byKey(const ValueKey<String>('stop-0')), findsOneWidget);
    await tester.tap(find.descendant(of: find.byKey(const ValueKey<String>('stop-0')), matching: find.textContaining('Baner')));
    await tester.pump(const Duration(milliseconds: 300));
    await tester.scrollUntilVisible(find.byKey(const ValueKey<String>('vehicle-mini_truck')), 200, scrollable: find.byType(Scrollable).first);
    await tester.tap(find.textContaining('Aundh').last);
    await tester.pump(const Duration(milliseconds: 300));
    expect(find.byKey(const ValueKey<String>('vehicle-three_wheeler')), findsOneWidget);
    expect(find.text('Up to 750 kg'), findsWidgets);
    await tester.tap(find.byKey(const ValueKey<String>('vehicle-mini_truck')));
    await tester.pump(const Duration(milliseconds: 300));
    final Finder helpers = find.byKey(const ValueKey<String>('helpers'));
    await tester.scrollUntilVisible(helpers, 200, scrollable: find.byType(Scrollable).first);
    expect(tester.widget<SegmentTabs>(helpers).index, 0, reason: 'no helper is added for you');
    await tester.tap(find.descendant(of: helpers, matching: find.text('1')));
    await tester.pump(const Duration(milliseconds: 300));
    await tester.scrollUntilVisible(find.byKey(const ValueKey<String>('banned-goods')), 200, scrollable: find.byType(Scrollable).first);
    await tester.enterText(find.byKey(const ValueKey<String>('parcel-contents')), 'Sofa and boxes');
    await tester.tap(find.byKey(const ValueKey<String>('banned-goods')));
    await _settle(tester);
    final http.Request quote = server.requests.lastWhere((http.Request r) => r.url.path == '/v1/parcels/quote');
    final Map<String, dynamic> q = jsonDecode(quote.body) as Map<String, dynamic>;
    expect(q['vehicle'], 'mini_truck');
    expect(q['helpers'], 1);
    expect(q['pickup_address_id'], 'addr-1');
    expect(q['drop_address_id'], 'addr-3');
    expect(q['stops'], <Map<String, dynamic>>[<String, dynamic>{'address_id': 'addr-2', 'kind': 'drop'}]);
    expect(q['banned_goods_confirmed'], isTrue);
  });

  testWidgets('Scrap: verified-scale dealer, nothing pre-chosen, a "you may get" range, a photo, then the pass', (WidgetTester tester) async {
    final _Server server = _Server()..extraTabs = <Map<String, dynamic>>[_tab('scrap', 'Scrap & Junk', 'service')];
    await _pumpApp(tester, await _services(server), '/home');
    await _settle(tester);
    final GoRouter router = GoRouter.of(tester.element(find.byType(Scaffold).first));
    router.push('/scrap');
    await tester.pump();
    await _settle(tester);
    expect(find.text('Weighing scale verified (Legal Metrology)'), findsOneWidget);
    expect(find.textContaining('Certificate valid till'), findsOneWidget);
    expect(find.text('Authorised e-waste recycler'), findsOneWidget);
    expect(find.text('All 4 rates'), findsOneWidget);
    await tester.tap(find.text('Kabadi Point'));
    await tester.pump(const Duration(milliseconds: 300));
    for (final HlChip c in tester.widgetList<HlChip>(find.byType(HlChip))) {
      expect(c.selected, isFalse, reason: '${c.label} is pre-chosen');
    }
    await tester.tap(find.textContaining('Newspaper ·'));
    await tester.pump(const Duration(milliseconds: 300));
    await tester.scrollUntilVisible(find.text('10–25 kg'), 200, scrollable: find.byType(Scrollable).first);
    await tester.tap(find.text('10–25 kg'));
    await _settle(tester);
    final http.Request est = server.requests.lastWhere((http.Request r) => r.url.path == '/v1/scrap/estimate');
    expect(jsonDecode(est.body), <String, dynamic>{'store_id': 'sd1', 'address_id': 'addr-1', 'materials': <String>['paper'], 'weight_band': '10_25'});
    expect(find.byKey(const ValueKey<String>('scrap-estimate')), findsOneWidget);
    expect(find.text('You may get ₹120–₹300'), findsOneWidget);
    await tester.scrollUntilVisible(find.byKey(const ValueKey<String>('add-photo')), 200, scrollable: find.byType(Scrollable).first);
    await tester.tap(find.byKey(const ValueKey<String>('add-photo')));
    await _settle(tester);
    expect(server.requests.where((http.Request r) => r.url.path == '/v1/media' && r.method == 'POST'), hasLength(1));
    final DateStrip strip = tester.widget<DateStrip>(find.byType(DateStrip));
    strip.onSelected(DateUtils.dateOnly(DateTime.now()).add(const Duration(days: 1)));
    await tester.pump(const Duration(milliseconds: 300));
    final String nine = formatTime(DateTime(2000, 1, 1, 9));
    await tester.scrollUntilVisible(find.textContaining(nine), 200, scrollable: find.byType(Scrollable).first);
    await tester.tap(find.textContaining(nine).first);
    await tester.pump(const Duration(milliseconds: 300));
    await tester.tap(find.widgetWithText(PrimaryPill, 'Book pickup'));
    await tester.pump();
    await _settle(tester);
    final http.Request book = server.requests.lastWhere((http.Request r) => r.url.path == '/v1/scrap/pickups' && r.method == 'POST');
    final Map<String, dynamic> b = jsonDecode(book.body) as Map<String, dynamic>;
    expect(book.headers['Idempotency-Key'], isNotEmpty);
    expect(b['materials'], <String>['paper']);
    expect(b['weight_band'], '10_25');
    expect(b['photo_ids'], <String>['ph9']);
    expect(b['payout_method'], 'cash');
    await _settle(tester);
    expect(find.text('Scrap pickup'), findsWidgets, reason: 'the pass opens after booking');
  });

  testWidgets('Scrap pass: the weighed bill asks once; "Ask to re-weigh" sends the re-weigh, never an approval', (WidgetTester tester) async {
    final String now = DateTime.now().toUtc().toIso8601String();
    final _Server server = _Server()
      ..scrap = <String, dynamic>{
        'order_id': 'sp1', 'status': 'started', 'store_name': 'Kabadi Point', 'code': 'S1', 'weighed_at': now, 'value_paise': 21600,
        'materials': <String>['paper'], 'estimate_min_paise': 12000, 'estimate_max_paise': 30000,
        'rates': <Map<String, dynamic>>[<String, dynamic>{'material': 'paper', 'name': 'Newspaper', 'unit': 'kg', 'rate_paise': 1200}],
        'lines': <Map<String, dynamic>>[
          <String, dynamic>{'name': 'Newspaper', 'unit': 'kg', 'quantity': 18000, 'rate_paise': 1200, 'amount_paise': 21600, 'scale_photo_id': 'sc1'},
        ],
      };
    await _pumpApp(tester, await _services(server), '/scrap/pickup/sp1');
    await _settle(tester);
    await _settle(tester);
    expect(find.byKey(const ValueKey<String>('scrap-weighing')), findsNWidgets(2), reason: 'on the pass and in the sheet that asks');
    expect(find.text('You said: Newspaper'), findsOneWidget);
    expect(server.requests.any((http.Request r) => r.url.path == '/v1/scrap/pickups/sp1/photos/sc1'), isTrue, reason: 'the scale photo is shown');
    final Finder reweigh = find.widgetWithText(SecondaryButton, 'Ask to re-weigh');
    final Finder approve = find.widgetWithText(SecondaryButton, 'Approve');
    expect(tester.getSize(reweigh.last).width, closeTo(tester.getSize(approve.last).width, 1), reason: 'two equal choices');
    await tester.tap(reweigh.last);
    await _settle(tester);
    final http.Request sent = server.requests.lastWhere((http.Request r) => r.url.path == '/v1/scrap/pickups/sp1/approve');
    expect(jsonDecode(sent.body), <String, dynamic>{'approve': false, 'reweigh': true});
    await tester.scrollUntilVisible(find.byKey(const ValueKey<String>('reweigh-asked')), 200, scrollable: find.byType(Scrollable).first);
    expect(find.byKey(const ValueKey<String>('reweigh-asked')), findsOneWidget);
  });

  testWidgets('Scrap pass: "No, raise dispute" raises a dispute and never marks the money received', (WidgetTester tester) async {
    final String now = DateTime.now().toUtc().toIso8601String();
    final _Server server = _Server()
      ..scrap = <String, dynamic>{
        'order_id': 'sp1', 'status': 'started', 'store_name': 'Kabadi Point', 'code': 'S1', 'weighed_at': now, 'approved_at': now, 'paid_at': now,
        'value_paise': 21600, 'payout_method': 'upi', 'payout_to': 'ravi@upi', 'lines': <Object>[],
      };
    await _pumpApp(tester, await _services(server), '/scrap/pickup/sp1');
    await _settle(tester);
    await tester.scrollUntilVisible(find.byKey(const ValueKey<String>('money-received')), 200, scrollable: find.byType(Scrollable).first);
    expect(find.text('The dealer says they paid to ravi@upi.'), findsOneWidget);
    final Finder no = find.widgetWithText(SecondaryButton, 'No, raise dispute');
    final Finder yes = find.widgetWithText(SecondaryButton, 'Yes, received');
    expect(tester.getSize(no).width, closeTo(tester.getSize(yes).width, 1));
    await tester.ensureVisible(no);
    await tester.pump();
    await tester.tap(no);
    await _settle(tester);
    expect(tester.widget<PrimaryPill>(find.widgetWithText(PrimaryPill, 'Raise dispute')).onPressed, isNull, reason: 'say what went wrong first');
    await tester.enterText(find.byKey(const ValueKey<String>('dispute-note')), 'Nothing came to my UPI');
    await tester.pump();
    await tester.tap(find.widgetWithText(PrimaryPill, 'Raise dispute'));
    await _settle(tester);
    final http.Request dispute = server.requests.lastWhere((http.Request r) => r.url.path == '/v1/scrap/pickups/sp1/dispute');
    expect(jsonDecode(dispute.body), <String, dynamic>{'note': 'Nothing came to my UPI', 'photo_ids': <String>[]});
    expect(server.requests.where((http.Request r) => r.url.path == '/v1/scrap/pickups/sp1/received'), isEmpty);
    await tester.scrollUntilVisible(find.byKey(const ValueKey<String>('scrap-disputed')), 200, scrollable: find.byType(Scrollable).first);
    expect(find.byKey(const ValueKey<String>('scrap-disputed')), findsOneWidget);
    expect(find.byKey(const ValueKey<String>('money-received')), findsNothing);
  });

  testWidgets('OFF = invisible: Grooming, Repairs, Pet Care, Transport and Scrap (and the removed Cabs) leave no tile, text or request; links fail plainly',
      (WidgetTester tester) async {
    final _Server server = _Server()..off = <String>{'grooming'};
    await _pumpApp(tester, await _services(server), '/home');
    await _settle(tester);
    for (final String name in <String>['Grooming', 'Repairs', 'Pet Care', 'Transport', 'Scrap', 'Cabs']) {
      expect(find.textContaining(name), findsNothing, reason: '$name leaked on Home');
    }
    final GoRouter router = GoRouter.of(tester.element(find.byType(Scaffold).first));
    for (final String link in <String>['/book/grooming', '/book/repairs', '/book/pet_care', '/parcel/transport', '/scrap', '/directory/cabs', '/service/cabs']) {
      router.push(link);
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 400));
      expect(find.byKey(const ValueKey<String>('not-found')), findsOneWidget, reason: '$link did not fail plainly');
      expect(find.textContaining('off'), findsNothing, reason: 'the page never says a service is switched off');
      router.pop();
      await tester.pump(const Duration(milliseconds: 400));
    }
    expect(
        server.requests.where((http.Request r) => <String>['/v1/bookings', '/v1/parcels', '/v1/scrap', '/v1/directory', '/v1/rides'].any(r.url.path.startsWith)),
        isEmpty,
        reason: 'nothing of a switched-off service is even asked for');
  });
}
