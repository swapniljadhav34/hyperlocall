package orders

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/idem"
	"hyperlocall/internal/jobs"
	"hyperlocall/internal/perms"
	"hyperlocall/internal/promo"
	"hyperlocall/internal/users"
)

// clientIDPattern is the shape of an app's own order id.
var clientIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}$`)

// HTTP serves the order routes.
type HTTP struct {
	// Orders is the order logic.
	Orders *Service
	// Tokens checks sign-in.
	Tokens *auth.Tokens
}

// Routes registers the customer, Partner app and console routes.
func (h *HTTP) Routes(mux *http.ServeMux) {
	c := h.Tokens.Require([]string{auth.KindCustomer})
	mux.Handle("POST /v1/cart/quote", c(http.HandlerFunc(h.quote)))
	mux.Handle("POST /v1/orders", c(http.HandlerFunc(h.place)))
	mux.Handle("GET /v1/orders", c(http.HandlerFunc(h.myOrders)))
	mux.Handle("GET /v1/orders/{id}", c(http.HandlerFunc(h.myOrder)))
	mux.Handle("GET /v1/orders/{id}/cancel", c(http.HandlerFunc(h.cancelPreview)))
	mux.Handle("POST /v1/orders/{id}/cancel", c(http.HandlerFunc(h.cancel)))
	mux.Handle("POST /v1/orders/{id}/items", c(http.HandlerFunc(h.addItems)))
	h.societyRoutes(mux, c)
	mux.Handle("POST /v1/orders/{id}/substitutions/{sid}", c(http.HandlerFunc(h.answerSubstitution)))
	mux.Handle("POST /v1/orders/{id}/returns", c(http.HandlerFunc(h.requestReturn)))
	mux.Handle("POST /v1/orders/{id}/exchange", c(http.HandlerFunc(h.exchange)))
	mux.Handle("POST /v1/orders/{id}/reviews", c(http.HandlerFunc(h.review)))

	p := h.Tokens.Require([]string{auth.KindPartner})
	mux.Handle("GET /v1/partner/orders", p(http.HandlerFunc(h.board)))
	mux.Handle("GET /v1/partner/orders/{id}", p(http.HandlerFunc(h.storeOrder)))
	mux.Handle("POST /v1/partner/orders/{id}/accept", p(http.HandlerFunc(h.accept)))
	mux.Handle("POST /v1/partner/orders/{id}/reject", p(http.HandlerFunc(h.reject)))
	mux.Handle("POST /v1/partner/orders/{id}/packing", p(http.HandlerFunc(h.packing)))
	mux.Handle("POST /v1/partner/orders/{id}/ready", p(http.HandlerFunc(h.ready)))
	mux.Handle("POST /v1/partner/orders/{id}/picked-up", p(http.HandlerFunc(h.pickedUp)))
	mux.Handle("POST /v1/partner/orders/{id}/lines/{line}/out-of-stock", p(http.HandlerFunc(h.outOfStock)))
	mux.Handle("POST /v1/partner/orders/{id}/lines/{line}/substitute", p(http.HandlerFunc(h.substitute)))
	mux.Handle("POST /v1/partner/orders/{id}/lines/{line}/weight", p(http.HandlerFunc(h.weigh)))
	mux.Handle("POST /v1/partner/returns/{id}/review", p(http.HandlerFunc(h.reviewReturn)))
	mux.Handle("POST /v1/partner/returns/{id}/inspect", p(http.HandlerFunc(h.inspectReturn)))
	mux.Handle("GET /v1/partner/returns/{id}/handover-code", p(http.HandlerFunc(h.returnHandoverCode)))
	mux.Handle("GET /v1/partner/returns", p(http.HandlerFunc(h.storeReturns)))
	mux.Handle("GET /v1/partner/returns/{id}/photo", p(http.HandlerFunc(h.returnPhoto)))

	support := perms.AdminRoute(h.Tokens, perms.AdminSupportAct)
	read := perms.AdminRoute(h.Tokens, perms.AdminReadOnly)
	mux.Handle("GET /v1/admin/orders", read(http.HandlerFunc(h.adminList)))
	mux.Handle("GET /v1/admin/orders/{id}", read(http.HandlerFunc(h.adminOrder)))
	mux.Handle("POST /v1/admin/orders/{id}/cancel", support(http.HandlerFunc(h.adminCancel)))
	mux.Handle("POST /v1/admin/returns/{id}/decide", support(http.HandlerFunc(h.adminDecideReturn)))
	mux.Handle("GET /v1/admin/returns", read(http.HandlerFunc(h.adminReturns)))

	promo.SetOrderCounter(func(ctx context.Context, q db.Querier, userID string) (int, error) {
		var n int
		err := q.QueryRow(ctx, `SELECT count(*) FROM orders WHERE user_id::text = $1 AND status <> 'cancelled'`, userID).Scan(&n)
		return n, err
	})
}

// RegisterJobs adds the order timers to the worker.
func (h *HTTP) RegisterJobs(w *jobs.Worker) []jobs.Periodic {
	w.Handle("orders.expire_unpaid", func(ctx context.Context, _ json.RawMessage) error { _, err := h.Orders.ExpireUnpaid(ctx); return err })
	w.Handle("orders.expire_unaccepted", func(ctx context.Context, _ json.RawMessage) error {
		if _, err := h.Orders.NudgeUnaccepted(ctx); err != nil {
			return err
		}
		if _, err := h.Orders.ExpireUnaccepted(ctx); err != nil {
			return err
		}
		_, err := h.Orders.AlertMissedStores(ctx)
		return err
	})
	w.Handle("orders.expire_substitutions", func(ctx context.Context, _ json.RawMessage) error {
		_, err := h.Orders.ExpireSubstitutions(ctx)
		return err
	})
	w.Handle(JobWeightCredit, h.Orders.handleWeightCredit)
	w.Handle(JobWeightSweep, func(ctx context.Context, _ json.RawMessage) error {
		_, err := h.Orders.SweepWeightCredits(ctx)
		return err
	})
	return []jobs.Periodic{{Kind: "orders.expire_unpaid", Every: time.Minute}, {Kind: "orders.expire_unaccepted", Every: time.Minute},
		{Kind: "orders.expire_substitutions", Every: time.Minute}, {Kind: JobWeightSweep, Every: 10 * time.Minute}}
}

// phoneOf returns a customer's phone ("" when not found).
func (h *HTTP) phoneOf(ctx context.Context, userID string) string {
	var phone *string
	_ = h.Orders.Pool.QueryRow(ctx, `SELECT phone FROM users WHERE id::text = $1 AND deleted_at IS NULL`, userID).Scan(&phone)
	if phone == nil {
		return ""
	}
	return *phone
}

// quote prices a basket for one store without saving anything.
func (h *HTTP) quote(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var req QuoteRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	b, err := h.Orders.build(r.Context(), h.Orders.Pool, p.ID, h.phoneOf(r.Context(), p.ID), req)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, b)
}

// place creates an order. The Idempotency-Key header is required: a retried request returns the
// first answer instead of placing a second order.
func (h *HTTP) place(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	key, err := httpx.RequireIdempotencyKey(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var req PlaceRequest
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
	var changed errPriceChanged
	saved, err := idem.Do(r.Context(), h.Orders.Pool, "customer:"+p.ID+":place_order", key, hash, func(tx pgx.Tx) (idem.Result, error) {
		out, err := h.Orders.place(r.Context(), tx, p.ID, phone, req)
		if err != nil {
			return idem.Result{}, err
		}
		return idem.Result{Status: http.StatusCreated, Body: out}, nil
	})
	if errors.As(err, &changed) {
		httpx.WriteJSON(w, http.StatusConflict, map[string]any{"error": map[string]string{"code": "price_changed",
			"message": "The price changed since you last saw it. Please check the new bill."}, "quote": changed.built})
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if saved.Replayed {
		w.Header().Set("Idempotent-Replay", "true")
	}
	w.WriteHeader(saved.Status)
	_, _ = w.Write(saved.Body)
}

// orderSummary is one order in a list.
type orderSummary struct {
	ID            string    `json:"id"`
	Code          string    `json:"code"`
	Kind          string    `json:"kind"`
	StoreName     string    `json:"store_name"`
	Status        string    `json:"status"`
	PaymentStatus string    `json:"payment_status"`
	TotalPaise    int64     `json:"total_paise"`
	CreatedAt     time.Time `json:"created_at"`
	// Items names the first items, so the app can search orders by item name.
	Items string `json:"items"`
}

// myOrders lists the caller's orders, newest first.
func (h *HTTP) myOrders(w http.ResponseWriter, r *http.Request) {
	rows, err := h.Orders.Pool.Query(r.Context(), `SELECT o.id::text, o.code, o.kind, coalesce(s.name, 'HyperLocall Parcel'), o.status, o.payment_status, o.total_paise, o.created_at,
			coalesce((SELECT left(string_agg(i.name, ', ' ORDER BY i.line_no), 300) FROM order_items i WHERE i.order_id = o.id), '')
		FROM orders o LEFT JOIN stores s ON s.id = o.store_id WHERE o.user_id = $1 ORDER BY o.created_at DESC LIMIT 50`, auth.MustPrincipal(r).ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (orderSummary, error) {
		var o orderSummary
		return o, row.Scan(&o.ID, &o.Code, &o.Kind, &o.StoreName, &o.Status, &o.PaymentStatus, &o.TotalPaise, &o.CreatedAt, &o.Items)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"orders": list})
}

// detail reads an order with its lines, history and open substitutions. who decides what is shown:
// the delivery code only to the customer, the pickup code only to the store.
func (h *HTTP) detail(ctx context.Context, orderID, who string) (map[string]any, *Order, error) {
	o, err := lockOrder(ctx, h.Orders.Pool, orderID)
	if err != nil {
		return nil, nil, err
	}
	var address, quote json.RawMessage
	var windowStart, windowEnd time.Time
	var storeName, seller, cancelStage, cancelledBy, rxStatus string
	var charge int64
	if err := h.Orders.Pool.QueryRow(ctx, `SELECT o.address, o.quote, o.window_start, o.window_end, coalesce(s.name, ''),
		coalesce(CASE WHEN p.legal_name <> '' THEN p.legal_name ELSE p.display_name END, ''), o.cancel_stage, o.cancelled_by, o.cancel_charge_paise,
		o.prescription_status
		FROM orders o LEFT JOIN stores s ON s.id = o.store_id LEFT JOIN partners p ON p.id = s.partner_id WHERE o.id = $1`, o.ID).
		Scan(&address, &quote, &windowStart, &windowEnd, &storeName, &seller, &cancelStage, &cancelledBy, &charge, &rxStatus); err != nil {
		return nil, nil, err
	}
	if o.StoreID == "" {
		// A parcel is sold by the platform itself: the platform is the seller shown (E-Commerce Rules).
		storeName, seller = "HyperLocall Parcel", h.Orders.Settings.Text("platform.legal_name")
	}
	// exchangeable marks a line another size of which can be asked for (RequestExchange checks again).
	rows, err := h.Orders.Pool.Query(ctx, `SELECT i.line_no, i.name, i.unit_label, i.qty, i.unit_paise, i.line_paise, i.status, i.substitution_pref,
		coalesce(i.product_id::text, ''), i.return_condition = 'size_or_defect' AND coalesce(p.style_group, '') <> '',
		coalesce(p.sold_loose, false), coalesce(p.weight_g, 0), coalesce(i.weighed_g, 0), coalesce(p.gtin, '')
		FROM order_items i LEFT JOIN products p ON p.id = i.product_id WHERE i.order_id = $1 ORDER BY i.line_no`, o.ID)
	if err != nil {
		return nil, nil, err
	}
	lines, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var n, qty int
		var name, unit, status, pref, productID, gtin string
		var unitP, lineP int64
		var exchangeable, loose bool
		var weightG, weighedG int
		err := row.Scan(&n, &name, &unit, &qty, &unitP, &lineP, &status, &pref, &productID, &exchangeable, &loose, &weightG, &weighedG, &gtin)
		return map[string]any{"line_no": n, "name": name, "unit": unit, "qty": qty, "unit_paise": unitP, "line_paise": lineP, "status": status,
			"substitution_pref": pref, "product_id": productID, "exchangeable": exchangeable,
			// sold_loose lines are weighed when packed (weight_g is the ordered weight; weighed_g once weighed).
			"sold_loose": loose, "weight_g": weightG, "weighed_g": weighedG,
			// barcode lets the shop tick a line by scanning it while packing ("" when the product has none).
			"barcode": gtin}, err
	})
	if err != nil {
		return nil, nil, err
	}
	srows, err := h.Orders.Pool.Query(ctx, `SELECT id::text, line_no, new_name, new_qty, new_unit_paise, expires_at FROM substitutions
		WHERE order_id = $1 AND status = 'proposed'`, o.ID)
	if err != nil {
		return nil, nil, err
	}
	subs, err := pgx.CollectRows(srows, func(row pgx.CollectableRow) (map[string]any, error) {
		var id, name string
		var line, qty int
		var unit int64
		var exp time.Time
		err := row.Scan(&id, &line, &name, &qty, &unit, &exp)
		return map[string]any{"id": id, "line_no": line, "name": name, "qty": qty, "unit_paise": unit, "answer_by": exp}, err
	})
	if err != nil {
		return nil, nil, err
	}
	erows, err := h.Orders.Pool.Query(ctx, `SELECT to_status, note, created_at FROM order_events WHERE order_id = $1 ORDER BY id`, o.ID)
	if err != nil {
		return nil, nil, err
	}
	history, err := pgx.CollectRows(erows, func(row pgx.CollectableRow) (map[string]any, error) {
		var to, note string
		var at time.Time
		err := row.Scan(&to, &note, &at)
		return map[string]any{"status": to, "note": note, "at": at}, err
	})
	if err != nil {
		return nil, nil, err
	}
	out := map[string]any{"id": o.ID, "code": o.Code, "kind": o.Kind, "status": o.Status, "payment_method": o.PaymentMethod, "payment_status": o.PaymentStatus,
		"tier": o.Tier, "window_start": windowStart, "window_end": windowEnd, "total_paise": o.TotalPaise, "paid_paise": o.PaidPaise,
		"refund_due_paise": o.RefundDuePaise, "bill": quote, "lines": lines, "substitutions": subs, "history": history,
		"store_name": storeName, "seller_name": seller, "pro_only": o.ProOnly, "cancel_stage": cancelStage, "cancelled_by": cancelledBy,
		"cancel_charge_paise": charge, "store_id": o.StoreID,
		// prescription_status is "" (none needed), pending (the pharmacist is checking), approved or rejected.
		"prescription_status": rxStatus}
	// fulfilment ("delivery" or "pickup") and when items were last added (the shop's "Items added" banner).
	var fulfilment, preference string
	var itemsAdded, acceptBy *time.Time
	var bags []string
	if err := h.Orders.Pool.QueryRow(ctx, `SELECT coalesce(fulfilment, 'delivery'), items_added_at, accept_by, delivery_preference, bag_qrs FROM orders WHERE id = $1`, o.ID).
		Scan(&fulfilment, &itemsAdded, &acceptBy, &preference, &bags); err != nil {
		return nil, nil, err
	}
	// delivery_preference: HAND_TO_ME (the 4-digit code) or LEAVE_AT_DOOR (a photo). bag_count is how
	// many labelled bags the pilot must scan; only the store sees the labels themselves.
	out["delivery_preference"], out["bag_count"] = preference, len(bags)
	if who == "store" {
		out["bag_qrs"] = bags
	}
	// accept_by: until when a placed order may be accepted (the shop's ring counts down to it).
	out["fulfilment"], out["items_added_at"], out["accept_by"] = fulfilment, itemsAdded, acceptBy
	switch who {
	case "customer":
		out["address"] = address
		open := o.Status != "cancelled" && o.Status != "delivered" && o.Status != "rated" && o.Status != "settled"
		if code, err := h.Orders.Box.Open(o.DeliverySealed); err == nil && open {
			switch o.Kind {
			case KindBooking, KindScrap:
				// The customer gives this code to the professional to start the job at the door.
				if o.Status != "started" {
					out["start_code"] = code
				}
			default:
				out["delivery_code"] = code
			}
		}
		// Direct pilot pay (T46): what the customer pays the pilot at the door, and — only while the
		// order is on its way — the pilot's own UPI ID to pay it to.
		var direct bool
		var atDoor int64
		var pilotVPA string
		if err := h.Orders.Pool.QueryRow(ctx, `SELECT o.direct_pilot_pay, o.pilot_at_door_paise, coalesce(p.collect_vpa, '')
			FROM orders o LEFT JOIN pilots p ON p.user_id = o.pilot_id WHERE o.id = $1`, o.ID).Scan(&direct, &atDoor, &pilotVPA); err != nil {
			return nil, nil, err
		}
		out["direct_pilot_pay"], out["pilot_at_door_paise"] = direct, atDoor
		if direct && open && o.PilotID != nil && pilotVPA != "" {
			out["pilot_upi_id"] = pilotVPA
		}
		// A parcel's sender hands it over with this code.
		if o.Kind == KindParcel && o.PickupSealed != "" && (o.Status == "payment_pending" || o.Status == "placed" || o.Status == "accepted" || o.Status == "ready") {
			if code, err := h.Orders.Box.Open(o.PickupSealed); err == nil {
				out["pickup_code"] = code
			}
		}
	case "store":
		if o.PickupSealed != "" && o.Status == "ready" {
			if code, err := h.Orders.Box.Open(o.PickupSealed); err == nil {
				out["pickup_code"] = code
			}
		}
		// A refused order on its way back: the store gives the pilot this code for the goods.
		if o.Status == "returned_to_store" {
			var sealed string
			var back bool
			if err := h.Orders.Pool.QueryRow(ctx, `SELECT return_code_sealed, EXISTS (SELECT 1 FROM order_events e WHERE e.order_id = orders.id
				AND e.note = 'goods back at the store') FROM orders WHERE id = $1`, o.ID).Scan(&sealed, &back); err != nil {
				return nil, nil, err
			}
			if sealed != "" && !back {
				if code, err := h.Orders.Box.Open(sealed); err == nil {
					out["return_code"] = code
				}
			}
		}
		// UPI paid to the store's own ID waits for the store to see it in its bank app and confirm
		// (POST /v1/partner/payments/{id}/received). The store gets the payment id, the amount and
		// the UTR the customer typed (if any), so it can match the credit; nothing else is shown.
		pending, err := storePendingPayments(ctx, h.Orders.Pool, o.ID, o.StoreID)
		if err != nil {
			return nil, nil, err
		}
		out["pending_payments"] = pending
	case "admin":
		out["address"] = address
	}
	return out, o, nil
}

// myOrder returns one of the caller's orders (another person's order is "not found").
func (h *HTTP) myOrder(w http.ResponseWriter, r *http.Request) {
	out, o, err := h.detail(r.Context(), r.PathValue("id"), "customer")
	if err == nil && o.UserID != auth.MustPrincipal(r).ID {
		err = httpx.NotFound("Order not found.")
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"order": out})
}

// cancelPreview shows exactly what cancelling now would cost, before the customer confirms.
func (h *HTTP) cancelPreview(w http.ResponseWriter, r *http.Request) {
	o, err := lockOrder(r.Context(), h.Orders.Pool, r.PathValue("id"))
	if err == nil && o.UserID != auth.MustPrincipal(r).ID {
		err = httpx.NotFound("Order not found.")
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	t, err := h.Orders.terms(r.Context(), h.Orders.Pool, o, CauseCustomer, false)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"terms": t})
}

// cancel cancels the caller's order on the terms shown in the preview.
func (h *HTTP) cancel(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var req struct {
		Reason string `json:"reason"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var t Terms
	err := db.WithTx(r.Context(), h.Orders.Pool, func(tx pgx.Tx) error {
		o, err := lockOrder(r.Context(), tx, r.PathValue("id"))
		if err != nil {
			return err
		}
		if o.UserID != p.ID {
			return httpx.NotFound("Order not found.")
		}
		t, err = h.Orders.Cancel(r.Context(), tx, o.ID, CauseCustomer, "customer", p.ID, req.Reason, false)
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"cancelled": true, "terms": t})
}

