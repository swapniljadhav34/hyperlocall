package orders

// The store's returns list (S7): returns waiting for the manager's review, picked-up items waiting
// to be inspected, and the latest finished ones, with the lines and the customer's photos. The
// photos are read through the store's own route; another store gets 404.

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/perms"
)

// storeReturn is one return as the store sees it.
type storeReturn struct {
	ID             string           `json:"id"`
	OrderID        string           `json:"order_id"`
	OrderCode      string           `json:"order_code"`
	Status         string           `json:"status"`
	Reason         string           `json:"reason"`
	Note           string           `json:"note"`
	PhotoIDs       []string         `json:"photo_ids"`
	CustomerFault  bool             `json:"customer_fault"`
	PickupFeePaise int64            `json:"pickup_fee_paise"`
	ItemValuePaise int64            `json:"item_value_paise"`
	RefundPaise    int64            `json:"refund_paise"`
	CreatedAt      time.Time        `json:"created_at"`
	Lines          []map[string]any `json:"lines"`
}

// storeReturns lists the current store's returns: open ones first, then the last 30 days.
func (h *HTTP) storeReturns(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	if err := perms.RequireStoreRole(p, perms.StoreRoles...); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	rows, err := h.Orders.Pool.Query(r.Context(), `SELECT rt.id::text, rt.order_id::text, o.code, rt.status, rt.reason, rt.note, rt.photo_ids,
		rt.customer_fault, rt.pickup_fee_paise, rt.item_value_paise, rt.refund_paise, rt.created_at
		FROM returns rt JOIN orders o ON o.id = rt.order_id
		WHERE rt.store_id::text = $1 AND (rt.status IN ('needs_review','approved','picked_up','disputed') OR rt.created_at > now() - interval '30 days')
		ORDER BY (rt.status IN ('needs_review','picked_up')) DESC, rt.created_at DESC LIMIT 100`, p.StoreID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (storeReturn, error) {
		var x storeReturn
		return x, row.Scan(&x.ID, &x.OrderID, &x.OrderCode, &x.Status, &x.Reason, &x.Note, &x.PhotoIDs, &x.CustomerFault, &x.PickupFeePaise,
			&x.ItemValuePaise, &x.RefundPaise, &x.CreatedAt)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	for i := range list {
		if list[i].Lines, err = h.returnLines(r.Context(), list[i].ID); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"returns": list})
}

// returnLines are a return's items with their names from the order.
func (h *HTTP) returnLines(ctx context.Context, returnID string) ([]map[string]any, error) {
	rows, err := h.Orders.Pool.Query(ctx, `SELECT ri.line_no, ol.name, ri.qty, ri.serial FROM return_items ri
		JOIN returns rt ON rt.id = ri.return_id JOIN order_items ol ON ol.order_id = rt.order_id AND ol.line_no = ri.line_no
		WHERE ri.return_id::text = $1 ORDER BY ri.line_no`, returnID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var line, qty int
		var name, serial string
		err := row.Scan(&line, &name, &qty, &serial)
		return map[string]any{"line_no": line, "name": name, "qty": qty, "serial": serial}, err
	})
}

// returnPhoto sends one of a return's photos (?photo_id=) to the store the return belongs to.
func (h *HTTP) returnPhoto(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	if err := perms.RequireStoreRole(p, perms.StoreRoles...); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var photos []string
	err := h.Orders.Pool.QueryRow(r.Context(), `SELECT photo_ids FROM returns WHERE id::text = $1 AND store_id::text = $2`,
		r.PathValue("id"), p.StoreID).Scan(&photos)
	photo := r.URL.Query().Get("photo_id")
	if err != nil || h.Orders.ReadPhoto == nil || !slices.Contains(photos, photo) {
		httpx.WriteError(w, r, httpx.NotFound("Photo not found."))
		return
	}
	data, contentType, err := h.Orders.ReadPhoto(r.Context(), photo)
	if err != nil {
		httpx.WriteError(w, r, httpx.NotFound("Photo not found."))
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "private, max-age=300")
	_, _ = w.Write(data)
}
