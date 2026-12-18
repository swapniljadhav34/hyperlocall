package bookings

// The business's side of bookings, guarantee claims, prescriptions and support's decisions.

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/health"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/media"
	"hyperlocall/internal/notify"
	"hyperlocall/internal/orders"
	"hyperlocall/internal/perms"
	"hyperlocall/internal/tokens"
)

// partnerRoutes registers the business's and support's endpoints.
func (s *Service) partnerRoutes(mux *http.ServeMux) {
	p := s.Tokens.Require([]string{auth.KindPartner})
	mux.Handle("GET /v1/partner/service-items", p(http.HandlerFunc(s.listItems)))
	mux.Handle("POST /v1/partner/service-items", p(http.HandlerFunc(s.saveItem)))
	mux.Handle("PUT /v1/partner/service-items/{id}", p(http.HandlerFunc(s.saveItem)))
	mux.Handle("GET /v1/partner/bookings", p(http.HandlerFunc(s.listBookings)))
	mux.Handle("GET /v1/partner/bookings/{id}", p(http.HandlerFunc(s.jobDetail)))
	mux.Handle("GET /v1/partner/bookings/{id}/photo", p(http.HandlerFunc(s.partnerJobPhoto)))
	mux.Handle("POST /v1/partner/bookings/{id}/decline", p(http.HandlerFunc(s.decline)))
	mux.Handle("POST /v1/partner/bookings/{id}/accept", p(http.HandlerFunc(s.accept)))
	mux.Handle("POST /v1/partner/bookings/{id}/start", p(http.HandlerFunc(s.start)))
	mux.Handle("POST /v1/partner/bookings/{id}/extras", p(http.HandlerFunc(s.proposeExtra)))
	mux.Handle("POST /v1/partner/bookings/{id}/complete", p(http.HandlerFunc(s.complete)))
	mux.Handle("GET /v1/partner/bookings/{id}/prescription", p(http.HandlerFunc(s.readPrescription)))
	mux.Handle("GET /v1/partner/claims", p(http.HandlerFunc(s.listClaims)))
	mux.Handle("POST /v1/partner/claims/{id}/respond", p(http.HandlerFunc(s.respondClaim)))

	support := perms.AdminRoute(s.Tokens, perms.AdminSupportAct)
	mux.Handle("GET /v1/admin/claims", perms.AdminRoute(s.Tokens, perms.AdminReadOnly)(http.HandlerFunc(s.adminClaims)))
	mux.Handle("POST /v1/admin/claims/{id}/decide", support(http.HandlerFunc(s.decideClaim)))
}

// ---------------------------------------------------------------- the job menu

// listItems shows the business's whole menu (active and switched off).
func (s *Service) listItems(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	if err := perms.RequireStoreRole(p, perms.StoreRoles...); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	rows, err := s.Pool.Query(r.Context(), `SELECT `+itemColumns+` FROM service_items WHERE store_id::text = $1 ORDER BY name`, p.StoreID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, scanItem)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": list})
}