// answerSubstitution accepts or rejects a proposed substitution. Body: {"accept": true}.
func (h *HTTP) answerSubstitution(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Accept bool `json:"accept"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	err := db.WithTx(r.Context(), h.Orders.Pool, func(tx pgx.Tx) error {
		return h.Orders.DecideSubstitution(r.Context(), tx, auth.MustPrincipal(r).ID, r.PathValue("id"), r.PathValue("sid"), req.Accept)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// requestReturn opens a return. Body: reason, note, lines, photo_ids.
func (h *HTTP) requestReturn(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Reason   string       `json:"reason"`
		Note     string       `json:"note"`
		Lines    []ReturnLine `json:"lines"`
		PhotoIDs []string     `json:"photo_ids"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var id, code string
	err := db.WithTx(r.Context(), h.Orders.Pool, func(tx pgx.Tx) error {
		var err error
		id, code, err = h.Orders.RequestReturn(r.Context(), tx, auth.MustPrincipal(r).ID, r.PathValue("id"), req.Reason, req.Note, req.Lines, req.PhotoIDs)
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"return_id": id, "pickup_code": code})
}

// review rates the store or the pilot. Body: {"target":"store","rating":5,"body":"..."}.
func (h *HTTP) review(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Target string `json:"target"`
		Rating int    `json:"rating"`
		Body   string `json:"body"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	err := db.WithTx(r.Context(), h.Orders.Pool, func(tx pgx.Tx) error {
		return h.Orders.Review(r.Context(), tx, auth.MustPrincipal(r).ID, r.PathValue("id"), req.Target, req.Rating, req.Body)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

// storeOrder is one order as the store sees it (lines to pack, codes the store may show). Only the
// store that owns the order may read it; anyone else gets "not found", so ids cannot be probed.
func (h *HTTP) storeOrder(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	if err := perms.RequireStoreRole(p, perms.StoreRoles...); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, o, err := h.detail(r.Context(), r.PathValue("id"), "store")
	if err == nil && o.StoreID != p.StoreID {
		err = httpx.NotFound("Order not found.")
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"order": out})
}

// board lists the current store's orders by status (?status= optional).
func (h *HTTP) board(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	if err := perms.RequireStoreRole(p, perms.StoreRoles...); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	rows, err := h.Orders.Pool.Query(r.Context(), `SELECT o.id::text, o.code, o.kind, s.name, o.status, o.payment_status, o.total_paise, o.created_at
		FROM orders o JOIN stores s ON s.id = o.store_id WHERE o.store_id::text = $1 AND o.kind = 'goods' AND ($2 = '' OR o.status = $2)
		ORDER BY o.created_at DESC LIMIT 200`, p.StoreID, r.URL.Query().Get("status"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (orderSummary, error) {
		var o orderSummary
		return o, row.Scan(&o.ID, &o.Code, &o.Kind, &o.StoreName, &o.Status, &o.PaymentStatus, &o.TotalPaise, &o.CreatedAt)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"orders": list})
}

// storeAction runs one store action in a transaction and answers with the order.
// wrong, when given and set by act, answers 401 after the commit (a wrong code's try is kept).
func (h *HTTP) storeAction(w http.ResponseWriter, r *http.Request, act func(tx pgx.Tx, p auth.Principal) error, wrong ...*bool) {
	p := auth.MustPrincipal(r)
	if err := db.WithTx(r.Context(), h.Orders.Pool, func(tx pgx.Tx) error { return act(tx, p) }); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if len(wrong) > 0 && *wrong[0] {
		httpx.WriteError(w, r, httpx.Unauthorized("That code is not right."))
		return
	}
	out, o, err := h.detail(r.Context(), r.PathValue("id"), "store")
	if err == nil && o.StoreID != p.StoreID {
		err = httpx.NotFound("Order not found.")
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"order": out})
}

// accept is the store taking the order.
func (h *HTTP) accept(w http.ResponseWriter, r *http.Request) {
	h.storeAction(w, r, func(tx pgx.Tx, p auth.Principal) error { return h.Orders.Accept(r.Context(), tx, p, r.PathValue("id")) })
}

// packing marks packing started.
func (h *HTTP) packing(w http.ResponseWriter, r *http.Request) {
	h.storeAction(w, r, func(tx pgx.Tx, p auth.Principal) error {
		return h.Orders.StartPacking(r.Context(), tx, p, r.PathValue("id"))
	})
}

// ready marks the order packed (the answer carries the pickup code to give the pilot).
// Body: {"bag_qrs":["HLB-0001",...]}, the label of every bag packed (1 to 20; required for orders a
// pilot carries, optional for store pickup).
func (h *HTTP) ready(w http.ResponseWriter, r *http.Request) {
	var req ReadyIn
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.storeAction(w, r, func(tx pgx.Tx, p auth.Principal) error {
		_, err := h.Orders.Ready(r.Context(), tx, p, r.PathValue("id"), req.BagQRs)
		return err
	})
}

// ReadyIn is the body of POST /v1/partner/orders/{id}/ready.
type ReadyIn struct {
	BagQRs []string `json:"bag_qrs"`
}

// pickedUp ends a store-pickup order with the customer's code (G9).
func (h *HTTP) pickedUp(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code string `json:"code"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	// A wrong code still commits (the counted try is kept) and is answered with 401.
	wrong := false
	h.storeAction(w, r, func(tx pgx.Tx, p auth.Principal) error {
		err := h.Orders.PickedUpAtStore(r.Context(), tx, p, r.PathValue("id"), req.Code)
		if IsWrongCode(err) {
			wrong = true
			return nil
		}
		return err
	}, &wrong)
}

