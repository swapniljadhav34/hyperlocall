# HyperLocall: build status

Last updated: 2026-12-18

This file records what is built, what works, and what is left, for the server and the four apps.
Update it at the end of each work session.

## Summary

| Part | State | Left to do |
|---|---|---|
| Server (Go, `server/`) | Stage 1 done: cleanup, launch hardening, contracts frozen | Live in a real city |
| Customer app (`mobile/apps/customer`) | About 70% complete: all screens built, full order flow works end to end | Polish, a few bugs, vertical restyles, final review, release APK |
| Partner app (`mobile/apps/partner`) | Rebuilt in the new design; every partner route but the phone preview link has a screen; checked on the emulator | Phone preview link (needs a decision, see below); final review |
| Pilot (rider) app (`mobile/apps/pilot`) | Rebuilt in the new design; every pilot route has a screen; location-sharing bug fixed; checked on the emulator | Final review |
| Admin console (`mobile/apps/admin`, web) | Rebuilt: 15 places, every admin route has a screen, Studio editor with live phone preview | Phone preview link (same decision); browser review |

## Server

- Go module `hyperlocall` (Postgres + PostGIS, Valkey). Contracts in `contracts/` are generated with
  `cd server && go run ./cmd/contracts`; a test fails when they drift. Rules for clients: `contracts/CLAUDE.md`.
- Stage 1 is done (see the plan for the rules it keeps): money in integer paise, `Idempotency-Key` on mutating
  routes, rate limits, double-entry ledger, append-only Studio versions.
- Payments: direct UPI to the store with UTR, cash or UPI at the door, Razorpay, pilot dues, prepaid tokens.
- Studio (server-driven UI): 14 block types, layouts, 29 slots on native screens, festival and campaign pages,
  mascot library (`GET /v1/mascot`), 17 palettes, two-admin publish rule.
- Recent additions for the customer app:
  - Categories-tab shelves slot (`slot:explore:shelves`): hand-picked category shelves in `tiles`, `scroll`
    or `cards` style.
  - Brand shelf on category pages (`slot:plp:brand_shelf`).
  - Support and offers banner slots; nav "More" card; cart recommendations; home popup and tip.
  - Single-slide heroes; a full-width `slider` hero; 3-column grids.
- Added in the app passes (each with an integration test, `TestAdminDisputeQueues`, `TestMandateRead`):
  - `GET /v1/partner/mandate`: the store's UPI auto-pay mandate.
  - `GET /v1/admin/returns` (disputed returns by default), `GET /v1/admin/scrap/disputes`,
    `GET /v1/admin/pilot-dues` (owed by default). Admins could act on these but had no list to find them.
- Fixed: `GET /v1/admin/pilots` returned 500 (the list read 20 of 25 columns). The merch report error now
  names the four real kinds (promotion, campaign, ad, tag).
- Checks (2026-12-17): `go build ./...`, `go vet ./...` and `go test ./...` all pass.
- Per-shop and per-pilot terms (2026-12-18). Each shop and pilot has its own pricing and commission. Anything
  not set falls back to the published Pricing & commission, which now serves as the defaults.
  - Migration 0052 adds `stores.terms`: commission %, commission by tier, fixed fee per order, delivery fee by
    distance (the same for every tier), platform fee and small-cart fee. Goods bills (`orders/quote.go`) use
    these values; bookings use the shop's commission and fixed fee.
  - `stores.fee_slabs` (shop token fee) and `pilots.token_fee` (pilot token fee) already existed; they can now be
    edited.
  - Routes (`pricecfg/terms.go`, all audited):
    - `GET/PUT /v1/admin/stores/{id}/terms`; new permission `stores.terms` (owner, finance).
    - `GET /v1/admin/pilots/{id}/terms` and `PUT /v1/admin/pilots/{id}/token-fee` (`pilots.pay`).
    - `GET /v1/partner/terms` and `GET /v1/pilot/terms` (read-only).
  - Admin: a "Pricing & commission" card on each shop in the partner detail, and a "Pay & commission" card in the
    pilot detail. Each row is marked as the shop's or pilot's own value or the default.
  - Partner app: More → Charges. Pilot app: a "Your pay" card on Money. Both are read-only, with Hindi and Marathi.
  - Checked: unit test `TestStoreTermsOnBill`. On the demo database, the partner terms route read terms set by
    SQL (then cleared). Not checked: the admin save from the console (needs an admin sign-in with two-step) and
    the new screens on a device.
