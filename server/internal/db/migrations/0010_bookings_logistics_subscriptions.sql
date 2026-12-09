-- 0010: bookings (home services), logistics (parcels, transport, scrap pickups), subscriptions and
-- size exchanges (MASTER_PROMPT 4.3, 5.3, 5.16.7).
--
-- Bookings, parcels and scrap pickups are orders of another kind. They share the order's money path
-- (payments, ledger, refunds, invoices, cancellations, reviews, support); their own details live in
-- the tables below. A parcel has no store: the platform sells the delivery itself.

CREATE EXTENSION IF NOT EXISTS btree_gist;  -- lets the database refuse a professional booked twice at once

-- ---------------------------------------------------------------- orders of more kinds
ALTER TABLE orders
    ADD COLUMN kind            TEXT NOT NULL DEFAULT 'goods' CHECK (kind IN ('goods','booking','parcel','scrap')),
    ADD COLUMN pickup_location GEOGRAPHY(POINT, 4326),          -- parcels: where the pilot collects
    ADD COLUMN pickup_address  JSONB,                           -- parcels: a copy of the sender's address
    ADD COLUMN vehicle_class   TEXT CHECK (vehicle_class IS NULL OR vehicle_class IN ('bicycle','bike','three_wheeler','mini_truck'));
ALTER TABLE orders ALTER COLUMN store_id DROP NOT NULL;
ALTER TABLE orders ADD CONSTRAINT orders_store_by_kind CHECK ((kind = 'parcel') = (store_id IS NULL));
ALTER TABLE orders ADD CONSTRAINT orders_parcel_pickup CHECK (kind <> 'parcel' OR (pickup_location IS NOT NULL AND vehicle_class IS NOT NULL));
ALTER TABLE orders DROP CONSTRAINT orders_status_check;
ALTER TABLE orders ADD CONSTRAINT orders_status_check CHECK (status IN ('payment_pending','placed','accepted','packing','ready','started',
    'picked_up','arriving','delivered','rated','settled','cancelled','returned_to_store'));
-- 'exchange': fully paid by an item returned for another size. 'none': nothing to pay (scrap: the
-- dealer pays the customer).
ALTER TABLE orders DROP CONSTRAINT orders_payment_method_check;
ALTER TABLE orders ADD CONSTRAINT orders_payment_method_check CHECK (payment_method IN ('upi_store','upi_at_door','cash','razorpay','upi_platform','exchange','none'));
CREATE INDEX orders_store_kind_idx ON orders (store_id, kind, status) WHERE store_id IS NOT NULL;

-- Cash a pilot collects for the platform (parcels) has no store.
ALTER TABLE cash_collections ALTER COLUMN store_id DROP NOT NULL;

-- Platform services get the platform's own invoice; it is issued once per order like the others.
ALTER TABLE invoices DROP CONSTRAINT invoices_kind_check;
ALTER TABLE invoices ADD CONSTRAINT invoices_kind_check CHECK (kind IN ('goods','platform_fees','platform_service','credit_note','credits_usage'));
DROP INDEX invoices_once_per_order;
CREATE UNIQUE INDEX invoices_once_per_order ON invoices (order_id, kind) WHERE kind IN ('goods','platform_fees','platform_service');

-- ---------------------------------------------------------------- professionals
-- Professionals are rated per person; reviews may name one.
ALTER TABLE partner_staff
    ADD COLUMN rating_avg_x100 INT NOT NULL DEFAULT 0 CHECK (rating_avg_x100 BETWEEN 0 AND 500),
    ADD COLUMN rating_count    INT NOT NULL DEFAULT 0 CHECK (rating_count >= 0);
ALTER TABLE reviews DROP CONSTRAINT reviews_target_type_check;
ALTER TABLE reviews ADD CONSTRAINT reviews_target_type_check CHECK (target_type IN ('store','product','pilot','professional'));

