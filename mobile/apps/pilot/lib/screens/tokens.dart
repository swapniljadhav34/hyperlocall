// Dispatch tokens on Money: the balance, what is held for jobs being carried, what is free, what one
// delivered job uses (return pickups use none), and a UPI top-up. The pilot types the amount (nothing
// is suggested or preselected); tokens count only after the bank or finance confirms the payment.
// This is the only place the app sends an amount: everything else (cash, dues) is worked out by the
// server.

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:hl_kit/hl_kit.dart';

import '../state.dart';

/// TokensSection is the tokens block on the Money tab.
class TokensSection extends ConsumerWidget {
  /// Creates the block.
  const TokensSection({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final HlThemeData t = context.hl;
    final AsyncValue<Map<String, dynamic>> credits = ref.watch(creditsProvider);
    return credits.when(
      loading: () => const SkeletonBox(height: 120),
      error: (Object e, _) => HlErrorMessage(error: e, onRetry: () => ref.invalidate(creditsProvider)),
      data: (Map<String, dynamic> c) {
        final int fee = asInt(c['fee_per_job_paise']);
        final List<Map<String, dynamic>> topups = asMapList(c['topups']);
        return Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          Text(tr('Tokens'), style: t.type.heading),
          SizedBox(height: t.space.sm),
          StatCard(
            label: tr('Free tokens'),
            value: formatRupees(asInt(c['free_paise'])),
            note: asInt(c['held_paise']) > 0 ? tr('{amount} held for orders you carry', {'amount': formatRupees(asInt(c['held_paise']))}) : null,
            icon: FluentIcons.coin_multiple_24_regular,
            highlight: asBool(c['low']),
          ),
          SizedBox(height: t.space.xs),
          Text(
            fee > 0
                ? tr('Each delivered order uses {amount}. It is held when you accept and freed if the order is cancelled. Returns use none.', {'amount': formatRupees(fee)})
                : tr('Orders use no tokens right now.'),
            style: t.type.caption,
          ),
          SizedBox(height: t.space.sm),
          SecondaryButton(
            key: const ValueKey<String>('top-up'),
            label: tr('Top up tokens'),
            icon: FluentIcons.payment_24_regular,
            onPressed: () => showHlSheet<void>(context, builder: (BuildContext s) => _TopUpSheet(credits: c)),
          ),
          for (final Map<String, dynamic> p in topups.take(5))
            Padding(
              padding: EdgeInsets.only(top: t.space.sm),
              child: HlCard(
                child: Row(children: <Widget>[
                  Expanded(
                    child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                      Text(formatRupees(asInt(p['amount_paise'])), style: t.type.label),
                      Text(tr('Ref {ref} · {when}', {'ref': asString(p['reference']), 'when': whenText(p['created_at'])}), style: t.type.caption),
                    ]),
                  ),
                  StatusPill(
                    text: switch (asString(p['status'])) { 'credited' => tr('Added'), 'expired' => tr('Not paid'), _ => tr('Waiting') },
                    colour: switch (asString(p['status'])) { 'credited' => t.colors.success, 'expired' => t.colors.danger, _ => t.colors.warning },
                  ),
                ]),
              ),
            ),
        ]);
      },
    );
  }
}

/// _TopUpSheet starts a UPI top-up for the amount the pilot types.
class _TopUpSheet extends ConsumerStatefulWidget {
  /// Creates the sheet.
  const _TopUpSheet({required this.credits});

  /// credits carry the top-up limits.
  final Map<String, dynamic> credits;

  @override
  ConsumerState<_TopUpSheet> createState() => _TopUpSheetState();
}

/// _TopUpSheetState holds the amount.
class _TopUpSheetState extends ConsumerState<_TopUpSheet> {
  /// _rupees is the typed amount in whole rupees.
  final TextEditingController _rupees = TextEditingController();

  /// _working is true while the payment is made.
  bool _working = false;

  @override
  void dispose() {
    _rupees.dispose();
    super.dispose();
  }

  /// _pay asks the server for a fixed-amount UPI link and opens the UPI app.
  Future<void> _pay() async {
    final int paise = (int.tryParse(_rupees.text.trim()) ?? 0) * 100;
    final int min = asInt(widget.credits['topup_min_paise']);
    final int max = asInt(widget.credits['topup_max_paise']);
    if (paise < min || (max > 0 && paise > max)) {
      showHlToast(context, tr('Choose between {min} and {max}.', {'min': formatRupees(min), 'max': formatRupees(max)}), error: true);
      return;
    }
    setState(() => _working = true);
    try {
      final Map<String, dynamic> out = await ref.read(apiProvider).post('/v1/pilot/credits/topup', body: <String, dynamic>{'amount_paise': paise});
      ref.invalidate(creditsProvider);
      final String link = asString(out['upi_link']);
      if (link.isNotEmpty) {
        await openExternal(link);
      }
      if (mounted) {
        showHlToast(context, tr('Tokens are added once the payment is confirmed.'));
        Navigator.of(context).pop();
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
      padding: EdgeInsets.fromLTRB(t.space.xl, t.space.xl, t.space.xl, t.space.xl + MediaQuery.viewInsetsOf(context).bottom),
      child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
        Text(tr('Top up tokens'), style: t.type.title),
        SizedBox(height: t.space.sm),
        Text(
          tr('Pay HyperLocall by UPI. Between {min} and {max}.', {
            'min': formatRupees(asInt(widget.credits['topup_min_paise'])),
            'max': formatRupees(asInt(widget.credits['topup_max_paise'])),
          }),
          style: t.type.body,
        ),
        SizedBox(height: t.space.md),
        HlField(controller: _rupees, hint: tr('Amount in rupees'), keyboard: TextInputType.number, formatters: <TextInputFormatter>[FilteringTextInputFormatter.digitsOnly], maxLength: 7, example: '200', note: tr('You pay HyperLocall this. Each delivered order uses tokens.')),
        SizedBox(height: t.space.lg),
        PrimaryPill(label: tr('Pay by UPI'), icon: FluentIcons.building_bank_24_regular, phase: _working ? ButtonPhase.loading : ButtonPhase.idle, onPressed: _working ? null : _pay),
      ]),
    );
  }
}
