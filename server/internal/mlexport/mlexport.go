// Package mlexport writes clean, PII-scrubbed operational data to private R2 storage once a day, so
// models can be trained OFFLINE later (no AI service runs in production; ai/ is not deployed).
//
// What leaves the database is aggregated or reduced on purpose:
//   - no names, phones, addresses, emails, UPI IDs, free text, photos or document ids;
//   - no exact points: places are the zone id only; distances are rounded to 100 m;
//   - no person or order ids: rows are counts and sums by day, hour, zone and service;
//   - groups smaller than minGroup orders are dropped, so a rare row cannot point at one person.
//
// Datasets: orders (demand by service, zone and hour), stock_velocity (units sold per product and
// store per day), etas (promised against actual delivery minutes by zone and distance band) and
// media_meta (sizes and kinds of uploads, without owners). Each run is logged in ml_export_runs.
package mlexport

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/jobs"
	"hyperlocall/internal/perms"
	"hyperlocall/internal/settings"
)

// minGroup is the smallest group of orders a row may describe (k-anonymity floor).
const minGroup = 3

// Datasets are the exported data sets, in run order.
var Datasets = []string{"orders", "stock_velocity", "etas", "media_meta"}

// init registers the export switch.
func init() {
	settings.Register(settings.Def{Key: "mlexport.enabled", Group: "Data", Kind: settings.KindBool, Default: "false",
		Label: "Export clean data for offline model training",
		Help:  "Once a day, aggregated and PII-free data (no names, phones, addresses or exact places) is written to private storage."})
}

// Storage is where export files go (the media service's private storage: R2 in production).
type Storage interface {
	PutPrivate(ctx context.Context, key, contentType string, data []byte) error
}

// Service runs the exports.
type Service struct {
	// Pool is the database.
	Pool *pgxpool.Pool
	// Settings holds the switch.
	Settings *settings.Store
	// Store keeps the files.
	Store Storage
	// Tokens checks admin sign-in.
	Tokens *auth.Tokens
	// NewKey makes a private storage key for a file with this extension.
	NewKey func(ext string) string
}

// queries are the scrubbed SELECTs, one per dataset; $1 is the day (Asia/Kolkata). Every column is
// a count, a sum, a rounded number, a service or category key, a zone id or a product/store id
// (business records, not people).
var queries = map[string]string{
	"orders": `SELECT o.service_key, coalesce(o.zone_id, 0) AS zone_id, o.kind, o.tier,
			extract(hour FROM o.created_at AT TIME ZONE 'Asia/Kolkata')::int AS hour,
			count(*)::int AS orders, count(*) FILTER (WHERE o.status = 'cancelled')::int AS cancelled,
			sum(o.item_total_paise)::bigint AS item_total_paise, (round(avg(o.distance_m) / 100) * 100)::int AS avg_distance_m
		FROM orders o JOIN users u ON u.id = o.user_id
		WHERE (o.created_at AT TIME ZONE 'Asia/Kolkata')::date = $1 AND NOT u.is_synthetic
		GROUP BY 1, 2, 3, 4, 5 HAVING count(*) >= ` + itoa(minGroup) + ` ORDER BY 1, 2, 5`,
	"stock_velocity": `SELECT o.store_id::text AS store_id, i.product_id::text AS product_id, c.service_key, p.category_id,
			sum(i.qty)::int AS units, count(DISTINCT o.id)::int AS orders
		FROM order_items i JOIN orders o ON o.id = i.order_id JOIN products p ON p.id = i.product_id JOIN categories c ON c.id = p.category_id
		JOIN users u ON u.id = o.user_id
		WHERE (o.created_at AT TIME ZONE 'Asia/Kolkata')::date = $1 AND o.status NOT IN ('cancelled','payment_pending')
		  AND i.status IN ('ok','substituted') AND NOT u.is_synthetic
		GROUP BY 1, 2, 3, 4 HAVING count(DISTINCT o.id) >= ` + itoa(minGroup) + ` ORDER BY 1, 2`,
	"etas": `SELECT o.service_key, coalesce(o.zone_id, 0) AS zone_id, o.tier, (o.distance_m / 1000)::int AS distance_km_band,
			count(*)::int AS orders,
			round(avg(extract(epoch FROM (o.window_end - o.created_at)) / 60))::int AS promised_minutes,
			round(avg(extract(epoch FROM (o.delivered_at - o.created_at)) / 60))::int AS actual_minutes,
			count(*) FILTER (WHERE o.delivered_at > o.window_end)::int AS late
		FROM orders o JOIN users u ON u.id = o.user_id
		WHERE (o.delivered_at AT TIME ZONE 'Asia/Kolkata')::date = $1 AND o.delivered_at IS NOT NULL AND NOT u.is_synthetic
		GROUP BY 1, 2, 3, 4 HAVING count(*) >= ` + itoa(minGroup) + ` ORDER BY 1, 2, 4`,
	"media_meta": `SELECT kind, purpose, content_type, count(*)::int AS files, (avg(bytes))::int AS avg_bytes,
			(avg(width))::int AS avg_width, (avg(height))::int AS avg_height
		FROM media_assets WHERE (created_at AT TIME ZONE 'Asia/Kolkata')::date = $1 AND visibility = 'public'
		GROUP BY 1, 2, 3 ORDER BY 1, 2`,
}

// itoa formats a small fixed number into SQL (never request text).
func itoa(n int) string { return strconv.Itoa(n) }

