// Package services holds the services HyperLocall offers (groups → services → categories), the
// switchboard that puts each one off, in testing (listed phones only) or live (every city or chosen
// ones), the admin's category set-up, and the visibility rule (MASTER_PROMPT 4.2):
//
// A service tab — and its categories, banners and search results — appears only when ALL are true:
//  1. the switchboard has it live in this city, or testing for this phone;
//  2. its platform licence gate is confirmed (when it has one);
//  3. at least one approved business is active (open now, or taking scheduled orders), covers this
//     place, and has at least one thing to sell or book.
//
// Otherwise it is hidden completely. The server also refuses orders for anything not live here.
package services

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/media"
	"hyperlocall/internal/partners"
	"hyperlocall/internal/places"
)

// Service is one service with its switchboard state.
type Service struct {
	Key                  string          `json:"key"`
	GroupKey             string          `json:"group_key"`
	NameEN               string          `json:"name_en"`
	NameHI               string          `json:"name_hi"`
	NameMR               string          `json:"name_mr"`
	SoldAs               string          `json:"sold_as"`
	FulfilledBy          string          `json:"fulfilled_by"`
	AccentColor          string          `json:"accent_color"`
	LicenceRequirements  json.RawMessage `json:"licence_requirements"`
	NeedsPlatformLicence bool            `json:"needs_platform_licence"`
	PlatformLicenceNote  string          `json:"platform_licence_note"`
	LicenceConfirmed     bool            `json:"licence_confirmed"`
	Status               string          `json:"status"`
	CityIDs              []int64         `json:"city_ids"`
	TestPhones           []string        `json:"test_phones,omitempty"`
	// TestStoreIDs, TestPilotIDs and TestZoneIDs are the rest of the testing allow-list: stores that
	// see the service in the partner app, pilots offered its jobs, and zones (geofences) whose
	// customers see it. Empty store or pilot lists mean any approved one may fulfil testers' orders.
	TestStoreIDs []string `json:"test_store_ids"`
	TestPilotIDs []string `json:"test_pilot_ids"`
	TestZoneIDs  []int64  `json:"test_zone_ids"`
	// DirectoryAllowed says the service may run in directory_lead_gen mode.
	DirectoryAllowed bool      `json:"directory_allowed"`
	SortOrder        int       `json:"sort_order"`
	UpdatedBy        string    `json:"updated_by,omitempty"`
	UpdatedAt        time.Time `json:"updated_at"`
	// Sec95 marks a service whose GST HyperLocall would pay under section 9(5) (restaurant food,
	// home services by unregistered providers). Only the owner may put it live. (CA)
	Sec95 bool `json:"sec95"`
	// Mode is "transactional" (orders and bookings in the app) or "directory_lead_gen" (businesses are
	// listed with Call and WhatsApp only; nothing is ordered or paid through HyperLocall).
	Mode string `json:"mode"`
}

// Service modes.
const (
	ModeTransactional = "transactional"
	ModeDirectory     = "directory_lead_gen"
)

// Category is one category with its set-up.
type Category struct {
	ID         int64  `json:"id"`
	ServiceKey string `json:"service_key"`
	ParentID   *int64 `json:"parent_id,omitempty"`
	Key        string `json:"key"`
	NameEN     string `json:"name_en"`
	NameHI     string `json:"name_hi"`
	NameMR     string `json:"name_mr"`
	SortOrder  int    `json:"sort_order"`
	IsActive   bool   `json:"is_active"`
	// ImageID is the category's own picture (a public image), nil when it has none.
	ImageID *string `json:"image_id,omitempty"`
	// Image is how the apps show ImageID (filled by the HTTP layer; not stored).
	Image  *media.View    `json:"image,omitempty"`
	Config CategoryConfig `json:"config"`
}

// CategoryConfig is the admin's set-up of a category.
type CategoryConfig struct {
	SalesMode            string          `json:"sales_mode"`
	Layout               string          `json:"layout"`
	AllowSplit           bool            `json:"allow_split"`
	ReturnWindowHours    int             `json:"return_window_hours"`
	ReturnCondition      string          `json:"return_condition"`
	RazorpayEnabled      bool            `json:"razorpay_enabled"`
	CODEnabled           bool            `json:"cod_enabled"`
	PrescriptionRequired bool            `json:"prescription_required"`
	OTPToStart           bool            `json:"otp_to_start"`
	CommissionBP         int             `json:"commission_bp"`
	MaxRadiusM           int             `json:"max_radius_m"`
	SpecTemplate         string          `json:"spec_template"`
	WhoCanFulfil         []string        `json:"who_can_fulfil"`
	CustomerOptions      json.RawMessage `json:"customer_options"`
	// GoodsClass says which goods must not ride together (general, food, chemical, medicine).
	GoodsClass string `json:"goods_class"`
	// PerishableMinutes is the longest the goods may be on the road (0 = not perishable).
	PerishableMinutes int `json:"perishable_minutes"`
	// Sorts are the sort keys offered in this category (see Sorts); empty = every sort.
	Sorts []string `json:"sorts"`
}

