package orders

// Orders of other kinds. A booking (a home service), a parcel (the platform carries the customer's
// own goods) and a scrap pickup (a dealer buys by weight) are orders too, so they share the money
// path: payments, the ledger, refunds, invoices, cancellations, reviews and support. Their own
// packages price and check them and keep their details in their own tables; this file gives them
// what they need to create and move an order safely.

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
)

// Order kinds.
const (
	KindGoods   = "goods"   // products from a store, delivered by a pilot
	KindBooking = "booking" // a home service, done by the business's professional
	KindParcel  = "parcel"  // the customer's own goods carried by a pilot (no store)
	KindScrap   = "scrap"   // a scrap dealer collects and pays by weight
)

// goodsMoves lists every allowed status change of a goods order.
var goodsMoves = map[string][]string{
	"payment_pending": {"placed", "cancelled"},
	"placed":          {"accepted", "cancelled"},
	"accepted":        {"packing", "ready", "cancelled"},
	"packing":         {"ready", "cancelled"},
	"ready":           {"picked_up", "delivered", "cancelled"}, // ready → delivered only for store pickup (PickedUpAtStore)
	"picked_up":       {"arriving", "delivered", "returned_to_store"},
	"arriving":        {"delivered", "returned_to_store"},
	"delivered":       {"rated", "settled"},
	"rated":           {"settled"},
}

// kindMoves is the status machine of each kind.
//
//	parcel:  payment_pending → placed → accepted → ready → picked_up → arriving → delivered → rated → settled
//	         (RTO: picked_up or arriving → returning_to_sender → returned_to_sender, with the sender's code)
//	booking: placed → accepted (professional chosen) → started (start code) → delivered (job done) → rated → settled
//	scrap:   placed → accepted → started → delivered (paid and confirmed) → rated → settled; cancelled until delivered
var kindMoves = map[string]map[string][]string{
	KindGoods: goodsMoves,
	KindParcel: {
		"payment_pending":     {"placed", "cancelled"},
		"placed":              {"accepted", "cancelled"},
		"accepted":            {"ready", "cancelled"},
		"ready":               {"picked_up", "cancelled"},
		"picked_up":           {"arriving", "delivered", "returning_to_sender"},
		"arriving":            {"delivered", "returning_to_sender"},
		"returning_to_sender": {"returned_to_sender"},
		"delivered":           {"rated", "settled"},
		"rated":               {"settled"},
	},
	KindBooking: {
		"placed":    {"accepted", "cancelled"},
		"accepted":  {"started", "cancelled"},
		"started":   {"delivered"},
		"delivered": {"rated", "settled"},
		"rated":     {"settled"},
	},
	KindScrap: {
		"placed":    {"accepted", "cancelled"},
		"accepted":  {"started", "cancelled"},
		"started":   {"delivered", "cancelled"},
		"delivered": {"rated", "settled"},
		"rated":     {"settled"},
	},
}

// movesFor returns the status machine of a kind (goods when unknown).
func movesFor(kind string) map[string][]string {
	if m, ok := kindMoves[kind]; ok {
		return m
	}
	return goodsMoves
}

// NewOrder is an order of another kind, already priced and checked by its own package.
type NewOrder struct {
	// Kind is KindBooking, KindParcel or KindScrap.
	Kind string
	// ClientOrderID is the app's own id: the same id twice returns the first order.
	ClientOrderID string
	UserID        string
	// StoreID is the seller ("" for a parcel).
	StoreID    string
	ServiceKey string
	CityID     int64
	ZoneID     *int64
	// Status is the first status: payment_pending (prepaid) or placed.
	Status string
	// Tier and the window: when the job happens or the delivery is due.
	Tier                     string
	WindowStart, WindowEnd   time.Time
	PaymentMethod            string
	PaymentStatus            string
	PricingVersion           int64
	Quote                    any // the priced bill, saved as it was shown
	ItemTotalPaise, TipPaise int64
	PreviousDuesPaise        int64
	TotalPaise               int64
	// DirectPilotPay and PilotAtDoorPaise: the pilot is paid directly this much (DECISIONS T46).
	DirectPilotPay   bool
	PilotAtDoorPaise int64
	StoreDuesPaise   int64
	// Address is a copy of the address the job happens at (or the parcel's drop).
	Address          any
	DropLat, DropLng float64
	DistanceM        int
	Instructions     string
	// Parcel fields: the pickup point and the vehicle.
	PickupAddress        any
	PickupLat, PickupLng float64
	VehicleClass         string
	// AcceptBy is when the business must accept by (nil = no timer).
	AcceptBy *time.Time
	// WithPickupCode makes a pickup code too (parcels: the sender gives it to the pilot).
	WithPickupCode bool
	// PreviousDues are the ids of open customer dues this order settles.
	PreviousDues []int64
	// Event is the note in the order's history.
	Event string
}

