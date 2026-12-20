// Grow: everything that brings a shop more orders, in one place. The week's report (orders, money in,
// best sellers), what people nearby searched for and could not find, festival campaigns the shop may
// join, HyperLocall deals to opt into, the shop's own ads, its store page, smart lists and the owner's
// approvals. Joining, opting in and starting ads spend the shop's money, so the owner approves each
// with a code (screens/consent.dart).

import 'dart:math' as math;

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import '../router.dart';
import '../state.dart';
import '../ui.dart';
import 'consent.dart';

/// GrowScreen is the Grow hub.
class GrowScreen extends ConsumerStatefulWidget {
  /// Creates the hub.
  const GrowScreen({super.key});

  @override
  ConsumerState<GrowScreen> createState() => _GrowScreenState();
}

/// _GrowScreenState loads the report and the missed searches.
class _GrowScreenState extends ConsumerState<GrowScreen> {
  /// _week is the weekly report request.
  late Future<Map<String, dynamic>> _week = ref.read(apiProvider).get('/v1/partner/reports/weekly');

  /// _missed is the missed searches request.
  late Future<List<Map<String, dynamic>>> _missed = ref.read(apiProvider).getList('/v1/partner/insights/missed', 'missed');

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final Map<String, dynamic> me = ref.watch(meProvider).value ?? <String, dynamic>{};
    return HlPage(
      title: tr('Grow your shop'),
      subtitle: tr('Reports, campaigns, deals and ads'),
      mascot: MascotPose.salesAnalytics,
      onBack: () => goBack(context, 'grow'),
      body: RefreshIndicator(
        onRefresh: () async {
          setState(() {
            _week = ref.read(apiProvider).get('/v1/partner/reports/weekly');
            _missed = ref.read(apiProvider).getList('/v1/partner/insights/missed', 'missed');
          });
          await _week;
        },
        child: ListView(padding: EdgeInsets.fromLTRB(t.space.lg, t.space.md, t.space.lg, t.space.xxl), children: <Widget>[
          FutureBuilder<Map<String, dynamic>>(
            future: _week,
            builder: (BuildContext c, AsyncSnapshot<Map<String, dynamic>> s) {
              if (s.hasError) {
                return HlErrorMessage(error: s.error!, onRetry: () => setState(() { _week = ref.read(apiProvider).get('/v1/partner/reports/weekly'); }));
              }
              if (!s.hasData) {
                return const SkeletonBox(height: 220);
              }
              return WeekCard(report: s.data!);
            },
          ),
          SizedBox(height: t.space.lg),
          GridView(
            shrinkWrap: true,
            physics: const NeverScrollableScrollPhysics(),
            gridDelegate: SliverGridDelegateWithFixedCrossAxisCount(
              crossAxisCount: 3,
              mainAxisSpacing: t.space.sm,
              crossAxisSpacing: t.space.sm,
              mainAxisExtent: 118 * MediaQuery.textScalerOf(context).scale(1).clamp(1.0, 1.5),
            ),
            children: <Widget>[
              _GrowTile(key: const ValueKey<String>('grow-campaigns'), pose: MascotPose.festiveSale, label: tr('Festival campaigns'), onTap: () => context.push('/campaigns')),
              _GrowTile(key: const ValueKey<String>('grow-deals'), pose: MascotPose.offersCoupons, label: tr('HyperLocall deals'), onTap: () => context.push('/deals')),
              _GrowTile(key: const ValueKey<String>('grow-ads'), pose: MascotPose.bestDeals, label: tr('Ads'), onTap: () => context.push('/ads')),
              _GrowTile(key: const ValueKey<String>('grow-store-page'), pose: MascotPose.storeOpen, label: tr('Store page'), onTap: () => context.push('/store-page')),
              _GrowTile(key: const ValueKey<String>('grow-promotions'), pose: MascotPose.promoApplied, label: tr('Shop discounts'), onTap: () => context.push('/promotions')),
              _GrowTile(key: const ValueKey<String>('grow-lists'), pose: MascotPose.inventory, label: tr('Smart lists'), onTap: () => context.push('/lists')),
              if (isOwner(me)) _GrowTile(key: const ValueKey<String>('grow-consents'), pose: MascotPose.kycVerified, label: tr('Owner approvals'), onTap: () => context.push('/consents')),
            ],
          ),
          SizedBox(height: t.space.xl),
          Text(tr('People nearby looked for'), style: t.type.heading),
          Text(tr('Searches in your area this week that found nothing. Add what you can sell.'), style: t.type.caption),
          SizedBox(height: t.space.sm),
          FutureBuilder<List<Map<String, dynamic>>>(
            future: _missed,
            builder: (BuildContext c, AsyncSnapshot<List<Map<String, dynamic>>> s) {
              if (s.hasError) {
                return Text(errorText(s.error!), style: t.type.caption);
              }
              if (!s.hasData) {
                return const SkeletonBox(height: 120);
              }
              final List<Map<String, dynamic>> list = s.data!;
              if (list.isEmpty) {
                return HlCard(child: Text(tr('Nothing missed this week. Customers found what they wanted.'), style: t.type.body));
              }
              return Column(children: <Widget>[
                for (final Map<String, dynamic> m in list.take(10))
                  Padding(
                    padding: EdgeInsets.only(bottom: t.space.sm),
                    child: HlCard(
                      child: Row(children: <Widget>[
                        Icon(FluentIcons.search_24_regular, color: t.colors.link),
                        SizedBox(width: t.space.md),
                        Expanded(
                          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                            Text('"${asString(m['term'])}"', style: t.type.label),
                            Text(
                              asString(m['product_name']).isEmpty
                                  ? tr('{n} searches', {'n': asInt(m['searches'])})
                                  : tr('{n} searches · try {name}', {'n': asInt(m['searches']), 'name': asString(m['product_name'])}),
                              style: t.type.caption,
                            ),
                          ]),
                        ),
                        if (asBool(m['already_listed']))
                          StatusPill(text: tr('You sell it'), colour: t.colors.success)
                        else
                          SecondaryButton(compact: true, label: tr('Add'), onPressed: () => context.push('/products/new')),
                      ]),
                    ),
                  ),
              ]);
            },
          ),
        ]),
      ),
    );
  }
}

