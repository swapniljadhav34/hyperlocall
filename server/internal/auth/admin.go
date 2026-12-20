package auth

// Admin sign-in, in plain words:
//
//   - Every admin must use two-step login. The first time an admin signs in with their password
//     they get a short "set-up pass" that can only connect an authenticator app. Once that is done
//     they receive 10 one-time recovery codes, and only then a real session.
//   - The second step can be: the 6-digit code from the authenticator app, one of the recovery
//     codes, or a code texted to the admin's phone.
//   - Wrong passwords lock the account only from that network address, so someone guessing from
//     elsewhere can never lock the owner out of their own office or phone.
//   - A forgotten password is reset with a code texted to the admin's phone AND the authenticator
//     code (or a recovery code), so a stolen SIM alone is not enough. The owner can also reset
//     another admin, and someone with server access can use cmd/admintool.
//   - Authenticator secrets are sealed with the settings key before they are stored.

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
)

// Admin sign-in rules that are not settings.
const (
	recoveryCodeCount  = 10
	recoveryCodeLength = 10            // letters and digits, shown as XXXXX-XXXXX (50 random bits)
	purposeAdminLogin  = "admin_login" // texted second step at sign-in
	purposeAdminReset  = "admin_reset" // texted code for a forgotten password
	purposeAdminPhone  = "admin_phone" // proves a new phone number belongs to the admin
)

// errAdminLogin is the single message for every failed admin sign-in (no hints for attackers).
var errAdminLogin = httpx.Unauthorized("Email, password or two-step code is incorrect.")

// adminAccount is what sign-in needs to know about an admin.
type adminAccount struct {
	id, email, hash, role, totpSealed, phone string
	totpEnabled, active, mustChange          bool
}

// loadAdmin finds an admin by email (nil when there is none).
func (s *Service) loadAdmin(ctx context.Context, q db.Querier, email string) (*adminAccount, error) {
	var a adminAccount
	err := q.QueryRow(ctx, `SELECT id, email, password_hash, role, totp_sealed, totp_enabled, is_active, phone, must_change_password
		FROM admin_users WHERE email = $1`, email).Scan(&a.id, &a.email, &a.hash, &a.role, &a.totpSealed, &a.totpEnabled, &a.active, &a.phone, &a.mustChange)
	if db.IsNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

// cleanEmail normalises an email for lookups.
func cleanEmail(e string) string { return strings.ToLower(strings.TrimSpace(e)) }

// lockKey is the cache key for "this account is locked from this network".
func lockKey(adminID, ip string) string { return "admin-lock:" + adminID + ":" + ip }

// adminLocked reports whether the account is locked for this network address.
func (s *Service) adminLocked(ctx context.Context, adminID, ip string) bool {
	_, err := s.Cache.Get(ctx, lockKey(adminID, ip))
	return err == nil
}

// adminFailed counts a wrong password or code for this account and network, and locks that
// network for a while after too many.
func (s *Service) adminFailed(ctx context.Context, a *adminAccount, ip string) {
	maxFails := s.Settings.Int("login.admin_max_failures")
	lockFor := time.Duration(s.Settings.Int("login.admin_lockout_minutes")) * time.Minute
	n, err := s.Cache.Incr(ctx, "admin-fail:"+a.id+":"+ip, lockFor)
	if err == nil && n >= maxFails {
		_ = s.Cache.Set(ctx, lockKey(a.id, ip), []byte("1"), lockFor)
		slog.Warn("admin sign-in locked for one network after wrong tries", "admin_id", a.id)
	}
	// The total is kept on the account so the owner can see attacks in the admin list.
	_, _ = s.Pool.Exec(ctx, `UPDATE admin_users SET failed_logins = failed_logins + 1 WHERE id = $1`, a.id)
}

// totpSecret opens an admin's sealed authenticator secret ("" when none or unreadable).
func (s *Service) totpSecret(sealed string) string {
	if sealed == "" || s.Box == nil {
		return ""
	}
	plain, err := s.Box.Open(sealed)
	if err != nil {
		slog.Error("an admin authenticator secret cannot be opened (was SETTINGS_ENCRYPTION_KEY changed?)")
		return ""
	}
	return plain
}

// recoveryHash is a keyed hash of a recovery code.
func (s *Service) recoveryHash(adminID, code string) []byte {
	return s.OTP.codeHash("recovery", adminID, normalizeRecovery(code))
}

// normalizeRecovery removes spaces and dashes and makes letters capital.
func normalizeRecovery(code string) string {
	return strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(code))
}

