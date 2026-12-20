// Me: the pilot's profile (vehicle, tier, rating, trips, accident cover when there is one), the UPI
// ID earnings are paid to (changed only with a fresh code sent to the pilot's phone), the UPI ID
// customers pay the pilot with, shift slots (cancel is as easy as booking), language, appearance and
// sign-out.

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import '../router.dart';
import '../shell.dart';
import '../state.dart';
import 'start.dart';

/// MeScreen is the Me tab.
class MeScreen extends ConsumerWidget {
  /// Creates the tab.
  const MeScreen({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final HlThemeData t = context.hl;
    final HlServices s = ref.read(servicesProvider);
    final Map<String, dynamic>? me = ref.watch(meProvider).value;
    final Map<String, dynamic> p = pilotOf(me);
    final List<Map<String, dynamic>> docs = asMapList(me?['documents']);
    final String photo = asString(docs.where((Map<String, dynamic> d) => asString(d['kind']) == 'photo').map((Map<String, dynamic> d) => d['status']).firstOrNull, 'missing');
    final String vehicle = asString(p['vehicle_class']);
    final String cover = asString(p['accident_cover_until']);
    final String payoutHint = asString(p['payout_vpa_hint']);
    return Scaffold(
      body: ListView(padding: EdgeInsets.only(bottom: dockClearance(context)), children: <Widget>[
          HlTabHeader(title: tr('Me'), subtitle: asString(p['name']), mascot: MascotPose.wavingHello),
          Padding(
            padding: EdgeInsets.fromLTRB(t.space.lg, t.space.lg, t.space.lg, 0),
            child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
        SizedBox(height: t.space.lg),
        HlCard(
          colour: t.colors.surface,
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
            Row(children: <Widget>[
              IconBadge(icon: FluentIcons.person_24_regular, colour: t.colors.accent, size: 44),
              SizedBox(width: t.space.md),
              Expanded(
                child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                  Text(asString(p['name'], tr('Pilot')), style: t.type.heading.copyWith(color: t.colors.ink)),
                  Text(vehicleWords(vehicle), style: t.type.caption.copyWith(color: t.colors.ink.withValues(alpha: 0.7))),
                ]),
              ),
              if (asString(p['tier']) == 'pro') StatusPill(text: 'PRO', colour: t.colors.accent),
            ]),
            SizedBox(height: t.space.sm),
            StatusPill(
              text: switch (photo) {
                'verified' => tr('Photo checked'),
                'submitted' => tr('Photo waiting for review'),
                'rejected' => tr('Photo not accepted'),
                _ => tr('Photo not added'),
              },
              colour: photo == 'verified' ? t.colors.success : t.colors.warning,
            ),
          ]),
        ),
        SizedBox(height: t.space.md),
        BentoGrid(children: <Widget>[
          StatCard(label: tr('Rating'), value: asInt(p['rating_avg_x100']) == 0 ? '—' : formatRating(asInt(p['rating_avg_x100'])), icon: FluentIcons.star_24_filled),
          StatCard(label: tr('Trips delivered'), value: '${asInt(p['delivered_trips'])}', icon: FluentIcons.arrow_routing_24_regular),
        ]),
        if (cover.isNotEmpty) ...<Widget>[
          SizedBox(height: t.space.md),
          HlCard(
            child: Row(children: <Widget>[
              Icon(FluentIcons.shield_checkmark_24_regular, color: t.colors.success),
              SizedBox(width: t.space.md),
              Expanded(child: Text(tr('Accident cover until {date}', {'date': cover}), style: t.type.label)),
            ]),
          ),
        ],
        if (docs.isNotEmpty) ...<Widget>[
          SizedBox(height: t.space.xl),
          Text(tr('My documents'), style: t.type.heading),
          for (final Map<String, dynamic> d in docs) PilotDocumentTile(doc: d),
        ],
        SizedBox(height: t.space.xl),
        Text(tr('Payments'), style: t.type.heading),
        SizedBox(height: t.space.sm),
        HlCard(
          onTap: () => showHlSheet<void>(context, builder: (BuildContext c) => const _PayoutSheet()),
          semanticLabel: tr('Change the UPI ID your earnings are paid to'),
          child: Row(children: <Widget>[
            Icon(FluentIcons.building_bank_24_regular, color: t.colors.ink2),
            SizedBox(width: t.space.md),
            Expanded(
              child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                Text(tr('Earnings paid to'), style: t.type.label),
                Text(payoutHint.isEmpty ? tr('Not set yet') : payoutHint, style: t.type.caption),
              ]),
            ),
            Icon(FluentIcons.chevron_right_24_regular, color: t.colors.muted),
          ]),
        ),
        SizedBox(height: t.space.sm),
        HlCard(
          onTap: () => showHlSheet<void>(context, builder: (BuildContext c) => const _CollectSheet()),
          semanticLabel: tr('Set the UPI ID customers pay you with'),
          child: Row(children: <Widget>[
            Icon(FluentIcons.qr_code_24_regular, color: t.colors.ink2),
            SizedBox(width: t.space.md),
            Expanded(
              child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                Text(tr('Customers pay you at'), style: t.type.label),
                Text(tr('Your UPI ID for delivery fees paid at the door'), style: t.type.caption),
              ]),
            ),
            Icon(FluentIcons.chevron_right_24_regular, color: t.colors.muted),
          ]),
        ),
        SizedBox(height: t.space.xl),
        Text(tr('Work'), style: t.type.heading),
        SizedBox(height: t.space.sm),
        HlCard(
          onTap: () => context.push('/shifts'),
          semanticLabel: tr('Shift slots'),
          child: Row(children: <Widget>[
            Icon(FluentIcons.calendar_24_regular, color: t.colors.ink2),
            SizedBox(width: t.space.md),
            Expanded(child: Text(tr('Shift slots'), style: t.type.label)),
            Icon(FluentIcons.chevron_right_24_regular, color: t.colors.muted),
          ]),
        ),
        SizedBox(height: t.space.sm),
        HlCard(
          onTap: () => context.push('/routes'),
          semanticLabel: tr('My routes'),
          child: Row(children: <Widget>[
            Icon(FluentIcons.arrow_routing_24_regular, color: t.colors.ink2),
            SizedBox(width: t.space.md),
            Expanded(child: Text(tr('My routes'), style: t.type.label)),
            Icon(FluentIcons.chevron_right_24_regular, color: t.colors.muted),
          ]),
        ),
        SizedBox(height: t.space.xl),
        Text(tr('Language'), style: t.type.heading),
        SizedBox(height: t.space.sm),
        LanguagePicker(strings: s.strings),
        SizedBox(height: t.space.xl),
        Text(tr('Appearance'), style: t.type.heading),
        SizedBox(height: t.space.sm),
        ListenableBuilder(
          listenable: s.theme,
          builder: (BuildContext c, _) => SegmentTabs(
            labels: <String>[tr('Phone setting'), tr('Day'), tr('Night')],
            index: <ThemeMode>[ThemeMode.system, ThemeMode.light, ThemeMode.dark].indexOf(s.theme.mode),
            onChanged: (int i) => s.theme.setMode(<ThemeMode>[ThemeMode.system, ThemeMode.light, ThemeMode.dark][i]),
          ),
        ),
        SizedBox(height: t.space.xl),
        SecondaryButton(
          label: tr('Sign out'),
          icon: FluentIcons.sign_out_24_regular,
          onPressed: () async {
            await ref.read(sharerProvider).stop();
            await s.signOut();
            if (context.mounted) {
              context.go('/signin');
            }
          },
        ),
      ]),
          ),
        ]),
    );
  }
}

