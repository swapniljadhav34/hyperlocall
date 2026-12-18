-- 0049: a category has a picture of its own (a public image from media_assets), set in the admin
-- console. The customer app's category tiles and the Studio's category grids show it; without one
-- they keep showing the photo of a product the category sells nearby.
ALTER TABLE categories ADD COLUMN image_id UUID REFERENCES media_assets(id);
