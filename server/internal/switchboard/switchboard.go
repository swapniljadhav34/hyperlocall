// Package switchboard serves the console's Master Service Switchboard extras: a readiness check per
// service (what blocks Live and what only warns) and the change history of one service. The switch
// itself (PATCH /v1/admin/services/{key}) lives in package services, which enforces the same
// blockers server-side.
package switchboard

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/logistics"
	"hyperlocall/internal/perms"
	"hyperlocall/internal/services"
	"hyperlocall/internal/settings"
)

// Admin serves the switchboard pages.
type Admin struct {
	// Pool is the database.
	Pool *pgxpool.Pool
	// Tokens checks admin sign-in.
	Tokens *auth.Tokens
	// Settings holds the cleared outside sign-offs (nil = none cleared).
	Settings *settings.Store
}

// Routes registers the endpoints (any console reader may look).
func (a *Admin) Routes(mux *http.ServeMux) {
	read := perms.AdminRoute(a.Tokens, perms.AdminReadOnly)
	mux.Handle("GET /v1/admin/services/readiness", read(http.HandlerFunc(a.readiness)))
	mux.Handle("GET /v1/admin/services/{key}/audit", read(http.HandlerFunc(a.history)))
}

// Check is one line of a service's readiness list.
type Check struct {
	// Key names the check: platform_licence, sec95, signoff:<key>, businesses, pilots, testers.
	Key string `json:"key"`
	// Label is what the console shows.
	Label string `json:"label"`
	// OK is true when the check passes.
	OK bool `json:"ok"`
	// BlocksLive is true when a failing check stops the service going live (the server refuses it).
	BlocksLive bool `json:"blocks_live"`
	// BlocksTesting is true when a failing check also stops testing.
	BlocksTesting bool `json:"blocks_testing"`
	// Who is "CA" or "Lawyer" for outside sign-offs, else empty.
	Who string `json:"who,omitempty"`
	// Detail explains a failing check in plain words.
	Detail string `json:"detail,omitempty"`
}

// Readiness is one service's readiness.
type Readiness struct {
	Key string `json:"key"`
	// BusinessesReady counts approved selling businesses with something listed (or listed in
	// directory mode); BusinessesTotal counts every business that offers the service.
	BusinessesReady int `json:"businesses_ready"`
	BusinessesTotal int `json:"businesses_total"`
	// PilotsReady counts approved pilots with a vehicle that may carry its jobs (delivered services only).
	PilotsReady int `json:"pilots_ready"`
	// NeedsPilots is true when the service's orders are carried by pilots.
	NeedsPilots bool `json:"needs_pilots"`
	// Vehicles lists the vehicle classes allowed for a logistics service.
	Vehicles []string `json:"vehicles,omitempty"`
	Checks   []Check  `json:"checks"`
	// CanLive and CanTest sum up the blockers for the caller (sec95 depends on who asks).
	CanLive bool `json:"can_live"`
	CanTest bool `json:"can_test"`
}

// readiness answers every service's readiness list.
func (a *Admin) readiness(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p := auth.MustPrincipal(r)
	svcs, err := services.LoadServices(ctx, a.Pool)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	biz, err := businessCounts(ctx, a.Pool)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	pilots, err := pilotCounts(ctx, a.Pool)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var cleared []string
	if a.Settings != nil {
		cleared = a.Settings.List(services.SignOffSetting)
	}
	out := make([]Readiness, 0, len(svcs))
	for _, s := range svcs {
		out = append(out, build(s, p.Role == auth.RoleOwner, cleared, biz[s.Key], pilots))
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"services": out, "signoffs": services.SignOffs, "cleared_signoffs": nonNil(cleared)})
}

