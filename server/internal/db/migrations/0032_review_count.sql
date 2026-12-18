-- 0032 Review count on listing facts: product cards show "4.3 (120)", not the average alone.
-- The nightly listing job fills it; the backfill below marks every offer so it fills soon after.
ALTER TABLE listing_facts ADD COLUMN rating_count INT NOT NULL DEFAULT 0;
UPDATE listing_facts f SET rating_count = coalesce((SELECT count(*) FROM reviews rv
    WHERE rv.target_type = 'product' AND rv.target_id = f.product_id::text AND rv.status = 'visible'), 0);
