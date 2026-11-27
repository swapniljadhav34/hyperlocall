# HyperLocall build progress

Honest record of every step: what was built, what was checked, what passed, what did not.
The plan is `docs/MASTER_PROMPT.md`; the build order for Milestone 1 is its section 5.19.

**How to check everything again** (from `server/`, with `docker compose -f deploy/compose.dev.yml up -d`):
```
go vet ./...
TEST_REQUIRE_DB=1 TEST_REDIS_URL=redis://localhost:6390/15 go test ./...
~/go/bin/govulncheck ./...
```

## Milestone 1: Backend

| Step | Title | State |
|---|---|---|
| 1 | Repository, CLAUDE.md, config, httpx, db + migrations, jobs, audit, settings, secret sealing, flags | **Done** |
| 2 | Auth, users, addresses, consents, export and delete | **Done** |
| 3 | Partners, stores, staff, perms, licences, KYC; pilots and vehicles | **Done** |
| 4 | Services, categories, category set-up, switchboard, visibility rule (+ maps) | **Done** |
| 5 | Catalogue, inventory | **Done** |
| 6 | Pricing, pricecfg, tax, coupons, offers, coins | **Done** |
| 7 | Cart quote, goods orders, substitutions, cancellations, returns, reviews | **Done** (size exchange moved to step 8) |
| 8 | Payments, credits and mandates, ledger, payouts, invoices, 5.16 rules | **Mostly done** (see "Not done") |
| 9 | Dispatch, pro pilots, tracking, realtime, calls, pilot safety | **Mostly done** (see "Not done") |
| 10 | Bookings, logistics, subscriptions | Next |
| 11 | Experience, themes, media, CMS, notifications, support | Not started |
| 12 | AI: OSRM + VROOM, ai-forecast, media3d | Not started |
| 13 | Ops: Sentinel port, synthetic journeys, crash endpoint, backups, deploy | Not started |
| 14 | Seed, OpenAPI, load tests, cost check, security review, report | Not started |

---

### Step 1 — Foundation (2026-11-27) — Done

**Built**
- `CLAUDE.md` from MASTER_PROMPT section 1, plus practical notes (ports, test database).
- `deploy/compose.dev.yml`: PostgreSQL 16 + PostGIS on 127.0.0.1:55440 and Valkey 8 on 127.0.0.1:6390.
- `server/` Go module `hyperlocall` (Go 1.27.4, pgx v5, go-redis v9).
- `internal/config`: environment settings. **Production refuses to start** with weak or development
  secrets, equal secrets, printed OTPs (`SMS_DRIVER=console`), any fake provider (payments, SMS, maps,
  mandates, payouts), the in-memory cache, plain-http URLs, wildcard origins, or the development
  database password. A second key `SENSITIVE_ENCRYPTION_KEY` for KYC and health data, and an optional
  old settings key for rotation.
- `internal/httpx` (ported): JSON in/out with 1 MB limit and unknown-field refusal, safe errors (internal
  details never reach the client), request ids, panic recovery, security headers, CORS for listed
  origins only, rate limiter with in-memory fallback. **New:** CSRF guard, Idempotency-Key reader, path id reader.
- `internal/cache` (ported): memory (development only) and Valkey drivers.
- `internal/db`: pool (India time zone, 30 s statement limit), embedded numbered migrations with an
  advisory lock, **checksum guard against edited migrations**, transaction helper, error helpers.
- Migration `0001_foundation.sql`: PostGIS + pg_trgm, the append-only guard function, `platform_settings`,
  `feature_flags`, `audit_log` (before/after, append-only, no truncate), `jobs`, `idempotency_keys`.
- `internal/jobs` (ported): PostgreSQL outbox queue, SKIP LOCKED, retries with back-off, permanent
  failures, panic safety, stuck-job recovery. **New:** failed-jobs list and retry for the console,
  per-status counts, a periodic scheduler that is safe with several processes.
- `internal/audit`: who, what, before, after, IP; listing with filters and paging.
- `internal/secretbox`: AES-256-GCM sealing; **new:** key rotation, sealed bytes bound to a record id, safe hints.
- `internal/settings` (ported, reworked): per-module registration, value and multi-setting checks,
  sealed secrets never returned, environment seeds, audit diff without secret values, and
  `ProductionProblems` so a live server refuses test-only values saved in the console.
- `internal/flags`: feature switches cached 15 s, fail closed, changes audited.
- `internal/idem`: exactly-once execution of money actions per (scope, Idempotency-Key).
- `internal/testdb`: real-database test helper (template database, clone per test).
- `internal/app`, `cmd/api`, `cmd/worker`: wiring, `/healthz`, `/readyz`, JSON 404, middleware chain,
  background worker and scheduler, daily idempotency clean-up.
- `docs/DECISIONS.md` (T1–T10), `docs/DEPENDENCIES.md`, `.gitignore`, `README.md`; `git init` (no commits).

**Checks**
- `go build ./...` and `go vet ./...`: clean.
- `go test ./...` with a real PostgreSQL and Valkey: **all pass** (app, audit, cache incl. Valkey,
  config, db, flags, httpx, idem, jobs, secretbox, settings).
