// Store page: the shop designs the page customers see when they open it, without any app update.
// The page is a Studio MERCHANT_STORE document (slug "home", scope = the store). The shop adds
// sections (a photo banner, a message, a row or grid of its products, its brands), orders them,
// previews the page exactly as customers will see it, and sends it for review; HyperLocall approves
// and publishes it. Only the owner, or a manager with the design switch on, may open this page.

import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:hl_kit/hl_kit.dart';

import '../router.dart';
import '../state.dart';
import '../ui.dart';

/// storePageSlug is the store page's slug.
const String storePageSlug = 'home';

/// productRules are the automatic product picks a section may use.
const List<String> productRules = <String>['bestsellers', 'newest', 'on_promotion', 'top_discount', 'low_price', 'back_in_stock'];

/// ruleWords names an automatic pick.
String ruleWords(String rule) => switch (rule) {
      'bestsellers' => tr('Best sellers'),
      'newest' => tr('New arrivals'),
      'on_promotion' => tr('On offer'),
      'top_discount' => tr('Biggest discounts'),
      'low_price' => tr('Lowest prices'),
      'back_in_stock' => tr('Back in stock'),
      'picked' => tr('Hand-picked'),
      _ => rule,
    };

/// blockWords names a section type.
String blockWords(String type) => switch (type) {
      'merchant_header_card' => tr('Shop card'),
      'hero_carousel' => tr('Photo banner'),
      'inline_contextual_banner' => tr('Message'),
      'horizontal_product_rail' => tr('Product row'),
      'product_grid_section' => tr('Product grid'),
      'brand_spotlight_rail' => tr('Brands'),
      'countdown_flash_strip' => tr('Flash deals'),
      'value_savings_grid' => tr('Best value'),
      _ => type,
    };

/// docStatusWords names a page's state.
String docStatusWords(String s) => switch (s) {
      'DRAFT' => tr('Draft'),
      'IN_REVIEW' => tr('Waiting for HyperLocall'),
      'APPROVED_SCHEDULED' => tr('Approved'),
      'LIVE' => tr('Live'),
      'ARCHIVED' => tr('Archived'),
      _ => s,
    };

/// StorePageScreen designs the store page.
class StorePageScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const StorePageScreen({super.key});

  @override
  ConsumerState<StorePageScreen> createState() => _StorePageScreenState();
}

/// _StorePageScreenState holds the working copy of the page.
class _StorePageScreenState extends ConsumerState<StorePageScreen> {
  /// _load reads the store's page (null when it has none yet).
  late Future<Map<String, dynamic>?> _load = _fetch();

  /// _doc is the page as last read or saved.
  Map<String, dynamic> _doc = <String, dynamic>{};

  /// _blocks is the working copy of the sections.
  List<Map<String, dynamic>> _blocks = <Map<String, dynamic>>[];

  /// _dirty is true when the working copy differs from the saved page.
  bool _dirty = false;

  /// _working is true while saving, previewing or sending.
  bool _working = false;

  /// _fetch finds the store page and reads it whole.
  Future<Map<String, dynamic>?> _fetch() async {
    final HlApi api = ref.read(apiProvider);
    final List<Map<String, dynamic>> docs = await api.getList('/v1/partner/studio/docs', 'docs', query: <String, Object?>{'kind': 'MERCHANT_STORE'});
    final Map<String, dynamic>? mine = docs.where((Map<String, dynamic> d) => asString(d['slug']) == storePageSlug).firstOrNull;
    if (mine == null) {
      return null;
    }
    final Map<String, dynamic> out = await api.get('/v1/partner/studio/docs/${Uri.encodeComponent(asString(mine['id']))}');
    _adopt(asMap(out['doc']));
    return _doc;
  }

  /// _adopt keeps a page read from the server as the working copy.
  void _adopt(Map<String, dynamic> doc) {
    _doc = doc;
    _blocks = asMapList(doc['blocks']).map((Map<String, dynamic> b) => Map<String, dynamic>.of(b)).toList();
    _dirty = false;
  }

  /// _body is the page body the server stores.
  Map<String, dynamic> _body() => <String, dynamic>{
        'name': asString(_doc['name'], tr('Store page')),
        'zone_ids': _doc['zone_ids'] is List ? _doc['zone_ids'] : <int>[],
        'theme_spec': asMap(_doc['theme_spec']),
        'blocks': _blocks,
      };

