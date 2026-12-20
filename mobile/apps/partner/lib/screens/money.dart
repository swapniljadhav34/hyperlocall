// Money: the shop's prepaid tokens (balance, dues, top up by UPI to HyperLocall — counted only once
// the bank confirms), refunds it owes customers directly (each with its deadline: UPI with the
// 12-digit UTR and a proof photo, cash with the customer's code, or a replacement/voucher the
// customer must accept — money back stays their right), cash riders deposited (confirm or dispute,
// equal weight), what it owes riders, and its invoices.

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:hl_kit/hl_kit.dart';

import '../router.dart';
import '../state.dart';
import '../ui.dart';
import 'print_jobs.dart';

/// MoneyScreen has four lanes: Tokens · Refunds · Cash · Invoices.
class MoneyScreen extends ConsumerStatefulWidget {
  /// Creates the page; [lane] opens a lane (0–3).
  const MoneyScreen({super.key, this.lane = 0});

  /// lane is the lane to open first.
  final int lane;

  @override
  ConsumerState<MoneyScreen> createState() => _MoneyScreenState();
}

/// _MoneyScreenState remembers the lane.
class _MoneyScreenState extends ConsumerState<MoneyScreen> {
  /// _lane is the chosen lane.
  late int _lane = widget.lane.clamp(0, 3);

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return HlPage(
      title: tr('Money'),
      onBack: () => goBack(context, 'money'),
      body: ListView(padding: EdgeInsets.fromLTRB(t.space.lg, 0, t.space.lg, t.space.xxl), children: <Widget>[
        SegmentTabs(
          key: const ValueKey<String>('money-lanes'),
          labels: <String>[tr('Tokens'), tr('Refunds'), tr('Cash'), tr('Invoices')],
          index: _lane,
          onChanged: (int i) => setState(() => _lane = i),
        ),
        SizedBox(height: t.space.lg),
        switch (_lane) {
          0 => const _Tokens(),
          1 => const _Refunds(),
          2 => const _Cash(),
          _ => const _Invoices(),
        },
      ]),
    );
  }
}

/// _Tokens is the balance, the top-up and the recent top-ups.
class _Tokens extends ConsumerStatefulWidget {
  /// Creates the lane.
  const _Tokens();

  @override
  ConsumerState<_Tokens> createState() => _TokensState();
}

/// _TokensState holds the chosen top-up.
class _TokensState extends ConsumerState<_Tokens> {
  /// _amount is the chosen top-up in paise (none until the owner picks).
  int? _amount;

  /// _busy is true while starting the top-up.
  bool _busy = false;

