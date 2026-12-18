// Stock tools: the quick "still have it?" check (items not confirmed for a while hide from customers),
// the morning picklist for subscription orders, importing a product sheet (pasted as CSV, checked row
// by row before anything is saved), smart lists (saved product filters the shop can use in its store
// page and offers) and the tags on a product.

import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:hl_kit/hl_kit.dart';

import '../router.dart';
import '../state.dart';
import '../ui.dart';
import 'products.dart';

// ---------------------------------------------------------------------------------------------------
// Stock check

/// StockCheckScreen asks, item by item, whether the shop still has it.
class StockCheckScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const StockCheckScreen({super.key});

  @override
  ConsumerState<StockCheckScreen> createState() => _StockCheckScreenState();
}

/// _StockCheckScreenState keeps the answers until they are sent.
class _StockCheckScreenState extends ConsumerState<StockCheckScreen> {
  /// _load is the list request.
  late Future<Map<String, dynamic>> _load = _fetch();

  /// _answers maps an offer to true (have it) or false (out).
  final Map<String, bool> _answers = <String, bool>{};

  /// _working is true while sending.
  bool _working = false;

  /// _fetch reads the items to check.
  Future<Map<String, dynamic>> _fetch() => ref.read(apiProvider).get('/v1/partner/stock/confirm');

  /// _send sends the answers.
  Future<void> _send() async {
    setState(() => _working = true);
    try {
      await ref.read(apiProvider).post('/v1/partner/stock/confirm', body: <String, dynamic>{
        'have': <String>[for (final MapEntry<String, bool> e in _answers.entries) if (e.value) e.key],
        'out': <String>[for (final MapEntry<String, bool> e in _answers.entries) if (!e.value) e.key],
      });
      ref.invalidate(stockListProvider);
      if (mounted) {
        showHlToast(context, tr('Thanks. Your shop shows the right stock.'));
        setState(() {
          _answers.clear();
          _load = _fetch();
        });
      }
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
    } finally {
      if (mounted) {
        setState(() => _working = false);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return HlPage(
      title: tr('Quick stock check'),
      mascot: MascotPose.inventory,
      onBack: () => goBack(context, 'stock_check'),
      bottom: _answers.isEmpty
          ? null
          : PrimaryPill(key: const ValueKey<String>('check-send'), label: tr('Save {n} answers', {'n': _answers.length}), phase: _working ? ButtonPhase.loading : ButtonPhase.idle, onPressed: _working ? null : _send),
      body: HlLoaded<Map<String, dynamic>>(
        future: _load,
        onRetry: () => setState(() { _load = _fetch(); }),
        builder: (BuildContext c, Map<String, dynamic> d) {
          final List<Map<String, dynamic>> items = asMapList(d['items']);
          if (items.isEmpty) {
            return StateMessage(lottieKey: 'all.empty_search', title: tr('All checked.'), body: tr('Every item was confirmed recently.'));
          }
          return ListView(padding: EdgeInsets.fromLTRB(t.space.lg, t.space.md, t.space.lg, t.space.xxl), children: <Widget>[
            Text(tr('Items not checked for {n} days hide from customers. Tap what you still have.', {'n': asInt(d['hide_after_days'])}), style: t.type.caption),
            SizedBox(height: t.space.sm),
            for (final Map<String, dynamic> it in items)
              Padding(
                padding: EdgeInsets.only(bottom: t.space.sm),
                child: HlCard(
                  child: Row(children: <Widget>[
                    Expanded(
                      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                        Text(asString(it['name']), maxLines: 2, overflow: TextOverflow.ellipsis, style: t.type.label),
                        Text(
                          tr('{unit} · {stock} on record · {sold} sold in 14 days', {'unit': asString(it['unit']), 'stock': asInt(it['stock']), 'sold': asInt(it['sold_14d'])}),
                          style: t.type.caption,
                        ),
                        if (asBool(it['hidden'])) Text(tr('Hidden from customers now'), style: t.type.caption.copyWith(color: t.colors.warning)),
                      ]),
                    ),
                    SizedBox(width: t.space.sm),
                    _Answer(label: tr('Have'), on: _answers[asString(it['offer_id'])] == true, colour: t.colors.success, onTap: () => setState(() => _answers[asString(it['offer_id'])] = true)),
                    SizedBox(width: t.space.xs),
                    _Answer(label: tr('Out'), on: _answers[asString(it['offer_id'])] == false, colour: t.colors.danger, onTap: () => setState(() => _answers[asString(it['offer_id'])] = false)),
                  ]),
                ),
              ),
          ]);
        },
      ),
    );
  }
}

