// Package notify tells people what happened, cheapest first (MASTER_PROMPT 5.3 "notify"):
//
//  1. every notification is written to our own inbox (the apps' notification list);
//  2. it is pushed over our own live connection (WebSocket, channel user:<id>); the app's receipt
//     marks it delivered — no third party, no cost;
//  3. only if no receipt comes (the app is closed or the phone asleep) and the owner switched them
//     on: Firebase (Android) or Apple push (iPhone);
//  4. the HyperLocall Telegram bot, in every app, for people whose phone is linked there (every
//     sign-in links it): when push reached nobody, or always (setting telegram.notes);
//  5. WhatsApp templates (optional) for people who opted in, and SMS only if the owner switches an
//     SMS company on, when nothing else reached the person.
//
// Quiet hours hold back everything but urgent notes until morning. A newer note with the same
// collapse key replaces the older one. Phone numbers never reach the logs.
package notify

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/jobs"
	"hyperlocall/internal/realtime"
	"hyperlocall/internal/settings"
	"hyperlocall/internal/users"
)

// init registers the notification settings.
func init() {
	g := "Notifications"
	settings.Register(
		settings.Def{Key: "notify.ack_wait_seconds", Group: g, Kind: settings.KindNumber, Unit: "seconds", Default: "8", Min: 2, Max: 120,
			Label: "Wait for the app's receipt before using push", Help: ""},
		settings.Def{Key: "notify.quiet_start_minute", Group: g, Kind: settings.KindNumber, Unit: "minutes after midnight", Default: "1320", Min: 0, Max: 1439,
			Label: "Quiet hours start", Help: "Only urgent notes are sent outside the app during quiet hours. 1320 = 22:00."},
		settings.Def{Key: "notify.quiet_end_minute", Group: g, Kind: settings.KindNumber, Unit: "minutes after midnight", Default: "480", Min: 0, Max: 1439,
			Label: "Quiet hours end", Help: "480 = 08:00."},
		settings.Def{Key: "push.fcm_on", Group: g, Kind: settings.KindBool, Default: "false", Label: "Send push through Firebase (Android)", Help: ""},
		settings.Def{Key: "telegram.notes", Group: g, Kind: settings.KindChoice, Default: "fallback", Options: []string{"fallback", "always", "off"},
			Label: "Notifications on Telegram",
			Help:  "fallback: when push reached none of the person's phones (or push is off). always: on Telegram as well as push. off: codes only."},
		settings.Def{Key: "push.fcm_service_account_json", Group: g, Kind: settings.KindSecret, Label: "Firebase service account (JSON)", Help: ""},
		settings.Def{Key: "push.apns_on", Group: g, Kind: settings.KindBool, Default: "false", Label: "Send push through Apple (iPhone)", Help: ""},
		settings.Def{Key: "push.apns_key_p8", Group: g, Kind: settings.KindSecret, Label: "Apple push key (.p8 text)", Help: ""},
		settings.Def{Key: "push.apns_key_id", Group: g, Kind: settings.KindText, Default: "", Pattern: `^([A-Z0-9]{10})?$`, PatternHelp: "10 letters and digits",
			Label: "Apple key id", Help: ""},
		settings.Def{Key: "push.apns_team_id", Group: g, Kind: settings.KindText, Default: "", Pattern: `^([A-Z0-9]{10})?$`, PatternHelp: "10 letters and digits",
			Label: "Apple team id", Help: ""},
		settings.Def{Key: "push.apns_bundle_ids", Group: g, Kind: settings.KindText, Default: "",
			Pattern:     `^([a-z]+:[A-Za-z][A-Za-z0-9-]*(\.[A-Za-z][A-Za-z0-9-]*)+(,[a-z]+:[A-Za-z][A-Za-z0-9-]*(\.[A-Za-z][A-Za-z0-9-]*)+)*)?$`,
			PatternHelp: "app:bundle id pairs, like customer:com.example.shop",
			Label:       "iPhone bundle id of each app",
			Help:        "Set by the owner: must match each app's bundle identifier in App Store Connect. Not built in."},
	)
	// Startup check (production): Android push must be on and set up (store orders and pilot offers
	// depend on it); iPhone push, when on, needs its key, key id and team id.
	settings.RegisterCheck(func(get settings.Getter, production bool) []string {
		var p []string
		if production && (get("push.fcm_on") != "true" || get("push.fcm_service_account_json") == "") {
			p = append(p, "Android push (Firebase) must be on with its service account JSON")
		}
		if get("push.apns_on") == "true" && (get("push.apns_key_p8") == "" || get("push.apns_key_id") == "" || get("push.apns_team_id") == "" ||
			get("push.apns_bundle_ids") == "") {
			p = append(p, "iPhone push needs the .p8 key, the key id, the team id and each app's bundle id")
		}
		return p
	})
}

