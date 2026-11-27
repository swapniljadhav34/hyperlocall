-- 0009_delivery: dispatch (trips, stops, offers), pilot safety (location warnings, phone check),
-- cash held by pilots and their deposits, SOS alerts, in-app calls and route summaries.
-- Live pilot locations are NOT stored here: they live in Valkey (package tracking).

-- ---------------------------------------------------------------- pilots: dispatch and safety fields
ALTER TABLE pilots
    ADD COLUMN device_ok_until    TIMESTAMPTZ,                 -- the daily phone check (Play Integrity) is valid until
    ADD COLUMN device_verdict     TEXT NOT NULL DEFAULT '',    -- the last result in plain words, for support
    ADD COLUMN device_checked_at  TIMESTAMPTZ,
    ADD COLUMN offers_received    INT NOT NULL DEFAULT 0 CHECK (offers_received >= 0),
    ADD COLUMN offers_accepted    INT NOT NULL DEFAULT 0 CHECK (offers_accepted >= 0),
    ADD COLUMN last_offer_at      TIMESTAMPTZ;                 -- fairness: who waited longest is asked first

-- ---------------------------------------------------------------- orders: delivery fields
ALTER TABLE orders
    ADD COLUMN trip_id            UUID,                        -- the pilot's trip carrying this order
    ADD COLUMN pilot_pay_paise    BIGINT NOT NULL DEFAULT 0 CHECK (pilot_pay_paise >= 0), -- fixed when the pilot accepts (tip not included)
    ADD COLUMN pilot_assigned_at  TIMESTAMPTZ,
    ADD COLUMN seal_number        TEXT NOT NULL DEFAULT '' CHECK (seal_number = '' OR seal_number ~ '^[A-Z0-9-]{4,32}$'), -- tamper-evident bag (5.17)
    ADD COLUMN handover_photo_id  TEXT NOT NULL DEFAULT '' CHECK (length(handover_photo_id) <= 100),
    ADD COLUMN dispatch_failed_at TIMESTAMPTZ;                 -- no pilot found after every round (ops are alerted)
CREATE INDEX orders_pilot_idx ON orders (pilot_id, status) WHERE pilot_id IS NOT NULL;

-- ---------------------------------------------------------------- trips
-- A trip is a pilot's ride: "declared" (a route pilot announces "I travel A -> B at 9:00") or "live"
-- (made when a pilot accepts an order without a declared route). Orders are stacked on trips.
CREATE TABLE trips (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    pilot_id         UUID NOT NULL REFERENCES pilots(user_id),
    kind             TEXT NOT NULL CHECK (kind IN ('declared','live')),
    status           TEXT NOT NULL DEFAULT 'planned' CHECK (status IN ('planned','active','done','cancelled')),
    path             GEOGRAPHY(LINESTRING, 4326) NOT NULL,
    path_polyline    TEXT NOT NULL DEFAULT '' CHECK (length(path_polyline) <= 20000),
    corridor_m       INT NOT NULL DEFAULT 800 CHECK (corridor_m BETWEEN 100 AND 5000),
    depart_at        TIMESTAMPTZ NOT NULL,
    arrive_by        TIMESTAMPTZ NOT NULL,
    capacity_orders  INT NOT NULL DEFAULT 3 CHECK (capacity_orders BETWEEN 1 AND 20),
    used_orders      INT NOT NULL DEFAULT 0 CHECK (used_orders >= 0),
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (arrive_by > depart_at AND arrive_by <= depart_at + interval '16 hours'),
    CHECK (used_orders <= capacity_orders)
);
CREATE INDEX trips_open_idx ON trips (status, arrive_by) WHERE status IN ('planned','active');
CREATE INDEX trips_path_idx ON trips USING GIST (path);
CREATE INDEX trips_pilot_idx ON trips (pilot_id, created_at DESC);
ALTER TABLE orders ADD CONSTRAINT orders_trip_fk FOREIGN KEY (trip_id) REFERENCES trips(id);

-- The stops of a trip in riding order (pickups before their drops).
CREATE TABLE trip_stops (
    id         BIGSERIAL PRIMARY KEY,
    trip_id    UUID NOT NULL REFERENCES trips(id),
    order_id   UUID NOT NULL REFERENCES orders(id),
    kind       TEXT NOT NULL CHECK (kind IN ('pickup','drop')),
    seq        INT NOT NULL,
    along      DOUBLE PRECISION NOT NULL DEFAULT 0 CHECK (along BETWEEN 0 AND 1), -- where it lies along the road (0 = start)
    done_at    TIMESTAMPTZ,
    UNIQUE (trip_id, order_id, kind)
);
CREATE INDEX trip_stops_trip_idx ON trip_stops (trip_id, seq);

-- ---------------------------------------------------------------- offers
-- One question to one pilot at a time. The database itself refuses a second open offer for the same
-- order or the same pilot, and asking the same pilot twice about one order.
CREATE TABLE dispatch_offers (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    order_id      UUID NOT NULL REFERENCES orders(id),
    pilot_id      UUID NOT NULL REFERENCES pilots(user_id),
    trip_id       UUID REFERENCES trips(id),
    tier          TEXT NOT NULL CHECK (tier IN ('route','same_route','nearest','admin')),
    status        TEXT NOT NULL DEFAULT 'offered' CHECK (status IN ('offered','accepted','declined','expired','withdrawn')),
    payout_paise  BIGINT NOT NULL CHECK (payout_paise >= 0),   -- pilot pay + tip, shown on the offer
    distance_m    INT NOT NULL DEFAULT 0 CHECK (distance_m >= 0), -- pilot to the pickup (nearest) or the detour (route)
    is_best       BOOLEAN NOT NULL DEFAULT FALSE,              -- a well-paid job (fairness cap per hour)
    expires_at    TIMESTAMPTZ NOT NULL,
    responded_at  TIMESTAMPTZ,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (order_id, pilot_id)
);
CREATE UNIQUE INDEX dispatch_offers_one_open_per_order ON dispatch_offers (order_id) WHERE status = 'offered';
CREATE UNIQUE INDEX dispatch_offers_one_open_per_pilot ON dispatch_offers (pilot_id) WHERE status = 'offered';
CREATE INDEX dispatch_offers_pilot_time_idx ON dispatch_offers (pilot_id, created_at DESC);

