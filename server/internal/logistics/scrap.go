package logistics

// Scrap pickups (sell by weight, MASTER_PROMPT 4.2 and 5.3). The flow:
//
//  1. The customer sees nearby dealers with their rate cards and books a slot. The rate card is
//     copied into the booking, so a later change never alters a booked pickup.
//  2. The dealer confirms; at the door the customer gives the start code.
//  3. The dealer's team weighs each material on a verified scale (Legal Metrology licence) and takes a
//     photo of the scale for every weighing. The server works out the amount from the copied rates.
//  4. The customer approves the weighed bill in the app (or turns it down, free of charge).
//  5. The dealer pays the customer (cash or UPI) and says so; the customer confirms the money arrived.
//     Only then is the pickup complete, and the dealer owes the platform its commission. A customer
//     who says the money did not come raises a dispute that support decides.

import (
	"context"
	"encoding/json"
	"fmt"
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
	"hyperlocall/internal/idem"
	"hyperlocall/internal/media"
	"hyperlocall/internal/orders"
	"hyperlocall/internal/partners"
	"hyperlocall/internal/perms"
	"hyperlocall/internal/places"
	"hyperlocall/internal/pricing"
	"hyperlocall/internal/services"
	"hyperlocall/internal/upi"
	"hyperlocall/internal/users"
)

// scrapService is the switchboard service of scrap pickups.
const scrapService = "scrap"

// scrapRoutes registers the scrap endpoints.
func (s *Service) scrapRoutes(mux *http.ServeMux) {
	c := s.Tokens.Require([]string{auth.KindCustomer})
	mux.Handle("GET /v1/scrap/dealers", c(http.HandlerFunc(s.scrapDealers)))
	mux.Handle("POST /v1/scrap/pickups", c(http.HandlerFunc(s.bookScrap)))
	mux.Handle("GET /v1/scrap/pickups/{id}", c(http.HandlerFunc(s.scrapDetail)))
	mux.Handle("POST /v1/scrap/pickups/{id}/approve", c(http.HandlerFunc(s.approveScrap)))
	mux.Handle("POST /v1/scrap/pickups/{id}/received", c(http.HandlerFunc(s.scrapReceived)))
	mux.Handle("POST /v1/scrap/pickups/{id}/dispute", c(http.HandlerFunc(s.disputeScrap)))
	mux.Handle("POST /v1/scrap/estimate", c(http.HandlerFunc(s.estimateScrap)))
	mux.Handle("GET /v1/scrap/pickups/{id}/photos/{photo}", c(http.HandlerFunc(s.customerScrapPhoto)))

	p := s.Tokens.Require([]string{auth.KindPartner})
	mux.Handle("GET /v1/partner/scrap/rates", p(http.HandlerFunc(s.myRates)))
	mux.Handle("PUT /v1/partner/scrap/rates", p(http.HandlerFunc(s.setRates)))
	mux.Handle("GET /v1/partner/scrap/pickups", p(http.HandlerFunc(s.dealerPickups)))
	mux.Handle("GET /v1/partner/scrap/pickups/{id}", p(http.HandlerFunc(s.dealerPickup)))
	mux.Handle("POST /v1/partner/scrap/pickups/{id}/accept", p(http.HandlerFunc(s.acceptScrap)))
	mux.Handle("POST /v1/partner/scrap/pickups/{id}/decline", p(http.HandlerFunc(s.declineScrap)))
	mux.Handle("POST /v1/partner/scrap/pickups/{id}/start", p(http.HandlerFunc(s.startScrap)))
	mux.Handle("POST /v1/partner/scrap/pickups/{id}/weigh", p(http.HandlerFunc(s.weighScrap)))
	mux.Handle("POST /v1/partner/scrap/pickups/{id}/paid", p(http.HandlerFunc(s.scrapPaid)))
	mux.Handle("GET /v1/partner/scrap/pickups/{id}/photos/{photo}", p(http.HandlerFunc(s.dealerScrapPhoto)))

	mux.Handle("POST /v1/admin/scrap/{id}/resolve", perms.AdminRoute(s.Tokens, perms.AdminSupportAct)(http.HandlerFunc(s.resolveScrap)))
	mux.Handle("GET /v1/admin/scrap/disputes", perms.AdminRoute(s.Tokens, perms.AdminReadOnly)(http.HandlerFunc(s.scrapDisputes)))
}

// Rate is one line of a dealer's rate card.
type Rate struct {
	Material  string `json:"material"`
	Name      string `json:"name"`
	Unit      string `json:"unit"` // kg or piece
	RatePaise int64  `json:"rate_paise"`
	IsActive  bool   `json:"is_active"`
}

// materialPattern is a material's key, like paper or e_waste.
var materialPattern = regexp.MustCompile(`^[a-z_]{2,30}$`)

// loadRates reads a dealer's active rate card.
func loadRates(ctx context.Context, q db.Querier, storeID string) ([]Rate, error) {
	rows, err := q.Query(ctx, `SELECT material, name, unit, rate_paise, is_active FROM scrap_rates WHERE store_id::text = $1 AND is_active ORDER BY name`, storeID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Rate, error) {
		var r Rate
		return r, row.Scan(&r.Material, &r.Name, &r.Unit, &r.RatePaise, &r.IsActive)
	})
}