// apnsTopic returns the iPhone bundle id of an app (customer, partner, pilot), "" if unknown.
func apnsTopic(list, app string) string {
	for _, pair := range strings.Split(list, ",") {
		if name, id, ok := strings.Cut(strings.TrimSpace(pair), ":"); ok && name == app {
			return id
		}
	}
	return ""
}

// Priorities.
const (
	PriorityLow    = "low"
	PriorityNormal = "normal"
	PriorityHigh   = "high" // goes out even in quiet hours (a new order, a job offer, "arriving")
)

// Note is one notification to one person in one app.
type Note struct {
	// Kind names what happened, for example order.delivered (the app picks the screen from it).
	Kind     string
	Title    string
	Body     string
	Data     map[string]string
	Priority string
	// Collapse makes a newer note with the same key replace this one.
	Collapse string
	// SMS lets this note fall back to an SMS when nothing else reached the person.
	SMS bool
	// WhatsApp sends this note as the order-update template to customers who opted in.
	WhatsApp bool
	// Service is the service the note is about ("" = none). A note about a service the person cannot
	// see (switched off, or testing for others) is never sent or listed, unless it is an update on
	// something they already placed (see orderUpdate).
	Service string
}

// Engine stores and delivers notifications.
type Engine struct {
	// Pool is the database.
	Pool *pgxpool.Pool
	// Settings holds the channels and keys.
	Settings *settings.Store
	// RT is the live connection.
	RT realtime.Publisher
	// Outside sends push, WhatsApp and SMS (nil = the senders chosen from the settings).
	Outside Outside
	// Telegram sends notes through the HyperLocall bot (nil = no Telegram).
	Telegram TelegramNotes
	// Now returns the current time (tests may fix it).
	Now func() time.Time
	// Fake records outside messages in tests and staging (the "fake" drivers).
	Fake *FakeOutbox
	// ServiceShown answers whether a person may see a service in an app (nil = all are shown). The app
	// sets it from the switchboard.
	ServiceShown func(ctx context.Context, app, userID, serviceKey string) bool

	liveOnce   sync.Once
	liveSender *live
}

// now returns the current time.
func (e *Engine) now() time.Time {
	if e != nil && e.Now != nil {
		return e.Now()
	}
	return time.Now()
}

// apps are the apps a person may get notes in.
var apps = []string{auth.KindCustomer, auth.KindPartner, auth.KindPilot}

// Send stores a note and queues its delivery inside q (a transaction), so a note is sent only if the
// change that caused it is saved. A nil engine sends nothing (packages may run without one).
func (e *Engine) Send(ctx context.Context, q db.Querier, userID, app string, n Note) error {
	if e == nil || userID == "" {
		return nil
	}
	if !slices.Contains(apps, app) {
		return errors.New("unknown app " + app)
	}
	// Synthetic test accounts (Sentinel's journey) are never notified.
	var synthetic bool
	if err := q.QueryRow(ctx, `SELECT is_synthetic FROM users WHERE id::text = $1`, userID).Scan(&synthetic); err != nil && !db.IsNoRows(err) {
		return err
	}
	if synthetic {
		return nil
	}
	if n.Priority == "" {
		n.Priority = PriorityNormal
	}
	data := n.Data
	if data == nil {
		data = map[string]string{}
	}
	if n.SMS {
		data["sms"] = "1"
	}
	if n.WhatsApp {
		data["whatsapp"] = "1"
	}
	if n.Service != "" {
		data["service"] = n.Service
	}
	if e.hiddenFor(ctx, app, userID, n.Kind, data) {
		return nil // off = invisible: nothing about a hidden service reaches anyone
	}
	raw, _ := json.Marshal(data)
	if n.Collapse != "" {
		if _, err := q.Exec(ctx, `UPDATE notifications SET superseded_at = now() WHERE user_id::text = $1 AND app = $2 AND collapse_key = $3
			AND superseded_at IS NULL`, userID, app, n.Collapse); err != nil {
			return err
		}
	}
	var id int64
	if err := q.QueryRow(ctx, `INSERT INTO notifications (user_id, app, kind, title, body, data, priority, collapse_key) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id`, userID, app, n.Kind, trim(n.Title, 120), trim(n.Body, 400), raw, n.Priority, trim(n.Collapse, 64)).Scan(&id); err != nil {
		return err
	}
	return jobs.Enqueue(ctx, q, jobDeliver, idPayload{ID: id})
}

