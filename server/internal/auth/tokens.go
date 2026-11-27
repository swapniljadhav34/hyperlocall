package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/cache"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/settings"
)

// tokenIssuer is written into every access token and checked when reading it.
const tokenIssuer = "hyperlocall"

// setupPassTTL is how long an admin's two-step set-up pass works.
const setupPassTTL = 10 * time.Minute

// claims is what goes inside an access token.
type claims struct {
	Kind      string `json:"knd"`
	SessionID string `json:"ses,omitempty"`
	Role      string `json:"rol,omitempty"`
	PartnerID string `json:"pid,omitempty"`
	StoreID   string `json:"sto,omitempty"`
	jwt.RegisteredClaims
}

// Tokens issues and checks access tokens, sessions and refresh tokens.
type Tokens struct {
	// pool is the database holding sessions and refresh tokens.
	pool *pgxpool.Pool
	// secret signs access tokens (JWT_SECRET).
	secret []byte
	// cache remembers recently revoked sessions, so their access tokens stop at once.
	cache cache.Cache
	// settings gives the live token lifetimes from the console.
	settings *settings.Store
	// accessTTL and refreshTTL are the lifetimes used when no setting is saved.
	accessTTL, refreshTTL time.Duration
}

// NewTokens creates the token service.
func NewTokens(pool *pgxpool.Pool, secret []byte, c cache.Cache, s *settings.Store, accessTTL, refreshTTL time.Duration) *Tokens {
	return &Tokens{pool: pool, secret: secret, cache: c, settings: s, accessTTL: accessTTL, refreshTTL: refreshTTL}
}

// access returns how long a new access token is valid.
func (t *Tokens) access() time.Duration {
	if t.settings != nil {
		if m := t.settings.Int("login.access_token_minutes"); m > 0 {
			return time.Duration(m) * time.Minute
		}
	}
	return t.accessTTL
}

// refresh returns how long an unused refresh token stays valid (each use starts the time again).
func (t *Tokens) refresh() time.Duration {
	if t.settings != nil {
		if d := t.settings.Int("login.refresh_token_days"); d > 0 {
			return time.Duration(d) * 24 * time.Hour
		}
	}
	return t.refreshTTL
}

// TokenPair is returned after a successful sign-in or refresh.
type TokenPair struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token,omitempty"` // empty for web apps (it is in a cookie)
	ExpiresIn    int       `json:"expires_in"`              // seconds until the access token expires
	Principal    Principal `json:"principal"`
}

// signed creates a signed access token for p that lasts ttl.
func (t *Tokens) signed(p Principal, ttl time.Duration) (string, error) {
	now := time.Now()
	c := claims{
		Kind: p.Kind, SessionID: p.SessionID, Role: p.Role, PartnerID: p.PartnerID, StoreID: p.StoreID,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   p.ID,
			Issuer:    tokenIssuer,
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now.Add(-30 * time.Second)),
			ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
		},
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString(t.secret)
}

// SetupToken issues the short pass that only lets an admin set up two-step login.
func (t *Tokens) SetupToken(adminID string) (string, error) {
	return t.signed(Principal{Kind: KindAdminSetup, ID: adminID}, setupPassTTL)
}

// Parse checks an access token and returns who it belongs to. Only HS256 tokens signed with our
// secret are accepted (this blocks the "alg: none" and algorithm-swap attacks).
func (t *Tokens) Parse(token string) (Principal, error) {
	p, _, err := t.parseWithExpiry(token)
	return p, err
}

