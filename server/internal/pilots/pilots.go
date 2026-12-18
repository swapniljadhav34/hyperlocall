// Package pilots holds delivery pilots and drivers: sign-up, vehicles, documents by vehicle class,
// training, home zone, shift slots, going online and offline, the payout UPI ID, the pro tier for
// high-value goods (MASTER_PROMPT 5.17), and the admin's review.
//
// Dispatch, live location, safety checks, Play Integrity, cash and earnings come in step 9.
package pilots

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
	"hyperlocall/internal/geo"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/secretbox"
	"hyperlocall/internal/services"
	"hyperlocall/internal/settings"
	"hyperlocall/internal/upload"
	"hyperlocall/internal/vault"
)

// init registers the pilot settings.
func init() {
	g := "Pro pilots"
	settings.Register(
		settings.Def{Key: "pilots.pro_min_trips", Group: g, Kind: settings.KindNumber, Default: "100", Min: 0, Max: 100_000,
			Label: "Delivered trips before pro", Help: "A pilot needs at least this many delivered trips to be made pro."},
		settings.Def{Key: "pilots.pro_min_rating_x100", Group: g, Kind: settings.KindNumber, Unit: "rating × 100", Default: "460", Min: 0, Max: 500,
			Label: "Lowest rating for pro", Help: "460 means 4.6 stars."},
		settings.Def{Key: "pilots.pro_max_flags_90d", Group: g, Kind: settings.KindNumber, Default: "2", Min: 0, Max: 100,
			Label: "Most safety flags in 90 days for pro", Help: ""},
		settings.Def{Key: "pilots.pro_needs_police_check", Group: g, Kind: settings.KindBool, Default: "true",
			Label: "Pro needs police verification", Help: ""},
		settings.Def{Key: "pilots.pro_needs_cover", Group: g, Kind: settings.KindBool, Default: "true",
			Label: "Pro needs active accident cover", Help: "Turn off only until an insurance partner is signed. (Lawyer)"},
	)
}

// Vehicle classes and the papers each needs (MASTER_PROMPT 6.8).
var vehicleClasses = []string{"bicycle", "bike", "three_wheeler", "mini_truck"}

// docRule is one document a vehicle class needs.
type docRule struct {
	Kind        string `json:"kind"`
	Label       string `json:"label"`
	NeedsExpiry bool   `json:"needs_expiry"`
}

// requiredDocs lists the documents per vehicle class.
var requiredDocs = map[string][]docRule{
	"bicycle": {{"photo", "Your photo", false}, {"id_proof", "Photo ID", false}},
	"bike": {{"photo", "Your photo", false}, {"id_proof", "Photo ID", false}, {"driving_licence", "Driving licence", true},
		{"rc", "Vehicle registration (RC)", false}, {"insurance", "Vehicle insurance", true}, {"puc", "Pollution certificate (PUC)", true}},
	"three_wheeler": {{"photo", "Your photo", false}, {"id_proof", "Photo ID", false}, {"driving_licence", "Transport driving licence", true},
		{"rc", "Vehicle registration (RC)", false}, {"insurance", "Vehicle insurance", true}, {"puc", "Pollution certificate (PUC)", true},
		{"permit", "Goods carriage permit", true}, {"fitness", "Fitness certificate", true}},
	"mini_truck": {{"photo", "Your photo", false}, {"id_proof", "Photo ID", false}, {"driving_licence", "Transport driving licence", true},
		{"rc", "Vehicle registration (RC)", false}, {"insurance", "Vehicle insurance", true}, {"puc", "Pollution certificate (PUC)", true},
		{"permit", "Goods carriage permit", true}, {"fitness", "Fitness certificate", true}},
}

// purposePayoutUPI is the OTP purpose that confirms a payout UPI ID change.
const purposePayoutUPI = "pilot_payout_upi"