// reject is the store refusing the order (full refund; the cause is the store).
func (h *HTTP) reject(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Reason string `json:"reason"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.storeAction(w, r, func(tx pgx.Tx, p auth.Principal) error {
		if err := perms.RequireStoreRole(p, perms.RoleOwner, perms.RoleManager, perms.RoleStaff); err != nil {
			return err
		}
		if _, err := storeOrder(r.Context(), tx, p, r.PathValue("id")); err != nil {
			return err
		}
		_, err := h.Orders.Cancel(r.Context(), tx, r.PathValue("id"), CauseStore, "partner", p.ID, req.Reason, false)
		return err
	})
}

// lineNo reads the {line} path value.
func lineNo(r *http.Request) (int, error) {
	n, err := strconv.Atoi(r.PathValue("line"))
	if err != nil || n < 1 {
		return 0, httpx.NotFound("No such line.")
	}
	return n, nil
}

// outOfStock removes a line the store cannot supply.
func (h *HTTP) outOfStock(w http.ResponseWriter, r *http.Request) {
	n, err := lineNo(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.storeAction(w, r, func(tx pgx.Tx, p auth.Principal) error {
		return h.Orders.MarkOutOfStock(r.Context(), tx, p, r.PathValue("id"), n)
	})
}

// weigh records the packed weight of a loose item. Body: {"weighed_g":950}.
func (h *HTTP) weigh(w http.ResponseWriter, r *http.Request) {
	n, err := lineNo(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var req struct {
		WeighedG int `json:"weighed_g"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.storeAction(w, r, func(tx pgx.Tx, p auth.Principal) error {
		return h.Orders.WeighLine(r.Context(), tx, p, r.PathValue("id"), n, req.WeighedG)
	})
}

