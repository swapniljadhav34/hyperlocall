package studio

// Previews: the Studio renders an unsaved body exactly as the screen API would (at a chosen point,
// language and app version), and a preview link lets a phone open a doc's working copy for 30
// minutes (header X-Studio-Preview on the screen API).

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
)

// PreviewIn is the body of POST preview.
type PreviewIn struct {
	DocKind     string  `json:"doc_kind"`
	Slug        string  `json:"slug"`
	TenantScope string  `json:"tenant_scope"`
	Body        DocBody `json:"body"`
	Lat         float64 `json:"lat"`
	Lng         float64 `json:"lng"`
	// Lang is en, hi or mr.
	Lang string `json:"lang"`
}

// previewWith answers POST preview: the rendered screen with every block hydrated.
func (s *Service) previewWith(w http.ResponseWriter, r *http.Request, f *docFilter) {
	var in PreviewIn
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.TenantScope == "" {
		in.TenantScope = ScopeGlobal
	}
	if f != nil {
		in.TenantScope = f.scope
	}
	if in.Lat < -90 || in.Lat > 90 || in.Lng < -180 || in.Lng > 180 || (in.Lat == 0 && in.Lng == 0) {
		httpx.WriteError(w, r, httpx.BadRequest("location_required", "Pick a point to preview at."))
		return
	}
	keys, err := s.serviceKeys(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := Validate(in.DocKind, in.Slug, in.TenantScope, &in.Body, keys); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if f != nil && !f.allows(Doc{TenantScope: in.TenantScope, DocKind: in.DocKind}) {
		httpx.WriteError(w, r, httpx.Forbidden("Stores preview their own store page only."))
		return
	}
	c, err := s.CompileBody(r.Context(), in.DocKind, in.TenantScope, in.Slug, in.Body)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	v, err := s.viewerAt(r.Context(), in.Lat, in.Lng, langOf(in.Lang))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	v.preview = true // the Studio sees every block, whatever its "When" says
	scr, err := s.render(r.Context(), v, c, len(c.Blocks), nil)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"screen": scr})
}

// previewLinkWith answers POST docs/{id}/preview-link: a token the phone sends as X-Studio-Preview.
func (s *Service) previewLinkWith(w http.ResponseWriter, r *http.Request, f *docFilter) {
	d, err := loadDoc(r.Context(), s.Pool, r.PathValue("id"))
	if err == nil && !f.allows(d) {
		err = httpx.NotFound("Page not found.")
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	token := hex.EncodeToString(raw)
	until := time.Now().Add(previewFor)
	err = db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `DELETE FROM studio_preview_tokens WHERE expires_at < now()`); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `INSERT INTO studio_preview_tokens (token, doc_id, expires_at) VALUES ($1, $2::uuid, $3)`,
			hashToken(token), d.ID, until); err != nil {
			return err
		}
		return s.logAction(r, tx, "preview_link", d, nil)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	path := "/v1/screens/" + d.Slug
	if d.TenantScope != ScopeGlobal {
		path = "/v1/stores/" + d.TenantScope + "/screens/" + d.Slug
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"token": token, "expires_at": until, "path": path, "header": "X-Studio-Preview"})
}

// previewCompiled compiles the working copy a preview token opens (it must be for this page).
func (s *Service) previewCompiled(ctx context.Context, token, scope, slug string) (*Compiled, error) {
	if len(token) != 48 {
		return nil, httpx.Forbidden("This preview link is not valid.")
	}
	var docID string
	err := s.Pool.QueryRow(ctx, `SELECT doc_id::text FROM studio_preview_tokens WHERE token = $1 AND expires_at > now()`,
		hashToken(token)).Scan(&docID)
	if db.IsNoRows(err) {
		return nil, httpx.Forbidden("This preview link has expired.")
	}
	if err != nil {
		return nil, err
	}
	d, err := loadDoc(ctx, s.Pool, docID)
	if err != nil {
		return nil, err
	}
	if d.TenantScope != scope || d.Slug != slug {
		return nil, httpx.Forbidden("This preview link is for another page.")
	}
	return s.CompileBody(ctx, d.DocKind, d.TenantScope, d.Slug, d.Body())
}

// hashToken is how preview tokens are stored (never in the clear).
func hashToken(t string) string {
	sum := sha256.Sum256([]byte(t))
	return hex.EncodeToString(sum[:])
}
