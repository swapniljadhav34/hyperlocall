// Package platform serves the admin console's platform pages: settings (with sealed secrets),
// feature switches, the audit log, failed background jobs and data-protection requests.
//
// Who may do what:
//   - Platform settings: everyone in the console may read them (secrets only as "saved" and a hint);
//     only the owner may change them, because they include payment, SMS and AI keys.
//   - Feature switches and maintenance mode (switch, message, expected end): owner and ops.
//   - Audit log: owner only (it shows every admin's actions).
//   - Failed jobs: owner and ops may list and retry.
//   - Data requests: owner and support.
package platform

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/flags"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/jobs"
	"hyperlocall/internal/settings"
)

// Admin serves the platform pages.
type Admin struct {
	// Pool is the database.
	Pool *pgxpool.Pool
	// Tokens checks admin sign-in.
	Tokens *auth.Tokens
	// Settings is the settings store.
	Settings *settings.Store
	// Flags is the feature-switch reader.
	Flags *flags.Flags
	// TrustProxy makes ClientIP read X-Forwarded-For (behind Caddy only).
	TrustProxy bool
}

// Routes registers the endpoints.
func (a *Admin) Routes(mux *http.ServeMux) {
	anyAdmin := a.Tokens.Require([]string{auth.KindAdmin})
	owner := a.Tokens.Require([]string{auth.KindAdmin}, auth.RoleOwner)
	ops := a.Tokens.Require([]string{auth.KindAdmin}, auth.RoleOps)
	support := a.Tokens.Require([]string{auth.KindAdmin}, auth.RoleSupport)

	mux.Handle("GET /v1/admin/platform-settings", anyAdmin(http.HandlerFunc(a.getSettings)))
	mux.Handle("PUT /v1/admin/platform-settings", owner(http.HandlerFunc(a.putSettings)))
	mux.Handle("GET /v1/admin/flags", anyAdmin(http.HandlerFunc(a.listFlags)))
	mux.Handle("PUT /v1/admin/flags/{key}", ops(http.HandlerFunc(a.setFlag)))
	mux.Handle("GET /v1/admin/maintenance", anyAdmin(http.HandlerFunc(a.getMaintenance)))
	mux.Handle("PUT /v1/admin/maintenance", ops(http.HandlerFunc(a.putMaintenance)))
	mux.Handle("GET /v1/admin/audit", owner(http.HandlerFunc(a.listAudit)))
	mux.Handle("GET /v1/admin/jobs/failed", ops(http.HandlerFunc(a.listFailedJobs)))
	mux.Handle("POST /v1/admin/jobs/{id}/retry", ops(http.HandlerFunc(a.retryJob)))
	mux.Handle("GET /v1/admin/jobs/counts", anyAdmin(http.HandlerFunc(a.jobCounts)))
	mux.Handle("GET /v1/admin/data-requests", support(http.HandlerFunc(a.listDataRequests)))
}

// getSettings returns every setting (secrets only as "saved" and a hint).
func (a *Admin) getSettings(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"groups":           settings.Groups(),
		"settings":         a.Settings.Views(),
		"installer_only":   settings.InstallerOnly,
		"encryption_ready": a.Settings.Box != nil,
		"production":       a.Settings.Production,
	})
}

