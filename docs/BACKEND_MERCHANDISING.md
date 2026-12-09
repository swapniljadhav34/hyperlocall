# HyperLocall backend: merchandising, store heroes, promotions and sorting

Scope: **backend only** (Go `server/`, Postgres).
It covers:

- Each store's own hero carousel and cards.
- Heroes that carry products and link to a `#hashtag` search.
- Category and store listings that sort and filter by newest, on promotion and on discount.
- Promotions, campaigns, brand-funded offers and ad slots.

Money is `int64` paise and rates are basis points. The server prices everything.
`(CA)` and `(Lawyer)` mark values that must be stored as admin settings, never as constants.

---

## What exists today (reuse, do not duplicate)

| Table / package | Today | Change |
|---|---|---|
| `banners` (0011) | Platform image banners on home or a service; audience, city, schedule | Fold into the new `heroes` table. Copy rows in migration; old endpoints become aliases. |
| `store_heroes` (0011) | One cover image per store, admin approves | Fold into `heroes` with `scope='store'`. |
| `store_offers` (0006) | Store percent or flat discount on chosen products, admin approves | Fold into `promotions`. |
| `coupons`, `coupon_uses` (0006) | Platform codes with funding split | Keep. Coupons stay code-based; `promotions` are automatic. |
| `festivals` (0006) | Name, greeting and dates | Becomes a kind of `campaigns` row. |
| `offers` (0005) | A store's price, MRP and stock for one product | Keep. This is the base price for every calculation. |
| `brands`, `products.style_group`, `products.variant` | Brand and variants | Keep. Used for brand pages and variant pickers. |
| `search_synonyms` | Hindi/Marathi spelling to English | Keep. Tags are separate. |
| `experience` package | `/v1/experience`, `/v1/tabs/{key}/feed`, CMS routes | New home and store composition lives here. |

New migration: `0030_merchandising.sql` (never edit applied migrations).

---

## Concepts

| Term | Meaning |
|---|---|
| **Hero** | A large visual card in a carousel. It has an image or video, a headline, and a target. The target can be product list, a tag, a category, a store, a brand or a campaign. |
| **Hero item** | A product pinned inside a hero. It shows as a mini card on the hero, and has an ADD button. |
| **Tag** | A `#hashtag` (for example `#monsoon`, `#protein`, `#diwali_gifts`) attached to products. Searching `#monsoon` lists the tagged products. |
| **Section** | One block on a store page or home page: hero carousel, product rail, deal card, category grid, collection or note. A page is an ordered list of sections. |
| **Promotion** | An automatic price reduction. It needs no code from the customer. |
| **Campaign** | A named, scheduled umbrella over heroes, promotions, tags and notifications (for example "Diwali Sale"). |
| **Effective price** | The price the customer pays before coupons: the offer price minus the best eligible promotion. The server computes it. |

---

## Heroes (platform, service, category, store, brand)

### Tables

