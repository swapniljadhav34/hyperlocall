// The product page: a swipeable picture area styled per vertical (lavender for groceries, studio
// grey for electronics, sand for furniture, edge-to-edge for fashion; "View in 3D" when a 3D model
// is among the media) with a "% OFF" badge, then a white sheet: time chip, name, pack and brand,
// price with the struck MRP and "Save ₹ (% OFF)", unit price, pack-size cards and a pack comparison
// table marking the best value, highlights, the legal facts strip, the Studio offer strip, about,
// specifications and nutrition tables, each seller's offer (always named), the "Frequently bought
// together" and "Similar products" slots and policies. A compact header (thumbnail, price,
// stepper) takes over once the picture scrolls away, and the sticky bar reads "ADD TO CART +", then
// "N items • ₹X | View cart →".

import 'dart:math' as math;

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import '../router.dart';
import '../state.dart';
import '../ui/common.dart';
import '../ui/look.dart';
import '../ui/sdui_scope.dart';
import 'health.dart';
import 'help.dart';
import 'wishlist.dart';

/// ProductScreen shows one product and its offers.
class ProductScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const ProductScreen({super.key, required this.productId});

  /// productId is the product.
  final String productId;

  @override
  ConsumerState<ProductScreen> createState() => _ProductScreenState();
}

class _ProductScreenState extends ConsumerState<ProductScreen> {
  late Future<Map<String, dynamic>> _load = _fetch();
  String? _offerId;

  Future<Map<String, dynamic>> _fetch() {
    Telemetry.instance.signal('click', page: 'pdp', productId: widget.productId);
    final Place? p = ref.read(placeProvider);
    return ref.read(apiProvider).get('/v1/products/${Uri.encodeComponent(widget.productId)}', query: p == null ? null : <String, Object?>{'lat': p.lat, 'lng': p.lng});
  }

  String _serviceOf(int categoryId) {
    for (final ServiceTab s in ref.read(experienceProvider).data?.tabs ?? <ServiceTab>[]) {
      if (s.categories.any((CategoryInfo c) => c.id == categoryId)) {
        return s.key;
      }
    }
    return '';
  }

  @override
  Widget build(BuildContext context) {
    return SduiScope(
      child: Loaded<Map<String, dynamic>>(future: _load, onRetry: () => setState(() => _load = _fetch()), builder: (BuildContext c, Map<String, dynamic> out) => _page(c, out)),
    );
  }

