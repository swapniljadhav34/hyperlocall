-- HyperLocall — 0027 papers on a booking (Legal & Docs) and the prescription consent.
-- The customer's papers (and the signed copy the professional returns) are sealed in the sensitive
-- vault like KYC papers: own key, every read in sensitive.access_log. A row is made at upload with
-- no booking yet (order_id NULL) and is attached to exactly one booking when it is made; the page
-- count is read once at upload, never taken from the phone. (Lawyer: DPDP retention for legal papers.)
CREATE TABLE booking_documents (
    document_id  UUID PRIMARY KEY REFERENCES sensitive.documents(id),
    user_id      UUID NOT NULL REFERENCES users(id),
    order_id     UUID REFERENCES orders(id),
    kind         TEXT NOT NULL CHECK (kind ~ '^[a-z_]{2,40}$'),
    added_by     TEXT NOT NULL CHECK (added_by IN ('customer','professional')),
    pages        INT NOT NULL DEFAULT 0 CHECK (pages BETWEEN 0 AND 2000),
    added_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (added_by = 'customer' OR order_id IS NOT NULL)
);
CREATE INDEX booking_documents_order_idx ON booking_documents (order_id, added_at) WHERE order_id IS NOT NULL;
CREATE INDEX booking_documents_user_idx ON booking_documents (user_id, added_at);

-- Prescriptions are kept only with the customer's explicit, withdrawable consent (DPDP health data).
ALTER TABLE consents DROP CONSTRAINT consents_purpose_check;
ALTER TABLE consents ADD CONSTRAINT consents_purpose_check
    CHECK (purpose IN ('terms','privacy','location','marketing','whatsapp','notifications','health_data'));
