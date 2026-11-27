package promo

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/perms"
)

// StoreOffer is a store's own offer.
type StoreOffer struct {
	ID         string    `json:"id"`
	StoreID    string    `json:"store_id"`
	Title      string    `json:"title"`
	Kind       string    `json:"kind"`
	ValueBP    int       `json:"value_bp"`
	ValuePaise int64     `json:"value_paise"`
	ProductIDs []string  `json:"product_ids"`
	FestivalID *int64    `json:"festival_id,omitempty"`
	StartsAt   time.Time `json:"starts_at"`
	EndsAt     time.Time `json:"ends_at"`
	Status     string    `json:"status"`
	StatusNote string    `json:"status_note"`
}

// storeOfferColumns are the columns read into StoreOffer.
const storeOfferColumns = `id, store_id, title, kind, value_bp, value_paise, product_ids::text[], festival_id, starts_at, ends_at, status, status_note`

// scanStoreOffer reads one StoreOffer row.
func scanStoreOffer(row pgx.CollectableRow) (StoreOffer, error) {
	var o StoreOffer
	return o, row.Scan(&o.ID, &o.StoreID, &o.Title, &o.Kind, &o.ValueBP, &o.ValuePaise, &o.ProductIDs, &o.FestivalID, &o.StartsAt, &o.EndsAt, &o.Status, &o.StatusNote)
}

// OfferPrice returns the best price a store's live, approved offers give a product at now, and the
// offer's title ("" when no offer applies). A flat offer never takes a price below ₹1.
func OfferPrice(ctx context.Context, q db.Querier, storeID, productID string, pricePaise int64, now time.Time) (int64, string, error) {
	rows, err := q.Query(ctx, `SELECT `+storeOfferColumns+` FROM store_offers WHERE store_id::text = $1 AND status = 'approved'
		AND starts_at <= $3 AND ends_at > $3 AND (cardinality(product_ids) = 0 OR $2::uuid = ANY(product_ids))`, storeID, productID, now)
	if err != nil {
		return pricePaise, "", err
	}
	offers, err := pgx.CollectRows(rows, scanStoreOffer)
	if err != nil {
		return pricePaise, "", err
	}
	best, title := pricePaise, ""
	for _, o := range offers {
		p := pricePaise
		if o.Kind == "percent" {
			p = pricePaise - pricePaise*int64(o.ValueBP)/10_000
		} else {
			p = pricePaise - o.ValuePaise
		}
		p = max(p, 100)
		if p < best {
			best, title = p, o.Title
		}
	}
	return best, title, nil
}

// createStoreOffer proposes an offer for the caller's store, within the role's cap. It goes live
// after the admin approves it.
func (a *Admin) createStoreOffer(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var in StoreOffer
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var v httpx.Validator
	in.Title = v.Text("title", in.Title, 2, 80)
	v.Check(in.Kind == "percent" || in.Kind == "flat", "kind", "must be percent or flat")
	v.Check(in.Kind != "percent" || in.ValueBP > 0, "value_bp", "enter the discount")
	v.Check(in.Kind != "flat" || in.ValuePaise > 0, "value_paise", "enter the discount")
	v.Check(in.EndsAt.After(in.StartsAt) && in.EndsAt.After(time.Now()) && in.EndsAt.Sub(in.StartsAt) <= 92*24*time.Hour, "ends_at", "an offer runs for up to 3 months, ending in the future")
	v.Check(len(in.ProductIDs) <= 500, "product_ids", "at most 500 products")
	if err := v.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.ProductIDs == nil {
		in.ProductIDs = []string{}
	}
	err := db.WithTx(r.Context(), a.Pool, func(tx pgx.Tx) error {
		if err := perms.Require(r.Context(), tx, p, perms.RunOffers); err != nil {
			return err
		}
		limit, err := perms.OfferLimitBP(r.Context(), tx, p)
		if err != nil {
			return err
		}
		if in.Kind == "percent" && in.ValueBP > limit {
			return httpx.Forbidden("This offer is bigger than you may run here.")
		}
		if in.Kind == "flat" {
			// A flat amount is held to the same cap, measured against the cheapest product it covers.
			if len(in.ProductIDs) == 0 && p.Role != perms.RoleOwner {
				return httpx.Forbidden("Only the owner can run a flat offer on the whole store.")
			}
			if len(in.ProductIDs) > 0 {
				var cheapest int64
				if err := tx.QueryRow(r.Context(), `SELECT coalesce(min(price_paise), 0) FROM offers WHERE store_id::text = $1 AND product_id = ANY($2::uuid[])`,
					p.StoreID, in.ProductIDs).Scan(&cheapest); err != nil {
					return err
				}
				if cheapest == 0 || in.ValuePaise > cheapest*int64(limit)/10_000 {
					return httpx.Forbidden("This offer is bigger than you may run here.")
				}
			}
		}
		// Every product must be sold by this store.
		var foreign int
		if err := tx.QueryRow(r.Context(), `SELECT count(*) FROM unnest($1::uuid[]) pid WHERE NOT EXISTS
			(SELECT 1 FROM offers o WHERE o.product_id = pid AND o.store_id::text = $2)`, in.ProductIDs, p.StoreID).Scan(&foreign); err != nil {
			return httpx.Unprocessable("bad_products", "Choose products your store sells.")
		}
		if foreign > 0 {
			return httpx.Unprocessable("bad_products", "Choose products your store sells.")
		}
		if err := tx.QueryRow(r.Context(), `INSERT INTO store_offers (store_id, title, kind, value_bp, value_paise, product_ids, festival_id, starts_at, ends_at, created_by)
			VALUES ($1, $2, $3, $4, $5, $6::uuid[], $7, $8, $9, $10) RETURNING id::text`,
			p.StoreID, in.Title, in.Kind, in.ValueBP, in.ValuePaise, in.ProductIDs, in.FestivalID, in.StartsAt, in.EndsAt, "user:"+p.ID).Scan(&in.ID); err != nil {
			if db.IsCheckViolation(err) {
				return httpx.Unprocessable("bad_offer", "Check the discount amount.")
			}
			return err
		}
		return nil
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	in.Status, in.StoreID = "pending", p.StoreID
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"offer": in, "note": "HyperLocall will check the offer before it shows."})
}

