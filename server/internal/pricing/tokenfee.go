package pricing

import (
	"errors"
	"fmt"
)

// ValueSlab is one band of the shop token fee: an order whose item value (without GST) is at most
// UpToPaise pays FeePaise. UpToPaise 0 on the last band means "and above".
type ValueSlab struct {
	UpToPaise int64 `json:"up_to_paise"`
	FeePaise  int64 `json:"fee_paise"`
}

// ShopFeeConfig is the flat token fee a shop pays per delivered order, by the order's item value
// (DECISIONS 2). The most specific set wins: store terms, then zone, city, service, then the
// default. Pickup orders use PickupSlabs when set. Every set empty = no fee.
type ShopFeeConfig struct {
	Slabs       []ValueSlab            `json:"slabs"`
	PickupSlabs []ValueSlab            `json:"pickup_slabs,omitempty"`
	ByService   map[string][]ValueSlab `json:"by_service,omitempty"`
	ByCity      map[string][]ValueSlab `json:"by_city,omitempty"`
	ByZone      map[string][]ValueSlab `json:"by_zone,omitempty"`
}

// DistanceFee is a pilot's token fee for one vehicle: distance bands, then PerExtraKmPaise for each
// started km beyond the last band.
type DistanceFee struct {
	Slabs           []Slab `json:"slabs"`
	PerExtraKmPaise int64  `json:"per_extra_km_paise"`
}

// ShopFeeInput is what the shop fee depends on.
type ShopFeeInput struct {
	ItemValuePaise int64
	Service        string
	CityID, ZoneID string
	Pickup         bool
	StoreSlabs     []ValueSlab // the store's own terms (nil = none)
}

// ShopFee is the flat token fee for one order (0 when nothing is configured).
func ShopFee(cfg *Config, in ShopFeeInput) int64 {
	if cfg == nil {
		return 0
	}
	sf := cfg.ShopFee
	slabs := sf.Slabs
	if s, ok := sf.ByService[in.Service]; ok && in.Service != "" && len(s) > 0 {
		slabs = s
	}
	if s, ok := sf.ByCity[in.CityID]; ok && in.CityID != "" && len(s) > 0 {
		slabs = s
	}
	if s, ok := sf.ByZone[in.ZoneID]; ok && in.ZoneID != "" && len(s) > 0 {
		slabs = s
	}
	if len(in.StoreSlabs) > 0 {
		slabs = in.StoreSlabs
	}
	if in.Pickup && len(sf.PickupSlabs) > 0 && len(in.StoreSlabs) == 0 {
		slabs = sf.PickupSlabs
	}
	return valueSlabFee(slabs, in.ItemValuePaise)
}

// valueSlabFee finds the band for value; above every band the last band's fee applies.
func valueSlabFee(slabs []ValueSlab, value int64) int64 {
	if len(slabs) == 0 || value <= 0 {
		return 0
	}
	for _, s := range slabs {
		if s.UpToPaise == 0 || value <= s.UpToPaise {
			return s.FeePaise
		}
	}
	return slabs[len(slabs)-1].FeePaise
}

// PilotTokenFee is the token fee a pilot pays for one delivered job of distanceM on vehicle.
// A return leg pays nothing. When the vehicle has no slabs it is 0 (the caller may fall back to the
// legacy flat fee when the admin switch allows it).
func PilotTokenFee(cfg *Config, vehicle string, distanceM int, returnLeg bool) int64 {
	if cfg == nil || returnLeg || distanceM < 0 {
		return 0
	}
	df, ok := cfg.PilotTokenFee[vehicle]
	if !ok || len(df.Slabs) == 0 {
		return 0
	}
	return slabFee(Formula{Slabs: df.Slabs, PerExtraKmPaise: df.PerExtraKmPaise}, distanceM)
}

// HasPilotTokenFee reports whether any slabs are set for the vehicle.
func HasPilotTokenFee(cfg *Config, vehicle string) bool {
	if cfg == nil {
		return false
	}
	df, ok := cfg.PilotTokenFee[vehicle]
	return ok && len(df.Slabs) > 0
}

// SuggestedShopFee is the owner's suggested slab set (shown as "Use suggested", never applied
// until the admin publishes it).
func SuggestedShopFee() ShopFeeConfig {
	return ShopFeeConfig{
		Slabs:       []ValueSlab{{19900, 400}, {49900, 800}, {99900, 1200}, {0, 1800}},
		PickupSlabs: []ValueSlab{{19900, 200}, {49900, 400}, {99900, 600}, {0, 900}},
	}
}

