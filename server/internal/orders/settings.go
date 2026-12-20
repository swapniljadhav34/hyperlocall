// Package orders holds goods orders: the server-priced basket quote, placing an order (one per
// store, because each store is paid directly), the status machine, store actions (accept, reject,
// pack, substitute, ready), cancellations with stage charges (5.16.6), returns and size exchanges
// (5.16.7) and reviews. Bookings, parcels and scrap pickups are orders too (kinds.go): their own
// packages price and check them, and share this package's money path.
//
// Status machine for goods:
//
//	payment_pending → placed → accepted → packing → ready → picked_up → arriving → delivered → rated → settled
//	exceptions: cancelled (any time before pickup), returned_to_store (refused at the door).
//
// Payments (step 8) confirm prepaid orders and pay refunds; dispatch (step 9) assigns pilots and
// calls PickUp and Deliver. This package never trusts the app: every price, fee, charge and refund
// is worked out here.
package orders

import "hyperlocall/internal/settings"

// init registers the order settings. Every cancellation charge starts switched off (5.16.6); the
// suggested values in the help text are only shown in the empty form.
func init() {
	g, c, r := "Orders", "Cancellations and returns", "Cash on delivery"
	settings.Register(
		settings.Def{Key: "payments.allow_platform_collection_for_retail", Group: "Payments", Kind: settings.KindBool, Default: "false",
			Label: "Let customers pay HyperLocall by card for store orders",
			Help:  "Off (suggested): customers pay the store or pilot directly by UPI or cash, and HyperLocall never holds order money. On: Razorpay card payments reach HyperLocall first, which brings TCS under section 52 and refund duties. Ask your CA first."},
		settings.Def{Key: "orders.accept_minutes", Group: g, Kind: settings.KindNumber, Unit: "minutes", Default: "5", Min: 1, Max: 60,
			Label: "Store must accept within", Help: "Orders not accepted in time are cancelled with a full refund."},
		settings.Def{Key: "orders.payment_minutes", Group: g, Kind: settings.KindNumber, Unit: "minutes", Default: "15", Min: 3, Max: 60,
			Label: "Time to pay a prepaid order", Help: "After this an unpaid order is cancelled and its stock released."},
		settings.Def{Key: "orders.payment_claim_minutes", Group: g, Kind: settings.KindNumber, Unit: "minutes", Default: "60", Min: 15, Max: 720,
			Label: "Time for the shop to check a UPI payment",
			Help:  "When the customer's UPI app says the payment went through, the order is not cancelled at the normal pay time: the shop has this long to check its UPI account and tap Amount received. After it the order is cancelled; if the shop then finds the money, it owes it back to the customer."},
		settings.Def{Key: "orders.substitution_reply_minutes", Group: g, Kind: settings.KindNumber, Unit: "minutes", Default: "5", Min: 1, Max: 30,
			Label: "Time to answer a substitution", Help: "No answer means the item is removed and refunded."},
		settings.Def{Key: "orders.code_tries", Group: g, Kind: settings.KindNumber, Default: "5", Min: 3, Max: 10,
			Label: "Wrong delivery or pickup codes allowed", Help: "After this the code locks and support must help."},
		settings.Def{Key: "orders.high_value_cod_max_paise", Group: g, Kind: settings.KindNumber, Unit: "paise", Default: "1000000", Min: 0, Max: 100_000_000,
			Label: "Cash not offered above (high-value orders)", Help: "1000000 paise = ₹10,000. Above it only prepaid methods are offered."},

		settings.Def{Key: "cancel.packing_charge_on", Group: c, Kind: settings.KindBool, Default: "false",
			Label: "Charge for cancelling after the store accepts", Help: "Suggested: ₹0, or a small packing charge that goes to the store. Only for orders paid in advance: the store keeps it from the refund. Unpaid orders cancel free, so HyperLocall never collects it."},
		settings.Def{Key: "cancel.packing_charge_paise", Group: c, Kind: settings.KindNumber, Unit: "paise", Default: "0", Min: 0, Max: 100_000,
			Label: "Packing charge", Help: ""},
		settings.Def{Key: "cancel.first_leg_charge_on", Group: c, Kind: settings.KindBool, Default: "false",
			Label: "Charge for cancelling once a pilot is riding to the store", Help: "Suggested: the pilot's first-leg pay, for example ₹15–20. It goes to the pilot."},
		settings.Def{Key: "cancel.first_leg_charge_paise", Group: c, Kind: settings.KindNumber, Unit: "paise", Default: "0", Min: 0, Max: 100_000,
			Label: "First-leg charge", Help: ""},
		settings.Def{Key: "cancel.door_charge_on", Group: c, Kind: settings.KindBool, Default: "false",
			Label: "Charge for refusing at the door",
			Help:  "Split by work: the pilot gets the delivery fee plus the trip back (the pilot trip-back pay), the shop its part and HyperLocall its part (below). Paid in advance: the shop keeps it all from the refund, pays the pilot, and HyperLocall's part is added to the shop's dues. Not paid: the customer pays the pilot directly and HyperLocall's part goes on their next bill; the shop's part is dropped (it holds none of the customer's money). The shop does not pay a separate trip back then."},
		settings.Def{Key: "cancel.door_store_paise", Group: c, Kind: settings.KindNumber, Unit: "paise", Default: "0", Min: 0, Max: 100_000,
			Label: "Door charge: the shop's part", Help: "For packing and putting the goods back. Only from an order paid in advance."},
		settings.Def{Key: "cancel.door_platform_paise", Group: c, Kind: settings.KindNumber, Unit: "paise", Default: "0", Min: 0, Max: 100_000,
			Label: "Door charge: HyperLocall's part", Help: "HyperLocall's own fee for the failed order (GST included)."},
		settings.Def{Key: "cancel.trip_back_paise", Group: c, Kind: settings.KindNumber, Unit: "paise", Default: "0", Min: 0, Max: 100_000,
			Label: "Trip back to the store (not used)", Help: "Not used any more: the door charge uses the pilot trip-back pay (Pilots)."},
		settings.Def{Key: "delivery.platform_free_above_paise", Group: c, Kind: settings.KindNumber, Unit: "paise", Default: "0", Min: 0, Max: 10_000_000,
			Label: "HyperLocall pays the delivery fee above",
			Help:  "0 = off. At or above this item total the customer pays no delivery fee and HyperLocall pays the pilot from its own money (pilot payout). A shop's own free delivery, if lower, comes first and the shop pays."},
		settings.Def{Key: "cancel.one_free_per_customer", Group: c, Kind: settings.KindBool, Default: "false",
			Label: "Each customer's first cancellation is free", Help: ""},
		settings.Def{Key: "cancel.matching_credit", Group: c, Kind: settings.KindBool, Default: "true",
			Label: "Credit the customer when the store or platform cancels", Help: "The E-Commerce Rules allow cancellation charges only if the platform bears similar charges when it or the seller cancels. (Lawyer)"},
		settings.Def{Key: "cancel.dues_limit_paise", Group: c, Kind: settings.KindNumber, Unit: "paise", Default: "10000", Min: 0, Max: 1_000_000,
			Label: "Unpaid charges before cash is switched off", Help: "Above this a customer can still order and pay in advance, but not pay at the door."},
		settings.Def{Key: "returns.pickup_fee_paise", Group: c, Kind: settings.KindNumber, Unit: "paise", Default: "0", Min: 0, Max: 100_000,
			Label: "Return pickup fee (customer's choice)", Help: "Taken from the refund when the return is for size or a change of mind. Wrong or damaged items are refunded in full."},
		settings.Def{Key: "returns.pilot_pay_paise", Group: c, Kind: settings.KindNumber, Unit: "paise", Default: "3000", Min: 0, Max: 100_000,
			Label: "Pilot pay for a return pickup", Help: "Paid directly to the pilot: by the store on the Return OTP when the store was at fault, by the customer at pickup for size or a change of mind. Return legs use no dispatch tokens."},
		settings.Def{Key: "returns.fresh_report_hours", Group: c, Kind: settings.KindNumber, Unit: "hours", Default: "24", Min: 1, Max: 72,
			Label: "Report a wrong or damaged fresh item within", Help: ""},
		settings.Def{Key: "returns.review_above_paise", Group: c, Kind: settings.KindNumber, Unit: "paise", Default: "200000", Min: 0, Max: 100_000_000,
			Label: "Store reviews returns worth more than", Help: "Smaller returns are approved for pickup at once. 200000 paise = ₹2,000."},
		settings.Def{Key: "returns.exchange_delivery_fee_paise", Group: c, Kind: settings.KindNumber, Unit: "paise", Default: "0", Min: 0, Max: 100_000,
			Label: "Delivery fee for a size exchange", Help: "0 = the new size is delivered free. Never more than the normal delivery fee."},
		settings.Def{Key: "cancel.booking_charge_on", Group: c, Kind: settings.KindBool, Default: "false",
			Label: "Charge for cancelling a booking the business confirmed", Help: "Suggested: a small charge that goes to the business for the time it set aside. Only for bookings paid in advance: the business keeps it from the refund."},
		settings.Def{Key: "cancel.booking_charge_paise", Group: c, Kind: settings.KindNumber, Unit: "paise", Default: "0", Min: 0, Max: 100_000,
			Label: "Booking cancellation charge", Help: ""},

		settings.Def{Key: "cod.max_open_orders", Group: r, Kind: settings.KindNumber, Default: "2", Min: 1, Max: 20,
			Label: "Cash orders a customer may have open at once", Help: ""},
	)
}
