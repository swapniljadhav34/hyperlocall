package catalog

import (
	"net/http"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/inventory"
)

// adminList lists master products (?status=proposed shows the review queue).
func (s *Service) adminList(w http.ResponseWriter, r *http.Request) {
	status := r.URL.Query().Get("status")
	rows, err := s.Pool.Query(r.Context(), `SELECT `+productColumns+` FROM products p LEFT JOIN brands b ON b.id = p.brand_id
		WHERE ($1 = '' OR p.status = $1) ORDER BY p.updated_at DESC LIMIT $2`, status, httpx.QueryInt(r, "limit", 100, 1, 500))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, scanProduct)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"products": list})
}

// adminCreate adds an approved product to the master catalogue.
func (s *Service) adminCreate(w http.ResponseWriter, r *http.Request) {
	a := auth.MustPrincipal(r)
	var in productInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.CategoryID == nil || in.Name == nil {
		httpx.WriteError(w, r, httpx.Unprocessable("validation_failed", "category_id and name are required."))
		return
	}
	var p Product
	if err := s.apply(r.Context(), in, &p, true); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var id string
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		var err error
		if id, err = saveProduct(r.Context(), tx, p, "approved", "", "admin:"+a.ID); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "create", Entity: "product", EntityID: id})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, _ := loadProduct(r.Context(), s.Pool, id)
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"product": out})
}

// adminUpdate edits a master product, decides on a proposal (status approved / rejected / retired),
// and marks high-value goods (only the admin can; MASTER_PROMPT 5.17).
func (s *Service) adminUpdate(w http.ResponseWriter, r *http.Request) {
	a := auth.MustPrincipal(r)
	var in struct {
		productInput
		Status      *string `json:"status"`
		StatusNote  *string `json:"status_note"`
		IsHighValue *bool   `json:"is_high_value"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.Status != nil && *in.Status != "approved" && *in.Status != "rejected" && *in.Status != "retired" {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_status", "Status must be approved, rejected or retired."))
		return
	}
	var out Product
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		p, err := loadProduct(r.Context(), tx, r.PathValue("id"))
		if err != nil {
			return err
		}
		before := map[string]any{"status": p.Status, "is_high_value": p.IsHighValue, "name": p.Name}
		if err := s.apply(r.Context(), in.productInput, &p, true); err != nil {
			return err
		}
		if _, err := saveProduct(r.Context(), tx, p, "", "", ""); err != nil {
			return err
		}
		if in.Status != nil || in.StatusNote != nil || in.IsHighValue != nil {
			status, note, hv := p.Status, p.StatusNote, p.IsHighValue
			if in.Status != nil {
				status = *in.Status
			}
			if in.StatusNote != nil {
				note = truncate(*in.StatusNote, 300)
			}
			if in.IsHighValue != nil {
				hv = *in.IsHighValue
			}
			if _, err := tx.Exec(r.Context(), `UPDATE products SET status = $2, status_note = $3, is_high_value = $4, updated_at = now() WHERE id::text = $1`,
				p.ID, status, note, hv); err != nil {
				return err
			}
		}
		// Approving, rejecting or retiring changes what stores can sell: count again for each store.
		srows, err := tx.Query(r.Context(), `SELECT DISTINCT store_id::text FROM offers WHERE product_id::text = $1`, p.ID)
		if err != nil {
			return err
		}
		stores, err := pgx.CollectRows(srows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for _, id := range stores {
			if err := inventory.RecountStore(r.Context(), tx, id); err != nil {
				return err
			}
		}
		if out, err = loadProduct(r.Context(), tx, p.ID); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "update", Entity: "product",
			EntityID: p.ID, Before: before, After: map[string]any{"status": out.Status, "is_high_value": out.IsHighValue, "name": out.Name}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"product": out})
}

// adminMissingImages lists approved products that have offers but no picture (the "missing image" report).
func (s *Service) adminMissingImages(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Pool.Query(r.Context(), `SELECT `+productColumns+` FROM products p LEFT JOIN brands b ON b.id = p.brand_id
		WHERE p.status = 'approved' AND cardinality(p.image_ids) = 0 AND EXISTS (SELECT 1 FROM offers o WHERE o.product_id = p.id AND o.is_active)
		ORDER BY p.name LIMIT 500`)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, scanProduct)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"products": list})
}
