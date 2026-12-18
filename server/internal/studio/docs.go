package studio

// Studio docs in Postgres: the working copy (studio_docs) and the published versions
// (studio_doc_versions, never changed). Serving always reads a published version.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
)

const docColumns = `id::text, slug, doc_kind, tenant_scope, name, zone_ids, theme_spec, blocks, tabs, status, publish_at, expire_at,
	version, etag, live_version, note, created_by, submitted_by, decided_by, created_at, updated_at`

// scanDoc reads one studio_docs row.
func scanDoc(row pgx.CollectableRow) (Doc, error) {
	var d Doc
	var theme, blocks, tabs []byte
	err := row.Scan(&d.ID, &d.Slug, &d.DocKind, &d.TenantScope, &d.Name, &d.ZoneIDs, &theme, &blocks, &tabs, &d.Status, &d.PublishAt,
		&d.ExpireAt, &d.Version, &d.Etag, &d.LiveVersion, &d.Note, &d.CreatedBy, &d.SubmittedBy, &d.DecidedBy, &d.CreatedAt, &d.UpdatedAt)
	if err != nil {
		return d, err
	}
	if err := json.Unmarshal(theme, &d.ThemeSpec); err != nil {
		return d, err
	}
	if err := json.Unmarshal(blocks, &d.Blocks); err != nil {
		return d, err
	}
	if err := json.Unmarshal(tabs, &d.Tabs); err != nil {
		return d, err
	}
	if d.ZoneIDs == nil {
		d.ZoneIDs = []int64{}
	}
	return d, nil
}

func docQuery(ctx context.Context, q db.Querier, sql string, args ...any) (Doc, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return Doc{}, err
	}
	d, err := pgx.CollectOneRow(rows, scanDoc)
	if db.IsNoRows(err) {
		return d, httpx.NotFound("Page not found.")
	}
	return d, err
}

// loadDoc reads a doc by id.
func loadDoc(ctx context.Context, q db.Querier, id string) (Doc, error) {
	if !uuidRe.MatchString(id) {
		return Doc{}, httpx.NotFound("Page not found.")
	}
	return docQuery(ctx, q, `SELECT `+docColumns+` FROM studio_docs WHERE id = $1::uuid`, id)
}

// lockDoc reads a doc for update.
func lockDoc(ctx context.Context, tx pgx.Tx, id string) (Doc, error) {
	if !uuidRe.MatchString(id) {
		return Doc{}, httpx.NotFound("Page not found.")
	}
	return docQuery(ctx, tx, `SELECT `+docColumns+` FROM studio_docs WHERE id = $1::uuid FOR UPDATE`, id)
}

// bodyEtag is the stable fingerprint of a version's content.
func bodyEtag(b DocBody, version int) string {
	sum := sha256.Sum256(rawJSON(struct {
		V int `json:"v"`
		DocBody
	}{version, b}))
	return "v" + strconv.Itoa(version) + "-" + hex.EncodeToString(sum[:12])
}

// nextVersion is the number a new published version gets.
func nextVersion(ctx context.Context, q db.Querier, docID string) (int, error) {
	var n int
	err := q.QueryRow(ctx, `SELECT coalesce(max(version), 0) + 1 FROM studio_doc_versions WHERE doc_id = $1::uuid`, docID).Scan(&n)
	return n, err
}

// published reports whether a version of a doc has been published.
func published(ctx context.Context, q db.Querier, docID string, version int) (bool, error) {
	var ok bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM studio_doc_versions WHERE doc_id = $1::uuid AND version = $2)`, docID, version).Scan(&ok)
	return ok, err
}

// writeBody saves a doc's working copy (validated). A copy whose version was already published
// becomes the next version.
func writeBody(ctx context.Context, tx pgx.Tx, d Doc, b DocBody, status string) (Doc, error) {
	version := d.Version
	if done, err := published(ctx, tx, d.ID, version); err != nil {
		return d, err
	} else if done {
		if version, err = nextVersion(ctx, tx, d.ID); err != nil {
			return d, err
		}
	}
	etag := bodyEtag(b, version)
	_, err := tx.Exec(ctx, `UPDATE studio_docs SET name = $2, zone_ids = $3, theme_spec = $4, blocks = $5, tabs = $6, version = $7, etag = $8,
		status = $9, updated_at = now() WHERE id = $1::uuid`, d.ID, b.Name, b.ZoneIDs, rawJSON(b.ThemeSpec), rawJSON(b.Blocks), rawJSON(b.Tabs),
		version, etag, status)
	if err != nil {
		return d, err
	}
	return loadDoc(ctx, tx, d.ID)
}

// goLive publishes the working copy (or an earlier version when rollbackTo > 0): the version row is
// written, the doc points at it, and the compile job is queued in the same transaction.
func goLive(ctx context.Context, tx pgx.Tx, d Doc, by string, expireAt *time.Time) error {
	b := d.Body()
	if _, err := tx.Exec(ctx, `INSERT INTO studio_doc_versions (doc_id, version, blocks, tabs, theme_spec, zone_ids, etag, published_by)
		VALUES ($1::uuid, $2, $3, $4, $5, $6, $7, $8) ON CONFLICT (doc_id, version) DO NOTHING`,
		d.ID, d.Version, rawJSON(b.Blocks), rawJSON(b.Tabs), rawJSON(b.ThemeSpec), b.ZoneIDs, d.Etag, by); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE studio_docs SET status = 'LIVE', prev_live_version = CASE WHEN live_version = $2 THEN prev_live_version ELSE live_version END,
		live_version = $2, publish_at = NULL, expire_at = $3, decided_by = coalesce(decided_by, $4), updated_at = now() WHERE id = $1::uuid`,
		d.ID, d.Version, expireAt, by); err != nil {
		return err
	}
	return enqueueCompile(ctx, tx, d.ID)
}

