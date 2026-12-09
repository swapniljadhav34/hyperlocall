package sentinel

// The owner's incident actions (MASTER_PROMPT 5.20 step 6): one manual Big-AI analysis of an
// incident (one model call, no tools, nothing changed by it), and three safe actions a person
// takes: turn a service switch on or off, turn maintenance mode on or off, and mark the incident
// resolved. Every action is owner-only and written to the audit log.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/ai"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/flags"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/settings"
)

// SafeActions are the only actions an analysis may suggest; a person still presses the button.
var SafeActions = []string{"none", "toggle_service_flag", "enable_maintenance_mode", "mark_incident_resolved"}

// maintenanceFlag is the switch that pauses new orders and bookings (app.go).
const maintenanceFlag = "maintenance_mode"

// analyzeLock keeps analyses one at a time, so two clicks cannot both pass the daily budget.
const analyzeLock = 5_20_06

// charsPerToken is a cautious guess of characters per token, used to cut the bundle to fit.
const charsPerToken = 3

// analysisPrompt tells the model what to return. It gets no tools and cannot change anything.
const analysisPrompt = `You are reviewing one production incident of HyperLocall, a delivery platform (Go API, PostgreSQL, Valkey).
You get the incident bundle as JSON. Secrets and personal data were removed before you saw it.
Answer with one JSON object only, no other text:
{"root_cause": "what most likely happened, in plain words, at most 8 sentences",
 "suggested_diff": "a unified diff or step list for an engineer to review, or an empty string",
 "safe_action": one of "none", "toggle_service_flag", "enable_maintenance_mode", "mark_incident_resolved"}
Nothing you suggest is applied automatically: a person reads it and decides.`

// incidentID reads the {id} path value.
func incidentID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, httpx.NotFound("Incident not found.")
	}
	return id, nil
}