- Product details and easier forms (2026-12-18).
  - Bug fixed: saving a product in admin Catalog → Edit no longer wipes its details (colour, size, material…).
  - Admin: new and edited products have a second "Details" step with one box per detail from the category's list
    (choices as dropdowns), plus a "Details" row action. Detail lists come from
    `GET /v1/admin/catalog/spec-fields?category_id=` (`catalog/specfields.go`), which adds an "e.g." per detail.
  - Partner app: Add product shows the same details after a category is picked
    (`GET /v1/partner/catalog/spec-fields`); required ones block sending. HyperLocall still checks the product.
  - Admin forms: no more comma lists, typed ids or JSON in normal forms. Pickers search categories, brands, shops,
    cities, zones, services, tags, products and pilots (new Studio lookup kinds in `studio/lookup_console.go`);
    lists are chips; bands (delivery fee, token fee, zone outline) are row tables; dates use a calendar; confirming
    a payment picks from the order's payments (`adminOrder` now returns `payments`). Category rules are a form.
    Studio's block props and filters stay JSON (advanced).
  - Every box has an "e.g." line and every money box says who pays whom (admin, partner and pilot apps). The
    shared kit adds `HlFieldNote` and `HlField(example:, note:)`; partner `TextBox` gains `example`, `note`,
    `lines`, and a new `ChoiceBox`. New partner and pilot lines have Hindi and Marathi.
  - Detail names and choices come from the server in English, so they show in English in the partner app.
  - Checked: analyze and tests for all apps and the kit, server vet and tests, contracts regenerated.
    Not checked: any of these screens on a device or in a browser, and admin saves (need two-step sign-in).

Demo stack (for testing only, never the dev database):
- API on port 8080 with the throwaway database `hldemo` in the `hl-test-pg` container.
- `seed.exe` adds the default Studio pages; `seeddemo` adds demo stores, products, a rider and an admin.
- The new home and vertical page designs are saved but **not live** on the demo: the two-admin rule needs a
  second admin to approve and publish them.

## Customer app

Built on the shared kit (`mobile/packages/kit`): Studio engine, mascot (99 poses, event-based motion,
palette recolour), HyperLocall palette, Fluent icons, translations in English, Hindi and Marathi.

Done and checked on the emulator:
- Splash, onboarding, OTP sign-in, location.
- Shell: see the 5-tab bar below (replaced the 3 tabs and the "More" popup).
- Home: gradient header whose colour follows the hero picture, category tabs, Studio body.
- Categories tab: Studio shelves plus a "Services near you" grid (each vertical shown once).
- Category page with brand shelf, search (with barcode lookup), product page (picture carousel, sizes,
  details, 3D view for furniture and electronics, offer and similar-item slots).
- Add-to-cart animation, cart with recommendations and the society cart, checkout with direct UPI and UTR,
  live tracking with the mascot as the rider, delivered.
- Orders, refunds, wishlist, coins, addresses, profile, support, pilot dues.
- Verticals: parcel, printing, scrap, health, bookings (salon, repairs, pet care, legal), directory.
- Every customer API route has a screen, except a few on purpose (Razorpay webhooks, dev routes,
  `/v1/me/audiences`).

Changed on 2026-12-17:
- One fixed look: every customer screen uses the mascot's purple (#924EBD, measured from the pose
  art) for headers and brand colour. Page, tab, store and service palettes no longer recolour the app,
  and the header no longer follows the hero picture. The buy-button gradient stays locked.
- Carousels are ordinary Studio blocks: the app no longer pulls the first carousel up into the header;
  it shows where the Studio places it (on the live home page: below "Shop by budget").
- Even menus: the top tabs have one round badge each with a still mascot; the More menu tiles share
  one wash and a fixed two-line name.
- Delivery-time picker (checkout and parcel): one tile per server option with time, icon and price.
- All 76 Studio pages are live (second demo admin approved them on request).

