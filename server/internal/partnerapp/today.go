package partnerapp

import (
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/httpx"
)

func itoa(n int) string { return strconv.Itoa(n) }

// Missed is a search near the store that found nothing, with the best catalog item to add.
type Missed struct {
	Term          string `json:"term"`
	Searches      int    `json:"searches"`
	ProductID     string `json:"product_id,omitempty"`
	ProductName   string `json:"product_name,omitempty"`
	AlreadyListed bool   `json:"already_listed"`
}

// missed answers GET insights/missed: searches with no results in the store's zone (and zones
// within its delivery radius) over 7 days, matched to the store's categories.
func (s *Service) missed(w http.ResponseWriter, r *http.Request) {
	p, err := store(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	rows, err := s.Pool.Query(r.Context(), `WITH st AS (SELECT id, location, delivery_radius_m, zone_id, city_id FROM stores WHERE id::text = $1),
		zs AS (SELECT z.id FROM zones z, st WHERE z.id = st.zone_id OR (z.city_id = st.city_id AND ST_DWithin(z.area, st.location, st.delivery_radius_m))),
		cats AS (SELECT DISTINCT pr.category_id FROM offers o JOIN products pr ON pr.id = o.product_id WHERE o.store_id = (SELECT id FROM st)),
		terms AS (SELECT term, sum(results_zero)::int AS n FROM search_terms_daily WHERE day > current_date - 7 AND zone_id IN (SELECT id FROM zs)
			AND results_zero > 0 GROUP BY term ORDER BY 2 DESC LIMIT 30)
		SELECT t.term, t.n, coalesce(m.id::text, ''), coalesce(m.name, ''),
			coalesce(EXISTS (SELECT 1 FROM offers o WHERE o.store_id = (SELECT id FROM st) AND o.product_id = m.id), false)
		FROM terms t LEFT JOIN LATERAL (SELECT pr.id, pr.name FROM products pr WHERE pr.status = 'approved'
			AND (pr.category_id IN (SELECT category_id FROM cats) OR NOT EXISTS (SELECT 1 FROM cats))
			AND pr.name % t.term ORDER BY similarity(pr.name, t.term) DESC LIMIT 1) m ON TRUE
		ORDER BY t.n DESC`, p.StoreID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Missed, error) {
		var m Missed
		err := row.Scan(&m.Term, &m.Searches, &m.ProductID, &m.ProductName, &m.AlreadyListed)
		return m, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if out == nil {
		out = []Missed{}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"missed": out})
}

// Today is the partner's first screen.
type Today struct {
	NewOrders      int        `json:"new_orders"`
	SalesUPIPaise  int64      `json:"sales_upi_paise"`
	SalesCashPaise int64      `json:"sales_cash_paise"`
	Orders         int        `json:"orders_today"`
	AvgPackMinutes int        `json:"avg_pack_minutes"`
	RatingX100     int        `json:"rating_x100"`
	TokensPaise    int64      `json:"tokens_paise"`
	TokenDaysLeft  *int       `json:"token_days_left,omitempty"`
	Fix            []FixItem  `json:"fix"`
	OpenCampaigns  []Campaign `json:"open_campaigns"`
	PickupOn       bool       `json:"pickup_on"`
	IsOpen         bool       `json:"is_open"`
	GeneratedAt    time.Time  `json:"generated_at"`
}

// FixItem is one thing the store should do now.
type FixItem struct {
	Kind  string `json:"kind"`
	Count int    `json:"count"`
	Text  string `json:"text"`
	Link  string `json:"link"`
}

// today answers GET /v1/partner/today.
func (s *Service) today(w http.ResponseWriter, r *http.Request) {
	p, err := store(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	ctx := r.Context()
	t := Today{GeneratedAt: time.Now().UTC(), Fix: []FixItem{}, OpenCampaigns: []Campaign{}}
	var spent7 int64
	var unconfirmed, expiring, claims, dues int
	err = s.Pool.QueryRow(ctx, `WITH st AS (SELECT * FROM stores WHERE id::text = $1),
		td AS (SELECT * FROM orders WHERE store_id = (SELECT id FROM st) AND created_at >= date_trunc('day', now() AT TIME ZONE 'Asia/Kolkata') AT TIME ZONE 'Asia/Kolkata')
		SELECT (SELECT count(*) FROM orders WHERE store_id = (SELECT id FROM st) AND status = 'placed')::int,
			coalesce((SELECT sum(total_paise) FROM td WHERE status IN ('delivered','rated','settled') AND payment_method <> 'cash'), 0),
			coalesce((SELECT sum(total_paise) FROM td WHERE status IN ('delivered','rated','settled') AND payment_method = 'cash'), 0),
			(SELECT count(*) FROM td WHERE status NOT IN ('payment_pending','cancelled'))::int,
			coalesce((SELECT round(avg(extract(epoch FROM ready_at - accepted_at) / 60)) FROM orders WHERE store_id = (SELECT id FROM st)
				AND ready_at IS NOT NULL AND accepted_at > now() - interval '7 days'), 0)::int,
			(SELECT rating_avg_x100 FROM st), coalesce((SELECT credit_paise FROM st), 0)
				- coalesce((SELECT sum(amount_paise) FROM token_holds WHERE holder_kind = 'store' AND holder_id = (SELECT id FROM st) AND status = 'held'), 0),
			coalesce((SELECT sum(amount_paise) FROM token_holds WHERE holder_kind = 'store' AND holder_id = (SELECT id FROM st) AND status = 'consumed'
				AND closed_at > now() - interval '7 days'), 0),
			(SELECT pickup_on FROM st), (SELECT is_open FROM st),
			(SELECT count(*) FROM offers o WHERE o.store_id = (SELECT id FROM st) AND (o.hidden_unconfirmed OR (o.is_active AND (o.confirmed_at IS NULL OR o.confirmed_at < current_date))))::int,
			(SELECT count(*) FROM batches b JOIN offers o ON o.id = b.offer_id WHERE o.store_id = (SELECT id FROM st) AND b.qty_left > 0
				AND b.expires_on IS NOT NULL AND b.expires_on <= current_date + 7)::int,
			(SELECT count(*) FROM returns rt JOIN orders o ON o.id = rt.order_id WHERE o.store_id = (SELECT id FROM st) AND rt.status IN ('picked_up','approved'))::int,
			(SELECT count(*) FROM orders o WHERE o.store_id = (SELECT id FROM st) AND o.pilot_by_store_paise > 0 AND o.status IN ('delivered','rated'))::int`,
		p.StoreID).Scan(&t.NewOrders, &t.SalesUPIPaise, &t.SalesCashPaise, &t.Orders, &t.AvgPackMinutes, &t.RatingX100, &t.TokensPaise, &spent7,
		&t.PickupOn, &t.IsOpen, &unconfirmed, &expiring, &claims, &dues)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if spent7 > 0 && t.TokensPaise > 0 {
		d := int(t.TokensPaise * 7 / spent7)
		t.TokenDaysLeft = &d
	}
	add := func(kind string, n int, text, link string) {
		if n > 0 {
			t.Fix = append(t.Fix, FixItem{Kind: kind, Count: n, Text: text, Link: link})
		}
	}
	add("stock", unconfirmed, "Confirm today's stock", "/stock/confirm")
	add("expiring", expiring, "Stock expiring this week", "/stock?expiring=1")
	add("claims", claims, "Returns waiting for you", "/orders?returns=1")
	add("pilot_dues", dues, "Pilot fees to settle", "/money/pilots")
	if rows, err := s.Pool.Query(ctx, openSQL+` ORDER BY c.starts_at LIMIT 3`, p.StoreID); err == nil {
		if list, err := pgx.CollectRows(rows, scanCampaign); err == nil && list != nil {
			t.OpenCampaigns = list
		}
	}
	httpx.WriteJSON(w, http.StatusOK, t)
}
