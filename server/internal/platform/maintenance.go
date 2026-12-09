package platform

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/settings"
)

// Maintenance mode: the maintenance_mode switch pauses new orders, bookings, parcels and pickups
// (app.go); these two settings add the message customers see and when it should end.
const (
	// MaintenanceFlag is the feature switch that pauses new work.
	MaintenanceFlag = "maintenance_mode"
	// MaintenanceMessageKey is the text shown to customers while it is on ("" = the built-in line).
	MaintenanceMessageKey = "maintenance.message"
	// MaintenanceUntilKey is the expected end time (RFC 3339, "" = not given). Shown only; the
	// switch never turns itself off.
	MaintenanceUntilKey = "maintenance.until"
)

// DefaultMaintenanceMessage is what customers see when no message was written.
const DefaultMaintenanceMessage = "We are fixing something. New orders open again in a few minutes."

// init registers the maintenance settings.
func init() {
	settings.Register(
		settings.Def{Key: MaintenanceMessageKey, Group: "Maintenance", Kind: settings.KindText, MaxLength: 200, Default: "",
			Label: "Message during maintenance", Help: "Shown to customers when they try to order while maintenance mode is on. Empty = a short built-in line."},
		settings.Def{Key: MaintenanceUntilKey, Group: "Maintenance", Kind: settings.KindText, MaxLength: 40, Default: "",
			Pattern: `^$|^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}(:\d{2})?(Z|[+-]\d{2}:\d{2})$`, PatternHelp: "a date and time like 2026-12-05T18:30:00+05:30",
			Label: "Maintenance expected to end", Help: "Shown with the message. Maintenance does not end by itself: switch it off when done."},
	)
}

// maintenanceView is the console's maintenance card.
type maintenanceView struct {
	Enabled bool   `json:"enabled"`
	Message string `json:"message"`
	Until   string `json:"until"`
	// DefaultMessage is shown as the placeholder of the message box.
	DefaultMessage string `json:"default_message"`
}

// getMaintenance returns the switch, message and expected end.
func (a *Admin) getMaintenance(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"maintenance": maintenanceView{
		Enabled: a.Flags.Enabled(r.Context(), MaintenanceFlag), Message: a.Settings.Text(MaintenanceMessageKey),
		Until: a.Settings.Text(MaintenanceUntilKey), DefaultMessage: DefaultMaintenanceMessage}})
}

// putMaintenance turns maintenance on or off with its message and expected end, in one step.
// Body: {"enabled": true, "message": "...", "until": "2026-12-05T18:30:00+05:30"}.
func (a *Admin) putMaintenance(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Enabled *bool  `json:"enabled"`
		Message string `json:"message"`
		Until   string `json:"until"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	in.Message, in.Until = strings.TrimSpace(in.Message), strings.TrimSpace(in.Until)
	var v httpx.Validator
	v.Check(in.Enabled != nil, "enabled", "say whether maintenance is on or off")
	v.Check(len([]rune(in.Message)) <= 200, "message", "at most 200 characters")
	if in.Until != "" {
		end, err := time.Parse(time.RFC3339, in.Until)
		v.Check(err == nil, "until", "give a date and time like 2026-12-05T18:30:00+05:30")
		if err == nil && in.Enabled != nil && *in.Enabled {
			v.Check(end.After(time.Now()) && end.Before(time.Now().Add(7*24*time.Hour)), "until", "must be in the next 7 days")
		}
	}
	if err := v.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	p := auth.MustPrincipal(r)
	ip := httpx.ClientIP(r, a.TrustProxy)
	err := db.WithTx(r.Context(), a.Pool, func(tx pgx.Tx) error {
		if _, err := a.Settings.Save(r.Context(), tx, []settings.Change{{Key: MaintenanceMessageKey, Value: in.Message},
			{Key: MaintenanceUntilKey, Value: in.Until}}, p.ID); err != nil {
			return httpx.Unprocessable("invalid_settings", err.Error())
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: ip, Action: "update", Entity: "maintenance",
			After: map[string]any{"enabled": *in.Enabled, "message": in.Message, "until": in.Until}})
	})
	if err == nil {
		a.Settings.Invalidate()
		err = a.Flags.Set(r.Context(), MaintenanceFlag, *in.Enabled, p.Actor(), ip)
	}
	if err != nil {
		var apiErr *httpx.Error
		if !errors.As(err, &apiErr) {
			err = httpx.Unprocessable("maintenance_failed", "Could not change maintenance mode. Please try again.")
		}
		httpx.WriteError(w, r, err)
		return
	}
	a.getMaintenance(w, r)
}