// newRecoveryCodes replaces an admin's recovery codes with 10 new ones and returns them (shown once).
func (s *Service) newRecoveryCodes(ctx context.Context, q db.Querier, adminID string) ([]string, error) {
	if _, err := q.Exec(ctx, `UPDATE admin_recovery_codes SET used_at = now() WHERE admin_id = $1 AND used_at IS NULL`, adminID); err != nil {
		return nil, err
	}
	enc := base32.StdEncoding.WithPadding(base32.NoPadding)
	codes := make([]string, 0, recoveryCodeCount)
	for len(codes) < recoveryCodeCount {
		b := make([]byte, 8)
		if _, err := rand.Read(b); err != nil {
			return nil, err
		}
		raw := enc.EncodeToString(b)[:recoveryCodeLength]
		code := raw[:5] + "-" + raw[5:]
		if _, err := q.Exec(ctx, `INSERT INTO admin_recovery_codes (admin_id, code_hash) VALUES ($1, $2)`, adminID, s.recoveryHash(adminID, code)); err != nil {
			return nil, err
		}
		codes = append(codes, code)
	}
	return codes, nil
}

// useRecoveryCode uses up one recovery code if it is valid.
func (s *Service) useRecoveryCode(ctx context.Context, adminID, code string) bool {
	if len(normalizeRecovery(code)) != recoveryCodeLength {
		return false
	}
	tag, err := s.Pool.Exec(ctx, `UPDATE admin_recovery_codes SET used_at = now()
		WHERE id = (SELECT id FROM admin_recovery_codes WHERE admin_id = $1 AND code_hash = $2 AND used_at IS NULL LIMIT 1)`,
		adminID, s.recoveryHash(adminID, code))
	return err == nil && tag.RowsAffected() == 1
}

// recoveryCodesLeft counts unused recovery codes.
func (s *Service) recoveryCodesLeft(ctx context.Context, adminID string) int {
	var n int
	_ = s.Pool.QueryRow(ctx, `SELECT count(*) FROM admin_recovery_codes WHERE admin_id = $1 AND used_at IS NULL`, adminID).Scan(&n)
	return n
}

// checkTOTPOnce checks an authenticator code and refuses the same code twice.
func (s *Service) checkTOTPOnce(ctx context.Context, a *adminAccount, code string) bool {
	secret := s.totpSecret(a.totpSealed)
	if secret == "" {
		return false
	}
	step, ok := CheckTOTP(secret, strings.TrimSpace(code), time.Now())
	if !ok {
		return false
	}
	n, err := s.Cache.Incr(ctx, "totp-used:"+a.id+":"+strconv.FormatInt(step, 10), 2*time.Minute)
	return err == nil && n == 1
}

// secondStep is the second sign-in step, any one of: authenticator code, recovery code, texted code.
type secondStep struct {
	TOTP         string `json:"totp,omitempty"`
	RecoveryCode string `json:"recovery_code,omitempty"`
	SMSCode      string `json:"sms_code,omitempty"`
}

// checkSecondStep verifies whichever second step was given and returns its name ("" when none passed).
func (s *Service) checkSecondStep(ctx context.Context, a *adminAccount, st secondStep, smsPurpose string) string {
	switch {
	case st.TOTP != "" && a.totpEnabled:
		if s.checkTOTPOnce(ctx, a, st.TOTP) {
			return "totp"
		}
	case st.RecoveryCode != "":
		if s.useRecoveryCode(ctx, a.id, st.RecoveryCode) {
			return "recovery_code"
		}
	case st.SMSCode != "" && a.phone != "" && smsPurpose != "":
		if s.OTP.Verify(ctx, a.phone, smsPurpose, st.SMSCode) == nil {
			return "sms"
		}
	}
	return ""
}

// logAdmin writes a security event about an admin account.
func (s *Service) logAdmin(ctx context.Context, q db.Querier, actor audit.Actor, ip, action, targetID string, details any) error {
	return audit.Log(ctx, q, audit.Entry{Actor: actor, IP: ip, Action: action, Entity: "admin_user", EntityID: targetID, Details: details})
}

// dummyHash is a real Argon2id hash of a random value, used to make sign-in timing the same
// whether or not the email exists.
var dummyHash = func() string {
	h, _ := HashPassword("timing-equaliser-not-a-real-password")
	return h
}()