/// _GrowTile is one square tool tile with its mascot pose.
class _GrowTile extends StatelessWidget {
  /// Creates the tile.
  const _GrowTile({super.key, required this.pose, required this.label, required this.onTap});

  /// pose, label and onTap are the tile's picture, words and action.
  final String pose, label;

  /// onTap opens the tool.
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return Pressable(
      onTap: onTap,
      semanticLabel: label,
      child: Container(
        padding: const EdgeInsets.fromLTRB(6, 8, 6, 8),
        decoration: BoxDecoration(color: HlBrand.lavender, borderRadius: BorderRadius.circular(18), border: Border.all(color: HlBrand.lavenderLine)),
        child: Column(children: <Widget>[
          Expanded(child: MascotView(pose: pose, size: 64)),
          Text(label, maxLines: 2, textAlign: TextAlign.center, overflow: TextOverflow.ellipsis, style: t.type.caption.copyWith(color: HlBrand.indigo, fontWeight: FontWeight.w800, height: 1.15)),
        ]),
      ),
    );
  }
}

/// WeekCard is the week's report: orders, money in by way of payment, cancellations, a bar a day and
/// the best sellers.
class WeekCard extends StatelessWidget {
  /// Creates the card.
  const WeekCard({super.key, required this.report});

  /// report is GET /v1/partner/reports/weekly.
  final Map<String, dynamic> report;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final Map<String, dynamic> total = asMap(report['total']);
    final List<Map<String, dynamic>> days = asMapList(report['days']);
    final List<Map<String, dynamic>> top = asMapList(report['top_items']);
    final int peak = days.fold(1, (int m, Map<String, dynamic> d) => math.max(m, asInt(d['orders'])));
    return Container(
      padding: EdgeInsets.all(t.space.lg),
      decoration: BoxDecoration(
        gradient: const LinearGradient(begin: Alignment.topLeft, end: Alignment.bottomRight, colors: <Color>[Color(0xFFF1ECFF), Color(0xFFE6F9F3)]),
        borderRadius: BorderRadius.circular(22),
      ),
      child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
        Text(tr('This week'), style: t.type.heading.copyWith(color: HlBrand.indigo)),
        SizedBox(height: t.space.sm),
        Row(children: <Widget>[
          _Figure(label: tr('Orders'), value: '${asInt(total['orders'])}'),
          _Figure(label: tr('UPI'), value: formatRupees(asInt(total['upi_paise']))),
          _Figure(label: tr('Cash'), value: formatRupees(asInt(total['cash_paise']))),
          _Figure(label: tr('Cancelled'), value: '${asInt(total['cancelled'])}'),
        ]),
        if (days.isNotEmpty) ...<Widget>[
          SizedBox(height: t.space.md),
          SizedBox(
            height: 92,
            child: Row(crossAxisAlignment: CrossAxisAlignment.end, children: <Widget>[
              for (final Map<String, dynamic> d in days)
                Expanded(
                  child: Semantics(
                    label: tr('{day}: {n} orders', {'day': _dayName(asString(d['date'])), 'n': asInt(d['orders'])}),
                    child: Column(mainAxisAlignment: MainAxisAlignment.end, children: <Widget>[
                      Text('${asInt(d['orders'])}', style: t.type.caption.copyWith(fontWeight: FontWeight.w800, color: HlBrand.indigo)),
                      const SizedBox(height: 2),
                      Container(
                        height: 4 + 56 * asInt(d['orders']) / peak,
                        margin: const EdgeInsets.symmetric(horizontal: 5),
                        decoration: BoxDecoration(gradient: const LinearGradient(begin: Alignment.bottomCenter, end: Alignment.topCenter, colors: HlBrand.cta), borderRadius: BorderRadius.circular(6)),
                      ),
                      const SizedBox(height: 4),
                      Text(_dayName(asString(d['date'])), style: t.type.caption),
                    ]),
                  ),
                ),
            ]),
          ),
        ],
        if (top.isNotEmpty) ...<Widget>[
          SizedBox(height: t.space.md),
          Text(tr('Best sellers'), style: t.type.label.copyWith(color: HlBrand.indigo)),
          for (final Map<String, dynamic> it in top.take(5))
            Padding(
              padding: const EdgeInsets.only(top: 4),
              child: Row(children: <Widget>[
                Expanded(child: Text(asString(it['name']), maxLines: 1, overflow: TextOverflow.ellipsis, style: t.type.body)),
                Text('×${asInt(it['qty'])}  ', style: t.type.caption),
                Text(formatRupees(asInt(it['sales_paise'])), style: t.type.label),
              ]),
            ),
        ],
      ]),
    );
  }

  /// _dayName is a short day name for a YYYY-MM-DD date.
  static String _dayName(String date) {
    final DateTime? d = DateTime.tryParse(date);
    if (d == null) {
      return '';
    }
    return <String>[tr('Mon'), tr('Tue'), tr('Wed'), tr('Thu'), tr('Fri'), tr('Sat'), tr('Sun')][d.weekday - 1];
  }
}

/// _Figure is one number with its label.
class _Figure extends StatelessWidget {
  /// Creates the figure.
  const _Figure({required this.label, required this.value});

  /// label and value are the words and the number.
  final String label, value;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return Expanded(
      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
        FittedBox(fit: BoxFit.scaleDown, child: Text(value, style: t.type.title.copyWith(color: HlBrand.indigo, fontWeight: FontWeight.w900))),
        Text(label, style: t.type.caption),
      ]),
    );
  }
}

// ---------------------------------------------------------------------------------------------------
// Festival campaigns

/// campaignsProvider lists the open campaigns that fit the shop.
final FutureProvider<List<Map<String, dynamic>>> campaignsProvider =
    FutureProvider<List<Map<String, dynamic>>>((Ref ref) => ref.watch(apiProvider).getList('/v1/partner/campaigns', 'campaigns'));

