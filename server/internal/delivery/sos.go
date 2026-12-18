package delivery

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/geo"
	"hyperlocall/internal/httpx"
)

// raiseSOS records a call for help from a pilot (or a customer or partner during an order) and
// alerts the ops team at once with the location. The app also offers the emergency number.
// Body: {"order_id": "...", "lat": .., "lng": .., "note": "..."} (all optional).
func (s *Service) raiseSOS(w http.ResponseWriter, r *http.Request) {
	var req struct {
		OrderID string   `json:"order_id"`
		Lat     *float64 `json:"lat"`
		Lng     *float64 `json:"lng"`
		Note    string   `json:"note"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	p := auth.MustPrincipal(r)
	if !s.Limiter.Allow(r.Context(), "sos:"+p.ID, 5, 10*time.Minute) {
		httpx.WriteError(w, r, httpx.TooMany("Help is on the way. Call the emergency number if you are in danger."))
		return
	}
	if (req.Lat == nil) != (req.Lng == nil) || (req.Lat != nil && !(geo.LatLng{Lat: *req.Lat, Lng: *req.Lng}).Valid()) {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_location", "That location is not valid."))
		return
	}
	// The pilot's live location is the best answer when the app did not send one.
	if req.Lat == nil && p.Kind == auth.KindPilot {
		if loc, _ := s.Tracking.Get(r.Context(), p.ID); loc != nil {
			req.Lat, req.Lng = &loc.Lat, &loc.Lng
		}
	}
	var orderID *string
	if req.OrderID != "" {
		// Only an order the caller is part of may be attached.
		if !s.Authorize(r.Context(), p, "order:"+req.OrderID) {
			httpx.WriteError(w, r, httpx.NotFound("Order not found."))
			return
		}
		orderID = &req.OrderID
	}
	as := map[string]string{auth.KindPilot: "pilot", auth.KindCustomer: "customer", auth.KindPartner: "partner"}[p.Kind]
	var id string
	if err := s.Pool.QueryRow(r.Context(), `INSERT INTO sos_alerts (user_id, raised_as, order_id, lat, lng, note) VALUES ($1, $2, $3, $4, $5, $6) RETURNING id::text`,
		p.ID, as, orderID, req.Lat, req.Lng, truncate(req.Note, 500)).Scan(&id); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	s.RT.Publish(r.Context(), "admin:live", "sos.new", map[string]any{"sos_id": id, "raised_as": as, "order_id": orderID, "lat": req.Lat, "lng": req.Lng})
	// The two shared contacts are reached from the phone itself (its SMS app), so no paid SMS
	// service is needed and the numbers never leave the user's own account.
	contacts, _ := loadSafetyContacts(r.Context(), s.Pool, p.ID)
	share := "I need help. This is an SOS from the HyperLocall app."
	if req.Lat != nil {
		share += fmt.Sprintf(" My location: https://maps.google.com/?q=%.6f,%.6f", *req.Lat, *req.Lng)
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"sos_id": id, "emergency_number": s.Settings.Text("safety.emergency_number"),
		"contacts": contacts, "share_text": share,
		"message": "The HyperLocall team has your alert and location. If you are in danger, call the emergency number now."})
}

// adminListSOS lists SOS alerts (open ones by default) for the ops team.
func (s *Service) adminListSOS(w http.ResponseWriter, r *http.Request) {
	status := r.URL.Query().Get("status")
	if status != "acknowledged" && status != "closed" {
		status = "open"
	}
	rows, err := s.Pool.Query(r.Context(), `SELECT a.id::text, a.user_id::text, a.raised_as, a.order_id::text, a.lat, a.lng, a.status, a.note, a.created_at, a.ack_by, a.closed_by
		FROM sos_alerts a WHERE a.status = $1 ORDER BY a.created_at DESC LIMIT 200`, status)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var id, user, as, st, note, ack, closed string
		var order *string
		var lat, lng *float64
		var at time.Time
		err := row.Scan(&id, &user, &as, &order, &lat, &lng, &st, &note, &at, &ack, &closed)
		return map[string]any{"id": id, "user_id": user, "raised_as": as, "order_id": order, "lat": lat, "lng": lng, "status": st,
			"note": note, "created_at": at, "ack_by": ack, "closed_by": closed}, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"alerts": list})
}

// adminSOSAction acknowledges ("ack") or closes ("close") an alert. Body: {"note": "..."}.
func (s *Service) adminSOSAction(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Note string `json:"note"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	a := auth.MustPrincipal(r)
	id := r.PathValue("id")
	var sql string
	switch r.PathValue("action") {
	case "ack":
		sql = `UPDATE sos_alerts SET status = 'acknowledged', ack_by = $2, ack_at = now() WHERE id::text = $1 AND status = 'open'`
	case "close":
		sql = `UPDATE sos_alerts SET status = 'closed', closed_by = $2, closed_at = now(), note = CASE WHEN $3 <> '' THEN left(note || ' | ' || $3, 500) ELSE note END
			WHERE id::text = $1 AND status <> 'closed'`
	default:
		httpx.WriteError(w, r, httpx.NotFound("No such action."))
		return
	}
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		args := []any{id, "admin:" + a.ID}
		if r.PathValue("action") == "close" {
			args = append(args, truncate(req.Note, 200))
		}
		tag, err := tx.Exec(r.Context(), sql, args...)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return httpx.Conflict("sos_changed", "This alert was already handled.")
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: s.ip(r), Action: "sos." + r.PathValue("action"), Entity: "sos_alert", EntityID: id})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// SafetyContact is one person a user shares an SOS with.
type SafetyContact struct {
	Name  string `json:"name"`
	Phone string `json:"phone"`
}

func loadSafetyContacts(ctx context.Context, q db.Querier, userID string) ([]SafetyContact, error) {
	out := []SafetyContact{}
	err := q.QueryRow(ctx, `SELECT safety_contacts FROM users WHERE id::text = $1`, userID).Scan(&out)
	if db.IsNoRows(err) {
		return []SafetyContact{}, nil
	}
	return out, err
}

// safetyContacts returns the caller's SOS contacts.
func (s *Service) safetyContacts(w http.ResponseWriter, r *http.Request) {
	out, err := loadSafetyContacts(r.Context(), s.Pool, auth.MustPrincipal(r).ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"contacts": out})
}

// setSafetyContacts replaces the caller's SOS contacts. Body: {"contacts": [{"name", "phone"}]} (at most 2).
func (s *Service) setSafetyContacts(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Contacts []SafetyContact `json:"contacts"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var v httpx.Validator
	v.Check(len(req.Contacts) <= 2, "contacts", "add at most two contacts")
	for i := range req.Contacts {
		req.Contacts[i].Name = v.Text("name", req.Contacts[i].Name, 1, 60)
		phone, ok := auth.NormalizePhone(req.Contacts[i].Phone)
		v.Check(ok, "phone", "enter a 10-digit mobile number")
		req.Contacts[i].Phone = phone
	}
	if err := v.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if req.Contacts == nil {
		req.Contacts = []SafetyContact{}
	}
	if _, err := s.Pool.Exec(r.Context(), `UPDATE users SET safety_contacts = $2 WHERE id::text = $1`, auth.MustPrincipal(r).ID, req.Contacts); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"contacts": req.Contacts})
}