// adminRoutes registers the admin sign-in and admin-management endpoints.
func (s *Service) adminRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/admin/auth/login", s.handleAdminLogin)
	mux.HandleFunc("POST /v1/admin/auth/login/sms", s.handleAdminLoginSMS)
	mux.HandleFunc("POST /v1/admin/auth/forgot", s.handleForgot)
	mux.HandleFunc("POST /v1/admin/auth/reset", s.handleReset)

	admin := s.Tokens.Require([]string{KindAdmin})
	adminOrSetup := s.Tokens.Require([]string{KindAdmin, KindAdminSetup})
	mux.Handle("POST /v1/admin/auth/totp/setup", adminOrSetup(http.HandlerFunc(s.handleTOTPSetup)))
	mux.Handle("POST /v1/admin/auth/totp/enable", adminOrSetup(http.HandlerFunc(s.handleTOTPEnable)))
	mux.Handle("POST /v1/admin/auth/recovery-codes", admin(http.HandlerFunc(s.handleNewRecoveryCodes)))
	mux.Handle("POST /v1/admin/auth/password", adminOrSetup(http.HandlerFunc(s.handleChangePassword)))
	mux.Handle("POST /v1/admin/me/phone", admin(http.HandlerFunc(s.handleAdminPhone)))
	mux.Handle("GET /v1/admin/me", admin(http.HandlerFunc(s.handleAdminMe)))

	owner := s.Tokens.Require([]string{KindAdmin}, RoleOwner)
	mux.Handle("GET /v1/admin/admins", owner(http.HandlerFunc(s.handleListAdmins)))
	mux.Handle("POST /v1/admin/admins", owner(http.HandlerFunc(s.handleCreateAdmin)))
	mux.Handle("PATCH /v1/admin/admins/{id}", owner(http.HandlerFunc(s.handleUpdateAdmin)))
}

// adminLoginRequest is the admin sign-in form.
type adminLoginRequest struct {
	Email      string `json:"email"`
	Password   string `json:"password"`
	DeviceName string `json:"device_name,omitempty"`
	secondStep
}

// handleAdminLogin signs an admin in with email, password and a second step.
func (s *Service) handleAdminLogin(w http.ResponseWriter, r *http.Request) {
	var req adminLoginRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if _, ok := s.webApp(r); !ok {
		httpx.WriteError(w, r, errWebOrigin)
		return
	}
	ip := httpx.ClientIP(r, s.TrustProxy)
	if !s.Limiter.Allow(r.Context(), "admin-login-ip:"+ip, 20, 15*time.Minute) {
		httpx.WriteError(w, r, httpx.TooMany("Too many sign-in attempts. Please wait 15 minutes."))
		return
	}
	email := cleanEmail(req.Email)
	if len(req.Password) > 128 || len(email) > 254 {
		httpx.WriteError(w, r, errAdminLogin)
		return
	}
	a, err := s.loadAdmin(r.Context(), s.Pool, email)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if a == nil {
		CheckPassword(req.Password, dummyHash) // same time as a real check: emails cannot be discovered
		httpx.WriteError(w, r, errAdminLogin)
		return
	}
	if s.adminLocked(r.Context(), a.id, ip) {
		httpx.WriteError(w, r, httpx.TooMany("Too many wrong tries from this network. Wait a while, or use \"Forgot password\"."))
		return
	}
	if !CheckPassword(req.Password, a.hash) || !a.active {
		s.adminFailed(r.Context(), a, ip)
		httpx.WriteError(w, r, errAdminLogin)
		return
	}
	// Without an authenticator yet, the password only unlocks a short pass to set one up.
	if !a.totpEnabled {
		pass, err := s.Tokens.SetupToken(a.id)
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"setup_required": true, "setup_token": pass,
			"expires_in": int(setupPassTTL.Seconds())})
		return
	}
	method := s.checkSecondStep(r.Context(), a, req.secondStep, purposeAdminLogin)
	if method == "" {
		s.adminFailed(r.Context(), a, ip)
		httpx.WriteError(w, r, errAdminLogin)
		return
	}
	// A temporary password (set by the owner) must be replaced before a real session starts.
	if a.mustChange {
		s.writePasswordChangePass(w, r, a.id)
		return
	}
	var pair *TokenPair
	err = db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `UPDATE admin_users SET failed_logins = 0, last_login_at = now() WHERE id = $1`, a.id); err != nil {
			return err
		}
		var err error
		pair, err = s.Tokens.Issue(r.Context(), tx, Principal{Kind: KindAdmin, ID: a.id, Role: a.role}, s.device(r, "admin", req.DeviceName, "web"))
		if err != nil {
			return err
		}
		return s.logAdmin(r.Context(), tx, audit.Actor{Kind: audit.ActorAdmin, ID: a.id}, ip, "sign_in", a.id, map[string]string{"second_step": method})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	_ = s.Cache.Delete(r.Context(), "admin-fail:"+a.id+":"+ip)
	tokens, err := s.webPair(w, r, pair)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out := map[string]any{"tokens": tokens, "second_step": method}
	if method == "recovery_code" {
		out["recovery_codes_left"] = s.recoveryCodesLeft(r.Context(), a.id)
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// handleAdminLoginSMS texts a sign-in code to the admin's phone as the second step. It answers the
// same way whether or not the password was right, so it reveals nothing.
func (s *Service) handleAdminLoginSMS(w http.ResponseWriter, r *http.Request) {
	var req adminLoginRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	ip := httpx.ClientIP(r, s.TrustProxy)
	if !s.Limiter.Allow(r.Context(), "admin-login-ip:"+ip, 20, 15*time.Minute) {
		httpx.WriteError(w, r, httpx.TooMany("Too many sign-in attempts. Please wait 15 minutes."))
		return
	}
	if len(req.Password) > 128 {
		httpx.WriteError(w, r, errAdminLogin)
		return
	}
	a, err := s.loadAdmin(r.Context(), s.Pool, cleanEmail(req.Email))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	hash := dummyHash
	if a != nil {
		hash = a.hash
	}
	good := CheckPassword(req.Password, hash) && a != nil && a.active && !s.adminLocked(r.Context(), a.id, ip)
	if a != nil && !good && a.active {
		s.adminFailed(r.Context(), a, ip)
	}
	if good && a.phone != "" && a.totpEnabled {
		// The answer is the same whether or not the phone is linked to Telegram: a "link Telegram"
		// answer here would tell a guesser the password was right. The phone was linked when it was
		// added to the account (its code came by Telegram), so a linked phone is the normal case.
		sent, err := s.OTP.SendWith(r.Context(), a.phone, purposeAdminLogin, ip, SendOptions{Verified: true})
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		if !sent.Delivered {
			slog.Warn("admin login code not delivered: phone not linked to Telegram", "admin", a.id)
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"sent": true,
		"message": "If the password is right and the account's phone is connected to the HyperLocall Telegram bot, a code was sent there."})
}

// handleTOTPSetup creates a new authenticator secret (not active until confirmed). With a set-up
// pass it starts first-time set-up; with a normal session it replaces a lost authenticator.
func (s *Service) handleTOTPSetup(w http.ResponseWriter, r *http.Request) {
	p := MustPrincipal(r)
	var email string
	var enabled bool
	if err := s.Pool.QueryRow(r.Context(), `SELECT email, totp_enabled FROM admin_users WHERE id = $1 AND is_active`, p.ID).Scan(&email, &enabled); err != nil {
		httpx.WriteError(w, r, httpx.Unauthorized("Please sign in again."))
		return
	}
	if enabled && p.Kind == KindAdminSetup {
		httpx.WriteError(w, r, httpx.Conflict("totp_already_enabled", "Two-step login is already on. Sign in normally."))
		return
	}
	if s.Box == nil {
		httpx.WriteError(w, r, httpx.Unprocessable("encryption_not_ready", "Set SETTINGS_ENCRYPTION_KEY on the server first."))
		return
	}
	secret, err := NewTOTPSecret()
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	sealed, err := s.Box.Seal(secret)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if _, err := s.Pool.Exec(r.Context(), `UPDATE admin_users SET totp_pending_sealed = $2 WHERE id = $1`, p.ID, sealed); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	// The secret is shown once, for the QR code; it is never readable from the server again.
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"secret": secret, "otpauth_url": TOTPURL(secret, email)})
}

