// Where each service opens, by its vertical shell (kit `verticalOf`): Retail opens the service page
// (aisle, pedestal, rows or frosted layouts), Booking the booking flow (Community its own page with
// the coordinator and supplies), Mobility the logistics flow, Scrap the pickup flow, and Directory
// the business list with Call and WhatsApp. Rentals and cabs are not offered at all (owner
// decisions) and never reach this point.

import 'package:hl_kit/hl_kit.dart';

/// bookingServices are services booked by time slot (MASTER_PROMPT 5.8).
const Set<String> bookingServices = <String>{'grooming', 'repairs', 'pet_care', 'legal_docs', 'community'};

/// logisticsServices are services that move things from A to B.
const Set<String> logisticsServices = <String>{'parcel', 'transport'};

/// tabRoute is the path that opens [tab] in its vertical shell.
String tabRoute(ServiceTab tab) {
  switch (verticalOf(tab)) {
    case Vertical.directory:
      return '/directory/${tab.key}';
    case Vertical.scrap:
      return '/scrap';
    case Vertical.mobility:
      return '/parcel/${tab.key}';
    case Vertical.booking:
    case Vertical.docs:
      return tab.key == 'community' ? '/community' : '/book/${tab.key}';
    case Vertical.retail:
      return '/service/${tab.key}';
  }
}

/// serviceRoute is the path that opens the service [key] when only the key is known (links in
/// banners): it assumes the transactional mode; screens with the tab use [tabRoute].
String serviceRoute(String key) {
  if (key == 'community') {
    return '/community';
  }
  if (bookingServices.contains(key)) {
    return '/book/$key';
  }
  if (logisticsServices.contains(key)) {
    return '/parcel/$key';
  }
  if (key == 'scrap') {
    return '/scrap';
  }
  return '/service/$key';
}

/// orderRoute is the page for an order of [kind]: bookings and scrap pickups show their pass, others
/// their detail.
String orderRoute(String id, String kind) => switch (kind) {
      'booking' => '/booking/$id',
      'scrap' => '/scrap/pickup/$id',
      _ => '/order/$id',
    };
