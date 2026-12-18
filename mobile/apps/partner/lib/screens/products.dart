// Products and prices: the shop's offers (price, MRP, per-order limit, low-stock level, on/off,
// subscribable), adding a product (find it by barcode in the shared catalog, or propose a new one
// with camera photos — up to 8, shrunk to WebP by the server on upload — for HyperLocall to check),
// and promotions (a percent or flat discount on chosen products, checked by HyperLocall before it
// shows; stopping one is one tap). Prices are typed in rupees and sent in paise.

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import '../router.dart';
import '../state.dart';
import '../ui.dart';
import 'stock_tools.dart';

/// stockListProvider is the shop's offers with stock (the same rows the Stock tab shows).
final FutureProvider<List<Map<String, dynamic>>> stockListProvider =
    FutureProvider<List<Map<String, dynamic>>>((Ref ref) => ref.watch(apiProvider).getList('/v1/partner/stock', 'stock'));

/// rupeesText shows paise as a plain rupee figure for a text field ("120.50", "120").
String rupeesText(int paise) => paise % 100 == 0 ? '${paise ~/ 100}' : '${paise ~/ 100}.${(paise % 100).toString().padLeft(2, '0')}';

/// ProductsScreen lists every offer; tapping one edits its price and limits.
class ProductsScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const ProductsScreen({super.key});

  @override
  ConsumerState<ProductsScreen> createState() => _ProductsScreenState();
}

/// _ProductsScreenState holds the search.
class _ProductsScreenState extends ConsumerState<ProductsScreen> {
  /// _query narrows the list.
  String _query = '';

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return HlPage(
      title: tr('Prices'),
      onBack: () => goBack(context, 'products'),
      actions: <Widget>[HlIconButton(icon: FluentIcons.add_24_regular, label: tr('Add product'), onPressed: () => context.push('/products/new'))],
      body: HlLoaded<List<Map<String, dynamic>>>(
        future: ref.watch(stockListProvider.future),
        onRetry: () => ref.invalidate(stockListProvider),
        builder: (BuildContext c, List<Map<String, dynamic>> all) {
          final List<Map<String, dynamic>> rows = all.where((Map<String, dynamic> r) => _query.isEmpty || asString(r['name']).toLowerCase().contains(_query)).toList();
          return ListView(padding: EdgeInsets.fromLTRB(t.space.lg, 0, t.space.lg, t.space.xxl), children: <Widget>[
            HlSearchBar(hint: tr('Find a product'), onChanged: (String q) => setState(() => _query = q.trim().toLowerCase())),
            SizedBox(height: t.space.md),
            if (rows.isEmpty) StateMessage(lottieKey: 'all.empty_search', title: tr('Nothing matches.')),
            for (final Map<String, dynamic> r in rows)
              Padding(
                padding: EdgeInsets.only(bottom: t.space.sm),
                child: HlCard(
                  key: ValueKey<String>('offer-${asString(r['offer_id'])}'),
                  onTap: () async {
                    final bool? saved = await showHlSheet<bool>(context, builder: (BuildContext s) => OfferSheet(row: r));
                    if (saved == true) {
                      ref.invalidate(stockListProvider);
                    }
                  },
                  child: Row(children: <Widget>[
                    Expanded(
                      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                        Text(asString(r['name']), maxLines: 2, overflow: TextOverflow.ellipsis, style: t.type.label),
                        Text('${asString(r['unit'])} · ${tr('{n} free', {'n': asInt(r['free'])})}', style: t.type.caption),
                        if (asString(r['product_status']) == 'pending') Text(tr('HyperLocall is checking this product'), style: t.type.caption.copyWith(color: t.colors.warning)),
                        if (r['is_active'] == false) Text(tr('Hidden from customers'), style: t.type.caption.copyWith(color: t.colors.muted)),
                      ]),
                    ),
                    Text(formatRupees(asInt(r['price_paise'])), style: t.type.price),
                    IconButton(
                      key: ValueKey<String>('tags-${asString(r['offer_id'])}'),
                      tooltip: tr('Tags'),
                      icon: Icon(FluentIcons.tag_24_regular, color: t.colors.link),
                      onPressed: () => editProductTags(context, ref, productId: asString(r['product_id'])),
                    ),
                  ]),
                ),
              ),
          ]);
        },
      ),
    );
  }
}

