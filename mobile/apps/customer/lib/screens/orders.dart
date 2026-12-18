// Orders and aftercare (MILESTONE2_DESIGN 4.8–4.9): the orders list, and one order's page with its
// timeline, codes, substitutions to answer, the server's bill, cancel (with the server's preview of
// any charge first — as easy as ordering), returns, size exchanges, the store's refund, reviews and
// invoices (saved as PDF to the phone's files). Nothing here works out money: every amount is the
// server's.

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import '../shell.dart';
import '../state.dart';
import '../ui/common.dart';
import 'health.dart';
import 'logistics.dart';
import '../ui/files.dart';
import '../ui/routes.dart';
import 'help.dart';
import 'refunds.dart';

/// returnReasons are the words for the server's return reason keys.
Map<String, String> get returnReasons => <String, String>{
  'wrong_item': tr('Wrong item'),
  'damaged': tr('Arrived damaged'),
  'defective': tr('Does not work'),
  'missing_part': tr('Something is missing'),
  'size': tr('Size does not fit'),
  'changed_mind': tr('Changed my mind (unopened)'),
};

/// cancelReasons are the plain reasons offered when cancelling.
/// The English reason is what the store sees; the phone shows it in the chosen language.
const List<String> cancelReasons = <String>['Ordered by mistake', 'Want to change items', 'Delivery time too long', 'Found it elsewhere', 'Other'];

/// OrdersScreen lists the customer's orders.
class OrdersScreen extends ConsumerWidget {
  /// Creates the list.
  const OrdersScreen({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final HlThemeData t = context.hl;
    final AsyncValue<List<Map<String, dynamic>>> orders = ref.watch(myOrdersProvider);
    return Scaffold(
      body: RefreshIndicator(
        onRefresh: () => ref.refresh(myOrdersProvider.future),
        child: CustomScrollView(slivers: <Widget>[
          SliverSafeArea(
            bottom: false,
            sliver: SliverToBoxAdapter(
              child: Padding(
                padding: EdgeInsets.fromLTRB(t.space.lg, t.space.lg, t.space.lg, t.space.md),
                child: Row(children: <Widget>[
                  Expanded(child: Text(tr('Orders'), style: t.type.display)),
                  const MascotView(pose: MascotPose.orderHistory, size: 72, motion: MascotMotion.float),
                ]),
              ),
            ),
          ),
          const SliverToBoxAdapter(child: SlotView(slotKey: 'slot:orders:top_banner')),
          ...orders.when(
            data: (List<Map<String, dynamic>> list) => list.isEmpty
                ? <Widget>[
                    SliverFillRemaining(
                      hasScrollBody: false,
                      child: Center(
                        child: StateMessage(
                            lottieKey: 'cust.basket.empty', title: tr('No orders yet.'), body: tr('Your orders and bookings appear here.'), action: tr('Start shopping'), onAction: () => context.go('/home')),
                      ),
                    ),
                  ]
                : <Widget>[
                    SliverPadding(
                      padding: EdgeInsets.symmetric(horizontal: t.space.lg),
                      sliver: SliverList.separated(
                        itemCount: list.length,
                        separatorBuilder: (_, _) => SizedBox(height: t.space.sm),
                        itemBuilder: (BuildContext c, int i) => ScrollReveal(child: _OrderRow(order: list[i])),
                      ),
                    ),
                  ],
            loading: () => <Widget>[const SliverToBoxAdapter(child: Padding(padding: EdgeInsets.all(16), child: ListSkeleton()))],
            error: (Object e, _) => <Widget>[SliverFillRemaining(child: ErrorMessage(error: e, onRetry: () => ref.invalidate(myOrdersProvider)))],
          ),
          SliverToBoxAdapter(child: SizedBox(height: dockClearance(context))),
        ]),
      ),
    );
  }
}

/// _OrderRow is one order in the list.
class _OrderRow extends StatelessWidget {
  /// Creates the row.
  const _OrderRow({required this.order});

  /// order is the order row.
  final Map<String, dynamic> order;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final String status = asString(order['status']);
    return HlCard(
      onTap: () => context.push(orderRoute(asString(order['id']), asString(order['kind']))),
      semanticLabel: '${asString(order['store_name'])}, ${statusWords(status)}',
      child: Row(children: <Widget>[
        Expanded(
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
            Text(asString(order['store_name']), maxLines: 1, overflow: TextOverflow.ellipsis, style: t.type.label),
            Text('#${asString(order['code'])} · ${whenText(order['created_at'])}', style: t.type.caption),
            SizedBox(height: t.space.xs),
            StatusPill(text: statusWords(status), colour: statusColour(t, status)),
          ]),
        ),
        Text(formatRupees(asInt(order['total_paise'])), style: t.type.price),
      ]),
    );
  }
}

/// OrderDetailScreen is one order with its aftercare.
class OrderDetailScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const OrderDetailScreen({super.key, required this.orderId});

  /// orderId is the order.
  final String orderId;

  @override
  ConsumerState<OrderDetailScreen> createState() => _OrderDetailScreenState();
}

/// _OrderDetailScreenState loads the order and runs its actions.
class _OrderDetailScreenState extends ConsumerState<OrderDetailScreen> {
  /// _load is the request.
  late Future<Map<String, dynamic>> _load = _fetch();

  /// _path is the order's address on the server.
  String get _path => '/v1/orders/${Uri.encodeComponent(widget.orderId)}';

  /// _refunds are the refunds the store owes for this order (direct pay), read with the order.
  late Future<List<Map<String, dynamic>>> _refunds = _fetchRefunds();

