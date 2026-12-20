// Package auth handles signing in and checking who is calling the API.
//
//   - Customers, partners (store staff and professionals) and pilots sign in with a one-time code
//     (OTP) sent to the HyperLocall Telegram bot (WhatsApp when the owner switches it on; no SMS).
//     One phone number is one person (table users) across all three apps.
//   - Admins sign in with email, an Argon2id password and a second step (authenticator code,
//     recovery code, or a code sent to their Telegram). Two-step login is compulsory.
//   - Access tokens last 15 minutes (setting). Refresh tokens rotate on every use; showing a used
//     refresh token again revokes the whole session (it was copied).
//   - Web apps keep the refresh token in an HttpOnly cookie, one per app, bound to that app's origin.
package auth

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/httpx"
)

// Kinds of signed-in callers (the "subject type" of a token and a session).
const (
	KindCustomer = "customer"
	KindPartner  = "partner" // store owner, manager, staff, packer or service professional
	KindPilot    = "pilot"
	KindAdmin    = "admin"
	// KindAdminSetup is a 10-minute pass given after a correct password when the admin has no
	// authenticator yet. Only the two-step set-up endpoints accept it.
	KindAdminSetup = "admin_setup"
)

// Admin roles (MASTER_PROMPT 5.3, perms). Money decisions are owner-only.
const (
	RoleOwner     = "owner"
	RoleOps       = "ops"
	RoleFinance   = "finance"
	RoleSupport   = "support"
	RoleCatalog   = "catalog"
	RoleMarketing = "marketing"
	RoleViewer    = "viewer"
)

// AdminRoles lists every admin role.
var AdminRoles = []string{RoleOwner, RoleOps, RoleFinance, RoleSupport, RoleCatalog, RoleMarketing, RoleViewer}

// Principal describes who is making a request.
type Principal struct {
	// Kind is one of the Kind* constants.
	Kind string `json:"kind"`
	// ID is the person's users.id (customer, partner, pilot) or admin_users.id (admin).
	ID string `json:"id"`
	// SessionID is the signed-in device session the token belongs to.
	SessionID string `json:"session_id,omitempty"`
	// Role is the admin role, or the store role for partners (owner, manager, staff, packer, professional).
	Role string `json:"role,omitempty"`
	// PartnerID and StoreID are the business and store a partner is working in (empty while signing up).
	PartnerID string `json:"partner_id,omitempty"`
	StoreID   string `json:"store_id,omitempty"`
}

// Actor turns a principal into the audit log's "who".
func (p Principal) Actor() audit.Actor { return audit.Actor{Kind: p.Kind, ID: p.ID} }

// principalKey stores the Principal in the request context.
type principalKey struct{}

// FromContext returns the signed-in caller, if any.
func FromContext(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalKey{}).(Principal)
	return p, ok
}

// WithPrincipal stores p in ctx (used by the middleware and by tests).
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

// MustPrincipal returns the caller. Only use it in handlers protected by Require.
func MustPrincipal(r *http.Request) Principal {
	p, ok := FromContext(r.Context())
	if !ok {
		panic("auth.MustPrincipal used on an unprotected route")
	}
	return p
}

// Require only lets a request through with a valid access token of one of the given kinds, from a
// session that has not been signed out. For admins, roles (if given) limit which admin roles may
// call the route; the owner may call every admin route.
func (t *Tokens) Require(kinds []string, adminRoles ...string) httpx.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
			if !ok || raw == "" {
				httpx.WriteError(w, r, httpx.Unauthorized("Please sign in."))
				return
			}
			p, err := t.Parse(raw)
			if err != nil || t.sessionRevoked(r.Context(), p) {
				httpx.WriteError(w, r, httpx.Unauthorized("Your session has ended. Please sign in again."))
				return
			}
			if !slices.Contains(kinds, p.Kind) {
				httpx.WriteError(w, r, httpx.Forbidden("You are not allowed to do this."))
				return
			}
			if p.Kind == KindAdmin && len(adminRoles) > 0 && p.Role != RoleOwner && !slices.Contains(adminRoles, p.Role) {
				httpx.WriteError(w, r, httpx.Forbidden("Your admin role does not allow this."))
				return
			}
			next.ServeHTTP(w, r.WithContext(WithPrincipal(r.Context(), p)))
		})
	}
}

// Check parses an access token and refuses it if its session was signed out or it is a set-up pass.
// It is used by connections that do not go through Require, such as the WebSocket, and also
// returns when the token expires so a long connection can insist on a fresh token in time (a
// signed-out session cannot get one, so the connection ends within one token lifetime).
func (t *Tokens) Check(ctx context.Context, raw string) (Principal, time.Time, error) {
	p, expires, err := t.parseWithExpiry(raw)
	if err != nil {
		return Principal{}, time.Time{}, err
	}
	if p.Kind == KindAdminSetup || t.sessionRevoked(ctx, p) {
		return Principal{}, time.Time{}, errors.New("session ended")
	}
	return p, expires, nil
}