  Widget _page(BuildContext context, Map<String, dynamic> out) {
    final HlColors c = context.hl.colors;
    final Map<String, dynamic> product = asMap(out['product']);
    final Map<String, dynamic> category = asMap(out['category']);
    final List<Offer> offers = asMapList(out['offers']).map(Offer.fromJson).toList();
    final List<Map<String, dynamic>> specs = asMapList(out['specs']);
    final List<Map<String, dynamic>> variants = asMapList(out['variants']);
    final Map<String, dynamic> label = asMap(out['label']);
    final String service = asString(category['service_key'], _serviceOf(asInt(category['id'])));
    final bool printing = service == 'printing';
    final bool furniture = service == 'home';
    final List<String> images = (product['image_ids'] as List<dynamic>? ?? <dynamic>[]).map((Object? e) => asString(e)).toList();
    final String name = asString(product['name']);

    if (offers.isEmpty) {
      return PageFrame(
        title: name,
        routeName: 'product',
        body: Center(
          child: Padding(
            padding: const EdgeInsets.all(24),
            child: Column(mainAxisSize: MainAxisSize.min, children: <Widget>[
              const MascotView(pose: 'intent_05', size: 140),
              const SizedBox(height: 14),
              Text(tr('No store near you has this right now.'), textAlign: TextAlign.center, style: context.hl.type.title),
            ]),
          ),
        ),
      );
    }
    final Offer offer = offers.firstWhere((Offer o) => o.offerId == _offerId, orElse: () => offers.firstWhere((Offer o) => o.inStock, orElse: () => offers.first));
    final int qty = ref.watch(basketProvider.select((List<BasketLine> b) => b.where((BasketLine l) => l.offerId == offer.offerId).fold(0, (int n, BasketLine l) => n + l.qty)));
    final int mrp = offer.mrpPaise > 0 ? offer.mrpPaise : asInt(label['mrp_paise'], offer.pricePaise);
    final int save = math.max(0, mrp - offer.pricePaise);
    final int pct = mrp > 0 ? (save * 100 / mrp).round() : 0;
    final List<Map<String, dynamic>> keySpecs = specs.where((Map<String, dynamic> s) => asBool(s['key_card'])).take(4).toList();
    final int returnHours = asInt(category['return_window_hours']);
    final List<Map<String, dynamic>> licences = asMapList(out['licences']);
    final bool chemical = asString(out['goods_class']) == 'chemical';
    final String veg = asString(label['veg_type'], asString(product['veg_type']));
    final bool rx =
        asBool(product['requires_rx']) ||
        asBool(category['prescription_required']) ||
        (ref.read(experienceProvider).data?.tabs.expand((ServiceTab s) => s.categories).any((CategoryInfo x) => x.id == asInt(category['id']) && x.prescriptionRequired) ?? false);
    final bool showRepairs = furniture && (ref.read(experienceProvider).data?.has('repairs') ?? false);
    final String catName = asString(category['name_$langCode'], asString(category['name_en']));
    final List<String> cartIds = ref.read(basketProvider).map((BasketLine l) => l.productId).toList();
    final Map<String, dynamic> slotCtx = <String, dynamic>{'sku_id': widget.productId, 'category_id': asInt(category['id']), 'cart_sku_ids': cartIds};

    final _StageLook look = _StageLook.of(service);
    final List<_Pack> packs = _Pack.all(
      current: _Pack(productId: widget.productId, label: _packLabel(asMap(product['variant']), asString(product['unit_label'])), pricePaise: offer.pricePaise, mrpPaise: mrp),
      variants: variants.map(
        (Map<String, dynamic> v) => _Pack(
          productId: asString(v['product_id']),
          label: _packLabel(asMap(v['variant']), asString(v['unit_label'])),
          pricePaise: v['price_paise'] is num ? asInt(v['price_paise']) : null,
          mrpPaise: v['mrp_paise'] is num ? asInt(v['mrp_paise']) : null,
        ),
      ),
    );
    final _Qty? unit = _Qty.parse(asString(product['unit_label'], asString(label['net_qty'])));
    final List<Map<String, dynamic>> nutrition = specs.where((Map<String, dynamic> s) => asString(s['group']).toLowerCase().contains('nutri')).toList();
    final List<Map<String, dynamic>> plainSpecs = specs.where((Map<String, dynamic> s) => !nutrition.contains(s)).toList();
    final String description = asString(product['description']);
    final String eta = offer.distanceM > 0
        ? (offer.distanceM <= 3000 ? tr('{distance} away • Express', {'distance': formatDistance(offer.distanceM)}) : tr('{distance} away', {'distance': formatDistance(offer.distanceM)}))
        : tr('Nearby • Express');
    final double stageH = MediaQuery.paddingOf(context).top + MediaQuery.sizeOf(context).width * look.aspect;
    final List<String> tagBits = <String>[asString(product['unit_label']), asString(product['brand'])].where((String s) => s.isNotEmpty).toList();
    void openPack(_Pack p) {
      if (p.productId != widget.productId) {
        context.replace('/product/${p.productId}');
      }
    }

    return Scaffold(
      backgroundColor: c.surface,
      body: Stack(
        children: <Widget>[
          NotificationListener<ScrollNotification>(
            onNotification: (ScrollNotification n) {
              if (n.depth == 0) {
                _collapsed.value = n.metrics.pixels > stageH - 40;
              }
              return false;
            },
            child: CustomScrollView(
              slivers: <Widget>[
                SliverToBoxAdapter(
                  child: _Stage(ids: images, productId: widget.productId, name: name, look: look, pct: pct, height: stageH, slotContext: slotCtx),
                ),
                SliverToBoxAdapter(
                  child: Padding(
                    padding: const EdgeInsets.fromLTRB(18, 0, 18, 0),
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: <Widget>[
                        Row(
                          children: <Widget>[
                            _EtaChip(text: eta),
                            const Spacer(),
                            if (rx) const RxNeededChip(),
                          ],
                        ),
                        const SizedBox(height: 10),
                        if (catName.isNotEmpty)
                          Text(
                            catName.toUpperCase(),
                            style: TextStyle(color: c.muted, fontSize: 11, fontWeight: FontWeight.w800, letterSpacing: 0.8),
                          ),
                        const SizedBox(height: 2),
                        Row(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: <Widget>[
                            if (veg == 'veg' || veg == 'non_veg' || veg == 'egg') Padding(padding: const EdgeInsets.only(top: 5, right: 8), child: DietMark(veg, size: 16)),
                            Expanded(
                              child: Text(
                                name,
                                style: TextStyle(color: c.ink, fontSize: 22, fontWeight: FontWeight.w900, height: 1.18, letterSpacing: -0.3),
                              ),
                            ),
                          ],
                        ),
                        if (tagBits.isNotEmpty)
                          Padding(
                            padding: const EdgeInsets.only(top: 4),
                            child: Text(
                              tagBits.join('  •  '),
                              style: TextStyle(color: c.ink2, fontSize: 14, fontWeight: FontWeight.w600),
                            ),
                          ),
                        const SizedBox(height: 12),
                        Wrap(
                          crossAxisAlignment: WrapCrossAlignment.center,
                          spacing: 8,
                          runSpacing: 6,
                          children: <Widget>[
                            Text(
                              printing ? tr('{amount} a page', {'amount': formatRupees(offer.pricePaise)}) : formatRupees(offer.pricePaise),
                              style: TextStyle(color: c.ink, fontSize: 28, fontWeight: FontWeight.w900, letterSpacing: -0.5),
                            ),
                            if (save > 0)
                              Text(
                                formatRupees(mrp),
                                style: TextStyle(color: c.muted, fontSize: 16, decoration: TextDecoration.lineThrough),
                              ),
                            if (save > 0)
                              Container(
                                padding: const EdgeInsets.symmetric(horizontal: 9, vertical: 4),
                                decoration: BoxDecoration(color: HlBrand.saveTint, borderRadius: BorderRadius.circular(8)),
                                child: Text(
                                  tr('Save {amount} ({pct}% OFF)', {'amount': formatRupees(save), 'pct': pct}),
                                  style: const TextStyle(color: HlBrand.saveGreen, fontWeight: FontWeight.w800, fontSize: 13),
                                ),
                              ),
                          ],
                        ),
                        const SizedBox(height: 4),
                        Text(<String>[if (unit != null && !printing) unit.perText(offer.pricePaise), tr('MRP incl. of all taxes')].join('  •  '), style: TextStyle(color: c.muted, fontSize: 12)),
                        if (!printing) Padding(padding: const EdgeInsets.only(top: 10), child: Align(alignment: Alignment.centerLeft, child: AlertButton(productId: widget.productId, inStock: offer.inStock))),
                        if (offer.onlyLeft != null)
                          Padding(
                            padding: const EdgeInsets.only(top: 6),
                            child: Text(
                              tr('Only {only_left} left at this store', {'only_left': offer.onlyLeft}),
                              style: TextStyle(color: c.warning, fontSize: 12.5, fontWeight: FontWeight.w700),
                            ),
                          ),
                        if (packs.length > 1) ...<Widget>[
                          const SizedBox(height: 20),
                          _Heading(asMap(product['variant']).containsKey('size') ? tr('Select Size') : tr('Select Pack Size')),
                          const SizedBox(height: 10),
                          SizedBox(
                            height: 78,
                            child: ListView.separated(
                              scrollDirection: Axis.horizontal,
                              itemCount: packs.length,
                              separatorBuilder: (BuildContext _, int _) => const SizedBox(width: 10),
                              itemBuilder: (BuildContext _, int i) => _PackCard(pack: packs[i], on: packs[i].productId == widget.productId, onTap: () => openPack(packs[i])),
                            ),
                          ),
                          if (_PackTable.worthShowing(packs)) ...<Widget>[const SizedBox(height: 14), _PackTable(packs: packs, current: widget.productId, onTap: openPack)],
                        ],
                        if (keySpecs.isNotEmpty) ...<Widget>[const SizedBox(height: 20), _Highlights(specs: keySpecs)],
                        const SizedBox(height: 16),
                      ],
                    ),
                  ),
                ),
                SliverToBoxAdapter(
                  child: _FactsStrip(label: label, product: product),
                ),
                SliverToBoxAdapter(
                  child: SlotView(slotKey: 'slot:pdp:offer_strip', slotContext: slotCtx),
                ),
                SliverToBoxAdapter(
                  child: Padding(
                    padding: const EdgeInsets.fromLTRB(18, 18, 18, 0),
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: <Widget>[
                        if (description.isNotEmpty) ...<Widget>[
                          _Heading(tr('About this product')),
                          const SizedBox(height: 6),
                          Text(
                            description,
                            maxLines: 4,
                            overflow: TextOverflow.ellipsis,
                            style: TextStyle(color: c.ink2, fontSize: 14, height: 1.4),
                          ),
                          const SizedBox(height: 16),
                        ],
                        if (plainSpecs.isNotEmpty) ...<Widget>[
                          _Heading(tr('PRODUCT SPECIFICATIONS')),
                          const SizedBox(height: 8),
                          _SpecTable(rows: plainSpecs.take(8).toList()),
                          const SizedBox(height: 16),
                        ],
                        if (nutrition.isNotEmpty) ...<Widget>[_Heading(tr('NUTRITION FACTS')), const SizedBox(height: 8), _SpecTable(rows: nutrition, tint: true), const SizedBox(height: 16)],
                        if (specs.length > 8 || description.length > 160)
                          TextButton.icon(
                            onPressed: () => _showSpecs(context, specs, description),
                            icon: const Icon(FluentIcons.text_bullet_list_ltr_24_regular, size: 18),
                            label: Text(tr('All details')),
                            style: TextButton.styleFrom(foregroundColor: c.link, padding: EdgeInsets.zero),
                          ),
                        const SizedBox(height: 4),
                        _Heading(offers.length > 1 ? tr('{count} sellers near you', {'count': offers.length}) : tr('Sold here')),
                        const SizedBox(height: 8),
                        for (final Offer o in offers)
                          Padding(
                            padding: const EdgeInsets.only(bottom: 8),
                            child: _OfferRow(offer: o, chosen: o.offerId == offer.offerId, onTap: () => setState(() => _offerId = o.offerId)),
                          ),
                      ],
                    ),
                  ),
                ),
                SliverToBoxAdapter(
                  child: SlotView(slotKey: 'slot:pdp:frequently_bought', slotContext: slotCtx),
                ),
                SliverToBoxAdapter(
                  child: SlotView(slotKey: 'slot:pdp:similar_products', slotContext: slotCtx),
                ),
                SliverToBoxAdapter(
                  child: Padding(
                    padding: const EdgeInsets.fromLTRB(18, 16, 18, 0),
                    child: Column(
                      children: <Widget>[
                        Row(
                          children: <Widget>[
                            Expanded(
                              child: PolicyTile(
                                icon: FluentIcons.arrow_hook_up_left_24_regular,
                                title: returnHours > 0 ? tr('{time} returns', {'time': _hoursText(returnHours)}) : tr('No returns'),
                                body: _returnWords(asString(category['return_condition']), returnHours > 0),
                              ),
                            ),
                            const SizedBox(width: 8),
                            Expanded(
                              child: PolicyTile(icon: FluentIcons.shield_checkmark_24_regular, title: tr('Named seller'), body: tr('The bill comes from the store that sells it.')),
                            ),
                          ],
                        ),
                        if (chemical) ...<Widget>[const SizedBox(height: 10), const SafetyNotice()],
                        if (licences.isNotEmpty) ...<Widget>[const SizedBox(height: 10), LicenceRows(licences: licences, dark: false)],
                        if (furniture) ...<Widget>[
                          const SizedBox(height: 10),
                          PolicyTile(
                            icon: FluentIcons.vehicle_truck_profile_24_regular,
                            title: tr('Delivery and set-up'),
                            body: tr('Large items come in a slot you choose at checkout.'),
                            onTap: () => _showShipping(context, showRepairs),
                          ),
                        ],
                      ],
                    ),
                  ),
                ),
                const SliverToBoxAdapter(child: SizedBox(height: 130)),
              ],
            ),
          ),
          // the buttons over the picture, and the compact header once the picture has scrolled away
          ValueListenableBuilder<bool>(
            valueListenable: _collapsed,
            builder: (BuildContext _, bool collapsed, Widget? _) => AnimatedSwitcher(
              duration: const Duration(milliseconds: 220),
              child: collapsed
                  ? _MiniHeader(
                      key: const ValueKey<String>('mini'),
                      imageId: images.isEmpty ? null : images.first,
                      name: name,
                      price: formatRupees(offer.pricePaise),
                      eta: eta,
                      qty: qty,
                      canAdd: offer.inStock && !printing,
                      onSet: (int n) => _set(product, offer, n),
                    )
                  : Padding(
                      key: const ValueKey<String>('buttons'),
                      padding: EdgeInsets.fromLTRB(12, MediaQuery.paddingOf(context).top + 6, 12, 0),
                      child: Row(
                        children: <Widget>[
                          _CircleButton(icon: FluentIcons.chevron_left_24_regular, label: tr('Back'), onTap: () => goBack(context, 'product')),
                          const Spacer(),
                          WishlistHeart(productId: widget.productId),
                          const SizedBox(width: 8),
                          _CircleButton(icon: FluentIcons.search_24_regular, label: tr('Search'), onTap: () => context.push('/search')),
                        ],
                      ),
                    ),
            ),
          ),
          // sticky add bar
          Positioned(
            left: 0,
            right: 0,
            bottom: 0,
            child: _AddBar(
              product: product,
              offer: offer,
              qty: qty,
              printing: printing,
              imageId: images.isEmpty ? null : images.first,
              onPrint: () => context.pushNamed('print', pathParameters: <String, String>{'productId': widget.productId}, queryParameters: <String, String>{'offer': offer.offerId}),
            ),
          ),
        ],
      ),
    );
  }

  final ValueNotifier<bool> _collapsed = ValueNotifier<bool>(false);

  @override
  void dispose() {
    _collapsed.dispose();
    super.dispose();
  }

  void _set(Map<String, dynamic> product, Offer offer, int n) =>
      ref.read(basketProvider.notifier).set(BasketLine.fromOffer(product, offer, n.clamp(0, offer.maxPerOrder > 0 ? offer.maxPerOrder : 20)));

  static String _packLabel(Map<String, dynamic> variant, String unitLabel) {
    final String v = _variantLabel(variant);
    return v.isNotEmpty ? v : unitLabel;
  }

  static String _variantLabel(Map<String, dynamic> v) => v.values.map((Object? e) => asString(e)).where((String s) => s.isNotEmpty).join(' · ');

  static String _hoursText(int h) => h % 24 == 0 ? '${h ~/ 24}-day' : '$h-hour';

  void _showSpecs(BuildContext context, List<Map<String, dynamic>> specs, String description) {
    showHlSheet<void>(
      context,
      builder: (BuildContext c) {
        final HlThemeData t = c.hl;
        final List<Widget> rows = <Widget>[];
        String group = '';
        for (final Map<String, dynamic> s in specs) {
          final String g = asString(s['group']);
          if (g != group && g.isNotEmpty) {
            rows.add(
              Padding(
                padding: EdgeInsets.only(top: t.space.lg, bottom: t.space.xs),
                child: Text(g, style: t.type.label),
              ),
            );
          }
          group = g;
          rows.add(
            Padding(
              padding: EdgeInsets.symmetric(vertical: t.space.xs),
              child: Row(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: <Widget>[
                  Expanded(
                    child: Text(asString(s['label']), style: t.type.body.copyWith(color: t.colors.ink2)),
                  ),
                  Expanded(child: Text(asString(s['value']), style: t.type.body)),
                ],
              ),
            ),
          );
        }
        return ListView(
          shrinkWrap: true,
          padding: EdgeInsets.all(t.space.lg),
          children: <Widget>[
            Text(tr('Details'), style: t.type.title),
            if (description.isNotEmpty)
              Padding(
                padding: EdgeInsets.only(top: t.space.sm),
                child: Text(description, style: t.type.body),
              ),
            ...rows,
          ],
        );
      },
    );
  }

  void _showShipping(BuildContext context, bool repairs) {
    showHlSheet<void>(
      context,
      builder: (BuildContext c) {
        final HlThemeData t = c.hl;
        Widget row(IconData icon, String title, String body) => Padding(
          padding: EdgeInsets.only(bottom: t.space.md),
          child: Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              Icon(icon, color: ctaEnd),
              SizedBox(width: t.space.md),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: <Widget>[
                    Text(title, style: t.type.label),
                    Text(body, style: t.type.caption),
                  ],
                ),
              ),
            ],
          ),
        );
        return Padding(
          padding: EdgeInsets.all(t.space.xl),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: <Widget>[
              Text(tr('Shipping'), style: t.type.title),
              SizedBox(height: t.space.lg),
              row(FluentIcons.calendar_checkmark_24_regular, tr('Pick a delivery slot'), tr('At checkout you choose the day and time window the store can deliver.')),
              row(FluentIcons.box_24_regular, tr('Check at the door'), tr('Look the item over before you share your delivery code.')),
              row(FluentIcons.receipt_24_regular, tr('Bill from the seller'), tr('The tax invoice comes from the store that sells it.')),
              if (repairs) ...<Widget>[
                SizedBox(height: t.space.sm),
                SecondaryButton(
                  label: tr('Book a fitter (optional)'),
                  icon: FluentIcons.wrench_24_regular,
                  onPressed: () {
                    Navigator.of(c).pop();
                    context.push('/book/repairs');
                  },
                ),
              ],
            ],
          ),
        );
      },
    );
  }
}

