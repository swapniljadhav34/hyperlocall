// The customer app's shared state: the services, the delivery place, the start call (experience),
// the basket, and small helpers (picture addresses, open orders). Screens read these through
// Riverpod providers.

import 'dart:convert';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:hl_kit/hl_kit.dart';

/// servicesProvider holds HlServices; main() overrides it with the started services.
final Provider<HlServices> servicesProvider = Provider<HlServices>((Ref ref) => throw StateError('servicesProvider must be overridden'));

/// apiProvider is a shortcut to the API client.
final Provider<HlApi> apiProvider = Provider<HlApi>((Ref ref) => ref.watch(servicesProvider).api);

// ---------------------------------------------------------------- the delivery place

/// Place is where the customer wants things delivered.
class Place {
  /// Creates a place.
  const Place({required this.lat, required this.lng, required this.label, this.addressId, this.detail = ''});

  /// lat and lng are the point.
  final double lat;

  /// lng is the longitude.
  final double lng;

  /// label is the short name shown in the header ("Home", "Kothrud").
  final String label;

  /// detail is the address line.
  final String detail;

  /// addressId is the saved address, when one is chosen (needed for checkout).
  final String? addressId;

  /// toJson stores the place on the phone.
  Map<String, dynamic> toJson() => <String, dynamic>{'lat': lat, 'lng': lng, 'label': label, 'detail': detail, 'address_id': addressId};

  /// fromJson reads a stored place.
  static Place? fromJson(Map<String, dynamic> j) {
    if (j['lat'] is! num || j['lng'] is! num) {
      return null;
    }
    return Place(
        lat: (j['lat'] as num).toDouble(),
        lng: (j['lng'] as num).toDouble(),
        label: asString(j['label'], 'Your place'),
        detail: asString(j['detail']),
        addressId: j['address_id'] as String?);
  }

  /// fromAddress makes a place from a saved address.
  factory Place.fromAddress(Map<String, dynamic> a) => Place(
        lat: (a['lat'] as num? ?? 0).toDouble(),
        lng: (a['lng'] as num? ?? 0).toDouble(),
        label: asString(a['label']).isEmpty ? asString(a['line2'], 'Saved address') : asString(a['label']),
        detail: <String>[asString(a['line1']), asString(a['line2']), asString(a['city'])].where((String s) => s.isNotEmpty).join(', '),
        addressId: asString(a['id']),
      );
}

/// PlaceController remembers the chosen place.
class PlaceController extends Notifier<Place?> {
  /// _key is where the place is stored on the phone.
  static const String _key = 'hl.customer.place';

  @override
  Place? build() => null;

  /// load reads the stored place at start-up.
  Future<void> load() async {
    final String? raw = await ref.read(servicesProvider).cache.read(_key);
    if (raw != null) {
      state = Place.fromJson(asMap(jsonDecode(raw)));
    }
  }

  /// choose sets and stores the place.
  Future<void> choose(Place place) async {
    state = place;
    await ref.read(servicesProvider).cache.write(_key, jsonEncode(place.toJson()));
  }
}

/// placeProvider is the chosen place (null until chosen).
final NotifierProvider<PlaceController, Place?> placeProvider = NotifierProvider<PlaceController, Place?>(PlaceController.new);

// ---------------------------------------------------------------- the start call

/// ExpState is the start call's state: cached data shows at once; live data replaces it quietly.
class ExpState {
  /// Creates a state.
  const ExpState({this.data, this.loading = false, this.error});

  /// data is the latest answer (cached or live).
  final Experience? data;

  /// loading is true while the live answer is on its way.
  final bool loading;

  /// error is the last failure (shown only when there is no data at all).
  final ApiError? error;
}

/// ExperienceController loads the start call for the chosen place.
class ExperienceController extends Notifier<ExpState> {
  @override
  ExpState build() {
    final Place? place = ref.watch(placeProvider);
    if (place != null) {
      Future<void>.microtask(() => load(place));
    }
    return const ExpState(loading: true);
  }

