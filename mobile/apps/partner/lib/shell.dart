// The Partner app shell: the tab pages with the floating glass dock. The Orders tab shows how many
// new orders wait for the store; the board, bookings and scrap pickups refresh themselves when the
// store's live channel speaks.

import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import 'state.dart';

/// PartnerShell draws the current tab and the dock, and listens to the store channel.
class PartnerShell extends ConsumerStatefulWidget {
  /// Creates the shell.
  const PartnerShell({super.key, required this.shell});

  /// shell is go_router's tab navigator.
  final StatefulNavigationShell shell;

  @override
  ConsumerState<PartnerShell> createState() => _PartnerShellState();
}

/// _PartnerShellState keeps the live subscription.
class _PartnerShellState extends ConsumerState<PartnerShell> {
  /// _ids are the branch ids in order.
  static const List<String> _ids = <String>['today', 'orders', 'stock', 'more'];

  /// _live listens to `store:<id>` and refreshes the board on any event.
  StreamSubscription<LiveEvent>? _live;

  /// _poll refreshes the board now and then in case the socket is down.
  Timer? _poll;

  @override
  void initState() {
    super.initState();
    _poll = Timer.periodic(const Duration(seconds: 30), (_) => ref.invalidate(boardProvider));
  }

  @override
  void dispose() {
    _live?.cancel();
    _poll?.cancel();
    super.dispose();
  }

  /// _listen subscribes once the store id is known.
  void _listen(String storeId) {
    if (_live != null || storeId.isEmpty) {
      return;
    }
    _live = ref.read(servicesProvider).stream.watch('store:$storeId').listen(_onEvent);
  }

  /// _onEvent refreshes what the event touches and says the few things the shop must act on now: a
  /// customer asking a scrap pickup to be weighed again, and a customer answering an extra.
  void _onEvent(LiveEvent e) {
    ref.invalidate(boardProvider);
    refreshWork(ref);
    if (!mounted) {
      return;
    }
    if (e.type == 'scrap.reweigh') {
      showHlToast(context, tr('Pickup #{code}: the customer asked you to weigh again.', {'code': asString(e.data['code'])}));
    } else if (e.type == 'booking.extra_answered') {
      showHlToast(context, asBool(e.data['approved']) ? tr('The customer approved the extra.') : tr('The customer declined the extra.'));
    }
  }

  @override
  Widget build(BuildContext context) {
    final String storeId = asString(ref.watch(meProvider).value?['store_id']);
    _listen(storeId);
    final int waiting = (ref.watch(boardProvider).value ?? <Map<String, dynamic>>[]).where((Map<String, dynamic> o) => newStatuses.contains(asString(o['status']))).length;
    return Scaffold(
      extendBody: true,
      body: LeanScope(child: widget.shell),
      bottomNavigationBar: GlassDock(
        items: <DockItem>[
          DockItem(id: 'today', icon: FluentIcons.home_24_regular, activeIcon: FluentIcons.home_24_filled, label: tr('Today')),
          DockItem(id: 'orders', icon: FluentIcons.receipt_24_regular, activeIcon: FluentIcons.receipt_24_filled, label: tr('Orders'), badge: waiting == 0 ? null : waiting),
          DockItem(id: 'stock', icon: FluentIcons.box_24_regular, activeIcon: FluentIcons.box_24_filled, label: tr('Stock')),
          DockItem(id: 'more', icon: FluentIcons.grid_24_regular, activeIcon: FluentIcons.grid_24_filled, label: tr('More')),
        ],
        selectedId: _ids[widget.shell.currentIndex],
        onSelected: (String id) {
          final int index = _ids.indexOf(id);
          widget.shell.goBranch(index, initialLocation: index == widget.shell.currentIndex);
        },
      ),
    );
  }
}

/// dockClearance is the space to leave under page content for the floating dock.
double dockClearance(BuildContext context) => context.hl.space.dockHeight + context.hl.space.xxl + MediaQuery.paddingOf(context).bottom;