-- ---------------------------------------------------------------- bookings (home services)
-- The job menu: fixed prices set by the business.
CREATE TABLE service_items (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    store_id          UUID NOT NULL REFERENCES stores(id),
    category_id       BIGINT NOT NULL REFERENCES categories(id),
    name              TEXT NOT NULL CHECK (length(name) BETWEEN 2 AND 80),
    description       TEXT NOT NULL DEFAULT '' CHECK (length(description) <= 500),
    price_paise       BIGINT NOT NULL CHECK (price_paise > 0 AND price_paise <= 10000000),
    duration_minutes  INT NOT NULL CHECK (duration_minutes BETWEEN 10 AND 600),
    guarantee_days    INT NOT NULL DEFAULT 0 CHECK (guarantee_days BETWEEN 0 AND 365),
    sac               TEXT NOT NULL DEFAULT '' CHECK (sac ~ '^([0-9]{4,8})?$'),     -- (CA)
    gst_rate_bp       INT CHECK (gst_rate_bp IS NULL OR gst_rate_bp BETWEEN 0 AND 4000), -- NULL = the booking default (CA)
    at_home           BOOLEAN NOT NULL DEFAULT TRUE,
    at_store          BOOLEAN NOT NULL DEFAULT FALSE,
    is_active         BOOLEAN NOT NULL DEFAULT TRUE,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (at_home OR at_store)
);
CREATE INDEX service_items_store_idx ON service_items (store_id) WHERE is_active;

CREATE TABLE bookings (
    order_id             UUID PRIMARY KEY REFERENCES orders(id),
    store_id             UUID NOT NULL REFERENCES stores(id),
    at_store             BOOLEAN NOT NULL DEFAULT FALSE,           -- the customer comes to the business
    professional_id      UUID REFERENCES partner_staff(id),        -- who does the job (set when accepted)
    slot_start           TIMESTAMPTZ NOT NULL,
    slot_end             TIMESTAMPTZ NOT NULL,
    active               BOOLEAN NOT NULL DEFAULT TRUE,            -- FALSE once cancelled: the time is free again
    start_code_required  BOOLEAN NOT NULL DEFAULT TRUE,
    before_photo_ids     TEXT[] NOT NULL DEFAULT '{}' CHECK (cardinality(before_photo_ids) <= 6),
    after_photo_ids      TEXT[] NOT NULL DEFAULT '{}' CHECK (cardinality(after_photo_ids) <= 6),
    prescription_doc_id  UUID REFERENCES sensitive.documents(id),  -- health data, kept in the separate store
    started_at           TIMESTAMPTZ,
    completed_at         TIMESTAMPTZ,
    guarantee_until      TIMESTAMPTZ,
    CHECK (slot_end > slot_start AND slot_end <= slot_start + interval '12 hours'),
    -- One professional is never booked for two jobs at the same time.
    EXCLUDE USING gist (professional_id WITH =, tstzrange(slot_start, slot_end) WITH &&) WHERE (active AND professional_id IS NOT NULL)
);
CREATE INDEX bookings_store_slot_idx ON bookings (store_id, slot_start) WHERE active;

-- The lines of a booking. Extras are proposed by the professional during the job and count only
-- after the customer approves them in the app.
CREATE TABLE booking_items (
    order_id         UUID NOT NULL REFERENCES orders(id),
    line_no          INT NOT NULL CHECK (line_no BETWEEN 1 AND 50),
    service_item_id  UUID REFERENCES service_items(id),            -- NULL for an extra or the visit charge
    name             TEXT NOT NULL CHECK (length(name) BETWEEN 2 AND 80),
    qty              INT NOT NULL CHECK (qty BETWEEN 1 AND 20),
    unit_paise       BIGINT NOT NULL CHECK (unit_paise > 0),
    line_paise       BIGINT NOT NULL CHECK (line_paise = qty * unit_paise),
    gst_rate_bp      INT NOT NULL DEFAULT 0,
    sac              TEXT NOT NULL DEFAULT '',
    commission_bp    INT NOT NULL DEFAULT 0 CHECK (commission_bp BETWEEN 0 AND 5000),  -- the category's rate, kept for re-pricing
    is_extra         BOOLEAN NOT NULL DEFAULT FALSE,
    status           TEXT NOT NULL DEFAULT 'ok' CHECK (status IN ('ok','proposed','approved','rejected')),
    proposed_by      UUID REFERENCES users(id),
    decided_at       TIMESTAMPTZ,
    PRIMARY KEY (order_id, line_no),
    CHECK (is_extra OR status = 'ok')
);

