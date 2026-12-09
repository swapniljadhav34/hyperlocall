// More: the store's tools hub (money, returns, store settings, staff, licences, other shops), the
// way into its other work — booked services (Pro mode, screens/pro.dart) and scrap pickups
// (screens/scrap.dart) — plus language, appearance and sign-out. Bookings and scrap tiles exist only
// for stores whose visible services include them.

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import '../shell.dart';
import '../state.dart';
import '../ui.dart';
import 'business.dart';

/// MoreScreen is the More tab: every tool for running the shop. Tiles for a service appear only when
/// the store may work in it (an off service has no tile, no empty space, nothing).
class MoreScreen extends ConsumerWidget {
  /// Creates the tab.
  const MoreScreen({super.key});

  /// _switchPlace re-issues the sign-in for another store or business and starts again.
  Future<void> _switchPlace(BuildContext context, WidgetRef ref, Map<String, dynamic> place) async {
    try {
      final Map<String, dynamic> out = await ref.read(apiProvider).post('/v1/partner/switch', body: <String, dynamic>{
        if (asString(place['store_id']).isNotEmpty) 'store_id': asString(place['store_id']) else 'partner_id': asString(place['partner_id']),
      });
      await adoptTokens(ref, out);
      if (context.mounted) {
        context.go('/');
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
    final HlServices s = ref.read(servicesProvider);
    final Map<String, dynamic> me = ref.watch(meProvider).value ?? <String, dynamic>{};
    final List<Map<String, dynamic>> services = ref.watch(myServicesProvider).value ?? <Map<String, dynamic>>[];
    final bool manage = canManage(me);
    final List<Map<String, dynamic>> others = <Map<String, dynamic>>[
      ...asMapList(me['places']).where((Map<String, dynamic> p) => asString(p['store_id']) != asString(me['store_id'])),
      ...asMapList(me['drafts']).where((Map<String, dynamic> p) => asString(p['partner_id']) != asString(me['partner_id'])),
    ];
    final List<Widget> tiles = <Widget>[
      BentoTile(key: const ValueKey<String>('more-sale'), title: tr('Counter sale'), subtitle: tr('Record a shop sale'), icon: Icons.point_of_sale_rounded, colour: t.colors.accent, onTap: () => context.push('/sale')),
      BentoTile(key: const ValueKey<String>('more-money'), title: tr('Money'), subtitle: tr('Tokens, refunds, cash'), icon: Icons.account_balance_wallet_rounded, colour: t.colors.success, onTap: () => context.push('/money')),
      BentoTile(key: const ValueKey<String>('more-returns'), title: tr('Returns'), subtitle: tr('Review and check'), icon: Icons.assignment_return_rounded, colour: t.colors.warning, onTap: () => context.push('/returns')),
      if (worksIn(services, soldAs: 'booking'))
        BentoTile(key: const ValueKey<String>('more-bookings'), title: tr('Bookings'), subtitle: tr('Booked services'), icon: Icons.event_available_rounded, colour: t.colors.link, onTap: () => context.push('/bookings')),
      if (worksIn(services, keys: <String>{'scrap'}))
        BentoTile(key: const ValueKey<String>('more-scrap'), title: tr('Scrap pickups'), subtitle: tr('Weigh and pay'), icon: Icons.recycling_rounded, colour: t.colors.success, onTap: () => context.push('/scrap')),
      if (manage)
        BentoTile(key: const ValueKey<String>('more-store'), title: tr('Store settings'), subtitle: tr('Hours, UPI, holidays'), icon: Icons.storefront_rounded, colour: t.colors.accent, onTap: () => context.push('/store-settings')),
      if (manage) BentoTile(key: const ValueKey<String>('more-staff'), title: tr('Staff'), subtitle: tr('People and shifts'), icon: Icons.groups_rounded, colour: t.colors.link, onTap: () => context.push('/staff')),
      BentoTile(key: const ValueKey<String>('more-licences'), title: tr('Licences'), subtitle: tr('Status and renewals'), icon: Icons.verified_rounded, colour: t.colors.warning, onTap: () => context.push('/licences')),
    ];
    return Scaffold(
      body: ListView(padding: EdgeInsets.fromLTRB(t.space.lg, MediaQuery.paddingOf(context).top + t.space.lg, t.space.lg, dockClearance(context)), children: <Widget>[
        Text(tr('More'), style: t.type.display),
        SizedBox(height: t.space.lg),
        HlCard(
          colour: t.colors.studio,
          child: Row(children: <Widget>[
            const BrandMark(size: 44, onDark: true),
            SizedBox(width: t.space.md),
            Expanded(
              child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                Text(asString(me['store_name'], asString(me['business_name'])), style: t.type.heading.copyWith(color: t.colors.onStudio)),
                Text(tr('Signed in as {role}', {'role': roleWords(asString(me['role'], 'staff'))}), style: t.type.caption.copyWith(color: t.colors.onStudio.withValues(alpha: 0.7))),
                if (services.isNotEmpty)
                  Text(services.map(serviceName).join(' · '), maxLines: 2, overflow: TextOverflow.ellipsis, style: t.type.caption.copyWith(color: t.colors.onStudio.withValues(alpha: 0.7))),
              ]),
            ),
          ]),
        ),
        SizedBox(height: t.space.lg),
        // A fixed tile height grown with the text size, so long words (and Hindi/Marathi) never clip.
        GridView(
          shrinkWrap: true,
          physics: const NeverScrollableScrollPhysics(),
          gridDelegate: SliverGridDelegateWithFixedCrossAxisCount(
            crossAxisCount: 2,
            mainAxisSpacing: t.space.md,
            crossAxisSpacing: t.space.md,
            mainAxisExtent: 172 * MediaQuery.textScalerOf(context).scale(1).clamp(1.0, 1.6),
          ),
          children: tiles,
        ),
        if (others.isNotEmpty) ...<Widget>[
          SizedBox(height: t.space.xl),
          Text(tr('Your other shops'), style: t.type.heading),
          for (final Map<String, dynamic> p in others)
            Padding(
              padding: EdgeInsets.only(top: t.space.sm),
              child: HlCard(
                onTap: () => _switchPlace(context, ref, p),
                child: Row(children: <Widget>[
                  Expanded(child: Text(asString(p['store_name'], asString(p['business_name'])), style: t.type.label)),
                  Text(tr('Switch'), style: t.type.label.copyWith(color: t.colors.link)),
                ]),
              ),
            ),
        ],
        if (isOwner(me)) ...<Widget>[
          SizedBox(height: t.space.md),
          SecondaryButton(key: const ValueKey<String>('more-join'), label: tr('Add another business'), icon: Icons.add_business_rounded, onPressed: () => context.push('/join')),
        ],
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
          icon: Icons.logout_rounded,
          onPressed: () async {
            await s.signOut();
            refreshAll(ref);
            if (context.mounted) {
              context.go('/signin');
            }
          },
        ),
      ]),
    );
  }
}
