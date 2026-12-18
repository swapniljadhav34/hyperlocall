package merch

// Brand partners. Brands do not sign in yet: the admin opens their account, tops up their wallet
// (package payments), sets up brand-funded promotions (package promo) and sponsored places for them,
// and reads their reports. Reports hold totals only: never a customer's id, phone or address
// (DPDP, Lawyer), and a group with fewer than minGroupOrders orders is folded into "Other".

import (
	"net/http"
	"regexp"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/ledger"
	"hyperlocall/internal/promo"
)

// minGroupOrders is the fewest orders a report row may describe, so a small town's row cannot
// point at one household.
const minGroupOrders = 5

// gstinRe is an Indian GSTIN.
var gstinRe = regexp.MustCompile(`^[0-9]{2}[A-Z0-9]{13}$`)

// brandAccountIn is a brand account as the console sends it.
type brandAccountIn struct {
	BrandID   int64  `json:"brand_id"`
	LegalName string `json:"legal_name"`
	GSTIN     string `json:"gstin"`
	Verified  bool   `json:"verified"`
	Status    string `json:"status"`
}

// check validates a brand account.
func (in *brandAccountIn) check() error {
	var v httpx.Validator
	in.LegalName = v.Text("legal_name", in.LegalName, 2, 120)
	v.Check(in.GSTIN == "" || gstinRe.MatchString(in.GSTIN), "gstin", "a 15-character GSTIN")
	if in.Status == "" {
		in.Status = "active"
	}
	v.Check(in.Status == "active" || in.Status == "paused" || in.Status == "closed", "status", "active, paused or closed")
	return v.Err()
}

// adminBrandAccounts lists brand accounts with their wallet balance.
func (s *Service) adminBrandAccounts(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Pool.Query(r.Context(), `SELECT a.brand_id, b.name, a.legal_name, a.gstin, a.verified, a.status, a.created_at,
		-coalesce((SELECT sum(amount_paise) FROM ledger_entries e WHERE e.account = 'brand:' || a.brand_id || ':wallet'), 0)
		FROM brand_accounts a JOIN brands b ON b.id = a.brand_id ORDER BY b.name LIMIT 500`)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var id, balance int64
		var name, legal, gstin, status string
		var verified bool
		var created time.Time
		err := row.Scan(&id, &name, &legal, &gstin, &verified, &status, &created, &balance)
		return map[string]any{"brand_id": id, "brand": name, "legal_name": legal, "gstin": gstin, "verified": verified, "status": status,
			"created_at": created, "wallet_paise": balance}, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"accounts": orEmpty(list)})
}

// adminCreateBrandAccount opens a brand's account.
func (s *Service) adminCreateBrandAccount(w http.ResponseWriter, r *http.Request) {
	a := auth.MustPrincipal(r)
	var in brandAccountIn
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := in.check(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `INSERT INTO brand_accounts (brand_id, legal_name, gstin, verified, status, created_by) VALUES ($1, $2, $3, $4, $5, $6)`,
			in.BrandID, in.LegalName, in.GSTIN, in.Verified, in.Status, "admin:"+a.ID); err != nil {
			switch {
			case db.IsUniqueViolation(err, ""):
				return httpx.Conflict("account_exists", "This brand already has an account.")
			case db.IsCode(err, "23503"):
				return httpx.Unprocessable("bad_brand", "Unknown brand.")
			}
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "create", Entity: "brand_account",
			EntityID: strconv.FormatInt(in.BrandID, 10), After: in})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"account": in})
}