- `govulncheck ./...`: no vulnerabilities found.
- Smoke run of the real binary: `/readyz` 200 against the dev database; unknown route gives JSON 404;
  `APP_ENV=production` with development values refuses to start and lists every problem.

**Found and fixed during the step**
- Idempotent replays were not byte-identical (JSONB re-formats); now stored as exact text (T6).
- Migrations would have inherited the 30 s statement limit; lifted inside each migration transaction.

**Notes for later steps**
- Job handlers must not put personal data in returned errors: `last_error` is shown in the console.
- The console handlers for settings, flags, audit and failed jobs need admin auth; they are added in step 2 (done).

### Step 2 — Sign-in and people (2026-11-27) — Done

**Built**
- Migration `0002_people_auth.sql`: `users` (one account per phone across the customer, partner
  and pilot apps; unique among *active* accounts, so a closed account keeps its phone during the
  legal hold and the person can open a fresh one), `addresses` (PostGIS point, Plus Code, confidence,
  "low needs a landmark" enforced by the database), `consents` (append-only history with notice
  version), `otp_codes`, `sessions` + `refresh_tokens`, `admin_users` (7 roles, sealed TOTP),
  `admin_recovery_codes`, `data_requests`.
- `internal/auth` (ported and reworked):
  - phone OTP with HMAC-hashed codes bound to phone and app; limits per phone (10 min and day), per
    network address, per code (wrong tries) and a **platform-wide daily SMS ceiling**; OTP length,
    validity and every limit are console settings;
  - 15-minute access tokens (HS256 only, session id inside), refresh tokens that rotate on every use;
    **a replayed refresh token revokes its session**, and a revoked session's access tokens stop at
    once (revocation marker in the cache; admins fail closed if the cache is down);
  - **devices list, sign out one device, sign out everywhere** for every app;
  - web apps: refresh token only in an HttpOnly, SameSite=Strict cookie per app, bound to that app's
    origin; a site can never obtain another app's session;
  - SMS drivers: console (dev), fake (tests and staging), MSG91 with DLT template; production refuses
    console and fake;
  - admins: Argon2id passwords, compulsory two-step login (authenticator, recovery codes, texted code),
    **authenticator secrets sealed** (new), per-network lock-out, code reuse blocked, SMS reset that
    also needs the authenticator, password change, **temporary passwords must be changed before a
    real session starts** (new), owner-only admin management with self-demotion blocked, every
    security event audited;
  - account resolvers per app, so steps 3+ plug in partner and pilot accounts.
