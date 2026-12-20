// Profile (opened from the home header): the profile card, quick links to orders, HL Coins and
// the wishlist, then saved addresses, refunds, subscriptions, notifications, privacy (consents,
// data download, account deletion — no guilt, as easy as signing up), language and sign-out.

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import '../router.dart';
import '../state.dart';
import '../ui/common.dart';
import '../ui/files.dart';

/// consentWords names each optional consent purpose the person can change.
Map<String, String> get consentWords => <String, String>{
  'location': tr('Use my location to find shops near me'),
  'notifications': tr('Order updates as notifications'),
  'whatsapp': tr('Order updates on WhatsApp'),
  'marketing': tr('Offers and news'),
};

/// AccountScreen is the profile page.
class AccountScreen extends ConsumerStatefulWidget {
  /// Creates the tab.
  const AccountScreen({super.key});

  @override
  ConsumerState<AccountScreen> createState() => _AccountScreenState();
}

/// _AccountScreenState loads the profile.
class _AccountScreenState extends ConsumerState<AccountScreen> {
  /// _me is the profile request.
  late final Future<Map<String, dynamic>> _me = _fetch();

  /// _fetch reads the profile.
  Future<Map<String, dynamic>> _fetch() async => asMap((await ref.read(apiProvider).get('/v1/me'))['profile']);

