-- The application garage: apps designed in the Lego Studio besides HyperLocall itself. Each app
-- has a frame (theme colours, top bar, bottom navigation, first screen) and screens, each a page of
-- Legos. Design only for now: garage apps have no data of their own. A screen can come from a
-- phone: its screenshot (a tracing guide in the Studio) and the Legos made from its layout.

CREATE TABLE garage_apps (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    slug          TEXT NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9][a-z0-9-]{1,38}$'),
    name          TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 60),
    frame         JSONB NOT NULL DEFAULT '{}'::jsonb,
    live_frame    JSONB,
    live_version  INT NOT NULL DEFAULT 0,
    published_at  TIMESTAMPTZ,
    -- A short code (stored as its sha256) the phone capture helper sends with each screen.
    capture_hash  TEXT,
    capture_until TIMESTAMPTZ,
    created_by    TEXT NOT NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE garage_screens (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    app_id      UUID NOT NULL REFERENCES garage_apps(id) ON DELETE CASCADE,
    key         TEXT NOT NULL CHECK (key ~ '^[a-z0-9][a-z0-9-]{0,40}$'),
    title       TEXT NOT NULL CHECK (length(title) BETWEEN 1 AND 60),
    position    INT NOT NULL DEFAULT 0,
    draft       JSONB NOT NULL,
    live        JSONB,
    -- The captured screenshot (media_assets), drawn faintly under the canvas while designing.
    shot_id     UUID REFERENCES media_assets(id) ON DELETE SET NULL,
    source      TEXT NOT NULL DEFAULT 'blank' CHECK (source IN ('blank', 'capture')),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (app_id, key)
);
CREATE INDEX garage_screens_app_idx ON garage_screens (app_id, position);

-- A 30-minute link that opens an app's drafts in the Garage player.
CREATE TABLE garage_preview_tokens (
    token      TEXT PRIMARY KEY,
    app_id     UUID NOT NULL REFERENCES garage_apps(id) ON DELETE CASCADE,
    expires_at TIMESTAMPTZ NOT NULL
);
