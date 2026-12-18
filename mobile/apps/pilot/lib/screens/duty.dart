// Duty: the big duty switch (go online after the location is allowed and the daily phone check; take
// a break; slide to end the shift), the kinds of work open to this pilot (only services the admin
// switch shows them), low-token and cash-limit warnings, the orders and return pickups the pilot is
// carrying, return pickups nearby (no tokens used), planned routes, and SOS. The job offer card (shown
// over any tab by the shell) is here too: the service, the earning, where to go, tokens it uses, the
// real time left from the server, and slide to accept.

import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import '../location.dart';
import '../shell.dart';
import '../state.dart';
import '../ui/sos.dart';

/// DutyScreen is the first tab.
class DutyScreen extends ConsumerStatefulWidget {
  /// Creates the tab.
  const DutyScreen({super.key});

  @override
  ConsumerState<DutyScreen> createState() => _DutyScreenState();
}

/// _DutyScreenState runs the duty actions.
class _DutyScreenState extends ConsumerState<DutyScreen> {
  /// _working is true while a duty change runs.
  bool _working = false;

  /// _claiming is the return pickup being taken.
  String? _claiming;

  /// _refresh reads everything again.
  Future<void> _refresh() async {
    ref.invalidate(meProvider);
    ref.invalidate(jobsProvider);
    ref.invalidate(myReturnsProvider);
    ref.invalidate(nearReturnsProvider);
    ref.invalidate(cashProvider);
    ref.invalidate(creditsProvider);
    ref.invalidate(offersProvider);
    ref.invalidate(demandProvider);
    await ref.read(meProvider.future);
  }