// handleTOTPEnable switches on the new authenticator after the admin types a code from it and hands
// out fresh recovery codes. After first-time set-up it also starts the real session.
func (s *Service) handleTOTPEnable(w http.ResponseWriter, r *http.Request) {
	p := MustPrincipal(r)
	var req struct {
		Code string `json:"code"` // from the NEW authenticator
		// Replacing an authenticator that is already on also needs the current one (or a recovery
		// code), so a stolen session cannot quietly swap in the thief's phone.
		CurrentTOTP         string `json:"current_totp"`
		CurrentRecoveryCode string `json:"current_recovery_code"`
		DeviceName          string `json:"device_name"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var pendingSealed, role, currentSealed string
	var enabled bool
	if err := s.Pool.QueryRow(r.Context(), `SELECT totp_pending_sealed, role, totp_sealed, totp_enabled FROM admin_users WHERE id = $1 AND is_active`, p.ID).
		Scan(&pendingSealed, &role, &currentSealed, &enabled); err != nil {
		httpx.WriteError(w, r, httpx.Unauthorized("Please sign in again."))
		return
	}
	if enabled {
		a := &adminAccount{id: p.ID, totpSealed: currentSealed, totpEnabled: true}
		if s.checkSecondStep(r.Context(), a, secondStep{TOTP: req.CurrentTOTP, RecoveryCode: req.CurrentRecoveryCode}, "") == "" {
			httpx.WriteError(w, r, httpx.Unauthorized("To replace your authenticator, also enter a code from the current one or a recovery code."))
			return
		}
	}
	pending := s.totpSecret(pendingSealed)
	if _, ok := CheckTOTP(pending, strings.TrimSpace(req.Code), time.Now()); pending == "" || !ok {
		httpx.WriteError(w, r, httpx.BadRequest("invalid_code", "That code is not correct. Check your phone's clock and try again."))
		return
	}
	out := map[string]any{"totp_enabled": true}
	ip := httpx.ClientIP(r, s.TrustProxy)
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `UPDATE admin_users SET totp_sealed = totp_pending_sealed, totp_pending_sealed = '', totp_enabled = TRUE
			WHERE id = $1`, p.ID); err != nil {
			return err
		}
		codes, err := s.newRecoveryCodes(r.Context(), tx, p.ID)
		if err != nil {
			return err
		}
		out["recovery_codes"] = codes
		var mustChange bool
		if err := tx.QueryRow(r.Context(), `SELECT must_change_password FROM admin_users WHERE id = $1`, p.ID).Scan(&mustChange); err != nil {
			return err
		}
		if p.Kind == KindAdminSetup && mustChange {
			pass, err := s.Tokens.SetupToken(p.ID)
			if err != nil {
				return err
			}
			out["password_change_required"], out["setup_token"] = true, pass
		} else if p.Kind == KindAdminSetup {
			pair, err := s.Tokens.Issue(r.Context(), tx, Principal{Kind: KindAdmin, ID: p.ID, Role: role}, s.device(r, "admin", req.DeviceName, "web"))
			if err != nil {
				return err
			}
			tokens, err := s.webPair(w, r, pair)
			if err != nil {
				return err
			}
			out["tokens"] = tokens
			if _, err := tx.Exec(r.Context(), `UPDATE admin_users SET last_login_at = now(), failed_logins = 0 WHERE id = $1`, p.ID); err != nil {
				return err
			}
		}
		return s.logAdmin(r.Context(), tx, audit.Actor{Kind: audit.ActorAdmin, ID: p.ID}, ip, "two_step_login_set_up", p.ID, nil)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// handleNewRecoveryCodes replaces the recovery codes (the old ones stop working). The current
// authenticator code is required, so a session left open on a shared computer is not enough.
func (s *Service) handleNewRecoveryCodes(w http.ResponseWriter, r *http.Request) {
	p := MustPrincipal(r)
	var req struct {
		TOTP string `json:"totp"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	a := adminAccount{id: p.ID}
	if err := s.Pool.QueryRow(r.Context(), `SELECT totp_sealed, totp_enabled FROM admin_users WHERE id = $1`, p.ID).Scan(&a.totpSealed, &a.totpEnabled); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if !a.totpEnabled || !s.checkTOTPOnce(r.Context(), &a, req.TOTP) {
		httpx.WriteError(w, r, httpx.BadRequest("invalid_code", "Enter the current code from your authenticator app."))
		return
	}
	var codes []string
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		var err error
		if codes, err = s.newRecoveryCodes(r.Context(), tx, p.ID); err != nil {
			return err
		}
		return s.logAdmin(r.Context(), tx, p.Actor(), httpx.ClientIP(r, s.TrustProxy), "recovery_codes_replaced", p.ID, nil)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"recovery_codes": codes})
}

