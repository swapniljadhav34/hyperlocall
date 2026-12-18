package ads

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/catalog"
	"hyperlocall/internal/listing"
	"hyperlocall/internal/promo"
	"hyperlocall/internal/services"
)

// liveSQL keeps campaigns (alias ac) that may show now: approved, inside their dates, under their
// budget and today's cap, and with money to pay (an active brand's wallet or a store's credit).
const liveSQL = `ac.status = 'approved' AND ac.starts_at <= now() AND ac.ends_at > now()
	AND (ac.budget_paise = 0 OR ac.spent_paise < ac.budget_paise)
	AND (ac.daily_cap_paise = 0 OR coalesce((SELECT d.spent_paise FROM ad_spend_daily d WHERE d.campaign_id = ac.id
		AND d.day = (now() AT TIME ZONE 'Asia/Kolkata')::date), 0) < ac.daily_cap_paise)
	AND CASE WHEN ac.brand_id IS NOT NULL THEN
		EXISTS (SELECT 1 FROM brand_accounts ba WHERE ba.brand_id = ac.brand_id AND ba.status = 'active')
		AND -coalesce((SELECT sum(e.amount_paise) FROM ledger_entries e WHERE e.account = 'brand:' || ac.brand_id || ':wallet'), 0) > 0
	ELSE coalesce((SELECT s.credit_paise FROM stores s WHERE s.id = ac.store_id), 0) > 0 END`

// targetSQL keeps campaigns aimed at this city ($1) and these visible services ($2).
const targetSQL = `(cardinality(ac.city_ids) = 0 OR $1 = ANY(ac.city_ids)) AND (cardinality(ac.service_keys) = 0 OR ac.service_keys && $2::text[])`

// candidate is a product ad that may run.
type candidate struct {
	Bid
	product, billing string
}

// candidates reads product ads matching an extra condition (arguments continue from $3).
func (s *Service) candidates(ctx context.Context, cityID int64, visible []string, cond string, args ...any) ([]candidate, error) {
	all := append([]any{cityID, visible}, args...)
	rows, err := s.Pool.Query(ctx, `SELECT ac.id::text, cr.id::text, cr.product_id::text, coalesce(ac.store_id::text, ''), ac.bid_paise, ac.product, ac.billing
		FROM ad_campaigns ac JOIN ad_creatives cr ON cr.campaign_id = ac.id AND cr.status = 'approved' AND cr.kind = 'product'
		JOIN products p ON p.id = cr.product_id JOIN categories c ON c.id = p.category_id
		WHERE `+liveSQL+` AND `+targetSQL+` AND p.status = 'approved' AND c.is_active AND c.service_key = ANY($2) AND (`+cond+`)
		LIMIT 200`, all...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (candidate, error) {
		var c candidate
		err := row.Scan(&c.CampaignID, &c.CreativeID, &c.ProductID, &c.StoreID, &c.BidPaise, &c.product, &c.billing)
		c.QualityBP = 10_000
		return c, err
	})
}

