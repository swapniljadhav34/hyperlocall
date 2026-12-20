package notify

// What the platform tells people, and when. Each note says what happened in plain words and never
// carries anyone's phone number. Order notes collapse per order (the newest status replaces the
// older one on the phone).

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/db"
	"hyperlocall/internal/jobs"
)

// statusChange is the order.status job's payload (see package orders).
type statusChange struct {
	OrderID string `json:"order_id"`
	From    string `json:"from"`
	To      string `json:"to"`
}

// customerWords says each status to the customer, by kind ("" = nothing to say).
func customerWords(kind, status, code, store string) (title, body, priority string) {
	priority = PriorityNormal
	switch kind {
	case "booking":
		switch status {
		case "accepted":
			return "Booking confirmed", store + " confirmed your booking " + code + ".", priority
		case "started":
			return "Job started", "Your professional has started.", priority
		case "delivered":
			return "Job done", "Thank you! Rate your professional.", priority
		}
	case "scrap":
		switch status {
		case "accepted":
			return "Pickup confirmed", store + " will come for your scrap.", priority
		case "delivered":
			return "Pickup complete", "Thank you for recycling.", priority
		}
	default:
		switch status {
		case "placed":
			return "Order placed", "Order " + code + " is with " + store + ".", PriorityLow
		case "accepted":
			return "Order accepted", store + " is getting order " + code + " ready.", priority
		case "picked_up":
			return "On the way", "Order " + code + " has left " + store + ".", priority
		case "arriving":
			return "Arriving now", "Order " + code + " is almost at your door. Keep the delivery code ready.", PriorityHigh
		case "delivered":
			return "Delivered", "Order " + code + " was delivered. Rate your experience.", priority
		case "returned_to_store":
			return "Order returned", "Order " + code + " went back to the store.", priority
		}
	}
	if status == "cancelled" {
		return "Cancelled", "Order " + code + " was cancelled. Any refund is shown in the order.", PriorityHigh
	}
	return "", "", ""
}

// whatsappStatuses are the statuses sent as WhatsApp updates to customers who opted in.
var whatsappStatuses = map[string]bool{"accepted": true, "picked_up": true, "delivered": true, "cancelled": true}

