// Home and every Studio page. Home is the quick-commerce shell: a gradient header (address, live
// search hints, profile), the sticky top tabs from the Studio's app_top_tabs document, and the
// selected tab's Studio page below; changing tab cross-fades the header to that page's palette.
// Service pages (v/{key}), campaign and festival pages (/p/{slug}) and tag/collection lists are
// Studio pages too, drawn by StudioPage.

import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import 'help.dart';
import '../router.dart';
import '../shell.dart';
import '../state.dart';
import '../ui/basket_bar.dart';
import '../ui/common.dart';
import '../ui/sdui_scope.dart';

/// _place is the Studio place for the chosen delivery place.
SduiPlace _place(Place? p) => SduiPlace(p?.lat ?? 0, p?.lng ?? 0);

/// screenProvider loads one Studio page (cached copy first, then the server's).
final screenProvider = FutureProvider.family<SduiScreen, String>((Ref ref, String slug) async {
  final Place? place = ref.watch(placeProvider);
  final SduiRepo repo = ref.watch(sduiRepoProvider);
  final SduiPlace at = _place(place);
  try {
    return await repo.screen(slug, at);
  } on ApiError {
    final SduiScreen? cached = await repo.cached(slug, at);
    if (cached != null) {
      return cached;
    }
    rethrow;
  }
});

/// storeScreenProvider loads a store's Studio page.
final storeScreenProvider = FutureProvider.family<SduiScreen, String>((Ref ref, String storeId) async {
  final Place? place = ref.watch(placeProvider);
  return ref.watch(sduiRepoProvider).screen('home', _place(place), storeId: storeId);
});

/// HomeScreen is the Home tab.
class HomeScreen extends ConsumerStatefulWidget {
  /// Creates the screen.
  const HomeScreen({super.key});

  @override
  ConsumerState<HomeScreen> createState() => _HomeScreenState();
}

class _HomeScreenState extends ConsumerState<HomeScreen> {
  int _tab = 0;

  /// _heroColour is the colour of the slide the header hero shows (null = the brand gradient).
  Color? _heroColour;

  /// _blended is the header look taken from a hero slide's colour: the colour at the bottom (where
  /// the photo melts in), a slightly deeper shade under the status bar, and text that reads on it.
  static ScreenTheme _blended(Color c) => ScreenTheme(
        light: ScreenTheme.brand.light,
        dark: ScreenTheme.brand.dark,
        gradient: <Color>[Color.lerp(c, Colors.black, 0.12)!, c],
        onGradient: c.computeLuminance() > 0.55 ? HlBrand.indigo : Colors.white,
      );