/// _StageLook is the picture area's look per vertical: groceries sit on lavender, electronics on a
/// cool studio grey, furniture on warm sand and fashion fills a taller frame edge to edge.
class _StageLook {
  const _StageLook(this.colors, this.aspect, this.fit);

  factory _StageLook.of(String service) => switch (service) {
    'electronics' => const _StageLook(<Color>[Color(0xFFF2F4F8), Color(0xFFE2E6EE)], 1.0, BoxFit.contain),
    'fashion' => const _StageLook(<Color>[Color(0xFFF7F1EE), Color(0xFFEFE5DF)], 1.22, BoxFit.cover),
    'home' => const _StageLook(<Color>[Color(0xFFF7F1E8), Color(0xFFEDE2D2)], 1.0, BoxFit.contain),
    _ => const _StageLook(<Color>[Color(0xFFE6DCFB), Color(0xFFF3EEFF)], 0.92, BoxFit.contain),
  };

  /// colors is the top-to-bottom background.
  final List<Color> colors;

  /// aspect is the picture height over the screen width.
  final double aspect;

  /// fit is how photos fill the area (cover = edge to edge).
  final BoxFit fit;
}

/// _Stage is the swipeable picture area with dots, the "% OFF" badge, "View in 3D" when the product
/// has a 3D model among its media, and the white sheet edge (with its handle) the page starts on.
/// _gallerySlot is the Studio slot that sets how a product page's photos move.
const String _gallerySlot = 'slot:pdp:gallery';

