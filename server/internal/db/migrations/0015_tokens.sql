-- 0015: prepaid tokens for stores and pilots (MASTER_PROMPT 5.20 step 2, DECISIONS T42, T45).
--
-- Tokens are prepaid platform-access credits. A store's tokens already exist (stores.credit_paise,
-- ledger account store:<id>:credit). This adds:
--   * pilot tokens (pilots.credit_paise, ledger account pilot:<id>:credit) bought like a store's;
--   * token holds: when a store accepts an order, or a pilot accepts a job, the tokens that order
--     will use are held, so the same tokens cannot back two orders. A hold is consumed when the
--     delivery code is accepted, and released when the order is cancelled.

-- ---------------------------------------------------------------- pilot tokens
ALTER TABLE pilots ADD COLUMN credit_paise BIGINT NOT NULL DEFAULT 0;

-- A payment may now be a pilot buying tokens.
ALTER TABLE payments ADD COLUMN pilot_id UUID REFERENCES pilots(user_id);
ALTER TABLE payments DROP CONSTRAINT payments_kind_check;
ALTER TABLE payments ADD CONSTRAINT payments_kind_check CHECK (kind IN ('order','topup','pilot_topup','mandate_debit'));
-- A pilot top-up names its pilot; nothing else does.
ALTER TABLE payments ADD CONSTRAINT payments_pilot_only_for_pilot_topup CHECK ((kind = 'pilot_topup') = (pilot_id IS NOT NULL));

-- The payer of a payment can never be changed either.
CREATE OR REPLACE FUNCTION refuse_payment_rewrite() RETURNS trigger AS $$
BEGIN
    IF NEW.amount_paise <> OLD.amount_paise OR NEW.reference <> OLD.reference OR NEW.provider <> OLD.provider
       OR NEW.payee_vpa <> OLD.payee_vpa OR NEW.order_id IS DISTINCT FROM OLD.order_id
       OR NEW.store_id IS DISTINCT FROM OLD.store_id OR NEW.pilot_id IS DISTINCT FROM OLD.pilot_id THEN
        RAISE EXCEPTION 'payment amount, reference, provider, payee, payer and order cannot be changed' USING ERRCODE = 'insufficient_privilege';
    END IF;
    IF OLD.utr IS NOT NULL AND NEW.utr IS DISTINCT FROM OLD.utr THEN
        RAISE EXCEPTION 'a recorded UTR cannot be changed' USING ERRCODE = 'insufficient_privilege';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

-- A top-up belongs to exactly one store or one pilot.
ALTER TABLE credit_topups ALTER COLUMN store_id DROP NOT NULL;
ALTER TABLE credit_topups ADD COLUMN pilot_id UUID REFERENCES pilots(user_id);
ALTER TABLE credit_topups ADD CONSTRAINT credit_topups_one_owner CHECK (num_nonnulls(store_id, pilot_id) = 1);

-- ---------------------------------------------------------------- token holds
CREATE TABLE token_holds (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    order_id      UUID NOT NULL REFERENCES orders(id),
    holder_kind   TEXT NOT NULL CHECK (holder_kind IN ('store','pilot')),
    holder_id     UUID NOT NULL,                       -- stores.id or pilots.user_id
    amount_paise  BIGINT NOT NULL CHECK (amount_paise > 0),
    status        TEXT NOT NULL DEFAULT 'held' CHECK (status IN ('held','consumed','released')),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    closed_at     TIMESTAMPTZ,
    CHECK ((status = 'held') = (closed_at IS NULL))
);
-- One store hold and one pilot hold per order at most: a retried accept cannot hold twice.
CREATE UNIQUE INDEX token_holds_once ON token_holds (order_id, holder_kind);
-- Quick sum of what a store or pilot has on hold.
CREATE INDEX token_holds_open ON token_holds (holder_kind, holder_id) WHERE status = 'held';

-- A closed hold never reopens and its amount never changes.
CREATE FUNCTION refuse_token_hold_rewrite() RETURNS trigger AS $$
BEGIN
    IF NEW.amount_paise <> OLD.amount_paise OR NEW.order_id <> OLD.order_id OR NEW.holder_kind <> OLD.holder_kind
       OR NEW.holder_id <> OLD.holder_id OR (OLD.status <> 'held' AND NEW.status IS DISTINCT FROM OLD.status) THEN
        RAISE EXCEPTION 'a token hold cannot be rewritten or reopened' USING ERRCODE = 'insufficient_privilege';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
CREATE TRIGGER token_holds_no_rewrite BEFORE UPDATE ON token_holds FOR EACH ROW EXECUTE FUNCTION refuse_token_hold_rewrite();
CREATE TRIGGER token_holds_no_delete BEFORE DELETE ON token_holds FOR EACH ROW EXECUTE FUNCTION refuse_history_change();