```sql
CREATE TABLE heroes (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    scope          TEXT NOT NULL CHECK (scope IN ('home','service','category','store','brand','campaign')),
    service_key    TEXT REFERENCES services(key),      -- required for scope service/category; also used for switchboard filtering
    category_id    BIGINT REFERENCES categories(id),   -- scope = category
    store_id       UUID REFERENCES stores(id),         -- scope = store (the store's own carousel)
    brand_id       BIGINT REFERENCES brands(id),       -- scope = brand, or the sponsor of a sponsored hero
    campaign_id    UUID REFERENCES campaigns(id),
    layout         TEXT NOT NULL CHECK (layout IN ('image','image_products','product_spotlight','video','countdown_deal')),
    headline_en    TEXT NOT NULL CHECK (length(headline_en) BETWEEN 1 AND 60),
    headline_hi    TEXT NOT NULL DEFAULT '',
    headline_mr    TEXT NOT NULL DEFAULT '',
    subline_en     TEXT NOT NULL DEFAULT '' CHECK (length(subline_en) <= 90),
    cta_en         TEXT NOT NULL DEFAULT '' CHECK (length(cta_en) <= 20),   -- "Shop now"
    media_id       UUID NOT NULL REFERENCES media_assets(id),              -- approved, original art only
    bg_token       TEXT NOT NULL DEFAULT '',                               -- theme colour token, not a raw hex
    target_kind    TEXT NOT NULL CHECK (target_kind IN ('items','tag','category','store','brand','campaign','search')),
    target_ref     TEXT NOT NULL DEFAULT '',                               -- tag slug, id or search text by target_kind
    audience       TEXT NOT NULL DEFAULT 'all' CHECK (audience IN ('all','new','returning','lapsed')),
    city_ids       BIGINT[] NOT NULL DEFAULT '{}',
    zone_ids       BIGINT[] NOT NULL DEFAULT '{}',
    starts_at      TIMESTAMPTZ,
    ends_at        TIMESTAMPTZ,
    sort_order     INT NOT NULL DEFAULT 0,
    is_sponsored   BOOLEAN NOT NULL DEFAULT FALSE,                        -- forces the "Ad" label in the API
    status         TEXT NOT NULL DEFAULT 'draft'
                   CHECK (status IN ('draft','proposed','approved','rejected','paused','ended')),
    status_note    TEXT NOT NULL DEFAULT '',
    created_by     TEXT NOT NULL,
    decided_by     TEXT NOT NULL DEFAULT '',
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (ends_at IS NULL OR starts_at IS NULL OR ends_at > starts_at),
    CHECK (scope <> 'store' OR store_id IS NOT NULL),
    CHECK (layout <> 'countdown_deal' OR ends_at IS NOT NULL)            -- countdowns only to a real end time
);

CREATE TABLE hero_items (
    hero_id     UUID NOT NULL REFERENCES heroes(id) ON DELETE CASCADE,
    product_id  UUID NOT NULL REFERENCES products(id),
    position    INT NOT NULL DEFAULT 0,
    badge_en    TEXT NOT NULL DEFAULT '' CHECK (length(badge_en) <= 20),  -- "New", "Bestseller"; never "% OFF" (computed)
    PRIMARY KEY (hero_id, product_id)
);
```

### Rules
- **Store carousel:** a store owner or manager proposes heroes for their own store only (`scope='store'`, `store_id` = their store).
  - The admin approves them. An admin setting `merch.store_hero_auto_approve_rating` can let trusted stores skip approval.
  - At most `merch.store_hero_max` live heroes per store (admin setting, default 5).
- **Hero items** in a store hero must be products the store actively sells (`offers.is_active`, stock > 0). When an item sells out, the API skips it. When all items are gone, the hero hides.
- **Price, discount and stock** are never stored on a hero. The API computes them from offers and promotions at read time.
- **Sponsored heroes** (`is_sponsored`) always return `"sponsored": true` with an "Ad" label field (ASCI rules and CCPA dark-pattern guidelines **(Lawyer)**). Billing is under Ad slots.
- **Switchboard:** a hero is dropped server-side when any of these is `off` for the caller:
  - its `service_key`;
  - its category's service;
  - its store's services;
  - every one of its items' services.

### Read API (customer)

| Route | Returns |
|---|---|
| `GET /v1/heroes?slot=home` | Home carousel for the caller's city and zone |
| `GET /v1/heroes?slot=service:{key}` / `category:{id}` / `brand:{id}` | That page's carousel |
| `GET /v1/stores/{id}/page` | The store page: header, heroes and resolved sections |
| `GET /v1/heroes/{id}` | The hero landing page: hero plus its full product list (cursor-paged), sortable by the sort keys under Sorting and filtering |

Hero response shape:
```json
{
  "id": "…", "layout": "image_products", "headline": "Monsoon must-haves",
  "subline": "Umbrellas, raincoats & more", "cta": "Shop now",
  "image": {"url": "…", "w": 1200, "h": 600, "blurhash": "…"},
  "target": {"kind": "tag", "ref": "monsoon", "label": "#monsoon"},
  "items": [{"product_id": "…", "name": "…", "image": "…", "price_paise": 19900,
             "mrp_paise": 24900, "discount_bp": 2008, "store_id": "…", "seller_name": "…",
             "stock_note": "3 left", "badge": "New"}],
  "ends_at": "2026-12-31T18:29:59Z", "sponsored": false
}
```
Every item includes the seller name (E-Commerce Rules 2020 **(Lawyer)**).

