// The customer app's one route table (MASTER_PROMPT 6.5). Every screen has a name, a deep-link
// path, a defined back target (the shell tab under it) and a calm "missing data" behaviour inside
// the screen. Tabs keep their own history (stateful shell).

import 'package:flutter/material.dart';
import 'package:go_router/go_router.dart';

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
import 'shell.dart';
import 'ui/service_gate.dart';

/// rootKey is the navigator above the shell (full-screen pages open here, over the dock).
final GlobalKey<NavigatorState> rootKey = GlobalKey<NavigatorState>(debugLabel: 'root');

/// routeParents maps each route name to its back target, checked by the route contract test.
const Map<String, String> routeParents = <String, String>{
  'home': '',
  'explore': '',
  'basket': '',
  'orders': '',
  'account': '',
  'search': 'home',
  'service': 'home',
  'store': 'home',
  'category': 'home',
  'product': 'home',
  'checkout': 'basket',
  'pay': 'orders',
  'order': 'orders',
  'track': 'orders',
  'book': 'home',
  'booking': 'orders',
  'parcel': 'home',
  'print': 'home',
  'scrap': 'home',
  'scrap_pickup': 'orders',
  'directory': 'home',
  'community': 'home',
  'prescriptions': 'home',
  'coins': 'account',
  'addresses': 'account',
  'privacy': 'account',
  'subscriptions': 'account',
  'refunds': 'account',
  'wishlist': 'account',
  'notifications': 'home',
};

/// buildRouter makes the route table. [start] is the first location ("/" shows the splash).
GoRouter buildRouter({String start = '/'}) {
  return GoRouter(
    navigatorKey: rootKey,
    initialLocation: start,
    routes: <RouteBase>[
      GoRoute(path: '/', name: 'splash', builder: (_, _) => const SplashScreen()),
      GoRoute(path: '/welcome', name: 'welcome', builder: (_, _) => const OnboardingScreen()),
      GoRoute(path: '/signin', name: 'signin', builder: (_, _) => const CustomerSignIn()),
      GoRoute(path: '/location', name: 'location', builder: (_, _) => const LocationScreen()),
      StatefulShellRoute.indexedStack(
        builder: (BuildContext c, GoRouterState s, StatefulNavigationShell shell) => AppShell(shell: shell),
        branches: <StatefulShellBranch>[
          StatefulShellBranch(routes: <RouteBase>[GoRoute(path: '/home', name: 'home', builder: (_, _) => const HomeScreen())]),
          StatefulShellBranch(routes: <RouteBase>[GoRoute(path: '/explore', name: 'explore', builder: (_, _) => const ExploreScreen())]),
          StatefulShellBranch(routes: <RouteBase>[GoRoute(path: '/basket', name: 'basket', builder: (_, _) => const BasketScreen())]),
          StatefulShellBranch(routes: <RouteBase>[GoRoute(path: '/orders', name: 'orders', builder: (_, _) => const OrdersScreen())]),
          StatefulShellBranch(routes: <RouteBase>[GoRoute(path: '/account', name: 'account', builder: (_, _) => const AccountScreen())]),
        ],
      ),
      _page('/search', 'search', (GoRouterState s) => SearchScreen(initial: s.uri.queryParameters['q'] ?? '')),
      _page('/service/:key', 'service', (GoRouterState s) => ServiceScreen(serviceKey: s.pathParameters['key']!)),
      _page('/store/:id', 'store', (GoRouterState s) => StoreScreen(storeId: s.pathParameters['id']!)),
      _page('/category/:id', 'category', (GoRouterState s) => CategoryScreen(categoryId: int.tryParse(s.pathParameters['id']!) ?? 0)),
      _page('/product/:id', 'product', (GoRouterState s) => ProductScreen(productId: s.pathParameters['id']!)),
      _page('/checkout/:storeId', 'checkout', (GoRouterState s) => CheckoutScreen(storeId: s.pathParameters['storeId']!)),
      _page('/pay/:orderId', 'pay', (GoRouterState s) => PaymentScreen(orderId: s.pathParameters['orderId']!)),
      _page('/order/:id', 'order', (GoRouterState s) => OrderDetailScreen(orderId: s.pathParameters['id']!)),
      _page('/track/:id', 'track', (GoRouterState s) => TrackingScreen(orderId: s.pathParameters['id']!)),
      _page('/book/:service', 'book', (GoRouterState s) => ServiceGate(
          serviceKey: s.pathParameters['service']!, routeName: 'book', child: BookingFlowScreen(serviceKey: s.pathParameters['service']!))),
      _page('/booking/:id', 'booking', (GoRouterState s) => BookingPassScreen(bookingId: s.pathParameters['id']!)),
      _page('/parcel/:service', 'parcel', (GoRouterState s) => ServiceGate(
          serviceKey: s.pathParameters['service']!, routeName: 'parcel', child: ParcelScreen(serviceKey: s.pathParameters['service']!))),
      _page('/print/:productId', 'print',
          (GoRouterState s) => PrintScreen(productId: s.pathParameters['productId']!, offerId: s.uri.queryParameters['offer'] ?? '')),
      _page('/scrap', 'scrap', (_) => const ServiceGate(serviceKey: 'scrap', routeName: 'scrap', child: ScrapScreen())),
      // A booked pickup stays readable even if Scrap is switched off later (finished, never
      // abandoned); the server answers 404 for anyone else's.
      _page('/scrap/pickup/:id', 'scrap_pickup', (GoRouterState s) => ScrapPickupScreen(pickupId: s.pathParameters['id']!)),
      _page('/directory/:key', 'directory', (GoRouterState s) => DirectoryScreen(serviceKey: s.pathParameters['key']!)),
      _page('/community', 'community', (_) => const CommunityScreen()),
      _page('/prescriptions', 'prescriptions', (_) => const ServiceGate(serviceKey: 'healthcare', routeName: 'prescriptions', child: PrescriptionsScreen())),
      _page('/coins', 'coins', (_) => const CoinsScreen()),
      _page('/addresses', 'addresses', (_) => const AddressesScreen()),
      _page('/privacy', 'privacy', (_) => const PrivacyScreen()),
      _page('/subscriptions', 'subscriptions', (_) => const SubscriptionsScreen()),
      _page('/refunds', 'refunds', (_) => const RefundsScreen()),
      _page('/wishlist', 'wishlist', (_) => const WishlistScreen()),
      _page('/notifications', 'notifications', (_) => const NotificationsScreen()),
    ],
  );
}

/// _page is a full-screen route above the dock.
GoRoute _page(String path, String name, Widget Function(GoRouterState s) build) =>
    GoRoute(path: path, name: name, parentNavigatorKey: rootKey, builder: (BuildContext c, GoRouterState s) => build(s));

/// goBack pops when there is history, otherwise goes to the route's defined parent tab.
void goBack(BuildContext context, String routeName) {
  if (context.canPop()) {
    context.pop();
    return;
  }
  final String parent = routeParents[routeName] ?? 'home';
  context.goNamed(parent.isEmpty ? 'home' : parent);
}
