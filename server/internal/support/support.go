// Package support is help for everyone (MASTER_PROMPT 5.3 "support"):
//
//   - tickets from customers, partners and pilots, linked to an order when there is one, with
//     photos as evidence; support replies (and keeps internal notes the person never sees);
//   - grievances (Consumer Protection (E-Commerce) Rules, 2020; DPDP) with deadlines: acknowledge
//     within 48 hours and resolve within a month (settings), the grievance officer's details shown
//     in the apps, and an alert to the console when a deadline passes **(Lawyer)**;
//   - canned replies for support staff;
//   - chat between the people of one live order (customer, pilot, store or professional), with
//     phone numbers hidden, so nobody needs to share a number.
package support

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"math/big"
	"net/http"
	"regexp"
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
	"hyperlocall/internal/media"
	"hyperlocall/internal/notify"
	"hyperlocall/internal/perms"
	"hyperlocall/internal/realtime"
	"hyperlocall/internal/settings"
	"hyperlocall/internal/users"
)

// init registers the support settings and adds tickets to the data download.
func init() {
	g := "Support"
	settings.Register(
		settings.Def{Key: "support.grievance_ack_hours", Group: g, Kind: settings.KindNumber, Unit: "hours", Default: "48", Min: 1, Max: 72,
			Label: "Acknowledge a grievance within", Help: "The E-Commerce Rules ask for 48 hours. (Lawyer)"},
		settings.Def{Key: "support.grievance_resolve_days", Group: g, Kind: settings.KindNumber, Unit: "days", Default: "30", Min: 1, Max: 30,
			Label: "Resolve a grievance within", Help: "The E-Commerce Rules ask for one month. (Lawyer)"},
		settings.Def{Key: "support.grievance_officer_name", Group: g, Kind: settings.KindText, Default: "Grievance officer (name to be set)", MaxLength: 100,
			Label: "Grievance officer's name", Help: "Shown in every app. (Lawyer)"},
		settings.Def{Key: "support.grievance_officer_email", Group: g, Kind: settings.KindText, Default: "", MaxLength: 120,
			Pattern: `^([A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,})?$`, PatternHelp: "an email address", Label: "Grievance officer's email", Help: "(Lawyer)"},
		settings.Def{Key: "support.email", Group: g, Kind: settings.KindText, Default: "", MaxLength: 120,
			Pattern: `^([A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,})?$`, PatternHelp: "an email address", Label: "Support email", Help: ""},
		settings.Def{Key: "support.phone", Group: g, Kind: settings.KindText, Default: "", Pattern: `^(\+?[0-9]{8,15})?$`, PatternHelp: "a phone number",
			Label: "Support phone", Help: "Shown in the apps."},
	)
	users.RegisterExporter("support_tickets", func(ctx context.Context, q db.Querier, userID string) (any, error) {
		rows, err := q.Query(ctx, `SELECT t.code, t.category, t.subject, t.status, t.created_at,
			(SELECT json_agg(json_build_object('from', m.author_type, 'body', m.body, 'at', m.created_at) ORDER BY m.id)
			 FROM support_messages m WHERE m.ticket_id = t.id AND NOT m.internal)
			FROM support_tickets t WHERE t.user_id::text = $1 ORDER BY t.created_at`, userID)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
			var code, category, subject, status string
			var at time.Time
			var messages json.RawMessage
			err := row.Scan(&code, &category, &subject, &status, &at, &messages)
			return map[string]any{"code": code, "category": category, "subject": subject, "status": status, "created_at": at, "messages": messages}, err
		})
	})
}

// Service runs support.
type Service struct {
	// Pool is the database.
	Pool *pgxpool.Pool
	// Settings holds the support settings.
	Settings *settings.Store
	// Tokens checks sign-in.
	Tokens *auth.Tokens
	// Notify tells people about replies.
	Notify *notify.Engine
	// RT sends live updates (chat messages, console alerts).
	RT realtime.Publisher
	// Limiter limits tickets and chat messages per person.
	Limiter *httpx.Limiter
	// TrustProxy makes ClientIP read X-Forwarded-For (behind Caddy only).
	TrustProxy bool
}

