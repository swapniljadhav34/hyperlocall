-- 0013: the AI engineer ("Sentinel", ported from HyperMedia's 0003_ai_ops.sql as it is) plus the
-- HyperLocall additions of MASTER_PROMPT 5.13: owner instructions, task templates, a cheaper model for
-- diagnosis, a monthly rupee budget, signals from nightly jobs and backups, app crash reports, and the
-- hidden synthetic test accounts.

-- ---------------------------------------------------------------- settings (one row)
CREATE TABLE ai_settings (
    id                  SMALLINT PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    provider            TEXT NOT NULL DEFAULT 'anthropic'
                        CHECK (provider IN ('anthropic','gemini','xai','openai','local')),
    model               TEXT NOT NULL DEFAULT 'claude-opus-5-5',
    base_url            TEXT NOT NULL DEFAULT '',
    api_key_sealed      TEXT NOT NULL DEFAULT '',   -- encrypted with SETTINGS_ENCRYPTION_KEY
    api_key_hint        TEXT NOT NULL DEFAULT '',   -- e.g. "sk-a…9f2c", safe to show
    effort              TEXT NOT NULL DEFAULT 'high'
                        CHECK (effort IN ('default','low','medium','high','xhigh','max')),
    -- paused: nothing runs. watch: checks only, no AI. diagnose: AI investigates, changes nothing.
    -- fix_with_approval: AI prepares fixes on a private branch; the owner approves them.
    -- auto_fix: like fix_with_approval, but safe fixes that pass every check twice are applied.
    -- A new install starts in "watch": no AI runs until the owner has chosen a provider.
    mode                TEXT NOT NULL DEFAULT 'watch'
                        CHECK (mode IN ('paused','watch','diagnose','fix_with_approval','auto_fix')),
    idle_check_seconds  INT NOT NULL DEFAULT 60 CHECK (idle_check_seconds BETWEEN 15 AND 3600),
    max_steps_per_run   INT NOT NULL DEFAULT 40 CHECK (max_steps_per_run BETWEEN 5 AND 200),
    daily_token_budget  BIGINT NOT NULL DEFAULT 2000000 CHECK (daily_token_budget >= 0), -- 0 = no limit
    checks              JSONB NOT NULL DEFAULT '[
        {"name":"api_ready","type":"http","url":"http://api:8080/readyz","expect":200},
        {"name":"database","type":"db"},
        {"name":"failed_jobs","type":"dead_jobs","threshold":1},
        {"name":"job_lag","type":"job_lag","threshold":15},
        {"name":"synthetic_order","type":"synthetic","url":"http://api:8080"},
        {"name":"payment_claims","type":"payment_gap","threshold":30},
        {"name":"money_integrity","type":"signal","signal":"money_integrity","max_age_hours":26},
        {"name":"dispatch","type":"dispatch_stuck","threshold":20},
        {"name":"websockets","type":"signal","signal":"websockets","max_age_hours":1},
        {"name":"backup","type":"signal","signal":"backup","max_age_hours":26},
        {"name":"restore_test","type":"signal","signal":"restore_test","max_age_hours":192},
        {"name":"disk","type":"disk","threshold":15},
        {"name":"app_crashes","type":"crashes","threshold":20}
    ]',
    restart_services    TEXT[] NOT NULL DEFAULT '{api,worker}',
    deploy_after_apply  BOOLEAN NOT NULL DEFAULT false, -- rebuild + restart services after a fix is applied
    alert_webhook_url   TEXT NOT NULL DEFAULT '',
    updated_by          TEXT NOT NULL DEFAULT '',
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now(),

    -- HyperLocall (5.13 addition 1): a second model for diagnosis only, usually a free local model on
    -- the owner's PC reached over a private network. '' = use the main model.
    diagnose_provider       TEXT NOT NULL DEFAULT '' CHECK (diagnose_provider IN ('','anthropic','gemini','xai','openai','local')),
    diagnose_model          TEXT NOT NULL DEFAULT '',
    diagnose_base_url       TEXT NOT NULL DEFAULT '',
    diagnose_api_key_sealed TEXT NOT NULL DEFAULT '',
    diagnose_api_key_hint   TEXT NOT NULL DEFAULT '',
    -- When the diagnosis model cannot be reached: wait for it, or use the main (cloud) model within budget.
    diagnose_unreachable    TEXT NOT NULL DEFAULT 'wait' CHECK (diagnose_unreachable IN ('wait','cloud')),
    -- Monthly AI budget in paise (default ₹1,500); 0 = no rupee limit. At the limit, work pauses.
    monthly_budget_paise    BIGINT NOT NULL DEFAULT 150000 CHECK (monthly_budget_paise >= 0),
    -- Rupees per US dollar × 100 (paise per dollar), used to turn token prices into rupees.
    paise_per_usd           INT NOT NULL DEFAULT 8800 CHECK (paise_per_usd BETWEEN 1000 AND 100000),
    -- Price table: model -> US cents per million input and output tokens. Editable by the owner.
    prices                  JSONB NOT NULL DEFAULT '{
        "claude-opus-5-5":   {"input_cents": 400, "output_cents": 2000},
        "claude-sonnet-5-5": {"input_cents": 200, "output_cents": 1000},
        "claude-haiku-5-5":  {"input_cents": 10,  "output_cents": 50},
        "claude-fable-5-2":  {"input_cents": 800, "output_cents": 4000}
    }',
    -- Where alerts go besides the webhook (5.13 addition 5).
    alert_inbox             BOOLEAN NOT NULL DEFAULT true,
    alert_whatsapp          BOOLEAN NOT NULL DEFAULT false
);
INSERT INTO ai_settings (id) VALUES (1);