/// OfferSheet edits one offer's price, MRP, limits, visibility and subscription. Returns true when saved.
class OfferSheet extends ConsumerStatefulWidget {
  /// Creates the sheet.
  const OfferSheet({super.key, required this.row});

  /// row is the stock row.
  final Map<String, dynamic> row;

  @override
  ConsumerState<OfferSheet> createState() => _OfferSheetState();
}

/// _OfferSheetState holds the fields.
class _OfferSheetState extends ConsumerState<OfferSheet> {
  /// _price is the selling price in rupees.
  late final TextEditingController _price = TextEditingController(text: rupeesText(asInt(widget.row['price_paise'])));

  /// _mrp is the MRP in rupees (blank keeps it).
  final TextEditingController _mrp = TextEditingController();

  /// _max is the most one order may take (blank keeps it).
  final TextEditingController _max = TextEditingController();

  /// _low is the low-stock warning level.
  late final TextEditingController _low = TextEditingController(text: '${asInt(widget.row['low_stock_at'])}');

  /// _active shows the item to customers.
  late bool _active = widget.row['is_active'] != false;

  /// _subscribable lets customers subscribe to it (null: unchanged).
  bool? _subscribable;

  /// _busy is true while saving.
  bool _busy = false;

  @override
  void dispose() {
    _price.dispose();
    _mrp.dispose();
    _max.dispose();
    _low.dispose();
    super.dispose();
  }

  /// _save sends only what changed.
  Future<void> _save() async {
    final int? price = rupeesToPaise(_price.text);
    final int? mrp = _mrp.text.trim().isEmpty ? null : rupeesToPaise(_mrp.text);
    if (price == null || price <= 0 || (_mrp.text.trim().isNotEmpty && mrp == null)) {
      showHlToast(context, tr('Check the price.'), error: true);
      return;
    }
    setState(() => _busy = true);
    final String id = Uri.encodeComponent(asString(widget.row['offer_id']));
    try {
      await ref.read(apiProvider).patch('/v1/partner/offers/$id', body: <String, dynamic>{
        'price_paise': price,
        'mrp_paise': ?mrp,
        if (int.tryParse(_max.text.trim()) != null) 'max_per_order': int.parse(_max.text.trim()),
        if (int.tryParse(_low.text.trim()) != null) 'low_stock_at': int.parse(_low.text.trim()),
        'is_active': _active,
      });
      if (_subscribable != null) {
        await ref.read(apiProvider).put('/v1/partner/offers/$id/subscribable', body: <String, dynamic>{'on': _subscribable});
      }
      if (mounted) {
        Navigator.of(context).pop(true);
      }
    } on ApiError catch (e) {
      if (mounted) {
        setState(() => _busy = false);
        showHlToast(context, e.message, error: true);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return Padding(
      padding: EdgeInsets.fromLTRB(t.space.xl, t.space.lg, t.space.xl, t.space.xl + MediaQuery.viewInsetsOf(context).bottom),
      child: SingleChildScrollView(
        child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          Text(asString(widget.row['name']), style: t.type.title),
          TextBox(key: const ValueKey<String>('offer-price'), controller: _price, label: tr('Selling price (₹)'), keyboard: const TextInputType.numberWithOptions(decimal: true), max: 10, example: '54', note: tr('Customer pays you this for one piece.')),
          TextBox(controller: _mrp, label: tr('MRP (₹) — leave blank to keep'), example: '56', note: tr('The price printed on the pack.'), keyboard: const TextInputType.numberWithOptions(decimal: true), max: 10),
          TextBox(controller: _max, label: tr('Most per order — leave blank to keep'), example: '5', note: tr('One customer cannot buy more than this in one order.'), keyboard: TextInputType.number, max: 4),
          TextBox(controller: _low, label: tr('Warn me when stock falls to'), example: '10', keyboard: TextInputType.number, max: 6),
          SwitchRow(label: tr('Show to customers'), value: _active, onChanged: (bool v) => setState(() => _active = v)),
          SwitchRow(label: tr('Customers may subscribe (daily or weekly)'), value: _subscribable ?? false, onChanged: (bool v) => setState(() => _subscribable = v)),
          SizedBox(height: t.space.md),
          PrimaryPill(key: const ValueKey<String>('offer-save'), label: tr('Save'), phase: _busy ? ButtonPhase.loading : ButtonPhase.idle, onPressed: _busy ? null : _save),
        ]),
      ),
    );
  }
}

