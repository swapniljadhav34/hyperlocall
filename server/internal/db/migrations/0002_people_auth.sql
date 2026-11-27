-- HyperLocall — 0002 people and login: one account per phone number (used by the customer,
-- partner and pilot apps), addresses with confidence, consents, OTP codes, sessions with rotating
-- refresh tokens, admin accounts with two-step login, and data-protection requests.

-- ---------------------------------------------------------------- people
-- One row per person who signs in with a phone. The same person may shop (customer app), work
-- at a store (partner app, step 3) and deliver (pilot app, step 3) with this one account.
CREATE TABLE users (
    id                   UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    phone                TEXT CHECK (phone ~ '^\+91[6-9][0-9]{9}$'),  -- NULL once personal data is erased
    name                 TEXT NOT NULL DEFAULT '' CHECK (length(name) <= 100),
    email                TEXT NOT NULL DEFAULT '' CHECK (length(email) <= 254),
    language             TEXT NOT NULL DEFAULT 'en' CHECK (language IN ('en','hi','mr')),
    is_blocked           BOOLEAN NOT NULL DEFAULT FALSE,
    blocked_reason       TEXT NOT NULL DEFAULT '',
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- Account deletion (DPDP): deleted_at = the person asked to delete (they can no longer use the
    -- account); purge_after = when personal data is erased for good, after any legal hold.
    deleted_at           TIMESTAMPTZ,
    purge_after          TIMESTAMPTZ,
    purged_at            TIMESTAMPTZ,
    CHECK (purged_at IS NULL OR phone IS NULL)
);
-- One active account per phone. A closed (deleted) account keeps its phone during the legal hold,
-- and the same person may open a fresh account at once.
CREATE UNIQUE INDEX users_phone_active ON users (phone) WHERE deleted_at IS NULL;
CREATE INDEX users_purge_idx ON users (purge_after) WHERE purged_at IS NULL AND purge_after IS NOT NULL;

-- Delivery and pickup addresses. The customer's confirmed map pin is the truth; the text helps
-- the pilot find the door. Confidence decides whether a landmark is required.
CREATE TABLE addresses (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id         UUID NOT NULL REFERENCES users(id),
    label           TEXT NOT NULL DEFAULT 'Home' CHECK (length(label) BETWEEN 1 AND 30),
    receiver_name   TEXT NOT NULL DEFAULT '' CHECK (length(receiver_name) <= 100),
    receiver_phone  TEXT NOT NULL DEFAULT '' CHECK (receiver_phone = '' OR receiver_phone ~ '^\+91[6-9][0-9]{9}$'),
    line1           TEXT NOT NULL CHECK (length(line1) BETWEEN 1 AND 200),   -- house / flat / floor
    line2           TEXT NOT NULL DEFAULT '' CHECK (length(line2) <= 200),   -- street / area
    landmark        TEXT NOT NULL DEFAULT '' CHECK (length(landmark) <= 150),
    city            TEXT NOT NULL DEFAULT '' CHECK (length(city) <= 80),
    state_code      TEXT NOT NULL DEFAULT '' CHECK (state_code = '' OR state_code ~ '^[0-9]{2}$'),  -- GST state code
    pincode         TEXT NOT NULL DEFAULT '' CHECK (pincode = '' OR pincode ~ '^[1-9][0-9]{5}$'),
    location        GEOGRAPHY(POINT, 4326) NOT NULL,
    plus_code       TEXT NOT NULL,
    pin_confirmed   BOOLEAN NOT NULL DEFAULT FALSE,         -- the customer placed or checked the pin on the map
    gps_accuracy_m  INT CHECK (gps_accuracy_m IS NULL OR gps_accuracy_m BETWEEN 0 AND 100000),
    confidence      TEXT NOT NULL CHECK (confidence IN ('high','medium','low')),
    door_photo_id   TEXT NOT NULL DEFAULT '',               -- optional media asset id (step 11)
    instructions    TEXT NOT NULL DEFAULT '' CHECK (length(instructions) <= 300),
    is_default      BOOLEAN NOT NULL DEFAULT FALSE,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at      TIMESTAMPTZ,                            -- kept for past orders, hidden from the person
    CHECK (confidence <> 'low' OR landmark <> '')            -- low confidence needs a landmark
);
CREATE INDEX addresses_user_idx ON addresses (user_id) WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX addresses_one_default ON addresses (user_id) WHERE is_default AND deleted_at IS NULL;

