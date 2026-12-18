// Stock and the counter: the stock list (all · running low · out · expiring soon) with adjustments
// (a count, wastage, expiry or a return — wastage and expiry can only take stock away), and a quick
// counter sale. The phone shows a running figure for the customer; the server records its own
// price and says when it differs. The tab also opens the shop's products and prices, promotions,
// purchase orders and stock counts.

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import '../router.dart';
import '../shell.dart';
import '../state.dart';

/// stockFilters are the list filters and their words ('' is everything).
List<(String, String)> get stockFilters => <(String, String)>[('', tr('All')), ('low', tr('Running low')), ('out', tr('Out of stock')), ('expiring', tr('Expiring soon'))];

/// adjustReasons are the server's adjustment reasons with their words.
Map<String, String> get adjustReasons =>
    <String, String>{'manual': tr('Counted'), 'wastage': tr('Damaged / wasted'), 'expired': tr('Expired'), 'return': tr('Customer return')};

/// StockScreen is the Stock tab.
class StockScreen extends ConsumerStatefulWidget {
  /// Creates the tab.
  const StockScreen({super.key});

  @override
  ConsumerState<StockScreen> createState() => _StockScreenState();
}

/// _StockScreenState holds the filter and the search.
class _StockScreenState extends ConsumerState<StockScreen> {
  /// _filter is the chosen filter.
  String _filter = '';

  /// _query narrows the list by name.
  String _query = '';

  /// _load is the stock request.
  late Future<List<Map<String, dynamic>>> _load = _fetch();

  /// _fetch reads the stock with the current filter.
  Future<List<Map<String, dynamic>>> _fetch() =>
      ref.read(apiProvider).getList('/v1/partner/stock', 'stock', query: <String, Object?>{if (_filter.isNotEmpty) 'filter': _filter});

  /// _adjust opens the adjustment sheet for one row.
  Future<void> _adjust(Map<String, dynamic> row) async {
    final bool? changed = await showHlSheet<bool>(context, builder: (BuildContext c) => _AdjustSheet(row: row));
    if (changed == true) {
      setState(() { _load = _fetch(); });
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return Scaffold(
      body: RefreshIndicator(
        onRefresh: () async {
          setState(() { _load = _fetch(); });
          await _load;
        },
        child: ListView(padding: EdgeInsets.only(bottom: dockClearance(context)), children: <Widget>[
          HlTabHeader(title: tr('Stock'), subtitle: tr('Products, prices and counts'), mascot: MascotPose.inventory),
          Padding(
            padding: EdgeInsets.fromLTRB(t.space.lg, t.space.lg, t.space.lg, 0),
            child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          SizedBox(height: t.space.md),
          Wrap(spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
            HlChip(key: const ValueKey<String>('go-product-new'), label: tr('Add product'), icon: FluentIcons.add_24_regular, selected: false, onTap: () => context.push('/products/new')),
            HlChip(key: const ValueKey<String>('go-products'), label: tr('Prices'), icon: FluentIcons.tag_24_regular, selected: false, onTap: () => context.push('/products')),
            HlChip(key: const ValueKey<String>('go-promotions'), label: tr('Promotions'), icon: FluentIcons.megaphone_24_regular, selected: false, onTap: () => context.push('/promotions')),
            HlChip(key: const ValueKey<String>('go-purchase-orders'), label: tr('Purchase orders'), icon: FluentIcons.vehicle_truck_profile_24_regular, selected: false, onTap: () => context.push('/purchase-orders')),
            HlChip(key: const ValueKey<String>('go-stock-check'), label: tr('Quick check'), icon: FluentIcons.checkmark_circle_24_regular, selected: false, onTap: () => context.push('/stock-check')),
            HlChip(key: const ValueKey<String>('go-picklist'), label: tr('Morning picklist'), icon: FluentIcons.weather_sunny_24_regular, selected: false, onTap: () => context.push('/picklist')),
            HlChip(key: const ValueKey<String>('go-import'), label: tr('Import sheet'), icon: FluentIcons.table_24_regular, selected: false, onTap: () => context.push('/import')),
            HlChip(key: const ValueKey<String>('go-stock-count'), label: tr('Stock count'), icon: FluentIcons.clipboard_task_list_ltr_24_regular, selected: false, onTap: () => context.push('/stock-count')),
          ]),
          SizedBox(height: t.space.md),
          HlSearchBar(hint: tr('Find a product'), onChanged: (String q) => setState(() => _query = q.trim().toLowerCase())),
          SizedBox(height: t.space.sm),
          Wrap(spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
            for (final (String key, String words) in stockFilters)
              HlChip(label: words, selected: _filter == key, onTap: () => setState(() {
                    _filter = key;
                    _load = _fetch();
                  })),
          ]),
          SizedBox(height: t.space.md),
          HlLoaded<List<Map<String, dynamic>>>(
            future: _load,
            onRetry: () => setState(() { _load = _fetch(); }),
            builder: (BuildContext c, List<Map<String, dynamic>> all) {
              final List<Map<String, dynamic>> rows = _query.isEmpty ? all : all.where((Map<String, dynamic> r) => asString(r['name']).toLowerCase().contains(_query)).toList();
              if (rows.isEmpty) {
                return StateMessage(lottieKey: 'all.empty_search', title: tr('Nothing matches.'));
              }
              return Column(children: <Widget>[for (final Map<String, dynamic> r in rows) _StockRow(row: r, onTap: () => _adjust(r))]);
            },
          ),
        ]),
          ),
        ]),
      ),
    );
  }
}