// Routes registers the support endpoints.
func (s *Service) Routes(mux *http.ServeMux) {
	people := s.Tokens.Require([]string{auth.KindCustomer, auth.KindPartner, auth.KindPilot})
	mux.HandleFunc("GET /v1/support/contacts", s.contacts)
	mux.Handle("GET /v1/support/tickets", people(http.HandlerFunc(s.myTickets)))
	mux.Handle("POST /v1/support/tickets", people(http.HandlerFunc(s.openTicket)))
	mux.Handle("GET /v1/support/tickets/{id}", people(http.HandlerFunc(s.myTicket)))
	mux.Handle("POST /v1/support/tickets/{id}/messages", people(http.HandlerFunc(s.addMessage)))
	mux.Handle("POST /v1/support/tickets/{id}/close", people(http.HandlerFunc(s.closeMine)))
	mux.Handle("GET /v1/orders/{id}/chat", people(http.HandlerFunc(s.chatList)))
	mux.Handle("POST /v1/orders/{id}/chat", people(http.HandlerFunc(s.chatSend)))

	read := perms.AdminRoute(s.Tokens, perms.AdminReadOnly)
	act := perms.AdminRoute(s.Tokens, perms.AdminSupportAct)
	mux.Handle("GET /v1/admin/support/tickets", read(http.HandlerFunc(s.queue)))
	mux.Handle("GET /v1/admin/support/tickets/{id}", read(http.HandlerFunc(s.adminTicket)))
	mux.Handle("POST /v1/admin/support/tickets/{id}/reply", act(http.HandlerFunc(s.reply)))
	mux.Handle("POST /v1/admin/support/tickets/{id}/status", act(http.HandlerFunc(s.setStatus)))
	mux.Handle("GET /v1/admin/support/canned", read(http.HandlerFunc(s.listCanned)))
	mux.Handle("POST /v1/admin/support/canned", act(http.HandlerFunc(s.addCanned)))
}

// RegisterJobs adds the grievance deadline check.
func (s *Service) RegisterJobs(w *jobs.Worker) []jobs.Periodic {
	w.Handle("support.grievance_deadlines", func(ctx context.Context, _ json.RawMessage) error { _, err := s.CheckDeadlines(ctx); return err })
	return []jobs.Periodic{{Kind: "support.grievance_deadlines", Every: time.Hour}}
}

// contacts are the support and grievance officer details every app shows (no sign-in needed).
func (s *Service) contacts(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, s.Contacts())
}

// Contacts returns the support contacts and the grievance officer.
func (s *Service) Contacts() map[string]any {
	return map[string]any{"email": s.Settings.Text("support.email"), "phone": s.Settings.Text("support.phone"),
		"grievance_officer":   map[string]string{"name": s.Settings.Text("support.grievance_officer_name"), "email": s.Settings.Text("support.grievance_officer_email")},
		"grievance_ack_hours": s.Settings.Int("support.grievance_ack_hours"), "grievance_resolve_days": s.Settings.Int("support.grievance_resolve_days")}
}

// codeAlphabet makes ticket codes easy to read out (no 0/O, 1/I).
const codeAlphabet = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"

// newCode makes a ticket code like T7K2M9Q4.
func newCode() string {
	b := make([]byte, 8)
	for i := range b {
		k, _ := rand.Int(rand.Reader, big.NewInt(int64(len(codeAlphabet))))
		b[i] = codeAlphabet[k.Int64()]
	}
	return "T" + string(b)
}

// categories are the kinds of ticket.
var categories = []string{"order", "payment", "refund", "delivery", "booking", "account", "safety", "privacy", "other"}

