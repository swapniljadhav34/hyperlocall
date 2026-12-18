// Healthcare (Medicines) in the Docs shell: the quick actions on the pharmacy page, the customer's
// prescriptions (upload with an explicit, unticked consent; list; who opened each; erase), the
// prescription step at checkout, and the pharmacist's check on the order. Prescriptions are
// DPDP-isolated on the server (own schema and key, every read logged); here they are never saved on
// the phone, never named in notifications, and their pages are hidden from screenshots and the app
// switcher (SecureScreen).

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import '../state.dart';
import '../ui/common.dart';
import 'printing.dart';

/// rxLabels are the short "for whom" labels a prescription may carry (stored in English).
const List<String> rxLabels = <String>['Self', 'Mother', 'Father', 'Child', 'Other'];

/// rxLabelWords shows a stored label in the chosen language.
String rxLabelWords(String label) => switch (label) {
      'Self' => tr('Self'),
      'Mother' => tr('Mother'),
      'Father' => tr('Father'),
      'Child' => tr('Child'),
      'Other' => tr('Someone else'),
      _ => label,
    };

/// RxList is the customer's prescriptions and whether health-data consent was given.
class RxList {
  /// Creates the list.
  const RxList({required this.items, required this.consentGranted, required this.purposeText});

  /// items are the prescriptions, newest first (erased ones only say so).
  final List<Map<String, dynamic>> items;

  /// consentGranted is the customer's current answer to the health-data consent.
  final bool consentGranted;

  /// purposeText is the server's consent wording (an admin setting; Lawyer).
  final String purposeText;

  /// usable are the prescriptions that can still be attached to an order.
  List<Map<String, dynamic>> get usable => items.where((Map<String, dynamic> p) => p['erased_at'] == null).toList();
}

/// prescriptionsProvider reads the customer's prescriptions (never cached on the phone).
final FutureProvider<RxList> prescriptionsProvider = FutureProvider<RxList>((Ref ref) async {
  final HlServices s = ref.watch(servicesProvider);
  await s.ensureAccess();
  final Map<String, dynamic> out = await s.api.get('/v1/me/prescriptions');
  return RxList(items: asMapList(out['prescriptions']), consentGranted: asBool(out['consent_granted']), purposeText: asString(out['purpose_text']));
});

/// rxTitle names a prescription in a list.
String rxTitle(Map<String, dynamic> p) {
  final String label = asString(p['patient_label']);
  return label.isEmpty ? tr('Prescription') : tr('Prescription for {who}', {'who': rxLabelWords(label)});
}

/// uploadPrescription runs the upload sheet and returns the new prescription's id (null if the
/// customer stopped). Consent is asked with an unticked box the first time and recorded on the
/// server before the file is sent.
Future<String?> uploadPrescription(BuildContext context, WidgetRef ref) async {
  final RxList list;
  try {
    list = await ref.read(prescriptionsProvider.future);
  } on ApiError catch (e) {
    if (context.mounted) {
      showHlToast(context, e.message, error: true);
    }
    return null;
  }
  if (!context.mounted) {
    return null;
  }
  final String? id = await showHlSheet<String>(context, builder: (BuildContext c) => _UploadSheet(list: list));
  if (id != null) {
    ref.invalidate(prescriptionsProvider);
  }
  return id;
}

/// _UploadSheet chooses who it is for, asks consent, picks the file and shows the upload ring.
class _UploadSheet extends ConsumerStatefulWidget {
  /// Creates the sheet.
  const _UploadSheet({required this.list});

  /// list carries the consent state and wording.
  final RxList list;

  @override
  ConsumerState<_UploadSheet> createState() => _UploadSheetState();
}

/// _UploadSheetState holds the choices and the upload.
class _UploadSheetState extends ConsumerState<_UploadSheet> {
  /// _label is who the prescription is for.
  String _label = 'Self';

  /// _agreed is the consent box (never ticked for the customer).
  bool _agreed = false;

  /// _state is the ring's state (null before a file is chosen).
  ScanState? _state;

