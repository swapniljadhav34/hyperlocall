package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/cache"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/integrity"
	"hyperlocall/internal/secretbox"
	"hyperlocall/internal/settings"
)

// AccountResolver turns a person who proved their phone into a principal for one app, and
// re-checks that principal whenever its token is refreshed. The customer resolver is built in;
// the partners and pilots modules register theirs (step 3).
type AccountResolver interface {
	// SignIn returns the principal for userID signing in to this app (inside the sign-in transaction).
	SignIn(ctx context.Context, tx pgx.Tx, userID string) (Principal, error)
	// Reload re-reads the principal on refresh; an error ends the session.
	Reload(ctx context.Context, q db.Querier, p Principal) (Principal, error)
}

// Service wires together phone sign-in, admin sign-in, sessions and token refresh.
type Service struct {
	// Pool is the database.
	Pool *pgxpool.Pool
	// Tokens issues and checks tokens.
	Tokens *Tokens
	// OTP sends and checks login codes.
	OTP *OTPService
	// Cache holds lock-out counters and used-code markers.
	Cache cache.Cache
	// Limiter applies rate limits.
	Limiter *httpx.Limiter
	// Settings holds the live limits.
	Settings *settings.Store
	// Box seals admins' authenticator secrets.
	Box *secretbox.Box
	// TrustProxy makes ClientIP read X-Forwarded-For (behind Caddy only).
	TrustProxy bool
	// SecureCookies marks the web refresh cookie Secure (https only). Off only on a developer's PC.
	SecureCookies bool
	// WebOrigins binds each web app (customer, partner, admin) to its own origins, separated by
	// "|" when there are several (store owners sign in from the partner app and the Studio).
	WebOrigins map[string]string
	// Resolvers maps an app kind (customer, partner, pilot) to how its accounts are found.
	Resolvers map[string]AccountResolver
	// Integrity checks Play Integrity statements before a login code is sent (nil = Google with
	// the console's key; tests set a fake).
	Integrity integrity.Verifier
}

// customerResolver signs people in to the customer app.
type customerResolver struct{}

// SignIn implements AccountResolver.
func (customerResolver) SignIn(_ context.Context, _ pgx.Tx, userID string) (Principal, error) {
	return Principal{Kind: KindCustomer, ID: userID}, nil
}

// Reload implements AccountResolver.
func (customerResolver) Reload(ctx context.Context, q db.Querier, p Principal) (Principal, error) {
	return p, userActive(ctx, q, p.ID)
}

// basicResolver lets a person into an app with no extra record yet (partner and pilot sign-up
// before step 3 registers the real resolvers).
type basicResolver struct{ kind string }

// SignIn implements AccountResolver.
func (b basicResolver) SignIn(_ context.Context, _ pgx.Tx, userID string) (Principal, error) {
	return Principal{Kind: b.kind, ID: userID}, nil
}

// Reload implements AccountResolver.
func (b basicResolver) Reload(ctx context.Context, q db.Querier, p Principal) (Principal, error) {
	return Principal{Kind: b.kind, ID: p.ID}, userActive(ctx, q, p.ID)
}

// DefaultResolvers returns the built-in resolvers for the three phone apps.
func DefaultResolvers() map[string]AccountResolver {
	return map[string]AccountResolver{
		KindCustomer: customerResolver{},
		KindPartner:  basicResolver{kind: KindPartner},
		KindPilot:    basicResolver{kind: KindPilot},
	}
}

// errAccountUnavailable ends a session whose account was blocked or closed.
var errAccountUnavailable = errors.New("account unavailable")

// userActive fails if the person is blocked or has closed their account.
func userActive(ctx context.Context, q db.Querier, userID string) error {
	var blocked bool
	var deleted *time.Time
	if err := q.QueryRow(ctx, `SELECT is_blocked, deleted_at FROM users WHERE id = $1`, userID).Scan(&blocked, &deleted); err != nil {
		return err
	}
	if blocked || deleted != nil {
		return errAccountUnavailable
	}
	return nil
}

// reload re-reads any principal on refresh.
func (s *Service) reload(ctx context.Context, q db.Querier, p Principal) (Principal, error) {
	if p.Kind == KindAdmin {
		var role string
		var active bool
		if err := q.QueryRow(ctx, `SELECT role, is_active FROM admin_users WHERE id = $1`, p.ID).Scan(&role, &active); err != nil {
			return Principal{}, err
		}
		if !active {
			return Principal{}, errAccountUnavailable
		}
		return Principal{Kind: KindAdmin, ID: p.ID, Role: role}, nil
	}
	r, ok := s.Resolvers[p.Kind]
	if !ok {
		return Principal{}, errAccountUnavailable
	}
	return r.Reload(ctx, q, p)
}

