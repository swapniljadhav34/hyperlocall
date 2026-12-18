// Package health keeps prescriptions: health data under the DPDP Act 2023 and Rules 2025 (Lawyer:
// consent wording, retention period, breach reporting). It is isolated from identity (KYC) data:
//   - its own database schema "health" (granted separately from "sensitive");
//   - its own key, HEALTH_ENCRYPTION_KEY, so a leak of the KYC key never opens a prescription;
//   - each file sealed and bound to its own row id;
//   - its own append-only access log, which the customer can read (who opened it, when, why);
//   - erasure on request: the sealed file is wiped, the bare record stays for orders that used it.
//
// Medicines that need a prescription are verified by the store's registered pharmacist before the
// order is packed; bookings that need one carry it too.
package health

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/perms"
	"hyperlocall/internal/secretbox"
	"hyperlocall/internal/settings"
	"hyperlocall/internal/upload"
	"hyperlocall/internal/users"
)

// init registers the wording the customer agrees to before a prescription is kept.
func init() {
	settings.Register(settings.Def{Key: "privacy.health_purpose_text", Group: "Privacy", Kind: settings.KindText, MaxLength: 600,
		Default: "I agree that HyperLocall keeps this prescription, encrypted, so the pharmacy I order from can check it. " +
			"Only that pharmacist opens it, every opening is recorded, and I can erase it any time.",
		Label: "Prescription consent wording", Help: "Shown with an unticked box before a prescription is uploaded (DPDP Act 2023, health data). (Lawyer)"})
}

// Service serves the prescription routes.
type Service struct {
	// Pool is the database.
	Pool *pgxpool.Pool
	// Box seals prescriptions with the health key (never the settings or KYC key).
	Box *secretbox.Box
	// Tokens checks sign-in.
	Tokens *auth.Tokens
	// Settings holds the consent wording.
	Settings *settings.Store
	// TrustProxy makes ClientIP read X-Forwarded-For (behind Caddy only).
	TrustProxy bool
}

// maxPerDay is how many prescriptions one customer may upload in 24 hours.
const maxPerDay = 10

// Prescription describes a stored prescription (never its content).
type Prescription struct {
	ID           string     `json:"id"`
	ContentType  string     `json:"content_type"`
	SizeBytes    int        `json:"size_bytes"`
	PatientLabel string     `json:"patient_label"`
	CreatedAt    time.Time  `json:"created_at"`
	ErasedAt     *time.Time `json:"erased_at,omitempty"`
}

// bindTo is the text a prescription's sealed bytes are bound to.
func bindTo(id string) string { return "prescription:" + id }

// Routes registers the endpoints.
func (s *Service) Routes(mux *http.ServeMux) {
	c := s.Tokens.Require([]string{auth.KindCustomer})
	mux.Handle("POST /v1/me/prescriptions", c(http.HandlerFunc(s.upload)))
	mux.Handle("GET /v1/me/prescriptions", c(http.HandlerFunc(s.list)))
	mux.Handle("GET /v1/me/prescriptions/{id}/file", c(http.HandlerFunc(s.ownFile)))
	mux.Handle("GET /v1/me/prescriptions/{id}/access-log", c(http.HandlerFunc(s.accessLog)))
	mux.Handle("DELETE /v1/me/prescriptions/{id}", c(http.HandlerFunc(s.erase)))
	p := s.Tokens.Require([]string{auth.KindPartner})
	mux.Handle("GET /v1/partner/orders/{id}/prescription", p(http.HandlerFunc(s.pharmacistFile)))
	mux.Handle("POST /v1/partner/orders/{id}/prescription/decision", p(http.HandlerFunc(s.decide)))
}

// Put seals and stores a checked prescription file for a customer.
func (s *Service) Put(ctx context.Context, q db.Querier, userID, patientLabel string, f upload.File) (Prescription, error) {
	var id string
	if err := q.QueryRow(ctx, `SELECT gen_random_uuid()::text`).Scan(&id); err != nil {
		return Prescription{}, err
	}
	sealed, err := s.Box.SealBytes(f.Bytes, bindTo(id))
	if err != nil {
		return Prescription{}, err
	}
	sum := sha256.Sum256(f.Bytes)
	var out Prescription
	err = q.QueryRow(ctx, `INSERT INTO health.prescriptions (id, user_id, content_type, size_bytes, sha256, sealed, patient_label)
		VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id::text, content_type, size_bytes, patient_label, created_at`,
		id, userID, f.ContentType, len(f.Bytes), hex.EncodeToString(sum[:]), sealed, patientLabel).
		Scan(&out.ID, &out.ContentType, &out.SizeBytes, &out.PatientLabel, &out.CreatedAt)
	return out, err
}

