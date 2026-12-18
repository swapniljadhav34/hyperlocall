// Checkout and payment (MILESTONE2_DESIGN 4.6–4.7). The server prices everything: the app sends
// ids, quantities and choices, shows the server's bill, and places the order with an
// Idempotency-Key and its own client order id, sending the total it showed so the server refuses a
// changed price. Nothing is pre-ticked that costs money (tip starts at none, coins are opt-in).
// A payment counts only when the server says so (store confirmation, UTR check or webhook).

import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import '../state.dart';
import '../ui/delivery_time.dart';
import '../ui/common.dart';
import 'health.dart';

/// tipChoicesPaise are the optional tip amounts (the tip goes to the rider in full).
const List<int> tipChoicesPaise = <int>[0, 1000, 2000, 3000];

/// appPaymentMethods are the methods this build can complete. Razorpay (card, UPI, net banking) is
/// offered only when the server lists it — that is, only when the admin has switched on platform
/// collection — and is paid on Razorpay's hosted page in the browser (no card SDK in the app).
const Set<String> appPaymentMethods = <String>{'upi_store', 'upi_at_door', 'upi_platform', 'cash', 'razorpay'};

/// prepaidMethods are paid before the store starts (the payment page opens after placing).
const Set<String> prepaidMethods = <String>{'upi_store', 'upi_platform', 'razorpay'};

/// CheckoutScreen prices one store's basket and places the order.
class CheckoutScreen extends ConsumerStatefulWidget {
  /// Creates checkout for [storeId].
  const CheckoutScreen({super.key, required this.storeId});

  /// storeId is the store being checked out.
  final String storeId;

  @override
  ConsumerState<CheckoutScreen> createState() => _CheckoutScreenState();
}

/// _CheckoutScreenState holds the choices and the latest quote.
class _CheckoutScreenState extends ConsumerState<CheckoutScreen> {
  /// _clientOrderId is this checkout's own order id: sending it twice never makes two orders.
  final String _clientOrderId = newId();

  /// _attemptKey is the Idempotency-Key for the current quote (a new quote gets a new key).
  String _attemptKey = newId();

  /// _tier is the chosen delivery tier (null lets the server choose its default).
  String? _tier;

  /// _method is the chosen payment method.
  String? _method;

  /// _rxId is the prescription chosen for medicines that need one.
  String? _rxId;

  /// _coupon is the applied coupon code.
  String _coupon = '';

  /// _couponField is the coupon being typed.
  final TextEditingController _couponField = TextEditingController();

  /// _note is the delivery instruction.
  final TextEditingController _note = TextEditingController();

  /// _useCoins applies HL Coins to fees (opt-in).
  bool _useCoins = false;

  /// _tipPaise is the optional tip.
  int _tipPaise = 0;

  /// _quote is the server's latest answer.
  Map<String, dynamic>? _quote;

  /// _error is the last quote problem.
  String? _error;

  /// _loading is true while a quote is on its way.
  bool _loading = false;

  /// _confirming shows the undo bar before the order is sent.
  bool _confirming = false;

  /// _placing is true while the order is being sent.
  bool _placing = false;

  /// _seq drops quotes that arrive after a newer one was asked for.
  int _seq = 0;

