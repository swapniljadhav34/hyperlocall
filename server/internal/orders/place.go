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
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/inventory"
	"hyperlocall/internal/pricing"
	"hyperlocall/internal/promo"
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
}

// Placed is the answer after placing an order.
type Placed struct {
	OrderID       string    `json:"order_id"`
	Code          string    `json:"code"`
	Status        string    `json:"status"`
	PaymentStatus string    `json:"payment_status"`
	TotalPaise    int64     `json:"total_paise"`
	PayBy         time.Time `json:"pay_by,omitempty"`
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

// place creates the order inside tx: re-prices the basket, holds the stock, records the coupon,
// coins and earlier dues, and seals the delivery code.
func (s *Service) place(ctx context.Context, tx pgx.Tx, userID, phone string, req PlaceRequest) (Placed, error) {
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
	b, err := s.build(ctx, tx, userID, phone, req.QuoteRequest)
	if err != nil {
		return Placed{}, err
	}
	if req.ExpectedTotalPaise != 0 && req.ExpectedTotalPaise != b.Quote.TotalPaise {
		return Placed{}, errPriceChanged{built: b}
	}
	now := s.now()
	status, payStatus := "placed", "collect_on_delivery"
	payBy := time.Time{}
	switch {
	case b.Quote.TotalPaise == 0:
		payStatus = "paid" // coins and coupons covered everything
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
		acceptBy = &t
	}
	out := Placed{Code: "HL" + randomFrom(codeAlphabet, 8), Status: status, PaymentStatus: payStatus, TotalPaise: b.Quote.TotalPaise, PayBy: payBy}
	paid := int64(0) // a prepaid order counts as paid only after a trusted confirmation (step 8)
	err = tx.QueryRow(ctx, `INSERT INTO orders (code, client_order_id, user_id, store_id, service_key, city_id, zone_id, status, tier, window_start, window_end,
		payment_method, payment_status, pricing_version, quote, item_total_paise, discount_paise, coins_paise, tip_paise, previous_dues_paise, total_paise,
		store_dues_paise, paid_paise, coupon_code, address, drop_location, distance_m, instructions, gift_note, business_gstin, has_high_value, pro_only,
		delivery_code_sealed, accept_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,
		  ST_SetSRID(ST_MakePoint($27, $26), 4326)::geography, $28,$29,$30,$31,$32,$33,$34,$35) RETURNING id::text`,
		out.Code, req.ClientOrderID, userID, b.store.ID, b.serviceKey, b.cityID, b.zoneID, status, b.window.Tier, b.window.WindowStart, b.window.WindowEnd,
		req.PaymentMethod, payStatus, b.configVersion, quoteJSON, b.Quote.ItemTotalPaise, b.Quote.DiscountPaise, b.Quote.CoinsPaise, b.Quote.TipPaise,
		b.Quote.PreviousDuesPaise, b.Quote.TotalPaise, b.Quote.Settlement.VendorDuesPaise, paid, couponCode(b), b.addressJSON,
		b.address.Lat, b.address.Lng, b.distanceM, instructions, gift, gstin, b.HasHighValue, b.ProOnly, sealed, acceptBy).Scan(&out.OrderID)
	if err != nil {
		return Placed{}, err
	}
	holds := make([]inventory.Line, 0, len(b.lines))
	for i, l := range b.lines {
		gst := l.gstBP
		if gst < 0 {
			gst = b.tierConfig.Tax.GoodsRateBP
		}
		if _, err := tx.Exec(ctx, `INSERT INTO order_items (order_id, line_no, offer_id, product_id, category_id, name, unit_label, qty, unit_paise, mrp_paise,
			line_paise, gst_rate_bp, hsn, commission_bp, is_high_value, is_open_box, return_window_hours, return_condition, substitution_pref)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19)`,
			out.OrderID, i+1, l.OfferID, l.productID, l.categoryID, l.name, l.unit, l.Qty, l.unitPaise, l.mrp, l.unitPaise*int64(l.Qty), gst, l.hsn,
			l.commissionBP, l.highValue, l.openBox, l.returnHours, l.returnCondition, l.SubstitutionPref); err != nil {
			return Placed{}, err
		}
		holds = append(holds, inventory.Line{OfferID: l.OfferID, Qty: l.Qty})
	}
	ttl := time.Duration(s.Settings.Int("orders.payment_minutes")+s.Settings.Int("orders.accept_minutes")+5) * time.Minute
	if err := inventory.Hold(ctx, tx, out.OrderID, holds, ttl); err != nil {
		return Placed{}, err
	}
	if b.coupon != nil {
		if err := promo.Redeem(ctx, tx, b.coupon.Code, userID, out.OrderID, req.DeviceHash, b.Quote.DiscountPaise); err != nil {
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
	return out, nil
}

// couponCode returns the applied coupon's code ("" when none).
func couponCode(b *Built) string {
	if b.coupon == nil {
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
