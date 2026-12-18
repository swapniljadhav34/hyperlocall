package extras

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"html/template"
	"math"
	"net/http"
	"slices"
	"time"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
)

// liveStatuses are the statuses while an order or trip is on its way.
var liveStatuses = []string{"placed", "accepted", "packing", "ready", "picked_up", "arriving", "returning_to_sender"}

// shareGrace is how long a share link keeps working after the trip or order ends.
const shareGrace = 30 * time.Minute

// shareValid says whether a share link still shows the trip: not revoked, not past its hard end,
// and the trip is live or ended less than 30 minutes ago.
func shareValid(now, expires time.Time, revoked bool, live bool, endedAt *time.Time) bool {
	if revoked || !now.Before(expires) {
		return false
	}
	if live {
		return true
	}
	return endedAt != nil && now.Before(endedAt.Add(shareGrace))
}

// createShare answers POST /v1/share {kind, id}: the owner of a live parcel or order gets a link.
func (s *Service) createShare(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Kind string `json:"kind"`
		ID   string `json:"id"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if (req.Kind != "parcel" && req.Kind != "order") || !uuidLike(req.ID) {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_share", "Choose a live order or trip."))
		return
	}
	ctx := r.Context()
	userID := auth.MustPrincipal(r).ID
	var status string
	err := s.Pool.QueryRow(ctx, `SELECT status FROM orders WHERE id::text = $1 AND user_id::text = $2`, req.ID, userID).Scan(&status)
	if db.IsNoRows(err) || (err == nil && !slices.Contains(liveStatuses, status)) {
		httpx.WriteError(w, r, httpx.Unprocessable("not_live", "Only a live order or trip can be shared."))
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	token := base64.RawURLEncoding.EncodeToString(b)
	// The hard end is a day away; the link also stops 30 minutes after the trip ends.
	expires := s.now().Add(24 * time.Hour)
	if _, err := s.Pool.Exec(ctx, `INSERT INTO share_links (token, kind, ref_id, created_by, expires_at) VALUES ($1, $2, $3, $4, $5)`,
		token, req.Kind, req.ID, userID, expires); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"link": "/t/" + token, "token": token, "expires_at": expires})
}

// revokeShare answers DELETE /v1/share/{token}.
func (s *Service) revokeShare(w http.ResponseWriter, r *http.Request) {
	if _, err := s.Pool.Exec(r.Context(), `UPDATE share_links SET revoked_at = now() WHERE token = $1 AND created_by::text = $2`,
		r.PathValue("token"), auth.MustPrincipal(r).ID); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// sharedTrip is what a share link shows: no phone, no address, the point rounded to 4 decimals.
type sharedTrip struct {
	Status         string     `json:"status"`
	ETAText        string     `json:"eta_text,omitempty"`
	PilotFirstName string     `json:"pilot_first_name,omitempty"`
	Vehicle        string     `json:"vehicle,omitempty"`
	Plate          string     `json:"plate,omitempty"`
	Point          *point     `json:"point,omitempty"`
	UpdatedAt      *time.Time `json:"updated_at,omitempty"`
}

type point struct {
	Lat float64 `json:"lat"`
	Lng float64 `json:"lng"`
}

// statusWords are the plain words of a shared trip's status.
var statusWords = map[string]string{
	"placed": "Order placed", "accepted": "Getting ready", "packing": "Getting ready", "ready": "Waiting for the pilot",
	"picked_up": "On the way", "arriving": "Arriving now", "delivered": "Delivered", "cancelled": "Cancelled",
	"returning_to_sender": "Going back to the sender",
}

// shared loads a share link's trip, or false when the link is not valid.
func (s *Service) shared(ctx context.Context, token string) (sharedTrip, bool, error) {
	var out sharedTrip
	if len(token) < 16 || len(token) > 64 {
		return out, false, nil
	}
	var status string
	var pilotID *string
	var expires time.Time
	var revoked bool
	var ended *time.Time
	err := s.Pool.QueryRow(ctx, `SELECT o.status, o.pilot_id::text, l.expires_at, l.revoked_at IS NOT NULL, coalesce(o.delivered_at, o.cancelled_at)
		FROM share_links l JOIN orders o ON o.id = l.ref_id WHERE l.token = $1`, token).Scan(&status, &pilotID, &expires, &revoked, &ended)
	if db.IsNoRows(err) {
		return out, false, nil
	}
	if err != nil {
		return out, false, err
	}
	if !shareValid(s.now(), expires, revoked, slices.Contains(liveStatuses, status), ended) {
		return out, false, nil
	}
	out.Status = statusWords[status]
	if out.Status == "" {
		out.Status = status
	}
	if pilotID != nil {
		_ = s.Pool.QueryRow(ctx, `SELECT split_part(name, ' ', 1), vehicle_class FROM pilots WHERE user_id::text = $1`, *pilotID).Scan(&out.PilotFirstName, &out.Vehicle)
		if s.Tracking != nil && slices.Contains(liveStatuses, status) {
			if loc, _ := s.Tracking.Get(ctx, *pilotID); loc != nil {
				out.Point = &point{Lat: math.Round(loc.Lat*1e4) / 1e4, Lng: math.Round(loc.Lng*1e4) / 1e4}
				at := loc.At
				out.UpdatedAt = &at
			}
		}
	}
	return out, true, nil
}

// publicShare answers GET /v1/share/{token} (no sign-in).
func (s *Service) publicShare(w http.ResponseWriter, r *http.Request) {
	trip, ok, err := s.shared(r.Context(), r.PathValue("token"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if !ok {
		httpx.WriteError(w, r, httpx.NotFound("This link has ended."))
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, trip)
}

var sharePageTmpl = template.Must(template.New("t").Parse(`<!doctype html><html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1"><meta http-equiv="refresh" content="10"><meta name="robots" content="noindex">
<title>HyperLocall · live trip</title><style>body{font:16px/1.5 system-ui,sans-serif;margin:0;background:#F4F6F8;color:#0F172A}
main{max-width:480px;margin:0 auto;padding:24px}h1{font-size:22px;margin:0 0 8px}.card{background:#fff;border:1px solid #E2E8F0;border-radius:16px;padding:16px;margin-top:16px}
a{display:inline-block;margin-top:16px;background:#4D7C0F;color:#fff;padding:12px 16px;border-radius:12px;text-decoration:none;font-weight:700}small{color:#64748B}</style></head>
<body><main>{{if .OK}}<h1>{{.T.Status}}</h1>{{if .T.PilotFirstName}}<div class="card">{{.T.PilotFirstName}}{{if .T.Vehicle}} · {{.T.Vehicle}}{{end}}</div>{{end}}
{{if .T.Point}}<a href="https://maps.google.com/?q={{.T.Point.Lat}},{{.T.Point.Lng}}" rel="noopener">Open in maps</a>{{end}}
<p><small>Updates every 10 seconds{{if .T.UpdatedAt}} · last seen {{.T.UpdatedAt.Format "3:04 PM"}}{{end}}.</small></p>
{{else}}<h1>This link has ended</h1><p>The trip is over or the link was turned off.</p>{{end}}</main></body></html>`))

// sharePage answers GET /t/{token}: a small server-made page of the shared trip, refreshing every
// 10 s, with no outside scripts.
func (s *Service) sharePage(w http.ResponseWriter, r *http.Request) {
	trip, ok, err := s.shared(r.Context(), r.PathValue("token"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
	if !ok {
		w.WriteHeader(http.StatusNotFound)
	}
	_ = sharePageTmpl.Execute(w, map[string]any{"OK": ok, "T": trip})
}