/// _PayoutSheet changes the payout UPI ID: a code goes to the pilot's Telegram first.
class _PayoutSheet extends ConsumerStatefulWidget {
  /// Creates the sheet.
  const _PayoutSheet();

  @override
  ConsumerState<_PayoutSheet> createState() => _PayoutSheetState();
}

/// _PayoutSheetState holds the two fields and the step.
class _PayoutSheetState extends ConsumerState<_PayoutSheet> {
  /// _vpa is the new UPI ID.
  final TextEditingController _vpa = TextEditingController();

  /// _code is the code sent to the pilot's Telegram.
  final TextEditingController _code = TextEditingController();

  /// _sent is true once the code was sent.
  bool _sent = false;

  /// _working is true while a call runs.
  bool _working = false;

  @override
  void dispose() {
    _vpa.dispose();
    _code.dispose();
    super.dispose();
  }

  /// _step sends the code, or saves the UPI ID with the code.
  Future<void> _step() async {
    setState(() => _working = true);
    try {
      if (!_sent) {
        try {
          await ref.read(apiProvider).post('/v1/pilot/payout-upi/code');
        } on ApiError catch (e) {
          // This number is not connected to Telegram any more: open the bot; the code follows there.
          final String link = telegramLinkOf(e);
          if (link.isEmpty) {
            rethrow;
          }
          await openExternal(link);
        }
        if (mounted) {
          setState(() => _sent = true);
          showHlToast(context, tr('Your code comes on Telegram.'));
        }
      } else {
        await ref.read(apiProvider).put('/v1/pilot/payout-upi', body: <String, dynamic>{'vpa': _vpa.text.trim(), 'code': _code.text.trim()});
        ref.invalidate(meProvider);
        if (mounted) {
          showHlToast(context, tr('Payout UPI ID saved.'));
          Navigator.of(context).pop();
        }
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
        Text(tr('Where your earnings go'), style: t.type.title),
        SizedBox(height: t.space.sm),
        Text(tr('For your safety, a new payout UPI ID needs a code sent to your phone.'), style: t.type.body),
        SizedBox(height: t.space.md),
        HlField(controller: _vpa, hint: tr('UPI ID, like name@bank'), keyboard: TextInputType.emailAddress, maxLength: 100, example: 'ravi@okaxis', note: tr('HyperLocall pays your earnings to this UPI ID.')),
        if (_sent) ...<Widget>[
          SizedBox(height: t.space.sm),
          HlField(controller: _code, hint: tr('Code from Telegram'), keyboard: TextInputType.number, formatters: <TextInputFormatter>[FilteringTextInputFormatter.digitsOnly], maxLength: 8),
        ],
        SizedBox(height: t.space.lg),
        PrimaryPill(label: _sent ? tr('Save') : tr('Send code'), phase: _working ? ButtonPhase.loading : ButtonPhase.idle, onPressed: _working ? null : _step),
      ]),
    );
  }
}