/// _StockRow is one product's stock.
class _StockRow extends StatelessWidget {
  /// Creates the row.
  const _StockRow({required this.row, required this.onTap});

  /// row is the server's stock row.
  final Map<String, dynamic> row;

  /// onTap opens the adjustment.
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final int free = asInt(row['free']);
    final bool low = free > 0 && free <= asInt(row['low_stock_at']);
    final Color level = free <= 0 ? t.colors.danger : (low ? t.colors.warning : t.colors.success);
    return Padding(
      padding: EdgeInsets.only(bottom: t.space.sm),
      child: HlCard(
        onTap: onTap,
        semanticLabel: tr('{name}, {n} free', {'name': asString(row['name']), 'n': free}),
        child: Row(children: <Widget>[
          Expanded(
            child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
              Text(asString(row['name']), maxLines: 2, overflow: TextOverflow.ellipsis, style: t.type.label),
              Text('${asString(row['unit'])} · ${formatRupees(asInt(row['price_paise']))}'
                  '${asString(row['next_expiry']).isEmpty ? '' : ' · ${tr('expires {d}', {'d': asString(row['next_expiry'])})}'}', style: t.type.caption),
              if (asInt(row['held']) > 0) Text(tr('{n} held for orders', {'n': asInt(row['held'])}), style: t.type.caption),
            ]),
          ),
          Column(crossAxisAlignment: CrossAxisAlignment.end, children: <Widget>[
            Text('$free', style: t.type.title.copyWith(color: level)),
            Text(tr('of {n}', {'n': asInt(row['on_hand'])}), style: t.type.caption),
          ]),
        ]),
      ),
    );
  }
}

/// _AdjustSheet changes one product's stock. Returns true when saved.
class _AdjustSheet extends ConsumerStatefulWidget {
  /// Creates the sheet.
  const _AdjustSheet({required this.row});

  /// row is the stock row.
  final Map<String, dynamic> row;

  @override
  ConsumerState<_AdjustSheet> createState() => _AdjustSheetState();
}

/// _AdjustSheetState holds the change.
class _AdjustSheetState extends ConsumerState<_AdjustSheet> {
  /// _delta is the change (+ adds, − removes).
  int _delta = 0;

  /// _reason is the chosen reason.
  String _reason = 'manual';

  /// _saving is true while saving.
  bool _saving = false;

