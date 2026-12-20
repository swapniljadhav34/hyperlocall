// Money: the pilot's own pay and token fee (screens/pay_terms.dart), dispatch tokens (balance, holds, top-up), the cash pocket (cash held against the limit; at
// the limit no cash orders are offered), the cash to hand to each store (the amount is worked out by
// the server, never typed), past deposits, what customers, senders and stores owe the pilot directly,
// and the pilot's tax statements.

import 'dart:typed_data';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:hl_kit/hl_kit.dart';
import 'package:printing/printing.dart';

import '../shell.dart';
import '../state.dart';
import 'pay_terms.dart';
import 'tokens.dart';

/// duesProvider lists what is owed to the pilot directly and not yet received.
final FutureProvider<List<Map<String, dynamic>>> duesProvider =
    FutureProvider<List<Map<String, dynamic>>>((Ref ref) => ref.watch(apiProvider).getList('/v1/pilot/direct-dues', 'dues', query: <String, Object?>{'status': 'owed'}));

/// statementsProvider lists the pilot's tax documents.
final FutureProvider<List<Map<String, dynamic>>> statementsProvider =
    FutureProvider<List<Map<String, dynamic>>>((Ref ref) => ref.watch(apiProvider).getList('/v1/pilot/invoices', 'invoices'));

/// PdfOpener hands a downloaded PDF to the phone (save, share, print); tests replace it.
abstract class PdfOpener {
  /// open offers [bytes] named [name] to the phone's share sheet.
  Future<void> open(Uint8List bytes, {required String name});
}

/// SystemPdfOpener uses the phone's share sheet, which can save, send or print the PDF.
class SystemPdfOpener implements PdfOpener {
  /// Creates the opener.
  const SystemPdfOpener();

  @override
  Future<void> open(Uint8List bytes, {required String name}) => Printing.sharePdf(bytes: bytes, filename: name);
}

/// pdfOpenerProvider gives the PDF opener (tests override it).
final Provider<PdfOpener> pdfOpenerProvider = Provider<PdfOpener>((Ref ref) => const SystemPdfOpener());

/// MoneyScreen is the Money tab.
class MoneyScreen extends ConsumerStatefulWidget {
  /// Creates the tab.
  const MoneyScreen({super.key});

  @override
  ConsumerState<MoneyScreen> createState() => _MoneyScreenState();
}

/// _MoneyScreenState runs deposits and due confirmations.
class _MoneyScreenState extends ConsumerState<MoneyScreen> {
  /// _working is the id of the row an action runs for.
  String? _working;

  /// _refresh reads everything again.
  Future<void> _refresh() async {
    ref.invalidate(cashProvider);
    ref.invalidate(duesProvider);
    ref.invalidate(statementsProvider);
    ref.invalidate(creditsProvider);
    ref.invalidate(payTermsProvider);
    await ref.read(cashProvider.future);
  }