// handleChangePassword changes the signed-in admin's password. It needs the current password and
// an authenticator code, and signs out every other device.
func (s *Service) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	p := MustPrincipal(r)
	var req struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
		TOTP            string `json:"totp"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := ValidatePassword(req.NewPassword); err != nil {
		httpx.WriteError(w, r, httpx.Unprocessable("weak_password", err.Error()))
		return
	}
	a := adminAccount{id: p.ID}
	if err := s.Pool.QueryRow(r.Context(), `SELECT password_hash, totp_sealed, totp_enabled FROM admin_users WHERE id = $1 AND is_active`, p.ID).
		Scan(&a.hash, &a.totpSealed, &a.totpEnabled); err != nil {
		httpx.WriteError(w, r, httpx.Unauthorized("Please sign in again."))
		return
	}
	ip := httpx.ClientIP(r, s.TrustProxy)
	if !CheckPassword(req.CurrentPassword, a.hash) || !s.checkTOTPOnce(r.Context(), &a, req.TOTP) {
		s.adminFailed(r.Context(), &a, ip)
		httpx.WriteError(w, r, httpx.Unauthorized("Current password or authenticator code is wrong."))
		return
	}
	hash, err := HashPassword(req.NewPassword)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if req.NewPassword == req.CurrentPassword {
		httpx.WriteError(w, r, httpx.Unprocessable("same_password", "Choose a password different from the current one."))
		return
	}
	var tokens *TokenPair
	err = db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `UPDATE admin_users SET password_hash = $2, must_change_password = FALSE WHERE id = $1`, p.ID, hash); err != nil {
			return err
		}
		if err := s.Tokens.RevokeAll(r.Context(), tx, KindAdmin, p.ID, ReasonPasswordReset, p.SessionID); err != nil {
			return err
		}
		if p.Kind == KindAdminSetup {
			// The first real session starts only now, after the temporary password is gone.
			var role string
			if err := tx.QueryRow(r.Context(), `SELECT role FROM admin_users WHERE id = $1 AND is_active`, p.ID).Scan(&role); err != nil {
				return err
			}
			pair, err := s.Tokens.Issue(r.Context(), tx, Principal{Kind: KindAdmin, ID: p.ID, Role: role}, s.device(r, "admin", "", "web"))
			if err != nil {
				return err
			}
			if tokens, err = s.webPair(w, r, pair); err != nil {
				return err
			}
			if _, err := tx.Exec(r.Context(), `UPDATE admin_users SET last_login_at = now(), failed_logins = 0 WHERE id = $1`, p.ID); err != nil {
				return err
			}
		}
		return s.logAdmin(r.Context(), tx, audit.Actor{Kind: audit.ActorAdmin, ID: p.ID}, ip, "password_changed", p.ID, nil)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if tokens != nil {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"tokens": tokens})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// writePasswordChangePass answers a correct sign-in whose password is temporary: the caller gets
// only a short pass that can change the password (and set up two-step login), nothing else.
func (s *Service) writePasswordChangePass(w http.ResponseWriter, r *http.Request, adminID string) {
	pass, err := s.Tokens.SetupToken(adminID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"password_change_required": true, "setup_token": pass,
		"expires_in": int(setupPassTTL.Seconds())})
}

// handleAdminPhone adds or changes the admin's phone number (for texted codes). The first call
// texts a code to the new number; the second call, with that code, saves it.
func (s *Service) handleAdminPhone(w http.ResponseWriter, r *http.Request) {
	p := MustPrincipal(r)
	var req struct {
		Phone string `json:"phone"`
		Code  string `json:"code"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	phone, ok := NormalizePhone(req.Phone)
	if !ok {
		httpx.WriteError(w, r, httpx.BadRequest("invalid_phone", "Please enter a valid 10-digit mobile number."))
		return
	}
	ip := httpx.ClientIP(r, s.TrustProxy)
	if strings.TrimSpace(req.Code) == "" {
		if err := s.OTP.Send(r.Context(), phone, purposeAdminPhone, ip); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"sent": true})
		return
	}
	if err := s.OTP.Verify(r.Context(), phone, purposeAdminPhone, req.Code); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `UPDATE admin_users SET phone = $2 WHERE id = $1`, p.ID, phone); err != nil {
			return err
		}
		return s.logAdmin(r.Context(), tx, p.Actor(), ip, "phone_changed", p.ID, map[string]string{"phone": MaskPhone(phone)})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"phone": MaskPhone(phone)})
}

