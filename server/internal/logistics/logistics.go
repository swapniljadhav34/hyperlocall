// Package logistics is the "pickup and drop" engine of MASTER_PROMPT 4.3 and 5.3:
//
//   - parcels and transport: the customer books a pilot to carry their own goods from a pickup to a
//     drop, with up to 3 stops on the way, on the vehicle class they choose (bicycle, bike,
//     three-wheeler, mini truck) and with helpers for heavy goods. The platform sells this delivery
//     itself, so the customer pays the platform (in advance, or the receiver pays at the drop). The
//     sender confirms there is no cash, gold or banned goods inside; the pilot takes photos at
//     pickup; the sender hands over with a pickup code and the receiver takes delivery with a code;
//   - scrap pickups (scrap.go): a scrap dealer collects by weight, with a photo of the scale for every
//     weighing, at the rates the customer saw when booking, and pays the customer.
//
// Parcels and scrap pickups are orders (package orders), so they share dispatch, tracking, payments,
// the ledger, invoices, cancellations, reviews and support.
package logistics

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/geo"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/idem"
	"hyperlocall/internal/ledger"
	"hyperlocall/internal/media"
	"hyperlocall/internal/orders"
	"hyperlocall/internal/partners"
	"hyperlocall/internal/places"
	"hyperlocall/internal/pricecfg"
	"hyperlocall/internal/pricing"
	"hyperlocall/internal/realtime"
	"hyperlocall/internal/secretbox"
	"hyperlocall/internal/services"
	"hyperlocall/internal/settings"
	"hyperlocall/internal/settle"
	"hyperlocall/internal/upi"
	"hyperlocall/internal/users"
)

// init registers the scrap pickup settings (parcel prices live in the versioned pricing config).
func init() {
	g := "Scrap pickups"
	settings.Register(
		settings.Def{Key: "scrap.slot_minutes", Group: g, Kind: settings.KindNumber, Unit: "minutes", Default: "60", Min: 30, Max: 240,
			Label: "Length of a scrap pickup slot", Help: ""},
		settings.Def{Key: "scrap.accept_minutes", Group: g, Kind: settings.KindNumber, Unit: "minutes", Default: "60", Min: 5, Max: 720,
			Label: "Dealer must confirm a pickup within", Help: "Pickups not confirmed in time are cancelled (never later than the slot itself)."},
	)
	services.RegisterSupplySource(supply)
}

// vehiclesFor lists the vehicle classes that serve a logistics service.
var vehiclesFor = map[string][]string{"parcel": {"bicycle", "bike"}, "transport": {"three_wheeler", "mini_truck"}}

// VehiclesFor returns the vehicle classes that may carry a logistics service's jobs (nil for others).
func VehiclesFor(serviceKey string) []string { return vehiclesFor[serviceKey] }

// supply answers the visibility rule (4.2, rule 3) for the logistics services: parcels and transport
// need an approved pilot with a fitting vehicle in the city of the point; scrap pickups need a
// selling dealer with a rate card that collects at the point and works now or takes bookings.
func supply(ctx context.Context, q db.Querier, lat, lng float64, keys []string, at time.Time) (map[string]bool, error) {
	out := map[string]bool{}
	_, city, ok, err := places.ZoneAt(ctx, q, lat, lng)
	if err != nil || !ok {
		return out, err
	}
	for _, key := range keys {
		vehicles, isPilotService := vehiclesFor[key]
		if !isPilotService {
			continue
		}
		var found bool
		if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pilots p JOIN services sv ON sv.key = $3 WHERE p.onboarding = 'approved' AND p.city_id = $1
			AND p.vehicle_class = ANY($2) AND (sv.status <> 'testing' OR cardinality(sv.test_pilot_ids) = 0 OR p.user_id = ANY(sv.test_pilot_ids)))`,
			city, vehicles, key).Scan(&found); err != nil {
			return nil, err
		}
		out[key] = found
	}
	if slices.Contains(keys, scrapService) {
		rows, err := q.Query(ctx, `SELECT s.is_open, s.takes_scheduled, s.hours,
			ARRAY(SELECT to_char(h.day, 'YYYY-MM-DD') FROM store_holidays h WHERE h.store_id = s.id AND h.day BETWEEN current_date - 1 AND current_date + 1)
			FROM stores s JOIN store_services ss ON ss.store_id = s.id AND ss.service_key = $3
			WHERE s.can_sell AND ST_DWithin(s.location, ST_SetSRID(ST_MakePoint($2, $1), 4326)::geography, s.delivery_radius_m)
			  AND EXISTS (SELECT 1 FROM scrap_rates r WHERE r.store_id = s.id AND r.is_active) AND `+services.StoreAllowedSQL("s", "$3")+` LIMIT 100`, lat, lng, scrapService)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var st partners.Store
			if err := rows.Scan(&st.IsOpen, &st.TakesScheduled, &st.Hours, &st.Holidays); err != nil {
				return nil, err
			}
			if st.TakesScheduled || partners.OpenNow(st, at) {
				out[scrapService] = true
			}
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Service holds what logistics needs.
type Service struct {
	// Pool is the database.
	Pool *pgxpool.Pool
	// Settings holds the scrap settings and the platform's UPI ID.
	Settings *settings.Store
	// Orders creates and moves the orders behind parcels and scrap pickups.
	Orders *orders.Service
	// Pricing is the published pricing configuration.
	Pricing *pricecfg.Store
	// Catalog is the services switchboard.
	Catalog *services.Catalog
	// Tokens checks sign-in.
	Tokens *auth.Tokens
	// Box seals customers' payout UPI IDs (the sensitive-data box).
	Box *secretbox.Box
	// RT sends live updates.
	RT realtime.Publisher
	// Media reads the private photos on a scrap pickup (scale photos, the customer's photos).
	Media *media.Service
	// TrustProxy makes ClientIP read X-Forwarded-For (behind Caddy only).
	TrustProxy bool
}

// Routes registers the parcel and scrap endpoints.
func (s *Service) Routes(mux *http.ServeMux) {
	c := s.Tokens.Require([]string{auth.KindCustomer})
	mux.Handle("POST /v1/parcels/quote", c(http.HandlerFunc(s.quote)))
	mux.Handle("POST /v1/parcels", c(http.HandlerFunc(s.book)))
	mux.Handle("GET /v1/parcels/options", c(http.HandlerFunc(s.options)))
	mux.Handle("GET /v1/parcels/{id}", c(http.HandlerFunc(s.parcelDetail)))
	s.scrapRoutes(mux)
}

// photoPattern is an uploaded photo's id (the media pipeline of step 11 checks ownership).
var photoPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{8,100}$`)

