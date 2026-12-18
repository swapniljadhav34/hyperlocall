// The mascot's poses: the 99 keys the server lists in /v1/mascot (x-mascot-keys in the contracts),
// in sheet order. Every pose is bundled at 512 px in assets/mascot/; the five big moments also at
// 1024 px in assets/mascot/hd/. The poses are the artist's exact images: never redraw them.

/// MascotPose names every bundled pose.
abstract final class MascotPose {
  /// login welcome.
  static const String loginWelcome = 'login_welcome';

  /// best deals.
  static const String bestDeals = 'best_deals';

  /// offers coupons.
  static const String offersCoupons = 'offers_coupons';

  /// cart checkout.
  static const String cartCheckout = 'cart_checkout';

  /// payment successful.
  static const String paymentSuccessful = 'payment_successful';

  /// order placed.
  static const String orderPlaced = 'order_placed';

  /// packing order.
  static const String packingOrder = 'packing_order';

  /// order in transit.
  static const String orderInTransit = 'order_in_transit';

  /// live tracking.
  static const String liveTracking = 'live_tracking';

  /// out for delivery.
  static const String outForDelivery = 'out_for_delivery';

  /// order delivered.
  static const String orderDelivered = 'order_delivered';

  /// rate review.
  static const String rateReview = 'rate_review';

  /// search browse.
  static const String searchBrowse = 'search_browse';

  /// empty cart.
  static const String emptyCart = 'empty_cart';

  /// wishlist.
  static const String wishlist = 'wishlist';

  /// flash sale.
  static const String flashSale = 'flash_sale';

  /// wallet.
  static const String wallet = 'wallet';

  /// refer earn.
  static const String referEarn = 'refer_earn';

  /// order cancelled.
  static const String orderCancelled = 'order_cancelled';

  /// return refund.
  static const String returnRefund = 'return_refund';

  /// customer support.
  static const String customerSupport = 'customer_support';

  /// out of stock.
  static const String outOfStock = 'out_of_stock';

  /// no internet.
  static const String noInternet = 'no_internet';

  /// notifications.
  static const String notifications = 'notifications';

  /// home explore.
  static const String homeExplore = 'home_explore';

  /// browse categories.
  static const String browseCategories = 'browse_categories';

  /// my account.
  static const String myAccount = 'my_account';

  /// select address.
  static const String selectAddress = 'select_address';

  /// promo applied.
  static const String promoApplied = 'promo_applied';

  /// price drop.
  static const String priceDrop = 'price_drop';

  /// delivery delayed.
  static const String deliveryDelayed = 'delivery_delayed';

  /// buy again.
  static const String buyAgain = 'buy_again';

  /// order history.
  static const String orderHistory = 'order_history';

  /// secure checkout.
  static const String secureCheckout = 'secure_checkout';

  /// send as gift.
  static const String sendAsGift = 'send_as_gift';

  /// vip member.
  static const String vipMember = 'vip_member';

  /// fashion store.
  static const String fashionStore = 'fashion_store';

  /// electronics store.
  static const String electronicsStore = 'electronics_store';

  /// courier service.
  static const String courierService = 'courier_service';

  /// food delivery.
  static const String foodDelivery = 'food_delivery';

  /// electrician.
  static const String electrician = 'electrician';

  /// plumber.
  static const String plumber = 'plumber';

  /// grocery store.
  static const String groceryStore = 'grocery_store';

  /// pharmacy.
  static const String pharmacy = 'pharmacy';

  /// pet store.
  static const String petStore = 'pet_store';

  /// hardware store.
  static const String hardwareStore = 'hardware_store';

  /// bakery.
  static const String bakery = 'bakery';

  /// gift shop.
  static const String giftShop = 'gift_shop';

  /// printing store.
  static const String printingStore = 'printing_store';

  /// subscription.
  static const String subscription = 'subscription';

  /// bulk order.
  static const String bulkOrder = 'bulk_order';

  /// auction.
  static const String auction = 'auction';

  /// exchange offer.
  static const String exchangeOffer = 'exchange_offer';

  /// replacement.
  static const String replacement = 'replacement';

  /// pre order.
  static const String preOrder = 'pre_order';

  /// event tickets.
  static const String eventTickets = 'event_tickets';

  /// beauty store.
  static const String beautyStore = 'beauty_store';

  /// home decor.
  static const String homeDecor = 'home_decor';

  /// sports store.
  static const String sportsStore = 'sports_store';

  /// toy store.
  static const String toyStore = 'toy_store';

  /// truck booking.
  static const String truckBooking = 'truck_booking';

