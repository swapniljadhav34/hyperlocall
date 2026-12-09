// Discovery (MILESTONE2_DESIGN 4.3–4.4): Explore (every service as an editorial card), Search,
// a service page (its aisles and stores), a store page (seller, licences, products) and a category
// page (products in the category's layout: aisle, pedestal, rows or frosted).

import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import '../shell.dart';
import '../state.dart';
import '../ui/basket_bar.dart';
import '../ui/common.dart';
import '../ui/look.dart';
import '../ui/routes.dart';
import '../ui/store_card.dart';
import 'directory.dart';
import 'health.dart';
import 'home.dart';

/// _near is the chosen place as query values (empty when no place yet).
Map<String, Object?> _near(Place? p) => p == null ? <String, Object?>{} : <String, Object?>{'lat': p.lat, 'lng': p.lng};

/// _openProduct opens a product page (the picture flies there through its Hero).
void _openProduct(BuildContext context, ProductCard c) => context.push('/product/${c.productId}');

/// ExploreScreen lists every service the start call shows, as tall editorial cards.
class ExploreScreen extends ConsumerWidget {
  /// Creates Explore.
  const ExploreScreen({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final HlThemeData t = context.hl;
    final Experience? data = ref.watch(experienceProvider).data;
    final List<ServiceTab> tabs = data?.tabs ?? <ServiceTab>[];
    return Scaffold(
      body: CustomScrollView(slivers: <Widget>[
        SliverSafeArea(
          bottom: false,
          sliver: SliverToBoxAdapter(
            child: Padding(
              padding: EdgeInsets.fromLTRB(t.space.lg, t.space.lg, t.space.lg, t.space.md),
              child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                Text(tr('Explore'), style: t.type.display),
                Text(tr('Everything HyperLocall does near you.'), style: t.type.body.copyWith(color: t.colors.ink2)),
                SizedBox(height: t.space.lg),
                HlSearchBar(onTap: () => context.push('/search')),
              ]),
            ),
          ),
        ),
        if (data == null)
          const SliverToBoxAdapter(child: Padding(padding: EdgeInsets.all(16), child: ListSkeleton()))
        else
          SliverPadding(
            padding: EdgeInsets.symmetric(horizontal: t.space.lg),
            sliver: SliverList.separated(
              itemCount: tabs.length,
              separatorBuilder: (_, _) => SizedBox(height: t.space.md),
              itemBuilder: (BuildContext c, int i) {
                final ServiceTab s = tabs[i];
                final Color colour = serviceColour(context, s);
                return ScrollReveal(
                  child: HlCard(
                    colour: s.key == 'electronics' ? t.colors.studio : t.colors.tint(colour, 0.16),
                    onTap: () => context.push(tabRoute(s)),
                    semanticLabel: s.title.of(langCode),
                    // At least 96 tall; Hindi/Marathi and large text may need a little more.
                    child: ConstrainedBox(
                      constraints: const BoxConstraints(minHeight: 96),
                      child: Row(children: <Widget>[
                        HlLottie(catalogueKey: 'cust.tab.${s.key}', size: 84),
                        SizedBox(width: t.space.md),
                        Expanded(
                          child: Column(mainAxisAlignment: MainAxisAlignment.center, crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                            Text(s.title.of(langCode),
                                style: t.type.title.copyWith(color: s.key == 'electronics' ? t.colors.onStudio : t.colors.ink)),
                            Text(s.testing ? tr('Testing in your area') : tr('Open near you'),
                                style: t.type.caption.copyWith(color: s.key == 'electronics' ? t.colors.onStudio : t.colors.ink2)),
                          ]),
                        ),
                        Icon(Icons.arrow_forward_rounded, color: s.key == 'electronics' ? t.colors.onStudio : t.colors.ink),
                      ]),
                    ),
                  ),
                );
              },
            ),
          ),
        SliverToBoxAdapter(child: SizedBox(height: dockClearance(context))),
      ]),
    );
  }
}

/// SearchScreen searches products near the place, with "people also searched" chips.
class SearchScreen extends ConsumerStatefulWidget {
  /// Creates Search with an optional first query.
  const SearchScreen({super.key, this.initial = ''});

  /// initial is the query from a deep link.
  final String initial;

  @override
  ConsumerState<SearchScreen> createState() => _SearchScreenState();
}

