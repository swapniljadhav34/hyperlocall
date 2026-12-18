// One trip: go to the store, pick up with the store's code (and the bag's seal number for high-value
// goods; photos and helpers for parcels), ride to the customer, then hand over with the customer's
// code (a photo for high-value goods). The live map shows the road still to ride. Picked up and
// Delivered are slides, never a stray tap. A receiver paying a parcel by UPI scans a QR code on the
// pilot's phone, and the handover waits for the bank's confirmation. A parcel that cannot be
// delivered goes back to its sender, who gives the pilot a return code. The customer's phone number
// is never shown: the pilot messages through the app.

import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';
import 'package:qr_flutter/qr_flutter.dart';

import '../router.dart';
import '../state.dart';
import '../ui/live_map.dart';
import '../ui/sos.dart';

/// rtoReasons are why a parcel goes back to its sender (the server's words), with what the pilot reads.
Map<String, String> rtoReasons() => <String, String>{
      'receiver_unreachable': tr('Receiver cannot be reached'),
      'receiver_refused': tr('Receiver refused the parcel'),
      'address_wrong': tr('Address is wrong'),
    };

/// JobScreen is one order the pilot carries.
class JobScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const JobScreen({super.key, required this.orderId});

  /// orderId is the order.
  final String orderId;

  @override
  ConsumerState<JobScreen> createState() => _JobScreenState();
}

/// _JobScreenState loads the job and runs each step.
class _JobScreenState extends ConsumerState<JobScreen> {
  /// _job is the latest view of the order.
  late Future<Map<String, dynamic>> _job = _fetch();

  /// _code is the code typed at the store, at the door or back at the sender.
  final TextEditingController _code = TextEditingController();

  /// _seal is the tamper-evident bag's seal number (high-value goods).
  final TextEditingController _seal = TextEditingController();

  /// _photos are uploaded proof photo ids for this step.
  final List<String> _photos = <String>[];

  /// _helpers is how many helpers came (parcels with helpers booked).
  int _helpers = 0;

  /// _working is true while a step runs.
  bool _working = false;

  /// _path is the job's server address.
  String get _path => '/v1/pilot/jobs/${Uri.encodeComponent(widget.orderId)}';

  @override
  void dispose() {
    _code.dispose();
    _seal.dispose();
    super.dispose();
  }

  /// _fetch reads the job.
  Future<Map<String, dynamic>> _fetch() async => asMap((await ref.read(apiProvider).get(_path))['job']);

  /// _reload reads the job again and clears what was typed for the last step.
  void _reload() {
    _code.clear();
    _photos.clear();
    setState(() {
      _job = _fetch();
    });
  }

