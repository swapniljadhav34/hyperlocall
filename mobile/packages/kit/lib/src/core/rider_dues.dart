// Words for why someone owes a rider money directly (the server's pilot_direct_dues.reason).

import '../i18n/strings.dart';

/// riderDueWords says in plain words why a store or customer owes a rider: shown in the partner's
/// "What you owe riders" and the customer's "Pay your rider" lists.
String riderDueWords(String reason) => switch (reason) {
      'free_delivery' => tr('Delivery fee for a free-delivery order'),
      'trip_back' => tr('Ride back to the store'),
      'cancelled_ride' => tr('Ride for a cancelled order'),
      'return_pickup' => tr('Return pickup'),
      'rto' => tr('Parcel back to the sender'),
      'refused_at_door' => tr('Order refused at the door'),
      _ => tr('Delivery fee and tip'),
    };
