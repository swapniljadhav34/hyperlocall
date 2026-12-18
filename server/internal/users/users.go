// Package users holds a person's own account: profile, delivery addresses (with confidence and a
// Plus Code), consents, data export, and account deletion (DPDP Act 2023 and DPDP Rules 2025:
// in-app export and deletion, consent records, retention). (Lawyer)
//
// Every route here acts only on the signed-in person's own data; ids from the URL are always
// checked against the caller, so nobody can read or change another person's address.
package users

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/settings"
)

// init registers the privacy settings.
func init() {
	settings.Register(
		settings.Def{Key: "privacy.delete_hold_days", Group: "Privacy", Kind: settings.KindNumber, Unit: "days", Default: "30", Min: 0, Max: 3650,
			Label: "Keep a closed account's personal data for", Help: "After a person deletes their account, their name, phone and addresses are erased after this many days. Records the law requires (invoices, tax) are kept without the personal details. (Lawyer)"},
		settings.Def{Key: "privacy.request_due_days", Group: "Privacy", Kind: settings.KindNumber, Unit: "days", Default: "30", Min: 1, Max: 90,
			Label: "Answer data requests within", Help: "Deadline shown on the console's Privacy page. (Lawyer)"},
		settings.Def{Key: "privacy.exports_per_day", Group: "Privacy", Kind: settings.KindNumber, Default: "3", Min: 1, Max: 20,
			Label: "Data downloads per person per day", Help: ""},
		settings.Def{Key: "privacy.notice_version", Group: "Privacy", Kind: settings.KindText, Default: "2026-11-01", MaxLength: 40,
			Pattern: `^[A-Za-z0-9._-]{1,40}$`, PatternHelp: "a short version label such as 2026-11-01",
			Label: "Current privacy notice version", Help: "Consents record the version the person saw. Change it when the lawyer updates the notice. (Lawyer)"},
	)
}

// Exporter returns one part of a person's data for their download (for example their orders).
// Modules register exporters for the data they own.
type Exporter func(ctx context.Context, q db.Querier, userID string) (any, error)

// Blocker returns a plain reason why an account cannot be deleted right now (for example an order
// on its way, or unpaid dues), or "" when nothing blocks it.
type Blocker func(ctx context.Context, q db.Querier, userID string) (string, error)

// hooks holds what other modules registered.
var hooks = struct {
	mu        sync.RWMutex
	exporters map[string]Exporter
	blockers  []Blocker
}{exporters: map[string]Exporter{}}

// RegisterExporter adds a part to the data download, saved as name.json in the ZIP.
func RegisterExporter(name string, e Exporter) {
	hooks.mu.Lock()
	defer hooks.mu.Unlock()
	if _, dup := hooks.exporters[name]; dup {
		panic("users: duplicate exporter " + name)
	}
	hooks.exporters[name] = e
}

// RegisterDeletionBlocker adds a check that can stop an account deletion.
func RegisterDeletionBlocker(b Blocker) {
	hooks.mu.Lock()
	defer hooks.mu.Unlock()
	hooks.blockers = append(hooks.blockers, b)
}

// Service serves the account routes.
type Service struct {
	// Pool is the database.
	Pool *pgxpool.Pool
	// Tokens checks sign-in and signs out sessions on deletion.
	Tokens *auth.Tokens
	// OTP checks the fresh code required to delete an account.
	OTP *auth.OTPService
	// Limiter applies per-person limits.
	Limiter *httpx.Limiter
	// Settings holds the privacy settings.
	Settings *settings.Store
	// TrustProxy makes ClientIP read X-Forwarded-For (behind Caddy only).
	TrustProxy bool
}

