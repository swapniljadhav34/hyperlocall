// Widget previews for every screen in the HyperLocall Customer app.

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import 'l10n/customer_texts.dart';
import 'screens/account.dart';
import 'screens/basket.dart';
import 'screens/bookings.dart';
import 'screens/browse.dart';
import 'screens/checkout.dart';
import 'screens/directory.dart';
import 'screens/health.dart';
import 'screens/home.dart';
import 'screens/logistics.dart';
import 'screens/orders.dart';
import 'screens/printing.dart';
import 'screens/product.dart';
import 'screens/refunds.dart';
import 'screens/start.dart';
import 'screens/tracking.dart';
import 'screens/wishlist.dart';
import 'state.dart';

const Place _samplePlace = Place(
  lat: 18.5074,
  lng: 73.8077,
  label: 'Kothrud',
  detail: 'Paud Road, Kothrud, Pune',
  addressId: 'addr-1',
);

const CategoryInfo _sampleCategory = CategoryInfo(
  id: 1,
  serviceKey: 'essentials',
  key: 'dairy',
  name: Localised(<String, String>{'en': 'Dairy & Bread'}),
  layout: 'aisle',
  salesMode: 'product_wise',
  returnWindowHours: 24,
  returnCondition: 'damaged_or_expired',
  razorpayEnabled: false,
  codEnabled: true,
  prescriptionRequired: false,
  specTemplate: '',
  parentId: null,
);

const Experience _sampleExperience = Experience(
  served: true,
  cityId: 1,
  minAppVersion: '0.1.0',
  support: <String, dynamic>{},
  textsVersion: 1,
  flags: <String, bool>{},
  tabs: <ServiceTab>[
    ServiceTab(
      key: 'essentials',
      title: Localised(<String, String>{'en': 'Essentials'}),
      accentColor: '#2E9D5B',
      soldAs: 'goods',
      icon: null,
      testing: false,
      categories: <CategoryInfo>[_sampleCategory],
      banners: <HlBanner>[],
    ),
    ServiceTab(
      key: 'electronics',
      title: Localised(<String, String>{'en': 'Electronics'}),
      accentColor: '#4F46E5',
      soldAs: 'goods',
      icon: null,
      testing: false,
      categories: <CategoryInfo>[],
      banners: <HlBanner>[],
    ),
    ServiceTab(
      key: 'fashion',
      title: Localised(<String, String>{'en': 'Fashion'}),
      accentColor: '#C2417A',
      soldAs: 'goods',
      icon: null,
      testing: false,
      categories: <CategoryInfo>[],
      banners: <HlBanner>[],
    ),
    ServiceTab(
      key: 'parcel',
      title: Localised(<String, String>{'en': 'Parcel'}),
      accentColor: '#F4741C',
      soldAs: 'logistics',
      icon: null,
      testing: false,
      categories: <CategoryInfo>[],
      banners: <HlBanner>[],
    ),
    ServiceTab(
      key: 'printing',
      title: Localised(<String, String>{'en': 'Printing'}),
      accentColor: '#0E7490',
      soldAs: 'goods',
      icon: null,
      testing: true,
      categories: <CategoryInfo>[],
      banners: <HlBanner>[],
    ),
    ServiceTab(
      key: 'repairs',
      title: Localised(<String, String>{'en': 'Repairs'}),
      accentColor: '#2563EB',
      soldAs: 'booking',
      icon: null,
      testing: false,
      categories: <CategoryInfo>[],
      banners: <HlBanner>[],
    ),
    ServiceTab(
      key: 'healthcare',
      title: Localised(<String, String>{'en': 'Healthcare'}),
      accentColor: '#0F766E',
      soldAs: 'goods',
      icon: null,
      testing: false,
      categories: <CategoryInfo>[],
      banners: <HlBanner>[],
    ),
    ServiceTab(
      key: 'scrap',
      title: Localised(<String, String>{'en': 'Scrap'}),
      accentColor: '#57534E',
      soldAs: 'logistics',
      icon: null,
      testing: false,
      categories: <CategoryInfo>[],
      banners: <HlBanner>[],
    ),
    ServiceTab(
      key: 'food',
      title: Localised(<String, String>{'en': 'Food Nearby'}),
      accentColor: '#EA580C',
      soldAs: 'goods',
      mode: 'directory_lead_gen',
      icon: null,
      testing: false,
      categories: <CategoryInfo>[],
      banners: <HlBanner>[],
    ),
    ServiceTab(
      key: 'community',
      title: Localised(<String, String>{'en': 'Community'}),
      accentColor: '#7C3AED',
      soldAs: 'booking',
      icon: null,
      testing: false,
      categories: <CategoryInfo>[],
      banners: <HlBanner>[],
    ),
  ],
);

