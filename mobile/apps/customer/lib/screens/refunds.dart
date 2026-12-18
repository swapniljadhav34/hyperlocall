// Refunds a store owes the customer directly (direct pay: the customer paid the store, so the store
// refunds) and the store vouchers the customer chose instead of money. Every amount and date is the
// server's. Money back is always the customer's right: a store's voucher or replacement offer is
// shown with "Keep my money refund" as an equal choice, never pre-selected (no dark patterns).
//
// A UPI refund shows the store's UTR and proof photo; the customer says "I got it" or "It has not
// come". If they do nothing it counts as received on the date shown (an admin setting, 48 h).

import 'dart:typed_data';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:hl_kit/hl_kit.dart';

import '../state.dart';
import '../ui/common.dart';

/// refundReasonWords names why a refund is owed.
String refundReasonWords(String reason) => switch (reason) {
      'return' => tr('Returned item'),
      'removed' => tr('Item left out of your order'),
      'cancelled' => tr('Cancelled order'),
      _ => tr('Refund'),
    };

/// refundStatusWords names a refund's state.
String refundStatusWords(String status) => switch (status) {
      'owed' => tr('Waiting for the store'),
      'upi_sent' => tr('Sent by UPI'),
      'offered' => tr('Your choice'),
      'disputed' => tr('Support checking'),
      'settled' => tr('Done'),
      _ => status,
    };

/// refundMethodWords names how a settled refund was paid.
String refundMethodWords(String method) => switch (method) {
      'upi' => tr('Paid by UPI'),
      'cash' => tr('Paid in cash'),
      'voucher' => tr('Store voucher given'),
      'replacement' => tr('Replacement given'),
      _ => tr('Settled'),
    };

/// RefundsScreen lists the customer's store refunds and vouchers.
class RefundsScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const RefundsScreen({super.key});

  @override
  ConsumerState<RefundsScreen> createState() => _RefundsScreenState();
}

/// _RefundsData is the page's two lists.
typedef _RefundsData = ({List<Map<String, dynamic>> refunds, List<Map<String, dynamic>> vouchers});

/// _RefundsScreenState loads the refunds and vouchers and runs the customer's answers.
class _RefundsScreenState extends ConsumerState<RefundsScreen> {
  /// _load is the request.
  late Future<_RefundsData> _load = _fetch();

  /// _busy is the refund an answer is being sent for.
  String? _busy;

  /// _fetch reads both lists.
  Future<_RefundsData> _fetch() async {
    final HlApi api = ref.read(apiProvider);
    final List<List<Map<String, dynamic>>> both = await Future.wait(<Future<List<Map<String, dynamic>>>>[
      api.getList('/v1/me/refunds', 'refunds'),
      api.getList('/v1/me/vouchers', 'vouchers'),
    ]);
    return (refunds: both[0], vouchers: both[1]);
  }

  /// _reload reads the lists again.
  void _reload() => setState(() { _load = _fetch(); });

  /// _send posts one answer for refund [id] and reloads.
  Future<void> _send(String id, String action, Map<String, dynamic>? body, String done) async {
    setState(() => _busy = id);
    try {
      await ref.read(apiProvider).post('/v1/me/refunds/${Uri.encodeComponent(id)}/$action', body: body);
      if (mounted) {
        showHlToast(context, done);
      }
      ref.invalidate(myOrdersProvider);
      _reload();
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
    } finally {
      if (mounted) {
        setState(() => _busy = null);
      }
    }
  }

  /// _dispute asks what is wrong, then tells support the UPI money has not come.
  Future<void> _dispute(String id) async {
    final String? note = await showHlSheet<String>(context, builder: (BuildContext c) => const _DisputeSheet());
    if (note != null) {
      await _send(id, 'dispute', <String, dynamic>{'note': note}, tr('Thanks. Support will check with the store and tell you.'));
    }
  }

