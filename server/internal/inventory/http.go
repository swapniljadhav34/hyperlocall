package inventory

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/perms"
)

// Service serves the Partner app's stock, purchase-order, count and POS routes.
type Service struct {
	// Pool is the database.
	Pool *pgxpool.Pool
	// Tokens checks sign-in.
	Tokens *auth.Tokens
	// TrustProxy makes ClientIP read X-Forwarded-For (behind Caddy only).
	TrustProxy bool
}

// Routes registers the endpoints. Every route works on the caller's current store only.
func (s *Service) Routes(mux *http.ServeMux) {
	p := s.Tokens.Require([]string{auth.KindPartner})
	mux.Handle("GET /v1/partner/stock", p(http.HandlerFunc(s.listStock)))
	mux.Handle("POST /v1/partner/stock/{offer}/adjust", p(http.HandlerFunc(s.adjust)))
	mux.Handle("POST /v1/partner/purchase-orders", p(http.HandlerFunc(s.createPO)))
	mux.Handle("GET /v1/partner/purchase-orders", p(http.HandlerFunc(s.listPOs)))
	mux.Handle("POST /v1/partner/purchase-orders/{id}/send", p(http.HandlerFunc(s.sendPO)))
	mux.Handle("POST /v1/partner/goods-received", p(http.HandlerFunc(s.receive)))
	mux.Handle("POST /v1/partner/stock-counts", p(http.HandlerFunc(s.openCount)))
	mux.Handle("PUT /v1/partner/stock-counts/{id}/lines", p(http.HandlerFunc(s.countLines)))
	mux.Handle("POST /v1/partner/stock-counts/{id}/close", p(http.HandlerFunc(s.closeCount)))
	mux.Handle("POST /v1/partner/pos/sales", p(http.HandlerFunc(s.posSync)))
	mux.Handle("GET /v1/partner/pos/day", p(http.HandlerFunc(s.posDay)))
}

// ownOffer checks an offer belongs to the caller's current store and locks its stock row.
func ownOffer(ctx context.Context, q db.Querier, storeID, offerID string) error {
	var ok bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM offers WHERE id::text = $1 AND store_id::text = $2)`, offerID, storeID).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return httpx.NotFound("This item is not in your store.")
	}
	return nil
}

// StockRow is one item in the stock list.
type StockRow struct {
	OfferID       string  `json:"offer_id"`
	ProductID     string  `json:"product_id"`
	Name          string  `json:"name"`
	Unit          string  `json:"unit"`
	Condition     string  `json:"condition"`
	Grade         string  `json:"grade,omitempty"`
	PricePaise    int64   `json:"price_paise"`
	OnHand        int     `json:"on_hand"`
	Held          int     `json:"held"`
	Free          int     `json:"free"`
	LowStockAt    int     `json:"low_stock_at"`
	NextExpiry    *string `json:"next_expiry,omitempty"`
	ProductStatus string  `json:"product_status"`
	IsActive      bool    `json:"is_active"`
}

// listStock lists the current store's stock. ?filter=low|out|expiring (expiring = within 7 days).
func (s *Service) listStock(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	if err := perms.RequireStoreRole(p, perms.RoleOwner, perms.RoleManager, perms.RoleStaff, perms.RolePacker); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	filter := r.URL.Query().Get("filter")
	rows, err := s.Pool.Query(r.Context(), `SELECT o.id, p.id, p.name, p.unit_label, o.condition, o.grade, o.price_paise,
		coalesce(st.on_hand, 0), coalesce(st.held, 0), o.low_stock_at,
		(SELECT to_char(min(b.expires_on), 'YYYY-MM-DD') FROM batches b WHERE b.offer_id = o.id AND b.qty_left > 0),
		p.status, o.is_active
		FROM offers o JOIN products p ON p.id = o.product_id LEFT JOIN stock st ON st.offer_id = o.id
		WHERE o.store_id::text = $1
		  AND ($2 = '' OR ($2 = 'out' AND coalesce(st.on_hand - st.held, 0) <= 0)
		       OR ($2 = 'low' AND coalesce(st.on_hand - st.held, 0) BETWEEN 1 AND o.low_stock_at)
		       OR ($2 = 'expiring' AND EXISTS (SELECT 1 FROM batches b WHERE b.offer_id = o.id AND b.qty_left > 0 AND b.expires_on <= current_date + 7)))
		ORDER BY p.name LIMIT $3`, p.StoreID, filter, httpx.QueryInt(r, "limit", 200, 1, 1000))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (StockRow, error) {
		var x StockRow
		err := row.Scan(&x.OfferID, &x.ProductID, &x.Name, &x.Unit, &x.Condition, &x.Grade, &x.PricePaise, &x.OnHand, &x.Held,
			&x.LowStockAt, &x.NextExpiry, &x.ProductStatus, &x.IsActive)
		x.Free = x.OnHand - x.Held
		return x, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"stock": list})
}

// adjust records wastage, an expiry write-off or a manual correction. Body: {"delta":-2,"reason":"wastage","note":"..."}.
func (s *Service) adjust(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var req struct {
		Delta  int    `json:"delta"`
		Reason string `json:"reason"`
		Note   string `json:"note"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if req.Reason != "wastage" && req.Reason != "expired" && req.Reason != "manual" && req.Reason != "return" {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_reason", "Reason must be wastage, expired, manual or return."))
		return
	}
	if req.Delta == 0 || req.Delta < -100000 || req.Delta > 100000 || ((req.Reason == "wastage" || req.Reason == "expired") && req.Delta > 0) {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_delta", "Enter how many items to add (+) or remove (−)."))
		return
	}
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if err := perms.Require(r.Context(), tx, p, perms.EditProducts); err != nil {
			return err
		}
		if err := ownOffer(r.Context(), tx, p.StoreID, r.PathValue("offer")); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `INSERT INTO stock (offer_id) VALUES ($1) ON CONFLICT DO NOTHING`, r.PathValue("offer")); err != nil {
			return err
		}
		if err := Adjust(r.Context(), tx, r.PathValue("offer"), req.Delta, req.Reason, truncate(req.Note, 100), "user:"+p.ID); err != nil {
			return err
		}
		return RecountStore(r.Context(), tx, p.StoreID)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// truncate shortens text to at most n characters.