### Write API

| Route | Who |
|---|---|
| `GET/POST /v1/partner/store/heroes`, `PATCH /v1/partner/store/heroes/{id}`, `PUT /v1/partner/store/heroes/order` | Store owner or manager (own store) |
| `POST /v1/partner/store/heroes/{id}/submit` | Moves a hero from draft to proposed |
| `GET/POST/PATCH /v1/admin/heroes`, `POST /v1/admin/heroes/{id}/{approve|reject|pause}` | Admin with the `look` permission |

---

## Tags (`#hashtag` search)

```sql
CREATE TABLE tags (
    slug        TEXT PRIMARY KEY CHECK (slug ~ '^[a-z0-9_]{2,30}$'),
    label_en    TEXT NOT NULL, label_hi TEXT NOT NULL DEFAULT '', label_mr TEXT NOT NULL DEFAULT '',
    kind        TEXT NOT NULL DEFAULT 'theme' CHECK (kind IN ('theme','campaign','brand','diet','occasion')),
    service_key TEXT REFERENCES services(key),             -- NULL = cross-service
    is_active   BOOLEAN NOT NULL DEFAULT TRUE,
    created_by  TEXT NOT NULL
);
CREATE TABLE product_tags (
    product_id UUID NOT NULL REFERENCES products(id),
    tag_slug   TEXT NOT NULL REFERENCES tags(slug),
    added_by   TEXT NOT NULL,
    PRIMARY KEY (product_id, tag_slug)
);
CREATE INDEX product_tags_tag_idx ON product_tags (tag_slug);
```

- Only the admin creates tags. Stores can attach existing tags to products they sell, up to `merch.tags_per_product_max` per product (default 8).
- Search:
  - `GET /v1/search?q=#monsoon` (or `?tag=monsoon`) returns tagged products near the caller, with the sorts and filters below.
  - Free text that contains `#slug` narrows the results to that tag.
- `GET /v1/tags/{slug}` returns the tag header, the heroes that target it, and the first product page.
- `GET /v1/tags?q=mon` autocompletes active tags. Tags whose service is `off` for the caller are excluded.
- Trending tags (`GET /v1/tags/trending`) are counted from searches and adds in the last 7 days. Only aggregated counts are kept, no personal data.

---

## Promotions (automatic discounts)