  /// _proof shows the store's proof photo of a UPI refund.
  Future<void> _proof(String id) async {
    List<int> bytes;
    try {
      bytes = await ref.read(apiProvider).getBytes('/v1/me/refunds/${Uri.encodeComponent(id)}/proof');
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
      return;
    }
    if (!mounted) {
      return;
    }
    await showHlSheet<void>(context, builder: (BuildContext c) {
      final HlThemeData t = c.hl;
      return Padding(
        padding: EdgeInsets.all(t.space.xl),
        child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          Text(tr('Store\'s proof of payment'), style: t.type.title),
          SizedBox(height: t.space.md),
          ConstrainedBox(
            constraints: BoxConstraints(maxHeight: MediaQuery.sizeOf(c).height * 0.6),
            child: ClipRRect(
              borderRadius: BorderRadius.circular(t.radius.md),
              child: Image.memory(Uint8List.fromList(bytes), fit: BoxFit.contain, semanticLabel: tr('Proof of the UPI refund')),
            ),
          ),
        ]),
      );
    });
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return PageFrame(
      title: tr('Refunds and vouchers'),
      routeName: 'refunds',
      body: Loaded<_RefundsData>(
        future: _load,
        onRetry: _reload,
        builder: (BuildContext c, _RefundsData d) {
          if (d.refunds.isEmpty && d.vouchers.isEmpty) {
            return Center(
              child: StateMessage(
                lottieKey: 'cust.after.refund_done',
                title: tr('No refunds right now.'),
                body: tr('When a store owes you money back, it shows here until you have it.'),
              ),
            );
          }
          return RefreshIndicator(
            onRefresh: () async => _reload(),
            child: ListView(padding: EdgeInsets.fromLTRB(t.space.lg, 0, t.space.lg, t.space.xxl), children: <Widget>[
              for (final Map<String, dynamic> r in d.refunds) Padding(padding: EdgeInsets.only(bottom: t.space.md), child: _refund(t, r)),
              if (d.vouchers.isNotEmpty) ...<Widget>[
                SizedBox(height: t.space.md),
                Text(tr('Store vouchers'), style: t.type.heading),
                Text(tr('Use a voucher at checkout with the same store.'), style: t.type.caption),
                SizedBox(height: t.space.sm),
                for (final Map<String, dynamic> v in d.vouchers) _voucher(t, v),
              ],
            ]),
          );
        },
      ),
    );
  }

  /// _refund draws one refund with the answers its state allows.
  Widget _refund(HlThemeData t, Map<String, dynamic> r) {
    final String id = asString(r['id']);
    final String status = asString(r['status']);
    final String amount = formatRupees(asInt(r['amount_paise']));
    final bool busy = _busy == id;
    final Color colour = switch (status) {
      'settled' => t.colors.success,
      'disputed' => t.colors.danger,
      'owed' => t.colors.warning,
      _ => t.colors.accent,
    };
    final List<Widget> body = <Widget>[];
    switch (status) {
      case 'owed':
        final DateTime? due = parseTime(r['due_by']);
        body.addAll(<Widget>[
          Text(due == null
              ? tr('The store refunds you {amount} by UPI or in cash.', {'amount': amount})
              : tr('The store refunds you {amount} by UPI or in cash, by {time}.', {'amount': amount, 'time': formatTime(due)}), style: t.type.body),
          if (asString(r['cash_code']).isNotEmpty) ...<Widget>[
            SizedBox(height: t.space.md),
            Text(tr('Cash refund code'), style: t.type.label),
            Text(tr('Give it to the store only after you have the cash in hand.'), style: t.type.caption),
            SizedBox(height: t.space.sm),
            RevealStrip(code: asString(r['cash_code']), ink: t.colors.ink),
          ],
        ]);
      case 'upi_sent':
        final DateTime? sent = parseTime(r['upi_sent_at']);
        final DateTime? autoAt = parseTime(r['auto_confirm_at']);
        body.addAll(<Widget>[
          Text(sent == null
              ? tr('The store says it sent {amount} by UPI.', {'amount': amount})
              : tr('The store says it sent {amount} by UPI on {time}.', {'amount': amount, 'time': formatTime(sent)}), style: t.type.body),
          if (asString(r['utr']).isNotEmpty) Text(tr('UPI reference (UTR) {utr}', {'utr': asString(r['utr'])}), style: t.type.caption),
          SizedBox(height: t.space.sm),
          if (asBool(r['has_proof']))
            Align(
              alignment: Alignment.centerLeft,
              child: TextButton.icon(
                onPressed: () => _proof(id),
                icon: Icon(FluentIcons.image_24_regular, color: t.colors.link),
                label: Text(tr('See the store\'s proof'), style: t.type.label.copyWith(color: t.colors.link)),
              ),
            ),
          Text(tr('Check your bank app, then tell us.'), style: t.type.caption),
          SizedBox(height: t.space.sm),
          PrimaryPill(
            label: tr('I got it'),
            icon: FluentIcons.checkmark_24_regular,
            onPressed: busy ? null : () => _send(id, 'confirm', null, tr('Thanks for confirming.')),
          ),
          SizedBox(height: t.space.sm),
          SecondaryButton(label: tr('It has not come'), onPressed: busy ? null : () => _dispute(id)),
          if (autoAt != null)
            Padding(
              padding: EdgeInsets.only(top: t.space.sm),
              child: Text(tr('If you do not answer, it counts as received on {auto_at}.', {'auto_at': formatTime(autoAt)}), style: t.type.caption),
            ),
        ]);
      case 'offered':
        final bool voucher = asString(r['offer']) == 'voucher';
        body.addAll(<Widget>[
          Text(
            voucher
                ? tr('Instead of {amount} back, the store offers a {amount} voucher to spend at the same store.', {'amount': amount})
                : tr('Instead of {amount} back, the store offers to replace the item.', {'amount': amount}),
            style: t.type.body,
          ),
          Text(tr('Money back is always your right. Choose what suits you.'), style: t.type.caption),
          SizedBox(height: t.space.sm),
          // Both choices look the same: neither is pushed.
          SecondaryButton(
            label: tr('Keep my money refund'),
            onPressed: busy ? null : () => _send(id, 'offer', <String, dynamic>{'accept': false}, tr('The store will refund your money.')),
          ),
          SizedBox(height: t.space.sm),
          SecondaryButton(
            label: voucher ? tr('Take the voucher') : tr('Take a replacement'),
            onPressed: busy ? null : () => _send(id, 'offer', <String, dynamic>{'accept': true}, voucher ? tr('Voucher added.') : tr('Replacement on its way.')),
          ),
        ]);
      case 'disputed':
        body.add(Text(tr('You said the UPI refund has not come. Support is checking with the store and will tell you.'), style: t.type.body));
      case 'settled':
        body.add(Text('${refundMethodWords(asString(r['method']))}.', style: t.type.body));
    }
    if (asString(r['note']).isNotEmpty && status != 'settled') {
      body.add(Padding(padding: EdgeInsets.only(top: t.space.xs), child: Text(asString(r['note']), style: t.type.caption)));
    }
    return HlCard(
      semanticLabel: '$amount, ${refundStatusWords(status)}',
      child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
        Row(children: <Widget>[
          Expanded(
            child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
              Text(asString(r['store_name'], tr('Store')), style: t.type.label, maxLines: 1, overflow: TextOverflow.ellipsis),
              Text(tr('{reason} · Order #{code}', {'reason': refundReasonWords(asString(r['reason'])), 'code': asString(r['order_code'])}), style: t.type.caption),
            ]),
          ),
          Text(amount, style: t.type.price),
        ]),
        SizedBox(height: t.space.xs),
        Align(alignment: Alignment.centerLeft, child: StatusPill(text: refundStatusWords(status), colour: colour)),
        SizedBox(height: t.space.sm),
        ...body,
      ]),
    );
  }

  /// _voucher draws one store voucher.
  Widget _voucher(HlThemeData t, Map<String, dynamic> v) {
    final DateTime? expires = parseTime(v['expires_at']);
    final int balance = asInt(v['balance_paise']);
    return Padding(
      padding: EdgeInsets.only(bottom: t.space.sm),
      child: HlCard(
        semanticLabel: tr('{v} voucher, {amount} left', {'v': asString(v['store_name']), 'amount': formatRupees(balance)}),
        child: Row(children: <Widget>[
          Icon(FluentIcons.ticket_diagonal_24_regular, color: t.colors.ink2),
          SizedBox(width: t.space.md),
          Expanded(
            child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
              Text(asString(v['store_name']), style: t.type.label),
              Text(
                balance <= 0
                    ? tr('Used up')
                    : expires == null
                        ? tr('{left} left of {total}', {'left': formatRupees(balance), 'total': formatRupees(asInt(v['amount_paise']))})
                        : tr('{left} left of {total} · until {time}', {'left': formatRupees(balance), 'total': formatRupees(asInt(v['amount_paise'])), 'time': formatTime(expires)}),
                style: t.type.caption,
              ),
            ]),
          ),
        ]),
      ),
    );
  }
}

