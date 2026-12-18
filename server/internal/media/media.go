// Package media keeps every picture, animation, 3D model and short video in the apps (MASTER_PROMPT
// 5.10): uploads through a checking pipeline (pipeline.go), storage in a local folder or Cloudflare
// R2 (storage.go), public files served by the CDN and private proof photos only to their owner and
// support, the ownership check other packages use before accepting a photo id, and the nightly
// broken-media check with its console report. The apps never show a broken-image icon: a broken
// file is swapped for its fallback.
package media

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/perms"
	"hyperlocall/internal/settings"
)

// init registers the storage settings.
func init() {
	g := "Media"
	settings.Register(
		settings.Def{Key: "media.storage", Group: g, Kind: settings.KindChoice, Default: "local", Options: []string{"local", "r2"},
			NotInProduction: []string{"local"}, Label: "Where uploaded files are kept",
			Help: "r2: Cloudflare R2 (production). local: a folder on this server (development and staging)."},
		settings.Def{Key: "media.r2_endpoint", Group: g, Kind: settings.KindText, Default: "", Pattern: `^(https://[a-z0-9.-]+)?$`,
			PatternHelp: "https://<account>.r2.cloudflarestorage.com", Label: "R2 address", Help: ""},
		settings.Def{Key: "media.r2_public_bucket", Group: g, Kind: settings.KindText, Default: "", Pattern: `^([a-z0-9][a-z0-9-]{1,61}[a-z0-9])?$`,
			PatternHelp: "a bucket name", Label: "R2 bucket for public files (behind the CDN)", Help: ""},
		settings.Def{Key: "media.r2_private_bucket", Group: g, Kind: settings.KindText, Default: "", Pattern: `^([a-z0-9][a-z0-9-]{1,61}[a-z0-9])?$`,
			PatternHelp: "a bucket name", Label: "R2 bucket for proof photos (never public)", Help: ""},
		settings.Def{Key: "media.r2_access_key_id", Group: g, Kind: settings.KindText, Default: "", MaxLength: 128, Label: "R2 access key id", Help: ""},
		settings.Def{Key: "media.r2_secret_access_key", Group: g, Kind: settings.KindSecret, Label: "R2 secret access key", Help: ""},
		settings.Def{Key: "media.uploads_per_hour", Group: g, Kind: settings.KindNumber, Default: "60", Min: 5, Max: 2000,
			Label: "Uploads a person may make in an hour", Help: ""},
	)
	settings.RegisterCheck(func(get settings.Getter, production bool) []string {
		if get("media.storage") == "r2" && (get("media.r2_endpoint") == "" || get("media.r2_public_bucket") == "" || get("media.r2_private_bucket") == "" ||
			get("media.r2_access_key_id") == "" || get("media.r2_secret_access_key") == "") {
			return []string{"R2 storage needs its address, both buckets and both keys"}
		}
		return nil
	})
}

// Service handles media.
type Service struct {
	// Pool is the database.
	Pool *pgxpool.Pool
	// Settings holds the storage settings.
	Settings *settings.Store
	// Tokens checks sign-in.
	Tokens *auth.Tokens
	// Limiter limits uploads per person.
	Limiter *httpx.Limiter
	// LocalDir is the folder used when the storage setting is "local".
	LocalDir string
	// BaseURL is the public address of public files (the CDN in production).
	BaseURL string
	// Override replaces the store chosen from the settings (tests).
	Override Store
}

// store returns the storage in use.
func (s *Service) store() Store {
	if s.Override != nil {
		return s.Override
	}
	if s.Settings.Text("media.storage") == "r2" {
		return &S3{Endpoint: s.Settings.Text("media.r2_endpoint"), PublicBucket: s.Settings.Text("media.r2_public_bucket"),
			PrivateBucket: s.Settings.Text("media.r2_private_bucket"), AccessKey: s.Settings.Text("media.r2_access_key_id"),
			SecretKey: s.Settings.Secret("media.r2_secret_access_key")}
	}
	return Local{Dir: s.LocalDir}
}

