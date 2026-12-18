// The Partner app's shared state: the services, who is signed in and for which store, the order
// board, and small word helpers. Screens read these through Riverpod providers.

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:hl_kit/hl_kit.dart';

/// servicesProvider holds HlServices; main() overrides it with the started services.
final Provider<HlServices> servicesProvider = Provider<HlServices>((Ref ref) => throw StateError('servicesProvider must be overridden'));

/// apiProvider is a shortcut to the API client.
final Provider<HlApi> apiProvider = Provider<HlApi>((Ref ref) => ref.watch(servicesProvider).api);

/// meProvider is the signed-in partner and where they are working: the token's context (partner_id,
/// store_id, role) merged with that place's names and statuses (business_name, partner_status,
/// store_name, store_status), plus every place they can switch to (`places`), businesses they own
/// with no store yet (`drafts`) and what they may do at this store (`permissions`).
final FutureProvider<Map<String, dynamic>> meProvider = FutureProvider<Map<String, dynamic>>((Ref ref) async {
  final HlServices s = ref.watch(servicesProvider);
  await s.ensureAccess();
  final Map<String, dynamic> out = await s.api.get('/v1/partner/me');
  final Map<String, dynamic> current = asMap(out['current']);
  final List<Map<String, dynamic>> places = asMapList(out['places']);
  final List<Map<String, dynamic>> drafts = asMapList(out['businesses_without_store']);
  final String store = asString(current['store_id']), partner = asString(current['partner_id']);
  final Map<String, dynamic> here = places.firstWhere(
      (Map<String, dynamic> p) => store.isNotEmpty ? asString(p['store_id']) == store : asString(p['partner_id']) == partner,
      orElse: () => drafts.firstWhere((Map<String, dynamic> d) => asString(d['partner_id']) == partner, orElse: () => <String, dynamic>{}));
  return <String, dynamic>{
    ...here,
    ...current,
    if (asString(current['business_name']).isEmpty) 'business_name': asString(here['business_name']),
    'places': places,
    'drafts': drafts,
    'permissions': asMap(out['permissions']),
  };
});

/// isOwner tells whether the signed-in person owns the business (owner-only screens).
bool isOwner(Map<String, dynamic> me) => asString(me['role']) == 'owner';

/// canManage tells whether the person is an owner or a manager.
bool canManage(Map<String, dynamic> me) => <String>{'owner', 'manager'}.contains(asString(me['role']));

/// myServicesProvider is the services this store may work in right now (the switchboard decides:
/// an off service is never listed, so its menus, tiles and pages do not exist here).
final FutureProvider<List<Map<String, dynamic>>> myServicesProvider =
    FutureProvider<List<Map<String, dynamic>>>((Ref ref) => ref.watch(apiProvider).getList('/v1/partner/services', 'services'));

/// creditsProvider is the store's prepaid tokens: balance, dues, top-up limits and recent top-ups.
final FutureProvider<Map<String, dynamic>> creditsProvider = FutureProvider<Map<String, dynamic>>((Ref ref) => ref.watch(apiProvider).get('/v1/partner/credits'));

/// refundsProvider is the refunds the store owes customers directly (and recent paid ones).
final FutureProvider<List<Map<String, dynamic>>> refundsProvider =
    FutureProvider<List<Map<String, dynamic>>>((Ref ref) => ref.watch(apiProvider).getList('/v1/partner/refunds', 'refunds'));

/// returnsProvider is the store's returns (to review, to inspect, and the last 30 days).
final FutureProvider<List<Map<String, dynamic>>> returnsProvider =
    FutureProvider<List<Map<String, dynamic>>>((Ref ref) => ref.watch(apiProvider).getList('/v1/partner/returns', 'returns'));

/// depositsProvider is cash riders deposited with the store (owners and managers; empty for staff).
final FutureProvider<List<Map<String, dynamic>>> depositsProvider = FutureProvider<List<Map<String, dynamic>>>((Ref ref) async {
  try {
    return await ref.watch(apiProvider).getList('/v1/partner/cash-deposits', 'deposits');
  } on ApiError catch (e) {
    if (e.status == 403) {
      return <Map<String, dynamic>>[];
    }
    rethrow;
  }
});

/// storeProvider is the store's settings and state (open, busy, can sell).
final FutureProvider<Map<String, dynamic>> storeProvider = FutureProvider<Map<String, dynamic>>((Ref ref) async {
  final Map<String, dynamic> out = await ref.watch(apiProvider).get('/v1/partner/store');
  return asMap(out['store']);
});

