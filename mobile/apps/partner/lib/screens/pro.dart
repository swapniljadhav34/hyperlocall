// Pro mode for booked home services (Grooming, Repairs, Pet Care, Legal & Docs, Community visits):
// the day's jobs as pass cards; one job's page (confirm with a professional or turn it down with a
// reason — equal choices — start at the door with the customer's code and a before photo, ask the
// customer to approve an extra, finish with an after photo once the customer has paid the business
// directly); the job menu with fixed prices; and guarantee claims. Every page here exists only while
// a booking service is visible to the store (the router gates them).

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import '../router.dart';
import '../state.dart';
import '../ui.dart';
import 'print_jobs.dart';

/// doneJobStatuses are bookings that are finished or cancelled.
const Set<String> doneJobStatuses = <String>{'delivered', 'rated', 'settled', 'cancelled'};

/// openClaimStatuses are claims the business still has to answer.
const Set<String> openClaimStatuses = <String>{'open', 'revisit'};

/// jobStatusWords is the business's wording for a booking's status.
String jobStatusWords(String status) => switch (status) {
      'placed' => tr('New'),
      'accepted' => tr('Confirmed'),
      'started' => tr('In progress'),
      'delivered' || 'rated' || 'settled' => tr('Done'),
      'cancelled' => tr('Cancelled'),
      _ => status.replaceAll('_', ' '),
    };

/// jobStatusColour is a booking status's colour on its pill.
Color jobStatusColour(HlThemeData t, String status) => switch (status) {
      'placed' => t.colors.accent,
      'started' => t.colors.warning,
      'cancelled' => t.colors.danger,
      'delivered' || 'rated' || 'settled' => t.colors.success,
      _ => t.colors.link,
    };

/// serviceWords names a service key in the chosen language from the store's own service list.
String serviceWords(List<Map<String, dynamic>> services, String key) {
  for (final Map<String, dynamic> s in services) {
    if (asString(s['key']) == key) {
      return serviceName(s);
    }
  }
  return '';
}

/// placeWords says where a job happens.
String placeWords(bool atStore) => atStore ? tr('at your place') : tr('at the customer’s');

/// addressLine joins the parts of an address the server shares (the full one only once confirmed).
String addressLine(Object? raw) {
  final Map<String, dynamic> a = asMap(raw);
  return <String>[asString(a['line1']), asString(a['line2']), asString(a['landmark']), asString(a['city']), asString(a['pincode'])]
      .where((String s) => s.trim().isNotEmpty)
      .join(', ');
}

/// BookingsScreen is Pro mode's list: today's jobs, upcoming ones and finished ones, each as a pass
/// card. New bookings waiting for the business are marked.
class BookingsScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const BookingsScreen({super.key});

  @override
  ConsumerState<BookingsScreen> createState() => _BookingsScreenState();
}

/// _BookingsScreenState holds the chosen segment.
class _BookingsScreenState extends ConsumerState<BookingsScreen> {
  /// _lane is 0 today, 1 upcoming, 2 done.
  int _lane = 0;

  /// _laneOf puts a booking in a segment: anything not finished and due today or earlier is Today.
  int _laneOf(Map<String, dynamic> b, DateTime now) {
    if (doneJobStatuses.contains(asString(b['status']))) {
      return 2;
    }
    final DateTime? start = parseTime(b['slot_start']);
    final DateTime endOfToday = DateTime(now.year, now.month, now.day).add(const Duration(days: 1));
    return start == null || start.isBefore(endOfToday) ? 0 : 1;
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final Map<String, dynamic> me = ref.watch(meProvider).value ?? <String, dynamic>{};
    final List<Map<String, dynamic>> services = ref.watch(myServicesProvider).value ?? <Map<String, dynamic>>[];
    return HlPage(
      title: tr('Bookings'),
      onBack: () => goBack(context, 'bookings'),
      actions: <Widget>[
        if (canManage(me)) HlIconButton(key: const ValueKey<String>('to-menu'), icon: FluentIcons.book_open_24_regular, label: tr('Your services'), filled: false, onPressed: () => context.push('/service-menu')),
        if (canManage(me)) HlIconButton(key: const ValueKey<String>('to-claims'), icon: FluentIcons.shield_checkmark_24_regular, label: tr('Guarantee claims'), filled: false, onPressed: () => context.push('/claims')),
      ],
      body: RefreshIndicator(
        onRefresh: () async {
          ref.invalidate(bookingsProvider);
          await ref.read(bookingsProvider.future);
        },
        child: ref.watch(bookingsProvider).when(
              loading: () => const ListSkeleton(),
              error: (Object e, _) => HlErrorMessage(error: e, onRetry: () => ref.invalidate(bookingsProvider)),
              data: (List<Map<String, dynamic>> all) {
                final DateTime now = DateTime.now();
                final List<Map<String, dynamic>> shown = all.where((Map<String, dynamic> b) => _laneOf(b, now) == _lane).toList();
                if (_lane == 2) {
                  shown.sort((Map<String, dynamic> a, Map<String, dynamic> b) => asString(b['slot_start']).compareTo(asString(a['slot_start'])));
                }
                final int waiting = all.where((Map<String, dynamic> b) => asString(b['status']) == 'placed').length;
                return ListView(padding: EdgeInsets.fromLTRB(t.space.lg, 0, t.space.lg, t.space.xxl), children: <Widget>[
                  SegmentTabs(labels: <String>[tr('Today'), tr('Upcoming'), tr('Done')], index: _lane, onChanged: (int i) => setState(() => _lane = i)),
                  if (waiting > 0)
                    Padding(
                      padding: EdgeInsets.only(top: t.space.md),
                      child: Text(tr('{n} new booking(s) waiting for you', {'n': waiting}), style: t.type.label.copyWith(color: t.colors.accent)),
                    ),
                  SizedBox(height: t.space.md),
                  if (shown.isEmpty)
                    Padding(
                      padding: EdgeInsets.only(top: t.space.xxl),
                      child: StateMessage(lottieKey: 'cust.book.confirmed', title: _lane == 2 ? tr('No finished jobs yet.') : tr('No jobs here.')),
                    ),
                  for (final Map<String, dynamic> b in shown)
                    Padding(
                      padding: EdgeInsets.only(bottom: t.space.md),
                      child: JobPass(booking: b, serviceLabel: serviceWords(services, asString(b['service_key'])), onTap: () => context.push('/bookings/${asString(b['order_id'])}')),
                    ),
                ]);
              },
            ),
      ),
    );
  }
}

