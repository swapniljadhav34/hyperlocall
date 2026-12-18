package extras

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/notify"
	"hyperlocall/internal/places"
)

// maxAlerts is how many alerts one person may keep.
const maxAlerts = 100

// alertAge is how long an unsent alert lives.
const alertAge = 60 * 24 * time.Hour

// Alert is one back-in-stock or price-drop alert.
type Alert struct {
	ProductID  string    `json:"product_id"`
	Kind       string    `json:"kind"`
	Name       string    `json:"name"`
	PricePaise *int64    `json:"price_paise,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
}

// zoneBest is the zone's best in-stock price of a product (nil when it is out of stock there).
func (s *Service) zoneBest(ctx context.Context, productID string, zoneID int64) (*int64, error) {
	var best *int64
	row := s.Pool.QueryRow(ctx, `SELECT min(o.price_paise) FROM offers o JOIN stores st ON st.id = o.store_id AND st.can_sell
		JOIN stock sk ON sk.offer_id = o.id AND sk.on_hand - sk.held > 0 WHERE o.product_id::text = $1 AND o.is_active AND st.zone_id = $2`, productID, zoneID)
	err := row.Scan(&best)
	return best, err
}

// alertDue says whether an alert should fire now: a stock alert when the product is in stock in its
// zone; a price alert when the zone's best price is below the saved price.
func alertDue(kind string, saved, best *int64) bool {
	if best == nil {
		return false
	}
	if kind == "stock" {
		return true
	}
	return saved != nil && *best < *saved
}

// listAlerts answers GET /v1/me/alerts.
func (s *Service) listAlerts(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Pool.Query(r.Context(), `SELECT a.product_id::text, a.kind, p.name, a.price_paise, a.created_at FROM product_alerts a
		JOIN products p ON p.id = a.product_id WHERE a.user_id::text = $1 AND a.sent_at IS NULL ORDER BY a.created_at DESC`, auth.MustPrincipal(r).ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Alert, error) {
		var a Alert
		return a, row.Scan(&a.ProductID, &a.Kind, &a.Name, &a.PricePaise, &a.CreatedAt)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"alerts": list})
}

// setAlert answers PUT /v1/me/alerts/{product_id}?kind=stock|price[&lat&lng]: the zone is the
// point's (else the default address's); a price alert saves the zone's best price now.
func (s *Service) setAlert(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	userID := auth.MustPrincipal(r).ID
	productID, kind := r.PathValue("product_id"), r.URL.Query().Get("kind")
	if kind != "stock" && kind != "price" {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_kind", "Choose stock or price."))
		return
	}
	if !uuidLike(productID) {
		httpx.WriteError(w, r, httpx.NotFound("Product not found."))
		return
	}
	lat, lng, ok := pointOf(r)
	if !ok {
		if err := s.Pool.QueryRow(ctx, `SELECT ST_Y(location::geometry), ST_X(location::geometry) FROM addresses WHERE user_id::text = $1 AND deleted_at IS NULL
			ORDER BY is_default DESC, created_at DESC LIMIT 1`, userID).Scan(&lat, &lng); err != nil {
			httpx.WriteError(w, r, httpx.Unprocessable("no_place", "Choose your address first."))
			return
		}
	}
	zoneID, _, inZone, err := places.ZoneAt(ctx, s.Pool, lat, lng)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var zone *int64
	var price *int64
	if inZone {
		zone = &zoneID
		if price, err = s.zoneBest(ctx, productID, zoneID); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
	}
	if kind == "price" && price == nil {
		httpx.WriteError(w, r, httpx.Unprocessable("no_price", "This item has no price here right now. Try a stock alert."))
		return
	}
	var n int
	if err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM product_alerts WHERE user_id::text = $1 AND sent_at IS NULL`, userID).Scan(&n); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if n >= maxAlerts {
		httpx.WriteError(w, r, httpx.Unprocessable("too_many_alerts", "You have 100 alerts. Remove some first."))
		return
	}
	if _, err := s.Pool.Exec(ctx, `INSERT INTO product_alerts (user_id, product_id, kind, zone_id, price_paise) VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (user_id, product_id, kind) DO UPDATE SET zone_id = EXCLUDED.zone_id, price_paise = EXCLUDED.price_paise, created_at = now(), sent_at = NULL`,
		userID, productID, kind, zone, price); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// deleteAlert answers DELETE /v1/me/alerts/{product_id}?kind=.
func (s *Service) deleteAlert(w http.ResponseWriter, r *http.Request) {
	_, err := s.Pool.Exec(r.Context(), `DELETE FROM product_alerts WHERE user_id::text = $1 AND product_id::text = $2 AND kind = $3`,
		auth.MustPrincipal(r).ID, r.PathValue("product_id"), r.URL.Query().Get("kind"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// CheckAlerts sends one push for each due alert ("Back in stock: …", "Price drop: … now ₹245"),
// marks it sent, and ends alerts older than 60 days.
func (s *Service) CheckAlerts(ctx context.Context) (int, error) {
	if _, err := s.Pool.Exec(ctx, `DELETE FROM product_alerts WHERE sent_at IS NULL AND created_at < $1`, s.now().Add(-alertAge)); err != nil {
		return 0, err
	}
	rows, err := s.Pool.Query(ctx, `SELECT a.user_id::text, a.product_id::text, a.kind, a.zone_id, a.price_paise, p.name, c.service_key
		FROM product_alerts a JOIN products p ON p.id = a.product_id JOIN categories c ON c.id = p.category_id
		WHERE a.sent_at IS NULL AND a.zone_id IS NOT NULL LIMIT 5000`)
	if err != nil {
		return 0, err
	}
	type due struct {
		user, product, kind, name, service string
		zone                               int64
		saved                              *int64
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (due, error) {
		var d due
		return d, row.Scan(&d.user, &d.product, &d.kind, &d.zone, &d.saved, &d.name, &d.service)
	})
	if err != nil {
		return 0, err
	}
	sent := 0
	for _, a := range list {
		best, err := s.zoneBest(ctx, a.product, a.zone)
		if err != nil {
			return sent, err
		}
		if !alertDue(a.kind, a.saved, best) {
			continue
		}
		title, body := "Back in stock", a.name+" is back. Order before it runs out again."
		if a.kind == "price" {
			title, body = "Price drop", fmt.Sprintf("%s is now %s", a.name, rupees(*best))
		}
		if s.Notify != nil {
			if err := s.Notify.Send(ctx, s.Pool, a.user, "customer", notify.Note{Kind: "product.alert", Title: title, Body: body,
				Data: map[string]string{"screen": "product", "id": a.product}, Collapse: "alert-" + a.product, Service: a.service}); err != nil {
				return sent, err
			}
		}
		if _, err := s.Pool.Exec(ctx, `UPDATE product_alerts SET sent_at = now() WHERE user_id::text = $1 AND product_id::text = $2 AND kind = $3`,
			a.user, a.product, a.kind); err != nil {
			return sent, err
		}
		sent++
	}
	return sent, nil
}

// rupees writes paise as "₹245" or "₹245.50".
func rupees(paise int64) string {
	if paise%100 == 0 {
		return fmt.Sprintf("₹%d", paise/100)
	}
	return fmt.Sprintf("₹%d.%02d", paise/100, paise%100)
}
