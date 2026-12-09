// The Pilot app's route table: start pages (splash, sign-in, joining), the three tabs under the dock
// (Duty · Money · Me), and full-screen pages above it. Each page has a defined back target.

import 'package:flutter/material.dart';
import 'package:go_router/go_router.dart';

import 'screens/duty.dart';
import 'screens/job.dart';
import 'screens/me.dart';
import 'screens/money.dart';
import 'screens/returns.dart';
import 'screens/routes.dart';
import 'screens/start.dart';
import 'shell.dart';

/// rootKey is the navigator above the shell.
final GlobalKey<NavigatorState> rootKey = GlobalKey<NavigatorState>(debugLabel: 'pilot-root');

/// routeParents maps each page to the tab Back returns to when there is no history.
const Map<String, String> routeParents = <String, String>{
  'job': 'duty',
  'return_leg': 'duty',
  'routes': 'duty',
  'shifts': 'me',
};

/// buildRouter makes the route table; [start] lets tests open any page.
GoRouter buildRouter({String start = '/'}) {
  return GoRouter(
    navigatorKey: rootKey,
    initialLocation: start,
    routes: <RouteBase>[
      GoRoute(path: '/', name: 'splash', builder: (_, _) => const PilotSplash()),
      GoRoute(path: '/signin', name: 'signin', builder: (_, _) => const PilotSignIn()),
      GoRoute(path: '/join', name: 'join', builder: (_, _) => const JoinScreen()),
      StatefulShellRoute.indexedStack(
        builder: (BuildContext c, GoRouterState s, StatefulNavigationShell shell) => PilotShell(shell: shell),
        branches: <StatefulShellBranch>[
          StatefulShellBranch(routes: <RouteBase>[GoRoute(path: '/duty', name: 'duty', builder: (_, _) => const DutyScreen())]),
          StatefulShellBranch(routes: <RouteBase>[GoRoute(path: '/money', name: 'money', builder: (_, _) => const MoneyScreen())]),
          StatefulShellBranch(routes: <RouteBase>[GoRoute(path: '/me', name: 'me', builder: (_, _) => const MeScreen())]),
        ],
      ),
      _page('/job/:id', 'job', (GoRouterState s) => JobScreen(orderId: s.pathParameters['id']!)),
      _page('/return/:id', 'return_leg', (GoRouterState s) => ReturnLegScreen(returnId: s.pathParameters['id']!)),
      _page('/routes', 'routes', (_) => const RoutesScreen()),
      _page('/shifts', 'shifts', (_) => const ShiftsScreen()),
    ],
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
  context.goNamed(routeParents[routeName] ?? 'duty');
}
