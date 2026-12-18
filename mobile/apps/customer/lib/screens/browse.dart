// Browsing: the Categories tab (every service and its aisles), Search (trending slot, instant
// results, a mascot and a fallback slot when nothing matches), a store's page (header, the legal
// seller, the store's own Studio page and its products) and a category (a left rail of aisles,
// sort chips, a product grid with the category slots).

import 'dart:async';
import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import '../router.dart';
import '../shell.dart';
import '../state.dart';
import '../ui/basket_bar.dart';
import '../ui/common.dart';
import '../ui/routes.dart';
import '../ui/sdui_scope.dart';
import 'home.dart';

/// _near is the chosen place as query values (empty when no place yet).
Map<String, Object?> _near(Place? p) => p == null ? <String, Object?>{} : <String, Object?>{'lat': p.lat, 'lng': p.lng};

/// _grid draws product cards two to a row (three on wide phones).
Widget _grid(BuildContext context, List<ProductCard> cards, {String variant = 'zepto_compact', int? columns}) {
  return LayoutBuilder(builder: (BuildContext context, BoxConstraints box) {
    final int cols = columns ?? (box.maxWidth > 560 ? 3 : 2);
    const double gap = 10;
    final double w = (box.maxWidth - gap * (cols - 1)) / cols;
    return Wrap(spacing: gap, runSpacing: 16, children: <Widget>[for (final ProductCard c in cards) ProductTile(card: c, variant: variant, width: w)]);
  });
}

/// _GradientBar is the brand app bar used by browse pages.
class _GradientBar extends StatelessWidget implements PreferredSizeWidget {
  const _GradientBar({required this.title, required this.routeName, this.actions = const <Widget>[]});
  final String title;
  final String routeName;
  final List<Widget> actions;
  @override
  Size get preferredSize => const Size.fromHeight(kToolbarHeight);

  @override
  Widget build(BuildContext context) => AppBar(
        backgroundColor: HlBrand.violet,
        foregroundColor: Colors.white,
        elevation: 0,
        flexibleSpace: const DecoratedBox(decoration: BoxDecoration(gradient: LinearGradient(colors: HlBrand.header))),
        leading: IconButton(tooltip: tr('Back'), onPressed: () => goBack(context, routeName), icon: const Icon(FluentIcons.arrow_left_24_regular)),
        title: Text(title, maxLines: 1, overflow: TextOverflow.ellipsis, style: const TextStyle(fontWeight: FontWeight.w800, color: Colors.white)),
        actions: actions,
      );
}

// ---------------------------------------------------------------- Categories tab

/// ExploreScreen is the Categories tab: each service with its aisles, Zepto-style.
class ExploreScreen extends ConsumerWidget {
  /// Creates the tab.
  const ExploreScreen({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final HlColors c = context.hl.colors;
    final Experience? data = ref.watch(experienceProvider).data;
    final List<ServiceTab> tabs = data?.tabs ?? <ServiceTab>[];
    return SduiScope(
      child: Scaffold(
        backgroundColor: c.canvas,
        body: CustomScrollView(slivers: <Widget>[
          // Keeps shelf titles from scrolling under the status bar.
          SliverAppBar(pinned: true, toolbarHeight: 0, collapsedHeight: 0, expandedHeight: 0, backgroundColor: HlBrand.header.first,
              surfaceTintColor: Colors.transparent, automaticallyImplyLeading: false),
          SliverToBoxAdapter(
            child: Container(
              padding: const EdgeInsets.fromLTRB(16, 14, 16, 16),
              decoration: const BoxDecoration(gradient: LinearGradient(begin: Alignment.topCenter, end: Alignment.bottomCenter, colors: HlBrand.header), borderRadius: BorderRadius.vertical(bottom: Radius.circular(24))),
              child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                Row(children: <Widget>[
                  Expanded(
                    child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                      Semantics(header: true, child: Text(tr('All categories'), style: const TextStyle(color: Colors.white, fontSize: 26, fontWeight: FontWeight.w900, letterSpacing: -0.6))),
                      Text(tr('Everything HyperLocall does near you.'), style: TextStyle(color: Colors.white.withValues(alpha: 0.85), fontSize: 13)),
                    ]),
                  ),
                  const MascotView(pose: MascotPose.browseCategories, size: 84, motion: MascotMotion.float),
                ]),
                const SizedBox(height: 10),
                Pressable(
                  onTap: () => context.push('/search'),
                  child: Container(
                    height: 46,
                    padding: const EdgeInsets.symmetric(horizontal: 14),
                    decoration: BoxDecoration(color: Colors.white, borderRadius: BorderRadius.circular(14)),
                    child: Row(children: <Widget>[
                      const Icon(FluentIcons.search_24_regular, color: HlBrand.violet),
                      const SizedBox(width: 10),
                      Text(tr('Search products, stores and services'), style: const TextStyle(color: Color(0xFF5A5478), fontSize: 14)),
                    ]),
                  ),
                ),
              ]),
            ),
          ),
          if (data == null)
            const SliverToBoxAdapter(child: Padding(padding: EdgeInsets.all(16), child: ListSkeleton()))
          else ...<Widget>[
            // Shelves the Studio arranges ("Grocery & Kitchen", "Daily needs", "Shop by brand").
            // Cleared or paused, the tab falls back to each shopping vertical with its aisles.
            SliverToBoxAdapter(
              child: SlotView(
                slotKey: 'slot:explore:shelves',
                padding: const EdgeInsets.only(top: 4),
                loading: const Padding(padding: EdgeInsets.all(16), child: ListSkeleton()),
                fallback: Column(children: <Widget>[
                  for (final ServiceTab t in tabs)
                    if (verticalOf(t) == Vertical.retail) _ShopSection(tab: t),
                ]),
              ),
            ),
            // Services are booked, not shopped: one section, each vertical once.
            if (tabs.any((ServiceTab t) => verticalOf(t) != Vertical.retail))
              SliverToBoxAdapter(child: _ServicesSection(tabs: <ServiceTab>[for (final ServiceTab t in tabs) if (verticalOf(t) != Vertical.retail) t])),
          ],
          SliverToBoxAdapter(child: SizedBox(height: dockClearance(context) + 64)),
        ]),
      ),
    );
  }
}

