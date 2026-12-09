package sentinel

// The zero-AI watchdog (MASTER_PROMPT 5.20 step 6). Every check here is plain code: no model is
// ever called on the timer. When a check fails, the watchdog:
//   1. builds an incident bundle (at most 50 KB, secrets and personal data removed),
//   2. saves it with the incident and copies it to the private R2 bucket
//      (incidents/<day>/<id>.json), or to a local folder when R2 or the database is unreachable,
//   3. sends one SOS the way login codes go: WhatsApp first and SMS when WhatsApp cannot deliver,
//      to every SOS number (Telegram too, when the owner set it up), at most once every 15 minutes
//      for the same problem.
// An owner may then ask for one Big-AI analysis by hand (analyze.go). Nothing ever starts an AI
// call on its own.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"hyperlocall/internal/media"
	"hyperlocall/internal/settings"
)

// sosGap is how long the same problem stays quiet after one SOS.
const sosGap = 15 * time.Minute

// bundleLimit is the largest incident bundle, in bytes.
const bundleLimit = 50_000

// recentWindow is how far back the 5xx and panic checks look.
const recentWindow = 2 * time.Minute

// AI modes for the Big-AI button.
const (
	// AIModeOff never calls a model for incidents.
	AIModeOff = "off"
	// AIModeManual lets an owner ask for one analysis of one incident.
	AIModeManual = "manual_only"
)

// init registers the watchdog's platform settings (shown under "Sentinel" in the console).
func init() {
	g := "Sentinel"
	settings.Register(
		settings.Def{Key: "sentinel.ai_mode", Group: g, Kind: settings.KindChoice, Default: AIModeManual, Options: []string{AIModeOff, AIModeManual},
			OwnerOnly: true, Label: "Big-AI analysis of incidents",
			Help: "manual_only: an owner may press Analyse on one incident (one model call, no tools, nothing changed). off: never. Checks never use AI."},
		settings.Def{Key: "sentinel.ai_max_input_tokens", Group: g, Kind: settings.KindNumber, Default: "16000", Min: 1000, Max: 200_000, Unit: "tokens",
			OwnerOnly: true, Label: "Most input sent in one analysis", Help: "The incident bundle is cut to fit."},
		settings.Def{Key: "sentinel.ai_max_output_tokens", Group: g, Kind: settings.KindNumber, Default: "4000", Min: 200, Max: 32_000, Unit: "tokens",
			OwnerOnly: true, Label: "Longest answer from one analysis", Help: ""},
		settings.Def{Key: "sentinel.ai_daily_budget_paise", Group: g, Kind: settings.KindNumber, Default: "10000", Min: 0, Max: 10_000_000, Unit: "paise",
			OwnerOnly: true, Label: "Most spent on AI in one day",
			Help: "An analysis is refused when it could take today's AI spend past this. 0 refuses every analysis."},
		settings.Def{Key: "sentinel.telegram_bot_token", Group: g, Kind: settings.KindSecret, Label: "Telegram bot token for SOS alerts (optional)",
			Help: "SOS alerts always go by WhatsApp, or SMS when WhatsApp cannot deliver. Telegram is an extra copy."},
		settings.Def{Key: "sentinel.telegram_chat_id", Group: g, Kind: settings.KindText, Default: "", Pattern: `^(-?[0-9]{1,20}|@[A-Za-z0-9_]{5,32})?$`,
			PatternHelp: "a chat id like -1001234567890 or @channelname", Label: "Telegram chat for SOS alerts (optional)", Help: ""},
		settings.Def{Key: "sentinel.sos_whatsapp_numbers", Group: g, Kind: settings.KindText, Default: "", Pattern: `^(\+[0-9]{10,15}(,\+[0-9]{10,15})*)?$`,
			PatternHelp: "numbers like +919876543210, separated by commas", OwnerOnly: true, Label: "Phone numbers for SOS alerts",
			Help: "Empty: the phones of the active owners. WhatsApp uses the template under Messaging; SMS uses the MSG91 alert template."},
	)
}