  /// _setStatus changes the duty status on the server.
  Future<void> _setStatus(String status, String done) async {
    setState(() => _working = true);
    try {
      await ref.read(apiProvider).post('/v1/pilot/status', body: <String, dynamic>{'status': status});
      ref.invalidate(meProvider);
      ref.invalidate(offersProvider);
      ref.invalidate(nearReturnsProvider);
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

  /// _goOnline makes sure the location can be shared, runs the daily phone check where this build
  /// can, and then goes online. The server makes the final decision and explains any refusal.
  Future<void> _goOnline() async {
    final LocationSource source = ref.read(locationSourceProvider);
    final LocationAccess access = await source.ensureAccess();
    if (access != LocationAccess.granted) {
      if (mounted) {
        await showHlSheet<void>(context, builder: (BuildContext c) => _LocationNeeded(access: access, source: source));
      }
      return;
    }
    await _phoneCheck();
    await _setStatus('online', tr('You are online. New orders appear here.'));
  }

  /// _phoneCheck sends the daily phone check when it is due. Android sends a Play Integrity
  /// statement bound to the server's one-time number; iPhones are checked by location only (the
  /// server accepts that). When Android cannot make a statement, nothing is sent and the server's
  /// own setting decides (warn: allowed and noted; required: refused with its message).
  Future<void> _phoneCheck() async {
    try {
      final Map<String, dynamic> st = await ref.read(apiProvider).get('/v1/pilot/device-check');
      final bool due = asBool(st['due']) && asString(st['mode']) != 'off';
      if (!due) {
        return;
      }
      final String nonce = asString(st['nonce']);
      if (defaultTargetPlatform == TargetPlatform.iOS) {
        await ref.read(apiProvider).post('/v1/pilot/device-check', body: <String, dynamic>{'platform': 'ios', 'nonce': nonce});
        return;
      }
      final String? token = await ref.read(servicesProvider).appCheck.token(nonce);
      if (token != null) {
        await ref.read(apiProvider).post('/v1/pilot/device-check', body: <String, dynamic>{'platform': 'android', 'nonce': nonce, 'token': token});
      }
    } on ApiError {
      // The status call below reports anything that really blocks going online.
    }
  }

  /// _claim takes a nearby return pickup and opens it.
  Future<void> _claim(String returnId) async {
    setState(() => _claiming = returnId);
    try {
      await ref.read(apiProvider).post('/v1/pilot/returns/${Uri.encodeComponent(returnId)}/claim');
      ref.invalidate(myReturnsProvider);
      ref.invalidate(nearReturnsProvider);
      if (mounted) {
        context.push('/return/$returnId');
      }
    } on ApiError catch (e) {
      ref.invalidate(nearReturnsProvider);
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
    } finally {
      if (mounted) {
        setState(() => _claiming = null);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final AsyncValue<Map<String, dynamic>> me = ref.watch(meProvider);
    final List<Map<String, dynamic>> jobs = asMapList(ref.watch(jobsProvider).value?['jobs']);
    final List<Map<String, dynamic>> stops = asMapList(ref.watch(jobsProvider).value?['stops']);
    final List<Map<String, dynamic>> legs = ref.watch(myReturnsProvider).value ?? <Map<String, dynamic>>[];
    final Map<String, dynamic> cash = ref.watch(cashProvider).value ?? <String, dynamic>{};
    final Map<String, dynamic> credits = ref.watch(creditsProvider).value ?? <String, dynamic>{};
    final bool online = asString(pilotOf(me.value)['status']) == 'online';
    final List<Map<String, dynamic>> near = online ? (ref.watch(nearReturnsProvider).value ?? <Map<String, dynamic>>[]) : <Map<String, dynamic>>[];
    return Scaffold(
      body: RefreshIndicator(
        onRefresh: _refresh,
        child: ListView(padding: EdgeInsets.only(bottom: dockClearance(context)), children: <Widget>[
          HlTabHeader(title: tr('Duty'), subtitle: online ? tr('You are online') : tr('You are offline'), mascot: online ? MascotPose.riderOnDuty : MascotPose.scooterRide, trailing: const SosButton()),
          Padding(
            padding: EdgeInsets.fromLTRB(t.space.lg, t.space.lg, t.space.lg, 0),
            child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          SizedBox(height: t.space.lg),
          me.when(
            data: (Map<String, dynamic> m) => _dutyCard(t, pilotOf(m)),
            loading: () => const SkeletonBox(height: 220),
            error: (Object e, _) => HlErrorMessage(error: e, onRetry: _refresh),
          ),
          if (me.value != null) _workTypes(t, asMapList(me.value!['job_types'])),
          if (online && jobs.isEmpty) DemandCard(vehicle: asString(pilotOf(me.value)['vehicle_class'])),
          if (asBool(credits['low'])) ...<Widget>[
            SizedBox(height: t.space.lg),
            HlCard(
              key: const ValueKey<String>('tokens-low'),
              colour: t.colors.tint(t.colors.warning, 0.16),
              onTap: () => context.go('/money'),
              child: Row(children: <Widget>[
                Icon(FluentIcons.coin_multiple_24_regular, color: t.colors.warning),
                SizedBox(width: t.space.md),
                Expanded(child: Text(tr('Low on tokens. Top up in Money to get paid orders again. Return pickups need no tokens.'), style: t.type.body)),
              ]),
            ),
          ],
          if (asBool(cash['limit_reached'])) ...<Widget>[
            SizedBox(height: t.space.lg),
            HlCard(
              colour: t.colors.tint(t.colors.warning, 0.16),
              onTap: () => context.go('/money'),
              child: Row(children: <Widget>[
                HlLottie(catalogueKey: 'pilot.cash.limit_reached', size: 56, semanticLabel: tr('Cash limit reached')),
                SizedBox(width: t.space.md),
                Expanded(
                  child: Text(tr('Cash limit reached. Deposit the cash you hold to get cash orders again.'), style: t.type.body),
                ),
              ]),
            ),
          ],
          if (jobs.isNotEmpty) ...<Widget>[
            SizedBox(height: t.space.xl),
            Text(jobs.length > 1 ? tr('{n} orders in this trip', {'n': jobs.length}) : tr('Your order'), style: t.type.heading),
            if (stops.length > 1) Text(tr('Ride the stops in the order shown on each order.'), style: t.type.caption),
            for (final Map<String, dynamic> j in jobs) _jobCard(t, j),
          ],
          if (legs.isNotEmpty) ...<Widget>[
            SizedBox(height: t.space.xl),
            Text(tr('Return pickups'), style: t.type.heading),
            for (final Map<String, dynamic> r in legs) _legCard(t, r),
          ],
          if (near.isNotEmpty) ...<Widget>[
            SizedBox(height: t.space.xl),
            Text(tr('Returns near you'), style: t.type.heading),
            Text(tr('Collect from the customer and hand over at the store. Paid to you directly; no tokens used.'), style: t.type.caption),
            for (final Map<String, dynamic> r in near) _nearCard(t, r),
          ],
          SizedBox(height: t.space.xl),
          HlCard(
            onTap: () => context.push('/routes'),
            semanticLabel: tr('My routes'),
            child: Row(children: <Widget>[
              IconBadge(icon: FluentIcons.arrow_routing_24_regular, colour: t.colors.link, size: 44),
              SizedBox(width: t.space.md),
              Expanded(
                child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                  Text(tr('My routes'), style: t.type.label),
                  Text(tr('Going somewhere anyway? Tell us, and orders on your way come to you first.'), style: t.type.caption),
                ]),
              ),
              Icon(FluentIcons.chevron_right_24_regular, color: t.colors.muted),
            ]),
          ),
        ]),
          ),
        ]),
      ),
    );
  }