// scrapStore checks the caller works at a scrap dealer's store and returns its id.
func (s *Service) scrapStore(ctx context.Context, p auth.Principal) (string, error) {
	if p.Kind != auth.KindPartner || p.StoreID == "" {
		return "", httpx.Forbidden("Choose a store first.")
	}
	var ok bool
	if err := s.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM store_services WHERE store_id::text = $1 AND service_key = $2)`, p.StoreID, scrapService).
		Scan(&ok); err != nil {
		return "", err
	}
	if !ok {
		return "", httpx.Forbidden("This store does not buy scrap.")
	}
	return p.StoreID, nil
}

// myRates shows the dealer's rate card.
func (s *Service) myRates(w http.ResponseWriter, r *http.Request) {
	store, err := s.scrapStore(r.Context(), auth.MustPrincipal(r))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	rows, err := s.Pool.Query(r.Context(), `SELECT material, name, unit, rate_paise, is_active FROM scrap_rates WHERE store_id::text = $1 ORDER BY name`, store)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Rate, error) {
		var rt Rate
		return rt, row.Scan(&rt.Material, &rt.Name, &rt.Unit, &rt.RatePaise, &rt.IsActive)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"rates": list})
}

// setRates replaces the dealer's rate card (owner or manager; prices are a money decision the
// manager may make only with the "change prices" power). Body: {"rates":[...]}.
func (s *Service) setRates(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var req struct {
		Rates []Rate `json:"rates"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	store, err := s.scrapStore(r.Context(), p)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if len(req.Rates) == 0 || len(req.Rates) > 50 {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_rates", "A rate card has 1 to 50 materials."))
		return
	}
	for _, rt := range req.Rates {
		if !materialPattern.MatchString(rt.Material) || len([]rune(strings.TrimSpace(rt.Name))) < 2 || len([]rune(rt.Name)) > 60 ||
			(rt.Unit != "kg" && rt.Unit != "piece") || rt.RatePaise < 0 || rt.RatePaise > 10_000_000 {
			httpx.WriteError(w, r, httpx.Unprocessable("bad_rate", "Each material needs a key, a name, kg or piece, and a rate up to ₹1,00,000."))
			return
		}
	}
	err = db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if err := perms.RequireManage(p); err != nil {
			return err
		}
		if err := perms.Require(r.Context(), tx, p, perms.EditPrices); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `UPDATE scrap_rates SET is_active = FALSE, updated_at = now() WHERE store_id::text = $1`, store); err != nil {
			return err
		}
		for _, rt := range req.Rates {
			if _, err := tx.Exec(r.Context(), `INSERT INTO scrap_rates (store_id, material, name, unit, rate_paise, is_active) VALUES ($1, $2, $3, $4, $5, $6)
				ON CONFLICT (store_id, material) DO UPDATE SET name = EXCLUDED.name, unit = EXCLUDED.unit, rate_paise = EXCLUDED.rate_paise,
				is_active = EXCLUDED.is_active, updated_at = now()`, store, rt.Material, strings.TrimSpace(rt.Name), rt.Unit, rt.RatePaise, rt.IsActive); err != nil {
				return err
			}
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "set_scrap_rates", Entity: "store",
			EntityID: store, After: map[string]any{"materials": len(req.Rates)}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// scrapDealers lists dealers that collect at one of the customer's addresses, with their rate cards
// and the seller's name (?address_id=).
func (s *Service) scrapDealers(w http.ResponseWriter, r *http.Request) {
	userID := auth.MustPrincipal(r).ID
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
	if !ok || s.Catalog.RequireOrderableIn(r.Context(), scrapService, city, zone, s.phoneOf(r.Context(), userID)) != nil {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"dealers": []any{}})
		return
	}
	rows, err := s.Pool.Query(r.Context(), `SELECT st.id::text, st.name, CASE WHEN pa.legal_name <> '' THEN pa.legal_name ELSE pa.display_name END, st.rating_avg_x100,
		(SELECT to_char(max(coalesce(l.expires_on, DATE '9999-12-31')), 'YYYY-MM-DD') FROM partner_licences l WHERE l.partner_id = st.partner_id AND l.kind = 'weighing_scale'
			AND l.status = 'verified' AND (l.expires_on IS NULL OR l.expires_on > current_date)),
		EXISTS (SELECT 1 FROM partner_licences l WHERE l.partner_id = st.partner_id AND l.kind = 'ewaste_authorisation' AND l.status = 'verified'
			AND (l.expires_on IS NULL OR l.expires_on > current_date))
		FROM stores st JOIN partners pa ON pa.id = st.partner_id JOIN store_services ss ON ss.store_id = st.id AND ss.service_key = $3
		WHERE st.can_sell AND ST_DWithin(st.location, ST_SetSRID(ST_MakePoint($2, $1), 4326)::geography, st.delivery_radius_m)
		  AND EXISTS (SELECT 1 FROM scrap_rates sr WHERE sr.store_id = st.id AND sr.is_active)
		  AND `+services.StoreAllowedSQL("st", "$3")+`
		ORDER BY st.rating_avg_x100 DESC LIMIT 20`, addr.Lat, addr.Lng, scrapService)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	type dealer struct {
		ID, Name, Seller string
		Rating           int
		// ScaleUntil is the verified scale licence's expiry ("9999-12-31" = none), nil = no verified scale.
		ScaleUntil *string
		EWaste     bool
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (dealer, error) {
		var d dealer
		return d, row.Scan(&d.ID, &d.Name, &d.Seller, &d.Rating, &d.ScaleUntil, &d.EWaste)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(list))
	for _, d := range list {
		rates, err := loadRates(r.Context(), s.Pool, d.ID)
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		// The scale badge (Legal Metrology) shows its certificate date; no expiry date shows no date.
		scaleUntil := ""
		if d.ScaleUntil != nil && *d.ScaleUntil != "9999-12-31" {
			scaleUntil = *d.ScaleUntil
		}
		out = append(out, map[string]any{"store_id": d.ID, "name": d.Name, "seller_name": d.Seller, "rating_x100": d.Rating, "rates": rates,
			"scale_verified": d.ScaleUntil != nil, "scale_verified_until": scaleUntil, "ewaste_authorised": d.EWaste})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"dealers": out})
}

// ScrapBooking is a scrap pickup the customer books.
type ScrapBooking struct {
	StoreID   string    `json:"store_id"`
	AddressID string    `json:"address_id"`
	SlotStart time.Time `json:"slot_start"`
	// Estimate is what the customer says there is (free text, shown to the dealer).
	Estimate string `json:"estimate"`
	// PayoutMethod is how the dealer pays the customer: cash or upi (then PayoutVPA).
	PayoutMethod  string `json:"payout_method"`
	PayoutVPA     string `json:"payout_vpa"`
	ClientOrderID string `json:"client_order_id"`
	// Materials are rate-card materials the customer has (chips, none chosen by default).
	Materials []string `json:"materials"`
	// WeightBand is the rough total weight: up_to_10, 10_25, 25_50, 50_100 or over_100 (kg).
	WeightBand string `json:"weight_band"`
	// PhotoIDs are up to 3 optional photos of the scrap (uploaded first, purpose proof).
	PhotoIDs []string `json:"photo_ids"`
}

// weightBands are the rough weight choices, as low and high kg for the "you may get" range.
var weightBands = map[string][2]int64{"up_to_10": {1, 10}, "10_25": {10, 25}, "25_50": {25, 50}, "50_100": {50, 100}, "over_100": {100, 200}}

