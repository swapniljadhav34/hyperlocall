package partnerapp

// The weekly report (P8): a store's last 7 days (or the week from ?from=YYYY-MM-DD, IST) of orders,
// sales by cash and UPI, cancellations and best sellers. The app turns it into a PDF to share.

import (
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/httpx"
)

var ist = time.FixedZone("IST", 5*3600+1800)

// WeekDay is one day of the report.
type WeekDay struct {
	Date       string `json:"date"`
	Orders     int    `json:"orders"`
	CashPaise  int64  `json:"cash_paise"`
	UPIPaise   int64  `json:"upi_paise"`
	Cancelled  int    `json:"cancelled"`
	PickupDone int    `json:"pickup_orders"`
}

// WeekItem is one of the week's best sellers.
type WeekItem struct {
	Name  string `json:"name"`
	Qty   int    `json:"qty"`
	Paise int64  `json:"sales_paise"`
}

func (s *Service) weekly(w http.ResponseWriter, r *http.Request) {
	p, err := store(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	now := time.Now().In(ist)
	from := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, ist).AddDate(0, 0, -6)
	if q := r.URL.Query().Get("from"); q != "" {
		d, err := time.ParseInLocation("2006-01-02", q, ist)
		if err != nil {
			httpx.WriteError(w, r, httpx.Unprocessable("bad_date", "from must be a date like 2026-12-01."))
			return
		}
		from = d
	}
	to := from.AddDate(0, 0, 7)
	// Sales count orders the customer received (delivered and after); cancellations count by when they were made.
	rows, err := s.Pool.Query(r.Context(), `SELECT to_char(o.created_at AT TIME ZONE 'Asia/Kolkata', 'YYYY-MM-DD') AS d,
		count(*) FILTER (WHERE o.status IN ('delivered','rated','settled')),
		coalesce(sum(o.total_paise) FILTER (WHERE o.status IN ('delivered','rated','settled') AND o.payment_method = 'cash'), 0),
		coalesce(sum(o.total_paise) FILTER (WHERE o.status IN ('delivered','rated','settled') AND o.payment_method <> 'cash'), 0),
		count(*) FILTER (WHERE o.status = 'cancelled'),
		count(*) FILTER (WHERE o.status IN ('delivered','rated','settled') AND o.fulfilment = 'pickup')
		FROM orders o WHERE o.store_id::text = $1 AND o.created_at >= $2 AND o.created_at < $3 GROUP BY d ORDER BY d`, p.StoreID, from, to)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	got, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (WeekDay, error) {
		var d WeekDay
		return d, row.Scan(&d.Date, &d.Orders, &d.CashPaise, &d.UPIPaise, &d.Cancelled, &d.PickupDone)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	byDate := map[string]WeekDay{}
	for _, d := range got {
		byDate[d.Date] = d
	}
	days := make([]WeekDay, 0, 7)
	var total WeekDay
	for i := range 7 {
		key := from.AddDate(0, 0, i).Format("2006-01-02")
		d := byDate[key]
		d.Date = key
		days = append(days, d)
		total.Orders += d.Orders
		total.CashPaise += d.CashPaise
		total.UPIPaise += d.UPIPaise
		total.Cancelled += d.Cancelled
		total.PickupDone += d.PickupDone
	}
	rows, err = s.Pool.Query(r.Context(), `SELECT i.name, sum(i.qty)::int, sum(i.line_paise) FROM order_items i JOIN orders o ON o.id = i.order_id
		WHERE o.store_id::text = $1 AND o.created_at >= $2 AND o.created_at < $3 AND o.status IN ('delivered','rated','settled') AND i.status IN ('ok','substituted')
		GROUP BY i.name ORDER BY sum(i.line_paise) DESC LIMIT 10`, p.StoreID, from, to)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	top, err := pgx.CollectRows(rows, pgx.RowToStructByPos[WeekItem])
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if top == nil {
		top = []WeekItem{}
	}
	var name string
	_ = s.Pool.QueryRow(r.Context(), `SELECT name FROM stores WHERE id::text = $1`, p.StoreID).Scan(&name)
	total.Date = ""
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"store_name": name, "from": from.Format("2006-01-02"), "to": to.AddDate(0, 0, -1).Format("2006-01-02"),
		"days": days, "total": total, "top_items": top})
}
