// Account (MILESTONE2_DESIGN 4.10): profile, HL Coins wallet, saved addresses, subscriptions,
// notifications, privacy (consents, data download, account deletion — no guilt, as easy as signing
// up), Day/Night and sign-out.

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import '../shell.dart';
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

/// AccountScreen is the Account tab.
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
    final HlServices s = ref.read(servicesProvider);
    // row is one link in the list.
    Widget row(IconData icon, String title, String path) => Padding(
          padding: EdgeInsets.only(bottom: t.space.sm),
          child: HlCard(
            onTap: () => context.push(path),
            semanticLabel: title,
            child: Row(children: <Widget>[
              Icon(icon, color: t.colors.ink2),
              SizedBox(width: t.space.md),
              Expanded(child: Text(title, style: t.type.label)),
              Icon(Icons.chevron_right_rounded, color: t.colors.muted),
            ]),
          ),
        );
    return Scaffold(
      body: ListView(padding: EdgeInsets.fromLTRB(t.space.lg, MediaQuery.paddingOf(context).top + t.space.lg, t.space.lg, dockClearance(context)), children: <Widget>[
        Text(tr('Account'), style: t.type.display),
        SizedBox(height: t.space.lg),
        FutureBuilder<Map<String, dynamic>>(
          future: _me,
          builder: (BuildContext c, AsyncSnapshot<Map<String, dynamic>> snap) {
            final Map<String, dynamic> me = snap.data ?? <String, dynamic>{};
            return HlCard(
              colour: t.colors.studio,
              child: Row(children: <Widget>[
                const BrandMark(size: 48, onDark: true),
                SizedBox(width: t.space.md),
                Expanded(
                  child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                    Text(asString(me['name']).isEmpty ? tr('Welcome') : asString(me['name']), style: t.type.heading.copyWith(color: t.colors.onStudio)),
                    // Only the last four digits are shown on screen.
                    if (asString(me['phone']).length >= 4)
                      Text(tr('Phone ending {last4}', {'last4': asString(me['phone']).substring(asString(me['phone']).length - 4)}),
                          style: t.type.caption.copyWith(color: t.colors.onStudio.withValues(alpha: 0.7))),
                  ]),
                ),
              ]),
            );
          },
        ),
        SizedBox(height: t.space.lg),
        row(Icons.toll_rounded, tr('HL Coins'), '/coins'),
        row(Icons.favorite_border_rounded, tr('Wishlist'), '/wishlist'),
        // Prescriptions only while Healthcare is shown here (a switched-off service leaves no row).
        if (ref.watch(experienceProvider).data?.has('healthcare') ?? false) row(Icons.folder_shared_rounded, tr('My prescriptions'), '/prescriptions'),
        row(Icons.currency_rupee_rounded, tr('Refunds and store vouchers'), '/refunds'),
        row(Icons.location_on_outlined, tr('Saved addresses'), '/addresses'),
        row(Icons.event_repeat_rounded, tr('Subscriptions'), '/subscriptions'),
        row(Icons.notifications_none_rounded, tr('Notifications'), '/notifications'),
        row(Icons.shield_outlined, tr('Privacy and your data'), '/privacy'),
        SizedBox(height: t.space.lg),
        Text(tr('Language'), style: t.type.heading),
        SizedBox(height: t.space.sm),
        LanguagePicker(strings: s.strings, repo: s.experience),
        SizedBox(height: t.space.lg),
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
        SecondaryButton(label: tr('Sign out'), icon: Icons.logout_rounded, onPressed: _signOut),
        SizedBox(height: t.space.md),
        Center(child: Text('HyperLocall ${s.config.appVersion}', style: t.type.caption)),
      ]),
    );
  }
}

/// CoinsScreen is the HL Coins wallet: the card stack and the history.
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
          PrimaryPill(label: tr('Delete'), icon: Icons.delete_outline_rounded, onPressed: () => Navigator.of(c).pop(true)),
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
        icon: Icons.add_rounded,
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
                        Icon(asString(a['id']) == current ? Icons.radio_button_checked_rounded : Icons.radio_button_off_rounded,
                            color: asString(a['id']) == current ? t.colors.accent : t.colors.muted),
                        SizedBox(width: t.space.md),
                        Expanded(
                          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                            Text(placeLabel(asString(a['label'], 'Address')), style: t.type.label),
                            Text(<String>[asString(a['line1']), asString(a['line2']), asString(a['city'])].where((String s) => s.isNotEmpty).join(', '),
                                maxLines: 2, overflow: TextOverflow.ellipsis, style: t.type.caption),
                          ]),
                        ),
                        HlIconButton(icon: Icons.delete_outline_rounded, label: tr('Delete'), filled: false, onPressed: () => _delete(a)),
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
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
      return;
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
            SizedBox(height: t.space.xl),
            Text(tr('Your data'), style: t.type.heading),
            SizedBox(height: t.space.sm),
            SecondaryButton(label: _exporting ? tr('Preparing…') : tr('Download my data'), icon: Icons.download_rounded, onPressed: _exporting ? null : _export),
            SizedBox(height: t.space.sm),
            SecondaryButton(label: tr('Delete my account'), icon: Icons.delete_forever_outlined, danger: true, onPressed: _delete),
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
        PrimaryPill(label: tr('Delete account'), icon: Icons.delete_forever_rounded, onPressed: () => Navigator.of(context).pop(_code.text.trim())),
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
  /// _load is the request.
  late Future<List<Map<String, dynamic>>> _load = _fetch();

  /// _fetch reads the subscriptions.
  Future<List<Map<String, dynamic>>> _fetch() => ref.read(apiProvider).getList('/v1/subscriptions', 'subscriptions');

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

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return PageFrame(
      title: tr('Subscriptions'),
      routeName: 'subscriptions',
      body: Loaded<List<Map<String, dynamic>>>(
        future: _load,
        onRetry: () => setState(() { _load = _fetch(); }),
        builder: (BuildContext c, List<Map<String, dynamic>> list) => list.isEmpty
            ? Center(child: StateMessage(lottieKey: 'cust.basket.empty', title: tr('No subscriptions.'), body: tr('Milk, bread or papers every morning — from stores that offer it.')))
            : ListView(padding: EdgeInsets.all(t.space.lg), children: <Widget>[
                for (final Map<String, dynamic> s in list)
                  Padding(
                    padding: EdgeInsets.only(bottom: t.space.md),
                    child: HlCard(
                      child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
                        Text('${asInt(s['qty'])} × ${asString(s['item_name'])}', style: t.type.label),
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
              ]),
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
                    leading: Icon(asBool(n['read']) ? Icons.notifications_none_rounded : Icons.notifications_active_rounded,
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