  /// _fetch reads the order.
  Future<Map<String, dynamic>> _fetch() async => asMap((await ref.read(apiProvider).get(_path))['order']);

  /// _fetchRefunds reads this order's store refunds (none is the usual answer).
  Future<List<Map<String, dynamic>>> _fetchRefunds() async {
    try {
      final List<Map<String, dynamic>> all = await ref.read(apiProvider).getList('/v1/me/refunds', 'refunds');
      return all.where((Map<String, dynamic> r) => asString(r['order_id']) == widget.orderId).toList();
    } on ApiError {
      return <Map<String, dynamic>>[];
    }
  }

  /// _reload reads the order again and refreshes the list.
  void _reload() {
    ref.invalidate(myOrdersProvider);
    setState(() {
      _load = _fetch();
      _refunds = _fetchRefunds();
    });
  }

  @override
  Widget build(BuildContext context) {
    return Loaded<Map<String, dynamic>>(
      future: _load,
      onRetry: _reload,
      builder: (BuildContext c, Map<String, dynamic> o) => _page(c, o),
    );
  }

  /// _page draws the loaded order.
  Widget _page(BuildContext context, Map<String, dynamic> o) {
    final HlThemeData t = context.hl;
    final String status = asString(o['status']);
    final bool live = openStatuses.contains(status);
    final bool delivered = <String>{'delivered', 'rated', 'settled'}.contains(status);
    final List<Map<String, dynamic>> subs = asMapList(o['substitutions']);
    final List<Map<String, dynamic>> lines = asMapList(o['lines']);
    final String deliveryCode = asString(o['delivery_code']);
    return PageFrame(
      title: tr('Order #{o}', {'o': asString(o['code'])}),
      routeName: 'order',
      actions: <Widget>[
        // "More" opens a spring menu with this order's actions. The same actions also stay as plain
        // buttons on the page, so cancelling is never hidden behind a menu.
        Builder(
          builder: (BuildContext anchor) => HlIconButton(
            icon: FluentIcons.more_horizontal_24_regular,
            label: tr('More'),
            onPressed: () => _more(anchor, canCancel: live && status != 'arriving' && status != 'picked_up', delivered: delivered, lines: lines, order: o),
          ),
        ),
      ],
      body: RefreshIndicator(
        onRefresh: () async => _reload(),
        child: ListView(padding: EdgeInsets.fromLTRB(t.space.lg, 0, t.space.lg, t.space.xxl), children: <Widget>[
          Row(children: <Widget>[
            StatusPill(text: statusWords(status), colour: statusColour(t, status)),
            const Spacer(),
            Text(paymentWords(asString(o['payment_method'])), style: t.type.caption),
          ]),
          SizedBox(height: t.space.md),
          Text(asString(o['store_name']), style: t.type.title),
          SellerLine(seller: asString(o['seller_name'])),
          SizedBox(height: t.space.lg),
          if (status == 'payment_pending')
            PrimaryPill(label: tr('Pay now'), onPressed: () => context.push('/pay/${widget.orderId}'))
          else if (live)
            PrimaryPill(label: tr('Track order'), icon: FluentIcons.navigation_24_regular, onPressed: () => context.push('/track/${widget.orderId}')),
          // A parcel or move has its own codes: pick-up, each stop, the receiver and a return.
          if (asString(o['kind']) == 'parcel' && (live || status == 'returning_to_sender'))
            ParcelCodes(orderId: widget.orderId)
          else if (deliveryCode.isNotEmpty && live) ...<Widget>[
            SizedBox(height: t.space.lg),
            Text(tr('Delivery code'), style: t.type.label),
            Text(tr('Share it only when you have your order in hand.'), style: t.type.caption),
            SizedBox(height: t.space.sm),
            RevealStrip(code: deliveryCode, ink: t.colors.ink),
          ],
          if (asInt(o['pilot_at_door_paise']) > 0 && live)
            Padding(
              padding: EdgeInsets.only(top: t.space.md),
              child: HlCard(
                colour: t.colors.tint(t.colors.warning, 0.12),
                child: Text(tr('Pay {amount} to the rider at the door.', {'amount': formatRupees(asInt(o['pilot_at_door_paise']))}), style: t.type.label),
              ),
            ),
          for (final Map<String, dynamic> s in subs) _substitution(t, s),
          // Medicines that need a prescription: the pharmacist's check, before packing.
          if (asString(o['prescription_status']).isNotEmpty) ...<Widget>[
            SizedBox(height: t.space.md),
            RxStatusCard(status: asString(o['prescription_status'])),
          ],
          SizedBox(height: t.space.xl),
          Text(tr('Progress'), style: t.type.heading),
          SizedBox(height: t.space.sm),
          StepLine(steps: <StepItem>[
            for (final Map<String, dynamic> h in asMapList(o['history']))
              StepItem(title: statusWords(asString(h['status'])), state: StepPhase.done, time: whenText(h['at']), detail: asString(h['note']).isEmpty ? null : asString(h['note'])),
          ]),
          SizedBox(height: t.space.xl),
          Text(tr('Items'), style: t.type.heading),
          for (final Map<String, dynamic> l in lines)
            Padding(
              padding: EdgeInsets.only(top: t.space.sm),
              child: Row(children: <Widget>[
                Text('${asInt(l['qty'])} ×', style: t.type.label),
                SizedBox(width: t.space.sm),
                Expanded(
                  child: Text(asString(l['status']) == 'unavailable' ? tr('{name} (not available)', {'name': asString(l['name'])}) : asString(l['name']), style: t.type.body),
                ),
                Text(formatRupees(asInt(l['line_paise'])), style: t.type.label),
              ]),
            ),
          if (asMap(o['bill']).isNotEmpty) ...<Widget>[
            SizedBox(height: t.space.xl),
            BillCard(bill: Bill.fromJson(asMap(o['bill']))),
          ],
          if (asInt(o['refund_due_paise']) > 0)
            Padding(
              padding: EdgeInsets.only(top: t.space.md),
              child: Row(children: <Widget>[
                const HlLottie(catalogueKey: 'cust.after.refund_processing', size: 48),
                SizedBox(width: t.space.sm),
                Expanded(child: Text(tr('Refund of {amount} is on its way to where you paid from.', {'amount': formatRupees(asInt(o['refund_due_paise']))}), style: t.type.caption)),
                TextButton(onPressed: () => _refundUpi(context), child: Text(tr('Use UPI ID'))),
              ]),
            ),
          FutureBuilder<List<Map<String, dynamic>>>(
            future: _refunds,
            builder: (BuildContext c, AsyncSnapshot<List<Map<String, dynamic>>> snap) => Column(children: <Widget>[
              for (final Map<String, dynamic> r in snap.data ?? <Map<String, dynamic>>[]) _storeRefund(t, r),
            ]),
          ),
          SizedBox(height: t.space.xl),
          if (live && status != 'arriving' && status != 'picked_up')
            SecondaryButton(label: tr('Cancel order'), icon: FluentIcons.dismiss_24_regular, danger: true, onPressed: () => _cancel(context)),
          if (delivered) ...<Widget>[
            SecondaryButton(label: tr('Rate this order'), icon: FluentIcons.star_24_regular, onPressed: () => _review(context)),
            SizedBox(height: t.space.sm),
            SecondaryButton(label: tr('Return an item'), icon: FluentIcons.box_arrow_left_24_regular, onPressed: () => _return(context, lines)),
            if (lines.any((Map<String, dynamic> l) => asBool(l['exchangeable']))) ...<Widget>[
              SizedBox(height: t.space.sm),
              SecondaryButton(label: tr('Exchange for another size'), icon: FluentIcons.arrow_swap_24_regular, onPressed: () => _exchange(context, o)),
            ],
            SizedBox(height: t.space.sm),
            SecondaryButton(label: tr('Invoices'), icon: FluentIcons.receipt_24_regular, onPressed: () => _invoices(context)),
          ],
          if (status == 'cancelled' && asInt(o['cancel_charge_paise']) > 0)
            Padding(
              padding: EdgeInsets.only(top: t.space.md),
              child: Text(tr('Cancellation charge: {amount}', {'amount': formatRupees(asInt(o['cancel_charge_paise']))}), style: t.type.caption),
            ),
          SlotView(slotKey: 'slot:order_detail:bottom_card', slotContext: <String, dynamic>{'order_id': widget.orderId}, padding: EdgeInsets.only(top: t.space.lg)),
        ]),
      ),
    );
  }

