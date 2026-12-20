package studio

// Compiling: the worker turns a doc's live version into the blueprint the apps get (pictures
// expanded to their CDN copies and blurhash, the palette resolved, all three languages kept) and
// stores it in Valkey under sdui:doc:{scope}:{slug}:{zone} ("all" when the doc is for every zone),
// with the etag precomputed. Publishing evicts the old keys at once and queues studio.compile;
// a reader that misses Valkey compiles from Postgres and fills the key, so losing Valkey never
// breaks a screen.

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/cache"
	"hyperlocall/internal/db"
	"hyperlocall/internal/jobs"
	"hyperlocall/internal/media"
)

// Job kinds.
const (
	JobCompile      = "studio.compile"
	JobSchedule     = "studio.schedule"
	JobRecompileAll = "studio.recompile_all"
)

// systemActor is who the schedule job acts as.
const systemActor = "system:" + JobSchedule

// RegisterJobs adds the compile, schedule and safety-net jobs.
func (s *Service) RegisterJobs(w *jobs.Worker) []jobs.Periodic {
	w.Handle(JobCompile, func(ctx context.Context, payload json.RawMessage) error {
		var in struct {
			DocID string `json:"doc_id"`
		}
		if err := json.Unmarshal(payload, &in); err != nil || !uuidRe.MatchString(in.DocID) {
			return jobs.Permanent(errors.New("studio.compile: bad payload"))
		}
		return s.Compile(ctx, in.DocID)
	})
	w.Handle(JobSchedule, func(ctx context.Context, _ json.RawMessage) error { return s.RunSchedule(ctx) })
	w.Handle(JobRecompileAll, func(ctx context.Context, _ json.RawMessage) error { return s.RecompileAll(ctx) })
	return []jobs.Periodic{{Kind: JobSchedule, Every: time.Minute}, {Kind: JobRecompileAll, Every: time.Hour}}
}

// enqueueCompile queues the compile of a doc (in the caller's transaction).
func enqueueCompile(ctx context.Context, q db.Querier, docID string) error {
	return jobs.Enqueue(ctx, q, JobCompile, map[string]string{"doc_id": docID}, jobs.Dedupe(JobCompile+":"+docID))
}

// docKey is where a compiled doc lives in Valkey.
func docKey(scope, slug, zone string) string { return "sdui:doc:" + scope + ":" + slug + ":" + zone }

// idxKey lists the doc keys written for a doc, so a recompile or an eviction removes them all.
func idxKey(scope, slug string) string { return "sdui:idx:" + scope + ":" + slug }

// zoneKeys are the keys a compiled doc is stored under.
func zoneKeys(c *Compiled) []string {
	if len(c.ZoneIDs) == 0 {
		return []string{docKey(c.TenantScope, c.Slug, "all")}
	}
	out := make([]string, 0, len(c.ZoneIDs))
	for _, z := range c.ZoneIDs {
		out = append(out, docKey(c.TenantScope, c.Slug, strconv.FormatInt(z, 10)))
	}
	return out
}

// Compile stores a doc's live version in Valkey (or removes it when nothing is live).
func (s *Service) Compile(ctx context.Context, docID string) error {
	// A city copy may have gone live or been taken down: look again on the next request.
	s.copies.forget()
	var scope, slug string
	err := s.Pool.QueryRow(ctx, `SELECT tenant_scope, slug FROM studio_docs WHERE id = $1::uuid`, docID).Scan(&scope, &slug)
	if db.IsNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	c, err := s.liveFromDB(ctx, scope, slug)
	if err != nil {
		return err
	}
	if c == nil {
		s.evict(ctx, scope, slug)
		return nil
	}
	return s.store(ctx, c)
}

