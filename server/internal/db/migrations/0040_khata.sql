-- HyperLocall — 0040 Khata: a shop's own "on credit" record (P8). Store-side only: HyperLocall does
-- not lend, collect or hold this money; the shop records who owes it and sends its own reminders.
CREATE TABLE IF NOT EXISTS khata_entries (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    store_id       UUID NOT NULL REFERENCES stores(id),
    customer_name  TEXT NOT NULL CHECK (length(customer_name) BETWEEN 1 AND 80),
    customer_phone TEXT NOT NULL DEFAULT '' CHECK (customer_phone = '' OR customer_phone ~ '^\+[0-9]{8,15}$'),
    amount_paise   BIGINT NOT NULL CHECK (amount_paise > 0 AND amount_paise <= 10000000),
    note           TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 200),
    order_id       UUID REFERENCES orders(id),
    created_by     UUID NOT NULL,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    settled_at     TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS khata_entries_store_open ON khata_entries (store_id, customer_name) WHERE settled_at IS NULL;
