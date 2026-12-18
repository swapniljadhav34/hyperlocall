package studio

// Zone switches: ops turn on "rain", "heat" or "busy" per zone (the rain switch adds the rain fee
// in package orders). The Studio console lists and sets them.

import (
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
)

// zoneSwitchKeys are the switches ops set per zone, with the words the Studio shows.
var zoneSwitchKeys = map[string]string{"rain": "Rain alert", "heat": "Hot day", "busy": "Deliveries slower"}

type zoneSwitchRow struct {
	ZoneID   int64                 `json:"zone_id"`
	Zone     string                `json:"zone"`
	City     string                `json:"city"`
	Switches map[string]*time.Time `json:"switches"`
}

// listZoneSwitches answers GET zone-switches: every active zone and its switches that are on
// (with the time each ends, null = until turned off).
func (s *Service) listZoneSwitches(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Pool.Query(r.Context(), `SELECT z.id, z.name, c.name FROM zones z JOIN cities c ON c.id = z.city_id
		WHERE z.is_active ORDER BY c.name, z.name`)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list := []zoneSwitchRow{}
	idx := map[int64]int{}
	for rows.Next() {
		var z zoneSwitchRow
		if err := rows.Scan(&z.ZoneID, &z.Zone, &z.City); err != nil {
			rows.Close()
			httpx.WriteError(w, r, err)
			return
		}
		z.Switches = map[string]*time.Time{}
		idx[z.ZoneID] = len(list)
		list = append(list, z)
	}
	rows.Close()
	on, err := s.Pool.Query(r.Context(), `SELECT zone_id, key, until FROM zone_switches WHERE until IS NULL OR until > now()`)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	defer on.Close()
	for on.Next() {
		var id int64
		var key string
		var until *time.Time
		if err := on.Scan(&id, &key, &until); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		if i, ok := idx[id]; ok {
			list[i].Switches[key] = until
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"zones": list, "names": zoneSwitchKeys})
}

// setZoneSwitch answers PUT zone-switches/{zone_id}/{key} {on, minutes}: turns a zone's switch on
// (for `minutes`, 0 = until turned off; at most a day) or off. Logged.
func (s *Service) setZoneSwitch(w http.ResponseWriter, r *http.Request) {
	zoneID, err := strconv.ParseInt(r.PathValue("zone_id"), 10, 64)
	key := r.PathValue("key")
	if err != nil || zoneID <= 0 {
		httpx.WriteError(w, r, httpx.BadRequest("bad_zone", "Unknown zone."))
		return
	}
	if _, ok := zoneSwitchKeys[key]; !ok {
		httpx.WriteError(w, r, httpx.BadRequest("bad_switch", "Unknown switch."))
		return
	}
	var in struct {
		On      bool `json:"on"`
		Minutes int  `json:"minutes"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.Minutes < 0 || in.Minutes > 24*60 {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_minutes", "A switch lasts 0 (until turned off) to 1440 minutes."))
		return
	}
	a, by := actorOf(r)
	err = db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM zones WHERE id = $1)`, zoneID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return httpx.NotFound("Unknown zone.")
		}
		if in.On {
			var until *time.Time
			if in.Minutes > 0 {
				t := time.Now().Add(time.Duration(in.Minutes) * time.Minute)
				until = &t
			}
			if _, err := tx.Exec(r.Context(), `INSERT INTO zone_switches (zone_id, key, until, set_by) VALUES ($1, $2, $3, $4)
				ON CONFLICT (zone_id, key) DO UPDATE SET until = EXCLUDED.until, set_by = EXCLUDED.set_by, set_at = now()`,
				zoneID, key, until, by); err != nil {
				return err
			}
		} else if _, err := tx.Exec(r.Context(), `DELETE FROM zone_switches WHERE zone_id = $1 AND key = $2`, zoneID, key); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "zone-switch",
			Entity: "zone", EntityID: strconv.FormatInt(zoneID, 10), After: map[string]any{"key": key, "on": in.On, "minutes": in.Minutes}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}