// estimateRange checks the customer's materials against the rate card and works out "you may get
// ₹A–₹B": the weight band's low end at the lowest chosen per-kg rate up to its high end at the
// highest, plus one piece of each chosen per-piece item. It is a range to set expectations, never a
// promise: the bill comes only from the scale at the door. No band or no materials gives 0–0.
func estimateRange(rates []Rate, materials []string, band string) ([]string, int64, int64, error) {
	if materials == nil {
		materials = []string{}
	}
	if len(materials) > 30 {
		return nil, 0, 0, httpx.Unprocessable("bad_material", "Choose up to 30 materials.")
	}
	kg, ok := weightBands[band]
	if band != "" && !ok {
		return nil, 0, 0, httpx.Unprocessable("bad_weight_band", "Choose a rough weight from the list.")
	}
	byKey := map[string]Rate{}
	for _, r := range rates {
		byKey[r.Material] = r
	}
	seen := map[string]bool{}
	var lowRate, highRate, pieces int64
	for _, m := range materials {
		r, known := byKey[m]
		if !known || seen[m] {
			return nil, 0, 0, httpx.Unprocessable("bad_material", "Choose materials from this dealer's rate card, each once.")
		}
		seen[m] = true
		if r.Unit == "kg" {
			if lowRate == 0 || r.RatePaise < lowRate {
				lowRate = r.RatePaise
			}
			highRate = max(highRate, r.RatePaise)
		} else {
			pieces += r.RatePaise
		}
	}
	minPaise, maxPaise := pieces, pieces
	if ok {
		minPaise += kg[0] * lowRate
		maxPaise += kg[1] * highRate
	}
	return materials, minPaise, maxPaise, nil
}

// estimateScrap answers "you may get ₹A–₹B" for a dealer, materials and weight band before booking.
// Body: {"store_id","address_id","materials":[],"weight_band"}. A dealer the customer cannot book here
// (Scrap off, or the dealer hidden) answers like an unknown one.
func (s *Service) estimateScrap(w http.ResponseWriter, r *http.Request) {
	var req struct {
		StoreID    string   `json:"store_id"`
		AddressID  string   `json:"address_id"`
		Materials  []string `json:"materials"`
		WeightBand string   `json:"weight_band"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	userID := auth.MustPrincipal(r).ID
	addr, err := users.LoadAddress(r.Context(), s.Pool, userID, req.AddressID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	zone, city, ok, err := places.ZoneAt(r.Context(), s.Pool, addr.Lat, addr.Lng)
	if err == nil && (!ok || s.Catalog.RequireOrderableIn(r.Context(), scrapService, city, zone, s.phoneOf(r.Context(), userID)) != nil ||
		s.Catalog.RequireStore(r.Context(), scrapService, req.StoreID) != nil) {
		err = httpx.NotFound("Dealer not found.")
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	rates, err := loadRates(r.Context(), s.Pool, req.StoreID)
	if err == nil && len(rates) == 0 {
		err = httpx.NotFound("Dealer not found.")
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	_, minPaise, maxPaise, err := estimateRange(rates, req.Materials, req.WeightBand)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"min_paise": minPaise, "max_paise": maxPaise})
}

// scrapQuote is the bill saved with a scrap pickup: the copied rates, then the weighed lines.
type scrapQuote struct {
	Rates      []Rate             `json:"rates"`
	Lines      []scrapLine        `json:"lines,omitempty"`
	ValuePaise int64              `json:"value_paise"`
	Settlement pricing.Settlement `json:"settlement"`
}

// scrapLine is one weighed material.
type scrapLine struct {
	Material     string `json:"material"`
	Name         string `json:"name"`
	Unit         string `json:"unit"`
	Quantity     int    `json:"quantity"` // grams for kg, pieces otherwise
	RatePaise    int64  `json:"rate_paise"`
	AmountPaise  int64  `json:"amount_paise"`
	ScalePhotoID string `json:"scale_photo_id"`
}

// bookScrap books a scrap pickup (Idempotency-Key required).
func (s *Service) bookScrap(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	key, err := httpx.RequireIdempotencyKey(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var req ScrapBooking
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
	saved, err := idem.Do(r.Context(), s.Pool, "customer:"+p.ID+":book_scrap", key, hash, func(tx pgx.Tx) (idem.Result, error) {
		out, err := s.placeScrap(r.Context(), tx, p.ID, phone, req)
		if err != nil {
			return idem.Result{}, err
		}
		return idem.Result{Status: http.StatusCreated, Body: out}, nil
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(saved.Status)
	_, _ = w.Write(saved.Body)
}

// placeScrap books the pickup inside tx.
func (s *Service) placeScrap(ctx context.Context, tx pgx.Tx, userID, phone string, req ScrapBooking) (map[string]any, error) {
	addr, err := users.LoadAddress(ctx, tx, userID, req.AddressID)
	if err != nil {
		return nil, err
	}
	zone, city, ok, err := places.ZoneAt(ctx, tx, addr.Lat, addr.Lng)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, httpx.Unprocessable("area_not_served", "Sorry, we do not collect at this address yet.")
	}
	if err := s.Catalog.RequireOrderableIn(ctx, scrapService, city, zone, phone); err != nil {
		return nil, err
	}
	st, err := partners.LoadStore(ctx, tx, req.StoreID)
	if err != nil || !st.CanSell {
		return nil, httpx.Unprocessable("dealer_unavailable", "This dealer is not taking pickups right now.")
	}
	if err := s.Catalog.RequireStore(ctx, scrapService, st.ID); err != nil {
		return nil, err
	}
	var covers, buysScrap bool
	if err := tx.QueryRow(ctx, `SELECT ST_DWithin(location, ST_SetSRID(ST_MakePoint($3, $2), 4326)::geography, delivery_radius_m),
		EXISTS (SELECT 1 FROM store_services WHERE store_id = stores.id AND service_key = $4) FROM stores WHERE id::text = $1`,
		st.ID, addr.Lat, addr.Lng, scrapService).Scan(&covers, &buysScrap); err != nil {
		return nil, err
	}
	if !covers || !buysScrap {
		return nil, httpx.Unprocessable("dealer_too_far", "This dealer does not collect at this address.")
	}
	rates, err := loadRates(ctx, tx, st.ID)
	if err != nil {
		return nil, err
	}
	if len(rates) == 0 {
		return nil, httpx.Unprocessable("no_rates", "This dealer has no rate card yet.")
	}
	materials, minPaise, maxPaise, err := estimateRange(rates, req.Materials, req.WeightBand)
	if err != nil {
		return nil, err
	}
	if req.PhotoIDs == nil {
		req.PhotoIDs = []string{}
	}
	if len(req.PhotoIDs) > 3 {
		return nil, httpx.Unprocessable("too_many_photos", "Add up to 3 photos.")
	}
	if len(req.PhotoIDs) > 0 {
		if err := checkPhotos(req.PhotoIDs, 0, "photos of the scrap"); err != nil {
			return nil, err
		}
		if err := media.Owned(ctx, tx, req.PhotoIDs, auth.Principal{Kind: auth.KindCustomer, ID: userID}); err != nil {
			return nil, err
		}
	}
	cfg, version, err := s.Pricing.Current(ctx)
	if err != nil {
		return nil, err
	}
	now := s.Orders.Clock()
	end := req.SlotStart.Add(time.Duration(s.Settings.Int("scrap.slot_minutes")) * time.Minute)
	if pricing.ScheduledWindow(cfg, now, req.SlotStart, end) != nil || !openAt(st, req.SlotStart) {
		return nil, httpx.Unprocessable("bad_slot", "Choose a time from an hour to 7 days ahead, when the dealer works.")
	}
	payout := strings.TrimSpace(req.PayoutVPA)
	sealed, hint := "", ""
	switch req.PayoutMethod {
	case "cash":
	case "upi":
		if !upi.ValidVPA(payout) {
			return nil, httpx.Unprocessable("bad_upi", "Enter the UPI ID to be paid on, like name@okicici.")
		}
		if sealed, err = s.Box.Seal(payout); err != nil {
			return nil, err
		}
		at := strings.IndexByte(payout, '@')
		hint = payout[:min(2, at)] + "•••" + payout[at:]
	default:
		return nil, httpx.Unprocessable("bad_payout", "Choose how the dealer pays you: cash or UPI.")
	}
	var v httpx.Validator
	estimate := v.Text("estimate", req.Estimate, 0, 300)
	if err := v.Err(); err != nil {
		return nil, err
	}
	acceptBy := now.Add(time.Duration(s.Settings.Int("scrap.accept_minutes")) * time.Minute)
	if acceptBy.After(req.SlotStart) {
		acceptBy = req.SlotStart
	}
	z := zone
	created, err := s.Orders.Create(ctx, tx, orders.NewOrder{
		Kind: orders.KindScrap, ClientOrderID: req.ClientOrderID, UserID: userID, StoreID: st.ID, ServiceKey: scrapService, CityID: city, ZoneID: &z,
		Status: "placed", Tier: pricing.TierScheduled, WindowStart: req.SlotStart, WindowEnd: end, PaymentMethod: "none", PaymentStatus: "paid",
		PricingVersion: version, Quote: scrapQuote{Rates: rates}, Address: addr, DropLat: addr.Lat, DropLng: addr.Lng, AcceptBy: &acceptBy,
		Event: "scrap pickup booked",
	})
	if err != nil {
		return nil, err
	}
	out := map[string]any{"order_id": created.OrderID, "code": created.Code, "status": created.Status, "rates": rates}
	if created.Existing {
		return out, nil
	}
	ratesJSON, _ := json.Marshal(rates)
	if _, err := tx.Exec(ctx, `INSERT INTO scrap_jobs (order_id, rates, estimate, payout_method, payout_vpa_sealed, payout_vpa_hint,
		materials, weight_band, photo_ids, estimate_min_paise, estimate_max_paise) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
		created.OrderID, ratesJSON, estimate, req.PayoutMethod, sealed, hint, materials, req.WeightBand, req.PhotoIDs, minPaise, maxPaise); err != nil {
		return nil, err
	}
	out["start_code"] = created.DeliveryCode
	return out, nil
}

