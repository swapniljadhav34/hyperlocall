// Orders: the board (New · Packing · Ready · All) and one order's page. The store accepts or
// rejects (two equal buttons; a reason for a rejection), marks a line out of stock, offers a
// substitute the customer must agree to, weighs loose items, has the pharmacist check a
// prescription, starts packing and marks it ready (a slide, so it is never pressed by accident), then
// shows the pickup code for the rider. A refused order coming back shows the return code and
// "goods are back". UPI paid to the store's own ID is confirmed only after the money shows in the
// store's bank app.

import 'dart:typed_data';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import '../router.dart';
import '../shell.dart';
import '../state.dart';
import '../ui.dart';
import 'print_jobs.dart';

/// rejectReasons are the plain reasons a store may give (sent in English, shown translated).
const List<String> rejectReasons = <String>['Items not available', 'Shop closing now', 'Too many orders', 'Other'];

/// rejectWords is a reason in the chosen language.
String rejectWords(String r) => switch (r) {
      'Items not available' => tr('Items not available'),
      'Shop closing now' => tr('Shop closing now'),
      'Too many orders' => tr('Too many orders'),
      _ => tr('Other'),
    };

/// OrdersScreen is the order board.
class OrdersScreen extends ConsumerStatefulWidget {
  /// Creates the board.
  const OrdersScreen({super.key});

  @override
  ConsumerState<OrdersScreen> createState() => _OrdersScreenState();
}

/// _OrdersScreenState remembers the chosen lane.
class _OrdersScreenState extends ConsumerState<OrdersScreen> {
  /// _lane is 0 New, 1 Packing, 2 Ready, 3 All.
  int _lane = 0;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final AsyncValue<List<Map<String, dynamic>>> board = ref.watch(boardProvider);
    final Set<String>? lane = switch (_lane) { 0 => newStatuses, 1 => packingStatuses, 2 => readyStatuses, _ => null };
    return Scaffold(
      body: RefreshIndicator(
        onRefresh: () => ref.refresh(boardProvider.future),
        child: ListView(padding: EdgeInsets.only(bottom: dockClearance(context)), children: <Widget>[
          HlTabHeader(title: tr('Orders'), subtitle: tr('New, packing and ready'), mascot: MascotPose.newOrderAlert),
          Padding(
            padding: EdgeInsets.fromLTRB(t.space.lg, t.space.lg, t.space.lg, 0),
            child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          SizedBox(height: t.space.md),
          SegmentTabs(labels: <String>[tr('New'), tr('Packing'), tr('Ready'), tr('All')], index: _lane, onChanged: (int i) => setState(() => _lane = i)),
          SizedBox(height: t.space.md),
          ...board.when(
            data: (List<Map<String, dynamic>> all) {
              final List<Map<String, dynamic>> list = lane == null ? all : all.where((Map<String, dynamic> o) => lane.contains(asString(o['status']))).toList();
              if (list.isEmpty) {
                return <Widget>[StateMessage(lottieKey: 'cust.basket.empty', title: tr('Nothing here right now.'), body: tr('New orders appear here the moment they come in.'))];
              }
              return <Widget>[for (final Map<String, dynamic> o in list) _OrderRow(order: o)];
            },
            loading: () => <Widget>[const ListSkeleton(rows: 4)],
            error: (Object e, _) => <Widget>[HlErrorMessage(error: e, onRetry: () => ref.invalidate(boardProvider))],
          ),
        ]),
          ),
        ]),
      ),
    );
  }
}

/// _OrderRow is one order on the board.
class _OrderRow extends StatelessWidget {
  /// Creates the row.
  const _OrderRow({required this.order});

  /// order is the board row.
  final Map<String, dynamic> order;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final String status = asString(order['status']);
    return Padding(
      padding: EdgeInsets.only(bottom: t.space.sm),
      child: ScrollReveal(
        child: HlCard(
          onTap: () => context.push('/order/${asString(order['id'])}'),
          semanticLabel: tr('Order {code}, {status}', {'code': asString(order['code']), 'status': statusWords(status)}),
          child: Row(children: <Widget>[
            Expanded(
              child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                Text('#${asString(order['code'])}', style: t.type.heading),
                Text(whenText(order['created_at']), style: t.type.caption),
                SizedBox(height: t.space.xs),
                StatusPill(text: statusWords(status), colour: statusColour(t, status)),
              ]),
            ),
            Column(crossAxisAlignment: CrossAxisAlignment.end, children: <Widget>[
              Text(formatRupees(asInt(order['total_paise'])), style: t.type.price),
              Text(paymentWords(asString(order['payment_status'])), style: t.type.caption),
            ]),
          ]),
        ),
      ),
    );
  }
}

