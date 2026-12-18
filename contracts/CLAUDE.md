# HyperLocall client contract — rules for the Web Studio and the apps (Flutter)

This folder is the source of truth. `openapi.yaml` and `sdui_schema.json` are generated from the Go server
(`cd server && go run ./cmd/contracts`); a server test fails when they drift. Never edit them by hand.

## 1. Routes
- **Only routes in `openapi.yaml` exist.** Do not invent, guess or "assume REST" a route, field or query param.
  If a screen needs something that is not there, stop and ask for a server change.
- Tags = audience: `Customer`, `Partner`, `Pilot`, `Admin` (Web Studio + console), `Public`, `Webhooks`
  (server-to-server, never call from an app), `Internal`/`Ops` (never call from an app).
- `{slug}` marked `x-greedy: true` may contain slashes (`v/grocery`): send it unescaped.
- `x-admin-action` names the admin permission a console route needs; `x-principal-kinds` the token kinds.

## 2. Auth, headers, errors
- `Authorization: Bearer <access token>` from the OTP sign-in of that app. A token of the wrong kind is 403.
- Errors are always `{"error": {"code", "message", "details"?}}`. Branch on `code` (stable); show `message`.
- `Idempotency-Key` (8–128 of `A-Za-z0-9_-`) is **required** on: `POST /v1/orders`, booking a service,
  booking a parcel, booking scrap pickup, order exchange. Generate one per user intent, reuse it on retry.
  Same key + different body = 422 `idempotency_key_reused`.
- Clients must ignore unknown response fields (the server adds fields without a version bump). Requests
  must not send unknown fields: the server refuses them (400 `invalid_json`).
- Routes marked `x-rate-limited` answer 429 when called too often: back off, do not retry in a loop.

## 3. Money
- **Every amount is integer paise** (`*_paise`, `int64`/`Long`). Never floats, never rupees in JSON.
  Format only at display: `₹` + paise/100 with 2 decimals (or none when whole).
- Never compute a price, discount, fee or total on the client for anything that is charged. Show what the
  server returns (quote, cart, order). The checkout goal bar's `cart_total_paise` is display-only.