/// CampaignsScreen lists the festival campaigns the shop may join.
class CampaignsScreen extends ConsumerWidget {
  /// Creates the page.
  const CampaignsScreen({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final HlThemeData t = context.hl;
    final AsyncValue<List<Map<String, dynamic>>> list = ref.watch(campaignsProvider);
    return HlPage(
      title: tr('Festival campaigns'),
      mascot: MascotPose.festiveSale,
      onBack: () => goBack(context, 'campaigns'),
      body: list.when(
        loading: () => const Center(child: MascotLoading()),
        error: (Object e, _) => HlErrorMessage(error: e, onRetry: () => ref.invalidate(campaignsProvider)),
        data: (List<Map<String, dynamic>> l) {
          if (l.isEmpty) {
            return StateMessage(lottieKey: 'all.empty_search', title: tr('No campaigns open now.'), body: tr('When HyperLocall runs a festival sale in your area, you can join it here.'));
          }
          return ListView(padding: EdgeInsets.fromLTRB(t.space.lg, t.space.md, t.space.lg, t.space.xxl), children: <Widget>[
            for (final Map<String, dynamic> c in l)
              Padding(padding: EdgeInsets.only(bottom: t.space.md), child: CampaignCard(campaign: c, onTap: () => context.push('/campaigns/${asString(c['id'])}'))),
          ]);
        },
      ),
    );
  }
}

/// CampaignCard is one campaign: name, dates, shelves and how many items the shop has in it.
class CampaignCard extends StatelessWidget {
  /// Creates the card.
  const CampaignCard({super.key, required this.campaign, required this.onTap});

  /// campaign is one open campaign.
  final Map<String, dynamic> campaign;

  /// onTap opens it.
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final int joined = asInt(campaign['joined_items']);
    return Pressable(
      onTap: onTap,
      semanticLabel: asString(campaign['name']),
      child: Container(
        padding: EdgeInsets.all(t.space.lg),
        decoration: BoxDecoration(gradient: const LinearGradient(colors: HlBrand.flash), borderRadius: BorderRadius.circular(22)),
        child: Row(children: <Widget>[
          Expanded(
            child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
              Text(asString(campaign['name']), style: t.type.heading.copyWith(color: Colors.white)),
              const SizedBox(height: 2),
              Text(tr('{from} to {to}', {'from': whenText(campaign['starts_at']), 'to': whenText(campaign['ends_at'])}), style: t.type.caption.copyWith(color: Colors.white70)),
              const SizedBox(height: 8),
              Container(
                padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 4),
                decoration: BoxDecoration(color: Colors.white.withValues(alpha: 0.2), borderRadius: BorderRadius.circular(20)),
                child: Text(joined > 0 ? tr('{n} of your items in it', {'n': joined}) : tr('Join with your items'), style: t.type.caption.copyWith(color: Colors.white, fontWeight: FontWeight.w800)),
              ),
            ]),
          ),
          const MascotView(pose: MascotPose.festiveSale, size: 76),
        ]),
      ),
    );
  }
}

/// CampaignScreen shows one campaign's shelves with the shop's items that fit, lets the owner pick
/// items and festival prices, and shows how the shop's items did.
class CampaignScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const CampaignScreen({super.key, required this.campaignId});

  /// campaignId is the campaign.
  final String campaignId;

  @override
  ConsumerState<CampaignScreen> createState() => _CampaignScreenState();
}

/// _CampaignScreenState holds the picks: offer id → festival price (paise) for the chosen shelf.
class _CampaignScreenState extends ConsumerState<CampaignScreen> {
  /// _fit is the shelves request.
  late Future<Map<String, dynamic>> _fit = _fetch();

  /// _report is the results request.
  late final Future<Map<String, dynamic>> _report = ref.read(apiProvider).get('/v1/partner/campaigns/${Uri.encodeComponent(widget.campaignId)}/report');

  /// _shelf is the chosen shelf key.
  String _shelf = '';

  /// _picked maps a chosen offer to its festival price.
  final Map<String, int> _picked = <String, int>{};

  /// _working is true while joining.
  bool _working = false;

  /// _fetch reads the shelves.
  Future<Map<String, dynamic>> _fetch() => ref.read(apiProvider).get('/v1/partner/campaigns/${Uri.encodeComponent(widget.campaignId)}/fit');

