// Today (the Partner "cards" dashboard): the shop shutter (slide to open or close — a deliberate act,
// never a tap by accident), busy mode, and a bento of live numbers — new orders, packing, ready,
// today's counter sales, prepaid tokens, refunds due, returns to check, riders' cash, and (only for
// services the store may work in) today's booked jobs and open scrap pickups — with the new orders
// listed for a one-tap look.

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import '../shell.dart';
import '../state.dart';
import '../ui.dart';
import 'pro.dart';
import 'returns.dart';

/// busyChoices are the busy-mode lengths in minutes (0 ends busy mode).
const List<int> busyChoices = <int>[15, 30, 60];

/// TodayScreen is the first tab.
class TodayScreen extends ConsumerStatefulWidget {
  /// Creates Today.
  const TodayScreen({super.key});

  @override
  ConsumerState<TodayScreen> createState() => _TodayScreenState();
}

/// _TodayScreenState runs the shutter and busy actions.
class _TodayScreenState extends ConsumerState<TodayScreen> {
  /// _busy is true while the shutter or busy call runs.
  bool _working = false;

  /// _refresh reads everything again.
  Future<void> _refresh() async {
    ref.invalidate(storeProvider);
    ref.invalidate(boardProvider);
    ref.invalidate(posDayProvider);
    ref.invalidate(creditsProvider);
    ref.invalidate(refundsProvider);
    ref.invalidate(returnsProvider);
    ref.invalidate(depositsProvider);
    refreshWork(ref);
    await ref.read(storeProvider.future);
  }