  /// _storeRefund is a refund the store owes for this order, with a way to answer it.
  Widget _storeRefund(HlThemeData t, Map<String, dynamic> r) {
    final String status = asString(r['status']);
    final bool done = status == 'settled';
    return Padding(
      padding: EdgeInsets.only(top: t.space.md),
      child: HlCard(
        onTap: () => context.push('/refunds'),
        semanticLabel: tr('Refund {amount}, {status}', {'amount': formatRupees(asInt(r['amount_paise'])), 'status': refundStatusWords(status)}),
        colour: done ? null : t.colors.tint(t.colors.accent, 0.1),
        child: Row(children: <Widget>[
          HlLottie(catalogueKey: done ? 'cust.after.refund_done' : 'cust.after.refund_processing', size: 44),
          SizedBox(width: t.space.sm),
          Expanded(
            child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
              Text(tr('Refund of {amount} from the store', {'amount': formatRupees(asInt(r['amount_paise']))}), style: t.type.label),
              Text(done ? refundMethodWords(asString(r['method'])) : refundStatusWords(status), style: t.type.caption),
            ]),
          ),
          Icon(FluentIcons.chevron_right_24_regular, color: t.colors.muted),
        ]),
      ),
    );
  }

  /// _exchange asks for another size of a delivered item; the old one is collected when the new one
  /// comes, with the pickup code shown afterwards.
  Future<void> _exchange(BuildContext context, Map<String, dynamic> o) async {
    final Place? place = ref.read(placeProvider);
    if (place?.addressId == null) {
      showHlToast(context, tr('Choose a saved delivery address first.'), error: true);
      return;
    }
    final Map<String, dynamic>? out = await showHlSheet<Map<String, dynamic>>(context,
        builder: (BuildContext c) => _ExchangeSheet(orderId: widget.orderId, storeId: asString(o['store_id']), lines: asMapList(o['lines']), place: place!));
    if (out == null || !context.mounted) {
      return;
    }
    final String code = asString(out['return_pickup_code']);
    showHlToast(context, code.isEmpty ? tr('Exchange booked.') : tr('Exchange booked. Give code {code} to the rider for the old size.', {'code': code}));
    _reload();
    final String newOrder = asString(asMap(out['order'])['order_id']);
    if (newOrder.isNotEmpty) {
      context.push('/order/$newOrder');
    }
  }

  /// _substitution is one replacement the store proposed, with accept and decline.
  Widget _substitution(HlThemeData t, Map<String, dynamic> s) {
    // answer sends the customer's choice.
    Future<void> answer(bool accept) async {
      try {
        await ref.read(apiProvider).post('$_path/substitutions/${Uri.encodeComponent(asString(s['id']))}', body: <String, dynamic>{'accept': accept});
        _reload();
      } on ApiError catch (e) {
        if (mounted) {
          showHlToast(context, e.message, error: true);
        }
      }
    }

    return Padding(
      padding: EdgeInsets.only(top: t.space.md),
      child: HlCard(
        colour: t.colors.tint(t.colors.accent, 0.1),
        child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          Text(tr('The store suggests a replacement'), style: t.type.label),
          Text(tr('{qty} × {name} at {amount} each', {'qty': asInt(s['qty']), 'name': asString(s['name']), 'amount': formatRupees(asInt(s['unit_paise']))}), style: t.type.body),
          if (parseTime(s['answer_by']) != null)
            Text(tr('Please answer by {s}; otherwise it is left out.', {'s': formatTime(parseTime(s['answer_by'])!)}), style: t.type.caption),
          SizedBox(height: t.space.sm),
          Row(children: <Widget>[
            Expanded(child: SecondaryButton(label: tr('Leave it out'), compact: true, onPressed: () => answer(false))),
            SizedBox(width: t.space.sm),
            Expanded(child: PrimaryPill(label: tr('Accept'), icon: FluentIcons.checkmark_24_regular, onPressed: () => answer(true))),
          ]),
        ]),
      ),
    );
  }

  /// _cancel shows the server's preview of what cancelling costs (often nothing), then cancels.
  /// _more opens the order's menu next to the More button and runs the chosen action.
  Future<void> _more(BuildContext anchor, {required bool canCancel, required bool delivered, required List<Map<String, dynamic>> lines, required Map<String, dynamic> order}) async {
    final String status = asString(order['status']);
    final bool live = !delivered && status != 'cancelled' && status != 'payment_pending';
    final bool canAdd = status == 'placed' || status == 'accepted';
    final String? choice = await showSpringMenu<String>(anchor, items: <SpringMenuItem<String>>[
      SpringMenuItem<String>(value: 'refresh', label: tr('Refresh'), icon: FluentIcons.arrow_clockwise_24_regular),
      SpringMenuItem<String>(value: 'help', label: tr('Get help with this order'), icon: FluentIcons.chat_help_24_regular),
      if (canAdd) SpringMenuItem<String>(value: 'add', label: tr('Add more items'), icon: FluentIcons.add_circle_24_regular),
      if (live) SpringMenuItem<String>(value: 'share', label: tr('Share order status'), icon: FluentIcons.share_24_regular),
      if (live) SpringMenuItem<String>(value: 'sos', label: tr('SOS'), icon: FluentIcons.alert_urgent_24_regular, danger: true),
      if (delivered) ...<SpringMenuItem<String>>[
        SpringMenuItem<String>(value: 'invoices', label: tr('Invoices'), icon: FluentIcons.receipt_24_regular),
        SpringMenuItem<String>(value: 'rate', label: tr('Rate this order'), icon: FluentIcons.star_24_regular),
        SpringMenuItem<String>(value: 'return', label: tr('Return an item'), icon: FluentIcons.box_arrow_left_24_regular),
        SpringMenuItem<String>(value: 'refunds', label: tr('Refunds'), icon: FluentIcons.currency_dollar_rupee_24_regular),
      ],
      if (canCancel) SpringMenuItem<String>(value: 'cancel', label: tr('Cancel order'), icon: FluentIcons.dismiss_24_regular, danger: true),
    ]);
    if (!mounted || choice == null) {
      return;
    }
    switch (choice) {
      case 'refresh':
        _reload();
      case 'help':
        await context.push('/support?order=${Uri.encodeComponent(widget.orderId)}');
      case 'add':
        await _addItems(context, asString(order['store_id']));
      case 'share':
        await _share(context);
      case 'sos':
        await raiseSos(context, ref, widget.orderId);
      case 'invoices':
        await _invoices(context);
      case 'rate':
        await _review(context);
      case 'return':
        await _return(context, lines);
      case 'refunds':
        await context.push('/refunds');
      case 'cancel':
        await _cancel(context);
    }
  }

  /// _addItems adds what is in the cart from this order's store to the order (while the store has
  /// not started packing); with nothing from that store in the cart it opens the store.
  Future<void> _addItems(BuildContext context, String storeId) async {
    final List<BasketLine> mine = ref.read(basketProvider).where((BasketLine l) => l.storeId == storeId && !l.isPrint).toList();
    if (mine.isEmpty) {
      showHlToast(context, tr('Add items from this store to your cart, then come back to add them here.'));
      await context.push('/store/${Uri.encodeComponent(storeId)}');
      return;
    }
    try {
      await ref.read(apiProvider).post('$_path/items', idempotencyKey: newId(), body: <String, dynamic>{
        'items': <Map<String, dynamic>>[for (final BasketLine l in mine) <String, dynamic>{'offer_id': l.offerId, 'qty': l.qty}],
      });
      ref.read(basketProvider.notifier).clearStore(storeId);
      if (context.mounted) {
        showHlToast(context, tr('Added to your order.'));
      }
      _reload();
    } catch (e) {
      if (context.mounted) {
        showHlToast(context, errorText(e), error: true);
      }
    }
  }

  /// _share makes a live link to this order's status and opens the share sheet.
  Future<void> _share(BuildContext context) async {
    try {
      final Map<String, dynamic> out = await ref.read(apiProvider).post('/v1/share', body: <String, dynamic>{'kind': 'order', 'id': widget.orderId});
      final String link = '${ref.read(servicesProvider).config.apiBase}${asString(out['link'])}';
      if (context.mounted) {
        await shareText(context, tr('Track my HyperLocall order live: {link}', {'link': link}));
      }
    } catch (e) {
      if (context.mounted) {
        showHlToast(context, errorText(e), error: true);
      }
    }
  }

  /// _refundUpi asks for the UPI ID a refund should go to when it cannot go back to where it came from.
  Future<void> _refundUpi(BuildContext context) async {
    final TextEditingController vpa = TextEditingController();
    final String? got = await showHlSheet<String>(context, builder: (BuildContext c) {
      final HlThemeData t = c.hl;
      return Padding(
        padding: EdgeInsets.fromLTRB(20, 20, 20, 20 + MediaQuery.viewInsetsOf(c).bottom),
        child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          Text(tr('Where should the refund go?'), style: t.type.title),
          const SizedBox(height: 6),
          Text(tr('Enter your UPI ID. We keep it sealed and show only a hint.'), style: t.type.body),
          const SizedBox(height: 12),
          TextField(controller: vpa, autofocus: true, decoration: InputDecoration(hintText: tr('name@bank'), border: const OutlineInputBorder())),
          const SizedBox(height: 12),
          PrimaryPill(label: tr('Save'), onPressed: () => Navigator.of(c).pop(vpa.text.trim())),
        ]),
      );
    });
    vpa.dispose();
    if (got == null || got.isEmpty || !context.mounted) {
      return;
    }
    try {
      final Map<String, dynamic> out = await ref.read(apiProvider).put('$_path/refund-upi', body: <String, dynamic>{'vpa': got});
      if (context.mounted) {
        showHlToast(context, tr('Refund will go to {upi}.', {'upi': asString(out['refund_to'])}));
      }
    } catch (e) {
      if (context.mounted) {
        showHlToast(context, errorText(e), error: true);
      }
    }
  }

  Future<void> _cancel(BuildContext context) async {
    final HlApi api = ref.read(apiProvider);
    Map<String, dynamic> terms;
    try {
      terms = asMap((await api.get('$_path/cancel'))['terms']);
    } on ApiError catch (e) {
      if (context.mounted) {
        showHlToast(context, e.message, error: true);
      }
      return;
    }
    if (!context.mounted) {
      return;
    }
    final String? reason = await showHlSheet<String>(context, builder: (BuildContext c) => _CancelSheet(terms: terms));
    if (reason == null) {
      return;
    }
    try {
      await api.post('$_path/cancel', body: <String, dynamic>{'reason': reason});
      if (context.mounted) {
        showHlToast(context, tr('Order cancelled.'));
      }
      _reload();
    } on ApiError catch (e) {
      if (context.mounted) {
        showHlToast(context, e.message, error: true);
      }
    }
  }

  /// _review asks for stars and a few words.
  Future<void> _review(BuildContext context) async {
    final (int, String)? r = await showHlSheet<(int, String)>(context, builder: (BuildContext c) => const _ReviewSheet());
    if (r == null) {
      return;
    }
    try {
      await ref.read(apiProvider).post('$_path/reviews', body: <String, dynamic>{'target': 'store', 'rating': r.$1, 'body': r.$2});
      if (context.mounted) {
        showHlToast(context, tr('Thanks for rating.'));
      }
      _reload();
    } on ApiError catch (e) {
      if (context.mounted) {
        showHlToast(context, e.message, error: true);
      }
    }
  }

  /// _return asks which item and why, then requests the return (the store or support decides).
  Future<void> _return(BuildContext context, List<Map<String, dynamic>> lines) async {
    final Map<String, dynamic>? req = await showHlSheet<Map<String, dynamic>>(context, builder: (BuildContext c) => _ReturnSheet(lines: lines));
    if (req == null) {
      return;
    }
    try {
      await ref.read(apiProvider).post('$_path/returns', idempotencyKey: newId(), body: req);
      if (context.mounted) {
        showHlToast(context, tr('Return requested. We will tell you the pickup time.'));
      }
      _reload();
    } on ApiError catch (e) {
      if (context.mounted) {
        showHlToast(context, e.message, error: true);
      }
    }
  }

  /// _invoices lists the order's tax invoices (issued by the seller).
  Future<void> _invoices(BuildContext context) async {
    List<Map<String, dynamic>> list;
    try {
      list = await ref.read(apiProvider).getList('$_path/invoices', 'invoices');
    } on ApiError catch (e) {
      if (context.mounted) {
        showHlToast(context, e.message, error: true);
      }
      return;
    }
    if (!context.mounted) {
      return;
    }
    await showHlSheet<void>(context, builder: (BuildContext c) {
      final HlThemeData t = c.hl;
      return ListView(shrinkWrap: true, padding: EdgeInsets.all(t.space.xl), children: <Widget>[
        Text(tr('Invoices'), style: t.type.title),
        SizedBox(height: t.space.md),
        if (list.isEmpty) Text(tr('The invoice appears here once the order is delivered.'), style: t.type.body),
        if (list.isNotEmpty) Text(tr('Tap an invoice to save it as a PDF in your files.'), style: t.type.caption),
        for (final Map<String, dynamic> i in list)
          ListTile(
            contentPadding: EdgeInsets.zero,
            leading: Icon(FluentIcons.document_24_regular, color: t.colors.ink2),
            title: Text(asString(i['number']), style: t.type.label),
            subtitle: Text(tr('{kind} · {when} · GST {amount}', {'kind': invoiceKindWords(asString(i['kind'])), 'when': whenText(i['issued_at']), 'amount': formatRupees(asInt(i['tax_paise']))}), style: t.type.caption),
            trailing: Row(mainAxisSize: MainAxisSize.min, children: <Widget>[
              Text(formatRupees(asInt(i['total_paise'])), style: t.type.label),
              SizedBox(width: t.space.sm),
              Icon(FluentIcons.arrow_download_24_regular, color: t.colors.link, semanticLabel: tr('Save as PDF')),
            ]),
            onTap: () => downloadToFiles(c, ref,
                path: '/v1/invoices/${Uri.encodeComponent(asString(i['id']))}/pdf', name: 'invoice-${safeFileName(asString(i['number']))}.pdf', mimeType: 'application/pdf'),
          ),
      ]);
    });
  }
}

