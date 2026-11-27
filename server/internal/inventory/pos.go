package inventory

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/perms"
)

// clientSaleIDPattern is the shape of the phone's own id for a sale.
var clientSaleIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}$`)

// posSaleIn is one counter sale sent by the Partner app (now, or later after being offline).
type posSaleIn struct {
	ClientSaleID  string    `json:"client_sale_id"`
	SoldAt        time.Time `json:"sold_at"`
	PaymentMethod string    `json:"payment_method"`
	DiscountBP    int       `json:"discount_bp"`
	WasOffline    bool      `json:"was_offline"`
	// ClientTotalPaise is what the phone showed the customer; the server keeps its own price and
	// reports any difference (prices may have changed while the phone was offline).
	ClientTotalPaise int64 `json:"client_total_paise"`
	Lines            []struct {
		OfferID string `json:"offer_id"`
		Qty     int    `json:"qty"`
	} `json:"lines"`
}

// posSaleOut is the server's answer for one sale.
type posSaleOut struct {
	ClientSaleID string `json:"client_sale_id"`
	Status       string `json:"status"` // recorded, already_recorded, refused
	SaleID       string `json:"sale_id,omitempty"`
	TotalPaise   int64  `json:"total_paise,omitempty"`
	PriceChanged bool   `json:"price_changed,omitempty"`
	// Shortfall counts items sold at the counter that the system had promised to online orders;
	// the manager sees them on the order board.
	Shortfall int    `json:"shortfall,omitempty"`
	Error     string `json:"error,omitempty"`
}

// posSync records counter sales (one or up to 100 sent together after being offline). Each sale is
// recorded once however many times it is sent (its client id). Prices come from the server.
func (s *Service) posSync(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var req struct {
		Sales []posSaleIn `json:"sales"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := perms.RequireStoreRole(p, perms.RoleOwner, perms.RoleManager, perms.RoleStaff); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if len(req.Sales) < 1 || len(req.Sales) > 100 {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_batch", "Send 1 to 100 sales at a time."))
		return
	}
	limit, err := perms.OfferLimitBP(r.Context(), s.Pool, p)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	results := make([]posSaleOut, 0, len(req.Sales))
	for _, sale := range req.Sales {
		results = append(results, s.recordSale(r.Context(), p, sale, limit))
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"results": results})
}

