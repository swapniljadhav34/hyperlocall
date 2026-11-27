package orders

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/coins"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/partners"
	"hyperlocall/internal/pricecfg"
	"hyperlocall/internal/pricing"
	"hyperlocall/internal/promo"
	"hyperlocall/internal/secretbox"
	"hyperlocall/internal/services"
	"hyperlocall/internal/settings"
	"hyperlocall/internal/tax"
	"hyperlocall/internal/users"
)

// Service holds what the order code needs.
type Service struct {
	// Pool is the database.
	Pool *pgxpool.Pool
	// Settings holds the order, cancellation and coin settings.
	Settings *settings.Store
	// Pricing is the published pricing configuration.
	Pricing *pricecfg.Store
	// Catalog is the services catalogue with the switchboard.
	Catalog *services.Catalog
	// Box seals delivery and pickup codes.
	Box *secretbox.Box
	// TrustProxy makes ClientIP read X-Forwarded-For (behind Caddy only).
	TrustProxy bool
	// Now returns the current time (tests may fix it).
	Now func() time.Time
	// OnDelivered runs inside the delivery's transaction (settlement and invoices, package settle).
	OnDelivered func(ctx context.Context, tx pgx.Tx, orderID string) error
}

// now returns the current time.
func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// LineIn is one basket line the app sends: only ids and quantities (prices come from the server).
type LineIn struct {
	OfferID          string `json:"offer_id"`
	Qty              int    `json:"qty"`
	SubstitutionPref string `json:"substitution_pref"` // none, similar (default), call
}

// QuoteRequest is a basket for one store.
type QuoteRequest struct {
	StoreID        string     `json:"store_id"`
	AddressID      string     `json:"address_id"`
	Items          []LineIn   `json:"items"`
	Tier           string     `json:"tier"`
	ScheduledStart *time.Time `json:"scheduled_start,omitempty"`
	ScheduledEnd   *time.Time `json:"scheduled_end,omitempty"`
	PaymentMethod  string     `json:"payment_method"`
	CouponCode     string     `json:"coupon_code"`
	TipPaise       int64      `json:"tip_paise"`
	UseCoins       bool       `json:"use_coins"`
	DeviceHash     string     `json:"device_hash"`
}

// line is one priced basket line.
type line struct {
	LineIn
	productID, name, unit, hsn, serviceKey, returnCondition string
	categoryID                                              int64
	unitPaise, mrp                                          int64
	gstBP, commissionBP, returnHours, coinBP                int
	highValue, openBox                                      bool
	offerTitle                                              string
}

// TierOption is one delivery tier that can be met right now, with its window and delivery charge.
type TierOption struct {
	Tier        string    `json:"tier"`
	Label       string    `json:"label"`
	Subtitle    string    `json:"subtitle"`
	WindowStart time.Time `json:"window_start"`
	WindowEnd   time.Time `json:"window_end"`
	ETAMinutes  int       `json:"eta_minutes,omitempty"` // live estimate for Instant
	FeePaise    int64     `json:"delivery_fee_paise"`
}

// Built is a fully checked and priced basket.
type Built struct {
	Quote          *pricing.Quote `json:"bill"`
	Tiers          []TierOption   `json:"tiers"`
	PaymentMethods []string       `json:"payment_methods"`
	StoreName      string         `json:"store_name"`
	SellerName     string         `json:"seller_name"`
	Policy         []string       `json:"policy"`
	HasHighValue   bool           `json:"has_high_value"`
	ProOnly        bool           `json:"pro_only"`
	CoinsAvailable int64          `json:"coins_available_paise"`

	lines         []line
	store         partners.Store
	address       users.Address
	addressJSON   []byte
	cityID        int64
	zoneID        *int64
	distanceM     int
	serviceKey    string
	window        TierOption
	coupon        *pricing.Coupon
	previousDues  []int64 // ids of open dues settled by this order
	configVersion int64
	tierConfig    *pricing.Config
}

// errs for quotes.
var (
	errAreaNotServed = httpx.Unprocessable("area_not_served", "Sorry, we do not deliver to this address yet.")
	errStoreFar      = httpx.Unprocessable("store_too_far", "This store does not deliver to this address.")
	errStoreClosed   = httpx.Unprocessable("store_unavailable", "This store is not taking orders right now.")
)

