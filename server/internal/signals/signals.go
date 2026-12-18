// Package signals keeps private behaviour signals: which products people see, tap, add and wish
// for, and what they search. Smart lists (trending, bought together, for you) use them now; a
// ranking model may use them later. Only HMAC hashes of devices and users are stored, never names,
// phones, addresses, points or free text other than scrubbed search words, and nothing personal
// is kept for someone who turned personalisation off (DPDP Act consent and retention (Lawyer)).
package signals

import (
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/cache"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/settings"
)

// Job kinds.
const (
	JobPartitions = "signals.partitions"
	JobRollup     = "signals.rollup"
	JobPairs      = "signals.pairs"
	JobAffinity   = "signals.affinity"
)

func init() {
	settings.Register(
		settings.Def{Key: "signals.keep_days", Group: "Data", Kind: settings.KindNumber, Default: "90", Unit: "days", Min: 7, Max: 365,
			Label: "Keep behaviour signals for", Help: "Seen, tapped and added events are deleted after this many days. (Lawyer: DPDP retention)"},
		settings.Def{Key: "signals.personalise_default", Group: "Data", Kind: settings.KindBool, Default: "false",
			Label: "Personalise for people who have not chosen",
			Help:  "Off: signals stay anonymous until a person turns personalisation on in the app. (Lawyer: DPDP consent)"},
	)
}

// Service takes signals and runs their jobs.
type Service struct {
	Pool     *pgxpool.Pool
	Tokens   *auth.Tokens
	Settings *settings.Store
	// Cache slows down a device that sends too much.
	Cache cache.Cache
	// Hash turns a device or user id into its stored form (merch.HashID).
	Hash func(id string) string
	// CallerID is the signed-in customer of a request ("" for a visitor).
	CallerID func(r *http.Request) string
}

// Routes registers the signal intake and the personalisation switch.
func (s *Service) Routes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/signals", s.ingest)
	person := s.Tokens.Require([]string{auth.KindCustomer, auth.KindPartner, auth.KindPilot})
	mux.Handle("PUT /v1/me/personalise", person(http.HandlerFunc(s.setPersonalise)))
}

// setPersonalise answers PUT /v1/me/personalise {on}. Turning it off removes the person's
// affinity rows at the next nightly run and keeps new signals anonymous at once.
func (s *Service) setPersonalise(w http.ResponseWriter, r *http.Request) {
	var in struct {
		On *bool `json:"on"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.On == nil {
		httpx.WriteError(w, r, httpx.BadRequest("on_required", "Send on: true or false."))
		return
	}
	id := auth.MustPrincipal(r).ID
	if _, err := s.Pool.Exec(r.Context(), `UPDATE users SET personalise = $2 WHERE id::text = $1`, id, *in.On); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if !*in.On && s.Hash != nil {
		if _, err := s.Pool.Exec(r.Context(), `DELETE FROM user_affinity WHERE user_hash = $1`, s.Hash(id)); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"personalise": *in.On})
}
