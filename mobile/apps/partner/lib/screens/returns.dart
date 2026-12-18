// Returns: what customers sent back. A large return waits for the store's review (approve or
// reject, equal weight, with a reason for a rejection); the rider brings it back with the store's
// return code; the store inspects it and accepts it (the refund becomes due) or disputes it with a
// note (support decides). Customer photos are read with the store's sign-in and only for its own
// returns.

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import '../router.dart';
import '../state.dart';
import '../ui.dart';

/// returnWords names a return's state for the store.
String returnWords(String s) => switch (s) {
      'needs_review' => tr('Needs your review'),
      'approved' => tr('Rider will collect it'),
      'picked_up' => tr('On its way back to you'),
      'at_store' => tr('Back with you — check it'),
      'accepted' => tr('Accepted'),
      'refunded' => tr('Refunded'),
      'disputed' => tr('With support'),
      'rejected' => tr('Rejected'),
      'cancelled' => tr('Cancelled'),
      _ => s.replaceAll('_', ' '),
    };

/// openReturnStatuses are returns that still need the store.
const Set<String> openReturnStatuses = <String>{'needs_review', 'picked_up', 'at_store'};

/// ReturnsScreen lists the store's returns, open ones first.
class ReturnsScreen extends ConsumerWidget {
  /// Creates the page.
  const ReturnsScreen({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final HlThemeData t = context.hl;
    return HlPage(
      title: tr('Returns'),
      onBack: () => goBack(context, 'returns'),
      body: RefreshIndicator(
        onRefresh: () => ref.refresh(returnsProvider.future),
        child: HlLoaded<List<Map<String, dynamic>>>(
          future: ref.watch(returnsProvider.future),
          onRetry: () => ref.invalidate(returnsProvider),
          builder: (BuildContext c, List<Map<String, dynamic>> all) {
            final List<Map<String, dynamic>> list = <Map<String, dynamic>>[
              ...all.where((Map<String, dynamic> r) => openReturnStatuses.contains(asString(r['status']))),
              ...all.where((Map<String, dynamic> r) => !openReturnStatuses.contains(asString(r['status']))),
            ];
            if (list.isEmpty) {
              return ListView(children: <Widget>[StateMessage(lottieKey: 'cust.basket.empty', title: tr('No returns.'), body: tr('Returns customers ask for appear here.'))]);
            }
            return ListView(padding: EdgeInsets.fromLTRB(t.space.lg, 0, t.space.lg, t.space.xxl), children: <Widget>[
              for (final Map<String, dynamic> r in list) ReturnCard(ret: r),
            ]);
          },
        ),
      ),
    );
  }
}

/// ReturnCard is one return with its photos, items and the store's next step.
class ReturnCard extends ConsumerStatefulWidget {
  /// Creates the card.
  const ReturnCard({super.key, required this.ret});

  /// ret is the server's return row.
  final Map<String, dynamic> ret;

  @override
  ConsumerState<ReturnCard> createState() => _ReturnCardState();
}

/// _ReturnCardState runs the decisions.
class _ReturnCardState extends ConsumerState<ReturnCard> {
  /// _busy is true while a decision is sent.
  bool _busy = false;

  /// _code is the return code shown to give the rider (read on demand).
  String? _code;

  /// _id is the return's id.
  String get _id => asString(widget.ret['id']);

