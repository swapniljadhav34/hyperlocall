// Package themes is the theme engine (MASTER_PROMPT 5.9): the admin controls the whole look of each
// app without an app release. A theme pack is data, never code: design tokens (colours for Day and
// Night, type, shape, depth, buttons, icons, motion, loader, haptics, sound, splash, close moments)
// plus media ids. The server refuses a pack that fails its checks (schema, WCAG AA contrast of every
// text and button colour pair, sizes, fallbacks). Workflow: draft → submit → approve (a second
// admin, for packs shown everywhere) → publish → one-click roll back. The phone checks the
// manifest's hash, keeps the last good pack and falls back to its built-in default.
package themes

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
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
	"hyperlocall/internal/media"
	"hyperlocall/internal/perms"
)

// ---------------------------------------------------------------- the token schema

// Palette is the colours of one mode (Day or Night), as #RRGGBB.
type Palette struct {
	Canvas      string `json:"canvas"`
	Surface     string `json:"surface"`
	Raised      string `json:"raised"`
	Recess      string `json:"recess"`
	Ink         string `json:"ink"`
	Ink2        string `json:"ink2"`
	Muted       string `json:"muted"`
	Accent      string `json:"accent"`
	OnAccent    string `json:"on_accent"`
	ActionStart string `json:"action_start"`
	ActionEnd   string `json:"action_end"`
	Success     string `json:"success"`
	Warning     string `json:"warning"`
	Danger      string `json:"danger"`
	Sale        string `json:"sale"`
	Link        string `json:"link"`
}

// Tokens is a theme pack's design tokens.
type Tokens struct {
	Day   Palette `json:"day"`
	Night Palette `json:"night"`
	// Tabs are colours per service tab (service key → colour), optional.
	Tabs map[string]string `json:"tabs,omitempty"`
	Type struct {
		Family string  `json:"family"`
		Scale  float64 `json:"scale"`
	} `json:"type"`
	Shape struct {
		RadiusScale float64 `json:"radius_scale"`
	} `json:"shape"`
	Depth   string `json:"depth"`
	Buttons struct {
		Style     string `json:"style"`
		Shape     string `json:"shape"`
		LabelCase string `json:"label_case"`
		Press     string `json:"press"`
	} `json:"buttons"`
	Icons  string `json:"icons"`
	Motion struct {
		Speed      float64 `json:"speed"`
		Transition string  `json:"transition"`
		Spring     float64 `json:"spring"`
	} `json:"motion"`
	Loader      string `json:"loader"`
	Haptics     string `json:"haptics"`
	Sound       bool   `json:"sound"`
	Celebration bool   `json:"celebration"`
	Splash      struct {
		Background string  `json:"background"`
		Seconds    float64 `json:"seconds"`
	} `json:"splash"`
}

// Allowed values (the fonts are the ones bundled in the apps).
var (
	families    = []string{"Montserrat", "Inter", "Noto Sans Devanagari"}
	depths      = []string{"flat", "soft", "studio", "glass"}
	btnStyles   = []string{"solid", "gradient", "raised", "outline"}
	btnShapes   = []string{"pill", "rounded"}
	labelCases  = []string{"sentence", "upper", "title"}
	presses     = []string{"sink", "scale", "none"}
	iconStyles  = []string{"outline", "3d"}
	transitions = []string{"fade", "slide", "shared_axis", "scale"}
	loaders     = []string{"shimmer", "pulse", "brand"}
	haptics     = []string{"off", "light", "medium"}
)

// hexColour is #RRGGBB.
var hexColour = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

// MinContrast is WCAG AA for normal text.
const MinContrast = 4.5

