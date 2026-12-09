-- HyperLocall — 0028 the customer's scrap choices (S6).
-- What the customer says they have (material chips, a rough weight band, up to 3 photos), the
-- server's "you may get" range at booking time (an estimate, never a promise), the customer asking
-- the dealer to weigh again, and photos with a "money not received" dispute.
ALTER TABLE scrap_jobs
    ADD COLUMN materials          TEXT[] NOT NULL DEFAULT '{}' CHECK (cardinality(materials) <= 30),
    ADD COLUMN weight_band        TEXT NOT NULL DEFAULT '' CHECK (weight_band IN ('','up_to_10','10_25','25_50','50_100','over_100')),
    ADD COLUMN photo_ids          TEXT[] NOT NULL DEFAULT '{}' CHECK (cardinality(photo_ids) <= 3),
    ADD COLUMN estimate_min_paise BIGINT NOT NULL DEFAULT 0 CHECK (estimate_min_paise >= 0),
    ADD COLUMN estimate_max_paise BIGINT NOT NULL DEFAULT 0 CHECK (estimate_max_paise >= estimate_min_paise),
    ADD COLUMN reweigh_asked_at   TIMESTAMPTZ,
    ADD COLUMN dispute_photo_ids  TEXT[] NOT NULL DEFAULT '{}' CHECK (cardinality(dispute_photo_ids) <= 3);
