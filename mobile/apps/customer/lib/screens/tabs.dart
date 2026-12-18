// The bottom bar's own tabs besides Home and Categories: Chat (order chats with the store and rider,
// and help tickets) and Offers (listed coupons, the Studio's offers banner and live deals). Both
// open under the shared gradient top (TabTop), the same sky-blue-to-violet as Home.

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import '../state.dart';
import '../ui/common.dart';
import '../ui/sdui_scope.dart';

/// TabTop is a tab's gradient top: its title, a line under it and the mascot on the right, with a
/// curved bottom edge. [child], when given, sits inside it under the title (the Offers pass card).
class TabTop extends StatelessWidget {
  /// Creates the top.
  const TabTop({super.key, required this.title, this.subtitle = '', required this.pose, this.child});

  /// title is the tab's name.
  final String title;

  /// subtitle is the line under it.
  final String subtitle;

  /// pose is the mascot pose on the right.
  final String pose;

  /// child sits under the title.
  final Widget? child;

  @override
  Widget build(BuildContext context) {
    final double top = MediaQuery.paddingOf(context).top;
    return Container(
      padding: EdgeInsets.fromLTRB(18, top + 10, 12, 16),
      decoration: const BoxDecoration(
        gradient: LinearGradient(begin: Alignment.topLeft, end: Alignment.bottomRight, colors: HlBrand.header),
        borderRadius: BorderRadius.vertical(bottom: Radius.circular(28)),
      ),
      child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
        Row(children: <Widget>[
          Expanded(
            child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
              Semantics(
                header: true,
                child: Text(title, style: const TextStyle(color: Colors.white, fontSize: 24, fontWeight: FontWeight.w900, letterSpacing: -0.5, height: 1.1)),
              ),
              if (subtitle.isNotEmpty)
                Padding(
                  padding: const EdgeInsets.only(top: 4),
                  child: Text(subtitle, style: TextStyle(color: Colors.white.withValues(alpha: 0.88), fontSize: 13)),
                ),
            ]),
          ),
          MascotView(pose: pose, size: 64, motion: MascotMotion.popIn),
        ]),
        if (child != null) ...<Widget>[const SizedBox(height: 12), child!],
      ]),
    );
  }
}

/// _Box is a white rounded card with a hairline border.
class _Box extends StatelessWidget {
  const _Box({required this.child, this.onTap});
  final Widget child;
  final VoidCallback? onTap;

  @override
  Widget build(BuildContext context) {
    final HlColors c = context.hl.colors;
    final Widget box = Container(
      padding: const EdgeInsets.all(14),
      decoration: BoxDecoration(color: c.surface, borderRadius: BorderRadius.circular(18), border: Border.all(color: c.hairline)),
      child: child,
    );
    return onTap == null ? box : Pressable(onTap: onTap, child: box);
  }
}

/// _Heading is a section's title.
class _Heading extends StatelessWidget {
  const _Heading(this.text);
  final String text;

  @override
  Widget build(BuildContext context) => Padding(
        padding: const EdgeInsets.fromLTRB(2, 20, 2, 10),
        child: Text(text, style: TextStyle(color: context.hl.colors.ink, fontSize: 18, fontWeight: FontWeight.w900, letterSpacing: -0.3)),
      );
}

// ── Chat ─────────────────────────────────────────────────────────────────────────────────────────

/// _liveStatuses are the order states in which the store or rider can still be reached.
const Set<String> _liveStatuses = <String>{'placed', 'accepted', 'packing', 'ready', 'assigned', 'picked_up', 'arriving'};

/// ChatTabScreen lists the chats the customer has: one per order on its way (with the store and
/// rider; numbers are never shared) and the help tickets, with a button to start a new one.
class ChatTabScreen extends ConsumerStatefulWidget {
  /// Creates the tab.
  const ChatTabScreen({super.key});

