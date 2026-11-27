-- HyperLocall — 0003 partners and pilots: cities and zones, businesses (stores and service
-- professionals), stores, staff, licences, KYC, the separate store for identity documents,
-- pilots, vehicles, documents and shift slots.

-- ---------------------------------------------------------------- places
CREATE TABLE cities (
    id          BIGSERIAL PRIMARY KEY,
    name        TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    state_code  TEXT NOT NULL CHECK (state_code ~ '^[0-9]{2}$'),   -- GST state code, e.g. '27' Maharashtra
    is_active   BOOLEAN NOT NULL DEFAULT TRUE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (name, state_code)
);

CREATE TABLE zones (
    id          BIGSERIAL PRIMARY KEY,
    city_id     BIGINT NOT NULL REFERENCES cities(id),
    name        TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    area        GEOGRAPHY(POLYGON, 4326) NOT NULL,   -- drawn on the console map
    is_active   BOOLEAN NOT NULL DEFAULT TRUE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (city_id, name)
);
CREATE INDEX zones_area_idx ON zones USING GIST (area);

-- ---------------------------------------------------------------- the separate store for identity and health data
-- KYC documents, licences, pilot documents and (later) prescriptions are sealed with
-- SENSITIVE_ENCRYPTION_KEY, each bound to its own row id, and kept in their own schema so database
-- access can be granted separately. Every read is recorded.
CREATE SCHEMA sensitive;

CREATE TABLE sensitive.documents (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    owner_type    TEXT NOT NULL CHECK (owner_type IN ('partner','pilot','customer')),
    owner_id      UUID NOT NULL,                      -- partners.id, or users.id for pilots and customers
    kind          TEXT NOT NULL CHECK (kind ~ '^[a-z_]{2,40}$'),
    content_type  TEXT NOT NULL CHECK (content_type IN ('application/pdf','image/jpeg','image/png')),
    size_bytes    INT NOT NULL CHECK (size_bytes BETWEEN 1 AND 6000000),
    sha256        TEXT NOT NULL,                      -- of the plain file, to spot duplicates
    sealed        BYTEA NOT NULL,
    uploaded_by   TEXT NOT NULL,                      -- 'user:<id>' or 'admin:<id>'
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at    TIMESTAMPTZ
);
CREATE INDEX documents_owner_idx ON sensitive.documents (owner_type, owner_id);

