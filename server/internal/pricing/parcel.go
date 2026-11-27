package pricing

import (
	"errors"
	"fmt"
	"time"
)

// Parcel pick-up and drop: a customer books a pilot to carry their own package from A to B.
// The platform itself sells this delivery service, so the customer pays the platform directly.

// WeightSlab adds a charge for parcels up to UpToG grams.
type WeightSlab struct {
	UpToG      int   `json:"up_to_g"`
	ExtraPaise int64 `json:"extra_paise"`
}

// ParcelConfig prices parcel deliveries.
type ParcelConfig struct {
	Enabled       bool           `json:"enabled"`
	BasePaise     int64          `json:"base_paise"` // covers the first FreeDistanceM
	FreeDistanceM int            `json:"free_distance_m"`
	PerKmPaise    int64          `json:"per_km_paise"` // each started km beyond FreeDistanceM
	WeightSlabs   []WeightSlab   `json:"weight_slabs"` // in increasing order
	MaxWeightG    int            `json:"max_weight_g"`
	MaxDistanceM  int            `json:"max_distance_m"`
	SlotAdjustBP  map[string]int `json:"slot_adjust_bp"` // +2000 = 20% more for immediate, -2000 = 20% off next-day
	GSTRateBP     int            `json:"gst_rate_bp"`    // courier services (usually 18%)
	SAC           string         `json:"sac"`
	PilotShareBP  int            `json:"pilot_share_bp"` // pilot's share of the delivery charge (excl. GST)
	MinPilotPaise int64          `json:"min_pilot_paise"`
}

// DefaultParcel returns sensible starting parcel prices.
func DefaultParcel() ParcelConfig {
	return ParcelConfig{
		Enabled: true, BasePaise: 4900, FreeDistanceM: 2000, PerKmPaise: 1000,
		WeightSlabs: []WeightSlab{{UpToG: 2000, ExtraPaise: 0}, {UpToG: 5000, ExtraPaise: 2000}, {UpToG: 10000, ExtraPaise: 4000}, {UpToG: 20000, ExtraPaise: 8000}},
		MaxWeightG:  20000, MaxDistanceM: 25000,
		SlotAdjustBP: map[string]int{TierInstant: 2000, TierH1: 1000, TierH4: 0, TierSameDay: -2000},
		GSTRateBP:    1800, SAC: "996812", PilotShareBP: 7000, MinPilotPaise: 3000,
	}
}

// validate checks a parcel configuration.
func (p ParcelConfig) validate() error {
	var errs []error
	if p.BasePaise < 0 || p.PerKmPaise < 0 || p.FreeDistanceM < 0 || p.MinPilotPaise < 0 {
		errs = append(errs, errors.New("parcels: amounts cannot be negative"))
	}
	if p.MaxWeightG <= 0 || p.MaxDistanceM <= 0 {
		errs = append(errs, errors.New("parcels: maximum weight and distance must be positive"))
	}
	for i, s := range p.WeightSlabs {
		if s.UpToG <= 0 || s.ExtraPaise < 0 || (i > 0 && s.UpToG <= p.WeightSlabs[i-1].UpToG) {
			errs = append(errs, errors.New("parcels: weight slabs must be positive and in increasing order"))
			break
		}
	}
	for sl, bp := range p.SlotAdjustBP {
		if !isSlot(sl) || bp < -5000 || bp > 10000 {
			errs = append(errs, fmt.Errorf("parcels: tier adjustment for %q must be between -50%% and +100%%", sl))
		}
	}
	if p.GSTRateBP < 0 || p.GSTRateBP > 4000 || p.PilotShareBP < 0 || p.PilotShareBP > 10000 {
		errs = append(errs, errors.New("parcels: GST must be 0–40% and the pilot share 0–100%"))
	}
	return errors.Join(errs...)
}

// Parcel errors.
var (
	ErrParcelOff      = errors.New("parcel delivery is not available right now")
	ErrParcelTooHeavy = errors.New("this parcel is too heavy for our pilots")
	ErrParcelTooFar   = errors.New("this distance is beyond our parcel service area")
	ErrParcelWeight   = errors.New("enter the parcel's weight")
)

// ParcelInput is everything needed to price one parcel.
type ParcelInput struct {
	Config        *Config
	ConfigVersion int64
	Tier          string
	DistanceM     int
	WeightG       int
	PaymentMethod string // upi_platform or cash ("" while browsing)
	TipPaise      int64
	SameState     bool // pickup and drop in the same state (CGST+SGST) — almost always true
}