  /// _topUp starts a UPI top-up to HyperLocall and opens the UPI app.
  Future<void> _topUp() async {
    setState(() => _busy = true);
    try {
      final Map<String, dynamic> out = await ref.read(apiProvider).post('/v1/partner/credits/topup', body: <String, dynamic>{'amount_paise': _amount});
      ref.invalidate(creditsProvider);
      final String link = asString(out['upi_link']);
      final bool opened = link.isNotEmpty && await ref.read(linkOpenerProvider)(link);
      if (mounted) {
        showHlToast(
          context,
          opened
              ? tr('Pay in your UPI app. Tokens are added once the bank confirms.')
              : tr('Pay {amount} to HyperLocall with reference {ref}. Tokens are added once the bank confirms.',
                  {'amount': formatRupees(asInt(out['amount_paise'])), 'ref': asString(out['reference'])}),
        );
        setState(() => _amount = null);
      }
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
    } finally {
      if (mounted) {
        setState(() => _busy = false);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final Map<String, dynamic> me = ref.watch(meProvider).value ?? <String, dynamic>{};
    return HlLoaded<Map<String, dynamic>>(
      future: ref.watch(creditsProvider.future),
      onRetry: () => ref.invalidate(creditsProvider),
      builder: (BuildContext c, Map<String, dynamic> cr) {
        final int min = asInt(cr['topup_min_paise']), max = asInt(cr['topup_max_paise']);
        final List<int> choices = <int>{min, min * 2, min * 5}.where((int a) => a > 0 && (max == 0 || a <= max)).toList();
        return Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          HlCard(
            key: const ValueKey<String>('token-balance'),
            colour: t.colors.surface,
            child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
              Text(tr('Prepaid tokens'), style: t.type.label.copyWith(color: t.colors.ink)),
              Text(formatRupees(asInt(cr['credit_paise'])), style: t.type.bigNumber.copyWith(color: t.colors.ink)),
              if (asInt(cr['dues_paise']) > 0)
                Text(tr('Dues to HyperLocall: {amount}', {'amount': formatRupees(asInt(cr['dues_paise']))}), style: t.type.caption.copyWith(color: t.colors.warning)),
              Text(tr('Tokens pay HyperLocall\'s fee on each order. Customers pay you directly.'),
                  style: t.type.caption.copyWith(color: t.colors.ink.withValues(alpha: 0.7))),
            ]),
          ),
          if (isOwner(me)) ...<Widget>[
            SizedBox(height: t.space.lg),
            Text(tr('Top up'), style: t.type.heading),
            SizedBox(height: t.space.sm),
            Wrap(spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
              for (final int a in choices) HlChip(label: formatRupees(a), selected: _amount == a, onTap: () => setState(() => _amount = a)),
            ]),
            SizedBox(height: t.space.md),
            PrimaryPill(
              key: const ValueKey<String>('top-up'),
              label: _amount == null ? tr('Top up by UPI') : tr('Top up {amount} by UPI', {'amount': formatRupees(_amount!)}),
              phase: _busy ? ButtonPhase.loading : ButtonPhase.idle,
              disabledReason: _amount == null ? tr('Choose an amount') : null,
              onPressed: _amount == null || _busy ? null : _topUp,
            ),
          ],
          if (canManage(me)) const AutoPayCard(),
          SizedBox(height: t.space.lg),
          Text(tr('Recent top-ups'), style: t.type.heading),
          if (asMapList(cr['topups']).isEmpty) Text(tr('No top-ups yet.'), style: t.type.caption),
          for (final Map<String, dynamic> tp in asMapList(cr['topups']))
            Padding(
              padding: EdgeInsets.only(top: t.space.sm),
              child: Row(children: <Widget>[
                Expanded(child: Text('${formatRupees(asInt(tp['amount_paise']))} · ${whenText(tp['created_at'])}', style: t.type.body)),
                StatusPill(
                  text: switch (asString(tp['status'])) { 'credited' => tr('Added'), 'expired' => tr('Not paid'), _ => tr('Waiting for bank') },
                  colour: asString(tp['status']) == 'credited' ? t.colors.success : (asString(tp['status']) == 'expired' ? t.colors.muted : t.colors.warning),
                ),
              ]),
            ),
        ]);
      },
    );
  }
}

/// pilotDuesProvider is what the store owes riders.
final FutureProvider<List<Map<String, dynamic>>> pilotDuesProvider =
    FutureProvider<List<Map<String, dynamic>>>((Ref ref) => ref.watch(apiProvider).getList('/v1/partner/pilot-dues', 'dues'));

/// invoicesProvider is HyperLocall's invoices and credit notes to the store.
final FutureProvider<List<Map<String, dynamic>>> invoicesProvider =
    FutureProvider<List<Map<String, dynamic>>>((Ref ref) => ref.watch(apiProvider).getList('/v1/partner/invoices', 'invoices'));

/// linkOpenerProvider opens a payment link in the phone's UPI app (tests replace it).
final Provider<Future<bool> Function(String link)> linkOpenerProvider = Provider<Future<bool> Function(String link)>((Ref ref) => openExternal);

/// refundReasonWords names why a refund is owed.
String refundReasonWords(String r) => switch (r) {
      'return' => tr('Returned item'),
      'removed' => tr('Item taken off the order'),
      'cancel' || 'cancelled' => tr('Cancelled order'),
      'short' => tr('Short delivery'),
      _ => r.replaceAll('_', ' '),
    };

/// _Refunds lists refunds the store owes, with their deadline and the ways to pay.
class _Refunds extends ConsumerWidget {
  /// Creates the lane.
  const _Refunds();

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final HlThemeData t = context.hl;
    return HlLoaded<List<Map<String, dynamic>>>(
      future: ref.watch(refundsProvider.future),
      onRetry: () => ref.invalidate(refundsProvider),
      builder: (BuildContext c, List<Map<String, dynamic>> list) {
        if (list.isEmpty) {
          return StateMessage(lottieKey: 'cust.basket.empty', title: tr('No refunds to pay.'));
        }
        return Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          Text(tr('Pay each refund before its deadline. A late refund stops new orders until it is paid.'), style: t.type.caption),
          for (final Map<String, dynamic> r in list) RefundCard(refund: r),
        ]);
      },
    );
  }
}

