// Read-only views of the server's answers. Each one reads its JSON tolerantly (a missing field gets
// a safe default) so a newer server never crashes an older app. Money stays in whole paise.

import 'api_client.dart';

/// MediaView is a picture, animation, 3D model or video as the server describes it (media.View).
class MediaView {
  /// Creates a view.
  const MediaView({required this.id, required this.kind, required this.url, this.blurhash = '', this.width = 0, this.height = 0, this.fallback, this.sizes = const <String, String>{}});

  /// id is the media id.
  final String id;

  /// kind is image, lottie, model (GLB) or video.
  final String kind;

  /// url is the file address (CDN for public files).
  final String url;

  /// blurhash is a tiny blurred preview (shown while loading), if any.
  final String blurhash;

  /// width and height are the original size in pixels, if known.
  final int width;

  /// height is the original height.
  final int height;

  /// fallback is the image to show where this kind cannot play (low-tier phones, broken file).
  final MediaView? fallback;

  /// sizes are smaller copies by width name ("240", "480").
  final Map<String, String> sizes;

  /// fromJson reads a media view; returns null when [j] is not an object with a url.
  static MediaView? fromJson(Object? j) {
    final Map<String, dynamic> m = asMap(j);
    if (asString(m['url']).isEmpty) {
      return null;
    }
    return MediaView(
      id: asString(m['id']),
      kind: asString(m['kind'], 'image'),
      url: asString(m['url']),
      blurhash: asString(m['blurhash']),
      width: asInt(m['width']),
      height: asInt(m['height']),
      fallback: MediaView.fromJson(m['fallback']),
      sizes: asMap(m['sizes']).map((String k, dynamic v) => MapEntry<String, String>(k, asString(v))),
    );
  }

  /// imageUrl is the best still image: this file if it is an image, else its fallback's.
  String? get imageUrl => kind == 'image' ? url : fallback?.imageUrl;

  /// sized returns the smallest copy at least [width] pixels wide (never larger than shown).
  String? sized(int width) {
    if (kind != 'image') {
      return fallback?.sized(width);
    }
    // best is the chosen width so far.
    int? best;
    for (final String key in sizes.keys) {
      final int? w = int.tryParse(key);
      if (w != null && w >= width && (best == null || w < best)) {
        best = w;
      }
    }
    return best == null ? url : sizes['$best'];
  }
}

/// Localised is text in English, Hindi and Marathi; [of] picks one with English as the fallback.
class Localised {
  /// Creates localised text.
  const Localised(this.values);

  /// values maps a language code to text.
  final Map<String, String> values;

  /// fromJson reads {"en":..,"hi":..,"mr":..}.
  factory Localised.fromJson(Object? j) =>
      Localised(asMap(j).map((String k, dynamic v) => MapEntry<String, String>(k, asString(v))));

  /// fromNames reads name_en / name_hi / name_mr fields.
  factory Localised.fromNames(Map<String, dynamic> j, [String prefix = 'name']) => Localised(<String, String>{
        'en': asString(j['${prefix}_en']),
        'hi': asString(j['${prefix}_hi']),
        'mr': asString(j['${prefix}_mr']),
      });

  /// of returns the text in [lang], or English when that is empty.
  String of(String lang) {
    final String? own = values[lang];
    return (own != null && own.isNotEmpty) ? own : (values['en'] ?? '');
  }
}

/// CategoryInfo is one category and its admin set-up (services.Category).
class CategoryInfo {
  /// Creates a category.
  const CategoryInfo({required this.id, required this.serviceKey, required this.key, required this.name, required this.layout,
      required this.salesMode, required this.returnWindowHours, required this.returnCondition, required this.razorpayEnabled,
      required this.codEnabled, required this.prescriptionRequired, required this.specTemplate, required this.parentId, this.image});

  /// id is the category id.
  final int id;

  /// serviceKey is the service it belongs to.
  final String serviceKey;