// Catalog reads and caches the services and categories (15 seconds), so the visibility rule costs
// almost nothing per request and a console change applies within seconds.
type Catalog struct {
	// Pool is the database.
	Pool *pgxpool.Pool

	// mu protects the cached copy below.
	mu         sync.Mutex
	services   []Service
	categories []Category
	loadedAt   time.Time
}

// cacheFor is how long the cached services and categories are trusted.
const cacheFor = 15 * time.Second

// serviceColumns are the columns read into Service.
const serviceColumns = `key, group_key, name_en, name_hi, name_mr, sold_as, fulfilled_by, accent_color, licence_requirements,
	needs_platform_licence, platform_licence_note, licence_confirmed, status, city_ids, test_phones, sort_order, updated_by, updated_at, sec95, mode,
	test_store_ids::text[], test_pilot_ids::text[], test_zone_ids, directory_allowed`

// scanService reads one Service row.
func scanService(row pgx.CollectableRow) (Service, error) {
	var s Service
	err := row.Scan(&s.Key, &s.GroupKey, &s.NameEN, &s.NameHI, &s.NameMR, &s.SoldAs, &s.FulfilledBy, &s.AccentColor, &s.LicenceRequirements,
		&s.NeedsPlatformLicence, &s.PlatformLicenceNote, &s.LicenceConfirmed, &s.Status, &s.CityIDs, &s.TestPhones, &s.SortOrder, &s.UpdatedBy, &s.UpdatedAt, &s.Sec95, &s.Mode,
		&s.TestStoreIDs, &s.TestPilotIDs, &s.TestZoneIDs, &s.DirectoryAllowed)
	return s, err
}

// categoryColumns are the columns read into Category.
const categoryColumns = `c.id, c.service_key, c.parent_id, c.key, c.name_en, c.name_hi, c.name_mr, c.sort_order, c.is_active, c.image_id::text,
	g.sales_mode, g.layout, g.allow_split, g.return_window_hours, g.return_condition, g.razorpay_enabled, g.cod_enabled,
	g.prescription_required, g.otp_to_start, g.commission_bp, g.max_radius_m, g.spec_template, g.who_can_fulfil, g.customer_options,
	g.goods_class, g.perishable_minutes, g.sorts`

// scanCategory reads one Category row.
func scanCategory(row pgx.CollectableRow) (Category, error) {
	var c Category
	g := &c.Config
	err := row.Scan(&c.ID, &c.ServiceKey, &c.ParentID, &c.Key, &c.NameEN, &c.NameHI, &c.NameMR, &c.SortOrder, &c.IsActive, &c.ImageID,
		&g.SalesMode, &g.Layout, &g.AllowSplit, &g.ReturnWindowHours, &g.ReturnCondition, &g.RazorpayEnabled, &g.CODEnabled,
		&g.PrescriptionRequired, &g.OTPToStart, &g.CommissionBP, &g.MaxRadiusM, &g.SpecTemplate, &g.WhoCanFulfil, &g.CustomerOptions,
		&g.GoodsClass, &g.PerishableMinutes, &g.Sorts)
	return c, err
}

// LoadServices reads every service, in display order.
func LoadServices(ctx context.Context, q db.Querier) ([]Service, error) {
	rows, err := q.Query(ctx, `SELECT `+serviceColumns+` FROM services ORDER BY sort_order, key`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanService)
}

