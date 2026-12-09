// Package subscriptions is morning deliveries of everyday items (milk, bread, eggs; MASTER_PROMPT
// 5.3): daily, every other day, or on chosen weekdays.
//
//   - Changes respect the cut-off (22:00 by default): a pause, vacation, quantity change or
//     cancellation made before it applies from tomorrow, made after it from the day after.
//   - At the build time (22:05) each due subscription becomes a normal goods order for the next
//     morning's window (05:30–07:30), priced by the server and with its stock held. The customer pays
//     per delivery, at the door (cash or UPI to the store).
//   - At the pick-list time (04:30) the store's orders are accepted (the store agreed when it offered
//     the item on subscription) and the store gets its pick list; dispatch then finds pilots.
//   - Cancelling is as easy as subscribing: one tap, no questions.
//
// All times are settings, in India time.
package subscriptions

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/jobs"
	"hyperlocall/internal/notify"
	"hyperlocall/internal/orders"
	"hyperlocall/internal/perms"
	"hyperlocall/internal/pricing"
	"hyperlocall/internal/realtime"
	"hyperlocall/internal/settings"
	"hyperlocall/internal/users"
)

// init registers the subscription settings (minutes after midnight, India time).
func init() {
	g := "Subscriptions"
	n := func(key, def string, label string) settings.Def {
		return settings.Def{Key: key, Group: g, Kind: settings.KindNumber, Unit: "minutes after midnight", Default: def, Min: 0, Max: 1439, Label: label,
			Help: "India time. For example 1320 = 22:00, 330 = 05:30."}
	}
	settings.Register(
		n("subscriptions.cutoff_minute", "1320", "Cut-off for tomorrow's changes"),
		n("subscriptions.build_minute", "1325", "Next day's orders are made at"),
		n("subscriptions.picklist_minute", "270", "Stores get their pick lists at"),
		n("subscriptions.window_start_minute", "330", "Morning delivery window starts"),
		n("subscriptions.window_end_minute", "450", "Morning delivery window ends"),
	)
}

// init adds subscriptions to the customer's data download (DPDP).
func init() {
	users.RegisterExporter("subscriptions", func(ctx context.Context, q db.Querier, userID string) (any, error) {
		rows, err := q.Query(ctx, `SELECT `+subColumns+subJoins+` WHERE sb.user_id::text = $1 ORDER BY sb.created_at`, userID)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, scanSub)
	})
}

// india is India Standard Time.
var india = pricing.IST

// Service holds what subscriptions need.
type Service struct {
	// Pool is the database.
	Pool *pgxpool.Pool
	// Settings holds the subscription times.
	Settings *settings.Store
	// Orders places and accepts the daily orders.
	Orders *orders.Service
	// Tokens checks sign-in.
	Tokens *auth.Tokens
	// RT sends live updates (pick lists to stores).
	RT realtime.Publisher
	// Notify tells customers when a day could not be ordered.
	Notify *notify.Engine
	// TrustProxy makes ClientIP read X-Forwarded-For (behind Caddy only).
	TrustProxy bool
}

// Routes registers the subscription endpoints.
func (s *Service) Routes(mux *http.ServeMux) {
	c := s.Tokens.Require([]string{auth.KindCustomer})
	mux.Handle("GET /v1/subscriptions", c(http.HandlerFunc(s.list)))
	mux.Handle("POST /v1/subscriptions", c(http.HandlerFunc(s.create)))
	mux.Handle("PATCH /v1/subscriptions/{id}", c(http.HandlerFunc(s.changeQty)))
	mux.Handle("POST /v1/subscriptions/{id}/{action}", c(http.HandlerFunc(s.change)))
	mux.Handle("GET /v1/subscriptions/{id}/runs", c(http.HandlerFunc(s.runs)))
	mux.Handle("POST /v1/subscription-vacations", c(http.HandlerFunc(s.addVacation)))
	mux.Handle("DELETE /v1/subscription-vacations/{id}", c(http.HandlerFunc(s.removeVacation)))

	p := s.Tokens.Require([]string{auth.KindPartner})
	mux.Handle("PUT /v1/partner/offers/{id}/subscribable", p(http.HandlerFunc(s.setSubscribable)))
	mux.Handle("GET /v1/partner/subscriptions/picklist", p(http.HandlerFunc(s.picklist)))
}