/// RefundCard is one refund: who, how much, the deadline, and how it was or can be paid.
class RefundCard extends ConsumerWidget {
  /// Creates the card.
  const RefundCard({super.key, required this.refund});

  /// refund is the server's refund row.
  final Map<String, dynamic> refund;

  /// _open runs a payment sheet and refreshes when it was sent.
  Future<void> _open(BuildContext context, WidgetRef ref, Widget sheet) async {
    final bool? sent = await showHlSheet<bool>(context, builder: (BuildContext c) => sheet);
    if (sent == true) {
      ref.invalidate(refundsProvider);
    }
  }

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final HlThemeData t = context.hl;
    final Map<String, dynamic> r = refund;
    final String id = asString(r['id']), status = asString(r['status']);
    final DateTime? due = parseTime(r['due_by']);
    final bool owed = status == 'owed';
    final bool late = owed && due != null && due.isBefore(DateTime.now());
    final bool soon = owed && due != null && !late && due.difference(DateTime.now()).inHours < 6;
    return Padding(
      padding: EdgeInsets.only(top: t.space.md),
      child: HlCard(
        key: ValueKey<String>('refund-$id'),
        colour: late ? t.colors.tint(t.colors.danger, 0.12) : t.colors.surface,
        child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          Row(children: <Widget>[
            Expanded(child: Text(tr('Order #{code}', {'code': asString(r['order_code'])}), style: t.type.heading)),
            Text(formatRupees(asInt(r['amount_paise'])), style: t.type.price),
          ]),
          Text(refundReasonWords(asString(r['reason'])), style: t.type.caption),
          SizedBox(height: t.space.xs),
          if (owed)
            StatusPill(
              key: ValueKey<String>('refund-due-$id'),
              text: late ? tr('Overdue — new orders are paused') : tr('Pay within: {left}', {'left': dueWords(due)}),
              colour: late ? t.colors.danger : (soon ? t.colors.warning : t.colors.link),
              icon: FluentIcons.timer_24_regular,
            )
          else
            StatusPill(text: refundStatusWords(status), colour: status == 'settled' ? t.colors.success : t.colors.link),
          if (asString(r['utr']).isNotEmpty) Text(tr('UTR {utr}', {'utr': asString(r['utr'])}), style: t.type.caption),
          if (owed) ...<Widget>[
            SizedBox(height: t.space.sm),
            Text(
              asString(r['pay_to']).isNotEmpty
                  ? tr('Send it to the customer\'s UPI ID: {to}', {'to': asString(r['pay_to'])})
                  : tr('Send it back to the UPI ID the customer paid from (see your bank app), or pay cash.'),
              style: t.type.label,
            ),
            SizedBox(height: t.space.sm),
            Row(children: <Widget>[
              Expanded(child: SecondaryButton(label: tr('Paid by UPI'), compact: true, onPressed: () => _open(context, ref, _UpiRefundSheet(refund: r)))),
              SizedBox(width: t.space.sm),
              Expanded(child: SecondaryButton(label: tr('Paid in cash'), compact: true, onPressed: () => _open(context, ref, _CashRefundSheet(refund: r)))),
            ]),
            if (asString(r['offer']).isEmpty)
              TextButton(
                onPressed: () => _open(context, ref, _OfferSheet(refund: r)),
                child: Text(tr('Offer a replacement or voucher instead'), style: t.type.label.copyWith(color: t.colors.link)),
              )
            else
              Text(tr('You offered a {offer}. The customer decides; money back stays their right.', {'offer': asString(r['offer']) == 'voucher' ? tr('voucher') : tr('replacement')}),
                  style: t.type.caption),
          ],
        ]),
      ),
    );
  }
}

/// refundStatusWords names a refund's state.
String refundStatusWords(String s) => switch (s) {
      'upi_sent' => tr('Sent by UPI — waiting for the customer'),
      'settled' => tr('Done'),
      'disputed' => tr('Customer says not received — support is checking'),
      'offered' => tr('Offer waiting for the customer'),
      _ => s.replaceAll('_', ' '),
    };

/// _UpiRefundSheet records a UPI refund: the 12-digit UTR (used once) and a proof photo.
class _UpiRefundSheet extends ConsumerStatefulWidget {
  /// Creates the sheet.
  const _UpiRefundSheet({required this.refund});

