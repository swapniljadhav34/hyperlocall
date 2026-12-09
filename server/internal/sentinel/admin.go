package sentinel

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/ai"
	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/flags"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/settings"
)

// Admin serves the "AI operations" screens of the admin console.
type Admin struct {
	Store      *Store
	Tokens     *auth.Tokens
	TrustProxy bool
	// Production refuses a local model on this server itself (it would slow the customer apps).
	Production bool
	// NewProvider builds an AI client for "Test connection" and "Load models" (replaceable in tests).
	NewProvider func(ai.Settings) (ai.Provider, error)
	// Settings holds the Big-AI limits (sentinel.ai_*) for the manual incident analysis.
	Settings *settings.Store
	// Flags turns service switches and maintenance mode on and off from an incident.
	Flags *flags.Flags
}

// Routes registers the endpoints. Changing settings and acting on incidents are owner-only;
// operations staff can watch.
func (a *Admin) Routes(mux *http.ServeMux) {
	if a.NewProvider == nil {
		a.NewProvider = func(s ai.Settings) (ai.Provider, error) { return ai.New(s, nil) }
	}
	owner := a.Tokens.Require([]string{auth.KindAdmin}, "owner-only")
	watch := a.Tokens.Require([]string{auth.KindAdmin}, "ops")
	h := func(mw httpx.Middleware, fn http.HandlerFunc) http.Handler { return mw(fn) }

	mux.Handle("GET /v1/admin/ai/settings", h(owner, a.getSettings))
	mux.Handle("PUT /v1/admin/ai/settings", h(owner, a.putSettings))
	mux.Handle("POST /v1/admin/ai/test", h(owner, a.testConnection))
	mux.Handle("POST /v1/admin/ai/models", h(owner, a.listModels))
	mux.Handle("POST /v1/admin/ai/discover", h(owner, a.discover))
	mux.Handle("GET /v1/admin/ai/status", h(watch, a.status))
	mux.Handle("GET /v1/admin/ai/incidents", h(watch, a.incidents))

	// Step 6: incident actions. One manual AI analysis, and three safe actions (analyze.go).
	mux.Handle("GET /v1/admin/incidents/{id}", h(watch, a.incidentDetail))
	mux.Handle("POST /v1/admin/incidents/{id}/analyze-ai", h(owner, a.analyzeIncident))
	mux.Handle("POST /v1/admin/incidents/{id}/toggle-service-flag", h(owner, a.toggleServiceFlag))
	mux.Handle("POST /v1/admin/incidents/{id}/enable-maintenance-mode", h(owner, a.maintenanceMode))
	mux.Handle("POST /v1/admin/incidents/{id}/mark-incident-resolved", h(owner, a.markResolved))

	// AI spend, app crash reports and the owners' inbox.
	mux.Handle("GET /v1/admin/ai/spend", h(watch, a.spend))
	mux.Handle("GET /v1/admin/crashes", h(watch, a.crashes))
	anyAdmin := a.Tokens.Require([]string{auth.KindAdmin})
	mux.Handle("GET /v1/admin/inbox", h(anyAdmin, a.inbox))
	mux.Handle("POST /v1/admin/inbox/{id}/read", h(anyAdmin, a.readInbox))
}

// log writes one audit record for an admin's change.
func (a *Admin) log(r *http.Request, tx pgx.Tx, p auth.Principal, action, entity, id string, details any) error {
	return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: a.ip(r), Action: action, Entity: entity, EntityID: id, Details: details})
}

// ip returns the caller's address for the audit log.
func (a *Admin) ip(r *http.Request) string { return httpx.ClientIP(r, a.TrustProxy) }

// settingsView is the settings as shown to the browser. The API key itself is never sent.
type settingsView struct {
	Provider         string           `json:"provider"`
	Model            string           `json:"model"`
	BaseURL          string           `json:"base_url"`
	Effort           string           `json:"effort"`
	Mode             string           `json:"mode"`
	IdleCheckSeconds int              `json:"idle_check_seconds"`
	Checks           []Check          `json:"checks"`
	AlertWebhookURL  string           `json:"alert_webhook_url"`
	APIKeyHint       string           `json:"api_key_hint"`
	APIKeySaved      bool             `json:"api_key_saved"`
	UpdatedBy        string           `json:"updated_by"`
	UpdatedAt        time.Time        `json:"updated_at"`
	PaisePerUSD      int64            `json:"paise_per_usd"`
	Prices           map[string]Price `json:"prices"`
	AlertInbox       bool             `json:"alert_inbox"`
	AlertWhatsApp    bool             `json:"alert_whatsapp"`
}

