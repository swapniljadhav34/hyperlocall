package promo

// A store joining a festival campaign (G8): each chosen offer becomes a store promotion tied to the
// campaign (a price drop, or a "N for ₹X" combo), under the MRP lock and the usual review.

import (
	"context"
	"time"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/perms"
)

// JoinItem is one offer a store puts on a festival shelf.
type JoinItem struct {
	OfferID    string `json:"offer_id"`
	PricePaise int64  `json:"price_paise"`
	CapUnits   int    `json:"cap_units"`
}

// JoinCombo is a "N for ₹X" combo on one offer.
type JoinCombo struct {
	OfferID     string `json:"offer_id"`
	Qty         int    `json:"qty"`
	BundlePaise int64  `json:"bundle_paise"`
	CapUnits    int    `json:"cap_units"`
}

// JoinCampaign creates the store's promotions for a campaign and returns their ids. The caller
// holds the transaction; the campaign's dates bound the promotions.
func (a *Admin) JoinCampaign(ctx context.Context, q db.Querier, p auth.Principal, campaignID, title string, starts, ends time.Time,
	minDiscountBP int, items []JoinItem, combos []JoinCombo) ([]string, error) {
	if err := perms.Require(ctx, q, p, perms.RunOffers); err != nil {
		return nil, err
	}
	capBP, err := a.storeCap(ctx, q, p)
	if err != nil {
		return nil, err
	}
	if starts.Before(time.Now()) {
		starts = time.Now().Add(time.Minute)
	}
	var ids []string
	make1 := func(offerID string, pr Promotion) error {
		var productID string
		var price, mrp int64
		if err := q.QueryRow(ctx, `SELECT product_id::text, price_paise, mrp_paise FROM offers WHERE id::text = $1 AND store_id::text = $2 AND is_active`,
			offerID, p.StoreID).Scan(&productID, &price, &mrp); err != nil {
			if db.IsNoRows(err) {
				return httpx.Unprocessable("bad_offer", "One of the items is not sold by this store.")
			}
			return err
		}
		if pr.Kind == KindPriceDrop {
			if pr.Rule.PricePaise <= 0 || pr.Rule.PricePaise >= price {
				return httpx.Unprocessable("bad_price", "The festival price must be below today's price.")
			}
			if minDiscountBP > 0 && DiscountBP(mrp, pr.Rule.PricePaise) < minDiscountBP {
				return httpx.Unprocessable("too_small", "The festival price must give at least the shelf's minimum discount.")
			}
		}
		pr.Title, pr.StoreIDs, pr.ProductIDs = title, []string{p.StoreID}, []string{productID}
		pr.CategoryIDs, pr.BrandIDs, pr.TagSlugs, pr.ServiceKeys, pr.CityIDs, pr.SavedListIDs = []int64{}, []int64{}, []string{}, []string{}, []int64{}, []string{}
		pr.Audience, pr.FunderStoreBP, pr.Priority, pr.CreatedByScope = AudienceAll, 10_000, 100, "store"
		pr.CampaignID, pr.StartsAt, pr.EndsAt = &campaignID, starts, ends
		if field, msg := CheckRule(pr.Kind, pr.Rule, pr.ValueBP, pr.ValuePaise); field != "" {
			return httpx.Unprocessable("bad_rule", msg)
		}
		if err := checkStorePromotion(ctx, q, p.StoreID, pr, capBP); err != nil {
			return err
		}
		id, err := insertPromotion(ctx, q, pr, "proposed", "user:"+p.ID)
		if err != nil {
			return err
		}
		ids = append(ids, id)
		return nil
	}
	for _, it := range items {
		if it.CapUnits < 0 || it.CapUnits > 100_000 {
			return nil, httpx.Unprocessable("bad_cap", "The unit cap must be 0 to 100000.")
		}
		if err := make1(it.OfferID, Promotion{Kind: KindPriceDrop, Rule: Rule{PricePaise: it.PricePaise}, StockCapUnits: it.CapUnits}); err != nil {
			return nil, err
		}
	}
	for _, c := range combos {
		if c.Qty < 2 || c.Qty > 10 || c.BundlePaise <= 0 {
			return nil, httpx.Unprocessable("bad_combo", "A combo is 2 to 10 units for a set price.")
		}
		if err := make1(c.OfferID, Promotion{Kind: KindBundlePrice, Rule: Rule{BundleQty: c.Qty, BundlePaise: c.BundlePaise}, StockCapUnits: c.CapUnits}); err != nil {
			return nil, err
		}
	}
	Invalidate()
	return ids, nil
}
