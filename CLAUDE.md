# HyperLocall — rules for every Claude Code session

The full plan is `docs/MASTER_PROMPT.md`; progress is `docs/PROGRESS.md`; decisions are
`docs/DECISIONS.md`; every package and its reason is `docs/DEPENDENCIES.md`.
When a session starts: read `docs/MASTER_PROMPT.md` and `docs/PROGRESS.md`, then continue from the
next unfinished step.

## 1. The owner's four rules
1. Always use simple, human-readable language in code.
2. Comment every function and every variable where possible.
3. Check for probable security issues.
4. Before handing over, verify twice that the code is correct, secure and has no vulnerability.

## 2. How to work
- Work in small steps from the build order (MASTER_PROMPT sections 5.19 and 6.14). After each step
  run the checks (`go vet ./...`, `go test ./...`, later `flutter analyze` / `flutter test`).
  Write what passed and what did not into `docs/PROGRESS.md`, honestly.
- **Never commit or push unless the owner asks.** The exception is the AI engineer in production
  (Sentinel, MASTER_PROMPT 5.13), which works on its own private branches and applies a change only
  under the rules of that section (owner approval for anything protected).
- **Never delete files or data without asking.**
- Do not ask about anything MASTER_PROMPT section 8 already decides. For a real decision, name it,
  finish everything that does not depend on it, and list it in the report.
- Mark anything that needs a professional: **(CA)** for tax and accounts, **(Lawyer)** for law.
  Every such value is an admin setting, never a constant in code.
- Prefer a small number of well-known packages. Add a package only with a clear reason, and write
  that reason in `docs/DEPENDENCIES.md`.
- Reference projects (`C:\Users\swapn\Hyper_local_v1\hyperlocall`, `C:\Users\swapn\Zomato`,
  `C:\Users\swapn\HyperMedia`) are **read-only**. When copying code, review it line by line, rename
  it to the new layout, and bring its tests with it.

## 3. Brand and honesty
- The brand is spelled **HyperLocall** (never "Hyper Lacall").
- **All art is original.** Never copy another company's logo, product shape, colours or screens.
  Phones in the art are generic. Packaged goods have no real brand names.
  - Product photos come only from licensed sources: the brand, the seller's own photo, or a licensed
    catalogue. Never scrape.
  - UPI app icons are read from the apps installed on the phone; none are bundled.
- **No dark patterns** (CCPA *Guidelines for Prevention and Regulation of Dark Patterns, 2023*)
  **(Lawyer)**: no false urgency, basket sneaking, hidden charges or hard-to-cancel flows.
  - Urgency only from real data: the live ETA for this order, the real stock count, the real cut-off.
  - Never fake timers, fake "people viewing" counts, or a fixed "10-minute delivery" promise.
  - Every cancel and unsubscribe is as easy as the sign-up.
- **The seller is always shown** on the product, basket, order and invoice (Consumer Protection
  (E-Commerce) Rules, 2020) **(Lawyer)**.

## 4. Money
- Money is whole **paise** (`int64`); rates are **basis points** (100 bp = 1%). Never use floats.
- The server prices everything. The app sends only ids and quantities; totals from the app are ignored.
- Every money movement is a balanced **double-entry ledger** transaction. The database refuses an
  unbalanced one.
- Every money action is **idempotent** (client order id or `Idempotency-Key` header).
- A payment counts as received only after a trusted confirmation: a signed bank callback, a verified
  gateway webhook, the store confirming its own UPI receipt, or finance entering the UTR. A UTR can be
  used once. The payer's "success" screen is never trusted.
- Every money, payment, auth and permission rule has a **server-side test**. Never trust the app.

## 5. Secrets, production and privacy
- Secrets (payment keys, AI keys, bank secrets) are sealed (encrypted) in the database. No API ever
  returns them; the console shows only "set / not set" and a **Test** button.
- **Production refuses to start** with: fake payment, SMS, maps or mandate providers; printed OTPs or
  weak secrets; an in-memory cache; plain-http URLs.
- **Personal data** (names, phones, addresses, UPI IDs, OTPs, tokens, prescriptions) is never sent to
  an outside service unless that service needs it. Logs never contain it. Anything sent to an AI
  model is scrubbed first.
- **Health and identity data** (prescriptions, KYC documents) is stored apart, with its own
  encryption key and stricter access.
- **DPDP Act 2023 / DPDP Rules 2025** **(Lawyer)**: consent notices; in-app data export and account
  deletion; breach reporting; a grievance officer; retention jobs that delete old data.

## 6. Speed and battery
- Fast first: cached content shows at once; live data replaces it quietly.
- Live 3D only where MASTER_PROMPT 6.4 allows; it stops when idle, off screen, in Battery Saver and
  on low-end phones.
- Respect the phone's "reduce motion" setting everywhere.

## 7. Practical notes for this repository
- Go server: `server/` (module `hyperlocall`). Run `go vet ./...` and `go test ./...` from `server/`.
- Local services for development and tests: `docker compose -f deploy/compose.dev.yml up -d`
  (PostgreSQL + PostGIS on port 55440, Valkey on port 6390). Tests that need the database read
  `TEST_DATABASE_URL`; they are skipped (and say so) when it is not set.
- Migrations: `server/internal/db/migrations/NNNN_name.sql`. Never edit a migration that has been
  applied anywhere; add a new one.
