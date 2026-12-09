package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"log/slog"
	"math/big"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/settings"
)

// init registers the sign-in settings (MASTER_PROMPT Appendix B, "Login").
func init() {
	settings.Register(
		settings.Def{Key: "login.otp_length", Group: "Login and security", Kind: settings.KindNumber, Default: "6", Min: 4, Max: 8,
			Label: "Digits in a login code", Help: "6 is the usual choice. Longer codes are harder to guess."},
		settings.Def{Key: "login.otp_valid_minutes", Group: "Login and security", Kind: settings.KindNumber, Unit: "minutes", Default: "5", Min: 2, Max: 15,
			Label: "A login code works for", Help: ""},
		settings.Def{Key: "login.otp_max_attempts", Group: "Login and security", Kind: settings.KindNumber, Default: "5", Min: 3, Max: 10,
			Label: "Wrong tries allowed per code", Help: "After this the code stops working and a new one must be asked for."},
		settings.Def{Key: "login.otp_per_phone_10min", Group: "Login and security", Kind: settings.KindNumber, Default: "3", Min: 1, Max: 10,
			Label: "Codes per phone in 10 minutes", Help: "Stops SMS-bombing a number (and our SMS bill)."},
		settings.Def{Key: "login.otp_per_phone_day", Group: "Login and security", Kind: settings.KindNumber, Default: "10", Min: 2, Max: 50,
			Label: "Codes per phone per day", Help: ""},
		settings.Def{Key: "login.otp_per_ip_10min", Group: "Login and security", Kind: settings.KindNumber, Default: "15", Min: 3, Max: 500,
			Label: "Codes per network address in 10 minutes", Help: "Raise this if many customers share one mobile network address."},
		settings.Def{Key: "login.otp_per_day_total", Group: "Login and security", Kind: settings.KindNumber, Default: "5000", Min: 100, Max: 1_000_000,
			Label: "Login codes per day, whole platform", Help: "A ceiling on the SMS bill if someone attacks the login page from many networks."},
		settings.Def{Key: "login.access_token_minutes", Group: "Login and security", Kind: settings.KindNumber, Unit: "minutes", Default: "15", Min: 5, Max: 60,
			Label: "Sign-in check interval", Help: "How long an access token lasts before the app quietly renews it."},
		settings.Def{Key: "login.refresh_token_days", Group: "Login and security", Kind: settings.KindNumber, Unit: "days", Default: "60", Min: 1, Max: 180,
			Label: "Stay signed in for", Help: "Days without opening the app before the person must sign in again. Each use starts the count again."},
		settings.Def{Key: "login.admin_max_failures", Group: "Login and security", Kind: settings.KindNumber, Default: "5", Min: 3, Max: 20,
			Label: "Wrong admin passwords before a lock", Help: "Counted per account and network address."},
		settings.Def{Key: "login.admin_lockout_minutes", Group: "Login and security", Kind: settings.KindNumber, Unit: "minutes", Default: "15", Min: 5, Max: 1440,
			Label: "Admin lock lasts", Help: ""},
		settings.Def{Key: "sms.driver", Group: "SMS", Kind: settings.KindChoice, Default: "console", Options: []string{"console", "fake", "msg91"},
			NotInProduction: []string{"console", "fake"},
			Label:           "SMS company", Help: "msg91 sends real SMS with a DLT-approved template. console prints codes in the server log and fake keeps them in memory: both are for testing only."},
		settings.Def{Key: "sms.msg91_auth_key", Group: "SMS", Kind: settings.KindSecret,
			Label: "MSG91 auth key", Help: "MSG91 → API → Auth key."},
		settings.Def{Key: "sms.msg91_template_id", Group: "SMS", Kind: settings.KindText, Default: "", Pattern: `^[A-Za-z0-9]{0,40}$`, PatternHelp: "the MSG91 flow template id",
			Label: "MSG91 OTP template id", Help: "The DLT-approved flow template with the ##otp## variable."},
	)
	settings.RegisterCheck(func(get settings.Getter, _ bool) []string {
		if get("sms.driver") == "msg91" && (get("sms.msg91_auth_key") == "" || get("sms.msg91_template_id") == "") {
			return []string{"MSG91 needs its auth key and OTP template id"}
		}
		return nil
	})
}