// Routes registers the media endpoints.
func (s *Service) Routes(mux *http.ServeMux) {
	anyone := s.Tokens.Require([]string{auth.KindCustomer, auth.KindPartner, auth.KindPilot, auth.KindAdmin})
	mux.Handle("POST /v1/media", anyone(http.HandlerFunc(s.upload)))
	mux.Handle("GET /v1/media", s.Tokens.Require([]string{auth.KindAdmin, auth.KindPartner})(http.HandlerFunc(s.list)))
	mux.Handle("GET /v1/media/{id}", anyone(http.HandlerFunc(s.describe)))
	mux.Handle("GET /v1/media/{id}/file", anyone(http.HandlerFunc(s.privateFile)))
	mux.HandleFunc("GET /media/{key}", s.publicFile)
	mux.Handle("GET /v1/admin/media/broken", perms.AdminRoute(s.Tokens, perms.AdminReadOnly)(http.HandlerFunc(s.brokenReport)))
}

// purposes lists what each kind of person may upload, and whether it is public.
var purposes = map[string]struct {
	public bool
	who    []string
}{
	"product":  {true, []string{auth.KindAdmin, auth.KindPartner}},
	"hero":     {true, []string{auth.KindAdmin, auth.KindPartner}},
	"banner":   {true, []string{auth.KindAdmin}},
	"tab_icon": {true, []string{auth.KindAdmin}},
	"theme":    {true, []string{auth.KindAdmin}},
	"category": {true, []string{auth.KindAdmin}},
	"review":   {true, []string{auth.KindCustomer}},
	"proof":    {false, []string{auth.KindPartner, auth.KindPilot, auth.KindCustomer}},
	"support":  {false, []string{auth.KindCustomer, auth.KindPartner, auth.KindPilot, auth.KindAdmin}},
}

// PrivateKey makes a new random key for a private file with this extension (pdf, jpg or png).
func PrivateKey(ext string) string { return newKey(randomBase(), 0, ext) }

// PutPrivate saves a file in private storage (never served publicly), for example a print file.
func (s *Service) PutPrivate(ctx context.Context, key, contentType string, data []byte) error {
	return s.store().Put(ctx, true, key, contentType, data)
}

// GetPrivate reads a private file; the caller checks who may read it.
func (s *Service) GetPrivate(ctx context.Context, key string) ([]byte, error) {
	return s.store().Get(ctx, true, key)
}

// DeletePrivate removes a private file for good.
func (s *Service) DeletePrivate(ctx context.Context, key string) error {
	return s.store().Delete(ctx, true, key)
}

// newKey makes a random storage key with an optional size.
func newKey(base string, size int, ext string) string {
	if size > 0 {
		return fmt.Sprintf("%s-%d.%s", base, size, ext)
	}
	return base + "." + ext
}

// randomBase is 32 random hex characters.
func randomBase() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// ownerOf returns the owner fields of an uploader.
func ownerOf(p auth.Principal) (ownerType, ownerID string, store *string) {
	switch p.Kind {
	case auth.KindAdmin:
		return "admin", p.ID, nil
	case auth.KindPartner:
		if p.StoreID != "" {
			id := p.StoreID
			return "partner", p.ID, &id
		}
		return "partner", p.ID, nil
	case auth.KindPilot:
		return "pilot", p.ID, nil
	}
	return "customer", p.ID, nil
}

