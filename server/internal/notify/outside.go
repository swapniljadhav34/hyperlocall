package notify

// Messages outside the app: push (FCM, APNs), WhatsApp templates (Meta Cloud API) and SMS (MSG91
// with a DLT-registered template). Each is used only when switched on in the console; the fake
// drivers record messages for tests and staging, and production refuses them.

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/settings"
)

// init registers the WhatsApp and alert SMS settings.
func init() {
	g := "Messaging"
	settings.Register(
		settings.Def{Key: "whatsapp.provider", Group: g, Kind: settings.KindChoice, Default: "off", Options: []string{"off", "meta", "fake"},
			NotInProduction: []string{"fake"}, Label: "WhatsApp messages", Help: "Optional. meta: the WhatsApp Cloud API with approved templates. Only people who opted in get them (customers, shops and pilots), and only when push and Telegram reached nobody."},
		settings.Def{Key: "whatsapp.phone_number_id", Group: g, Kind: settings.KindText, Default: "", Pattern: `^([0-9]{6,20})?$`, PatternHelp: "digits",
			Label: "WhatsApp phone number id", Help: ""},
		settings.Def{Key: "whatsapp.access_token", Group: g, Kind: settings.KindSecret, Label: "WhatsApp access token", Help: ""},
		settings.Def{Key: "whatsapp.app_secret", Group: g, Kind: settings.KindSecret, Label: "WhatsApp app secret (checks status callbacks)", Help: ""},
		settings.Def{Key: "whatsapp.verify_token", Group: g, Kind: settings.KindSecret, Label: "WhatsApp webhook verify token", Help: ""},
		settings.Def{Key: "whatsapp.template_name", Group: g, Kind: settings.KindText, Default: "order_update", Pattern: `^[a-z0-9_]{2,60}$`,
			PatternHelp: "the approved template's name", Label: "Order update template", Help: "Two body variables: the title and the text."},
		settings.Def{Key: "whatsapp.template_language", Group: g, Kind: settings.KindText, Default: "en", Pattern: `^[a-z]{2}(_[A-Z]{2})?$`,
			PatternHelp: "like en or hi", Label: "Template language", Help: ""},
		settings.Def{Key: "sms.alerts_on", Group: g, Kind: settings.KindBool, Default: "false", Label: "Send urgent alerts by SMS when nothing else reached",
			Help: "For a store's new order. Costs money per message."},
		settings.Def{Key: "sms.msg91_alert_template_id", Group: g, Kind: settings.KindText, Default: "", Pattern: `^([A-Za-z0-9]{6,40})?$`,
			PatternHelp: "the DLT-approved flow template id", Label: "Alert SMS template (MSG91)", Help: "It must contain the ##message## variable."},
	)
	settings.RegisterCheck(func(get settings.Getter, production bool) []string {
		if get("whatsapp.provider") == "meta" && (get("whatsapp.phone_number_id") == "" || get("whatsapp.access_token") == "" || get("whatsapp.app_secret") == "") {
			return []string{"WhatsApp needs the phone number id, the access token and the app secret"}
		}
		return nil
	})
}

// Outside sends messages outside the app.
type Outside interface {
	// Push sends to one device (provider fcm or apns; topic is the iPhone app's bundle id).
	Push(ctx context.Context, provider, token, topic string, m Message) error
	// WhatsApp sends the order-update template and returns the provider's message id.
	WhatsApp(ctx context.Context, phone string, params []string) (string, error)
	// SMS sends an alert text.
	SMS(ctx context.Context, phone, text string) error
}

// FakeOutbox records outside messages (tests and staging).
type FakeOutbox struct {
	mu   sync.Mutex
	Sent []string // "push:<token>:<title>", "whatsapp:<phone>:<title>", "sms:<phone>:<text>"
}

// add records one message.
func (f *FakeOutbox) add(s string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Sent = append(f.Sent, s)
}

// List returns what was sent so far.
func (f *FakeOutbox) List() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.Sent...)
}