```sql
CREATE TABLE promotions (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    title_en         TEXT NOT NULL CHECK (length(title_en) BETWEEN 2 AND 60),
    kind             TEXT NOT NULL CHECK (kind IN (
                       'percent','flat','price_drop',      -- per unit
                       'bogo','bundle_price',              -- buy X get Y / "2 for ₹99"
                       'cart_tier',                        -- ₹ off above a basket value
                       'free_gift','clearance')),          -- gift product / near-expiry batches
    rule             JSONB NOT NULL,          -- kind-specific, validated in Go (e.g. {"buy":2,"get":1})
    value_bp         INT NOT NULL DEFAULT 0 CHECK (value_bp BETWEEN 0 AND 9000),
    value_paise      BIGINT NOT NULL DEFAULT 0 CHECK (value_paise >= 0),
    max_discount_paise BIGINT NOT NULL DEFAULT 0,
    -- what it applies to (all non-empty filters must match)
    store_ids        UUID[]   NOT NULL DEFAULT '{}',  -- empty = every store that opts in
    product_ids      UUID[]   NOT NULL DEFAULT '{}',
    category_ids     BIGINT[] NOT NULL DEFAULT '{}',
    brand_ids        BIGINT[] NOT NULL DEFAULT '{}',
    tag_slugs        TEXT[]   NOT NULL DEFAULT '{}',
    service_keys     TEXT[]   NOT NULL DEFAULT '{}',
    city_ids         BIGINT[] NOT NULL DEFAULT '{}',
    audience         TEXT NOT NULL DEFAULT 'all' CHECK (audience IN ('all','new','returning','lapsed','member')),
    -- who pays, in basis points; must sum to 10000
    funder_platform_bp INT NOT NULL DEFAULT 0,
    funder_store_bp    INT NOT NULL DEFAULT 10000,
    funder_brand_bp    INT NOT NULL DEFAULT 0,
    funder_brand_id    BIGINT REFERENCES brands(id),
    budget_paise     BIGINT NOT NULL DEFAULT 0,       -- 0 = no cap; auto-stops when spent
    spent_paise      BIGINT NOT NULL DEFAULT 0,
    stock_cap_units  INT NOT NULL DEFAULT 0,          -- flash deal: real units only; 0 = no cap
    per_user_limit   INT NOT NULL DEFAULT 0,
    priority         INT NOT NULL DEFAULT 100,
    stackable        BOOLEAN NOT NULL DEFAULT FALSE,
    campaign_id      UUID REFERENCES campaigns(id),
    created_by_scope TEXT NOT NULL CHECK (created_by_scope IN ('platform','store','brand')),
    starts_at        TIMESTAMPTZ NOT NULL,
    ends_at          TIMESTAMPTZ NOT NULL,
    status           TEXT NOT NULL DEFAULT 'proposed'
                     CHECK (status IN ('draft','proposed','approved','rejected','paused','exhausted','ended')),
    created_by       TEXT NOT NULL, decided_by TEXT NOT NULL DEFAULT '',
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (ends_at > starts_at),
    CHECK (funder_platform_bp + funder_store_bp + funder_brand_bp = 10000),
    CHECK (funder_brand_bp = 0 OR funder_brand_id IS NOT NULL)
);
CREATE TABLE promotion_uses (
    promotion_id UUID NOT NULL REFERENCES promotions(id),
    order_id UUID NOT NULL, user_id UUID NOT NULL,
    discount_paise BIGINT NOT NULL CHECK (discount_paise >= 0),
    units INT NOT NULL DEFAULT 0, reversed_at TIMESTAMPTZ,
    PRIMARY KEY (promotion_id, order_id)
);
CREATE TABLE store_promotion_optins (     -- a store joins a platform or brand promotion
    promotion_id UUID REFERENCES promotions(id), store_id UUID REFERENCES stores(id),
    PRIMARY KEY (promotion_id, store_id)
);
```

### Pricing rules (package `pricing`, server-side only)
- **Base price** is `offers.price_paise`. **MRP** is `offers.mrp_paise`.
- Find every promotion that is `approved`, currently running, within budget and stock cap, matching the audience, and passing the switchboard for that line.
- Keep the best non-stackable promotion (highest discount, then lowest `priority`), then add stackable ones. The cap is `merch.max_total_discount_bp` (admin setting).
- **Effective price** = base − per-unit promotion, but never below `merch.min_price_floor_paise` (default 1).
- Cart-level kinds (`cart_tier`, `free_gift`, `bogo`) are applied in the basket quote and shown as separate lines. Coupons are applied after promotions.
- Each use writes `promotion_uses` rows in the order transaction. Cancelling an order reverses them (budget and stock return).
- **Settlement** (`settle`): every discount is split into ledger entries by funder.
   - The store share comes out of the store's payout.
   - The brand share comes out of the brand wallet.
   - The platform share is a platform marketing expense.
   - Tax treatment of each share is **(CA)**.

### Honesty guards (CCPA 2023, Legal Metrology **(Lawyer)**)
- **Discount** is always computed as `(MRP − effective) / MRP` in basis points and never typed in by hand.
- **No MRP inflation:** reject a promotion if any targeted offer's MRP rose within `merch.mrp_lock_days` (default 30) before `starts_at`. Store an `offer_price_history` row on every price or MRP change.
- **Real limits only:** countdowns use the real `ends_at`. "X left" appears only when real stock ≤ `offers.low_stock_at` or the promo stock cap is truly near.
- **Who can create what:**
  - A store can create promotions only for its own store, up to `merch.store_max_discount_bp`.
  - A brand can fund promotions only on its own `brand_id` products.
  - The admin approves all of them.