  /// refund is the refund being paid.
  final Map<String, dynamic> refund;

  @override
  ConsumerState<_UpiRefundSheet> createState() => _UpiRefundSheetState();
}

/// _UpiRefundSheetState holds the UTR and the photo.
class _UpiRefundSheetState extends ConsumerState<_UpiRefundSheet> {
  /// _utr is the bank reference.
  final TextEditingController _utr = TextEditingController();

  /// _proof is the uploaded screenshot or photo of the payment.
  String? _proof;

  /// _busy is true while uploading or sending.
  bool _busy = false;

  @override
  void dispose() {
    _utr.dispose();
    super.dispose();
  }

  /// _send records the refund.
  Future<void> _send() async {
    setState(() => _busy = true);
    try {
      await ref.read(apiProvider).post('/v1/partner/refunds/${Uri.encodeComponent(asString(widget.refund['id']))}/upi',
          body: <String, dynamic>{'utr': _utr.text.trim(), 'proof_photo_id': _proof});
      if (mounted) {
        showHlToast(context, tr('Sent. The customer is told and confirms it.'));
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
    final bool utrOk = RegExp(r'^[0-9]{12}$').hasMatch(_utr.text.trim());
    final String? reason = !utrOk ? tr('Enter the 12-digit UTR') : (_proof == null ? tr('Add the payment photo') : null);
    return Padding(
      padding: EdgeInsets.fromLTRB(t.space.xl, t.space.lg, t.space.xl, t.space.xl + MediaQuery.viewInsetsOf(context).bottom),
      child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
        Text(tr('Refund {amount} by UPI', {'amount': formatRupees(asInt(widget.refund['amount_paise']))}), style: t.type.title),
        Text(tr('Pay first in your UPI app, then enter its 12-digit UTR here. Each UTR can be used once.'), style: t.type.caption),
        TextBox(controller: _utr, label: tr('UTR (12 digits)'), example: '412345678901', note: tr('The 12-digit number on your bank or UPI receipt.'), keyboard: TextInputType.number, max: 12, onChanged: (_) => setState(() {})),
        SizedBox(height: t.space.sm),
        SecondaryButton(
          key: const ValueKey<String>('refund-proof'),
          label: _proof == null ? tr('Photo of the payment') : tr('Photo added — take again'),
          icon: FluentIcons.camera_24_regular,
          onPressed: _busy
              ? null
              : () async {
                  final String? id = await takePhoto(context, ref);
                  if (id != null) {
                    setState(() => _proof = id);
                  }
                },
        ),
        SizedBox(height: t.space.lg),
        PrimaryPill(label: tr('Send'), phase: _busy ? ButtonPhase.loading : ButtonPhase.idle, disabledReason: reason, onPressed: reason != null || _busy ? null : _send),
      ]),
    );
  }
}

/// _CashRefundSheet records a cash refund with the code the customer reads out.
class _CashRefundSheet extends ConsumerStatefulWidget {
  /// Creates the sheet.
  const _CashRefundSheet({required this.refund});

  /// refund is the refund being paid.
  final Map<String, dynamic> refund;

  @override
  ConsumerState<_CashRefundSheet> createState() => _CashRefundSheetState();
}

/// _CashRefundSheetState holds the code.
class _CashRefundSheetState extends ConsumerState<_CashRefundSheet> {
  /// _code is the customer's code.
  final TextEditingController _code = TextEditingController();

  /// _busy is true while sending.
  bool _busy = false;

  @override
  void dispose() {
    _code.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final bool ok = RegExp(r'^[0-9]{4,8}$').hasMatch(_code.text.trim());
    return Padding(
      padding: EdgeInsets.fromLTRB(t.space.xl, t.space.lg, t.space.xl, t.space.xl + MediaQuery.viewInsetsOf(context).bottom),
      child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
        Text(tr('Refund {amount} in cash', {'amount': formatRupees(asInt(widget.refund['amount_paise']))}), style: t.type.title),
        Text(tr('Hand over the cash, then type the code the customer reads from their app.'), style: t.type.caption),
        TextBox(controller: _code, label: tr('Customer\'s code'), example: '4821', note: tr('The customer reads this out from their app after you give the cash.'), keyboard: TextInputType.number, max: 8, onChanged: (_) => setState(() {})),
        SizedBox(height: t.space.lg),
        PrimaryPill(
          label: tr('Cash handed over'),
          phase: _busy ? ButtonPhase.loading : ButtonPhase.idle,
          disabledReason: ok ? null : tr('Enter the customer\'s code'),
          onPressed: !ok || _busy
              ? null
              : () async {
                  setState(() => _busy = true);
                  try {
                    await ref.read(apiProvider).post('/v1/partner/refunds/${Uri.encodeComponent(asString(widget.refund['id']))}/cash',
                        body: <String, dynamic>{'code': _code.text.trim()});
                    if (context.mounted) {
                      Navigator.of(context).pop(true);
                    }
                  } on ApiError catch (e) {
                    if (context.mounted) {
                      setState(() => _busy = false);
                      showHlToast(context, e.message, error: true);
                    }
                  }
                },
        ),
      ]),
    );
  }
}

