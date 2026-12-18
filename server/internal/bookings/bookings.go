// Package bookings is the "booking" engine of MASTER_PROMPT 4.3 and 5.3 (home services: grooming,
// repairs, pet care, legal visits, community drives):
//
//   - a job menu with fixed prices set by the business, and slots worked out from its working hours
//     and how many of its professionals are free;
//   - a professional chosen when the business confirms (the database refuses one person booked for
//     two jobs at the same time);
//   - a start code the customer gives at the door, and before and after photos;
//   - extras proposed during the job, which count only after the customer approves them in the app;
//   - a guarantee period with claims (revisit, answer, or support decides);
//   - a prescription gate for categories that need one (kept in the separate health-data store).
//
// A booking is an order (package orders) of the business: the customer pays the business after the
// job (UPI to the business or cash), and the business owes the platform its commission as dues.
package bookings

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/health"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/idem"
	"hyperlocall/internal/media"
	"hyperlocall/internal/notify"
	"hyperlocall/internal/orders"
	"hyperlocall/internal/partners"
	"hyperlocall/internal/places"
	"hyperlocall/internal/pricecfg"
	"hyperlocall/internal/pricing"
	"hyperlocall/internal/realtime"
	"hyperlocall/internal/services"
	"hyperlocall/internal/settings"
	"hyperlocall/internal/tokens"
	"hyperlocall/internal/users"
	"hyperlocall/internal/vault"
)

// init registers the booking settings and the professionals' supply for the visibility rule.
func init() {
	g := "Bookings"
	n := func(key, unit, def string, lo, hi int64, label, help string) settings.Def {
		return settings.Def{Key: key, Group: g, Kind: settings.KindNumber, Unit: unit, Default: def, Min: lo, Max: hi, Label: label, Help: help}
	}
	settings.Register(
		n("bookings.accept_minutes", "minutes", "60", 5, 720, "Business must confirm a booking within", "Bookings not confirmed in time are cancelled (never later than the slot)."),
		n("bookings.slot_step_minutes", "minutes", "30", 15, 120, "Slots start every", ""),
		n("bookings.buffer_minutes", "minutes", "30", 0, 180, "Travel time kept between two jobs of one professional", ""),
	)
	services.RegisterSupplySource(supply)
}

// workerRoles are the store roles that do jobs themselves.
var workerRoles = []string{"owner", "professional"}

// supply finds booking services with a business that covers the point, has an active job on its
// menu and at least one professional, and works now or takes bookings for later (4.2, rule 3).
func supply(ctx context.Context, q db.Querier, lat, lng float64, keys []string, at time.Time) (map[string]bool, error) {
	rows, err := q.Query(ctx, `SELECT DISTINCT c.service_key, s.id::text, s.is_open, s.takes_scheduled, s.hours,
		ARRAY(SELECT to_char(h.day, 'YYYY-MM-DD') FROM store_holidays h WHERE h.store_id = s.id AND h.day BETWEEN current_date - 1 AND current_date + 1)
		FROM service_items i JOIN stores s ON s.id = i.store_id JOIN categories c ON c.id = i.category_id
		WHERE i.is_active AND c.is_active AND s.can_sell AND c.service_key = ANY($3)
		  AND ST_DWithin(s.location, ST_SetSRID(ST_MakePoint($2, $1), 4326)::geography, s.delivery_radius_m)
		  AND EXISTS (SELECT 1 FROM partner_staff ps WHERE ps.store_id = s.id AND ps.is_active AND ps.role = ANY($4))
		LIMIT 500`, lat, lng, keys, workerRoles)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var key, id string
		var st partners.Store
		if err := rows.Scan(&key, &id, &st.IsOpen, &st.TakesScheduled, &st.Hours, &st.Holidays); err != nil {
			return nil, err
		}
		if st.TakesScheduled || partners.OpenNow(st, at) {
			out[key] = true
		}
	}
	return out, rows.Err()
}

// Service holds what bookings need.
type Service struct {
	// Pool is the database.
	Pool *pgxpool.Pool
	// Settings holds the booking settings.
	Settings *settings.Store
	// Orders creates and moves the order behind each booking.
	Orders *orders.Service
	// Pricing is the published pricing configuration (visit charge, GST).
	Pricing *pricecfg.Store
	// Catalog is the services switchboard.
	Catalog *services.Catalog
	// Health keeps prescriptions apart (their own schema, key and access log).
	Health *health.Service
	// Vault keeps the customer's papers for Legal & Docs bookings (sensitive key, access log).
	Vault *vault.Vault
	// Tokens checks sign-in.
	Tokens *auth.Tokens
	// RT sends live updates.
	RT realtime.Publisher
	// Notify tells the customer about an extra waiting for approval.
	Notify *notify.Engine
	// Media reads the professional's before and after photos for the customer.
	Media *media.Service
	// TrustProxy makes ClientIP read X-Forwarded-For (behind Caddy only).
	TrustProxy bool
}