  /// _decide sends review or inspect; a "no" needs a note.
  Future<void> _decide(String step, bool approve) async {
    String note = '';
    if (!approve) {
      final String? typed = await showHlSheet<String>(context, builder: (BuildContext c) => _NoteSheet(
            title: step == 'review' ? tr('Why are you rejecting this return?') : tr('What is wrong with the returned item?'),
            hint: step == 'review' ? tr('The customer sees this.') : tr('Support sees this with the photos and decides.'),
          ));
      if (typed == null || typed.trim().isEmpty) {
        return;
      }
      note = typed.trim();
    }
    setState(() => _busy = true);
    try {
      await ref.read(apiProvider).post('/v1/partner/returns/${Uri.encodeComponent(_id)}/$step', body: <String, dynamic>{'approve': approve, 'note': note});
      ref.invalidate(returnsProvider);
      ref.invalidate(refundsProvider);
      if (mounted) {
        showHlToast(context, approve ? (step == 'review' ? tr('Approved. A rider will collect it.') : tr('Accepted. Pay the refund within its deadline.')) : tr('Sent.'));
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

  /// _showCode reads the return code for the rider bringing it back.
  Future<void> _showCode() async {
    try {
      final Map<String, dynamic> out = await ref.read(apiProvider).get('/v1/partner/returns/${Uri.encodeComponent(_id)}/handover-code');
      if (mounted) {
        setState(() => _code = asString(out['return_code']));
      }
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final Map<String, dynamic> r = widget.ret;
    final String status = asString(r['status']);
    final List<String> photos = (r['photo_ids'] as List<dynamic>? ?? <dynamic>[]).map((dynamic e) => '$e').toList();
    return Padding(
      padding: EdgeInsets.only(bottom: t.space.md),
      child: HlCard(
        key: ValueKey<String>('return-$_id'),
        child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          InkWell(
            onTap: () => context.push('/order/${asString(r['order_id'])}'),
            child: Text(tr('Order #{code}', {'code': asString(r['order_code'])}), style: t.type.heading),
          ),
          // The state sits on its own line: long wording (and Hindi/Marathi) never squeezes the title.
          Align(
            alignment: Alignment.centerLeft,
            child: StatusPill(text: returnWords(status), colour: openReturnStatuses.contains(status) ? t.colors.warning : t.colors.link),
          ),
          Text(whenText(r['created_at']), style: t.type.caption),
          for (final Map<String, dynamic> l in asMapList(r['lines']))
            Text(
              asString(l['serial']).isEmpty ? '${asInt(l['qty'])}× ${asString(l['name'])}' : '${asInt(l['qty'])}× ${asString(l['name'])} · ${tr('Serial {s}', {'s': asString(l['serial'])})}',
              style: t.type.label,
            ),
          if (asString(r['reason']).isNotEmpty) Text(tr('Reason: {r}', {'r': asString(r['reason']).replaceAll('_', ' ')}), style: t.type.caption),
          if (asString(r['note']).isNotEmpty) Text('“${asString(r['note'])}”', style: t.type.body),
          Text(tr('Item value {v} · Refund {r}', {'v': formatRupees(asInt(r['item_value_paise'])), 'r': formatRupees(asInt(r['refund_paise']))}), style: t.type.caption),
          if (r['customer_fault'] == true && asInt(r['pickup_fee_paise']) > 0)
            Text(tr('Customer pays the pickup fee of {fee}.', {'fee': formatRupees(asInt(r['pickup_fee_paise']))}), style: t.type.caption),
          if (photos.isNotEmpty) ...<Widget>[
            SizedBox(height: t.space.sm),
            SizedBox(
              height: 88,
              child: ListView.separated(
                scrollDirection: Axis.horizontal,
                itemCount: photos.length,
                separatorBuilder: (_, _) => SizedBox(width: t.space.sm),
                itemBuilder: (BuildContext c, int i) => ApiPhoto(
                  key: ValueKey<String>('return-photo-${photos[i]}'),
                  path: '/v1/partner/returns/${Uri.encodeComponent(_id)}/photo?photo_id=${Uri.encodeQueryComponent(photos[i])}',
                  label: tr('Customer\'s photo {n}', {'n': i + 1}),
                ),
              ),
            ),
          ],
          if (status == 'needs_review') ...<Widget>[
            SizedBox(height: t.space.md),
            EqualChoices(
              first: SecondaryButton(key: ValueKey<String>('return-reject-$_id'), label: tr('Reject'), compact: true, onPressed: _busy ? null : () => _decide('review', false)),
              second: SecondaryButton(key: ValueKey<String>('return-approve-$_id'), label: tr('Approve'), compact: true, onPressed: _busy ? null : () => _decide('review', true)),
            ),
          ],
          if (status == 'picked_up') ...<Widget>[
            SizedBox(height: t.space.md),
            if (_code == null)
              SecondaryButton(label: tr('Show the return code for the rider'), compact: true, onPressed: _showCode)
            else
              Column(children: <Widget>[
                Text(_code!, key: const ValueKey<String>('return-handover-code'), style: t.type.bigNumber.copyWith(letterSpacing: 8)),
                Text(tr('Give this code to the rider when they hand the item back.'), textAlign: TextAlign.center, style: t.type.caption),
              ]),
          ],
          if (status == 'picked_up' || status == 'at_store') ...<Widget>[
            SizedBox(height: t.space.md),
            Text(tr('Check the item, then:'), style: t.type.label),
            SizedBox(height: t.space.xs),
            EqualChoices(
              first: SecondaryButton(key: ValueKey<String>('return-dispute-$_id'), label: tr('Something is wrong'), compact: true, onPressed: _busy ? null : () => _decide('inspect', false)),
              second: SecondaryButton(key: ValueKey<String>('return-accept-$_id'), label: tr('Item is fine'), compact: true, onPressed: _busy ? null : () => _decide('inspect', true)),
            ),
          ],
        ]),
      ),
    );
  }
}

/// _NoteSheet asks for a short note and returns it.
class _NoteSheet extends StatefulWidget {
  /// Creates the sheet.
  const _NoteSheet({required this.title, required this.hint});

  /// title is the question.
  final String title;

  /// hint says who reads the note.
  final String hint;

  @override
  State<_NoteSheet> createState() => _NoteSheetState();
}

/// _NoteSheetState holds the note.
class _NoteSheetState extends State<_NoteSheet> {
  /// _note is the typed note.
  final TextEditingController _note = TextEditingController();

  @override
  void dispose() {
    _note.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final bool ok = _note.text.trim().length >= 3;
    return Padding(
      padding: EdgeInsets.fromLTRB(t.space.xl, t.space.lg, t.space.xl, t.space.xl + MediaQuery.viewInsetsOf(context).bottom),
      child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
        Text(widget.title, style: t.type.title),
        Text(widget.hint, style: t.type.caption),
        TextBox(key: const ValueKey<String>('note'), controller: _note, label: tr('Note'), max: 300, example: tr('Box was damaged, gave a full refund'), onChanged: (_) => setState(() {})),
        SizedBox(height: t.space.lg),
        PrimaryPill(
          key: const ValueKey<String>('note-send'),
          label: tr('Send'),
          disabledReason: ok ? null : tr('Write a short note'),
          onPressed: ok ? () => Navigator.of(context).pop(_note.text) : null,
        ),
      ]),
    );
  }
}