/// _SearchScreenState runs the query.
class _SearchScreenState extends ConsumerState<SearchScreen> {
  /// _q is the search field.
  late final TextEditingController _q = TextEditingController(text: widget.initial);

  /// _debounce waits for typing to pause.
  Timer? _debounce;

  /// _results is the current request.
  Future<Map<String, dynamic>>? _results;

  @override
  void initState() {
    super.initState();
    if (widget.initial.trim().isNotEmpty) {
      _run(widget.initial);
    }
  }

  @override
  void dispose() {
    _q.dispose();
    _debounce?.cancel();
    super.dispose();
  }

  /// _run starts a search for [q].
  void _run(String q) {
    final String clean = q.trim();
    setState(() {
      _results = clean.length < 2 ? null : ref.read(apiProvider).get('/v1/search', query: <String, Object?>{'q': clean, ..._near(ref.read(placeProvider))});
    });
  }

  /// _typed searches after typing pauses for 300 ms.
  void _typed(String q) {
    _debounce?.cancel();
    _debounce = Timer(const Duration(milliseconds: 300), () => _run(q));
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return PageFrame(
      title: tr('Search'),
      routeName: 'search',
      bottom: null,
      body: Column(children: <Widget>[
        Padding(
          padding: EdgeInsets.symmetric(horizontal: t.space.lg),
          child: HlSearchBar(controller: _q, onChanged: _typed, autofocus: widget.initial.isEmpty),
        ),
        Expanded(
          child: _results == null
              ? Center(child: StateMessage(lottieKey: 'all.empty_search', title: tr('Search shops near you.'), body: tr('Try “atta”, “earphones” or “sofa”.')))
              : Loaded<Map<String, dynamic>>(
                  future: _results,
                  onRetry: () => _run(_q.text),
                  skeleton: const GridSkeleton(),
                  builder: (BuildContext c, Map<String, dynamic> out) {
                    final List<ProductCard> cards = asMapList(out['products']).map(ProductCard.fromJson).toList();
                    final List<String> also = (out['also_searched'] as List<dynamic>? ?? <dynamic>[]).map((Object? e) => asString(e)).toList();
                    if (cards.isEmpty) {
                      return Center(
                        child: StateMessage(lottieKey: 'all.empty_search', title: tr('Nothing found for “{trim}”.', {'trim': _q.text.trim()}), body: tr('Check the spelling or try a shorter word.')),
                      );
                    }
                    return CustomScrollView(slivers: <Widget>[
                      if (also.isNotEmpty)
                        SliverToBoxAdapter(
                          child: Padding(
                            padding: EdgeInsets.fromLTRB(t.space.lg, t.space.md, t.space.lg, 0),
                            child: Wrap(spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
                              for (final String a in also.take(6))
                                HlChip(label: a, selected: false, onTap: () {
                                  _q.text = a;
                                  _run(a);
                                }),
                            ]),
                          ),
                        ),
                      SliverToBoxAdapter(child: SizedBox(height: t.space.md)),
                      ProductGrid(cards: cards, layout: 'aisle', onOpen: (ProductCard p) => _openProduct(context, p)),
                      const SliverToBoxAdapter(child: SizedBox(height: 120)),
                    ]);
                  },
                ),
        ),
        const BasketBar(),
      ]),
    );
  }
}

/// ServiceScreen is one shop service: its aisles (top categories) and the stores near you.
class ServiceScreen extends ConsumerWidget {
  /// Creates the page.
  const ServiceScreen({super.key, required this.serviceKey});