const Map<String, dynamic> _sampleOfferJson = <String, dynamic>{
  'offer_id': 'offer-1',
  'store_id': 'store-1',
  'store_name': 'Sahyadri Dairy & Kirana',
  'seller_name': 'Sahyadri Foods LLP',
  'price_paise': 7400,
  'mrp_paise': 8000,
  'discount_bp': 750,
  'condition': 'new',
  'grade': '',
  'grade_meaning': '',
  'max_per_order': 6,
  'in_stock': true,
  'only_left': 4,
  'distance_m': 450,
};

const Map<String, dynamic> _sampleProductCardJson = <String, dynamic>{
  'product_id': 'prod-1',
  'name': 'Fresh Gir Cow Milk',
  'brand': 'Sahyadri',
  'unit_label': '1 L pouch',
  'image_ids': <String>[],
  'best_offer': _sampleOfferJson,
  'sellers': 2,
};

const List<BasketLine> _sampleBasket = <BasketLine>[
  BasketLine(
    offerId: 'offer-1',
    productId: 'prod-1',
    name: 'Fresh Gir Cow Milk',
    unitLabel: '1 L pouch',
    storeId: 'store-1',
    storeName: 'Sahyadri Dairy & Kirana',
    sellerName: 'Sahyadri Foods LLP',
    pricePaise: 7400,
    qty: 2,
    maxPerOrder: 6,
  ),
  BasketLine(
    offerId: 'offer-2',
    productId: 'prod-2',
    name: 'Sourdough Loaf',
    unitLabel: '400 g',
    storeId: 'store-1',
    storeName: 'Sahyadri Dairy & Kirana',
    sellerName: 'Sahyadri Foods LLP',
    pricePaise: 12000,
    qty: 1,
    maxPerOrder: 4,
  ),
];

const List<Map<String, dynamic>> _sampleOrders = <Map<String, dynamic>>[
  <String, dynamic>{
    'id': 'ord-101',
    'code': 'HL-4821',
    'order_number': 'HL-4821',
    'status': 'picked_up',
    'store_name': 'Sahyadri Dairy & Kirana',
    'seller_name': 'Sahyadri Foods LLP',
    'payment_method': 'upi_store',
    'payment_status': 'pending',
    'total_paise': 26800,
    'item_count': 3,
    'created_at': '2026-12-15T14:20:00Z',
  },
  <String, dynamic>{
    'id': 'ord-100',
    'code': 'HL-4790',
    'order_number': 'HL-4790',
    'status': 'delivered',
    'store_name': 'Kothrud Electronics Hub',
    'seller_name': 'Kothrud Tech Pvt Ltd',
    'payment_method': 'cash',
    'payment_status': 'paid',
    'total_paise': 149900,
    'item_count': 1,
    'created_at': '2026-12-13T11:10:00Z',
  },
];

