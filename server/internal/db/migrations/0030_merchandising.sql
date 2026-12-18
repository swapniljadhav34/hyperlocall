-- 0030 Merchandising (docs/BACKEND_MERCHANDISING.md): #tags, heroes with products, page sections,
-- automatic promotions with funding, campaigns, listing facts for sorting, brand accounts and
-- wallets, ad slots, measurement and A/B variants.
--
-- The old banners, store_heroes, store_offers and festivals are copied into the new tables and then
-- dropped: heroes, promotions and campaigns are the single source from here on.

-- ---------------------------------------------------------------- tags
CREATE TABLE tags (
    slug        TEXT PRIMARY KEY CHECK (slug ~ '^[a-z0-9_]{2,30}$'),
    label_en    TEXT NOT NULL CHECK (length(label_en) BETWEEN 1 AND 40),
    label_hi    TEXT NOT NULL DEFAULT '' CHECK (length(label_hi) <= 40),
    label_mr    TEXT NOT NULL DEFAULT '' CHECK (length(label_mr) <= 40),
    kind        TEXT NOT NULL DEFAULT 'theme' CHECK (kind IN ('theme','campaign','brand','diet','occasion')),
    service_key TEXT REFERENCES services(key),             -- NULL = cross-service
    is_active   BOOLEAN NOT NULL DEFAULT TRUE,
    created_by  TEXT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE product_tags (
    product_id UUID NOT NULL REFERENCES products(id),
    tag_slug   TEXT NOT NULL REFERENCES tags(slug),
    added_by   TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (product_id, tag_slug)
);
CREATE INDEX product_tags_tag_idx ON product_tags (tag_slug);

-- Trending tags: counts per day only, never who searched or added.
CREATE TABLE tag_stats_daily (
    tag_slug TEXT NOT NULL REFERENCES tags(slug) ON DELETE CASCADE,
    day      DATE NOT NULL,
    searches INT NOT NULL DEFAULT 0 CHECK (searches >= 0),
    adds     INT NOT NULL DEFAULT 0 CHECK (adds >= 0),
    PRIMARY KEY (tag_slug, day)
);

-- ---------------------------------------------------------------- campaigns
-- A named, scheduled umbrella over heroes, sections, promotions and a #tag ("Diwali Sale").
-- Festivals are campaigns of kind 'festival' (their greeting is kept).
CREATE TABLE campaigns (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name         TEXT NOT NULL CHECK (length(name) BETWEEN 2 AND 60),
    slug         TEXT NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9-]{2,60}$'),   -- landing page /campaign/{slug}
    kind         TEXT NOT NULL CHECK (kind IN ('festival','season','category','brand','store','clearance')),
    tag_slug     TEXT REFERENCES tags(slug),                                -- the campaign #hashtag
    greeting_en  TEXT NOT NULL DEFAULT '' CHECK (length(greeting_en) <= 120),
    greeting_hi  TEXT NOT NULL DEFAULT '' CHECK (length(greeting_hi) <= 120),
    greeting_mr  TEXT NOT NULL DEFAULT '' CHECK (length(greeting_mr) <= 120),
    city_ids     BIGINT[] NOT NULL DEFAULT '{}',
    service_keys TEXT[] NOT NULL DEFAULT '{}',
    starts_at    TIMESTAMPTZ NOT NULL,
    ends_at      TIMESTAMPTZ NOT NULL,
    budget_paise BIGINT NOT NULL DEFAULT 0 CHECK (budget_paise >= 0),
    status       TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','approved','paused','ended')),
    created_by   TEXT NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (ends_at > starts_at)
);
CREATE INDEX campaigns_live_idx ON campaigns (status, ends_at);

