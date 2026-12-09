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
	"hyperlocall/internal/notify"
	"hyperlocall/internal/partners"
	"hyperlocall/internal/pilotdues"
	"hyperlocall/internal/pricecfg"
	"hyperlocall/internal/pricing"
	"hyperlocall/internal/printing"
	"hyperlocall/internal/promo"
	"hyperlocall/internal/secretbox"
	"hyperlocall/internal/services"
	"hyperlocall/internal/settings"
	"hyperlocall/internal/storerefunds"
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
	// CreditNote issues a credit note against an order's invoice (package settle). It is used when a
	// returned item pays for a new size instead of being refunded.
	CreditNote func(ctx context.Context, tx pgx.Tx, orderID string, amountPaise int64, reason, reference string) error
	// Notify tells people about changes that need their answer (package notify; nil = no notes).
	Notify *notify.Engine
	// Refunds records refunds the store owes the customer directly (direct pay; nil in old tests).
	Refunds *storerefunds.Service
	// ReturnReversal gives the store back HyperLocall's share of returned items (package settle).
	ReturnReversal func(ctx context.Context, tx pgx.Tx, orderID, returnID string, valuePaise int64) error
	// RestoreCommission gives the store back HyperLocall's share of a direct-pay return once it is
	// refunded (package settle). Used here when the return is accepted with nothing left to refund.
	RestoreCommission func(ctx context.Context, tx pgx.Tx, returnID string) error
	// ReadPhoto reads a private photo (package media) for the store's returns list; nil = no photos.
	ReadPhoto func(ctx context.Context, id string) ([]byte, string, error)
}