-- Consents (DPDP): every grant and withdrawal is a new row, with the notice version shown.
-- The current state of a consent is its newest row. History is append-only.
CREATE TABLE consents (
    id              BIGSERIAL PRIMARY KEY,
    user_id         UUID NOT NULL REFERENCES users(id),
    purpose         TEXT NOT NULL CHECK (purpose IN ('terms','privacy','location','marketing','whatsapp','notifications')),
    granted         BOOLEAN NOT NULL,
    notice_version  TEXT NOT NULL CHECK (length(notice_version) BETWEEN 1 AND 40),
    app             TEXT NOT NULL CHECK (app IN ('customer','partner','pilot','web','support')),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX consents_user_idx ON consents (user_id, purpose, id DESC);
CREATE TRIGGER consents_append_only BEFORE UPDATE OR DELETE ON consents
    FOR EACH ROW EXECUTE FUNCTION refuse_history_change();

-- ---------------------------------------------------------------- one-time codes
-- Only a keyed hash of each code is stored, never the code itself.
CREATE TABLE otp_codes (
    id           BIGSERIAL PRIMARY KEY,
    phone        TEXT NOT NULL,
    purpose      TEXT NOT NULL,              -- customer, partner, pilot, admin_login, admin_reset, ...
    code_hash    BYTEA NOT NULL,
    attempts     SMALLINT NOT NULL DEFAULT 0,
    expires_at   TIMESTAMPTZ NOT NULL,
    consumed_at  TIMESTAMPTZ,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX otp_codes_phone_idx ON otp_codes (phone, purpose, created_at DESC);
CREATE INDEX otp_codes_age_idx ON otp_codes (created_at);

-- ---------------------------------------------------------------- sessions
-- One session per signed-in device and app. The "Devices" list in each app shows these, and
-- "sign out everywhere" revokes them all.
CREATE TABLE sessions (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    subject_type   TEXT NOT NULL CHECK (subject_type IN ('customer','partner','pilot','admin')),
    subject_id     UUID NOT NULL,
    app            TEXT NOT NULL CHECK (app IN ('customer','partner','pilot','admin')),
    device_name    TEXT NOT NULL DEFAULT '' CHECK (length(device_name) <= 80),
    platform       TEXT NOT NULL DEFAULT '' CHECK (platform IN ('','android','ios','web')),
    created_ip     TEXT NOT NULL DEFAULT '',
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_used_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    revoked_at     TIMESTAMPTZ,
    revoke_reason  TEXT NOT NULL DEFAULT ''   -- logout, everywhere, replay, password_reset, blocked, deleted
);
CREATE INDEX sessions_subject_idx ON sessions (subject_type, subject_id) WHERE revoked_at IS NULL;

-- Refresh tokens are stored hashed and rotate on every use. Showing a used token again means it
-- was copied: the whole session is revoked.
CREATE TABLE refresh_tokens (
    id           BIGSERIAL PRIMARY KEY,
    session_id   UUID NOT NULL REFERENCES sessions(id),
    token_hash   BYTEA NOT NULL UNIQUE,
    expires_at   TIMESTAMPTZ NOT NULL,
    used_at      TIMESTAMPTZ,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX refresh_tokens_session_idx ON refresh_tokens (session_id);

-- ---------------------------------------------------------------- admin accounts
CREATE TABLE admin_users (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    email               TEXT NOT NULL UNIQUE CHECK (email = lower(email) AND length(email) BETWEEN 3 AND 254),
    name                TEXT NOT NULL DEFAULT '' CHECK (length(name) <= 100),
    phone               TEXT NOT NULL DEFAULT '' CHECK (phone = '' OR phone ~ '^\+91[6-9][0-9]{9}$'),
    password_hash       TEXT NOT NULL,                 -- argon2id
    role                TEXT NOT NULL CHECK (role IN ('owner','ops','finance','support','catalog','marketing','viewer')),
    totp_sealed         TEXT NOT NULL DEFAULT '',      -- authenticator secret, sealed with the settings key
    totp_pending_sealed TEXT NOT NULL DEFAULT '',      -- a new secret waiting to be confirmed
    totp_enabled        BOOLEAN NOT NULL DEFAULT FALSE,
    failed_logins       INT NOT NULL DEFAULT 0,
    is_active           BOOLEAN NOT NULL DEFAULT TRUE,
    must_change_password BOOLEAN NOT NULL DEFAULT FALSE,
    last_login_at       TIMESTAMPTZ,
    created_by          TEXT NOT NULL DEFAULT '',
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE admin_recovery_codes (
    id          BIGSERIAL PRIMARY KEY,
    admin_id    UUID NOT NULL REFERENCES admin_users(id),
    code_hash   BYTEA NOT NULL,
    used_at     TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX admin_recovery_codes_live_idx ON admin_recovery_codes (admin_id) WHERE used_at IS NULL;

-- ---------------------------------------------------------------- data-protection requests
-- Every export and deletion request, with its legal deadline, for the console's
-- "Privacy and complaints" page (DPDP Act 2023; DPDP Rules 2025). (Lawyer)
CREATE TABLE data_requests (
    id            BIGSERIAL PRIMARY KEY,
    user_id       UUID NOT NULL REFERENCES users(id),
    kind          TEXT NOT NULL CHECK (kind IN ('export','delete','correct')),
    status        TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open','done','refused')),
    due_at        TIMESTAMPTZ NOT NULL,
    note          TEXT NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    completed_at  TIMESTAMPTZ
);
CREATE INDEX data_requests_open_idx ON data_requests (due_at) WHERE status = 'open';
