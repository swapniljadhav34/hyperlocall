// Package settle turns delivered orders, refunds and payouts into ledger entries (MASTER_PROMPT
// 5.16): what each store owes the platform (its dues), prepaid credits used against those dues,
// refunds owed to customers, pilot pay, GST and TDS payable, coins the platform paid for, and the
// nightly money-integrity checks. Every posting is a balanced ledger transaction.
package settle

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/db"
	"hyperlocall/internal/ledger"
	"hyperlocall/internal/partners"
	"hyperlocall/internal/pricecfg"
	"hyperlocall/internal/pricing"
	"hyperlocall/internal/promo"
	"hyperlocall/internal/settings"
	"hyperlocall/internal/tokens"
)

// init registers the store settlement settings (MASTER_PROMPT Appendix B, "Vendors").
func init() {
	g := "Store payments"
	settings.Register(
		settings.Def{Key: "vendor.topup_min_paise", Group: g, Kind: settings.KindNumber, Unit: "paise", Default: "50000", Min: 100, Max: 100_000_000,
			Label: "Smallest credit top-up", Help: "50000 paise = ₹500."},
		settings.Def{Key: "vendor.topup_max_paise", Group: g, Kind: settings.KindNumber, Unit: "paise", Default: "5000000", Min: 100, Max: 1_000_000_000,
			Label: "Largest credit top-up", Help: "5000000 paise = ₹50,000."},
		settings.Def{Key: "vendor.min_credit_paise", Group: g, Kind: settings.KindNumber, Unit: "paise", Default: "0", Min: -10_000_000, Max: 10_000_000,
			Label: "Lowest credit balance a store may sell with", Help: "Below this (credits minus dues) a prepaid store is hidden until it tops up. A negative value lets stores run a small tab."},
		settings.Def{Key: "vendor.low_credit_alert_paise", Group: g, Kind: settings.KindNumber, Unit: "paise", Default: "50000", Min: 0, Max: 10_000_000,
			Label: "Warn a store when credits fall below", Help: ""},
		settings.Def{Key: "vendor.dues_limit_paise", Group: g, Kind: settings.KindNumber, Unit: "paise", Default: "500000", Min: 0, Max: 100_000_000,
			Label: "Most dues an AutoPay store may build up", Help: "Above this a mandate store stops selling until the next debit."},
	)
	partners.RegisterSellCheck(sellCheck)
}

