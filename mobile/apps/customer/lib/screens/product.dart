// The product page (MILESTONE2_DESIGN 4.5). The picture flies in from its card onto an orbit stage
// (drag to turn). Electronics and home furniture use the dark studio; everything else the day
// canvas. Below: offers from each seller (seller always named), sizes and variants, key specs,
// policy tiles (returns from the category's real rule) and, for home furniture, the dark shipping
// sheet. Purchase only — HyperLocall does not rent anything.

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import '../state.dart';
import '../ui/common.dart';
import '../ui/look.dart';
import 'health.dart';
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

/// _ProductScreenState holds the answer and the chosen offer.
class _ProductScreenState extends ConsumerState<ProductScreen> {
  /// _load is the request.
  late Future<Map<String, dynamic>> _load = _fetch();

  /// _offerId is the chosen seller's offer (defaults to the first in stock).
  String? _offerId;

  /// _fetch reads the product near the chosen place.
  Future<Map<String, dynamic>> _fetch() {
    final Place? p = ref.read(placeProvider);
    return ref.read(apiProvider).get('/v1/products/${Uri.encodeComponent(widget.productId)}',
        query: p == null ? null : <String, Object?>{'lat': p.lat, 'lng': p.lng});
  }

  /// _serviceOf finds which service a category belongs to (from the start call).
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
    return Loaded<Map<String, dynamic>>(
      future: _load,
      onRetry: () => setState(() { _load = _fetch(); }),
      builder: (BuildContext c, Map<String, dynamic> out) => _page(c, out),
    );
  }

  /// _page draws the loaded product.
  Widget _page(BuildContext context, Map<String, dynamic> out) {
    final HlThemeData t = context.hl;
    final Map<String, dynamic> product = asMap(out['product']);
    final Map<String, dynamic> category = asMap(out['category']);
    final List<Offer> offers = asMapList(out['offers']).map(Offer.fromJson).toList();
    final List<Map<String, dynamic>> specs = asMapList(out['specs']);
    final List<Map<String, dynamic>> variants = asMapList(out['variants']);
    final String layout = asString(category['layout'], 'aisle');
    // The server names the service; older answers fall back to the start call's tabs.
    final String service = asString(category['service_key'], _serviceOf(asInt(category['id'])));
    final bool printing = service == 'printing';
    final bool furniture = service == 'home';
    final bool dark = layout == 'pedestal' || furniture;
    final Color ink = dark ? t.colors.onStudio : t.colors.ink;
    final Color ink2 = dark ? t.colors.onStudio.withValues(alpha: 0.72) : t.colors.ink2;
    final List<String> images = (product['image_ids'] as List<dynamic>? ?? <dynamic>[]).map((Object? e) => asString(e)).toList();

    if (offers.isEmpty) {
      return PageFrame(
        title: asString(product['name']),
        routeName: 'product',
        body: Center(child: StateMessage(lottieKey: 'cust.browse.no_stores_nearby', title: tr('No store near you has this right now.'))),
      );
    }
    final Offer offer = offers.firstWhere((Offer o) => o.offerId == _offerId,
        orElse: () => offers.firstWhere((Offer o) => o.inStock, orElse: () => offers.first));
    final int qty = ref.watch(basketProvider.select((List<BasketLine> b) => b.where((BasketLine l) => l.offerId == offer.offerId).fold(0, (int n, BasketLine l) => n + l.qty)));
    final List<Map<String, dynamic>> keySpecs = specs.where((Map<String, dynamic> s) => asBool(s['key_card'])).take(4).toList();
    final int returnHours = asInt(category['return_window_hours']);
    // Garden & Farm and Food: the sellers' licence numbers, the veg mark, and the safety notice on
    // fertilisers and pesticides (server goods class "chemical").
    final List<Map<String, dynamic>> licences = asMapList(out['licences']);
    final bool chemical = asString(out['goods_class']) == 'chemical';
    final String diet = asString(asMap(product['specs'])['diet']);
    // Medicines that need a prescription carry the teal chip (the category's set-up says so).
    final bool rx = asBool(category['prescription_required']) ||
        (ref.read(experienceProvider).data?.tabs.expand((ServiceTab s) => s.categories).any((CategoryInfo c) => c.id == asInt(category['id']) && c.prescriptionRequired) ?? false);
    final bool showRepairs = furniture && (ref.read(experienceProvider).data?.has('repairs') ?? false);

    return PageFrame(
      title: asString(product['brand']),
      routeName: 'product',
      dark: dark,
      actions: <Widget>[WishlistHeart(productId: widget.productId, dark: dark)],
      bottom: Row(children: <Widget>[
        Expanded(
          child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
            Text(printing ? tr('{amount} a page', {'amount': formatRupees(offer.pricePaise)}) : formatRupees(offer.pricePaise), style: t.type.price.copyWith(color: ink)),
            if (offer.mrpPaise > offer.pricePaise)
              Text('MRP ${formatRupees(offer.mrpPaise)}', style: t.type.caption.copyWith(decoration: TextDecoration.lineThrough, color: ink2)),
          ]),
        ),
        if (!offer.inStock)
          Text(tr('Out of stock'), style: t.type.label.copyWith(color: t.colors.danger))
        else if (printing)
          // Printing is ordered as files, page ranges and copies, not as a shelf quantity.
          SizedBox(
            width: 200,
            child: PrimaryPill(
              label: tr('Choose files to print'),
              dark: true,
              onPressed: () => context.pushNamed('print', pathParameters: <String, String>{'productId': widget.productId},
                  queryParameters: <String, String>{'offer': offer.offerId}),
            ),
          )
        else
          SizedBox(
            width: 168,
            child: AddStepper(
              qty: qty,
              maxQty: offer.maxPerOrder,
              productName: asString(product['name']),
              dark: dark,
              onChanged: (int n) => ref.read(basketProvider.notifier).set(BasketLine.fromOffer(product, offer, n)),
            ),
          ),
      ]),
      body: ListView(padding: EdgeInsets.only(bottom: t.space.xxl), children: <Widget>[
        Stack(children: <Widget>[
          OrbitStage(
            dark: dark,
            height: 320,
            heroTag: 'product-${widget.productId}',
            child: MediaById(id: images.isEmpty ? null : images.first, fit: BoxFit.contain),
          ),
          // The optional 3D view, only on high-tier phones and only when a GLB model was uploaded.
          Positioned(right: t.space.lg, bottom: t.space.md, child: _View3dSlot(mediaIds: images, title: asString(product['name']), dark: dark)),
        ]),
        Padding(
          padding: EdgeInsets.symmetric(horizontal: t.space.lg),
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
            Row(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
              if (diet.isNotEmpty) Padding(padding: EdgeInsets.only(top: 6, right: t.space.sm), child: VegMark(diet: diet, size: 18)),
              Expanded(child: Text(asString(product['name']), style: t.type.title.copyWith(color: ink))),
            ]),
            Text(asString(product['unit_label']), style: t.type.body.copyWith(color: ink2)),
            if (rx) ...<Widget>[SizedBox(height: t.space.xs), const RxNeededChip()],
            SizedBox(height: t.space.sm),
            SellerLine(seller: offer.sellerName, store: offer.storeName, onDark: dark),
            if (offer.onlyLeft != null) ...<Widget>[
              SizedBox(height: t.space.xs),
              // Real stock from the store (MASTER_PROMPT: urgency only from real data).
              Text(tr('Only {only_left} left at this store', {'only_left': offer.onlyLeft}), style: t.type.caption.copyWith(color: t.colors.warning)),
            ],
            if (variants.length > 1) ...<Widget>[
              SizedBox(height: t.space.lg),
              Text(tr('Options'), style: t.type.label.copyWith(color: ink)),
              SizedBox(height: t.space.sm),
              SizeGrid(
                options: <SizeOption>[
                  for (final Map<String, dynamic> v in variants)
                    SizeOption(id: asString(v['product_id']), label: _variantLabel(asMap(v['variant'])), available: true),
                ],
                selected: widget.productId,
                onSelected: (SizeOption o) {
                  if (o.id != widget.productId) {
                    context.replace('/product/${o.id}');
                  }
                },
              ),
            ],
            if (keySpecs.isNotEmpty) ...<Widget>[
              SizedBox(height: t.space.lg),
              Wrap(spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
                for (final Map<String, dynamic> s in keySpecs) _SpecChip(label: asString(s['label']), value: asString(s['value']), dark: dark),
              ]),
            ],
            if (specs.isNotEmpty)
              Align(
                alignment: Alignment.centerLeft,
                child: TextButton(
                  onPressed: () => _showSpecs(context, specs, asString(product['description'])),
                  child: Text(tr('All details'), style: t.type.label.copyWith(color: dark ? t.colors.onStudio : t.colors.link)),
                ),
              ),
            SizedBox(height: t.space.md),
            Text(offers.length > 1 ? tr('{count} sellers near you', {'count': offers.length}) : tr('Sold here'), style: t.type.heading.copyWith(color: ink)),
            SizedBox(height: t.space.sm),
            for (final Offer o in offers)
              Padding(
                padding: EdgeInsets.only(bottom: t.space.sm),
                child: _OfferRow(offer: o, chosen: o.offerId == offer.offerId, dark: dark, onTap: () => setState(() => _offerId = o.offerId)),
              ),
            SizedBox(height: t.space.md),
            Row(children: <Widget>[
              Expanded(
                child: PolicyTile(
                  icon: Icons.assignment_return_rounded,
                  title: returnHours > 0 ? '${_hoursText(returnHours)} returns' : tr('No returns'),
                  body: asString(category['return_condition'], returnHours > 0 ? tr('Unused, with the tag and box.') : tr('Check before you accept at the door.')),
                ),
              ),
              SizedBox(width: t.space.sm),
              Expanded(
                child: PolicyTile(
                  icon: Icons.verified_user_rounded,
                  title: tr('Named seller'),
                  body: tr('The bill comes from the store that sells it.'),
                ),
              ),
            ]),
            if (chemical) ...<Widget>[SizedBox(height: t.space.md), const SafetyNotice()],
            if (licences.isNotEmpty) ...<Widget>[SizedBox(height: t.space.md), LicenceRows(licences: licences, dark: dark)],
            if (furniture) ...<Widget>[
              SizedBox(height: t.space.md),
              PolicyTile(
                icon: Icons.local_shipping_rounded,
                title: tr('Delivery and set-up'),
                body: tr('Large items come in a slot you choose at checkout.'),
                onTap: () => _showShipping(context, showRepairs),
              ),
            ],
          ]),
        ),
      ]),
    );
  }

  /// _variantLabel writes a variant like "M · Blue".
  static String _variantLabel(Map<String, dynamic> v) => v.values.map((Object? e) => asString(e)).where((String s) => s.isNotEmpty).join(' · ');

  /// _hoursText writes a return window ("7-day", "48-hour").
  static String _hoursText(int h) => h % 24 == 0 ? '${h ~/ 24}-day' : '$h-hour';

  /// _showSpecs opens every detail grouped as the spec template lays them out.
  void _showSpecs(BuildContext context, List<Map<String, dynamic>> specs, String description) {
    showHlSheet<void>(context, builder: (BuildContext c) {
      final HlThemeData t = c.hl;
      // rows lists the details with a heading each time the group changes.
      final List<Widget> rows = <Widget>[];
      String group = '';
      for (final Map<String, dynamic> s in specs) {
        final String g = asString(s['group']);
        if (g != group && g.isNotEmpty) {
          rows.add(Padding(padding: EdgeInsets.only(top: t.space.lg, bottom: t.space.xs), child: Text(g, style: t.type.label)));
        }
        group = g;
        rows.add(Padding(
            padding: EdgeInsets.symmetric(vertical: t.space.xs),
            child: Row(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
              Expanded(child: Text(asString(s['label']), style: t.type.body.copyWith(color: t.colors.ink2))),
              Expanded(child: Text(asString(s['value']), style: t.type.body)),
            ]),
          ));
      }
      return ListView(shrinkWrap: true, padding: EdgeInsets.all(t.space.lg), children: <Widget>[
        Text(tr('Details'), style: t.type.title),
        if (description.isNotEmpty) Padding(padding: EdgeInsets.only(top: t.space.sm), child: Text(description, style: t.type.body)),
        ...rows,
      ]);
    });
  }

  /// _showShipping is the dark furniture shipping sheet: how the slot works, and an optional
  /// fitting visit when Repairs is open here.
  void _showShipping(BuildContext context, bool repairs) {
    showHlSheet<void>(context, dark: true, builder: (BuildContext c) {
      final HlThemeData t = c.hl;
      final Color ink = t.colors.onStudio;
      // row is one step of the shipping explanation.
      Widget row(IconData icon, String title, String body) => Padding(
            padding: EdgeInsets.only(bottom: t.space.md),
            child: Row(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
              Icon(icon, color: t.colors.accent),
              SizedBox(width: t.space.md),
              Expanded(
                child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                  Text(title, style: t.type.label.copyWith(color: ink)),
                  Text(body, style: t.type.caption.copyWith(color: ink.withValues(alpha: 0.72))),
                ]),
              ),
            ]),
          );
      return Padding(
        padding: EdgeInsets.all(t.space.xl),
        child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          Text(tr('Shipping'), style: t.type.title.copyWith(color: ink)),
          SizedBox(height: t.space.lg),
          row(Icons.event_available_rounded, tr('Pick a delivery slot'), tr('At checkout you choose the day and time window the store can deliver.')),
          row(Icons.inventory_2_rounded, tr('Check at the door'), tr('Look the item over before you share your delivery code.')),
          row(Icons.receipt_long_rounded, tr('Bill from the seller'), tr('The tax invoice comes from the store that sells it.')),
          if (repairs) ...<Widget>[
            SizedBox(height: t.space.sm),
            SecondaryButton(
              label: tr('Book a fitter (optional)'),
              icon: Icons.handyman_rounded,
              onPressed: () {
                Navigator.of(c).pop();
                context.push('/book/repairs');
              },
            ),
          ],
        ]),
      );
    });
  }
}