// RecompileAll compiles every live doc again (hourly safety net after a Valkey restart or flush).
func (s *Service) RecompileAll(ctx context.Context) error {
	rows, err := s.Pool.Query(ctx, `SELECT id::text FROM studio_docs WHERE live_version IS NOT NULL AND status <> 'ARCHIVED'`)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := s.Compile(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

// liveFromDB compiles a doc's live version from Postgres (nil when nothing is live).
func (s *Service) liveFromDB(ctx context.Context, scope, slug string) (*Compiled, error) {
	var c Compiled
	var blocks, tabs, theme []byte
	err := s.Pool.QueryRow(ctx, `SELECT d.id::text, d.slug, d.doc_kind, d.tenant_scope, d.expire_at, v.version, v.etag, v.zone_ids,
		v.blocks, v.tabs, v.theme_spec
		FROM studio_docs d JOIN studio_doc_versions v ON v.doc_id = d.id AND v.version = d.live_version
		WHERE d.tenant_scope = $1 AND d.slug = $2 AND d.status <> 'ARCHIVED' AND (d.expire_at IS NULL OR d.expire_at > now())`,
		scope, slug).Scan(&c.DocID, &c.Slug, &c.DocKind, &c.TenantScope, &c.ExpireAt, &c.Version, &c.Etag, &c.ZoneIDs, &blocks, &tabs, &theme)
	if db.IsNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var spec ThemeSpec
	if err := json.Unmarshal(theme, &spec); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(blocks, &c.Blocks); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(tabs, &c.Tabs); err != nil {
		return nil, err
	}
	dropBlanks(c.Blocks)
	if c.ZoneIDs == nil {
		c.ZoneIDs = []int64{}
	}
	c.Theme = ResolveTheme(spec)
	if err := s.expandMedia(ctx, &c); err != nil {
		return nil, err
	}
	return &c, nil
}

// CompileBody compiles an unsaved body (Studio preview): the same result a publish would give.
func (s *Service) CompileBody(ctx context.Context, kind, scope, slug string, b DocBody) (*Compiled, error) {
	c := &Compiled{Slug: slug, DocKind: kind, TenantScope: scope, Version: 0, Etag: bodyEtag(b, 0), ZoneIDs: b.ZoneIDs,
		Theme: ResolveTheme(b.ThemeSpec)}
	// A deep copy, so expanding pictures never touches the caller's body.
	if err := json.Unmarshal(rawJSON(b.Blocks), &c.Blocks); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(rawJSON(b.Tabs), &c.Tabs); err != nil {
		return nil, err
	}
	dropBlanks(c.Blocks)
	return c, s.expandMedia(ctx, c)
}

// expandMedia puts each picture's view next to its id: media_id → media, x_media_id → x_media,
// and a tab's icon_media_id → icon.
func (s *Service) expandMedia(ctx context.Context, c *Compiled) error {
	if s.Media == nil {
		return nil
	}
	ids := mediaIDs(DocBody{Blocks: c.Blocks, Tabs: c.Tabs})
	if len(ids) == 0 {
		return nil
	}
	views, err := s.Media.Cards(ctx, s.Pool, ids)
	if err != nil {
		return err
	}
	for i := range c.Tabs {
		c.Tabs[i].Icon = views[c.Tabs[i].IconMediaID]
	}
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case []any:
			for _, it := range x {
				walk(it)
			}
		case map[string]any:
			add := map[string]*media.View{}
			for k, val := range x {
				if id, ok := val.(string); ok && (k == "media_id" || strings.HasSuffix(k, "_media_id")) {
					if view := views[id]; view != nil {
						add[strings.TrimSuffix(k, "_id")] = view
					}
					continue
				}
				walk(val)
			}
			for k, view := range add {
				x[k] = view
			}
		}
	}
	for i := range c.Blocks {
		walk(c.Blocks[i].Props)
	}
	return nil
}

// store writes a compiled doc under its zone keys and removes keys it no longer uses.
func (s *Service) store(ctx context.Context, c *Compiled) error {
	if s.Cache == nil {
		return nil
	}
	keys := zoneKeys(c)
	if old, err := s.Cache.Get(ctx, idxKey(c.TenantScope, c.Slug)); err == nil {
		var was []string
		if json.Unmarshal(old, &was) == nil {
			var stale []string
			for _, k := range was {
				if !slices.Contains(keys, k) {
					stale = append(stale, k)
				}
			}
			if len(stale) > 0 {
				if err := s.Cache.Delete(ctx, stale...); err != nil {
					return err
				}
			}
		}
	}
	body := rawJSON(c)
	for _, k := range keys {
		if err := s.Cache.Set(ctx, k, body, compiledTTL); err != nil {
			return err
		}
	}
	return s.Cache.Set(ctx, idxKey(c.TenantScope, c.Slug), rawJSON(keys), compiledTTL)
}

// evict removes a doc's compiled keys (the next reader compiles from Postgres).
func (s *Service) evict(ctx context.Context, scope, slug string) {
	if s.Cache == nil {
		return
	}
	keys := []string{docKey(scope, slug, "all"), idxKey(scope, slug)}
	if old, err := s.Cache.Get(ctx, idxKey(scope, slug)); err == nil {
		var was []string
		if json.Unmarshal(old, &was) == nil {
			keys = append(keys, was...)
		}
	}
	if err := s.Cache.Delete(ctx, keys...); err != nil {
		slog.WarnContext(ctx, "studio: evict failed", "scope", scope, "slug", slug, "err", err)
	}
}

// evictScope evicts every doc of a tenant scope.
func (s *Service) evictScope(ctx context.Context, scope string) {
	rows, err := s.Pool.Query(ctx, `SELECT slug FROM studio_docs WHERE tenant_scope = $1`, scope)
	if err != nil {
		return
	}
	slugs, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return
	}
	for _, slug := range slugs {
		s.evict(ctx, scope, slug)
	}
}