  @override
  ConsumerState<ChatTabScreen> createState() => _ChatTabScreenState();
}

class _ChatTabScreenState extends ConsumerState<ChatTabScreen> {
  late Future<List<Map<String, dynamic>>> _tickets = _fetchTickets();

  Future<List<Map<String, dynamic>>> _fetchTickets() async {
    final HlServices s = ref.read(servicesProvider);
    if (!s.signedIn) {
      return <Map<String, dynamic>>[];
    }
    return asMapList((await s.api.get('/v1/support/tickets'))['tickets']);
  }

  Future<void> _refresh() async {
    ref.invalidate(myOrdersProvider);
    setState(() => _tickets = _fetchTickets());
    await _tickets;
  }

  void _openChat(String orderId) {
    showHlSheet<void>(
      context,
      builder: (BuildContext c) => OrderChatSheet(
        api: ref.read(apiProvider),
        orderId: orderId,
        me: 'customer',
        quickReplies: <String>[tr('I am at the gate'), tr('Please call on arrival'), tr('Leave with security')],
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final HlColors c = context.hl.colors;
    final List<Map<String, dynamic>> live =
        (ref.watch(myOrdersProvider).value ?? const <Map<String, dynamic>>[]).where((Map<String, dynamic> o) => _liveStatuses.contains(asString(o['status']))).toList();
    return Scaffold(
      backgroundColor: c.canvas,
      body: RefreshIndicator(
        onRefresh: _refresh,
        child: ListView(padding: EdgeInsets.zero, children: <Widget>[
          TabTop(title: tr('Chat'), subtitle: tr('Talk to your store, your rider or our help team'), pose: MascotPose.customerSupport),
          Padding(
            padding: const EdgeInsets.fromLTRB(16, 4, 16, 140),
            child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
              _Heading(tr('Orders on the way')),
              if (live.isEmpty)
                _Box(
                  child: Row(children: <Widget>[
                    const MascotView(pose: MascotPose.scooterRide, size: 56, motion: MascotMotion.still),
                    const SizedBox(width: 12),
                    Expanded(child: Text(tr('When an order is on its way, you can chat with the store and the rider here.'), style: TextStyle(color: c.muted, fontSize: 13, height: 1.35))),
                  ]),
                )
              else
                for (final Map<String, dynamic> o in live)
                  Padding(
                    padding: const EdgeInsets.only(bottom: 10),
                    child: _Box(
                      onTap: () => _openChat(asString(o['id'])),
                      child: Row(children: <Widget>[
                        Container(
                          width: 44,
                          height: 44,
                          decoration: const BoxDecoration(shape: BoxShape.circle, gradient: LinearGradient(colors: HlBrand.header)),
                          child: const Icon(FluentIcons.chat_24_filled, color: Colors.white, size: 22),
                        ),
                        const SizedBox(width: 12),
                        Expanded(
                          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                            Text(asString(o['store_name']), maxLines: 1, overflow: TextOverflow.ellipsis, style: TextStyle(color: c.ink, fontSize: 15, fontWeight: FontWeight.w800)),
                            Text('${asString(o['code'])} · ${statusWords(asString(o['status']))}', style: TextStyle(color: c.muted, fontSize: 12.5)),
                          ]),
                        ),
                        Icon(FluentIcons.chevron_right_24_regular, color: c.muted),
                      ]),
                    ),
                  ),
              _Heading(tr('Help chats')),
              FutureBuilder<List<Map<String, dynamic>>>(
                future: _tickets,
                builder: (BuildContext context, AsyncSnapshot<List<Map<String, dynamic>>> snap) {
                  final List<Map<String, dynamic>> tickets = snap.data ?? const <Map<String, dynamic>>[];
                  if (snap.connectionState != ConnectionState.done) {
                    return const Padding(padding: EdgeInsets.all(16), child: Center(child: CircularProgressIndicator()));
                  }
                  if (tickets.isEmpty) {
                    return _Box(
                      child: Row(children: <Widget>[
                        const MascotView(pose: MascotPose.customerSupport, size: 56, motion: MascotMotion.still),
                        const SizedBox(width: 12),
                        Expanded(child: Text(tr('No open issues.'), style: TextStyle(color: c.muted, fontSize: 13))),
                      ]),
                    );
                  }
                  return Column(children: <Widget>[
                    for (final Map<String, dynamic> k in tickets)
                      Padding(
                        padding: const EdgeInsets.only(bottom: 10),
                        child: _Box(
                          onTap: () => context.push('/support/${asString(k['id'])}').then((_) {
                            if (mounted) {
                              setState(() => _tickets = _fetchTickets());
                            }
                          }),
                          child: Row(children: <Widget>[
                            Container(
                              width: 44,
                              height: 44,
                              decoration: const BoxDecoration(shape: BoxShape.circle, color: HlBrand.lavender),
                              child: const Icon(FluentIcons.person_support_24_regular, color: HlBrand.violet, size: 22),
                            ),
                            const SizedBox(width: 12),
                            Expanded(
                              child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                                Text(asString(k['subject']), maxLines: 1, overflow: TextOverflow.ellipsis, style: TextStyle(color: c.ink, fontSize: 15, fontWeight: FontWeight.w800)),
                                Text('${asString(k['code'])} · ${whenText(k['created_at'])}', style: TextStyle(color: c.muted, fontSize: 12.5)),
                              ]),
                            ),
                            Icon(FluentIcons.chevron_right_24_regular, color: c.muted),
                          ]),
                        ),
                      ),
                  ]);
                },
              ),
              const SizedBox(height: 14),
              PrimaryPill(label: tr('Chat with our help team'), icon: FluentIcons.chat_add_24_regular, onPressed: () => context.push('/support')),
            ]),
          ),
        ]),
      ),
    );
  }
}