/// _Answer is one round answer button.
class _Answer extends StatelessWidget {
  /// Creates the button.
  const _Answer({required this.label, required this.on, required this.colour, required this.onTap});

  /// label is the word; on says it is chosen; colour is its colour.
  final String label;

  /// on is true when chosen.
  final bool on;

  /// colour tints it.
  final Color colour;

  /// onTap chooses it.
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return Pressable(
      onTap: onTap,
      semanticLabel: label,
      child: AnimatedContainer(
        duration: const Duration(milliseconds: 160),
        padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
        decoration: BoxDecoration(color: on ? colour : colour.withValues(alpha: 0.08), borderRadius: BorderRadius.circular(20), border: Border.all(color: colour.withValues(alpha: 0.5))),
        child: Text(label, style: t.type.label.copyWith(color: on ? Colors.white : colour)),
      ),
    );
  }
}

// ---------------------------------------------------------------------------------------------------
// Morning picklist (subscriptions)

/// PicklistScreen shows what to pack for a morning's subscription orders.
class PicklistScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const PicklistScreen({super.key});

  @override
  ConsumerState<PicklistScreen> createState() => _PicklistScreenState();
}

/// _PicklistScreenState holds the chosen day.
class _PicklistScreenState extends ConsumerState<PicklistScreen> {
  /// _day is the chosen morning.
  DateTime _day = DateTime.now();

  /// _load is the picklist request.
  late Future<Map<String, dynamic>> _load = _fetch();

  /// _fetch reads the picklist for [_day].
  Future<Map<String, dynamic>> _fetch() => ref.read(apiProvider).get('/v1/partner/subscriptions/picklist', query: <String, Object?>{'date': _ymd(_day)});