// Service serves the pilot and admin routes.
type Service struct {
	// Pool is the database.
	Pool *pgxpool.Pool
	// Tokens checks sign-in.
	Tokens *auth.Tokens
	// OTP sends the code that confirms a payout UPI ID change.
	OTP *auth.OTPService
	// Settings holds the pro-tier rules.
	Settings *settings.Store
	// Vault keeps pilot documents.
	Vault *vault.Vault
	// Box seals the payout UPI ID and the gig-worker id (the sensitive-data box).
	Box *secretbox.Box
	// TrustProxy makes ClientIP read X-Forwarded-For (behind Caddy only).
	TrustProxy bool
	// Catalog says which services' jobs the pilot may get now (off services never listed).
	Catalog *services.Catalog
	// OnStatus runs after a pilot's duty status changed (package delivery forgets the live location
	// of a pilot who went off duty).
	OnStatus func(ctx context.Context, pilotID, status string)
}

// ip returns the caller's address.
func (s *Service) ip(r *http.Request) string { return httpx.ClientIP(r, s.TrustProxy) }

// Resolver signs people in to the Pilot app, opening their pilot record on first sign-in.
type Resolver struct{}

// SignIn implements auth.AccountResolver.
func (Resolver) SignIn(ctx context.Context, tx pgx.Tx, userID string) (auth.Principal, error) {
	var onboarding string
	if err := tx.QueryRow(ctx, `INSERT INTO pilots (user_id) VALUES ($1) ON CONFLICT (user_id) DO UPDATE SET user_id = EXCLUDED.user_id
		RETURNING onboarding`, userID).Scan(&onboarding); err != nil {
		return auth.Principal{}, err
	}
	if onboarding == "suspended" {
		return auth.Principal{}, httpx.Forbidden("This pilot account is paused. Please contact HyperLocall support.")
	}
	return auth.Principal{Kind: auth.KindPilot, ID: userID}, nil
}

// Reload implements auth.AccountResolver.
func (Resolver) Reload(ctx context.Context, q db.Querier, p auth.Principal) (auth.Principal, error) {
	var onboarding string
	var blocked bool
	var deleted *time.Time
	if err := q.QueryRow(ctx, `SELECT p.onboarding, u.is_blocked, u.deleted_at FROM pilots p JOIN users u ON u.id = p.user_id WHERE p.user_id = $1`,
		p.ID).Scan(&onboarding, &blocked, &deleted); err != nil {
		return auth.Principal{}, err
	}
	if onboarding == "suspended" || blocked || deleted != nil {
		return auth.Principal{}, httpx.Forbidden("pilot unavailable")
	}
	return auth.Principal{Kind: auth.KindPilot, ID: p.ID}, nil
}

// Routes registers the Pilot app and console routes.
func (s *Service) Routes(mux *http.ServeMux) {
	pilot := s.Tokens.Require([]string{auth.KindPilot})
	mux.Handle("GET /v1/pilot/me", pilot(http.HandlerFunc(s.me)))
	mux.Handle("PATCH /v1/pilot/me", pilot(http.HandlerFunc(s.updateMe)))
	mux.Handle("GET /v1/pilot/zones", pilot(http.HandlerFunc(s.listZones)))
	mux.Handle("POST /v1/pilot/vehicles", pilot(http.HandlerFunc(s.setVehicle)))
	mux.Handle("POST /v1/pilot/documents", pilot(http.HandlerFunc(s.uploadDocument)))
	mux.Handle("POST /v1/pilot/training/complete", pilot(http.HandlerFunc(s.completeTraining)))
	mux.Handle("POST /v1/pilot/submit", pilot(http.HandlerFunc(s.submit)))
	mux.Handle("POST /v1/pilot/status", pilot(http.HandlerFunc(s.setStatus)))
	mux.Handle("GET /v1/pilot/shift-slots", pilot(http.HandlerFunc(s.listSlots)))
	mux.Handle("POST /v1/pilot/shift-slots/{id}/book", pilot(http.HandlerFunc(s.bookSlot)))
	mux.Handle("DELETE /v1/pilot/shift-slots/{id}/book", pilot(http.HandlerFunc(s.cancelSlot)))
	mux.Handle("POST /v1/pilot/payout-upi/code", pilot(http.HandlerFunc(s.sendPayoutCode)))
	mux.Handle("PUT /v1/pilot/payout-upi", pilot(http.HandlerFunc(s.setPayoutUPI)))
	s.adminRoutes(mux)
}

