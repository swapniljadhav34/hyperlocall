package orders

// Society orders (G9): a neighbour opens a shared cart for one store and one gate address; others
// join with the share code and add their own lines under their own account. At the closing time
// it becomes one order per person, all to the same address (so dispatch stacks them on one trip),
// and the delivery fee is split equally.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/jobs"
	"hyperlocall/internal/pricing"
	"hyperlocall/internal/users"
)

// JobSocietyClose turns closed society carts into orders.
const JobSocietyClose = "orders.society_close"

// RegisterSocietyJobs adds the closing job.
func (s *Service) RegisterSocietyJobs(w *jobs.Worker) []jobs.Periodic {
	w.Handle(JobSocietyClose, func(ctx context.Context, _ json.RawMessage) error { return s.CloseSocietyCarts(ctx) })
	return []jobs.Periodic{{Kind: JobSocietyClose, Every: time.Minute}}
}

// societyRoutes registers the society cart routes.
func (h *HTTP) societyRoutes(mux *http.ServeMux, c func(http.Handler) http.Handler) {
	mux.Handle("POST /v1/society-carts", c(http.HandlerFunc(h.openSociety)))
	mux.Handle("GET /v1/society-carts/{code}", c(http.HandlerFunc(h.getSociety)))
	mux.Handle("POST /v1/society-carts/{code}/lines", c(http.HandlerFunc(h.societyLines)))
}

// SocietyCart is what the app shows: the store, closing time, how many joined and the caller's lines.
type SocietyCart struct {
	Code      string    `json:"code"`
	StoreID   string    `json:"store_id"`
	StoreName string    `json:"store_name"`
	ClosesAt  time.Time `json:"closes_at"`
	Status    string    `json:"status"`
	People    int       `json:"people"`
	Owner     bool      `json:"owner"`
	Mine      []LineIn  `json:"mine"`
	// Lines are everyone's lines with the member's first name (C7: a name next to each line).
	Lines   []SocietyLine `json:"lines"`
	Area    string        `json:"area"`
	OrderID string        `json:"order_id,omitempty"`
}

