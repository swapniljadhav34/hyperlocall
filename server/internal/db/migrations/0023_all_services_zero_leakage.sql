-- 0023: all 18 services and the strict "off = completely invisible" switchboard (STATUS S1).
--
--   * no rentals anywhere: the events_rental service is removed and 'rental' is no longer a way to sell;
--   * modes are 'transactional' (orders in the app) or 'directory_lead_gen' (contact only);
--   * testing reaches only allow-listed phones, stores, pilots or zones (geofences);
--   * starting categories for every service, so each of the 18 can be switched on;
--   * wishlist, a preferred professional on bookings, return-pickup legs and parcel RTO pay;
--   * prescriptions move to their own "health" schema with their own key and access log (DPDP);
--   * a log of PII-scrubbed exports to R2 for future offline model training.

-- ---------------------------------------------------------------- no rentals
DELETE FROM banners WHERE service_key = 'events_rental';
DELETE FROM store_services WHERE service_key = 'events_rental';
DELETE FROM category_config WHERE category_id IN (SELECT id FROM categories WHERE service_key = 'events_rental');
DELETE FROM categories WHERE service_key = 'events_rental';
DELETE FROM services WHERE key = 'events_rental';
ALTER TABLE services DROP CONSTRAINT services_sold_as_check;
ALTER TABLE services ADD CONSTRAINT services_sold_as_check CHECK (sold_as IN ('product','booking','logistics','ride'));

-- ---------------------------------------------------------------- modes
ALTER TABLE services DROP CONSTRAINT services_mode_check;
UPDATE services SET mode = CASE mode WHEN 'directory' THEN 'directory_lead_gen' ELSE 'transactional' END;
ALTER TABLE services ALTER COLUMN mode SET DEFAULT 'transactional';
ALTER TABLE services ADD CONSTRAINT services_mode_check CHECK (mode IN ('transactional','directory_lead_gen'));
-- directory_allowed: the service may be run as a directory (listed businesses, contact only).
-- Platform-run logistics (parcel, transport) have no business to call, so they never are.
ALTER TABLE services ADD COLUMN directory_allowed BOOLEAN NOT NULL DEFAULT FALSE;
UPDATE services SET directory_allowed = TRUE WHERE key NOT IN ('parcel','transport');
ALTER TABLE services ADD CONSTRAINT services_directory_allowed CHECK (mode = 'transactional' OR directory_allowed);

-- ---------------------------------------------------------------- testing allow-lists
-- In testing a service is seen only by: listed customer phones, customers inside a listed zone,
-- listed stores (partner app) and listed pilots (job offers). An empty store or pilot list means
-- any approved store or pilot may fulfil the testers' orders; an empty phone and zone list means no
-- customer sees it.
ALTER TABLE services
    ADD COLUMN test_store_ids UUID[] NOT NULL DEFAULT '{}' CHECK (cardinality(test_store_ids) <= 100),
    ADD COLUMN test_pilot_ids UUID[] NOT NULL DEFAULT '{}' CHECK (cardinality(test_pilot_ids) <= 100),
    ADD COLUMN test_zone_ids  BIGINT[] NOT NULL DEFAULT '{}' CHECK (cardinality(test_zone_ids) <= 100);