// ParcelQuote is a priced parcel delivery.
type ParcelQuote struct {
	ConfigVersion       int64     `json:"config_version"`
	Tier                string    `json:"tier"`
	DistanceM           int       `json:"distance_m"`
	WeightG             int       `json:"weight_g"`
	BasePaise           int64     `json:"base_paise"`
	DistancePaise       int64     `json:"distance_paise"`
	WeightPaise         int64     `json:"weight_paise"`
	SlotAdjustPaise     int64     `json:"slot_adjust_paise"` // negative = discount
	ChargePaise         int64     `json:"charge_paise"`      // delivery charge excluding GST
	Taxes               []TaxLine `json:"taxes"`
	GSTPaise            int64     `json:"gst_paise"`
	TipPaise            int64     `json:"tip_paise"`
	RoundingPaise       int64     `json:"rounding_paise"`
	TotalPaise          int64     `json:"total_paise"`
	PilotPayoutPaise    int64     `json:"pilot_payout_paise"`
	PlatformMarginPaise int64     `json:"platform_margin_paise"`
}

// CalculateParcel prices a parcel delivery.
func CalculateParcel(in ParcelInput) (*ParcelQuote, error) {
	cfg := in.Config
	if cfg == nil {
		return nil, errors.New("pricing config is missing")
	}
	pc := cfg.Parcel
	if !pc.Enabled {
		return nil, ErrParcelOff
	}
	if sc, ok := cfg.Tiers[in.Tier]; !ok || !sc.Enabled {
		return nil, ErrTier
	}
	switch in.PaymentMethod {
	case "", "upi_platform", PayCash:
	default:
		return nil, ErrPayMethod
	}
	if in.WeightG <= 0 {
		return nil, ErrParcelWeight
	}
	if in.WeightG > pc.MaxWeightG {
		return nil, ErrParcelTooHeavy
	}
	if in.DistanceM > pc.MaxDistanceM {
		return nil, ErrParcelTooFar
	}
	if in.TipPaise < 0 || (cfg.MaxTipPaise > 0 && in.TipPaise > cfg.MaxTipPaise) {
		return nil, ErrTipTooHigh
	}
	q := &ParcelQuote{ConfigVersion: in.ConfigVersion, Tier: in.Tier, DistanceM: in.DistanceM, WeightG: in.WeightG, TipPaise: in.TipPaise}
	q.BasePaise = pc.BasePaise
	if extra := in.DistanceM - pc.FreeDistanceM; extra > 0 {
		q.DistancePaise = int64((extra+999)/1000) * pc.PerKmPaise
	}
	for _, s := range pc.WeightSlabs {
		if in.WeightG <= s.UpToG {
			q.WeightPaise = s.ExtraPaise
			break
		}
	}
	sub := q.BasePaise + q.DistancePaise + q.WeightPaise
	q.SlotAdjustPaise = mulBP(sub, pc.SlotAdjustBP[in.Tier])
	q.ChargePaise = max(sub+q.SlotAdjustPaise, q.BasePaise/2)
	q.SlotAdjustPaise = q.ChargePaise - sub
	q.GSTPaise = mulBP(q.ChargePaise, pc.GSTRateBP)
	if q.GSTPaise > 0 {
		tl := taxLine("service", fmt.Sprintf("GST on delivery %s", pct(pc.GSTRateBP)), pc.GSTRateBP, q.ChargePaise, q.GSTPaise, in.SameState)
		tl.SAC = pc.SAC
		q.Taxes = append(q.Taxes, tl)
	}
	total := q.ChargePaise + q.GSTPaise + q.TipPaise
	if cfg.RoundToRupee {
		rounded := divRound(total, 100) * 100
		q.RoundingPaise = rounded - total
		total = rounded
	}
	q.TotalPaise = total
	if in.PaymentMethod == PayCash && cfg.MaxCashPaise > 0 && q.TotalPaise > cfg.MaxCashPaise {
		return nil, ErrCashLimit
	}
	q.PilotPayoutPaise = max(mulBP(q.ChargePaise, pc.PilotShareBP), pc.MinPilotPaise)
	q.PlatformMarginPaise = q.ChargePaise + q.RoundingPaise - q.PilotPayoutPaise
	return q, nil
}

// ParcelWindow is Window for parcels (no store preparation time, only a short pick-up lead).
func ParcelWindow(cfg *Config, tier string, now time.Time, travelMin int) (time.Time, time.Time, error) {
	return Window(cfg, tier, now, 8, travelMin)
}
