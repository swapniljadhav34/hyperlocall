-- 0020: Sentinel as a zero-AI watchdog with a manual Big-AI switch (MASTER_PROMPT 5.20 step 6,
-- DECISIONS T48). Checks never call an AI; an owner may ask for one analysis of an incident.

-- severity: critical incidents also go out by WhatsApp (not only Telegram).
ALTER TABLE ai_incidents ADD COLUMN severity TEXT NOT NULL DEFAULT 'warning' CHECK (severity IN ('warning','critical'));
-- bundle: the redacted incident bundle (at most 50 KB: the failing check, stack trace, recent error
-- logs, goroutine count, recent switch changes). bundle_key: where it was copied in R2 ('' = not).
ALTER TABLE ai_incidents ADD COLUMN bundle JSONB;
ALTER TABLE ai_incidents ADD COLUMN bundle_key TEXT NOT NULL DEFAULT '';
-- The manual analysis (one model call, no tools): what the model thinks happened, a suggested change
-- for a person to review (never applied by the system), and one safe action from the allowed list.
ALTER TABLE ai_incidents ADD COLUMN root_cause TEXT NOT NULL DEFAULT '';
ALTER TABLE ai_incidents ADD COLUMN suggested_diff TEXT NOT NULL DEFAULT '';
ALTER TABLE ai_incidents ADD COLUMN safe_action TEXT NOT NULL DEFAULT '';
ALTER TABLE ai_incidents ADD COLUMN tokens_used INT NOT NULL DEFAULT 0 CHECK (tokens_used >= 0);
ALTER TABLE ai_incidents ADD COLUMN analyzed_at TIMESTAMPTZ;
ALTER TABLE ai_incidents ADD COLUMN analyzed_by TEXT NOT NULL DEFAULT '';

-- The watchdog's checks every 30 seconds (spec): Valkey (and its memory, warn at 80%), 5xx spikes,
-- panics, host memory and the OSRM road engine join the existing database, API, ledger and job
-- checks. Added once; the owner can change them in the console afterwards.
UPDATE ai_settings SET idle_check_seconds = 30, checks = checks || '[
    {"name":"valkey","type":"valkey","threshold":80},
    {"name":"server_errors","type":"http_5xx","threshold":20},
    {"name":"panics","type":"panics"},
    {"name":"memory","type":"memory","threshold":10},
    {"name":"osrm","type":"http","url":"http://osrm:5000/nearest/v1/driving/73.8567,18.5204","expect":200}
]'::jsonb
WHERE id = 1 AND NOT checks @> '[{"type":"valkey"}]'::jsonb;
