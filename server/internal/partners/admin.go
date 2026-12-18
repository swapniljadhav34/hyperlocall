package partners

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/perms"
	"hyperlocall/internal/vault"
)

// SellCheck returns a plain reason why a store may not sell right now (for example "prepaid
// credits are below the minimum"), or "" when this check has no objection. Money modules (step 8)
// register their checks.
type SellCheck func(ctx context.Context, q db.Querier, storeID string) (string, error)

// sellChecks holds the registered checks.
var sellChecks struct {
	mu   sync.RWMutex
	list []SellCheck
}

// RegisterSellCheck adds a check that can stop a store from selling.
func RegisterSellCheck(c SellCheck) {
	sellChecks.mu.Lock()
	defer sellChecks.mu.Unlock()
	sellChecks.list = append(sellChecks.list, c)
}

// RefreshCanSell works out again whether a store is visible to customers and saves the answer.
// A store sells only when its business and the store are approved, it has a UPI ID, and no
// registered check objects.
func RefreshCanSell(ctx context.Context, q db.Querier, storeID string) error {
	var partnerStatus, storeStatus, vpa string
	if err := q.QueryRow(ctx, `SELECT p.status, s.status, s.upi_vpa FROM stores s JOIN partners p ON p.id = s.partner_id WHERE s.id::text = $1`,
		storeID).Scan(&partnerStatus, &storeStatus, &vpa); err != nil {
		return err
	}
	reason := ""
	switch {
	case partnerStatus != "approved":
		reason = "business not approved"
	case storeStatus != "approved":
		reason = "store not approved"
	case vpa == "":
		reason = "no UPI ID"
	}
	if reason == "" {
		sellChecks.mu.RLock()
		checks := append([]SellCheck(nil), sellChecks.list...)
		sellChecks.mu.RUnlock()
		for _, c := range checks {
			r, err := c(ctx, q, storeID)
			if err != nil {
				return err
			}
			if r != "" {
				reason = r
				break
			}
		}
	}
	_, err := q.Exec(ctx, `UPDATE stores SET can_sell = $2, sell_block_reason = $3 WHERE id::text = $1`, storeID, reason == "", reason)
	return err
}

// refreshPartnerStores refreshes can_sell for every store of a business.
func refreshPartnerStores(ctx context.Context, q db.Querier, partnerID string) error {
	rows, err := q.Query(ctx, `SELECT id::text FROM stores WHERE partner_id::text = $1`, partnerID)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := RefreshCanSell(ctx, q, id); err != nil {
			return err
		}
	}
	return nil
}

// adminRoutes registers the console's partner pages.
func (s *Service) adminRoutes(mux *http.ServeMux) {
	review := perms.AdminRoute(s.Tokens, perms.AdminPartnersReview)
	kyc := perms.AdminRoute(s.Tokens, perms.AdminKYCView)
	switches := perms.AdminRoute(s.Tokens, perms.AdminStoreSwitches)
	read := perms.AdminRoute(s.Tokens, perms.AdminReadOnly)
	mux.Handle("GET /v1/admin/partners", read(http.HandlerFunc(s.adminList)))
	mux.Handle("GET /v1/admin/partners/{id}", read(http.HandlerFunc(s.adminDetail)))
	mux.Handle("POST /v1/admin/partners/{id}/decision", review(http.HandlerFunc(s.adminDecidePartner)))
	mux.Handle("POST /v1/admin/partners/{id}/kyc/decision", review(http.HandlerFunc(s.adminDecideKYC)))
	mux.Handle("POST /v1/admin/stores/{id}/decision", review(http.HandlerFunc(s.adminDecideStore)))
	mux.Handle("POST /v1/admin/licences/{id}/decision", review(http.HandlerFunc(s.adminDecideLicence)))
	mux.Handle("GET /v1/admin/partners/{id}/documents/{doc}", kyc(http.HandlerFunc(s.adminOpenDocument)))
	mux.Handle("PUT /v1/admin/stores/{id}/permissions", switches(http.HandlerFunc(s.adminSetSwitches)))
}

