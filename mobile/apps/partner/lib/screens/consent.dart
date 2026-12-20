// Owner consent: money decisions a manager may draft but only the owner may start (ads, store-funded
// promotions, joining a platform deal or a festival campaign) need a one-time code sent to the
// owner's Telegram. ownerConsent asks for the code and returns the single-use token the server wants in
// the X-Consent-Token header. ConsentsScreen lists every approval the owner gave.

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:hl_kit/hl_kit.dart';

import '../router.dart';
import '../state.dart';
import '../ui.dart';

/// consentHeader is the header the consent token travels in.
const String consentHeader = 'X-Consent-Token';

/// consentWords names an approval kind for people.
String consentWords(String action) => switch (action) {
      'ads_campaign' => tr('Ad campaign'),
      'promotion' => tr('Shop-paid promotion'),
      'promotion_opt_in' => tr('Joined a HyperLocall deal'),
      'coupon_opt_in' => tr('Joined a HyperLocall coupon'),
      'free_delivery' => tr('Turned on free delivery'),
      'campaign_join' => tr('Joined a festival campaign'),
      _ => action,
    };

/// ownerConsent sends a code to the owner's phone for [action] on [subjectId] ("" for something new)
/// and asks for it; returns the consent token, or null when cancelled or refused.
Future<String?> ownerConsent(BuildContext context, WidgetRef ref, {required String action, String subjectId = ''}) async {
  final Map<String, dynamic> me = ref.read(meProvider).value ?? <String, dynamic>{};
  if (!isOwner(me)) {
    showHlToast(context, tr('Only the owner can approve this. Save it as a draft and ask the owner.'), error: true);
    return null;
  }
  try {
    await ref.read(apiProvider).post('/v1/partner/consents/otp', body: <String, dynamic>{'action': action, 'subject_id': subjectId});
  } on ApiError catch (e) {
    // The owner's number is not connected to Telegram any more: open the bot; the code follows there.
    final String link = telegramLinkOf(e);
    if (link.isEmpty) {
      if (context.mounted) {
        showHlToast(context, e.message, error: true);
      }
      return null;
    }
    await openExternal(link);
  }
  if (!context.mounted) {
    return null;
  }
  return showHlSheet<String>(context, builder: (BuildContext c) => _ConsentSheet(action: action, subjectId: subjectId));
}

/// _ConsentSheet asks for the code and trades it for the token.
class _ConsentSheet extends ConsumerStatefulWidget {
  /// Creates the sheet.
  const _ConsentSheet({required this.action, required this.subjectId});

  /// action and subjectId are what the owner approves.
  final String action, subjectId;

  @override
  ConsumerState<_ConsentSheet> createState() => _ConsentSheetState();
}

/// _ConsentSheetState holds the typed code.
class _ConsentSheetState extends ConsumerState<_ConsentSheet> {
  /// _code is the typed code.
  final TextEditingController _code = TextEditingController();

  /// _working is true while the code is checked.
  bool _working = false;

  @override
  void dispose() {
    _code.dispose();
    super.dispose();
  }

  /// _verify trades the code for the token and closes the sheet with it.
  Future<void> _verify() async {
    setState(() => _working = true);
    try {
      final Map<String, dynamic> out = await ref.read(apiProvider).post('/v1/partner/consents/verify',
          body: <String, dynamic>{'action': widget.action, 'subject_id': widget.subjectId, 'code': _code.text.trim()});
      if (mounted) {
        Navigator.of(context).pop(asString(out['consent_otp_token']));
      }
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
        setState(() => _working = false);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
      const Center(child: MascotView(pose: MascotPose.otpVerification, size: 96, motion: MascotMotion.popIn)),
      SizedBox(height: t.space.sm),
      Text(tr('Owner approval'), style: t.type.heading, textAlign: TextAlign.center),
      SizedBox(height: t.space.xs),
      Text(tr('We sent a code to the owner\'s phone to approve: {what}.', {'what': consentWords(widget.action)}), style: t.type.body, textAlign: TextAlign.center),
      SizedBox(height: t.space.md),
      TextBox(key: const ValueKey<String>('consent-code'), controller: _code, label: tr('Code from Telegram'), example: '123456', keyboard: TextInputType.number, max: 8),
      SizedBox(height: t.space.md),
      PrimaryPill(
        key: const ValueKey<String>('consent-verify'),
        label: tr('Approve'),
        phase: _working ? ButtonPhase.loading : ButtonPhase.idle,
        onPressed: _working ? null : _verify,
      ),
    ]);
  }
}

/// ConsentsScreen lists the owner's approvals, newest first.
class ConsentsScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const ConsentsScreen({super.key});

  @override
  ConsumerState<ConsentsScreen> createState() => _ConsentsScreenState();
}

/// _ConsentsScreenState loads the ledger.
class _ConsentsScreenState extends ConsumerState<ConsentsScreen> {
  /// _load is the ledger request.
  late Future<List<Map<String, dynamic>>> _load = _fetch();

  /// _fetch reads the ledger.
  Future<List<Map<String, dynamic>>> _fetch() => ref.read(apiProvider).getList('/v1/partner/consents', 'entries');

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return HlPage(
      title: tr('Owner approvals'),
      mascot: MascotPose.kycVerified,
      onBack: () => goBack(context, 'consents'),
      body: HlLoaded<List<Map<String, dynamic>>>(
        future: _load,
        onRetry: () => setState(() { _load = _fetch(); }),
        builder: (BuildContext c, List<Map<String, dynamic>> list) {
          if (list.isEmpty) {
            return StateMessage(lottieKey: 'all.empty_search', title: tr('No approvals yet.'), body: tr('When the owner approves an ad or a deal with a code, it shows here.'));
          }
          return ListView(padding: EdgeInsets.fromLTRB(t.space.lg, t.space.md, t.space.lg, t.space.xxl), children: <Widget>[
            for (final Map<String, dynamic> e in list)
              Padding(
                padding: EdgeInsets.only(bottom: t.space.sm),
                child: HlCard(
                  child: Row(children: <Widget>[
                    Icon(FluentIcons.shield_checkmark_24_regular, color: t.colors.success),
                    SizedBox(width: t.space.md),
                    Expanded(
                      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                        Text(consentWords(asString(e['action'])), style: t.type.label),
                        Text('${_eventWords(asString(e['event']))} · ${whenText(e['at'])}', style: t.type.caption),
                      ]),
                    ),
                  ]),
                ),
              ),
          ]);
        },
      ),
    );
  }
}

/// _eventWords names a ledger step.
String _eventWords(String event) => switch (event) {
      'otp_sent' => tr('Code sent'),
      'granted' => tr('Approved'),
      _ => event,
    };