// parseWithExpiry is Parse that also returns when the token expires.
func (t *Tokens) parseWithExpiry(token string) (Principal, time.Time, error) {
	if len(token) > 4096 {
		return Principal{}, time.Time{}, errors.New("token too long")
	}
	var c claims
	_, err := jwt.ParseWithClaims(token, &c, func(*jwt.Token) (any, error) { return t.secret, nil },
		jwt.WithValidMethods([]string{"HS256"}), jwt.WithIssuer(tokenIssuer), jwt.WithExpirationRequired(),
		jwt.WithLeeway(30*time.Second))
	if err != nil {
		return Principal{}, time.Time{}, err
	}
	if c.Subject == "" || c.Kind == "" {
		return Principal{}, time.Time{}, errors.New("token is missing its subject")
	}
	if c.Kind != KindAdminSetup && c.SessionID == "" {
		return Principal{}, time.Time{}, errors.New("token is missing its session")
	}
	p := Principal{Kind: c.Kind, ID: c.Subject, SessionID: c.SessionID, Role: c.Role, PartnerID: c.PartnerID, StoreID: c.StoreID}
	return p, c.ExpiresAt.Time, nil
}

// revokedKey is the cache key that marks a session as signed out.
func revokedKey(sessionID string) string { return "ses-revoked:" + sessionID }

// sessionRevoked reports whether the token's session was signed out after the token was issued.
// If the cache cannot answer, admin tokens are refused (fail closed) and others are allowed: their
// access tokens expire within minutes anyway.
func (t *Tokens) sessionRevoked(ctx context.Context, p Principal) bool {
	if p.SessionID == "" || t.cache == nil {
		return false
	}
	_, err := t.cache.Get(ctx, revokedKey(p.SessionID))
	switch {
	case err == nil:
		return true
	case errors.Is(err, cache.ErrMiss):
		return false
	default:
		slog.WarnContext(ctx, "session check: cache unavailable", "err", err)
		return p.Kind == KindAdmin
	}
}

// markRevoked tells every server that these sessions are signed out, until their last access
// token would have expired anyway.
func (t *Tokens) markRevoked(ctx context.Context, sessionIDs ...string) {
	if t.cache == nil {
		return
	}
	for _, id := range sessionIDs {
		if err := t.cache.Set(ctx, revokedKey(id), []byte("1"), t.access()+2*time.Minute); err != nil {
			slog.WarnContext(ctx, "could not mark a session as revoked in the cache", "err", err)
		}
	}
}

// hashToken returns the SHA-256 of a refresh token. Only hashes are stored, so a database leak
// does not give anyone working refresh tokens.
func hashToken(raw string) []byte {
	h := sha256.Sum256([]byte(raw))
	return h[:]
}

// newRandomToken returns 32 random bytes encoded for use in URLs and cookies.
func newRandomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// Device describes where a sign-in happens, for the "Devices" list.
type Device struct {
	// App is the app signing in: customer, partner, pilot or admin.
	App string
	// Name is a label the app sends, for example "Redmi Note 13" (optional).
	Name string
	// Platform is android, ios or web (optional).
	Platform string
	// IP is the caller's address.
	IP string
}

// Issue starts a new session for p on a device and returns its first token pair.
func (t *Tokens) Issue(ctx context.Context, q db.Querier, p Principal, d Device) (*TokenPair, error) {
	name := []rune(d.Name)
	if len(name) > 80 {
		name = name[:80]
	}
	platform := d.Platform
	if platform != "android" && platform != "ios" && platform != "web" {
		platform = ""
	}
	if err := q.QueryRow(ctx, `INSERT INTO sessions (subject_type, subject_id, app, device_name, platform, created_ip)
		VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`, p.Kind, p.ID, d.App, string(name), platform, d.IP).Scan(&p.SessionID); err != nil {
		return nil, fmt.Errorf("start session: %w", err)
	}
	return t.pairFor(ctx, q, p)
}

// pairFor creates an access token and a new refresh token in p's session.
func (t *Tokens) pairFor(ctx context.Context, q db.Querier, p Principal) (*TokenPair, error) {
	access, err := t.signed(p, t.access())
	if err != nil {
		return nil, err
	}
	refresh, err := newRandomToken()
	if err != nil {
		return nil, err
	}
	if _, err := q.Exec(ctx, `INSERT INTO refresh_tokens (session_id, token_hash, expires_at) VALUES ($1, $2, $3)`,
		p.SessionID, hashToken(refresh), time.Now().Add(t.refresh())); err != nil {
		return nil, fmt.Errorf("store refresh token: %w", err)
	}
	return &TokenPair{AccessToken: access, RefreshToken: refresh, ExpiresIn: int(t.access().Seconds()), Principal: p}, nil
}