// adminView is an admin account as shown in the console (never the hash or secrets).
type adminView struct {
	ID                 string     `json:"id"`
	Email              string     `json:"email"`
	Name               string     `json:"name"`
	Role               string     `json:"role"`
	Phone              string     `json:"phone"` // masked
	TOTPEnabled        bool       `json:"totp_enabled"`
	IsActive           bool       `json:"is_active"`
	MustChangePassword bool       `json:"must_change_password"`
	FailedLogins       int        `json:"failed_logins"`
	LastLoginAt        *time.Time `json:"last_login_at,omitempty"`
	CreatedAt          time.Time  `json:"created_at"`
}

// adminColumns are the columns read into adminView.
const adminColumns = `id, email, name, role, phone, totp_enabled, is_active, must_change_password, failed_logins, last_login_at, created_at`

// scanAdmin reads one adminView row.
func scanAdmin(row pgx.Row) (adminView, error) {
	var v adminView
	err := row.Scan(&v.ID, &v.Email, &v.Name, &v.Role, &v.Phone, &v.TOTPEnabled, &v.IsActive, &v.MustChangePassword, &v.FailedLogins, &v.LastLoginAt, &v.CreatedAt)
	v.Phone = MaskPhone(v.Phone)
	return v, err
}

// handleAdminMe returns the signed-in admin's own account.
func (s *Service) handleAdminMe(w http.ResponseWriter, r *http.Request) {
	p := MustPrincipal(r)
	v, err := scanAdmin(s.Pool.QueryRow(r.Context(), `SELECT `+adminColumns+` FROM admin_users WHERE id = $1`, p.ID))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"admin": v, "recovery_codes_left": s.recoveryCodesLeft(r.Context(), p.ID)})
}

// handleListAdmins lists every admin account (owner only).
func (s *Service) handleListAdmins(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Pool.Query(r.Context(), `SELECT `+adminColumns+` FROM admin_users ORDER BY created_at`)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (adminView, error) { return scanAdmin(row) })
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"admins": list, "roles": AdminRoles})
}

