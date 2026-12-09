// Home (MILESTONE2_DESIGN 4.2): the place header, a greeting, search, the stacked glass deck of live
// orders (tap fans it open; a card morphs into tracking), the service pills (only the tabs the
// start call lists), and below them either the All bento or the chosen service's stores.

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import '../shell.dart';
import '../state.dart';
import '../ui/common.dart';
import '../ui/look.dart';
import '../ui/routes.dart';
import '../ui/store_card.dart';

/// feedProvider reads one service's stores near the chosen place.
final feedProvider = FutureProvider.family<List<FeedStore>, String>((Ref ref, String key) async {
  final Place? place = ref.watch(placeProvider);
  if (place == null) {
    return <FeedStore>[];
  }
  final Map<String, dynamic> out = await ref
      .read(apiProvider)
      .get('/v1/tabs/${Uri.encodeComponent(key)}/feed', query: <String, Object?>{'lat': place.lat, 'lng': place.lng}, signedIn: false);
  return asMapList(out['stores']).map(FeedStore.fromJson).toList();
});

/// HomeScreen is the first tab.
class HomeScreen extends ConsumerStatefulWidget {
  /// Creates Home.
  const HomeScreen({super.key});

  @override
  ConsumerState<HomeScreen> createState() => _HomeScreenState();
}

/// _HomeScreenState remembers the chosen pill.
class _HomeScreenState extends ConsumerState<HomeScreen> {
  /// _tab is the chosen pill ("all" or a service key).
  String _tab = 'all';

  /// _greeting says hello by the time of day.
  String get _greeting {
    final int h = DateTime.now().hour;
    return h < 12 ? tr('Good morning') : (h < 17 ? tr('Good afternoon') : tr('Good evening'));
  }

