// The block settings panel: every setting of a Studio block as a control right on the panel (chips,
// sliders, colour dots, a picture grid, a search list), with an example, in four tabs. Which settings a
// block has comes from the server (GET /v1/admin/studio/blocks → fields), so a new setting shows
// here without a Studio update. Every setting is written into the block, the ones left alone at
// their usual value, so the block's JSON is always complete. Each change goes straight to the
// running app on the Studio phone.

import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart' show Clipboard, ClipboardData, FilteringTextInputFormatter, TextInputFormatter;
import 'package:hl_kit/hl_kit.dart';

import '../session.dart';
import '../ui.dart' show showDone, words;
import 'form_inputs.dart';
import 'studio_controls.dart';
import 'studio_pickers.dart' show lookupSource;

enum _K { choice, number, seconds, toggle, colour, ink, picture, mascot, when, words, rupees, tap, list, category, brand }

const Map<String, _K> _kinds = <String, _K>{
  'choice': _K.choice,
  'number': _K.number,
  'seconds': _K.seconds,
  'toggle': _K.toggle,
  'colour': _K.colour,
  'ink': _K.ink,
  'picture': _K.picture,
  'mascot': _K.mascot,
  'when': _K.when,
  'words': _K.words,
  'rupees': _K.rupees,
  'tap': _K.tap,
  'list': _K.list,
  'category': _K.category,
  'brand': _K.brand,
};

/// _Opt is one setting, as the server describes it.
class _Opt {
  _Opt(Map<String, dynamic> m)
    : key = asString(m['key']),
      label = asString(m['label']),
      kind = _kinds[asString(m['kind'])],
      options = <String, String>{for (final Map<String, dynamic> o in asMapList(m['options'])) asString(o['value']): asString(o['label'])},
      intValues = asBool(m['int_values']),
      lo = asInt(m['min']),
      hi = asInt(m['max']),
      example = asString(m['example']),
      note = asString(m['note']),
      fallback = m['default'],
      one = asString(m['one'], 'item'),
      item = <_Opt>[for (final Map<String, dynamic> x in asMapList(m['item'])) _Opt(x)].where((_Opt o) => o.kind != null).toList(),
      starter = asMap(m['starter']);
  final String key, label, example, note, one;
  final _K? kind;
  final Map<String, String> options;
  final bool intValues;
  final int lo, hi;
  final Object? fallback;
  final List<_Opt> item;
  final Map<String, dynamic> starter;
}

Object? _copy(Object? v) => v == null ? null : jsonDecode(jsonEncode(v));

List<_Opt> _fieldsOf(Map<String, dynamic> catalogue, String type) =>
    <_Opt>[for (final Map<String, dynamic> m in asMapList(asMap(catalogue['fields'])[type])) _Opt(m)].where((_Opt o) => o.kind != null && o.key.isNotEmpty).toList();

Map<String, String> _labels(Map<String, dynamic> catalogue, String name) => <String, String>{
  for (final Map<String, dynamic> o in asMapList(asMap(catalogue['field_labels'])[name])) asString(o['value']): asString(o['label']),
};

void _fillMap(Map<String, dynamic> m, List<_Opt> fields) {
  for (final _Opt o in fields) {
    if (o.kind == _K.list) {
      final Object? items = m[o.key];
      if (items is! List) {
        m[o.key] = <dynamic>[];
        continue;
      }
      for (final Object? it in items) {
        if (it is Map<String, dynamic>) {
          _fillMap(it, o.item);
        }
      }
      continue;
    }
    if (!m.containsKey(o.key)) {
      m[o.key] = _copy(o.fallback);
    }
  }
}

/// fillBlock writes every setting of [block] that is missing, at its usual value (list items too),
/// so the block's JSON holds all its settings. It changes [block] and returns it.
Map<String, dynamic> fillBlock(Map<String, dynamic> block, Map<String, dynamic> catalogue) {
  final List<_Opt> fields = _fieldsOf(catalogue, asString(block['type']));
  if (fields.isEmpty) {
    return block;
  }
  final Map<String, dynamic> props = block['props'] is Map<String, dynamic> ? block['props'] as Map<String, dynamic> : Map<String, dynamic>.from(asMap(block['props']));
  block['props'] = props;
  _fillMap(props, fields);
  final Map<String, dynamic> info = asMapList(catalogue['blocks']).firstWhere((Map<String, dynamic> t) => asString(t['type']) == asString(block['type']), orElse: () => <String, dynamic>{});
  final List<String> variants = <String>[for (final Object? x in (info['card_variants'] as List<dynamic>? ?? const <dynamic>[])) asString(x)];
  if (variants.isNotEmpty && asString(block['card_variant']).isEmpty) {
    block['card_variant'] = variants.first;
  }
  return block;
}