  /// _signOut ends the session on this phone.
  Future<void> _signOut() async {
    await ref.read(servicesProvider).signOut();
    ref.invalidate(myOrdersProvider);
    if (mounted) {
      context.go('/signin');
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final HlColors c = t.colors;
    final HlServices s = ref.read(servicesProvider);
    // row is one link in a group.
    Widget row(IconData icon, String title, String path) => Semantics(
          button: true,
          label: title,
          child: InkWell(
            onTap: () => context.push(path),
            child: Padding(
              padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 13),
              child: Row(children: <Widget>[
                Container(
                  width: 34,
                  height: 34,
                  decoration: BoxDecoration(color: HlBrand.lavender, borderRadius: BorderRadius.circular(10)),
                  child: Icon(icon, size: 19, color: HlBrand.violet),
                ),
                const SizedBox(width: 12),
                Expanded(child: Text(title, style: TextStyle(color: c.ink, fontSize: 14.5, fontWeight: FontWeight.w600))),
                Icon(FluentIcons.chevron_right_24_regular, color: c.muted, size: 20),
              ]),
            ),
          ),
        );
    // group is a titled white block of rows.
    Widget group(String title, List<Widget> rows) => Padding(
          padding: const EdgeInsets.only(top: 14),
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
            Padding(padding: const EdgeInsets.fromLTRB(4, 0, 4, 6), child: Text(title, style: TextStyle(color: c.muted, fontSize: 12.5, fontWeight: FontWeight.w800, letterSpacing: 0.3))),
            Container(
              decoration: BoxDecoration(color: c.surface, borderRadius: BorderRadius.circular(16), border: Border.all(color: c.hairline)),
              child: Column(children: <Widget>[
                for (int i = 0; i < rows.length; i++) ...<Widget>[if (i > 0) Divider(height: 1, indent: 60, color: c.hairline), rows[i]],
              ]),
            ),
          ]),
        );
    // tile is one of the three quick links under the profile card.
    Widget tile(IconData icon, String title, String path) => Expanded(
          child: Semantics(
            button: true,
            label: title,
            child: Pressable(
              onTap: () => context.push(path),
              child: Container(
                padding: const EdgeInsets.symmetric(vertical: 14),
                decoration: BoxDecoration(
                  color: c.surface,
                  borderRadius: BorderRadius.circular(16),
                  boxShadow: <BoxShadow>[BoxShadow(color: HlBrand.indigo.withValues(alpha: 0.12), blurRadius: 14, offset: const Offset(0, 5))],
                ),
                child: Column(children: <Widget>[
                  Icon(icon, color: HlBrand.violet, size: 24),
                  const SizedBox(height: 6),
                  Text(title, textAlign: TextAlign.center, maxLines: 2, style: TextStyle(color: c.ink, fontSize: 12.5, fontWeight: FontWeight.w700)),
                ]),
              ),
            ),
          ),
        );
    final double top = MediaQuery.paddingOf(context).top;
    return Scaffold(
      backgroundColor: c.canvas,
      body: ListView(padding: EdgeInsets.only(bottom: MediaQuery.paddingOf(context).bottom + 28), children: <Widget>[
        // The brand header with the person's name, curving into the page; the quick tiles overlap it.
        FutureBuilder<Map<String, dynamic>>(
          future: _me,
          builder: (BuildContext ctx, AsyncSnapshot<Map<String, dynamic>> snap) {
            final Map<String, dynamic> me = snap.data ?? <String, dynamic>{};
            final String phone = asString(me['phone']);
            return Container(
              padding: EdgeInsets.fromLTRB(6, top + 4, 14, 46),
              decoration: const BoxDecoration(
                gradient: LinearGradient(begin: Alignment.topLeft, end: Alignment.bottomRight, colors: HlBrand.header),
                borderRadius: BorderRadius.vertical(bottom: Radius.circular(28)),
              ),
              child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                Row(children: <Widget>[
                  HlIconButton(icon: FluentIcons.arrow_left_24_regular, label: tr('Back'), dark: true, onPressed: () => goBack(context, 'account')),
                  const SizedBox(width: 4),
                  Text(tr('Profile'), style: const TextStyle(color: Colors.white, fontSize: 18, fontWeight: FontWeight.w800)),
                ]),
                Padding(
                  padding: const EdgeInsets.only(left: 12),
                  child: Row(children: <Widget>[
                    Expanded(
                      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                        Text(asString(me['name']).isEmpty ? tr('Welcome') : asString(me['name']),
                            style: const TextStyle(color: Colors.white, fontSize: 24, fontWeight: FontWeight.w900, letterSpacing: -0.4)),
                        // Only the last four digits are shown on screen.
                        if (phone.length >= 4)
                          Text(tr('Phone ending {last4}', {'last4': phone.substring(phone.length - 4)}), style: TextStyle(color: Colors.white.withValues(alpha: 0.78), fontSize: 13)),
                      ]),
                    ),
                    const MascotView(pose: MascotPose.myAccount, size: 92, motion: MascotMotion.wave),
                  ]),
                ),
              ]),
            );
          },
        ),
        Transform.translate(
          offset: const Offset(0, -34),
          child: Padding(
            padding: const EdgeInsets.symmetric(horizontal: 14),
            child: Row(children: <Widget>[
              tile(FluentIcons.receipt_bag_24_regular, tr('Your orders'), '/orders'),
              const SizedBox(width: 10),
              tile(FluentIcons.coin_multiple_24_regular, tr('HL Coins'), '/coins'),
              const SizedBox(width: 10),
              tile(FluentIcons.chat_help_24_regular, tr('Need help?'), '/support'),
            ]),
          ),
        ),
        Padding(
          padding: const EdgeInsets.fromLTRB(14, 0, 14, 0),
          child: Transform.translate(
            offset: const Offset(0, -22),
            child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
              // Refer and earn, in the brand colours (the Studio banner below carries any promotion).
              Pressable(
                onTap: () => context.push('/refer'),
                child: Container(
                  padding: const EdgeInsets.fromLTRB(16, 10, 6, 10),
                  decoration: BoxDecoration(gradient: const LinearGradient(colors: HlBrand.cta), borderRadius: BorderRadius.circular(18)),
                  child: Row(children: <Widget>[
                    Expanded(
                      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                        Text(tr('Invite friends, earn coins'), style: const TextStyle(color: Colors.white, fontSize: 16.5, fontWeight: FontWeight.w900)),
                        const SizedBox(height: 2),
                        Text(tr('Share your code. You both get coins.'), style: TextStyle(color: Colors.white.withValues(alpha: 0.82), fontSize: 12.5)),
                      ]),
                    ),
                    const MascotView(pose: MascotPose.referEarn, size: 72, motion: MascotMotion.still),
                  ]),
                ),
              ),
              const SlotView(slotKey: 'slot:account:top_banner', padding: EdgeInsets.only(top: 12)),
              group(tr('YOUR INFORMATION'), <Widget>[
                row(FluentIcons.location_24_regular, tr('Saved addresses'), '/addresses'),
                row(FluentIcons.heart_24_regular, tr('Wishlist'), '/wishlist'),
                row(FluentIcons.currency_dollar_rupee_24_regular, tr('Refunds and store vouchers'), '/refunds'),
                // Prescriptions only while Healthcare is shown here (a switched-off service leaves no row).
                if (ref.watch(experienceProvider).data?.has('healthcare') ?? false) row(FluentIcons.folder_person_24_regular, tr('My prescriptions'), '/prescriptions'),
                row(FluentIcons.calendar_sync_24_regular, tr('Subscriptions'), '/subscriptions'),
                row(FluentIcons.alert_badge_24_regular, tr('Price and stock alerts'), '/alerts'),
                row(FluentIcons.vehicle_bicycle_24_regular, tr('Pay your rider'), '/rider-dues'),
              ]),
              group(tr('SAFETY AND SECURITY'), <Widget>[
                row(FluentIcons.person_alert_24_regular, tr('SOS contacts'), '/safety'),
                row(FluentIcons.phone_laptop_24_regular, tr('Logged-in devices'), '/devices'),
                row(FluentIcons.shield_24_regular, tr('Privacy and your data'), '/privacy'),
              ]),
              group(tr('OTHER INFORMATION'), <Widget>[
                row(FluentIcons.chat_help_24_regular, tr('Help and support'), '/support'),
                row(FluentIcons.gift_24_regular, tr('Refer and earn'), '/refer'),
                row(FluentIcons.tag_24_regular, tr('Offers near you'), '/offers'),
                row(FluentIcons.alert_24_regular, tr('Notifications'), '/notifications'),
              ]),
              Padding(padding: const EdgeInsets.fromLTRB(4, 18, 4, 8), child: Text(tr('LANGUAGE'), style: TextStyle(color: c.muted, fontSize: 12.5, fontWeight: FontWeight.w800, letterSpacing: 0.3))),
              LanguagePicker(strings: s.strings, repo: s.experience),
              const SizedBox(height: 22),
              SecondaryButton(label: tr('Sign out'), icon: FluentIcons.sign_out_24_regular, onPressed: _signOut),
              const SizedBox(height: 12),
              Center(child: Text('HyperLocall ${s.config.appVersion}', style: t.type.caption)),
            ]),
          ),
        ),
      ]),
    );
  }
}