// upload stores one file. Multipart form: file, kind (image, lottie, model, video), purpose and,
// for anything but an image, fallback_id (an image the same person uploaded).
func (s *Service) upload(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	if !s.Limiter.Allow(r.Context(), "media:"+p.Kind+":"+p.ID, int(s.Settings.Int("media.uploads_per_hour")), time.Hour) {
		httpx.WriteError(w, r, httpx.TooMany("Too many uploads. Try again in a while."))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxVideoBytes+(256<<10))
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		httpx.WriteError(w, r, httpx.BadRequest("bad_upload", "Send the file as multipart/form-data (at most 15 MB)."))
		return
	}
	defer r.MultipartForm.RemoveAll()
	kind, purpose, fallback := r.FormValue("kind"), r.FormValue("purpose"), r.FormValue("fallback_id")
	if kind == "" {
		kind = "image"
	}
	rule, ok := purposes[purpose]
	if !ok || !slices.Contains(rule.who, p.Kind) {
		httpx.WriteError(w, r, httpx.Forbidden("You cannot upload this kind of file here."))
		return
	}
	if kind != "image" && p.Kind != auth.KindAdmin && !(p.Kind == auth.KindPartner && purpose == "hero") {
		httpx.WriteError(w, r, httpx.Forbidden("Only pictures can be uploaded here."))
		return
	}
	if p.Kind == auth.KindAdmin && !perms.AdminCan(p.Role, perms.AdminLookEdit) && !perms.AdminCan(p.Role, perms.AdminCatalogEdit) &&
		!perms.AdminCan(p.Role, perms.AdminSupportAct) {
		httpx.WriteError(w, r, httpx.Forbidden("Your role cannot upload files."))
		return
	}
	if p.Kind == auth.KindPartner && p.StoreID == "" {
		httpx.WriteError(w, r, httpx.Forbidden("Choose a store first."))
		return
	}
	f, _, err := r.FormFile("file")
	if err != nil {
		httpx.WriteError(w, r, httpx.BadRequest("file_required", "Attach the file in a field called 'file'."))
		return
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxVideoBytes+1))
	_ = f.Close()
	if err != nil {
		httpx.WriteError(w, r, httpx.BadRequest("bad_upload", "The file could not be read."))
		return
	}
	proc, err := Process(kind, raw)
	if err != nil {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_file", err.Error()+"."))
		return
	}
	ownerType, ownerID, store := ownerOf(p)
	var fallbackID *string
	if kind != "image" {
		if err := Owned(r.Context(), s.Pool, []string{fallback}, p); err != nil {
			httpx.WriteError(w, r, httpx.Unprocessable("fallback_needed", "Upload an image fallback first and give its id."))
			return
		}
		fallbackID = &fallback
	}
	id, err := s.Save(r.Context(), s.Pool, proc, purpose, ownerType, ownerID, store, fallbackID, !rule.public)
	if err != nil {
		slog.ErrorContext(r.Context(), "media storage failed", "err", err)
		httpx.WriteError(w, r, &httpx.Error{Status: 503, Code: "storage_unavailable", Message: "Uploads are not working right now. Try again soon."})
		return
	}
	view, err := s.Describe(r.Context(), s.Pool, id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"media": view})
}

// Save stores a checked file and its sizes and records it. It returns the new media id.
func (s *Service) Save(ctx context.Context, q db.Querier, proc *Processed, purpose, ownerType, ownerID string, store, fallbackID *string, private bool) (string, error) {
	base := randomBase()
	key := newKey(base, 0, proc.Ext)
	st := s.store()
	if err := st.Put(ctx, private, key, proc.ContentType, proc.Data); err != nil {
		return "", err
	}
	variants := map[string]string{}
	for size, data := range proc.Variants {
		ext, ct := proc.Ext, proc.ContentType
		if proc.VariantExt != "" {
			ext, ct = proc.VariantExt, proc.VariantType
		}
		vk := newKey(base, size, ext)
		if err := st.Put(ctx, private, vk, ct, data); err != nil {
			return "", err
		}
		variants[strconv.Itoa(size)] = vk
	}
	sum := sha256.Sum256(proc.Data)
	visibility := "public"
	if private {
		visibility = "private"
	}
	variantsJSON, _ := json.Marshal(variants)
	var id string
	err := q.QueryRow(ctx, `INSERT INTO media_assets (kind, visibility, purpose, owner_type, owner_id, store_id, content_type, bytes, sha256,
		width, height, blurhash, storage_key, variants, fallback_id) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15) RETURNING id::text`,
		proc.Kind, visibility, purpose, ownerType, ownerID, store, proc.ContentType, len(proc.Data), hex.EncodeToString(sum[:]), proc.Width, proc.Height,
		proc.Blurhash, key, variantsJSON, fallbackID).Scan(&id)
	return id, err
}

// Read returns a ready file's bytes and type (for the photo-to-3D pipeline).
func (s *Service) Read(ctx context.Context, q db.Querier, id string) ([]byte, string, error) {
	var key, visibility, contentType string
	if err := q.QueryRow(ctx, `SELECT storage_key, visibility, content_type FROM media_assets WHERE id::text = $1 AND status = 'ready'`, id).
		Scan(&key, &visibility, &contentType); err != nil {
		return nil, "", err
	}
	data, err := s.store().Get(ctx, visibility == "private", key)
	return data, contentType, err
}

// uuidPattern is a UUID in text form.
var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// ErrNotYours is the answer when a photo id is not the caller's own upload.
var ErrNotYours = httpx.Unprocessable("photo_not_found", "Upload the photo first (only your own photos can be used).")