// RegisterJobs adds the nightly build and the morning pick list (both check the clock and are safe
// to run any number of times).
func (s *Service) RegisterJobs(w *jobs.Worker) []jobs.Periodic {
	w.Handle("subscriptions.build", func(ctx context.Context, _ json.RawMessage) error {
		_, err := s.BuildDue(ctx, s.Orders.Clock())
		return err
	})
	w.Handle("subscriptions.picklist", func(ctx context.Context, _ json.RawMessage) error {
		_, err := s.PickListDue(ctx, s.Orders.Clock())
		return err
	})
	return []jobs.Periodic{{Kind: "subscriptions.build", Every: 5 * time.Minute}, {Kind: "subscriptions.picklist", Every: 5 * time.Minute}}
}

// ---------------------------------------------------------------- dates and the cut-off

// dayOf is the India date of t, at midnight India time.
func dayOf(t time.Time) time.Time {
	l := t.In(india)
	return time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, india)
}

// minuteOf is t's minutes after midnight, India time.
func minuteOf(t time.Time) int {
	l := t.In(india)
	return l.Hour()*60 + l.Minute()
}

// firstChangeableDay is the first delivery day a change made at now can affect: tomorrow before the
// cut-off, the day after once it has passed.
func (s *Service) firstChangeableDay(now time.Time) time.Time {
	days := 1
	if minuteOf(now) >= int(s.Settings.Int("subscriptions.cutoff_minute")) {
		days = 2
	}
	return dayOf(now).AddDate(0, 0, days)
}

// window returns the delivery window of a day.
func (s *Service) window(day time.Time) (time.Time, time.Time) {
	return day.Add(time.Duration(s.Settings.Int("subscriptions.window_start_minute")) * time.Minute),
		day.Add(time.Duration(s.Settings.Int("subscriptions.window_end_minute")) * time.Minute)
}

// parseDay reads a YYYY-MM-DD date (India time).
func parseDay(text string) (time.Time, error) {
	d, err := time.ParseInLocation("2006-01-02", text, india)
	if err != nil {
		return d, httpx.Unprocessable("bad_date", "Give dates as YYYY-MM-DD.")
	}
	return d, nil
}

// ---------------------------------------------------------------- the customer's subscriptions

// Sub is one subscription as the app shows it.
type Sub struct {
	ID            string  `json:"id"`
	StoreID       string  `json:"store_id"`
	StoreName     string  `json:"store_name"`
	OfferID       string  `json:"offer_id"`
	ItemName      string  `json:"item_name"`
	AddressID     string  `json:"address_id"`
	Qty           int     `json:"qty"`
	Frequency     string  `json:"frequency"`
	Weekdays      []int16 `json:"weekdays"`
	StartDate     string  `json:"start_date"`
	PaymentMethod string  `json:"payment_method"`
	Status        string  `json:"status"`
	PausedFrom    *string `json:"paused_from,omitempty"`
	ResumeOn      *string `json:"resume_on,omitempty"`
	CancelledFrom *string `json:"cancelled_from,omitempty"`
	NextQty       *int    `json:"next_qty,omitempty"`
	NextQtyFrom   *string `json:"next_qty_from,omitempty"`
}