Changed later on 2026-12-17 (new screens from `muscket/new screens`):
- Old UI removed from every app: the Lottie catalogue and its 137 bundled files, the placeholder
  mascot disc, the theme-manifest fetch and the last Material icons (all Fluent now).
- 5-tab bar with branding that hides on scroll: Home, Categories, Chat, Offers, Cart (with count).
  Chat lists live orders (store and rider chat) and help chats; Offers lists coupons the admin listed
  (`GET /v1/coupons`, APPLY keeps it for checkout) and deals under ₹99.
- Default header colour is blue to purple (#1F8BE0 → #6D3BE6). Studio option: a page whose first
  block is a carousel with `blend_header: true` draws it inside the header, and the header, tabs and
  status bar take each slide's colour (its `bg`, else the photo's) with the photo melting into them.
- Categories tab: one section per shopping service, each showing its sub-categories as glass picture
  tiles (the user's own tile art), then "Home services & more". Studio shelves still replace it, and
  `category_icon_matrix` has a new `style: glass`.
- Category page: the left rail shows the aisle's sub-categories ("All" first) with pictures; an Offers
  filter chip; a parent category's products include its sub-categories' products.
- Search: recent searches (kept on the phone), trending tags, popular aisles as picture tiles, popular
  products near you.
- Cart: "Saved ₹x", struck MRP per line, "Missed something?" (Studio slot, else best sellers), coupon
  row, bill summary with the MRP discount and a savings line, where it is delivered. The cart bar shows
  the saving and a white "View cart" button.
- Tracking: light page with the gradient header, arrival chip, map (light style), four-step bar,
  rider card with call and message, delivery code. Rider tips are not built (the server has no tips).
- Server: category pictures (migration 0049, admin PATCH `image_id`), listed coupons (migration 0050,
  `GET /v1/coupons`, admin PATCH `is_listed`), demo print shop, scrap dealer and two riders, 28 demo
  sub-categories with pictures.
- Admin console: category "Picture" / "Remove picture", coupon "List in app" / "Hide from app".

Known issues and left to do:
- Notifications do not arrive: the three apps' `google-services.json` are placeholders
  (`REPLACE_WITH_REAL_FIREBASE_PROJECT`) and the server needs `push.fcm_service_account_json`. Needs
  your Firebase project.
- New Stage 1 integration test `TestListedCouponsAndSubCategories` compiles but has not been run
  (needs a test database).
- Restyle some verticals (bookings/legal, printing, scrap, community) to the new design.
- Demo has no supply for printing, parcel, transport, scrap and community, so they do not show in "More".
- Barcode camera scanning needs the `mobile_scanner` package (adding it was blocked); typed lookup works.
- Final review: screenshots in light and dark, English and Hindi, recordings, and a release APK.

## Partner app

Done (new design: gradient tab headers, mascot poses, Fluent icons, en/hi/mr):
- Start and onboarding, OTP sign-in, Today (summary from `/v1/partner/today`, open/close slider, busy
  modes, stock confirmation, counters), orders (accept, pack with bag labels, weights, prescriptions),
  stock and stock tools (catalog import, product tags, subscription picklist), products and offers.
- Grow: weekly report, missed demand, festival campaigns (join, fit, report), HyperLocall deals (opt-in),
  ads, shop discounts, smart lists, owner approvals.
- Owner consent by OTP (`consent.dart`), needed before ads and merchant-funded promotions.
- Store page designer (`store_page.dart`, `/v1/partner/studio/*`): sections, reorder, submit for approval.
  It replaces the removed shop-photo route.
- Money: invoices, refunds, payouts, UPI auto-pay card (`/v1/partner/mandate`). Returns, print jobs,
  scrap pickups, professional bookings, business settings.
- Checked on the emulator (2026-12-17): sign-in, Today, More, Grow, Store page load live demo data.
- `flutter analyze` clean, `flutter test` 4/4.

- Store page sections can show automatic picks or the shop's own hand-picked products (searched
  through `/v1/partner/studio/lookup`, up to 40, in the order picked).

