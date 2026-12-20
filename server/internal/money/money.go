// Package money reports what HyperLocall earns (G1) and the daily stats page (G13): per-day shop
// fees, pilot fees, platform fees, ads, brand fees, GST owed, token top-ups, gateway fees and net,
// and orders, GMV, adds, searches and active partners.
package money

import (
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/perms"
	"hyperlocall/internal/settings"
)

// init registers the money settings. Every value is an admin setting (CLAUDE.md 1).
func init() {
	g := "Money"
	settings.Register(
		settings.Def{Key: "money.monthly_cost_paise", Group: g, Kind: settings.KindNumber, Unit: "paise", Default: "600000", Min: 0, Max: 1_000_000_000,
			Label: "Monthly running cost", Help: "Servers, SMS, domain and the rest, for the break-even calculator. 600000 paise = ₹6,000."},
		settings.Def{Key: "money.gateway_fee_bp", Group: g, Kind: settings.KindNumber, Unit: "bp", Default: "200", Min: 0, Max: 1000,
			Label: "Payment gateway fee on top-ups", Help: "Used when the gateway's real fee rows are missing. 200 = 2%."},
		settings.Def{Key: "tax.token_gst_at", Group: g, Kind: settings.KindChoice, Default: "use", Options: []string{"use", "topup"},
			Label: "When GST on token fees is charged", Help: "use = added to each fee when tokens are used; topup = charged on the top-up. Confirm with your CA. (CA)"},
	)
}

// Service serves the earnings and stats pages.
type Service struct {
	Pool     *pgxpool.Pool
	Tokens   *auth.Tokens
	Settings *settings.Store
}

// Routes registers the admin money and stats routes.
func (s *Service) Routes(mux *http.ServeMux) {
	money := perms.AdminRoute(s.Tokens, perms.AdminMoneyView)
	view := perms.AdminRoute(s.Tokens, perms.AdminReadOnly)
	mux.Handle("GET /v1/admin/money/earnings", money(http.HandlerFunc(s.earnings)))
	mux.Handle("GET /v1/admin/stats/overview", view(http.HandlerFunc(s.overview)))
}

// period reads from, to (YYYY-MM-DD, default the last 30 days) and city (0 = all).
func period(r *http.Request) (from, to time.Time, city int64, err error) {
	v := r.URL.Query()
	to = time.Now().UTC().Truncate(24 * time.Hour).Add(24 * time.Hour)
	from = to.AddDate(0, 0, -30)
	if s := v.Get("from"); s != "" {
		if from, err = time.Parse(time.DateOnly, s); err != nil {
			return from, to, 0, httpx.BadRequest("bad_from", "from must be YYYY-MM-DD.")
		}
	}
	if s := v.Get("to"); s != "" {
		t, perr := time.Parse(time.DateOnly, s)
		if perr != nil {
			return from, to, 0, httpx.BadRequest("bad_to", "to must be YYYY-MM-DD.")
		}
		to = t.Add(24 * time.Hour)
	}
	if !to.After(from) || to.Sub(from) > 366*24*time.Hour {
		return from, to, 0, httpx.BadRequest("bad_period", "Pick a period of 1 to 366 days.")
	}
	if s := v.Get("city"); s != "" {
		if city, err = strconv.ParseInt(s, 10, 64); err != nil {
			return from, to, 0, httpx.BadRequest("bad_city", "city must be a number.")
		}
	}
	return from, to, city, nil
}

// Day is one row of the earnings report. All money in paise.
type Day struct {
	Day           string `json:"day"`
	Orders        int64  `json:"orders"`
	ShopFees      int64  `json:"shop_fees_paise"`
	PilotFees     int64  `json:"pilot_fees_paise"`
	PlatformFees  int64  `json:"platform_fees_paise"`
	Ads           int64  `json:"ads_paise"`
	BrandFees     int64  `json:"brand_fees_paise"`
	GSTOwed       int64  `json:"gst_owed_paise"`
	TokenTopups   int64  `json:"token_topups_paise"`
	GatewayFees   int64  `json:"gateway_fees_paise"`
	Net           int64  `json:"net_paise"`
	GMV           int64  `json:"gmv_paise,omitempty"`
	AvgEarningPer int64  `json:"avg_earning_per_order_paise"`
}