// luminance is the WCAG relative luminance of a #RRGGBB colour.
func luminance(c string) float64 {
	raw, _ := hex.DecodeString(c[1:])
	ch := func(v byte) float64 {
		x := float64(v) / 255
		if x <= 0.03928 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return 0.2126*ch(raw[0]) + 0.7152*ch(raw[1]) + 0.0722*ch(raw[2])
}

// Contrast is the WCAG contrast ratio of two colours (1 to 21).
func Contrast(a, b string) float64 {
	la, lb := luminance(a), luminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// pairs are the text-on-background pairs that must be readable (text, background).
func (p Palette) pairs() [][3]string {
	return [][3]string{
		{"ink on canvas", p.Ink, p.Canvas}, {"ink on surface", p.Ink, p.Surface}, {"ink on raised", p.Ink, p.Raised},
		{"ink2 on surface", p.Ink2, p.Surface}, {"muted on surface", p.Muted, p.Surface},
		{"button label on accent", p.OnAccent, p.Accent}, {"button label on gradient start", p.OnAccent, p.ActionStart},
		{"button label on gradient end", p.OnAccent, p.ActionEnd}, {"link on surface", p.Link, p.Surface},
		{"success on surface", p.Success, p.Surface}, {"warning on surface", p.Warning, p.Surface},
		{"danger on surface", p.Danger, p.Surface}, {"sale on surface", p.Sale, p.Surface},
	}
}

// colours lists every colour of a palette with its name.
func (p Palette) colours() map[string]string {
	return map[string]string{"canvas": p.Canvas, "surface": p.Surface, "raised": p.Raised, "recess": p.Recess, "ink": p.Ink, "ink2": p.Ink2,
		"muted": p.Muted, "accent": p.Accent, "on_accent": p.OnAccent, "action_start": p.ActionStart, "action_end": p.ActionEnd,
		"success": p.Success, "warning": p.Warning, "danger": p.Danger, "sale": p.Sale, "link": p.Link}
}

// ParseTokens reads tokens strictly: unknown fields are refused (a pack is data in a known shape).
func ParseTokens(raw []byte) (Tokens, error) {
	var t Tokens
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&t); err != nil {
		return t, fmt.Errorf("the tokens do not match the theme schema: %v", err)
	}
	return t, nil
}

// Check returns every problem with tokens (empty = the pack may be published).
func (t Tokens) Check() []string {
	var p []string
	for mode, pal := range map[string]Palette{"day": t.Day, "night": t.Night} {
		for name, c := range pal.colours() {
			if !hexColour.MatchString(c) {
				p = append(p, fmt.Sprintf("%s.%s must be a colour like #F4741C", mode, name))
			}
		}
		if len(p) > 0 {
			continue
		}
		for _, pair := range pal.pairs() {
			if r := Contrast(pair[1], pair[2]); r < MinContrast {
				p = append(p, fmt.Sprintf("%s: %s is hard to read (contrast %.2f:1, needs %.1f:1)", mode, pair[0], r, MinContrast))
			}
		}
	}
	for key, c := range t.Tabs {
		if !regexp.MustCompile(`^[a-z_]{2,40}$`).MatchString(key) || !hexColour.MatchString(c) {
			p = append(p, "tab colours are service keys with colours like #F4741C")
			break
		}
	}
	in := func(v string, list []string, name string) {
		if !slices.Contains(list, v) {
			p = append(p, fmt.Sprintf("%s must be one of %s", name, strings.Join(list, ", ")))
		}
	}
	in(t.Type.Family, families, "type.family")
	in(t.Depth, depths, "depth")
	in(t.Buttons.Style, btnStyles, "buttons.style")
	in(t.Buttons.Shape, btnShapes, "buttons.shape")
	in(t.Buttons.LabelCase, labelCases, "buttons.label_case")
	in(t.Buttons.Press, presses, "buttons.press")
	in(t.Icons, iconStyles, "icons")
	in(t.Motion.Transition, transitions, "motion.transition")
	in(t.Loader, loaders, "loader")
	in(t.Haptics, haptics, "haptics")
	if t.Type.Scale < 0.8 || t.Type.Scale > 1.4 || t.Shape.RadiusScale < 0 || t.Shape.RadiusScale > 3 || t.Motion.Speed < 0.5 || t.Motion.Speed > 2 ||
		t.Motion.Spring < 0 || t.Motion.Spring > 1 {
		p = append(p, "type scale 0.8–1.4, radius scale 0–3, motion speed 0.5–2, spring 0–1")
	}
	if !hexColour.MatchString(t.Splash.Background) || t.Splash.Seconds <= 0 || t.Splash.Seconds > 1.5 {
		p = append(p, "the splash needs a background colour and lasts at most 1.5 seconds")
	}
	return p
}

// Size limits of a pack's files (5.9).
const (
	maxPackBytes      = 5 << 20
	maxAnimationBytes = 500 << 10
)

// checkAssets checks a pack's files: known slots, public and ready files, each animation under
// 500 KB with an image fallback, and under 5 MB in all.
func checkAssets(ctx context.Context, q db.Querier, assets map[string]string) ([]string, error) {
	var p []string
	total := 0
	for slot, id := range assets {
		if !slotKeys[slot] {
			p = append(p, "unknown file slot "+slot)
			continue
		}
		var kind, visibility, status string
		var size int
		var fallback *string
		err := q.QueryRow(ctx, `SELECT kind, visibility, status, bytes, fallback_id::text FROM media_assets WHERE id::text = $1`, id).
			Scan(&kind, &visibility, &status, &size, &fallback)
		if db.IsNoRows(err) || (err == nil && (visibility != "public" || status != "ready")) {
			p = append(p, slot+": the file is missing or not public")
			continue
		}
		if err != nil {
			return nil, err
		}
		if kind == "lottie" && size > maxAnimationBytes {
			p = append(p, slot+": an animation must be under 500 KB")
		}
		if kind != "image" && fallback == nil {
			p = append(p, slot+": needs an image fallback")
		}
		total += size
	}
	if total > maxPackBytes {
		p = append(p, "the pack's files must be under 5 MB in all")
	}
	return p, nil
}

// ---------------------------------------------------------------- choosing and describing packs

// Manifest is what the apps download: tokens, files and a hash to check them by.
type Manifest struct {
	ID      string                 `json:"id"`
	Name    string                 `json:"name"`
	Version int                    `json:"version"`
	Tokens  json.RawMessage        `json:"tokens"`
	Assets  map[string]*media.View `json:"assets"`
	Hash    string                 `json:"hash"`
}

// Service runs the theme engine.
type Service struct {
	// Pool is the database.
	Pool *pgxpool.Pool
	// Tokens checks sign-in.
	Tokens *auth.Tokens
	// Media describes the pack's files.
	Media *media.Service
	// TrustProxy makes ClientIP read X-Forwarded-For (behind Caddy only).
	TrustProxy bool
	// OnChange runs after a pack is published, rolled back or retired (the start call's cache).
	OnChange func(ctx context.Context)
}

// manifest builds a pack's manifest. The hash covers the tokens, the files and the version, so any
// change gives a new hash.
func (s *Service) manifest(ctx context.Context, q db.Querier, id string) (*Manifest, error) {
	var m Manifest
	var tokens, assets []byte
	if err := q.QueryRow(ctx, `SELECT id::text, name, version, tokens, assets FROM theme_packs WHERE id::text = $1`, id).
		Scan(&m.ID, &m.Name, &m.Version, &tokens, &assets); err != nil {
		if db.IsNoRows(err) {
			return nil, httpx.NotFound("Theme not found.")
		}
		return nil, err
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, tokens); err != nil {
		return nil, err
	}
	m.Tokens = compact.Bytes()
	var ids map[string]string
	_ = json.Unmarshal(assets, &ids)
	m.Assets = map[string]*media.View{}
	for slot, mid := range ids {
		v, err := s.Media.Describe(ctx, q, mid)
		if err != nil {
			return nil, err
		}
		m.Assets[slot] = v
	}
	sum := sha256.New()
	fmt.Fprintf(sum, "%s|%d|%s|", m.ID, m.Version, m.Tokens)
	for _, s := range AnimationSlots {
		slot := s.Key
		if v := m.Assets[slot]; v != nil {
			fmt.Fprintf(sum, "%s=%s;", slot, v.URL)
		}
	}
	m.Hash = hex.EncodeToString(sum.Sum(nil))
	return &m, nil
}

// Current returns the pack an app shows in a city now: published, for this app or all apps, inside
// its schedule and cities, the highest priority first (a festival beats the default).
func (s *Service) Current(ctx context.Context, q db.Querier, app string, cityID int64, now time.Time) (*Manifest, error) {
	var id string
	err := q.QueryRow(ctx, `SELECT id::text FROM theme_packs WHERE status = 'published' AND scope IN ('all', $1)
		AND (starts_at IS NULL OR starts_at <= $2) AND (ends_at IS NULL OR ends_at > $2) AND (cardinality(city_ids) = 0 OR $3 = ANY(city_ids))
		ORDER BY priority DESC, (scope = $1) DESC, published_at DESC LIMIT 1`, app, now, cityID).Scan(&id)
	if db.IsNoRows(err) {
		return nil, nil // the apps keep their built-in default
	}
	if err != nil {
		return nil, err
	}
	return s.manifest(ctx, q, id)
}

// ---------------------------------------------------------------- the console

// Routes registers the theme endpoints.
func (s *Service) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/themes/{id}/manifest", s.publicManifest)
	look := perms.AdminRoute(s.Tokens, perms.AdminLookEdit)
	mux.Handle("GET /v1/admin/themes", perms.AdminRoute(s.Tokens, perms.AdminReadOnly)(http.HandlerFunc(s.list)))
	mux.Handle("POST /v1/admin/themes", look(http.HandlerFunc(s.create)))
	mux.Handle("PUT /v1/admin/themes/{id}", look(http.HandlerFunc(s.update)))
	mux.Handle("GET /v1/admin/themes/{id}/preview", perms.AdminRoute(s.Tokens, perms.AdminReadOnly)(http.HandlerFunc(s.preview)))
	mux.Handle("POST /v1/admin/themes/{id}/{action}", look(http.HandlerFunc(s.act)))
}

