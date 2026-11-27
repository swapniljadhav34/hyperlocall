# HyperLocall: master build prompt for the new project (two milestones)

Written 2026-11-27. This is the only document a new Claude Code session needs to build HyperLocall
from an empty folder. It merges the good parts of two earlier projects and of the owner's design
canvas, drops what did not work, and adds what was still missing.

- **Milestone 1: Backend.** Every business rule, every API, the AI systems, deployment and tests.
- **Milestone 2: Frontend.** The Customer, Partner and Pilot apps (Flutter, Android and iOS), the
  Admin web console (Flutter web), and the public website.

Everything else in this file serves those two milestones.

---

## 0. How the owner uses this file

1. Create a new, empty folder for the project (for example `C:\Users\swapn\HyperLocall`).
2. Copy this file into it as `docs/MASTER_PROMPT.md`.
3. Open Claude Code in that folder and paste:

> Read docs/MASTER_PROMPT.md completely. Create CLAUDE.md from its section 1. Then start Milestone 1,
> following the build order in section 5.19. Keep docs/PROGRESS.md up to date after every step. Report at
> the end of the milestone. Do not stop to ask about anything that section 8 already decides.

4. When a session runs out of room, open a new one and paste:

> Read docs/MASTER_PROMPT.md and docs/PROGRESS.md, then continue from the next unfinished step.

---

## 1. Rules that always apply (put these in CLAUDE.md)

### 1.1 The owner's four rules
1. Always use simple, human-readable language in code.
2. Comment every function and every variable where possible.
3. Check for probable security issues.
4. Before handing over, verify twice that the code is correct, secure and has no vulnerability.

### 1.2 How to work
- Work in small steps from the build order (sections 5.19 and 6.14). After each step run the checks.
  Write what passed and what did not into `docs/PROGRESS.md`, honestly.
- **Never commit or push unless the owner asks.** The exception is the AI engineer in production
  (Sentinel, section 5.13), which works on its own private branches and applies a change only under
  the rules of that section (owner approval for anything protected).
- **Never delete files or data without asking.**
- Do not ask about anything section 8 already decides. For a real decision, name it, finish
  everything that does not depend on it, and list it in the report.
- Mark anything that needs a professional: **(CA)** for tax and accounts, **(Lawyer)** for law.
  Every such value is an admin setting, never a constant in code.
- Prefer a small number of well-known packages. Add a package only with a clear reason, and write
  that reason in `docs/DEPENDENCIES.md`.

### 1.3 Brand and honesty
- The brand is spelled **HyperLocall**. The design canvas shows "Hyper Lacall" in places: that is a
  misspelling, fix it everywhere.
- **All art is original.** Never copy another company's logo, product shape, colours or screens.
  Phones in the art are generic. Packaged goods have no real brand names.
  - Product photos come only from licensed sources: the brand, the seller's own photo, or a licensed
    catalogue. Never scrape.
  - UPI app icons are read from the apps installed on the phone; none are bundled.
- **No dark patterns.** India's CCPA *Guidelines for Prevention and Regulation of Dark Patterns,
  2023* ban false urgency, basket sneaking, hidden charges and hard-to-cancel flows **(Lawyer)**.
  - Urgency must come from real data: the live ETA computed for this order, the real stock count
    ("Only 3 left"), the real cut-off ("Order in 25 min for delivery by 8 pm").
  - Never use fake timers, fake "people viewing" counts, or a fixed "10-minute delivery" promise.
  - Every cancel and unsubscribe is as easy as the sign-up.
- **The seller is always shown** on the product, basket, order and invoice (Consumer Protection
  (E-Commerce) Rules, 2020) **(Lawyer)**.

### 1.4 Money
- Money is whole **paise** (`int64`), rates are **basis points** (100 bp = 1%). Never use floats.
- The server prices everything. The app sends only ids and quantities; totals from the app are
  ignored.
- Every money movement is a balanced **double-entry ledger** transaction. The database refuses an
  unbalanced one.
- Every money action is **idempotent** (client order id or `Idempotency-Key` header).
- A payment counts as received only after a trusted confirmation: a signed bank callback, a
  verified gateway webhook, the store confirming its own UPI receipt, or finance entering the UTR. A
  UTR can be used once. The payer's "success" screen is never trusted.
- Every money, payment, auth and permission rule has a **server-side test**. Never trust the app.

### 1.5 Secrets, production and privacy
- Secrets (payment keys, AI keys, bank secrets) are encrypted (sealed) in the database. No API ever
  returns them; the console shows only "set / not set" and a **Test** button.
- **Production refuses to start** with any of these:
  - fake payment, SMS, maps or mandate providers;
  - printed OTPs or weak secrets;
  - an in-memory cache, or plain-http URLs.
- **Personal data** (names, phones, addresses, UPI IDs, OTPs, tokens, prescriptions) is never sent
  to an outside service unless that service needs it to do its job.
  - Logs never contain it.
  - Anything sent to an AI model is scrubbed first (section 5.13).
- **Health and identity data** (prescriptions, KYC documents) is stored apart from other data, with
  its own encryption key and stricter access.
- **Data protection:** follow India's DPDP Act 2023 and DPDP Rules 2025 **(Lawyer)**:
  - consent notices;
  - in-app data export and account deletion;
  - breach reporting;
  - a grievance officer;
  - retention jobs that delete old data.

### 1.6 Speed and battery
- Fast first: cached content shows at once, and live data replaces it quietly.
- Live 3D runs only where section 6.4 allows; it stops when idle, off screen, in Battery Saver, and
  on low-end phones.
- Respect the phone's "reduce motion" setting everywhere.

---

## 2. Reference material (read-only; take the good, leave the bad)

Read these to reuse proven ideas and code. **Never modify them.** The new repository is the only
source of truth. When you copy code, review it line by line, rename it to the new layout, and bring
its tests with it.

| Source | Path | Take |
|---|---|---|
| Current HyperLocall (Go + Flutter v3) | `C:\Users\swapn\Hyper_local_v1\hyperlocall` | Section 3.1 |
| HyperBite food project (Go + Next.js + Flutter) | `C:\Users\swapn\Zomato` | Section 3.2 |
| HyperMedia (HyperBite + the "Sentinel" AI maintenance harness) | `C:\Users\swapn\HyperMedia` | **Sentinel, ported as it is** (section 5.13): `backend/cmd/sentinel`, `backend/internal/ai`, `backend/internal/sentinel`, migration `0003_ai_ops.sql`, `docs/AI-OPERATIONS.md`. Note: the AI maintenance lives in HyperMedia, not in the Zomato folder |
| Design canvas, 291 screens on 12 pages | `https://claude.ai/code/artifact/0fd4c0ff-9b60-4ce5-9203-66c9ba71b055` | Screen list and flows (Appendix A) |
| The owner's 4 reference images | `C:\Users\swapn\Hyper_local_v1\hyperlocall\docs\brand\frontend-v3\` | The look of Home, sections, product, basket, checkout, tracking |
| Owner's pasted "master spec" | quoted in the owner's message | Ideas only (section 3.4) |

**Reading the design canvas:** use the Artifact tool with `action: "read"` and `url` above.
- `path: "project/canvas.json"` gives the index of pages and screens.
- `path: "project/<name>.dc.html"` gives one screen, for example `project/c_home.dc.html`.
- The canvas is a mock-up. Its numbers, names and some links are placeholders or wrong (its own
  "Build kit" screen lists the errors). Follow this file wherever they differ.

---

## 3. What to keep, fix and drop (analysis of the earlier work)

### 3.1 From the current HyperLocall project: KEEP (proven, tested)
- **Go modular monolith** layout:
  - `cmd/` for executables, `internal/<area>` for packages;
  - numbered SQL migrations (never edit an applied one);
  - `httpx` helpers (JSON, errors, limits, security headers).
- **Auth:**
  - phone OTP with HMAC-hashed codes, attempt limits, per-IP, per-phone and per-day limits;
  - 15-minute access tokens with refresh tokens that rotate on every use (a replay revokes the
    whole session);
  - web apps keep the refresh token in an HttpOnly cookie, one per app;
  - admins: argon2id password, TOTP, recovery codes, lockout.
- **Store permissions** (`perms`): owner, manager, packer. Money decisions belong to the owner
  alone. The admin can switch off any manager power and cap a manager's offer size.
- **Pricing engine** (`pricing`):
  - pure functions, used by the cart, checkout, invoices and the admin simulator;
  - fee types: delivery, platform, small-cart, surge, rain, late-night;
  - waivers shown as "₹25 → FREE";
  - GST lines, commission, TDS, TCS, pilot pay, platform margin, rounding.
- **Versioned pricing config** (`pricecfg`): draft → simulate → publish → roll back.
- **Ledger** with a database check that refuses unbalanced entries, and append-only money tables
  (`0007_append_only`).
- **Direct UPI:**
  - goods are paid straight to the store's UPI ID; parcels to the platform's UPI ID;
  - signed bank callbacks (HMAC, 5-minute window, amount and reference checks, unique UTR);
  - the store taps "received" for its own money;
  - the UTR claim screen.
- **Vendor dues** (`vendorpay`): prepaid platform credits, or a UPI AutoPay mandate; a store whose
  mandate is cancelled is blocked.
- **Payouts** from the platform's own bank account: bank-file and bank-API modes, written to the
  ledger.
- **Dispatch:**
  - route pilots ("I travel A → B at 9:00") get first chance for slower tiers;
  - same-route stacking;
  - the nearest free fast pilot;
  - one offer at a time, stacked trip stops ordered along the road.
- **Pilot safety:**
  - mocked-location flags, impossible speed and jumps, distance from the drop;
  - delivery code with limited guesses and constant-time compare;
  - Google Play Integrity check (`integrity`).
- **Tracking:** rider locations only in Valkey or Redis, never in PostgreSQL.
- **Maps cost control** (`maps`):
  - every answer cached for 30 days or less, with rounded coordinates;
  - single-flight requests and daily budgets per API;
  - a free fallback when the budget is used up;
  - no maps call per keystroke.
- **Notifications** (`notify`): our own inbox, sent over the live connection first; FCM and APNs
  are optional.
- **Job queue in PostgreSQL** (`jobs`): enqueued in the same transaction as the change (outbox),
  idempotent, retried safely. This is better than a separate Redis queue for money correctness.
- **Uploads** (`media`):
  - real file type detection, size limits, decompression-bomb limits;
  - JPEG and PNG re-encoded to strip hidden data;
  - random names;
  - SSRF guard on image URLs.
- **Spreadsheets:** zip-bomb and row limits on bulk import; formula-injection guard on CSV export.
- **Shop sections with spec fields** (`catalog/sections.go`):
  - required fields per section, country of origin, BIS licence for toys;
  - open-box grades A, B, C with battery health and an IMEI or serial number;
  - value tiers;
  - the GST rate step by price for clothes and footwear **(CA)**.
- **Pro pilots and high-value goods:** pilot tier `standard` or `pro`; admin-marked high-value and
  open-box items go to pro pilots only; the store needs the "accept high-value" permission (5.17).
- **Service switchboard** (`services`): Off, Testing (listed phones only) or Live (all cities or
  chosen ones). A licence rule applies, and the server refuses orders for anything not live.
- **Festivals:** a name, a greeting and dates; stores join with offers; a badge on products.
- **Store offers and ads with admin approval**; low-stock alerts.
- **Audit log** for every admin change; **four-eyes** approval for large payouts.
- **Flutter look ideas:**
  - the "Studio" tokens (warm off-white Day, Midnight navy Night), saffron `#F4741C` with navy
    `#1C2444` labels, and a contrast test;
  - the floating basket pill with fly-to-basket and squash-and-stretch;
  - the self-drawing tick, rolling numbers and press-to-sink;
  - SVG compiled with `vector_graphics_compiler`;
  - Thermion (Google Filament) 3D with a battery guard;
  - the photo-to-3D pipeline plan (F2b).
- **Tests style:** real PostgreSQL in tests, full end-to-end journeys through the HTTP API, and an
  authorisation test for each role.

### 3.2 From the HyperBite (Zomato) project: KEEP
- A **pluggable `PaymentProvider` interface**, switchable by the admin:
  - zero-fee direct UPI;
  - a gateway (Razorpay);
  - cash on delivery with limits.
- The **pricing engine with an admin bill simulator**, and money rules identical to 3.1.
- **ESC/POS printing:**
  - kitchen tickets (KOT) and customer bills;
  - labels (EAN-13 barcode, loose item, shelf, packing, returns);
  - a printer setup wizard, a queue that waits while the printer is offline, reprint and history.
  - Packing labels never show the customer's phone or the delivery code.
- **Sales modes per category:**
  - shop-wise (choose a shop);
  - pooled best price (platform picks the seller, seller name shown);
  - choose seller (compare offers);
  - mixed.
  A change applies to new baskets only.
- **Delivery tiers:** Instant, 1 hour, 4 hours, Same day. A tier that cannot be met right now is
  **hidden**, never greyed out. Charges are per tier and per zone.
