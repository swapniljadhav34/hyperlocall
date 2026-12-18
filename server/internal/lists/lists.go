package lists

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/jobs"
	"hyperlocall/internal/perms"
)

// JobRefresh re-runs lists that are due.
const JobRefresh = "lists.refresh"

// Service serves saved lists to the Control room and to partners.
type Service struct {
	Pool       *pgxpool.Pool
	Tokens     *auth.Tokens
	TrustProxy bool
	// Changed is called after a list's items change (to clear page caches); may be nil.
	Changed func(ctx context.Context)
}

// RegisterJobs adds the refresh job.
func (s *Service) RegisterJobs(w *jobs.Worker) []jobs.Periodic {
	w.Handle(JobRefresh, func(ctx context.Context, _ json.RawMessage) error { return s.RefreshDue(ctx) })
	return []jobs.Periodic{{Kind: JobRefresh, Every: time.Minute}}
}

// Routes registers the admin and partner list routes.
func (s *Service) Routes(mux *http.ServeMux) {
	edit := perms.AdminRoute(s.Tokens, perms.AdminPromoEdit)
	view := perms.AdminRoute(s.Tokens, perms.AdminReadOnly)
	partner := s.Tokens.Require([]string{auth.KindPartner})
	mux.Handle("GET /v1/admin/lists", view(http.HandlerFunc(s.list)))
	mux.Handle("POST /v1/admin/lists", edit(http.HandlerFunc(s.create)))
	mux.Handle("PATCH /v1/admin/lists/{id}", edit(http.HandlerFunc(s.update)))
	mux.Handle("DELETE /v1/admin/lists/{id}", edit(http.HandlerFunc(s.remove)))
	mux.Handle("POST /v1/admin/lists/preview", edit(http.HandlerFunc(s.preview)))
	mux.Handle("POST /v1/admin/lists/{id}/run", edit(http.HandlerFunc(s.run)))
	mux.Handle("GET /v1/partner/lists", partner(http.HandlerFunc(s.list)))
	mux.Handle("POST /v1/partner/lists", partner(http.HandlerFunc(s.create)))
	mux.Handle("PATCH /v1/partner/lists/{id}", partner(http.HandlerFunc(s.update)))
	mux.Handle("DELETE /v1/partner/lists/{id}", partner(http.HandlerFunc(s.remove)))
	mux.Handle("POST /v1/partner/lists/preview", partner(http.HandlerFunc(s.preview)))
}

// List is one saved list.
type List struct {
	ID             string          `json:"id"`
	Name           string          `json:"name"`
	Owner          string          `json:"owner"`
	StoreID        *string         `json:"store_id,omitempty"`
	Mode           string          `json:"mode"`
	Spec           json.RawMessage `json:"spec"`
	SQL            string          `json:"sql,omitempty"`
	RefreshMinutes int             `json:"refresh_minutes"`
	LastRunAt      *time.Time      `json:"last_run_at,omitempty"`
	LastCount      int             `json:"last_count"`
	LastError      string          `json:"last_error,omitempty"`
	Status         string          `json:"status"`
}

// In is a create or update body.
type In struct {
	Name           *string          `json:"name"`
	Mode           *string          `json:"mode"`
	Spec           *json.RawMessage `json:"spec"`
	SQL            *string          `json:"sql"`
	RefreshMinutes *int             `json:"refresh_minutes"`
	Status         *string          `json:"status"`
}

// who is the caller's scope: an admin (owner = may use SQL) or a store.
type who struct {
	admin, owner bool
	storeID      string
	actor        audit.Actor
}

func caller(r *http.Request) (who, error) {
	p := auth.MustPrincipal(r)
	if p.Kind == auth.KindAdmin {
		return who{admin: true, owner: p.Role == auth.RoleOwner, actor: p.Actor()}, nil
	}
	if err := perms.RequireStoreRole(p, perms.RoleOwner, perms.RoleManager); err != nil {
		return who{}, err
	}
	return who{storeID: p.StoreID, actor: p.Actor()}, nil
}

const listCols = `id::text, name, owner, store_id::text, mode, spec, sql, refresh_minutes, last_run_at, last_count, last_error, status`