// build checks and prices a basket for a customer. Nothing is saved.
func (s *Service) build(ctx context.Context, q db.Querier, userID, phone string, req QuoteRequest) (*Built, error) {
	now := s.now()
	if len(req.Items) == 0 || len(req.Items) > 100 {
		return nil, httpx.Unprocessable("bad_basket", "A basket has 1 to 100 lines.")
	}
	if req.TipPaise < 0 {
		return nil, httpx.Unprocessable("bad_tip", "A tip cannot be negative.")
	}
	b := &Built{}
	addr, err := users.LoadAddress(ctx, q, userID, req.AddressID)
	if err != nil {
		return nil, err
	}
	b.address = addr
	b.addressJSON, _ = json.Marshal(addr)
	place, err := services.Locate(ctx, q, addr.Lat, addr.Lng)
	if err != nil {
		return nil, err
	}
	if place.CityID == 0 {
		return nil, errAreaNotServed
	}
	b.cityID = place.CityID
	var zone int64
	if err := q.QueryRow(ctx, `SELECT id FROM zones WHERE city_id = $1 AND is_active AND ST_Covers(area, ST_SetSRID(ST_MakePoint($3, $2), 4326)::geography)
		ORDER BY ST_Area(area) LIMIT 1`, place.CityID, addr.Lat, addr.Lng).Scan(&zone); err == nil {
		b.zoneID = &zone
	}

	st, err := partners.LoadStore(ctx, q, req.StoreID)
	if err != nil || !st.CanSell {
		return nil, errStoreClosed
	}
	b.store = st
	var distance float64
	var seller string
	if err := q.QueryRow(ctx, `SELECT ST_Distance(s.location, ST_SetSRID(ST_MakePoint($3, $2), 4326)::geography),
		CASE WHEN p.legal_name <> '' THEN p.legal_name ELSE p.display_name END
		FROM stores s JOIN partners p ON p.id = s.partner_id WHERE s.id::text = $1`, st.ID, addr.Lat, addr.Lng).Scan(&distance, &seller); err != nil {
		return nil, err
	}
	if int(distance) > st.DeliveryRadiusM {
		return nil, errStoreFar
	}
	b.distanceM, b.StoreName, b.SellerName = int(distance*13/10), st.Name, seller // a road is about 1.3 × the straight line

	// Lines: each offer must belong to the store, be on sale, and have the stock asked for.
	seen := map[string]bool{}
	codOK := true
	cardOK := false
	for _, in := range req.Items {
		if in.Qty < 1 || seen[in.OfferID] {
			return nil, httpx.Unprocessable("bad_line", "Each item appears once, with a quantity.")
		}
		seen[in.OfferID] = true
		if in.SubstitutionPref == "" {
			in.SubstitutionPref = "similar"
		}
		if !slices.Contains([]string{"none", "similar", "call"}, in.SubstitutionPref) {
			return nil, httpx.Unprocessable("bad_line", "Substitution choice must be none, similar or call.")
		}
		l := line{LineIn: in}
		var free, maxPer int
		var productGST *int
		var status string
		var active, cod, card bool
		err := q.QueryRow(ctx, `SELECT o.product_id::text, p.name, p.unit_label, p.hsn_sac, p.gst_rate_bp, c.id, c.service_key, o.price_paise, o.mrp_paise,
			coalesce(sk.on_hand - sk.held, 0), o.max_per_order, o.max_coin_bp, p.is_high_value, o.condition = 'open_box', p.status, o.is_active,
			g.commission_bp, g.return_window_hours, g.return_condition, g.cod_enabled, g.razorpay_enabled
			FROM offers o JOIN products p ON p.id = o.product_id JOIN categories c ON c.id = p.category_id JOIN category_config g ON g.category_id = c.id
			LEFT JOIN stock sk ON sk.offer_id = o.id WHERE o.id::text = $1 AND o.store_id::text = $2`, in.OfferID, st.ID).
			Scan(&l.productID, &l.name, &l.unit, &l.hsn, &productGST, &l.categoryID, &l.serviceKey, &l.unitPaise, &l.mrp, &free, &maxPer, &l.coinBP,
				&l.highValue, &l.openBox, &status, &active, &l.commissionBP, &l.returnHours, &l.returnCondition, &cod, &card)
		if db.IsNoRows(err) {
			return nil, httpx.NotFound("An item in the basket is not sold by this store.")
		}
		if err != nil {
			return nil, err
		}
		if status != "approved" || !active {
			return nil, httpx.Unprocessable("item_unavailable", l.name+" is not on sale right now.")
		}
		if in.Qty > maxPer {
			return nil, &httpx.Error{Status: 422, Code: "over_limit", Message: fmt.Sprintf("You can buy up to %d of %s in one order.", maxPer, l.name),
				Details: map[string]any{"offer_id": in.OfferID, "max_per_order": maxPer}}
		}
		if in.Qty > free {
			return nil, &httpx.Error{Status: 409, Code: "not_enough_stock", Message: fmt.Sprintf("Only %d of %s left.", max(free, 0), l.name),
				Details: map[string]any{"offer_id": in.OfferID, "available": max(free, 0)}}
		}
		if err := s.Catalog.RequireOrderable(ctx, l.serviceKey, place.CityID, phone); err != nil {
			return nil, err
		}
		price, title, err := promo.OfferPrice(ctx, q, st.ID, l.productID, l.unitPaise, now)
		if err != nil {
			return nil, err
		}
		l.unitPaise, l.offerTitle = price, title
		if productGST != nil {
			l.gstBP = *productGST
		} else if rate, err := tax.RateFor(ctx, q, l.hsn, price); err != nil {
			return nil, err
		} else if rate != nil {
			l.gstBP = *rate
		} else {
			l.gstBP = -1 // the configuration's default goods rate
		}
		if l.highValue {
			b.HasHighValue = true
		}
		if l.highValue || l.openBox {
			b.ProOnly = true // open-box items are always pro-only (5.17)
		}
		codOK = codOK && cod
		cardOK = cardOK || card
		if b.serviceKey == "" {
			b.serviceKey = l.serviceKey
		}
		b.lines = append(b.lines, l)
	}

	cfg, version, err := s.Pricing.Current(ctx)
	if err != nil {
		return nil, err
	}
	b.configVersion, b.tierConfig = version, cfg

	// Tiers that can be met right now (a tier that cannot is hidden, never greyed out).
	openNow := partners.OpenNow(st, now)
	busy := st.BusyUntil != nil && st.BusyUntil.After(now)
	speed := 25
	if vp, ok := cfg.PilotPay.Vehicles["bike"]; ok && vp.SpeedKmh > 0 {
		speed = vp.SpeedKmh
	}
	travelMin := b.distanceM * 60 / (speed * 1000)
	for _, tier := range pricing.AllTiers {
		tc, ok := cfg.Tiers[tier]
		if !ok || !tc.Enabled {
			continue
		}
		switch tier {
		case pricing.TierInstant, pricing.TierH1:
			if !openNow || (busy && tier == pricing.TierInstant) {
				continue
			}
		case pricing.TierH4, pricing.TierSameDay:
			if !openNow && !st.TakesScheduled {
				continue
			}
		case pricing.TierScheduled:
			if !st.TakesScheduled {
				continue
			}
		}
		opt := TierOption{Tier: tier, Label: tc.Label, Subtitle: tc.Subtitle}
		if tier == pricing.TierScheduled {
			if req.Tier == tier && req.ScheduledStart != nil && req.ScheduledEnd != nil {
				if pricing.ScheduledWindow(cfg, now, *req.ScheduledStart, *req.ScheduledEnd) != nil {
					return nil, httpx.Unprocessable("bad_slot", "Choose a slot from an hour to 7 days ahead, 30 minutes to 4 hours long.")
				}
				opt.WindowStart, opt.WindowEnd = *req.ScheduledStart, *req.ScheduledEnd
			}
		} else {
			start, end, err := pricing.Window(cfg, tier, now, st.PrepMinutes, travelMin)
			if err != nil {
				continue
			}
			opt.WindowStart, opt.WindowEnd = start, end
			if tier == pricing.TierInstant {
				opt.ETAMinutes = st.PrepMinutes + travelMin + 5
			}
		}
		b.Tiers = append(b.Tiers, opt)
	}
	if req.Tier == "" {
		if len(b.Tiers) == 0 {
			return nil, errStoreClosed
		}
		req.Tier = b.Tiers[0].Tier
	}
	for _, t := range b.Tiers {
		if t.Tier == req.Tier {
			b.window = t
		}
	}
	if b.window.Tier == "" {
		return nil, httpx.Unprocessable("tier_unavailable", "This delivery option cannot be met right now. Choose another.")
	}
	if b.window.Tier == pricing.TierScheduled && b.window.WindowStart.IsZero() {
		return nil, httpx.Unprocessable("slot_required", "Choose a delivery slot.")
	}

	// Payment methods for this basket.
	itemValue := int64(0)
	for _, l := range b.lines {
		itemValue += l.unitPaise * int64(l.Qty)
	}
	b.PaymentMethods = []string{pricing.PayUPIStore}
	if st.AcceptsCash && codOK {
		allowed, err := s.payAtDoorAllowed(ctx, q, userID)
		if err != nil {
			return nil, err
		}
		if allowed && !(b.HasHighValue && itemValue > s.Settings.Int("orders.high_value_cod_max_paise")) {
			b.PaymentMethods = append(b.PaymentMethods, pricing.PayUPIAtDoor, pricing.PayCash)
		}
	}
	if cardOK {
		b.PaymentMethods = append(b.PaymentMethods, pricing.PayRazorpay)
	}
	if req.PaymentMethod != "" && !slices.Contains(b.PaymentMethods, req.PaymentMethod) {
		return nil, httpx.Unprocessable("payment_method_unavailable", "This way of paying is not available for this order.")
	}

	// Coupon, earlier unpaid charges and coins.
	if req.CouponCode != "" {
		c, err := promo.Check(ctx, q, s.Settings, promo.Use{Code: req.CouponCode, UserID: userID, ServiceKey: b.serviceKey, CityID: place.CityID,
			DeviceHash: req.DeviceHash, Now: now})
		if err != nil {
			return nil, err
		}
		b.coupon = c
	}
	var dues int64
	rows, err := q.Query(ctx, `SELECT id, amount_paise FROM customer_dues WHERE user_id::text = $1 AND status = 'open'`, userID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id, amount int64
		if err := rows.Scan(&id, &amount); err != nil {
			rows.Close()
			return nil, err
		}
		b.previousDues, dues = append(b.previousDues, id), dues+amount
	}
	rows.Close()

	in := s.engineInput(b, req, cfg, version, dues, 0, now)
	quote, err := pricing.Calculate(in)
	if err != nil {
		return nil, httpx.Unprocessable("cannot_price", err.Error())
	}
	balance, err := coins.Balance(ctx, q, userID)
	if err != nil {
		return nil, err
	}
	b.CoinsAvailable = balance
	if req.UseCoins && balance > 0 {
		caps := make([]coins.LineCap, 0, len(b.lines))
		for _, l := range b.lines {
			caps = append(caps, coins.LineCap{LinePaise: l.unitPaise * int64(l.Qty), StoreMaxBP: l.coinBP})
		}
		use := min(balance, coins.MaxSpend(s.Settings, caps))
		if !s.Settings.Bool("coins.store_reimbursement") {
			use = min(use, max(quote.Settlement.VendorDuesPaise, 0)) // never below the store's dues
		}
		if use > 0 {
			in.CoinsPaise = use
			if quote, err = pricing.Calculate(in); err != nil {
				return nil, httpx.Unprocessable("cannot_price", err.Error())
			}
		}
	}
	b.Quote = quote
	// Each tier's delivery charge, so the customer sees it before paying.
	for i := range b.Tiers {
		alt := in
		alt.Tier = b.Tiers[i].Tier
		if q2, err := pricing.Calculate(alt); err == nil {
			for _, f := range q2.Fees {
				if f.Type == pricing.FeeDelivery {
					b.Tiers[i].FeePaise = f.AmountPaise
				}
			}
		}
	}
	b.Policy = s.policyLines(b)
	return b, nil
}