  /// _run runs one page action with the busy state and a toast on failure.
  Future<bool> _run(Future<void> Function(HlApi api) action) async {
    setState(() => _working = true);
    try {
      await action(ref.read(apiProvider));
      return true;
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
      return false;
    } finally {
      if (mounted) {
        setState(() => _working = false);
      }
    }
  }

  /// _start makes the store page with the usual sections.
  Future<void> _start() async {
    final String storeId = asString(ref.read(meProvider).value?['store_id']);
    final bool ok = await _run((HlApi api) async {
      final Map<String, dynamic> out = await api.post('/v1/partner/studio/docs', body: <String, dynamic>{
        'slug': storePageSlug,
        'doc_kind': 'MERCHANT_STORE',
        'tenant_scope': storeId,
        'name': tr('Store page'),
        'zone_ids': <int>[],
        'theme_spec': <String, dynamic>{},
        'blocks': <Map<String, dynamic>>[
          <String, dynamic>{'id': 'header', 'type': 'merchant_header_card', 'props': <String, dynamic>{}},
          _rail('bestsellers', tr('Our best sellers')),
          _grid('newest', tr('Everything in store')),
        ],
      });
      _adopt(asMap(out['doc']));
    });
    if (ok && mounted) {
      setState(() { _load = Future<Map<String, dynamic>?>.value(_doc); });
    }
  }

  /// _save stores the working copy as the draft.
  Future<bool> _save() async {
    final bool ok = await _run((HlApi api) async {
      final Map<String, dynamic> out = await api.put('/v1/partner/studio/docs/${Uri.encodeComponent(asString(_doc['id']))}', body: _body());
      _adopt(asMap(out['doc']));
    });
    if (ok && mounted) {
      showHlToast(context, tr('Saved.'));
    }
    return ok;
  }

  /// _send saves (when changed) and sends the page for review.
  Future<void> _send() async {
    if (_dirty && !await _save()) {
      return;
    }
    final bool ok = await _run((HlApi api) async {
      final Map<String, dynamic> out = await api.post('/v1/partner/studio/docs/${Uri.encodeComponent(asString(_doc['id']))}/submit');
      _adopt(asMap(out['doc']));
    });
    if (ok && mounted) {
      showHlToast(context, tr('Sent. HyperLocall checks your page and puts it live.'));
    }
  }

  /// _preview renders the working copy as customers will see it.
  Future<void> _preview() async {
    final Map<String, dynamic> store = ref.read(storeProvider).value ?? <String, dynamic>{};
    Map<String, dynamic> screen = <String, dynamic>{};
    final bool ok = await _run((HlApi api) async {
      final Map<String, dynamic> out = await api.post('/v1/partner/studio/preview', body: <String, dynamic>{
        'doc_kind': 'MERCHANT_STORE',
        'slug': storePageSlug,
        'tenant_scope': asString(_doc['tenant_scope']),
        'body': _body(),
        'lat': store['lat'] ?? 0,
        'lng': store['lng'] ?? 0,
        'lang': langCode,
      });
      screen = asMap(out['screen']);
    });
    if (ok && mounted) {
      await Navigator.of(context).push(MaterialPageRoute<void>(builder: (BuildContext c) => StorePreview(screen: screen, store: store)));
    }
  }

  /// _change replaces the working copy's sections.
  void _change(List<Map<String, dynamic>> blocks) => setState(() {
        _blocks = blocks;
        _dirty = true;
      });

  /// _add asks which section to add and adds it at the end.
  Future<void> _add() async {
    final Map<String, dynamic>? b = await showHlSheet<Map<String, dynamic>>(context, builder: (BuildContext c) => _AddSection(storeId: asString(_doc['tenant_scope'])));
    if (b != null) {
      _change(<Map<String, dynamic>>[..._blocks, b]);
    }
  }

