package studio

// The Studio workflow: DRAFT → IN_REVIEW (submit) → APPROVED_SCHEDULED (approve with a start time)
// → LIVE (publish now, or the schedule job at publish_at) → ARCHIVED. Reject sends a doc back to
// DRAFT with a note. Rollback serves an earlier published version again. Every move is audited;
// every publish writes a version row and queues the compile job in the same transaction.

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
)

// docFilter limits what a caller may list and touch (nil: an admin, everything).
type docFilter struct {
	scope string   // the only tenant scope allowed
	kinds []string // the only kinds allowed
}

func (f *docFilter) allows(d Doc) bool {
	return f == nil || (d.TenantScope == f.scope && slices.Contains(f.kinds, d.DocKind))
}

// listDocs answers GET docs?kind=&scope=&status=&q=&block=.
func (s *Service) listDocsWith(w http.ResponseWriter, r *http.Request, f *docFilter) {
	q := r.URL.Query()
	kind, scope, status, search := q.Get("kind"), q.Get("scope"), q.Get("status"), strings.TrimSpace(q.Get("q"))
	block := strings.TrimSpace(q.Get("block")) // only pages holding a block with this id
	if f != nil {
		scope = f.scope
	}
	if len(search) > 60 || len(scope) > 36 || len(kind) > 20 || len(status) > 20 || len(block) > 60 {
		httpx.WriteError(w, r, httpx.BadRequest("bad_query", "The search is too long."))
		return
	}
	var kinds []string
	if f != nil {
		kinds = f.kinds
	}
	rows, err := s.Pool.Query(r.Context(), `SELECT `+docColumns+` FROM studio_docs
		WHERE ($1 = '' OR doc_kind = $1) AND ($2 = '' OR tenant_scope = $2) AND ($3 = '' OR status = $3)
		AND ($4 = '' OR slug ILIKE '%' || $4 || '%' OR name ILIKE '%' || $4 || '%') AND ($5::text[] IS NULL OR doc_kind = ANY($5))
		AND ($6 = '' OR blocks @> jsonb_build_array(jsonb_build_object('id', $6::text)))
		ORDER BY updated_at DESC LIMIT 200`, kind, scope, status, likeSafe(search), kinds, block)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	docs, err := pgx.CollectRows(rows, scanDoc)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if docs == nil {
		docs = []Doc{}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"docs": docs})
}