  /// _refresh asks for the start call, orders and the feed again.
  Future<void> _refresh() async {
    ref.invalidate(myOrdersProvider);
    if (_tab != 'all') {
      ref.invalidate(feedProvider(_tab));
    }
    await ref.read(experienceProvider.notifier).refresh();
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final Place? place = ref.watch(placeProvider);
    final ExpState exp = ref.watch(experienceProvider);
    final Experience? data = exp.data;
    final List<ServiceTab> tabs = data?.tabs ?? <ServiceTab>[];
    // A tab that left the start call falls back to All.
    if (_tab != 'all' && data != null && !data.has(_tab)) {
      _tab = 'all';
    }
    return Scaffold(
      body: RefreshIndicator(
        onRefresh: _refresh,
        color: t.colors.accent,
        child: CustomScrollView(
          slivers: <Widget>[
            SliverSafeArea(
              bottom: false,
              sliver: SliverToBoxAdapter(child: _Header(place: place)),
            ),
            SliverToBoxAdapter(
              child: Padding(
                padding: EdgeInsets.fromLTRB(t.space.lg, t.space.sm, t.space.lg, 0),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: <Widget>[
                    Text('$_greeting.', style: t.type.display),
                    Text(tr('What do you need today?'), style: t.type.body.copyWith(color: t.colors.ink2)),
                    SizedBox(height: t.space.lg),
                    HlSearchBar(onTap: () => context.push('/search')),
                  ],
                ),
              ),
            ),
            const SliverToBoxAdapter(child: _LiveOrders()),
            if (data == null && exp.error != null)
              SliverFillRemaining(
                hasScrollBody: false,
                child: ErrorMessage(error: exp.error, onRetry: _refresh),
              )
            else if (data == null)
              const SliverToBoxAdapter(
                child: Padding(padding: EdgeInsets.all(16), child: GridSkeleton()),
              )
            else if (!data.served || tabs.isEmpty)
              SliverFillRemaining(
                hasScrollBody: false,
                child: Center(
                  child: StateMessage(
                    lottieKey: 'cust.loc.area_not_served',
                    title: tr('We are not in your area yet.'),
                    body: tr('We open area by area with local shops. Try another address.'),
                    action: tr('Change address'),
                    onAction: () => context.push('/location'),
                  ),
                ),
              )
            else ...<Widget>[
              SliverPersistentHeader(
                pinned: true,
                delegate: _PillsHeader(
                  height: 64,
                  child: Container(
                    color: t.colors.canvas,
                    alignment: Alignment.center,
                    child: PillTabs(
                      tabs: <PillTab>[
                        PillTab(key: 'all', label: tr('All'), icon: Icons.apps_rounded, colour: t.colors.ink),
                        for (final ServiceTab s in tabs)
                          PillTab(
                            key: s.key,
                            label: s.title.of(langCode),
                            icon: serviceIcon(s.key),
                            colour: serviceColour(context, s),
                            badge: s.testing ? tr('Testing') : null,
                          ),
                      ],
                      selected: _tab,
                      onSelected: (String k) => setState(() => _tab = k),
                    ),
                  ),
                ),
              ),
              if (_tab == 'all') ..._allBento(context, data) else ..._serviceFeed(context, data.tab(_tab)!),
            ],
            SliverToBoxAdapter(child: SizedBox(height: dockClearance(context))),
          ],
        ),
      ),
    );
  }

  /// _allBento is the All view: banners as a scroll-driven fan, then every service as a bento tile.
  List<Widget> _allBento(BuildContext context, Experience data) {
    final HlThemeData t = context.hl;
    final List<ServiceTab> tabs = data.tabs;
    return <Widget>[
      if (data.homeBanners.isNotEmpty)
        SliverToBoxAdapter(
          child: Padding(
            padding: EdgeInsets.only(top: t.space.md),
            child: ScrollFan(height: 190, children: <Widget>[for (final HlBanner b in data.homeBanners.take(3)) _BannerCard(banner: b)]),
          ),
        ),
      SliverToBoxAdapter(
        child: SectionHeader(title: tr('Everything nearby'), subtitle: tr('{count} services from shops around you', {'count': tabs.length})),
      ),
      SliverPadding(
        padding: EdgeInsets.symmetric(horizontal: t.space.lg),
        sliver: SliverGrid.builder(
          itemCount: tabs.length,
          gridDelegate: SliverGridDelegateWithFixedCrossAxisCount(
            crossAxisCount: 2,
            mainAxisSpacing: t.space.md,
            crossAxisSpacing: t.space.md,
            childAspectRatio: 1.05 / MediaQuery.textScalerOf(context).scale(1).clamp(1.0, 1.3),
          ),
          itemBuilder: (BuildContext c, int i) {
            final ServiceTab s = tabs[i];
            return ScrollReveal(
              child: BentoTile(
                title: s.title.of(langCode),
                subtitle: _tileLine(s),
                icon: serviceIcon(s.key),
                colour: serviceColour(context, s),
                dark: s.key == 'electronics',
                big: i == 0,
                onTap: () => context.push(tabRoute(s)),
              ),
            );
          },
        ),
      ),
    ];
  }

  /// _tileLine is a service tile's short line.
  String _tileLine(ServiceTab s) {
    switch (verticalOf(s)) {
      case Vertical.directory:
        return tr('Call or WhatsApp shops near you');
      case Vertical.booking:
      case Vertical.docs:
        return tr('Book a time');
      case Vertical.mobility:
        return tr('Send or move things');
      case Vertical.scrap:
        return tr('Sell at posted rates');
      case Vertical.retail:
        break;
    }
    return s.categories.isEmpty ? tr('Shops near you') : '${s.categories.where((CategoryInfo c) => c.parentId == null).length} aisles';
  }

  /// _serviceFeed is one service's view: its banners, a way in, and the stores near you.
  List<Widget> _serviceFeed(BuildContext context, ServiceTab tab) {
    final HlThemeData t = context.hl;
    final AsyncValue<List<FeedStore>> feed = ref.watch(feedProvider(tab.key));
    final bool shop = tabRoute(tab).startsWith('/service/') || tab.isDirectory;
    return <Widget>[
      SliverToBoxAdapter(
        child: Padding(
          padding: EdgeInsets.fromLTRB(t.space.lg, t.space.md, t.space.lg, 0),
          child: SizedBox(
            height: 150,
            child: BentoTile(
              title: shop ? tr('Browse {tab}', {'tab': tab.title.of(langCode)}) : tr('Book {tab}', {'tab': tab.title.of(langCode)}),
              subtitle: _tileLine(tab),
              icon: serviceIcon(tab.key),
              colour: serviceColour(context, tab),
              big: true,
              dark: tab.key == 'electronics',
              onTap: () => context.push(tabRoute(tab)),
            ),
          ),
        ),
      ),
      if (tab.banners.isNotEmpty)
        SliverToBoxAdapter(
          child: Padding(
            padding: EdgeInsets.only(top: t.space.md),
            child: ScrollFan(height: 170, children: <Widget>[for (final HlBanner b in tab.banners.take(3)) _BannerCard(banner: b)]),
          ),
        ),
      if (shop) ...<Widget>[
        SliverToBoxAdapter(child: SectionHeader(title: tr('Stores near you'))),
        ...feed.when(
          data: (List<FeedStore> stores) => stores.isEmpty
              ? <Widget>[
                  SliverToBoxAdapter(
                    child: StateMessage(lottieKey: 'cust.browse.no_stores_nearby', title: tr('No stores deliver here yet.'), body: tr('Shops join every week.')),
                  ),
                ]
              : <Widget>[
                  SliverPadding(
                    padding: EdgeInsets.symmetric(horizontal: t.space.lg),
                    sliver: SliverList.separated(
                      itemCount: stores.length,
                      separatorBuilder: (_, _) => SizedBox(height: t.space.md),
                      itemBuilder: (BuildContext c, int i) => ScrollReveal(
                        child: StoreCard(store: stores[i], colour: serviceColour(context, tab), onTap: () => context.push('/store/${stores[i].storeId}')),
                      ),
                    ),
                  ),
                ],
          loading: () => <Widget>[
            const SliverToBoxAdapter(
              child: Padding(padding: EdgeInsets.all(16), child: ListSkeleton(rows: 3)),
            ),
          ],
          error: (Object e, _) => <Widget>[
            SliverToBoxAdapter(
              child: ErrorMessage(error: e, onRetry: () => ref.invalidate(feedProvider(tab.key))),
            ),
          ],
        ),
      ],
    ];
  }
}