const Set<String> _productSources = <String>{'dynamic', 'product', 'sku', 'category', 'brand', 'tag', 'collection'};

/// BlockSettingsPanel shows and changes every setting of [block], all on the panel (no windows),
/// in four tabs: Content · Style · Link · When. Each change calls [onChanged] with the whole changed
/// block (every setting written).
class BlockSettingsPanel extends StatefulWidget {
  const BlockSettingsPanel({
    super.key,
    required this.session,
    required this.block,
    required this.catalogue,
    required this.onChanged,
    required this.takenIds,
    this.enabled = true,
    this.controller,
    this.header,
    this.count,
    this.onInside,
    this.insideCount = 0,
  });
  final Session session;
  final Map<String, dynamic> block, catalogue;
  final ValueChanged<Map<String, dynamic>> onChanged;
  final Set<String> takenIds;
  final bool enabled;
  final ScrollController? controller;
  final Widget? header;

  /// count is how many items the block shows now (null: not known).
  final int? count;

  /// onInside opens the pieces inside a banner or popup ("Build your own" inside it); null when
  /// the block cannot hold pieces.
  final VoidCallback? onInside;

  /// insideCount is how many pieces are inside it now.
  final int insideCount;

  @override
  State<BlockSettingsPanel> createState() => _BlockSettingsPanelState();
}

class _BlockSettingsPanelState extends State<BlockSettingsPanel> {
  late Map<String, dynamic> _b;
  String _sent = '';
  String _tab = 'content';
  String _srcOpen = '';
  final TextEditingController _json = TextEditingController();

  Session get _s => widget.session;
  bool get _on => widget.enabled;
  String get _type => asString(_b['type']);
  Map<String, dynamic> get _props => _b['props'] as Map<String, dynamic>;
  Map<String, dynamic> get _info => asMapList(widget.catalogue['blocks']).firstWhere((Map<String, dynamic> t) => asString(t['type']) == _type, orElse: () => <String, dynamic>{});
  List<_Opt> get _fields => _fieldsOf(widget.catalogue, _type);
  List<String> _strs(Object? l) => <String>[for (final Object? x in (l as List<dynamic>? ?? const <dynamic>[])) asString(x)];

  @override
  void initState() {
    super.initState();
    _take();
  }

  @override
  void dispose() {
    _json.dispose();
    super.dispose();
  }

  @override
  void didUpdateWidget(BlockSettingsPanel old) {
    super.didUpdateWidget(old);
    // Another block, or this one changed elsewhere (undo, a look swap): show it.
    if (jsonEncode(widget.block) != _sent) {
      _take();
    }
  }

  void _take() {
    _b = (jsonDecode(jsonEncode(widget.block)) as Map<dynamic, dynamic>).cast<String, dynamic>();
    _b['props'] = Map<String, dynamic>.from(asMap(_b['props']));
    _sent = jsonEncode(widget.block);
    _srcOpen = asString(asMap(_b['data_ref'])['kind']);
  }

  void _change(VoidCallback f) {
    if (!_on) {
      return;
    }
    setState(f);
    fillBlock(_b, widget.catalogue);
    final Map<String, dynamic> out = (jsonDecode(jsonEncode(_b)) as Map<dynamic, dynamic>).cast<String, dynamic>();
    _sent = jsonEncode(out);
    widget.onChanged(out);
  }

  // ---- One setting, as a control on the panel ----

  static List<int> _stopsFor(int lo, int hi) {
    if (hi <= lo) {
      return const <int>[];
    }
    if (hi - lo <= 16) {
      return <int>[for (int i = lo; i <= hi; i++) i];
    }
    final int step = ((hi - lo) / 12).ceil();
    final List<int> out = <int>[for (int i = lo; i < hi; i += step) i];
    return out..add(hi);
  }