  /// key is the category's short name.
  final String key;

  /// name is the category's name in three languages.
  final Localised name;

  /// layout is aisle, pedestal, rows or frosted (the product template).
  final String layout;

  /// salesMode is product_wise, shop_wise or mixed.
  final String salesMode;

  /// returnWindowHours is how long returns are allowed (0 = none).
  final int returnWindowHours;

  /// returnCondition is the return rule, like "size_or_defect".
  final String returnCondition;

  /// razorpayEnabled is true when cards and EMI may be offered.
  final bool razorpayEnabled;

  /// codEnabled is true when cash on delivery is allowed.
  final bool codEnabled;

  /// prescriptionRequired is true for prescription medicines.
  final bool prescriptionRequired;

  /// specTemplate names the spec form, like "electronics_full".
  final String specTemplate;

  /// parentId is the parent category, if this is a sub-category.
  final int? parentId;

  /// image is the category's picture, if the admin set one.
  final MediaView? image;

  /// fromJson reads a category.
  factory CategoryInfo.fromJson(Map<String, dynamic> j) {
    final Map<String, dynamic> c = asMap(j['config']);
    return CategoryInfo(
      id: asInt(j['id']),
      serviceKey: asString(j['service_key']),
      key: asString(j['key']),
      name: Localised.fromNames(j),
      layout: asString(c['layout'], 'aisle'),
      salesMode: asString(c['sales_mode'], 'product_wise'),
      returnWindowHours: asInt(c['return_window_hours']),
      returnCondition: asString(c['return_condition']),
      razorpayEnabled: asBool(c['razorpay_enabled']),
      codEnabled: asBool(c['cod_enabled']),
      prescriptionRequired: asBool(c['prescription_required']),
      specTemplate: asString(c['spec_template']),
      parentId: j['parent_id'] == null ? null : asInt(j['parent_id']),
      image: MediaView.fromJson(j['image']),
    );
  }
}

/// HlBanner is a scheduled banner.
class HlBanner {
  /// Creates a banner.
  const HlBanner({required this.id, required this.title, required this.media, required this.link});

  /// id is the banner id.
  final String id;

  /// title is the banner's text.
  final Localised title;

  /// media is its picture or animation.
  final MediaView? media;

  /// link is where it opens (an app path like `/store/<id>`), or empty.
  final String link;

  /// fromJson reads a banner.
  factory HlBanner.fromJson(Map<String, dynamic> j) =>
      HlBanner(id: asString(j['id']), title: Localised.fromJson(j['title']), media: MediaView.fromJson(j['media']), link: asString(j['link']));
}

/// ServiceTab is one service the customer can use here (experience tabs[]).
class ServiceTab {
  /// Creates a tab.
  const ServiceTab({required this.key, required this.title, required this.accentColor, required this.soldAs, required this.icon,
      required this.testing, required this.categories, required this.banners, this.mode = 'transactional'});

  /// key is the service key, like "essentials" or "parcel".
  final String key;

  /// title is the tab's name.
  final Localised title;

  /// accentColor is the admin's colour for the tab ("#RRGGBB" or empty).
  final String accentColor;

  /// soldAs is goods, booking, logistics, rental or ride.
  final String soldAs;

  /// icon is the tab's icon, if the admin set one.
  final MediaView? icon;

  /// testing is true while the service is being tried out (a "Testing" badge is shown).
  final bool testing;

  /// mode is "transactional" (orders and payment) or "directory_lead_gen" (a listing with Call and
  /// WhatsApp only, opened in the Directory shell).
  final String mode;

  /// isDirectory is true when the service only lists businesses (no basket, no payment).
  bool get isDirectory => mode == 'directory_lead_gen';

  /// categories are the service's categories.
  final List<CategoryInfo> categories;

  /// banners are the tab's banners.
  final List<HlBanner> banners;

