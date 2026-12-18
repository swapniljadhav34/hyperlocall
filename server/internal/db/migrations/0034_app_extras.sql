-- App extras: stock and price alerts, live share links, a waitlist for new areas, referrals, search terms.
CREATE TABLE product_alerts (
  user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  product_id UUID NOT NULL REFERENCES products(id) ON DELETE CASCADE,
  kind TEXT NOT NULL CHECK (kind IN ('stock','price')),
  zone_id BIGINT REFERENCES zones(id),
  price_paise BIGINT CHECK (price_paise >= 0), -- the best price when a price alert was set
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  sent_at TIMESTAMPTZ,
  PRIMARY KEY (user_id, product_id, kind)
);
CREATE INDEX product_alerts_open ON product_alerts (product_id) WHERE sent_at IS NULL;
CREATE TABLE share_links (
  token TEXT PRIMARY KEY CHECK (length(token) BETWEEN 16 AND 64),
  kind TEXT NOT NULL CHECK (kind IN ('parcel','order')),
  ref_id UUID NOT NULL,
  created_by UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  expires_at TIMESTAMPTZ NOT NULL,
  revoked_at TIMESTAMPTZ,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX share_links_ref ON share_links (kind, ref_id);
CREATE TABLE waitlist (
  id BIGSERIAL PRIMARY KEY,
  area TEXT NOT NULL CHECK (area ~ '^[0-9b-hjkmnp-z]{6}$'), -- geohash-6 only, never the exact point
  user_id UUID REFERENCES users(id) ON DELETE CASCADE,
  device_hash TEXT NOT NULL CHECK (length(device_hash) <= 64),
  notified_at TIMESTAMPTZ,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (area, device_hash)
);
CREATE TABLE referral_codes (
  user_id UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
  code TEXT NOT NULL UNIQUE CHECK (code ~ '^[A-Z0-9]{6,10}$'),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE referrals (
  invitee_id UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
  inviter_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  device_hash TEXT NOT NULL CHECK (length(device_hash) <= 64),
  status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','rewarded','refused')),
  reason TEXT NOT NULL DEFAULT '' CHECK (length(reason) <= 80),
  rewarded_at TIMESTAMPTZ,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CHECK (invitee_id <> inviter_id)
);
CREATE UNIQUE INDEX referrals_device ON referrals (device_hash);
CREATE INDEX referrals_inviter ON referrals (inviter_id);
CREATE TABLE search_terms_daily (
  day DATE NOT NULL,
  zone_id BIGINT NOT NULL REFERENCES zones(id),
  term TEXT NOT NULL CHECK (length(term) BETWEEN 1 AND 60),
  searches INT NOT NULL DEFAULT 0,
  devices INT NOT NULL DEFAULT 0,
  results_zero INT NOT NULL DEFAULT 0,
  PRIMARY KEY (day, zone_id, term)
);
CREATE INDEX search_terms_daily_trgm ON search_terms_daily USING gin (term gin_trgm_ops);