  /// _control is the control for setting [o] of map [m] (the block's settings or a list item).
  Widget _control(Map<String, dynamic> m, _Opt o) {
    void put(Object? v) => _change(() => m[o.key] = v ?? _copy(o.fallback));
    final Object? cur = m[o.key] ?? o.fallback;
    final Widget body = switch (o.kind!) {
      _K.choice => ChipPick<String>(
        enabled: _on,
        value: asString(cur),
        options: <(String, String, IconData?)>[for (final MapEntry<String, String> e in o.options.entries) (e.key, e.value, null)],
        onChanged: (String k) => put(o.intValues && int.tryParse(k) != null ? int.parse(k) : k),
      ),
      _K.seconds => SnapSlider(
        stops: _stopsFor(o.lo <= 0 ? 2 : o.lo, o.hi <= 0 ? 10 : o.hi),
        value: (asInt(cur, 4000) / 1000).round(),
        unit: ' seconds',
        enabled: _on,
        onChanged: (int v) => put(v * 1000),
      ),
      _K.number =>
        _stopsFor(o.lo, o.hi).isEmpty
            ? _NumberBox(value: cur == null ? null : asInt(cur), example: o.example, enabled: _on, onChanged: (int? v) => put(v))
            : SnapSlider(stops: _stopsFor(o.lo, o.hi), value: asInt(cur, o.lo), enabled: _on, onChanged: (int v) => put(v)),
      _K.toggle => SwitchRow(title: o.label, value: cur == true, enabled: _on, onChanged: (bool v) => put(v)),
      _K.colour || _K.ink => ColourPick(value: asString(cur), noneLabel: 'Usual', enabled: _on, onChanged: (String v) => put(v)),
      _K.picture => PictureGrid(session: _s, value: asString(cur), enabled: _on, onChanged: (String id) => put(id)),
      _K.mascot => MascotGrid(value: asString(cur), enabled: _on, onChanged: (String k) => put(k)),
      _K.when => WhenPick(
        props: <String, dynamic>{'show_until': asString(cur).isEmpty ? null : cur},
        hasItems: false,
        enabled: _on,
        onChanged: (String k, Object? v) {
          if (k == 'show_until') {
            put(v ?? '');
          }
        },
      ),
      _K.words => WordsBox(value: cur, example: o.example, enabled: _on, onChanged: (Map<String, String> v) => put(v)),
      _K.rupees => _NumberBox(value: cur == null ? null : asInt(cur) ~/ 100, example: o.example, prefix: '₹ ', enabled: _on, onChanged: (int? v) => put(v == null ? null : v * 100)),
      _K.tap => TapPick(session: _s, value: cur, enabled: _on, onChanged: (Map<String, dynamic>? a) => put(a ?? <String, dynamic>{'type': 'none'})),
      _K.list => const SizedBox.shrink(),
      _K.category || _K.brand => _OnePick(
        source: o.kind == _K.category ? Picks.current?.category : Picks.current?.brand,
        value: asString(cur),
        what: o.kind == _K.category ? 'category' : 'brand',
        enabled: _on,
        onChanged: (String id) => put(id),
      ),
    };
    if (o.kind == _K.toggle) {
      return body;
    }
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: <Widget>[
        FieldLabel(o.label, example: o.example),
        body,
        if (o.note.isNotEmpty)
          Padding(
            padding: const EdgeInsets.only(top: 2),
            child: Text(o.note, style: context.hl.type.caption.copyWith(color: context.hl.colors.muted)),
          ),
      ],
    );
  }

  bool get _tapNeeded => asBool(_info['action_required']);

  // ---- What it shows ----

  Map<String, dynamic> get _ref => asMap(_b['data_ref']);

  PickSource? _sourceFor(String kind) {
    final Picks? p = Picks.current;
    return switch (kind) {
      'product' || 'sku' => p?.product,
      'category' || 'categories' => p?.category,
      'brand' || 'brands' => p?.brand,
      'tag' => p?.tag,
      'collection' => lookupSource(_s, 'list', 'saved list', example: 'Winter specials'),
      'stores' => p?.store,
      _ => null,
    };
  }

  bool _manyIds(String kind) => kind == 'product' || kind == 'sku' || kind == 'stores' || kind == 'brands';
  bool _needsIds(String kind) => <String>{'product', 'sku', 'category', 'brand', 'tag', 'collection'}.contains(kind);

  void _setSource(String kind) {
    setState(() => _srcOpen = kind);
    if (_needsIds(kind)) {
      return; // written when something is picked
    }
    final Map<String, dynamic> r = _ref;
    _change(() {
      _b['data_ref'] = <String, dynamic>{
        if (_productSources.contains(kind))
          for (final String k in <String>['min_price_paise', 'max_price_paise', 'min_discount_bp', 'on_promotion', 'tag', 'brand_ids', 'vertical', 'sort'])
            if (r[k] != null) k: r[k],
        'kind': kind,
        if (kind == 'dynamic') 'rule': asString(r['rule'], 'bestsellers'),
        'limit': asInt(r['limit'], 12),
      };
      if (kind == 'service_providers') {
        _b['card_variant'] = 'service_package';
      } else if (asString(_b['card_variant']) == 'service_package') {
        _b.remove('card_variant');
      }
    });
  }

  void _pickId(PickOption o) {
    rememberName(o.id, o.label);
    final Map<String, dynamic> r = _ref;
    final String kind = asString(r['kind']);
    final List<String> ids = _strs(r['ids']);
    final List<String> now = kind == _srcOpen ? ids : <String>[];
    final List<String> next = _manyIds(_srcOpen) ? (now.contains(o.id) ? (List<String>.of(now)..remove(o.id)) : <String>[...now, o.id]) : <String>[o.id];
    _change(() {
      final Map<String, dynamic> n = <String, dynamic>{if (kind == _srcOpen) ...r, 'kind': _srcOpen, 'limit': asInt(r['limit'], 12)};
      n.remove('ids');
      if (next.isNotEmpty) {
        n['ids'] = next;
      }
      _b['data_ref'] = n;
    });
  }

  Widget _sourceCard(BuildContext context) {
    final HlThemeData hl = context.hl;
    final Map<String, String> sources = _labels(widget.catalogue, 'sources');
    final Map<String, String> ruleNames = _labels(widget.catalogue, 'rules');
    final List<String> kinds = _strs(_info['data_ref_kinds']);
    final List<String> rules = _strs(_info['rules']).isEmpty ? ruleNames.keys.toList() : _strs(_info['rules']);
    final Map<String, dynamic> r = _ref;
    final String kind = asString(r['kind']);
    final List<String> ids = _strs(r['ids']);
    final PickSource? src = _sourceFor(_srcOpen);
    final int? count = widget.count;
    return PanelCard(
      title: 'What it shows',
      icon: FluentIcons.database_24_regular,
      hint: 'Items load live from the catalogue, near each customer.',
      children: <Widget>[
        if (count != null)
          Padding(
            padding: const EdgeInsets.only(bottom: 8),
            child: Row(
              children: <Widget>[
                Icon(count > 0 ? FluentIcons.checkmark_circle_24_filled : FluentIcons.warning_24_filled, size: 16, color: count > 0 ? HlBrand.saveGreen : hl.colors.warning),
                const SizedBox(width: 6),
                Expanded(
                  child: Text(
                    count > 0 ? 'Showing $count items here now' : 'No items here now: pick another list',
                    style: hl.type.caption.copyWith(color: count > 0 ? HlBrand.saveGreen : hl.colors.warning),
                  ),
                ),
              ],
            ),
          ),
        Wrap(
          spacing: 6,
          runSpacing: 6,
          children: <Widget>[for (final String k in kinds) TileChoice(icon: _sourceIcon(k), label: sources[k] ?? words(k), on: _srcOpen == k, onTap: _on ? () => _setSource(k) : null)],
        ),
        if (_srcOpen == 'dynamic' && kind == 'dynamic') ...<Widget>[
          const FieldLabel('Which list'),
          ChipPick<String>(
            enabled: _on,
            value: asString(r['rule']),
            options: <(String, String, IconData?)>[for (final String k in rules) (k, ruleNames[k] ?? words(k), null)],
            onChanged: (String v) => _change(() => _b['data_ref'] = <String, dynamic>{...r, 'rule': v}),
          ),
        ],
        if (src != null) ...<Widget>[
          SizedBox(height: hl.space.sm),
          if (kind == _srcOpen && ids.isNotEmpty)
            Wrap(
              spacing: 6,
              runSpacing: 6,
              children: <Widget>[
                for (final String id in ids)
                  InputChip(
                    label: Text(nameOf(id)),
                    onDeleted: !_on
                        ? null
                        : () => _change(() {
                            final List<String> left = ids.where((String x) => x != id).toList();
                            final Map<String, dynamic> n = <String, dynamic>{...r}..remove('ids');
                            if (left.isNotEmpty) {
                              n['ids'] = left;
                            }
                            _b['data_ref'] = n;
                          }),
                  ),
              ],
            ),
          Text(_needsIds(_srcOpen) ? 'Search and tap to choose.' : 'Optional: leave empty to show them by distance from the customer.', style: hl.type.caption.copyWith(color: hl.colors.ink2)),
          const SizedBox(height: 6),
          InlineSearch(key: ValueKey<String>('src-$_srcOpen'), source: src, chosen: kind == _srcOpen ? ids.toSet() : const <String>{}, onPick: _pickId),
        ],
        if (kind.isNotEmpty) ...<Widget>[
          const FieldLabel('How many at most'),
          SnapSlider(
            stops: const <int>[1, 2, 3, 4, 5, 6, 8, 10, 12, 16, 20, 24, 30, 40],
            value: asInt(r['limit'], 12),
            enabled: _on,
            onChanged: (int v) => _change(() => _b['data_ref'] = <String, dynamic>{...r, 'limit': v}),
          ),
        ],
        if (_productSources.contains(kind)) _filters(context),
      ],
    );
  }

  IconData _sourceIcon(String k) => switch (k) {
    'dynamic' => FluentIcons.sparkle_24_regular,
    'product' || 'sku' => FluentIcons.checkbox_checked_24_regular,
    'category' || 'categories' => FluentIcons.apps_24_regular,
    'brand' || 'brands' => FluentIcons.star_24_regular,
    'tag' => FluentIcons.number_symbol_24_regular,
    'collection' => FluentIcons.text_bullet_list_ltr_24_regular,
    'stores' => FluentIcons.building_shop_24_regular,
    'service_providers' => FluentIcons.wrench_24_regular,
    'buy_again' => FluentIcons.arrow_repeat_all_24_regular,
    _ => FluentIcons.database_24_regular,
  };

  /// _filters narrows a product list: price, discount, on offer, order, #tag, brands.
  Widget _filters(BuildContext context) {
    final Map<String, dynamic> r = _ref;
    final Picks? picks = Picks.current;
    void set(String k, Object? x) => _change(() {
      final Map<String, dynamic> n = <String, dynamic>{...r};
      (x == null || x == '' || x == 0 || x == false || (x is List && x.isEmpty)) ? n.remove(k) : n[k] = x;
      _b['data_ref'] = n;
    });
    final List<String> brandIds = _strs(r['brand_ids']);
    return Theme(
      data: Theme.of(context).copyWith(dividerColor: Colors.transparent),
      child: ExpansionTile(
        tilePadding: EdgeInsets.zero,
        leading: const Icon(FluentIcons.filter_24_regular, color: HlBrand.indigo),
        title: const Text('Narrow it down (optional)'),
        children: <Widget>[
          const FieldLabel('Only items up to'),
          ChipPick<int>(
            enabled: _on,
            value: asInt(r['max_price_paise']) ~/ 100,
            options: const <(int, String, IconData?)>[(0, 'No limit', null), (49, '₹49', null), (99, '₹99', null), (199, '₹199', null), (499, '₹499', null), (999, '₹999', null)],
            onChanged: (int v) => set('max_price_paise', v * 100),
          ),
          const FieldLabel('At least this much off'),
          ChipPick<int>(
            enabled: _on,
            value: asInt(r['min_discount_bp']) ~/ 100,
            options: const <(int, String, IconData?)>[(0, 'Any', null), (10, '10%', null), (20, '20%', null), (30, '30%', null), (50, '50%', null)],
            onChanged: (int v) => set('min_discount_bp', v * 100),
          ),
          SwitchRow(title: 'Only items on offer', value: r['on_promotion'] == true, enabled: _on, onChanged: (bool v) => set('on_promotion', v ? true : null)),
          const FieldLabel('Order'),
          ChipPick<String>(
            enabled: _on,
            value: asString(r['sort']),
            options: <(String, String, IconData?)>[
              ('', 'Usual', null),
              for (final MapEntry<String, String> e in _labels(widget.catalogue, 'sorts').entries)
                if (e.key.isNotEmpty) (e.key, e.value, null),
            ],
            onChanged: (String v) => set('sort', v),
          ),
          if (picks != null) ...<Widget>[
            FieldLabel('Only this #tag${asString(r['tag']).isEmpty ? '' : ': #${asString(r['tag'])}'}'),
            if (asString(r['tag']).isNotEmpty)
              Align(
                alignment: Alignment.centerLeft,
                child: TextButton(onPressed: !_on ? null : () => set('tag', ''), child: const Text('Any tag')),
              ),
            InlineSearch(key: const ValueKey<String>('f-tag'), source: picks.tag, height: 150, chosen: <String>{asString(r['tag'])}, onPick: (PickOption o) => set('tag', o.id)),
            FieldLabel('Only these brands${brandIds.isEmpty ? '' : ' (${brandIds.length})'}'),
            InlineSearch(
              key: const ValueKey<String>('f-brands'),
              source: picks.brand,
              height: 150,
              chosen: brandIds.toSet(),
              onPick: (PickOption o) {
                rememberName(o.id, o.label);
                final List<int> now = <int>[for (final String x in brandIds) int.tryParse(x) ?? 0]..removeWhere((int x) => x <= 0);
                final int id = int.tryParse(o.id) ?? 0;
                set('brand_ids', now.contains(id) ? (now..remove(id)) : <int>[...now, id]);
              },
            ),
          ],
        ],
      ),
    );
  }

  // ---- Lists ----

  List<dynamic> _listOf(_Opt l) {
    final Object? x = _props[l.key];
    if (x is List) {
      return x;
    }
    final List<dynamic> made = <dynamic>[];
    _props[l.key] = made;
    return made;
  }

  Widget _listCard(BuildContext context, _Opt l) {
    final HlThemeData hl = context.hl;
    final List<dynamic> items = _listOf(l);
    final String one = l.one.isEmpty ? 'item' : l.one;
    final String oneUp = '${one[0].toUpperCase()}${one.substring(1)}';
    return PanelCard(
      title: '${l.label} (${items.length} of ${l.lo}–${l.hi})',
      icon: FluentIcons.slide_multiple_24_regular,
      hint: 'Open one to change it.',
      children: <Widget>[
        for (int i = 0; i < items.length; i++)
          Padding(
            padding: const EdgeInsets.only(bottom: 8),
            child: Material(
              color: HlBrand.lavender.withValues(alpha: 0.5),
              shape: RoundedRectangleBorder(
                borderRadius: BorderRadius.circular(14),
                side: const BorderSide(color: HlBrand.lavenderLine),
              ),
              clipBehavior: Clip.antiAlias,
              child: Theme(
                data: Theme.of(context).copyWith(dividerColor: Colors.transparent),
                child: ExpansionTile(
                  key: ValueKey<String>('${l.key}-$i'),
                  tilePadding: const EdgeInsets.only(left: 12, right: 4),
                  childrenPadding: const EdgeInsets.fromLTRB(12, 0, 12, 12),
                  title: Text('$oneUp ${i + 1}${items[i] is Map ? _itemName(items[i] as Map<dynamic, dynamic>) : ''}', style: hl.type.label, maxLines: 1, overflow: TextOverflow.ellipsis),
                  trailing: !_on
                      ? null
                      : Row(
                          mainAxisSize: MainAxisSize.min,
                          children: <Widget>[
                            IconButton(
                              tooltip: 'Move up',
                              onPressed: i == 0 ? null : () => _change(() => items.insert(i - 1, items.removeAt(i))),
                              icon: const Icon(FluentIcons.arrow_up_24_regular, size: 18),
                            ),
                            IconButton(
                              tooltip: 'Move down',
                              onPressed: i == items.length - 1 ? null : () => _change(() => items.insert(i + 1, items.removeAt(i))),
                              icon: const Icon(FluentIcons.arrow_down_24_regular, size: 18),
                            ),
                            IconButton(
                              tooltip: 'Remove',
                              onPressed: items.length <= l.lo ? null : () => _change(() => items.removeAt(i)),
                              icon: Icon(FluentIcons.delete_24_regular, size: 18, color: hl.colors.danger),
                            ),
                          ],
                        ),
                  children: <Widget>[
                    for (final _Opt o in l.item)
                      if (items[i] is Map<String, dynamic>) Padding(padding: const EdgeInsets.only(bottom: 6), child: _control(items[i] as Map<String, dynamic>, o)),
                  ],
                ),
              ),
            ),
          ),
        if (_on)
          OutlinedButton.icon(
            onPressed: items.length >= l.hi ? null : () => _change(() => items.add((jsonDecode(jsonEncode(l.starter)) as Map<dynamic, dynamic>).cast<String, dynamic>())),
            icon: const Icon(FluentIcons.add_24_regular),
            label: Text('Add a $one'),
          ),
      ],
    );
  }

  static String _itemName(Map<dynamic, dynamic> m) {
    for (final String k in <String>['title', 'label', 'text']) {
      final String t = legoText(m[k]);
      if (t.isNotEmpty) {
        return ' · $t';
      }
    }
    return '';
  }

  // ---- Experts ----

  void _applyJson() {
    Object? v;
    try {
      v = jsonDecode(_json.text);
    } on FormatException catch (e) {
      showDone(context, 'That is not valid JSON: ${e.message}');
      return;
    }
    if (v is! Map) {
      showDone(context, 'It must be one { … } block.');
      return;
    }
    final Map<String, dynamic> m = v.cast<String, dynamic>();
    final String id = asString(m['id']);
    if (id.isEmpty || (id != asString(_b['id']) && widget.takenIds.contains(id))) {
      showDone(context, id.isEmpty ? 'The block needs an id.' : 'Another block already has the id "$id".');
      return;
    }
    final String type = _type;
    _change(() {
      _b = m;
      _b['type'] = type;
      _b['props'] = Map<String, dynamic>.from(asMap(m['props']));
    });
  }

  Widget _experts(BuildContext context) {
    final HlThemeData hl = context.hl;
    return Theme(
      data: Theme.of(context).copyWith(dividerColor: Colors.transparent),
      child: ExpansionTile(
        tilePadding: EdgeInsets.zero,
        leading: Icon(FluentIcons.code_24_regular, color: hl.colors.ink2),
        title: const Text('Every setting (for experts)'),
        subtitle: Text('You never need this. Everything above writes it for you.', style: hl.type.caption.copyWith(color: hl.colors.ink2)),
        onExpansionChanged: (bool open) {
          if (open) {
            final Map<String, dynamic> all = fillBlock((jsonDecode(jsonEncode(_b)) as Map<dynamic, dynamic>).cast<String, dynamic>(), widget.catalogue);
            _json.text = const JsonEncoder.withIndent('  ').convert(all);
          }
        },
        children: <Widget>[
          TextField(
            controller: _json,
            enabled: _on,
            maxLines: 14,
            minLines: 6,
            style: const TextStyle(fontFamily: 'monospace', fontSize: 12),
            decoration: const InputDecoration(border: OutlineInputBorder()),
          ),
          const SizedBox(height: 6),
          Row(
            children: <Widget>[
              TextButton.icon(
                onPressed: () async {
                  await Clipboard.setData(ClipboardData(text: _json.text));
                  if (context.mounted) {
                    showDone(context, 'Copied.');
                  }
                },
                icon: const Icon(FluentIcons.copy_24_regular, size: 18),
                label: const Text('Copy'),
              ),
              const Spacer(),
              if (_on) FilledButton(onPressed: _applyJson, child: const Text('Apply')),
            ],
          ),
        ],
      ),
    );
  }

  // ---- Panel ----

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    final Map<String, String> cardNames = _labels(widget.catalogue, 'cards');
    final List<String> variants = _strs(_info['card_variants']);
    final List<String> refs = _strs(_info['data_ref_kinds']);
    final List<_Opt> fields = _fields;
    final List<_Opt> wordsF = fields.where((_Opt o) => o.key == 'title' || o.key == 'subtitle').toList();
    // The box around the block (background colour, gradient or picture, spaces, corners, border, shadow).
    final List<_Opt> boxF = fields.where((_Opt o) => o.key.startsWith('box_')).toList();
    final List<_Opt> styleF = fields
        .where((_Opt o) => <_K>{_K.colour, _K.ink, _K.choice, _K.number, _K.seconds, _K.toggle}.contains(o.kind) && !wordsF.contains(o) && !boxF.contains(o))
        .toList();
    final List<_Opt> tapF = fields.where((_Opt o) => o.kind == _K.tap).toList();
    final List<_Opt> otherF = fields.where((_Opt o) => o.kind != _K.list && o.kind != _K.tap && !wordsF.contains(o) && !styleF.contains(o) && !boxF.contains(o)).toList();
    final List<_Opt> lists = fields.where((_Opt o) => o.kind == _K.list).toList();
    final bool blockTap = _tapNeeded || _b['action'] != null || _type == 'inline_contextual_banner';
    final List<(String, String, IconData)> tabs = <(String, String, IconData)>[
      ('content', 'Content', FluentIcons.text_t_24_regular),
      if (variants.isNotEmpty || styleF.isNotEmpty || boxF.isNotEmpty) ('style', 'Style', FluentIcons.paint_brush_24_regular),
      if (blockTap || tapF.isNotEmpty) ('link', 'Link', FluentIcons.link_24_regular),
      ('when', 'When', FluentIcons.calendar_clock_24_regular),
    ];
    if (!tabs.any(((String, String, IconData) t) => t.$1 == _tab)) {
      _tab = 'content';
    }
    final List<Widget> body = switch (_tab) {
      'style' => <Widget>[
        if (variants.isNotEmpty)
          PanelCard(
            title: 'Card design',
            icon: FluentIcons.box_24_regular,
            children: <Widget>[
              ChipPick<String>(
                enabled: _on,
                value: asString(_b['card_variant'], variants.first),
                options: <(String, String, IconData?)>[for (final String x in variants) (x, cardNames[x] ?? words(x), null)],
                onChanged: (String v) => _change(() => _b['card_variant'] = v),
              ),
            ],
          ),
        if (styleF.isNotEmpty) PanelCard(title: 'Look', icon: FluentIcons.color_24_regular, children: <Widget>[for (final _Opt o in styleF) _control(_props, o)]),
        if (boxF.isNotEmpty)
          PanelCard(
            title: 'Box around it',
            icon: FluentIcons.square_24_regular,
            children: <Widget>[
              Text('Background, spaces, corners, border and shadow for the whole block. Left alone, nothing is drawn.', style: hl.type.caption.copyWith(color: hl.colors.ink2)),
              const SizedBox(height: 6),
              for (final _Opt o in boxF) _control(_props, o),
            ],
          ),
      ],
      'link' => <Widget>[
        if (blockTap)
          PanelCard(
            title: 'When tapped, open',
            icon: FluentIcons.link_24_regular,
            children: <Widget>[
              TapPick(
                session: _s,
                value: _b['action'],
                enabled: _on,
                allowNone: !_tapNeeded,
                onChanged: (Map<String, dynamic>? a) => _change(() => a == null || (asString(a['type']) == 'none' && !_tapNeeded) ? _b.remove('action') : _b['action'] = a),
              ),
            ],
          ),
        if (tapF.isNotEmpty) PanelCard(title: 'Other taps', icon: FluentIcons.cursor_click_24_regular, children: <Widget>[for (final _Opt o in tapF) _control(_props, o)]),
      ],
      'when' => <Widget>[
        PanelCard(
          title: 'When it shows',
          icon: FluentIcons.calendar_clock_24_regular,
          hint: 'The Studio phone always shows it so you can change it.',
          children: <Widget>[WhenPick(props: _props, hasItems: refs.isNotEmpty, enabled: _on, onChanged: (String k, Object? v) => _change(() => v == null ? _props.remove(k) : _props[k] = v))],
        ),
      ],
      _ => <Widget>[
        if (widget.onInside != null)
          PanelCard(
            title: 'Pieces inside',
            icon: FluentIcons.puzzle_piece_24_regular,
            hint: widget.insideCount == 0
                ? 'Build your own inside it: words, pictures, buttons, a product row, a tip card, the mascot. Tap to start, then drag pieces onto the phone.'
                : '${widget.insideCount} pieces inside. Tap to change them, add more or move them.',
            children: <Widget>[
              FilledButton.icon(
                onPressed: _on ? widget.onInside : null,
                icon: const Icon(FluentIcons.puzzle_piece_24_regular, size: 18),
                label: Text(widget.insideCount == 0 ? 'Build your own inside' : 'Change the pieces inside'),
              ),
            ],
          ),
        if (wordsF.isNotEmpty)
          PanelCard(
            title: 'Words',
            icon: FluentIcons.text_t_24_regular,
            children: <Widget>[
              for (final _Opt o in wordsF) _control(_props, o),
              if (asBool(_info['title_required'])) Text('The title is needed.', style: hl.type.caption.copyWith(color: hl.colors.muted)),
            ],
          ),
        if (refs.isNotEmpty) _sourceCard(context),
        for (final _Opt l in lists) _listCard(context, l),
        if (otherF.isNotEmpty) PanelCard(title: 'More', icon: FluentIcons.options_24_regular, children: <Widget>[for (final _Opt o in otherF) _control(_props, o)]),
        _experts(context),
      ],
    };
    return ListView(
      controller: widget.controller,
      padding: EdgeInsets.fromLTRB(hl.space.md, hl.space.sm, hl.space.md, hl.space.xxl),
      children: <Widget>[
        ?widget.header,
        if (!_on)
          Padding(
            padding: EdgeInsets.only(bottom: hl.space.sm),
            child: Text('This page cannot be changed right now, so the settings are read-only.', style: hl.type.caption.copyWith(color: hl.colors.warning)),
          ),
        PanelTabs(tabs: tabs, value: _tab, onChanged: (String v) => setState(() => _tab = v)),
        SizedBox(height: hl.space.md),
        ...body,
      ],
    );
  }
}