/// _SpecChip is one key spec on the product page.
class _SpecChip extends StatelessWidget {
  /// Creates the chip.
  const _SpecChip({required this.label, required this.value, required this.dark});

  /// label names the spec.
  final String label;

  /// value is the spec's value.
  final String value;

  /// dark draws it on the studio.
  final bool dark;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final Color ink = dark ? t.colors.onStudio : t.colors.ink;
    return Container(
      padding: EdgeInsets.symmetric(horizontal: t.space.md, vertical: t.space.sm),
      decoration: BoxDecoration(
        color: dark ? t.colors.onStudio.withValues(alpha: 0.08) : t.colors.surface,
        borderRadius: BorderRadius.circular(t.radius.md),
        border: Border.all(color: dark ? t.colors.onStudio.withValues(alpha: 0.12) : t.colors.hairline),
      ),
      child: Column(crossAxisAlignment: CrossAxisAlignment.start, mainAxisSize: MainAxisSize.min, children: <Widget>[
        Text(value, style: t.type.label.copyWith(color: ink)),
        Text(label, style: t.type.caption.copyWith(color: ink.withValues(alpha: 0.7))),
      ]),
    );
  }
}

/// _OfferRow is one seller's offer: price, seller, condition, distance.
class _OfferRow extends StatelessWidget {
  /// Creates the row.
  const _OfferRow({required this.offer, required this.chosen, required this.dark, required this.onTap});