// forbiddenColumns must never appear in an export (checked on every run, so a later edit of a query
// cannot leak personal data by mistake).
var forbiddenColumns = []string{"name", "phone", "address", "email", "vpa", "upi", "lat", "lng", "location", "user_id", "order_id",
	"note", "instructions", "photo", "document", "gstin", "pan", "code"}

// Export writes one dataset for one day and logs the run. It returns how many rows were written.
func (s *Service) Export(ctx context.Context, dataset string, day time.Time) (int, error) {
	q, ok := queries[dataset]
	if !ok {
		return 0, httpx.Unprocessable("unknown_dataset", "Unknown dataset.")
	}
	rows, err := s.Pool.Query(ctx, q, day.Format("2006-01-02"))
	if err != nil {
		return 0, s.logRun(ctx, dataset, day, 0, "", err)
	}
	maps, err := pgx.CollectRows(rows, pgx.RowToMap)
	if err != nil {
		return 0, s.logRun(ctx, dataset, day, 0, "", err)
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	for _, m := range maps {
		for col := range m {
			if Forbidden(col) {
				return 0, s.logRun(ctx, dataset, day, 0, "", errLeak{col})
			}
		}
		if err := enc.Encode(m); err != nil {
			return 0, err
		}
	}
	key := ""
	if len(maps) > 0 {
		key = s.NewKey("json")
		if err := s.Store.PutPrivate(ctx, key, "application/x-ndjson", buf.Bytes()); err != nil {
			return 0, s.logRun(ctx, dataset, day, 0, "", err)
		}
	}
	return len(maps), s.logRun(ctx, dataset, day, len(maps), key, nil)
}

// errLeak stops an export whose query returned a column that may hold personal data.
type errLeak struct{ col string }

func (e errLeak) Error() string { return "refused: column " + e.col + " may hold personal data" }

// Forbidden reports whether a column name looks like personal data (a whole word of the name).
func Forbidden(col string) bool {
	words := bytes.FieldsFunc([]byte(col), func(r rune) bool { return r == '_' })
	for _, w := range words {
		if slices.Contains(forbiddenColumns, string(w)) {
			return true
		}
	}
	return slices.Contains(forbiddenColumns, col)
}

// logRun records a run (replacing an earlier run of the same day) and passes runErr on.
func (s *Service) logRun(ctx context.Context, dataset string, day time.Time, n int, key string, runErr error) error {
	status, detail := "done", ""
	if runErr != nil {
		status, detail = "failed", runErr.Error()
		if len(detail) > 300 {
			detail = detail[:300]
		}
	}
	if _, err := s.Pool.Exec(ctx, `INSERT INTO ml_export_runs (dataset, day, rows, storage_key, status, detail) VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (dataset, day) DO UPDATE SET rows = $3, storage_key = $4, status = $5, detail = $6, created_at = now()`,
		dataset, day.Format("2006-01-02"), n, key, status, detail); err != nil {
		return err
	}
	return runErr
}

// RunDay exports every dataset for a day.
func (s *Service) RunDay(ctx context.Context, day time.Time) error {
	for _, d := range Datasets {
		if _, err := s.Export(ctx, d, day); err != nil {
			return err
		}
	}
	return nil
}

// RegisterJobs adds the daily export of yesterday (when switched on).
func (s *Service) RegisterJobs(w *jobs.Worker) []jobs.Periodic {
	w.Handle("mlexport.daily", func(ctx context.Context, _ json.RawMessage) error {
		if !s.Settings.Bool("mlexport.enabled") {
			return nil
		}
		ist := time.FixedZone("IST", 5*3600+1800)
		return s.RunDay(ctx, time.Now().In(ist).AddDate(0, 0, -1))
	})
	return []jobs.Periodic{{Kind: "mlexport.daily", Every: 24 * time.Hour}}
}

// Routes registers the owner's view of the export log and a manual run for one day.
func (s *Service) Routes(mux *http.ServeMux) {
	read := perms.AdminRoute(s.Tokens, perms.AdminReadOnly)
	mux.Handle("GET /v1/admin/ml-exports", read(http.HandlerFunc(s.list)))
	mux.Handle("POST /v1/admin/ml-exports/run", read(http.HandlerFunc(s.run)))
}

// list shows the latest runs.
func (s *Service) list(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Pool.Query(r.Context(), `SELECT dataset, to_char(day, 'YYYY-MM-DD'), rows, status, detail, created_at FROM ml_export_runs
		ORDER BY day DESC, dataset LIMIT 120`)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var dataset, day, status, detail string
		var n int
		var at time.Time
		err := row.Scan(&dataset, &day, &n, &status, &detail, &at)
		return map[string]any{"dataset": dataset, "day": day, "rows": n, "status": status, "detail": detail, "at": at}, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"runs": list, "enabled": s.Settings.Bool("mlexport.enabled")})
}

// run exports one day now (owner only). Body: {"day":"2026-12-01"}.
func (s *Service) run(w http.ResponseWriter, r *http.Request) {
	if auth.MustPrincipal(r).Role != auth.RoleOwner {
		httpx.WriteError(w, r, httpx.Forbidden("Only the owner can run a data export."))
		return
	}
	var in struct {
		Day string `json:"day"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	day, err := time.Parse("2006-01-02", in.Day)
	if err != nil || day.After(time.Now()) {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_day", "Give a past day as YYYY-MM-DD."))
		return
	}
	if err := s.RunDay(r.Context(), day); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
