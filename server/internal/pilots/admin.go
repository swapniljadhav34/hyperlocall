package pilots

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/perms"
	"hyperlocall/internal/vault"
)

// adminRoutes registers the console's pilot pages.
func (s *Service) adminRoutes(mux *http.ServeMux) {
	review := perms.AdminRoute(s.Tokens, perms.AdminPilotsReview)
	tier := perms.AdminRoute(s.Tokens, perms.AdminPilotTier)
	kyc := perms.AdminRoute(s.Tokens, perms.AdminKYCView)
	places := perms.AdminRoute(s.Tokens, perms.AdminPlacesEdit)
	read := perms.AdminRoute(s.Tokens, perms.AdminReadOnly)
	mux.Handle("GET /v1/admin/pilots", read(http.HandlerFunc(s.adminList)))
	mux.Handle("GET /v1/admin/pilots/{id}", read(http.HandlerFunc(s.adminDetail)))
	mux.Handle("POST /v1/admin/pilots/{id}/decision", review(http.HandlerFunc(s.adminDecide)))
	mux.Handle("POST /v1/admin/pilots/{id}/checks", review(http.HandlerFunc(s.adminChecks)))
	mux.Handle("POST /v1/admin/pilots/{id}/tier", tier(http.HandlerFunc(s.adminTier)))
	mux.Handle("PUT /v1/admin/pilots/{id}/pay-terms", perms.AdminRoute(s.Tokens, perms.AdminPilotPay)(http.HandlerFunc(s.adminPayTerms)))
	mux.Handle("POST /v1/admin/pilot-documents/{id}/decision", review(http.HandlerFunc(s.adminDecideDocument)))
	mux.Handle("GET /v1/admin/pilots/{id}/documents/{doc}", kyc(http.HandlerFunc(s.adminOpenDocument)))
	mux.Handle("POST /v1/admin/shift-slots", places(http.HandlerFunc(s.adminCreateSlot)))
}

// adminPilotRow is one pilot in the console table: the pilot plus token balance and checks waiting.
type adminPilotRow struct {
	Pilot
	// TokensPaise is the prepaid token balance; HeldPaise the part on hold for jobs in progress.
	TokensPaise int64 `json:"tokens_paise"`
	HeldPaise   int64 `json:"held_paise"`
	// DocsWaiting counts uploaded documents not yet checked.
	DocsWaiting int `json:"docs_waiting"`
}

// adminList lists pilots, optionally by onboarding state, vehicle and a name search (?q=), submitted
// first, with token balances for the console table.
func (s *Service) adminList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	state, vehicle, search := q.Get("onboarding"), q.Get("vehicle_class"), strings.TrimSpace(q.Get("q"))
	if len(search) > 60 {
		search = search[:60]
	}
	search = strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(search)
	rows, err := s.Pool.Query(r.Context(), `SELECT `+pilotColumns+`, credit_paise,
		coalesce((SELECT sum(h.amount_paise) FROM token_holds h WHERE h.holder_kind = 'pilot' AND h.holder_id = pilots.user_id AND h.status = 'held'), 0)::bigint,
		(SELECT count(*) FROM pilot_documents d WHERE d.pilot_id = pilots.user_id AND d.status = 'submitted')
		FROM pilots WHERE ($1 = '' OR onboarding = $1) AND ($3 = '' OR vehicle_class = $3) AND ($4 = '' OR name ILIKE '%' || $4 || '%')
		ORDER BY (onboarding = 'submitted') DESC, created_at DESC LIMIT $2`, state, httpx.QueryInt(r, "limit", 100, 1, 500), vehicle, search)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (adminPilotRow, error) {
		var p adminPilotRow
		return p, row.Scan(&p.UserID, &p.Name, &p.VehicleClass, &p.Tier, &p.Onboarding, &p.OnboardingNote, &p.CityID,
			&p.HomeZoneID, &p.Status, &p.TrainingDoneAt, &p.HighValueTrainingAt, &p.PoliceVerifiedAt, &p.AccidentCoverUntil, &p.RatingAvgX100,
			&p.DeliveredTrips, &p.SafetyFlags90d, &p.PayoutVPAHint, &p.HomeLat, &p.HomeLng, &p.HeadingHome, &p.DayOnly, &p.ShopToHomeOnly,
			&p.TokensPaise, &p.HeldPaise, &p.DocsWaiting)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"pilots": list})
}