/// _DisputeSheet asks what is wrong with a UPI refund. Returns the note, or null.
class _DisputeSheet extends StatefulWidget {
  /// Creates the sheet.
  const _DisputeSheet();

  @override
  State<_DisputeSheet> createState() => _DisputeSheetState();
}

/// _DisputeSheetState holds the note.
class _DisputeSheetState extends State<_DisputeSheet> {
  /// _note is what the customer writes.
  final TextEditingController _note = TextEditingController(text: tr('The money has not reached my bank.'));

  @override
  void dispose() {
    _note.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return ListView(shrinkWrap: true, padding: EdgeInsets.all(t.space.xl), children: <Widget>[
      Text(tr('The refund has not come?'), style: t.type.title),
      Text(tr('Support checks the UPI reference with the store and its bank. You both see the decision.'), style: t.type.caption),
      SizedBox(height: t.space.md),
      Container(
        padding: EdgeInsets.symmetric(horizontal: t.space.lg),
        decoration: BoxDecoration(color: t.colors.surface, borderRadius: BorderRadius.circular(t.radius.md), border: Border.all(color: t.colors.hairline)),
        child: TextField(controller: _note, maxLength: 300, maxLines: 3, style: t.type.body, decoration: const InputDecoration(border: InputBorder.none)),
      ),
      SizedBox(height: t.space.lg),
      ListenableBuilder(
        listenable: _note,
        builder: (BuildContext c, _) => PrimaryPill(
          label: tr('Tell support'),
          disabledReason: _note.text.trim().length < 3 ? tr('Say what is wrong') : null,
          onPressed: _note.text.trim().length < 3 ? null : () => Navigator.of(context).pop(_note.text.trim()),
        ),
      ),
    ]);
  }
}