/// _shelfTiles are the tiles of one shopping service: each aisle's sub-categories (Fruits,
/// Vegetables, Dairy…), or the aisle itself when it has none.
List<CategoryInfo> _shelfTiles(ServiceTab tab) {
  final List<CategoryInfo> top = <CategoryInfo>[for (final CategoryInfo c in tab.categories) if (c.parentId == null) c];
  final List<CategoryInfo> out = <CategoryInfo>[];
  for (final CategoryInfo t in top) {
    final List<CategoryInfo> kids = <CategoryInfo>[for (final CategoryInfo c in tab.categories) if (c.parentId == t.id) c];
    out.addAll(kids.isEmpty ? <CategoryInfo>[t] : kids);
  }
  return out;
}

/// _SectionTitle is a section's name with an optional "See all" link.
class _SectionTitle extends StatelessWidget {
  const _SectionTitle({required this.title, this.onAll});
  final String title;
  final VoidCallback? onAll;

  @override
  Widget build(BuildContext context) {
    final HlColors c = context.hl.colors;
    return Padding(
      padding: const EdgeInsets.fromLTRB(16, 20, 8, 10),
      child: Row(children: <Widget>[
        Expanded(child: Semantics(header: true, child: Text(title, style: TextStyle(color: c.ink, fontSize: 18, fontWeight: FontWeight.w900, letterSpacing: -0.3)))),
        if (onAll != null)
          TextButton(
            onPressed: onAll,
            style: TextButton.styleFrom(foregroundColor: HlBrand.headerEnd, visualDensity: VisualDensity.compact),
            child: Text(tr('See all'), style: const TextStyle(fontWeight: FontWeight.w800)),
          ),
      ]),
    );
  }
}

/// _GlassGrid lays glass tiles four to a row (five on wide phones).
class _GlassGrid extends StatelessWidget {
  const _GlassGrid({required this.children});
  final List<Widget> children;

  @override
  Widget build(BuildContext context) => Padding(
        padding: const EdgeInsets.symmetric(horizontal: 14),
        child: LayoutBuilder(builder: (BuildContext context, BoxConstraints box) {
          final int cols = box.maxWidth > 560 ? 5 : 4;
          const double gap = 10;
          final double w = (box.maxWidth - gap * (cols - 1)) / cols;
          return Wrap(spacing: gap, runSpacing: gap, children: <Widget>[for (final Widget t in children) SizedBox(width: w, child: t)]);
        }),
      );
}

/// _ShopSection is one shopping service ("Grocery & Kitchen") with its aisles as glass tiles.
class _ShopSection extends StatelessWidget {
  const _ShopSection({required this.tab});
  final ServiceTab tab;

  @override
  Widget build(BuildContext context) {
    final List<CategoryInfo> tiles = _shelfTiles(tab);
    if (tiles.isEmpty) {
      return const SizedBox.shrink();
    }
    return Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
      _SectionTitle(title: tab.title.of(langCode), onAll: () => context.push(tabRoute(tab))),
      _GlassGrid(children: <Widget>[
        for (final CategoryInfo c in tiles)
          GlassTile.custom(
            title: c.name.of(langCode),
            image: c.image,
            art: MascotView(pose: MascotPose.forService(tab.key), size: 56, motion: MascotMotion.still),
            onTap: () => context.push('/category/${c.id}'),
          ),
      ]),
    ]);
  }
}

/// _ServicesSection shows every booking and delivery-service vertical once, as glass tiles.
class _ServicesSection extends StatelessWidget {
  const _ServicesSection({required this.tabs});
  final List<ServiceTab> tabs;

  @override
  Widget build(BuildContext context) => Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
        _SectionTitle(title: tr('Home services & more')),
        _GlassGrid(children: <Widget>[
          for (final ServiceTab t in tabs)
            GlassTile.custom(
              title: t.title.of(langCode),
              image: t.icon,
              badge: t.testing ? tr('Testing') : '',
              art: MascotView(pose: MascotPose.forService(t.key), size: 56, motion: MascotMotion.still),
              onTap: () => context.push(tabRoute(t)),
            ),
        ]),
      ]);
}

// ---------------------------------------------------------------- Search

/// SearchScreen searches products near the place.
class SearchScreen extends ConsumerStatefulWidget {
  /// Creates Search with an optional first query.
  const SearchScreen({super.key, this.initial = '', this.brand = ''});

  /// initial is the query from a deep link.
  final String initial;

  /// brand limits the results to one brand id.
  final String brand;

  @override
  ConsumerState<SearchScreen> createState() => _SearchScreenState();
}

class _SearchScreenState extends ConsumerState<SearchScreen> {
  late final TextEditingController _q = TextEditingController(text: widget.initial);
  Timer? _debounce;
  Future<Map<String, dynamic>>? _results;
  String _asked = '';