// publicManifest serves a published pack's manifest (no sign-in: the splash needs it), with its hash
// as the ETag.
func (s *Service) publicManifest(w http.ResponseWriter, r *http.Request) {
	var status string
	if err := s.Pool.QueryRow(r.Context(), `SELECT status FROM theme_packs WHERE id::text = $1`, r.PathValue("id")).Scan(&status); err != nil || status != "published" {
		httpx.WriteError(w, r, httpx.NotFound("Theme not found."))
		return
	}
	m, err := s.manifest(r.Context(), s.Pool, r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	etag := `"` + m.Hash + `"`
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "public, max-age=300")
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"theme": m})
}

// list shows every pack.
func (s *Service) list(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Pool.Query(r.Context(), `SELECT id::text, name, version, scope, festival, is_preset, status, starts_at, ends_at, city_ids, priority,
		submitted_by, approved_by, published_at FROM theme_packs ORDER BY status = 'published' DESC, updated_at DESC LIMIT 200`)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var id, name, scope, festival, status, sub, appr string
		var version, priority int
		var preset bool
		var starts, ends, published *time.Time
		var cities []int64
		err := row.Scan(&id, &name, &version, &scope, &festival, &preset, &status, &starts, &ends, &cities, &priority, &sub, &appr, &published)
		return map[string]any{"id": id, "name": name, "version": version, "scope": scope, "festival": festival, "is_preset": preset, "status": status,
			"starts_at": starts, "ends_at": ends, "city_ids": cities, "priority": priority, "submitted_by": sub, "approved_by": appr, "published_at": published}, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	// animation_slots lets the console show every file slot a pack may fill.
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"themes": list, "animation_slots": AnimationSlots})
}

