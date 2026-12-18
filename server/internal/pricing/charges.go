package pricing

import "slices"

// StoreCharges is what one store's orders are charged, as the store's console page and the partner
// app show it: the store's own terms where set, the published pricing elsewhere. Own lists the
// fields that come from the store's own terms.
type StoreCharges struct {
	// CommissionBP is the commission on goods value; TierCommissionBP the rate per tier where it differs.
	CommissionBP     int            `json:"commission_bp"`
	TierCommissionBP map[string]int `json:"tier_commission_bp,omitempty"`
	// FixedPerOrderPaise is the fixed amount the store pays per order.
	FixedPerOrderPaise int64 `json:"fixed_per_order_paise"`
	// TokenFee is the store's token fee by the order's item value.
	TokenFee []ValueSlab `json:"token_fee"`
	// Delivery is the delivery fee the customer pays, one entry per tier (Tier "" = every tier).
	Delivery []TierCharge `json:"delivery"`
	// PlatformFee is the per-order platform fee the customer pays (nil = none).
	PlatformFee *Formula `json:"platform_fee"`
	// SmallCartFee applies when the item total is at or below SmallCartBelowPaise (nil = none).
	SmallCartFee        *Formula `json:"small_cart_fee"`
	SmallCartBelowPaise int64    `json:"small_cart_below_paise"`
	// Own names the fields set by the store's own terms (commission, tier_commission, fixed_fee,
	// token_fee, delivery, platform_fee, small_cart); the rest are the platform defaults.
	Own []string `json:"own"`
}

// TierCharge is a fee for one delivery tier.
type TierCharge struct {
	Tier    string  `json:"tier"`
	Label   string  `json:"label"`
	Formula Formula `json:"formula"`
}

// StoreChargesFor lists a store's charges. Published fee rules are read by scope and tier only:
// time-of-day, cart and distance conditions on a rule are not shown here (the bill applies them).
func StoreChargesFor(cfg *Config, st StoreInfo, tokenFee []ValueSlab) StoreCharges {
	c := StoreCharges{Own: []string{}}
	t := st.Terms
	if t == nil {
		t = &StoreTerms{}
	}
	c.CommissionBP = cfg.Commission.DefaultBP
	if t.CommissionBP != nil {
		c.CommissionBP = *t.CommissionBP
		c.Own = append(c.Own, "commission")
	}
	c.TierCommissionBP = cfg.Commission.TierBP
	if len(t.TierCommissionBP) > 0 {
		c.TierCommissionBP = t.TierCommissionBP
		c.Own = append(c.Own, "tier_commission")
	} else if t.CommissionBP != nil {
		c.TierCommissionBP = nil // the store's own flat rate beats the platform's tier rates
	}
	c.FixedPerOrderPaise = cfg.Commission.FixedPerOrderPaise
	if t.FixedPerOrderPaise != nil {
		c.FixedPerOrderPaise = *t.FixedPerOrderPaise
		c.Own = append(c.Own, "fixed_fee")
	}
	c.TokenFee = defaultShopSlabs(cfg, st)
	if len(tokenFee) > 0 {
		c.TokenFee = tokenFee
		c.Own = append(c.Own, "token_fee")
	}
	if d := t.Delivery; d != nil {
		c.Delivery = []TierCharge{{Formula: Formula{Kind: FormulaDistanceSlabs, Slabs: d.Slabs, PerExtraKmPaise: d.PerExtraKmPaise, FreeAboveCartPaise: d.FreeAboveCartPaise}}}
		c.Own = append(c.Own, "delivery")
	} else {
		c.Delivery = []TierCharge{}
		for _, tier := range AllTiers {
			if tc, ok := cfg.Tiers[tier]; ok && !tc.Enabled {
				continue
			}
			if r := ruleForTier(cfg.FeeRules, FeeDelivery, st, tier); r != nil {
				c.Delivery = append(c.Delivery, TierCharge{Tier: tier, Label: cfg.Tiers[tier].Label, Formula: r.Formula})
			}
		}
	}
	if t.PlatformFeePaise != nil {
		if *t.PlatformFeePaise > 0 {
			c.PlatformFee = &Formula{Kind: FormulaFlat, FlatPaise: *t.PlatformFeePaise}
		}
		c.Own = append(c.Own, "platform_fee")
	} else if r := ruleForTier(cfg.FeeRules, FeePlatform, st, ""); r != nil {
		c.PlatformFee = &r.Formula
	}
	if t.SmallCartFeePaise != nil && t.SmallCartBelowPaise != nil {
		if *t.SmallCartFeePaise > 0 {
			c.SmallCartFee = &Formula{Kind: FormulaFlat, FlatPaise: *t.SmallCartFeePaise}
			c.SmallCartBelowPaise = *t.SmallCartBelowPaise
		}
		c.Own = append(c.Own, "small_cart")
	} else if r := ruleForTier(cfg.FeeRules, FeeSmallCart, st, ""); r != nil {
		c.SmallCartFee = &r.Formula
		c.SmallCartBelowPaise = r.Conditions.MaxCartPaise
	}
	return c
}