/// JobPass is one booking as a pass card: the big date numeral, the time, the job, where, who does
/// it and the status; extras still waiting for the customer are counted.
class JobPass extends StatelessWidget {
  /// Creates the card.
  const JobPass({super.key, required this.booking, required this.serviceLabel, this.onTap});

  /// booking is the list row from the server.
  final Map<String, dynamic> booking;

  /// serviceLabel is the service's name ('' when unknown).
  final String serviceLabel;

  /// onTap opens the job.
  final VoidCallback? onTap;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final Map<String, dynamic> b = booking;
    final String status = asString(b['status']);
    final DateTime? start = parseTime(b['slot_start']);
    final DateTime? end = parseTime(b['slot_end']);
    final int more = asInt(b['item_count']) - 1;
    final int waiting = asInt(b['extras_waiting']);
    final String pro = asString(b['professional_first_name']);
    return HlCard(
      onTap: onTap,
      semanticLabel: tr('Booking {code}', {'code': asString(b['code'])}),
      child: Row(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
        Container(
          width: 64,
          padding: EdgeInsets.symmetric(vertical: t.space.sm),
          decoration: BoxDecoration(color: jobStatusColour(t, status).withValues(alpha: 0.12), borderRadius: BorderRadius.circular(t.radius.md)),
          child: Column(children: <Widget>[
            Text(start == null ? '–' : '${start.day}', style: t.type.display.copyWith(color: jobStatusColour(t, status))),
            if (start != null) Text(formatDate(start).replaceFirst(RegExp(r'^\d+\s*'), ''), style: t.type.caption),
          ]),
        ),
        SizedBox(width: t.space.md),
        Expanded(
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
            Row(children: <Widget>[
              Expanded(child: Text('#${asString(b['code'])}', style: t.type.label)),
              StatusPill(text: jobStatusWords(status), colour: jobStatusColour(t, status)),
            ]),
            if (asString(b['item']).isNotEmpty)
              Text(more > 0 ? tr('{item} + {n} more', {'item': asString(b['item']), 'n': more}) : asString(b['item']), maxLines: 2, overflow: TextOverflow.ellipsis, style: t.type.heading),
            if (start != null) Text('${formatTime(start)}${end == null ? '' : ' – ${formatTime(end)}'} · ${placeWords(asBool(b['at_store']))}', style: t.type.body),
            if (serviceLabel.isNotEmpty) Text(serviceLabel, style: t.type.caption),
            if (addressLine(b['address']).isNotEmpty) Text(addressLine(b['address']), maxLines: 1, overflow: TextOverflow.ellipsis, style: t.type.caption),
            if (pro.isNotEmpty) Text(tr('With {name}', {'name': pro}), style: t.type.caption),
            if (waiting > 0) Text(tr('{n} extra(s) waiting for the customer', {'n': waiting}), style: t.type.caption.copyWith(color: t.colors.warning)),
            SizedBox(height: t.space.xs),
            Text(formatRupees(asInt(b['total_paise'])), style: t.type.price),
          ]),
        ),
      ]),
    );
  }
}

/// BookingScreen is one booked job and its next step.
class BookingScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const BookingScreen({super.key, required this.orderId});

  /// orderId is the booking's order id.
  final String orderId;

  @override
  ConsumerState<BookingScreen> createState() => _BookingScreenState();
}

/// _BookingScreenState runs the job's actions.
class _BookingScreenState extends ConsumerState<BookingScreen> {
  /// _working is true while an action runs.
  bool _working = false;

  /// _path is the booking's partner address.
  String get _path => '/v1/partner/bookings/${Uri.encodeComponent(widget.orderId)}';

  /// _reload reads the booking and the list again.
  void _reload() {
    ref.invalidate(bookingProvider(widget.orderId));
    ref.invalidate(bookingsProvider);
  }

  /// _post runs one action, says it is done and reloads. Returns true when it worked.
  Future<bool> _post(String action, Map<String, dynamic> body, String done) async {
    setState(() => _working = true);
    try {
      await ref.read(apiProvider).post('$_path/$action', body: body);
      _reload();
      if (mounted) {
        showHlToast(context, done);
      }
      return true;
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
      return false;
    } finally {
      if (mounted) {
        setState(() => _working = false);
      }
    }
  }

  /// _accept confirms the booking. An owner or manager chooses who does it ("Anyone free" lets the
  /// server pick, the customer's preferred professional first); a professional takes it themselves.
  Future<void> _accept(Map<String, dynamic> b) async {
    final Map<String, dynamic> me = ref.read(meProvider).value ?? <String, dynamic>{};
    String pro = '';
    if (canManage(me)) {
      final String? chosen = await showHlSheet<String>(context, builder: (BuildContext c) => _ProPicker(preferredId: asString(b['preferred_pro_id'])));
      if (chosen == null || !mounted) {
        return;
      }
      pro = chosen;
    }
    await _post('accept', <String, dynamic>{if (pro.isNotEmpty) 'professional_id': pro}, tr('Booking confirmed. The customer has been told.'));
  }

  /// _decline turns the booking down with a reason the customer sees.
  Future<void> _decline() async {
    final String? reason = await showHlSheet<String>(
      context,
      builder: (BuildContext c) => ReasonSheet(
        title: tr('Turn down this booking'),
        note: tr('The customer is told at once and pays nothing.'),
        reasons: <String>[tr('No professional free at that time'), tr('Too far from us'), tr('We do not do this job'), tr('Shop closed that day')],
        confirm: tr('Turn down'),
      ),
    );
    if (reason != null && mounted && await _post('decline', <String, dynamic>{'reason': reason}, tr('Booking turned down.')) && mounted) {
      goBack(context, 'booking');
    }
  }

  /// _start asks for the customer's start code (when the job needs one) and a before photo.
  Future<void> _start(Map<String, dynamic> b) async {
    String code = '';
    if (boolOr(b['start_code_required'], true)) {
      final String? typed = await showHlSheet<String>(context, builder: (BuildContext c) => CodeSheet(title: tr('Start the job'), hint: tr('Customer’s start code')));
      if (typed == null || !mounted) {
        return;
      }
      code = typed;
    }
    final String? photo = await takePhoto(context, ref);
    if (photo == null) {
      if (mounted) {
        showHlToast(context, tr('Take a photo before you start.'), error: true);
      }
      return;
    }
    await _post('start', <String, dynamic>{'code': code, 'photo_ids': <String>[photo]}, tr('Job started.'));
  }

  /// _extra asks the customer to approve something more; it counts only once they approve.
  Future<void> _extra() async {
    final Map<String, dynamic>? extra = await showHlSheet<Map<String, dynamic>>(context, builder: (BuildContext c) => const _ExtraSheet());
    if (extra != null && mounted) {
      await _post('extras', extra, tr('Sent. It is added only if the customer approves.'));
    }
  }