// BundleUploader keeps incident bundles in private storage (media.S3 in production).
type BundleUploader interface {
	// PutIncident saves one bundle under an incidents/<day>/<id>.json key.
	PutIncident(ctx context.Context, key string, data []byte) error
}

// Bundle is what an incident carries for people (and, only when asked, one AI analysis).
type Bundle struct {
	// IncidentID is the incident's number (0 when the database could not be reached).
	IncidentID int64 `json:"incident_id"`
	// Check is the failing check's name and Type its kind.
	Check string `json:"check"`
	Type  string `json:"type"`
	// Severity is warning or critical.
	Severity string `json:"severity"`
	// At is when the bundle was made.
	At time.Time `json:"at"`
	// Summary and Evidence come from the check.
	Summary  string `json:"summary"`
	Evidence string `json:"evidence"`
	// Stack is the newest crash trace the API reported, if any.
	Stack string `json:"stack,omitempty"`
	// ErrorLogs are the API's latest error lines.
	ErrorLogs []string `json:"error_logs,omitempty"`
	// Goroutines is the API's last reported goroutine count (-1 = unknown).
	Goroutines int64 `json:"goroutines"`
	// FlagChanges are the feature switches changed in the last 24 hours.
	FlagChanges []FlagChange `json:"flag_changes,omitempty"`
}

// FlagChange is one feature switch change, from the audit log.
type FlagChange struct {
	Key string    `json:"key"`
	By  string    `json:"by"`
	At  time.Time `json:"at"`
	// Enabled is the switch's new state.
	Enabled bool `json:"enabled"`
}

// probeWatchdog runs the watchdog's own check types: Valkey, 5xx spikes, panics and memory.
func (s *Service) probeWatchdog(ctx context.Context, ch Check) (ok bool, summary, evidence string) {
	switch ch.Type {
	case "valkey":
		return s.probeValkey(ctx, ch)
	case "http_5xx":
		var total int64
		if err := s.Store.Pool.QueryRow(ctx, `SELECT coalesce(sum(value), 0) FROM ops_signals
			WHERE name = 'http_5xx' AND at > now() - make_interval(secs => $1)`, recentWindow.Seconds()).Scan(&total); err != nil {
			return false, "could not read the server error count", err.Error()
		}
		if total >= int64(ch.Threshold) {
			return false, fmt.Sprintf("the API answered %d server errors in the last two minutes", total), ""
		}
		return true, "", ""
	case "panics":
		var hosts, trace string
		if err := s.Store.Pool.QueryRow(ctx, `SELECT coalesce(string_agg(nullif(host, ''), ', '), ''), coalesce(max(detail), '') FROM ops_signals
			WHERE name = 'panics' AND NOT ok AND at > now() - make_interval(secs => $1)`, recentWindow.Seconds()).Scan(&hosts, &trace); err != nil {
			return false, "could not read the crash signal", err.Error()
		}
		if trace != "" || hosts != "" {
			return false, "the API recovered from a crash (panic)" + onHosts(hosts), trace
		}
		return true, "", ""
	case "memory":
		free, err := freeMemoryPercent("/proc/meminfo")
		if errors.Is(err, errNoMemInfo) {
			return true, "", "" // not measurable on this system (development PCs)
		}
		if err != nil {
			return false, "could not read free memory", err.Error()
		}
		if free < ch.Threshold {
			return false, fmt.Sprintf("only %d%% of memory is free (limit %d%%)", free, ch.Threshold), ""
		}
		return true, "", ""
	}
	return false, "unknown check type " + ch.Type, ""
}

// onHosts says which servers reported, for a summary ("" when unknown).
func onHosts(hosts string) string {
	if hosts == "" {
		return ""
	}
	return " on " + hosts
}

