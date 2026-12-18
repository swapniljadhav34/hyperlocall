// Package mascot is the mascot library: the pose keys the apps know, and the admin's replacements.
// The apps bundle every pose (exact images cut from the brand sheets). GET /v1/mascot tells them
// which poses an admin has replaced or added, so the mascot can change without an app release.
package mascot

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/media"
	"hyperlocall/internal/perms"
)

// Service serves the mascot manifest and the admin library.
type Service struct {
	Pool       *pgxpool.Pool
	Tokens     *auth.Tokens
	Media      *media.Service
	TrustProxy bool
}

// KeyRe is a pose key.
var KeyRe = regexp.MustCompile(`^[a-z0-9_]{2,40}$`)

// Pose is one pose in the manifest. URL and URL1080 are empty for a bundled pose.
type Pose struct {
	URL     string `json:"url,omitempty"`
	URL1080 string `json:"url_1080,omitempty"`
	Recolor bool   `json:"recolor"`
	// Bundled is true when the app's own copy is used.
	Bundled bool `json:"bundled"`
}

// Manifest is GET /v1/mascot.
type Manifest struct {
	Version int64           `json:"version"`
	Poses   map[string]Pose `json:"poses"`
}

// Row is a pose as the console sees it.
type Row struct {
	Key       string      `json:"key"`
	MediaID   *string     `json:"media_id,omitempty"`
	Media     *media.View `json:"media,omitempty"`
	Recolor   bool        `json:"recolor"`
	Sort      int         `json:"sort"`
	Bundled   bool        `json:"bundled"`
	UpdatedBy string      `json:"updated_by"`
}

// Routes registers the public manifest and the admin library.
func (s *Service) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/mascot", s.manifest)
	read := perms.AdminRoute(s.Tokens, perms.AdminReadOnly)
	look := perms.AdminRoute(s.Tokens, perms.AdminLookEdit)
	mux.Handle("GET /v1/admin/mascot", read(http.HandlerFunc(s.list)))
	mux.Handle("PUT /v1/admin/mascot/{key}", look(http.HandlerFunc(s.put)))
	mux.Handle("DELETE /v1/admin/mascot/{key}", look(http.HandlerFunc(s.reset)))
}

// Load builds the manifest.
func (s *Service) Load(ctx context.Context) (Manifest, error) {
	m := Manifest{Poses: map[string]Pose{}}
	if err := s.Pool.QueryRow(ctx, `SELECT version FROM mascot_manifest`).Scan(&m.Version); err != nil {
		return m, err
	}
	rows, err := s.rows(ctx)
	if err != nil {
		return m, err
	}
	for _, r := range rows {
		p := Pose{Recolor: r.Recolor, Bundled: r.Media == nil}
		if r.Media != nil {
			p.URL = r.Media.URL
			if u, ok := r.Media.Sizes["320"]; ok {
				p.URL = u
			}
			p.URL1080 = r.Media.URL
			if u, ok := r.Media.Sizes["1080"]; ok {
				p.URL1080 = u
			}
		}
		m.Poses[r.Key] = p
	}
	return m, nil
}

func (s *Service) rows(ctx context.Context) ([]Row, error) {
	rs, err := s.Pool.Query(ctx, `SELECT key, media_id::text, recolor, sort, updated_by FROM mascot_poses ORDER BY sort, key`)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rs, func(r pgx.CollectableRow) (Row, error) {
		var x Row
		err := r.Scan(&x.Key, &x.MediaID, &x.Recolor, &x.Sort, &x.UpdatedBy)
		return x, err
	})
	if err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].MediaID != nil && s.Media != nil {
			v, err := s.Media.Describe(ctx, s.Pool, *out[i].MediaID)
			if err != nil && !notFound(err) {
				return nil, err
			}
			out[i].Media = v // nil (removed or not ready): the bundled pose is used
		}
		out[i].Bundled = out[i].Media == nil
	}
	return out, nil
}