// Owned checks that every id is a ready file uploaded by p (for a partner: by anyone at the same
// store). Packages call it before accepting proof photos, so nobody can attach another person's
// picture. Empty lists pass.
func Owned(ctx context.Context, q db.Querier, ids []string, p auth.Principal) error {
	if len(ids) == 0 {
		return nil
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if !uuidPattern.MatchString(id) || seen[id] {
			return ErrNotYours
		}
		seen[id] = true
	}
	ownerType, ownerID, store := ownerOf(p)
	storeID := ""
	if store != nil {
		storeID = *store
	}
	var n int
	if err := q.QueryRow(ctx, `SELECT count(*) FROM media_assets WHERE id::text = ANY($1) AND status = 'ready'
		AND ((owner_type = $2 AND owner_id = $3) OR ($4 <> '' AND store_id::text = $4))`, ids, ownerType, ownerID, storeID).Scan(&n); err != nil {
		return err
	}
	if n != len(ids) {
		return ErrNotYours
	}
	return nil
}

// View is a file as the apps use it: addresses of each size, the placeholder and the fallback.
type View struct {
	ID       string            `json:"id"`
	Kind     string            `json:"kind"`
	URL      string            `json:"url"`
	Sizes    map[string]string `json:"sizes,omitempty"`
	Blurhash string            `json:"blurhash,omitempty"`
	Width    int               `json:"width,omitempty"`
	Height   int               `json:"height,omitempty"`
	Fallback *View             `json:"fallback,omitempty"`
	Private  bool              `json:"private,omitempty"`
}

// url is a file's address: the CDN for public files, our API (with access checks) for private ones.
func (s *Service) url(id, key string, private bool) string {
	if private {
		return "/v1/media/" + id + "/file"
	}
	return strings.TrimRight(s.BaseURL, "/") + "/" + key
}

// Describe returns how the apps show a file. A broken or removed file gives its fallback instead,
// so the apps never get a broken link.
func (s *Service) Describe(ctx context.Context, q db.Querier, id string) (*View, error) {
	for depth := 0; depth < 3; depth++ {
		var kind, key, visibility, status, blurhash string
		var variants map[string]string
		var w, h int
		var fallback *string
		err := q.QueryRow(ctx, `SELECT kind, storage_key, visibility, status, blurhash, variants, width, height, fallback_id::text FROM media_assets WHERE id::text = $1`, id).
			Scan(&kind, &key, &visibility, &status, &blurhash, &variants, &w, &h, &fallback)
		if db.IsNoRows(err) {
			return nil, httpx.NotFound("File not found.")
		}
		if err != nil {
			return nil, err
		}
		if status != "ready" {
			if fallback == nil {
				return nil, nil // nothing to show: the app uses its built-in placeholder
			}
			id = *fallback
			continue
		}
		private := visibility == "private"
		v := &View{ID: id, Kind: kind, URL: s.url(id, key, private), Blurhash: blurhash, Width: w, Height: h, Private: private}
		if len(variants) > 0 && !private {
			v.Sizes = map[string]string{}
			for size, vk := range variants {
				v.Sizes[size] = s.url(id, vk, false)
			}
		}
		if fallback != nil {
			if v.Fallback, err = s.Describe(ctx, q, *fallback); err != nil {
				return nil, err
			}
		}
		return v, nil
	}
	return nil, nil
}

// Cards returns how to show many public images at once (one query; no fallback chain), keyed by
// id. Ids that are not ready public images are left out: the apps then use their placeholder (or
// look the id up on their own). Product lists inline these so the app needs no call per card.
func (s *Service) Cards(ctx context.Context, q db.Querier, ids []string) (map[string]*View, error) {
	out := map[string]*View{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `SELECT id::text, storage_key, blurhash, variants, width, height FROM media_assets
		WHERE id::text = ANY($1) AND status = 'ready' AND visibility = 'public' AND kind = 'image'`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, key, blurhash string
		var variants map[string]string
		var w, h int
		if err := rows.Scan(&id, &key, &blurhash, &variants, &w, &h); err != nil {
			return nil, err
		}
		v := &View{ID: id, Kind: "image", URL: s.url(id, key, false), Blurhash: blurhash, Width: w, Height: h}
		if len(variants) > 0 {
			v.Sizes = map[string]string{}
			for size, vk := range variants {
				v.Sizes[size] = s.url(id, vk, false)
			}
		}
		out[id] = v
	}
	return out, rows.Err()
}