/// _OfferSheet offers a replacement (returns only) or a voucher; the customer may say no.
class _OfferSheet extends ConsumerWidget {
  /// Creates the sheet.
  const _OfferSheet({required this.refund});

  /// refund is the refund the offer is for.
  final Map<String, dynamic> refund;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final HlThemeData t = context.hl;
    Future<void> offer(String kind) async {
      try {
        await ref.read(apiProvider).post('/v1/partner/refunds/${Uri.encodeComponent(asString(refund['id']))}/offer', body: <String, dynamic>{'offer': kind});
        if (context.mounted) {
          Navigator.of(context).pop(true);
        }
      } on ApiError catch (e) {
        if (context.mounted) {
          showHlToast(context, e.message, error: true);
        }
      }
    }

    return Padding(
      padding: EdgeInsets.all(t.space.xl),
      child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
        Text(tr('Offer instead of money'), style: t.type.title),
        Text(tr('The customer chooses. If they say no, you still refund the money.'), style: t.type.caption),
        SizedBox(height: t.space.lg),
        Row(children: <Widget>[
          if (asString(refund['return_id']).isNotEmpty) ...<Widget>[
            Expanded(child: SecondaryButton(label: tr('Replacement'), compact: true, onPressed: () => offer('replacement'))),
            SizedBox(width: t.space.sm),
          ],
          Expanded(child: SecondaryButton(label: tr('Store voucher'), compact: true, onPressed: () => offer('voucher'))),
        ]),
      ]),
    );
  }
}

/// _Cash is riders' cash deposits (confirm or dispute) and what the store owes riders.
class _Cash extends ConsumerWidget {
  /// Creates the lane.
  const _Cash();