// Fixed windows for the OTP rate limits.
const (
	otpPerPhoneWindow = 10 * time.Minute
	otpPerIPWindow    = 10 * time.Minute
)

// indianMobile matches a 10-digit Indian mobile number (starts with 6–9).
var indianMobile = regexp.MustCompile(`^[6-9][0-9]{9}$`)

// NormalizePhone turns input like "98765 43210" or "+91-9876543210" into "+919876543210".
// Only Indian mobile numbers are accepted.
func NormalizePhone(input string) (string, bool) {
	if len(input) > 30 {
		return "", false
	}
	var digits strings.Builder
	for _, r := range input {
		if r >= '0' && r <= '9' {
			digits.WriteRune(r)
		}
	}
	d := digits.String()
	switch {
	case len(d) == 12 && strings.HasPrefix(d, "91"):
		d = d[2:]
	case len(d) == 11 && strings.HasPrefix(d, "0"):
		d = d[1:]
	}
	if !indianMobile.MatchString(d) {
		return "", false
	}
	return "+91" + d, true
}

// MaskPhone shows only the last 4 digits: +91******3210 (for screens and audit records).
func MaskPhone(p string) string {
	if len(p) < 4 {
		return ""
	}
	return "+91******" + p[len(p)-4:]
}

// OTPService sends and checks one-time login codes.
type OTPService struct {
	// pool is the database holding otp_codes.
	pool *pgxpool.Pool
	// secret keys the stored code hashes (OTP_SECRET).
	secret []byte
	// sms delivers the codes by SMS.
	sms SMSSender
	// WhatsApp delivers the codes by WhatsApp first when it is set up (nil = SMS only).
	WhatsApp *WhatsAppOTP
	// limiter applies the per-phone, per-day and per-address limits.
	limiter *httpx.Limiter
	// settings gives the live limits.
	settings *settings.Store
}

// NewOTPService creates the OTP service.
func NewOTPService(pool *pgxpool.Pool, secret []byte, sms SMSSender, limiter *httpx.Limiter, s *settings.Store) *OTPService {
	return &OTPService{pool: pool, secret: secret, sms: sms, limiter: limiter, settings: s}
}

// codeHash returns a keyed hash of a code, bound to the phone and purpose, so a stored hash
// cannot be reused for another number or another kind of sign-in.
func (s *OTPService) codeHash(phone, purpose, code string) []byte {
	mac := hmac.New(sha256.New, s.secret)
	mac.Write([]byte(phone + "|" + purpose + "|" + code))
	return mac.Sum(nil)
}

// randomCode returns a uniformly random code of n digits from a secure random source.
func randomCode(n int) (string, error) {
	max := big.NewInt(1)
	for i := 0; i < n; i++ {
		max.Mul(max, big.NewInt(10))
	}
	v, err := rand.Int(rand.Reader, max)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%0*d", n, v.Int64()), nil
}

// ValidFor returns how long a new code works.
func (s *OTPService) ValidFor() time.Duration {
	return time.Duration(s.settings.Int("login.otp_valid_minutes")) * time.Minute
}

// SendOptions are the extra facts about one code request.
type SendOptions struct {
	// Verified is true when the request came from an app that passed the Play Integrity check;
	// other requests also count against the platform-wide unverified budget.
	Verified bool
	// Channel is what the person asked for: "sms", or "" for the usual (WhatsApp first).
	Channel string
}

// Send sends a code to someone already signed in (confirming a change, admin sign-in steps): the
// request comes from a known account, so it does not use the unverified budget.
func (s *OTPService) Send(ctx context.Context, phone, purpose, ip string) error {
	_, err := s.SendWith(ctx, phone, purpose, ip, SendOptions{Verified: true})
	return err
}

