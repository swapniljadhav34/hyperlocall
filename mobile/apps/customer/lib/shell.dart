// The app shell. A white bottom bar with five tabs (Home · Categories · Chat · Offers · Cart) in the
// brand style: the chosen tab's icon fills with the sky-blue-to-violet gradient under a short
// gradient line, and the Cart tab carries the item count. The bar slides away while the person
// scrolls down a page and comes back on the first scroll up (as the search bar does), so the page
// has the whole screen while browsing. The cart pill rides just above it on the shopping tabs. The
// Studio's home tip (slot:home:tip) points at the Categories tab, where every service now lives.

import 'package:flutter/material.dart';
import 'package:flutter/rendering.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import 'state.dart';
import 'ui/basket_bar.dart';
import 'ui/sdui_scope.dart';

/// switcherServices are store services people think of as their own app rather than as a grocery
/// aisle (the Categories tab shows them with the other services).
const Set<String> switcherServices = <String>{'food', 'healthcare', 'printing'};

/// moreVerticals are the services beyond grocery-style delivery from a store, plus
/// [switcherServices].
List<ServiceTab> moreVerticals(List<ServiceTab> tabs) => tabs.where((ServiceTab t) => verticalOf(t) != Vertical.retail || switcherServices.contains(t.key)).toList();

/// navSlotProvider resolves a shell slot (the home tip) for the chosen place; null when it is empty
/// or cannot be reached.
final navSlotProvider = FutureProvider.family<SlotAnswer?, String>((Ref ref, String key) async {
  final Place? place = ref.watch(placeProvider);
  if (place == null) {
    return null;
  }
  try {
    final SlotAnswer a = await ref.read(sduiRepoProvider).slot(key, SduiPlace(place.lat, place.lng), const <String, dynamic>{});
    return a.blocks.isEmpty ? null : a;
  } on Object {
    return null;
  }
});

/// barHeight is the bottom bar's height above the system inset.
const double barHeight = 64;

/// dockClearance is the space to leave under page content so the bar and the cart pill never cover
/// it.
double dockClearance(BuildContext context) => barHeight + context.hl.space.xxl + MediaQuery.paddingOf(context).bottom;

/// The bar's tabs in order; each is a branch of the router's shell, in the same order.
const int _home = 0, _cart = 4;

/// AppShell draws the current tab, the bottom bar, the cart pill and the tip.
class AppShell extends ConsumerStatefulWidget {
  /// Creates the shell.
  const AppShell({super.key, required this.shell});

  /// shell is go_router's tab navigator.
  final StatefulNavigationShell shell;

  @override
  ConsumerState<AppShell> createState() => _AppShellState();
}

class _AppShellState extends ConsumerState<AppShell> {
  bool _tipClosed = false;
  bool? _tipDue;

  /// _shown is false while the bar is slid away (the person is scrolling down a page).
  bool _shown = true;

  Future<void> _checkTip(SlotAnswer a) async {
    final List<List<SduiBlock>> g = overlayGroups(a.blocks, 'tip');
    if (g.isEmpty) {
      _tipDue = false;
      return;
    }
    final SduiRepo repo = ref.read(sduiRepoProvider);
    final bool due = await overlayDue(repo, g.first.first, 'shell');
    if (due) {
      await markOverlaySeen(repo, g.first.first, 'shell');
    }
    if (mounted) {
      setState(() => _tipDue = due);
    }
  }

  /// _onScroll hides the bar on a scroll down and shows it again on a scroll up or at the top.
  bool _onScroll(UserScrollNotification n) {
    if (n.metrics.axis != Axis.vertical) {
      return false;
    }
    final bool show = switch (n.direction) {
      ScrollDirection.reverse => n.metrics.pixels <= 0,
      ScrollDirection.forward => true,
      ScrollDirection.idle => _shown || n.metrics.pixels <= 0,
    };
    if (show != _shown) {
      setState(() => _shown = show);
    }
    return false;
  }

  void _select(int i) {
    HapticFeedback.selectionClick();
    setState(() => _shown = true);
    // Tapping the current tab returns it to its first page.
    widget.shell.goBranch(i, initialLocation: i == widget.shell.currentIndex);
  }

  @override
  Widget build(BuildContext context) {
    final SlotAnswer? tip = ref.watch(navSlotProvider('slot:home:tip')).value;
    if (tip != null && _tipDue == null) {
      _tipDue = false;
      _checkTip(tip);
    }
    final int count = ref.watch(basketCountProvider);
    final int index = widget.shell.currentIndex;
    final List<SduiBlock>? tipGroup = tip == null ? null : overlayGroups(tip.blocks, 'tip').firstOrNull;
    final bool showTip = tipGroup != null && (_tipDue ?? false) && !_tipClosed && index == _home && _shown;
    final double inset = MediaQuery.paddingOf(context).bottom;
    final double barSpace = _shown ? inset + barHeight : inset;
    final List<_Tab> tabs = <_Tab>[
      _Tab(FluentIcons.home_24_regular, FluentIcons.home_24_filled, tr('Home')),
      _Tab(FluentIcons.grid_24_regular, FluentIcons.grid_24_filled, tr('Categories')),
      _Tab(FluentIcons.chat_24_regular, FluentIcons.chat_24_filled, tr('Chat')),
      _Tab(FluentIcons.ticket_diagonal_24_regular, FluentIcons.ticket_diagonal_24_filled, tr('Offers')),
      _Tab(FluentIcons.cart_24_regular, FluentIcons.cart_24_filled, tr('Cart')),
    ];
    final double width = MediaQuery.sizeOf(context).width;
    return Scaffold(
      extendBody: true,
      body: Stack(
        children: <Widget>[
          NotificationListener<UserScrollNotification>(onNotification: _onScroll, child: LeanScope(child: widget.shell)),
          // The cart pill rides just above the bar (it shows only when the cart has items, and not
          // on the Cart tab itself).
          if (index != _cart)
            AnimatedPositioned(
              duration: const Duration(milliseconds: 220),
              curve: Curves.easeOutCubic,
              left: 0,
              right: 0,
              bottom: barSpace,
              child: const CartBar(aboveDock: true),
            ),
          if (showTip)
            Positioned(
              left: 12,
              right: 12,
              bottom: barSpace + 10,
              child: SduiScope(
                // The tip points at the Categories tab (the second of five).
                child: StudioTip(group: tipGroup, hydrated: tip!.hydrated, onClose: () => setState(() => _tipClosed = true), pointerRight: width * 0.7 - 12),
              ),
            ),
        ],
      ),
      bottomNavigationBar: AnimatedSlide(
        offset: _shown ? Offset.zero : const Offset(0, 1.2),
        duration: const Duration(milliseconds: 220),
        curve: Curves.easeOutCubic,
        child: _BottomBar(tabs: tabs, selected: index, cartCount: count, onSelected: _select),
      ),
    );
  }
}