  /// _save sends the adjustment.
  Future<void> _save() async {
    setState(() => _saving = true);
    try {
      await ref.read(apiProvider).post('/v1/partner/stock/${Uri.encodeComponent(asString(widget.row['offer_id']))}/adjust',
          body: <String, dynamic>{'delta': _delta, 'reason': _reason, 'note': ''});
      if (mounted) {
        Navigator.of(context).pop(true);
      }
    } on ApiError catch (e) {
      if (mounted) {
        setState(() => _saving = false);
        showHlToast(context, e.message, error: true);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final bool onlyDown = _reason == 'wastage' || _reason == 'expired';
    final String? problem = _delta == 0 ? tr('Change the count first') : (onlyDown && _delta > 0 ? tr('Wastage and expiry can only remove stock') : null);
    return Padding(
      padding: EdgeInsets.all(t.space.xl),
      child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
        Text(asString(widget.row['name']), style: t.type.title),
        Text(tr('Now {n} on hand', {'n': asInt(widget.row['on_hand'])}), style: t.type.caption),
        SizedBox(height: t.space.lg),
        Wrap(spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
          for (final MapEntry<String, String> r in adjustReasons.entries) HlChip(label: r.value, selected: _reason == r.key, onTap: () => setState(() => _reason = r.key)),
        ]),
        SizedBox(height: t.space.lg),
        Row(mainAxisAlignment: MainAxisAlignment.center, children: <Widget>[
          HlIconButton(icon: FluentIcons.subtract_24_regular, label: tr('One less'), onPressed: () => setState(() => _delta--)),
          SizedBox(width: 96, child: Text(_delta > 0 ? '+$_delta' : '$_delta', textAlign: TextAlign.center, style: t.type.bigNumber)),
          HlIconButton(icon: FluentIcons.add_24_regular, label: tr('One more'), onPressed: () => setState(() => _delta++)),
        ]),
        SizedBox(height: t.space.xl),
        PrimaryPill(label: tr('Save'), phase: _saving ? ButtonPhase.loading : ButtonPhase.idle, disabledReason: problem, onPressed: problem != null || _saving ? null : _save),
      ]),
    );
  }
}

/// SaleScreen records a counter sale: pick products, choose how the customer paid, send.
class SaleScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const SaleScreen({super.key});

  @override
  ConsumerState<SaleScreen> createState() => _SaleScreenState();
}

/// _SaleScreenState holds the sale.
class _SaleScreenState extends ConsumerState<SaleScreen> {
  /// _stock is the products the store can sell.
  late Future<List<Map<String, dynamic>>> _stock = _fetchStock();

  /// _fetchStock reads the products the store can sell.
  Future<List<Map<String, dynamic>>> _fetchStock() => ref.read(apiProvider).getList('/v1/partner/stock', 'stock');

  /// _qty is the quantity per offer id.
  final Map<String, int> _qty = <String, int>{};

  /// _rows remembers each chosen row (for the running figure).
  final Map<String, Map<String, dynamic>> _rows = <String, Map<String, dynamic>>{};

  /// _method is cash, upi or card.
  String _method = 'cash';

  /// _query narrows the product list.
  final TextEditingController _query = TextEditingController();

  /// _saleId is this sale's own id (a resend never records it twice).
  String _saleId = newId();

  /// _sending is true while the sale is sent.
  bool _sending = false;

  @override
  void dispose() {
    _query.dispose();
    super.dispose();
  }

  /// _figure is the running figure shown to the customer (the server keeps its own price).
  int get _figure => _qty.entries.fold(0, (int n, MapEntry<String, int> e) => n + asInt(_rows[e.key]?['price_paise']) * e.value);

