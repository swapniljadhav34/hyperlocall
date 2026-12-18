package pilots

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/pricing"
)

// Limits on one pilot's own pay terms: wide enough for a mini truck, narrow enough to catch a typo
// (₹ typed where paise were meant).
const (
	maxTermPaise = 1_000_000 // ₹10,000
	maxFreeM     = 100_000   // 100 km
)

// payTermsRequest is the body of PUT /v1/admin/pilots/{id}/pay-terms. A field left out (null) uses
// the vehicle's pay from the published pricing; all left out clears the pilot's own terms.
type payTermsRequest struct {
	pricing.PilotTerms
	Reason string `json:"reason"`
}

// validatePayTerms checks one pilot's terms and says whether any field is set.
func validatePayTerms(t pricing.PilotTerms) (set bool, err error) {
	for _, v := range []*int64{t.BasePaise, t.PerKmPaise, t.PerExtraStopPaise, t.RouteBonusPaise} {
		if v == nil {
			continue
		}
		set = true
		if *v < 0 || *v > maxTermPaise {
			return false, httpx.Unprocessable("bad_pay", "Each amount must be between ₹0 and ₹10,000.")
		}
	}
	if t.FreeDistanceM != nil {
		set = true
		if *t.FreeDistanceM < 0 || *t.FreeDistanceM > maxFreeM {
			return false, httpx.Unprocessable("bad_distance", "The distance covered by the base pay must be between 0 and 100 km.")
		}
	}
	return set, nil
}

// LoadPayTerms reads a pilot's own pay terms (nil = the vehicle's pay).
func LoadPayTerms(ctx context.Context, q db.Querier, pilotID string) (*pricing.PilotTerms, error) {
	var raw []byte
	err := q.QueryRow(ctx, `SELECT pay_terms FROM pilots WHERE user_id::text = $1`, pilotID).Scan(&raw)
	if db.IsNoRows(err) || (err == nil && len(raw) == 0) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var t pricing.PilotTerms
	if err := json.Unmarshal(raw, &t); err != nil {
		return nil, err
	}
	return &t, nil
}

// adminPayTerms sets or clears one pilot's own pay terms. Offers made from now on use them; jobs
// already offered or accepted keep their pay.
func (s *Service) adminPayTerms(w http.ResponseWriter, r *http.Request) {
	var req payTermsRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	set, err := validatePayTerms(req.PilotTerms)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	reason := strings.TrimSpace(req.Reason)
	if len(reason) < 3 || len(reason) > 300 {
		httpx.WriteError(w, r, httpx.Unprocessable("reason_required", "Write the reason (3 to 300 characters)."))
		return
	}
	var stored any // nil clears the terms
	if set {
		b, err := json.Marshal(req.PilotTerms)
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		stored = string(b)
	}
	a := auth.MustPrincipal(r)
	err = db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		p, err := loadPilot(r.Context(), tx, r.PathValue("id"), true)
		if err != nil {
			return err
		}
		before, err := LoadPayTerms(r.Context(), tx, p.UserID)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `UPDATE pilots SET pay_terms = $2::jsonb WHERE user_id = $1`, p.UserID, stored); err != nil {
			return err
		}
		var after *pricing.PilotTerms
		if set {
			after = &req.PilotTerms
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: s.ip(r), Action: "set_pay_terms", Entity: "pilot", EntityID: p.UserID,
			Before: map[string]any{"pay_terms": before}, After: map[string]any{"pay_terms": after}, Details: map[string]string{"reason": reason}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