Left: "Tokens last N days" now shows "90+ days" past 90 (in code, not yet in the installed APK).
Phone preview links (`preview-link`, also in the admin Studio) give a token, but the customer app has
no way to open it: links into the customer app are switched off on purpose ("an off service must never
open from a link"). Choose either a preview-only deep link or a "type a preview code" entry in the
customer app. Until then, both editors preview in-app with the same rendering customers get.

## Pilot (rider) app

Done: start and documents, duty (offers, live map, demand card from `/v1/pilot/demand`), job (pickup with
bag scan, drop with code), routes, returns, money, tokens, me, SOS; new design with tab headers and mascot.
`flutter analyze` clean, `flutter test` 5/5.

Fixed on 2026-12-17 (found on the emulator):
- Location sharing never started on Android: the manifest lacked `FOREGROUND_SERVICE` and
  `FOREGROUND_SERVICE_LOCATION`, so Android refused the location service and dispatch never saw the
  rider. Both are declared now. Google Play asks for a short declaration of foreground location use.
- A rider already on duty when the app opened (before location was allowed) never shared, even after
  allowing it. The sharer now asks once, drops a failed stream and retries on the next refresh
  (`test/location_test.dart`).
- Checked: the demo rider signs in, goes on duty, and the live position reaches the server; the demand
  card hides when there were no orders nearby in the last 30 minutes.

- Statements: tapping one downloads its PDF (`/v1/pilot/invoices/{id}/pdf`) and opens the phone's
  share sheet (save, print, send). Uses the `printing` package the partner app already uses (no new
  package in the workspace). Checked on the emulator.

## Admin console

A Flutter web console. Menu (each place shows only for roles that may use it):
Overview, Orders, Support, Switchboard, Partners, Pilots, Catalog, Marketing, Studio, Money,
Places & pricing, Sentinel, System, Maintenance, CA exports.

- Orders: orders with detail (confirm payment, assign pilot, open geofence, cancel), live pilots, SOS,
  disputed returns, scrap disputes, service claims.
- Support: tickets with replies and internal notes, canned replies, privacy requests, inbox, app crashes.
- Partners: stores (approve, reject, suspend, flagship, manager powers, fee coupon), licences.
- Pilots: documents, tier, safety checks, location warnings.
- Catalog: products (approve, edit, retire), pictures, categories and rules, tags, search words, app
  texts, mascot poses, broken pictures.
- Marketing: promotions, coupons, shop offers, campaigns, ads, brand accounts, smart product lists.
- Studio: pages, templates, festival calendar, zone switches, search gaps. The editor has a block list,
  block forms from the server catalogue, page colours (preset, palette, light/dark, shuffle), a live phone
  preview through the kit's Studio engine, and the save, submit, approve/schedule, roll back and archive
  flow. The admin who submitted cannot approve (two-admin rule).
- Money: earnings, payouts (bank file, mark sent), shop refunds, cash deposits, pilot dues, held fee
  give-backs on returns, fee coupons, GST rates.
- Places & pricing: cities, zones, shift slots, delivery pricing (draft, test, publish), feature flags,
  waitlist.
- System: jobs, audit log, app updates (upload, rollout), planning, merch report. AI settings can find
  local model servers.
- The old theme studio was removed (its routes were removed in Stage 1; Studio replaces it).
- `flutter analyze` clean, `flutter test` 5/5 (includes opening every menu place as owner).

- Pricing: view the built-in rules and start a draft from them (`/v1/admin/pricing/default`).
- Studio: "Pick items" on a block chooses products, categories, brands, tags, lists or stores by name
  from the live catalogue (`/v1/admin/studio/lookup`) instead of typed ids.

Left: a review in a browser; the phone preview link decision (see Partner app).

## Still to do across the project

- Customer app: vertical restyles, demo supply for more verticals.
- Final review of all apps (light/dark, English/Hindi) and release APKs.

## How to run checks

- Server: `cd server && go build ./... && go vet ./... && go test ./...`
- Apps: `cd mobile/apps/<app> && flutter analyze && flutter test`
- Kit: `cd mobile/packages/kit && flutter analyze && flutter test`
- Emulator build: `flutter build apk --profile --target-platform android-x64,android-arm64 --dart-define=HL_API=http://10.0.2.2:8080`

## Phone testing fixes (17 Dec 2026)

- Customer: checkout no longer crashes (coupon is cleared after the screen is drawn).
- Partner: "Slide when packed" asks for the bag labels the server requires; the rider types the same labels at pickup (no camera scanner yet).
- Partner store page: "Add a section" sheet redesigned and scrolls; the Shop card has a size (compact/regular/tall) and an optional cover photo.
- All apps: screens stay above the phone's navigation bar.
- Old design removed from the code: dark studio colours, GlassCard, Glyph3D, dark buttons and logo variants. Work-app headers use the blue→purple brand gradient.
- Partner and pilot apps are named "HyperLocall Partner" / "HyperLocall Pilot" with the mascot icon.
- Pilot "Me": photo status badge and "My documents" (upload missing ones; an admin checks them under Pilots in the console). The demo riders have no documents yet.

## Console: Pricing & commission page, per-rider pay (17 Dec 2026)

- New console page "Pricing & commission" (replaces the JSON "Pricing" tab under Places, now called "Places").
  Plain ₹ / % / km fields for: commission (default, per delivery option, fixed per order), commission
  per aisle (saved at once), shop token fee steps, customer fees (on/off, amount, by distance, free
  above, which delivery options), rider pay per vehicle and bonuses, rider token fee, delivery options,
  order limits, GST/TDS/TCS, parcels, home services, and version history (copy an old version back).
  Start editing → Save draft → Test an order (bill + who earns what) → Publish (owner).
- Per-rider pay: migration 0051 (`pilots.pay_terms`), `PUT /v1/admin/pilots/{id}/pay-terms`
  (permission `pilots.pay`: owner, finance; audited). Dispatch uses a rider's own terms for offers, hand
  assignment and the pay shown on an offer. Console: Pilots → a rider → "Pay".
- Live demo prices today: 0% commission, no shop or rider token fee, platform fee off — the platform
  earns nothing per order until these are set and published.
- Not done: a commission rate for one shop (the pricing engine has a slot for it; nothing stores it yet).
- Studio still edits block settings as JSON next to a small preview; a full-screen phone preview with
  click-to-edit forms is the next piece.

## Studio: legos, live phone, builds, phone app, custom sections (18 Dec 2026)

- Studio (console and the new "HyperLocall Studio" Android app, `mobile/apps/studio`): the phone runs
  the real customer app with the draft page in it; click or tap a section to edit it; screen list from
  Splash onward; 48 ready legos in drawers (drag, drop or tap to add); Builds (load or compare earlier
  designs, kept per browser/device); "I work alone" turns off second-admin approval (owner only).
- New block `custom_section` (server, contracts, kit): built from small legos — words, picture, button,
  product card, product rail, grid, banner pager, list, tabs, search box, input box, chips, box, space.
  The server checks the tree (at most 80 legos, 6 deep, colours, words, pictures, taps, no typed prices).
  The section's real items are its data_ref (smart list, picked products, a category's or brand's
  products, categories, shops or brands). Older apps skip the block.