  /// _suggestions are the as-you-type suggestions (categories, brands, products, popular terms).
  List<Map<String, dynamic>> _suggestions = <Map<String, dynamic>>[];
  int _suggestAsk = 0;

  /// _trending are the tags searched most nearby this week.
  late final Future<Map<String, dynamic>> _trending =
      ref.read(apiProvider).get('/v1/tags/trending', query: _near(ref.read(placeProvider))).catchError((Object _) => <String, dynamic>{});

  /// _recent are this phone's last searches, newest first (kept on the phone only).
  List<String> _recent = <String>[];
  static const String _recentKey = 'search.recent';

  Future<void> _loadRecent() async {
    try {
      final String? raw = await ref.read(servicesProvider).cache.read(_recentKey);
      final Object? list = raw == null ? null : jsonDecode(raw);
      if (mounted && list is List) {
        setState(() => _recent = <String>[for (final Object? e in list) if (e is String && e.isNotEmpty) e]);
      }
    } catch (_) {
      // No history is fine.
    }
  }

  void _remember(String q) {
    final List<String> next = <String>[q, for (final String r in _recent) if (r.toLowerCase() != q.toLowerCase()) r].take(8).toList();
    _recent = next;
    ref.read(servicesProvider).cache.write(_recentKey, jsonEncode(next)).catchError((Object _) {});
  }

  void _forget() {
    setState(() => _recent = <String>[]);
    ref.read(servicesProvider).cache.remove(_recentKey).catchError((Object _) {});
  }

  Future<void> _suggest(String q) async {
    final String clean = q.trim();
    final int ask = ++_suggestAsk;
    if (clean.isEmpty) {
      setState(() => _suggestions = <Map<String, dynamic>>[]);
      return;
    }
    try {
      final Map<String, dynamic> out = await ref.read(apiProvider).get('/v1/search/suggest', query: <String, Object?>{'q': clean, ..._near(ref.read(placeProvider))});
      if (mounted && ask == _suggestAsk) {
        setState(() => _suggestions = asMapList(out['items']).take(7).toList());
      }
    } catch (_) {
      // Suggestions are a nicety; the search itself still runs.
    }
  }

  /// _open follows a suggestion: a category, brand or product opens; a term searches.
  void _open(Map<String, dynamic> x) {
    final String id = asString(x['id']);
    setState(() => _suggestions = <Map<String, dynamic>>[]);
    switch (asString(x['kind'])) {
      case 'category':
        context.push('/category/$id');
      case 'brand':
        context.push('/search?brand=${Uri.encodeComponent(id)}');
      case 'product':
        context.push('/product/$id');
      default:
        _q.text = asString(x['label']);
        _run(_q.text);
    }
  }

  @override
  void initState() {
    super.initState();
    _loadRecent();
    if (widget.initial.trim().isNotEmpty || widget.brand.isNotEmpty) {
      _run(widget.initial);
    }
  }

  @override
  void dispose() {
    _q.dispose();
    _debounce?.cancel();
    super.dispose();
  }

  /// _barcode opens the product with this barcode number (8, 12, 13 or 14 digits typed or pasted).
  Future<bool> _barcode(String clean) async {
    if (!RegExp(r'^(\d{8}|\d{12,14})$').hasMatch(clean)) {
      return false;
    }
    try {
      final Map<String, dynamic> out = await ref.read(apiProvider).get('/v1/barcodes/${Uri.encodeComponent(clean)}');
      final String id = asString(out['product_id']);
      if (id.isNotEmpty && mounted) {
        context.push('/product/$id');
        return true;
      }
    } catch (_) {
      // Not a known barcode: search it as text.
    }
    return false;
  }

  void _run(String q) {
    final String clean = q.trim();
    _barcode(clean);
    if (clean.length >= 2) {
      Telemetry.instance.signal('search', page: 'search', name: clean);
      _remember(clean);
    }
    setState(() {
      _asked = clean;
      _results = clean.length < 2 && widget.brand.isEmpty
          ? null
          : ref.read(apiProvider).get('/v1/search', query: <String, Object?>{
              if (clean.isNotEmpty) 'q': clean,
              if (widget.brand.isNotEmpty) 'brand': widget.brand,
              ..._near(ref.read(placeProvider)),
            });
    });
  }

  void _typed(String q) {
    _debounce?.cancel();
    _suggest(q);
    _debounce = Timer(const Duration(milliseconds: 300), () => _run(q));
  }