/// ProductNewScreen adds a product: by barcode from the shared catalog, or a new one with photos.
class ProductNewScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const ProductNewScreen({super.key});

  @override
  ConsumerState<ProductNewScreen> createState() => _ProductNewScreenState();
}

/// _ProductNewScreenState holds the form.
class _ProductNewScreenState extends ConsumerState<ProductNewScreen> {
  /// _gtin is the barcode number.
  final TextEditingController _gtin = TextEditingController();

  /// _name, _brand, _unit and _origin describe a new product.
  final TextEditingController _name = TextEditingController(), _brand = TextEditingController(), _unit = TextEditingController(), _origin = TextEditingController(text: 'India');

  /// _price, _mrp and _stock are the shop's offer.
  final TextEditingController _price = TextEditingController(), _mrp = TextEditingController(), _stock = TextEditingController();

  /// _found is the catalog product found by barcode (null: none yet / not found).
  Map<String, dynamic>? _found;

  /// _looked is true once a barcode lookup ran.
  bool _looked = false;

  /// _category is the chosen category (none until the owner picks).
  int? _category;

  /// _photos are uploaded photo ids (at most 8).
  final List<String> _photos = <String>[];

  /// _specFields are the details this category asks for (colour, size, material…), loaded when a
  /// category is chosen; empty when it asks for none.
  List<Map<String, dynamic>> _specFields = <Map<String, dynamic>>[];

  /// _specText holds typed details and _specPick chosen ones, by detail key.
  final Map<String, TextEditingController> _specText = <String, TextEditingController>{};
  final Map<String, String> _specPick = <String, String>{};

  /// _specsLoading is true while the category's detail list loads.
  bool _specsLoading = false;

  /// _busy is true while working.
  bool _busy = false;

  @override
  void dispose() {
    for (final TextEditingController c in <TextEditingController>[_gtin, _name, _brand, _unit, _origin, _price, _mrp, _stock]) {
      c.dispose();
    }
    for (final TextEditingController c in _specText.values) {
      c.dispose();
    }
    super.dispose();
  }

  /// _chooseCategory picks the category and loads the details it asks for.
  Future<void> _chooseCategory(int id) async {
    setState(() {
      _category = id;
      _specsLoading = true;
    });
    try {
      final Map<String, dynamic> out = await ref.read(apiProvider).get('/v1/partner/catalog/spec-fields', query: <String, Object?>{'category_id': id});
      if (!mounted || _category != id) {
        return;
      }
      setState(() {
        _specFields = asMapList(out['fields']).where((Map<String, dynamic> f) => asString(f['key']) != 'country_of_origin').toList();
        for (final Map<String, dynamic> f in _specFields) {
          _specText.putIfAbsent(asString(f['key']), TextEditingController.new);
        }
      });
    } on ApiError catch (e) {
      if (mounted) {
        setState(() => _specFields = <Map<String, dynamic>>[]);
        showHlToast(context, e.message, error: true);
      }
    } finally {
      if (mounted) {
        setState(() => _specsLoading = false);
      }
    }
  }

