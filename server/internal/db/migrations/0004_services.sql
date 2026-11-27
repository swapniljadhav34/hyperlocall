-- HyperLocall — 0004 services: groups → services → categories, the switchboard (off / testing /
-- live per city), the category set-up the admin edits, which services each store serves, and the
-- maps cache and usage counters. Services are data, not code (MASTER_PROMPT 4.2).

CREATE TABLE service_groups (
    key         TEXT PRIMARY KEY CHECK (key ~ '^[a-z_]{2,40}$'),
    name_en     TEXT NOT NULL,
    name_hi     TEXT NOT NULL DEFAULT '',
    name_mr     TEXT NOT NULL DEFAULT '',
    sort_order  INT NOT NULL DEFAULT 0
);

-- One row per service. status/city_ids/test_phones are the switchboard.
CREATE TABLE services (
    key                     TEXT PRIMARY KEY CHECK (key ~ '^[a-z_]{2,40}$'),
    group_key               TEXT NOT NULL REFERENCES service_groups(key),
    name_en                 TEXT NOT NULL CHECK (length(name_en) BETWEEN 1 AND 60),
    name_hi                 TEXT NOT NULL DEFAULT '' CHECK (length(name_hi) <= 60),
    name_mr                 TEXT NOT NULL DEFAULT '' CHECK (length(name_mr) <= 60),
    sold_as                 TEXT NOT NULL CHECK (sold_as IN ('product','booking','logistics','rental','ride')),
    fulfilled_by            TEXT NOT NULL DEFAULT '' CHECK (length(fulfilled_by) <= 120),
    accent_color            TEXT NOT NULL DEFAULT '#F4741C' CHECK (accent_color ~ '^#[0-9A-Fa-f]{6}$'),
    -- Licences each partner of this service must hold: [{"kind","label","required","note"}]. (Lawyer)
    licence_requirements    JSONB NOT NULL DEFAULT '[]',
    -- A licence the PLATFORM needs (for example a state aggregator licence for cabs). Such a
    -- service cannot be live or testing until the owner confirms the licence. (Lawyer)
    needs_platform_licence  BOOLEAN NOT NULL DEFAULT FALSE,
    platform_licence_note   TEXT NOT NULL DEFAULT '',
    licence_confirmed       BOOLEAN NOT NULL DEFAULT FALSE,
    status                  TEXT NOT NULL DEFAULT 'off' CHECK (status IN ('off','testing','live')),
    city_ids                BIGINT[] NOT NULL DEFAULT '{}',   -- live in these cities; empty = every city
    test_phones             TEXT[] NOT NULL DEFAULT '{}',     -- phones that see the service while testing
    sort_order              INT NOT NULL DEFAULT 0,
    updated_by              TEXT NOT NULL DEFAULT '',
    updated_at              TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (cardinality(test_phones) <= 50),
    CHECK (status = 'off' OR NOT needs_platform_licence OR licence_confirmed)
);

