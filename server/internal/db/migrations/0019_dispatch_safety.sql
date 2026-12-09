-- 0019: dispatch and field safety (MASTER_PROMPT 5.20 step 5, DECISIONS T51).

-- ---------------------------------------------------------------- what the goods need on the road
-- goods_class: which goods must not ride together (chemicals with food or medicine; the pairs are an
-- admin setting). perishable_minutes: the longest the goods may be on the road (0 = not perishable);
-- a perishable order rides alone with a free pilot fast enough for the distance.
ALTER TABLE category_config ADD COLUMN goods_class TEXT NOT NULL DEFAULT 'general'
    CHECK (goods_class IN ('general','food','chemical','medicine'));
ALTER TABLE category_config ADD COLUMN perishable_minutes INT NOT NULL DEFAULT 0 CHECK (perishable_minutes BETWEEN 0 AND 600);

-- Fixed on the order when it is placed (later category changes apply to new baskets only):
-- allowed_vehicles: the vehicles every item's category allows (empty = any, for old orders).
ALTER TABLE orders ADD COLUMN allowed_vehicles TEXT[] NOT NULL DEFAULT '{}';
ALTER TABLE orders ADD COLUMN goods_classes TEXT[] NOT NULL DEFAULT '{}';
ALTER TABLE orders ADD COLUMN perishable_minutes INT NOT NULL DEFAULT 0 CHECK (perishable_minutes BETWEEN 0 AND 600);

-- ---------------------------------------------------------------- stores that miss or drop orders
-- nudged_at: when the store was reminded about an order it had not accepted yet.
ALTER TABLE orders ADD COLUMN nudged_at TIMESTAMPTZ;
-- When the team was last told about this store missing orders or cancelling after accepting.
ALTER TABLE stores ADD COLUMN missed_alert_at TIMESTAMPTZ;
ALTER TABLE stores ADD COLUMN cancel_flagged_at TIMESTAMPTZ;

-- ---------------------------------------------------------------- spatial indexes
CREATE INDEX IF NOT EXISTS addresses_location_idx ON addresses USING GIST (location);
CREATE INDEX IF NOT EXISTS orders_drop_location_idx ON orders USING GIST (drop_location);
CREATE INDEX IF NOT EXISTS orders_pickup_location_idx ON orders USING GIST (pickup_location) WHERE pickup_location IS NOT NULL;
CREATE INDEX IF NOT EXISTS logistics_stops_location_idx ON logistics_stops USING GIST (location);
-- The nudge and the missed-order count look for orders waiting on a store.
CREATE INDEX IF NOT EXISTS orders_waiting_accept_idx ON orders (accept_by) WHERE status = 'placed';