// Reissue gives a fresh pair in the same session for an updated principal (for example after a
// partner switches store). The session must still be active.
func (t *Tokens) Reissue(ctx context.Context, q db.Querier, p Principal) (*TokenPair, error) {
	var alive bool
	err := q.QueryRow(ctx, `SELECT revoked_at IS NULL FROM sessions WHERE id = $1 AND subject_type = $2 AND subject_id = $3`,
		p.SessionID, p.Kind, p.ID).Scan(&alive)
	if err != nil || !alive {
		return nil, errInvalidRefresh
	}
	// Older refresh tokens of this session stop working: only the new one counts.
	if _, err := q.Exec(ctx, `UPDATE refresh_tokens SET used_at = now() WHERE session_id = $1 AND used_at IS NULL`, p.SessionID); err != nil {
		return nil, err
	}
	return t.pairFor(ctx, q, p)
}

// errInvalidRefresh is shown for every refresh failure, so attackers learn nothing.
var errInvalidRefresh = httpx.Unauthorized("Your session has ended. Please sign in again.")

// Reloader re-reads the account behind a session when its token is refreshed, so a blocked or
// deleted account cannot refresh, and a partner's changed role takes effect.
type Reloader func(ctx context.Context, q db.Querier, p Principal) (Principal, error)

