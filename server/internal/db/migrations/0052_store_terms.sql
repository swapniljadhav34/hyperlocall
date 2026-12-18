-- 0052: one store's own commission and customer charges, set by an admin on the store's page
-- (commission %, commission by tier, fixed fee per order, delivery fee by distance, platform fee,
-- small-cart fee). A field left out uses the published pricing; NULL = the published pricing for all.
ALTER TABLE stores ADD COLUMN terms JSONB CHECK (terms IS NULL OR jsonb_typeof(terms) = 'object');
