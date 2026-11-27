-- HyperLocall — 0007 goods orders: one order per store (each store is paid directly), its lines,
-- an append-only event history, substitutions, customer dues and credits, returns, and reviews.
-- Orders keep their own copy of the delivery address and of every price, so later changes (or the
-- erasure of a closed account's addresses) never change a past order.

CREATE TABLE orders (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    code                TEXT NOT NULL UNIQUE,                 -- short code people read out, e.g. HL7K2M9Q
    client_order_id     TEXT NOT NULL CHECK (client_order_id ~ '^[A-Za-z0-9_-]{8,64}$'),
    user_id             UUID NOT NULL REFERENCES users(id),
    store_id            UUID NOT NULL REFERENCES stores(id),
    service_key         TEXT NOT NULL REFERENCES services(key),
    city_id             BIGINT NOT NULL REFERENCES cities(id),
    zone_id             BIGINT REFERENCES zones(id),
    status              TEXT NOT NULL CHECK (status IN ('payment_pending','placed','accepted','packing','ready','picked_up','arriving',
                                                         'delivered','rated','settled','cancelled','returned_to_store')),
    tier                TEXT NOT NULL CHECK (tier IN ('instant','h1','h4','same_day','scheduled')),
    window_start        TIMESTAMPTZ NOT NULL,
    window_end          TIMESTAMPTZ NOT NULL,
    payment_method      TEXT NOT NULL CHECK (payment_method IN ('upi_store','upi_at_door','cash','razorpay','upi_platform')),
    payment_status      TEXT NOT NULL CHECK (payment_status IN ('pending','paid','collect_on_delivery','failed','refund_due','refunded')),
    pricing_version     BIGINT NOT NULL,
    quote               JSONB NOT NULL,                       -- the full bill as priced by the server
    item_total_paise    BIGINT NOT NULL CHECK (item_total_paise >= 0),
    discount_paise      BIGINT NOT NULL DEFAULT 0 CHECK (discount_paise >= 0),
    coins_paise         BIGINT NOT NULL DEFAULT 0 CHECK (coins_paise >= 0),
    tip_paise           BIGINT NOT NULL DEFAULT 0 CHECK (tip_paise >= 0),
    previous_dues_paise BIGINT NOT NULL DEFAULT 0 CHECK (previous_dues_paise >= 0),
    total_paise         BIGINT NOT NULL CHECK (total_paise >= 0),
    store_dues_paise    BIGINT NOT NULL,                      -- what the store owes the platform for this order
    paid_paise          BIGINT NOT NULL DEFAULT 0 CHECK (paid_paise >= 0),
    refund_due_paise    BIGINT NOT NULL DEFAULT 0 CHECK (refund_due_paise >= 0),
    coupon_code         TEXT NOT NULL DEFAULT '',
    address             JSONB NOT NULL,                       -- a copy of the delivery address
    drop_location       GEOGRAPHY(POINT, 4326) NOT NULL,
    distance_m          INT NOT NULL CHECK (distance_m >= 0),
    instructions        TEXT NOT NULL DEFAULT '' CHECK (length(instructions) <= 300),
    gift_note           TEXT NOT NULL DEFAULT '' CHECK (length(gift_note) <= 200),
    business_gstin      TEXT NOT NULL DEFAULT '',
    has_high_value      BOOLEAN NOT NULL DEFAULT FALSE,
    pro_only            BOOLEAN NOT NULL DEFAULT FALSE,
    pilot_id            UUID REFERENCES pilots(user_id),      -- set by dispatch (step 9)
    delivery_code_sealed TEXT NOT NULL,                      -- the customer tells the pilot this code (sealed)
    delivery_code_tries INT NOT NULL DEFAULT 0,
    pickup_code_sealed  TEXT NOT NULL DEFAULT '',             -- the store gives this code to the pilot (sealed)
    pickup_code_tries   INT NOT NULL DEFAULT 0,
    accept_by           TIMESTAMPTZ,                          -- the store must accept before this
    cancel_reason       TEXT NOT NULL DEFAULT '',
    cancel_stage        TEXT NOT NULL DEFAULT '',
    cancelled_by        TEXT NOT NULL DEFAULT '',             -- customer, store, platform, support
    cancel_charge_paise BIGINT NOT NULL DEFAULT 0 CHECK (cancel_charge_paise >= 0),
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    accepted_at         TIMESTAMPTZ,
    ready_at            TIMESTAMPTZ,
    picked_up_at        TIMESTAMPTZ,
    delivered_at        TIMESTAMPTZ,
    cancelled_at        TIMESTAMPTZ,
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (user_id, client_order_id),
    CHECK (window_end > window_start),
    CHECK (refund_due_paise <= paid_paise)
);
CREATE INDEX orders_user_idx ON orders (user_id, created_at DESC);
CREATE INDEX orders_store_status_idx ON orders (store_id, status, created_at DESC);
CREATE INDEX orders_accept_by_idx ON orders (accept_by) WHERE status IN ('placed');

CREATE TABLE order_items (
    order_id            UUID NOT NULL REFERENCES orders(id),
    line_no             INT NOT NULL,
    offer_id            UUID NOT NULL REFERENCES offers(id),
    product_id          UUID NOT NULL REFERENCES products(id),
    category_id         BIGINT NOT NULL REFERENCES categories(id),
    name                TEXT NOT NULL,
    unit_label          TEXT NOT NULL DEFAULT '',
    qty                 INT NOT NULL CHECK (qty BETWEEN 1 AND 999),
    unit_paise          BIGINT NOT NULL CHECK (unit_paise > 0),
    mrp_paise           BIGINT NOT NULL,
    line_paise          BIGINT NOT NULL CHECK (line_paise = qty * unit_paise),
    gst_rate_bp         INT NOT NULL DEFAULT 0,
    hsn                 TEXT NOT NULL DEFAULT '',
    commission_bp       INT NOT NULL DEFAULT 0,
    is_high_value       BOOLEAN NOT NULL DEFAULT FALSE,
    is_open_box         BOOLEAN NOT NULL DEFAULT FALSE,
    return_window_hours INT NOT NULL DEFAULT 0,
    return_condition    TEXT NOT NULL DEFAULT 'none',
    substitution_pref   TEXT NOT NULL DEFAULT 'similar' CHECK (substitution_pref IN ('none','similar','call')),
    status              TEXT NOT NULL DEFAULT 'ok' CHECK (status IN ('ok','out_of_stock','substituted','removed')),
    serial              TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (order_id, line_no)
);

CREATE TABLE order_events (
    id          BIGSERIAL PRIMARY KEY,
    order_id    UUID NOT NULL REFERENCES orders(id),
    from_status TEXT NOT NULL,
    to_status   TEXT NOT NULL,
    actor_type  TEXT NOT NULL,
    actor_id    TEXT NOT NULL DEFAULT '',
    note        TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX order_events_order_idx ON order_events (order_id, id);
CREATE TRIGGER order_events_append_only BEFORE UPDATE OR DELETE ON order_events
    FOR EACH ROW EXECUTE FUNCTION refuse_history_change();

-- The store offers a replacement (another item or a smaller quantity); the customer decides.
CREATE TABLE substitutions (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    order_id        UUID NOT NULL REFERENCES orders(id),
    line_no         INT NOT NULL,
    new_offer_id    UUID REFERENCES offers(id),          -- NULL = the same item, fewer of it
    new_name        TEXT NOT NULL,
    new_qty         INT NOT NULL CHECK (new_qty BETWEEN 1 AND 999),
    new_unit_paise  BIGINT NOT NULL CHECK (new_unit_paise > 0),
    status          TEXT NOT NULL DEFAULT 'proposed' CHECK (status IN ('proposed','accepted','rejected','expired')),
    expires_at      TIMESTAMPTZ NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    decided_at      TIMESTAMPTZ
);
CREATE UNIQUE INDEX substitutions_one_open ON substitutions (order_id, line_no) WHERE status = 'proposed';

-- Money the customer owes from an unpaid cancellation charge, added to the next bill (5.16.6).
CREATE TABLE customer_dues (
    id            BIGSERIAL PRIMARY KEY,
    user_id       UUID NOT NULL REFERENCES users(id),
    order_id      UUID NOT NULL REFERENCES orders(id),
    amount_paise  BIGINT NOT NULL CHECK (amount_paise > 0),
    reason        TEXT NOT NULL,
    status        TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open','settled','waived')),
    settled_by    UUID REFERENCES orders(id),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (order_id)
);
CREATE INDEX customer_dues_open_idx ON customer_dues (user_id) WHERE status = 'open';

-- Customers who refused at the door lose cash and pay-at-door until support clears them.
CREATE TABLE customer_flags (
    user_id     UUID PRIMARY KEY REFERENCES users(id),
    refused_at_door_count INT NOT NULL DEFAULT 0,
    returns_count_90d     INT NOT NULL DEFAULT 0,
    pay_at_door_blocked   BOOLEAN NOT NULL DEFAULT FALSE,
    note        TEXT NOT NULL DEFAULT '',
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Returns (5.16.7): request → (review) → pickup with a code → store inspection → refund or dispute.
CREATE TABLE returns (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    order_id          UUID NOT NULL REFERENCES orders(id),
    user_id           UUID NOT NULL REFERENCES users(id),
    store_id          UUID NOT NULL REFERENCES stores(id),
    status            TEXT NOT NULL CHECK (status IN ('needs_review','approved','picked_up','accepted','disputed','refunded','rejected','cancelled')),
    reason            TEXT NOT NULL CHECK (reason IN ('wrong_item','damaged','defective','size','changed_mind','missing_part')),
    note              TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 500),
    photo_ids         TEXT[] NOT NULL DEFAULT '{}',
    customer_fault    BOOLEAN NOT NULL,                  -- size or changed mind: the pickup fee applies
    pickup_fee_paise  BIGINT NOT NULL DEFAULT 0 CHECK (pickup_fee_paise >= 0),
    item_value_paise  BIGINT NOT NULL CHECK (item_value_paise >= 0),
    refund_paise      BIGINT NOT NULL DEFAULT 0 CHECK (refund_paise >= 0),
    pickup_code_sealed TEXT NOT NULL,                     -- the customer gives this code to the pilot (sealed)
    pickup_code_tries INT NOT NULL DEFAULT 0,
    decision_note     TEXT NOT NULL DEFAULT '',
    decided_by        TEXT NOT NULL DEFAULT '',
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX returns_store_idx ON returns (store_id, status);
CREATE UNIQUE INDEX returns_one_open ON returns (order_id) WHERE status NOT IN ('refunded','rejected','cancelled');

CREATE TABLE return_items (
    return_id  UUID NOT NULL REFERENCES returns(id),
    line_no    INT NOT NULL,
    qty        INT NOT NULL CHECK (qty >= 1),
    serial     TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (return_id, line_no)
);

CREATE TABLE return_events (
    id         BIGSERIAL PRIMARY KEY,
    return_id  UUID NOT NULL REFERENCES returns(id),
    status     TEXT NOT NULL,
    actor_type TEXT NOT NULL,
    actor_id   TEXT NOT NULL DEFAULT '',
    note       TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TRIGGER return_events_append_only BEFORE UPDATE OR DELETE ON return_events
    FOR EACH ROW EXECUTE FUNCTION refuse_history_change();

-- Ratings and reviews of the store, a product, or the pilot of a delivered order.
CREATE TABLE reviews (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    order_id     UUID NOT NULL REFERENCES orders(id),
    user_id      UUID NOT NULL REFERENCES users(id),
    target_type  TEXT NOT NULL CHECK (target_type IN ('store','product','pilot')),
    target_id    TEXT NOT NULL,
    rating       INT NOT NULL CHECK (rating BETWEEN 1 AND 5),
    body         TEXT NOT NULL DEFAULT '' CHECK (length(body) <= 1000),
    photo_ids    TEXT[] NOT NULL DEFAULT '{}',
    status       TEXT NOT NULL DEFAULT 'visible' CHECK (status IN ('visible','hidden')),
    hidden_reason TEXT NOT NULL DEFAULT '',
    reply        TEXT NOT NULL DEFAULT '' CHECK (length(reply) <= 1000),
    replied_at   TIMESTAMPTZ,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (order_id, target_type, target_id)
);
CREATE INDEX reviews_target_idx ON reviews (target_type, target_id, created_at DESC) WHERE status = 'visible';