// openAt reports whether a store works at moment t (by its hours and holidays; no hours = any time).
func openAt(st partners.Store, t time.Time) bool {
	h, err := partners.ParseHours(st.Hours)
	if err != nil {
		return false
	}
	holidays := map[string]bool{}
	for _, d := range st.Holidays {
		holidays[d] = true
	}
	if h.Empty() {
		return !holidays[t.In(partners.India).Format("2006-01-02")]
	}
	return h.OpenAt(t, holidays)
}

// scrapJob is a scrap pickup as both sides see it.
type scrapJob struct {
	OrderID, Code, Status, StoreID, UserID, PayoutMethod, PayoutHint, Estimate string
	ValuePaise                                                                 int64
	WeighedAt, ApprovedAt, PaidAt, ReceivedAt, DisputedAt                      *time.Time
	Quote                                                                      scrapQuote
	// Materials, WeightBand and PhotoIDs are what the customer said they have (S6).
	Materials  []string
	WeightBand string
	PhotoIDs   []string
	// EstimateMin and EstimateMax are the "you may get" range worked out at booking.
	EstimateMin, EstimateMax int64
	// ReweighAskedAt is set while the customer has asked the dealer to weigh again.
	ReweighAskedAt  *time.Time
	DisputePhotoIDs []string
}

// photos lists every photo on the pickup: the scale photos, the customer's photos of the scrap and
// of a dispute. Only these may be opened through the pickup's photo endpoints.
func (j *scrapJob) photos() []string {
	out := append(append([]string{}, j.PhotoIDs...), j.DisputePhotoIDs...)
	for _, l := range j.Quote.Lines {
		if l.ScalePhotoID != "" {
			out = append(out, l.ScalePhotoID)
		}
	}
	return out
}