class _Stage extends ConsumerStatefulWidget {
  const _Stage({
    required this.ids,
    required this.productId,
    required this.name,
    required this.look,
    required this.pct,
    required this.height,
    required this.slotContext,
  });
  final List<String> ids;
  final Map<String, dynamic> slotContext;
  final String productId;
  final String name;
  final _StageLook look;
  final int pct;
  final double height;

  @override
  ConsumerState<_Stage> createState() => _StageState();
}

class _StageState extends ConsumerState<_Stage> {
  late final Future<List<MediaView?>> _views = Future.wait<MediaView?>(widget.ids.map((String id) => ref.read(mediaCacheProvider).view(id).catchError((Object _) => null)));
  int _at = 0;

  /// _motion is how the photos move, set in the Studio on the Product photos slot (its sliding
  /// banner gives the motion, direction, seconds per photo and slow zoom). Until it answers, or when
  /// it is empty, the photos simply slide sideways on a swipe.
  Future<SduiBlock?>? _motion;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (_motion == null) {
      final SduiHost host = SduiHost.of(context);
      _motion = host.repo
          .slot(_gallerySlot, host.place, widget.slotContext)
          .then<SduiBlock?>((SlotAnswer a) => a.blocks.where((SduiBlock b) => b.type == 'hero_carousel').firstOrNull)
          .catchError((Object _) => null);
    }
  }

  @override
  Widget build(BuildContext context) => FutureBuilder<SduiBlock?>(
    future: _motion,
    builder: (BuildContext context, AsyncSnapshot<SduiBlock?> snap) => _stage(context, snap.data),
  );

  Widget _stage(BuildContext context, SduiBlock? motion) {
    final String layout = motion?.str('layout') ?? '';
    final String kind = switch (layout) {
      'wipe' || 'stack' || 'fade' => layout,
      _ => 'slide',
    };
    final Axis axis = motion?.str('direction') == 'down' ? Axis.vertical : Axis.horizontal;
    final int stepMs = motion == null ? 0 : motion.number('autoplay_ms', 0);
    final bool zoom = motion?.props['zoom'] == true;
    final double top = MediaQuery.paddingOf(context).top;
    final double w = MediaQuery.sizeOf(context).width;
    final bool cover = widget.look.fit == BoxFit.cover;
    const double sheet = 26;
    return FutureBuilder<List<MediaView?>>(
      future: _views,
      builder: (BuildContext c, AsyncSnapshot<List<MediaView?>> snap) {
        final List<MediaView?> all = snap.data ?? const <MediaView?>[];
        MediaView? model;
        final List<String> pics = <String>[];
        for (int i = 0; i < widget.ids.length; i++) {
          final MediaView? m = i < all.length ? all[i] : null;
          if (m?.kind == 'model') {
            model ??= m;
          } else if (snap.hasData || i == 0) {
            pics.add(widget.ids[i]);
          }
        }
        return SizedBox(
          height: widget.height + sheet,
          child: Stack(
            children: <Widget>[
              Positioned.fill(
                bottom: sheet - 2,
                child: DecoratedBox(
                  decoration: BoxDecoration(
                    gradient: LinearGradient(begin: Alignment.topCenter, end: Alignment.bottomCenter, colors: widget.look.colors),
                  ),
                ),
              ),
              Positioned(
                left: 0,
                right: 0,
                top: cover ? 0 : top + 54,
                bottom: cover ? sheet - 2 : sheet + 18,
                child: MotionPager(
                  count: math.max(1, pics.length),
                  motion: kind,
                  axis: axis,
                  stepMs: stepMs == 0 ? 0 : stepMs.clamp(2000, 10000),
                  zoom: zoom,
                  moving: context.hl.liveMotion,
                  onIndex: (int i) => setState(() => _at = i),
                  itemBuilder: (BuildContext _, int i) {
                    final Widget pic = Padding(
                      padding: EdgeInsets.symmetric(horizontal: cover ? 0 : w * 0.12),
                      child: MediaById(id: pics.isEmpty ? null : pics[i], fit: widget.look.fit),
                    );
                    return i == 0 ? Hero(tag: 'product-${widget.productId}', child: pic) : pic;
                  },
                ),
              ),
              if (widget.pct >= 1)
                Positioned(
                  left: 16,
                  top: top + 60,
                  child: Container(
                    padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 5),
                    decoration: BoxDecoration(color: HlBrand.saveGreen, borderRadius: BorderRadius.circular(8)),
                    child: Text(
                      tr('{pct}% OFF', {'pct': widget.pct}),
                      style: const TextStyle(color: Colors.white, fontWeight: FontWeight.w900, fontSize: 13),
                    ),
                  ),
                ),
              if (pics.length > 1)
                Positioned(
                  left: 0,
                  right: 0,
                  bottom: sheet + 6,
                  child: Row(
                    mainAxisAlignment: MainAxisAlignment.center,
                    children: <Widget>[
                      for (int i = 0; i < pics.length; i++)
                        AnimatedContainer(
                          duration: const Duration(milliseconds: 200),
                          margin: const EdgeInsets.symmetric(horizontal: 3),
                          width: i == _at ? 18 : 6,
                          height: 6,
                          decoration: BoxDecoration(color: i == _at ? ctaEnd : ctaEnd.withValues(alpha: 0.25), borderRadius: BorderRadius.circular(3)),
                        ),
                    ],
                  ),
                ),
              if (model != null && canShow3d(model, context.hl.tier))
                Positioned(
                  right: 14,
                  bottom: sheet + 2,
                  child: View3dButton(model: model, title: widget.name),
                ),
              // the white sheet edge with its handle
              Positioned(
                left: 0,
                right: 0,
                bottom: 0,
                height: sheet + 2,
                child: DecoratedBox(
                  decoration: BoxDecoration(
                    color: context.hl.colors.surface,
                    borderRadius: const BorderRadius.vertical(top: Radius.circular(26)),
                  ),
                  child: Align(
                    alignment: const Alignment(0, -0.2),
                    child: Container(
                      width: 40,
                      height: 4,
                      decoration: BoxDecoration(color: HlBrand.lavenderLine, borderRadius: BorderRadius.circular(2)),
                    ),
                  ),
                ),
              ),
            ],
          ),
        );
      },
    );
  }
}