const Map<String, Object?> _customerRoutes = <String, Object?>{
  '/v1/me': <String, dynamic>{
    'profile': <String, dynamic>{'name': 'Aarav Kulkarni', 'phone': '+919876543210'},
  },
  '/v1/tabs/essentials/feed': <String, dynamic>{
    'stores': <Map<String, dynamic>>[
      <String, dynamic>{
        'store_id': 'store-1',
        'name': 'Sahyadri Dairy & Kirana',
        'seller_name': 'Sahyadri Foods LLP',
        'rating_x100': 480,
        'distance_m': 450,
        'hero': <String, dynamic>{'headline': 'Morning milk & daily staples in 20 min'},
      },
    ],
  },
  '/v1/tabs/community/feed': <String, dynamic>{'stores': <Map<String, dynamic>>[]},
  '/v1/search': <String, dynamic>{
    'products': <Map<String, dynamic>>[_sampleProductCardJson],
    'also_searched': <String>['Curd', 'Brown Bread', 'Paneer'],
  },
  '/v1/stores/store-1': <String, dynamic>{
    'store': <String, dynamic>{
      'id': 'store-1',
      'name': 'Sahyadri Dairy & Kirana',
      'open_now': true,
      'rating_avg_x100': 480,
      'rating_count': 142,
      'description': 'Fresh dairy, artisanal bread, and neighbourhood groceries.',
      'takes_scheduled': true,
    },
    'seller': <String, dynamic>{
      'name': 'Sahyadri Foods LLP',
      'address': 'Shop 4, Paud Road, Kothrud, Pune 411038',
      'gstin': '27AABCS1234F1Z5',
    },
    'licences': <Map<String, dynamic>>[
      <String, dynamic>{'kind': 'fssai', 'number': '11524035000912'},
    ],
  },
  '/v1/stores/store-1/products': <String, dynamic>{
    'products': <Map<String, dynamic>>[_sampleProductCardJson],
  },
  '/v1/categories/1/products': <String, dynamic>{
    'category': <String, dynamic>{
      'id': 1,
      'service_key': 'essentials',
      'key': 'dairy',
      'name_en': 'Dairy & Bread',
      'config': <String, dynamic>{'layout': 'aisle', 'sales_mode': 'product_wise', 'return_window_hours': 24},
    },
    'stores': <Map<String, dynamic>>[
      <String, dynamic>{'store_id': 'store-1', 'store_name': 'Sahyadri Dairy & Kirana'},
    ],
    'products': <Map<String, dynamic>>[_sampleProductCardJson],
  },
  '/v1/products/prod-1': <String, dynamic>{
    'product': <String, dynamic>{
      'id': 'prod-1',
      'name': 'Fresh Gir Cow Milk',
      'brand': 'Sahyadri',
      'unit_label': '1 L pouch',
      'description': 'Farm-fresh A2 Gir cow milk delivered every morning.',
      'image_ids': <String>[],
    },
    'category': <String, dynamic>{
      'id': 1,
      'service_key': 'essentials',
      'layout': 'aisle',
      'return_window_hours': 24,
      'return_condition': 'damaged_or_expired',
    },
    'offers': <Map<String, dynamic>>[_sampleOfferJson],
    'specs': <Map<String, dynamic>>[
      <String, dynamic>{'label': 'Pack', 'value': '1 L', 'key_card': true},
      <String, dynamic>{'label': 'Shelf life', 'value': '48 hrs', 'key_card': true},
    ],
    'variants': <Map<String, dynamic>>[],
    'licences': <Map<String, dynamic>>[],
  },
  '/v1/products/print-1': <String, dynamic>{
    'product': <String, dynamic>{
      'id': 'print-1',
      'name': 'A4 Black & White Print',
      'brand': 'Kothrud Copy Centre',
      'unit_label': 'per page',
      'image_ids': <String>[],
    },
    'category': <String, dynamic>{
      'id': 20,
      'service_key': 'printing',
      'layout': 'aisle',
      'return_window_hours': 0,
    },
    'offers': <Map<String, dynamic>>[
      <String, dynamic>{
        'offer_id': 'print-offer-1',
        'store_id': 'store-print',
        'store_name': 'Kothrud Copy Centre',
        'seller_name': 'Kothrud Print Works',
        'price_paise': 300,
        'mrp_paise': 300,
        'discount_bp': 0,
        'in_stock': true,
        'max_per_order': 500,
        'distance_m': 320,
      },
    ],
    'specs': <Map<String, dynamic>>[],
    'variants': <Map<String, dynamic>>[],
  },
  '/v1/cart/quote': <String, dynamic>{
    'payment_methods': <String>['upi_store', 'cash'],
    'tiers': <Map<String, dynamic>>[
      <String, dynamic>{'tier': 'express', 'label': 'Express (20 min)', 'eta_minutes': 20, 'fee_paise': 1500},
    ],
    'bill': <String, dynamic>{
      'lines': <Map<String, dynamic>>[],
      'fees': <Map<String, dynamic>>[
        <String, dynamic>{'type': 'delivery', 'label': 'Delivery fee', 'amount_paise': 1500, 'original_paise': 2500, 'waived_reason': 'Local saver', 'paid_to': 'pilot'},
      ],
      'taxes': <Map<String, dynamic>>[],
      'item_total_paise': 26800,
      'mrp_total_paise': 28000,
      'discount_paise': 0,
      'tax_paise': 0,
      'tip_paise': 0,
      'rounding_paise': 0,
      'total_paise': 28300,
      'savings_paise': 2200,
      'coins_paise': 0,
      'previous_dues_paise': 0,
      'store_total_paise': 26800,
      'pilot_at_door_paise': 1500,
      'coupon_code': '',
    },
  },
  '/v1/orders/ord-101': <String, dynamic>{
    'order': <String, dynamic>{
      'id': 'ord-101',
      'code': 'HL-4821',
      'status': 'picked_up',
      'kind': 'goods',
      'store_name': 'Sahyadri Dairy & Kirana',
      'seller_name': 'Sahyadri Foods LLP',
      'payment_method': 'upi_store',
      'payment_status': 'pending',
      'delivery_code': '4928',
      'pilot_at_door_paise': 1500,
      'history': <Map<String, dynamic>>[
        <String, dynamic>{'status': 'placed', 'at': '2026-12-15T14:20:00Z'},
        <String, dynamic>{'status': 'accepted', 'at': '2026-12-15T14:22:00Z'},
        <String, dynamic>{'status': 'picked_up', 'at': '2026-12-15T14:35:00Z'},
      ],
      'lines': <Map<String, dynamic>>[
        <String, dynamic>{'qty': 2, 'name': 'Fresh Gir Cow Milk', 'line_paise': 14800, 'status': 'ok'},
        <String, dynamic>{'qty': 1, 'name': 'Sourdough Loaf', 'line_paise': 12000, 'status': 'ok'},
      ],
      'bill': <String, dynamic>{
        'lines': <Map<String, dynamic>>[],
        'fees': <Map<String, dynamic>>[],
        'taxes': <Map<String, dynamic>>[],
        'item_total_paise': 26800,
        'mrp_total_paise': 28000,
        'total_paise': 26800,
        'savings_paise': 1200,
      },
    },
  },
  '/v1/orders/ord-101/pay': <String, dynamic>{
    'upi_uri': 'upi://pay?pa=sahyadri@okaxis&pn=Sahyadri&am=268.00',
    'vpa': 'sahyadri@okaxis',
    'amount_paise': 26800,
    'payee_name': 'Sahyadri Foods LLP',
  },
  '/v1/orders/ord-101/track': <String, dynamic>{
    'eta_minutes': 8,
    'last_updated': '2026-12-15T14:38:00Z',
    'pilot': <String, dynamic>{'first_name': 'Rohan', 'vehicle': 'bike'},
    'location': <String, dynamic>{'lat': 18.5082, 'lng': 73.8091, 'updated_at': '2026-12-15T14:38:00Z'},
    'store': <String, dynamic>{'lat': 18.5100, 'lng': 73.8120, 'name': 'Sahyadri Dairy & Kirana'},
    'drop': <String, dynamic>{'lat': 18.5074, 'lng': 73.8077},
    'route': '',
  },
  '/v1/bookings/providers': <String, dynamic>{
    'providers': <Map<String, dynamic>>[
      <String, dynamic>{
        'store_id': 'pro-1',
        'name': 'Karve Electrical & Appliance Care',
        'seller_name': 'Karve Services',
        'rating_x100': 490,
        'distance_m': 800,
        'menu': <Map<String, dynamic>>[
          <String, dynamic>{'id': 'svc-1', 'name': 'AC Jet Service', 'price_paise': 59900, 'duration_minutes': 45, 'at_home': true, 'at_store': false},
        ],
      },
    ],
  },
  '/v1/bookings/book-1': <String, dynamic>{
    'booking': <String, dynamic>{
      'id': 'book-1',
      'code': 'BK-904',
      'status': 'confirmed',
      'service_key': 'repairs',
      'store_name': 'Karve Electrical & Appliance Care',
      'seller_name': 'Karve Services',
      'pro_name': 'Suresh Patil',
      'start_code': '7319',
      'slot_start': '2026-12-16T10:00:00Z',
      'slot_end': '2026-12-16T10:45:00Z',
      'total_paise': 59900,
      'lines': <Map<String, dynamic>>[
        <String, dynamic>{'line_no': 1, 'name': 'AC Jet Service', 'price_paise': 59900, 'status': 'confirmed'},
      ],
    },
  },
  '/v1/parcels/options': <String, dynamic>{
    'vehicles': <Map<String, dynamic>>[
      <String, dynamic>{'vehicle': 'bike', 'label': 'Two-wheeler', 'max_weight_g': 10000, 'max_stops': 2, 'helpers_max': 0},
      <String, dynamic>{'vehicle': 'three_wheeler', 'label': 'Three-wheeler', 'max_weight_g': 250000, 'max_stops': 4, 'helpers_max': 2},
    ],
  },
  '/v1/scrap/dealers': <String, dynamic>{
    'dealers': <Map<String, dynamic>>[
      <String, dynamic>{
        'store_id': 'scrap-dealer-1',
        'name': 'GreenCycle Kothrud',
        'seller_name': 'GreenCycle Traders',
        'rating_x100': 470,
        'distance_m': 950,
        'materials': <String>['paper', 'plastic', 'metal', 'ewaste'],
      },
    ],
  },
  '/v1/scrap/pickups/scrap-1': <String, dynamic>{
    'pickup': <String, dynamic>{
      'id': 'scrap-1',
      'code': 'SC-204',
      'status': 'scheduled',
      'dealer_name': 'GreenCycle Kothrud',
      'seller_name': 'GreenCycle Traders',
      'slot_start': '2026-12-16T11:00:00Z',
      'materials': <String>['paper', 'metal'],
      'payout_method': 'upi',
      'pickup_code': '5512',
    },
  },
  '/v1/directory/food': <String, dynamic>{
    'businesses': <Map<String, dynamic>>[
      <String, dynamic>{
        'store_id': 'dir-1',
        'name': 'Annapurna Tiffin House',
        'category': 'Homestyle Meals',
        'address': 'Lane 4, Dahanukar Colony, Kothrud',
        'phone': '+919822001122',
        'whatsapp': '+919822001122',
        'distance_m': 380,
      },
    ],
  },
  '/v1/me/prescriptions': <String, dynamic>{
    'consent_granted': true,
    'purpose_text': 'Used only by the licensed pharmacist fulfilling your order.',
    'prescriptions': <Map<String, dynamic>>[
      <String, dynamic>{
        'id': 'rx-1',
        'patient_label': 'Self',
        'created_at': '2026-12-10T09:15:00Z',
        'status': 'verified',
      },
    ],
  },
  '/v1/me/coins': <String, dynamic>{
    'balance_paise': 4500,
    'note': '100 HL Coins = ₹100 toward delivery & platform fees.',
    'history': <Map<String, dynamic>>[
      <String, dynamic>{'reason': 'order_reward', 'delta_paise': 1500, 'at': '2026-12-13T11:30:00Z'},
      <String, dynamic>{'reason': 'welcome_bonus', 'delta_paise': 3000, 'at': '2026-12-01T08:00:00Z'},
    ],
  },
  '/v1/me/addresses': <String, dynamic>{
    'addresses': <Map<String, dynamic>>[
      <String, dynamic>{
        'id': 'addr-1',
        'label': 'Home',
        'line1': 'Flat 302, Gulmohar Residency',
        'line2': 'Paud Road, Kothrud',
        'city': 'Pune',
        'lat': 18.5074,
        'lng': 73.8077,
      },
      <String, dynamic>{
        'id': 'addr-2',
        'label': 'Work',
        'line1': 'Floor 2, Amar Tech Park',
        'line2': 'Baner Road',
        'city': 'Pune',
        'lat': 18.5590,
        'lng': 73.7868,
      },
    ],
  },
  '/v1/me/consents': <String, dynamic>{
    'consents': <Map<String, dynamic>>[
      <String, dynamic>{'purpose': 'location', 'granted': true},
      <String, dynamic>{'purpose': 'notifications', 'granted': true},
      <String, dynamic>{'purpose': 'whatsapp', 'granted': false},
      <String, dynamic>{'purpose': 'marketing', 'granted': false},
    ],
  },
  '/v1/subscriptions': <String, dynamic>{
    'subscriptions': <Map<String, dynamic>>[
      <String, dynamic>{
        'id': 'sub-1',
        'qty': 2,
        'item_name': 'Fresh Gir Cow Milk (1 L)',
        'store_name': 'Sahyadri Dairy & Kirana',
        'frequency': 'Every morning',
        'payment_method': 'upi_store',
        'status': 'active',
        'paused_from': '',
      },
    ],
  },
  '/v1/me/refunds': <String, dynamic>{
    'refunds': <Map<String, dynamic>>[
      <String, dynamic>{
        'id': 'ref-1',
        'order_id': 'ord-100',
        'order_code': 'HL-4790',
        'store_name': 'Kothrud Electronics Hub',
        'amount_paise': 19900,
        'status': 'paid',
        'method': 'upi',
        'created_at': '2026-12-13T16:00:00Z',
      },
    ],
  },
  '/v1/me/vouchers': <String, dynamic>{
    'vouchers': <Map<String, dynamic>>[
      <String, dynamic>{
        'id': 'vch-1',
        'store_name': 'Sahyadri Dairy & Kirana',
        'balance_paise': 5000,
        'expires_at': '2027-03-31T23:59:59Z',
      },
    ],
  },
  '/v1/me/wishlist': <String, dynamic>{
    'items': <Map<String, dynamic>>[_sampleProductCardJson],
  },
  '/v1/notifications': <String, dynamic>{
    'notifications': <Map<String, dynamic>>[
      <String, dynamic>{
        'id': 'n-1',
        'kind': 'order.picked_up',
        'title': 'Order #HL-4821 is on the way',
        'body': 'Rohan picked up your order from Sahyadri Dairy & Kirana.',
        'read': false,
        'created_at': '2026-12-15T14:35:00Z',
        'data': <String, dynamic>{'order_id': 'ord-101'},
      },
      <String, dynamic>{
        'id': 'n-2',
        'kind': 'refund.paid',
        'title': 'Refund of ₹199 sent',
        'body': 'Kothrud Electronics Hub marked your UPI refund as sent.',
        'read': true,
        'created_at': '2026-12-13T16:05:00Z',
        'data': <String, dynamic>{'order_id': 'ord-100'},
      },
    ],
  },
};

