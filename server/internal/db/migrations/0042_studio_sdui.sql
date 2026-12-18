-- 0042: the Studio becomes one server-driven screen engine (SDUI). Every screen the apps draw is a
-- studio doc: a typed kind, a slug, a tenant scope (GLOBAL or one store), the zones it is for, a
-- theme preset and an ordered list of the 14 canonical blocks. Publishing writes an immutable
-- version row; the worker compiles the live version into Valkey.
--
-- The old section/Lego docs are kept read-only in studio_docs_legacy (dropped in a later stage).

ALTER TABLE studio_preview_tokens DROP CONSTRAINT IF EXISTS studio_preview_tokens_doc_id_fkey;
DELETE FROM studio_preview_tokens;

ALTER TABLE studio_docs RENAME TO studio_docs_legacy;
ALTER INDEX IF EXISTS studio_docs_pkey RENAME TO studio_docs_legacy_pkey;
ALTER INDEX IF EXISTS studio_docs_page_page_ref_version_key RENAME TO studio_docs_legacy_page_ref_version_key;
ALTER INDEX IF EXISTS studio_docs_one_live RENAME TO studio_docs_legacy_one_live;
ALTER INDEX IF EXISTS studio_docs_due RENAME TO studio_docs_legacy_due;
ALTER INDEX IF EXISTS studio_docs_live_from RENAME TO studio_docs_legacy_live_from;
ALTER INDEX IF EXISTS studio_docs_live_until RENAME TO studio_docs_legacy_live_until;
ALTER TABLE studio_docs_legacy DROP CONSTRAINT IF EXISTS studio_docs_page_check;
UPDATE studio_docs_legacy SET status = 'archived', updated_at = now() WHERE status <> 'archived';

CREATE TABLE studio_docs (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    slug          TEXT NOT NULL CHECK (slug ~ '^[a-z0-9][a-z0-9_:/-]{0,63}$'),
    doc_kind      TEXT NOT NULL CHECK (doc_kind IN ('GLOBAL_HOME','VERTICAL_HOME','FESTIVAL','CAMPAIGN','MERCHANT_STORE',
                                                    'MERCHANT_FLAGSHIP','HYBRID_SLOT','NAV_TABS')),
    -- 'GLOBAL' or a store's uuid; merchant kinds are always store scoped, the rest always GLOBAL.
    tenant_scope  TEXT NOT NULL CHECK (tenant_scope = 'GLOBAL' OR tenant_scope ~ '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'),
    name          TEXT NOT NULL DEFAULT '' CHECK (length(name) <= 80),
    zone_ids      BIGINT[] NOT NULL DEFAULT '{}',          -- empty = every zone
    theme_spec    JSONB NOT NULL DEFAULT '{}',
    blocks        JSONB NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(blocks) = 'array'),
    tabs          JSONB NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(tabs) = 'array'),   -- NAV_TABS entries
    status        TEXT NOT NULL DEFAULT 'DRAFT' CHECK (status IN ('DRAFT','IN_REVIEW','APPROVED_SCHEDULED','LIVE','ARCHIVED')),
    publish_at    TIMESTAMPTZ,
    expire_at     TIMESTAMPTZ,
    version       INT NOT NULL DEFAULT 1 CHECK (version >= 1),     -- the working copy's version
    etag          TEXT NOT NULL DEFAULT '' CHECK (length(etag) <= 80),
    live_version  INT,                                             -- the version apps are served
    prev_live_version INT,                                         -- restored when a scheduled version expires
    note          TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 300),
    created_by    TEXT NOT NULL,
    submitted_by  TEXT,
    decided_by    TEXT,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant_scope, slug),
    CHECK ((doc_kind IN ('MERCHANT_STORE','MERCHANT_FLAGSHIP')) = (tenant_scope <> 'GLOBAL')),
    CHECK (expire_at IS NULL OR publish_at IS NULL OR expire_at > publish_at),
    CHECK (status <> 'LIVE' OR live_version IS NOT NULL)
);
CREATE INDEX studio_docs_due ON studio_docs (publish_at) WHERE status = 'APPROVED_SCHEDULED';
CREATE INDEX studio_docs_expiring ON studio_docs (expire_at) WHERE status = 'LIVE' AND expire_at IS NOT NULL;
CREATE INDEX studio_docs_kind ON studio_docs (doc_kind, status);

-- Every published version, never changed: what rollback restores and what the worker compiles.
CREATE TABLE studio_doc_versions (
    doc_id        UUID NOT NULL REFERENCES studio_docs(id) ON DELETE CASCADE,
    version       INT NOT NULL CHECK (version >= 1),
    blocks        JSONB NOT NULL,
    tabs          JSONB NOT NULL DEFAULT '[]',
    theme_spec    JSONB NOT NULL,
    zone_ids      BIGINT[] NOT NULL DEFAULT '{}',
    etag          TEXT NOT NULL CHECK (length(etag) BETWEEN 1 AND 80),
    published_by  TEXT NOT NULL,
    published_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (doc_id, version)
);
CREATE FUNCTION studio_doc_versions_frozen() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'UPDATE' THEN
        RAISE EXCEPTION 'studio_doc_versions is append-only';
    END IF;
    RETURN OLD;
END $$;
CREATE TRIGGER studio_doc_versions_no_update BEFORE UPDATE ON studio_doc_versions
    FOR EACH ROW EXECUTE FUNCTION studio_doc_versions_frozen();

ALTER TABLE studio_preview_tokens ADD CONSTRAINT studio_preview_tokens_doc_id_fkey
    FOREIGN KEY (doc_id) REFERENCES studio_docs(id) ON DELETE CASCADE;

-- An admin lets a store design a flagship page (a bigger brand page) besides its store page.
ALTER TABLE stores ADD COLUMN flagship_enabled BOOLEAN NOT NULL DEFAULT false;

-- Templates now hold a new-format doc: {doc_kind, theme_spec, blocks, tabs}.
DELETE FROM studio_templates;
ALTER TABLE studio_templates RENAME COLUMN page TO doc_kind;
ALTER TABLE studio_templates DROP CONSTRAINT IF EXISTS studio_templates_page_check;
ALTER TABLE studio_templates ADD CONSTRAINT studio_templates_doc_kind_check CHECK (doc_kind IN ('GLOBAL_HOME','VERTICAL_HOME',
    'FESTIVAL','CAMPAIGN','MERCHANT_STORE','MERCHANT_FLAGSHIP','HYBRID_SLOT','NAV_TABS'));

-- Signals name a screen by its slug (up to 64) and its scope.
ALTER TABLE signal_events DROP CONSTRAINT IF EXISTS signal_events_page_check;
ALTER TABLE signal_events ADD CONSTRAINT signal_events_page_check CHECK (length(page) <= 64);