// Routes registers the endpoints. Profile, consents, export and deletion are open to every
// phone app (it is one account); addresses are for the customer app.
func (s *Service) Routes(mux *http.ServeMux) {
	person := s.Tokens.Require([]string{auth.KindCustomer, auth.KindPartner, auth.KindPilot})
	mux.Handle("GET /v1/me", person(http.HandlerFunc(s.getMe)))
	mux.Handle("PATCH /v1/me", person(http.HandlerFunc(s.updateMe)))
	mux.Handle("GET /v1/me/consents", person(http.HandlerFunc(s.listConsents)))
	mux.Handle("POST /v1/me/consents", person(http.HandlerFunc(s.saveConsent)))
	mux.Handle("GET /v1/me/export", person(http.HandlerFunc(s.export)))
	mux.Handle("POST /v1/me/delete/code", person(http.HandlerFunc(s.sendDeleteCode)))
	mux.Handle("POST /v1/me/delete", person(http.HandlerFunc(s.deleteAccount)))

	customer := s.Tokens.Require([]string{auth.KindCustomer})
	mux.Handle("GET /v1/me/addresses", customer(http.HandlerFunc(s.listAddresses)))
	mux.Handle("POST /v1/me/addresses", customer(http.HandlerFunc(s.createAddress)))
	mux.Handle("PATCH /v1/me/addresses/{id}", customer(http.HandlerFunc(s.updateAddress)))
	mux.Handle("DELETE /v1/me/addresses/{id}", customer(http.HandlerFunc(s.deleteAddress)))
}

// ---------------------------------------------------------------- profile

// Profile is a person's own account details.
type Profile struct {
	ID        string    `json:"id"`
	Phone     string    `json:"phone"`
	Name      string    `json:"name"`
	Email     string    `json:"email"`
	Language  string    `json:"language"`
	CreatedAt time.Time `json:"created_at"`
}

// loadProfile reads the person's profile.
func loadProfile(ctx context.Context, q db.Querier, userID string) (Profile, error) {
	var p Profile
	var phone *string
	err := q.QueryRow(ctx, `SELECT id, phone, name, email, language, created_at FROM users WHERE id = $1 AND deleted_at IS NULL`, userID).
		Scan(&p.ID, &phone, &p.Name, &p.Email, &p.Language, &p.CreatedAt)
	if phone != nil {
		p.Phone = *phone
	}
	if db.IsNoRows(err) {
		return p, httpx.NotFound("Account not found.")
	}
	return p, err
}

// getMe returns the caller's profile.
func (s *Service) getMe(w http.ResponseWriter, r *http.Request) {
	p, err := loadProfile(r.Context(), s.Pool, auth.MustPrincipal(r).ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	// personalise is the person's choice for private signals, else the default (DPDP consent).
	var on *bool
	if err := s.Pool.QueryRow(r.Context(), `SELECT personalise FROM users WHERE id::text = $1`, auth.MustPrincipal(r).ID).Scan(&on); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	personalise := s.Settings.Bool("signals.personalise_default")
	if on != nil {
		personalise = *on
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"profile": p, "personalise": personalise})
}