// probeValkey checks that Valkey answers and that its memory is below the threshold. With
// noeviction (compose.prod.yml), a full Valkey refuses writes, so the warning comes early.
func (s *Service) probeValkey(ctx context.Context, ch Check) (bool, string, string) {
	if s.Valkey == nil {
		return false, "Sentinel has no Valkey address (REDIS_URL)", ""
	}
	if err := s.Valkey.Ping(ctx).Err(); err != nil {
		return false, "Valkey is not answering", err.Error()
	}
	info, err := s.Valkey.Info(ctx, "memory").Result()
	if err != nil {
		return false, "could not read Valkey's memory use", err.Error()
	}
	used, limit := infoNumber(info, "used_memory"), infoNumber(info, "maxmemory")
	if limit <= 0 {
		return true, "", "" // no limit set: nothing to compare against
	}
	percent := int(used * 100 / limit)
	if percent >= ch.Threshold {
		return false, fmt.Sprintf("Valkey memory is %d%% full (limit %d%%)", percent, ch.Threshold),
			fmt.Sprintf("used_memory=%d maxmemory=%d; with noeviction, writes fail when it is full", used, limit)
	}
	return true, "", ""
}

// infoNumber reads one "name:value" number from Valkey's INFO text (0 when missing).
func infoNumber(info, name string) int64 {
	for _, line := range strings.Split(info, "\n") {
		k, v, found := strings.Cut(strings.TrimSpace(line), ":")
		if found && k == name {
			n, _ := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
			return n
		}
	}
	return 0
}

// errNoMemInfo means free memory cannot be measured on this system.
var errNoMemInfo = errors.New("no memory information on this system")

// freeMemoryPercent reads MemAvailable and MemTotal from a Linux meminfo file.
func freeMemoryPercent(path string) (int, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return 0, errNoMemInfo
	}
	if err != nil {
		return 0, err
	}
	defer f.Close()
	var total, available int64
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 {
			continue
		}
		n, _ := strconv.ParseInt(fields[1], 10, 64)
		switch fields[0] {
		case "MemTotal:":
			total = n
		case "MemAvailable:":
			available = n
		}
	}
	if total <= 0 {
		return 0, errNoMemInfo
	}
	return int(available * 100 / total), nil
}

// isCritical reports whether a check's incident is critical (shown in the SOS and the console).
func isCritical(ch Check) bool {
	return ch.Critical || ch.Type == "db" || ch.Type == "valkey" || ch.Type == "panics"
}

// severityOf is the incident's severity word.
func severityOf(ch Check) string {
	if isCritical(ch) {
		return "critical"
	}
	return "warning"
}

// onNewIncident handles a newly opened incident: bundle, storage and SOS.
func (s *Service) onNewIncident(ctx context.Context, cfg Config, id int64, ch Check, summary, evidence string) {
	red := NewRedactor(append([]string{cfg.AI.APIKey}, secretValues(s.Platform)...)...)
	b := s.buildBundle(ctx, red, id, ch, summary, evidence)
	data := encodeBundle(b)
	if _, err := s.Store.Pool.Exec(ctx, `UPDATE ai_incidents SET severity = $2, bundle = $3 WHERE id = $1`, id, b.Severity, data); err != nil {
		slog.Warn("sentinel: could not save the incident bundle", "incident", id, "err", err)
	}
	if key, err := s.keepBundle(ctx, b, data); err != nil {
		slog.Warn("sentinel: could not copy the incident bundle", "incident", id, "err", err)
	} else if strings.HasPrefix(key, "incidents/") {
		_, _ = s.Store.Pool.Exec(ctx, `UPDATE ai_incidents SET bundle_key = $2 WHERE id = $1`, id, key)
	}
	s.sos(ctx, red, "check:"+ch.Name, fmt.Sprintf("SOS %s #%d: %s: %s", b.Severity, id, ch.Name, summary))
}

// onDatabaseDown handles a failing check while the database itself cannot be reached: the bundle
// goes to the local folder and the SOS goes out directly (critical, so WhatsApp too).
func (s *Service) onDatabaseDown(ctx context.Context, cfg Config, ch Check, summary, evidence string) {
	red := NewRedactor(append([]string{cfg.AI.APIKey}, secretValues(s.Platform)...)...)
	b := Bundle{Check: ch.Name, Type: ch.Type, Severity: "critical", At: s.now().UTC(), Summary: red.Clean(summary),
		Evidence: red.Clean(clipText(evidence, 8000)), Goroutines: -1}
	if path, err := s.keepLocally(b, encodeBundle(b)); err != nil {
		slog.Warn("sentinel: could not keep the incident bundle locally", "err", err)
	} else if path != "" {
		slog.Info("sentinel: incident bundle kept locally", "path", path)
	}
	s.sos(ctx, red, "db-down", "SOS critical: the database cannot be reached; check "+ch.Name+" is failing: "+summary)
}