// SendWith creates and sends a new code after checking every rate limit, and returns how it went
// ("whatsapp" or "sms"). Older unused codes for the same phone and purpose stop working.
func (s *OTPService) SendWith(ctx context.Context, phone, purpose, ip string, opt SendOptions) (string, error) {
	if !s.limiter.Allow(ctx, "otp-ip:"+ip, int(s.settings.Int("login.otp_per_ip_10min")), otpPerIPWindow) {
		return "", httpx.TooMany("Too many code requests from your network. Please try again later.")
	}
	if !s.limiter.Allow(ctx, "otp-phone:"+phone, int(s.settings.Int("login.otp_per_phone_10min")), otpPerPhoneWindow) ||
		!s.limiter.Allow(ctx, "otp-phone-day:"+phone, int(s.settings.Int("login.otp_per_phone_day")), 24*time.Hour) {
		return "", httpx.TooMany("Too many codes sent to this number. Please wait a few minutes.")
	}
	if !opt.Verified && !s.limiter.Allow(ctx, "otp-unverified-day", int(s.settings.Int("login.otp_unverified_per_day_total")), 24*time.Hour) {
		slog.ErrorContext(ctx, "the daily budget of login codes without an app check was reached")
		return "", &httpx.Error{Status: 503, Code: "sms_unavailable", Message: "We cannot send codes right now. Please try again later."}
	}
	if !s.limiter.Allow(ctx, "otp-total-day", int(s.settings.Int("login.otp_per_day_total")), 24*time.Hour) {
		slog.ErrorContext(ctx, "the platform-wide daily login-code ceiling was reached")
		return "", &httpx.Error{Status: 503, Code: "sms_unavailable", Message: "We cannot send codes right now. Please try again later."}
	}
	code, err := randomCode(int(s.settings.Int("login.otp_length")))
	if err != nil {
		return "", err
	}
	err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE otp_codes SET consumed_at = now()
			WHERE phone = $1 AND purpose = $2 AND consumed_at IS NULL`, phone, purpose); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO otp_codes (phone, purpose, code_hash, expires_at) VALUES ($1, $2, $3, $4)`,
			phone, purpose, s.codeHash(phone, purpose, code), time.Now().Add(s.ValidFor()))
		return err
	})
	if err != nil {
		return "", err
	}
	// WhatsApp first (cheaper), unless the person asked for SMS or WhatsApp is not set up.
	if opt.Channel != "sms" && s.settings.Text("login.otp_channel") == "whatsapp_first" && s.WhatsApp != nil && s.WhatsApp.Ready() {
		err := s.WhatsApp.SendOTP(ctx, phone, code)
		if err == nil {
			return "whatsapp", nil
		}
		// The phone number is never logged; SMS takes over.
		slog.WarnContext(ctx, "sending a login code by WhatsApp failed; trying SMS", "purpose", purpose, "err", err)
	}
	if err := s.sms.SendOTP(ctx, phone, code); err != nil {
		// The error may carry provider details; the phone number is never logged.
		slog.ErrorContext(ctx, "sending a login code failed", "purpose", purpose, "err", err)
		return "", &httpx.Error{Status: 503, Code: "sms_unavailable", Message: "We could not send the code right now. Please try again."}
	}
	return "sms", nil
}

// errBadCode is the single message for every wrong, used or expired code.
var errBadCode = httpx.Unauthorized("That code is incorrect or has expired.")

// Verify checks a code. A code works once and stops after too many wrong tries. The code row is
// locked, so two requests with the same code cannot both succeed, and wrong tries are always saved.
func (s *OTPService) Verify(ctx context.Context, phone, purpose, code string) error {
	code = strings.TrimSpace(code)
	if len(code) < 4 || len(code) > 8 {
		return errBadCode
	}
	var ok bool
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		var id int64
		var hash []byte
		var attempts int
		err := tx.QueryRow(ctx, `SELECT id, code_hash, attempts FROM otp_codes
			WHERE phone = $1 AND purpose = $2 AND consumed_at IS NULL AND expires_at > now()
			ORDER BY created_at DESC LIMIT 1 FOR UPDATE`, phone, purpose).Scan(&id, &hash, &attempts)
		if db.IsNoRows(err) {
			return nil // ok stays false
		}
		if err != nil {
			return err
		}
		if attempts >= int(s.settings.Int("login.otp_max_attempts")) {
			return nil
		}
		if !hmac.Equal(hash, s.codeHash(phone, purpose, code)) {
			// Count the wrong try; the transaction still commits so the count is saved.
			_, err = tx.Exec(ctx, `UPDATE otp_codes SET attempts = attempts + 1 WHERE id = $1`, id)
			return err
		}
		ok = true
		_, err = tx.Exec(ctx, `UPDATE otp_codes SET consumed_at = now() WHERE id = $1`, id)
		return err
	})
	if err != nil {
		return err
	}
	if !ok {
		return errBadCode
	}
	return nil
}