  /// _decide confirms or disputes a deposit.
  Future<void> _decide(BuildContext context, WidgetRef ref, String id, String decision) async {
    try {
      await ref.read(apiProvider).post('/v1/partner/cash-deposits/${Uri.encodeComponent(id)}/$decision', body: <String, dynamic>{'note': ''});
      ref.invalidate(depositsProvider);
      if (context.mounted) {
        showHlToast(context, decision == 'confirm' ? tr('Cash confirmed.') : tr('Sent to support.'));
      }
    } on ApiError catch (e) {
      if (context.mounted) {
        showHlToast(context, e.message, error: true);
      }
    }
  }

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final HlThemeData t = context.hl;
    return Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
      Text(tr('Cash from riders'), style: t.type.heading),
      HlLoaded<List<Map<String, dynamic>>>(
        future: ref.watch(depositsProvider.future),
        onRetry: () => ref.invalidate(depositsProvider),
        builder: (BuildContext c, List<Map<String, dynamic>> list) => Column(children: <Widget>[
          if (list.isEmpty) Padding(padding: EdgeInsets.only(top: t.space.sm), child: Text(tr('No cash deposits.'), style: t.type.caption)),
          for (final Map<String, dynamic> d in list)
            Padding(
              padding: EdgeInsets.only(top: t.space.sm),
              child: HlCard(
                child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
                  Row(children: <Widget>[
                    Expanded(child: Text(tr('{name} handed over', {'name': asString(d['pilot_first_name'])}), style: t.type.label)),
                    Text(formatRupees(asInt(d['amount_paise'])), style: t.type.price),
                  ]),
                  Text(whenText(d['created_at']), style: t.type.caption),
                  if (asString(d['status']) == 'pending') ...<Widget>[
                    SizedBox(height: t.space.sm),
                    Row(children: <Widget>[
                      Expanded(child: SecondaryButton(label: tr('Not received'), compact: true, onPressed: () => _decide(context, ref, asString(d['id']), 'dispute'))),
                      SizedBox(width: t.space.sm),
                      Expanded(child: SecondaryButton(label: tr('Received'), compact: true, onPressed: () => _decide(context, ref, asString(d['id']), 'confirm'))),
                    ]),
                  ] else
                    StatusPill(text: asString(d['status']) == 'confirmed' ? tr('Confirmed') : tr('With support'), colour: t.colors.link),
                ]),
              ),
            ),
        ]),
      ),
      SizedBox(height: t.space.xl),
      Text(tr('What you owe riders'), style: t.type.heading),
      Text(tr('Pay the rider directly by UPI. Returns you caused and refused orders coming back are yours to pay.'), style: t.type.caption),
      HlLoaded<List<Map<String, dynamic>>>(
        future: ref.watch(pilotDuesProvider.future),
        onRetry: () => ref.invalidate(pilotDuesProvider),
        builder: (BuildContext c, List<Map<String, dynamic>> dues) => Column(children: <Widget>[
          if (dues.isEmpty) Padding(padding: EdgeInsets.only(top: t.space.sm), child: Text(tr('Nothing owed.'), style: t.type.caption)),
          for (final Map<String, dynamic> d in dues)
            Padding(
              padding: EdgeInsets.only(top: t.space.sm),
              child: HlCard(
                child: Row(children: <Widget>[
                  Expanded(
                    child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                      Text(tr('Order #{code}', {'code': asString(d['order_code'])}), style: t.type.label),
                      Text(riderDueWords(asString(d['reason'])), style: t.type.caption),
                      if (asString(d['pilot_upi_id']).isNotEmpty) Text(tr('Pay {name} at {upi}', {'name': asString(d['pilot_name']), 'upi': asString(d['pilot_upi_id'])}), style: t.type.caption),
                      Text(asString(d['status']).replaceAll('_', ' '), style: t.type.caption),
                    ]),
                  ),
                  Text(formatRupees(asInt(d['amount_paise'])), style: t.type.price),
                ]),
              ),
            ),
        ]),
      ),
    ]);
  }
}

/// _Invoices lists HyperLocall's invoices and credit notes to the store; Open sends the PDF to the
/// phone's print/save dialog.
class _Invoices extends ConsumerWidget {
  /// Creates the lane.
  const _Invoices();

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final HlThemeData t = context.hl;
    return HlLoaded<List<Map<String, dynamic>>>(
      future: ref.watch(invoicesProvider.future),
      onRetry: () => ref.invalidate(invoicesProvider),
      builder: (BuildContext c, List<Map<String, dynamic>> list) {
        if (list.isEmpty) {
          return StateMessage(lottieKey: 'all.empty_search', title: tr('No invoices yet.'));
        }
        return Column(children: <Widget>[
          for (final Map<String, dynamic> inv in list)
            Padding(
              padding: EdgeInsets.only(bottom: t.space.sm),
              child: HlCard(
                child: Row(children: <Widget>[
                  Expanded(
                    child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                      Text(asString(inv['number']), style: t.type.label),
                      Text('${asString(inv['kind']).replaceAll('_', ' ')} · ${whenText(inv['issued_at'])}', style: t.type.caption),
                      Text(tr('Tax {tax} · Total {total}', {'tax': formatRupees(asInt(inv['tax_paise'])), 'total': formatRupees(asInt(inv['total_paise']))}), style: t.type.caption),
                    ]),
                  ),
                  SecondaryButton(
                    label: tr('Open'),
                    compact: true,
                    onPressed: () async {
                      try {
                        final List<int> pdf = await ref.read(apiProvider).getBytes('/v1/partner/invoices/${Uri.encodeComponent(asString(inv['id']))}/pdf');
                        await ref.read(printSenderProvider).send(pdf, name: '${asString(inv['number'])}.pdf', contentType: 'application/pdf');
                      } on ApiError catch (e) {
                        if (context.mounted) {
                          showHlToast(context, e.message, error: true);
                        }
                      }
                    },
                  ),
                ]),
              ),
            ),
        ]);
      },
    );
  }
}

/// mandateProvider is the server's AutoPay answer: {"mandate": the store's latest mandate or null,
/// "available": whether AutoPay can really take money yet}.
final FutureProvider<Map<String, dynamic>> mandateProvider =
    FutureProvider<Map<String, dynamic>>((Ref ref) => ref.watch(apiProvider).get('/v1/partner/mandate'));

