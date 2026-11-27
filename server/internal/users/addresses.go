package users

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/geo"
	"hyperlocall/internal/httpx"
)

// maxAddresses is the most saved addresses one person may have.
const maxAddresses = 20

// Address confidence levels (MASTER_PROMPT 3.2).
const (
	ConfidenceHigh   = "high"   // pin confirmed on the map and a precise location
	ConfidenceMedium = "medium" // pin confirmed but rough, or precise but not confirmed
	ConfidenceLow    = "low"    // neither: a landmark is required
)

// Confidence decides how much a pilot can trust an address pin.
//   - high: the customer confirmed the pin on the map, the phone's location was precise (30 m or
//     better, or not given because the pin was placed by hand), and the house or flat is filled in;
//   - medium: the pin was confirmed but the location was rough (up to 100 m), or the location was
//     precise (50 m or better) but the pin was not confirmed;
//   - low: anything else. A low-confidence address needs a landmark.
func Confidence(pinConfirmed bool, accuracyM *int, line1 string) string {
	precise := accuracyM == nil || *accuracyM <= 30
	switch {
	case pinConfirmed && precise && strings.TrimSpace(line1) != "":
		return ConfidenceHigh
	case pinConfirmed && (accuracyM == nil || *accuracyM <= 100):
		return ConfidenceMedium
	case !pinConfirmed && accuracyM != nil && *accuracyM <= 50:
		return ConfidenceMedium
	default:
		return ConfidenceLow
	}
}

// inIndia reports whether a point lies in India's bounding box (a cheap sanity check; the
// serviceable-area check happens against zones when ordering).
func inIndia(p geo.LatLng) bool {
	return p.Lat >= 6.0 && p.Lat <= 37.6 && p.Lng >= 68.0 && p.Lng <= 97.5
}

// Address is a saved address as the apps see it.
type Address struct {
	ID            string    `json:"id"`
	Label         string    `json:"label"`
	ReceiverName  string    `json:"receiver_name"`
	ReceiverPhone string    `json:"receiver_phone"`
	Line1         string    `json:"line1"`
	Line2         string    `json:"line2"`
	Landmark      string    `json:"landmark"`
	City          string    `json:"city"`
	StateCode     string    `json:"state_code"`
	Pincode       string    `json:"pincode"`
	Lat           float64   `json:"lat"`
	Lng           float64   `json:"lng"`
	PlusCode      string    `json:"plus_code"`
	PinConfirmed  bool      `json:"pin_confirmed"`
	GPSAccuracyM  *int      `json:"gps_accuracy_m,omitempty"`
	Confidence    string    `json:"confidence"`
	Instructions  string    `json:"instructions"`
	IsDefault     bool      `json:"is_default"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// addressColumns are the columns read into Address.
const addressColumns = `id, label, receiver_name, receiver_phone, line1, line2, landmark, city, state_code, pincode,
	ST_Y(location::geometry), ST_X(location::geometry), plus_code, pin_confirmed, gps_accuracy_m, confidence, instructions, is_default, updated_at`

// scanAddress reads one Address row.
func scanAddress(row pgx.Row) (Address, error) {
	var a Address
	err := row.Scan(&a.ID, &a.Label, &a.ReceiverName, &a.ReceiverPhone, &a.Line1, &a.Line2, &a.Landmark, &a.City, &a.StateCode, &a.Pincode,
		&a.Lat, &a.Lng, &a.PlusCode, &a.PinConfirmed, &a.GPSAccuracyM, &a.Confidence, &a.Instructions, &a.IsDefault, &a.UpdatedAt)
	return a, err
}

// listAddresses returns a person's saved addresses, default first.
func listAddresses(ctx context.Context, q db.Querier, userID string) ([]Address, error) {
	rows, err := q.Query(ctx, `SELECT `+addressColumns+` FROM addresses WHERE user_id = $1 AND deleted_at IS NULL
		ORDER BY is_default DESC, updated_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Address, error) { return scanAddress(row) })
	if list == nil {
		list = []Address{}
	}
	return list, err
}

// LoadAddress returns one of a person's own addresses (other modules use it when ordering).
// Another person's address id gives "not found".
func LoadAddress(ctx context.Context, q db.Querier, userID, addressID string) (Address, error) {
	a, err := scanAddress(q.QueryRow(ctx, `SELECT `+addressColumns+` FROM addresses
		WHERE id::text = $1 AND user_id = $2 AND deleted_at IS NULL`, addressID, userID))
	if db.IsNoRows(err) {
		return a, httpx.NotFound("Address not found.")
	}
	return a, err
}

