# Partner app (shops and service professionals)

**Who uses it:** the people at a business on HyperLocall.

| Role | May do |
|---|---|
| Owner | Everything, including every money decision (UPI ID, refunds, top-ups, mandates, approvals) |
| Manager | Runs the shop: products, prices, offers, ads, store page, hours, staff, confirming payments. Never money decisions. The admin can switch any manager power off per store. |
| Staff | Counter sales (POS) and packing |
| Packer | Packing and stock counts only |
| Professional | Their own booked jobs (salon at home, electrician, AC repair…) |

The rules live in one place: `server/internal/perms/perms.go`. The app hides what a role may not do,
and the server refuses it anyway.

**Folder:** `mobile/apps/partner/lib/`. Screens in `screens/`, pages in `router.dart`, Hindi and
Marathi in `l10n/partner_texts.dart`, shared state (orders, store, today) in `state.dart`, small
widgets in `ui.dart`.

---

## 1. Joining HyperLocall

### Sign in
- **What:** the same Telegram sign-in as the customer app (number → code in the HyperLocall bot; the
  first time, **Open Telegram** and **Share my number**). One phone number is one person in all apps.
- **Screen:** kit `sign_in_screen.dart`; `screens/start.dart` (`PartnerSignIn`)
- **Server:** `/v1/auth/otp/*` → `server/internal/auth/`

### Register a business
- **What:** choose what the business does (grocery, pharmacy, salon, scrap dealer…), its names and
  legal form, then a checklist: store address on the map, KYC (PAN, GST if any), licences the
  services need (for example a drug licence for a pharmacy), bank/UPI ID, documents. Then **Submit**;
  the HyperLocall team reviews it in the console.
- **Example:** Suresh registers "Shree Kirana" as a proprietorship, pins the shop in Kothrud, uploads
  PAN, adds UPI ID `shreekirana@okhdfcbank` and submits. Next day the team approves it.
- **Screen:** `screens/onboarding.dart` (`JoinScreen`, `SetupScreen`)
- **Server:** `POST /v1/partner/register`, `/requirements`, `/kyc`, `/licences`, `/documents`,
  `/store/upi`, `/submit` → `server/internal/partners/service.go`, `licences.go`, `stores.go`;
  documents are sealed in `server/internal/vault/`

### Changing the UPI ID (owner only, with a code)
- **What:** the shop's UPI ID is where customers pay. Changing it needs a code sent to the owner's
  Telegram, so nobody can redirect the money quietly.
- **Screen:** `screens/onboarding.dart`, store settings
- **Server:** `POST /v1/partner/store/upi/code`, `PUT /v1/partner/store/upi` → `server/internal/partners/stores.go`

---

## 2. The four tabs