/// _CancelSheet shows the server's terms and asks for a reason. Returns the reason, or null.
class _CancelSheet extends StatefulWidget {
  /// Creates the sheet.
  const _CancelSheet({required this.terms});

  /// terms are the server's cancel preview.
  final Map<String, dynamic> terms;

  @override
  State<_CancelSheet> createState() => _CancelSheetState();
}

/// _CancelSheetState holds the chosen reason.
class _CancelSheetState extends State<_CancelSheet> {
  /// _reason is the chosen reason.
  String _reason = cancelReasons.first;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final Map<String, dynamic> terms = widget.terms;
    final bool allowed = terms['allowed'] != false;
    final int charge = asInt(terms['charge_paise']);
    return ListView(shrinkWrap: true, padding: EdgeInsets.all(t.space.xl), children: <Widget>[
      Text(tr('Cancel this order?'), style: t.type.title),
      SizedBox(height: t.space.sm),
      if (asString(terms['message']).isNotEmpty) Text(asString(terms['message']), style: t.type.body),
      SizedBox(height: t.space.sm),
      Text(charge == 0 ? tr('No charge to cancel now.') : tr('Cancelling now costs {amount}.', {'amount': formatRupees(charge)}), style: t.type.label),
      if (asInt(terms['refund_paise']) > 0) Text(tr('{amount} comes back to you.', {'amount': formatRupees(asInt(terms['refund_paise']))}), style: t.type.caption),
      if (asInt(terms['dues_paise']) > 0) Text(tr('{amount} is added to your next bill.', {'amount': formatRupees(asInt(terms['dues_paise']))}), style: t.type.caption),
      if (allowed) ...<Widget>[
        SizedBox(height: t.space.lg),
        Wrap(spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
          for (final String r in cancelReasons) HlChip(label: tr(r), selected: _reason == r, onTap: () => setState(() => _reason = r)),
        ]),
        SizedBox(height: t.space.xl),
        PrimaryPill(label: tr('Cancel order'), icon: FluentIcons.dismiss_24_regular, onPressed: () => Navigator.of(context).pop(_reason)),
      ],
      SizedBox(height: t.space.sm),
      SecondaryButton(label: tr('Keep my order'), onPressed: () => Navigator.of(context).pop()),
    ]);
  }
}