// loadScrap reads a scrap pickup (locked when q is a transaction and lock is true).
func loadScrap(ctx context.Context, q db.Querier, orderID string, lock bool) (*scrapJob, error) {
	sql := `SELECT o.id::text, o.code, o.status, o.store_id::text, o.user_id::text, j.payout_method, j.payout_vpa_hint, j.estimate, j.value_paise,
		j.weighed_at, j.approved_at, j.paid_at, j.received_at, j.disputed_at, o.quote,
		j.materials, j.weight_band, j.photo_ids, j.estimate_min_paise, j.estimate_max_paise, j.reweigh_asked_at, j.dispute_photo_ids
		FROM orders o JOIN scrap_jobs j ON j.order_id = o.id WHERE o.id::text = $1`
	if lock {
		sql += ` FOR UPDATE OF o, j`
	}
	var j scrapJob
	var raw []byte
	err := q.QueryRow(ctx, sql, orderID).Scan(&j.OrderID, &j.Code, &j.Status, &j.StoreID, &j.UserID, &j.PayoutMethod, &j.PayoutHint, &j.Estimate, &j.ValuePaise,
		&j.WeighedAt, &j.ApprovedAt, &j.PaidAt, &j.ReceivedAt, &j.DisputedAt, &raw,
		&j.Materials, &j.WeightBand, &j.PhotoIDs, &j.EstimateMin, &j.EstimateMax, &j.ReweighAskedAt, &j.DisputePhotoIDs)
	if db.IsNoRows(err) {
		return nil, httpx.NotFound("Pickup not found.")
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal(raw, &j.Quote)
	return &j, nil
}

// view is a scrap pickup as the app shows it.
func (j *scrapJob) view() map[string]any {
	return map[string]any{"order_id": j.OrderID, "code": j.Code, "status": j.Status, "payout_method": j.PayoutMethod, "payout_to": j.PayoutHint,
		"estimate": j.Estimate, "value_paise": j.ValuePaise, "rates": j.Quote.Rates, "lines": j.Quote.Lines, "weighed_at": j.WeighedAt,
		"approved_at": j.ApprovedAt, "paid_at": j.PaidAt, "received_at": j.ReceivedAt, "disputed_at": j.DisputedAt,
		"materials": j.Materials, "weight_band": j.WeightBand, "photo_ids": j.PhotoIDs, "estimate_min_paise": j.EstimateMin,
		"estimate_max_paise": j.EstimateMax, "reweigh_asked_at": j.ReweighAskedAt, "dispute_photo_ids": j.DisputePhotoIDs}
}

// customerScrap runs a customer action on their own pickup in a transaction.
func (s *Service) customerScrap(w http.ResponseWriter, r *http.Request, act func(tx pgx.Tx, j *scrapJob) error) {
	userID := auth.MustPrincipal(r).ID
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		j, err := loadScrap(r.Context(), tx, r.PathValue("id"), true)
		if err != nil {
			return err
		}
		if j.UserID != userID {
			return httpx.NotFound("Pickup not found.")
		}
		return act(tx, j)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	s.scrapDetail(w, r)
}

// scrapDetail shows one of the customer's pickups (the start code until the job starts).
func (s *Service) scrapDetail(w http.ResponseWriter, r *http.Request) {
	userID := auth.MustPrincipal(r).ID
	j, err := loadScrap(r.Context(), s.Pool, r.PathValue("id"), false)
	if err == nil && j.UserID != userID {
		err = httpx.NotFound("Pickup not found.")
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out := j.view()
	// The pass shows the dealer and the booked slot.
	var dealer string
	var slot time.Time
	if err := s.Pool.QueryRow(r.Context(), `SELECT s.name, o.window_start FROM orders o JOIN stores s ON s.id = o.store_id WHERE o.id::text = $1`, j.OrderID).
		Scan(&dealer, &slot); err == nil {
		out["store_name"], out["slot_start"] = dealer, slot
	}
	if j.Status == "placed" || j.Status == "accepted" {
		var sealed string
		if err := s.Pool.QueryRow(r.Context(), `SELECT delivery_code_sealed FROM orders WHERE id::text = $1`, j.OrderID).Scan(&sealed); err == nil {
			if code, err := s.Orders.OpenCode(sealed); err == nil {
				out["start_code"] = code
			}
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"pickup": out})
}

// approveScrap is the customer accepting the weighed bill. Body: {"approve": true}; false turns the
// sale down, free of charge.
func (s *Service) approveScrap(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Approve bool `json:"approve"`
		// Reweigh (with approve false) asks the dealer to weigh again instead of turning the sale down.
		Reweigh bool `json:"reweigh"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	s.customerScrap(w, r, func(tx pgx.Tx, j *scrapJob) error {
		if j.Status != "started" || j.WeighedAt == nil || j.ApprovedAt != nil {
			return httpx.Conflict("not_weighed", "There is no weighed bill waiting for you.")
		}
		if !req.Approve && req.Reweigh {
			// The weighed bill is set aside until the dealer weighs again (with new scale photos).
			if _, err := tx.Exec(r.Context(), `UPDATE scrap_jobs SET reweigh_asked_at = now(), weighed_at = NULL WHERE order_id::text = $1`, j.OrderID); err != nil {
				return err
			}
			if s.RT != nil {
				s.RT.Publish(r.Context(), "store:"+j.StoreID, "scrap.reweigh", map[string]any{"order_id": j.OrderID, "code": j.Code})
			}
			return nil
		}
		if !req.Approve {
			_, err := s.Orders.Cancel(r.Context(), tx, j.OrderID, orders.CauseCustomer, "customer", j.UserID, "turned down the weighed price", false)
			return err
		}
		_, err := tx.Exec(r.Context(), `UPDATE scrap_jobs SET approved_at = now() WHERE order_id::text = $1`, j.OrderID)
		return err
	})
}

// scrapReceived is the customer confirming the dealer's money arrived: the pickup is complete and
// the dealer owes the platform its commission.
func (s *Service) scrapReceived(w http.ResponseWriter, r *http.Request) {
	s.customerScrap(w, r, func(tx pgx.Tx, j *scrapJob) error {
		if j.Status != "started" || j.PaidAt == nil {
			return httpx.Conflict("not_paid", "The dealer has not said they paid yet.")
		}
		return s.completeScrap(r.Context(), tx, j, "customer", j.UserID)
	})
}

// completeScrap finishes a pickup: the money is received, the order is delivered and settled.
func (s *Service) completeScrap(ctx context.Context, tx pgx.Tx, j *scrapJob, actor, actorID string) error {
	if _, err := tx.Exec(ctx, `UPDATE scrap_jobs SET received_at = now() WHERE order_id::text = $1`, j.OrderID); err != nil {
		return err
	}
	o, err := s.Orders.Lock(ctx, tx, j.OrderID)
	if err != nil {
		return err
	}
	if err := s.Orders.Move(ctx, tx, o, "delivered", actor, actorID, "money received"); err != nil {
		return err
	}
	if s.Orders.OnDelivered != nil {
		return s.Orders.OnDelivered(ctx, tx, j.OrderID)
	}
	return nil
}

// disputeScrap is the customer saying the dealer's money did not arrive. Body: {"note":"..."}.
func (s *Service) disputeScrap(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Note string `json:"note"`
		// PhotoIDs are up to 3 optional photos (a payment screen, for example), uploaded first.
		PhotoIDs []string `json:"photo_ids"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if req.PhotoIDs == nil {
		req.PhotoIDs = []string{}
	}
	s.customerScrap(w, r, func(tx pgx.Tx, j *scrapJob) error {
		if j.Status != "started" || j.PaidAt == nil || j.DisputedAt != nil {
			return httpx.Conflict("cannot_dispute", "Only a payment the dealer reported can be disputed.")
		}
		if len([]rune(strings.TrimSpace(req.Note))) < 3 {
			return httpx.Unprocessable("note_needed", "Say what went wrong.")
		}
		if len(req.PhotoIDs) > 3 {
			return httpx.Unprocessable("too_many_photos", "Add up to 3 photos.")
		}
		if len(req.PhotoIDs) > 0 {
			if err := checkPhotos(req.PhotoIDs, 0, "photos"); err != nil {
				return err
			}
			if err := media.Owned(r.Context(), tx, req.PhotoIDs, auth.MustPrincipal(r)); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(r.Context(), `UPDATE scrap_jobs SET disputed_at = now(), dispute_note = $2, dispute_photo_ids = $3 WHERE order_id::text = $1`,
			j.OrderID, truncateRunes(req.Note, 500), req.PhotoIDs); err != nil {
			return err
		}
		s.RT.Publish(r.Context(), "admin:live", "scrap.disputed", map[string]any{"order_id": j.OrderID, "code": j.Code})
		return nil
	})
}

// dealerScrap runs a dealer action on one of its store's pickups in a transaction.
func (s *Service) dealerScrap(w http.ResponseWriter, r *http.Request, roles []string, act func(tx pgx.Tx, p auth.Principal, j *scrapJob) error) {
	p := auth.MustPrincipal(r)
	var j *scrapJob
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if err := perms.RequireStoreRole(p, roles...); err != nil {
			return err
		}
		var err error
		if j, err = loadScrap(r.Context(), tx, r.PathValue("id"), true); err != nil {
			return err
		}
		if j.StoreID != p.StoreID {
			return httpx.NotFound("Pickup not found.")
		}
		return act(tx, p, j)
	})
	if orders.IsWrongCode(err) {
		httpx.WriteError(w, r, httpx.Unauthorized("That code is not right."))
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if j, err = loadScrap(r.Context(), s.Pool, r.PathValue("id"), false); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"pickup": s.dealerView(r.Context(), j)})
}