  /// _act runs one money action and refreshes the pocket.
  Future<void> _act(String id, Future<void> Function() action, String done) async {
    setState(() => _working = id);
    try {
      await action();
      ref.invalidate(cashProvider);
      ref.invalidate(duesProvider);
      if (mounted) {
        showHlToast(context, done);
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

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final AsyncValue<Map<String, dynamic>> cash = ref.watch(cashProvider);
    final List<Map<String, dynamic>> dues = ref.watch(duesProvider).value ?? <Map<String, dynamic>>[];
    final List<Map<String, dynamic>> statements = ref.watch(statementsProvider).value ?? <Map<String, dynamic>>[];
    return Scaffold(
      body: RefreshIndicator(
        onRefresh: _refresh,
        child: ListView(padding: EdgeInsets.only(bottom: dockClearance(context)), children: <Widget>[
          HlTabHeader(title: tr('Money'), subtitle: tr('Earnings, cash and tokens'), mascot: MascotPose.earnings),
          Padding(
            padding: EdgeInsets.fromLTRB(t.space.lg, t.space.lg, t.space.lg, 0),
            child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          SizedBox(height: t.space.lg),
          const PayTermsSection(),
          SizedBox(height: t.space.xl),
          const TokensSection(),
          SizedBox(height: t.space.xl),
          Text(tr('Cash'), style: t.type.heading),
          SizedBox(height: t.space.sm),
          ...cash.when(
            data: (Map<String, dynamic> c) => _pocket(t, c),
            loading: () => <Widget>[const SkeletonBox(height: 160)],
            error: (Object e, _) => <Widget>[HlErrorMessage(error: e, onRetry: _refresh)],
          ),
          if (dues.isNotEmpty) ...<Widget>[
            SizedBox(height: t.space.xl),
            Text(tr('Owed to you'), style: t.type.heading),
            Text(tr('Confirm only once the money is in your hand or your bank app.'), style: t.type.caption),
            for (final Map<String, dynamic> d in dues) _due(t, d),
          ],
          SizedBox(height: t.space.xl),
          Text(tr('Statements'), style: t.type.heading),
          if (statements.isEmpty)
            Text(tr('Your monthly statements appear here.'), style: t.type.caption)
          else
            for (final Map<String, dynamic> s in statements)
              Padding(
                padding: EdgeInsets.only(top: t.space.sm),
                child: HlCard(
                  key: ValueKey<String>('statement-${asString(s['id'])}'),
                  onTap: () => _openStatement(s),
                  child: Row(children: <Widget>[
                    Icon(FluentIcons.document_pdf_24_regular, color: t.colors.ink2),
                    SizedBox(width: t.space.md),
                    Expanded(
                      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                        Text(asString(s['number']), style: t.type.label),
                        Text('${statementWords(asString(s['kind']))} · ${whenText(s['issued_at'])}', style: t.type.caption),
                      ]),
                    ),
                    Text(formatRupees(asInt(s['total_paise'])), style: t.type.price),
                    SizedBox(width: t.space.sm),
                    _opening == asString(s['id'])
                        ? const SizedBox(width: 20, height: 20, child: CircularProgressIndicator(strokeWidth: 2))
                        : Icon(FluentIcons.arrow_download_24_regular, color: t.colors.ink2),
                  ]),
                ),
              ),
        ]),
          ),
        ]),
      ),
    );
  }

  /// _opening is the statement being downloaded (one at a time).
  String? _opening;

  /// _openStatement downloads a statement's PDF and offers it to save, share or print.
  Future<void> _openStatement(Map<String, dynamic> s) async {
    final String id = asString(s['id']);
    if (id.isEmpty || _opening != null) {
      return;
    }
    setState(() => _opening = id);
    try {
      final List<int> bytes = await ref.read(apiProvider).getBytes('/v1/pilot/invoices/${Uri.encodeComponent(id)}/pdf');
      final String number = asString(s['number']).replaceAll(RegExp(r'[^A-Za-z0-9_-]'), '-');
      await ref.read(pdfOpenerProvider).open(Uint8List.fromList(bytes), name: '${number.isEmpty ? 'statement' : number}.pdf');
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
    } on Object {
      if (mounted) {
        showHlToast(context, tr('Could not open the statement. Try again.'), error: true);
      }
    } finally {
      if (mounted) {
        setState(() => _opening = null);
      }
    }
  }

  /// _pocket is the cash held, the cash to hand over by store, and past deposits.
  List<Widget> _pocket(HlThemeData t, Map<String, dynamic> c) {
    final int held = asInt(c['held_paise']);
    final int limit = asInt(c['limit_paise']);
    final List<Map<String, dynamic>> toDeposit = asMapList(c['to_deposit']);
    final List<Map<String, dynamic>> deposits = asMapList(c['deposits']);
    return <Widget>[
      StatCard(
        label: tr('Cash you hold'),
        value: formatRupees(held),
        note: limit > 0 ? tr('Limit {amount}', {'amount': formatRupees(limit)}) : null,
        icon: FluentIcons.wallet_24_regular,
        progress: limit > 0 ? held / limit : null,
        highlight: asBool(c['limit_reached']),
      ),
      if (asBool(c['limit_reached']))
        Padding(
          padding: EdgeInsets.only(top: t.space.sm),
          child: Text(tr('At the limit, no cash orders are offered to you. Hand the cash to the stores below.'), style: t.type.caption.copyWith(color: t.colors.danger)),
        ),
      if (toDeposit.isNotEmpty) ...<Widget>[
        SizedBox(height: t.space.xl),
        Text(tr('Hand over cash'), style: t.type.heading),
        for (final Map<String, dynamic> d in toDeposit)
          Padding(
            padding: EdgeInsets.only(top: t.space.sm),
            child: HlCard(
              child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
                Row(children: <Widget>[
                  Expanded(child: Text(asString(d['store_name']), style: t.type.label)),
                  Text(formatRupees(asInt(d['amount_paise'])), style: t.type.price),
                ]),
                Text(tr('From {n} orders. The store confirms when it counts the cash.', {'n': asInt(d['orders'])}), style: t.type.caption),
                SizedBox(height: t.space.md),
                SlideToConfirm(
                  label: tr('I handed over {amount}', {'amount': formatRupees(asInt(d['amount_paise']))}),
                  busy: _working == asString(d['store_id']),
                  onConfirmed: () => _act(
                    asString(d['store_id']),
                    () => ref.read(apiProvider).post('/v1/pilot/cash/deposits', body: <String, dynamic>{'store_id': asString(d['store_id'])}),
                    tr('Recorded. The store will confirm it.'),
                  ),
                ),
              ]),
            ),
          ),
      ],
      if (deposits.isNotEmpty) ...<Widget>[
        SizedBox(height: t.space.xl),
        Text(tr('Deposits'), style: t.type.heading),
        for (final Map<String, dynamic> d in deposits.take(20))
          Padding(
            padding: EdgeInsets.only(top: t.space.sm),
            child: HlCard(
              child: Row(children: <Widget>[
                Expanded(
                  child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                    Text(tr('{amount} to {store}', {'amount': formatRupees(asInt(d['amount_paise'])), 'store': asString(d['store_name'])}), style: t.type.label),
                    Text(whenText(d['created_at']), style: t.type.caption),
                  ]),
                ),
                StatusPill(
                  text: switch (asString(d['status'])) { 'confirmed' => tr('Confirmed'), 'disputed' => tr('Disputed'), _ => tr('Waiting') },
                  colour: switch (asString(d['status'])) { 'confirmed' => t.colors.success, 'disputed' => t.colors.danger, _ => t.colors.warning },
                ),
              ]),
            ),
          ),
      ],
    ];
  }

  /// _due is money owed to the pilot directly (delivery fee or tip paid at the door, or by a store).
  Widget _due(HlThemeData t, Map<String, dynamic> d) {
    final String id = asString(d['id']);
    final int amount = asInt(d['amount_paise']);
    return Padding(
      padding: EdgeInsets.only(top: t.space.sm),
      child: HlCard(
        child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          Row(children: <Widget>[
            Expanded(child: Text(tr('Order #{code} · {why}', {'code': asString(d['order_code']), 'why': dueWords(asString(d['reason']))}), style: t.type.label)),
            Text(formatRupees(amount), style: t.type.price),
          ]),
          SizedBox(height: t.space.md),
          SlideToConfirm(
            label: tr('I received {amount}', {'amount': formatRupees(amount)}),
            busy: _working == id,
            onConfirmed: () => _act(id, () => ref.read(apiProvider).post('/v1/pilot/direct-dues/${Uri.encodeComponent(id)}/received'), tr('Marked as received.')),
          ),
        ]),
      ),
    );
  }
}

/// dueWords says why a direct due is owed to the pilot.
String dueWords(String reason) => switch (reason) {
      'free_delivery' => tr('Delivery fee from the store'),
      'trip_back' => tr('Ride back to the store'),
      'cancelled_ride' => tr('Ride for a cancelled order'),
      'return_pickup' => tr('Return pickup'),
      'rto' => tr('Parcel back to the sender'),
      'refused_at_door' => tr('Order refused at the door'),
      _ => tr('Delivery fee and tip'),
    };

/// statementWords names a statement.
String statementWords(String kind) => switch (kind) {
      'platform_service' || 'platform_fees' => tr('HyperLocall fees'),
      'credit_note' => tr('Credit note'),
      'credits_usage' => tr('Tokens used'),
      _ => tr('Statement'),
    };