// subColumns are the columns read into Sub (with stores st and products p joined).
const subColumns = `sb.id::text, sb.store_id::text, st.name, sb.offer_id::text, p.name, sb.address_id::text, sb.qty, sb.frequency, sb.weekdays,
	to_char(sb.start_date, 'YYYY-MM-DD'), sb.payment_method, sb.status, to_char(sb.paused_from, 'YYYY-MM-DD'), to_char(sb.resume_on, 'YYYY-MM-DD'),
	to_char(sb.cancelled_from, 'YYYY-MM-DD'), sb.next_qty, to_char(sb.next_qty_from, 'YYYY-MM-DD')`

// subJoins join a subscription to its store and product.
const subJoins = ` FROM subscriptions sb JOIN stores st ON st.id = sb.store_id JOIN offers o ON o.id = sb.offer_id JOIN products p ON p.id = o.product_id`

// scanSub reads one Sub.
func scanSub(row pgx.CollectableRow) (Sub, error) {
	var x Sub
	return x, row.Scan(&x.ID, &x.StoreID, &x.StoreName, &x.OfferID, &x.ItemName, &x.AddressID, &x.Qty, &x.Frequency, &x.Weekdays, &x.StartDate,
		&x.PaymentMethod, &x.Status, &x.PausedFrom, &x.ResumeOn, &x.CancelledFrom, &x.NextQty, &x.NextQtyFrom)
}

// list shows the customer's subscriptions and vacations.
func (s *Service) list(w http.ResponseWriter, r *http.Request) {
	userID := auth.MustPrincipal(r).ID
	rows, err := s.Pool.Query(r.Context(), `SELECT `+subColumns+subJoins+` WHERE sb.user_id::text = $1 ORDER BY sb.created_at DESC LIMIT 50`, userID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, scanSub)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	vrows, err := s.Pool.Query(r.Context(), `SELECT id, to_char(from_date, 'YYYY-MM-DD'), to_char(to_date, 'YYYY-MM-DD') FROM subscription_vacations
		WHERE user_id::text = $1 AND to_date >= current_date ORDER BY from_date`, userID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	vacations, err := pgx.CollectRows(vrows, func(row pgx.CollectableRow) (map[string]any, error) {
		var id int64
		var from, to string
		err := row.Scan(&id, &from, &to)
		return map[string]any{"id": id, "from": from, "to": to}, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"subscriptions": list, "vacations": vacations,
		"changes_apply_from": s.firstChangeableDay(s.Orders.Clock()).Format("2006-01-02")})
}

// CreateRequest is a new subscription.
type CreateRequest struct {
	OfferID       string  `json:"offer_id"`
	AddressID     string  `json:"address_id"`
	Qty           int     `json:"qty"`
	Frequency     string  `json:"frequency"` // daily, alternate, weekly
	Weekdays      []int16 `json:"weekdays"`  // weekly: 0 = Sunday ... 6 = Saturday
	StartDate     string  `json:"start_date"`
	PaymentMethod string  `json:"payment_method"` // cash or upi_at_door
}

// create subscribes the customer to an item the store offers on subscription. The answer carries a
// sample bill for one delivery, so the customer knows each morning's cost (no hidden charges).
func (s *Service) create(w http.ResponseWriter, r *http.Request) {
	userID := auth.MustPrincipal(r).ID
	var req CreateRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	start, err := parseDay(req.StartDate)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	now := s.Orders.Clock()
	var v httpx.Validator
	v.Check(req.Qty >= 1 && req.Qty <= 20, "qty", "1 to 20")
	v.Check(slices.Contains([]string{"daily", "alternate", "weekly"}, req.Frequency), "frequency", "daily, alternate or weekly")
	v.Check(req.Frequency != "weekly" || (len(req.Weekdays) >= 1 && len(req.Weekdays) <= 7), "weekdays", "choose the days for a weekly subscription")
	for _, d := range req.Weekdays {
		v.Check(d >= 0 && d <= 6, "weekdays", "0 (Sunday) to 6 (Saturday)")
	}
	v.Check(req.PaymentMethod == pricing.PayCash || req.PaymentMethod == pricing.PayUPIAtDoor, "payment_method", "cash or upi_at_door (paid at each delivery)")
	v.Check(!start.Before(s.firstChangeableDay(now)) && start.Before(dayOf(now).AddDate(0, 3, 0)), "start_date",
		"from "+s.firstChangeableDay(now).Format("2 Jan")+", within 3 months")
	if err := v.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if req.Frequency != "weekly" {
		req.Weekdays = []int16{}
	}
	var id, storeID string
	var sample *orders.Built
	err = db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		var subscribable, highValue bool
		err := tx.QueryRow(r.Context(), `SELECT o.store_id::text, o.subscribable AND o.is_active AND p.status = 'approved', p.is_high_value
			FROM offers o JOIN products p ON p.id = o.product_id WHERE o.id::text = $1`, req.OfferID).Scan(&storeID, &subscribable, &highValue)
		if db.IsNoRows(err) || (err == nil && (!subscribable || highValue)) {
			return httpx.Unprocessable("not_subscribable", "This item is not offered on subscription.")
		}
		if err != nil {
			return err
		}
		// A sample bill for one morning: the address, store, stock and payment method are all checked.
		ws, we := s.window(start)
		sample, err = s.Orders.Quote(r.Context(), tx, userID, orders.QuoteRequest{StoreID: storeID, AddressID: req.AddressID,
			Items: []orders.LineIn{{OfferID: req.OfferID, Qty: req.Qty, SubstitutionPref: "none"}}, Tier: pricing.TierScheduled,
			ScheduledStart: &ws, ScheduledEnd: &we, PaymentMethod: req.PaymentMethod})
		if err != nil {
			return err
		}
		err = tx.QueryRow(r.Context(), `INSERT INTO subscriptions (user_id, store_id, offer_id, address_id, qty, frequency, weekdays, start_date, payment_method)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING id::text`,
			userID, storeID, req.OfferID, req.AddressID, req.Qty, req.Frequency, req.Weekdays, start, req.PaymentMethod).Scan(&id)
		if db.IsUniqueViolation(err, "") {
			return httpx.Conflict("already_subscribed", "You already have this item on subscription to this address.")
		}
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"id": id, "sample_bill": sample.Quote,
		"note": "Each delivery is billed like this (prices may change; you see the bill on each order)."})
}