  /// _specValue is what the owner gave for one detail ('' when nothing).
  String _specValue(Map<String, dynamic> f) {
    final String key = asString(f['key']);
    return (f['options'] is List && (f['options'] as List).isNotEmpty) ? (_specPick[key] ?? '') : (_specText[key]?.text.trim() ?? '');
  }

  /// _specs is every filled detail, ready to send.
  Map<String, String> get _specs => <String, String>{
        for (final Map<String, dynamic> f in _specFields)
          if (_specValue(f).isNotEmpty) asString(f['key']): _specValue(f),
      };

  /// _lookup finds the barcode in the shared catalog.
  Future<void> _lookup() async {
    final String g = _gtin.text.trim();
    if (g.isEmpty) {
      return;
    }
    setState(() => _busy = true);
    try {
      final Map<String, dynamic> out = await ref.read(apiProvider).get('/v1/partner/catalog/lookup', query: <String, Object?>{'gtin': g});
      setState(() {
        _looked = true;
        _found = out['found'] == true ? asMap(out['product']) : null;
      });
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
    } finally {
      if (mounted) {
        setState(() => _busy = false);
      }
    }
  }

  /// _problem says what is missing, or null when it can be saved.
  String? get _problem {
    final int? price = rupeesToPaise(_price.text), mrp = rupeesToPaise(_mrp.text);
    if (_found == null) {
      if (_category == null) {
        return tr('Choose a category');
      }
      if (_name.text.trim().length < 2) {
        return tr('Enter the product name');
      }
      if (_unit.text.trim().isEmpty) {
        return tr('Enter the pack size');
      }
      if (_photos.isEmpty) {
        return tr('Add at least one photo');
      }
      for (final Map<String, dynamic> f in _specFields) {
        if (f['required'] == true && _specValue(f).isEmpty) {
          return tr('Fill in: {what}', <String, Object?>{'what': tr(asString(f['label']))});
        }
      }
    }
    if (price == null || price <= 0) {
      return tr('Enter the selling price');
    }
    if (mrp == null || mrp < price) {
      return tr('MRP must be at least the price');
    }
    return null;
  }