  @override
  void initState() {
    super.initState();
    // A coupon picked in the Offers tab is tried on this bill (the server still decides if it fits).
    // It is read now and forgotten after this frame: changing a provider while the tree builds
    // (the cart watches it) is not allowed.
    _coupon = ref.read(pendingCouponProvider);
    if (_coupon.isNotEmpty) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) {
          ref.read(pendingCouponProvider.notifier).take();
        }
      });
    }
    Future<void>.microtask(_requote);
  }

  @override
  void dispose() {
    _couponField.dispose();
    _note.dispose();
    super.dispose();
  }

  /// _lines are this store's basket lines.
  List<BasketLine> get _lines => ref.read(basketProvider).where((BasketLine l) => l.storeId == widget.storeId).toList();

  /// _body is the request the server prices (ids, quantities and choices only).
  Map<String, dynamic> _body() {
    final Place? place = ref.read(placeProvider);
    final List<Map<String, dynamic>> tiers = asMapList(_quote?['tiers']);
    final Map<String, dynamic> tier = tiers.firstWhere((Map<String, dynamic> x) => asString(x['tier']) == _tier, orElse: () => <String, dynamic>{});
    return <String, dynamic>{
      'store_id': widget.storeId,
      'address_id': place?.addressId,
      'items': <Map<String, dynamic>>[
        for (final BasketLine l in _lines)
          <String, dynamic>{'offer_id': l.offerId, 'qty': l.qty, 'substitution_pref': l.substitution, 'print_job_id': ?l.printJobId},
      ],
      'tier': ?_tier,
      if (_tier == 'scheduled' && tier.isNotEmpty) 'scheduled_start': tier['window_start'],
      if (_tier == 'scheduled' && tier.isNotEmpty) 'scheduled_end': tier['window_end'],
      'payment_method': ?_method,
      if (_coupon.isNotEmpty) 'coupon_code': _coupon,
      'tip_paise': _tipPaise,
      'use_coins': _useCoins,
    };
  }

  /// _requote asks the server for the bill with the current choices.
  Future<void> _requote() async {
    if (_lines.isEmpty || ref.read(placeProvider)?.addressId == null) {
      setState(() {});
      return;
    }
    final int seq = ++_seq;
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final Map<String, dynamic> out = await ref.read(apiProvider).post('/v1/cart/quote', body: _body());
      if (seq != _seq || !mounted) {
        return;
      }
      setState(() {
        _quote = out;
        _attemptKey = newId();
        final List<String> methods = _methods(out);
        if (_method != null && !methods.contains(_method)) {
          _method = null;
        }
      });
    } on ApiError catch (e) {
      if (seq != _seq || !mounted) {
        return;
      }
      setState(() {
        _error = e.message;
        // A refused coupon is removed so the rest of the bill still shows.
        if (e.code.contains('coupon') && _coupon.isNotEmpty) {
          _coupon = '';
          Future<void>.microtask(_requote);
        }
      });
    } finally {
      if (seq == _seq && mounted) {
        setState(() => _loading = false);
      }
    }
  }

  /// _methods are the server's methods that this build can complete.
  List<String> _methods(Map<String, dynamic>? q) =>
      (q?['payment_methods'] as List<dynamic>? ?? <dynamic>[]).map((Object? e) => asString(e)).where(appPaymentMethods.contains).toList();

  /// _choose changes one choice and asks for a new bill.
  void _choose(VoidCallback change) {
    setState(change);
    _requote();
  }

  /// _place sends the order once the undo window ends.
  Future<void> _place() async {
    final Map<String, dynamic>? q = _quote;
    if (q == null) {
      return;
    }
    setState(() {
      _confirming = false;
      _placing = true;
    });
    try {
      final Map<String, dynamic> out = await ref.read(apiProvider).post('/v1/orders',
          idempotencyKey: _attemptKey,
          body: <String, dynamic>{
            ..._body(),
            'client_order_id': _clientOrderId,
            'expected_total_paise': asInt(asMap(q['bill'])['total_paise']),
            if (_note.text.trim().isNotEmpty) 'instructions': _note.text.trim(),
            'prescription_id': ?_rxId,
          });
      final String id = asString(out['order_id']);
      ref.read(basketProvider.notifier).clearStore(widget.storeId);
      ref.invalidate(myOrdersProvider);
      if (!mounted) {
        return;
      }
      context.go(asString(out['status']) == 'payment_pending' ? '/pay/$id' : '/order/$id?placed=1');
    } on ApiError catch (e) {
      if (!mounted) {
        return;
      }
      setState(() => _placing = false);
      showHlToast(context, e.message, error: true);
      if (e.code == 'price_changed') {
        await _requote();
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final Place? place = ref.watch(placeProvider);
    ref.watch(basketProvider);
    final List<BasketLine> lines = _lines;
    if (lines.isEmpty) {
      return PageFrame(
        title: tr('Checkout'),
        routeName: 'checkout',
        body: Center(child: StateMessage(lottieKey: 'cust.basket.empty', title: tr('Nothing to check out.'), action: tr('Go home'), onAction: () => context.go('/home'))),
      );
    }
    if (place?.addressId == null) {
      return PageFrame(
        title: tr('Checkout'),
        routeName: 'checkout',
        body: Center(
          child: StateMessage(
            lottieKey: 'cust.loc.pin_drop',
            title: tr('Where should this go?'),
            body: tr('Choose or save a delivery address first.'),
            action: tr('Choose address'),
            onAction: () async {
              await context.push('/location');
              _requote();
            },
          ),
        ),
      );
    }
    final Map<String, dynamic>? q = _quote;
    final Bill? bill = q == null ? null : Bill.fromJson(asMap(q['bill']));
    final List<String> methods = _methods(q);
    return PageFrame(
      title: tr('Checkout'),
      routeName: 'checkout',
      bottom: _bottom(t, bill),
      body: ListView(padding: EdgeInsets.fromLTRB(t.space.lg, 0, t.space.lg, t.space.xxl), children: <Widget>[
        if (_loading) const ProgressStreak(),
        Text(asString(q?['store_name'], lines.first.storeName), style: t.type.title),
        SellerLine(seller: asString(q?['seller_name'], lines.first.sellerName)),
        SizedBox(height: t.space.lg),
        HlCard(
          onTap: () async {
            await context.push('/location');
            _requote();
          },
          semanticLabel: tr('Delivering to {label}. Change', {'label': placeLabel(place!.label)}),
          child: Row(children: <Widget>[
            Icon(FluentIcons.location_24_filled, color: t.colors.accent),
            SizedBox(width: t.space.md),
            Expanded(
              child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                Text(tr('Deliver to {label}', {'label': placeLabel(place.label)}), style: t.type.label),
                Text(place.detail, maxLines: 1, overflow: TextOverflow.ellipsis, style: t.type.caption),
              ]),
            ),
            Text(tr('Change'), style: t.type.label.copyWith(color: t.colors.link)),
          ]),
        ),
        if (_error != null && q == null) ...<Widget>[
          SizedBox(height: t.space.xl),
          ErrorMessage(error: ApiError(status: 422, code: 'quote', message: _error!), onRetry: _requote),
        ],
        if (q == null && _error == null) ...<Widget>[SizedBox(height: t.space.lg), const ListSkeleton(rows: 4)],
        if (q != null) ...<Widget>[
          if (_error != null)
            Padding(padding: EdgeInsets.only(top: t.space.md), child: Text(_error!, style: t.type.caption.copyWith(color: t.colors.danger))),
          if (asBool(q['prescription_needed'])) ...<Widget>[
            _section(t, tr('Prescription')),
            PrescriptionStep(chosenId: _rxId, onChosen: (String id) => setState(() => _rxId = id)),
          ],
          _section(t, tr('When')),
          DeliveryTimePicker(tiers: asMapList(q['tiers']), chosen: _tier, onChosen: (String k) => _choose(() => _tier = k)),
          if (_tierNote(q).isNotEmpty) Padding(padding: EdgeInsets.only(top: t.space.xs), child: Text(_tierNote(q), style: t.type.caption)),
          _section(t, tr('How to pay')),
          Wrap(spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
            for (final String m in methods)
              HlChip(label: paymentWords(m), icon: paymentIcon(m), selected: _method == m, onTap: () => _choose(() => _method = m)),
          ]),
          if (_method == 'razorpay')
            Padding(
              padding: EdgeInsets.only(top: t.space.xs),
              child: Text(tr('You pay on the secure Razorpay page. The order starts once Razorpay confirms the payment to us.'), style: t.type.caption),
            ),
          _section(t, tr('Offers')),
          if (_coupon.isNotEmpty)
            CouponTicket(code: _coupon, line: tr('Applied to this bill. Tap to remove.'), applied: true, onTap: () => _choose(() => _coupon = ''))
          else
            Row(children: <Widget>[
              Expanded(
                child: Container(
                  padding: EdgeInsets.symmetric(horizontal: t.space.lg),
                  decoration: BoxDecoration(color: t.colors.surface, borderRadius: BorderRadius.circular(t.radius.md), border: Border.all(color: t.colors.hairline)),
                  child: TextField(
                    controller: _couponField,
                    textCapitalization: TextCapitalization.characters,
                    inputFormatters: <TextInputFormatter>[FilteringTextInputFormatter.allow(RegExp('[A-Za-z0-9]')), LengthLimitingTextInputFormatter(20)],
                    style: t.type.label,
                    decoration: InputDecoration(border: InputBorder.none, hintText: tr('Coupon code')),
                  ),
                ),
              ),
              SizedBox(width: t.space.sm),
              SecondaryButton(
                label: tr('Apply'),
                compact: true,
                onPressed: () {
                  final String code = _couponField.text.trim().toUpperCase();
                  if (code.isNotEmpty) {
                    _choose(() => _coupon = code);
                  }
                },
              ),
            ]),
          if (asInt(q['coins_available_paise']) > 0)
            SwitchListTile.adaptive(
              contentPadding: EdgeInsets.zero,
              value: _useCoins,
              onChanged: (bool v) => _choose(() => _useCoins = v),
              title: Text(tr('Use HL Coins'), style: t.type.label),
              subtitle: Text(tr('Up to {amount} off HyperLocall fees', {'amount': formatRupees(asInt(q['coins_available_paise']))}), style: t.type.caption),
            ),
          _section(t, tr('Tip your rider (optional)')),
          Wrap(spacing: t.space.sm, children: <Widget>[
            for (final int tip in tipChoicesPaise)
              HlChip(label: tip == 0 ? tr('No tip') : formatRupees(tip), selected: _tipPaise == tip, onTap: () => _choose(() => _tipPaise = tip)),
          ]),
          _section(t, tr('Note for the rider (optional)')),
          Container(
            padding: EdgeInsets.symmetric(horizontal: t.space.lg),
            decoration: BoxDecoration(color: t.colors.surface, borderRadius: BorderRadius.circular(t.radius.md), border: Border.all(color: t.colors.hairline)),
            child: TextField(
              controller: _note,
              maxLength: 200,
              style: t.type.body,
              decoration: InputDecoration(border: InputBorder.none, hintText: tr('Gate code, landmark…'), counterText: ''),
            ),
          ),
          if (bill != null) ...<Widget>[
            SizedBox(height: t.space.xl),
            if (bill.savingsPaise > 0) ...<Widget>[SavingsBanner(savingsPaise: bill.savingsPaise), SizedBox(height: t.space.md)],
            BillCard(bill: bill),
          ],
          for (final Object? p in (q['policy'] as List<dynamic>? ?? <dynamic>[]))
            Padding(
              padding: EdgeInsets.only(top: t.space.sm),
              child: Row(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                Icon(FluentIcons.info_24_regular, size: 16, color: t.colors.muted),
                SizedBox(width: t.space.sm),
                Expanded(child: Text(asString(p), style: t.type.caption)),
              ]),
            ),
        ],
      ]),
    );
  }

  /// _section is a small heading between parts.
  Widget _section(HlThemeData t, String title) =>
      Padding(padding: EdgeInsets.only(top: t.space.xl, bottom: t.space.sm), child: Text(title, style: t.type.heading));

  /// _tierCard is one delivery choice with the server's live estimate and fee.
  /// _tierNote is the chosen option's full promise under the tiles (the label, and a live estimate's
  /// caveat), so the tiles can stay short.
  String _tierNote(Map<String, dynamic> q) {
    final List<Map<String, dynamic>> tiers = asMapList(q['tiers']);
    if (tiers.isEmpty) {
      return '';
    }
    final Map<String, dynamic> tier = tiers.firstWhere((Map<String, dynamic> x) => asString(x['tier']) == _tier, orElse: () => tiers.first);
    final int? eta = tier['eta_minutes'] is num ? asInt(tier['eta_minutes']) : null;
    final DateTime? start = parseTime(tier['window_start']);
    final DateTime? end = parseTime(tier['window_end']);
    final String when = eta != null ? tr('About {eta} min (live estimate)', {'eta': eta}) : (start != null && end != null ? '${formatDate(start)}, ${formatTime(start)}–${formatTime(end)}' : '');
    return <String>[asString(tier['label']), when].where((String x) => x.isNotEmpty).join(' · ');
  }

  /// _bottom is the place-order bar: the button, then the undo window.
  Widget _bottom(HlThemeData t, Bill? bill) {
    if (_confirming) {
      return UndoBar(seconds: 4, label: tr('Placing your order…'), onDone: _place, onCancel: () => setState(() => _confirming = false));
    }
    final bool rxMissing = asBool(_quote?['prescription_needed']) && _rxId == null;
    final String? reason = bill == null
        ? tr('Working out your bill…')
        : (rxMissing
            ? tr('Choose or upload the prescription')
            : (_method == null ? tr('Choose how to pay') : (_loading ? tr('Updating your bill…') : null)));
    return PrimaryPill(
      label: bill == null ? tr('Place order') : tr('Place order · {amount}', {'amount': formatRupees(bill.totalPaise)}),
      phase: _placing ? ButtonPhase.loading : ButtonPhase.idle,
      disabledReason: reason,
      onPressed: reason != null || _placing ? null : () => setState(() => _confirming = true),
    );
  }
}