  /// offer is the seller's offer.
  final Offer offer;

  /// chosen marks the offer the basket buttons use.
  final bool chosen;

  /// dark draws it on the studio.
  final bool dark;

  /// onTap chooses it.
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final Color ink = dark ? t.colors.onStudio : t.colors.ink;
    final List<String> facts = <String>[
      if (offer.condition.isNotEmpty && offer.condition != 'new') conditionWords(offer.condition),
      if (offer.grade.isNotEmpty) offer.gradeMeaning.isEmpty ? tr('Grade {grade}', {'grade': offer.grade}) : tr('Grade {grade} — {meaning}', {'grade': offer.grade, 'meaning': offer.gradeMeaning}),
      if (offer.batteryHealth != null) tr('Battery {percent}%', {'percent': offer.batteryHealth}),
      formatDistance(offer.distanceM),
    ];
    return HlCard(
      onTap: onTap,
      semanticLabel: '${formatRupees(offer.pricePaise)} from ${offer.sellerName}${chosen ? ', chosen' : ''}',
      colour: dark ? t.colors.onStudio.withValues(alpha: chosen ? 0.14 : 0.06) : (chosen ? t.colors.tint(t.colors.accent, 0.1) : t.colors.surface),
      child: Row(children: <Widget>[
        Icon(chosen ? Icons.radio_button_checked_rounded : Icons.radio_button_off_rounded, color: chosen ? t.colors.accent : ink.withValues(alpha: 0.5)),
        SizedBox(width: t.space.md),
        Expanded(
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
            SellerLine(seller: offer.sellerName, store: offer.storeName, onDark: dark),
            Text(facts.join(' · '), style: t.type.caption.copyWith(color: ink.withValues(alpha: 0.7))),
            if (!offer.inStock) Text(tr('Out of stock'), style: t.type.caption.copyWith(color: t.colors.danger)),
          ]),
        ),
        Column(crossAxisAlignment: CrossAxisAlignment.end, children: <Widget>[
          Text(formatRupees(offer.pricePaise), style: t.type.price.copyWith(color: ink)),
          if (offer.discountBp > 0) Text('${formatBasisPoints(offer.discountBp)} off', style: t.type.caption.copyWith(color: t.colors.sale)),
        ]),
      ]),
    );
  }
}