  /// serviceKey is the service.
  final String serviceKey;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final HlThemeData t = context.hl;
    final Experience? data = ref.watch(experienceProvider).data;
    final ServiceTab? tab = data?.tab(serviceKey);
    if (data == null) {
      return const PageFrame(title: '', routeName: 'service', body: ListSkeleton());
    }
    if (tab != null && tab.isDirectory) {
      // Directory mode: the same address opens the business list, never a basket.
      return DirectoryScreen(serviceKey: serviceKey);
    }
    if (tab == null) {
      return const NotFoundPage(routeName: 'service');
    }
    final Color colour = serviceColour(context, tab);
    final bool dark = serviceKey == 'electronics';
    final List<CategoryInfo> aisles = tab.categories.where((CategoryInfo c) => c.parentId == null).toList();
    final AsyncValue<List<FeedStore>> feed = ref.watch(feedProvider(serviceKey));
    return PageFrame(
      title: tab.title.of(langCode),
      routeName: 'service',
      dark: dark,
      actions: <Widget>[HlIconButton(icon: Icons.search_rounded, label: tr('Search'), dark: dark, onPressed: () => context.push('/search'))],
      body: Stack(children: <Widget>[
        CustomScrollView(slivers: <Widget>[
          SliverToBoxAdapter(
            child: Padding(
              padding: EdgeInsets.symmetric(horizontal: t.space.lg),
              child: VerticalHero(serviceKey: serviceKey, tagline: _tagline(serviceKey), colour: colour, dark: dark, testing: tab.testing),
            ),
          ),
          if (serviceKey == 'healthcare')
            SliverToBoxAdapter(
              child: Padding(padding: EdgeInsets.fromLTRB(t.space.lg, t.space.md, t.space.lg, 0), child: HealthQuickActions(colour: colour)),
            ),
          if (aisles.isNotEmpty) ...<Widget>[
            SliverToBoxAdapter(child: _darkAware(SectionHeader(title: tr('Aisles'), subtitle: tr('{count} to browse', {'count': aisles.length})), dark, t)),
            SliverPadding(
              padding: EdgeInsets.symmetric(horizontal: t.space.lg),
              sliver: SliverGrid.builder(
                itemCount: aisles.length,
                gridDelegate: SliverGridDelegateWithFixedCrossAxisCount(
                    crossAxisCount: 3, mainAxisSpacing: t.space.sm, crossAxisSpacing: t.space.sm, childAspectRatio: 0.92 / MediaQuery.textScalerOf(context).scale(1).clamp(1.0, 1.3)),
                itemBuilder: (BuildContext c, int i) => ScrollReveal(
                  child: _AisleTile(category: aisles[i], colour: colour, dark: dark, onTap: () => context.push('/category/${aisles[i].id}')),
                ),
              ),
            ),
          ],
          SliverToBoxAdapter(child: _darkAware(SectionHeader(title: tr('Stores near you')), dark, t)),
          ...feed.when(
            data: (List<FeedStore> stores) => <Widget>[
              if (stores.isEmpty)
                SliverToBoxAdapter(child: StateMessage(lottieKey: 'cust.browse.no_stores_nearby', title: tr('No stores deliver here yet.')))
              else
                SliverPadding(
                  padding: EdgeInsets.symmetric(horizontal: t.space.lg),
                  sliver: SliverList.separated(
                    itemCount: stores.length,
                    separatorBuilder: (_, _) => SizedBox(height: t.space.md),
                    itemBuilder: (BuildContext c, int i) =>
                        ScrollReveal(child: StoreCard(store: stores[i], colour: colour, onTap: () => context.push('/store/${stores[i].storeId}'))),
                  ),
                ),
            ],
            loading: () => <Widget>[const SliverToBoxAdapter(child: Padding(padding: EdgeInsets.all(16), child: ListSkeleton(rows: 3)))],
            error: (Object e, _) => <Widget>[SliverToBoxAdapter(child: ErrorMessage(error: e, onRetry: () => ref.invalidate(feedProvider(serviceKey))))],
          ),
          const SliverToBoxAdapter(child: SizedBox(height: 140)),
        ]),
        const Align(alignment: Alignment.bottomCenter, child: BasketBar()),
      ]),
    );
  }

  /// _tagline is the service page's headline.
  static String _tagline(String key) => switch (key) {
        'essentials' => tr('Daily needs from the kirana you know.'),
        'electronics' => tr('Phones and gadgets, honestly graded.'),
        'fashion' => tr('Try the look, from shops nearby.'),
        'home' => tr('Furniture and decor, delivered and set up.'),
        'stationery_toys' => tr('School, office and play.'),
        'printing' => tr('Print near you, pick up or delivered.'),
        'garden_farm' => tr('Seeds, plants and farm supplies.'),
        'healthcare' => tr('Medicines from licensed pharmacies.'),
        'food' => tr('Fresh from local kitchens.'),
        _ => tr('From shops around you.'),
      };

  /// _darkAware recolours a light header on the dark electronics page.
  static Widget _darkAware(Widget child, bool dark, HlThemeData t) =>
      dark ? DefaultTextStyle.merge(style: TextStyle(color: t.colors.onStudio), child: IconTheme.merge(data: IconThemeData(color: t.colors.onStudio), child: child)) : child;
}

