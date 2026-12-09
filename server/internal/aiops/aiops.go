// Package aiops is the API side of the AI systems for operations (MASTER_PROMPT 5.12):
//
//   - the ai-forecast service (Python, nightly) reads sales history and writes back a 14-day forecast
//     per store item with a reorder point and a suggested quantity; stores see a suggested purchase
//     order they edit and approve (nothing is bought automatically); products with less than 8 weeks
//     of history keep the rule-based low-stock alert; the console shows the accuracy per store;
//   - the media3d service (Python) takes queued product pictures, makes a relief 3D model and sends
//     it back; the model is saved with the picture as its fallback;
//   - the console's view of the batching solver's runs, and the nightly learning of ETA factors.
//
// The Python services talk to /v1/internal/... with a service token. They never get database
// passwords, and these addresses must not be exposed to the internet (Caddy blocks /v1/internal).
package aiops

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/jobs"
	"hyperlocall/internal/media"
	"hyperlocall/internal/perms"
	"hyperlocall/internal/routing"
	"hyperlocall/internal/settings"
)

// init registers the service token.
func init() {
	settings.Register(settings.Def{Key: "internal.service_token", Group: "AI services", Kind: settings.KindSecret,
		Label: "Token of the AI services (ai-forecast, media3d)", Help: "At least 32 characters. Empty = their endpoints are switched off."})
}

// minHistoryDays is how much history an item needs before its forecast is used (8 weeks).
const minHistoryDays = 56

// Service serves the AI endpoints.
type Service struct {
	// Pool is the database.
	Pool *pgxpool.Pool
	// Settings holds the service token.
	Settings *settings.Store
	// Tokens guards the partner and console endpoints.
	Tokens *auth.Tokens
	// Media stores 3D models.
	Media *media.Service
	// TrustProxy makes ClientIP read X-Forwarded-For (behind Caddy only).
	TrustProxy bool
}

// Routes registers the endpoints.
func (s *Service) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/internal/forecast/history", s.internal(s.history))
	mux.HandleFunc("POST /v1/internal/forecast/results", s.internal(s.results))
	mux.HandleFunc("POST /v1/internal/media3d/claim", s.internal(s.claim))
	mux.HandleFunc("POST /v1/internal/synthetic/session", s.internal(s.syntheticSession))
	mux.HandleFunc("POST /v1/internal/media3d/{id}/result", s.internal(s.result))
	mux.HandleFunc("POST /v1/internal/media3d/{id}/fail", s.internal(s.fail))

	p := s.Tokens.Require([]string{auth.KindPartner})
	mux.Handle("GET /v1/partner/suggested-po", p(http.HandlerFunc(s.suggested)))
	mux.Handle("POST /v1/partner/suggested-po", p(http.HandlerFunc(s.acceptSuggested)))

	read := perms.AdminRoute(s.Tokens, perms.AdminReadOnly)
	mux.Handle("GET /v1/admin/forecast/accuracy", read(http.HandlerFunc(s.accuracy)))
	mux.Handle("GET /v1/admin/solver/runs", read(http.HandlerFunc(s.solverRuns)))
	mux.Handle("GET /v1/admin/media3d/jobs", read(http.HandlerFunc(s.jobs)))
	mux.Handle("POST /v1/admin/media/{id}/3d", perms.AdminRoute(s.Tokens, perms.AdminCatalogEdit)(http.HandlerFunc(s.queue3D)))
}

// RegisterJobs adds the nightly learning of ETA factors.
func (s *Service) RegisterJobs(w *jobs.Worker) []jobs.Periodic {
	w.Handle("routing.learn_eta", func(ctx context.Context, _ json.RawMessage) error {
		_, err := routing.Learn(ctx, s.Pool)
		return err
	})
	return []jobs.Periodic{{Kind: "routing.learn_eta", Every: 24 * time.Hour}}
}

// internal lets a request through only with the right service token (compared in constant time).
// With no token set, the internal endpoints do not exist.
func (s *Service) internal(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		want := s.Settings.Secret("internal.service_token")
		got := r.Header.Get("X-Service-Token")
		// Requests through the public proxy carry X-Forwarded-For; the AI sidecars call directly on the
		// private network. A forwarded request never reaches these endpoints.
		if len(want) < 32 || r.Header.Get("X-Forwarded-For") != "" || r.Header.Get("X-Real-IP") != "" {
			http.NotFound(w, r)
			return
		}
		if subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
			httpx.WriteError(w, r, httpx.Unauthorized("Bad service token."))
			return
		}
		next(w, r)
	}
}

