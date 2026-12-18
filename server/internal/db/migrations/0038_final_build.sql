-- HyperLocall — 0038 Final build (docs/build/BUILD.md → Go, G1–G14).

-- G1 Store terms: the store's own token fee bands; pickup switch. Pilot terms: own distance fee.
ALTER TABLE stores ADD COLUMN IF NOT EXISTS fee_slabs JSONB;
ALTER TABLE stores ADD COLUMN IF NOT EXISTS pickup_on BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE pilots ADD COLUMN IF NOT EXISTS token_fee JSONB;

-- G9 Pickup and added items.
ALTER TABLE orders ADD COLUMN IF NOT EXISTS fulfilment TEXT NOT NULL DEFAULT 'delivery' CHECK (fulfilment IN ('delivery','pickup'));
ALTER TABLE orders ADD COLUMN IF NOT EXISTS items_added_at TIMESTAMPTZ;
ALTER TABLE orders ADD COLUMN IF NOT EXISTS society_cart_id UUID;

-- G11 Pilot choices.
ALTER TABLE pilots ADD COLUMN IF NOT EXISTS home_lat DOUBLE PRECISION;
ALTER TABLE pilots ADD COLUMN IF NOT EXISTS home_lng DOUBLE PRECISION;
ALTER TABLE pilots ADD COLUMN IF NOT EXISTS heading_home BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE pilots ADD COLUMN IF NOT EXISTS day_only BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE pilots ADD COLUMN IF NOT EXISTS shop_to_home_only BOOLEAN NOT NULL DEFAULT FALSE;

-- G3 Saved lists.
CREATE TABLE saved_lists (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name             TEXT NOT NULL CHECK (length(name) BETWEEN 2 AND 80),
    owner            TEXT NOT NULL CHECK (owner IN ('admin','store')),
    store_id         UUID REFERENCES stores(id) ON DELETE CASCADE,
    mode             TEXT NOT NULL CHECK (mode IN ('visual','sql')),
    spec             JSONB NOT NULL DEFAULT '{}',
    sql              TEXT NOT NULL DEFAULT '' CHECK (length(sql) <= 8000),
    refresh_minutes  INT NOT NULL DEFAULT 30 CHECK (refresh_minutes BETWEEN 5 AND 10080),
    last_run_at      TIMESTAMPTZ,
    last_count       INT NOT NULL DEFAULT 0,
    last_error       TEXT NOT NULL DEFAULT '' CHECK (length(last_error) <= 500),
    status           TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active','paused')),
    created_by       TEXT NOT NULL DEFAULT '',
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((owner = 'store') = (store_id IS NOT NULL)),
    CHECK (owner = 'admin' OR mode = 'visual')
);
CREATE INDEX saved_lists_store ON saved_lists (store_id) WHERE store_id IS NOT NULL;
CREATE TABLE saved_list_items (
    list_id    UUID NOT NULL REFERENCES saved_lists(id) ON DELETE CASCADE,
    product_id UUID NOT NULL REFERENCES products(id) ON DELETE CASCADE,
    offer_id   UUID REFERENCES offers(id) ON DELETE CASCADE,
    rank       INT NOT NULL,
    PRIMARY KEY (list_id, rank)
);
CREATE INDEX saved_list_items_product ON saved_list_items (product_id);

-- The read-only query schema. It never holds people, phones, addresses, payments, prescriptions or tokens.
CREATE SCHEMA IF NOT EXISTS q;
CREATE OR REPLACE VIEW q.products AS
    SELECT id, category_id, brand_id, name, unit_label, specs, status, created_at FROM public.products WHERE status = 'approved';
CREATE OR REPLACE VIEW q.offers AS
    SELECT o.id, o.store_id, o.product_id, o.price_paise, o.mrp_paise, o.is_active,
           coalesce(sk.on_hand - sk.held, 0) AS stock, o.created_at
    FROM public.offers o LEFT JOIN public.stock sk ON sk.offer_id = o.id;
