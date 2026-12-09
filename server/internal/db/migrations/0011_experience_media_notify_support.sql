-- 0011: the look and content the admin manages (media, themes, tabs, banners, store heroes, texts),
-- notifications (inbox, devices, outside messages), and support (tickets, grievances, canned
-- replies, in-order chat). MASTER_PROMPT 5.4, 5.9, 5.10 and 5.3 (notify, support).

-- ---------------------------------------------------------------- media
-- Every uploaded file. Public files (catalogue, banners, heroes, tab icons, themes) are served from
-- the CDN; private files (proof photos: pickup, handover, scale, returns, claims) only to their owner
-- and support. An animation, 3D model or video always has an image fallback.
CREATE TABLE media_assets (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    kind          TEXT NOT NULL CHECK (kind IN ('image','lottie','model','video')),
    visibility    TEXT NOT NULL CHECK (visibility IN ('public','private')),
    purpose       TEXT NOT NULL CHECK (purpose ~ '^[a-z_]{2,30}$'),
    owner_type    TEXT NOT NULL CHECK (owner_type IN ('admin','partner','pilot','customer')),
    owner_id      TEXT NOT NULL CHECK (length(owner_id) BETWEEN 1 AND 64),
    store_id      UUID REFERENCES stores(id),              -- a partner's file belongs to its store
    content_type  TEXT NOT NULL,
    bytes         INT NOT NULL CHECK (bytes > 0),
    sha256        TEXT NOT NULL,
    width         INT NOT NULL DEFAULT 0,
    height        INT NOT NULL DEFAULT 0,
    blurhash      TEXT NOT NULL DEFAULT '' CHECK (length(blurhash) <= 60),
    storage_key   TEXT NOT NULL UNIQUE,                    -- the original (re-encoded) file
    variants      JSONB NOT NULL DEFAULT '{}',             -- {"96": key, "240": key, ...}
    fallback_id   UUID REFERENCES media_assets(id),
    status        TEXT NOT NULL DEFAULT 'ready' CHECK (status IN ('ready','broken','removed')),
    broken_at     TIMESTAMPTZ,
    checked_at    TIMESTAMPTZ,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (kind = 'image' OR fallback_id IS NOT NULL)
);
CREATE INDEX media_assets_owner_idx ON media_assets (owner_type, owner_id, created_at DESC);
CREATE INDEX media_assets_status_idx ON media_assets (status) WHERE status <> 'ready';

-- ---------------------------------------------------------------- themes (5.9)
-- A theme pack is data, never code: tokens plus media ids. Published packs are shown by scope,
-- schedule and city; publishing one shown to everyone needs a second admin (four eyes).
CREATE TABLE theme_packs (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name          TEXT NOT NULL CHECK (length(name) BETWEEN 2 AND 60),
    version       INT NOT NULL DEFAULT 1,
    scope         TEXT NOT NULL DEFAULT 'all' CHECK (scope IN ('all','customer','partner','pilot','admin')),
    festival      TEXT NOT NULL DEFAULT '' CHECK (length(festival) <= 60),
    is_preset     BOOLEAN NOT NULL DEFAULT FALSE,
    tokens        JSONB NOT NULL,
    assets        JSONB NOT NULL DEFAULT '{}',             -- {"splash": media id, "close_signout": media id, ...}
    status        TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','submitted','published','retired')),
    starts_at     TIMESTAMPTZ,
    ends_at       TIMESTAMPTZ,
    city_ids      BIGINT[] NOT NULL DEFAULT '{}',          -- empty = every city
    priority      INT NOT NULL DEFAULT 0,                  -- a festival pack wins over the default
    hash          TEXT NOT NULL DEFAULT '',                -- of the published manifest
    replaced_id   UUID REFERENCES theme_packs(id),         -- the pack this one replaced (one-click roll back)
    created_by    TEXT NOT NULL DEFAULT '',
    submitted_by  TEXT NOT NULL DEFAULT '',
    approved_by   TEXT NOT NULL DEFAULT '',
    published_at  TIMESTAMPTZ,
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (approved_by = '' OR approved_by <> submitted_by),  -- four eyes: two different people
    CHECK (ends_at IS NULL OR starts_at IS NULL OR ends_at > starts_at)
);
CREATE INDEX theme_packs_live_idx ON theme_packs (scope, priority DESC) WHERE status = 'published';