// buildBundle collects what people need to understand the failure, cleaned of secrets and
// personal data. Missing parts (no logs, no signals) are left empty, never guessed.
func (s *Service) buildBundle(ctx context.Context, red *Redactor, id int64, ch Check, summary, evidence string) Bundle {
	b := Bundle{IncidentID: id, Check: ch.Name, Type: ch.Type, Severity: severityOf(ch), At: s.now().UTC(),
		Summary: red.Clean(summary), Evidence: red.Clean(clipText(evidence, 8000)), Goroutines: -1}
	pool := s.Store.Pool
	var stack string
	if pool.QueryRow(ctx, `SELECT detail FROM ops_signals WHERE name = 'panics' AND detail <> '' AND at > now() - interval '1 hour'
		ORDER BY at DESC LIMIT 1`).Scan(&stack) == nil {
		b.Stack = red.Clean(stack)
	}
	_ = pool.QueryRow(ctx, `SELECT coalesce(max(value), -1) FROM ops_signals WHERE name = 'api_runtime' AND at > now() - interval '10 minutes'`).Scan(&b.Goroutines)
	if logs, err := s.Runbook.Logs(ctx, "api", 500, []string{"api"}); err == nil {
		b.ErrorLogs = errorLines(red.Clean(logs), 80)
	}
	rows, err := pool.Query(ctx, `SELECT entity_id, actor_type || ':' || actor_id, created_at, coalesce((after->>'enabled')::boolean, false)
		FROM audit_log WHERE entity = 'feature_flag' AND created_at > now() - interval '24 hours' ORDER BY id DESC LIMIT 50`)
	if err == nil {
		for rows.Next() {
			var fc FlagChange
			if rows.Scan(&fc.Key, &fc.By, &fc.At, &fc.Enabled) == nil {
				fc.By = red.Clean(fc.By)
				b.FlagChanges = append(b.FlagChanges, fc)
			}
		}
		rows.Close()
	}
	return b
}

// errorLines keeps the last n lines that look like errors (plain or JSON logs).
func errorLines(logs string, n int) []string {
	var out []string
	for _, line := range strings.Split(logs, "\n") {
		upper := strings.ToUpper(line)
		if strings.Contains(upper, "ERROR") || strings.Contains(upper, "PANIC") {
			out = append(out, clipText(strings.TrimSpace(line), 1000))
		}
	}
	if len(out) > n {
		out = out[len(out)-n:]
	}
	return out
}

// encodeBundle turns a bundle into JSON of at most bundleLimit bytes, dropping the oldest log
// lines first, then shortening the stack and the evidence.
func encodeBundle(b Bundle) []byte {
	for {
		data, _ := json.Marshal(b)
		if len(data) <= bundleLimit {
			return data
		}
		switch {
		case len(b.ErrorLogs) > 0:
			b.ErrorLogs = b.ErrorLogs[1:]
		case len(b.Stack) > 4000:
			b.Stack = clipText(b.Stack, 4000)
		case len(b.FlagChanges) > 0:
			b.FlagChanges = b.FlagChanges[:len(b.FlagChanges)-1]
		case len(b.Evidence) > 2000:
			b.Evidence = clipText(b.Evidence, 2000)
		default:
			b.Stack, b.Evidence = clipText(b.Stack, 500), clipText(b.Evidence, 500)
			data, _ = json.Marshal(b)
			return data
		}
	}
}

// bundleKey is the storage key of an incident's bundle: incidents/<day>/<id>.json.
func bundleKey(b Bundle) string {
	return fmt.Sprintf("incidents/%s/%d.json", b.At.Format("2006-01-02"), b.IncidentID)
}