  /// _finish confirms the customer paid the business, takes an after photo and finishes the job.
  Future<void> _finish(Map<String, dynamic> b) async {
    final bool? paid = await showHlSheet<bool>(context, builder: (BuildContext c) {
      final HlThemeData t = c.hl;
      return Padding(
        padding: EdgeInsets.all(t.space.xl),
        child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          Text(tr('Finish the job'), style: t.type.title),
          SizedBox(height: t.space.sm),
          Text(tr('Collect {amount} from the customer: UPI to your shop or cash.', {'amount': formatRupees(asInt(b['total_paise']))}), style: t.type.body),
          SizedBox(height: t.space.sm),
          Text(tr('Confirm only once the customer’s money has reached the business (cash in hand or UPI in your bank app).'), style: t.type.caption),
          SizedBox(height: t.space.lg),
          SlideToConfirm(label: tr('Paid by customer — finish'), onConfirmed: () async => Navigator.of(c).pop(true)),
          SizedBox(height: t.space.sm),
          SecondaryButton(label: tr('Not yet'), onPressed: () => Navigator.of(c).pop(false)),
        ]),
      );
    });
    if (paid != true || !mounted) {
      return;
    }
    final String? photo = await takePhoto(context, ref);
    if (photo == null) {
      if (mounted) {
        showHlToast(context, tr('Take a photo of the finished work.'), error: true);
      }
      return;
    }
    await _post('complete', <String, dynamic>{'photo_ids': <String>[photo], 'payment_received': true}, tr('Job finished.'));
  }

  /// _openDocument opens one of the customer's papers in the phone's viewer (read only while live).
  Future<void> _openDocument(Map<String, dynamic> d) async {
    try {
      final List<int> bytes = await ref.read(apiProvider).getBytes('$_path/documents/${Uri.encodeComponent(asString(d['id']))}');
      final String type = asString(d['content_type'], 'application/pdf');
      await ref.read(printSenderProvider).send(bytes, name: '${asString(d['kind'], 'paper')}.${type == 'application/pdf' ? 'pdf' : 'jpg'}', contentType: type);
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
    }
  }

  /// _returnSigned photographs the signed or finished paper and gives it back to the customer.
  Future<void> _returnSigned() async {
    final TakenPhoto? photo = await ref.read(servicesProvider).camera.take();
    if (photo == null) {
      return;
    }
    setState(() => _working = true);
    try {
      await ref.read(apiProvider).postForm('$_path/documents', fields: const <String, String>{}, bytes: photo.bytes, filename: photo.name);
      _reload();
      if (mounted) {
        showHlToast(context, tr('Signed copy sent to the customer.'));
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
    final List<Map<String, dynamic>> services = ref.watch(myServicesProvider).value ?? <Map<String, dynamic>>[];
    final Map<String, dynamic> me = ref.watch(meProvider).value ?? <String, dynamic>{};
    return HlPage(
      title: tr('Booking'),
      onBack: () => goBack(context, 'booking'),
      body: ref.watch(bookingProvider(widget.orderId)).when(
            loading: () => const ListSkeleton(),
            error: (Object e, _) => HlErrorMessage(error: e, onRetry: _reload),
            data: (Map<String, dynamic> b) => _body(t, b, services, me),
          ),
    );
  }

  /// _body is the job's page.
  Widget _body(HlThemeData t, Map<String, dynamic> b, List<Map<String, dynamic>> services, Map<String, dynamic> me) {
    final String status = asString(b['status']);
    final List<Map<String, dynamic>> lines = asMapList(b['lines']);
    final int waiting = lines.where((Map<String, dynamic> l) => asString(l['status']) == 'proposed').length;
    final List<Map<String, dynamic>> docs = asMapList(b['documents']);
    final List<Map<String, dynamic>> claims = asMapList(b['claims']);
    final List<String> before = asStrings(b['before_photo_ids']);
    final List<String> after = asStrings(b['after_photo_ids']);
    final DateTime? guarantee = parseTime(b['guarantee_until']);
    final DateTime? acceptBy = parseTime(b['accept_by']);
    final String preferred = asString(b['preferred_pro_first_name']);
    final ButtonPhase phase = _working ? ButtonPhase.loading : ButtonPhase.idle;
    return ListView(padding: EdgeInsets.fromLTRB(t.space.lg, 0, t.space.lg, t.space.xxl), children: <Widget>[
      JobPass(booking: <String, dynamic>{...b, 'item': lines.isEmpty ? '' : asString(lines.first['name'])}, serviceLabel: serviceWords(services, asString(b['service_key']))),
      SizedBox(height: t.space.lg),
      StepLine(steps: <StepItem>[
        StepItem(title: tr('Booked'), state: StepPhase.done),
        StepItem(title: tr('Confirmed'), state: _phase(status, 1)),
        StepItem(title: tr('Started at the door'), state: _phase(status, 2)),
        StepItem(title: tr('Done and paid'), state: _phase(status, 3)),
      ]),
      if (status == 'placed' && acceptBy != null)
        Text(tr('Confirm or turn down by {time}', {'time': formatTime(acceptBy)}), style: t.type.caption),
      if (asString(b['instructions']).isNotEmpty) ...<Widget>[
        SizedBox(height: t.space.md),
        HlCard(
          child: Row(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
            Icon(asString(b['service_key']) == 'pet_care' ? FluentIcons.animal_dog_24_regular : FluentIcons.note_24_regular, color: t.colors.ink2),
            SizedBox(width: t.space.sm),
            Expanded(child: Text(asString(b['instructions']), style: t.type.body)),
          ]),
        ),
      ],
      SizedBox(height: t.space.md),
      Text(asBool(b['at_store']) ? tr('The customer comes to your place.') : tr('At the customer’s address'), style: t.type.label),
      if (!asBool(b['at_store']))
        Text(status == 'placed' ? tr('Area: {area}. The full address shows once you confirm.', {'area': addressLine(b['address'])}) : addressLine(b['address']), style: t.type.body),
      if (preferred.isNotEmpty) Text(tr('The customer asked for {name}.', {'name': preferred}), style: t.type.caption),
      SizedBox(height: t.space.lg),
      Text(tr('The job'), style: t.type.heading),
      for (final Map<String, dynamic> l in lines) _line(t, l),
      Row(children: <Widget>[
        Expanded(child: Text(tr('Customer pays you'), style: t.type.label)),
        Text(formatRupees(asInt(b['total_paise'])), style: t.type.price),
      ]),
      Text(tr('Paid to your business after the job (UPI or cash). HyperLocall takes only its fee from your tokens.'), style: t.type.caption),
      if (asBool(b['has_prescription']) && <String>{'placed', 'accepted', 'started'}.contains(status)) ...<Widget>[
        SizedBox(height: t.space.md),
        SecondaryButton(
          key: const ValueKey<String>('job-rx'),
          label: tr('Check the prescription'),
          icon: FluentIcons.heart_pulse_24_regular,
          onPressed: () => Navigator.of(context).push(MaterialPageRoute<void>(builder: (_) => _JobPrescriptionPage(path: '$_path/prescription'))),
        ),
      ],
      if (docs.isNotEmpty) ...<Widget>[
        SizedBox(height: t.space.lg),
        Text(tr('Papers'), style: t.type.heading),
        EncryptionNote(text: tr('Sealed papers. You can open them only while this job is live, and every opening is recorded.')),
        for (final Map<String, dynamic> d in docs)
          DocumentTile(
            title: asString(d['added_by']) == 'professional' ? tr('Signed copy you returned') : asString(d['kind']).replaceAll('_', ' '),
            subtitle: tr('{n} page(s)', {'n': asInt(d['pages'], 1)}),
            actions: <Widget>[
              if (<String>{'accepted', 'started'}.contains(status)) SecondaryButton(label: tr('Open'), compact: true, onPressed: () => _openDocument(d)),
            ],
          ),
      ],
      if (status == 'started' && (docs.isNotEmpty || asString(b['service_key']) == 'legal_docs')) ...<Widget>[
        SizedBox(height: t.space.sm),
        SecondaryButton(key: const ValueKey<String>('job-signed'), label: tr('Return the signed copy'), icon: FluentIcons.camera_24_regular, onPressed: _working ? null : _returnSigned),
      ],
      if (before.isNotEmpty || after.isNotEmpty) ...<Widget>[
        SizedBox(height: t.space.lg),
        Text(tr('Photos'), style: t.type.heading),
        SizedBox(height: t.space.sm),
        Wrap(spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
          for (final String id in before) ApiPhoto(path: '$_path/photo?photo_id=${Uri.encodeQueryComponent(id)}', label: tr('Before photo')),
          for (final String id in after) ApiPhoto(path: '$_path/photo?photo_id=${Uri.encodeQueryComponent(id)}', label: tr('After photo')),
        ]),
      ],
      if (guarantee != null) ...<Widget>[
        SizedBox(height: t.space.md),
        Text(tr('Guarantee until {date}', {'date': formatDate(guarantee)}), style: t.type.label),
      ],
      for (final Map<String, dynamic> c in claims)
        Padding(
          padding: EdgeInsets.only(top: t.space.sm),
          child: HlCard(
            onTap: canManage(me) ? () => context.push('/claims') : null,
            child: Row(children: <Widget>[
              Expanded(child: Text(tr('Claim: {note}', {'note': asString(c['note'])}), maxLines: 2, overflow: TextOverflow.ellipsis, style: t.type.body)),
              StatusPill(text: claimStatusWords(asString(c['status'])), colour: openClaimStatuses.contains(asString(c['status'])) ? t.colors.warning : t.colors.link),
            ]),
          ),
        ),
      SizedBox(height: t.space.xl),
      if (status == 'placed')
        EqualChoices(
          first: SecondaryButton(key: const ValueKey<String>('job-accept'), label: canManage(me) ? tr('Confirm booking') : tr('Take this job'), icon: FluentIcons.checkmark_24_regular, onPressed: _working ? null : () => _accept(b)),
          second: SecondaryButton(key: const ValueKey<String>('job-decline'), label: tr('Turn down'), icon: FluentIcons.dismiss_24_regular, onPressed: _working ? null : _decline),
        ),
      if (status == 'accepted') ...<Widget>[
        PrimaryPill(key: const ValueKey<String>('job-start'), label: tr('Start (code + photo)'), icon: FluentIcons.camera_24_regular, phase: phase, onPressed: _working ? null : () => _start(b)),
        if (canManage(me)) ...<Widget>[
          SizedBox(height: t.space.sm),
          SecondaryButton(key: const ValueKey<String>('job-cancel'), label: tr('Cannot make it — cancel'), danger: true, onPressed: _working ? null : _decline),
        ],
      ],
      if (status == 'started') ...<Widget>[
        SecondaryButton(key: const ValueKey<String>('job-extra'), label: tr('Ask for an extra'), icon: FluentIcons.add_circle_24_regular, onPressed: _working || waiting >= 3 ? null : _extra),
        SizedBox(height: t.space.sm),
        PrimaryPill(
          key: const ValueKey<String>('job-finish'),
          label: tr('Finish (photo)'),
          icon: FluentIcons.camera_24_regular,
          phase: phase,
          disabledReason: waiting > 0 ? tr('Wait for the customer to answer the extras first.') : null,
          onPressed: _working || waiting > 0 ? null : () => _finish(b),
        ),
      ],
    ]);
  }

  /// _phase is a step's state from the booking's status (0 booked … 3 done).
  StepPhase _phase(String status, int step) {
    const List<String> order = <String>['placed', 'accepted', 'started', 'delivered'];
    final int at = doneJobStatuses.contains(status) && status != 'cancelled' ? 3 : order.indexOf(status);
    if (at >= step) {
      return StepPhase.done;
    }
    return at + 1 == step && status != 'cancelled' ? StepPhase.current : StepPhase.future;
  }

  /// _line is one job line; an extra shows the customer's answer.
  Widget _line(HlThemeData t, Map<String, dynamic> l) {
    final String status = asString(l['status']);
    final int qty = asInt(l['qty'], 1);
    final int unit = asInt(l['unit_paise']);
    return Padding(
      padding: EdgeInsets.symmetric(vertical: t.space.xs),
      child: Row(children: <Widget>[
        Expanded(
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
            Text(qty > 1 ? '${asString(l['name'])} × $qty' : asString(l['name']), style: t.type.body),
            if (asBool(l['is_extra']))
              Text(
                switch (status) {
                  'proposed' => tr('Extra · waiting for the customer'),
                  'approved' => tr('Extra · approved'),
                  'rejected' => tr('Extra · declined by the customer'),
                  _ => tr('Extra'),
                },
                style: t.type.caption.copyWith(color: status == 'proposed' ? t.colors.warning : (status == 'rejected' ? t.colors.danger : t.colors.success)),
              ),
          ]),
        ),
        Text(formatRupees(qty * unit), style: t.type.label.copyWith(decoration: status == 'rejected' ? TextDecoration.lineThrough : null)),
      ]),
    );
  }
}