// ToStore sends a note to the active staff of a store with one of the roles (all roles when none).
func (e *Engine) ToStore(ctx context.Context, q db.Querier, storeID string, roles []string, n Note) error {
	if e == nil || storeID == "" {
		return nil
	}
	// The hidden synthetic test store (Sentinel's journey) is never notified: no SMS every 5 minutes.
	rows, err := q.Query(ctx, `SELECT DISTINCT ps.user_id::text FROM partner_staff ps JOIN stores st ON st.id = ps.store_id
		WHERE ps.store_id::text = $1 AND ps.is_active AND NOT st.is_synthetic AND (cardinality($2::text[]) = 0 OR ps.role = ANY($2))`,
		storeID, roles)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := e.Send(ctx, q, id, auth.KindPartner, n); err != nil {
			return err
		}
	}
	return nil
}

// trim shortens text to at most n characters.
func trim(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		r = r[:n]
	}
	return string(r)
}

// Job kinds.
const (
	jobDeliver  = "notify.deliver"
	jobFallback = "notify.fallback"
)

// idPayload names one notification.
type idPayload struct {
	ID int64 `json:"id"`
}

// stored is a notification as the delivery jobs and the apps see it.
type stored struct {
	ID         int64             `json:"id"`
	UserID     string            `json:"-"`
	App        string            `json:"app"`
	Kind       string            `json:"kind"`
	Title      string            `json:"title"`
	Body       string            `json:"body"`
	Data       map[string]string `json:"data"`
	Priority   string            `json:"priority"`
	Collapse   string            `json:"collapse_key,omitempty"`
	CreatedAt  time.Time         `json:"created_at"`
	Delivered  bool              `json:"-"`
	Superseded bool              `json:"-"`
	Read       bool              `json:"read"`
}

// load reads one notification.
func (e *Engine) load(ctx context.Context, id int64) (*stored, error) {
	var n stored
	var delivered, superseded, read *time.Time
	err := e.Pool.QueryRow(ctx, `SELECT id, user_id::text, app, kind, title, body, data, priority, collapse_key, created_at, delivered_at, superseded_at, read_at
		FROM notifications WHERE id = $1`, id).Scan(&n.ID, &n.UserID, &n.App, &n.Kind, &n.Title, &n.Body, &n.Data, &n.Priority, &n.Collapse, &n.CreatedAt,
		&delivered, &superseded, &read)
	n.Delivered, n.Superseded, n.Read = delivered != nil || read != nil, superseded != nil, read != nil
	return &n, err
}

// RegisterJobs connects the delivery jobs to the worker.
func (e *Engine) RegisterJobs(w *jobs.Worker) {
	w.Handle(jobDeliver, func(ctx context.Context, raw json.RawMessage) error {
		n, err := e.payload(ctx, raw)
		if err != nil || n == nil {
			return err
		}
		if e.hiddenFor(ctx, n.App, n.UserID, n.Kind, n.Data) {
			return nil // switched off after it was queued
		}
		e.RT.Publish(ctx, "user:"+n.UserID, "notification", n)
		if !e.outsidePossible(n) {
			return nil
		}
		wait := time.Duration(e.Settings.Int("notify.ack_wait_seconds")) * time.Second
		return jobs.Enqueue(ctx, e.Pool, jobFallback, idPayload{ID: n.ID}, jobs.After(wait))
	})
	w.Handle(jobFallback, func(ctx context.Context, raw json.RawMessage) error {
		n, err := e.payload(ctx, raw)
		if err != nil || n == nil || n.Delivered || n.Superseded || e.now().Sub(n.CreatedAt) > 6*time.Hour {
			return err // the app has it, a newer one replaced it, or it is too old to matter
		}
		if wait := e.quietLeft(n); wait > 0 {
			return jobs.Enqueue(ctx, e.Pool, jobFallback, idPayload{ID: n.ID}, jobs.After(wait), jobs.Dedupe("notify.quiet:"+strconv.FormatInt(n.ID, 10)))
		}
		return e.outside(ctx, n)
	})
}

// payload reads a job's notification (nil when it no longer exists).
func (e *Engine) payload(ctx context.Context, raw json.RawMessage) (*stored, error) {
	var p idPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, jobs.Permanent(err)
	}
	n, err := e.load(ctx, p.ID)
	if db.IsNoRows(err) {
		return nil, nil
	}
	return n, err
}