// Routes registers the booking endpoints.
func (s *Service) Routes(mux *http.ServeMux) {
	c := s.Tokens.Require([]string{auth.KindCustomer})
	mux.Handle("GET /v1/bookings/providers", c(http.HandlerFunc(s.providers)))
	mux.Handle("GET /v1/bookings/providers/{id}/professionals", c(http.HandlerFunc(s.professionals)))
	mux.Handle("GET /v1/bookings/slots", c(http.HandlerFunc(s.slots)))
	mux.Handle("POST /v1/bookings/quote", c(http.HandlerFunc(s.quote)))
	mux.Handle("POST /v1/bookings", c(http.HandlerFunc(s.book)))
	mux.Handle("GET /v1/bookings/{id}", c(http.HandlerFunc(s.detail)))
	mux.Handle("POST /v1/bookings/{id}/extras/{line}", c(http.HandlerFunc(s.decideExtra)))
	mux.Handle("POST /v1/bookings/{id}/claims", c(http.HandlerFunc(s.openClaim)))
	mux.Handle("GET /v1/bookings/{id}/photo", c(http.HandlerFunc(s.jobPhoto)))
	mux.Handle("POST /v1/claims/{id}/escalate", c(http.HandlerFunc(s.escalateClaim)))
	s.partnerRoutes(mux)
	s.documentRoutes(mux, c, s.Tokens.Require([]string{auth.KindPartner}))
}

// ---------------------------------------------------------------- the job menu

// Item is one job on a business's menu.
type Item struct {
	ID              string `json:"id"`
	CategoryID      int64  `json:"category_id"`
	Name            string `json:"name"`
	Description     string `json:"description"`
	PricePaise      int64  `json:"price_paise"`
	DurationMinutes int    `json:"duration_minutes"`
	GuaranteeDays   int    `json:"guarantee_days"`
	SAC             string `json:"sac"`
	GSTRateBP       *int   `json:"gst_rate_bp,omitempty"`
	AtHome          bool   `json:"at_home"`
	AtStore         bool   `json:"at_store"`
	IsActive        bool   `json:"is_active"`
}

// itemColumns are the columns read into Item.
const itemColumns = `id::text, category_id, name, description, price_paise, duration_minutes, guarantee_days, sac, gst_rate_bp, at_home, at_store, is_active`

// scanItem reads one Item.
func scanItem(row pgx.CollectableRow) (Item, error) {
	var it Item
	return it, row.Scan(&it.ID, &it.CategoryID, &it.Name, &it.Description, &it.PricePaise, &it.DurationMinutes, &it.GuaranteeDays, &it.SAC,
		&it.GSTRateBP, &it.AtHome, &it.AtStore, &it.IsActive)
}

// menuOf lists a business's active jobs.
func menuOf(ctx context.Context, q db.Querier, storeID string) ([]Item, error) {
	rows, err := q.Query(ctx, `SELECT `+itemColumns+` FROM service_items WHERE store_id::text = $1 AND is_active ORDER BY name`, storeID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanItem)
}

// ---------------------------------------------------------------- what the customer sees

// phoneOf returns a customer's phone ("" when not found), for the switchboard's testing phones.
func (s *Service) phoneOf(ctx context.Context, userID string) string {
	var phone *string
	_ = s.Pool.QueryRow(ctx, `SELECT phone FROM users WHERE id::text = $1 AND deleted_at IS NULL`, userID).Scan(&phone)
	if phone == nil {
		return ""
	}
	return *phone
}

// providers lists businesses offering a service at one of the customer's addresses, with their job
// menus and the seller's name (?service=grooming&address_id=...).
func (s *Service) providers(w http.ResponseWriter, r *http.Request) {
	userID := auth.MustPrincipal(r).ID
	service := r.URL.Query().Get("service")
	addr, err := users.LoadAddress(r.Context(), s.Pool, userID, r.URL.Query().Get("address_id"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	zone, city, ok, err := places.ZoneAt(r.Context(), s.Pool, addr.Lat, addr.Lng)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if !ok || s.Catalog.RequireOrderableIn(r.Context(), service, city, zone, s.phoneOf(r.Context(), userID)) != nil {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"providers": []any{}})
		return
	}
	// licences are the business's verified registration numbers this service needs (an advocate's
	// or notary's registration, a vet's), shown under the name; never the documents.
	rows, err := s.Pool.Query(r.Context(), `SELECT DISTINCT s.id::text, s.name, CASE WHEN pa.legal_name <> '' THEN pa.legal_name ELSE pa.display_name END, s.rating_avg_x100,
		coalesce((SELECT string_agg(l.number, ' · ' ORDER BY l.number) FROM partner_licences l JOIN services sv ON sv.key = $3
			WHERE l.partner_id = pa.id AND l.status = 'verified' AND (l.expires_on IS NULL OR l.expires_on > current_date)
			  AND l.kind IN (SELECT jsonb_array_elements(sv.licence_requirements) ->> 'kind')
			  AND l.kind NOT IN ('id_proof', 'police_verification')), '')
		FROM stores s JOIN partners pa ON pa.id = s.partner_id JOIN service_items i ON i.store_id = s.id AND i.is_active
		JOIN categories c ON c.id = i.category_id AND c.is_active AND c.service_key = $3
		WHERE s.can_sell AND `+services.StoreAllowedSQL("s", "$3")+` AND ST_DWithin(s.location, ST_SetSRID(ST_MakePoint($2, $1), 4326)::geography, s.delivery_radius_m)
		ORDER BY s.rating_avg_x100 DESC LIMIT 20`, addr.Lat, addr.Lng, service)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	type provider struct {
		ID, Name, Seller, Licences string
		Rating                     int
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (provider, error) {
		var p provider
		return p, row.Scan(&p.ID, &p.Name, &p.Seller, &p.Rating, &p.Licences)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(list))
	for _, p := range list {
		menu, err := menuOf(r.Context(), s.Pool, p.ID)
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		out = append(out, map[string]any{"store_id": p.ID, "name": p.Name, "seller_name": p.Seller, "rating_x100": p.Rating, "licences": p.Licences, "menu": menu})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"providers": out})
}

