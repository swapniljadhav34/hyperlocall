-- S3: store UPI refunds need a proof photo and remind the customer; commission on returned items
-- goes back to the store's prepaid tokens only once the customer has their money (or replacement).

-- The store's screenshot or photo of the UPI payment (private; the customer may view it). The
-- auto-confirm timer starts only when both the UTR and this proof are given.
ALTER TABLE store_refunds ADD COLUMN proof_media_id UUID REFERENCES media_assets(id);
-- When the 24h "please check your bank" reminder was sent (the 0h one goes with the UTR).
ALTER TABLE store_refunds ADD COLUMN reminded_at TIMESTAMPTZ;
ALTER TABLE store_refunds ADD CONSTRAINT store_refunds_upi_proof
    CHECK (status <> 'upi_sent' OR (utr IS NOT NULL AND proof_media_id IS NOT NULL)) NOT VALID;
CREATE INDEX store_refunds_upi_sent_idx ON store_refunds (upi_sent_at) WHERE status = 'upi_sent';

-- What happened to HyperLocall's share (commission + its GST) of each returned item, once per return.
--   restored: given back to the store's prepaid tokens (store:<id>:credit);
--   held:     the store's defect/stock-out rate was too high, an admin decides;
--   released: an admin gave a held amount back;
--   skipped:  not given back (returns.refund_commission off, or an admin said no).
-- The 194-O TDS share is always given back at the same moment (it follows the sale, not a policy).
CREATE TABLE return_commission_restores (
    return_id         UUID PRIMARY KEY REFERENCES returns(id),
    order_id          UUID NOT NULL REFERENCES orders(id),
    store_id          UUID NOT NULL REFERENCES stores(id),
    commission_paise  BIGINT NOT NULL CHECK (commission_paise >= 0),
    gst_paise         BIGINT NOT NULL CHECK (gst_paise >= 0),
    tds_paise         BIGINT NOT NULL CHECK (tds_paise >= 0),
    -- defect_rate_bp is the store's defect + stock-out rate when the return was settled.
    defect_rate_bp    INT NOT NULL DEFAULT 0 CHECK (defect_rate_bp >= 0),
    status            TEXT NOT NULL CHECK (status IN ('restored','held','released','skipped')),
    note              TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 300),
    decided_by        UUID,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    decided_at        TIMESTAMPTZ
);
CREATE INDEX return_commission_restores_held_idx ON return_commission_restores (created_at) WHERE status = 'held';