// PackIn is a pack as the console sends it.
type PackIn struct {
	Name     string            `json:"name"`
	Scope    string            `json:"scope"`
	Festival string            `json:"festival"`
	Tokens   json.RawMessage   `json:"tokens"`
	Assets   map[string]string `json:"assets"`
	StartsAt *time.Time        `json:"starts_at"`
	EndsAt   *time.Time        `json:"ends_at"`
	CityIDs  []int64           `json:"city_ids"`
	Priority int               `json:"priority"`
	// CopyOf starts a draft from another pack (a preset).
	CopyOf string `json:"copy_of"`
}

// checkIn checks a pack's simple fields and schema (the contrast and files are checked again at submit).
func checkIn(in *PackIn) error {
	var v httpx.Validator
	in.Name = v.Text("name", in.Name, 2, 60)
	in.Festival = v.Text("festival", in.Festival, 0, 60)
	if in.Scope == "" {
		in.Scope = "all"
	}
	v.Check(slices.Contains([]string{"all", "customer", "partner", "pilot", "admin"}, in.Scope), "scope", "all, customer, partner, pilot or admin")
	v.Check(in.Priority >= 0 && in.Priority <= 100, "priority", "0 to 100")
	v.Check(in.StartsAt == nil || in.EndsAt == nil || in.EndsAt.After(*in.StartsAt), "ends_at", "after the start")
	v.Check(len(in.CityIDs) <= 50, "city_ids", "up to 50 cities")
	if err := v.Err(); err != nil {
		return err
	}
	if _, err := ParseTokens(in.Tokens); err != nil {
		return httpx.Unprocessable("bad_tokens", err.Error())
	}
	return nil
}