  /// fromJson reads a tab.
  factory ServiceTab.fromJson(Map<String, dynamic> j) => ServiceTab(
        key: asString(j['key']),
        // The start call sent {title: {en, hi, mr}}; /v1/services/visible sends name_en / name_hi / name_mr.
        title: j['title'] is Map ? Localised.fromJson(j['title']) : Localised.fromNames(j),
        accentColor: asString(j['accent_color']),
        soldAs: asString(j['sold_as'], 'goods'),
        icon: MediaView.fromJson(j['icon']),
        testing: asBool(j['testing']),
        mode: asString(j['mode'], 'transactional'),
        categories: asMapList(j['categories']).map(CategoryInfo.fromJson).toList(),
        banners: asMapList(j['banners']).map(HlBanner.fromJson).toList(),
      );
}

/// Experience is the app start call's answer (GET /v1/experience).
class Experience {
  /// Creates an experience.
  const Experience({required this.served, required this.cityId, required this.minAppVersion, required this.support,
      required this.textsVersion, required this.flags, required this.tabs});

  /// served is false when no city covers this place yet.
  final bool served;

  /// cityId is the city that covers the place (0 when not served).
  final int cityId;

  /// minAppVersion is the oldest app version allowed; older apps must update.
  final String minAppVersion;

  /// support holds the support and grievance contacts.
  final Map<String, dynamic> support;

  /// textsVersion changes when editable texts change.
  final int textsVersion;

  /// flags are the feature switches.
  final Map<String, bool> flags;

  /// tabs are the services visible here, in order (only these are ever shown).
  final List<ServiceTab> tabs;

  /// fromJson reads the start call's answer.
  factory Experience.fromJson(Map<String, dynamic> j) {
    return Experience(
      served: asBool(j['served']),
      cityId: asInt(j['city_id']),
      minAppVersion: asString(j['min_app_version'], '0.0.0'),
      support: asMap(j['support']),
      textsVersion: asInt(j['texts_version']),
      flags: asMap(j['flags']).map((String k, dynamic v) => MapEntry<String, bool>(k, v == true)),
      tabs: asMapList(j['tabs']).map(ServiceTab.fromJson).where((ServiceTab t) => !isExcludedService(t)).toList(),
    );
  }

  /// tab returns the visible tab with [key], or null when the service is hidden here.
  ServiceTab? tab(String key) {
    for (final ServiceTab t in tabs) {
      if (t.key == key) {
        return t;
      }
    }
    return null;
  }

  /// has is true when the service [key] is visible here.
  bool has(String key) => tab(key) != null;
}

/// isExcludedService is true for services this build never offers, whatever the server says.
/// HyperLocall does not offer rentals (owner decision, 2026-12-03): any rental service is dropped.
bool isExcludedService(ServiceTab t) => t.soldAs == 'rental' || t.key == 'events_rental';

/// Offer is one seller's offer for a product (catalog.Offer). The seller is always named.
class Offer {
  /// Creates an offer.
  const Offer({required this.offerId, required this.storeId, required this.storeName, required this.sellerName, required this.pricePaise,
      required this.mrpPaise, required this.discountBp, required this.condition, required this.grade, required this.gradeMeaning,
      required this.batteryHealth, required this.maxPerOrder, required this.inStock, required this.onlyLeft, required this.distanceM});

  /// offerId is what goes in the basket.
  final String offerId;

  /// storeId is the selling store.
  final String storeId;

  /// storeName is the store's name.
  final String storeName;

  /// sellerName is the legal seller (shown on product, basket, order and invoice).
  final String sellerName;

  /// pricePaise is the price.
  final int pricePaise;

  /// mrpPaise is the printed MRP.
  final int mrpPaise;

  /// discountBp is the real discount from MRP in basis points.
  final int discountBp;

  /// condition is new, open_box or refurbished.
  final String condition;

  /// grade is the open-box grade, if any.
  final String grade;