// nonNil turns a nil list into an empty one (JSON [] rather than null).
func nonNil(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

// counts is a ready/total pair.
type counts struct{ ready, total int }

// build works out one service's checks. owner says whether the caller is the owner.
func build(s services.Service, owner bool, cleared []string, biz counts, pilotsByVehicle map[string]int) Readiness {
	out := Readiness{Key: s.Key, BusinessesReady: biz.ready, BusinessesTotal: biz.total, Checks: []Check{}}
	if s.NeedsPlatformLicence {
		c := Check{Key: "platform_licence", Label: "Platform licence confirmed by the owner (Lawyer)", OK: s.LicenceConfirmed,
			BlocksLive: true, BlocksTesting: true, Who: "Lawyer"}
		if !c.OK {
			c.Detail = "Needs: " + s.PlatformLicenceNote
		}
		out.Checks = append(out.Checks, c)
	}
	if s.Sec95 {
		c := Check{Key: "sec95", Label: "Section 9(5): HyperLocall may owe this service's GST (CA)", OK: owner || s.Status == "live", BlocksLive: true, Who: "CA"}
		if !c.OK {
			c.Detail = "Only the owner can put this service live."
		}
		out.Checks = append(out.Checks, c)
	}
	// Outside sign-offs matter only for transactional selling; a directory sells nothing.
	if s.Mode == services.ModeTransactional {
		for _, so := range services.SignOffs {
			if !slices.Contains(so.Services, s.Key) {
				continue
			}
			c := Check{Key: "signoff:" + so.Key, Label: so.Text + " (" + so.Who + ")", Who: so.Who, OK: slices.Contains(cleared, so.Key), BlocksLive: true}
			if !c.OK {
				c.Detail = "Waiting for the " + so.Who + " sign-off. The owner marks it cleared under Compliance."
			}
			out.Checks = append(out.Checks, c)
		}
	}
	// Businesses: without one the tab stays hidden anyway, so this only warns.
	bc := Check{Key: "businesses", Label: "At least one approved business ready", OK: biz.ready > 0}
	if !bc.OK {
		bc.Detail = "Customers will not see this service until a business with the required licences is approved and lists something."
	}
	if s.SoldAs != "logistics" || s.Key == "scrap" {
		out.Checks = append(out.Checks, bc)
	}
	// Pilots: delivered goods and parcel/transport need a pilot with a fitting vehicle.
	vehicles := logistics.VehiclesFor(s.Key)
	out.Vehicles = vehicles
	out.NeedsPilots = s.Mode == services.ModeTransactional && (s.SoldAs == "product" || len(vehicles) > 0)
	if out.NeedsPilots {
		for v, n := range pilotsByVehicle {
			if len(vehicles) == 0 || slices.Contains(vehicles, v) {
				out.PilotsReady += n
			}
		}
		pc := Check{Key: "pilots", Label: "At least one approved pilot with a fitting vehicle", OK: out.PilotsReady > 0}
		if len(vehicles) > 0 {
			pc.Label = "At least one approved pilot with a " + joinVehicles(vehicles)
		}
		if !pc.OK {
			pc.Detail = "Orders cannot be carried until a pilot is approved."
		}
		out.Checks = append(out.Checks, pc)
	}
	if s.Status == "testing" {
		tc := Check{Key: "testers", Label: "Testers listed (phones or zones)", OK: len(s.TestPhones) > 0 || len(s.TestZoneIDs) > 0}
		if !tc.OK {
			tc.Detail = "Nobody sees a testing service until a tester phone or zone is added."
		}
		out.Checks = append(out.Checks, tc)
	}
	out.CanLive, out.CanTest = true, true
	for _, c := range out.Checks {
		if !c.OK && c.BlocksLive {
			out.CanLive = false
		}
		if !c.OK && c.BlocksTesting {
			out.CanTest = false
		}
	}
	return out
}

// vehicleNames are the console names of the vehicle classes.
var vehicleNames = map[string]string{"bicycle": "bicycle", "bike": "bike", "three_wheeler": "three-wheeler", "mini_truck": "mini truck"}

// joinVehicles writes "bicycle or bike".
func joinVehicles(v []string) string {
	out := ""
	for i, k := range v {
		if i > 0 {
			out += " or "
		}
		out += vehicleNames[k]
	}
	return out
}

// businessCounts counts, per service, the businesses offering it and those ready to serve.
func businessCounts(ctx context.Context, q db.Querier) (map[string]counts, error) {
	rows, err := q.Query(ctx, `SELECT ss.service_key,
		count(*) FILTER (WHERE s.can_sell AND (ss.item_count > 0 OR sv.mode = 'directory_lead_gen')), count(*)
		FROM store_services ss JOIN stores s ON s.id = ss.store_id JOIN services sv ON sv.key = ss.service_key
		GROUP BY ss.service_key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]counts{}
	for rows.Next() {
		var key string
		var c counts
		if err := rows.Scan(&key, &c.ready, &c.total); err != nil {
			return nil, err
		}
		out[key] = c
	}
	return out, rows.Err()
}

// pilotCounts counts approved pilots per vehicle class.
func pilotCounts(ctx context.Context, q db.Querier) (map[string]int, error) {
	rows, err := q.Query(ctx, `SELECT vehicle_class, count(*) FROM pilots WHERE onboarding = 'approved' GROUP BY vehicle_class`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var v string
		var n int
		if err := rows.Scan(&v, &n); err != nil {
			return nil, err
		}
		out[v] = n
	}
	return out, rows.Err()
}

// Change is one switchboard change as the console shows it (no IP address).
type Change struct {
	ID        int64           `json:"id"`
	Action    string          `json:"action"`
	By        string          `json:"by"`
	ByKind    string          `json:"by_kind"`
	Before    json.RawMessage `json:"before"`
	After     json.RawMessage `json:"after"`
	CreatedAt time.Time       `json:"created_at"`
}

// history lists the changes to one service, newest first (?before=<id> pages back).
func (a *Admin) history(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	key := r.PathValue("key")
	var exists bool
	if err := a.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM services WHERE key = $1)`, key).Scan(&exists); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if !exists {
		httpx.WriteError(w, r, httpx.NotFound("No such service."))
		return
	}
	before := int64(httpx.QueryInt(r, "before", 0, 0, 1<<31-1))
	recs, err := audit.List(ctx, a.Pool, audit.Filter{Entity: "service", EntityID: key, BeforeID: before, Limit: httpx.QueryInt(r, "limit", 30, 1, 100)})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	names, err := adminNames(ctx, a.Pool, recs)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out := make([]Change, 0, len(recs))
	for _, rec := range recs {
		by := names[rec.ActorID]
		if by == "" {
			by = rec.ActorType
		}
		out = append(out, Change{ID: rec.ID, Action: rec.Action, By: by, ByKind: rec.ActorType, Before: rec.Before, After: rec.After, CreatedAt: rec.CreatedAt})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"changes": out})
}

// adminNames maps the admin ids in the records to "Name (email)".
func adminNames(ctx context.Context, q db.Querier, recs []audit.Record) (map[string]string, error) {
	ids := []string{}
	for _, rec := range recs {
		if rec.ActorType == "admin" && !slices.Contains(ids, rec.ActorID) {
			ids = append(ids, rec.ActorID)
		}
	}
	out := map[string]string{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `SELECT id::text, name, email FROM admin_users WHERE id::text = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) ([3]string, error) {
		var v [3]string
		return v, row.Scan(&v[0], &v[1], &v[2])
	})
	if err != nil {
		return nil, err
	}
	for _, v := range list {
		if v[1] != "" {
			out[v[0]] = v[1] + " (" + v[2] + ")"
		} else {
			out[v[0]] = v[2]
		}
	}
	return out, nil
}
