package extras

import (
	"context"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/httpx"
	"hyperlocall/internal/notify"
	"hyperlocall/internal/places"
)

// joinWaitlist answers POST /v1/waitlist {device, lat, lng}: only the ~1 km area (geohash-6) is
// kept, never the point; once per device and area. Sign-in is optional.
func (s *Service) joinWaitlist(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Device string  `json:"device"`
		Lat    float64 `json:"lat"`
		Lng    float64 `json:"lng"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if req.Device == "" || len(req.Device) > 200 || req.Lat < -90 || req.Lat > 90 || req.Lng < -180 || req.Lng > 180 {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_waitlist", "Send the device and the place."))
		return
	}
	area, device := waitlistRow(req.Lat, req.Lng, req.Device, s.Hash)
	var user *string
	if id := s.callerID(r); id != "" {
		user = &id
	}
	if _, err := s.Pool.Exec(r.Context(), `INSERT INTO waitlist (area, user_id, device_hash) VALUES ($1, $2, $3)
		ON CONFLICT (area, device_hash) DO UPDATE SET user_id = coalesce(EXCLUDED.user_id, waitlist.user_id)`, area, user, device); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// waitlistRow is what the waitlist stores for a point and device: the geohash-6 area and the hashed
// device id (never the point or the raw id).
func waitlistRow(lat, lng float64, device string, hash func(string) string) (area, deviceHash string) {
	deviceHash = device
	if hash != nil {
		deviceHash = hash(device)
	}
	if len(deviceHash) > 64 {
		deviceHash = deviceHash[:64]
	}
	return Geohash6(lat, lng), deviceHash
}

// adminWaitlist answers GET /v1/admin/waitlist: areas with counts, newest first.
func (s *Service) adminWaitlist(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Pool.Query(r.Context(), `SELECT area, count(*), count(user_id), max(created_at) FROM waitlist WHERE notified_at IS NULL
		GROUP BY area ORDER BY max(created_at) DESC LIMIT 500`)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	type area struct {
		Area     string    `json:"area"`
		Count    int       `json:"count"`
		SignedIn int       `json:"signed_in"`
		Latest   time.Time `json:"latest"`
		Lat      float64   `json:"lat"`
		Lng      float64   `json:"lng"`
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (area, error) {
		var a area
		err := row.Scan(&a.Area, &a.Count, &a.SignedIn, &a.Latest)
		a.Lat, a.Lng = geohashCenter(a.Area)
		return a, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"areas": list})
}

// NotifyWaitlist sends one push to signed-in waitlisted people whose area now lies in a live zone,
// and marks every row of such an area notified.
func (s *Service) NotifyWaitlist(ctx context.Context) (int, error) {
	rows, err := s.Pool.Query(ctx, `SELECT DISTINCT area FROM waitlist WHERE notified_at IS NULL LIMIT 2000`)
	if err != nil {
		return 0, err
	}
	areas, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return 0, err
	}
	sent := 0
	for _, a := range areas {
		lat, lng := geohashCenter(a)
		_, _, live, err := places.ZoneAt(ctx, s.Pool, lat, lng)
		if err != nil {
			return sent, err
		}
		if !live {
			continue
		}
		users, err := s.Pool.Query(ctx, `SELECT DISTINCT user_id::text FROM waitlist WHERE area = $1 AND notified_at IS NULL AND user_id IS NOT NULL`, a)
		if err != nil {
			return sent, err
		}
		ids, err := pgx.CollectRows(users, pgx.RowTo[string])
		if err != nil {
			return sent, err
		}
		for _, id := range ids {
			if s.Notify == nil {
				break
			}
			if err := s.Notify.Send(ctx, s.Pool, id, "customer", notify.Note{Kind: "waitlist.live", Title: "We're in your area",
				Body: "HyperLocall now delivers where you asked. Open the app to start.", Data: map[string]string{"screen": "home"}, Collapse: "waitlist"}); err != nil {
				return sent, err
			}
			sent++
		}
		if _, err := s.Pool.Exec(ctx, `UPDATE waitlist SET notified_at = now() WHERE area = $1 AND notified_at IS NULL`, a); err != nil {
			return sent, err
		}
	}
	return sent, nil
}