// sendPhoto writes one of the pickup's photos (private files, read through the API only).
func (s *Service) sendPhoto(w http.ResponseWriter, r *http.Request, j *scrapJob) {
	photo := r.PathValue("photo")
	if s.Media == nil || !slices.Contains(j.photos(), photo) {
		httpx.WriteError(w, r, httpx.NotFound("Photo not found."))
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

// customerScrapPhoto lets the customer see a photo on their pickup: the dealer's scale photos
// (to check the weighing) and their own.
func (s *Service) customerScrapPhoto(w http.ResponseWriter, r *http.Request) {
	j, err := loadScrap(r.Context(), s.Pool, r.PathValue("id"), false)
	if err == nil && j.UserID != auth.MustPrincipal(r).ID {
		err = httpx.NotFound("Pickup not found.")
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	s.sendPhoto(w, r, j)
}

// dealerScrapPhoto lets the dealer's staff see a photo on one of the store's pickups (the
// customer's photos of the scrap and of a dispute, and their own scale photos).
func (s *Service) dealerScrapPhoto(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	if err := perms.RequireStoreRole(p, perms.StoreRoles...); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	j, err := loadScrap(r.Context(), s.Pool, r.PathValue("id"), false)
	if err == nil && j.StoreID != p.StoreID {
		err = httpx.NotFound("Pickup not found.")
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	s.sendPhoto(w, r, j)
}

// dealerView is a pickup as the dealer sees it. The customer's UPI ID (personal data) is shown in
// full only when the dealer must pay it: after the customer approved the weighed bill, before the
// dealer has paid.
func (s *Service) dealerView(ctx context.Context, j *scrapJob) map[string]any {
	v := j.view()
	// When and where: the full address (never the phone) only once the dealer has confirmed; the
	// customer's own words on a dispute so the dealer can answer support.
	var addr json.RawMessage
	var start, end time.Time
	var note string
	if err := s.Pool.QueryRow(ctx, `SELECT o.window_start, o.window_end, coalesce(sj.dispute_note, ''),
		CASE WHEN o.status IN ('accepted','started') THEN o.address - 'receiver_phone' ELSE jsonb_build_object('line2', o.address->>'line2', 'city', o.address->>'city') END
		FROM orders o JOIN scrap_jobs sj ON sj.order_id = o.id WHERE o.id::text = $1`, j.OrderID).Scan(&start, &end, &note, &addr); err == nil {
		v["slot_start"], v["slot_end"], v["address"] = start, end, addr
		if j.DisputedAt != nil {
			v["dispute_note"] = note
		}
	}
	if j.PayoutMethod == "upi" && j.ApprovedAt != nil && j.PaidAt == nil && j.Status == "started" {
		var sealed string
		if err := s.Pool.QueryRow(ctx, `SELECT payout_vpa_sealed FROM scrap_jobs WHERE order_id::text = $1`, j.OrderID).Scan(&sealed); err == nil {
			if vpa, err := s.Box.Open(sealed); err == nil {
				v["pay_to_upi_id"] = vpa
			}
		}
	}
	return v
}

// dealerPickups lists the store's pickups (?status=), with the address for confirmed ones.
func (s *Service) dealerPickups(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	if err := perms.RequireStoreRole(p, perms.StoreRoles...); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	rows, err := s.Pool.Query(r.Context(), `SELECT o.id::text, o.code, o.status, o.window_start, j.estimate, j.value_paise,
		CASE WHEN o.status IN ('accepted','started') THEN o.address - 'receiver_phone' ELSE jsonb_build_object('line2', o.address->>'line2', 'city', o.address->>'city') END,
		j.payout_method, j.weighed_at, j.approved_at, j.paid_at, j.reweigh_asked_at, j.disputed_at
		FROM orders o JOIN scrap_jobs j ON j.order_id = o.id WHERE o.store_id::text = $1 AND ($2 = '' OR o.status = $2)
		ORDER BY o.window_start LIMIT 200`, p.StoreID, r.URL.Query().Get("status"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var id, code, status, estimate, payout string
		var at time.Time
		var value int64
		var addr json.RawMessage
		var weighed, approved, paid, reweigh, disputed *time.Time
		err := row.Scan(&id, &code, &status, &at, &estimate, &value, &addr, &payout, &weighed, &approved, &paid, &reweigh, &disputed)
		return map[string]any{"order_id": id, "code": code, "status": status, "slot_start": at, "estimate": estimate, "value_paise": value, "address": addr,
			"payout_method": payout, "weighed_at": weighed, "approved_at": approved, "paid_at": paid, "reweigh_asked_at": reweigh, "disputed_at": disputed}, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"pickups": list})
}

// dealerPickup shows one of the store's pickups (with the customer's UPI ID only when it must be paid).
func (s *Service) dealerPickup(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	if err := perms.RequireStoreRole(p, perms.StoreRoles...); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	j, err := loadScrap(r.Context(), s.Pool, r.PathValue("id"), false)
	if err == nil && j.StoreID != p.StoreID {
		err = httpx.NotFound("Pickup not found.")
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"pickup": s.dealerView(r.Context(), j)})
}

// acceptScrap is the dealer confirming a booked pickup.
func (s *Service) acceptScrap(w http.ResponseWriter, r *http.Request) {
	s.dealerScrap(w, r, []string{perms.RoleOwner, perms.RoleManager, perms.RoleStaff}, func(tx pgx.Tx, p auth.Principal, j *scrapJob) error {
		o, err := s.Orders.Lock(r.Context(), tx, j.OrderID)
		if err != nil {
			return err
		}
		return s.Orders.Move(r.Context(), tx, o, "accepted", "partner", p.ID, "")
	})
}

// declineScrap is the dealer turning a pickup down before it starts, with a reason the customer
// sees (owner, manager or staff). The customer pays nothing: the cause is the dealer. Body:
// {"reason":"..."}.
func (s *Service) declineScrap(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Reason string `json:"reason"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	reason := truncateRunes(req.Reason, 200)
	if len([]rune(reason)) < 3 {
		httpx.WriteError(w, r, httpx.Unprocessable("reason_needed", "Say why; the customer will see it."))
		return
	}
	s.dealerScrap(w, r, []string{perms.RoleOwner, perms.RoleManager, perms.RoleStaff}, func(tx pgx.Tx, p auth.Principal, j *scrapJob) error {
		if j.Status != "placed" && j.Status != "accepted" {
			return httpx.Conflict("bad_status", "A pickup that has started cannot be turned down.")
		}
		_, err := s.Orders.Cancel(r.Context(), tx, j.OrderID, orders.CauseStore, "partner", p.ID, "declined by the dealer: "+reason, false)
		return err
	})
}

// startScrap is the dealer's team at the door with the customer's start code. Body: {"code":"1234"}.
func (s *Service) startScrap(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code string `json:"code"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	s.startWithCode(w, r, req.Code)
}

// startWithCode checks the start code; a wrong code is counted and kept even though it is refused.
func (s *Service) startWithCode(w http.ResponseWriter, r *http.Request, code string) {
	p := auth.MustPrincipal(r)
	wrong := false
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if err := perms.RequireStoreRole(p, perms.StoreRoles...); err != nil {
			return err
		}
		o, err := s.Orders.Lock(r.Context(), tx, r.PathValue("id"))
		if err != nil {
			return err
		}
		if o.Kind != orders.KindScrap || o.StoreID != p.StoreID {
			return httpx.NotFound("Pickup not found.")
		}
		if o.Status != "accepted" {
			return httpx.Conflict("not_confirmed", "Confirm the pickup first.")
		}
		if err := s.Orders.CheckCode(r.Context(), tx, o, "delivery", code); err != nil {
			if orders.IsWrongCode(err) {
				wrong = true
				return nil // commit the counted try
			}
			return err
		}
		return s.Orders.Move(r.Context(), tx, o, "started", "partner", p.ID, "")
	})
	if err == nil && wrong {
		err = httpx.Unauthorized("That code is not right.")
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	j, err := loadScrap(r.Context(), s.Pool, r.PathValue("id"), false)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"pickup": s.dealerView(r.Context(), j)})
}