  /// _edit lets the shop change a section's title or pick.
  Future<void> _edit(int i) async {
    final bool shopCard = asString(_blocks[i]['type']) == 'merchant_header_card';
    final Map<String, dynamic>? b = await showHlSheet<Map<String, dynamic>>(
      context,
      builder: (BuildContext c) => shopCard ? _EditShopCard(block: _blocks[i]) : _EditSection(block: _blocks[i], api: ref.read(apiProvider)),
    );
    if (b != null) {
      _change(<Map<String, dynamic>>[..._blocks]..[i] = b);
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return HlPage(
      title: tr('Store page'),
      subtitle: tr('What customers see when they open your shop'),
      mascot: MascotPose.storeOpen,
      onBack: () => goBack(context, 'store_page'),
      bottom: _doc.isEmpty
          ? null
          : Row(children: <Widget>[
              Expanded(child: SecondaryButton(key: const ValueKey<String>('page-preview'), label: tr('Preview'), icon: FluentIcons.eye_24_regular, onPressed: _working ? null : _preview)),
              SizedBox(width: t.space.sm),
              Expanded(
                child: PrimaryPill(
                  key: const ValueKey<String>('page-send'),
                  label: _dirty ? tr('Save and send') : tr('Send for review'),
                  phase: _working ? ButtonPhase.loading : ButtonPhase.idle,
                  onPressed: _working || (asString(_doc['status']) == 'IN_REVIEW' && !_dirty) ? null : _send,
                ),
              ),
            ]),
      body: HlLoaded<Map<String, dynamic>?>(
        future: _load,
        onRetry: () => setState(() { _load = _fetch(); }),
        builder: (BuildContext c, Map<String, dynamic>? doc) {
          if (_doc.isEmpty) {
            return ListView(padding: EdgeInsets.all(t.space.lg), children: <Widget>[
              const Center(child: MascotView(pose: MascotPose.storeOpen, size: 160, motion: MascotMotion.popIn)),
              SizedBox(height: t.space.md),
              Text(tr('Make your shop page'), style: t.type.heading, textAlign: TextAlign.center),
              SizedBox(height: t.space.xs),
              Text(tr('Add a photo banner, your best sellers and offers. Change it any time, no app update needed.'), style: t.type.body, textAlign: TextAlign.center),
              SizedBox(height: t.space.lg),
              PrimaryPill(key: const ValueKey<String>('page-start'), label: tr('Start my page'), phase: _working ? ButtonPhase.loading : ButtonPhase.idle, onPressed: _working ? null : _start),
            ]);
          }
          return ListView(padding: EdgeInsets.fromLTRB(t.space.lg, t.space.md, t.space.lg, t.space.xxl), children: <Widget>[
            Row(children: <Widget>[
              StatusPill(text: docStatusWords(asString(_doc['status'])), colour: asString(_doc['status']) == 'LIVE' ? t.colors.success : t.colors.link),
              const Spacer(),
              if (_dirty) Text(tr('Not saved'), style: t.type.caption.copyWith(color: t.colors.warning)),
              if (_dirty) TextButton(onPressed: _working ? null : _save, child: Text(tr('Save'))),
            ]),
            if (asString(_doc['note']).isNotEmpty)
              Padding(padding: EdgeInsets.only(top: t.space.xs), child: Text(asString(_doc['note']), style: t.type.caption.copyWith(color: t.colors.warning))),
            SizedBox(height: t.space.sm),
            for (int i = 0; i < _blocks.length; i++)
              Padding(
                padding: EdgeInsets.only(bottom: t.space.sm),
                child: _SectionCard(
                  block: _blocks[i],
                  onEdit: () => _edit(i),
                  onUp: i <= 1 ? null : () => _change(<Map<String, dynamic>>[..._blocks]..insert(i - 1, _blocks[i])..removeAt(i + 1)),
                  onDown: i == 0 || i == _blocks.length - 1 ? null : () => _change(<Map<String, dynamic>>[..._blocks]..insert(i + 2, _blocks[i])..removeAt(i)),
                  onDelete: asString(_blocks[i]['type']) == 'merchant_header_card' ? null : () => _change(<Map<String, dynamic>>[..._blocks]..removeAt(i)),
                ),
              ),
            SizedBox(height: t.space.sm),
            SecondaryButton(key: const ValueKey<String>('page-add'), label: tr('Add a section'), icon: FluentIcons.add_24_regular, onPressed: _blocks.length >= 60 ? null : _add),
          ]);
        },
      ),
    );
  }
}

/// _newId is a short unique section id.
String _newId(String prefix) => '$prefix-${DateTime.now().microsecondsSinceEpoch.toRadixString(36)}';

/// _rail is a product row section with an automatic pick.
Map<String, dynamic> _rail(String rule, String title) => <String, dynamic>{
      'id': _newId('rail'),
      'type': 'horizontal_product_rail',
      'card_variant': 'zepto_compact',
      'props': <String, dynamic>{'title': title},
      'data_ref': <String, dynamic>{'kind': 'dynamic', 'rule': rule, 'limit': 12},
    };

/// _grid is a 3-column product grid section with an automatic pick.
Map<String, dynamic> _grid(String rule, String title) => <String, dynamic>{
      'id': _newId('grid'),
      'type': 'product_grid_section',
      'card_variant': 'zepto_compact',
      'props': <String, dynamic>{'title': title, 'columns': 3},
      'data_ref': <String, dynamic>{'kind': 'dynamic', 'rule': rule, 'limit': 30},
    };

/// _blockTitle is a section's title in the shop's words.
String _blockTitle(Map<String, dynamic> b) {
  final Object? title = asMap(b['props'])['title'];
  if (title is String) {
    return title;
  }
  return asString(asMap(title)['en']);
}

/// _SectionCard is one section in the list with its move, edit and delete buttons.
class _SectionCard extends StatelessWidget {
  /// Creates the card.
  const _SectionCard({required this.block, this.onEdit, this.onUp, this.onDown, this.onDelete});

