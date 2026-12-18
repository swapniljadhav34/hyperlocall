package services

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/media"
	"hyperlocall/internal/partners"
	"hyperlocall/internal/perms"
	"hyperlocall/internal/settings"
)

// HTTP serves the services routes.
type HTTP struct {
	// Catalog is the cached services and categories.
	Catalog *Catalog
	// Tokens checks sign-in (optional on the public route, to recognise testing phones).
	Tokens *auth.Tokens
	// TrustProxy makes ClientIP read X-Forwarded-For (behind Caddy only).
	TrustProxy bool
	// Changed is called after a switchboard change, so cached start answers (tabs, banners) are
	// rebuilt at once: a service switched off disappears now, not after the cache expires.
	Changed func(ctx context.Context)
	// Settings holds the owner's cleared outside sign-offs (nil in tests = none cleared).
	Settings *settings.Store
	// Pictures describes category pictures for the apps (nil in tests = categories go out without them).
	Pictures func(ctx context.Context, ids []string) (map[string]*media.View, error)
}

// withPictures fills Image on every category in list that has a picture of its own. A failure
// only leaves the pictures out: the apps then show a product photo or the name.
func (h *HTTP) withPictures(ctx context.Context, list []Visible) {
	if h.Pictures == nil {
		return
	}
	ids := []string{}
	for _, v := range list {
		for _, c := range v.Categories {
			if c.ImageID != nil {
				ids = append(ids, *c.ImageID)
			}
		}
	}
	if len(ids) == 0 {
		return
	}
	views, err := h.Pictures(ctx, ids)
	if err != nil {
		return
	}
	for i := range list {
		for j := range list[i].Categories {
			if id := list[i].Categories[j].ImageID; id != nil {
				list[i].Categories[j].Image = views[*id]
			}
		}
	}
}

// Routes registers the endpoints.
func (h *HTTP) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/services", h.visible)
	mux.HandleFunc("GET /v1/services/visible", h.visible)
	mux.HandleFunc("GET /v1/directory/{key}", h.directory)
	partner := h.Tokens.Require([]string{auth.KindPartner})
	mux.Handle("GET /v1/partner/services", partner(http.HandlerFunc(h.partnerServices)))
	mux.Handle("PUT /v1/partner/store/directory-contact", partner(http.HandlerFunc(h.setDirectoryContact)))
	mux.HandleFunc("POST /v1/directory/{key}/stores/{id}/lead", h.directoryLead)
	edit := perms.AdminRoute(h.Tokens, perms.AdminServicesEdit)
	read := perms.AdminRoute(h.Tokens, perms.AdminReadOnly)
	mux.Handle("GET /v1/admin/services", read(http.HandlerFunc(h.adminList)))
	mux.Handle("PATCH /v1/admin/services/{key}", edit(http.HandlerFunc(h.adminUpdateService)))
	mux.Handle("POST /v1/admin/categories", edit(http.HandlerFunc(h.adminCreateCategory)))
	mux.Handle("PATCH /v1/admin/categories/{id}", edit(http.HandlerFunc(h.adminUpdateCategory)))
	mux.Handle("PUT /v1/admin/categories/{id}/config", edit(http.HandlerFunc(h.adminSetConfig)))
}

