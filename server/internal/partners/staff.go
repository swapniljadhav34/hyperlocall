package partners

import (
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/perms"
)

// maxStaffPerStore is the most people one store may have.
const maxStaffPerStore = 100

// StaffMember is one person working at the current store (the phone is shown masked).
type StaffMember struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Phone     string    `json:"phone"`
	Role      string    `json:"role"`
	IsActive  bool      `json:"is_active"`
	CreatedAt time.Time `json:"created_at"`
}

// rolesAddableBy says which roles each role may add or change at a store.
func rolesAddableBy(role string) []string {
	switch role {
	case perms.RoleOwner:
		return []string{perms.RoleManager, perms.RoleStaff, perms.RolePacker}
	case perms.RoleManager:
		return []string{perms.RoleStaff, perms.RolePacker}
	}
	return nil
}

// listStaff lists the people at the current store (owner and managers only).
func (s *Service) listStaff(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	if err := perms.RequireManage(p); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	rows, err := s.Pool.Query(r.Context(), `SELECT s.id, s.name, coalesce(u.phone, ''), s.role, s.is_active, s.created_at
		FROM partner_staff s JOIN users u ON u.id = s.user_id WHERE s.store_id = $1 ORDER BY s.is_active DESC, s.role, s.name`, p.StoreID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (StaffMember, error) {
		var m StaffMember
		err := row.Scan(&m.ID, &m.Name, &m.Phone, &m.Role, &m.IsActive, &m.CreatedAt)
		m.Phone = auth.MaskPhone(m.Phone)
		return m, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"staff": list, "can_add": rolesAddableBy(p.Role)})
}