  /// block is the section.
  final Map<String, dynamic> block;

  /// The section actions (null hides the button).
  final VoidCallback? onEdit, onUp, onDown, onDelete;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final String type = asString(block['type']);
    final Map<String, dynamic> ref = asMap(block['data_ref']);
    final String rule = asString(ref['kind']) == 'product' ? 'picked' : asString(ref['rule']);
    final IconData icon = switch (type) {
      'merchant_header_card' => FluentIcons.building_shop_24_regular,
      'hero_carousel' => FluentIcons.image_24_regular,
      'inline_contextual_banner' => FluentIcons.megaphone_24_regular,
      'product_grid_section' => FluentIcons.grid_24_regular,
      'brand_spotlight_rail' => FluentIcons.ribbon_24_regular,
      _ => FluentIcons.apps_list_24_regular,
    };
    return HlCard(
      onTap: onEdit,
      child: Row(children: <Widget>[
        IconBadge(icon: icon, colour: HlBrand.headerEnd, size: 44),
        SizedBox(width: t.space.md),
        Expanded(
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
            Text(_blockTitle(block).isEmpty ? blockWords(type) : _blockTitle(block), maxLines: 1, overflow: TextOverflow.ellipsis, style: t.type.label),
            Text(
              type == 'merchant_header_card'
                  ? '${blockWords(type)} · ${_sizeWords(asString(asMap(block['props'])['size'], 'regular'))}${asMap(block['props'])['cover_media_id'] != null ? ' · ${tr('Cover photo')}' : ''}'
                  : (rule.isEmpty ? blockWords(type) : '${blockWords(type)} · ${ruleWords(rule)}'),
              style: t.type.caption,
            ),
          ]),
        ),
        if (onUp != null) IconButton(tooltip: tr('Move up'), onPressed: onUp, icon: const Icon(FluentIcons.arrow_up_24_regular)),
        if (onDown != null) IconButton(tooltip: tr('Move down'), onPressed: onDown, icon: const Icon(FluentIcons.arrow_down_24_regular)),
        if (onDelete != null) IconButton(tooltip: tr('Remove'), onPressed: onDelete, icon: Icon(FluentIcons.delete_24_regular, color: t.colors.danger)),
      ]),
    );
  }
}

/// _AddSection picks the kind of section to add and makes it.
class _AddSection extends ConsumerStatefulWidget {
  /// Creates the sheet.
  const _AddSection({required this.storeId});

  /// storeId is the store (a photo banner opens the store on tap).
  final String storeId;

  @override
  ConsumerState<_AddSection> createState() => _AddSectionState();
}

/// _AddSectionState runs the photo upload for a banner.
class _AddSectionState extends ConsumerState<_AddSection> {
  /// _working is true while the photo uploads.
  bool _working = false;