- **Allocation** of which seller fills an order: stock for every item, then the tier can be met,
  then the lowest total, then rating. Orders are not split unless the category allows it.
- **Address confidence** (high, medium, low):
  - the customer's confirmed pin is the truth;
  - a Plus Code for every pin;
  - a landmark is required when confidence is low;
  - an optional door photo;
  - an admin locality dictionary to fix village and area names.
- **Live tracking smoothness:**
  - pilot sends every 3–5 s while on a job, with accuracy, speed and heading;
  - jumps are rejected and points snapped to roads;
  - the app moves the icon smoothly between points;
  - "last updated" is shown when the signal drops;
  - location is shared only from pickup to delivery;
  - live points are deleted soon after, keeping only a route summary.
- **Hero types** (image, animated, 3D model, short video, countdown to a real event) with:
  - scheduling, targeting and preview;
  - a fallback when the hero cannot load;
  - size limits and a static image on low-end phones.
- **Theme packs** for festivals: scheduled, previewed, rolled back, contrast-checked, data only
  (never code), cached on the phone.
- **GTIN catalogue:**
  - master product id, GTIN with check digit, partner SKU, IMEI or serial per unit, HSN or SAC;
  - bulk templates and validation;
  - duplicate detection;
  - licensed brand images shared by all sellers.
- **Quality targets:**
  - cold start under 2 s on a mid-range Android;
  - live rider update reaches the customer in under 2 s (p95);
  - crash-free sessions at least 99.5%;
  - fewer than 1% of orders need manual help.
- **Operations gaps it listed (now in scope):**
  - cash-on-delivery limits and deposits; returns; disputes with photo and OTP proof;
  - grocery substitutions; partner capacity and cut-offs; a peak-day plan; a status page;
  - Marathi; low-connectivity browsing; WhatsApp ordering;
  - fraud controls (fake GPS, fake shops, refund and coupon abuse);
  - dispatch fairness; analytics funnels; a demo environment.

### 3.3 FIX or DROP (what went wrong before)
| Problem seen | Decision |
|---|---|
| Two backends and two mobile stacks in HyperBite | One Go backend, one Flutter codebase for every app |
| The server held no look settings (frontend v3 rule) | **Reversed by the owner on 2026-11-27:** the admin now runs a complete **theme engine** (section 5.9). Themes stay data, never code |
| Big rectangular section tiles on Home | **Small service tabs** on Home and Explore; tapping one shows that category's products in place (section 6.6) |
| One store chosen per section; no store page | Many stores, each with its own **store hero** above its products |
| Pilot's real phone number sent to customers | **No real numbers shown:** in-app voice calls by default (free); a paid masking provider is an optional setting |
| Tracking polled every 10 s | WebSocket push, with a timed refresh only as fallback |
| In-memory cache possible in production | Production refuses it (section 1.5) |
| Broken or missing images showed blank boxes | Image pipeline, placeholders, nightly link checker, "Broken media" report (section 5.10) |
| Broken links between screens in the design | A route table per app, with a test that every route opens and goes back correctly (section 6.5) |
| Separate Store Manager app | **Merged into the Partner app** with role-based screens |
| 70 near-identical per-service screens in the design (14 services × 5) | **5 templates** driven by the admin's category set-up (section 6.9) |
| Watch apps (7 screens) | Not at launch. Phone notifications and live order notifications cover glances |
| "App closed" screens | Dropped: an app cannot show a screen as it is closed. "Close" moments become the sign-out, end-of-shift and end-of-day animations |
| A cash "Hyper wallet" | Not at launch **(Lawyer: RBI prepaid-instrument rules)**. Refunds go back to the source; loyalty is **coins** (reward points, not money). Gift cards are built behind a switch that stays off until the lawyer clears them |
| Recipes, electric-scooter rental | Later (switch off). Not part of launch |
| Many plan files that drifted apart | One master prompt (this file) plus `docs/PROGRESS.md` and `docs/DECISIONS.md` |
| Fixed "10 Mins" in the art | Show the live ETA computed per order |
| Generic green buttons in the design canvas | The default theme is the owner's **Saffron and Navy**. The canvas's green look ships as a second preset the admin can choose |

### 3.4 From the owner's pasted spec: TAKE and LEAVE
| Take | Leave |
|---|---|
| 17 services under one account | Launching all 17 at once. Build all; switch each on when its partners and licences are ready |
| Walk-in **POS billing** in the store, sharing stock with online orders | `melos` (Dart pub workspaces now do this natively; add melos only if needed) |
| **Morning subscriptions** (milk, bread, eggs) with a 10 pm cut-off | Asynq or a Redis job queue (the PostgreSQL outbox queue is safer for money) |
| WhatsApp order updates (approved templates, opt-in) | MinIO (check its current licence; default to any S3-compatible store, section 5.15) |
| Offline POS queue on the phone (Drift) | "No flat UI ever": instead, use 3D where it helps and a light image where speed matters (admin choice) |
| Atomic stock holds in Redis at checkout | Five separate role apps: four are enough (Customer, Partner, Pilot, Admin) |
| Pre-signed upload URLs for media | Glowing green conversion buttons as the default look |
| Idempotency-Key header on every write | Firebase as a requirement (optional for push only) |
| Heavy vehicles, helpers, multi-stop trips | Anything that claims a fixed delivery minute |

---

## 4. The product

### 4.1 Apps
| App | Platform | Who | Look (default theme) |
|---|---|---|---|
| **Customer** | Flutter: Android, iOS; same code as a mobile web app in a 480 px frame | Shoppers and service bookers | Day "Studio" for browsing; Midnight for basket, checkout and payment |
| **Partner** | Flutter: Android, iOS, tablet | Store owners, managers, staff, packers, service professionals | Day Studio with a teal accent; urgent alerts in amber |
| **Pilot** | Flutter: Android, iOS | Delivery pilots and drivers (bicycle, bike, three-wheeler, truck) | Midnight always, amber buttons with navy labels (readable in sun, kind to OLED batteries) |
| **Admin** | Flutter web (desktop and tablet), installable | Owner, ops, finance, support, catalog, marketing | Light, flat, dark side menu |
| **Website** | Plain static HTML (no scripts) | Google search, store links, policies | Same tokens |

### 4.2 Services (data, not code)
Services live in a table the admin edits: groups → services → categories. A new category needs no
app release as long as it uses an existing "how it is sold" template.

| Group | Service | How it is sold | Fulfilled by | Licence gate | Starts |
|---|---|---|---|---|---|
| Retail & Goods | Essentials (groceries, fruits & veg, daily needs, subscriptions) | Product order | Bicycle or bike | FSSAI shown for food sellers | Live |
| Retail & Goods | Electronics & Mobiles (with full specs, open-box) | Product order | Bike; heavy for large items | Seller GST; warranty info | Live |
| Retail & Goods | Fashion (clothes, footwear, sizes, exchange) | Product order | Bicycle or bike | None | Live |
| Retail & Goods | Stationery & Toys | Product order | Bicycle or bike | BIS licence for toys | Live |
| Retail & Goods | Home & More | Product order | Bike or heavy | None | Live |
| Retail & Goods | Garden & Farm | Product order | Bike or heavy | Seed, fertiliser, pesticide dealer licences | Testing |
| Home Services | Grooming (salon at home or at the salon) | Home visit or appointment | Professional with kit | ID and police verification | Testing |
| Home Services | Repairs (electrician, plumber, mechanic, installation) | Home visit | Technician | ID and police verification | Testing |
| Home Services | Pet Care | Home visit or pickup and drop | Bike pilot or visiting vet | Vet registration | Off |
| Mobility & Pickups | Parcel & Transport (documents, goods, shifting) | Pickup and drop | Bicycle, bike, three-wheeler, mini truck | DL, RC, insurance, PUC, permits | Live (parcel); Testing (heavy) |
| Mobility & Pickups | Scrap & Junk (sell by weight) | Pickup | Three-wheeler or loader | Verified weighing scale; e-waste recycler | Off |
| Mobility & Pickups | Cabs (city and outstation) | Ride | Driver | **State aggregator licence (Motor Vehicle Aggregator Guidelines 2025)** | Off |
| Business & Pro | Printing (upload, print, deliver) | Product order (from a file) | Bicycle or bike | None; files auto-deleted | Live |
| Business & Pro | Legal & Docs (notary, stamp paper, agent visit) | Home visit | Agent | Advocate or notary registration where needed | Off |
| Business & Pro | Events & Rental (deposit, return pickup) | Rental | Heavy vehicle | None | Off |
| Health & Community | Healthcare (medicines, nurse, sample collection) | Product order with prescription; home visit | Bike pilot, nurse, collector | Pharmacy drug licence and pharmacist; Schedule H/H1 checks | Off |
| Health & Community | Community (local drives, donations) | Booking | Coordinator and supplies pilot | None | Off |
| Food | Food from restaurants | Product order with options | Bike | FSSAI; platform pays GST under s.9(5) **(CA)** | Off |

**Visibility rule (owner, 2026-11-27).** A service tab, and its categories, banners and search
results, appears only when **all** of these are true. Otherwise it is hidden completely.
1. The switchboard has it live in this city, or testing for this phone.
2. Its licence gate is confirmed.
3. At least one approved business is active (open now, or taking scheduled orders), covers this
   location, and has at least one thing to sell or book.

### 4.3 Three engines behind every service
- **Commerce:** catalogue → basket → quote → order → pack → deliver. Used for goods, food,
  medicines and printing.
- **Booking:**
  - a job menu with fixed prices, slots and professionals;
  - a start code, before and after photos;
  - extras only with the customer's approval in the app;
  - a guarantee period.
- **Logistics:**
  - pickup, drop and up to 3 stops;
  - vehicle class, helpers, and who pays (sender or receiver);
  - "no cash, gold or banned goods" confirmation, photos at pickup;
  - pickup and drop codes.

All three share dispatch, tracking, payments, ledger, invoices, support, ratings and cancellations.

### 4.4 Delivery tiers (per zone, set by the admin)
- **Tiers:** Instant ("usually within the hour", with the live ETA), 1 hour, 4 hours, Same day
  (by a cut-off), and Scheduled (customer picks a slot).
- Only tiers that can be met right now are shown, each with its charge before payment.
- Surge is off at launch; when switched on, customers see a clear notice.

---

## 5. Milestone 1: Backend

### 5.1 Stack
- **Go** (latest stable, pinned), modular monolith, `net/http` with Go 1.22+ routing.
- **pgx** with **sqlc** for type-safe queries.
- **PostgreSQL 16+ with PostGIS.** Valkey (Redis-compatible, BSD licence) for:
  - cache and rate limits;
  - live locations and the geo index;
  - stock holds (Lua scripts for atomic hold and release);
  - pub/sub for WebSockets across servers.
- **WebSockets** for live updates; an OpenAPI 3 spec generated from the code and checked by a test.
- **Python jobs** (containers that start on a schedule or on demand, do their work and exit):
  - `ai-forecast` (inventory, 5.12.2);
  - `media3d` (photo to 3D, 5.12.3).
- **Routing sidecars:** OSRM and VROOM containers (5.12.1).
- **Docker Compose + Caddy** on one VM in an Indian region to start (section 5.15). The same images
  scale to more VMs later.

### 5.2 Repository layout
```
server/                 Go API and worker (cmd/api, cmd/worker, cmd/seed, cmd/admintool, internal/...)
server/internal/db/migrations/NNNN_name.sql
ai/forecast/            Python inventory forecasting service
ai/media3d/             Python photo-to-3D service
mobile/kit/             shared Flutter package (tokens, theme engine client, widgets, API client, 3D stage)
mobile/customer/  mobile/partner/  mobile/pilot/  mobile/admin/   (admin = Flutter web)
web/site/               static public website (script builds it)
deploy/                 compose files, Caddy, backups, monitoring, OSRM data scripts
scripts/                SVG build, asset pipeline, dependency updates
docs/                   MASTER_PROMPT.md, PROGRESS.md, DECISIONS.md, DEPENDENCIES.md, RUNBOOK.md, SECURITY.md
```

### 5.3 Modules and their rules
Each is a package under `server/internal/`. Each starts with a plain comment saying what it does.

**Identity and people**
- `auth`:
  - phone OTP for customers, partners and pilots;
  - email + argon2id + TOTP + recovery codes for admins;
  - token rotation, web cookies, device sessions list with "sign out everywhere".
- `users`:
  - profile, addresses with confidence, Plus Code and landmark;
  - consents (location, marketing, WhatsApp) with time and version;
  - data export (a ZIP of JSON) and account deletion (soft delete, then hard delete after the
    legal hold).
- `partners`:
  - business registration and business type;
  - licences by category, with expiry reminders;
  - KYC (PAN, GSTIN optional, bank account with penny-drop check);
  - staff and roles (owner, manager, staff, packer, professional);
  - shifts, opening hours with windows that cross midnight, busy mode, holidays, capacity per hour.