  /// _ymd formats a date as YYYY-MM-DD.
  static String _ymd(DateTime d) => '${d.year.toString().padLeft(4, '0')}-${d.month.toString().padLeft(2, '0')}-${d.day.toString().padLeft(2, '0')}';

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final DateTime today = DateTime.now();
    return HlPage(
      title: tr('Morning picklist'),
      subtitle: tr('Subscription orders to pack'),
      mascot: MascotPose.subscription,
      onBack: () => goBack(context, 'picklist'),
      body: Column(children: <Widget>[
        Padding(
          padding: EdgeInsets.fromLTRB(t.space.lg, t.space.md, t.space.lg, 0),
          child: SegmentTabs(
            labels: <String>[tr('Today'), tr('Tomorrow')],
            index: _day.day == today.day ? 0 : 1,
            onChanged: (int i) => setState(() {
              _day = today.add(Duration(days: i));
              _load = _fetch();
            }),
          ),
        ),
        Expanded(
          child: HlLoaded<Map<String, dynamic>>(
            future: _load,
            onRetry: () => setState(() { _load = _fetch(); }),
            builder: (BuildContext c, Map<String, dynamic> d) {
              final List<Map<String, dynamic>> totals = asMapList(d['totals']);
              final List<Map<String, dynamic>> orders = asMapList(d['orders']);
              if (totals.isEmpty) {
                return StateMessage(lottieKey: 'all.empty_search', title: tr('Nothing to pack.'), body: tr('No subscription orders for this morning.'));
              }
              return ListView(padding: EdgeInsets.fromLTRB(t.space.lg, t.space.md, t.space.lg, t.space.xxl), children: <Widget>[
                if (asString(d['window_start']).isNotEmpty)
                  Text(tr('Delivery {from} to {to}', {'from': whenText(d['window_start']), 'to': whenText(d['window_end'])}), style: t.type.caption),
                SizedBox(height: t.space.sm),
                Text(tr('Pack in total'), style: t.type.heading),
                for (final Map<String, dynamic> it in totals)
                  Padding(
                    padding: EdgeInsets.only(top: t.space.sm),
                    child: HlCard(
                      child: Row(children: <Widget>[
                        Container(
                          width: 52,
                          alignment: Alignment.center,
                          padding: const EdgeInsets.symmetric(vertical: 8),
                          decoration: BoxDecoration(color: HlBrand.lavender, borderRadius: BorderRadius.circular(12)),
                          child: Text('×${asInt(it['qty'])}', style: t.type.title.copyWith(color: HlBrand.violet, fontWeight: FontWeight.w900)),
                        ),
                        SizedBox(width: t.space.md),
                        Expanded(child: Text('${asString(it['name'])} · ${asString(it['unit'])}', style: t.type.label)),
                        Text(tr('{n} orders', {'n': asInt(it['orders'])}), style: t.type.caption),
                      ]),
                    ),
                  ),
                SizedBox(height: t.space.lg),
                Text(tr('Orders'), style: t.type.heading),
                for (final Map<String, dynamic> o in orders)
                  ListTile(
                    contentPadding: EdgeInsets.zero,
                    leading: const Icon(FluentIcons.receipt_24_regular),
                    title: Text('#${asString(o['code'])}'),
                    subtitle: Text(asString(o['area'])),
                    trailing: Text(statusWords(asString(o['status'])), style: t.type.caption),
                  ),
              ]);
            },
          ),
        ),
      ]),
    );
  }
}

// ---------------------------------------------------------------------------------------------------
// Import a product sheet

/// ImportScreen imports products from a pasted sheet: first a check of every row, then the save.
class ImportScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const ImportScreen({super.key});

  @override
  ConsumerState<ImportScreen> createState() => _ImportScreenState();
}

/// _ImportScreenState holds the pasted sheet and the last check.
class _ImportScreenState extends ConsumerState<ImportScreen> {
  /// _sheet is the pasted CSV.
  final TextEditingController _sheet = TextEditingController(text: 'name,brand,unit,price,mrp,stock\n');

  /// _result is the last check or save.
  Map<String, dynamic>? _result;

  /// _checked is true when the shown result is a check of the current text.
  bool _checked = false;

  /// _working is true while sending.
  bool _working = false;

  @override
  void dispose() {
    _sheet.dispose();
    super.dispose();
  }

