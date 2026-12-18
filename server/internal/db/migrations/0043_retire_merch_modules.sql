-- 0043: heroes, page sections and theme packs are retired; their screens are Studio docs now
-- (hero_carousel and the other canonical blocks), and themes are theme_spec palette presets on a
-- doc. Tags, saved lists, campaigns (the business object), promotions, brands and ads stay.
-- (banners, store_heroes and festivals were already folded and dropped in 0030.)

-- Sponsored heroes and sponsored sections can no longer be sold: end those campaigns and turn
-- away their creatives. ad_events is append-only and points at creatives, so the rows stay.
UPDATE ad_campaigns SET status = 'ended', status_note = 'Sponsored heroes were retired (Studio blocks replace them).'
WHERE product = 'sponsored_hero' AND status NOT IN ('ended','rejected');
UPDATE ad_creatives SET status = 'rejected', status_note = 'Heroes and page sections were retired.'
WHERE kind IN ('hero','section') AND status <> 'rejected';

ALTER TABLE ad_creatives DROP COLUMN hero_id;      -- drops its CHECK and foreign key with it
ALTER TABLE ad_creatives DROP COLUMN section_id;
ALTER TABLE ad_creatives ADD CONSTRAINT ad_creatives_kind_current CHECK (kind IN ('product','store')) NOT VALID;
ALTER TABLE ad_campaigns ADD CONSTRAINT ad_campaigns_product_current CHECK (product <> 'sponsored_hero') NOT VALID;

DROP TABLE hero_items;
DROP TABLE heroes;
DROP TABLE page_sections;
DROP TABLE theme_packs;
