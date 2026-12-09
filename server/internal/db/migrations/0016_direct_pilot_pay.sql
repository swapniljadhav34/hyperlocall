-- 0016: pilots paid directly (MASTER_PROMPT 5.20 step 2b, DECISIONS T46, T47).
--
-- HyperLocall never pays a pilot. The customer pays the pilot's fees and tip at the door; the store
-- pays a fee it waived (store-funded free delivery) at pickup and the trip back for a refused order;
-- a cancelled ride is paid by whoever cancelled. HyperLocall earns a dispatch fee, plus the section
-- 9(5) GST on the ride, from the pilot's prepaid tokens.

-- ---------------------------------------------------------------- orders
-- direct_pilot_pay: fixed when the order is placed. total_paise is then only the store's part.
ALTER TABLE orders ADD COLUMN direct_pilot_pay     BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE orders ADD COLUMN pilot_at_door_paise  BIGINT  NOT NULL DEFAULT 0 CHECK (pilot_at_door_paise >= 0);  -- customer pays the pilot
ALTER TABLE orders ADD COLUMN pilot_by_store_paise BIGINT  NOT NULL DEFAULT 0 CHECK (pilot_by_store_paise >= 0); -- store pays the pilot

-- ---------------------------------------------------------------- the pilot's own UPI ID
-- Shown only to the customer or store that must pay this pilot, on an active job. Not a payout
-- account: HyperLocall never sends money to it.
ALTER TABLE pilots ADD COLUMN collect_vpa TEXT NOT NULL DEFAULT ''
    CHECK (collect_vpa = '' OR collect_vpa ~ '^[a-zA-Z0-9.\-_]{2,255}@[a-zA-Z]{2,64}$');

-- ---------------------------------------------------------------- what someone owes a pilot directly
-- A record only: the money goes from the payer to the pilot, never through HyperLocall. The pilot
-- marks it received; support may waive it. Unpaid dues stop a store accepting orders (after a grace
-- period) and stop a customer paying at the door.
CREATE TABLE pilot_direct_dues (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    order_id     UUID NOT NULL REFERENCES orders(id),
    pilot_id     UUID NOT NULL REFERENCES pilots(user_id),
    payer_kind   TEXT NOT NULL CHECK (payer_kind IN ('store','customer')),
    store_id     UUID REFERENCES stores(id),
    user_id      UUID REFERENCES users(id),
    reason       TEXT NOT NULL CHECK (reason IN ('free_delivery','trip_back','cancelled_ride')),
    amount_paise BIGINT NOT NULL CHECK (amount_paise > 0),
    status       TEXT NOT NULL DEFAULT 'owed' CHECK (status IN ('owed','received','waived')),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    closed_at    TIMESTAMPTZ,
    closed_by    TEXT NOT NULL DEFAULT '',
    CHECK ((status = 'owed') = (closed_at IS NULL)),
    CHECK ((payer_kind = 'store') = (store_id IS NOT NULL)),
    CHECK ((payer_kind = 'customer') = (user_id IS NOT NULL))
);
-- One due per order and reason: a retried step cannot owe twice.
CREATE UNIQUE INDEX pilot_direct_dues_once ON pilot_direct_dues (order_id, reason);
CREATE INDEX pilot_direct_dues_store_open ON pilot_direct_dues (store_id, created_at) WHERE status = 'owed';
CREATE INDEX pilot_direct_dues_user_open ON pilot_direct_dues (user_id) WHERE status = 'owed';
CREATE INDEX pilot_direct_dues_pilot ON pilot_direct_dues (pilot_id, created_at);

-- A closed due never reopens; who owes what never changes.
CREATE FUNCTION refuse_pilot_due_rewrite() RETURNS trigger AS $$
BEGIN
    IF NEW.amount_paise <> OLD.amount_paise OR NEW.order_id <> OLD.order_id OR NEW.pilot_id <> OLD.pilot_id
       OR NEW.payer_kind <> OLD.payer_kind OR NEW.store_id IS DISTINCT FROM OLD.store_id OR NEW.user_id IS DISTINCT FROM OLD.user_id
       OR NEW.reason <> OLD.reason OR (OLD.status <> 'owed' AND NEW.status IS DISTINCT FROM OLD.status) THEN
        RAISE EXCEPTION 'a pilot due cannot be rewritten or reopened' USING ERRCODE = 'insufficient_privilege';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
CREATE TRIGGER pilot_direct_dues_no_rewrite BEFORE UPDATE ON pilot_direct_dues FOR EACH ROW EXECUTE FUNCTION refuse_pilot_due_rewrite();
CREATE TRIGGER pilot_direct_dues_no_delete BEFORE DELETE ON pilot_direct_dues FOR EACH ROW EXECUTE FUNCTION refuse_history_change();

-- ---------------------------------------------------------------- token holds carry their GST part
-- A pilot's hold is the dispatch fee plus the section 9(5) GST on the ride; at the delivery code the
-- fee becomes revenue and the GST part becomes GST payable.
ALTER TABLE token_holds ADD COLUMN gst_paise BIGINT NOT NULL DEFAULT 0 CHECK (gst_paise >= 0 AND gst_paise <= amount_paise);

-- ---------------------------------------------------------------- fee coupons (DECISIONS T47)
-- Given by HyperLocall to a store or a pilot: they lower HyperLocall's own fee (a pilot's dispatch
-- fee, a store's commission and fees). Never money: they only reduce what is taken.
CREATE TABLE fee_coupons (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    holder_kind   TEXT NOT NULL CHECK (holder_kind IN ('store','pilot')),
    holder_id     UUID NOT NULL,                        -- stores.id or pilots.user_id
    kind          TEXT NOT NULL CHECK (kind IN ('percent','flat')),
    value_bp      INT    NOT NULL DEFAULT 0 CHECK (value_bp BETWEEN 0 AND 10000),
    value_paise   BIGINT NOT NULL DEFAULT 0 CHECK (value_paise >= 0),
    max_uses      INT    NOT NULL CHECK (max_uses BETWEEN 1 AND 100000),
    used          INT    NOT NULL DEFAULT 0 CHECK (used >= 0 AND used <= max_uses),
    valid_until   TIMESTAMPTZ NOT NULL,
    note          TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 200),
    status        TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active','cancelled')),
    created_by    UUID NOT NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((kind = 'percent' AND value_bp > 0) OR (kind = 'flat' AND value_paise > 0))
);
CREATE INDEX fee_coupons_holder ON fee_coupons (holder_kind, holder_id) WHERE status = 'active';

-- A pilot hold remembers the coupon it used, so the use is counted once, at the delivery code.
ALTER TABLE token_holds ADD COLUMN coupon_id UUID REFERENCES fee_coupons(id);
ALTER TABLE token_holds ADD COLUMN discount_paise BIGINT NOT NULL DEFAULT 0 CHECK (discount_paise >= 0);

CREATE OR REPLACE FUNCTION refuse_token_hold_rewrite() RETURNS trigger AS $$
BEGIN
    IF NEW.amount_paise <> OLD.amount_paise OR NEW.gst_paise <> OLD.gst_paise OR NEW.order_id <> OLD.order_id
       OR NEW.coupon_id IS DISTINCT FROM OLD.coupon_id OR NEW.discount_paise <> OLD.discount_paise
       OR NEW.holder_kind <> OLD.holder_kind OR NEW.holder_id <> OLD.holder_id
       OR (OLD.status <> 'held' AND NEW.status IS DISTINCT FROM OLD.status) THEN
        RAISE EXCEPTION 'a token hold cannot be rewritten or reopened' USING ERRCODE = 'insufficient_privilege';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