// sellCheck is the money rule for a store selling (registered with partners.RefreshCanSell): a
// prepaid store needs free credits (credits − dues − holds) at or above the minimum; an AutoPay
// store needs an active mandate and dues under the limit.
func sellCheck(ctx context.Context, q db.Querier, storeID string) (string, error) {
	var mode string
	var credit, dues int64
	if err := q.QueryRow(ctx, `SELECT settlement_mode, credit_paise, dues_paise FROM stores WHERE id::text = $1`, storeID).Scan(&mode, &credit, &dues); err != nil {
		return "", err
	}
	var minCredit, duesLimit int64
	_ = q.QueryRow(ctx, `SELECT coalesce((SELECT value FROM platform_settings WHERE key = 'vendor.min_credit_paise'), '0')::bigint,
		coalesce((SELECT value FROM platform_settings WHERE key = 'vendor.dues_limit_paise'), '500000')::bigint`).Scan(&minCredit, &duesLimit)
	if mode == "mandate" {
		var active bool
		if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM mandates WHERE store_id::text = $1 AND status = 'active')`, storeID).Scan(&active); err != nil {
			return "", err
		}
		if !active {
			return "AutoPay mandate is not active", nil
		}
		if dues > duesLimit {
			return "dues above the limit", nil
		}
		return "", nil
	}
	// Tokens on hold for accepted orders are already spoken for.
	held, err := tokens.HeldPaise(ctx, q, tokens.KindStore, storeID)
	if err != nil {
		return "", err
	}
	if credit-dues-held < minCredit {
		return "prepaid credits below the minimum", nil
	}
	return "", nil
}

// Service holds what settlement needs.
type Service struct {
	// Pool is the database.
	Pool *pgxpool.Pool
	// Settings holds the vendor settings.
	Settings *settings.Store
	// Pricing gives the SAC codes for HyperLocall's own invoices (nil = defaults).
	Pricing *pricecfg.Store
}

// quoteSettlement is the part of an order's saved bill settlement reads.
type quoteSettlement struct {
	// ItemTotalPaise is the items' value on the bill (before anything was taken off).
	ItemTotalPaise int64 `json:"item_total_paise"`
	Settlement     struct {
		CommissionPaise       int64 `json:"commission_paise"`
		StoreGrossPaise       int64 `json:"store_gross_paise"`
		GoodsGSTPaise         int64 `json:"goods_gst_paise"`
		FixedFeePaise         int64 `json:"fixed_fee_paise"`
		ShopFeePaise          int64 `json:"shop_fee_paise"`
		CommissionGSTPaise    int64 `json:"commission_gst_paise"`
		FeesPaise             int64 `json:"fees_paise"`
		FeesGSTPaise          int64 `json:"fees_gst_paise"`
		TipPaise              int64 `json:"tip_paise"`
		TDSPaise              int64 `json:"tds_paise"`
		TCSPaise              int64 `json:"tcs_paise"`
		PlatformDiscountPaise int64 `json:"platform_discount_paise"`
		PromoPlatformPaise    int64 `json:"promo_platform_paise"`
		PromoBrandPaise       int64 `json:"promo_brand_paise"`
		CoinsPaise            int64 `json:"coins_paise"`
		PreviousDuesPaise     int64 `json:"previous_dues_paise"`
		VendorDuesPaise       int64 `json:"vendor_dues_paise"`
	} `json:"settlement"`
}

// Delivered posts a delivered order's money: the store owes its dues (commission, fees, GST, TDS,
// TCS, the tip and any earlier cancellation charge, less the platform's coupon share and the coins the
// platform paid for). Items taken off before delivery (out of stock, refused substitutions, lighter
// weights) give back their share of the commission, its GST and the TDS (pricing.Reversal); any other
// change the order recorded lowers the commission. Then prepaid credits are applied. Recorded once.
func (s *Service) Delivered(ctx context.Context, tx pgx.Tx, orderID string) error {
	var storeID, kind string
	var pilotID *string
	var dues int64
	var raw []byte
	var already bool
	var removed int64 // item value taken off before delivery
	if err := tx.QueryRow(ctx, `SELECT coalesce(store_id::text, ''), kind, pilot_id::text, store_dues_paise, quote, removed_items_paise,
		EXISTS (SELECT 1 FROM ledger_entries WHERE order_id = orders.id AND memo IN ('order delivered','parcel delivered'))
		FROM orders WHERE id::text = $1`, orderID).Scan(&storeID, &kind, &pilotID, &dues, &raw, &removed, &already); err != nil {
		return err
	}
	if already {
		return nil
	}
	if kind == "parcel" {
		return parcelDelivered(ctx, tx, orderID, pilotID, raw)
	}
	var q quoteSettlement
	if err := json.Unmarshal(raw, &q); err != nil {
		return err
	}
	st := q.Settlement
	cut := pricing.Reversal(q.bill(), q.ItemTotalPaise, removed)
	adjust := dues - (st.VendorDuesPaise - cut.DuesPaise()) // any other change recorded on the order
	tipAccount := ledger.RevenueFees                        // a tip with no pilot (should not happen) stays with the platform
	if pilotID != nil {
		tipAccount = ledger.PilotPayable(*pilotID)
	}
	// Promotions the platform and brands fund lowered the store's dues: the platform's share is a
	// marketing expense, each brand's share is drawn from its wallet.
	fund, fundCut, err := promoFunding(ctx, tx, orderID, q.ItemTotalPaise, removed, st.PromoPlatformPaise, st.PromoBrandPaise)
	if err != nil {
		return err
	}
	entries := append([]ledger.Entry{
		{Account: ledger.StoreDues(storeID), AmountPaise: dues + fundCut, Memo: "order delivered"},
		{Account: ledger.RevenueCommission, AmountPaise: -(st.CommissionPaise - cut.CommissionPaise + st.FixedFeePaise + adjust), Memo: "commission"},
		{Account: ledger.GSTOutput, AmountPaise: -(st.CommissionGSTPaise - cut.CommissionGSTPaise + st.FeesGSTPaise), Memo: "GST on platform charges"},
		{Account: ledger.RevenueFees, AmountPaise: -st.FeesPaise, Memo: "delivery and platform fees"},
		{Account: ledger.TDSPayable, AmountPaise: -(st.TDSPaise - cut.TDSPaise), Memo: "TDS s.194-O"},
		{Account: ledger.TCSPayable, AmountPaise: -st.TCSPaise, Memo: "TCS s.52"},
		{Account: tipAccount, AmountPaise: -st.TipPaise, Memo: "tip"},
		{Account: ledger.ExpenseDiscounts, AmountPaise: st.PlatformDiscountPaise, Memo: "platform share of coupon"},
		{Account: ledger.Coins, AmountPaise: st.CoinsPaise, Memo: "coins used"},
		{Account: ledger.RevenueCancel, AmountPaise: -st.PreviousDuesPaise, Memo: "earlier cancellation charge"},
	}, fund...)
	if _, err := ledger.Post(ctx, tx, orderID, entries...); err != nil {
		return fmt.Errorf("settle order %s: %w", orderID, err)
	}
	if fundCut != 0 {
		// Removed items earned no promotion funding: their share is back on the store's dues.
		if _, err := tx.Exec(ctx, `UPDATE orders SET store_dues_paise = store_dues_paise + $2 WHERE id::text = $1`, orderID, fundCut); err != nil {
			return err
		}
	}
	// Section 194-O TDS is worked out now, from the seller's entity type, PAN and sales this year;
	// the store's dues are corrected for any difference from the bill's estimate.
	// Only goods and bookings are sales by the business; in a scrap pickup the customer is the seller.
	tdsDiff := int64(0) // how much the TDS worked out now differs from the bill's estimate
	if kind == "goods" || kind == "booking" {
		if tdsDiff, err = s.settleTDS(ctx, tx, orderID, storeID, st.StoreGrossPaise+st.GoodsGSTPaise-cut.GrossPaise, st.TDSPaise-cut.TDSPaise); err != nil {
			return err
		}
	}
	// A store's fee coupon (DECISIONS T47) lowers HyperLocall's fee on this order (commission, fixed
	// fee and platform fees, without GST); HyperLocall bears it as a discount. GST on the fee as
	// invoiced is unchanged (CA: a credit note may be needed).
	off, err := tokens.StoreFeeDiscount(ctx, tx, storeID, max(st.CommissionPaise-cut.CommissionPaise+st.FixedFeePaise+adjust+st.FeesPaise, 0))
	if err != nil {
		return err
	}
	if _, err := ledger.Post(ctx, tx, orderID,
		ledger.Entry{Account: ledger.ExpenseDiscounts, AmountPaise: off, Memo: "store fee coupon"},
		ledger.Entry{Account: ledger.StoreDues(storeID), AmountPaise: -off, Memo: "store fee coupon"}); err != nil {
		return err
	}
	// The order's dues column follows the ledger: the TDS correction and the fee coupon change it.
	if tdsDiff != 0 || off != 0 {
		if _, err := tx.Exec(ctx, `UPDATE orders SET store_dues_paise = store_dues_paise + $2 WHERE id::text = $1`, orderID, tdsDiff-off); err != nil {
			return err
		}
	}
	// The delivery code was accepted: the store's hold for this order is used, and the credits
	// themselves are applied to the dues just added.
	if err := tokens.ConsumeStore(ctx, tx, orderID); err != nil {
		return err
	}
	if _, err := ledger.ApplyCredits(ctx, tx, storeID, orderID); err != nil {
		return err
	}
	return partners.RefreshCanSell(ctx, tx, storeID)
}

// promoFunding returns the ledger lines for who paid for an order's promotions: the platform's share
// as a marketing expense and each brand's share from its wallet (spread over brands by what their
// uses recorded, adding up exactly). Items taken off before delivery earn no funding: cut is their
// share, which goes back on the store's dues.
func promoFunding(ctx context.Context, tx pgx.Tx, orderID string, itemTotal, removed, platform, brand int64) (entries []ledger.Entry, cut int64, err error) {
	if platform == 0 && brand == 0 {
		return nil, 0, nil
	}
	var platformCut, brandCut int64
	if removed > 0 && itemTotal > 0 {
		platformCut = platform * min(removed, itemTotal) / itemTotal
		brandCut = brand * min(removed, itemTotal) / itemTotal
	}
	entries = append(entries, ledger.Entry{Account: ledger.ExpenseDiscounts, AmountPaise: platform - platformCut, Memo: "platform share of promotions"})
	brandDue := brand - brandCut
	if brandDue == 0 {
		return entries, platformCut + brandCut, nil
	}
	byBrand, err := promo.BrandFunding(ctx, tx, orderID)
	if err != nil {
		return nil, 0, err
	}
	ids := make([]int64, 0, len(byBrand))
	weights := make([]int64, 0, len(byBrand))
	for id, paise := range byBrand {
		ids = append(ids, id)
		weights = append(weights, paise)
	}
	sortTogether(ids, weights)
	if len(ids) == 0 {
		return nil, 0, fmt.Errorf("settle order %s: a brand-funded promotion has no brand use", orderID)
	}
	for i, share := range pricing.Allocate(brandDue, weights) {
		entries = append(entries, ledger.Entry{Account: ledger.BrandWallet(ids[i]), AmountPaise: share, Memo: "brand share of promotions"})
	}
	return entries, platformCut + brandCut, nil
}

// sortTogether sorts brand ids (and their weights with them) so postings are always in the same order.
func sortTogether(ids, weights []int64) {
	for i := 1; i < len(ids); i++ {
		for j := i; j > 0 && ids[j] < ids[j-1]; j-- {
			ids[j], ids[j-1] = ids[j-1], ids[j]
			weights[j], weights[j-1] = weights[j-1], weights[j]
		}
	}
}

// parcelDelivered posts a delivered parcel: the platform sold the delivery itself, so the money it
// already holds (paid in advance, collected in cash, or paid at the door) becomes parcel revenue,
// GST payable and the pilot's tip. The pilot's pay is posted by dispatch.
func parcelDelivered(ctx context.Context, tx pgx.Tx, orderID string, pilotID *string, raw []byte) error {
	var q struct {
		ChargePaise   int64 `json:"charge_paise"`
		GSTPaise      int64 `json:"gst_paise"`
		TipPaise      int64 `json:"tip_paise"`
		RoundingPaise int64 `json:"rounding_paise"`
		TotalPaise    int64 `json:"total_paise"`
		Direct        bool  `json:"direct_pilot_pay"`
	}
	if err := json.Unmarshal(raw, &q); err != nil {
		return err
	}
	if q.Direct {
		return nil // paid straight to the pilot: HyperLocall held nothing (its fee comes from tokens)
	}
	tipAccount := ledger.RevenueParcel
	if pilotID != nil {
		tipAccount = ledger.PilotPayable(*pilotID)
	}
	_, err := ledger.Post(ctx, tx, orderID,
		ledger.Entry{Account: ledger.Unearned, AmountPaise: q.TotalPaise, Memo: "parcel delivered"},
		ledger.Entry{Account: ledger.RevenueParcel, AmountPaise: -(q.ChargePaise + q.RoundingPaise), Memo: "parcel delivery charge"},
		ledger.Entry{Account: ledger.GSTOutput, AmountPaise: -q.GSTPaise, Memo: "GST on parcel delivery"},
		ledger.Entry{Account: tipAccount, AmountPaise: -q.TipPaise, Memo: "tip"},
	)
	if err != nil {
		return fmt.Errorf("settle parcel %s: %w", orderID, err)
	}
	return nil
}

// PlatformMoneyIn records money for a platform service (a parcel) reaching the platform's bank, or
// a pilot's pocket in cash: it is held as paid in advance until the delivery.
func PlatformMoneyIn(ctx context.Context, tx pgx.Tx, orderID, account string, amountPaise int64, memo string) error {
	_, err := ledger.Post(ctx, tx, orderID,
		ledger.Entry{Account: account, AmountPaise: amountPaise, Memo: memo},
		ledger.Entry{Account: ledger.Unearned, AmountPaise: -amountPaise, Memo: "paid in advance for a platform service"})
	return err
}

// CoinsEarned records the platform's promise when coins are earned (a liability).
func CoinsEarned(ctx context.Context, tx pgx.Tx, orderID string, amountPaise int64) error {
	_, err := ledger.Post(ctx, tx, orderID,
		ledger.Entry{Account: ledger.ExpenseCoins, AmountPaise: amountPaise, Memo: "coins earned"},
		ledger.Entry{Account: ledger.Coins, AmountPaise: -amountPaise, Memo: "coins promised"})
	return err
}

// bill returns the parts of the saved settlement that pricing.Reversal needs.
func (q quoteSettlement) bill() pricing.Settlement {
	st := q.Settlement
	return pricing.Settlement{CommissionPaise: st.CommissionPaise, CommissionGSTPaise: st.CommissionGSTPaise, TDSPaise: st.TDSPaise,
		StoreGrossPaise: st.StoreGrossPaise, GoodsGSTPaise: st.GoodsGSTPaise}
}

// returnShare is HyperLocall's share of returned items on one order: the commission and its GST in
// proportion to the bill, and the 194-O TDS (and gross sales) in proportion to what was worked out at
// delivery.
type returnShare struct {
	StoreID                   string
	CommissionPaise, GSTPaise int64
	TDSPaise, GrossPaise      int64
	PartnerID, FY             string
	HasTDSLine                bool
}

// shareOfReturn works out returnShare for valuePaise of returned items, locking the order. ok is
// false when nothing was posted for the order (not delivered yet, not goods, no store).
func shareOfReturn(ctx context.Context, tx pgx.Tx, orderID string, valuePaise int64) (sh returnShare, ok bool, err error) {
	if valuePaise <= 0 {
		return sh, false, nil
	}
	var kind string
	var raw []byte
	var removed, returned int64
	var settled bool
	if err := tx.QueryRow(ctx, `SELECT coalesce(store_id::text, ''), kind, quote, removed_items_paise, returned_items_paise,
		EXISTS (SELECT 1 FROM ledger_entries WHERE order_id = orders.id AND memo = 'order delivered')
		FROM orders WHERE id::text = $1 FOR UPDATE`, orderID).Scan(&sh.StoreID, &kind, &raw, &removed, &returned, &settled); err != nil {
		return sh, false, err
	}
	if !settled || sh.StoreID == "" || kind != "goods" {
		return sh, false, nil // nothing was posted for this order, so there is nothing to give back
	}
	var q quoteSettlement
	if err := json.Unmarshal(raw, &q); err != nil {
		return sh, false, err
	}
	bill := q.bill()
	before := pricing.Reversal(bill, q.ItemTotalPaise, removed+returned)
	cut := pricing.Reversal(bill, q.ItemTotalPaise, removed+returned+valuePaise).Minus(before)
	sh.CommissionPaise, sh.GSTPaise = cut.CommissionPaise, cut.CommissionGSTPaise
	// The flat shop token fee is given back for the returned items' share (DECISIONS 2), with its GST.
	if fee := q.Settlement.ShopFeePaise; fee > 0 {
		back := pricing.ReturnShare(fee, q.ItemTotalPaise, removed+returned+valuePaise) - pricing.ReturnShare(fee, q.ItemTotalPaise, removed+returned)
		sh.CommissionPaise += back
		if base := q.Settlement.CommissionPaise + q.Settlement.FixedFeePaise; base > 0 {
			sh.GSTPaise += q.Settlement.CommissionGSTPaise * back / base
		}
	}
	// The TDS actually worked out at delivery, given back for the returned share of what was delivered.
	delivered := q.ItemTotalPaise - removed
	var lineGross, lineTDS int64
	err = tx.QueryRow(ctx, `SELECT partner_id::text, fy, gross_paise, tds_paise FROM tds_194o_lines WHERE order_id::text = $1`, orderID).
		Scan(&sh.PartnerID, &sh.FY, &lineGross, &lineTDS)
	if db.IsNoRows(err) {
		return sh, true, nil
	}
	if err != nil {
		return sh, false, err
	}
	sh.HasTDSLine = true
	sh.TDSPaise = pricing.Share(lineTDS, returned+valuePaise, delivered) - pricing.Share(lineTDS, returned, delivered)
	sh.GrossPaise = pricing.Share(lineGross, returned+valuePaise, delivered) - pricing.Share(lineGross, returned, delivered)
	return sh, true, nil
}

// lowerTDS records the returned items' 194-O share and lowers the seller's year-so-far sales and TDS.
func lowerTDS(ctx context.Context, tx pgx.Tx, orderID, returnID string, sh returnShare) error {
	if !sh.HasTDSLine {
		return nil
	}
	if _, err := tx.Exec(ctx, `INSERT INTO tds_194o_returns (order_id, return_id, partner_id, fy, gross_paise, tds_paise) VALUES ($1, $2, $3, $4, $5, $6)`,
		orderID, returnID, sh.PartnerID, sh.FY, sh.GrossPaise, sh.TDSPaise); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE tds_194o_ytd SET gross_paise = greatest(gross_paise - $3, 0), tds_paise = greatest(tds_paise - $4, 0)
		WHERE partner_id::text = $1 AND fy = $2`, sh.PartnerID, sh.FY, sh.GrossPaise, sh.TDSPaise)
	return err
}