  /// _send records the sale and shows the server's total.
  Future<void> _send() async {
    setState(() => _sending = true);
    try {
      final Map<String, dynamic> out = await ref.read(apiProvider).post('/v1/partner/pos/sales', body: <String, dynamic>{
        'sales': <Map<String, dynamic>>[
          <String, dynamic>{
            'client_sale_id': _saleId,
            'sold_at': DateTime.now().toUtc().toIso8601String(),
            'payment_method': _method,
            'discount_bp': 0,
            'was_offline': false,
            'client_total_paise': _figure,
            'lines': <Map<String, dynamic>>[
              for (final MapEntry<String, int> e in _qty.entries) <String, dynamic>{'offer_id': e.key, 'qty': e.value},
            ],
          },
        ],
      });
      final Map<String, dynamic> r = asMapList(out['results']).firstOrNull ?? <String, dynamic>{};
      if (!mounted) {
        return;
      }
      if (asString(r['status']) == 'refused') {
        showHlToast(context, asString(r['error'], tr('The sale was not recorded.')), error: true);
        return;
      }
      ref.invalidate(posDayProvider);
      final bool changed = asBool(r['price_changed']);
      showHlToast(context, changed ? tr('Sale recorded: {total} (price updated from the shelf price).', {'total': formatRupees(asInt(r['total_paise']))}) : tr('Sale recorded: {total}.', {'total': formatRupees(asInt(r['total_paise']))}));
      setState(() {
        _qty.clear();
        _rows.clear();
        _saleId = newId();
      });
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
    } finally {
      if (mounted) {
        setState(() => _sending = false);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final int items = _qty.values.fold(0, (int n, int q) => n + q);
    return HlPage(
      title: tr('Counter sale'),
      onBack: () => goBack(context, 'sale'),
      bottom: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
        SegmentTabs(labels: <String>[tr('Cash'), tr('UPI'), tr('Card')], index: <String>['cash', 'upi', 'card'].indexOf(_method), onChanged: (int i) => setState(() => _method = <String>['cash', 'upi', 'card'][i])),
        SizedBox(height: t.space.sm),
        PrimaryPill(
          label: items == 0 ? tr('Record sale') : tr('Record sale · {n} items · {total}', {'n': items, 'total': formatRupees(_figure)}),
          phase: _sending ? ButtonPhase.loading : ButtonPhase.idle,
          disabledReason: items == 0 ? tr('Add products first') : null,
          onPressed: items == 0 || _sending ? null : _send,
        ),
      ]),
      body: HlLoaded<List<Map<String, dynamic>>>(
        future: _stock,
        onRetry: () => setState(() { _stock = _fetchStock(); }),
        builder: (BuildContext c, List<Map<String, dynamic>> all) {
          final String q = _query.text.trim().toLowerCase();
          final List<Map<String, dynamic>> rows = all.where((Map<String, dynamic> r) => asInt(r['free']) > 0 && (q.isEmpty || asString(r['name']).toLowerCase().contains(q))).toList();
          return ListView(padding: EdgeInsets.fromLTRB(t.space.lg, 0, t.space.lg, t.space.xl), children: <Widget>[
            HlSearchBar(hint: tr('Find a product'), controller: _query, onChanged: (_) => setState(() {})),
            SizedBox(height: t.space.md),
            for (final Map<String, dynamic> r in rows)
              Padding(
                padding: EdgeInsets.only(bottom: t.space.sm),
                child: HlCard(
                  child: Row(children: <Widget>[
                    Expanded(
                      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                        Text(asString(r['name']), maxLines: 2, overflow: TextOverflow.ellipsis, style: t.type.label),
                        Text('${asString(r['unit'])} · ${formatRupees(asInt(r['price_paise']))} · ${tr('{n} free', {'n': asInt(r['free'])})}', style: t.type.caption),
                      ]),
                    ),
                    SizedBox(
                      width: 112,
                      child: AddStepper(
                        qty: _qty[asString(r['offer_id'])] ?? 0,
                        maxQty: asInt(r['free']),
                        compact: true,
                        productName: asString(r['name']),
                        onChanged: (int n) => setState(() {
                          final String id = asString(r['offer_id']);
                          if (n <= 0) {
                            _qty.remove(id);
                            _rows.remove(id);
                          } else {
                            _qty[id] = n;
                            _rows[id] = r;
                          }
                        }),
                      ),
                    ),
                  ]),
                ),
              ),
            if (rows.isEmpty) StateMessage(lottieKey: 'all.empty_search', title: tr('No products in stock match.')),
          ]);
        },
      ),
    );
  }
}