/// OrderScreen is one order as the store sees it.
class OrderScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const OrderScreen({super.key, required this.orderId});

  /// orderId is the order.
  final String orderId;

  @override
  ConsumerState<OrderScreen> createState() => _OrderScreenState();
}

/// _OrderScreenState loads the order and runs its actions.
class _OrderScreenState extends ConsumerState<OrderScreen> {
  /// _order is the latest store view (each action returns a fresh one).
  Future<Map<String, dynamic>>? _order;

  /// _working is true while an action runs.
  bool _working = false;

  /// _path is the order's partner address.
  String get _path => '/v1/partner/orders/${Uri.encodeComponent(widget.orderId)}';

  @override
  void initState() {
    super.initState();
    _order = _fetch();
  }

  /// _fetch reads the order.
  Future<Map<String, dynamic>> _fetch() async => asMap((await ref.read(apiProvider).get(_path))['order']);

  /// _act runs an action; the answer is the updated order.
  Future<void> _act(String action, {Map<String, dynamic>? body, String? done}) async {
    setState(() => _working = true);
    try {
      final Map<String, dynamic> out = await ref.read(apiProvider).post('$_path/$action', body: body);
      ref.invalidate(boardProvider);
      setState(() { _order = Future<Map<String, dynamic>>.value(asMap(out['order'])); });
      if (done != null && mounted) {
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

  /// _packed marks the order ready. A delivery of goods needs the label of every bag packed (the
  /// rider enters the same labels at pickup, so no bag is left behind); other orders send none.
  Future<void> _packed(Map<String, dynamic> o) async {
    final bool needBags = asString(o['kind'], 'goods') == 'goods' && asString(o['fulfilment'], 'delivery') != 'pickup';
    List<String> bags = <String>[];
    if (needBags) {
      final List<String>? got = await showHlSheet<List<String>>(
        context,
        builder: (BuildContext c) => BagLabelsForm(
          title: tr('Bag labels'),
          body: tr('Type the label on every bag you packed. The rider enters the same labels at pickup.'),
          confirm: tr('Mark as packed'),
        ),
      );
      if (got == null || !mounted) {
        return;
      }
      bags = got;
    }
    await _act('ready', body: <String, dynamic>{'bag_qrs': bags}, done: tr('Ready. A rider is on the way.'));
  }

  /// _confirmAndAccept records that the UPI money reached the store's bank account, then accepts the
  /// order in the same tap (the customer's UPI app answer is only a claim; this check is what counts).
  Future<void> _confirmAndAccept(String paymentId) async {
    setState(() => _working = true);
    try {
      await ref.read(apiProvider).post('/v1/partner/payments/${Uri.encodeComponent(paymentId)}/received');
      final Map<String, dynamic> o = await _fetch();
      if (asString(o['status']) == 'placed') {
        final Map<String, dynamic> out = await ref.read(apiProvider).post('$_path/accept');
        ref.invalidate(boardProvider);
        setState(() { _order = Future<Map<String, dynamic>>.value(asMap(out['order'])); });
      } else {
        ref.invalidate(boardProvider);
        setState(() { _order = Future<Map<String, dynamic>>.value(o); });
      }
      if (mounted) {
        showHlToast(
            context,
            asString(o['status']) == 'cancelled'
                ? tr('Recorded. Return {amount} to the customer from Refunds before the deadline.', {'amount': formatRupees(asInt(o['total_paise']))})
                : tr('Payment confirmed and order accepted. You can start packing.'));
      }
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
        setState(() { _order = _fetch(); });
      }
    } finally {
      if (mounted) {
        setState(() => _working = false);
      }
    }
  }

  /// _notReceived tells the customer the money did not arrive (after asking the shop to be sure).
  Future<void> _notReceived(String paymentId, int amountPaise) async {
    final bool? sure = await showHlSheet<bool>(context, builder: (BuildContext c) {
      final HlThemeData t = c.hl;
      return ListView(shrinkWrap: true, padding: EdgeInsets.all(t.space.xl), children: <Widget>[
        Text(tr('Money not in your bank?'), style: t.type.title),
        SizedBox(height: t.space.xs),
        Text(tr('Check your bank app for {amount} first. The customer is told to check their bank or pay again.', {'amount': formatRupees(amountPaise)}),
            style: t.type.caption),
        SizedBox(height: t.space.lg),
        SecondaryButton(label: tr('Not received'), icon: FluentIcons.dismiss_24_regular, danger: true, onPressed: () => Navigator.of(c).pop(true)),
        SizedBox(height: t.space.sm),
        SecondaryButton(label: tr('Go back'), onPressed: () => Navigator.of(c).pop(false)),
      ]);
    });
    if (sure != true || !mounted) {
      return;
    }
    setState(() => _working = true);
    try {
      await ref.read(apiProvider).post('/v1/partner/payments/${Uri.encodeComponent(paymentId)}/not-received');
      ref.invalidate(boardProvider);
      setState(() { _order = _fetch(); });
      if (mounted) {
        showHlToast(context, tr('The customer has been told.'));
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

  /// _reject asks for a reason, then rejects.
  Future<void> _reject() async {
    final String? reason = await showHlSheet<String>(context, builder: (BuildContext c) {
      final HlThemeData t = c.hl;
      return ListView(shrinkWrap: true, padding: EdgeInsets.all(t.space.xl), children: <Widget>[
        Text(tr('Why can you not take it?'), style: t.type.title),
        Text(tr('The customer is told and refunded in full.'), style: t.type.caption),
        SizedBox(height: t.space.md),
        for (final String r in rejectReasons)
          Padding(padding: EdgeInsets.only(bottom: t.space.sm), child: SecondaryButton(label: rejectWords(r), onPressed: () => Navigator.of(c).pop(r))),
      ]);
    });
    if (reason != null) {
      await _act('reject', body: <String, dynamic>{'reason': reason}, done: tr('Order rejected.'));
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return HlPage(
      title: tr('Order'),
      onBack: () => goBack(context, 'order'),
      actions: <Widget>[HlIconButton(icon: FluentIcons.arrow_clockwise_24_regular, label: tr('Refresh'), onPressed: () => setState(() { _order = _fetch(); }))],
      body: HlLoaded<Map<String, dynamic>>(
        future: _order,
        onRetry: () => setState(() { _order = _fetch(); }),
        builder: (BuildContext c, Map<String, dynamic> o) {
          final String status = asString(o['status']);
          final List<Map<String, dynamic>> lines = asMapList(o['lines']);
          final List<Map<String, dynamic>> pending = asMapList(o['pending_payments']);
          return ListView(padding: EdgeInsets.fromLTRB(t.space.lg, 0, t.space.lg, t.space.xxl), children: <Widget>[
            Row(children: <Widget>[
              Expanded(child: Text('#${asString(o['code'])}', style: t.type.display)),
              StatusPill(text: statusWords(status), colour: statusColour(t, status)),
            ]),
            Text('${asString(o['tier']).replaceAll('_', ' ')} · ${asString(o['payment_method']).replaceAll('_', ' ')}', style: t.type.caption),
            for (final Map<String, dynamic> p in pending) _pendingPayment(t, p, cancelled: status == 'cancelled'),
            if (asString(o['prescription_status']).isNotEmpty)
              PrescriptionCard(orderId: widget.orderId, status: asString(o['prescription_status']), onDecided: () => setState(() { _order = _fetch(); })),
            SizedBox(height: t.space.lg),
            Text(lines.length == 1 ? tr('1 item to pack') : tr('{n} items to pack', {'n': lines.length}), style: t.type.heading),
            for (final Map<String, dynamic> l in lines) _line(t, status, l, asMapList(o['substitutions'])),
            // Printing orders carry files to print; other orders show nothing here.
            PrintJobsSection(orderId: widget.orderId),
            if (asMap(o['bill']).isNotEmpty) ...<Widget>[
              SizedBox(height: t.space.lg),
              BillCard(bill: Bill.fromJson(asMap(o['bill']))),
            ],
            SizedBox(height: t.space.xl),
            ..._actions(t, status, o),
            SizedBox(height: t.space.md),
            Text(tr('Sold by {seller}', {'seller': asString(o['seller_name'], asString(o['store_name']))}), style: t.type.caption),
          ]);
        },
      ),
    );
  }

  /// _pendingPayment is a UPI payment waiting for the store to see it in its bank app. It shows what
  /// the customer's UPI app answered (paid, failed or no answer) with its reference, so the shop
  /// knows what to look for; owners and managers then confirm and accept in one slide.
  ///
  /// On an order already cancelled (nobody confirmed in time) it asks whether the money came anyway:
  /// recording it makes the shop owe the customer that amount back.
  Widget _pendingPayment(HlThemeData t, Map<String, dynamic> p, {bool cancelled = false}) {
    final String utr = asString(p['claimed_utr']);
    final String txn = asString(p['app_txn_id']);
    final String result = asString(p['app_result']);
    final int amount = asInt(p['amount_paise']);
    final bool manage = canManage(ref.watch(meProvider).value ?? <String, dynamic>{});
    final (IconData icon, Color colour, String said) = switch (result) {
      'success' => (FluentIcons.checkmark_circle_24_filled, t.colors.success, tr('Customer\'s UPI app says: paid')),
      'submitted' => (FluentIcons.clock_24_filled, t.colors.warning, tr('Customer\'s UPI app says: bank is processing')),
      'failure' => (FluentIcons.dismiss_circle_24_filled, t.colors.danger, tr('Customer\'s UPI app says: failed')),
      _ => (FluentIcons.info_24_filled, HlBrand.blue, tr('No answer from the customer\'s UPI app yet')),
    };
    return Padding(
      padding: EdgeInsets.only(top: t.space.md),
      child: BrandCard(
        child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          Text(cancelled ? tr('Order closed: was {amount} paid?', {'amount': formatRupees(amount)}) : tr('Check {amount} by UPI', {'amount': formatRupees(amount)}),
              style: t.type.heading),
          if (cancelled) ...<Widget>[
            SizedBox(height: t.space.xs),
            Text(
                tr('Nobody confirmed this UPI payment in time, so the order was cancelled. If {amount} is in your bank, record it: you then return it to the customer from Refunds.',
                    {'amount': formatRupees(amount)}),
                style: t.type.caption.copyWith(color: t.colors.warning)),
          ],
          SizedBox(height: t.space.sm),
          Row(children: <Widget>[
            Icon(icon, color: colour, size: 22),
            SizedBox(width: t.space.sm),
            Expanded(child: Text(said, style: t.type.label)),
          ]),
          if (utr.isNotEmpty || txn.isNotEmpty) ...<Widget>[
            SizedBox(height: t.space.xs),
            if (utr.isNotEmpty) SelectableText(tr('UPI reference (UTR): {utr}', {'utr': utr}), style: t.type.caption.copyWith(color: t.colors.ink)),
            if (txn.isNotEmpty) SelectableText(tr('UPI app transaction: {txn}', {'txn': txn}), style: t.type.caption.copyWith(color: t.colors.ink)),
          ],
          SizedBox(height: t.space.xs),
          Text(tr('Open your bank app and check that {amount} arrived before you accept.', {'amount': formatRupees(amount)}), style: t.type.caption),
          SizedBox(height: t.space.md),
          if (manage) ...<Widget>[
            SlideToConfirm(
                label: cancelled ? tr('Money arrived · Return it') : tr('Amount received · Accept order'),
                busy: _working,
                onConfirmed: () => _confirmAndAccept(asString(p['id']))),
            SizedBox(height: t.space.sm),
            SecondaryButton(label: tr('Not received'), icon: FluentIcons.dismiss_24_regular, danger: true, compact: true,
                onPressed: _working ? null : () => _notReceived(asString(p['id']), amount)),
          ] else
            Text(tr('Ask the owner or a manager to check the bank and accept this order.'), style: t.type.label.copyWith(color: t.colors.warning)),
        ]),
      ),
    );
  }

  /// _actions are the next steps for the order's status.
  List<Widget> _actions(HlThemeData t, String status, Map<String, dynamic> o) {
    switch (status) {
      case 'placed':
        // Two equal choices side by side: neither is styled to push the store one way.
        return <Widget>[
          Row(children: <Widget>[
            Expanded(child: SecondaryButton(key: const ValueKey<String>('reject'), label: tr('Cannot take it'), icon: FluentIcons.dismiss_24_regular, onPressed: _working ? null : _reject)),
            SizedBox(width: t.space.sm),
            Expanded(child: SecondaryButton(key: const ValueKey<String>('accept'), label: tr('Accept order'), icon: FluentIcons.checkmark_24_regular, onPressed: _working ? null : () => _act('accept', done: tr('Accepted.')))),
          ]),
        ];
      case 'accepted':
        return <Widget>[PrimaryPill(label: tr('Start packing'), icon: FluentIcons.box_checkmark_24_regular, phase: _working ? ButtonPhase.loading : ButtonPhase.idle, onPressed: _working ? null : () => _act('packing'))];
      case 'packing':
        return <Widget>[SlideToConfirm(label: tr('Slide when packed'), busy: _working, onConfirmed: () => _packed(o))];
      case 'ready':
        final String code = asString(o['pickup_code']);
        return <Widget>[
          HlCard(
            colour: t.colors.surface,
            child: Column(children: <Widget>[
              Text(tr('Pickup code'), style: t.type.label.copyWith(color: t.colors.ink)),
              Text(code.isEmpty ? '—' : code, style: t.type.bigNumber.copyWith(color: t.colors.ink, letterSpacing: 8)),
              Text(tr('Tell this code to the rider when you hand the order over; they enter it in their app.'), textAlign: TextAlign.center, style: t.type.caption.copyWith(color: t.colors.ink.withValues(alpha: 0.7))),
            ]),
          ),
        ];
      case 'returned_to_store':
        final String back = asString(o['return_code']);
        if (back.isEmpty) {
          return <Widget>[];
        }
        return <Widget>[
          HlCard(
            key: const ValueKey<String>('return-code'),
            colour: t.colors.surface,
            child: Column(children: <Widget>[
              Text(tr('The customer refused this order'), style: t.type.label.copyWith(color: t.colors.ink)),
              Text(back, style: t.type.bigNumber.copyWith(color: t.colors.ink, letterSpacing: 8)),
              Text(tr('Give this code to the rider when they hand the goods back.'),
                  textAlign: TextAlign.center, style: t.type.caption.copyWith(color: t.colors.ink.withValues(alpha: 0.7))),
            ]),
          ),
          SizedBox(height: t.space.md),
          SlideToConfirm(label: tr('Slide when the goods are back'), busy: _working, onConfirmed: _backAtStore),
        ];
      default:
        return <Widget>[];
    }
  }

  /// _backAtStore records that a refused order's goods are back on the shelf.
  Future<void> _backAtStore() async {
    setState(() => _working = true);
    try {
      await ref.read(apiProvider).post('/v1/partner/orders/${Uri.encodeComponent(widget.orderId)}/back-at-store');
      ref.invalidate(boardProvider);
      setState(() { _order = _fetch(); });
      if (mounted) {
        showHlToast(context, tr('Back on the shelf. The rider is paid for the trip.'));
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

  /// _line is one item to pack with its actions: out of stock, offer a substitute, weigh.
  Widget _line(HlThemeData t, String status, Map<String, dynamic> l, List<Map<String, dynamic>> subs) {
    final int no = asInt(l['line_no']);
    final bool packing = <String>{'accepted', 'packing'}.contains(status);
    final bool out = asString(l['status']) == 'unavailable';
    final bool loose = l['sold_loose'] == true;
    final int weighed = asInt(l['weighed_g']);
    final Map<String, dynamic> sub = subs.firstWhere((Map<String, dynamic> s) => asInt(s['line_no']) == no, orElse: () => <String, dynamic>{});
    final String pref = asString(l['substitution_pref'], 'similar');
    return Padding(
      padding: EdgeInsets.only(top: t.space.sm),
      child: HlCard(
        key: ValueKey<String>('line-$no'),
        child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          Row(children: <Widget>[
            Text('${asInt(l['qty'])}×', style: t.type.title),
            SizedBox(width: t.space.md),
            Expanded(
              child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                Text(asString(l['name']), style: t.type.label),
                Text('${asString(l['unit'])} · ${formatRupees(asInt(l['unit_paise']))}', style: t.type.caption),
                Text(tr('If out: {pref}', {'pref': substitutionWords(pref)}), style: t.type.caption),
                if (loose)
                  Text(
                    weighed > 0 ? tr('Weighed {g} g (ordered {w} g)', {'g': weighed, 'w': asInt(l['weight_g'])}) : tr('Weigh {w} g', {'w': asInt(l['weight_g'])}),
                    style: t.type.caption,
                  ),
                if (out) Text(tr('Marked out of stock'), style: t.type.caption.copyWith(color: t.colors.danger)),
                if (sub.isNotEmpty) Text(tr('Offered {name} — waiting for the customer', {'name': asString(sub['name'])}), style: t.type.caption.copyWith(color: t.colors.link)),
              ]),
            ),
          ]),
          if (packing && !out) ...<Widget>[
            SizedBox(height: t.space.sm),
            Wrap(spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
              HlChip(
                key: ValueKey<String>('out-$no'),
                label: tr('Out of stock'),
                selected: false,
                onTap: _working ? null : () => _act('lines/$no/out-of-stock', done: tr('Marked out of stock. The customer is told.')),
              ),
              if (pref != 'none' && sub.isEmpty) HlChip(key: ValueKey<String>('sub-$no'), label: tr('Offer a substitute'), selected: false, onTap: _working ? null : () => _substitute(l)),
              if (loose) HlChip(key: ValueKey<String>('weigh-$no'), label: tr('Weigh'), selected: false, onTap: _working ? null : () => _weigh(l)),
            ]),
          ],
        ]),
      ),
    );
  }

  /// _substitute picks another item from the shelf; the customer accepts or declines it.
  Future<void> _substitute(Map<String, dynamic> line) async {
    final Map<String, dynamic>? pick = await showHlSheet<Map<String, dynamic>>(context, builder: (BuildContext c) => _SubstituteSheet(line: line));
    if (pick != null) {
      await _act('lines/${asInt(line['line_no'])}/substitute', body: pick, done: tr('Offered. The customer chooses.'));
    }
  }

  /// _weigh records the packed weight of a loose item.
  Future<void> _weigh(Map<String, dynamic> line) async {
    final int? g = await showHlSheet<int>(context, builder: (BuildContext c) => _WeighSheet(ordered: asInt(line['weight_g'])));
    if (g != null) {
      await _act('lines/${asInt(line['line_no'])}/weight', body: <String, dynamic>{'weighed_g': g}, done: tr('Weight saved.'));
    }
  }
}

/// substitutionWords is the customer's choice for an item that is out.
String substitutionWords(String pref) => switch (pref) {
      'none' => tr('do not replace'),
      'call' => tr('call me'),
      _ => tr('similar item'),
    };

/// paymentWords names a payment state on the board.
String paymentWords(String s) => switch (s) {
      'paid' => tr('Paid'),
      'pending' => tr('Payment pending'),
      'cod' || 'cash_due' => tr('Cash on delivery'),
      'refunded' => tr('Refunded'),
      _ => s.replaceAll('_', ' '),
    };

/// _WeighSheet asks for the weight on the scale in grams.
class _WeighSheet extends StatefulWidget {
  /// Creates the sheet; [ordered] is the weight the customer asked for.
  const _WeighSheet({required this.ordered});

  /// ordered is the ordered weight in grams.
  final int ordered;

  @override
  State<_WeighSheet> createState() => _WeighSheetState();
}

/// _WeighSheetState holds the typed grams.
class _WeighSheetState extends State<_WeighSheet> {
  /// _grams is the weight typed.
  late final TextEditingController _grams = TextEditingController(text: widget.ordered > 0 ? '${widget.ordered}' : '');

  @override
  void dispose() {
    _grams.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final int? v = int.tryParse(_grams.text.trim());
    return Padding(
      padding: EdgeInsets.fromLTRB(t.space.xl, t.space.lg, t.space.xl, t.space.xl + MediaQuery.viewInsetsOf(context).bottom),
      child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
        Text(tr('Weight on the scale'), style: t.type.title),
        Text(tr('The customer pays for what you weigh, within the limit they agreed to.'), style: t.type.caption),
        TextBox(key: const ValueKey<String>('weigh-grams'), controller: _grams, label: tr('Grams'), example: '500', keyboard: TextInputType.number, max: 6, onChanged: (_) => setState(() {})),
        SizedBox(height: t.space.lg),
        PrimaryPill(
          key: const ValueKey<String>('weigh-save'),
          label: tr('Save weight'),
          disabledReason: v == null || v <= 0 ? tr('Enter the grams') : null,
          onPressed: v == null || v <= 0 ? null : () => Navigator.of(context).pop(v),
        ),
      ]),
    );
  }
}