  @override
  Widget build(BuildContext context) {
    final HlColors c = context.hl.colors;
    return SduiScope(
      child: Scaffold(
        backgroundColor: c.canvas,
        appBar: AppBar(
          backgroundColor: HlBrand.violet,
          elevation: 0,
          flexibleSpace: const DecoratedBox(decoration: BoxDecoration(gradient: LinearGradient(colors: HlBrand.header))),
          leading: IconButton(tooltip: tr('Back'), onPressed: () => goBack(context, 'search'), icon: const Icon(FluentIcons.arrow_left_24_regular, color: Colors.white)),
          titleSpacing: 0,
          title: Padding(
            padding: const EdgeInsets.only(right: 12),
            child: Container(
              height: 44,
              decoration: BoxDecoration(color: Colors.white, borderRadius: BorderRadius.circular(12)),
              child: TextField(
                controller: _q,
                autofocus: widget.initial.isEmpty && widget.brand.isEmpty,
                onChanged: _typed,
                onSubmitted: (String q) {
                  setState(() => _suggestions = <Map<String, dynamic>>[]);
                  _run(q);
                },
                textInputAction: TextInputAction.search,
                style: const TextStyle(color: HlBrand.indigo, fontSize: 15),
                decoration: InputDecoration(
                  border: InputBorder.none,
                  hintText: tr('Search for atta, earphones, sofa…'),
                  hintStyle: const TextStyle(color: Color(0xFF5A5478)),
                  prefixIcon: const Icon(FluentIcons.search_24_regular, color: HlBrand.violet),
                  suffixIcon: _q.text.isEmpty
                      ? null
                      : IconButton(
                          tooltip: tr('Clear'),
                          icon: const Icon(FluentIcons.dismiss_24_regular, color: HlBrand.violet, size: 18),
                          onPressed: () {
                            _q.clear();
                            _run('');
                          },
                        ),
                ),
              ),
            ),
          ),
        ),
        body: Stack(children: <Widget>[
          if (_results == null)
            ListView(padding: const EdgeInsets.only(bottom: 120), children: <Widget>[
              if (_recent.isNotEmpty) ...<Widget>[
                _SearchHeading(title: tr('Recent searches'), action: tr('Clear'), onAction: _forget),
                SizedBox(
                  height: 38,
                  child: ListView(scrollDirection: Axis.horizontal, padding: const EdgeInsets.symmetric(horizontal: 14), children: <Widget>[
                    for (final String r in _recent)
                      Padding(
                        padding: const EdgeInsets.only(right: 8),
                        child: ActionChip(
                          avatar: Icon(FluentIcons.history_24_regular, size: 16, color: c.muted),
                          label: Text(r),
                          backgroundColor: c.surface,
                          side: const BorderSide(color: HlBrand.lavenderLine),
                          shape: const StadiumBorder(),
                          labelStyle: TextStyle(color: c.ink, fontWeight: FontWeight.w600),
                          onPressed: () {
                            _q.text = r;
                            _run(r);
                          },
                        ),
                      ),
                  ]),
                ),
              ],
              const SlotView(slotKey: 'slot:search:pre_trending'),
              FutureBuilder<Map<String, dynamic>>(
                future: _trending,
                builder: (BuildContext _, AsyncSnapshot<Map<String, dynamic>> snap) {
                  final List<Map<String, dynamic>> tags = asMapList(snap.data?['tags']);
                  if (tags.isEmpty) {
                    return const SizedBox.shrink();
                  }
                  return Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                    _SearchHeading(title: tr('Trending near you')),
                    Padding(
                      padding: const EdgeInsets.symmetric(horizontal: 14),
                      child: Wrap(spacing: 8, runSpacing: 8, children: <Widget>[
                        for (final Map<String, dynamic> g in tags.take(12))
                          ActionChip(
                            avatar: const Icon(FluentIcons.arrow_trending_24_regular, size: 16, color: HlBrand.headerEnd),
                            label: Text('#${asString(g['label_$langCode'], asString(g['label_en'], asString(g['label'], asString(g['slug']))))}'),
                            backgroundColor: HlBrand.lavender,
                            side: BorderSide.none,
                            shape: const StadiumBorder(),
                            labelStyle: const TextStyle(color: HlBrand.headerEnd, fontWeight: FontWeight.w700),
                            onPressed: () {
                              Telemetry.instance.event('click', 'tag', asString(g['slug']), slot: 'search');
                              context.push('/tag/${asString(g['slug'])}');
                            },
                          ),
                      ]),
                    ),
                  ]);
                },
              ),
              // Popular aisles as picture tiles (the ones with pictures, from every shopping service).
              Builder(builder: (BuildContext context) {
                final List<CategoryInfo> aisles = <CategoryInfo>[
                  for (final ServiceTab t in ref.watch(experienceProvider).data?.tabs ?? const <ServiceTab>[])
                    if (verticalOf(t) == Vertical.retail)
                      for (final CategoryInfo a in _shelfTiles(t))
                        if (a.image != null) a,
                ].take(8).toList();
                if (aisles.isEmpty) {
                  return const SizedBox.shrink();
                }
                return Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                  _SearchHeading(title: tr('Popular aisles')),
                  _GlassGrid(children: <Widget>[
                    for (final CategoryInfo a in aisles)
                      GlassTile.custom(title: a.name.of(langCode), image: a.image, onTap: () => context.push('/category/${a.id}')),
                  ]),
                ]);
              }),
              // Popular products nearby, three to a row.
              _SearchHeading(title: tr('Popular near you')),
              const SduiBlockView(
                block: SduiBlock(
                  id: 'search-popular',
                  type: 'product_grid_section',
                  cardVariant: 'zepto_compact',
                  props: <String, dynamic>{'columns': 3},
                  dataRef: <String, dynamic>{'kind': 'dynamic', 'rule': 'bestsellers', 'limit': 12},
                ),
              ),
            ])
          else
            Loaded<Map<String, dynamic>>(
              future: _results,
              onRetry: () => _run(_q.text),
              skeleton: const GridSkeleton(),
              builder: (BuildContext context, Map<String, dynamic> out) {
                final List<ProductCard> cards = asMapList(out['products']).map(ProductCard.fromJson).toList();
                final List<String> also = (out['also_searched'] as List<dynamic>? ?? <dynamic>[]).map((Object? e) => asString(e)).toList();
                if (cards.isEmpty) {
                  return ListView(padding: const EdgeInsets.only(bottom: 120), children: <Widget>[
                    Padding(
                      padding: const EdgeInsets.only(top: 24),
                      child: StateMessage(lottieKey: 'all.empty_search', title: tr('Nothing found for “{trim}”.', {'trim': _asked}), body: tr('Check the spelling or try a shorter word.')),
                    ),
                    SlotView(slotKey: 'slot:search:zero_results', slotContext: <String, dynamic>{'search_query': _asked}),
                  ]);
                }
                return ListView(padding: const EdgeInsets.fromLTRB(12, 12, 12, 140), children: <Widget>[
                  if (also.isNotEmpty)
                    Padding(
                      padding: const EdgeInsets.only(bottom: 12),
                      child: Wrap(spacing: 8, runSpacing: 8, children: <Widget>[
                        for (final String a in also.take(6))
                          ActionChip(
                            label: Text(a),
                            avatar: const Icon(FluentIcons.arrow_trending_24_regular, size: 16, color: HlBrand.violet),
                            onPressed: () {
                              _q.text = a;
                              _run(a);
                            },
                          ),
                      ]),
                    ),
                  Text(tr('{n} results', {'n': '${cards.length}'}), style: TextStyle(color: c.muted, fontSize: 12.5, fontWeight: FontWeight.w600)),
                  const SizedBox(height: 10),
                  _grid(context, cards),
                ]);
              },
            ),
          const Positioned(left: 0, right: 0, bottom: 0, child: CartBar()),
          // As-you-type suggestions drop down over the results.
          if (_suggestions.isNotEmpty)
            Positioned(
              left: 0,
              right: 0,
              top: 0,
              child: Material(
                color: c.surface,
                elevation: 6,
                shadowColor: HlBrand.indigo.withValues(alpha: 0.2),
                borderRadius: const BorderRadius.vertical(bottom: Radius.circular(18)),
                child: Column(mainAxisSize: MainAxisSize.min, children: <Widget>[
                  for (final Map<String, dynamic> x in _suggestions)
                    ListTile(
                      dense: true,
                      leading: Icon(
                        switch (asString(x['kind'])) {
                          'category' => FluentIcons.grid_24_regular,
                          'brand' => FluentIcons.tag_24_regular,
                          'product' => FluentIcons.box_24_regular,
                          _ => FluentIcons.search_24_regular,
                        },
                        color: ctaEnd,
                        size: 20,
                      ),
                      title: Text(asString(x['label']), style: TextStyle(color: c.ink, fontWeight: FontWeight.w700)),
                      subtitle: asString(x['sub']).isEmpty ? null : Text(asString(x['sub']), style: TextStyle(color: c.muted, fontSize: 12)),
                      trailing: const Icon(FluentIcons.arrow_up_left_24_regular, size: 18),
                      onTap: () => _open(x),
                    ),
                ]),
              ),
            ),
        ]),
      ),
    );
  }
}