// keepBundle copies the bundle to private storage: R2 when the platform uses it, otherwise
// (or when R2 fails) the local incident folder. It returns the R2 key or the local path.
func (s *Service) keepBundle(ctx context.Context, b Bundle, data []byte) (string, error) {
	if up := s.uploader(); up != nil {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
		err := up.PutIncident(ctx, bundleKey(b), data)
		cancel()
		if err == nil {
			return bundleKey(b), nil
		}
		slog.Warn("sentinel: R2 refused the incident bundle; keeping it locally", "err", err)
	}
	return s.keepLocally(b, data)
}

// uploader returns the private bundle storage, or nil when the platform keeps files locally.
func (s *Service) uploader() BundleUploader {
	if s.Uploader != nil {
		return s.Uploader
	}
	if s.Platform == nil || s.Platform.Text("media.storage") != "r2" {
		return nil
	}
	p := s.Platform
	return &media.S3{Endpoint: p.Text("media.r2_endpoint"), PublicBucket: p.Text("media.r2_public_bucket"),
		PrivateBucket: p.Text("media.r2_private_bucket"), AccessKey: p.Text("media.r2_access_key_id"),
		SecretKey: p.Secret("media.r2_secret_access_key")}
}

// keepLocally writes the bundle under IncidentDir ("" = keep nothing). Without an incident id
// (the database was down) the file is named after the time.
func (s *Service) keepLocally(b Bundle, data []byte) (string, error) {
	if s.IncidentDir == "" {
		return "", nil
	}
	name := strconv.FormatInt(b.IncidentID, 10)
	if b.IncidentID == 0 {
		name = "nodb-" + b.At.Format("150405.000000000")
	}
	dir := filepath.Join(s.IncidentDir, b.At.Format("2006-01-02"))
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", err
	}
	path := filepath.Join(dir, name+".json")
	return path, os.WriteFile(path, data, 0o640)
}

// sos sends one alert for a problem, at most once per sosGap for the same fingerprint (shared
// between Sentinel processes through Valkey; in memory when Valkey is down). Like a login code it
// goes by WhatsApp first and by SMS to any number WhatsApp could not reach. Telegram, when set up,
// gets a copy too.
func (s *Service) sos(ctx context.Context, red *Redactor, fingerprint, text string) {
	if !s.firstSOS(ctx, fingerprint) {
		return
	}
	text = clipText(red.Clean(text), 900)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	s.mu.Lock()
	s.sosSent++
	s.mu.Unlock()
	_ = s.sendTelegram(ctx, text)
	failed := 0
	for _, phone := range s.sosNumbers(ctx) {
		if s.sendWhatsApp(ctx, phone, text) == nil {
			continue
		}
		if s.sendSMS(ctx, phone, text) != nil {
			failed++
		}
	}
	if failed > 0 {
		slog.Warn("sentinel: some SOS alerts reached nobody (neither WhatsApp nor SMS)", "failed", failed)
	}
}

// SOSSent is how many SOS alerts this process has sent (for tests and the status line).
func (s *Service) SOSSent() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sosSent
}