// checkPhotos checks a list of photo ids (between min and 6).
func checkPhotos(ids []string, min int, what string) error {
	if len(ids) < min || len(ids) > 6 {
		return httpx.Unprocessable("photos_needed", fmt.Sprintf("Take %s (1 to 6 photos).", what))
	}
	for _, id := range ids {
		if !photoPattern.MatchString(id) {
			return httpx.Unprocessable("bad_photo", "Take the photo again.")
		}
	}
	return nil
}

// ---------------------------------------------------------------- parcels: quote and booking

// StopIn is one stop between the pickup and the final drop.
type StopIn struct {
	// AddressID is one of the customer's saved addresses.
	AddressID string `json:"address_id"`
	// Kind is pickup (collect more) or drop (hand over part).
	Kind string `json:"kind"`
}

// ParcelRequest is a parcel or transport job the customer is pricing or booking. Prices come only
// from the server: the app sends places, the vehicle, weight and choices.
type ParcelRequest struct {
	PickupAddressID      string   `json:"pickup_address_id"`
	DropAddressID        string   `json:"drop_address_id"`
	Stops                []StopIn `json:"stops"`
	Vehicle              string   `json:"vehicle"`
	WeightG              int      `json:"weight_g"`
	Helpers              int      `json:"helpers"`
	Contents             string   `json:"contents"`
	DeclaredValuePaise   int64    `json:"declared_value_paise"`
	Payer                string   `json:"payer"` // sender or receiver
	Tier                 string   `json:"tier"`
	PaymentMethod        string   `json:"payment_method"` // upi_platform or cash
	TipPaise             int64    `json:"tip_paise"`
	BannedGoodsConfirmed bool     `json:"banned_goods_confirmed"`
	ReceiverName         string   `json:"receiver_name"`
	Instructions         string   `json:"instructions"`
	// ClientOrderID is the app's own id: sending it twice never books twice.
	ClientOrderID string `json:"client_order_id"`
	// ExpectedTotalPaise is the total the app showed; a different price is refused with the new bill.
	ExpectedTotalPaise int64 `json:"expected_total_paise"`
}

// TierOption is one delivery tier that can be met now, with its window and price.
type TierOption struct {
	Tier        string    `json:"tier"`
	Label       string    `json:"label"`
	WindowStart time.Time `json:"window_start"`
	WindowEnd   time.Time `json:"window_end"`
	TotalPaise  int64     `json:"total_paise"`
}

// ParcelQuote is a priced parcel as the app shows it before booking.
type ParcelQuote struct {
	Bill           *pricing.ParcelQuote `json:"bill"`
	Tiers          []TierOption         `json:"tiers"`
	PaymentMethods []string             `json:"payment_methods"`
	Seller         string               `json:"seller_name"` // the platform sells this service
	Policy         []string             `json:"policy"`

	serviceKey    string
	cityID        int64
	zoneID        int64
	window        TierOption
	pickup, drop  users.Address
	stops         []users.Address
	stopKinds     []string
	configVersion int64
}