/// _ReviewSheet asks for 1–5 stars and optional words. Returns (stars, words), or null.
class _ReviewSheet extends StatefulWidget {
  /// Creates the sheet.
  const _ReviewSheet();

  @override
  State<_ReviewSheet> createState() => _ReviewSheetState();
}

/// _ReviewSheetState holds the stars.
class _ReviewSheetState extends State<_ReviewSheet> {
  /// _stars is the rating (0 until chosen).
  int _stars = 0;

  /// _words is the optional review.
  final TextEditingController _words = TextEditingController();

  @override
  void dispose() {
    _words.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return ListView(shrinkWrap: true, padding: EdgeInsets.all(t.space.xl), children: <Widget>[
      Text(tr('How was the store?'), style: t.type.title),
      SizedBox(height: t.space.md),
      Row(mainAxisAlignment: MainAxisAlignment.center, children: <Widget>[
        for (int i = 1; i <= 5; i++)
          IconButton(
            iconSize: 40,
            tooltip: '$i star${i == 1 ? '' : 's'}',
            onPressed: () => setState(() => _stars = i),
            icon: Icon(i <= _stars ? FluentIcons.star_24_filled : FluentIcons.star_24_regular, color: t.colors.accent),
          ),
      ]),
      Container(
        padding: EdgeInsets.symmetric(horizontal: t.space.lg),
        decoration: BoxDecoration(color: t.colors.surface, borderRadius: BorderRadius.circular(t.radius.md), border: Border.all(color: t.colors.hairline)),
        child: TextField(controller: _words, maxLength: 500, maxLines: 3, style: t.type.body, decoration: InputDecoration(border: InputBorder.none, hintText: tr('Anything to add? (optional)'))),
      ),
      SizedBox(height: t.space.lg),
      PrimaryPill(
        label: tr('Send rating'),
        disabledReason: _stars == 0 ? tr('Choose the stars') : null,
        onPressed: _stars == 0 ? null : () => Navigator.of(context).pop((_stars, _words.text.trim())),
      ),
    ]);
  }
}