- **Direct-to-store UPI is the main way to pay a shop** (`payment_method: upi_store`; the quote's
  `payment_methods` says what this order allows: `upi_store`, `upi_at_door`, `cash`, `razorpay`, `upi_platform`).
  The platform never holds the shop's money. Flow:
  1. `POST /v1/orders` → the order is `payment_pending`.
  2. `POST /v1/orders/{id}/pay` → `upi_link` (fixed amount, the store's UPI ID, our `reference`). Open it with
     the UPI app (intent). Never let the user edit the amount.
  3. Optional but asked for: `POST /v1/orders/{id}/pay/utr {utr}`, the 12-digit UTR from the UPI app (spaces
     and dashes are ignored; rate-limited). This does **not** confirm the payment. Errors: 422 `bad_utr`,
     409 `utr_used` (a UTR backs one payment only, across orders, top-ups and store refunds), 404.
  4. The order moves to the store (`placed`) only after a trusted confirmation: the store's 1-tap
     `POST /v1/partner/payments/{id}/received` (owner/manager; the partner app lists the payment with
     `claimed_utr` on the order), finance `POST /v1/admin/payments/{id}/confirm` (UTR + amount, or an empty
     body to confirm the customer's claimed UTR), or the bank callback (platform UPI). Never show
     "paid" from the UPI app's success screen. Until then the store cannot accept or pack
     (409 `payment_unconfirmed`).
- Pilots are paid directly too (`direct_pilot_pay`): the pilot's fare and tip are paid at the door, in cash
  or to the pilot's own UPI ID (`PUT /v1/pilot/collect-upi`). A store or customer who owes a pilot (free
  delivery the store gave, trip back, a cancelled ride) has a pilot due: customers see theirs with the
  pilot's UPI ID in `GET /v1/me/pilot-dues`, stores in `GET /v1/partner/pilot-dues`, pilots mark them
  received. A customer with an open pilot due cannot pay at the door; a store with an old one cannot
  accept orders.
- A customer's cancellation charges (not pilot dues) are added to their next bill (`previous_dues_paise`).
- Prepaid tokens: stores and pilots top up (`POST /v1/partner/credits/topup`, `POST /v1/pilot/credits/topup`
  → a UPI link to the platform; credited after the bank callback or finance confirms). Accepting an order
  or booking (store) or a job (pilot) holds the tokens it will cost, in the same step; without enough free
  tokens the accept is 409 `tokens_low` (top up first). Delivery or job completion uses the hold; a cancel
  frees it. Show `GET /v1/partner/credits` / `GET /v1/pilot/credits`, never compute balances.
- Lighter loose items: the difference comes back automatically (gateway refund, or HL coins with reason
  `weight_adjust` for UPI paid to the store). No refund ticket UI.

## 4. Roles (`server/internal/perms/perms.go`)
Partner app, per store:
| Role | Can |
|---|---|
| owner | everything, including every money decision (payouts, bank, merchant-funded offers, ad spend, promo opt-ins) |
| manager | runs the shop; each power below can be switched off per store by an admin |
| staff | counter (POS) and packing |
| packer | packing and stock counts only |
| professional | their own service jobs |

Manager switches: `edit_products`, `edit_prices`, `run_offers`, `max_offer_bp` (default 2500 = 25%, hard cap 5000
for anyone), `list_open_box`, `accept_high_value` (off by default), `start_stop_store`, `run_ads`,
`design_store` (store Studio pages), `manage_staff`, `edit_hours`. Hide controls the caller cannot use, but
the server is the judge: handle 403.

Owner consent (OTP): ad campaign create/activate, merchant-funded promotions, promotion opt-in and campaign
join need header `X-Consent-Token`. Flow: owner calls `POST /v1/partner/consents/otp {action, subject_id}`,
enters the SMS code in `POST /v1/partner/consents/verify`, gets `consent_otp_token` (single use, 10 minutes,
bound to store + action + subject). Without it: 403 `consent_required`. Managers may draft; the owner activates.

Admin console: owner role may do everything; others by action — `look.edit` (Studio edit/submit:
marketing), `studio.publish` (approve/publish/rollback: marketing), `promo.edit` (marketing),
`catalog.edit` (ops, catalog), `money.view` (finance), `support.act` (ops, support), `dispatch.act`
(ops, support; includes geofence overrides), `partners.review`, `kyc.view`, `pilots.review`, `pilots.tier`,
`stores.switches`, `places.edit`, `services.edit`, `pilots.safety` (ops), `console.read` (all roles).
When `studio.require_two_admins` is on, the publisher must differ from the author.

## 5. SDUI (Studio pages)
- Doc kinds: `GLOBAL_HOME`, `VERTICAL_HOME` (slug `v/{service_key}`), `FESTIVAL`, `CAMPAIGN`, `MERCHANT_STORE`,
  `MERCHANT_FLAGSHIP`, `HYBRID_SLOT` (slug = a `slot:*` key), `NAV_TABS` (slug `app_top_tabs`).
- Workflow: `DRAFT → IN_REVIEW → APPROVED_SCHEDULED → LIVE → ARCHIVED`; reject returns to `DRAFT`; rollback
  republishes an earlier version. Partners edit only their own store's `MERCHANT_STORE` (and `MERCHANT_FLAGSHIP`
  when an admin enables flagship), never `GLOBAL` docs.
- Exactly 14 block types and their props, card variants and data_ref kinds are in `sdui_schema.json`
  (`$defs/Block` + `x-block-specs`). An app that meets an unknown block type or card variant **skips that
  block silently**; never crash, never show a placeholder.
- Every block: `id`, `type`, `props`, optional `min_app_version`, `card_variant`, `action`, `data_ref`,
  `service_key`. Copy in props is a string or `{en, hi?, mr?}`; screen answers are already localised.
- Taps run `SduiAction` (`type`, `target`, `params`). Unknown action type: ignore the tap.