// view converts a Config for the browser.
func view(c Config) settingsView {
	return settingsView{Provider: c.AI.Provider, Model: c.AI.Model, BaseURL: c.AI.BaseURL, Effort: c.AI.Effort,
		Mode: c.Mode, IdleCheckSeconds: c.IdleCheckSeconds, Checks: c.Checks, AlertWebhookURL: c.AlertWebhookURL,
		APIKeyHint: c.APIKeyHint, APIKeySaved: c.APIKeyHint != "", UpdatedBy: c.UpdatedBy, UpdatedAt: c.UpdatedAt,
		PaisePerUSD: c.PaisePerUSD, Prices: c.Prices, AlertInbox: c.AlertInbox, AlertWhatsApp: c.AlertWhatsApp}
}

// getSettings returns the settings plus the choices the screen offers.
func (a *Admin) getSettings(w http.ResponseWriter, r *http.Request) {
	cfg, err := a.Store.LoadConfig(r.Context())
	keyProblem := ""
	if err != nil {
		// Still show the screen so the owner can fix the problem (for example re-enter the key).
		keyProblem = err.Error()
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"settings":         view(cfg),
		"encryption_ready": a.Store.Box != nil,
		"problem":          keyProblem,
		"options": map[string]any{
			"providers":         ai.Providers,
			"default_models":    ai.DefaultModels,
			"default_base_urls": ai.DefaultBaseURLs,
			"efforts":           ai.EffortLevels,
			"modes":             Modes,
			"check_types":       CheckTypes,
		},
	})
}

// settingsInput is what the browser sends to save settings.
type settingsInput struct {
	settingsView
	APIKey      *string `json:"api_key"`       // nil = keep the saved key
	ClearAPIKey bool    `json:"clear_api_key"` // true = remove the saved key
}

// putSettings validates and saves the settings. The AI model is optional: it is used only when an
// owner asks for an incident analysis.
func (a *Admin) putSettings(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var in settingsInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	saved, _ := a.Store.LoadConfig(r.Context())
	cfg := Config{
		AI:   ai.Settings{Provider: in.Provider, Model: in.Model, BaseURL: in.BaseURL, Effort: in.Effort},
		Mode: in.Mode, IdleCheckSeconds: in.IdleCheckSeconds, Checks: in.Checks, AlertWebhookURL: strings.TrimSpace(in.AlertWebhookURL),
		PaisePerUSD: in.PaisePerUSD, Prices: in.Prices, AlertInbox: in.AlertInbox, AlertWhatsApp: in.AlertWhatsApp,
	}
	if cfg.Prices == nil {
		cfg.Prices = saved.Prices
	}
	if cfg.PaisePerUSD == 0 {
		cfg.PaisePerUSD = saved.PaisePerUSD
	}
	var newKey *string
	switch {
	case in.ClearAPIKey:
		empty := ""
		newKey = &empty
	case in.APIKey != nil && strings.TrimSpace(*in.APIKey) != "":
		k := strings.TrimSpace(*in.APIKey)
		newKey = &k
		cfg.AI.APIKey = k
	default:
		// Keep the saved key, but only if it belongs to the same provider.
		if saved.AI.Provider == in.Provider {
			cfg.AI.APIKey = saved.AI.APIKey
		}
	}
	if cfg.AI.Provider != "" {
		if err := cfg.AI.Validate(); err != nil {
			httpx.WriteError(w, r, httpx.Unprocessable("invalid_ai_settings", err.Error()))
			return
		}
	}
	if err := ValidateConfig(&cfg); err != nil {
		httpx.WriteError(w, r, httpx.Unprocessable("invalid_settings", err.Error()))
		return
	}
	if a.Production {
		if err := notOnThisServer(r.Context(), cfg.AI); err != nil {
			httpx.WriteError(w, r, httpx.Unprocessable("local_model_on_server", err.Error()))
			return
		}
	}
	err := db.WithTx(r.Context(), a.Store.Pool, func(tx pgx.Tx) error {
		if err := a.Store.SaveConfig(r.Context(), tx, cfg, newKey, p.ID); err != nil {
			return err
		}
		return a.log(r, tx, p, "update", "ai_settings", "1", map[string]any{
			"provider": cfg.AI.Provider, "model": cfg.AI.Model, "mode": cfg.Mode, "key_changed": newKey != nil})
	})
	if err != nil {
		httpx.WriteError(w, r, httpx.Unprocessable("save_failed", err.Error()))
		return
	}
	a.getSettings(w, r)
}