  /// gradeMeaning explains the grade in words.
  final String gradeMeaning;

  /// batteryHealth is the battery health percent for open-box devices.
  final int? batteryHealth;

  /// maxPerOrder is the most one order may hold.
  final int maxPerOrder;

  /// inStock is true when at least one is free.
  final bool inStock;

  /// onlyLeft is the real count when 5 or fewer are left (otherwise null: no fake urgency).
  final int? onlyLeft;

  /// distanceM is the store's distance from the customer.
  final int distanceM;

  /// fromJson reads an offer.
  factory Offer.fromJson(Map<String, dynamic> j) => Offer(
        offerId: asString(j['offer_id']),
        storeId: asString(j['store_id']),
        storeName: asString(j['store_name']),
        sellerName: asString(j['seller_name']),
        pricePaise: asInt(j['price_paise']),
        mrpPaise: asInt(j['mrp_paise']),
        discountBp: asInt(j['discount_bp']),
        condition: asString(j['condition'], 'new'),
        grade: asString(j['grade']),
        gradeMeaning: asString(j['grade_meaning']),
        batteryHealth: j['battery_health'] == null ? null : asInt(j['battery_health']),
        maxPerOrder: asInt(j['max_per_order'], 10),
        inStock: asBool(j['in_stock']),
        onlyLeft: j['only_left'] == null ? null : asInt(j['only_left']),
        distanceM: asInt(j['distance_m']),
      );
}

/// ProductCard is a product in a list with its best offer here.
class ProductCard {
  /// Creates a card.
  const ProductCard({required this.productId, required this.name, required this.brand, required this.unitLabel, required this.imageIds,
      required this.offer, required this.sellers, this.image, this.images = const <MediaView>[], this.diet = '', this.label, this.ratingX100 = 0, this.ratingCount = 0,
      this.sponsored = false, this.adLabel = '', this.promoTitle = '', this.dealLeft});

  /// productId is the product.
  final String productId;

  /// name is the product name.
  final String name;

  /// brand is the brand name (may be empty).
  final String brand;

  /// unitLabel is the pack size, like "500 g".
  final String unitLabel;

  /// imageIds are the product's media ids (licensed photos only).
  final List<String> imageIds;

  /// offer is the cheapest offer near the customer.
  final Offer offer;

  /// sellers is how many stores sell it nearby.
  final int sellers;

  /// image is the first photo, described inline by the server (CDN address, 320/1080 px copies,
  /// blurhash), so the card needs no lookup of its own. Null when the server sent none.
  final MediaView? image;

  /// images are up to four ready photos (the first is [image]) for the card's swipeable strip;
  /// empty when the product has at most one.
  final List<MediaView> images;

  /// diet is the food veg mark: "Veg", "Non-veg" or "Egg" (empty for anything that is not food).
  final String diet;

  /// label is the legal metrology label (MRP, net quantity, origin, maker, veg mark, FSSAI).
  final LabelFacts? label;

  /// ratingX100 is the average rating × 100 (0 = none yet); ratingCount how many rated.
  final int ratingX100;

  /// ratingCount is how many people rated it.
  final int ratingCount;

  /// sponsored marks a paid placement, shown with [adLabel] ("Ad").
  final bool sponsored;

  /// adLabel is the words on a sponsored card.
  final String adLabel;

  /// promoTitle is the live deal's name ("Flash deal"), empty when none.
  final String promoTitle;

  /// dealLeft is how many deal units are left (null when not limited).
  final int? dealLeft;

