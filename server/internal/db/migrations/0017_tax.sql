-- 0017: tax (MASTER_PROMPT 5.20 step 3). Every rate and code is an admin setting (CA).

-- ---------------------------------------------------------------- invoice numbers of 16 characters
-- A GST invoice number may have at most 16 characters. A store's series is "G" + its 5-digit
-- invoice number (e.g. G00042/26/000001); its credit notes use "C" + the same digits.
CREATE SEQUENCE stores_invoice_no_seq;
ALTER TABLE stores ADD COLUMN invoice_no BIGINT NOT NULL DEFAULT nextval('stores_invoice_no_seq') CHECK (invoice_no BETWEEN 1 AND 99999);
ALTER SEQUENCE stores_invoice_no_seq OWNED BY stores.invoice_no;
CREATE UNIQUE INDEX stores_invoice_no ON stores (invoice_no);

-- ---------------------------------------------------------------- invoice kinds
--   order_summary: a seller without a GSTIN cannot issue a tax invoice; the buyer gets a summary.
--   commission:    HyperLocall's monthly invoice to a store for its commission and fees (B2B).
--   tokens:        HyperLocall's invoice to a store or pilot for buying prepaid tokens (B2B).
ALTER TABLE invoices DROP CONSTRAINT invoices_kind_check;
ALTER TABLE invoices ADD CONSTRAINT invoices_kind_check CHECK (kind IN
    ('goods','order_summary','platform_fees','platform_service','credit_note','credits_usage','commission','tokens'));
DROP INDEX invoices_once_per_order;
CREATE UNIQUE INDEX invoices_once_per_order ON invoices (order_id, kind) WHERE kind IN ('goods','order_summary','platform_fees','platform_service');
-- A token invoice belongs to a pilot when it is a pilot's purchase.
ALTER TABLE invoices ADD COLUMN pilot_id UUID REFERENCES pilots(user_id);

-- ---------------------------------------------------------------- section 194-O
-- The seller's entity type decides the ₹5 lakh exemption (individuals and HUFs with a PAN).
ALTER TABLE partners ADD COLUMN entity_type TEXT NOT NULL DEFAULT 'individual'
    CHECK (entity_type IN ('individual','huf','firm','llp','company','other'));

-- Gross sales through HyperLocall and TDS deducted, per seller (partner) and financial year.
CREATE TABLE tds_194o_ytd (
    partner_id   UUID NOT NULL REFERENCES partners(id),
    fy           TEXT NOT NULL CHECK (fy ~ '^[0-9]{4}-[0-9]{2}$'),
    gross_paise  BIGINT NOT NULL DEFAULT 0 CHECK (gross_paise >= 0),
    tds_paise    BIGINT NOT NULL DEFAULT 0 CHECK (tds_paise >= 0),
    PRIMARY KEY (partner_id, fy)
);
-- What each delivered order counted, so the exports and a retried settlement agree.
CREATE TABLE tds_194o_lines (
    order_id     UUID PRIMARY KEY REFERENCES orders(id),
    partner_id   UUID NOT NULL REFERENCES partners(id),
    fy           TEXT NOT NULL,
    gross_paise  BIGINT NOT NULL CHECK (gross_paise >= 0),
    rate_bp      INT NOT NULL CHECK (rate_bp BETWEEN 0 AND 10000),
    tds_paise    BIGINT NOT NULL CHECK (tds_paise >= 0),
    reason       TEXT NOT NULL CHECK (reason IN ('rate','no_pan','exempt')),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX tds_194o_lines_month ON tds_194o_lines (created_at);
CREATE TRIGGER tds_194o_lines_append_only BEFORE UPDATE OR DELETE ON tds_194o_lines FOR EACH ROW EXECUTE FUNCTION refuse_history_change();

-- ---------------------------------------------------------------- section 9(5) and directory mode
-- sec95: under section 9(5) HyperLocall would pay the GST for this service (restaurant food, cabs,
-- home services by unregistered providers). Only the owner may put such a service live, and an
-- unregistered provider cannot be booked through it unless the owner allows it (CA).
-- mode: 'directory' lists businesses with their contact only (lead generation); no order or
-- booking is taken, so no money or tax runs through HyperLocall for it.
ALTER TABLE services ADD COLUMN sec95 BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE services ADD COLUMN mode TEXT NOT NULL DEFAULT 'marketplace' CHECK (mode IN ('marketplace','directory'));
UPDATE services SET sec95 = TRUE WHERE key IN ('food','cabs','repairs','grooming');