  /// _workTypes lists the services whose deliveries this pilot may get now (the server leaves out
  /// anything switched off or still being tested with other pilots).
  Widget _workTypes(HlThemeData t, List<Map<String, dynamic>> types) {
    return Padding(
      padding: EdgeInsets.only(top: t.space.md),
      child: types.isEmpty
          ? Text(tr('No deliveries are open for you right now.'), style: t.type.caption)
          : Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
              Text(tr('You get work from'), style: t.type.label),
              SizedBox(height: t.space.xs),
              Wrap(spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
                for (final Map<String, dynamic> s in types) StatusPill(key: ValueKey<String>('work-${asString(s['key'])}'), text: serviceName(s), colour: t.colors.link),
              ]),
            ]),
    );
  }

  /// _dutyCard is the dark studio card with the duty state and its actions.
  Widget _dutyCard(HlThemeData t, Map<String, dynamic> p) {
    final String status = asString(p['status'], 'offline');
    final Color ink = t.colors.ink;
    final String vehicle = asString(p['vehicle_class']);
    return HlCard(
      colour: t.colors.surface,
      child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
        Row(children: <Widget>[
          Icon(vehicleIcon(vehicle), color: ink),
          SizedBox(width: t.space.sm),
          Expanded(child: Text('${asString(p['name'], tr('Pilot'))} · ${vehicleWords(vehicle)}', style: t.type.label.copyWith(color: ink))),
          if (asString(p['tier']) == 'pro') StatusPill(text: 'PRO', colour: t.colors.accent),
        ]),
        SizedBox(height: t.space.lg),
        Center(
          child: HlLottie(
            catalogueKey: switch (status) { 'online' => 'pilot.duty.searching', 'break' => 'pilot.break.tea', _ => 'pilot.duty.go_online' },
            size: 120,
            semanticLabel: status,
          ),
        ),
        SizedBox(height: t.space.md),
        Text(
          switch (status) { 'online' => tr('You are online'), 'break' => tr('On a break'), _ => tr('You are offline') },
          textAlign: TextAlign.center,
          style: t.type.title.copyWith(color: ink),
        ),
        Text(
          switch (status) {
            'online' => tr('Looking for orders near you. Your location is shared while you are on duty.'),
            'break' => tr('No new orders reach you. Orders you carry are not affected.'),
            _ => tr('Go online to get orders. Your location is shared only while you are on duty or carrying an order.'),
          },
          textAlign: TextAlign.center,
          style: t.type.caption.copyWith(color: ink.withValues(alpha: 0.75)),
        ),
        SizedBox(height: t.space.lg),
        ...switch (status) {
          'online' => <Widget>[
              SecondaryButton(
                  label: tr('Take a break'), icon: FluentIcons.drink_coffee_24_regular, onPressed: _working ? null : () => _setStatus('break', tr('Break started. Enjoy your tea.'))),
              SizedBox(height: t.space.sm),
              SlideToConfirm(label: tr('Slide to end shift'), danger: true, busy: _working, onConfirmed: () => _setStatus('offline', tr('Shift ended. Ride home safe.'))),
            ],
          'break' => <Widget>[
              PrimaryPill(
                  label: tr('Back to work'),
                  icon: FluentIcons.play_24_filled,
                  phase: _working ? ButtonPhase.loading : ButtonPhase.idle,
                  onPressed: _working ? null : () => _setStatus('online', tr('Welcome back. You are online.'))),
              SizedBox(height: t.space.sm),
              SlideToConfirm(label: tr('Slide to end shift'), danger: true, busy: _working, onConfirmed: () => _setStatus('offline', tr('Shift ended. Ride home safe.'))),
            ],
          _ => <Widget>[
              PrimaryPill(label: tr('Go online'), icon: FluentIcons.power_24_regular, phase: _working ? ButtonPhase.loading : ButtonPhase.idle, onPressed: _working ? null : _goOnline),
            ],
        },
      ]),
    );
  }

  /// _jobCard is one order the pilot carries.
  Widget _jobCard(HlThemeData t, Map<String, dynamic> j) {
    final String status = asString(j['status']);
    final Map<String, dynamic> address = asMap(j['address']);
    final bool atStore = beforePickup(status) || status == 'returning_to_sender';
    final String service = serviceName(j['service']);
    return Padding(
      padding: EdgeInsets.only(top: t.space.sm),
      child: HlCard(
        onTap: () => context.push('/job/${asString(j['order_id'])}'),
        semanticLabel: tr('Order {code}, {status}', {'code': asString(j['code']), 'status': jobStatusWords(status)}),
        child: Row(children: <Widget>[
          IconBadge(icon: atStore ? FluentIcons.building_shop_24_regular : FluentIcons.home_24_filled, colour: t.colors.accent, size: 44),
          SizedBox(width: t.space.md),
          Expanded(
            child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
              Text('#${asString(j['code'])} · ${jobStatusWords(status)}', style: t.type.label),
              Text(
                <String>[if (service.isNotEmpty) service, atStore ? asString(j['store_name']) : asString(address['line2'], asString(address['city']))]
                    .where((String s) => s.isNotEmpty)
                    .join(' · '),
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: t.type.caption,
              ),
            ]),
          ),
          Text(formatRupees(asInt(j['earning_paise'])), style: t.type.price),
        ]),
      ),
    );
  }

  /// _legCard is a return pickup the pilot has taken.
  Widget _legCard(HlThemeData t, Map<String, dynamic> r) {
    final bool collected = asString(r['status']) == 'picked_up';
    return Padding(
      padding: EdgeInsets.only(top: t.space.sm),
      child: HlCard(
        onTap: () => context.push('/return/${asString(r['return_id'])}'),
        semanticLabel: tr('Return for order {code}', {'code': asString(r['order_code'])}),
        child: Row(children: <Widget>[
          IconBadge(icon: collected ? FluentIcons.building_shop_24_regular : FluentIcons.box_arrow_left_24_regular, colour: t.colors.link, size: 44),
          SizedBox(width: t.space.md),
          Expanded(
            child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
              Text(tr('Return · #{code}', {'code': asString(r['order_code'])}), style: t.type.label),
              Text(collected ? tr('Take it to {store}', {'store': asString(r['store_name'])}) : tr('Collect from the customer'), style: t.type.caption),
            ]),
          ),
          Text(formatRupees(asInt(r['pay_paise'])), style: t.type.price),
        ]),
      ),
    );
  }

  /// _nearCard is a return pickup nobody has taken yet.
  Widget _nearCard(HlThemeData t, Map<String, dynamic> r) {
    final String id = asString(r['return_id']);
    final bool customerPays = asString(r['paid_by']) == 'customer';
    return Padding(
      padding: EdgeInsets.only(top: t.space.sm),
      child: HlCard(
        child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          Row(children: <Widget>[
            Expanded(
              child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                Text(tr('{area} to {store}', {'area': asString(r['pickup_area'], tr('Customer')), 'store': asString(r['store_name'])}), style: t.type.label),
                Text('${formatDistance(asInt(r['distance_m']))} · ${customerPays ? tr('Customer pays you at pickup') : tr('Store pays you at handover')}', style: t.type.caption),
                Text(tokenWords(asInt(r['dispatch_tokens_paise'])), style: t.type.caption),
              ]),
            ),
            Text(formatRupees(asInt(r['pay_paise'])), style: t.type.price),
          ]),
          SizedBox(height: t.space.sm),
          SecondaryButton(label: tr('Take this return'), icon: FluentIcons.task_list_add_24_regular, onPressed: _claiming != null ? null : () => _claim(id)),
        ]),
      ),
    );
  }
}

