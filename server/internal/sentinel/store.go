package sentinel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/ai"
	"hyperlocall/internal/db"
	"hyperlocall/internal/secretbox"
)

// Modes. Sentinel only watches and alerts; it never changes the system by itself.
const (
	ModePaused = "paused" // nothing runs
	ModeWatch  = "watch"  // checks run; no AI; alerts only
)

// Modes lists every mode in order, for the admin screen.
var Modes = []string{ModePaused, ModeWatch}

// Check is one health check the harness runs on a timer.
type Check struct {
	Name      string `json:"name"`
	Type      string `json:"type"`                // one of CheckTypes
	URL       string `json:"url,omitempty"`       // for http checks; the API's address for the synthetic journey
	Expect    int    `json:"expect,omitempty"`    // expected HTTP status (default 200)
	Threshold int    `json:"threshold,omitempty"` // the limit; its meaning depends on the type (see CheckTypes)
	// Signal names the ops signal a "signal" check reads (money_integrity, backup, ...).
	Signal string `json:"signal,omitempty"`
	// MaxAgeHours is how old a signal may be before it counts as missing.
	MaxAgeHours int `json:"max_age_hours,omitempty"`
	// Host is the public site name a "cert" check looks at (our own domain).
	Host string `json:"host,omitempty"`
	// Critical sends the SOS by WhatsApp too, not only Telegram (database, Valkey and panics always do).
	Critical bool `json:"critical,omitempty"`
}

// CheckTypes lists every check type and what its threshold means. Owners add checks only from this
// list: there is no free-form SQL or shell check.
var CheckTypes = map[string]string{
	"http":           "the address must answer with the expected status",
	"db":             "the database must answer",
	"dead_jobs":      "alert at this many permanently failed jobs",
	"job_lag":        "alert when a job is waiting more than this many minutes",
	"synthetic":      "browse, quote, place and cancel an order in the hidden test store",
	"payment_gap":    "alert when a payment marked paid by the payer is unconfirmed for this many minutes",
	"signal":         "the named nightly job or script must have reported success recently",
	"dispatch_stuck": "alert when an order is ready with no pilot for this many minutes",
	"disk":           "alert when free disk space falls below this percent",
	"cert":           "alert when the site's certificate expires within this many days",
	"crashes":        "alert when app crashes in the last hour reach this many",
	"valkey":         "Valkey must answer; alert when its memory use reaches this percent (default 80)",
	"http_5xx":       "alert when the API answers this many server errors within two minutes",
	"panics":         "alert when the API recovered from a crash in the last two minutes",
	"memory":         "alert when free memory on this server falls below this percent",
}

// Price is what one model costs, in US cents per million tokens.
type Price struct {
	InputCents  int64 `json:"input_cents"`
	OutputCents int64 `json:"output_cents"`
}

// Config is the watchdog's saved settings.
type Config struct {
	// AI is the model used for the owner's manual incident analysis (never called on the timer).
	AI         ai.Settings `json:"ai"`
	APIKeyHint string      `json:"api_key_hint"`
	// Mode is paused or watch.
	Mode string `json:"mode"`
	// IdleCheckSeconds is the time between check rounds while all is well.
	IdleCheckSeconds int     `json:"idle_check_seconds"`
	Checks           []Check `json:"checks"`
	// AlertWebhookURL also receives alerts (optional).
	AlertWebhookURL string    `json:"alert_webhook_url"`
	UpdatedBy       string    `json:"updated_by"`
	UpdatedAt       time.Time `json:"updated_at"`
	// PaisePerUSD turns dollar prices into rupees (8800 = ₹88 a dollar).
	PaisePerUSD int64 `json:"paise_per_usd"`
	// Prices is the editable price table by model id.
	Prices map[string]Price `json:"prices"`
	// AlertInbox and AlertWhatsApp send alerts to the owners' console inbox and WhatsApp.
	AlertInbox    bool `json:"alert_inbox"`
	AlertWhatsApp bool `json:"alert_whatsapp"`
}

