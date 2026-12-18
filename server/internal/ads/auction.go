// Package ads sells paid placements (docs/BACKEND_MERCHANDISING.md, "Ad slots"): sponsored products
// at the top of category, search and #tag lists (cost per click, second-price auction above
// merch.cpc_floor_paise), sponsored heroes (per thousand views or a daily rate), keyword ownership
// (daily), store boosts in "nearby stores" (daily, from store credit) and one sponsored add-on at the
// basket (per click). Brands pay from their wallet, stores from their prepaid credit; every charge
// is a balanced ledger transaction with GST on ad income (CA setting ads.gst_rate_bp).
//
// An ad never shows for an off service or an out-of-stock product, never changes the price and
// never hides the seller; it always carries "sponsored": true and the "Ad" label. Events keep a
// hashed device only.
package ads

import (
	"cmp"
	"slices"
)

// Bid is one campaign competing for a slot.
type Bid struct {
	CampaignID string
	CreativeID string
	ProductID  string
	StoreID    string
	// BidPaise is the most the advertiser pays per click.
	BidPaise int64
	// QualityBP weighs the bid by how relevant the ad is (10000 = neutral).
	QualityBP int64
}

// Win is a bid that won a slot and the price it pays per click.
type Win struct {
	Bid
	PricePaise int64
}

// score is the bid weighted by quality.
func (b Bid) score() int64 {
	q := b.QualityBP
	if q <= 0 {
		q = 10_000
	}
	return b.BidPaise * q
}

// Auction fills up to slots places with the highest weighted bids at or above floor. Each winner
// pays the second price: just enough (one paisa more) to beat the next bid at its own quality,
// never less than floor and never more than its own bid. One campaign wins at most one slot. Equal
// scores are ordered by campaign id, so the result never depends on the input order.
func Auction(bids []Bid, slots int, floor int64) []Win {
	var ok []Bid
	seen := map[string]bool{}
	sorted := slices.Clone(bids)
	slices.SortFunc(sorted, func(a, b Bid) int {
		if c := cmp.Compare(b.score(), a.score()); c != 0 {
			return c
		}
		return cmp.Compare(a.CampaignID, b.CampaignID)
	})
	for _, b := range sorted {
		if b.BidPaise < floor || seen[b.CampaignID] {
			continue
		}
		seen[b.CampaignID] = true
		ok = append(ok, b)
	}
	var out []Win
	for i := 0; i < len(ok) && i < slots; i++ {
		price := floor
		if i+1 < len(ok) {
			q := ok[i].QualityBP
			if q <= 0 {
				q = 10_000
			}
			// The lowest price whose weighted value still beats the next bid.
			next := ok[i+1].score()
			price = max(price, next/q+1)
		}
		out = append(out, Win{Bid: ok[i], PricePaise: min(price, ok[i].BidPaise)})
	}
	return out
}