-- ---------------------------------------------------------------- pilot safety
-- Warnings about fake or impossible locations, failed phone checks, deliveries far from the drop.
-- Too many uncleared warnings in 24 hours take the pilot offline until support clears them.
CREATE TABLE pilot_location_flags (
    id          BIGSERIAL PRIMARY KEY,
    pilot_id    UUID NOT NULL REFERENCES pilots(user_id),
    kind        TEXT NOT NULL CHECK (kind IN ('mock_location','impossible_jump','device_check_failed','far_from_drop','wrong_codes')),
    order_id    UUID REFERENCES orders(id),
    lat         DOUBLE PRECISION,
    lng         DOUBLE PRECISION,
    detail      TEXT NOT NULL DEFAULT '' CHECK (length(detail) <= 300),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    cleared_at  TIMESTAMPTZ,
    cleared_by  TEXT NOT NULL DEFAULT '',
    clear_note  TEXT NOT NULL DEFAULT '' CHECK (length(clear_note) <= 300)
);
CREATE INDEX pilot_location_flags_pilot_idx ON pilot_location_flags (pilot_id, created_at DESC);

-- SOS: the pilot (or a customer during a delivery) asks for help. The ops team sees the live location.
CREATE TABLE sos_alerts (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id      UUID NOT NULL REFERENCES users(id),
    raised_as    TEXT NOT NULL CHECK (raised_as IN ('pilot','customer','partner')),
    order_id     UUID REFERENCES orders(id),
    lat          DOUBLE PRECISION,
    lng          DOUBLE PRECISION,
    status       TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open','acknowledged','closed')),
    note         TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 500),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    ack_by       TEXT NOT NULL DEFAULT '',
    ack_at       TIMESTAMPTZ,
    closed_by    TEXT NOT NULL DEFAULT '',
    closed_at    TIMESTAMPTZ
);
CREATE INDEX sos_alerts_open_idx ON sos_alerts (status, created_at DESC);

-- ---------------------------------------------------------------- cash held by pilots (5.16.3)
-- Each cash order the pilot collects; the pilot hands the cash to the store (goods), which confirms.
CREATE TABLE cash_deposits (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    pilot_id      UUID NOT NULL REFERENCES pilots(user_id),
    store_id      UUID REFERENCES stores(id),                 -- NULL = deposited to the platform
    amount_paise  BIGINT NOT NULL CHECK (amount_paise > 0),
    status        TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','confirmed','disputed')),
    note          TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 300),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    decided_by    TEXT NOT NULL DEFAULT '',
    decided_at    TIMESTAMPTZ
);
CREATE INDEX cash_deposits_store_idx ON cash_deposits (store_id, status, created_at DESC);
CREATE INDEX cash_deposits_pilot_idx ON cash_deposits (pilot_id, created_at DESC);

CREATE TABLE cash_collections (
    order_id      UUID PRIMARY KEY REFERENCES orders(id),
    pilot_id      UUID NOT NULL REFERENCES pilots(user_id),
    store_id      UUID NOT NULL REFERENCES stores(id),
    amount_paise  BIGINT NOT NULL CHECK (amount_paise > 0),
    collected_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    deposit_id    UUID REFERENCES cash_deposits(id)
);
CREATE INDEX cash_collections_pilot_idx ON cash_collections (pilot_id) WHERE deposit_id IS NULL;

-- ---------------------------------------------------------------- in-app calls
-- Only between the people of one live order; no phone number is ever shown.
CREATE TABLE call_sessions (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    order_id     UUID NOT NULL REFERENCES orders(id),
    caller_role  TEXT NOT NULL CHECK (caller_role IN ('customer','pilot','store')),
    caller_id    UUID NOT NULL REFERENCES users(id),
    callee_role  TEXT NOT NULL CHECK (callee_role IN ('customer','pilot','store')),
    status       TEXT NOT NULL DEFAULT 'ringing' CHECK (status IN ('ringing','answered','ended','missed')),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    answered_at  TIMESTAMPTZ,
    ended_at     TIMESTAMPTZ,
    CHECK (caller_role <> callee_role)
);
CREATE INDEX call_sessions_order_idx ON call_sessions (order_id, created_at DESC);

-- ---------------------------------------------------------------- route summaries
-- Live points are deleted within 24 hours; this short summary stays for disputes.
CREATE TABLE route_summaries (
    order_id      UUID PRIMARY KEY REFERENCES orders(id),
    pilot_id      UUID NOT NULL REFERENCES pilots(user_id),
    points        INT NOT NULL DEFAULT 0,
    distance_m    INT NOT NULL DEFAULT 0,
    polyline      TEXT NOT NULL DEFAULT '' CHECK (length(polyline) <= 20000), -- simplified path
    delivered_lat DOUBLE PRECISION,
    delivered_lng DOUBLE PRECISION,
    drop_distance_m INT,                                     -- how far from the drop the delivery was marked
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