/// AutoPayCard shows whether HyperLocall takes the store's dues by AutoPay, and lets the owner start,
/// pause, resume or cancel it.
class AutoPayCard extends ConsumerStatefulWidget {
  /// Creates the card.
  const AutoPayCard({super.key});

  @override
  ConsumerState<AutoPayCard> createState() => _AutoPayCardState();
}

/// _AutoPayCardState runs the mandate actions.
class _AutoPayCardState extends ConsumerState<AutoPayCard> {
  /// _busy is true while an action runs.
  bool _busy = false;

  /// _act runs one mandate call and reads the mandate again.
  Future<void> _act(Future<void> Function(HlApi api) call, String done) async {
    setState(() => _busy = true);
    try {
      await call(ref.read(apiProvider));
      ref.invalidate(mandateProvider);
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
        setState(() => _busy = false);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final bool owner = isOwner(ref.watch(meProvider).value ?? <String, dynamic>{});
    final AsyncValue<Map<String, dynamic>> m = ref.watch(mandateProvider);
    final Map<String, dynamic>? mandate = m.value?['mandate'] == null ? null : asMap(m.value!['mandate']);
    final String status = asString(mandate?['status']);
    final bool live = <String>{'pending', 'active', 'paused'}.contains(status);
    // AutoPay needs a bank provider that is not connected yet: until then it is not offered at all
    // (a store with a mandate from testing still sees it, to cancel it). Prepaid tokens are the way.
    if (!live && m.value?['available'] != true) {
      return const SizedBox.shrink();
    }
    return Padding(
      padding: EdgeInsets.only(top: t.space.lg),
      child: HlCard(
      key: const ValueKey<String>('autopay'),
      child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
        Row(children: <Widget>[
          Icon(FluentIcons.arrow_repeat_all_24_regular, color: HlBrand.violet),
          SizedBox(width: t.space.sm),
          Expanded(child: Text(tr('AutoPay'), style: t.type.heading)),
          if (live)
            StatusPill(
              text: switch (status) { 'active' => tr('On'), 'paused' => tr('Paused'), _ => tr('Waiting for bank') },
              colour: status == 'active' ? t.colors.success : t.colors.warning,
            ),
        ]),
        SizedBox(height: t.space.xs),
        Text(
          live
              ? tr('HyperLocall takes your dues {how}, up to {max} each time. You get a notice first.',
                  {'how': asString(mandate?['frequency']) == 'daily' ? tr('every day') : tr('every week'), 'max': formatRupees(asInt(mandate?['max_debit_paise']))})
              : tr('Let HyperLocall take your dues from your bank automatically, so your shop never stops selling.'),
          style: t.type.caption,
        ),
        if (status == 'paused') Text(tr('While AutoPay is paused your shop cannot take orders.'), style: t.type.caption.copyWith(color: t.colors.warning)),
        if (owner) ...<Widget>[
          SizedBox(height: t.space.sm),
          if (m.isLoading)
            const SkeletonBox(height: 40)
          else if (!live)
            Row(children: <Widget>[
              Expanded(child: SecondaryButton(label: tr('Daily'), onPressed: _busy ? null : () => _act((HlApi a) => a.post('/v1/partner/mandate', body: <String, dynamic>{'frequency': 'daily'}), tr('AutoPay set up.')))),
              SizedBox(width: t.space.sm),
              Expanded(child: SecondaryButton(label: tr('Weekly'), onPressed: _busy ? null : () => _act((HlApi a) => a.post('/v1/partner/mandate', body: <String, dynamic>{'frequency': 'weekly'}), tr('AutoPay set up.')))),
            ])
          else
            Wrap(spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
              if (status == 'active') SecondaryButton(compact: true, label: tr('Pause'), onPressed: _busy ? null : () => _act((HlApi a) => a.post('/v1/partner/mandate/pause'), tr('AutoPay paused.'))),
              if (status == 'paused') SecondaryButton(compact: true, label: tr('Resume'), onPressed: _busy ? null : () => _act((HlApi a) => a.post('/v1/partner/mandate/resume'), tr('AutoPay on again.'))),
              SecondaryButton(compact: true, danger: true, label: tr('Cancel AutoPay'), onPressed: _busy ? null : () => _act((HlApi a) => a.post('/v1/partner/mandate/cancel'), tr('AutoPay cancelled.'))),
            ]),
        ],
      ]),
      ),
    );
  }
}