class _EtaChip extends StatelessWidget {
  const _EtaChip({required this.text});
  final String text;

  @override
  Widget build(BuildContext context) => Container(
    padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 5),
    decoration: BoxDecoration(color: HlBrand.lavender, borderRadius: BorderRadius.circular(999)),
    child: Row(
      mainAxisSize: MainAxisSize.min,
      children: <Widget>[
        const Icon(FluentIcons.flash_24_filled, size: 14, color: ctaEnd),
        const SizedBox(width: 4),
        Text(
          text,
          style: const TextStyle(color: ctaEnd, fontWeight: FontWeight.w800, fontSize: 12.5),
        ),
      ],
    ),
  );
}

class _Heading extends StatelessWidget {
  const _Heading(this.text);
  final String text;

  @override
  Widget build(BuildContext context) => Text(
    text,
    style: TextStyle(color: context.hl.colors.ink, fontSize: 15.5, fontWeight: FontWeight.w900, letterSpacing: 0.2),
  );
}

/// _Qty is a pack's quantity read from its label ("500 g", "1 kg", "1.5 L", "6 pcs"), for unit prices.
class _Qty {
  const _Qty(this.amount, this.unit);

  /// amount is in grams, millilitres or pieces.
  final double amount;

  /// unit is "g", "ml" or "pc".
  final String unit;

  static _Qty? parse(String label) {
    final RegExpMatch? m = RegExp(r'(?:(\d+)\s*[x×]\s*)?(\d+(?:\.\d+)?)\s*(kg|g|gm|gms|grams?|l|ltr|litres?|liters?|ml|pcs?|pieces?|units?)\b', caseSensitive: false).firstMatch(label);
    if (m == null) {
      return null;
    }
    final double times = double.tryParse(m.group(1) ?? '') ?? 1;
    final double n = (double.tryParse(m.group(2)!) ?? 0) * times;
    final String u = m.group(3)!.toLowerCase();
    if (n <= 0) {
      return null;
    }
    if (u == 'kg') {
      return _Qty(n * 1000, 'g');
    }
    if (u.startsWith('g')) {
      return _Qty(n, 'g');
    }
    if (u == 'ml') {
      return _Qty(n, 'ml');
    }
    if (u.startsWith('l')) {
      return _Qty(n * 1000, 'ml');
    }
    return _Qty(n, 'pc');
  }

  /// per is the base the unit price is given for (100 g, 100 ml or 1 piece).
  double get per => unit == 'pc' ? 1 : 100;

  /// paisePer is the price for one base amount.
  double paisePer(int pricePaise) => pricePaise * per / amount;

  /// perText is "₹24 / 100 g".
  String perText(int pricePaise) => '${formatRupees(paisePer(pricePaise).round())} / ${unit == 'pc' ? tr('piece') : '100 $unit'}';
}

/// _Pack is one pack size of the product: this one or a sibling in its style group.
class _Pack {
  const _Pack({required this.productId, required this.label, required this.pricePaise, required this.mrpPaise});
  final String productId;
  final String label;
  final int? pricePaise;
  final int? mrpPaise;

  _Qty? get qty => _Qty.parse(label);

  /// all is this pack and its siblings, smallest first when the sizes can be read.
  static List<_Pack> all({required _Pack current, required Iterable<_Pack> variants}) {
    final List<_Pack> out = <_Pack>[current, ...variants.where((_Pack p) => p.label.isNotEmpty)];
    if (out.every((_Pack p) => p.qty != null)) {
      out.sort((_Pack a, _Pack b) => a.qty!.amount.compareTo(b.qty!.amount));
    }
    return out;
  }
}

class _PackCard extends StatelessWidget {
  const _PackCard({required this.pack, required this.on, required this.onTap});
  final _Pack pack;
  final bool on;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final HlColors c = context.hl.colors;
    final int? price = pack.pricePaise;
    return Semantics(
      button: true,
      selected: on,
      label: pack.label,
      child: Pressable(
        onTap: onTap,
        child: Stack(
          clipBehavior: Clip.none,
          children: <Widget>[
            AnimatedContainer(
              duration: const Duration(milliseconds: 200),
              width: 104,
              padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 10),
              decoration: BoxDecoration(
                gradient: on ? const LinearGradient(colors: HlBrand.cta) : null,
                color: on ? null : c.surface,
                borderRadius: BorderRadius.circular(14),
                border: Border.all(color: on ? Colors.transparent : HlBrand.lavenderLine, width: 1.2),
              ),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                mainAxisAlignment: MainAxisAlignment.center,
                children: <Widget>[
                  Text(
                    pack.label,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(color: on ? Colors.white : c.ink, fontWeight: FontWeight.w800, fontSize: 14),
                  ),
                  const SizedBox(height: 3),
                  Text(
                    price == null ? tr('Not near you') : formatRupees(price),
                    style: TextStyle(color: on ? Colors.white.withValues(alpha: 0.9) : (price == null ? c.muted : c.ink2), fontWeight: FontWeight.w700, fontSize: 12.5),
                  ),
                ],
              ),
            ),
            if (on)
              Positioned(
                right: -4,
                top: -4,
                child: Container(
                  width: 20,
                  height: 20,
                  decoration: BoxDecoration(
                    color: Colors.white,
                    shape: BoxShape.circle,
                    border: Border.all(color: ctaEnd, width: 1.5),
                  ),
                  child: const Icon(FluentIcons.checkmark_12_filled, size: 12, color: ctaEnd),
                ),
              ),
          ],
        ),
      ),
    );
  }
}

/// _PackTable compares the pack sizes by unit price and marks the best value.
class _PackTable extends StatelessWidget {
  const _PackTable({required this.packs, required this.current, required this.onTap});
  final List<_Pack> packs;
  final String current;
  final ValueChanged<_Pack> onTap;

  static List<_Pack> _priced(List<_Pack> packs) => packs.where((_Pack p) => p.pricePaise != null && p.qty != null).toList();

  /// worthShowing is true when two or more packs have a price and a readable size in the same unit.
  static bool worthShowing(List<_Pack> packs) {
    final List<_Pack> p = _priced(packs);
    return p.length >= 2 && p.every((_Pack x) => x.qty!.unit == p.first.qty!.unit);
  }