  /// _send checks (commit false) or saves (commit true) the sheet.
  Future<void> _send({required bool commit}) async {
    setState(() => _working = true);
    try {
      final Map<String, dynamic> out = await ref.read(apiProvider).postForm(
            '/v1/partner/catalog/import?commit=$commit',
            fields: <String, String>{},
            bytes: utf8.encode(_sheet.text),
            filename: 'products.csv',
          );
      setState(() {
        _result = out;
        _checked = !commit;
      });
      if (commit) {
        ref.invalidate(stockListProvider);
        if (mounted) {
          showHlToast(context, tr('Saved. New products wait for HyperLocall to check them.'));
        }
      }
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
    } finally {
      if (mounted) {
        setState(() => _working = false);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final Map<String, dynamic> counts = asMap(_result?['counts']);
    final List<Map<String, dynamic>> rows = asMapList(_result?['rows']);
    return HlPage(
      title: tr('Import products'),
      mascot: MascotPose.bulkOrder,
      onBack: () => goBack(context, 'import'),
      bottom: Row(children: <Widget>[
        Expanded(child: SecondaryButton(key: const ValueKey<String>('import-check'), label: tr('Check'), onPressed: _working ? null : () => _send(commit: false))),
        SizedBox(width: t.space.sm),
        Expanded(
          child: PrimaryPill(
            key: const ValueKey<String>('import-save'),
            label: tr('Save good rows'),
            phase: _working ? ButtonPhase.loading : ButtonPhase.idle,
            disabledReason: tr('Check the sheet first.'),
            onPressed: _working || !_checked ? null : () => _send(commit: true),
          ),
        ),
      ]),
      body: ListView(padding: EdgeInsets.fromLTRB(t.space.lg, t.space.md, t.space.lg, t.space.xxl), children: <Widget>[
        Text(tr('Copy your sheet from Excel or Google Sheets and paste it here. The first row names the columns: name, brand, category, unit, price, mrp, stock, gtin (barcode), sku.'), style: t.type.caption),
        SizedBox(height: t.space.sm),
        TextField(
          key: const ValueKey<String>('import-sheet'),
          controller: _sheet,
          minLines: 8,
          maxLines: 16,
          style: const TextStyle(fontFamily: 'monospace', fontSize: 13),
          onChanged: (_) => setState(() => _checked = false),
          decoration: InputDecoration(border: OutlineInputBorder(borderRadius: BorderRadius.circular(14)), filled: true, fillColor: t.colors.surface),
        ),
        if (_result != null) ...<Widget>[
          SizedBox(height: t.space.md),
          Wrap(spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
            for (final MapEntry<String, dynamic> e in counts.entries) StatusPill(text: '${_rowWords(e.key)}: ${asInt(e.value)}', colour: e.key == 'error' ? t.colors.danger : t.colors.success),
          ]),
          SizedBox(height: t.space.sm),
          for (final Map<String, dynamic> r in rows.where((Map<String, dynamic> r) => asString(r['status']) == 'error').take(50))
            Text(tr('Row {n}: {msg}', {'n': asInt(r['row']), 'msg': asString(r['message'])}), style: t.type.caption.copyWith(color: t.colors.danger)),
        ],
      ]),
    );
  }

  /// _rowWords names a row result.
  static String _rowWords(String s) => switch (s) {
        'ok' => tr('Ready'),
        'matched_existing' => tr('Found in catalogue'),
        'new_proposed' => tr('New product'),
        'error' => tr('Problems'),
        _ => s,
      };
}

// ---------------------------------------------------------------------------------------------------
// Smart lists

/// ListsScreen lists the shop's smart lists and makes new ones.
class ListsScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const ListsScreen({super.key});

  @override
  ConsumerState<ListsScreen> createState() => _ListsScreenState();
}

/// _ListsScreenState reloads after a change.
class _ListsScreenState extends ConsumerState<ListsScreen> {
  /// _load is the list request.
  late Future<List<Map<String, dynamic>>> _load = _fetch();

  /// _fetch reads the lists.
  Future<List<Map<String, dynamic>>> _fetch() => ref.read(apiProvider).getList('/v1/partner/lists', 'lists');