/// _ReturnSheet picks the item, quantity and reason. Returns the request body, or null.
class _ReturnSheet extends StatefulWidget {
  /// Creates the sheet.
  const _ReturnSheet({required this.lines});

  /// lines are the order's lines.
  final List<Map<String, dynamic>> lines;

  @override
  State<_ReturnSheet> createState() => _ReturnSheetState();
}

/// _ReturnSheetState holds the choices.
class _ReturnSheetState extends State<_ReturnSheet> {
  /// _line is the chosen line number.
  int? _line;

  /// _reason is the chosen reason key.
  String? _reason;

  /// _note is the optional detail.
  final TextEditingController _note = TextEditingController();

  @override
  void dispose() {
    _note.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final Map<String, dynamic>? line = widget.lines.where((Map<String, dynamic> l) => asInt(l['line_no']) == _line).firstOrNull;
    return ListView(shrinkWrap: true, padding: EdgeInsets.all(t.space.xl), children: <Widget>[
      Text(tr('Return an item'), style: t.type.title),
      Text(tr('The store checks the request against its return rule.'), style: t.type.caption),
      SizedBox(height: t.space.md),
      for (final Map<String, dynamic> l in widget.lines)
        ListTile(
          contentPadding: EdgeInsets.zero,
          leading: Icon(_line == asInt(l['line_no']) ? FluentIcons.radio_button_24_filled : FluentIcons.radio_button_24_regular,
              color: _line == asInt(l['line_no']) ? t.colors.accent : t.colors.muted),
          onTap: () => setState(() => _line = asInt(l['line_no'])),
          title: Text(asString(l['name']), style: t.type.label),
          subtitle: Text(tr('Qty {l}', {'l': asInt(l['qty'])}), style: t.type.caption),
        ),
      SizedBox(height: t.space.md),
      Wrap(spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
        for (final MapEntry<String, String> r in returnReasons.entries) HlChip(label: r.value, selected: _reason == r.key, onTap: () => setState(() => _reason = r.key)),
      ]),
      SizedBox(height: t.space.md),
      Container(
        padding: EdgeInsets.symmetric(horizontal: t.space.lg),
        decoration: BoxDecoration(color: t.colors.surface, borderRadius: BorderRadius.circular(t.radius.md), border: Border.all(color: t.colors.hairline)),
        child: TextField(controller: _note, maxLength: 300, style: t.type.body, decoration: InputDecoration(border: InputBorder.none, hintText: tr('What happened? (optional)'))),
      ),
      SizedBox(height: t.space.lg),
      PrimaryPill(
        label: tr('Request return'),
        disabledReason: line == null ? tr('Choose the item') : (_reason == null ? tr('Choose a reason') : null),
        onPressed: line == null || _reason == null
            ? null
            : () => Navigator.of(context).pop(<String, dynamic>{
                  'reason': _reason,
                  'note': _note.text.trim(),
                  'lines': <Map<String, dynamic>>[
                    <String, dynamic>{'line_no': asInt(line['line_no']), 'qty': asInt(line['qty'])},
                  ],
                }),
      ),
    ]);
  }
}