  @override
  Widget build(BuildContext context) {
    final AsyncValue<SduiScreen> tabsDoc = ref.watch(screenProvider('app_top_tabs'));
    final List<NavTabItem> tabs = tabsDoc.value?.tabs ?? const <NavTabItem>[NavTabItem(serviceKey: 'all', label: 'All', paletteId: 'hyperlocall')];
    final int at = _tab.clamp(0, tabs.length - 1);
    final String slug = tabs[at].slug;
    final AsyncValue<SduiScreen> page = ref.watch(screenProvider(slug));
    // One fixed look on every tab (the brand's blue to purple): pages keep their blocks and their
    // palettes do not recolour the app. The one exception is the Studio's choice: a page whose first
    // block is a carousel set to blend with the header draws it inside the header, and the header
    // takes each slide's colour, so header and hero read as one picture.
    final SduiBlock? hero = page.value == null ? null : headerHeroOf(page.value!);
    final ScreenTheme theme = hero != null && _heroColour != null ? _blended(_heroColour!) : ScreenTheme.brand;
    return SduiScope(
      theme: theme,
      child: Scaffold(
        backgroundColor: context.hl.colors.canvas,
        // A fixed strip in the header colour sits behind the status bar; the page scrolls below it,
        // so the pinned tabs stop under the clock instead of behind it.
        body: Column(
          children: <Widget>[
            // The page's Studio popup (or the home ad) opens once the page has loaded.
            PagePopups(page: 'tab:$slug', screen: page.value, slotKey: at == 0 ? 'slot:home:popup' : null),
            AnimatedContainer(duration: const Duration(milliseconds: 500), height: MediaQuery.paddingOf(context).top, color: theme.gradient.first),
            Expanded(
              child: MediaQuery.removePadding(
                context: context,
                removeTop: true,
                child: RefreshIndicator(
                  color: ctaEnd,
                  onRefresh: () async {
                    ref.read(sduiRepoProvider).forgetHydrated();
                    ref.invalidate(screenProvider(slug));
                    ref.invalidate(myOrdersProvider);
                    await ref.read(screenProvider(slug).future).catchError((Object _) => SduiScreen(slug: slug));
                  },
                  child: CustomScrollView(
                    slivers: <Widget>[
                      SliverToBoxAdapter(child: _HomeHeader(theme: theme)),
                      SliverPersistentHeader(
                        pinned: true,
                        delegate: _TabsHeader(
                          tabs: tabs,
                          selected: at,
                          theme: theme,
                          flat: hero != null,
                          topInset: MediaQuery.paddingOf(context).top,
                          onTap: (int i) {
                            if (i != at) {
                              setState(() {
                                _tab = i;
                                _heroColour = null;
                              });
                            }
                          },
                        ),
                      ),
                      if (hero != null)
                        SliverToBoxAdapter(
                          child: HeaderHero(
                            key: ValueKey<String>('hero-$slug-${hero.id}'),
                            block: hero,
                            blend: theme.gradient.last,
                            onColour: (Color? c) {
                              if (mounted && c != _heroColour) {
                                setState(() => _heroColour = c);
                              }
                            },
                          ),
                        ),
                      const SliverToBoxAdapter(child: _LiveOrderStrip()),
                      ...page.when(
                        data: (SduiScreen s) => s.blocks.isEmpty
                            ? <Widget>[const SliverToBoxAdapter(child: _EmptyPage())]
                            : <Widget>[const SliverToBoxAdapter(child: SizedBox(height: 12)), ...sduiSlivers(s, skip: hero?.id ?? '')],
                        loading: () => <Widget>[const SliverToBoxAdapter(child: MascotLoading())],
                        error: (Object e, _) => <Widget>[
                          SliverToBoxAdapter(
                            child: Padding(
                              padding: const EdgeInsets.only(top: 40),
                              child: StateMessage(lottieKey: 'all.error', title: errorText(e), action: tr('Try again'), onAction: () => ref.invalidate(screenProvider(slug))),
                            ),
                          ),
                        ],
                      ),
                      SliverToBoxAdapter(child: SizedBox(height: dockClearance(context) + 64)),
                    ],
                  ),
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }
}

/// _HomeHeader is the gradient top: where we deliver, the profile button and the search bar.
class _HomeHeader extends ConsumerStatefulWidget {
  const _HomeHeader({required this.theme});
  final ScreenTheme theme;

  @override
  ConsumerState<_HomeHeader> createState() => _HomeHeaderState();
}

class _HomeHeaderState extends ConsumerState<_HomeHeader> {
  static const List<String> _hints = <String>['milk', 'atta', 'chips', 'phone charger', 'notebooks', 'detergent', 'bread', 'eggs'];
  int _hint = 0;
  Timer? _timer;

  @override
  void initState() {
    super.initState();
    _timer = Timer.periodic(const Duration(milliseconds: 2600), (_) {
      if (mounted && TickerMode.valuesOf(context).enabled) {
        setState(() => _hint = (_hint + 1) % _hints.length);
      }
    });
  }

  @override
  void dispose() {
    _timer?.cancel();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final Place? place = ref.watch(placeProvider);
    final ScreenTheme th = widget.theme;
    final List<Color> g = th.gradient.length >= 2 ? th.gradient : HlBrand.header;
    final Color ink = th.headerText;
    final double top = MediaQuery.paddingOf(context).top;
    // The words sit on the deep gradient; the palette's light glows over the top-right corner.
    return AnimatedContainer(
      duration: const Duration(milliseconds: 500),
      decoration: BoxDecoration(
        gradient: LinearGradient(begin: Alignment.topCenter, end: Alignment.bottomCenter, colors: <Color>[g.first, g.last]),
      ),
      child: BrandGlow(
        glow: th.glow,
        child: Padding(
          padding: EdgeInsets.fromLTRB(16, top + 6, 12, 12),
          child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Row(
            children: <Widget>[
              Expanded(
                child: Semantics(
                  button: true,
                  label: tr('Change delivery place'),
                  child: InkWell(
                    onTap: () => context.push('/location'),
                    borderRadius: BorderRadius.circular(12),
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: <Widget>[
                        Text(
                          tr('Delivering to'),
                          style: TextStyle(color: ink.withValues(alpha: 0.85), fontSize: 12, fontWeight: FontWeight.w600),
                        ),
                        const SizedBox(height: 2),
                        Row(
                          children: <Widget>[
                            Icon(FluentIcons.location_24_filled, color: ink, size: 18),
                            const SizedBox(width: 4),
                            Flexible(
                              child: Text(
                                place == null ? tr('Choose your place') : placeLabel(place.label),
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                                style: TextStyle(color: ink, fontSize: 18, fontWeight: FontWeight.w900, letterSpacing: -0.3),
                              ),
                            ),
                            Icon(FluentIcons.chevron_down_24_regular, color: ink, size: 18),
                          ],
                        ),
                        if (place != null && place.detail.isNotEmpty)
                          Text(
                            place.detail,
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: TextStyle(color: ink.withValues(alpha: 0.8), fontSize: 12),
                          ),
                      ],
                    ),
                  ),
                ),
              ),
              // The profile (orders, coins, addresses, notifications, help) opens from here, not the bar.
              _RoundButton(icon: FluentIcons.person_24_regular, label: tr('Profile'), ink: ink, onTap: () => context.push('/account')),
            ],
          ),
          const SizedBox(height: 12),
          Semantics(
            button: true,
            label: tr('Search'),
            child: Pressable(
              onTap: () => context.push('/search'),
              child: Container(
                height: 48,
                padding: const EdgeInsets.symmetric(horizontal: 14),
                decoration: BoxDecoration(
                  color: Colors.white,
                  borderRadius: BorderRadius.circular(14),
                  boxShadow: <BoxShadow>[BoxShadow(color: HlBrand.indigo.withValues(alpha: 0.18), blurRadius: 12, offset: const Offset(0, 4))],
                ),
                child: Row(
                  children: <Widget>[
                    const Icon(FluentIcons.search_24_regular, color: HlBrand.violet, size: 22),
                    const SizedBox(width: 10),
                    Expanded(
                      // A ticker roll: the new hint comes up from below while the old one leaves upwards.
                      child: ClipRect(
                        child: AnimatedSwitcher(
                          duration: const Duration(milliseconds: 350),
                          transitionBuilder: (Widget c, Animation<double> a) => SlideTransition(
                            position: Tween<Offset>(begin: Offset(0, c.key == ValueKey<int>(_hint) ? 1 : -1), end: Offset.zero).animate(a),
                            child: FadeTransition(opacity: a, child: c),
                          ),
                          child: Align(
                            key: ValueKey<int>(_hint),
                            alignment: Alignment.centerLeft,
                            child: Text(
                              tr('Search for "{q}"', {'q': _hints[_hint]}),
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                              style: const TextStyle(color: Color(0xFF5A5478), fontSize: 14.5, fontWeight: FontWeight.w500),
                            ),
                          ),
                        ),
                      ),
                    ),
                    Container(width: 1, height: 22, color: HlBrand.lavenderLine),
                    const SizedBox(width: 6),
                    const MascotView(pose: MascotPose.voiceSearch, size: 34, motion: MascotMotion.still),
                  ],
                ),
              ),
            ),
          ),
        ],
      ),
      ),
      )
    );
  }
}

class _RoundButton extends StatelessWidget {
  const _RoundButton({required this.icon, required this.label, required this.ink, required this.onTap});
  final IconData icon;
  final String label;
  final Color ink;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) => Semantics(
    button: true,
    label: label,
    child: Pressable(
      onTap: onTap,
      child: Container(
        width: 40,
        height: 40,
        decoration: BoxDecoration(
          color: ink.withValues(alpha: 0.16),
          shape: BoxShape.circle,
          border: Border.all(color: ink.withValues(alpha: 0.25)),
        ),
        child: Icon(icon, color: ink, size: 21),
      ),
    ),
  );
}

/// _TabsHeader is the sticky strip of top tabs (category poses + labels, a pill under the chosen one).
class _TabsHeader extends SliverPersistentHeaderDelegate {
  _TabsHeader({required this.tabs, required this.selected, required this.theme, required this.onTap, required this.topInset, this.flat = false});

  final List<NavTabItem> tabs;
  final int selected;
  final ScreenTheme theme;
  final ValueChanged<int> onTap;
  final double topInset;

  /// flat drops the round bottom while a header hero continues below the strip.
  final bool flat;

  static const double _h = 92;

  @override
  double get minExtent => _h;

  @override
  double get maxExtent => _h;

  @override
  Widget build(BuildContext context, double shrinkOffset, bool overlapsContent) {
    final List<Color> g = theme.gradient.length >= 2 ? theme.gradient : HlBrand.header;
    final Color ink = theme.headerText;
    return AnimatedContainer(
      duration: const Duration(milliseconds: 500),
      decoration: BoxDecoration(
        color: g.last,
        borderRadius: flat && !overlapsContent ? BorderRadius.zero : const BorderRadius.vertical(bottom: Radius.circular(28)),
        boxShadow: overlapsContent ? <BoxShadow>[BoxShadow(color: HlBrand.indigo.withValues(alpha: 0.25), blurRadius: 12, offset: const Offset(0, 4))] : null,
      ),
      child: ListView.separated(
        scrollDirection: Axis.horizontal,
        padding: const EdgeInsets.fromLTRB(10, 4, 10, 6),
        itemCount: tabs.length,
        separatorBuilder: (_, _) => const SizedBox(width: 4),
        itemBuilder: (BuildContext context, int i) {
          final bool on = i == selected;
          final NavTabItem t = tabs[i];
          return Semantics(
            button: true,
            selected: on,
            label: t.label,
            child: Pressable(
              onTap: () => onTap(i),
              child: AnimatedContainer(
                duration: const Duration(milliseconds: 240),
                width: 76,
                padding: const EdgeInsets.only(top: 4),
                decoration: BoxDecoration(color: on ? ink.withValues(alpha: 0.16) : Colors.transparent, borderRadius: BorderRadius.circular(16)),
                child: Column(
                  children: <Widget>[
                    // Every tab has the same round badge, the picture centred in it, so the row
                    // reads as one straight line.
                    Container(
                      width: 46,
                      height: 46,
                      decoration: BoxDecoration(color: Colors.white.withValues(alpha: on ? 1 : 0.9), shape: BoxShape.circle),
                      alignment: Alignment.center,
                      child: SizedBox(
                        width: 40,
                        height: 40,
                        child: t.icon != null
                            ? HlMedia(t.icon, fit: BoxFit.contain, background: Colors.transparent)
                            : MascotView(pose: MascotPose.forService(t.serviceKey), size: 40, motion: MascotMotion.still),
                      ),
                    ),
                    const SizedBox(height: 2),
                    Text(
                      t.label,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(color: ink, fontSize: 12, fontWeight: on ? FontWeight.w900 : FontWeight.w600),
                    ),
                    const SizedBox(height: 3),
                    AnimatedContainer(
                      duration: const Duration(milliseconds: 240),
                      width: on ? 28 : 0,
                      height: 3,
                      decoration: BoxDecoration(color: ink, borderRadius: BorderRadius.circular(2)),
                    ),
                  ],
                ),
              ),
            ),
          );
        },
      ),
    );
  }

  @override
  bool shouldRebuild(_TabsHeader old) => old.selected != selected || old.tabs != tabs || old.theme != theme || old.flat != flat;
}

/// _LiveOrderStrip is the slim "your order is on the way" card when an order is live.
class _LiveOrderStrip extends ConsumerWidget {
  const _LiveOrderStrip();

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final List<Map<String, dynamic>> orders = ref.watch(myOrdersProvider).value ?? const <Map<String, dynamic>>[];
    final Map<String, dynamic>? live = orders.where((Map<String, dynamic> o) => openStatuses.contains(asString(o['status']))).firstOrNull;
    if (live == null) {
      return const SizedBox.shrink();
    }
    final String status = asString(live['status']);
    final HlColors c = context.hl.colors;
    return Padding(
      padding: const EdgeInsets.fromLTRB(12, 12, 12, 0),
      child: Semantics(
        button: true,
        label: '${statusWords(status)}. ${tr('Track order')}',
        child: Pressable(
          onTap: () => context.push(status == 'payment_pending' ? '/pay/${asString(live['id'])}' : '/track/${asString(live['id'])}'),
          child: Container(
            padding: const EdgeInsets.fromLTRB(4, 4, 14, 4),
            decoration: BoxDecoration(
              color: c.surface,
              borderRadius: BorderRadius.circular(18),
              border: Border.all(color: HlBrand.lavenderLine),
              boxShadow: context.hl.softShadow,
            ),
            child: Row(
              children: <Widget>[
                MascotView(pose: mascotPoseForStatus(status), size: 56, motion: MascotMotion.bounce),
                const SizedBox(width: 8),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: <Widget>[
                      Text(
                        statusWords(status),
                        style: TextStyle(color: c.ink, fontWeight: FontWeight.w800, fontSize: 14.5),
                      ),
                      Text(
                        asString(live['store_name'], tr('Your order')),
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: TextStyle(color: c.muted, fontSize: 12),
                      ),
                    ],
                  ),
                ),
                Container(
                  padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 7),
                  decoration: BoxDecoration(
                    gradient: const LinearGradient(colors: HlBrand.cta),
                    borderRadius: BorderRadius.circular(12),
                  ),
                  child: Text(
                    status == 'payment_pending' ? tr('Pay') : tr('Track'),
                    style: const TextStyle(color: onCta, fontWeight: FontWeight.w800, fontSize: 13),
                  ),
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}

class _EmptyPage extends StatelessWidget {
  const _EmptyPage();

  @override
  Widget build(BuildContext context) => const WaitlistCard();
}

// ---------------------------------------------------------------- Studio pages

/// StudioPage draws one full Studio page: a campaign/festival header under the status bar (or a
/// gradient app bar), the blocks, and the floating basket bar.
class StudioPage extends ConsumerStatefulWidget {
  /// Creates a page for [slug]. [routeName] is the page's route (for Back).
  const StudioPage({super.key, required this.slug, required this.routeName, this.title = ''});

  /// slug is the Studio slug ("campaign/under-99", "v/essentials").
  final String slug;

  /// routeName is the route (for Back).
  final String routeName;

  /// title is the bar title while loading.
  final String title;

  @override
  ConsumerState<StudioPage> createState() => _StudioPageState();
}

class _StudioPageState extends ConsumerState<StudioPage> {
  @override
  Widget build(BuildContext context) {
    final String slug = widget.slug;
    final AsyncValue<SduiScreen> page = ref.watch(screenProvider(slug));
    final SduiScreen? s = page.value;
    // The same fixed mascot purple as Home; a carousel is drawn where the Studio puts it.
    const ScreenTheme theme = ScreenTheme.brand;
    const List<Color> g = HlBrand.header;
    final SduiBlock? header = s == null ? null : campaignHeaderOf(s);
    final double top = MediaQuery.paddingOf(context).top;
    return SduiScope(
      theme: theme,
      child: Scaffold(
        backgroundColor: context.hl.colors.canvas,
        body: Stack(
          children: <Widget>[
            RefreshIndicator(
              color: ctaEnd,
              onRefresh: () async {
                ref.read(sduiRepoProvider).forgetHydrated();
                ref.invalidate(screenProvider(slug));
              },
              child: CustomScrollView(
                slivers: <Widget>[
                  if (header != null)
                    SliverToBoxAdapter(
                      child: CampaignHeader(
                        title: header.text('title'),
                        subtitle: header.text('subtitle'),
                        mascot: header.str('mascot'),
                        theme: theme,
                        media: MediaView.fromJson(header.props['media']),
                        topPadding: top + 40,
                      ),
                    )
                  else
                    // A vertical's bar: back, its name and a search bar on the header colour.
                    SliverAppBar(
                      pinned: true,
                      elevation: 0,
                      scrolledUnderElevation: 0,
                      backgroundColor: g.last,
                      foregroundColor: theme.headerText,
                      leading: _BackButton(routeName: widget.routeName, ink: theme.headerText),
                      title: Text(
                        widget.title,
                        style: TextStyle(color: theme.headerText, fontWeight: FontWeight.w800),
                      ),
                      shape: const RoundedRectangleBorder(borderRadius: BorderRadius.vertical(bottom: Radius.circular(28))),
                      flexibleSpace: const DecoratedBox(
                        decoration: BoxDecoration(
                          gradient: LinearGradient(begin: Alignment.topCenter, end: Alignment.bottomCenter, colors: g),
                          borderRadius: BorderRadius.vertical(bottom: Radius.circular(28)),
                        ),
                      ),
                      bottom: PreferredSize(
                        preferredSize: const Size.fromHeight(62),
                        child: Padding(
                          padding: const EdgeInsets.fromLTRB(14, 0, 14, 12),
                          child: _SearchPill(serviceKey: slug.startsWith('v/') ? slug.substring(2) : ''),
                        ),
                      ),
                    ),
                  ...page.when(
                    data: (SduiScreen s) => s.blocks.isEmpty
                        ? <Widget>[const SliverToBoxAdapter(child: _EmptyPage())]
                        : <Widget>[if (header == null) const SliverToBoxAdapter(child: SizedBox(height: 12)), ...sduiSlivers(s, skipHeader: true)],
                    loading: () => <Widget>[const SliverToBoxAdapter(child: MascotLoading())],
                    error: (Object e, _) => <Widget>[
                      SliverToBoxAdapter(
                        child: e is ApiError && e.status == 404
                            ? StateMessage(lottieKey: 'all.empty_search', title: tr('We could not find that page.'), action: tr('Go home'), onAction: () => context.go('/home'))
                            : StateMessage(lottieKey: 'all.error', title: errorText(e), action: tr('Try again'), onAction: () => ref.invalidate(screenProvider(slug))),
                      ),
                    ],
                  ),
                  const SliverToBoxAdapter(child: SizedBox(height: 120)),
                ],
              ),
            ),
            PagePopups(page: slug, screen: s),
            if (header != null)
              Positioned(
                left: 8,
                top: top + 4,
                child: _BackButton(routeName: widget.routeName, ink: theme.headerText, filled: true),
              ),
            const Positioned(left: 0, right: 0, bottom: 0, child: CartBar()),
          ],
        ),
      ),
    );
  }
}

/// _SearchPill is the white search bar of a vertical's header.
class _SearchPill extends StatelessWidget {
  const _SearchPill({required this.serviceKey});
  final String serviceKey;

  @override
  Widget build(BuildContext context) => Semantics(
    button: true,
    label: tr('Search'),
    child: Pressable(
      onTap: () => context.push('/search'),
      child: Container(
        height: 46,
        padding: const EdgeInsets.symmetric(horizontal: 14),
        decoration: BoxDecoration(
          color: Colors.white,
          borderRadius: BorderRadius.circular(14),
          boxShadow: <BoxShadow>[BoxShadow(color: HlBrand.indigo.withValues(alpha: 0.18), blurRadius: 12, offset: const Offset(0, 4))],
        ),
        child: Row(
          children: <Widget>[
            const Icon(FluentIcons.search_24_regular, color: HlBrand.violet, size: 22),
            const SizedBox(width: 10),
            Expanded(
              child: Text(
                tr('Search'),
                style: const TextStyle(color: Color(0xFF5A5478), fontSize: 14.5, fontWeight: FontWeight.w500),
              ),
            ),
            if (serviceKey.isNotEmpty) MascotView(pose: MascotPose.forService(serviceKey), size: 32, motion: MascotMotion.still),
          ],
        ),
      ),
    ),
  );
}


class _BackButton extends StatelessWidget {
  const _BackButton({required this.routeName, required this.ink, this.filled = false});
  final String routeName;
  final Color ink;
  final bool filled;

  @override
  Widget build(BuildContext context) => Semantics(
    button: true,
    label: tr('Back'),
    child: IconButton(
      onPressed: () => goBack(context, routeName),
      style: filled ? IconButton.styleFrom(backgroundColor: Colors.black.withValues(alpha: 0.22)) : null,
      icon: Icon(FluentIcons.arrow_left_24_regular, color: ink),
    ),
  );
}

/// ServiceScreen is a service's own Studio page (v/{key}).
class ServiceScreen extends ConsumerWidget {
  /// Creates the page.
  const ServiceScreen({super.key, required this.serviceKey});

  /// serviceKey is the service.
  final String serviceKey;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final ServiceTab? tab = ref.watch(experienceProvider).data?.tab(serviceKey);
    return StudioPage(slug: 'v/$serviceKey', routeName: 'service', title: tab?.title.of(langCode) ?? '');
  }
}

/// CampaignScreen is a campaign or festival Studio page (/p/{slug}).
class CampaignScreen extends StatelessWidget {
  /// Creates the page.
  const CampaignScreen({super.key, required this.slug});

  /// slug is the Studio slug.
  final String slug;

  @override
  Widget build(BuildContext context) => StudioPage(slug: slug, routeName: 'campaign');
}

/// ListScreen is a "see all" list of a tag or collection, as a Studio grid.
class ListScreen extends ConsumerWidget {
  /// Creates the list.
  const ListScreen({super.key, required this.kind, required this.id});

  /// kind is tag or collection.
  final String kind;

  /// id is the tag slug or collection id.
  final String id;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final SduiBlock grid = SduiBlock(
      id: 'list',
      type: 'product_grid_section',
      cardVariant: 'zepto_compact',
      props: const <String, dynamic>{'columns': 2},
      dataRef: kind == 'tag'
          ? <String, dynamic>{
              'kind': 'tag',
              'ids': <String>[id],
              'limit': 40,
            }
          : <String, dynamic>{
              'kind': 'collection',
              'ids': <String>[id],
              'limit': 40,
            },
    );
    final String title = kind == 'tag' ? '#${id.replaceAll('_', ' ')}' : tr('Collection');
    return SduiScope(
      child: Scaffold(
        backgroundColor: context.hl.colors.canvas,
        body: Stack(
          children: <Widget>[
            CustomScrollView(
              slivers: <Widget>[
                SliverAppBar(
                  pinned: true,
                  backgroundColor: HlBrand.violet,
                  foregroundColor: Colors.white,
                  leading: const _BackButton(routeName: 'list', ink: Colors.white),
                  title: Text(
                    title,
                    style: const TextStyle(color: Colors.white, fontWeight: FontWeight.w800),
                  ),
                  flexibleSpace: const DecoratedBox(
                    decoration: BoxDecoration(gradient: LinearGradient(colors: HlBrand.header)),
                  ),
                ),
                SliverToBoxAdapter(child: SduiBlockView(block: grid)),
                const SliverToBoxAdapter(child: SizedBox(height: 120)),
              ],
            ),
            const Positioned(left: 0, right: 0, bottom: 0, child: CartBar()),
          ],
        ),
      ),
    );
  }
}