### Fetching a screen
- `GET /v1/screens/{slug}` (store pages: `GET /v1/stores/{store_id}/screens/{slug}`) with headers
  `X-Zone-Id` (or `lat`+`lng` query), `X-App-Version` (semver), `Accept-Language` (`en`|`hi`|`mr`),
  `If-None-Match` (the last `ETag`). 304 = keep the cached copy. Cache per slug + zone + language + version.
- The server already removed: blocks above your app version, verticals the Services Switchboard has `off`,
  and `testing` verticals for non-testers. Do not filter again and do not re-add.
- `hydrated` holds live items for the first 5 blocks, keyed by block id. For the rest call
  `POST /v1/discovery/hydrate {tenant_scope?, refs: [DataRef]}` (max 40 refs; results in the same order) as
  blocks scroll near the viewport. Never cache hydrated prices/stock longer than the screen session.
- Hybrid slots: `POST /v1/slots/resolve {slot_key, context}`; keys are listed in `$defs/SlotKey` (29):
  checkout goal bar / add-ons / promo strip, PDP offer strip / frequently bought / similar, PLP top banner /
  mid sponsored / tip / brand shelf, search pre-trending / zero results, tracking bottom card, cart empty
  state / recommendations, payment waiting card, orders top banner, order detail bottom card, account top
  banner, wishlist bottom rail, coins banner, booking bottom card, services top banner
  (`context.service_key`), home popup / tip, nav "More" card, Categories tab shelves
  (`slot:explore:shelves`), support top banner, offers top banner. Empty `blocks` = hide the slot (the
  Categories tab then falls back to each shopping vertical's own aisles).
  Native screens keep their own logic: a slot only adds content in its fixed place; prices, payment, legal
  label and order actions are never Studio content.
- `context.category_id` is a **number** (send `12`, not `"12"`); a string is 400 `invalid_json`.
- Limits: up to 60 blocks per page (3 per slot; 16 shelves in `slot:explore:shelves`), 20 slides per hero
  carousel.
- Shelves (`category_icon_matrix`): `data_ref.kind: categories` with no `ids` = the vertical's top
  categories, one id = that category's aisles, 2–24 ids = exactly those categories in that order (a
  hand-made shelf such as "Daily needs" = Dairy, Bread, Eggs). `props.style` `tiles|scroll|cards` (grid of
  small tiles, one sideways row, two big picture cards a row), `props.title`, `props.columns` 3–5.
- Brand shelves (`brand_spotlight_rail`, `data_ref.kind: brands`): in a category page's slot with no `ids`,
  only brands sold in that category (or its sub-aisles) show. A brand tap opens search filtered to it.
- Optional layout props (`x-layouts`): `hero_carousel.layout` `slider|cover_flow|peek`,
  `bento_spotlight_grid.layout` `bento|quilted` (3-9 tiles), `product_grid_section.layout` `grid|staggered`,
  `brand_spotlight_rail.style` / `inline_contextual_banner.style` `static|marquee` (endless ticker). Absent =
  the first value; an unknown value = the first value.
- Campaign filters on product `data_ref`s: `min_price_paise`, `max_price_paise` (price-cap stores: 4900, 9900,
  19900, 49900), `min_discount_bp` ("50% off and more" = 5000), `on_promotion`, `tag`, `brand_ids`.
- Copy never types a price (`₹99` is refused). A block with `cap_paise` writes `{cap}` in its copy; the app
  replaces `{cap}` with the formatted amount ("Everything under {cap}" → "Everything under ₹99").
- `inline_contextual_banner` and `quick_action_strip` may carry `mascot: "<pose key>"`;
  `variant: "campaign_header"` marks the full-width header of a campaign or festival page.
- Seeded campaign pages (also Studio templates): `campaign/under-49|99|199|499`, `campaign/flash-sale`,
  `festival/big-sale-days`, `festival/{diwali,holi,eid,christmas,raksha-bandhan,navratri}`, `campaign/combo-deals`,
  `campaign/brand-week`, `campaign/new-launches`, `campaign/clearance`, `campaign/monthly-ration`,
  `campaign/welcome`, `campaign/weekend-specials`, `campaign/payday`, `campaign/gifting`,
  `campaign/{service}-days`, `campaign/services-week`. Open any with `GET /v1/screens/{slug}`.