// myStoreOffers lists the caller's store's offers.
func (a *Admin) myStoreOffers(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	if err := perms.RequireManage(p); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	rows, err := a.Pool.Query(r.Context(), `SELECT `+storeOfferColumns+` FROM store_offers WHERE store_id::text = $1 ORDER BY created_at DESC LIMIT 200`, p.StoreID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, scanStoreOffer)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"offers": list})
}

// stopStoreOffer ends one of the caller's store's offers early (as easy as starting it).
func (a *Admin) stopStoreOffer(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	if err := perms.Require(r.Context(), a.Pool, p, perms.RunOffers); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	tag, err := a.Pool.Exec(r.Context(), `UPDATE store_offers SET status = 'stopped' WHERE id::text = $1 AND store_id::text = $2 AND status IN ('pending','approved')`,
		r.PathValue("id"), p.StoreID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.WriteError(w, r, httpx.NotFound("No such running offer."))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// listStoreOffers lists store offers for review (?status=pending by default).
func (a *Admin) listStoreOffers(w http.ResponseWriter, r *http.Request) {
	status := r.URL.Query().Get("status")
	if status == "" {
		status = "pending"
	}
	rows, err := a.Pool.Query(r.Context(), `SELECT `+storeOfferColumns+` FROM store_offers WHERE status = $1 ORDER BY created_at LIMIT 500`, status)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, scanStoreOffer)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"offers": list})
}

// decideStoreOffer approves or rejects a store's offer. Body: {"decision":"approve"|"reject","note":"..."}.
func (a *Admin) decideStoreOffer(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var in struct {
		Decision string `json:"decision"`
		Note     string `json:"note"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	next := map[string]string{"approve": "approved", "reject": "rejected"}[in.Decision]
	if next == "" || (next == "rejected" && len(strings.TrimSpace(in.Note)) < 3) {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_decision", "Approve, or reject with a reason."))
		return
	}
	err := db.WithTx(r.Context(), a.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(r.Context(), `UPDATE store_offers SET status = $2, status_note = $3, reviewed_by = $4 WHERE id::text = $1 AND status = 'pending'`,
			r.PathValue("id"), next, strings.TrimSpace(in.Note), p.ID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return httpx.NotFound("No such pending offer.")
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: httpx.ClientIP(r, a.TrustProxy), Action: in.Decision, Entity: "store_offer",
			EntityID: r.PathValue("id"), Details: map[string]string{"note": in.Note}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Festival is one festival.
type Festival struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	GreetingEN string `json:"greeting_en"`
	GreetingHI string `json:"greeting_hi"`
	GreetingMR string `json:"greeting_mr"`
	StartsOn   string `json:"starts_on"`
	EndsOn     string `json:"ends_on"`
}

// createFestival adds a festival.
func (a *Admin) createFestival(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var f Festival
	if err := httpx.DecodeJSON(w, r, &f); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var v httpx.Validator
	f.Name = v.Text("name", f.Name, 2, 60)
	f.GreetingEN = v.Text("greeting_en", f.GreetingEN, 0, 120)
	f.GreetingHI = v.Text("greeting_hi", f.GreetingHI, 0, 120)
	f.GreetingMR = v.Text("greeting_mr", f.GreetingMR, 0, 120)
	start, err1 := time.Parse("2006-01-02", f.StartsOn)
	end, err2 := time.Parse("2006-01-02", f.EndsOn)
	v.Check(err1 == nil && err2 == nil && !end.Before(start), "ends_on", "dates like 2026-11-01, ending on or after the start")
	if err := v.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	err := db.WithTx(r.Context(), a.Pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `INSERT INTO festivals (name, greeting_en, greeting_hi, greeting_mr, starts_on, ends_on, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id`, f.Name, f.GreetingEN, f.GreetingHI, f.GreetingMR, f.StartsOn, f.EndsOn, p.ID).Scan(&f.ID); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: httpx.ClientIP(r, a.TrustProxy), Action: "create", Entity: "festival", EntityID: f.Name})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"festival": f})
}

// activeFestivals lists festivals running today (India time) for the apps' greeting and badges.
func (a *Admin) activeFestivals(w http.ResponseWriter, r *http.Request) {
	rows, err := a.Pool.Query(r.Context(), `SELECT id, name, greeting_en, greeting_hi, greeting_mr, to_char(starts_on, 'YYYY-MM-DD'), to_char(ends_on, 'YYYY-MM-DD')
		FROM festivals WHERE is_active AND (now() AT TIME ZONE 'Asia/Kolkata')::date BETWEEN starts_on AND ends_on ORDER BY starts_on`)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Festival, error) {
		var f Festival
		return f, row.Scan(&f.ID, &f.Name, &f.GreetingEN, &f.GreetingHI, &f.GreetingMR, &f.StartsOn, &f.EndsOn)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"festivals": list})
}