- Lego editor (`studio_custom.dart`): list of legos, "Add a lego" sheet with examples, change / move /
  copy / remove with Undo, picture chooser (upload in the browser only), "Real items" picker by name,
  live preview. Tapping one piece of a custom section on the Studio phone opens that piece.
- "Build your own" drawer: 8 starter custom sections (15A–15H).
- Not checked yet on a real sign-in: saving and publishing a page with a custom section, and the
  piece-tap on the phone.
- City copies (18 Dec 2026): a page can have its own copy per city (slug `home:city3`). Customers in
  that city get the live copy; every other city gets the main page; apps still ask for `home`, so no
  app update. Live copies are looked up from a 30-second list (refreshed on every publish). Slots
  have no city copies. `GET /v1/admin/studio/cities?slug=&scope=` lists cities (centre of their
  areas) with each one's copy. Studio: a city strip on the phone ("Choose a city" / "City copy")
  moves the phone, previews and legos to that city, opens its copy or makes one from the open page.
- Unsaved Studio work is kept on the device (browser storage; on the phone app, shared preferences,
  as are Builds) and offered back when the page is opened again at the same saved version.
- Checked: a live Indore copy was served to an Indore place and the main Home to the other city (temp
  server, test rows removed). Not checked with a real sign-in: making, editing and publishing a copy.
