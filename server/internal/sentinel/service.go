package sentinel

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"

	"hyperlocall/internal/jobs"
	"hyperlocall/internal/settings"
)

// failuresToOpen is how many failed checks in a row open an incident. Two avoids alerting for a
// single hiccup. passesToResolve is the same for closing it again.
const (
	failuresToOpen  = 2
	passesToResolve = 2
)

// Service is the running watchdog: it checks the system on a timer, records incidents and alerts
// people. It never calls an AI model and never changes the system (MASTER_PROMPT 5.20 step 6).
type Service struct {
	Store   *Store
	Runbook Runbook
	Host    string // this machine's name, shown in the admin panel
	// ServiceToken returns the AI services token, used by the synthetic journey to sign in.
	ServiceToken func() string
	// now is the clock (replaceable in tests).
	now func() time.Time

	// Production marks the live server (checks that differ by environment read it).
	Production bool
	// Platform holds the console settings: WhatsApp, SMS, Telegram and R2.
	Platform *settings.Store
	// Valkey is checked, and shares the SOS quiet time between Sentinel processes (nil = memory only).
	Valkey *redis.Client
	// Uploader replaces the R2 bundle storage (tests).
	Uploader BundleUploader
	// IncidentDir is the local folder for bundles when R2 or the database is unreachable ("" = none).
	IncidentDir string
	// TelegramBase, WhatsAppBase and SMSBase replace the services' addresses in tests.
	TelegramBase, WhatsAppBase, SMSBase string

	mu       sync.Mutex
	lastCfg  *Config        // last settings that loaded, used if the database is unreachable
	failRuns map[string]int // check name -> failures in a row
	passRuns map[string]int // check name -> passes in a row
	alerted  map[string]time.Time

	// lastJourney and lastJourneyErr remember the synthetic journey's last run and result.
	lastJourney    time.Time
	lastJourneyErr error

	// sosAt remembers when each problem last raised an SOS (used when Valkey is down).
	sosAt map[string]time.Time
	// sosSent counts the SOS alerts sent by this process.
	sosSent int
}

// NewService fills in defaults.
func NewService(store *Store, rb Runbook) *Service {
	return &Service{
		Store: store, Runbook: rb,
		now:      time.Now,
		failRuns: map[string]int{},
		passRuns: map[string]int{},
		alerted:  map[string]time.Time{},
		sosAt:    map[string]time.Time{},
	}
}

// Run checks the system until ctx is cancelled.
func (s *Service) Run(ctx context.Context) {
	s.monitorLoop(ctx)
}