  @override
  Widget build(BuildContext context) {
    final HlColors c = context.hl.colors;
    final List<_Pack> rows = _priced(packs);
    final _Qty base = rows.first.qty!;
    final _Pack best = rows.reduce((_Pack a, _Pack b) => a.qty!.paisePer(a.pricePaise!) <= b.qty!.paisePer(b.pricePaise!) ? a : b);
    final String perHead = base.unit == 'pc' ? tr('Per piece') : tr('Per 100 {unit}', {'unit': base.unit});
    TextStyle head() => TextStyle(color: c.muted, fontSize: 11.5, fontWeight: FontWeight.w800, letterSpacing: 0.4);
    return Container(
      decoration: BoxDecoration(
        borderRadius: BorderRadius.circular(14),
        border: Border.all(color: HlBrand.lavenderLine),
      ),
      clipBehavior: Clip.antiAlias,
      child: Column(
        children: <Widget>[
          Container(
            color: HlBrand.lavender,
            padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
            child: Row(
              children: <Widget>[
                Expanded(flex: 5, child: Text(tr('PACK').toUpperCase(), style: head())),
                Expanded(flex: 3, child: Text(tr('PRICE').toUpperCase(), style: head())),
                Expanded(
                  flex: 3,
                  child: Text(perHead.toUpperCase(), textAlign: TextAlign.end, style: head()),
                ),
              ],
            ),
          ),
          for (final _Pack p in rows)
            InkWell(
              onTap: () => onTap(p),
              child: Container(
                padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
                decoration: BoxDecoration(
                  color: p.productId == current ? HlBrand.lavender.withValues(alpha: 0.45) : null,
                  border: Border(top: BorderSide(color: HlBrand.lavenderLine.withValues(alpha: 0.7))),
                ),
                child: Row(
                  children: <Widget>[
                    Expanded(
                      flex: 5,
                      child: Wrap(
                        spacing: 6,
                        runSpacing: 4,
                        crossAxisAlignment: WrapCrossAlignment.center,
                        children: <Widget>[
                          Text(
                            p.label,
                            style: TextStyle(color: c.ink, fontWeight: FontWeight.w700),
                          ),
                          if (identical(p, best))
                            Container(
                              padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
                              decoration: BoxDecoration(color: HlBrand.saveGreen, borderRadius: BorderRadius.circular(6)),
                              child: Text(
                                tr('Best Value'),
                                style: const TextStyle(color: Colors.white, fontSize: 10.5, fontWeight: FontWeight.w900),
                              ),
                            ),
                        ],
                      ),
                    ),
                    Expanded(
                      flex: 3,
                      child: Text(
                        formatRupees(p.pricePaise!),
                        style: TextStyle(color: c.ink, fontWeight: FontWeight.w800),
                      ),
                    ),
                    Expanded(
                      flex: 3,
                      child: Text(
                        formatRupees(p.qty!.paisePer(p.pricePaise!).round()),
                        textAlign: TextAlign.end,
                        style: TextStyle(color: identical(p, best) ? HlBrand.saveGreen : c.ink2, fontWeight: FontWeight.w800),
                      ),
                    ),
                  ],
                ),
              ),
            ),
        ],
      ),
    );
  }
}

/// _Highlights is the 2-column grid of the product's key facts.
class _Highlights extends StatelessWidget {
  const _Highlights({required this.specs});
  final List<Map<String, dynamic>> specs;

  static const List<IconData> _icons = <IconData>[FluentIcons.leaf_two_24_regular, FluentIcons.star_24_regular, FluentIcons.box_24_regular, FluentIcons.checkmark_circle_24_regular];

  @override
  Widget build(BuildContext context) {
    final HlColors c = context.hl.colors;
    return LayoutBuilder(
      builder: (BuildContext _, BoxConstraints box) {
        final double w = (box.maxWidth - 10) / 2;
        return Wrap(
          spacing: 10,
          runSpacing: 10,
          children: <Widget>[
            for (int i = 0; i < specs.length; i++)
              Container(
                width: w,
                padding: const EdgeInsets.all(10),
                decoration: BoxDecoration(color: HlBrand.lavender.withValues(alpha: 0.6), borderRadius: BorderRadius.circular(14)),
                child: Row(
                  children: <Widget>[
                    Container(
                      width: 32,
                      height: 32,
                      decoration: BoxDecoration(color: c.surface, borderRadius: BorderRadius.circular(10)),
                      child: Icon(_icons[i % _icons.length], size: 18, color: ctaEnd),
                    ),
                    const SizedBox(width: 8),
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: <Widget>[
                          Text(
                            asString(specs[i]['value']),
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: TextStyle(color: c.ink, fontWeight: FontWeight.w800, fontSize: 13),
                          ),
                          Text(
                            asString(specs[i]['label']),
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: TextStyle(color: c.muted, fontSize: 11.5),
                          ),
                        ],
                      ),
                    ),
                  ],
                ),
              ),
          ],
        );
      },
    );
  }
}

/// _SpecTable is a two-column table of label and value rows.
class _SpecTable extends StatelessWidget {
  const _SpecTable({required this.rows, this.tint = false});
  final List<Map<String, dynamic>> rows;
  final bool tint;

  @override
  Widget build(BuildContext context) {
    final HlColors c = context.hl.colors;
    return Container(
      decoration: BoxDecoration(
        color: tint ? HlBrand.saveTint.withValues(alpha: 0.5) : null,
        borderRadius: BorderRadius.circular(14),
        border: Border.all(color: HlBrand.lavenderLine),
      ),
      clipBehavior: Clip.antiAlias,
      child: Column(
        children: <Widget>[
          for (int i = 0; i < rows.length; i++)
            Container(
              color: !tint && i.isOdd ? HlBrand.lavender.withValues(alpha: 0.35) : null,
              padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 9),
              child: Row(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: <Widget>[
                  Expanded(
                    flex: 2,
                    child: Text(asString(rows[i]['label']), style: TextStyle(color: c.muted, fontSize: 13)),
                  ),
                  Expanded(
                    flex: 3,
                    child: Text(
                      asString(rows[i]['value']),
                      style: TextStyle(color: c.ink, fontSize: 13, fontWeight: FontWeight.w700),
                    ),
                  ),
                ],
              ),
            ),
        ],
      ),
    );
  }
}

/// _MiniHeader is the compact header shown once the picture scrolls away: back, a thumbnail, the
/// name, price and time, and a small add button or stepper.
class _MiniHeader extends StatelessWidget {
  const _MiniHeader({super.key, required this.imageId, required this.name, required this.price, required this.eta, required this.qty, required this.canAdd, required this.onSet});
  final String? imageId;
  final String name;
  final String price;
  final String eta;
  final int qty;
  final bool canAdd;
  final ValueChanged<int> onSet;

  @override
  Widget build(BuildContext context) {
    final HlColors c = context.hl.colors;
    return Container(
      padding: EdgeInsets.fromLTRB(6, MediaQuery.paddingOf(context).top + 4, 12, 8),
      decoration: BoxDecoration(
        color: c.surface,
        boxShadow: <BoxShadow>[BoxShadow(color: HlBrand.indigo.withValues(alpha: 0.1), blurRadius: 12, offset: const Offset(0, 3))],
      ),
      child: Row(
        children: <Widget>[
          IconButton(
            tooltip: tr('Back'),
            onPressed: () => goBack(context, 'product'),
            icon: Icon(FluentIcons.chevron_left_24_regular, color: c.ink),
          ),
          ClipRRect(
            borderRadius: BorderRadius.circular(10),
            child: Container(
              width: 40,
              height: 40,
              color: HlBrand.lavender,
              child: MediaById(id: imageId, fit: BoxFit.contain),
            ),
          ),
          const SizedBox(width: 10),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              mainAxisSize: MainAxisSize.min,
              children: <Widget>[
                Text(
                  name,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(color: c.ink, fontWeight: FontWeight.w800, fontSize: 14),
                ),
                Text(
                  '$price  •  $eta',
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(color: c.muted, fontSize: 12),
                ),
              ],
            ),
          ),
          if (canAdd)
            qty == 0
                ? _SmallButton(label: tr('ADD'), onTap: () => onSet(1))
                : Container(
                    height: 34,
                    decoration: BoxDecoration(
                      gradient: const LinearGradient(colors: HlBrand.cta),
                      borderRadius: BorderRadius.circular(10),
                    ),
                    child: Row(
                      children: <Widget>[
                        _StepIcon(icon: FluentIcons.subtract_16_filled, label: tr('Remove one'), onTap: () => onSet(qty - 1)),
                        Text(
                          '$qty',
                          style: const TextStyle(color: Colors.white, fontWeight: FontWeight.w900),
                        ),
                        _StepIcon(icon: FluentIcons.add_16_filled, label: tr('Add one more'), onTap: () => onSet(qty + 1)),
                      ],
                    ),
                  ),
        ],
      ),
    );
  }
}

