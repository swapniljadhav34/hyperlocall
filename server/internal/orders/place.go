package orders

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/coins"
	"hyperlocall/internal/db"
	"hyperlocall/internal/health"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/inventory"
	"hyperlocall/internal/pricing"
	"hyperlocall/internal/printing"
	"hyperlocall/internal/promo"
	"hyperlocall/internal/storerefunds"
)

// PlaceRequest is a basket the customer is ordering.
type PlaceRequest struct {
	QuoteRequest
	// ClientOrderID is the app's own id for this order: sending it twice never makes two orders.
	ClientOrderID string `json:"client_order_id"`
	// ExpectedTotalPaise is the total the app showed; if the server's price differs, the order is
	// not placed and the new bill is returned, so nobody pays a price they did not see.
	ExpectedTotalPaise int64  `json:"expected_total_paise"`
	Instructions       string `json:"instructions"`
	GiftNote           string `json:"gift_note"`
	BusinessGSTIN      string `json:"business_gstin"`
	// DeliveryPreference is HAND_TO_ME (default: the customer gives the 4-digit code) or
	// LEAVE_AT_DOOR (prepaid orders below delivery.otp_required_above_paise only; the pilot takes a photo).
	DeliveryPreference string `json:"delivery_preference,omitempty"`
}

// Placed is the answer after placing an order.
type Placed struct {
	OrderID       string `json:"order_id"`
	Code          string `json:"code"`
	Status        string `json:"status"`
	PaymentStatus string `json:"payment_status"`
	// TotalPaise is what the customer pays the store (with direct pilot pay, the pilot's part is apart).
	TotalPaise int64 `json:"total_paise"`
	// PilotAtDoorPaise is what the customer pays the pilot at the door (direct pilot pay; else 0).
	PilotAtDoorPaise int64     `json:"pilot_at_door_paise"`
	PayBy            time.Time `json:"pay_by,omitempty"`
}

// codeAlphabet is used for the short order code (no 0/O, 1/I to avoid misreading).
const codeAlphabet = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"

// randomFrom returns n characters chosen securely from alphabet.
func randomFrom(alphabet string, n int) string {
	b := make([]byte, n)
	for i := range b {
		k, _ := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		b[i] = alphabet[k.Int64()]
	}
	return string(b)
}

// seal seals a short code with the server key.
func (s *Service) seal(code string) (string, error) {
	if s.Box == nil {
		return "", errors.New("the settings key is not set")
	}
	return s.Box.Seal(code)
}

// codeMatches compares a typed code with a sealed one in constant time.
func (s *Service) codeMatches(sealed, typed string) bool {
	if sealed == "" || s.Box == nil {
		return false
	}
	want, err := s.Box.Open(sealed)
	if err != nil || len(typed) != len(want) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(want), []byte(typed)) == 1
}

// errPriceChanged answers a place request whose price moved since the app showed it.
type errPriceChanged struct{ built *Built }

// Error implements error.
func (e errPriceChanged) Error() string { return "price changed" }

// placeOptions change how an order is placed, for subscription runs and size exchanges.
type placeOptions struct {
	// acceptBy is when the store must accept (default: now + the accept minutes).
	acceptBy *time.Time
	// holdUntil is how long the stock stays held (default: the payment and accept minutes).
	holdUntil *time.Time
	// subscriptionRunID links the order to the subscription run that made it.
	subscriptionRunID string
	// exchangeReturnID links the order to the return whose item pays for it (a size exchange).
	exchangeReturnID string
	// exchangeCredit is the value of the returned item that pays for this order.
	exchangeCredit int64
}

// place creates the order inside tx: re-prices the basket, holds the stock, records the coupon,
// coins and earlier dues, and seals the delivery code.
func (s *Service) place(ctx context.Context, tx pgx.Tx, userID, phone string, req PlaceRequest) (Placed, error) {
	return s.placeWith(ctx, tx, userID, phone, req, placeOptions{})
}