/// _CollectSheet sets the UPI ID customers pay the pilot with (empty removes it: customers then pay
/// in cash).
class _CollectSheet extends ConsumerStatefulWidget {
  /// Creates the sheet.
  const _CollectSheet();

  @override
  ConsumerState<_CollectSheet> createState() => _CollectSheetState();
}

/// _CollectSheetState holds the field.
class _CollectSheetState extends ConsumerState<_CollectSheet> {
  /// _vpa is the UPI ID.
  final TextEditingController _vpa = TextEditingController();

  /// _working is true while saving.
  bool _working = false;

  @override
  void dispose() {
    _vpa.dispose();
    super.dispose();
  }

  /// _save stores the UPI ID.
  Future<void> _save() async {
    setState(() => _working = true);
    try {
      await ref.read(apiProvider).put('/v1/pilot/collect-upi', body: <String, dynamic>{'upi_id': _vpa.text.trim()});
      if (mounted) {
        showHlToast(context, _vpa.text.trim().isEmpty ? tr('Removed. Customers pay you in cash.') : tr('Saved. Customers see it only while you carry their order.'));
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
        Text(tr('How customers pay you'), style: t.type.title),
        SizedBox(height: t.space.sm),
        Text(tr('Some orders let customers pay the delivery fee and tip to you directly. Leave it empty to take cash only.'), style: t.type.body),
        SizedBox(height: t.space.md),
        HlField(controller: _vpa, hint: tr('UPI ID, like name@bank'), keyboard: TextInputType.emailAddress, maxLength: 100, example: 'ravi@okaxis', note: tr('Customers pay you directly to this UPI ID.')),
        SizedBox(height: t.space.lg),
        PrimaryPill(label: tr('Save'), phase: _working ? ButtonPhase.loading : ButtonPhase.idle, onPressed: _working ? null : _save),
      ]),
    );
  }
}