// saveItem adds a job to the menu (POST) or changes one (PUT). Prices need the "change prices"
// power; the category must belong to a booking service.
func (s *Service) saveItem(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var in Item
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var v httpx.Validator
	in.Name = v.Text("name", in.Name, 2, 80)
	in.Description = v.Text("description", in.Description, 0, 500)
	v.Check(in.PricePaise > 0 && in.PricePaise <= 10_000_000, "price_paise", "must be between ₹0.01 and ₹1,00,000")
	v.Check(in.DurationMinutes >= 10 && in.DurationMinutes <= 600, "duration_minutes", "must be 10 to 600 minutes")
	v.Check(in.GuaranteeDays >= 0 && in.GuaranteeDays <= 365, "guarantee_days", "must be 0 to 365")
	v.Check(len(in.SAC) == 0 || (len(in.SAC) >= 4 && len(in.SAC) <= 8 && strings.Trim(in.SAC, "0123456789") == ""), "sac", "4 to 8 digits")
	v.Check(in.GSTRateBP == nil || (*in.GSTRateBP >= 0 && *in.GSTRateBP <= 4000), "gst_rate_bp", "0 to 4000")
	v.Check(in.AtHome || in.AtStore, "at_home", "offer the job at home, at the business, or both")
	if err := v.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	id := r.PathValue("id")
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if err := perms.RequireManage(p); err != nil {
			return err
		}
		if err := perms.Require(r.Context(), tx, p, perms.EditPrices); err != nil {
			return err
		}
		var soldAs string
		err := tx.QueryRow(r.Context(), `SELECT sv.sold_as FROM categories c JOIN services sv ON sv.key = c.service_key WHERE c.id = $1 AND c.is_active`, in.CategoryID).Scan(&soldAs)
		if db.IsNoRows(err) || soldAs != "booking" {
			return httpx.Unprocessable("bad_category", "Choose a category of a home service.")
		}
		if err != nil {
			return err
		}
		if id == "" {
			err = tx.QueryRow(r.Context(), `INSERT INTO service_items (store_id, category_id, name, description, price_paise, duration_minutes, guarantee_days, sac,
				gst_rate_bp, at_home, at_store) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11) RETURNING id::text`,
				p.StoreID, in.CategoryID, in.Name, in.Description, in.PricePaise, in.DurationMinutes, in.GuaranteeDays, in.SAC, in.GSTRateBP, in.AtHome, in.AtStore).Scan(&id)
		} else {
			var tag pgconn.CommandTag
			tag, err = tx.Exec(r.Context(), `UPDATE service_items SET category_id = $3, name = $4, description = $5, price_paise = $6, duration_minutes = $7,
				guarantee_days = $8, sac = $9, gst_rate_bp = $10, at_home = $11, at_store = $12, is_active = $13, updated_at = now()
				WHERE id::text = $1 AND store_id::text = $2`, id, p.StoreID, in.CategoryID, in.Name, in.Description, in.PricePaise, in.DurationMinutes,
				in.GuaranteeDays, in.SAC, in.GSTRateBP, in.AtHome, in.AtStore, in.IsActive)
			if err == nil && tag.RowsAffected() == 0 {
				err = httpx.NotFound("Job not found.")
			}
		}
		if err != nil {
			return err
		}
		// The business serves this service (for its staff's screens and reports).
		if _, err := tx.Exec(r.Context(), `INSERT INTO store_services (store_id, service_key) SELECT $1, service_key FROM categories WHERE id = $2
			ON CONFLICT DO NOTHING`, p.StoreID, in.CategoryID); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "save_service_item", Entity: "service_item",
			EntityID: id, After: map[string]any{"name": in.Name, "price_paise": in.PricePaise}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"id": id})
}

// ---------------------------------------------------------------- doing the job

// job is a booking as the business handles it.
type job struct {
	o              *orders.Order
	ProfessionalID *string
	ProUserID      *string
	StartCode      bool
	SlotStart      time.Time
	SlotEnd        time.Time
}

// lockJob locks a booking of the caller's business. Professionals (role "professional") may act only
// on bookings given to them; owners and managers on all of the business's bookings.
func (s *Service) lockJob(ctx context.Context, tx pgx.Tx, p auth.Principal, orderID string, mineOnly bool) (*job, error) {
	if err := perms.RequireStoreRole(p, perms.RoleOwner, perms.RoleManager, perms.RoleProfessional); err != nil {
		return nil, err
	}
	o, err := s.Orders.Lock(ctx, tx, orderID)
	if err != nil {
		return nil, err
	}
	if o.Kind != orders.KindBooking || o.StoreID != p.StoreID {
		return nil, httpx.NotFound("Booking not found.")
	}
	j := &job{o: o}
	if err := tx.QueryRow(ctx, `SELECT b.professional_id::text, ps.user_id::text, b.start_code_required, b.slot_start, b.slot_end FROM bookings b
		LEFT JOIN partner_staff ps ON ps.id = b.professional_id WHERE b.order_id::text = $1 FOR UPDATE OF b`, o.ID).
		Scan(&j.ProfessionalID, &j.ProUserID, &j.StartCode, &j.SlotStart, &j.SlotEnd); err != nil {
		return nil, err
	}
	if p.Role == perms.RoleProfessional {
		// A professional works on their own bookings, and may take an unassigned one (mineOnly false).
		mine := j.ProUserID != nil && *j.ProUserID == p.ID
		if !mine && (mineOnly || j.ProUserID != nil) {
			return nil, httpx.NotFound("Booking not found.")
		}
	}
	return j, nil
}

