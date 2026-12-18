// The Pilot app's shared state: the services, the pilot's profile, the open offer, the active jobs,
// return legs, tokens, planned routes, the cash pocket, the location sharer, and small word helpers.
// Screens read these through Riverpod. Every line the pilot reads goes through tr() (English,
// Hindi, Marathi).

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:hl_kit/hl_kit.dart';

import 'location.dart';

/// servicesProvider holds HlServices; main() overrides it with the started services.
final Provider<HlServices> servicesProvider = Provider<HlServices>((Ref ref) => throw StateError('servicesProvider must be overridden'));

/// apiProvider is a shortcut to the API client.
final Provider<HlApi> apiProvider = Provider<HlApi>((Ref ref) => ref.watch(servicesProvider).api);

/// locationSourceProvider reads the phone's position (tests override it with a fake).
final Provider<LocationSource> locationSourceProvider = Provider<LocationSource>((Ref ref) => GeoLocationSource());

/// sharerProvider sends the position to the server while the pilot is on duty or on a job.
final Provider<LocationSharer> sharerProvider = Provider<LocationSharer>((Ref ref) {
  final LocationSharer sharer = LocationSharer(source: ref.watch(locationSourceProvider), services: ref.watch(servicesProvider));
  ref.onDispose(sharer.stop);
  return sharer;
});

/// meProvider is the pilot's profile ({pilot, documents, vehicle_on_file, vehicle_classes, job_types}).
final FutureProvider<Map<String, dynamic>> meProvider = FutureProvider<Map<String, dynamic>>((Ref ref) async {
  final HlServices s = ref.watch(servicesProvider);
  await s.ensureAccess();
  return s.api.get('/v1/pilot/me');
});

/// offersProvider is the pilot's open offer (the server sends at most one).
final FutureProvider<List<Map<String, dynamic>>> offersProvider =
    FutureProvider<List<Map<String, dynamic>>>((Ref ref) => ref.watch(apiProvider).getList('/v1/pilot/offers', 'offers'));

/// jobsProvider is the pilot's active orders and the stops of the trip ({jobs, stops}).
final FutureProvider<Map<String, dynamic>> jobsProvider = FutureProvider<Map<String, dynamic>>((Ref ref) => ref.watch(apiProvider).get('/v1/pilot/jobs'));

/// myReturnsProvider is the return pickups this pilot claimed and has not yet handed to the store.
final FutureProvider<List<Map<String, dynamic>>> myReturnsProvider =
    FutureProvider<List<Map<String, dynamic>>>((Ref ref) => ref.watch(apiProvider).getList('/v1/pilot/returns', 'returns'));

/// nearReturnsProvider is approved return pickups near the pilot that nobody has taken yet (only
/// asked for while the pilot is online; returns of a hidden service never come back).
final FutureProvider<List<Map<String, dynamic>>> nearReturnsProvider = FutureProvider<List<Map<String, dynamic>>>((Ref ref) async {
  final LocationFix? here = await ref.watch(locationSourceProvider).current();
  if (here == null) {
    return <Map<String, dynamic>>[];
  }
  return ref.watch(apiProvider).getList('/v1/pilot/returns/available', 'returns', query: <String, Object?>{'lat': here.lat, 'lng': here.lng});
});

/// creditsProvider is the pilot's dispatch tokens ({credit_paise, held_paise, free_paise,
/// fee_per_job_paise, low, topup_min_paise, topup_max_paise, topups}).
final FutureProvider<Map<String, dynamic>> creditsProvider = FutureProvider<Map<String, dynamic>>((Ref ref) => ref.watch(apiProvider).get('/v1/pilot/credits'));

/// tripsProvider is the pilot's planned and active routes.
final FutureProvider<List<Map<String, dynamic>>> tripsProvider =
    FutureProvider<List<Map<String, dynamic>>>((Ref ref) => ref.watch(apiProvider).getList('/v1/pilot/trips', 'trips'));