  /// _photoBanner takes a photo and makes a full-width banner with it.
  Future<void> _photoBanner() async {
    setState(() => _working = true);
    final String? id = await takePhoto(context, ref, purpose: 'hero');
    if (!mounted) {
      return;
    }
    setState(() => _working = false);
    if (id == null) {
      return;
    }
    Navigator.of(context).pop(<String, dynamic>{
      'id': _newId('hero'),
      'type': 'hero_carousel',
      'props': <String, dynamic>{
        'layout': 'slider',
        'slides': <Map<String, dynamic>>[
          <String, dynamic>{'media_id': id, 'action': <String, dynamic>{'type': 'none'}},
        ],
      },
    });
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final HlColors c = t.colors;
    // option is one choice: an icon badge, the name and what it shows, and a chevron.
    Widget option(IconData icon, String title, String body, VoidCallback onTap) => Padding(
          padding: EdgeInsets.only(bottom: t.space.sm),
          child: Semantics(
            button: true,
            label: title,
            child: Pressable(
              onTap: _working ? null : onTap,
              child: Container(
                padding: const EdgeInsets.fromLTRB(12, 12, 8, 12),
                decoration: BoxDecoration(
                  color: c.surface,
                  borderRadius: BorderRadius.circular(18),
                  border: Border.all(color: c.isNight ? c.hairline : HlBrand.lavenderLine),
                ),
                child: Row(children: <Widget>[
                  IconBadge(icon: icon, colour: HlBrand.headerEnd, size: 46),
                  const SizedBox(width: 12),
                  Expanded(
                    child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                      Text(title, style: TextStyle(color: c.ink, fontWeight: FontWeight.w800, fontSize: 15)),
                      const SizedBox(height: 2),
                      Text(body, style: TextStyle(color: c.muted, fontSize: 12.5)),
                    ]),
                  ),
                  Icon(FluentIcons.chevron_right_24_regular, color: c.muted),
                ]),
              ),
            ),
          ),
        );
    return SingleChildScrollView(
      padding: EdgeInsets.fromLTRB(t.space.lg, t.space.sm, t.space.lg, t.space.lg),
      child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
        Row(children: <Widget>[
          Expanded(
            child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
              Text(tr('Add a section'), style: TextStyle(color: c.ink, fontWeight: FontWeight.w900, fontSize: 20)),
              Text(tr('Pick what customers see next on your page.'), style: TextStyle(color: c.muted, fontSize: 13)),
            ]),
          ),
          const MascotView(pose: MascotPose.storeOpen, size: 56, motion: MascotMotion.still),
        ]),
        SizedBox(height: t.space.md),
        if (_working) const Center(child: MascotLoading()),
        option(FluentIcons.image_24_regular, tr('Photo banner'), tr('A full-width photo of your shop or today\'s offer.'), _photoBanner),
        option(FluentIcons.megaphone_24_regular, tr('Message'), tr('A short line: free delivery, new stock, festival wishes.'), () {
          Navigator.of(context).pop(<String, dynamic>{
            'id': _newId('note'),
            'type': 'inline_contextual_banner',
            'props': <String, dynamic>{'title': tr('Fresh stock every morning'), 'mascot': MascotPose.storeOpen},
            'action': <String, dynamic>{'type': 'none'},
          });
        }),
        option(FluentIcons.apps_list_24_regular, tr('Product row'), tr('A sideways row: best sellers, offers or new arrivals.'), () => Navigator.of(context).pop(_rail('on_promotion', tr('On offer today')))),
        option(FluentIcons.grid_24_regular, tr('Product grid'), tr('Three products a row.'), () => Navigator.of(context).pop(_grid('newest', tr('New arrivals')))),
        option(FluentIcons.ribbon_24_regular, tr('Brands'), tr('The brands you sell.'), () {
          Navigator.of(context).pop(<String, dynamic>{
            'id': _newId('brands'),
            'type': 'brand_spotlight_rail',
            'props': <String, dynamic>{'title': tr('Shop by brand')},
            'data_ref': <String, dynamic>{'kind': 'brands', 'limit': 12},
          });
        }),
      ]),
    );
  }
}

/// _EditSection changes a section's title and, for product sections, its automatic pick or the
/// shop's own hand-picked products.
class _EditSection extends StatefulWidget {
  /// Creates the sheet.
  const _EditSection({required this.block, required this.api});

  /// block is the section to change.
  final Map<String, dynamic> block;

  /// api finds the shop's products.
  final HlApi api;

  @override
  State<_EditSection> createState() => _EditSectionState();
}

/// _EditSectionState holds the edits.
class _EditSectionState extends State<_EditSection> {
  /// _title is the typed title.
  late final TextEditingController _title = TextEditingController(text: _blockTitle(widget.block));

  /// _rule is the chosen pick ('picked' for hand-picked products).
  late String _rule = asString(asMap(widget.block['data_ref'])['kind']) == 'product' ? 'picked' : asString(asMap(widget.block['data_ref'])['rule']);

  /// _picked are the hand-picked product ids, in order.
  late final List<String> _picked = <String>[for (final Object? e in (asMap(widget.block['data_ref'])['ids'] as List<dynamic>? ?? const <dynamic>[])) e.toString()];