final GoRouter _previewRouter = GoRouter(
  initialLocation: '/',
  routes: <RouteBase>[
    GoRoute(path: '/', builder: (_, _) => const SizedBox.shrink()),
    GoRoute(path: '/welcome', builder: (_, _) => const SizedBox.shrink()),
    GoRoute(path: '/signin', builder: (_, _) => const SizedBox.shrink()),
    GoRoute(path: '/location', builder: (_, _) => const SizedBox.shrink()),
    GoRoute(path: '/home', builder: (_, _) => const SizedBox.shrink()),
  ],
);

class _PreviewPlaceController extends PlaceController {
  @override
  Place? build() => _samplePlace;
}

class _PreviewExperienceController extends ExperienceController {
  @override
  ExpState build() => const ExpState(data: _sampleExperience);
}

class _PreviewBasketController extends BasketController {
  @override
  List<BasketLine> build() => _sampleBasket;
}

class _EmptyBasketController extends BasketController {
  @override
  List<BasketLine> build() => const <BasketLine>[];
}

Widget _customerWrap(Widget child, {bool signedIn = true, bool withBasket = true}) {
  final HlServices services = previewServices(HlApp.customer, signedIn: signedIn, routes: _customerRoutes);
  services.strings.register(customerTexts);
  return InheritedGoRouter(
    goRouter: _previewRouter,
    child: ProviderScope(
      overrides: [
        servicesProvider.overrideWithValue(services),
        placeProvider.overrideWith(_PreviewPlaceController.new),
        experienceProvider.overrideWith(_PreviewExperienceController.new),
        basketProvider.overrideWith(withBasket ? _PreviewBasketController.new : _EmptyBasketController.new),
        myOrdersProvider.overrideWith((Ref ref) async => _sampleOrders),
      ],
      child: child,
    ),
  );
}