// incidentDetail shows one incident with its bundle and any analysis.
func (a *Admin) incidentDetail(w http.ResponseWriter, r *http.Request) {
	id, err := incidentID(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var out struct {
		ID            int64           `json:"id"`
		Check         string          `json:"check"`
		Summary       string          `json:"summary"`
		Evidence      string          `json:"evidence"`
		Status        string          `json:"status"`
		Severity      string          `json:"severity"`
		Failures      int             `json:"failures"`
		OpenedAt      time.Time       `json:"opened_at"`
		LastSeenAt    time.Time       `json:"last_seen_at"`
		ResolvedAt    *time.Time      `json:"resolved_at"`
		Bundle        json.RawMessage `json:"bundle"`
		BundleKey     string          `json:"bundle_key"`
		RootCause     string          `json:"root_cause"`
		SuggestedDiff string          `json:"suggested_diff"`
		SafeAction    string          `json:"safe_action"`
		TokensUsed    int             `json:"tokens_used"`
		AnalyzedAt    *time.Time      `json:"analyzed_at"`
		AnalyzedBy    string          `json:"analyzed_by"`
	}
	var bundle []byte
	err = a.Store.Pool.QueryRow(r.Context(), `SELECT id, check_name, summary, evidence, status, severity, failures, opened_at, last_seen_at,
		resolved_at, bundle, bundle_key, root_cause, suggested_diff, safe_action, tokens_used, analyzed_at, analyzed_by
		FROM ai_incidents WHERE id = $1`, id).Scan(&out.ID, &out.Check, &out.Summary, &out.Evidence, &out.Status, &out.Severity,
		&out.Failures, &out.OpenedAt, &out.LastSeenAt, &out.ResolvedAt, &bundle, &out.BundleKey, &out.RootCause, &out.SuggestedDiff,
		&out.SafeAction, &out.TokensUsed, &out.AnalyzedAt, &out.AnalyzedBy)
	if db.IsNoRows(err) {
		httpx.WriteError(w, r, httpx.NotFound("Incident not found."))
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if len(bundle) > 0 {
		out.Bundle = bundle
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// analysis is the model's answer.
type analysis struct {
	RootCause     string `json:"root_cause"`
	SuggestedDiff string `json:"suggested_diff"`
	SafeAction    string `json:"safe_action"`
}

// analyzeIncident asks the configured AI model for one opinion on one incident, within the token
// limits and the daily rupee budget. The bundle is cleaned again before it leaves the server.
func (a *Admin) analyzeIncident(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	ctx := r.Context()
	id, err := incidentID(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if a.Settings == nil || a.Settings.Text("sentinel.ai_mode") != AIModeManual {
		httpx.WriteError(w, r, httpx.Conflict("ai_off", "Big-AI analysis is switched off in the Sentinel settings."))
		return
	}
	var check, summary, evidence string
	var bundle []byte
	err = a.Store.Pool.QueryRow(ctx, `SELECT check_name, summary, evidence, bundle FROM ai_incidents WHERE id = $1`, id).
		Scan(&check, &summary, &evidence, &bundle)
	if db.IsNoRows(err) {
		httpx.WriteError(w, r, httpx.NotFound("Incident not found."))
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	cfg, err := a.Store.LoadConfig(ctx)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if cfg.AI.Provider == "" || cfg.AI.Model == "" {
		httpx.WriteError(w, r, httpx.Unprocessable("no_ai_model", "Choose an AI provider and model on the AI settings screen first."))
		return
	}

	// One analysis at a time (across API servers), so the budget check below cannot be raced.
	conn, err := a.Store.Pool.Acquire(ctx)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	defer conn.Release()
	var locked bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, analyzeLock).Scan(&locked); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if !locked {
		httpx.WriteError(w, r, httpx.Conflict("busy", "Another analysis is running. Try again in a minute."))
		return
	}
	defer func() { _, _ = conn.Exec(context.WithoutCancel(ctx), `SELECT pg_advisory_unlock($1)`, analyzeLock) }()

	maxIn, maxOut := int(a.Settings.Int("sentinel.ai_max_input_tokens")), int(a.Settings.Int("sentinel.ai_max_output_tokens"))
	b, err := a.budget(ctx, cfg)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if !b.fits {
		httpx.WriteError(w, r, httpx.Conflict("ai_budget_reached",
			"Today's AI budget would be passed by this analysis. Raise it in the Sentinel settings or try tomorrow."))
		return
	}

	red := NewRedactor(append([]string{cfg.AI.APIKey}, secretValues(a.Settings)...)...)
	input := string(bundle)
	if len(bundle) == 0 {
		input = mustJSON(map[string]string{"check": check, "summary": summary, "evidence": evidence})
	}
	input = clipText(red.Clean(input), maxIn*charsPerToken)

	provider, err := a.NewProvider(cfg.AI)
	if err != nil {
		httpx.WriteError(w, r, httpx.Unprocessable("ai_unavailable", "The AI provider could not be set up: "+red.Clean(err.Error())))
		return
	}
	callCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	resp, err := provider.Chat(callCtx, ai.Request{System: analysisPrompt, MaxTokens: maxOut,
		Messages: []ai.Message{{Role: ai.RoleUser, Text: input}}})
	cancel()
	if err != nil {
		httpx.WriteError(w, r, httpx.Unprocessable("ai_failed", "The AI provider did not answer: "+clipText(red.Clean(err.Error()), 300)))
		return
	}
	a.Store.AddUsage(context.WithoutCancel(ctx), resp.InputTokens, resp.OutputTokens,
		cfg.CostMillipaise(cfg.AI.Model, resp.InputTokens, resp.OutputTokens))

	result := parseAnalysis(red.Clean(resp.Message.Text))
	tokens := resp.InputTokens + resp.OutputTokens
	err = db.WithTx(ctx, a.Store.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE ai_incidents SET root_cause = $2, suggested_diff = $3, safe_action = $4, tokens_used = tokens_used + $5,
			analyzed_at = now(), analyzed_by = $6 WHERE id = $1`, id, result.RootCause, result.SuggestedDiff, result.SafeAction, tokens, p.ID); err != nil {
			return err
		}
		return a.log(r, tx, p, "analyze", "ai_incident", strconv.FormatInt(id, 10),
			map[string]any{"model": cfg.AI.Model, "input_tokens": resp.InputTokens, "output_tokens": resp.OutputTokens})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"root_cause": result.RootCause, "suggested_diff": result.SuggestedDiff,
		"safe_action": result.SafeAction, "tokens_used": tokens})
}

// Budget is today's Big-AI budget as the console's meter shows it. The button uses the same numbers
// the analysis itself checks, so the meter can never promise an analysis the server then refuses.
type Budget struct {
	// Mode is sentinel.ai_mode: "manual_only" or "off".
	Mode string `json:"ai_mode"`
	// Model is the chosen model ("" when none is set up yet).
	Model string `json:"model"`
	// DailyPaise is today's limit (sentinel.ai_daily_budget_paise).
	DailyPaise int64 `json:"daily_budget_paise"`
	// SpentTodayPaise is what today's analyses cost so far (rounded up).
	SpentTodayPaise int64 `json:"spent_today_paise"`
	// WorstCasePaise is what one analysis may cost at most: every allowed input and output token.
	WorstCasePaise int64 `json:"analysis_worst_case_paise"`
	// CanAnalyze is true when an owner pressing "Run AI analysis" now would be allowed.
	CanAnalyze bool `json:"can_analyze"`
	// Blocked says why not: "ai_off", "no_ai_model" or "ai_budget_reached" ("" when allowed).
	Blocked string `json:"blocked"`
	// fits is true when the worst case fits in what is left of today's budget.
	fits bool
}

// toPaise rounds millipaise up to whole paise (a meter must never show less than was spent).
func toPaise(millipaise int64) int64 { return (millipaise + 999) / 1000 }

// budget works out today's budget state for the configured model.
func (a *Admin) budget(ctx context.Context, cfg Config) (Budget, error) {
	b := Budget{Model: cfg.AI.Model}
	if a.Settings == nil {
		b.Blocked = "ai_off"
		return b, nil
	}
	b.Mode = a.Settings.Text("sentinel.ai_mode")
	maxIn, maxOut := int(a.Settings.Int("sentinel.ai_max_input_tokens")), int(a.Settings.Int("sentinel.ai_max_output_tokens"))
	budgetMilli := a.Settings.Int("sentinel.ai_daily_budget_paise") * 1000
	var spentMilli int64
	if err := a.Store.Pool.QueryRow(ctx, `SELECT coalesce(sum(cost_millipaise), 0) FROM ai_usage_daily WHERE day = CURRENT_DATE`).Scan(&spentMilli); err != nil {
		return b, err
	}
	worstMilli := cfg.CostMillipaise(cfg.AI.Model, maxIn, maxOut)
	b.DailyPaise, b.SpentTodayPaise, b.WorstCasePaise = budgetMilli/1000, toPaise(spentMilli), toPaise(worstMilli)
	// The worst case (every allowed token) must fit in what is left of today's budget.
	b.fits = budgetMilli > 0 && spentMilli+worstMilli <= budgetMilli
	switch {
	case b.Mode != AIModeManual:
		b.Blocked = "ai_off"
	case cfg.AI.Provider == "" || cfg.AI.Model == "":
		b.Blocked = "no_ai_model"
	case !b.fits:
		b.Blocked = "ai_budget_reached"
	}
	b.CanAnalyze = b.Blocked == ""
	return b, nil
}

// parseAnalysis reads the model's JSON answer. Anything it cannot read becomes the root cause
// text, and a safe action outside the allowed list becomes "none".
func parseAnalysis(text string) analysis {
	var out analysis
	start, end := strings.Index(text, "{"), strings.LastIndex(text, "}")
	if start < 0 || end <= start || json.Unmarshal([]byte(text[start:end+1]), &out) != nil {
		out = analysis{RootCause: strings.TrimSpace(text)}
	}
	out.RootCause, out.SuggestedDiff = clipText(out.RootCause, 8000), clipText(out.SuggestedDiff, 30000)
	if !contains(SafeActions, out.SafeAction) {
		out.SafeAction = "none"
	}
	return out
}

// mustJSON encodes v (used for small maps that always encode).
func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// secretValues returns every saved secret platform setting, so redactors hide them anywhere.
func secretValues(st *settings.Store) []string {
	if st == nil {
		return nil
	}
	var out []string
	for _, v := range st.Views() {
		if v.Kind == settings.KindSecret {
			out = append(out, st.Secret(v.Key))
		}
	}
	return out
}

// incidentExists answers 404 for an unknown incident (the safe actions are tied to one).
func (a *Admin) incidentExists(ctx context.Context, id int64) error {
	var one int
	err := a.Store.Pool.QueryRow(ctx, `SELECT 1 FROM ai_incidents WHERE id = $1`, id).Scan(&one)
	if db.IsNoRows(err) {
		return httpx.NotFound("Incident not found.")
	}
	return err
}

// setFlag changes one switch with the incident noted in the audit log.
func (a *Admin) setFlag(w http.ResponseWriter, r *http.Request, id int64, key string, enabled bool) {
	p := auth.MustPrincipal(r)
	if a.Flags == nil {
		httpx.WriteError(w, r, httpx.Conflict("flags_unavailable", "Feature switches are not available here."))
		return
	}
	err := a.Flags.Set(r.Context(), key, enabled, p.Actor(), a.ip(r))
	if errors.Is(err, flags.ErrUnknownFlag) {
		httpx.WriteError(w, r, httpx.NotFound("No such switch."))
		return
	}
	if err == nil {
		err = db.WithTx(r.Context(), a.Store.Pool, func(tx pgx.Tx) error {
			return a.log(r, tx, p, "incident_action", "ai_incident", strconv.FormatInt(id, 10),
				map[string]any{"switch": key, "enabled": enabled})
		})
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"key": key, "enabled": enabled})
}

// toggleServiceFlag turns one feature switch on or off from an incident.
func (a *Admin) toggleServiceFlag(w http.ResponseWriter, r *http.Request) {
	id, err := incidentID(r)
	if err == nil {
		err = a.incidentExists(r.Context(), id)
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var in struct {
		Key     string `json:"key"`
		Enabled *bool  `json:"enabled"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.Key == "" || in.Enabled == nil || in.Key == maintenanceFlag {
		httpx.WriteError(w, r, httpx.Unprocessable("invalid_switch", "Give a switch key and enabled true or false (maintenance mode has its own button)."))
		return
	}
	a.setFlag(w, r, id, in.Key, *in.Enabled)
}

// maintenanceMode turns maintenance mode on or off: new orders and bookings pause, the rest works.
func (a *Admin) maintenanceMode(w http.ResponseWriter, r *http.Request) {
	id, err := incidentID(r)
	if err == nil {
		err = a.incidentExists(r.Context(), id)
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var in struct {
		Enabled *bool `json:"enabled"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.Enabled == nil {
		httpx.WriteError(w, r, httpx.Unprocessable("invalid_input", "Say enabled true or false."))
		return
	}
	a.setFlag(w, r, id, maintenanceFlag, *in.Enabled)
}

// markResolved closes an open incident by hand. If the check still fails, Sentinel opens a new one.
func (a *Admin) markResolved(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	id, err := incidentID(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	err = db.WithTx(r.Context(), a.Store.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(r.Context(), `UPDATE ai_incidents SET status = 'resolved', resolved_at = now() WHERE id = $1 AND status = 'open'`, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			if err := a.incidentExists(r.Context(), id); err != nil {
				return err
			}
			return httpx.Conflict("wrong_state", "This incident is already resolved.")
		}
		return a.log(r, tx, p, "resolve", "ai_incident", strconv.FormatInt(id, 10), nil)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