/// claimStatusWords is the business's wording for a guarantee claim's status.
String claimStatusWords(String status) => switch (status) {
      'open' => tr('Needs your answer'),
      'revisit' => tr('Revisit planned'),
      'resolved' => tr('Fixed'),
      'rejected' => tr('Turned down'),
      'escalated' => tr('With support'),
      'closed' => tr('Decided by support'),
      _ => status,
    };

/// _ProPicker lets an owner or manager choose who does the job. Returns '' for "Anyone free".
class _ProPicker extends ConsumerStatefulWidget {
  /// Creates the sheet.
  const _ProPicker({required this.preferredId});

  /// preferredId is the professional the customer asked for ('' = none).
  final String preferredId;

  @override
  ConsumerState<_ProPicker> createState() => _ProPickerState();
}

/// _ProPickerState loads the business's people who do jobs.
class _ProPickerState extends ConsumerState<_ProPicker> {
  /// _load reads the staff list.
  late final Future<Map<String, dynamic>> _load = ref.read(apiProvider).get('/v1/partner/staff');

  /// _chosen is the chosen professional ('' = anyone free).
  late String _chosen = widget.preferredId;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return Padding(
      padding: EdgeInsets.all(t.space.xl),
      child: FutureBuilder<Map<String, dynamic>>(
        future: _load,
        builder: (BuildContext c, AsyncSnapshot<Map<String, dynamic>> snap) {
          final List<Map<String, dynamic>> people = asMapList(snap.data?['staff'])
              .where((Map<String, dynamic> p) => asBool(p['is_active']) && <String>{'owner', 'professional'}.contains(asString(p['role'])))
              .toList();
          return Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
            Text(tr('Who does this job?'), style: t.type.title),
            SizedBox(height: t.space.md),
            Wrap(spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
              HlChip(key: const ValueKey<String>('pro-any'), label: tr('Anyone free'), selected: _chosen.isEmpty, onTap: () => setState(() => _chosen = '')),
              for (final Map<String, dynamic> p in people)
                HlChip(
                  label: asString(p['id']) == widget.preferredId ? tr('{name} (customer’s choice)', {'name': asString(p['name'])}) : asString(p['name']),
                  selected: _chosen == asString(p['id']),
                  onTap: () => setState(() => _chosen = asString(p['id'])),
                ),
            ]),
            if (snap.connectionState != ConnectionState.done) const Padding(padding: EdgeInsets.only(top: 12), child: SkeletonBox(height: 40)),
            SizedBox(height: t.space.lg),
            PrimaryPill(key: const ValueKey<String>('pro-confirm'), label: tr('Confirm booking'), onPressed: () => Navigator.of(context).pop(_chosen)),
          ]);
        },
      ),
    );
  }
}

