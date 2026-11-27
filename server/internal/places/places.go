// Package places holds the cities HyperLocall serves and their delivery zones (MASTER_PROMPT
// section 8, decision 16: the launch city and zones are data entered in the console). A zone is a
// polygon drawn on the console map; stores, pilots, delivery tiers and charges are set per zone.
package places

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/perms"
)

// Service serves the places routes.
type Service struct {
	// Pool is the database.
	Pool *pgxpool.Pool
	// Tokens checks admin sign-in.
	Tokens *auth.Tokens
	// TrustProxy makes ClientIP read X-Forwarded-For (behind Caddy only).
	TrustProxy bool
}

// City is one served city.
type City struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	StateCode string    `json:"state_code"`
	IsActive  bool      `json:"is_active"`
	CreatedAt time.Time `json:"created_at"`
}

// Zone is one delivery zone. Area is the polygon as [lat, lng] points.
type Zone struct {
	ID       int64        `json:"id"`
	CityID   int64        `json:"city_id"`
	Name     string       `json:"name"`
	Area     [][2]float64 `json:"area"`
	IsActive bool         `json:"is_active"`
}

// Routes registers the endpoints.
func (s *Service) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/cities", s.publicCities)
	edit := perms.AdminRoute(s.Tokens, perms.AdminPlacesEdit)
	read := perms.AdminRoute(s.Tokens, perms.AdminReadOnly)
	mux.Handle("GET /v1/admin/cities", read(http.HandlerFunc(s.adminCities)))
	mux.Handle("POST /v1/admin/cities", edit(http.HandlerFunc(s.createCity)))
	mux.Handle("PATCH /v1/admin/cities/{id}", edit(http.HandlerFunc(s.updateCity)))
	mux.Handle("GET /v1/admin/zones", read(http.HandlerFunc(s.listZones)))
	mux.Handle("POST /v1/admin/zones", edit(http.HandlerFunc(s.createZone)))
	mux.Handle("PATCH /v1/admin/zones/{id}", edit(http.HandlerFunc(s.updateZone)))
}

// listCities returns cities, active ones only unless all is true.
func listCities(ctx context.Context, q db.Querier, all bool) ([]City, error) {
	rows, err := q.Query(ctx, `SELECT id, name, state_code, is_active, created_at FROM cities WHERE $1 OR is_active ORDER BY name`, all)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (City, error) {
		var c City
		return c, row.Scan(&c.ID, &c.Name, &c.StateCode, &c.IsActive, &c.CreatedAt)
	})
	if list == nil {
		list = []City{}
	}
	return list, err
}

// publicCities lists the served cities (for the apps' location screen and store sign-up).
func (s *Service) publicCities(w http.ResponseWriter, r *http.Request) {
	list, err := listCities(r.Context(), s.Pool, false)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"cities": list})
}

// adminCities lists every city.
func (s *Service) adminCities(w http.ResponseWriter, r *http.Request) {
	list, err := listCities(r.Context(), s.Pool, true)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"cities": list})
}

// cityInput is the body for adding or changing a city.
type cityInput struct {
	Name      *string `json:"name"`
	StateCode *string `json:"state_code"`
	IsActive  *bool   `json:"is_active"`
}

// createCity adds a city.
func (s *Service) createCity(w http.ResponseWriter, r *http.Request) {
	var in cityInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var v httpx.Validator
	name, state := "", ""
	if in.Name != nil {
		name = v.Text("name", *in.Name, 1, 80)
	}
	if in.StateCode != nil {
		state = strings.TrimSpace(*in.StateCode)
	}
	v.Check(name != "", "name", "is required")
	v.Check(len(state) == 2 && state >= "01" && state <= "38", "state_code", "must be a two-digit GST state code")
	if err := v.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	a := auth.MustPrincipal(r)
	var c City
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(r.Context(), `INSERT INTO cities (name, state_code) VALUES ($1, $2) RETURNING id, name, state_code, is_active, created_at`,
			name, state).Scan(&c.ID, &c.Name, &c.StateCode, &c.IsActive, &c.CreatedAt)
		if db.IsUniqueViolation(err, "") {
			return httpx.Conflict("city_exists", "This city is already there.")
		}
		if err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "create", Entity: "city",
			EntityID: name, After: c})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"city": c})
}