// ── Offers ───────────────────────────────────────────────────────────────────────────────────────

/// couponHeadline is a coupon's big line ("FLAT ₹50 OFF", "20% OFF", "FREE DELIVERY").
String couponHeadline(Map<String, dynamic> k) => switch (asString(k['kind'])) {
      'percent' => tr('{pct}% OFF', {'pct': (asInt(k['value_bp']) / 100).round()}),
      'flat' => tr('FLAT {amount} OFF', {'amount': formatRupees(asInt(k['value_paise']))}),
      _ => tr('FREE DELIVERY'),
    };

/// couponLine is the line under it: the code and the conditions.
String couponLine(Map<String, dynamic> k) {
  final int min = asInt(k['min_cart_paise']);
  final int max = asInt(k['max_discount_paise']);
  final String code = asString(k['code']);
  final List<String> parts = <String>[
    if (min > 0) tr('Use code {code} on orders above {amount}', {'code': code, 'amount': formatRupees(min)}) else tr('Use code {code}', {'code': code}),
    if (asString(k['kind']) == 'percent' && max > 0) tr('up to {amount}', {'amount': formatRupees(max)}),
    if (asBool(k['new_customers_only'])) tr('first order only'),
  ];
  return parts.join(' · ');
}

/// OffersTabScreen is the Offers tab: the coupons the admin listed (Apply keeps one for the next
/// checkout), the Studio's offers banner (a pass or campaign card), "Deals under ₹99" and the live
/// deals near the customer.
class OffersTabScreen extends ConsumerStatefulWidget {
  /// Creates the tab.
  const OffersTabScreen({super.key});

  @override
  ConsumerState<OffersTabScreen> createState() => _OffersTabScreenState();
}

class _OffersTabScreenState extends ConsumerState<OffersTabScreen> {
  late Future<Map<String, dynamic>> _load = _fetch();