  /// _join asks the owner's approval and joins with the picks.
  Future<void> _join() async {
    final String? token = await ownerConsent(context, ref, action: 'campaign_join', subjectId: widget.campaignId);
    if (token == null || !mounted) {
      return;
    }
    setState(() => _working = true);
    try {
      final Map<String, dynamic> out = await ref.read(apiProvider).post('/v1/partner/campaigns/${Uri.encodeComponent(widget.campaignId)}/join',
          headers: <String, String>{consentHeader: token},
          body: <String, dynamic>{
            'shelf': _shelf,
            'items': <Map<String, dynamic>>[
              for (final MapEntry<String, int> e in _picked.entries) <String, dynamic>{'offer_id': e.key, 'price_paise': e.value, 'cap_units': 0},
            ],
            'combos': <Map<String, dynamic>>[],
          });
      ref.invalidate(campaignsProvider);
      if (mounted) {
        showHlToast(context, asString(out['note']).isNotEmpty ? asString(out['note']) : tr('Joined. HyperLocall checks your prices before the sale starts.'));
        setState(() {
          _picked.clear();
          _fit = _fetch();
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
      title: tr('Campaign'),
      mascot: MascotPose.festiveSale,
      onBack: () => goBack(context, 'campaign'),
      bottom: _picked.isEmpty
          ? null
          : PrimaryPill(
              key: const ValueKey<String>('campaign-join'),
              label: tr('Join with {n} items', {'n': _picked.length}),
              phase: _working ? ButtonPhase.loading : ButtonPhase.idle,
              onPressed: _working ? null : _join,
            ),
      body: HlLoaded<Map<String, dynamic>>(
        future: _fit,
        onRetry: () => setState(() { _fit = _fetch(); }),
        builder: (BuildContext c, Map<String, dynamic> fit) {
          final Map<String, dynamic> camp = asMap(fit['campaign']);
          final List<Map<String, dynamic>> shelves = asMapList(fit['shelves']);
          if (_shelf.isEmpty && shelves.isNotEmpty) {
            _shelf = asString(asMap(shelves.first['shelf'])['key']);
          }
          final Map<String, dynamic> current = shelves.firstWhere((Map<String, dynamic> s) => asString(asMap(s['shelf'])['key']) == _shelf, orElse: () => <String, dynamic>{});
          final Map<String, dynamic> shelf = asMap(current['shelf']);
          final List<Map<String, dynamic>> items = asMapList(current['items']);
          return ListView(padding: EdgeInsets.fromLTRB(t.space.lg, t.space.md, t.space.lg, t.space.xxl), children: <Widget>[
            CampaignCard(campaign: camp, onTap: () {}),
            SizedBox(height: t.space.md),
            FutureBuilder<Map<String, dynamic>>(
              future: _report,
              builder: (BuildContext c, AsyncSnapshot<Map<String, dynamic>> s) {
                final Map<String, dynamic> r = s.data ?? <String, dynamic>{};
                if (asInt(r['items']) == 0) {
                  return const SizedBox.shrink();
                }
                return HlCard(
                  child: Row(children: <Widget>[
                    _Figure(label: tr('Views'), value: '${asInt(r['views'])}'),
                    _Figure(label: tr('Adds'), value: '${asInt(r['adds'])}'),
                    _Figure(label: tr('Orders'), value: '${asInt(r['orders'])}'),
                    _Figure(label: tr('Sales'), value: formatRupees(asInt(r['revenue_paise']))),
                  ]),
                );
              },
            ),
            SizedBox(height: t.space.md),
            if (shelves.isEmpty)
              StateMessage(lottieKey: 'all.empty_search', title: tr('None of your items fit yet.'), body: tr('Add products in the campaign\'s categories to join.'))
            else ...<Widget>[
              Wrap(spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
                for (final Map<String, dynamic> s in shelves)
                  HlChip(
                    label: asString(asMap(s['shelf'])['title']),
                    selected: asString(asMap(s['shelf'])['key']) == _shelf,
                    onTap: () => setState(() {
                      _shelf = asString(asMap(s['shelf'])['key']);
                      _picked.clear();
                    }),
                  ),
              ]),
              if (asInt(shelf['min_discount_bp']) > 0)
                Padding(
                  padding: EdgeInsets.only(top: t.space.sm),
                  child: Text(tr('Festival price must be at least {pct}% below MRP.', {'pct': asInt(shelf['min_discount_bp']) ~/ 100}), style: t.type.caption),
                ),
              SizedBox(height: t.space.sm),
              for (final Map<String, dynamic> it in items)
                Padding(
                  padding: EdgeInsets.only(bottom: t.space.sm),
                  child: _FitRow(
                    item: it,
                    price: _picked[asString(it['offer_id'])],
                    onChanged: (int? p) => setState(() {
                      if (p == null) {
                        _picked.remove(asString(it['offer_id']));
                      } else {
                        _picked[asString(it['offer_id'])] = p;
                      }
                    }),
                  ),
                ),
            ],
          ]);
        },
      ),
    );
  }
}

/// _FitRow is one item that fits a shelf: tick it to join, with the suggested festival price.
class _FitRow extends StatelessWidget {
  /// Creates the row.
  const _FitRow({required this.item, required this.price, required this.onChanged});

  /// item is a fit item.
  final Map<String, dynamic> item;

  /// price is the chosen festival price, or null when not picked.
  final int? price;

  /// onChanged picks (with a price) or drops (null) the item.
  final ValueChanged<int?> onChanged;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final int suggested = asInt(item['suggested_paise']) > 0 ? asInt(item['suggested_paise']) : asInt(item['price_paise']);
    final bool on = price != null;
    return HlCard(
      onTap: () => onChanged(on ? null : suggested),
      child: Row(children: <Widget>[
        Icon(on ? FluentIcons.checkbox_checked_24_filled : FluentIcons.checkbox_unchecked_24_regular, color: on ? HlBrand.violet : t.colors.muted),
        SizedBox(width: t.space.md),
        Expanded(
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
            Text(asString(item['name']), maxLines: 2, overflow: TextOverflow.ellipsis, style: t.type.label),
            Text(tr('Now {price} · MRP {mrp} · {n} in stock', {'price': formatRupees(asInt(item['price_paise'])), 'mrp': formatRupees(asInt(item['mrp_paise'])), 'n': asInt(item['stock'])}), style: t.type.caption),
          ]),
        ),
        if (on)
          Pressable(
            semanticLabel: tr('Change festival price'),
            onTap: () async {
              final int? p = await askRupees(context, title: tr('Festival price'), initial: price!);
              if (p != null) {
                onChanged(p);
              }
            },
            child: Container(
              padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 6),
              decoration: BoxDecoration(color: HlBrand.saveTint, borderRadius: BorderRadius.circular(12)),
              child: Text(formatRupees(price!), style: t.type.label.copyWith(color: HlBrand.saveGreen)),
            ),
          ),
      ]),
    );
  }
}

/// askRupees asks for an amount in rupees and returns paise, or null when cancelled.
Future<int?> askRupees(BuildContext context, {required String title, int initial = 0}) {
  final TextEditingController c = TextEditingController(text: initial > 0 ? (initial % 100 == 0 ? '${initial ~/ 100}' : (initial / 100).toStringAsFixed(2)) : '');
  return showHlSheet<int>(
    context,
    builder: (BuildContext ctx) {
      final HlThemeData t = ctx.hl;
      return Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
        Text(title, style: t.type.heading),
        SizedBox(height: t.space.md),
        TextBox(controller: c, label: tr('Amount (₹)'), example: '500', keyboard: const TextInputType.numberWithOptions(decimal: true), max: 10),
        SizedBox(height: t.space.md),
        PrimaryPill(
          label: tr('Save'),
          onPressed: () {
            final int? p = rupeesToPaise(c.text);
            if (p == null || p <= 0) {
              showHlToast(ctx, tr('Type an amount, like 120 or 99.50.'), error: true);
              return;
            }
            Navigator.of(ctx).pop(p);
          },
        ),
      ]);
    },
  );
}

// ---------------------------------------------------------------------------------------------------
// HyperLocall deals (platform and brand promotions the shop may opt into)

/// DealsScreen lists HyperLocall and brand deals the shop may join, and the shop's own promotions.
class DealsScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const DealsScreen({super.key});

  @override
  ConsumerState<DealsScreen> createState() => _DealsScreenState();
}

