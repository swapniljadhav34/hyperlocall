package auth

// Guarding and delivering login codes (MASTER_PROMPT 5.20 step 6).
//
// Before a code is sent, an Android app proves it is the real app from Google Play on a real phone
// (Play Integrity, bound to a one-time number from POST /v1/auth/otp/nonce). This stops scripts
// from making us send codes to many numbers (SMS bombing and our bill). iPhones and web browsers
// cannot prove this yet: their codes share a platform-wide daily budget of their own.
//
// Codes go by Telegram (owner decision, Dec 2026: no SMS). WhatsApp is optional (setting
// login.otp_channel); SMS is used only if the owner switches an SMS company on again.

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"hyperlocall/internal/httpx"
	"hyperlocall/internal/integrity"
	"hyperlocall/internal/settings"
)

// init registers the login-code guard and channel settings, and their production checks.
func init() {
	g := "Login and security"
	settings.Register(
		settings.Def{Key: "login.integrity_check", Group: g, Kind: settings.KindChoice, Default: "warn", Options: []string{"off", "warn", "required"},
			NotInProduction: []string{"off"},
			Label:           "Check the Android app before sending a login code (Play Integrity)",
			Help: "required: Android apps that fail the check get no code. warn: they still get one, counted in the unverified budget below. " +
				"Switch to required once every app in use sends the check."},
		settings.Def{Key: "login.otp_unverified_per_day_total", Group: g, Kind: settings.KindNumber, Default: "1000", Min: 10, Max: 1_000_000,
			Label: "Login codes per day without an app check, whole platform",
			Help:  "iPhones, web browsers and Android apps that did not pass the check share this budget."},
		settings.Def{Key: "login.otp_channel", Group: g, Kind: settings.KindChoice, Default: "telegram",
			Options: []string{"telegram", "telegram_then_whatsapp", "whatsapp_first", "sms"},
			Label:   "Send login codes by",
			Help: "telegram: the HyperLocall Telegram bot (the person shares their number with it once). " +
				"telegram_then_whatsapp: Telegram when the number is connected there, else WhatsApp. " +
				"whatsapp_first: WhatsApp when it is on, else Telegram. sms: only if an SMS company is switched on."},
		settings.Def{Key: "login.android_packages", Group: g, Kind: settings.KindText, Default: "",
			Pattern:     `^([a-z]+:[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)+(,[a-z]+:[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)+)*)?$`,
			PatternHelp: "app:package pairs, like customer:com.example.shop,partner:com.example.partner",
			Label:       "Android package of each app",
			Help:        "Set by the owner: must match each app's applicationId on Google Play. Not built in."},
		settings.Def{Key: "whatsapp.otp_template_name", Group: "Messaging", Kind: settings.KindText, Default: "login_code",
			Pattern: `^[a-z0-9_]{2,60}$`, PatternHelp: "the approved authentication template's name",
			Label: "Login code template (WhatsApp)", Help: "An approved Authentication template with a copy-code button."},
	)
	// A live server must be able to deliver login codes: Telegram (the default), or WhatsApp or SMS
	// when the owner set those up. Without any of them nobody could sign in.
	settings.RegisterCheck(func(get settings.Getter, production bool) []string {
		if !production {
			return nil
		}
		tg := get("telegram.mode")
		if (tg == "webhook" || tg == "polling") || get("whatsapp.provider") == "meta" || get("sms.driver") == "msg91" {
			return nil
		}
		return []string{"Nobody can get a login code: turn Telegram on (telegram.mode webhook or polling, with the bot token and username)"}
	})
	settings.RegisterCheck(func(get settings.Getter, production bool) []string {
		if !production {
			return nil
		}
		var p []string
		// "warn" works without the Google key (directly shared APKs still sign in, counted in the
		// unverified budget); only "required" refuses apps, so only it needs the key and packages.
		if (get("login.integrity_check") == "required" || get("pilots.device_check") == "required") && get("pilots.play_integrity_json") == "" {
			p = append(p, "Play Integrity in required mode needs the Google service account JSON (pilots.play_integrity_json)")
		}
		if get("login.integrity_check") == "required" && get("login.android_packages") == "" {
			p = append(p, "the login app check in required mode needs each app's Android package (login.android_packages)")
		}
		if get("pilots.device_check") == "required" && get("pilots.android_package") == "" {
			p = append(p, "the pilot phone check in required mode needs the pilot app's Android package (pilots.android_package)")
		}
		if get("whatsapp.provider") == "meta" && get("whatsapp.verify_token") == "" {
			p = append(p, "WhatsApp needs the webhook verify token")
		}
		return p
	})
}

// nonceValid is how long a one-time number for the app check may be used.
const nonceValid = 10 * time.Minute

// otpNonceKey is the cache key that marks a one-time number as issued and unused.
func otpNonceKey(nonce string) string { return "otp-nonce:" + nonce }

// handleOTPNonce gives the app a one-time number to bind its Play Integrity statement to.
// Answers {"nonce": "...", "mode": "off|warn|required"}.
func (s *Service) handleOTPNonce(w http.ResponseWriter, r *http.Request) {
	if !s.Limiter.Allow(r.Context(), "otp-nonce-ip:"+httpx.ClientIP(r, s.TrustProxy), 30, 10*time.Minute) {
		httpx.WriteError(w, r, httpx.TooMany("Too many requests from your network. Please try again later."))
		return
	}
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	nonce := base64.RawURLEncoding.EncodeToString(b)
	if err := s.Cache.Set(r.Context(), otpNonceKey(nonce), []byte("1"), nonceValid); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"nonce": nonce, "mode": s.Settings.Text("login.integrity_check")})
}