// TelegramNotes sends a note to the Telegram chat linked to a phone (package telegram).
type TelegramNotes interface {
	// Ready reports whether the bot can send right now.
	Ready() bool
	// SendNote sends the title and body and returns the message id.
	SendNote(ctx context.Context, phone, title, body string) (string, error)
}

// telegramOn reports whether notes may go by Telegram.
func (e *Engine) telegramOn() bool {
	return e.Telegram != nil && e.Settings.Text("telegram.notes") != "off" && e.Telegram.Ready()
}

// outsidePossible reports whether any channel outside the app could carry this note.
func (e *Engine) outsidePossible(n *stored) bool {
	return e.Settings.Bool("push.fcm_on") || e.Settings.Bool("push.apns_on") || e.telegramOn() ||
		(n.Data["whatsapp"] == "1" && e.Settings.Text("whatsapp.provider") != "off") ||
		(n.Data["sms"] == "1" && e.Settings.Bool("sms.alerts_on"))
}

// quietLeft is how long until quiet hours end (0 = not quiet, or the note is urgent).
func (e *Engine) quietLeft(n *stored) time.Duration {
	if n.Priority == PriorityHigh {
		return 0
	}
	return e.quietLeftWith(n, int(e.Settings.Int("notify.quiet_start_minute")), int(e.Settings.Int("notify.quiet_end_minute")))
}

// quietLeftWith is quietLeft for given quiet hours (minutes after midnight, India time).
func (e *Engine) quietLeftWith(n *stored, start, end int) time.Duration {
	if n.Priority == PriorityHigh {
		return 0
	}
	now := e.now().In(time.FixedZone("IST", 5*3600+1800))
	m := now.Hour()*60 + now.Minute()
	quiet := (start <= end && m >= start && m < end) || (start > end && (m >= start || m < end))
	if !quiet {
		return 0
	}
	left := end - m
	if left <= 0 {
		left += 24 * 60
	}
	return time.Duration(left) * time.Minute
}

// ---------------------------------------------------------------- the apps' side

// Ack is the app's receipt over the live connection: {"ids":[1,2,3]}. Only the person's own notes
// are marked.
func (e *Engine) Ack(ctx context.Context, p auth.Principal, raw json.RawMessage) error {
	var in struct {
		IDs []int64 `json:"ids"`
	}
	if err := json.Unmarshal(raw, &in); err != nil || len(in.IDs) == 0 || len(in.IDs) > 200 {
		return nil
	}
	_, err := e.Pool.Exec(ctx, `UPDATE notifications SET delivered_at = coalesce(delivered_at, now()) WHERE user_id::text = $1 AND id = ANY($2)`, p.ID, in.IDs)
	return err
}

// Routes registers the inbox, device and webhook endpoints.
func (e *Engine) Routes(mux *http.ServeMux, tokens *auth.Tokens) {
	people := tokens.Require([]string{auth.KindCustomer, auth.KindPartner, auth.KindPilot})
	mux.Handle("GET /v1/notifications", people(http.HandlerFunc(e.inbox)))
	mux.Handle("POST /v1/notifications/read", people(http.HandlerFunc(e.markRead)))
	mux.Handle("POST /v1/devices", people(http.HandlerFunc(e.addDevice)))
	mux.Handle("POST /v1/devices/remove", people(http.HandlerFunc(e.removeDevice)))
	mux.HandleFunc("GET /v1/webhooks/whatsapp", e.whatsappVerify)
	mux.HandleFunc("POST /v1/webhooks/whatsapp", e.whatsappStatus)
}