// ---------------------------------------------------------------- Start & tabs

/// previewCustomerSplash previews [SplashScreen].
@HlPhonePreview(name: 'Splash', group: 'Customer')
Widget previewCustomerSplash() => _customerWrap(const SplashScreen());

/// previewCustomerOnboarding previews [OnboardingScreen].
@HlPhonePreview(name: 'Onboarding', group: 'Customer')
Widget previewCustomerOnboarding() => _customerWrap(const OnboardingScreen(), signedIn: false);

/// previewCustomerSignIn previews [CustomerSignIn].
@HlPhonePreview(name: 'Sign In', group: 'Customer')
Widget previewCustomerSignIn() => _customerWrap(const CustomerSignIn(), signedIn: false);

/// previewCustomerLocation previews [LocationScreen].
@HlPhonePreview(name: 'Location Picker', group: 'Customer')
Widget previewCustomerLocation() => _customerWrap(const LocationScreen());

/// previewCustomerHome previews [HomeScreen].
@HlPhonePreview(name: 'Home', group: 'Customer')
Widget previewCustomerHome() => _customerWrap(const HomeScreen());

/// previewCustomerExplore previews [ExploreScreen].
@HlPhonePreview(name: 'Explore', group: 'Customer')
Widget previewCustomerExplore() => _customerWrap(const ExploreScreen());