func scanList(row pgx.CollectableRow) (List, error) {
	var l List
	err := row.Scan(&l.ID, &l.Name, &l.Owner, &l.StoreID, &l.Mode, &l.Spec, &l.SQL, &l.RefreshMinutes, &l.LastRunAt, &l.LastCount, &l.LastError, &l.Status)
	return l, err
}

func (s *Service) list(w http.ResponseWriter, r *http.Request) {
	c, err := caller(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var rows pgx.Rows
	if c.admin {
		rows, err = s.Pool.Query(r.Context(), `SELECT `+listCols+` FROM saved_lists ORDER BY owner, name`)
	} else {
		rows, err = s.Pool.Query(r.Context(), `SELECT `+listCols+` FROM saved_lists WHERE store_id = $1::uuid ORDER BY name`, c.storeID)
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := pgx.CollectRows(rows, scanList)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if out == nil {
		out = []List{}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"lists": out, "sql_allowed": c.owner})
}

// check validates a list body for the caller.
func check(c who, mode string, spec json.RawMessage, sql string) error {
	switch mode {
	case "visual":
		var sp Spec
		if err := json.Unmarshal(spec, &sp); err != nil {
			return httpx.Unprocessable("bad_spec", "The list's filters are not valid.")
		}
		if !c.admin && len(sp.StoreIDs) > 0 {
			return httpx.Unprocessable("bad_spec", "A store's list holds only its own products.")
		}
		if _, _, err := Compile(sp, c.storeID); err != nil {
			return httpx.Unprocessable("bad_spec", err.Error())
		}
	case "sql":
		if !c.owner {
			return httpx.Forbidden("Only the owner may write SQL lists.")
		}
		if err := CheckSQL(sql); err != nil {
			return httpx.Unprocessable("bad_sql", err.Error())
		}
	default:
		return httpx.Unprocessable("bad_mode", "Choose visual or sql.")
	}
	return nil
}

func (s *Service) create(w http.ResponseWriter, r *http.Request) {
	c, err := caller(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var in In
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	val := &httpx.Validator{}
	name := ""
	if in.Name != nil {
		name = val.Text("name", *in.Name, 2, 80)
	} else {
		val.Check(false, "name", "is required")
	}
	if err := val.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	mode, spec, sql, refresh := "visual", json.RawMessage(`{}`), "", 30
	if in.Mode != nil {
		mode = *in.Mode
	}
	if in.Spec != nil {
		spec = *in.Spec
	}
	if in.SQL != nil {
		sql = strings.TrimSpace(*in.SQL)
	}
	if in.RefreshMinutes != nil {
		refresh = min(max(*in.RefreshMinutes, 5), 10080)
	}
	if err := check(c, mode, spec, sql); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	owner := "admin"
	var store *string
	if !c.admin {
		owner, store = "store", &c.storeID
	}
	var id string
	err = db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `INSERT INTO saved_lists (name, owner, store_id, mode, spec, sql, refresh_minutes, created_by)
			VALUES ($1, $2, $3::uuid, $4, $5, $6, $7, $8) RETURNING id::text`, name, owner, store, mode, spec, sql, refresh, c.actor.ID).Scan(&id); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: c.actor, IP: httpx.ClientIP(r, s.TrustProxy), Action: "create", Entity: "saved_list", EntityID: id,
			After: map[string]any{"name": name, "mode": mode, "spec": spec, "sql": sql}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	n, runErr := s.Run(r.Context(), id)
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"id": id, "count": n, "error": errText(runErr)})
}

// owned loads a list the caller may change.
func (s *Service) owned(ctx context.Context, c who, id string) (List, error) {
	rows, err := s.Pool.Query(ctx, `SELECT `+listCols+` FROM saved_lists WHERE id::text = $1`, id)
	if err != nil {
		return List{}, err
	}
	l, err := pgx.CollectExactlyOneRow(rows, scanList)
	if db.IsNoRows(err) || (err == nil && !c.admin && (l.StoreID == nil || *l.StoreID != c.storeID)) {
		return List{}, httpx.NotFound("List not found.")
	}
	if err == nil && l.Mode == "sql" && !c.owner {
		return List{}, httpx.Forbidden("Only the owner may change SQL lists.")
	}
	return l, err
}