/// ReasonSheet asks why something is turned down: suggestions (none chosen) or own words. Returns the
/// reason, or null.
class ReasonSheet extends StatefulWidget {
  /// Creates the sheet.
  const ReasonSheet({super.key, required this.title, required this.note, required this.reasons, required this.confirm});

  /// title is the sheet's heading; note says what happens next.
  final String title, note;

  /// reasons are suggestions the person may tap.
  final List<String> reasons;

  /// confirm is the button's words.
  final String confirm;

  @override
  State<ReasonSheet> createState() => _ReasonSheetState();
}

/// _ReasonSheetState holds the typed reason.
class _ReasonSheetState extends State<ReasonSheet> {
  /// _reason is the reason field.
  final TextEditingController _reason = TextEditingController();

  @override
  void dispose() {
    _reason.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final String typed = _reason.text.trim();
    return Padding(
      padding: EdgeInsets.fromLTRB(t.space.xl, t.space.xl, t.space.xl, t.space.xl + MediaQuery.viewInsetsOf(context).bottom),
      child: SingleChildScrollView(
        child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          Text(widget.title, style: t.type.title),
          Text(widget.note, style: t.type.caption),
          SizedBox(height: t.space.md),
          Wrap(spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
            for (final String r in widget.reasons) HlChip(label: r, selected: typed == r, onTap: () => setState(() => _reason.text = r)),
          ]),
          TextBox(key: const ValueKey<String>('reason'), controller: _reason, label: tr('Reason the customer sees'), example: tr('The part is not available today'), max: 200, onChanged: (_) => setState(() {})),
          SizedBox(height: t.space.lg),
          PrimaryPill(
            key: const ValueKey<String>('reason-confirm'),
            label: widget.confirm,
            disabledReason: typed.length < 3 ? tr('Say why; the customer will see it.') : null,
            onPressed: typed.length < 3 ? null : () => Navigator.of(context).pop(typed),
          ),
        ]),
      ),
    );
  }
}

/// CodeSheet asks for a short number code. Returns it, or null.
class CodeSheet extends StatefulWidget {
  /// Creates the sheet.
  const CodeSheet({super.key, required this.title, required this.hint});

  /// title is the sheet's heading.
  final String title;

  /// hint is the field's hint.
  final String hint;

  @override
  State<CodeSheet> createState() => _CodeSheetState();
}

/// _CodeSheetState holds the field.
class _CodeSheetState extends State<CodeSheet> {
  /// _code is the field.
  final TextEditingController _code = TextEditingController();

  @override
  void dispose() {
    _code.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return Padding(
      padding: EdgeInsets.fromLTRB(t.space.xl, t.space.xl, t.space.xl, t.space.xl + MediaQuery.viewInsetsOf(context).bottom),
      child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
        Text(widget.title, style: t.type.title),
        HlField(controller: _code, hint: widget.hint, keyboard: TextInputType.number, formatters: <TextInputFormatter>[FilteringTextInputFormatter.digitsOnly], maxLength: 8),
        SizedBox(height: t.space.lg),
        PrimaryPill(label: tr('Continue'), onPressed: () => Navigator.of(context).pop(_code.text.trim().isEmpty ? null : _code.text.trim())),
      ]),
    );
  }
}

/// _ExtraSheet asks what extra to propose: its name, price and how many. Nothing is filled in.
class _ExtraSheet extends StatefulWidget {
  /// Creates the sheet.
  const _ExtraSheet();

  @override
  State<_ExtraSheet> createState() => _ExtraSheetState();
}

/// _ExtraSheetState holds the fields.
class _ExtraSheetState extends State<_ExtraSheet> {
  /// _name and _price are the fields.
  final TextEditingController _name = TextEditingController(), _price = TextEditingController();

  /// _qty is how many.
  int _qty = 1;

