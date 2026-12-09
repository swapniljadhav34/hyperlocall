package pricing

import (
	"errors"
	"fmt"
	"time"
)

// Parcels and transport: a customer books a pilot to carry their own goods from A to B, with up to
// 3 stops on the way, on the vehicle class they choose (and helpers for heavy goods). The platform
// itself sells this delivery service, so the customer pays the platform directly.

// Vehicle classes, smallest first (MASTER_PROMPT 5.3).
var VehicleClasses = []string{"bicycle", "bike", "three_wheeler", "mini_truck"}

// WeightSlab adds a charge for two-wheeler parcels up to UpToG grams.
type WeightSlab struct {
	UpToG      int   `json:"up_to_g"`
	ExtraPaise int64 `json:"extra_paise"`
}

// ParcelVehicle prices one vehicle class and says what it can carry.
type ParcelVehicle struct {
	BasePaise      int64 `json:"base_paise"` // covers the first FreeDistanceM
	FreeDistanceM  int   `json:"free_distance_m"`
	PerKmPaise     int64 `json:"per_km_paise"` // each started km beyond FreeDistanceM
	MaxWeightG     int   `json:"max_weight_g"`
	MaxDistanceM   int   `json:"max_distance_m"`
	HelpersAllowed bool  `json:"helpers_allowed"` // loaders can come along (heavy vehicles)
}

// ParcelConfig prices parcel and transport deliveries.
type ParcelConfig struct {
	Enabled  bool                     `json:"enabled"`
	Vehicles map[string]ParcelVehicle `json:"vehicles"`
	// WeightSlabs add a charge for heavier parcels on a bicycle or bike, in increasing order.
	WeightSlabs []WeightSlab `json:"weight_slabs"`
	// HelperPaise is charged for each helper; it goes in full to the pilot, who brings them.
	HelperPaise int64 `json:"helper_paise"`
	MaxHelpers  int   `json:"max_helpers"`
	// StopPaise is charged for each stop between the pickup and the final drop.
	StopPaise int64 `json:"stop_paise"`
	MaxStops  int   `json:"max_stops"`
	// SlotAdjustBP: +2000 = 20% more for Instant, -2000 = 20% off for Today.
	SlotAdjustBP map[string]int `json:"slot_adjust_bp"`
	GSTRateBP    int            `json:"gst_rate_bp"` // courier and transport services (CA)
	SAC          string         `json:"sac"`
	// PilotShareBP is the pilot's share of the delivery charge without helpers and GST.
	PilotShareBP  int   `json:"pilot_share_bp"`
	MinPilotPaise int64 `json:"min_pilot_paise"`
	// MaxDeclaredValuePaise is the most a parcel may be declared to be worth (transit cover, 5.16.8).
	MaxDeclaredValuePaise int64 `json:"max_declared_value_paise"`
}

// DefaultParcel returns sensible starting parcel prices. Vehicle limits follow MASTER_PROMPT 5.3:
// bicycle 8 kg / 2 km, bike 20 kg / 7 km, three-wheeler 500 kg / 15 km, mini truck 750 kg / 25 km.
func DefaultParcel() ParcelConfig {
	return ParcelConfig{
		Enabled: true,
		Vehicles: map[string]ParcelVehicle{
			"bicycle":       {BasePaise: 3900, FreeDistanceM: 1000, PerKmPaise: 1000, MaxWeightG: 8000, MaxDistanceM: 2000},
			"bike":          {BasePaise: 4900, FreeDistanceM: 2000, PerKmPaise: 1000, MaxWeightG: 20000, MaxDistanceM: 7000},
			"three_wheeler": {BasePaise: 19900, FreeDistanceM: 2000, PerKmPaise: 2200, MaxWeightG: 500000, MaxDistanceM: 15000, HelpersAllowed: true},
			"mini_truck":    {BasePaise: 34900, FreeDistanceM: 2000, PerKmPaise: 3000, MaxWeightG: 750000, MaxDistanceM: 25000, HelpersAllowed: true},
		},
		WeightSlabs:  []WeightSlab{{UpToG: 2000, ExtraPaise: 0}, {UpToG: 5000, ExtraPaise: 2000}, {UpToG: 10000, ExtraPaise: 4000}, {UpToG: 20000, ExtraPaise: 8000}},
		HelperPaise:  15000,
		MaxHelpers:   2,
		StopPaise:    2000,
		MaxStops:     3,
		SlotAdjustBP: map[string]int{TierInstant: 2000, TierH1: 1000, TierH4: 0, TierSameDay: -2000},
		GSTRateBP:    1800, SAC: "996812", PilotShareBP: 7000, MinPilotPaise: 3000,
		MaxDeclaredValuePaise: 500000,
	}
}