/// _LocationNeeded explains why the location is needed and how to allow it.
class _LocationNeeded extends StatelessWidget {
  /// Creates the sheet.
  const _LocationNeeded({required this.access, required this.source});

  /// access is why the location cannot be read.
  final LocationAccess access;

  /// source opens the settings.
  final LocationSource source;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return Padding(
      padding: EdgeInsets.all(t.space.xl),
      child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
        Center(child: HlLottie(catalogueKey: 'all.perm_location', size: 110, semanticLabel: tr('Location'))),
        Text(access == LocationAccess.serviceOff ? tr('Turn on location') : tr('Allow location to go online'), style: t.type.title, textAlign: TextAlign.center),
        SizedBox(height: t.space.sm),
        Text(
          tr('Orders are offered by distance, and the customer sees where their order is. Your location is shared only while you are '
              'on duty or carrying an order, and a notification shows while it is shared.'),
          style: t.type.body,
          textAlign: TextAlign.center,
        ),
        SizedBox(height: t.space.lg),
        PrimaryPill(
          label: tr('Open settings'),
          icon: FluentIcons.settings_24_regular,
          onPressed: () async {
            await source.openSettings();
            if (context.mounted) {
              Navigator.of(context).pop();
            }
          },
        ),
        SizedBox(height: t.space.sm),
        SecondaryButton(label: tr('Not now'), onPressed: () => Navigator.of(context).pop()),
      ]),
    );
  }
}