// openTicket opens a ticket. Body: category, subject, body, order_id (optional, must be the caller's
// own order or job), grievance (true for a formal grievance), photo_ids.
func (s *Service) openTicket(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var req struct {
		Category  string   `json:"category"`
		Subject   string   `json:"subject"`
		Body      string   `json:"body"`
		OrderID   string   `json:"order_id"`
		Grievance bool     `json:"grievance"`
		PhotoIDs  []string `json:"photo_ids"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var v httpx.Validator
	v.Check(slices.Contains(categories, req.Category), "category", "choose one from the list")
	subject := v.Text("subject", req.Subject, 3, 120)
	body := v.Text("body", req.Body, 1, 3000)
	if err := v.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if !s.Limiter.Allow(r.Context(), "tickets:"+p.ID, 10, 24*time.Hour) {
		httpx.WriteError(w, r, httpx.TooMany("You opened many tickets today. Reply on an open one, or try tomorrow."))
		return
	}
	if req.PhotoIDs == nil {
		req.PhotoIDs = []string{}
	}
	var out map[string]any
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if err := media.Owned(r.Context(), tx, req.PhotoIDs, p); err != nil {
			return err
		}
		var order *string
		if req.OrderID != "" {
			var ok bool
			if err := tx.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM orders WHERE id::text = $1 AND (user_id::text = $2 OR pilot_id::text = $2
				OR ($3 <> '' AND store_id::text = $3)))`, req.OrderID, p.ID, p.StoreID).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return httpx.NotFound("Order not found.")
			}
			order = &req.OrderID
		}
		var ackDue, resolveDue *time.Time
		priority := "normal"
		if req.Grievance || req.Category == "safety" {
			priority = "high"
		}
		if req.Grievance {
			a := time.Now().Add(time.Duration(s.Settings.Int("support.grievance_ack_hours")) * time.Hour)
			b := time.Now().AddDate(0, 0, int(s.Settings.Int("support.grievance_resolve_days")))
			ackDue, resolveDue = &a, &b
		}
		var id, code string
		if err := tx.QueryRow(r.Context(), `INSERT INTO support_tickets (code, user_id, app, order_id, category, subject, priority, is_grievance, ack_due_at, resolve_due_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) RETURNING id::text, code`, newCode(), p.ID, p.Kind, order, req.Category, subject, priority,
			req.Grievance, ackDue, resolveDue).Scan(&id, &code); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `INSERT INTO support_messages (ticket_id, author_type, author_id, body, photo_ids) VALUES ($1, $2, $3, $4, $5)`,
			id, p.Kind, p.ID, body, req.PhotoIDs); err != nil {
			return err
		}
		out = map[string]any{"id": id, "code": code, "ack_due_at": ackDue, "resolve_due_at": resolveDue}
		return nil
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	s.RT.Publish(r.Context(), "admin:live", "support.ticket", map[string]any{"id": out["id"], "grievance": req.Grievance, "category": req.Category})
	httpx.WriteJSON(w, http.StatusCreated, out)
}

// ticketRow is a ticket as lists show it.
type ticketRow struct {
	ID          string     `json:"id"`
	Code        string     `json:"code"`
	App         string     `json:"app"`
	Category    string     `json:"category"`
	Subject     string     `json:"subject"`
	Status      string     `json:"status"`
	Priority    string     `json:"priority"`
	IsGrievance bool       `json:"is_grievance"`
	OrderID     *string    `json:"order_id,omitempty"`
	AckDueAt    *time.Time `json:"ack_due_at,omitempty"`
	ResolveDue  *time.Time `json:"resolve_due_at,omitempty"`
	Acked       *time.Time `json:"acknowledged_at,omitempty"`
	Overdue     bool       `json:"overdue"`
	CreatedAt   time.Time  `json:"created_at"`
}

// ticketColumns are the columns read into ticketRow.
const ticketColumns = `id::text, code, app, category, subject, status, priority, is_grievance, order_id::text, ack_due_at, resolve_due_at, acknowledged_at,
	is_grievance AND status NOT IN ('resolved','closed') AND ((acknowledged_at IS NULL AND ack_due_at < now()) OR resolve_due_at < now()), created_at`

