-- 0012: AI for operations (MASTER_PROMPT 5.12): the batching solver's offers and log, ETA correction
-- factors learned from real trips, stock forecasts with suggested purchase orders, and the queue of
-- photo-to-3D jobs.

-- ---------------------------------------------------------------- routes and batching (5.12.1)
ALTER TABLE dispatch_offers DROP CONSTRAINT dispatch_offers_tier_check;
ALTER TABLE dispatch_offers ADD CONSTRAINT dispatch_offers_tier_check CHECK (tier IN ('route','same_route','nearest','admin','batch'));

-- The road engine's riding time from pickup to drop, saved at pickup, to learn how real trips compare.
ALTER TABLE orders ADD COLUMN predicted_ride_seconds INT CHECK (predicted_ride_seconds IS NULL OR predicted_ride_seconds >= 0);

-- Learned ETA correction per zone (0 = every zone) and hour of day (India time). 1000 = no change.
CREATE TABLE eta_factors (
    zone_id       BIGINT NOT NULL,
    hour          SMALLINT NOT NULL CHECK (hour BETWEEN 0 AND 23),
    factor_x1000  INT NOT NULL CHECK (factor_x1000 BETWEEN 500 AND 3000),
    trips         INT NOT NULL CHECK (trips >= 0),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (zone_id, hour)
);

-- What the batching solver did, for the console ("what the solver did", distance before and after).
CREATE TABLE solver_runs (
    id                 BIGSERIAL PRIMARY KEY,
    zone_id            BIGINT NOT NULL,
    started_at         TIMESTAMPTZ NOT NULL,
    duration_ms        BIGINT NOT NULL,
    status             TEXT NOT NULL CHECK (status IN ('ok','timeout','error','skipped')),
    orders             INT NOT NULL DEFAULT 0,
    pilots             INT NOT NULL DEFAULT 0,
    offered            INT NOT NULL DEFAULT 0,
    distance_before_m  INT NOT NULL DEFAULT 0,
    distance_after_m   INT NOT NULL DEFAULT 0,
    detail             TEXT NOT NULL DEFAULT '' CHECK (length(detail) <= 300)
);
CREATE INDEX solver_runs_time_idx ON solver_runs (started_at DESC);

-- ---------------------------------------------------------------- stock forecasts (5.12.2)
-- One row per store item with the newest forecast from the ai-forecast service. Quantities are whole
-- units (forecast × 100 to keep two decimals without floats).
CREATE TABLE forecasts (
    store_id            UUID NOT NULL REFERENCES stores(id),
    offer_id            UUID NOT NULL REFERENCES offers(id),
    run_id              TEXT NOT NULL CHECK (length(run_id) BETWEEN 1 AND 60),
    horizon_days        INT NOT NULL CHECK (horizon_days BETWEEN 1 AND 60),
    daily_x100          INT[] NOT NULL,                       -- forecast per day, × 100
    reorder_point       INT NOT NULL CHECK (reorder_point >= 0),
    suggested_qty       INT NOT NULL CHECK (suggested_qty >= 0),
    expiry_risk         TEXT NOT NULL DEFAULT 'none' CHECK (expiry_risk IN ('none','low','high')),
    markdown_bp         INT NOT NULL DEFAULT 0 CHECK (markdown_bp BETWEEN 0 AND 5000),
    dead_stock          BOOLEAN NOT NULL DEFAULT FALSE,
    model               TEXT NOT NULL CHECK (length(model) BETWEEN 1 AND 40),
    wape_bp             INT CHECK (wape_bp IS NULL OR wape_bp >= 0),  -- backtest error, 10000 = 100%
    history_days        INT NOT NULL CHECK (history_days >= 0),
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (store_id, offer_id)
);

-- ---------------------------------------------------------------- photo to 3D (5.12.3)
CREATE TABLE media3d_jobs (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    source_media_id  UUID NOT NULL REFERENCES media_assets(id),
    status           TEXT NOT NULL DEFAULT 'queued' CHECK (status IN ('queued','running','done','failed')),
    result_media_id  UUID REFERENCES media_assets(id),
    requested_by     TEXT NOT NULL,
    error            TEXT NOT NULL DEFAULT '' CHECK (length(error) <= 300),
    claimed_at       TIMESTAMPTZ,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX media3d_jobs_queue_idx ON media3d_jobs (created_at) WHERE status = 'queued';
CREATE UNIQUE INDEX media3d_jobs_one_open ON media3d_jobs (source_media_id) WHERE status IN ('queued','running');