CREATE OR REPLACE VIEW q.listing AS
    SELECT offer_id, product_id, store_id, category_id, brand_id, service_key, effective_price_paise, mrp_paise, discount_bp,
           in_stock, free_units, first_listed_at, sold_14d, rating_x100 FROM public.listing_facts;
CREATE OR REPLACE VIEW q.categories AS SELECT id, service_key, parent_id, key, name_en, is_active FROM public.categories;
CREATE OR REPLACE VIEW q.brands AS SELECT id, name FROM public.brands;
CREATE OR REPLACE VIEW q.tags AS SELECT slug, kind, is_active FROM public.tags;
CREATE OR REPLACE VIEW q.product_tags AS SELECT product_id, tag_slug FROM public.product_tags;
CREATE OR REPLACE VIEW q.stores AS
    SELECT s.id, s.name, s.zone_id, s.city_id, s.rating_avg_x100 AS rating_x100,
           (SELECT min(c.service_key) FROM public.offers o JOIN public.products p ON p.id = o.product_id JOIN public.categories c ON c.id = p.category_id
            WHERE o.store_id = s.id) AS service
    FROM public.stores s;
CREATE OR REPLACE VIEW q.product_stats_daily AS SELECT day, zone_id, product_id, seen, clicks, adds, orders FROM public.product_stats_daily;
CREATE OR REPLACE VIEW q.zones AS SELECT id, city_id, name FROM public.zones;

DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'hl_query') THEN
        CREATE ROLE hl_query NOLOGIN;
    END IF;
    GRANT USAGE ON SCHEMA q TO hl_query;
    GRANT SELECT ON ALL TABLES IN SCHEMA q TO hl_query;
    EXECUTE format('GRANT hl_query TO %I', current_user);
EXCEPTION WHEN insufficient_privilege THEN
    RAISE NOTICE 'hl_query role not created (no CREATEROLE): SQL mode stays off';
END $$;

-- G4 Discounts by price range and saved list.
ALTER TABLE promotions ADD COLUMN IF NOT EXISTS min_price_paise BIGINT NOT NULL DEFAULT 0 CHECK (min_price_paise >= 0);
ALTER TABLE promotions ADD COLUMN IF NOT EXISTS max_price_paise BIGINT NOT NULL DEFAULT 0 CHECK (max_price_paise >= 0);
ALTER TABLE promotions ADD COLUMN IF NOT EXISTS saved_list_ids UUID[] NOT NULL DEFAULT '{}';

-- G7 Scheduled publish, templates, calendar. G13 partner and pilot pages.
ALTER TABLE studio_docs ADD COLUMN IF NOT EXISTS live_from TIMESTAMPTZ;
ALTER TABLE studio_docs ADD COLUMN IF NOT EXISTS live_until TIMESTAMPTZ;
ALTER TABLE studio_docs ADD COLUMN IF NOT EXISTS replaced_id UUID;
ALTER TABLE studio_docs DROP CONSTRAINT IF EXISTS studio_docs_page_check;
ALTER TABLE studio_docs ADD CONSTRAINT studio_docs_page_check CHECK (page IN ('shell','home','service','campaign','verticals','categories',
    'category','search','product','store','brand','tag','checkout','activity','booking','account','login','welcome',
    'partner_home','partner_login','pilot_home','pilot_login'));
CREATE INDEX IF NOT EXISTS studio_docs_live_from ON studio_docs (live_from) WHERE live_from IS NOT NULL;
CREATE INDEX IF NOT EXISTS studio_docs_live_until ON studio_docs (live_until) WHERE live_until IS NOT NULL AND status = 'live';