// partnerRow is one business in the console list.
type partnerRow struct {
	ID           string     `json:"id"`
	Kind         string     `json:"kind"`
	BusinessType string     `json:"business_type"`
	DisplayName  string     `json:"display_name"`
	LegalName    string     `json:"legal_name"`
	Status       string     `json:"status"`
	StatusReason string     `json:"status_reason"`
	SubmittedAt  *time.Time `json:"submitted_at,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	Stores       int        `json:"stores"`
	// The console table's money and licence columns (list only; the detail page has the full set).
	// TokensPaise is the prepaid token balance of all its stores, HeldPaise the part on hold for
	// orders not yet delivered, DuesPaise what its stores owe.
	TokensPaise int64 `json:"tokens_paise"`
	HeldPaise   int64 `json:"held_paise"`
	DuesPaise   int64 `json:"dues_paise"`
	// LicencesWaiting are uploaded licences not yet checked; LicencesExpiring are verified ones
	// that end within 30 days.
	LicencesWaiting  int `json:"licences_waiting"`
	LicencesExpiring int `json:"licences_expiring"`
	// KYCStatus is the PAN/bank check state (penny drop).
	KYCStatus string `json:"kyc_status"`
}

// adminList lists businesses, optionally by status, business type and a name search (?q=), submitted
// first. Each row carries token balances and licence counts for the console table.
func (s *Service) adminList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	status, btype, search := q.Get("status"), q.Get("business_type"), strings.TrimSpace(q.Get("q"))
	if len(search) > 60 {
		search = search[:60]
	}
	rows, err := s.Pool.Query(r.Context(), `SELECT p.id, p.kind, p.business_type, p.display_name, p.legal_name, p.status, p.status_reason,
		p.submitted_at, p.created_at, (SELECT count(*) FROM stores s WHERE s.partner_id = p.id),
		coalesce((SELECT sum(s.credit_paise) FROM stores s WHERE s.partner_id = p.id), 0)::bigint,
		coalesce((SELECT sum(h.amount_paise) FROM token_holds h JOIN stores s ON s.id = h.holder_id
			WHERE h.holder_kind = 'store' AND h.status = 'held' AND s.partner_id = p.id), 0)::bigint,
		coalesce((SELECT sum(s.dues_paise) FROM stores s WHERE s.partner_id = p.id), 0)::bigint,
		(SELECT count(*) FROM partner_licences l WHERE l.partner_id = p.id AND l.status = 'submitted'),
		(SELECT count(*) FROM partner_licences l WHERE l.partner_id = p.id AND l.status = 'verified' AND l.expires_on < current_date + 30),
		coalesce((SELECT k.penny_drop_status FROM partner_kyc k WHERE k.partner_id = p.id), 'not_started')
		FROM partners p WHERE ($1 = '' OR p.status = $1) AND ($3 = '' OR p.business_type = $3)
		  AND ($4 = '' OR p.display_name ILIKE '%' || $4 || '%' OR p.legal_name ILIKE '%' || $4 || '%')
		ORDER BY (p.status = 'submitted') DESC, p.submitted_at NULLS LAST, p.created_at DESC LIMIT $2`,
		status, httpx.QueryInt(r, "limit", 100, 1, 500), btype, escapeLike(search))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (partnerRow, error) {
		var p partnerRow
		return p, row.Scan(&p.ID, &p.Kind, &p.BusinessType, &p.DisplayName, &p.LegalName, &p.Status, &p.StatusReason, &p.SubmittedAt, &p.CreatedAt, &p.Stores,
			&p.TokensPaise, &p.HeldPaise, &p.DuesPaise, &p.LicencesWaiting, &p.LicencesExpiring, &p.KYCStatus)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"partners": list})
}

// escapeLike makes a search text match literally inside ILIKE (no % or _ wildcards from the user).
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(s)
}

// adminDetail shows one business: KYC hints, stores, licences and what its type requires.
func (s *Service) adminDetail(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var p partnerRow
	err := s.Pool.QueryRow(r.Context(), `SELECT id, kind, business_type, display_name, legal_name, status, status_reason, submitted_at, created_at, 0
		FROM partners WHERE id::text = $1`, id).Scan(&p.ID, &p.Kind, &p.BusinessType, &p.DisplayName, &p.LegalName, &p.Status, &p.StatusReason,
		&p.SubmittedAt, &p.CreatedAt, &p.Stores)
	if db.IsNoRows(err) {
		httpx.WriteError(w, r, httpx.NotFound("No such business."))
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	k, err := loadKYC(r, s.Pool, p.ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	rows, err := s.Pool.Query(r.Context(), `SELECT id::text FROM stores WHERE partner_id = $1 ORDER BY created_at`, p.ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	stores := make([]Store, 0, len(ids))
	for _, sid := range ids {
		st, err := LoadStore(r.Context(), s.Pool, sid)
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		stores = append(stores, st)
	}
	lrows, err := s.Pool.Query(r.Context(), `SELECT `+licenceColumns+` FROM partner_licences WHERE partner_id = $1 ORDER BY created_at DESC`, p.ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	licences, err := pgx.CollectRows(lrows, scanLicence)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	req, _, _, err := Requirements(r.Context(), s.Pool, p.BusinessType)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"partner": p, "kyc": k, "stores": stores, "licences": licences, "requirements": req})
}

// decision is the console's answer on a business, store, licence or KYC.
type decision struct {
	Decision string `json:"decision"`
	Reason   string `json:"reason"`
}

// readDecision decodes a decision and checks it is one of the allowed words. A refusal needs a reason.
func readDecision(w http.ResponseWriter, r *http.Request, allowed ...string) (decision, bool) {
	var d decision
	if err := httpx.DecodeJSON(w, r, &d); err != nil {
		httpx.WriteError(w, r, err)
		return d, false
	}
	d.Reason = strings.TrimSpace(d.Reason)
	ok := false
	for _, a := range allowed {
		if d.Decision == a {
			ok = true
		}
	}
	if !ok {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_decision", "Decision must be one of: "+strings.Join(allowed, ", ")+"."))
		return d, false
	}
	if d.Decision != "approve" && d.Decision != "verify" && d.Decision != "reinstate" && len(d.Reason) < 3 {
		httpx.WriteError(w, r, httpx.Unprocessable("reason_required", "Write the reason; the partner will see it."))
		return d, false
	}
	if len(d.Reason) > 300 {
		httpx.WriteError(w, r, httpx.Unprocessable("reason_too_long", "Keep the reason under 300 characters."))
		return d, false
	}
	return d, true
}

// adminDecidePartner approves, rejects, suspends or reinstates a business. Approval needs a
// checked bank account and every required licence verified.
func (s *Service) adminDecidePartner(w http.ResponseWriter, r *http.Request) {
	d, ok := readDecision(w, r, "approve", "reject", "suspend", "reinstate")
	if !ok {
		return
	}
	a := auth.MustPrincipal(r)
	id := r.PathValue("id")
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		var status, businessType, ownerID, penny string
		err := tx.QueryRow(r.Context(), `SELECT p.status, p.business_type, p.owner_user_id, k.penny_drop_status FROM partners p
			JOIN partner_kyc k ON k.partner_id = p.id WHERE p.id::text = $1 FOR UPDATE OF p`, id).Scan(&status, &businessType, &ownerID, &penny)
		if db.IsNoRows(err) {
			return httpx.NotFound("No such business.")
		}
		if err != nil {
			return err
		}
		next := ""
		switch d.Decision {
		case "approve":
			if status != "submitted" {
				return httpx.Conflict("not_submitted", "Only a submitted business can be approved.")
			}
			if penny != "verified" {
				return httpx.Unprocessable("bank_not_verified", "Verify the bank account first.")
			}
			reqs, _, _, err := Requirements(r.Context(), tx, businessType)
			if err != nil {
				return err
			}
			for _, req := range reqs {
				if !req.Required {
					continue
				}
				var n int
				if err := tx.QueryRow(r.Context(), `SELECT count(*) FROM partner_licences WHERE partner_id::text = $1 AND kind = $2 AND status = 'verified'
					AND (expires_on IS NULL OR expires_on > current_date)`, id, req.Kind).Scan(&n); err != nil {
					return err
				}
				if n == 0 {
					return httpx.Unprocessable("licence_not_verified", "Verify the "+req.Label+" first.")
				}
			}
			// Every store of the business that sells food or essentials needs its FSSAI licence.
			var missing int
			if err := tx.QueryRow(r.Context(), `SELECT count(*) FROM stores st WHERE st.partner_id::text = $1
				AND EXISTS (SELECT 1 FROM store_services ss WHERE ss.store_id = st.id AND ss.service_key = ANY($2)) AND NOT `+fssaiValidSQL,
				id, FSSAIServices).Scan(&missing); err != nil {
				return err
			}
			if missing > 0 {
				return errFSSAI
			}
			next = "approved"
		case "reject":
			if status != "submitted" {
				return httpx.Conflict("not_submitted", "Only a submitted business can be rejected.")
			}
			next = "rejected"
		case "suspend":
			if status != "approved" && status != "submitted" {
				return httpx.Conflict("not_live", "Only a live or submitted business can be suspended.")
			}
			next = "suspended"
		case "reinstate":
			if status != "suspended" {
				return httpx.Conflict("not_suspended", "Only a suspended business can be reinstated.")
			}
			next = "submitted" // it is checked again before going live
		}
		if _, err := tx.Exec(r.Context(), `UPDATE partners SET status = $2, status_reason = $3, reviewed_by = $4, reviewed_at = now() WHERE id::text = $1`,
			id, next, d.Reason, a.ID); err != nil {
			return err
		}
		if next == "suspended" {
			// Everyone at the business is signed out of the Partner app at once.
			rows, err := tx.Query(r.Context(), `SELECT DISTINCT user_id::text FROM partner_staff WHERE partner_id::text = $1`, id)
			if err != nil {
				return err
			}
			users, err := pgx.CollectRows(rows, pgx.RowTo[string])
			if err != nil {
				return err
			}
			for _, u := range users {
				if err := s.Tokens.RevokeAll(r.Context(), tx, auth.KindPartner, u, auth.ReasonBlocked, ""); err != nil {
					return err
				}
			}
		}
		if err := refreshPartnerStores(r.Context(), tx, id); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: s.ip(r), Action: d.Decision, Entity: "partner", EntityID: id,
			Before: map[string]string{"status": status}, After: map[string]string{"status": next}, Details: map[string]string{"reason": d.Reason}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// adminDecideKYC marks a bank account verified or failed after a manual check (cancelled cheque).
func (s *Service) adminDecideKYC(w http.ResponseWriter, r *http.Request) {
	d, ok := readDecision(w, r, "verify", "fail")
	if !ok {
		return
	}
	a := auth.MustPrincipal(r)
	id := r.PathValue("id")
	next := map[string]string{"verify": "verified", "fail": "failed"}[d.Decision]
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(r.Context(), `UPDATE partner_kyc SET penny_drop_status = $2, verified_by = $3,
			verified_at = CASE WHEN $2 = 'verified' THEN now() ELSE NULL END
			WHERE partner_id::text = $1 AND account_sealed <> ''`, id, next, a.ID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return httpx.NotFound("This business has no bank account yet.")
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: s.ip(r), Action: "kyc_" + d.Decision, Entity: "partner", EntityID: id,
			Details: map[string]string{"reason": d.Reason}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// adminDecideStore approves, rejects or suspends one store.
func (s *Service) adminDecideStore(w http.ResponseWriter, r *http.Request) {
	d, ok := readDecision(w, r, "approve", "reject", "suspend")
	if !ok {
		return
	}
	a := auth.MustPrincipal(r)
	id := r.PathValue("id")
	next := map[string]string{"approve": "approved", "reject": "rejected", "suspend": "suspended"}[d.Decision]
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		var status, partnerStatus string
		err := tx.QueryRow(r.Context(), `SELECT s.status, p.status FROM stores s JOIN partners p ON p.id = s.partner_id
			WHERE s.id::text = $1 FOR UPDATE OF s`, id).Scan(&status, &partnerStatus)
		if db.IsNoRows(err) {
			return httpx.NotFound("No such store.")
		}
		if err != nil {
			return err
		}
		if d.Decision == "approve" && partnerStatus != "approved" {
			return httpx.Unprocessable("partner_not_approved", "Approve the business first.")
		}
		if d.Decision == "approve" {
			if err := RequireFSSAI(r.Context(), tx, id); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(r.Context(), `UPDATE stores SET status = $2, status_reason = $3, updated_at = now() WHERE id::text = $1`, id, next, d.Reason); err != nil {
			return err
		}
		if err := RefreshCanSell(r.Context(), tx, id); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: s.ip(r), Action: d.Decision, Entity: "store", EntityID: id,
			Before: map[string]string{"status": status}, After: map[string]string{"status": next}, Details: map[string]string{"reason": d.Reason}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// adminDecideLicence verifies or rejects a licence.
func (s *Service) adminDecideLicence(w http.ResponseWriter, r *http.Request) {
	d, ok := readDecision(w, r, "verify", "reject")
	if !ok {
		return
	}
	a := auth.MustPrincipal(r)
	id := r.PathValue("id")
	next := map[string]string{"verify": "verified", "reject": "rejected"}[d.Decision]
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		var partnerID string
		err := tx.QueryRow(r.Context(), `UPDATE partner_licences SET status = $2, status_note = $3, verified_by = $4,
			verified_at = CASE WHEN $2 = 'verified' THEN now() ELSE NULL END
			WHERE id::text = $1 AND status IN ('submitted','verified','rejected') RETURNING partner_id::text`, id, next, d.Reason, a.ID).Scan(&partnerID)
		if db.IsNoRows(err) {
			return httpx.NotFound("No such licence.")
		}
		if err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: s.ip(r), Action: "licence_" + d.Decision, Entity: "partner", EntityID: partnerID,
			Details: map[string]string{"licence_id": id, "reason": d.Reason}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// adminOpenDocument returns one document of a business. The reason (query "reason") is required
// and recorded in the access log with the admin and their address.
func (s *Service) adminOpenDocument(w http.ResponseWriter, r *http.Request) {
	a := auth.MustPrincipal(r)
	reason := strings.TrimSpace(r.URL.Query().Get("reason"))
	if len(reason) < 3 || len(reason) > 200 {
		httpx.WriteError(w, r, httpx.Unprocessable("reason_required", "Say why you are opening this document."))
		return
	}
	var content []byte
	var contentType string
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		var err error
		content, contentType, err = s.Vault.Open(r.Context(), tx, r.PathValue("doc"), "partner", r.PathValue("id"),
			vault.Reader{ActorType: auth.KindAdmin, ActorID: a.ID, Reason: reason, IP: s.ip(r)})
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", contentType)
	h.Set("Content-Disposition", "attachment")
	h.Set("Content-Length", strconv.Itoa(len(content)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(content)
}

// adminSetSwitches changes what managers may do at one store. Body: the switches to set; others keep their value.
func (s *Service) adminSetSwitches(w http.ResponseWriter, r *http.Request) {
	var in map[string]any
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := perms.Validate(in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	a := auth.MustPrincipal(r)
	id := r.PathValue("id")
	var eff map[string]any
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		var raw []byte
		err := tx.QueryRow(r.Context(), `SELECT permissions FROM stores WHERE id::text = $1 FOR UPDATE`, id).Scan(&raw)
		if db.IsNoRows(err) {
			return httpx.NotFound("No such store.")
		}
		if err != nil {
			return err
		}
		saved := map[string]any{}
		_ = json.Unmarshal(raw, &saved)
		before := perms.Effective(saved)
		for k, v := range in {
			saved[k] = v
		}
		next, _ := json.Marshal(saved)
		if _, err := tx.Exec(r.Context(), `UPDATE stores SET permissions = $2, updated_at = now() WHERE id::text = $1`, id, next); err != nil {
			return err
		}
		// Manager powers are read on every request, so the new limits apply at once.
		eff = perms.Effective(saved)
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: s.ip(r), Action: "set_manager_switches", Entity: "store", EntityID: id,
			Before: before, After: eff})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"manager_switches": eff})
}

// init registers the licence rule: a store whose business is missing a valid required licence
// (verified and not expired) does not sell.
func init() {
	RegisterSellCheck(func(ctx context.Context, q db.Querier, storeID string) (string, error) {
		var businessType, partnerID string
		if err := q.QueryRow(ctx, `SELECT p.business_type, p.id::text FROM stores s JOIN partners p ON p.id = s.partner_id WHERE s.id::text = $1`,
			storeID).Scan(&businessType, &partnerID); err != nil {
			return "", err
		}
		reqs, _, _, err := Requirements(ctx, q, businessType)
		if err != nil {
			return "", err
		}
		for _, req := range reqs {
			if !req.Required {
				continue
			}
			var n int
			if err := q.QueryRow(ctx, `SELECT count(*) FROM partner_licences WHERE partner_id::text = $1 AND kind = $2 AND status = 'verified'
				AND (expires_on IS NULL OR expires_on > current_date)`, partnerID, req.Kind).Scan(&n); err != nil {
				return "", err
			}
			if n == 0 {
				return req.Label + " missing or expired", nil
			}
		}
		return "", nil
	})
}

// ExpireDocuments marks licences and pilot documents whose date has passed as expired, notes the
// licences that expire soon (the reminder is sent by the notifications module), and refreshes the
// stores whose licences changed. It runs daily and returns how many licences expired.
func ExpireDocuments(ctx context.Context, pool db.TxStarter) (int, error) {
	expired := 0
	err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `UPDATE partner_licences SET status = 'expired' WHERE status = 'verified' AND expires_on <= current_date
			RETURNING partner_id::text`)
		if err != nil {
			return err
		}
		partnerIDs, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		expired = len(partnerIDs)
		if _, err := tx.Exec(ctx, `UPDATE pilot_documents SET status = 'expired' WHERE status IN ('verified','submitted') AND expires_on <= current_date`); err != nil {
			return err
		}
		// Reminders before expiry are sent by package notify (notify.licence_reminders).
		seen := map[string]bool{}
		for _, id := range partnerIDs {
			if !seen[id] {
				seen[id] = true
				if err := refreshPartnerStores(ctx, tx, id); err != nil {
					return err
				}
			}
		}
		return nil
	})
	return expired, err
}

// StoreGSTIN returns the GSTIN of the business that owns a store ("" when it has none).
func StoreGSTIN(ctx context.Context, q db.Querier, storeID string) (string, error) {
	var gstin string
	err := q.QueryRow(ctx, `SELECT coalesce(k.gstin, '') FROM stores s LEFT JOIN partner_kyc k ON k.partner_id = s.partner_id WHERE s.id::text = $1`, storeID).Scan(&gstin)
	if db.IsNoRows(err) {
		return "", nil
	}
	return gstin, err
}
