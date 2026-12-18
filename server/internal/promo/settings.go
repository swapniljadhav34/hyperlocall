package promo

import "hyperlocall/internal/settings"

// The merchandising settings (docs/BACKEND_MERCHANDISING.md). They live here because both the
// pricing side (promotions, the basket) and the merchandising pages read them. None is a constant in
// code; every change is audited by the settings store.
const (
	SettingTagsPerProductMax     = "merch.tags_per_product_max"
	SettingMaxTotalDiscountBP    = "merch.max_total_discount_bp"
	SettingStoreMaxDiscountBP    = "merch.store_max_discount_bp"
	SettingMinPriceFloorPaise    = "merch.min_price_floor_paise"
	SettingMRPLockDays           = "merch.mrp_lock_days"
	SettingPageCacheSeconds      = "merch.page_cache_seconds"
	SettingStoreSectionApproval  = "merch.store_section_approval"
	SettingMaxSponsoredPerPage   = "merch.max_sponsored_per_page"
	SettingCPCFloorPaise         = "merch.cpc_floor_paise"
	SettingAttributionDays       = "merch.attribution_days"
	SettingPushPerUserPerDay     = "merch.push_per_user_per_day"
	SettingLapsedDays            = "merch.lapsed_days"
	SettingAdGSTRateBP           = "ads.gst_rate_bp"
	SettingBrandTDSRateBP        = "brands.tds_rate_bp"
	SettingBrandTopupMinPaise    = "brands.topup_min_paise"
	SettingBrandTopupMaxPaise    = "brands.topup_max_paise"
	SettingClearanceExpiryDays   = "merch.clearance_expiry_days"
	SettingBackInStockDays       = "merch.back_in_stock_days"
	SettingSponsoredPerPageItems = 24 // the plan's "2 per 24 items": the page size the limit is counted against
)

// init registers the settings.
func init() {
	const g = "Merchandising"
	settings.Register(
		settings.Def{Key: SettingTagsPerProductMax, Group: g, Kind: settings.KindNumber, Default: "8", Min: 1, Max: 30,
			Label: "#tags per product", Help: "The most #tags a product may carry."},
		settings.Def{Key: SettingMaxTotalDiscountBP, Group: g, Kind: settings.KindNumber, Unit: "bp", Default: "9000", Min: 0, Max: 9500,
			Label: "Largest total promotion discount", Help: "All automatic promotions together never take more than this share off the price."},
		settings.Def{Key: SettingStoreMaxDiscountBP, Group: g, Kind: settings.KindNumber, Unit: "bp", Default: "5000", Min: 0, Max: 9000,
			Label: "Largest promotion a store may run", Help: "Stores cannot propose a bigger discount than this on their own promotions."},
		settings.Def{Key: SettingMinPriceFloorPaise, Group: g, Kind: settings.KindNumber, Unit: "paise", Default: "100", Min: 1, Max: 100000,
			Label: "Lowest price after promotions", Help: "No promotion takes a price below this."},
		settings.Def{Key: SettingMRPLockDays, Group: g, Kind: settings.KindNumber, Unit: "days", Default: "30", Min: 0, Max: 365,
			Label: "MRP lock before a promotion", Help: "A promotion is refused if the MRP of anything it covers went up in this many days before it starts (no MRP inflation; CCPA 2023, Legal Metrology). (Lawyer)"},
		settings.Def{Key: SettingPageCacheSeconds, Group: g, Kind: settings.KindNumber, Unit: "seconds", Default: "60", Min: 0, Max: 3600,
			Label: "Page cache", Help: "How long a resolved home, store or category page is kept. Any change to its promotions clears it."},
		settings.Def{Key: SettingStoreSectionApproval, Group: g, Kind: settings.KindBool, Default: "true",
			Label: "Review store sections with new pictures", Help: "On: a store's hand-picked section with a new picture waits for review. Rule and #tag sections never wait."},
		settings.Def{Key: SettingMaxSponsoredPerPage, Group: g, Kind: settings.KindNumber, Default: "2", Min: 0, Max: 6,
			Label: "Ads per 24 listed items", Help: "Sponsored products shown per 24 items of a list. Every ad is labelled \"Ad\". 0 = no sponsored products."},
		settings.Def{Key: SettingCPCFloorPaise, Group: g, Kind: settings.KindNumber, Unit: "paise", Default: "200", Min: 1, Max: 100000,
			Label: "Lowest cost per click", Help: "The smallest bid a sponsored product may make, and the price when it has no competitor."},
		settings.Def{Key: SettingAttributionDays, Group: g, Kind: settings.KindNumber, Unit: "days", Default: "7", Min: 1, Max: 30,
			Label: "Attribution window", Help: "An order within this many days of a click on a Studio block or an ad counts as its conversion."},
		settings.Def{Key: SettingPushPerUserPerDay, Group: g, Kind: settings.KindNumber, Default: "1", Min: 0, Max: 5,
			Label: "Campaign notifications per customer per day", Help: "Only to customers who agreed to offers; never in quiet hours. 0 = none."},
		settings.Def{Key: SettingLapsedDays, Group: g, Kind: settings.KindNumber, Unit: "days", Default: "60", Min: 7, Max: 365,
			Label: "A customer is lapsed after", Help: "Days since the last delivered order after which \"lapsed\" promotions reach them."},
		settings.Def{Key: SettingClearanceExpiryDays, Group: g, Kind: settings.KindNumber, Unit: "days", Default: "7", Min: 1, Max: 90,
			Label: "Near expiry", Help: "A batch expiring within this many days counts as clearance stock."},
		settings.Def{Key: SettingBackInStockDays, Group: g, Kind: settings.KindNumber, Unit: "days", Default: "7", Min: 1, Max: 60,
			Label: "\"Back in stock\" for", Help: "How long a product counts as back in stock after it sold out."},
		settings.Def{Key: SettingAdGSTRateBP, Group: "Ads", Kind: settings.KindNumber, Unit: "bp", Default: "1800", Min: 0, Max: 4000,
			Label: "GST on ad income", Help: "GST charged on every ad charge, on top of the bid. (CA)"},
		settings.Def{Key: SettingBrandTDSRateBP, Group: "Ads", Kind: settings.KindNumber, Unit: "bp", Default: "0", Min: 0, Max: 2000,
			Label: "TDS on brand payments", Help: "Shown on brand wallet statements; the brand deducts it when it pays. (CA)"},
		settings.Def{Key: SettingBrandTopupMinPaise, Group: "Ads", Kind: settings.KindNumber, Unit: "paise", Default: "100000", Min: 100, Max: 100000000,
			Label: "Smallest brand wallet top-up", Help: "In paise (100000 = ₹1,000)."},
		settings.Def{Key: SettingBrandTopupMaxPaise, Group: "Ads", Kind: settings.KindNumber, Unit: "paise", Default: "100000000", Min: 100, Max: 10000000000,
			Label: "Largest brand wallet top-up", Help: "In paise (100000000 = ₹10,00,000)."},
	)
}
