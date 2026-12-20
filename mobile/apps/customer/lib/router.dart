// The customer app's one route table (MASTER_PROMPT 6.5). Every screen has a name, a deep-link
// path, a defined back target and a calm "missing data" behaviour inside the screen. Three tabs
// (Home · Order Again · Categories) keep their own history (stateful shell); everything else,
// the cart, orders and profile included, is a full page over them.

import 'package:flutter/material.dart';
import 'package:go_router/go_router.dart';

import 'screens/account.dart';
import 'screens/basket.dart';
import 'screens/bookings.dart';
import 'screens/browse.dart';
import 'screens/checkout.dart';
import 'screens/directory.dart';
import 'screens/health.dart';
import 'screens/help.dart';
import 'screens/home.dart';
import 'screens/logistics.dart';
import 'screens/order_again.dart';
import 'screens/orders.dart';
import 'screens/printing.dart';
import 'screens/product.dart';
import 'screens/refunds.dart';
import 'screens/start.dart';
import 'screens/tracking.dart';
import 'screens/wishlist.dart';
import 'screens/tabs.dart';
import 'shell.dart';
import 'ui/service_gate.dart';

/// rootKey is the navigator above the shell (full-screen pages open here, over the dock). Each
/// router gets a fresh one, so two copies of the app (the Studio's live phone, which restarts it or
/// shows another page beside it) never share a navigator.
GlobalKey<NavigatorState> rootKey = GlobalKey<NavigatorState>(debugLabel: 'root');

/// routeParents maps each route name to its back target, checked by the route contract test.
const Map<String, String> routeParents = <String, String>{
  'home': '',
  'explore': '',
  'chat': '',
  'deals': '',
  'cart': '',
  'again': 'home',
  'basket': 'home',
  'orders': 'account',
  'account': 'home',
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
  'campaign': 'home',
  'campaign2': 'home',
  'list': 'home',
  'support': 'account',
  'ticket': 'support',
  'refer': 'account',
  'devices': 'account',
  'alerts': 'account',
  'safety': 'account',
  'rider_dues': 'account',
  'offers': 'home',
  'tag': 'home',
  'shared': 'home',
  'society': 'basket',
};

/// buildRouter makes the route table. [start] is the first location ("/" shows the splash).
GoRouter buildRouter({String start = '/'}) {
  rootKey = GlobalKey<NavigatorState>(debugLabel: 'root');
  return GoRouter(
    navigatorKey: rootKey,
    initialLocation: start,
    routes: <RouteBase>[
      GoRoute(path: '/', name: 'splash', builder: (_, _) => const SplashScreen()),
      GoRoute(path: '/splash-view', name: 'splash-view', builder: (_, _) => const SplashPreviewScreen()),
      GoRoute(path: '/welcome', name: 'welcome', builder: (_, _) => const OnboardingScreen()),
      GoRoute(path: '/signin', name: 'signin', builder: (_, _) => const CustomerSignIn()),
      GoRoute(path: '/location', name: 'location', builder: (_, _) => const LocationScreen()),
      StatefulShellRoute.indexedStack(
        builder: (BuildContext c, GoRouterState s, StatefulNavigationShell shell) => AppShell(shell: shell),
        branches: <StatefulShellBranch>[
          // The bar's five tabs, in its order: Home · Categories · Chat · Offers · Cart.
          StatefulShellBranch(routes: <RouteBase>[GoRoute(path: '/home', name: 'home', builder: (_, _) => const HomeScreen())]),
          StatefulShellBranch(routes: <RouteBase>[GoRoute(path: '/explore', name: 'explore', builder: (_, _) => const ExploreScreen())]),
          StatefulShellBranch(routes: <RouteBase>[GoRoute(path: '/chat', name: 'chat', builder: (_, _) => const ChatTabScreen())]),
          StatefulShellBranch(routes: <RouteBase>[GoRoute(path: '/deals', name: 'deals', builder: (_, _) => const OffersTabScreen())]),
          StatefulShellBranch(routes: <RouteBase>[GoRoute(path: '/cart', name: 'cart', builder: (_, _) => const BasketScreen(asTab: true))]),
        ],
      ),
      // The cart opened from a product or the cart pill is a full page with Back (the Cart tab
      // shows the same cart); the orders, the profile and Order Again are pages over the shell.
      _page('/basket', 'basket', (_) => const BasketScreen()),
      _page('/again', 'again', (_) => const OrderAgainScreen()),
      _page('/orders', 'orders', (_) => const OrdersScreen()),
      _page('/account', 'account', (_) => const AccountScreen()),
      _page('/search', 'search', (GoRouterState s) => SearchScreen(initial: s.uri.queryParameters['q'] ?? '', brand: s.uri.queryParameters['brand'] ?? '')),
      // Studio campaign and festival pages: /p/campaign/under-99, /p/festival/diwali, /p/welcome
      _page('/p/:a', 'campaign', (GoRouterState s) => CampaignScreen(slug: s.pathParameters['a']!)),
      _page('/p/:a/:b', 'campaign2', (GoRouterState s) => CampaignScreen(slug: '${s.pathParameters['a']}/${s.pathParameters['b']}')),
      _page('/list/:kind/:id', 'list', (GoRouterState s) => ListScreen(kind: s.pathParameters['kind']!, id: s.pathParameters['id']!)),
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
      _page('/support', 'support', (GoRouterState s) => SupportScreen(orderId: s.uri.queryParameters['order'])),
      _page('/support/:id', 'ticket', (GoRouterState s) => TicketScreen(ticketId: s.pathParameters['id']!)),
      _page('/refer', 'refer', (_) => const ReferScreen()),
      _page('/devices', 'devices', (_) => const DevicesScreen()),
      _page('/alerts', 'alerts', (_) => const AlertsScreen()),
      _page('/safety', 'safety', (_) => const SafetyScreen()),
      _page('/rider-dues', 'rider_dues', (_) => const RiderDuesScreen()),
      _page('/offers', 'offers', (_) => const OffersNearScreen()),
      _page('/tag/:slug', 'tag', (GoRouterState s) => TagScreen(slug: s.pathParameters['slug']!)),
      _page('/society/:code', 'society', (GoRouterState s) => SocietyScreen(code: s.pathParameters['code']!)),
      _page('/t/:token', 'shared', (GoRouterState s) => SharedTripScreen(token: s.pathParameters['token']!)),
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