// listBookings lists the business's bookings (?status=). A professional sees only their own. The
// address is shown once the booking is confirmed, never with the customer's phone. Each row names
// the service, the first job on it, how many jobs it has, extras still waiting for the customer and
// who does it, so the Pro screen can draw a pass card without opening each booking.
func (s *Service) listBookings(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	if err := perms.RequireStoreRole(p, perms.RoleOwner, perms.RoleManager, perms.RoleProfessional); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	rows, err := s.Pool.Query(r.Context(), `SELECT o.id::text, o.code, o.status, b.slot_start, b.slot_end, b.at_store, o.total_paise, b.professional_id::text,
		CASE WHEN o.status IN ('accepted','started') THEN o.address - 'receiver_phone' ELSE jsonb_build_object('line2', o.address->>'line2', 'city', o.address->>'city') END,
		b.prescription_doc_id IS NOT NULL, o.service_key,
		coalesce((SELECT bi.name FROM booking_items bi WHERE bi.order_id = o.id AND bi.service_item_id IS NOT NULL ORDER BY bi.line_no LIMIT 1), ''),
		(SELECT count(*) FROM booking_items bi WHERE bi.order_id = o.id AND bi.service_item_id IS NOT NULL)::int,
		(SELECT count(*) FROM booking_items bi WHERE bi.order_id = o.id AND bi.status = 'proposed')::int,
		split_part(nullif(ps.name, ''), ' ', 1)
		FROM orders o JOIN bookings b ON b.order_id = o.id LEFT JOIN partner_staff ps ON ps.id = b.professional_id
		WHERE o.store_id::text = $1 AND ($2 = '' OR o.status = $2) AND ($3 <> 'professional' OR ps.user_id::text = $4 OR (o.status = 'placed' AND b.professional_id IS NULL))
		ORDER BY b.slot_start LIMIT 200`, p.StoreID, r.URL.Query().Get("status"), p.Role, p.ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var id, code, status, service, item string
		var start, end time.Time
		var atStore, rx bool
		var total int64
		var items, waiting int
		var pro, proName *string
		var addr json.RawMessage
		err := row.Scan(&id, &code, &status, &start, &end, &atStore, &total, &pro, &addr, &rx, &service, &item, &items, &waiting, &proName)
		return map[string]any{"order_id": id, "code": code, "status": status, "slot_start": start, "slot_end": end, "at_store": atStore,
			"total_paise": total, "professional_id": pro, "professional_first_name": proName, "address": addr, "has_prescription": rx,
			"service_key": service, "item": item, "item_count": items, "extras_waiting": waiting}, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"bookings": list})
}

// jobDetail shows one booking to the business doing it: the lines (extras with the customer's
// answer), when and where (the full address only once confirmed, never the phone), the customer's
// note (a pet's name and size for Pet Care), who does it (and whom the customer preferred), the
// photos taken, the guarantee, the papers and any guarantee claim. A professional sees their own
// bookings and new ones nobody has taken yet.
func (s *Service) jobDetail(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var out map[string]any
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		j, err := s.lockJob(r.Context(), tx, p, r.PathValue("id"), false)
		if err != nil {
			return err
		}
		var code, status, service, method, payStatus, instructions string
		var total int64
		var addr json.RawMessage
		var atStore, rx, startCode bool
		var start, end time.Time
		var pro, proName, preferred, preferredName *string
		var before, after []string
		var guarantee, acceptBy *time.Time
		if err := tx.QueryRow(r.Context(), `SELECT o.code, o.status, o.service_key, o.total_paise, o.payment_method, o.payment_status, o.instructions,
			CASE WHEN o.status IN ('accepted','started') THEN o.address - 'receiver_phone' ELSE jsonb_build_object('line2', o.address->>'line2', 'city', o.address->>'city') END,
			b.at_store, b.slot_start, b.slot_end, b.professional_id::text, split_part(nullif(ps.name, ''), ' ', 1),
			b.preferred_pro_id::text, split_part(nullif(pp.name, ''), ' ', 1), b.before_photo_ids, b.after_photo_ids, b.guarantee_until,
			b.prescription_doc_id IS NOT NULL, b.start_code_required, o.accept_by
			FROM orders o JOIN bookings b ON b.order_id = o.id LEFT JOIN partner_staff ps ON ps.id = b.professional_id
			LEFT JOIN partner_staff pp ON pp.id = b.preferred_pro_id WHERE o.id = $1`, j.o.ID).
			Scan(&code, &status, &service, &total, &method, &payStatus, &instructions, &addr, &atStore, &start, &end, &pro, &proName,
				&preferred, &preferredName, &before, &after, &guarantee, &rx, &startCode, &acceptBy); err != nil {
			return err
		}
		lines, err := linesOf(r.Context(), tx, j.o.ID)
		if err != nil {
			return err
		}
		docs, err := documentsOf(r.Context(), tx, j.o.ID)
		if err != nil {
			return err
		}
		claims, err := claimRowsIn(r.Context(), tx, `c.order_id = $1::uuid`, j.o.ID)
		if err != nil {
			return err
		}
		out = map[string]any{"order_id": j.o.ID, "code": code, "status": status, "service_key": service, "total_paise": total,
			"payment_method": method, "payment_status": payStatus, "instructions": instructions, "address": addr, "at_store": atStore,
			"slot_start": start, "slot_end": end, "professional_id": pro, "professional_first_name": proName, "preferred_pro_id": preferred,
			"preferred_pro_first_name": preferredName, "before_photo_ids": before, "after_photo_ids": after, "guarantee_until": guarantee,
			"has_prescription": rx, "start_code_required": startCode, "accept_by": acceptBy, "lines": lines, "documents": docs, "claims": claims}
		return nil
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"booking": out})
}

