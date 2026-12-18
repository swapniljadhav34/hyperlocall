package studio

// Templates (saved starting points for a page) and the festival calendar the Studio plans with.

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/perms"
)

// templateRoutes registers the template and calendar routes.
func (s *Service) templateRoutes(mux *http.ServeMux) {
	read := perms.AdminRoute(s.Tokens, perms.AdminReadOnly)
	look := perms.AdminRoute(s.Tokens, perms.AdminLookEdit)
	const p = "/v1/admin/studio/"
	mux.Handle("GET "+p+"templates", read(http.HandlerFunc(s.listTemplates)))
	mux.Handle("POST "+p+"templates", look(http.HandlerFunc(s.saveTemplate)))
	mux.Handle("DELETE "+p+"templates/{id}", look(http.HandlerFunc(s.deleteTemplate)))
	mux.Handle("POST "+p+"templates/{id}/use", look(http.HandlerFunc(s.useTemplate)))
	mux.Handle("GET "+p+"calendar", read(http.HandlerFunc(s.listCalendar)))
	mux.Handle("POST "+p+"calendar", look(http.HandlerFunc(s.saveCalendar)))
	mux.Handle("PATCH "+p+"calendar/{id}", look(http.HandlerFunc(s.saveCalendar)))
	mux.Handle("DELETE "+p+"calendar/{id}", look(http.HandlerFunc(s.deleteCalendar)))
}

// Template is a saved starting point for a page: a doc kind and a body.
type Template struct {
	ID         string          `json:"id"`
	Name       string          `json:"name"`
	DocKind    string          `json:"doc_kind"`
	Body       json.RawMessage `json:"body,omitempty"`
	PreviewURL string          `json:"preview_url,omitempty"`
	CreatedAt  time.Time       `json:"created_at"`
}

// listTemplates answers GET templates?doc_kind=.
func (s *Service) listTemplates(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Pool.Query(r.Context(), `SELECT id::text, name, doc_kind, preview_url, created_at FROM studio_templates
		WHERE ($1 = '' OR doc_kind = $1) ORDER BY created_at DESC LIMIT 200`, r.URL.Query().Get("doc_kind"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Template, error) {
		var t Template
		return t, row.Scan(&t.ID, &t.Name, &t.DocKind, &t.PreviewURL, &t.CreatedAt)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if out == nil {
		out = []Template{}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"templates": out})
}

// saveTemplate answers POST templates {name, doc_id, preview_url?}: saves a doc's body as a template.
func (s *Service) saveTemplate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name       string `json:"name"`
		DocID      string `json:"doc_id"`
		PreviewURL string `json:"preview_url"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	val := &httpx.Validator{}
	name := val.Text("name", in.Name, 2, 80)
	if in.PreviewURL != "" {
		val.URL("preview_url", in.PreviewURL)
	}
	if err := val.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	_, by := actorOf(r)
	var id string
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		d, err := loadDoc(r.Context(), tx, in.DocID)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(r.Context(), `INSERT INTO studio_templates (name, doc_kind, doc, preview_url, created_by) VALUES ($1, $2, $3, $4, $5)
			RETURNING id::text`, name, d.DocKind, rawJSON(d.Body()), in.PreviewURL, by).Scan(&id); err != nil {
			return err
		}
		return s.logAction(r, tx, "save_template", d, map[string]any{"template": id, "name": name})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"id": id})
}

// deleteTemplate answers DELETE templates/{id}.
func (s *Service) deleteTemplate(w http.ResponseWriter, r *http.Request) {
	if _, err := s.Pool.Exec(r.Context(), `DELETE FROM studio_templates WHERE id::text = $1`, r.PathValue("id")); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	a, _ := actorOf(r)
	_ = audit.Log(r.Context(), s.Pool, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "delete", Entity: "studio_template",
		EntityID: r.PathValue("id")})
	w.WriteHeader(http.StatusNoContent)
}

// useTemplate answers POST templates/{id}/use {slug, tenant_scope?, name?}: a new DRAFT from the template.
func (s *Service) useTemplate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Slug        string `json:"slug"`
		TenantScope string `json:"tenant_scope"`
		Name        string `json:"name"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var kind, name string
	var body []byte
	if err := s.Pool.QueryRow(r.Context(), `SELECT doc_kind, name, doc FROM studio_templates WHERE id::text = $1`, r.PathValue("id")).
		Scan(&kind, &name, &body); err != nil {
		if db.IsNoRows(err) {
			err = httpx.NotFound("Template not found.")
		}
		httpx.WriteError(w, r, err)
		return
	}
	c := CreateIn{Slug: in.Slug, DocKind: kind, TenantScope: in.TenantScope}
	if err := json.Unmarshal(body, &c.DocBody); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if c.TenantScope == "" {
		c.TenantScope = ScopeGlobal
	}
	c.Name = name
	if in.Name != "" {
		c.Name = in.Name
	}
	d, err := s.create(r.Context(), r, c)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"doc": d})
}