// storeRefund turns a direct order's refund due into a refund the store owes (no-op otherwise).
func (s *Service) storeRefund(ctx context.Context, q db.Querier, orderID, returnID, reason string) error {
	if s.Refunds == nil {
		return nil
	}
	return s.Refunds.FromDue(ctx, q, orderID, returnID, reason)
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
	// PrintJobID makes this a print line: the server sets Qty to the job's pages × copies (the
	// app's Qty is ignored), and the offer must be a printing offer.
	PrintJobID string `json:"print_job_id,omitempty"`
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
	// VoucherID spends a voucher for this store (one the customer chose instead of a refund). A
	// voucher and a coupon cannot be used together.
	VoucherID  string `json:"voucher_id,omitempty"`
	TipPaise   int64  `json:"tip_paise"`
	UseCoins   bool   `json:"use_coins"`
	DeviceHash string `json:"device_hash"`
	// PrescriptionID is an uploaded prescription (POST /v1/me/prescriptions), needed to place an order
	// with medicines whose category requires one. The store's pharmacist checks it before packing.
	PrescriptionID string `json:"prescription_id,omitempty"`
	// deliveryCap is the most the delivery fee may be (size exchanges; never sent by the app).
	deliveryCap *int64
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
	// PrescriptionNeeded says the basket has medicines that need a prescription to be placed.
	PrescriptionNeeded bool `json:"prescription_needed"`

	lines       []line
	store       partners.Store
	address     users.Address
	addressJSON []byte
	cityID      int64
	zoneID      *int64
	distanceM   int
	serviceKey  string
	window      TierOption
	coupon      *pricing.Coupon
	voucherID   string // the store voucher used as the discount ("" = none)
	// vehicles, goodsClasses and perishableMin are what the goods need on the road (dispatch).
	vehicles, goodsClasses []string
	perishableMin          int
	previousDues           []int64 // ids of open dues settled by this order
	configVersion          int64
	tierConfig             *pricing.Config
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
	seenJobs := map[string]bool{}
	for _, in := range req.Items {
		if in.PrintJobID != "" {
			if seenJobs[in.PrintJobID] {
				return nil, httpx.Unprocessable("bad_line", "A print job appears once in the basket.")
			}
			seenJobs[in.PrintJobID] = true
			pages, err := printing.JobPages(ctx, q, in.PrintJobID, userID)
			if err != nil {
				return nil, err
			}
			in.Qty = pages // the server counts the pages, never the app
		}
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
		if in.PrintJobID != "" && l.serviceKey != "printing" {
			return nil, httpx.Unprocessable("bad_line", "A print job goes with the shop's printing offer.")
		}
		if in.Qty > maxPer {
			return nil, &httpx.Error{Status: 422, Code: "over_limit", Message: fmt.Sprintf("You can buy up to %d of %s in one order.", maxPer, l.name),
				Details: map[string]any{"offer_id": in.OfferID, "max_per_order": maxPer}}
		}
		if in.Qty > free {
			return nil, &httpx.Error{Status: 409, Code: "not_enough_stock", Message: fmt.Sprintf("Only %d of %s left.", max(free, 0), l.name),
				Details: map[string]any{"offer_id": in.OfferID, "available": max(free, 0)}}
		}
		if err := s.Catalog.RequireOrderableIn(ctx, l.serviceKey, place.CityID, place.ZoneID, phone); err != nil {
			return nil, err
		}
		if err := s.Catalog.RequireStore(ctx, l.serviceKey, st.ID); err != nil {
			return nil, err
		}
		if err := s.requireSec95(ctx, q, l.serviceKey, st.ID); err != nil {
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
	if err := b.roadNeeds(ctx, q); err != nil {
		return nil, err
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
	// Card payments go to HyperLocall first (section 52 TCS and refund duties follow), so they are
	// offered only when the owner switches platform collection on. (CA)
	if cardOK && s.Settings.Bool("payments.allow_platform_collection_for_retail") {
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
	if req.VoucherID != "" {
		if req.CouponCode != "" {
			return nil, httpx.Unprocessable("one_discount", "Use either a coupon or a voucher on one order.")
		}
		balance, err := storerefunds.Voucher(ctx, q, req.VoucherID, userID, b.store.ID)
		if err != nil {
			return nil, err
		}
		// A voucher is the store's own money: a flat discount the store funds in full.
		b.coupon = &pricing.Coupon{Code: "VOUCHER", Kind: "flat", ValuePaise: balance, PlatformShareBP: 0}
		b.voucherID = req.VoucherID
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
	for _, l := range b.lines {
		if cat, ok, err := s.Catalog.CategoryByID(ctx, l.categoryID); err != nil {
			return nil, err
		} else if ok && cat.Config.PrescriptionRequired {
			b.PrescriptionNeeded = true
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
		CoinsPaise: coinsPaise, PreviousDuesPaise: dues, DeliveryCapPaise: req.deliveryCap,
		// GST on HyperLocall's fees follows its own GSTIN's state (step 3, CA).
		PlatformStateCode: platformState(s.Settings.Text("platform.gstin")),
		// Pilots are paid directly unless HyperLocall collects order money itself (DECISIONS T42, T46).
		DirectPilotPay: !s.Settings.Bool("payments.allow_platform_collection_for_retail")}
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
	// A customer who still owes a pilot (a cancelled ride) pays in advance until they have paid.
	owesPilot, err := pilotdues.CustomerOwes(ctx, q, userID)
	if err != nil {
		return false, err
	}
	return !blocked && owesPilot == 0 && dues <= s.Settings.Int("cancel.dues_limit_paise") && int64(open) < s.Settings.Int("cod.max_open_orders"), nil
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

// platformState returns the GST state code of a GSTIN (its first two digits), or "" when unset.
func platformState(gstin string) string {
	if len(gstin) < 2 {
		return ""
	}
	return gstin[:2]
}

// requireSec95 refuses a section 9(5) service sold by a store whose business has no GSTIN, unless
// the owner allowed it (package services; CA).
func (s *Service) requireSec95(ctx context.Context, q db.Querier, serviceKey, storeID string) error {
	gstin, err := partners.StoreGSTIN(ctx, q, storeID)
	if err != nil {
		return err
	}
	return s.Catalog.RequireSec95Seller(ctx, serviceKey, gstin, s.Settings.Bool("tax.sec95_allow_unregistered"))
}

// roadNeeds works out what the basket needs on the road from its categories (MASTER_PROMPT 5.20
// step 5): the vehicles every item allows (a basket with no vehicle in common is refused: order the
// items separately), the goods classes (chemicals never ride with food or medicine) and the
// shortest perishable time.
func (b *Built) roadNeeds(ctx context.Context, q db.Querier) error {
	ids := make([]int64, 0, len(b.lines))
	for _, l := range b.lines {
		ids = append(ids, l.categoryID)
	}
	rows, err := q.Query(ctx, `SELECT who_can_fulfil, goods_class, perishable_minutes FROM category_config WHERE category_id = ANY($1)`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	var allowed map[string]bool // nil until the first category is read
	classes := map[string]bool{}
	for rows.Next() {
		var who []string
		var class string
		var perishable int
		if err := rows.Scan(&who, &class, &perishable); err != nil {
			return err
		}
		mine := map[string]bool{}
		for _, v := range who {
			if v != "professional" {
				mine[v] = true
			}
		}
		if allowed == nil {
			allowed = mine
		} else {
			for v := range allowed {
				if !mine[v] {
					delete(allowed, v)
				}
			}
		}
		classes[class] = true
		if perishable > 0 && (b.perishableMin == 0 || perishable < b.perishableMin) {
			b.perishableMin = perishable
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if allowed != nil && len(allowed) == 0 {
		return httpx.Unprocessable("vehicles_conflict", "These items travel on different vehicles. Please order them separately.")
	}
	for _, v := range []string{"bicycle", "bike", "three_wheeler", "mini_truck"} {
		if allowed[v] {
			b.vehicles = append(b.vehicles, v)
		}
	}
	for _, c := range []string{"general", "food", "chemical", "medicine"} {
		if classes[c] {
			b.goodsClasses = append(b.goodsClasses, c)
		}
	}
	return nil
}