// create starts a draft (from tokens, or as a copy of another pack).
func (s *Service) create(w http.ResponseWriter, r *http.Request) {
	a := auth.MustPrincipal(r)
	var in PackIn
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.CopyOf != "" {
		var tokens, assets []byte
		if err := s.Pool.QueryRow(r.Context(), `SELECT tokens, assets FROM theme_packs WHERE id::text = $1`, in.CopyOf).Scan(&tokens, &assets); err != nil {
			httpx.WriteError(w, r, httpx.NotFound("Theme to copy not found."))
			return
		}
		if len(in.Tokens) == 0 {
			in.Tokens = tokens
		}
		if in.Assets == nil {
			_ = json.Unmarshal(assets, &in.Assets)
		}
	}
	if err := checkIn(&in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.Assets == nil {
		in.Assets = map[string]string{}
	}
	if in.CityIDs == nil {
		in.CityIDs = []int64{}
	}
	assets, _ := json.Marshal(in.Assets)
	var id string
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `INSERT INTO theme_packs (name, scope, festival, tokens, assets, starts_at, ends_at, city_ids, priority, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) RETURNING id::text`, in.Name, in.Scope, in.Festival, []byte(in.Tokens), assets, in.StartsAt, in.EndsAt,
			in.CityIDs, in.Priority, "admin:"+a.ID).Scan(&id); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "create", Entity: "theme_pack", EntityID: id})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"id": id})
}

// update changes a draft (a submitted or published pack cannot be edited: make a new draft).
func (s *Service) update(w http.ResponseWriter, r *http.Request) {
	a := auth.MustPrincipal(r)
	var in PackIn
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := checkIn(&in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.Assets == nil {
		in.Assets = map[string]string{}
	}
	if in.CityIDs == nil {
		in.CityIDs = []int64{}
	}
	assets, _ := json.Marshal(in.Assets)
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(r.Context(), `UPDATE theme_packs SET name = $2, scope = $3, festival = $4, tokens = $5, assets = $6, starts_at = $7, ends_at = $8,
			city_ids = $9, priority = $10, version = version + 1, updated_at = now() WHERE id::text = $1 AND status = 'draft'`,
			r.PathValue("id"), in.Name, in.Scope, in.Festival, []byte(in.Tokens), assets, in.StartsAt, in.EndsAt, in.CityIDs, in.Priority)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return httpx.Conflict("not_draft", "Only a draft can be changed; copy the pack to make a new draft.")
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "update", Entity: "theme_pack", EntityID: r.PathValue("id")})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// preview returns a pack's manifest and its check results without publishing it (the console
// draws it on device frames, Day and Night, for each app).
func (s *Service) preview(w http.ResponseWriter, r *http.Request) {
	m, err := s.manifest(r.Context(), s.Pool, r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	problems, err := s.problems(r.Context(), s.Pool, r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"theme": m, "problems": problems})
}