// handleCreateAdmin adds an admin with a temporary password that must be changed at first sign-in
// (owner only). Two-step login is set up at that first sign-in.
func (s *Service) handleCreateAdmin(w http.ResponseWriter, r *http.Request) {
	p := MustPrincipal(r)
	var req struct {
		Email        string `json:"email"`
		Name         string `json:"name"`
		Role         string `json:"role"`
		TempPassword string `json:"temp_password"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var v httpx.Validator
	email := cleanEmail(req.Email)
	v.Check(strings.Count(email, "@") == 1 && len(email) >= 3 && len(email) <= 254 && !strings.ContainsAny(email, " \t\r\n"), "email", "must be an email address")
	name := v.Text("name", req.Name, 1, 100)
	v.Check(slices.Contains(AdminRoles, req.Role), "role", "must be one of "+strings.Join(AdminRoles, ", "))
	if err := ValidatePassword(req.TempPassword); err != nil {
		v.Check(false, "temp_password", err.Error())
	}
	if err := v.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	hash, err := HashPassword(req.TempPassword)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var out adminView
	err = db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		var err error
		out, err = scanAdmin(tx.QueryRow(r.Context(), `INSERT INTO admin_users (email, name, role, password_hash, must_change_password, created_by)
			VALUES ($1, $2, $3, $4, TRUE, $5) RETURNING `+adminColumns, email, name, req.Role, hash, p.ID))
		if db.IsUniqueViolation(err, "") {
			return httpx.Conflict("email_taken", "An admin with this email already exists.")
		}
		if err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "create",
			Entity: "admin_user", EntityID: out.ID, After: map[string]string{"email": email, "role": req.Role}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"admin": out})
}

// handleUpdateAdmin changes an admin's role, switches the account on or off, or resets their
// two-step login (owner only). An owner cannot demote or switch off themselves, so the platform
// always keeps at least one owner.
func (s *Service) handleUpdateAdmin(w http.ResponseWriter, r *http.Request) {
	p := MustPrincipal(r)
	target := r.PathValue("id")
	var req struct {
		Role      *string `json:"role"`
		IsActive  *bool   `json:"is_active"`
		ResetTOTP bool    `json:"reset_totp"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if req.Role != nil && !slices.Contains(AdminRoles, *req.Role) {
		httpx.WriteError(w, r, httpx.Unprocessable("invalid_role", "Unknown role."))
		return
	}
	if target == p.ID && ((req.Role != nil && *req.Role != RoleOwner) || (req.IsActive != nil && !*req.IsActive)) {
		httpx.WriteError(w, r, httpx.Unprocessable("cannot_demote_self", "You cannot remove your own owner access. Ask another owner."))
		return
	}
	var out adminView
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		before, err := scanAdmin(tx.QueryRow(r.Context(), `SELECT `+adminColumns+` FROM admin_users WHERE id::text = $1 FOR UPDATE`, target))
		if db.IsNoRows(err) {
			return httpx.NotFound("No such admin.")
		}
		if err != nil {
			return err
		}
		role, active := before.Role, before.IsActive
		if req.Role != nil {
			role = *req.Role
		}
		if req.IsActive != nil {
			active = *req.IsActive
		}
		if _, err := tx.Exec(r.Context(), `UPDATE admin_users SET role = $2, is_active = $3 WHERE id = $1`, before.ID, role, active); err != nil {
			return err
		}
		if req.ResetTOTP {
			if _, err := tx.Exec(r.Context(), `UPDATE admin_users SET totp_enabled = FALSE, totp_sealed = '', totp_pending_sealed = '' WHERE id = $1`, before.ID); err != nil {
				return err
			}
			if _, err := tx.Exec(r.Context(), `UPDATE admin_recovery_codes SET used_at = now() WHERE admin_id = $1 AND used_at IS NULL`, before.ID); err != nil {
				return err
			}
		}
		// Any change to access signs the admin out everywhere, so it takes effect at once.
		if role != before.Role || active != before.IsActive || req.ResetTOTP {
			if err := s.Tokens.RevokeAll(r.Context(), tx, KindAdmin, before.ID, ReasonBlocked, ""); err != nil {
				return err
			}
		}
		if out, err = scanAdmin(tx.QueryRow(r.Context(), `SELECT `+adminColumns+` FROM admin_users WHERE id = $1`, before.ID)); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "update",
			Entity: "admin_user", EntityID: before.ID,
			Before:  map[string]any{"role": before.Role, "is_active": before.IsActive, "totp_enabled": before.TOTPEnabled},
			After:   map[string]any{"role": out.Role, "is_active": out.IsActive, "totp_enabled": out.TOTPEnabled},
			Details: map[string]bool{"reset_totp": req.ResetTOTP}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"admin": out})
}