/// CoinsScreen shows the HL Coins balance and history.
class CoinsScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const CoinsScreen({super.key});

  @override
  ConsumerState<CoinsScreen> createState() => _CoinsScreenState();
}

/// _CoinsScreenState loads the balance.
class _CoinsScreenState extends ConsumerState<CoinsScreen> {
  /// _load is the request.
  late Future<Map<String, dynamic>> _load = ref.read(apiProvider).get('/v1/me/coins');

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return PageFrame(
      title: tr('HL Coins'),
      routeName: 'coins',
      body: Loaded<Map<String, dynamic>>(
        future: _load,
        onRetry: () => setState(() { _load = ref.read(apiProvider).get('/v1/me/coins'); }),
        builder: (BuildContext c, Map<String, dynamic> out) {
          final int balance = asInt(out['balance_paise']);
          final List<Map<String, dynamic>> history = asMapList(out['history']);
          return ListView(padding: EdgeInsets.all(t.space.lg), children: <Widget>[
            const SlotView(slotKey: 'slot:coins:banner'),
            WalletStack(cards: <WalletCardData>[coinsCard(context, coins: balance ~/ 100, worthPaise: balance)]),
            SizedBox(height: t.space.md),
            Text(asString(out['note']), style: t.type.caption),
            SizedBox(height: t.space.xl),
            Text(tr('History'), style: t.type.heading),
            if (history.isEmpty) Padding(padding: EdgeInsets.only(top: t.space.sm), child: Text(tr('Coins you earn appear here.'), style: t.type.body)),
            for (final Map<String, dynamic> h in history)
              ListTile(
                contentPadding: EdgeInsets.zero,
                title: Text(coinReasonWords(asString(h['reason'])), style: t.type.label),
                subtitle: Text(whenText(h['at']), style: t.type.caption),
                trailing: Text(formatRupees(asInt(h['delta_paise']), showPlus: true),
                    style: t.type.label.copyWith(color: asInt(h['delta_paise']) >= 0 ? t.colors.success : t.colors.ink2)),
              ),
          ]);
        },
      ),
    );
  }
}