class _SmallButton extends StatelessWidget {
  const _SmallButton({required this.label, required this.onTap});
  final String label;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) => Semantics(
    button: true,
    label: label,
    child: Pressable(
      onTap: onTap,
      child: Container(
        height: 34,
        padding: const EdgeInsets.symmetric(horizontal: 16),
        alignment: Alignment.center,
        decoration: BoxDecoration(
          color: HlBrand.lavender,
          borderRadius: BorderRadius.circular(10),
          border: Border.all(color: ctaEnd),
        ),
        child: Text(
          label,
          style: const TextStyle(color: ctaEnd, fontWeight: FontWeight.w900),
        ),
      ),
    ),
  );
}

class _StepIcon extends StatelessWidget {
  const _StepIcon({required this.icon, required this.label, required this.onTap});
  final IconData icon;
  final String label;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) => Semantics(
    button: true,
    label: label,
    child: InkWell(
      onTap: onTap,
      child: SizedBox(width: 32, height: 34, child: Icon(icon, size: 16, color: Colors.white)),
    ),
  );
}

class _CircleButton extends StatelessWidget {
  const _CircleButton({required this.icon, required this.label, required this.onTap});
  final IconData icon;
  final String label;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) => Semantics(
    button: true,
    label: label,
    child: Pressable(
      onTap: onTap,
      child: Container(
        width: 42,
        height: 42,
        decoration: BoxDecoration(
          color: Colors.white,
          shape: BoxShape.circle,
          boxShadow: <BoxShadow>[BoxShadow(color: HlBrand.indigo.withValues(alpha: 0.12), blurRadius: 8)],
        ),
        child: Icon(icon, color: HlBrand.violet, size: 22),
      ),
    ),
  );
}

/// _FactsStrip is the legal metrology line: net quantity, best before, origin, maker, FSSAI.
class _FactsStrip extends StatelessWidget {
  const _FactsStrip({required this.label, required this.product});
  final Map<String, dynamic> label;
  final Map<String, dynamic> product;

  @override
  Widget build(BuildContext context) {
    final HlColors c = context.hl.colors;
    final String net = asString(label['net_qty'], asString(product['net_qty']));
    final String best = asString(label['expiry_or_best_before']);
    final String origin = asString(label['country_of_origin'], asString(product['country_of_origin']));
    final String maker = asString(label['manufacturer'], asString(product['manufacturer']));
    final String fssai = asString(label['fssai_number']);
    final List<(IconData, String)> facts = <(IconData, String)>[
      if (net.isNotEmpty) (FluentIcons.scales_24_regular, '${tr('Net qty')}: $net'),
      if (best.isNotEmpty) (FluentIcons.clock_24_regular, '${tr('Best before')}: $best'),
      if (origin.isNotEmpty) (FluentIcons.globe_24_regular, '${tr('Origin')}: $origin'),
      if (maker.isNotEmpty) (FluentIcons.building_factory_24_regular, '${tr('Maker')}: $maker'),
      if (fssai.isNotEmpty) (FluentIcons.shield_checkmark_24_regular, 'FSSAI $fssai'),
    ];
    if (facts.isEmpty) {
      return const SizedBox.shrink();
    }
    return Container(
      width: double.infinity,
      margin: const EdgeInsets.only(top: 2),
      padding: const EdgeInsets.symmetric(horizontal: 18, vertical: 10),
      color: c.isNight ? c.raised : const Color(0xFFF4F2FA),
      child: Wrap(
        spacing: 14,
        runSpacing: 6,
        children: <Widget>[
          for (final (IconData i, String t) in facts)
            Row(
              mainAxisSize: MainAxisSize.min,
              children: <Widget>[
                Icon(i, size: 14, color: c.muted),
                const SizedBox(width: 4),
                Text(t, style: TextStyle(color: c.ink2, fontSize: 12)),
              ],
            ),
        ],
      ),
    );
  }
}

class _OfferRow extends StatelessWidget {
  const _OfferRow({required this.offer, required this.chosen, required this.onTap});
  final Offer offer;
  final bool chosen;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final HlColors c = context.hl.colors;
    final List<String> facts = <String>[
      if (offer.condition.isNotEmpty && offer.condition != 'new') conditionWords(offer.condition),
      if (offer.grade.isNotEmpty) offer.gradeMeaning.isEmpty ? tr('Grade {grade}', {'grade': offer.grade}) : tr('Grade {grade} — {meaning}', {'grade': offer.grade, 'meaning': offer.gradeMeaning}),
      if (offer.batteryHealth != null) tr('Battery {percent}%', {'percent': offer.batteryHealth}),
      if (offer.distanceM > 0) formatDistance(offer.distanceM),
    ];
    return Semantics(
      button: true,
      selected: chosen,
      label: '${formatRupees(offer.pricePaise)} from ${offer.sellerName}',
      child: Pressable(
        onTap: onTap,
        child: AnimatedContainer(
          duration: const Duration(milliseconds: 200),
          padding: const EdgeInsets.all(12),
          decoration: BoxDecoration(
            color: chosen ? HlBrand.lavender : c.surface,
            borderRadius: BorderRadius.circular(16),
            border: Border.all(color: chosen ? ctaEnd : HlBrand.lavenderLine, width: chosen ? 1.6 : 1),
          ),
          child: Row(
            children: <Widget>[
              Icon(chosen ? FluentIcons.radio_button_24_filled : FluentIcons.radio_button_24_regular, color: chosen ? ctaEnd : c.muted),
              const SizedBox(width: 10),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: <Widget>[
                    SellerLine(seller: offer.sellerName, store: offer.storeName),
                    if (facts.isNotEmpty) Text(facts.join(' · '), style: TextStyle(color: c.muted, fontSize: 12)),
                    if (!offer.inStock)
                      Text(
                        tr('Out of stock'),
                        style: TextStyle(color: c.danger, fontSize: 12, fontWeight: FontWeight.w700),
                      ),
                  ],
                ),
              ),
              Column(
                crossAxisAlignment: CrossAxisAlignment.end,
                children: <Widget>[
                  Text(
                    formatRupees(offer.pricePaise),
                    style: TextStyle(color: c.ink, fontWeight: FontWeight.w900, fontSize: 16),
                  ),
                  if (offer.discountBp > 0)
                    Text(
                      tr('{pct}% OFF', {'pct': (offer.discountBp / 100).round()}),
                      style: const TextStyle(color: HlBrand.saveGreen, fontSize: 12, fontWeight: FontWeight.w700),
                    ),
                ],
              ),
            ],
          ),
        ),
      ),
    );
  }
}