  Future<Map<String, dynamic>> _fetch() async {
    final Place? p = ref.read(placeProvider);
    if (p == null) {
      return <String, dynamic>{};
    }
    final HlApi api = ref.read(apiProvider);
    final Map<String, Object?> q = <String, Object?>{'lat': p.lat, 'lng': p.lng};
    final List<Map<String, dynamic>> out = await Future.wait(<Future<Map<String, dynamic>>>[
      api.get('/v1/coupons', query: q, signedIn: false),
      api.get('/v1/offers/zone', query: q),
    ]);
    return <String, dynamic>{'coupons': out[0]['coupons'], ...out[1]};
  }

  void _apply(String code) {
    HapticFeedback.selectionClick();
    ref.read(pendingCouponProvider.notifier).pick(code);
    ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(tr('{code} will be applied at checkout.', {'code': code}))));
  }

  @override
  Widget build(BuildContext context) {
    final HlColors c = context.hl.colors;
    final String picked = ref.watch(pendingCouponProvider);
    // "Deals under ₹99": live items up to ₹99 near the customer, best discount first.
    const SduiBlock under99 = SduiBlock(
      id: 'offers-under-99',
      type: 'horizontal_product_rail',
      cardVariant: 'zepto_compact',
      props: <String, dynamic>{},
      dataRef: <String, dynamic>{'kind': 'dynamic', 'rule': 'top_discount', 'max_price_paise': 9900, 'limit': 12},
    );
    return SduiScope(
      child: Scaffold(
        backgroundColor: c.canvas,
        body: RefreshIndicator(
          onRefresh: () async {
            setState(() => _load = _fetch());
            await _load;
          },
          child: ListView(padding: EdgeInsets.zero, children: <Widget>[
            TabTop(title: tr('Offers & savings'), subtitle: tr('Coupons and deals from shops near you'), pose: MascotPose.offersCoupons),
            const SlotView(slotKey: 'slot:offers:top_banner'),
            Loaded<Map<String, dynamic>>(
              future: _load,
              onRetry: () => setState(() => _load = _fetch()),
              builder: (BuildContext ctx, Map<String, dynamic> out) {
                final List<Map<String, dynamic>> coupons = asMapList(out['coupons']);
                final List<Map<String, dynamic>> deals = asMapList(out['deals']);
                return Padding(
                  padding: const EdgeInsets.fromLTRB(16, 0, 16, 0),
                  child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
                    _Heading(tr('Coupons for you')),
                    if (coupons.isEmpty)
                      _Box(
                        child: Row(children: <Widget>[
                          const MascotView(pose: MascotPose.offersCoupons, size: 56, motion: MascotMotion.still),
                          const SizedBox(width: 12),
                          Expanded(child: Text(tr('No coupons right now. New ones arrive often.'), style: TextStyle(color: c.muted, fontSize: 13))),
                        ]),
                      )
                    else
                      for (final Map<String, dynamic> k in coupons)
                        Padding(
                          padding: const EdgeInsets.only(bottom: 12),
                          child: _CouponCard(coupon: k, picked: picked == asString(k['code']), onApply: () => _apply(asString(k['code']))),
                        ),
                    if (deals.isNotEmpty) ...<Widget>[
                      _Heading(tr('Live now')),
                      for (final Map<String, dynamic> d in deals.take(6))
                        Padding(
                          padding: const EdgeInsets.only(bottom: 8),
                          child: _Box(
                            child: Row(children: <Widget>[
                              Icon(FluentIcons.flash_24_filled, color: HlBrand.flash.first),
                              const SizedBox(width: 10),
                              Expanded(
                                child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                                  Text(asString(d['title']), style: TextStyle(color: c.ink, fontWeight: FontWeight.w800)),
                                  Text(tr('{count} items · ends {when}', {'count': asInt(d['items']), 'when': whenText(d['ends_at'])}), style: TextStyle(color: c.muted, fontSize: 12.5)),
                                ]),
                              ),
                            ]),
                          ),
                        ),
                    ],
                  ]),
                );
              },
            ),
            Padding(padding: const EdgeInsets.fromLTRB(16, 8, 16, 0), child: _Heading(tr('Deals under ₹99'))),
            const SduiBlockView(block: under99),
            Padding(
              padding: const EdgeInsets.fromLTRB(16, 8, 16, 140),
              child: TextButton.icon(
                onPressed: () => context.push('/offers'),
                icon: const Icon(FluentIcons.arrow_right_24_regular),
                label: Text(tr('See every deal near you')),
              ),
            ),
          ]),
        ),
      ),
    );
  }
}