  /// _save proposes the product when new, then puts it on the shelf with its price and stock.
  Future<void> _save() async {
    setState(() => _busy = true);
    final HlApi api = ref.read(apiProvider);
    try {
      String productId = asString(_found?['id']);
      if (productId.isEmpty) {
        final Map<String, dynamic> out = await api.post('/v1/partner/products', body: <String, dynamic>{
          'category_id': _category,
          'name': _name.text.trim(),
          if (_brand.text.trim().isNotEmpty) 'brand': _brand.text.trim(),
          'unit_label': _unit.text.trim(),
          if (_gtin.text.trim().isNotEmpty) 'gtin': _gtin.text.trim(),
          'country_of_origin': _origin.text.trim(),
          'image_ids': _photos,
          if (_specs.isNotEmpty) 'specs': _specs,
        });
        productId = asString(asMap(out['product'])['id']);
      }
      await api.post('/v1/partner/offers', body: <String, dynamic>{
        'product_id': productId,
        'price_paise': rupeesToPaise(_price.text),
        'mrp_paise': rupeesToPaise(_mrp.text),
        'initial_stock': int.tryParse(_stock.text.trim()) ?? 0,
      });
      ref.invalidate(stockListProvider);
      if (mounted) {
        showHlToast(context, _found == null ? tr('Sent. It shows to customers once HyperLocall checks it.') : tr('Added to your shelf.'));
        goBack(context, 'product_new');
      }
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
    } finally {
      if (mounted) {
        setState(() => _busy = false);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final List<Map<String, dynamic>> cats = <Map<String, dynamic>>[
      for (final Map<String, dynamic> s in ref.watch(myServicesProvider).value ?? <Map<String, dynamic>>[])
        if (asString(s['sold_as']) != 'booking') ...asMapList(s['categories']),
    ];
    final String? problem = _problem;
    return HlPage(
      title: tr('Add product'),
      onBack: () => goBack(context, 'product_new'),
      bottom: PrimaryPill(
        key: const ValueKey<String>('product-save'),
        label: _found == null ? tr('Send for checking') : tr('Add to my shelf'),
        phase: _busy ? ButtonPhase.loading : ButtonPhase.idle,
        disabledReason: problem,
        onPressed: problem != null || _busy ? null : _save,
      ),
      body: ListView(padding: EdgeInsets.fromLTRB(t.space.lg, 0, t.space.lg, t.space.xxl), children: <Widget>[
        Text(tr('Barcode'), style: t.type.heading),
        Row(crossAxisAlignment: CrossAxisAlignment.end, children: <Widget>[
          Expanded(child: TextBox(key: const ValueKey<String>('gtin'), controller: _gtin, label: tr('Barcode number (optional)'), example: '8901262010016', note: tr('The number under the bars on the pack. Tap Find and we fill in the rest.'), keyboard: TextInputType.number, max: 14)),
          SizedBox(width: t.space.sm),
          SecondaryButton(key: const ValueKey<String>('gtin-find'), label: tr('Find'), compact: true, onPressed: _busy ? null : _lookup),
        ]),
        if (_found != null)
          Padding(
            padding: EdgeInsets.only(top: t.space.sm),
            child: HlCard(
              key: const ValueKey<String>('gtin-found'),
              child: Text(tr('Found: {name}', {'name': '${asString(_found!['brand'])} ${asString(_found!['name'])} · ${asString(_found!['unit_label'])}'.trim()}), style: t.type.label),
            ),
          )
        else if (_looked)
          Text(tr('Not in the catalog yet. Describe it below; HyperLocall checks it before it shows.'), style: t.type.caption),
        if (_found == null) ...<Widget>[
          SizedBox(height: t.space.lg),
          Text(tr('Product'), style: t.type.heading),
          SizedBox(height: t.space.sm),
          Wrap(spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
            for (final Map<String, dynamic> c in cats)
              HlChip(
                key: ValueKey<String>('cat-${asInt(c['id'])}'),
                label: Localised.fromJson(<String, String>{'en': asString(c['name_en']), 'hi': asString(c['name_hi']), 'mr': asString(c['name_mr'])}).of(langCode),
                selected: _category == asInt(c['id']),
                onTap: () => _chooseCategory(asInt(c['id'])),
              ),
          ]),
          HlFieldNote(note: tr('Pick the shelf this product belongs on. It decides which details we ask for below.')),
          TextBox(key: const ValueKey<String>('product-name'), controller: _name, label: tr('Name'), max: 120, example: tr('Toned milk'), onChanged: (_) => setState(() {})),
          TextBox(controller: _brand, label: tr('Brand (optional)'), max: 60, example: 'Amul'),
          TextBox(key: const ValueKey<String>('product-unit'), controller: _unit, label: tr('Pack size'), max: 40, example: tr('1 kg, 500 ml, 6 pieces'), onChanged: (_) => setState(() {})),
          TextBox(controller: _origin, label: tr('Country of origin'), max: 40, example: tr('India')),
          if (_specsLoading)
            Padding(padding: EdgeInsets.only(top: t.space.md), child: const SkeletonBox(height: 120))
          else if (_specFields.isNotEmpty) ...<Widget>[
            SizedBox(height: t.space.lg),
            Text(tr('Product details'), style: t.type.heading),
            HlFieldNote(note: tr('Customers see these on the product page. Boxes marked * must be filled.')),
            for (final Map<String, dynamic> f in _specFields) _specBox(f),
          ],
          SizedBox(height: t.space.md),
          Text(tr('Photos ({n} of 8)', {'n': _photos.length}), style: t.type.label),
          Text(tr('Take your own photos. Never copy photos from other sites.'), style: t.type.caption),
          SizedBox(height: t.space.sm),
          Wrap(spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
            for (final String id in _photos)
              Stack(children: <Widget>[
                ApiPhoto(path: '/v1/media/${Uri.encodeComponent(id)}/file', label: tr('Product photo'), size: 72),
                Positioned(
                  right: 0,
                  top: 0,
                  child: HlIconButton(icon: FluentIcons.dismiss_24_regular, label: tr('Remove photo'), filled: false, onPressed: () => setState(() => _photos.remove(id))),
                ),
              ]),
            if (_photos.length < 8)
              SecondaryButton(
                key: const ValueKey<String>('product-photo'),
                label: tr('Take photo'),
                icon: FluentIcons.camera_24_regular,
                compact: true,
                onPressed: _busy
                    ? null
                    : () async {
                        final String? id = await takePhoto(context, ref, purpose: 'product');
                        if (id != null) {
                          setState(() => _photos.add(id));
                        }
                      },
              ),
          ]),
        ],
        SizedBox(height: t.space.lg),
        Text(tr('Your price'), style: t.type.heading),
        TextBox(
          key: const ValueKey<String>('new-price'),
          controller: _price,
          label: tr('Selling price (₹)'),
          keyboard: const TextInputType.numberWithOptions(decimal: true),
          max: 10,
          note: tr('Customer pays you this for one piece.'),
          example: '54',
          onChanged: (_) => setState(() {}),
        ),
        TextBox(
          key: const ValueKey<String>('new-mrp'),
          controller: _mrp,
          label: tr('MRP (₹)'),
          keyboard: const TextInputType.numberWithOptions(decimal: true),
          max: 10,
          note: tr('The price printed on the pack. Must be the same as or more than your price.'),
          example: '56',
          onChanged: (_) => setState(() {}),
        ),
        TextBox(controller: _stock, label: tr('How many you have now'), keyboard: TextInputType.number, max: 6, example: '24'),
      ]),
    );
  }