// serviceFor names the switchboard service of a vehicle: small parcels, or transport and shifting.
func serviceFor(vehicle string) string {
	if vehicle == "three_wheeler" || vehicle == "mini_truck" {
		return "transport"
	}
	return "parcel"
}

// build checks and prices a parcel request. Nothing is saved.
func (s *Service) build(ctx context.Context, q db.Querier, userID, phone string, req ParcelRequest) (*ParcelQuote, error) {
	cfg, version, err := s.Pricing.Current(ctx)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(pricing.VehicleClasses, req.Vehicle) {
		return nil, httpx.Unprocessable("bad_vehicle", "Choose a bicycle, bike, three-wheeler or mini truck.")
	}
	if req.Payer == "" {
		req.Payer = "sender"
	}
	if req.Payer != "sender" && req.Payer != "receiver" {
		return nil, httpx.Unprocessable("bad_payer", "Choose who pays: the sender or the receiver.")
	}
	if len(req.Stops) > cfg.Parcel.MaxStops {
		return nil, httpx.Unprocessable("too_many_stops", fmt.Sprintf("Up to %d stops on the way.", cfg.Parcel.MaxStops))
	}
	b := &ParcelQuote{serviceKey: serviceFor(req.Vehicle), configVersion: version, Seller: s.Settings.Text("platform.legal_name")}
	if b.pickup, err = users.LoadAddress(ctx, q, userID, req.PickupAddressID); err != nil {
		return nil, err
	}
	if b.drop, err = users.LoadAddress(ctx, q, userID, req.DropAddressID); err != nil {
		return nil, err
	}
	path := []geo.LatLng{{Lat: b.pickup.Lat, Lng: b.pickup.Lng}}
	for _, st := range req.Stops {
		if st.Kind != "pickup" && st.Kind != "drop" {
			return nil, httpx.Unprocessable("bad_stop", "Each stop is a pickup or a drop.")
		}
		a, err := users.LoadAddress(ctx, q, userID, st.AddressID)
		if err != nil {
			return nil, err
		}
		b.stops, b.stopKinds = append(b.stops, a), append(b.stopKinds, st.Kind)
		path = append(path, geo.LatLng{Lat: a.Lat, Lng: a.Lng})
	}
	path = append(path, geo.LatLng{Lat: b.drop.Lat, Lng: b.drop.Lng})
	// Every point must be in a served area of one city.
	for i, p := range path {
		zone, city, ok, err := places.ZoneAt(ctx, q, p.Lat, p.Lng)
		if err != nil {
			return nil, err
		}
		if !ok || (i > 0 && city != b.cityID) {
			return nil, httpx.Unprocessable("area_not_served", "Sorry, we do not pick up or deliver at one of these places yet.")
		}
		if i == 0 {
			b.cityID, b.zoneID = city, zone
		}
	}
	if err := s.Catalog.RequireOrderableIn(ctx, b.serviceKey, b.cityID, b.zoneID, phone); err != nil {
		return nil, err
	}
	distance := 0
	for i := 1; i < len(path); i++ {
		distance += geo.RoadDistanceM(path[i-1], path[i])
	}
	in := pricing.ParcelInput{Config: cfg, ConfigVersion: version, Vehicle: req.Vehicle, DistanceM: distance, WeightG: req.WeightG, Helpers: req.Helpers,
		Stops: len(req.Stops), DeclaredValuePaise: req.DeclaredValuePaise, PaymentMethod: req.PaymentMethod, TipPaise: req.TipPaise,
		SameState: b.pickup.StateCode == "" || b.drop.StateCode == "" || b.pickup.StateCode == b.drop.StateCode,
		// The sender or receiver pays the pilot directly unless HyperLocall collects money itself (T46).
		DirectPilotPay: !s.Settings.Bool("payments.allow_platform_collection_for_retail")}
	// Only tiers that can be met right now are shown, each with its price (4.4).
	now := s.Orders.Clock()
	travel := pricing.TravelMinutes(cfg, req.Vehicle, distance)
	var firstErr error
	for _, tier := range []string{pricing.TierInstant, pricing.TierH1, pricing.TierH4, pricing.TierSameDay} {
		start, end, err := pricing.ParcelWindow(cfg, tier, now, travel)
		if err != nil {
			continue
		}
		in.Tier = tier
		pq, err := pricing.CalculateParcel(in)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		opt := TierOption{Tier: tier, Label: cfg.Tiers[tier].Label, WindowStart: start, WindowEnd: end, TotalPaise: pq.TotalPaise}
		b.Tiers = append(b.Tiers, opt)
		if req.Tier == tier || (req.Tier == "" && b.Bill == nil) {
			b.Bill, b.window = pq, opt
		}
	}
	if len(b.Tiers) == 0 {
		if firstErr != nil {
			return nil, httpx.Unprocessable("cannot_price", firstErr.Error())
		}
		return nil, httpx.Unprocessable("tier_unavailable", "Parcels cannot be booked right now.")
	}
	if b.Bill == nil {
		return nil, httpx.Unprocessable("tier_unavailable", "This delivery option cannot be met right now. Choose another.")
	}
	allowed, err := s.Orders.PayAtDoorAllowed(ctx, q, userID)
	if err != nil {
		return nil, err
	}
	switch {
	case in.DirectPilotPay:
		// Paid straight to the pilot, in cash or to the pilot's own UPI ID: by the sender at pickup
		// (before the goods move), or by the receiver at the drop (only for customers allowed to pay
		// at the door).
		if req.Payer == "sender" || allowed {
			b.PaymentMethods = []string{pricing.PayCash, pricing.PayUPIAtDoor}
		}
	default:
		b.PaymentMethods = []string{pricing.PayUPIPlatform}
		if allowed && (cfg.MaxCashPaise == 0 || b.Bill.TotalPaise <= cfg.MaxCashPaise) {
			b.PaymentMethods = append(b.PaymentMethods, pricing.PayCash)
		}
	}
	if req.PaymentMethod != "" && !slices.Contains(b.PaymentMethods, req.PaymentMethod) {
		return nil, httpx.Unprocessable("payment_method_unavailable", "This way of paying is not available for this parcel.")
	}
	b.Policy = s.policy(cfg)
	return b, nil
}