/// _ExchangeSheet picks the item and the new size, checks the same store has it, and asks for the
/// exchange. The returned item pays for the new size; any difference is paid at the door (cash or
/// UPI). Returns the server's answer, or null.
class _ExchangeSheet extends ConsumerStatefulWidget {
  /// Creates the sheet.
  const _ExchangeSheet({required this.orderId, required this.storeId, required this.lines, required this.place});

  /// orderId is the delivered order.
  final String orderId;

  /// storeId is the store that sold it (the new size must come from it).
  final String storeId;

  /// lines are the order's lines.
  final List<Map<String, dynamic>> lines;

  /// place is where the new size comes (a saved address).
  final Place place;

  @override
  ConsumerState<_ExchangeSheet> createState() => _ExchangeSheetState();
}

/// _ExchangeSheetState holds the choices.
class _ExchangeSheetState extends ConsumerState<_ExchangeSheet> {
  /// _line is the chosen line.
  Map<String, dynamic>? _line;

  /// _sizes are the other sizes of the chosen item (null while loading).
  List<Map<String, dynamic>>? _sizes;

  /// _size is the chosen size's product id.
  String? _size;

  /// _offer is the store's offer for the chosen size (null: not in stock there, or still checking).
  Map<String, dynamic>? _offer;

  /// _checking is true while the store's stock is looked up.
  bool _checking = false;

  /// _payBy is how a difference is paid at the door ("cash" or "upi_at_door"), when needed.
  String? _payBy;

  /// _needsPay is true once the server said the new size costs more.
  bool _needsPay = false;

  /// _sending is true while the exchange is sent.
  bool _sending = false;

  /// _clientOrderId keeps one exchange one order, even if sent twice.
  final String _clientOrderId = newId();

  /// _query is the place for product lookups.
  Map<String, Object?> get _query => <String, Object?>{'lat': widget.place.lat, 'lng': widget.place.lng};

  /// _chooseLine loads the other sizes of the chosen item.
  Future<void> _chooseLine(Map<String, dynamic> l) async {
    setState(() {
      _line = l;
      _sizes = null;
      _size = null;
      _offer = null;
    });
    try {
      final Map<String, dynamic> out = await ref.read(apiProvider).get('/v1/products/${Uri.encodeComponent(asString(l['product_id']))}', query: _query);
      if (mounted && identical(_line, l)) {
        setState(() => _sizes = asMapList(out['variants']).where((Map<String, dynamic> v) => asString(v['product_id']) != asString(l['product_id'])).toList());
      }
    } on ApiError catch (e) {
      if (mounted) {
        setState(() => _sizes = <Map<String, dynamic>>[]);
        showHlToast(context, e.message, error: true);
      }
    }
  }

