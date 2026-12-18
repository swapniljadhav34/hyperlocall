package partners

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/perms"
	"hyperlocall/internal/pricing"
)

// vpaPattern is the shape of a UPI ID such as shopname@okhdfcbank.
var vpaPattern = regexp.MustCompile(`^[a-zA-Z0-9.\-_]{2,255}@[a-zA-Z]{2,64}$`)

// purposeStoreUPI is the OTP purpose that confirms a UPI ID change.
const purposeStoreUPI = "store_upi"

// Store is a store as its own staff see it.
type Store struct {
	ID              string          `json:"id"`
	PartnerID       string          `json:"partner_id"`
	Name            string          `json:"name"`
	Description     string          `json:"description"`
	Address         string          `json:"address"`
	Lat             float64         `json:"lat"`
	Lng             float64         `json:"lng"`
	CityID          int64           `json:"city_id"`
	ZoneID          *int64          `json:"zone_id,omitempty"`
	StateCode       string          `json:"state_code"`
	DeliveryRadiusM int             `json:"delivery_radius_m"`
	PrepMinutes     int             `json:"prep_minutes"`
	CapacityPerHour int             `json:"capacity_per_hour"`
	Hours           json.RawMessage `json:"hours"`
	TakesScheduled  bool            `json:"takes_scheduled"`
	IsOpen          bool            `json:"is_open"`
	BusyUntil       *time.Time      `json:"busy_until,omitempty"`
	Status          string          `json:"status"`
	StatusReason    string          `json:"status_reason"`
	UPIVPA          string          `json:"upi_vpa"`
	UPIPayeeName    string          `json:"upi_payee_name"`
	AcceptsCash     bool            `json:"accepts_cash"`
	CanSell         bool            `json:"can_sell"`
	SellBlockReason string          `json:"sell_block_reason"`
	Holidays        []string        `json:"holidays"`
	OpenNow         bool            `json:"open_now"`
	// FeeSlabs are the store's own token fee bands (store terms, admin only); nil = the platform's.
	FeeSlabs []pricing.ValueSlab `json:"-"`
	// Terms are the store's own commission and customer charges (admin only); nil = the published pricing.
	Terms *pricing.StoreTerms `json:"-"`
	// PickupOn lets customers collect orders at the counter.
	PickupOn bool `json:"pickup_on"`
}

// storeColumns are the columns read into Store.
const storeColumns = `id, partner_id, name, description, address, ST_Y(location::geometry), ST_X(location::geometry), city_id, zone_id,
	state_code, delivery_radius_m, prep_minutes, capacity_per_hour, hours, takes_scheduled, is_open, busy_until, status, status_reason,
	upi_vpa, upi_payee_name, accepts_cash, can_sell, sell_block_reason, fee_slabs, pickup_on, terms`

// LoadStore reads a store with its holidays and whether it is open right now.
func LoadStore(ctx context.Context, q db.Querier, storeID string) (Store, error) {
	var st Store
	err := q.QueryRow(ctx, `SELECT `+storeColumns+` FROM stores WHERE id::text = $1`, storeID).Scan(
		&st.ID, &st.PartnerID, &st.Name, &st.Description, &st.Address, &st.Lat, &st.Lng, &st.CityID, &st.ZoneID,
		&st.StateCode, &st.DeliveryRadiusM, &st.PrepMinutes, &st.CapacityPerHour, &st.Hours, &st.TakesScheduled, &st.IsOpen, &st.BusyUntil,
		&st.Status, &st.StatusReason, &st.UPIVPA, &st.UPIPayeeName, &st.AcceptsCash, &st.CanSell, &st.SellBlockReason, &st.FeeSlabs, &st.PickupOn, &st.Terms)
	if db.IsNoRows(err) {
		return st, httpx.NotFound("Store not found.")
	}
	if err != nil {
		return st, err
	}
	rows, err := q.Query(ctx, `SELECT to_char(day, 'YYYY-MM-DD') FROM store_holidays WHERE store_id = $1 AND day >= current_date - 1 ORDER BY day`, st.ID)
	if err != nil {
		return st, err
	}
	if st.Holidays, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
		return st, err
	}
	st.OpenNow = OpenNow(st, time.Now())
	return st, nil
}

