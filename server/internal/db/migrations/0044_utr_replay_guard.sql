-- HyperLocall — 0044 Stage 1: a UPI transaction number (UTR) can back one payment only.
--
-- Direct-to-store UPI stays the main way to pay a shop: the customer pays the store's own UPI ID, may
-- type the 12-digit UTR their bank app shows (payments.claimed_utr), and the order moves to the store
-- only after a trusted confirmation (the store's 1-tap "money received", finance with the bank
-- statement, or the bank callback for the platform's own UPI ID). A UTR typed for one payment must
-- never be replayed for another, whether it was only claimed or already confirmed.
--
-- UTRs are stored normalised: the column CHECKs (0008, 0018) allow exactly 12 digits, and the server
-- strips spaces and dashes before writing (upi.NormalizeUTR). The indexes below are partial so that
-- empty values never collide.

-- ---------------------------------------------------------------- confirmed UTRs (payments)
DROP INDEX payments_utr_once;
CREATE UNIQUE INDEX payments_utr_once ON payments (utr) WHERE utr IS NOT NULL AND utr <> '';

-- ---------------------------------------------------------------- claimed UTRs (payments)
-- A claim on a payment that failed or expired no longer blocks the number: the real payer may have
-- mistyped, and the next payment can use it. Older duplicate live claims (from before this guard)
-- keep the earliest claim; later ones are cleared and recorded, and their payments wait again.
CREATE TEMP TABLE replayed_claims ON COMMIT DROP AS
    SELECT id, claimed_utr FROM (
        SELECT id, claimed_utr, row_number() OVER (PARTITION BY claimed_utr ORDER BY created_at, id) AS n
        FROM payments WHERE claimed_utr IS NOT NULL AND claimed_utr <> '' AND status IN ('created', 'claimed', 'paid')
    ) x WHERE n > 1 AND id NOT IN (SELECT id FROM payments WHERE status = 'paid');

INSERT INTO payment_events (payment_id, kind, detail)
    SELECT id, 'utr_claim_cleared', jsonb_build_object('utr', claimed_utr, 'why', 'used by an earlier payment') FROM replayed_claims;
UPDATE payments SET claimed_utr = NULL, status = CASE WHEN status = 'claimed' THEN 'created' ELSE status END
    WHERE id IN (SELECT id FROM replayed_claims);

CREATE UNIQUE INDEX payments_claimed_utr_once ON payments (claimed_utr)
    WHERE claimed_utr IS NOT NULL AND claimed_utr <> '' AND status IN ('created', 'claimed', 'paid');

-- ---------------------------------------------------------------- store refunds paid by UPI
DROP INDEX store_refunds_utr_once;
CREATE UNIQUE INDEX store_refunds_utr_once ON store_refunds (utr) WHERE utr IS NOT NULL AND utr <> '';
