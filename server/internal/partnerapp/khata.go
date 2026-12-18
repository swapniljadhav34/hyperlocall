package partnerapp

// Khata (P8): a shop's own "on credit" book. Store-side only: HyperLocall never lends, collects or
// holds this money. The shop marks "on credit" at the door and sends its own monthly reminders
// (the app shares a message with the shop's UPI link from the phone's SMS or WhatsApp).

import (
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
)

// KhataEntry is one amount a customer owes the shop.
type KhataEntry struct {
	ID          string     `json:"id"`
	Name        string     `json:"customer_name"`
	Phone       string     `json:"customer_phone"`
	AmountPaise int64      `json:"amount_paise"`
	Note        string     `json:"note"`
	OrderID     *string    `json:"order_id,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	SettledAt   *time.Time `json:"settled_at,omitempty"`
}

// KhataPerson is one customer's open total.
type KhataPerson struct {
	Name       string    `json:"customer_name"`
	Phone      string    `json:"customer_phone"`
	OwedPaise  int64     `json:"owed_paise"`
	Entries    int       `json:"entries"`
	OldestOpen time.Time `json:"oldest_open"`
}

func (s *Service) khataRoutes(mux *http.ServeMux, partner func(http.Handler) http.Handler) {
	mux.Handle("GET /v1/partner/khata", partner(http.HandlerFunc(s.khataList)))
	mux.Handle("POST /v1/partner/khata", partner(http.HandlerFunc(s.khataAdd)))
	mux.Handle("POST /v1/partner/khata/{id}/settle", partner(http.HandlerFunc(s.khataSettle)))
}

// khataList answers the open totals per customer and the last 200 entries (open first).
func (s *Service) khataList(w http.ResponseWriter, r *http.Request) {
	p, err := store(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	rows, err := s.Pool.Query(r.Context(), `SELECT customer_name, max(customer_phone), sum(amount_paise), count(*), min(created_at)
		FROM khata_entries WHERE store_id::text = $1 AND settled_at IS NULL GROUP BY customer_name ORDER BY sum(amount_paise) DESC`, p.StoreID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	people, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (KhataPerson, error) {
		var k KhataPerson
		return k, row.Scan(&k.Name, &k.Phone, &k.OwedPaise, &k.Entries, &k.OldestOpen)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	rows, err = s.Pool.Query(r.Context(), `SELECT id::text, customer_name, customer_phone, amount_paise, note, order_id::text, created_at, settled_at
		FROM khata_entries WHERE store_id::text = $1 ORDER BY settled_at IS NOT NULL, created_at DESC LIMIT 200`, p.StoreID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	entries, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (KhataEntry, error) {
		var e KhataEntry
		return e, row.Scan(&e.ID, &e.Name, &e.Phone, &e.AmountPaise, &e.Note, &e.OrderID, &e.CreatedAt, &e.SettledAt)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var upi string
	_ = s.Pool.QueryRow(r.Context(), `SELECT coalesce(upi_vpa, '') FROM stores WHERE id::text = $1`, p.StoreID).Scan(&upi)
	if people == nil {
		people = []KhataPerson{}
	}
	if entries == nil {
		entries = []KhataEntry{}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"people": people, "entries": entries, "upi_vpa": upi})
}

// khataAdd records an amount on credit (optionally for one of the shop's orders).
func (s *Service) khataAdd(w http.ResponseWriter, r *http.Request) {
	p, err := store(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var in struct {
		Name        string `json:"customer_name"`
		Phone       string `json:"customer_phone"`
		AmountPaise int64  `json:"amount_paise"`
		Note        string `json:"note"`
		OrderID     string `json:"order_id"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	in.Name, in.Note = strings.TrimSpace(in.Name), strings.TrimSpace(in.Note)
	var v httpx.Validator
	v.Check(in.Name != "" && len([]rune(in.Name)) <= 80, "customer_name", "write the customer's name (up to 80 letters)")
	v.Check(in.AmountPaise > 0 && in.AmountPaise <= 10_000_000, "amount_paise", "must be between ₹0.01 and ₹1,00,000")
	v.Check(len([]rune(in.Note)) <= 200, "note", "at most 200 letters")
	phone := ""
	if strings.TrimSpace(in.Phone) != "" {
		n, ok := auth.NormalizePhone(in.Phone)
		v.Check(ok, "customer_phone", "is not a phone number")
		phone = n
	}
	if err := v.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var orderID *string
	if in.OrderID != "" {
		var ok bool
		if err := s.Pool.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM orders WHERE id::text = $1 AND store_id::text = $2)`, in.OrderID, p.StoreID).Scan(&ok); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		if !ok {
			httpx.WriteError(w, r, httpx.NotFound("Order not found."))
			return
		}
		orderID = &in.OrderID
	}
	var id string
	err = db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `INSERT INTO khata_entries (store_id, customer_name, customer_phone, amount_paise, note, order_id, created_by)
			VALUES ($1::uuid, $2, $3, $4, $5, $6::uuid, $7::uuid) RETURNING id::text`,
			p.StoreID, in.Name, phone, in.AmountPaise, in.Note, orderID, p.ID).Scan(&id); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "create", Entity: "khata_entry", EntityID: id,
			After: map[string]any{"amount_paise": in.AmountPaise, "order_id": orderID}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"id": id})
}

// khataSettle marks an entry as paid back.
func (s *Service) khataSettle(w http.ResponseWriter, r *http.Request) {
	p, err := store(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	id := r.PathValue("id")
	err = db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(r.Context(), `UPDATE khata_entries SET settled_at = now() WHERE id::text = $1 AND store_id::text = $2 AND settled_at IS NULL`, id, p.StoreID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return httpx.NotFound("Entry not found or already settled.")
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "settle", Entity: "khata_entry", EntityID: id})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