// lockSub locks one of the customer's live subscriptions.
func lockSub(ctx context.Context, tx pgx.Tx, userID, id string) (Sub, error) {
	rows, err := tx.Query(ctx, `SELECT `+subColumns+subJoins+` WHERE sb.id::text = $1 AND sb.user_id::text = $2 AND sb.status = 'active' FOR UPDATE OF sb`, id, userID)
	if err != nil {
		return Sub{}, err
	}
	x, err := pgx.CollectExactlyOneRow(rows, scanSub)
	if db.IsNoRows(err) {
		return x, httpx.NotFound("Subscription not found.")
	}
	return x, err
}

// change pauses, resumes or cancels a subscription (POST .../pause|resume|cancel). Each applies from
// the first day the cut-off still allows.
func (s *Service) change(w http.ResponseWriter, r *http.Request) {
	userID := auth.MustPrincipal(r).ID
	action := r.PathValue("action")
	from := s.firstChangeableDay(s.Orders.Clock())
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		x, err := lockSub(r.Context(), tx, userID, r.PathValue("id"))
		if err != nil {
			return err
		}
		switch action {
		case "pause":
			_, err = tx.Exec(r.Context(), `UPDATE subscriptions SET paused_from = $2, resume_on = NULL, updated_at = now() WHERE id::text = $1`, x.ID, from)
		case "resume":
			// A pause that has not begun is simply removed; a running one ends from the first day allowed.
			_, err = tx.Exec(r.Context(), `UPDATE subscriptions SET
				paused_from = CASE WHEN paused_from IS NULL OR paused_from >= $2 THEN NULL ELSE paused_from END,
				resume_on = CASE WHEN paused_from IS NULL OR paused_from >= $2 THEN NULL ELSE $2 END, updated_at = now() WHERE id::text = $1`, x.ID, from)
		case "cancel":
			// Before the cut-off nothing more is delivered; after it, tomorrow's delivery still comes.
			now := s.Orders.Clock()
			endsNow := !from.After(dayOf(now).AddDate(0, 0, 1)) // nothing more is due
			_, err = tx.Exec(r.Context(), `UPDATE subscriptions SET cancelled_from = $2,
				status = CASE WHEN $3 THEN 'cancelled' ELSE status END, updated_at = now() WHERE id::text = $1`, x.ID, from, endsNow)
		default:
			return httpx.NotFound("No such change.")
		}
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"applies_from": from.Format("2006-01-02")})
}