// Pilot is a pilot's profile as they and the console see it.
type Pilot struct {
	UserID              string     `json:"user_id"`
	Name                string     `json:"name"`
	VehicleClass        string     `json:"vehicle_class"`
	Tier                string     `json:"tier"`
	Onboarding          string     `json:"onboarding"`
	OnboardingNote      string     `json:"onboarding_note"`
	CityID              *int64     `json:"city_id,omitempty"`
	HomeZoneID          *int64     `json:"home_zone_id,omitempty"`
	Status              string     `json:"status"`
	TrainingDoneAt      *time.Time `json:"training_done_at,omitempty"`
	HighValueTrainingAt *time.Time `json:"high_value_training_at,omitempty"`
	PoliceVerifiedAt    *time.Time `json:"police_verified_at,omitempty"`
	AccidentCoverUntil  *string    `json:"accident_cover_until,omitempty"`
	RatingAvgX100       int        `json:"rating_avg_x100"`
	DeliveredTrips      int        `json:"delivered_trips"`
	SafetyFlags90d      int        `json:"safety_flags_90d"`
	PayoutVPAHint       string     `json:"payout_vpa_hint"`
	// HomeLat/HomeLng are where the pilot lives; HeadingHome offers only jobs whose drop is nearer home.
	HomeLat        *float64 `json:"home_lat,omitempty"`
	HomeLng        *float64 `json:"home_lng,omitempty"`
	HeadingHome    bool     `json:"heading_home"`
	DayOnly        bool     `json:"day_only"`
	ShopToHomeOnly bool     `json:"shop_to_home_only"`
}

// pilotColumns are the columns read into Pilot.
const pilotColumns = `user_id, name, vehicle_class, tier, onboarding, onboarding_note, city_id, home_zone_id, status, training_done_at,
	high_value_training_at, police_verified_at, to_char(accident_cover_until, 'YYYY-MM-DD'), rating_avg_x100, delivered_trips, safety_flags_90d, payout_vpa_hint,
	home_lat, home_lng, heading_home, day_only, shop_to_home_only`

// loadPilot reads one pilot.
func loadPilot(ctx context.Context, q db.Querier, userID string, lock bool) (Pilot, error) {
	var p Pilot
	sql := `SELECT ` + pilotColumns + ` FROM pilots WHERE user_id::text = $1`
	if lock {
		sql += ` FOR UPDATE`
	}
	err := q.QueryRow(ctx, sql, userID).Scan(&p.UserID, &p.Name, &p.VehicleClass, &p.Tier, &p.Onboarding, &p.OnboardingNote, &p.CityID,
		&p.HomeZoneID, &p.Status, &p.TrainingDoneAt, &p.HighValueTrainingAt, &p.PoliceVerifiedAt, &p.AccidentCoverUntil, &p.RatingAvgX100,
		&p.DeliveredTrips, &p.SafetyFlags90d, &p.PayoutVPAHint, &p.HomeLat, &p.HomeLng, &p.HeadingHome, &p.DayOnly, &p.ShopToHomeOnly)
	if db.IsNoRows(err) {
		return p, httpx.NotFound("Pilot not found.")
	}
	return p, err
}

// DocStatus is one required document and where it stands.
type DocStatus struct {
	docRule
	Status    string  `json:"status"` // missing, submitted, verified, rejected, expired
	Note      string  `json:"note,omitempty"`
	ExpiresOn *string `json:"expires_on,omitempty"`
}

