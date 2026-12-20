// Small pieces every customer page shares: the page frame with its back button, the loader that
// shows cached data at once and a calm message when something fails, and plain words for the
// server's status and payment keys.

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import '../router.dart';
import '../state.dart';

/// PageFrame is the kit's page with this app's Back rule (history first, then the route's tab).
/// With [serviceKey] it is a vertical's page: a curved header in the vertical's colour with its big
/// picture (the Studio's service picture, a still, animated WebP or video; else the mascot pose),
/// its name and [tagline], and the body under it.
class PageFrame extends ConsumerWidget {
  /// Creates a page. [routeName] decides where Back goes when there is no history.
  const PageFrame(
      {super.key, required this.title, required this.routeName, required this.body, this.actions = const <Widget>[], this.bottom, this.dark = false, this.serviceKey, this.tagline = ''});

  /// title is the page's name.
  final String title;

  /// routeName is this page's route name (see routeParents).
  final String routeName;

  /// body is the page content.
  final Widget body;

  /// actions sit at the end of the top bar.
  final List<Widget> actions;

  /// bottom is the action bar.
  final Widget? bottom;

  /// dark draws the studio (charcoal) page.
  final bool dark;

  /// serviceKey makes this a vertical's page (its header colour and picture).
  final String? serviceKey;

  /// tagline is the line under the vertical's name.
  final String tagline;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final String? key = serviceKey;
    if (key == null) {
      return _plain(context);
    }
    final ServiceTab? tab = ref.watch(experienceProvider).data?.tab(key);
    // One fixed header colour on every service page (the mascot's purple); the service's own colour
    // is not used for the header.
    const List<Color> g = HlBrand.header;
    final HlThemeData t = context.hl;
    final double top = MediaQuery.paddingOf(context).top;
    return Scaffold(
      backgroundColor: t.colors.canvas,
      body: Column(children: <Widget>[
        Container(
          padding: EdgeInsets.fromLTRB(8, top + 4, 12, 14),
          decoration: BoxDecoration(
            gradient: LinearGradient(begin: Alignment.topLeft, end: Alignment.bottomRight, colors: g),
            borderRadius: const BorderRadius.vertical(bottom: Radius.circular(28)),
          ),
          child: Row(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
            HlIconButton(icon: FluentIcons.arrow_left_24_regular, label: tr('Back'), dark: true, onPressed: () => goBack(context, routeName)),
            const SizedBox(width: 6),
            Expanded(
              child: Padding(
                padding: const EdgeInsets.only(top: 10),
                child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                  Text(title, maxLines: 2, overflow: TextOverflow.ellipsis, style: const TextStyle(color: Colors.white, fontSize: 22, fontWeight: FontWeight.w900, height: 1.1, letterSpacing: -0.4)),
                  if (tagline.isNotEmpty)
                    Padding(
                      padding: const EdgeInsets.only(top: 4),
                      child: Text(tagline, maxLines: 2, style: TextStyle(color: Colors.white.withValues(alpha: 0.85), fontSize: 13, height: 1.25)),
                    ),
                  if (tab?.testing ?? false)
                    Container(
                      margin: const EdgeInsets.only(top: 6),
                      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 2),
                      decoration: BoxDecoration(color: Colors.white.withValues(alpha: 0.18), borderRadius: BorderRadius.circular(8)),
                      child: Text(tr('NEW'), style: const TextStyle(color: Colors.white, fontSize: 10.5, fontWeight: FontWeight.w900)),
                    ),
                  if (actions.isNotEmpty) Row(children: actions),
                ]),
              ),
            ),
            // The vertical's big picture.
            SizedBox(
              width: 132,
              height: 132,
              child: tab?.icon != null
                  ? HlMedia(tab!.icon, fit: BoxFit.contain, background: Colors.transparent)
                  : MascotView(pose: MascotPose.forService(key), size: 132, motion: MascotMotion.popIn),
            ),
          ]),
        ),
        Expanded(child: LeanScope(child: body)),
      ]),
      bottomNavigationBar: bottom == null
          ? null
          : Container(
              padding: EdgeInsets.fromLTRB(t.space.lg, t.space.md, t.space.lg, t.space.md + MediaQuery.paddingOf(context).bottom),
              decoration: BoxDecoration(
                color: t.colors.surface,
                borderRadius: const BorderRadius.vertical(top: Radius.circular(24)),
                boxShadow: <BoxShadow>[BoxShadow(color: HlBrand.indigo.withValues(alpha: 0.08), blurRadius: 16, offset: const Offset(0, -4))],
              ),
              child: bottom,
            ),
    );
  }

  /// _plain is every other page: the brand gradient header with a curved bottom, the title, the
  /// page's actions (drawn white) or its mascot pose, then the body.
  Widget _plain(BuildContext context) {
    final HlThemeData t = context.hl;
    final double top = MediaQuery.paddingOf(context).top;
    final String? pose = pageMascot[routeName];
    return Scaffold(
      backgroundColor: dark ? t.colors.surface : t.colors.canvas,
      body: Column(children: <Widget>[
        Container(
          padding: EdgeInsets.fromLTRB(6, top + 4, 14, 12),
          decoration: const BoxDecoration(
            gradient: LinearGradient(begin: Alignment.topLeft, end: Alignment.bottomRight, colors: HlBrand.header),
            borderRadius: BorderRadius.vertical(bottom: Radius.circular(24)),
          ),
          child: Row(children: <Widget>[
            HlIconButton(icon: FluentIcons.arrow_left_24_regular, label: tr('Back'), dark: true, onPressed: () => goBack(context, routeName)),
            const SizedBox(width: 4),
            Expanded(
              child: Text(title, maxLines: 2, overflow: TextOverflow.ellipsis, style: const TextStyle(color: Colors.white, fontSize: 20, fontWeight: FontWeight.w900, height: 1.15, letterSpacing: -0.3)),
            ),
            if (actions.isNotEmpty)
              IconTheme(
                data: const IconThemeData(color: Colors.white),
                child: DefaultTextStyle.merge(style: const TextStyle(color: Colors.white), child: Row(mainAxisSize: MainAxisSize.min, children: actions)),
              )
            else if (pose != null)
              SizedBox(height: 60, width: 60, child: MascotView(pose: pose, size: 60, motion: MascotMotion.popIn)),
          ]),
        ),
        Expanded(child: body),
      ]),
      bottomNavigationBar: bottom == null
          ? null
          : Container(
              padding: EdgeInsets.fromLTRB(t.space.lg, t.space.md, t.space.lg, t.space.md + MediaQuery.paddingOf(context).bottom),
              decoration: BoxDecoration(
                color: t.colors.surface,
                borderRadius: const BorderRadius.vertical(top: Radius.circular(24)),
                boxShadow: <BoxShadow>[BoxShadow(color: HlBrand.indigo.withValues(alpha: 0.08), blurRadius: 16, offset: const Offset(0, -4))],
              ),
              child: bottom,
            ),
    );
  }
}

