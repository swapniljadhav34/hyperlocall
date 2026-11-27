package services

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/perms"
)

// HTTP serves the services routes.
type HTTP struct {
	// Catalog is the cached services and categories.
	Catalog *Catalog
	// Tokens checks sign-in (optional on the public route, to recognise testing phones).
	Tokens *auth.Tokens
	// TrustProxy makes ClientIP read X-Forwarded-For (behind Caddy only).
	TrustProxy bool
}

// Routes registers the endpoints.
func (h *HTTP) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/services", h.visible)
	edit := perms.AdminRoute(h.Tokens, perms.AdminServicesEdit)
	read := perms.AdminRoute(h.Tokens, perms.AdminReadOnly)
	mux.Handle("GET /v1/admin/services", read(http.HandlerFunc(h.adminList)))
	mux.Handle("PATCH /v1/admin/services/{key}", edit(http.HandlerFunc(h.adminUpdateService)))
	mux.Handle("POST /v1/admin/categories", edit(http.HandlerFunc(h.adminCreateCategory)))
	mux.Handle("PATCH /v1/admin/categories/{id}", edit(http.HandlerFunc(h.adminUpdateCategory)))
	mux.Handle("PUT /v1/admin/categories/{id}/config", edit(http.HandlerFunc(h.adminSetConfig)))
}

// callerPhone returns the signed-in customer's phone, or "" (signed-out visitors see only live services).
func (h *HTTP) callerPhone(r *http.Request) string {
	raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || raw == "" {
		return ""
	}
	p, err := h.Tokens.Parse(raw)
	if err != nil || p.Kind != auth.KindCustomer {
		return ""
	}
	var phone *string
	_ = h.Catalog.Pool.QueryRow(r.Context(), `SELECT phone FROM users WHERE id = $1 AND deleted_at IS NULL AND NOT is_blocked`, p.ID).Scan(&phone)
	if phone == nil {
		return ""
	}
	return *phone
}

// visible answers "which service tabs show here?" (?lat=&lng=).
func (h *HTTP) visible(w http.ResponseWriter, r *http.Request) {
	lat, okLat := httpx.QueryFloat(r, "lat")
	lng, okLng := httpx.QueryFloat(r, "lng")
	if !okLat || !okLng || lat < -90 || lat > 90 || lng < -180 || lng > 180 {
		httpx.WriteError(w, r, httpx.BadRequest("location_required", "Send lat and lng."))
		return
	}
	place, err := Locate(r.Context(), h.Catalog.Pool, lat, lng)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := h.Catalog.VisibleAt(r.Context(), place, h.callerPhone(r))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"services": list, "served": place.CityID != 0, "city_id": place.CityID})
}

// adminList returns every service and category with its set-up.
func (h *HTTP) adminList(w http.ResponseWriter, r *http.Request) {
	svcs, err := LoadServices(r.Context(), h.Catalog.Pool)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	cats, err := LoadCategories(r.Context(), h.Catalog.Pool)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"services": svcs, "categories": cats})
}

// colorPattern is a #RRGGBB colour.
var colorPattern = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

// requirement is one licence entry in a service's set-up.
type requirement struct {
	Kind     string `json:"kind"`
	Label    string `json:"label"`
	Required bool   `json:"required"`
	Note     string `json:"note,omitempty"`
}

// kindPattern is the shape of a licence kind.
var kindPattern = regexp.MustCompile(`^[a-z_]{2,40}$`)