// uuidPattern is a UUID in text form.
var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// ---------------------------------------------------------------- forecasting

// history gives the forecast service one page of stores (?after=<store id>&days=180): for each active
// item, its daily sales (online orders delivered and counter sales), stock and soon-expiring batches.
// Only quantities: no customer data leaves.
func (s *Service) history(w http.ResponseWriter, r *http.Request) {
	after := r.URL.Query().Get("after")
	if after != "" && !uuidPattern.MatchString(after) {
		httpx.WriteError(w, r, httpx.BadRequest("bad_after", "after must be a store id."))
		return
	}
	days := httpx.QueryInt(r, "days", 180, 14, 730)
	rows, err := s.Pool.Query(r.Context(), `SELECT id::text FROM stores WHERE can_sell AND NOT is_synthetic AND ($1 = '' OR id::text > $1) ORDER BY id::text LIMIT 20`, after)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	storeIDs, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	type day struct {
		Date string `json:"date"`
		Qty  int    `json:"qty"`
	}
	type item struct {
		OfferID      string `json:"offer_id"`
		Name         string `json:"name"`
		OnHand       int    `json:"on_hand"`
		LowStockAt   int    `json:"low_stock_at"`
		ExpiringQty  int    `json:"expiring_within_3_days"`
		FirstSaleDay string `json:"first_sale_day"`
		Daily        []day  `json:"daily"`
	}
	type store struct {
		StoreID string `json:"store_id"`
		Items   []item `json:"items"`
	}
	out := []store{}
	for _, id := range storeIDs {
		irows, err := s.Pool.Query(r.Context(), `WITH sales AS (
				SELECT i.offer_id, (o.delivered_at AT TIME ZONE 'Asia/Kolkata')::date AS d, sum(i.qty) AS q FROM order_items i JOIN orders o ON o.id = i.order_id
				WHERE o.store_id::text = $1 AND o.delivered_at > now() - make_interval(days => $2::int) AND i.status IN ('ok','substituted')
				GROUP BY 1, 2
				UNION ALL
				SELECT l.offer_id, (p.sold_at AT TIME ZONE 'Asia/Kolkata')::date, sum(l.qty) FROM pos_sale_lines l JOIN pos_sales p ON p.id = l.sale_id
				WHERE p.store_id::text = $1 AND p.sold_at > now() - make_interval(days => $2::int) GROUP BY 1, 2)
			SELECT o.id::text, pr.name, coalesce(sk.on_hand, 0), o.low_stock_at,
				coalesce((SELECT sum(b.qty_left) FROM batches b WHERE b.offer_id = o.id AND b.expires_on <= current_date + 3), 0)::int,
				coalesce((SELECT to_char(min(d), 'YYYY-MM-DD') FROM sales WHERE offer_id = o.id), ''),
				coalesce((SELECT json_agg(json_build_object('date', to_char(d, 'YYYY-MM-DD'), 'qty', q) ORDER BY d)
				          FROM (SELECT d, sum(q)::int AS q FROM sales WHERE offer_id = o.id GROUP BY d) x), '[]')
			FROM offers o JOIN products pr ON pr.id = o.product_id LEFT JOIN stock sk ON sk.offer_id = o.id
			WHERE o.store_id::text = $1 AND o.is_active ORDER BY o.id LIMIT 5000`, id, days)
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		items, err := pgx.CollectRows(irows, func(row pgx.CollectableRow) (item, error) {
			var it item
			var daily []byte
			if err := row.Scan(&it.OfferID, &it.Name, &it.OnHand, &it.LowStockAt, &it.ExpiringQty, &it.FirstSaleDay, &daily); err != nil {
				return it, err
			}
			return it, json.Unmarshal(daily, &it.Daily)
		})
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		out = append(out, store{StoreID: id, Items: items})
	}
	next := ""
	if len(storeIDs) == 20 {
		next = storeIDs[len(storeIDs)-1]
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"stores": out, "next_after": next})
}