  /// _chooseSize checks that the same store has the chosen size in stock.
  Future<void> _chooseSize(String productId) async {
    setState(() {
      _size = productId;
      _offer = null;
      _checking = true;
    });
    try {
      final Map<String, dynamic> out = await ref.read(apiProvider).get('/v1/products/${Uri.encodeComponent(productId)}', query: _query);
      final Map<String, dynamic>? offer = asMapList(out['offers'])
          .where((Map<String, dynamic> o) => asString(o['store_id']) == widget.storeId && asBool(o['in_stock']))
          .firstOrNull;
      if (mounted && _size == productId) {
        setState(() => _offer = offer);
      }
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
    } finally {
      if (mounted) {
        setState(() => _checking = false);
      }
    }
  }

  /// _send asks for the exchange. The server decides whether anything is left to pay.
  Future<void> _send() async {
    final Map<String, dynamic>? line = _line;
    final Map<String, dynamic>? offer = _offer;
    if (line == null || offer == null) {
      return;
    }
    setState(() => _sending = true);
    try {
      final Map<String, dynamic> out = await ref.read(apiProvider).post('/v1/orders/${Uri.encodeComponent(widget.orderId)}/exchange',
          idempotencyKey: newId(),
          body: <String, dynamic>{
            'line_no': asInt(line['line_no']),
            'qty': 1,
            'new_offer_id': asString(offer['offer_id']),
            'address_id': widget.place.addressId,
            'payment_method': _needsPay ? _payBy : 'exchange',
            'client_order_id': _clientOrderId,
          });
      if (mounted) {
        Navigator.of(context).pop(out);
      }
    } on ApiError catch (e) {
      if (!mounted) {
        return;
      }
      if (e.code == 'pay_balance_at_door') {
        // The new size costs more: the customer chooses how to pay the difference at the door.
        setState(() => _needsPay = true);
      } else if (e.code == 'exchange_covers_all') {
        setState(() => _needsPay = false);
      }
      showHlToast(context, e.message, error: e.code != 'pay_balance_at_door' && e.code != 'exchange_covers_all');
    } finally {
      if (mounted) {
        setState(() => _sending = false);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final List<Map<String, dynamic>> lines = widget.lines.where((Map<String, dynamic> l) => asBool(l['exchangeable'])).toList();
    final List<Map<String, dynamic>>? sizes = _sizes;
    String? waiting;
    if (_line == null) {
      waiting = tr('Choose the item');
    } else if (_size == null) {
      waiting = tr('Choose the new size');
    } else if (_offer == null) {
      waiting = _checking ? tr('Checking the store…') : tr('Not in stock at this store');
    } else if (_needsPay && _payBy == null) {
      waiting = tr('Choose how to pay the difference');
    }
    return ListView(shrinkWrap: true, padding: EdgeInsets.all(t.space.xl), children: <Widget>[
      const Center(child: HlLottie(catalogueKey: 'cust.after.exchange_swap', size: 72)),
      Text(tr('Exchange for another size'), style: t.type.title),
      Text(tr('The new size comes from the same store. The rider takes the old one back with a code.'), style: t.type.caption),
      SizedBox(height: t.space.md),
      for (final Map<String, dynamic> l in lines)
        ListTile(
          contentPadding: EdgeInsets.zero,
          leading: Icon(identical(_line, l) ? FluentIcons.radio_button_24_filled : FluentIcons.radio_button_24_regular,
              color: identical(_line, l) ? t.colors.accent : t.colors.muted),
          onTap: () => _chooseLine(l),
          title: Text(asString(l['name']), style: t.type.label),
          subtitle: Text('${asString(l['unit'])} · ${formatRupees(asInt(l['unit_paise']))}', style: t.type.caption),
        ),
      if (_line != null) ...<Widget>[
        SizedBox(height: t.space.md),
        Text(tr('New size'), style: t.type.label),
        SizedBox(height: t.space.sm),
        if (sizes == null)
          const ListSkeleton(rows: 1)
        else if (sizes.isEmpty)
          Text(tr('No other size of this item is listed.'), style: t.type.caption)
        else
          Wrap(spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
            for (final Map<String, dynamic> v in sizes)
              HlChip(
                label: asMap(v['variant']).values.map((Object? x) => asString(x)).where((String x) => x.isNotEmpty).join(' · '),
                selected: _size == asString(v['product_id']),
                onTap: () => _chooseSize(asString(v['product_id'])),
              ),
          ]),
      ],
      if (_offer != null) ...<Widget>[
        SizedBox(height: t.space.md),
        Text('${formatRupees(asInt(_offer!['price_paise']))} at ${asString(_offer!['store_name'])}', style: t.type.label),
        SellerLine(seller: asString(_offer!['seller_name'])),
      ],
      if (_needsPay) ...<Widget>[
        SizedBox(height: t.space.md),
        Text(tr('The new size costs more. Pay the difference at the door:'), style: t.type.label),
        SizedBox(height: t.space.sm),
        Wrap(spacing: t.space.sm, children: <Widget>[
          for (final String m in <String>['cash', 'upi_at_door'])
            HlChip(label: paymentWords(m), icon: paymentIcon(m), selected: _payBy == m, onTap: () => setState(() => _payBy = m)),
        ]),
      ],
      SizedBox(height: t.space.lg),
      PrimaryPill(
        label: _sending ? tr('Booking…') : tr('Book the exchange'),
        disabledReason: waiting,
        onPressed: waiting != null || _sending ? null : _send,
      ),
    ]);
  }
}