/// pageMascot is the mascot pose each page shows in its header (pages not listed show none).
const Map<String, String> pageMascot = <String, String>{
  'coins': MascotPose.wallet,
  'addresses': MascotPose.selectAddress,
  'refunds': MascotPose.returnRefund,
  'privacy': MascotPose.secureCheckout,
  'notifications': MascotPose.notifications,
  'subscriptions': MascotPose.subscription,
  'wishlist': MascotPose.wishlist,
  'orders': MascotPose.orderHistory,
  'order': MascotPose.orderHistory,
  'track': MascotPose.liveTracking,
  'pay': MascotPose.upiPayment,
  'checkout': MascotPose.secureCheckout,
  'prescriptions': MascotPose.pharmacy,
  'category': MascotPose.browseCategories,
  'campaign': MascotPose.festiveSale,
  'support': MascotPose.customerSupport,
  'ticket': MascotPose.customerSupport,
  'refer': MascotPose.referEarn,
  'devices': MascotPose.secureCheckout,
  'alerts': MascotPose.priceDrop,
  'safety': MascotPose.customerSupport,
  'offers': MascotPose.offersCoupons,
  'tag': MascotPose.searchBrowse,
  'society': MascotPose.community,
  'rider_dues': MascotPose.upiPayment,
  'shared': MascotPose.liveTracking,
};

/// NotFoundPage is the one view for anything that is not there: an old link, a removed product, or a
/// service that is not shown here. It never says why (a switched-off service must look exactly like
/// a page that never existed).
class NotFoundPage extends StatelessWidget {
  /// Creates the page. [routeName] decides where Back goes.
  const NotFoundPage({super.key, required this.routeName});

  /// routeName is the route that was opened.
  final String routeName;

  @override
  Widget build(BuildContext context) => PageFrame(
        title: '',
        routeName: routeName,
        body: Center(
          child: StateMessage(
            key: const ValueKey<String>('not-found'),
            lottieKey: 'all.empty_search',
            title: tr('We could not find that page.'),
            body: tr('The link may be old. Everything open near you is on Home.'),
            action: tr('Go home'),
            onAction: () => GoRouter.of(context).go('/home'),
          ),
        ),
      );
}