  /// load shows the cached answer, then asks the server.
  Future<void> load(Place place) async {
    final HlServices s = ref.read(servicesProvider);
    final Experience? cached = await s.experience.cached(place.lat, place.lng);
    if (cached != null) {
      state = ExpState(data: cached, loading: true);
    }
    try {
      await s.ensureAccess();
      final Experience live = await s.experience.fetch(place.lat, place.lng);
      state = ExpState(data: live);
      // The admin's wording for the chosen language (skipped when the version is unchanged).
      await s.strings.refresh(s.experience, live.textsVersion);
    } on ApiError catch (e) {
      state = ExpState(data: state.data, error: e);
    }
  }

  /// refresh asks again (pull to refresh).
  Future<void> refresh() async {
    final Place? place = ref.read(placeProvider);
    if (place != null) {
      await load(place);
    }
  }
}

/// experienceProvider is the start call for the chosen place.
final NotifierProvider<ExperienceController, ExpState> experienceProvider = NotifierProvider<ExperienceController, ExpState>(ExperienceController.new);

// ---------------------------------------------------------------- the basket

/// BasketLine is one product in the basket. The price is the listing price, used only for the pill's
/// running figure; the bill always comes from the server.
class BasketLine {
  /// Creates a line.
  const BasketLine({required this.offerId, required this.productId, required this.name, required this.unitLabel, required this.storeId,
      required this.storeName, required this.sellerName, required this.pricePaise, required this.qty, required this.maxPerOrder,
      this.imageId, this.substitution = 'similar', this.printJobId, this.printSummary = '', this.mrpPaise = 0});

  /// offerId is what the server prices.
  final String offerId;

  /// productId opens the product again.
  final String productId;

  /// name is the product name.
  final String name;

  /// unitLabel is the pack size.
  final String unitLabel;

  /// storeId groups lines by store (one checkout per store).
  final String storeId;

  /// storeName is the store's name.
  final String storeName;

  /// sellerName is the legal seller (always shown).
  final String sellerName;

  /// pricePaise is the listing price (display only).
  final int pricePaise;

  /// mrpPaise is the printed MRP (display only; 0 when unknown), for the struck price and savings.
  final int mrpPaise;

  /// savedPaise is what the listing price saves on the MRP for this line's quantity.
  int get savedPaise => isPrint || mrpPaise <= pricePaise ? 0 : (mrpPaise - pricePaise) * qty;

  /// qty is how many.
  final int qty;

  /// maxPerOrder is the server's per-order limit.
  final int maxPerOrder;

  /// imageId is the product picture.
  final String? imageId;

  /// substitution is what to do if it runs out: similar, none or call.
  final String substitution;

  /// printJobId is the print job this line pays for (Printing only). The server sets the quantity
  /// from the job (pages × copies), so the app never changes it.
  final String? printJobId;

  /// printSummary describes the print job for the basket ("3 pages × 2 copies, both sides").
  final String printSummary;

  /// isPrint is true for a print job line.
  bool get isPrint => printJobId != null;

  /// copyWith changes the quantity or the substitution choice.
  BasketLine copyWith({int? qty, String? substitution}) => BasketLine(
      offerId: offerId,
      productId: productId,
      name: name,
      unitLabel: unitLabel,
      storeId: storeId,
      storeName: storeName,
      sellerName: sellerName,
      pricePaise: pricePaise,
      qty: qty ?? this.qty,
      maxPerOrder: maxPerOrder,
      imageId: imageId,
      substitution: substitution ?? this.substitution,
      printJobId: printJobId,
      printSummary: printSummary,
      mrpPaise: mrpPaise);

  /// fromCard makes a line from a product card.
  factory BasketLine.fromCard(ProductCard c, int qty) => BasketLine(
      offerId: c.offer.offerId,
      productId: c.productId,
      name: c.name,
      unitLabel: c.unitLabel,
      storeId: c.offer.storeId,
      storeName: c.offer.storeName,
      sellerName: c.offer.sellerName,
      pricePaise: c.offer.pricePaise,
      mrpPaise: c.offer.mrpPaise,
      qty: qty,
      maxPerOrder: c.offer.maxPerOrder,
      imageId: c.imageIds.isNotEmpty ? c.imageIds.first : (c.image?.id.isNotEmpty ?? false ? c.image!.id : null));