// actorOf is the signed-in caller and how docs record them ("admin:<id>", "partner:<id>").
func actorOf(r *http.Request) (auth.Principal, string) {
	a := auth.MustPrincipal(r)
	return a, a.Kind + ":" + a.ID
}

// logAction writes a Studio change to the audit log.
func (s *Service) logAction(r *http.Request, tx pgx.Tx, action string, d Doc, extra any) error {
	a, _ := actorOf(r)
	return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: action, Entity: "studio_doc",
		EntityID: d.ID, After: map[string]any{"slug": d.Slug, "doc_kind": d.DocKind, "tenant_scope": d.TenantScope, "version": d.Version, "extra": extra}})
}

// serviceKeys is every service key that exists (for validation).
func (s *Service) serviceKeys(ctx context.Context) (map[string]bool, error) {
	keys, err := s.Catalog.Keys(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(keys))
	for _, k := range keys {
		out[k] = true
	}
	return out, nil
}

// checkZones refuses zones that do not exist.
func checkZones(ctx context.Context, q db.Querier, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	var n int
	if err := q.QueryRow(ctx, `SELECT count(*) FROM zones WHERE id = ANY($1)`, ids).Scan(&n); err != nil {
		return err
	}
	if n != len(ids) {
		return bad("One of the zones does not exist.")
	}
	return nil
}

// checkMedia refuses pictures that are not ready public files.
func checkMedia(ctx context.Context, q db.Querier, b DocBody) error {
	ids := mediaIDs(b)
	if len(ids) == 0 {
		return nil
	}
	var n int
	if err := q.QueryRow(ctx, `SELECT count(DISTINCT id) FROM media_assets WHERE id::text = ANY($1) AND visibility = 'public' AND status = 'ready'`,
		ids).Scan(&n); err != nil {
		return err
	}
	uniq := map[string]bool{}
	for _, id := range ids {
		uniq[id] = true
	}
	if n != len(uniq) {
		return bad("Upload every picture first (public, ready files).")
	}
	return nil
}

// checkStoreScope makes sure a merchant doc's store exists, and that a flagship page is allowed.
func checkStoreScope(ctx context.Context, q db.Querier, kind, scope string) error {
	if scope == ScopeGlobal {
		return nil
	}
	var flagship bool
	if err := q.QueryRow(ctx, `SELECT flagship_enabled FROM stores WHERE id::text = $1`, scope).Scan(&flagship); err != nil {
		if db.IsNoRows(err) {
			return bad("Unknown store.")
		}
		return err
	}
	if kind == KindMerchantFlagship && !flagship {
		return httpx.Forbidden("This store may not have a flagship page yet. HyperLocall turns it on.")
	}
	return nil
}

// mediaIDs lists every picture a body uses.
func mediaIDs(b DocBody) []string {
	var out []string
	for _, t := range b.Tabs {
		if t.IconMediaID != "" {
			out = append(out, t.IconMediaID)
		}
	}
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case []any:
			for _, it := range x {
				walk(it)
			}
		case map[string]any:
			for k, val := range x {
				if s, ok := val.(string); ok && (k == "media_id" || len(k) > 9 && k[len(k)-9:] == "_media_id") {
					out = append(out, s)
					continue
				}
				walk(val)
			}
		}
	}
	for _, bl := range b.Blocks {
		walk(bl.Props)
	}
	return out
}

// logStore audits a store's flagship switch.
func logStore(r *http.Request, tx pgx.Tx, actor audit.Actor, trustProxy bool, storeID string, on bool) error {
	return audit.Log(r.Context(), tx, audit.Entry{Actor: actor, IP: httpx.ClientIP(r, trustProxy), Action: "flagship", Entity: "store",
		EntityID: storeID, After: map[string]any{"flagship_enabled": on}})
}