// CostMillipaise is what a model call cost, in thousandths of a paisa: tokens × cents per million ×
// paise per dollar / 100 cents. A model missing from the table costs the most expensive price known,
// so an unknown model can never slip past the budget.
func (c Config) CostMillipaise(model string, in, out int) int64 {
	p, ok := c.Prices[model]
	if !ok {
		for _, q := range c.Prices {
			if q.InputCents > p.InputCents {
				p.InputCents = q.InputCents
			}
			if q.OutputCents > p.OutputCents {
				p.OutputCents = q.OutputCents
			}
		}
	}
	// millipaise = tokens × cents/1e6 × paise_per_usd/100 × 1000 = tokens × cents × ppu / 100000
	return (int64(in)*p.InputCents + int64(out)*p.OutputCents) * c.PaisePerUSD / 100_000
}

// nameRE limits check and service names to plain words, so they are safe in commands.
var nameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9_\-]{0,40}$`)

// ValidateConfig checks the parts of Config that are not AI provider settings.
func ValidateConfig(c *Config) error {
	if !contains(Modes, c.Mode) {
		return fmt.Errorf("mode must be one of %s", strings.Join(Modes, ", "))
	}
	if c.IdleCheckSeconds < 15 || c.IdleCheckSeconds > 3600 {
		return errors.New("check interval must be between 15 and 3600 seconds")
	}
	if len(c.Checks) > 30 {
		return errors.New("at most 30 checks")
	}
	seen := map[string]bool{}
	for i := range c.Checks {
		ch := &c.Checks[i]
		if !nameRE.MatchString(ch.Name) || seen[ch.Name] {
			return fmt.Errorf("check %d needs a unique short name (letters, numbers, _ or -)", i+1)
		}
		seen[ch.Name] = true
		switch ch.Type {
		case "http":
			u, err := url.Parse(ch.URL)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				return fmt.Errorf("check %q needs a full http:// or https:// address", ch.Name)
			}
			if ch.Expect == 0 {
				ch.Expect = 200
			}
		case "db":
		case "dead_jobs":
			if ch.Threshold <= 0 {
				ch.Threshold = 1
			}
		case "synthetic":
			u, err := url.Parse(ch.URL)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				return fmt.Errorf("check %q needs the API's address, e.g. http://api:8080", ch.Name)
			}
		case "signal":
			if !nameRE.MatchString(ch.Signal) {
				return fmt.Errorf("check %q needs a signal name", ch.Name)
			}
			if ch.MaxAgeHours <= 0 || ch.MaxAgeHours > 24*31 {
				return fmt.Errorf("check %q: max age must be 1 to 744 hours", ch.Name)
			}
		case "cert":
			if !hostRE.MatchString(ch.Host) {
				return fmt.Errorf("check %q needs a site name such as shop.example.in", ch.Name)
			}
			if ch.Threshold <= 0 {
				ch.Threshold = 14
			}
		case "valkey", "memory":
			if ch.Threshold <= 0 {
				ch.Threshold = map[string]int{"valkey": 80, "memory": 10}[ch.Type]
			}
			if ch.Threshold > 100 {
				return fmt.Errorf("check %q: the threshold is a percent (1 to 100)", ch.Name)
			}
		case "panics":
		case "job_lag", "payment_gap", "dispatch_stuck", "disk", "crashes", "http_5xx":
			if ch.Threshold <= 0 || ch.Threshold > 100_000 {
				return fmt.Errorf("check %q needs a threshold above 0", ch.Name)
			}
		default:
			return fmt.Errorf("check %q: unknown type %q", ch.Name, ch.Type)
		}
	}
	if c.AlertWebhookURL != "" {
		u, err := url.Parse(c.AlertWebhookURL)
		if err != nil || u.Scheme != "https" || u.Host == "" {
			return errors.New("alert webhook must be an https:// address")
		}
	}
	if c.PaisePerUSD < 1000 || c.PaisePerUSD > 100_000 {
		return errors.New("rupees per dollar must be between 10 and 1000")
	}
	if len(c.Prices) > 50 {
		return errors.New("at most 50 models in the price table")
	}
	for model, p := range c.Prices {
		if model == "" || len(model) > 80 || p.InputCents < 0 || p.OutputCents < 0 || p.InputCents > 1_000_000 || p.OutputCents > 1_000_000 {
			return fmt.Errorf("price for %q is not valid", model)
		}
	}
	return nil
}

// hostRE is a plain site name (no scheme, port or path).
var hostRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$`)

