// Package partners holds businesses on HyperLocall: retail stores and service professionals,
// their stores, staff and roles, licences, KYC, opening hours, busy mode and holidays, and the
// admin's review. The Partner app's sign-in uses this package's resolver, so a person's role at
// their current store travels inside their token and is re-checked on every refresh.
package partners

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/perms"
	"hyperlocall/internal/secretbox"
	"hyperlocall/internal/settings"
	"hyperlocall/internal/vault"
)

// Service serves the partner and admin routes of this package.
type Service struct {
	// Pool is the database.
	Pool *pgxpool.Pool
	// Tokens checks sign-in and reissues tokens when a partner's context changes.
	Tokens *auth.Tokens
	// OTP sends the fresh code needed to change a store's UPI ID.
	OTP *auth.OTPService
	// Settings holds the KYC settings.
	Settings *settings.Store
	// Vault keeps KYC and licence documents.
	Vault *vault.Vault
	// Box seals PAN and bank account numbers (the sensitive-data box).
	Box *secretbox.Box
	// TrustProxy makes ClientIP read X-Forwarded-For (behind Caddy only).
	TrustProxy bool
}

// ip returns the caller's address.
func (s *Service) ip(r *http.Request) string { return httpx.ClientIP(r, s.TrustProxy) }

// ---------------------------------------------------------------- sign-in resolver

// Resolver signs people in to the Partner app. A person with no business yet signs in to start
// registering; a person who works at several stores starts at the one they used last.
type Resolver struct{}

// membership is one place a person works.
type membership struct {
	PartnerID string
	StoreID   string
	Role      string
}

// activeMembership finds the person's membership to use, preferring wantStore when given.
// Memberships of suspended or rejected businesses and stores do not count.
func activeMembership(ctx context.Context, q db.Querier, userID, wantStore string) (membership, bool, error) {
	var m membership
	var store *string
	err := q.QueryRow(ctx, `SELECT s.partner_id, s.store_id, s.role FROM partner_staff s
		JOIN partners p ON p.id = s.partner_id
		LEFT JOIN stores st ON st.id = s.store_id
		WHERE s.user_id = $1 AND s.is_active AND p.status NOT IN ('suspended','rejected')
		  AND (st.id IS NULL OR st.status NOT IN ('suspended','rejected'))
		  AND ($2 = '' OR s.store_id::text = $2)
		ORDER BY s.last_used_at DESC NULLS LAST, s.created_at LIMIT 1`, userID, wantStore).Scan(&m.PartnerID, &store, &m.Role)
	if db.IsNoRows(err) {
		return m, false, nil
	}
	if store != nil {
		m.StoreID = *store
	}
	return m, err == nil, err
}

// SignIn implements auth.AccountResolver.
func (Resolver) SignIn(ctx context.Context, tx pgx.Tx, userID string) (auth.Principal, error) {
	p := auth.Principal{Kind: auth.KindPartner, ID: userID}
	m, ok, err := activeMembership(ctx, tx, userID, "")
	if err != nil || !ok {
		return p, err // no business yet: the app shows registration
	}
	p.PartnerID, p.StoreID, p.Role = m.PartnerID, m.StoreID, m.Role
	return p, nil
}

// Reload implements auth.AccountResolver: the person's role is read again, and a removed staff
// member or a suspended business loses access at the next refresh.
func (Resolver) Reload(ctx context.Context, q db.Querier, p auth.Principal) (auth.Principal, error) {
	var blocked bool
	var deleted *time.Time
	if err := q.QueryRow(ctx, `SELECT is_blocked, deleted_at FROM users WHERE id = $1`, p.ID).Scan(&blocked, &deleted); err != nil {
		return auth.Principal{}, err
	}
	if blocked || deleted != nil {
		return auth.Principal{}, httpx.Forbidden("account unavailable")
	}
	if p.PartnerID == "" {
		// Still registering: they may have registered (or been added somewhere) since.
		m, ok, err := activeMembership(ctx, q, p.ID, "")
		if err != nil {
			return auth.Principal{}, err
		}
		if ok {
			p.PartnerID, p.StoreID, p.Role = m.PartnerID, m.StoreID, m.Role
		}
		return p, nil
	}
	m, ok, err := activeMembership(ctx, q, p.ID, p.StoreID)
	if err != nil {
		return auth.Principal{}, err
	}
	if !ok || m.PartnerID != p.PartnerID {
		return auth.Principal{}, httpx.Forbidden("no longer works here")
	}
	p.Role = m.Role
	return p, nil
}

