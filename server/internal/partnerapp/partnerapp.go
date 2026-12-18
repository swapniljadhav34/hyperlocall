// Package partnerapp serves the partner app's final-build screens: festival opt-in (G8), the
// stock-confirm swipe, "people near you looked for…" and the Today screen (G10).
package partnerapp

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/inventory"
	"hyperlocall/internal/jobs"
	"hyperlocall/internal/merch"
	"hyperlocall/internal/notify"
	"hyperlocall/internal/perms"
	"hyperlocall/internal/promo"
	"hyperlocall/internal/settings"
)

// JobHideUnconfirmed hides offers whose stock was not confirmed for stock.hide_unconfirmed_days.
const JobHideUnconfirmed = "stock.hide_unconfirmed"

func init() {
	settings.Register(settings.Def{Key: "stock.hide_unconfirmed_days", Group: "Stock", Kind: settings.KindNumber, Unit: "days", Default: "3", Min: 0, Max: 60,
		Label: "Hide items whose stock is not confirmed for", Help: "A store's best sellers it has not swiped as in stock for this many days are hidden until confirmed, and the store is told. 0 = off."})
}

// Service serves the partner screens.
type Service struct {
	Pool       *pgxpool.Pool
	Tokens     *auth.Tokens
	Settings   *settings.Store
	Promo      *promo.Admin
	Notify     *notify.Engine
	TrustProxy bool
}

// RegisterJobs adds the hide-unconfirmed job.
func (s *Service) RegisterJobs(w *jobs.Worker) []jobs.Periodic {
	w.Handle(JobHideUnconfirmed, func(ctx context.Context, _ json.RawMessage) error { return s.HideUnconfirmed(ctx) })
	return []jobs.Periodic{{Kind: JobHideUnconfirmed, Every: time.Hour}}
}

// Routes registers the partner routes.
func (s *Service) Routes(mux *http.ServeMux) {
	partner := s.Tokens.Require([]string{auth.KindPartner})
	mux.Handle("GET /v1/partner/campaigns", partner(http.HandlerFunc(s.campaigns)))
	mux.Handle("GET /v1/partner/campaigns/{id}/fit", partner(http.HandlerFunc(s.fit)))
	mux.Handle("POST /v1/partner/campaigns/{id}/join", partner(http.HandlerFunc(s.join)))
	mux.Handle("GET /v1/partner/campaigns/{id}/report", partner(http.HandlerFunc(s.report)))
	mux.Handle("GET /v1/partner/stock/confirm", partner(http.HandlerFunc(s.confirmList)))
	mux.Handle("POST /v1/partner/stock/confirm", partner(http.HandlerFunc(s.confirm)))
	mux.Handle("GET /v1/partner/insights/missed", partner(http.HandlerFunc(s.missed)))
	mux.Handle("GET /v1/partner/today", partner(http.HandlerFunc(s.today)))
	mux.Handle("GET /v1/partner/reports/weekly", partner(http.HandlerFunc(s.weekly)))
	s.khataRoutes(mux, partner)
}

// store returns the calling partner's store (any store role).
func store(r *http.Request) (auth.Principal, error) {
	p := auth.MustPrincipal(r)
	return p, perms.RequireStoreRole(p, perms.StoreRoles...)
}

// ---------------------------------------------------------------- festival opt-in (G8)

// Campaign is an open festival a store may join.
type Campaign struct {
	ID       string        `json:"id"`
	Name     string        `json:"name"`
	Slug     string        `json:"slug"`
	Kind     string        `json:"kind"`
	StartsAt time.Time     `json:"starts_at"`
	EndsAt   time.Time     `json:"ends_at"`
	Shelves  []merch.Shelf `json:"shelves"`
	Joined   int           `json:"joined_items"`
}

// openSQL lists approved campaigns with shelves that have not ended and fit the store's city and
// services. $1 = store id.
const openSQL = `SELECT c.id::text, c.name, c.slug, c.kind, c.starts_at, c.ends_at, c.shelves,
		(SELECT count(*) FROM promotions p WHERE p.campaign_id = c.id AND $1::uuid = ANY(p.store_ids) AND p.status NOT IN ('rejected','ended'))::int
	FROM campaigns c JOIN stores st ON st.id = $1::uuid
	WHERE c.status = 'approved' AND c.ends_at > now() AND jsonb_array_length(c.shelves) > 0
	  AND (cardinality(c.city_ids) = 0 OR st.city_id = ANY(c.city_ids))
	  AND (cardinality(c.service_keys) = 0 OR EXISTS (SELECT 1 FROM store_services ss WHERE ss.store_id = st.id AND ss.service_key = ANY(c.service_keys)))`