CREATE TABLE categories (
    id          BIGSERIAL PRIMARY KEY,
    service_key TEXT NOT NULL REFERENCES services(key),
    parent_id   BIGINT REFERENCES categories(id),
    key         TEXT NOT NULL UNIQUE CHECK (key ~ '^[a-z0-9_]{2,60}$'),
    name_en     TEXT NOT NULL CHECK (length(name_en) BETWEEN 1 AND 60),
    name_hi     TEXT NOT NULL DEFAULT '' CHECK (length(name_hi) <= 60),
    name_mr     TEXT NOT NULL DEFAULT '' CHECK (length(name_mr) <= 60),
    sort_order  INT NOT NULL DEFAULT 0,
    is_active   BOOLEAN NOT NULL DEFAULT TRUE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX categories_service_idx ON categories (service_key, sort_order);

-- The admin's set-up for one category (MASTER_PROMPT 3.2 sales modes, 5.16.7 returns, 6.6 layouts,
-- 6.9 service templates). A change applies to new baskets only: quotes and orders copy what they use.
CREATE TABLE category_config (
    category_id            BIGINT PRIMARY KEY REFERENCES categories(id),
    sales_mode             TEXT NOT NULL DEFAULT 'shop_wise' CHECK (sales_mode IN ('shop_wise','pooled','choose_seller','mixed')),
    layout                 TEXT NOT NULL DEFAULT 'aisle' CHECK (layout IN ('aisle','pedestal','rows','frosted')),
    allow_split            BOOLEAN NOT NULL DEFAULT FALSE,
    return_window_hours    INT NOT NULL DEFAULT 168 CHECK (return_window_hours BETWEEN 0 AND 2160),
    return_condition       TEXT NOT NULL DEFAULT 'unopened' CHECK (return_condition IN ('none','reported_at_delivery','size_or_defect','defects_only','unopened')),
    razorpay_enabled       BOOLEAN NOT NULL DEFAULT FALSE,
    cod_enabled            BOOLEAN NOT NULL DEFAULT TRUE,
    prescription_required  BOOLEAN NOT NULL DEFAULT FALSE,
    otp_to_start           BOOLEAN NOT NULL DEFAULT FALSE,
    commission_bp          INT NOT NULL DEFAULT 0 CHECK (commission_bp BETWEEN 0 AND 5000),
    max_radius_m           INT NOT NULL DEFAULT 10000 CHECK (max_radius_m BETWEEN 300 AND 50000),
    spec_template          TEXT NOT NULL DEFAULT '' CHECK (spec_template ~ '^[a-z_]{0,40}$'),
    who_can_fulfil         TEXT[] NOT NULL DEFAULT '{bicycle,bike}',
    customer_options       JSONB NOT NULL DEFAULT '{}',   -- patient, slot, helpers, who_pays, weight ...
    updated_by             TEXT NOT NULL DEFAULT '',
    updated_at             TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Which services each store serves, and how many things it has on sale in each (the catalogue keeps
-- item_count up to date). The visibility rule reads this.
CREATE TABLE store_services (
    store_id    UUID NOT NULL REFERENCES stores(id),
    service_key TEXT NOT NULL REFERENCES services(key),
    item_count  INT NOT NULL DEFAULT 0 CHECK (item_count >= 0),
    PRIMARY KEY (store_id, service_key)
);
CREATE INDEX store_services_service_idx ON store_services (service_key) WHERE item_count > 0;

-- ---------------------------------------------------------------- maps cost control
CREATE TABLE maps_cache (
    key         TEXT PRIMARY KEY,
    kind        TEXT NOT NULL,
    value       JSONB NOT NULL,
    expires_at  TIMESTAMPTZ NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX maps_cache_expiry_idx ON maps_cache (expires_at);

CREATE TABLE maps_usage (
    day    DATE NOT NULL,
    api    TEXT NOT NULL,
    calls  BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (day, api)
);

-- The admin's locality dictionary: fixes for village and area names the maps provider gets wrong.
CREATE TABLE locality_fixes (
    id         BIGSERIAL PRIMARY KEY,
    city_id    BIGINT REFERENCES cities(id),
    wrong      TEXT NOT NULL CHECK (length(wrong) BETWEEN 2 AND 80),
    correct    TEXT NOT NULL CHECK (length(correct) BETWEEN 2 AND 80),
    created_by TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (city_id, wrong)
);

-- ---------------------------------------------------------------- starting data (MASTER_PROMPT 4.2)
INSERT INTO service_groups (key, name_en, name_hi, name_mr, sort_order) VALUES
    ('retail',    'Retail & Goods',       'खरीदारी',        'खरेदी',          1),
    ('home_services', 'Home Services',    'घरेलू सेवाएँ',    'घरगुती सेवा',     2),
    ('mobility',  'Mobility & Pickups',   'पिकअप और सवारी',  'पिकअप आणि प्रवास', 3),
    ('business',  'Business & Pro',       'व्यवसाय',        'व्यवसाय',         4),
    ('health',    'Health & Community',   'स्वास्थ्य',       'आरोग्य',          5),
    ('food',      'Food',                 'खाना',           'जेवण',            6);

INSERT INTO services (key, group_key, name_en, name_hi, name_mr, sold_as, fulfilled_by, status, sort_order, needs_platform_licence, platform_licence_note, licence_requirements) VALUES
    ('essentials', 'retail', 'Essentials', 'ज़रूरी सामान', 'आवश्यक वस्तू', 'product', 'Bicycle or bike', 'live', 1, FALSE, '',
        '[{"kind":"fssai","label":"FSSAI licence or registration","required":true,"note":"Needed to sell food items"}]'),
    ('electronics', 'retail', 'Electronics & Mobiles', 'इलेक्ट्रॉनिक्स', 'इलेक्ट्रॉनिक्स', 'product', 'Bike; heavy vehicle for large items', 'live', 2, FALSE, '',
        '[{"kind":"gst_registration","label":"GST registration","required":true}]'),
    ('fashion', 'retail', 'Fashion', 'फ़ैशन', 'फॅशन', 'product', 'Bicycle or bike', 'live', 3, FALSE, '', '[]'),
    ('stationery_toys', 'retail', 'Stationery & Toys', 'स्टेशनरी और खिलौने', 'स्टेशनरी आणि खेळणी', 'product', 'Bicycle or bike', 'live', 4, FALSE, '',
        '[{"kind":"bis_toys","label":"BIS licence for toys","required":true,"note":"Toys must carry the ISI mark"}]'),
    ('home', 'retail', 'Home & More', 'घर का सामान', 'घरगुती वस्तू', 'product', 'Bike or heavy vehicle', 'live', 5, FALSE, '', '[]'),
    ('garden_farm', 'retail', 'Garden & Farm', 'बाग और खेती', 'बाग आणि शेती', 'product', 'Bike or heavy vehicle', 'testing', 6, FALSE, '',
        '[{"kind":"seed_dealer","label":"Seed dealer licence","required":false},{"kind":"fertiliser_dealer","label":"Fertiliser dealer licence","required":false},{"kind":"pesticide_dealer","label":"Pesticide dealer licence","required":false,"note":"Upload the licences for what you sell"}]'),
    ('grooming', 'home_services', 'Grooming', 'सौंदर्य सेवा', 'सौंदर्य सेवा', 'booking', 'Professional with kit', 'testing', 10, FALSE, '',
        '[{"kind":"id_proof","label":"Photo ID","required":true},{"kind":"police_verification","label":"Police verification","required":true}]'),
    ('repairs', 'home_services', 'Repairs', 'मरम्मत', 'दुरुस्ती', 'booking', 'Technician', 'testing', 11, FALSE, '',
        '[{"kind":"id_proof","label":"Photo ID","required":true},{"kind":"police_verification","label":"Police verification","required":true}]'),
    ('pet_care', 'home_services', 'Pet Care', 'पालतू देखभाल', 'पाळीव प्राणी', 'booking', 'Bike pilot or visiting vet', 'off', 12, FALSE, '',
        '[{"kind":"vet_registration","label":"Veterinary registration","required":true}]'),
    ('parcel', 'mobility', 'Parcel', 'पार्सल', 'पार्सल', 'logistics', 'Bicycle or bike', 'live', 20, FALSE, '', '[]'),
    ('transport', 'mobility', 'Transport & Shifting', 'सामान ढुलाई', 'सामान वाहतूक', 'logistics', 'Three-wheeler or mini truck', 'testing', 21, FALSE, '', '[]'),
    ('scrap', 'mobility', 'Scrap & Junk', 'कबाड़', 'भंगार', 'logistics', 'Three-wheeler or loader', 'off', 22, FALSE, '',
        '[{"kind":"weighing_scale","label":"Verified weighing scale (Legal Metrology)","required":true},{"kind":"ewaste_authorisation","label":"Authorised e-waste recycler","required":false}]'),
    ('cabs', 'mobility', 'Cabs', 'कैब', 'कॅब', 'ride', 'Driver', 'off', 23, TRUE, 'State aggregator licence under the Motor Vehicle Aggregator Guidelines 2025', '[]'),
    ('printing', 'business', 'Printing', 'प्रिंटिंग', 'प्रिंटिंग', 'product', 'Bicycle or bike', 'live', 30, FALSE, '', '[]'),
    ('legal_docs', 'business', 'Legal & Docs', 'कानूनी दस्तावेज़', 'कायदेशीर कागदपत्रे', 'booking', 'Agent', 'off', 31, FALSE, '',
        '[{"kind":"advocate_or_notary","label":"Advocate or notary registration","required":true}]'),
    ('events_rental', 'business', 'Events & Rental', 'किराये का सामान', 'भाड्याचे सामान', 'rental', 'Heavy vehicle', 'off', 32, FALSE, '', '[]'),
    ('healthcare', 'health', 'Healthcare', 'स्वास्थ्य सेवा', 'आरोग्य सेवा', 'product', 'Bike pilot, nurse, collector', 'off', 40, FALSE, '',
        '[{"kind":"drug_licence","label":"Retail drug licence","required":true},{"kind":"pharmacist_registration","label":"Registered pharmacist","required":true}]'),
    ('community', 'health', 'Community', 'समुदाय', 'समुदाय', 'booking', 'Coordinator and supplies pilot', 'off', 41, FALSE, '', '[]'),
    ('food', 'food', 'Food', 'खाना', 'जेवण', 'product', 'Bike', 'off', 50, FALSE, '',
        '[{"kind":"fssai","label":"FSSAI licence or registration","required":true}]');

-- Starting categories for the live services, with layouts from the reference images (6.6) and the
-- return windows from 5.16.7. The admin edits all of this.
INSERT INTO categories (service_key, key, name_en, name_hi, name_mr, sort_order) VALUES
    ('essentials', 'groceries', 'Groceries', 'किराना', 'किराणा', 1),
    ('essentials', 'fruits_veg', 'Fruits & Vegetables', 'फल और सब्ज़ियाँ', 'फळे आणि भाज्या', 2),
    ('essentials', 'dairy_bread', 'Dairy, Bread & Eggs', 'दूध, ब्रेड और अंडे', 'दूध, ब्रेड आणि अंडी', 3),
    ('essentials', 'daily_needs', 'Daily Needs', 'रोज़ की ज़रूरतें', 'रोजच्या गरजा', 4),
    ('electronics', 'mobiles', 'Mobiles', 'मोबाइल', 'मोबाइल', 1),
    ('electronics', 'laptops', 'Laptops & Tablets', 'लैपटॉप और टैबलेट', 'लॅपटॉप आणि टॅबलेट', 2),
    ('electronics', 'audio', 'Audio', 'ऑडियो', 'ऑडिओ', 3),
    ('electronics', 'accessories', 'Accessories', 'एक्सेसरीज़', 'अॅक्सेसरीज', 4),
    ('electronics', 'appliances', 'Home Appliances', 'घरेलू उपकरण', 'घरगुती उपकरणे', 5),
    ('fashion', 'clothes', 'Clothes', 'कपड़े', 'कपडे', 1),
    ('fashion', 'footwear', 'Footwear', 'जूते-चप्पल', 'पादत्राणे', 2),
    ('stationery_toys', 'stationery', 'Stationery', 'स्टेशनरी', 'स्टेशनरी', 1),
    ('stationery_toys', 'toys', 'Toys', 'खिलौने', 'खेळणी', 2),
    ('home', 'kitchen', 'Kitchen & Dining', 'रसोई', 'स्वयंपाकघर', 1),
    ('home', 'decor', 'Home Decor', 'सजावट', 'सजावट', 2),
    ('printing', 'print_documents', 'Print Documents', 'दस्तावेज़ प्रिंट', 'कागदपत्रे प्रिंट', 1),
    ('printing', 'print_photos', 'Print Photos', 'फ़ोटो प्रिंट', 'फोटो प्रिंट', 2),
    ('parcel', 'parcel_send', 'Send a Parcel', 'पार्सल भेजें', 'पार्सल पाठवा', 1),
    ('transport', 'goods_shifting', 'Goods & Shifting', 'सामान शिफ़्टिंग', 'सामान स्थलांतर', 1);

INSERT INTO category_config (category_id, layout, return_window_hours, return_condition, razorpay_enabled, spec_template, who_can_fulfil)
SELECT id,
    CASE WHEN key IN ('mobiles','laptops','audio','accessories','appliances') THEN 'pedestal'
         WHEN key = 'footwear' THEN 'rows'
         WHEN key IN ('clothes','stationery','toys','kitchen','decor') THEN 'frosted'
         ELSE 'aisle' END,
    CASE WHEN key IN ('groceries','fruits_veg','dairy_bread','daily_needs','print_documents','print_photos','parcel_send','goods_shifting') THEN 0 ELSE 168 END,
    CASE WHEN key IN ('groceries','fruits_veg','dairy_bread','daily_needs') THEN 'reported_at_delivery'
         WHEN key IN ('print_documents','print_photos','parcel_send','goods_shifting') THEN 'none'
         WHEN key IN ('clothes','footwear') THEN 'size_or_defect'
         WHEN key IN ('mobiles','laptops','audio','accessories','appliances') THEN 'defects_only'
         ELSE 'unopened' END,
    key IN ('mobiles','laptops','audio','appliances'),
    CASE WHEN key IN ('mobiles','laptops') THEN 'electronics_full'
         WHEN key IN ('audio','accessories','appliances') THEN 'electronics_basic'
         WHEN key IN ('clothes','footwear') THEN 'fashion'
         WHEN key = 'toys' THEN 'toys'
         WHEN key IN ('stationery','kitchen','decor') THEN 'general'
         ELSE '' END,
    CASE WHEN key IN ('appliances','goods_shifting') THEN '{bike,three_wheeler,mini_truck}'::text[] ELSE '{bicycle,bike}'::text[] END
FROM categories;
