// HlLottie plays a Lottie catalogue key (MILESTONE2_DESIGN section 9). Order of choice: the theme
// pack's override file, then the bundled file (packages/hl_kit/lottie/<key>.json), then a simple
// code-drawn placeholder so screens are never blocked by art. Reduce motion, Battery Saver and
// low-tier phones show the still frame; animations pause when not visible. Decorative animations are
// hidden from screen readers (status text is always shown next to them).

import 'dart:async';
import 'dart:math' as math;

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:lottie/lottie.dart';

import '../theme/hl_theme.dart';

/// LottiePlay is how a catalogue animation plays.
enum LottiePlay {
  /// once plays one time and holds the end.
  once,

  /// loop repeats (pauses after 30 s without a state change).
  loop,

  /// scrub follows a drag or scroll.
  scrub,
}

/// LottieSpec describes one catalogue key.
class LottieSpec {
  /// Creates a spec.
  const LottieSpec({required this.play, required this.priority, required this.apps});

  /// play is once, loop or scrub.
  final LottiePlay play;

  /// priority is 0 (launch), 1 (testing services) or 2 (off services and extras).
  final int priority;

  /// apps names the apps that use it.
  final String apps;
}

/// lottieCatalogue is every animation key the apps may play (MILESTONE2_DESIGN 9.2, 138 keys; no rental or ride keys).
/// A test checks that every key used in code is here.
const Map<String, LottieSpec> lottieCatalogue = <String, LottieSpec>{
  'splash': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'all'),
  'loader': LottieSpec(play: LottiePlay.loop, priority: 0, apps: 'all'),
  'celebration': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'all'),
  'close_signout': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'all'),
  'background_day': LottieSpec(play: LottiePlay.loop, priority: 2, apps: 'all'),
  'background_night': LottieSpec(play: LottiePlay.loop, priority: 2, apps: 'all'),
  'all.pull_refresh': LottieSpec(play: LottiePlay.scrub, priority: 0, apps: 'all'),
  'all.offline': LottieSpec(play: LottiePlay.loop, priority: 0, apps: 'all'),
  'all.error': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'all'),
  'all.success_tick': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'all'),
  'all.otp_sent': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'all'),
  'all.otp_verified': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'all'),
  'all.perm_location': LottieSpec(play: LottiePlay.loop, priority: 0, apps: 'all'),
  'all.perm_notifications': LottieSpec(play: LottiePlay.loop, priority: 0, apps: 'all'),
  'all.perm_camera': LottieSpec(play: LottiePlay.loop, priority: 0, apps: 'partner, pilot'),
  'all.update_required': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'all'),
  'all.maintenance': LottieSpec(play: LottiePlay.loop, priority: 0, apps: 'all'),
  'all.empty_search': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'all'),
  'cust.onboard.local_shops': LottieSpec(play: LottiePlay.scrub, priority: 0, apps: 'customer'),
  'cust.onboard.fast_delivery': LottieSpec(play: LottiePlay.scrub, priority: 0, apps: 'customer'),
  'cust.onboard.live_tracking': LottieSpec(play: LottiePlay.scrub, priority: 0, apps: 'customer'),
  'cust.loc.pin_drop': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'customer'),
  'cust.loc.address_saved': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'customer'),
  'cust.loc.area_not_served': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'customer'),
  'cust.tab.all': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'customer'),
  'cust.tab.essentials': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'customer'),
  'cust.tab.electronics': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'customer'),
  'cust.tab.fashion': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'customer'),
  'cust.tab.stationery_toys': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'customer'),
  'cust.tab.home': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'customer'),
  'cust.tab.parcel': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'customer'),
  'cust.tab.printing': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'customer'),
  'cust.tab.garden_farm': LottieSpec(play: LottiePlay.once, priority: 1, apps: 'customer'),
  'cust.tab.grooming': LottieSpec(play: LottiePlay.once, priority: 1, apps: 'customer'),
  'cust.tab.repairs': LottieSpec(play: LottiePlay.once, priority: 1, apps: 'customer'),
  'cust.tab.transport': LottieSpec(play: LottiePlay.once, priority: 1, apps: 'customer'),
  'cust.tab.pet_care': LottieSpec(play: LottiePlay.once, priority: 2, apps: 'customer'),
  'cust.tab.scrap': LottieSpec(play: LottiePlay.once, priority: 2, apps: 'customer'),
  'cust.tab.legal_docs': LottieSpec(play: LottiePlay.once, priority: 2, apps: 'customer'),
  'cust.wishlist.heart': LottieSpec(play: LottiePlay.once, priority: 1, apps: 'customer'),
  'cust.tab.healthcare': LottieSpec(play: LottiePlay.once, priority: 2, apps: 'customer'),
  'cust.tab.community': LottieSpec(play: LottiePlay.once, priority: 2, apps: 'customer'),
  'cust.tab.food': LottieSpec(play: LottiePlay.once, priority: 2, apps: 'customer'),
  'cust.basket.empty': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'customer'),
  'cust.basket.coupon_applied': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'customer'),
  'cust.store.closed': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'customer'),
  'cust.browse.no_stores_nearby': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'customer'),
  'cust.pay.upi_waiting': LottieSpec(play: LottiePlay.loop, priority: 0, apps: 'customer'),
  'cust.pay.processing': LottieSpec(play: LottiePlay.loop, priority: 0, apps: 'customer'),
  'cust.pay.success': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'customer'),
  'cust.pay.failed': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'customer'),
  'cust.pay.pending_confirmation': LottieSpec(play: LottiePlay.loop, priority: 0, apps: 'customer'),
  'cust.order.placed': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'customer'),
  'cust.track.confirmed': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'customer'),
  'cust.track.packing': LottieSpec(play: LottiePlay.loop, priority: 0, apps: 'customer'),
  'cust.track.scheduled': LottieSpec(play: LottiePlay.loop, priority: 0, apps: 'customer'),
  'cust.track.ride_bicycle': LottieSpec(play: LottiePlay.loop, priority: 0, apps: 'customer, pilot'),
  'cust.track.ride_bike': LottieSpec(play: LottiePlay.loop, priority: 0, apps: 'customer, pilot'),
  'cust.track.ride_three_wheeler': LottieSpec(play: LottiePlay.loop, priority: 1, apps: 'customer, pilot'),
  'cust.track.ride_mini_truck': LottieSpec(play: LottiePlay.loop, priority: 0, apps: 'customer, pilot'),
  'cust.track.arriving': LottieSpec(play: LottiePlay.loop, priority: 0, apps: 'customer'),
  'cust.track.delivered': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'customer'),
  'cust.track.delayed': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'customer'),
  'cust.track.signal_lost': LottieSpec(play: LottiePlay.loop, priority: 0, apps: 'customer'),
  'cust.track.preparing': LottieSpec(play: LottiePlay.loop, priority: 2, apps: 'customer'),
  'cust.after.cancel_done': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'customer'),
  'cust.after.refund_processing': LottieSpec(play: LottiePlay.loop, priority: 0, apps: 'customer'),
  'cust.after.refund_done': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'customer'),
  'cust.after.return_scheduled': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'customer'),
  'cust.after.return_received': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'customer'),
  'cust.after.exchange_swap': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'customer'),
  'cust.after.rating_stars': LottieSpec(play: LottiePlay.scrub, priority: 0, apps: 'customer'),
  'cust.after.tip_thanks': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'customer'),
  'cust.acct.coins_earned': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'customer'),
  'cust.acct.refer_friend': LottieSpec(play: LottiePlay.loop, priority: 0, apps: 'customer'),
  'cust.acct.data_export_ready': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'customer'),
  'cust.acct.account_deleted': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'customer'),
  'cust.elec.serial_verified': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'customer'),
  'cust.elec.unbox': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'customer'),
  'cust.parcel.box_sealed': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'customer'),
  'cust.parcel.proof_photo': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'customer'),
  'cust.print.uploading': LottieSpec(play: LottiePlay.loop, priority: 0, apps: 'customer'),
  'cust.print.printing': LottieSpec(play: LottiePlay.loop, priority: 0, apps: 'customer'),
  'cust.garden.sprout': LottieSpec(play: LottiePlay.once, priority: 1, apps: 'customer'),
  'cust.move.loading': LottieSpec(play: LottiePlay.loop, priority: 1, apps: 'customer'),
  'cust.move.unloading': LottieSpec(play: LottiePlay.loop, priority: 1, apps: 'customer'),
  'cust.book.confirmed': LottieSpec(play: LottiePlay.once, priority: 1, apps: 'customer'),
  'cust.book.pro_on_the_way': LottieSpec(play: LottiePlay.loop, priority: 1, apps: 'customer'),
  'cust.book.in_progress_grooming': LottieSpec(play: LottiePlay.loop, priority: 1, apps: 'customer'),
  'cust.book.in_progress_repairs': LottieSpec(play: LottiePlay.loop, priority: 1, apps: 'customer'),
  'cust.book.extras_approval': LottieSpec(play: LottiePlay.loop, priority: 1, apps: 'customer'),
  'cust.book.done_guarantee': LottieSpec(play: LottiePlay.once, priority: 1, apps: 'customer'),
  'cust.book.in_progress_pet_care': LottieSpec(play: LottiePlay.loop, priority: 2, apps: 'customer'),
  'cust.book.in_progress_legal_docs': LottieSpec(play: LottiePlay.loop, priority: 2, apps: 'customer'),
  'cust.book.in_progress_community': LottieSpec(play: LottiePlay.loop, priority: 2, apps: 'customer'),
  'cust.scrap.weighing': LottieSpec(play: LottiePlay.loop, priority: 2, apps: 'customer'),
  'cust.scrap.paid': LottieSpec(play: LottiePlay.once, priority: 2, apps: 'customer'),
  'cust.rx.scan_upload': LottieSpec(play: LottiePlay.loop, priority: 2, apps: 'customer'),
  'cust.rx.pharmacist_review': LottieSpec(play: LottiePlay.loop, priority: 2, apps: 'customer'),
  'cust.rx.approved': LottieSpec(play: LottiePlay.once, priority: 2, apps: 'customer'),
  'cust.rx.needs_change': LottieSpec(play: LottiePlay.once, priority: 2, apps: 'customer'),
  'close_day': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'partner'),
  'partner.store.shutter': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'partner'),
  'partner.order.new_alert': LottieSpec(play: LottiePlay.loop, priority: 0, apps: 'partner'),
  'partner.order.accepted': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'partner'),
  'partner.pack.scan_ok': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'partner'),
  'partner.pack.handover': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'partner'),
  'partner.stock.low': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'partner'),
  'partner.ai.po_ready': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'partner'),
  'partner.pos.sale_done': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'partner'),
  'partner.pos.sync': LottieSpec(play: LottiePlay.loop, priority: 0, apps: 'partner'),
  'partner.return.claim': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'partner'),
  'partner.payout.sent': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'partner'),
  'partner.licence.upload': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'partner'),
  'partner.kyc.review': LottieSpec(play: LottiePlay.loop, priority: 0, apps: 'partner'),
  'partner.kyc.approved': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'partner'),
  'partner.job.new_request': LottieSpec(play: LottiePlay.loop, priority: 1, apps: 'partner'),
  'partner.job.photos': LottieSpec(play: LottiePlay.loop, priority: 1, apps: 'partner'),
  'close_shift': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'pilot'),
  'pilot.duty.go_online': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'pilot'),
  'pilot.duty.searching': LottieSpec(play: LottiePlay.loop, priority: 0, apps: 'pilot'),
  'pilot.integrity.check': LottieSpec(play: LottiePlay.loop, priority: 0, apps: 'pilot'),
  'pilot.offer.incoming': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'pilot'),
  'pilot.trip.pickup_verified': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'pilot'),
  'pilot.trip.delivered': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'pilot'),
  'pilot.trip.customer_unreachable': LottieSpec(play: LottiePlay.loop, priority: 0, apps: 'pilot'),
  'pilot.cash.limit_reached': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'pilot'),
  'pilot.cash.deposited': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'pilot'),
  'pilot.earn.coins_up': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'pilot'),
  'pilot.break.tea': LottieSpec(play: LottiePlay.loop, priority: 0, apps: 'pilot'),
  'pilot.docs.review': LottieSpec(play: LottiePlay.loop, priority: 0, apps: 'pilot'),
  'pilot.docs.approved': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'pilot'),
  'pilot.training.done': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'pilot'),
  'pilot.sos.active': LottieSpec(play: LottiePlay.loop, priority: 0, apps: 'pilot'),
  'admin.empty': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'admin'),
  'admin.publish_done': LottieSpec(play: LottiePlay.once, priority: 0, apps: 'admin'),
  'admin.sentinel.heartbeat': LottieSpec(play: LottiePlay.loop, priority: 0, apps: 'admin'),
};