// ---------------------------------------------------------------- Store page

/// StoreScreen is one store: its header, the legal seller and licences, the store's Studio page and
/// its products.
class StoreScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const StoreScreen({super.key, required this.storeId});

  /// storeId is the store.
  final String storeId;

  @override
  ConsumerState<StoreScreen> createState() => _StoreScreenState();
}

class _StoreScreenState extends ConsumerState<StoreScreen> {
  late Future<(Map<String, dynamic>, List<ProductCard>)> _load = _fetch();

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
    final HlColors c = context.hl.colors;
    final AsyncValue<SduiScreen> page = ref.watch(storeScreenProvider(widget.storeId));
    // Store pages share the app's one look; the store's Studio palette does not recolour it.
    const ScreenTheme theme = ScreenTheme.brand;
    return SduiScope(
      storeId: widget.storeId,
      theme: theme,
      child: Loaded<(Map<String, dynamic>, List<ProductCard>)>(
        future: _load,
        onRetry: () => setState(() => _load = _fetch()),
        builder: (BuildContext context, (Map<String, dynamic>, List<ProductCard>) v) {
          final Map<String, dynamic> store = asMap(v.$1['store']);
          final Map<String, dynamic> seller = asMap(v.$1['seller']);
          final List<Map<String, dynamic>> licences = asMapList(v.$1['licences']);
          final bool open = asBool(store['open_now']);
          final List<Color> g = theme.gradient.length >= 2 ? theme.gradient : HlBrand.header;
          final double top = MediaQuery.paddingOf(context).top;
          final List<SduiBlock> studio = page.value?.blocks.where((SduiBlock b) => b.type != 'merchant_header_card').toList() ?? const <SduiBlock>[];
          return Scaffold(
            backgroundColor: c.canvas,
            body: Stack(children: <Widget>[
              CustomScrollView(slivers: <Widget>[
                SliverToBoxAdapter(
                  child: Container(
                    padding: EdgeInsets.fromLTRB(8, top + 4, 16, 64),
                    decoration: BoxDecoration(gradient: LinearGradient(begin: Alignment.topCenter, end: Alignment.bottomCenter, colors: g)),
                    child: Row(children: <Widget>[
                      IconButton(tooltip: tr('Back'), onPressed: () => goBack(context, 'store'), icon: Icon(FluentIcons.arrow_left_24_regular, color: theme.headerText)),
                      const Spacer(),
                      IconButton(tooltip: tr('Search'), onPressed: () => context.push('/search'), icon: Icon(FluentIcons.search_24_regular, color: theme.headerText)),
                    ]),
                  ),
                ),
                SliverToBoxAdapter(
                  child: Transform.translate(
                    offset: const Offset(0, -52),
                    child: Container(
                      margin: const EdgeInsets.symmetric(horizontal: 12),
                      padding: const EdgeInsets.all(14),
                      decoration: BoxDecoration(color: c.surface, borderRadius: BorderRadius.circular(22), boxShadow: context.hl.softShadow),
                      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                        Row(children: <Widget>[
                          Expanded(
                            child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                              Row(children: <Widget>[
                                Flexible(child: Text(asString(store['name']), maxLines: 2, overflow: TextOverflow.ellipsis, style: TextStyle(color: c.ink, fontSize: 21, fontWeight: FontWeight.w900))),
                                const SizedBox(width: 4),
                                const Icon(FluentIcons.checkmark_starburst_24_filled, size: 18, color: ctaEnd),
                              ]),
                              const SizedBox(height: 4),
                              Wrap(spacing: 8, crossAxisAlignment: WrapCrossAlignment.center, children: <Widget>[
                                StatusPill(text: open ? tr('Open now') : tr('Closed now'), colour: open ? c.success : c.muted),
                                if (asInt(store['rating_count']) > 0)
                                  Row(mainAxisSize: MainAxisSize.min, children: <Widget>[
                                    const Icon(FluentIcons.star_24_filled, size: 15, color: Color(0xFFE8A400)),
                                    Text(' ${formatRating(asInt(store['rating_avg_x100']))} (${asInt(store['rating_count'])})', style: TextStyle(color: c.ink2, fontWeight: FontWeight.w700, fontSize: 12.5)),
                                  ]),
                              ]),
                            ]),
                          ),
                          MascotView(pose: open ? MascotPose.storeOpen : MascotPose.storeClosed, size: 72, motion: MascotMotion.float),
                        ]),
                        if (asString(store['description']).isNotEmpty) Padding(padding: const EdgeInsets.only(top: 8), child: Text(asString(store['description']), style: TextStyle(color: c.ink2, fontSize: 13.5))),
                        if (!open && asBool(store['takes_scheduled'])) Padding(padding: const EdgeInsets.only(top: 6), child: Text(tr('You can still order for a later slot.'), style: TextStyle(color: c.muted, fontSize: 12))),
                        const Divider(height: 22),
                        // The legal seller and their details are always shown (E-Commerce Rules 2020).
                        Text(tr('Seller'), style: TextStyle(color: c.muted, fontSize: 11.5, fontWeight: FontWeight.w700)),
                        Text(asString(seller['name']), style: TextStyle(color: c.ink, fontWeight: FontWeight.w700)),
                        if (asString(seller['address']).isNotEmpty) Text(asString(seller['address']), style: TextStyle(color: c.muted, fontSize: 12)),
                        if (asString(seller['gstin']).isNotEmpty) Text('GSTIN ${asString(seller['gstin'])}', style: TextStyle(color: c.muted, fontSize: 12)),
                        for (final Map<String, dynamic> l in licences) Text(tr('{kind} licence {number}', {'kind': asString(l['kind']).toUpperCase(), 'number': asString(l['number'])}), style: TextStyle(color: c.muted, fontSize: 12)),
                      ]),
                    ),
                  ),
                ),
                if (studio.isNotEmpty)
                  ...sduiSlivers(SduiScreen(slug: 'home', blocks: studio, hydrated: page.value!.hydrated, theme: theme))
                else ...<Widget>[
                  SliverToBoxAdapter(child: BlockHeader(title: tr('Products'))),
                  if (v.$2.isEmpty)
                    SliverToBoxAdapter(child: StateMessage(lottieKey: 'cust.store.closed', title: tr('No products listed right now.')))
                  else
                    SliverPadding(padding: const EdgeInsets.symmetric(horizontal: 12), sliver: SliverToBoxAdapter(child: _grid(context, v.$2))),
                ],
                if (studio.isNotEmpty && v.$2.isNotEmpty) ...<Widget>[
                  SliverToBoxAdapter(child: BlockHeader(title: tr('All products'))),
                  SliverPadding(padding: const EdgeInsets.symmetric(horizontal: 12), sliver: SliverToBoxAdapter(child: _grid(context, v.$2))),
                ],
                const SliverToBoxAdapter(child: SizedBox(height: 140)),
              ]),
              Positioned(left: 0, right: 0, bottom: 0, child: CartBar(storeId: widget.storeId)),
            ]),
          );
        },
      ),
    );
  }
}