// WeighIn is one weighing at the door.
type WeighIn struct {
	Material string `json:"material"`
	// Quantity is grams for materials sold by the kg, pieces otherwise.
	Quantity     int    `json:"quantity"`
	ScalePhotoID string `json:"scale_photo_id"`
}

// weighScrap records the weighing (replacing an earlier one until the customer approves). Every
// weighing by the kg needs a photo of the scale; amounts come from the rates copied at booking.
func (s *Service) weighScrap(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Lines []WeighIn `json:"lines"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	s.dealerScrap(w, r, perms.StoreRoles, func(tx pgx.Tx, p auth.Principal, j *scrapJob) error {
		if j.Status != "started" || j.ApprovedAt != nil {
			return httpx.Conflict("cannot_weigh", "Weigh after starting, before the customer approves.")
		}
		if len(req.Lines) == 0 || len(req.Lines) > 30 {
			return httpx.Unprocessable("bad_weighing", "Weigh 1 to 30 materials.")
		}
		rates := map[string]Rate{}
		for _, rt := range j.Quote.Rates {
			rates[rt.Material] = rt
		}
		var lines []scrapLine
		value := int64(0)
		seen := map[string]bool{}
		for _, in := range req.Lines {
			rt, ok := rates[in.Material]
			if !ok || seen[in.Material] {
				return httpx.Unprocessable("bad_material", "Use each material from the rate card once.")
			}
			seen[in.Material] = true
			if in.Quantity < 1 || in.Quantity > 10_000_000 {
				return httpx.Unprocessable("bad_quantity", "Enter the weight in grams (or the number of pieces).")
			}
			if in.ScalePhotoID != "" && !photoPattern.MatchString(in.ScalePhotoID) {
				return httpx.Unprocessable("bad_photo", "Take the photo of the scale again.")
			}
			if rt.Unit == "kg" && in.ScalePhotoID == "" {
				return httpx.Unprocessable("scale_photo_needed", fmt.Sprintf("Take a photo of the scale showing the weight of %s.", rt.Name))
			}
			amount := int64(in.Quantity) * rt.RatePaise
			if rt.Unit == "kg" {
				amount = (int64(in.Quantity)*rt.RatePaise + 500) / 1000 // grams × rate per kg, rounded to the paisa
			}
			lines = append(lines, scrapLine{Material: rt.Material, Name: rt.Name, Unit: rt.Unit, Quantity: in.Quantity, RatePaise: rt.RatePaise,
				AmountPaise: amount, ScalePhotoID: in.ScalePhotoID})
			value += amount
		}
		photos := []string{}
		for _, l := range lines {
			if l.ScalePhotoID != "" {
				photos = append(photos, l.ScalePhotoID)
			}
		}
		if err := media.Owned(r.Context(), tx, photos, p); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `DELETE FROM scrap_lines WHERE order_id::text = $1`, j.OrderID); err != nil {
			return err
		}
		for i, l := range lines {
			if _, err := tx.Exec(r.Context(), `INSERT INTO scrap_lines (order_id, line_no, material, name, unit, quantity, rate_paise, amount_paise, scale_photo_id)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`, j.OrderID, i+1, l.Material, l.Name, l.Unit, l.Quantity, l.RatePaise, l.AmountPaise, l.ScalePhotoID); err != nil {
				return err
			}
		}
		cfg, _, err := s.Pricing.Current(r.Context())
		if err != nil {
			return err
		}
		var commissionBP int
		if err := tx.QueryRow(r.Context(), `SELECT coalesce((SELECT g.commission_bp FROM categories c JOIN category_config g ON g.category_id = c.id
			WHERE c.service_key = $1 AND c.is_active ORDER BY c.sort_order LIMIT 1), 0)`, scrapService).Scan(&commissionBP); err != nil {
			return err
		}
		q := scrapQuote{Rates: j.Quote.Rates, Lines: lines, ValuePaise: value, Settlement: pricing.ScrapSettlement(cfg, value, commissionBP)}
		raw, _ := json.Marshal(q)
		if _, err := tx.Exec(r.Context(), `UPDATE orders SET quote = $2, item_total_paise = $3, store_dues_paise = $4, updated_at = now() WHERE id::text = $1`,
			j.OrderID, raw, value, q.Settlement.VendorDuesPaise); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `UPDATE scrap_jobs SET value_paise = $2, weighed_at = now(), reweigh_asked_at = NULL WHERE order_id::text = $1`, j.OrderID, value); err != nil {
			return err
		}
		s.RT.Publish(r.Context(), "order:"+j.OrderID, "scrap.weighed", map[string]any{"order_id": j.OrderID, "value_paise": value})
		return nil
	})
}

// scrapPaid is the dealer saying it paid the customer (after the customer approved). Body:
// {"reference":"UTR or note"}. The customer confirms the money arrived.
func (s *Service) scrapPaid(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Reference string `json:"reference"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	s.dealerScrap(w, r, []string{perms.RoleOwner, perms.RoleManager, perms.RoleStaff}, func(tx pgx.Tx, p auth.Principal, j *scrapJob) error {
		if j.Status != "started" || j.ApprovedAt == nil || j.PaidAt != nil {
			return httpx.Conflict("not_approved", "Pay after the customer approves the weighed bill.")
		}
		if _, err := tx.Exec(r.Context(), `UPDATE scrap_jobs SET paid_at = now(), paid_reference = $2 WHERE order_id::text = $1`,
			j.OrderID, truncateRunes(req.Reference, 40)); err != nil {
			return err
		}
		s.RT.Publish(r.Context(), "order:"+j.OrderID, "scrap.paid", map[string]any{"order_id": j.OrderID})
		return nil
	})
}