-- Guarantee claims: within the guarantee period the customer reports a problem; the business offers a
-- revisit or answers; the customer can take it to support.
CREATE TABLE booking_claims (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    order_id       UUID NOT NULL REFERENCES orders(id),
    user_id        UUID NOT NULL REFERENCES users(id),
    store_id       UUID NOT NULL REFERENCES stores(id),
    note           TEXT NOT NULL CHECK (length(note) BETWEEN 3 AND 1000),
    photo_ids      TEXT[] NOT NULL DEFAULT '{}' CHECK (cardinality(photo_ids) <= 6),
    status         TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open','revisit','resolved','rejected','escalated','closed')),
    revisit_at     TIMESTAMPTZ,
    response_note  TEXT NOT NULL DEFAULT '' CHECK (length(response_note) <= 500),
    decided_by     TEXT NOT NULL DEFAULT '',
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX booking_claims_one_open ON booking_claims (order_id) WHERE status IN ('open','revisit','escalated');
CREATE INDEX booking_claims_store_idx ON booking_claims (store_id, status);

-- ---------------------------------------------------------------- logistics (parcels and transport)
CREATE TABLE logistics_jobs (
    order_id                UUID PRIMARY KEY REFERENCES orders(id),
    vehicle_class           TEXT NOT NULL CHECK (vehicle_class IN ('bicycle','bike','three_wheeler','mini_truck')),
    helpers                 INT NOT NULL DEFAULT 0 CHECK (helpers BETWEEN 0 AND 4),
    payer                   TEXT NOT NULL CHECK (payer IN ('sender','receiver')),
    weight_g                INT NOT NULL CHECK (weight_g > 0 AND weight_g <= 2000000),
    declared_value_paise    BIGINT NOT NULL DEFAULT 0 CHECK (declared_value_paise >= 0),
    contents                TEXT NOT NULL CHECK (length(contents) BETWEEN 2 AND 200),
    -- The sender confirmed there is no cash, gold, jewellery or banned goods inside.
    banned_goods_confirmed  BOOLEAN NOT NULL CHECK (banned_goods_confirmed),
    receiver_name           TEXT NOT NULL CHECK (length(receiver_name) BETWEEN 1 AND 80),
    pilot_pay_paise         BIGINT NOT NULL CHECK (pilot_pay_paise >= 0),   -- from the priced bill (helpers included)
    pickup_photo_ids        TEXT[] NOT NULL DEFAULT '{}' CHECK (cardinality(pickup_photo_ids) <= 6),
    helpers_at_pickup       INT CHECK (helpers_at_pickup IS NULL OR helpers_at_pickup BETWEEN 0 AND 4)
);

-- Up to 3 stops between the pickup and the final drop, each with its own code.
CREATE TABLE logistics_stops (
    order_id      UUID NOT NULL REFERENCES orders(id),
    seq           INT NOT NULL CHECK (seq BETWEEN 1 AND 3),
    kind          TEXT NOT NULL CHECK (kind IN ('pickup','drop')),
    location      GEOGRAPHY(POINT, 4326) NOT NULL,
    address       JSONB NOT NULL,
    contact_name  TEXT NOT NULL CHECK (length(contact_name) BETWEEN 1 AND 80),
    code_sealed   TEXT NOT NULL,
    code_tries    INT NOT NULL DEFAULT 0,
    photo_id      TEXT NOT NULL DEFAULT '' CHECK (length(photo_id) <= 100),
    done_at       TIMESTAMPTZ,
    PRIMARY KEY (order_id, seq)
);

-- ---------------------------------------------------------------- scrap pickups (sell by weight)
-- A scrap dealer's rate card. A booking copies it, so a later change never alters a booked pickup.
CREATE TABLE scrap_rates (
    store_id    UUID NOT NULL REFERENCES stores(id),
    material    TEXT NOT NULL CHECK (material ~ '^[a-z_]{2,30}$'),
    name        TEXT NOT NULL CHECK (length(name) BETWEEN 2 AND 60),
    unit        TEXT NOT NULL CHECK (unit IN ('kg','piece')),
    rate_paise  BIGINT NOT NULL CHECK (rate_paise BETWEEN 0 AND 10000000),
    is_active   BOOLEAN NOT NULL DEFAULT TRUE,
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (store_id, material)
);

CREATE TABLE scrap_jobs (
    order_id              UUID PRIMARY KEY REFERENCES orders(id),
    rates                 JSONB NOT NULL,                                   -- the rate card at booking time
    estimate              TEXT NOT NULL DEFAULT '' CHECK (length(estimate) <= 300),
    payout_method         TEXT NOT NULL CHECK (payout_method IN ('cash','upi')),
    payout_vpa_sealed     TEXT NOT NULL DEFAULT '',
    payout_vpa_hint       TEXT NOT NULL DEFAULT '',
    value_paise           BIGINT NOT NULL DEFAULT 0 CHECK (value_paise >= 0), -- what the dealer pays the customer
    weighed_at            TIMESTAMPTZ,
    approved_at           TIMESTAMPTZ,                                      -- the customer accepted the weighed bill
    paid_at               TIMESTAMPTZ,                                      -- the dealer says it paid
    paid_reference        TEXT NOT NULL DEFAULT '' CHECK (length(paid_reference) <= 40),
    received_at           TIMESTAMPTZ,                                      -- the customer confirms the money arrived
    disputed_at           TIMESTAMPTZ,
    dispute_note          TEXT NOT NULL DEFAULT '' CHECK (length(dispute_note) <= 500),
    CHECK (payout_method <> 'upi' OR payout_vpa_sealed <> '')
);

CREATE TABLE scrap_lines (
    order_id        UUID NOT NULL REFERENCES orders(id),
    line_no         INT NOT NULL CHECK (line_no BETWEEN 1 AND 30),
    material        TEXT NOT NULL,
    name            TEXT NOT NULL,
    unit            TEXT NOT NULL CHECK (unit IN ('kg','piece')),
    quantity        INT NOT NULL CHECK (quantity BETWEEN 1 AND 10000000),  -- grams for kg, pieces otherwise
    rate_paise      BIGINT NOT NULL CHECK (rate_paise >= 0),
    amount_paise    BIGINT NOT NULL CHECK (amount_paise >= 0),
    scale_photo_id  TEXT NOT NULL DEFAULT '' CHECK (length(scale_photo_id) <= 100),
    PRIMARY KEY (order_id, line_no),
    CHECK (unit <> 'kg' OR scale_photo_id <> '')                           -- every weighing has a photo of the scale
);

-- ---------------------------------------------------------------- subscriptions (morning deliveries)
ALTER TABLE offers ADD COLUMN subscribable BOOLEAN NOT NULL DEFAULT FALSE;  -- the store offers this item on subscription

CREATE TABLE subscriptions (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id         UUID NOT NULL REFERENCES users(id),
    store_id        UUID NOT NULL REFERENCES stores(id),
    offer_id        UUID NOT NULL REFERENCES offers(id),
    address_id      UUID NOT NULL REFERENCES addresses(id),
    qty             INT NOT NULL CHECK (qty BETWEEN 1 AND 20),
    frequency       TEXT NOT NULL CHECK (frequency IN ('daily','alternate','weekly')),
    weekdays        SMALLINT[] NOT NULL DEFAULT '{}',                       -- weekly: 0 = Sunday ... 6 = Saturday
    start_date      DATE NOT NULL,
    payment_method  TEXT NOT NULL CHECK (payment_method IN ('cash','upi_at_door')),
    status          TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active','cancelled')),
    -- Changes respect the cut-off: each one says from which delivery day it applies.
    paused_from     DATE,
    resume_on       DATE,
    cancelled_from  DATE,
    next_qty        INT CHECK (next_qty IS NULL OR next_qty BETWEEN 1 AND 20),
    next_qty_from   DATE,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (frequency <> 'weekly' OR cardinality(weekdays) BETWEEN 1 AND 7),
    CHECK (resume_on IS NULL OR paused_from IS NULL OR resume_on > paused_from),
    CHECK ((next_qty IS NULL) = (next_qty_from IS NULL))
);
CREATE INDEX subscriptions_live_idx ON subscriptions (store_id) WHERE status = 'active';
CREATE UNIQUE INDEX subscriptions_one_per_item ON subscriptions (user_id, offer_id, address_id) WHERE status = 'active';

-- A vacation stops all of a customer's subscriptions for those days.
CREATE TABLE subscription_vacations (
    id          BIGSERIAL PRIMARY KEY,
    user_id     UUID NOT NULL REFERENCES users(id),
    from_date   DATE NOT NULL,
    to_date     DATE NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (to_date >= from_date AND to_date <= from_date + 90)
);
CREATE INDEX subscription_vacations_user_idx ON subscription_vacations (user_id, to_date);

-- One run per subscription per delivery day: the order it made, or why it was skipped.
CREATE TABLE subscription_runs (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    subscription_id  UUID NOT NULL REFERENCES subscriptions(id),
    run_date         DATE NOT NULL,
    status           TEXT NOT NULL CHECK (status IN ('placed','skipped','failed')),
    order_id         UUID REFERENCES orders(id),
    reason           TEXT NOT NULL DEFAULT '' CHECK (length(reason) <= 200),
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (subscription_id, run_date),
    CHECK ((status = 'placed') = (order_id IS NOT NULL))
);
CREATE INDEX subscription_runs_date_idx ON subscription_runs (run_date, status);
ALTER TABLE orders ADD COLUMN subscription_run_id UUID REFERENCES subscription_runs(id);

-- ---------------------------------------------------------------- size exchanges (5.16.7)
-- An exchange is a return of one size plus a new order for another, paid by the returned item.
ALTER TABLE returns
    ADD COLUMN exchange_order_id      UUID REFERENCES orders(id),
    ADD COLUMN exchange_credit_paise  BIGINT NOT NULL DEFAULT 0 CHECK (exchange_credit_paise >= 0);
ALTER TABLE orders ADD COLUMN exchange_return_id UUID REFERENCES returns(id);

-- ---------------------------------------------------------------- starting categories
-- Booking services and scrap pickups (the admin edits all of this; Hindi and Marathi names need a
-- language review before launch).
INSERT INTO categories (service_key, key, name_en, name_hi, name_mr, sort_order) VALUES
    ('grooming', 'salon', 'Salon & Grooming', 'सैलून और ग्रूमिंग', 'सलून आणि ग्रूमिंग', 1),
    ('repairs', 'electrician', 'Electrician', 'इलेक्ट्रीशियन', 'इलेक्ट्रिशियन', 1),
    ('repairs', 'plumber', 'Plumber', 'प्लंबर', 'प्लंबर', 2),
    ('repairs', 'appliance_repair', 'Appliance Repair', 'उपकरण मरम्मत', 'उपकरण दुरुस्ती', 3),
    ('repairs', 'carpenter', 'Carpenter', 'बढ़ई', 'सुतार', 4),
    ('pet_care', 'pet_grooming', 'Pet Grooming', 'पालतू ग्रूमिंग', 'पाळीव प्राणी ग्रूमिंग', 1),
    ('legal_docs', 'notary', 'Notary & Stamp Paper', 'नोटरी और स्टांप पेपर', 'नोटरी आणि स्टॅम्प पेपर', 1),
    ('community', 'community_help', 'Community Drives', 'सामुदायिक अभियान', 'सामुदायिक उपक्रम', 1),
    ('scrap', 'scrap_pickup', 'Scrap Pickup', 'कबाड़ पिकअप', 'भंगार पिकअप', 1);

INSERT INTO category_config (category_id, layout, return_window_hours, return_condition, otp_to_start, who_can_fulfil)
SELECT id, 'rows', 0, 'none', TRUE, '{professional}'::text[] FROM categories
WHERE key IN ('salon','electrician','plumber','appliance_repair','carpenter','pet_grooming','notary','community_help','scrap_pickup');
