-- Stage 1 launch guards.
--   * Multi-bag handover: the store records the QR of every bag it packed (orders.bag_qrs); the pilot
--     must scan all of them at pickup (orders.scanned_bag_qrs keeps what was scanned).
--   * Leave at door: the customer may ask for a contactless drop on a low-value prepaid order; the
--     pilot then needs a proof-of-delivery photo instead of the delivery code.
--   * Geofence overrides: a single-use token an ops admin issues when a pilot is truly at the store or
--     the door but GPS says otherwise. Only its hash is stored.
--   * Weight credits: when a loose item weighs less than ordered on an order already paid straight
--     to the store, the difference goes back as HL coins (charged to the store's dues) instead of a
--     manual store refund. One row per weighed line, so the credit is made exactly once.

ALTER TABLE orders
    ADD COLUMN bag_qrs             TEXT[] NOT NULL DEFAULT '{}',
    ADD COLUMN scanned_bag_qrs     TEXT[] NOT NULL DEFAULT '{}',
    ADD COLUMN delivery_preference TEXT NOT NULL DEFAULT 'HAND_TO_ME'
        CHECK (delivery_preference IN ('HAND_TO_ME', 'LEAVE_AT_DOOR')),
    ADD CONSTRAINT orders_bag_qrs_count CHECK (cardinality(bag_qrs) <= 20 AND cardinality(scanned_bag_qrs) <= 20);

CREATE TABLE geofence_overrides (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    token_hash  BYTEA NOT NULL UNIQUE,
    order_id    UUID NOT NULL REFERENCES orders(id),
    pilot_id    UUID NOT NULL REFERENCES pilots(user_id),
    leg         TEXT NOT NULL CHECK (leg IN ('pickup', 'drop')),
    reason      TEXT NOT NULL CHECK (length(reason) BETWEEN 3 AND 300),
    issued_by   TEXT NOT NULL,
    expires_at  TIMESTAMPTZ NOT NULL,
    used_at     TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX geofence_overrides_order_idx ON geofence_overrides (order_id, leg);

CREATE TABLE weight_credits (
    order_id     UUID NOT NULL REFERENCES orders(id),
    line_no      INT NOT NULL,
    user_id      UUID NOT NULL REFERENCES users(id),
    store_id     UUID NOT NULL REFERENCES stores(id),
    credit_paise BIGINT NOT NULL CHECK (credit_paise > 0),
    status       TEXT NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'credited')),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    credited_at  TIMESTAMPTZ,
    PRIMARY KEY (order_id, line_no),
    CHECK ((status = 'credited') = (credited_at IS NOT NULL))
);
CREATE INDEX weight_credits_queued_idx ON weight_credits (created_at) WHERE status = 'queued';

-- Coins given for a lighter weight: reason weight_adjust, once per order line (reference
-- "weight:<order>:<line>"), never expiring (it stands in for money the customer already paid).
ALTER TABLE coins_entries DROP CONSTRAINT coins_entries_reason_check;
ALTER TABLE coins_entries ADD CONSTRAINT coins_entries_reason_check
    CHECK (reason IN ('earn', 'spend', 'expire', 'reverse_earn', 'refund_spend', 'adjust', 'weight_adjust'));
DROP INDEX coins_entries_once;
CREATE UNIQUE INDEX coins_entries_once ON coins_entries (user_id, reason, reference)
    WHERE reference <> '' AND reason IN ('earn', 'spend', 'reverse_earn', 'refund_spend', 'weight_adjust');