- `perms`: one place that answers "may this person do this". Covers store roles and admin roles
  (owner, ops, finance, support, catalog, marketing, viewer). Money decisions are owner-only.
- `pilots`:
  - onboarding, documents by vehicle class, training completion, home store or zone;
  - shift slots, online and offline, breaks;
  - safety checks, Play Integrity, cash limit, incentives, ratings, SOS;
  - gig-worker details for the government portal (Code on Social Security, 2020) **(Lawyer)**.

**Catalogue and stock**
- `catalog`:
  - master products (GTIN, HSN/SAC, brand, unit, country of origin);
  - section spec templates, fully specified for electronics and mobiles: display, processor,
    RAM/storage, camera, battery, connectivity, build, warranty, in the box, weight, size, water
    rating;
  - variants (size, colour) by style group; open-box grades;
  - licensed brand images; partner offers (seller, price, MRP, stock, tiers);
  - bulk upload with row validation and duplicate detection; a "missing image" report.
- `inventory`:
  - stock per store, with holds at checkout (released on timeout);
  - batches with expiry (first-expiring first out);
  - purchase orders, goods received, shortage disputes, put-away, stock counts, wastage;
  - low-stock and expiry alerts;
  - **POS sales** that share stock with online orders;
  - offline POS sales sync with idempotency keys.
- `offers`:
  - store offers (percent or flat, product or store, dates, within the manager's cap);
  - platform coupons (rules, limits, per-user caps, abuse checks);
  - festival joins.
- `coins`:
  - reward points earned after the return window;
  - 12-month expiry, a per-product cap set by the store, an admin cap;
  - a ledger liability; not cash, not transferable.

**Ordering**
- `pricing` + `pricecfg`: as in 3.1, plus:
  - per-tier and per-zone delivery charges;
  - service visit charges, helper and waiting charges;
  - deposits for rentals, scrap rates per kg;
  - cancellation stage charges.
  All are versioned and simulated before publishing.
- `tax`:
  - GST per HSN/SAC; seller GST and platform-fee GST kept separate;
  - s.9(5) for restaurant food and notified services; TCS (s.52); TDS (s.194-O);
  - e-invoice and e-way bill thresholds.
  Every rate is a setting **(CA)**.
- `cart`:
  - quote only; per-store groups (one order per store, because each store is paid directly);
  - stock and price checked again at payment.
- `orders` (goods):
  - status machine: payment_pending → placed → accepted → packing → ready → picked_up → arriving →
    delivered → rated → settled;
  - exceptions: payment failed, store rejected, substitution, customer unreachable, refused,
    returned to store, cancelled.
- `substitutions`: the store proposes a replacement or a smaller quantity; the customer accepts or
  rejects within the item-reply window; the price difference is handled.
- `bookings` (services):
  - slots, professional matching, start code, before and after photos;
  - extras approved by the customer in the app;
  - guarantee claims, prescription gate.
- `logistics` (parcel, transport, scrap, rental):
  - vehicle classes (bicycle 8 kg/2 km, bike 20 kg/7 km, three-wheeler 500 kg/15 km, mini truck
    750 kg/25 km; all settings);
  - stops, helpers, who pays, banned-goods confirmation;
  - scrap weighing with a photo of the scale, rental deposits and return pickups.
- `subscriptions`:
  - daily, alternate-day or weekly items;
  - a 22:00 cut-off, the next-day list built at 22:05, pick lists at 04:30, a 05:30–07:30
    delivery window (all settings);
  - pause and vacation;
  - paid per delivery, or by UPI AutoPay mandate with the pre-debit notice.
- `returns` and `cancellations`:
  - stage-based self-serve cancel (placed, packing: free; after pickup: return only); refund
    preview before confirming;
  - who caused it decides who pays;
  - pilots are paid for legs ridden;
  - return windows per category (goods 7 days, fresh 24 hours; settings);
  - photo proof, return pickup with a code, store inspection, disputes with a decision timeline;
  - manager review above an amount; refund to the source, or to a refund UPI ID the customer enters.
- `reviews`: store, product, pilot and professional ratings, photo reviews, moderation, replies.

**Delivery**
- `dispatch`:
  - the tiers in 4.4; route pilots, same-route stacking and nearest-free (as in 3.1);
  - the AI batching optimiser on top (5.12.1);
  - vehicle class and capacity matching;
  - **fairness** (rotate offers, cap the best jobs per pilot per hour);
  - one live instant job per pilot.
- `tracking`:
  - locations in Valkey; the privacy window (pickup to delivery); map matching;
  - "arriving" within about 300 m;
  - live points deleted after 24 hours, keeping a route summary for disputes;
  - location flags purged after 90 days (setting).
- `realtime`:
  - authenticated WebSocket; a principal may only join its own channels;
  - Redis pub/sub across servers;
  - the server asks online pilots for a fresh location after a restart.
- `calls`:
  - in-app voice calls (WebRTC audio, signalling over our WebSocket, coturn on the VM) between
    customer and pilot, store or professional;
  - only during the job, with no phone numbers shown;
  - a pay-per-minute masking provider is an optional setting for phones where the app call fails.

**Money**
- `payments`, a provider interface with these providers:
  - `upi_store` (direct to the store);
  - `upi_platform` (for services the platform sells, and parcels);
  - `upi_at_door`;
  - `cash` (with per-pilot cash limits and deposits);
  - `razorpay` (cards, EMI, netbanking; first for electronics);
  - `fake` (tests only; production refuses it).
  Each provider also has: webhooks verified over the raw body, a reconciliation job, and refunds
  through the provider with ledger entries.
- `vendorpay`, `payouts`, `ledger`: as in 3.1, plus:
  - money integrity checks every night (ledger balances, payment versus order totals, coins);
  - daily bank reconciliation;
  - chargebacks.
- `invoices`:
  - GST invoices from the seller, and the platform invoice for its fees;
  - sequential numbers per financial year; credit notes for refunds;
  - business invoices with the customer's GSTIN; PDF.

**Communication and support**
- `notify`:
  - our own inbox and the live connection first; FCM and APNs optional;
  - WhatsApp templates (Meta Cloud API or a provider) with opt-in;
  - SMS with DLT registration;
  - quiet hours; collapse keys per order.
- `support`:
  - tickets and in-order chat; disputes with evidence;
  - the grievance officer flow (acknowledge in 48 hours, resolve in a month) **(Lawyer)**;
  - canned replies.
- `whatsapp_orders`: optional ordering by WhatsApp for phone-only customers. A team member builds
  the basket in the console, and the customer pays a UPI link.

**Look and content (admin-managed)**
- `experience`, `themes`, `media`, `cms`: section 5.9 and 5.10.
- `switchboard` (services on, testing or off) and `flags` (feature switches, cached 15 s).

**Platform**
- `settings`: every business setting with type, limits and help text; secrets sealed.
- `audit`: every admin change and every AI engineer action (who, what, before, after, IP).
- `jobs`: the PostgreSQL outbox queue with retries and a dead-letter view in the console.
- `maps`: as in 3.1. Routes come from OSRM (free, self-hosted). Paid maps only for address search
  and reverse geocoding, with daily budgets.
- `printing`:
  - ESC/POS formats for 58 and 80 mm printers;
  - KOT, bill, labels (EAN-13 with check digit) and packing slip;
  - A4 PDF fallback.
- `reports`: sales, tax (GSTR summaries, TCS, TDS), partner statements, payout register, refunds and
  credit notes, pilot earnings; CSV with the formula-injection guard.
- `ops`: health, metrics, synthetic journeys, the AI engineer (5.13).

### 5.4 The single app start call
`GET /v1/experience?app=customer&lat=..&lng=..` returns, with an ETag (an unchanged answer is a 304):
- the **theme**: version, manifest URL and hash (5.9);
- the visible **service tabs** for this place, with their order, names, icons (image, animated or
  3D, plus a fallback) and accent colours;
- **banners and heroes** per tab, already filtered by schedule, city and audience;
- **flags**, the minimum app version, the text pack version and the support contacts.

The answer is cached per area (geohash-6) for 60 seconds. The app shows its last saved copy at once
and replaces it when the new one arrives.

### 5.5 Main API areas
Write the full OpenAPI spec; these are the groups:
- **Auth:** OTP send and verify, refresh, logout; admin login with TOTP; sessions.
- **Customer:**
  - experience, tab feed (`GET /v1/tabs/{key}/feed`), stores and their heroes;
  - products with offers and specs; search with typo and Hinglish tolerance; filters;
  - wishlist, buy again, basket quote, orders, payments (claim UTR), tracking;
  - cancellation preview and confirm, substitutions, returns, reviews;
  - bookings and slots, logistics quote and booking, subscriptions;
  - coupons, coins, referrals, notifications, support chat;
  - addresses (search, reverse geocode, confidence), consents, export, delete.
- **Partner:**
  - store, staff, roles, licences, KYC; order board actions; packing scan; handover code;
  - inventory, POS sales and sync, purchase orders, goods received, stock counts, expiry;
  - prices and offers, ads, store hero;
  - returns inspection, complaints, earnings, statements, credits and mandate;
  - professional jobs; suggested purchase orders (AI).
- **Pilot:**
  - profile, documents, vehicle, slots, status, location over WebSocket;
  - offers accept and decline, trips, scan bags, pickup and deliver codes;
  - cash collection and deposit, earnings, payout UPI ID;
  - SOS, device check, chat and in-app calls (no numbers shown).
- **Admin:**
  - every list and approval in the console (6.10);
  - theme studio, media library, tabs, banners, heroes;
  - switchboard and category set-up, rate cards, policies, tax settings, pricing config;
  - AI centre, ops incidents, settings, audit, reports.
- **Webhooks:** bank callbacks, Razorpay, mandate bank, payout bank, WhatsApp delivery status,
  telephony. Each is verified and replay-safe.
- **Realtime:** `GET /v1/stream` (WebSocket): order status, pilot location, new orders, job offers,
  console live map.

### 5.6 Security checklist (each one has a test)
- **Prices and money:** the app cannot change prices, totals, fees, coupons or stage charges.
- **Payments:**
  - forged or replayed bank callbacks and webhooks are refused;
  - an amount mismatch is refused;
  - a UTR cannot be reused.
- **Login and sessions:**
  - OTP brute force and SMS-cost attacks are limited;
  - a refresh-token replay revokes the session;
  - an admin lockout and TOTP are required.
- **Access:**
  - every read checks access: no one reads another's order, address, location, chat or invoice;
  - an authorisation-matrix test covers every route × every role.
- **Pilot fraud:** fake GPS, impossible speed, delivery far from the drop, guessed codes, rooted or
  modified app.
- **Customer and partner abuse:** refund, coupon, referral, return (repeat offenders flagged),
  fake shops, fake pilots.
- **Uploads:** type sniffing, size and bomb limits, re-encoding, EXIF stripped, SSRF guard.
- **Imports and exports:** spreadsheet bombs; CSV formula injection.
- **Server hardening:**
  - rate limits per IP and per user; body size limits and timeouts;
  - a strict Content-Security-Policy on web apps; CSRF header check;
  - secrets sealed and never returned.
- **Theme and hero files:** checked against a schema and size limits; never code; asset hashes
  checked on the phone.
- **AI engineer:** limited powers, approvals and audit (5.13).
- **Supply chain:** dependency scanning (govulncheck, OSV), pinned versions, Dependabot weekly.

### 5.7 Speed targets (measured in tests or load tests)
- **Server latency (p95):**
  - API reads under 150 ms and writes under 300 ms at 200 requests per second on the launch VM;
  - experience call under 50 ms when cached.
- **Live updates:**
  - a pilot location reaches the customer in under 2 s (p95);
  - 5,000 concurrent WebSockets on one server (keep the existing `wsload` tool idea).
- **Dispatch:** the first pilot is offered the job within 5 s of the store pressing "packed" for
  Instant orders.
- **Media:** images served from a CDN as WebP or AVIF in fixed sizes, with a blurhash placeholder in
  the API.

### 5.8 Data model essentials (tables, by area)
- **People:** users, addresses, consents, sessions, admin_users.
- **Partners:** partners, stores, staff, licences, kyc_documents (separate encrypted store),
  pilots, pilot_documents, vehicles, shifts.
- **Catalogue and stock:** products, product_specs, offers, stock, stock_holds, batches,
  purchase_orders, grns, stock_counts.
- **Orders and jobs:** carts are not stored (the quote only); orders, order_items, substitutions,
  bookings, jobs, logistics_jobs, stops, subscriptions, subscription_runs, returns, disputes.
- **Delivery:** trips, trip_stops, dispatch_offers.
- **Money:** payments, payment_events, refunds, ledger_entries, ledger_accounts, payouts,
  vendor_credits, mandates, invoices, credit_notes, coins_entries.
- **Content and look:** services, categories, category_config, switchboard, theme_packs,
  media_assets, tabs, banners, heroes, festivals, texts.
- **Platform:** settings, flags, audit_log, jobs, incidents, ai_actions.

### 5.9 Theme engine (owner request, 2026-11-27)
The admin controls the whole look of each app from launch to close, without an app release.
- **A theme pack** is JSON plus asset files, never code. Its version, schedule (start, end, cities)
  and scope (all apps, one app, or a festival) are stored with it.
- **Tokens:**
  - **colours** for Day and Night: canvas, surface, raised surface, recess, ink, ink2, muted,
    accent, on-accent, action gradient start and end, success, warning, danger, sale, link;
  - a colour per service tab;
  - **type:** family chosen from the fonts bundled in the app (Montserrat, Inter, Noto Sans
    Devanagari), and a size scale;
  - **shape:** radius scale;
  - **depth style:** flat, soft, studio (raised with a lit edge) or glass;
  - **buttons:** primary style (solid, gradient, raised 3D, outline), shape (pill or rounded),
    label case, press effect;
  - **icon style:** outline SVG or 3D image;
  - **motion:** speed scale; transition type (fade, slide, shared axis, scale); spring strength;
  - **loader:** skeleton shimmer, pulse, or a brand animation;
  - **haptics** level; **sound** off by default; celebration on order placed (on or off);
  - **splash:** animation file, background, and length of 1.5 s at most;
  - **close moments:** sign-out, end-of-shift and end-of-day animations.
- **Checks before publishing** (the server refuses a failing pack):
  - JSON schema;
  - every text and button colour pair passes WCAG AA (4.5:1);
  - total size under 5 MB, with large files fetched on demand;
  - each animation under 500 KB;
  - every asset has a fallback.
- **Workflow:**
  - draft → preview on device frames (Day and Night, each app) → publish → one-click roll back;
  - four-eyes approval for packs shown to everyone.
- **On the phone:**
  - the manifest and assets are checked by hash and cached;
  - the last good theme is used offline;
  - an invalid pack is ignored, and the built-in default stays.
- **Built-in presets:**
  - **Saffron & Navy** (default; Day "Studio" off-white `#E4E1DC` + Midnight `#0E1428`; action
    saffron `#F4741C` with navy `#1C2444` labels);
  - **Fresh Green** (the design canvas: surface `#E7E4E0`, CTA gradient `#2FC873` → `#C9E23F`
    with dark labels);
  - a **Festival** template.

### 5.10 Media, banners, heroes and texts (admin-managed)
- **Media slots.** Every picture place in the apps is a slot: service tab icon, banner, store hero,
  product hero, category tile, empty state, splash.
  - For each slot the admin picks the kind: **image**, **animated** (Lottie JSON), **3D model**
    (GLB) or **short video**.
  - An image fallback is always required.
  - Low-end phones and Battery Saver get the fallback.
- **The admin manages** the text and picture of every service tab, every banner (per tab), store
  heroes (stores propose, the admin approves), product photos and texts on the master catalogue
  (stores propose, the admin approves), and the order of tabs and banners.
- **Image pipeline:**
  - on upload: check, re-encode, make sizes (96, 240, 480, 960 px) in WebP and AVIF, and a blurhash;
  - optional background removal for product photos.
- **Broken media:**
  - a nightly job checks every referenced file and link;
  - anything broken is swapped for its fallback and listed in the console's "Broken media" report;
  - the apps never show a broken-image icon, only the placeholder.
- **Texts:** every customer-facing string the admin may edit has English, Hindi and Marathi fields.
  The app's own strings use ARB files.

### 5.11 Seed and demo data
- `cmd/seed` fills an EMPTY development database:
  - one demo city with zones;
  - 10 stores across the live services, each with a hero;
  - 300 original products (made-up brands, no real trademarks), electronics with full specs;
  - 8 pilots across vehicle classes;
  - 3 professionals, coupons, a festival, banners per tab, two theme packs.
- It refuses to run in production or on a database that already has stores.

### 5.12 AI systems for operations

#### 5.12.1 Route optimisation (pilots)
- **Self-hosted, open source:**
  - **OSRM** (BSD-2) on OpenStreetMap data for the launch states (ODbL, attribution shown in the
    apps), with car, bike and bicycle profiles;
  - **VROOM** (BSD-2), which solves pickup-and-delivery with time windows, vehicle capacities,
    skills and driver breaks.
  - Google OR-Tools (Apache 2.0) is the fallback solver if VROOM does not fit.
- **What it does:**
  - **Batching:** every 20 s per zone, pending pickups and drops plus available pilots are solved
    together, so one pilot carries orders that share a road. Respect tier windows, vehicle class and
    capacity, and at most N stops (setting).
  - **Heavy vehicles:** multi-stop plans for transport and rentals.
  - **ETA:** the OSRM duration times a correction factor learned per zone and hour from real trips.
    Start with a simple regression; move to gradient boosting once there are 5,000+ trips.
- **Safety and cost:**
  - the solver has a 2 s time limit; if it fails or times out, the rule-based dispatch (3.1) runs
    unchanged;
  - it never moves a job a pilot already accepted;
  - fairness rules still apply.
- **Admin:** per-zone settings, a "what the solver did" log, and before/after distance per day.

#### 5.12.2 Inventory forecasting and reorder suggestions (stores)
- **Service:** `ai-forecast` (Python, CPU, nightly) forecasts demand per store × product for 14 days.
- **Models:** start with a strong classical baseline, **StatsForecast** (AutoETS; Croston/TSB for
  items that sell rarely). Then try a permissively licensed time-series foundation model zero-shot,
  for example:
  - **Chronos-Bolt or Chronos-2** (Amazon);
  - **TiRex-2** (Apache 2.0);
  - **TimesFM 2.5** (Apache 2.0).
  **Check each model card's licence at build time.** Some newer releases (for example TimesFM 3
  weights) are non-commercial and must not be used.
  - Per product, use whichever wins a backtest on error (WAPE).
  - Inputs: day of week, the festival calendar, offers, and optionally the weather.