/// _View3dSlot shows "View in 3D" when one of the product's media is a GLB model and the phone is
/// high tier. Other phones look nothing up and draw nothing.
class _View3dSlot extends ConsumerWidget {
  /// Creates the slot.
  const _View3dSlot({required this.mediaIds, required this.title, required this.dark});

  /// mediaIds are the product's media ids (pictures and, maybe, one model).
  final List<String> mediaIds;

  /// title is the product's name.
  final String title;

  /// dark draws the button for the studio stage.
  final bool dark;

  /// _firstModel finds the first GLB model among [ids] (a few cached lookups).
  static Future<MediaView?> _firstModel(MediaCache cache, List<String> ids) async {
    for (final String id in ids.take(8)) {
      final MediaView? v = await cache.view(id);
      if (v != null && v.kind == 'model') {
        return v;
      }
    }
    return null;
  }

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final DeviceTier tier = ref.read(servicesProvider).tier;
    if (tier != DeviceTier.high || mediaIds.isEmpty) {
      return const SizedBox.shrink();
    }
    return FutureBuilder<MediaView?>(
      future: _firstModel(ref.read(mediaCacheProvider), mediaIds),
      builder: (BuildContext c, AsyncSnapshot<MediaView?> s) =>
          canShow3d(s.data, tier) ? View3dButton(model: s.data!, title: title, dark: dark) : const SizedBox.shrink(),
    );
  }
}