/// previewCustomerBasket previews [BasketScreen] with items.
@HlPhonePreview(name: 'Basket (With Items)', group: 'Customer')
Widget previewCustomerBasket() => _customerWrap(const BasketScreen(), withBasket: true);

/// previewCustomerBasketEmpty previews [BasketScreen] when empty.
@HlPhonePreview(name: 'Basket (Empty)', group: 'Customer')
Widget previewCustomerBasketEmpty() => _customerWrap(const BasketScreen(), withBasket: false);

/// previewCustomerOrders previews [OrdersScreen].
@HlPhonePreview(name: 'Orders', group: 'Customer')
Widget previewCustomerOrders() => _customerWrap(const OrdersScreen());

/// previewCustomerAccount previews [AccountScreen].
@HlPhonePreview(name: 'Account', group: 'Customer')
Widget previewCustomerAccount() => _customerWrap(const AccountScreen());

// ---------------------------------------------------------------- Discovery & products

/// previewCustomerSearch previews [SearchScreen].
@HlPhonePreview(name: 'Search', group: 'Customer')
Widget previewCustomerSearch() => _customerWrap(const SearchScreen(initial: 'Milk'));

/// previewCustomerService previews [ServiceScreen].
@HlPhonePreview(name: 'Service (Essentials)', group: 'Customer')
Widget previewCustomerService() => _customerWrap(const ServiceScreen(serviceKey: 'essentials'));