  /// _specBox is one detail: chips or a list to choose from when the detail has fixed answers,
  /// otherwise a box to type in, always with a sample answer under it.
  Widget _specBox(Map<String, dynamic> f) {
    final String key = asString(f['key']);
    final String label = tr(asString(f['label'])) + (f['required'] == true ? ' *' : '');
    final String help = asString(f['help']), example = asString(f['example']);
    final List<String> options = f['options'] is List ? (f['options'] as List).map(asString).toList() : <String>[];
    if (options.isNotEmpty) {
      return ChoiceBox(
        key: ValueKey<String>('spec-$key'),
        label: label,
        options: options,
        value: _specPick[key] ?? '',
        note: help.isEmpty ? null : tr(help),
        onChanged: (String v) => setState(() => _specPick[key] = v),
      );
    }
    return TextBox(
      key: ValueKey<String>('spec-$key'),
      controller: _specText[key]!,
      label: label,
      max: f['long'] == true ? 300 : 80,
      lines: f['long'] == true ? 3 : 1,
      keyboard: f['number'] == true ? TextInputType.number : null,
      note: help.isEmpty ? null : tr(help),
      example: example.isEmpty ? null : example,
      onChanged: (_) => setState(() {}),
    );
  }
}

/// promotionWords names a promotion's state.
String promotionWords(String s) => switch (s) {
      'pending' => tr('HyperLocall is checking'),
      'approved' => tr('Running'),
      'rejected' => tr('Not approved'),
      'stopped' => tr('Stopped'),
      'ended' => tr('Ended'),
      _ => s.replaceAll('_', ' '),
    };

/// PromotionsScreen lists the shop's promotions and starts new ones.
class PromotionsScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const PromotionsScreen({super.key});

  @override
  ConsumerState<PromotionsScreen> createState() => _PromotionsScreenState();
}

/// _PromotionsScreenState reloads after a change.
class _PromotionsScreenState extends ConsumerState<PromotionsScreen> {
  /// _load is the list request.
  late Future<List<Map<String, dynamic>>> _load = _fetch();