// CalendarDay is one festival or event on the campaign calendar.
type CalendarDay struct {
	ID       string `json:"id"`
	CityID   *int64 `json:"city_id,omitempty"`
	Name     string `json:"name"`
	DateFrom string `json:"date_from"`
	DateTo   string `json:"date_to"`
	Notes    string `json:"notes"`
}

func (s *Service) listCalendar(w http.ResponseWriter, r *http.Request) {
	from := r.URL.Query().Get("from")
	if from == "" {
		from = time.Now().AddDate(0, -1, 0).Format(time.DateOnly)
	}
	rows, err := s.Pool.Query(r.Context(), `SELECT id::text, city_id, name, to_char(date_from, 'YYYY-MM-DD'), to_char(date_to, 'YYYY-MM-DD'), notes
		FROM campaign_calendar WHERE date_to >= $1::date ORDER BY date_from, name LIMIT 500`, from)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (CalendarDay, error) {
		var c CalendarDay
		return c, row.Scan(&c.ID, &c.CityID, &c.Name, &c.DateFrom, &c.DateTo, &c.Notes)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if out == nil {
		out = []CalendarDay{}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"days": out})
}

// saveCalendar answers POST calendar and PATCH calendar/{id} {city_id?, name, date_from, date_to, notes}.
func (s *Service) saveCalendar(w http.ResponseWriter, r *http.Request) {
	var in CalendarDay
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	val := &httpx.Validator{}
	in.Name = val.Text("name", in.Name, 2, 80)
	from, err1 := time.Parse(time.DateOnly, in.DateFrom)
	to, err2 := time.Parse(time.DateOnly, in.DateTo)
	val.Check(err1 == nil && err2 == nil && !to.Before(from), "date_to", "dates are YYYY-MM-DD and the end is not before the start")
	val.Check(len(in.Notes) <= 500, "notes", "at most 500 letters")
	if err := val.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	id := r.PathValue("id")
	var err error
	if id == "" {
		err = s.Pool.QueryRow(r.Context(), `INSERT INTO campaign_calendar (city_id, name, date_from, date_to, notes) VALUES ($1, $2, $3, $4, $5) RETURNING id::text`,
			in.CityID, in.Name, from, to, in.Notes).Scan(&id)
	} else {
		_, err = s.Pool.Exec(r.Context(), `UPDATE campaign_calendar SET city_id = $2, name = $3, date_from = $4, date_to = $5, notes = $6 WHERE id::text = $1`,
			id, in.CityID, in.Name, from, to, in.Notes)
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	a, _ := actorOf(r)
	_ = audit.Log(r.Context(), s.Pool, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "save", Entity: "campaign_calendar", EntityID: id, After: in})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"id": id})
}

func (s *Service) deleteCalendar(w http.ResponseWriter, r *http.Request) {
	if _, err := s.Pool.Exec(r.Context(), `DELETE FROM campaign_calendar WHERE id::text = $1`, r.PathValue("id")); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	a, _ := actorOf(r)
	_ = audit.Log(r.Context(), s.Pool, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "delete", Entity: "campaign_calendar", EntityID: r.PathValue("id")})
	w.WriteHeader(http.StatusNoContent)
}
