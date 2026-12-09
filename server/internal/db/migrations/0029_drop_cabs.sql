-- HyperLocall — 0029 Cabs removed for good (owner, 2026-12-05). HyperLocall now runs 17 services.
-- No rides anywhere: the cabs service, its "Cab Ride" category, its banners and store links go, and
-- 'ride' is no longer a way to sell. Cabs never went live (it needed the platform's aggregator
-- licence), so no order can point at it; if one ever did, the delete below fails loudly instead of
-- losing data.

DELETE FROM banners WHERE service_key = 'cabs';
DELETE FROM store_services WHERE service_key = 'cabs';
UPDATE coupons SET service_keys = array_remove(service_keys, 'cabs') WHERE 'cabs' = ANY(service_keys);
DELETE FROM category_config WHERE category_id IN (SELECT id FROM categories WHERE service_key = 'cabs');
DELETE FROM categories WHERE service_key = 'cabs';
DELETE FROM services WHERE key = 'cabs';

ALTER TABLE services DROP CONSTRAINT services_sold_as_check;
ALTER TABLE services ADD CONSTRAINT services_sold_as_check CHECK (sold_as IN ('product','booking','logistics'));