func (s *Service) update(w http.ResponseWriter, r *http.Request) {
	c, err := caller(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	l, err := s.owned(r.Context(), c, r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var in In
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	before := l
	val := &httpx.Validator{}
	if in.Name != nil {
		l.Name = val.Text("name", *in.Name, 2, 80)
	}
	if in.Mode != nil {
		l.Mode = *in.Mode
	}
	if in.Spec != nil {
		l.Spec = *in.Spec
	}
	if in.SQL != nil {
		l.SQL = strings.TrimSpace(*in.SQL)
	}
	if in.RefreshMinutes != nil {
		l.RefreshMinutes = min(max(*in.RefreshMinutes, 5), 10080)
	}
	if in.Status != nil {
		val.Check(*in.Status == "active" || *in.Status == "paused", "status", "active or paused")
		l.Status = *in.Status
	}
	if err := val.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := check(c, l.Mode, l.Spec, l.SQL); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	err = db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `UPDATE saved_lists SET name = $2, mode = $3, spec = $4, sql = $5, refresh_minutes = $6, status = $7, updated_at = now()
			WHERE id::text = $1`, l.ID, l.Name, l.Mode, l.Spec, l.SQL, l.RefreshMinutes, l.Status); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: c.actor, IP: httpx.ClientIP(r, s.TrustProxy), Action: "update", Entity: "saved_list", EntityID: l.ID,
			Before: before, After: l})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	n, runErr := s.Run(r.Context(), l.ID)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"id": l.ID, "count": n, "error": errText(runErr)})
}

func (s *Service) remove(w http.ResponseWriter, r *http.Request) {
	c, err := caller(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	l, err := s.owned(r.Context(), c, r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	err = db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `DELETE FROM saved_lists WHERE id::text = $1`, l.ID); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: c.actor, IP: httpx.ClientIP(r, s.TrustProxy), Action: "delete", Entity: "saved_list", EntityID: l.ID, Before: l})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// PreviewItem is one product in a preview.
type PreviewItem struct {
	ProductID  string `json:"product_id"`
	OfferID    string `json:"offer_id,omitempty"`
	Name       string `json:"name"`
	PricePaise int64  `json:"price_paise"`
}

// preview runs a spec or SQL without saving: the count, the first 20 products and any error.
func (s *Service) preview(w http.ResponseWriter, r *http.Request) {
	c, err := caller(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var in In
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	mode, spec, sql := "visual", json.RawMessage(`{}`), ""
	if in.Mode != nil {
		mode = *in.Mode
	}
	if in.Spec != nil {
		spec = *in.Spec
	}
	if in.SQL != nil {
		sql = *in.SQL
	}
	if err := check(c, mode, spec, sql); err != nil {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"count": 0, "products": []PreviewItem{}, "error": errMessage(err)})
		return
	}
	ids, err := s.query(r.Context(), mode, spec, sql, c.storeID)
	if err != nil {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"count": 0, "products": []PreviewItem{}, "error": errMessage(err)})
		return
	}
	first := ids[:min(len(ids), 20)]
	products := make([]PreviewItem, 0, len(first))
	for _, it := range first {
		p := PreviewItem{ProductID: it.product}
		if it.offer != nil {
			p.OfferID = *it.offer
		}
		_ = s.Pool.QueryRow(r.Context(), `SELECT p.name, coalesce((SELECT min(f.effective_price_paise) FROM listing_facts f WHERE f.product_id = p.id
			AND ($2 = '' OR f.offer_id::text = $2)), 0) FROM products p WHERE p.id::text = $1`, it.product, p.OfferID).Scan(&p.Name, &p.PricePaise)
		products = append(products, p)
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"count": len(ids), "products": products, "error": ""})
}

func (s *Service) run(w http.ResponseWriter, r *http.Request) {
	c, err := caller(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	l, err := s.owned(r.Context(), c, r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	n, runErr := s.Run(r.Context(), l.ID)
	_ = audit.Log(r.Context(), s.Pool, audit.Entry{Actor: c.actor, IP: httpx.ClientIP(r, s.TrustProxy), Action: "run", Entity: "saved_list", EntityID: l.ID,
		Details: map[string]any{"count": n, "error": errText(runErr)}})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"id": l.ID, "count": n, "error": errText(runErr)})
}

type item struct {
	product string
	offer   *string
}

// ErrNoRole is returned for SQL lists when the database has no hl_query role.
var ErrNoRole = httpx.Unprocessable("sql_off", "SQL mode needs the hl_query role")

