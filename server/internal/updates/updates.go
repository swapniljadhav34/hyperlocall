package updates

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/perms"
	"hyperlocall/internal/settings"
)

// Storage keeps asset files (media storage in production). Nil keeps them in Postgres.
type Storage interface {
	PutPrivate(ctx context.Context, key, contentType string, data []byte) error
	GetPrivate(ctx context.Context, key string) ([]byte, error)
}

// Service serves and publishes app updates.
type Service struct {
	Pool       *pgxpool.Pool
	Tokens     *auth.Tokens
	Settings   *settings.Store
	Storage    Storage
	TrustProxy bool
	// PublicBaseURL is the API's public address; empty uses the request's host.
	PublicBaseURL string
}

var apps = []string{"customer", "partner", "pilot"}

// maxUpload is the largest zipped dist accepted.
const maxUpload = 150 << 20

func init() {
	settings.Register(settings.Def{Key: "updates.private_key_pem", Group: "Apps", Kind: settings.KindSecret,
		Label: "App update signing key (RSA, PEM)",
		Help:  "Signs every update so phones only run updates from us. The matching public certificate goes in each app's build."})
}

// Routes registers the update endpoints.
func (s *Service) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/updates/{app}", s.manifest)
	mux.HandleFunc("GET /v1/updates/assets/{key}", s.asset)
	owner := perms.AdminRoute(s.Tokens, perms.AdminReadOnly)
	mux.Handle("GET /v1/admin/updates", owner(http.HandlerFunc(s.list)))
	mux.Handle("POST /v1/admin/updates", owner(http.HandlerFunc(s.publish)))
	mux.Handle("PATCH /v1/admin/updates/{id}", owner(http.HandlerFunc(s.change)))
}

// isOwner keeps publishing and rollout changes to the business owner.
func isOwner(r *http.Request) error {
	if auth.MustPrincipal(r).Role != auth.RoleOwner {
		return httpx.Forbidden("Only the owner may publish or change app updates.")
	}
	return nil
}

func (s *Service) baseURL(r *http.Request) string {
	if s.PublicBaseURL != "" {
		return strings.TrimRight(s.PublicBaseURL, "/")
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	} else if s.TrustProxy && r.Header.Get("X-Forwarded-Proto") != "" {
		scheme = r.Header.Get("X-Forwarded-Proto")
	}
	return scheme + "://" + r.Host
}