// documentStatus returns each required document of the pilot's vehicle class with its newest upload.
func documentStatus(ctx context.Context, q db.Querier, pilotID, class string) ([]DocStatus, error) {
	out := []DocStatus{}
	for _, rule := range requiredDocs[class] {
		d := DocStatus{docRule: rule, Status: "missing"}
		var expires *string
		err := q.QueryRow(ctx, `SELECT CASE WHEN expires_on IS NOT NULL AND expires_on <= current_date THEN 'expired' ELSE status END,
			status_note, to_char(expires_on, 'YYYY-MM-DD') FROM pilot_documents
			WHERE pilot_id::text = $1 AND kind = $2 ORDER BY created_at DESC LIMIT 1`, pilotID, rule.Kind).Scan(&d.Status, &d.Note, &expires)
		if err != nil && !db.IsNoRows(err) {
			return nil, err
		}
		d.ExpiresOn = expires
		out = append(out, d)
	}
	return out, nil
}

// vehicleOK reports whether a vehicle of the right class is on file (a bicycle needs no number).
func vehicleOK(ctx context.Context, q db.Querier, pilotID, class string) (bool, error) {
	if class == "bicycle" {
		return true, nil
	}
	var ok bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM vehicles WHERE pilot_id::text = $1 AND is_primary AND class = $2)`, pilotID, class).Scan(&ok)
	return ok, err
}

// me returns the caller's profile, required documents, vehicle state and the services whose
// deliveries they may be offered now (job_types; a switched-off service is never listed).
func (s *Service) me(w http.ResponseWriter, r *http.Request) {
	id := auth.MustPrincipal(r).ID
	p, err := loadPilot(r.Context(), s.Pool, id, false)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	docs, err := documentStatus(r.Context(), s.Pool, id, p.VehicleClass)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	hasVehicle, err := vehicleOK(r.Context(), s.Pool, id, p.VehicleClass)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	jobTypes := []services.JobType{}
	if s.Catalog != nil {
		if jobTypes, err = s.Catalog.PilotJobTypes(r.Context(), id); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"pilot": p, "documents": docs, "vehicle_on_file": hasVehicle, "vehicle_classes": vehicleClasses,
		"job_types": jobTypes})
}

// listZones lists the active zones (in active cities) a pilot may choose as their home zone. Only
// ids and names are sent: the zone shapes stay on the server.
func (s *Service) listZones(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Pool.Query(r.Context(), `SELECT z.id, z.name, c.name FROM zones z JOIN cities c ON c.id = z.city_id
		WHERE z.is_active AND c.is_active ORDER BY c.name, z.name LIMIT 500`)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var id int64
		var zone, city string
		err := row.Scan(&id, &zone, &city)
		return map[string]any{"id": id, "name": zone, "city": city}, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if list == nil {
		list = []map[string]any{}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"zones": list})
}

// updateMe changes the caller's name, vehicle class, city or home zone. Changing the vehicle class
// of an approved pilot sends them back to review (the papers differ).
func (s *Service) updateMe(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name         *string `json:"name"`
		VehicleClass *string `json:"vehicle_class"`
		HomeZoneID   *int64  `json:"home_zone_id"`
		// Ride choices (G11): home point, heading home, day only, shop-to-home only.
		HomeLat        *float64 `json:"home_lat"`
		HomeLng        *float64 `json:"home_lng"`
		HeadingHome    *bool    `json:"heading_home"`
		DayOnly        *bool    `json:"day_only"`
		ShopToHomeOnly *bool    `json:"shop_to_home_only"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	id := auth.MustPrincipal(r).ID
	var out Pilot
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		p, err := loadPilot(r.Context(), tx, id, true)
		if err != nil {
			return err
		}
		var v httpx.Validator
		if req.Name != nil {
			p.Name = v.Text("name", *req.Name, 2, 100)
		}
		if req.VehicleClass != nil && *req.VehicleClass != p.VehicleClass {
			v.Check(slices.Contains(vehicleClasses, *req.VehicleClass), "vehicle_class", "choose bicycle, bike, three_wheeler or mini_truck")
			v.Check(p.Status == "offline", "vehicle_class", "go offline before changing your vehicle")
			p.VehicleClass = *req.VehicleClass
			if p.Onboarding == "approved" {
				p.Onboarding, p.OnboardingNote = "applying", "Vehicle changed: please add the papers for the new vehicle and submit again."
			}
		}
		if (req.HomeLat == nil) != (req.HomeLng == nil) {
			v.Check(false, "home_lat", "send both home_lat and home_lng")
		} else if req.HomeLat != nil {
			v.Check((geo.LatLng{Lat: *req.HomeLat, Lng: *req.HomeLng}).Valid(), "home_lat", "that home location is not valid")
			p.HomeLat, p.HomeLng = req.HomeLat, req.HomeLng
		}
		if req.HeadingHome != nil {
			v.Check(!*req.HeadingHome || p.HomeLat != nil, "heading_home", "set your home location first")
			p.HeadingHome = *req.HeadingHome
		}
		if req.DayOnly != nil {
			p.DayOnly = *req.DayOnly
		}
		if req.ShopToHomeOnly != nil {
			p.ShopToHomeOnly = *req.ShopToHomeOnly
		}
		if err := v.Err(); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `UPDATE pilots SET home_lat = $2, home_lng = $3, heading_home = $4, day_only = $5, shop_to_home_only = $6
			WHERE user_id = $1`, id, p.HomeLat, p.HomeLng, p.HeadingHome, p.DayOnly, p.ShopToHomeOnly); err != nil {
			return err
		}
		if req.HomeZoneID != nil {
			var city int64
			err := tx.QueryRow(r.Context(), `SELECT city_id FROM zones WHERE id = $1 AND is_active`, *req.HomeZoneID).Scan(&city)
			if db.IsNoRows(err) {
				return httpx.Unprocessable("unknown_zone", "Choose one of the listed zones.")
			}
			if err != nil {
				return err
			}
			p.HomeZoneID, p.CityID = req.HomeZoneID, &city
		}
		if _, err := tx.Exec(r.Context(), `UPDATE pilots SET name = $2, vehicle_class = $3, onboarding = $4, onboarding_note = $5,
			home_zone_id = $6, city_id = $7 WHERE user_id = $1`, id, p.Name, p.VehicleClass, p.Onboarding, p.OnboardingNote, p.HomeZoneID, p.CityID); err != nil {
			return err
		}
		out = p
		return nil
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"pilot": out})
}