CREATE TABLE sensitive.access_log (
    id           BIGSERIAL PRIMARY KEY,
    document_id  UUID NOT NULL REFERENCES sensitive.documents(id),
    actor_type   TEXT NOT NULL,
    actor_id     TEXT NOT NULL,
    reason       TEXT NOT NULL DEFAULT '',
    ip           TEXT NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TRIGGER sensitive_access_log_append_only BEFORE UPDATE OR DELETE ON sensitive.access_log
    FOR EACH ROW EXECUTE FUNCTION refuse_history_change();

-- ---------------------------------------------------------------- businesses
-- A partner is one business: a retail store owner (with one or more stores) or a service
-- professional (salon at home, electrician, ...). The admin verifies it before it goes live.
CREATE TABLE partners (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    kind            TEXT NOT NULL CHECK (kind IN ('store','professional')),
    business_type   TEXT NOT NULL CHECK (business_type ~ '^[a-z_]{2,40}$'),   -- a service key, e.g. 'essentials'
    display_name    TEXT NOT NULL CHECK (length(display_name) BETWEEN 2 AND 80),
    legal_name      TEXT NOT NULL DEFAULT '' CHECK (length(legal_name) <= 120),
    owner_user_id   UUID NOT NULL REFERENCES users(id),
    status          TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','submitted','approved','rejected','suspended')),
    status_reason   TEXT NOT NULL DEFAULT '',
    submitted_at    TIMESTAMPTZ,
    reviewed_by     TEXT NOT NULL DEFAULT '',
    reviewed_at     TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX partners_status_idx ON partners (status, created_at);
CREATE INDEX partners_owner_idx ON partners (owner_user_id);

-- KYC: PAN, optional GSTIN and the bank account for payouts and refunds of credits. PAN and the
-- account number are sealed; only hints are ever shown.
CREATE TABLE partner_kyc (
    partner_id          UUID PRIMARY KEY REFERENCES partners(id),
    pan_sealed          TEXT NOT NULL DEFAULT '',
    pan_hint            TEXT NOT NULL DEFAULT '',     -- e.g. 'ABCxxxx4F'
    gstin               TEXT NOT NULL DEFAULT '' CHECK (gstin = '' OR gstin ~ '^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][1-9A-Z]Z[0-9A-Z]$'),
    account_sealed      TEXT NOT NULL DEFAULT '',
    account_hint        TEXT NOT NULL DEFAULT '',     -- last 4 digits
    ifsc                TEXT NOT NULL DEFAULT '' CHECK (ifsc = '' OR ifsc ~ '^[A-Z]{4}0[A-Z0-9]{6}$'),
    account_holder      TEXT NOT NULL DEFAULT '' CHECK (length(account_holder) <= 120),
    penny_drop_status   TEXT NOT NULL DEFAULT 'not_started' CHECK (penny_drop_status IN ('not_started','pending','verified','failed','manual_review')),
    penny_drop_name     TEXT NOT NULL DEFAULT '',     -- name the bank returned
    penny_drop_ref      TEXT NOT NULL DEFAULT '',
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    verified_by         TEXT NOT NULL DEFAULT '',
    verified_at         TIMESTAMPTZ
);

-- ---------------------------------------------------------------- stores
CREATE TABLE stores (
    id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    partner_id         UUID NOT NULL REFERENCES partners(id),
    name               TEXT NOT NULL CHECK (length(name) BETWEEN 2 AND 80),
    description        TEXT NOT NULL DEFAULT '' CHECK (length(description) <= 600),
    address            TEXT NOT NULL CHECK (length(address) BETWEEN 5 AND 300),
    location           GEOGRAPHY(POINT, 4326) NOT NULL,
    city_id            BIGINT NOT NULL REFERENCES cities(id),
    zone_id            BIGINT REFERENCES zones(id),
    state_code         TEXT NOT NULL CHECK (state_code ~ '^[0-9]{2}$'),
    delivery_radius_m  INT NOT NULL DEFAULT 4000 CHECK (delivery_radius_m BETWEEN 300 AND 30000),
    prep_minutes       INT NOT NULL DEFAULT 10 CHECK (prep_minutes BETWEEN 1 AND 240),
    capacity_per_hour  INT NOT NULL DEFAULT 30 CHECK (capacity_per_hour BETWEEN 1 AND 10000),
    -- Weekly opening hours in India time: {"mon":[["07:00","13:00"],["16:00","23:30"]], "sat":[["18:00","02:00"]]}.
    -- A window whose end is earlier than its start runs past midnight into the next day.
    hours              JSONB NOT NULL DEFAULT '{}',
    takes_scheduled    BOOLEAN NOT NULL DEFAULT TRUE,     -- accepts orders for later while closed
    is_open            BOOLEAN NOT NULL DEFAULT FALSE,    -- the store's own open/close switch
    busy_until         TIMESTAMPTZ,                       -- busy mode: slower promises until then
    status             TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','submitted','approved','rejected','suspended')),
    status_reason      TEXT NOT NULL DEFAULT '',
    -- Customers pay goods straight to this UPI ID. Only the owner may change it, with a fresh code.
    upi_vpa            TEXT NOT NULL DEFAULT '' CHECK (upi_vpa = '' OR upi_vpa ~ '^[a-zA-Z0-9.\-_]{2,255}@[a-zA-Z]{2,64}$'),
    upi_payee_name     TEXT NOT NULL DEFAULT '' CHECK (length(upi_payee_name) <= 80),
    -- What the admin allows a manager to do here (see package perms); missing keys use the defaults.
    permissions        JSONB NOT NULL DEFAULT '{}',
    accepts_cash       BOOLEAN NOT NULL DEFAULT TRUE,
    settlement_mode    TEXT NOT NULL DEFAULT 'prepaid' CHECK (settlement_mode IN ('prepaid','mandate')),
    can_sell           BOOLEAN NOT NULL DEFAULT FALSE,    -- worked out by the server (step 8)
    sell_block_reason  TEXT NOT NULL DEFAULT 'not approved yet',
    rating_avg_x100    INT NOT NULL DEFAULT 0 CHECK (rating_avg_x100 BETWEEN 0 AND 500),
    rating_count       INT NOT NULL DEFAULT 0,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX stores_partner_idx ON stores (partner_id);
CREATE INDEX stores_location_idx ON stores USING GIST (location);
CREATE INDEX stores_city_idx ON stores (city_id, status);

CREATE TABLE store_holidays (
    store_id   UUID NOT NULL REFERENCES stores(id),
    day        DATE NOT NULL,
    note       TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 100),
    PRIMARY KEY (store_id, day)
);

-- People who work for a partner. store_id is NULL for a professional's own membership.
CREATE TABLE partner_staff (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    partner_id   UUID NOT NULL REFERENCES partners(id),
    store_id     UUID REFERENCES stores(id),
    user_id      UUID NOT NULL REFERENCES users(id),
    role         TEXT NOT NULL CHECK (role IN ('owner','manager','staff','packer','professional')),
    name         TEXT NOT NULL DEFAULT '' CHECK (length(name) <= 100),
    is_active    BOOLEAN NOT NULL DEFAULT TRUE,
    added_by     TEXT NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_used_at TIMESTAMPTZ
);
CREATE UNIQUE INDEX partner_staff_store_user ON partner_staff (store_id, user_id) WHERE store_id IS NOT NULL;
CREATE UNIQUE INDEX partner_staff_partner_user ON partner_staff (partner_id, user_id) WHERE store_id IS NULL;
CREATE INDEX partner_staff_user_idx ON partner_staff (user_id) WHERE is_active;

-- Weekly shifts of store staff (for the manager's planning and the opening checklist).
CREATE TABLE staff_shifts (
    id         BIGSERIAL PRIMARY KEY,
    staff_id   UUID NOT NULL REFERENCES partner_staff(id),
    weekday    SMALLINT NOT NULL CHECK (weekday BETWEEN 0 AND 6),   -- 0 = Sunday
    starts     TIME NOT NULL,
    ends       TIME NOT NULL                                         -- earlier than starts = past midnight
);
CREATE INDEX staff_shifts_staff_idx ON staff_shifts (staff_id);

-- Licences by category (FSSAI, drug licence, BIS, dealer licences, police verification ...).
CREATE TABLE partner_licences (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    partner_id    UUID NOT NULL REFERENCES partners(id),
    store_id      UUID REFERENCES stores(id),
    kind          TEXT NOT NULL CHECK (kind ~ '^[a-z_]{2,40}$'),
    number        TEXT NOT NULL CHECK (length(number) BETWEEN 3 AND 60),
    issued_on     DATE,
    expires_on    DATE,
    document_id   UUID REFERENCES sensitive.documents(id),
    status        TEXT NOT NULL DEFAULT 'submitted' CHECK (status IN ('submitted','verified','rejected','expired')),
    status_note   TEXT NOT NULL DEFAULT '',
    verified_by   TEXT NOT NULL DEFAULT '',
    verified_at   TIMESTAMPTZ,
    reminded_at   TIMESTAMPTZ,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (expires_on IS NULL OR issued_on IS NULL OR expires_on > issued_on)
);
CREATE INDEX partner_licences_partner_idx ON partner_licences (partner_id);
CREATE INDEX partner_licences_expiry_idx ON partner_licences (expires_on) WHERE status = 'verified';

-- ---------------------------------------------------------------- pilots
-- A pilot is a person (users.id) who delivers. They sign up in the Pilot app and cannot go online
-- until the admin approves their documents.
CREATE TABLE pilots (
    user_id               UUID PRIMARY KEY REFERENCES users(id),
    name                  TEXT NOT NULL DEFAULT '' CHECK (length(name) <= 100),
    vehicle_class         TEXT NOT NULL DEFAULT 'bike' CHECK (vehicle_class IN ('bicycle','bike','three_wheeler','mini_truck')),
    tier                  TEXT NOT NULL DEFAULT 'standard' CHECK (tier IN ('standard','pro')),
    onboarding            TEXT NOT NULL DEFAULT 'applying' CHECK (onboarding IN ('applying','submitted','approved','rejected','suspended')),
    onboarding_note       TEXT NOT NULL DEFAULT '',
    city_id               BIGINT REFERENCES cities(id),
    home_zone_id          BIGINT REFERENCES zones(id),
    home_store_id         UUID REFERENCES stores(id),
    status                TEXT NOT NULL DEFAULT 'offline' CHECK (status IN ('offline','online','break')),
    status_changed_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    training_done_at      TIMESTAMPTZ,
    high_value_training_at TIMESTAMPTZ,
    police_verified_at    TIMESTAMPTZ,
    accident_cover_until  DATE,
    rating_avg_x100       INT NOT NULL DEFAULT 0 CHECK (rating_avg_x100 BETWEEN 0 AND 500),
    rating_count          INT NOT NULL DEFAULT 0,
    delivered_trips       INT NOT NULL DEFAULT 0,
    safety_flags_90d      INT NOT NULL DEFAULT 0,
    payout_vpa_sealed     TEXT NOT NULL DEFAULT '',
    payout_vpa_hint       TEXT NOT NULL DEFAULT '',
    -- Gig-worker details for the government portal (Code on Social Security, 2020). (Lawyer)
    gig_portal_id_sealed  TEXT NOT NULL DEFAULT '',
    gig_portal_consent_at TIMESTAMPTZ,
    reviewed_by           TEXT NOT NULL DEFAULT '',
    reviewed_at           TIMESTAMPTZ,
    created_at            TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX pilots_onboarding_idx ON pilots (onboarding, created_at);

CREATE TABLE vehicles (
    id                   UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    pilot_id             UUID NOT NULL REFERENCES pilots(user_id),
    class                TEXT NOT NULL CHECK (class IN ('bicycle','bike','three_wheeler','mini_truck')),
    registration_number  TEXT NOT NULL DEFAULT '' CHECK (registration_number = '' OR registration_number ~ '^[A-Z]{2}[0-9]{1,2}[A-Z]{0,3}[0-9]{4}$'),
    is_electric          BOOLEAN NOT NULL DEFAULT FALSE,
    is_primary           BOOLEAN NOT NULL DEFAULT TRUE,
    verified             BOOLEAN NOT NULL DEFAULT FALSE,
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (class = 'bicycle' OR registration_number <> '')
);
CREATE UNIQUE INDEX vehicles_one_primary ON vehicles (pilot_id) WHERE is_primary;
CREATE UNIQUE INDEX vehicles_registration_uniq ON vehicles (registration_number) WHERE registration_number <> '';

CREATE TABLE pilot_documents (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    pilot_id      UUID NOT NULL REFERENCES pilots(user_id),
    kind          TEXT NOT NULL CHECK (kind ~ '^[a-z_]{2,40}$'),
    number_hint   TEXT NOT NULL DEFAULT '' CHECK (length(number_hint) <= 20),
    expires_on    DATE,
    document_id   UUID NOT NULL REFERENCES sensitive.documents(id),
    status        TEXT NOT NULL DEFAULT 'submitted' CHECK (status IN ('submitted','verified','rejected','expired')),
    status_note   TEXT NOT NULL DEFAULT '',
    verified_by   TEXT NOT NULL DEFAULT '',
    verified_at   TIMESTAMPTZ,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX pilot_documents_pilot_idx ON pilot_documents (pilot_id, kind, created_at DESC);

-- Shift slots the admin opens per zone; pilots book them.
CREATE TABLE shift_slots (
    id          BIGSERIAL PRIMARY KEY,
    zone_id     BIGINT NOT NULL REFERENCES zones(id),
    starts_at   TIMESTAMPTZ NOT NULL,
    ends_at     TIMESTAMPTZ NOT NULL,
    capacity    INT NOT NULL CHECK (capacity BETWEEN 1 AND 1000),
    created_by  TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (ends_at > starts_at AND ends_at <= starts_at + interval '16 hours')
);
CREATE INDEX shift_slots_zone_time_idx ON shift_slots (zone_id, starts_at);

CREATE TABLE shift_bookings (
    slot_id     BIGINT NOT NULL REFERENCES shift_slots(id),
    pilot_id    UUID NOT NULL REFERENCES pilots(user_id),
    status      TEXT NOT NULL DEFAULT 'booked' CHECK (status IN ('booked','cancelled','attended','missed')),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (slot_id, pilot_id)
);

-- Every online / offline / break change, for earnings, fairness and the gig-worker record.
CREATE TABLE pilot_status_events (
    id          BIGSERIAL PRIMARY KEY,
    pilot_id    UUID NOT NULL REFERENCES pilots(user_id),
    status      TEXT NOT NULL CHECK (status IN ('offline','online','break')),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX pilot_status_events_pilot_idx ON pilot_status_events (pilot_id, id DESC);
CREATE TRIGGER pilot_status_events_append_only BEFORE UPDATE OR DELETE ON pilot_status_events
    FOR EACH ROW EXECUTE FUNCTION refuse_history_change();