// ---------------------------------------------------------------- web apps and cookies

// Web apps send "X-HL-Client: web" and "X-HL-App: <app>". They keep the refresh token in an
// HttpOnly cookie that page scripts can never read, so a script injected into a page cannot
// steal a long-lived session.
const (
	webClientValue = "web"
	webAppHeader   = "X-HL-App"
)

// webKinds is the one kind of account each web app may hold.
var webKinds = map[string]string{"customer": KindCustomer, "partner": KindPartner, "pilot": KindPilot, "admin": KindAdmin}

// errWebOrigin refuses a web sign-in from a site that is not that app's own.
var errWebOrigin = httpx.Forbidden("This sign-in is not allowed from this website.")

// webApp returns the calling web app ("" for phone apps). ok is false for a web call from an
// origin that is not the app's own: each app's cookie is bound to its own site, so a script on
// one site can never use another app's session (such as the console's).
func (s *Service) webApp(r *http.Request) (app string, ok bool) {
	if r.Header.Get(httpx.ClientHeader) != webClientValue {
		return "", true
	}
	app = r.Header.Get(webAppHeader)
	origins, known := s.WebOrigins[app]
	if _, kind := webKinds[app]; !kind || !known || origins == "" {
		return "", false
	}
	from := r.Header.Get("Origin")
	for _, o := range strings.Split(origins, "|") {
		if o = strings.TrimRight(strings.TrimSpace(o), "/"); o != "" && o == from {
			return app, true
		}
	}
	return "", false
}

// cookieName is the refresh cookie of one web app.
func cookieName(app string) string { return "hl_rt_" + app }

// cookiePath limits the refresh cookie to the sign-in routes, so it is never sent elsewhere.
const cookiePath = "/v1/auth/"

// webPair prepares a token pair for the caller. A web app receives the refresh token only as its
// own HttpOnly, SameSite=Strict cookie (the returned copy has none), and only for its own kind of
// account; phone apps get the pair unchanged (they keep it in the phone's secure storage).
func (s *Service) webPair(w http.ResponseWriter, r *http.Request, pair *TokenPair) (*TokenPair, error) {
	app, ok := s.webApp(r)
	if !ok {
		return nil, errWebOrigin
	}
	if pair == nil || app == "" {
		return pair, nil
	}
	if webKinds[app] != pair.Principal.Kind {
		// For example the customer site asking for an admin session: end it at once.
		_ = s.Tokens.Revoke(r.Context(), pair.RefreshToken)
		return nil, errWebOrigin
	}
	http.SetCookie(w, &http.Cookie{
		Name: cookieName(app), Value: pair.RefreshToken, Path: cookiePath,
		MaxAge: int(s.Tokens.refresh().Seconds()), HttpOnly: true, Secure: s.SecureCookies, SameSite: http.SameSiteStrictMode,
	})
	out := *pair
	out.RefreshToken = ""
	return &out, nil
}

// writePair answers with a fresh token pair.
func (s *Service) writePair(w http.ResponseWriter, r *http.Request, pair *TokenPair) {
	out, err := s.webPair(w, r, pair)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// clearRefreshCookie removes a web app's refresh cookie.
func (s *Service) clearRefreshCookie(w http.ResponseWriter, app string) {
	http.SetCookie(w, &http.Cookie{Name: cookieName(app), Value: "", Path: cookiePath, MaxAge: -1, HttpOnly: true,
		Secure: s.SecureCookies, SameSite: http.SameSiteStrictMode})
}

// refreshFrom returns the refresh token from the body, or (for a web app) from its own cookie.
func (s *Service) refreshFrom(r *http.Request, body string) string {
	app, ok := s.webApp(r)
	if body != "" || !ok || app == "" {
		return body
	}
	if c, err := r.Cookie(cookieName(app)); err == nil {
		return c.Value
	}
	return ""
}

// device describes the caller's device from the request.
func (s *Service) device(r *http.Request, app, name, platform string) Device {
	if wa, _ := s.webApp(r); wa != "" {
		platform = "web"
	}
	return Device{App: app, Name: strings.TrimSpace(name), Platform: platform, IP: httpx.ClientIP(r, s.TrustProxy)}
}

// ---------------------------------------------------------------- routes

// Routes registers the sign-in endpoints for every app.
func (s *Service) Routes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/auth/otp/nonce", s.handleOTPNonce)
	mux.HandleFunc("POST /v1/auth/otp/send", s.handleSendOTP)
	mux.HandleFunc("POST /v1/auth/otp/verify", s.handleVerifyOTP)
	mux.HandleFunc("POST /v1/auth/refresh", s.handleRefresh)
	mux.HandleFunc("POST /v1/auth/logout", s.handleLogout)

	anyone := s.Tokens.Require([]string{KindCustomer, KindPartner, KindPilot, KindAdmin})
	mux.Handle("GET /v1/sessions", anyone(http.HandlerFunc(s.handleListSessions)))
	mux.Handle("DELETE /v1/sessions/{id}", anyone(http.HandlerFunc(s.handleRevokeSession)))
	mux.Handle("POST /v1/sessions/sign-out-everywhere", anyone(http.HandlerFunc(s.handleSignOutEverywhere)))

	s.adminRoutes(mux)
}