// NextOpen is when a closed store opens next by its hours (in 15-minute steps, within 7 days), or
// nil when it is open now, switched off by the owner, or has no opening in that time.
func NextOpen(st Store, now time.Time) *time.Time {
	if !st.IsOpen || OpenNow(st, now) {
		return nil
	}
	t := now.Truncate(15 * time.Minute)
	for i := 0; i < 7*24*4; i++ {
		t = t.Add(15 * time.Minute)
		if OpenNow(st, t) {
			return &t
		}
	}
	return nil
}

// OpenNow reports whether a store takes immediate orders at moment t: its own switch is on and t
// falls inside its hours (no hours set = whenever the switch is on), and it is not a holiday.
func OpenNow(st Store, t time.Time) bool {
	if !st.IsOpen {
		return false
	}
	h, err := ParseHours(st.Hours)
	if err != nil {
		return false
	}
	holidays := map[string]bool{}
	for _, d := range st.Holidays {
		holidays[d] = true
	}
	if h.Empty() {
		return !holidays[t.In(India).Format("2006-01-02")]
	}
	return h.OpenAt(t, holidays)
}

// currentStore loads the caller's current store, refusing callers who are not at a store.
func (s *Service) currentStore(ctx context.Context, q db.Querier, p auth.Principal) (Store, error) {
	if p.Kind != auth.KindPartner || p.StoreID == "" {
		return Store{}, httpx.Forbidden("Choose a store first.")
	}
	return LoadStore(ctx, q, p.StoreID)
}

// storeInput is the body for creating or changing a store. Pointers mean "not sent".
type storeInput struct {
	Name            *string          `json:"name"`
	Description     *string          `json:"description"`
	Address         *string          `json:"address"`
	Lat             *float64         `json:"lat"`
	Lng             *float64         `json:"lng"`
	CityID          *int64           `json:"city_id"`
	DeliveryRadiusM *int             `json:"delivery_radius_m"`
	PrepMinutes     *int             `json:"prep_minutes"`
	CapacityPerHour *int             `json:"capacity_per_hour"`
	Hours           *json.RawMessage `json:"hours"`
	TakesScheduled  *bool            `json:"takes_scheduled"`
	AcceptsCash     *bool            `json:"accepts_cash"`
	// PickupOn lets customers collect orders at the counter (store pickup, no pilot).
	PickupOn *bool `json:"pickup_on"`
}

// apply merges the input into st and checks it.
func (in storeInput) apply(st *Store) error {
	var v httpx.Validator
	if in.Name != nil {
		st.Name = v.Text("name", *in.Name, 2, 80)
	}
	if in.Description != nil {
		st.Description = v.Text("description", *in.Description, 0, 600)
	}
	if in.Address != nil {
		st.Address = v.Text("address", *in.Address, 5, 300)
	}
	if in.Lat != nil && in.Lng != nil {
		st.Lat, st.Lng = *in.Lat, *in.Lng
	}
	v.Check(st.Lat >= 6 && st.Lat <= 37.6 && st.Lng >= 68 && st.Lng <= 97.5, "lat", "the store pin must be in India")
	if in.CityID != nil {
		st.CityID = *in.CityID
	}
	if in.DeliveryRadiusM != nil {
		st.DeliveryRadiusM = *in.DeliveryRadiusM
		v.Check(st.DeliveryRadiusM >= 300 && st.DeliveryRadiusM <= 30000, "delivery_radius_m", "must be between 300 and 30000 metres")
	}
	if in.PrepMinutes != nil {
		st.PrepMinutes = *in.PrepMinutes
		v.Check(st.PrepMinutes >= 1 && st.PrepMinutes <= 240, "prep_minutes", "must be between 1 and 240")
	}
	if in.CapacityPerHour != nil {
		st.CapacityPerHour = *in.CapacityPerHour
		v.Check(st.CapacityPerHour >= 1 && st.CapacityPerHour <= 10000, "capacity_per_hour", "must be between 1 and 10000")
	}
	if in.Hours != nil {
		h, err := ParseHours(*in.Hours)
		v.Check(err == nil, "hours", errText(err))
		st.Hours = h.Encode()
	}
	if in.TakesScheduled != nil {
		st.TakesScheduled = *in.TakesScheduled
	}
	if in.AcceptsCash != nil {
		st.AcceptsCash = *in.AcceptsCash
	}
	if in.PickupOn != nil {
		st.PickupOn = *in.PickupOn
	}
	return v.Err()
}

