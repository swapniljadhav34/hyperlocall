package ads

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/db"
	"hyperlocall/internal/ledger"
	"hyperlocall/internal/promo"
)

// JobDaily charges daily-rate ads once per India day and closes campaigns past their end.
const JobDaily = "ads.daily"

// viewsPerCharge is how many views one cost-per-thousand charge covers.
const viewsPerCharge = 1000

// AdEvent records a view ("impression") or click of a paid placement from its signed token (merch
// hook; deviceHash is already hashed with the server key). A click on a cost-per-click ad is charged
// at the price in the token (the cleared second price); every 1000 views of a cost-per-thousand ad
// are charged once. The same device, slot and hour count once. Returns the ad campaign id.
func (s *Service) AdEvent(ctx context.Context, deviceHash, kind, slot, token string) (string, error) {
	t, err := ParseToken(token, s.Key, s.now())
	if err != nil {
		return "", err
	}
	if kind != "impression" && kind != "click" {
		return "", ErrBadToken
	}
	hour := s.now().UTC().Truncate(time.Hour)
	err = db.WithTx(ctx, s.Pool, func(tx pgx.Tx) error {
		var eventID int64
		err := tx.QueryRow(ctx, `INSERT INTO ad_events (campaign_id, creative_id, kind, slot, device_hash, price_paise, hour)
			SELECT $1::uuid, $2::uuid, $3, $4, $5, $6, $7 WHERE EXISTS (SELECT 1 FROM ad_creatives WHERE id = $2::uuid AND campaign_id = $1::uuid)
			ON CONFLICT (creative_id, kind, slot, device_hash, hour) DO NOTHING RETURNING id`,
			t.CampaignID, t.CreativeID, kind, t.Slot, deviceHash, t.PricePaise, hour).Scan(&eventID)
		if db.IsNoRows(err) {
			return nil // seen already this hour (or not a real creative): nothing more to count
		}
		if err != nil {
			return err
		}
		c, err := loadCampaign(ctx, tx, t.CampaignID)
		if err != nil {
			return err
		}
		switch {
		case kind == "click" && c.Billing == "cpc" && t.PricePaise > 0:
			return s.charge(ctx, tx, c, "click", strconv.FormatInt(eventID, 10), t.PricePaise)
		case kind == "impression" && c.Billing == "cpm":
			var views int
			if err := tx.QueryRow(ctx, `UPDATE ad_campaigns SET unbilled_views = unbilled_views + 1 WHERE id = $1 RETURNING unbilled_views`, c.ID).
				Scan(&views); err != nil {
				return err
			}
			if views >= viewsPerCharge {
				if _, err := tx.Exec(ctx, `UPDATE ad_campaigns SET unbilled_views = unbilled_views - $2 WHERE id = $1`, c.ID, viewsPerCharge); err != nil {
					return err
				}
				return s.charge(ctx, tx, c, "views", "views:"+strconv.FormatInt(eventID, 10), c.BidPaise)
			}
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return t.CampaignID, nil
}

// Charge is the split of one ad charge: the price, GST on it and tax the brand withholds.
type Charge struct {
	AmountPaise int64
	GSTPaise    int64
	TDSPaise    int64
}

// SplitCharge works out the GST added to an ad price and the TDS a brand withholds on it (rates in
// basis points from the (CA) settings ads.gst_rate_bp and brands.tds_rate_bp; stores withhold none).
// Halves round up (the same rounding as the rest of the money code).
func SplitCharge(amount int64, gstBP, tdsBP int64, brand bool) Charge {
	c := Charge{AmountPaise: amount, GSTPaise: (amount*gstBP + 5_000) / 10_000}
	if brand {
		c.TDSPaise = (amount*tdsBP + 5_000) / 10_000
	}
	return c
}

// Entries are the ledger lines of a charge: the advertiser pays price + GST − TDS from its wallet or
// credit; the platform books the price as ad income, the GST as tax owed and the TDS as tax to claim.
func (c Charge) Entries(payer string) []ledger.Entry {
	return []ledger.Entry{
		{Account: payer, AmountPaise: c.AmountPaise + c.GSTPaise - c.TDSPaise, Memo: "ad charge"},
		{Account: ledger.TDSReceivable, AmountPaise: c.TDSPaise, Memo: "TDS withheld by brand on ads"},
		{Account: ledger.RevenueAds, AmountPaise: -c.AmountPaise, Memo: "ad income"},
		{Account: ledger.GSTOutput, AmountPaise: -c.GSTPaise, Memo: "GST on ad income"},
	}
}

// charge takes one charge from the advertiser, once per (campaign, reason, ref). Without enough
// money the campaign stops ("exhausted") instead of running up a debt; it also stops at its budget.
func (s *Service) charge(ctx context.Context, tx pgx.Tx, c Campaign, reason, ref string, amount int64) error {
	if c.BudgetPaise > 0 {
		amount = min(amount, c.BudgetPaise-c.SpentPaise)
	}
	if amount <= 0 {
		_, err := tx.Exec(ctx, `UPDATE ad_campaigns SET status = 'exhausted', status_note = 'budget spent' WHERE id::text = $1 AND status = 'approved'`, c.ID)
		return err
	}
	ch := SplitCharge(amount, s.Settings.Int(promo.SettingAdGSTRateBP), s.Settings.Int(promo.SettingBrandTDSRateBP), c.BrandID != nil)
	var payer string
	var available int64
	if c.BrandID != nil {
		payer = ledger.BrandWallet(*c.BrandID)
		left, err := promo.BrandAvailable(ctx, tx, *c.BrandID)
		if err != nil {
			return err
		}
		available = left
	} else {
		payer = ledger.StoreCredit(*c.StoreID)
		bal, err := ledger.Balance(ctx, tx, payer)
		if err != nil {
			return err
		}
		available = -bal
	}
	if available < ch.AmountPaise+ch.GSTPaise-ch.TDSPaise {
		_, err := tx.Exec(ctx, `UPDATE ad_campaigns SET status = 'exhausted', status_note = 'no money left to pay' WHERE id::text = $1 AND status = 'approved'`, c.ID)
		return err
	}
	tag, err := tx.Exec(ctx, `INSERT INTO ad_charges (campaign_id, reason, ref, amount_paise, gst_paise, txn_id) VALUES ($1, $2, $3, $4, $5, '')
		ON CONFLICT (campaign_id, reason, ref) DO NOTHING`, c.ID, reason, ref, ch.AmountPaise, ch.GSTPaise)
	if err != nil || tag.RowsAffected() == 0 {
		return err // charged already
	}
	txn, err := ledger.Post(ctx, tx, "", ch.Entries(payer)...)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE ad_charges SET txn_id = $4 WHERE campaign_id::text = $1 AND reason = $2 AND ref = $3`, c.ID, reason, ref, txn); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO ad_spend_daily (campaign_id, day, spent_paise) VALUES ($1, (now() AT TIME ZONE 'Asia/Kolkata')::date, $2)
		ON CONFLICT (campaign_id, day) DO UPDATE SET spent_paise = ad_spend_daily.spent_paise + EXCLUDED.spent_paise`, c.ID, ch.AmountPaise); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE ad_campaigns SET spent_paise = spent_paise + $2,
		status = CASE WHEN budget_paise > 0 AND spent_paise + $2 >= budget_paise THEN 'exhausted' ELSE status END WHERE id::text = $1`, c.ID, ch.AmountPaise)
	return err
}

// Daily charges every live daily-rate campaign once for today (India time): its rate per city
// targeted (at least one), and ends campaigns whose dates are over.
func (s *Service) Daily(ctx context.Context, _ json.RawMessage) error {
	if _, err := s.Pool.Exec(ctx, `UPDATE ad_campaigns SET status = 'ended' WHERE status IN ('approved','paused','exhausted') AND ends_at <= now()`); err != nil {
		return err
	}
	day := s.now().In(time.FixedZone("IST", 5*3600+1800)).Format("2006-01-02")
	rows, err := s.Pool.Query(ctx, `SELECT id::text FROM ad_campaigns WHERE billing = 'daily' AND status = 'approved' AND starts_at <= now() AND ends_at > now()
		AND NOT EXISTS (SELECT 1 FROM ad_charges ch WHERE ch.campaign_id = ad_campaigns.id AND ch.reason = 'day' AND ch.ref = $1)
		AND (product = 'store_boost' OR EXISTS (SELECT 1 FROM ad_creatives cr WHERE cr.campaign_id = ad_campaigns.id AND cr.status = 'approved'))`, day)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, id := range ids {
		err := db.WithTx(ctx, s.Pool, func(tx pgx.Tx) error {
			c, err := loadCampaign(ctx, tx, id)
			if err != nil || c.Status != "approved" {
				return err
			}
			return s.charge(ctx, tx, c, "day", day, c.BidPaise*int64(max(len(c.CityIDs), 1)))
		})
		if err != nil {
			return err
		}
	}
	return nil
}
