package mascot

// Keys are the poses the apps bundle, in sheet order (01-96 from the labelled sheets, then the
// three large poses). The Flutter kit's pose catalogue (kit/lib/src/mascot/poses.dart) lists the
// same keys; a test keeps them equal.
var Keys = []string{
	"login_welcome", "best_deals", "offers_coupons", "cart_checkout", "payment_successful", "order_placed",
	"packing_order", "order_in_transit", "live_tracking", "out_for_delivery", "order_delivered", "rate_review",
	"search_browse", "empty_cart", "wishlist", "flash_sale", "wallet", "refer_earn",
	"order_cancelled", "return_refund", "customer_support", "out_of_stock", "no_internet", "notifications",
	"home_explore", "browse_categories", "my_account", "select_address", "promo_applied", "price_drop",
	"delivery_delayed", "buy_again", "order_history", "secure_checkout", "send_as_gift", "vip_member",
	"fashion_store", "electronics_store", "courier_service", "food_delivery", "electrician", "plumber",
	"grocery_store", "pharmacy", "pet_store", "hardware_store", "bakery", "gift_shop",
	"printing_store", "subscription", "bulk_order", "auction", "exchange_offer", "replacement",
	"pre_order", "event_tickets", "beauty_store", "home_decor", "sports_store", "toy_store",
	"truck_booking", "laundry", "salon", "home_cleaning", "ac_repair", "carpenter",
	"stationery", "dairy", "auto_service", "water_can", "bill_payment", "community",
	"otp_verification", "upi_payment", "payment_failed", "loading_please_wait", "no_search_results", "location_permission",
	"app_update", "schedule_delivery", "voice_search", "scan_barcode", "maintenance", "festive_sale",
	"new_order_alert", "store_open", "store_closed", "inventory", "sales_analytics", "earnings",
	"rider_on_duty", "order_accepted", "reached_store", "at_doorstep", "handover", "kyc_verified",
	"scooter_ride", "waving_hello", "carrying_box",
}

// Bundled is Keys as a set.
var Bundled = func() map[string]bool {
	m := make(map[string]bool, len(Keys))
	for _, k := range Keys {
		m[k] = true
	}
	return m
}()