  /// fromJson reads a card. The server names the images "ImageIDs" (no JSON tag), so both
  /// spellings are read.
  factory ProductCard.fromJson(Map<String, dynamic> j) {
    final Object? images = j['image_ids'] ?? j['ImageIDs'];
    return ProductCard(
      productId: asString(j['product_id']),
      name: asString(j['name']),
      brand: asString(j['brand']),
      unitLabel: asString(j['unit_label']),
      imageIds: images is List ? images.map((dynamic e) => asString(e)).toList() : const <String>[],
      offer: Offer.fromJson(asMap(j['best_offer'])),
      sellers: asInt(j['sellers'], 1),
      image: MediaView.fromJson(j['image']),
      images: asMapList(j['images']).map(MediaView.fromJson).whereType<MediaView>().toList(),
      diet: asString(j['diet']),
      label: j['label'] is Map ? LabelFacts.fromJson(asMap(j['label'])) : null,
      ratingX100: asInt(j['rating_x100']),
      ratingCount: asInt(j['rating_count']),
      sponsored: j['sponsored'] == true,
      adLabel: asString(j['ad_label']),
      promoTitle: asString(j['promo_title']),
      dealLeft: j['deal_left'] is num ? (j['deal_left'] as num).toInt() : null,
    );
  }
}

/// LabelFacts is the legal metrology label a product card and page always show.
class LabelFacts {
  /// Creates a label.
  const LabelFacts({this.mrpPaise = 0, this.netQty = '', this.expiryOrBestBefore, this.countryOfOrigin = '', this.manufacturer = '',
      this.vegType = 'na', this.fssaiNumber = ''});

  /// mrpPaise is the maximum retail price.
  final int mrpPaise;

  /// netQty is the net quantity ("500 g").
  final String netQty;

  /// expiryOrBestBefore is the date of the stock on sale (YYYY-MM-DD), when known.
  final String? expiryOrBestBefore;

  /// countryOfOrigin is where it was made.
  final String countryOfOrigin;

  /// manufacturer is the maker or packer.
  final String manufacturer;

  /// vegType is veg, non_veg, egg or na.
  final String vegType;

  /// fssaiNumber is the selling store's FSSAI licence (food and essentials).
  final String fssaiNumber;

  /// fromJson reads a label.
  factory LabelFacts.fromJson(Map<String, dynamic> j) => LabelFacts(
        mrpPaise: asInt(j['mrp_paise']),
        netQty: asString(j['net_qty']),
        expiryOrBestBefore: j['expiry_or_best_before'] is String ? j['expiry_or_best_before'] as String : null,
        countryOfOrigin: asString(j['country_of_origin']),
        manufacturer: asString(j['manufacturer']),
        vegType: asString(j['veg_type'], 'na'),
        fssaiNumber: asString(j['fssai_number']),
      );
}

/// FeedStore is a nearby store in a tab feed.
class FeedStore {
  /// Creates a store card.
  const FeedStore({required this.storeId, required this.name, required this.sellerName, required this.ratingX100, required this.distanceM,
      required this.hero, required this.headline});

  /// storeId is the store.
  final String storeId;

  /// name is the store's name.
  final String name;

  /// sellerName is the legal seller.
  final String sellerName;

  /// ratingX100 is the rating times 100 (0 = new).
  final int ratingX100;

  /// distanceM is how far away it is.
  final int distanceM;

  /// hero is the store's approved hero media.
  final MediaView? hero;

  /// headline is the hero's line of text.
  final String headline;

  /// fromJson reads a feed store.
  factory FeedStore.fromJson(Map<String, dynamic> j) {
    final Map<String, dynamic> hero = asMap(j['hero']);
    return FeedStore(
      storeId: asString(j['store_id']),
      name: asString(j['name']),
      sellerName: asString(j['seller_name']),
      ratingX100: asInt(j['rating_x100']),
      distanceM: asInt(j['distance_m']),
      hero: MediaView.fromJson(hero['media']),
      headline: asString(hero['headline']),
    );
  }
}

/// FeeLine is one fee on a bill, with its original amount to show "₹25 → FREE" honestly.
class FeeLine {
  /// Creates a fee line.
  const FeeLine({required this.type, required this.label, required this.amountPaise, required this.originalPaise, required this.waivedReason, required this.paidTo});