// Sponsor picks the paid placements for a list (catalog hook): a keyword owner first (search), then
// sponsored products by second-price auction. Ads must match the list (its category, #tag or
// search words) and the customer's city and visible services.
func (s *Service) Sponsor(ctx context.Context, req catalog.SponsorRequest) ([]catalog.Sponsored, error) {
	place, err := services.Locate(ctx, s.Pool, req.Lat, req.Lng)
	if err != nil || place.CityID == 0 || req.Max <= 0 {
		return nil, err
	}
	var list []candidate
	slot := req.Slot
	switch req.Slot {
	case "category":
		slot = "category:" + strconv.FormatInt(req.CategoryID, 10)
		list, err = s.candidates(ctx, place.CityID, req.Visible, `ac.product = 'sponsored_product' AND (p.category_id = $3 OR c.parent_id = $3)
			AND (cardinality(ac.category_ids) = 0 OR $3 = ANY(ac.category_ids))`, req.CategoryID)
	case "tag":
		slot = "tag:" + req.Tag
		list, err = s.candidates(ctx, place.CityID, req.Visible, `ac.product = 'sponsored_product'
			AND EXISTS (SELECT 1 FROM product_tags pt WHERE pt.product_id = p.id AND pt.tag_slug = $3)
			AND (cardinality(ac.tag_slugs) = 0 OR $3 = ANY(ac.tag_slugs))`, req.Tag)
	case "search":
		words := make([]string, 0, len(req.Words))
		for _, w := range req.Words {
			if len(w) >= 2 {
				words = append(words, strings.ToLower(w))
			}
		}
		if len(words) == 0 {
			return nil, nil
		}
		phrase := strings.Join(words, " ")
		list, err = s.candidates(ctx, place.CityID, req.Visible, `(ac.product = 'keyword' AND ($3 = ANY(ac.keywords) OR ac.keywords && $4::text[]))
			OR (ac.product = 'sponsored_product' AND (ac.keywords && $4::text[] OR $3 = ANY(ac.keywords)
				OR EXISTS (SELECT 1 FROM unnest($4::text[]) w WHERE lower(p.name) LIKE '%' || w || '%')))`, phrase, words)
	default:
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []catalog.Sponsored
	expires := s.now().Add(tokenLife)
	var bids []Bid
	ownerTaken := false
	// A keyword owner (paid by the day) takes the first place; its clicks cost nothing more.
	var owner *candidate
	for i := range list {
		c := &list[i]
		if c.product == "keyword" {
			if owner == nil || c.BidPaise > owner.BidPaise || (c.BidPaise == owner.BidPaise && c.CampaignID < owner.CampaignID) {
				owner = c
			}
			continue
		}
		bids = append(bids, c.Bid)
	}
	if owner != nil {
		ownerTaken = true
		out = append(out, catalog.Sponsored{ProductID: owner.ProductID, StoreID: owner.StoreID,
			Token: Token{CampaignID: owner.CampaignID, CreativeID: owner.CreativeID, Slot: slot, Expires: expires}.Sign(s.Key)})
	}
	slots := req.Max
	if ownerTaken {
		slots--
	}
	for _, w := range Auction(bids, slots, s.Settings.Int(promo.SettingCPCFloorPaise)) {
		if owner != nil && w.ProductID == owner.ProductID {
			continue
		}
		out = append(out, catalog.Sponsored{ProductID: w.ProductID, StoreID: w.StoreID,
			Token: Token{CampaignID: w.CampaignID, CreativeID: w.CreativeID, Slot: slot, PricePaise: w.PricePaise, Expires: expires}.Sign(s.Key)})
	}
	return out, nil
}

// BoostedStores returns the stores paying for a boost in "nearby stores" for a service here (the
// Studio's store lists), at most two, each with its ad token.
func (s *Service) BoostedStores(ctx context.Context, lat, lng float64, serviceKey string) (map[string]string, error) {
	place, err := services.Locate(ctx, s.Pool, lat, lng)
	if err != nil || place.CityID == 0 {
		return nil, err
	}
	rows, err := s.Pool.Query(ctx, `SELECT ac.id::text, cr.id::text, ac.store_id::text FROM ad_campaigns ac
		JOIN ad_creatives cr ON cr.campaign_id = ac.id AND cr.kind = 'store' AND cr.status = 'approved'
		JOIN stores st ON st.id = ac.store_id
		WHERE ac.product = 'store_boost' AND `+liveSQL+` AND `+targetSQL+`
		AND (cardinality(ac.service_keys) = 0 OR $3 = ANY(ac.service_keys))
		AND ST_DWithin(st.location, ST_SetSRID(ST_MakePoint($5, $4), 4326)::geography, st.delivery_radius_m)
		ORDER BY ac.bid_paise DESC, ac.id LIMIT 2`, place.CityID, []string{serviceKey}, serviceKey, lat, lng)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	expires := s.now().Add(tokenLife)
	for rows.Next() {
		var campaign, creative, store string
		if err := rows.Scan(&campaign, &creative, &store); err != nil {
			rows.Close()
			return nil, err
		}
		out[store] = Token{CampaignID: campaign, CreativeID: creative, Slot: "feed:" + serviceKey, Expires: expires}.Sign(s.Key)
	}
	rows.Close()
	return out, rows.Err()
}

// BasketSuggestion is one paid add-on the basket's store sells, in stock here, at its normal price,
// labelled "Ad" (nil when no campaign wins). The Studio's slot:checkout:addons_rail shows it.
func (s *Service) BasketSuggestion(ctx context.Context, here catalog.Here, store string, exclude []string) (*catalog.Card, error) {
	if len(store) != 36 {
		return nil, nil
	}
	if exclude == nil {
		exclude = []string{}
	}
	lat, lng := here.Point()
	place, err := services.Locate(ctx, s.Pool, lat, lng)
	if err != nil {
		return nil, err
	}
	list, err := s.candidates(ctx, place.CityID, here.Visible(), `ac.product = 'basket_suggestion' AND NOT (p.id::text = ANY($4))
		AND (ac.store_id IS NULL OR ac.store_id::text = $3)
		AND EXISTS (SELECT 1 FROM offers o WHERE o.product_id = p.id AND o.store_id::text = $3 AND o.is_active)`, store, exclude)
	if err != nil {
		return nil, err
	}
	bids := make([]Bid, 0, len(list))
	for _, c := range list {
		bids = append(bids, c.Bid)
	}
	for _, win := range Auction(bids, 3, s.Settings.Int(promo.SettingCPCFloorPaise)) {
		page, err := s.Shop.Cards(ctx, here, catalog.Query{ProductIDs: []string{win.ProductID}, StoreID: store},
			listing.Params{Sort: "position", InStock: true, Limit: 1})
		if err != nil {
			return nil, err
		}
		if len(page.Products) == 0 {
			continue
		}
		card := page.Products[0]
		card.Sponsored, card.AdLabel = true, "Ad"
		card.AdToken = Token{CampaignID: win.CampaignID, CreativeID: win.CreativeID, Slot: "basket", PricePaise: win.PricePaise,
			Expires: s.now().Add(time.Hour)}.Sign(s.Key)
		return &card, nil
	}
	return nil, nil
}