// policy is what the customer reads before booking (no hidden charges).
func (s *Service) policy(cfg *pricing.Config) []string {
	out := []string{
		"No cash, gold, jewellery, medicines, liquids that can spill, or anything illegal or banned.",
		fmt.Sprintf("The declared value can be up to ₹%d.", cfg.Parcel.MaxDeclaredValuePaise/100),
		"You hand the parcel over with your pickup code; the receiver takes it with the delivery code.",
		"Cancel free until a pilot is on the way.",
	}
	if s.Settings.Bool("cancel.first_leg_charge_on") && s.Settings.Int("cancel.first_leg_charge_paise") > 0 {
		out[3] += fmt.Sprintf(" After that: ₹%d for the pilot's ride.", s.Settings.Int("cancel.first_leg_charge_paise")/100)
	}
	return append(out, "Once picked up, a parcel cannot be cancelled.")
}

// phoneOf returns a customer's phone ("" when not found), for the switchboard's testing phones.
func (s *Service) phoneOf(ctx context.Context, userID string) string {
	var phone *string
	_ = s.Pool.QueryRow(ctx, `SELECT phone FROM users WHERE id::text = $1 AND deleted_at IS NULL`, userID).Scan(&phone)
	if phone == nil {
		return ""
	}
	return *phone
}

// quote prices a parcel without saving anything.
func (s *Service) quote(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var req ParcelRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	b, err := s.build(r.Context(), s.Pool, p.ID, s.phoneOf(r.Context(), p.ID), req)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, b)
}

// Booked is the answer after booking: the codes are shown to the sender once here and in the
// parcel's page; only sealed copies are kept.
type Booked struct {
	orders.Placed
	PickupCode   string            `json:"pickup_code,omitempty"`
	DeliveryCode string            `json:"delivery_code,omitempty"`
	StopCodes    map[string]string `json:"stop_codes,omitempty"`
}

// priceChanged answers a booking whose price moved since the app showed it.
type priceChanged struct{ quote *ParcelQuote }

// Error implements error.
func (priceChanged) Error() string { return "price changed" }

