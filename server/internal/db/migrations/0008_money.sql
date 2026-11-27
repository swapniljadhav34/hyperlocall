-- HyperLocall — 0008 money: the double-entry ledger, payments with trusted confirmations, gateway
-- webhook events (processed once), refunds, store credit top-ups and AutoPay mandates, payouts with
-- four-eyes approval, GST invoices and credit notes with sequential numbers, and insurance policies.
-- Every amount is whole paise. History tables are append-only.

-- ---------------------------------------------------------------- ledger
-- Positive amounts are debits, negative are credits; every transaction sums to zero (checked by the
-- database at commit) and entries are never edited or deleted.
CREATE TABLE ledger_entries (
    id            BIGSERIAL PRIMARY KEY,
    txn_id        UUID NOT NULL,
    order_id      UUID REFERENCES orders(id),
    account       TEXT NOT NULL CHECK (length(account) BETWEEN 3 AND 120),
    amount_paise  BIGINT NOT NULL CHECK (amount_paise <> 0),
    memo          TEXT NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX ledger_entries_txn_idx ON ledger_entries (txn_id);
CREATE INDEX ledger_entries_account_idx ON ledger_entries (account, id);
CREATE INDEX ledger_entries_order_idx ON ledger_entries (order_id) WHERE order_id IS NOT NULL;

CREATE FUNCTION ledger_check_balanced() RETURNS trigger AS $$
DECLARE
    total BIGINT;
BEGIN
    SELECT COALESCE(SUM(amount_paise), 0) INTO total FROM ledger_entries WHERE txn_id = NEW.txn_id;
    IF total <> 0 THEN
        RAISE EXCEPTION 'ledger transaction % is not balanced (sum = %)', NEW.txn_id, total
            USING ERRCODE = 'insufficient_privilege';
    END IF;
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

CREATE CONSTRAINT TRIGGER ledger_balanced AFTER INSERT ON ledger_entries
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION ledger_check_balanced();
CREATE TRIGGER ledger_entries_append_only BEFORE UPDATE OR DELETE ON ledger_entries
    FOR EACH ROW EXECUTE FUNCTION refuse_history_change();
CREATE TRIGGER ledger_entries_no_truncate BEFORE TRUNCATE ON ledger_entries
    FOR EACH STATEMENT EXECUTE FUNCTION refuse_history_change();

-- Quick-read mirrors of each store's ledger balances, updated in the same transaction as every posting.
ALTER TABLE stores ADD COLUMN credit_paise BIGINT NOT NULL DEFAULT 0;
ALTER TABLE stores ADD COLUMN dues_paise   BIGINT NOT NULL DEFAULT 0;

-- ---------------------------------------------------------------- payments
CREATE TABLE payments (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    kind                TEXT NOT NULL CHECK (kind IN ('order','topup','mandate_debit')),
    order_id            UUID REFERENCES orders(id),
    store_id            UUID REFERENCES stores(id),        -- the store paid (goods) or topping up
    provider            TEXT NOT NULL CHECK (provider IN ('upi_store','upi_platform','upi_at_door','cash','razorpay','fake','bank')),
    reference           TEXT NOT NULL UNIQUE CHECK (reference ~ '^[A-Z0-9]{8,35}$'),
    amount_paise        BIGINT NOT NULL CHECK (amount_paise > 0),
    payee_vpa           TEXT NOT NULL DEFAULT '',
    status              TEXT NOT NULL DEFAULT 'created' CHECK (status IN ('created','claimed','paid','failed','expired')),
    utr                 TEXT CHECK (utr IS NULL OR utr ~ '^[0-9]{12}$'),
    claimed_utr         TEXT CHECK (claimed_utr IS NULL OR claimed_utr ~ '^[0-9]{12}$'),
    payer_vpa_sealed    TEXT NOT NULL DEFAULT '',          -- for a refund to the source
    gateway_order_id    TEXT UNIQUE,
    gateway_payment_id  TEXT UNIQUE,
    confirmed_by        TEXT NOT NULL DEFAULT '' CHECK (confirmed_by IN ('','bank','store','finance','gateway','pilot','fake')),
    confirmed_by_id     TEXT NOT NULL DEFAULT '',
    confirmed_at        TIMESTAMPTZ,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((kind = 'order') = (order_id IS NOT NULL))
);
CREATE UNIQUE INDEX payments_utr_once ON payments (utr) WHERE utr IS NOT NULL;
CREATE INDEX payments_order_idx ON payments (order_id);

-- Amounts, references, providers and payees never change; a recorded UTR cannot be swapped.
CREATE FUNCTION refuse_payment_rewrite() RETURNS trigger AS $$
BEGIN
    IF NEW.amount_paise <> OLD.amount_paise OR NEW.reference <> OLD.reference OR NEW.provider <> OLD.provider
       OR NEW.payee_vpa <> OLD.payee_vpa OR NEW.order_id IS DISTINCT FROM OLD.order_id THEN
        RAISE EXCEPTION 'payment amount, reference, provider, payee and order cannot be changed' USING ERRCODE = 'insufficient_privilege';
    END IF;
    IF OLD.utr IS NOT NULL AND NEW.utr IS DISTINCT FROM OLD.utr THEN
        RAISE EXCEPTION 'a recorded UTR cannot be changed' USING ERRCODE = 'insufficient_privilege';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
CREATE TRIGGER payments_no_rewrite BEFORE UPDATE ON payments FOR EACH ROW EXECUTE FUNCTION refuse_payment_rewrite();
CREATE TRIGGER payments_no_delete BEFORE DELETE ON payments FOR EACH ROW EXECUTE FUNCTION refuse_history_change();

CREATE TABLE payment_events (
    id          BIGSERIAL PRIMARY KEY,
    payment_id  UUID NOT NULL REFERENCES payments(id),
    kind        TEXT NOT NULL,
    detail      JSONB NOT NULL DEFAULT '{}',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TRIGGER payment_events_append_only BEFORE UPDATE OR DELETE ON payment_events FOR EACH ROW EXECUTE FUNCTION refuse_history_change();

-- Each gateway webhook event is processed once.
CREATE TABLE webhook_events (
    provider     TEXT NOT NULL,
    event_id     TEXT NOT NULL CHECK (length(event_id) BETWEEN 1 AND 100),
    received_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (provider, event_id)
);

-- ---------------------------------------------------------------- refunds and payouts
-- Refunds and pilot payouts are paid from the platform's own bank account (5.16.2).
CREATE TABLE payouts (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    kind             TEXT NOT NULL CHECK (kind IN ('pilot','customer_refund','store_credit_refund')),
    beneficiary_id   TEXT NOT NULL,
    order_id         UUID REFERENCES orders(id),
    amount_paise     BIGINT NOT NULL CHECK (amount_paise > 0),
    vpa_sealed       TEXT NOT NULL DEFAULT '',
    vpa_hint         TEXT NOT NULL DEFAULT '',
    status           TEXT NOT NULL DEFAULT 'requested' CHECK (status IN ('requested','approved','exported','sent','failed','cancelled')),
    needs_second_approval BOOLEAN NOT NULL DEFAULT FALSE,
    requested_by     TEXT NOT NULL,
    approved_by      TEXT NOT NULL DEFAULT '',
    batch_id         TEXT NOT NULL DEFAULT '',
    bank_reference   TEXT NOT NULL DEFAULT '',
    note             TEXT NOT NULL DEFAULT '',
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (approved_by = '' OR approved_by <> requested_by)       -- four eyes: two different people
);
CREATE INDEX payouts_status_idx ON payouts (status, created_at);
CREATE UNIQUE INDEX payouts_one_refund_per_order ON payouts (order_id) WHERE kind = 'customer_refund' AND status <> 'cancelled' AND status <> 'failed';
CREATE TRIGGER payouts_no_delete BEFORE DELETE ON payouts FOR EACH ROW EXECUTE FUNCTION refuse_history_change();

-- A refund UPI ID the customer enters when a refund to the source failed (sealed).
CREATE TABLE refund_destinations (
    order_id    UUID PRIMARY KEY REFERENCES orders(id),
    vpa_sealed  TEXT NOT NULL,
    vpa_hint    TEXT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- ---------------------------------------------------------------- store settlement
CREATE TABLE credit_topups (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    store_id     UUID NOT NULL REFERENCES stores(id),
    payment_id   UUID NOT NULL UNIQUE REFERENCES payments(id),
    amount_paise BIGINT NOT NULL CHECK (amount_paise > 0),
    status       TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','credited','expired')),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE mandates (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    store_id         UUID NOT NULL REFERENCES stores(id),
    status           TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','active','paused','cancelled')),
    frequency        TEXT NOT NULL CHECK (frequency IN ('daily','weekly')),
    max_debit_paise  BIGINT NOT NULL CHECK (max_debit_paise > 0),
    provider_ref     TEXT NOT NULL DEFAULT '',
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX mandates_one_live ON mandates (store_id) WHERE status IN ('pending','active','paused');

CREATE TABLE mandate_debits (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    mandate_id     UUID NOT NULL REFERENCES mandates(id),
    store_id       UUID NOT NULL REFERENCES stores(id),
    amount_paise   BIGINT NOT NULL CHECK (amount_paise > 0),
    notice_sent_at TIMESTAMPTZ NOT NULL,
    debit_after    TIMESTAMPTZ NOT NULL,
    status         TEXT NOT NULL DEFAULT 'notified' CHECK (status IN ('notified','debited','failed','cancelled')),
    reference      TEXT NOT NULL UNIQUE,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- ---------------------------------------------------------------- invoices
-- Sequential numbers per series and financial year, with no gaps (the counter row is locked).
CREATE TABLE invoice_counters (
    series     TEXT NOT NULL,
    fy         TEXT NOT NULL CHECK (fy ~ '^[0-9]{4}-[0-9]{2}$'),
    last_no    BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (series, fy)
);

CREATE TABLE invoices (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    kind          TEXT NOT NULL CHECK (kind IN ('goods','platform_fees','credit_note','credits_usage')),
    series        TEXT NOT NULL,
    fy            TEXT NOT NULL,
    number        TEXT NOT NULL UNIQUE,
    order_id      UUID REFERENCES orders(id),
    store_id      UUID REFERENCES stores(id),
    seller        JSONB NOT NULL,
    buyer         JSONB NOT NULL,
    lines         JSONB NOT NULL,
    taxable_paise BIGINT NOT NULL,
    tax_paise     BIGINT NOT NULL,
    total_paise   BIGINT NOT NULL,
    refers_to     UUID REFERENCES invoices(id),      -- a credit note's invoice
    issued_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX invoices_once_per_order ON invoices (order_id, kind) WHERE kind IN ('goods','platform_fees');
CREATE TRIGGER invoices_append_only BEFORE UPDATE OR DELETE ON invoices FOR EACH ROW EXECUTE FUNCTION refuse_history_change();

-- ---------------------------------------------------------------- insurance (licensed partners only)
CREATE TABLE insurance_policies (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    kind           TEXT NOT NULL CHECK (kind IN ('device','transit','pilot_accident')),
    order_id       UUID REFERENCES orders(id),
    pilot_id       UUID REFERENCES pilots(user_id),
    partner        TEXT NOT NULL,
    policy_number  TEXT NOT NULL,
    premium_paise  BIGINT NOT NULL DEFAULT 0 CHECK (premium_paise >= 0),
    claim_url      TEXT NOT NULL DEFAULT '',
    status         TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active','cancelled','claimed')),
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