  /// _fetch reads the promotions.
  Future<List<Map<String, dynamic>>> _fetch() => ref.read(apiProvider).getList('/v1/partner/offers/promotions', 'offers');

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return HlPage(
      title: tr('Promotions'),
      onBack: () => goBack(context, 'promotions'),
      bottom: PrimaryPill(
        key: const ValueKey<String>('promo-new'),
        label: tr('New promotion'),
        onPressed: () async {
          final bool? made = await showHlSheet<bool>(context, builder: (BuildContext c) => const _PromotionSheet());
          if (made == true) {
            setState(() { _load = _fetch(); });
          }
        },
      ),
      body: HlLoaded<List<Map<String, dynamic>>>(
        future: _load,
        onRetry: () => setState(() { _load = _fetch(); }),
        builder: (BuildContext c, List<Map<String, dynamic>> list) {
          if (list.isEmpty) {
            return StateMessage(lottieKey: 'all.empty_search', title: tr('No promotions yet.'), body: tr('A real discount for a set time. No fake countdowns.'));
          }
          return ListView(padding: EdgeInsets.fromLTRB(t.space.lg, 0, t.space.lg, t.space.xxl), children: <Widget>[
            for (final Map<String, dynamic> p in list)
              Padding(
                padding: EdgeInsets.only(bottom: t.space.sm),
                child: HlCard(
                  child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
                    Text(asString(p['title']), style: t.type.label),
                    Align(
                      alignment: Alignment.centerLeft,
                      child: StatusPill(text: promotionWords(asString(p['status'])), colour: asString(p['status']) == 'approved' ? t.colors.success : t.colors.link),
                    ),
                    Text(
                      asString(p['kind']) == 'percent'
                          ? tr('{pct}% off · {from} to {to}', {'pct': asInt(p['value_bp']) ~/ 100, 'from': whenText(p['starts_at']), 'to': whenText(p['ends_at'])})
                          : tr('{amount} off · {from} to {to}', {'amount': formatRupees(asInt(p['value_paise'])), 'from': whenText(p['starts_at']), 'to': whenText(p['ends_at'])}),
                      style: t.type.caption,
                    ),
                    if (asString(p['status_note']).isNotEmpty) Text(asString(p['status_note']), style: t.type.caption),
                    if (<String>{'pending', 'approved'}.contains(asString(p['status'])))
                      Align(
                        alignment: Alignment.centerRight,
                        child: SecondaryButton(
                          label: tr('Stop'),
                          compact: true,
                          onPressed: () async {
                            try {
                              await ref.read(apiProvider).post('/v1/partner/offers/promotions/${Uri.encodeComponent(asString(p['id']))}/stop');
                              setState(() { _load = _fetch(); });
                            } on ApiError catch (e) {
                              if (context.mounted) {
                                showHlToast(context, e.message, error: true);
                              }
                            }
                          },
                        ),
                      ),
                  ]),
                ),
              ),
          ]);
        },
      ),
    );
  }
}

/// _PromotionSheet makes a promotion: title, percent or flat, products, and how many days.
class _PromotionSheet extends ConsumerStatefulWidget {
  /// Creates the sheet.
  const _PromotionSheet();

  @override
  ConsumerState<_PromotionSheet> createState() => _PromotionSheetState();
}

/// _PromotionSheetState holds the form.
class _PromotionSheetState extends ConsumerState<_PromotionSheet> {
  /// _title, _value and _days are the typed fields.
  final TextEditingController _title = TextEditingController(), _value = TextEditingController(), _days = TextEditingController(text: '7');

  /// _kind is percent or flat (none until chosen).
  String? _kind;

  /// _products are the chosen product ids.
  final Set<String> _products = <String>{};

  /// _busy is true while sending.
  bool _busy = false;

  @override
  void dispose() {
    _title.dispose();
    _value.dispose();
    _days.dispose();
    super.dispose();
  }