// errText returns an error's message, or "" for nil.
func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// cityState returns the GST state code of an active city.
func cityState(ctx context.Context, q db.Querier, cityID int64) (string, error) {
	var state string
	err := q.QueryRow(ctx, `SELECT state_code FROM cities WHERE id = $1 AND is_active`, cityID).Scan(&state)
	if db.IsNoRows(err) {
		return "", httpx.Unprocessable("unknown_city", "HyperLocall does not serve this city yet.")
	}
	return state, err
}

// createStore adds a store to the caller's business (owner only) and moves the caller to it.
func (s *Service) createStore(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var in storeInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.Name == nil || in.Address == nil || in.Lat == nil || in.Lng == nil || in.CityID == nil {
		httpx.WriteError(w, r, httpx.Unprocessable("validation_failed", "name, address, lat, lng and city_id are required."))
		return
	}
	st := Store{DeliveryRadiusM: 4000, PrepMinutes: 10, CapacityPerHour: 30, TakesScheduled: true, AcceptsCash: true, Hours: json.RawMessage(`{}`)}
	if err := in.apply(&st); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out := map[string]any{}
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if err := s.ownerOfPartner(r.Context(), tx, p); err != nil {
			return err
		}
		// A professional business adds a "service base" the same way as a store: where its people start
		// from, how far they travel, its working hours and the UPI ID customers pay after a job.
		var status string
		if err := tx.QueryRow(r.Context(), `SELECT status FROM partners WHERE id = $1`, p.PartnerID).Scan(&status); err != nil {
			return err
		}
		if status == "suspended" {
			return httpx.Forbidden("This business is suspended.")
		}
		var count int
		if err := tx.QueryRow(r.Context(), `SELECT count(*) FROM stores WHERE partner_id = $1`, p.PartnerID).Scan(&count); err != nil {
			return err
		}
		if count >= 20 {
			return httpx.Unprocessable("too_many_stores", "A business can have up to 20 stores. Contact support to add more.")
		}
		state, err := cityState(r.Context(), tx, st.CityID)
		if err != nil {
			return err
		}
		var id string
		if err := tx.QueryRow(r.Context(), `INSERT INTO stores (partner_id, name, description, address, location, city_id, zone_id, state_code,
			delivery_radius_m, prep_minutes, capacity_per_hour, hours, takes_scheduled, accepts_cash)
			VALUES ($1, $2, $3, $4, ST_SetSRID(ST_MakePoint($6, $5), 4326)::geography, $7,
			  (SELECT id FROM zones WHERE city_id = $7 AND is_active AND ST_Covers(area, ST_SetSRID(ST_MakePoint($6, $5), 4326)::geography) LIMIT 1),
			  $8, $9, $10, $11, $12, $13, $14) RETURNING id`,
			p.PartnerID, st.Name, st.Description, st.Address, st.Lat, st.Lng, st.CityID, state,
			st.DeliveryRadiusM, st.PrepMinutes, st.CapacityPerHour, st.Hours, st.TakesScheduled, st.AcceptsCash).Scan(&id); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `INSERT INTO partner_staff (partner_id, store_id, user_id, role, added_by, last_used_at)
			VALUES ($1, $2, $3, 'owner', 'self', now())`, p.PartnerID, id, p.ID); err != nil {
			return err
		}
		// The store serves its business's own service; the catalogue adds others as it lists items.
		if _, err := tx.Exec(r.Context(), `INSERT INTO store_services (store_id, service_key)
			SELECT $1, business_type FROM partners WHERE id = $2 ON CONFLICT DO NOTHING`, id, p.PartnerID); err != nil {
			return err
		}
		if err := audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: s.ip(r), Action: "create", Entity: "store", EntityID: id}); err != nil {
			return err
		}
		created, err := LoadStore(r.Context(), tx, id)
		if err != nil {
			return err
		}
		out["store"] = created
		p.StoreID, p.Role = id, perms.RoleOwner
		return s.reissue(r.Context(), tx, p, out)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, out)
}

// getStore returns the caller's current store.
func (s *Service) getStore(w http.ResponseWriter, r *http.Request) {
	st, err := s.currentStore(r.Context(), s.Pool, auth.MustPrincipal(r))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"store": st})
}