// adminUpdateService changes a service: the switchboard (status, cities, test phones), names, order,
// accent colour, licence requirements, and the platform-licence confirmation (owner only).
func (h *HTTP) adminUpdateService(w http.ResponseWriter, r *http.Request) {
	a := auth.MustPrincipal(r)
	var in struct {
		Status              *string        `json:"status"`
		CityIDs             *[]int64       `json:"city_ids"`
		TestPhones          *[]string      `json:"test_phones"`
		NameEN              *string        `json:"name_en"`
		NameHI              *string        `json:"name_hi"`
		NameMR              *string        `json:"name_mr"`
		SortOrder           *int           `json:"sort_order"`
		AccentColor         *string        `json:"accent_color"`
		LicenceRequirements *[]requirement `json:"licence_requirements"`
		LicenceConfirmed    *bool          `json:"licence_confirmed"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.LicenceConfirmed != nil && a.Role != auth.RoleOwner {
		httpx.WriteError(w, r, httpx.Forbidden("Only the owner can confirm a platform licence."))
		return
	}
	var out Service
	err := db.WithTx(r.Context(), h.Catalog.Pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(r.Context(), `SELECT `+serviceColumns+` FROM services WHERE key = $1 FOR UPDATE`, r.PathValue("key"))
		if err != nil {
			return err
		}
		before, err := pgx.CollectExactlyOneRow(rows, scanService)
		if db.IsNoRows(err) {
			return httpx.NotFound("No such service.")
		}
		if err != nil {
			return err
		}
		s := before
		var v httpx.Validator
		if in.Status != nil {
			s.Status = *in.Status
			v.Check(slices.Contains([]string{"off", "testing", "live"}, s.Status), "status", "must be off, testing or live")
		}
		if in.CityIDs != nil {
			s.CityIDs = *in.CityIDs
			v.Check(len(s.CityIDs) <= 200, "city_ids", "at most 200 cities")
		}
		if in.TestPhones != nil {
			s.TestPhones = []string{}
			for _, p := range *in.TestPhones {
				norm, ok := auth.NormalizePhone(p)
				v.Check(ok, "test_phones", "every test phone must be a 10-digit mobile number")
				if ok && !slices.Contains(s.TestPhones, norm) {
					s.TestPhones = append(s.TestPhones, norm)
				}
			}
			v.Check(len(s.TestPhones) <= 50, "test_phones", "at most 50 test phones")
		}
		if in.NameEN != nil {
			s.NameEN = v.Text("name_en", *in.NameEN, 1, 60)
		}
		if in.NameHI != nil {
			s.NameHI = v.Text("name_hi", *in.NameHI, 0, 60)
		}
		if in.NameMR != nil {
			s.NameMR = v.Text("name_mr", *in.NameMR, 0, 60)
		}
		if in.SortOrder != nil {
			s.SortOrder = *in.SortOrder
		}
		if in.AccentColor != nil {
			s.AccentColor = *in.AccentColor
			v.Check(colorPattern.MatchString(s.AccentColor), "accent_color", "must be a colour like #F4741C")
		}
		if in.LicenceRequirements != nil {
			v.Check(len(*in.LicenceRequirements) <= 20, "licence_requirements", "at most 20 licences")
			for _, req := range *in.LicenceRequirements {
				v.Check(kindPattern.MatchString(req.Kind) && len(req.Label) >= 2 && len(req.Label) <= 80 && len(req.Note) <= 200,
					"licence_requirements", "each licence needs a kind (lower-case words) and a label")
			}
			raw, _ := json.Marshal(*in.LicenceRequirements)
			s.LicenceRequirements = raw
		}
		if in.LicenceConfirmed != nil {
			s.LicenceConfirmed = *in.LicenceConfirmed
		}
		if s.Status != "off" && s.NeedsPlatformLicence && !s.LicenceConfirmed {
			v.Check(false, "status", "this service needs the platform licence ("+s.PlatformLicenceNote+") confirmed by the owner first")
		}
		if err := v.Err(); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `UPDATE services SET status=$2, city_ids=$3, test_phones=$4, name_en=$5, name_hi=$6, name_mr=$7,
			sort_order=$8, accent_color=$9, licence_requirements=$10, licence_confirmed=$11, updated_by=$12, updated_at=now() WHERE key = $1`,
			s.Key, s.Status, s.CityIDs, s.TestPhones, s.NameEN, s.NameHI, s.NameMR, s.SortOrder, s.AccentColor, s.LicenceRequirements,
			s.LicenceConfirmed, a.ID); err != nil {
			return err
		}
		// Test phones are personal data: the audit record notes only how many there are.
		if err := audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, h.TrustProxy), Action: "update", Entity: "service",
			EntityID: s.Key,
			Before:   map[string]any{"status": before.Status, "city_ids": before.CityIDs, "test_phones": len(before.TestPhones), "licence_confirmed": before.LicenceConfirmed},
			After:    map[string]any{"status": s.Status, "city_ids": s.CityIDs, "test_phones": len(s.TestPhones), "licence_confirmed": s.LicenceConfirmed}}); err != nil {
			return err
		}
		out = s
		return nil
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.Catalog.Invalidate()
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"service": out})
}

// categoryKeyPattern is the shape of a category key.
var categoryKeyPattern = regexp.MustCompile(`^[a-z0-9_]{2,60}$`)

// categoryInput is the body for adding or changing a category.
type categoryInput struct {
	ServiceKey string  `json:"service_key"`
	ParentID   *int64  `json:"parent_id"`
	Key        string  `json:"key"`
	NameEN     *string `json:"name_en"`
	NameHI     *string `json:"name_hi"`
	NameMR     *string `json:"name_mr"`
	SortOrder  *int    `json:"sort_order"`
	IsActive   *bool   `json:"is_active"`
}

// loadCategory reads one category with its set-up.
func loadCategory(ctx context.Context, q db.Querier, id int64) (Category, error) {
	rows, err := q.Query(ctx, `SELECT `+categoryColumns+` FROM categories c JOIN category_config g ON g.category_id = c.id WHERE c.id = $1`, id)
	if err != nil {
		return Category{}, err
	}
	c, err := pgx.CollectExactlyOneRow(rows, scanCategory)
	if db.IsNoRows(err) {
		return c, httpx.NotFound("No such category.")
	}
	return c, err
}

// adminCreateCategory adds a category to a service (with the default set-up).
func (h *HTTP) adminCreateCategory(w http.ResponseWriter, r *http.Request) {
	a := auth.MustPrincipal(r)
	var in categoryInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var v httpx.Validator
	v.Check(categoryKeyPattern.MatchString(in.Key), "key", "lower-case letters, digits and _ (2 to 60)")
	name := ""
	if in.NameEN != nil {
		name = v.Text("name_en", *in.NameEN, 1, 60)
	}
	v.Check(name != "", "name_en", "is required")
	str := func(p *string) string {
		if p == nil {
			return ""
		}
		return strings.TrimSpace(*p)
	}
	hi, mr := str(in.NameHI), str(in.NameMR)
	v.Check(len([]rune(hi)) <= 60 && len([]rune(mr)) <= 60, "name_hi", "at most 60 characters")
	if err := v.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	sortOrder := 0
	if in.SortOrder != nil {
		sortOrder = *in.SortOrder
	}
	var out Category
	err := db.WithTx(r.Context(), h.Catalog.Pool, func(tx pgx.Tx) error {
		if in.ParentID != nil {
			var parentService string
			if err := tx.QueryRow(r.Context(), `SELECT service_key FROM categories WHERE id = $1`, *in.ParentID).Scan(&parentService); err != nil || parentService != in.ServiceKey {
				return httpx.Unprocessable("bad_parent", "The parent category must belong to the same service.")
			}
		}
		var id int64
		err := tx.QueryRow(r.Context(), `INSERT INTO categories (service_key, parent_id, key, name_en, name_hi, name_mr, sort_order)
			SELECT key, $2, $3, $4, $5, $6, $7 FROM services WHERE key = $1 RETURNING id`,
			in.ServiceKey, in.ParentID, in.Key, name, hi, mr, sortOrder).Scan(&id)
		if db.IsNoRows(err) {
			return httpx.Unprocessable("unknown_service", "No such service.")
		}
		if db.IsUniqueViolation(err, "") {
			return httpx.Conflict("category_exists", "A category with this key already exists.")
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `INSERT INTO category_config (category_id, updated_by) VALUES ($1, $2)`, id, a.ID); err != nil {
			return err
		}
		if out, err = loadCategory(r.Context(), tx, id); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, h.TrustProxy), Action: "create", Entity: "category",
			EntityID: in.Key, After: out})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.Catalog.Invalidate()
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"category": out})
}

// adminUpdateCategory renames, reorders or switches a category on or off.
func (h *HTTP) adminUpdateCategory(w http.ResponseWriter, r *http.Request) {
	a := auth.MustPrincipal(r)
	id, err := httpx.PathInt64(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var in categoryInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var out Category
	err = db.WithTx(r.Context(), h.Catalog.Pool, func(tx pgx.Tx) error {
		c, err := loadCategory(r.Context(), tx, id)
		if err != nil {
			return err
		}
		before := c
		var v httpx.Validator
		if in.NameEN != nil {
			c.NameEN = v.Text("name_en", *in.NameEN, 1, 60)
		}
		if in.NameHI != nil {
			c.NameHI = v.Text("name_hi", *in.NameHI, 0, 60)
		}
		if in.NameMR != nil {
			c.NameMR = v.Text("name_mr", *in.NameMR, 0, 60)
		}
		if in.SortOrder != nil {
			c.SortOrder = *in.SortOrder
		}
		if in.IsActive != nil {
			c.IsActive = *in.IsActive
		}
		if err := v.Err(); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `UPDATE categories SET name_en=$2, name_hi=$3, name_mr=$4, sort_order=$5, is_active=$6 WHERE id = $1`,
			id, c.NameEN, c.NameHI, c.NameMR, c.SortOrder, c.IsActive); err != nil {
			return err
		}
		out = c
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, h.TrustProxy), Action: "update", Entity: "category",
			EntityID: c.Key, Before: map[string]any{"name": before.NameEN, "active": before.IsActive}, After: map[string]any{"name": c.NameEN, "active": c.IsActive}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.Catalog.Invalidate()
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"category": out})
}

// specPattern is the shape of a spec template name (empty = none).
var specPattern = regexp.MustCompile(`^[a-z_]{0,40}$`)

// vehicleKinds are the values allowed in who_can_fulfil.
var vehicleKinds = []string{"bicycle", "bike", "three_wheeler", "mini_truck", "professional"}

// adminSetConfig replaces a category's set-up. The new set-up applies to new baskets only.
func (h *HTTP) adminSetConfig(w http.ResponseWriter, r *http.Request) {
	a := auth.MustPrincipal(r)
	id, err := httpx.PathInt64(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var in CategoryConfig
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var v httpx.Validator
	v.Check(slices.Contains([]string{"shop_wise", "pooled", "choose_seller", "mixed"}, in.SalesMode), "sales_mode", "must be shop_wise, pooled, choose_seller or mixed")
	v.Check(slices.Contains([]string{"aisle", "pedestal", "rows", "frosted"}, in.Layout), "layout", "must be aisle, pedestal, rows or frosted")
	v.Check(in.ReturnWindowHours >= 0 && in.ReturnWindowHours <= 2160, "return_window_hours", "must be 0 to 2160 hours")
	v.Check(slices.Contains([]string{"none", "reported_at_delivery", "size_or_defect", "defects_only", "unopened"}, in.ReturnCondition), "return_condition", "unknown return condition")
	v.Check(in.CommissionBP >= 0 && in.CommissionBP <= 5000, "commission_bp", "must be 0 to 5000 basis points")
	v.Check(in.MaxRadiusM >= 300 && in.MaxRadiusM <= 50000, "max_radius_m", "must be 300 to 50000 metres")
	v.Check(specPattern.MatchString(in.SpecTemplate), "spec_template", "lower-case letters and _")
	v.Check(len(in.WhoCanFulfil) >= 1, "who_can_fulfil", "choose at least one")
	for _, k := range in.WhoCanFulfil {
		v.Check(slices.Contains(vehicleKinds, k), "who_can_fulfil", "must be from "+strings.Join(vehicleKinds, ", "))
	}
	if len(in.CustomerOptions) == 0 {
		in.CustomerOptions = json.RawMessage(`{}`)
	}
	var opts map[string]any
	v.Check(json.Unmarshal(in.CustomerOptions, &opts) == nil && len(in.CustomerOptions) <= 4096, "customer_options", "must be a small JSON object")
	if err := v.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var out Category
	err = db.WithTx(r.Context(), h.Catalog.Pool, func(tx pgx.Tx) error {
		before, err := loadCategory(r.Context(), tx, id)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `UPDATE category_config SET sales_mode=$2, layout=$3, allow_split=$4, return_window_hours=$5,
			return_condition=$6, razorpay_enabled=$7, cod_enabled=$8, prescription_required=$9, otp_to_start=$10, commission_bp=$11,
			max_radius_m=$12, spec_template=$13, who_can_fulfil=$14, customer_options=$15, updated_by=$16, updated_at=now() WHERE category_id = $1`,
			id, in.SalesMode, in.Layout, in.AllowSplit, in.ReturnWindowHours, in.ReturnCondition, in.RazorpayEnabled, in.CODEnabled,
			in.PrescriptionRequired, in.OTPToStart, in.CommissionBP, in.MaxRadiusM, in.SpecTemplate, in.WhoCanFulfil, in.CustomerOptions, a.ID); err != nil {
			return err
		}
		if out, err = loadCategory(r.Context(), tx, id); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, h.TrustProxy), Action: "update_config", Entity: "category",
			EntityID: before.Key, Before: before.Config, After: out.Config})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.Catalog.Invalidate()
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"category": out})
}