/// todayProvider is the day's summary: what to fix now, open campaigns, rating and pack time.
final FutureProvider<Map<String, dynamic>> todayProvider = FutureProvider<Map<String, dynamic>>((Ref ref) => ref.watch(apiProvider).get('/v1/partner/today'));

/// boardProvider lists the store's goods orders (newest first, up to 200).
final FutureProvider<List<Map<String, dynamic>>> boardProvider =
    FutureProvider<List<Map<String, dynamic>>>((Ref ref) => ref.watch(apiProvider).getList('/v1/partner/orders', 'orders'));

/// posDayProvider is today's counter sales by payment method.
final FutureProvider<Map<String, dynamic>> posDayProvider = FutureProvider<Map<String, dynamic>>((Ref ref) => ref.watch(apiProvider).get('/v1/partner/pos/day'));

/// bookingsProvider lists the business's booked jobs (a professional sees their own and new ones
/// nobody has taken). Read only when a booking service is visible to the store.
final FutureProvider<List<Map<String, dynamic>>> bookingsProvider =
    FutureProvider<List<Map<String, dynamic>>>((Ref ref) => ref.watch(apiProvider).getList('/v1/partner/bookings', 'bookings'));

/// bookingProvider is one booked job as the business sees it.
final bookingProvider = FutureProvider.family<Map<String, dynamic>, String>(
    (Ref ref, String id) async => asMap((await ref.watch(apiProvider).get('/v1/partner/bookings/${Uri.encodeComponent(id)}'))['booking']));

/// scrapPickupsProvider lists the dealer's scrap pickups. Read only when Scrap is visible to the store.
final FutureProvider<List<Map<String, dynamic>>> scrapPickupsProvider =
    FutureProvider<List<Map<String, dynamic>>>((Ref ref) => ref.watch(apiProvider).getList('/v1/partner/scrap/pickups', 'pickups'));

/// scrapPickupProvider is one scrap pickup as the dealer sees it.
final scrapPickupProvider = FutureProvider.family<Map<String, dynamic>, String>(
    (Ref ref, String id) async => asMap((await ref.watch(apiProvider).get('/v1/partner/scrap/pickups/${Uri.encodeComponent(id)}'))['pickup']));

/// refreshWork forgets the bookings and scrap pickups so open pages read them again (live events).
void refreshWork(WidgetRef ref) {
  ref.invalidate(bookingsProvider);
  ref.invalidate(bookingProvider);
  ref.invalidate(scrapPickupsProvider);
  ref.invalidate(scrapPickupProvider);
}

/// newStatuses are orders waiting for the store to accept.
const Set<String> newStatuses = <String>{'placed'};

/// packingStatuses are accepted orders being packed.
const Set<String> packingStatuses = <String>{'accepted', 'packing'};

/// readyStatuses are packed orders waiting for the rider.
const Set<String> readyStatuses = <String>{'ready'};

/// statusWords is the store's wording for an order status.
String statusWords(String status) => switch (status) {
      'payment_pending' => tr('Waiting for payment'),
      'placed' => tr('New'),
      'accepted' => tr('Accepted'),
      'packing' => tr('Packing'),
      'ready' => tr('Ready for pickup'),
      'assigned' => tr('Rider assigned'),
      'picked_up' => tr('Picked up'),
      'arriving' => tr('Arriving'),
      'delivered' || 'rated' || 'settled' => tr('Delivered'),
      'cancelled' => tr('Cancelled'),
      'returning_to_store' || 'returning' => tr('Coming back to you'),
      _ => status.replaceAll('_', ' '),
    };

/// statusColour is a status's colour on its pill.
Color statusColour(HlThemeData t, String status) => switch (status) {
      'placed' => t.colors.accent,
      'cancelled' => t.colors.danger,
      'payment_pending' => t.colors.warning,
      'delivered' || 'rated' || 'settled' => t.colors.success,
      _ => t.colors.link,
    };

/// parseTime reads a server time in local time (null when missing).
DateTime? parseTime(Object? v) => v is String ? DateTime.tryParse(v)?.toLocal() : null;

/// whenText is "3 Dec, 5:40 pm" for a server time.
String whenText(Object? v) {
  final DateTime? d = parseTime(v);
  return d == null ? '' : '${formatDate(d)}, ${formatTime(d)}';
}