/// _AisleTile is one aisle: a 3D glyph on the service colour and its name.
class _AisleTile extends StatelessWidget {
  /// Creates a tile.
  const _AisleTile({required this.category, required this.colour, required this.dark, required this.onTap});

  /// category is the aisle.
  final CategoryInfo category;

  /// colour is the service colour.
  final Color colour;

  /// dark draws it for the studio page.
  final bool dark;

  /// onTap opens the aisle.
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return HlCard(
      padding: EdgeInsets.all(t.space.sm),
      colour: dark ? t.colors.onStudio.withValues(alpha: 0.08) : t.colors.surface,
      onTap: onTap,
      semanticLabel: category.name.of(langCode),
      child: Column(mainAxisAlignment: MainAxisAlignment.center, children: <Widget>[
        Glyph3D(icon: serviceIcon(category.serviceKey), colour: colour, size: 44),
        SizedBox(height: t.space.sm),
        Text(category.name.of(langCode),
            textAlign: TextAlign.center, maxLines: 2, overflow: TextOverflow.ellipsis, style: t.type.label.copyWith(color: dark ? t.colors.onStudio : t.colors.ink)),
      ]),
    );
  }
}

/// StoreScreen is one store: its details, the legal seller with GSTIN, licences and products.
class StoreScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const StoreScreen({super.key, required this.storeId});

  /// storeId is the store.
  final String storeId;

  @override
  ConsumerState<StoreScreen> createState() => _StoreScreenState();
}

/// _StoreScreenState loads the store and its products together.
class _StoreScreenState extends ConsumerState<StoreScreen> {
  /// _load is the two requests.
  late Future<(Map<String, dynamic>, List<ProductCard>)> _load = _fetch();

  /// _fetch reads the store and its products.
  Future<(Map<String, dynamic>, List<ProductCard>)> _fetch() async {
    final HlApi api = ref.read(apiProvider);
    final String id = Uri.encodeComponent(widget.storeId);
    final Map<String, Object?> near = _near(ref.read(placeProvider));
    final List<Object> both = await Future.wait(<Future<Object>>[
      api.get('/v1/stores/$id'),
      api.getList('/v1/stores/$id/products', 'products', query: near),
    ]);
    return (both[0] as Map<String, dynamic>, (both[1] as List<Map<String, dynamic>>).map(ProductCard.fromJson).toList());
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return Loaded<(Map<String, dynamic>, List<ProductCard>)>(
      future: _load,
      onRetry: () => setState(() { _load = _fetch(); }),
      builder: (BuildContext c, (Map<String, dynamic>, List<ProductCard>) v) {
        final Map<String, dynamic> store = asMap(v.$1['store']);
        final Map<String, dynamic> seller = asMap(v.$1['seller']);
        final List<Map<String, dynamic>> licences = asMapList(v.$1['licences']);
        final bool open = asBool(store['open_now']);
        return PageFrame(
          title: asString(store['name']),
          routeName: 'store',
          body: Stack(children: <Widget>[
            CustomScrollView(slivers: <Widget>[
              SliverToBoxAdapter(
                child: Padding(
                  padding: EdgeInsets.symmetric(horizontal: t.space.lg),
                  child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                    Row(children: <Widget>[
                      StatusPill(text: open ? tr('Open now') : tr('Closed now'), colour: open ? t.colors.success : t.colors.muted),
                      SizedBox(width: t.space.sm),
                      Icon(Icons.star_rounded, size: 16, color: t.colors.accent),
                      Text(' ${formatRating(asInt(store['rating_avg_x100']))} (${asInt(store['rating_count'])})', style: t.type.label),
                    ]),
                    if (asString(store['description']).isNotEmpty) ...<Widget>[
                      SizedBox(height: t.space.sm),
                      Text(asString(store['description']), style: t.type.body.copyWith(color: t.colors.ink2)),
                    ],
                    if (!open && asBool(store['takes_scheduled']))
                      Padding(
                        padding: EdgeInsets.only(top: t.space.sm),
                        child: Text(tr('You can still order for a later slot.'), style: t.type.caption),
                      ),
                    SizedBox(height: t.space.md),
                    // The legal seller and their details are always shown (E-Commerce Rules 2020).
                    HlCard(
                      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                        Text(tr('Seller'), style: t.type.caption),
                        Text(asString(seller['name']), style: t.type.label),
                        if (asString(seller['address']).isNotEmpty) Text(asString(seller['address']), style: t.type.caption),
                        if (asString(seller['gstin']).isNotEmpty) Text('GSTIN ${asString(seller['gstin'])}', style: t.type.caption),
                        for (final Map<String, dynamic> l in licences)
                          Text('${asString(l['kind']).toUpperCase()} licence ${asString(l['number'])}', style: t.type.caption),
                      ]),
                    ),
                  ]),
                ),
              ),
              SliverToBoxAdapter(child: SectionHeader(title: tr('Products'))),
              if (v.$2.isEmpty)
                SliverToBoxAdapter(child: StateMessage(lottieKey: 'cust.store.closed', title: tr('No products listed right now.')))
              else
                ProductGrid(cards: v.$2, layout: 'aisle', onOpen: (ProductCard p) => _openProduct(context, p)),
              const SliverToBoxAdapter(child: SizedBox(height: 140)),
            ]),
            Align(alignment: Alignment.bottomCenter, child: BasketBar(storeId: widget.storeId)),
          ]),
        );
      },
    );
  }
}

