// The animated mascot intents: 96 more poses cut from the "animated muscket" sheets (tools/mascot_cut/
// intent_cut.py), bundled at 512 px in assets/mascot/intents/. Each has a name for the moment it
// stands for and the motion that suits it (a loader pulses, an alert wiggles, a scooter zooms).
// The pictures are the artist's exact images: only motion is added in code, never redrawing.

import 'mascot_view.dart';

/// MascotIntent is one animated intent: [key] is the bundled file name, [name] says what it is for.
class MascotIntent {
  const MascotIntent(this.key, this.name, this.motion);

  /// key is the file stem and the MascotView pose key ("intent_52").
  final String key;

  /// name is the moment it stands for.
  final String name;

  /// motion is how it moves by default.
  final MascotMotion motion;

  /// all lists the 96 intents in sheet order (number = index + 1).
  static const List<MascotIntent> all = <MascotIntent>[
    // page 1: welcome, help, system moments
    MascotIntent('intent_01', 'welcome', MascotMotion.float),
    MascotIntent('intent_02', 'secure_login', MascotMotion.float),
    MascotIntent('intent_03', 'location_pin', MascotMotion.bounce),
    MascotIntent('intent_04', 'searching', MascotMotion.float),
    MascotIntent('intent_05', 'running', MascotMotion.zoom),
    MascotIntent('intent_06', 'help_call', MascotMotion.wiggle),
    MascotIntent('intent_07', 'no_results', MascotMotion.wiggle),
    MascotIntent('intent_08', 'no_internet', MascotMotion.wiggle),
    MascotIntent('intent_09', 'something_wrong', MascotMotion.wiggle),
    MascotIntent('intent_10', 'map_directions', MascotMotion.float),
    MascotIntent('intent_11', 'update_available', MascotMotion.bounce),
    MascotIntent('intent_12', 'notification_bell', MascotMotion.wiggle),
    MascotIntent('intent_13', 'wishlist_heart', MascotMotion.pulse),
    MascotIntent('intent_14', 'rate_star', MascotMotion.bounce),
    MascotIntent('intent_15', 'share_gift', MascotMotion.bounce),
    MascotIntent('intent_16', 'write_feedback', MascotMotion.float),
    MascotIntent('intent_17', 'safe_secure', MascotMotion.pulse),
    MascotIntent('intent_18', 'night_lantern', MascotMotion.float),
    MascotIntent('intent_19', 'under_work', MascotMotion.wiggle),
    MascotIntent('intent_20', 'open_door', MascotMotion.float),
    // page 2: shops and categories
    MascotIntent('intent_21', 'grocery_basket', MascotMotion.float),
    MascotIntent('intent_22', 'fresh_produce', MascotMotion.float),
    MascotIntent('intent_23', 'hot_food', MascotMotion.float),
    MascotIntent('intent_24', 'bakery', MascotMotion.float),
    MascotIntent('intent_25', 'dairy', MascotMotion.float),
    MascotIntent('intent_26', 'pharmacy', MascotMotion.float),
    MascotIntent('intent_27', 'shopping_bags', MascotMotion.bounce),
    MascotIntent('intent_28', 'electronics', MascotMotion.float),
    MascotIntent('intent_29', 'parcels', MascotMotion.float),
    MascotIntent('intent_30', 'pet_care', MascotMotion.float),
    MascotIntent('intent_31', 'gifts_flowers', MascotMotion.float),
    MascotIntent('intent_32', 'printing', MascotMotion.float),
    MascotIntent('intent_33', 'stationery', MascotMotion.float),
    MascotIntent('intent_34', 'beauty', MascotMotion.float),
    MascotIntent('intent_35', 'home_decor', MascotMotion.float),
    MascotIntent('intent_36', 'sports', MascotMotion.bounce),
    MascotIntent('intent_37', 'baby_toys', MascotMotion.float),
    MascotIntent('intent_38', 'sweets_box', MascotMotion.float),
    MascotIntent('intent_39', 'drinks', MascotMotion.float),
    MascotIntent('intent_40', 'bulk_order', MascotMotion.float),
    // page 3: cart, payment, delivery
    MascotIntent('intent_41', 'cart', MascotMotion.float),
    MascotIntent('intent_42', 'coupon', MascotMotion.bounce),
    MascotIntent('intent_43', 'wallet_coins', MascotMotion.bounce),
    MascotIntent('intent_44', 'qr_pay', MascotMotion.pulse),
    MascotIntent('intent_45', 'cash', MascotMotion.float),
    MascotIntent('intent_46', 'payment_processing', MascotMotion.pulse),
    MascotIntent('intent_47', 'payment_failed', MascotMotion.wiggle),
    MascotIntent('intent_48', 'order_confirmed', MascotMotion.bounce),
    MascotIntent('intent_49', 'store_open', MascotMotion.bounce),
    MascotIntent('intent_50', 'packing', MascotMotion.wiggle),
    MascotIntent('intent_51', 'verified', MascotMotion.pulse),
    MascotIntent('intent_52', 'scooter_delivery', MascotMotion.zoom),
    MascotIntent('intent_53', 'truck_delivery', MascotMotion.zoom),
    MascotIntent('intent_54', 'doorbell', MascotMotion.bounce),
    MascotIntent('intent_55', 'handover_box', MascotMotion.float),
    MascotIntent('intent_56', 'delayed', MascotMotion.wiggle),
    MascotIntent('intent_57', 'cancelled', MascotMotion.wiggle),
    MascotIntent('intent_58', 'refund', MascotMotion.float),
    MascotIntent('intent_59', 'thank_you', MascotMotion.pulse),
    MascotIntent('intent_60', 'buy_again', MascotMotion.float),
    // page 4: services and staff
    MascotIntent('intent_61', 'electrician', MascotMotion.float),
    MascotIntent('intent_62', 'plumber', MascotMotion.float),
    MascotIntent('intent_63', 'ac_repair', MascotMotion.float),
    MascotIntent('intent_64', 'cleaning', MascotMotion.wiggle),
    MascotIntent('intent_65', 'carpenter', MascotMotion.float),
    MascotIntent('intent_66', 'toolbox', MascotMotion.float),
    MascotIntent('intent_67', 'laundry', MascotMotion.float),
    MascotIntent('intent_68', 'salon', MascotMotion.float),
    MascotIntent('intent_69', 'vehicle_wash', MascotMotion.wiggle),
    MascotIntent('intent_70', 'water_can', MascotMotion.float),
    MascotIntent('intent_71', 'pest_control', MascotMotion.float),
    MascotIntent('intent_72', 'painting', MascotMotion.float),
    MascotIntent('intent_73', 'taxi', MascotMotion.zoom),
    MascotIntent('intent_74', 'bill_payment', MascotMotion.float),
    MascotIntent('intent_75', 'tickets', MascotMotion.float),
    MascotIntent('intent_76', 'schedule', MascotMotion.float),
    MascotIntent('intent_77', 'announcement', MascotMotion.wiggle),
    MascotIntent('intent_78', 'sync', MascotMotion.pulse),
    MascotIntent('intent_79', 'shopkeeper', MascotMotion.float),
    MascotIntent('intent_80', 'support_headset', MascotMotion.float),
    // page 5: rewards, seasons, festivals
    MascotIntent('intent_81', 'vip_crown', MascotMotion.pulse),
    MascotIntent('intent_82', 'deals_and_coins', MascotMotion.bounce),
    MascotIntent('intent_83', 'flash_deal', MascotMotion.pulse),
    MascotIntent('intent_84', 'coins_rain', MascotMotion.bounce),
    MascotIntent('intent_85', 'birthday', MascotMotion.bounce),
    MascotIntent('intent_86', 'rainy_day', MascotMotion.float),
    MascotIntent('intent_87', 'summer', MascotMotion.float),
    MascotIntent('intent_88', 'winter', MascotMotion.float),
    MascotIntent('intent_89', 'diwali', MascotMotion.pulse),
    MascotIntent('intent_90', 'holi', MascotMotion.bounce),
    MascotIntent('intent_91', 'eid_lantern', MascotMotion.pulse),
    MascotIntent('intent_92', 'christmas', MascotMotion.bounce),
    MascotIntent('intent_93', 'new_year', MascotMotion.bounce),
    MascotIntent('intent_94', 'independence_day', MascotMotion.float),
    MascotIntent('intent_95', 'cricket', MascotMotion.bounce),
    MascotIntent('intent_96', 'launch_rocket', MascotMotion.zoom),
  ];

  /// keys is every intent key.
  static final Set<String> keys = <String>{for (final MascotIntent i in all) i.key};

  static final Map<String, MascotIntent> _byKey = <String, MascotIntent>{for (final MascotIntent i in all) i.key: i};
  static final Map<String, MascotIntent> _byName = <String, MascotIntent>{for (final MascotIntent i in all) i.name: i};

  /// of finds an intent by its key ("intent_52") or its name ("scooter_delivery"); null if unknown.
  static MascotIntent? of(String keyOrName) => _byKey[keyOrName] ?? _byName[keyOrName];
}

/// mascotIntentAsset is the bundled file for an intent key.
String mascotIntentAsset(String key) => 'packages/hl_kit/assets/mascot/intents/$key.webp';