  /// laundry.
  static const String laundry = 'laundry';

  /// salon.
  static const String salon = 'salon';

  /// home cleaning.
  static const String homeCleaning = 'home_cleaning';

  /// ac repair.
  static const String acRepair = 'ac_repair';

  /// carpenter.
  static const String carpenter = 'carpenter';

  /// stationery.
  static const String stationery = 'stationery';

  /// dairy.
  static const String dairy = 'dairy';

  /// auto service.
  static const String autoService = 'auto_service';

  /// water can.
  static const String waterCan = 'water_can';

  /// bill payment.
  static const String billPayment = 'bill_payment';

  /// community.
  static const String community = 'community';

  /// otp verification.
  static const String otpVerification = 'otp_verification';

  /// upi payment.
  static const String upiPayment = 'upi_payment';

  /// payment failed.
  static const String paymentFailed = 'payment_failed';

  /// loading please wait.
  static const String loadingPleaseWait = 'loading_please_wait';

  /// no search results.
  static const String noSearchResults = 'no_search_results';

  /// location permission.
  static const String locationPermission = 'location_permission';

  /// app update.
  static const String appUpdate = 'app_update';

  /// schedule delivery.
  static const String scheduleDelivery = 'schedule_delivery';

  /// voice search.
  static const String voiceSearch = 'voice_search';

  /// scan barcode.
  static const String scanBarcode = 'scan_barcode';

  /// maintenance.
  static const String maintenance = 'maintenance';

  /// festive sale.
  static const String festiveSale = 'festive_sale';

  /// new order alert.
  static const String newOrderAlert = 'new_order_alert';

  /// store open.
  static const String storeOpen = 'store_open';

  /// store closed.
  static const String storeClosed = 'store_closed';

  /// inventory.
  static const String inventory = 'inventory';

  /// sales analytics.
  static const String salesAnalytics = 'sales_analytics';

  /// earnings.
  static const String earnings = 'earnings';

  /// rider on duty.
  static const String riderOnDuty = 'rider_on_duty';

  /// order accepted.
  static const String orderAccepted = 'order_accepted';

  /// reached store.
  static const String reachedStore = 'reached_store';

  /// at doorstep.
  static const String atDoorstep = 'at_doorstep';

  /// handover.
  static const String handover = 'handover';

  /// kyc verified.
  static const String kycVerified = 'kyc_verified';

  /// scooter ride.
  static const String scooterRide = 'scooter_ride';

  /// waving hello.
  static const String wavingHello = 'waving_hello';

  /// carrying box.
  static const String carryingBox = 'carrying_box';

  /// all lists every bundled pose, in sheet order.
  static const List<String> all = <String>[
    'login_welcome',
    'best_deals',
    'offers_coupons',
    'cart_checkout',
    'payment_successful',
    'order_placed',
    'packing_order',
    'order_in_transit',
    'live_tracking',
    'out_for_delivery',
    'order_delivered',
    'rate_review',
    'search_browse',
    'empty_cart',
    'wishlist',
    'flash_sale',
    'wallet',
    'refer_earn',
    'order_cancelled',
    'return_refund',
    'customer_support',
    'out_of_stock',
    'no_internet',
    'notifications',
    'home_explore',
    'browse_categories',
    'my_account',
    'select_address',
    'promo_applied',
    'price_drop',
    'delivery_delayed',
    'buy_again',
    'order_history',
    'secure_checkout',
    'send_as_gift',
    'vip_member',
    'fashion_store',
    'electronics_store',
    'courier_service',
    'food_delivery',
    'electrician',
    'plumber',
    'grocery_store',
    'pharmacy',
    'pet_store',
    'hardware_store',
    'bakery',
    'gift_shop',
    'printing_store',
    'subscription',
    'bulk_order',
    'auction',
    'exchange_offer',
    'replacement',
    'pre_order',
    'event_tickets',
    'beauty_store',
    'home_decor',
    'sports_store',
    'toy_store',
    'truck_booking',
    'laundry',
    'salon',
    'home_cleaning',
    'ac_repair',
    'carpenter',
    'stationery',
    'dairy',
    'auto_service',
    'water_can',
    'bill_payment',
    'community',
    'otp_verification',
    'upi_payment',
    'payment_failed',
    'loading_please_wait',
    'no_search_results',
    'location_permission',
    'app_update',
    'schedule_delivery',
    'voice_search',
    'scan_barcode',
    'maintenance',
    'festive_sale',
    'new_order_alert',
    'store_open',
    'store_closed',
    'inventory',
    'sales_analytics',
    'earnings',
    'rider_on_duty',
    'order_accepted',
    'reached_store',
    'at_doorstep',
    'handover',
    'kyc_verified',
    'scooter_ride',
    'waving_hello',
    'carrying_box',
  ];