// LoadCategories reads every category with its set-up, in display order.
func LoadCategories(ctx context.Context, q db.Querier) ([]Category, error) {
	rows, err := q.Query(ctx, `SELECT `+categoryColumns+` FROM categories c JOIN category_config g ON g.category_id = c.id
		ORDER BY c.service_key, c.sort_order, c.id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanCategory)
}

// snapshot returns the cached services and categories, reloading when stale.
func (c *Catalog) snapshot(ctx context.Context) ([]Service, []Category, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.services != nil && time.Since(c.loadedAt) < cacheFor {
		return c.services, c.categories, nil
	}
	svcs, err := LoadServices(ctx, c.Pool)
	if err != nil {
		return nil, nil, err
	}
	cats, err := LoadCategories(ctx, c.Pool)
	if err != nil {
		return nil, nil, err
	}
	c.services, c.categories, c.loadedAt = svcs, cats, time.Now()
	return svcs, cats, nil
}

// Invalidate forgets the cached copy (called after a console change).
func (c *Catalog) Invalidate() {
	c.mu.Lock()
	c.loadedAt = time.Time{}
	c.mu.Unlock()
}

// switchedOn reports whether the switchboard shows a service to a customer at a place (city and
// zone) with this phone, and whether it is in testing. phone may be "" (signed-out visitor).
// Testing reaches only listed phones and customers standing in a listed zone (geofence).
func switchedOn(s Service, cityID, zoneID int64, phone string) (shown, testing bool) {
	if s.NeedsPlatformLicence && !s.LicenceConfirmed {
		return false, false
	}
	switch s.Status {
	case "live":
		return len(s.CityIDs) == 0 || slices.Contains(s.CityIDs, cityID), false
	case "testing":
		byPhone := phone != "" && slices.Contains(s.TestPhones, phone)
		byZone := zoneID != 0 && slices.Contains(s.TestZoneIDs, zoneID)
		return byPhone || byZone, true
	}
	return false, false
}

// storeAllowed reports whether a store may see and fulfil a service: live services are open to
// every approved store; a testing service only to its listed stores (any store when none are
// listed, so testers' orders can still be filled); an off service to none.
func storeAllowed(s Service, storeID string, strict bool) bool {
	if s.NeedsPlatformLicence && !s.LicenceConfirmed {
		return false
	}
	switch s.Status {
	case "live":
		return true
	case "testing":
		if len(s.TestStoreIDs) == 0 {
			return !strict
		}
		return slices.Contains(s.TestStoreIDs, storeID)
	}
	return false
}

// pilotAllowed reports whether a pilot may be offered a job of a service: any pilot for a live
// service, listed pilots for a testing one (any when none are listed), and none when it is off.
func pilotAllowed(s Service, pilotID string) bool {
	if s.NeedsPlatformLicence && !s.LicenceConfirmed {
		return false
	}
	switch s.Status {
	case "live":
		return true
	case "testing":
		return len(s.TestPilotIDs) == 0 || slices.Contains(s.TestPilotIDs, pilotID)
	}
	return false
}

// SupplySource answers which of the given services have at least one active business that covers
// the point and has something to sell or book. The stores source is built in; bookings (step 10)
// adds the professionals source.
type SupplySource func(ctx context.Context, q db.Querier, lat, lng float64, serviceKeys []string, at time.Time) (map[string]bool, error)

// supply holds the registered sources.
var supply struct {
	mu      sync.RWMutex
	sources []SupplySource
}

// RegisterSupplySource adds a source of supply for the visibility rule.
func RegisterSupplySource(s SupplySource) {
	supply.mu.Lock()
	defer supply.mu.Unlock()
	supply.sources = append(supply.sources, s)
}

// init registers the stores source.
func init() { RegisterSupplySource(storeSupply) }

// storeSupply finds services served by a selling store that covers the point, has items (a
// directory listing needs none), is allowed by a testing store allow-list, and is open now or takes
// scheduled orders.
func storeSupply(ctx context.Context, q db.Querier, lat, lng float64, keys []string, at time.Time) (map[string]bool, error) {
	rows, err := q.Query(ctx, `SELECT ss.service_key, s.is_open, s.takes_scheduled, s.hours,
		ARRAY(SELECT to_char(h.day, 'YYYY-MM-DD') FROM store_holidays h WHERE h.store_id = s.id AND h.day BETWEEN current_date - 1 AND current_date + 1)
		FROM store_services ss JOIN stores s ON s.id = ss.store_id JOIN services sv ON sv.key = ss.service_key
		WHERE (ss.item_count > 0 OR sv.mode = 'directory_lead_gen') AND s.can_sell AND ss.service_key = ANY($3)
		  AND (sv.status <> 'testing' OR cardinality(sv.test_store_ids) = 0 OR s.id = ANY(sv.test_store_ids))
		  AND ST_DWithin(s.location, ST_SetSRID(ST_MakePoint($2, $1), 4326)::geography, s.delivery_radius_m)
		LIMIT 500`, lat, lng, keys)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var key string
		var st partners.Store
		if err := rows.Scan(&key, &st.IsOpen, &st.TakesScheduled, &st.Hours, &st.Holidays); err != nil {
			return nil, err
		}
		if st.TakesScheduled || partners.OpenNow(st, at) {
			out[key] = true
		}
	}
	return out, rows.Err()
}

// Visible is a service tab as the customer app shows it.
type Visible struct {
	Key         string `json:"key"`
	GroupKey    string `json:"group_key"`
	NameEN      string `json:"name_en"`
	NameHI      string `json:"name_hi"`
	NameMR      string `json:"name_mr"`
	SoldAs      string `json:"sold_as"`
	AccentColor string `json:"accent_color"`
	// Mode is transactional or directory_lead_gen (the app shows Call and WhatsApp only).
	Mode       string     `json:"mode"`
	Testing    bool       `json:"testing,omitempty"`
	Categories []Category `json:"categories"`
}

// Place describes where the visibility question is asked.
type Place struct {
	Lat, Lng float64
	// CityID is the served city at the point (0 = outside every zone: nothing is shown).
	CityID int64
	// ZoneID is the zone at the point (testing may be limited to zones).
	ZoneID int64
}

// Locate finds the served city and zone of a point.
func Locate(ctx context.Context, q db.Querier, lat, lng float64) (Place, error) {
	zone, city, ok, err := places.ZoneAt(ctx, q, lat, lng)
	if err != nil || !ok {
		return Place{Lat: lat, Lng: lng}, err
	}
	return Place{Lat: lat, Lng: lng, CityID: city, ZoneID: zone}, nil
}

// VisibleAt applies the visibility rule for a place and phone (phone "" for a signed-out visitor).
func (c *Catalog) VisibleAt(ctx context.Context, at Place, phone string) ([]Visible, error) {
	out := []Visible{}
	if at.CityID == 0 {
		return out, nil // not a served area
	}
	svcs, cats, err := c.snapshot(ctx)
	if err != nil {
		return nil, err
	}
	var candidates []string
	testing := map[string]bool{}
	for _, s := range svcs {
		if shown, isTest := switchedOn(s, at.CityID, at.ZoneID, phone); shown {
			candidates = append(candidates, s.Key)
			testing[s.Key] = isTest
		}
	}
	if len(candidates) == 0 {
		return out, nil
	}
	supplied := map[string]bool{}
	supply.mu.RLock()
	sources := append([]SupplySource(nil), supply.sources...)
	supply.mu.RUnlock()
	now := time.Now()
	for _, src := range sources {
		found, err := src(ctx, c.Pool, at.Lat, at.Lng, candidates, now)
		if err != nil {
			return nil, err
		}
		for k, v := range found {
			supplied[k] = supplied[k] || v
		}
	}
	for _, s := range svcs {
		if !slices.Contains(candidates, s.Key) || !supplied[s.Key] {
			continue
		}
		v := Visible{Key: s.Key, GroupKey: s.GroupKey, NameEN: s.NameEN, NameHI: s.NameHI, NameMR: s.NameMR, SoldAs: s.SoldAs,
			AccentColor: s.AccentColor, Mode: s.Mode, Testing: testing[s.Key], Categories: []Category{}}
		for _, cat := range cats {
			if cat.ServiceKey == s.Key && cat.IsActive {
				v.Categories = append(v.Categories, cat)
			}
		}
		out = append(out, v)
	}
	return out, nil // services are already in the console's order
}

// VisibleKeys is VisibleAt reduced to the service keys (for filtering lists such as the wishlist).
func (c *Catalog) VisibleKeys(ctx context.Context, at Place, phone string) ([]string, error) {
	list, err := c.VisibleAt(ctx, at, phone)
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(list))
	for _, v := range list {
		keys = append(keys, v.Key)
	}
	return keys, nil
}

// ErrNotOrderable is returned when a service is not live (or not testing for this phone) here.
var ErrNotOrderable = httpx.Unprocessable("service_unavailable", "This service is not available here right now.")

// ErrDirectoryOnly is returned for a service in directory mode: contact the business directly.
var ErrDirectoryOnly = httpx.Unprocessable("directory_only", "Contact this business directly: orders for this service are not taken in the app.")

// ErrSellerNotRegistered is returned when a section 9(5) service would be sold by a seller without a
// GSTIN (HyperLocall would owe its GST) and the owner has not allowed that.
var ErrSellerNotRegistered = httpx.Unprocessable("seller_not_gst_registered", "This business cannot take orders in the app yet. Contact it directly.")

// RequireSec95Seller refuses a sale in a section 9(5) service by a seller without a GSTIN, unless the
// owner allowed it (setting tax.sec95_allow_unregistered; then HyperLocall pays the GST, CA).
func (c *Catalog) RequireSec95Seller(ctx context.Context, serviceKey, sellerGSTIN string, allowUnregistered bool) error {
	svcs, _, err := c.snapshot(ctx)
	if err != nil {
		return err
	}
	for _, s := range svcs {
		if s.Key == serviceKey && s.Sec95 && sellerGSTIN == "" && !allowUnregistered {
			return ErrSellerNotRegistered
		}
	}
	return nil
}

// RequireOrderable is RequireOrderableIn without a zone (a zone-limited test then does not apply).
func (c *Catalog) RequireOrderable(ctx context.Context, serviceKey string, cityID int64, phone string) error {
	return c.RequireOrderableIn(ctx, serviceKey, cityID, 0, phone)
}

// RequireOrderableIn is the server-side gate every order, booking and quote passes: the service must
// be switched on for this city, zone and phone, with its licence gate confirmed, and in transactional
// mode. Supply is checked by the order itself (the chosen store must sell; see RequireStore).
func (c *Catalog) RequireOrderableIn(ctx context.Context, serviceKey string, cityID, zoneID int64, phone string) error {
	s, ok, err := c.Get(ctx, serviceKey)
	if err != nil {
		return err
	}
	if !ok {
		return ErrNotOrderable
	}
	if shown, _ := switchedOn(s, cityID, zoneID, phone); !shown {
		return ErrNotOrderable
	}
	if s.Mode == ModeDirectory {
		return ErrDirectoryOnly
	}
	return nil
}

// RequireStore refuses an order with a store that may not fulfil the service (a testing service
// limited to other stores, or an off service).
func (c *Catalog) RequireStore(ctx context.Context, serviceKey, storeID string) error {
	s, ok, err := c.Get(ctx, serviceKey)
	if err != nil {
		return err
	}
	if !ok || !storeAllowed(s, storeID, false) {
		return ErrNotOrderable
	}
	return nil
}

// Get returns one service from the cached copy.
func (c *Catalog) Get(ctx context.Context, key string) (Service, bool, error) {
	svcs, _, err := c.snapshot(ctx)
	if err != nil {
		return Service{}, false, err
	}
	for _, s := range svcs {
		if s.Key == key {
			return s, true, nil
		}
	}
	return Service{}, false, nil
}

// IsOff reports whether a service is switched off (or blocked by its licence gate) everywhere: an
// unknown key counts as off. Discovery, promotions and partner menus treat it as not existing.
func (c *Catalog) IsOff(ctx context.Context, key string) (bool, error) {
	s, ok, err := c.Get(ctx, key)
	if err != nil {
		return true, err
	}
	return !ok || s.Status == "off" || (s.NeedsPlatformLicence && !s.LicenceConfirmed), nil
}

// ShownToCustomerPhone reports whether a customer could see a service anywhere: live, or testing
// with their phone listed. Used where there is no place (notifications).
func (c *Catalog) ShownToCustomerPhone(ctx context.Context, key, phone string) (bool, error) {
	s, ok, err := c.Get(ctx, key)
	if err != nil || !ok {
		return false, err
	}
	if s.NeedsPlatformLicence && !s.LicenceConfirmed {
		return false, nil
	}
	switch s.Status {
	case "live":
		return true, nil
	case "testing":
		return phone != "" && slices.Contains(s.TestPhones, phone), nil
	}
	return false, nil
}

// StoreServices returns the keys of the services a store may see in the partner app: live ones and
// testing ones that list this store. Off services never appear.
func (c *Catalog) StoreServices(ctx context.Context, storeID string) ([]string, error) {
	svcs, _, err := c.snapshot(ctx)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, s := range svcs {
		if storeAllowed(s, storeID, true) {
			out = append(out, s.Key)
		}
	}
	return out, nil
}

// PilotServices returns the keys of the services whose jobs may be offered to a pilot.
func (c *Catalog) PilotServices(ctx context.Context, pilotID string) ([]string, error) {
	svcs, _, err := c.snapshot(ctx)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, s := range svcs {
		if pilotAllowed(s, pilotID) {
			out = append(out, s.Key)
		}
	}
	return out, nil
}

// JobType is a service whose deliveries a pilot may be offered right now, with its names.
type JobType struct {
	Key    string `json:"key"`
	NameEN string `json:"name_en"`
	NameHI string `json:"name_hi"`
	NameMR string `json:"name_mr"`
}

// PilotJobTypes lists the services a pilot may get delivery work from right now: goods services and
// platform logistics (parcel, transport) that are live, or testing with this pilot allowed. Off
// services, directory-only services, bookings (done by professionals) and scrap (done by dealers)
// never appear, so a switched-off service leaves no trace in the pilot app.
func (c *Catalog) PilotJobTypes(ctx context.Context, pilotID string) ([]JobType, error) {
	svcs, _, err := c.snapshot(ctx)
	if err != nil {
		return nil, err
	}
	out := []JobType{}
	for _, s := range svcs {
		delivered := s.SoldAs == "product" || (s.SoldAs == "logistics" && s.Key != "scrap")
		if delivered && s.Mode == "transactional" && pilotAllowed(s, pilotID) {
			out = append(out, JobType{Key: s.Key, NameEN: s.NameEN, NameHI: s.NameHI, NameMR: s.NameMR})
		}
	}
	return out, nil
}

// CategoryByID returns a category and its set-up from the cached copy.
func (c *Catalog) CategoryByID(ctx context.Context, id int64) (Category, bool, error) {
	_, cats, err := c.snapshot(ctx)
	if err != nil {
		return Category{}, false, err
	}
	for _, cat := range cats {
		if cat.ID == id {
			return cat, true, nil
		}
	}
	return Category{}, false, nil
}

// StoreAllowedSQL is a SQL condition for lists of stores: the store (alias) may fulfil the service
// named by keyExpr (live, or testing with this store listed or no store list). Use it in every
// query that lists businesses, so the database never returns a store a hidden service would leak.
func StoreAllowedSQL(alias, keyExpr string) string {
	return `EXISTS (SELECT 1 FROM services sv_gate WHERE sv_gate.key = ` + keyExpr + ` AND (sv_gate.status = 'live' OR (sv_gate.status = 'testing'
		AND (cardinality(sv_gate.test_store_ids) = 0 OR ` + alias + `.id = ANY(sv_gate.test_store_ids)))))`
}

// Keys returns every service key (for spotting links that point into a service).
func (c *Catalog) Keys(ctx context.Context) ([]string, error) {
	svcs, _, err := c.snapshot(ctx)
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(svcs))
	for _, s := range svcs {
		keys = append(keys, s.Key)
	}
	return keys, nil
}

// LinkHidden reports whether an in-app link points into a service the caller cannot see: any path
// segment that is a service key not in visible. A banner or promo with such a link is left out.
func LinkHidden(link string, allKeys, visible []string) bool {
	for _, seg := range strings.Split(link, "/") {
		if slices.Contains(allKeys, seg) && !slices.Contains(visible, seg) {
			return true
		}
	}
	return false
}

// ShownToUser answers whether a person may see a service in an app (used to filter notifications):
// customers by their phone (live, or testing with the phone listed); partners when one of their
// stores may see it; pilots when its jobs may be offered to them. Errors count as hidden.
func (c *Catalog) ShownToUser(ctx context.Context, app, userID, key string) bool {
	switch app {
	case "customer":
		var phone *string
		_ = c.Pool.QueryRow(ctx, `SELECT phone FROM users WHERE id::text = $1`, userID).Scan(&phone)
		p := ""
		if phone != nil {
			p = *phone
		}
		ok, err := c.ShownToCustomerPhone(ctx, key, p)
		return err == nil && ok
	case "partner":
		s, ok, err := c.Get(ctx, key)
		if err != nil || !ok {
			return false
		}
		rows, err := c.Pool.Query(ctx, `SELECT store_id::text FROM partner_staff WHERE user_id::text = $1 AND is_active`, userID)
		if err != nil {
			return false
		}
		stores, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return false
		}
		return slices.ContainsFunc(stores, func(id string) bool { return storeAllowed(s, id, true) })
	case "pilot":
		s, ok, err := c.Get(ctx, key)
		return err == nil && ok && pilotAllowed(s, userID)
	}
	return false
}