// substitute proposes a replacement. Body: {"offer_id":"...","qty":1}.
func (h *HTTP) substitute(w http.ResponseWriter, r *http.Request) {
	n, err := lineNo(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var req struct {
		OfferID string `json:"offer_id"`
		Qty     int    `json:"qty"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.storeAction(w, r, func(tx pgx.Tx, p auth.Principal) error {
		return h.Orders.ProposeSubstitution(r.Context(), tx, p, r.PathValue("id"), n, req.OfferID, req.Qty)
	})
}

// decisionBody is a yes/no with a note.
type decisionBody struct {
	Approve bool   `json:"approve"`
	Note    string `json:"note"`
}

// reviewReturn is the store's manager deciding on a large return.
func (h *HTTP) reviewReturn(w http.ResponseWriter, r *http.Request) {
	var req decisionBody
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	err := db.WithTx(r.Context(), h.Orders.Pool, func(tx pgx.Tx) error {
		return h.Orders.ReviewReturn(r.Context(), tx, auth.MustPrincipal(r), r.PathValue("id"), req.Approve, req.Note)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// inspectReturn is the store accepting or disputing a returned item.
func (h *HTTP) inspectReturn(w http.ResponseWriter, r *http.Request) {
	var req decisionBody
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var refund int64
	err := db.WithTx(r.Context(), h.Orders.Pool, func(tx pgx.Tx) error {
		var err error
		refund, err = h.Orders.InspectReturn(r.Context(), tx, auth.MustPrincipal(r), r.PathValue("id"), req.Approve, req.Note)
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"refund_paise": refund})
}

// adminList lists orders for the console (?status=).
func (h *HTTP) adminList(w http.ResponseWriter, r *http.Request) {
	rows, err := h.Orders.Pool.Query(r.Context(), `SELECT o.id::text, o.code, o.kind, coalesce(s.name, 'HyperLocall Parcel'), o.status, o.payment_status, o.total_paise, o.created_at
		FROM orders o LEFT JOIN stores s ON s.id = o.store_id WHERE ($1 = '' OR o.status = $1) ORDER BY o.created_at DESC LIMIT $2`,
		r.URL.Query().Get("status"), httpx.QueryInt(r, "limit", 100, 1, 500))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (orderSummary, error) {
		var o orderSummary
		return o, row.Scan(&o.ID, &o.Code, &o.Kind, &o.StoreName, &o.Status, &o.PaymentStatus, &o.TotalPaise, &o.CreatedAt)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"orders": list})
}

// adminReturnRow is one return in support's queue.
type adminReturnRow struct {
	ID             string    `json:"id"`
	OrderID        string    `json:"order_id"`
	OrderCode      string    `json:"order_code"`
	StoreName      string    `json:"store_name"`
	Status         string    `json:"status"`
	Reason         string    `json:"reason"`
	Note           string    `json:"note"`
	DecisionNote   string    `json:"decision_note"`
	ItemValuePaise int64     `json:"item_value_paise"`
	RefundPaise    int64     `json:"refund_paise"`
	CustomerFault  bool      `json:"customer_fault"`
	CreatedAt      time.Time `json:"created_at"`
}

// adminReturnStatuses are the queue filters support may ask for.
var adminReturnStatuses = map[string]bool{"needs_review": true, "approved": true, "picked_up": true, "at_store": true, "accepted": true, "disputed": true, "refunded": true, "rejected": true, "cancelled": true}

// adminReturns lists returns for support, the disputed ones by default (?status=, newest first),
// so a store's refusal can be found and decided with POST /v1/admin/returns/{id}/decide.
func (h *HTTP) adminReturns(w http.ResponseWriter, r *http.Request) {
	status := r.URL.Query().Get("status")
	if status == "" {
		status = "disputed"
	}
	if !adminReturnStatuses[status] {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_status", "Unknown return status."))
		return
	}
	rows, err := h.Orders.Pool.Query(r.Context(), `SELECT rt.id::text, o.id::text, o.code, coalesce(s.name, ''), rt.status, rt.reason, rt.note, rt.decision_note,
		rt.item_value_paise, rt.refund_paise, rt.customer_fault, rt.created_at
		FROM returns rt JOIN orders o ON o.id = rt.order_id LEFT JOIN stores s ON s.id = rt.store_id
		WHERE rt.status = $1 ORDER BY rt.created_at DESC LIMIT $2`, status, httpx.QueryInt(r, "limit", 100, 1, 500))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (adminReturnRow, error) {
		var x adminReturnRow
		return x, row.Scan(&x.ID, &x.OrderID, &x.OrderCode, &x.StoreName, &x.Status, &x.Reason, &x.Note, &x.DecisionNote,
			&x.ItemValuePaise, &x.RefundPaise, &x.CustomerFault, &x.CreatedAt)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"returns": list})
}

// adminOrder returns one order with its timeline and money.
func (h *HTTP) adminOrder(w http.ResponseWriter, r *http.Request) {
	out, _, err := h.detail(r.Context(), r.PathValue("id"), "admin")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	// The order's payments, so finance picks the one to confirm instead of typing its id.
	rows, err := h.Orders.Pool.Query(r.Context(), `SELECT id::text, provider, reference, amount_paise, status, coalesce(claimed_utr, ''), created_at
		FROM payments WHERE order_id::text = $1 ORDER BY created_at`, r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	payments, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var id, provider, ref, status, utr string
		var amount int64
		var at time.Time
		if err := row.Scan(&id, &provider, &ref, &amount, &status, &utr, &at); err != nil {
			return nil, err
		}
		return map[string]any{"id": id, "provider": provider, "reference": ref, "amount_paise": amount, "status": status, "claimed_utr": utr, "created_at": at}, nil
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"order": out, "payments": payments})
}

// adminCancel is support cancelling an order: support picks the cause (customer, store, platform),
// the server applies the rule, and a waiver removes the charge. Body: cause, reason, waive.
func (h *HTTP) adminCancel(w http.ResponseWriter, r *http.Request) {
	a := auth.MustPrincipal(r)
	var req struct {
		Cause  string `json:"cause"`
		Reason string `json:"reason"`
		Waive  bool   `json:"waive"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if req.Cause != CauseCustomer && req.Cause != CauseStore && req.Cause != CausePlatform {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_cause", "Cause must be customer, store or platform."))
		return
	}
	if len(req.Reason) < 3 {
		httpx.WriteError(w, r, httpx.Unprocessable("reason_required", "Write the reason."))
		return
	}
	var t Terms
	err := db.WithTx(r.Context(), h.Orders.Pool, func(tx pgx.Tx) error {
		var err error
		if t, err = h.Orders.Cancel(r.Context(), tx, r.PathValue("id"), req.Cause, "admin", a.ID, req.Reason, req.Waive); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, h.Orders.TrustProxy), Action: "cancel_order", Entity: "order",
			EntityID: r.PathValue("id"), Details: map[string]any{"cause": req.Cause, "waive": req.Waive, "reason": req.Reason, "terms": t}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"terms": t})
}

// adminDecideReturn is support's decision on a disputed return. Body: {"approve":true,"note":"..."}.
func (h *HTTP) adminDecideReturn(w http.ResponseWriter, r *http.Request) {
	a := auth.MustPrincipal(r)
	var req decisionBody
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var refund int64
	err := db.WithTx(r.Context(), h.Orders.Pool, func(tx pgx.Tx) error {
		var err error
		if refund, err = h.Orders.DecideDispute(r.Context(), tx, a, r.PathValue("id"), req.Approve, req.Note); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, h.Orders.TrustProxy), Action: "decide_return", Entity: "return",
			EntityID: r.PathValue("id"), Details: map[string]any{"refund": req.Approve, "note": req.Note}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"refund_paise": refund})
}