/// AddressesScreen lists saved addresses; delete is one tap with a confirm.
class AddressesScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const AddressesScreen({super.key});

  @override
  ConsumerState<AddressesScreen> createState() => _AddressesScreenState();
}

/// _AddressesScreenState loads the list.
class _AddressesScreenState extends ConsumerState<AddressesScreen> {
  /// _load is the request.
  late Future<List<Map<String, dynamic>>> _load = _fetch();

  /// _fetch reads the addresses.
  Future<List<Map<String, dynamic>>> _fetch() => ref.read(apiProvider).getList('/v1/me/addresses', 'addresses');

  /// _delete removes an address after a confirm.
  Future<void> _delete(Map<String, dynamic> a) async {
    final bool? ok = await showHlSheet<bool>(context, builder: (BuildContext c) {
      final HlThemeData t = c.hl;
      return Padding(
        padding: EdgeInsets.all(t.space.xl),
        child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          Text(tr('Delete “{label}”?', {'label': placeLabel(asString(a['label']))}), style: t.type.title),
          SizedBox(height: t.space.lg),
          PrimaryPill(label: tr('Delete'), icon: FluentIcons.delete_24_regular, onPressed: () => Navigator.of(c).pop(true)),
          SizedBox(height: t.space.sm),
          SecondaryButton(label: tr('Keep it'), onPressed: () => Navigator.of(c).pop(false)),
        ]),
      );
    });
    if (ok != true) {
      return;
    }
    try {
      await ref.read(apiProvider).delete('/v1/me/addresses/${Uri.encodeComponent(asString(a['id']))}');
      setState(() { _load = _fetch(); });
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final String? current = ref.watch(placeProvider)?.addressId;
    return PageFrame(
      title: tr('Saved addresses'),
      routeName: 'addresses',
      bottom: PrimaryPill(
        label: tr('Add an address'),
        icon: FluentIcons.add_24_regular,
        onPressed: () async {
          await context.push('/location');
          setState(() { _load = _fetch(); });
        },
      ),
      body: Loaded<List<Map<String, dynamic>>>(
        future: _load,
        onRetry: () => setState(() { _load = _fetch(); }),
        builder: (BuildContext c, List<Map<String, dynamic>> list) => list.isEmpty
            ? Center(child: StateMessage(lottieKey: 'cust.loc.pin_drop', title: tr('No saved addresses yet.')))
            : ListView(padding: EdgeInsets.all(t.space.lg), children: <Widget>[
                for (final Map<String, dynamic> a in list)
                  Padding(
                    padding: EdgeInsets.only(bottom: t.space.sm),
                    child: HlCard(
                      onTap: () => ref.read(placeProvider.notifier).choose(Place.fromAddress(a)),
                      semanticLabel: tr('Deliver to {label}', {'label': placeLabel(asString(a['label']))}),
                      child: Row(children: <Widget>[
                        Icon(asString(a['id']) == current ? FluentIcons.radio_button_24_filled : FluentIcons.radio_button_24_regular,
                            color: asString(a['id']) == current ? t.colors.accent : t.colors.muted),
                        SizedBox(width: t.space.md),
                        Expanded(
                          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                            Text(placeLabel(asString(a['label'], 'Address')), style: t.type.label),
                            Text(<String>[asString(a['line1']), asString(a['line2']), asString(a['city'])].where((String s) => s.isNotEmpty).join(', '),
                                maxLines: 2, overflow: TextOverflow.ellipsis, style: t.type.caption),
                          ]),
                        ),
                        HlIconButton(icon: FluentIcons.delete_24_regular, label: tr('Delete'), filled: false, onPressed: () => _delete(a)),
                      ]),
                    ),
                  ),
              ]),
      ),
    );
  }
}

/// PrivacyScreen holds consents, the data download and account deletion (DPDP Act 2023).
class PrivacyScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const PrivacyScreen({super.key});

  @override
  ConsumerState<PrivacyScreen> createState() => _PrivacyScreenState();
}

/// _PrivacyScreenState loads the consents.
class _PrivacyScreenState extends ConsumerState<PrivacyScreen> {
  /// _load is the consents request.
  late Future<Map<String, dynamic>> _load = ref.read(apiProvider).get('/v1/me/consents');

  /// _me holds the personalisation switch's saved state.
  late final Future<Map<String, dynamic>> _me = ref.read(apiProvider).get('/v1/me');
  bool? _personalise;