- **Outputs:**
  - reorder point (demand during lead time plus safety stock at the chosen service level);
  - suggested order quantity rounded to pack size and minimum order;
  - expiry risk with a markdown suggestion;
  - dead-stock alerts and festival preparation lists.
- **Rules:**
  - the store sees a **Suggested purchase order** it can edit and approve. Nothing is bought
    automatically;
  - products with less than 8 weeks of history use the rule-based low-stock alert;
  - the console shows forecast accuracy per store.

#### 5.12.3 Photo to 3D (product and store media)
- **Pipeline:** cut-out (rembg, MIT) → depth estimate (Depth Anything V2 **Small**, Apache 2.0; the
  larger versions are non-commercial) → a relief GLB model → a studio-lit WebP render for lists.
- Optional TripoSR on a GPU machine for hero products, only if the owner approves the GPU cost.
- Licences are checked again at build time and recorded in `docs/DEPENDENCIES.md`.
- The admin chooses per slot whether the 3D model or the image is shown (5.10).

### 5.13 The AI engineer: port HyperMedia's "Sentinel" as it is (owner decision, 2026-11-27)
The owner has no engineers. HyperMedia already has a tested AI maintenance harness that uses local and
paid models. **Copy it into the new project as it is, with its tests.** Then make only the additions
listed below.

Source: `C:\Users\swapn\HyperMedia`:
- `backend/cmd/sentinel`, `backend/internal/ai` (providers), `backend/internal/sentinel` (harness);
- migration `0003_ai_ops.sql`, its admin tests, and `docs/AI-OPERATIONS.md` (the owner guide).

Rename to HyperLocall; keep the behaviour.

**What Sentinel already does (keep exactly):**
- **Runs separately.** It is its own program, so it keeps watching when the API crashes, and it
  writes a heartbeat the console shows.
- **Checks without AI.** It sleeps, and every 60 s runs free checks: HTTP health, database, failed
  jobs, plus any checks the owner adds. A problem becomes an **incident** with a fingerprint (no
  duplicates) and an alert.
- **Modes:**
  - **Paused** — nothing runs;
  - **Watch** — checks only; the default on a new install;
  - **Diagnose** — the AI finds the cause and changes nothing;
  - **Fix with approval** — recommended;
  - **Auto fix** — only for safe changes.
- **Providers through one interface:**
  - **Claude** (default `claude-opus-5-5`, official Anthropic Go SDK v2, effort setting, server-side
    refusal fallbacks);
  - **Gemini**, **Grok (xAI)** and **OpenAI**, each with "Load models";
  - **Local models** (Ollama, LM Studio, vLLM), with "Search" on this PC or the private network.
  - Keys are sealed; only a hint shows; a "Test connection" button checks the key.
- **Safety:**
  - every run works on its own git worktree and branch;
  - only named checks may run (build, vet, test, analyze), never free-form shell commands;
  - a path sandbox blocks `.env`, keys, `.git`, secrets, backups and uploaded media;
  - **protected areas always need the owner:** payments, auth, pricing and GST, invoices,
    migrations, config, deploy, `go.mod`, and the harness itself;
  - a fix counts only after **every check passes twice in a row**;
  - secrets are redacted from everything the AI sees;
  - health checks and model discovery reach only local or private addresses;
  - a prompt-injection rule (logs and files are data, not instructions);
  - a merge guard, its own commit identity, and the audit log.
- **Limits:** it saves after every step, waits out provider rate limits, resumes after a restart, and
  stops at the daily token budget.
- **Owner control:**
  - **tasks in plain words** ("find why the partner app shows the wrong time");
  - **runs history** with summary, changed files, verify passes and the diff;
  - **Approve and apply**, **Reject** and **Retry**.

**Additions for HyperLocall:**
1. **AI control panel** (admin console; only the owner can change it). It extends Sentinel's settings
   page:
   - **Owner instructions:**
     - an editable text (up to 4,000 characters) added to the AI's instructions, for example
       "Never restart between 7 and 10 pm" or "Explain in simple Hindi";
     - versioned, with who changed it and when;
     - it can **add** rules but never remove one, because the safety rules (sandbox, protected
       areas, twice-verified, modes) are enforced in code, not in the prompt.
   - **Task templates:** saved plain-word tasks the owner runs with one tap, for example "Why were
     orders slow today?", "Check yesterday's failed payments", "Weekly health review".
   - **Local and paid model routing** (one model per kind of work):
     - *Watch* uses no AI;
     - *Diagnose* may use a free **local model** on the owner's PC or a spare machine, reached over a
       private network (for example Tailscale);
     - *Fix* uses the paid cloud model (Claude by default).
     - Never run a local model on the production server: it would slow the customer apps.
     - If the local model is unreachable, diagnosis waits or uses the cloud model within budget
       (setting).
   - **Budget in rupees:** a monthly AI budget (default ₹1,500), with spend so far computed from
     tokens and an editable price table, alongside Sentinel's daily token budget. At the limit, work
     pauses and the owner is told.
2. **Personal-data scrubber.** Extend Sentinel's secret redaction to personal data before anything
   goes to any provider: phones, names, addresses, UPI IDs, OTPs, tokens and order codes. It has its
   own tests.
3. **HyperLocall checks added to Sentinel's list:**
   - a synthetic journey every 5 minutes (browse, quote, place and cancel an order in a hidden test
     store);
   - money: payment reconciliation gap, nightly money-integrity check, vendor credit job lag;
   - delivery: dispatch failure rate, WebSocket count;
   - infrastructure: backup age and the weekly restore test, disk space, certificate expiry;
   - app crash reports from our own crash endpoint (5.15), grouped by fingerprint.
4. **Safe automatic actions in Auto fix.** Besides Sentinel's "restart an allowed service" and "retry
   failed jobs":
   - switch a failing service to Off or Testing on the switchboard;
   - switch maps to the free fallback.

   Each action is logged and announced.
5. **Alerts** also go through the platform's own WhatsApp sender and the admin inbox, not only the
   webhook.
6. **Where it runs.** On the production VM with limits (1 CPU core, 2 GB memory, low priority) and its
   own small test database for verify runs. Applied fixes go live only through the normal deploy path
   (build, health check, automatic roll back).
7. **Not used by default:** Claude Managed Agents or other hosted agent sandboxes. They remain an
   option the owner may choose later; Sentinel's own self-hosted loop is the decision.

### 5.14 Tests required in Milestone 1
- Unit tests for pricing, tax, ledger, coins, stage charges, allocation, tiers and fairness.
  Property tests: no bill below zero, and every ledger transaction sums to zero.
- **End-to-end journeys through the HTTP API on a real database:**
  - goods order by UPI-to-store, by COD, and by Razorpay (fake provider);
  - substitution; store cancels; customer cancels at each stage; return with pickup and inspection;
  - subscription run; service booking with extras approval; parcel with a three-wheeler and a
    helper; scrap pickup with weighing;
  - POS sale synced offline;
  - payout run with four-eyes approval;
  - theme publish, contrast refusal and rollback;
  - switchboard off (hidden and refused).