  /// _act runs a store action and refreshes the store.
  Future<void> _act(String path, Map<String, dynamic> body, String done) async {
    setState(() => _working = true);
    try {
      await ref.read(apiProvider).post(path, body: body);
      ref.invalidate(storeProvider);
      if (mounted) {
        showHlToast(context, done);
      }
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
    } finally {
      if (mounted) {
        setState(() => _working = false);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final AsyncValue<Map<String, dynamic>> store = ref.watch(storeProvider);
    final List<Map<String, dynamic>> board = ref.watch(boardProvider).value ?? <Map<String, dynamic>>[];
    final Map<String, dynamic> pos = ref.watch(posDayProvider).value ?? <String, dynamic>{};
    // count tells how many orders are in a set of statuses.
    int count(Set<String> s) => board.where((Map<String, dynamic> o) => s.contains(asString(o['status']))).length;
    final int counterSales = asMap(pos['by_method']).values.fold(0, (int n, Object? m) => n + asInt(asMap(m)['total_paise']));
    final List<Map<String, dynamic>> fresh = board.where((Map<String, dynamic> o) => newStatuses.contains(asString(o['status']))).take(5).toList();
    final List<Map<String, dynamic>> services = ref.watch(myServicesProvider).value ?? <Map<String, dynamic>>[];
    final Map<String, dynamic> credits = ref.watch(creditsProvider).value ?? <String, dynamic>{};
    final List<Map<String, dynamic>> owed = (ref.watch(refundsProvider).value ?? <Map<String, dynamic>>[]).where((Map<String, dynamic> r) => asString(r['status']) == 'owed').toList();
    final bool overdue = owed.any((Map<String, dynamic> r) => parseTime(r['due_by'])?.isBefore(DateTime.now()) ?? false);
    final int returnsOpen = (ref.watch(returnsProvider).value ?? <Map<String, dynamic>>[]).where((Map<String, dynamic> r) => openReturnStatuses.contains(asString(r['status']))).length;
    final int cashPending = (ref.watch(depositsProvider).value ?? <Map<String, dynamic>>[]).where((Map<String, dynamic> d) => asString(d['status']) == 'pending').length;
    // Booked jobs and scrap pickups are read only when the switchboard shows those services to the store.
    final bool pro = worksIn(services, soldAs: 'booking'), scrap = worksIn(services, keys: <String>{'scrap'});
    final List<Map<String, dynamic>> jobs = pro ? ref.watch(bookingsProvider).value ?? <Map<String, dynamic>>[] : <Map<String, dynamic>>[];
    final List<Map<String, dynamic>> pickups = scrap ? ref.watch(scrapPickupsProvider).value ?? <Map<String, dynamic>>[] : <Map<String, dynamic>>[];
    final DateTime today = DateTime.now();
    final int jobsToday = jobs.where((Map<String, dynamic> b) {
      final DateTime? at = parseTime(b['slot_start']);
      return at != null && at.year == today.year && at.month == today.month && at.day == today.day && !doneJobStatuses.contains(asString(b['status']));
    }).length;
    final int jobsNew = jobs.where((Map<String, dynamic> b) => asString(b['status']) == 'placed').length;
    final int pickupsOpen = pickups.where((Map<String, dynamic> p) => !doneJobStatuses.contains(asString(p['status']))).length;

    return Scaffold(
      body: RefreshIndicator(
        onRefresh: _refresh,
        child: ListView(padding: EdgeInsets.fromLTRB(t.space.lg, MediaQuery.paddingOf(context).top + t.space.lg, t.space.lg, dockClearance(context)), children: <Widget>[
          Row(children: <Widget>[
            Expanded(
              child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                Text(tr('Today'), style: t.type.display),
                Text(asString(store.value?['name'], ' '), maxLines: 1, overflow: TextOverflow.ellipsis, style: t.type.body.copyWith(color: t.colors.ink2)),
              ]),
            ),
            const BrandMark(size: 40),
          ]),
          SizedBox(height: t.space.lg),
          store.when(
            data: (Map<String, dynamic> s) => _shutter(t, s),
            loading: () => const SkeletonBox(height: 170),
            error: (Object e, _) => HlErrorMessage(error: e, onRetry: _refresh),
          ),
          SizedBox(height: t.space.lg),
          BentoGrid(
            minTileHeight: 130,
            children: <Widget>[
              StatCard(label: tr('New orders'), value: '${count(newStatuses)}', icon: Icons.notifications_active_rounded, highlight: count(newStatuses) > 0, onTap: () => context.go('/orders')),
              StatCard(label: tr('Packing'), value: '${count(packingStatuses)}', icon: Icons.inventory_rounded, onTap: () => context.go('/orders')),
              StatCard(label: tr('Ready for pickup'), value: '${count(readyStatuses)}', icon: Icons.local_shipping_rounded, onTap: () => context.go('/orders')),
              StatCard(label: tr('Counter sales today'), value: formatRupees(counterSales), icon: Icons.point_of_sale_rounded, onTap: () => context.push('/sale')),
              StatCard(
                key: const ValueKey<String>('tile-tokens'),
                label: tr('Prepaid tokens'),
                value: formatRupees(asInt(credits['credit_paise'])),
                icon: Icons.toll_rounded,
                highlight: asInt(credits['dues_paise']) > 0,
                onTap: () => context.push('/money'),
              ),
              StatCard(
                key: const ValueKey<String>('tile-refunds'),
                label: overdue ? tr('Refunds overdue') : tr('Refunds to pay'),
                value: '${owed.length}',
                icon: Icons.currency_rupee_rounded,
                highlight: owed.isNotEmpty,
                onTap: () => context.push('/money?lane=1'),
              ),
              StatCard(key: const ValueKey<String>('tile-returns'), label: tr('Returns to check'), value: '$returnsOpen', icon: Icons.assignment_return_rounded, highlight: returnsOpen > 0, onTap: () => context.push('/returns')),
              StatCard(key: const ValueKey<String>('tile-cash'), label: tr('Cash from riders'), value: '$cashPending', icon: Icons.payments_rounded, highlight: cashPending > 0, onTap: () => context.push('/money?lane=2')),
              if (pro)
                StatCard(
                  key: const ValueKey<String>('tile-jobs'),
                  label: tr('Jobs today'),
                  value: '$jobsToday',
                  note: jobsNew > 0 ? tr('{n} new to confirm', {'n': jobsNew}) : null,
                  icon: Icons.event_available_rounded,
                  highlight: jobsNew > 0,
                  onTap: () => context.push('/bookings'),
                ),
              if (scrap)
                StatCard(key: const ValueKey<String>('tile-scrap'), label: tr('Scrap pickups open'), value: '$pickupsOpen', icon: Icons.recycling_rounded, onTap: () => context.push('/scrap')),
            ],
          ),
          SizedBox(height: t.space.lg),
          ActionPill(actions: <PillAction>[
            PillAction(icon: Icons.point_of_sale_rounded, label: tr('New counter sale'), onTap: () => context.push('/sale')),
            PillAction(icon: Icons.inventory_2_rounded, label: tr('Stock'), onTap: () => context.go('/stock')),
            if (worksIn(services, soldAs: 'booking')) PillAction(icon: Icons.event_available_rounded, label: tr('Bookings'), onTap: () => context.push('/bookings')),
            if (worksIn(services, keys: <String>{'scrap'})) PillAction(icon: Icons.recycling_rounded, label: tr('Scrap pickups'), onTap: () => context.push('/scrap')),
          ]),
          if (fresh.isNotEmpty) ...<Widget>[
            SizedBox(height: t.space.xl),
            Text(tr('Waiting for you'), style: t.type.heading),
            for (final Map<String, dynamic> o in fresh)
              Padding(
                padding: EdgeInsets.only(top: t.space.sm),
                child: HlCard(
                  onTap: () => context.push('/order/${asString(o['id'])}'),
                  semanticLabel: tr('New order {code}', {'code': asString(o['code'])}),
                  child: Row(children: <Widget>[
                    Glyph3D(icon: Icons.receipt_long_rounded, colour: t.colors.accent, size: 40),
                    SizedBox(width: t.space.md),
                    Expanded(
                      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                        Text('#${asString(o['code'])}', style: t.type.label),
                        Text(whenText(o['created_at']), style: t.type.caption),
                      ]),
                    ),
                    Text(formatRupees(asInt(o['total_paise'])), style: t.type.price),
                  ]),
                ),
              ),
          ],
        ]),
      ),
    );
  }

  /// _shutter is the dark studio card: open state, the slide to open or close, and busy mode.
  Widget _shutter(HlThemeData t, Map<String, dynamic> s) {
    final bool open = asBool(s['is_open']);
    final DateTime? busyUntil = parseTime(s['busy_until']);
    final bool busy = busyUntil != null && busyUntil.isAfter(DateTime.now());
    final Color ink = t.colors.onStudio;
    return HlCard(
      colour: t.colors.studio,
      child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
        Row(children: <Widget>[
          Container(
            width: 12,
            height: 12,
            decoration: BoxDecoration(color: open ? t.colors.success : t.colors.muted, shape: BoxShape.circle),
          ),
          SizedBox(width: t.space.sm),
          Expanded(child: Text(open ? (busy ? tr('Open · busy until {time}', {'time': formatTime(busyUntil)}) : tr('Open for orders')) : tr('Closed'), style: t.type.title.copyWith(color: ink))),
        ]),
        if (!asBool(s['can_sell']) && asString(s['sell_block_reason']).isNotEmpty)
          Padding(
            padding: EdgeInsets.only(top: t.space.sm),
            child: Text(asString(s['sell_block_reason']), style: t.type.caption.copyWith(color: t.colors.warning)),
          ),
        SizedBox(height: t.space.md),
        SlideToConfirm(
          label: open ? tr('Slide to close the shop') : tr('Slide to open the shop'),
          danger: open,
          busy: _working,
          onConfirmed: () => _act('/v1/partner/store/open', <String, dynamic>{'open': !open}, open ? tr('Shop closed.') : tr('Shop open.')),
        ),
        if (open) ...<Widget>[
          SizedBox(height: t.space.md),
          Text(tr('Too busy? New orders get a longer prep time.'), style: t.type.caption.copyWith(color: ink.withValues(alpha: 0.7))),
          SizedBox(height: t.space.sm),
          Wrap(spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
            for (final int m in busyChoices)
              HlChip(label: tr('Busy {m} min', {'m': m}), selected: false, onTap: _working ? null : () => _act('/v1/partner/store/busy', <String, dynamic>{'minutes': m}, tr('Busy for {m} minutes.', {'m': m}))),
            if (busy) HlChip(label: tr('Not busy'), selected: true, onTap: _working ? null : () => _act('/v1/partner/store/busy', <String, dynamic>{'minutes': 0}, tr('Back to normal.'))),
          ]),
        ],
      ]),
    );
  }
}