// Forecast is one item's forecast as the service sends it.
type Forecast struct {
	StoreID      string `json:"store_id"`
	OfferID      string `json:"offer_id"`
	HorizonDays  int    `json:"horizon_days"`
	DailyX100    []int  `json:"daily_x100"`
	ReorderPoint int    `json:"reorder_point"`
	SuggestedQty int    `json:"suggested_qty"`
	ExpiryRisk   string `json:"expiry_risk"`
	MarkdownBP   int    `json:"markdown_bp"`
	DeadStock    bool   `json:"dead_stock"`
	Model        string `json:"model"`
	WAPEBP       *int   `json:"wape_bp"`
	HistoryDays  int    `json:"history_days"`
}

// check refuses a forecast with impossible values (the service is trusted, but its output is data).
func (f Forecast) check() bool {
	if !uuidPattern.MatchString(f.StoreID) || !uuidPattern.MatchString(f.OfferID) || f.HorizonDays < 1 || f.HorizonDays > 60 ||
		len(f.DailyX100) != f.HorizonDays || f.ReorderPoint < 0 || f.SuggestedQty < 0 || f.SuggestedQty > 1_000_000 ||
		!slices.Contains([]string{"none", "low", "high"}, f.ExpiryRisk) || f.MarkdownBP < 0 || f.MarkdownBP > 5000 ||
		len(f.Model) == 0 || len(f.Model) > 40 || f.HistoryDays < 0 || (f.WAPEBP != nil && *f.WAPEBP < 0) {
		return false
	}
	for _, v := range f.DailyX100 {
		if v < 0 {
			return false
		}
	}
	return true
}