/// previewCustomerStore previews [StoreScreen].
@HlPhonePreview(name: 'Store', group: 'Customer')
Widget previewCustomerStore() => _customerWrap(const StoreScreen(storeId: 'store-1'));

/// previewCustomerCategory previews [CategoryScreen].
@HlPhonePreview(name: 'Category', group: 'Customer')
Widget previewCustomerCategory() => _customerWrap(const CategoryScreen(categoryId: 1));

/// previewCustomerProduct previews [ProductScreen].
@HlPhonePreview(name: 'Product Detail', group: 'Customer')
Widget previewCustomerProduct() => _customerWrap(const ProductScreen(productId: 'prod-1'));

// ---------------------------------------------------------------- Checkout, orders & tracking

/// previewCustomerCheckout previews [CheckoutScreen].
@HlPhonePreview(name: 'Checkout', group: 'Customer')
Widget previewCustomerCheckout() => _customerWrap(const CheckoutScreen(storeId: 'store-1'));

/// previewCustomerPayment previews [PaymentScreen].
@HlPhonePreview(name: 'Payment', group: 'Customer')
Widget previewCustomerPayment() => _customerWrap(const PaymentScreen(orderId: 'ord-101'));

/// previewCustomerOrderDetail previews [OrderDetailScreen].
@HlPhonePreview(name: 'Order Detail', group: 'Customer')
Widget previewCustomerOrderDetail() => _customerWrap(const OrderDetailScreen(orderId: 'ord-101'));

