# HyperLocall user guide

This guide explains what HyperLocall does, function by function, in simple words, with an example
for each. For every function it also says **which file to open** if you want to change it: the app
screen (frontend) and the server code (backend).

| Read this | When you want to know |
|---|---|
| [customer.md](customer.md) | What the customer app does, screen by screen |
| [partner.md](partner.md) | What shop owners and staff do in the partner app |
| [pilot.md](pilot.md) | What riders and drivers do in the pilot app |
| [admin.md](admin.md) | What the HyperLocall team does in the admin console (web), including the two switchboards |
| [studio.md](studio.md) | How app pages are designed without new app releases (Studio) |
| [server.md](server.md) | What each part of the server does, its settings and its files |
| [api-routes.md](api-routes.md) | Every one of the 584 server routes (generated list) |
| [editing-and-updating.md](editing-and-updating.md) | How to change a screen, a text, a setting or a route, run the checks, and release |
| [go-live.md](go-live.md) | Every account and key you need, where each goes, and the final-run checklist |

## What HyperLocall is

HyperLocall connects people with the shops and services **in their own area**. A customer orders
from a nearby shop, the shop packs it, and a local rider (a "pilot") brings it, usually within the
hour. It also books home services, carries parcels, collects scrap and sends files to print shops.

Money is simple on purpose:

- **The customer pays the shop directly**, by UPI to the shop's own UPI ID (the default), by cash or
  UPI at the door, or online through Zoho Payments when the team switches it on.
- **HyperLocall never holds the order money** (except Zoho/Razorpay payments, which it passes on to
  the shop in payouts). Shops and pilots buy **tokens** (prepaid credits) from HyperLocall; the
  platform's commission and fees come out of those tokens.
- **Pilots are paid directly too.** The customer pays the pilot's delivery fee and tip at the door
  (cash or the pilot's own UPI ID). When a shop offers free delivery, the shop pays the pilot at
  pickup. HyperLocall only records it, so nobody can skip paying a pilot.

Example: Asha in Kothrud, Pune orders 2 kg rice and oil from Shree Kirana 1.2 km away. The bill
says ₹312 to the shop and ₹25 delivery to the rider. The app picks "UPI to the shop" for her. Her
UPI app opens, she pays ₹312, and the app reads the UPI app's answer (success, reference
412345678901) by itself. Shree Kirana's owner sees "₹312 paid by UPI, ref 412345678901", checks the
bank app, slides **Amount received · Accept order** and packs. Ravi (a pilot) picks it up with the
shop's code and hands it to Asha, who gives him her delivery code and pays him ₹25 by cash or his
UPI ID. HyperLocall's commission comes out of the shop's tokens and its dispatch fee out of Ravi's.

## The five apps and the server

| Part | Who uses it | Where it runs | Folder |
|---|---|---|---|
| Customer app | People who buy, book and send | Android phone (iPhone later) | `mobile/apps/customer/` |
| Partner app | Shop owners, managers, staff, packers, service professionals | Android phone or tablet | `mobile/apps/partner/` |
| Pilot app | Riders and drivers | Android phone | `mobile/apps/pilot/` |
| Admin console | The HyperLocall team (owner, operations, finance, support, design) | Web browser | `mobile/apps/admin/` |
| Studio app | The team or a shop owner designing pages on a phone | Android phone | `mobile/apps/studio/` (reuses the console's Studio) |
| Shared kit | Every app: sign-in, colours, buttons, cards, maps, translations | (a library) | `mobile/packages/kit/` |
| Server (API) | All apps talk only to it | One Go program + PostgreSQL + Valkey | `server/` |

All apps are **Flutter** (Dart). The server is **Go**. The apps never decide prices or money: the
server works out every bill, and the apps show it.

## Folder map

```
HyperLocall/
├─ server/                     Go server (the backend)
│  ├─ cmd/api/                 the program that runs the API and the background jobs
│  ├─ cmd/contracts/           writes contracts/openapi.yaml from the code
│  ├─ cmd/admintool/           owner tools (reset an admin, rotate keys)
│  └─ internal/<package>/      one folder per area: orders, payments, telegram, maps ... (see server.md)
│     └─ db/migrations/        database changes, numbered 0001_… to 0055_… (run automatically)
├─ mobile/
│  ├─ apps/customer/lib/       customer app: screens/, l10n/customer_texts.dart (Hindi, Marathi), router.dart
│  ├─ apps/partner/lib/        partner app: same layout
│  ├─ apps/pilot/lib/          pilot app: same layout
│  ├─ apps/admin/lib/          admin console: screens/, shell.dart (the menu), session.dart (sign-in)
│  ├─ apps/studio/lib/         Studio phone app (one file; screens come from apps/admin)
│  └─ packages/kit/lib/src/    shared: app/ (sign-in, services), theme/ (colours), widgets/, i18n/, maps/
├─ contracts/openapi.yaml      the list of every server route (generated; do not edit by hand)
├─ deploy/                     running it live: compose files, Caddy, Cloudflare Tunnel, OSRM, backups
├─ docs/guide/                 this guide
├─ STATUS.md                   what is built, what works, what is left
├─ RUN_COMMANDS.md             commands for the local demo on Windows
└─ CLAUDE.md                   design rules for every change (new palette only)
```

## How the pieces talk

```
 Customer app ─┐                                   ┌─ PostgreSQL + PostGIS (all data, money ledger)
 Partner app ──┤   https://api.<your domain>/v1    ├─ Valkey (rate limits, live locations, caches)
 Pilot app ────┼──► Cloudflare Tunnel ─► Caddy ─► API ─┼─ OSRM (our own road engine, Maharashtra map)
 Admin console ┘   (+ a live WebSocket for updates) ├─ Telegram bot (login codes and alerts)
                                                    ├─ Firebase (push notifications)
                                                    ├─ Zoho Payments (online pay, sandbox first)
                                                    ├─ WhatsApp (optional), Google/Ola (optional search)
                                                    └─ Cloudflare R2 (photos and documents)
```

## Words used in this guide

| Word | Meaning |
|---|---|
| Partner | A business on HyperLocall (a shop or a service professional). One partner can have several stores. |
| Store / shop | One outlet of a partner, with its own address, stock, UPI ID and staff. |
| Pilot | A rider or driver who carries orders, parcels and returns. |
| Zone | An area on the map (drawn in the console) where HyperLocall delivers. |
| Service | A kind of business: groceries, pharmacy, parcels, home services… Each is off, testing or live. |
| Tokens | Prepaid credits shops and pilots buy from HyperLocall. Fees are taken from them. Not money: they cannot be sent or cashed out. |
| OTP | One-time code for signing in. HyperLocall sends it **by Telegram** (WhatsApp optional). No SMS. |
| UTR | The 12-digit bank reference of a UPI payment. The customer **never types it**: the UPI app's answer carries it. |
| Studio | The page designer. Most screens are pages built from blocks, changed and published without an app update. |
| Paise | Money inside the server is in paise (₹1 = 100 paise) so nothing is lost to rounding. |
| Idempotency-Key | A random id the app sends with each money action, so pressing twice never charges twice. |