- Studio editor laid out like Puck (18 Dec 2026). PC (1200 px and wider): Add (legos) and Outline
  (blocks in order, drag to move, a custom section's legos nested) on the left; the running app big
  in the middle; the chosen block's settings on the right (`BlockSettingsPanel`), each change shown
  in the app at once. Narrower: Add and Outline open as sheets. Phone (mobile first): the app fills
  the screen; Outline, Add and a block's settings slide up as sheets over it. Legos dragged onto the
  phone land above or below the block under the pointer (a line shows where).
- Block settings come from the server: `GET /v1/admin/studio/blocks` now also returns `fields` (every
  block's settings: label, control, choices, limits, example, note, usual value; lists with their
  item fields) and `field_labels` (plain names of sources, smart lists, card designs and orders),
  from `server/internal/studio/fields.go`. A new setting there shows in the Studio without a Studio
  update.
- Every setting is written: a block added or changed in the Studio holds all its settings, ones left
  alone at their usual value (`fillBlock`). "" and empty words mean "the usual value": the server
  checks a block without them, keeps them in the saved page, and drops them when compiling, so apps
  never get them (`blanks.go`). Tested: every block with every setting at its usual value, and every
  choice, is accepted (`fields_test.go`).
- Not checked signed in: the new layout, drops on the phone, and saving filled blocks.

## Studio rebuild: legos as objects, inline Edit panel, shop mode (19 Dec 2026)

- One screen, no pop-up forms. Left: Add (pieces in drawers Basics, Products, Banners, Shop by,
  Navigation, Card parts; each with a live mini copy, a line on what it does and a "See how it works"
  demo; drag onto the phone or tap Add), Blocks (the ready-made blocks) and Layers (every block and,
  inside a "Build your own" section, every piece nested; tap to choose, drag a piece onto another to
  move it there, eye to hide, item counts). Middle: the live phone, unchanged. Right: the Edit panel
  with Content · Style · Link · When (`studio_panel.dart`, `studio_block_form.dart`). Pop-ups are
  left only for "Delete this?". Undo / Redo in the top bar.
- Legos are objects (`custom_section.go`, kit `lego_section.dart`): 28 kinds; any piece goes inside
  another. Every piece has width (fit, small, medium, large, full, fill; snaps), height, padding and
  margin per side, background colour, gradient or picture (with darkening), border, corners, shadow
  and words colour. New: Mascot, Badge, Line, Sale timer, Category tiles, Shop cards, Brand logos and
  the card parts (item photo, name, pack, price, crossed-out MRP, discount, Add button). The product
  card is made of parts, with 6 starting designs; rows, grids and sliders repeat it per item. Buttons
  (Add too) take a look, a shape, an icon or mascot, and any colour or gradient; they start purple.
- Each piece can load its own list (at most 6 per section): favourites, new arrivals, ending soon (new
  `ending_soon` rule: offers ending within 48 h), picked for you, on offer, under ₹…, a category,
  picked products, a brand, a #tag, a saved list, shops, brands, or the owner's own pictures.
- Block "When": show from/until, hours of the day, everyone/new/returning buyers, hide when empty.
  The Studio phone always shows the block.
- Shop mode: the Studio app asks "My shop" or "HyperLocall team". A shop signs in with its phone and a
  code, opens straight on its own store page (made the first time), sees only its own products, and
  sends the page for approval. The partner app's old page editor is replaced by a "Design my page"
  card with these steps.
- Checked: server build, vet and studio/contracts tests; kit, admin, customer, partner and Studio app
  analyze; kit (64), admin (12), customer (9) and partner (4) tests.
- Not checked: any of this signed in on a real server (sign-in needs the owner's two-step code), drags
  on the phone, shop sign-in on Android (the server may ask for a Play Integrity statement the Studio
  app does not send), and shop sign-in in the browser console (the server only allows a shop sign-in
  from the partner web app's own site). Picture upload works in the browser only.