### API
| Route | Who |
|---|---|
| `GET/POST/PATCH /v1/partner/promotions`, `POST /v1/partner/promotions/{id}/opt-in` | Store |
| `GET/POST/PATCH /v1/admin/promotions`, `POST /v1/admin/promotions/{id}/{approve|reject|pause}` | Admin |
| `GET /v1/brand/promotions` and others | Brand portal |
| `GET /v1/offers/zone` | Customer: all live deals near them, grouped (stores, brands, categories) |

---

## Store page and store cards (sections)

```sql
CREATE TABLE page_sections (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    page         TEXT NOT NULL CHECK (page IN ('home','service','category','store','brand','campaign')),
    page_ref     TEXT NOT NULL DEFAULT '',   -- store id, category id, service key, …
    kind         TEXT NOT NULL CHECK (kind IN (
                   'hero_carousel','product_rail','deal_card','category_grid',
                   'brand_strip','tag_chips','collection','store_note')),
    title_en     TEXT NOT NULL DEFAULT '' CHECK (length(title_en) <= 40),
    source       TEXT NOT NULL CHECK (source IN (
                   'manual',        -- product_ids below
                   'tag','category','brand',
                   'rule')),        -- rule_key below
    source_ref   TEXT NOT NULL DEFAULT '',
    product_ids  UUID[] NOT NULL DEFAULT '{}',
    rule_key     TEXT NOT NULL DEFAULT '' CHECK (rule_key IN ('',
                   'newest','on_promotion','top_discount','bestsellers','buy_again',
                   'low_price','back_in_stock','clearance')),
    max_items    INT NOT NULL DEFAULT 12 CHECK (max_items BETWEEN 1 AND 40),
    style        TEXT NOT NULL DEFAULT 'default',     -- theme style key, not free CSS
    starts_at    TIMESTAMPTZ, ends_at TIMESTAMPTZ,
    sort_order   INT NOT NULL DEFAULT 0,
    status       TEXT NOT NULL DEFAULT 'approved' CHECK (status IN ('draft','proposed','approved','paused')),
    is_sponsored BOOLEAN NOT NULL DEFAULT FALSE, sponsor_brand_id BIGINT REFERENCES brands(id),
    created_by   TEXT NOT NULL, created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX page_sections_page_idx ON page_sections (page, page_ref, sort_order);
```

- **Default store layout:** a new store gets these sections automatically, so its page is never empty:
  - hero carousel;
  - "Deals in this store" (`rule: top_discount`);
  - "New arrivals" (`rule: newest`);
  - category grid;
  - "Bestsellers".
- **Store edits:** the store reorders, renames, hides or adds sections. Rule-based and tag-based sections need no approval. `manual` sections with new media follow `merch.store_section_approval` (admin setting).
- **Empty sections:** a section that resolves to 0 visible products is not returned. No empty placeholders.
- `GET /v1/stores/{id}/page` returns the store header (name, rating, ETA, open/closed, licence badge), then `heroes[]`, then `sections[]`, each resolved with its first `max_items` products and a `see_all` link (`/v1/stores/{id}/products?section={id}`).
- The same engine serves `/v1/experience` home, service pages and category pages (`page='home'|'service'|'category'`), so admin can arrange home without a deploy.
- **Caching:** resolved pages are cached per (page, page_ref, zone, audience) for `merch.page_cache_seconds` (default 60). Any change to a hero, section, promotion or offer clears the affected keys.

---

## Sorting and filtering (category, store, tag, search, hero landing)

All listing routes accept the same parameters:
`GET /v1/categories/{id}/products`, `/v1/stores/{id}/products`, `/v1/search`, `/v1/tags/{slug}/products`, `/v1/heroes/{id}/products`.

### Sort keys (`?sort=`)
| Key | Meaning | Order |
|---|---|---|
| `relevance` (default for search) | Text match, then distance and stock | best first |
| `popular` (default for category) | Units sold nearby in the last 14 days | high first |
| `newest` | `first_listed_at` (first approved offer in zone) | newest first |
| `on_promotion` | Products with a live promotion first, then by `discount_bp` | promo first |
| `discount` | `discount_bp` | biggest first |
| `price_low` / `price_high` | Effective price | — |
| `fastest` | Store ETA to the caller | soonest first |
| `rating` | Product rating (once reviews exist) | high first |