// ---------------------------------------------------------------- Category

/// CategoryScreen is a category, Zepto-style: the service's aisles in a left rail, sort chips, the
/// category's top banner slot, the products, and a sponsored rail after the fourth row.
class CategoryScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const CategoryScreen({super.key, required this.categoryId});

  /// categoryId is the category.
  final int categoryId;

  @override
  ConsumerState<CategoryScreen> createState() => _CategoryScreenState();
}

/// _Aisle is one entry of the category page's left rail.
class _Aisle {
  const _Aisle(this.id, this.title, this.image);
  final int id;
  final String title;
  final MediaView? image;
}

/// _railFor is the left rail for a category: the aisle with its sub-categories ("All" first) when
/// it has any, the parent with its sub-categories when it is one, else every aisle of its service.
List<_Aisle> _railFor(List<ServiceTab> tabs, int id) {
  for (final ServiceTab t in tabs) {
    final CategoryInfo? me = t.categories.where((CategoryInfo c) => c.id == id).firstOrNull;
    if (me == null) {
      continue;
    }
    final int head = me.parentId ?? me.id;
    final CategoryInfo? parent = t.categories.where((CategoryInfo c) => c.id == head).firstOrNull;
    final List<CategoryInfo> kids = <CategoryInfo>[for (final CategoryInfo c in t.categories) if (c.parentId == head) c];
    if (kids.isNotEmpty && parent != null) {
      return <_Aisle>[
        _Aisle(parent.id, tr('All'), parent.image),
        for (final CategoryInfo c in kids) _Aisle(c.id, c.name.of(langCode), c.image),
      ];
    }
    return <_Aisle>[for (final CategoryInfo c in t.categories) if (c.parentId == null) _Aisle(c.id, c.name.of(langCode), c.image)];
  }
  return const <_Aisle>[];
}