/// cashProvider is the cash pocket ({held_paise, limit_paise, limit_reached, to_deposit, deposits}).
final FutureProvider<Map<String, dynamic>> cashProvider = FutureProvider<Map<String, dynamic>>((Ref ref) => ref.watch(apiProvider).get('/v1/pilot/cash'));

/// pilotOf is the pilot record inside the profile answer.
Map<String, dynamic> pilotOf(Map<String, dynamic>? me) => asMap(me?['pilot']);

/// demandProvider is where orders were placed in the last 30 minutes near the pilot (counts only).
final FutureProvider<Map<String, dynamic>> demandProvider = FutureProvider<Map<String, dynamic>>((Ref ref) => ref.watch(apiProvider).get('/v1/pilot/demand'));

/// serviceName is a service's name in the pilot's language ({key, name_en, name_hi, name_mr}).
String serviceName(Object? service) {
  final Map<String, dynamic> s = asMap(service);
  return Localised.fromJson(<String, String>{'en': asString(s['name_en']), 'hi': asString(s['name_hi']), 'mr': asString(s['name_mr'])}).of(langCode);
}

/// vehicleWords names a vehicle class.
String vehicleWords(String c) => switch (c) {
      'bicycle' => tr('Bicycle'),
      'bike' => tr('Bike or scooter'),
      'three_wheeler' => tr('Three-wheeler'),
      'mini_truck' => tr('Mini truck'),
      _ => c.replaceAll('_', ' '),
    };

/// vehicleIcon is a vehicle class's symbol.
IconData vehicleIcon(String c) => switch (c) {
      'bicycle' => FluentIcons.vehicle_bicycle_24_regular,
      'bike' => FluentIcons.vehicle_motorcycle_24_regular,
      'three_wheeler' => FluentIcons.vehicle_cab_24_regular,
      'mini_truck' => FluentIcons.vehicle_truck_profile_24_regular,
      _ => FluentIcons.directions_24_regular,
    };

/// heavyVehicle tells whether a vehicle class carries big loads (helpers, several stops).
bool heavyVehicle(String c) => c == 'three_wheeler' || c == 'mini_truck';

/// jobStatusWords is the pilot's wording for an order status.
String jobStatusWords(String status) => switch (status) {
      'accepted' || 'packing' => tr('Store is packing'),
      'ready' => tr('Ready to pick up'),
      'picked_up' => tr('On the way'),
      'arriving' => tr('At the customer'),
      'returning_to_sender' => tr('Back to the sender'),
      _ => status.replaceAll('_', ' '),
    };

/// beforePickup tells whether the order is still at the store.
bool beforePickup(String status) => status == 'accepted' || status == 'packing' || status == 'ready';

/// mapsLink is a Google Maps directions link for the pilot's vehicle (opened in the maps app).
String mapsLink(double lat, double lng, String vehicle) {
  final String mode = switch (vehicle) {
    'bicycle' => 'bicycling',
    'bike' => 'two-wheeler',
    _ => 'driving',
  };
  return 'https://www.google.com/maps/dir/?api=1&destination=$lat,$lng&travelmode=$mode';
}

/// latLngOf reads a {lat, lng} map (null when missing or 0,0).
LatLng? latLngOf(Object? v) {
  final Map<String, dynamic> m = asMap(v);
  final double lat = (m['lat'] as num?)?.toDouble() ?? 0;
  final double lng = (m['lng'] as num?)?.toDouble() ?? 0;
  return lat == 0 && lng == 0 ? null : LatLng(lat, lng);
}

/// parseTime reads a server time in local time (null when missing).
DateTime? parseTime(Object? v) => v is String ? DateTime.tryParse(v)?.toLocal() : null;

/// whenText is "3 Dec, 5:40 pm" for a server time.
String whenText(Object? v) {
  final DateTime? d = parseTime(v);
  return d == null ? '' : '${formatDate(d)}, ${formatTime(d)}';
}

/// tokenWords says what a job uses from the pilot's tokens.
String tokenWords(int paise) => paise <= 0 ? tr('Uses no tokens') : tr('Uses {amount} of your tokens on delivery', {'amount': formatRupees(paise)});