  /// hd lists the poses also bundled at 1024 px (splash, add-to-cart, delivered).
  static const Set<String> hd = <String>{scooterRide, wavingHello, carryingBox, cartCheckout, orderDelivered};

  /// forService is the pose that stands for a service tab (the category poses).
  static String forService(String key) => switch (key) {
        'all' => homeExplore,
        'essentials' => groceryStore,
        'grocery' => groceryStore,
        'electronics' => electronicsStore,
        'fashion' => fashionStore,
        'home' => homeDecor,
        'stationery_toys' => toyStore,
        'parcel' => courierService,
        'printing' => printingStore,
        'grooming' => salon,
        'beauty' => beautyStore,
        'repairs' => acRepair,
        'healthcare' => pharmacy,
        'pharmacy' => pharmacy,
        'garden_farm' => groceryStore,
        'transport' => truckBooking,
        'scrap' => carryingBox,
        'pet_care' => petStore,
        'food' => foodDelivery,
        'bakery' => bakery,
        'dairy' => dairy,
        'laundry' => laundry,
        'cleaning' => homeCleaning,
        'home_services' => homeCleaning,
        'sports' => sportsStore,
        'gifts' => giftShop,
        'water' => waterCan,
        'bills' => billPayment,
        'auto' => autoService,
        'legal_docs' => kycVerified,
        'community' => community,
        _ => homeExplore,
      };
}

/// mascotAsset is the bundled file for [key] (the 1024 px copy when [hd] and one exists).
String mascotAsset(String key, {bool hd = false}) =>
    hd && MascotPose.hd.contains(key) ? 'packages/hl_kit/assets/mascot/hd/$key.webp' : 'packages/hl_kit/assets/mascot/$key.webp';