CREATE TABLE studio_templates (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name        TEXT NOT NULL CHECK (length(name) BETWEEN 2 AND 80),
    page        TEXT NOT NULL CHECK (length(page) BETWEEN 2 AND 20),
    doc         JSONB NOT NULL,
    preview_url TEXT NOT NULL DEFAULT '' CHECK (length(preview_url) <= 500),
    created_by  TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE campaign_calendar (
    id        UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    city_id   BIGINT REFERENCES cities(id),
    name      TEXT NOT NULL CHECK (length(name) BETWEEN 2 AND 80),
    date_from DATE NOT NULL,
    date_to   DATE NOT NULL,
    notes     TEXT NOT NULL DEFAULT '' CHECK (length(notes) <= 500),
    CHECK (date_to >= date_from)
);
CREATE INDEX campaign_calendar_dates ON campaign_calendar (date_from);
INSERT INTO campaign_calendar (name, date_from, date_to, notes) VALUES
    ('Republic Day', '2026-01-26', '2026-01-26', 'National'),
    ('Maha Shivratri', '2026-02-15', '2026-02-15', 'National'),
    ('Holi', '2026-03-03', '2026-03-04', 'National: colours, sweets, thandai'),
    ('Eid al-Fitr', '2026-03-20', '2026-03-21', 'National'),
    ('Ram Navami', '2026-03-26', '2026-03-26', 'National'),
    ('Independence Day', '2026-08-15', '2026-08-15', 'National'),
    ('Raksha Bandhan', '2026-08-28', '2026-08-28', 'National: rakhi, sweets, gifts'),
    ('Janmashtami', '2026-09-04', '2026-09-04', 'National'),
    ('Ganesh Chaturthi', '2026-09-14', '2026-09-24', 'National; biggest in Pune and Mumbai'),
    ('Navratri', '2026-10-11', '2026-10-19', 'National: garba, fasting foods'),
    ('Dussehra', '2026-10-20', '2026-10-20', 'National'),
    ('Diwali', '2026-11-06', '2026-11-10', 'National: dhanteras to bhai dooj'),
    ('Christmas', '2026-12-25', '2026-12-25', 'National'),
    ('New Year', '2026-12-31', '2027-01-01', 'National'),
    ('Makar Sankranti', '2027-01-14', '2027-01-14', 'National: til-gul, kites'),
    ('Republic Day', '2027-01-26', '2027-01-26', 'National'),
    ('Holi', '2027-03-22', '2027-03-23', 'National'),
    ('Eid al-Fitr', '2027-03-10', '2027-03-11', 'National'),
    ('Independence Day', '2027-08-15', '2027-08-15', 'National'),
    ('Raksha Bandhan', '2027-08-17', '2027-08-17', 'National'),
    ('Ganesh Chaturthi', '2027-09-04', '2027-09-14', 'National; biggest in Pune and Mumbai'),
    ('Navratri', '2027-09-30', '2027-10-08', 'National'),
    ('Diwali', '2027-10-27', '2027-10-31', 'National'),
    ('Christmas', '2027-12-25', '2027-12-25', 'National');
INSERT INTO campaign_calendar (city_id, name, date_from, date_to, notes)
SELECT c.id, v.name, v.f::date, v.t::date, v.notes FROM cities c
JOIN (VALUES
    ('indore', 'Rangpanchami gair', '2026-03-08', '2026-03-08', 'Indore local'),
    ('indore', 'Ahilyabai Holkar Jayanti', '2026-05-31', '2026-05-31', 'Indore local'),
    ('indore', 'Rangpanchami gair', '2027-03-27', '2027-03-27', 'Indore local'),
    ('pune', 'Gudi Padwa', '2026-03-19', '2026-03-19', 'Maharashtra new year'),
    ('pune', 'Palkhi (Wari) in Pune', '2026-06-20', '2026-06-22', 'Pune local'),
    ('pune', 'Gudi Padwa', '2027-04-07', '2027-04-07', 'Maharashtra new year'),
    ('mumbai', 'Gudi Padwa', '2026-03-19', '2026-03-19', 'Maharashtra new year'),
    ('mumbai', 'Maharashtra Day', '2026-05-01', '2026-05-01', 'Mumbai local'),
    ('mumbai', 'Gudi Padwa', '2027-04-07', '2027-04-07', 'Maharashtra new year')
) AS v(city, name, f, t, notes) ON lower(c.name) = v.city;

-- G8 Festival shelves and store opt-in.
ALTER TABLE campaigns ADD COLUMN IF NOT EXISTS shelves JSONB NOT NULL DEFAULT '[]';

-- G9 Society orders.
CREATE TABLE society_carts (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    code       TEXT NOT NULL UNIQUE CHECK (code ~ '^[A-Z0-9]{6}$'),
    store_id   UUID NOT NULL REFERENCES stores(id),
    address_id UUID NOT NULL,
    owner_id   UUID NOT NULL REFERENCES users(id),
    closes_at  TIMESTAMPTZ NOT NULL,
    status     TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open','closed','placed','cancelled')),
    trip_note  TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX society_carts_due ON society_carts (closes_at) WHERE status = 'open';
CREATE TABLE society_cart_lines (
    cart_id   UUID NOT NULL REFERENCES society_carts(id) ON DELETE CASCADE,
    user_id   UUID NOT NULL REFERENCES users(id),
    offer_id  UUID NOT NULL REFERENCES offers(id),
    qty       INT NOT NULL CHECK (qty BETWEEN 1 AND 50),
    order_id  UUID REFERENCES orders(id),
    added_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (cart_id, user_id, offer_id)
);

-- G10 Stock confirm.
ALTER TABLE offers ADD COLUMN IF NOT EXISTS confirmed_at TIMESTAMPTZ;
ALTER TABLE offers ADD COLUMN IF NOT EXISTS hidden_unconfirmed BOOLEAN NOT NULL DEFAULT FALSE;

-- G13 Search words (what people type → what they mean, per language).
CREATE TABLE search_words (
    word  TEXT PRIMARY KEY CHECK (word = lower(word) AND length(word) BETWEEN 2 AND 40),
    means TEXT[] NOT NULL CHECK (cardinality(means) BETWEEN 1 AND 8),
    lang  TEXT NOT NULL DEFAULT 'hi' CHECK (lang IN ('hi','mr','en','hinglish'))
);

-- G14 Own update server.
CREATE TABLE app_updates (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    app             TEXT NOT NULL CHECK (app IN ('customer','partner','pilot')),
    platform        TEXT NOT NULL CHECK (platform IN ('android','ios')),
    runtime_version TEXT NOT NULL CHECK (length(runtime_version) BETWEEN 1 AND 60),
    channel         TEXT NOT NULL DEFAULT 'production' CHECK (length(channel) BETWEEN 1 AND 40),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    manifest        JSONB NOT NULL,
    rollout_pct     INT NOT NULL DEFAULT 10 CHECK (rollout_pct BETWEEN 0 AND 100),
    status          TEXT NOT NULL DEFAULT 'live' CHECK (status IN ('live','paused','rolled_back')),
    message         TEXT NOT NULL DEFAULT '' CHECK (length(message) <= 300),
    created_by      TEXT NOT NULL DEFAULT ''
);
CREATE INDEX app_updates_lookup ON app_updates (app, platform, runtime_version, channel, created_at DESC);
CREATE TABLE app_update_assets (
    update_id    UUID NOT NULL REFERENCES app_updates(id) ON DELETE CASCADE,
    key          TEXT NOT NULL,
    hash         TEXT NOT NULL,
    content_type TEXT NOT NULL,
    file_ext     TEXT NOT NULL DEFAULT '',
    storage_key  TEXT NOT NULL,
    is_launch    BOOLEAN NOT NULL DEFAULT FALSE,
    PRIMARY KEY (update_id, key)
);
CREATE TABLE app_update_blobs (
    key  TEXT PRIMARY KEY,
    body BYTEA NOT NULL
);

-- G11: up to two people a user shares an SOS with (their own contacts; never sent to signals).
ALTER TABLE users ADD COLUMN IF NOT EXISTS safety_contacts JSONB NOT NULL DEFAULT '[]';