// compiled finds the live blueprint of a doc for a zone: Valkey first (the zone's key, then the
// all-zones key), then Postgres (filling Valkey). Nil when nothing is live for this zone.
func (s *Service) compiled(ctx context.Context, scope, slug string, zone int64) (*Compiled, error) {
	now := time.Now()
	usable := func(c *Compiled) bool { return c.ExpireAt == nil || c.ExpireAt.After(now) }
	if s.Cache != nil {
		var try []string
		if zone > 0 {
			try = append(try, docKey(scope, slug, strconv.FormatInt(zone, 10)))
		}
		try = append(try, docKey(scope, slug, "all"))
		for _, k := range try {
			raw, err := s.Cache.Get(ctx, k)
			if err != nil {
				if !errors.Is(err, cache.ErrMiss) {
					slog.WarnContext(ctx, "studio: cache read failed, using the database", "err", err)
				}
				continue
			}
			var c Compiled
			if json.Unmarshal(raw, &c) == nil && usable(&c) {
				return &c, nil
			}
		}
	}
	v, err, _ := s.flight.Do(scope+"\x00"+slug, func() (any, error) {
		c, err := s.liveFromDB(ctx, scope, slug)
		if err != nil || c == nil {
			return c, err
		}
		if err := s.store(ctx, c); err != nil {
			slog.WarnContext(ctx, "studio: cache fill failed", "err", err)
		}
		return c, nil
	})
	if err != nil {
		return nil, err
	}
	c, _ := v.(*Compiled)
	if c == nil || (len(c.ZoneIDs) > 0 && !slices.Contains(c.ZoneIDs, zone)) {
		return nil, nil
	}
	return c, nil
}

// RunSchedule publishes approved docs whose start has come, and ends live versions whose time is
// up (the version that was live before comes back; with none, the page is archived).
func (s *Service) RunSchedule(ctx context.Context) error {
	rows, err := s.Pool.Query(ctx, `SELECT id::text FROM studio_docs WHERE status = 'APPROVED_SCHEDULED' AND publish_at <= now()
		ORDER BY publish_at LIMIT 50`)
	if err != nil {
		return err
	}
	due, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, id := range due {
		var d Doc
		err := db.WithTx(ctx, s.Pool, func(tx pgx.Tx) error {
			cur, err := lockDoc(ctx, tx, id)
			if err != nil || cur.Status != StatusScheduled || cur.PublishAt == nil || cur.PublishAt.After(time.Now()) {
				return err
			}
			if err := goLive(ctx, tx, cur, systemActor, cur.ExpireAt); err != nil {
				return err
			}
			d = cur
			return audit.Log(ctx, tx, audit.Entry{Actor: audit.Actor{Kind: audit.ActorSystem, ID: JobSchedule}, Action: "scheduled_live",
				Entity: "studio_doc", EntityID: id, After: map[string]any{"slug": cur.Slug, "version": cur.Version}})
		})
		if err != nil {
			return err
		}
		if d.ID != "" {
			s.evict(ctx, d.TenantScope, d.Slug)
		}
	}
	rows, err = s.Pool.Query(ctx, `SELECT id::text FROM studio_docs WHERE live_version IS NOT NULL AND status <> 'ARCHIVED'
		AND expire_at IS NOT NULL AND expire_at <= now() LIMIT 50`)
	if err != nil {
		return err
	}
	ended, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, id := range ended {
		var d Doc
		err := db.WithTx(ctx, s.Pool, func(tx pgx.Tx) error {
			cur, err := lockDoc(ctx, tx, id)
			if err != nil || cur.ExpireAt == nil || cur.ExpireAt.After(time.Now()) {
				return err
			}
			var restored *int
			if err := tx.QueryRow(ctx, `UPDATE studio_docs SET live_version = prev_live_version, prev_live_version = NULL, expire_at = NULL,
				status = CASE WHEN prev_live_version IS NULL THEN 'ARCHIVED' ELSE 'DRAFT' END, updated_at = now()
				WHERE id = $1::uuid RETURNING live_version`, id).Scan(&restored); err != nil {
				return err
			}
			if err := enqueueCompile(ctx, tx, id); err != nil {
				return err
			}
			d = cur
			return audit.Log(ctx, tx, audit.Entry{Actor: audit.Actor{Kind: audit.ActorSystem, ID: JobSchedule}, Action: "scheduled_end",
				Entity: "studio_doc", EntityID: id, After: map[string]any{"slug": cur.Slug, "ended": cur.LiveVersion, "restored": restored}})
		})
		if err != nil {
			return err
		}
		if d.ID != "" {
			s.evict(ctx, d.TenantScope, d.Slug)
		}
	}
	return nil
}