-- ---------------------------------------------------------------- heroes
-- One table for every carousel card: home, service tab, category, a store's own carousel, brand
-- pages and campaign pages. Price, discount and stock are never stored here (computed at read time).
CREATE TABLE heroes (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    scope          TEXT NOT NULL CHECK (scope IN ('home','service','category','store','brand','campaign')),
    service_key    TEXT REFERENCES services(key),
    category_id    BIGINT REFERENCES categories(id),
    store_id       UUID REFERENCES stores(id),
    brand_id       BIGINT REFERENCES brands(id),       -- scope brand, or the sponsor of a sponsored hero
    campaign_id    UUID REFERENCES campaigns(id),
    layout         TEXT NOT NULL CHECK (layout IN ('image','image_products','product_spotlight','video','countdown_deal')),
    headline_en    TEXT NOT NULL CHECK (length(headline_en) BETWEEN 1 AND 60),
    headline_hi    TEXT NOT NULL DEFAULT '' CHECK (length(headline_hi) <= 60),
    headline_mr    TEXT NOT NULL DEFAULT '' CHECK (length(headline_mr) <= 60),
    subline_en     TEXT NOT NULL DEFAULT '' CHECK (length(subline_en) <= 90),
    cta_en         TEXT NOT NULL DEFAULT '' CHECK (length(cta_en) <= 20),
    media_id       UUID NOT NULL REFERENCES media_assets(id),
    bg_token       TEXT NOT NULL DEFAULT '' CHECK (bg_token ~ '^[a-z0-9_.]{0,40}$'),   -- theme colour token, never a raw hex
    -- target: 'route' is an in-app route kept from the old banners (never an outside address).
    target_kind    TEXT NOT NULL CHECK (target_kind IN ('items','tag','category','store','brand','campaign','search','route')),
    target_ref     TEXT NOT NULL DEFAULT '' CHECK (length(target_ref) <= 120),
    audience       TEXT NOT NULL DEFAULT 'all' CHECK (audience IN ('all','new','returning','lapsed')),
    city_ids       BIGINT[] NOT NULL DEFAULT '{}',
    zone_ids       BIGINT[] NOT NULL DEFAULT '{}',
    starts_at      TIMESTAMPTZ,
    ends_at        TIMESTAMPTZ,
    sort_order     INT NOT NULL DEFAULT 0,
    is_sponsored   BOOLEAN NOT NULL DEFAULT FALSE,     -- forces the "Ad" label in the API
    -- A/B: a variant names the hero it competes with and the share of traffic it gets.
    variant_of     UUID REFERENCES heroes(id),
    traffic_bp     INT NOT NULL DEFAULT 10000 CHECK (traffic_bp BETWEEN 0 AND 10000),
    status         TEXT NOT NULL DEFAULT 'draft'
                   CHECK (status IN ('draft','proposed','approved','rejected','paused','ended')),
    status_note    TEXT NOT NULL DEFAULT '' CHECK (length(status_note) <= 300),
    created_by     TEXT NOT NULL,
    decided_by     TEXT NOT NULL DEFAULT '',
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (ends_at IS NULL OR starts_at IS NULL OR ends_at > starts_at),
    CHECK (scope <> 'store' OR store_id IS NOT NULL),
    CHECK (scope NOT IN ('service','category') OR service_key IS NOT NULL),
    CHECK (scope <> 'category' OR category_id IS NOT NULL),
    CHECK (scope <> 'brand' OR brand_id IS NOT NULL),
    CHECK (scope <> 'campaign' OR campaign_id IS NOT NULL),
    CHECK (layout <> 'countdown_deal' OR ends_at IS NOT NULL),          -- countdowns only to a real end time
    CHECK (NOT is_sponsored OR brand_id IS NOT NULL OR store_id IS NOT NULL),
    CHECK (variant_of IS NULL OR variant_of <> id)
);
CREATE INDEX heroes_slot_idx ON heroes (scope, status, sort_order);
CREATE INDEX heroes_store_idx ON heroes (store_id) WHERE scope = 'store';
CREATE INDEX heroes_variant_idx ON heroes (variant_of) WHERE variant_of IS NOT NULL;

CREATE TABLE hero_items (
    hero_id     UUID NOT NULL REFERENCES heroes(id) ON DELETE CASCADE,
    product_id  UUID NOT NULL REFERENCES products(id),
    position    INT NOT NULL DEFAULT 0,
    badge_en    TEXT NOT NULL DEFAULT '' CHECK (length(badge_en) <= 20),   -- "New", "Bestseller"; never "% OFF" (computed)
    PRIMARY KEY (hero_id, product_id)
);