| Tab | What it shows | Screen |
|---|---|---|
| **Today** | Open/closed and busy switches, today's sales, orders waiting, low stock, missed searches ("people near you looked for…") | `screens/today.dart` (`TodayScreen`) |
| **Orders** | The order board: new, packing, ready, out for delivery, done | `screens/orders.dart` (`OrdersScreen`) |
| **Stock** | Products with stock levels; quick adjust; counter sale | `screens/stock.dart` (`StockScreen`, `SaleScreen`) |
| **More** | Every other tool (only the tools for the shop's services appear) | `screens/more.dart` (`MoreScreen`) |

- **Server:** `GET /v1/partner/today`, `/insights/missed` → `server/internal/partnerapp/today.go`;
  `POST /v1/partner/store/open`, `/store/busy` → `server/internal/partners/stores.go`

---

## 3. Handling an order (the main job)

### New order and payment check
- **What:** a new order arrives (push notification, Telegram message if push did not reach, live
  update in the app). The shop must accept it before the accept time runs out.
  - **Paid by UPI to the shop:** the order card shows the amount, **what the customer's UPI app
    said** (paid / failed / no answer) and the **reference (UTR) and transaction ID**. The owner or
    manager checks the bank app for that amount and reference, then slides **Amount received ·
    Accept order**. This marks the payment received *and* accepts the order in one go.
  - If the money is not in the bank: **Not received**. The customer is told and can pay again.
  - Staff see "Ask the owner or a manager to check the bank".
  - **Cash / UPI at the door / Zoho:** no bank check needed; just **Accept**.
- **Example:** Shree Kirana gets "₹312 paid by UPI, ref 412345678901". Suresh opens his bank app,
  sees ₹312 from Asha with that reference, slides to accept. Asha's app says "Shree Kirana confirmed
  your payment".
- **Screen:** `screens/orders.dart` (`OrderScreen`, the payment card is `_pendingPayment`)
- **Server:** `POST /v1/partner/payments/{id}/received` → `server/internal/payments/http.go`;
  `POST /v1/partner/payments/{id}/not-received` → `server/internal/payments/upiresult.go`;
  `POST /v1/partner/orders/{id}/accept` → `server/internal/orders/http.go`
- **Tokens:** accepting puts the order's fee on hold from the shop's tokens. Too few tokens: the
  accept is refused with "Top up tokens".

### Packing and handing over
- **What:** mark items out of stock, propose a substitute, enter the real weight (loose items), then
  **Packing** → **Ready**. The pilot shows a pickup code; the shop gives the order. If the customer
  refuses the order, it comes **back to the store** and the shop confirms.
- **Charges (both off unless the admin switches them on):**
  - **Door charge** (customer refused at the door), split by work: the pilot gets the delivery fee
    plus the trip back, the shop its part and HyperLocall its part (console settings). Paid in
    advance: the shop keeps it all from the refund, pays the pilot (Pilot dues), and HyperLocall's
    part is added to the shop's dues. Not paid: the customer pays the pilot directly, HyperLocall's
    part goes on their next bill, and the shop's part is dropped. No separate trip back then.
- **Free delivery** (Grow → HyperLocall deals): whoever turns it on pays the pilot. The shop's own
  "free delivery above ₹X" (owner's code) means the shop pays the rider the fee at pickup.
  HyperLocall's own (console setting "HyperLocall pays the delivery fee above") is paid to the rider
  from HyperLocall's money in the pilot payout. A HyperLocall coupon the shop pays for works in a
  shop only after its owner joins it (owner's code).
  - **Packing charge** (customer cancels after the shop accepted): only on orders paid in advance,
    kept by the shop from the refund. An unpaid order cancels free, so HyperLocall never collects it.
- **Example:** Tata salt is out; Suresh proposes Annapurna salt. Asha accepts in her app. He marks
  ready; Ravi arrives, the code matches, **Picked up**.
- **Screen:** `screens/orders.dart`, printing jobs in `screens/print_jobs.dart`
- **Server:** `/v1/partner/orders/{id}/lines/{line}/out-of-stock`, `/substitute`, `/weight`,
  `/packing`, `/ready`, `/picked-up`, `/reject`, `/back-at-store` → `server/internal/orders/http.go`,
  `server/internal/delivery/jobs.go`
- **Prescriptions:** pharmacy orders show the customer's prescription to approve or refuse →
  `server/internal/health/health.go`

### Returns and refunds
- **What:** the customer asks to return an item with photos; the shop inspects and accepts or refuses.
  Refunds are **paid by the shop directly** (UPI, cash, or a store voucher); the customer confirms
  receipt. HyperLocall gives back its commission on refunded items.
- **Screen:** `screens/returns.dart` (`ReturnsScreen`), refunds lane in `screens/money.dart`
- **Server:** `/v1/partner/returns/*` → `server/internal/orders/http.go`, `store_returns.go`;
  `/v1/partner/refunds/*` → `server/internal/storerefunds/`

---

## 4. Products and stock

| Function | What it does | Example | Screen | Server |
|---|---|---|---|---|
| Products | Every offer; edit price, MRP, limits | Change Fortune oil from ₹165 to ₹159 | `screens/products.dart` (`ProductsScreen`) | `PATCH /v1/partner/offers/{id}` → `server/internal/catalog/products.go` |
| Add product | By barcode from the shared catalogue, or new with photos and details (HyperLocall checks new ones) | Scan a Parle-G pack, set price ₹10 | `screens/products.dart` (`ProductNewScreen`) | `/v1/partner/catalog/lookup`, `/products`, `/offers`, `/catalog/spec-fields` → `catalog/products.go`, `specfields.go` |
| Import | Paste a sheet; every row is checked before saving | 300 items from Excel | `screens/stock_tools.dart` (`ImportScreen`) | `POST /v1/partner/catalog/import` → `catalog/import.go` |
| Stock | Adjust, see batches and expiry | +24 milk packets | `screens/stock.dart` | `/v1/partner/stock/*` → `server/internal/inventory/http.go` |
| Stock check | Item by item: still have it? | Morning check of 20 slow items | `screens/stock_tools.dart` (`StockCheckScreen`) | `POST /v1/partner/stock/confirm` → `partnerapp/partnerapp.go` |
| Stock count | Count the shelf, close to correct stock | Monthly count | `screens/business.dart` (`StockCountScreen`) | `/v1/partner/stock-counts/*` → `inventory/http.go` |
| Purchase orders | Orders to suppliers (from suggestions), goods received | Reorder 10 cartons from the distributor | `screens/business.dart` (`PurchaseOrdersScreen`) | `/v1/partner/purchase-orders`, `/goods-received`, `/suggested-po` → `inventory/http.go`, `aiops/` |
| Counter sale (POS) | Sell at the counter, choose how the customer paid | Walk-in buys soap, pays cash | `screens/stock.dart` (`SaleScreen`) | `/v1/partner/pos/*` → `inventory/pos.go` |
| Smart lists and tags | Group products (#monsoon) | Tag umbrellas #monsoon | `screens/stock_tools.dart` (`ListsScreen`) | `/v1/partner/lists`, `/tags` → `server/internal/lists/`, `merch/tags.go` |
| Subscriptions picklist | What to pack for tomorrow's morning deliveries | 40 milk, 12 bread | `screens/stock_tools.dart` (`PicklistScreen`) | `GET /v1/partner/subscriptions/picklist` → `server/internal/subscriptions/` |

---

## 5. Money

| Function | What it does | Example | Screen | Server |
|---|---|---|---|---|
| Tokens | Buy prepaid tokens (paid to the platform UPI ID); see balance and holds | Top up ₹1,000 | `screens/money.dart` (`MoneyScreen`) | `GET /v1/partner/credits`, `POST /v1/partner/credits/topup` → `server/internal/payments/http.go`, `tokens/` |
| Auto-pay mandate | **Not available yet:** hidden until the bank's AutoPay is connected (the server refuses it). Shops keep prepaid tokens topped up | (comes later with the owner's bank) | `screens/money.dart` (`AutoPayCard`) | `/v1/partner/mandate*` → `server/internal/settle/due.go` (`autoPayAvailable`) |
| Cash | Cash the pilot collected for the shop; confirm or dispute the deposit | Ravi hands ₹540 at evening | `screens/money.dart` | `/v1/partner/cash-deposits*` → `server/internal/delivery/cash.go` |
| Refunds owed | Refunds to pay customers | ₹120 by UPI to Asha | `screens/money.dart` | `/v1/partner/refunds*` → `server/internal/storerefunds/` |
| Pilot dues | Money owed to pilots (free-delivery fee, trip back with refused goods, door charge kept from a refund) | ₹25 to Ravi for free delivery | `screens/money.dart` | `GET /v1/partner/pilot-dues` → `server/internal/pilotdues/` |
| Invoices | HyperLocall's commission invoices (GST) | November commission invoice PDF | `screens/money.dart` | `/v1/partner/invoices*` → `server/internal/settle/tax.go` |
| Charges | The shop's own commission and fees (read-only; set by the team) | 3% commission, ₹5 per order | `screens/charges.dart` (`ChargesScreen`) | `GET /v1/partner/terms` → `server/internal/pricecfg/terms.go` |

---

## 6. Running the business

| Function | What it does | Screen | Server |
|---|---|---|---|
| Store settings | Hours, holidays, delivery radius, order limits, pickup at counter | `screens/business.dart` (`StoreSettingsScreen`) | `PATCH /v1/partner/store`, `/holidays` → `partners/stores.go` |
| Staff | Add people, roles, shifts | `screens/business.dart` (`StaffScreen`) | `/v1/partner/staff*` → `partners/staff.go` |
| Licences | Each licence, state and expiry, renew | `screens/business.dart` (`LicencesScreen`) | `/v1/partner/licences` → `partners/licences.go` |
| Several stores | Switch between outlets | `screens/more.dart` | `POST /v1/partner/switch` → `partners/service.go` |
| Owner approvals | Big actions need the owner's Telegram code | `screens/consent.dart` (`ConsentsScreen`) | `/v1/partner/consents*` → `partners/consent.go` |
| Store page | Design the shop's own page in the Studio; send for approval | `screens/store_page.dart` | `/v1/partner/studio/docs*` → `server/internal/studio/` |

## 7. Growing sales

| Function | What it does | Screen | Server |
|---|---|---|---|
| Grow hub | Weekly report, missed searches, what to do next | `screens/grow.dart` (`GrowScreen`) | `/v1/partner/reports/weekly`, `/insights/missed` → `partnerapp/` |
| Promotions | The shop's own offers (10% off, buy 2 get 1) | `screens/products.dart` (`PromotionsScreen`) | `/v1/partner/offers/promotions*` → `server/internal/promo/` |
| Deals | Join HyperLocall or brand deals | `screens/grow.dart` (`DealsScreen`) | `/v1/partner/promotions/{id}/opt-in` → `promo/` |
| Festival campaigns | Pick items and festival prices for Diwali, see results | `screens/grow.dart` (`CampaignsScreen`, `CampaignScreen`) | `/v1/partner/campaigns*` → `partnerapp/`, `merch/` |
| Ads | Sponsored places in lists and search, paid per click | `screens/grow.dart` (`AdsScreen`) | `/v1/partner/ads/*` → `server/internal/ads/` |

## 8. Services other than shops

| Business | What it does | Screen | Server |
|---|---|---|---|
| Professionals (Pro mode) | Job menu with fixed prices, bookings (accept, start with the customer's code, extras, complete with photos), guarantee claims | `screens/pro.dart` (`BookingsScreen`, `BookingScreen`, `ServiceMenuScreen`, `ClaimsScreen`) | `/v1/partner/bookings*`, `/service-items`, `/claims` → `server/internal/bookings/work.go` |
| Scrap dealers | Rate card, pickups: accept, start, weigh (bill to the customer), mark paid | `screens/scrap.dart` | `/v1/partner/scrap/*` → `server/internal/logistics/scrap.go` |
| Print shops | Print jobs with the customer's files | `screens/print_jobs.dart` | `/v1/partner/orders/{id}/print-jobs`, `/print-files/{id}` → `server/internal/printing/` |

---

## Changing the partner app: quick pointers

- A text: the screen file plus `l10n/partner_texts.dart` (English, Hindi, Marathi together).
- Who may see a button: `canManage(...)` and similar helpers in `state.dart`/`ui.dart`; the server
  rule is in `server/internal/perms/perms.go` (change both).
- The More tab's tiles: `screens/more.dart`.
- Full steps: [editing-and-updating.md](editing-and-updating.md).