// updateCity renames a city or switches it on or off.
func (s *Service) updateCity(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathInt64(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var in cityInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	a := auth.MustPrincipal(r)
	var c City
	err = db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		var before City
		err := tx.QueryRow(r.Context(), `SELECT id, name, state_code, is_active, created_at FROM cities WHERE id = $1 FOR UPDATE`, id).
			Scan(&before.ID, &before.Name, &before.StateCode, &before.IsActive, &before.CreatedAt)
		if db.IsNoRows(err) {
			return httpx.NotFound("No such city.")
		}
		if err != nil {
			return err
		}
		c = before
		var v httpx.Validator
		if in.Name != nil {
			c.Name = v.Text("name", *in.Name, 1, 80)
		}
		if in.IsActive != nil {
			c.IsActive = *in.IsActive
		}
		if in.StateCode != nil && *in.StateCode != before.StateCode {
			v.Check(false, "state_code", "cannot be changed (stores and invoices depend on it); add a new city instead")
		}
		if err := v.Err(); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `UPDATE cities SET name = $2, is_active = $3 WHERE id = $1`, id, c.Name, c.IsActive); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "update", Entity: "city",
			EntityID: before.Name, Before: before, After: c})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"city": c})
}

// polygonSQL turns two parameter arrays (latitudes, longitudes) into a closed polygon geography.
const polygonSQL = `ST_MakePolygon(ST_AddPoint(line, ST_StartPoint(line)))::geography FROM (SELECT ST_MakeLine(ARRAY(
	SELECT ST_SetSRID(ST_MakePoint(lng, lat), 4326) FROM unnest($LATS::float8[], $LNGS::float8[]) WITH ORDINALITY AS t(lat, lng, n) ORDER BY n))
	AS line) AS l`

// checkArea validates zone corner points: 3 to 500 points in India.
func checkArea(points [][2]float64) error {
	if len(points) < 3 || len(points) > 500 {
		return httpx.Unprocessable("bad_area", "Draw the zone with 3 to 500 corner points.")
	}
	for _, p := range points {
		if p[0] < 6 || p[0] > 37.6 || p[1] < 68 || p[1] > 97.5 {
			return httpx.Unprocessable("bad_area", "Every corner of the zone must be in India.")
		}
	}
	return nil
}

// split returns the latitudes and longitudes of points as two lists.
func split(points [][2]float64) ([]float64, []float64) {
	lats, lngs := make([]float64, len(points)), make([]float64, len(points))
	for i, p := range points {
		lats[i], lngs[i] = p[0], p[1]
	}
	return lats, lngs
}

// zoneInput is the body for adding or changing a zone.
type zoneInput struct {
	CityID   int64        `json:"city_id"`
	Name     *string      `json:"name"`
	Area     [][2]float64 `json:"area"`
	IsActive *bool        `json:"is_active"`
}

// loadZones returns the zones of a city (all cities when cityID is 0).
func loadZones(ctx context.Context, q db.Querier, cityID int64) ([]Zone, error) {
	rows, err := q.Query(ctx, `SELECT id, city_id, name, is_active,
		ARRAY(SELECT ARRAY[ST_Y(d.geom), ST_X(d.geom)] FROM ST_DumpPoints(ST_ExteriorRing(area::geometry)) d ORDER BY d.path)
		FROM zones WHERE $1 = 0 OR city_id = $1 ORDER BY city_id, name`, cityID)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Zone, error) {
		var z Zone
		var pts [][]float64
		if err := row.Scan(&z.ID, &z.CityID, &z.Name, &z.IsActive, &pts); err != nil {
			return z, err
		}
		for _, p := range pts {
			if len(p) == 2 {
				z.Area = append(z.Area, [2]float64{p[0], p[1]})
			}
		}
		return z, nil
	})
	if list == nil {
		list = []Zone{}
	}
	return list, err
}

// listZones lists zones, optionally of one city (?city_id=).
func (s *Service) listZones(w http.ResponseWriter, r *http.Request) {
	list, err := loadZones(r.Context(), s.Pool, int64(httpx.QueryInt(r, "city_id", 0, 0, 1<<31-1)))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"zones": list})
}