  /// _run runs one step; [then] runs after it succeeds.
  Future<void> _run(Future<void> Function() step, {String? done, Future<void> Function()? then}) async {
    setState(() => _working = true);
    try {
      await step();
      ref.invalidate(jobsProvider);
      ref.invalidate(cashProvider);
      ref.invalidate(creditsProvider);
      if (mounted && done != null) {
        showHlToast(context, done);
      }
      if (then != null) {
        await then();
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

  /// _takePhoto takes a proof photo with the camera and uploads it.
  Future<void> _takePhoto() async {
    final HlServices s = ref.read(servicesProvider);
    final TakenPhoto? photo = await s.camera.take();
    if (photo == null) {
      return;
    }
    try {
      final Map<String, dynamic> media = await s.api.uploadImage(photo.bytes, filename: photo.name, purpose: 'proof');
      if (mounted) {
        setState(() => _photos.add(asString(media['id'])));
      }
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
    }
  }

  /// _pickUp collects the order with the store's code. When the store packed labelled bags, the
  /// rider first enters every bag's label (the server checks them against what the store packed).
  Future<void> _pickUp(Map<String, dynamic> j) async {
    final int bagCount = asInt(j['bag_count']);
    List<String> bags = <String>[];
    if (bagCount > 0) {
      final List<String>? got = await showHlSheet<List<String>>(
        context,
        builder: (BuildContext c) => BagLabelsForm(
          title: bagCount == 1 ? tr('1 bag to collect') : tr('{n} bags to collect', {'n': '$bagCount'}),
          body: tr('Type the label on every bag the store hands you.'),
          confirm: tr('Pick up'),
          expected: bagCount,
        ),
      );
      if (got == null || !mounted) {
        return;
      }
      bags = got;
    }
    await _collect(j, bags);
  }

  /// _collect sends the pickup.
  Future<void> _collect(Map<String, dynamic> j, List<String> bags) => _run(() async {
        await ref.read(apiProvider).post('$_path/pickup', body: <String, dynamic>{
          'code': _code.text.trim(),
          if (bags.isNotEmpty) 'scanned_bag_qrs': bags,
          if (_seal.text.trim().isNotEmpty) 'seal_number': _seal.text.trim().toUpperCase(),
          if (asString(j['kind']) == 'parcel') 'photo_ids': List<String>.of(_photos),
          if (asString(j['kind']) == 'parcel') 'helpers': _helpers,
        });
      }, done: tr('Picked up. Ride safe.'), then: () async => _reload());

  /// _deliver hands the order over with the customer's code. The position is sent first, because
  /// the server allows a delivery only at the door.
  Future<void> _deliver() => _run(() async {
        await ref.read(sharerProvider).sendNow();
        await ref.read(apiProvider).post('$_path/deliver', body: <String, dynamic>{
          'code': _code.text.trim(),
          if (_photos.isNotEmpty) 'photo_id': _photos.last,
        });
      }, then: () async {
        if (mounted) {
          await showHlSheet<void>(context, builder: (BuildContext c) => const _Done());
        }
        if (mounted) {
          context.go('/duty');
        }
      });

  /// _refused records that the customer refused the order at the door, then asks for the store's
  /// return code when the goods are back.
  Future<void> _refused(Map<String, dynamic> j) async {
    final bool? sure = await showHlSheet<bool>(context, builder: (BuildContext c) {
      final HlThemeData t = c.hl;
      return Padding(
        padding: EdgeInsets.all(t.space.xl),
        child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          Text(tr('Customer refused the order?'), style: t.type.title),
          SizedBox(height: t.space.sm),
          Text(tr('Use this only at the door. You then take the goods back to {store}.', {'store': asString(j['store_name'])}), style: t.type.body),
          SizedBox(height: t.space.lg),
          SlideToConfirm(label: tr('Slide: customer refused'), danger: true, onConfirmed: () async => Navigator.of(c).pop(true)),
          SizedBox(height: t.space.sm),
          SecondaryButton(label: tr('Go back'), onPressed: () => Navigator.of(c).pop(false)),
        ]),
      );
    });
    if (sure != true || !mounted) {
      return;
    }
    await _run(() async {
      await ref.read(sharerProvider).sendNow();
      await ref.read(apiProvider).post('$_path/refused');
    }, then: () async {
      if (mounted) {
        await showHlSheet<void>(context, builder: (BuildContext c) => _BackToStore(orderId: widget.orderId, storeName: asString(j['store_name'])));
      }
    });
  }

  /// _returnToSender asks why a parcel cannot be delivered (no reason is preselected) and turns it
  /// back to its sender.
  Future<void> _returnToSender() async {
    final String? reason = await showHlSheet<String>(context, builder: (BuildContext c) {
      final HlThemeData t = c.hl;
      return Padding(
        padding: EdgeInsets.all(t.space.xl),
        child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          Text(tr('Cannot deliver this parcel?'), style: t.type.title),
          SizedBox(height: t.space.sm),
          Text(tr('Say why. You then take it back to the sender, who gives you a return code and pays you the return fee.'), style: t.type.body),
          SizedBox(height: t.space.lg),
          for (final MapEntry<String, String> r in rtoReasons().entries) ...<Widget>[
            SecondaryButton(key: ValueKey<String>('rto-${r.key}'), label: r.value, onPressed: () => Navigator.of(c).pop(r.key)),
            SizedBox(height: t.space.sm),
          ],
          SecondaryButton(label: tr('Go back'), onPressed: () => Navigator.of(c).pop()),
        ]),
      );
    });
    if (reason == null || !mounted) {
      return;
    }
    await _run(() async {
      await ref.read(sharerProvider).sendNow();
      await ref.read(apiProvider).post('$_path/rto', body: <String, dynamic>{'reason': reason});
    }, done: tr('Take the parcel back to the sender.'), then: () async => _reload());
  }

  /// _backWithSender hands the parcel back with the sender's return code.
  Future<void> _backWithSender() => _run(() async {
        await ref.read(apiProvider).post('$_path/rto/done', body: <String, dynamic>{'code': _code.text.trim()});
      }, done: tr('Parcel is back with the sender. They pay you the return fee directly.'), then: () async {
        if (mounted) {
          context.go('/duty');
        }
      });

  /// _showUpiCode shows the receiver a UPI QR code for the parcel (to the platform's UPI ID) and
  /// waits for the bank to confirm it.
  Future<void> _showUpiCode() async {
    try {
      final Map<String, dynamic> pay = await ref.read(apiProvider).post('$_path/collect');
      if (!mounted) {
        return;
      }
      await showHlSheet<void>(context, builder: (BuildContext c) => _UpiCodeSheet(pay: pay, jobPath: _path));
      if (mounted) {
        _reload();
      }
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
    }
  }

  /// _chat opens the order chat with the customer (numbers are never shared).
  void _chat() {
    showHlSheet<void>(
      context,
      builder: (BuildContext c) => OrderChatSheet(
        api: ref.read(apiProvider),
        orderId: widget.orderId,
        me: 'pilot',
        quickReplies: <String>[tr('I am at the gate'), tr('I am on the way'), tr('Please come down')],
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return HlPage(
      title: tr('Trip'),
      onBack: () => goBack(context, 'job'),
      actions: <Widget>[SosButton(orderId: widget.orderId)],
      body: HlLoaded<Map<String, dynamic>>(
        future: _job,
        onRetry: _reload,
        builder: (BuildContext c, Map<String, dynamic> j) {
          final String status = asString(j['status']);
          final bool atStore = beforePickup(status);
          final bool rto = status == 'returning_to_sender';
          final bool parcel = asString(j['kind']) == 'parcel';
          final String service = serviceName(j['service']);
          return ListView(padding: EdgeInsets.fromLTRB(t.space.lg, 0, t.space.lg, t.space.xxl), children: <Widget>[
            Row(children: <Widget>[
              Expanded(child: Text('#${asString(j['code'])}', style: t.type.display)),
              StatusPill(text: jobStatusWords(status), colour: atStore || rto ? t.colors.link : t.colors.accent),
            ]),
            if (service.isNotEmpty) Text(service, style: t.type.caption),
            if (asBool(j['pro_only'])) Text(tr('High-value order: seal the bag at pickup and take a photo at handover.'), style: t.type.caption),
            SizedBox(height: t.space.md),
            JobMap(key: ValueKey<String>('map-$status'), orderId: widget.orderId),
            if (rto)
              StepLine(steps: <StepItem>[
                StepItem(title: tr('Could not deliver'), state: StepPhase.done),
                StepItem(title: tr('Ride back to the sender'), state: StepPhase.current),
                StepItem(title: tr('Hand back with their return code'), state: StepPhase.future),
              ])
            else
              StepLine(steps: <StepItem>[
                StepItem(title: parcel ? tr('Go to the pickup') : tr('Go to the store'), state: atStore ? StepPhase.current : StepPhase.done),
                StepItem(title: tr('Pick up with the code'), state: atStore ? StepPhase.future : StepPhase.done),
                StepItem(title: tr('Ride to the customer'), state: status == 'picked_up' ? StepPhase.current : (status == 'arriving' ? StepPhase.done : StepPhase.future)),
                StepItem(title: tr('Hand over with their code'), state: status == 'arriving' ? StepPhase.current : StepPhase.future),
              ]),
            SizedBox(height: t.space.lg),
            if (rto) ..._senderStep(t, j) else if (atStore) ..._storeStep(t, j, status) else ..._doorStep(t, j),
          ]);
        },
      ),
    );
  }

  /// _storeStep is everything at the store: where it is, and the pickup.
  List<Widget> _storeStep(HlThemeData t, Map<String, dynamic> j, String status) {
    final Map<String, dynamic> at = asMap(j['store_location']);
    final bool parcel = asString(j['kind']) == 'parcel';
    final int booked = asInt(j['helpers']);
    final bool needSeal = asBool(j['pro_only']);
    final bool ready = status == 'ready' || parcel;
    return <Widget>[
      _placeCard(t, FluentIcons.building_shop_24_regular, asString(j['store_name']), asString(j['store_address']), at, asString(j['vehicle'])),
      if (asBool(j['direct_pay']) && asInt(j['from_store_paise']) > 0)
        _moneyLine(t, tr('Collect {amount} from the store', {'amount': formatRupees(asInt(j['from_store_paise']))}), tr('The delivery fee the store pays you. It is yours to keep.')),
      SizedBox(height: t.space.lg),
      if (!ready)
        HlCard(
          colour: t.colors.recess,
          child: Text(tr('The store is packing. You can pick up when it marks the order ready.'), style: t.type.body),
        )
      else ...<Widget>[
        Text(tr('Pick up'), style: t.type.heading),
        Text(parcel ? tr('Ask the sender for the pickup code.') : tr('Ask the store for the pickup code.'), style: t.type.caption),
        SizedBox(height: t.space.sm),
        HlField(controller: _code, hint: tr('Pickup code'), keyboard: TextInputType.number, formatters: <TextInputFormatter>[FilteringTextInputFormatter.digitsOnly], maxLength: 6),
        if (needSeal) ...<Widget>[
          SizedBox(height: t.space.sm),
          HlField(
            controller: _seal,
            hint: tr('Seal number on the bag'),
            formatters: <TextInputFormatter>[FilteringTextInputFormatter.allow(RegExp(r'[A-Za-z0-9-]'))],
            maxLength: 32,
          ),
        ],
        if (parcel) ...<Widget>[
          SizedBox(height: t.space.sm),
          _photoRow(t, tr('Photos of the goods (at least one)')),
          if (booked > 0) ...<Widget>[
            SizedBox(height: t.space.sm),
            Row(children: <Widget>[
              Expanded(child: Text(tr('Helpers with you (booked: {n})', {'n': booked}), style: t.type.label)),
              HlIconButton(icon: FluentIcons.subtract_24_regular, label: tr('One helper less'), filled: false, onPressed: _helpers == 0 ? null : () => setState(() => _helpers--)),
              Padding(padding: EdgeInsets.symmetric(horizontal: t.space.sm), child: Text('$_helpers', style: t.type.title)),
              HlIconButton(icon: FluentIcons.add_24_regular, label: tr('One helper more'), filled: false, onPressed: _helpers >= 6 ? null : () => setState(() => _helpers++)),
            ]),
          ],
        ],
        SizedBox(height: t.space.lg),
        SlideToConfirm(label: tr('Slide when picked up'), busy: _working, onConfirmed: () => _pickUp(j)),
      ],
    ];
  }

  /// _doorStep is everything at the customer: where to go, money to collect, and the handover.
  List<Widget> _doorStep(HlThemeData t, Map<String, dynamic> j) {
    final Map<String, dynamic> a = asMap(j['address']);
    final String place = <String>[asString(a['line1']), asString(a['line2']), asString(a['landmark']), asString(a['city']), asString(a['pincode'])]
        .where((String s) => s.isNotEmpty)
        .join(', ');
    final String note = <String>[asString(a['instructions']), asString(j['instructions'])].where((String s) => s.isNotEmpty).join(' · ');
    final int cash = asInt(j['cash_to_collect_paise']);
    final int upi = asInt(j['upi_to_collect_paise']);
    final int forYou = asBool(j['direct_pay']) ? asInt(j['collect_for_you_paise']) : 0;
    final bool needPhoto = asBool(j['pro_only']);
    final bool parcel = asString(j['kind']) == 'parcel';
    final List<Map<String, dynamic>> stops = asMapList(j['parcel_stops']);
    return <Widget>[
      _placeCard(t, FluentIcons.home_24_filled, asString(a['receiver_name'], tr('Customer')), place, asMap(j['drop_location']), asString(j['vehicle'])),
      if (note.isNotEmpty) Padding(padding: EdgeInsets.only(top: t.space.sm), child: Text(tr('Note: {note}', {'note': note}), style: t.type.body)),
      if (cash > 0) _moneyLine(t, tr('Collect {amount} cash', {'amount': formatRupees(cash)}), tr('For the order. Hand it to the store or deposit it from Money.')),
      if (upi > 0) ...<Widget>[
        _moneyLine(t, tr('Collect {amount} by UPI', {'amount': formatRupees(upi)}), tr('The receiver scans the code on your phone. Hand over after the bank confirms it.')),
        SizedBox(height: t.space.sm),
        SecondaryButton(key: const ValueKey<String>('show-upi'), label: tr('Show UPI code'), icon: FluentIcons.qr_code_24_regular, onPressed: _working ? null : _showUpiCode),
      ],
      if (forYou > 0) _moneyLine(t, tr('Collect {amount} for you', {'amount': formatRupees(forYou)}), tr('The delivery fee and tip the customer pays you directly.')),
      SizedBox(height: t.space.md),
      Row(children: <Widget>[
        Expanded(child: SecondaryButton(label: tr('Message'), icon: FluentIcons.chat_24_regular, onPressed: _chat)),
        SizedBox(width: t.space.sm),
        Expanded(
          child: parcel
              ? SecondaryButton(key: const ValueKey<String>('rto'), label: tr('Cannot deliver'), icon: FluentIcons.arrow_undo_24_regular, danger: true, onPressed: _working ? null : _returnToSender)
              : SecondaryButton(label: tr('Refused'), icon: FluentIcons.prohibited_24_regular, danger: true, onPressed: _working ? null : () => _refused(j)),
        ),
      ]),
      if (stops.isNotEmpty) ...<Widget>[
        SizedBox(height: t.space.lg),
        Text(tr('Stops'), style: t.type.heading),
        for (final Map<String, dynamic> s in stops) _stopRow(t, s),
      ],
      SizedBox(height: t.space.lg),
      Text(tr('Hand over'), style: t.type.heading),
      Text(tr('Ask the customer for their delivery code. Never hand over without it.'), style: t.type.caption),
      SizedBox(height: t.space.sm),
      HlField(controller: _code, hint: tr('Customer’s code'), keyboard: TextInputType.number, formatters: <TextInputFormatter>[FilteringTextInputFormatter.digitsOnly], maxLength: 6),
      if (needPhoto) ...<Widget>[SizedBox(height: t.space.sm), _photoRow(t, tr('Handover photo (required)'))],
      SizedBox(height: t.space.lg),
      SlideToConfirm(label: tr('Slide when delivered'), busy: _working, onConfirmed: _deliver),
    ];
  }

  /// _senderStep is a parcel going back: where the sender is, and the hand-back with their code.
  List<Widget> _senderStep(HlThemeData t, Map<String, dynamic> j) {
    final String reason = rtoReasons()[asString(j['rto_reason'])] ?? '';
    return <Widget>[
      _placeCard(t, FluentIcons.arrow_undo_24_regular, tr('Back to the sender'), asString(j['store_address']), asMap(j['store_location']), asString(j['vehicle'])),
      if (reason.isNotEmpty) Padding(padding: EdgeInsets.only(top: t.space.sm), child: Text(tr('Why: {reason}', {'reason': reason}), style: t.type.body)),
      _moneyLine(t, tr('The sender pays you the return fee'), tr('Directly to you, when you hand the parcel back. No tokens are used for the way back.')),
      SizedBox(height: t.space.lg),
      Text(tr('Hand back'), style: t.type.heading),
      Text(tr('Ask the sender for the return code.'), style: t.type.caption),
      SizedBox(height: t.space.sm),
      HlField(controller: _code, hint: tr('Return code'), keyboard: TextInputType.number, formatters: <TextInputFormatter>[FilteringTextInputFormatter.digitsOnly], maxLength: 6),
      SizedBox(height: t.space.lg),
      SlideToConfirm(label: tr('Slide when handed back'), busy: _working, onConfirmed: _backWithSender),
    ];
  }

  /// _placeCard shows a place with a Directions button (opens the maps app).
  Widget _placeCard(HlThemeData t, IconData icon, String title, String detail, Map<String, dynamic> at, String vehicle) {
    final LatLng? p = latLngOf(at);
    return HlCard(
      child: Row(children: <Widget>[
        IconBadge(icon: icon, colour: t.colors.accent, size: 44),
        SizedBox(width: t.space.md),
        Expanded(
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
            Text(title, style: t.type.label),
            if (detail.isNotEmpty) Text(detail, style: t.type.caption),
          ]),
        ),
        if (p != null) HlIconButton(icon: FluentIcons.navigation_24_regular, label: tr('Directions'), onPressed: () => openExternal(mapsLink(p.latitude, p.longitude, vehicle))),
      ]),
    );
  }

  /// _moneyLine is money the pilot collects at this step.
  Widget _moneyLine(HlThemeData t, String title, String detail) {
    return Padding(
      padding: EdgeInsets.only(top: t.space.sm),
      child: HlCard(
        colour: t.colors.tint(t.colors.success, 0.14),
        child: Row(children: <Widget>[
          Icon(FluentIcons.payment_24_regular, color: t.colors.success),
          SizedBox(width: t.space.md),
          Expanded(
            child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
              Text(title, style: t.type.heading),
              Text(detail, style: t.type.caption),
            ]),
          ),
        ]),
      ),
    );
  }

  /// _photoRow shows how many proof photos are taken and a camera button.
  Widget _photoRow(HlThemeData t, String label) {
    return Row(children: <Widget>[
      Icon(_photos.isEmpty ? FluentIcons.camera_24_regular : FluentIcons.checkmark_circle_24_filled, color: _photos.isEmpty ? t.colors.ink2 : t.colors.success),
      SizedBox(width: t.space.sm),
      Expanded(child: Text(_photos.isEmpty ? label : tr('{n} photos taken', {'n': _photos.length}), style: t.type.label)),
      SecondaryButton(label: tr('Take photo'), icon: FluentIcons.camera_24_regular, compact: true, onPressed: _working ? null : _takePhoto),
    ]);
  }

  /// _stopRow is one stop of a parcel; an open stop is finished with the code given there.
  Widget _stopRow(HlThemeData t, Map<String, dynamic> s) {
    final bool done = asBool(s['done']);
    final int seq = asInt(s['seq']);
    return Padding(
      padding: EdgeInsets.only(top: t.space.sm),
      child: HlCard(
        child: Row(children: <Widget>[
          Icon(done ? FluentIcons.checkmark_circle_24_filled : FluentIcons.radio_button_24_regular, color: done ? t.colors.success : t.colors.ink2),
          SizedBox(width: t.space.md),
          Expanded(child: Text(tr('Stop {n} · {name}', {'n': seq, 'name': asString(s['contact_name'], asString(s['kind']))}), style: t.type.label)),
          if (!done)
            SecondaryButton(
              label: tr('Done here'),
              compact: true,
              onPressed: _working
                  ? null
                  : () => _run(() async {
                        await ref.read(sharerProvider).sendNow();
                        await ref.read(apiProvider).post('$_path/stops/$seq', body: <String, dynamic>{
                          'code': _code.text.trim(),
                          if (_photos.isNotEmpty) 'photo_id': _photos.last,
                        });
                      }, done: tr('Stop finished.'), then: () async => _reload()),
            ),
        ]),
      ),
    );
  }
}