- Top switcher: `GET /v1/screens/app_top_tabs` → `tabs[]` (`service_key` `all` is the home tab).

### Mascot
- `GET /v1/mascot` (public, ETag, `If-None-Match` → 304): `{version, poses: {key: {url, url_1080, recolor,
  bundled}}}`. Apps bundle every pose in `x-mascot-keys` (99) and use the server copy only when `bundled` is
  false. Cache the downloaded file; never block a screen on it.
- `recolor: true` lets the app tint the pose's purple parts to the screen palette; never redraw a pose.
- Admin: `GET /v1/admin/mascot`, `PUT /v1/admin/mascot/{key} {media_id?, recolor?, sort?}` (upload with
  `POST /v1/media` first; a transparent PNG/WebP), `DELETE /v1/admin/mascot/{key}` (back to the bundled pose).

### Theme
- 16 Material 3 Expressive palettes plus the brand palette `hyperlocall` (#17, the app default; `x-palettes`,
  light + dark roles), every on-colour pair WCAG AA (≥ 4.5:1). Studio "Shuffle Palette" picks among them;
  presets (old themes, festivals, the 4 brand gradients `hl_*`) are in `x-theme-presets`.
- A resolved theme may carry `gradient` (header, top to bottom), `on_gradient` (its text colour) and
  `gradient_scrim` (`#RRGGBBAA` wash to draw over a bright gradient under the text), and `accents`.
- **The conversion CTA (Add, stepper, Checkout, Pay, Place order, Book) is always the brand violet `#5125D3`
  with `#FFFFFF` text (7.5:1)**, drawn with the gradient `x-cta.gradient` (`#6B00BE` → `#5125D3`), in every
  palette, mode and theme. Docs cannot override `cta`/`on_cta`; apps must not either.

## 6. Legal metrology, FSSAI, Rx
- Every product card and PDP shows the server's `label`: `mrp_paise`, `net_qty`, `expiry_or_best_before`,
  `country_of_origin`, `manufacturer`, `veg_type` (`veg` green dot, `non_veg` brown triangle, `egg`, `na` none),
  and for food/essentials the store's `fssai_number`. Never hide MRP; show the selling price next to it.
- Food/essentials stores cannot open or list without a valid FSSAI licence (422 `fssai_required`).
- Items with `requires_rx` need an encrypted prescription upload at checkout; the order waits for the store
  pharmacist's approval before packing.

## 7. Orders, pickup and delivery
- Order statuses: `payment_pending, placed, accepted, packing, ready, started, picked_up, arriving, delivered,
  rated, settled, cancelled, returned_to_store, returning_to_sender, returned_to_sender`.
  `picked_up` is shown as **"Out for delivery"**.
- Packing: `POST /v1/partner/orders/{id}/ready` with `bag_qrs` (1–20 unique labels `^[A-Z0-9-]{6,40}$`) for
  delivered goods orders.
- Pilot pickup `POST /v1/pilot/jobs/{id}/pickup` must send every bag in `scanned_bag_qrs`; a partial or wrong
  scan is 422 `bag_scan_incomplete` with `details.expected/scanned/missing/unknown` counts.
- Pickup and drop must be within 100 m (settings `delivery.pickup_radius_m`, `delivery.handover_radius_m`) of the store / door. If GPS is wrong, ops issues a one-time
  `geofence_override_token` (`POST /v1/admin/orders/{id}/geofence-override`, 15 minutes) that the pilot sends.
- Every delivery needs the customer's 4-digit code, except `delivery_preference: LEAVE_AT_DOOR` (allowed only
  for prepaid orders below `delivery.otp_required_above_paise`, no Rx, not high-value), which needs
  `pod_photo_key` instead (422 `pod_photo_needed`).
- `GET /v1/pilot/cash` → `cod_blocked: true` means no cash-on-delivery jobs until the pilot deposits.