-- ---------------------------------------------------------------- promotions
CREATE TABLE promotions (
    id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    title_en           TEXT NOT NULL CHECK (length(title_en) BETWEEN 2 AND 60),
    kind               TEXT NOT NULL CHECK (kind IN (
                         'percent','flat','price_drop',      -- per unit
                         'bogo','bundle_price',              -- buy X get Y / "2 for ₹99"
                         'cart_tier',                        -- ₹ off above a basket value
                         'free_gift','clearance')),          -- gift product / near-expiry batches
    rule               JSONB NOT NULL DEFAULT '{}',           -- kind-specific, checked in Go
    value_bp           INT NOT NULL DEFAULT 0 CHECK (value_bp BETWEEN 0 AND 9000),
    value_paise        BIGINT NOT NULL DEFAULT 0 CHECK (value_paise >= 0),
    max_discount_paise BIGINT NOT NULL DEFAULT 0 CHECK (max_discount_paise >= 0),
    -- what it applies to (all non-empty filters must match)
    store_ids          UUID[]   NOT NULL DEFAULT '{}',        -- empty = every store that opts in
    product_ids        UUID[]   NOT NULL DEFAULT '{}',
    category_ids       BIGINT[] NOT NULL DEFAULT '{}',
    brand_ids          BIGINT[] NOT NULL DEFAULT '{}',
    tag_slugs          TEXT[]   NOT NULL DEFAULT '{}',
    service_keys       TEXT[]   NOT NULL DEFAULT '{}',
    city_ids           BIGINT[] NOT NULL DEFAULT '{}',
    audience           TEXT NOT NULL DEFAULT 'all' CHECK (audience IN ('all','new','returning','lapsed','member')),
    -- who pays, in basis points; must sum to 10000
    funder_platform_bp INT NOT NULL DEFAULT 0 CHECK (funder_platform_bp BETWEEN 0 AND 10000),
    funder_store_bp    INT NOT NULL DEFAULT 10000 CHECK (funder_store_bp BETWEEN 0 AND 10000),
    funder_brand_bp    INT NOT NULL DEFAULT 0 CHECK (funder_brand_bp BETWEEN 0 AND 10000),
    funder_brand_id    BIGINT REFERENCES brands(id),
    budget_paise       BIGINT NOT NULL DEFAULT 0 CHECK (budget_paise >= 0),   -- 0 = no cap; stops when spent
    spent_paise        BIGINT NOT NULL DEFAULT 0 CHECK (spent_paise >= 0),
    stock_cap_units    INT NOT NULL DEFAULT 0 CHECK (stock_cap_units >= 0),   -- flash deal: real units only; 0 = no cap
    units_used         INT NOT NULL DEFAULT 0 CHECK (units_used >= 0),
    per_user_limit     INT NOT NULL DEFAULT 0 CHECK (per_user_limit BETWEEN 0 AND 100),
    priority           INT NOT NULL DEFAULT 100,
    stackable          BOOLEAN NOT NULL DEFAULT FALSE,
    campaign_id        UUID REFERENCES campaigns(id),
    created_by_scope   TEXT NOT NULL CHECK (created_by_scope IN ('platform','store','brand')),
    starts_at          TIMESTAMPTZ NOT NULL,
    ends_at            TIMESTAMPTZ NOT NULL,
    status             TEXT NOT NULL DEFAULT 'proposed'
                       CHECK (status IN ('draft','proposed','approved','rejected','paused','exhausted','ended')),
    status_note        TEXT NOT NULL DEFAULT '' CHECK (length(status_note) <= 300),
    created_by         TEXT NOT NULL,
    decided_by         TEXT NOT NULL DEFAULT '',
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (ends_at > starts_at),
    CHECK (funder_platform_bp + funder_store_bp + funder_brand_bp = 10000),
    CHECK (funder_brand_bp = 0 OR funder_brand_id IS NOT NULL),
    CHECK (stock_cap_units = 0 OR units_used <= stock_cap_units)          -- a flash deal never sells past its cap
);
CREATE INDEX promotions_live_idx ON promotions (status, ends_at);

-- One row per promotion per order. Cancelling the order sets reversed_at and gives back the budget
-- and the units. platform_paise and brand_paise are the funded parts of the discount as priced (GST
-- included); the exact amounts without GST paid to the store are on the order's bill.
CREATE TABLE promotion_uses (
    promotion_id   UUID NOT NULL REFERENCES promotions(id),
    order_id       UUID NOT NULL REFERENCES orders(id),
    user_id        UUID NOT NULL REFERENCES users(id),
    discount_paise BIGINT NOT NULL CHECK (discount_paise >= 0),
    units          INT NOT NULL DEFAULT 0 CHECK (units >= 0),
    platform_paise BIGINT NOT NULL DEFAULT 0 CHECK (platform_paise >= 0),
    brand_paise    BIGINT NOT NULL DEFAULT 0 CHECK (brand_paise >= 0),
    brand_id       BIGINT REFERENCES brands(id),
    reversed_at    TIMESTAMPTZ,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (promotion_id, order_id),
    CHECK (brand_paise = 0 OR brand_id IS NOT NULL)
);
CREATE INDEX promotion_uses_user_idx ON promotion_uses (promotion_id, user_id) WHERE reversed_at IS NULL;
CREATE INDEX promotion_uses_order_idx ON promotion_uses (order_id);

