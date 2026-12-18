-- 0051: one pilot's own pay terms, set by an admin (base pay, distance covered, per km, extra stop,
-- route bonus). A field left out uses the vehicle's pay from the published pricing; NULL = the
-- vehicle's pay for everything.
ALTER TABLE pilots ADD COLUMN pay_terms JSONB CHECK (pay_terms IS NULL OR jsonb_typeof(pay_terms) = 'object');