// partnerJobPhoto (?photo_id=) lets the business see a photo on one of its bookings: its own before
// and after photos and the customer's guarantee-claim photos (private files, read through the API).
func (s *Service) partnerJobPhoto(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	photo := r.URL.Query().Get("photo_id")
	var allowed []string
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		j, err := s.lockJob(r.Context(), tx, p, r.PathValue("id"), false)
		if err != nil {
			return err
		}
		return tx.QueryRow(r.Context(), `SELECT b.before_photo_ids || b.after_photo_ids ||
			coalesce((SELECT array_agg(x) FROM booking_claims c, unnest(c.photo_ids) x WHERE c.order_id = b.order_id), '{}')
			FROM bookings b WHERE b.order_id = $1`, j.o.ID).Scan(&allowed)
	})
	if err == nil && (s.Media == nil || photo == "" || !slices.Contains(allowed, photo)) {
		err = httpx.NotFound("Photo not found.")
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

// decline is the business turning a booking down, with a reason the customer sees. A new booking may
// be declined by the owner, a manager or a professional who could take it; a confirmed one (a
// professional's time already set aside) only by the owner or a manager. A started job cannot be
// declined. The customer pays nothing: the cause is the business (cancellation rules in orders).
// Body: {"reason":"..."}.
func (s *Service) decline(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Reason string `json:"reason"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	reason := trimText(req.Reason, 200)
	if len([]rune(reason)) < 3 {
		httpx.WriteError(w, r, httpx.Unprocessable("reason_needed", "Say why; the customer will see it."))
		return
	}
	p := auth.MustPrincipal(r)
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		j, err := s.lockJob(r.Context(), tx, p, r.PathValue("id"), false)
		if err != nil {
			return err
		}
		switch {
		case j.o.Status == "placed":
		case j.o.Status == "accepted" && p.Role != perms.RoleProfessional:
		case j.o.Status == "accepted":
			return httpx.Forbidden("Ask the owner or a manager to cancel a confirmed booking.")
		default:
			return httpx.Conflict("bad_status", "A job that has started cannot be turned down.")
		}
		_, err = s.Orders.Cancel(r.Context(), tx, j.o.ID, orders.CauseStore, "partner", p.ID, "declined by the business: "+reason, false)
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// isExclusion reports whether err is the database refusing a professional booked twice at once.
func isExclusion(err error) bool { return db.IsCode(err, "23P01") }

// accept is the business confirming a booking with a professional. Body: {"professional_id":"..."}
// (optional: the customer's preferred professional when free, otherwise the free professional with the
// fewest jobs that day). Owners and managers
// choose anyone; a professional may take a booking only for themselves.
func (s *Service) accept(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ProfessionalID string `json:"professional_id"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	p := auth.MustPrincipal(r)
	var first string
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		j, err := s.lockJob(r.Context(), tx, p, r.PathValue("id"), false)
		if err != nil {
			return err
		}
		if j.o.Status != "placed" {
			return httpx.Conflict("bad_status", "Only a new booking can be confirmed.")
		}
		buffer := s.Settings.Int("bookings.buffer_minutes")
		// A free professional of this business: active, doing jobs, nothing overlapping (with travel).
		var pro string
		err = tx.QueryRow(r.Context(), `SELECT ps.id::text, split_part(ps.name, ' ', 1) FROM partner_staff ps
			WHERE ps.store_id::text = $1 AND ps.is_active AND ps.role = ANY($2)
			  AND ($3 = '' OR ps.id::text = $3) AND ($6 <> 'professional' OR ps.user_id::text = $7)
			  AND NOT EXISTS (SELECT 1 FROM bookings b WHERE b.professional_id = ps.id AND b.active
			      AND b.slot_start < $5::timestamptz + make_interval(mins => $8::int) AND b.slot_end > $4::timestamptz - make_interval(mins => $8::int))
			ORDER BY (ps.id = (SELECT pb.preferred_pro_id FROM bookings pb WHERE pb.order_id::text = $9)) IS TRUE DESC,
				(SELECT count(*) FROM bookings b2 WHERE b2.professional_id = ps.id AND b2.active
			      AND (b2.slot_start AT TIME ZONE 'Asia/Kolkata')::date = ($4::timestamptz AT TIME ZONE 'Asia/Kolkata')::date), ps.created_at
			LIMIT 1`, p.StoreID, workerRoles, req.ProfessionalID, j.SlotStart, j.SlotEnd, p.Role, p.ID, buffer, j.o.ID).Scan(&pro, &first)
		if db.IsNoRows(err) {
			return httpx.Conflict("nobody_free", "No professional is free at this time. Ask the customer to choose another slot.")
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `UPDATE bookings SET professional_id = $2 WHERE order_id::text = $1`, j.o.ID, pro); err != nil {
			if isExclusion(err) {
				return httpx.Conflict("professional_busy", "This professional already has a job at this time.")
			}
			return err
		}
		if err := s.Orders.Move(r.Context(), tx, j.o, "accepted", "partner", p.ID, "professional chosen"); err != nil {
			return err
		}
		// Cut-off, as for goods: the tokens this booking will cost a prepaid business are held now, in
		// the same transaction, and used when the job is completed (settlement); a cancel frees them.
		return tokens.HoldStore(r.Context(), tx, j.o.ID, j.o.StoreID, j.o.StoreDuesPaise, s.Settings.Int("vendor.min_credit_paise"))
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	s.RT.Publish(r.Context(), "order:"+r.PathValue("id"), "booking.confirmed", map[string]any{"professional_first_name": first})
	w.WriteHeader(http.StatusNoContent)
}

// start begins the job at the door: the customer's start code (when the category needs one) and
// photos before the work. Body: {"code":"1234","photo_ids":["..."]}.
func (s *Service) start(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code     string   `json:"code"`
		PhotoIDs []string `json:"photo_ids"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := checkPhotos(req.PhotoIDs, 1, "photos before you start"); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	p := auth.MustPrincipal(r)
	wrong := false
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		j, err := s.lockJob(r.Context(), tx, p, r.PathValue("id"), true)
		if err != nil {
			return err
		}
		if j.o.Status != "accepted" {
			return httpx.Conflict("bad_status", "Confirm the booking first.")
		}
		if err := media.Owned(r.Context(), tx, req.PhotoIDs, p); err != nil {
			return err
		}
		if j.StartCode {
			if err := s.Orders.CheckCode(r.Context(), tx, j.o, "delivery", req.Code); err != nil {
				if orders.IsWrongCode(err) {
					wrong = true
					return nil // commit the counted try
				}
				return err
			}
		}
		if _, err := tx.Exec(r.Context(), `UPDATE bookings SET before_photo_ids = $2, started_at = now() WHERE order_id::text = $1`, j.o.ID, req.PhotoIDs); err != nil {
			return err
		}
		return s.Orders.Move(r.Context(), tx, j.o, "started", "partner", p.ID, "")
	})
	if err == nil && wrong {
		err = httpx.Unauthorized("That code is not right.")
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// proposeExtra asks the customer to approve something more during the job. Body:
// {"name":"Extra switchboard","price_paise":15000,"qty":1}. It counts only once approved.
func (s *Service) proposeExtra(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name       string `json:"name"`
		PricePaise int64  `json:"price_paise"`
		Qty        int    `json:"qty"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if req.Qty == 0 {
		req.Qty = 1
	}
	var v httpx.Validator
	name := v.Text("name", req.Name, 2, 80)
	v.Check(req.PricePaise > 0 && req.PricePaise <= 5_000_000, "price_paise", "must be between ₹0.01 and ₹50,000")
	v.Check(req.Qty >= 1 && req.Qty <= 20, "qty", "1 to 20")
	if err := v.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	p := auth.MustPrincipal(r)
	var lineNo int
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		j, err := s.lockJob(r.Context(), tx, p, r.PathValue("id"), true)
		if err != nil {
			return err
		}
		if j.o.Status != "started" {
			return httpx.Conflict("bad_status", "Extras are proposed during the job.")
		}
		var open int
		if err := tx.QueryRow(r.Context(), `SELECT count(*) FROM booking_items WHERE order_id::text = $1 AND status = 'proposed'`, j.o.ID).Scan(&open); err != nil {
			return err
		}
		if open >= 3 {
			return httpx.Conflict("too_many_waiting", "Wait for the customer to answer the extras already sent.")
		}
		cfg, _, err := s.Pricing.Current(r.Context())
		if err != nil {
			return err
		}
		// An extra is GST'd at the booking rate and earns the commission of the booking's first job.
		if err := tx.QueryRow(r.Context(), `INSERT INTO booking_items (order_id, line_no, name, qty, unit_paise, line_paise, gst_rate_bp, sac, commission_bp, is_extra, status, proposed_by)
			SELECT $1::uuid, max(line_no) + 1, $2, $3, $4, $3::int * $4::bigint, $5, $6,
			  (SELECT commission_bp FROM booking_items WHERE order_id = $1::uuid ORDER BY line_no LIMIT 1), TRUE, 'proposed', $7
			FROM booking_items WHERE order_id = $1::uuid RETURNING line_no`,
			j.o.ID, name, req.Qty, req.PricePaise, cfg.Booking.GSTRateBP, cfg.Booking.SAC, p.ID).Scan(&lineNo); err != nil {
			return err
		}
		// The customer may have the app closed: the note reaches them by push when switched on.
		return s.Notify.Send(r.Context(), tx, j.o.UserID, "customer", notify.Note{Kind: "booking.extra", Title: "Approve an extra?",
			Body: name + " is proposed. It is added only if you approve it.", Data: map[string]string{"order_id": j.o.ID, "screen": "booking"},
			Priority: notify.PriorityHigh, Collapse: "extra:" + j.o.ID})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	s.RT.Publish(r.Context(), "order:"+r.PathValue("id"), "booking.extra", map[string]any{"line_no": lineNo, "name": name, "qty": req.Qty, "unit_paise": req.PricePaise})
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"line_no": lineNo})
}

