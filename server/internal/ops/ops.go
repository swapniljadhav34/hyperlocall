// Package ops holds small operations pieces the API shares with Sentinel (MASTER_PROMPT 5.13, 5.15):
// signals (the latest result of a nightly job or script), owner alerts for the console inbox and
// WhatsApp, and the apps' crash reports.
package ops

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/notify"
	"hyperlocall/internal/scrub"
)

// Signal records the latest result of a job or script (one row per name and host).
func Signal(ctx context.Context, q db.Querier, name, host string, ok bool, value int64, detail string) error {
	_, err := q.Exec(ctx, `INSERT INTO ops_signals (name, host, ok, value, detail, at) VALUES ($1, $2, $3, $4, $5, now())
		ON CONFLICT (name, host) DO UPDATE SET ok = EXCLUDED.ok, value = EXCLUDED.value, detail = EXCLUDED.detail, at = now()`,
		name, clip(host, 80), ok, value, clip(scrub.Personal(detail), 2000))
	return err
}

// Service handles owner alerts and crash reports.
type Service struct {
	// Pool is the database.
	Pool *pgxpool.Pool
	// Notify sends WhatsApp alerts to owners.
	Notify *notify.Engine
	// Limiter limits crash reports per address.
	Limiter *httpx.Limiter
	// TrustProxy makes ClientIP read X-Forwarded-For (behind Caddy only).
	TrustProxy bool
}

// alertJob is the payload Sentinel queues as an ops.alert job.
type alertJob struct {
	Text     string `json:"text"`
	Inbox    bool   `json:"inbox"`
	WhatsApp bool   `json:"whatsapp"`
}

// HandleAlert delivers one Sentinel alert: into every active owner's console inbox, and to their
// WhatsApp when switched on. A WhatsApp failure does not fail the job (the inbox already has it).
func (s *Service) HandleAlert(ctx context.Context, raw json.RawMessage) error {
	var a alertJob
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil // a damaged payload can never succeed; drop it
	}
	text := clip(scrub.Personal(strings.TrimSpace(a.Text)), 1900)
	if text == "" {
		return nil
	}
	title := clip(strings.SplitN(text, ":", 2)[0], 120)
	rows, err := s.Pool.Query(ctx, `SELECT id::text, phone FROM admin_users WHERE role = 'owner' AND is_active`)
	if err != nil {
		return err
	}
	type owner struct{ id, phone string }
	var owners []owner
	for rows.Next() {
		var o owner
		if err := rows.Scan(&o.id, &o.phone); err != nil {
			rows.Close()
			return err
		}
		owners = append(owners, o)
	}
	rows.Close()
	for _, o := range owners {
		if a.Inbox {
			if _, err := s.Pool.Exec(ctx, `INSERT INTO admin_inbox (admin_id, kind, title, body) VALUES ($1, 'sentinel.alert', $2, $3)`, o.id, title, text); err != nil {
				return err
			}
		}
		if a.WhatsApp && o.phone != "" {
			_ = s.Notify.WhatsAppOwner(ctx, o.phone, clip(text, 900))
		}
	}
	return nil
}

// Retention deletes old operations data (DPDP: keep only what is needed): crash groups not seen for
// 90 days, read inbox alerts older than 180 days, and signals of servers gone for a week.
func (s *Service) Retention(ctx context.Context, _ json.RawMessage) error {
	for _, q := range []string{
		`DELETE FROM crash_reports WHERE last_seen < now() - interval '90 days'`,
		`DELETE FROM admin_inbox WHERE read_at IS NOT NULL AND created_at < now() - interval '180 days'`,
		`DELETE FROM ops_signals WHERE host <> '' AND at < now() - interval '7 days'`,
	} {
		if _, err := s.Pool.Exec(ctx, q); err != nil {
			return err
		}
	}
	return nil
}

// Routes registers the public crash endpoint.
func (s *Service) Routes(mux *http.ServeMux) {
	mux.Handle("POST /v1/crash", s.Limiter.PerIP("crash", 30, time.Hour)(http.HandlerFunc(s.crash)))
}

// crashApps and crashPlatforms are the accepted values.
var (
	crashApps      = map[string]bool{"customer": true, "partner": true, "pilot": true, "admin": true}
	crashPlatforms = map[string]bool{"android": true, "ios": true, "web": true}
	versionPattern = regexp.MustCompile(`^[0-9A-Za-z.+\-]{1,30}$`)
	// noisy are the parts of a stack line that change between devices (addresses, line columns).
	noisy = regexp.MustCompile(`0x[0-9a-fA-F]+|:[0-9]+(:[0-9]+)?\)?`)
)

// crash records one app crash (no sign-in needed: an app can crash before it). The message and stack
// are scrubbed of personal data and grouped by a fingerprint of the app, platform, error type and the
// top of the stack. Answers 204 either way so the app never retries in a loop.
func (s *Service) crash(w http.ResponseWriter, r *http.Request) {
	var in struct {
		App      string `json:"app"`
		Version  string `json:"version"`
		Platform string `json:"platform"`
		Message  string `json:"message"`
		Stack    string `json:"stack"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || !crashApps[in.App] || !crashPlatforms[in.Platform] ||
		!versionPattern.MatchString(in.Version) || strings.TrimSpace(in.Message) == "" || !utf8.ValidString(in.Message+in.Stack) {
		httpx.WriteError(w, r, httpx.BadRequest("bad_crash", "Send app, version, platform and message."))
		return
	}
	message := clip(scrub.Personal(strings.TrimSpace(in.Message)), 500)
	stack := clip(scrub.Personal(in.Stack), 8000)
	lines := strings.Split(stack, "\n")
	if len(lines) > 5 {
		lines = lines[:5]
	}
	errType := strings.SplitN(message, ":", 2)[0]
	sum := sha256.Sum256([]byte(in.App + "|" + in.Platform + "|" + errType + "|" + noisy.ReplaceAllString(strings.Join(lines, "\n"), "")))
	fp := hex.EncodeToString(sum[:16])
	_, err := s.Pool.Exec(r.Context(), `INSERT INTO crash_reports (fingerprint, app, version, platform, message, stack) VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (fingerprint) DO UPDATE SET count = crash_reports.count + 1, last_seen = now(), version = EXCLUDED.version,
		  message = EXCLUDED.message, stack = EXCLUDED.stack,
		  recent_count = CASE WHEN crash_reports.recent_since > now() - interval '1 hour' THEN crash_reports.recent_count + 1 ELSE 1 END,
		  recent_since = CASE WHEN crash_reports.recent_since > now() - interval '1 hour' THEN crash_reports.recent_since ELSE now() END`,
		fp, in.App, in.Version, in.Platform, message, stack)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// clip shortens s to at most n characters (whole characters, never a broken one).
func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}