// changeQty changes how many come each time, from the first day the cut-off allows. Body: {"qty": 2}.
func (s *Service) changeQty(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Qty int `json:"qty"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if req.Qty < 1 || req.Qty > 20 {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_qty", "1 to 20."))
		return
	}
	userID := auth.MustPrincipal(r).ID
	from := s.firstChangeableDay(s.Orders.Clock())
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		x, err := lockSub(r.Context(), tx, userID, r.PathValue("id"))
		if err != nil {
			return err
		}
		_, err = tx.Exec(r.Context(), `UPDATE subscriptions SET next_qty = $2, next_qty_from = $3, updated_at = now() WHERE id::text = $1`, x.ID, req.Qty, from)
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"applies_from": from.Format("2006-01-02")})
}

// addVacation stops all of the customer's subscriptions for some days. Body: {"from":"2026-12-01","to":"2026-12-05"}.
func (s *Service) addVacation(w http.ResponseWriter, r *http.Request) {
	var req struct {
		From string `json:"from"`
		To   string `json:"to"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	from, err := parseDay(req.From)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	to, err := parseDay(req.To)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	first := s.firstChangeableDay(s.Orders.Clock())
	if from.Before(first) || to.Before(from) || to.After(from.AddDate(0, 0, 90)) {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_vacation", "A vacation starts from "+first.Format("2 Jan")+" and lasts up to 90 days."))
		return
	}
	var id int64
	if err := s.Pool.QueryRow(r.Context(), `INSERT INTO subscription_vacations (user_id, from_date, to_date) VALUES ($1, $2, $3) RETURNING id`,
		auth.MustPrincipal(r).ID, from, to).Scan(&id); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"id": id})
}

// removeVacation ends a vacation early. Days already inside the cut-off stay as they were.
func (s *Service) removeVacation(w http.ResponseWriter, r *http.Request) {
	first := s.firstChangeableDay(s.Orders.Clock())
	// A vacation that has begun is shortened to end the day before the first changeable day.
	tag, err := s.Pool.Exec(r.Context(), `WITH v AS (SELECT id, from_date FROM subscription_vacations WHERE id::text = $1 AND user_id::text = $2 AND to_date >= $3)
		UPDATE subscription_vacations sv SET to_date = $3::date - 1 FROM v WHERE sv.id = v.id AND v.from_date < $3`, r.PathValue("id"), auth.MustPrincipal(r).ID, first)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		if _, err := s.Pool.Exec(r.Context(), `DELETE FROM subscription_vacations WHERE id::text = $1 AND user_id::text = $2 AND from_date >= $3`,
			r.PathValue("id"), auth.MustPrincipal(r).ID, first); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// runs lists a subscription's recent days: the order made, or why it was skipped.
func (s *Service) runs(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Pool.Query(r.Context(), `SELECT to_char(sr.run_date, 'YYYY-MM-DD'), sr.status, sr.order_id::text, sr.reason FROM subscription_runs sr
		JOIN subscriptions sb ON sb.id = sr.subscription_id WHERE sb.id::text = $1 AND sb.user_id::text = $2 ORDER BY sr.run_date DESC LIMIT 60`,
		r.PathValue("id"), auth.MustPrincipal(r).ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var day, status, reason string
		var order *string
		err := row.Scan(&day, &status, &order, &reason)
		return map[string]any{"date": day, "status": status, "order_id": order, "reason": reason}, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"runs": list})
}

