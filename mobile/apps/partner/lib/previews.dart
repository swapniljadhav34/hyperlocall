// Widget previews for HyperLocall Partner app screens.

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:hl_kit/hl_kit.dart';

import 'l10n/partner_texts.dart';
import 'screens/more.dart';
import 'screens/orders.dart';
import 'screens/start.dart';
import 'screens/stock.dart';
import 'screens/today.dart';
import 'state.dart';

const Map<String, dynamic> _sampleMe = <String, dynamic>{
  'partner_id': 'partner-1',
  'store_id': 'store-1',
  'business_name': 'Sahyadri Foods LLP',
  'store_name': 'Sahyadri Dairy & Kirana',
  'partner_status': 'approved',
  'store_status': 'live',
  'role': 'owner',
  'places': <Map<String, dynamic>>[],
  'drafts': <Map<String, dynamic>>[],
  'permissions': <String, dynamic>{},
};

const Map<String, dynamic> _sampleStore = <String, dynamic>{
  'id': 'store-1',
  'name': 'Sahyadri Dairy & Kirana',
  'open': true,
  'can_sell': true,
  'busy_until': '',
};

const List<Map<String, dynamic>> _sampleBoard = <Map<String, dynamic>>[
  <String, dynamic>{
    'id': 'ord-201',
    'order_number': 'HL-4825',
    'status': 'placed',
    'customer_name': 'Aarav K.',
    'item_count': 4,
    'total_paise': 42000,
    'created_at': '2026-12-15T15:10:00Z',
  },
  <String, dynamic>{
    'id': 'ord-200',
    'order_number': 'HL-4821',
    'status': 'packing',
    'customer_name': 'Meera S.',
    'item_count': 3,
    'total_paise': 26800,
    'created_at': '2026-12-15T14:20:00Z',
  },
];

const List<Map<String, dynamic>> _sampleStock = <Map<String, dynamic>>[
  <String, dynamic>{
    'id': 'stk-1',
    'product_name': 'Fresh Gir Cow Milk',
    'unit_label': '1 L pouch',
    'qty': 28,
    'low_threshold': 10,
    'price_paise': 7400,
  },
  <String, dynamic>{
    'id': 'stk-2',
    'product_name': 'Organic Alphonso Mango',
    'unit_label': '1 kg box',
    'qty': 4,
    'low_threshold': 8,
    'price_paise': 48000,
  },
];

Widget _partnerWrap(Widget child, {bool signedIn = true}) {
  final HlServices services = previewServices(
    HlApp.partner,
    signedIn: signedIn,
    role: 'owner',
    routes: const <String, Object?>{
      '/v1/partner/stock': <String, dynamic>{'stock': _sampleStock},
    },
  );
  services.strings.register(partnerTexts);
  return ProviderScope(
    overrides: [
      servicesProvider.overrideWithValue(services),
      meProvider.overrideWith((Ref ref) async => _sampleMe),
      storeProvider.overrideWith((Ref ref) async => _sampleStore),
      boardProvider.overrideWith((Ref ref) async => _sampleBoard),
      myServicesProvider.overrideWith((Ref ref) async => const <Map<String, dynamic>>[
            <String, dynamic>{'key': 'essentials', 'sold_as': 'goods', 'name_en': 'Essentials'},
            <String, dynamic>{'key': 'scrap', 'sold_as': 'logistics', 'name_en': 'Scrap'},
          ]),
      creditsProvider.overrideWith((Ref ref) async => const <String, dynamic>{'balance_paise': 250000, 'dues_paise': 0}),
      posDayProvider.overrideWith((Ref ref) async => const <String, dynamic>{
            'by_method': <String, dynamic>{
              'upi': <String, dynamic>{'total_paise': 185000},
              'cash': <String, dynamic>{'total_paise': 94000},
            },
          }),
      refundsProvider.overrideWith((Ref ref) async => const <Map<String, dynamic>>[]),
      returnsProvider.overrideWith((Ref ref) async => const <Map<String, dynamic>>[]),
      depositsProvider.overrideWith((Ref ref) async => const <Map<String, dynamic>>[]),
      bookingsProvider.overrideWith((Ref ref) async => const <Map<String, dynamic>>[]),
      scrapPickupsProvider.overrideWith((Ref ref) async => const <Map<String, dynamic>>[]),
    ],
    child: child,
  );
}

/// previewPartnerSignIn previews [PartnerSignIn].
@HlPhonePreview(name: 'Sign In', group: 'Partner')
Widget previewPartnerSignIn() => _partnerWrap(const PartnerSignIn(), signedIn: false);

/// previewPartnerToday previews [TodayScreen].
@HlPhonePreview(name: 'Today', group: 'Partner')
Widget previewPartnerToday() => _partnerWrap(const TodayScreen());

/// previewPartnerOrders previews [OrdersScreen].
@HlPhonePreview(name: 'Orders Board', group: 'Partner')
Widget previewPartnerOrders() => _partnerWrap(const OrdersScreen());

/// previewPartnerStock previews [StockScreen].
@HlPhonePreview(name: 'Stock', group: 'Partner')
Widget previewPartnerStock() => _partnerWrap(const StockScreen());

/// previewPartnerMore previews [MoreScreen].
@HlPhonePreview(name: 'More Tools', group: 'Partner')
Widget previewPartnerMore() => _partnerWrap(const MoreScreen());