// scanTicket reads one ticketRow.
func scanTicket(row pgx.CollectableRow) (ticketRow, error) {
	var t ticketRow
	return t, row.Scan(&t.ID, &t.Code, &t.App, &t.Category, &t.Subject, &t.Status, &t.Priority, &t.IsGrievance, &t.OrderID, &t.AckDueAt, &t.ResolveDue,
		&t.Acked, &t.Overdue, &t.CreatedAt)
}

// myTickets lists the caller's tickets in this app.
func (s *Service) myTickets(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	rows, err := s.Pool.Query(r.Context(), `SELECT `+ticketColumns+` FROM support_tickets WHERE user_id::text = $1 AND app = $2 ORDER BY created_at DESC LIMIT 50`, p.ID, p.Kind)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, scanTicket)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"tickets": list})
}

// messages lists a ticket's messages (internal notes only for support).
func (s *Service) messages(ctx context.Context, ticketID string, withInternal bool) ([]map[string]any, error) {
	rows, err := s.Pool.Query(ctx, `SELECT author_type, body, photo_ids, internal, created_at FROM support_messages WHERE ticket_id::text = $1 AND ($2 OR NOT internal)
		ORDER BY id`, ticketID, withInternal)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var author, body string
		var photos []string
		var internal bool
		var at time.Time
		err := row.Scan(&author, &body, &photos, &internal, &at)
		m := map[string]any{"from": author, "body": body, "photo_ids": photos, "at": at}
		if withInternal {
			m["internal"] = internal
		}
		return m, err
	})
}

// ownTicket reads one of the caller's tickets ("not found" for anyone else's).
func (s *Service) ownTicket(ctx context.Context, q db.Querier, p auth.Principal, id string) (ticketRow, error) {
	rows, err := q.Query(ctx, `SELECT `+ticketColumns+` FROM support_tickets WHERE id::text = $1 AND user_id::text = $2 AND app = $3`, id, p.ID, p.Kind)
	if err != nil {
		return ticketRow{}, err
	}
	t, err := pgx.CollectExactlyOneRow(rows, scanTicket)
	if db.IsNoRows(err) {
		return t, httpx.NotFound("Ticket not found.")
	}
	return t, err
}