/// _AisleRail is the category page's left rail: round pictures with names, the open one lifted on
/// white with a gradient edge.
class _AisleRail extends StatelessWidget {
  const _AisleRail({required this.aisles, required this.selected, required this.onPick});
  final List<_Aisle> aisles;
  final int selected;
  final ValueChanged<int> onPick;

  @override
  Widget build(BuildContext context) {
    final HlColors c = context.hl.colors;
    return Container(
      width: 84,
      color: c.isNight ? c.surface : const Color(0xFFF4F1FC),
      child: ListView.builder(
        padding: const EdgeInsets.only(bottom: 140),
        itemCount: aisles.length,
        itemBuilder: (BuildContext context, int i) {
          final _Aisle a = aisles[i];
          final bool on = a.id == selected;
          return Semantics(
            button: true,
            selected: on,
            label: a.title,
            child: InkWell(
              onTap: () => onPick(a.id),
              child: AnimatedContainer(
                duration: const Duration(milliseconds: 200),
                padding: const EdgeInsets.symmetric(vertical: 10, horizontal: 6),
                decoration: BoxDecoration(color: on ? c.surface : Colors.transparent),
                child: Row(children: <Widget>[
                  AnimatedContainer(
                    duration: const Duration(milliseconds: 200),
                    width: 4,
                    height: on ? 64 : 0,
                    decoration: const BoxDecoration(
                      gradient: LinearGradient(begin: Alignment.topCenter, end: Alignment.bottomCenter, colors: HlBrand.header),
                      borderRadius: BorderRadius.horizontal(right: Radius.circular(4)),
                    ),
                  ),
                  Expanded(
                    child: Column(children: <Widget>[
                      AnimatedScale(
                        duration: const Duration(milliseconds: 200),
                        scale: on ? 1.08 : 1,
                        child: SizedBox(width: 52, height: 52, child: ClipRRect(borderRadius: BorderRadius.circular(14), child: HlMedia(a.image, fit: BoxFit.cover, background: Colors.white))),
                      ),
                      const SizedBox(height: 4),
                      Text(a.title, maxLines: 2, textAlign: TextAlign.center, overflow: TextOverflow.ellipsis,
                          style: TextStyle(color: on ? HlBrand.indigo : c.ink2, fontSize: 11, fontWeight: on ? FontWeight.w800 : FontWeight.w600, height: 1.15)),
                    ]),
                  ),
                ]),
              ),
            ),
          );
        },
      ),
    );
  }
}

class _CategoryScreenState extends ConsumerState<CategoryScreen> {
  late int _id = widget.categoryId;
  String _sort = '';
  String? _store;
  bool _offers = false;
  late Future<Map<String, dynamic>> _load = _fetch();
  Future<Hydration>? _aisles;
  Future<Map<String, dynamic>>? _sorts;

  Future<Map<String, dynamic>> _fetch() => ref.read(apiProvider).get('/v1/categories/$_id/products', query: <String, Object?>{
        ..._near(ref.read(placeProvider)),
        if (_sort.isNotEmpty) 'sort': _sort,
      });

  void _open(int id) {
    if (id == _id) {
      return;
    }
    setState(() {
      _id = id;
      _store = null;
      _offers = false;
      _sort = '';
      _sorts = null;
      _load = _fetch();
    });
  }