// Created is a new order and its codes in plain form (shown once to the customer; only sealed
// copies are kept). Existing is true when the client id was already used: no codes then.
type Created struct {
	Placed
	DeliveryCode, PickupCode string
	Existing                 bool
}

// Create saves an order of another kind inside tx.
func (s *Service) Create(ctx context.Context, tx pgx.Tx, n NewOrder) (Created, error) {
	if !clientIDPattern.MatchString(n.ClientOrderID) {
		return Created{}, httpx.BadRequest("bad_client_order_id", "client_order_id must be 8 to 64 letters, digits, dashes or underscores.")
	}
	var out Created
	err := tx.QueryRow(ctx, `SELECT id::text, code, status, payment_status, total_paise FROM orders WHERE user_id::text = $1 AND client_order_id = $2`,
		n.UserID, n.ClientOrderID).Scan(&out.OrderID, &out.Code, &out.Status, &out.PaymentStatus, &out.TotalPaise)
	if err == nil {
		out.Existing = true
		return out, nil
	}
	if !db.IsNoRows(err) {
		return Created{}, err
	}
	out.DeliveryCode = NewCode()
	delivery, err := s.seal(out.DeliveryCode)
	if err != nil {
		return Created{}, err
	}
	pickup := ""
	if n.WithPickupCode {
		out.PickupCode = NewCode()
		if pickup, err = s.seal(out.PickupCode); err != nil {
			return Created{}, err
		}
	}
	quote, _ := json.Marshal(n.Quote)
	address, _ := json.Marshal(n.Address)
	var store *string
	if n.StoreID != "" {
		store = &n.StoreID
	}
	var pickupAddr []byte
	var vehicle *string
	if n.Kind == KindParcel {
		pickupAddr, _ = json.Marshal(n.PickupAddress)
		vehicle = &n.VehicleClass
	}
	paid := int64(0)
	if n.PaymentStatus == "paid" {
		paid = n.TotalPaise
	}
	out.Code, out.Status, out.PaymentStatus, out.TotalPaise = "HL"+randomFrom(codeAlphabet, 8), n.Status, n.PaymentStatus, n.TotalPaise
	err = tx.QueryRow(ctx, `INSERT INTO orders (code, client_order_id, user_id, store_id, service_key, city_id, zone_id, status, tier, window_start, window_end,
		payment_method, payment_status, pricing_version, quote, item_total_paise, tip_paise, previous_dues_paise, total_paise, store_dues_paise, paid_paise,
		address, drop_location, distance_m, instructions, delivery_code_sealed, pickup_code_sealed, accept_by, kind, pickup_location, pickup_address, vehicle_class,
		direct_pilot_pay, pilot_at_door_paise)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22, ST_SetSRID(ST_MakePoint($24, $23), 4326)::geography,
		  $25,$26,$27,$28,$31,$32,
		  CASE WHEN $32 = 'parcel' THEN ST_SetSRID(ST_MakePoint($30::float8, $29::float8), 4326)::geography END, $33, $34, $35, $36) RETURNING id::text`,
		out.Code, n.ClientOrderID, n.UserID, store, n.ServiceKey, n.CityID, n.ZoneID, n.Status, n.Tier, n.WindowStart, n.WindowEnd,
		n.PaymentMethod, n.PaymentStatus, n.PricingVersion, quote, n.ItemTotalPaise, n.TipPaise, n.PreviousDuesPaise, n.TotalPaise, n.StoreDuesPaise, paid,
		address, n.DropLat, n.DropLng, n.DistanceM, truncate(n.Instructions, 300), delivery, pickup, n.PickupLat, n.PickupLng,
		n.AcceptBy, n.Kind, pickupAddr, vehicle, n.DirectPilotPay, n.PilotAtDoorPaise).Scan(&out.OrderID)
	if err != nil {
		return Created{}, err
	}
	if len(n.PreviousDues) > 0 && n.PreviousDuesPaise > 0 {
		if _, err := tx.Exec(ctx, `UPDATE customer_dues SET status = 'settled', settled_by = $2 WHERE id = ANY($1) AND status = 'open'`, n.PreviousDues, out.OrderID); err != nil {
			return Created{}, err
		}
	}
	if err := addEvent(ctx, tx, out.OrderID, "", n.Status, "customer", n.UserID, n.Event); err != nil {
		return Created{}, err
	}
	if err := queueStatus(ctx, tx, out.OrderID, "", n.Status); err != nil {
		return Created{}, err
	}
	// The outbox job tells dispatch and the apps about the new order, as for goods orders.
	o, err := lockOrder(ctx, tx, out.OrderID)
	if err != nil {
		return Created{}, err
	}
	if o.Status == "placed" {
		if err := advanceParcel(ctx, tx, o); err != nil {
			return Created{}, err
		}
		out.Status = o.Status
	}
	return out, nil
}