// adminDocument is one uploaded document as listed in the console.
type adminDocument struct {
	ID         string    `json:"id"`
	Kind       string    `json:"kind"`
	NumberHint string    `json:"number_hint"`
	ExpiresOn  *string   `json:"expires_on,omitempty"`
	DocumentID string    `json:"document_id"`
	Status     string    `json:"status"`
	StatusNote string    `json:"status_note"`
	CreatedAt  time.Time `json:"created_at"`
}

// adminDetail shows one pilot with every uploaded document and what is still missing.
func (s *Service) adminDetail(w http.ResponseWriter, r *http.Request) {
	p, err := loadPilot(r.Context(), s.Pool, r.PathValue("id"), false)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	rows, err := s.Pool.Query(r.Context(), `SELECT id, kind, number_hint, to_char(expires_on, 'YYYY-MM-DD'), document_id, status, status_note, created_at
		FROM pilot_documents WHERE pilot_id = $1 ORDER BY created_at DESC`, p.UserID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	docs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (adminDocument, error) {
		var d adminDocument
		return d, row.Scan(&d.ID, &d.Kind, &d.NumberHint, &d.ExpiresOn, &d.DocumentID, &d.Status, &d.StatusNote, &d.CreatedAt)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	required, err := documentStatus(r.Context(), s.Pool, p.UserID, p.VehicleClass)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	missing, err := missingForReview(r.Context(), s.Pool, p)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	terms, err := LoadPayTerms(r.Context(), s.Pool, p.UserID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"pilot": p, "uploads": docs, "required": required, "missing": missing,
		"pro_problems": s.proProblems(p), "pay_terms": terms})
}

// decisionBody is the console's answer on a pilot or document.
type decisionBody struct {
	Decision string `json:"decision"`
	Reason   string `json:"reason"`
}

// readDecision decodes a decision; anything but approve/verify/reinstate needs a reason.
func readDecision(w http.ResponseWriter, r *http.Request, allowed ...string) (decisionBody, bool) {
	var d decisionBody
	if err := httpx.DecodeJSON(w, r, &d); err != nil {
		httpx.WriteError(w, r, err)
		return d, false
	}
	d.Reason = strings.TrimSpace(d.Reason)
	known := false
	for _, a := range allowed {
		known = known || a == d.Decision
	}
	if !known {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_decision", "Decision must be one of: "+strings.Join(allowed, ", ")+"."))
		return d, false
	}
	if d.Decision != "approve" && d.Decision != "verify" && d.Decision != "reinstate" && (len(d.Reason) < 3 || len(d.Reason) > 300) {
		httpx.WriteError(w, r, httpx.Unprocessable("reason_required", "Write the reason (3 to 300 characters); the pilot will see it."))
		return d, false
	}
	return d, true
}

// adminDecide approves, rejects, suspends or reinstates a pilot. Approval needs every required
// document verified and nothing missing.
func (s *Service) adminDecide(w http.ResponseWriter, r *http.Request) {
	d, ok := readDecision(w, r, "approve", "reject", "suspend", "reinstate")
	if !ok {
		return
	}
	a := auth.MustPrincipal(r)
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		p, err := loadPilot(r.Context(), tx, r.PathValue("id"), true)
		if err != nil {
			return err
		}
		next := ""
		switch d.Decision {
		case "approve":
			if p.Onboarding != "submitted" {
				return httpx.Conflict("not_submitted", "Only a submitted pilot can be approved.")
			}
			docs, err := documentStatus(r.Context(), tx, p.UserID, p.VehicleClass)
			if err != nil {
				return err
			}
			for _, doc := range docs {
				if doc.Status != "verified" {
					return httpx.Unprocessable("document_not_verified", "Verify the "+doc.Label+" first.")
				}
			}
			missing, err := missingForReview(r.Context(), tx, p)
			if err != nil {
				return err
			}
			if len(missing) > 0 {
				return httpx.Unprocessable("incomplete", "Still missing: "+strings.Join(missing, ", ")+".")
			}
			next = "approved"
		case "reject":
			if p.Onboarding != "submitted" {
				return httpx.Conflict("not_submitted", "Only a submitted pilot can be rejected.")
			}
			next = "rejected"
		case "suspend":
			next = "suspended"
		case "reinstate":
			if p.Onboarding != "suspended" {
				return httpx.Conflict("not_suspended", "Only a suspended pilot can be reinstated.")
			}
			next = "submitted"
		}
		if _, err := tx.Exec(r.Context(), `UPDATE pilots SET onboarding = $2, onboarding_note = $3, reviewed_by = $4, reviewed_at = now(),
			status = CASE WHEN $2 = 'approved' THEN status ELSE 'offline' END WHERE user_id = $1`, p.UserID, next, d.Reason, a.ID); err != nil {
			return err
		}
		if next == "suspended" {
			if err := s.Tokens.RevokeAll(r.Context(), tx, auth.KindPilot, p.UserID, auth.ReasonBlocked, ""); err != nil {
				return err
			}
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: s.ip(r), Action: d.Decision, Entity: "pilot", EntityID: p.UserID,
			Before: map[string]string{"onboarding": p.Onboarding}, After: map[string]string{"onboarding": next}, Details: map[string]string{"reason": d.Reason}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// adminDecideDocument verifies or rejects one pilot document.
func (s *Service) adminDecideDocument(w http.ResponseWriter, r *http.Request) {
	d, ok := readDecision(w, r, "verify", "reject")
	if !ok {
		return
	}
	a := auth.MustPrincipal(r)
	next := map[string]string{"verify": "verified", "reject": "rejected"}[d.Decision]
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		var pilotID string
		err := tx.QueryRow(r.Context(), `UPDATE pilot_documents SET status = $2, status_note = $3, verified_by = $4,
			verified_at = CASE WHEN $2 = 'verified' THEN now() ELSE NULL END
			WHERE id::text = $1 RETURNING pilot_id::text`, r.PathValue("id"), next, d.Reason, a.ID).Scan(&pilotID)
		if db.IsNoRows(err) {
			return httpx.NotFound("No such document.")
		}
		if err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: s.ip(r), Action: "document_" + d.Decision, Entity: "pilot", EntityID: pilotID,
			Details: map[string]string{"document": r.PathValue("id"), "reason": d.Reason}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// adminOpenDocument returns one pilot document; the reason is required and logged.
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
		content, contentType, err = s.Vault.Open(r.Context(), tx, r.PathValue("doc"), "pilot", r.PathValue("id"),
			vault.Reader{ActorType: auth.KindAdmin, ActorID: a.ID, Reason: reason, IP: s.ip(r)})
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", "attachment")
	w.Header().Set("Content-Length", strconv.Itoa(len(content)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(content)
}

// adminChecks records the police verification and the accident cover end date.
func (s *Service) adminChecks(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PoliceVerified     *bool   `json:"police_verified"`
		AccidentCoverUntil *string `json:"accident_cover_until"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if req.AccidentCoverUntil != nil && *req.AccidentCoverUntil != "" {
		if _, err := time.Parse("2006-01-02", *req.AccidentCoverUntil); err != nil {
			httpx.WriteError(w, r, httpx.Unprocessable("bad_date", "Use a date like 2027-03-31."))
			return
		}
	}
	a := auth.MustPrincipal(r)
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		p, err := loadPilot(r.Context(), tx, r.PathValue("id"), true)
		if err != nil {
			return err
		}
		if req.PoliceVerified != nil {
			if _, err := tx.Exec(r.Context(), `UPDATE pilots SET police_verified_at = CASE WHEN $2 THEN coalesce(police_verified_at, now()) ELSE NULL END
				WHERE user_id = $1`, p.UserID, *req.PoliceVerified); err != nil {
				return err
			}
		}
		if req.AccidentCoverUntil != nil {
			var until *string
			if *req.AccidentCoverUntil != "" {
				until = req.AccidentCoverUntil
			}
			if _, err := tx.Exec(r.Context(), `UPDATE pilots SET accident_cover_until = $2 WHERE user_id = $1`, p.UserID, until); err != nil {
				return err
			}
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: s.ip(r), Action: "update_checks", Entity: "pilot", EntityID: p.UserID,
			After: req})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// proProblems lists why a pilot cannot be made pro yet (MASTER_PROMPT 5.17), using the settings.
func (s *Service) proProblems(p Pilot) []string {
	problems := []string{}
	if p.Onboarding != "approved" {
		problems = append(problems, "not an approved pilot")
	}
	if s.Settings.Bool("pilots.pro_needs_police_check") && p.PoliceVerifiedAt == nil {
		problems = append(problems, "police verification not recorded")
	}
	if int64(p.DeliveredTrips) < s.Settings.Int("pilots.pro_min_trips") {
		problems = append(problems, "not enough delivered trips")
	}
	if int64(p.RatingAvgX100) < s.Settings.Int("pilots.pro_min_rating_x100") {
		problems = append(problems, "rating too low")
	}
	if int64(p.SafetyFlags90d) > s.Settings.Int("pilots.pro_max_flags_90d") {
		problems = append(problems, "too many safety flags in 90 days")
	}
	if p.HighValueTrainingAt == nil {
		problems = append(problems, "high-value handling training not done")
	}
	if s.Settings.Bool("pilots.pro_needs_cover") && (p.AccidentCoverUntil == nil || *p.AccidentCoverUntil <= time.Now().Format("2006-01-02")) {
		problems = append(problems, "no active accident cover")
	}
	return problems
}

// adminTier grants or removes the pro tier. Granting needs every pro check to pass. Body: {"tier":"pro","reason":"..."}.
func (s *Service) adminTier(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Tier   string `json:"tier"`
		Reason string `json:"reason"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if req.Tier != "pro" && req.Tier != "standard" {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_tier", "Tier must be pro or standard."))
		return
	}
	reason := strings.TrimSpace(req.Reason)
	if len(reason) < 3 || len(reason) > 300 {
		httpx.WriteError(w, r, httpx.Unprocessable("reason_required", "Write the reason (3 to 300 characters)."))
		return
	}
	a := auth.MustPrincipal(r)
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		p, err := loadPilot(r.Context(), tx, r.PathValue("id"), true)
		if err != nil {
			return err
		}
		if req.Tier == "pro" {
			if problems := s.proProblems(p); len(problems) > 0 {
				return &httpx.Error{Status: 422, Code: "pro_checks_failed", Message: "Not yet: " + strings.Join(problems, "; ") + ".",
					Details: map[string]any{"problems": problems}}
			}
		}
		if _, err := tx.Exec(r.Context(), `UPDATE pilots SET tier = $2 WHERE user_id = $1`, p.UserID, req.Tier); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: s.ip(r), Action: "set_tier", Entity: "pilot", EntityID: p.UserID,
			Before: map[string]string{"tier": p.Tier}, After: map[string]string{"tier": req.Tier}, Details: map[string]string{"reason": reason}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// adminCreateSlot opens a shift slot in a zone. Body: zone_id, starts_at, ends_at (RFC 3339), capacity.
func (s *Service) adminCreateSlot(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ZoneID   int64     `json:"zone_id"`
		StartsAt time.Time `json:"starts_at"`
		EndsAt   time.Time `json:"ends_at"`
		Capacity int       `json:"capacity"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if !req.EndsAt.After(req.StartsAt) || req.EndsAt.Sub(req.StartsAt) > 16*time.Hour || req.StartsAt.Before(time.Now()) ||
		req.Capacity < 1 || req.Capacity > 1000 {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_slot", "A slot starts in the future, lasts up to 16 hours and has 1 to 1000 places."))
		return
	}
	a := auth.MustPrincipal(r)
	var id int64
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(r.Context(), `INSERT INTO shift_slots (zone_id, starts_at, ends_at, capacity, created_by)
			SELECT id, $2, $3, $4, $5 FROM zones WHERE id = $1 AND is_active RETURNING id`, req.ZoneID, req.StartsAt, req.EndsAt, req.Capacity, a.ID).Scan(&id)
		if db.IsNoRows(err) {
			return httpx.Unprocessable("unknown_zone", "No such active zone.")
		}
		if err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: s.ip(r), Action: "create", Entity: "shift_slot",
			EntityID: strconv.FormatInt(id, 10), After: req})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"slot_id": id})
}