/// _DealsScreenState reloads after a join or leave.
class _DealsScreenState extends ConsumerState<DealsScreen> {
  /// _load is the list request.
  late Future<Map<String, dynamic>> _load = _fetch();

  /// _fetch reads the deals.
  Future<Map<String, dynamic>> _fetch() => ref.read(apiProvider).get('/v1/partner/promotions');

  /// _toggle joins or leaves a deal after the owner approves.
  Future<void> _toggle(Map<String, dynamic> promo, bool join) async {
    final String id = asString(promo['id']);
    final String? token = await ownerConsent(context, ref, action: 'promotion_opt_in', subjectId: id);
    if (token == null || !mounted) {
      return;
    }
    final String path = '/v1/partner/promotions/${Uri.encodeComponent(id)}/opt-in';
    try {
      if (join) {
        await ref.read(apiProvider).post(path, headers: <String, String>{consentHeader: token});
      } else {
        await ref.read(apiProvider).delete(path, headers: <String, String>{consentHeader: token});
      }
      if (mounted) {
        showHlToast(context, join ? tr('You are in this deal.') : tr('You left this deal.'));
        setState(() { _load = _fetch(); });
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
    return HlPage(
      title: tr('HyperLocall deals'),
      mascot: MascotPose.offersCoupons,
      onBack: () => goBack(context, 'deals'),
      body: HlLoaded<Map<String, dynamic>>(
        future: _load,
        onRetry: () => setState(() { _load = _fetch(); }),
        builder: (BuildContext c, Map<String, dynamic> d) {
          final List<Map<String, dynamic>> joinable = asMapList(d['joinable']);
          final List<Map<String, dynamic>> mine = asMapList(d['promotions']);
          return ListView(padding: EdgeInsets.fromLTRB(t.space.lg, t.space.md, t.space.lg, t.space.xxl), children: <Widget>[
            const ShopPaidOffers(),
            SizedBox(height: t.space.lg),
            Text(tr('Deals you can join'), style: t.type.heading),
            Text(tr('HyperLocall or a brand shares the discount cost with you. You may leave any time.'), style: t.type.caption),
            SizedBox(height: t.space.sm),
            if (joinable.isEmpty) HlCard(child: Text(tr('No deals open for your shop right now.'), style: t.type.body)),
            for (final Map<String, dynamic> j in joinable)
              Padding(
                padding: EdgeInsets.only(bottom: t.space.sm),
                child: _DealCard(promo: asMap(j['promotion']), joined: asBool(j['opted_in']), onToggle: (bool v) => _toggle(asMap(j['promotion']), v)),
              ),
            SizedBox(height: t.space.lg),
            Text(tr('Your promotions'), style: t.type.heading),
            SizedBox(height: t.space.sm),
            if (mine.isEmpty) HlCard(child: Text(tr('None yet. Start a shop discount from Shop discounts.'), style: t.type.body)),
            for (final Map<String, dynamic> p in mine)
              Padding(padding: EdgeInsets.only(bottom: t.space.sm), child: _DealCard(promo: p, joined: true, onToggle: null)),
          ]);
        },
      ),
    );
  }
}

/// promoValueWords describes a promotion's discount.
String promoValueWords(Map<String, dynamic> p) {
  final Map<String, dynamic> rule = asMap(p['rule']);
  return switch (asString(p['kind'])) {
    'percent' => tr('{pct}% off', {'pct': asInt(p['value_bp']) ~/ 100}),
    'flat' => tr('{amount} off', {'amount': formatRupees(asInt(p['value_paise']))}),
    'clearance' => tr('{pct}% off items expiring soon', {'pct': asInt(p['value_bp']) ~/ 100}),
    'bogo' => tr('Buy {buy} get {get}', {'buy': asInt(rule['buy'], 1), 'get': asInt(rule['get'], 1)}),
    'bundle_price' => tr('{n} for {price}', {'n': asInt(rule['bundle_qty']), 'price': formatRupees(asInt(rule['bundle_paise']))}),
    'price_drop' => tr('Now {price}', {'price': formatRupees(asInt(rule['price_paise']))}),
    'cart_tier' => tr('Off on carts above {min}', {'min': formatRupees(asInt(rule['min_cart_paise']))}),
    'free_gift' => tr('Free gift above {min}', {'min': formatRupees(asInt(rule['min_cart_paise']))}),
    _ => asString(p['kind']),
  };
}

/// _DealCard is one deal with its join switch.
class _DealCard extends StatelessWidget {
  /// Creates the card.
  const _DealCard({required this.promo, required this.joined, required this.onToggle});

  /// promo is the promotion.
  final Map<String, dynamic> promo;

  /// joined says the shop is in it.
  final bool joined;

  /// onToggle joins (true) or leaves (false); null hides the switch.
  final ValueChanged<bool>? onToggle;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final int shopShare = asInt(promo['funder_store_bp']);
    return HlCard(
      child: Row(children: <Widget>[
        Container(
          width: 52,
          height: 52,
          alignment: Alignment.center,
          decoration: BoxDecoration(color: HlBrand.saveTint, borderRadius: BorderRadius.circular(14)),
          child: Icon(FluentIcons.tag_24_filled, color: HlBrand.saveGreen),
        ),
        SizedBox(width: t.space.md),
        Expanded(
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
            Text(asString(promo['title_en'], asString(promo['title'])), maxLines: 2, overflow: TextOverflow.ellipsis, style: t.type.label),
            Text('${promoValueWords(promo)} · ${tr('{from} to {to}', {'from': whenText(promo['starts_at']), 'to': whenText(promo['ends_at'])})}', style: t.type.caption),
            if (onToggle != null && shopShare > 0) Text(tr('You pay {pct}% of the discount', {'pct': shopShare ~/ 100}), style: t.type.caption.copyWith(color: t.colors.warning)),
            if (onToggle == null) Text(promotionStatusWords(asString(promo['status'])), style: t.type.caption.copyWith(color: t.colors.link)),
          ]),
        ),
        if (onToggle != null) Switch(value: joined, onChanged: (bool v) => onToggle!(v)),
      ]),
    );
  }
}

/// promotionStatusWords names a promotion's state.
String promotionStatusWords(String s) => switch (s) {
      'draft' => tr('Draft'),
      'pending' || 'proposed' => tr('Waiting for HyperLocall'),
      'approved' || 'active' => tr('Running'),
      'rejected' => tr('Not approved'),
      'paused' => tr('Paused'),
      'ended' || 'stopped' => tr('Ended'),
      _ => s,
    };