// query runs a list's query and returns its products in order.
func (s *Service) query(ctx context.Context, mode string, spec json.RawMessage, sql, storeID string) ([]item, error) {
	var out []item
	err := db.WithTx(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SET TRANSACTION READ ONLY`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SET LOCAL statement_timeout = '2s'`); err != nil {
			return err
		}
		var rows pgx.Rows
		var err error
		if mode == "sql" {
			var member bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'hl_query') AND pg_has_role(current_user, 'hl_query', 'MEMBER')`).Scan(&member); err != nil {
				return err
			}
			if !member {
				return ErrNoRole
			}
			if _, err := tx.Exec(ctx, `SET LOCAL ROLE hl_query`); err != nil {
				return ErrNoRole
			}
			rows, err = tx.Query(ctx, WrapSQL(sql, HasOfferCol(sql)))
		} else {
			var sp Spec
			if err := json.Unmarshal(spec, &sp); err != nil {
				return err
			}
			q, args, cerr := Compile(sp, storeID)
			if cerr != nil {
				return cerr
			}
			rows, err = tx.Query(ctx, q, args...)
		}
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (item, error) {
			var it item
			err := row.Scan(&it.product, &it.offer)
			return it, err
		})
		return err
	})
	return out, err
}

// Run re-runs one list into saved_list_items and records the outcome.
func (s *Service) Run(ctx context.Context, id string) (int, error) {
	var mode, sql string
	var spec json.RawMessage
	var store *string
	if err := s.Pool.QueryRow(ctx, `SELECT mode, spec, sql, store_id::text FROM saved_lists WHERE id::text = $1`, id).Scan(&mode, &spec, &sql, &store); err != nil {
		return 0, err
	}
	storeID := ""
	if store != nil {
		storeID = *store
	}
	items, qerr := s.query(ctx, mode, spec, sql, storeID)
	err := db.WithTx(ctx, s.Pool, func(tx pgx.Tx) error {
		if qerr != nil {
			_, err := tx.Exec(ctx, `UPDATE saved_lists SET last_run_at = now(), last_error = left($2, 500) WHERE id::text = $1`, id, errMessage(qerr))
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM saved_list_items WHERE list_id::text = $1`, id); err != nil {
			return err
		}
		seen := map[string]bool{}
		rank := 0
		for _, it := range items {
			key := it.product
			if it.offer != nil {
				key += "/" + *it.offer
			}
			if seen[key] {
				continue
			}
			seen[key] = true
			rank++
			if _, err := tx.Exec(ctx, `INSERT INTO saved_list_items (list_id, product_id, offer_id, rank) VALUES ($1::uuid, $2::uuid, $3::uuid, $4)`,
				id, it.product, it.offer, rank); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `UPDATE saved_lists SET last_run_at = now(), last_count = $2, last_error = '' WHERE id::text = $1`, id, rank)
		return err
	})
	if err != nil {
		return 0, err
	}
	if qerr != nil {
		return 0, qerr
	}
	if s.Changed != nil {
		s.Changed(ctx)
	}
	return len(items), nil
}

// RefreshDue re-runs active lists whose refresh time has come.
func (s *Service) RefreshDue(ctx context.Context) error {
	rows, err := s.Pool.Query(ctx, `SELECT id::text FROM saved_lists WHERE status = 'active'
		AND (last_run_at IS NULL OR last_run_at < now() - make_interval(mins => refresh_minutes)) ORDER BY last_run_at NULLS FIRST LIMIT 20`)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, id := range ids {
		_, _ = s.Run(ctx, id) // a failing list records its own error
	}
	return nil
}

// Items returns a list's product and offer ids in order (pages read these, never the query).
func Items(ctx context.Context, q db.Querier, listID string, limit int) ([]string, error) {
	rows, err := q.Query(ctx, `SELECT product_id::text FROM saved_list_items WHERE list_id::text = $1 ORDER BY rank LIMIT $2`, listID, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return errMessage(err)
}

// errMessage is a plain message for an error (an httpx error's message, or the database's).
func errMessage(err error) string {
	if he, ok := err.(*httpx.Error); ok {
		return he.Message
	}
	msg := err.Error()
	if i := strings.Index(msg, "(SQLSTATE"); i > 0 {
		msg = strings.TrimSpace(msg[:i])
	}
	return msg
}