  /// _pickAndSend records consent (first time), picks a file and uploads it.
  Future<void> _pickAndSend() async {
    final HlApi api = ref.read(apiProvider);
    final List<PickedPrintFile> picked = await ref.read(printFilePickerProvider).pick();
    if (picked.isEmpty || !mounted) {
      return;
    }
    setState(() => _state = ScanState.uploading);
    try {
      if (!widget.list.consentGranted) {
        await api.post('/v1/me/consents', body: <String, dynamic>{'purpose': 'health_data', 'granted': true});
      }
      final Map<String, dynamic> out =
          await api.postForm('/v1/me/prescriptions', fields: <String, String>{'patient_label': _label}, bytes: picked.first.bytes, filename: picked.first.name);
      if (!mounted) {
        return;
      }
      setState(() => _state = ScanState.waiting);
      await Future<void>.delayed(const Duration(milliseconds: 700));
      if (mounted) {
        Navigator.of(context).pop(asString(asMap(out['prescription'])['id']));
      }
    } on ApiError catch (e) {
      if (mounted) {
        setState(() => _state = null);
        showHlToast(context, e.message, error: true);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final bool needsConsent = !widget.list.consentGranted;
    return SecureScreen(
      child: SingleChildScrollView(
        padding: EdgeInsets.all(t.space.xl),
        child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          Text(tr('Upload a prescription'), style: t.type.title),
          SizedBox(height: t.space.md),
          if (_state != null)
            Center(child: ScanRing(state: _state!))
          else ...<Widget>[
            Text(tr('Who is it for?'), style: t.type.label),
            SizedBox(height: t.space.sm),
            Wrap(spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
              for (final String l in rxLabels) HlChip(label: rxLabelWords(l), selected: _label == l, onTap: () => setState(() => _label = l)),
            ]),
            if (needsConsent) ...<Widget>[
              SizedBox(height: t.space.md),
              CheckboxListTile.adaptive(
                key: const ValueKey<String>('rx-consent'),
                contentPadding: EdgeInsets.zero,
                controlAffinity: ListTileControlAffinity.leading,
                value: _agreed,
                onChanged: (bool? v) => setState(() => _agreed = v ?? false),
                title: Text(widget.list.purposeText, style: t.type.caption),
              ),
            ],
            SizedBox(height: t.space.sm),
            EncryptionNote(text: tr('Encrypted. Only the pharmacist of the store you order from opens it, and every opening is shown to you.')),
            SizedBox(height: t.space.lg),
            PrimaryPill(
              label: tr('Choose photo or PDF'),
              icon: FluentIcons.arrow_upload_24_regular,
              disabledReason: needsConsent && !_agreed ? tr('Tick the box to agree first') : null,
              onPressed: needsConsent && !_agreed ? null : _pickAndSend,
            ),
          ],
        ]),
      ),
    );
  }
}

/// PrescriptionsScreen lists the customer's prescriptions with two equal actions each: who opened
/// it, and erase.
class PrescriptionsScreen extends ConsumerWidget {
  /// Creates the page.
  const PrescriptionsScreen({super.key});