  Future<void> _setPersonalise(bool on) async {
    setState(() => _personalise = on);
    try {
      await ref.read(apiProvider).put('/v1/me/personalise', body: <String, dynamic>{'on': on});
    } catch (e) {
      if (mounted) {
        setState(() => _personalise = !on);
        showHlToast(context, errorText(e), error: true);
      }
    }
  }

  /// _granted is the current choice per purpose (changes show at once).
  final Map<String, bool> _granted = <String, bool>{};

  /// _exporting is true while the download is prepared.
  bool _exporting = false;

  /// _set saves one consent.
  Future<void> _set(String purpose, bool granted) async {
    setState(() => _granted[purpose] = granted);
    try {
      await ref.read(apiProvider).post('/v1/me/consents', body: <String, dynamic>{'purpose': purpose, 'granted': granted});
    } on ApiError catch (e) {
      if (mounted) {
        setState(() => _granted[purpose] = !granted);
        showHlToast(context, e.message, error: true);
      }
    }
  }

  /// _export saves the data download (a ZIP the server builds) to the phone's files.
  Future<void> _export() async {
    setState(() => _exporting = true);
    try {
      final String day = DateTime.now().toIso8601String().substring(0, 10);
      await downloadToFiles(context, ref, path: '/v1/me/export', name: 'hyperlocall-my-data-$day.zip', mimeType: 'application/zip');
    } finally {
      if (mounted) {
        setState(() => _exporting = false);
      }
    }
  }

  /// _delete sends a code and deletes the account when the code is entered.
  Future<void> _delete() async {
    final HlApi api = ref.read(apiProvider);
    try {
      await api.post('/v1/me/delete/code');
    } on ApiError catch (e) {
      // This number is not connected to Telegram any more: open the bot; the code follows there.
      final String link = telegramLinkOf(e);
      if (link.isEmpty) {
        if (mounted) {
          showHlToast(context, e.message, error: true);
        }
        return;
      }
      await openExternal(link);
    }
    if (!mounted) {
      return;
    }
    final String? code = await showHlSheet<String>(context, builder: (BuildContext c) => const _DeleteSheet());
    if (code == null) {
      return;
    }
    try {
      await api.post('/v1/me/delete', body: <String, dynamic>{'code': code});
      await ref.read(servicesProvider).signOut();
      if (mounted) {
        context.go('/signin');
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
    return PageFrame(
      title: tr('Privacy and your data'),
      routeName: 'privacy',
      body: Loaded<Map<String, dynamic>>(
        future: _load,
        onRetry: () => setState(() { _load = ref.read(apiProvider).get('/v1/me/consents'); }),
        builder: (BuildContext c, Map<String, dynamic> out) {
          for (final Map<String, dynamic> x in asMapList(out['consents'])) {
            _granted.putIfAbsent(asString(x['purpose']), () => asBool(x['granted']));
          }
          return ListView(padding: EdgeInsets.all(t.space.lg), children: <Widget>[
            Text(tr('You choose what we use. Each switch takes effect at once.'), style: t.type.body),
            SizedBox(height: t.space.md),
            for (final MapEntry<String, String> p in consentWords.entries)
              SwitchListTile.adaptive(
                contentPadding: EdgeInsets.zero,
                value: _granted[p.key] ?? false,
                onChanged: (bool v) => _set(p.key, v),
                title: Text(p.value, style: t.type.label),
              ),
            // Picks for you from what the person browses and buys (off: nothing is kept about them).
            FutureBuilder<Map<String, dynamic>>(
              future: _me,
              builder: (BuildContext _, AsyncSnapshot<Map<String, dynamic>> snap) => SwitchListTile.adaptive(
                contentPadding: EdgeInsets.zero,
                value: _personalise ?? asBool(snap.data?['personalise']),
                onChanged: snap.hasData ? _setPersonalise : null,
                title: Text(tr('Personalised picks'), style: t.type.label),
                subtitle: Text(tr('Use what I browse and buy to suggest products.'), style: t.type.caption),
              ),
            ),
            SizedBox(height: t.space.xl),
            Text(tr('Your data'), style: t.type.heading),
            SizedBox(height: t.space.sm),
            SecondaryButton(label: _exporting ? tr('Preparing…') : tr('Download my data'), icon: FluentIcons.arrow_download_24_regular, onPressed: _exporting ? null : _export),
            SizedBox(height: t.space.sm),
            SecondaryButton(label: tr('Delete my account'), icon: FluentIcons.delete_dismiss_24_regular, danger: true, onPressed: _delete),
            SizedBox(height: t.space.sm),
            Text(tr('Deleting closes your account. Records the law requires us to keep (like tax invoices) are kept only as long as required.'), style: t.type.caption),
          ]);
        },
      ),
    );
  }
}

/// _DeleteSheet asks for the code sent to the phone. Returns the code, or null.
class _DeleteSheet extends StatefulWidget {
  /// Creates the sheet.
  const _DeleteSheet();

  @override
  State<_DeleteSheet> createState() => _DeleteSheetState();
}

/// _DeleteSheetState holds the code.
class _DeleteSheetState extends State<_DeleteSheet> {
  /// _code is the code field.
  final TextEditingController _code = TextEditingController();

  @override
  void dispose() {
    _code.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return Padding(
      padding: EdgeInsets.all(t.space.xl),
      child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
        Text(tr('Delete your account'), style: t.type.title),
        SizedBox(height: t.space.sm),
        Text(tr('We sent a code to your phone. Enter it to confirm.'), style: t.type.body),
        SizedBox(height: t.space.md),
        Container(
          padding: EdgeInsets.symmetric(horizontal: t.space.lg),
          decoration: BoxDecoration(color: t.colors.surface, borderRadius: BorderRadius.circular(t.radius.md), border: Border.all(color: t.colors.hairline)),
          child: TextField(
            controller: _code,
            keyboardType: TextInputType.number,
            autofillHints: const <String>[AutofillHints.oneTimeCode],
            inputFormatters: <TextInputFormatter>[FilteringTextInputFormatter.digitsOnly, LengthLimitingTextInputFormatter(8)],
            style: t.type.heading,
            decoration: InputDecoration(border: InputBorder.none, hintText: tr('Code')),
          ),
        ),
        SizedBox(height: t.space.lg),
        PrimaryPill(label: tr('Delete account'), icon: FluentIcons.delete_dismiss_24_regular, onPressed: () => Navigator.of(context).pop(_code.text.trim())),
        SizedBox(height: t.space.sm),
        SecondaryButton(label: tr('Keep my account'), onPressed: () => Navigator.of(context).pop()),
      ]),
    );
  }
}