- **Authorisation matrix:** every route × every role, including "another customer's order".
- **Fuzz tests:** bank callback parser, CSV import, theme JSON validator.
- **Load tests:** API at the targets in 5.7; WebSocket fan-out.
- **AI:**
  - Sentinel's own tests (sandbox, protected paths, twice-verified, redaction, resume after limits);
  - the personal-data scrubber;
  - the owner-instructions panel (it cannot switch off a code-enforced rule);
  - the rupee budget pause;
  - the solver fallback (a VROOM timeout falls back to rule dispatch);
  - the forecast backtest harness.
- **Money (5.16):** every test listed in 5.16.10.
- **Pro pilots (5.17):** a pro-only order is never offered to, or assigned to, a standard pilot;
  a store without the permission cannot accept a high-value order.

### 5.15 Deployment and operations (lean, to fit the budget in 5.18)
- **Launch:** one VM in an Indian region (Hostinger KVM 4 class: 4 vCPU, 16 GB, NVMe), Docker
  Compose + Caddy (automatic HTTPS).
  - **Always running:** api, worker, PostgreSQL with PostGIS, Valkey, OSRM (launch-state extract
    only), VROOM, coturn (for in-app calls), Sentinel.
  - **Jobs that start, finish and exit:** ai-forecast (nightly, 2–4 am) and media3d (on demand, one
    at a time).
- **Monitoring without extra servers:**
  - Sentinel's checks and the admin "Health" page (from the API's own metrics);
  - JSON logs with rotation;
  - a **free external uptime check** (for example UptimeRobot or Better Stack free plan) to catch
    total outages;
  - app crash reports go to **our own API endpoint** (no paid crash service).
  - Grafana, Loki or GlitchTip are optional later, when the budget allows.
- **Object storage:** Cloudflare R2 (S3 API, free egress, free CDN in front). Use pre-signed upload
  URLs.
- **Backups:**
  - PostgreSQL WAL-G (or pgBackRest) to R2 or Backblaze B2, plus a nightly full backup;
  - a **weekly automatic restore test** that Sentinel reports on.
- **Deploys:** GitHub Actions builds images; blue-green on the VM; health checks; automatic roll back.
- **Staging:** the owner's PC with Docker, or a small extra VM (KVM 1 class) when the budget allows.
  Both use the seed data and fake providers.
- **Scale path:**
  1. PostgreSQL moves to its own VM;
  2. then managed PostgreSQL;
  3. then several API VMs (WebSockets already use Redis pub/sub).

  The triggers are in 5.18.
- **Runbook:** `docs/RUNBOOK.md` in plain words for the owner: restart, roll back, restore, rotate a
  key, switch a service off.

### 5.16 Payments, settlement, cancellations, returns, insurance and coins (full rules)
These rules come from the current project's plan (Milestones 4, 8 and 11) and the owner's decisions
D3, D4, D5 and D9. Every amount is a setting. Every rule has a server-side test.

#### 5.16.1 Who is paid, and how (direct to the partner)
- **Goods from a store:** the customer pays the **whole bill straight to the store**, in one of these
  ways:
  - UPI to the store's UPI ID (intent or QR);
  - UPI at the door to the store's QR;
  - cash to the pilot, who hands it to the store. The store confirms "money reached the store" (or
    "not received", which goes to support).

  The platform never holds the store's money for these orders.
- **Services the platform sells** (parcels and transport, and any service the CA says the platform
  sells): paid to the **platform's UPI ID**.
- **Cards and EMI:** Razorpay (5.16.4).
- **What the store owes the platform** is its **dues**. A single UPI payment can go to only one UPI
  ID, so the platform's share is collected separately (5.16.2). Dues include:
  - commission;
  - delivery and platform fees with their GST;
  - TDS (s.194-O) **(CA)**;
  - the pilot's tip;
  - kept-back cancellation charges.
- A store's UPI ID is changed by the **owner only, with a fresh OTP**, and the change is audited.

#### 5.16.2 Settlement with prepaid credits ("tokens") or UPI AutoPay
Each store has a settlement mode: **prepaid credits** (default) or **AutoPay mandate**.
- **Prepaid credits:**
  - **Buying credits.** The store tops up by paying the platform's UPI ID (minimum and maximum top-up
    are settings, for example ₹500 to ₹50,000). Credits count only after a bank callback or the UTR
    entered by finance; a second confirmation never adds them twice.
  - **Using credits.** Each delivered order's dues are taken from the credits at once, through ledger
    entries: store credit → platform revenue, GST payable, pilot payable.
  - **Running low.** A low-credit alert goes out at a set level. Below the minimum credit, the store
    stops being sellable and is hidden from customers until it tops up; the "can sell" flag is
    refreshed after each change.
  - **What credits are.** Credits are prepaid platform services, not a wallet. Each month the store
    gets an invoice for the credits it used. Unused credits are refunded by finance when the store
    leaves **(CA)**.
- **AutoPay mandate:**
  - the store approves a UPI AutoPay mandate to the platform's bank account;
  - dues are debited daily or weekly at the debit hour, after the pre-debit notice UPI rules require
    (setting: notice hours), within the minimum and maximum debit;
  - a cancelled or paused mandate blocks the store until a new one is active;
  - a dues limit applies.
- **Store screens:** credits, dues, top-ups, mandate status, statement and invoices.
- **Admin screens:** the same for every store, plus manual adjustments with four-eyes approval.
- **Pilot payouts and customer refunds** go from the platform's own bank account:
  - by bank file (bulk upload in net banking, no fees) or by bank payout API;
  - with a minimum payout;
  - with four-eyes approval above a threshold;
  - all through the ledger.

#### 5.16.3 Cash on delivery
- **Limits:** a cash limit per pilot ("cash limit reached" blocks new cash orders), and cash limits
  per order and per customer (settings).
- **Deposits:** the pilot deposits cash to the store (goods) or to the platform (platform services),
  with reconciliation and a lost-cash process.
- **Repeat refusals:** customers who refuse at the door lose cash and pay-at-door (5.16.6).

#### 5.16.4 Razorpay (cards, EMI, net banking) — approved by the owner (D3)
- **Scope:**
  - categories the admin switches on, starting with Electronics & Mobiles;
  - groceries and fresh produce stay on direct UPI to the store;
  - each store's basket is its own order, so a basket mixing stores is never one payment;
  - inside one order, Razorpay is offered when the order contains a category where it is enabled.
    Never split one order into two payments.
- **Owner does outside the code** (list these in the report):
  - create the Razorpay account and finish business KYC;
  - ask for **Route** if money must be paid on to stores;
  - enter test keys, then live keys, in the console (sealed);
  - have the CA and the lawyer review the flow.
- **Server rules:**
  - The server creates the Razorpay order with the amount **it** computed.
  - It verifies the payment signature (HMAC-SHA256) and every webhook (webhook secret, raw body,
    constant-time compare). Each webhook event id is processed once.
  - Check the method against Razorpay's current docs.
  - Never trust the app's "success". A reconciliation job compares Razorpay with the ledger.
  - Refunds go through the API, with ledger entries.
- **No card data** ever reaches our servers: use Razorpay Checkout only. The official Razorpay Flutter
  package goes in the customer app only. Measure its size; if it is too big, offer the
  Razorpay-hosted payment page in the browser instead.
- **Selling for stores:** settlement to each store's linked account needs Route and is a payment
  aggregator question **(Lawyer/CA)**. Route access changed in 2026: confirm with Razorpay first. The
  default is no Route: the platform sells only what it is allowed to, otherwise the store keeps
  direct UPI.
- **Fees:** the console shows the Razorpay fee per month next to the electronics commission, so the
  owner can compare them.
- **Fake provider** for tests; production refuses it.

#### 5.16.5 EMI
- Show only the plans the gateway returns for that amount.
- No-cost EMI is a discount paid by the store or the brand. Record it in the ledger, with GST
  treatment per the CA.

#### 5.16.6 Cancellations and stage charges (owner decision D9)
- **Why it works without a split payment:** the customer's single payment to the store already
  includes the delivery fee, and the store owes that fee to the platform. So a charge is taken by
  **keeping it back from the refund**. When the customer paid nothing, it is **added to the
  customer's next order** ("Previous cancellation fee"), still as one payment.
- **Stage charges for prepaid orders.** Refund = amount paid − the charge for the stage. The charge is
  never more than the amount paid.
  - The admin sets the platform-wide charges; the store owner or manager sets the store's own within
    the admin's limits.
  - **Every charge starts switched off.**
  - Suggested values shown in the empty form:

  | Cancelled when | Customer pays | Goes to |
  |---|---|---|
  | Before the store accepts | ₹0 | – |
  | Store accepted, no pilot yet | ₹0 (optional small packing charge) | Store |
  | Pilot assigned, riding to the store | Pilot's first-leg pay (for example ₹15–20) | Pilot |
  | Picked up, or refused at the door | Delivery fee + the trip back to the store | Pilot |
- **Unpaid orders** (cash, UPI at the door, refused at the door):
  - the charge becomes **customer dues** on the next bill;
  - a customer above the dues limit, or who has refused at the door, loses cash and pay-at-door until
    paid; prepaid ordering still works;
  - optional setting: new customers pay the delivery fee in advance on pay-at-door orders.
- **Who caused it decides who pays:**
  - the customer's choice → the customer pays the stage charge;
  - the store cancels or is out of stock → full refund, and the pilot's cost goes to the store's
    dues;
  - no pilot found, or a platform fault → full refund, and the platform pays the pilot.

  Support picks the reason; the server applies the rule; the app can never change it.
- **Pilots are always paid for work done:** cancelled-trip pay for the legs actually ridden, from the
  stage charge or from whoever caused it. Every part goes to the ledger.
- **Matching credit** **(Lawyer)**. The Consumer Protection (E-Commerce) Rules, 2020 allow
  cancellation charges only if the platform bears similar charges when it or the seller cancels. So
  when the store or the platform cancels after confirmation, the customer gets a matching credit
  (setting, on by default).
- **GST** **(CA):** a kept-back charge is a service: an invoice for the kept part, and a credit note for
  the refunded part.
- **One admin screen** (Pricing → "Cancellations and returns") holds:
  - stage charges and per-section return windows and fees;
  - who pays for each reason;
  - the pilot's cancelled-trip share;
  - the dues limit;
  - one free cancellation per customer (on or off);
  - a **waiver** button for support on each order.
- **The customer sees it first:** the policy on the product, basket and checkout; the exact charge
  before confirming a cancellation or a return.
- **Not to build:** a UPI AutoPay mandate on customers just for fees, or two QR codes at the door.
- **Other option, not the default:** a split-payment gateway (Razorpay Route or Cashfree split), for
  electronics only, after the gateway confirms access.

#### 5.16.7 Returns and exchanges
- **Return windows per section** (defaults, all settings):

  | Section | Window and condition |
  |---|---|
  | Clothes and footwear | 7 days, size or defect |
  | Electronics | 7 days, defects only; open-box items per their grade terms |
  | Groceries and fresh | Only if wrong or damaged, reported at delivery |
  | Stationery, toys and home | 7 days, unopened |
- **Flow:**
  1. The customer asks with a reason and photos.
  2. A pilot picks it up with a code.
  3. The store inspects it and accepts or disputes (support decides a dispute, with a timeline).
  4. The refund is made.
- **Money:**
  - customer's choice (size, changed mind) → refund = item price − return pickup fee;
  - wrong or damaged item → full refund, and the store pays the pilot;
  - **size exchange** = a new order with a free or reduced delivery fee (setting).
- **Stock** goes back only after the store accepts the item. A resold item keeps its serial number,
  and the store confirms it matches.

#### 5.16.8 Insurance (only through licensed partners; fake provider until one signs, decision D4)
- **Device protection for electronics** **(IRDAI)**:
  - offered only through a licensed insurer or corporate agent;
  - the partner's plans are shown on the product page and at checkout, and the customer goes to the
    partner's checkout;
  - we collect premium only if the contract and licence allow it;
  - the policy number is stored, with a claim link in the order.
- **Goods in transit for high-value orders** (5.17): a platform policy with the insurer partner. The
  cost per order is a setting, shown in the bill only if the CA and lawyer say so. Parcels keep a
  maximum declared value (setting).
- **Pilot accident cover:**
  - a group or per-trip policy through the partner;
  - shown in the Pilot app ("Insurance cover");
  - cost and who pays are settings;
  - recorded on the gig-worker welfare page.
- **Business cover for the owner** (cyber, public liability, product liability) is a launch
  checklist line.

#### 5.16.9 HL coins (owner decision D5)
- **Earning:**
  - earned on delivered orders **after the return window ends**;
  - the earning rule (for example "100% on the month's first order") is an **admin setting**, off
    until the admin sets it.
- **Limits:**
  - not bought with money, not cash, not transferable;
  - they expire **12 months** after they are earned;
  - the store sets `max_coin_percent` per product, from 0 up to the admin's cap (default 20%);
  - an order never pays more in coins than the sum of its lines' limits.
- **Accounting:**
  - the platform pays for coins, recorded as a ledger liability;
  - coins are taken back on refund or cancellation;
  - store reimbursement for the coin part is built but **switched off**.