// handleForgot texts a reset code to the admin's phone. It always answers the same way, so it
// cannot be used to find out which emails are admins.
func (s *Service) handleForgot(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email string `json:"email"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	ip := httpx.ClientIP(r, s.TrustProxy)
	email := cleanEmail(req.Email)
	if !s.Limiter.Allow(r.Context(), "admin-forgot-ip:"+ip, 10, time.Hour) || !s.Limiter.Allow(r.Context(), "admin-forgot:"+email, 5, time.Hour) {
		httpx.WriteError(w, r, httpx.TooMany("Too many reset requests. Please try again in an hour."))
		return
	}
	done := map[string]any{"sent": true, "message": "If this email belongs to an admin with a phone on the account, a reset code was texted to it."}
	a, err := s.loadAdmin(r.Context(), s.Pool, email)
	if err == nil && a != nil && a.active && a.phone != "" {
		if err := s.OTP.Send(r.Context(), a.phone, purposeAdminReset, ip); err != nil {
			slog.WarnContext(r.Context(), "admin reset code could not be texted", "admin_id", a.id, "err", err)
		}
	}
	httpx.WriteJSON(w, http.StatusOK, done)
}

// handleReset sets a new password. It needs the texted code AND, once two-step login is on, the
// authenticator code or a recovery code. Every session of the admin ends.
func (s *Service) handleReset(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email       string `json:"email"`
		SMSCode     string `json:"sms_code"`
		NewPassword string `json:"new_password"`
		secondStep
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	ip := httpx.ClientIP(r, s.TrustProxy)
	if !s.Limiter.Allow(r.Context(), "admin-reset-ip:"+ip, 20, time.Hour) {
		httpx.WriteError(w, r, httpx.TooMany("Too many attempts. Please try again in an hour."))
		return
	}
	if err := ValidatePassword(req.NewPassword); err != nil {
		httpx.WriteError(w, r, httpx.Unprocessable("weak_password", err.Error()))
		return
	}
	badProof := httpx.Unauthorized("The code is wrong or has expired. Ask for a new one.")
	a, err := s.loadAdmin(r.Context(), s.Pool, cleanEmail(req.Email))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	// Ask for the second step first, so a texted code is not used up by a half-filled form.
	needSecond := httpx.Unauthorized("Also enter the code from your authenticator app, or one of your recovery codes.")
	if (a == nil || a.totpEnabled) && strings.TrimSpace(req.TOTP) == "" && strings.TrimSpace(req.RecoveryCode) == "" {
		httpx.WriteError(w, r, needSecond)
		return
	}
	if a == nil || !a.active || a.phone == "" || s.OTP.Verify(r.Context(), a.phone, purposeAdminReset, req.SMSCode) != nil {
		httpx.WriteError(w, r, badProof)
		return
	}
	if a.totpEnabled && s.checkSecondStep(r.Context(), a, secondStep{TOTP: req.TOTP, RecoveryCode: req.RecoveryCode}, "") == "" {
		httpx.WriteError(w, r, needSecond)
		return
	}
	hash, err := HashPassword(req.NewPassword)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	err = db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `UPDATE admin_users SET password_hash = $2, failed_logins = 0, must_change_password = FALSE WHERE id = $1`, a.id, hash); err != nil {
			return err
		}
		if err := s.Tokens.RevokeAll(r.Context(), tx, KindAdmin, a.id, ReasonPasswordReset, ""); err != nil {
			return err
		}
		return s.logAdmin(r.Context(), tx, audit.Actor{Kind: audit.ActorAdmin, ID: a.id}, ip, "password_reset", a.id, nil)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	_ = s.Cache.Delete(r.Context(), lockKey(a.id, ip), "admin-fail:"+a.id+":"+ip)
	w.WriteHeader(http.StatusNoContent)
}

// BootstrapAdmin creates the first owner account when there are no admins yet.
func BootstrapAdmin(ctx context.Context, q db.Querier, email, password string) error {
	if email == "" || password == "" {
		return nil
	}
	if err := ValidatePassword(password); err != nil {
		return &httpx.Error{Code: "bootstrap", Message: "ADMIN_BOOTSTRAP_PASSWORD: " + err.Error()}
	}
	var count int
	if err := q.QueryRow(ctx, `SELECT count(*) FROM admin_users`).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	hash, err := HashPassword(password)
	if err != nil {
		return err
	}
	_, err = q.Exec(ctx, `INSERT INTO admin_users (email, name, password_hash, role, created_by) VALUES ($1, 'Owner', $2, 'owner', 'bootstrap')
		ON CONFLICT (email) DO NOTHING`, cleanEmail(email), hash)
	if err == nil {
		slog.Info("created the first owner account")
	}
	return err
}