/// OfferCard is a job offer: the service, what the pilot earns, where to go, the tokens it uses, and
/// the real time left to answer.
class OfferCard extends ConsumerStatefulWidget {
  /// Creates the card.
  const OfferCard({super.key, required this.offer});

  /// offer is the server's offer view.
  final Map<String, dynamic> offer;

  @override
  ConsumerState<OfferCard> createState() => _OfferCardState();
}

/// _OfferCardState counts down the server's answer time and runs accept or decline.
class _OfferCardState extends ConsumerState<OfferCard> {
  /// _left is the seconds left to answer, from the server's expiry.
  late int _left = asInt(widget.offer['expires_in']);

  /// _tick counts the time down once a second.
  Timer? _tick;

  /// _working is true while accept or decline runs.
  bool _working = false;

  @override
  void initState() {
    super.initState();
    _tick = Timer.periodic(const Duration(seconds: 1), (_) {
      if (!mounted) {
        return;
      }
      setState(() => _left = _left > 0 ? _left - 1 : 0);
      if (_left == 0) {
        _tick?.cancel();
        ref.invalidate(offersProvider);
      }
    });
  }

  @override
  void dispose() {
    _tick?.cancel();
    super.dispose();
  }

  /// _path is the offer's server address.
  String get _path => '/v1/pilot/offers/${Uri.encodeComponent(asString(widget.offer['offer_id']))}';