### Filters
- `on_promotion=1`
- `min_discount_bp=2000` (20%+)
- `brand=ids`
- `tag=slug`
- `price_min` / `price_max` (paise)
- `in_stock=1` (default on)
- `new_days=14`
- `store=id`
- `veg=1` (where the category config has it)
- category spec facets (`size=M`, `colour=blue`) from `category_config`

### Server-driven options
`GET /v1/categories/{id}/sorts` returns the sorts and filters valid for that category, with labels in `en`, `hi` and `mr` and live counts. For example:
```json
{"sorts":[{"key":"popular","label":"Popular"},{"key":"newest","label":"Newest"},
          {"key":"on_promotion","label":"On offer","count":42},{"key":"discount","label":"Biggest discount"}],
 "filters":[{"key":"brand","options":[{"id":7,"label":"…","count":12}]},
            {"key":"min_discount_bp","options":[1000,2000,3000,5000]}]}
```
Clients receive the list from the server. Admin can hide a sort per category (`category_config.sorts`).

### Speed: `listing_facts`
A table refreshed by `jobs` whenever an offer, stock, promotion or order changes:
```sql
CREATE TABLE listing_facts (
    offer_id UUID PRIMARY KEY REFERENCES offers(id),
    product_id UUID NOT NULL, store_id UUID NOT NULL, category_id BIGINT NOT NULL,
    brand_id BIGINT, service_key TEXT NOT NULL,
    effective_price_paise BIGINT NOT NULL, mrp_paise BIGINT NOT NULL, discount_bp INT NOT NULL,
    best_promotion_id UUID, promo_ends_at TIMESTAMPTZ,
    in_stock BOOLEAN NOT NULL, first_listed_at TIMESTAMPTZ NOT NULL,
    sold_14d INT NOT NULL DEFAULT 0, updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
-- indexes: (category_id, discount_bp DESC), (category_id, first_listed_at DESC),
--          (store_id, ...), (product_id), GIN on product_tags
```
Pagination is cursor-based (`next_cursor`). The default page size is 24 and the maximum is 60.
**The basket quote always re-prices live** and never trusts `listing_facts`.

---

## Brands, campaigns and advertising

### Brand partners
- `brand_accounts` (brand_id, legal name, GSTIN, verified, status) and `brand_users`, a new role in `perms`.
- **Brand portal routes** (`/v1/brand/*`):
  - products by GTIN, read-only;
  - propose brand-funded promotions and sponsored heroes and sections;
  - wallet top-up;
  - reports: aggregated sales, views, adds and share of category by city. **No personal data (DPDP (Lawyer)).**
- **Brand wallet:** a prepaid ledger account. Brand-funded discounts and ad spend draw from it and stop when it runs out. Top-ups only through a verified payment webhook.

### Campaigns
```sql
CREATE TABLE campaigns (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name TEXT NOT NULL, slug TEXT UNIQUE NOT NULL,           -- landing page /campaign/{slug}
    kind TEXT NOT NULL CHECK (kind IN ('festival','season','category','brand','store','clearance')),
    tag_slug TEXT REFERENCES tags(slug),                     -- the campaign #hashtag
    city_ids BIGINT[] NOT NULL DEFAULT '{}', service_keys TEXT[] NOT NULL DEFAULT '{}',
    starts_at TIMESTAMPTZ NOT NULL, ends_at TIMESTAMPTZ NOT NULL,
    budget_paise BIGINT NOT NULL DEFAULT 0, status TEXT NOT NULL DEFAULT 'draft',
    created_by TEXT NOT NULL, CHECK (ends_at > starts_at)
);
```
- A campaign owns its heroes, sections (`page='campaign'`), promotions and tag. `GET /v1/campaigns/{slug}` returns the landing page.
- Notifications are opt-in only, with quiet hours and a frequency cap of `merch.push_per_user_per_day` (admin setting). They go out through `notify`.
- Existing `festivals` rows migrate into campaigns of kind `festival`.

