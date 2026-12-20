package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"hyperlocall/internal/settings"
)

// SMSSender delivers OTP messages.
type SMSSender interface {
	// SendOTP texts code to phone (E.164, for example +919876543210).
	SendOTP(ctx context.Context, phone, code string) error
}

// ConsoleSMS prints OTPs to the server log. Development only: production refuses it.
type ConsoleSMS struct{}

// SendOTP implements SMSSender.
func (ConsoleSMS) SendOTP(_ context.Context, phone, code string) error {
	slog.Warn("DEVELOPMENT OTP (never enabled in production)", "phone", phone, "code", code)
	return nil
}

// FakeSMS keeps codes in memory so tests (and the staging demo) can read them. Production refuses it.
type FakeSMS struct {
	// mu protects codes.
	mu sync.Mutex
	// codes holds the last code sent to each phone.
	codes map[string]string
	// channels holds how the last code went to each phone ("sms" or "whatsapp").
	channels map[string]string
}

// SendOTP implements SMSSender.
func (f *FakeSMS) SendOTP(_ context.Context, phone, code string) error {
	f.record(phone, code, "sms")
	return nil
}

// Put keeps a code as if it was sent by channel (the fake Telegram bot uses it).
func (f *FakeSMS) Put(phone, code, channel string) { f.record(phone, code, channel) }

// record keeps the last code sent to a phone and how it went.
func (f *FakeSMS) record(phone, code, channel string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.codes == nil {
		f.codes, f.channels = map[string]string{}, map[string]string{}
	}
	f.codes[phone], f.channels[phone] = code, channel
}

// Channel returns how the last code went to phone ("sms", "whatsapp" or "" if none).
func (f *FakeSMS) Channel(phone string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.channels[phone]
}

// Last returns the last code sent to phone ("" if none).
func (f *FakeSMS) Last(phone string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.codes[phone]
}

// MSG91 sends OTPs through MSG91's Flow API with a DLT-approved template (required for SMS in India).
type MSG91 struct {
	// AuthKey is the account's API key (sealed in the console).
	AuthKey string
	// TemplateID is the DLT-approved flow template; it must contain the ##otp## variable.
	TemplateID string
	// Client is the HTTP client (a 10-second timeout when nil).
	Client *http.Client
}

// msg91URL is MSG91's flow endpoint.
const msg91URL = "https://control.msg91.com/api/v5/flow"

// SendOTP implements SMSSender. Only the phone number and the code are sent: MSG91 needs both.
func (m MSG91) SendOTP(ctx context.Context, phone, code string) error {
	if m.AuthKey == "" || m.TemplateID == "" {
		return errors.New("msg91 is not set up")
	}
	body, _ := json.Marshal(map[string]any{
		"template_id": m.TemplateID,
		"recipients":  []map[string]string{{"mobiles": strings.TrimPrefix(phone, "+"), "otp": code}},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, msg91URL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("authkey", m.AuthKey)
	req.Header.Set("Content-Type", "application/json")
	client := m.Client
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("msg91 request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("msg91 returned status %d", resp.StatusCode)
	}
	return nil
}

// LiveSMS picks the SMS company from the console settings on every send, so a change applies at once.
type LiveSMS struct {
	// Settings holds sms.driver and the provider keys.
	Settings *settings.Store
	// Fake receives codes when the driver is "fake" (tests and staging).
	Fake *FakeSMS
}

// SendOTP implements SMSSender.
func (l LiveSMS) SendOTP(ctx context.Context, phone, code string) error {
	switch driver := l.Settings.Text("sms.driver"); driver {
	case "off":
		return errors.New("SMS is off")
	case "msg91":
		return MSG91{AuthKey: l.Settings.Secret("sms.msg91_auth_key"), TemplateID: l.Settings.Text("sms.msg91_template_id")}.SendOTP(ctx, phone, code)
	case "console":
		if l.Settings.IsProduction() {
			return errors.New("console SMS is not allowed in production")
		}
		return ConsoleSMS{}.SendOTP(ctx, phone, code)
	case "fake":
		if l.Settings.IsProduction() || l.Fake == nil {
			return errors.New("fake SMS is not allowed here")
		}
		return l.Fake.SendOTP(ctx, phone, code)
	default:
		return fmt.Errorf("unknown SMS driver %q", driver)
	}
}