func scanCampaign(row pgx.CollectableRow) (Campaign, error) {
	var c Campaign
	err := row.Scan(&c.ID, &c.Name, &c.Slug, &c.Kind, &c.StartsAt, &c.EndsAt, &c.Shelves, &c.Joined)
	return c, err
}

func (s *Service) campaigns(w http.ResponseWriter, r *http.Request) {
	p, err := store(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	rows, err := s.Pool.Query(r.Context(), openSQL+` ORDER BY c.starts_at`, p.StoreID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := pgx.CollectRows(rows, scanCampaign)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if out == nil {
		out = []Campaign{}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"campaigns": out})
}

// openCampaign loads one open campaign that fits the store.
func (s *Service) openCampaign(ctx context.Context, storeID, id string) (Campaign, error) {
	rows, err := s.Pool.Query(ctx, openSQL+` AND c.id::text = $2`, storeID, id)
	if err != nil {
		return Campaign{}, err
	}
	c, err := pgx.CollectExactlyOneRow(rows, scanCampaign)
	if db.IsNoRows(err) {
		return c, httpx.NotFound("This festival is not open to your store.")
	}
	return c, err
}

// FitItem is one of the store's products that fits a shelf, with a suggested festival price.
type FitItem struct {
	OfferID        string `json:"offer_id"`
	ProductID      string `json:"product_id"`
	Name           string `json:"name"`
	PricePaise     int64  `json:"price_paise"`
	MRPPaise       int64  `json:"mrp_paise"`
	Stock          int    `json:"stock"`
	SuggestedPaise int64  `json:"suggested_paise"`
}

// SuggestPrice is the festival price at the shelf's minimum discount on MRP, rounded down to a
// rupee, and never above today's price.
func SuggestPrice(mrp, price int64, minDiscountBP int) int64 {
	if mrp <= 0 {
		return price
	}
	s := mrp - (mrp*int64(minDiscountBP)+9_999)/10_000 // round the discount up, so it is never below the minimum
	s -= s % 100
	if s > price-100 {
		s = price - 100 - (price-100)%100
	}
	return max(s, 100)
}

func (s *Service) fit(w http.ResponseWriter, r *http.Request) {
	p, err := store(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	c, err := s.openCampaign(r.Context(), p.StoreID, r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	type shelfFit struct {
		Shelf merch.Shelf `json:"shelf"`
		Items []FitItem   `json:"items"`
	}
	out := make([]shelfFit, 0, len(c.Shelves))
	for _, sh := range c.Shelves {
		rows, err := s.Pool.Query(r.Context(), `SELECT o.id::text, o.product_id::text, pr.name, o.price_paise, o.mrp_paise, coalesce(sk.on_hand - sk.held, 0)
			FROM offers o JOIN products pr ON pr.id = o.product_id LEFT JOIN stock sk ON sk.offer_id = o.id
			WHERE o.store_id::text = $1 AND o.is_active AND coalesce(sk.on_hand - sk.held, 0) >= $2
			  AND (($3::text <> '' AND o.product_id IN (SELECT li.product_id FROM saved_list_items li WHERE li.list_id::text = $3))
			    OR ($3::text = '' AND (cardinality($4::bigint[]) = 0 OR pr.category_id = ANY($4) OR pr.category_id IN (SELECT k.id FROM categories k WHERE k.parent_id = ANY($4)))))
			ORDER BY pr.name LIMIT 200`, p.StoreID, max(sh.StockFloor, 1), sh.ListID, sh.CategoryIDs)
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (FitItem, error) {
			var it FitItem
			err := row.Scan(&it.OfferID, &it.ProductID, &it.Name, &it.PricePaise, &it.MRPPaise, &it.Stock)
			it.SuggestedPaise = SuggestPrice(it.MRPPaise, it.PricePaise, sh.MinDiscountBP)
			return it, err
		})
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		if items == nil {
			items = []FitItem{}
		}
		out = append(out, shelfFit{Shelf: sh, Items: items})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"campaign": c, "shelves": out})
}

func (s *Service) join(w http.ResponseWriter, r *http.Request) {
	p, err := store(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var in struct {
		Shelf  string            `json:"shelf"`
		Items  []promo.JoinItem  `json:"items"`
		Combos []promo.JoinCombo `json:"combos"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if len(in.Items)+len(in.Combos) == 0 || len(in.Items)+len(in.Combos) > 200 {
		httpx.WriteError(w, r, httpx.Unprocessable("nothing_chosen", "Choose 1 to 200 items."))
		return
	}
	c, err := s.openCampaign(r.Context(), p.StoreID, r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	minBP := 0
	for _, sh := range c.Shelves {
		if in.Shelf == "" || sh.Key == in.Shelf {
			if minBP == 0 || sh.MinDiscountBP < minBP {
				minBP = sh.MinDiscountBP
			}
		}
	}
	var ids []string
	err = db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		// Joining a campaign discounts the store's items: the owner approves it by code.
		if err := perms.RequireOwnerConsent(r.Context(), tx, p, perms.ConsentCampaignJoin, c.ID, r.Header.Get(perms.ConsentHeader)); err != nil {
			return err
		}
		var err error
		if ids, err = s.Promo.JoinCampaign(r.Context(), tx, p, c.ID, c.Name, c.StartsAt, c.EndsAt, minBP, in.Items, in.Combos); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "join", Entity: "campaign", EntityID: c.ID,
			After: map[string]any{"promotions": ids, "items": in.Items, "combos": in.Combos}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"promotions": ids, "note": "HyperLocall will check the festival prices before they show."})
}

// report answers GET campaigns/{id}/report: views, adds, orders and revenue of the store's
// festival items during the campaign.
func (s *Service) report(w http.ResponseWriter, r *http.Request) {
	p, err := store(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var out struct {
		Views        int64 `json:"views"`
		Adds         int64 `json:"adds"`
		Orders       int64 `json:"orders"`
		RevenuePaise int64 `json:"revenue_paise"`
		Items        int64 `json:"items"`
	}
	err = s.Pool.QueryRow(r.Context(), `WITH c AS (SELECT id, starts_at, ends_at FROM campaigns WHERE id::text = $2),
		prods AS (SELECT DISTINCT x.id FROM promotions p CROSS JOIN LATERAL unnest(p.product_ids) x(id) JOIN c ON p.campaign_id = c.id
			WHERE $1::uuid = ANY(p.store_ids)),
		st AS (SELECT coalesce(sum(ps.seen), 0) AS seen, coalesce(sum(ps.adds), 0) AS adds FROM product_stats_daily ps, c
			WHERE ps.product_id IN (SELECT id FROM prods) AND ps.day BETWEEN c.starts_at::date AND c.ends_at::date
			  AND ps.zone_id IN (SELECT zone_id FROM stores WHERE id = $1::uuid)),
		od AS (SELECT count(DISTINCT o.id) AS n, coalesce(sum(i.line_paise), 0) AS rev FROM orders o JOIN order_items i ON i.order_id = o.id, c
			WHERE o.store_id = $1::uuid AND i.product_id IN (SELECT id FROM prods) AND o.created_at BETWEEN c.starts_at AND c.ends_at
			  AND o.status IN ('delivered','rated','settled'))
		SELECT st.seen, st.adds, od.n, od.rev, (SELECT count(*) FROM prods) FROM st, od`, p.StoreID, r.PathValue("id")).
		Scan(&out.Views, &out.Adds, &out.Orders, &out.RevenuePaise, &out.Items)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// ---------------------------------------------------------------- stock confirm (G10)

// ConfirmItem is one offer to swipe.
type ConfirmItem struct {
	OfferID    string     `json:"offer_id"`
	Name       string     `json:"name"`
	Unit       string     `json:"unit"`
	Stock      int        `json:"stock"`
	Sold14d    int        `json:"sold_14d"`
	Confirmed  *time.Time `json:"confirmed_at,omitempty"`
	Hidden     bool       `json:"hidden"`
	PricePaise int64      `json:"price_paise"`
}

func (s *Service) confirmList(w http.ResponseWriter, r *http.Request) {
	p, err := store(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	rows, err := s.Pool.Query(r.Context(), `SELECT o.id::text, pr.name, pr.unit_label, coalesce(sk.on_hand - sk.held, 0), coalesce(f.sold_14d, 0), o.confirmed_at,
			o.hidden_unconfirmed, o.price_paise
		FROM offers o JOIN products pr ON pr.id = o.product_id LEFT JOIN stock sk ON sk.offer_id = o.id LEFT JOIN listing_facts f ON f.offer_id = o.id
		WHERE o.store_id::text = $1 AND (o.is_active OR o.hidden_unconfirmed) AND (o.confirmed_at IS NULL OR o.confirmed_at < current_date)
		ORDER BY coalesce(f.sold_14d, 0) DESC, pr.name LIMIT 50`, p.StoreID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (ConfirmItem, error) {
		var it ConfirmItem
		err := row.Scan(&it.OfferID, &it.Name, &it.Unit, &it.Stock, &it.Sold14d, &it.Confirmed, &it.Hidden, &it.PricePaise)
		return it, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if out == nil {
		out = []ConfirmItem{}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": out, "hide_after_days": s.Settings.Int("stock.hide_unconfirmed_days")})
}

// confirm answers POST stock/confirm {have:[offer ids], out:[offer ids]}. "have" marks the stock
// confirmed today (and shows a hidden item again); "out" sets the free stock to 0.
func (s *Service) confirm(w http.ResponseWriter, r *http.Request) {
	p, err := store(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var in struct {
		Have []string `json:"have"`
		Out  []string `json:"out"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if len(in.Have)+len(in.Out) > 200 {
		httpx.WriteError(w, r, httpx.Unprocessable("too_many", "At most 200 items at a time."))
		return
	}
	err = db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if len(in.Have) > 0 {
			if _, err := tx.Exec(r.Context(), `UPDATE offers SET confirmed_at = now(), is_active = is_active OR hidden_unconfirmed, hidden_unconfirmed = false, updated_at = now()
				WHERE store_id::text = $1 AND id::text = ANY($2)`, p.StoreID, in.Have); err != nil {
				return err
			}
		}
		for _, id := range in.Out {
			var free int
			err := tx.QueryRow(r.Context(), `SELECT coalesce(sk.on_hand - sk.held, 0) FROM offers o LEFT JOIN stock sk ON sk.offer_id = o.id
				WHERE o.id::text = $1 AND o.store_id::text = $2`, id, p.StoreID).Scan(&free)
			if db.IsNoRows(err) {
				continue
			}
			if err != nil {
				return err
			}
			if free > 0 {
				if err := inventory.Adjust(r.Context(), tx, id, -free, "count_adjust", "stock-confirm", "user:"+p.ID); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(r.Context(), `UPDATE offers SET confirmed_at = now(), updated_at = now() WHERE id::text = $1`, id); err != nil {
				return err
			}
		}
		if err := inventory.RecountStore(r.Context(), tx, p.StoreID); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "stock_confirm", Entity: "store", EntityID: p.StoreID,
			After: map[string]any{"have": len(in.Have), "out": len(in.Out)}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"have": len(in.Have), "out": len(in.Out)})
}

// HideUnconfirmed hides each store's best sellers not confirmed for the set number of days and
// tells the store.
func (s *Service) HideUnconfirmed(ctx context.Context) error {
	days := s.Settings.Int("stock.hide_unconfirmed_days")
	if days <= 0 {
		return nil
	}
	rows, err := s.Pool.Query(ctx, `UPDATE offers o SET is_active = false, hidden_unconfirmed = true, updated_at = now()
		WHERE o.is_active AND NOT o.hidden_unconfirmed AND coalesce(o.confirmed_at, o.created_at) < now() - make_interval(days => $1::int)
		  AND EXISTS (SELECT 1 FROM listing_facts f WHERE f.offer_id = o.id AND f.sold_14d > 0)
		RETURNING o.store_id::text`, days)
	if err != nil {
		return err
	}
	stores, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	count := map[string]int{}
	for _, st := range stores {
		count[st]++
	}
	for st, n := range count {
		if s.Notify != nil {
			_ = s.Notify.ToStore(ctx, s.Pool, st, []string{perms.RoleOwner, perms.RoleManager}, notify.Note{Kind: "stock.hidden",
				Title: "Some items are hidden", Body: itemsHidden(n), Collapse: "stock-hidden"})
		}
		_ = inventory.RecountStore(ctx, s.Pool, st)
	}
	return nil
}

func itemsHidden(n int) string {
	if n == 1 {
		return "1 item is hidden because its stock was not confirmed. Swipe to confirm it."
	}
	return itoa(n) + " items are hidden because their stock was not confirmed. Swipe to confirm them."
}