  @override
  Widget build(BuildContext context) {
    final HlColors c = context.hl.colors;
    return SduiScope(
      child: Loaded<Map<String, dynamic>>(
        future: _load,
        onRetry: () => setState(() => _load = _fetch()),
        builder: (BuildContext context, Map<String, dynamic> out) {
          final Map<String, dynamic> cat = asMap(out['category']);
          final String service = asString(cat['service_key']);
          final String name = asString(cat['name_$langCode'], asString(cat['name_en']));
          final List<ProductCard> all = asMapList(out['products']).map(ProductCard.fromJson).toList();
          final List<Map<String, dynamic>> stores = asMapList(out['stores']);
          final List<ProductCard> cards = <ProductCard>[
            for (final ProductCard p in all)
              if ((_store == null || p.offer.storeId == _store) && (!_offers || p.offer.discountBp > 0)) p,
          ];
          final List<_Aisle> rail = _railFor(ref.watch(experienceProvider).data?.tabs ?? const <ServiceTab>[], _id);
          final SduiHost host = SduiHost.of(context);
          _aisles ??= service.isEmpty ? null : host.repo.hydrate(<String, dynamic>{'kind': 'categories', 'vertical': service, 'limit': 30}, host.place);
          _sorts ??= ref.read(apiProvider).get('/v1/categories/$_id/sorts', query: _near(ref.read(placeProvider))).catchError((Object _) => <String, dynamic>{});
          return Scaffold(
            backgroundColor: c.canvas,
            appBar: _GradientBar(
              title: name,
              routeName: 'category',
              actions: <Widget>[IconButton(tooltip: tr('Search'), onPressed: () => context.push('/search'), icon: const Icon(FluentIcons.search_24_regular))],
            ),
            body: Stack(children: <Widget>[
              Row(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                // Left rail: the aisle's sub-categories ("All" first), else the service's aisles.
                if (rail.length > 1)
                  _AisleRail(aisles: rail, selected: _id, onPick: _open)
                else
                  FutureBuilder<Hydration>(
                    future: _aisles,
                    builder: (BuildContext context, AsyncSnapshot<Hydration> snap) {
                      final List<_Aisle> aisles = <_Aisle>[
                        for (final SduiTile a in snap.data?.categories ?? const <SduiTile>[]) _Aisle(int.tryParse(a.id) ?? 0, a.title, a.image),
                      ];
                      return aisles.length < 2 ? const SizedBox.shrink() : _AisleRail(aisles: aisles, selected: _id, onPick: _open);
                    },
                  ),
                Expanded(
                  child: ListView(padding: const EdgeInsets.only(bottom: 140), children: <Widget>[
                    FutureBuilder<Map<String, dynamic>>(
                      future: _sorts,
                      builder: (BuildContext context, AsyncSnapshot<Map<String, dynamic>> snap) {
                        final List<Map<String, dynamic>> sorts = asMapList(snap.data?['sorts']);
                        final String current = _sort.isEmpty ? asString(out['sort']) : _sort;
                        return SizedBox(
                          height: 50,
                          child: ListView(scrollDirection: Axis.horizontal, padding: const EdgeInsets.fromLTRB(10, 10, 10, 4), children: <Widget>[
                            Padding(
                              padding: const EdgeInsets.only(right: 6),
                              child: FilterChip(
                                avatar: Icon(FluentIcons.ticket_diagonal_24_regular, size: 16, color: _offers ? HlBrand.headerEnd : c.muted),
                                label: Text(tr('Offers')),
                                selected: _offers,
                                showCheckmark: false,
                                selectedColor: HlBrand.lavender,
                                onSelected: (bool on) => setState(() => _offers = on),
                              ),
                            ),
                            for (final Map<String, dynamic> s in sorts)
                              Padding(
                                padding: const EdgeInsets.only(right: 6),
                                child: ChoiceChip(
                                  label: Text(asString(s['label_$langCode'], asString(s['label']))),
                                  selected: current == asString(s['key']),
                                  selectedColor: HlBrand.lavender,
                                  onSelected: (_) => setState(() {
                                    _sort = asString(s['key']);
                                    _load = _fetch();
                                  }),
                                ),
                              ),
                            if (stores.length > 1) ...<Widget>[
                              const SizedBox(width: 6),
                              ChoiceChip(label: Text(tr('All stores')), selected: _store == null, onSelected: (_) => setState(() => _store = null)),
                              for (final Map<String, dynamic> s in stores)
                                Padding(
                                  padding: const EdgeInsets.only(left: 6),
                                  child: ChoiceChip(
                                    label: Text(asString(s['store_name'])),
                                    selected: _store == asString(s['store_id']),
                                    onSelected: (_) => setState(() => _store = asString(s['store_id'])),
                                  ),
                                ),
                            ],
                          ]),
                        );
                      },
                    ),
                    SlotView(slotKey: 'slot:plp:top_banner', slotContext: <String, dynamic>{'category_id': _id}),
                    // Brands sold in this aisle, or a hand-made shelf, arranged in the Studio.
                    SlotView(slotKey: 'slot:plp:brand_shelf', slotContext: <String, dynamic>{'category_id': _id}),
                    if (cards.isEmpty)
                      Padding(padding: const EdgeInsets.only(top: 30), child: StateMessage(lottieKey: 'cust.browse.no_stores_nearby', title: tr('Nothing here near you yet.')))
                    else ...<Widget>[
                      Padding(padding: const EdgeInsets.fromLTRB(10, 10, 10, 0), child: _grid(context, cards.take(8).toList(), columns: 2)),
                      SlotView(slotKey: 'slot:plp:mid_sponsored', slotContext: <String, dynamic>{'category_id': _id}),
                      if (cards.length > 8) Padding(padding: const EdgeInsets.fromLTRB(10, 14, 10, 0), child: _grid(context, cards.skip(8).toList(), columns: 2)),
                    ],
                  ]),
                ),
              ]),
              // The Studio's small tip, pointing at the aisle rail.
              Positioned(
                left: 60,
                right: 12,
                top: 56,
                child: SlotTip(slotKey: 'slot:plp:tip', page: 'plp', slotContext: <String, dynamic>{'category_id': _id}, pointerFromLeft: 14),
              ),
              const Positioned(left: 0, right: 0, bottom: 0, child: CartBar()),
            ]),
          );
        },
      ),
    );
  }
}

/// _SearchHeading is a section title on the search page, with an optional action ("Clear").
class _SearchHeading extends StatelessWidget {
  const _SearchHeading({required this.title, this.action = '', this.onAction});
  final String title;
  final String action;
  final VoidCallback? onAction;

  @override
  Widget build(BuildContext context) {
    final HlColors c = context.hl.colors;
    return Padding(
      padding: const EdgeInsets.fromLTRB(16, 18, 8, 8),
      child: Row(children: <Widget>[
        Expanded(child: Semantics(header: true, child: Text(title, style: TextStyle(color: c.ink, fontSize: 17, fontWeight: FontWeight.w900, letterSpacing: -0.2)))),
        if (action.isNotEmpty && onAction != null)
          TextButton(
            onPressed: onAction,
            style: TextButton.styleFrom(foregroundColor: HlBrand.headerEnd, visualDensity: VisualDensity.compact),
            child: Text(action, style: const TextStyle(fontWeight: FontWeight.w700)),
          ),
      ]),
    );
  }
}