// ---------------------------------------------------------------- routes

// Routes registers the Partner app and console routes.
func (s *Service) Routes(mux *http.ServeMux) {
	partner := s.Tokens.Require([]string{auth.KindPartner})
	mux.Handle("POST /v1/partner/register", partner(http.HandlerFunc(s.register)))
	mux.Handle("GET /v1/partner/business-types", partner(http.HandlerFunc(s.businessTypes)))
	mux.Handle("GET /v1/partner/me", partner(http.HandlerFunc(s.me)))
	mux.Handle("POST /v1/partner/switch", partner(http.HandlerFunc(s.switchStore)))
	mux.Handle("POST /v1/partner/submit", partner(http.HandlerFunc(s.submit)))
	mux.Handle("GET /v1/partner/requirements", partner(http.HandlerFunc(s.listRequirements)))

	mux.Handle("POST /v1/partner/stores", partner(http.HandlerFunc(s.createStore)))
	mux.Handle("GET /v1/partner/store", partner(http.HandlerFunc(s.getStore)))
	mux.Handle("PATCH /v1/partner/store", partner(http.HandlerFunc(s.updateStore)))
	mux.Handle("POST /v1/partner/store/open", partner(http.HandlerFunc(s.setOpen)))
	// Owner consent by one-time code for ads, merchant-funded offers and promotions.
	mux.Handle("POST /v1/partner/consents/otp", partner(http.HandlerFunc(s.sendConsentCode)))
	mux.Handle("POST /v1/partner/consents/verify", partner(http.HandlerFunc(s.verifyConsentCode)))
	mux.Handle("GET /v1/partner/consents", partner(http.HandlerFunc(s.consentHistory)))
	mux.Handle("POST /v1/partner/store/busy", partner(http.HandlerFunc(s.setBusy)))
	mux.Handle("PUT /v1/partner/store/holidays", partner(http.HandlerFunc(s.setHolidays)))
	mux.Handle("POST /v1/partner/store/upi/code", partner(http.HandlerFunc(s.sendUPICode)))
	mux.Handle("PUT /v1/partner/store/upi", partner(http.HandlerFunc(s.setUPI)))

	mux.Handle("GET /v1/partner/staff", partner(http.HandlerFunc(s.listStaff)))
	mux.Handle("POST /v1/partner/staff", partner(http.HandlerFunc(s.addStaff)))
	mux.Handle("PATCH /v1/partner/staff/{id}", partner(http.HandlerFunc(s.updateStaff)))
	mux.Handle("PUT /v1/partner/staff/{id}/shifts", partner(http.HandlerFunc(s.setShifts)))

	mux.Handle("POST /v1/partner/documents", partner(http.HandlerFunc(s.uploadDocument)))
	mux.Handle("GET /v1/partner/licences", partner(http.HandlerFunc(s.listLicences)))
	mux.Handle("POST /v1/partner/licences", partner(http.HandlerFunc(s.addLicence)))
	mux.Handle("GET /v1/partner/kyc", partner(http.HandlerFunc(s.getKYC)))
	mux.Handle("PUT /v1/partner/kyc", partner(http.HandlerFunc(s.setKYC)))

	s.adminRoutes(mux)
}

// reissue gives the caller new tokens after their partner context changed (inside the change's
// transaction; the answer is written only after it commits).
func (s *Service) reissue(ctx context.Context, q db.Querier, p auth.Principal, out map[string]any) error {
	pair, err := s.Tokens.Reissue(ctx, q, p)
	if err != nil {
		return err
	}
	out["tokens"] = pair
	return nil
}