/// _NumberBox types a whole number (empty: the usual).
class _NumberBox extends StatefulWidget {
  const _NumberBox({required this.value, required this.onChanged, this.example = '', this.prefix = '', this.enabled = true});
  final int? value;
  final ValueChanged<int?> onChanged;
  final String example, prefix;
  final bool enabled;

  @override
  State<_NumberBox> createState() => _NumberBoxState();
}

class _NumberBoxState extends State<_NumberBox> {
  late final TextEditingController _c = TextEditingController(text: widget.value?.toString() ?? '');

  @override
  void didUpdateWidget(_NumberBox old) {
    super.didUpdateWidget(old);
    final String now = widget.value?.toString() ?? '';
    if ((int.tryParse(_c.text.trim())?.toString() ?? '') != now) {
      _c.text = now;
    }
  }

  @override
  void dispose() {
    _c.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => TextField(
    controller: _c,
    enabled: widget.enabled,
    keyboardType: TextInputType.number,
    inputFormatters: <TextInputFormatter>[FilteringTextInputFormatter.digitsOnly],
    decoration: InputDecoration(
      isDense: true,
      prefixText: widget.prefix,
      hintText: widget.example.isEmpty ? 'Usual' : 'e.g. ${widget.example}',
      border: OutlineInputBorder(borderRadius: BorderRadius.circular(12)),
    ),
    onChanged: (String v) => widget.onChanged(int.tryParse(v.trim())),
  );
}

/// _OnePick picks one category or brand from a search list; the chosen one is ticked.
class _OnePick extends StatelessWidget {
  const _OnePick({required this.source, required this.value, required this.what, required this.onChanged, this.enabled = true});
  final PickSource? source;
  final String value, what;
  final ValueChanged<String> onChanged;
  final bool enabled;

  @override
  Widget build(BuildContext context) {
    final PickSource? src = source;
    if (src == null) {
      return Text('The $what list is not ready yet.', style: context.hl.type.caption.copyWith(color: context.hl.colors.muted));
    }
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: <Widget>[
        Text(
          value.isEmpty ? 'Search and tap the $what to change.' : 'Chosen: the ticked $what (number $value). Tap another to change.',
          style: context.hl.type.caption.copyWith(color: context.hl.colors.ink2),
        ),
        const SizedBox(height: 4),
        IgnorePointer(
          ignoring: !enabled,
          child: InlineSearch(source: src, chosen: value.isEmpty ? const <String>{} : <String>{value}, height: 170, onPick: (PickOption o) => onChanged(o.id)),
        ),
      ],
    );
  }
}