// init registers the orders' part of the data download, and stops an account being deleted while
// an order is still on its way (the order must finish first).
func init() {
	users.RegisterExporter("orders", func(ctx context.Context, q db.Querier, userID string) (any, error) {
		rows, err := q.Query(ctx, `SELECT o.code, coalesce(s.name, 'HyperLocall Parcel'), o.status, o.total_paise, o.created_at, o.address FROM orders o LEFT JOIN stores s ON s.id = o.store_id
			WHERE o.user_id::text = $1 ORDER BY o.created_at`, userID)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
			var code, store, status string
			var total int64
			var at time.Time
			var address json.RawMessage
			err := row.Scan(&code, &store, &status, &total, &at, &address)
			return map[string]any{"code": code, "store": store, "status": status, "total_paise": total, "placed_at": at, "address": address}, err
		})
	})
	users.RegisterDeletionBlocker(func(ctx context.Context, q db.Querier, userID string) (string, error) {
		var open int
		err := q.QueryRow(ctx, `SELECT count(*) FROM orders WHERE user_id::text = $1 AND status IN ('payment_pending','placed','accepted','packing','ready','started','picked_up','arriving')`,
			userID).Scan(&open)
		if err != nil || open == 0 {
			return "", err
		}
		return "You have an order on its way. You can delete your account once it is delivered or cancelled.", nil
	})
}