// getDocWith answers GET docs/{id} with the doc and its published versions.
func (s *Service) getDocWith(w http.ResponseWriter, r *http.Request, f *docFilter) {
	d, err := loadDoc(r.Context(), s.Pool, r.PathValue("id"))
	if err == nil && !f.allows(d) {
		err = httpx.NotFound("Page not found.")
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	type ver struct {
		Version     int       `json:"version"`
		Etag        string    `json:"etag"`
		PublishedBy string    `json:"published_by"`
		PublishedAt time.Time `json:"published_at"`
	}
	rows, err := s.Pool.Query(r.Context(), `SELECT version, etag, published_by, published_at FROM studio_doc_versions
		WHERE doc_id = $1::uuid ORDER BY version DESC LIMIT 50`, d.ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	vs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (ver, error) {
		var v ver
		return v, row.Scan(&v.Version, &v.Etag, &v.PublishedBy, &v.PublishedAt)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if vs == nil {
		vs = []ver{}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"doc": d, "versions": vs})
}

// CreateIn is the body of POST docs.
type CreateIn struct {
	Slug        string `json:"slug"`
	DocKind     string `json:"doc_kind"`
	TenantScope string `json:"tenant_scope"`
	DocBody
}

// createWith answers POST docs: a new DRAFT.
func (s *Service) createWith(w http.ResponseWriter, r *http.Request, f *docFilter) {
	var in CreateIn
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	in.Slug = strings.TrimSpace(in.Slug)
	if in.TenantScope == "" {
		in.TenantScope = ScopeGlobal
	}
	if f != nil {
		in.TenantScope = f.scope
		if !slices.Contains(f.kinds, in.DocKind) {
			httpx.WriteError(w, r, httpx.Forbidden("Stores design their own store page only."))
			return
		}
	}
	d, err := s.create(r.Context(), r, in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"doc": d})
}

// create checks and inserts a new doc.
func (s *Service) create(ctx context.Context, r *http.Request, in CreateIn) (Doc, error) {
	keys, err := s.serviceKeys(ctx)
	if err != nil {
		return Doc{}, err
	}
	if err := Validate(in.DocKind, in.Slug, in.TenantScope, &in.DocBody, keys); err != nil {
		return Doc{}, err
	}
	_, by := actorOf(r)
	var d Doc
	err = db.WithTx(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := s.checkRefs(ctx, tx, in.DocKind, in.TenantScope, in.DocBody); err != nil {
			return err
		}
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM studio_docs WHERE tenant_scope = $1 AND slug = $2)`, in.TenantScope, in.Slug).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return httpx.Conflict("page_exists", "A page with this slug already exists; open it instead.")
		}
		var id string
		if err := tx.QueryRow(ctx, `INSERT INTO studio_docs (slug, doc_kind, tenant_scope, name, zone_ids, theme_spec, blocks, tabs, etag, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) RETURNING id::text`, in.Slug, in.DocKind, in.TenantScope, in.Name, in.ZoneIDs,
			rawJSON(in.ThemeSpec), rawJSON(in.Blocks), rawJSON(in.Tabs), bodyEtag(in.DocBody, 1), by).Scan(&id); err != nil {
			return err
		}
		var err error
		if d, err = loadDoc(ctx, tx, id); err != nil {
			return err
		}
		return s.logAction(r, tx, "create", d, nil)
	})
	return d, err
}

// checkRefs checks what a body points at in the database: zones, pictures and the store.
func (s *Service) checkRefs(ctx context.Context, q db.Querier, kind, scope string, b DocBody) error {
	if err := checkZones(ctx, q, b.ZoneIDs); err != nil {
		return err
	}
	if err := checkStoreScope(ctx, q, kind, scope); err != nil {
		return err
	}
	return checkMedia(ctx, q, b)
}

// saveWith answers PUT docs/{id} with a whole body: the working copy changes (a doc in review or
// scheduled goes back to DRAFT; what is live keeps being served until the next publish).
func (s *Service) saveWith(w http.ResponseWriter, r *http.Request, f *docFilter) {
	var in DocBody
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	keys, err := s.serviceKeys(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var d Doc
	err = db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		cur, err := lockDoc(r.Context(), tx, r.PathValue("id"))
		if err != nil {
			return err
		}
		if !f.allows(cur) {
			return httpx.NotFound("Page not found.")
		}
		if cur.Status == StatusArchived {
			return httpx.Conflict("archived", "This page is archived. Make a new one.")
		}
		if err := Validate(cur.DocKind, cur.Slug, cur.TenantScope, &in, keys); err != nil {
			return err
		}
		if err := s.checkRefs(r.Context(), tx, cur.DocKind, cur.TenantScope, in); err != nil {
			return err
		}
		status := StatusDraft
		if cur.Status == StatusLive && cur.LiveVersion != nil && bodyEtag(in, *cur.LiveVersion) == cur.Etag {
			status = StatusLive // nothing changed
		}
		if d, err = writeBody(r.Context(), tx, cur, in, status); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `UPDATE studio_docs SET publish_at = NULL, submitted_by = NULL,
			decided_by = CASE WHEN status = 'LIVE' THEN decided_by END WHERE id = $1::uuid`, d.ID); err != nil {
			return err
		}
		return s.logAction(r, tx, "save", d, nil)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"doc": d})
}

// move runs one workflow step on a doc under lock, then answers with the doc.
func (s *Service) move(w http.ResponseWriter, r *http.Request, f *docFilter, action string, from []string,
	step func(ctx context.Context, tx pgx.Tx, cur Doc, by string) error) {
	_, by := actorOf(r)
	var d Doc
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		cur, err := lockDoc(r.Context(), tx, r.PathValue("id"))
		if err != nil {
			return err
		}
		if !f.allows(cur) {
			return httpx.NotFound("Page not found.")
		}
		if from != nil && !slices.Contains(from, cur.Status) {
			return httpx.Conflict("bad_status", "This page is "+strings.ToLower(strings.ReplaceAll(cur.Status, "_", " "))+"; it cannot be "+action+"ed now.")
		}
		if err := step(r.Context(), tx, cur, by); err != nil {
			return err
		}
		if d, err = loadDoc(r.Context(), tx, cur.ID); err != nil {
			return err
		}
		return s.logAction(r, tx, action, d, nil)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if d.LiveVersion != nil {
		s.evict(r.Context(), d.TenantScope, d.Slug)
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"doc": d})
}

// submitWith answers POST docs/{id}/submit: DRAFT → IN_REVIEW.
func (s *Service) submitWith(w http.ResponseWriter, r *http.Request, f *docFilter) {
	s.move(w, r, f, "submit", []string{StatusDraft}, func(ctx context.Context, tx pgx.Tx, cur Doc, by string) error {
		_, err := tx.Exec(ctx, `UPDATE studio_docs SET status = 'IN_REVIEW', submitted_by = $2, decided_by = NULL, note = '', updated_at = now()
			WHERE id = $1::uuid`, cur.ID, by)
		return err
	})
}

// secondPair refuses an approval by whoever made or submitted the doc, unless the owner turned
// studio.require_two_admins off.
func (s *Service) secondPair(cur Doc, by string) error {
	if s.Settings == nil || !s.Settings.Bool("studio.require_two_admins") {
		return nil
	}
	if cur.CreatedBy == by || (cur.SubmittedBy != nil && *cur.SubmittedBy == by) {
		return httpx.Forbidden("Another admin must approve this page.")
	}
	return nil
}

// window is the optional schedule of an approval.
type window struct {
	PublishAt *time.Time `json:"publish_at"`
	ExpireAt  *time.Time `json:"expire_at"`
}

// check makes sure a schedule is sane: a start within six months, an end after the start and now.
func (win window) check(now time.Time) error {
	if win.PublishAt != nil && win.PublishAt.After(now.AddDate(0, 6, 0)) {
		return bad("Pick a start within the next six months.")
	}
	if win.ExpireAt != nil {
		start := now
		if win.PublishAt != nil && win.PublishAt.After(now) {
			start = *win.PublishAt
		}
		if !win.ExpireAt.After(start) {
			return bad("The end must be after the start and in the future.")
		}
	}
	return nil
}

// approve answers POST docs/{id}/approve {publish_at?, expire_at?}: with a future start the doc is
// APPROVED_SCHEDULED (the schedule job publishes it); otherwise it goes live now.
func (s *Service) approve(w http.ResponseWriter, r *http.Request) {
	var win window
	if err := decodeOptional(w, r, &win); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := win.check(time.Now()); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	s.move(w, r, nil, "approve", []string{StatusInReview, StatusScheduled}, func(ctx context.Context, tx pgx.Tx, cur Doc, by string) error {
		if err := s.secondPair(cur, by); err != nil {
			return err
		}
		if win.PublishAt != nil && win.PublishAt.After(time.Now()) {
			_, err := tx.Exec(ctx, `UPDATE studio_docs SET status = 'APPROVED_SCHEDULED', publish_at = $2, expire_at = $3, decided_by = $4,
				updated_at = now() WHERE id = $1::uuid`, cur.ID, win.PublishAt, win.ExpireAt, by)
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE studio_docs SET decided_by = $2 WHERE id = $1::uuid`, cur.ID, by); err != nil {
			return err
		}
		return goLive(ctx, tx, cur, by, win.ExpireAt)
	})
}