// callerPhone returns the signed-in customer's phone, or "" (signed-out visitors see only live
// services). A token that is sent but no longer valid (expired) is refused with 401, so the app
// refreshes its sign-in and asks again: answering as if signed out would quietly hide the services
// on trial from their test customers.
func (h *HTTP) callerPhone(r *http.Request) (string, error) {
	raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || raw == "" {
		return "", nil
	}
	p, err := h.Tokens.Parse(raw)
	if err != nil {
		return "", httpx.Unauthorized("Sign in again.")
	}
	if p.Kind != auth.KindCustomer {
		return "", nil
	}
	var phone *string
	_ = h.Catalog.Pool.QueryRow(r.Context(), `SELECT phone FROM users WHERE id = $1 AND deleted_at IS NULL AND NOT is_blocked`, p.ID).Scan(&phone)
	if phone == nil {
		return "", nil
	}
	return *phone, nil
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
	phone, err := h.callerPhone(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := h.Catalog.VisibleAt(r.Context(), place, phone)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.withPictures(r.Context(), list)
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
		TestStoreIDs        *[]string      `json:"test_store_ids"`
		TestPilotIDs        *[]string      `json:"test_pilot_ids"`
		TestZoneIDs         *[]int64       `json:"test_zone_ids"`
		NameEN              *string        `json:"name_en"`
		NameHI              *string        `json:"name_hi"`
		NameMR              *string        `json:"name_mr"`
		SortOrder           *int           `json:"sort_order"`
		AccentColor         *string        `json:"accent_color"`
		LicenceRequirements *[]requirement `json:"licence_requirements"`
		LicenceConfirmed    *bool          `json:"licence_confirmed"`
		Sec95               *bool          `json:"sec95"`
		Mode                *string        `json:"mode"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.LicenceConfirmed != nil && a.Role != auth.RoleOwner {
		httpx.WriteError(w, r, httpx.Forbidden("Only the owner can confirm a platform licence."))
		return
	}
	if (in.Sec95 != nil || in.Mode != nil) && a.Role != auth.RoleOwner {
		httpx.WriteError(w, r, httpx.Forbidden("Only the owner can change a service's tax flag or mode."))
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
		if in.TestStoreIDs != nil {
			s.TestStoreIDs = uniqueIDs(*in.TestStoreIDs)
			v.Check(len(s.TestStoreIDs) <= 100 && allUUIDs(s.TestStoreIDs), "test_store_ids", "at most 100 store ids")
		}
		if in.TestPilotIDs != nil {
			s.TestPilotIDs = uniqueIDs(*in.TestPilotIDs)
			v.Check(len(s.TestPilotIDs) <= 100 && allUUIDs(s.TestPilotIDs), "test_pilot_ids", "at most 100 pilot ids")
		}
		if in.TestZoneIDs != nil {
			s.TestZoneIDs = slices.Compact(slices.Sorted(slices.Values(*in.TestZoneIDs)))
			v.Check(len(s.TestZoneIDs) <= 100, "test_zone_ids", "at most 100 zones")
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
		if in.Sec95 != nil {
			s.Sec95 = *in.Sec95
		}
		if in.Mode != nil {
			s.Mode = *in.Mode
			v.Check(s.Mode == ModeTransactional || s.Mode == ModeDirectory, "mode", "must be transactional or directory_lead_gen")
			v.Check(s.Mode != ModeDirectory || s.DirectoryAllowed, "mode", "this service cannot run as a directory (no business to contact)")
		}
		if s.Status != "off" && s.NeedsPlatformLicence && !s.LicenceConfirmed {
			v.Check(false, "status", "this service needs the platform licence ("+s.PlatformLicenceNote+") confirmed by the owner first")
		}
		if err := v.Err(); err != nil {
			return err
		}
		// Outside sign-offs (CA/Lawyer): a transactional service waiting for one may not go live.
		goingLive := s.Status == "live" && s.Mode == ModeTransactional && (before.Status != "live" || before.Mode != ModeTransactional)
		if open := OpenSignOffs(s.Key, h.clearedSignOffs()); goingLive && len(open) > 0 {
			return httpx.Unprocessable("signoff_pending", "Waiting for the "+open[0].Who+" sign-off: "+open[0].Text+". Mark it cleared in Compliance first.")
		}
		// Section 9(5): HyperLocall would owe this service's GST, so only the owner puts it live (CA).
		if s.Sec95 && s.Status == "live" && before.Status != "live" && a.Role != auth.RoleOwner {
			return httpx.Forbidden("Only the owner can put this service live: HyperLocall may owe its GST under section 9(5).")
		}
		if _, err := tx.Exec(r.Context(), `UPDATE services SET status=$2, city_ids=$3, test_phones=$4, name_en=$5, name_hi=$6, name_mr=$7,
			sort_order=$8, accent_color=$9, licence_requirements=$10, licence_confirmed=$11, updated_by=$12, updated_at=now(), sec95=$13, mode=$14,
			test_store_ids=$15::uuid[], test_pilot_ids=$16::uuid[], test_zone_ids=$17 WHERE key = $1`,
			s.Key, s.Status, s.CityIDs, s.TestPhones, s.NameEN, s.NameHI, s.NameMR, s.SortOrder, s.AccentColor, s.LicenceRequirements,
			s.LicenceConfirmed, a.ID, s.Sec95, s.Mode, s.TestStoreIDs, s.TestPilotIDs, s.TestZoneIDs); err != nil {
			return err
		}
		// Test phones are personal data: the audit record notes only how many there are.
		if err := audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, h.TrustProxy), Action: "update", Entity: "service",
			EntityID: s.Key,
			Before: map[string]any{"status": before.Status, "city_ids": before.CityIDs, "test_phones": len(before.TestPhones), "test_stores": len(before.TestStoreIDs), "test_pilots": len(before.TestPilotIDs), "test_zones": before.TestZoneIDs, "licence_confirmed": before.LicenceConfirmed,
				"sec95": before.Sec95, "mode": before.Mode},
			After: map[string]any{"status": s.Status, "city_ids": s.CityIDs, "test_phones": len(s.TestPhones), "test_stores": len(s.TestStoreIDs), "test_pilots": len(s.TestPilotIDs), "test_zones": s.TestZoneIDs, "licence_confirmed": s.LicenceConfirmed,
				"sec95": s.Sec95, "mode": s.Mode}}); err != nil {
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
	if h.Changed != nil {
		h.Changed(r.Context())
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"service": out})
}

// clearedSignOffs returns the sign-offs the owner has marked cleared.
func (h *HTTP) clearedSignOffs() []string {
	if h.Settings == nil {
		return nil
	}
	return h.Settings.List(SignOffSetting)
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
	// ImageID sets the category's picture (a public image uploaded through POST /v1/media); ""
	// removes it.
	ImageID *string `json:"image_id"`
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
		if in.ImageID != nil {
			if *in.ImageID == "" {
				c.ImageID = nil
			} else {
				var ok bool
				if err := tx.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM media_assets WHERE id::text = $1 AND kind = 'image'
					AND visibility = 'public' AND status = 'ready')`, *in.ImageID).Scan(&ok); err != nil {
					return err
				}
				if !ok {
					return httpx.Unprocessable("bad_image", "Choose an uploaded picture for this category.")
				}
				c.ImageID = in.ImageID
			}
		}
		if _, err := tx.Exec(r.Context(), `UPDATE categories SET name_en=$2, name_hi=$3, name_mr=$4, sort_order=$5, is_active=$6, image_id=$7::uuid WHERE id = $1`,
			id, c.NameEN, c.NameHI, c.NameMR, c.SortOrder, c.IsActive, c.ImageID); err != nil {
			return err
		}
		out = c
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, h.TrustProxy), Action: "update", Entity: "category",
			EntityID: c.Key, Before: map[string]any{"name": before.NameEN, "active": before.IsActive, "image": before.ImageID},
			After: map[string]any{"name": c.NameEN, "active": c.IsActive, "image": c.ImageID}})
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
	if in.GoodsClass == "" {
		in.GoodsClass = "general"
	}
	v.Check(slices.Contains([]string{"general", "food", "chemical", "medicine"}, in.GoodsClass), "goods_class", "must be general, food, chemical or medicine")
	v.Check(in.PerishableMinutes >= 0 && in.PerishableMinutes <= 600, "perishable_minutes", "must be 0 (not perishable) to 600 minutes")
	if in.Sorts == nil {
		in.Sorts = []string{}
	}
	for _, k := range in.Sorts {
		v.Check(IsSortKey(k), "sorts", "unknown sort key "+k)
	}
	v.Check(len(in.Sorts) <= len(Sorts), "sorts", "too many sorts")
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
			max_radius_m=$12, spec_template=$13, who_can_fulfil=$14, customer_options=$15, updated_by=$16, goods_class=$17, perishable_minutes=$18,
			sorts=$19, updated_at=now() WHERE category_id = $1`,
			id, in.SalesMode, in.Layout, in.AllowSplit, in.ReturnWindowHours, in.ReturnCondition, in.RazorpayEnabled, in.CODEnabled,
			in.PrescriptionRequired, in.OTPToStart, in.CommissionBP, in.MaxRadiusM, in.SpecTemplate, in.WhoCanFulfil, in.CustomerOptions, a.ID,
			in.GoodsClass, in.PerishableMinutes, in.Sorts); err != nil {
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

// uniqueIDs trims and de-duplicates a list of ids.
func uniqueIDs(in []string) []string {
	out := []string{}
	for _, id := range in {
		id = strings.ToLower(strings.TrimSpace(id))
		if id != "" && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// uuidPattern is the text form of a UUID.
var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// allUUIDs reports whether every id is a UUID.
func allUUIDs(ids []string) bool {
	for _, id := range ids {
		if !uuidPattern.MatchString(id) {
			return false
		}
	}
	return true
}

// partnerServices lists the services the signed-in store may see in the partner app (live ones, and
// testing ones that list this store). An off service never appears in menus or onboarding.
func (h *HTTP) partnerServices(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	keys, err := h.Catalog.StoreServices(r.Context(), p.StoreID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	svcs, cats, err := h.Catalog.snapshot(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	type entry struct {
		Key                 string          `json:"key"`
		NameEN              string          `json:"name_en"`
		NameHI              string          `json:"name_hi"`
		NameMR              string          `json:"name_mr"`
		SoldAs              string          `json:"sold_as"`
		Mode                string          `json:"mode"`
		Testing             bool            `json:"testing,omitempty"`
		LicenceRequirements json.RawMessage `json:"licence_requirements"`
		Categories          []Category      `json:"categories"`
	}
	out := []entry{}
	for _, s := range svcs {
		if !slices.Contains(keys, s.Key) {
			continue
		}
		e := entry{Key: s.Key, NameEN: s.NameEN, NameHI: s.NameHI, NameMR: s.NameMR, SoldAs: s.SoldAs, Mode: s.Mode, Testing: s.Status == "testing",
			LicenceRequirements: s.LicenceRequirements, Categories: []Category{}}
		for _, c := range cats {
			if c.ServiceKey == s.Key && c.IsActive {
				e.Categories = append(e.Categories, c)
			}
		}
		out = append(out, e)
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"services": out})
}

// directoryEntry is one business in a directory_lead_gen service: contact only, never an order.
type directoryEntry struct {
	StoreID    string `json:"store_id"`
	StoreName  string `json:"store_name"`
	SellerName string `json:"seller_name"`
	Address    string `json:"address"`
	Phone      string `json:"phone"`
	WhatsApp   bool   `json:"whatsapp"`
	DistanceM  int    `json:"distance_m"`
	OpenNow    bool   `json:"open_now"`
	// Licences are the store's verified licence numbers this service needs ("FSSAI 1234…").
	Licences string `json:"licences"`
}

// directory lists the businesses of a directory_lead_gen service near a point (?lat=&lng=), with
// their public contact for Call and WhatsApp. A service that is off, hidden here, or transactional
// answers 404, exactly like an unknown one.
func (h *HTTP) directory(w http.ResponseWriter, r *http.Request) {
	lat, okLat := httpx.QueryFloat(r, "lat")
	lng, okLng := httpx.QueryFloat(r, "lng")
	if !okLat || !okLng || lat < -90 || lat > 90 || lng < -180 || lng > 180 {
		httpx.WriteError(w, r, httpx.BadRequest("location_required", "Send lat and lng."))
		return
	}
	key := r.PathValue("key")
	place, err := Locate(r.Context(), h.Catalog.Pool, lat, lng)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	phone, err := h.callerPhone(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	visible, err := h.Catalog.VisibleAt(r.Context(), place, phone)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if !slices.ContainsFunc(visible, func(v Visible) bool { return v.Key == key && v.Mode == ModeDirectory }) {
		httpx.WriteError(w, r, httpx.NotFound("Not found."))
		return
	}
	rows, err := h.Catalog.Pool.Query(r.Context(), `SELECT s.id::text, s.name, CASE WHEN pa.legal_name <> '' THEN pa.legal_name ELSE pa.display_name END,
		s.address, s.contact_phone, s.contact_whatsapp, round(ST_Distance(s.location, ST_SetSRID(ST_MakePoint($2, $1), 4326)::geography))::int,
		s.is_open, s.takes_scheduled, s.hours,
		coalesce((SELECT string_agg(upper(l.kind) || ' ' || l.number, ' · ' ORDER BY l.kind) FROM partner_licences l
			WHERE l.partner_id = s.partner_id AND l.status = 'verified' AND (l.expires_on IS NULL OR l.expires_on > current_date)
			  AND l.kind IN (SELECT jsonb_array_elements(sv.licence_requirements) ->> 'kind')), '')
		FROM store_services ss JOIN stores s ON s.id = ss.store_id JOIN partners pa ON pa.id = s.partner_id JOIN services sv ON sv.key = ss.service_key
		WHERE ss.service_key = $3 AND s.can_sell AND s.contact_phone <> ''
		  AND (sv.status <> 'testing' OR cardinality(sv.test_store_ids) = 0 OR s.id = ANY(sv.test_store_ids))
		  AND ST_DWithin(s.location, ST_SetSRID(ST_MakePoint($2, $1), 4326)::geography, s.delivery_radius_m)
		ORDER BY 7 LIMIT 60`, lat, lng, key)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (directoryEntry, error) {
		var e directoryEntry
		var st partners.Store
		err := row.Scan(&e.StoreID, &e.StoreName, &e.SellerName, &e.Address, &e.Phone, &e.WhatsApp, &e.DistanceM, &st.IsOpen, &st.TakesScheduled, &st.Hours, &e.Licences)
		e.OpenNow = partners.OpenNow(st, time.Now())
		return e, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"service": key, "mode": ModeDirectory, "businesses": out})
}

// directoryLead counts one tap on Call or WhatsApp (?channel=call|whatsapp) for the business's
// report. Nothing about the person is kept.
func (h *HTTP) directoryLead(w http.ResponseWriter, r *http.Request) {
	channel := r.URL.Query().Get("channel")
	if channel != "call" && channel != "whatsapp" {
		httpx.WriteError(w, r, httpx.BadRequest("bad_channel", "channel must be call or whatsapp"))
		return
	}
	s, ok, err := h.Catalog.Get(r.Context(), r.PathValue("key"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if !ok || s.Mode != ModeDirectory || s.Status == "off" {
		httpx.WriteError(w, r, httpx.NotFound("Not found."))
		return
	}
	tag, err := h.Catalog.Pool.Exec(r.Context(), `INSERT INTO directory_leads (store_id, channel, taps)
		SELECT st.id, $2, 1 FROM stores st JOIN store_services ss ON ss.store_id = st.id AND ss.service_key = $3
		WHERE st.id::text = $1 AND st.contact_phone <> ''
		ON CONFLICT (store_id, day, channel) DO UPDATE SET taps = directory_leads.taps + 1`, r.PathValue("id"), channel, s.Key)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.WriteError(w, r, httpx.NotFound("Not found."))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// setDirectoryContact sets the store's public contact for directory listings (owner or manager).
// Body: {"phone":"98xxxxxxxx","whatsapp":true}; an empty phone removes the store from directories.
func (h *HTTP) setDirectoryContact(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	if err := perms.RequireStoreRole(p, perms.RoleOwner, perms.RoleManager); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var in struct {
		Phone    string `json:"phone"`
		WhatsApp bool   `json:"whatsapp"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	phone := ""
	if strings.TrimSpace(in.Phone) != "" {
		norm, ok := auth.NormalizePhone(in.Phone)
		if !ok {
			httpx.WriteError(w, r, httpx.Unprocessable("bad_phone", "Give a 10-digit mobile number."))
			return
		}
		phone = norm
	}
	err := db.WithTx(r.Context(), h.Catalog.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(r.Context(), `UPDATE stores SET contact_phone = $2, contact_whatsapp = $3 WHERE id::text = $1`, p.StoreID, phone, in.WhatsApp && phone != "")
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return httpx.NotFound("No store selected.")
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: httpx.ClientIP(r, h.TrustProxy), Action: "update", Entity: "store_contact",
			EntityID: p.StoreID, After: map[string]any{"listed": phone != "", "whatsapp": in.WhatsApp && phone != ""}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