/// LottieOverrides holds theme-pack override files by key (from the theme manifest's assets).
class LottieOverrides extends InheritedWidget {
  /// Creates the holder.
  const LottieOverrides({super.key, required this.urls, required super.child});

  /// urls maps a catalogue key to an override file address.
  final Map<String, String> urls;

  /// of returns the overrides above [context] (empty when none).
  static Map<String, String> of(BuildContext context) =>
      context.dependOnInheritedWidgetOfExactType<LottieOverrides>()?.urls ?? const <String, String>{};

  @override
  bool updateShouldNotify(LottieOverrides oldWidget) => oldWidget.urls != urls;
}

/// _bundled remembers which keys have a bundled file (checked once each).
final Map<String, bool> _bundled = <String, bool>{};

/// HlLottie plays one catalogue key.
class HlLottie extends StatefulWidget {
  /// Creates a player. [play] overrides the catalogue's play mode; [progress] drives scrub keys.
  const HlLottie({super.key, required this.catalogueKey, this.size = 120, this.progress, this.semanticLabel});

  /// catalogueKey is a key of [lottieCatalogue].
  final String catalogueKey;

  /// size is the square size.
  final double size;

  /// progress (0–1) drives "scrub" animations.
  final double? progress;

  /// semanticLabel, when set, is read aloud (otherwise the animation is decorative).
  final String? semanticLabel;

