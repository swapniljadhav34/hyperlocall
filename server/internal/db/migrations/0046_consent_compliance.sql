-- Stage 1: the owner's OTP consent for money a store commits to (ads, merchant-funded offers,
-- platform promotions and campaigns), and the product facts Legal Metrology and FSSAI require.
--
-- partner_consent_ledger is append-only: every code sent, consent given and consent used is a row
-- that can never be changed or removed. partner_consent_tokens holds the short-lived, single-use
-- token a verified code gives (only its hash), bound to one store, one action and one subject.

CREATE TABLE partner_consent_ledger (
    id            BIGSERIAL PRIMARY KEY,
    partner_id    UUID NOT NULL REFERENCES partners(id),
    store_id      UUID NOT NULL REFERENCES stores(id),
    owner_user_id UUID NOT NULL REFERENCES users(id),
    action        TEXT NOT NULL CHECK (action IN ('ads_campaign', 'promotion', 'promotion_opt_in', 'campaign_join')),
    subject_id    TEXT NOT NULL DEFAULT '' CHECK (length(subject_id) <= 64),
    event         TEXT NOT NULL CHECK (event IN ('otp_sent', 'granted', 'used')),
    token_id      UUID,
    used_by       UUID REFERENCES users(id),
    ip            TEXT NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX partner_consent_ledger_store_idx ON partner_consent_ledger (store_id, created_at DESC);
CREATE TRIGGER partner_consent_ledger_append_only BEFORE UPDATE OR DELETE ON partner_consent_ledger
    FOR EACH ROW EXECUTE FUNCTION refuse_history_change();

CREATE TABLE partner_consent_tokens (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    token_hash    BYTEA NOT NULL UNIQUE,
    partner_id    UUID NOT NULL REFERENCES partners(id),
    store_id      UUID NOT NULL REFERENCES stores(id),
    owner_user_id UUID NOT NULL REFERENCES users(id),
    action        TEXT NOT NULL CHECK (action IN ('ads_campaign', 'promotion', 'promotion_opt_in', 'campaign_join')),
    subject_id    TEXT NOT NULL DEFAULT '' CHECK (length(subject_id) <= 64),
    expires_at    TIMESTAMPTZ NOT NULL,
    used_at       TIMESTAMPTZ,
    used_by       UUID REFERENCES users(id),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((used_at IS NULL) = (used_by IS NULL))
);
CREATE INDEX partner_consent_tokens_age_idx ON partner_consent_tokens (created_at);

-- Product label facts (Legal Metrology (Packaged Commodities) Rules 2011, FSSAI labelling): the
-- net quantity as printed ("500 g", "1 L", "6 pcs"), the manufacturer or packer, the veg mark
-- (food), and whether a prescription is needed (medicines, whatever their category).
ALTER TABLE products
    ADD COLUMN net_qty      TEXT NOT NULL DEFAULT '' CHECK (length(net_qty) <= 40),
    ADD COLUMN manufacturer TEXT NOT NULL DEFAULT '' CHECK (length(manufacturer) <= 200),
    ADD COLUMN veg_type     TEXT NOT NULL DEFAULT 'na' CHECK (veg_type IN ('veg', 'non_veg', 'egg', 'na')),
    ADD COLUMN requires_rx  BOOLEAN NOT NULL DEFAULT FALSE;

-- The expiry or best-before date of the stock a store is selling now (per offer, as batches differ).
ALTER TABLE offers ADD COLUMN expiry_or_best_before DATE;

-- Products already in a category that needs a prescription are marked too.
UPDATE products p SET requires_rx = TRUE
    FROM category_config cc WHERE cc.category_id = p.category_id AND cc.prescription_required;