  /// fromOffer makes a line from a product page's chosen offer.
  factory BasketLine.fromOffer(Map<String, dynamic> product, Offer o, int qty) {
    final List<dynamic> images = (product['image_ids'] ?? product['ImageIDs'] ?? <dynamic>[]) as List<dynamic>;
    return BasketLine(
        offerId: o.offerId,
        productId: asString(product['id']),
        name: asString(product['name']),
        unitLabel: asString(product['unit_label']),
        storeId: o.storeId,
        storeName: o.storeName,
        sellerName: o.sellerName,
        pricePaise: o.pricePaise,
        mrpPaise: o.mrpPaise,
        qty: qty,
        maxPerOrder: o.maxPerOrder,
        imageId: images.isEmpty ? null : asString(images.first));
  }
}

/// BasketController keeps the basket (in memory; a basket is short-lived).
class BasketController extends Notifier<List<BasketLine>> {
  @override
  List<BasketLine> build() => <BasketLine>[];

  /// qtyOf is how many of [offerId] are in the basket.
  int qtyOf(String offerId) {
    for (final BasketLine l in state) {
      if (l.offerId == offerId) {
        return l.qty;
      }
    }
    return 0;
  }

  /// set puts [line] at its quantity (0 removes it), never above the per-order limit. A print line
  /// keeps the page count the server worked out (it is not a shelf item with a limit).
  void set(BasketLine line) {
    final int qty = line.isPrint ? (line.qty < 0 ? 0 : line.qty) : line.qty.clamp(0, line.maxPerOrder);
    final int was = state.where((BasketLine l) => l.offerId == line.offerId).fold(0, (int n, BasketLine l) => n + l.qty);
    if (qty != was && !line.isPrint) {
      Telemetry.instance.signal(qty > was ? 'add' : 'remove', page: 'cart', productId: line.productId, storeId: line.storeId, pricePaise: line.pricePaise);
    }
    final List<BasketLine> next = <BasketLine>[for (final BasketLine l in state) if (l.offerId != line.offerId) l];
    if (qty > 0) {
      final int at = state.indexWhere((BasketLine l) => l.offerId == line.offerId);
      next.insert(at < 0 ? next.length : at.clamp(0, next.length), line.copyWith(qty: qty));
    }
    state = next;
  }

  /// setQty changes a line's quantity by offer id.
  void setQty(String offerId, int qty) {
    for (final BasketLine l in state) {
      if (l.offerId == offerId) {
        set(l.copyWith(qty: qty));
        return;
      }
    }
  }

  /// setSubstitution sets a line's out-of-stock choice.
  void setSubstitution(String offerId, String choice) {
    state = <BasketLine>[for (final BasketLine l in state) l.offerId == offerId ? l.copyWith(substitution: choice) : l];
  }

  /// clearStore empties one store's lines (after its order is placed).
  void clearStore(String storeId) => state = <BasketLine>[for (final BasketLine l in state) if (l.storeId != storeId) l];
}

/// basketProvider is the basket.
final NotifierProvider<BasketController, List<BasketLine>> basketProvider = NotifierProvider<BasketController, List<BasketLine>>(BasketController.new);

/// basketCountProvider is the number of items (drives the Basket tab's appearance and badge).
/// A print job counts as one item, whatever its page count.
final Provider<int> basketCountProvider =
    Provider<int>((Ref ref) => ref.watch(basketProvider).fold(0, (int n, BasketLine l) => n + (l.isPrint ? 1 : l.qty)));

/// PendingCoupon holds a coupon picked in the Offers tab until the next checkout uses it.
class PendingCoupon extends Notifier<String> {
  @override
  String build() => '';

  /// pick keeps [code] for the next checkout.
  void pick(String code) => state = code;

  /// take returns the kept code and forgets it (checkout applies it once).
  String take() {
    final String code = state;
    state = '';
    return code;
  }
}