  /// _open opens the editor for a list (null = a new one) and reloads when saved.
  Future<void> _open(Map<String, dynamic>? list) async {
    final bool? saved = await showHlSheet<bool>(context, builder: (BuildContext c) => _ListSheet(list: list));
    if (saved == true) {
      setState(() { _load = _fetch(); });
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return HlPage(
      title: tr('Smart lists'),
      subtitle: tr('Saved product filters for your page and offers'),
      mascot: MascotPose.inventory,
      onBack: () => goBack(context, 'lists'),
      bottom: PrimaryPill(key: const ValueKey<String>('list-new'), label: tr('New list'), onPressed: () => _open(null)),
      body: HlLoaded<List<Map<String, dynamic>>>(
        future: _load,
        onRetry: () => setState(() { _load = _fetch(); }),
        builder: (BuildContext c, List<Map<String, dynamic>> lists) {
          if (lists.isEmpty) {
            return StateMessage(lottieKey: 'all.empty_search', title: tr('No lists yet.'), body: tr('A list keeps itself up to date: "Under ₹99", "New this week", "Low stock".'));
          }
          return ListView(padding: EdgeInsets.fromLTRB(t.space.lg, t.space.md, t.space.lg, t.space.xxl), children: <Widget>[
            for (final Map<String, dynamic> l in lists)
              Padding(
                padding: EdgeInsets.only(bottom: t.space.sm),
                child: HlCard(
                  onTap: asString(l['mode']) == 'visual' ? () => _open(l) : null,
                  child: Row(children: <Widget>[
                    Icon(FluentIcons.filter_24_regular, color: HlBrand.violet),
                    SizedBox(width: t.space.md),
                    Expanded(
                      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                        Text(asString(l['name']), style: t.type.label),
                        Text(tr('{n} products', {'n': asInt(l['last_count'])}), style: t.type.caption),
                        if (asString(l['last_error']).isNotEmpty) Text(asString(l['last_error']), style: t.type.caption.copyWith(color: t.colors.danger)),
                      ]),
                    ),
                    IconButton(
                      tooltip: tr('Delete'),
                      icon: Icon(FluentIcons.delete_24_regular, color: t.colors.danger),
                      onPressed: () async {
                        try {
                          await ref.read(apiProvider).delete('/v1/partner/lists/${Uri.encodeComponent(asString(l['id']))}');
                          setState(() { _load = _fetch(); });
                        } on ApiError catch (e) {
                          if (context.mounted) {
                            showHlToast(context, e.message, error: true);
                          }
                        }
                      },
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

/// listSorts are the sorts a list may use.
const List<String> listSorts = <String>['popular', 'newest', 'discount', 'price_low', 'price_high'];

/// _sortWords names a sort.
String _sortWords(String s) => switch (s) {
      'popular' => tr('Most bought'),
      'newest' => tr('Newest'),
      'discount' => tr('Biggest discount'),
      'price_low' => tr('Price: low to high'),
      'price_high' => tr('Price: high to low'),
      _ => s,
    };

/// _ListSheet makes or changes a visual list: name, price range, discount, stock, new, words, sort,
/// with a live count before saving.
class _ListSheet extends ConsumerStatefulWidget {
  /// Creates the sheet.
  const _ListSheet({required this.list});

  /// list is the list to change, or null for a new one.
  final Map<String, dynamic>? list;

  @override
  ConsumerState<_ListSheet> createState() => _ListSheetState();
}

/// _ListSheetState holds the filters.
class _ListSheetState extends ConsumerState<_ListSheet> {
  /// spec is the list's saved filters.
  late final Map<String, dynamic> _spec = asMap(widget.list?['spec']);

  /// The typed fields.
  late final TextEditingController _name = TextEditingController(text: asString(widget.list?['name'])),
      _priceTo = TextEditingController(text: asInt(_spec['price_to_paise']) > 0 ? '${asInt(_spec['price_to_paise']) ~/ 100}' : ''),
      _discount = TextEditingController(text: asInt(_spec['discount_from_bp']) > 0 ? '${asInt(_spec['discount_from_bp']) ~/ 100}' : ''),
      _newDays = TextEditingController(text: asInt(_spec['new_days']) > 0 ? '${asInt(_spec['new_days'])}' : ''),
      _words = TextEditingController(text: asString(_spec['name_contains']));

  /// _inStock keeps only items in stock.
  late bool _inStock = asBool(_spec['in_stock']);

  /// _sort is the order.
  late String _sort = asString(_spec['sort'], 'popular');

  /// _preview is the last live check.
  Map<String, dynamic>? _preview;

  /// _working is true while checking or saving.
  bool _working = false;

  @override
  void dispose() {
    for (final TextEditingController c in <TextEditingController>[_name, _priceTo, _discount, _newDays, _words]) {
      c.dispose();
    }
    super.dispose();
  }

  /// _body is the list body.
  Map<String, dynamic> _body() {
    final int? priceTo = rupeesToPaise(_priceTo.text);
    final int discount = int.tryParse(_discount.text.trim()) ?? 0, newDays = int.tryParse(_newDays.text.trim()) ?? 0;
    return <String, dynamic>{
      'name': _name.text.trim(),
      'mode': 'visual',
      'spec': <String, dynamic>{
        if (priceTo != null && priceTo > 0) 'price_to_paise': priceTo,
        if (discount > 0) 'discount_from_bp': discount * 100,
        if (newDays > 0) 'new_days': newDays,
        if (_inStock) 'in_stock': true,
        if (_words.text.trim().isNotEmpty) 'name_contains': _words.text.trim(),
        'sort': _sort,
      },
    };
  }

  /// _check runs the filters without saving.
  Future<void> _check() async {
    setState(() => _working = true);
    try {
      final Map<String, dynamic> out = await ref.read(apiProvider).post('/v1/partner/lists/preview', body: _body());
      setState(() => _preview = out);
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
    } finally {
      if (mounted) {
        setState(() => _working = false);
      }
    }
  }

  /// _save stores the list.
  Future<void> _save() async {
    if (_name.text.trim().length < 2) {
      showHlToast(context, tr('Give the list a name.'), error: true);
      return;
    }
    setState(() => _working = true);
    try {
      final String id = asString(widget.list?['id']);
      final Map<String, dynamic> out = id.isEmpty
          ? await ref.read(apiProvider).post('/v1/partner/lists', body: _body())
          : await ref.read(apiProvider).patch('/v1/partner/lists/${Uri.encodeComponent(id)}', body: _body());
      if (asString(out['error']).isNotEmpty) {
        throw ApiError(code: 'bad_spec', message: asString(out['error']), status: 422);
      }
      if (mounted) {
        Navigator.of(context).pop(true);
      }
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
        setState(() => _working = false);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final List<Map<String, dynamic>> products = asMapList(_preview?['products']);
    return SingleChildScrollView(
      child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
        Text(widget.list == null ? tr('New list') : tr('Change list'), style: t.type.heading),
        SizedBox(height: t.space.md),
        TextBox(controller: _name, label: tr('List name'), hint: tr('Under ₹99'), example: tr('Under ₹99'), max: 60),
        TextBox(controller: _priceTo, label: tr('Price up to (₹)'), example: '99', keyboard: const TextInputType.numberWithOptions(decimal: true), max: 8),
        TextBox(controller: _discount, label: tr('At least this % off'), example: '20', keyboard: TextInputType.number, max: 2),
        TextBox(controller: _newDays, label: tr('Added in the last N days'), example: '7', keyboard: TextInputType.number, max: 3),
        TextBox(controller: _words, label: tr('Name has the word'), example: tr('organic'), max: 40),
        SwitchRow(label: tr('Only items in stock'), value: _inStock, onChanged: (bool v) => setState(() => _inStock = v)),
        SizedBox(height: t.space.xs),
        Wrap(spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
          for (final String s in listSorts) HlChip(label: _sortWords(s), selected: _sort == s, onTap: () => setState(() => _sort = s)),
        ]),
        if (_preview != null) ...<Widget>[
          SizedBox(height: t.space.md),
          if (asString(_preview!['error']).isNotEmpty)
            Text(asString(_preview!['error']), style: t.type.caption.copyWith(color: t.colors.danger))
          else ...<Widget>[
            Text(tr('{n} products match', {'n': asInt(_preview!['count'])}), style: t.type.label),
            for (final Map<String, dynamic> p in products.take(5)) Text('· ${asString(p['name'])} — ${formatRupees(asInt(p['price_paise']))}', style: t.type.caption),
          ],
        ],
        SizedBox(height: t.space.md),
        Row(children: <Widget>[
          Expanded(child: SecondaryButton(label: tr('Check'), onPressed: _working ? null : _check)),
          SizedBox(width: t.space.sm),
          Expanded(child: PrimaryPill(label: tr('Save'), phase: _working ? ButtonPhase.loading : ButtonPhase.idle, onPressed: _working ? null : _save)),
        ]),
      ]),
    );
  }
}

// ---------------------------------------------------------------------------------------------------
// Product tags

/// editProductTags lets the shop set its tags on a product ("organic", "local", "gift").
Future<void> editProductTags(BuildContext context, WidgetRef ref, {required String productId, List<String> current = const <String>[]}) async {
  final List<String>? saved = await showHlSheet<List<String>>(context, builder: (BuildContext c) => _TagSheet(productId: productId, current: current));
  if (saved != null && context.mounted) {
    showHlToast(context, tr('Tags saved.'));
  }
}

/// _TagSheet searches the tags the shop may use and saves the chosen ones.
class _TagSheet extends ConsumerStatefulWidget {
  /// Creates the sheet.
  const _TagSheet({required this.productId, required this.current});

  /// productId is the product; current are its tags now.
  final String productId;

  /// current are the product's tags now.
  final List<String> current;

  @override
  ConsumerState<_TagSheet> createState() => _TagSheetState();
}

/// _TagSheetState holds the search and the picks.
class _TagSheetState extends ConsumerState<_TagSheet> {
  /// _q is the typed search.
  final TextEditingController _q = TextEditingController();

  /// _picked are the chosen tag slugs.
  late final Set<String> _picked = widget.current.toSet();

  /// _load is the tag search.
  late Future<Map<String, dynamic>> _load = _fetch();

  /// _fetch searches the tags.
  Future<Map<String, dynamic>> _fetch() => ref.read(apiProvider).get('/v1/partner/tags', query: <String, Object?>{if (_q.text.trim().isNotEmpty) 'q': _q.text.trim()});

  @override
  void dispose() {
    _q.dispose();
    super.dispose();
  }

  /// _save stores the picks.
  Future<void> _save() async {
    try {
      final Map<String, dynamic> out = await ref.read(apiProvider).put('/v1/partner/products/${Uri.encodeComponent(widget.productId)}/tags', body: <String, dynamic>{'tags': _picked.toList()});
      if (mounted) {
        Navigator.of(context).pop(asStrings(out['tags']));
      }
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return SizedBox(
      height: MediaQuery.sizeOf(context).height * 0.65,
      child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
        Text(tr('Tags'), style: t.type.heading),
        Text(tr('Tags help customers find your product ("organic", "local", "gift").'), style: t.type.caption),
        SizedBox(height: t.space.sm),
        TextBox(controller: _q, label: tr('Search tags'), onChanged: (_) => setState(() { _load = _fetch(); })),
        Expanded(
          child: FutureBuilder<Map<String, dynamic>>(
            future: _load,
            builder: (BuildContext c, AsyncSnapshot<Map<String, dynamic>> s) {
              if (!s.hasData) {
                return const Center(child: MascotLoading());
              }
              final List<Map<String, dynamic>> tags = asMapList(s.data!['tags']);
              final int max = asInt(s.data!['max_per_product'], 10);
              return SingleChildScrollView(
                child: Wrap(spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
                  for (final Map<String, dynamic> tag in tags)
                    HlChip(
                      label: asString(tag['label'], asString(tag['label_en'])),
                      selected: _picked.contains(asString(tag['slug'])),
                      onTap: () => setState(() {
                        final String slug = asString(tag['slug']);
                        if (!_picked.remove(slug) && _picked.length < max) {
                          _picked.add(slug);
                        }
                      }),
                    ),
                ]),
              );
            },
          ),
        ),
        SizedBox(height: t.space.sm),
        PrimaryPill(label: tr('Save tags'), onPressed: _save),
      ]),
    );
  }
}
