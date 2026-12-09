package sentinel

// The operations panel: AI spend (only the owners' manual incident analyses cost anything), app
// crash reports and the owners' console inbox.

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/ai"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/httpx"
)

// spend shows this month's AI spend, today's daily budget and the last 31 days.
func (a *Admin) spend(w http.ResponseWriter, r *http.Request) {
	spent, err := a.Store.SpendThisMonth(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	rows, err := a.Store.Pool.Query(r.Context(), `SELECT day, input_tokens, output_tokens, model_calls, (cost_millipaise + 999) / 1000
		FROM ai_usage_daily WHERE day > CURRENT_DATE - 31 ORDER BY day DESC`)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	days, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var day time.Time
		var in, out, paise int64
		var calls int
		err := row.Scan(&day, &in, &out, &calls, &paise)
		return map[string]any{"day": day.Format("2006-01-02"), "input_tokens": in, "output_tokens": out, "model_calls": calls, "cost_paise": paise}, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	// today is the console's budget meter; a settings problem (for example a key that no longer
	// decrypts) still shows the meter, with no model.
	cfg, _ := a.Store.LoadConfig(r.Context())
	today, err := a.budget(r.Context(), cfg)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"spent_this_month_paise": spent, "daily_budget_paise": today.DailyPaise,
		"today": today, "days": days})
}

// crashes lists app crash groups seen recently.
func (a *Admin) crashes(w http.ResponseWriter, r *http.Request) {
	rows, err := a.Store.Pool.Query(r.Context(), `SELECT fingerprint, app, version, platform, message, stack, count, first_seen, last_seen
		FROM crash_reports ORDER BY last_seen DESC LIMIT 200`)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var fp, app, version, platform, message, stack string
		var count int64
		var first, last time.Time
		err := row.Scan(&fp, &app, &version, &platform, &message, &stack, &count, &first, &last)
		return map[string]any{"fingerprint": fp, "app": app, "version": version, "platform": platform, "message": message, "stack": stack,
			"count": count, "first_seen": first, "last_seen": last}, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"crashes": list})
}

// inbox lists the signed-in admin's alerts (newest first).
func (a *Admin) inbox(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	rows, err := a.Store.Pool.Query(r.Context(), `SELECT id, kind, title, body, created_at, read_at FROM admin_inbox WHERE admin_id::text = $1
		ORDER BY id DESC LIMIT 100`, p.ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var id int64
		var kind, title, body string
		var at time.Time
		var read *time.Time
		err := row.Scan(&id, &kind, &title, &body, &at, &read)
		return map[string]any{"id": id, "kind": kind, "title": title, "body": body, "created_at": at, "read_at": read}, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": list})
}

// readInbox marks one of the admin's own alerts as read.
func (a *Admin) readInbox(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		httpx.WriteError(w, r, httpx.NotFound("Not found."))
		return
	}
	tag, err := a.Store.Pool.Exec(r.Context(), `UPDATE admin_inbox SET read_at = coalesce(read_at, now()) WHERE id = $1 AND admin_id::text = $2`, id, p.ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.WriteError(w, r, httpx.NotFound("Not found."))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// notOnThisServer refuses a local model running on the production server itself: it would slow the
// customer apps (5.13). A local model must be on another machine on the private network.
func notOnThisServer(ctx context.Context, s ai.Settings) error {
	if s.Provider != ai.ProviderLocal || s.BaseURL == "" {
		return nil
	}
	u, err := url.Parse(s.BaseURL)
	if err != nil {
		return err
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, u.Hostname())
	if err != nil {
		return nil // not resolvable now: the model cannot run here either; the run will wait or switch
	}
	for _, ip := range ips {
		if ip.IP.IsLoopback() {
			return errors.New("a local model must not run on the production server (it would slow the apps); use a PC or spare machine on the private network")
		}
	}
	return nil
}