// adminUpdateBrandAccount changes a brand's account. Pausing or closing it stops its funded
// promotions and sponsored places at once (they need an active account).
func (s *Service) adminUpdateBrandAccount(w http.ResponseWriter, r *http.Request) {
	a := auth.MustPrincipal(r)
	id, err := httpx.PathInt64(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var in brandAccountIn
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	in.BrandID = id
	if err := in.check(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	err = db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(r.Context(), `UPDATE brand_accounts SET legal_name = $2, gstin = $3, verified = $4, status = $5, updated_at = now() WHERE brand_id = $1`,
			id, in.LegalName, in.GSTIN, in.Verified, in.Status)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return httpx.NotFound("Brand account not found.")
		}
		if in.Status != "active" {
			// Its sponsored places stop showing; its funded promotions stop with the wallet check.
			if _, err := tx.Exec(r.Context(), `UPDATE promotions SET status = 'paused', status_note = 'brand account not active', updated_at = now()
				WHERE funder_brand_id = $1 AND status = 'approved'`, id); err != nil {
				return err
			}
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "update", Entity: "brand_account",
			EntityID: strconv.FormatInt(id, 10), After: in})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	promo.Invalidate()
	_, _ = s.Pool.Exec(r.Context(), `INSERT INTO listing_dirty (offer_id) SELECT o.id FROM offers o JOIN products p ON p.id = o.product_id
		WHERE p.brand_id = $1 ON CONFLICT (offer_id) DO NOTHING`, id)
	s.Changed(r.Context())
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"account": in})
}