// Refresh swaps a refresh token for a new pair ("rotation"). If a token that was already used is
// shown again, someone copied it, so the whole session is revoked.
func (t *Tokens) Refresh(ctx context.Context, raw string, reload Reloader) (*TokenPair, error) {
	if raw == "" || len(raw) > 200 {
		return nil, errInvalidRefresh
	}
	var pair *TokenPair
	var replayedSession string
	err := db.WithTx(ctx, t.pool, func(tx pgx.Tx) error {
		var tokenID int64
		var p Principal
		var expires time.Time
		var used, revoked *time.Time
		err := tx.QueryRow(ctx, `SELECT r.id, r.expires_at, r.used_at, s.id, s.subject_type, s.subject_id, s.revoked_at
			FROM refresh_tokens r JOIN sessions s ON s.id = r.session_id
			WHERE r.token_hash = $1 FOR UPDATE OF r, s`, hashToken(raw)).
			Scan(&tokenID, &expires, &used, &p.SessionID, &p.Kind, &p.ID, &revoked)
		if db.IsNoRows(err) {
			return errInvalidRefresh
		}
		if err != nil {
			return err
		}
		if revoked != nil {
			return errInvalidRefresh
		}
		if used != nil {
			replayedSession = p.SessionID
			return errInvalidRefresh
		}
		if time.Now().After(expires) {
			return errInvalidRefresh
		}
		fresh, err := reload(ctx, tx, p)
		if err != nil {
			return errInvalidRefresh
		}
		fresh.SessionID, fresh.Kind, fresh.ID = p.SessionID, p.Kind, p.ID
		if _, err := tx.Exec(ctx, `UPDATE refresh_tokens SET used_at = now() WHERE id = $1`, tokenID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE sessions SET last_used_at = now() WHERE id = $1`, p.SessionID); err != nil {
			return err
		}
		pair, err = t.pairFor(ctx, tx, fresh)
		return err
	})
	if replayedSession != "" {
		// Saved outside the failed transaction so the revocation is kept.
		slog.WarnContext(ctx, "a used refresh token was shown again; the session is revoked", "session_id", replayedSession)
		_ = t.revokeSessions(ctx, t.pool, "replay", `id = $1`, replayedSession)
	}
	return pair, err
}

// revokeSessions signs out the sessions matching where. where is always a fixed SQL condition
// written in this file using $1, $2 ... for args; the reason is passed as the last parameter.
func (t *Tokens) revokeSessions(ctx context.Context, q db.Querier, reason, where string, args ...any) error {
	args = append(args, reason)
	rows, err := q.Query(ctx, fmt.Sprintf(`UPDATE sessions SET revoked_at = now(), revoke_reason = $%d
		WHERE revoked_at IS NULL AND %s RETURNING id`, len(args), where), args...)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	t.markRevoked(ctx, ids...)
	return nil
}

// Revoke signs out the session that owns this refresh token ("sign out" on this device).
func (t *Tokens) Revoke(ctx context.Context, raw string) error {
	if raw == "" {
		return nil
	}
	return t.revokeSessions(ctx, t.pool, "logout", `id = (SELECT session_id FROM refresh_tokens WHERE token_hash = $1)`, hashToken(raw))
}

// RevokeSession signs out one session of a person (from the "Devices" list). It reports false
// when the session does not belong to them or is already signed out.
func (t *Tokens) RevokeSession(ctx context.Context, q db.Querier, kind, subjectID, sessionID string) (bool, error) {
	var n int
	if err := q.QueryRow(ctx, `SELECT count(*) FROM sessions WHERE id::text = $1 AND subject_type = $2 AND subject_id = $3 AND revoked_at IS NULL`,
		sessionID, kind, subjectID).Scan(&n); err != nil || n == 0 {
		return false, err
	}
	return true, t.revokeSessions(ctx, q, "logout", `id::text = $1 AND subject_type = $2 AND subject_id = $3`, sessionID, kind, subjectID)
}

// Revoke reasons used with RevokeAll.
const (
	ReasonEverywhere    = "everywhere"
	ReasonPasswordReset = "password_reset"
	ReasonBlocked       = "blocked"
	ReasonDeleted       = "deleted"
)

// RevokeAll signs out every session of a person of one kind, except keepSessionID (may be "").
func (t *Tokens) RevokeAll(ctx context.Context, q db.Querier, kind, subjectID, reason, keepSessionID string) error {
	switch reason {
	case ReasonEverywhere, ReasonPasswordReset, ReasonBlocked, ReasonDeleted:
	default:
		return errors.New("unknown revoke reason")
	}
	return t.revokeSessions(ctx, q, reason, `subject_type = $1 AND subject_id = $2 AND id::text <> $3`, kind, subjectID, keepSessionID)
}

// RevokeEveryApp signs out a person from the customer, partner and pilot apps at once (used when
// an account is blocked or deleted).
func (t *Tokens) RevokeEveryApp(ctx context.Context, q db.Querier, userID, reason string) error {
	for _, kind := range []string{KindCustomer, KindPartner, KindPilot} {
		if err := t.RevokeAll(ctx, q, kind, userID, reason, ""); err != nil {
			return err
		}
	}
	return nil
}

// Session is one signed-in device, as shown in the "Devices" list.
type Session struct {
	ID         string    `json:"id"`
	App        string    `json:"app"`
	DeviceName string    `json:"device_name"`
	Platform   string    `json:"platform"`
	CreatedAt  time.Time `json:"created_at"`
	LastUsedAt time.Time `json:"last_used_at"`
	Current    bool      `json:"current"`
}

// ListSessions returns a person's active sessions of one kind, most recently used first.
func (t *Tokens) ListSessions(ctx context.Context, q db.Querier, kind, subjectID, currentSessionID string) ([]Session, error) {
	rows, err := q.Query(ctx, `SELECT id, app, device_name, platform, created_at, last_used_at FROM sessions
		WHERE subject_type = $1 AND subject_id = $2 AND revoked_at IS NULL AND last_used_at > now() - $3::interval
		ORDER BY last_used_at DESC LIMIT 50`, kind, subjectID, fmt.Sprintf("%d seconds", int(t.refresh().Seconds())))
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Session, error) {
		var s Session
		err := row.Scan(&s.ID, &s.App, &s.DeviceName, &s.Platform, &s.CreatedAt, &s.LastUsedAt)
		s.Current = s.ID == currentSessionID
		return s, err
	})
	if out == nil {
		out = []Session{}
	}
	return out, err
}
