-- Signals: what people see, tap and add, kept private; smart lists use it now, ranking models later.
ALTER TABLE users ADD COLUMN personalise BOOLEAN; -- NULL: not chosen, the setting signals.personalise_default decides
CREATE TABLE signal_events (
  at TIMESTAMPTZ NOT NULL DEFAULT now(),
  kind TEXT NOT NULL CHECK (kind IN ('seen','click','add','remove','wishlist','search','perf')),
  device_hash TEXT NOT NULL DEFAULT '' CHECK (length(device_hash) <= 64),
  user_hash TEXT NOT NULL DEFAULT '' CHECK (length(user_hash) <= 64),
  zone_id BIGINT,
  serve_id TEXT NOT NULL DEFAULT '' CHECK (length(serve_id) <= 32),
  page TEXT NOT NULL DEFAULT '' CHECK (length(page) <= 20),
  ref TEXT NOT NULL DEFAULT '' CHECK (length(ref) <= 64),
  block_id TEXT NOT NULL DEFAULT '' CHECK (length(block_id) <= 40),
  piece TEXT NOT NULL DEFAULT '' CHECK (length(piece) <= 16),
  product_id UUID,
  store_id UUID,
  position SMALLINT CHECK (position BETWEEN 0 AND 999),
  price_paise BIGINT CHECK (price_paise >= 0),
  discount_bp INT CHECK (discount_bp BETWEEN 0 AND 10000),
  sponsored BOOLEAN NOT NULL DEFAULT false,
  name TEXT NOT NULL DEFAULT '' CHECK (length(name) <= 60),
  value INT,
  net TEXT NOT NULL DEFAULT 'ok' CHECK (net IN ('ok','slow','offline')),
  build TEXT NOT NULL DEFAULT '' CHECK (length(build) <= 20)
) PARTITION BY RANGE (at);
CREATE TABLE signal_events_default PARTITION OF signal_events DEFAULT;
CREATE INDEX signal_events_at ON signal_events (at);
CREATE INDEX signal_events_serve ON signal_events (serve_id, product_id) WHERE serve_id <> '';
DO $$
DECLARE d DATE;
BEGIN
  FOR i IN 0..3 LOOP
    d := (now() AT TIME ZONE 'UTC')::date + i;
    EXECUTE format('CREATE TABLE signal_events_%s PARTITION OF signal_events FOR VALUES FROM (%L) TO (%L)',
      to_char(d, 'YYYYMMDD'), d::timestamp AT TIME ZONE 'UTC', (d + 1)::timestamp AT TIME ZONE 'UTC');
  END LOOP;
END $$;
CREATE TABLE product_stats_daily (
  day DATE NOT NULL,
  zone_id BIGINT NOT NULL REFERENCES zones(id),
  product_id UUID NOT NULL REFERENCES products(id) ON DELETE CASCADE,
  seen INT NOT NULL DEFAULT 0,
  clicks INT NOT NULL DEFAULT 0,
  adds INT NOT NULL DEFAULT 0,
  orders INT NOT NULL DEFAULT 0,
  PRIMARY KEY (day, zone_id, product_id)
);
CREATE INDEX product_stats_daily_zone ON product_stats_daily (zone_id, day DESC);
CREATE TABLE block_stats_daily (
  day DATE NOT NULL,
  page TEXT NOT NULL,
  ref TEXT NOT NULL DEFAULT '',
  block_id TEXT NOT NULL,
  seen INT NOT NULL DEFAULT 0,
  clicks INT NOT NULL DEFAULT 0,
  adds INT NOT NULL DEFAULT 0,
  PRIMARY KEY (page, ref, block_id, day)
);
CREATE TABLE product_pairs (
  product_id UUID NOT NULL REFERENCES products(id) ON DELETE CASCADE,
  other_id UUID NOT NULL REFERENCES products(id) ON DELETE CASCADE,
  orders INT NOT NULL CHECK (orders >= 1),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (product_id, other_id)
);
CREATE TABLE user_affinity (
  user_hash TEXT NOT NULL CHECK (length(user_hash) <= 64),
  kind TEXT NOT NULL CHECK (kind IN ('category','brand')),
  ref_id BIGINT NOT NULL,
  score_x1000 INT NOT NULL,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (user_hash, kind, ref_id)
);
