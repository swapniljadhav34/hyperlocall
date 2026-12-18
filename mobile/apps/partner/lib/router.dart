// The Partner app's route table: start pages (sign-in, join, the onboarding checklist), the four
// tabs under the dock (Today · Orders · Stock · More), and full-screen pages above it. Each page has a
// defined back target. Pages of a service the store may not work in (Pro mode for bookings, the job
// menu, guarantee claims, scrap pickups and the rate card) show the plain not-found view and ask the
// server for nothing.

import 'package:flutter/material.dart';
import 'package:go_router/go_router.dart';

import 'screens/business.dart';
import 'screens/charges.dart';
import 'screens/consent.dart';
import 'screens/grow.dart';
import 'screens/money.dart';
import 'screens/more.dart';
import 'screens/onboarding.dart';
import 'screens/orders.dart';
import 'screens/pro.dart';
import 'screens/products.dart';
import 'screens/returns.dart';
import 'screens/scrap.dart';
import 'screens/start.dart';
import 'screens/stock_tools.dart';
import 'screens/store_page.dart';
import 'screens/stock.dart';
import 'screens/today.dart';
import 'shell.dart';
import 'ui.dart';

/// rootKey is the navigator above the shell.
final GlobalKey<NavigatorState> rootKey = GlobalKey<NavigatorState>(debugLabel: 'partner-root');

/// routeParents maps each page to the tab Back returns to when there is no history.
const Map<String, String> routeParents = <String, String>{
  'order': 'orders',
  'sale': 'today',
  'bookings': 'more',
  'booking': 'more',
  'service_menu': 'more',
  'claims': 'more',
  'scrap': 'more',
  'scrap_pickup': 'more',
  'scrap_rates': 'more',
  'money': 'today',
  'charges': 'more',
  'returns': 'orders',
  'products': 'stock',
  'product_new': 'stock',
  'promotions': 'stock',
  'purchase_orders': 'stock',
  'stock_count': 'stock',
  'store_settings': 'more',
  'staff': 'more',
  'licences': 'more',
  'grow': 'more',
  'campaigns': 'more',
  'campaign': 'more',
  'deals': 'more',
  'ads': 'more',
  'store_page': 'more',
  'consents': 'more',
  'lists': 'more',
  'stock_check': 'stock',
  'picklist': 'stock',
  'import': 'stock',
};

/// buildRouter makes the route table; [start] lets tests open any page.
GoRouter buildRouter({String start = '/'}) {
  return GoRouter(
    navigatorKey: rootKey,
    initialLocation: start,
    routes: <RouteBase>[
      GoRoute(path: '/', name: 'splash', builder: (_, _) => const PartnerSplash()),
      GoRoute(path: '/signin', name: 'signin', builder: (_, _) => const PartnerSignIn()),
      GoRoute(path: '/join', name: 'join', builder: (_, _) => const JoinScreen()),
      GoRoute(path: '/setup', name: 'setup', builder: (_, _) => const SetupScreen()),
      StatefulShellRoute.indexedStack(
        builder: (BuildContext c, GoRouterState s, StatefulNavigationShell shell) => PartnerShell(shell: shell),
        branches: <StatefulShellBranch>[
          StatefulShellBranch(routes: <RouteBase>[GoRoute(path: '/today', name: 'today', builder: (_, _) => const TodayScreen())]),
          StatefulShellBranch(routes: <RouteBase>[GoRoute(path: '/orders', name: 'orders', builder: (_, _) => const OrdersScreen())]),
          StatefulShellBranch(routes: <RouteBase>[GoRoute(path: '/stock', name: 'stock', builder: (_, _) => const StockScreen())]),
          StatefulShellBranch(routes: <RouteBase>[GoRoute(path: '/more', name: 'more', builder: (_, _) => const MoreScreen())]),
        ],
      ),
      _page('/order/:id', 'order', (GoRouterState s) => OrderScreen(orderId: s.pathParameters['id']!)),
      _page('/sale', 'sale', (_) => const SaleScreen()),
      _page('/bookings', 'bookings', (_) => const ServiceGated(soldAs: 'booking', child: BookingsScreen())),
      _page('/bookings/:id', 'booking', (GoRouterState s) => ServiceGated(soldAs: 'booking', child: BookingScreen(orderId: s.pathParameters['id']!))),
      _page('/service-menu', 'service_menu', (_) => const ServiceGated(soldAs: 'booking', child: ServiceMenuScreen())),
      _page('/claims', 'claims', (_) => const ServiceGated(soldAs: 'booking', child: ClaimsScreen())),
      _page('/scrap', 'scrap', (_) => const ServiceGated(keys: <String>{'scrap'}, child: ScrapPickupsScreen())),
      // The rate card is listed before /scrap/:id so "rates" is never read as a pickup id.
      _page('/scrap/rates', 'scrap_rates', (_) => const ServiceGated(keys: <String>{'scrap'}, child: ScrapRatesScreen())),
      _page('/scrap/:id', 'scrap_pickup', (GoRouterState s) => ServiceGated(keys: const <String>{'scrap'}, child: ScrapPickupScreen(pickupId: s.pathParameters['id']!))),
      _page('/money', 'money', (GoRouterState s) => MoneyScreen(lane: int.tryParse(s.uri.queryParameters['lane'] ?? '') ?? 0)),
      _page('/returns', 'returns', (_) => const ReturnsScreen()),
      _page('/products', 'products', (_) => const ProductsScreen()),
      _page('/products/new', 'product_new', (_) => const ProductNewScreen()),
      _page('/promotions', 'promotions', (_) => const PromotionsScreen()),
      _page('/purchase-orders', 'purchase_orders', (_) => const PurchaseOrdersScreen()),
      _page('/stock-count', 'stock_count', (_) => const StockCountScreen()),
      _page('/store-settings', 'store_settings', (_) => const StoreSettingsScreen()),
      _page('/staff', 'staff', (_) => const StaffScreen()),
      _page('/licences', 'licences', (_) => const LicencesScreen()),
      _page('/charges', 'charges', (_) => const ChargesScreen()),
      _page('/grow', 'grow', (_) => const GrowScreen()),
      _page('/campaigns', 'campaigns', (_) => const CampaignsScreen()),
      _page('/campaigns/:id', 'campaign', (GoRouterState s) => CampaignScreen(campaignId: s.pathParameters['id']!)),
      _page('/deals', 'deals', (_) => const DealsScreen()),
      _page('/ads', 'ads', (_) => const AdsScreen()),
      _page('/store-page', 'store_page', (_) => const StorePageScreen()),
      _page('/consents', 'consents', (_) => const ConsentsScreen()),
      _page('/lists', 'lists', (_) => const ListsScreen()),
      _page('/stock-check', 'stock_check', (_) => const StockCheckScreen()),
      _page('/picklist', 'picklist', (_) => const PicklistScreen()),
      _page('/import', 'import', (_) => const ImportScreen()),
    ],
    errorBuilder: (BuildContext c, GoRouterState s) => const NotFoundPage(),
  );
}

/// _page is a full-screen route above the dock.
GoRoute _page(String path, String name, Widget Function(GoRouterState s) build) =>
    GoRoute(path: path, name: name, parentNavigatorKey: rootKey, builder: (BuildContext c, GoRouterState s) => build(s));

/// goBack pops when there is history, otherwise opens the page's tab.
void goBack(BuildContext context, String routeName) {
  if (context.canPop()) {
    context.pop();
    return;
  }
  context.goNamed(routeParents[routeName] ?? 'today');
}
