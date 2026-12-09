# HyperLocall — rules for every Claude Code session

**Single source of truth: `docs/STATUS.md`** (done summary, pending slices, decisions).
At session start: read only `docs/STATUS.md`, then execute **ONLY the single next pending slice**.
Do not edit `CLAUDE.md` mid-session (it breaks prompt caching).

## 1. Tech scope & coding rules
- **Strict Go + Flutter project only.** No active Python AI services (`ai/` is ignored). Go/Postgres
  only retains clean, PII-scrubbed operational data (orders, stock velocity, ETAs, media metadata)
  backed up to R2 for future offline model training.
- Write simple, human-readable code. Comment exported functions, state fields, and non-obvious
  business/tax rules (skip trivial local variables).
- Build reusable vertical shells (`Retail`, `Booking`, `Mobility`, `Scrap`, `Docs`, `Directory`) on
  `mobile/packages/kit` so all 18 services share quality and motion without duplicated boilerplate.

## 2. All-18-Services & Strict Zero-Visibility Switchboard (MANDATORY)
- **Build all 18 services in full** across Go backend, Customer, Partner, Pilot, and Admin (zero
  rentals anywhere): Essentials, Electronics & Mobiles, Fashion, Stationery & Toys, Home & More,
  Garden & Farm, Grooming, Repairs, Pet Care, Parcel, Transport & Shifting, Scrap & Junk, Cabs,
  Printing, Legal & Docs, Healthcare (Medicines), Community, and Food.
- **Admin Master Switch per service (`internal/services`):** Every service can be toggled live
  without redeploy between `off`, `testing` (visible ONLY to admin-allowlisted tester phones,
  stores, pilots, or geofences), and `live` (open to all), plus `directory_lead_gen` mode where
  applicable (e.g., Food, Cabs).
- **Strict "OFF = Completely Invisible" Rule:** When a service is `off`, normal users (Customer,
  Partner, Pilot) MUST NOT see anything related to it anywhere:
  - **UI zero-leakage:** No home tiles, category tabs, chips, banners, search results, store cards,
    wishlist items, reorder shortcuts, onboarding options, or promos. No empty placeholders or dead
    buttons. Deep links to an `off` service fail gracefully with a generic not-found view.
  - **Server-side enforcement:** Never rely on UI hiding alone. Every endpoint (`GET /v1/services/visible`,
    search, catalog, store discovery, cart, checkout, bookings, dispatch, notifications) MUST filter
    out `off` services server-side and reject direct requests to `off` services (`404`/`403`).
  - **Automated verification:** Every service slice must include a test proving an `off` service
    leaks zero UI widgets and zero API records.
- Flipping a service to `testing` or `live` never bypasses partner licence gates, vehicle-class
  rules, or Section 9(5) tax guards.

## 3. How to work (full quality, low token burn)
- **One slice per session, then STOP for `/clear`.** Pick only the first pending slice (`S0`–`S14`)
  in `docs/STATUS.md`. Ask blocking questions up front in one batch; build that slice to production
  quality, run verification checks, update `docs/STATUS.md`, and **stop** with:
  `Slice complete. Run /clear and switch to [next slice's Model | Effort].`
- **Respect `[Model | Effort]` tags** in `docs/STATUS.md`. Flag in one line if running a heavier
  model than tagged before starting.
- **Use `Edit` over full-file `Write`, and `grep` before reading** (use line ranges on large files).
  Never read `docs/openapi.yaml` whole; regenerate it (`go run ./cmd/openapi`) once after Go route
  changes. Never load `RESOURCES/` images outside slice `S0`.
- **Targeted tests while iterating; full module check once at the end.** Do not run full-repo tests
  or APK builds after every small edit. Keep command output and closing reports short.
- **Never commit, push, or delete files or data unless the owner asks.**
- Do not re-ask decided items in `docs/STATUS.md`. Mark tax/legal items **(CA)** or **(Lawyer)**
  and store all such values as admin settings, never hardcoded constants.
- Record any new package as one line with its reason under "Packages" in `docs/STATUS.md`.
- Reference repos (`Hyper_local_v1`, `Zomato`, `HyperMedia`) are strictly **read-only**.

## 4. Brand, honesty & legal
- Brand spelling: **HyperLocall** (never "Hyper Lacall"). All art is original (never copy logos,
  brands, or screens; never scrape photos; read UPI icons from installed phone apps).
- **No dark patterns** (CCPA 2023) **(Lawyer)**: no fake urgency, basket sneaking, pre-selected
  tips, hidden fees, or hard-to-cancel flows. Urgency comes only from real ETA, stock, or cut-off.
- **Seller always shown** on product, basket, order, and receipt/invoice (E-Commerce Rules 2020)
  **(Lawyer)**.

## 5. Money, security & privacy
- Money is `int64` paise; rates are basis points (`100 bp = 1%`). Zero floats. Server prices
  everything; ignore client totals. Balanced double-entry ledger enforced by Postgres; idempotent
  money actions (`Idempotency-Key` / client order id); server-side tests for every money/auth rule.
- Trust payment only via verified webhook/callback, store UPI confirmation, or single-use finance
  UTR—never the payer's app screen.
- Secrets are sealed (encrypted) in DB; never returned by APIs. Production fails closed on any fake
  provider, missing app IDs, Play Integrity, FCM, OSRM, WhatsApp verify token, weak secrets,
  in-memory cache, or plain HTTP.
- Scrub PII before logs, AI calls, or ML data exports. Isolate prescriptions & KYC with separate
  encryption/access under **DPDP Act 2023 / Rules 2025** **(Lawyer)**.

## 6. Repo paths & checks
- Fast first: cached content shows at once; live data refreshes quietly.
- Go (`server/`, module `hyperlocall`): `go vet ./...`, `go test ./...`. Dev DB/Valkey:
  `docker compose -f deploy/compose.dev.yml up -d` (Postgres `55440`, Valkey `6390`, `TEST_DATABASE_URL`).
- Migrations: `server/internal/db/migrations/NNNN_name.sql` (never edit applied migrations).