  /// _names are the picked products' names, filled as they are found.
  final Map<String, String> _names = <String, String>{};

  /// _choose opens the product search and adds or removes picks.
  Future<void> _choose() async {
    await showHlSheet<void>(
      context,
      builder: (BuildContext c) => _ProductPicker(api: widget.api, picked: _picked, names: _names, onChanged: () => setState(() {})),
    );
    if (mounted) {
      setState(() {});
    }
  }

  @override
  void dispose() {
    _title.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final String type = asString(widget.block['type']);
    final bool products = <String>{'horizontal_product_rail', 'product_grid_section'}.contains(type);
    final bool hasTitle = type != 'hero_carousel';
    return SingleChildScrollView(
      child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
        Text(blockWords(type), style: t.type.heading),
        SizedBox(height: t.space.md),
        if (hasTitle) TextBox(controller: _title, label: tr('Title'), max: 60, example: tr('Fresh this week')),
        if (products) ...<Widget>[
          SizedBox(height: t.space.sm),
          Text(tr('Which products'), style: t.type.label),
          SizedBox(height: t.space.xs),
          Wrap(spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
            for (final String r in productRules) HlChip(label: ruleWords(r), selected: _rule == r, onTap: () => setState(() => _rule = r)),
            HlChip(label: ruleWords('picked'), selected: _rule == 'picked', onTap: () => setState(() => _rule = 'picked')),
          ]),
          if (_rule == 'picked') ...<Widget>[
            SizedBox(height: t.space.sm),
            Text(
              _picked.isEmpty ? tr('Choose the products to show, in the order you want.') : tr('{n} products chosen', <String, Object>{'n': _picked.length}),
              style: t.type.caption,
            ),
            SizedBox(height: t.space.xs),
            SecondaryButton(key: const ValueKey<String>('page-pick'), label: tr('Choose products'), icon: FluentIcons.checkbox_checked_24_regular, onPressed: _choose),
          ],
        ],
        SizedBox(height: t.space.md),
        PrimaryPill(
          label: tr('Done'),
          onPressed: () {
            final Map<String, dynamic> b = Map<String, dynamic>.of(widget.block);
            final Map<String, dynamic> props = Map<String, dynamic>.of(asMap(b['props']));
            if (hasTitle) {
              props['title'] = _title.text.trim();
            }
            b['props'] = props;
            if (products && _rule == 'picked') {
              if (_picked.isEmpty) {
                showHlToast(context, tr('Choose at least one product.'));
                return;
              }
              b['data_ref'] = <String, dynamic>{'kind': 'product', 'ids': List<String>.of(_picked), 'limit': _picked.length.clamp(1, 40)};
            } else if (products) {
              final Map<String, dynamic> old = asMap(b['data_ref']);
              b['data_ref'] = <String, dynamic>{
                'kind': 'dynamic',
                'rule': _rule.isEmpty ? productRules.first : _rule,
                'limit': asString(old['kind']) == 'dynamic' ? asInt(old['limit'], 12) : (type == 'product_grid_section' ? 30 : 12),
              };
            }
            Navigator.of(context).pop(b);
          },
        ),
      ]),
    );
  }
}

/// _ProductPicker searches the shop's own products (live, approved, on sale here) and ticks the
/// ones to show. At most 40, the most a section shows.
class _ProductPicker extends StatefulWidget {
  /// Creates the picker.
  const _ProductPicker({required this.api, required this.picked, required this.names, required this.onChanged});

  /// api runs the search.
  final HlApi api;

  /// picked is changed in place.
  final List<String> picked;

  /// names remembers the names of products seen.
  final Map<String, String> names;

  /// onChanged tells the section sheet to redraw.
  final VoidCallback onChanged;

  @override
  State<_ProductPicker> createState() => _ProductPickerState();
}

/// _ProductPickerState holds the search.
class _ProductPickerState extends State<_ProductPicker> {
  final TextEditingController _q = TextEditingController();
  Timer? _wait;
  List<Map<String, dynamic>> _items = <Map<String, dynamic>>[];
  bool _loading = true;
  Object? _error;

  @override
  void initState() {
    super.initState();
    _search();
  }

  @override
  void dispose() {
    _wait?.cancel();
    _q.dispose();
    super.dispose();
  }