// manifest answers GET /v1/updates/{app} (Expo Updates protocol v1).
func (s *Service) manifest(w http.ResponseWriter, r *http.Request) {
	app := r.PathValue("app")
	platform := r.Header.Get("expo-platform")
	if platform == "" {
		platform = r.URL.Query().Get("platform")
	}
	runtime := r.Header.Get("expo-runtime-version")
	if runtime == "" {
		runtime = r.URL.Query().Get("runtime-version")
	}
	channel := r.Header.Get("expo-channel-name")
	if channel == "" {
		channel = "production"
	}
	if !slices.Contains(apps, app) || (platform != "android" && platform != "ios") || runtime == "" {
		httpx.WriteError(w, r, httpx.BadRequest("bad_update_request", "Send expo-platform (android or ios) and expo-runtime-version."))
		return
	}
	if v := r.Header.Get("expo-protocol-version"); v != "" && v != "1" {
		httpx.WriteError(w, r, httpx.BadRequest("bad_protocol", "Only protocol version 1 is served."))
		return
	}
	current, client := r.Header.Get("expo-current-update-id"), r.Header.Get("eas-client-id")

	rows, err := s.Pool.Query(r.Context(), `SELECT id::text, status, rollout_pct, manifest FROM app_updates
		WHERE app = $1 AND platform = $2 AND runtime_version = $3 AND channel = $4
		ORDER BY created_at DESC LIMIT 20`, app, platform, runtime, channel)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	type row struct {
		id, status string
		pct        int
		manifest   Manifest
	}
	list, err := pgx.CollectRows(rows, func(c pgx.CollectableRow) (row, error) {
		var x row
		return x, c.Scan(&x.id, &x.status, &x.pct, &x.manifest)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	name, part := Pick(list2(list, func(x row) Candidate { return Candidate{ID: x.id, Status: x.status, RolloutPct: x.pct} }), current, client)
	var body any = Directive(part, time.Now())
	if name == "manifest" {
		for _, x := range list {
			if x.id == part {
				body = x.manifest.WithBase(s.baseURL(r))
			}
		}
	}
	key, err := s.signingKey(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, ctype, err := Body(name, body, key)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.Header().Set("expo-protocol-version", "1")
	w.Header().Set("expo-sfv-version", "0")
	w.Header().Set("cache-control", "private, max-age=0")
	w.Header().Set("Content-Type", ctype)
	_, _ = w.Write(out)
}

func list2[T any](xs []T, f func(T) Candidate) []Candidate {
	out := make([]Candidate, len(xs))
	for i, x := range xs {
		out[i] = f(x)
	}
	return out
}

// signingKey returns the key when the app asks for a signature (nil when it does not).
func (s *Service) signingKey(r *http.Request) (*rsaKey, error) {
	if r.Header.Get("expo-expect-signature") == "" {
		return nil, nil
	}
	pemText := s.Settings.Secret("updates.private_key_pem")
	if pemText == "" {
		return nil, &httpx.Error{Status: http.StatusServiceUnavailable, Code: "no_signing_key", Message: "Updates are not signed yet: add the signing key in settings."}
	}
	return ParseKey(pemText)
}

// asset answers GET /v1/updates/assets/{key}: a file of an update, cached for good.
func (s *Service) asset(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if len(key) != 64 || strings.Trim(key, "0123456789abcdef") != "" {
		httpx.WriteError(w, r, httpx.NotFound("File not found."))
		return
	}
	var ctype, storageKey string
	err := s.Pool.QueryRow(r.Context(), `SELECT content_type, storage_key FROM app_update_assets WHERE key = $1 LIMIT 1`, key).Scan(&ctype, &storageKey)
	if db.IsNoRows(err) {
		httpx.WriteError(w, r, httpx.NotFound("File not found."))
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	body, err := s.load(r.Context(), storageKey)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	_, _ = w.Write(body)
}

func (s *Service) load(ctx context.Context, storageKey string) ([]byte, error) {
	if k, ok := strings.CutPrefix(storageKey, "db:"); ok {
		var b []byte
		err := s.Pool.QueryRow(ctx, `SELECT body FROM app_update_blobs WHERE key = $1`, k).Scan(&b)
		return b, err
	}
	return s.Storage.GetPrivate(ctx, storageKey)
}

func (s *Service) save(ctx context.Context, q db.Querier, key, ctype string, body []byte) (string, error) {
	if s.Storage == nil {
		_, err := q.Exec(ctx, `INSERT INTO app_update_blobs (key, body) VALUES ($1, $2) ON CONFLICT (key) DO NOTHING`, key, body)
		return "db:" + key, err
	}
	sk := "updates/" + key
	return sk, s.Storage.PutPrivate(ctx, sk, ctype, body)
}

// Update is one published update in the Control room list.
type Update struct {
	ID             string    `json:"id"`
	App            string    `json:"app"`
	Platform       string    `json:"platform"`
	RuntimeVersion string    `json:"runtime_version"`
	Channel        string    `json:"channel"`
	CreatedAt      time.Time `json:"created_at"`
	RolloutPct     int       `json:"rollout_pct"`
	Status         string    `json:"status"`
	Message        string    `json:"message"`
	Assets         int       `json:"assets"`
}

func (s *Service) list(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Pool.Query(r.Context(), `SELECT u.id::text, u.app, u.platform, u.runtime_version, u.channel, u.created_at, u.rollout_pct,
			u.status, u.message, (SELECT count(*) FROM app_update_assets a WHERE a.update_id = u.id)
		FROM app_updates u WHERE ($1 = '' OR u.app = $1) ORDER BY u.created_at DESC LIMIT 100`, r.URL.Query().Get("app"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(c pgx.CollectableRow) (Update, error) {
		var u Update
		return u, c.Scan(&u.ID, &u.App, &u.Platform, &u.RuntimeVersion, &u.Channel, &u.CreatedAt, &u.RolloutPct, &u.Status, &u.Message, &u.Assets)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"updates": list})
}

// exportMeta is dist/metadata.json from `npx expo export`.
type exportMeta struct {
	FileMetadata map[string]struct {
		Bundle string `json:"bundle"`
		Assets []struct {
			Path string `json:"path"`
			Ext  string `json:"ext"`
		} `json:"assets"`
	} `json:"fileMetadata"`
}

// file is one file read from the upload.
type file struct {
	asset Asset
	body  []byte
}

// ReadDist reads a zipped dist folder into a manifest (URLs are paths; the base is added when served)
// and its files. Extra holds expoConfig.json when the export included it.
func ReadDist(zipped []byte, platform, runtime, id string, at time.Time) (Manifest, []file, error) {
	zr, err := zip.NewReader(bytes.NewReader(zipped), int64(len(zipped)))
	if err != nil {
		return Manifest{}, nil, errors.New("the upload is not a zip file")
	}
	files := map[string]*zip.File{}
	for _, f := range zr.File {
		name := strings.TrimPrefix(path.Clean(strings.ReplaceAll(f.Name, "\\", "/")), "dist/")
		files[name] = f
	}
	read := func(name string) ([]byte, error) {
		f := files[name]
		if f == nil {
			return nil, errors.New("the zip has no " + name)
		}
		if f.UncompressedSize64 > maxUpload {
			return nil, errors.New(name + " is too large")
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer rc.Close()
		return io.ReadAll(io.LimitReader(rc, maxUpload))
	}
	raw, err := read("metadata.json")
	if err != nil {
		return Manifest{}, nil, err
	}
	var meta exportMeta
	if err := json.Unmarshal(raw, &meta); err != nil {
		return Manifest{}, nil, errors.New("metadata.json could not be read")
	}
	pm, ok := meta.FileMetadata[platform]
	if !ok || pm.Bundle == "" {
		return Manifest{}, nil, errors.New("metadata.json has no " + platform + " bundle: export with --platform " + platform)
	}
	m := Manifest{ID: id, CreatedAt: at.UTC().Format("2006-01-02T15:04:05.000Z"), RuntimeVersion: runtime, Assets: []Asset{},
		Metadata: map[string]any{}, Extra: map[string]any{}}
	var out []file
	bundle, err := read(pm.Bundle)
	if err != nil {
		return Manifest{}, nil, err
	}
	launch := Asset{Hash: HashOf(bundle), Key: KeyOf(bundle), ContentType: "application/javascript"}
	launch.URL = "/v1/updates/assets/" + launch.Key
	m.LaunchAsset = launch
	out = append(out, file{launch, bundle})
	for _, a := range pm.Assets {
		body, err := read(a.Path)
		if err != nil {
			return Manifest{}, nil, err
		}
		ctype := mime.TypeByExtension("." + a.Ext)
		if ctype == "" {
			ctype = "application/octet-stream"
		}
		as := Asset{Hash: HashOf(body), Key: KeyOf(body), ContentType: ctype, FileExtension: "." + a.Ext}
		as.URL = "/v1/updates/assets/" + as.Key
		m.Assets = append(m.Assets, as)
		out = append(out, file{as, body})
	}
	if cfg, err := read("expoConfig.json"); err == nil {
		var c map[string]any
		if json.Unmarshal(cfg, &c) == nil {
			m.Extra["expoClient"] = c
		}
	}
	return m, out, nil
}

// publish answers POST /v1/admin/updates (multipart: app, channel, message, runtime_version,
// platform (android by default), rollout_pct (default 10) and dist = the zipped export).
func (s *Service) publish(w http.ResponseWriter, r *http.Request) {
	if err := isOwner(r); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxUpload+1<<20)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		httpx.WriteError(w, r, httpx.BadRequest("bad_upload", "Send a multipart form with the zipped dist (at most 150 MB)."))
		return
	}
	app, channel, message := r.FormValue("app"), strings.TrimSpace(r.FormValue("channel")), strings.TrimSpace(r.FormValue("message"))
	platform, runtime := r.FormValue("platform"), strings.TrimSpace(r.FormValue("runtime_version"))
	if platform == "" {
		platform = "android"
	}
	if channel == "" {
		channel = "production"
	}
	pct := 10
	if v := r.FormValue("rollout_pct"); v != "" {
		pct, _ = strconv.Atoi(v)
	}
	var v httpx.Validator
	v.Check(slices.Contains(apps, app), "app", "choose customer, partner or pilot")
	v.Check(platform == "android" || platform == "ios", "platform", "choose android or ios")
	v.Check(runtime != "" && len(runtime) <= 60, "runtime_version", "give the app's runtime version")
	v.Check(len(channel) <= 40, "channel", "use at most 40 letters")
	v.Check(len(message) <= 300, "message", "use at most 300 letters")
	v.Check(pct >= 0 && pct <= 100, "rollout_pct", "use 0 to 100")
	if err := v.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	f, _, err := r.FormFile("dist")
	if err != nil {
		httpx.WriteError(w, r, httpx.BadRequest("no_dist", "Attach the zipped dist folder as \"dist\"."))
		return
	}
	defer f.Close()
	zipped, err := io.ReadAll(f)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	p := auth.MustPrincipal(r)
	var id string
	err = db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		var at time.Time
		if err := tx.QueryRow(r.Context(), `SELECT gen_random_uuid()::text, now()`).Scan(&id, &at); err != nil {
			return err
		}
		m, files, err := ReadDist(zipped, platform, runtime, id, at)
		if err != nil {
			return httpx.Unprocessable("bad_dist", err.Error())
		}
		if _, err := tx.Exec(r.Context(), `INSERT INTO app_updates (id, app, platform, runtime_version, channel, created_at, manifest, rollout_pct, message, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`, id, app, platform, runtime, channel, at, m, pct, message, p.ID); err != nil {
			return err
		}
		for i, fl := range files {
			sk, err := s.save(r.Context(), tx, fl.asset.Key, fl.asset.ContentType, fl.body)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(r.Context(), `INSERT INTO app_update_assets (update_id, key, hash, content_type, file_ext, storage_key, is_launch)
				VALUES ($1, $2, $3, $4, $5, $6, $7) ON CONFLICT DO NOTHING`, id, fl.asset.Key, fl.asset.Hash, fl.asset.ContentType, fl.asset.FileExtension, sk, i == 0); err != nil {
				return err
			}
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "app_update.publish",
			Entity: "app_update", EntityID: id, Details: map[string]any{"app": app, "platform": platform, "runtime_version": runtime,
				"channel": channel, "rollout_pct": pct, "files": len(files)}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"id": id, "rollout_pct": pct})
}

// change answers PATCH /v1/admin/updates/{id} {rollout_pct, status}.
func (s *Service) change(w http.ResponseWriter, r *http.Request) {
	if err := isOwner(r); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var req struct {
		RolloutPct *int    `json:"rollout_pct"`
		Status     *string `json:"status"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var v httpx.Validator
	v.Check(req.RolloutPct != nil || req.Status != nil, "rollout_pct", "send rollout_pct or status")
	v.Check(req.RolloutPct == nil || (*req.RolloutPct >= 0 && *req.RolloutPct <= 100), "rollout_pct", "use 0 to 100")
	v.Check(req.Status == nil || slices.Contains([]string{"live", "paused", "rolled_back"}, *req.Status), "status", "choose live, paused or rolled_back")
	if err := v.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	p := auth.MustPrincipal(r)
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		var before map[string]any
		var pct int
		var status string
		err := tx.QueryRow(r.Context(), `SELECT rollout_pct, status FROM app_updates WHERE id::text = $1 FOR UPDATE`, r.PathValue("id")).Scan(&pct, &status)
		if db.IsNoRows(err) {
			return httpx.NotFound("Update not found.")
		}
		if err != nil {
			return err
		}
		before = map[string]any{"rollout_pct": pct, "status": status}
		if req.RolloutPct != nil {
			pct = *req.RolloutPct
		}
		if req.Status != nil {
			status = *req.Status
		}
		if _, err := tx.Exec(r.Context(), `UPDATE app_updates SET rollout_pct = $2, status = $3 WHERE id::text = $1`, r.PathValue("id"), pct, status); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "app_update.change",
			Entity: "app_update", EntityID: r.PathValue("id"), Before: before, After: map[string]any{"rollout_pct": pct, "status": status}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}