func truncate(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > n {
		r = r[:n]
	}
	return string(r)
}

// poLine is one line of a purchase order or goods receipt.
type poLine struct {
	OfferID   string  `json:"offer_id"`
	Qty       int     `json:"qty"`
	CostPaise int64   `json:"cost_paise"`
	BatchCode string  `json:"batch_code"`
	ExpiresOn *string `json:"expires_on"`
	Expected  int     `json:"expected"`
}

// createPO makes a draft purchase order (owner or manager). Body: supplier, note, lines.
func (s *Service) createPO(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var req struct {
		Supplier string   `json:"supplier"`
		Note     string   `json:"note"`
		Lines    []poLine `json:"lines"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var v httpx.Validator
	supplier := v.Text("supplier", req.Supplier, 1, 120)
	note := v.Text("note", req.Note, 0, 500)
	v.Check(len(req.Lines) >= 1 && len(req.Lines) <= 500, "lines", "add 1 to 500 lines")
	for _, l := range req.Lines {
		v.Check(l.Qty >= 1 && l.Qty <= 1_000_000 && l.CostPaise >= 0, "lines", "each line needs a quantity and a cost")
	}
	if err := v.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var id string
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if err := perms.RequireManage(p); err != nil {
			return err
		}
		if err := tx.QueryRow(r.Context(), `INSERT INTO purchase_orders (store_id, supplier, note, created_by) VALUES ($1, $2, $3, $4) RETURNING id::text`,
			p.StoreID, supplier, note, "user:"+p.ID).Scan(&id); err != nil {
			return err
		}
		for _, l := range req.Lines {
			if err := ownOffer(r.Context(), tx, p.StoreID, l.OfferID); err != nil {
				return err
			}
			if _, err := tx.Exec(r.Context(), `INSERT INTO po_lines (po_id, offer_id, qty, cost_paise) VALUES ($1, $2, $3, $4)`, id, l.OfferID, l.Qty, l.CostPaise); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"purchase_order_id": id})
}

// listPOs lists the current store's purchase orders, newest first.
func (s *Service) listPOs(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	if err := perms.RequireManage(p); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	rows, err := s.Pool.Query(r.Context(), `SELECT po.id, po.supplier, po.status, po.suggested, po.created_at,
		(SELECT count(*) FROM po_lines l WHERE l.po_id = po.id), (SELECT coalesce(sum(qty * cost_paise), 0) FROM po_lines l WHERE l.po_id = po.id)
		FROM purchase_orders po WHERE po.store_id::text = $1 ORDER BY po.created_at DESC LIMIT 100`, p.StoreID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	type po struct {
		ID         string    `json:"id"`
		Supplier   string    `json:"supplier"`
		Status     string    `json:"status"`
		Suggested  bool      `json:"suggested"`
		CreatedAt  time.Time `json:"created_at"`
		Lines      int       `json:"lines"`
		TotalPaise int64     `json:"total_paise"`
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (po, error) {
		var x po
		return x, row.Scan(&x.ID, &x.Supplier, &x.Status, &x.Suggested, &x.CreatedAt, &x.Lines, &x.TotalPaise)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"purchase_orders": list})
}

// sendPO marks a draft purchase order as sent to the supplier.
func (s *Service) sendPO(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	if err := perms.RequireManage(p); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	tag, err := s.Pool.Exec(r.Context(), `UPDATE purchase_orders SET status = 'sent', updated_at = now()
		WHERE id::text = $1 AND store_id::text = $2 AND status = 'draft'`, r.PathValue("id"), p.StoreID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.WriteError(w, r, httpx.NotFound("No such draft purchase order."))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// datePattern is a YYYY-MM-DD date.
var datePattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// receive records goods received, against a purchase order or not. Lines short of what was expected
// open a shortage for follow-up with the supplier. Body: po_id (optional), lines.
func (s *Service) receive(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var req struct {
		POID  string   `json:"po_id"`
		Lines []poLine `json:"lines"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if len(req.Lines) < 1 || len(req.Lines) > 500 {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_lines", "Add 1 to 500 lines."))
		return
	}
	for _, l := range req.Lines {
		if l.Qty < 0 || l.Qty > 1_000_000 || l.Expected < 0 || (l.ExpiresOn != nil && !datePattern.MatchString(*l.ExpiresOn)) || len(l.BatchCode) > 40 {
			httpx.WriteError(w, r, httpx.Unprocessable("bad_line", "Each line needs a received quantity; expiry dates look like 2027-03-31."))
			return
		}
	}
	var grnID string
	shortages := 0
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if err := perms.RequireStoreRole(p, perms.RoleOwner, perms.RoleManager, perms.RoleStaff); err != nil {
			return err
		}
		var po *string
		if req.POID != "" {
			tag, err := tx.Exec(r.Context(), `UPDATE purchase_orders SET status = 'received', updated_at = now()
				WHERE id::text = $1 AND store_id::text = $2 AND status IN ('draft','sent')`, req.POID, p.StoreID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return httpx.NotFound("No such open purchase order.")
			}
			po = &req.POID
		}
		if err := tx.QueryRow(r.Context(), `INSERT INTO grns (store_id, po_id, received_by) VALUES ($1, $2, $3) RETURNING id::text`,
			p.StoreID, po, "user:"+p.ID).Scan(&grnID); err != nil {
			return err
		}
		for _, l := range req.Lines {
			if err := ownOffer(r.Context(), tx, p.StoreID, l.OfferID); err != nil {
				return err
			}
			status := "none"
			if l.Expected > l.Qty {
				status, shortages = "open", shortages+1
			}
			if _, err := tx.Exec(r.Context(), `INSERT INTO grn_lines (grn_id, offer_id, qty_expected, qty_received, batch_code, expires_on, cost_paise, shortage_status)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`, grnID, l.OfferID, l.Expected, l.Qty, l.BatchCode, l.ExpiresOn, l.CostPaise, status); err != nil {
				return err
			}
			if err := Receive(r.Context(), tx, l.OfferID, l.Qty, l.BatchCode, l.ExpiresOn, "grn:"+grnID, "user:"+p.ID); err != nil {
				return err
			}
		}
		return RecountStore(r.Context(), tx, p.StoreID)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"grn_id": grnID, "shortages": shortages})
}