  @override
  State<HlLottie> createState() => _HlLottieState();
}

/// _HlLottieState chooses the source and runs the controller.
class _HlLottieState extends State<HlLottie> with SingleTickerProviderStateMixin {
  /// _c drives the animation.
  late final AnimationController _c = AnimationController(vsync: this, duration: const Duration(milliseconds: 2400));

  /// _pause holds a looping animation still after a while (cancelled when the widget goes).
  Timer? _pause;

  /// _hasBundle is true when a bundled file exists for the key.
  bool? _hasBundle;

  /// _spec is the key's catalogue entry.
  LottieSpec get _spec => lottieCatalogue[widget.catalogueKey] ?? const LottieSpec(play: LottiePlay.once, priority: 2, apps: 'all');

  /// _path is the bundled file's asset path.
  String get _path => 'packages/hl_kit/lottie/${widget.catalogueKey}.json';

  @override
  void initState() {
    super.initState();
    assert(lottieCatalogue.containsKey(widget.catalogueKey), 'Unknown Lottie key ${widget.catalogueKey}');
    _checkBundle();
  }

  /// _checkBundle looks for the bundled file once per key.
  Future<void> _checkBundle() async {
    final bool? known = _bundled[widget.catalogueKey];
    if (known != null) {
      _hasBundle = known;
      return;
    }
    bool found;
    try {
      await rootBundle.load(_path);
      found = true;
    } on Object {
      found = false;
    }
    _bundled[widget.catalogueKey] = found;
    if (mounted) {
      setState(() => _hasBundle = found);
    }
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    _start();
  }