// adminBrandWallet shows a brand's wallet: the balance, what pending orders have reserved, what is
// left to spend, the latest movements and top-ups.
func (s *Service) adminBrandWallet(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathInt64(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	bal, err := ledger.Balance(r.Context(), s.Pool, ledger.BrandWallet(id))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	available, err := promo.BrandAvailable(r.Context(), s.Pool, id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	rows, err := s.Pool.Query(r.Context(), `SELECT -amount_paise, memo, created_at, coalesce(order_id::text, '') FROM ledger_entries
		WHERE account = $1 ORDER BY id DESC LIMIT 50`, ledger.BrandWallet(id))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	moves, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var amount int64
		var memo, order string
		var at time.Time
		err := row.Scan(&amount, &memo, &at, &order)
		return map[string]any{"amount_paise": amount, "memo": memo, "at": at, "order_id": order}, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	trows, err := s.Pool.Query(r.Context(), `SELECT t.id::text, p.reference, t.amount_paise, t.status, t.created_at FROM credit_topups t
		JOIN payments p ON p.id = t.payment_id WHERE t.brand_id = $1 ORDER BY t.created_at DESC LIMIT 20`, id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	topups, err := pgx.CollectRows(trows, func(row pgx.CollectableRow) (map[string]any, error) {
		var tid, ref, status string
		var amount int64
		var at time.Time
		err := row.Scan(&tid, &ref, &amount, &status, &at)
		return map[string]any{"id": tid, "reference": ref, "amount_paise": amount, "status": status, "created_at": at}, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"brand_id": id, "balance_paise": -bal, "reserved_paise": -bal - available,
		"available_paise": available, "movements": orEmpty(moves), "topups": orEmpty(topups)})
}

// reportRange reads ?from=&to= (dates, India time; default the last 30 days).
func reportRange(r *http.Request) (time.Time, time.Time, error) {
	ist := time.FixedZone("IST", 5*3600+1800)
	now := time.Now().In(ist)
	to := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, ist).AddDate(0, 0, 1)
	from := to.AddDate(0, 0, -30)
	if s := r.URL.Query().Get("from"); s != "" {
		t, err := time.ParseInLocation("2006-01-02", s, ist)
		if err != nil {
			return from, to, httpx.BadRequest("bad_from", "from like 2026-11-01")
		}
		from = t
	}
	if s := r.URL.Query().Get("to"); s != "" {
		t, err := time.ParseInLocation("2006-01-02", s, ist)
		if err != nil {
			return from, to, httpx.BadRequest("bad_to", "to like 2026-11-30")
		}
		to = t.AddDate(0, 0, 1)
	}
	if !to.After(from) || to.Sub(from) > 366*24*time.Hour {
		return from, to, httpx.BadRequest("bad_range", "A range of up to a year, ending after it starts.")
	}
	return from, to, nil
}

// adminBrandReport is a brand's report for a date range: sales by city, share of each category,
// views, clicks and adds of its sponsored places, its funded discounts and ad spend. Totals only.
func (s *Service) adminBrandReport(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathInt64(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	from, to, err := reportRange(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	ctx := r.Context()
	delivered := `od.status IN ('delivered','rated','settled') AND oi.status <> 'removed' AND od.created_at >= $2 AND od.created_at < $3`
	rows, err := s.Pool.Query(ctx, `SELECT ci.name, count(DISTINCT od.id), sum(oi.qty), sum(oi.line_paise)
		FROM order_items oi JOIN orders od ON od.id = oi.order_id JOIN products p ON p.id = oi.product_id
		JOIN stores st ON st.id = od.store_id JOIN cities ci ON ci.id = st.city_id
		WHERE p.brand_id = $1 AND `+delivered+` GROUP BY ci.name ORDER BY 4 DESC`, id, from, to)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	cities := []map[string]any{}
	var otherOrders, otherUnits, otherPaise int64
	for rows.Next() {
		var city string
		var orders, units, paise int64
		if err := rows.Scan(&city, &orders, &units, &paise); err != nil {
			rows.Close()
			httpx.WriteError(w, r, err)
			return
		}
		if orders < minGroupOrders {
			otherOrders, otherUnits, otherPaise = otherOrders+orders, otherUnits+units, otherPaise+paise
			continue
		}
		cities = append(cities, map[string]any{"city": city, "orders": orders, "units": units, "sales_paise": paise})
	}
	rows.Close()
	if otherOrders > 0 {
		cities = append(cities, map[string]any{"city": "Other", "orders": otherOrders, "units": otherUnits, "sales_paise": otherPaise})
	}
	srows, err := s.Pool.Query(ctx, `SELECT c.name_en, sum(oi.line_paise) FILTER (WHERE p.brand_id = $1), sum(oi.line_paise),
		count(DISTINCT od.id) FILTER (WHERE p.brand_id = $1)
		FROM order_items oi JOIN orders od ON od.id = oi.order_id JOIN products p ON p.id = oi.product_id JOIN categories c ON c.id = oi.category_id
		WHERE `+delivered+` AND oi.category_id IN (SELECT DISTINCT category_id FROM products WHERE brand_id = $1)
		GROUP BY c.name_en ORDER BY 2 DESC NULLS LAST`, id, from, to)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	shares := []map[string]any{}
	for srows.Next() {
		var cat string
		var brand *int64
		var total, orders int64
		if err := srows.Scan(&cat, &brand, &total, &orders); err != nil {
			srows.Close()
			httpx.WriteError(w, r, err)
			return
		}
		if brand == nil || orders < minGroupOrders || total <= 0 {
			continue
		}
		shares = append(shares, map[string]any{"category": cat, "sales_paise": *brand, "share_bp": *brand * 10_000 / total})
	}
	srows.Close()
	var views, clicks, adds int64
	if err := s.Pool.QueryRow(ctx, `SELECT coalesce(sum(views), 0), coalesce(sum(clicks), 0), coalesce(sum(adds), 0) FROM merch_stats_daily m
		WHERE m.day >= $2::date AND m.day < $3::date AND (
			(m.entity_kind = 'ad' AND m.entity_id IN (SELECT id::text FROM ad_campaigns WHERE brand_id = $1)))`, id, from, to).
		Scan(&views, &clicks, &adds); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var funded, adSpend int64
	if err := s.Pool.QueryRow(ctx, `SELECT coalesce((SELECT sum(brand_paise) FROM promotion_uses WHERE brand_id = $1 AND reversed_at IS NULL
			AND created_at >= $2 AND created_at < $3), 0),
		coalesce((SELECT sum(ch.amount_paise) FROM ad_charges ch JOIN ad_campaigns ac ON ac.id = ch.campaign_id WHERE ac.brand_id = $1
			AND ch.created_at >= $2 AND ch.created_at < $3), 0)`, id, from, to).Scan(&funded, &adSpend); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"brand_id": id, "from": from, "to": to, "cities": cities, "category_share": shares,
		"views": views, "clicks": clicks, "adds": adds, "funded_discount_paise": funded, "ad_spend_paise": adSpend})
}