/// _SubstituteSheet lists in-stock items to offer instead, with a quantity.
class _SubstituteSheet extends ConsumerStatefulWidget {
  /// Creates the sheet.
  const _SubstituteSheet({required this.line});

  /// line is the item that is out.
  final Map<String, dynamic> line;

  @override
  ConsumerState<_SubstituteSheet> createState() => _SubstituteSheetState();
}

/// _SubstituteSheetState holds the search and the pick.
class _SubstituteSheetState extends ConsumerState<_SubstituteSheet> {
  /// _stock is the store's shelf.
  late Future<List<Map<String, dynamic>>> _stock = _fetchStock();

  /// _fetchStock reads the shelf.
  Future<List<Map<String, dynamic>>> _fetchStock() => ref.read(apiProvider).getList('/v1/partner/stock', 'stock');

  /// _query filters the shelf.
  String _query = '';

  /// _offer is the chosen item (none until the store picks).
  String? _offer;

  /// _qty is how many.
  late int _qty = asInt(widget.line['qty'], 1).clamp(1, 99);

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return Padding(
      padding: EdgeInsets.fromLTRB(t.space.xl, t.space.lg, t.space.xl, t.space.xl + MediaQuery.viewInsetsOf(context).bottom),
      child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
        Text(tr('Instead of {name}', {'name': asString(widget.line['name'])}), style: t.type.title),
        Text(tr('The customer sees the new price and must agree. If they say no, the item is removed and refunded.'), style: t.type.caption),
        TextField(
          decoration: InputDecoration(labelText: tr('Search your shelf'), prefixIcon: const Icon(FluentIcons.search_24_regular)),
          onChanged: (String v) => setState(() => _query = v.trim().toLowerCase()),
        ),
        SizedBox(height: t.space.sm),
        ConstrainedBox(
          constraints: const BoxConstraints(maxHeight: 280),
          child: HlLoaded<List<Map<String, dynamic>>>(
            future: _stock,
            onRetry: () => setState(() { _stock = _fetchStock(); }),
            builder: (BuildContext c, List<Map<String, dynamic>> rows) {
              final List<Map<String, dynamic>> list = rows
                  .where((Map<String, dynamic> r) => asInt(r['free']) > 0 && r['is_active'] != false && asString(r['product_id']) != asString(widget.line['product_id']))
                  .where((Map<String, dynamic> r) => _query.isEmpty || asString(r['name']).toLowerCase().contains(_query))
                  .toList();
              if (list.isEmpty) {
                return Text(tr('Nothing in stock matches.'), style: t.type.caption);
              }
              return ListView(shrinkWrap: true, children: <Widget>[
                for (final Map<String, dynamic> r in list)
                  HlCard(
                    key: ValueKey<String>('sub-pick-${asString(r['offer_id'])}'),
                    colour: _offer == asString(r['offer_id']) ? t.colors.tint(t.colors.accent, 0.14) : t.colors.surface,
                    onTap: () => setState(() => _offer = asString(r['offer_id'])),
                    child: Row(children: <Widget>[
                      Icon(_offer == asString(r['offer_id']) ? FluentIcons.radio_button_24_filled : FluentIcons.radio_button_24_regular, color: t.colors.ink2),
                      SizedBox(width: t.space.sm),
                      Expanded(
                        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                          Text(asString(r['name']), style: t.type.label),
                          Text('${asString(r['unit'])} · ${formatRupees(asInt(r['price_paise']))} · ${tr('{n} free', {'n': asInt(r['free'])})}', style: t.type.caption),
                        ]),
                      ),
                    ]),
                  ),
              ]);
            },
          ),
        ),
        SizedBox(height: t.space.sm),
        Row(children: <Widget>[
          Expanded(child: Text(tr('Quantity'), style: t.type.label)),
          HlIconButton(icon: FluentIcons.subtract_24_regular, label: tr('Fewer'), filled: false, onPressed: _qty > 1 ? () => setState(() => _qty--) : null),
          Text('$_qty', style: t.type.title),
          HlIconButton(icon: FluentIcons.add_24_regular, label: tr('More'), filled: false, onPressed: _qty < 99 ? () => setState(() => _qty++) : null),
        ]),
        SizedBox(height: t.space.md),
        PrimaryPill(
          key: const ValueKey<String>('sub-send'),
          label: tr('Offer to the customer'),
          disabledReason: _offer == null ? tr('Choose an item') : null,
          onPressed: _offer == null ? null : () => Navigator.of(context).pop(<String, dynamic>{'offer_id': _offer, 'qty': _qty}),
        ),
      ]),
    );
  }
}