  @override
  void didUpdateWidget(HlLottie old) {
    super.didUpdateWidget(old);
    if (widget.progress != null) {
      _c.value = widget.progress!.clamp(0, 1);
    }
  }

  /// _start plays according to the play mode, or holds the still frame.
  void _start() {
    final bool still = context.hl.motion.reduced || !TickerMode.valuesOf(context).enabled;
    if (still) {
      _c.stop();
      _c.value = _spec.play == LottiePlay.once ? 1 : 0.5;
      return;
    }
    switch (_spec.play) {
      case LottiePlay.once:
        if (!_c.isAnimating && _c.value == 0) {
          _c.forward();
        }
      case LottiePlay.loop:
        if (!_c.isAnimating) {
          _c.repeat();
          // Loops pause after 30 seconds without a change and hold the still frame (battery).
          _pause?.cancel();
          _pause = Timer(const Duration(seconds: 30), () {
            if (mounted) {
              _c.animateTo(0.5, duration: const Duration(milliseconds: 300));
            }
          });
        }
      case LottiePlay.scrub:
        _c.value = (widget.progress ?? 0).clamp(0, 1);
    }
  }

  @override
  void dispose() {
    _pause?.cancel();
    _c.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final String? override = LottieOverrides.of(context)[widget.catalogueKey];
    Widget child;
    // delegates recolours the named layers from the theme (9.1: accent, ink, surface …).
    final LottieDelegates delegates = LottieDelegates(values: <ValueDelegate<dynamic>>[
      for (final MapEntry<String, Color> e in <String, Color>{
        'accent': t.colors.accent,
        'accent2': t.colors.actionEnd,
        'ink': t.colors.ink,
        'surface': t.colors.surface,
        'success': t.colors.success,
        'warning': t.colors.warning,
        'danger': t.colors.danger,
      }.entries) ...<ValueDelegate<dynamic>>[
        ValueDelegate.color(<String>['**', e.key, '**'], value: e.value),
      ],
    ]);
    if (override != null && t.tier.name != 'low') {
      child = Lottie.network(override, controller: _c, delegates: delegates, width: widget.size, height: widget.size,
          errorBuilder: (BuildContext c, Object e, StackTrace? s) => _placeholder(t));
    } else if (_hasBundle ?? false) {
      child = Lottie.asset(_path, controller: _c, delegates: delegates, width: widget.size, height: widget.size,
          errorBuilder: (BuildContext c, Object e, StackTrace? s) => _placeholder(t));
    } else {
      child = _placeholder(t);
    }
    return Semantics(
      excludeSemantics: widget.semanticLabel == null,
      label: widget.semanticLabel,
      child: SizedBox(width: widget.size, height: widget.size, child: RepaintBoundary(child: child)),
    );
  }