  Future<void> _search() async {
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final Map<String, dynamic> out = await widget.api.get('/v1/partner/studio/lookup', query: <String, Object?>{'kind': 'product', 'q': _q.text.trim(), 'limit': 50});
      if (!mounted) {
        return;
      }
      setState(() {
        _items = asMapList(out['items']);
        for (final Map<String, dynamic> it in _items) {
          widget.names[asString(it['id'])] = asString(it['label']);
        }
        _loading = false;
      });
    } on Object catch (e) {
      if (mounted) {
        setState(() {
          _error = e;
          _loading = false;
        });
      }
    }
  }

  void _toggle(String id) {
    setState(() {
      if (widget.picked.contains(id)) {
        widget.picked.remove(id);
      } else if (widget.picked.length < 40) {
        widget.picked.add(id);
      } else {
        showHlToast(context, tr('A section shows at most 40 products.'));
      }
    });
    widget.onChanged();
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return SizedBox(
      height: MediaQuery.sizeOf(context).height * 0.7,
      child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
        Text(tr('Choose products'), style: t.type.heading),
        SizedBox(height: t.space.sm),
        HlSearchBar(
          hint: tr('Search your products'),
          controller: _q,
          onChanged: (String _) {
            _wait?.cancel();
            _wait = Timer(const Duration(milliseconds: 350), _search);
          },
        ),
        SizedBox(height: t.space.sm),
        Text(tr('{n} chosen', <String, Object>{'n': widget.picked.length}), style: t.type.caption),
        Expanded(
          child: _loading
              ? const Center(child: CircularProgressIndicator())
              : _error != null
                  ? Center(child: Text(errorText(_error!), textAlign: TextAlign.center))
                  : _items.isEmpty
                      ? Center(child: Text(tr('No products match.'), style: t.type.caption))
                      : ListView.builder(
                          itemCount: _items.length,
                          itemBuilder: (BuildContext c, int i) {
                            final Map<String, dynamic> it = _items[i];
                            final String id = asString(it['id']);
                            final int at = widget.picked.indexOf(id);
                            return CheckboxListTile(
                              key: ValueKey<String>('pick-$id'),
                              value: at >= 0,
                              onChanged: (_) => _toggle(id),
                              title: Text(asString(it['label']), maxLines: 2, overflow: TextOverflow.ellipsis),
                              subtitle: Text(<String>[if (at >= 0) '#${at + 1}', asString(it['sub'])].where((String x) => x.isNotEmpty).join(' · ')),
                              controlAffinity: ListTileControlAffinity.leading,
                            );
                          },
                        ),
        ),
        PrimaryPill(label: tr('Done'), onPressed: () => Navigator.of(context).pop()),
      ]),
    );
  }
}

/// StorePreview draws a previewed store page the way the customer app does, with the kit's blocks.
class StorePreview extends ConsumerWidget {
  /// Creates the preview.
  const StorePreview({super.key, required this.screen, required this.store});

  /// screen is the server's rendered screen; store is the shop (for its place).
  final Map<String, dynamic> screen, store;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final HlServices s = ref.read(servicesProvider);
    final SduiScreen page = SduiScreen.fromJson(screen);
    return SduiHost(
      repo: SduiRepo(api: s.api, cache: s.cache, appVersion: s.config.appVersion),
      place: SduiPlace(asDouble(store['lat']), asDouble(store['lng'])),
      tenantScope: asString(asMap(screen['doc'])['tenant_scope']),
      theme: page.theme,
      hooks: SduiHooks(onAction: (_, _) {}, qtyOf: (_) => 0, setQty: (_, _, _) {}),
      child: HlPage(
        title: tr('Preview'),
        subtitle: asString(store['name']),
        onBack: () => Navigator.of(context).pop(),
        body: ListView(padding: const EdgeInsets.only(bottom: 32), children: <Widget>[
          for (final SduiBlock b in page.blocks) SduiBlockView(block: b, initial: page.hydrated[b.id]),
        ]),
      ),
    );
  }
}

/// asDouble reads a number as a double.
double asDouble(Object? v) => v is num ? v.toDouble() : double.tryParse(asString(v)) ?? 0;

/// _sizeWords names a shop card size.
String _sizeWords(String size) => switch (size) { 'compact' => tr('Compact'), 'tall' => tr('Tall'), _ => tr('Regular') };

/// _EditShopCard sets the shop card's size and its cover photo.
class _EditShopCard extends ConsumerStatefulWidget {
  const _EditShopCard({required this.block});
  final Map<String, dynamic> block;