// updateStore changes the current store. Each field needs its own power: the store page needs
// "change the store page", hours and capacity need "change opening hours", and the location, city,
// delivery radius and cash setting are for the owner only.
func (s *Service) updateStore(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var in storeInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var out Store
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if err := perms.RequireManage(p); err != nil {
			return err
		}
		if in.Name != nil || in.Description != nil {
			if err := perms.Require(r.Context(), tx, p, perms.DesignStore); err != nil {
				return err
			}
		}
		if in.Hours != nil || in.PrepMinutes != nil || in.CapacityPerHour != nil || in.TakesScheduled != nil || in.PickupOn != nil {
			if err := perms.Require(r.Context(), tx, p, perms.EditHours); err != nil {
				return err
			}
		}
		if in.Address != nil || in.Lat != nil || in.Lng != nil || in.CityID != nil || in.DeliveryRadiusM != nil || in.AcceptsCash != nil {
			if err := perms.RequireOwner(p, "change the store's location, delivery area or cash setting"); err != nil {
				return err
			}
		}
		st, err := s.currentStore(r.Context(), tx, p)
		if err != nil {
			return err
		}
		before := map[string]any{"name": st.Name, "radius": st.DeliveryRadiusM, "lat": st.Lat, "lng": st.Lng, "hours": st.Hours}
		if err := in.apply(&st); err != nil {
			return err
		}
		state, err := cityState(r.Context(), tx, st.CityID)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `UPDATE stores SET name=$2, description=$3, address=$4, location=ST_SetSRID(ST_MakePoint($6,$5),4326)::geography,
			city_id=$7, state_code=$8, delivery_radius_m=$9, prep_minutes=$10, capacity_per_hour=$11, hours=$12, takes_scheduled=$13, accepts_cash=$14, pickup_on=$15,
			zone_id=(SELECT id FROM zones WHERE city_id = $7 AND is_active AND ST_Covers(area, ST_SetSRID(ST_MakePoint($6,$5),4326)::geography) LIMIT 1),
			updated_at=now() WHERE id = $1`,
			st.ID, st.Name, st.Description, st.Address, st.Lat, st.Lng, st.CityID, state, st.DeliveryRadiusM, st.PrepMinutes,
			st.CapacityPerHour, st.Hours, st.TakesScheduled, st.AcceptsCash, st.PickupOn); err != nil {
			return err
		}
		if err := audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: s.ip(r), Action: "update", Entity: "store", EntityID: st.ID,
			Before: before, After: map[string]any{"name": st.Name, "radius": st.DeliveryRadiusM, "lat": st.Lat, "lng": st.Lng, "hours": st.Hours}}); err != nil {
			return err
		}
		out, err = LoadStore(r.Context(), tx, st.ID)
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"store": out})
}