// inbox lists the caller's notes in this app, newest first (?before=<id> for older ones). Showing
// them counts as delivered.
func (e *Engine) inbox(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	before := int64(httpx.QueryInt(r, "before", 0, 0, 1<<30))
	rows, err := e.Pool.Query(r.Context(), `SELECT id, app, kind, title, body, data, priority, collapse_key, created_at, read_at IS NOT NULL
		FROM notifications WHERE user_id::text = $1 AND app = $2 AND superseded_at IS NULL AND ($3 = 0 OR id < $3) ORDER BY id DESC LIMIT 50`, p.ID, p.Kind, before)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (stored, error) {
		var n stored
		return n, row.Scan(&n.ID, &n.App, &n.Kind, &n.Title, &n.Body, &n.Data, &n.Priority, &n.Collapse, &n.CreatedAt, &n.Read)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if len(list) > 0 {
		_, _ = e.Pool.Exec(r.Context(), `UPDATE notifications SET delivered_at = coalesce(delivered_at, now()) WHERE user_id::text = $1 AND app = $2 AND id >= $3`,
			p.ID, p.Kind, list[len(list)-1].ID)
	}
	var unread int
	_ = e.Pool.QueryRow(r.Context(), `SELECT count(*) FROM notifications WHERE user_id::text = $1 AND app = $2 AND read_at IS NULL AND superseded_at IS NULL`,
		p.ID, p.Kind).Scan(&unread)
	shown := []stored{}
	for _, n := range list {
		if !e.hiddenFor(r.Context(), n.App, p.ID, n.Kind, n.Data) {
			shown = append(shown, n)
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"notifications": shown, "unread": unread})
}

// markRead marks notes read. Body: {"ids":[...]} or {"all":true}.
func (e *Engine) markRead(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs []int64 `json:"ids"`
		All bool    `json:"all"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if len(req.IDs) > 500 {
		httpx.WriteError(w, r, httpx.Unprocessable("too_many", "Up to 500 at a time."))
		return
	}
	p := auth.MustPrincipal(r)
	if _, err := e.Pool.Exec(r.Context(), `UPDATE notifications SET read_at = coalesce(read_at, now()), delivered_at = coalesce(delivered_at, now())
		WHERE user_id::text = $1 AND app = $2 AND ($3 OR id = ANY($4))`, p.ID, p.Kind, req.All, req.IDs); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// addDevice registers a phone for push. Body: {"provider":"fcm","token":"..."}. A token moves to
// the person who registered it last (a shared or resold phone).
func (e *Engine) addDevice(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Provider string `json:"provider"`
		Token    string `json:"token"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if (req.Provider != "fcm" && req.Provider != "apns") || len(req.Token) < 20 || len(req.Token) > 400 {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_device", "Send the push provider (fcm or apns) and its token."))
		return
	}
	p := auth.MustPrincipal(r)
	if _, err := e.Pool.Exec(r.Context(), `INSERT INTO push_devices (user_id, app, provider, token) VALUES ($1, $2, $3, $4)
		ON CONFLICT (token) DO UPDATE SET user_id = EXCLUDED.user_id, app = EXCLUDED.app, provider = EXCLUDED.provider, last_seen_at = now()`,
		p.ID, p.Kind, req.Provider, req.Token); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// removeDevice stops push to a phone (sign-out). Body: {"token":"..."}.
func (e *Engine) removeDevice(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token string `json:"token"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if _, err := e.Pool.Exec(r.Context(), `DELETE FROM push_devices WHERE token = $1 AND user_id::text = $2`, req.Token, auth.MustPrincipal(r).ID); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// logMessage records one outside message (never the phone number).
func (e *Engine) logMessage(ctx context.Context, noteID int64, channel, status, ref, detail string) {
	if _, err := e.Pool.Exec(ctx, `INSERT INTO message_log (notification_id, channel, status, provider_ref, detail) VALUES ($1, $2, $3, $4, $5)`,
		noteID, channel, status, trim(ref, 120), trim(detail, 300)); err != nil {
		slog.WarnContext(ctx, "message log failed", "err", err)
	}
}

// whatsappAllowed reports whether a customer agreed to WhatsApp messages (DPDP consent).
func whatsappAllowed(ctx context.Context, q db.Querier, userID string) bool {
	ok, err := users.HasConsent(ctx, q, userID, "whatsapp")
	return err == nil && ok
}

// orderUpdate reports whether a note kind is an update on something the person already placed or
// is doing (an order, booking, return, refund, parcel, pickup, claim or payment). Those still reach
// them after a service is switched off: a placed order is finished, never abandoned.
func orderUpdate(kind string) bool {
	for _, prefix := range []string{"order.", "booking.", "return.", "refund.", "parcel.", "scrap.", "claim.", "payment.", "job.", "prescription."} {
		if strings.HasPrefix(kind, prefix) {
			return true
		}
	}
	return false
}

// hiddenFor reports whether a note must not reach this person because it is about a service they
// cannot see.
func (e *Engine) hiddenFor(ctx context.Context, app, userID, kind string, data map[string]string) bool {
	svc := data["service"]
	if svc == "" || e.ServiceShown == nil || orderUpdate(kind) {
		return false
	}
	return !e.ServiceShown(ctx, app, userID, svc)
}