// setVehicle records the caller's vehicle (it becomes the primary one).
func (s *Service) setVehicle(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Class              string `json:"class"`
		RegistrationNumber string `json:"registration_number"`
		IsElectric         bool   `json:"is_electric"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	reg := strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(req.RegistrationNumber))
	if !slices.Contains(vehicleClasses, req.Class) || (req.Class != "bicycle" && reg == "") {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_vehicle", "Choose the vehicle type and enter its number, like MH12AB1234."))
		return
	}
	id := auth.MustPrincipal(r).ID
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `UPDATE vehicles SET is_primary = FALSE WHERE pilot_id = $1 AND is_primary`, id); err != nil {
			return err
		}
		_, err := tx.Exec(r.Context(), `INSERT INTO vehicles (pilot_id, class, registration_number, is_electric) VALUES ($1, $2, $3, $4)`,
			id, req.Class, reg, req.IsElectric)
		if db.IsUniqueViolation(err, "") {
			return httpx.Conflict("vehicle_taken", "This vehicle number is already registered. Contact support if it is yours.")
		}
		if db.IsCheckViolation(err) {
			return httpx.Unprocessable("bad_vehicle", "That does not look like a vehicle number (for example MH12AB1234).")
		}
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// uploadDocument stores one pilot document. Form fields: file, kind, number (optional, only the
// last 4 characters are kept as a hint), expires_on (when the document needs it).
func (s *Service) uploadDocument(w http.ResponseWriter, r *http.Request) {
	id := auth.MustPrincipal(r).ID
	f, fields, err := upload.ReadMultipartDocument(w, r, "file")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	p, err := loadPilot(r.Context(), s.Pool, id, false)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	kind := strings.TrimSpace(fields["kind"])
	var rule *docRule
	for _, d := range requiredDocs[p.VehicleClass] {
		if d.Kind == kind {
			d := d
			rule = &d
		}
	}
	if rule == nil {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_kind", "This document is not needed for your vehicle."))
		return
	}
	var expires *string
	if e := strings.TrimSpace(fields["expires_on"]); e != "" {
		if _, err := time.Parse("2006-01-02", e); err != nil || e <= time.Now().Format("2006-01-02") {
			httpx.WriteError(w, r, httpx.Unprocessable("bad_expiry", "Enter a future expiry date like 2027-03-31."))
			return
		}
		expires = &e
	} else if rule.NeedsExpiry {
		httpx.WriteError(w, r, httpx.Unprocessable("expiry_required", "Enter the expiry date of this document."))
		return
	}
	hint := strings.ToUpper(strings.TrimSpace(fields["number"]))
	if len(hint) > 4 {
		hint = "…" + hint[len(hint)-4:]
	}
	err = db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		var count int
		if err := tx.QueryRow(r.Context(), `SELECT count(*) FROM pilot_documents WHERE pilot_id = $1`, id).Scan(&count); err != nil {
			return err
		}
		if count >= 60 {
			return httpx.Unprocessable("too_many_documents", "Too many uploads. Contact support.")
		}
		doc, err := s.Vault.Put(r.Context(), tx, "pilot", id, kind, f, "user:"+id)
		if err != nil {
			return err
		}
		_, err = tx.Exec(r.Context(), `INSERT INTO pilot_documents (pilot_id, kind, number_hint, expires_on, document_id) VALUES ($1, $2, $3, $4, $5)`,
			id, kind, hint, expires, doc.ID)
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

// completeTraining records a finished training module: basic or high_value.
func (s *Service) completeTraining(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Module string `json:"module"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	column := map[string]string{"basic": "training_done_at", "high_value": "high_value_training_at"}[req.Module]
	if column == "" {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_module", "Unknown training."))
		return
	}
	// column is one of two fixed names chosen above, never from the request text itself.
	if _, err := s.Pool.Exec(r.Context(), `UPDATE pilots SET `+column+` = coalesce(`+column+`, now()) WHERE user_id = $1`, auth.MustPrincipal(r).ID); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// missingForReview lists what a pilot still lacks before review.
func missingForReview(ctx context.Context, q db.Querier, p Pilot) ([]string, error) {
	var missing []string
	if len(p.Name) < 2 {
		missing = append(missing, "your name")
	}
	if p.HomeZoneID == nil {
		missing = append(missing, "your home zone")
	}
	if p.TrainingDoneAt == nil {
		missing = append(missing, "the basic training")
	}
	ok, err := vehicleOK(ctx, q, p.UserID, p.VehicleClass)
	if err != nil {
		return nil, err
	}
	if !ok {
		missing = append(missing, "your vehicle number")
	}
	docs, err := documentStatus(ctx, q, p.UserID, p.VehicleClass)
	if err != nil {
		return nil, err
	}
	for _, d := range docs {
		if d.Status != "submitted" && d.Status != "verified" {
			missing = append(missing, d.Label)
		}
	}
	return missing, nil
}

// submit sends the caller's application for review.
func (s *Service) submit(w http.ResponseWriter, r *http.Request) {
	id := auth.MustPrincipal(r).ID
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		p, err := loadPilot(r.Context(), tx, id, true)
		if err != nil {
			return err
		}
		if p.Onboarding != "applying" && p.Onboarding != "rejected" {
			return httpx.Conflict("already_submitted", "Your application is already with HyperLocall.")
		}
		missing, err := missingForReview(r.Context(), tx, p)
		if err != nil {
			return err
		}
		if len(missing) > 0 {
			return &httpx.Error{Status: 422, Code: "incomplete", Message: "Please add: " + strings.Join(missing, ", ") + ".",
				Details: map[string]any{"missing": missing}}
		}
		_, err = tx.Exec(r.Context(), `UPDATE pilots SET onboarding = 'submitted', onboarding_note = '' WHERE user_id = $1`, id)
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"onboarding": "submitted"})
}