// updateMe changes the caller's name, email or language. The phone number is the sign-in and is
// not changed here.
func (s *Service) updateMe(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name     *string `json:"name"`
		Email    *string `json:"email"`
		Language *string `json:"language"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	userID := auth.MustPrincipal(r).ID
	cur, err := loadProfile(r.Context(), s.Pool, userID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var v httpx.Validator
	if req.Name != nil {
		cur.Name = v.Text("name", *req.Name, 0, 100)
	}
	if req.Email != nil {
		cur.Email = strings.ToLower(v.Text("email", *req.Email, 0, 254))
		v.Check(cur.Email == "" || (strings.Count(cur.Email, "@") == 1 && !strings.ContainsAny(cur.Email, " \t")), "email", "must be an email address")
	}
	if req.Language != nil {
		cur.Language = *req.Language
		v.Check(cur.Language == "en" || cur.Language == "hi" || cur.Language == "mr", "language", "must be en, hi or mr")
	}
	if err := v.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if _, err := s.Pool.Exec(r.Context(), `UPDATE users SET name = $2, email = $3, language = $4 WHERE id = $1 AND deleted_at IS NULL`,
		userID, cur.Name, cur.Email, cur.Language); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"profile": cur})
}

// ---------------------------------------------------------------- consents

// consentPurposes are the things a person can agree to, and whether each can be withdrawn here.
// health_data is the explicit consent to keep prescriptions (DPDP: health data). (Lawyer)
var consentPurposes = map[string]bool{"terms": false, "privacy": false, "location": true, "marketing": true, "whatsapp": true, "notifications": true,
	"health_data": true}

// Consent is the current state of one consent.
type Consent struct {
	Purpose       string    `json:"purpose"`
	Granted       bool      `json:"granted"`
	NoticeVersion string    `json:"notice_version"`
	At            time.Time `json:"at"`
}

// CurrentConsents returns the newest state of each consent the person has answered.
func CurrentConsents(ctx context.Context, q db.Querier, userID string) ([]Consent, error) {
	rows, err := q.Query(ctx, `SELECT DISTINCT ON (purpose) purpose, granted, notice_version, created_at
		FROM consents WHERE user_id = $1 ORDER BY purpose, id DESC`, userID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Consent, error) {
		var c Consent
		return c, row.Scan(&c.Purpose, &c.Granted, &c.NoticeVersion, &c.At)
	})
}

// HasConsent reports whether the person's newest answer for purpose is "yes" (no answer = no).
func HasConsent(ctx context.Context, q db.Querier, userID, purpose string) (bool, error) {
	var granted bool
	err := q.QueryRow(ctx, `SELECT granted FROM consents WHERE user_id = $1 AND purpose = $2 ORDER BY id DESC LIMIT 1`, userID, purpose).Scan(&granted)
	if db.IsNoRows(err) {
		return false, nil
	}
	return granted, err
}

// listConsents returns the caller's consents and the current notice version.
func (s *Service) listConsents(w http.ResponseWriter, r *http.Request) {
	list, err := CurrentConsents(r.Context(), s.Pool, auth.MustPrincipal(r).ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if list == nil {
		list = []Consent{}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"consents": list, "notice_version": s.Settings.Text("privacy.notice_version")})
}

// saveConsent records a new answer. Withdrawing is as easy as agreeing: the same one call.
func (s *Service) saveConsent(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Purpose string `json:"purpose"`
		Granted bool   `json:"granted"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	withdrawable, known := consentPurposes[req.Purpose]
	if !known {
		httpx.WriteError(w, r, httpx.Unprocessable("invalid_purpose", "Unknown consent."))
		return
	}
	if !req.Granted && !withdrawable {
		// Terms and privacy are the basis of the account itself; withdrawing them means closing it.
		httpx.WriteError(w, r, httpx.Unprocessable("close_account_instead", "To withdraw this, delete your account from Settings."))
		return
	}
	p := auth.MustPrincipal(r)
	version := s.Settings.Text("privacy.notice_version")
	if _, err := s.Pool.Exec(r.Context(), `INSERT INTO consents (user_id, purpose, granted, notice_version, app) VALUES ($1, $2, $3, $4, $5)`,
		p.ID, req.Purpose, req.Granted, version, p.Kind); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"consent": Consent{Purpose: req.Purpose, Granted: req.Granted, NoticeVersion: version, At: time.Now()}})
}

// ---------------------------------------------------------------- export

// export streams a ZIP of JSON files with everything the platform holds about the caller.
func (s *Service) export(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	if !s.Limiter.Allow(r.Context(), "export:"+p.ID, int(s.Settings.Int("privacy.exports_per_day")), 24*time.Hour) {
		httpx.WriteError(w, r, httpx.TooMany("You can download your data a few times a day. Please try again tomorrow."))
		return
	}
	parts, err := s.collectExport(r.Context(), p.ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if _, err := s.Pool.Exec(r.Context(), `INSERT INTO data_requests (user_id, kind, status, due_at, completed_at, note)
		VALUES ($1, 'export', 'done', now(), now(), 'self-service download')`, p.ID); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "application/zip")
	h.Set("Content-Disposition", `attachment; filename="hyperlocall-my-data.zip"`)
	w.WriteHeader(http.StatusOK)
	if err := writeZip(w, parts); err != nil {
		slog.ErrorContext(r.Context(), "writing a data export failed", "err", err)
	}
}