-- ---------------------------------------------------------------- starting categories for every service
INSERT INTO categories (service_key, key, name_en, name_hi, name_mr, sort_order) VALUES
    ('garden_farm', 'seeds_plants', 'Seeds & Plants', 'बीज और पौधे', 'बियाणे आणि रोपे', 1),
    ('garden_farm', 'fertilisers', 'Fertilisers & Crop Care', 'खाद और फसल देखभाल', 'खते आणि पीक संरक्षण', 2),
    ('garden_farm', 'farm_tools', 'Garden & Farm Tools', 'बागवानी औज़ार', 'बाग आणि शेती अवजारे', 3),
    ('healthcare', 'prescription_medicines', 'Prescription Medicines', 'पर्चे वाली दवाइयाँ', 'प्रिस्क्रिप्शन औषधे', 1),
    ('healthcare', 'otc_health', 'Health & Wellness', 'स्वास्थ्य और देखभाल', 'आरोग्य आणि निगा', 2),
    ('food', 'meals', 'Meals', 'खाना', 'जेवण', 1),
    ('food', 'snacks_sweets', 'Snacks & Sweets', 'नाश्ता और मिठाई', 'नाश्ता आणि मिठाई', 2),
    ('community', 'community_supplies', 'Community Supplies', 'सामुदायिक सामान', 'सामुदायिक साहित्य', 2),
    ('cabs', 'cab_ride', 'Cab Ride', 'कैब सवारी', 'कॅब प्रवास', 1),
    ('pet_care', 'pet_vet_visit', 'Vet Visit', 'पशु डॉक्टर विज़िट', 'पशुवैद्य भेट', 2),
    ('grooming', 'home_grooming', 'Grooming at Home', 'घर पर ग्रूमिंग', 'घरी ग्रूमिंग', 2),
    ('legal_docs', 'legal_advice', 'Advocate Consultation', 'वकील से सलाह', 'वकील सल्ला', 2),
    ('transport', 'house_shifting', 'House Shifting', 'घर शिफ़्टिंग', 'घर स्थलांतर', 2)
ON CONFLICT (key) DO NOTHING;

INSERT INTO category_config (category_id, layout, return_window_hours, return_condition, prescription_required, otp_to_start, goods_class,
    perishable_minutes, who_can_fulfil)
SELECT id,
    CASE WHEN key IN ('seeds_plants','fertilisers','farm_tools','otc_health','community_supplies') THEN 'aisle' ELSE 'rows' END,
    CASE WHEN key IN ('farm_tools') THEN 168 ELSE 0 END,
    CASE WHEN key IN ('farm_tools') THEN 'defects_only'
         WHEN key IN ('seeds_plants','fertilisers','prescription_medicines','otc_health','meals','snacks_sweets','community_supplies') THEN 'reported_at_delivery'
         ELSE 'none' END,
    key = 'prescription_medicines',
    key IN ('pet_vet_visit','home_grooming','legal_advice'),
    CASE WHEN key IN ('meals','snacks_sweets') THEN 'food' WHEN key = 'fertilisers' THEN 'chemical'
         WHEN key IN ('prescription_medicines','otc_health') THEN 'medicine' ELSE 'general' END,
    CASE WHEN key = 'meals' THEN 45 ELSE 0 END,
    CASE WHEN key IN ('farm_tools','house_shifting') THEN '{bike,three_wheeler,mini_truck}'::text[]
         WHEN key IN ('pet_vet_visit','home_grooming','legal_advice') THEN '{professional}'::text[]
         WHEN key = 'cab_ride' THEN '{bike}'::text[]
         ELSE '{bicycle,bike}'::text[] END
FROM categories c
WHERE key IN ('seeds_plants','fertilisers','farm_tools','prescription_medicines','otc_health','meals','snacks_sweets','community_supplies',
              'cab_ride','pet_vet_visit','home_grooming','legal_advice','house_shifting')
  AND NOT EXISTS (SELECT 1 FROM category_config g WHERE g.category_id = c.id);

-- ---------------------------------------------------------------- wishlist
-- Saved products. Reading the list hides any product whose service is not shown to this customer
-- here (off, testing for others, or not in this city), so a hidden service never leaks.
CREATE TABLE wishlist_items (
    user_id     UUID NOT NULL REFERENCES users(id),
    product_id  UUID NOT NULL REFERENCES products(id),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, product_id)
);
CREATE INDEX wishlist_items_user_idx ON wishlist_items (user_id, created_at DESC);

-- ---------------------------------------------------------------- choose a professional
-- The customer may ask for a professional they liked. The business is asked to send them; if that
-- person is busy or gone, the business may send someone else (the customer is told who comes).
ALTER TABLE bookings ADD COLUMN preferred_pro_id UUID REFERENCES partner_staff(id);