// ---------------------------------------------------------------------------------------------------
// Ads

/// adProductWords names an ad kind.
String adProductWords(String p) => switch (p) {
      'sponsored_product' => tr('Sponsored product'),
      'keyword' => tr('Search words'),
      'store_boost' => tr('Store boost'),
      'basket_suggestion' => tr('Cart suggestion'),
      _ => p,
    };

/// AdsScreen lists the shop's ads and starts new ones.
class AdsScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const AdsScreen({super.key});

  @override
  ConsumerState<AdsScreen> createState() => _AdsScreenState();
}

/// _AdsScreenState reloads after a change.
class _AdsScreenState extends ConsumerState<AdsScreen> {
  /// _load is the list request.
  late Future<List<Map<String, dynamic>>> _load = _fetch();

  /// _fetch reads the ads.
  Future<List<Map<String, dynamic>>> _fetch() => ref.read(apiProvider).getList('/v1/partner/ads/campaigns', 'campaigns');

  /// _reload reads the ads again.
  void _reload() => setState(() { _load = _fetch(); });

  /// _status pauses, ends or sends (with the owner's approval) one ad.
  Future<void> _status(Map<String, dynamic> ad, String status) async {
    final String id = asString(ad['id']);
    String? token;
    if (status == 'proposed') {
      token = await ownerConsent(context, ref, action: 'ads_campaign', subjectId: id);
      if (token == null) {
        return;
      }
    }
    try {
      await ref.read(apiProvider).patch('/v1/partner/ads/campaigns/${Uri.encodeComponent(id)}',
          body: <String, dynamic>{'status': status}, headers: <String, String>{consentHeader: ?token});
      _reload();
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
    }
  }

  /// _addProduct adds one of the shop's products to an ad.
  Future<void> _addProduct(Map<String, dynamic> ad) async {
    final Map<String, dynamic>? product = await pickShopProduct(context, ref);
    if (product == null || !mounted) {
      return;
    }
    try {
      await ref.read(apiProvider).post('/v1/partner/ads/campaigns/${Uri.encodeComponent(asString(ad['id']))}/creatives',
          body: <String, dynamic>{'kind': 'product', 'product_id': asString(product['product_id'])});
      if (mounted) {
        showHlToast(context, tr('Added. HyperLocall checks it before it shows.'));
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
    return HlPage(
      title: tr('Ads'),
      mascot: MascotPose.bestDeals,
      onBack: () => goBack(context, 'ads'),
      bottom: PrimaryPill(
        key: const ValueKey<String>('ad-new'),
        label: tr('New ad'),
        onPressed: () async {
          final bool? made = await showHlSheet<bool>(context, builder: (BuildContext c) => const _AdSheet());
          if (made == true) {
            _reload();
          }
        },
      ),
      body: HlLoaded<List<Map<String, dynamic>>>(
        future: _load,
        onRetry: _reload,
        builder: (BuildContext c, List<Map<String, dynamic>> list) {
          if (list.isEmpty) {
            return StateMessage(lottieKey: 'all.empty_search', title: tr('No ads yet.'), body: tr('Put your products on top of search and home. Paid from your prepaid tokens.'));
          }
          return ListView(padding: EdgeInsets.fromLTRB(t.space.lg, t.space.md, t.space.lg, t.space.xxl), children: <Widget>[
            for (final Map<String, dynamic> ad in list)
              Padding(
                padding: EdgeInsets.only(bottom: t.space.sm),
                child: HlCard(
                  child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
                    Row(children: <Widget>[
                      Expanded(child: Text(asString(ad['name']), style: t.type.label)),
                      StatusPill(text: promotionStatusWords(asString(ad['status'])), colour: asString(ad['status']) == 'approved' ? t.colors.success : t.colors.link),
                    ]),
                    Text(
                      '${adProductWords(asString(ad['product']))} · ${asString(ad['billing']) == 'cpc' ? tr('{bid} a click', {'bid': formatRupees(asInt(ad['bid_paise']))}) : tr('{bid} a day', {'bid': formatRupees(asInt(ad['bid_paise']))})}',
                      style: t.type.caption,
                    ),
                    Text(tr('Spent {spent} of {budget}', {'spent': formatRupees(asInt(ad['spent_paise'])), 'budget': formatRupees(asInt(ad['budget_paise']))}), style: t.type.caption),
                    if (asString(ad['status_note']).isNotEmpty) Text(asString(ad['status_note']), style: t.type.caption.copyWith(color: t.colors.warning)),
                    SizedBox(height: t.space.sm),
                    Wrap(spacing: t.space.sm, runSpacing: t.space.sm, alignment: WrapAlignment.end, children: <Widget>[
                      if (<String>{'sponsored_product', 'basket_suggestion'}.contains(asString(ad['product'])) && asString(ad['status']) != 'ended')
                        SecondaryButton(compact: true, label: tr('Add product'), icon: FluentIcons.add_24_regular, onPressed: () => _addProduct(ad)),
                      if (<String>{'draft', 'paused'}.contains(asString(ad['status'])))
                        SecondaryButton(compact: true, label: asString(ad['status']) == 'draft' ? tr('Send') : tr('Resume'), onPressed: () => _status(ad, 'proposed')),
                      if (asString(ad['status']) == 'approved') SecondaryButton(compact: true, label: tr('Pause'), onPressed: () => _status(ad, 'paused')),
                      if (asString(ad['status']) != 'ended') SecondaryButton(compact: true, danger: true, label: tr('End'), onPressed: () => _status(ad, 'ended')),
                    ]),
                  ]),
                ),
              ),
          ]);
        },
      ),
    );
  }
}

/// _AdSheet makes an ad: kind, name, price, budget, days and (for search words) the words.
class _AdSheet extends ConsumerStatefulWidget {
  /// Creates the sheet.
  const _AdSheet();

  @override
  ConsumerState<_AdSheet> createState() => _AdSheetState();
}