// validate checks a parcel configuration.
func (p ParcelConfig) validate() error {
	var errs []error
	if len(p.Vehicles) == 0 {
		errs = append(errs, errors.New("parcels: set the prices of at least one vehicle"))
	}
	for name, v := range p.Vehicles {
		known := false
		for _, c := range VehicleClasses {
			known = known || c == name
		}
		if !known {
			errs = append(errs, fmt.Errorf("parcels: unknown vehicle %q", name))
		}
		if v.BasePaise < 0 || v.PerKmPaise < 0 || v.FreeDistanceM < 0 {
			errs = append(errs, fmt.Errorf("parcels: %s amounts cannot be negative", name))
		}
		if v.MaxWeightG <= 0 || v.MaxDistanceM <= 0 {
			errs = append(errs, fmt.Errorf("parcels: %s needs a positive weight and distance limit", name))
		}
	}
	for i, s := range p.WeightSlabs {
		if s.UpToG <= 0 || s.ExtraPaise < 0 || (i > 0 && s.UpToG <= p.WeightSlabs[i-1].UpToG) {
			errs = append(errs, errors.New("parcels: weight slabs must be positive and in increasing order"))
			break
		}
	}
	if p.HelperPaise < 0 || p.StopPaise < 0 || p.MinPilotPaise < 0 || p.MaxDeclaredValuePaise < 0 {
		errs = append(errs, errors.New("parcels: amounts cannot be negative"))
	}
	if p.MaxHelpers < 0 || p.MaxHelpers > 4 || p.MaxStops < 0 || p.MaxStops > 3 {
		errs = append(errs, errors.New("parcels: at most 4 helpers and 3 stops"))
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
	ErrParcelVehicle  = errors.New("choose a vehicle we offer")
	ErrParcelTooHeavy = errors.New("this is too heavy for the chosen vehicle")
	ErrParcelTooFar   = errors.New("this distance is beyond what the chosen vehicle covers")
	ErrParcelWeight   = errors.New("enter the parcel's weight")
	ErrParcelHelpers  = errors.New("helpers are available only with a three-wheeler or mini truck, up to the limit shown")
	ErrParcelStops    = errors.New("too many stops")
	ErrParcelValue    = errors.New("the declared value is above the limit we can carry")
)

// ParcelInput is everything needed to price one parcel or transport job.
type ParcelInput struct {
	Config             *Config
	ConfigVersion      int64
	Tier               string
	Vehicle            string
	DistanceM          int // the whole road: pickup, every stop, then the drop
	WeightG            int
	Helpers            int
	Stops              int // stops between the pickup and the final drop
	DeclaredValuePaise int64
	PaymentMethod      string // upi_platform or cash ("" while browsing)
	TipPaise           int64
	SameState          bool // pickup and drop in the same state (CGST+SGST) — almost always true
	// DirectPilotPay: the sender (at pickup) or receiver (at drop) pays the pilot directly, and the
	// pilot keeps the whole fare (DECISIONS T46). No GST is added on the bill: the section 9(5) GST
	// is taken from the pilot's tokens (CA).
	DirectPilotPay bool
}

// ParcelQuote is a priced parcel delivery.
type ParcelQuote struct {
	ConfigVersion       int64     `json:"config_version"`
	Tier                string    `json:"tier"`
	Vehicle             string    `json:"vehicle"`
	DistanceM           int       `json:"distance_m"`
	WeightG             int       `json:"weight_g"`
	Helpers             int       `json:"helpers"`
	Stops               int       `json:"stops"`
	BasePaise           int64     `json:"base_paise"`
	DistancePaise       int64     `json:"distance_paise"`
	WeightPaise         int64     `json:"weight_paise"`
	StopsPaise          int64     `json:"stops_paise"`
	HelpersPaise        int64     `json:"helpers_paise"`
	SlotAdjustPaise     int64     `json:"slot_adjust_paise"` // negative = discount
	ChargePaise         int64     `json:"charge_paise"`      // the delivery charge without GST (helpers included)
	Taxes               []TaxLine `json:"taxes"`
	GSTPaise            int64     `json:"gst_paise"`
	TipPaise            int64     `json:"tip_paise"`
	RoundingPaise       int64     `json:"rounding_paise"`
	TotalPaise          int64     `json:"total_paise"`
	PilotPayoutPaise    int64     `json:"pilot_payout_paise"` // without the tip
	PlatformMarginPaise int64     `json:"platform_margin_paise"`
	// DirectPilotPay is true when the whole total is paid to the pilot directly.
	DirectPilotPay bool `json:"direct_pilot_pay,omitempty"`
}

// CalculateParcel prices a parcel or transport job.
func CalculateParcel(in ParcelInput) (*ParcelQuote, error) {
	cfg := in.Config
	if cfg == nil {
		return nil, errors.New("pricing config is missing")
	}
	pc := cfg.Parcel
	if !pc.Enabled {
		return nil, ErrParcelOff
	}
	if sc, ok := cfg.Tiers[in.Tier]; !ok || !sc.Enabled || in.Tier == TierScheduled {
		return nil, ErrTier
	}
	switch in.PaymentMethod {
	case "", PayUPIPlatform, PayCash:
	default:
		return nil, ErrPayMethod
	}
	v, ok := pc.Vehicles[in.Vehicle]
	if !ok {
		return nil, ErrParcelVehicle
	}
	if in.WeightG <= 0 {
		return nil, ErrParcelWeight
	}
	if in.WeightG > v.MaxWeightG {
		return nil, ErrParcelTooHeavy
	}
	if in.DistanceM < 0 || in.DistanceM > v.MaxDistanceM {
		return nil, ErrParcelTooFar
	}
	if in.Helpers < 0 || in.Helpers > pc.MaxHelpers || (in.Helpers > 0 && !v.HelpersAllowed) {
		return nil, ErrParcelHelpers
	}
	if in.Stops < 0 || in.Stops > pc.MaxStops {
		return nil, ErrParcelStops
	}
	if in.DeclaredValuePaise < 0 || in.DeclaredValuePaise > pc.MaxDeclaredValuePaise {
		return nil, ErrParcelValue
	}
	if in.TipPaise < 0 || (cfg.MaxTipPaise > 0 && in.TipPaise > cfg.MaxTipPaise) {
		return nil, ErrTipTooHigh
	}
	q := &ParcelQuote{ConfigVersion: in.ConfigVersion, Tier: in.Tier, Vehicle: in.Vehicle, DistanceM: in.DistanceM, WeightG: in.WeightG,
		Helpers: in.Helpers, Stops: in.Stops, TipPaise: in.TipPaise}
	q.BasePaise = v.BasePaise
	if extra := in.DistanceM - v.FreeDistanceM; extra > 0 {
		q.DistancePaise = int64((extra+999)/1000) * v.PerKmPaise
	}
	if !v.HelpersAllowed { // weight slabs are for two-wheelers; heavy vehicles price by the vehicle
		for _, s := range pc.WeightSlabs {
			if in.WeightG <= s.UpToG {
				q.WeightPaise = s.ExtraPaise
				break
			}
		}
	}
	q.StopsPaise = int64(in.Stops) * pc.StopPaise
	sub := q.BasePaise + q.DistancePaise + q.WeightPaise + q.StopsPaise
	q.SlotAdjustPaise = mulBP(sub, pc.SlotAdjustBP[in.Tier])
	ride := max(sub+q.SlotAdjustPaise, q.BasePaise/2)
	q.SlotAdjustPaise = ride - sub
	q.HelpersPaise = int64(in.Helpers) * pc.HelperPaise
	q.ChargePaise = ride + q.HelpersPaise
	q.DirectPilotPay = in.DirectPilotPay
	if !in.DirectPilotPay {
		q.GSTPaise = mulBP(q.ChargePaise, pc.GSTRateBP)
	}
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
	// The pilot gets a share of the ride and the whole helper charge (they bring and pay the helpers).
	q.PilotPayoutPaise = max(mulBP(ride, pc.PilotShareBP), pc.MinPilotPaise) + q.HelpersPaise
	if in.DirectPilotPay {
		// The pilot keeps the whole fare; HyperLocall earns only its dispatch fee from the tokens.
		q.PilotPayoutPaise = q.ChargePaise + q.RoundingPaise
	}
	q.PlatformMarginPaise = q.ChargePaise + q.RoundingPaise - q.PilotPayoutPaise
	return q, nil
}

// ParcelWindow is Window for parcels (no store preparation time, only a short pick-up lead).
func ParcelWindow(cfg *Config, tier string, now time.Time, travelMin int) (time.Time, time.Time, error) {
	return Window(cfg, tier, now, 8, travelMin)
}

// ScrapSettlement is what a scrap dealer owes the platform for a pickup worth valuePaise: the
// commission and GST on it (5.16.1 dues). The customer sells; no GST is charged on the customer's
// side and no TDS is taken from them. (CA)
func ScrapSettlement(cfg *Config, valuePaise int64, commissionBP int) Settlement {
	s := Settlement{StoreGrossPaise: valuePaise, CommissionBP: commissionBP}
	s.CommissionPaise = mulBP(valuePaise, commissionBP)
	s.CommissionGSTPaise = mulBP(s.CommissionPaise, cfg.Tax.CommissionGSTRateBP)
	s.VendorDuesPaise = s.CommissionPaise + s.CommissionGSTPaise
	s.GSTPayablePaise = s.CommissionGSTPaise
	s.PlatformMarginPaise = s.CommissionPaise
	return s
}