  /// _send creates the promotion.
  Future<void> _send() async {
    final DateTime start = DateTime.now();
    final int days = (int.tryParse(_days.text.trim()) ?? 7).clamp(1, 60);
    setState(() => _busy = true);
    try {
      final Map<String, dynamic> out = await ref.read(apiProvider).post('/v1/partner/offers/promotions', body: <String, dynamic>{
        'title': _title.text.trim(),
        'kind': _kind,
        if (_kind == 'percent') 'value_bp': (int.tryParse(_value.text.trim()) ?? 0) * 100,
        if (_kind == 'flat') 'value_paise': rupeesToPaise(_value.text) ?? 0,
        'product_ids': _products.toList(),
        'starts_at': start.toUtc().toIso8601String(),
        'ends_at': start.add(Duration(days: days)).toUtc().toIso8601String(),
      });
      if (mounted) {
        showHlToast(context, asString(out['note'], tr('Sent for checking.')));
        Navigator.of(context).pop(true);
      }
    } on ApiError catch (e) {
      if (mounted) {
        setState(() => _busy = false);
        showHlToast(context, e.message, error: true);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final bool valueOk = _kind == 'percent' ? (int.tryParse(_value.text.trim()) ?? 0) > 0 : (rupeesToPaise(_value.text) ?? 0) > 0;
    final String? problem = _title.text.trim().length < 3
        ? tr('Give it a short title')
        : _kind == null
            ? tr('Choose percent or flat')
            : !valueOk
                ? tr('Enter the discount')
                : _products.isEmpty
                    ? tr('Choose products')
                    : null;
    return Padding(
      padding: EdgeInsets.fromLTRB(t.space.xl, t.space.lg, t.space.xl, t.space.xl + MediaQuery.viewInsetsOf(context).bottom),
      child: SingleChildScrollView(
        child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          Text(tr('New promotion'), style: t.type.title),
          TextBox(controller: _title, label: tr('Title, like Diwali savings'), example: tr('Diwali savings'), max: 60, onChanged: (_) => setState(() {})),
          SizedBox(height: t.space.sm),
          Wrap(spacing: t.space.sm, children: <Widget>[
            HlChip(label: tr('Percent off'), selected: _kind == 'percent', onTap: () => setState(() => _kind = 'percent')),
            HlChip(label: tr('Rupees off'), selected: _kind == 'flat', onTap: () => setState(() => _kind = 'flat')),
          ]),
          TextBox(
            controller: _value,
            label: _kind == 'flat' ? tr('Rupees off') : tr('Percent off'),
            keyboard: const TextInputType.numberWithOptions(decimal: true),
            max: 8,
            example: _kind == 'flat' ? '20' : '10',
            note: tr('The customer saves this. You give the discount, not HyperLocall.'),
            onChanged: (_) => setState(() {}),
          ),
          TextBox(controller: _days, label: tr('For how many days'), keyboard: TextInputType.number, max: 2, example: '7'),
          SizedBox(height: t.space.md),
          Text(tr('Products'), style: t.type.label),
          ConstrainedBox(
            constraints: const BoxConstraints(maxHeight: 220),
            child: HlLoaded<List<Map<String, dynamic>>>(
              future: ref.watch(stockListProvider.future),
              onRetry: () => ref.invalidate(stockListProvider),
              builder: (BuildContext c, List<Map<String, dynamic>> rows) => ListView(shrinkWrap: true, children: <Widget>[
                for (final Map<String, dynamic> r in rows)
                  CheckboxListTile(
                    contentPadding: EdgeInsets.zero,
                    value: _products.contains(asString(r['product_id'])),
                    onChanged: (bool? on) => setState(() => on == true ? _products.add(asString(r['product_id'])) : _products.remove(asString(r['product_id']))),
                    title: Text(asString(r['name']), style: t.type.label),
                    subtitle: Text(formatRupees(asInt(r['price_paise'])), style: t.type.caption),
                  ),
              ]),
            ),
          ),
          SizedBox(height: t.space.md),
          PrimaryPill(label: tr('Send for checking'), phase: _busy ? ButtonPhase.loading : ButtonPhase.idle, disabledReason: problem, onPressed: problem != null || _busy ? null : _send),
        ]),
      ),
    );
  }
}