/// _UpiCodeSheet shows the receiver a fixed-amount UPI QR code and checks every few seconds whether
/// the bank has confirmed the payment (the pilot's word never counts).
class _UpiCodeSheet extends ConsumerStatefulWidget {
  /// Creates the sheet.
  const _UpiCodeSheet({required this.pay, required this.jobPath});

  /// pay is the server's answer ({reference, amount_paise, upi_link}).
  final Map<String, dynamic> pay;

  /// jobPath is the job's server address.
  final String jobPath;

  @override
  ConsumerState<_UpiCodeSheet> createState() => _UpiCodeSheetState();
}

/// _UpiCodeSheetState polls the job until the payment is confirmed.
class _UpiCodeSheetState extends ConsumerState<_UpiCodeSheet> {
  /// _poll checks the payment now and then.
  Timer? _poll;

  /// _paid is true once the bank confirmed it.
  bool _paid = false;

  @override
  void initState() {
    super.initState();
    _poll = Timer.periodic(const Duration(seconds: 5), (_) => _check());
  }

  @override
  void dispose() {
    _poll?.cancel();
    super.dispose();
  }

  /// _check reads the job: nothing left to collect by UPI means the bank confirmed it.
  Future<void> _check() async {
    try {
      final Map<String, dynamic> j = asMap((await ref.read(apiProvider).get(widget.jobPath))['job']);
      if (mounted && asInt(j['upi_to_collect_paise']) == 0) {
        _poll?.cancel();
        setState(() => _paid = true);
      }
    } on ApiError {
      // Try again on the next tick.
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final String link = asString(widget.pay['upi_link']);
    return Padding(
      padding: EdgeInsets.all(t.space.xl),
      child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
        Text(tr('Scan to pay {amount}', {'amount': formatRupees(asInt(widget.pay['amount_paise']))}), style: t.type.title, textAlign: TextAlign.center),
        SizedBox(height: t.space.md),
        if (_paid)
          Column(children: <Widget>[
            HlLottie(catalogueKey: 'pilot.trip.delivered', size: 120, semanticLabel: tr('Payment received')),
            Text(tr('Payment received. You can hand over now.'), style: t.type.heading, textAlign: TextAlign.center),
          ])
        else if (link.isNotEmpty)
          Center(
            child: Container(
              padding: EdgeInsets.all(t.space.md),
              decoration: BoxDecoration(color: t.colors.ink, borderRadius: BorderRadius.circular(t.radius.md)),
              child: Semantics(
                label: tr('UPI payment code'),
                child: QrImageView(
                  data: link,
                  size: 220,
                  backgroundColor: t.colors.ink,
                  eyeStyle: QrEyeStyle(eyeShape: QrEyeShape.square, color: t.colors.surface),
                  dataModuleStyle: QrDataModuleStyle(dataModuleShape: QrDataModuleShape.square, color: t.colors.surface),
                ),
              ),
            ),
          ),
        SizedBox(height: t.space.sm),
        Text(tr('Reference {ref}', {'ref': asString(widget.pay['reference'])}), style: t.type.caption, textAlign: TextAlign.center),
        if (!_paid) Text(tr('Waiting for the bank to confirm. Do not hand over on a payment screen alone.'), style: t.type.caption, textAlign: TextAlign.center),
        SizedBox(height: t.space.lg),
        if (!_paid) SecondaryButton(label: tr('Check now'), icon: FluentIcons.arrow_clockwise_24_regular, onPressed: _check),
        SizedBox(height: t.space.sm),
        PrimaryPill(label: tr('Close'), onPressed: () => Navigator.of(context).pop()),
      ]),
    );
  }
}