// OnOrderStatus turns an order status change into notes: the customer for the steps that matter,
// the store's staff for a new order (urgent, may fall back to SMS), the pilot when their job is
// cancelled. It runs as part of the order.status job.
func (e *Engine) OnOrderStatus(ctx context.Context, raw json.RawMessage) error {
	if e == nil {
		return nil
	}
	var c statusChange
	if err := json.Unmarshal(raw, &c); err != nil {
		return jobs.Permanent(err)
	}
	var kind, code, userID, storeName string
	var storeID, pilotID *string
	err := e.Pool.QueryRow(ctx, `SELECT o.kind, o.code, o.user_id::text, o.store_id::text, o.pilot_id::text, coalesce(s.name, 'HyperLocall')
		FROM orders o LEFT JOIN stores s ON s.id = o.store_id WHERE o.id::text = $1`, c.OrderID).Scan(&kind, &code, &userID, &storeID, &pilotID, &storeName)
	if db.IsNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return db.WithTx(ctx, e.Pool, func(tx pgx.Tx) error {
		// One note per order and status, even if the job runs twice.
		var done bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM notifications WHERE collapse_key IN ('order:' || $1, 'store-order:' || $1, 'job:' || $1)
			AND data->>'status' = $2)`, c.OrderID, c.To).Scan(&done); err != nil || done {
			return err
		}
		data := map[string]string{"order_id": c.OrderID, "status": c.To, "screen": "order"}
		if title, body, prio := customerWords(kind, c.To, code, storeName); title != "" {
			if err := e.Send(ctx, tx, userID, "customer", Note{Kind: "order." + c.To, Title: title, Body: body, Data: data, Priority: prio,
				Collapse: "order:" + c.OrderID, WhatsApp: whatsappStatuses[c.To]}); err != nil {
				return err
			}
		}
		if c.To == "placed" && storeID != nil {
			what := map[string]string{"booking": "New booking", "scrap": "New scrap pickup"}[kind]
			if what == "" {
				what = "New order"
			}
			if err := e.ToStore(ctx, tx, *storeID, []string{"owner", "manager", "staff"}, Note{Kind: "store.order_new", Title: what, Body: code + ": please accept it in time.",
				Data: data, Priority: PriorityHigh, Collapse: "store-order:" + c.OrderID, SMS: true, WhatsApp: true}); err != nil {
				return err
			}
		}
		if c.To == "cancelled" && pilotID != nil {
			if err := e.Send(ctx, tx, *pilotID, "pilot", Note{Kind: "job.cancelled", Title: "Job cancelled", Body: code + " was cancelled. You are paid for the ride so far.",
				Data: data, Priority: PriorityHigh, Collapse: "job:" + c.OrderID, WhatsApp: true}); err != nil {
				return err
			}
		}
		return nil
	})
}

// Offer tells a pilot about a job offer when the app is not open (the live connection carries it
// first). The note expires with the offer (expires_at), so an old offer never wakes anyone on push,
// Telegram or WhatsApp.
func (e *Engine) Offer(ctx context.Context, pilotID, offerID string, payoutPaise int64, seconds int) {
	if e == nil {
		return
	}
	expires := e.now().Add(time.Duration(seconds) * time.Second).Unix()
	err := e.Send(ctx, e.Pool, pilotID, "pilot", Note{Kind: "offer.new", Title: fmt.Sprintf("New delivery · ₹%d", payoutPaise/100),
		Body:     fmt.Sprintf("Answer within %d seconds in the HyperLocall Pilot app.", seconds),
		Data:     map[string]string{"offer_id": offerID, "screen": "offer", "expires_at": strconv.FormatInt(expires, 10)},
		Priority: PriorityHigh, Collapse: "offer", WhatsApp: true})
	if err != nil {
		slog.WarnContext(ctx, "offer note failed", "err", err)
	}
}

// RegisterDaily adds the daily alerts: licences about to expire, and low or expiring stock.
func (e *Engine) RegisterDaily(w *jobs.Worker) []jobs.Periodic {
	w.Handle("notify.licence_reminders", func(ctx context.Context, _ json.RawMessage) error { _, err := e.LicenceReminders(ctx); return err })
	w.Handle("notify.stock_alerts", func(ctx context.Context, _ json.RawMessage) error { _, err := e.StockAlerts(ctx); return err })
	return []jobs.Periodic{{Kind: "notify.licence_reminders", Every: 24 * time.Hour}, {Kind: "notify.stock_alerts", Every: 24 * time.Hour}}
}

// LicenceReminders tells each business's owner about licences that expire within the reminder
// period (setting kyc.licence_reminder_days; once a week per licence). Returns how many reminders were sent.
func (e *Engine) LicenceReminders(ctx context.Context) (int, error) {
	n := 0
	err := db.WithTx(ctx, e.Pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `UPDATE partner_licences l SET reminded_at = now() FROM partners p
			WHERE p.id = l.partner_id AND l.status = 'verified' AND l.expires_on <= current_date + make_interval(days => $1::int)
			  AND (l.reminded_at IS NULL OR l.reminded_at < now() - interval '7 days')
			RETURNING p.owner_user_id::text, l.kind, to_char(l.expires_on, 'DD Mon YYYY')`, e.Settings.Int("kyc.licence_reminder_days"))
		if err != nil {
			return err
		}
		type due struct{ owner, kind, date string }
		list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (due, error) {
			var d due
			return d, r.Scan(&d.owner, &d.kind, &d.date)
		})
		if err != nil {
			return err
		}
		for _, d := range list {
			if err := e.Send(ctx, tx, d.owner, "partner", Note{Kind: "licence.expiring", Title: "Licence expiring",
				Body: fmt.Sprintf("Your %s licence expires on %s. Upload the renewed one to keep selling.", d.kind, d.date),
				Data: map[string]string{"screen": "licences"}, Collapse: "licence:" + d.kind}); err != nil {
				return err
			}
			n++
		}
		return nil
	})
	return n, err
}

// StockAlerts tells each store's owner and managers how many items are low or close to expiry.
func (e *Engine) StockAlerts(ctx context.Context) (int, error) {
	rows, err := e.Pool.Query(ctx, `SELECT o.store_id::text,
		count(DISTINCT o.id) FILTER (WHERE sk.on_hand - sk.held <= o.low_stock_at),
		count(DISTINCT b.offer_id) FILTER (WHERE b.expires_on <= current_date + 3 AND b.qty_left > 0)
		FROM offers o JOIN stock sk ON sk.offer_id = o.id LEFT JOIN batches b ON b.offer_id = o.id
		WHERE o.is_active GROUP BY o.store_id`)
	if err != nil {
		return 0, err
	}
	type store struct {
		id            string
		low, expiring int
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (store, error) {
		var s store
		return s, r.Scan(&s.id, &s.low, &s.expiring)
	})
	if err != nil {
		return 0, err
	}
	n := 0
	for _, s := range list {
		if s.low == 0 && s.expiring == 0 {
			continue
		}
		if err := e.ToStore(ctx, e.Pool, s.id, []string{"owner", "manager"}, Note{Kind: "stock.alert", Title: "Stock check",
			Body: fmt.Sprintf("%d items are running low and %d expire within 3 days.", s.low, s.expiring), Data: map[string]string{"screen": "stock"},
			Collapse: "stock-alert"}); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}
