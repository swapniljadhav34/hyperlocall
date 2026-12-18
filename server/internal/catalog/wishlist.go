package catalog

// The customer's wishlist: products saved for later. Strict "off = completely invisible": reading the
// list leaves out every product whose service the customer cannot see here (switched off, testing for
// others, not live in this city), without deleting it, so it comes back if the service does.
// Adding a product of a hidden service answers 404, exactly like an unknown product.

import (
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/listing"
	"hyperlocall/internal/media"
)

// maxWishlist is the most products one customer may save.
const maxWishlist = 200

// wishlistRoutes registers the wishlist endpoints (customers only).
func (s *Service) wishlistRoutes(mux *http.ServeMux) {
	c := s.Tokens.Require([]string{auth.KindCustomer})
	mux.Handle("GET /v1/me/wishlist", c(http.HandlerFunc(s.wishlist)))
	mux.Handle("PUT /v1/me/wishlist/{product_id}", c(http.HandlerFunc(s.wishlistAdd)))
	mux.Handle("DELETE /v1/me/wishlist/{product_id}", c(http.HandlerFunc(s.wishlistRemove)))
}

// WishlistItem is one saved product as the app shows it. BestOffer is the cheapest offer that
// delivers here (nil when no seller nearby has it in stock: the app says so; no fake urgency).
type WishlistItem struct {
	ProductID string   `json:"product_id"`
	Name      string   `json:"name"`
	Brand     string   `json:"brand"`
	UnitLabel string   `json:"unit_label"`
	ImageIDs  []string `json:"image_ids"`
	// Image is the first photo ready to show (see Card.Image).
	Image     *media.View `json:"image,omitempty"`
	SavedAt   time.Time   `json:"saved_at"`
	BestOffer *Offer      `json:"best_offer"`
	Sellers   int         `json:"sellers"`
}

// wishlist lists the saved products visible at ?lat=&lng=, newest first.
func (s *Service) wishlist(w http.ResponseWriter, r *http.Request) {
	at, err := s.locate(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	p := auth.MustPrincipal(r)
	out := []WishlistItem{}
	if len(at.visible) == 0 {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": out})
		return
	}
	rows, err := s.Pool.Query(r.Context(), `SELECT p.id::text, p.name, coalesce(b.name, ''), p.unit_label, p.image_ids, wi.created_at
		FROM wishlist_items wi JOIN products p ON p.id = wi.product_id LEFT JOIN brands b ON b.id = p.brand_id
		JOIN categories c ON c.id = p.category_id
		WHERE wi.user_id::text = $1 AND p.status = 'approved' AND c.is_active AND c.service_key = ANY($2)
		ORDER BY wi.created_at DESC LIMIT $3`, p.ID, at.visible, maxWishlist)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (WishlistItem, error) {
		var it WishlistItem
		return it, row.Scan(&it.ProductID, &it.Name, &it.Brand, &it.UnitLabel, &it.ImageIDs, &it.SavedAt)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if len(out) > 0 {
		ids := make([]string, 0, len(out))
		for _, it := range out {
			ids = append(ids, it.ProductID)
		}
		page, err := s.Cards(r.Context(), at, Query{ProductIDs: ids}, listing.Params{Sort: "position", InStock: true, Limit: maxWishlist})
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		cards := page.Products
		for i := range out {
			if k := slices.IndexFunc(cards, func(c Card) bool { return c.ProductID == out[i].ProductID }); k >= 0 {
				offer := cards[k].Offer
				out[i].BestOffer, out[i].Sellers = &offer, cards[k].Sellers
			}
		}
	}
	if out == nil {
		out = []WishlistItem{}
	}
	if s.Media != nil && len(out) > 0 {
		ids := make([]string, 0, len(out))
		for _, it := range out {
			if len(it.ImageIDs) > 0 {
				ids = append(ids, it.ImageIDs[0])
			}
		}
		views, err := s.Media.Cards(r.Context(), s.Pool, ids)
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		for i := range out {
			if len(out[i].ImageIDs) > 0 {
				out[i].Image = views[out[i].ImageIDs[0]]
			}
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": out})
}

// wishlistAdd saves a product (idempotent). The product must be approved and its service not
// switched off; otherwise it answers 404 like an unknown product.
func (s *Service) wishlistAdd(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	productID := r.PathValue("product_id")
	var serviceKey string
	err := s.Pool.QueryRow(r.Context(), `SELECT c.service_key FROM products p JOIN categories c ON c.id = p.category_id
		WHERE p.id::text = $1 AND p.status = 'approved' AND c.is_active`, productID).Scan(&serviceKey)
	if db.IsNoRows(err) {
		httpx.WriteError(w, r, httpx.NotFound("Product not found."))
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if shown, err := s.Catalog.ShownToCustomerPhone(r.Context(), serviceKey, s.callerPhone(r)); err != nil || !shown {
		httpx.WriteError(w, r, httpx.NotFound("Product not found."))
		return
	}
	err = db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		// One customer's saves are counted under a lock on their row, so two taps cannot pass the cap.
		if _, err := tx.Exec(r.Context(), `SELECT 1 FROM users WHERE id::text = $1 FOR UPDATE`, p.ID); err != nil {
			return err
		}
		var count int
		var exists bool
		if err := tx.QueryRow(r.Context(), `SELECT count(*), coalesce(bool_or(product_id::text = $2), false) FROM wishlist_items WHERE user_id::text = $1`,
			p.ID, productID).Scan(&count, &exists); err != nil {
			return err
		}
		if exists {
			return nil
		}
		if count >= maxWishlist {
			return httpx.Unprocessable("wishlist_full", "Your wishlist is full. Remove something to add more.")
		}
		_, err := tx.Exec(r.Context(), `INSERT INTO wishlist_items (user_id, product_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, p.ID, productID)
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// wishlistRemove takes a product off the list (idempotent).
func (s *Service) wishlistRemove(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	if _, err := s.Pool.Exec(r.Context(), `DELETE FROM wishlist_items WHERE user_id::text = $1 AND product_id::text = $2`, p.ID, r.PathValue("product_id")); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