  /// _erase asks once, then erases the file (an open order may still need it: the server says so).
  Future<void> _erase(BuildContext context, WidgetRef ref, Map<String, dynamic> p) async {
    final bool? yes = await showHlSheet<bool>(context, builder: (BuildContext c) {
      final HlThemeData t = c.hl;
      return Padding(
        padding: EdgeInsets.all(t.space.xl),
        child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          Text(tr('Erase this prescription?'), style: t.type.title),
          SizedBox(height: t.space.sm),
          Text(tr('The file is wiped. Orders that used it keep only a note that it existed.'), style: t.type.body),
          SizedBox(height: t.space.lg),
          // Keeping and erasing are equal choices.
          Row(children: <Widget>[
            Expanded(child: SecondaryButton(label: tr('Keep it'), onPressed: () => Navigator.of(c).pop(false))),
            SizedBox(width: t.space.sm),
            Expanded(child: SecondaryButton(label: tr('Erase'), danger: true, onPressed: () => Navigator.of(c).pop(true))),
          ]),
        ]),
      );
    });
    if (yes != true) {
      return;
    }
    try {
      await ref.read(apiProvider).delete('/v1/me/prescriptions/${Uri.encodeComponent(asString(p['id']))}');
      ref.invalidate(prescriptionsProvider);
    } on ApiError catch (e) {
      if (context.mounted) {
        showHlToast(context, e.message, error: true);
      }
    }
  }

  /// _whoOpened shows the access log: every opening, by whom and why.
  Future<void> _whoOpened(BuildContext context, WidgetRef ref, Map<String, dynamic> p) async {
    final Future<List<Map<String, dynamic>>> reads =
        ref.read(apiProvider).getList('/v1/me/prescriptions/${Uri.encodeComponent(asString(p['id']))}/access-log', 'reads');
    await showHlSheet<void>(context, builder: (BuildContext c) {
      final HlThemeData t = c.hl;
      return Padding(
        padding: EdgeInsets.all(t.space.xl),
        child: HlLoaded<List<Map<String, dynamic>>>(
          future: reads,
          onRetry: () {},
          builder: (BuildContext c, List<Map<String, dynamic>> rows) => Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
            Text(tr('Who opened it'), style: t.type.title),
            SizedBox(height: t.space.md),
            if (rows.isEmpty) Text(tr('Nobody has opened it yet.'), style: t.type.body),
            for (final Map<String, dynamic> r in rows)
              Padding(
                padding: EdgeInsets.only(bottom: t.space.sm),
                child: Text('${whenText(r['at'] ?? r['created_at'])} · ${asString(r['actor_type'])} · ${asString(r['reason'])}', style: t.type.caption),
              ),
          ]),
        ),
      );
    });
  }

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final HlThemeData t = context.hl;
    final AsyncValue<RxList> list = ref.watch(prescriptionsProvider);
    return SecureScreen(
      child: PageFrame(
        title: tr('My prescriptions'),
        routeName: 'prescriptions',
        serviceKey: 'healthcare',
        bottom: PrimaryPill(label: tr('Upload a prescription'), icon: FluentIcons.arrow_upload_24_regular, onPressed: () => uploadPrescription(context, ref)),
        body: list.when(
          data: (RxList l) => l.items.isEmpty
              ? Center(child: StateMessage(lottieKey: 'all.empty_search', title: tr('No prescriptions yet.'), body: tr('Upload one when a medicine needs it.')))
              : ListView.separated(
                  padding: EdgeInsets.fromLTRB(t.space.lg, 0, t.space.lg, t.space.xxl),
                  // The first row is the Studio banner; it collapses when empty.
                  itemCount: l.items.length + 1,
                  separatorBuilder: (_, _) => SizedBox(height: t.space.sm),
                  itemBuilder: (BuildContext c, int i) {
                    if (i == 0) {
                      return const SlotView(slotKey: 'slot:services:top_banner', slotContext: <String, dynamic>{'service_key': 'healthcare'});
                    }
                    final Map<String, dynamic> p = l.items[i - 1];
                    final bool erased = p['erased_at'] != null;
                    return DocumentTile(
                      title: rxTitle(p),
                      subtitle: erased ? tr('Erased') : whenText(p['created_at']),
                      icon: FluentIcons.pill_24_regular,
                      actions: erased
                          ? const <Widget>[]
                          : <Widget>[
                              SecondaryButton(label: tr('Who opened it'), compact: true, onPressed: () => _whoOpened(context, ref, p)),
                              SecondaryButton(label: tr('Erase'), compact: true, onPressed: () => _erase(context, ref, p)),
                            ],
                    );
                  },
                ),
          loading: () => const ListSkeleton(),
          error: (Object e, _) => ErrorMessage(error: e, onRetry: () => ref.invalidate(prescriptionsProvider)),
        ),
      ),
    );
  }
}

/// HealthQuickActions are the round actions on the pharmacy page: upload a prescription, see them,
/// and reorder from past orders. (No doctor consults: deferred.)
class HealthQuickActions extends ConsumerWidget {
  /// Creates the row.
  const HealthQuickActions({super.key, required this.colour});

  /// colour is the Healthcare accent.
  final Color colour;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final HlThemeData t = context.hl;
    Widget action(IconData icon, String label, VoidCallback onTap) => Expanded(
          child: Pressable(
            onTap: onTap,
            semanticLabel: label,
            child: Column(children: <Widget>[
              Container(
                width: 64,
                height: 64,
                decoration: BoxDecoration(color: t.colors.surface, shape: BoxShape.circle, boxShadow: t.softShadow),
                child: Icon(icon, color: colour),
              ),
              SizedBox(height: t.space.xs),
              Text(label, textAlign: TextAlign.center, maxLines: 2, style: t.type.caption),
            ]),
          ),
        );
    return Container(
      key: const ValueKey<String>('health-actions'),
      padding: EdgeInsets.symmetric(vertical: t.space.lg, horizontal: t.space.sm),
      decoration: BoxDecoration(color: t.colors.tint(colour, 0.22), borderRadius: BorderRadius.circular(t.radius.lg)),
      child: Row(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
        action(FluentIcons.scan_text_24_regular, tr('Upload prescription'), () => uploadPrescription(context, ref)),
        action(FluentIcons.folder_person_24_regular, tr('My prescriptions'), () => context.push('/prescriptions')),
        action(FluentIcons.arrow_counterclockwise_24_regular, tr('Reorder'), () => context.push('/orders')),
      ]),
    );
  }
}

