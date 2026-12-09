package partners

// Which services a new business may join (S7). The Admin Master Switch decides: a service that is
// off does not exist for partners (no onboarding option); a testing service is offered only to the
// tester phones the admin listed; a service that still needs HyperLocall's own licence is not
// offered; parcels and transport are done by pilots, not by partners (scrap dealers are the
// exception).

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
)

// BusinessType is one service a business may register for, with what it needs.
type BusinessType struct {
	// Key is the service key (the business type).
	Key string `json:"key"`
	// NameEN, NameHI and NameMR are the service's names.
	NameEN string `json:"name_en"`
	NameHI string `json:"name_hi"`
	NameMR string `json:"name_mr"`
	// SoldAs says how it is sold (product, booking, logistics for scrap).
	SoldAs string `json:"sold_as"`
	// Professional is true for services sold as bookings (a professional, not a shop).
	Professional bool `json:"professional"`
	// Mode is transactional or directory_lead_gen.
	Mode string `json:"mode"`
	// Testing is true while the service is open only to testers.
	Testing bool `json:"testing,omitempty"`
	// Licences are the licences the business must upload.
	Licences json.RawMessage `json:"licences"`
}

// joinableTypes lists the business types the caller (with this phone) may register for.
func joinableTypes(ctx context.Context, q db.Querier, phone string) ([]BusinessType, error) {
	out := []BusinessType{}
	rows, err := q.Query(ctx, `SELECT key, name_en, name_hi, name_mr, sold_as, mode, status, test_phones, needs_platform_licence, licence_confirmed,
		licence_requirements FROM services ORDER BY sort_order, key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var b BusinessType
		var status string
		var testPhones []string
		var needsLicence, confirmed bool
		if err := rows.Scan(&b.Key, &b.NameEN, &b.NameHI, &b.NameMR, &b.SoldAs, &b.Mode, &status, &testPhones, &needsLicence, &confirmed, &b.Licences); err != nil {
			return nil, err
		}
		if !joinable(b.Key, b.SoldAs, status, testPhones, needsLicence, confirmed, phone) {
			continue
		}
		b.Testing = status == "testing"
		b.Professional = b.SoldAs == "booking"
		out = append(out, b)
	}
	return out, rows.Err()
}

// joinable is the switchboard rule for joining one service (see the file comment).
func joinable(key, soldAs, status string, testPhones []string, needsLicence, confirmed bool, phone string) bool {
	if needsLicence && !confirmed {
		return false
	}
	if soldAs == "logistics" && key != "scrap" {
		return false
	}
	switch status {
	case "live":
		return true
	case "testing":
		return phone != "" && slices.Contains(testPhones, phone)
	}
	return false
}

// canJoin reports whether the caller may register a business of this type now.
func canJoin(ctx context.Context, q db.Querier, businessType, phone string) (bool, error) {
	list, err := joinableTypes(ctx, q, phone)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(list, func(b BusinessType) bool { return b.Key == businessType }), nil
}

// callerPhone is the signed-in user's phone ("" when unknown).
func callerPhone(ctx context.Context, q db.Querier, userID string) string {
	var phone *string
	_ = q.QueryRow(ctx, `SELECT phone FROM users WHERE id::text = $1`, userID).Scan(&phone)
	if phone == nil {
		return ""
	}
	return *phone
}

// businessTypes lists the services the caller may register a business for (onboarding).
func (s *Service) businessTypes(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	list, err := joinableTypes(r.Context(), s.Pool, callerPhone(r.Context(), s.Pool, p.ID))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"business_types": list})
}