// complete finishes the job: photos after the work, every extra answered, and the business
// confirming it received the customer's payment (UPI to its own account, or cash). The guarantee
// starts and the business's dues are recorded. Body: {"photo_ids":["..."],"payment_received":true}.
func (s *Service) complete(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PhotoIDs        []string `json:"photo_ids"`
		PaymentReceived bool     `json:"payment_received"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := checkPhotos(req.PhotoIDs, 1, "photos of the finished work"); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if !req.PaymentReceived {
		httpx.WriteError(w, r, httpx.Unprocessable("payment_first", "Take the payment first: the business confirms the money reached it."))
		return
	}
	p := auth.MustPrincipal(r)
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		j, err := s.lockJob(r.Context(), tx, p, r.PathValue("id"), true)
		if err != nil {
			return err
		}
		if j.o.Status != "started" {
			return httpx.Conflict("bad_status", "Start the job first.")
		}
		if err := media.Owned(r.Context(), tx, req.PhotoIDs, p); err != nil {
			return err
		}
		var open, guarantee int
		if err := tx.QueryRow(r.Context(), `SELECT count(*) FILTER (WHERE b.status = 'proposed'), coalesce(max(i.guarantee_days), 0)
			FROM booking_items b LEFT JOIN service_items i ON i.id = b.service_item_id WHERE b.order_id::text = $1`, j.o.ID).Scan(&open, &guarantee); err != nil {
			return err
		}
		if open > 0 {
			return httpx.Conflict("extras_waiting", "Wait for the customer to answer the extras first.")
		}
		// The business itself confirms its own receipt (5.16.1: the store confirming its own UPI receipt).
		if _, err := tx.Exec(r.Context(), `UPDATE orders SET payment_status = 'paid', paid_paise = total_paise, updated_at = now() WHERE id::text = $1`, j.o.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `UPDATE bookings SET after_photo_ids = $2, completed_at = now(),
			guarantee_until = CASE WHEN $3::int > 0 THEN now() + make_interval(days => $3::int) END WHERE order_id::text = $1`,
			j.o.ID, req.PhotoIDs, guarantee); err != nil {
			return err
		}
		if err := s.Orders.Move(r.Context(), tx, j.o, "delivered", "partner", p.ID, "job done, payment received"); err != nil {
			return err
		}
		if s.Orders.OnDelivered != nil {
			return s.Orders.OnDelivered(r.Context(), tx, j.o.ID)
		}
		return nil
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------------------------------------------------------------- prescriptions (health data)

// readPrescription lets the business's owner, manager or the assigned professional read the
// prescription of a booking still open. Every read is recorded in the health-data access log.
func (s *Service) readPrescription(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var content []byte
	var contentType string
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		j, err := s.lockJob(r.Context(), tx, p, r.PathValue("id"), true)
		if err != nil {
			return err
		}
		if !slices.Contains([]string{"placed", "accepted", "started"}, j.o.Status) {
			return httpx.NotFound("No prescription to show.")
		}
		var doc *string
		if err := tx.QueryRow(r.Context(), `SELECT prescription_doc_id::text FROM bookings WHERE order_id::text = $1`, j.o.ID).Scan(&doc); err != nil {
			return err
		}
		if doc == nil {
			return httpx.NotFound("No prescription to show.")
		}
		content, contentType, err = s.Health.Open(r.Context(), tx, *doc, j.o.UserID,
			health.Reader{ActorType: "professional", ActorID: p.ID, Reason: "booking " + j.o.Code, IP: httpx.ClientIP(r, s.TrustProxy)})
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(content)
}

// ---------------------------------------------------------------- guarantee claims

// openClaim is the customer reporting a problem within the guarantee. Body: {"note":"...","photo_ids":[]}.
func (s *Service) openClaim(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Note     string   `json:"note"`
		PhotoIDs []string `json:"photo_ids"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if len(req.PhotoIDs) > 0 {
		if err := checkPhotos(req.PhotoIDs, 0, "photos"); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
	}
	if req.PhotoIDs == nil {
		req.PhotoIDs = []string{}
	}
	note := trimText(req.Note, 1000)
	if len([]rune(note)) < 3 {
		httpx.WriteError(w, r, httpx.Unprocessable("note_needed", "Say what went wrong."))
		return
	}
	userID := auth.MustPrincipal(r).ID
	if err := media.Owned(r.Context(), s.Pool, req.PhotoIDs, auth.MustPrincipal(r)); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var id string
	err := s.Pool.QueryRow(r.Context(), `INSERT INTO booking_claims (order_id, user_id, store_id, note, photo_ids)
		SELECT o.id, o.user_id, o.store_id, $3, $4 FROM orders o JOIN bookings b ON b.order_id = o.id
		WHERE o.id::text = $1 AND o.user_id::text = $2 AND o.status IN ('delivered','rated','settled') AND b.guarantee_until > now()
		RETURNING id::text`, r.PathValue("id"), userID, note, req.PhotoIDs).Scan(&id)
	if db.IsNoRows(err) {
		httpx.WriteError(w, r, httpx.Unprocessable("no_guarantee", "This booking has no guarantee running."))
		return
	}
	if db.IsUniqueViolation(err, "") {
		httpx.WriteError(w, r, httpx.Conflict("claim_open", "A claim is already open for this booking."))
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"claim_id": id})
}