// otpRequest is the body for sending or checking a login code.
type otpRequest struct {
	Phone      string `json:"phone"`
	App        string `json:"app"` // customer, partner, pilot
	Code       string `json:"code,omitempty"`
	DeviceName string `json:"device_name,omitempty"`
	Platform   string `json:"platform,omitempty"`
	// Nonce and IntegrityToken are the Android app's Play Integrity statement for a code request.
	Nonce          string `json:"nonce,omitempty"`
	IntegrityToken string `json:"integrity_token,omitempty"`
	// Channel is "telegram", "whatsapp" or "sms" when the person asks for one; "" for the usual order.
	Channel string `json:"channel,omitempty"`
}

// phoneApp checks the app name of a phone sign-in.
func phoneApp(app string) bool { return app == KindCustomer || app == KindPartner || app == KindPilot }

// handleSendOTP texts a login code. The answer is the same for new and existing numbers.
func (s *Service) handleSendOTP(w http.ResponseWriter, r *http.Request) {
	var req otpRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	phone, ok := NormalizePhone(req.Phone)
	if !ok {
		httpx.WriteError(w, r, httpx.BadRequest("invalid_phone", "Please enter a valid 10-digit mobile number."))
		return
	}
	if !phoneApp(req.App) {
		httpx.WriteError(w, r, httpx.BadRequest("invalid_app", "Unknown app."))
		return
	}
	if req.Channel != "" && req.Channel != "telegram" && req.Channel != "whatsapp" && req.Channel != "sms" {
		httpx.WriteError(w, r, httpx.BadRequest("invalid_channel", "channel must be telegram, whatsapp, sms or left out"))
		return
	}
	verified, err := s.appChecked(r.Context(), req)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	sent, err := s.OTP.SendWith(r.Context(), phone, req.App, httpx.ClientIP(r, s.TrustProxy), SendOptions{Verified: verified, Channel: req.Channel})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	// The same answer whether or not the phone is linked to Telegram yet (it must not tell who uses
	// HyperLocall): the app always offers "Open Telegram" with the link.
	out := map[string]any{"sent": true, "channel": sent.Channel, "expires_in": int(s.OTP.ValidFor().Seconds()),
		"code_length": s.Settings.Int("login.otp_length")}
	if sent.Link != "" {
		out["telegram_link"] = sent.Link
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// handleVerifyOTP checks the code and signs the person in, creating their account on first sign-in.
func (s *Service) handleVerifyOTP(w http.ResponseWriter, r *http.Request) {
	var req otpRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if _, ok := s.webApp(r); !ok {
		httpx.WriteError(w, r, errWebOrigin)
		return
	}
	phone, okPhone := NormalizePhone(req.Phone)
	if !okPhone || !phoneApp(req.App) {
		httpx.WriteError(w, r, errBadCode)
		return
	}
	// Extra guard against guessing across many codes from one network.
	if !s.Limiter.Allow(r.Context(), "otp-verify-ip:"+httpx.ClientIP(r, s.TrustProxy), 30, 10*time.Minute) {
		httpx.WriteError(w, r, httpx.TooMany("Too many attempts. Please try again later."))
		return
	}
	if err := s.OTP.Verify(r.Context(), phone, req.App, req.Code); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	resolver, ok := s.Resolvers[req.App]
	if !ok {
		httpx.WriteError(w, r, errBadCode)
		return
	}
	var pair *TokenPair
	var isNew bool
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		userID, created, err := userForPhone(r.Context(), tx, phone)
		if err != nil {
			return err
		}
		isNew = created
		p, err := resolver.SignIn(r.Context(), tx, userID)
		if err != nil {
			return err
		}
		pair, err = s.Tokens.Issue(r.Context(), tx, p, s.device(r, req.App, req.DeviceName, req.Platform))
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := s.webPair(w, r, pair)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"tokens": out, "new_account": isNew})
}

