-- 0050: a coupon can be listed for customers (the app's Offers tab). Off by default, so a private or
-- targeted code never shows unless the admin lists it.
ALTER TABLE coupons ADD COLUMN is_listed BOOLEAN NOT NULL DEFAULT FALSE;