/// _AdSheetState holds the form.
class _AdSheetState extends ConsumerState<_AdSheet> {
  /// The typed fields.
  final TextEditingController _name = TextEditingController(), _bid = TextEditingController(), _budget = TextEditingController(), _cap = TextEditingController(), _days = TextEditingController(text: '7'), _words = TextEditingController();

  /// _product is the ad kind.
  String _product = 'sponsored_product';

  /// _working is true while saving.
  bool _working = false;

  @override
  void dispose() {
    for (final TextEditingController c in <TextEditingController>[_name, _bid, _budget, _cap, _days, _words]) {
      c.dispose();
    }
    super.dispose();
  }

  /// _save makes the ad: a draft, or sent for review with the owner's approval.
  Future<void> _save({required bool send}) async {
    final int? bid = rupeesToPaise(_bid.text), budget = rupeesToPaise(_budget.text.isEmpty ? '0' : _budget.text), cap = rupeesToPaise(_cap.text.isEmpty ? '0' : _cap.text);
    final int days = int.tryParse(_days.text.trim()) ?? 0;
    if (_name.text.trim().length < 2 || bid == null || bid <= 0 || days < 1 || days > 92) {
      showHlToast(context, tr('Give a name, a price and 1 to 92 days.'), error: true);
      return;
    }
    String? token;
    if (send) {
      token = await ownerConsent(context, ref, action: 'ads_campaign');
      if (token == null) {
        return;
      }
    }
    setState(() => _working = true);
    final DateTime start = DateTime.now().toUtc();
    try {
      await ref.read(apiProvider).post('/v1/partner/ads/campaigns', headers: <String, String>{consentHeader: ?token}, body: <String, dynamic>{
        'id': '',
        'name': _name.text.trim(),
        'advertiser_kind': 'store',
        'product': _product,
        'billing': <String>{'sponsored_product', 'basket_suggestion'}.contains(_product) ? 'cpc' : 'daily',
        'bid_paise': bid,
        'budget_paise': budget ?? 0,
        'daily_cap_paise': cap ?? 0,
        'spent_paise': 0,
        'city_ids': <int>[],
        'service_keys': <String>[],
        'category_ids': <int>[],
        'tag_slugs': <String>[],
        'keywords': _product == 'keyword' ? _words.text.split(',').map((String w) => w.trim()).where((String w) => w.isNotEmpty).toList() : <String>[],
        'starts_at': start.toIso8601String(),
        'ends_at': start.add(Duration(days: days)).toIso8601String(),
        'status': '',
        'status_note': '',
        'draft': !send,
      });
      if (mounted) {
        showHlToast(context, send ? tr('Sent. HyperLocall checks it before it runs.') : tr('Saved as a draft.'));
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
    final bool cpc = <String>{'sponsored_product', 'basket_suggestion'}.contains(_product);
    return SingleChildScrollView(
      child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
        Text(tr('New ad'), style: t.type.heading),
        SizedBox(height: t.space.md),
        Wrap(spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
          for (final String p in <String>['sponsored_product', 'keyword', 'store_boost', 'basket_suggestion'])
            HlChip(label: adProductWords(p), selected: _product == p, onTap: () => setState(() => _product = p)),
        ]),
        SizedBox(height: t.space.sm),
        Text(
          switch (_product) {
            'sponsored_product' => tr('Your products show first in lists. You pay for each tap.'),
            'keyword' => tr('Your shop shows when people search these words. A fixed price a day.'),
            'store_boost' => tr('Your shop shows higher in "Stores near you". A fixed price a day.'),
            _ => tr('Your products are suggested in the cart. You pay for each tap.'),
          },
          style: t.type.caption,
        ),
        SizedBox(height: t.space.md),
        TextBox(controller: _name, label: tr('Ad name'), example: tr('Diwali sweets offer'), note: tr('Only you see this name.'), max: 60),
        TextBox(controller: _bid, label: cpc ? tr('Price a tap (₹)') : tr('Price a day (₹)'), example: cpc ? '2' : '50', note: cpc ? tr('You pay HyperLocall this each time a customer taps your ad.') : tr('You pay HyperLocall this for each day your ad runs.'), keyboard: const TextInputType.numberWithOptions(decimal: true), max: 10),
        TextBox(controller: _budget, label: tr('Total budget (₹, blank = no limit)'), example: '500', note: tr('The most you pay HyperLocall for this ad in all.'), keyboard: const TextInputType.numberWithOptions(decimal: true), max: 10),
        TextBox(controller: _cap, label: tr('Most a day (₹, blank = no limit)'), example: '100', note: tr('The most you pay HyperLocall for this ad in one day.'), keyboard: const TextInputType.numberWithOptions(decimal: true), max: 10),
        TextBox(controller: _days, label: tr('How many days'), example: '7', keyboard: TextInputType.number, max: 2),
        if (_product == 'keyword') TextBox(controller: _words, label: tr('Search words, with commas'), hint: tr('atta, rice, dal'), example: tr('atta, rice, dal'), note: tr('Your ad shows when customers search these words. Put a comma between words.'), max: 400),
        SizedBox(height: t.space.md),
        Row(children: <Widget>[
          Expanded(child: SecondaryButton(label: tr('Save draft'), onPressed: _working ? null : () => _save(send: false))),
          SizedBox(width: t.space.sm),
          Expanded(child: PrimaryPill(label: tr('Send'), phase: _working ? ButtonPhase.loading : ButtonPhase.idle, onPressed: _working ? null : () => _save(send: true))),
        ]),
      ]),
    );
  }
}

/// pickShopProduct lets the shop choose one of its own products (searchable); returns the stock row.
Future<Map<String, dynamic>?> pickShopProduct(BuildContext context, WidgetRef ref) {
  return showHlSheet<Map<String, dynamic>>(context, builder: (BuildContext c) => const _ProductPicker());
}

/// _ProductPicker is the searchable list of the shop's products.
class _ProductPicker extends ConsumerStatefulWidget {
  /// Creates the picker.
  const _ProductPicker();

  @override
  ConsumerState<_ProductPicker> createState() => _ProductPickerState();
}

/// _ProductPickerState filters the list as the person types.
class _ProductPickerState extends ConsumerState<_ProductPicker> {
  /// _load is the stock list.
  late final Future<List<Map<String, dynamic>>> _load = ref.read(apiProvider).getList('/v1/partner/stock', 'stock');