-- ---------------------------------------------------------------- return pickups and parcel RTO
-- A return pickup is a leg of its own: a pilot claims it, collects with the customer's code, and
-- hands it over at the store with the store's Return OTP. Pilot pay is direct (DECISIONS):
--   store fault (wrong, damaged, defective, missing part): the store pays on the Return OTP;
--   customer's choice (size, changed mind): the customer pays at pickup.
-- Return legs never hold or use pilot dispatch tokens.
ALTER TABLE returns
    ADD COLUMN pilot_id             UUID REFERENCES pilots(user_id),
    ADD COLUMN pilot_pay_paise      BIGINT NOT NULL DEFAULT 0 CHECK (pilot_pay_paise >= 0),
    ADD COLUMN pilot_payer          TEXT NOT NULL DEFAULT '' CHECK (pilot_payer IN ('','store','customer')),
    ADD COLUMN claimed_at           TIMESTAMPTZ,
    ADD COLUMN handover_code_sealed TEXT NOT NULL DEFAULT '',
    ADD COLUMN handover_code_tries  INT NOT NULL DEFAULT 0,
    ADD COLUMN at_store_at          TIMESTAMPTZ;
ALTER TABLE returns DROP CONSTRAINT returns_status_check;
ALTER TABLE returns ADD CONSTRAINT returns_status_check CHECK (status IN ('needs_review','approved','picked_up','at_store','accepted','disputed',
    'refunded','rejected','cancelled'));
CREATE INDEX returns_waiting_pilot_idx ON returns (created_at) WHERE status = 'approved' AND pilot_id IS NULL;

-- Parcel RTO: the receiver cannot be reached or refuses, so the pilot takes the parcel back to the
-- sender, who gives the RTO code. The sender pays the pilot the RTO fee directly.
ALTER TABLE orders DROP CONSTRAINT orders_status_check;
ALTER TABLE orders ADD CONSTRAINT orders_status_check CHECK (status IN ('payment_pending','placed','accepted','packing','ready','started',
    'picked_up','arriving','delivered','rated','settled','cancelled','returned_to_store','returning_to_sender','returned_to_sender'));
ALTER TABLE logistics_jobs ADD COLUMN rto_reason TEXT NOT NULL DEFAULT '' CHECK (rto_reason IN ('','receiver_unreachable','receiver_refused','address_wrong'));

-- Direct pilot dues gain the two return reasons; a due may name its return (one per return).
ALTER TABLE pilot_direct_dues DROP CONSTRAINT pilot_direct_dues_reason_check;
ALTER TABLE pilot_direct_dues ADD CONSTRAINT pilot_direct_dues_reason_check
    CHECK (reason IN ('free_delivery','trip_back','cancelled_ride','return_pickup','rto'));
ALTER TABLE pilot_direct_dues ADD COLUMN return_id UUID REFERENCES returns(id);
DROP INDEX pilot_direct_dues_once;
CREATE UNIQUE INDEX pilot_direct_dues_once ON pilot_direct_dues (order_id, reason) WHERE return_id IS NULL;
CREATE UNIQUE INDEX pilot_direct_dues_once_per_return ON pilot_direct_dues (return_id) WHERE return_id IS NOT NULL;

-- ---------------------------------------------------------------- prescriptions: their own store (DPDP)
-- Health data is kept apart from identity (KYC) data: its own schema (granted separately), sealed
-- with HEALTH_ENCRYPTION_KEY (a different key from SENSITIVE_ENCRYPTION_KEY), its own append-only
-- access log, and erasable by the customer (the sealed file is wiped; the bare record stays for the
-- orders that used it). (Lawyer: retention period)
CREATE SCHEMA health;

CREATE TABLE health.prescriptions (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id        UUID NOT NULL REFERENCES users(id),
    content_type   TEXT NOT NULL CHECK (content_type IN ('application/pdf','image/jpeg','image/png')),
    size_bytes     INT NOT NULL CHECK (size_bytes BETWEEN 0 AND 6000000),
    sha256         TEXT NOT NULL,
    sealed         BYTEA,                                  -- NULL once erased
    patient_label  TEXT NOT NULL DEFAULT '' CHECK (length(patient_label) <= 60),  -- "Self", "Mother" (no medical details)
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    erased_at      TIMESTAMPTZ,
    CHECK ((erased_at IS NULL) = (sealed IS NOT NULL))
);
CREATE INDEX prescriptions_user_idx ON health.prescriptions (user_id, created_at DESC);

