// The Pilot app shell: the tab pages with the floating glass dock, the job offer shown over any tab
// the moment it arrives, the pilot's live channel (after a dropped signal it catches up, or reads
// everything again when the server asks), and location sharing — on only while the pilot is online
// or carrying an order or a return, off otherwise.

import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import 'location.dart';
import 'screens/duty.dart';
import 'state.dart';

/// PilotShell draws the current tab, the dock and the offer overlay.
class PilotShell extends ConsumerStatefulWidget {
  /// Creates the shell.
  const PilotShell({super.key, required this.shell});

  /// shell is go_router's tab navigator.
  final StatefulNavigationShell shell;

  @override
  ConsumerState<PilotShell> createState() => _PilotShellState();
}

/// _PilotShellState keeps the live subscription, the polls and the location sharing in step.
class _PilotShellState extends ConsumerState<PilotShell> {
  /// _ids are the branch ids in order.
  static const List<String> _ids = <String>['duty', 'money', 'me'];

  /// _live listens to the pilot's own channel (`pilot:` followed by the user id).
  StreamSubscription<LiveEvent>? _live;

  /// _poll refreshes offers and jobs now and then in case the socket is down.
  Timer? _poll;

  /// _ticks counts poll rounds (jobs refresh every second round).
  int _ticks = 0;

  @override
  void initState() {
    super.initState();
    ref.listenManual<AsyncValue<Map<String, dynamic>>>(meProvider, (_, _) => _sync(), fireImmediately: true);
    ref.listenManual<AsyncValue<Map<String, dynamic>>>(jobsProvider, (_, _) => _sync(), fireImmediately: true);
    ref.listenManual<AsyncValue<List<Map<String, dynamic>>>>(myReturnsProvider, (_, _) => _sync(), fireImmediately: true);
    _poll = Timer.periodic(const Duration(seconds: 15), (_) => _refresh());
  }

  @override
  void dispose() {
    _live?.cancel();
    _poll?.cancel();
    super.dispose();
  }

  /// _online tells whether the pilot is on duty right now.
  bool get _online => asString(pilotOf(ref.read(meProvider).value)['status']) == 'online';

  /// _carrying tells whether the pilot has an active order or a return pickup.
  bool get _carrying => asMapList(ref.read(jobsProvider).value?['jobs']).isNotEmpty || (ref.read(myReturnsProvider).value ?? const <Object>[]).isNotEmpty;

  /// _sync starts or stops location sharing and subscribes to the pilot's channel once known.
  void _sync() {
    final LocationSharer sharer = ref.read(sharerProvider);
    if (_online || _carrying) {
      sharer.start();
    } else {
      sharer.stop();
    }
    final String id = asString(pilotOf(ref.read(meProvider).value)['user_id']);
    if (_live == null && id.isNotEmpty) {
      _live = ref.read(servicesProvider).stream.watch('pilot:$id').listen(_onEvent);
    }
  }

  /// _refresh polls the offer while online, and the jobs every other round.
  void _refresh() {
    _ticks++;
    if (_online) {
      ref.invalidate(offersProvider);
    }
    if (_ticks.isEven || _carrying) {
      ref.invalidate(jobsProvider);
      ref.invalidate(myReturnsProvider);
    }
    if (_online && _ticks % 4 == 0) {
      ref.invalidate(nearReturnsProvider);
    }
  }

  /// _readAll reads everything again (after a reconnect that could not catch up).
  void _readAll() {
    ref.invalidate(meProvider);
    ref.invalidate(offersProvider);
    ref.invalidate(jobsProvider);
    ref.invalidate(myReturnsProvider);
    ref.invalidate(cashProvider);
    ref.invalidate(creditsProvider);
  }

  /// _onEvent reacts to a live message on the pilot's channel.
  void _onEvent(LiveEvent e) {
    switch (e.type) {
      case LiveEvent.resync:
        _readAll();
      case 'offer.new' || 'offer.withdrawn' || 'offer.expired':
        ref.invalidate(offersProvider);
      case 'order.status':
        ref.invalidate(jobsProvider);
        ref.invalidate(creditsProvider); // tokens are used at the delivery code
      case 'job.cancelled':
        ref.invalidate(jobsProvider);
        ref.invalidate(creditsProvider); // a cancelled job frees its tokens
        _tell(asString(e.data['message'], tr('The order was cancelled.')));
      case 'cash.deposit':
        ref.invalidate(cashProvider);
      case 'pilot.paused':
        ref.invalidate(meProvider);
        _tell(asString(e.data['message'], tr('You were taken offline.')));
    }
  }

  /// _tell shows a message when the shell is on screen.
  void _tell(String message) {
    if (mounted) {
      showHlToast(context, message);
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final List<Map<String, dynamic>> offers = ref.watch(offersProvider).value ?? <Map<String, dynamic>>[];
    final Map<String, dynamic>? offer = offers.isEmpty ? null : offers.first;
    return Scaffold(
      extendBody: true,
      body: Stack(children: <Widget>[
        Positioned.fill(child: LeanScope(child: widget.shell)),
        // The offer shows over whatever tab is open; the rest of the screen dims behind it.
        if (offer != null) ...<Widget>[
          Positioned.fill(child: IgnorePointer(child: ColoredBox(color: t.colors.ink.withValues(alpha: 0.35)))),
          Positioned(
            left: t.space.lg,
            right: t.space.lg,
            bottom: dockClearance(context),
            child: OfferCard(key: ValueKey<String>(asString(offer['offer_id'])), offer: offer),
          ),
        ],
      ]),
      bottomNavigationBar: GlassDock(
        items: <DockItem>[
          DockItem(id: 'duty', icon: FluentIcons.vehicle_motorcycle_24_regular, activeIcon: FluentIcons.vehicle_motorcycle_24_regular, label: tr('Duty')),
          DockItem(id: 'money', icon: FluentIcons.wallet_24_regular, activeIcon: FluentIcons.wallet_24_regular, label: tr('Money')),
          DockItem(id: 'me', icon: FluentIcons.person_24_regular, activeIcon: FluentIcons.person_24_filled, label: tr('Me')),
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