  /// _q is the typed filter.
  final TextEditingController _q = TextEditingController();

  @override
  void dispose() {
    _q.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return SizedBox(
      height: MediaQuery.sizeOf(context).height * 0.7,
      child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
        Text(tr('Pick a product'), style: t.type.heading),
        SizedBox(height: t.space.sm),
        TextBox(controller: _q, label: tr('Search your products'), onChanged: (_) => setState(() {})),
        Expanded(
          child: FutureBuilder<List<Map<String, dynamic>>>(
            future: _load,
            builder: (BuildContext c, AsyncSnapshot<List<Map<String, dynamic>>> s) {
              if (!s.hasData) {
                return const Center(child: MascotLoading());
              }
              final String q = _q.text.trim().toLowerCase();
              final List<Map<String, dynamic>> list = s.data!.where((Map<String, dynamic> r) => q.isEmpty || asString(r['name']).toLowerCase().contains(q)).take(60).toList();
              return ListView(children: <Widget>[
                for (final Map<String, dynamic> r in list)
                  ListTile(
                    title: Text(asString(r['name']), maxLines: 1, overflow: TextOverflow.ellipsis),
                    subtitle: Text('${asString(r['unit'])} · ${formatRupees(asInt(r['price_paise']))}'),
                    onTap: () => Navigator.of(context).pop(r),
                  ),
              ]);
            },
          ),
        ),
      ]),
    );
  }
}

/// ShopPaidOffers are the offers that cost the shop money: its own free delivery (the shop pays the
/// rider the delivery fee at pickup) and HyperLocall coupons the shop pays for, which work on this
/// shop only after the owner joins. Turning either on needs the owner's code.
class ShopPaidOffers extends ConsumerStatefulWidget {
  /// Creates the section.
  const ShopPaidOffers({super.key});

  @override
  ConsumerState<ShopPaidOffers> createState() => _ShopPaidOffersState();
}

/// _ShopPaidOffersState loads both and runs the changes.
class _ShopPaidOffersState extends ConsumerState<ShopPaidOffers> {
  /// _load is the free delivery and the coupons.
  late Future<List<Map<String, dynamic>>> _load = _fetch();

  /// _busy is true while a change runs.
  bool _busy = false;

  /// _choices are the free delivery amounts offered (0 = off).
  static const List<int> _choices = <int>[0, 19900, 29900, 49900, 99900];

  /// _fetch reads the shop's free delivery and the coupons it may join.
  Future<List<Map<String, dynamic>>> _fetch() async {
    final HlApi api = ref.read(apiProvider);
    return <Map<String, dynamic>>[await api.get('/v1/partner/free-delivery'), await api.get('/v1/partner/coupons')];
  }

  /// _run sends one change (asking the owner's code when [consentAction] is set) and reloads.
  Future<void> _run(Future<void> Function(HlApi api, Map<String, String> headers) call, String done, {String? consentAction, String subject = ''}) async {
    final Map<String, String> headers = <String, String>{};
    if (consentAction != null) {
      final String? token = await ownerConsent(context, ref, action: consentAction, subjectId: subject);
      if (token == null || !mounted) {
        return;
      }
      headers[consentHeader] = token;
    }
    setState(() => _busy = true);
    try {
      await call(ref.read(apiProvider), headers);
      if (mounted) {
        showHlToast(context, done);
        setState(() => _load = _fetch());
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
    return HlLoaded<List<Map<String, dynamic>>>(
      future: _load,
      onRetry: () => setState(() => _load = _fetch()),
      builder: (BuildContext c, List<Map<String, dynamic>> d) {
        final int above = asInt(d[0]['above_paise']);
        final List<Map<String, dynamic>> coupons = asMapList(d[1]['coupons']);
        return Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          Text(tr('Free delivery from your shop'), style: t.type.heading),
          Text(tr('Customers pay no delivery fee above this amount. You pay the rider the delivery fee at pickup.'), style: t.type.caption),
          SizedBox(height: t.space.sm),
          Wrap(spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
            for (final int a in _choices)
              HlChip(
                label: a == 0 ? tr('Off') : tr('Above {amount}', {'amount': formatRupees(a)}),
                selected: above == a,
                onTap: _busy || above == a
                    ? null
                    : () => _run((HlApi api, Map<String, String> h) => api.put('/v1/partner/free-delivery', body: <String, dynamic>{'above_paise': a}, headers: h),
                        a == 0 ? tr('Free delivery is off.') : tr('Free delivery is on.'),
                        consentAction: a == 0 ? null : 'free_delivery'),
              ),
          ]),
          SizedBox(height: t.space.lg),
          Text(tr('HyperLocall coupons you pay for'), style: t.type.heading),
          Text(tr('A coupon works in your shop only after you join it. Your share of the discount comes off your bill.'), style: t.type.caption),
          SizedBox(height: t.space.sm),
          if (coupons.isEmpty) HlCard(child: Text(tr('No coupons to join right now.'), style: t.type.body)),
          for (final Map<String, dynamic> cp in coupons)
            Padding(
              padding: EdgeInsets.only(bottom: t.space.sm),
              child: HlCard(
                child: Row(children: <Widget>[
                  Expanded(
                    child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                      Text('${asString(cp['code'])} · ${asString(cp['title'])}', style: t.type.label),
                      Text(tr('You pay {pct}% of it', {'pct': asInt(cp['shop_share_bp']) ~/ 100}), style: t.type.caption),
                    ]),
                  ),
                  SecondaryButton(
                    compact: true,
                    label: asBool(cp['joined']) ? tr('Leave') : tr('Join'),
                    onPressed: _busy
                        ? null
                        : () {
                            final String id = asString(cp['id']);
                            final String path = '/v1/partner/coupons/${Uri.encodeComponent(id)}/join';
                            if (asBool(cp['joined'])) {
                              _run((HlApi api, Map<String, String> h) => api.delete(path), tr('You left this coupon.'));
                            } else {
                              _run((HlApi api, Map<String, String> h) => api.post(path, headers: h), tr('You joined this coupon.'),
                                  consentAction: 'coupon_opt_in', subject: id);
                            }
                          },
                  ),
                ]),
              ),
            ),
        ]);
      },
    );
  }
}