class _Tab {
  const _Tab(this.icon, this.activeIcon, this.label);
  final IconData icon;
  final IconData activeIcon;
  final String label;
}

/// _BottomBar is the white bar with its five tabs.
class _BottomBar extends StatelessWidget {
  const _BottomBar({required this.tabs, required this.selected, required this.cartCount, required this.onSelected});
  final List<_Tab> tabs;
  final int selected;
  final int cartCount;
  final ValueChanged<int> onSelected;

  @override
  Widget build(BuildContext context) {
    final HlColors c = context.hl.colors;
    return Container(
      padding: EdgeInsets.only(bottom: MediaQuery.paddingOf(context).bottom),
      decoration: BoxDecoration(
        color: c.surface,
        borderRadius: const BorderRadius.vertical(top: Radius.circular(22)),
        border: Border(top: BorderSide(color: HlBrand.lavenderLine)),
        boxShadow: <BoxShadow>[BoxShadow(color: HlBrand.indigo.withValues(alpha: 0.10), blurRadius: 18, offset: const Offset(0, -4))],
      ),
      child: SizedBox(
        height: barHeight,
        child: Row(children: <Widget>[
          for (int i = 0; i < tabs.length; i++)
            Expanded(child: _TabButton(tab: tabs[i], active: i == selected, badge: i == _cart ? cartCount : 0, onTap: () => onSelected(i))),
        ]),
      ),
    );
  }
}

class _TabButton extends StatelessWidget {
  const _TabButton({required this.tab, required this.active, required this.badge, required this.onTap});
  final _Tab tab;
  final bool active;
  final int badge;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final HlColors c = context.hl.colors;
    final Color idle = c.ink.withValues(alpha: 0.62);
    Widget icon = Icon(active ? tab.activeIcon : tab.icon, size: 25, color: active ? Colors.white : idle);
    if (active) {
      // The chosen tab's icon is filled with the brand gradient.
      icon = ShaderMask(
        blendMode: BlendMode.srcIn,
        shaderCallback: (Rect r) => const LinearGradient(colors: HlBrand.header, begin: Alignment.topLeft, end: Alignment.bottomRight).createShader(r),
        child: icon,
      );
    }
    return Semantics(
      button: true,
      selected: active,
      label: badge > 0 ? '${tab.label}, $badge' : tab.label,
      child: GestureDetector(
        behavior: HitTestBehavior.opaque,
        onTap: onTap,
        child: Stack(alignment: Alignment.topCenter, children: <Widget>[
          // A short gradient line marks the chosen tab.
          AnimatedContainer(
            duration: const Duration(milliseconds: 220),
            curve: Curves.easeOutCubic,
            width: active ? 26 : 0,
            height: 3,
            decoration: BoxDecoration(gradient: const LinearGradient(colors: HlBrand.header), borderRadius: BorderRadius.circular(3)),
          ),
          Column(mainAxisAlignment: MainAxisAlignment.center, children: <Widget>[
            AnimatedScale(
              scale: active ? 1.1 : 1,
              duration: const Duration(milliseconds: 220),
              curve: Curves.easeOutBack,
              child: Stack(clipBehavior: Clip.none, children: <Widget>[
                icon,
                if (badge > 0)
                  Positioned(
                    right: -9,
                    top: -5,
                    child: Container(
                      constraints: const BoxConstraints(minWidth: 18),
                      padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 1),
                      decoration: BoxDecoration(
                        gradient: const LinearGradient(colors: HlBrand.cta),
                        borderRadius: BorderRadius.circular(9),
                        border: Border.all(color: c.surface, width: 1.5),
                      ),
                      child: Text(badge > 99 ? '99+' : '$badge',
                          textAlign: TextAlign.center, style: const TextStyle(color: Colors.white, fontSize: 10.5, fontWeight: FontWeight.w900, height: 1.2)),
                    ),
                  ),
              ]),
            ),
            const SizedBox(height: 3),
            Text(
              tab.label,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: TextStyle(color: active ? HlBrand.headerEnd : idle, fontSize: 11.5, fontWeight: active ? FontWeight.w800 : FontWeight.w600),
            ),
          ]),
        ]),
      ),
    );
  }
}