// addressInput is the body for creating or changing an address. Pointers mean "not sent".
type addressInput struct {
	Label         *string  `json:"label"`
	ReceiverName  *string  `json:"receiver_name"`
	ReceiverPhone *string  `json:"receiver_phone"`
	Line1         *string  `json:"line1"`
	Line2         *string  `json:"line2"`
	Landmark      *string  `json:"landmark"`
	City          *string  `json:"city"`
	StateCode     *string  `json:"state_code"`
	Pincode       *string  `json:"pincode"`
	Lat           *float64 `json:"lat"`
	Lng           *float64 `json:"lng"`
	PinConfirmed  *bool    `json:"pin_confirmed"`
	GPSAccuracyM  *int     `json:"gps_accuracy_m"`
	Instructions  *string  `json:"instructions"`
	IsDefault     *bool    `json:"is_default"`
}

// apply merges the input into a, validates it, and works out the Plus Code and confidence.
func (in addressInput) apply(a *Address) error {
	var v httpx.Validator
	text := func(dst *string, src *string, field string, min, max int) {
		if src != nil {
			*dst = v.Text(field, *src, min, max)
		}
	}
	text(&a.Label, in.Label, "label", 1, 30)
	text(&a.ReceiverName, in.ReceiverName, "receiver_name", 0, 100)
	text(&a.Line1, in.Line1, "line1", 1, 200)
	text(&a.Line2, in.Line2, "line2", 0, 200)
	text(&a.Landmark, in.Landmark, "landmark", 0, 150)
	text(&a.City, in.City, "city", 0, 80)
	text(&a.Instructions, in.Instructions, "instructions", 0, 300)
	if in.ReceiverPhone != nil {
		a.ReceiverPhone = ""
		if strings.TrimSpace(*in.ReceiverPhone) != "" {
			phone, ok := auth.NormalizePhone(*in.ReceiverPhone)
			v.Check(ok, "receiver_phone", "must be a 10-digit mobile number")
			a.ReceiverPhone = phone
		}
	}
	if in.StateCode != nil {
		a.StateCode = strings.TrimSpace(*in.StateCode)
		v.Check(a.StateCode == "" || (len(a.StateCode) == 2 && a.StateCode >= "01" && a.StateCode <= "38"), "state_code", "must be a two-digit GST state code")
	}
	if in.Pincode != nil {
		a.Pincode = strings.TrimSpace(*in.Pincode)
		v.Check(a.Pincode == "" || (len(a.Pincode) == 6 && a.Pincode[0] != '0' && strings.Trim(a.Pincode, "0123456789") == ""), "pincode", "must be a 6-digit PIN code")
	}
	if in.Lat != nil || in.Lng != nil {
		v.Check(in.Lat != nil && in.Lng != nil, "lat", "send both lat and lng")
		if in.Lat != nil && in.Lng != nil {
			a.Lat, a.Lng = *in.Lat, *in.Lng
		}
	}
	v.Check(inIndia(geo.LatLng{Lat: a.Lat, Lng: a.Lng}), "lat", "the pin must be in India")
	if in.PinConfirmed != nil {
		a.PinConfirmed = *in.PinConfirmed
	}
	if in.GPSAccuracyM != nil {
		v.Check(*in.GPSAccuracyM >= 0 && *in.GPSAccuracyM <= 100_000, "gps_accuracy_m", "must be between 0 and 100000")
		acc := *in.GPSAccuracyM
		a.GPSAccuracyM = &acc
	}
	if in.IsDefault != nil {
		a.IsDefault = *in.IsDefault
	}
	if err := v.Err(); err != nil {
		return err
	}
	// Moving the pin without confirming it again lowers the confidence.
	a.Confidence = Confidence(a.PinConfirmed, a.GPSAccuracyM, a.Line1)
	if a.Confidence == ConfidenceLow && a.Landmark == "" {
		return httpx.Unprocessable("landmark_required", "Please add a landmark near this address so the pilot can find it.")
	}
	code, err := geo.PlusCode(geo.LatLng{Lat: a.Lat, Lng: a.Lng}, 11)
	if err != nil {
		return err
	}
	a.PlusCode = code
	return nil
}

// listAddresses returns the caller's addresses.
func (s *Service) listAddresses(w http.ResponseWriter, r *http.Request) {
	list, err := listAddresses(r.Context(), s.Pool, auth.MustPrincipal(r).ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"addresses": list})
}