  /// _placeholder draws a simple original animation: a glossy disc with the stage's symbol and an
  /// orbiting ring. It is replaced by commissioned art later (MILESTONE2_DESIGN 10.1).
  Widget _placeholder(HlThemeData t) {
    final (IconData icon, Color colour) = placeholderLook(widget.catalogueKey, t);
    return AnimatedBuilder(
      animation: _c,
      builder: (BuildContext context, _) {
        final double v = _c.value;
        final double breathe = _spec.play == LottiePlay.once ? Curves.easeOutBack.transform(v.clamp(0, 1)) : 0.94 + 0.06 * math.sin(v * math.pi * 2);
        return CustomPaint(
          painter: _OrbitPainter(progress: v, colour: colour, track: t.colors.hairline),
          child: Center(
            child: Transform.scale(
              scale: breathe.clamp(0.0, 1.2),
              child: Container(
                width: widget.size * 0.5,
                height: widget.size * 0.5,
                decoration: BoxDecoration(
                  shape: BoxShape.circle,
                  gradient: RadialGradient(center: const Alignment(-0.3, -0.4), colors: <Color>[Color.lerp(colour, t.colors.surface, 0.4)!, colour]),
                  boxShadow: <BoxShadow>[BoxShadow(color: colour.withValues(alpha: 0.35), blurRadius: widget.size * 0.15, offset: Offset(0, widget.size * 0.06))],
                ),
                child: Icon(icon, size: widget.size * 0.26, color: t.colors.onColour(colour)),
              ),
            ),
          ),
        );
      },
    );
  }
}

