// Small pieces every customer page shares: the page frame with its back button, the loader that
// shows cached data at once and a calm message when something fails, and plain words for the
// server's status and payment keys.

import 'package:flutter/material.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import '../router.dart';

/// PageFrame is the kit's page with this app's Back rule (history first, then the route's tab).
class PageFrame extends StatelessWidget {
  /// Creates a page. [routeName] decides where Back goes when there is no history.
  const PageFrame({super.key, required this.title, required this.routeName, required this.body, this.actions = const <Widget>[], this.bottom, this.dark = false});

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

  @override
  Widget build(BuildContext context) =>
      HlPage(title: title, onBack: () => goBack(context, routeName), body: body, actions: actions, bottom: bottom, dark: dark);
}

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
      'cash' => Icons.payments_rounded,
      'razorpay' => Icons.credit_card_rounded,
      'upi_at_door' => Icons.qr_code_2_rounded,
      _ => Icons.account_balance_rounded,
    };

/// parseTime reads a server time (null when missing or bad), in local time.
DateTime? parseTime(Object? v) => v is String ? DateTime.tryParse(v)?.toLocal() : null;

/// whenText is a short "3 Dec, 5:40 PM" for a server time.
String whenText(Object? v) {
  final DateTime? d = parseTime(v);
  return d == null ? '' : '${formatDate(d)}, ${formatTime(d)}';
}