/// _CouponCard is one coupon as a ticket: its symbol, headline and line, a dashed tear line and
/// Apply.
class _CouponCard extends StatelessWidget {
  const _CouponCard({required this.coupon, required this.picked, required this.onApply});
  final Map<String, dynamic> coupon;
  final bool picked;
  final VoidCallback onApply;

  @override
  Widget build(BuildContext context) {
    final HlColors c = context.hl.colors;
    return Container(
      decoration: BoxDecoration(
        color: c.surface,
        borderRadius: BorderRadius.circular(18),
        border: Border.all(color: picked ? HlBrand.violet : c.hairline, width: picked ? 1.6 : 1),
        boxShadow: <BoxShadow>[BoxShadow(color: HlBrand.indigo.withValues(alpha: 0.05), blurRadius: 12, offset: const Offset(0, 4))],
      ),
      child: IntrinsicHeight(
        child: Row(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          Expanded(
            child: Padding(
              padding: const EdgeInsets.fromLTRB(14, 14, 10, 14),
              child: Row(children: <Widget>[
                Container(
                  width: 48,
                  height: 48,
                  decoration: const BoxDecoration(shape: BoxShape.circle, color: HlBrand.lavender),
                  child: const Icon(FluentIcons.ticket_diagonal_24_filled, color: HlBrand.violet),
                ),
                const SizedBox(width: 12),
                Expanded(
                  child: Column(crossAxisAlignment: CrossAxisAlignment.start, mainAxisAlignment: MainAxisAlignment.center, children: <Widget>[
                    Text(couponHeadline(coupon), style: TextStyle(color: c.ink, fontSize: 17, fontWeight: FontWeight.w900, letterSpacing: -0.2)),
                    const SizedBox(height: 2),
                    Text(couponLine(coupon), style: TextStyle(color: c.muted, fontSize: 12.5, height: 1.3)),
                  ]),
                ),
              ]),
            ),
          ),
          // The tear line between the offer and its button.
          SizedBox(width: 1, child: CustomPaint(painter: _DashPainter(c.hairline))),
          Padding(
            padding: const EdgeInsets.symmetric(horizontal: 12),
            child: Center(
              child: picked
                  ? Text(tr('Picked'), style: const TextStyle(color: HlBrand.violet, fontWeight: FontWeight.w900))
                  : Pressable(
                      onTap: onApply,
                      child: Container(
                        padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 9),
                        decoration: BoxDecoration(gradient: const LinearGradient(colors: HlBrand.cta), borderRadius: BorderRadius.circular(12)),
                        child: Text(tr('APPLY'), style: const TextStyle(color: Colors.white, fontWeight: FontWeight.w900, letterSpacing: 0.4)),
                      ),
                    ),
            ),
          ),
        ]),
      ),
    );
  }
}

/// _DashPainter draws a vertical dashed line.
class _DashPainter extends CustomPainter {
  _DashPainter(this.colour);
  final Color colour;

  @override
  void paint(Canvas canvas, Size size) {
    final Paint p = Paint()
      ..color = colour
      ..strokeWidth = 1.2;
    for (double y = 6; y < size.height - 6; y += 8) {
      canvas.drawLine(Offset(0, y), Offset(0, y + 4), p);
    }
  }

  @override
  bool shouldRepaint(_DashPainter old) => old.colour != colour;
}