// placeWith is place with options.
func (s *Service) placeWith(ctx context.Context, tx pgx.Tx, userID, phone string, req PlaceRequest, opts placeOptions) (Placed, error) {
	if !clientIDPattern.MatchString(req.ClientOrderID) {
		return Placed{}, httpx.BadRequest("bad_client_order_id", "client_order_id must be 8 to 64 letters, digits, dashes or underscores.")
	}
	if req.PaymentMethod == "" {
		return Placed{}, httpx.Unprocessable("payment_method_required", "Choose how to pay.")
	}
	var v httpx.Validator
	instructions := v.Text("instructions", req.Instructions, 0, 300)
	gift := v.Text("gift_note", req.GiftNote, 0, 200)
	gstin := v.Text("business_gstin", req.BusinessGSTIN, 0, 15)
	if err := v.Err(); err != nil {
		return Placed{}, err
	}
	// One order per (customer, client id): a retry after a lost answer finds the first one.
	var existing Placed
	err := tx.QueryRow(ctx, `SELECT id::text, code, status, payment_status, total_paise FROM orders WHERE user_id::text = $1 AND client_order_id = $2`,
		userID, req.ClientOrderID).Scan(&existing.OrderID, &existing.Code, &existing.Status, &existing.PaymentStatus, &existing.TotalPaise)
	if err == nil {
		return existing, nil
	}
	if !db.IsNoRows(err) {
		return Placed{}, err
	}
	if _, err := tx.Exec(ctx, `SELECT 1 FROM users WHERE id::text = $1 FOR UPDATE`, userID); err != nil {
		return Placed{}, err
	}
	// An exchange fully paid by the returned item is priced without a payment method.
	priceReq := req.QuoteRequest
	if req.PaymentMethod == PayExchange {
		if opts.exchangeCredit <= 0 {
			return Placed{}, httpx.Unprocessable("payment_method_unavailable", "This way of paying is not available for this order.")
		}
		priceReq.PaymentMethod = ""
	}
	b, err := s.build(ctx, tx, userID, phone, priceReq)
	if err != nil {
		return Placed{}, err
	}
	if req.ExpectedTotalPaise != 0 && req.ExpectedTotalPaise != b.Quote.TotalPaise {
		return Placed{}, errPriceChanged{built: b}
	}
	// Medicines that need a prescription: the customer's own, not erased, attached to the order.
	if b.PrescriptionNeeded {
		if req.PrescriptionID == "" {
			return Placed{}, httpx.Unprocessable("prescription_needed", "Upload the prescription for these medicines first.")
		}
		if owned, err := health.Owned(ctx, tx, req.PrescriptionID, userID); err != nil {
			return Placed{}, err
		} else if !owned {
			return Placed{}, httpx.Unprocessable("prescription_needed", "Upload the prescription for these medicines first.")
		}
	}
	pref, err := checkPreference(s.Settings, req.DeliveryPreference, DoorFacts{TotalPaise: b.Quote.TotalPaise, PaymentMethod: req.PaymentMethod,
		ProOnly: b.ProOnly, HighValue: b.HasHighValue, Prescription: b.PrescriptionNeeded, Pickup: req.Fulfilment == "pickup"})
	if err != nil {
		return Placed{}, err
	}
	now := s.now()
	status, payStatus := "placed", "collect_on_delivery"
	payBy := time.Time{}
	// The part paid by a returned item (a size exchange) counts as paid at once; any balance is paid
	// at the door.
	// storeTotal is the store's part of the bill: everything paid, held and refunded here is this
	// part. With direct pilot pay the pilot's fees and tip are paid to the pilot at the door.
	storeTotal := b.Quote.StoreTotalPaise
	credit := min(opts.exchangeCredit, storeTotal)
	paid := int64(0) // a prepaid order counts as paid only after a trusted confirmation (step 8)
	switch {
	case storeTotal == 0:
		payStatus = "paid" // coins and coupons covered everything
	case credit > 0 && credit == storeTotal:
		if req.PaymentMethod != PayExchange {
			return Placed{}, httpx.Unprocessable("exchange_covers_all", "The returned item pays for all of this order: nothing to pay.")
		}
		payStatus, paid = "paid", credit
	case credit > 0:
		if req.PaymentMethod != pricing.PayCash && req.PaymentMethod != pricing.PayUPIAtDoor {
			return Placed{}, httpx.Unprocessable("pay_balance_at_door", "Pay the difference at the door, in cash or by UPI.")
		}
		paid = credit
	case req.PaymentMethod == PayExchange:
		return Placed{}, httpx.Unprocessable("payment_method_unavailable", "This way of paying is not available for this order.")
	case req.PaymentMethod == pricing.PayUPIStore || req.PaymentMethod == pricing.PayRazorpay:
		status, payStatus = "payment_pending", "pending"
		payBy = now.Add(time.Duration(s.Settings.Int("orders.payment_minutes")) * time.Minute)
	}
	quoteJSON, _ := json.Marshal(b.Quote)
	deliveryCode := randomFrom("0123456789", 4)
	sealed, err := s.seal(deliveryCode)
	if err != nil {
		return Placed{}, err
	}
	var acceptBy *time.Time
	if status == "placed" {
		t := now.Add(time.Duration(s.Settings.Int("orders.accept_minutes")) * time.Minute)
		if opts.acceptBy != nil {
			t = *opts.acceptBy
		}
		acceptBy = &t
	}
	out := Placed{Code: "HL" + randomFrom(codeAlphabet, 8), Status: status, PaymentStatus: payStatus, TotalPaise: storeTotal,
		PilotAtDoorPaise: b.Quote.PilotAtDoorPaise, PayBy: payBy}
	err = tx.QueryRow(ctx, `INSERT INTO orders (code, client_order_id, user_id, store_id, service_key, city_id, zone_id, status, tier, window_start, window_end,
		payment_method, payment_status, pricing_version, quote, item_total_paise, discount_paise, coins_paise, tip_paise, previous_dues_paise, total_paise,
		store_dues_paise, paid_paise, coupon_code, address, drop_location, distance_m, instructions, gift_note, business_gstin, has_high_value, pro_only,
		delivery_code_sealed, accept_by, direct_pilot_pay, pilot_at_door_paise, pilot_by_store_paise)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,
		  ST_SetSRID(ST_MakePoint($27, $26), 4326)::geography, $28,$29,$30,$31,$32,$33,$34,$35,$36,$37,$38) RETURNING id::text`,
		out.Code, req.ClientOrderID, userID, b.store.ID, b.serviceKey, b.cityID, b.zoneID, status, b.window.Tier, b.window.WindowStart, b.window.WindowEnd,
		req.PaymentMethod, payStatus, b.configVersion, quoteJSON, b.Quote.ItemTotalPaise, b.Quote.DiscountPaise, b.Quote.CoinsPaise, b.Quote.TipPaise,
		b.Quote.PreviousDuesPaise, storeTotal, b.Quote.Settlement.VendorDuesPaise, paid, couponCode(b), b.addressJSON,
		b.address.Lat, b.address.Lng, b.distanceM, instructions, gift, gstin, b.HasHighValue, b.ProOnly, sealed, acceptBy,
		b.Quote.Settlement.DirectPilotPay, b.Quote.PilotAtDoorPaise, b.Quote.Settlement.PilotPaidByStorePaise).Scan(&out.OrderID)
	if err != nil {
		return Placed{}, err
	}
	if req.Fulfilment == "pickup" {
		if _, err := tx.Exec(ctx, `UPDATE orders SET fulfilment = 'pickup' WHERE id::text = $1`, out.OrderID); err != nil {
			return Placed{}, err
		}
	}
	if pref != HandToMe {
		if _, err := tx.Exec(ctx, `UPDATE orders SET delivery_preference = $2 WHERE id::text = $1`, out.OrderID, pref); err != nil {
			return Placed{}, err
		}
	}
	if b.PrescriptionNeeded {
		if _, err := tx.Exec(ctx, `UPDATE orders SET prescription_id = $2, prescription_status = 'pending' WHERE id::text = $1`, out.OrderID, req.PrescriptionID); err != nil {
			return Placed{}, err
		}
	}
	holds := make([]inventory.Line, 0, len(b.lines))
	for i, l := range b.lines {
		gst := l.gstBP
		if gst < 0 {
			gst = b.tierConfig.Tax.GoodsRateBP
		}
		if _, err := tx.Exec(ctx, `INSERT INTO order_items (order_id, line_no, offer_id, product_id, category_id, name, unit_label, qty, unit_paise, mrp_paise,
			line_paise, gst_rate_bp, hsn, commission_bp, is_high_value, is_open_box, return_window_hours, return_condition, substitution_pref, print_job_id)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,nullif($20, '')::uuid)`,
			out.OrderID, i+1, l.OfferID, l.productID, l.categoryID, l.name, l.unit, l.Qty, l.unitPaise, l.mrp, l.unitPaise*int64(l.Qty), gst, l.hsn,
			l.commissionBP, l.highValue, l.openBox, l.returnHours, l.returnCondition, l.SubstitutionPref, l.PrintJobID); err != nil {
			return Placed{}, err
		}
		if l.PrintJobID != "" {
			// One job is ordered (and paid for) once; a second order with it is refused here.
			if err := printing.AttachJob(ctx, tx, l.PrintJobID, userID, out.OrderID); err != nil {
				return Placed{}, err
			}
		}
		holds = append(holds, inventory.Line{OfferID: l.OfferID, Qty: l.Qty})
	}
	ttl := time.Duration(s.Settings.Int("orders.payment_minutes")+s.Settings.Int("orders.accept_minutes")+5) * time.Minute
	if err := inventory.Hold(ctx, tx, out.OrderID, holds, ttl); err != nil {
		return Placed{}, err
	}
	if opts.holdUntil != nil {
		// A subscription order keeps its stock overnight, until its morning window ends.
		if err := inventory.Extend(ctx, tx, out.OrderID, *opts.holdUntil); err != nil {
			return Placed{}, err
		}
	}
	// What the goods need on the road, fixed on the order for dispatch.
	vehicles, classes := b.vehicles, b.goodsClasses
	if vehicles == nil {
		vehicles = []string{}
	}
	if classes == nil {
		classes = []string{}
	}
	if _, err := tx.Exec(ctx, `UPDATE orders SET allowed_vehicles = $2, goods_classes = $3, perishable_minutes = $4 WHERE id::text = $1`,
		out.OrderID, vehicles, classes, b.perishableMin); err != nil {
		return Placed{}, err
	}
	if opts.subscriptionRunID != "" || opts.exchangeReturnID != "" {
		if _, err := tx.Exec(ctx, `UPDATE orders SET subscription_run_id = nullif($2, '')::uuid, exchange_return_id = nullif($3, '')::uuid WHERE id::text = $1`,
			out.OrderID, opts.subscriptionRunID, opts.exchangeReturnID); err != nil {
			return Placed{}, err
		}
	}
	if b.voucherID != "" {
		if err := storerefunds.UseVoucher(ctx, tx, b.voucherID, out.OrderID, b.Quote.DiscountPaise); err != nil {
			return Placed{}, err
		}
	} else if b.coupon != nil {
		if err := promo.Redeem(ctx, tx, b.coupon.Code, userID, out.OrderID, req.DeviceHash, b.Quote.DiscountPaise); err != nil {
			return Placed{}, err
		}
	}
	// Each promotion's budget and stock cap are taken exactly here; one that ran out since the quote
	// refuses the order, so the customer sees the new price first.
	if err := promo.RecordUses(ctx, tx, out.OrderID, userID, b.promoUses); err != nil {
		return Placed{}, err
	}
	if s.AfterPlace != nil {
		if err := s.AfterPlace(ctx, tx, out.OrderID, req.DeviceHash); err != nil {
			return Placed{}, err
		}
	}
	if b.Quote.CoinsPaise > 0 {
		if err := coins.Spend(ctx, tx, userID, out.OrderID, b.Quote.CoinsPaise); err != nil {
			return Placed{}, err
		}
	}
	if len(b.previousDues) > 0 && b.Quote.PreviousDuesPaise > 0 {
		if _, err := tx.Exec(ctx, `UPDATE customer_dues SET status = 'settled', settled_by = $2 WHERE id = ANY($1) AND status = 'open'`,
			b.previousDues, out.OrderID); err != nil {
			return Placed{}, err
		}
	}
	if err := addEvent(ctx, tx, out.OrderID, "", status, "customer", userID, fmt.Sprintf("placed for %s", b.window.Tier)); err != nil {
		return Placed{}, err
	}
	if err := queueStatus(ctx, tx, out.OrderID, "", status); err != nil {
		return Placed{}, err
	}
	return out, nil
}

// couponCode returns the applied coupon's code ("" when none).
func couponCode(b *Built) string {
	if b.coupon == nil || b.voucherID != "" {
		return ""
	}
	return b.coupon.Code
}

// addEvent records one status change in the append-only history.
func addEvent(ctx context.Context, q db.Querier, orderID, from, to, actorType, actorID, note string) error {
	_, err := q.Exec(ctx, `INSERT INTO order_events (order_id, from_status, to_status, actor_type, actor_id, note) VALUES ($1, $2, $3, $4, $5, $6)`,
		orderID, from, to, actorType, actorID, note)
	return err
}