- **Fraud checks:**
  - store staff ordering from their own store;
  - many accounts on one device;
  - farming coins through cancellations.
- **Legal:** coins as reward points (not a wallet) should stay outside RBI's prepaid-instrument rules
  **(Lawyer)**; GST treatment **(CA)**.

#### 5.16.10 Money tests (all server-side)
- **Razorpay:** tampered and duplicate webhooks; amount mismatch; signature failure.
- **Stage charges:**
  - each charge, the cap at the amount paid, and the ledger balancing;
  - who pays for each reason, and the matching credit;
  - unpaid charge carried to the next order, and pay-at-door off above the dues limit;
  - pilot cancelled-trip pay at each stage.
- **Returns:**
  - the window per section and the pickup code;
  - store accept and dispute; refund minus the fee;
  - stock back only after acceptance; the open-box serial must match.
- **Vendor credits:**
  - top-up confirmed once; dues deducted once per delivered order;
  - hidden below the minimum; mandate cancel blocks.
- **Coins:** earn, expire, reverse, the per-product cap and the admin cap.
- **App cannot change money:** a customer cannot change a charge, reason, fee or coin amount from the
  app.
- **Nightly integrity checks** cover coins, gateway payments, kept-back charges, customer dues, credits
  and return refunds.

### 5.17 Pro pilots and high-value goods (carried over from the current system)
- **Pilot tier:** `standard` or `pro`.
  - The admin grants **pro** after these checks (settings): police verification; a minimum number
    of delivered trips; a rating of at least 4.6; few safety flags; the "high-value handling"
    training; active accident cover.
  - The admin can remove it. Every change is audited.
- **Which goods are high-value:**
  - the admin marks a product `is_high_value` (stores cannot);
  - optionally, every product above a price threshold (setting, off by default) is high-value;
  - **open-box (graded) items** are always pro-only.
- **When the order is placed**, from the product flags at that moment:
  - `has_high_value` = some line is high-value;
  - `pro_only` = some line is high-value or open-box.
- **Store:** accepting a `has_high_value` order needs the **"accept high-value orders"** permission.
  The owner always has it; a manager has it only if the admin allows.
- **Dispatch:**
  - `pro_only` orders are offered **only to pro pilots**, in every dispatch path: route pilots,
    same-route stacking, nearest-free and the batching optimiser;
  - a manual assignment of a non-pro pilot is refused by the server;
  - a pro-only order is stacked with at most N other orders (setting, default 1).
- **Handling:**
  - a **tamper-evident bag** whose seal number is scanned at pickup and shown to the customer;
  - a photo at handover;
  - the delivery code is mandatory;
  - the customer checks the seal and the last 4 digits of the IMEI or serial before accepting;
  - refusal at the door follows the return-to-store flow.
- **Payment limits:** above an amount (setting), cash on delivery is off and only prepaid methods are
  offered. Goods-in-transit cover applies (5.16.8).
- **Pilot app:** a **PRO** badge, and high-value instructions on the job card.

### 5.18 Running cost: 5,000 customers, 2,000 online, ₹5,000–6,000 a month
**Capacity evidence.** The current server, measured on a laptop-class machine:
- 2,000 concurrent WebSockets held with no drops, at about 143 MB for the whole API process;
- an HTTP p95 of 6.4 ms with a browsing mix (k6).

So one VM serves 5,000 registered customers with 2,000 online, with room to spare. Re-run the same
load tests (k6 and the WebSocket load tool) on the launch VM and record the numbers.

**Monthly budget** (estimates from public price lists, November 2026; confirm live prices):

| Item | Choice | ₹ per month |
|---|---|---|
| Production VM | Hostinger KVM 4 class (4 vCPU, 16 GB, NVMe), India | ~1,100 on a 24-month promo; ~2,400 at renewal |
| Staging | Owner's PC with Docker (or a KVM 1 class VM, ~600) | 0–600 |
| Storage and CDN | Cloudflare R2 (10 GB free, no egress fee) + free CDN | 0–200 |
| Backups | R2 or Backblaze B2 | 100–200 |
| Domain and email | Domain + free email forwarding | ~100 |
| Login OTPs | 2,000–3,000 SMS a month on DLT routes (about ₹0.12–0.20 each); sessions last 60 days, rolling | 300–600 |
| WhatsApp | Utility templates (about ₹0.115 each), opt-in, only key events | 500–1,000 |
| Maps | Cached and budgeted; Google's free monthly caps or a free Indian provider tier | 0–300 |
| Calls | **In-app voice calls** (WebRTC + coturn on the VM); no paid number masking | 0 |
| AI (Sentinel) | Watch is free; local model on the owner's PC is free; Claude only for fixes, capped | 1,000–1,500 |
| **Total** | | **about ₹3,000–6,000** (launch prices) |

At renewal the VM costs about ₹1,300 more. To stay under ₹6,000:
- keep staging on the owner's PC;
- lower the AI budget to ₹1,000;
- keep WhatsApp to order-placed and out-for-delivery messages only.

Not inside this budget:
- **Payment gateway fees** (about 2% per Razorpay payment, taken from those payments);
- the **Apple developer fee** (about ₹8,700 a year, if iOS is launched);
- Google Play's one-time fee;
- the lawyer and CA;
- insurance premiums.

**Rules that keep it inside the budget:**
- **Lean server:**
  - one Go binary (API, realtime and jobs);
  - Python services that run as jobs, not always-on servers (5.15);
  - no paid monitoring or crash service.
- **Cheap messaging and calls:**
  - push notifications and the app's own live connection come first;
  - WhatsApp only for opt-in key events; SMS only for OTPs;
  - in-app calls hide numbers at no per-minute cost.
- **Calls fallback:** measure what WebRTC adds to the app size. If the customer app goes over its size
  budget, load calling as a deferred component, or switch to a pay-per-minute masking provider
  (setting, off).
- **Cached maps:** every answer cached, daily budgets per API, a free fallback.
- **AI:** a rupee cap, local models for diagnosis, and the paid model only for fixes.
- **Hosting:** buy the VM on a 24–48 month term to keep the low price.
- **Admin "Running costs" page:**
  - the owner enters fixed costs;
  - usage costs come from counters (SMS sent, WhatsApp sent, maps calls by API, AI tokens);
  - an alert at 80% of the monthly budget.

**Memory plan on the 16 GB VM** (peak below about 13 GB):

