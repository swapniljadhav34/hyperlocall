// Two vertical shells that are not shops: the Directory (a service in directory_lead_gen mode, such
// as Food before its tax set-up — businesses with Call and WhatsApp only, no basket, no payment)
// and Community (book a coordinator for a drive or event, and order its supplies). Both answer a
// hidden service exactly like a missing page.

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import '../state.dart';
import '../ui/basket_bar.dart';
import '../ui/common.dart';
import '../ui/look.dart';
import '../ui/sdui_scope.dart';

/// directoryProvider lists a directory service's businesses near the chosen place.
final directoryProvider =
    FutureProvider.family<List<DirectoryBusiness>, String>((Ref ref, String key) async {
  final Place? place = ref.watch(placeProvider);
  if (place == null) {
    return <DirectoryBusiness>[];
  }
  final List<Map<String, dynamic>> rows = await ref
      .watch(apiProvider)
      .getList('/v1/directory/${Uri.encodeComponent(key)}', 'businesses', query: <String, Object?>{'lat': place.lat, 'lng': place.lng}, signedIn: false);
  return rows.map(DirectoryBusiness.fromJson).toList();
});

/// DirectoryScreen is the Directory shell: shops of a service near you, each with equal Call and
/// WhatsApp pills. A tap is counted for the shop's report (no details about the person are kept),
/// then the phone's own app opens.
class DirectoryScreen extends ConsumerWidget {
  /// Creates the page.
  const DirectoryScreen({super.key, required this.serviceKey});

  /// serviceKey is the service.
  final String serviceKey;

  /// _lead counts the tap (best effort: a failed count never blocks the call) and opens [link].
  Future<void> _lead(BuildContext context, WidgetRef ref, DirectoryBusiness b, String channel, String link) async {
    try {
      await ref.read(apiProvider).post(
          '/v1/directory/${Uri.encodeComponent(serviceKey)}/stores/${Uri.encodeComponent(b.storeId)}/lead?channel=$channel',
          signedIn: false);
    } on ApiError {
      // The count is for the shop's report only.
    }
    final bool opened = await openExternal(link);
    if (!opened && context.mounted) {
      showHlToast(context, tr('No app on this phone can open that.'), error: true);
    }
  }

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final HlThemeData t = context.hl;
    final Experience? data = ref.watch(experienceProvider).data;
    if (data == null) {
      return const PageFrame(title: '', routeName: 'directory', body: ListSkeleton());
    }
    final ServiceTab? tab = data.tab(serviceKey);
    if (tab == null || !tab.isDirectory) {
      return const NotFoundPage(routeName: 'directory');
    }
    final AsyncValue<List<DirectoryBusiness>> list = ref.watch(directoryProvider(serviceKey));
    final String hello = tr('Hello, I found your shop on HyperLocall.');
    return PageFrame(
      title: tab.title.of(langCode),
      routeName: 'directory',
      body: RefreshIndicator(
        onRefresh: () => ref.refresh(directoryProvider(serviceKey).future),
        child: CustomScrollView(slivers: <Widget>[
          SliverPadding(
            padding: EdgeInsets.symmetric(horizontal: t.space.lg),
            sliver: SliverList.list(children: <Widget>[
              VerticalHero(serviceKey: serviceKey, tagline: tr('Shops near you. Call or message them directly.'), colour: serviceColour(context, tab), testing: tab.testing),
              SizedBox(height: t.space.md),
              const DirectoryNote(),
              SizedBox(height: t.space.md),
            ]),
          ),
          ...list.when(
            data: (List<DirectoryBusiness> shops) => <Widget>[
              if (shops.isEmpty)
                SliverToBoxAdapter(child: StateMessage(lottieKey: 'cust.browse.no_stores_nearby', title: tr('No shops listed near you yet.')))
              else
                SliverPadding(
                  padding: EdgeInsets.symmetric(horizontal: t.space.lg),
                  sliver: SliverList.separated(
                    itemCount: shops.length,
                    separatorBuilder: (_, _) => SizedBox(height: t.space.md),
                    itemBuilder: (BuildContext c, int i) {
                      final DirectoryBusiness b = shops[i];
                      return ScrollReveal(
                        child: DirectoryCard(
                          business: b,
                          onCall: () => _lead(context, ref, b, 'call', b.telLink),
                          onWhatsApp: () => _lead(context, ref, b, 'whatsapp', b.whatsappLink(hello)),
                          onDirections: b.address.isEmpty ? null : () => openExternal('geo:0,0?q=${Uri.encodeComponent(b.address)}'),
                        ),
                      );
                    },
                  ),
                ),
            ],
            loading: () => <Widget>[const SliverToBoxAdapter(child: Padding(padding: EdgeInsets.all(16), child: ListSkeleton(rows: 3)))],
            error: (Object e, _) => <Widget>[SliverToBoxAdapter(child: ErrorMessage(error: e, onRetry: () => ref.invalidate(directoryProvider(serviceKey))))],
          ),
          const SliverToBoxAdapter(child: SizedBox(height: 120)),
        ]),
      ),
    );
  }
}