// testConnection sends one tiny request with the saved settings.
func (a *Admin) testConnection(w http.ResponseWriter, r *http.Request) {
	cfg, err := a.Store.LoadConfig(r.Context())
	if err != nil {
		httpx.WriteError(w, r, httpx.Unprocessable("settings_problem", err.Error()))
		return
	}
	which := cfg.AI
	if err := which.Validate(); err != nil {
		httpx.WriteError(w, r, httpx.Unprocessable("invalid_ai_settings", err.Error()))
		return
	}
	provider, err := a.NewProvider(which)
	if err != nil {
		httpx.WriteError(w, r, httpx.Unprocessable("invalid_ai_settings", err.Error()))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	start := time.Now()
	resp, err := provider.Chat(ctx, ai.Request{MaxTokens: 2000,
		Messages: []ai.Message{{Role: ai.RoleUser, Text: "This is a connection test. Reply with the single word: ready"}}})
	red := NewRedactor(cfg.AI.APIKey)
	if err != nil {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": false, "error": red.Clean(err.Error())})
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "reply": clipText(resp.Message.Text, 200),
		"provider": provider.Name(), "model": provider.Model(), "latency_ms": time.Since(start).Milliseconds()})
}

// listModels asks a provider which models it offers. A blank key reuses the saved one.
func (a *Admin) listModels(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Provider string `json:"provider"`
		BaseURL  string `json:"base_url"`
		APIKey   string `json:"api_key"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	saved, _ := a.Store.LoadConfig(r.Context())
	s := ai.Settings{Provider: in.Provider, Model: "listing", BaseURL: in.BaseURL, APIKey: strings.TrimSpace(in.APIKey)}
	if s.APIKey == "" && saved.AI.Provider == in.Provider {
		s.APIKey = saved.AI.APIKey
	}
	if err := s.Validate(); err != nil {
		httpx.WriteError(w, r, httpx.Unprocessable("invalid_ai_settings", err.Error()))
		return
	}
	provider, err := a.NewProvider(s)
	if err != nil {
		httpx.WriteError(w, r, httpx.Unprocessable("invalid_ai_settings", err.Error()))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	models, err := provider.ListModels(ctx)
	if err != nil {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"models": []string{}, "error": NewRedactor(s.APIKey).Clean(err.Error())})
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"models": models})
}

// discover looks for local model servers on this machine or a private network host.
func (a *Admin) discover(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Host string `json:"host"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	found, err := ai.Discover(ctx, in.Host)
	if err != nil {
		httpx.WriteError(w, r, httpx.BadRequest("bad_host", err.Error()))
		return
	}
	if found == nil {
		found = []ai.LocalServer{}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"servers": found})
}

// status shows whether the watchdog is alive and what it is doing.
func (a *Admin) status(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	out := map[string]any{"alive": false}
	var seen time.Time
	var state, detail, host string
	if err := a.Store.Pool.QueryRow(ctx, `SELECT seen_at, state, detail, host FROM ai_heartbeat WHERE id = 1`).
		Scan(&seen, &state, &detail, &host); err == nil {
		out["alive"] = time.Since(seen) < 3*time.Minute
		out["seen_at"], out["state"], out["detail"], out["host"] = seen, state, detail, host
	}
	cfg, _ := a.Store.LoadConfig(ctx)
	used, _ := a.Store.UsageToday(ctx)
	out["mode"], out["provider"], out["model"] = cfg.Mode, cfg.AI.Provider, cfg.AI.Model
	out["tokens_today"] = used
	spent, _ := a.Store.SpendThisMonth(ctx)
	out["spent_this_month_paise"] = spent
	var open int
	_ = a.Store.Pool.QueryRow(ctx, `SELECT count(*) FROM ai_incidents WHERE status = 'open'`).Scan(&open)
	out["open_incidents"] = open
	httpx.WriteJSON(w, http.StatusOK, out)
}

// incidents lists recent incidents.
func (a *Admin) incidents(w http.ResponseWriter, r *http.Request) {
	rows, err := a.Store.Pool.Query(r.Context(), `SELECT id, check_name, summary, evidence, status, severity, failures, opened_at, last_seen_at,
		resolved_at, analyzed_at IS NOT NULL FROM ai_incidents ORDER BY opened_at DESC LIMIT 100`)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	type incident struct {
		ID         int64      `json:"id"`
		Check      string     `json:"check"`
		Summary    string     `json:"summary"`
		Evidence   string     `json:"evidence"`
		Status     string     `json:"status"`
		Severity   string     `json:"severity"`
		Failures   int        `json:"failures"`
		OpenedAt   time.Time  `json:"opened_at"`
		LastSeenAt time.Time  `json:"last_seen_at"`
		ResolvedAt *time.Time `json:"resolved_at"`
		Analyzed   bool       `json:"analyzed"`
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (incident, error) {
		var i incident
		return i, row.Scan(&i.ID, &i.Check, &i.Summary, &i.Evidence, &i.Status, &i.Severity, &i.Failures, &i.OpenedAt, &i.LastSeenAt,
			&i.ResolvedAt, &i.Analyzed)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"incidents": list})
}