  @override
  void dispose() {
    _name.dispose();
    _price.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final int? paise = rupeesToPaise(_price.text);
    final String? problem = _name.text.trim().length < 2
        ? tr('Name the extra.')
        : (paise == null || paise <= 0 ? tr('Enter the price in rupees.') : null);
    return Padding(
      padding: EdgeInsets.fromLTRB(t.space.xl, t.space.xl, t.space.xl, t.space.xl + MediaQuery.viewInsetsOf(context).bottom),
      child: SingleChildScrollView(
        child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          Text(tr('Ask for an extra'), style: t.type.title),
          Text(tr('The customer approves or declines it in their app. It is added to the bill only if they approve.'), style: t.type.caption),
          TextBox(key: const ValueKey<String>('extra-name'), controller: _name, label: tr('What is it?'), example: tr('Extra cable, 2 metres'), max: 80, onChanged: (_) => setState(() {})),
          TextBox(key: const ValueKey<String>('extra-price'), controller: _price, label: tr('Price for one (₹)'), example: '150', note: tr('Customer pays you this for each one.'), keyboard: const TextInputType.numberWithOptions(decimal: true), max: 9, onChanged: (_) => setState(() {})),
          SizedBox(height: t.space.md),
          Row(children: <Widget>[
            Expanded(child: Text(tr('How many'), style: t.type.label)),
            HlIconButton(icon: FluentIcons.subtract_24_regular, label: tr('Fewer'), filled: false, onPressed: _qty > 1 ? () => setState(() => _qty--) : null),
            Padding(padding: EdgeInsets.symmetric(horizontal: t.space.md), child: Text('$_qty', style: t.type.title)),
            HlIconButton(icon: FluentIcons.add_24_regular, label: tr('More'), filled: false, onPressed: _qty < 20 ? () => setState(() => _qty++) : null),
          ]),
          SizedBox(height: t.space.lg),
          PrimaryPill(
            key: const ValueKey<String>('extra-send'),
            label: tr('Send to the customer'),
            disabledReason: problem,
            onPressed: problem != null ? null : () => Navigator.of(context).pop(<String, dynamic>{'name': _name.text.trim(), 'price_paise': paise, 'qty': _qty}),
          ),
        ]),
      ),
    );
  }
}

/// _JobPrescriptionPage shows a booking's prescription on a screen kept out of screenshots (each read
/// is logged by the server).
class _JobPrescriptionPage extends ConsumerStatefulWidget {
  /// Creates the page.
  const _JobPrescriptionPage({required this.path});

  /// path is the prescription's API path.
  final String path;

  @override
  ConsumerState<_JobPrescriptionPage> createState() => _JobPrescriptionPageState();
}

/// _JobPrescriptionPageState reads the file once.
class _JobPrescriptionPageState extends ConsumerState<_JobPrescriptionPage> {
  /// _file is the prescription's bytes.
  late final Future<List<int>> _file = ref.read(apiProvider).getBytes(widget.path);

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return SecureScreen(
      child: HlPage(
        title: tr('Prescription'),
        onBack: () => Navigator.of(context).pop(),
        body: ListView(padding: EdgeInsets.all(t.space.lg), children: <Widget>[
          FutureBuilder<List<int>>(
            future: _file,
            builder: (BuildContext c, AsyncSnapshot<List<int>> snap) {
              if (snap.hasError) {
                return Text(errorText(snap.error!), style: t.type.caption);
              }
              final List<int>? data = snap.data;
              if (data == null) {
                return const SkeletonBox(height: 320);
              }
              return Image.memory(
                Uint8List.fromList(data),
                fit: BoxFit.contain,
                errorBuilder: (_, _, _) => SecondaryButton(
                  label: tr('Open the PDF'),
                  icon: FluentIcons.document_pdf_24_regular,
                  onPressed: () => ref.read(printSenderProvider).send(data, name: 'prescription.pdf', contentType: 'application/pdf'),
                ),
              );
            },
          ),
        ]),
      ),
    );
  }
}

/// ServiceMenuScreen is the business's job menu: fixed prices, how long each job takes, the guarantee
/// and where it is done. Owners and managers (with the price power) change it.
class ServiceMenuScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const ServiceMenuScreen({super.key});

  @override
  ConsumerState<ServiceMenuScreen> createState() => _ServiceMenuScreenState();
}

/// _ServiceMenuScreenState loads the menu.
class _ServiceMenuScreenState extends ConsumerState<ServiceMenuScreen> {
  /// _load is the request.
  late Future<List<Map<String, dynamic>>> _load = _fetch();

  /// _fetch reads the menu.
  Future<List<Map<String, dynamic>>> _fetch() => ref.read(apiProvider).getList('/v1/partner/service-items', 'items');

  /// _edit opens the job sheet (a new job when [item] is null) and reloads after a save.
  Future<void> _edit(Map<String, dynamic>? item) async {
    final List<Map<String, dynamic>> cats = <Map<String, dynamic>>[
      for (final Map<String, dynamic> s in ref.read(myServicesProvider).value ?? <Map<String, dynamic>>[])
        if (asString(s['sold_as']) == 'booking') ...asMapList(s['categories']),
    ];
    final bool? saved = await showHlSheet<bool>(context, builder: (BuildContext c) => _ItemSheet(item: item, categories: cats));
    if (saved == true && mounted) {
      setState(() { _load = _fetch(); });
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final bool manage = canManage(ref.watch(meProvider).value ?? <String, dynamic>{});
    return HlPage(
      title: tr('Your services'),
      onBack: () => goBack(context, 'service_menu'),
      bottom: manage ? PrimaryPill(key: const ValueKey<String>('menu-add'), label: tr('Add a job'), icon: FluentIcons.add_24_regular, onPressed: () => _edit(null)) : null,
      body: HlLoaded<List<Map<String, dynamic>>>(
        future: _load,
        onRetry: () => setState(() { _load = _fetch(); }),
        builder: (BuildContext c, List<Map<String, dynamic>> items) => items.isEmpty
            ? Center(child: StateMessage(lottieKey: 'all.empty_search', title: tr('No jobs on your menu yet.'), body: tr('Customers can book you once you add a job with its price.')))
            : ListView(padding: EdgeInsets.all(t.space.lg), children: <Widget>[
                for (final Map<String, dynamic> it in items)
                  Padding(
                    padding: EdgeInsets.only(bottom: t.space.sm),
                    child: HlCard(
                      onTap: manage ? () => _edit(it) : null,
                      child: Row(children: <Widget>[
                        Expanded(
                          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                            Text(asString(it['name']), style: t.type.label),
                            Text(
                              <String>[
                                tr('{m} min', {'m': asInt(it['duration_minutes'])}),
                                if (asBool(it['at_home'])) tr('at home'),
                                if (asBool(it['at_store'])) tr('at your place'),
                                if (asInt(it['guarantee_days']) > 0) tr('{d}-day guarantee', {'d': asInt(it['guarantee_days'])}),
                              ].join(' · '),
                              style: t.type.caption,
                            ),
                            if (!asBool(it['is_active'])) Text(tr('Hidden from customers'), style: t.type.caption.copyWith(color: t.colors.warning)),
                          ]),
                        ),
                        Text(formatRupees(asInt(it['price_paise'])), style: t.type.price),
                      ]),
                    ),
                  ),
              ]),
      ),
    );
  }
}

