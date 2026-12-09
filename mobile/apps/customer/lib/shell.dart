// The app shell: the tab pages with the floating liquid-glass dock over them. Home · Explore ·
// Basket · Orders · Account — the Basket tab appears only when the basket has items (it slides in
// with a bounce and a count) and leaves when it empties (MASTER_PROMPT 6.6, decision 3).

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import 'state.dart';

/// AppShell draws the current tab and the dock.
class AppShell extends ConsumerWidget {
  /// Creates the shell.
  const AppShell({super.key, required this.shell});

  /// shell is go_router's tab navigator.
  final StatefulNavigationShell shell;

  /// _ids are the branch ids in branch order.
  static const List<String> _ids = <String>['home', 'explore', 'basket', 'orders', 'account'];

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final int count = ref.watch(basketCountProvider);
    final String current = _ids[shell.currentIndex];
    // When the basket empties while it is open, go back Home.
    if (count == 0 && current == 'basket') {
      WidgetsBinding.instance.addPostFrameCallback((_) => shell.goBranch(0));
    }
    final List<DockItem> items = <DockItem>[
      DockItem(id: 'home', icon: Icons.home_outlined, activeIcon: Icons.home_rounded, label: tr('Home')),
      DockItem(id: 'explore', icon: Icons.explore_outlined, activeIcon: Icons.explore_rounded, label: tr('Explore')),
      if (count > 0) DockItem(id: 'basket', icon: Icons.shopping_bag_outlined, activeIcon: Icons.shopping_bag_rounded, label: tr('Basket'), badge: count),
      DockItem(id: 'orders', icon: Icons.receipt_long_outlined, activeIcon: Icons.receipt_long_rounded, label: tr('Orders')),
      DockItem(id: 'account', icon: Icons.person_outline_rounded, activeIcon: Icons.person_rounded, label: tr('Account')),
    ];
    return Scaffold(
      extendBody: true,
      body: LeanScope(child: shell),
      bottomNavigationBar: GlassDock(
        items: items,
        selectedId: count == 0 && current == 'basket' ? 'home' : current,
        onSelected: (String id) {
          final int index = _ids.indexOf(id);
          // Tapping the current tab returns it to its first page.
          shell.goBranch(index, initialLocation: index == shell.currentIndex);
        },
      ),
    );
  }
}

/// dockClearance is the space to leave under page content so the floating dock never covers it.
double dockClearance(BuildContext context) => context.hl.space.dockHeight + context.hl.space.xxl + MediaQuery.paddingOf(context).bottom;