// ---------------------------------------------------------------- building the next day

// dueSQL finds the subscriptions due on day $1 that have no run yet.
const dueSQL = `SELECT sb.id::text, sb.user_id::text, sb.store_id::text, sb.offer_id::text, sb.address_id::text, sb.payment_method,
	CASE WHEN sb.next_qty_from IS NOT NULL AND sb.next_qty_from <= $1 THEN sb.next_qty ELSE sb.qty END
	FROM subscriptions sb
	WHERE sb.status = 'active' AND sb.start_date <= $1 AND (sb.cancelled_from IS NULL OR $1 < sb.cancelled_from)
	  AND NOT (sb.paused_from IS NOT NULL AND sb.paused_from <= $1 AND (sb.resume_on IS NULL OR $1 < sb.resume_on))
	  AND (sb.frequency = 'daily'
	       OR (sb.frequency = 'alternate' AND ($1::date - sb.start_date) % 2 = 0)
	       OR (sb.frequency = 'weekly' AND extract(dow FROM $1::date)::smallint = ANY(sb.weekdays)))
	  AND NOT EXISTS (SELECT 1 FROM subscription_vacations v WHERE v.user_id = sb.user_id AND $1 BETWEEN v.from_date AND v.to_date)
	  AND NOT EXISTS (SELECT 1 FROM subscription_runs r WHERE r.subscription_id = sb.id AND r.run_date = $1)
	ORDER BY sb.store_id LIMIT 500`

// BuildDue makes tomorrow's orders once the build time has passed (safe to run again: each
// subscription gets one run per day). It returns how many orders were placed.
func (s *Service) BuildDue(ctx context.Context, now time.Time) (int, error) {
	if minuteOf(now) < int(s.Settings.Int("subscriptions.build_minute")) {
		return 0, nil
	}
	return s.Build(ctx, dayOf(now).AddDate(0, 0, 1), now)
}

// Build makes the orders of one delivery day.
func (s *Service) Build(ctx context.Context, day, now time.Time) (int, error) {
	// Ended subscriptions stop being active, so the customer can subscribe again.
	if _, err := s.Pool.Exec(ctx, `UPDATE subscriptions SET status = 'cancelled', updated_at = now() WHERE status = 'active' AND cancelled_from <= $1`, day); err != nil {
		return 0, err
	}
	placed := 0
	for {
		rows, err := s.Pool.Query(ctx, dueSQL, day)
		if err != nil {
			return placed, err
		}
		type due struct {
			id, user, store, offer, address, method string
			qty                                     int
		}
		list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (due, error) {
			var d due
			return d, row.Scan(&d.id, &d.user, &d.store, &d.offer, &d.address, &d.method, &d.qty)
		})
		if err != nil || len(list) == 0 {
			return placed, err
		}
		for _, d := range list {
			ok, err := s.buildOne(ctx, day, now, d.id, d.user, d.store, d.offer, d.address, d.method, d.qty)
			if err != nil {
				return placed, err
			}
			if ok {
				placed++
			}
		}
	}
}