/// _Header is the place row: where we deliver (tap to change) and the notification bell.
class _Header extends StatelessWidget {
  /// Creates the header.
  const _Header({required this.place});

  /// place is the chosen delivery place.
  final Place? place;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return Padding(
      padding: EdgeInsets.fromLTRB(t.space.lg, t.space.md, t.space.md, 0),
      child: Row(
        children: <Widget>[
          Expanded(
            child: Pressable(
              onTap: () => context.push('/location'),
              semanticLabel: place == null ? tr('Choose a place') : tr('Deliver to {label}. Change', {'label': placeLabel(place!.label)}),
              child: Row(
                children: <Widget>[
                  Glyph3D(icon: Icons.near_me_rounded, colour: t.colors.accent, size: 40),
                  SizedBox(width: t.space.sm),
                  Flexible(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: <Widget>[
                        Row(
                          mainAxisSize: MainAxisSize.min,
                          children: <Widget>[
                            Flexible(
                              child: Text(place == null ? tr('Choose a place') : placeLabel(place!.label), maxLines: 1, overflow: TextOverflow.ellipsis, style: t.type.label),
                            ),
                            Icon(Icons.expand_more_rounded, size: 18, color: t.colors.ink2),
                          ],
                        ),
                        if ((place?.detail ?? '').isNotEmpty) Text(place!.detail, maxLines: 1, overflow: TextOverflow.ellipsis, style: t.type.caption),
                      ],
                    ),
                  ),
                ],
              ),
            ),
          ),
          HlIconButton(icon: Icons.notifications_none_rounded, label: tr('Notifications'), onPressed: () => context.push('/notifications')),
        ],
      ),
    );
  }
}

/// _LiveOrders is the stacked glass deck of orders still in progress; tapping fans it open and a
/// card morphs into its tracking page. Nothing shows when there are no live orders.
class _LiveOrders extends ConsumerWidget {
  /// Creates the deck.
  const _LiveOrders();

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final HlThemeData t = context.hl;
    final List<Map<String, dynamic>> live = (ref.watch(myOrdersProvider).value ?? <Map<String, dynamic>>[])
        .where((Map<String, dynamic> o) => openStatuses.contains(asString(o['status'])))
        .take(4)
        .toList();
    if (live.isEmpty) {
      return const SizedBox.shrink();
    }
    return Padding(
      padding: EdgeInsets.fromLTRB(t.space.lg, t.space.xl, t.space.lg, 0),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Text(live.length == 1 ? tr('On its way') : tr('{count} orders in progress', {'count': live.length}), style: t.type.heading),
          SizedBox(height: t.space.sm),
          CardDeck(
            cards: <DeckCard>[
              for (final Map<String, dynamic> o in live)
                DeckCard(
                  id: asString(o['id']),
                  label: '${asString(o['store_name'])}, ${statusWords(asString(o['status']))}',
                  onOpen: () {
                    final String id = asString(o['id']);
                    final String kind = asString(o['kind']);
                    if (asString(o['status']) == 'payment_pending') {
                      context.push('/pay/$id');
                    } else if (kind == 'booking') {
                      context.push('/booking/$id');
                    } else {
                      context.push('/track/$id');
                    }
                  },
                  builder: (BuildContext c) => _DeckFace(order: o),
                ),
            ],
          ),
        ],
      ),
    );
  }
}