/// _ItemSheet adds or changes one job on the menu. Returns true after a save.
class _ItemSheet extends ConsumerStatefulWidget {
  /// Creates the sheet.
  const _ItemSheet({required this.item, required this.categories});

  /// item is the job being changed (null for a new one).
  final Map<String, dynamic>? item;

  /// categories are the booking categories the store may use.
  final List<Map<String, dynamic>> categories;

  @override
  ConsumerState<_ItemSheet> createState() => _ItemSheetState();
}

/// _ItemSheetState holds the fields.
class _ItemSheetState extends ConsumerState<_ItemSheet> {
  /// The text fields, filled from the job when changing one.
  late final TextEditingController _name = TextEditingController(text: asString(widget.item?['name'])),
      _about = TextEditingController(text: asString(widget.item?['description'])),
      _price = TextEditingController(text: widget.item == null ? '' : (asInt(widget.item!['price_paise']) / 100).toStringAsFixed(2).replaceFirst(RegExp(r'\.00$'), '')),
      _minutes = TextEditingController(text: widget.item == null ? '' : '${asInt(widget.item!['duration_minutes'])}'),
      _guarantee = TextEditingController(text: widget.item == null ? '0' : '${asInt(widget.item!['guarantee_days'])}');

  /// _category is the chosen category (0 = none yet).
  late int _category = asInt(widget.item?['category_id']);

  /// _atHome, _atStore and _active are the switches (a new job starts with neither place chosen).
  late bool _atHome = asBool(widget.item?['at_home']), _atStore = asBool(widget.item?['at_store']), _active = boolOr(widget.item?['is_active'], true);

  /// _busy is true while saving.
  bool _busy = false;

  @override
  void dispose() {
    for (final TextEditingController c in <TextEditingController>[_name, _about, _price, _minutes, _guarantee]) {
      c.dispose();
    }
    super.dispose();
  }

  /// _problem says what is still missing (null when the job can be saved).
  String? get _problem {
    final int minutes = int.tryParse(_minutes.text.trim()) ?? 0;
    if (_category == 0) {
      return tr('Choose the kind of job.');
    }
    if (_name.text.trim().length < 2) {
      return tr('Name the job.');
    }
    if ((rupeesToPaise(_price.text) ?? 0) <= 0) {
      return tr('Enter the price in rupees.');
    }
    if (minutes < 10 || minutes > 600) {
      return tr('How long it takes: 10 to 600 minutes.');
    }
    if (!_atHome && !_atStore) {
      return tr('Choose where you do it.');
    }
    return null;
  }

  /// _save sends the job.
  Future<void> _save() async {
    setState(() => _busy = true);
    final Map<String, dynamic> body = <String, dynamic>{
      'category_id': _category,
      'name': _name.text.trim(),
      'description': _about.text.trim(),
      'price_paise': rupeesToPaise(_price.text),
      'duration_minutes': int.parse(_minutes.text.trim()),
      'guarantee_days': (int.tryParse(_guarantee.text.trim()) ?? 0).clamp(0, 365),
      'at_home': _atHome,
      'at_store': _atStore,
      'is_active': _active,
    };
    try {
      final String id = asString(widget.item?['id']);
      if (id.isEmpty) {
        await ref.read(apiProvider).post('/v1/partner/service-items', body: body);
      } else {
        await ref.read(apiProvider).put('/v1/partner/service-items/${Uri.encodeComponent(id)}', body: body);
      }
      if (mounted) {
        showHlToast(context, tr('Saved.'));
        Navigator.of(context).pop(true);
      }
    } on ApiError catch (e) {
      if (mounted) {
        setState(() => _busy = false);
        showHlToast(context, e.message, error: true);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final String? problem = _problem;
    // changed redraws the button state as fields change.
    void changed(String _) => setState(() {});
    return Padding(
      padding: EdgeInsets.fromLTRB(t.space.xl, t.space.xl, t.space.xl, t.space.xl + MediaQuery.viewInsetsOf(context).bottom),
      child: SingleChildScrollView(
        child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          Text(widget.item == null ? tr('Add a job') : tr('Change job'), style: t.type.title),
          SizedBox(height: t.space.sm),
          Wrap(spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
            for (final Map<String, dynamic> c in widget.categories)
              HlChip(
                label: Localised.fromJson(<String, String>{'en': asString(c['name_en']), 'hi': asString(c['name_hi']), 'mr': asString(c['name_mr'])}).of(langCode),
                selected: _category == asInt(c['id']),
                onTap: () => setState(() => _category = asInt(c['id'])),
              ),
          ]),
          TextBox(key: const ValueKey<String>('item-name'), controller: _name, label: tr('Job name customers see'), example: tr('Fan repair'), max: 80, onChanged: changed),
          TextBox(controller: _about, label: tr('What is included (optional)'), example: tr('Check, clean and fix one ceiling fan'), max: 500, onChanged: changed),
          TextBox(key: const ValueKey<String>('item-price'), controller: _price, label: tr('Fixed price (₹)'), example: '299', note: tr('Customer pays you this for the job.'), keyboard: const TextInputType.numberWithOptions(decimal: true), max: 9, onChanged: changed),
          TextBox(key: const ValueKey<String>('item-minutes'), controller: _minutes, label: tr('Minutes it takes'), example: '45', keyboard: TextInputType.number, max: 3, onChanged: changed),
          TextBox(controller: _guarantee, label: tr('Guarantee days (0 = none)'), example: '30', note: tr('If the job fails within these days, the customer can ask you to come back.'), keyboard: TextInputType.number, max: 3, onChanged: changed),
          SizedBox(height: t.space.sm),
          SwitchRow(key: const ValueKey<String>('item-home'), label: tr('At the customer’s home'), value: _atHome, onChanged: (bool v) => setState(() => _atHome = v)),
          SwitchRow(key: const ValueKey<String>('item-store'), label: tr('At your place'), value: _atStore, onChanged: (bool v) => setState(() => _atStore = v)),
          if (widget.item != null) SwitchRow(label: tr('Customers can book this'), value: _active, onChanged: (bool v) => setState(() => _active = v)),
          SizedBox(height: t.space.lg),
          PrimaryPill(
            key: const ValueKey<String>('item-save'),
            label: tr('Save'),
            phase: _busy ? ButtonPhase.loading : ButtonPhase.idle,
            disabledReason: problem,
            onPressed: problem != null || _busy ? null : _save,
          ),
        ]),
      ),
    );
  }
}