- `internal/users`: profile; addresses with confidence (high/medium/low), Plus Code (new encoder in
  `internal/geo`, verified against the specification's test data), India bounds, max 20, one default,
  moving a pin lowers confidence; consents (withdrawing is one call, same as agreeing); **ZIP data
  export** with exporter hooks for later modules; **account deletion** confirmed by a fresh code,
  deletion blockers hook, all apps signed out, personal data erased by a daily job after the hold
  (setting, (Lawyer)).
- `internal/platform`: console pages for settings (owner changes; secrets never returned), feature
  switches (owner/ops), audit log (owner), failed jobs list/retry (owner/ops), data requests (owner/support).
- Housekeeping jobs: closed-account purge (daily), old OTP codes and used refresh tokens (6-hourly).

**Checks**
- `go vet ./...`: clean. `govulncheck ./...`: no vulnerabilities.
- `go test ./...` (real PostgreSQL + Valkey): **all pass**. New end-to-end tests through the HTTP API:
  sign-in and refresh rotation with replay revoking the session; OTP brute force, single use, app
  binding and SMS limits; devices list and sign-out everywhere (cannot touch another person's device);
  web cookie bound to its app and origin; admin two-step set-up, code reuse refused, lock-out, set-up
  pass limited; owner manages admins, temporary password forced change, role gating, switched-off
  admin loses access at once; secrets never returned by the settings API; addresses owned by their
  person (404 for others), confidence and landmark rule; consents, ZIP export, deletion, fresh
  account, purge after hold; blocked person cannot sign in or refresh.

**Not done in this step (on purpose)**
- Emailed admin reset links: not built (SMS reset, owner reset and the server tool cover it; email
  needs an SMTP provider the owner has not chosen).
- Address search and reverse geocoding: part of the `maps` module with budgets and caching (step 4,
  with cities and zones).
- `cmd/admintool` (server-side last-resort admin reset): step 13 with the other ops tools.

**Notes for later steps**
- Orders must **copy** the delivery address into the order (not reference `addresses`): the purge
  job deletes a closed account's addresses.
- Modules that hold personal data must register a `users.RegisterExporter` and, where an open item
  should stop a deletion (order on its way, unpaid dues), a `users.RegisterDeletionBlocker`.

### Step 3 — Partners, stores, staff, perms, licences, KYC; pilots and vehicles (2026-11-27) — Done

**Built**
- Migration `0003_partners_pilots.sql`: `cities`, `zones` (PostGIS polygons), schema **`sensitive`**
  (`documents` sealed with the sensitive key and bound to their row id; `access_log` append-only),
  `partners`, `partner_kyc` (PAN and account number sealed, hints only), `stores` (hours JSON with
  windows past midnight, busy mode, capacity, UPI ID, manager switches, can-sell flag), `store_holidays`,
  `partner_staff` (one person, many stores), `staff_shifts`, `partner_licences`, `pilots` (user id is the
  pilot id), `vehicles`, `pilot_documents`, `shift_slots`, `shift_bookings`, `pilot_status_events`.
- `internal/perms`: store roles (owner, manager, staff, packer, professional); manager powers the admin
  switches per store (accepting high-value orders starts **off**); offer caps in basis points;
  **money decisions owner-only**; the console's action → roles matrix (`perms.AdminRoute`).
- `internal/upload`: size-limited multipart reading, type from the bytes, pixel-bomb guard, JPEG/PNG
  **re-encoded (EXIF/GPS stripped)**, PDFs checked.
- `internal/vault`: sealed identity documents, owner-checked opening, every read logged with a reason.
- `internal/places`: cities and zones (polygon drawn on the map, validity checked), `ZoneAt`.
- `internal/partners`: Partner-app resolver (role re-read on every refresh; removed staff and suspended
  businesses lose access); register (store or professional by business type, max 3); stores (zone found
  from the pin, field-level powers, open/close, busy mode, holidays); **UPI ID change owner-only with a
  fresh code**, audited; staff by phone (owner adds managers/staff/packers, managers add staff/packers;
  changes sign the person out); shifts; documents and licences; KYC with PAN/GSTIN (check digit)/IFSC
  validation and the bank-account check (fake for tests, manual for finance; production refuses fake);
  submit with a missing-items list; console review (approve/reject/suspend/reinstate, licence and KYC
  decisions, documents opened only with a reason, manager switches); `RefreshCanSell` with a hook for
  money checks (step 8); a store stops selling when a required licence is missing or **expired**.
- `internal/pilots`: Pilot-app resolver; profile, vehicle, documents required per vehicle class (bicycle,
  bike, three-wheeler, mini truck; expiry where needed; only a 4-character number hint kept); training;
  submit; online/offline/break (online only when approved and every paper is valid today); shift slots
  (capacity safe under a rush); payout UPI ID with a fresh code (sealed); console review, document
  decisions, checks (police verification, accident cover), **pro tier only when every 5.17 check passes**
  (settings), suspension signs out.
- Daily job: licences and pilot papers past their date become expired; licences expiring soon are marked
  for a reminder (sent by notifications in step 11); affected stores are refreshed.

**Checks**
- `go vet ./...`, `gofmt`: clean. `govulncheck`: no vulnerabilities.
- `go test ./...`: **all pass**. New: upload (EXIF stripped, bomb refused, script refused), KYC formats
  and GSTIN check digit, vault (sealed at rest, wrong owner refused, sealed bytes copied to another row
  refused, access log cannot be erased), perms (money owner-only, admin matrix), hours (past midnight,
  holidays). End-to-end: full partner journey with review; support cannot approve or open KYC; documents
  need a reason and every read is logged; manager/packer limits; admin switch applies at once; another
  business cannot switch into the store or link its documents; removal and suspension sign people out;
  expired licence stops selling. Full pilot journey; pro tier refused until checks pass; full slot
  refused; payout UPI sealed; customer token refused on pilot routes.

**Found and fixed during the step**
- PostgreSQL limits regex repetition to 255; the UPI ID check used 256 and failed at run time.
- Handlers that reissue tokens wrote the answer inside the transaction; now only after commit.

**Notes for later steps**
- Licence requirements per business type are a starting list in code (`partners.RequirementsFor`);
  step 4 moves them into the admin's category set-up. (Lawyer)
- Licence expiry reminders are marked (`reminded_at`); sending them is step 11 (notifications).
- `pilots.delivered_trips`, `rating_avg_x100`, `safety_flags_90d` are filled by dispatch and reviews
  (steps 7 and 9).
- A bank penny-drop API provider can be added behind `partners.PennyDrop` when the owner picks a bank.

### Step 4 — Services, categories, category set-up, switchboard, visibility rule; maps (2026-11-27) — Done

**Built**
- Migration `0004_services.sql`: `service_groups`, `services` (switchboard: off/testing/live, cities, test
  phones; licence requirements per service as data; **platform licence gate enforced by the database**),
  `categories`, `category_config` (sales mode, layout, split, return window and condition, Razorpay, COD,
  prescription, OTP to start, commission bp, radius, spec template, who can fulfil, customer options),
  `store_services` (which services a store serves and how many items it has on sale), `maps_cache`,
  `maps_usage`, `locality_fixes`. Starting data: the 6 groups and 19 services of MASTER_PROMPT 4.2 with
  their launch states (section 8 decision 13; Parcel live and Transport testing are separate services),
  starting categories with layouts (6.6) and return windows (5.16.7).
- `internal/services`: cached catalogue (15 s); **visibility rule** exactly as 4.2 (switchboard for city
  or test phone → licence gate → a selling store in range with items that is open now or takes scheduled
  orders; a supply hook for professionals in step 10); `RequireOrderable` gate for orders; public
  `GET /v1/services?lat&lng` (testing services only for a signed-in listed phone); console editing of
  services, categories and category set-up, with audit (test phones counted, never logged); only the
  owner may confirm a platform licence.
- Licence requirements now come from the service's set-up (`partners.Requirements`), and a service sold
  as bookings makes its partners professionals.
- `internal/maps` (ported with its tests): cached (rounded coordinates, memory + PostgreSQL, 30-day
  limit), single-flight, **daily budgets per API with a free fallback**, no call under 3 letters; new
  settings (provider, sealed key, budgets; production refuses fake); signed-in `GET /v1/geo/reverse`
  (with Plus Code), `/v1/geo/search`, `/v1/geo/place/{id}` with per-person hourly limits; the admin's
  **locality dictionary** fixes area names; daily cache sweep.

**Checks**
- `go vet`, `gofmt`: clean. `govulncheck`: no vulnerabilities. `go test ./...`: **all pass**.
- New end-to-end test of the visibility rule: hidden with no business, with an empty store, outside
  the zone, outside the store's radius, when closed and not scheduling, when the store cannot sell, when
  switched off, when live only in another city; testing visible only to the listed phone (not to other
  customers or visitors); cabs cannot go live without the licence, ops cannot confirm it, the owner can;
  a viewer cannot change the switchboard; category set-up validated and applied; switched-off
  categories hidden; maps lookups need sign-in and apply the locality dictionary.

**Notes for later steps**
- The catalogue (step 5) must keep `store_services.item_count` up to date (in-stock active offers), and
  add a row when a store lists items in another service.
- Hindi and Marathi names in the starting data need a language review before launch.
- Commission per category starts at 0 bp: the owner sets it in the category set-up.
- Road routes still use the free estimate; OSRM comes in step 12.

### Step 5 — Catalogue and inventory (2026-11-27) — Done

**Built**
- Migration `0005_catalog_inventory.sql`: `brands`, `products` (GTIN unique, HSN/SAC, GST rate (CA),
  country of origin, specs, style group and variant, images, high-value flag, proposed/approved),
  `offers` (price ≤ MRP, open-box grade and battery health, per-order limit, store coin cap, serial
  tracking), `stock` (held ≤ on hand), `stock_holds`, `offer_units` (serial/IMEI), `batches` (expiry),
  `stock_movements` (append-only), `purchase_orders`, `po_lines`, `grns`, `grn_lines` (shortages),
  `stock_counts`, `stock_count_lines`, `pos_sales` and `pos_sale_lines` (append-only, unique client sale
  id), `search_synonyms` (Hinglish words).
- `internal/catalog`: spec templates (full electronics: display, processor, RAM/storage, camera, battery,
  connectivity, build, water rating, weight, size, warranty, in the box; key spec cards), fashion, toys
  (**BIS licence required under 14**), general; country of origin on every non-food item; GTIN check digit;
  store proposals (approved by the admin before sale), offers with **open-box rules** (grade discount
  ceiling, battery health by grade, one serial/IMEI per unit), price/MRP changes need "change prices";
  bulk import from CSV/XLSX (ported bomb-safe reader, header aliases, dry run then commit, a savepoint per
  row, GTIN/name+brand+unit duplicate matching); admin review, high-value flag, missing-image report;
  customer views: product page (specs sheet, variants, every seller **named**, real "only N left" at 5 or
  fewer), store page (seller name, address, GSTIN, licences), store and category lists (shop-wise
  stores), search (word similarity + Hinglish synonyms, LIKE wildcards escaped), all filtered by the
  visibility rule.
- `internal/inventory`: holds (all-or-nothing, never oversell), release, expiry job (every minute), sale
  (first-to-expire batch first), adjustments that cannot go below held stock, goods received (batches,
  shortages), purchase orders, stock counts (difference recorded), stock list (low / out / expiring),
  **POS** (server prices, discount within the role's cap, offline batches of up to 100 sales recorded once
  each, shortfall reporting, end-of-day tally by method), and `RecountStore` keeping
  `store_services.item_count` right for the visibility rule.
- `internal/csvsafe`: CSV writer that disarms formula injection (for reports and exports).

**Checks**
- `go vet`, `gofmt`: clean. `govulncheck`: no vulnerabilities. `go test ./...`: **all pass**.
- New: GTIN check digits, spec rules (phone without key specs, BIS for toys), rupee formatting with
  Indian grouping; **20 buyers racing for 5 items: exactly 5 holds succeed**; sale counted once; expiry
  release; first-expiring batch used; movements always sum to the stock; end-to-end catalogue journey
  (unapproved product hidden, seller named, real low-stock count, Hinglish search, switched-off service
  hidden from search and product pages, another store cannot change stock or price, shortage recorded,
  count applied, staff discount refused, repeated offline sale counted once, cash tally owner-only,
  import dry run saves nothing and commit proposes the good row, open-box priced like new refused,
  stores cannot set the high-value flag).

**Found and fixed during the step**
- A query used one parameter as both uuid and text (stock counts); PostgreSQL refused it.

**Notes for later steps**
- Low-stock and expiry alerts are listed (`?filter=low|expiring`); pushing them as notifications is step 11.
- Product images (`image_ids`) are filled by the media pipeline in step 11; bulk import ignores image URLs
  (no fetching of outside links before the SSRF-guarded media pipeline exists).
- `offers.max_coin_bp` (store's coin cap) is used by coins in step 6.

### Step 6 — Pricing, pricecfg, tax, coupons, offers, coins (2026-11-27) — Done

**Built**
- Migration `0006_pricing_offers_coins.sql`: `pricing_configs` (one published version), `hsn_rates`
  (prefix and price step, `NULLS NOT DISTINCT`; example rows for the CA to confirm), `coupons`,
  `coupon_uses`, `festivals`, `store_offers`, `coins_entries` (append-only; earn/spend once per order).
- `internal/pricing` (ported with its tests, then adapted): pure engine used by cart, checkout,
  invoices and the simulator; fee rules by scope and conditions (delivery slabs, platform, small cart,
  rain, late night; **surge off at launch**), waivers ("₹25 → FREE"), GST lines (CGST/SGST/IGST,
  inclusive or added), commission, TDS, TCS, pilot pay, platform margin, rounding, limits. New: the
  tiers of 4.4 (instant "usually within the hour" with live ETA, 1 h, 4 h, same day by cut-off — hidden
  after it, scheduled slots), the five payment methods of 5.16.1, **category commission per line**
  (store terms win), three-wheeler and mini-truck pay, **HL coins** (platform-paid, lower the store's
  dues) and **an earlier unpaid cancellation charge** carried on the next bill (5.16.6).
- `internal/pricecfg` (ported): draft → simulate → publish → one-click roll back; drafts by finance,
  **publishing owner-only** (a money decision); a built-in simulator; every step audited.
- `internal/tax`: GST rate by HSN (longest prefix, clothes and footwear price step), console table
  (finance/owner), e-invoice and e-way-bill thresholds and the s.9(5) food rule as settings. (CA)
- `internal/promo`: coupons (validity, service and city scope, per-person and overall limits that hold
  under a rush, new-customer-only hook for step 7, many accounts on one phone refused, given back on
  cancellation); **platform-funded coupons owner-only**; store offers (run-offers power, percent and flat
  both held to the manager's cap, store-wide flat owner-only, admin approval, stop any time) and
  `OfferPrice`; festivals and today's festivals for the apps.
- `internal/coins`: earn (rule off until set; first order of the month option; cap per order),
  spend (oldest first, never more than the balance, once per order), give back on cancellation, take
  back on refund, daily expiry after 12 months, per-line caps (store's limit, never above the admin's
  20%), customer coins page.

**Checks**
- `go vet`, `gofmt`: clean. `govulncheck`: no vulnerabilities. `go test ./...`: **all pass**.
- New: **property test over 5,000 random bills** (no negative amounts, parts add up to the total, store
  net + dues = what the customer paid, coins never more than offered); category commission; same-day
  cut-off and scheduled slots; coins rules; 6 customers racing for a 3-use coupon (exactly 3);
  per-person and device limits; GST price steps; end-to-end pricing workflow (broken draft refused,
  simulator, finance cannot publish, owner publishes and rolls back), coupons, store offers (above cap
  refused, store-wide flat by a manager refused, not applied before approval, stop works), coins page.

**Notes for later steps**
- The cart (step 7) must: price each line with `promo.OfferPrice`, set the category commission per line,
  check coupons with `promo.Check` and record them with `promo.Redeem` inside the order transaction,
  cap coins with `coins.MaxSpend` (and, while `coins.store_reimbursement` is off, at the store's dues),
  and register `promo.SetOrderCounter`.
- The ledger (step 8) records the coins liability and the platform-funded coupon share.

### Step 7 — Cart quote, goods orders, substitutions, cancellations, returns, reviews (2026-11-27) — Done

**Built**
- Migration `0007_orders.sql`: `orders` (one per store; copies of the address and the priced bill;
  sealed delivery and pickup codes with try counters; cancellation stage, cause and charge; refund due),
  `order_items` (price, GST, commission, return window and condition copied per line), `order_events`
  (append-only), `substitutions`, `customer_dues`, `customer_flags`, `returns`, `return_items`,
  `return_events` (append-only), `reviews`.
- `internal/orders`:
  - **quote** (nothing saved): address and served zone, store can sell and reaches the address,
    each line checked (store's own offer, approved, active, per-order limit, free stock), switchboard gate
    per line, store offers and GST by HSN, category commission; **only tiers that can be met now**
    (open now, busy mode, cut-offs, scheduled slots) each with its delivery charge and the live ETA for
    Instant; payment methods from the categories (COD, Razorpay), store cash setting, customer flags,
    dues limit, open cash orders and the high-value cash limit; coupons; earlier unpaid charges; coins
    within caps (and never below the store's dues while reimbursement is off); the policy text shown
    before paying;
  - **place**: Idempotency-Key required and the client order id unique per customer (a retry returns the
    first order); re-priced on the server and **refused with the new bill if the total the app showed is
    stale**; stock held; coupon redeemed and coins spent inside the same transaction; earlier dues settled;
    prepaid orders wait for a trusted confirmation (`MarkPaid`, amount must match; step 8 calls it);
  - **lifecycle** with the status machine of 5.3 (refuses any other move): accept (high-value needs the
    power), packing, out of stock (refund), substitutions (customer never pays more; unanswered = removed;
    hold moved to the replacement), ready (stock leaves the shelf, pickup code sealed), `AssignPilot`
    (**pro-only orders refused for standard pilots**), pickup and delivery codes (constant-time, limited
    tries that are kept even when the attempt fails), refusal at the door (door charge if on, pay-at-door
    blocked), goods back on the shelf;
  - **cancellations** (5.16.6): stages before acceptance / accepted / pilot assigned / after pickup (not
    cancellable; return instead); every charge off by default; who caused it decides who pays; charge
    never above what was paid; unpaid charges become dues on the next bill; one free cancellation option;
    **matching credit** when the store or platform cancels; support picks the cause and can waive;
    timers cancel unpaid and unaccepted orders;
  - **returns** (5.16.7): per-line window and condition (fresh: report within 24 h, wrong/damaged only;
    electronics: defects; clothes: size or defect; others: unopened), pickup fee only for the customer's
    choice, store review above an amount, pickup with the customer's code, **stock back only after the
    store accepts**, serial must match for serial-tracked items, disputes decided by support;
  - **reviews** of store and pilot after delivery, once each, averaged onto ratings;
  - customer, store and console routes; orders in the data export; an order on its way blocks deletion.

**Checks**
- `go vet`, `gofmt`: clean. `govulncheck`: no vulnerabilities. `go test ./...`: **all 25 packages pass**.
- End-to-end: cash journey (stale total refused with the new bill, missing Idempotency-Key refused, retry
  makes no second order, another customer and another store get "not found", the store never sees the
  delivery code, wrong pickup code counted, a pilot not on the order cannot deliver, delivered and paid,
  one rating, delivered order cannot be cancelled); prepaid (unpaid order cannot be accepted, short payment
  refused, double confirmation harmless, free cancellation before acceptance, packing charge after it,
  unpaid charge carried to the next bill, cash off above the dues limit, store cancellation refunds in full
  with the matching credit, settled dues reopen when the settling order is cancelled); substitution
  (packing blocked until answered, total lowered, holds moved), returns (groceries refused for a change of
  mind, stock back only after inspection, refund amount), high-value (manager without permission refused,
  standard pilot refused, pro pilot assigned), store-acceptance timeout, deletion blocked by an open order.

**Found and fixed during the step**
- An ambiguous `$5 * $6` in a substitution update failed in PostgreSQL; now typed.

**Not done in this step**
- **Size exchange** (5.16.7): it needs the payment and invoice rules of step 8 (a new order paid by the
  returned item, GST credit note and invoice). Moved to step 8.
- Pilot pay for legs ridden on cancelled trips, the store's share of a pilot's cost, and the ledger
  entries for charges, credits and refunds are step 8 (money) and step 9 (dispatch); the order records
  the stage, cause and charge they need.
- Notifications (new-order alert, substitution prompt) are step 11.

### Step 8 — Payments, settlement, ledger, payouts, invoices (2026-11-27) — Mostly done

**Built**
- Migration `0008_money.sql`: `ledger_entries` (balance checked by the database at commit, append-only,
  no truncate), store balance mirrors, `payments` (amount, reference, provider, payee and order cannot be
  rewritten; a UTR once recorded cannot change and is unique), `payment_events`, `webhook_events` (each
  gateway event once), `payouts` (**database-enforced four eyes**: approver ≠ requester; one live refund per
  order), `refund_destinations` (sealed UPI ID), `credit_topups`, `mandates`, `mandate_debits`,
  `invoice_counters` (gap-free numbers), `invoices` (append-only, once per order and kind),
  `insurance_policies`.
- `internal/ledger` (ported): balanced posting, store mirrors, credits applied against dues; accounts for
  coins liability, refunds owed, cancellation revenue. **Property test: 1,000 random transactions — every
  transaction and the whole ledger sum to zero; the database refuses an unbalanced, edited or deleted entry.**
- `internal/upi` (ported): fixed-amount UPI links, signed bank callbacks (HMAC-SHA256, 5-minute window,
  UTR format). **Fuzz test of the callback parser** (783,000 inputs, no failure).
- `internal/payments`: providers upi_store / upi_at_door / cash / upi_platform / razorpay / fake (refused in
  production); payment intents (server's amount only; Razorpay order created by the server); trusted
  confirmations only — **store confirms its own UPI receipt, finance enters the UTR, signed bank callback,
  Razorpay Checkout signature, Razorpay webhook over the raw body with each event once**; amount must match;
  a UTR pays one payment; a claimed UTR alone confirms nothing; card money is held for the store in the
  ledger; store credit top-ups through the platform's UPI ID; refund UPI ID (sealed).
- `internal/settle`: settlement at delivery (store dues = commission, fees, GST, TDS, TCS, tip to the pilot,
  earlier cancellation charge, less the platform's coupon share and coins; lines removed after the bill
  lower the commission), prepaid credits applied, **money sell rule** (prepaid stores need credits above the
  minimum; AutoPay stores need an active mandate and dues under the limit); automatic refunds (card →
  gateway; direct UPI / cash → the store's dues carry it and the platform pays from its bank, to the source
  or the customer's refund UPI ID; waits for a destination); credit notes for refunded invoiced orders;
  payouts (pilot requests by finance, minimum and owed-balance checks, four-eyes above the threshold, bank
  file export with formula-safe cells, mark sent with the bank's reference); mandates (create, pause,
  resume, cancel; pre-debit notice then debit; fake provider for tests); GST invoices from the seller and
  the platform's fee invoice at delivery, numbered per series and financial year, PDF download (own
  invoices only); "settle due" job (after the return window: coins earned under the rule, liability
  recorded, staff ordering from their own store earn nothing, order settled); **nightly money integrity
  checks** (unbalanced transactions, store mirrors vs ledger, prepaid orders vs payments, refunds above
  paid, negative coin balances).

**Checks**
- `go vet`, `gofmt`: clean. `govulncheck`: no vulnerabilities. `go test ./...`: **all 27 packages pass**.
- End-to-end money test: claimed UTR does not confirm; store confirmation places the order; a UTR cannot
  pay twice; a wrong amount is refused; forged and stale bank callbacks refused; amount mismatch refused;
  a repeated valid callback credits once; forged Razorpay signature and tampered webhook refused; a
  duplicate webhook processed once; settlement posted once per delivery and mirrors equal the ledger;
  invoices numbered 000001, 000002; another customer cannot download an invoice; refund waits for a UPI ID,
  then goes out in the bank file and the order shows refunded with nothing left owed; the requester cannot
  approve their own large payout; a payout above what the pilot is owed is refused; a cancelled mandate
  stops the store selling; the integrity check finds nothing wrong.

**Found and fixed during the step**
- The ported pricing engine refused the new payment methods (card, platform UPI).
- Automatic refunds used the same name as requester and approver, which the four-eyes rule refused.

**Not done in this step (honest list)**
- **Size exchange** (5.16.7) — still to build (moved to step 10 with the other order types).
- **Insurance**: only the `insurance_policies` table; the partner plans on product pages, transit cover in
  the bill and pilot cover screens need a signed insurer (fake provider not yet written). (IRDAI)
- **Reconciliation jobs**: Razorpay-versus-ledger and daily bank statement import are not built.
- Chargebacks, EMI plan display, the console "Razorpay fee vs commission" page.
- Per-store bank callbacks for direct UPI (the store's confirmation and finance's UTR cover it today).
- Pilot cash holding, deposits and cash limits (step 9 with dispatch) — done in step 9.

---

### Step 9 — Dispatch, pro pilots, tracking, realtime, calls, pilot safety (2026-11-27) — Mostly done

**Built**
- Migration `0009_delivery.sql`: pilot phone-check and offer counters; order delivery fields (trip, pilot
  pay fixed at acceptance, seal number, handover photo, "no pilot found" time); `trips` (declared routes and
  live trips, PostGIS path with a GiST index), `trip_stops` (riding order along the road), `dispatch_offers`
  (**the database refuses a second open offer for one order or one pilot, and asking a pilot twice about one
  order**), `pilot_location_flags`, `sos_alerts`, `cash_collections` + `cash_deposits`, `call_sessions`,
  `route_summaries`.
- Orders now queue an `order.status` job **in the same transaction** as every status change (outbox), so
  dispatch and live updates react without the orders package knowing about them. `orders.MarkArriving`.
- `internal/realtime` (ported, then hardened): authenticated WebSocket `GET /v1/stream`, sign-in within 10 s,
  **each person joins only their own channels** (pilot, store, user, own orders, own calls; admins with
  console access watch orders and `admin:live`), Valkey pub/sub across servers, message rate limit, **the
  connection ends when the access token expires unless the app sends a fresh one** (a signed-out phone stops
  receiving within one token lifetime), permissions re-checked on each fresh token, pilots asked for a fresh
  location as soon as they connect (covers server restarts). `auth.Tokens.Check` for this.
- `internal/tracking` (ported): live locations in Valkey (memory in development), nearest search, order
  trails kept at most 24 hours, deleted after delivery once a **route summary** is saved.
- `internal/integrity` (ported with its tests): Google Play Integrity verdicts.
- `internal/dispatch` (written fresh for the new schema): tiers route → same-route stacking → nearest free
  pilot, by order tier (instant: nearest only, never stacked; 1-hour: route pilots first for a set time;
  slower tiers: route pilots until close to the promised time); one offer at a time with timeout and
  decline; widening radius each round; ops alerted after the last round (it keeps trying slowly);
  **pro-only orders offered only to pro pilots** and stacked with at most N others; **one live instant job
  per pilot**; cash limit; safety-warning limit; phone check when required; **nobody delivers their own
  order**; vehicle load (product weights) and short-range vehicles; fairness (recently asked pilots wait,
  cap on well-paid jobs per hour); acceptance re-checks everything in one transaction; live trip with stops
  in riding order; manual assignment by ops (refused for a standard pilot on a pro-only order, audited).
  Pilot pay in the ledger: delivery pay at delivery (the tip is already posted by settlement), **paid for the
  leg ridden when an order is cancelled** (from the store's dues when the store cancelled), delivery pay +
  trip back for a refused order once the store confirms the goods are back. Each posting once.
- `internal/delivery`: pilot offers; jobs (address without the receiver's phone); pickup with the store's
  code (**seal number required for high-value goods**, shown to the customer); delivery with the customer's
  code **only at the door** (fresh location within the handover radius, no recent warning; **handover photo
  required for high-value goods**); refusal at the door (also only at the door); return pickup; the store's
  "goods back". Wrong codes are counted and committed, then refused. Location over WebSocket or HTTP with
  **mock-location and impossible-jump refusal**, warnings recorded, **pilot paused after too many warnings**
  until support clears them with a note; "arriving" within 300 m; **customers see the pilot only from pickup
  to delivery** (before that an estimate; the store sees the pilot coming on its own channel); location
  shared only while online or carrying an order. Daily phone check (Play Integrity with a one-time number).
  Cash pocket, deposits worked out by the server, store confirms or disputes (a dispute alerts ops). SOS
  (rate-limited, live location attached, emergency number shown, ops acknowledge and close, audited).
  Customer tracking with a live ETA from the real distance (never a fixed promise). Console live board,
  pilot warnings, disputed deposits. Declared routes ("I travel A → B") drawn with the cached maps service.
- **In-app calls**: only between the people of one live order, no numbers; signalling relayed over our own
  live connection; coturn time-limited credentials (shared-secret scheme); calls end with the order.
- New admin actions `dispatch.act` (ops, support) and `pilots.safety` (ops). Retention job deletes location
  warnings after 90 days (setting) **(Lawyer)**. `jobs.Worker.RunReady` runs ready jobs synchronously (tests,
  admin tool). New package `github.com/coder/websocket` (DEPENDENCIES.md).

**Checks**
- `go vet`, `gofmt`: clean. `govulncheck`: no vulnerabilities. `go test ./...`: **all packages pass**.
- End-to-end delivery test: only the nearest pilot is asked, one at a time; another pilot cannot answer the
  offer; decline and expiry move to the next pilot; an expired offer cannot be accepted; the trip has its
  stops; only the assigned pilot sees the job, never with the customer's phone; no position before pickup;
  another customer cannot track; a wrong pickup code is counted; position after pickup; **mocked location,
  2 km jump and delivery far from the drop refused and recorded; three warnings pause the pilot, who cannot
  go online until support clears them**; delivery at the door; the pilot pay owed in the ledger equals the
  pay; route summary kept; cash held until the store confirms; another store cannot confirm.
- Pro-only test: never offered to standard pilots; manual assignment of a standard pilot refused; a viewer
  cannot assign; pickup without a seal and delivery without a photo refused; the customer sees the seal.
- Limits test: a pilot over the cash limit is not asked; the database refuses two open offers for one
  pilot; a customer cannot be assigned their own order. Cancel test: the leg ridden is paid once even when
  the job runs twice. Realtime test: a bad token is refused; a customer joins only their own order (not a
  pilot, store, console or another order channel); the store cannot join the order channel; status changes
  arrive live; pilots are asked for a location on connect. Calls and SOS test: no call before a pilot; a
  stranger cannot join or start a call; no signal after hang-up; SOS reaches the console; a viewer cannot
  acknowledge it; SOS cannot be attached to another person's order.

**Found and fixed during the step**
- The offer insert used one parameter as both uuid and text (PostgreSQL refused it): explicit casts.
- Second review pass: the store could join the order channel and see the pilot after pickup; a pilot on a
  break still shared location; the customer's "heading to store" distance was exact (now rounded to 100 m);
  declaring routes had no daily limit (each costs a maps call). All fixed, the first one with a test.

**Not done in this step (honest list)**
- **Batching optimiser** (VROOM) and road snapping (map matching): step 12 (rule dispatch is the fallback).
- **Push and WhatsApp notifications** for offers and alerts: step 11 (offers arrive over the live connection).
- Handover photo ownership check: photo ids are checked for shape only until the media pipeline (step 11).
- Return pickups are not dispatched: any approved pilot with the customer's return code can collect one.
- Lost-cash process after a disputed deposit (support screen), deposits to the platform for platform
  services, and per-order / per-customer cash limits (5.16.3) beyond the existing pay-at-door block.
- The pay-per-minute call masking fallback (optional setting) and Apple App Attest for iPhones.
- A customer's cancellation charge is not yet moved to the pilot in the ledger (the platform pays the leg and
  earns the charge); how to show this on invoices needs the CA **(CA)**.
- The customer's check of the IMEI / serial's last 4 digits at the door (the seal check is in place).
- Load targets (5,000 sockets, location under 2 s, first offer within 5 s): measured in step 14.