-- ---------------------------------------------------------------- tabs, banners, heroes, texts (5.10)
ALTER TABLE services
    ADD COLUMN icon_media_id UUID REFERENCES media_assets(id),
    ADD COLUMN tab_title_en  TEXT NOT NULL DEFAULT '' CHECK (length(tab_title_en) <= 40),
    ADD COLUMN tab_title_hi  TEXT NOT NULL DEFAULT '' CHECK (length(tab_title_hi) <= 40),
    ADD COLUMN tab_title_mr  TEXT NOT NULL DEFAULT '' CHECK (length(tab_title_mr) <= 40);

CREATE TABLE banners (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    service_key  TEXT REFERENCES services(key),             -- NULL = the home screen
    title_en     TEXT NOT NULL CHECK (length(title_en) BETWEEN 1 AND 80),
    title_hi     TEXT NOT NULL DEFAULT '' CHECK (length(title_hi) <= 80),
    title_mr     TEXT NOT NULL DEFAULT '' CHECK (length(title_mr) <= 80),
    media_id     UUID NOT NULL REFERENCES media_assets(id),
    link         TEXT NOT NULL DEFAULT '' CHECK (link ~ '^(/[a-z0-9/_-]{0,120})?$'),  -- an app route, never an outside address
    audience     TEXT NOT NULL DEFAULT 'all' CHECK (audience IN ('all','new','returning')),
    city_ids     BIGINT[] NOT NULL DEFAULT '{}',
    starts_at    TIMESTAMPTZ,
    ends_at      TIMESTAMPTZ,
    sort_order   INT NOT NULL DEFAULT 0,
    is_active    BOOLEAN NOT NULL DEFAULT TRUE,
    created_by   TEXT NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (ends_at IS NULL OR starts_at IS NULL OR ends_at > starts_at)
);
CREATE INDEX banners_tab_idx ON banners (service_key, sort_order) WHERE is_active;

-- A store proposes its hero (the picture above its products); the admin approves it.
CREATE TABLE store_heroes (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    store_id    UUID NOT NULL REFERENCES stores(id),
    media_id    UUID NOT NULL REFERENCES media_assets(id),
    headline    TEXT NOT NULL DEFAULT '' CHECK (length(headline) <= 80),
    status      TEXT NOT NULL DEFAULT 'proposed' CHECK (status IN ('proposed','approved','rejected','replaced')),
    note        TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 300),
    decided_by  TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    decided_at  TIMESTAMPTZ
);
CREATE UNIQUE INDEX store_heroes_one_live ON store_heroes (store_id) WHERE status = 'approved';
CREATE UNIQUE INDEX store_heroes_one_waiting ON store_heroes (store_id) WHERE status = 'proposed';