/// _DeckFace is one live order's glass card.
class _DeckFace extends StatelessWidget {
  /// Creates the face.
  const _DeckFace({required this.order});

  /// order is the order row.
  final Map<String, dynamic> order;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final String status = asString(order['status']);
    final Color ink = t.colors.onStudio;
    return GlassCard(
      child: Row(
        children: <Widget>[
          HlLottie(
            catalogueKey: status == 'packing' ? 'cust.track.packing' : (status == 'arriving' ? 'cust.track.arriving' : 'cust.track.confirmed'),
            size: 72,
          ),
          SizedBox(width: t.space.md),
          Expanded(
            child: Column(
              mainAxisAlignment: MainAxisAlignment.center,
              crossAxisAlignment: CrossAxisAlignment.start,
              children: <Widget>[
                Text(statusWords(status), style: t.type.heading.copyWith(color: ink)),
                Text(
                  asString(order['store_name']),
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: t.type.caption.copyWith(color: ink.withValues(alpha: 0.75)),
                ),
                SizedBox(height: t.space.xs),
                Text('#${asString(order['code'])} · ${formatRupees(asInt(order['total_paise']))}', style: t.type.label.copyWith(color: ink)),
              ],
            ),
          ),
          Icon(Icons.arrow_forward_rounded, color: ink),
        ],
      ),
    );
  }
}

/// _BannerCard is one banner in the fan. A banner links only inside the app.
class _BannerCard extends StatelessWidget {
  /// Creates the card.
  const _BannerCard({required this.banner});

  /// banner is the admin's banner.
  final HlBanner banner;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    // Only in-app paths are followed, so a banner can never send people to an outside page.
    final bool inApp = banner.link.startsWith('/') && !banner.link.startsWith('//');
    // The card leans with the scroll and away from a finger pressing a neighbour.
    return Lean(
      child: Pressable(
        feel: PressFeel.tile,
        onTap: inApp ? () => context.push(banner.link) : null,
        semanticLabel: banner.title.of(langCode),
        child: ClipRRect(
          borderRadius: BorderRadius.circular(t.radius.lg),
          child: Stack(
            fit: StackFit.expand,
            children: <Widget>[
              HlImage(media: banner.media, fallbackIcon: Icons.local_offer_rounded),
              DecoratedBox(
                decoration: BoxDecoration(
                  gradient: LinearGradient(
                    begin: Alignment.topCenter,
                    end: Alignment.bottomCenter,
                    colors: <Color>[t.colors.studio.withValues(alpha: 0), t.colors.studio.withValues(alpha: 0.7)],
                  ),
                ),
              ),
              Positioned(
                left: t.space.lg,
                right: t.space.lg,
                bottom: t.space.lg,
                child: Text(
                  banner.title.of(langCode),
                  maxLines: 2,
                  overflow: TextOverflow.ellipsis,
                  style: t.type.heading.copyWith(color: t.colors.onStudio),
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

/// _PillsHeader keeps the service pills pinned while the page scrolls.
class _PillsHeader extends SliverPersistentHeaderDelegate {
  /// Creates the header.
  _PillsHeader({required this.child, required this.height});

  /// child is the pill row.
  final Widget child;

  /// height is the pinned height.
  final double height;

  @override
  double get minExtent => height;

  @override
  double get maxExtent => height;

  @override
  Widget build(BuildContext context, double shrinkOffset, bool overlapsContent) => child;

  @override
  bool shouldRebuild(_PillsHeader old) => true;
}