/// SubscriptionsScreen lists daily or weekly deliveries with pause, resume and cancel (each one tap).
class SubscriptionsScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const SubscriptionsScreen({super.key});

  @override
  ConsumerState<SubscriptionsScreen> createState() => _SubscriptionsScreenState();
}

/// _SubscriptionsScreenState loads the list.
class _SubscriptionsScreenState extends ConsumerState<SubscriptionsScreen> {
  /// _load is the request (subscriptions and vacations).
  late Future<Map<String, dynamic>> _load = _fetch();

  /// _fetch reads the subscriptions and vacations.
  Future<Map<String, dynamic>> _fetch() => ref.read(apiProvider).get('/v1/subscriptions');

  /// _act pauses, resumes or cancels a subscription.
  Future<void> _act(String id, String action) async {
    try {
      final Map<String, dynamic> out = await ref.read(apiProvider).post('/v1/subscriptions/${Uri.encodeComponent(id)}/$action', body: <String, dynamic>{});
      if (mounted) {
        final String from = asString(out['applies_from']);
        showHlToast(context, from.isEmpty ? tr('Done.') : tr('Done — from {from}.', {'from': from}));
        setState(() { _load = _fetch(); });
      }
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
    }
  }

  static String _day(DateTime d) => '${d.year}-${d.month.toString().padLeft(2, '0')}-${d.day.toString().padLeft(2, '0')}';

  /// _vacation stops every subscription for the days the person is away.
  Future<void> _vacation() async {
    final DateTime now = DateTime.now();
    final DateTimeRange? r = await showDateRangePicker(
      context: context,
      firstDate: now.add(const Duration(days: 1)),
      lastDate: now.add(const Duration(days: 120)),
      helpText: tr('Dates you are away'),
    );
    if (r == null || !mounted) {
      return;
    }
    try {
      await ref.read(apiProvider).post('/v1/subscription-vacations', body: <String, dynamic>{'from': _day(r.start), 'to': _day(r.end)});
      if (mounted) {
        showHlToast(context, tr('No deliveries from {from} to {to}.', {'from': _day(r.start), 'to': _day(r.end)}));
        setState(() { _load = _fetch(); });
      }
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
    }
  }