| Service | Memory |
|---|---|
| PostgreSQL | 4 GB |
| Valkey | 0.5 GB |
| API and worker | ~1 GB |
| Caddy and coturn | small |
| OSRM (launch states only; build its data on the owner's PC or at night) | ~2 GB |
| VROOM | ~0.2 GB |
| Sentinel and its test database (capped) | ~2 GB |
| Nightly forecast job | ~2 GB at 2–4 am |
| media3d (one job at a time) | ~2 GB |

**When to grow:** CPU above 60% for a week, PostgreSQL using more than 70% of its memory, or API p95
above 300 ms. Then move PostgreSQL to its own VM of the same class (about ₹1,100–2,400 more). The
admin "Health" page shows these numbers.

### 5.19 Milestone 1 build order (record each step in PROGRESS.md)
1. Repository, CLAUDE.md, config with production refusals, httpx, db with migrations, jobs, audit,
   settings, secret sealing, flags.
2. Auth (OTP, tokens, admin login), users and addresses with confidence, consents, export and delete.
3. Partners, stores, staff, perms, licences, KYC store (encrypted); pilots and vehicles.
4. Services, categories, category set-up, switchboard, visibility rule.
5. Catalogue (GTIN, specs, variants, offers, bulk import), inventory (holds, batches, POs, counts,
   POS).
6. Pricing, pricecfg, tax, coupons, offers, coins.
7. Cart quote, goods orders, substitutions, cancellations, returns, reviews.
8. Payments (all providers), prepaid credits and mandates, ledger, payouts, invoices, cancellations,
   returns, insurance and coins as in 5.16, reconciliation, integrity checks.
9. Dispatch with pro pilots and high-value rules (5.17), tracking, realtime, in-app calls, pilot
   safety and integrity.
10. Bookings, logistics, subscriptions.
11. Experience, themes, media pipeline, CMS, broken-media job, notifications (WhatsApp, SMS, push),
    support and grievances.
12. AI: OSRM + VROOM batching and ETA, ai-forecast with suggested POs, media3d.
13. Ops: port Sentinel from HyperMedia with the additions in 5.13 (start in Watch mode), synthetic
    journeys, crash endpoint, backups and restore test, deploy pipeline, staging.
14. Seed, OpenAPI spec, load tests on the launch VM, memory and cost check against 5.18, security
    review of the whole milestone. Write the report.

**Milestone 1 is done when:**
- `go vet ./...`, `go test ./...` and `govulncheck` are clean;
- every journey in 5.14 passes, and the load targets in 5.7 are met;
- staging is running with seed data;
- Sentinel is running in Watch mode, with the owner's AI control panel working;
- the measured memory and monthly cost fit 5.18;
- the report lists what is done, what is not, and every (CA)/(Lawyer) item still open.

---

## 6. Milestone 2: Frontend

### 6.1 Stack (shared by all four apps)
- **Flutter** (latest stable, pinned), Dart pub workspaces: `mobile/kit` is shared by `customer`,
  `partner`, `pilot` and `admin` (web).
- **Packages** (each reason written in DEPENDENCIES.md):
  - `go_router` with typed routes;
  - `flutter_riverpod` for state;
  - `http` client from the kit with token refresh, Idempotency-Key, and https only in release;
  - `flutter_secure_storage` (refresh token);
  - `drift` (offline POS queue and the cached experience);
  - `flutter_svg` + `vector_graphics` (SVG icons);
  - `lottie` (admin-uploaded animations);
  - `thermion_flutter` (live 3D, lazy, battery guard);
  - `geolocator`, `url_launcher`, `mobile_scanner` (barcodes; partner and pilot only);
  - the Razorpay Flutter plugin (customer only);
  - `flutter_webrtc` (in-app calls; measure its size, load it deferred if needed);
  - crash reports through a small handler in the kit that posts to our own API (no extra service).
- **No other package** without a written reason. Keep the release sizes in 6.11.

### 6.2 Design system in `mobile/kit`
- **Theme engine client:** loads the published theme (5.9), validates it, falls back to the
  built-in preset, and exposes tokens.
- **Screens never type a colour, size or duration.** A test fails the build if a screen file
  contains a colour literal.
- **Widgets:**
  - Card (depth style from the theme), Recessed field, Primary/secondary/3D buttons (from the
    theme), Add-to-stepper, Chip, Tab pill, Step line, Photo (with blurhash and fallback);
  - Art (SVG), MediaSlot (image, Lottie, GLB or video by device tier), Wordmark;
  - EmbossText, RollText (numbers roll);
  - Bottom bar with a dynamic slot, Basket pill, Sheet, Skeleton, Toast, Empty state;
  - DrawnTick, Celebration.
- **Reuse the proven v3 pieces from the current project** (3.1). Re-check them against the new token
  set.

### 6.3 Motion and the "speed feel" (owner request)
What quick-commerce apps do between screens is **perceived speed**: the next screen appears at once,
its shape is shown while real data loads, and live delivery information animates. Build it honestly:
1. **Instant response:** any tap gives press feedback within 100 ms (sink, plus haptic where the
   theme allows).
2. **Prefetch:** when a tab, store card or product card becomes visible, its next-screen data is
   fetched quietly and cached (stale-while-revalidate). Most screens then open with real content.
3. **Speed transition:** if data is not ready, the destination opens at once with a **skeleton in
   the exact shape of the real content**.
   - The skeleton has a soft shimmer in the theme's loader style.
   - A thin progress streak runs at the top.
   - The **live ETA chip** for the user's area ("⚡ 12 min") pulses.
   - Real content replaces the skeleton with a 150 ms fade.
   - **No artificial delay:** if data arrives within 250 ms, no skeleton is shown.
4. **Undo window after "Place order":** a "Placing your order…" bar fills for 5 s (setting, 0–8 s),
   with **Cancel**. It is real and useful: it prevents mistakes, and the order is not sent until it
   ends.
5. **Real urgency only:** live ETA from the server, real stock ("Only 3 left" when true), real
   cut-offs. Never fake timers (section 1.3).

**Motion timings** (scaled by the theme):
- press 120 ms; small change 200 ms; screen part 320 ms;
- fly-to-basket 450 ms; tick 500 ms; celebration 600 ms;
- reduce motion: short fades of 150 ms or less.

**Launch and close:**
- The **splash animation is kept**: the native splash (static, instant), then the animated logo
  reveal (the theme's splash file, at most 1.5 s, skippable). It runs while the experience call
  loads and never delays the app beyond that.
- "Close" moments animate:
  - sign-out (all apps), end of shift (Pilot), end of day (Partner), order delivered (Customer);
  - Android predictive-back exit uses the system animation.

### 6.4 3D and device tiers
- **Device tier:**
  - High: 64-bit, 6 GB+ RAM, and a recent GPU. Live 3D allowed.
  - Mid: images and Lottie, no live 3D.
  - Low: images only, shorter animations.
- **Live 3D (Thermion/Filament) only in:**
  - the product hero when a GLB exists;
  - the tracking town on high-tier phones;
  - the store hero if the admin picked 3D.
- **Battery rules:**
  - starts only when shown; renders only while touched or animating; 30 fps cap;
  - stops off screen, in the background and in Battery Saver;
  - destroyed when the screen closes.
- **2.5D fallback everywhere:** a 3D render image, or the SVG art.

### 6.5 Navigation (fixes the broken links)
- One **route table** per app (`go_router`, typed). Every screen has:
  - a name and a deep-link path;
  - a defined back target, and its required arguments;
  - a "missing data" behaviour (for example, an order id not found shows a calm error with "Go to
    my orders").
- Tabs keep their own history (stateful shell). Android back and predictive back work on every
  screen.
- Notifications open the right screen with the right history underneath (tracking opens on top of
  My Orders).
- **Route contract test:** for every route, open it with sample data, check it renders, press back,
  and check you land on the defined parent. The test also checks that every link named in the design
  canvas's screens (Appendix A) maps to a route.

### 6.6 Customer app
**Bottom bar:**
- Home · Explore · **Basket** · Orders · Account.
- **The Basket tab appears only when the basket has at least one item**, added from anywhere (Home,
  Explore, a store, a product, search, buy again). It slides into the bar with a bounce and a count
  badge, and slides out when the basket empties.
- A slim navy **basket pill** also floats above lists ("3 items · ₹540 →").

**Home** (the reference images' look):
- **Header:** deliver-to (address with confidence), live ETA chip, search, notifications.
- **Service tabs:** instead of the 6 big panels, a row of **small tabs**, one per visible service
  (4.2), each with a mini icon (image, animated or 3D per admin) and its accent. The first tab is
  "All".
  - Tapping a tab swaps the content **below it in place** with a quick shared-axis transition. No
    new screen opens.
  - The content shows the tab's admin banners, sub-category chips, then all products of that
    category from nearby active businesses:
    - product-wise layout for pooled and choose-seller modes;
    - store cards with their heroes for shop-wise mode.
- **"All" tab:** hero banners, "Buy again", stores near you (each card shows its hero), trending
  products, offers.
- **Pull to refresh;** content is cached so Home opens instantly.

**Explore:**
- the same service tabs at the top;
- below, every category of the chosen service as compact tiles grouped by service group;
- trending searches;
- tapping a category shows its products in place.

**Category content layouts** (chosen per category by the admin, from the reference images):
- **aisle grid:** Groceries, Fruits & Veg (photo, name, unit, price, ADD);
- **pedestal grid:** Electronics (product on a plinth, stars, gold price tag, discount badge,
  open-box badge);
- **rows:** Footwear (photo left, sizes, ADD TO BASKET);
- **frosted grid:** Clothes, Stationery, Toys, Home (large photo, price, ADD).

**Every ADD:**
- flies the photo into the basket (tab or pill), which squashes and springs back;
- the ADD button turns into the − n + stepper;
- the server's per-order limit is respected, with a calm message.

**Store page:**
- the **store hero** (admin-approved image, animation, 3D or video) at the top;
- store name, rating, live ETA, open/closed, licences (for example FSSAI), seller details;
- then the store's category tabs and products.

**Product page:**
- photo carousel, or live 3D on high-tier phones;
- name, brand, unit, price, MRP, discount;
- **seller name** always; other sellers' offers (choose-seller mode);
- variants (colour spheres, sizes); delivery tiers available here;
- return policy; similar items; Add to basket.
- **Electronics and mobiles:**
  - four key spec cards with 3D spec icons (display, processor, camera, battery);
  - "See all specifications" opens the **Technical Specs** sheet with every field of the section
    template;
  - warranty, in the box, country of origin;
  - IMEI or serial on delivery; open-box grade and battery health;
  - EMI plans when the gateway offers them.

**Basket** (Midnight):
- one card per store, with its promise and items; tap an item to change the quantity; swipe to
  remove (Undo for 4 s);
- substitution preference per item;
- coupon card (confetti burst when applied, the saving counts up);
- the bill from the server's quote;
- "Proceed to Checkout • ₹…".
- The empty state shows an outline basket and "Browse groceries".

**Checkout** (Midnight):
- **Address:** confidence, landmark if low, door photo optional.
- **Delivery:** only feasible tiers, or schedule a slot.
- **Extras:** tip and instructions; send as a gift; GSTIN for a business invoice.
- **Payment options:**
  - UPI to the store (installed UPI apps' own icons);
  - UPI at the door; cash within limits;
  - card or EMI (Razorpay) where enabled.
- **Before paying:** the policy is shown, then the bill.
- **Pay & Place Order:** the button shrinks into a filling ring, then the 5 s undo bar, then a tick
  and the order-placed moment.
- **After paying:** processing, payment failed (retry or change method), UTR claim for direct UPI.

**Tracking:**
- **one screen** with states: confirmed → packing → pilot heading to store (ETA only) → picked up
  (live pilot on the map) → arriving (within about 300 m) → delivered;
- the 3D toy town on high-tier phones, 2.5D elsewhere;
- route line, ETA pill, pilot card with in-app call and chat (no numbers shown), delivery code,
  tracking bar;
- "last updated" when the signal drops;
- the delivered sheet with a drawn tick, rating and tip.

**After the order:**
- My Orders, order detail and invoice download, buy again;
- **cancel:** reason → refund preview → cancelled → refund status. After pickup, a locked state
  explains the return option instead;
- refund failed → enter a refund UPI ID;
- store cancelled the order; item out of stock (choose a substitute);
- **returns:** reason and photo → pickup slot with a code → status; exchange size for fashion.

**Account:**
- profile; addresses (map pin, add address, area not served yet);
- coins and credits; wishlist; buy again; offers and coupons; refer a friend;
- notifications; help with in-order chat and the grievance contact;
- settings: language (English, Hindi, Marathi); look (Phone, Day, Night); reduce motion; Battery
  Saver (no live 3D); notification types; WhatsApp updates opt-in; data export; delete account;
- sign out (with the close animation).

**Also:**
- onboarding with permission explanations; login and OTP; location choice;
- sort and filter sheet; live search (typo- and Hinglish-tolerant, recent searches);
- offline banner with cached browsing;
- live order notifications (Android ongoing notification; iOS Live Activity behind a switch, at the
  end of the milestone).

### 6.7 Partner app (merges Partner + Store Manager + Service professional)
**Roles decide the tabs** (from `/v1/partner/permissions`):
- **Retail store:** Orders · Stock · POS · Grow · Store.
- **Professional:** Jobs · Schedule · Earnings · Profile.

**Sign-up:**
- splash, login (OTP);
- register (business type, from the 14 categories in groups);
- licences by category (what to upload) → submit for review → "admin verifies before you go live";
- KYC and bank (penny drop); store chooser for multi-store people.

**Orders:**
- hub with open/close switch and busy mode;
- full-screen **new-order alert** with repeating sound until handled, also on a locked screen
  (Android full-screen intent);
- accept, or reject with a reason;
- **packing:** pick by scanning barcodes, mark out of stock, propose a substitute;
- handover code to the pilot; dispatched;
- cancelled ("stop packing"); returned-to-store (RTO);
- order history and detail; print bill or label;
- **manager tools:** opening checklist, dashboard (sales, active orders, late risk, fill rate),
  order board, cancellations today, issue and refund, store cancels an order.

**Stock:**
- inventory list with filters (running low, out of stock, expiring);
- add product: barcode → catalogue match, or a new product with the section spec form and photos;
- edit price, stock, max per order, low-stock days;
- **suggested purchase order (AI)** → purchase orders → receive stock (goods received) → report a
  shortage → put away;
- stock count; expiry and wastage; restock list.

**POS:**
- quick billing by scan or search; discounts within the role's cap;
- cash, UPI QR or card;
- GST bill print (Bluetooth thermal or PDF);
- works offline, syncing later without double counting;
- end-of-day cash tally.

**Grow:** offers (within the cap), festival joins, ads (words and picture, admin-reviewed), promote
products.

**Store:**
- store profile and **store hero editor** (pick image, animation, 3D or video; preview; submit to
  admin);
- hours, holidays, capacity, UPI ID (owner only, fresh OTP to change);
- staff and shifts, roles and the powers the admin allows;
- earnings and payouts, statements, credits and AutoPay mandate;
- store health (ratings, cancellations, late orders); complaints; support; alerts;
- end of day (close animation).

**Returns:** returns queue; review a claim (photos, decide within policy, escalate above the amount);
inspect a returned item.

**Professional mode:**
- new request (accept within the timer); schedule;
- **do the job:**
  1. navigate;
  2. customer start code;
  3. before photos;
  4. extras sent to the customer for approval;
  5. after photos;
  6. complete;
- earnings; documents; verification status.

### 6.8 Pilot app
- **Join:** splash, login, join as a pilot, choose vehicle (bicycle, bike/scooter, three-wheeler,
  mini truck), documents by vehicle, verification status, training, home store or zone, book shift
  slots.
- **Duty:**
  - go online (big duty button);
  - phone check (Play Integrity);
  - permissions explained (location while on duty, with the visible notification);
  - on a break; end shift (close animation).
- **Job offer** (overlay, any screen):
  - earning, pickup and drop with distances, vehicle checks, countdown;
  - Accept or Decline;
  - "two orders in one trip" when batched.
- **Trip:**
  - go to pickup, scan order bags, verify pickup with the store's code;
  - checks and loading (photos for heavy goods, helper count);
  - live navigation (opens Google Maps two-wheeler directions; 2.5D preview);
  - delivery code, proof of delivery (photo for parcels, signature for heavy);
  - collect cash; delivered.
  - Exceptions: customer not reachable (wait timer, in-app call, then return to store); refused;
    order cancelled mid-trip (paid for legs ridden); collect a customer return.
- **Money:**
  - pocket (cash held vs limit; "cash limit reached" blocks new cash orders);
  - deposit cash;
  - earnings by day, week and month; payouts and payout UPI ID (fresh OTP to change);
  - incentives.
- **Other:**
  - trip history, my performance, alerts, chat with customer (no numbers shown), refer a pilot,
    profile;
  - SOS (calls the console and the emergency number, shares the live location with the ops team);
  - insurance cover information (when a partner insurer is signed).
- **Vehicle-specific screens are one template** with per-vehicle checks: bicycle has no licence;
  bike needs DL, RC, insurance and PUC; heavy needs a transport licence, permit and fitness.

### 6.9 Service templates (replace the 70 per-service screens)
Driven by the admin's category set-up:
- how it is sold, who can fulfil;
- customer options (patient, prescription, slot, helpers, who pays, weight);
- commission, radius, prescription check, licence required, OTP to start, COD on or off.

| Template | Used for |
|---|---|
| Customer · Browse | A job menu with fixed prices (services), vehicle cards (transport), rates per kg (scrap), items (rental), upload (printing) |
| Customer · Checkout | Slot, address or pickup/drop, options, estimate from the server, policy, payment |
| Customer · Live status | The same tracking screen with the right steps for the service |
| Partner · New request | Offer card with details and a timer |
| Partner · Do the job | Start code, photos, extras approval, weigh (scrap), deposit (rental), complete |

**Healthcare extras:**
- prescription upload;
- the pharmacist-only queue in the console;
- Schedule H/H1 items blocked until approved;
- health data stored separately.

### 6.10 Admin console (Flutter web)
Side menu as in the design (dark menu, light content). Pages:
- **Operations:**
  - dashboard; live operations map (pilots by zone, tier and status);
  - orders and order detail (timeline, money, chat, actions);
  - cancellations and refunds, refund detail; disputes.
- **Partners and people:**
  - stores and partners, store approval (licences, KYC, hero);
  - pilot fleet and KYC; provider verification; vehicles and fleet;
  - customers (with fraud flags).
- **Catalogue and services:**
  - catalogue (master products, specs, images, bulk upload, missing images);
  - **service categories** (switchboard: off, testing, live; cities; test phones; licence
    confirmation);
  - **category set-up**; rate cards; prescription queue.
- **Money:**
  - pricing and offers (pricing config with the simulator, coupons, coins, festivals);
  - payments and settlements; payouts with four-eyes approval;
  - GST settings; reports and CSV downloads.
- **Look and content:**
  - **theme studio** (5.9: edit tokens, preview each app Day and Night, publish, roll back,
    festival calendar);
  - **media library and broken-media report**;
  - **home tabs and banners** (order, icons, banners per tab, schedule, audience, preview on a
    phone frame);
  - **store hero approvals**; banners and push notifications.
- **Support and compliance:**
  - support tickets;
  - privacy and complaints (grievances with deadlines, data requests);
  - gig-worker welfare (portal details, contribution);
  - cancellation and return policy (stage charges, windows, review amount);
  - **launch requirements** checklist (from the design; each line (CA) or (Lawyer)).
- **AI centre:**
  - route optimiser per zone and its log;
  - forecast accuracy and suggested POs;
  - **AI engineer (Sentinel, 5.13):**
    - mode, provider and model per kind of work (local or paid);
    - owner instructions and task templates;
    - incidents, runs with the diff, Approve, Reject and Retry;
    - rupee budget and spend; heartbeat.
  - **Running costs page** (5.18).
- **Settings and access:**
  - platform settings (every provider, sealed secrets with Test buttons, limits);
  - roles and admin accounts; audit log; failed jobs; sign out.

### 6.11 Speed, size and quality targets (measured on a real mid-range and a low-end Android)
- **Start-up:** cold start to usable Home under 2 s (mid-range); under 1 s to cached content on a
  warm start.
- **Smoothness:** scrolling and animations at 60 fps on the mid-range phone; no jank above 16 ms in
  the timeline on Home, a category and the product page.
- **Release download size per phone** (app bundle):
  - Customer under 35 MB; Partner and Pilot under 45 MB.
  - Heavy features (3D engine, scanner) load lazily or are deferred where Flutter allows.
- **Images:** list images 240–480 px WebP or AVIF with a blurhash; never larger than shown.
- **Network:**
  - one start call (experience), then one call per screen at most, paged by 40;
  - HTTP keep-alive; gzip/brotli.
- **Crash-free sessions:** at least 99.5% in the beta.

### 6.12 Accessibility and language
- Text passes WCAG AA in every theme (checked by the theme engine and a widget test).
- Touch targets are at least 48 dp; everything fits at text scale 1.3; screen-reader labels on every
  icon button.
- English, Hindi and Marathi at launch (ARB files); prices in Indian digit grouping (₹1,23,456).

### 6.13 Tests required in Milestone 2
- `flutter analyze` clean in every package; unit tests for state and formatting.
- **Widget tests:**
  - each main screen in Day and Night at text scales 1.0 and 1.3;
  - golden images for Home, a category, the product page, the basket, checkout and tracking.
- **Route contract test** (6.5) in each app.
- **Flows:**
  - basket tab appears on the first ADD and disappears when empty;
  - a hidden service never shows a tab, category, banner or search result;
  - theme switch at runtime; invalid theme falls back.
- **Integration tests** against staging: customer goods order (UPI and COD), cancel, return; partner
  accept → pack → handover; pilot accept → pickup → deliver; POS offline sale and sync; admin
  publishes a theme and the apps change.
- **Performance runs** (profile mode, real phone) with the numbers written into the report.

### 6.14 Milestone 2 build order
1. `mobile/kit`: tokens, theme engine client with presets and validation, widgets, motion, API
   client, MediaSlot, 3D stage, device tier, SVG art set (icons, service tab icons, spec icons, state
   illustrations; original art only).
2. Customer: splash, onboarding, login, location; Home with service tabs and in-place content;
   Explore; the four category layouts; store page with hero; product page and Technical Specs.
3. Customer: basket tab logic, fly-to-basket, basket, checkout, payments, order placed, tracking
   (2.5D, then 3D), orders, cancel, return, account, settings.
4. Customer: service templates (booking, logistics, scrap, rental, printing, healthcare).
5. Partner: sign-up and licences, orders and alert, packing and handover, stock and POs, POS
   offline, Grow, store and hero editor, returns, professional mode.
6. Pilot: join and documents, duty, offers, trip template per vehicle, money, SOS.
7. Admin console: every page in 6.10, theme studio and AI centre first.
8. Website (static), store listing assets, privacy policy and terms pages (placeholders for the
   lawyer's text).
9. Speed and size pass on real phones; accessibility and language pass.
10. Release builds: Android app bundles (Play Console; new personal accounts need a closed test with
    12 testers for 14 days), iOS through TestFlight (Xcode with the current required SDK); admin web
    deploy.
11. Write the report.

**Milestone 2 is done when:**
- all checks in 6.13 are green, and the targets in 6.11 are measured on real phones and met (or
  each miss is listed);
- all four apps run against staging;
- release builds are produced;
- the report lists what is done, what is not, and what the owner must do in the stores' consoles.

---

## 7. Legal and launch gates (each is an admin checklist line; nothing here is legal advice)
| Area | Needed | Applies to |
|---|---|---|
| Company | Legal entity, GST registration, TCS registration as e-commerce operator **(CA)** | All |
| Consumer | Seller details on every listing, grievance officer, return policy, country of origin **(Lawyer)** | All |
| Dark patterns | Copy and flows reviewed against CCPA 2023 guidelines **(Lawyer)** | All |
| Data | DPDP consent notices, children's data, breach process, retention **(Lawyer)** | All |
| Food | FSSAI (platform and sellers); s.9(5) GST **(CA)** | Essentials (food items), Food |
| Medicines | Licensed pharmacy, pharmacist, prescriptions **(Lawyer)** | Healthcare |
| Gig workers | Worker details to the government portal; aggregator contribution **(Lawyer/CA)** | Pilots, professionals |
| Vehicles | Permits; state aggregator licence for passenger rides **(Lawyer)** | Transport, Cabs |
| Home visits | ID and police verification; SOS **(Lawyer)** | Services |
| Farm inputs | Seed, fertiliser and pesticide dealer licences | Garden & Farm |
| Scrap | Verified scale (Legal Metrology); authorised e-waste recycler | Scrap |
| Payments | Razorpay KYC; UPI AutoPay rules; RBI check before any wallet or gift card **(Lawyer)** | Payments |
| Messages | SMS DLT registration; WhatsApp template approval | Notifications |
| Insurance | Device protection only through an IRDAI-licensed partner | Electronics |
| Stores | Play Store and App Store policies: background location, account deletion, privacy labels | Apps |

---

## 8. Decisions already made (do not ask again)
| # | Decision |
|---|---|
| 1 | Brand **HyperLocall**; default theme **Saffron & Navy** (Day Studio + Midnight); Fresh Green as a second preset; the admin can change everything through the theme engine |
| 2 | Home uses **small service tabs** with in-place content, not big tiles; Explore the same |
| 3 | **Basket tab appears only when the basket has items** |
| 4 | Every store has its own **store hero** above its products |
| 5 | A service and its categories show only when the service is live and an active business serves the place (4.2) |
| 6 | Splash animation kept; close moments animate (6.3) |
| 7 | Payments: direct UPI to stores (no gateway fee); platform UPI for platform services; Razorpay for cards and EMI; COD with limits |
| 8 | No cash wallet at launch; coins are reward points; gift cards built but off until the lawyer clears them |
| 9 | Four apps: Customer, Partner (incl. manager and professionals), Pilot, Admin (Flutter web); plus a static website |
| 10 | Watch apps, recipes and EV rental are not in this build |
| 11 | AI: OSRM + VROOM for routes; StatsForecast + a permissive foundation model for stock; the AI engineer is **HyperMedia's Sentinel ported as it is** (Claude `claude-opus-5-5` by default; Gemini, Grok, OpenAI and local models selectable; owner AI control panel) |
| 12 | Sentinel starts in Watch mode; the owner moves it to Diagnose, then Fix with approval. Protected areas (payments, auth, pricing and GST, invoices, migrations, config, deploy) always need the owner |
| 17 | Pro pilots and high-value goods as in 5.17; settlement by prepaid credits (default) or UPI AutoPay (5.16.2); goods paid directly to the store |
| 18 | Milestone 11 rules carried over in full (5.16): Razorpay for enabled categories, EMI, stage charges (all off at start), returns, insurance through licensed partners, HL coins |
| 19 | Running cost target ₹5,000–6,000 a month for 5,000 customers and 2,000 online (5.18); in-app calls instead of paid number masking |
| 13 | Launch services live: Essentials, Electronics & Mobiles, Fashion, Stationery & Toys, Home & More, Parcel, Printing. Others built and switched off or testing until partners and licences are ready |
| 14 | Hosting: one VM in India (KVM 4 class) + Cloudflare R2 storage + GitHub Actions; staging on the owner's PC or a small VM |
| 15 | Languages at launch: English, Hindi, Marathi |
| 16 | Launch city and zones are data entered in the console; the seed uses a demo city |

### Owner to provide (use placeholders until then)
- Company name, GSTIN, address, grievance officer.
- Razorpay keys; bank API or bank-file details for payouts and mandates; platform UPI ID.
- SMS provider (MSG91 suggested) with DLT; WhatsApp Business account. A telephony masking provider
  only if the owner later turns that option on.
- Google Maps key with budgets (or Ola Maps / Mappls).
- AI: an Anthropic API key for Sentinel's fixes; optional Gemini, Grok or OpenAI keys; a PC or spare
  machine for a free local model (Ollama) reachable over a private network (for example Tailscale).
- Insurance partner (licensed insurer or corporate agent) when ready; until then the fake provider
  runs.
- GitHub repository; domain; VM; Cloudflare account.
- Apple Developer and Google Play accounts.
- The lawyer's and CA's answers for section 7.

---

## Appendix A: Design canvas screens → this build
The canvas (`project/canvas.json`) has 291 screens.

**Customer (69):**
- **Kept:** launch, permissions, login, OTP, notifications, search, product, specs, checkout,
  addresses, location, add address, unserviceable, processing payment, payment failed, delivered,
  orders, order detail, help, chat, settings, logout, all cancel screens, item out of stock, store
  cancelled, filters, buy again, wishlist, bill, coupons, tip and instructions, gift, schedule,
  payment methods, GST details, refer, exchange size.
- **Merged:**
  - Home and explore → Home + Explore with service tabs;
  - 8 section screens → 4 category layouts;
  - empty basket + basket → Basket;
  - placed + confirmed → Order placed;
  - track + en route + arrived → Tracking;
  - return + proof + pickup + status → Returns flow;
  - profile + wallet + account → Account with coins;
  - all categories → Explore;
  - print store → Printing template.
- **Dropped:** app closed, recipes. Gift cards are behind a switch.

**Partner (39) + Store Manager (19):** merged into one Partner app; every screen kept as a role-gated
screen, except "app closed" (×2) and the duplicate splash and login. POS billing and suggested POs
are added.

**Pilot (55):**
- Kept, except: app closed (dropped) and electric-scooter rental (later).
- The 12 vehicle screens (3 vehicles × request, loading, trip, proof) become one template with
  per-vehicle checks.

**Service groups (70):** become the 5 templates of 6.9, configured per category.

**Store Manager:** merged (above).

**Admin (31):** all kept. Added: theme studio, media library and broken media, home tabs and
banners, store hero approvals, AI centre, settings, audit, failed jobs.

**Watch (7):** not in this build. **Build kit (1):** reference only. Its list of text and data errors
in the mock-ups must be fixed.

## Appendix B: Settings the admin can change (starting list)
- **Login:** OTP length, validity, attempts, per-phone and per-day limits; token lifetimes; admin
  lockout.
- **Delivery:**
  - tiers per zone with charges and cut-offs; radius steps; offer seconds; search rounds;
  - stack detour; handover radius; pilot cash limit; fairness caps;
  - solver interval and stop limits.
- **Money:**
  - fee rules; tax rates (CA); commission per category and tier;
  - stage charges; return windows; manager review amount; coins rules;
  - COD limits; minimum and maximum order; tip cap.
- **Vendors:**
  - credits: top-up min/max, low-credit alert, minimum credit to stay visible;
  - mandates: notice hours, debit hour, min/max debit;
  - dues limit; settlement mode.
- **Pro pilots:**
  - checks for the pro tier (trips, rating, flags, training, cover);
  - high-value price threshold (off);
  - pro-only stacking limit;
  - COD off above an amount;
  - transit cover cost.
- **Insurance:** partner provider (fake until signed), device plans on or off, pilot cover cost and
  who pays.
- **Payouts:** provider, minimum payout, four-eyes threshold.
- **Subscriptions:** cut-off, build time, pick-list time, delivery window.
- **Maps:** provider, daily budgets per API.
- **Messaging:** SMS driver; WhatsApp templates; push channels; quiet hours.
- **Look and content:** theme packs and schedule, splash, banners, tabs.
- **Privacy:** location point retention, flag retention, data request deadlines.
- **AI:**
  - route optimiser on/off per zone; forecast service on/off; photo-to-3D on/off;
  - Sentinel: mode, provider and model per kind of work, owner instructions, task templates, daily
    tokens, monthly rupee budget, checks, services it may restart.
- **Costs:** monthly budget and alert level; fixed costs entered by the owner.

## Appendix C: Words used in this file
- **Pilot:** delivery rider or driver.
- **Partner:** a store or a service professional.
- **Tier:** a delivery speed option.
- **Quote:** the server's bill for a basket.
- **UTR:** the bank's 12-digit UPI reference.
- **Four-eyes:** two different people must approve.
- **Sentinel:** the AI engineer (from HyperMedia). In **Watch** mode it only checks and alerts; in
  **Diagnose** it explains causes; in **Fix with approval** it prepares fixes the owner approves.
- **(CA) / (Lawyer):** a professional must confirm this before launch.