// publish answers POST docs/{id}/publish {expire_at?}: approve and go live now.
func (s *Service) publish(w http.ResponseWriter, r *http.Request) {
	var win window
	if err := decodeOptional(w, r, &win); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	win.PublishAt = nil
	if err := win.check(time.Now()); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	s.move(w, r, nil, "publish", []string{StatusInReview, StatusScheduled}, func(ctx context.Context, tx pgx.Tx, cur Doc, by string) error {
		if err := s.secondPair(cur, by); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE studio_docs SET decided_by = $2 WHERE id = $1::uuid`, cur.ID, by); err != nil {
			return err
		}
		return goLive(ctx, tx, cur, by, win.ExpireAt)
	})
}

// schedule answers POST docs/{id}/schedule {publish_at, expire_at?}: approve for a future start.
func (s *Service) schedule(w http.ResponseWriter, r *http.Request) {
	var win window
	if err := httpx.DecodeJSON(w, r, &win); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if win.PublishAt == nil || !win.PublishAt.After(time.Now()) {
		httpx.WriteError(w, r, bad("Pick a start in the future (or publish now)."))
		return
	}
	if err := win.check(time.Now()); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	s.move(w, r, nil, "schedule", []string{StatusInReview, StatusScheduled}, func(ctx context.Context, tx pgx.Tx, cur Doc, by string) error {
		if err := s.secondPair(cur, by); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE studio_docs SET status = 'APPROVED_SCHEDULED', publish_at = $2, expire_at = $3, decided_by = $4,
			updated_at = now() WHERE id = $1::uuid`, cur.ID, win.PublishAt, win.ExpireAt, by)
		return err
	})
}