// earningsSQL builds the per-day earnings rows. $1 from, $2 to, $3 city (0 = all), $4 gateway bp.
const earningsSQL = `
WITH days AS (SELECT generate_series($1::date, ($2::date - 1), '1 day')::date AS day),
o AS (
  SELECT delivered_at::date AS day, count(*) AS n,
    sum(coalesce((quote->'settlement'->>'shop_fee_paise')::bigint, 0)) AS shop,
    sum(coalesce((quote->'settlement'->>'promo_brand_paise')::bigint, 0)) AS brand,
    sum(coalesce((quote->'settlement'->>'commission_gst_paise')::bigint, 0) + coalesce((quote->'settlement'->>'fees_gst_paise')::bigint, 0)) AS gst,
    sum(coalesce((SELECT sum((f->>'amount_paise')::bigint) FROM jsonb_array_elements(coalesce(quote->'fees', '[]')) f
        WHERE f->>'type' IN ('platform','small_cart')), 0)) AS platform,
    sum(total_paise) AS gmv
  FROM orders WHERE status IN ('delivered','rated','settled') AND delivered_at >= $1 AND delivered_at < $2 AND ($3 = 0 OR city_id = $3)
  GROUP BY 1),
p AS (
  SELECT h.closed_at::date AS day, sum(h.amount_paise) AS fee FROM token_holds h JOIN orders x ON x.id = h.order_id
  WHERE h.holder_kind = 'pilot' AND h.status = 'consumed' AND h.closed_at >= $1 AND h.closed_at < $2 AND ($3 = 0 OR x.city_id = $3)
  GROUP BY 1),
a AS (SELECT created_at::date AS day, sum(amount_paise) AS ads, sum(gst_paise) AS gst FROM ad_charges WHERE created_at >= $1 AND created_at < $2 GROUP BY 1),
t AS (SELECT coalesce(confirmed_at, created_at)::date AS day, sum(amount_paise) AS topups,
        sum(CASE WHEN provider IN ('razorpay','zoho','upi_platform') THEN amount_paise ELSE 0 END) AS gated
      FROM payments WHERE kind = 'topup' AND status = 'paid' AND coalesce(confirmed_at, created_at) >= $1 AND coalesce(confirmed_at, created_at) < $2 GROUP BY 1)
SELECT to_char(d.day, 'YYYY-MM-DD'), coalesce(o.n, 0), coalesce(o.shop, 0), coalesce(p.fee, 0), coalesce(o.platform, 0), coalesce(a.ads, 0),
  coalesce(o.brand, 0), coalesce(o.gst, 0) + coalesce(a.gst, 0), coalesce(t.topups, 0), (coalesce(t.gated, 0) * $4 / 10000)::bigint, coalesce(o.gmv, 0)
FROM days d LEFT JOIN o ON o.day = d.day LEFT JOIN p ON p.day = d.day LEFT JOIN a ON a.day = d.day LEFT JOIN t ON t.day = d.day
ORDER BY d.day`

