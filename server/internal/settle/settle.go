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
	"hyperlocall/internal/settings"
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
// prepaid store needs credits above the minimum; an AutoPay store needs an active mandate and dues
// under the limit.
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
	if credit-dues < minCredit {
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
}

// quoteSettlement is the part of an order's saved bill settlement reads.
type quoteSettlement struct {
	Settlement struct {
		CommissionPaise       int64 `json:"commission_paise"`
		FixedFeePaise         int64 `json:"fixed_fee_paise"`
		CommissionGSTPaise    int64 `json:"commission_gst_paise"`
		FeesPaise             int64 `json:"fees_paise"`
		FeesGSTPaise          int64 `json:"fees_gst_paise"`
		TipPaise              int64 `json:"tip_paise"`
		TDSPaise              int64 `json:"tds_paise"`
		TCSPaise              int64 `json:"tcs_paise"`
		PlatformDiscountPaise int64 `json:"platform_discount_paise"`
		CoinsPaise            int64 `json:"coins_paise"`
		PreviousDuesPaise     int64 `json:"previous_dues_paise"`
		VendorDuesPaise       int64 `json:"vendor_dues_paise"`
	} `json:"settlement"`
}

// Delivered posts a delivered order's money: the store owes its dues (commission, fees, GST, TDS,
// TCS, the tip and any earlier cancellation charge, less the platform's coupon share and the coins the
// platform paid for). Lines changed after the bill (out of stock, substitutions) lower the commission
// by the amount the order already recorded. Then prepaid credits are applied. Recorded once.
func (s *Service) Delivered(ctx context.Context, tx pgx.Tx, orderID string) error {
	var storeID string
	var pilotID *string
	var dues int64
	var raw []byte
	var already bool
	if err := tx.QueryRow(ctx, `SELECT store_id::text, pilot_id::text, store_dues_paise, quote,
		EXISTS (SELECT 1 FROM ledger_entries WHERE order_id = orders.id AND memo = 'order delivered')
		FROM orders WHERE id::text = $1`, orderID).Scan(&storeID, &pilotID, &dues, &raw, &already); err != nil {
		return err
	}
	if already {
		return nil
	}
	var q quoteSettlement
	if err := json.Unmarshal(raw, &q); err != nil {
		return err
	}
	st := q.Settlement
	adjust := dues - st.VendorDuesPaise // negative when lines were removed after the bill
	tipAccount := ledger.RevenueFees    // a tip with no pilot (should not happen) stays with the platform
	if pilotID != nil {
		tipAccount = ledger.PilotPayable(*pilotID)
	}
	_, err := ledger.Post(ctx, tx, orderID,
		ledger.Entry{Account: ledger.StoreDues(storeID), AmountPaise: dues, Memo: "order delivered"},
		ledger.Entry{Account: ledger.RevenueCommission, AmountPaise: -(st.CommissionPaise + st.FixedFeePaise + adjust), Memo: "commission"},
		ledger.Entry{Account: ledger.GSTOutput, AmountPaise: -(st.CommissionGSTPaise + st.FeesGSTPaise), Memo: "GST on platform charges"},
		ledger.Entry{Account: ledger.RevenueFees, AmountPaise: -st.FeesPaise, Memo: "delivery and platform fees"},
		ledger.Entry{Account: ledger.TDSPayable, AmountPaise: -st.TDSPaise, Memo: "TDS s.194-O"},
		ledger.Entry{Account: ledger.TCSPayable, AmountPaise: -st.TCSPaise, Memo: "TCS s.52"},
		ledger.Entry{Account: tipAccount, AmountPaise: -st.TipPaise, Memo: "tip"},
		ledger.Entry{Account: ledger.ExpenseDiscounts, AmountPaise: st.PlatformDiscountPaise, Memo: "platform share of coupon"},
		ledger.Entry{Account: ledger.Coins, AmountPaise: st.CoinsPaise, Memo: "coins used"},
		ledger.Entry{Account: ledger.RevenueCancel, AmountPaise: -st.PreviousDuesPaise, Memo: "earlier cancellation charge"},
	)
	if err != nil {
		return fmt.Errorf("settle order %s: %w", orderID, err)
	}
	if _, err := ledger.ApplyCredits(ctx, tx, storeID, orderID); err != nil {
		return err
	}
	return partners.RefreshCanSell(ctx, tx, storeID)
}

// CoinsEarned records the platform's promise when coins are earned (a liability).
func CoinsEarned(ctx context.Context, tx pgx.Tx, orderID string, amountPaise int64) error {
	_, err := ledger.Post(ctx, tx, orderID,
		ledger.Entry{Account: ledger.ExpenseCoins, AmountPaise: amountPaise, Memo: "coins earned"},
		ledger.Entry{Account: ledger.Coins, AmountPaise: -amountPaise, Memo: "coins promised"})
	return err
}