// engineInput turns a built basket into the pricing engine's input.
func (s *Service) engineInput(b *Built, req QuoteRequest, cfg *pricing.Config, version, dues, coinsPaise int64, now time.Time) pricing.Input {
	items := make([]pricing.Item, 0, len(b.lines))
	for _, l := range b.lines {
		it := pricing.Item{ItemID: l.OfferID, Name: l.name, UnitPricePaise: l.unitPaise, MRPPaise: l.mrp, Qty: l.Qty, HSN: l.hsn, CommissionBP: l.commissionBP}
		if l.gstBP >= 0 {
			gst := l.gstBP
			it.GSTRateBP = &gst
		}
		items = append(items, it)
	}
	zone := ""
	if b.zoneID != nil {
		zone = fmt.Sprint(*b.zoneID)
	}
	return pricing.Input{Config: cfg, ConfigVersion: version, Store: pricing.StoreInfo{ID: b.store.ID, CityID: fmt.Sprint(b.cityID), ZoneID: zone,
		StateCode: b.store.StateCode, TaxInclusive: true}, CustomerStateCode: b.address.StateCode, Items: items, Tier: b.window.Tier,
		PaymentMethod: req.PaymentMethod, DistanceM: b.distanceM, Now: now, TipPaise: req.TipPaise, Coupon: b.coupon,
		CoinsPaise: coinsPaise, PreviousDuesPaise: dues}
}