// ReturnReversal gives a store back HyperLocall's share of items returned after delivery on an order
// the platform collected (it pays the refund itself): the commission, its GST and the TDS go back
// against the store's dues at once (the seller's year-so-far sales and TDS fall too). valuePaise is
// the returned items' value. Runs inside the caller's transaction (the store accepting the return),
// once per return. Direct-pay orders use RestoreReturnCommission instead.
func (s *Service) ReturnReversal(ctx context.Context, tx pgx.Tx, orderID, returnID string, valuePaise int64) error {
	sh, ok, err := shareOfReturn(ctx, tx, orderID, valuePaise)
	if err != nil || !ok {
		return err
	}
	if err := lowerTDS(ctx, tx, orderID, returnID, sh); err != nil {
		return err
	}
	back := sh.CommissionPaise + sh.GSTPaise + sh.TDSPaise
	if _, err := ledger.Post(ctx, tx, orderID,
		ledger.Entry{Account: ledger.StoreDues(sh.StoreID), AmountPaise: -back, Memo: "items returned"},
		ledger.Entry{Account: ledger.RevenueCommission, AmountPaise: sh.CommissionPaise, Memo: "commission on returned items"},
		ledger.Entry{Account: ledger.GSTOutput, AmountPaise: sh.GSTPaise, Memo: "GST on commission on returned items"},
		ledger.Entry{Account: ledger.TDSPayable, AmountPaise: sh.TDSPaise, Memo: "TDS s.194-O on returned items"}); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE orders SET returned_items_paise = returned_items_paise + $2, store_dues_paise = store_dues_paise - $3 WHERE id::text = $1`,
		orderID, valuePaise, back)
	return err
}