/// CommunityScreen is the Community shell: book a coordinator for a drive, camp or society event
/// (the booking flow), and order supplies for it from nearby stores (the supplies aisles).
class CommunityScreen extends ConsumerWidget {
  /// Creates the page.
  const CommunityScreen({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final HlThemeData t = context.hl;
    final Experience? data = ref.watch(experienceProvider).data;
    if (data == null) {
      return const PageFrame(title: '', routeName: 'community', body: ListSkeleton());
    }
    final ServiceTab? tab = data.tab('community');
    if (tab == null) {
      return const NotFoundPage(routeName: 'community');
    }
    if (tab.isDirectory) {
      return const DirectoryScreen(serviceKey: 'community');
    }
    final Color colour = serviceColour(context, tab);
    final List<CategoryInfo> supplies = tab.categories.where((CategoryInfo c) => c.parentId == null && c.layout == 'aisle').toList();
    return PageFrame(
      title: tab.title.of(langCode),
      routeName: 'community',
      body: Stack(children: <Widget>[
        CustomScrollView(slivers: <Widget>[
          SliverPadding(
            padding: EdgeInsets.symmetric(horizontal: t.space.lg),
            sliver: SliverList.list(children: <Widget>[
              VerticalHero(serviceKey: 'community', tagline: tr('Drives, camps and society events, run with a local coordinator.'), colour: colour, testing: tab.testing),
              SizedBox(height: t.space.lg),
              HlCard(
                key: const ValueKey<String>('community-coordinator'),
                onTap: () => context.push('/book/community'),
                semanticLabel: tr('Book a coordinator'),
                child: Row(children: <Widget>[
                  IconBadge(icon: FluentIcons.people_community_24_regular, colour: colour, size: 48),
                  SizedBox(width: t.space.md),
                  Expanded(
                    child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                      Text(tr('Book a coordinator'), style: t.type.heading),
                      Text(tr('Pick a time. The coordinator plans it with you and is paid after the event.'), style: t.type.caption.copyWith(color: t.colors.ink2)),
                    ]),
                  ),
                  Icon(FluentIcons.chevron_right_24_regular, color: t.colors.muted),
                ]),
              ),
              if (supplies.isNotEmpty) ...<Widget>[
                SizedBox(height: t.space.lg),
                SectionHeader(title: tr('Supplies')),
                for (final CategoryInfo c in supplies)
                  Padding(
                    padding: EdgeInsets.only(bottom: t.space.sm),
                    child: HlCard(
                      onTap: () => context.push('/category/${c.id}'),
                      semanticLabel: c.name.of(langCode),
                      padding: EdgeInsets.all(t.space.md),
                      child: Row(children: <Widget>[
                        IconBadge(icon: FluentIcons.box_24_regular, colour: colour, size: 38),
                        SizedBox(width: t.space.md),
                        Expanded(child: Text(c.name.of(langCode), style: t.type.label)),
                        Icon(FluentIcons.chevron_right_24_regular, color: t.colors.muted),
                      ]),
                    ),
                  ),
              ],
              SectionHeader(title: tr('Stores near you')),
            ]),
          ),
          const SliverToBoxAdapter(child: SduiScope(child: _StoresNear(serviceKey: 'community'))),
          const SliverToBoxAdapter(child: SizedBox(height: 140)),
        ]),
        const Align(alignment: Alignment.bottomCenter, child: CartBar()),
      ]),
    );
  }
}

/// _StoresNear lists the stores of a service near the chosen place (Studio hydration).
class _StoresNear extends StatefulWidget {
  const _StoresNear({required this.serviceKey});
  final String serviceKey;

  @override
  State<_StoresNear> createState() => _StoresNearState();
}

class _StoresNearState extends State<_StoresNear> {
  Future<Hydration>? _load;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final SduiHost host = SduiHost.of(context);
    _load ??= host.repo.hydrate(<String, dynamic>{'kind': 'stores', 'vertical': widget.serviceKey, 'limit': 20}, host.place);
  }

  @override
  Widget build(BuildContext context) => FutureBuilder<Hydration>(
        future: _load,
        builder: (BuildContext context, AsyncSnapshot<Hydration> snap) {
          if (snap.connectionState != ConnectionState.done) {
            return const Padding(padding: EdgeInsets.all(16), child: ListSkeleton(rows: 2));
          }
          final List<SduiStore> stores = snap.data?.stores ?? const <SduiStore>[];
          if (stores.isEmpty) {
            return StateMessage(lottieKey: 'cust.browse.no_stores_nearby', title: tr('No stores near you yet.'));
          }
          return Padding(
            padding: const EdgeInsets.symmetric(horizontal: 16),
            child: LayoutBuilder(
              builder: (BuildContext context, BoxConstraints box) => Column(children: <Widget>[
                for (final SduiStore s in stores) Padding(padding: const EdgeInsets.only(bottom: 12), child: StoreTile(store: s, width: box.maxWidth)),
              ]),
            ),
          );
        },
      );
}