/// _AddBar is the sticky bottom bar: "ADD TO CART • ₹" (then a stepper and "View cart").
class _AddBar extends ConsumerWidget {
  const _AddBar({required this.product, required this.offer, required this.qty, required this.printing, required this.imageId, required this.onPrint});
  final Map<String, dynamic> product;
  final Offer offer;
  final int qty;
  final bool printing;
  final String? imageId;
  final VoidCallback onPrint;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final HlColors c = context.hl.colors;
    final double bottom = MediaQuery.paddingOf(context).bottom;
    void set(int n) => ref.read(basketProvider.notifier).set(BasketLine.fromOffer(product, offer, n.clamp(0, offer.maxPerOrder > 0 ? offer.maxPerOrder : 20)));
    // fly plays the add moment with the product's own picture (already cached by the hero).
    Future<void> fly(BuildContext bc) async {
      final String? id = imageId;
      final MediaView? m = id == null || id.isEmpty ? null : await ref.read(mediaCacheProvider).view(id).catchError((Object _) => null);
      if (bc.mounted) {
        AddToCartFx.playFrom(bc, image: HlMedia.provider(m));
      }
    }

    Widget body;
    if (!offer.inStock) {
      body = Container(
        height: 54,
        alignment: Alignment.center,
        decoration: BoxDecoration(color: c.recess, borderRadius: BorderRadius.circular(16)),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: <Widget>[
            const MascotView(pose: MascotPose.outOfStock, size: 40, motion: MascotMotion.still),
            Text(
              tr('Out of stock at this store'),
              style: TextStyle(color: c.muted, fontWeight: FontWeight.w800),
            ),
          ],
        ),
      );
    } else if (printing) {
      body = _BigCta(label: tr('Choose files to print'), onTap: onPrint);
    } else if (qty == 0) {
      body = Builder(
        builder: (BuildContext bc) => _BigCta(
          label: tr('ADD TO CART'),
          icon: FluentIcons.add_24_filled,
          onTap: () {
            fly(bc);
            set(1);
          },
        ),
      );
    } else {
      body = Row(
        children: <Widget>[
          Container(
            height: 54,
            padding: const EdgeInsets.symmetric(horizontal: 6),
            decoration: BoxDecoration(
              color: HlBrand.lavender,
              borderRadius: BorderRadius.circular(16),
              border: Border.all(color: ctaEnd),
            ),
            child: Row(
              children: <Widget>[
                IconButton(
                  tooltip: tr('Remove one'),
                  onPressed: () => set(qty - 1),
                  icon: const Icon(FluentIcons.subtract_24_regular, color: ctaEnd),
                ),
                Text(
                  '$qty',
                  style: const TextStyle(color: ctaEnd, fontWeight: FontWeight.w900, fontSize: 18),
                ),
                Builder(
                  builder: (BuildContext bc) => IconButton(
                    tooltip: tr('Add one more'),
                    onPressed: () {
                      fly(bc);
                      set(qty + 1);
                    },
                    icon: const Icon(FluentIcons.add_24_filled, color: ctaEnd),
                  ),
                ),
              ],
            ),
          ),
          const SizedBox(width: 10),
          Expanded(child: _CartCta(onTap: () => context.push('/basket'))), // a full page over the shell
        ],
      );
    }
    return Container(
      padding: EdgeInsets.fromLTRB(14, 10, 14, 10 + bottom),
      decoration: BoxDecoration(
        color: c.surface,
        boxShadow: <BoxShadow>[BoxShadow(color: HlBrand.indigo.withValues(alpha: 0.1), blurRadius: 16, offset: const Offset(0, -4))],
      ),
      child: AnimatedSwitcher(
        duration: const Duration(milliseconds: 220),
        child: KeyedSubtree(key: ValueKey<int>(qty == 0 ? 0 : 1), child: body),
      ),
    );
  }
}

/// _CartCta is "N items • ₹X | View cart →", from the whole cart.
class _CartCta extends ConsumerWidget {
  const _CartCta({required this.onTap});
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final List<BasketLine> lines = ref.watch(basketProvider);
    final int n = lines.fold(0, (int a, BasketLine l) => a + l.qty);
    final int total = lines.fold(0, (int a, BasketLine l) => a + l.qty * l.pricePaise);
    final String items = n == 1 ? tr('1 item') : tr('{count} items', {'count': n});
    return Semantics(
      button: true,
      label: '$items, ${formatRupees(total)}. ${tr('View cart')}',
      child: Pressable(
        onTap: onTap,
        child: Container(
          height: 54,
          padding: const EdgeInsets.symmetric(horizontal: 14),
          decoration: BoxDecoration(
            gradient: const LinearGradient(colors: HlBrand.cta),
            borderRadius: BorderRadius.circular(16),
            boxShadow: <BoxShadow>[BoxShadow(color: ctaGlow.withValues(alpha: 0.55), blurRadius: 14, offset: const Offset(0, 6))],
          ),
          child: Row(
            children: <Widget>[
              Column(
                mainAxisAlignment: MainAxisAlignment.center,
                crossAxisAlignment: CrossAxisAlignment.start,
                children: <Widget>[
                  Text(
                    items,
                    style: TextStyle(color: onCta.withValues(alpha: 0.85), fontSize: 11.5, fontWeight: FontWeight.w700),
                  ),
                  Text(
                    formatRupees(total),
                    style: const TextStyle(color: onCta, fontSize: 16, fontWeight: FontWeight.w900),
                  ),
                ],
              ),
              Container(width: 1, height: 26, margin: const EdgeInsets.symmetric(horizontal: 12), color: onCta.withValues(alpha: 0.35)),
              Expanded(
                child: Text(
                  tr('View cart'),
                  style: const TextStyle(color: onCta, fontSize: 15.5, fontWeight: FontWeight.w900),
                ),
              ),
              const Icon(FluentIcons.arrow_right_24_filled, color: onCta, size: 20),
            ],
          ),
        ),
      ),
    );
  }
}

class _BigCta extends StatelessWidget {
  const _BigCta({required this.label, required this.onTap, this.icon});
  final String label;
  final VoidCallback onTap;
  final IconData? icon;

  @override
  Widget build(BuildContext context) => Semantics(
    button: true,
    label: label,
    child: Pressable(
      onTap: onTap,
      child: Container(
        height: 54,
        alignment: Alignment.center,
        decoration: BoxDecoration(
          gradient: const LinearGradient(colors: HlBrand.cta),
          borderRadius: BorderRadius.circular(16),
          boxShadow: <BoxShadow>[BoxShadow(color: ctaGlow.withValues(alpha: 0.55), blurRadius: 14, offset: const Offset(0, 6))],
        ),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: <Widget>[
            Text(
              label,
              style: const TextStyle(color: onCta, fontWeight: FontWeight.w900, fontSize: 16, letterSpacing: 0.4),
            ),
            if (icon != null) ...<Widget>[const SizedBox(width: 8), Icon(icon, color: onCta, size: 20)],
          ],
        ),
      ),
    ),
  );
}

/// _returnWords says what a category's return rule (server: return_condition) means for the buyer.
String _returnWords(String condition, bool returnable) => switch (condition) {
  'none' => tr('This item cannot be returned.'),
  'reported_at_delivery' => tr('Check it at the door. Report a wrong or damaged item before the rider leaves.'),
  'size_or_defect' => tr('Size exchange or a defect, with the tag and box.'),
  'defects_only' => tr('Defects only, in the original box.'),
  'unopened' => tr('Unopened, in its original pack.'),
  _ => returnable ? tr('Unused, with the tag and box.') : tr('Check before you accept at the door.'),
};