// list answers GET /v1/media?kind&purpose&before&limit: ready public files to pick from, newest
// first. Admins see every admin upload; a store owner sees only their store's uploads. before is
// the created_at of the last item seen (RFC 3339), for the next page.
func (s *Service) list(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	qv := r.URL.Query()
	kind, purpose := qv.Get("kind"), qv.Get("purpose")
	if kind != "" && !slices.Contains([]string{"image", "lottie", "model", "video"}, kind) {
		httpx.WriteError(w, r, httpx.BadRequest("bad_kind", "Unknown file kind."))
		return
	}
	if _, ok := purposes[purpose]; purpose != "" && !ok {
		httpx.WriteError(w, r, httpx.BadRequest("bad_purpose", "Unknown purpose."))
		return
	}
	before := time.Now().Add(time.Minute)
	if b := qv.Get("before"); b != "" {
		t, err := time.Parse(time.RFC3339Nano, b)
		if err != nil {
			httpx.WriteError(w, r, httpx.BadRequest("bad_cursor", "The page cursor is not valid."))
			return
		}
		before = t
	}
	limit := httpx.QueryInt(r, "limit", 40, 1, 100)
	ownerType, storeID := "admin", ""
	if p.Kind == auth.KindPartner {
		if p.StoreID == "" {
			httpx.WriteError(w, r, httpx.Forbidden("Choose a store first."))
			return
		}
		ownerType, storeID = "partner", p.StoreID
	}
	rows, err := s.Pool.Query(r.Context(), `SELECT id::text, kind, purpose, storage_key, blurhash, variants, width, height, created_at
		FROM media_assets WHERE status = 'ready' AND visibility = 'public' AND owner_type = $1 AND ($2 = '' OR store_id::text = $2)
		AND ($3 = '' OR kind = $3) AND ($4 = '' OR purpose = $4) AND created_at < $5
		ORDER BY created_at DESC LIMIT $6`, ownerType, storeID, kind, purpose, before, limit)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	type item struct {
		View
		Purpose   string    `json:"purpose"`
		CreatedAt time.Time `json:"created_at"`
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (item, error) {
		var it item
		var key string
		var variants map[string]string
		err := row.Scan(&it.ID, &it.Kind, &it.Purpose, &key, &it.Blurhash, &variants, &it.Width, &it.Height, &it.CreatedAt)
		it.URL = s.url(it.ID, key, false)
		if len(variants) > 0 {
			it.Sizes = map[string]string{}
			for size, vk := range variants {
				it.Sizes[size] = s.url(it.ID, vk, false)
			}
		}
		return it, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if list == nil {
		list = []item{}
	}
	next := ""
	if len(list) == limit {
		next = list[len(list)-1].CreatedAt.Format(time.RFC3339Nano)
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"media": list, "next": next})
}

// describe answers GET /v1/media/{id}: public files for anyone signed in, private ones for their
// owner (and support).
func (s *Service) describe(w http.ResponseWriter, r *http.Request) {
	if err := s.mayRead(r.Context(), auth.MustPrincipal(r), r.PathValue("id")); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	v, err := s.Describe(r.Context(), s.Pool, r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"media": v})
}

// mayRead checks access to a file: public files are open to everyone signed in; private ones only
// to the uploader (or their store) and to support.
func (s *Service) mayRead(ctx context.Context, p auth.Principal, id string) error {
	if !uuidPattern.MatchString(id) {
		return httpx.NotFound("File not found.")
	}
	var visibility string
	if err := s.Pool.QueryRow(ctx, `SELECT visibility FROM media_assets WHERE id::text = $1`, id).Scan(&visibility); err != nil {
		if db.IsNoRows(err) {
			return httpx.NotFound("File not found.")
		}
		return err
	}
	if visibility == "public" {
		return nil
	}
	if p.Kind == auth.KindAdmin && perms.AdminCan(p.Role, perms.AdminSupportAct) {
		return nil
	}
	if Owned(ctx, s.Pool, []string{id}, p) != nil {
		return httpx.NotFound("File not found.")
	}
	return nil
}

// privateFile sends a private file (with checks); a public one is redirected to the CDN.
func (s *Service) privateFile(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	id := r.PathValue("id")
	if err := s.mayRead(r.Context(), p, id); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var key, visibility, contentType string
	if err := s.Pool.QueryRow(r.Context(), `SELECT storage_key, visibility, content_type FROM media_assets WHERE id::text = $1 AND status = 'ready'`, id).
		Scan(&key, &visibility, &contentType); err != nil {
		httpx.WriteError(w, r, httpx.NotFound("File not found."))
		return
	}
	if visibility == "public" {
		http.Redirect(w, r, s.url(id, key, false), http.StatusFound)
		return
	}
	data, err := s.store().Get(r.Context(), true, key)
	if err != nil {
		httpx.WriteError(w, r, httpx.NotFound("File not found."))
		return
	}
	writeFile(w, contentType, data, "private, no-store")
}

