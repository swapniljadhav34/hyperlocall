-- HyperLocall — 0005 catalogue and stock: brands, master products (GTIN, HSN/SAC, specs, variants),
-- store offers (price, MRP, open-box grades, per-order limits), stock with holds, serial/IMEI units,
-- batches with expiry, purchase orders, goods received, stock counts, a stock movement history, POS
-- sales that share stock with online orders, and search words (typo and Hinglish help).

CREATE TABLE brands (
    id          BIGSERIAL PRIMARY KEY,
    name        TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    is_verified BOOLEAN NOT NULL DEFAULT FALSE,   -- licensed brand images may be shared by all sellers
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX brands_name_uniq ON brands (lower(name));

-- The master catalogue: one row per real product, shared by every seller.
CREATE TABLE products (
    id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    category_id        BIGINT NOT NULL REFERENCES categories(id),
    brand_id           BIGINT REFERENCES brands(id),
    gtin               TEXT CHECK (gtin IS NULL OR gtin ~ '^[0-9]{8}$|^[0-9]{12,14}$'),
    name               TEXT NOT NULL CHECK (length(name) BETWEEN 2 AND 160),
    unit_label         TEXT NOT NULL DEFAULT '' CHECK (length(unit_label) <= 40),   -- "1 kg", "500 ml", "Pack of 6"
    weight_g           INT CHECK (weight_g IS NULL OR weight_g BETWEEN 1 AND 2000000),   -- for vehicle capacity
    hsn_sac            TEXT NOT NULL DEFAULT '' CHECK (hsn_sac = '' OR hsn_sac ~ '^[0-9]{4,8}$'),
    gst_rate_bp        INT CHECK (gst_rate_bp IS NULL OR gst_rate_bp BETWEEN 0 AND 4000),   -- (CA)
    country_of_origin  TEXT NOT NULL DEFAULT '' CHECK (length(country_of_origin) <= 60),
    description        TEXT NOT NULL DEFAULT '' CHECK (length(description) <= 3000),
    spec_template      TEXT NOT NULL DEFAULT '',
    specs              JSONB NOT NULL DEFAULT '{}',
    style_group        TEXT NOT NULL DEFAULT '' CHECK (length(style_group) <= 60),     -- variants share one
    variant            JSONB NOT NULL DEFAULT '{}',                                     -- {"size":"M","colour":"Blue"}
    image_ids          TEXT[] NOT NULL DEFAULT '{}',                                    -- media assets (step 11)
    is_high_value      BOOLEAN NOT NULL DEFAULT FALSE,                                  -- admin only (5.17)
    status             TEXT NOT NULL DEFAULT 'proposed' CHECK (status IN ('proposed','approved','rejected','retired')),
    status_note        TEXT NOT NULL DEFAULT '',
    proposed_by_store  UUID REFERENCES stores(id),
    created_by         TEXT NOT NULL DEFAULT '',
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX products_gtin_uniq ON products (gtin) WHERE gtin IS NOT NULL AND status <> 'retired';
CREATE INDEX products_category_idx ON products (category_id) WHERE status = 'approved';
CREATE INDEX products_name_trgm ON products USING GIN (lower(name) gin_trgm_ops);
CREATE INDEX products_style_idx ON products (style_group) WHERE style_group <> '';

-- A store's offer on a product. Open-box units are separate offers (one per grade).
CREATE TABLE offers (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    store_id          UUID NOT NULL REFERENCES stores(id),
    product_id        UUID NOT NULL REFERENCES products(id),
    sku               TEXT NOT NULL DEFAULT '' CHECK (length(sku) <= 60),
    condition         TEXT NOT NULL DEFAULT 'new' CHECK (condition IN ('new','open_box')),
    grade             TEXT NOT NULL DEFAULT '' CHECK (grade IN ('','A','B','C')),
    battery_health    INT CHECK (battery_health IS NULL OR battery_health BETWEEN 1 AND 100),
    price_paise       BIGINT NOT NULL CHECK (price_paise > 0),
    mrp_paise         BIGINT NOT NULL CHECK (mrp_paise >= price_paise),
    max_per_order     INT NOT NULL DEFAULT 10 CHECK (max_per_order BETWEEN 1 AND 999),
    max_coin_bp       INT NOT NULL DEFAULT 0 CHECK (max_coin_bp BETWEEN 0 AND 10000),   -- store's coin cap (step 6)
    serial_tracked    BOOLEAN NOT NULL DEFAULT FALSE,                                    -- IMEI or serial per unit
    low_stock_at      INT NOT NULL DEFAULT 3 CHECK (low_stock_at BETWEEN 0 AND 100000),
    is_active         BOOLEAN NOT NULL DEFAULT TRUE,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((condition = 'new' AND grade = '') OR (condition = 'open_box' AND grade <> '')),
    UNIQUE (store_id, product_id, condition, grade)
);
CREATE INDEX offers_product_idx ON offers (product_id) WHERE is_active;
CREATE INDEX offers_store_idx ON offers (store_id);

-- Stock per offer. held = reserved by baskets at checkout and not yet sold (released on timeout).
CREATE TABLE stock (
    offer_id    UUID PRIMARY KEY REFERENCES offers(id),
    on_hand     INT NOT NULL DEFAULT 0 CHECK (on_hand >= 0),
    held        INT NOT NULL DEFAULT 0 CHECK (held >= 0),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (held <= on_hand)
);

CREATE TABLE stock_holds (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    offer_id    UUID NOT NULL REFERENCES offers(id),
    qty         INT NOT NULL CHECK (qty > 0),
    reference   TEXT NOT NULL CHECK (length(reference) BETWEEN 1 AND 100),   -- the checkout or order holding it
    expires_at  TIMESTAMPTZ NOT NULL,
    status      TEXT NOT NULL DEFAULT 'held' CHECK (status IN ('held','released','sold')),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX stock_holds_expiry_idx ON stock_holds (expires_at) WHERE status = 'held';
CREATE INDEX stock_holds_reference_idx ON stock_holds (reference);

-- Units with an IMEI or serial number (electronics, open-box).
CREATE TABLE offer_units (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    offer_id    UUID NOT NULL REFERENCES offers(id),
    serial      TEXT NOT NULL CHECK (serial ~ '^[A-Za-z0-9\-]{4,40}$'),
    imei        TEXT NOT NULL DEFAULT '' CHECK (imei = '' OR imei ~ '^[0-9]{15}$'),
    status      TEXT NOT NULL DEFAULT 'in_stock' CHECK (status IN ('in_stock','held','sold','returned','written_off')),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (offer_id, serial)
);
CREATE UNIQUE INDEX offer_units_imei_uniq ON offer_units (imei) WHERE imei <> '' AND status IN ('in_stock','held');

-- Batches with an expiry date; the first to expire is sold first.
CREATE TABLE batches (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    offer_id      UUID NOT NULL REFERENCES offers(id),
    batch_code    TEXT NOT NULL DEFAULT '' CHECK (length(batch_code) <= 40),
    expires_on    DATE,
    qty_left      INT NOT NULL CHECK (qty_left >= 0),
    received_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX batches_fefo_idx ON batches (offer_id, expires_on NULLS LAST, received_at) WHERE qty_left > 0;

-- Every change to stock, append-only, so the count can always be explained.
CREATE TABLE stock_movements (
    id          BIGSERIAL PRIMARY KEY,
    offer_id    UUID NOT NULL REFERENCES offers(id),
    delta       INT NOT NULL CHECK (delta <> 0),
    reason      TEXT NOT NULL CHECK (reason IN ('goods_received','sale_online','sale_pos','return','count_adjust','wastage','expired','manual')),
    reference   TEXT NOT NULL DEFAULT '',
    batch_id    UUID REFERENCES batches(id),
    actor       TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX stock_movements_offer_idx ON stock_movements (offer_id, id DESC);
CREATE TRIGGER stock_movements_append_only BEFORE UPDATE OR DELETE ON stock_movements
    FOR EACH ROW EXECUTE FUNCTION refuse_history_change();

-- Purchase orders to suppliers (the AI suggests them in step 12; nothing is bought automatically).
CREATE TABLE purchase_orders (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    store_id      UUID NOT NULL REFERENCES stores(id),
    supplier      TEXT NOT NULL CHECK (length(supplier) BETWEEN 1 AND 120),
    status        TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','sent','received','cancelled')),
    suggested     BOOLEAN NOT NULL DEFAULT FALSE,
    note          TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 500),
    created_by    TEXT NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE po_lines (
    id          BIGSERIAL PRIMARY KEY,
    po_id       UUID NOT NULL REFERENCES purchase_orders(id),
    offer_id    UUID NOT NULL REFERENCES offers(id),
    qty         INT NOT NULL CHECK (qty BETWEEN 1 AND 1000000),
    cost_paise  BIGINT NOT NULL DEFAULT 0 CHECK (cost_paise >= 0)
);

-- Goods received (GRN), with any shortage against the purchase order.
CREATE TABLE grns (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    store_id     UUID NOT NULL REFERENCES stores(id),
    po_id        UUID REFERENCES purchase_orders(id),
    received_by  TEXT NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE grn_lines (
    id              BIGSERIAL PRIMARY KEY,
    grn_id          UUID NOT NULL REFERENCES grns(id),
    offer_id        UUID NOT NULL REFERENCES offers(id),
    qty_expected    INT NOT NULL DEFAULT 0 CHECK (qty_expected >= 0),
    qty_received    INT NOT NULL CHECK (qty_received >= 0),
    batch_code      TEXT NOT NULL DEFAULT '',
    expires_on      DATE,
    cost_paise      BIGINT NOT NULL DEFAULT 0 CHECK (cost_paise >= 0),
    shortage_status TEXT NOT NULL DEFAULT 'none' CHECK (shortage_status IN ('none','open','resolved'))
);

-- Stock counts: the counted number replaces the system number, and the difference is recorded.
CREATE TABLE stock_counts (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    store_id    UUID NOT NULL REFERENCES stores(id),
    status      TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open','closed')),
    created_by  TEXT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    closed_at   TIMESTAMPTZ
);
CREATE TABLE stock_count_lines (
    count_id    UUID NOT NULL REFERENCES stock_counts(id),
    offer_id    UUID NOT NULL REFERENCES offers(id),
    counted     INT NOT NULL CHECK (counted >= 0),
    system_qty  INT NOT NULL,
    PRIMARY KEY (count_id, offer_id)
);

-- Walk-in sales at the counter. client_sale_id makes an offline sale count once however many times
-- the phone sends it.
CREATE TABLE pos_sales (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    store_id        UUID NOT NULL REFERENCES stores(id),
    client_sale_id  TEXT NOT NULL CHECK (client_sale_id ~ '^[A-Za-z0-9_-]{8,64}$'),
    staff_user_id   UUID NOT NULL REFERENCES users(id),
    subtotal_paise  BIGINT NOT NULL CHECK (subtotal_paise >= 0),
    discount_paise  BIGINT NOT NULL DEFAULT 0 CHECK (discount_paise >= 0),
    total_paise     BIGINT NOT NULL CHECK (total_paise >= 0),
    payment_method  TEXT NOT NULL CHECK (payment_method IN ('cash','upi','card')),
    sold_at         TIMESTAMPTZ NOT NULL,            -- when the sale happened (may be before it synced)
    synced_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    was_offline     BOOLEAN NOT NULL DEFAULT FALSE,
    CHECK (total_paise = subtotal_paise - discount_paise),
    UNIQUE (store_id, client_sale_id)
);
CREATE TABLE pos_sale_lines (
    sale_id      UUID NOT NULL REFERENCES pos_sales(id),
    offer_id     UUID NOT NULL REFERENCES offers(id),
    qty          INT NOT NULL CHECK (qty BETWEEN 1 AND 10000),
    unit_paise   BIGINT NOT NULL CHECK (unit_paise > 0),
    line_paise   BIGINT NOT NULL CHECK (line_paise = qty * unit_paise),
    PRIMARY KEY (sale_id, offer_id)
);
CREATE TRIGGER pos_sales_append_only BEFORE UPDATE OR DELETE ON pos_sales
    FOR EACH ROW EXECUTE FUNCTION refuse_history_change();
CREATE TRIGGER pos_sale_lines_append_only BEFORE UPDATE OR DELETE ON pos_sale_lines
    FOR EACH ROW EXECUTE FUNCTION refuse_history_change();

-- Search help: what people type (Hinglish, common misspellings) and what they mean.
CREATE TABLE search_synonyms (
    term   TEXT PRIMARY KEY CHECK (term = lower(term) AND length(term) BETWEEN 2 AND 40),
    means  TEXT NOT NULL CHECK (length(means) BETWEEN 2 AND 60)
);
INSERT INTO search_synonyms (term, means) VALUES
    ('doodh','milk'), ('dudh','milk'), ('aata','atta'), ('ata','atta'), ('chawal','rice'), ('chaval','rice'),
    ('dal','lentils'), ('daal','lentils'), ('cheeni','sugar'), ('chini','sugar'), ('namak','salt'), ('tel','oil'),
    ('anda','egg'), ('ande','eggs'), ('pyaz','onion'), ('pyaaz','onion'), ('kanda','onion'), ('aloo','potato'),
    ('batata','potato'), ('tamatar','tomato'), ('sabzi','vegetables'), ('sabji','vegetables'), ('phal','fruits'),
    ('kela','banana'), ('seb','apple'), ('dahi','curd'), ('paneer','cottage cheese'), ('makhan','butter'),
    ('chai','tea'), ('chai patti','tea'), ('sabun','soap'), ('mobail','mobile'), ('fone','phone'),
    ('charjar','charger'), ('earfone','earphones'), ('chappal','slippers'), ('joote','shoes'), ('jute','shoes'),
    ('kapde','clothes'), ('kitab','book'), ('copy','notebook'), ('khilona','toy'), ('khilone','toys');