// setOpen switches the current store open or closed for orders. Body: {"open": true}.
func (s *Service) setOpen(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var req struct {
		Open bool `json:"open"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	s.storeSwitch(w, r, p, perms.StartStopStore, func(tx pgx.Tx) error {
		if req.Open {
			if err := RequireFSSAI(r.Context(), tx, p.StoreID); err != nil {
				return err
			}
		}
		_, err := tx.Exec(r.Context(), `UPDATE stores SET is_open = $2, updated_at = now() WHERE id = $1`, p.StoreID, req.Open)
		return err
	}, "open", req.Open)
}

// setBusy turns busy mode on for some minutes (0 turns it off). Promises are slower while busy.
func (s *Service) setBusy(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var req struct {
		Minutes int `json:"minutes"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if req.Minutes < 0 || req.Minutes > 240 {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_minutes", "Busy mode lasts 0 to 240 minutes."))
		return
	}
	s.storeSwitch(w, r, p, perms.StartStopStore, func(tx pgx.Tx) error {
		_, err := tx.Exec(r.Context(), `UPDATE stores SET busy_until = CASE WHEN $2::int = 0 THEN NULL ELSE now() + make_interval(mins => $2::int) END,
			updated_at = now() WHERE id = $1`, p.StoreID, req.Minutes)
		return err
	}, "busy_minutes", req.Minutes)
}

// setHolidays replaces the current store's upcoming holidays. Body: {"days": ["2026-12-25"]}.
func (s *Service) setHolidays(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var req struct {
		Days []string `json:"days"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if len(req.Days) > 60 {
		httpx.WriteError(w, r, httpx.Unprocessable("too_many_days", "Set at most 60 holidays at once."))
		return
	}
	today := time.Now().In(India).Format("2006-01-02")
	for _, d := range req.Days {
		if _, err := time.Parse("2006-01-02", d); err != nil || d < today {
			httpx.WriteError(w, r, httpx.Unprocessable("bad_day", "Holidays must be dates from today on, like 2026-12-25."))
			return
		}
	}
	s.storeSwitch(w, r, p, perms.EditHours, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `DELETE FROM store_holidays WHERE store_id = $1 AND day >= current_date`, p.StoreID); err != nil {
			return err
		}
		for _, d := range req.Days {
			if _, err := tx.Exec(r.Context(), `INSERT INTO store_holidays (store_id, day) VALUES ($1, $2) ON CONFLICT DO NOTHING`, p.StoreID, d); err != nil {
				return err
			}
		}
		return nil
	}, "holidays", req.Days)
}

// storeSwitch runs a small change on the current store after checking one manager power, records
// it in the audit log, and answers with the store.
func (s *Service) storeSwitch(w http.ResponseWriter, r *http.Request, p auth.Principal, power string, change func(tx pgx.Tx) error, field string, value any) {
	var out Store
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if err := perms.Require(r.Context(), tx, p, power); err != nil {
			return err
		}
		if err := change(tx); err != nil {
			return err
		}
		if err := audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: s.ip(r), Action: "update", Entity: "store", EntityID: p.StoreID,
			After: map[string]any{field: value}}); err != nil {
			return err
		}
		var err error
		out, err = LoadStore(r.Context(), tx, p.StoreID)
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"store": out})
}

// ownerPhone returns the phone of the signed-in owner.
func (s *Service) ownerPhone(ctx context.Context, userID string) (string, error) {
	var phone *string
	if err := s.Pool.QueryRow(ctx, `SELECT phone FROM users WHERE id = $1 AND deleted_at IS NULL`, userID).Scan(&phone); err != nil || phone == nil {
		return "", httpx.Forbidden("Account not found.")
	}
	return *phone, nil
}

// sendUPICode texts the owner a fresh code to confirm a UPI ID change.
func (s *Service) sendUPICode(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	if err := perms.RequireOwner(p, "change the store's UPI ID"); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	phone, err := s.ownerPhone(r.Context(), p.ID)
	if err == nil {
		err = s.OTP.Send(r.Context(), phone, purposeStoreUPI, s.ip(r))
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"sent": true})
}

// setUPI changes the UPI ID customers pay for goods at the current store. Only the owner may, and
// only with the fresh code (MASTER_PROMPT 5.16.1). The change is audited.
func (s *Service) setUPI(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var req struct {
		VPA       string `json:"vpa"`
		PayeeName string `json:"payee_name"`
		Code      string `json:"code"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := perms.RequireOwner(p, "change the store's UPI ID"); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	vpa := strings.TrimSpace(req.VPA)
	payee := strings.TrimSpace(req.PayeeName)
	if !vpaPattern.MatchString(vpa) || len(payee) < 2 || len(payee) > 80 {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_upi", "Enter a UPI ID like shopname@okhdfcbank and the name it is registered to."))
		return
	}
	phone, err := s.ownerPhone(r.Context(), p.ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := s.OTP.Verify(r.Context(), phone, purposeStoreUPI, req.Code); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var out Store
	err = db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		var before string
		if err := tx.QueryRow(r.Context(), `SELECT upi_vpa FROM stores WHERE id = $1 AND partner_id = $2 FOR UPDATE`, p.StoreID, p.PartnerID).Scan(&before); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `UPDATE stores SET upi_vpa = $2, upi_payee_name = $3, updated_at = now() WHERE id = $1`, p.StoreID, vpa, payee); err != nil {
			return err
		}
		if err := RefreshCanSell(r.Context(), tx, p.StoreID); err != nil {
			return err
		}
		if err := audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: s.ip(r), Action: "change_upi", Entity: "store", EntityID: p.StoreID,
			Before: map[string]string{"upi_vpa": before}, After: map[string]string{"upi_vpa": vpa}}); err != nil {
			return err
		}
		var err error
		out, err = LoadStore(r.Context(), tx, p.StoreID)
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"store": out})
}