// buffer is the travel time kept between two jobs of one professional.
func (s *Service) buffer() time.Duration {
	return time.Duration(s.Settings.Int("bookings.buffer_minutes")) * time.Minute
}

// freeAt reports whether a business has a professional free for [start, end): it has more
// professionals than active bookings overlapping that time (with the travel buffer).
func (s *Service) freeAt(ctx context.Context, q db.Querier, storeID string, start, end time.Time) (bool, error) {
	var workers, busy int
	err := q.QueryRow(ctx, `SELECT (SELECT count(*) FROM partner_staff WHERE store_id::text = $1 AND is_active AND role = ANY($4)),
		(SELECT count(*) FROM bookings WHERE store_id::text = $1 AND active AND slot_start < $3::timestamptz + $5::interval AND slot_end > $2::timestamptz - $5::interval)`,
		storeID, start, end, workerRoles, fmt.Sprintf("%d minutes", int(s.buffer().Minutes()))).Scan(&workers, &busy)
	return busy < workers, err
}

// openFor reports whether a store works for the whole of [start, end).
func openFor(st partners.Store, start, end time.Time) bool {
	h, err := partners.ParseHours(st.Hours)
	if err != nil {
		return false
	}
	holidays := map[string]bool{}
	for _, d := range st.Holidays {
		holidays[d] = true
	}
	if holidays[start.In(partners.India).Format("2006-01-02")] {
		return false
	}
	if h.Empty() {
		return true
	}
	return h.OpenAt(start, holidays) && h.OpenAt(end.Add(-time.Minute), holidays)
}

// slotOK checks a slot's timing: from an hour to 7 days ahead.
func slotOK(now, start time.Time) bool {
	return !start.Before(now.Add(time.Hour)) && !start.After(now.Add(7*24*time.Hour))
}

// slots lists the start times a business can take a job of duration_minutes on a day
// (?store_id=&date=YYYY-MM-DD&duration_minutes=60).
func (s *Service) slots(w http.ResponseWriter, r *http.Request) {
	st, err := partners.LoadStore(r.Context(), s.Pool, r.URL.Query().Get("store_id"))
	if err != nil || !st.CanSell {
		httpx.WriteError(w, r, httpx.NotFound("Business not found."))
		return
	}
	day, err := time.ParseInLocation("2006-01-02", r.URL.Query().Get("date"), partners.India)
	if err != nil {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_date", "Give the date as YYYY-MM-DD."))
		return
	}
	duration := time.Duration(httpx.QueryInt(r, "duration_minutes", 60, 10, 720)) * time.Minute
	step := time.Duration(s.Settings.Int("bookings.slot_step_minutes")) * time.Minute
	now := s.Orders.Clock()
	out := []time.Time{}
	for start := day; start.Before(day.Add(24 * time.Hour)); start = start.Add(step) {
		if !slotOK(now, start) || !openFor(st, start, start.Add(duration)) {
			continue
		}
		free, err := s.freeAt(r.Context(), s.Pool, st.ID, start, start.Add(duration))
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		if free {
			out = append(out, start)
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"slots": out})
}

// ---------------------------------------------------------------- quote and booking

// ItemIn is one job the customer picks: only the id and how many (prices come from the server).
type ItemIn struct {
	ServiceItemID string `json:"service_item_id"`
	Qty           int    `json:"qty"`
}

// Request is a booking the customer is pricing or making.
type Request struct {
	StoreID string `json:"store_id"`
	// AddressID is where the job happens (a home visit); not needed at the business.
	AddressID string    `json:"address_id"`
	AtStore   bool      `json:"at_store"`
	Items     []ItemIn  `json:"items"`
	SlotStart time.Time `json:"slot_start"`
	// PaymentMethod is how the customer pays the business after the job: upi_at_door or cash.
	PaymentMethod string `json:"payment_method"`
	// PrescriptionID is an uploaded prescription, for categories that need one.
	PrescriptionID string `json:"prescription_id"`
	// PreferredProID optionally asks for a professional the customer liked (see GET
	// /v1/bookings/providers/{id}/professionals). The business sends them when free, otherwise
	// someone else; the customer always sees who comes.
	PreferredProID string `json:"preferred_pro_id"`
	// DocumentIDs are papers uploaded first (POST /v1/me/booking-documents), for Legal & Docs.
	DocumentIDs        []string `json:"document_ids"`
	Instructions       string   `json:"instructions"`
	ClientOrderID      string   `json:"client_order_id"`
	ExpectedTotalPaise int64    `json:"expected_total_paise"`
}

// line is one priced line of a booking.
type line struct {
	ItemID                 *string
	Name, SAC              string
	Qty                    int
	UnitPaise              int64
	GSTBP, CommissionBP    int
	Duration, GuaranteeDay int
	IsExtra                bool
}

// Quote is a priced booking as the app shows it.
type Quote struct {
	Bill           *pricing.Quote `json:"bill"`
	SlotStart      time.Time      `json:"slot_start"`
	SlotEnd        time.Time      `json:"slot_end"`
	PaymentMethods []string       `json:"payment_methods"`
	StoreName      string         `json:"store_name"`
	SellerName     string         `json:"seller_name"`
	Policy         []string       `json:"policy"`

	store            partners.Store
	address          any
	at               struct{ lat, lng float64 }
	distanceM        int
	serviceKey       string
	cityID, zoneID   int64
	lines            []line
	startCode        bool
	prescriptionNeed bool
	dues             []int64
	version          int64
}