// results saves a batch of forecasts (the newest per store item replaces the older one). Items of
// another store or unknown items are refused.
func (s *Service) results(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RunID string     `json:"run_id"`
		Items []Forecast `json:"items"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<20)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.RunID) == 0 || len(req.RunID) > 60 || len(req.Items) > 20000 {
		httpx.WriteError(w, r, httpx.BadRequest("bad_results", "Send run_id and up to 20000 items."))
		return
	}
	saved := 0
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		for _, f := range req.Items {
			if !f.check() {
				return httpx.Unprocessable("bad_forecast", "A forecast has impossible values: "+f.OfferID)
			}
			tag, err := tx.Exec(r.Context(), `INSERT INTO forecasts (store_id, offer_id, run_id, horizon_days, daily_x100, reorder_point, suggested_qty, expiry_risk,
				markdown_bp, dead_stock, model, wape_bp, history_days)
				SELECT o.store_id, o.id, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13 FROM offers o WHERE o.id::text = $2 AND o.store_id::text = $1
				ON CONFLICT (store_id, offer_id) DO UPDATE SET run_id = EXCLUDED.run_id, horizon_days = EXCLUDED.horizon_days, daily_x100 = EXCLUDED.daily_x100,
				  reorder_point = EXCLUDED.reorder_point, suggested_qty = EXCLUDED.suggested_qty, expiry_risk = EXCLUDED.expiry_risk,
				  markdown_bp = EXCLUDED.markdown_bp, dead_stock = EXCLUDED.dead_stock, model = EXCLUDED.model, wape_bp = EXCLUDED.wape_bp,
				  history_days = EXCLUDED.history_days, created_at = now()`,
				f.StoreID, f.OfferID, req.RunID, f.HorizonDays, f.DailyX100, f.ReorderPoint, f.SuggestedQty, f.ExpiryRisk, f.MarkdownBP, f.DeadStock, f.Model,
				f.WAPEBP, f.HistoryDays)
			if err != nil {
				return err
			}
			saved += int(tag.RowsAffected())
		}
		return nil
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"saved": saved})
}

// suggested is the store's suggested purchase order: items whose forecast says to reorder, with at
// least 8 weeks of history (newer items keep the rule-based low-stock alert), plus expiry and
// dead-stock hints. Owner and manager.
func (s *Service) suggested(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	if err := perms.RequireManage(p); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	rows, err := s.Pool.Query(r.Context(), `SELECT f.offer_id::text, pr.name, coalesce(sk.on_hand - sk.held, 0), f.reorder_point, f.suggested_qty,
		f.expiry_risk, f.markdown_bp, f.dead_stock, f.model, f.wape_bp, f.created_at,
		(SELECT sum(x) FROM unnest(f.daily_x100) x)::bigint
		FROM forecasts f JOIN offers o ON o.id = f.offer_id JOIN products pr ON pr.id = o.product_id LEFT JOIN stock sk ON sk.offer_id = o.id
		WHERE f.store_id::text = $1 AND f.history_days >= $2 AND o.is_active
		  AND (f.suggested_qty > 0 OR f.expiry_risk <> 'none' OR f.dead_stock) ORDER BY f.suggested_qty DESC, pr.name LIMIT 500`, p.StoreID, minHistoryDays)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var offer, name, risk, model string
		var free, reorder, qty, markdown int
		var dead bool
		var wape *int
		var at time.Time
		var total int64
		err := row.Scan(&offer, &name, &free, &reorder, &qty, &risk, &markdown, &dead, &model, &wape, &at, &total)
		return map[string]any{"offer_id": offer, "name": name, "in_stock": free, "reorder_point": reorder, "suggested_qty": qty,
			"forecast_14d": float64(total) / 100, "expiry_risk": risk, "markdown_bp": markdown, "dead_stock": dead, "model": model,
			"wape_bp": wape, "forecast_at": at}, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"lines": list,
		"note": "Suggestions only: edit the quantities and approve to make a draft purchase order. Nothing is ordered automatically."})
}

// acceptSuggested turns the store's edited suggestion into a draft purchase order (owner or
// manager). Body: {"supplier":"...","lines":[{"offer_id":"...","qty":12}]}.
func (s *Service) acceptSuggested(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var req struct {
		Supplier string `json:"supplier"`
		Lines    []struct {
			OfferID string `json:"offer_id"`
			Qty     int    `json:"qty"`
		} `json:"lines"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var v httpx.Validator
	supplier := v.Text("supplier", req.Supplier, 1, 120)
	v.Check(len(req.Lines) >= 1 && len(req.Lines) <= 500, "lines", "1 to 500 lines")
	if err := v.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var poID string
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if err := perms.RequireManage(p); err != nil {
			return err
		}
		if err := tx.QueryRow(r.Context(), `INSERT INTO purchase_orders (store_id, supplier, suggested, note, created_by) VALUES ($1, $2, TRUE, 'from the forecast', $3)
			RETURNING id::text`, p.StoreID, supplier, "user:"+p.ID).Scan(&poID); err != nil {
			return err
		}
		for _, l := range req.Lines {
			if l.Qty < 1 || l.Qty > 1_000_000 {
				return httpx.Unprocessable("bad_qty", "Quantities are 1 to 1,000,000.")
			}
			tag, err := tx.Exec(r.Context(), `INSERT INTO po_lines (po_id, offer_id, qty) SELECT $1, o.id, $3 FROM offers o WHERE o.id::text = $2 AND o.store_id::text = $4`,
				poID, l.OfferID, l.Qty, p.StoreID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return httpx.NotFound("An item is not sold by your store.")
			}
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "accept_suggested_po", Entity: "purchase_order", EntityID: poID})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"purchase_order_id": poID, "status": "draft"})
}

// accuracy shows the console how good the forecasts are per store (average backtest error).
func (s *Service) accuracy(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Pool.Query(r.Context(), `SELECT f.store_id::text, st.name, count(*), count(*) FILTER (WHERE f.history_days >= $1),
		avg(f.wape_bp) FILTER (WHERE f.wape_bp IS NOT NULL)::int, max(f.created_at),
		json_object_agg(f.model, 1)
		FROM forecasts f JOIN stores st ON st.id = f.store_id GROUP BY f.store_id, st.name ORDER BY st.name`, minHistoryDays)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var id, name string
		var items, used int
		var wape *int
		var at time.Time
		var models map[string]int
		err := row.Scan(&id, &name, &items, &used, &wape, &at, &models)
		names := make([]string, 0, len(models))
		for m := range models {
			names = append(names, m)
		}
		slices.Sort(names)
		return map[string]any{"store_id": id, "store": name, "items": items, "items_with_8_weeks": used, "average_wape_bp": wape, "last_run": at, "models": names}, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"stores": list})
}