func (s *Service) manifest(w http.ResponseWriter, r *http.Request) {
	m, err := s.Load(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	body, err := json.Marshal(m)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	sum := sha256.Sum256(body)
	tag := `"` + hex.EncodeToString(sum[:12]) + `"`
	h := w.Header()
	h.Set("ETag", tag)
	h.Set("Cache-Control", "public, max-age=300")
	for _, part := range strings.Split(r.Header.Get("If-None-Match"), ",") {
		if p := strings.TrimPrefix(strings.TrimSpace(part), "W/"); p == tag || p == "*" {
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}
	h.Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write(body)
}

func (s *Service) list(w http.ResponseWriter, r *http.Request) {
	rows, err := s.rows(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"poses": rows})
}

// PutIn is the body of PUT /v1/admin/mascot/{key}.
type PutIn struct {
	// MediaID is an uploaded image (POST /v1/media, a transparent PNG or WebP); empty keeps the
	// bundled pose (for a key that only changes recolor or sort).
	MediaID string `json:"media_id,omitempty"`
	Recolor *bool  `json:"recolor,omitempty"`
	Sort    *int   `json:"sort,omitempty"`
}

func (s *Service) put(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if !KeyRe.MatchString(key) {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_key", "A pose key is a-z, 0-9 and _, 2 to 40 letters."))
		return
	}
	var in PutIn
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.Sort != nil && (*in.Sort < 0 || *in.Sort > 10_000) {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_sort", "sort is 0 to 10000."))
		return
	}
	a := auth.MustPrincipal(r)
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		var mediaID *string
		if in.MediaID != "" {
			var kind, visibility, status string
			err := tx.QueryRow(r.Context(), `SELECT kind, visibility, status FROM media_assets WHERE id::text = $1`, in.MediaID).
				Scan(&kind, &visibility, &status)
			if db.IsNoRows(err) {
				return httpx.Unprocessable("bad_media", "Upload the pose first (POST /v1/media).")
			}
			if err != nil {
				return err
			}
			if kind != "image" || visibility != "public" || status != "ready" {
				return httpx.Unprocessable("bad_media", "The pose must be a public image that has finished processing.")
			}
			mediaID = &in.MediaID
		}
		var before *Row
		var old Row
		err := tx.QueryRow(r.Context(), `SELECT key, media_id::text, recolor, sort FROM mascot_poses WHERE key = $1 FOR UPDATE`, key).
			Scan(&old.Key, &old.MediaID, &old.Recolor, &old.Sort)
		switch {
		case db.IsNoRows(err):
		case err != nil:
			return err
		default:
			before = &old
		}
		recolor, sort := true, 1000
		if before != nil {
			recolor, sort = before.Recolor, before.Sort
			if mediaID == nil {
				mediaID = before.MediaID
			}
		}
		if in.Recolor != nil {
			recolor = *in.Recolor
		}
		if in.Sort != nil {
			sort = *in.Sort
		}
		if _, err := tx.Exec(r.Context(), `INSERT INTO mascot_poses (key, media_id, recolor, sort, updated_by, updated_at)
			VALUES ($1, $2::uuid, $3, $4, $5, now()) ON CONFLICT (key) DO UPDATE SET media_id = EXCLUDED.media_id,
			recolor = EXCLUDED.recolor, sort = EXCLUDED.sort, updated_by = EXCLUDED.updated_by, updated_at = now()`,
			key, mediaID, recolor, sort, a.Kind+":"+a.ID); err != nil {
			return err
		}
		if err := bump(r.Context(), tx); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "update",
			Entity: "mascot_pose", EntityID: key, Before: before, After: map[string]any{"media_id": mediaID, "recolor": recolor, "sort": sort}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// reset puts a pose back to the bundled one (a key the apps do not bundle is removed).
func (s *Service) reset(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if !KeyRe.MatchString(key) {
		httpx.WriteError(w, r, httpx.NotFound("Pose not found."))
		return
	}
	a := auth.MustPrincipal(r)
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		var tag interface{ RowsAffected() int64 }
		var err error
		if Bundled[key] {
			tag, err = tx.Exec(r.Context(), `UPDATE mascot_poses SET media_id = NULL, recolor = TRUE, updated_by = $2, updated_at = now() WHERE key = $1`,
				key, a.Kind+":"+a.ID)
		} else {
			tag, err = tx.Exec(r.Context(), `DELETE FROM mascot_poses WHERE key = $1`, key)
		}
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return httpx.NotFound("Pose not found.")
		}
		if err := bump(r.Context(), tx); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "reset",
			Entity: "mascot_pose", EntityID: key})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func notFound(err error) bool {
	var he *httpx.Error
	return errors.As(err, &he) && he.Status == http.StatusNotFound
}

func bump(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `UPDATE mascot_manifest SET version = version + 1`)
	return err
}

// Seed registers every bundled pose (no media: the apps use their own copy). Existing rows are
// left alone, so running it again changes nothing.
func Seed(ctx context.Context, tx pgx.Tx) (int, error) {
	made := 0
	for i, k := range Keys {
		tag, err := tx.Exec(ctx, `INSERT INTO mascot_poses (key, sort) VALUES ($1, $2) ON CONFLICT (key) DO NOTHING`, k, i+1)
		if err != nil {
			return made, err
		}
		made += int(tag.RowsAffected())
	}
	return made, nil
}