/// PaymentScreen collects payment for an order that needs it before the store starts: UPI to the
/// store or the platform (open a UPI app, then the store confirms or the UTR is checked).
class PaymentScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const PaymentScreen({super.key, required this.orderId});

  /// orderId is the order to pay.
  final String orderId;

  @override
  ConsumerState<PaymentScreen> createState() => _PaymentScreenState();
}

/// _PaymentScreenState starts the payment and watches for the server's confirmation (also when the
/// app comes back from the browser or a UPI app).
class _PaymentScreenState extends ConsumerState<PaymentScreen> with WidgetsBindingObserver {
  /// _intent is the server's payment details.
  Map<String, dynamic>? _intent;

  /// _status is the order's payment status.
  String _status = '';

  /// _method is the order's payment method.
  String _method = '';

  /// _atDoor is the delivery fee the rider collects at the door (direct UPI pays only the store).
  int _atDoor = 0;

  /// _error is a problem starting the payment.
  Object? _error;

  /// _utr is the UPI reference the customer may type.
  final TextEditingController _utr = TextEditingController();

  /// _sending is true while the UTR is sent.
  bool _sending = false;

  /// _live listens to the order's channel.
  StreamSubscription<LiveEvent>? _live;

  /// _poll checks the order now and then in case the socket is down.
  Timer? _poll;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    _start();
    _live = ref.read(servicesProvider).stream.watch('order:${widget.orderId}').listen((_) => _check());
    _poll = Timer.periodic(const Duration(seconds: 8), (_) => _check());
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.resumed && _status != 'paid') {
      _check(); // back from Razorpay's page or a UPI app: ask the server at once
    }
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    _live?.cancel();
    _poll?.cancel();
    _utr.dispose();
    super.dispose();
  }

  /// _start reads the order and, when it needs paying, asks for the payment details.
  Future<void> _start() async {
    setState(() => _error = null);
    try {
      await _check();
      if (_status == 'paid' || !prepaidMethods.contains(_method)) {
        return;
      }
      final Map<String, dynamic> out = await ref.read(apiProvider).post('/v1/orders/${Uri.encodeComponent(widget.orderId)}/pay');
      if (mounted) {
        setState(() => _intent = out);
      }
    } on ApiError catch (e) {
      if (mounted) {
        setState(() => _error = e);
      }
    }
  }

  /// _check reads the payment status from the server (the only source of truth).
  Future<void> _check() async {
    try {
      final Map<String, dynamic> out = await ref.read(apiProvider).get('/v1/orders/${Uri.encodeComponent(widget.orderId)}');
      final Map<String, dynamic> o = asMap(out['order']);
      if (!mounted) {
        return;
      }
      setState(() {
        _status = asString(o['payment_status']);
        _method = asString(o['payment_method']);
        _atDoor = asInt(o['pilot_at_door_paise']);
      });
      if (_status == 'paid') {
        _poll?.cancel();
        ref.invalidate(myOrdersProvider);
      }
    } on ApiError {
      // keep the last known state; the poll tries again
    }
  }

  /// _openCardPage asks for a fresh signed checkout link (they expire) and opens it in the browser.
  Future<void> _openCardPage() async {
    try {
      final Map<String, dynamic> out = await ref.read(apiProvider).post('/v1/orders/${Uri.encodeComponent(widget.orderId)}/pay');
      final String link = asString(out['checkout_url']);
      if (mounted) {
        setState(() => _intent = out);
      }
      if (link.isEmpty || !await openExternal(link)) {
        if (mounted) {
          showHlToast(context, tr('The payment page could not be opened. Try UPI instead.'), error: true);
        }
      }
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
    }
  }

  /// _sendUtr sends the 12-digit UPI reference for the finance check.
  Future<void> _sendUtr() async {
    final String utr = _utr.text.trim();
    if (!RegExp(r'^\d{12}$').hasMatch(utr)) {
      showHlToast(context, tr('The UPI reference (UTR) is 12 digits.'), error: true);
      return;
    }
    setState(() => _sending = true);
    try {
      await ref.read(apiProvider).post('/v1/orders/${Uri.encodeComponent(widget.orderId)}/pay/utr', body: <String, dynamic>{'utr': utr});
      if (mounted) {
        showHlToast(context, tr('Thanks. We will confirm once the payment is checked.'));
      }
      await _check();
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
    } finally {
      if (mounted) {
        setState(() => _sending = false);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final bool paid = _status == 'paid';
    final Map<String, dynamic>? intent = _intent;
    Widget body;
    if (_error != null) {
      body = ErrorMessage(error: _error, onRetry: _start);
    } else if (paid) {
      body = Center(
        child: StateMessage(
          lottieKey: 'cust.pay.success',
          title: tr('Payment confirmed.'),
          body: tr('The store has started on your order.'),
          action: tr('Track order'),
          onAction: () => context.go('/track/${widget.orderId}'),
        ),
      );
    } else if (_method.isNotEmpty && !prepaidMethods.contains(_method)) {
      body = Center(
        child: StateMessage(
          lottieKey: 'cust.order.placed',
          title: tr('Nothing to pay now.'),
          body: tr('You pay when it arrives: {method}.', {'method': paymentWords(_method)}),
          action: tr('See order'),
          onAction: () => context.go('/order/${widget.orderId}'),
        ),
      );
    } else if (intent == null) {
      body = const ListSkeleton(rows: 4);
    } else if (_method == 'razorpay') {
      body = ListView(padding: EdgeInsets.all(t.space.xl), children: <Widget>[
        const Center(child: HlLottie(catalogueKey: 'cust.pay.processing', size: 160)),
        Center(child: Text(formatRupees(asInt(intent['amount_paise'])), style: t.type.bigNumber)),
        Center(child: Text(tr('Reference {intent}', {'intent': asString(intent['reference'])}), style: t.type.caption)),
        SizedBox(height: t.space.xl),
        PrimaryPill(label: tr('Pay by card, UPI or net banking'), icon: FluentIcons.open_24_regular, onPressed: _openCardPage),
        SizedBox(height: t.space.lg),
        HlCard(
          child: Row(children: <Widget>[
            const SizedBox(width: 28, height: 28, child: CircularProgressIndicator(strokeWidth: 3)),
            SizedBox(width: t.space.md),
            Expanded(
              child: Text(tr('The Razorpay page opens in your browser. Come back here after paying — this page updates once Razorpay confirms it to us.'),
                  style: t.type.caption),
            ),
          ]),
        ),
        SizedBox(height: t.space.xl),
        TextButton(onPressed: () => context.go('/order/${widget.orderId}'), child: Text(tr('Pay later from the order page'), style: t.type.label.copyWith(color: t.colors.link))),
      ]);
    } else {
      final String link = asString(intent['upi_link']);
      body = ListView(padding: EdgeInsets.all(t.space.xl), children: <Widget>[
        const Center(child: HlLottie(catalogueKey: 'cust.pay.upi_waiting', size: 160)),
        Center(child: Text(formatRupees(asInt(intent['amount_paise'])), style: t.type.bigNumber)),
        // The UPI amount is the store's part; the delivery fee goes to the rider at the door.
        if (_atDoor > 0)
          Center(
              child: Text(tr('Plus {amount} delivery, paid to the rider at the door.', {'amount': formatRupees(_atDoor)}),
                  textAlign: TextAlign.center, style: t.type.label)),
        Center(child: Text(tr('Reference {intent}', {'intent': asString(intent['reference'])}), style: t.type.caption)),
        SizedBox(height: t.space.xl),
        if (link.isNotEmpty)
          PrimaryPill(
            label: tr('Pay with a UPI app'),
            icon: FluentIcons.open_24_regular,
            onPressed: () async {
              final bool opened = await openExternal(link);
              if (!opened && context.mounted) {
                showHlToast(context, tr('No UPI app found on this phone.'), error: true);
              }
            },
          ),
        SizedBox(height: t.space.lg),
        HlCard(
          child: Row(children: <Widget>[
            const SizedBox(width: 28, height: 28, child: CircularProgressIndicator(strokeWidth: 3)),
            SizedBox(width: t.space.md),
            Expanded(
              child: Text(tr('Waiting for confirmation. This page updates by itself — a success screen in your UPI app is not enough on its own.'),
                  style: t.type.caption),
            ),
          ]),
        ),
        SlotView(slotKey: 'slot:payment:waiting_card', slotContext: <String, dynamic>{'order_id': widget.orderId}, padding: EdgeInsets.only(top: t.space.md)),
        SizedBox(height: t.space.xl),
        Text(tr('Paid already? Add the UPI reference'), style: t.type.label),
        SizedBox(height: t.space.sm),
        Row(children: <Widget>[
          Expanded(
            child: Container(
              padding: EdgeInsets.symmetric(horizontal: t.space.lg),
              decoration: BoxDecoration(color: t.colors.surface, borderRadius: BorderRadius.circular(t.radius.md), border: Border.all(color: t.colors.hairline)),
              child: TextField(
                controller: _utr,
                keyboardType: TextInputType.number,
                inputFormatters: <TextInputFormatter>[FilteringTextInputFormatter.digitsOnly, LengthLimitingTextInputFormatter(12)],
                style: t.type.label,
                decoration: InputDecoration(border: InputBorder.none, hintText: tr('12-digit UTR')),
              ),
            ),
          ),
          SizedBox(width: t.space.sm),
          SecondaryButton(label: _sending ? tr('Sending…') : tr('Send'), compact: true, onPressed: _sending ? null : _sendUtr),
        ]),
        SizedBox(height: t.space.xl),
        TextButton(onPressed: () => context.go('/order/${widget.orderId}'), child: Text(tr('Pay later from the order page'), style: t.type.label.copyWith(color: t.colors.link))),
      ]);
    }
    return PageFrame(title: tr('Payment'), routeName: 'pay', body: body);
  }
}