// Store reads and writes the harness's tables.
type Store struct {
	Pool *pgxpool.Pool
	Box  *secretbox.Box // nil when SETTINGS_ENCRYPTION_KEY is missing: keys cannot be saved
}

// LoadConfig reads the settings and decrypts the AI key.
func (s *Store) LoadConfig(ctx context.Context) (Config, error) {
	var c Config
	var sealed string
	var checks, prices []byte
	err := s.Pool.QueryRow(ctx, `SELECT provider, model, base_url, api_key_sealed, api_key_hint, effort, mode,
		idle_check_seconds, checks, alert_webhook_url, updated_by, updated_at, paise_per_usd, prices, alert_inbox, alert_whatsapp
		FROM ai_settings WHERE id = 1`).Scan(
		&c.AI.Provider, &c.AI.Model, &c.AI.BaseURL, &sealed, &c.APIKeyHint, &c.AI.Effort, &c.Mode,
		&c.IdleCheckSeconds, &checks, &c.AlertWebhookURL, &c.UpdatedBy, &c.UpdatedAt, &c.PaisePerUSD, &prices, &c.AlertInbox, &c.AlertWhatsApp)
	if err != nil {
		return c, fmt.Errorf("load Sentinel settings: %w", err)
	}
	if err := json.Unmarshal(checks, &c.Checks); err != nil {
		return c, fmt.Errorf("Sentinel settings: checks are damaged: %w", err)
	}
	if err := json.Unmarshal(prices, &c.Prices); err != nil {
		return c, fmt.Errorf("Sentinel settings: the price table is damaged: %w", err)
	}
	if sealed != "" {
		if s.Box == nil {
			return c, errors.New("SETTINGS_ENCRYPTION_KEY is not set, so the saved AI key cannot be read")
		}
		key, err := s.Box.Open(sealed)
		if err != nil {
			return c, fmt.Errorf("AI key cannot be decrypted (was SETTINGS_ENCRYPTION_KEY changed?): %w", err)
		}
		c.AI.APIKey = key
	}
	return c, nil
}

// SaveConfig writes settings. newKey nil keeps the saved key; a pointer to "" clears it.
func (s *Store) SaveConfig(ctx context.Context, q db.Querier, c Config, newKey *string, by string) error {
	checks, err := json.Marshal(c.Checks)
	if err != nil {
		return err
	}
	prices, err := json.Marshal(c.Prices)
	if err != nil {
		return err
	}
	if _, err := q.Exec(ctx, `UPDATE ai_settings SET provider=$1, model=$2, base_url=$3, effort=$4, mode=$5, idle_check_seconds=$6,
		checks=$7, alert_webhook_url=$8, paise_per_usd=$9, prices=$10, alert_inbox=$11, alert_whatsapp=$12, updated_by=$13, updated_at=now()
		WHERE id = 1`, c.AI.Provider, c.AI.Model, c.AI.BaseURL, c.AI.Effort, c.Mode, c.IdleCheckSeconds, checks, c.AlertWebhookURL,
		c.PaisePerUSD, prices, c.AlertInbox, c.AlertWhatsApp, by); err != nil {
		return err
	}
	if newKey == nil {
		return nil
	}
	sealed, hint := "", ""
	if *newKey != "" {
		if s.Box == nil {
			return errors.New("set SETTINGS_ENCRYPTION_KEY on the server before saving an AI key")
		}
		if sealed, err = s.Box.Seal(*newKey); err != nil {
			return err
		}
		hint = secretbox.Hint(*newKey)
	}
	_, err = q.Exec(ctx, `UPDATE ai_settings SET api_key_sealed=$1, api_key_hint=$2 WHERE id = 1`, sealed, hint)
	return err
}

// ---------------------------------------------------------------- usage and heartbeat