/// pendingCouponProvider is the coupon picked in the Offers tab ('' when none).
final NotifierProvider<PendingCoupon, String> pendingCouponProvider = NotifierProvider<PendingCoupon, String>(PendingCoupon.new);

// ---------------------------------------------------------------- pictures by id

/// MediaCache turns media ids into views once and remembers them (product cards carry only ids).
class MediaCache {
  /// Creates a cache over [api].
  MediaCache(this.api);

  /// api reads /v1/media/{id}.
  final HlApi api;

  /// _views holds answers and requests in flight.
  final Map<String, Future<MediaView?>> _views = <String, Future<MediaView?>>{};

  /// view returns the media view for [id] (null when missing).
  Future<MediaView?> view(String id) => _views.putIfAbsent(id, () async {
        try {
          final Map<String, dynamic> out = await api.get('/v1/media/${Uri.encodeComponent(id)}');
          return MediaView.fromJson(out['media'] ?? out);
        } on ApiError {
          return null;
        }
      });
}

/// mediaCacheProvider is the shared picture cache.
final Provider<MediaCache> mediaCacheProvider = Provider<MediaCache>((Ref ref) => MediaCache(ref.watch(apiProvider)));

// ---------------------------------------------------------------- orders

/// openStatuses are order states that are still live (shown in the Home deck).
const Set<String> openStatuses = <String>{'payment_pending', 'placed', 'accepted', 'packing', 'ready', 'assigned', 'picked_up', 'arriving', 'started', 'in_progress'};

/// myOrdersProvider lists the customer's orders (newest first).
final FutureProvider<List<Map<String, dynamic>>> myOrdersProvider = FutureProvider<List<Map<String, dynamic>>>((Ref ref) async {
  final HlServices s = ref.watch(servicesProvider);
  if (!s.signedIn) {
    return <Map<String, dynamic>>[];
  }
  await s.ensureAccess();
  return s.api.getList('/v1/orders', 'orders');
});

// ---------------------------------------------------------------- wishlist

/// WishlistController remembers which products are saved, so a heart shows filled at once. The
/// server is the source of truth: it lists only products of services shown to this customer here
/// (a service switched off disappears from the wishlist completely).
class WishlistController extends Notifier<Set<String>> {
  /// _loaded is true once the saved list was read this session.
  bool _loaded = false;

  @override
  Set<String> build() => <String>{};

  /// load reads the saved products near the chosen place once (again when [force]).
  Future<List<Map<String, dynamic>>> load({bool force = false}) async {
    final Place? place = ref.read(placeProvider);
    final HlServices s = ref.read(servicesProvider);
    if (place == null || !s.signedIn) {
      return <Map<String, dynamic>>[];
    }
    final List<Map<String, dynamic>> items = await s.api.getList('/v1/me/wishlist?lat=${place.lat}&lng=${place.lng}', 'items');
    _loaded = true;
    state = items.map((Map<String, dynamic> i) => asString(i['product_id'])).toSet();
    return items;
  }

  /// ensureLoaded reads the list the first time a heart is shown.
  Future<void> ensureLoaded() async {
    if (!_loaded) {
      try {
        await load();
      } on ApiError {
        // the heart stays empty; tapping still works
      }
    }
  }

  /// toggle saves or removes [productId] (shown at once, undone if the server refuses).
  Future<void> toggle(String productId) async {
    final bool saved = state.contains(productId);
    state = saved ? (Set<String>.of(state)..remove(productId)) : (Set<String>.of(state)..add(productId));
    try {
      final String path = '/v1/me/wishlist/${Uri.encodeComponent(productId)}';
      if (saved) {
        await ref.read(apiProvider).delete(path);
      } else {
        await ref.read(apiProvider).put(path);
      }
    } on ApiError {
      state = saved ? (Set<String>.of(state)..add(productId)) : (Set<String>.of(state)..remove(productId));
      rethrow;
    }
  }
}

/// wishlistProvider is the set of saved product ids.
final NotifierProvider<WishlistController, Set<String>> wishlistProvider = NotifierProvider<WishlistController, Set<String>>(WishlistController.new);