// payAtDoorAllowed reports whether a customer may pay at the door: not after refusing at the door,
// not above the unpaid-charges limit, and not with too many cash orders open.
func (s *Service) payAtDoorAllowed(ctx context.Context, q db.Querier, userID string) (bool, error) {
	var blocked bool
	var dues int64
	var open int
	err := q.QueryRow(ctx, `SELECT coalesce((SELECT pay_at_door_blocked FROM customer_flags WHERE user_id::text = $1), FALSE),
		coalesce((SELECT sum(amount_paise) FROM customer_dues WHERE user_id::text = $1 AND status = 'open'), 0),
		(SELECT count(*) FROM orders WHERE user_id::text = $1 AND payment_method IN ('cash','upi_at_door') AND status IN ('placed','accepted','packing','ready','picked_up','arriving'))`,
		userID).Scan(&blocked, &dues, &open)
	if err != nil {
		return false, err
	}
	return !blocked && dues <= s.Settings.Int("cancel.dues_limit_paise") && int64(open) < s.Settings.Int("cod.max_open_orders"), nil
}

// policyLines is the cancellation and return policy shown before paying (no hidden charges).
func (s *Service) policyLines(b *Built) []string {
	out := []string{"Cancel free until the store accepts your order."}
	if s.Settings.Bool("cancel.packing_charge_on") && s.Settings.Int("cancel.packing_charge_paise") > 0 {
		out = append(out, fmt.Sprintf("After the store accepts: a packing charge of ₹%d.", s.Settings.Int("cancel.packing_charge_paise")/100))
	}
	if s.Settings.Bool("cancel.first_leg_charge_on") && s.Settings.Int("cancel.first_leg_charge_paise") > 0 {
		out = append(out, fmt.Sprintf("Once a pilot is on the way to the store: ₹%d for the pilot's ride.", s.Settings.Int("cancel.first_leg_charge_paise")/100))
	}
	out = append(out, "After pickup the order cannot be cancelled; you can return eligible items.")
	for _, l := range b.lines {
		switch l.returnCondition {
		case "none":
			out = append(out, l.name+": not returnable.")
		case "reported_at_delivery":
			out = append(out, l.name+": report a wrong or damaged item at delivery.")
		default:
			out = append(out, fmt.Sprintf("%s: return within %d days (%s).", l.name, l.returnHours/24, conditionWords[l.returnCondition]))
		}
	}
	return out
}

// conditionWords says each return condition in plain words.
var conditionWords = map[string]string{"size_or_defect": "size or defect", "defects_only": "defects only", "unopened": "unopened"}