/// CategoryScreen lists a category's products in its layout; shop-wise categories add a store row.
class CategoryScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const CategoryScreen({super.key, required this.categoryId});

  /// categoryId is the category.
  final int categoryId;

  @override
  ConsumerState<CategoryScreen> createState() => _CategoryScreenState();
}

/// _CategoryScreenState loads the category.
class _CategoryScreenState extends ConsumerState<CategoryScreen> {
  /// _load is the request.
  late Future<Map<String, dynamic>> _load = _fetch();

  /// _store limits the grid to one store (shop-wise categories), or null for all.
  String? _store;

  /// _fetch reads the category's products.
  Future<Map<String, dynamic>> _fetch() =>
      ref.read(apiProvider).get('/v1/categories/${widget.categoryId}/products', query: _near(ref.read(placeProvider)));

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return Loaded<Map<String, dynamic>>(
      future: _load,
      onRetry: () => setState(() { _load = _fetch(); }),
      skeleton: const GridSkeleton(),
      builder: (BuildContext c, Map<String, dynamic> out) {
        final CategoryInfo cat = CategoryInfo.fromJson(asMap(out['category']));
        final String layout = cat.layout.isEmpty ? 'aisle' : cat.layout;
        final bool dark = layout == 'pedestal';
        final List<Map<String, dynamic>> stores = asMapList(out['stores']);
        final List<ProductCard> all = asMapList(out['products']).map(ProductCard.fromJson).toList();
        final List<ProductCard> cards = _store == null ? all : all.where((ProductCard p) => p.offer.storeId == _store).toList();
        return PageFrame(
          title: cat.name.of(langCode),
          routeName: 'category',
          dark: dark,
          body: Stack(children: <Widget>[
            CustomScrollView(slivers: <Widget>[
              if (stores.length > 1)
                SliverToBoxAdapter(
                  child: SizedBox(
                    height: 48,
                    child: ListView(scrollDirection: Axis.horizontal, padding: EdgeInsets.symmetric(horizontal: t.space.lg), children: <Widget>[
                      HlChip(label: tr('All stores'), selected: _store == null, onTap: () => setState(() => _store = null)),
                      for (final Map<String, dynamic> s in stores)
                        Padding(
                          padding: EdgeInsets.only(left: t.space.sm),
                          child: HlChip(
                              label: asString(s['store_name']),
                              selected: _store == asString(s['store_id']),
                              onTap: () => setState(() => _store = asString(s['store_id']))),
                        ),
                    ]),
                  ),
                ),
              SliverToBoxAdapter(child: SizedBox(height: t.space.md)),
              if (cards.isEmpty)
                SliverToBoxAdapter(child: StateMessage(lottieKey: 'all.empty_search', title: tr('Nothing here right now.'), body: tr('Stores add stock every day.')))
              else
                ProductGrid(cards: cards, layout: layout, onOpen: (ProductCard p) => _openProduct(context, p)),
              const SliverToBoxAdapter(child: SizedBox(height: 140)),
            ]),
            const Align(alignment: Alignment.bottomCenter, child: BasketBar()),
          ]),
        );
      },
    );
  }
}