// errNotOnMenu is returned for a job the business does not offer.
var errNotOnMenu = httpx.NotFound("A job you picked is not on this business's menu.")

// build checks and prices a booking. Nothing is saved.
func (s *Service) build(ctx context.Context, q db.Querier, userID, phone string, req Request) (*Quote, error) {
	if len(req.Items) == 0 || len(req.Items) > 10 {
		return nil, httpx.Unprocessable("bad_booking", "Pick 1 to 10 jobs.")
	}
	st, err := partners.LoadStore(ctx, q, req.StoreID)
	if err != nil || !st.CanSell {
		return nil, httpx.Unprocessable("business_unavailable", "This business is not taking bookings right now.")
	}
	b := &Quote{store: st, StoreName: st.Name}
	if err := q.QueryRow(ctx, `SELECT CASE WHEN legal_name <> '' THEN legal_name ELSE display_name END FROM partners WHERE id::text = $1`, st.PartnerID).
		Scan(&b.SellerName); err != nil {
		return nil, err
	}
	cfg, version, err := s.Pricing.Current(ctx)
	if err != nil {
		return nil, err
	}
	b.version = version
	// Where the job happens: the customer's address (within the business's area), or the business.
	if req.AtStore {
		b.at.lat, b.at.lng = st.Lat, st.Lng
		b.address = map[string]any{"label": "At " + st.Name, "line1": st.Address, "at_store": true}
	} else {
		addr, err := users.LoadAddress(ctx, q, userID, req.AddressID)
		if err != nil {
			return nil, err
		}
		var dist float64
		if err := q.QueryRow(ctx, `SELECT ST_Distance(location, ST_SetSRID(ST_MakePoint($3, $2), 4326)::geography) FROM stores WHERE id::text = $1`,
			st.ID, addr.Lat, addr.Lng).Scan(&dist); err != nil {
			return nil, err
		}
		if int(dist) > st.DeliveryRadiusM {
			return nil, httpx.Unprocessable("too_far", "This business does not visit this address.")
		}
		b.at.lat, b.at.lng, b.address, b.distanceM = addr.Lat, addr.Lng, addr, int(dist*13/10)
	}
	zone, city, ok, err := places.ZoneAt(ctx, q, b.at.lat, b.at.lng)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, httpx.Unprocessable("area_not_served", "Sorry, we do not serve this address yet.")
	}
	b.cityID, b.zoneID = city, zone
	// The jobs: each on this business's menu, in an active booking category of one service.
	duration, itemsValue := 0, int64(0)
	seen := map[string]bool{}
	for _, in := range req.Items {
		if in.Qty < 1 || in.Qty > 20 || seen[in.ServiceItemID] {
			return nil, httpx.Unprocessable("bad_booking", "Each job appears once, 1 to 20 times.")
		}
		seen[in.ServiceItemID] = true
		var it Item
		var serviceKey, soldAs string
		var commission int
		var startCode, prescription bool
		err := q.QueryRow(ctx, `SELECT i.id::text, i.name, i.price_paise, i.duration_minutes, i.guarantee_days, i.sac, i.gst_rate_bp, i.at_home, i.at_store,
			c.service_key, sv.sold_as, g.commission_bp, g.otp_to_start, g.prescription_required
			FROM service_items i JOIN categories c ON c.id = i.category_id JOIN services sv ON sv.key = c.service_key JOIN category_config g ON g.category_id = c.id
			WHERE i.id::text = $1 AND i.store_id::text = $2 AND i.is_active AND c.is_active`, in.ServiceItemID, st.ID).
			Scan(&it.ID, &it.Name, &it.PricePaise, &it.DurationMinutes, &it.GuaranteeDays, &it.SAC, &it.GSTRateBP, &it.AtHome, &it.AtStore,
				&serviceKey, &soldAs, &commission, &startCode, &prescription)
		if db.IsNoRows(err) {
			return nil, errNotOnMenu
		}
		if err != nil {
			return nil, err
		}
		if soldAs != "booking" || (b.serviceKey != "" && serviceKey != b.serviceKey) {
			return nil, httpx.Unprocessable("one_service", "Book jobs of one service together.")
		}
		if (req.AtStore && !it.AtStore) || (!req.AtStore && !it.AtHome) {
			return nil, httpx.Unprocessable("not_offered_here", it.Name+" is not offered "+map[bool]string{true: "at the business", false: "at home"}[req.AtStore]+".")
		}
		b.serviceKey = serviceKey
		b.startCode = b.startCode || startCode
		b.prescriptionNeed = b.prescriptionNeed || prescription
		gst := cfg.Booking.GSTRateBP
		if it.GSTRateBP != nil {
			gst = *it.GSTRateBP
		}
		sac := it.SAC
		if sac == "" {
			sac = cfg.Booking.SAC
		}
		id := it.ID
		b.lines = append(b.lines, line{ItemID: &id, Name: it.Name, SAC: sac, Qty: in.Qty, UnitPaise: it.PricePaise, GSTBP: gst, CommissionBP: commission,
			Duration: it.DurationMinutes * in.Qty, GuaranteeDay: it.GuaranteeDays})
		duration += it.DurationMinutes * in.Qty
		itemsValue += it.PricePaise * int64(in.Qty)
	}
	if err := s.Catalog.RequireOrderableIn(ctx, b.serviceKey, city, zone, phone); err != nil {
		return nil, err
	}
	if err := s.Catalog.RequireStore(ctx, b.serviceKey, b.store.ID); err != nil {
		return nil, err
	}
	if req.PreferredProID != "" {
		var ok bool
		if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM partner_staff WHERE id::text = $1 AND store_id::text = $2 AND is_active AND role = ANY($3))`,
			req.PreferredProID, b.store.ID, workerRoles).Scan(&ok); err != nil {
			return nil, err
		}
		if !ok {
			return nil, httpx.Unprocessable("pro_unavailable", "This professional is not available at this business. Choose another or let the business decide.")
		}
	}
	// Section 9(5): an unregistered provider of such a service is refused unless the owner allowed it.
	gstin, err := partners.StoreGSTIN(ctx, q, b.store.ID)
	if err != nil {
		return nil, err
	}
	if err := s.Catalog.RequireSec95Seller(ctx, b.serviceKey, gstin, s.Settings.Bool("tax.sec95_allow_unregistered")); err != nil {
		return nil, err
	}
	// A home visit has the platform's visit charge, paid to the business with its jobs, unless the
	// jobs are worth enough.
	if !req.AtStore && cfg.Booking.VisitPaise > 0 && (cfg.Booking.FreeVisitAbovePaise == 0 || itemsValue < cfg.Booking.FreeVisitAbovePaise) {
		b.lines = append(b.lines, line{Name: "Visit charge", SAC: cfg.Booking.SAC, Qty: 1, UnitPaise: cfg.Booking.VisitPaise, GSTBP: cfg.Booking.GSTRateBP,
			CommissionBP: b.lines[0].CommissionBP})
	}
	if duration > 12*60 {
		return nil, httpx.Unprocessable("too_long", "A booking can be up to 12 hours; book long jobs on two days.")
	}
	// The slot: timing, working hours, and a professional free then.
	now := s.Orders.Clock()
	b.SlotStart, b.SlotEnd = req.SlotStart, req.SlotStart.Add(time.Duration(duration)*time.Minute)
	if !slotOK(now, b.SlotStart) || !openFor(st, b.SlotStart, b.SlotEnd) {
		return nil, httpx.Unprocessable("bad_slot", "Choose a time from an hour to 7 days ahead, when the business works.")
	}
	if free, err := s.freeAt(ctx, q, st.ID, b.SlotStart, b.SlotEnd); err != nil {
		return nil, err
	} else if !free {
		return nil, httpx.Conflict("slot_taken", "Nobody is free at this time any more. Choose another slot.")
	}
	// Paid to the business after the job, by UPI or in cash.
	allowed, err := s.Orders.PayAtDoorAllowed(ctx, q, userID)
	if err != nil {
		return nil, err
	}
	if allowed {
		b.PaymentMethods = []string{pricing.PayUPIAtDoor}
		if st.AcceptsCash {
			b.PaymentMethods = append(b.PaymentMethods, pricing.PayCash)
		}
	}
	if len(b.PaymentMethods) == 0 {
		return nil, httpx.Unprocessable("pay_dues_first", "Please clear your earlier charges with an order first; then you can book again.")
	}
	if req.PaymentMethod != "" && !slices.Contains(b.PaymentMethods, req.PaymentMethod) {
		return nil, httpx.Unprocessable("payment_method_unavailable", "This way of paying is not available for this booking.")
	}
	ids, dues, err := orders.OpenDues(ctx, q, userID)
	if err != nil {
		return nil, err
	}
	b.dues = ids
	if b.Bill, err = s.price(cfg, version, st, b.lines, req.PaymentMethod, dues, now); err != nil {
		return nil, err
	}
	b.Policy = s.policy(b)
	return b, nil
}

// price runs the pricing engine over a booking's lines (prices include GST, as shown on the menu).
func (s *Service) price(cfg *pricing.Config, version int64, st partners.Store, lines []line, method string, dues int64, now time.Time) (*pricing.Quote, error) {
	items := make([]pricing.Item, 0, len(lines))
	for i, l := range lines {
		gst := l.GSTBP
		items = append(items, pricing.Item{ItemID: fmt.Sprint(i + 1), Name: l.Name, UnitPricePaise: l.UnitPaise, MRPPaise: l.UnitPaise, Qty: l.Qty,
			GSTRateBP: &gst, HSN: l.SAC, CommissionBP: l.CommissionBP})
	}
	zone := ""
	if st.ZoneID != nil {
		zone = fmt.Sprint(*st.ZoneID)
	}
	q, err := pricing.Calculate(pricing.Input{Config: cfg, ConfigVersion: version, Kind: pricing.KindBooking, Tier: pricing.TierScheduled,
		Store: pricing.StoreInfo{ID: st.ID, CityID: fmt.Sprint(st.CityID), ZoneID: zone, StateCode: st.StateCode, TaxInclusive: true}.WithTerms(st.Terms),
		Items: items, PaymentMethod: method, Now: now, PreviousDuesPaise: dues})
	if err != nil {
		return nil, httpx.Unprocessable("cannot_price", err.Error())
	}
	return q, nil
}

// policy is what the customer reads before booking (no hidden charges).
func (s *Service) policy(b *Quote) []string {
	out := []string{"Pay the business after the job, by UPI or in cash.", "Cancel free until the business confirms."}
	if s.Settings.Bool("cancel.booking_charge_on") && s.Settings.Int("cancel.booking_charge_paise") > 0 {
		out = append(out, fmt.Sprintf("After it confirms: ₹%d for the time set aside.", s.Settings.Int("cancel.booking_charge_paise")/100))
	}
	out = append(out, "Anything extra is added only if you approve it in the app.")
	if b.startCode {
		out = append(out, "Give the start code only when the professional is with you.")
	}
	for _, l := range b.lines {
		if l.GuaranteeDay > 0 {
			out = append(out, fmt.Sprintf("%s: %d-day guarantee.", l.Name, l.GuaranteeDay))
		}
	}
	return out
}

// quote prices a booking without saving anything.
func (s *Service) quote(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var req Request
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	b, err := s.build(r.Context(), s.Pool, p.ID, s.phoneOf(r.Context(), p.ID), req)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, b)
}

// priceChanged answers a booking whose price moved since the app showed it.
type priceChanged struct{ quote *Quote }

// Error implements error.
func (priceChanged) Error() string { return "price changed" }

// book makes a booking (Idempotency-Key required).
func (s *Service) book(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	key, err := httpx.RequireIdempotencyKey(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var req Request
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	hash, err := idem.HashRequest(req)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	phone := s.phoneOf(r.Context(), p.ID)
	saved, err := idem.Do(r.Context(), s.Pool, "customer:"+p.ID+":book_service", key, hash, func(tx pgx.Tx) (idem.Result, error) {
		out, err := s.place(r.Context(), tx, p.ID, phone, req)
		if err != nil {
			return idem.Result{}, err
		}
		return idem.Result{Status: http.StatusCreated, Body: out}, nil
	})
	var changed priceChanged
	if errors.As(err, &changed) {
		httpx.WriteJSON(w, http.StatusConflict, map[string]any{"error": map[string]string{"code": "price_changed",
			"message": "The price changed since you last saw it. Please check the new bill."}, "quote": changed.quote})
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(saved.Status)
	_, _ = w.Write(saved.Body)
}

// place makes the booking inside tx.
func (s *Service) place(ctx context.Context, tx pgx.Tx, userID, phone string, req Request) (map[string]any, error) {
	if req.PaymentMethod == "" {
		return nil, httpx.Unprocessable("payment_method_required", "Choose how you will pay after the job.")
	}
	var v httpx.Validator
	instructions := v.Text("instructions", req.Instructions, 0, 300)
	if err := v.Err(); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `SELECT 1 FROM users WHERE id::text = $1 FOR UPDATE`, userID); err != nil {
		return nil, err
	}
	// Bookings of one business are taken one at a time, so two customers never get the last slot.
	if _, err := tx.Exec(ctx, `SELECT 1 FROM stores WHERE id::text = $1 FOR UPDATE`, req.StoreID); err != nil {
		return nil, err
	}
	b, err := s.build(ctx, tx, userID, phone, req)
	if err != nil {
		return nil, err
	}
	if req.ExpectedTotalPaise != 0 && req.ExpectedTotalPaise != b.Bill.TotalPaise {
		return nil, priceChanged{quote: b}
	}
	var prescription *string
	if b.prescriptionNeed {
		owned, err := health.Owned(ctx, tx, req.PrescriptionID, userID)
		if err != nil || !owned {
			return nil, httpx.Unprocessable("prescription_needed", "Upload the prescription for this service first.")
		}
		prescription = &req.PrescriptionID
	}
	now := s.Orders.Clock()
	acceptBy := now.Add(time.Duration(s.Settings.Int("bookings.accept_minutes")) * time.Minute)
	if acceptBy.After(b.SlotStart) {
		acceptBy = b.SlotStart
	}
	zone := b.zoneID
	created, err := s.Orders.Create(ctx, tx, orders.NewOrder{
		Kind: orders.KindBooking, ClientOrderID: req.ClientOrderID, UserID: userID, StoreID: b.store.ID, ServiceKey: b.serviceKey, CityID: b.cityID, ZoneID: &zone,
		Status: "placed", Tier: pricing.TierScheduled, WindowStart: b.SlotStart, WindowEnd: b.SlotEnd, PaymentMethod: req.PaymentMethod,
		PaymentStatus: "collect_on_delivery", PricingVersion: b.version, Quote: b.Bill, ItemTotalPaise: b.Bill.ItemTotalPaise,
		PreviousDuesPaise: b.Bill.PreviousDuesPaise, TotalPaise: b.Bill.TotalPaise, StoreDuesPaise: b.Bill.Settlement.VendorDuesPaise,
		Address: b.address, DropLat: b.at.lat, DropLng: b.at.lng, DistanceM: b.distanceM, Instructions: instructions, AcceptBy: &acceptBy,
		PreviousDues: b.dues, Event: "booked",
	})
	if err != nil {
		return nil, err
	}
	out := map[string]any{"order_id": created.OrderID, "code": created.Code, "status": created.Status, "total_paise": created.TotalPaise,
		"slot_start": b.SlotStart, "slot_end": b.SlotEnd}
	if created.Existing {
		return out, nil
	}
	if _, err := tx.Exec(ctx, `INSERT INTO bookings (order_id, store_id, at_store, slot_start, slot_end, start_code_required, prescription_doc_id, preferred_pro_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, nullif($8, '')::uuid)`, created.OrderID, b.store.ID, req.AtStore, b.SlotStart, b.SlotEnd, b.startCode, prescription,
		req.PreferredProID); err != nil {
		return nil, err
	}
	if err := attachDocuments(ctx, tx, userID, created.OrderID, req.DocumentIDs); err != nil {
		return nil, err
	}
	for i, l := range b.lines {
		if _, err := tx.Exec(ctx, `INSERT INTO booking_items (order_id, line_no, service_item_id, name, qty, unit_paise, line_paise, gst_rate_bp, sac, commission_bp)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`, created.OrderID, i+1, l.ItemID, l.Name, l.Qty, l.UnitPaise, l.UnitPaise*int64(l.Qty), l.GSTBP, l.SAC,
			l.CommissionBP); err != nil {
			return nil, err
		}
	}
	if b.startCode {
		out["start_code"] = created.DeliveryCode
	}
	return out, nil
}

// reprice works a booking's bill out again from its current lines (after an extra is approved). The
// earlier cancellation charge the booking already carries stays on it.
func (s *Service) reprice(ctx context.Context, tx pgx.Tx, orderID string) error {
	var storeID, method string
	var dues, oldDues int64
	if err := tx.QueryRow(ctx, `SELECT store_id::text, payment_method, previous_dues_paise, store_dues_paise FROM orders WHERE id::text = $1`, orderID).
		Scan(&storeID, &method, &dues, &oldDues); err != nil {
		return err
	}
	st, err := partners.LoadStore(ctx, tx, storeID)
	if err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT name, sac, qty, unit_paise, gst_rate_bp, commission_bp FROM booking_items
		WHERE order_id::text = $1 AND status IN ('ok','approved') ORDER BY line_no`, orderID)
	if err != nil {
		return err
	}
	lines, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (line, error) {
		var l line
		return l, row.Scan(&l.Name, &l.SAC, &l.Qty, &l.UnitPaise, &l.GSTBP, &l.CommissionBP)
	})
	if err != nil {
		return err
	}
	cfg, version, err := s.Pricing.Current(ctx)
	if err != nil {
		return err
	}
	q, err := s.price(cfg, version, st, lines, method, dues, s.Orders.Clock())
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE orders SET quote = $2, item_total_paise = $3, total_paise = $4, store_dues_paise = $5, updated_at = now() WHERE id::text = $1`,
		orderID, q, q.ItemTotalPaise, q.TotalPaise, q.Settlement.VendorDuesPaise); err != nil {
		return err
	}
	// The accepted booking already holds the business's tokens for its first dues (a hold is made
	// once per order and never changes). An approved extra that raises the dues must still fit in the
	// free tokens, or the whole answer is refused; settlement at completion takes the actual dues.
	return tokens.CheckStoreHeadroom(ctx, tx, storeID, q.Settlement.VendorDuesPaise-oldDues, s.Settings.Int("vendor.min_credit_paise"))
}

// ---------------------------------------------------------------- the customer's booking

// lineView is one booking line as the apps show it.
type lineView struct {
	LineNo    int    `json:"line_no"`
	Name      string `json:"name"`
	Qty       int    `json:"qty"`
	UnitPaise int64  `json:"unit_paise"`
	IsExtra   bool   `json:"is_extra"`
	Status    string `json:"status"`
}

// linesOf lists a booking's lines.
func linesOf(ctx context.Context, q db.Querier, orderID string) ([]lineView, error) {
	rows, err := q.Query(ctx, `SELECT line_no, name, qty, unit_paise, is_extra, status FROM booking_items WHERE order_id::text = $1 ORDER BY line_no`, orderID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (lineView, error) {
		var l lineView
		return l, row.Scan(&l.LineNo, &l.Name, &l.Qty, &l.UnitPaise, &l.IsExtra, &l.Status)
	})
}

// detail shows one of the customer's bookings: lines (extras waiting for an answer), the
// professional's first name, photos, the guarantee and the start code until the job starts.
func (s *Service) detail(w http.ResponseWriter, r *http.Request) {
	userID := auth.MustPrincipal(r).ID
	var status, store, sealed string
	var total int64
	var slotStart, slotEnd time.Time
	var guarantee *time.Time
	var pro *string
	var before, after []string
	err := s.Pool.QueryRow(r.Context(), `SELECT o.status, s.name, o.total_paise, o.delivery_code_sealed, b.slot_start, b.slot_end, b.guarantee_until,
		split_part(nullif(ps.name, ''), ' ', 1), b.before_photo_ids, b.after_photo_ids
		FROM orders o JOIN bookings b ON b.order_id = o.id JOIN stores s ON s.id = o.store_id LEFT JOIN partner_staff ps ON ps.id = b.professional_id
		WHERE o.id::text = $1 AND o.user_id::text = $2`, r.PathValue("id"), userID).
		Scan(&status, &store, &total, &sealed, &slotStart, &slotEnd, &guarantee, &pro, &before, &after)
	if db.IsNoRows(err) {
		httpx.WriteError(w, r, httpx.NotFound("Booking not found."))
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	lines, err := linesOf(r.Context(), s.Pool, r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	docs, err := documentsOf(r.Context(), s.Pool, r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out := map[string]any{"order_id": r.PathValue("id"), "status": status, "store_name": store, "total_paise": total, "slot_start": slotStart,
		"slot_end": slotEnd, "guarantee_until": guarantee, "professional_first_name": pro, "before_photo_ids": before, "after_photo_ids": after, "lines": lines,
		"documents": docs}
	if status == "placed" || status == "accepted" {
		if code, err := s.Orders.OpenCode(sealed); err == nil {
			out["start_code"] = code
		}
	}
	// The customer's guarantee claims on this booking, so the app can show their state and escalate.
	claims, err := s.claimRows(r.Context(), `c.order_id::text = $1`, r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out["claims"] = claims
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"booking": out})
}

// decideExtra is the customer's answer to an extra the professional proposed. Body: {"approve": true}.
func (s *Service) decideExtra(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Approve bool `json:"approve"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	userID := auth.MustPrincipal(r).ID
	storeID := ""
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		o, err := s.Orders.Lock(r.Context(), tx, r.PathValue("id"))
		if err != nil {
			return err
		}
		if o.UserID != userID || o.Kind != orders.KindBooking {
			return httpx.NotFound("Booking not found.")
		}
		if o.Status != "started" {
			return httpx.Conflict("too_late", "Extras can be answered only during the job.")
		}
		storeID = o.StoreID
		next := "rejected"
		if req.Approve {
			next = "approved"
		}
		tag, err := tx.Exec(r.Context(), `UPDATE booking_items SET status = $3, decided_at = now() WHERE order_id::text = $1 AND line_no::text = $2 AND status = 'proposed'`,
			o.ID, r.PathValue("line"), next)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return httpx.NotFound("No extra waiting for your answer.")
		}
		if req.Approve {
			return s.reprice(r.Context(), tx, o.ID)
		}
		return nil
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	answer := map[string]any{"order_id": r.PathValue("id"), "line_no": r.PathValue("line"), "approved": req.Approve}
	s.RT.Publish(r.Context(), "order:"+r.PathValue("id"), "booking.extra_answered", answer)
	// The professional at the door sees the answer at once (the Partner app listens to its store).
	s.RT.Publish(r.Context(), "store:"+storeID, "booking.extra_answered", answer)
	s.detail(w, r)
}