func (h *HTTP) openSociety(w http.ResponseWriter, r *http.Request) {
	var in struct {
		StoreID   string    `json:"store_id"`
		ClosesAt  time.Time `json:"closes_at"`
		AddressID string    `json:"address_id"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	now := time.Now()
	if in.ClosesAt.Before(now.Add(15*time.Minute)) || in.ClosesAt.After(now.Add(48*time.Hour)) {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_close", "Close the cart between 15 minutes and 2 days from now."))
		return
	}
	p := auth.MustPrincipal(r)
	var code string
	err := db.WithTx(r.Context(), h.Orders.Pool, func(tx pgx.Tx) error {
		if _, err := users.LoadAddress(r.Context(), tx, p.ID, in.AddressID); err != nil {
			return err
		}
		var open bool
		if err := tx.QueryRow(r.Context(), `SELECT is_open AND can_sell FROM stores WHERE id::text = $1 AND status = 'approved'`, in.StoreID).Scan(&open); err != nil || !open {
			return httpx.Unprocessable("store_closed", "This store is not taking orders.")
		}
		for range 5 {
			code = randomFrom(codeAlphabet, 6)
			_, err := tx.Exec(r.Context(), `INSERT INTO society_carts (code, store_id, address_id, owner_id, closes_at) VALUES ($1, $2::uuid, $3::uuid, $4::uuid, $5)
				ON CONFLICT (code) DO NOTHING`, code, in.StoreID, in.AddressID, p.ID, in.ClosesAt)
			if err != nil {
				return err
			}
			var ok bool
			if err := tx.QueryRow(r.Context(), `SELECT owner_id::text = $2 FROM society_carts WHERE code = $1`, code, p.ID).Scan(&ok); err == nil && ok {
				return nil
			}
		}
		return fmt.Errorf("could not make a share code")
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"code": code, "share_link": "/society/" + code})
}

// loadSociety reads a cart for the caller.
func (h *HTTP) loadSociety(ctx context.Context, q db.Querier, code, userID string) (SocietyCart, string, error) {
	var c SocietyCart
	var id, ownerID string
	code = strings.ToUpper(strings.TrimSpace(code))
	err := q.QueryRow(ctx, `SELECT sc.id::text, sc.code, sc.store_id::text, st.name, sc.closes_at, sc.status, sc.owner_id::text,
			(SELECT count(DISTINCT user_id) FROM society_cart_lines l WHERE l.cart_id = sc.id)::int, coalesce(a.line2, a.city, '')
		FROM society_carts sc JOIN stores st ON st.id = sc.store_id LEFT JOIN addresses a ON a.id = sc.address_id WHERE sc.code = $1`, code).
		Scan(&id, &c.Code, &c.StoreID, &c.StoreName, &c.ClosesAt, &c.Status, &ownerID, &c.People, &c.Area)
	if db.IsNoRows(err) {
		return c, "", httpx.NotFound("No such society cart.")
	}
	if err != nil {
		return c, "", err
	}
	c.Owner = ownerID == userID
	rows, err := q.Query(ctx, `SELECT offer_id::text, qty, '' FROM society_cart_lines WHERE cart_id::text = $1 AND user_id::text = $2 ORDER BY added_at`, id, userID)
	if err != nil {
		return c, "", err
	}
	if c.Mine, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (LineIn, error) {
		var l LineIn
		return l, row.Scan(&l.OfferID, &l.Qty, &l.SubstitutionPref)
	}); err != nil {
		return c, "", err
	}
	if c.Mine == nil {
		c.Mine = []LineIn{}
	}
	_ = q.QueryRow(ctx, `SELECT order_id::text FROM society_cart_lines WHERE cart_id::text = $1 AND user_id::text = $2 AND order_id IS NOT NULL LIMIT 1`,
		id, userID).Scan(&c.OrderID)
	all, err := q.Query(ctx, `SELECT coalesce(nullif(split_part(u.name, ' ', 1), ''), 'Neighbour'), l.user_id::text = $2, p.name, l.qty
		FROM society_cart_lines l JOIN users u ON u.id = l.user_id JOIN offers o ON o.id = l.offer_id JOIN products p ON p.id = o.product_id
		WHERE l.cart_id::text = $1 ORDER BY l.added_at`, id, userID)
	if err != nil {
		return c, "", err
	}
	if c.Lines, err = pgx.CollectRows(all, func(row pgx.CollectableRow) (SocietyLine, error) {
		var l SocietyLine
		return l, row.Scan(&l.Name, &l.Mine, &l.Product, &l.Qty)
	}); err != nil {
		return c, "", err
	}
	if c.Lines == nil {
		c.Lines = []SocietyLine{}
	}
	return c, id, nil
}

// SocietyLine is one member's line: their first name only, never a phone or address.
type SocietyLine struct {
	Name    string `json:"name"`
	Mine    bool   `json:"mine"`
	Product string `json:"product"`
	Qty     int    `json:"qty"`
}

func (h *HTTP) getSociety(w http.ResponseWriter, r *http.Request) {
	c, _, err := h.loadSociety(r.Context(), h.Orders.Pool, r.PathValue("code"), auth.MustPrincipal(r).ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, c)
}

// societyLines answers POST society-carts/{code}/lines {items:[{offer_id, qty}]}: the caller's
// own lines are replaced by these (qty 0 removes a line).
func (h *HTTP) societyLines(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Items []LineIn `json:"items"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if len(in.Items) > 50 {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_items", "At most 50 lines."))
		return
	}
	p := auth.MustPrincipal(r)
	var out SocietyCart
	err := db.WithTx(r.Context(), h.Orders.Pool, func(tx pgx.Tx) error {
		c, id, err := h.loadSociety(r.Context(), tx, r.PathValue("code"), p.ID)
		if err != nil {
			return err
		}
		if c.Status != "open" || time.Now().After(c.ClosesAt) {
			return httpx.Conflict("closed", "This society cart is closed.")
		}
		if _, err := tx.Exec(r.Context(), `DELETE FROM society_cart_lines WHERE cart_id::text = $1 AND user_id::text = $2`, id, p.ID); err != nil {
			return err
		}
		for _, l := range in.Items {
			if l.Qty <= 0 {
				continue
			}
			if l.Qty > 50 {
				return httpx.Unprocessable("bad_qty", "At most 50 of one item.")
			}
			tag, err := tx.Exec(r.Context(), `INSERT INTO society_cart_lines (cart_id, user_id, offer_id, qty)
				SELECT $1::uuid, $2::uuid, o.id, $4 FROM offers o WHERE o.id::text = $3 AND o.store_id::text = $5 AND o.is_active
				ON CONFLICT (cart_id, user_id, offer_id) DO UPDATE SET qty = excluded.qty`, id, p.ID, l.OfferID, l.Qty, c.StoreID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return httpx.Unprocessable("bad_offer", "Add items from this store only.")
			}
		}
		out, _, err = h.loadSociety(r.Context(), tx, c.Code, p.ID)
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// SplitFee is each person's equal share of a delivery fee (rounded up to the paisa).
func SplitFee(fee int64, people int) int64 {
	if people <= 1 || fee <= 0 {
		return max(fee, 0)
	}
	return (fee + int64(people) - 1) / int64(people)
}

// CloseSocietyCarts turns every cart past its closing time into one order per person.
func (s *Service) CloseSocietyCarts(ctx context.Context) error {
	rows, err := s.Pool.Query(ctx, `SELECT id::text FROM society_carts WHERE status = 'open' AND closes_at <= now() LIMIT 20`)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := s.closeSociety(ctx, id); err != nil {
			_, _ = s.Pool.Exec(ctx, `UPDATE society_carts SET status = 'cancelled', trip_note = left($2, 200) WHERE id::text = $1`, id, err.Error())
		}
	}
	return nil
}

func (s *Service) closeSociety(ctx context.Context, id string) error {
	var storeID, addressID, ownerID string
	if err := s.Pool.QueryRow(ctx, `UPDATE society_carts SET status = 'closed' WHERE id::text = $1 AND status = 'open'
		RETURNING store_id::text, address_id::text, owner_id::text`, id).Scan(&storeID, &addressID, &ownerID); err != nil {
		return err
	}
	owner, err := users.LoadAddress(ctx, s.Pool, ownerID, addressID)
	if err != nil {
		return err
	}
	rows, err := s.Pool.Query(ctx, `SELECT l.user_id::text, coalesce(u.phone, ''), l.offer_id::text, l.qty FROM society_cart_lines l JOIN users u ON u.id = l.user_id
		WHERE l.cart_id::text = $1 ORDER BY l.user_id, l.added_at`, id)
	if err != nil {
		return err
	}
	type person struct {
		phone string
		lines []LineIn
	}
	people := map[string]*person{}
	var order []string
	for rows.Next() {
		var uid, phone string
		var l LineIn
		if err := rows.Scan(&uid, &phone, &l.OfferID, &l.Qty); err != nil {
			rows.Close()
			return err
		}
		if people[uid] == nil {
			people[uid] = &person{phone: phone}
			order = append(order, uid)
		}
		people[uid].lines = append(people[uid].lines, l)
	}
	rows.Close()
	if len(order) == 0 {
		_, err := s.Pool.Exec(ctx, `UPDATE society_carts SET status = 'cancelled', trip_note = 'nobody joined' WHERE id::text = $1`, id)
		return err
	}
	// The full delivery fee of one order to this address, split equally.
	var share *int64
	placed := 0
	for _, uid := range order {
		pp := people[uid]
		err := db.WithTx(ctx, s.Pool, func(tx pgx.Tx) error {
			addrID, err := memberAddress(ctx, tx, uid, pp.phone, owner)
			if err != nil {
				return err
			}
			req := PlaceRequest{QuoteRequest: QuoteRequest{StoreID: storeID, AddressID: addrID, Items: pp.lines, Tier: pricing.TierInstant,
				PaymentMethod: "upi_at_door"}, ClientOrderID: "society-" + strings.ReplaceAll(id, "-", "")[:16] + "-" + strings.ReplaceAll(uid, "-", "")[:12],
				Instructions: "Society order: same gate as your neighbours"}
			if share == nil {
				b, err := s.build(ctx, tx, uid, pp.phone, req.QuoteRequest)
				if err != nil {
					return err
				}
				var fee int64
				for _, f := range b.Quote.Fees {
					if f.Type == pricing.FeeDelivery {
						fee = f.OriginalPaise
					}
				}
				v := SplitFee(fee, len(order))
				share = &v
			}
			req.deliveryCap = share
			out, err := s.placeWith(ctx, tx, uid, pp.phone, req, placeOptions{})
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE orders SET society_cart_id = $2::uuid WHERE id::text = $1`, out.OrderID, id); err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `UPDATE society_cart_lines SET order_id = $3::uuid WHERE cart_id::text = $1 AND user_id::text = $2`, id, uid, out.OrderID)
			return err
		})
		if err == nil {
			placed++
		}
	}
	status := "placed"
	if placed == 0 {
		status = "cancelled"
	}
	_, err = s.Pool.Exec(ctx, `UPDATE society_carts SET status = $2, trip_note = $3 WHERE id::text = $1`, id, status, fmt.Sprintf("%d of %d orders placed", placed, len(order)))
	return err
}

// memberAddress gives a member their own copy of the society's gate address (their phone, not
// the neighbour's), reusing it on later society orders.
func memberAddress(ctx context.Context, tx pgx.Tx, userID, phone string, a users.Address) (string, error) {
	var id string
	err := tx.QueryRow(ctx, `SELECT id::text FROM addresses WHERE user_id::text = $1 AND label = 'Society' AND line1 = $2 AND pincode = $3 LIMIT 1`,
		userID, a.Line1, a.Pincode).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !db.IsNoRows(err) {
		return "", err
	}
	var rp *string
	if phone != "" {
		rp = &phone
	}
	err = tx.QueryRow(ctx, `INSERT INTO addresses (user_id, label, receiver_name, receiver_phone, line1, line2, landmark, city, state_code, pincode, location,
		plus_code, pin_confirmed, confidence, instructions, is_default)
		VALUES ($1, 'Society', '', coalesce($2, ''), $3, $4, $5, $6, $7, $8, ST_SetSRID(ST_MakePoint($10, $9), 4326)::geography, $11, $12, $13, '', false)
		RETURNING id::text`, userID, rp, a.Line1, a.Line2, a.Landmark, a.City, a.StateCode, a.Pincode, a.Lat, a.Lng, a.PlusCode, a.PinConfirmed, a.Confidence).Scan(&id)
	return id, err
}
