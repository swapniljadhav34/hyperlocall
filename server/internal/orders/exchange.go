package orders

// Size exchanges (MASTER_PROMPT 5.16.7) and the placement helpers subscriptions use.
//
// A size exchange is a return of one size plus a new order for another size of the same item from
// the same store. The returned item's value pays for the new order, the new size travels with a free
// or reduced delivery fee (setting), and the pilot who brings it collects the old one with the
// return's code. Any difference is paid at the door, or refunded once the store accepts the
// returned item. If the new order is cancelled, the returned item is refunded in full instead.

import (
	"context"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/idem"
	"hyperlocall/internal/inventory"
)

// PayExchange is the payment method of an order paid in full by a returned item.
const PayExchange = "exchange"

// WrongCode is the error for a wrong code checked by another package (IsWrongCode is true for it).
func WrongCode() error { return &codeError{} }

// ExchangeRequest asks for another size of a delivered item.
type ExchangeRequest struct {
	// LineNo and Qty are the delivered line and how many to exchange.
	LineNo int `json:"line_no"`
	Qty    int `json:"qty"`
	// NewOfferID is the other size, sold by the same store.
	NewOfferID string `json:"new_offer_id"`
	// AddressID is where to bring the new size (and collect the old one).
	AddressID string `json:"address_id"`
	// PaymentMethod is "exchange" when the returned item covers everything, otherwise cash or
	// upi_at_door for the difference.
	PaymentMethod string   `json:"payment_method"`
	ClientOrderID string   `json:"client_order_id"`
	Note          string   `json:"note"`
	PhotoIDs      []string `json:"photo_ids"`
}

// ExchangeResult is the return and the new order of an exchange.
type ExchangeResult struct {
	ReturnID         string `json:"return_id"`
	ReturnPickupCode string `json:"return_pickup_code"` // the customer gives it to the pilot for the old size
	Order            Placed `json:"order"`
	CreditPaise      int64  `json:"credit_paise"`  // what the returned item pays
	BalancePaise     int64  `json:"balance_paise"` // what is left to pay at the door
}

// RequestExchange opens a size exchange inside tx.
func (s *Service) RequestExchange(ctx context.Context, tx pgx.Tx, userID, phone, orderID string, req ExchangeRequest) (ExchangeResult, error) {
	o, err := lockOrder(ctx, tx, orderID)
	if err != nil {
		return ExchangeResult{}, err
	}
	if o.UserID != userID || o.Kind != KindGoods {
		return ExchangeResult{}, httpx.NotFound("Order not found.")
	}
	var condition, oldGroup, oldProduct, newGroup, newProduct string
	err = tx.QueryRow(ctx, `SELECT i.return_condition, p.style_group, p.id::text FROM order_items i JOIN products p ON p.id = i.product_id
		WHERE i.order_id::text = $1 AND i.line_no = $2`, o.ID, req.LineNo).Scan(&condition, &oldGroup, &oldProduct)
	if db.IsNoRows(err) {
		return ExchangeResult{}, httpx.NotFound("No such item in this order.")
	}
	if err != nil {
		return ExchangeResult{}, err
	}
	if condition != "size_or_defect" || oldGroup == "" {
		return ExchangeResult{}, httpx.Unprocessable("no_exchange", "This item cannot be exchanged for another size.")
	}
	err = tx.QueryRow(ctx, `SELECT p.style_group, p.id::text FROM offers o JOIN products p ON p.id = o.product_id
		WHERE o.id::text = $1 AND o.store_id::text = $2`, req.NewOfferID, o.StoreID).Scan(&newGroup, &newProduct)
	if db.IsNoRows(err) || (err == nil && (newGroup != oldGroup || newProduct == oldProduct)) {
		return ExchangeResult{}, httpx.Unprocessable("not_same_item", "Choose another size of the same item from the same store.")
	}
	if err != nil {
		return ExchangeResult{}, err
	}
	if req.Qty == 0 {
		req.Qty = 1
	}
	// The return: its window, condition and quantity are checked as for any return.
	returnID, code, err := s.RequestReturn(ctx, tx, userID, o.ID, "size", req.Note, []ReturnLine{{LineNo: req.LineNo, Qty: req.Qty}}, req.PhotoIDs)
	if err != nil {
		return ExchangeResult{}, err
	}
	var value int64
	if err := tx.QueryRow(ctx, `SELECT item_value_paise FROM returns WHERE id::text = $1`, returnID).Scan(&value); err != nil {
		return ExchangeResult{}, err
	}
	feeCap := s.Settings.Int("returns.exchange_delivery_fee_paise")
	placed, err := s.placeWith(ctx, tx, userID, phone, PlaceRequest{
		QuoteRequest: QuoteRequest{StoreID: o.StoreID, AddressID: req.AddressID, Items: []LineIn{{OfferID: req.NewOfferID, Qty: req.Qty, SubstitutionPref: "none"}},
			PaymentMethod: req.PaymentMethod, deliveryCap: &feeCap},
		ClientOrderID: req.ClientOrderID,
	}, placeOptions{exchangeCredit: value, exchangeReturnID: returnID})
	if err != nil {
		return ExchangeResult{}, err
	}
	credit := min(value, placed.TotalPaise)
	// An exchange has no pickup fee and needs no review: the new size is already on its way.
	if _, err := tx.Exec(ctx, `UPDATE returns SET exchange_order_id = $2, exchange_credit_paise = $3, pickup_fee_paise = 0, status = 'approved', updated_at = now()
		WHERE id::text = $1`, returnID, placed.OrderID, credit); err != nil {
		return ExchangeResult{}, err
	}
	if err := returnEvent(ctx, tx, returnID, "approved", "customer", userID, "size exchange"); err != nil {
		return ExchangeResult{}, err
	}
	return ExchangeResult{ReturnID: returnID, ReturnPickupCode: code, Order: placed, CreditPaise: credit, BalancePaise: placed.TotalPaise - credit}, nil
}