// myTicket shows one of the caller's tickets with its messages.
func (s *Service) myTicket(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	t, err := s.ownTicket(r.Context(), s.Pool, p, r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	msgs, err := s.messages(r.Context(), t.ID, false)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ticket": t, "messages": msgs})
}

// addMessage adds the caller's message to their ticket (a closed ticket opens again).
func (s *Service) addMessage(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var req struct {
		Body     string   `json:"body"`
		PhotoIDs []string `json:"photo_ids"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	body := strings.TrimSpace(req.Body)
	if len([]rune(body)) < 1 || len([]rune(body)) > 3000 {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_message", "Write 1 to 3000 characters."))
		return
	}
	if req.PhotoIDs == nil {
		req.PhotoIDs = []string{}
	}
	if !s.Limiter.Allow(r.Context(), "ticket-msg:"+p.ID, 60, time.Hour) {
		httpx.WriteError(w, r, httpx.TooMany("Please wait a little before sending more."))
		return
	}
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		t, err := s.ownTicket(r.Context(), tx, p, r.PathValue("id"))
		if err != nil {
			return err
		}
		if err := media.Owned(r.Context(), tx, req.PhotoIDs, p); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `INSERT INTO support_messages (ticket_id, author_type, author_id, body, photo_ids) VALUES ($1, $2, $3, $4, $5)`,
			t.ID, p.Kind, p.ID, body, req.PhotoIDs); err != nil {
			return err
		}
		_, err = tx.Exec(r.Context(), `UPDATE support_tickets SET status = 'open', updated_at = now() WHERE id::text = $1`, t.ID)
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// closeMine closes the caller's ticket (as easy as opening it).
func (s *Service) closeMine(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	tag, err := s.Pool.Exec(r.Context(), `UPDATE support_tickets SET status = 'closed', resolved_at = coalesce(resolved_at, now()), updated_at = now()
		WHERE id::text = $1 AND user_id::text = $2 AND app = $3`, r.PathValue("id"), p.ID, p.Kind)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.WriteError(w, r, httpx.NotFound("Ticket not found."))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------------------------------------------------------------- the console

// queue lists tickets for support (?status=open&grievance=true&overdue=true).
func (s *Service) queue(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	status := q.Get("status")
	rows, err := s.Pool.Query(r.Context(), `SELECT `+ticketColumns+` FROM support_tickets WHERE ($1 = '' OR status = $1) AND (NOT $2 OR is_grievance)
		ORDER BY is_grievance DESC, priority = 'high' DESC, created_at LIMIT 200`, status, q.Get("grievance") == "true")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, scanTicket)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if q.Get("overdue") == "true" {
		kept := list[:0]
		for _, t := range list {
			if t.Overdue {
				kept = append(kept, t)
			}
		}
		list = kept
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"tickets": list})
}

// adminTicket shows a ticket with every message, internal notes included.
func (s *Service) adminTicket(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Pool.Query(r.Context(), `SELECT `+ticketColumns+` FROM support_tickets WHERE id::text = $1`, r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	t, err := pgx.CollectExactlyOneRow(rows, scanTicket)
	if db.IsNoRows(err) {
		httpx.WriteError(w, r, httpx.NotFound("Ticket not found."))
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	msgs, err := s.messages(r.Context(), t.ID, true)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ticket": t, "messages": msgs})
}

// reply is support answering (or adding an internal note). The first reply to a grievance
// acknowledges it. Body: {"body":"...","internal":false}.
func (s *Service) reply(w http.ResponseWriter, r *http.Request) {
	a := auth.MustPrincipal(r)
	var req struct {
		Body     string `json:"body"`
		Internal bool   `json:"internal"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	body := strings.TrimSpace(req.Body)
	if len([]rune(body)) < 1 || len([]rune(body)) > 3000 {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_message", "Write 1 to 3000 characters."))
		return
	}
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		var userID, app, code string
		err := tx.QueryRow(r.Context(), `SELECT user_id::text, app, code FROM support_tickets WHERE id::text = $1 FOR UPDATE`, r.PathValue("id")).Scan(&userID, &app, &code)
		if db.IsNoRows(err) {
			return httpx.NotFound("Ticket not found.")
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `INSERT INTO support_messages (ticket_id, author_type, author_id, body, internal) VALUES ($1, 'admin', $2, $3, $4)`,
			r.PathValue("id"), a.ID, body, req.Internal); err != nil {
			return err
		}
		if req.Internal {
			return nil
		}
		if _, err := tx.Exec(r.Context(), `UPDATE support_tickets SET status = CASE WHEN status = 'open' THEN 'waiting_customer' ELSE status END,
			acknowledged_at = coalesce(acknowledged_at, now()), assigned_to = CASE WHEN assigned_to = '' THEN $2 ELSE assigned_to END, updated_at = now()
			WHERE id::text = $1`, r.PathValue("id"), "admin:"+a.ID); err != nil {
			return err
		}
		return s.Notify.Send(r.Context(), tx, userID, app, notify.Note{Kind: "support.reply", Title: "Support replied", Body: "About ticket " + code + ".",
			Data: map[string]string{"ticket_id": r.PathValue("id"), "screen": "ticket"}, Collapse: "ticket:" + r.PathValue("id")})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// setStatus changes a ticket's status (resolved or closed records when). Body: {"status":"resolved"}.
func (s *Service) setStatus(w http.ResponseWriter, r *http.Request) {
	a := auth.MustPrincipal(r)
	var req struct {
		Status string `json:"status"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if !slices.Contains([]string{"open", "waiting_customer", "resolved", "closed"}, req.Status) {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_status", "open, waiting_customer, resolved or closed"))
		return
	}
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(r.Context(), `UPDATE support_tickets SET status = $2, updated_at = now(),
			resolved_at = CASE WHEN $2 IN ('resolved','closed') THEN coalesce(resolved_at, now()) ELSE NULL END,
			acknowledged_at = CASE WHEN $2 IN ('resolved','closed') THEN coalesce(acknowledged_at, now()) ELSE acknowledged_at END WHERE id::text = $1`,
			r.PathValue("id"), req.Status)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return httpx.NotFound("Ticket not found.")
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "ticket_" + req.Status, Entity: "support_ticket",
			EntityID: r.PathValue("id")})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// CheckDeadlines alerts the console (once per ticket) about grievances past a deadline. Returns
// how many were alerted.
func (s *Service) CheckDeadlines(ctx context.Context) (int, error) {
	rows, err := s.Pool.Query(ctx, `UPDATE support_tickets SET overdue_alerted = TRUE WHERE is_grievance AND NOT overdue_alerted AND status NOT IN ('resolved','closed')
		AND ((acknowledged_at IS NULL AND ack_due_at < now()) OR resolve_due_at < now()) RETURNING id::text, code`)
	if err != nil {
		return 0, err
	}
	type due struct{ id, code string }
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (due, error) {
		var d due
		return d, r.Scan(&d.id, &d.code)
	})
	if err != nil {
		return 0, err
	}
	for _, d := range list {
		s.RT.Publish(ctx, "admin:live", "grievance.overdue", map[string]any{"ticket_id": d.id, "code": d.code})
	}
	return len(list), nil
}

// listCanned lists canned replies.
func (s *Service) listCanned(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Pool.Query(r.Context(), `SELECT id, title, body_en, body_hi, body_mr FROM canned_replies WHERE is_active ORDER BY title`)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var id int64
		var title, en, hi, mr string
		err := row.Scan(&id, &title, &en, &hi, &mr)
		return map[string]any{"id": id, "title": title, "body_en": en, "body_hi": hi, "body_mr": mr}, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"canned": list})
}

// addCanned adds a canned reply. Body: title, body_en, body_hi, body_mr.
func (s *Service) addCanned(w http.ResponseWriter, r *http.Request) {
	a := auth.MustPrincipal(r)
	var req struct {
		Title  string `json:"title"`
		BodyEN string `json:"body_en"`
		BodyHI string `json:"body_hi"`
		BodyMR string `json:"body_mr"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var v httpx.Validator
	title := v.Text("title", req.Title, 2, 80)
	en := v.Text("body_en", req.BodyEN, 2, 2000)
	hi := v.Text("body_hi", req.BodyHI, 0, 2000)
	mr := v.Text("body_mr", req.BodyMR, 0, 2000)
	if err := v.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var id int64
	if err := s.Pool.QueryRow(r.Context(), `INSERT INTO canned_replies (title, body_en, body_hi, body_mr, created_by) VALUES ($1, $2, $3, $4, $5) RETURNING id`,
		title, en, hi, mr, "admin:"+a.ID).Scan(&id); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"id": id})
}

// ---------------------------------------------------------------- in-order chat

// phoneLike finds phone numbers typed into a message (10 or more digits, with spaces, dashes or
// a +91 in between).
var phoneLike = regexp.MustCompile(`(\+?\d[\d\s\-().]{8,}\d)`)

// HidePhones replaces anything that looks like a phone number (ten digits or more) with a note, so
// people never have to share numbers.
func HidePhones(text string) string {
	return phoneLike.ReplaceAllStringFunc(text, func(m string) string {
		digits := 0
		for _, r := range m {
			if r >= '0' && r <= '9' {
				digits++
			}
		}
		if digits >= 10 {
			return "[number hidden]"
		}
		return m
	})
}

// chatRole returns the caller's role on an order's chat ("" = not part of it, or the order is not
// live): the customer, the assigned pilot, or the store's staff.
func (s *Service) chatRole(ctx context.Context, p auth.Principal, orderID string) (string, error) {
	var status, customer, store string
	var pilot *string
	err := s.Pool.QueryRow(ctx, `SELECT status, user_id::text, coalesce(store_id::text, ''), pilot_id::text FROM orders WHERE id::text = $1`, orderID).
		Scan(&status, &customer, &store, &pilot)
	if db.IsNoRows(err) {
		return "", httpx.NotFound("Order not found.")
	}
	if err != nil {
		return "", err
	}
	role := ""
	switch {
	case p.Kind == auth.KindCustomer && p.ID == customer:
		role = "customer"
	case p.Kind == auth.KindPilot && pilot != nil && *pilot == p.ID:
		role = "pilot"
	case p.Kind == auth.KindPartner && store != "" && p.StoreID == store:
		role = "store"
	}
	if role == "" {
		return "", httpx.NotFound("Order not found.")
	}
	if !slices.Contains([]string{"placed", "accepted", "packing", "ready", "started", "picked_up", "arriving"}, status) {
		return role, httpx.Conflict("chat_closed", "The chat closes when the order is finished. Open a support ticket for help.")
	}
	return role, nil
}

// chatList shows an order's chat to its people (also after the order ended, to read).
func (s *Service) chatList(w http.ResponseWriter, r *http.Request) {
	if _, err := s.chatRole(r.Context(), auth.MustPrincipal(r), r.PathValue("id")); err != nil {
		var he *httpx.Error
		if !asHTTP(err, &he) || he.Code != "chat_closed" {
			httpx.WriteError(w, r, err)
			return
		}
	}
	rows, err := s.Pool.Query(r.Context(), `SELECT id, sender_role, body, created_at FROM order_chat WHERE order_id::text = $1 ORDER BY id LIMIT 500`, r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var id int64
		var role, body string
		var at time.Time
		err := row.Scan(&id, &role, &body, &at)
		return map[string]any{"id": id, "from": role, "body": body, "at": at}, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"messages": list})
}

// asHTTP reports whether err is an *httpx.Error.
func asHTTP(err error, target **httpx.Error) bool {
	he, ok := err.(*httpx.Error)
	if ok {
		*target = he
	}
	return ok
}

// chatSend sends a chat message on a live order (phone numbers are hidden). Body: {"body":"..."}.
func (s *Service) chatSend(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var req struct {
		Body string `json:"body"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	body := HidePhones(strings.TrimSpace(req.Body))
	if len([]rune(body)) < 1 || len([]rune(body)) > 1000 {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_message", "Write 1 to 1000 characters."))
		return
	}
	role, err := s.chatRole(r.Context(), p, r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if !s.Limiter.Allow(r.Context(), "chat:"+p.ID, 120, time.Hour) {
		httpx.WriteError(w, r, httpx.TooMany("Please wait a little before sending more."))
		return
	}
	var id int64
	if err := s.Pool.QueryRow(r.Context(), `INSERT INTO order_chat (order_id, sender_role, sender_id, body) VALUES ($1, $2, $3, $4) RETURNING id`,
		r.PathValue("id"), role, p.ID, body).Scan(&id); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	msg := map[string]any{"id": id, "order_id": r.PathValue("id"), "from": role, "body": body}
	// The customer and pilot follow the order channel; the store follows its own channel.
	s.RT.Publish(r.Context(), "order:"+r.PathValue("id"), "chat.message", msg)
	var store string
	_ = s.Pool.QueryRow(r.Context(), `SELECT coalesce(store_id::text, '') FROM orders WHERE id::text = $1`, r.PathValue("id")).Scan(&store)
	if store != "" {
		s.RT.Publish(r.Context(), "store:"+store, "chat.message", msg)
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"message": msg})
}
