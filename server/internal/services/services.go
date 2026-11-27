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
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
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
	SortOrder            int             `json:"sort_order"`
	UpdatedBy            string          `json:"updated_by,omitempty"`
	UpdatedAt            time.Time       `json:"updated_at"`
}

// Category is one category with its set-up.
type Category struct {
	ID         int64          `json:"id"`
	ServiceKey string         `json:"service_key"`
	ParentID   *int64         `json:"parent_id,omitempty"`
	Key        string         `json:"key"`
	NameEN     string         `json:"name_en"`
	NameHI     string         `json:"name_hi"`
	NameMR     string         `json:"name_mr"`
	SortOrder  int            `json:"sort_order"`
	IsActive   bool           `json:"is_active"`
	Config     CategoryConfig `json:"config"`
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
	needs_platform_licence, platform_licence_note, licence_confirmed, status, city_ids, test_phones, sort_order, updated_by, updated_at`

// scanService reads one Service row.
func scanService(row pgx.CollectableRow) (Service, error) {
	var s Service
	err := row.Scan(&s.Key, &s.GroupKey, &s.NameEN, &s.NameHI, &s.NameMR, &s.SoldAs, &s.FulfilledBy, &s.AccentColor, &s.LicenceRequirements,
		&s.NeedsPlatformLicence, &s.PlatformLicenceNote, &s.LicenceConfirmed, &s.Status, &s.CityIDs, &s.TestPhones, &s.SortOrder, &s.UpdatedBy, &s.UpdatedAt)
	return s, err
}

// categoryColumns are the columns read into Category.
const categoryColumns = `c.id, c.service_key, c.parent_id, c.key, c.name_en, c.name_hi, c.name_mr, c.sort_order, c.is_active,
	g.sales_mode, g.layout, g.allow_split, g.return_window_hours, g.return_condition, g.razorpay_enabled, g.cod_enabled,
	g.prescription_required, g.otp_to_start, g.commission_bp, g.max_radius_m, g.spec_template, g.who_can_fulfil, g.customer_options`

// scanCategory reads one Category row.
func scanCategory(row pgx.CollectableRow) (Category, error) {
	var c Category
	g := &c.Config
	err := row.Scan(&c.ID, &c.ServiceKey, &c.ParentID, &c.Key, &c.NameEN, &c.NameHI, &c.NameMR, &c.SortOrder, &c.IsActive,
		&g.SalesMode, &g.Layout, &g.AllowSplit, &g.ReturnWindowHours, &g.ReturnCondition, &g.RazorpayEnabled, &g.CODEnabled,
		&g.PrescriptionRequired, &g.OTPToStart, &g.CommissionBP, &g.MaxRadiusM, &g.SpecTemplate, &g.WhoCanFulfil, &g.CustomerOptions)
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

// switchedOn reports whether the switchboard shows a service in this city to this phone, and
// whether it is in testing. phone may be "" (signed-out visitor).
func switchedOn(s Service, cityID int64, phone string) (shown, testing bool) {
	if s.NeedsPlatformLicence && !s.LicenceConfirmed {
		return false, false
	}
	switch s.Status {
	case "live":
		return len(s.CityIDs) == 0 || slices.Contains(s.CityIDs, cityID), false
	case "testing":
		return phone != "" && slices.Contains(s.TestPhones, phone), true
	}
	return false, false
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

// storeSupply finds services served by a selling store that covers the point, has items, and is
// open now or takes scheduled orders.
func storeSupply(ctx context.Context, q db.Querier, lat, lng float64, keys []string, at time.Time) (map[string]bool, error) {
	rows, err := q.Query(ctx, `SELECT ss.service_key, s.is_open, s.takes_scheduled, s.hours,
		ARRAY(SELECT to_char(h.day, 'YYYY-MM-DD') FROM store_holidays h WHERE h.store_id = s.id AND h.day BETWEEN current_date - 1 AND current_date + 1)
		FROM store_services ss JOIN stores s ON s.id = ss.store_id
		WHERE ss.item_count > 0 AND s.can_sell AND ss.service_key = ANY($3)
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
	Key         string     `json:"key"`
	GroupKey    string     `json:"group_key"`
	NameEN      string     `json:"name_en"`
	NameHI      string     `json:"name_hi"`
	NameMR      string     `json:"name_mr"`
	SoldAs      string     `json:"sold_as"`
	AccentColor string     `json:"accent_color"`
	Testing     bool       `json:"testing,omitempty"`
	Categories  []Category `json:"categories"`
}

// Place describes where the visibility question is asked.
type Place struct {
	Lat, Lng float64
	// CityID is the served city at the point (0 = outside every zone: nothing is shown).
	CityID int64
}

// Locate finds the served city of a point.
func Locate(ctx context.Context, q db.Querier, lat, lng float64) (Place, error) {
	_, city, ok, err := places.ZoneAt(ctx, q, lat, lng)
	if err != nil || !ok {
		return Place{Lat: lat, Lng: lng}, err
	}
	return Place{Lat: lat, Lng: lng, CityID: city}, nil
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
		if shown, isTest := switchedOn(s, at.CityID, phone); shown {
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
			AccentColor: s.AccentColor, Testing: testing[s.Key], Categories: []Category{}}
		for _, cat := range cats {
			if cat.ServiceKey == s.Key && cat.IsActive {
				v.Categories = append(v.Categories, cat)
			}
		}
		out = append(out, v)
	}
	return out, nil // services are already in the console's order
}

// ErrNotOrderable is returned when a service is not live (or not testing for this phone) here.
var ErrNotOrderable = httpx.Unprocessable("service_unavailable", "This service is not available here right now.")

// RequireOrderable is the server-side gate every order, booking and quote passes: the service must be
// switched on for this city and phone, with its licence gate confirmed. Supply is checked by the
// order itself (the chosen store must sell).
func (c *Catalog) RequireOrderable(ctx context.Context, serviceKey string, cityID int64, phone string) error {
	svcs, _, err := c.snapshot(ctx)
	if err != nil {
		return err
	}
	for _, s := range svcs {
		if s.Key == serviceKey {
			if shown, _ := switchedOn(s, cityID, phone); shown {
				return nil
			}
			return ErrNotOrderable
		}
	}
	return ErrNotOrderable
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