/// placeholderLook picks a symbol and colour for a key from its words.
(IconData, Color) placeholderLook(String key, HlThemeData t) {
  // has tests whether the key contains a word.
  bool has(String w) => key.contains(w);
  if (has('error') || has('failed') || has('sos') || has('danger') || has('limit_reached')) {
    return (has('sos') ? Icons.sos_rounded : Icons.error_outline_rounded, t.colors.danger);
  }
  if (has('offline') || has('signal_lost')) {
    return (Icons.wifi_off_rounded, t.colors.muted);
  }
  if (has('delayed') || has('maintenance') || has('update_required') || has('needs_change')) {
    return (Icons.schedule_rounded, t.colors.warning);
  }
  if (has('success') || has('verified') || has('approved') || has('delivered') || has('done') || has('placed') || has('paid') || has('received') ||
      has('saved') || has('deleted') || has('ready')) {
    return (Icons.check_rounded, t.colors.success);
  }
  if (has('ride_') || has('pilot') || has('arriving') || has('on_the_way')) {
    return (Icons.two_wheeler_rounded, t.colors.accent);
  }
  if (has('parcel') || has('pack') || has('handover') || has('box')) {
    return (Icons.inventory_2_rounded, t.colors.accent);
  }
  if (has('pay') || has('coins') || has('cash') || has('payout') || has('refund')) {
    return (Icons.currency_rupee_rounded, t.colors.accent);
  }
  if (has('loc') || has('perm_location')) {
    return (Icons.location_on_rounded, t.colors.accent);
  }
  if (has('otp') || has('notifications')) {
    return (Icons.sms_rounded, t.colors.link);
  }
  if (has('empty') || has('search')) {
    return (Icons.search_rounded, t.colors.muted);
  }
  if (has('store') || has('shutter') || has('shops')) {
    return (Icons.storefront_rounded, t.colors.accent);
  }
  if (has('rx') || has('health')) {
    return (Icons.medication_rounded, t.colors.success);
  }
  if (has('book') || has('job')) {
    return (Icons.event_available_rounded, t.colors.link);
  }
  if (has('celebration')) {
    return (Icons.celebration_rounded, t.colors.accent);
  }
  return (Icons.auto_awesome_rounded, t.colors.accent);
}

/// _OrbitPainter draws a faint track and a bright arc that travels around it.
class _OrbitPainter extends CustomPainter {
  /// Creates the painter.
  _OrbitPainter({required this.progress, required this.colour, required this.track});

  /// progress is the animation value 0–1.
  final double progress;

  /// colour is the arc's colour.
  final Color colour;

  /// track is the faint ring colour.
  final Color track;

  @override
  void paint(Canvas canvas, Size size) {
    final Rect r = Rect.fromCircle(center: size.center(Offset.zero), radius: size.shortestSide * 0.4);
    canvas.drawOval(r, Paint()
      ..style = PaintingStyle.stroke
      ..strokeWidth = 2
      ..color = track);
    canvas.drawArc(r, progress * math.pi * 2 - math.pi / 2, math.pi * 0.6, false, Paint()
      ..style = PaintingStyle.stroke
      ..strokeWidth = 3.5
      ..strokeCap = StrokeCap.round
      ..color = colour);
  }

  @override
  bool shouldRepaint(_OrbitPainter old) => old.progress != progress || old.colour != colour;
}