// firstSOS claims the right to alert for fingerprint for the next sosGap.
func (s *Service) firstSOS(ctx context.Context, fingerprint string) bool {
	if s.Valkey != nil {
		claimed, err := s.Valkey.SetNX(ctx, "sentinel:sos:"+fingerprint, "1", sosGap).Result()
		if err == nil {
			return claimed
		}
		// Valkey is down: fall back to this process's memory.
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if last, seen := s.sosAt[fingerprint]; seen && s.now().Sub(last) < sosGap {
		return false
	}
	s.sosAt[fingerprint] = s.now()
	return true
}

// sendTelegram posts the alert to the owner's Telegram chat, when one is set up. The bot token sits
// in the address, so errors are reported without it.
func (s *Service) sendTelegram(ctx context.Context, text string) error {
	if s.Platform == nil {
		return errors.New("telegram is not set up")
	}
	token, chat := s.Platform.Secret("sentinel.telegram_bot_token"), s.Platform.Text("sentinel.telegram_chat_id")
	if token == "" || chat == "" {
		return errors.New("telegram is not set up")
	}
	base := s.TelegramBase
	if base == "" {
		base = "https://api.telegram.org"
	}
	body, _ := json.Marshal(map[string]string{"chat_id": chat, "text": "HyperLocall " + text})
	err := s.post(ctx, base+"/bot"+token+"/sendMessage", nil, body)
	if err != nil {
		slog.Warn("sentinel: Telegram SOS failed") // never the error itself: it holds the token
	}
	return err
}

// sosNumbers returns the SOS phone numbers, or the active owners' phones when none are set. The
// numbers go only to WhatsApp or the SMS company and are never logged.
func (s *Service) sosNumbers(ctx context.Context) []string {
	if s.Platform == nil {
		return nil
	}
	numbers := s.Platform.List("sentinel.sos_whatsapp_numbers")
	if len(numbers) > 0 || s.Store.Pool == nil {
		return numbers
	}
	rows, err := s.Store.Pool.Query(ctx, `SELECT phone FROM admin_users WHERE role = 'owner' AND is_active AND phone <> ''`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	for rows.Next() {
		var phone string
		if rows.Scan(&phone) == nil {
			numbers = append(numbers, phone)
		}
	}
	return numbers
}

// sendWhatsApp sends the alert to one phone with the approved WhatsApp template.
func (s *Service) sendWhatsApp(ctx context.Context, phone, text string) error {
	p := s.Platform
	if p == nil || p.Text("whatsapp.provider") != "meta" {
		return errors.New("whatsapp is not set up")
	}
	base := s.WhatsAppBase
	if base == "" {
		base = "https://graph.facebook.com"
	}
	body, _ := json.Marshal(map[string]any{"messaging_product": "whatsapp", "to": strings.TrimPrefix(phone, "+"), "type": "template",
		"template": map[string]any{"name": p.Text("whatsapp.template_name"), "language": map[string]string{"code": p.Text("whatsapp.template_language")},
			"components": []map[string]any{{"type": "body", "parameters": []map[string]string{
				{"type": "text", "text": "HyperLocall SOS"}, {"type": "text", "text": text}}}}}})
	return s.post(ctx, base+"/v21.0/"+p.Text("whatsapp.phone_number_id")+"/messages",
		map[string]string{"Authorization": "Bearer " + p.Secret("whatsapp.access_token")}, body)
}

// sendSMS sends the alert to one phone with the MSG91 alert template (the SMS company used for
// login codes). Development drivers only write a log line, without the number.
func (s *Service) sendSMS(ctx context.Context, phone, text string) error {
	p := s.Platform
	if p == nil {
		return errors.New("sms is not set up")
	}
	switch p.Text("sms.driver") {
	case "msg91":
	case "console", "fake":
		if p.IsProduction() {
			return errors.New("a development SMS driver is not allowed in production")
		}
		slog.Info("sentinel SOS by SMS (development, not sent)", "text", text)
		return nil
	default:
		return errors.New("sms is not set up")
	}
	tmpl, key := p.Text("sms.msg91_alert_template_id"), p.Secret("sms.msg91_auth_key")
	if tmpl == "" || key == "" {
		return errors.New("the alert SMS template is not set up")
	}
	base := s.SMSBase
	if base == "" {
		base = "https://control.msg91.com"
	}
	body, _ := json.Marshal(map[string]any{"template_id": tmpl,
		"recipients": []map[string]string{{"mobiles": strings.TrimPrefix(phone, "+"), "message": clipText(text, 140)}}})
	return s.post(ctx, base+"/api/v5/flow", map[string]string{"authkey": key}, body)
}

// post sends JSON with extra headers and checks for a 2xx answer.
func (s *Service) post(ctx context.Context, address string, headers map[string]string, body []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(body))
	if err != nil {
		return errors.New("bad alert address")
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("alert service did not answer")
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode >= 300 {
		return fmt.Errorf("alert service answered %d", resp.StatusCode)
	}
	return nil
}