/// ShiftsScreen lists the next week's shift slots in the pilot's home zone.
class ShiftsScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const ShiftsScreen({super.key});

  @override
  ConsumerState<ShiftsScreen> createState() => _ShiftsScreenState();
}

/// _ShiftsScreenState books and cancels slots.
class _ShiftsScreenState extends ConsumerState<ShiftsScreen> {
  /// _load is the slot list request.
  late Future<List<Map<String, dynamic>>> _load = _fetch();

  /// _working is the slot an action runs for.
  int? _working;

  /// _fetch reads the slots.
  Future<List<Map<String, dynamic>>> _fetch() => ref.read(apiProvider).getList('/v1/pilot/shift-slots', 'slots');

  /// _toggle books a free slot or cancels a booked one.
  Future<void> _toggle(int id, bool mine) async {
    setState(() => _working = id);
    try {
      final String path = '/v1/pilot/shift-slots/$id/book';
      if (mine) {
        await ref.read(apiProvider).delete(path);
      } else {
        await ref.read(apiProvider).post(path);
      }
      if (mounted) {
        showHlToast(context, mine ? tr('Booking cancelled.') : tr('Slot booked.'));
        setState(() {
          _load = _fetch();
        });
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
    return HlPage(
      title: tr('Shift slots'),
      onBack: () => goBack(context, 'shifts'),
      body: HlLoaded<List<Map<String, dynamic>>>(
        future: _load,
        onRetry: () => setState(() {
          _load = _fetch();
        }),
        builder: (BuildContext c, List<Map<String, dynamic>> slots) => slots.isEmpty
            ? Center(child: StateMessage(lottieKey: 'all.empty_search', title: tr('No slots this week.'), body: tr('Slots appear once your home zone has them.')))
            : ListView(padding: EdgeInsets.all(t.space.lg), children: <Widget>[
                for (final Map<String, dynamic> s in slots) _slot(t, s),
              ]),
      ),
    );
  }

  /// _slot is one slot with its book or cancel button.
  Widget _slot(HlThemeData t, Map<String, dynamic> s) {
    final int id = asInt(s['id']);
    final bool mine = asBool(s['mine']);
    final int left = asInt(s['capacity']) - asInt(s['booked']);
    final DateTime? from = parseTime(s['starts_at']);
    final DateTime? to = parseTime(s['ends_at']);
    return Padding(
      padding: EdgeInsets.only(bottom: t.space.sm),
      child: HlCard(
        child: Row(children: <Widget>[
          Expanded(
            child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
              Text(from == null ? '' : '${formatDate(from)}, ${formatTime(from)}${to == null ? '' : ' – ${formatTime(to)}'}', style: t.type.label),
              Text(mine ? tr('Booked by you') : tr('{n} places left', {'n': left}), style: t.type.caption),
            ]),
          ),
          if (mine)
            SecondaryButton(label: tr('Cancel'), compact: true, onPressed: _working == id ? null : () => _toggle(id, true))
          else
            SecondaryButton(label: tr('Book'), compact: true, onPressed: _working == id || left <= 0 ? null : () => _toggle(id, false)),
        ]),
      ),
    );
  }
}