// androidPackage returns the Android package of an app (customer, partner, pilot), "" if unknown.
func (s *Service) androidPackage(app string) string {
	for _, pair := range strings.Split(s.Settings.Text("login.android_packages"), ",") {
		if name, pkg, ok := strings.Cut(strings.TrimSpace(pair), ":"); ok && name == app {
			return pkg
		}
	}
	return ""
}

// verifier returns the Play Integrity checker: a test fake, or Google with the owner's key.
func (s *Service) verifier() (integrity.Verifier, error) {
	if s.Integrity != nil {
		return s.Integrity, nil
	}
	key := s.Settings.Secret("pilots.play_integrity_json")
	if key == "" {
		return nil, integrity.ErrNotSetUp
	}
	return integrity.NewGoogle([]byte(key))
}

// errAppCheck is the answer when an Android app fails the check in required mode.
var errAppCheck = httpx.Forbidden("Please install HyperLocall from Google Play and try again.")

// appChecked decides whether a code request comes from a checked Android app. It returns
// verified=false for requests that may still get a code from the unverified budget, and an error
// when the request must be refused (required mode only). Google being unreachable never blocks a
// sign-in: the request then counts as unverified.
func (s *Service) appChecked(ctx context.Context, req otpRequest) (verified bool, err error) {
	mode := s.Settings.Text("login.integrity_check")
	if mode == "off" {
		return true, nil
	}
	if req.Platform != "android" {
		return false, nil // iPhones and web browsers cannot prove it yet
	}
	refuse := func(why string) (bool, error) {
		slog.WarnContext(ctx, "login code app check failed", "app", req.App, "why", why)
		if mode == "required" {
			return false, errAppCheck
		}
		return false, nil
	}
	if req.Nonce == "" || req.IntegrityToken == "" {
		return refuse("no statement from the app")
	}
	// The one-time number must have been issued by us and not used before.
	if _, getErr := s.Cache.Get(ctx, otpNonceKey(req.Nonce)); getErr != nil {
		return refuse("unknown or used one-time number")
	}
	_ = s.Cache.Delete(ctx, otpNonceKey(req.Nonce))
	pkg := s.androidPackage(req.App)
	ver, err := s.verifier()
	if errors.Is(err, integrity.ErrNotSetUp) {
		return false, nil // the owner has not added the key: never the person's fault
	}
	if err != nil {
		return false, err
	}
	v, err := ver.Verify(ctx, pkg, req.IntegrityToken, req.Nonce)
	if err != nil {
		slog.WarnContext(ctx, "play integrity could not be reached for a login code", "err", err)
		return false, nil
	}
	if !v.Basic {
		return refuse(v.Detail)
	}
	return true, nil
}

// WhatsAppOTP sends login codes with an approved WhatsApp Authentication template (Meta Cloud API).
// Only the phone number and the code are sent: WhatsApp needs both.
type WhatsAppOTP struct {
	// Settings holds whatsapp.provider, the phone number id, the access token and the template.
	Settings *settings.Store
	// Fake receives codes when whatsapp.provider is "fake" (tests and staging).
	Fake *FakeSMS
	// Client is the HTTP client (a 10-second timeout when nil).
	Client *http.Client
	// BaseURL replaces Meta's address in tests ("" = graph.facebook.com).
	BaseURL string
}

// Ready reports whether WhatsApp is set up to send login codes.
func (w WhatsAppOTP) Ready() bool {
	switch w.Settings.Text("whatsapp.provider") {
	case "meta":
		return w.Settings.Text("whatsapp.phone_number_id") != "" && w.Settings.Secret("whatsapp.access_token") != ""
	case "fake":
		return w.Fake != nil && !w.Settings.IsProduction()
	}
	return false
}

// SendOTP implements SMSSender over WhatsApp.
func (w WhatsAppOTP) SendOTP(ctx context.Context, phone, code string) error {
	switch w.Settings.Text("whatsapp.provider") {
	case "fake":
		if w.Fake == nil || w.Settings.IsProduction() {
			return errors.New("fake WhatsApp is not allowed here")
		}
		w.Fake.record(phone, code, "whatsapp")
		return nil
	case "meta":
	default:
		return errors.New("whatsapp is off")
	}
	// Authentication templates take the code twice: in the body and in the copy-code button.
	param := []map[string]string{{"type": "text", "text": code}}
	body, _ := json.Marshal(map[string]any{"messaging_product": "whatsapp", "to": strings.TrimPrefix(phone, "+"), "type": "template",
		"template": map[string]any{
			"name":     w.Settings.Text("whatsapp.otp_template_name"),
			"language": map[string]string{"code": w.Settings.Text("whatsapp.template_language")},
			"components": []map[string]any{
				{"type": "body", "parameters": param},
				{"type": "button", "sub_type": "url", "index": "0", "parameters": param},
			}}})
	base := w.BaseURL
	if base == "" {
		base = "https://graph.facebook.com"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v21.0/"+w.Settings.Text("whatsapp.phone_number_id")+"/messages", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+w.Settings.Secret("whatsapp.access_token"))
	req.Header.Set("Content-Type", "application/json")
	client := w.Client
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("whatsapp request failed: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode >= 300 {
		return fmt.Errorf("whatsapp returned status %d", resp.StatusCode)
	}
	return nil
}