// userForPhone finds the active account for a verified phone, or opens one. A blocked person
// cannot sign in; a person who closed their account gets a fresh one.
func userForPhone(ctx context.Context, tx pgx.Tx, phone string) (id string, created bool, err error) {
	var blocked bool
	err = tx.QueryRow(ctx, `SELECT id, is_blocked FROM users WHERE phone = $1 AND deleted_at IS NULL FOR UPDATE`, phone).Scan(&id, &blocked)
	switch {
	case err == nil:
		if blocked {
			return "", false, httpx.Forbidden("This account has been blocked. Please contact support.")
		}
		return id, false, nil
	case db.IsNoRows(err):
		err = tx.QueryRow(ctx, `INSERT INTO users (phone) VALUES ($1)
			ON CONFLICT (phone) WHERE deleted_at IS NULL DO UPDATE SET phone = EXCLUDED.phone RETURNING id, is_blocked`, phone).Scan(&id, &blocked)
		if err != nil {
			return "", false, err
		}
		if blocked {
			return "", false, httpx.Forbidden("This account has been blocked. Please contact support.")
		}
		return id, true, nil
	default:
		return "", false, err
	}
}

// refreshRequest carries a refresh token (phone apps) or nothing (web apps use the cookie).
type refreshRequest struct {
	RefreshToken string `json:"refresh_token"`
}

// handleRefresh swaps a refresh token for a new token pair.
func (s *Service) handleRefresh(w http.ResponseWriter, r *http.Request) {
	var req refreshRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	app, ok := s.webApp(r)
	if !ok {
		httpx.WriteError(w, r, errWebOrigin)
		return
	}
	if !s.Limiter.Allow(r.Context(), "refresh-ip:"+httpx.ClientIP(r, s.TrustProxy), 120, time.Minute) {
		httpx.WriteError(w, r, httpx.TooMany("Too many attempts. Please try again later."))
		return
	}
	pair, err := s.Tokens.Refresh(r.Context(), s.refreshFrom(r, req.RefreshToken), s.reload)
	if err != nil {
		if app != "" {
			s.clearRefreshCookie(w, app)
		}
		httpx.WriteError(w, r, err)
		return
	}
	s.writePair(w, r, pair)
}

// handleLogout signs out the session that owns the refresh token.
func (s *Service) handleLogout(w http.ResponseWriter, r *http.Request) {
	var req refreshRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	app, ok := s.webApp(r)
	if !ok {
		httpx.WriteError(w, r, errWebOrigin)
		return
	}
	if app != "" {
		s.clearRefreshCookie(w, app)
	}
	if err := s.Tokens.Revoke(r.Context(), s.refreshFrom(r, req.RefreshToken)); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleListSessions lists the caller's signed-in devices for the app they are using.
func (s *Service) handleListSessions(w http.ResponseWriter, r *http.Request) {
	p := MustPrincipal(r)
	list, err := s.Tokens.ListSessions(r.Context(), s.Pool, p.Kind, p.ID, p.SessionID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"sessions": list})
}

// handleRevokeSession signs out one of the caller's own devices.
func (s *Service) handleRevokeSession(w http.ResponseWriter, r *http.Request) {
	p := MustPrincipal(r)
	ok, err := s.Tokens.RevokeSession(r.Context(), s.Pool, p.Kind, p.ID, r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if !ok {
		httpx.WriteError(w, r, httpx.NotFound("No such device."))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleSignOutEverywhere signs out every other device of the caller (this one stays signed in).
func (s *Service) handleSignOutEverywhere(w http.ResponseWriter, r *http.Request) {
	p := MustPrincipal(r)
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if err := s.Tokens.RevokeAll(r.Context(), tx, p.Kind, p.ID, ReasonEverywhere, p.SessionID); err != nil {
			return err
		}
		if p.Kind == KindAdmin {
			return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: httpx.ClientIP(r, s.TrustProxy),
				Action: "sign_out_everywhere", Entity: "admin_user", EntityID: p.ID})
		}
		return nil
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