/// Loaded is the kit's loader (skeleton after 250 ms, calm error with Try again).
typedef Loaded<T> = HlLoaded<T>;

/// ErrorMessage is the kit's calm error message.
typedef ErrorMessage = HlErrorMessage;

/// errorText is the message to show for a failure.
String errorText(Object e) => e is ApiError ? e.message : tr('Something went wrong. Please try again.');

/// statusWords is the customer's wording for an order status.
String statusWords(String status) => switch (status) {
      'payment_pending' => tr('Waiting for payment'),
      'placed' => tr('Order placed'),
      'accepted' => tr('Confirmed by the store'),
      'packing' => tr('Being packed'),
      'ready' => tr('Packed and ready'),
      'assigned' => tr('Rider assigned'),
      'picked_up' => tr('On the way'),
      'arriving' => tr('Arriving now'),
      'delivered' => tr('Delivered'),
      'rated' || 'settled' => tr('Completed'),
      'cancelled' => tr('Cancelled'),
      'started' || 'in_progress' => tr('In progress'),
      'completed' => tr('Completed'),
      _ => status.replaceAll('_', ' '),
    };

/// statusColour is a status's colour on the pill.
Color statusColour(HlThemeData t, String status) => switch (status) {
      'cancelled' => t.colors.danger,
      'payment_pending' => t.colors.warning,
      'delivered' || 'rated' || 'settled' || 'completed' => t.colors.success,
      _ => t.colors.link,
    };

/// paymentWords names a payment method.
String paymentWords(String method) => switch (method) {
      'upi_store' => tr('UPI to the store'),
      'upi_at_door' => tr('UPI at the door'),
      'upi_platform' => 'UPI',
      'cash' => tr('Cash on delivery'),
      'razorpay' => tr('Card or net banking'),
      'zoho' => tr('Pay online'),
      _ => method.replaceAll('_', ' '),
    };

/// placeLabel shows a saved place's label ("Home", "Work", "Other" are stored in English and
/// shown in the chosen language; a label the person typed is shown as typed).
String placeLabel(String label) => trIn('address', label);

/// invoiceKindWords names an invoice kind.
String invoiceKindWords(String kind) => switch (kind) {
      'goods' => tr('Tax invoice'),
      'platform_fees' => tr('HyperLocall fees'),
      'credit_note' => tr('Credit note'),
      'credits_usage' => tr('Coins used'),
      'order_summary' => tr('Order summary'),
      _ => kind.replaceAll('_', ' '),
    };

/// conditionWords names a product's condition (only non-new items show one).
String conditionWords(String condition) => switch (condition) {
      'open_box' => tr('Open box'),
      _ => condition.replaceAll('_', ' '),
    };

/// vehicleWords names a rider's vehicle class.
String vehicleWords(String vehicle) => switch (vehicle) {
      'bicycle' => tr('Bicycle'),
      'bike' => tr('Bike'),
      'three_wheeler' => tr('Three-wheeler'),
      'mini_truck' => tr('Mini truck'),
      _ => vehicle.replaceAll('_', ' '),
    };

/// coinReasonWords names a coins history line.
String coinReasonWords(String reason) => switch (reason) {
      'earn' => tr('Earned on an order'),
      'spend' => tr('Used on an order'),
      'expire' => tr('Expired'),
      'reverse_earn' => tr('Taken back (order returned)'),
      'refund_spend' => tr('Given back (order cancelled)'),
      'adjust' => tr('Adjusted by support'),
      _ => reason.replaceAll('_', ' '),
    };

/// paymentIcon is a payment method's symbol (UPI app icons are never bundled).
IconData paymentIcon(String method) => switch (method) {
      'cash' => FluentIcons.payment_24_regular,
      'razorpay' => FluentIcons.payment_24_regular,
      'zoho' => FluentIcons.globe_24_regular,
      'upi_at_door' => FluentIcons.qr_code_24_regular,
      _ => FluentIcons.building_bank_24_regular,
    };

/// parseTime reads a server time (null when missing or bad), in local time.
DateTime? parseTime(Object? v) => v is String ? DateTime.tryParse(v)?.toLocal() : null;

/// whenText is a short "3 Dec, 5:40 PM" for a server time.
String whenText(Object? v) {
  final DateTime? d = parseTime(v);
  return d == null ? '' : '${formatDate(d)}, ${formatTime(d)}';
}