// writeFile sends file bytes with headers that stop a browser from running them.
func writeFile(w http.ResponseWriter, contentType string, data []byte, cache string) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Cache-Control", cache)
	_, _ = w.Write(data)
}

// publicFile serves public files from the local folder (development and staging; in production the
// CDN serves R2 directly and this answers "not found").
func (s *Service) publicFile(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if s.Override == nil && s.Settings.Text("media.storage") != "local" || !keyPattern.MatchString(key) {
		http.NotFound(w, r)
		return
	}
	data, err := s.store().Get(r.Context(), false, key)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	types := map[string]string{"jpg": "image/jpeg", "png": "image/png", "webp": "image/webp", "gif": "image/gif", "json": "application/json", "glb": "model/gltf-binary", "mp4": "video/mp4"}
	writeFile(w, types[key[strings.LastIndexByte(key, '.')+1:]], data, "public, max-age=31536000, immutable")
}

// ---------------------------------------------------------------- broken media

// CheckBroken looks at files not checked for a day: any missing file (or size) is marked broken,
// so the apps get its fallback. It returns how many were found broken.
func (s *Service) CheckBroken(ctx context.Context) (int, error) {
	rows, err := s.Pool.Query(ctx, `SELECT id::text, storage_key, variants, visibility FROM media_assets
		WHERE status = 'ready' AND (checked_at IS NULL OR checked_at < now() - interval '20 hours') ORDER BY checked_at NULLS FIRST LIMIT 500`)
	if err != nil {
		return 0, err
	}
	type asset struct {
		id, key, visibility string
		variants            map[string]string
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (asset, error) {
		var a asset
		return a, row.Scan(&a.id, &a.key, &a.variants, &a.visibility)
	})
	if err != nil {
		return 0, err
	}
	st := s.store()
	broken := 0
	for _, a := range list {
		keys := []string{a.key}
		for _, k := range a.variants {
			keys = append(keys, k)
		}
		ok := true
		for _, k := range keys {
			found, err := st.Exists(ctx, a.visibility == "private", k)
			if err != nil {
				return broken, err // storage unreachable: try again later, mark nothing
			}
			ok = ok && found
		}
		status := "ready"
		if !ok {
			status, broken = "broken", broken+1
		}
		if _, err := s.Pool.Exec(ctx, `UPDATE media_assets SET checked_at = now(), status = $2, broken_at = CASE WHEN $2 = 'broken' THEN now() ELSE broken_at END
			WHERE id::text = $1`, a.id, status); err != nil {
			return broken, err
		}
	}
	return broken, nil
}

// brokenReport is the console's "Broken media" page: broken files and where they are used, and
// product pictures that point at no file at all.
func (s *Service) brokenReport(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Pool.Query(r.Context(), `SELECT m.id::text, m.kind, m.purpose, m.broken_at, m.fallback_id IS NOT NULL,
		(SELECT count(*) FROM studio_docs d WHERE d.status <> 'ARCHIVED' AND (strpos(d.blocks::text, m.id::text) > 0 OR strpos(d.tabs::text, m.id::text) > 0))
		  + (SELECT count(*) FROM services sv WHERE sv.icon_media_id = m.id) + (SELECT count(*) FROM products p WHERE m.id::text = ANY(p.image_ids))
		FROM media_assets m WHERE m.status = 'broken' ORDER BY m.broken_at DESC LIMIT 200`)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	broken, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var id, kind, purpose string
		var at *time.Time
		var hasFallback bool
		var uses int
		err := row.Scan(&id, &kind, &purpose, &at, &hasFallback, &uses)
		return map[string]any{"id": id, "kind": kind, "purpose": purpose, "broken_at": at, "has_fallback": hasFallback, "used_in": uses}, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	drows, err := s.Pool.Query(r.Context(), `SELECT p.id::text, p.name, img FROM products p, unnest(p.image_ids) img
		WHERE NOT EXISTS (SELECT 1 FROM media_assets m WHERE m.id::text = img AND m.status = 'ready') LIMIT 200`)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	dangling, err := pgx.CollectRows(drows, func(row pgx.CollectableRow) (map[string]any, error) {
		var id, name, img string
		err := row.Scan(&id, &name, &img)
		return map[string]any{"product_id": id, "product": name, "missing_media_id": img}, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"broken": broken, "products_with_missing_pictures": dangling})
}