// book books a parcel (Idempotency-Key required).
func (s *Service) book(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	key, err := httpx.RequireIdempotencyKey(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var req ParcelRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	hash, err := idem.HashRequest(req)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	phone := s.phoneOf(r.Context(), p.ID)
	var changed priceChanged
	saved, err := idem.Do(r.Context(), s.Pool, "customer:"+p.ID+":book_parcel", key, hash, func(tx pgx.Tx) (idem.Result, error) {
		out, err := s.place(r.Context(), tx, p.ID, phone, req)
		if err != nil {
			return idem.Result{}, err
		}
		return idem.Result{Status: http.StatusCreated, Body: out}, nil
	})
	if errors.As(err, &changed) {
		httpx.WriteJSON(w, http.StatusConflict, map[string]any{"error": map[string]string{"code": "price_changed",
			"message": "The price changed since you last saw it. Please check the new bill."}, "quote": changed.quote})
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(saved.Status)
	_, _ = w.Write(saved.Body)
}

// place books the parcel inside tx.
func (s *Service) place(ctx context.Context, tx pgx.Tx, userID, phone string, req ParcelRequest) (Booked, error) {
	if req.PaymentMethod == "" {
		return Booked{}, httpx.Unprocessable("payment_method_required", "Choose how to pay.")
	}
	if !req.BannedGoodsConfirmed {
		return Booked{}, httpx.Unprocessable("confirm_contents", "Confirm there is no cash, gold or banned goods in the parcel.")
	}
	var v httpx.Validator
	contents := v.Text("contents", req.Contents, 2, 200)
	instructions := v.Text("instructions", req.Instructions, 0, 300)
	if err := v.Err(); err != nil {
		return Booked{}, err
	}
	if _, err := tx.Exec(ctx, `SELECT 1 FROM users WHERE id::text = $1 FOR UPDATE`, userID); err != nil {
		return Booked{}, err
	}
	b, err := s.build(ctx, tx, userID, phone, req)
	if err != nil {
		return Booked{}, err
	}
	if req.ExpectedTotalPaise != 0 && req.ExpectedTotalPaise != b.Bill.TotalPaise {
		return Booked{}, priceChanged{quote: b}
	}
	receiver := strings.TrimSpace(req.ReceiverName)
	if receiver == "" {
		receiver = b.drop.ReceiverName
	}
	if receiver == "" || len([]rune(receiver)) > 80 {
		return Booked{}, httpx.Unprocessable("receiver_needed", "Write the receiver's name (up to 80 letters).")
	}
	// Prepaid by the sender: wait for the platform to receive it. Otherwise collected by the pilot:
	// cash from the sender at pickup, or from the receiver at the drop (cash or UPI to the platform).
	status, payStatus := "placed", "collect_on_delivery"
	if req.Payer == "sender" && req.PaymentMethod == pricing.PayUPIPlatform {
		status, payStatus = "payment_pending", "pending"
	}
	// Direct pilot pay: nothing is paid to HyperLocall (the order's total is 0); the whole bill is paid
	// to the pilot and shown as the pilot's part.
	platformTotal, atDoor := b.Bill.TotalPaise, int64(0)
	if b.Bill.DirectPilotPay {
		platformTotal, atDoor, payStatus = 0, b.Bill.TotalPaise, "paid"
	}
	zone := b.zoneID
	created, err := s.Orders.Create(ctx, tx, orders.NewOrder{
		Kind: orders.KindParcel, ClientOrderID: req.ClientOrderID, UserID: userID, ServiceKey: b.serviceKey, CityID: b.cityID, ZoneID: &zone,
		Status: status, Tier: b.window.Tier, WindowStart: b.window.WindowStart, WindowEnd: b.window.WindowEnd,
		PaymentMethod: req.PaymentMethod, PaymentStatus: payStatus, PricingVersion: b.configVersion, Quote: b.Bill,
		TipPaise: b.Bill.TipPaise, TotalPaise: platformTotal, DirectPilotPay: b.Bill.DirectPilotPay, PilotAtDoorPaise: atDoor, Address: b.drop, DropLat: b.drop.Lat, DropLng: b.drop.Lng,
		DistanceM: b.Bill.DistanceM, Instructions: instructions, PickupAddress: b.pickup, PickupLat: b.pickup.Lat, PickupLng: b.pickup.Lng,
		VehicleClass: req.Vehicle, WithPickupCode: true, Event: "parcel booked (" + req.Vehicle + ")",
	})
	if err != nil {
		return Booked{}, err
	}
	out := Booked{Placed: created.Placed}
	if created.Existing {
		return out, nil // a retry: the codes are on the parcel's page
	}
	out.PickupCode, out.DeliveryCode = created.PickupCode, created.DeliveryCode
	if _, err := tx.Exec(ctx, `INSERT INTO logistics_jobs (order_id, vehicle_class, helpers, payer, weight_g, declared_value_paise, contents,
		banned_goods_confirmed, receiver_name, pilot_pay_paise) VALUES ($1, $2, $3, $4, $5, $6, $7, TRUE, $8, $9)`,
		created.OrderID, req.Vehicle, req.Helpers, req.Payer, req.WeightG, req.DeclaredValuePaise, contents, receiver, b.Bill.PilotPayoutPaise); err != nil {
		return Booked{}, err
	}
	for i, a := range b.stops {
		code := orders.NewCode()
		sealed, err := s.Orders.SealCode(code)
		if err != nil {
			return Booked{}, err
		}
		contact := a.ReceiverName
		if contact == "" {
			contact = a.Label
		}
		if _, err := tx.Exec(ctx, `INSERT INTO logistics_stops (order_id, seq, kind, location, address, contact_name, code_sealed)
			VALUES ($1, $2, $3, ST_SetSRID(ST_MakePoint($5, $4), 4326)::geography, $6, $7, $8)`,
			created.OrderID, i+1, b.stopKinds[i], a.Lat, a.Lng, a, truncateRunes(contact, 80), sealed); err != nil {
			return Booked{}, err
		}
		if out.StopCodes == nil {
			out.StopCodes = map[string]string{}
		}
		out.StopCodes[fmt.Sprint(i+1)] = code
	}
	return out, nil
}

// truncateRunes shortens text to at most n characters.
func truncateRunes(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > n {
		r = r[:n]
	}
	return string(r)
}

// parcelDetail is the sender's view of one of their parcels, with the codes still needed.
func (s *Service) parcelDetail(w http.ResponseWriter, r *http.Request) {
	userID := auth.MustPrincipal(r).ID
	var status, vehicle, payer, contents, receiver, pickupSealed, deliverySealed string
	var helpers, weight int
	var total int64
	err := s.Pool.QueryRow(r.Context(), `SELECT o.status, l.vehicle_class, l.payer, l.contents, l.receiver_name, l.helpers, l.weight_g, o.total_paise,
		o.pickup_code_sealed, o.delivery_code_sealed
		FROM orders o JOIN logistics_jobs l ON l.order_id = o.id WHERE o.id::text = $1 AND o.user_id::text = $2`, r.PathValue("id"), userID).
		Scan(&status, &vehicle, &payer, &contents, &receiver, &helpers, &weight, &total, &pickupSealed, &deliverySealed)
	if db.IsNoRows(err) {
		httpx.WriteError(w, r, httpx.NotFound("Parcel not found."))
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	finished := slices.Contains([]string{"delivered", "rated", "settled", "cancelled", "returned_to_sender"}, status)
	out := map[string]any{"order_id": r.PathValue("id"), "status": status, "vehicle": vehicle, "payer": payer, "contents": contents,
		"receiver_name": receiver, "helpers": helpers, "weight_g": weight, "total_paise": total}
	if !finished {
		if status == "returning_to_sender" {
			// On its way back: the sender gives the pilot this RTO code when taking the parcel back.
			var rtoSealed string
			if err := s.Pool.QueryRow(r.Context(), `SELECT return_code_sealed FROM orders WHERE id::text = $1`, r.PathValue("id")).Scan(&rtoSealed); err == nil {
				if code, err := s.Orders.OpenCode(rtoSealed); err == nil {
					out["rto_code"] = code
				}
			}
		}
		if !slices.Contains([]string{"picked_up", "arriving"}, status) {
			if code, err := s.Orders.OpenCode(pickupSealed); err == nil {
				out["pickup_code"] = code
			}
		}
		if code, err := s.Orders.OpenCode(deliverySealed); err == nil {
			out["delivery_code"] = code // the sender shares it with the receiver
		}
	}
	rows, err := s.Pool.Query(r.Context(), `SELECT seq, kind, contact_name, address->>'line1', code_sealed, done_at IS NOT NULL FROM logistics_stops
		WHERE order_id::text = $1 ORDER BY seq`, r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	stops, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var seq int
		var kind, contact, line, sealed string
		var done bool
		if err := row.Scan(&seq, &kind, &contact, &line, &sealed, &done); err != nil {
			return nil, err
		}
		st := map[string]any{"seq": seq, "kind": kind, "contact_name": contact, "line1": line, "done": done}
		if !done && !finished {
			if code, err := s.Orders.OpenCode(sealed); err == nil {
				st["code"] = code
			}
		}
		return st, nil
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out["stops"] = stops
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"parcel": out})
}

// ---------------------------------------------------------------- the pilot's side (called by package delivery)

// CheckPickup checks what a pilot must bring to a parcel pickup before the code is tried: photos of
// the goods, and at least the helpers the customer paid for. Nothing is written.
func (s *Service) CheckPickup(ctx context.Context, q db.Querier, pilotID, orderID string, photoIDs []string, helpers int) error {
	var booked int
	err := q.QueryRow(ctx, `SELECT helpers FROM logistics_jobs WHERE order_id::text = $1`, orderID).Scan(&booked)
	if db.IsNoRows(err) {
		return httpx.NotFound("Order not found.")
	}
	if err != nil {
		return err
	}
	if err := checkPhotos(photoIDs, 1, "photos of the goods at pickup"); err != nil {
		return err
	}
	if err := media.Owned(ctx, q, photoIDs, auth.Principal{Kind: auth.KindPilot, ID: pilotID}); err != nil {
		return err
	}
	if helpers < booked {
		return httpx.Unprocessable("helpers_needed", fmt.Sprintf("The customer booked %d helper(s): bring them before loading.", booked))
	}
	return nil
}

// PickedUp records a parcel's pickup after the sender's code was accepted (inside the same
// transaction): the photos and helpers, and the sender's cash when the sender pays in cash.
func (s *Service) PickedUp(ctx context.Context, tx pgx.Tx, pilotID, orderID string, photoIDs []string, helpers int) error {
	var payer, method, payStatus string
	var total int64
	if err := tx.QueryRow(ctx, `UPDATE logistics_jobs l SET pickup_photo_ids = $2, helpers_at_pickup = $3 FROM orders o
		WHERE l.order_id::text = $1 AND o.id = l.order_id RETURNING l.payer, o.payment_method, o.payment_status, o.total_paise`,
		orderID, photoIDs, helpers).Scan(&payer, &method, &payStatus, &total); err != nil {
		return err
	}
	if payer == "sender" && method == pricing.PayCash && payStatus == "collect_on_delivery" {
		if _, err := tx.Exec(ctx, `UPDATE orders SET payment_status = 'paid', paid_paise = total_paise, updated_at = now() WHERE id::text = $1`, orderID); err != nil {
			return err
		}
		return s.CashCollected(ctx, tx, orderID, pilotID, total)
	}
	return nil
}

// CashCollected records cash a pilot took for a platform service: it counts against the pilot's
// cash limit until deposited with the platform, and is held as paid in advance until the delivery.
func (s *Service) CashCollected(ctx context.Context, tx pgx.Tx, orderID, pilotID string, amountPaise int64) error {
	if amountPaise <= 0 {
		return nil
	}
	if _, err := tx.Exec(ctx, `INSERT INTO cash_collections (order_id, pilot_id, store_id, amount_paise) VALUES ($1, $2, NULL, $3)`,
		orderID, pilotID, amountPaise); err != nil {
		return err
	}
	return settle.PlatformMoneyIn(ctx, tx, orderID, ledger.PilotCash(pilotID), amountPaise, "cash collected by the pilot")
}

// Stop is one stop of a parcel as the pilot needs it.
type Stop struct {
	Seq         int        `json:"seq"`
	Kind        string     `json:"kind"`
	ContactName string     `json:"contact_name"`
	At          geo.LatLng `json:"location"`
	Done        bool       `json:"done"`
}

// StopsFor lists a parcel's stops for its pilot (never anyone's phone).
func (s *Service) StopsFor(ctx context.Context, q db.Querier, orderID string) ([]Stop, error) {
	rows, err := q.Query(ctx, `SELECT seq, kind, contact_name, ST_Y(location::geometry), ST_X(location::geometry), done_at IS NOT NULL
		FROM logistics_stops WHERE order_id::text = $1 ORDER BY seq`, orderID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Stop, error) {
		var st Stop
		return st, row.Scan(&st.Seq, &st.Kind, &st.ContactName, &st.At.Lat, &st.At.Lng, &st.Done)
	})
}

// StopDone is the pilot finishing one stop with the code the person there gives. Stops are done in
// order. A wrong code is counted (the caller commits) and refused.
func (s *Service) StopDone(ctx context.Context, tx pgx.Tx, pilotID, orderID string, seq int, code, photoID string) error {
	o, err := s.Orders.Lock(ctx, tx, orderID)
	if err != nil {
		return err
	}
	if o.Kind != orders.KindParcel || o.PilotID == nil || *o.PilotID != pilotID {
		return httpx.NotFound("Order not found.")
	}
	if o.Status != "picked_up" && o.Status != "arriving" {
		return httpx.Conflict("not_picked_up", "Pick the parcel up first.")
	}
	if photoID != "" {
		if err := media.Owned(ctx, tx, []string{photoID}, auth.Principal{Kind: auth.KindPilot, ID: pilotID}); err != nil {
			return err
		}
	}
	var sealed string
	var tries int
	var done bool
	err = tx.QueryRow(ctx, `SELECT code_sealed, code_tries, done_at IS NOT NULL FROM logistics_stops WHERE order_id::text = $1 AND seq = $2 FOR UPDATE`,
		orderID, seq).Scan(&sealed, &tries, &done)
	if db.IsNoRows(err) {
		return httpx.NotFound("No such stop.")
	}
	if err != nil {
		return err
	}
	if done {
		return httpx.Conflict("stop_done", "This stop is already done.")
	}
	var earlier int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM logistics_stops WHERE order_id::text = $1 AND seq < $2 AND done_at IS NULL`, orderID, seq).Scan(&earlier); err != nil {
		return err
	}
	if earlier > 0 {
		return httpx.Conflict("stops_in_order", "Do the stops in order.")
	}
	if int64(tries) >= s.Settings.Int("orders.code_tries") {
		return httpx.TooMany("Too many wrong codes. Please call support.")
	}
	if !s.Orders.CodeMatches(sealed, code) {
		if _, err := tx.Exec(ctx, `UPDATE logistics_stops SET code_tries = code_tries + 1 WHERE order_id::text = $1 AND seq = $2`, orderID, seq); err != nil {
			return err
		}
		return orders.WrongCode()
	}
	_, err = tx.Exec(ctx, `UPDATE logistics_stops SET done_at = now(), photo_id = $3 WHERE order_id::text = $1 AND seq = $2`, orderID, seq, photoID)
	return err
}

// StopLocation returns where a parcel's stop is (for the "at the door" check).
func (s *Service) StopLocation(ctx context.Context, q db.Querier, pilotID, orderID string, seq int) (geo.LatLng, error) {
	var at geo.LatLng
	err := q.QueryRow(ctx, `SELECT ST_Y(st.location::geometry), ST_X(st.location::geometry) FROM logistics_stops st JOIN orders o ON o.id = st.order_id
		WHERE st.order_id::text = $1 AND st.seq = $2 AND o.pilot_id::text = $3`, orderID, seq, pilotID).Scan(&at.Lat, &at.Lng)
	if db.IsNoRows(err) {
		return at, httpx.NotFound("No such stop.")
	}
	return at, err
}

// CollectAtDoor gives the pilot a UPI request to the platform's own UPI ID for a receiver who pays
// by UPI at the drop. The payment counts only when the bank confirms it (never the pilot's word).
func (s *Service) CollectAtDoor(ctx context.Context, pilotID, orderID string) (map[string]any, error) {
	var out map[string]any
	err := db.WithTx(ctx, s.Pool, func(tx pgx.Tx) error {
		o, err := s.Orders.Lock(ctx, tx, orderID)
		if err != nil {
			return err
		}
		if o.Kind != orders.KindParcel || o.PilotID == nil || *o.PilotID != pilotID {
			return httpx.NotFound("Order not found.")
		}
		if o.PaymentMethod != pricing.PayUPIPlatform || o.PaymentStatus != "collect_on_delivery" || (o.Status != "picked_up" && o.Status != "arriving") {
			return httpx.Conflict("nothing_to_collect", "There is no UPI payment to collect for this parcel.")
		}
		vpa := s.Settings.Text("payments.platform_vpa")
		var ref string
		err = tx.QueryRow(ctx, `SELECT reference FROM payments WHERE order_id::text = $1 AND status IN ('created','claimed')`, orderID).Scan(&ref)
		if db.IsNoRows(err) {
			ref = upi.NewReference("HLP")
			_, err = tx.Exec(ctx, `INSERT INTO payments (kind, order_id, provider, reference, amount_paise, payee_vpa) VALUES ('order', $1, 'upi_platform', $2, $3, $4)`,
				orderID, ref, o.TotalPaise, vpa)
		}
		if err != nil {
			return err
		}
		out = map[string]any{"reference": ref, "amount_paise": o.TotalPaise}
		if link, err := upi.Link(upi.LinkParams{PayeeVPA: vpa, PayeeName: s.Settings.Text("payments.platform_payee_name"), Reference: ref,
			Note: "Parcel " + o.Code, AmountPaise: o.TotalPaise, MCC: upi.MCCServices}); err == nil {
			out["upi_link"] = link // shown as a QR code on the pilot's phone
		}
		return nil
	})
	return out, err
}

// VehicleOption is one vehicle class a service offers, with what it can carry (from the published
// pricing configuration, so the app never hard-codes capacities).
type VehicleOption struct {
	Vehicle        string `json:"vehicle"`
	MaxWeightG     int    `json:"max_weight_g"`
	MaxDistanceM   int    `json:"max_distance_m"`
	HelpersAllowed bool   `json:"helpers_allowed"`
}

// options lists the vehicles, stops and helpers for parcel or transport at a saved address
// (?service=parcel|transport&address_id=). A service the customer cannot order there answers 404,
// exactly like an unknown one (off = invisible).
func (s *Service) options(w http.ResponseWriter, r *http.Request) {
	key := r.URL.Query().Get("service")
	vehicles, known := vehiclesFor[key]
	userID := auth.MustPrincipal(r).ID
	addr, err := users.LoadAddress(r.Context(), s.Pool, userID, r.URL.Query().Get("address_id"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	zone, city, ok, err := places.ZoneAt(r.Context(), s.Pool, addr.Lat, addr.Lng)
	if err == nil && (!known || !ok || s.Catalog.RequireOrderableIn(r.Context(), key, city, zone, s.phoneOf(r.Context(), userID)) != nil) {
		err = httpx.NotFound("Not found.")
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	cfg, _, err := s.Pricing.Current(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out := []VehicleOption{}
	for _, v := range vehicles {
		if pv, ok := cfg.Parcel.Vehicles[v]; ok {
			out = append(out, VehicleOption{Vehicle: v, MaxWeightG: pv.MaxWeightG, MaxDistanceM: pv.MaxDistanceM, HelpersAllowed: pv.HelpersAllowed})
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"service": key, "vehicles": out, "max_stops": cfg.Parcel.MaxStops, "max_helpers": cfg.Parcel.MaxHelpers,
		"helper_paise": cfg.Parcel.HelperPaise, "stop_paise": cfg.Parcel.StopPaise})
}