// AddUsage adds one model call's tokens and cost (thousandths of a paisa) to today's total.
func (s *Store) AddUsage(ctx context.Context, in, out int, costMillipaise int64) {
	_, _ = s.Pool.Exec(ctx, `INSERT INTO ai_usage_daily (day, input_tokens, output_tokens, model_calls, cost_millipaise) VALUES (CURRENT_DATE,$1,$2,1,$3)
		ON CONFLICT (day) DO UPDATE SET input_tokens = ai_usage_daily.input_tokens + $1,
		output_tokens = ai_usage_daily.output_tokens + $2, model_calls = ai_usage_daily.model_calls + 1,
		cost_millipaise = ai_usage_daily.cost_millipaise + $3`, in, out, costMillipaise)
}

// SpendThisMonth returns this calendar month's AI spend in paise (rounded up).
func (s *Store) SpendThisMonth(ctx context.Context) (int64, error) {
	var millipaise int64
	err := s.Pool.QueryRow(ctx, `SELECT COALESCE(SUM(cost_millipaise), 0) FROM ai_usage_daily WHERE day >= date_trunc('month', CURRENT_DATE)`).Scan(&millipaise)
	return (millipaise + 999) / 1000, err
}

// UsageToday returns today's total tokens (input + output).
func (s *Store) UsageToday(ctx context.Context) (int64, error) {
	var total int64
	err := s.Pool.QueryRow(ctx, `SELECT COALESCE(SUM(input_tokens + output_tokens), 0) FROM ai_usage_daily WHERE day = CURRENT_DATE`).Scan(&total)
	return total, err
}

// Heartbeat records that the watchdog is alive and what it is doing.
func (s *Store) Heartbeat(ctx context.Context, state, detail, host string) {
	_, _ = s.Pool.Exec(ctx, `INSERT INTO ai_heartbeat (id, seen_at, state, current_run, detail, host) VALUES (1, now(), $1, NULL, $2, $3)
		ON CONFLICT (id) DO UPDATE SET seen_at = now(), state = $1, current_run = NULL, detail = $2, host = $3`,
		state, clipText(detail, 500), host)
}

// ---------------------------------------------------------------- incidents

// OpenIncident records a failing check. It returns the incident id and whether it is new.
// The same failure (same fingerprint) only ever has one open incident.
func (s *Store) OpenIncident(ctx context.Context, fingerprint, check, summary, evidence string) (int64, bool, error) {
	var id int64
	var inserted bool
	err := s.Pool.QueryRow(ctx, `INSERT INTO ai_incidents (fingerprint, check_name, summary, evidence) VALUES ($1,$2,$3,$4)
		ON CONFLICT (fingerprint) WHERE status = 'open'
		DO UPDATE SET failures = ai_incidents.failures + 1, last_seen_at = now(), evidence = EXCLUDED.evidence
		RETURNING id, (xmax = 0)`, fingerprint, check, clipText(summary, 500), clipText(evidence, 8000)).Scan(&id, &inserted)
	return id, inserted, err
}

// ResolveIncident closes the open incident with this fingerprint, if there is one, and
// cancels AI runs for it that have not started yet (the problem went away by itself).
func (s *Store) ResolveIncident(ctx context.Context, fingerprint string) (bool, error) {
	var id int64
	err := s.Pool.QueryRow(ctx, `UPDATE ai_incidents SET status = 'resolved', resolved_at = now()
		WHERE fingerprint = $1 AND status = 'open' RETURNING id`, fingerprint).Scan(&id)
	if db.IsNoRows(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// ResolveRemovedChecks closes open incidents for checks that are no longer in the settings,
// so a check the owner deleted can never leave a problem open forever.
func (s *Store) ResolveRemovedChecks(ctx context.Context, current []Check) error {
	names := make([]string, 0, len(current))
	for _, c := range current {
		names = append(names, c.Name)
	}
	_, err := s.Pool.Exec(ctx, `UPDATE ai_incidents SET status = 'resolved', resolved_at = now()
		WHERE status = 'open' AND NOT (check_name = ANY($1))`, names)
	return err
}

// clipText shortens s to at most n bytes.
func clipText(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// contains reports whether list holds v.
func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