  /// _accept takes the offer and opens the trip.
  Future<void> _accept() async {
    setState(() => _working = true);
    try {
      final Map<String, dynamic> out = await ref.read(apiProvider).post('$_path/accept');
      ref.invalidate(offersProvider);
      ref.invalidate(jobsProvider);
      ref.invalidate(creditsProvider);
      final String orderId = asString(out['order_id'], asString(widget.offer['order_id']));
      if (mounted) {
        context.push('/job/$orderId');
      }
    } on ApiError catch (e) {
      ref.invalidate(offersProvider);
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
    } finally {
      if (mounted) {
        setState(() => _working = false);
      }
    }
  }

  /// _decline turns the offer down (no penalty is shown or implied here; the server keeps the rules).
  Future<void> _decline() async {
    setState(() => _working = true);
    try {
      await ref.read(apiProvider).post('$_path/decline');
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
    } finally {
      ref.invalidate(offersProvider);
      if (mounted) {
        setState(() => _working = false);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final Map<String, dynamic> o = widget.offer;
    final int cash = asInt(o['cash_to_collect_paise']);
    final String clock = '${_left ~/ 60}:${(_left % 60).toString().padLeft(2, '0')}';
    final String service = serviceName(o['service']);
    final String vehicle = asString(o['vehicle']);
    final bool parcel = asString(o['kind']) == 'parcel';
    return Semantics(
      liveRegion: true,
      container: true,
      child: Material(
        type: MaterialType.transparency,
        child: HlCard(
          child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
            Row(children: <Widget>[
              HlLottie(catalogueKey: 'pilot.offer.incoming', size: 40, semanticLabel: tr('New order')),
              SizedBox(width: t.space.sm),
              Expanded(child: Text(service.isEmpty ? tr('New order') : service, style: t.type.heading)),
              Flexible(child: Text(tr('Answer in {clock}', {'clock': clock}), style: t.type.caption, textAlign: TextAlign.end)),
            ]),
            SizedBox(height: t.space.md),
            Text(formatRupees(asInt(o['earning_paise'])), style: t.type.bigNumber),
            Text(tr('you earn for this order'), style: t.type.caption),
            SizedBox(height: t.space.md),
            _leg(t, FluentIcons.building_shop_24_regular, asString(o['store_name']), tr('{d} from you', {'d': formatDistance(asInt(o['pilot_distance_m']))})),
            _leg(t, FluentIcons.home_24_filled, asString(o['drop_area'], tr('Customer')), tr('{d} ride', {'d': formatDistance(asInt(o['trip_distance_m']))})),
            if (parcel && vehicle.isNotEmpty) _leg(t, vehicleIcon(vehicle), vehicleWords(vehicle), tr('The sender booked this vehicle')),
            if (cash > 0) _leg(t, FluentIcons.payment_24_regular, tr('Collect {amount} cash', {'amount': formatRupees(cash)}), tr('The customer pays at the door')),
            if (asBool(o['pro_only'])) _leg(t, FluentIcons.shield_checkmark_24_regular, tr('High-value order'), tr('Seal the bag and take a handover photo')),
            _leg(t, FluentIcons.coin_multiple_24_regular, tokenWords(asInt(o['dispatch_tokens_paise'])), tr('Taken only when you deliver; freed if the order is cancelled')),
            SizedBox(height: t.space.lg),
            SlideToConfirm(label: tr('Slide to accept'), busy: _working, enabled: _left > 0, onConfirmed: _accept),
            SizedBox(height: t.space.sm),
            SecondaryButton(label: tr('Decline'), onPressed: _working ? null : _decline),
          ]),
        ),
      ),
    );
  }