// collectExport gathers every part of a person's data.
func (s *Service) collectExport(ctx context.Context, userID string) (map[string]any, error) {
	profile, err := loadProfile(ctx, s.Pool, userID)
	if err != nil {
		return nil, err
	}
	addresses, err := listAddresses(ctx, s.Pool, userID)
	if err != nil {
		return nil, err
	}
	rows, err := s.Pool.Query(ctx, `SELECT purpose, granted, notice_version, app, created_at FROM consents WHERE user_id = $1 ORDER BY id`, userID)
	if err != nil {
		return nil, err
	}
	consentHistory, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var purpose, version, app string
		var granted bool
		var at time.Time
		err := row.Scan(&purpose, &granted, &version, &app, &at)
		return map[string]any{"purpose": purpose, "granted": granted, "notice_version": version, "app": app, "at": at}, err
	})
	if err != nil {
		return nil, err
	}
	parts := map[string]any{
		"profile":   profile,
		"addresses": addresses,
		"consents":  consentHistory,
		"about":     map[string]string{"made_at": time.Now().Format(time.RFC3339), "note": "Everything HyperLocall holds about you, as JSON files."},
	}
	hooks.mu.RLock()
	defer hooks.mu.RUnlock()
	for name, e := range hooks.exporters {
		part, err := e(ctx, s.Pool, userID)
		if err != nil {
			return nil, fmt.Errorf("export %s: %w", name, err)
		}
		parts[name] = part
	}
	return parts, nil
}

// writeZip writes each part as name.json into a ZIP.
func writeZip(w http.ResponseWriter, parts map[string]any) error {
	zw := zip.NewWriter(w)
	for name, part := range parts {
		f, err := zw.Create(name + ".json")
		if err != nil {
			return err
		}
		enc := json.NewEncoder(f)
		enc.SetIndent("", "  ")
		if err := enc.Encode(part); err != nil {
			return err
		}
	}
	return zw.Close()
}

// ---------------------------------------------------------------- deletion

// purposeDelete is the OTP purpose that confirms an account deletion.
const purposeDelete = "delete_account"

// sendDeleteCode texts a code that confirms the deletion (the same effort as signing up).
func (s *Service) sendDeleteCode(w http.ResponseWriter, r *http.Request) {
	p, err := loadProfile(r.Context(), s.Pool, auth.MustPrincipal(r).ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := s.OTP.Send(r.Context(), p.Phone, purposeDelete, httpx.ClientIP(r, s.TrustProxy)); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"sent": true})
}

// deleteAccount closes the caller's account at once (every app, every device) and schedules the
// erasure of personal data after the legal hold.
func (s *Service) deleteAccount(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code string `json:"code"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	userID := auth.MustPrincipal(r).ID
	p, err := loadProfile(r.Context(), s.Pool, userID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := s.OTP.Verify(r.Context(), p.Phone, purposeDelete, req.Code); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var purgeAfter time.Time
	err = db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		hooks.mu.RLock()
		blockers := append([]Blocker(nil), hooks.blockers...)
		hooks.mu.RUnlock()
		for _, b := range blockers {
			reason, err := b(r.Context(), tx, userID)
			if err != nil {
				return err
			}
			if reason != "" {
				return httpx.Conflict("deletion_blocked", reason)
			}
		}
		hold := time.Duration(s.Settings.Int("privacy.delete_hold_days")) * 24 * time.Hour
		if err := tx.QueryRow(r.Context(), `UPDATE users SET deleted_at = now(), purge_after = now() + $2::interval
			WHERE id = $1 AND deleted_at IS NULL RETURNING purge_after`, userID, fmt.Sprintf("%d seconds", int64(hold.Seconds()))).Scan(&purgeAfter); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `INSERT INTO data_requests (user_id, kind, status, due_at, completed_at, note)
			VALUES ($1, 'delete', 'done', now(), now(), 'account closed; personal data erased after the hold')`, userID); err != nil {
			return err
		}
		return s.Tokens.RevokeEveryApp(r.Context(), tx, userID, auth.ReasonDeleted)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true, "personal_data_erased_after": purgeAfter})
}

// PurgeDue erases the personal data of closed accounts whose hold has ended. It is run daily by a
// background job and returns how many accounts were erased.
func PurgeDue(ctx context.Context, pool *pgxpool.Pool) (int, error) {
	rows, err := pool.Query(ctx, `SELECT id FROM users WHERE purged_at IS NULL AND purge_after IS NOT NULL AND purge_after < now() LIMIT 500`)
	if err != nil {
		return 0, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return 0, err
	}
	n := 0
	for _, id := range ids {
		err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `DELETE FROM addresses WHERE user_id = $1`, id); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `UPDATE users SET phone = NULL, name = '', email = '', blocked_reason = '', purged_at = now()
				WHERE id = $1 AND purged_at IS NULL`, id)
			return err
		})
		if err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}