  @override
  ConsumerState<_EditShopCard> createState() => _EditShopCardState();
}

class _EditShopCardState extends ConsumerState<_EditShopCard> {
  late final Map<String, dynamic> _props = Map<String, dynamic>.from(asMap(widget.block['props']));
  bool _working = false;

  String get _size => asString(_props['size'], 'regular');

  Future<void> _photo() async {
    setState(() => _working = true);
    final String? id = await takePhoto(context, ref, purpose: 'hero');
    if (!mounted) {
      return;
    }
    setState(() {
      _working = false;
      if (id != null) {
        _props['cover_media_id'] = id;
        if (_size == 'compact') {
          _props['size'] = 'regular';
        }
      }
    });
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final HlColors c = t.colors;
    final bool hasCover = _props['cover_media_id'] != null;
    Widget sizeTile(String key, IconData icon, String title, String body) {
      final bool on = _size == key;
      return Expanded(
        child: Semantics(
          button: true,
          selected: on,
          label: title,
          child: Pressable(
            onTap: () => setState(() => _props['size'] = key),
            child: AnimatedContainer(
              duration: const Duration(milliseconds: 200),
              padding: const EdgeInsets.symmetric(vertical: 12, horizontal: 6),
              decoration: BoxDecoration(
                color: on ? HlBrand.lavender : c.surface,
                borderRadius: BorderRadius.circular(16),
                border: Border.all(color: on ? HlBrand.headerEnd : HlBrand.lavenderLine, width: on ? 2 : 1),
              ),
              child: Column(children: <Widget>[
                Icon(icon, color: on ? HlBrand.headerEnd : c.muted),
                const SizedBox(height: 4),
                Text(title, style: TextStyle(color: c.ink, fontWeight: FontWeight.w800, fontSize: 13.5)),
                Text(body, textAlign: TextAlign.center, style: TextStyle(color: c.muted, fontSize: 11)),
              ]),
            ),
          ),
        ),
      );
    }

    return SingleChildScrollView(
      padding: EdgeInsets.fromLTRB(t.space.lg, t.space.sm, t.space.lg, t.space.lg),
      child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
        Text(tr('Shop card'), style: TextStyle(color: c.ink, fontWeight: FontWeight.w900, fontSize: 20)),
        Text(tr('The top of your page: your logo, name and rating, with a cover photo if you like.'), style: TextStyle(color: c.muted, fontSize: 13)),
        SizedBox(height: t.space.md),
        Text(tr('Size'), style: TextStyle(color: c.ink, fontWeight: FontWeight.w800)),
        SizedBox(height: t.space.sm),
        Row(children: <Widget>[
          sizeTile('compact', FluentIcons.text_align_left_24_regular, tr('Compact'), tr('Logo and name')),
          const SizedBox(width: 8),
          sizeTile('regular', FluentIcons.image_24_regular, tr('Regular'), tr('A cover band')),
          const SizedBox(width: 8),
          sizeTile('tall', FluentIcons.image_multiple_24_regular, tr('Tall'), tr('A big cover photo')),
        ]),
        SizedBox(height: t.space.lg),
        Text(tr('Cover photo'), style: TextStyle(color: c.ink, fontWeight: FontWeight.w800)),
        Text(hasCover ? tr('A photo is set. Without one the cover shows the HyperLocall colours.') : tr('No photo yet: the cover shows the HyperLocall colours.'),
            style: TextStyle(color: c.muted, fontSize: 12.5)),
        SizedBox(height: t.space.sm),
        if (_working) const Center(child: MascotLoading()),
        Row(children: <Widget>[
          Expanded(child: SecondaryButton(label: hasCover ? tr('Change photo') : tr('Add a photo'), icon: FluentIcons.camera_24_regular, onPressed: _working ? null : _photo)),
          if (hasCover) ...<Widget>[
            const SizedBox(width: 8),
            Expanded(child: SecondaryButton(label: tr('Remove photo'), icon: FluentIcons.image_off_24_regular, onPressed: () => setState(() => _props.remove('cover_media_id')))),
          ],
        ]),
        SizedBox(height: t.space.lg),
        PrimaryPill(
          label: tr('Done'),
          icon: FluentIcons.checkmark_24_regular,
          onPressed: _working ? null : () => Navigator.of(context).pop(<String, dynamic>{...widget.block, 'props': _props}),
        ),
      ]),
    );
  }
}
