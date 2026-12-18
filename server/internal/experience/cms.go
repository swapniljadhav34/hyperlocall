package experience

// The console's texts in English, Hindi and Marathi. Every change is audited. The top tab strip,
// banners and heroes are Studio docs (package studio).

import (
	"net/http"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/perms"
)

// cmsRoutes registers the content endpoints.
func (s *Service) cmsRoutes(mux *http.ServeMux) {
	look := perms.AdminRoute(s.Tokens, perms.AdminLookEdit)
	read := perms.AdminRoute(s.Tokens, perms.AdminReadOnly)
	mux.Handle("GET /v1/admin/texts", read(http.HandlerFunc(s.listTexts)))
	mux.Handle("PUT /v1/admin/texts/{key}", look(http.HandlerFunc(s.saveText)))
}

// listTexts lists every editable text.
func (s *Service) listTexts(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Pool.Query(r.Context(), `SELECT key, en, hi, mr, updated_at FROM texts ORDER BY key`)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var key, en, hi, mr string
		var at time.Time
		err := row.Scan(&key, &en, &hi, &mr, &at)
		return map[string]any{"key": key, "en": en, "hi": hi, "mr": mr, "updated_at": at}, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"texts": list})
}

// textKey is an editable text's key.
var textKey = regexp.MustCompile(`^[a-z0-9_.]{2,80}$`)

// saveText adds or changes a text in the three languages. Body: {"en":"...","hi":"...","mr":"..."}.
func (s *Service) saveText(w http.ResponseWriter, r *http.Request) {
	a := auth.MustPrincipal(r)
	var req struct {
		EN string `json:"en"`
		HI string `json:"hi"`
		MR string `json:"mr"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var v httpx.Validator
	v.Check(textKey.MatchString(r.PathValue("key")), "key", "letters, digits, dots and underscores")
	en := v.Text("en", req.EN, 1, 500)
	hi := v.Text("hi", req.HI, 0, 500)
	mr := v.Text("mr", req.MR, 0, 500)
	if err := v.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `INSERT INTO texts (key, en, hi, mr, updated_by) VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (key) DO UPDATE SET en = EXCLUDED.en, hi = EXCLUDED.hi, mr = EXCLUDED.mr, updated_by = EXCLUDED.updated_by, updated_at = now()`,
			r.PathValue("key"), en, hi, mr, "admin:"+a.ID); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "save_text", Entity: "text", EntityID: r.PathValue("key")})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	s.Changed(r.Context())
	w.WriteHeader(http.StatusNoContent)
}