  Future<void> _endVacation(String id) async {
    try {
      await ref.read(apiProvider).delete('/v1/subscription-vacations/${Uri.encodeComponent(id)}');
      if (mounted) {
        showHlToast(context, tr('Deliveries start again.'));
        setState(() { _load = _fetch(); });
      }
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
    }
  }

  /// _history shows a subscription's recent days: delivered, or why it was skipped.
  Future<void> _history(String id) => showHlSheet<void>(context, builder: (BuildContext c) {
        final HlThemeData t = c.hl;
        return SizedBox(
          height: MediaQuery.sizeOf(c).height * 0.6,
          child: Loaded<Map<String, dynamic>>(
            future: ref.read(apiProvider).get('/v1/subscriptions/${Uri.encodeComponent(id)}/runs'),
            onRetry: () {},
            builder: (BuildContext _, Map<String, dynamic> out) {
              final List<Map<String, dynamic>> runs = asMapList(out['runs']);
              return ListView(padding: const EdgeInsets.all(20), children: <Widget>[
                Text(tr('Delivery history'), style: t.type.title),
                const SizedBox(height: 10),
                if (runs.isEmpty) Text(tr('Your first delivery shows here.'), style: t.type.body),
                for (final Map<String, dynamic> r in runs)
                  ListTile(
                    contentPadding: EdgeInsets.zero,
                    leading: Icon(asString(r['status']) == 'placed' ? FluentIcons.checkmark_circle_24_filled : FluentIcons.subtract_circle_24_regular,
                        color: asString(r['status']) == 'placed' ? t.colors.success : t.colors.muted),
                    title: Text(asString(r['date']), style: t.type.label),
                    subtitle: Text(asString(r['status']) == 'placed' ? tr('Order placed') : (asString(r['reason']).isEmpty ? tr('Skipped') : asString(r['reason'])), style: t.type.caption),
                    onTap: asString(r['order_id']).isEmpty ? null : () => context.push('/order/${asString(r['order_id'])}'),
                  ),
              ]);
            },
          ),
        );
      });

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return PageFrame(
      title: tr('Subscriptions'),
      routeName: 'subscriptions',
      body: Loaded<Map<String, dynamic>>(
        future: _load,
        onRetry: () => setState(() { _load = _fetch(); }),
        builder: (BuildContext c, Map<String, dynamic> out) {
          final List<Map<String, dynamic>> list = asMapList(out['subscriptions']);
          final List<Map<String, dynamic>> away = asMapList(out['vacations']);
          if (list.isEmpty) {
            return Center(child: StateMessage(lottieKey: 'cust.basket.empty', title: tr('No subscriptions.'), body: tr('Milk, bread or papers every morning — from stores that offer it.')));
          }
          return ListView(padding: EdgeInsets.all(t.space.lg), children: <Widget>[
            // Going away: one switch for every subscription.
            HlCard(
              child: Row(children: <Widget>[
                const MascotView(pose: MascotPose.scheduleDelivery, size: 56, motion: MascotMotion.still),
                SizedBox(width: t.space.sm),
                Expanded(
                  child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                    Text(tr('Going away?'), style: t.type.label),
                    Text(tr('Stop all deliveries for some days.'), style: t.type.caption),
                  ]),
                ),
                SecondaryButton(label: tr('Set dates'), compact: true, onPressed: _vacation),
              ]),
            ),
            for (final Map<String, dynamic> v in away)
              Padding(
                padding: EdgeInsets.only(top: t.space.sm),
                child: Row(children: <Widget>[
                  Icon(FluentIcons.airplane_24_regular, color: t.colors.muted, size: 18),
                  SizedBox(width: t.space.xs),
                  Expanded(child: Text(tr('Away {from} to {to}', {'from': asString(v['from']), 'to': asString(v['to'])}), style: t.type.caption)),
                  TextButton(onPressed: () => _endVacation('${v['id']}'), child: Text(tr('End early'))),
                ]),
              ),
            SizedBox(height: t.space.md),
            for (final Map<String, dynamic> s in list)
              Padding(
                padding: EdgeInsets.only(bottom: t.space.md),
                child: HlCard(
                  child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
                    Row(children: <Widget>[
                      Expanded(child: Text('${asInt(s['qty'])} × ${asString(s['item_name'])}', style: t.type.label)),
                      TextButton(onPressed: () => _history(asString(s['id'])), child: Text(tr('History'))),
                    ]),
                    Text('${asString(s['store_name'])} · ${asString(s['frequency'])} · ${paymentWords(asString(s['payment_method']))}', style: t.type.caption),
                    if (asString(s['paused_from']).isNotEmpty)
                      Text(asString(s['resume_on']).isEmpty
                          ? tr('Paused from {from}', {'from': asString(s['paused_from'])})
                          : tr('Paused from {from} until {until}', {'from': asString(s['paused_from']), 'until': asString(s['resume_on'])}), style: t.type.caption),
                    SizedBox(height: t.space.sm),
                    if (asString(s['status']) != 'cancelled')
                      Row(children: <Widget>[
                        Expanded(
                          child: asString(s['paused_from']).isEmpty
                              ? SecondaryButton(label: tr('Pause'), compact: true, onPressed: () => _act(asString(s['id']), 'pause'))
                              : SecondaryButton(label: tr('Resume'), compact: true, onPressed: () => _act(asString(s['id']), 'resume')),
                        ),
                        SizedBox(width: t.space.sm),
                        Expanded(child: SecondaryButton(label: tr('Cancel'), compact: true, danger: true, onPressed: () => _act(asString(s['id']), 'cancel'))),
                      ])
                    else
                      StatusPill(text: tr('Cancelled'), colour: t.colors.muted),
                  ]),
                ),
              ),
          ]);
        },
      ),
    );
  }
}