// solverRuns shows what the batching solver did: recent runs and the distance before and after,
// per day.
func (s *Service) solverRuns(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Pool.Query(r.Context(), `SELECT zone_id, started_at, duration_ms, status, orders, pilots, offered, distance_before_m, distance_after_m, detail
		FROM solver_runs ORDER BY started_at DESC LIMIT 200`)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	runs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var zone, ms int64
		var at time.Time
		var status, detail string
		var orders, pilots, offered, before, after int
		err := row.Scan(&zone, &at, &ms, &status, &orders, &pilots, &offered, &before, &after, &detail)
		return map[string]any{"zone_id": zone, "started_at": at, "duration_ms": ms, "status": status, "orders": orders, "pilots": pilots,
			"offered": offered, "distance_before_m": before, "distance_after_m": after, "detail": detail}, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	drows, err := s.Pool.Query(r.Context(), `SELECT to_char(started_at AT TIME ZONE 'Asia/Kolkata', 'YYYY-MM-DD'), sum(distance_before_m), sum(distance_after_m),
		count(*) FILTER (WHERE status IN ('timeout','error')) FROM solver_runs WHERE status = 'ok' OR status IN ('timeout','error')
		GROUP BY 1 ORDER BY 1 DESC LIMIT 30`)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	days, err := pgx.CollectRows(drows, func(row pgx.CollectableRow) (map[string]any, error) {
		var day string
		var before, after int64
		var failed int
		err := row.Scan(&day, &before, &after, &failed)
		return map[string]any{"day": day, "distance_before_m": before, "distance_after_m": after, "failed_runs": failed}, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"runs": runs, "days": days})
}

// ---------------------------------------------------------------- photo to 3D

// queue3D asks for a 3D model of a public product picture (catalogue staff).
func (s *Service) queue3D(w http.ResponseWriter, r *http.Request) {
	a := auth.MustPrincipal(r)
	var id string
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		var ok bool
		if err := tx.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM media_assets WHERE id::text = $1 AND kind = 'image' AND visibility = 'public' AND status = 'ready'
			AND purpose IN ('product','hero'))`, r.PathValue("id")).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return httpx.Unprocessable("not_a_product_picture", "Choose a ready product or hero picture.")
		}
		err := tx.QueryRow(r.Context(), `INSERT INTO media3d_jobs (source_media_id, requested_by) VALUES ($1, $2) RETURNING id::text`,
			r.PathValue("id"), "admin:"+a.ID).Scan(&id)
		if db.IsUniqueViolation(err, "") {
			return httpx.Conflict("already_queued", "This picture is already being turned into 3D.")
		}
		if err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "queue_3d", Entity: "media", EntityID: r.PathValue("id")})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"job_id": id})
}

// jobs lists recent 3D jobs.
func (s *Service) jobs(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Pool.Query(r.Context(), `SELECT id::text, source_media_id::text, status, result_media_id::text, error, created_at, updated_at FROM media3d_jobs
		ORDER BY created_at DESC LIMIT 200`)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var id, src, status, errText string
		var result *string
		var created, updated time.Time
		err := row.Scan(&id, &src, &status, &result, &errText, &created, &updated)
		return map[string]any{"id": id, "source_media_id": src, "status": status, "result_media_id": result, "error": errText, "created_at": created, "updated_at": updated}, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"jobs": list})
}

// claim gives the media3d service the next queued job (or one stuck for 30 minutes) with its picture.
func (s *Service) claim(w http.ResponseWriter, r *http.Request) {
	var id, source string
	err := s.Pool.QueryRow(r.Context(), `UPDATE media3d_jobs SET status = 'running', claimed_at = now(), updated_at = now() WHERE id = (
			SELECT id FROM media3d_jobs WHERE status = 'queued' OR (status = 'running' AND claimed_at < now() - interval '30 minutes')
			ORDER BY created_at FOR UPDATE SKIP LOCKED LIMIT 1)
		RETURNING id::text, source_media_id::text`).Scan(&id, &source)
	if db.IsNoRows(err) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	data, contentType, err := s.Media.Read(r.Context(), s.Pool, source)
	if err != nil {
		_, _ = s.Pool.Exec(r.Context(), `UPDATE media3d_jobs SET status = 'failed', error = 'source picture missing', updated_at = now() WHERE id::text = $1`, id)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"job_id": id, "content_type": contentType, "picture_base64": base64.StdEncoding.EncodeToString(data)})
}

// result receives the finished GLB model (the raw file as the body). It is checked like any upload
// and saved as a public product model with the source picture as its fallback.
func (s *Service) result(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 8<<20+1))
	if err != nil {
		httpx.WriteError(w, r, httpx.BadRequest("too_large", "The model is too large (8 MB at most)."))
		return
	}
	proc, err := media.Process("model", raw)
	if err != nil {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_model", err.Error()))
		return
	}
	err = db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		var source string
		err := tx.QueryRow(r.Context(), `SELECT source_media_id::text FROM media3d_jobs WHERE id::text = $1 AND status = 'running' FOR UPDATE`, r.PathValue("id")).Scan(&source)
		if db.IsNoRows(err) {
			return httpx.NotFound("No running job.")
		}
		if err != nil {
			return err
		}
		modelID, err := s.Media.Save(r.Context(), tx, proc, "product", "admin", "media3d", nil, &source, false)
		if err != nil {
			return err
		}
		_, err = tx.Exec(r.Context(), `UPDATE media3d_jobs SET status = 'done', result_media_id = $2, updated_at = now() WHERE id::text = $1`, r.PathValue("id"), modelID)
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// fail records why a job could not be done. Body: {"error":"..."}.
func (s *Service) fail(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Error string `json:"error"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	msg := strings.TrimSpace(req.Error)
	if len([]rune(msg)) > 300 {
		msg = string([]rune(msg)[:300])
	}
	if _, err := s.Pool.Exec(r.Context(), `UPDATE media3d_jobs SET status = 'failed', error = $2, updated_at = now() WHERE id::text = $1 AND status = 'running'`,
		r.PathValue("id"), msg); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------------------------------------------------------------- the synthetic journey