// claimRows lists claims matching where (one parameter).
func (s *Service) claimRows(ctx context.Context, where string, arg any) ([]map[string]any, error) {
	return claimRowsIn(ctx, s.Pool, where, arg)
}

// claimRowsIn lists claims matching where (one parameter), read through q.
func claimRowsIn(ctx context.Context, q db.Querier, where string, arg any) ([]map[string]any, error) {
	rows, err := q.Query(ctx, `SELECT c.id::text, c.order_id::text, o.code, c.status, c.note, c.photo_ids, c.revisit_at, c.response_note, c.created_at
		FROM booking_claims c JOIN orders o ON o.id = c.order_id WHERE `+where+` ORDER BY c.created_at DESC LIMIT 200`, arg)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var id, order, code, status, note, response string
		var photos []string
		var revisit *time.Time
		var at time.Time
		err := row.Scan(&id, &order, &code, &status, &note, &photos, &revisit, &response, &at)
		return map[string]any{"id": id, "order_id": order, "code": code, "status": status, "note": note, "photo_ids": photos, "revisit_at": revisit,
			"response_note": response, "created_at": at}, err
	})
}

// listClaims lists the business's claims (owner and manager).
func (s *Service) listClaims(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	if err := perms.RequireManage(p); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := s.claimRows(r.Context(), `c.store_id::text = $1`, p.StoreID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"claims": list})
}