// config loads the settings, falling back to the last good copy if the database is down.
func (s *Service) config(ctx context.Context) Config {
	cfg, err := s.Store.LoadConfig(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err == nil {
		s.lastCfg = &cfg
		return cfg
	}
	slog.Warn("sentinel: cannot load settings", "err", err)
	if s.lastCfg != nil {
		return *s.lastCfg
	}
	// Never loaded: watch only, with the basic checks.
	return Config{Mode: ModeWatch, IdleCheckSeconds: 60, Checks: []Check{{Name: "database", Type: "db"}}}
}

// monitorLoop checks the system on a timer. When all is well it sleeps for the idle interval;
// while something is failing it checks every 15 seconds. Each round leaves a heartbeat.
func (s *Service) monitorLoop(ctx context.Context) {
	for {
		cfg := s.config(ctx)
		wait := time.Duration(cfg.IdleCheckSeconds) * time.Second
		state, detail := "paused", "paused by the owner"
		if cfg.Mode != ModePaused {
			state, detail = "watching", "all quiet"
			if s.monitorTick(ctx, cfg) {
				wait = 15 * time.Second
				detail = "a check is failing"
			}
		}
		s.Store.Heartbeat(ctx, state, detail, s.Host)
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// monitorTick runs every check once. It returns true while any check is failing.
func (s *Service) monitorTick(ctx context.Context, cfg Config) bool {
	red := NewRedactor(append([]string{cfg.AI.APIKey}, secretValues(s.Platform)...)...)
	anyFailing := false
	if err := s.Store.ResolveRemovedChecks(ctx, cfg.Checks); err != nil {
		slog.Warn("sentinel: could not tidy incidents of removed checks", "err", err)
	}
	for _, ch := range cfg.Checks {
		ok, summary, evidence := s.probe(ctx, ch)
		evidence = red.Clean(evidence)
		fp := "check:" + ch.Name
		s.mu.Lock()
		if ok {
			s.failRuns[ch.Name] = 0
			s.passRuns[ch.Name]++
		} else {
			s.passRuns[ch.Name] = 0
			s.failRuns[ch.Name]++
			anyFailing = true
		}
		fails, passes := s.failRuns[ch.Name], s.passRuns[ch.Name]
		s.mu.Unlock()

		if ok && passes == passesToResolve {
			if closed, err := s.Store.ResolveIncident(ctx, fp); err == nil && closed {
				s.alert(ctx, cfg, fmt.Sprintf("Recovered: %s is healthy again.", ch.Name))
			}
			continue
		}
		if ok || fails < failuresToOpen {
			continue
		}
		id, isNew, err := s.Store.OpenIncident(ctx, fp, ch.Name, summary, evidence)
		if err != nil {
			// The database itself may be down: nothing can be recorded, so alert directly.
			s.alertOnce(ctx, cfg, "db-down", "Health check "+ch.Name+" is failing and the database cannot be reached: "+summary)
			s.onDatabaseDown(ctx, cfg, ch, summary, evidence)
			continue
		}
		if isNew {
			s.alert(ctx, cfg, fmt.Sprintf("Problem found: %s: %s", ch.Name, summary))
			s.onNewIncident(ctx, cfg, id, ch, summary, evidence)
		}
	}
	return anyFailing
}

// CheckOnce runs every check once with cfg, as the timer does (used by tests and "check now").
// It reports whether any check is failing.
func (s *Service) CheckOnce(ctx context.Context, cfg Config) bool { return s.monitorTick(ctx, cfg) }

// probe runs one health check and reports whether it passed.
func (s *Service) probe(ctx context.Context, ch Check) (ok bool, summary, evidence string) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	switch ch.Type {
	case "http":
		out, err := httpCheck(ctx, ch.URL, NewRedactor())
		if err != nil {
			return false, ch.URL + " did not answer", err.Error()
		}
		want := ch.Expect
		if want == 0 {
			want = 200
		}
		if !strings.HasPrefix(out, fmt.Sprintf("HTTP %d", want)) {
			first := strings.SplitN(out, "\n", 2)[0]
			return false, fmt.Sprintf("%s answered %s, expected %d", ch.URL, first, want), out
		}
		return true, "", ""
	case "db":
		if err := s.Store.Pool.Ping(ctx); err != nil {
			return false, "the database is not answering", err.Error()
		}
		return true, "", ""
	case "dead_jobs":
		rows, err := s.Store.Pool.Query(ctx, `SELECT kind, last_error FROM jobs WHERE status = 'dead' ORDER BY id DESC LIMIT 5`)
		if err != nil {
			return false, "could not read the job queue", err.Error()
		}
		defer rows.Close()
		var lines []string
		for rows.Next() {
			var kind, lastErr string
			if rows.Scan(&kind, &lastErr) == nil {
				lines = append(lines, kind+": "+clipText(lastErr, 400))
			}
		}
		var total int
		_ = s.Store.Pool.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE status = 'dead'`).Scan(&total)
		threshold := ch.Threshold
		if threshold <= 0 {
			threshold = 1
		}
		if total >= threshold {
			return false, fmt.Sprintf("%d background job(s) failed permanently", total), strings.Join(lines, "\n")
		}
		return true, "", ""
	}
	return s.probeMore(ctx, ch)
}

// alert tells the owner: through the platform's own console inbox and WhatsApp (an ops.alert job the
// API sends, so it works with the API's providers and consent rules) and the webhook, if set. It
// never blocks the harness for long. Personal data is scrubbed from the text first.
func (s *Service) alert(ctx context.Context, cfg Config, text string) {
	text = NewRedactor(append([]string{cfg.AI.APIKey}, secretValues(s.Platform)...)...).Clean(text)
	slog.Info("sentinel alert", "text", text)
	if (cfg.AlertInbox || cfg.AlertWhatsApp) && s.Store.Pool != nil {
		qctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		err := jobs.Enqueue(qctx, s.Store.Pool, "ops.alert", map[string]any{"text": clipText(text, 1900), "inbox": cfg.AlertInbox, "whatsapp": cfg.AlertWhatsApp})
		cancel()
		if err != nil {
			slog.Warn("sentinel: could not queue the alert for the inbox", "err", err)
		}
	}
	if cfg.AlertWebhookURL == "" {
		return
	}
	body, _ := json.Marshal(map[string]string{"text": "HyperLocall: " + text, "content": "HyperLocall: " + text})
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.AlertWebhookURL, bytes.NewReader(body))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	if resp, err := http.DefaultClient.Do(req); err == nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}
}

// alertOnce sends an alert for key at most once an hour, so a long outage does not flood the owner.
func (s *Service) alertOnce(ctx context.Context, cfg Config, key, text string) {
	s.alertOnceFor(ctx, cfg, key, time.Hour, text)
}

// alertOnceFor sends an alert for key at most once per gap.
func (s *Service) alertOnceFor(ctx context.Context, cfg Config, key string, gap time.Duration, text string) {
	s.mu.Lock()
	last, seen := s.alerted[key]
	if seen && s.now().Sub(last) < gap {
		s.mu.Unlock()
		return
	}
	s.alerted[key] = s.now()
	s.mu.Unlock()
	s.alert(ctx, cfg, text)
}

// Probe runs one check now (used by tests and for "check now"); the journey runs fresh too.
func (s *Service) Probe(ctx context.Context, ch Check) (ok bool, summary, evidence string) {
	if ch.Type == "synthetic" {
		s.mu.Lock()
		s.lastJourney = time.Time{}
		s.mu.Unlock()
	}
	return s.probe(ctx, ch)
}
