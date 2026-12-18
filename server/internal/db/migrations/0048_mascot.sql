-- 0048: the mascot library. The apps bundle every mascot pose; a row here with a media file
-- replaces that pose for everyone without an app release (GET /v1/mascot), and a new key adds a
-- pose. A row without media means "use the bundled pose".
CREATE TABLE mascot_poses (
    key         TEXT PRIMARY KEY CHECK (key ~ '^[a-z0-9_]{2,40}$'),
    media_id    UUID REFERENCES media_assets(id),
    -- recolor: the app may tint the pose's purple parts to the screen's palette.
    recolor     BOOLEAN NOT NULL DEFAULT TRUE,
    sort        INT NOT NULL DEFAULT 0,
    updated_by  TEXT NOT NULL DEFAULT 'seed',
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- One row: the manifest's version, raised by every change so apps refetch.
CREATE TABLE mascot_manifest (
    id       BOOLEAN PRIMARY KEY DEFAULT TRUE CHECK (id),
    version  BIGINT NOT NULL DEFAULT 1
);
INSERT INTO mascot_manifest (id, version) VALUES (TRUE, 1);