-- Customer-facing texts the admin may edit, in English, Hindi and Marathi.
CREATE TABLE texts (
    key         TEXT PRIMARY KEY CHECK (key ~ '^[a-z0-9_.]{2,80}$'),
    en          TEXT NOT NULL CHECK (length(en) BETWEEN 1 AND 500),
    hi          TEXT NOT NULL DEFAULT '' CHECK (length(hi) <= 500),
    mr          TEXT NOT NULL DEFAULT '' CHECK (length(mr) <= 500),
    updated_by  TEXT NOT NULL DEFAULT '',
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- ---------------------------------------------------------------- notifications
-- The inbox: every notification is kept here and pushed over the live connection first.
CREATE TABLE notifications (
    id             BIGSERIAL PRIMARY KEY,
    user_id        UUID NOT NULL REFERENCES users(id),
    app            TEXT NOT NULL CHECK (app IN ('customer','partner','pilot')),
    kind           TEXT NOT NULL CHECK (kind ~ '^[a-z_.]{2,40}$'),
    title          TEXT NOT NULL CHECK (length(title) BETWEEN 1 AND 120),
    body           TEXT NOT NULL DEFAULT '' CHECK (length(body) <= 400),
    data           JSONB NOT NULL DEFAULT '{}',
    priority       TEXT NOT NULL DEFAULT 'normal' CHECK (priority IN ('low','normal','high')),
    collapse_key   TEXT NOT NULL DEFAULT '' CHECK (length(collapse_key) <= 64),
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    delivered_at   TIMESTAMPTZ,                             -- the app confirmed it has it
    read_at        TIMESTAMPTZ,
    superseded_at  TIMESTAMPTZ                              -- a newer note with the same collapse key replaced it
);
CREATE INDEX notifications_inbox_idx ON notifications (user_id, app, id DESC);
CREATE INDEX notifications_collapse_idx ON notifications (collapse_key) WHERE collapse_key <> '';

-- Phones that may receive push messages (FCM for Android, APNs for iPhone). Optional channels.
CREATE TABLE push_devices (
    id            BIGSERIAL PRIMARY KEY,
    user_id       UUID NOT NULL REFERENCES users(id),
    app           TEXT NOT NULL CHECK (app IN ('customer','partner','pilot')),
    provider      TEXT NOT NULL CHECK (provider IN ('fcm','apns')),
    token         TEXT NOT NULL UNIQUE CHECK (length(token) BETWEEN 20 AND 400),
    last_seen_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX push_devices_user_idx ON push_devices (user_id, app);

-- Each message sent outside the app (push, WhatsApp, SMS) and what happened to it. No phone numbers.
CREATE TABLE message_log (
    id               BIGSERIAL PRIMARY KEY,
    notification_id  BIGINT REFERENCES notifications(id),
    channel          TEXT NOT NULL CHECK (channel IN ('fcm','apns','whatsapp','sms')),
    status           TEXT NOT NULL CHECK (status IN ('sent','failed','delivered','read','skipped')),
    provider_ref     TEXT NOT NULL DEFAULT '' CHECK (length(provider_ref) <= 120),
    detail           TEXT NOT NULL DEFAULT '' CHECK (length(detail) <= 300),
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX message_log_ref_idx ON message_log (channel, provider_ref) WHERE provider_ref <> '';

-- ---------------------------------------------------------------- support
CREATE TABLE support_tickets (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    code             TEXT NOT NULL UNIQUE,                   -- e.g. T7K2M9Q4, read out on calls
    user_id          UUID NOT NULL REFERENCES users(id),
    app              TEXT NOT NULL CHECK (app IN ('customer','partner','pilot')),
    order_id         UUID REFERENCES orders(id),
    category         TEXT NOT NULL CHECK (category IN ('order','payment','refund','delivery','booking','account','safety','privacy','other')),
    subject          TEXT NOT NULL CHECK (length(subject) BETWEEN 3 AND 120),
    status           TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open','waiting_customer','resolved','closed')),
    priority         TEXT NOT NULL DEFAULT 'normal' CHECK (priority IN ('normal','high')),
    assigned_to      TEXT NOT NULL DEFAULT '',
    -- A grievance (Consumer Protection (E-Commerce) Rules, 2020; DPDP) has deadlines: acknowledge
    -- within 48 hours, resolve within a month (both settings). (Lawyer)
    is_grievance     BOOLEAN NOT NULL DEFAULT FALSE,
    ack_due_at       TIMESTAMPTZ,
    resolve_due_at   TIMESTAMPTZ,
    acknowledged_at  TIMESTAMPTZ,
    resolved_at      TIMESTAMPTZ,
    overdue_alerted  BOOLEAN NOT NULL DEFAULT FALSE,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (NOT is_grievance OR (ack_due_at IS NOT NULL AND resolve_due_at IS NOT NULL))
);
CREATE INDEX support_tickets_user_idx ON support_tickets (user_id, created_at DESC);
CREATE INDEX support_tickets_queue_idx ON support_tickets (status, is_grievance, created_at);

CREATE TABLE support_messages (
    id          BIGSERIAL PRIMARY KEY,
    ticket_id   UUID NOT NULL REFERENCES support_tickets(id),
    author_type TEXT NOT NULL CHECK (author_type IN ('customer','partner','pilot','admin','system')),
    author_id   TEXT NOT NULL DEFAULT '',
    body        TEXT NOT NULL CHECK (length(body) BETWEEN 1 AND 3000),
    photo_ids   TEXT[] NOT NULL DEFAULT '{}' CHECK (cardinality(photo_ids) <= 6),
    internal    BOOLEAN NOT NULL DEFAULT FALSE,              -- a note between support staff only
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX support_messages_ticket_idx ON support_messages (ticket_id, id);
CREATE TRIGGER support_messages_append_only BEFORE UPDATE OR DELETE ON support_messages
    FOR EACH ROW EXECUTE FUNCTION refuse_history_change();

CREATE TABLE canned_replies (
    id          BIGSERIAL PRIMARY KEY,
    title       TEXT NOT NULL CHECK (length(title) BETWEEN 2 AND 80),
    body_en     TEXT NOT NULL CHECK (length(body_en) BETWEEN 2 AND 2000),
    body_hi     TEXT NOT NULL DEFAULT '' CHECK (length(body_hi) <= 2000),
    body_mr     TEXT NOT NULL DEFAULT '' CHECK (length(body_mr) <= 2000),
    is_active   BOOLEAN NOT NULL DEFAULT TRUE,
    created_by  TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Chat between the people of one live order (customer, pilot, store or professional). Phone
-- numbers typed into a message are hidden before it is saved.
CREATE TABLE order_chat (
    id          BIGSERIAL PRIMARY KEY,
    order_id    UUID NOT NULL REFERENCES orders(id),
    sender_role TEXT NOT NULL CHECK (sender_role IN ('customer','pilot','store')),
    sender_id   UUID NOT NULL REFERENCES users(id),
    body        TEXT NOT NULL CHECK (length(body) BETWEEN 1 AND 1000),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX order_chat_order_idx ON order_chat (order_id, id);
CREATE TRIGGER order_chat_append_only BEFORE UPDATE OR DELETE ON order_chat
    FOR EACH ROW EXECUTE FUNCTION refuse_history_change();

-- ---------------------------------------------------------------- the built-in theme presets (5.9)
INSERT INTO theme_packs (name, scope, is_preset, status, priority, created_by, published_at, tokens) VALUES
('Saffron & Navy', 'all', TRUE, 'published', 0, 'system', now(), '{
  "day":   {"canvas":"#E4E1DC","surface":"#F1EEE9","raised":"#FBF9F6","recess":"#D8D4CE","ink":"#1C2444","ink2":"#3A4263","muted":"#5C6280",
            "accent":"#F4741C","on_accent":"#1C2444","action_start":"#F4741C","action_end":"#F79A4E","success":"#1E7A46","warning":"#8A5A00",
            "danger":"#B3261E","sale":"#B3261E","link":"#1C4FA0"},
  "night": {"canvas":"#0E1428","surface":"#161D36","raised":"#1F2747","recess":"#0A0F1F","ink":"#F1EEE9","ink2":"#C9CCD8","muted":"#9BA1B8",
            "accent":"#F4741C","on_accent":"#1C2444","action_start":"#F4741C","action_end":"#F79A4E","success":"#5BD08A","warning":"#F2C14E",
            "danger":"#FF8A80","sale":"#FF8A80","link":"#8AB4FF"},
  "type": {"family":"Montserrat","scale":1.0}, "shape": {"radius_scale":1.0}, "depth":"studio",
  "buttons": {"style":"raised","shape":"pill","label_case":"sentence","press":"sink"}, "icons":"outline",
  "motion": {"speed":1.0,"transition":"shared_axis","spring":0.6}, "loader":"shimmer", "haptics":"light", "sound":false,
  "celebration":true, "splash": {"background":"#0E1428","seconds":1.2}}'),
('Fresh Green', 'all', TRUE, 'retired', 0, 'system', NULL, '{
  "day":   {"canvas":"#E7E4E0","surface":"#F3F1EE","raised":"#FFFFFF","recess":"#DAD6D1","ink":"#10231A","ink2":"#2E4136","muted":"#56665C",
            "accent":"#2FC873","on_accent":"#10231A","action_start":"#2FC873","action_end":"#C9E23F","success":"#1E7A46","warning":"#8A5A00",
            "danger":"#B3261E","sale":"#B3261E","link":"#1C5FA0"},
  "night": {"canvas":"#0D1A14","surface":"#14241C","raised":"#1C3026","recess":"#08120D","ink":"#EEF3EF","ink2":"#C5D1C9","muted":"#93A399",
            "accent":"#2FC873","on_accent":"#10231A","action_start":"#2FC873","action_end":"#C9E23F","success":"#5BD08A","warning":"#F2C14E",
            "danger":"#FF8A80","sale":"#FF8A80","link":"#8AB4FF"},
  "type": {"family":"Inter","scale":1.0}, "shape": {"radius_scale":1.2}, "depth":"soft",
  "buttons": {"style":"gradient","shape":"rounded","label_case":"sentence","press":"scale"}, "icons":"outline",
  "motion": {"speed":1.0,"transition":"fade","spring":0.5}, "loader":"pulse", "haptics":"light", "sound":false,
  "celebration":true, "splash": {"background":"#0D1A14","seconds":1.2}}'),
('Festival template', 'customer', TRUE, 'draft', 10, 'system', NULL, '{
  "day":   {"canvas":"#F6E7D2","surface":"#FBF1E3","raised":"#FFF9F1","recess":"#EAD7BD","ink":"#3B1408","ink2":"#5A2A17","muted":"#6E4532",
            "accent":"#C2410C","on_accent":"#FFFFFF","action_start":"#C2410C","action_end":"#9A3412","success":"#1E7A46","warning":"#8A5A00",
            "danger":"#B3261E","sale":"#B3261E","link":"#7C2D12"},
  "night": {"canvas":"#1F0D06","surface":"#2B140A","raised":"#3A1C0F","recess":"#140703","ink":"#FCEBDD","ink2":"#E9CDB8","muted":"#C2A08A",
            "accent":"#FB923C","on_accent":"#1F0D06","action_start":"#FB923C","action_end":"#F97316","success":"#5BD08A","warning":"#F2C14E",
            "danger":"#FF8A80","sale":"#FF8A80","link":"#FDBA74"},
  "type": {"family":"Montserrat","scale":1.0}, "shape": {"radius_scale":1.0}, "depth":"studio",
  "buttons": {"style":"raised","shape":"pill","label_case":"sentence","press":"sink"}, "icons":"outline",
  "motion": {"speed":1.0,"transition":"shared_axis","spring":0.6}, "loader":"shimmer", "haptics":"light", "sound":false,
  "celebration":true, "splash": {"background":"#1F0D06","seconds":1.2}}');

INSERT INTO texts (key, en, hi, mr, updated_by) VALUES
    ('home.greeting', 'What do you need today?', 'आज आपको क्या चाहिए?', 'आज तुम्हाला काय हवे आहे?', 'system'),
    ('checkout.no_hidden_charges', 'Every charge is shown before you pay.', 'भुगतान से पहले हर शुल्क दिखाया जाता है।', 'पैसे भरण्यापूर्वी प्रत्येक शुल्क दाखवले जाते.', 'system'),
    ('support.grievance_note', 'You can raise a grievance; we acknowledge it within 48 hours.', 'आप शिकायत दर्ज कर सकते हैं; हम 48 घंटे में जवाब देते हैं।', 'तुम्ही तक्रार नोंदवू शकता; आम्ही 48 तासांत प्रतिसाद देतो.', 'system');