/// RxNeededChip is the teal "Needs prescription" chip on a medicine.
class RxNeededChip extends StatelessWidget {
  /// Creates the chip.
  const RxNeededChip({super.key});

  @override
  Widget build(BuildContext context) => StatusPill(key: const ValueKey<String>('rx-needed'), text: tr('Needs prescription'), colour: context.hl.colors.tab('healthcare', ''), icon: FluentIcons.receipt_24_regular);
}

/// PrescriptionStep is the checkout card for medicines that need a prescription: choose one of the
/// customer's own, or upload one. The order cannot be placed without it; the pharmacist checks it
/// before packing.
class PrescriptionStep extends ConsumerWidget {
  /// Creates the step.
  const PrescriptionStep({super.key, required this.chosenId, required this.onChosen});

  /// chosenId is the chosen prescription (null = none yet).
  final String? chosenId;

  /// onChosen receives the chosen prescription.
  final ValueChanged<String> onChosen;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final HlThemeData t = context.hl;
    final AsyncValue<RxList> list = ref.watch(prescriptionsProvider);
    return HlCard(
      key: const ValueKey<String>('rx-step'),
      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
        Row(children: <Widget>[
          const RxNeededChip(),
          const Spacer(),
        ]),
        SizedBox(height: t.space.sm),
        Text(tr('Some medicines need a prescription. The store\'s pharmacist checks it before packing.'), style: t.type.caption.copyWith(color: t.colors.ink2)),
        SizedBox(height: t.space.sm),
        ...list.when(
          data: (RxList l) => <Widget>[
            for (final Map<String, dynamic> p in l.usable)
              Padding(
                padding: EdgeInsets.only(bottom: t.space.xs),
                child: Pressable(
                  onTap: () => onChosen(asString(p['id'])),
                  semanticLabel: rxTitle(p),
                  child: Row(children: <Widget>[
                    Icon(chosenId == asString(p['id']) ? FluentIcons.radio_button_24_filled : FluentIcons.radio_button_24_regular,
                        color: chosenId == asString(p['id']) ? t.colors.accent : t.colors.muted),
                    SizedBox(width: t.space.sm),
                    Expanded(
                      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                        Text(rxTitle(p), style: t.type.label),
                        Text(whenText(p['created_at']), style: t.type.caption),
                      ]),
                    ),
                  ]),
                ),
              ),
          ],
          loading: () => <Widget>[const SkeletonBox(height: 44)],
          error: (Object e, _) => <Widget>[Text(errorText(e), style: t.type.caption)],
        ),
        SecondaryButton(
          label: tr('Upload a prescription'),
          icon: FluentIcons.arrow_upload_24_regular,
          onPressed: () async {
            final String? id = await uploadPrescription(context, ref);
            if (id != null) {
              onChosen(id);
            }
          },
        ),
      ]),
    );
  }
}

/// RxStatusCard is the pharmacist's check on an order (shown only when the order carries one).
class RxStatusCard extends StatelessWidget {
  /// Creates the card for [status]: pending, approved or rejected.
  const RxStatusCard({super.key, required this.status});

  /// status is the order's prescription_status.
  final String status;

  @override
  Widget build(BuildContext context) {
    final ScanState s = switch (status) {
      'approved' => ScanState.verified,
      'rejected' => ScanState.refused,
      _ => ScanState.waiting,
    };
    final HlThemeData t = context.hl;
    return HlCard(
      key: const ValueKey<String>('rx-status'),
      child: Row(children: <Widget>[
        ScanRing(state: s, size: 64, showLabel: false),
        SizedBox(width: t.space.md),
        Expanded(
          child: Text(
            switch (s) {
              ScanState.verified => tr('The pharmacist checked your prescription. The store is packing your order.'),
              ScanState.refused => tr('The pharmacist could not accept the prescription. The store will cancel the medicines and tell you why.'),
              _ => tr('Pharmacist is checking your prescription. Packing starts once it is checked.'),
            },
            style: t.type.body,
          ),
        ),
      ]),
    );
  }
}