// scrapDispute is one disputed pickup waiting for support.
type scrapDispute struct {
	OrderID     string    `json:"order_id"`
	Code        string    `json:"code"`
	DealerName  string    `json:"dealer_name"`
	ValuePaise  int64     `json:"value_paise"`
	WeightBand  string    `json:"weight_band"`
	Materials   []string  `json:"materials"`
	DisputeNote string    `json:"dispute_note"`
	DisputedAt  time.Time `json:"disputed_at"`
}

// scrapDisputes lists the pickups a customer disputed that are still open, oldest first; support
// decides each with POST /v1/admin/scrap/{id}/resolve (the id is the order id).
func (s *Service) scrapDisputes(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Pool.Query(r.Context(), `SELECT o.id::text, o.code, coalesce(st.name, ''), coalesce(j.value_paise, 0), coalesce(j.weight_band, ''),
		coalesce(j.materials, '{}'), coalesce(j.dispute_note, ''), j.disputed_at
		FROM scrap_jobs j JOIN orders o ON o.id = j.order_id LEFT JOIN stores st ON st.id = o.store_id
		WHERE j.disputed_at IS NOT NULL AND o.status = 'started' ORDER BY j.disputed_at LIMIT 200`)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (scrapDispute, error) {
		var d scrapDispute
		return d, row.Scan(&d.OrderID, &d.Code, &d.DealerName, &d.ValuePaise, &d.WeightBand, &d.Materials, &d.DisputeNote, &d.DisputedAt)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"disputes": list})
}

// resolveScrap is support deciding a disputed payment. Body: {"received": true, "note": "..."}:
// received completes the pickup; otherwise it is cancelled with the dealer at fault.
func (s *Service) resolveScrap(w http.ResponseWriter, r *http.Request) {
	a := auth.MustPrincipal(r)
	var req struct {
		Received bool   `json:"received"`
		Note     string `json:"note"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if len([]rune(strings.TrimSpace(req.Note))) < 3 {
		httpx.WriteError(w, r, httpx.Unprocessable("note_needed", "Write the decision; both sides will see it."))
		return
	}
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		j, err := loadScrap(r.Context(), tx, r.PathValue("id"), true)
		if err != nil {
			return err
		}
		if j.DisputedAt == nil || j.Status != "started" {
			return httpx.Conflict("not_disputed", "Only a disputed pickup can be decided.")
		}
		if req.Received {
			err = s.completeScrap(r.Context(), tx, j, "admin", a.ID)
		} else {
			_, err = s.Orders.Cancel(r.Context(), tx, j.OrderID, orders.CauseStore, "admin", a.ID, "dealer did not pay: "+req.Note, false)
		}
		if err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "resolve_scrap", Entity: "order",
			EntityID: j.OrderID, Details: map[string]any{"received": req.Received, "note": req.Note}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