/// NotificationsScreen is the in-app inbox.
class NotificationsScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const NotificationsScreen({super.key});

  @override
  ConsumerState<NotificationsScreen> createState() => _NotificationsScreenState();
}

/// _NotificationsScreenState loads the inbox and marks it read.
class _NotificationsScreenState extends ConsumerState<NotificationsScreen> {
  /// _load is the request.
  late Future<List<Map<String, dynamic>>> _load = _fetch();

  /// _fetch reads the inbox, then marks everything read.
  Future<List<Map<String, dynamic>>> _fetch() async {
    final HlApi api = ref.read(apiProvider);
    final List<Map<String, dynamic>> list = await api.getList('/v1/notifications', 'notifications');
    if (list.any((Map<String, dynamic> n) => !asBool(n['read']))) {
      try {
        await api.post('/v1/notifications/read', body: <String, dynamic>{'all': true});
      } on ApiError {
        // the dots stay until next time
      }
    }
    return list;
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return PageFrame(
      title: tr('Notifications'),
      routeName: 'notifications',
      body: Loaded<List<Map<String, dynamic>>>(
        future: _load,
        onRetry: () => setState(() { _load = _fetch(); }),
        builder: (BuildContext c, List<Map<String, dynamic>> list) => list.isEmpty
            ? Center(child: StateMessage(lottieKey: 'all.perm_notifications', title: tr('You are all caught up.')))
            : ListView.separated(
                padding: EdgeInsets.all(t.space.lg),
                itemCount: list.length,
                separatorBuilder: (_, _) => Divider(color: t.colors.hairline),
                itemBuilder: (BuildContext c, int i) {
                  final Map<String, dynamic> n = list[i];
                  final String orderId = asString(asMap(n['data'])['order_id']);
                  // Refund notes open the refunds page, where the customer can answer them.
                  final bool refund = asString(n['kind']).startsWith('refund.');
                  return ListTile(
                    contentPadding: EdgeInsets.zero,
                    leading: Icon(asBool(n['read']) ? FluentIcons.alert_24_regular : FluentIcons.alert_on_24_regular,
                        color: asBool(n['read']) ? t.colors.muted : t.colors.accent),
                    title: Text(asString(n['title']), style: t.type.label),
                    subtitle: Text('${asString(n['body'])}\n${whenText(n['created_at'])}', style: t.type.caption),
                    onTap: refund ? () => context.push('/refunds') : (orderId.isEmpty ? null : () => context.push('/order/$orderId')),
                  );
                },
              ),
      ),
    );
  }
}