// earnings returns HyperLocall's earnings per day with totals and the break-even line.
func (s *Service) earnings(w http.ResponseWriter, r *http.Request) {
	from, to, city, err := period(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	rows, err := s.Pool.Query(r.Context(), earningsSQL, from, to, city, s.Settings.Int("money.gateway_fee_bp"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	days, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Day, error) {
		var d Day
		err := row.Scan(&d.Day, &d.Orders, &d.ShopFees, &d.PilotFees, &d.PlatformFees, &d.Ads, &d.BrandFees, &d.GSTOwed, &d.TokenTopups, &d.GatewayFees, &d.GMV)
		d.Net = Net(d)
		if d.Orders > 0 {
			d.AvgEarningPer = (d.ShopFees + d.PilotFees + d.PlatformFees) / d.Orders
		}
		return d, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	total := Day{Day: "total"}
	for _, d := range days {
		total.Orders += d.Orders
		total.ShopFees += d.ShopFees
		total.PilotFees += d.PilotFees
		total.PlatformFees += d.PlatformFees
		total.Ads += d.Ads
		total.BrandFees += d.BrandFees
		total.GSTOwed += d.GSTOwed
		total.TokenTopups += d.TokenTopups
		total.GatewayFees += d.GatewayFees
		total.GMV += d.GMV
	}
	total.Net = Net(total)
	if total.Orders > 0 {
		total.AvgEarningPer = (total.ShopFees + total.PilotFees + total.PlatformFees) / total.Orders
	}
	cost := s.Settings.Int("money.monthly_cost_paise")
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"days": days, "total": total, "monthly_cost_paise": cost,
		"break_even_orders_per_day": BreakEven(cost, total.AvgEarningPer-gatewayPerOrder(total))})
}

// Net is what HyperLocall keeps on a day: its fees, ads and brand fees less the gateway's cut. GST
// is passed on and not counted as earnings.
func Net(d Day) int64 {
	return d.ShopFees + d.PilotFees + d.PlatformFees + d.Ads + d.BrandFees - d.GatewayFees
}

// gatewayPerOrder spreads the period's gateway fees over its orders.
func gatewayPerOrder(d Day) int64 {
	if d.Orders == 0 {
		return 0
	}
	return d.GatewayFees / d.Orders
}

// BreakEven is how many orders a day cover the monthly cost at the given earning per order
// (rounded up; 0 when the earning is 0 or less).
func BreakEven(monthlyCostPaise, perOrderPaise int64) int64 {
	if perOrderPaise <= 0 || monthlyCostPaise <= 0 {
		return 0
	}
	perDay := monthlyCostPaise * 100 / 30 // in 1/100 paise for precision
	return (perDay + perOrderPaise*100 - 1) / (perOrderPaise * 100)
}

// overviewSQL builds the per-day stats rows. $1 from, $2 to, $3 city (0 = all).
const overviewSQL = `
WITH days AS (SELECT generate_series($1::date, ($2::date - 1), '1 day')::date AS day),
o AS (SELECT created_at::date AS day, count(*) FILTER (WHERE status NOT IN ('payment_pending','cancelled')) AS n,
        sum(total_paise) FILTER (WHERE status NOT IN ('payment_pending','cancelled')) AS gmv,
        count(DISTINCT store_id) FILTER (WHERE status NOT IN ('payment_pending','cancelled')) AS shops,
        count(DISTINCT pilot_id) AS pilots,
        avg(extract(epoch FROM delivered_at - created_at) / 60) FILTER (WHERE delivered_at IS NOT NULL) AS mins
      FROM orders WHERE created_at >= $1 AND created_at < $2 AND ($3 = 0 OR city_id = $3) GROUP BY 1),
f AS (SELECT o2.created_at::date AS day, count(*) AS n FROM orders o2
      WHERE o2.created_at >= $1 AND o2.created_at < $2 AND ($3 = 0 OR o2.city_id = $3) AND o2.status NOT IN ('payment_pending','cancelled')
        AND NOT EXISTS (SELECT 1 FROM orders e WHERE e.user_id = o2.user_id AND e.created_at < o2.created_at AND e.status NOT IN ('payment_pending','cancelled'))
      GROUP BY 1),
s AS (SELECT day, sum(adds) AS adds FROM product_stats_daily ps
      WHERE day >= $1 AND day < $2 AND ($3 = 0 OR ps.zone_id IN (SELECT id FROM zones WHERE city_id = $3)) GROUP BY 1),
q AS (SELECT day, sum(searches) AS n, sum(results_zero) AS zero FROM search_terms_daily st
      WHERE day >= $1 AND day < $2 AND ($3 = 0 OR st.zone_id IN (SELECT id FROM zones WHERE city_id = $3)) GROUP BY 1)
SELECT to_char(d.day, 'YYYY-MM-DD'), coalesce(o.n, 0), coalesce(o.gmv, 0), coalesce(s.adds, 0), coalesce(q.n, 0), coalesce(q.zero, 0),
  coalesce(f.n, 0), coalesce(o.shops, 0), coalesce(o.pilots, 0), coalesce(round(o.mins)::int, 0)
FROM days d LEFT JOIN o ON o.day = d.day LEFT JOIN f ON f.day = d.day LEFT JOIN s ON s.day = d.day LEFT JOIN q ON q.day = d.day
ORDER BY d.day`

// StatDay is one row of the stats page.
type StatDay struct {
	Day             string `json:"day"`
	Orders          int64  `json:"orders"`
	GMV             int64  `json:"gmv_paise"`
	Adds            int64  `json:"adds"`
	Searches        int64  `json:"searches"`
	ZeroResults     int64  `json:"zero_result_searches"`
	NewCustomers    int64  `json:"new_customers"`
	ActiveShops     int64  `json:"active_shops"`
	ActivePilots    int64  `json:"active_pilots"`
	AvgDeliveryMins int64  `json:"avg_delivery_minutes"`
}

// overview returns the stats page per day.
func (s *Service) overview(w http.ResponseWriter, r *http.Request) {
	from, to, city, err := period(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	rows, err := s.Pool.Query(r.Context(), overviewSQL, from, to, city)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	days, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (StatDay, error) {
		var d StatDay
		err := row.Scan(&d.Day, &d.Orders, &d.GMV, &d.Adds, &d.Searches, &d.ZeroResults, &d.NewCustomers, &d.ActiveShops, &d.ActivePilots, &d.AvgDeliveryMins)
		return d, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"days": days})
}