// register creates the caller's business (and makes them its owner). Body: kind is worked out from
// the business type; display_name and legal_name are the business's names.
func (s *Service) register(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var req struct {
		BusinessType string `json:"business_type"`
		DisplayName  string `json:"display_name"`
		LegalName    string `json:"legal_name"`
		OwnerName    string `json:"owner_name"`
		// EntityType is the legal form (individual, huf, firm, llp, company, other): it decides the
		// section 194-O exemption. Default individual.
		EntityType string `json:"entity_type"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var v httpx.Validator
	if req.EntityType == "" {
		req.EntityType = "individual"
	}
	v.Check(slices.Contains([]string{"individual", "huf", "firm", "llp", "company", "other"}, req.EntityType), "entity_type",
		"must be individual, huf, firm, llp, company or other")
	_, professional, known, err := Requirements(r.Context(), s.Pool, req.BusinessType)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	// The switchboard decides too: an off service, or a testing one this phone is not listed for, is
	// not on the list (off = invisible), so it cannot be joined by sending its key.
	if known {
		if known, err = canJoin(r.Context(), s.Pool, req.BusinessType, callerPhone(r.Context(), s.Pool, p.ID)); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
	}
	v.Check(known, "business_type", "choose a business type from the list")
	name := v.Text("display_name", req.DisplayName, 2, 80)
	legal := v.Text("legal_name", req.LegalName, 0, 120)
	owner := v.Text("owner_name", req.OwnerName, 0, 100)
	if err := v.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	kind := "store"
	if professional {
		kind = "professional"
	}
	var partnerID string
	out := map[string]any{"kind": kind}
	err = db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		var existing int
		if err := tx.QueryRow(r.Context(), `SELECT count(*) FROM partners WHERE owner_user_id = $1 AND status NOT IN ('rejected')`, p.ID).Scan(&existing); err != nil {
			return err
		}
		if existing >= 3 {
			return httpx.Unprocessable("too_many_businesses", "You already have 3 businesses on HyperLocall. Contact support to add more.")
		}
		if err := tx.QueryRow(r.Context(), `INSERT INTO partners (kind, business_type, display_name, legal_name, owner_user_id, entity_type)
			VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`, kind, req.BusinessType, name, legal, p.ID, req.EntityType).Scan(&partnerID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `INSERT INTO partner_kyc (partner_id) VALUES ($1)`, partnerID); err != nil {
			return err
		}
		// A professional's own membership has no store; a store owner's membership is added with
		// the first store.
		if kind == "professional" {
			if _, err := tx.Exec(r.Context(), `INSERT INTO partner_staff (partner_id, user_id, role, name, added_by, last_used_at)
				VALUES ($1, $2, 'professional', $3, 'self', now())`, partnerID, p.ID, owner); err != nil {
				return err
			}
		}
		p.PartnerID, p.StoreID, p.Role = partnerID, "", perms.RoleOwner
		if kind == "professional" {
			p.Role = perms.RoleProfessional
		}
		out["partner_id"] = partnerID
		return s.reissue(r.Context(), tx, p, out)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, out)
}

// ownerOfPartner reports whether the caller owns the business in their token. Owners of a business
// with no store yet carry role "owner" and no store id.
func (s *Service) ownerOfPartner(ctx context.Context, q db.Querier, p auth.Principal) error {
	if p.Kind != auth.KindPartner || p.PartnerID == "" {
		return httpx.Forbidden("Register your business first.")
	}
	var owner string
	if err := q.QueryRow(ctx, `SELECT owner_user_id FROM partners WHERE id = $1`, p.PartnerID).Scan(&owner); err != nil {
		return err
	}
	if owner != p.ID {
		return httpx.Forbidden("Only the owner can do this.")
	}
	return nil
}

// me returns the caller's businesses, stores and what they may do at the current one.
func (s *Service) me(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	rows, err := s.Pool.Query(r.Context(), `SELECT s.partner_id, coalesce(s.store_id::text, ''), s.role, p.display_name, p.status,
		coalesce(st.name, ''), coalesce(st.status, '')
		FROM partner_staff s JOIN partners p ON p.id = s.partner_id LEFT JOIN stores st ON st.id = s.store_id
		WHERE s.user_id = $1 AND s.is_active ORDER BY p.display_name, st.name`, p.ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	type place struct {
		PartnerID     string `json:"partner_id"`
		StoreID       string `json:"store_id,omitempty"`
		Role          string `json:"role"`
		BusinessName  string `json:"business_name"`
		PartnerStatus string `json:"partner_status"`
		StoreName     string `json:"store_name,omitempty"`
		StoreStatus   string `json:"store_status,omitempty"`
	}
	places, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (place, error) {
		var pl place
		return pl, row.Scan(&pl.PartnerID, &pl.StoreID, &pl.Role, &pl.BusinessName, &pl.PartnerStatus, &pl.StoreName, &pl.StoreStatus)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	// Businesses the caller owns but has not added a store to yet.
	owned, err := s.Pool.Query(r.Context(), `SELECT id, display_name, status, kind FROM partners p WHERE owner_user_id = $1
		AND NOT EXISTS (SELECT 1 FROM partner_staff s WHERE s.partner_id = p.id AND s.user_id = $1)`, p.ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	type draft struct {
		PartnerID string `json:"partner_id"`
		Name      string `json:"business_name"`
		Status    string `json:"partner_status"`
		Kind      string `json:"kind"`
	}
	drafts, err := pgx.CollectRows(owned, func(row pgx.CollectableRow) (draft, error) {
		var d draft
		return d, row.Scan(&d.PartnerID, &d.Name, &d.Status, &d.Kind)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out := map[string]any{"places": places, "businesses_without_store": drafts, "current": p}
	// The current business's type and how its service is sold pick the app's mode (shop, kitchen,
	// service pro, scrap, fleet); the app maps them, so a new service needs no app change.
	if p.PartnerID != "" {
		var bt, soldAs, group string
		if err := s.Pool.QueryRow(r.Context(), `SELECT coalesce(p.business_type, ''), coalesce(sv.sold_as, ''), coalesce(sv.group_key, '')
			FROM partners p LEFT JOIN services sv ON sv.key = p.business_type WHERE p.id::text = $1`, p.PartnerID).Scan(&bt, &soldAs, &group); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		out["business_type"], out["sold_as"], out["service_group"], out["mode"] = bt, soldAs, group, AppMode(bt, soldAs, group)
	}
	if p.StoreID != "" {
		eff, err := perms.StoreEffective(r.Context(), s.Pool, p.StoreID)
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		can := map[string]bool{}
		for key, kind := range perms.Kinds {
			if kind == "bool" {
				ok, _ := perms.Allowed(r.Context(), s.Pool, p, key)
				can[key] = ok
			}
		}
		limit, _ := perms.OfferLimitBP(r.Context(), s.Pool, p)
		out["permissions"], out["manager_switches"], out["offer_limit_bp"] = can, eff, limit
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// switchStore moves the caller to another store they work at (a new token in the same session).
func (s *Service) switchStore(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var req struct {
		StoreID   string `json:"store_id"`
		PartnerID string `json:"partner_id"` // a business without stores yet (owner only)
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out := map[string]any{}
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if req.StoreID == "" && req.PartnerID != "" {
			var owner string
			err := tx.QueryRow(r.Context(), `SELECT owner_user_id FROM partners WHERE id::text = $1 AND status NOT IN ('suspended','rejected')`, req.PartnerID).Scan(&owner)
			if db.IsNoRows(err) || owner != p.ID {
				return httpx.Forbidden("You do not own that business.")
			}
			if err != nil {
				return err
			}
			p.PartnerID, p.StoreID, p.Role = req.PartnerID, "", perms.RoleOwner
			return s.reissue(r.Context(), tx, p, out)
		}
		m, ok, err := activeMembership(r.Context(), tx, p.ID, strings.TrimSpace(req.StoreID))
		if err != nil {
			return err
		}
		if !ok || req.StoreID == "" {
			return httpx.Forbidden("You do not work at that store.")
		}
		if _, err := tx.Exec(r.Context(), `UPDATE partner_staff SET last_used_at = now() WHERE user_id = $1 AND store_id::text = $2`, p.ID, req.StoreID); err != nil {
			return err
		}
		p.PartnerID, p.StoreID, p.Role = m.PartnerID, m.StoreID, m.Role
		return s.reissue(r.Context(), tx, p, out)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// listRequirements returns the licences the caller's business type needs and what is uploaded.
func (s *Service) listRequirements(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	if p.PartnerID == "" {
		httpx.WriteError(w, r, httpx.Forbidden("Register your business first."))
		return
	}
	var businessType string
	if err := s.Pool.QueryRow(r.Context(), `SELECT business_type FROM partners WHERE id = $1`, p.PartnerID).Scan(&businessType); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	req, _, _, err := Requirements(r.Context(), s.Pool, businessType)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if req == nil {
		req = []Requirement{}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"business_type": businessType, "licences": req,
		"note": "HyperLocall checks every document before your business goes live."})
}

// submit sends the business for the admin's review, after checking that everything needed is there.
func (s *Service) submit(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if err := s.ownerOfPartner(r.Context(), tx, p); err != nil {
			return err
		}
		var kind, businessType, status, pan, account string
		if err := tx.QueryRow(r.Context(), `SELECT p.kind, p.business_type, p.status, k.pan_sealed, k.account_sealed
			FROM partners p JOIN partner_kyc k ON k.partner_id = p.id WHERE p.id = $1 FOR UPDATE OF p`, p.PartnerID).
			Scan(&kind, &businessType, &status, &pan, &account); err != nil {
			return err
		}
		if status != "draft" && status != "rejected" {
			return httpx.Conflict("already_submitted", "Your business is already with HyperLocall for review.")
		}
		var missing []string
		if pan == "" {
			missing = append(missing, "PAN")
		}
		if account == "" {
			missing = append(missing, "bank account")
		}
		if kind == "store" {
			var stores int
			if err := tx.QueryRow(r.Context(), `SELECT count(*) FROM stores WHERE partner_id = $1 AND upi_vpa <> ''`, p.PartnerID).Scan(&stores); err != nil {
				return err
			}
			if stores == 0 {
				missing = append(missing, "a store with its UPI ID")
			}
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
			if err := tx.QueryRow(r.Context(), `SELECT count(*) FROM partner_licences WHERE partner_id = $1 AND kind = $2 AND status IN ('submitted','verified')`,
				p.PartnerID, req.Kind).Scan(&n); err != nil {
				return err
			}
			if n == 0 {
				missing = append(missing, req.Label)
			}
		}
		if len(missing) > 0 {
			return &httpx.Error{Status: 422, Code: "incomplete", Message: "Please add: " + strings.Join(missing, ", ") + ".",
				Details: map[string]any{"missing": missing}}
		}
		if _, err := tx.Exec(r.Context(), `UPDATE partners SET status = 'submitted', submitted_at = now(), status_reason = '' WHERE id = $1`, p.PartnerID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `UPDATE stores SET status = 'submitted' WHERE partner_id = $1 AND status IN ('draft','rejected')`, p.PartnerID); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: s.ip(r), Action: "submit", Entity: "partner", EntityID: p.PartnerID})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"status": "submitted", "message": "HyperLocall will check your documents and tell you when you are live."})
}

// AppMode is the partner app's mode for a business (P4): shop, kitchen, service (bookings), scrap
// or fleet. It follows how the service is sold, so a new service needs no app change.
func AppMode(businessType, soldAs, group string) string {
	switch {
	case soldAs == "booking" || soldAs == "rental":
		return "service"
	case soldAs == "logistics" && businessType == "scrap":
		return "scrap"
	case soldAs == "logistics" || soldAs == "ride":
		return "fleet"
	case group == "food":
		return "kitchen"
	}
	return "shop"
}