// createAddress saves a new address for the caller.
func (s *Service) createAddress(w http.ResponseWriter, r *http.Request) {
	var in addressInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	userID := auth.MustPrincipal(r).ID
	a := Address{Label: "Home"}
	if in.Lat == nil || in.Lng == nil || in.Line1 == nil {
		httpx.WriteError(w, r, httpx.Unprocessable("validation_failed", "lat, lng and line1 are required."))
		return
	}
	if err := in.apply(&a); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var out Address
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		// Lock the person's row so two parallel saves cannot pass the limit or both become default.
		if _, err := tx.Exec(r.Context(), `SELECT 1 FROM users WHERE id = $1 FOR UPDATE`, userID); err != nil {
			return err
		}
		var count int
		if err := tx.QueryRow(r.Context(), `SELECT count(*) FROM addresses WHERE user_id = $1 AND deleted_at IS NULL`, userID).Scan(&count); err != nil {
			return err
		}
		if count >= maxAddresses {
			return httpx.Unprocessable("too_many_addresses", "You can save up to 20 addresses. Please remove one first.")
		}
		if count == 0 {
			a.IsDefault = true // the first address is the default
		}
		if a.IsDefault {
			if _, err := tx.Exec(r.Context(), `UPDATE addresses SET is_default = FALSE WHERE user_id = $1 AND is_default`, userID); err != nil {
				return err
			}
		}
		var err error
		out, err = scanAddress(tx.QueryRow(r.Context(), `INSERT INTO addresses (user_id, label, receiver_name, receiver_phone, line1, line2, landmark,
			city, state_code, pincode, location, plus_code, pin_confirmed, gps_accuracy_m, confidence, instructions, is_default)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10, ST_SetSRID(ST_MakePoint($12,$11),4326)::geography, $13,$14,$15,$16,$17,$18)
			RETURNING `+addressColumns,
			userID, a.Label, a.ReceiverName, a.ReceiverPhone, a.Line1, a.Line2, a.Landmark, a.City, a.StateCode, a.Pincode,
			a.Lat, a.Lng, a.PlusCode, a.PinConfirmed, a.GPSAccuracyM, a.Confidence, a.Instructions, a.IsDefault))
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"address": out})
}

// updateAddress changes one of the caller's own addresses.
func (s *Service) updateAddress(w http.ResponseWriter, r *http.Request) {
	var in addressInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	userID := auth.MustPrincipal(r).ID
	var out Address
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		a, err := scanAddress(tx.QueryRow(r.Context(), `SELECT `+addressColumns+` FROM addresses
			WHERE id::text = $1 AND user_id = $2 AND deleted_at IS NULL FOR UPDATE`, r.PathValue("id"), userID))
		if db.IsNoRows(err) {
			return httpx.NotFound("Address not found.")
		}
		if err != nil {
			return err
		}
		// A moved pin must be confirmed again (unless the app confirms it in the same request).
		if (in.Lat != nil && *in.Lat != a.Lat) || (in.Lng != nil && *in.Lng != a.Lng) {
			if in.PinConfirmed == nil {
				a.PinConfirmed = false
			}
		}
		if err := in.apply(&a); err != nil {
			return err
		}
		if a.IsDefault {
			if _, err := tx.Exec(r.Context(), `UPDATE addresses SET is_default = FALSE WHERE user_id = $1 AND is_default AND id <> $2`, userID, a.ID); err != nil {
				return err
			}
		}
		out, err = scanAddress(tx.QueryRow(r.Context(), `UPDATE addresses SET label=$3, receiver_name=$4, receiver_phone=$5, line1=$6, line2=$7,
			landmark=$8, city=$9, state_code=$10, pincode=$11, location=ST_SetSRID(ST_MakePoint($13,$12),4326)::geography, plus_code=$14,
			pin_confirmed=$15, gps_accuracy_m=$16, confidence=$17, instructions=$18, is_default=$19, updated_at=now()
			WHERE id = $1 AND user_id = $2 RETURNING `+addressColumns,
			a.ID, userID, a.Label, a.ReceiverName, a.ReceiverPhone, a.Line1, a.Line2, a.Landmark, a.City, a.StateCode, a.Pincode,
			a.Lat, a.Lng, a.PlusCode, a.PinConfirmed, a.GPSAccuracyM, a.Confidence, a.Instructions, a.IsDefault))
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"address": out})
}

// deleteAddress hides one of the caller's addresses. Past orders keep their own copy of it.
func (s *Service) deleteAddress(w http.ResponseWriter, r *http.Request) {
	tag, err := s.Pool.Exec(r.Context(), `UPDATE addresses SET deleted_at = now(), is_default = FALSE
		WHERE id::text = $1 AND user_id = $2 AND deleted_at IS NULL`, r.PathValue("id"), auth.MustPrincipal(r).ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.WriteError(w, r, httpx.NotFound("Address not found."))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