// addStaff adds a person to the current store by phone. They sign in to the Partner app with that
// phone. Owners add managers, staff and packers; managers (with the power) add staff and packers.
func (s *Service) addStaff(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var req struct {
		Phone string `json:"phone"`
		Name  string `json:"name"`
		Role  string `json:"role"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	phone, ok := auth.NormalizePhone(req.Phone)
	var v httpx.Validator
	v.Check(ok, "phone", "must be a 10-digit mobile number")
	name := v.Text("name", req.Name, 1, 100)
	if err := v.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var out StaffMember
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if err := perms.Require(r.Context(), tx, p, perms.ManageStaff); err != nil {
			return err
		}
		if !slices.Contains(rolesAddableBy(p.Role), req.Role) {
			return httpx.Forbidden("You cannot add someone with that role.")
		}
		var count int
		if err := tx.QueryRow(r.Context(), `SELECT count(*) FROM partner_staff WHERE store_id = $1 AND is_active`, p.StoreID).Scan(&count); err != nil {
			return err
		}
		if count >= maxStaffPerStore {
			return httpx.Unprocessable("too_many_staff", "A store can have up to 100 people.")
		}
		// The person's account is opened now if they have never signed in; they prove the phone
		// is theirs with a code the first time they sign in.
		var userID string
		if err := tx.QueryRow(r.Context(), `INSERT INTO users (phone) VALUES ($1)
			ON CONFLICT (phone) WHERE deleted_at IS NULL DO UPDATE SET phone = EXCLUDED.phone RETURNING id`, phone).Scan(&userID); err != nil {
			return err
		}
		err := tx.QueryRow(r.Context(), `INSERT INTO partner_staff (partner_id, store_id, user_id, role, name, added_by)
			VALUES ($1, $2, $3, $4, $5, $6) RETURNING id, name, role, is_active, created_at`,
			p.PartnerID, p.StoreID, userID, req.Role, name, "user:"+p.ID).Scan(&out.ID, &out.Name, &out.Role, &out.IsActive, &out.CreatedAt)
		if db.IsUniqueViolation(err, "") {
			return httpx.Conflict("already_staff", "This person already works at this store. Change their role instead.")
		}
		if err != nil {
			return err
		}
		out.Phone = auth.MaskPhone(phone)
		return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: s.ip(r), Action: "add_staff", Entity: "store", EntityID: p.StoreID,
			After: map[string]string{"staff_id": out.ID, "role": req.Role}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"staff": out})
}

// updateStaff changes a person's role or removes them from the current store. Nobody can change
// the owner, or themselves.
func (s *Service) updateStaff(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var req struct {
		Role     *string `json:"role"`
		IsActive *bool   `json:"is_active"`
		Name     *string `json:"name"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if err := perms.Require(r.Context(), tx, p, perms.ManageStaff); err != nil {
			return err
		}
		var userID, role, name string
		var active bool
		err := tx.QueryRow(r.Context(), `SELECT user_id, role, name, is_active FROM partner_staff WHERE id::text = $1 AND store_id = $2 FOR UPDATE`,
			r.PathValue("id"), p.StoreID).Scan(&userID, &role, &name, &active)
		if db.IsNoRows(err) {
			return httpx.NotFound("No such person at this store.")
		}
		if err != nil {
			return err
		}
		addable := rolesAddableBy(p.Role)
		if userID == p.ID || !slices.Contains(addable, role) {
			return httpx.Forbidden("You cannot change this person.")
		}
		newRole, newActive, newName := role, active, name
		if req.Role != nil {
			if !slices.Contains(addable, *req.Role) {
				return httpx.Forbidden("You cannot give that role.")
			}
			newRole = *req.Role
		}
		if req.IsActive != nil {
			newActive = *req.IsActive
		}
		if req.Name != nil {
			var v httpx.Validator
			newName = v.Text("name", *req.Name, 1, 100)
			if err := v.Err(); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(r.Context(), `UPDATE partner_staff SET role = $2, is_active = $3, name = $4 WHERE id::text = $1`,
			r.PathValue("id"), newRole, newActive, newName); err != nil {
			return err
		}
		// A removed or changed person is signed out of the Partner app, so the change applies now.
		if newRole != role || newActive != active {
			if err := s.Tokens.RevokeAll(r.Context(), tx, auth.KindPartner, userID, auth.ReasonBlocked, ""); err != nil {
				return err
			}
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: s.ip(r), Action: "update_staff", Entity: "store", EntityID: p.StoreID,
			Before: map[string]any{"role": role, "is_active": active}, After: map[string]any{"role": newRole, "is_active": newActive},
			Details: map[string]string{"staff_id": r.PathValue("id")}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// setShifts replaces a person's weekly shifts. Body: {"shifts":[{"weekday":1,"starts":"09:00","ends":"17:00"}]}.
func (s *Service) setShifts(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var req struct {
		Shifts []struct {
			Weekday int    `json:"weekday"`
			Starts  string `json:"starts"`
			Ends    string `json:"ends"`
		} `json:"shifts"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if len(req.Shifts) > 21 {
		httpx.WriteError(w, r, httpx.Unprocessable("too_many_shifts", "At most 3 shifts a day."))
		return
	}
	for _, sh := range req.Shifts {
		a, err1 := parseClock(sh.Starts)
		b, err2 := parseClock(sh.Ends)
		if sh.Weekday < 0 || sh.Weekday > 6 || err1 != nil || err2 != nil || a == b || a == 24*60 || b == 24*60 {
			httpx.WriteError(w, r, httpx.Unprocessable("bad_shift", "Each shift needs a weekday 0–6 and times like 09:00 and 17:00."))
			return
		}
	}
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if err := perms.RequireManage(p); err != nil {
			return err
		}
		var exists bool
		if err := tx.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM partner_staff WHERE id::text = $1 AND store_id = $2)`,
			r.PathValue("id"), p.StoreID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return httpx.NotFound("No such person at this store.")
		}
		if _, err := tx.Exec(r.Context(), `DELETE FROM staff_shifts WHERE staff_id::text = $1`, r.PathValue("id")); err != nil {
			return err
		}
		for _, sh := range req.Shifts {
			if _, err := tx.Exec(r.Context(), `INSERT INTO staff_shifts (staff_id, weekday, starts, ends) VALUES ($1::uuid, $2, $3::time, $4::time)`,
				r.PathValue("id"), sh.Weekday, sh.Starts, sh.Ends); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