// live picks the senders from the settings on every message (a change applies at once).
type live struct {
	e *Engine

	mu      sync.Mutex
	fcmRaw  string
	fcm     *FCM
	apnsRaw string
	apns    *APNs
}

// Push implements Outside.
func (l *live) Push(ctx context.Context, provider, token, topic string, m Message) error {
	s := l.e.Settings
	if l.e.Fake != nil && !s.IsProduction() { // tests and staging record push instead of sending it
		l.e.Fake.add("push:" + token + ":" + m.Title)
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	switch provider {
	case "fcm":
		raw := s.Secret("push.fcm_service_account_json")
		if raw == "" {
			return errors.New("firebase is not set up")
		}
		if raw != l.fcmRaw || l.fcm == nil {
			f, err := NewFCM([]byte(raw))
			if err != nil {
				return err
			}
			l.fcm, l.fcmRaw = f, raw
		}
		return l.fcm.Send(ctx, token, m)
	case "apns":
		raw := s.Secret("push.apns_key_p8") + "|" + s.Text("push.apns_key_id") + "|" + s.Text("push.apns_team_id")
		if s.Secret("push.apns_key_p8") == "" {
			return errors.New("apple push is not set up")
		}
		if raw != l.apnsRaw || l.apns == nil {
			a, err := NewAPNs(s.Secret("push.apns_key_p8"), s.Text("push.apns_key_id"), s.Text("push.apns_team_id"))
			if err != nil {
				return err
			}
			l.apns, l.apnsRaw = a, raw
		}
		return l.apns.Send(ctx, token, topic, m)
	}
	return errors.New("unknown push provider")
}

// httpClient is used for WhatsApp and SMS.
var httpClient = &http.Client{Timeout: 10 * time.Second}

// WhatsApp implements Outside (Meta Cloud API; only the phone and the template's text are sent).
func (l *live) WhatsApp(ctx context.Context, phone string, params []string) (string, error) {
	s := l.e.Settings
	switch s.Text("whatsapp.provider") {
	case "fake":
		if l.e.Fake == nil || s.IsProduction() {
			return "", errors.New("fake WhatsApp is not allowed here")
		}
		l.e.Fake.add("whatsapp:" + phone + ":" + strings.Join(params, "|"))
		return "wamid.fake." + strconv.FormatInt(time.Now().UnixNano(), 36), nil
	case "meta":
	default:
		return "", errors.New("whatsapp is off")
	}
	parts := make([]map[string]string, 0, len(params))
	for _, p := range params {
		parts = append(parts, map[string]string{"type": "text", "text": trim(p, 300)})
	}
	body, _ := json.Marshal(map[string]any{"messaging_product": "whatsapp", "to": strings.TrimPrefix(phone, "+"), "type": "template",
		"template": map[string]any{"name": s.Text("whatsapp.template_name"), "language": map[string]string{"code": s.Text("whatsapp.template_language")},
			"components": []map[string]any{{"type": "body", "parameters": parts}}}})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://graph.facebook.com/v21.0/"+s.Text("whatsapp.phone_number_id")+"/messages", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+s.Secret("whatsapp.access_token"))
	req.Header.Set("Content-Type", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var out struct {
		Messages []struct {
			ID string `json:"id"`
		} `json:"messages"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&out)
	if resp.StatusCode >= 300 || len(out.Messages) == 0 {
		return "", fmt.Errorf("whatsapp returned %d", resp.StatusCode)
	}
	return out.Messages[0].ID, nil
}

// SMS implements Outside (MSG91 flow with a DLT template holding ##message##).
func (l *live) SMS(ctx context.Context, phone, text string) error {
	s := l.e.Settings
	switch s.Text("sms.driver") {
	case "fake":
		if l.e.Fake == nil || s.IsProduction() {
			return errors.New("fake SMS is not allowed here")
		}
		l.e.Fake.add("sms:" + phone + ":" + text)
		return nil
	case "console":
		if s.IsProduction() {
			return errors.New("console SMS is not allowed in production")
		}
		slog.InfoContext(ctx, "alert SMS (console only)", "text", text) // never the phone number
		return nil
	case "msg91":
	case "off":
		return errors.New("SMS is off")
	default:
		return errors.New("unknown SMS driver")
	}
	tmpl := s.Text("sms.msg91_alert_template_id")
	if tmpl == "" || s.Secret("sms.msg91_auth_key") == "" {
		return errors.New("alert SMS is not set up")
	}
	body, _ := json.Marshal(map[string]any{"template_id": tmpl, "recipients": []map[string]string{{"mobiles": strings.TrimPrefix(phone, "+"), "message": trim(text, 140)}}})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://control.msg91.com/api/v5/flow", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("authkey", s.Secret("sms.msg91_auth_key"))
	req.Header.Set("Content-Type", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("msg91 returned %d", resp.StatusCode)
	}
	return nil
}

// sender returns the outside sender in use.
func (e *Engine) sender() Outside {
	if e.Outside != nil {
		return e.Outside
	}
	e.liveOnce.Do(func() { e.liveSender = &live{e: e} })
	return e.liveSender
}

// expired reports whether a note carries an expiry (a pilot's job offer) that has passed: such a
// note must never wake anyone.
func (e *Engine) expired(n *stored) bool {
	at, err := strconv.ParseInt(n.Data["expires_at"], 10, 64)
	return err == nil && at > 0 && e.now().Unix() >= at
}

// outside sends a note outside the app: push to the person's phones, then Telegram (when push reached
// nobody, or always), then the WhatsApp template (people who opted in), and an SMS only when an SMS
// company is on, the note allows it and nothing else reached. Every app gets the same channels.
func (e *Engine) outside(ctx context.Context, n *stored) error {
	if e.expired(n) {
		return nil
	}
	out := e.sender()
	msg := Message{Title: n.Title, Body: n.Body, Data: map[string]string{"notification_id": strconv.FormatInt(n.ID, 10), "kind": n.Kind},
		Urgent: n.Priority == PriorityHigh, Collapse: n.Collapse}
	for k, v := range n.Data {
		if k != "sms" && k != "whatsapp" {
			msg.Data[k] = v
		}
	}
	reached := 0
	rows, err := e.Pool.Query(ctx, `SELECT provider, token FROM push_devices WHERE user_id::text = $1 AND app = $2 AND last_seen_at > now() - interval '60 days'`,
		n.UserID, n.App)
	if err != nil {
		return err
	}
	type device struct{ provider, token string }
	devices, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (device, error) {
		var d device
		return d, r.Scan(&d.provider, &d.token)
	})
	if err != nil {
		return err
	}
	topic := apnsTopic(e.Settings.Text("push.apns_bundle_ids"), n.App)
	for _, d := range devices {
		if (d.provider == "fcm" && !e.Settings.Bool("push.fcm_on")) || (d.provider == "apns" && !e.Settings.Bool("push.apns_on")) {
			continue
		}
		err := out.Push(ctx, d.provider, d.token, topic, msg)
		switch {
		case errors.Is(err, ErrInvalidToken):
			_, _ = e.Pool.Exec(ctx, `DELETE FROM push_devices WHERE token = $1`, d.token)
		case err != nil:
			e.logMessage(ctx, n.ID, d.provider, "failed", "", err.Error())
		default:
			reached++
			e.logMessage(ctx, n.ID, d.provider, "sent", "", "")
		}
	}
	phone := ""
	_ = e.Pool.QueryRow(ctx, `SELECT coalesce(phone, '') FROM users WHERE id::text = $1 AND deleted_at IS NULL AND NOT is_blocked`, n.UserID).Scan(&phone)
	if phone == "" {
		return nil
	}
	if e.telegramOn() && (reached == 0 || e.Settings.Text("telegram.notes") == "always") {
		ref, err := e.Telegram.SendNote(ctx, phone, n.Title, n.Body)
		switch {
		case err == nil:
			reached++
			e.logMessage(ctx, n.ID, "telegram", "sent", ref, "")
		case errors.Is(err, auth.ErrTelegramNotLinked):
			e.logMessage(ctx, n.ID, "telegram", "skipped", "", "not linked")
		default:
			e.logMessage(ctx, n.ID, "telegram", "failed", "", err.Error())
		}
	}
	if reached == 0 && n.Data["whatsapp"] == "1" && e.Settings.Text("whatsapp.provider") != "off" && whatsappAllowed(ctx, e.Pool, n.UserID) {
		ref, err := out.WhatsApp(ctx, phone, []string{n.Title, n.Body})
		if err != nil {
			e.logMessage(ctx, n.ID, "whatsapp", "failed", "", err.Error())
		} else {
			reached++
			e.logMessage(ctx, n.ID, "whatsapp", "sent", ref, "")
		}
	}
	if reached == 0 && n.Data["sms"] == "1" && e.Settings.Bool("sms.alerts_on") && e.Settings.Text("sms.driver") != "off" {
		text := n.Title
		if n.Body != "" {
			text += ": " + n.Body
		}
		if err := out.SMS(ctx, phone, text); err != nil {
			e.logMessage(ctx, n.ID, "sms", "failed", "", err.Error())
			return nil
		}
		e.logMessage(ctx, n.ID, "sms", "sent", "", "")
	}
	return nil
}

// whatsappVerify answers Meta's webhook check (hub.challenge) when the verify token matches.
func (e *Engine) whatsappVerify(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	want := e.Settings.Secret("whatsapp.verify_token")
	if want == "" || q.Get("hub.mode") != "subscribe" || !hmac.Equal([]byte(q.Get("hub.verify_token")), []byte(want)) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	w.Header().Set("Content-Type", "text/plain")
	_, _ = w.Write([]byte(trim(q.Get("hub.challenge"), 100)))
}

// whatsappStatus records delivery statuses from Meta. The signature (HMAC-SHA256 of the raw body
// with the app secret) is checked first; anything else is refused.
func (e *Engine) whatsappStatus(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 256<<10))
	if err != nil {
		http.Error(w, "bad body", http.StatusBadRequest)
		return
	}
	secret := e.Settings.Secret("whatsapp.app_secret")
	sig := strings.TrimPrefix(r.Header.Get("X-Hub-Signature-256"), "sha256=")
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	if secret == "" || !hmac.Equal([]byte(hex.EncodeToString(mac.Sum(nil))), []byte(strings.ToLower(sig))) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	var ev struct {
		Entry []struct {
			Changes []struct {
				Value struct {
					Statuses []struct {
						ID     string `json:"id"`
						Status string `json:"status"`
					} `json:"statuses"`
				} `json:"value"`
			} `json:"changes"`
		} `json:"entry"`
	}
	if json.Unmarshal(body, &ev) != nil {
		http.Error(w, "bad body", http.StatusBadRequest)
		return
	}
	for _, en := range ev.Entry {
		for _, ch := range en.Changes {
			for _, st := range ch.Value.Statuses {
				status := map[string]string{"sent": "sent", "delivered": "delivered", "read": "read", "failed": "failed"}[st.Status]
				if status == "" || st.ID == "" {
					continue
				}
				if _, err := e.Pool.Exec(r.Context(), `UPDATE message_log SET status = $2, updated_at = now() WHERE channel = 'whatsapp' AND provider_ref = $1`,
					trim(st.ID, 120), status); err != nil {
					http.Error(w, "error", http.StatusInternalServerError)
					return
				}
			}
		}
	}
	w.WriteHeader(http.StatusOK)
}

// WhatsAppOwner sends an operations alert to an owner's own phone with the WhatsApp template (the
// owner turns this on in the AI settings). The text must already be free of personal data.
func (e *Engine) WhatsAppOwner(ctx context.Context, phone, text string) error {
	if e == nil {
		return nil
	}
	_, err := e.sender().WhatsApp(ctx, phone, []string{"HyperLocall alert", text})
	return err
}
