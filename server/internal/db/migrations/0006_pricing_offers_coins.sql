-- HyperLocall — 0006 pricing and promotions: versioned pricing configuration (draft → publish →
-- roll back), GST rates by HSN with price steps, platform coupons and their uses, store offers
-- (approved by the admin), festivals, and the HL coins ledger.

CREATE TABLE pricing_configs (
    version       BIGSERIAL PRIMARY KEY,
    status        TEXT NOT NULL CHECK (status IN ('draft','published','archived')),
    config        JSONB NOT NULL,
    note          TEXT NOT NULL DEFAULT '',
    created_by    TEXT NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    published_at  TIMESTAMPTZ,
    published_by  TEXT NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX pricing_configs_one_published ON pricing_configs ((status)) WHERE status = 'published';

-- GST rate by HSN code (longest matching prefix wins) and, for clothes and footwear, by price:
-- a row with max_unit_price_paise applies to items at or below that price. Every rate is the CA's
-- to confirm; the starting rows are examples to review. (CA)
CREATE TABLE hsn_rates (
    id                   BIGSERIAL PRIMARY KEY,
    hsn_prefix           TEXT NOT NULL CHECK (hsn_prefix ~ '^[0-9]{2,8}$'),
    max_unit_price_paise BIGINT CHECK (max_unit_price_paise IS NULL OR max_unit_price_paise > 0),
    rate_bp              INT NOT NULL CHECK (rate_bp BETWEEN 0 AND 4000),
    note                 TEXT NOT NULL DEFAULT '',
    updated_by           TEXT NOT NULL DEFAULT '',
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE NULLS NOT DISTINCT (hsn_prefix, max_unit_price_paise)
);
INSERT INTO hsn_rates (hsn_prefix, max_unit_price_paise, rate_bp, note) VALUES
    ('0401', NULL, 0, 'Fresh milk (example, CA to confirm)'),
    ('0402', NULL, 500, 'Milk powder (example)'),
    ('1006', NULL, 500, 'Rice, packaged (example)'),
    ('61', 250000, 500, 'Knitted clothes up to ₹2,500 a piece (example, CA to confirm)'),
    ('61', NULL, 1800, 'Knitted clothes above ₹2,500 (example)'),
    ('62', 250000, 500, 'Woven clothes up to ₹2,500 (example)'),
    ('62', NULL, 1800, 'Woven clothes above ₹2,500 (example)'),
    ('64', 250000, 500, 'Footwear up to ₹2,500 a pair (example)'),
    ('64', NULL, 1800, 'Footwear above ₹2,500 (example)'),
    ('8517', NULL, 1800, 'Mobile phones (example)'),
    ('9503', NULL, 500, 'Toys (example)');

-- Platform coupons.
CREATE TABLE coupons (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    code                TEXT NOT NULL UNIQUE CHECK (code ~ '^[A-Z0-9]{3,20}$'),
    title               TEXT NOT NULL CHECK (length(title) BETWEEN 2 AND 80),
    kind                TEXT NOT NULL CHECK (kind IN ('percent','flat','free_delivery')),
    value_bp            INT NOT NULL DEFAULT 0 CHECK (value_bp BETWEEN 0 AND 10000),
    value_paise         BIGINT NOT NULL DEFAULT 0 CHECK (value_paise >= 0),
    max_discount_paise  BIGINT NOT NULL DEFAULT 0 CHECK (max_discount_paise >= 0),
    min_cart_paise      BIGINT NOT NULL DEFAULT 0 CHECK (min_cart_paise >= 0),
    platform_share_bp   INT NOT NULL DEFAULT 10000 CHECK (platform_share_bp BETWEEN 0 AND 10000),
    starts_at           TIMESTAMPTZ NOT NULL,
    ends_at             TIMESTAMPTZ NOT NULL,
    max_uses            INT NOT NULL DEFAULT 0 CHECK (max_uses >= 0),        -- 0 = no overall limit
    per_user_limit      INT NOT NULL DEFAULT 1 CHECK (per_user_limit BETWEEN 1 AND 100),
    new_customers_only  BOOLEAN NOT NULL DEFAULT FALSE,
    service_keys        TEXT[] NOT NULL DEFAULT '{}',                         -- empty = every service
    city_ids            BIGINT[] NOT NULL DEFAULT '{}',                       -- empty = every city
    is_active           BOOLEAN NOT NULL DEFAULT TRUE,
    created_by          TEXT NOT NULL DEFAULT '',
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (ends_at > starts_at),
    CHECK (kind <> 'percent' OR value_bp > 0),
    CHECK (kind <> 'flat' OR value_paise > 0)
);

CREATE TABLE coupon_uses (
    id           BIGSERIAL PRIMARY KEY,
    coupon_id    UUID NOT NULL REFERENCES coupons(id),
    user_id      UUID NOT NULL REFERENCES users(id),
    reference    TEXT NOT NULL,                 -- the order using it
    discount_paise BIGINT NOT NULL CHECK (discount_paise >= 0),
    device_hash  TEXT NOT NULL DEFAULT '',      -- spots many accounts on one phone (abuse check)
    reversed_at  TIMESTAMPTZ,                   -- the order was cancelled: the use no longer counts
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (coupon_id, reference)
);
CREATE INDEX coupon_uses_user_idx ON coupon_uses (coupon_id, user_id) WHERE reversed_at IS NULL;

-- Festivals: a name, a greeting and dates. Stores join with their own offers.
CREATE TABLE festivals (
    id          BIGSERIAL PRIMARY KEY,
    name        TEXT NOT NULL CHECK (length(name) BETWEEN 2 AND 60),
    greeting_en TEXT NOT NULL DEFAULT '' CHECK (length(greeting_en) <= 120),
    greeting_hi TEXT NOT NULL DEFAULT '' CHECK (length(greeting_hi) <= 120),
    greeting_mr TEXT NOT NULL DEFAULT '' CHECK (length(greeting_mr) <= 120),
    starts_on   DATE NOT NULL,
    ends_on     DATE NOT NULL,
    is_active   BOOLEAN NOT NULL DEFAULT TRUE,
    created_by  TEXT NOT NULL DEFAULT '',
    CHECK (ends_on >= starts_on)
);

-- A store's own offer, within the manager's cap, shown only after the admin approves it.
CREATE TABLE store_offers (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    store_id     UUID NOT NULL REFERENCES stores(id),
    title        TEXT NOT NULL CHECK (length(title) BETWEEN 2 AND 80),
    kind         TEXT NOT NULL CHECK (kind IN ('percent','flat')),
    value_bp     INT NOT NULL DEFAULT 0 CHECK (value_bp BETWEEN 0 AND 5000),
    value_paise  BIGINT NOT NULL DEFAULT 0 CHECK (value_paise >= 0),
    product_ids  UUID[] NOT NULL DEFAULT '{}',   -- empty = the whole store
    festival_id  BIGINT REFERENCES festivals(id),
    starts_at    TIMESTAMPTZ NOT NULL,
    ends_at      TIMESTAMPTZ NOT NULL,
    status       TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','approved','rejected','stopped')),
    status_note  TEXT NOT NULL DEFAULT '',
    created_by   TEXT NOT NULL,
    reviewed_by  TEXT NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (ends_at > starts_at),
    CHECK ((kind = 'percent' AND value_bp > 0) OR (kind = 'flat' AND value_paise > 0))
);
CREATE INDEX store_offers_live_idx ON store_offers (store_id, ends_at) WHERE status = 'approved';

-- HL coins: reward points, not money (not bought, not cashed, not transferable). Every earn,
-- spend, expiry and reversal is a row; the balance is their sum. (Lawyer, CA)
CREATE TABLE coins_entries (
    id          BIGSERIAL PRIMARY KEY,
    user_id     UUID NOT NULL REFERENCES users(id),
    delta_paise BIGINT NOT NULL CHECK (delta_paise <> 0),
    reason      TEXT NOT NULL CHECK (reason IN ('earn','spend','expire','reverse_earn','refund_spend','adjust')),
    reference   TEXT NOT NULL DEFAULT '',
    earned_id   BIGINT REFERENCES coins_entries(id),   -- which earn a spend or expiry uses up
    expires_at  TIMESTAMPTZ,                           -- earns only
    note        TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((reason = 'earn') = (expires_at IS NOT NULL))
);
CREATE INDEX coins_entries_user_idx ON coins_entries (user_id, id);
CREATE UNIQUE INDEX coins_entries_once ON coins_entries (user_id, reason, reference) WHERE reference <> '' AND reason IN ('earn','spend','reverse_earn','refund_spend');
CREATE TRIGGER coins_entries_append_only BEFORE UPDATE OR DELETE ON coins_entries
    FOR EACH ROW EXECUTE FUNCTION refuse_history_change();