  /// type is the fee type (delivery, platform, small_cart …).
  final String type;

  /// label is the fee's name for people.
  final String label;

  /// amountPaise is what the customer pays.
  final int amountPaise;

  /// originalPaise is the amount before any waiver.
  final int originalPaise;

  /// waivedReason says why it was waived, if it was.
  final String waivedReason;

  /// paidTo is "pilot" when the customer pays this fee to the pilot at the door.
  final String paidTo;

  /// fromJson reads a fee line.
  factory FeeLine.fromJson(Map<String, dynamic> j) => FeeLine(
      type: asString(j['type']),
      label: asString(j['label']),
      amountPaise: asInt(j['amount_paise']),
      originalPaise: asInt(j['original_paise']),
      waivedReason: asString(j['waived_reason']),
      paidTo: asString(j['paid_to']));
}

/// Bill is the server's priced quote (pricing.Quote). The app shows it; it never computes it.
class Bill {
  /// Creates a bill.
  const Bill({required this.raw, required this.lines, required this.fees, required this.taxes, required this.itemTotalPaise,
      required this.mrpTotalPaise, required this.discountPaise, required this.taxPaise, required this.tipPaise, required this.roundingPaise,
      required this.totalPaise, required this.savingsPaise, required this.coinsPaise, required this.previousDuesPaise,
      required this.storeTotalPaise, required this.pilotAtDoorPaise, required this.couponCode});

  /// raw is the whole answer (for fields this view does not name).
  final Map<String, dynamic> raw;

  /// lines are the priced items.
  final List<Map<String, dynamic>> lines;

  /// fees are the fees.
  final List<FeeLine> fees;

  /// taxes are the GST lines.
  final List<Map<String, dynamic>> taxes;

  /// itemTotalPaise is the items' total.
  final int itemTotalPaise;

  /// mrpTotalPaise is the items' MRP total.
  final int mrpTotalPaise;

  /// discountPaise is the coupon discount.
  final int discountPaise;

  /// taxPaise is GST added on top.
  final int taxPaise;

  /// tipPaise is the tip.
  final int tipPaise;

  /// roundingPaise is the rounding adjustment.
  final int roundingPaise;

  /// totalPaise is what the customer pays in all.
  final int totalPaise;

  /// savingsPaise is MRP savings + discount + waived fees.
  final int savingsPaise;

  /// coinsPaise is the HL coins used.
  final int coinsPaise;

  /// previousDuesPaise is an earlier unpaid cancellation charge included here.
  final int previousDuesPaise;

  /// storeTotalPaise is what is paid to the store (direct-pay model).
  final int storeTotalPaise;

  /// pilotAtDoorPaise is what is paid to the pilot at the door (direct-pay model).
  final int pilotAtDoorPaise;

  /// couponCode is the applied coupon, if any.
  final String couponCode;

  /// fromJson reads a bill.
  factory Bill.fromJson(Map<String, dynamic> j) => Bill(
        raw: j,
        lines: asMapList(j['lines']),
        fees: asMapList(j['fees']).map(FeeLine.fromJson).toList(),
        taxes: asMapList(j['taxes']),
        itemTotalPaise: asInt(j['item_total_paise']),
        mrpTotalPaise: asInt(j['mrp_total_paise']),
        discountPaise: asInt(j['discount_paise']),
        taxPaise: asInt(j['tax_paise']),
        tipPaise: asInt(j['tip_paise']),
        roundingPaise: asInt(j['rounding_paise']),
        totalPaise: asInt(j['total_paise']),
        savingsPaise: asInt(j['savings_paise']),
        coinsPaise: asInt(j['coins_paise']),
        previousDuesPaise: asInt(j['previous_dues_paise']),
        storeTotalPaise: asInt(j['store_total_paise']),
        pilotAtDoorPaise: asInt(j['pilot_at_door_paise']),
        couponCode: asString(j['coupon_code']),
      );
}