// storePendingPayments lists an order's UPI payments to the store's own ID that still wait for the
// store's confirmation (status created or claimed), oldest first.
func storePendingPayments(ctx context.Context, q db.Querier, orderID, storeID string) ([]map[string]any, error) {
	rows, err := q.Query(ctx, `SELECT id::text, provider, amount_paise, coalesce(claimed_utr, ''), status, coalesce(app_result, ''), coalesce(app_txn_id, ''),
		app_result_at FROM payments
		WHERE order_id = $1 AND store_id::text = $2 AND provider IN ('upi_store', 'upi_at_door') AND status IN ('created', 'claimed')
		ORDER BY created_at`, orderID, storeID)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var id, provider, utr, status, appResult, appTxn string
		var amount int64
		var appAt *time.Time
		err := row.Scan(&id, &provider, &amount, &utr, &status, &appResult, &appTxn, &appAt)
		// app_result is what the customer's UPI app said (success, failure, submitted, no_result):
		// a hint for the store, never proof. The store checks its bank app before confirming.
		return map[string]any{"id": id, "method": provider, "amount_paise": amount, "claimed_utr": utr, "status": status,
			"app_result": appResult, "app_txn_id": appTxn, "app_result_at": appAt}, err
	})
	if err != nil {
		return nil, err
	}
	if list == nil {
		list = []map[string]any{}
	}
	return list, nil
}

// returnHandoverCode shows the store the Return OTP to give the pilot bringing a return back.
func (h *HTTP) returnHandoverCode(w http.ResponseWriter, r *http.Request) {
	code, err := h.Orders.ReturnHandoverCode(r.Context(), h.Orders.Pool, auth.MustPrincipal(r), r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"return_code": code})
}