// SuggestedPilotTokenFee is the owner's suggested pilot slabs per vehicle.
func SuggestedPilotTokenFee() map[string]DistanceFee {
	return map[string]DistanceFee{
		"bicycle":       {Slabs: []Slab{{UpToM: 2000, FeePaise: 100}, {UpToM: 3500, FeePaise: 200}}},
		"bike":          {Slabs: []Slab{{UpToM: 2000, FeePaise: 200}, {UpToM: 4000, FeePaise: 300}, {UpToM: 7000, FeePaise: 400}}, PerExtraKmPaise: 100},
		"three_wheeler": {Slabs: []Slab{{UpToM: 5000, FeePaise: 1000}, {UpToM: 10000, FeePaise: 1500}}, PerExtraKmPaise: 150},
		"mini_truck":    {Slabs: []Slab{{UpToM: 5000, FeePaise: 1500}, {UpToM: 10000, FeePaise: 2500}}, PerExtraKmPaise: 200},
	}
}

// validateValueSlabs checks one value slab set.
func validateValueSlabs(where string, slabs []ValueSlab) error {
	for i, s := range slabs {
		if s.FeePaise < 0 || s.FeePaise > 1_000_000 {
			return fmt.Errorf("%s: band %d fee must be between ₹0 and ₹10,000", where, i+1)
		}
		last := i == len(slabs)-1
		if s.UpToPaise < 0 || (s.UpToPaise == 0 && !last) {
			return fmt.Errorf("%s: only the last band may be open-ended", where)
		}
		if i > 0 && s.UpToPaise != 0 && s.UpToPaise <= slabs[i-1].UpToPaise {
			return fmt.Errorf("%s: bands must rise in value", where)
		}
	}
	return nil
}

// validateTokenFees checks the shop and pilot token fee sets.
func (c *Config) validateTokenFees() []error {
	var errs []error
	add := func(err error) {
		if err != nil {
			errs = append(errs, err)
		}
	}
	add(validateValueSlabs("shop fee", c.ShopFee.Slabs))
	add(validateValueSlabs("shop fee (pickup)", c.ShopFee.PickupSlabs))
	for k, s := range c.ShopFee.ByService {
		add(validateValueSlabs("shop fee for "+k, s))
	}
	for k, s := range c.ShopFee.ByCity {
		add(validateValueSlabs("shop fee for city "+k, s))
	}
	for k, s := range c.ShopFee.ByZone {
		add(validateValueSlabs("shop fee for zone "+k, s))
	}
	for v, df := range c.PilotTokenFee {
		if df.PerExtraKmPaise < 0 {
			add(fmt.Errorf("pilot fee for %s: per km cannot be negative", v))
		}
		for j, s := range df.Slabs {
			if s.UpToM <= 0 || s.FeePaise < 0 {
				add(fmt.Errorf("pilot fee for %s: band %d needs a positive distance and a fee of ₹0 or more", v, j+1))
			}
			if j > 0 && s.UpToM <= df.Slabs[j-1].UpToM {
				add(fmt.Errorf("pilot fee for %s: bands must rise in distance", v))
			}
		}
	}
	if len(errs) > 0 {
		return []error{errors.Join(errs...)}
	}
	return nil
}

// ReturnShare is the part of a shop fee given back when items worth returnedPaise out of an order's
// itemValuePaise come back (rounded down, never more than the fee).
func ReturnShare(feePaise, itemValuePaise, returnedPaise int64) int64 {
	if feePaise <= 0 || itemValuePaise <= 0 || returnedPaise <= 0 {
		return 0
	}
	return min(feePaise*min(returnedPaise, itemValuePaise)/itemValuePaise, feePaise)
}

// TokenFeeGST is GST on a token fee (tax.token_fee_gst_bp in the pricing config, CA).
func TokenFeeGST(cfg *Config, fee int64) int64 {
	if cfg == nil || fee <= 0 {
		return 0
	}
	bp := cfg.Tax.TokenFeeGSTBP
	if bp <= 0 {
		bp = cfg.Tax.CommissionGSTRateBP
	}
	return mulBP(fee, bp)
}