-- A pharmacist's decision on a prescription for one order.
CREATE TABLE health.prescription_reviews (
    id               BIGSERIAL PRIMARY KEY,
    prescription_id  UUID NOT NULL REFERENCES health.prescriptions(id),
    order_id         UUID NOT NULL REFERENCES orders(id),
    store_id         UUID NOT NULL REFERENCES stores(id),
    reviewer_user_id UUID NOT NULL REFERENCES users(id),
    pharmacist_reg   TEXT NOT NULL CHECK (length(pharmacist_reg) BETWEEN 3 AND 40),
    decision         TEXT NOT NULL CHECK (decision IN ('approved','rejected')),
    note             TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 300),
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (order_id)
);

CREATE TABLE health.access_log (
    id               BIGSERIAL PRIMARY KEY,
    prescription_id  UUID NOT NULL REFERENCES health.prescriptions(id),
    actor_type       TEXT NOT NULL,
    actor_id         TEXT NOT NULL,
    reason           TEXT NOT NULL DEFAULT '',
    ip               TEXT NOT NULL DEFAULT '',
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX health_access_log_rx_idx ON health.access_log (prescription_id, created_at DESC);
CREATE TRIGGER health_access_log_append_only BEFORE UPDATE OR DELETE ON health.access_log
    FOR EACH ROW EXECUTE FUNCTION refuse_history_change();

-- Orders of medicines that need a prescription carry it; bookings point at the new store too.
ALTER TABLE orders ADD COLUMN prescription_id UUID REFERENCES health.prescriptions(id);
ALTER TABLE orders ADD COLUMN prescription_status TEXT NOT NULL DEFAULT '' CHECK (prescription_status IN ('','pending','approved','rejected'));
ALTER TABLE bookings DROP CONSTRAINT bookings_prescription_doc_id_fkey;
UPDATE bookings SET prescription_doc_id = NULL WHERE prescription_doc_id IS NOT NULL;  -- pre-launch: none were real
ALTER TABLE bookings ADD CONSTRAINT bookings_prescription_fk FOREIGN KEY (prescription_doc_id) REFERENCES health.prescriptions(id);

-- ---------------------------------------------------------------- ML training exports (offline, later)
-- Each run writes PII-scrubbed operational data (no names, phones, addresses, exact points or free
-- text) to private R2 storage. Nothing here is used by an AI service at run time.
CREATE TABLE ml_export_runs (
    id          BIGSERIAL PRIMARY KEY,
    dataset     TEXT NOT NULL CHECK (dataset IN ('orders','stock_velocity','etas','media_meta')),
    day         DATE NOT NULL,
    rows        INT NOT NULL DEFAULT 0 CHECK (rows >= 0),
    storage_key TEXT NOT NULL DEFAULT '',
    status      TEXT NOT NULL DEFAULT 'done' CHECK (status IN ('done','failed')),
    detail      TEXT NOT NULL DEFAULT '' CHECK (length(detail) <= 300),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (dataset, day)
);

-- ---------------------------------------------------------------- directory contact (lead generation)
-- The business's own public contact for directory listings (never the owner's sign-in phone). A
-- store is listed in a directory_lead_gen service only after it sets one.
ALTER TABLE stores ADD COLUMN contact_phone TEXT NOT NULL DEFAULT '' CHECK (contact_phone = '' OR contact_phone ~ '^\+91[6-9][0-9]{9}$');
ALTER TABLE stores ADD COLUMN contact_whatsapp BOOLEAN NOT NULL DEFAULT FALSE;
-- Directory leads are counted (no personal data kept): how many people tapped Call or WhatsApp.
CREATE TABLE directory_leads (
    store_id  UUID NOT NULL REFERENCES stores(id),
    day       DATE NOT NULL DEFAULT current_date,
    channel   TEXT NOT NULL CHECK (channel IN ('call','whatsapp')),
    taps      INT NOT NULL DEFAULT 0 CHECK (taps >= 0),
    PRIMARY KEY (store_id, day, channel)
);