/// _Done is the short celebration after a delivery.
class _Done extends StatelessWidget {
  /// Creates the sheet.
  const _Done();

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return Padding(
      padding: EdgeInsets.all(t.space.xl),
      child: Column(mainAxisSize: MainAxisSize.min, children: <Widget>[
        HlLottie(catalogueKey: 'pilot.trip.delivered', size: 140, semanticLabel: tr('Delivered')),
        Text(tr('Delivered. Well done!'), style: t.type.title),
        SizedBox(height: t.space.lg),
        PrimaryPill(label: tr('Back to duty'), onPressed: () => Navigator.of(context).pop()),
      ]),
    );
  }
}

/// _BackToStore asks for the store's return code when a refused order's goods are back.
class _BackToStore extends ConsumerStatefulWidget {
  /// Creates the sheet.
  const _BackToStore({required this.orderId, required this.storeName});

  /// orderId is the refused order.
  final String orderId;

  /// storeName is where the goods go back.
  final String storeName;

  @override
  ConsumerState<_BackToStore> createState() => _BackToStoreState();
}

/// _BackToStoreState holds the code field.
class _BackToStoreState extends ConsumerState<_BackToStore> {
  /// _code is the store's return code.
  final TextEditingController _code = TextEditingController();

  /// _working is true while the code is checked.
  bool _working = false;

