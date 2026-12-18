package orders

// Adding items to a placed order (G9): the customer may add lines from the same store until the
// store starts packing. The order is re-quoted with the server's prices and fees; the extra amount
// is paid at the door or by UPI to the shop. The store is told "Items added".

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/inventory"
	"hyperlocall/internal/notify"
	"hyperlocall/internal/perms"
	"hyperlocall/internal/tokens"
)

// AddedItems is the answer to an add: the new bill and what is due now.
type AddedItems struct {
	TotalPaise int64 `json:"total_paise"`
	ExtraPaise int64 `json:"extra_paise"`
	DuePaise   int64 `json:"due_paise"`
}

// addItems answers POST /v1/orders/{id}/items {items:[{offer_id, qty}]}.
func (h *HTTP) addItems(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Items []LineIn `json:"items"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if len(req.Items) == 0 || len(req.Items) > 30 {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_items", "Add 1 to 30 items."))
		return
	}
	p := auth.MustPrincipal(r)
	var out AddedItems
	err := db.WithTx(r.Context(), h.Orders.Pool, func(tx pgx.Tx) error {
		var err error
		out, err = h.Orders.AddItems(r.Context(), tx, p.ID, r.PathValue("id"), req.Items)
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// AddItems re-quotes an order with extra lines and saves it.
func (s *Service) AddItems(ctx context.Context, tx pgx.Tx, userID, orderID string, add []LineIn) (AddedItems, error) {
	o, err := lockOrder(ctx, tx, orderID)
	if err != nil {
		return AddedItems{}, err
	}
	if o.UserID != userID || o.Kind != KindGoods {
		return AddedItems{}, httpx.NotFound("Order not found.")
	}
	if o.Status != "placed" && o.Status != "accepted" {
		return AddedItems{}, httpx.Conflict("too_late", "The store has started packing; place a new order for more items.")
	}
	var addressID, tier, fulfilment, coupon string
	var tip int64
	var start, end time.Time
	if err := tx.QueryRow(ctx, `SELECT coalesce(address->>'id', ''), tier, fulfilment, coupon_code, tip_paise, window_start, window_end FROM orders WHERE id::text = $1`,
		o.ID).Scan(&addressID, &tier, &fulfilment, &coupon, &tip, &start, &end); err != nil {
		return AddedItems{}, err
	}
	rows, err := tx.Query(ctx, `SELECT offer_id::text, qty, substitution_pref FROM order_items WHERE order_id::text = $1 AND status IN ('ok','substituted')
		AND print_job_id IS NULL ORDER BY line_no`, o.ID)
	if err != nil {
		return AddedItems{}, err
	}
	lines, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (LineIn, error) {
		var l LineIn
		return l, row.Scan(&l.OfferID, &l.Qty, &l.SubstitutionPref)
	})
	if err != nil {
		return AddedItems{}, err
	}
	merged := MergeLines(lines, add)
	// The order's own holds are freed for the re-quote and held again for the whole basket.
	if err := inventory.Release(ctx, tx, o.ID); err != nil {
		return AddedItems{}, err
	}
	req := QuoteRequest{StoreID: o.StoreID, AddressID: addressID, Items: merged, Tier: tier, PaymentMethod: o.PaymentMethod, CouponCode: coupon,
		TipPaise: tip, Fulfilment: fulfilment}
	if tier == "scheduled" {
		req.ScheduledStart, req.ScheduledEnd = &start, &end
	}
	b, err := s.Quote(ctx, tx, userID, req)
	if err != nil {
		return AddedItems{}, err
	}
	hold := make([]inventory.Line, 0, len(merged))
	for _, l := range merged {
		hold = append(hold, inventory.Line{OfferID: l.OfferID, Qty: l.Qty})
	}
	if err := inventory.Hold(ctx, tx, o.ID, hold, 2*time.Hour); err != nil {
		return AddedItems{}, err
	}
	if err := inventory.Extend(ctx, tx, o.ID, o.WindowEnd.Add(24*time.Hour)); err != nil {
		return AddedItems{}, err
	}
	var next int
	if err := tx.QueryRow(ctx, `SELECT coalesce(max(line_no), 0) FROM order_items WHERE order_id::text = $1`, o.ID).Scan(&next); err != nil {
		return AddedItems{}, err
	}
	for _, l := range b.lines {
		was := 0
		for _, old := range lines {
			if old.OfferID == l.OfferID {
				was += old.Qty
			}
		}
		extra := l.Qty - was
		if extra <= 0 {
			continue
		}
		next++
		gst := l.gstBP
		if gst < 0 {
			gst = b.tierConfig.Tax.GoodsRateBP
		}
		if _, err := tx.Exec(ctx, `INSERT INTO order_items (order_id, line_no, offer_id, product_id, category_id, name, unit_label, qty, unit_paise, mrp_paise,
			line_paise, gst_rate_bp, hsn, commission_bp, is_high_value, is_open_box, return_window_hours, return_condition, substitution_pref)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19)`,
			o.ID, next, l.OfferID, l.productID, l.categoryID, l.name, l.unit, extra, l.unitPaise, l.mrp, l.unitPaise*int64(extra), gst, l.hsn,
			l.commissionBP, l.highValue, l.openBox, l.returnHours, l.returnCondition, l.SubstitutionPref); err != nil {
			return AddedItems{}, err
		}
	}
	quoteJSON, err := json.Marshal(b.Quote)
	if err != nil {
		return AddedItems{}, err
	}
	var oldDues int64
	if err := tx.QueryRow(ctx, `SELECT store_dues_paise FROM orders WHERE id::text = $1`, o.ID).Scan(&oldDues); err != nil {
		return AddedItems{}, err
	}
	total := b.Quote.StoreTotalPaise
	out := AddedItems{TotalPaise: total, ExtraPaise: max(total-o.TotalPaise, 0), DuePaise: max(total-o.PaidPaise, 0)}
	payStatus := o.PaymentStatus
	if payStatus == "paid" && out.DuePaise > 0 {
		payStatus = "collect_on_delivery" // the extra is paid at the door or by UPI to the shop
	}
	if _, err := tx.Exec(ctx, `UPDATE orders SET quote = $2, item_total_paise = $3, discount_paise = $4, total_paise = $5, store_dues_paise = $6,
		payment_status = $7, pilot_at_door_paise = $8, items_added_at = now(), updated_at = now() WHERE id::text = $1`,
		o.ID, quoteJSON, b.Quote.ItemTotalPaise, b.Quote.DiscountPaise, total, b.Quote.Settlement.VendorDuesPaise, payStatus, b.Quote.PilotAtDoorPaise); err != nil {
		return AddedItems{}, err
	}
	// An accepted order already holds the store's tokens (one hold per order, never reopened):
	// the extra dues must fit the store's free tokens; delivery settles the order's actual dues.
	if o.Status == "accepted" {
		if err := tokens.CheckStoreHeadroom(ctx, tx, o.StoreID, b.Quote.Settlement.VendorDuesPaise-oldDues, s.Settings.Int("vendor.min_credit_paise")); err != nil {
			return AddedItems{}, err
		}
	}
	if err := addEvent(ctx, tx, o.ID, o.Status, o.Status, "customer", userID, "items added"); err != nil {
		return AddedItems{}, err
	}
	if s.Notify != nil {
		_ = s.Notify.ToStore(ctx, tx, o.StoreID, []string{perms.RoleOwner, perms.RoleManager, perms.RoleStaff, perms.RolePacker},
			notify.Note{Kind: "order.items_added", Title: "Items added", Body: "Order " + o.Code + " has new items. Pack them too.",
				Data: map[string]string{"order_id": o.ID}, Priority: "high"})
	}
	return out, nil
}

// MergeLines adds new lines to an order's lines: the same offer adds to its quantity.
func MergeLines(lines, add []LineIn) []LineIn {
	out := make([]LineIn, 0, len(lines)+len(add))
	idx := map[string]int{}
	for _, l := range lines {
		if i, ok := idx[l.OfferID]; ok {
			out[i].Qty += l.Qty
			continue
		}
		idx[l.OfferID] = len(out)
		out = append(out, l)
	}
	for _, l := range add {
		if l.Qty <= 0 || l.PrintJobID != "" {
			continue
		}
		if i, ok := idx[l.OfferID]; ok {
			out[i].Qty += l.Qty
			continue
		}
		idx[l.OfferID] = len(out)
		out = append(out, l)
	}
	return out
}