// buildOne makes one subscription's order for a day. A day that cannot be ordered (no stock, store
// not taking orders, payment at the door blocked) is recorded as failed with the reason, which the
// customer sees; it never blocks the others.
func (s *Service) buildOne(ctx context.Context, day, now time.Time, subID, userID, storeID, offerID, addressID, method string, qty int) (bool, error) {
	ws, we := s.window(day)
	acceptBy := day.Add(time.Duration(s.Settings.Int("subscriptions.window_start_minute")) * time.Minute)
	placed := false
	err := db.WithTx(ctx, s.Pool, func(tx pgx.Tx) error {
		var runID string
		err := tx.QueryRow(ctx, `INSERT INTO subscription_runs (subscription_id, run_date, status, reason) VALUES ($1, $2, 'failed', 'building')
			ON CONFLICT (subscription_id, run_date) DO NOTHING RETURNING id::text`, subID, day).Scan(&runID)
		if db.IsNoRows(err) {
			return nil // another worker made it
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE subscriptions SET qty = next_qty, next_qty = NULL, next_qty_from = NULL
			WHERE id::text = $1 AND next_qty_from IS NOT NULL AND next_qty_from <= $2`, subID, day); err != nil {
			return err
		}
		// The order is tried inside a savepoint: if it cannot be placed, the run still records why.
		inner, err := tx.Begin(ctx)
		if err != nil {
			return err
		}
		out, err := s.Orders.SubscriptionOrder(ctx, inner, userID, orders.PlaceRequest{
			QuoteRequest: orders.QuoteRequest{StoreID: storeID, AddressID: addressID, Items: []orders.LineIn{{OfferID: offerID, Qty: qty, SubstitutionPref: "none"}},
				Tier: pricing.TierScheduled, ScheduledStart: &ws, ScheduledEnd: &we, PaymentMethod: method},
			ClientOrderID: "sub-" + strings.ReplaceAll(runID, "-", ""),
		}, runID, acceptBy, we)
		if err != nil {
			_ = inner.Rollback(ctx)
			reason := "This day could not be ordered."
			var he *httpx.Error
			if asHTTP(err, &he) {
				reason = he.Message
			} else {
				slog.WarnContext(ctx, "subscription run failed", "subscription", subID, "err", err)
			}
			if _, err := tx.Exec(ctx, `UPDATE subscription_runs SET reason = $2 WHERE id::text = $1`, runID, truncate(reason, 200)); err != nil {
				return err
			}
			return s.Notify.Send(ctx, tx, userID, "customer", notify.Note{Kind: "subscription.skipped", Title: "Tomorrow's delivery could not be ordered",
				Body: truncate(reason, 200), Data: map[string]string{"subscription_id": subID, "screen": "subscriptions"}, Collapse: "subscription:" + subID})
		}
		if err := inner.Commit(ctx); err != nil {
			return err
		}
		placed = true
		_, err = tx.Exec(ctx, `UPDATE subscription_runs SET status = 'placed', order_id = $2, reason = '' WHERE id::text = $1`, runID, out.OrderID)
		return err
	})
	return placed, err
}

// asHTTP reports whether err is (or wraps) an *httpx.Error, the kind with a message for people.
func asHTTP(err error, target **httpx.Error) bool {
	for err != nil {
		if he, ok := err.(*httpx.Error); ok {
			*target = he
			return true
		}
		u, ok := err.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		err = u.Unwrap()
	}
	return false
}

// truncate shortens text to at most n characters.
func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		r = r[:n]
	}
	return string(r)
}

// ---------------------------------------------------------------- the store's morning

// PickListDue accepts today's subscription orders once the pick-list time has passed and tells each
// store its list is ready. Safe to run again. It returns how many orders were accepted.
func (s *Service) PickListDue(ctx context.Context, now time.Time) (int, error) {
	m := minuteOf(now)
	if m < int(s.Settings.Int("subscriptions.picklist_minute")) || m >= int(s.Settings.Int("subscriptions.window_end_minute")) {
		return 0, nil
	}
	return s.PickList(ctx, dayOf(now))
}

// PickList accepts the placed subscription orders of one delivery day.
func (s *Service) PickList(ctx context.Context, day time.Time) (int, error) {
	ws, we := s.window(day)
	rows, err := s.Pool.Query(ctx, `SELECT id::text, store_id::text FROM orders WHERE subscription_run_id IS NOT NULL AND status = 'placed'
		AND window_start >= $1 AND window_start < $2 ORDER BY store_id LIMIT 2000`, ws, we)
	if err != nil {
		return 0, err
	}
	type due struct{ order, store string }
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (due, error) {
		var d due
		return d, row.Scan(&d.order, &d.store)
	})
	if err != nil {
		return 0, err
	}
	accepted := 0
	stores := map[string]int{}
	for _, d := range list {
		err := db.WithTx(ctx, s.Pool, func(tx pgx.Tx) error {
			ok, err := s.Orders.AcceptSubscriptionOrder(ctx, tx, d.order)
			if ok {
				accepted++
				stores[d.store]++
			}
			return err
		})
		if err != nil {
			slog.WarnContext(ctx, "subscription order not accepted", "order", d.order, "err", err)
		}
	}
	for store, n := range stores {
		s.RT.Publish(ctx, "store:"+store, "subscriptions.picklist", map[string]any{"date": day.Format("2006-01-02"), "orders": n})
	}
	return accepted, nil
}

// picklist shows the store what to pack for a morning (?date=YYYY-MM-DD, default today): totals per
// item and the orders. Any store role.
func (s *Service) picklist(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	if err := perms.RequireStoreRole(p, perms.StoreRoles...); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	day := dayOf(s.Orders.Clock())
	if text := r.URL.Query().Get("date"); text != "" {
		d, err := parseDay(text)
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		day = d
	}
	ws, we := s.window(day)
	rows, err := s.Pool.Query(r.Context(), `SELECT i.name, i.unit_label, sum(i.qty)::int, count(DISTINCT o.id)::int FROM orders o JOIN order_items i ON i.order_id = o.id
		WHERE o.store_id::text = $1 AND o.subscription_run_id IS NOT NULL AND o.status NOT IN ('cancelled') AND o.window_start >= $2 AND o.window_start < $3
		  AND i.status IN ('ok','substituted') GROUP BY i.name, i.unit_label ORDER BY i.name`, p.StoreID, ws, we)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	totals, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var name, unit string
		var qty, n int
		err := row.Scan(&name, &unit, &qty, &n)
		return map[string]any{"name": name, "unit": unit, "qty": qty, "orders": n}, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	orows, err := s.Pool.Query(r.Context(), `SELECT o.id::text, o.code, o.status, coalesce(nullif(o.address->>'line2', ''), o.address->>'city') FROM orders o
		WHERE o.store_id::text = $1 AND o.subscription_run_id IS NOT NULL AND o.status NOT IN ('cancelled') AND o.window_start >= $2 AND o.window_start < $3
		ORDER BY o.code`, p.StoreID, ws, we)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(orows, func(row pgx.CollectableRow) (map[string]any, error) {
		var id, code, status, area string
		err := row.Scan(&id, &code, &status, &area)
		return map[string]any{"order_id": id, "code": code, "status": status, "area": area}, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"date": day.Format("2006-01-02"), "window_start": ws, "window_end": we, "totals": totals, "orders": list})
}

// setSubscribable lets the store offer (or stop offering) an item on subscription. Body: {"on": true}.
// Owner or manager; high-value items cannot be subscribed.
func (s *Service) setSubscribable(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var req struct {
		On bool `json:"on"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if err := perms.RequireManage(p); err != nil {
			return err
		}
		tag, err := tx.Exec(r.Context(), `UPDATE offers o SET subscribable = $3 FROM products pr WHERE o.id::text = $1 AND o.store_id::text = $2
			AND pr.id = o.product_id AND NOT pr.is_high_value`, r.PathValue("id"), p.StoreID, req.On)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return httpx.NotFound("Item not found (high-value items cannot be offered on subscription).")
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "set_subscribable", Entity: "offer",
			EntityID: r.PathValue("id"), After: map[string]any{"on": req.On}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