// openCount starts a stock count of the current store.
func (s *Service) openCount(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	if err := perms.RequireStoreRole(p, perms.RoleOwner, perms.RoleManager, perms.RoleStaff, perms.RolePacker); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var id string
	if err := s.Pool.QueryRow(r.Context(), `INSERT INTO stock_counts (store_id, created_by) VALUES ($1, $2) RETURNING id::text`,
		p.StoreID, "user:"+p.ID).Scan(&id); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"count_id": id})
}

// countLines records counted numbers. Body: {"lines":[{"offer_id":"...","counted":12}]}.
func (s *Service) countLines(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var req struct {
		Lines []struct {
			OfferID string `json:"offer_id"`
			Counted int    `json:"counted"`
		} `json:"lines"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if len(req.Lines) > 1000 {
		httpx.WriteError(w, r, httpx.Unprocessable("too_many_lines", "Send at most 1000 lines at a time."))
		return
	}
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		var ok bool
		if err := tx.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM stock_counts WHERE id::text = $1 AND store_id::text = $2 AND status = 'open')`,
			r.PathValue("id"), p.StoreID).Scan(&ok); err != nil {
			return err
		}
		if !ok || p.StoreID == "" {
			return httpx.NotFound("No such open count.")
		}
		for _, l := range req.Lines {
			if l.Counted < 0 || l.Counted > 1_000_000 {
				return httpx.Unprocessable("bad_count", "Counts must be 0 or more.")
			}
			if err := ownOffer(r.Context(), tx, p.StoreID, l.OfferID); err != nil {
				return err
			}
			if _, err := tx.Exec(r.Context(), `INSERT INTO stock_count_lines (count_id, offer_id, counted, system_qty)
				VALUES ($1::uuid, $2::uuid, $3, coalesce((SELECT on_hand FROM stock WHERE offer_id = $2::uuid), 0))
				ON CONFLICT (count_id, offer_id) DO UPDATE SET counted = EXCLUDED.counted`, r.PathValue("id"), l.OfferID, l.Counted); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// closeCount applies a count (owner or manager): each counted number becomes the stock on hand, and
// the difference is recorded as a count adjustment.
func (s *Service) closeCount(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	changed := 0
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if err := perms.RequireManage(p); err != nil {
			return err
		}
		tag, err := tx.Exec(r.Context(), `UPDATE stock_counts SET status = 'closed', closed_at = now() WHERE id::text = $1 AND store_id::text = $2 AND status = 'open'`,
			r.PathValue("id"), p.StoreID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return httpx.NotFound("No such open count.")
		}
		rows, err := tx.Query(r.Context(), `SELECT l.offer_id::text, l.counted - coalesce(s.on_hand, 0) FROM stock_count_lines l
			LEFT JOIN stock s ON s.offer_id = l.offer_id WHERE l.count_id::text = $1`, r.PathValue("id"))
		if err != nil {
			return err
		}
		type diff struct {
			offer string
			delta int
		}
		diffs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (diff, error) {
			var d diff
			return d, row.Scan(&d.offer, &d.delta)
		})
		if err != nil {
			return err
		}
		for _, d := range diffs {
			if d.delta == 0 {
				continue
			}
			if _, err := tx.Exec(r.Context(), `INSERT INTO stock (offer_id) VALUES ($1) ON CONFLICT DO NOTHING`, d.offer); err != nil {
				return err
			}
			if err := Adjust(r.Context(), tx, d.offer, d.delta, "count_adjust", "count:"+r.PathValue("id"), "user:"+p.ID); err != nil {
				return err
			}
			changed++
		}
		if err := RecountStore(r.Context(), tx, p.StoreID); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "close_count", Entity: "store",
			EntityID: p.StoreID, Details: map[string]any{"count_id": r.PathValue("id"), "lines_changed": changed}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"lines_changed": changed})
}