// ruleForTier is the best enabled goods rule of a type for this store and tier, by scope and
// priority only (tier "" = any rule of the type).
func ruleForTier(rules []FeeRule, ft FeeType, st StoreInfo, tier string) *FeeRule {
	var best *FeeRule
	for i := range rules {
		r := &rules[i]
		if !r.Enabled || r.Type != ft || !scopeMatches(r.Scope, st) {
			continue
		}
		if len(r.Conditions.Kinds) > 0 && !slices.Contains(r.Conditions.Kinds, KindGoods) {
			continue
		}
		if tier != "" && len(r.Conditions.Tiers) > 0 && !slices.Contains(r.Conditions.Tiers, tier) {
			continue
		}
		if best == nil || better(r, best) {
			best = r
		}
	}
	return best
}

// defaultShopSlabs is the platform's shop token fee bands for this store (service, city, zone).
func defaultShopSlabs(cfg *Config, st StoreInfo) []ValueSlab {
	sf := cfg.ShopFee
	slabs := sf.Slabs
	if s, ok := sf.ByService[st.Service]; ok && st.Service != "" && len(s) > 0 {
		slabs = s
	}
	if s, ok := sf.ByCity[st.CityID]; ok && st.CityID != "" && len(s) > 0 {
		slabs = s
	}
	if s, ok := sf.ByZone[st.ZoneID]; ok && st.ZoneID != "" && len(s) > 0 {
		slabs = s
	}
	if slabs == nil {
		return []ValueSlab{}
	}
	return slabs
}

// PilotCharges is a pilot's pay and token fee as the pilot's console page and the pilot app show
// them: the pilot's own terms where set, the vehicle's published values elsewhere.
type PilotCharges struct {
	Vehicle string `json:"vehicle"`
	// Pay is the pay per delivery; RainBonusPaise and SurgeBonusPaise are added in rain and surge.
	Pay             VehiclePay `json:"pay"`
	RainBonusPaise  int64      `json:"rain_bonus_paise"`
	SurgeBonusPaise int64      `json:"surge_bonus_paise"`
	// TokenFee is what the pilot pays the platform per delivered job, by distance.
	TokenFee DistanceFee `json:"token_fee"`
	// Own names the fields set by the pilot's own terms (base, free_distance, per_km, extra_stop,
	// route_bonus, token_fee); the rest are the vehicle's published values.
	Own []string `json:"own"`
}

// PilotChargesFor lists a pilot's pay and token fee on vehicle.
func PilotChargesFor(cfg *Config, vehicle string, t *PilotTerms, tokenFee *DistanceFee) PilotCharges {
	c := PilotCharges{Vehicle: vehicle, Pay: EffectiveVehiclePay(cfg, vehicle, t), RainBonusPaise: cfg.PilotPay.RainBonusPaise,
		SurgeBonusPaise: cfg.PilotPay.SurgeBonusPaise, Own: []string{}}
	if t != nil {
		for name, set := range map[string]bool{"base": t.BasePaise != nil, "free_distance": t.FreeDistanceM != nil, "per_km": t.PerKmPaise != nil,
			"extra_stop": t.PerExtraStopPaise != nil, "route_bonus": t.RouteBonusPaise != nil} {
			if set {
				c.Own = append(c.Own, name)
			}
		}
		slices.Sort(c.Own)
	}
	c.TokenFee = cfg.PilotTokenFee[vehicle]
	if tokenFee != nil && len(tokenFee.Slabs) > 0 {
		c.TokenFee = *tokenFee
		c.Own = append(c.Own, "token_fee")
	}
	if c.TokenFee.Slabs == nil {
		c.TokenFee.Slabs = []Slab{}
	}
	return c
}

// ValidateDistanceFee checks a pilot's own token fee bands; the message is shown as it is.
func ValidateDistanceFee(d DistanceFee) error {
	return validateDistanceSlabs("The token fee", d.Slabs, d.PerExtraKmPaise)
}

// ValidateValueSlabs checks a store's own token fee bands by item value; the message is shown as it is.
func ValidateValueSlabs(slabs []ValueSlab) error {
	if len(slabs) > maxStoreSlabs {
		return errBadValueSlabs
	}
	var last int64
	for i, s := range slabs {
		if s.FeePaise < 0 || s.FeePaise > maxStoreFeePaise {
			return errBadFee
		}
		if s.UpToPaise == 0 { // "and above": only the last band
			if i != len(slabs)-1 {
				return errBadValueSlabs
			}
			continue
		}
		if s.UpToPaise <= last || s.UpToPaise > maxStoreCartPaise {
			return errBadValueSlabs
		}
		last = s.UpToPaise
	}
	return nil
}