// createZone adds a zone to a city.
func (s *Service) createZone(w http.ResponseWriter, r *http.Request) {
	var in zoneInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var v httpx.Validator
	name := ""
	if in.Name != nil {
		name = v.Text("name", *in.Name, 1, 80)
	}
	v.Check(name != "", "name", "is required")
	if err := v.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := checkArea(in.Area); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	a := auth.MustPrincipal(r)
	lats, lngs := split(in.Area)
	var id int64
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		sql := strings.NewReplacer("$LATS", "$3", "$LNGS", "$4").Replace(polygonSQL)
		err := tx.QueryRow(r.Context(), `INSERT INTO zones (city_id, name, area) SELECT $1, $2, `+sql+` RETURNING id`,
			in.CityID, name, lats, lngs).Scan(&id)
		if db.IsUniqueViolation(err, "") {
			return httpx.Conflict("zone_exists", "This city already has a zone with that name.")
		}
		if err != nil {
			return httpx.Unprocessable("bad_area", "The zone shape is not valid (are the lines crossing, or is the city wrong?).")
		}
		var valid bool
		if err := tx.QueryRow(r.Context(), `SELECT ST_IsValid(area::geometry) FROM zones WHERE id = $1`, id).Scan(&valid); err != nil {
			return err
		}
		if !valid {
			return httpx.Unprocessable("bad_area", "The zone's lines cross each other. Redraw it.")
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "create", Entity: "zone",
			After: map[string]any{"city_id": in.CityID, "name": name, "points": len(in.Area)}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	zones, err := loadZones(r.Context(), s.Pool, in.CityID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	for _, z := range zones {
		if z.ID == id {
			httpx.WriteJSON(w, http.StatusCreated, map[string]any{"zone": z})
			return
		}
	}
	httpx.WriteError(w, r, httpx.NotFound("zone not found after saving"))
}

// updateZone renames, redraws or switches a zone on or off.
func (s *Service) updateZone(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathInt64(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var in zoneInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.Area != nil {
		if err := checkArea(in.Area); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
	}
	a := auth.MustPrincipal(r)
	err = db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM zones WHERE id = $1)`, id).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return httpx.NotFound("No such zone.")
		}
		if in.Name != nil {
			var v httpx.Validator
			name := v.Text("name", *in.Name, 1, 80)
			if err := v.Err(); err != nil {
				return err
			}
			if _, err := tx.Exec(r.Context(), `UPDATE zones SET name = $2 WHERE id = $1`, id, name); err != nil {
				return err
			}
		}
		if in.IsActive != nil {
			if _, err := tx.Exec(r.Context(), `UPDATE zones SET is_active = $2 WHERE id = $1`, id, *in.IsActive); err != nil {
				return err
			}
		}
		if in.Area != nil {
			lats, lngs := split(in.Area)
			sql := strings.NewReplacer("$LATS", "$2", "$LNGS", "$3").Replace(polygonSQL)
			if _, err := tx.Exec(r.Context(), `UPDATE zones SET area = (SELECT `+sql+`) WHERE id = $1`, id, lats, lngs); err != nil {
				return httpx.Unprocessable("bad_area", "The zone shape is not valid.")
			}
			var valid bool
			if err := tx.QueryRow(r.Context(), `SELECT ST_IsValid(area::geometry) FROM zones WHERE id = $1`, id).Scan(&valid); err != nil || !valid {
				return httpx.Unprocessable("bad_area", "The zone's lines cross each other. Redraw it.")
			}
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "update", Entity: "zone",
			EntityID: strings.TrimSpace(r.PathValue("id")), After: map[string]any{"renamed": in.Name != nil, "redrawn": in.Area != nil, "is_active": in.IsActive}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ZoneAt returns the active zone (and its city) that covers a point. ok is false outside every zone.
func ZoneAt(ctx context.Context, q db.Querier, lat, lng float64) (zoneID, cityID int64, ok bool, err error) {
	err = q.QueryRow(ctx, `SELECT z.id, z.city_id FROM zones z JOIN cities c ON c.id = z.city_id
		WHERE z.is_active AND c.is_active AND ST_Covers(z.area, ST_SetSRID(ST_MakePoint($2, $1), 4326)::geography)
		ORDER BY ST_Area(z.area) LIMIT 1`, lat, lng).Scan(&zoneID, &cityID)
	if db.IsNoRows(err) {
		return 0, 0, false, nil
	}
	return zoneID, cityID, err == nil, err
}