// Lock reads and locks an order inside tx (for the packages of other kinds).
func (s *Service) Lock(ctx context.Context, tx pgx.Tx, orderID string) (*Order, error) {
	return lockOrder(ctx, tx, orderID)
}

// Move changes an order's status by its kind's machine, records it and queues the status job.
func (s *Service) Move(ctx context.Context, tx pgx.Tx, o *Order, to, actorType, actorID, note string) error {
	return setStatus(ctx, tx, o, to, actorType, actorID, note)
}

// CheckCode compares a typed code with the order's delivery code (which = "delivery", the start
// code of a booking or scrap pickup) or pickup code (which = "pickup"), counting wrong tries. A wrong
// code returns an error for which IsWrongCode is true; the caller commits so the try is kept.
func (s *Service) CheckCode(ctx context.Context, tx pgx.Tx, o *Order, which, typed string) error {
	return s.checkCode(ctx, tx, o, which, typed)
}

// SealCode seals a short code with the server key (for codes kept by other packages, like stops).
func (s *Service) SealCode(code string) (string, error) { return s.seal(code) }

// CodeMatches compares a typed code with a sealed one in constant time.
func (s *Service) CodeMatches(sealed, typed string) bool { return s.codeMatches(sealed, typed) }

// OpenCode returns a sealed code in plain form, for showing to the person it belongs to.
func (s *Service) OpenCode(sealed string) (string, error) {
	if s.Box == nil || sealed == "" {
		return "", httpx.NotFound("No code.")
	}
	return s.Box.Open(sealed)
}

// NewCode makes a 4-digit code chosen securely.
func NewCode() string { return randomFrom("0123456789", 4) }

// Clock returns the current time (fixed in tests).
func (s *Service) Clock() time.Time { return s.now() }

// OpenDues returns the customer's unpaid cancellation charges: their ids and the total, to add to
// the next bill (5.16.6).
func OpenDues(ctx context.Context, q db.Querier, userID string) ([]int64, int64, error) {
	rows, err := q.Query(ctx, `SELECT id, amount_paise FROM customer_dues WHERE user_id::text = $1 AND status = 'open'`, userID)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var ids []int64
	var total int64
	for rows.Next() {
		var id, amount int64
		if err := rows.Scan(&id, &amount); err != nil {
			return nil, 0, err
		}
		ids, total = append(ids, id), total+amount
	}
	return ids, total, rows.Err()
}

// PayAtDoorAllowed reports whether a customer may pay at the door or in cash (see payAtDoorAllowed).
func (s *Service) PayAtDoorAllowed(ctx context.Context, q db.Querier, userID string) (bool, error) {
	return s.payAtDoorAllowed(ctx, q, userID)
}

// RandomDigits makes a random numeric code of n digits (for codes other packages keep).
func RandomDigits(n int) string { return randomFrom("0123456789", n) }