/// PrescriptionCard lets the store's registered pharmacist open the customer's prescription (kept
/// out of screenshots) and accept it or say why not. Packing waits for an accepted prescription.
class PrescriptionCard extends ConsumerWidget {
  /// Creates the card.
  const PrescriptionCard({super.key, required this.orderId, required this.status, required this.onDecided});

  /// orderId is the order.
  final String orderId;

  /// status is pending, approved or rejected.
  final String status;

  /// onDecided reloads the order.
  final VoidCallback onDecided;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final HlThemeData t = context.hl;
    final bool pending = status == 'pending';
    return Padding(
      padding: EdgeInsets.only(top: t.space.md),
      child: HlCard(
        key: const ValueKey<String>('prescription'),
        colour: pending ? t.colors.tint(t.colors.warning, 0.14) : t.colors.surface,
        child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          Row(children: <Widget>[
            Icon(FluentIcons.pill_24_regular, color: t.colors.ink2),
            SizedBox(width: t.space.sm),
            Expanded(child: Text(tr('Prescription'), style: t.type.heading)),
          ]),
          Align(
            alignment: Alignment.centerLeft,
            child: StatusPill(
              text: switch (status) { 'approved' => tr('Accepted'), 'rejected' => tr('Not accepted'), _ => tr('Pharmacist to check') },
              colour: switch (status) { 'approved' => t.colors.success, 'rejected' => t.colors.danger, _ => t.colors.warning },
            ),
          ),
          if (pending) ...<Widget>[
            SizedBox(height: t.space.xs),
            EncryptionNote(text: tr('Only your pharmacist may open it, and only while the order is open. Every opening is logged.')),
            SizedBox(height: t.space.sm),
            SecondaryButton(
              key: const ValueKey<String>('rx-open'),
              label: tr('Check the prescription'),
              icon: FluentIcons.lock_open_24_regular,
              onPressed: () async {
                final bool? done = await Navigator.of(context).push<bool>(MaterialPageRoute<bool>(builder: (_) => PrescriptionPage(orderId: orderId)));
                if (done == true) {
                  onDecided();
                }
              },
            ),
          ],
        ]),
      ),
    );
  }
}