// recordSale records one counter sale in its own transaction.
func (s *Service) recordSale(ctx context.Context, p auth.Principal, in posSaleIn, discountLimitBP int) posSaleOut {
	out := posSaleOut{ClientSaleID: in.ClientSaleID}
	refuse := func(msg string) posSaleOut { out.Status, out.Error = "refused", msg; return out }
	switch {
	case !clientSaleIDPattern.MatchString(in.ClientSaleID):
		return refuse("bad client_sale_id")
	case in.PaymentMethod != "cash" && in.PaymentMethod != "upi" && in.PaymentMethod != "card":
		return refuse("payment method must be cash, upi or card")
	case len(in.Lines) < 1 || len(in.Lines) > 200:
		return refuse("a sale has 1 to 200 lines")
	case in.DiscountBP < 0 || in.DiscountBP > discountLimitBP:
		return refuse("this discount is more than your role allows")
	case in.SoldAt.IsZero() || in.SoldAt.After(time.Now().Add(5*time.Minute)) || in.SoldAt.Before(time.Now().Add(-30*24*time.Hour)):
		return refuse("sold_at must be within the last 30 days")
	}
	err := db.WithTx(ctx, s.Pool, func(tx pgx.Tx) error {
		var existing string
		err := tx.QueryRow(ctx, `SELECT id::text FROM pos_sales WHERE store_id::text = $1 AND client_sale_id = $2`, p.StoreID, in.ClientSaleID).Scan(&existing)
		if err == nil {
			out.Status, out.SaleID = "already_recorded", existing
			return nil
		}
		if !db.IsNoRows(err) {
			return err
		}
		type priced struct {
			offer string
			qty   int
			unit  int64
		}
		var lines []priced
		var subtotal int64
		seen := map[string]bool{}
		for _, l := range in.Lines {
			if l.Qty < 1 || l.Qty > 10000 || seen[l.OfferID] {
				return httpx.Unprocessable("bad_line", "each line needs a quantity, and each item appears once")
			}
			seen[l.OfferID] = true
			var unit int64
			err := tx.QueryRow(ctx, `SELECT price_paise FROM offers WHERE id::text = $1 AND store_id::text = $2`, l.OfferID, p.StoreID).Scan(&unit)
			if db.IsNoRows(err) {
				return httpx.NotFound("an item is not in this store")
			}
			if err != nil {
				return err
			}
			lines = append(lines, priced{l.OfferID, l.Qty, unit})
			subtotal += unit * int64(l.Qty)
		}
		discount := subtotal * int64(in.DiscountBP) / 10_000
		total := subtotal - discount
		var saleID string
		if err := tx.QueryRow(ctx, `INSERT INTO pos_sales (store_id, client_sale_id, staff_user_id, subtotal_paise, discount_paise, total_paise,
			payment_method, sold_at, was_offline) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING id::text`,
			p.StoreID, in.ClientSaleID, p.ID, subtotal, discount, total, in.PaymentMethod, in.SoldAt, in.WasOffline).Scan(&saleID); err != nil {
			return err
		}
		for _, l := range lines {
			if _, err := tx.Exec(ctx, `INSERT INTO pos_sale_lines (sale_id, offer_id, qty, unit_paise, line_paise) VALUES ($1, $2, $3, $4, $5)`,
				saleID, l.offer, l.qty, l.unit, l.unit*int64(l.qty)); err != nil {
				return err
			}
			// The item has left the shop. Stock promised to online orders is not taken; the gap is reported.
			var take int
			if err := tx.QueryRow(ctx, `INSERT INTO stock (offer_id) VALUES ($1) ON CONFLICT (offer_id) DO UPDATE SET updated_at = now()
				RETURNING least($2, on_hand - held)`, l.offer, l.qty).Scan(&take); err != nil {
				return err
			}
			if take > 0 {
				if _, err := tx.Exec(ctx, `UPDATE stock SET on_hand = on_hand - $2, updated_at = now() WHERE offer_id::text = $1`, l.offer, take); err != nil {
					return err
				}
				if err := takeFromBatches(ctx, tx, l.offer, take, "sale_pos", "pos:"+saleID, "user:"+p.ID); err != nil {
					return err
				}
			}
			out.Shortfall += l.qty - max(take, 0)
		}
		out.Status, out.SaleID, out.TotalPaise = "recorded", saleID, total
		out.PriceChanged = in.ClientTotalPaise != 0 && in.ClientTotalPaise != total
		return RecountStore(ctx, tx, p.StoreID)
	})
	if err != nil {
		var apiErr *httpx.Error
		if errors.As(err, &apiErr) {
			return refuse(apiErr.Message)
		}
		return refuse("could not record this sale; it will be sent again")
	}
	return out
}

// posDay returns one day's counter sales by payment method, for the end-of-day cash tally.
// ?date=YYYY-MM-DD (India time; default today). Owner and manager only.
func (s *Service) posDay(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	if err := perms.RequireManage(p); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	day := r.URL.Query().Get("date")
	if day == "" {
		day = time.Now().In(india).Format("2006-01-02")
	}
	if _, err := time.Parse("2006-01-02", day); err != nil {
		httpx.WriteError(w, r, httpx.BadRequest("bad_date", "Use a date like 2026-11-27."))
		return
	}
	rows, err := s.Pool.Query(r.Context(), `SELECT payment_method, count(*), coalesce(sum(total_paise), 0) FROM pos_sales
		WHERE store_id::text = $1 AND (sold_at AT TIME ZONE 'Asia/Kolkata')::date = $2::date GROUP BY payment_method`, p.StoreID, day)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	totals := map[string]map[string]int64{"cash": {"sales": 0, "total_paise": 0}, "upi": {"sales": 0, "total_paise": 0}, "card": {"sales": 0, "total_paise": 0}}
	for rows.Next() {
		var method string
		var n, sum int64
		if err := rows.Scan(&method, &n, &sum); err != nil {
			rows.Close()
			httpx.WriteError(w, r, err)
			return
		}
		totals[method] = map[string]int64{"sales": n, "total_paise": sum}
	}
	rows.Close()
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"date": day, "by_method": totals})
}

// india is the time zone business days are counted in.
var india = func() *time.Location {
	loc, err := time.LoadLocation("Asia/Kolkata")
	if err != nil {
		return time.FixedZone("IST", 5*3600+1800)
	}
	return loc
}()