  @override
  void dispose() {
    _code.dispose();
    super.dispose();
  }

  /// _send checks the code; the store's own confirmation works too, if the pilot cannot get it.
  Future<void> _send() async {
    setState(() => _working = true);
    try {
      await ref.read(apiProvider).post('/v1/pilot/jobs/${Uri.encodeComponent(widget.orderId)}/back-at-store', body: <String, dynamic>{'code': _code.text.trim()});
      ref.invalidate(jobsProvider);
      if (mounted) {
        showHlToast(context, tr('Goods are back at the store. You are paid for the ride back.'));
        Navigator.of(context).pop();
        context.go('/duty');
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
    return Padding(
      padding: EdgeInsets.all(t.space.xl),
      child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
        Text(tr('Take the goods back to {store}', {'store': widget.storeName}), style: t.type.title),
        SizedBox(height: t.space.sm),
        Text(tr('Hand them over and ask the store for the return code. The store can also confirm from its own app.'), style: t.type.body),
        SizedBox(height: t.space.md),
        HlField(controller: _code, hint: tr('Return code'), keyboard: TextInputType.number, formatters: <TextInputFormatter>[FilteringTextInputFormatter.digitsOnly], maxLength: 6),
        SizedBox(height: t.space.lg),
        PrimaryPill(label: tr('Goods handed back'), icon: FluentIcons.checkmark_24_regular, phase: _working ? ButtonPhase.loading : ButtonPhase.idle, onPressed: _working ? null : _send),
        SizedBox(height: t.space.sm),
        SecondaryButton(label: tr('Later'), onPressed: () => Navigator.of(context).pop()),
      ]),
    );
  }
}