// reject answers POST docs/{id}/reject {note}: back to DRAFT with the reason.
func (s *Service) reject(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Note string `json:"note"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	in.Note = strings.TrimSpace(in.Note)
	if len(in.Note) < 3 || len(in.Note) > 300 {
		httpx.WriteError(w, r, bad("Say why in 3 to 300 letters."))
		return
	}
	s.move(w, r, nil, "reject", []string{StatusInReview, StatusScheduled}, func(ctx context.Context, tx pgx.Tx, cur Doc, by string) error {
		status := StatusDraft
		if cur.LiveVersion != nil && *cur.LiveVersion == cur.Version {
			status = StatusLive
		}
		_, err := tx.Exec(ctx, `UPDATE studio_docs SET status = $2, note = $3, decided_by = $4, publish_at = NULL, updated_at = now()
			WHERE id = $1::uuid`, cur.ID, status, in.Note, by)
		return err
	})
}

// rollback answers POST docs/{id}/rollback {version}: an earlier published version is served
// again and becomes the working copy.
func (s *Service) rollback(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Version int `json:"version"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	s.move(w, r, nil, "rollback", nil, func(ctx context.Context, tx pgx.Tx, cur Doc, by string) error {
		var blocks, tabs, theme []byte
		var zones []int64
		var etag string
		err := tx.QueryRow(ctx, `SELECT blocks, tabs, theme_spec, zone_ids, etag FROM studio_doc_versions WHERE doc_id = $1::uuid AND version = $2`,
			cur.ID, in.Version).Scan(&blocks, &tabs, &theme, &zones, &etag)
		if db.IsNoRows(err) {
			return httpx.NotFound("That version was never published.")
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE studio_docs SET blocks = $2, tabs = $3, theme_spec = $4, zone_ids = $5, etag = $6, version = $7,
			note = '', updated_at = now() WHERE id = $1::uuid`, cur.ID, blocks, tabs, theme, zones, etag, in.Version); err != nil {
			return err
		}
		d, err := loadDoc(ctx, tx, cur.ID)
		if err != nil {
			return err
		}
		return goLive(ctx, tx, d, by, nil)
	})
}

// archive answers POST docs/{id}/archive: the page stops being served.
func (s *Service) archive(w http.ResponseWriter, r *http.Request) {
	s.move(w, r, nil, "archive", nil, func(ctx context.Context, tx pgx.Tx, cur Doc, by string) error {
		if cur.Status == StatusArchived {
			return httpx.Conflict("bad_status", "This page is already archived.")
		}
		_, err := tx.Exec(ctx, `UPDATE studio_docs SET status = 'ARCHIVED', publish_at = NULL, decided_by = $2, updated_at = now()
			WHERE id = $1::uuid`, cur.ID, by)
		return err
	})
}

// decodeOptional reads a JSON body that may be empty.
func decodeOptional(w http.ResponseWriter, r *http.Request, v any) error {
	if r.ContentLength == 0 {
		return nil
	}
	return httpx.DecodeJSON(w, r, v)
}

// blocksCatalogue answers GET /v1/admin/studio/blocks: every block type with its card variants,
// data ref kinds and rules, so the Studio builds its pickers from the server.
func (s *Service) blocksCatalogue(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"blocks": BlockCatalogue(), "card_variants": CardVariants, "doc_kinds": DocKinds,
		"action_types": ActionTypes, "data_ref_kinds": DataRefKinds, "dynamic_rules": DynamicRules, "slot_keys": SlotKeys,
		"fields": BlockFields(), "field_labels": FieldLabels, "lego_kinds": LegoKinds, "lego_icons": LegoIcons})
}

// palettes answers GET /v1/admin/studio/palettes: the 16 palettes and the theme presets.
func (s *Service) palettes(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"palettes": Palettes, "presets": ThemePresets,
		"cta": map[string]string{"cta": CTAColor, "on_cta": OnCTAColor}})
}

// shuffle answers GET /v1/admin/studio/palettes/shuffle?current=&seed=: another palette.
func (s *Service) shuffle(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	seed := q.Get("seed")
	if seed == "" {
		seed = strconv.FormatInt(time.Now().UnixNano(), 10)
	}
	if len(seed) > 64 {
		httpx.WriteError(w, r, httpx.BadRequest("bad_seed", "The seed is too long."))
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"palette": ShufflePalette(q.Get("current"), seed)})
}

// setFlagship answers PUT /v1/admin/stores/{id}/flagship {enabled}: lets a store design a flagship page.
func (s *Service) setFlagship(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Enabled bool `json:"enabled"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	id := r.PathValue("id")
	if !uuidRe.MatchString(id) {
		httpx.WriteError(w, r, httpx.NotFound("Store not found."))
		return
	}
	a, _ := actorOf(r)
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(r.Context(), `UPDATE stores SET flagship_enabled = $2 WHERE id = $1::uuid`, id, in.Enabled)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return httpx.NotFound("Store not found.")
		}
		if !in.Enabled {
			// A flagship page that is no longer allowed stops being served.
			if _, err := tx.Exec(r.Context(), `UPDATE studio_docs SET status = 'ARCHIVED', updated_at = now()
				WHERE tenant_scope = $1 AND doc_kind = 'MERCHANT_FLAGSHIP' AND status <> 'ARCHIVED'`, id); err != nil {
				return err
			}
		}
		return logStore(r, tx, a.Actor(), s.TrustProxy, id, in.Enabled)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if !in.Enabled {
		s.evictScope(r.Context(), id)
	}
	w.WriteHeader(http.StatusNoContent)
}