  /// _leg is one line of the offer: an icon, the place and a quiet detail.
  Widget _leg(HlThemeData t, IconData icon, String title, String detail) {
    return Padding(
      padding: EdgeInsets.only(top: t.space.sm),
      child: Row(children: <Widget>[
        Icon(icon, size: 20, color: t.colors.ink2),
        SizedBox(width: t.space.sm),
        Expanded(
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
            Text(title, maxLines: 1, overflow: TextOverflow.ellipsis, style: t.type.label),
            Text(detail, style: t.type.caption),
          ]),
        ),
      ]),
    );
  }
}

/// DemandCard shows the busiest nearby areas of the last half hour (order counts only, never a
/// customer or a shop's sales) so a waiting pilot can move closer to where orders come from.
class DemandCard extends ConsumerWidget {
  /// Creates the card.
  const DemandCard({super.key, required this.vehicle});

  /// vehicle picks the maps app's travel mode.
  final String vehicle;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final HlThemeData t = context.hl;
    final Map<String, dynamic>? d = ref.watch(demandProvider).value;
    final List<Map<String, dynamic>> cells = asMapList(d?['cells'])..sort((Map<String, dynamic> a, Map<String, dynamic> b) => asInt(b['orders']).compareTo(asInt(a['orders'])));
    if (cells.isEmpty) {
      return const SizedBox.shrink();
    }
    final int peak = asInt(cells.first['orders'], 1);
    return Padding(
      padding: EdgeInsets.only(top: t.space.lg),
      child: Container(
        padding: EdgeInsets.all(t.space.lg),
        decoration: BoxDecoration(
          gradient: const LinearGradient(begin: Alignment.topLeft, end: Alignment.bottomRight, colors: <Color>[Color(0xFFFFF1E6), Color(0xFFFDE7F1)]),
          borderRadius: BorderRadius.circular(22),
        ),
        child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          Row(children: <Widget>[
            Expanded(
              child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                Text(tr('Busy near you'), style: t.type.heading.copyWith(color: HlBrand.indigo)),
                Text(tr('Orders placed in the last {m} minutes', {'m': asInt(d?['minutes'], 30)}), style: t.type.caption),
              ]),
            ),
            const MascotView(pose: MascotPose.newOrderAlert, size: 56),
          ]),
          SizedBox(height: t.space.sm),
          for (final (int i, Map<String, dynamic> c) in cells.take(4).indexed)
            Padding(
              padding: EdgeInsets.only(top: t.space.xs),
              child: Row(children: <Widget>[
                SizedBox(width: 74, child: Text(tr('Area {n}', {'n': i + 1}), style: t.type.label)),
                Expanded(
                  child: ClipRRect(
                    borderRadius: BorderRadius.circular(6),
                    child: LinearProgressIndicator(value: asInt(c['orders']) / peak, minHeight: 10, backgroundColor: Colors.white, color: HlBrand.magenta),
                  ),
                ),
                SizedBox(width: t.space.sm),
                Text(tr('{n} orders', {'n': asInt(c['orders'])}), style: t.type.caption),
                IconButton(
                  tooltip: tr('Directions'),
                  icon: Icon(FluentIcons.navigation_24_regular, color: HlBrand.violet),
                  onPressed: () => openExternal(mapsLink(asDouble(c['lat']), asDouble(c['lng']), vehicle)),
                ),
              ]),
            ),
        ]),
      ),
    );
  }
}

/// asDouble reads a number as a double.
double asDouble(Object? v) => v is num ? v.toDouble() : double.tryParse(asString(v)) ?? 0;