/// PrescriptionPage shows the file (no screenshots) with Accept / Not accepted, equal weight.
class PrescriptionPage extends ConsumerStatefulWidget {
  /// Creates the page.
  const PrescriptionPage({super.key, required this.orderId});

  /// orderId is the order.
  final String orderId;

  @override
  ConsumerState<PrescriptionPage> createState() => _PrescriptionPageState();
}

/// _PrescriptionPageState holds the file and the pharmacist's entries.
class _PrescriptionPageState extends ConsumerState<PrescriptionPage> {
  /// _file is the prescription's bytes.
  late final Future<List<int>> _file = ref.read(apiProvider).getBytes('/v1/partner/orders/${Uri.encodeComponent(widget.orderId)}/prescription');

  /// _reg is the pharmacist's registration number.
  final TextEditingController _reg = TextEditingController();

  /// _note is the reason when it is not accepted.
  final TextEditingController _note = TextEditingController();

  /// _busy is true while sending.
  bool _busy = false;

  @override
  void dispose() {
    _reg.dispose();
    _note.dispose();
    super.dispose();
  }

  /// _decide sends the pharmacist's decision.
  Future<void> _decide(bool approve) async {
    if (_reg.text.trim().isEmpty || (!approve && _note.text.trim().isEmpty)) {
      showHlToast(context, _reg.text.trim().isEmpty ? tr('Enter the pharmacist\'s registration number.') : tr('Say why it cannot be accepted.'), error: true);
      return;
    }
    setState(() => _busy = true);
    try {
      await ref.read(apiProvider).post('/v1/partner/orders/${Uri.encodeComponent(widget.orderId)}/prescription/decision',
          body: <String, dynamic>{'approve': approve, 'pharmacist_reg': _reg.text.trim(), 'note': _note.text.trim()});
      if (mounted) {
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
    return SecureScreen(
      child: HlPage(
        title: tr('Prescription'),
        onBack: () => Navigator.of(context).pop(),
        body: ListView(padding: EdgeInsets.fromLTRB(t.space.lg, 0, t.space.lg, t.space.xxl), children: <Widget>[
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
              return ClipRRect(
                borderRadius: BorderRadius.circular(t.radius.md),
                child: Image.memory(
                  Uint8List.fromList(data),
                  fit: BoxFit.contain,
                  errorBuilder: (_, _, _) => Padding(
                    padding: EdgeInsets.all(t.space.lg),
                    child: SecondaryButton(
                      label: tr('Open the PDF'),
                      icon: FluentIcons.document_pdf_24_regular,
                      onPressed: () => ref.read(printSenderProvider).send(data, name: 'prescription.pdf', contentType: 'application/pdf'),
                    ),
                  ),
                ),
              );
            },
          ),
          SizedBox(height: t.space.md),
          TextBox(key: const ValueKey<String>('rx-reg'), controller: _reg, label: tr('Pharmacist registration number'), example: 'MH-12345', max: 40),
          TextBox(key: const ValueKey<String>('rx-note'), controller: _note, label: tr('Note (needed if not accepted)'), example: tr('Prescription is more than 6 months old'), max: 200),
          SizedBox(height: t.space.lg),
          Row(children: <Widget>[
            Expanded(child: SecondaryButton(key: const ValueKey<String>('rx-reject'), label: tr('Not accepted'), onPressed: _busy ? null : () => _decide(false))),
            SizedBox(width: t.space.sm),
            Expanded(child: SecondaryButton(key: const ValueKey<String>('rx-approve'), label: tr('Accept'), onPressed: _busy ? null : () => _decide(true))),
          ]),
        ]),
      ),
    );
  }
}