-- ---------------------------------------------------------------- incidents
CREATE TABLE ai_incidents (
    id            BIGSERIAL PRIMARY KEY,
    fingerprint   TEXT NOT NULL,               -- same problem = same fingerprint (stops duplicates)
    check_name    TEXT NOT NULL,
    summary       TEXT NOT NULL,
    evidence      TEXT NOT NULL DEFAULT '',     -- already redacted: never holds secrets
    status        TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open','resolved')),
    failures      INT NOT NULL DEFAULT 1,
    opened_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_seen_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    resolved_at   TIMESTAMPTZ
);
CREATE UNIQUE INDEX ai_incidents_open_fp ON ai_incidents (fingerprint) WHERE status = 'open';
CREATE INDEX ai_incidents_recent ON ai_incidents (opened_at DESC);

-- ---------------------------------------------------------------- runs (the AI's work)
CREATE TABLE ai_runs (
    id                 BIGSERIAL PRIMARY KEY,
    kind               TEXT NOT NULL CHECK (kind IN ('incident','task')),
    incident_id        BIGINT REFERENCES ai_incidents(id),
    goal               TEXT NOT NULL,
    status             TEXT NOT NULL DEFAULT 'queued'
                       CHECK (status IN ('queued','running','waiting','needs_approval','approved',
                                         'applied','rejected','done','failed')),
    provider           TEXT NOT NULL DEFAULT '',
    model              TEXT NOT NULL DEFAULT '',
    steps              INT NOT NULL DEFAULT 0,
    history            JSONB NOT NULL DEFAULT '[]', -- the saved conversation: resume point after limits/restarts
    resume_at          TIMESTAMPTZ,                -- when a waiting run may continue
    wait_reason        TEXT NOT NULL DEFAULT '',
    error_count        INT NOT NULL DEFAULT 0,
    branch             TEXT NOT NULL DEFAULT '',
    worktree           TEXT NOT NULL DEFAULT '',
    changed_files      TEXT[] NOT NULL DEFAULT '{}',
    touched_protected  BOOLEAN NOT NULL DEFAULT false,
    verify_passes      INT NOT NULL DEFAULT 0,      -- full check rounds passed since the last edit
    summary            TEXT NOT NULL DEFAULT '',
    outcome            TEXT NOT NULL DEFAULT '',
    diff               TEXT NOT NULL DEFAULT '',
    input_tokens       BIGINT NOT NULL DEFAULT 0,
    output_tokens      BIGINT NOT NULL DEFAULT 0,
    created_by         TEXT NOT NULL DEFAULT 'sentinel',
    decided_by         TEXT NOT NULL DEFAULT '',
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    started_at         TIMESTAMPTZ,
    finished_at        TIMESTAMPTZ,
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX ai_runs_ready ON ai_runs (status, resume_at, id);
CREATE INDEX ai_runs_recent ON ai_runs (created_at DESC);
-- Only one active run per incident.
CREATE UNIQUE INDEX ai_runs_one_per_incident ON ai_runs (incident_id)
    WHERE incident_id IS NOT NULL AND status IN ('queued','running','waiting','needs_approval','approved');

CREATE TABLE ai_run_events (
    id      BIGSERIAL PRIMARY KEY,
    run_id  BIGINT NOT NULL REFERENCES ai_runs(id) ON DELETE CASCADE,
    at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    kind    TEXT NOT NULL,     -- model, tool, wait, error, verify, apply, ...
    detail  TEXT NOT NULL DEFAULT ''
);
CREATE INDEX ai_run_events_run ON ai_run_events (run_id, id);

-- ---------------------------------------------------------------- usage and heartbeat
CREATE TABLE ai_usage_daily (
    day              DATE PRIMARY KEY,
    input_tokens     BIGINT NOT NULL DEFAULT 0,
    output_tokens    BIGINT NOT NULL DEFAULT 0,
    model_calls      INT NOT NULL DEFAULT 0,
    -- HyperLocall: the cost in thousandths of a paisa (whole numbers, no rounding drift).
    cost_millipaise  BIGINT NOT NULL DEFAULT 0
);

CREATE TABLE ai_heartbeat (
    id           SMALLINT PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    seen_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    state        TEXT NOT NULL DEFAULT 'starting', -- sleeping, checking, working, waiting, paused
    current_run  BIGINT,
    detail       TEXT NOT NULL DEFAULT '',
    host         TEXT NOT NULL DEFAULT ''
);

-- ---------------------------------------------------------------- owner control (5.13 addition 1)
-- Owner instructions: added to the AI's instructions. Every save is a new version (history kept).
-- They can add rules; the safety rules are enforced in code and cannot be switched off by text.
CREATE TABLE ai_owner_instructions (
    version     BIGSERIAL PRIMARY KEY,
    text        TEXT NOT NULL CHECK (length(text) <= 4000),
    created_by  TEXT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Saved plain-word tasks the owner runs with one tap.
CREATE TABLE ai_task_templates (
    id          BIGSERIAL PRIMARY KEY,
    title       TEXT NOT NULL CHECK (length(title) BETWEEN 3 AND 80),
    goal        TEXT NOT NULL CHECK (length(goal) BETWEEN 10 AND 4000),
    created_by  TEXT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
INSERT INTO ai_task_templates (title, goal, created_by) VALUES
    ('Why were orders slow today?', 'Look at today''s orders, dispatch offers and job queue. Find why orders took longer than usual from placing to delivery, and explain it in simple words. Change nothing.', 'system'),
    ('Check yesterday''s failed payments', 'List yesterday''s payments that failed, expired or were claimed but never confirmed. Group them by reason and say what, if anything, the owner should do. Change nothing.', 'system'),
    ('Weekly health review', 'Review the last 7 days: incidents, failed jobs, crash reports, solver runs, backups and restore tests. Write a short plain-language report with anything that needs attention. Change nothing.', 'system');

-- ---------------------------------------------------------------- signals from jobs and scripts
-- The latest result of a nightly job or script (money integrity, backups, restore test, live
-- connections), so Sentinel can check them without reaching into the API's memory.
CREATE TABLE ops_signals (
    name        TEXT NOT NULL CHECK (name ~ '^[a-z0-9_]{2,40}$'),
    host        TEXT NOT NULL DEFAULT '' CHECK (length(host) <= 80),
    ok          BOOLEAN NOT NULL,
    value       BIGINT NOT NULL DEFAULT 0,
    detail      TEXT NOT NULL DEFAULT '' CHECK (length(detail) <= 2000),
    at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (name, host)
);

-- ---------------------------------------------------------------- app crash reports (5.15)
-- Grouped by fingerprint. Messages and stacks are scrubbed of personal data before they are saved.
CREATE TABLE crash_reports (
    fingerprint  TEXT PRIMARY KEY CHECK (fingerprint ~ '^[0-9a-f]{32}$'),
    app          TEXT NOT NULL CHECK (app IN ('customer','partner','pilot','admin')),
    version      TEXT NOT NULL CHECK (length(version) <= 30),
    platform     TEXT NOT NULL CHECK (platform IN ('android','ios','web')),
    message      TEXT NOT NULL CHECK (length(message) <= 500),
    stack        TEXT NOT NULL DEFAULT '' CHECK (length(stack) <= 8000),
    count        BIGINT NOT NULL DEFAULT 1,
    -- Crashes in the current hour window of this group (for the "crashes in the last hour" check).
    recent_count BIGINT NOT NULL DEFAULT 1,
    recent_since TIMESTAMPTZ NOT NULL DEFAULT now(),
    first_seen   TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_seen    TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX crash_reports_recent ON crash_reports (last_seen DESC);

-- ---------------------------------------------------------------- the synthetic journey (5.13 addition 3)
-- A hidden test customer and test store. Nobody is ever notified about them, and they are left out of
-- forecasts and reports. The test store stands where no real customer can be.
ALTER TABLE users ADD COLUMN is_synthetic BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE stores ADD COLUMN is_synthetic BOOLEAN NOT NULL DEFAULT FALSE;

-- ---------------------------------------------------------------- admin inbox (5.13 addition 5)
-- Alerts for the console's owners (Sentinel problems, budget pauses, safe actions it took).
CREATE TABLE admin_inbox (
    id          BIGSERIAL PRIMARY KEY,
    admin_id    UUID NOT NULL REFERENCES admin_users(id),
    kind        TEXT NOT NULL CHECK (kind ~ '^[a-z_.]{2,40}$'),
    title       TEXT NOT NULL CHECK (length(title) BETWEEN 1 AND 120),
    body        TEXT NOT NULL DEFAULT '' CHECK (length(body) <= 2000),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    read_at     TIMESTAMPTZ
);
CREATE INDEX admin_inbox_unread ON admin_inbox (admin_id, id DESC);