/// ClaimsScreen lists guarantee claims: the customer's note and photos, and the business's answer
/// (offer a revisit, mark it fixed, or turn it down with a reason the customer sees).
class ClaimsScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const ClaimsScreen({super.key});

  @override
  ConsumerState<ClaimsScreen> createState() => _ClaimsScreenState();
}

/// _ClaimsScreenState loads the claims and sends answers.
class _ClaimsScreenState extends ConsumerState<ClaimsScreen> {
  /// _load is the request.
  late Future<List<Map<String, dynamic>>> _load = _fetch();

  /// _working is the claim an answer is being sent for.
  String? _working;

  /// _fetch reads the claims.
  Future<List<Map<String, dynamic>>> _fetch() => ref.read(apiProvider).getList('/v1/partner/claims', 'claims');

  /// _respond sends one answer and reloads.
  Future<void> _respond(String id, Map<String, dynamic> body, String done) async {
    setState(() => _working = id);
    try {
      await ref.read(apiProvider).post('/v1/partner/claims/${Uri.encodeComponent(id)}/respond', body: body);
      if (mounted) {
        showHlToast(context, done);
        setState(() { _load = _fetch(); });
      }
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
    } finally {
      if (mounted) {
        setState(() => _working = null);
      }
    }
  }

  /// _revisit asks for the revisit's day and time.
  Future<void> _revisit(String id) async {
    final DateTime now = DateTime.now();
    final DateTime? day = await showDatePicker(context: context, firstDate: now, lastDate: now.add(const Duration(days: 30)), initialDate: now.add(const Duration(days: 1)));
    if (day == null || !mounted) {
      return;
    }
    final TimeOfDay? time = await showTimePicker(context: context, initialTime: const TimeOfDay(hour: 11, minute: 0));
    if (time == null || !mounted) {
      return;
    }
    final DateTime at = DateTime(day.year, day.month, day.day, time.hour, time.minute);
    if (!at.isAfter(DateTime.now())) {
      showHlToast(context, tr('Choose a time later than now.'), error: true);
      return;
    }
    await _respond(id, <String, dynamic>{'action': 'revisit', 'revisit_at': at.toUtc().toIso8601String()}, tr('Revisit offered. The customer has been told.'));
  }

  /// _reject turns the claim down with a reason.
  Future<void> _reject(String id) async {
    final String? reason = await showHlSheet<String>(
      context,
      builder: (BuildContext c) => ReasonSheet(
        title: tr('Turn down this claim'),
        note: tr('The customer can take it to HyperLocall support.'),
        reasons: <String>[tr('The problem is not from our work'), tr('The guarantee does not cover this')],
        confirm: tr('Turn down'),
      ),
    );
    if (reason != null && mounted) {
      await _respond(id, <String, dynamic>{'action': 'reject', 'note': reason}, tr('Claim turned down.'));
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return HlPage(
      title: tr('Guarantee claims'),
      onBack: () => goBack(context, 'claims'),
      body: HlLoaded<List<Map<String, dynamic>>>(
        future: _load,
        onRetry: () => setState(() { _load = _fetch(); }),
        builder: (BuildContext c, List<Map<String, dynamic>> list) => list.isEmpty
            ? Center(child: StateMessage(lottieKey: 'cust.book.confirmed', title: tr('No claims. Good work!')))
            : ListView(padding: EdgeInsets.all(t.space.lg), children: <Widget>[
                for (final Map<String, dynamic> cl in list) _claim(t, cl),
              ]),
      ),
    );
  }

  /// _claim is one claim card with its answers.
  Widget _claim(HlThemeData t, Map<String, dynamic> cl) {
    final String id = asString(cl['id']);
    final String status = asString(cl['status']);
    final String order = Uri.encodeComponent(asString(cl['order_id']));
    final DateTime? revisit = parseTime(cl['revisit_at']);
    final bool busy = _working == id;
    return Padding(
      padding: EdgeInsets.only(bottom: t.space.md),
      child: HlCard(
        child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          Row(children: <Widget>[
            Expanded(child: Text('#${asString(cl['code'])}', style: t.type.heading)),
            StatusPill(text: claimStatusWords(status), colour: openClaimStatuses.contains(status) ? t.colors.warning : t.colors.link),
          ]),
          Text(whenText(cl['created_at']), style: t.type.caption),
          SizedBox(height: t.space.xs),
          Text(asString(cl['note']), style: t.type.body),
          if (asStrings(cl['photo_ids']).isNotEmpty) ...<Widget>[
            SizedBox(height: t.space.sm),
            Wrap(spacing: t.space.sm, children: <Widget>[
              for (final String p in asStrings(cl['photo_ids'])) ApiPhoto(path: '/v1/partner/bookings/$order/photo?photo_id=${Uri.encodeQueryComponent(p)}', label: tr('Customer’s photo'), size: 72),
            ]),
          ],
          if (revisit != null) Text(tr('Revisit: {when}', {'when': whenText(cl['revisit_at'])}), style: t.type.label),
          if (asString(cl['response_note']).isNotEmpty) Text(tr('Your answer: {note}', {'note': asString(cl['response_note'])}), style: t.type.caption),
          if (openClaimStatuses.contains(status)) ...<Widget>[
            SizedBox(height: t.space.md),
            SecondaryButton(label: tr('Offer a revisit'), icon: FluentIcons.calendar_sync_24_regular, onPressed: busy ? null : () => _revisit(id)),
            SizedBox(height: t.space.sm),
            SecondaryButton(label: tr('Mark fixed'), icon: FluentIcons.checkmark_circle_24_regular, onPressed: busy ? null : () => _respond(id, <String, dynamic>{'action': 'resolve'}, tr('Marked fixed.'))),
            SizedBox(height: t.space.sm),
            SecondaryButton(label: tr('Turn down'), icon: FluentIcons.dismiss_24_regular, onPressed: busy ? null : () => _reject(id)),
          ],
        ]),
      ),
    );
  }
}
