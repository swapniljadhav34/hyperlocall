package orders

// Automatic promotions on the basket. The basket is always re-priced live from the promotions and
// the offers (never from listing facts): per-unit promotions lower each line's price, then basket
// deals (BOGO, bundles, basket tiers) become their own bill lines, and a free gift adds a line whose
// value the gift's promotion pays for.

import (
	"context"
	"slices"
	"sort"
	"time"

	"hyperlocall/internal/db"
	"hyperlocall/internal/pricing"
	"hyperlocall/internal/promo"
	"hyperlocall/internal/services"
	"hyperlocall/internal/tax"
)

// applyPromotions prices the basket's lines with the promotions running now for this customer and
// returns the basket-level promotions applied (gifts already added as lines).
func (s *Service) applyPromotions(ctx context.Context, q db.Querier, b *Built, userID string, place services.Place, phone string, now time.Time) ([]promo.CartPromo, error) {
	live, err := promo.Live(ctx, q)
	if err != nil || len(live) == 0 {
		return nil, err
	}
	if live, err = promo.ForUser(ctx, q, userID, live); err != nil {
		return nil, err
	}
	audiences, err := promo.Audiences(ctx, q, s.Settings, userID)
	if err != nil {
		return nil, err
	}
	lim := promo.LimitsFrom(s.Settings)
	ids := make([]string, 0, len(b.lines))
	for _, l := range b.lines {
		ids = append(ids, l.OfferID)
	}
	targets, err := promo.LoadTargets(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	stackable := map[string]bool{}
	for _, p := range live {
		stackable[p.ID] = p.Stackable
	}
	cartLines := make([]promo.CartLine, 0, len(b.lines))
	for i := range b.lines {
		l := &b.lines[i]
		t, ok := targets[l.OfferID]
		if !ok {
			continue
		}
		t.PricePaise = l.listPaise // the price read with the line, in the same transaction
		pr := promo.Best(live, t, l.Qty, audiences, now, lim)
		l.unitPaise, l.promoParts = pr.EffectivePaise, pr.Parts
		lead := pr.Best()
		cartLines = append(cartLines, promo.CartLine{Target: t, Qty: l.Qty, UnitPaise: l.unitPaise,
			NonStackableUnit: lead != nil && !stackable[lead.PromotionID]})
	}
	cart := promo.ApplyCart(live, cartLines, audiences, now, lim)
	out := make([]promo.CartPromo, 0, len(cart))
	for _, cp := range cart {
		if cp.Gift != nil {
			paise, ok, err := s.addGift(ctx, q, b, *cp.Gift, place, phone)
			if err != nil {
				return nil, err
			}
			if !ok {
				continue // no gift in stock here: the promotion does not apply (never a promise it cannot keep)
			}
			cp.Paise = paise
		}
		out = append(out, cp)
		b.cartPromos = append(b.cartPromos, pricing.CartPromo{PromotionID: cp.PromotionID, Title: cp.Title, Kind: cp.Kind,
			DiscountPaise: cp.Paise, PlatformBP: cp.PlatformBP, BrandBP: cp.BrandBP})
	}
	return out, nil
}

// addGift adds a free gift to the basket from the store's real stock: onto the line that already has
// it, or as a new line. It returns the gift's value (paid by its promotion); ok is false when the
// store has no gift to give.
func (s *Service) addGift(ctx context.Context, q db.Querier, b *Built, g promo.Gift, place services.Place, phone string) (int64, bool, error) {
	var l line
	var free int
	var productGST *int
	err := q.QueryRow(ctx, `SELECT o.id::text, o.product_id::text, p.name, p.unit_label, p.hsn_sac, p.gst_rate_bp, c.id, c.service_key, o.price_paise, o.mrp_paise,
		coalesce(sk.on_hand - sk.held, 0), o.max_coin_bp, p.is_high_value, g.commission_bp, g.return_window_hours, g.return_condition
		FROM offers o JOIN products p ON p.id = o.product_id JOIN categories c ON c.id = p.category_id JOIN category_config g ON g.category_id = c.id
		LEFT JOIN stock sk ON sk.offer_id = o.id
		WHERE o.product_id::text = $1 AND o.store_id::text = $2 AND o.is_active AND o.condition = 'new' AND p.status = 'approved'
		ORDER BY o.price_paise LIMIT 1`, g.ProductID, b.store.ID).
		Scan(&l.OfferID, &l.productID, &l.name, &l.unit, &l.hsn, &productGST, &l.categoryID, &l.serviceKey, &l.unitPaise, &l.mrp,
			&free, &l.coinBP, &l.highValue, &l.commissionBP, &l.returnHours, &l.returnCondition)
	if db.IsNoRows(err) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	// The gift follows the switchboard like any line: a hidden service's product is never given.
	if s.Catalog.RequireOrderableIn(ctx, l.serviceKey, place.CityID, place.ZoneID, phone) != nil || s.Catalog.RequireStore(ctx, l.serviceKey, b.store.ID) != nil {
		return 0, false, nil
	}
	if i := slices.IndexFunc(b.lines, func(x line) bool { return x.OfferID == l.OfferID }); i >= 0 {
		existing := &b.lines[i]
		if free < existing.Qty+g.Qty {
			return 0, false, nil
		}
		existing.Qty += g.Qty
		return existing.unitPaise * int64(g.Qty), true, nil
	}
	if free < g.Qty {
		return 0, false, nil
	}
	l.Qty, l.SubstitutionPref, l.listPaise, l.gift = g.Qty, "none", l.unitPaise, true
	if productGST != nil {
		l.gstBP = *productGST
	} else if rate, err := tax.RateFor(ctx, q, l.hsn, l.unitPaise); err != nil {
		return 0, false, err
	} else if rate != nil {
		l.gstBP = *rate
	} else {
		l.gstBP = -1
	}
	if l.highValue {
		b.HasHighValue, b.ProOnly = true, true
	}
	b.lines = append(b.lines, l)
	return l.unitPaise * int64(g.Qty), true, nil
}

// promoUses adds up what each promotion gives this order: per-unit savings over the lines and the
// basket promotions. They are sorted by promotion id, so concurrent orders lock promotions in the same
// order.
func promoUses(b *Built, cart []promo.CartPromo) []promo.PromoUse {
	byID := map[string]*promo.PromoUse{}
	add := func(id string, paise int64, units, platformBP, brandBP int, brandID *int64) {
		u := byID[id]
		if u == nil {
			u = &promo.PromoUse{PromotionID: id}
			byID[id] = u
		}
		platform, _, brand := promo.Split(paise, platformBP, brandBP)
		u.DiscountPaise += paise
		u.Units += units
		u.PlatformPaise += platform
		u.BrandPaise += brand
		if brand > 0 {
			u.BrandID = brandID
		}
	}
	for _, l := range b.lines {
		for _, pt := range l.promoParts {
			add(pt.PromotionID, pt.Paise*int64(l.Qty), l.Qty, pt.PlatformBP, pt.BrandBP, pt.BrandID)
		}
	}
	for _, cp := range cart {
		add(cp.PromotionID, cp.Paise, cp.Units, cp.PlatformBP, cp.BrandBP, cp.BrandID)
	}
	out := make([]promo.PromoUse, 0, len(byID))
	for _, u := range byID {
		out = append(out, *u)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PromotionID < out[j].PromotionID })
	return out
}