// putSettings saves changes. Body: {"values": {"key": "value"}, "clear": ["key"]}.
func (a *Admin) putSettings(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var in struct {
		Values map[string]string `json:"values"`
		Clear  []string          `json:"clear"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if len(in.Values)+len(in.Clear) > 200 {
		httpx.WriteError(w, r, httpx.BadRequest("too_many_changes", "Save at most 200 settings at once."))
		return
	}
	var changes []settings.Change
	for k, v := range in.Values {
		changes = append(changes, settings.Change{Key: k, Value: v})
	}
	for _, k := range in.Clear {
		changes = append(changes, settings.Change{Key: k, Clear: true})
	}
	if len(changes) == 0 {
		a.getSettings(w, r)
		return
	}
	err := db.WithTx(r.Context(), a.Pool, func(tx pgx.Tx) error {
		changed, err := a.Settings.Save(r.Context(), tx, changes, p.ID)
		if err != nil {
			return err
		}
		// Secret values appear only as "set" / "not set" in the audit record.
		return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: httpx.ClientIP(r, a.TrustProxy),
			Action: "update", Entity: "platform_settings", Details: map[string]any{"changed": changed}})
	})
	if err != nil {
		var apiErr *httpx.Error
		if errors.As(err, &apiErr) {
			httpx.WriteError(w, r, err)
			return
		}
		// Save's errors are plain sentences written for the owner (which value is wrong and why).
		httpx.WriteError(w, r, httpx.Unprocessable("invalid_settings", err.Error()))
		return
	}
	a.Settings.Invalidate()
	a.getSettings(w, r)
}

// listFlags returns every feature switch.
func (a *Admin) listFlags(w http.ResponseWriter, r *http.Request) {
	list, err := a.Flags.List(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"flags": list})
}

// setFlag turns one switch on or off. Body: {"enabled": true}.
func (a *Admin) setFlag(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Enabled bool `json:"enabled"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	p := auth.MustPrincipal(r)
	err := a.Flags.Set(r.Context(), r.PathValue("key"), in.Enabled, p.Actor(), httpx.ClientIP(r, a.TrustProxy))
	if errors.Is(err, flags.ErrUnknownFlag) {
		httpx.WriteError(w, r, httpx.NotFound("No such switch."))
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	a.listFlags(w, r)
}

// listAudit returns audit records, newest first, with optional filters.
func (a *Admin) listAudit(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	before, _ := strconv.ParseInt(q.Get("before"), 10, 64)
	list, err := audit.List(r.Context(), a.Pool, audit.Filter{Entity: q.Get("entity"), EntityID: q.Get("entity_id"),
		ActorID: q.Get("actor_id"), BeforeID: before, Limit: httpx.QueryInt(r, "limit", 50, 1, 200)})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"records": list})
}

// listFailedJobs returns background jobs that failed for good.
func (a *Admin) listFailedJobs(w http.ResponseWriter, r *http.Request) {
	before, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
	list, err := jobs.ListDead(r.Context(), a.Pool, before, httpx.QueryInt(r, "limit", 50, 1, 200))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"jobs": list})
}

// retryJob puts one failed job back in the queue.
func (a *Admin) retryJob(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathInt64(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	p := auth.MustPrincipal(r)
	err = db.WithTx(r.Context(), a.Pool, func(tx pgx.Tx) error {
		ok, err := jobs.RetryDead(r.Context(), tx, id)
		if err != nil {
			return err
		}
		if !ok {
			return httpx.NotFound("No such failed job.")
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: httpx.ClientIP(r, a.TrustProxy),
			Action: "retry", Entity: "job", EntityID: strconv.FormatInt(id, 10)})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// jobCounts returns how many jobs are in each state (for the Health page).
func (a *Admin) jobCounts(w http.ResponseWriter, r *http.Request) {
	counts, err := jobs.CountByStatus(r.Context(), a.Pool)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"counts": counts})
}

// dataRequest is one export or deletion request as listed in the console (no personal details).
type dataRequest struct {
	ID          int64      `json:"id"`
	UserID      string     `json:"user_id"`
	Kind        string     `json:"kind"`
	Status      string     `json:"status"`
	DueAt       time.Time  `json:"due_at"`
	Note        string     `json:"note"`
	CreatedAt   time.Time  `json:"created_at"`
	CompletedAt *time.Time `json:"completed_at,omitempty"`
}

// listDataRequests lists data-protection requests, open ones first.
func (a *Admin) listDataRequests(w http.ResponseWriter, r *http.Request) {
	rows, err := a.Pool.Query(r.Context(), `SELECT id, user_id, kind, status, due_at, note, created_at, completed_at
		FROM data_requests ORDER BY (status = 'open') DESC, due_at LIMIT $1`, httpx.QueryInt(r, "limit", 100, 1, 500))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (dataRequest, error) {
		var d dataRequest
		return d, row.Scan(&d.ID, &d.UserID, &d.Kind, &d.Status, &d.DueAt, &d.Note, &d.CreatedAt, &d.CompletedAt)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"requests": list})
}