/// poseForMoment is the mascot pose shown for an app moment ("cust.basket.empty",
/// "partner.order.new_alert"). Every moment in every app has one: the mascot is the only art.
String poseForMoment(String key) => switch (key) {
      'splash' || 'background_day' || 'background_night' => MascotPose.wavingHello,
      'loader' || 'all.pull_refresh' => MascotPose.loadingPleaseWait,
      'celebration' || 'all.success_tick' => MascotPose.orderDelivered,
      'close_signout' || 'close_day' || 'close_shift' => MascotPose.wavingHello,
      'all.empty_search' => MascotPose.noSearchResults,
      'all.error' => MascotPose.customerSupport,
      'all.offline' => MascotPose.noInternet,
      'all.otp_sent' || 'all.otp_verified' => MascotPose.otpVerification,
      'all.perm_location' => MascotPose.locationPermission,
      'all.perm_notifications' => MascotPose.notifications,
      'all.perm_camera' => MascotPose.scanBarcode,
      'all.maintenance' => MascotPose.maintenance,
      'all.update' || 'all.update_required' => MascotPose.appUpdate,
      'cust.onboard.local_shops' => MascotPose.loginWelcome,
      'cust.onboard.fast_delivery' => MascotPose.scooterRide,
      'cust.onboard.live_tracking' => MascotPose.liveTracking,
      'cust.browse.no_stores_nearby' => MascotPose.storeClosed,
      'cust.basket.empty' => MascotPose.emptyCart,
      'cust.basket.coupon_applied' => MascotPose.promoApplied,
      'cust.loc.pin_drop' || 'cust.loc.address_saved' => MascotPose.selectAddress,
      'cust.loc.area_not_served' => MascotPose.locationPermission,
      'cust.wishlist.heart' => MascotPose.wishlist,
      'cust.store.closed' => MascotPose.storeClosed,
      'cust.pay.success' => MascotPose.paymentSuccessful,
      'cust.pay.upi_waiting' => MascotPose.upiPayment,
      'cust.pay.processing' || 'cust.pay.pending_confirmation' => MascotPose.loadingPleaseWait,
      'cust.pay.failed' => MascotPose.paymentFailed,
      'cust.order.placed' => MascotPose.orderPlaced,
      'cust.order.delivered' || 'cust.track.delivered' => MascotPose.orderDelivered,
      'cust.order.cancelled' || 'cust.after.cancel_done' => MascotPose.orderCancelled,
      'cust.track.confirmed' => MascotPose.orderAccepted,
      'cust.track.packing' || 'cust.track.preparing' => MascotPose.packingOrder,
      'cust.track.scheduled' => MascotPose.scheduleDelivery,
      'cust.track.arriving' => MascotPose.atDoorstep,
      'cust.track.delayed' => MascotPose.deliveryDelayed,
      'cust.track.signal_lost' => MascotPose.noInternet,
      'cust.track.ride_mini_truck' => MascotPose.truckBooking,
      'cust.after.refund_done' || 'cust.after.refund_processing' => MascotPose.returnRefund,
      'cust.after.return_scheduled' || 'cust.after.return_received' => MascotPose.returnRefund,
      'cust.after.exchange_swap' => MascotPose.exchangeOffer,
      'cust.after.rating_stars' || 'cust.after.tip_thanks' => MascotPose.rateReview,
      'cust.acct.coins_earned' => MascotPose.wallet,
      'cust.acct.refer_friend' => MascotPose.referEarn,
      'cust.acct.data_export_ready' || 'cust.acct.account_deleted' => MascotPose.myAccount,
      'cust.elec.serial_verified' || 'cust.elec.unbox' => MascotPose.electronicsStore,
      'cust.parcel.box_sealed' || 'cust.parcel.proof_photo' => MascotPose.courierService,
      'cust.print.uploading' || 'cust.print.printing' => MascotPose.printingStore,
      'cust.garden.sprout' => MascotPose.homeDecor,
      'cust.move.loading' || 'cust.move.unloading' => MascotPose.truckBooking,
      'cust.book.confirmed' => MascotPose.orderAccepted,
      'cust.book.pro_on_the_way' => MascotPose.scooterRide,
      'cust.book.in_progress_grooming' => MascotPose.salon,
      'cust.book.in_progress_repairs' => MascotPose.electrician,
      'cust.book.in_progress_pet_care' => MascotPose.petStore,
      'cust.book.in_progress_legal_docs' => MascotPose.kycVerified,
      'cust.book.in_progress_community' => MascotPose.community,
      'cust.book.extras_approval' => MascotPose.notifications,
      'cust.book.done_guarantee' => MascotPose.orderDelivered,
      'cust.scrap.weighing' => MascotPose.carryingBox,
      'cust.scrap.paid' => MascotPose.paymentSuccessful,
      'cust.rx.scan_upload' || 'cust.rx.pharmacist_review' || 'cust.rx.approved' || 'cust.rx.needs_change' => MascotPose.pharmacy,
      'cust.tab.scrap' => MascotPose.carryingBox,
      'partner.store.shutter' => MascotPose.storeOpen,
      'partner.order.new_alert' || 'partner.job.new_request' => MascotPose.newOrderAlert,
      'partner.order.accepted' => MascotPose.orderAccepted,
      'partner.pack.scan_ok' => MascotPose.scanBarcode,
      'partner.pack.handover' => MascotPose.handover,
      'partner.stock.low' || 'partner.ai.po_ready' => MascotPose.inventory,
      'partner.pos.sale_done' || 'partner.pos.sync' => MascotPose.salesAnalytics,
      'partner.return.claim' => MascotPose.returnRefund,
      'partner.payout.sent' => MascotPose.earnings,
      'partner.licence.upload' || 'partner.kyc.review' || 'partner.kyc.approved' => MascotPose.kycVerified,
      'partner.job.photos' => MascotPose.scanBarcode,
      'pilot.duty.go_online' || 'pilot.duty.searching' => MascotPose.riderOnDuty,
      'pilot.integrity.check' || 'pilot.docs.review' || 'pilot.docs.approved' => MascotPose.kycVerified,
      'pilot.offer.incoming' => MascotPose.newOrderAlert,
      'pilot.trip.pickup_verified' => MascotPose.reachedStore,
      'pilot.trip.delivered' => MascotPose.orderDelivered,
      'pilot.trip.customer_unreachable' => MascotPose.atDoorstep,
      'pilot.cash.limit_reached' || 'pilot.cash.deposited' || 'pilot.earn.coins_up' => MascotPose.earnings,
      'pilot.break.tea' => MascotPose.wavingHello,
      'pilot.training.done' => MascotPose.vipMember,
      'pilot.sos.active' => MascotPose.customerSupport,
      'admin.empty' => MascotPose.noSearchResults,
      'admin.publish_done' => MascotPose.orderDelivered,
      'admin.sentinel.heartbeat' => MascotPose.salesAnalytics,
      String k when k.startsWith('cust.tab.') => MascotPose.forService(k.substring(9)),
      String k when k.startsWith('cust.track.ride_') => MascotPose.scooterRide,
      _ => MascotPose.homeExplore,
    };
