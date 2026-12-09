-- 0018: returns and refunds paid by the store (MASTER_PROMPT 5.20 step 4, DECISIONS T50).
-- With direct pay the customer paid the store, so the store refunds the customer directly: by UPI
-- (with the UTR, confirmed by the customer), in cash (the customer's code), by a replacement or a
-- voucher for the same store (both only if the customer accepts). HyperLocall never pays it.

-- ---------------------------------------------------------------- what was taken off an order
-- removed_items_paise: item value removed before delivery (out of stock, refused substitution,
-- lighter weight); returned_items_paise: item value returned after delivery. HyperLocall's
-- commission, its GST and the 194-O TDS are reversed in proportion (package pricing, Reversal).
ALTER TABLE orders ADD COLUMN removed_items_paise BIGINT NOT NULL DEFAULT 0 CHECK (removed_items_paise >= 0);
ALTER TABLE orders ADD COLUMN returned_items_paise BIGINT NOT NULL DEFAULT 0 CHECK (returned_items_paise >= 0);

-- ---------------------------------------------------------------- the trip back with refused goods
-- The store's app shows this code; the pilot types it when handing the goods back (like pickup).
ALTER TABLE orders ADD COLUMN return_code_sealed TEXT NOT NULL DEFAULT '';
ALTER TABLE orders ADD COLUMN return_code_tries INT NOT NULL DEFAULT 0;

-- ---------------------------------------------------------------- goods sold loose (weighed)
-- A loose product is weighed at packing; a lighter weight lowers the price, a heavier one never
-- raises it (no basket sneaking). weight_g is the weight of one unit as ordered.
ALTER TABLE products ADD COLUMN sold_loose BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE products ADD CONSTRAINT products_loose_has_weight CHECK (NOT sold_loose OR weight_g IS NOT NULL);
ALTER TABLE order_items ADD COLUMN weighed_g INT CHECK (weighed_g IS NULL OR weighed_g > 0);
-- A weighed line may be worth less than qty x unit price (never more).
ALTER TABLE order_items DROP CONSTRAINT order_items_check;
ALTER TABLE order_items ADD CONSTRAINT order_items_line_value CHECK (line_paise = qty * unit_paise
    OR (weighed_g IS NOT NULL AND line_paise BETWEEN 0 AND qty * unit_paise));

-- ---------------------------------------------------------------- refunds the store owes
CREATE TABLE store_refunds (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    order_id          UUID NOT NULL REFERENCES orders(id),
    return_id         UUID REFERENCES returns(id),
    store_id          UUID NOT NULL REFERENCES stores(id),
    user_id           UUID NOT NULL REFERENCES users(id),
    amount_paise      BIGINT NOT NULL CHECK (amount_paise > 0),
    reason            TEXT NOT NULL CHECK (reason IN ('return','removed','cancelled','other')),
    -- owed: the store must pay; upi_sent: the store says it paid by UPI (UTR given), waiting for the
    -- customer; offered: the store offers a replacement or voucher, waiting for the customer;
    -- disputed: the customer says the UPI money did not come (support decides); settled: done.
    status            TEXT NOT NULL DEFAULT 'owed' CHECK (status IN ('owed','upi_sent','offered','disputed','settled')),
    method            TEXT CHECK (method IN ('upi','cash','replacement','voucher')),
    offer             TEXT CHECK (offer IN ('replacement','voucher')),
    utr               TEXT CHECK (utr IS NULL OR utr ~ '^[0-9]{12}$'),
    cash_code_sealed  TEXT NOT NULL,
    cash_code_tries   INT NOT NULL DEFAULT 0,
    due_by            TIMESTAMPTZ NOT NULL,
    upi_sent_at       TIMESTAMPTZ,
    settled_at        TIMESTAMPTZ,
    note              TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 300),
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((status = 'settled') = (settled_at IS NOT NULL)),
    CHECK (status <> 'settled' OR method IS NOT NULL)
);
CREATE INDEX store_refunds_store ON store_refunds (store_id, status, due_by);
CREATE INDEX store_refunds_user ON store_refunds (user_id, created_at DESC);
CREATE UNIQUE INDEX store_refunds_one_per_return ON store_refunds (return_id) WHERE return_id IS NOT NULL;
-- A UTR can be used once (across refunds; payments are checked in code).
CREATE UNIQUE INDEX store_refunds_utr_once ON store_refunds (utr) WHERE utr IS NOT NULL;

-- A settled refund never changes again.
CREATE FUNCTION store_refund_settled_final() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.status = 'settled' THEN
        RAISE EXCEPTION 'a settled refund cannot change';
    END IF;
    IF OLD.amount_paise <> NEW.amount_paise OR OLD.order_id <> NEW.order_id OR OLD.store_id <> NEW.store_id OR OLD.user_id <> NEW.user_id THEN
        RAISE EXCEPTION 'a refund''s amount and parties cannot change';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER store_refunds_final BEFORE UPDATE ON store_refunds FOR EACH ROW EXECUTE FUNCTION store_refund_settled_final();
CREATE TRIGGER store_refunds_no_delete BEFORE DELETE ON store_refunds FOR EACH ROW EXECUTE FUNCTION refuse_history_change();

-- ---------------------------------------------------------------- vouchers for one store
-- Given only when the customer accepts it in place of a refund; spent on that store's orders.
CREATE TABLE store_vouchers (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    store_id       UUID NOT NULL REFERENCES stores(id),
    user_id        UUID NOT NULL REFERENCES users(id),
    refund_id      UUID NOT NULL UNIQUE REFERENCES store_refunds(id),
    amount_paise   BIGINT NOT NULL CHECK (amount_paise > 0),
    balance_paise  BIGINT NOT NULL CHECK (balance_paise >= 0),
    expires_at     TIMESTAMPTZ NOT NULL,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (balance_paise <= amount_paise)
);
CREATE INDEX store_vouchers_user ON store_vouchers (user_id, store_id);

CREATE TABLE voucher_uses (
    voucher_id    UUID NOT NULL REFERENCES store_vouchers(id),
    order_id      UUID NOT NULL REFERENCES orders(id),
    amount_paise  BIGINT NOT NULL CHECK (amount_paise > 0),
    reversed      BOOLEAN NOT NULL DEFAULT FALSE,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (voucher_id, order_id)
);
ALTER TABLE orders ADD COLUMN voucher_id UUID REFERENCES store_vouchers(id);

-- ---------------------------------------------------------------- 194-O after a return
-- A return lowers the seller's sales; recorded beside the delivery line (append-only).
CREATE TABLE tds_194o_returns (
    id           BIGSERIAL PRIMARY KEY,
    order_id     UUID NOT NULL REFERENCES orders(id),
    return_id    UUID NOT NULL UNIQUE REFERENCES returns(id),
    partner_id   UUID NOT NULL REFERENCES partners(id),
    fy           TEXT NOT NULL,
    gross_paise  BIGINT NOT NULL CHECK (gross_paise >= 0),
    tds_paise    BIGINT NOT NULL CHECK (tds_paise >= 0),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TRIGGER tds_194o_returns_append_only BEFORE UPDATE OR DELETE ON tds_194o_returns FOR EACH ROW EXECUTE FUNCTION refuse_history_change();
