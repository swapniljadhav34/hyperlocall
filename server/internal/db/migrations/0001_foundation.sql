-- HyperLocall — 0001 foundation: settings, feature switches, audit log, background jobs,
-- idempotency records, and the shared "append-only" guard.
--
-- Conventions used in every migration:
--   * Money is whole paise in BIGINT (₹1 = 100 paise). Never floating point.
--   * Rates (tax, commission) are basis points in INT: 5% = 500 bp.
--   * Locations are PostGIS geography (WGS84 lat/lng, distances in metres).
--   * Times are TIMESTAMPTZ; business days are counted in India time (Asia/Kolkata).
--   * History tables (audit, ledger, events) are append-only: the database refuses UPDATE,
--     DELETE and TRUNCATE on them. Corrections are new, reversing rows.

CREATE EXTENSION IF NOT EXISTS postgis;
CREATE EXTENSION IF NOT EXISTS pg_trgm;   -- typo-tolerant search on names

-- ---------------------------------------------------------------- append-only guard
-- Attached to every history table. If someone ever runs SQL as the app (a bug, a stolen
-- password, an insider), the easiest fraud is to quietly edit history; the database refuses it.
CREATE FUNCTION refuse_history_change() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION '% is append-only: add a correcting entry instead of changing or deleting rows', TG_TABLE_NAME
        USING ERRCODE = 'insufficient_privilege';
END;
$$ LANGUAGE plpgsql;

-- ---------------------------------------------------------------- platform settings
-- Every business setting the owner can change in the admin console. The meaning, type and limits
-- of each key live in code (package settings); this table holds only saved values.
-- Secrets live only in "sealed" (encrypted with SETTINGS_ENCRYPTION_KEY) and never leave the server.
CREATE TABLE platform_settings (
    key         TEXT PRIMARY KEY CHECK (key ~ '^[a-z0-9_]+(\.[a-z0-9_]+)+$'),
    value       TEXT NOT NULL DEFAULT '',
    sealed      TEXT NOT NULL DEFAULT '',
    hint        TEXT NOT NULL DEFAULT '',
    updated_by  TEXT NOT NULL DEFAULT '',
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (value = '' OR sealed = '')            -- a row is either a plain value or a secret
);

-- ---------------------------------------------------------------- feature switches
-- On/off switches read by package flags (cached for 15 seconds).
CREATE TABLE feature_flags (
    key          TEXT PRIMARY KEY CHECK (key ~ '^[a-z0-9_.]+$'),
    enabled      BOOLEAN NOT NULL DEFAULT FALSE,
    description  TEXT NOT NULL DEFAULT '',
    updated_by   TEXT NOT NULL DEFAULT '',
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- ---------------------------------------------------------------- audit log
-- Who changed what: every admin change and every AI engineer action. "before" and "after" hold
-- the changed fields only (never secret values).
CREATE TABLE audit_log (
    id          BIGSERIAL PRIMARY KEY,
    actor_type  TEXT NOT NULL,                 -- admin, customer, partner, pilot, system, ai
    actor_id    TEXT NOT NULL,
    action      TEXT NOT NULL,                 -- create, update, delete, approve, publish, ...
    entity      TEXT NOT NULL,                 -- the kind of thing changed, e.g. 'platform_settings'
    entity_id   TEXT NOT NULL DEFAULT '',
    before      JSONB NOT NULL DEFAULT '{}',
    after       JSONB NOT NULL DEFAULT '{}',
    details     JSONB NOT NULL DEFAULT '{}',
    ip          TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX audit_log_entity_idx ON audit_log (entity, entity_id, id DESC);
CREATE INDEX audit_log_actor_idx ON audit_log (actor_type, actor_id, id DESC);
CREATE TRIGGER audit_log_append_only BEFORE UPDATE OR DELETE ON audit_log
    FOR EACH ROW EXECUTE FUNCTION refuse_history_change();
CREATE TRIGGER audit_log_no_truncate BEFORE TRUNCATE ON audit_log
    FOR EACH STATEMENT EXECUTE FUNCTION refuse_history_change();

-- ---------------------------------------------------------------- background jobs (outbox queue)
-- Jobs are inserted in the same transaction as the change that causes them, so a job is never
-- lost and never runs for a rolled-back change. FOR UPDATE SKIP LOCKED shares work safely
-- between processes.
CREATE TABLE jobs (
    id            BIGSERIAL PRIMARY KEY,
    kind          TEXT NOT NULL,
    payload       JSONB NOT NULL DEFAULT '{}',
    dedupe_key    TEXT,
    status        TEXT NOT NULL DEFAULT 'queued' CHECK (status IN ('queued','running','done','dead')),
    attempts      INT NOT NULL DEFAULT 0,
    max_attempts  INT NOT NULL DEFAULT 8 CHECK (max_attempts BETWEEN 1 AND 100),
    run_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    locked_at     TIMESTAMPTZ,
    last_error    TEXT NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    finished_at   TIMESTAMPTZ
);
CREATE INDEX jobs_ready_idx ON jobs (run_at) WHERE status = 'queued';
CREATE INDEX jobs_dead_idx ON jobs (id DESC) WHERE status = 'dead';
CREATE UNIQUE INDEX jobs_dedupe_uniq ON jobs (dedupe_key) WHERE dedupe_key IS NOT NULL;

-- ---------------------------------------------------------------- idempotency records
-- One row per (who + what action, Idempotency-Key). A retried request with the same key gets
-- the saved answer instead of running again; the same key with a different body is refused.
CREATE TABLE idempotency_keys (
    scope         TEXT NOT NULL,               -- e.g. 'customer:<id>:place_order'
    key           TEXT NOT NULL,
    request_hash  TEXT NOT NULL,               -- SHA-256 of the request body
    status_code   INT NOT NULL,
    response      TEXT NOT NULL DEFAULT '',     -- the exact JSON bytes sent the first time
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (scope, key)
);
CREATE INDEX idempotency_keys_age_idx ON idempotency_keys (created_at);
