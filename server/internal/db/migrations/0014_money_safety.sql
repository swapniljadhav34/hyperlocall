-- 0014: money safety fixes found in the go-live review (2026-12-03).
--   1. A credit note names the refund it belongs to, and the database allows one per refund, so a
--      refund job that runs again can never issue a second one.
--   2. Card refunds are recorded before the gateway is asked, and one worker at a time claims each,
--      so the gateway call happens outside any database transaction and is never sent twice.
--   3. A large refund started by the system needs two different admins (the system is not a person,
--      so "someone other than the requester" is not enough).

-- 1. One credit note per refund.
ALTER TABLE invoices ADD COLUMN reference TEXT CHECK (reference IS NULL OR length(reference) BETWEEN 3 AND 100);
CREATE UNIQUE INDEX invoices_reference_once ON invoices (reference) WHERE reference IS NOT NULL;

-- 2. Card refunds through the gateway (Razorpay).
CREATE TABLE card_refunds (
    id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    order_id           UUID NOT NULL REFERENCES orders(id),
    gateway_payment_id TEXT NOT NULL CHECK (length(gateway_payment_id) BETWEEN 1 AND 100),
    amount_paise       BIGINT NOT NULL CHECK (amount_paise > 0),
    status             TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','sent','failed')),
    gateway_refund_id  TEXT NOT NULL DEFAULT '',
    attempts           INT NOT NULL DEFAULT 0,
    last_error         TEXT NOT NULL DEFAULT '' CHECK (length(last_error) <= 300),
    claimed_until      TIMESTAMPTZ,              -- the worker sending it now; others wait until this passes
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT now()
);
-- An order has at most one card refund being worked on at a time.
CREATE UNIQUE INDEX card_refunds_one_pending ON card_refunds (order_id) WHERE status = 'pending';

-- 3. The first of two approvals for a large system refund.
ALTER TABLE payouts ADD COLUMN first_approved_by TEXT NOT NULL DEFAULT '';