### Ad slots (revenue)
| Product | Where | Billing |
|---|---|---|
| Sponsored product | Top of category, search and tag lists, labelled "Ad" | Cost per click, second-price auction, with a minimum bid in `merch.cpc_floor_paise` |
| Sponsored hero / brand rail | Home, service, category or campaign carousels | Cost per thousand views, or a fixed daily rate per city |
| Keyword ownership | First slot for a search term | Daily rate |
| Store boost | "Nearby stores" ranking | Daily fee from store tokens |
| Basket suggestion | One sponsored add-on at the basket | Cost per click |

Tables:
- `ad_campaigns` (advertiser, budget, daily cap, bid, targeting, status);
- `ad_creatives` (link to hero or section, admin approval);
- `ad_events` (impression and click, deduplicated, append-only, no personal data);
- `ad_charges` (ledger-linked).

Limits:
- At most `merch.max_sponsored_per_page` ads per listing page (default 2 per 24 items).
- Ads never appear for an `off` service or an out-of-stock product.
- Ads never change the price or hide the seller.
- GST on ad income and TDS on brand payments are **(CA)** settings.

### Measurement
- `POST /v1/events` takes batched hero, section and ad impressions and clicks, keyed by a hashed device id only.
- Attribution: an order within `merch.attribution_days` (default 7) of a click counts as a conversion for that ad or hero.
- **A/B tests:** a hero or section may have `variant_of` and `traffic_bp`. Users are assigned to a variant by a stable hash.
- **Admin reports:** for each hero, section, promotion and campaign: views, clicks, adds, orders, revenue, discount cost and ROI.

---

## Admin settings added (all editable, none hardcoded)
- `merch.store_hero_max`
- `merch.store_hero_auto_approve_rating`
- `merch.tags_per_product_max`
- `merch.max_total_discount_bp`
- `merch.store_max_discount_bp`
- `merch.min_price_floor_paise`
- `merch.mrp_lock_days`
- `merch.page_cache_seconds`
- `merch.store_section_approval`
- `merch.max_sponsored_per_page`
- `merch.cpc_floor_paise`
- `merch.attribution_days`
- `merch.push_per_user_per_day`
- Ad GST and TDS rates **(CA)**

Every change is written to `audit`.

---

## Server-side tests required
- **Switchboard:** with a service `off`, no hero, section, tag, promotion, ad or listing returns any record of it, and direct `GET`s by id return 404.
- **Store scope:** store A cannot create or edit store B's heroes, sections or promotions (403).
- **Stock:** sold-out hero items are skipped, a hero with no visible items is hidden, and empty sections are not returned.
- **Sorting:** `newest`, `on_promotion`, `discount`, `price_*` order is correct. Filters combine correctly. Cursor paging has no duplicates or gaps.
- **Pricing:** best-promotion choice, stacking cap, price floor, and cart-tier, BOGO and bundle maths, all in paise with no rounding drift.
- **Funding:** platform, store and brand discount shares produce balanced ledger entries. Cancelling an order reverses usage, budget and stock cap.
- **Honesty:** a promotion is rejected after an MRP increase inside the lock window. A countdown hero without `ends_at` is refused. `sponsored: true` is always present on paid placements.
- **Limits:** budget exhaustion stops the promotion or ad mid-day, and the stock-capped flash deal stops at the cap under concurrent orders.
- **Brand privacy:** brand reports contain no user ids, phone numbers or addresses.

---

## Build order
- `tags`, `listing_facts`, sorts and filters on all listing routes, and `/sorts`.
- `heroes` and `hero_items`, migrating `banners` and `store_heroes`. Store carousel API (partner and admin).
- `page_sections` and the resolved `GET /v1/stores/{id}/page`. The same engine then serves home, service and category pages.
- `promotions` and pricing integration, migrating `store_offers`. Honesty guards and ledger funding.
- `campaigns`, with `festivals` migrated, plus landing pages and the campaign tag.
- Brand accounts, brand wallet and brand-funded promotions.
- Ad slots, events, attribution and reports.