// Owned reports whether a prescription belongs to a customer and has not been erased (checked before
// it is attached to an order or booking).
func Owned(ctx context.Context, q db.Querier, id, userID string) (bool, error) {
	var ok bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM health.prescriptions WHERE id::text = $1 AND user_id::text = $2 AND erased_at IS NULL)`,
		id, userID).Scan(&ok)
	return ok, err
}

// Reader is who opens a prescription and why (written to the access log).
type Reader struct {
	ActorType, ActorID, Reason, IP string
}

// Open returns a prescription's content after recording the read. userID must be its owner, so a
// caller can only open the prescription of the order it is looking at.
func (s *Service) Open(ctx context.Context, q db.Querier, id, userID string, who Reader) ([]byte, string, error) {
	var sealed []byte
	var contentType string
	err := q.QueryRow(ctx, `SELECT sealed, content_type FROM health.prescriptions WHERE id::text = $1 AND user_id::text = $2 AND erased_at IS NULL`,
		id, userID).Scan(&sealed, &contentType)
	if db.IsNoRows(err) {
		return nil, "", httpx.NotFound("No prescription to show.")
	}
	if err != nil {
		return nil, "", err
	}
	if _, err := q.Exec(ctx, `INSERT INTO health.access_log (prescription_id, actor_type, actor_id, reason, ip) VALUES ($1, $2, $3, $4, $5)`,
		id, who.ActorType, who.ActorID, truncate(who.Reason, 120), who.IP); err != nil {
		return nil, "", err
	}
	plain, err := s.Box.OpenBytes(sealed, bindTo(id))
	if err != nil {
		return nil, "", err
	}
	return plain, contentType, nil
}

// labelPattern is a short patient label ("Self", "Mother"): letters and spaces only, no details.
var labelPattern = regexp.MustCompile(`^[\p{L} ]{0,30}$`)

// upload stores a prescription (multipart "file"; optional form field "patient_label").
func (s *Service) upload(w http.ResponseWriter, r *http.Request) {
	userID := auth.MustPrincipal(r).ID
	var today int
	if err := s.Pool.QueryRow(r.Context(), `SELECT count(*) FROM health.prescriptions WHERE user_id::text = $1 AND created_at > now() - interval '24 hours'`,
		userID).Scan(&today); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if today >= maxPerDay {
		httpx.WriteError(w, r, httpx.TooMany("You uploaded many prescriptions today. Try again tomorrow, or ask support."))
		return
	}
	// Health data is kept only with the customer's explicit, withdrawable consent (DPDP).
	if ok, err := users.HasConsent(r.Context(), s.Pool, userID, "health_data"); err != nil || !ok {
		if err == nil {
			err = httpx.Unprocessable("consent_needed", "Agree to how the prescription is kept first.")
		}
		httpx.WriteError(w, r, err)
		return
	}
	f, fields, err := upload.ReadMultipartDocument(w, r, "file")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	// The body was streamed once, so the label comes from the parsed fields (r.FormValue is empty).
	label := strings.TrimSpace(fields["patient_label"])
	if !labelPattern.MatchString(label) {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_label", "Use a short name like Self or Mother (letters only)."))
		return
	}
	rx, err := s.Put(r.Context(), s.Pool, userID, label, f)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"prescription": rx})
}

// list returns the customer's prescriptions (erased ones show only that they were erased).
func (s *Service) list(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Pool.Query(r.Context(), `SELECT id::text, content_type, size_bytes, patient_label, created_at, erased_at FROM health.prescriptions
		WHERE user_id::text = $1 ORDER BY created_at DESC LIMIT 100`, auth.MustPrincipal(r).ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Prescription, error) {
		var p Prescription
		return p, row.Scan(&p.ID, &p.ContentType, &p.SizeBytes, &p.PatientLabel, &p.CreatedAt, &p.ErasedAt)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if list == nil {
		list = []Prescription{}
	}
	consent, err := users.HasConsent(r.Context(), s.Pool, auth.MustPrincipal(r).ID, "health_data")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	purpose := ""
	if s.Settings != nil {
		purpose = s.Settings.Text("privacy.health_purpose_text")
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"prescriptions": list, "consent_granted": consent, "purpose_text": purpose})
}

// ownFile lets the customer open their own prescription (recorded like any other read).
func (s *Service) ownFile(w http.ResponseWriter, r *http.Request) {
	userID := auth.MustPrincipal(r).ID
	var content []byte
	var contentType string
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		var err error
		content, contentType, err = s.Open(r.Context(), tx, r.PathValue("id"), userID,
			Reader{ActorType: "customer", ActorID: userID, Reason: "own copy", IP: httpx.ClientIP(r, s.TrustProxy)})
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	writeFile(w, contentType, content)
}

// accessLog shows the customer who opened their prescription, when and why (DPDP transparency).
// Readers are named by role only (pharmacist, professional), never by a staff member's details.
func (s *Service) accessLog(w http.ResponseWriter, r *http.Request) {
	userID := auth.MustPrincipal(r).ID
	if ok, err := s.ownedAny(r.Context(), r.PathValue("id"), userID); err != nil || !ok {
		httpx.WriteError(w, r, httpx.NotFound("No such prescription."))
		return
	}
	rows, err := s.Pool.Query(r.Context(), `SELECT actor_type, reason, created_at FROM health.access_log WHERE prescription_id::text = $1
		ORDER BY created_at DESC LIMIT 200`, r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var actor, reason string
		var at time.Time
		err := row.Scan(&actor, &reason, &at)
		return map[string]any{"by": actor, "reason": reason, "at": at}, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"reads": list})
}

// ownedAny reports whether a prescription belongs to a customer (erased or not).
func (s *Service) ownedAny(ctx context.Context, id, userID string) (bool, error) {
	var ok bool
	err := s.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM health.prescriptions WHERE id::text = $1 AND user_id::text = $2)`, id, userID).Scan(&ok)
	return ok, err
}