// problems runs every check on a stored pack.
func (s *Service) problems(ctx context.Context, q db.Querier, id string) ([]string, error) {
	var tokens, assets []byte
	if err := q.QueryRow(ctx, `SELECT tokens, assets FROM theme_packs WHERE id::text = $1`, id).Scan(&tokens, &assets); err != nil {
		return nil, err
	}
	t, err := ParseTokens(tokens)
	if err != nil {
		return []string{err.Error()}, nil
	}
	p := t.Check()
	var ids map[string]string
	_ = json.Unmarshal(assets, &ids)
	more, err := checkAssets(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	return append(p, more...), nil
}

// errChecks carries a pack's problems back to the console.
type errChecks []string

// Error implements error.
func (e errChecks) Error() string { return strings.Join(e, "; ") }

// act runs a workflow step: submit, approve, publish, rollback or retire.
//   - submit: the checks must pass;
//   - approve: by a different admin from the one who submitted (the database checks it too);
//   - publish: a pack shown in every city needs the second admin's approval first (four eyes);
//     publishing replaces the pack it takes over from (same scope and priority), which is kept for
//     the roll back;
//   - rollback: retires this pack and puts back the one it replaced.
func (s *Service) act(w http.ResponseWriter, r *http.Request) {
	a := auth.MustPrincipal(r)
	id, action := r.PathValue("id"), r.PathValue("action")
	who := "admin:" + a.ID
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		var status, scope, submitted, approved string
		var priority int
		var cities []int64
		var replaced *string
		err := tx.QueryRow(r.Context(), `SELECT status, scope, priority, city_ids, submitted_by, approved_by, replaced_id::text FROM theme_packs
			WHERE id::text = $1 FOR UPDATE`, id).Scan(&status, &scope, &priority, &cities, &submitted, &approved, &replaced)
		if db.IsNoRows(err) {
			return httpx.NotFound("Theme not found.")
		}
		if err != nil {
			return err
		}
		switch action {
		case "submit":
			if status != "draft" {
				return httpx.Conflict("bad_status", "Only a draft can be submitted.")
			}
			p, err := s.problems(r.Context(), tx, id)
			if err != nil {
				return err
			}
			if len(p) > 0 {
				return errChecks(p)
			}
			_, err = tx.Exec(r.Context(), `UPDATE theme_packs SET status = 'submitted', submitted_by = $2, approved_by = '', updated_at = now() WHERE id::text = $1`, id, who)
			if err != nil {
				return err
			}
		case "approve":
			if status != "submitted" {
				return httpx.Conflict("bad_status", "Only a submitted pack can be approved.")
			}
			if submitted == who {
				return httpx.Forbidden("A second admin must approve: you submitted this pack.")
			}
			if _, err := tx.Exec(r.Context(), `UPDATE theme_packs SET approved_by = $2, updated_at = now() WHERE id::text = $1`, id, who); err != nil {
				return err
			}
		case "publish":
			if status != "submitted" {
				return httpx.Conflict("bad_status", "Submit the pack first.")
			}
			if len(cities) == 0 && approved == "" {
				return httpx.Forbidden("A pack shown everywhere needs a second admin's approval first.")
			}
			p, err := s.problems(r.Context(), tx, id) // checked again: files may have broken since
			if err != nil {
				return err
			}
			if len(p) > 0 {
				return errChecks(p)
			}
			var prev *string
			_ = tx.QueryRow(r.Context(), `SELECT id::text FROM theme_packs WHERE status = 'published' AND scope = $1 AND priority = $2 AND id::text <> $3
				AND city_ids = $4 ORDER BY published_at DESC LIMIT 1`, scope, priority, id, cities).Scan(&prev)
			if prev != nil {
				if _, err := tx.Exec(r.Context(), `UPDATE theme_packs SET status = 'retired', updated_at = now() WHERE id::text = $1`, *prev); err != nil {
					return err
				}
			}
			m, err := s.manifest(r.Context(), tx, id)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(r.Context(), `UPDATE theme_packs SET status = 'published', published_at = now(), hash = $2, replaced_id = $3, updated_at = now()
				WHERE id::text = $1`, id, m.Hash, prev); err != nil {
				return err
			}
		case "rollback":
			if status != "published" {
				return httpx.Conflict("bad_status", "Only a published pack can be rolled back.")
			}
			if _, err := tx.Exec(r.Context(), `UPDATE theme_packs SET status = 'retired', updated_at = now() WHERE id::text = $1`, id); err != nil {
				return err
			}
			if replaced != nil {
				if _, err := tx.Exec(r.Context(), `UPDATE theme_packs SET status = 'published', published_at = now(), updated_at = now() WHERE id::text = $1`, *replaced); err != nil {
					return err
				}
			}
		case "retire":
			if status == "retired" {
				return httpx.Conflict("bad_status", "Already retired.")
			}
			if _, err := tx.Exec(r.Context(), `UPDATE theme_packs SET status = 'retired', updated_at = now() WHERE id::text = $1`, id); err != nil {
				return err
			}
		default:
			return httpx.NotFound("No such action.")
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: action, Entity: "theme_pack", EntityID: id})
	})
	var checks errChecks
	if errors.As(err, &checks) {
		httpx.WriteJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": map[string]any{"code": "theme_checks_failed",
			"message": "The pack cannot be published until these are fixed.", "details": map[string]any{"problems": []string(checks)}}})
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if s.OnChange != nil && (action == "publish" || action == "rollback" || action == "retire") {
		s.OnChange(r.Context())
	}
	w.WriteHeader(http.StatusNoContent)
}