-- A store joins a platform or brand promotion that names no stores.
CREATE TABLE store_promotion_optins (
    promotion_id UUID NOT NULL REFERENCES promotions(id),
    store_id     UUID NOT NULL REFERENCES stores(id),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (promotion_id, store_id)
);

-- Every price or MRP change, for the "no MRP inflation" guard (CCPA 2023, Legal Metrology, Lawyer).
CREATE TABLE offer_price_history (
    id             BIGSERIAL PRIMARY KEY,
    offer_id       UUID NOT NULL REFERENCES offers(id),
    old_price_paise BIGINT,
    old_mrp_paise  BIGINT,
    price_paise    BIGINT NOT NULL,
    mrp_paise      BIGINT NOT NULL,
    changed_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX offer_price_history_idx ON offer_price_history (offer_id, changed_at DESC);

CREATE FUNCTION record_offer_price() RETURNS trigger AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        INSERT INTO offer_price_history (offer_id, price_paise, mrp_paise) VALUES (NEW.id, NEW.price_paise, NEW.mrp_paise);
    ELSIF NEW.price_paise <> OLD.price_paise OR NEW.mrp_paise <> OLD.mrp_paise THEN
        INSERT INTO offer_price_history (offer_id, old_price_paise, old_mrp_paise, price_paise, mrp_paise)
        VALUES (NEW.id, OLD.price_paise, OLD.mrp_paise, NEW.price_paise, NEW.mrp_paise);
    END IF;
    RETURN NEW;
END $$ LANGUAGE plpgsql;
CREATE TRIGGER offers_price_history AFTER INSERT OR UPDATE OF price_paise, mrp_paise ON offers
    FOR EACH ROW EXECUTE FUNCTION record_offer_price();

-- Today's prices are the starting point of the history.
INSERT INTO offer_price_history (offer_id, price_paise, mrp_paise, changed_at)
SELECT id, price_paise, mrp_paise, created_at FROM offers;

-- ---------------------------------------------------------------- page sections
CREATE TABLE page_sections (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    page             TEXT NOT NULL CHECK (page IN ('home','service','category','store','brand','campaign')),
    page_ref         TEXT NOT NULL DEFAULT '' CHECK (length(page_ref) <= 64),   -- store id, category id, service key ...
    kind             TEXT NOT NULL CHECK (kind IN (
                       'hero_carousel','product_rail','deal_card','category_grid',
                       'brand_strip','tag_chips','collection','store_note')),
    title_en         TEXT NOT NULL DEFAULT '' CHECK (length(title_en) <= 40),
    title_hi         TEXT NOT NULL DEFAULT '' CHECK (length(title_hi) <= 40),
    title_mr         TEXT NOT NULL DEFAULT '' CHECK (length(title_mr) <= 40),
    body_en          TEXT NOT NULL DEFAULT '' CHECK (length(body_en) <= 300),     -- store_note text
    source           TEXT NOT NULL CHECK (source IN ('manual','tag','category','brand','rule','none')),
    source_ref       TEXT NOT NULL DEFAULT '' CHECK (length(source_ref) <= 64),
    product_ids      UUID[] NOT NULL DEFAULT '{}',
    media_id         UUID REFERENCES media_assets(id),
    rule_key         TEXT NOT NULL DEFAULT '' CHECK (rule_key IN ('',
                       'newest','on_promotion','top_discount','bestsellers','buy_again',
                       'low_price','back_in_stock','clearance')),
    max_items        INT NOT NULL DEFAULT 12 CHECK (max_items BETWEEN 1 AND 40),
    style            TEXT NOT NULL DEFAULT 'default' CHECK (style ~ '^[a-z0-9_]{1,30}$'),   -- theme style key, not free CSS
    starts_at        TIMESTAMPTZ,
    ends_at          TIMESTAMPTZ,
    sort_order       INT NOT NULL DEFAULT 0,
    status           TEXT NOT NULL DEFAULT 'approved' CHECK (status IN ('draft','proposed','approved','paused','rejected')),
    is_sponsored     BOOLEAN NOT NULL DEFAULT FALSE,
    sponsor_brand_id BIGINT REFERENCES brands(id),
    variant_of       UUID REFERENCES page_sections(id),
    traffic_bp       INT NOT NULL DEFAULT 10000 CHECK (traffic_bp BETWEEN 0 AND 10000),
    created_by       TEXT NOT NULL,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (ends_at IS NULL OR starts_at IS NULL OR ends_at > starts_at),
    CHECK (source <> 'rule' OR rule_key <> ''),
    CHECK (NOT is_sponsored OR sponsor_brand_id IS NOT NULL)
);
CREATE INDEX page_sections_page_idx ON page_sections (page, page_ref, sort_order);

-- Admin may hide sorts per category: the sorts offered there (empty = every sort).
ALTER TABLE category_config ADD COLUMN sorts TEXT[] NOT NULL DEFAULT '{}';

-- ---------------------------------------------------------------- listing facts
-- One row per offer with what lists sort and filter on, kept fresh by the merch.refresh_facts job.
-- The basket quote never reads it: it re-prices live.
CREATE TABLE listing_facts (
    offer_id              UUID PRIMARY KEY REFERENCES offers(id),
    product_id            UUID NOT NULL,
    store_id              UUID NOT NULL,
    category_id           BIGINT NOT NULL,
    brand_id              BIGINT,
    service_key           TEXT NOT NULL,
    effective_price_paise BIGINT NOT NULL,
    mrp_paise             BIGINT NOT NULL,
    discount_bp           INT NOT NULL,
    best_promotion_id     UUID,
    promo_ends_at         TIMESTAMPTZ,
    in_stock              BOOLEAN NOT NULL,
    free_units            INT NOT NULL DEFAULT 0,
    low_stock_at          INT NOT NULL DEFAULT 3,
    first_listed_at       TIMESTAMPTZ NOT NULL,
    back_in_stock_at      TIMESTAMPTZ,
    near_expiry           BOOLEAN NOT NULL DEFAULT FALSE,
    sold_14d              INT NOT NULL DEFAULT 0,
    rating_x100           INT NOT NULL DEFAULT 0,          -- the product's visible review average
    updated_at            TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX listing_facts_cat_discount_idx ON listing_facts (category_id, discount_bp DESC);
CREATE INDEX listing_facts_cat_new_idx ON listing_facts (category_id, first_listed_at DESC);
CREATE INDEX listing_facts_store_idx ON listing_facts (store_id, discount_bp DESC);
CREATE INDEX listing_facts_product_idx ON listing_facts (product_id);
CREATE INDEX listing_facts_promo_end_idx ON listing_facts (promo_ends_at) WHERE promo_ends_at IS NOT NULL;

-- Offers waiting for their facts to be worked out again. Offers and stock mark themselves here.
CREATE TABLE listing_dirty (
    offer_id  UUID PRIMARY KEY,
    marked_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- One function per table: PL/pgSQL checks every field a statement names, so one shared function
-- reading NEW.id would fail on stock rows (which have offer_id, not id).
CREATE FUNCTION mark_offer_dirty() RETURNS trigger AS $$
BEGIN
    INSERT INTO listing_dirty (offer_id) VALUES (NEW.id) ON CONFLICT (offer_id) DO NOTHING;
    RETURN NEW;
END $$ LANGUAGE plpgsql;
CREATE FUNCTION mark_stock_dirty() RETURNS trigger AS $$
BEGIN
    INSERT INTO listing_dirty (offer_id) VALUES (NEW.offer_id) ON CONFLICT (offer_id) DO NOTHING;
    RETURN NEW;
END $$ LANGUAGE plpgsql;
CREATE TRIGGER offers_listing_dirty AFTER INSERT OR UPDATE ON offers FOR EACH ROW EXECUTE FUNCTION mark_offer_dirty();
CREATE TRIGGER stock_listing_dirty AFTER INSERT OR UPDATE ON stock FOR EACH ROW EXECUTE FUNCTION mark_stock_dirty();

INSERT INTO listing_dirty (offer_id) SELECT id FROM offers;

-- Small bookmarks for merchandising jobs (for example when promotion starts were last looked at).
CREATE TABLE merch_state (
    key TEXT PRIMARY KEY CHECK (key ~ '^[a-z_.]{2,40}$'),
    at  TIMESTAMPTZ NOT NULL
);

-- ---------------------------------------------------------------- brands
-- Brand partners. Brand users do not sign in yet: the admin acts for them.
CREATE TABLE brand_accounts (
    brand_id    BIGINT PRIMARY KEY REFERENCES brands(id),
    legal_name  TEXT NOT NULL CHECK (length(legal_name) BETWEEN 2 AND 120),
    gstin       TEXT NOT NULL DEFAULT '' CHECK (gstin = '' OR gstin ~ '^[0-9]{2}[A-Z0-9]{13}$'),
    verified    BOOLEAN NOT NULL DEFAULT FALSE,
    status      TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active','paused','closed')),
    created_by  TEXT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Brand wallet top-ups are paid to the platform's UPI and trusted only after a verified confirmation.
ALTER TABLE payments ADD COLUMN brand_id BIGINT REFERENCES brands(id);
ALTER TABLE payments DROP CONSTRAINT payments_kind_check;
ALTER TABLE payments ADD CONSTRAINT payments_kind_check CHECK (kind IN ('order','topup','pilot_topup','brand_topup','mandate_debit'));
ALTER TABLE payments ADD CONSTRAINT payments_brand_only_for_brand_topup CHECK ((kind = 'brand_topup') = (brand_id IS NOT NULL));
ALTER TABLE credit_topups ADD COLUMN brand_id BIGINT REFERENCES brands(id);
ALTER TABLE credit_topups DROP CONSTRAINT credit_topups_one_owner;
ALTER TABLE credit_topups ADD CONSTRAINT credit_topups_one_owner CHECK (num_nonnulls(store_id, pilot_id, brand_id) = 1);

-- ---------------------------------------------------------------- ads
CREATE TABLE ad_campaigns (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name             TEXT NOT NULL CHECK (length(name) BETWEEN 2 AND 60),
    advertiser_kind  TEXT NOT NULL CHECK (advertiser_kind IN ('brand','store')),
    brand_id         BIGINT REFERENCES brands(id),
    store_id         UUID REFERENCES stores(id),
    product          TEXT NOT NULL CHECK (product IN ('sponsored_product','sponsored_hero','keyword','store_boost','basket_suggestion')),
    billing          TEXT NOT NULL CHECK (billing IN ('cpc','cpm','daily')),
    bid_paise        BIGINT NOT NULL CHECK (bid_paise > 0),          -- per click, per 1000 views, or per day
    budget_paise     BIGINT NOT NULL DEFAULT 0 CHECK (budget_paise >= 0),   -- 0 = no overall cap
    daily_cap_paise  BIGINT NOT NULL DEFAULT 0 CHECK (daily_cap_paise >= 0),
    spent_paise      BIGINT NOT NULL DEFAULT 0 CHECK (spent_paise >= 0),
    unbilled_views   INT NOT NULL DEFAULT 0 CHECK (unbilled_views >= 0),    -- CPM: views not yet charged
    -- targeting: empty = everywhere
    city_ids         BIGINT[] NOT NULL DEFAULT '{}',
    service_keys     TEXT[] NOT NULL DEFAULT '{}',
    category_ids     BIGINT[] NOT NULL DEFAULT '{}',
    tag_slugs        TEXT[] NOT NULL DEFAULT '{}',
    keywords         TEXT[] NOT NULL DEFAULT '{}',
    starts_at        TIMESTAMPTZ NOT NULL,
    ends_at          TIMESTAMPTZ NOT NULL,
    status           TEXT NOT NULL DEFAULT 'proposed'
                     CHECK (status IN ('draft','proposed','approved','rejected','paused','exhausted','ended')),
    status_note      TEXT NOT NULL DEFAULT '' CHECK (length(status_note) <= 300),
    created_by       TEXT NOT NULL,
    decided_by       TEXT NOT NULL DEFAULT '',
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (ends_at > starts_at),
    CHECK ((advertiser_kind = 'brand') = (brand_id IS NOT NULL)),
    CHECK ((advertiser_kind = 'store') = (store_id IS NOT NULL)),
    CHECK (product <> 'store_boost' OR (advertiser_kind = 'store' AND billing = 'daily')),
    CHECK (product <> 'keyword' OR (billing = 'daily' AND cardinality(keywords) > 0)),
    CHECK (product NOT IN ('sponsored_product','basket_suggestion') OR billing = 'cpc'),
    CHECK (product <> 'sponsored_hero' OR billing IN ('cpm','daily'))
);
CREATE INDEX ad_campaigns_live_idx ON ad_campaigns (product, status, ends_at);

CREATE TABLE ad_creatives (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    campaign_id UUID NOT NULL REFERENCES ad_campaigns(id),
    kind        TEXT NOT NULL CHECK (kind IN ('product','hero','section','store')),
    product_id  UUID REFERENCES products(id),
    hero_id     UUID REFERENCES heroes(id),
    section_id  UUID REFERENCES page_sections(id),
    status      TEXT NOT NULL DEFAULT 'proposed' CHECK (status IN ('proposed','approved','rejected')),
    status_note TEXT NOT NULL DEFAULT '' CHECK (length(status_note) <= 300),
    decided_by  TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((kind = 'product') = (product_id IS NOT NULL)),
    CHECK ((kind = 'hero') = (hero_id IS NOT NULL)),
    CHECK ((kind = 'section') = (section_id IS NOT NULL))
);
CREATE INDEX ad_creatives_campaign_idx ON ad_creatives (campaign_id);

-- Impressions and clicks: append-only, de-duplicated per device, slot and hour, no personal data
-- (the device id is hashed with a server key before it is stored).
CREATE TABLE ad_events (
    id          BIGSERIAL PRIMARY KEY,
    campaign_id UUID NOT NULL REFERENCES ad_campaigns(id),
    creative_id UUID NOT NULL REFERENCES ad_creatives(id),
    kind        TEXT NOT NULL CHECK (kind IN ('impression','click')),
    slot        TEXT NOT NULL CHECK (length(slot) <= 60),
    device_hash TEXT NOT NULL CHECK (length(device_hash) <= 64),
    price_paise BIGINT NOT NULL DEFAULT 0 CHECK (price_paise >= 0),   -- CPC: the cleared second price
    hour        TIMESTAMPTZ NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (creative_id, kind, slot, device_hash, hour)
);
CREATE INDEX ad_events_campaign_idx ON ad_events (campaign_id, created_at);

CREATE FUNCTION refuse_ad_event_change() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'ad events are append-only' USING ERRCODE = 'insufficient_privilege';
END $$ LANGUAGE plpgsql;
CREATE TRIGGER ad_events_append_only BEFORE UPDATE OR DELETE ON ad_events FOR EACH ROW EXECUTE FUNCTION refuse_ad_event_change();

-- Every charge is a ledger transaction (txn_id); one charge per click, per 1000 views or per day.
CREATE TABLE ad_charges (
    id           BIGSERIAL PRIMARY KEY,
    campaign_id  UUID NOT NULL REFERENCES ad_campaigns(id),
    reason       TEXT NOT NULL CHECK (reason IN ('click','views','day')),
    ref          TEXT NOT NULL,                     -- event id, view batch, or the day
    amount_paise BIGINT NOT NULL CHECK (amount_paise > 0),
    gst_paise    BIGINT NOT NULL DEFAULT 0 CHECK (gst_paise >= 0),
    txn_id       TEXT NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (campaign_id, reason, ref)
);

CREATE TABLE ad_spend_daily (
    campaign_id UUID NOT NULL REFERENCES ad_campaigns(id),
    day         DATE NOT NULL,
    spent_paise BIGINT NOT NULL DEFAULT 0 CHECK (spent_paise >= 0),
    PRIMARY KEY (campaign_id, day)
);

-- ---------------------------------------------------------------- measurement
-- Daily counts per hero, section, promotion, campaign or ad. No personal data.
CREATE TABLE merch_stats_daily (
    entity_kind    TEXT NOT NULL CHECK (entity_kind IN ('hero','section','promotion','campaign','ad','tag')),
    entity_id      TEXT NOT NULL CHECK (length(entity_id) <= 64),
    day            DATE NOT NULL,
    views          INT NOT NULL DEFAULT 0 CHECK (views >= 0),
    clicks         INT NOT NULL DEFAULT 0 CHECK (clicks >= 0),
    adds           INT NOT NULL DEFAULT 0 CHECK (adds >= 0),
    orders         INT NOT NULL DEFAULT 0 CHECK (orders >= 0),
    revenue_paise  BIGINT NOT NULL DEFAULT 0 CHECK (revenue_paise >= 0),
    PRIMARY KEY (entity_kind, entity_id, day)
);

-- Clicks kept for attribution only (hashed device, never a person), deleted after the window.
CREATE TABLE merch_clicks (
    id          BIGSERIAL PRIMARY KEY,
    device_hash TEXT NOT NULL CHECK (length(device_hash) <= 64),
    entity_kind TEXT NOT NULL CHECK (entity_kind IN ('hero','section','ad')),
    entity_id   TEXT NOT NULL CHECK (length(entity_id) <= 64),
    clicked_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX merch_clicks_device_idx ON merch_clicks (device_hash, clicked_at DESC);

CREATE TABLE merch_conversions (
    order_id      UUID NOT NULL REFERENCES orders(id),
    entity_kind   TEXT NOT NULL,
    entity_id     TEXT NOT NULL,
    revenue_paise BIGINT NOT NULL CHECK (revenue_paise >= 0),
    reversed_at   TIMESTAMPTZ,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (order_id, entity_kind, entity_id)
);

-- ---------------------------------------------------------------- move the old tables across
-- Festivals become campaigns of kind 'festival' (whole days in India time).
CREATE TEMP TABLE festival_map ON COMMIT DROP AS
SELECT f.id AS festival_id, gen_random_uuid() AS campaign_id, f.* FROM festivals f;

INSERT INTO campaigns (id, name, slug, kind, greeting_en, greeting_hi, greeting_mr, starts_at, ends_at, status, created_by)
SELECT campaign_id, name,
       trim(both '-' FROM left(regexp_replace(lower(name), '[^a-z0-9]+', '-', 'g'), 45)) || '-' || festival_id,
       'festival', greeting_en, greeting_hi, greeting_mr,
       starts_on::timestamp AT TIME ZONE 'Asia/Kolkata', (ends_on + 1)::timestamp AT TIME ZONE 'Asia/Kolkata',
       CASE WHEN is_active THEN 'approved' ELSE 'paused' END, CASE WHEN created_by = '' THEN 'migration' ELSE created_by END
FROM festival_map;

-- Store offers become store-funded promotions.
INSERT INTO promotions (id, title_en, kind, value_bp, value_paise, store_ids, product_ids, created_by_scope, funder_store_bp,
                        campaign_id, starts_at, ends_at, status, status_note, created_by, decided_by, created_at)
SELECT so.id, left(so.title, 60), so.kind, so.value_bp, so.value_paise, ARRAY[so.store_id], so.product_ids, 'store', 10000,
       fm.campaign_id, so.starts_at, so.ends_at,
       CASE so.status WHEN 'pending' THEN 'proposed' WHEN 'stopped' THEN 'ended' ELSE so.status END,
       left(so.status_note, 300), so.created_by, so.reviewed_by, so.created_at
FROM store_offers so LEFT JOIN festival_map fm ON fm.festival_id = so.festival_id;

-- Platform banners become image heroes on home or their service tab (their link kept as a route).
INSERT INTO heroes (id, scope, service_key, layout, headline_en, headline_hi, headline_mr, media_id, target_kind, target_ref,
                    audience, city_ids, starts_at, ends_at, sort_order, status, created_by, created_at)
SELECT b.id, CASE WHEN b.service_key IS NULL THEN 'home' ELSE 'service' END, b.service_key, 'image',
       left(b.title_en, 60), left(b.title_hi, 60), left(b.title_mr, 60), b.media_id, 'route', b.link,
       b.audience, b.city_ids, b.starts_at, b.ends_at, b.sort_order,
       CASE WHEN b.is_active THEN 'approved' ELSE 'paused' END, CASE WHEN b.created_by = '' THEN 'migration' ELSE b.created_by END, b.created_at
FROM banners b;

-- Store covers become heroes in the store's own carousel, pointing at the store.
INSERT INTO heroes (id, scope, store_id, layout, headline_en, media_id, target_kind, target_ref, status, status_note,
                    created_by, decided_by, created_at)
SELECT h.id, 'store', h.store_id, 'image', coalesce(nullif(left(h.headline, 60), ''), left(st.name, 60)), h.media_id, 'store', h.store_id::text,
       CASE h.status WHEN 'replaced' THEN 'ended' ELSE h.status END, h.note, 'store:' || h.store_id, h.decided_by, h.created_at
FROM store_heroes h JOIN stores st ON st.id = h.store_id;

DROP TABLE store_offers;
DROP TABLE festivals;
DROP TABLE banners;
DROP TABLE store_heroes;