// exchange is the customer's size exchange (Idempotency-Key required).
func (h *HTTP) exchange(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	key, err := httpx.RequireIdempotencyKey(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var req ExchangeRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	hash, err := idem.HashRequest(req)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	phone := h.phoneOf(r.Context(), p.ID)
	saved, err := idem.Do(r.Context(), h.Orders.Pool, "customer:"+p.ID+":exchange", key, hash, func(tx pgx.Tx) (idem.Result, error) {
		out, err := h.Orders.RequestExchange(r.Context(), tx, p.ID, phone, r.PathValue("id"), req)
		if err != nil {
			return idem.Result{}, err
		}
		return idem.Result{Status: http.StatusCreated, Body: out}, nil
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(saved.Status)
	_, _ = w.Write(saved.Body)
}

// ---------------------------------------------------------------- subscriptions

// SubscriptionOrder places one subscription run's goods order inside tx: priced and held like any
// order, paid at the door, accepted by the store at pick-list time (acceptBy) with the stock held
// until the end of the delivery window.
func (s *Service) SubscriptionOrder(ctx context.Context, tx pgx.Tx, userID string, req PlaceRequest, runID string, acceptBy, holdUntil time.Time) (Placed, error) {
	var phone *string
	if err := tx.QueryRow(ctx, `SELECT phone FROM users WHERE id::text = $1 AND deleted_at IS NULL AND NOT is_blocked`, userID).Scan(&phone); err != nil {
		if db.IsNoRows(err) {
			return Placed{}, httpx.Forbidden("This account cannot order.")
		}
		return Placed{}, err
	}
	p := ""
	if phone != nil {
		p = *phone
	}
	return s.placeWith(ctx, tx, userID, p, req, placeOptions{acceptBy: &acceptBy, holdUntil: &holdUntil, subscriptionRunID: runID})
}

// AcceptSubscriptionOrder is the system accepting a subscription order at pick-list time: the store
// agreed to deliver this item when it offered it on subscription. Other orders are left alone.
func (s *Service) AcceptSubscriptionOrder(ctx context.Context, tx pgx.Tx, orderID string) (bool, error) {
	o, err := lockOrder(ctx, tx, orderID)
	if err != nil {
		return false, err
	}
	var run *string
	if err := tx.QueryRow(ctx, `SELECT subscription_run_id::text FROM orders WHERE id::text = $1`, o.ID).Scan(&run); err != nil {
		return false, err
	}
	if run == nil || o.Kind != KindGoods || o.Status != "placed" {
		return false, nil
	}
	if err := setStatus(ctx, tx, o, "accepted", "system", "", "subscription pick list"); err != nil {
		return false, err
	}
	return true, inventory.Extend(ctx, tx, o.ID, o.WindowEnd.Add(24*time.Hour))
}

// Quote prices a basket for a customer without saving anything (subscriptions show a sample bill).
func (s *Service) Quote(ctx context.Context, q db.Querier, userID string, req QuoteRequest) (*Built, error) {
	var phone *string
	if err := q.QueryRow(ctx, `SELECT phone FROM users WHERE id::text = $1 AND deleted_at IS NULL`, userID).Scan(&phone); err != nil && !db.IsNoRows(err) {
		return nil, err
	}
	p := ""
	if phone != nil {
		p = *phone
	}
	return s.build(ctx, q, userID, p, req)
}