// syntheticSession signs in the hidden test customer for Sentinel's order journey (MASTER_PROMPT 5.13
// addition 3) and returns the hidden test store's ids. Earlier journey sessions are closed, and the
// test item's stock is topped up, so the journey never fails for lack of stock. Only accounts marked
// synthetic can be signed in this way; 404 when the seed has not created them.
func (s *Service) syntheticSession(w http.ResponseWriter, r *http.Request) {
	var out map[string]any
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		var userID, storeID, addressID, offerID string
		var lat, lng float64
		err := tx.QueryRow(r.Context(), `SELECT u.id::text, st.id::text, a.id::text, o.id::text, ST_Y(a.location::geometry), ST_X(a.location::geometry)
			FROM users u JOIN addresses a ON a.user_id = u.id AND a.deleted_at IS NULL
			JOIN stores st ON st.is_synthetic AND st.can_sell
			JOIN offers o ON o.store_id = st.id AND o.is_active
			WHERE u.is_synthetic AND u.deleted_at IS NULL ORDER BY o.created_at LIMIT 1`).Scan(&userID, &storeID, &addressID, &offerID, &lat, &lng)
		if db.IsNoRows(err) {
			return httpx.NotFound("The synthetic test customer and store are not set up (run the seed).")
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `UPDATE sessions SET revoked_at = now(), revoke_reason = 'logout'
			WHERE subject_type = 'customer' AND subject_id::text = $1 AND revoked_at IS NULL`, userID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `INSERT INTO stock (offer_id, on_hand) VALUES ($1, 100)
			ON CONFLICT (offer_id) DO UPDATE SET on_hand = GREATEST(stock.on_hand, stock.held + 100), updated_at = now()`, offerID); err != nil {
			return err
		}
		pair, err := s.Tokens.Issue(r.Context(), tx, auth.Principal{Kind: auth.KindCustomer, ID: userID},
			auth.Device{App: auth.KindCustomer, Name: "Sentinel synthetic journey", IP: httpx.ClientIP(r, s.TrustProxy)})
		if err != nil {
			return err
		}
		out = map[string]any{"access_token": pair.AccessToken, "store_id": storeID, "address_id": addressID, "offer_id": offerID,
			"lat": lat, "lng": lng}
		return nil
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}