// setStatus goes online, offline or on a break. Going online needs an approved pilot whose required
// papers are all valid today. Body: {"status": "online"}.
func (s *Service) setStatus(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Status string `json:"status"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if req.Status != "online" && req.Status != "offline" && req.Status != "break" {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_status", "Status must be online, offline or break."))
		return
	}
	id := auth.MustPrincipal(r).ID
	var out Pilot
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		p, err := loadPilot(r.Context(), tx, id, true)
		if err != nil {
			return err
		}
		if req.Status == "online" {
			if p.Onboarding != "approved" {
				return httpx.Forbidden("You can go online once HyperLocall approves your documents.")
			}
			docs, err := documentStatus(r.Context(), tx, id, p.VehicleClass)
			if err != nil {
				return err
			}
			for _, d := range docs {
				if d.Status != "verified" {
					return httpx.Forbidden("Your " + d.Label + " is not valid any more. Upload a new one to go online.")
				}
			}
		}
		if req.Status == "online" {
			for _, check := range onlineChecks {
				why, err := check(r.Context(), tx, id)
				if err != nil {
					return err
				}
				if why != "" {
					return httpx.Forbidden(why)
				}
			}
		}
		if p.Status == req.Status {
			out = p
			return nil
		}
		if _, err := tx.Exec(r.Context(), `UPDATE pilots SET status = $2, status_changed_at = now(),
			heading_home = heading_home AND $2 <> 'offline' WHERE user_id = $1`, id, req.Status); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `INSERT INTO pilot_status_events (pilot_id, status) VALUES ($1, $2)`, id, req.Status); err != nil {
			return err
		}
		out, err = loadPilot(r.Context(), tx, id, false)
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if s.OnStatus != nil {
		s.OnStatus(r.Context(), id, out.Status)
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"pilot": out})
}

// OnlineCheck explains why a pilot may not go online right now ("" = allowed). Other packages
// register checks (package delivery: safety warnings and the daily phone check).
type OnlineCheck func(ctx context.Context, q db.Querier, pilotID string) (string, error)

// onlineChecks are the registered checks, run in order when a pilot goes online.
var onlineChecks []OnlineCheck

// RegisterOnlineCheck adds a check run when a pilot goes online. Call it from an init function.
func RegisterOnlineCheck(c OnlineCheck) { onlineChecks = append(onlineChecks, c) }

// Slot is a shift slot with how many places are left.
type Slot struct {
	ID       int64     `json:"id"`
	ZoneID   int64     `json:"zone_id"`
	StartsAt time.Time `json:"starts_at"`
	EndsAt   time.Time `json:"ends_at"`
	Capacity int       `json:"capacity"`
	Booked   int       `json:"booked"`
	Mine     bool      `json:"mine"`
}

// listSlots lists the next 7 days of shift slots in the caller's home zone.
func (s *Service) listSlots(w http.ResponseWriter, r *http.Request) {
	id := auth.MustPrincipal(r).ID
	rows, err := s.Pool.Query(r.Context(), `SELECT sl.id, sl.zone_id, sl.starts_at, sl.ends_at, sl.capacity,
		(SELECT count(*) FROM shift_bookings b WHERE b.slot_id = sl.id AND b.status = 'booked'),
		EXISTS (SELECT 1 FROM shift_bookings b WHERE b.slot_id = sl.id AND b.pilot_id = $1 AND b.status = 'booked')
		FROM shift_slots sl JOIN pilots p ON p.home_zone_id = sl.zone_id
		WHERE p.user_id = $1 AND sl.ends_at > now() AND sl.starts_at < now() + interval '7 days' ORDER BY sl.starts_at`, id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Slot, error) {
		var sl Slot
		return sl, row.Scan(&sl.ID, &sl.ZoneID, &sl.StartsAt, &sl.EndsAt, &sl.Capacity, &sl.Booked, &sl.Mine)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if list == nil {
		list = []Slot{}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"slots": list})
}

// bookSlot books a place in a slot of the caller's home zone, if one is left.
func (s *Service) bookSlot(w http.ResponseWriter, r *http.Request) {
	slotID, err := httpx.PathInt64(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	id := auth.MustPrincipal(r).ID
	err = db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		var capacity int
		var onboarding string
		// Locking the slot row makes "check the places left, then book" safe against a rush.
		err := tx.QueryRow(r.Context(), `SELECT sl.capacity, p.onboarding FROM shift_slots sl JOIN pilots p ON p.home_zone_id = sl.zone_id
			WHERE sl.id = $1 AND p.user_id = $2 AND sl.starts_at > now() FOR UPDATE OF sl`, slotID, id).Scan(&capacity, &onboarding)
		if db.IsNoRows(err) {
			return httpx.NotFound("No such upcoming slot in your zone.")
		}
		if err != nil {
			return err
		}
		if onboarding != "approved" {
			return httpx.Forbidden("You can book shifts once you are approved.")
		}
		var booked int
		if err := tx.QueryRow(r.Context(), `SELECT count(*) FROM shift_bookings WHERE slot_id = $1 AND status = 'booked' AND pilot_id <> $2`, slotID, id).Scan(&booked); err != nil {
			return err
		}
		if booked >= capacity {
			return httpx.Conflict("slot_full", "This slot is full. Choose another.")
		}
		_, err = tx.Exec(r.Context(), `INSERT INTO shift_bookings (slot_id, pilot_id) VALUES ($1, $2)
			ON CONFLICT (slot_id, pilot_id) DO UPDATE SET status = 'booked'`, slotID, id)
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// cancelSlot cancels the caller's booking (as easy as booking).
func (s *Service) cancelSlot(w http.ResponseWriter, r *http.Request) {
	slotID, err := httpx.PathInt64(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	tag, err := s.Pool.Exec(r.Context(), `UPDATE shift_bookings SET status = 'cancelled' WHERE slot_id = $1 AND pilot_id = $2 AND status = 'booked'`,
		slotID, auth.MustPrincipal(r).ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.WriteError(w, r, httpx.NotFound("You have no booking in this slot."))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// pilotPhone returns the caller's phone.
func (s *Service) pilotPhone(ctx context.Context, id string) (string, error) {
	var phone *string
	if err := s.Pool.QueryRow(ctx, `SELECT phone FROM users WHERE id = $1 AND deleted_at IS NULL`, id).Scan(&phone); err != nil || phone == nil {
		return "", httpx.Forbidden("Account not found.")
	}
	return *phone, nil
}

// sendPayoutCode texts a code to confirm a payout UPI ID change.
func (s *Service) sendPayoutCode(w http.ResponseWriter, r *http.Request) {
	phone, err := s.pilotPhone(r.Context(), auth.MustPrincipal(r).ID)
	if err == nil {
		err = s.OTP.Send(r.Context(), phone, purposePayoutUPI, s.ip(r))
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"sent": true})
}

// setPayoutUPI saves the UPI ID earnings are paid to, after a fresh code (sealed, hint only).
func (s *Service) setPayoutUPI(w http.ResponseWriter, r *http.Request) {
	var req struct {
		VPA  string `json:"vpa"`
		Code string `json:"code"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	vpa := strings.TrimSpace(req.VPA)
	at := strings.IndexByte(vpa, '@')
	if at < 2 || at > 256 || len(vpa)-at < 3 || strings.ContainsAny(vpa, " \t/") {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_upi", "Enter a UPI ID like name@okicici."))
		return
	}
	id := auth.MustPrincipal(r).ID
	phone, err := s.pilotPhone(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := s.OTP.Verify(r.Context(), phone, purposePayoutUPI, req.Code); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	sealed, err := s.Box.Seal(vpa)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	hint := vpa[:2] + "•••" + vpa[at:]
	err = db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `UPDATE pilots SET payout_vpa_sealed = $2, payout_vpa_hint = $3 WHERE user_id = $1`, id, sealed, hint); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: audit.Actor{Kind: audit.ActorPilot, ID: id}, IP: s.ip(r), Action: "change_payout_upi",
			Entity: "pilot", EntityID: id, After: map[string]string{"payout_vpa": hint}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"payout_vpa_hint": hint})
}