// erase wipes a prescription's file at the customer's request. A prescription still needed by an
// open order (not yet delivered or cancelled) cannot be erased until that order ends.
func (s *Service) erase(w http.ResponseWriter, r *http.Request) {
	userID := auth.MustPrincipal(r).ID
	id := r.PathValue("id")
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		var erased *time.Time
		err := tx.QueryRow(r.Context(), `SELECT erased_at FROM health.prescriptions WHERE id::text = $1 AND user_id::text = $2 FOR UPDATE`, id, userID).Scan(&erased)
		if db.IsNoRows(err) {
			return httpx.NotFound("No such prescription.")
		}
		if err != nil || erased != nil {
			return err
		}
		var inUse bool
		if err := tx.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM orders WHERE prescription_id::text = $1
			AND status NOT IN ('delivered','rated','settled','cancelled','returned_to_store'))
			OR EXISTS (SELECT 1 FROM bookings b JOIN orders o ON o.id = b.order_id WHERE b.prescription_doc_id::text = $1
			AND o.status NOT IN ('delivered','rated','settled','cancelled'))`, id).Scan(&inUse); err != nil {
			return err
		}
		if inUse {
			return httpx.Conflict("prescription_in_use", "An open order still needs this prescription. You can erase it once the order is done.")
		}
		_, err = tx.Exec(r.Context(), `UPDATE health.prescriptions SET sealed = NULL, size_bytes = 0, erased_at = now() WHERE id::text = $1`, id)
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// orderForPharmacist loads an order of the signed-in store that carries a prescription.
func orderForPharmacist(ctx context.Context, q db.Querier, p auth.Principal, orderID string) (userID, code, rxID, rxStatus, status string, err error) {
	var rx *string
	err = q.QueryRow(ctx, `SELECT user_id::text, code, prescription_id::text, prescription_status, status FROM orders
		WHERE id::text = $1 AND store_id::text = $2 FOR UPDATE`, orderID, p.StoreID).Scan(&userID, &code, &rx, &rxStatus, &status)
	if db.IsNoRows(err) || (err == nil && rx == nil) {
		return "", "", "", "", "", httpx.NotFound("No prescription to show.")
	}
	if err != nil {
		return "", "", "", "", "", err
	}
	return userID, code, *rx, rxStatus, status, nil
}

// pharmacistFile lets the store's owner or manager (the registered pharmacist) read the prescription
// of an open order. Every read is in the access log the customer can see.
func (s *Service) pharmacistFile(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	if err := perms.RequireStoreRole(p, perms.RoleOwner, perms.RoleManager); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var content []byte
	var contentType string
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		userID, code, rx, _, status, err := orderForPharmacist(r.Context(), tx, p, r.PathValue("id"))
		if err != nil {
			return err
		}
		if !openStatus(status) {
			return httpx.NotFound("No prescription to show.")
		}
		content, contentType, err = s.Open(r.Context(), tx, rx, userID,
			Reader{ActorType: "pharmacist", ActorID: p.ID, Reason: "order " + code, IP: httpx.ClientIP(r, s.TrustProxy)})
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	writeFile(w, contentType, content)
}

// openStatus reports whether an order is still being prepared (its prescription may be read).
func openStatus(status string) bool {
	return status == "placed" || status == "accepted" || status == "packing"
}

// decide records the pharmacist's decision on an order's prescription. Body:
// {"approve":true,"pharmacist_reg":"MH-12345","note":""}. A rejected prescription stops the order
// being packed (the store cancels it with the reason; the customer is told). Decided once.
func (s *Service) decide(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	if err := perms.RequireStoreRole(p, perms.RoleOwner, perms.RoleManager); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var in struct {
		Approve       bool   `json:"approve"`
		PharmacistReg string `json:"pharmacist_reg"`
		Note          string `json:"note"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	reg := strings.TrimSpace(in.PharmacistReg)
	if len(reg) < 3 || len(reg) > 40 {
		httpx.WriteError(w, r, httpx.Unprocessable("pharmacist_reg_required", "Enter the registered pharmacist's registration number."))
		return
	}
	if !in.Approve && len(strings.TrimSpace(in.Note)) < 3 {
		httpx.WriteError(w, r, httpx.Unprocessable("reason_required", "Say why the prescription cannot be accepted."))
		return
	}
	decision := "rejected"
	if in.Approve {
		decision = "approved"
	}
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		_, _, rx, rxStatus, status, err := orderForPharmacist(r.Context(), tx, p, r.PathValue("id"))
		if err != nil {
			return err
		}
		if rxStatus != "pending" || !openStatus(status) {
			return httpx.Conflict("already_decided", "This prescription was already checked.")
		}
		// Only a pharmacist HyperLocall has verified for this store may approve: the registration
		// number must match a verified, unexpired pharmacist registration of the store or business.
		if in.Approve {
			ok, err := VerifiedPharmacist(r.Context(), tx, p.StoreID, reg)
			if err != nil {
				return err
			}
			if !ok {
				return httpx.Forbidden("This registration number is not a verified pharmacist of your store. Upload the pharmacist's registration first.")
			}
		}
		if _, err := tx.Exec(r.Context(), `INSERT INTO health.prescription_reviews (prescription_id, order_id, store_id, reviewer_user_id, pharmacist_reg, decision, note)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`, rx, r.PathValue("id"), p.StoreID, p.ID, reg, decision, truncate(in.Note, 300)); err != nil {
			return err
		}
		_, err = tx.Exec(r.Context(), `UPDATE orders SET prescription_status = $2 WHERE id::text = $1`, r.PathValue("id"), decision)
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"prescription_status": decision})
}

// writeFile sends a health file that must never be cached anywhere.
func writeFile(w http.ResponseWriter, contentType string, content []byte) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", "inline")
	_, _ = w.Write(content)
}

// truncate shortens text to at most n characters.
func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		r = r[:n]
	}
	return string(r)
}

// VerifiedPharmacist reports whether reg is a verified, unexpired pharmacist registration of the
// store (or of its business, for every store).
func VerifiedPharmacist(ctx context.Context, q db.Querier, storeID, reg string) (bool, error) {
	var ok bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM partner_licences l JOIN stores st ON st.id::text = $1
		WHERE l.kind = 'pharmacist_registration' AND l.status = 'verified' AND (l.expires_on IS NULL OR l.expires_on > current_date)
		AND (l.store_id = st.id OR (l.store_id IS NULL AND l.partner_id = st.partner_id))
		AND upper(regexp_replace(l.number, '\s', '', 'g')) = upper(regexp_replace($2, '\s', '', 'g')))`, storeID, reg).Scan(&ok)
	return ok, err
}