// respondClaim is the business answering a claim. Body: {"action":"revisit","revisit_at":"...","note":"..."}
// (revisit, resolve or reject; a rejection needs a reason).
func (s *Service) respondClaim(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Action    string     `json:"action"`
		RevisitAt *time.Time `json:"revisit_at"`
		Note      string     `json:"note"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	p := auth.MustPrincipal(r)
	if err := perms.RequireManage(p); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	next := map[string]string{"revisit": "revisit", "resolve": "resolved", "reject": "rejected"}[req.Action]
	switch {
	case next == "":
		httpx.WriteError(w, r, httpx.Unprocessable("bad_action", "Choose revisit, resolve or reject."))
		return
	case next == "revisit" && (req.RevisitAt == nil || req.RevisitAt.Before(time.Now())):
		httpx.WriteError(w, r, httpx.Unprocessable("revisit_time", "Give the time of the revisit."))
		return
	case next == "rejected" && len([]rune(strings.TrimSpace(req.Note))) < 3:
		httpx.WriteError(w, r, httpx.Unprocessable("reason_needed", "Say why; the customer will see it."))
		return
	}
	tag, err := s.Pool.Exec(r.Context(), `UPDATE booking_claims SET status = $3, revisit_at = $4, response_note = $5, decided_by = $6, updated_at = now()
		WHERE id::text = $1 AND store_id::text = $2 AND status IN ('open','revisit')`, r.PathValue("id"), p.StoreID, next, req.RevisitAt, trimText(req.Note, 500), "user:"+p.ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.WriteError(w, r, httpx.NotFound("No open claim found."))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// escalateClaim is the customer taking a claim the business rejected (or did not fix) to support.
func (s *Service) escalateClaim(w http.ResponseWriter, r *http.Request) {
	tag, err := s.Pool.Exec(r.Context(), `UPDATE booking_claims SET status = 'escalated', updated_at = now()
		WHERE id::text = $1 AND user_id::text = $2 AND status IN ('open','revisit','rejected')`, r.PathValue("id"), auth.MustPrincipal(r).ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.WriteError(w, r, httpx.NotFound("No claim to take to support."))
		return
	}
	s.RT.Publish(r.Context(), "admin:live", "claim.escalated", map[string]any{"claim_id": r.PathValue("id")})
	w.WriteHeader(http.StatusNoContent)
}

// adminClaims lists escalated (or, with ?status=, other) claims for support.
func (s *Service) adminClaims(w http.ResponseWriter, r *http.Request) {
	status := r.URL.Query().Get("status")
	if !slices.Contains([]string{"open", "revisit", "resolved", "rejected", "closed"}, status) {
		status = "escalated"
	}
	list, err := s.claimRows(r.Context(), `c.status = $1`, status)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"claims": list})
}

// decideClaim is support's written decision on an escalated claim (refunds, if any, go through
// support's cancellation and refund tools). Body: {"note":"..."}.
func (s *Service) decideClaim(w http.ResponseWriter, r *http.Request) {
	a := auth.MustPrincipal(r)
	var req struct {
		Note string `json:"note"`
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
		tag, err := tx.Exec(r.Context(), `UPDATE booking_claims SET status = 'closed', response_note = $2, decided_by = $3, updated_at = now()
			WHERE id::text = $1 AND status = 'escalated'`, r.PathValue("id"), trimText(req.Note, 500), "admin:"+a.ID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return httpx.NotFound("No escalated claim found.")
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "decide_claim", Entity: "booking_claim",
			EntityID: r.PathValue("id"), Details: map[string]any{"note": req.Note}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