// trimText shortens text to at most n characters.
func trimText(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > n {
		r = r[:n]
	}
	return string(r)
}

// photoPattern is an uploaded photo's id (the media pipeline of step 11 checks ownership).
var photoPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{8,100}$`)

// checkPhotos checks a list of photo ids (between min and 6).
func checkPhotos(ids []string, min int, what string) error {
	if len(ids) < min || len(ids) > 6 {
		return httpx.Unprocessable("photos_needed", fmt.Sprintf("Take %s (1 to 6 photos).", what))
	}
	for _, id := range ids {
		if !photoPattern.MatchString(id) {
			return httpx.Unprocessable("bad_photo", "Take the photo again.")
		}
	}
	return nil
}

// professionals lists who may do jobs at a business, for the optional "choose a professional": first
// name, jobs completed and rating only (no phone or surname). A business of a service the customer
// cannot see answers 404.
func (s *Service) professionals(w http.ResponseWriter, r *http.Request) {
	storeID := r.PathValue("id")
	var serviceKey string
	err := s.Pool.QueryRow(r.Context(), `SELECT c.service_key FROM service_items i JOIN categories c ON c.id = i.category_id
		WHERE i.store_id::text = $1 AND i.is_active AND c.is_active LIMIT 1`, storeID).Scan(&serviceKey)
	if err != nil && !db.IsNoRows(err) {
		httpx.WriteError(w, r, err)
		return
	}
	userID := auth.MustPrincipal(r).ID
	if serviceKey == "" {
		httpx.WriteError(w, r, httpx.NotFound("Not found."))
		return
	}
	if shown, err := s.Catalog.ShownToCustomerPhone(r.Context(), serviceKey, s.phoneOf(r.Context(), userID)); err != nil || !shown ||
		s.Catalog.RequireStore(r.Context(), serviceKey, storeID) != nil {
		httpx.WriteError(w, r, httpx.NotFound("Not found."))
		return
	}
	rows, err := s.Pool.Query(r.Context(), `SELECT ps.id::text, split_part(ps.name, ' ', 1),
		(SELECT count(*) FROM bookings b JOIN orders o ON o.id = b.order_id WHERE b.professional_id = ps.id AND b.completed_at IS NOT NULL)::int
		FROM partner_staff ps WHERE ps.store_id::text = $1 AND ps.is_active AND ps.role = ANY($2) ORDER BY ps.created_at LIMIT 30`, storeID, workerRoles)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var id, first string
		var done int
		err := row.Scan(&id, &first, &done)
		return map[string]any{"professional_id": id, "first_name": first, "jobs_done": done}, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"professionals": list})
}

// jobPhoto (?photo_id=) lets the customer see a before or after photo the professional took on their booking
// (private files, read through the API only).
func (s *Service) jobPhoto(w http.ResponseWriter, r *http.Request) {
	var before, after []string
	err := s.Pool.QueryRow(r.Context(), `SELECT b.before_photo_ids, b.after_photo_ids FROM bookings b JOIN orders o ON o.id = b.order_id
		WHERE o.id::text = $1 AND o.user_id::text = $2`, r.PathValue("id"), auth.MustPrincipal(r).ID).Scan(&before, &after)
	photo := r.URL.Query().Get("photo_id")
	if db.IsNoRows(err) || (err == nil && (s.Media == nil || !slices.Contains(append(before, after...), photo))) {
		httpx.WriteError(w, r, httpx.NotFound("Photo not found."))
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	data, contentType, err := s.Media.Read(r.Context(), s.Pool, photo)
	if err != nil {
		httpx.WriteError(w, r, httpx.NotFound("Photo not found."))
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "private, max-age=3600")
	_, _ = w.Write(data)
}
