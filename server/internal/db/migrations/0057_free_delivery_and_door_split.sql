-- 0057: free delivery paid by whoever turns it on, coupons a shop pays for only where the shop
-- joined, and the owner approving both by code.
--
--   * stores.free_delivery_above_paise: the shop's own free delivery (the owner turns it on in the
--     partner app); the shop pays the pilot the delivery fee at pickup. 0 = off.
--   * coupon_stores: the shops that joined a coupon they pay (part of). A coupon whose cost is not
--     all HyperLocall's works only on these shops.
ALTER TABLE stores ADD COLUMN free_delivery_above_paise BIGINT NOT NULL DEFAULT 0
    CHECK (free_delivery_above_paise >= 0 AND free_delivery_above_paise <= 10000000);

CREATE TABLE coupon_stores (
    coupon_id  UUID NOT NULL REFERENCES coupons (id),
    store_id   UUID NOT NULL REFERENCES stores (id),
    joined_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (coupon_id, store_id)
);

ALTER TABLE partner_consent_ledger DROP CONSTRAINT partner_consent_ledger_action_check;
ALTER TABLE partner_consent_ledger ADD CONSTRAINT partner_consent_ledger_action_check
    CHECK (action IN ('ads_campaign', 'promotion', 'promotion_opt_in', 'campaign_join', 'coupon_opt_in', 'free_delivery'));
ALTER TABLE partner_consent_tokens DROP CONSTRAINT partner_consent_tokens_action_check;
ALTER TABLE partner_consent_tokens ADD CONSTRAINT partner_consent_tokens_action_check
    CHECK (action IN ('ads_campaign', 'promotion', 'promotion_opt_in', 'campaign_join', 'coupon_opt_in', 'free_delivery'));