/// previewCustomerTracking previews [TrackingScreen].
@HlPhonePreview(name: 'Live Tracking', group: 'Customer')
Widget previewCustomerTracking() => _customerWrap(const TrackingScreen(orderId: 'ord-101'));

// ---------------------------------------------------------------- Services, bookings & logistics

/// previewCustomerBookingFlow previews [BookingFlowScreen].
@HlPhonePreview(name: 'Booking Flow (Repairs)', group: 'Customer')
Widget previewCustomerBookingFlow() => _customerWrap(const BookingFlowScreen(serviceKey: 'repairs'));

/// previewCustomerBookingPass previews [BookingPassScreen].
@HlPhonePreview(name: 'Booking Pass', group: 'Customer')
Widget previewCustomerBookingPass() => _customerWrap(const BookingPassScreen(bookingId: 'book-1'));

/// previewCustomerParcel previews [ParcelScreen].
@HlPhonePreview(name: 'Parcel Booking', group: 'Customer')
Widget previewCustomerParcel() => _customerWrap(const ParcelScreen(serviceKey: 'parcel'));

/// previewCustomerPrint previews [PrintScreen].
@HlPhonePreview(name: 'Printing', group: 'Customer')
Widget previewCustomerPrint() => _customerWrap(const PrintScreen(productId: 'print-1', offerId: 'print-offer-1'));

/// previewCustomerScrap previews [ScrapScreen].
@HlPhonePreview(name: 'Scrap Booking', group: 'Customer')
Widget previewCustomerScrap() => _customerWrap(const ScrapScreen());

/// previewCustomerScrapPickup previews [ScrapPickupScreen].
@HlPhonePreview(name: 'Scrap Pickup Pass', group: 'Customer')
Widget previewCustomerScrapPickup() => _customerWrap(const ScrapPickupScreen(pickupId: 'scrap-1'));

/// previewCustomerDirectory previews [DirectoryScreen].
@HlPhonePreview(name: 'Directory (Food)', group: 'Customer')
Widget previewCustomerDirectory() => _customerWrap(const DirectoryScreen(serviceKey: 'food'));

/// previewCustomerCommunity previews [CommunityScreen].
@HlPhonePreview(name: 'Community', group: 'Customer')
Widget previewCustomerCommunity() => _customerWrap(const CommunityScreen());

/// previewCustomerPrescriptions previews [PrescriptionsScreen].
@HlPhonePreview(name: 'Prescriptions', group: 'Customer')
Widget previewCustomerPrescriptions() => _customerWrap(const PrescriptionsScreen());

// ---------------------------------------------------------------- Account & inbox

/// previewCustomerCoins previews [CoinsScreen].
@HlPhonePreview(name: 'HL Coins', group: 'Customer')
Widget previewCustomerCoins() => _customerWrap(const CoinsScreen());

/// previewCustomerAddresses previews [AddressesScreen].
@HlPhonePreview(name: 'Saved Addresses', group: 'Customer')
Widget previewCustomerAddresses() => _customerWrap(const AddressesScreen());

/// previewCustomerPrivacy previews [PrivacyScreen].
@HlPhonePreview(name: 'Privacy & DPDP', group: 'Customer')
Widget previewCustomerPrivacy() => _customerWrap(const PrivacyScreen());

/// previewCustomerSubscriptions previews [SubscriptionsScreen].
@HlPhonePreview(name: 'Subscriptions', group: 'Customer')
Widget previewCustomerSubscriptions() => _customerWrap(const SubscriptionsScreen());

/// previewCustomerRefunds previews [RefundsScreen].
@HlPhonePreview(name: 'Refunds & Vouchers', group: 'Customer')
Widget previewCustomerRefunds() => _customerWrap(const RefundsScreen());

/// previewCustomerWishlist previews [WishlistScreen].
@HlPhonePreview(name: 'Wishlist', group: 'Customer')
Widget previewCustomerWishlist() => _customerWrap(const WishlistScreen());

/// previewCustomerNotifications previews [NotificationsScreen].
@HlPhonePreview(name: 'Notifications', group: 'Customer')
Widget previewCustomerNotifications() => _customerWrap(const NotificationsScreen());
