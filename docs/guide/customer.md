# Customer app

**Who uses it:** anyone who buys from local shops, books a service, sends a parcel, sells scrap or
prints files.
**Folder:** `mobile/apps/customer/lib/`. Screens are in `screens/`, the page list is `router.dart`,
the Hindi and Marathi words are in `l10n/customer_texts.dart`, and shared app state (basket, wishlist)
is in `state.dart`.

Each function below lists what it does, an example, the screen file (frontend) and the server
routes and files (backend). Route names are short: `GET /v1/me` means the app asks the server for
`https://api.<domain>/v1/me`. The full list is in [api-routes.md](api-routes.md).

---

## 1. Opening the app and signing in

### Splash and welcome
- **What:** shows the HyperLocall brand while the app starts, then three welcome pages (local shops,
  honest delivery, live tracking) the first time. The splash design comes from the Studio.
- **Example:** Asha installs the app; she sees the splash, swipes the three pages, taps **Get started**.
- **Screen:** `screens/start.dart` (`SplashScreen`, `OnboardingScreen`)
- **Server:** `GET /v1/experience` (is this place served, which Studio pages to open) →
  `server/internal/experience/`

### Sign in with a Telegram code
- **What:** the customer types a mobile number and gets a 6-digit code **in Telegram** from the
  HyperLocall bot. No SMS is ever sent.
  - First time on a number: the app shows **Open Telegram**. The bot opens; the person taps **Share
    my number** once. If the shared number matches, the bot sends the code at once.
  - After that, codes go straight to Telegram.
  - When the owner switches WhatsApp on, codes may come on WhatsApp and the app offers "Get it on
    Telegram instead".
- **Example:** Asha types 98220 12345, taps **Get code**, taps **Open Telegram**, taps **Share my
  number** in the bot, gets "Your HyperLocall code is 482913", types it, and is in.
- **Screen:** shared kit `mobile/packages/kit/lib/src/app/sign_in_screen.dart`; the customer's next
  step is `screens/start.dart` (`CustomerSignIn`)
- **Server:** `POST /v1/auth/otp/send`, `POST /v1/auth/otp/verify` → `server/internal/auth/otp.go`,
  `service.go`; the bot is `server/internal/telegram/telegram.go`

### Choose the delivery place
- **What:** use current location, a saved address, or (when address search is on) search an area.
  Then drag the map so the pin sits on the door. The pin's exact point is saved; the person types
  house, street and landmark.
  - With our own maps only (no Google/Ola key), search is hidden and a note says "Use your location
    or a saved address". Address words are typed by the customer.
- **Example:** Asha taps **Use my location**, moves the pin onto her building gate, types "Flat 4B,
  Sai Heights, near Kothrud depot".
- **Screen:** `screens/start.dart` (`LocationScreen`)
- **Server:** `GET /v1/geo/reverse`, `GET /v1/geo/search`, `GET /v1/geo/place/{id}`,
  `POST /v1/me/addresses` → `server/internal/maps/http.go`, `server/internal/users/addresses.go`

---

## 2. The five tabs

| Tab | What it shows | Screen file |
|---|---|---|
| **Home** | The Studio home page for the area: banners, shelves, services, deals | `screens/home.dart` (`HomeScreen`) |
| **Categories** | Every service and its aisles (Grocery → Atta, Rice, Dal…) | `screens/browse.dart` (`ExploreScreen`) |
| **Chat** | One chat per order on its way (shop and rider; numbers are never shown) and help tickets | `screens/tabs.dart` (`ChatTabScreen`) |
| **Offers** | Coupons to apply, the Studio offers banner, "Deals under ₹99", live deals nearby | `screens/tabs.dart` (`OffersTabScreen`) |
| **Cart** | The basket, grouped by shop (each shop is its own order) | `screens/basket.dart` (`BasketScreen`) |

- **Server:** Home and Categories pages come from `GET /v1/screens/{slug}` (Studio, `server/internal/studio/`);
  coupons from `GET /v1/coupons` (`server/internal/promo/`); deals from `GET /v1/offers/zone` (`server/internal/merch/zone.go`);
  chats from `GET /v1/orders/{id}/chat` and `/v1/support/tickets` (`server/internal/support/support.go`).
- **Example:** On Home, Asha taps the "Monsoon essentials" banner, which opens a #monsoon list.

---

## 3. Finding things

| Function | What it does | Example | Screen | Server |
|---|---|---|---|---|
| Search | Products near the place, with suggestions | "basmati" shows rice from 4 nearby shops | `screens/browse.dart` (`SearchScreen`) | `GET /v1/search`, `/v1/search/suggest` → `server/internal/catalog/`, `extras/` |
| Barcode | Scan a pack to find it | Scan a Maggi pack → its product page | `screens/browse.dart` | `GET /v1/barcodes/{code}` → `server/internal/extras/` |
| Category | Aisles on the left, sort chips, products, a sponsored row | Grocery → Rice, sorted by price | `screens/browse.dart` (`CategoryScreen`) | `GET /v1/categories/{id}/products`, `/sorts` → `server/internal/listing/`, `catalog/` |
| Store | One shop: header, legal seller, licences, its own Studio page, products | Shree Kirana's page with "Today's fresh" | `screens/browse.dart` (`StoreScreen`) | `GET /v1/stores/{id}`, `/products` → `server/internal/catalog/` |
| Product | Photos, details, price at each nearby shop, add to cart | Fortune oil 1 L at 2 shops | `screens/product.dart` (`ProductScreen`) | `GET /v1/products/{id}` → `server/internal/catalog/` |
| Lists and tags | "See all" grids, #tag pages (#diwali), campaign pages | #diwali shows sweets and diyas | `screens/home.dart` (`ListScreen`, `CampaignScreen`, `ServiceScreen`), `screens/help.dart` (`TagScreen`) | `GET /v1/tags/{slug}`, `/v1/screens/...` → `server/internal/merch/`, `studio/` |
| Wishlist | Saved products | Heart a pressure cooker to buy later | `screens/wishlist.dart` | `GET/PUT/DELETE /v1/me/wishlist` → `server/internal/catalog/wishlist.go` |
| Price and stock alerts | Tell me when back or cheaper | "Tell me when Amul ghee is back" | `screens/help.dart` (`AlertsScreen`) | `/v1/me/alerts` → `server/internal/extras/alerts.go` |
| Order again | Things bought before, one tap to add | Re-add last week's milk and bread | `screens/order_again.dart` | `GET /v1/orders` → `server/internal/orders/http.go` |

---

## 4. Checkout and paying

### Checkout
- **What:** one shop's basket becomes one order. The server prices everything (items, delivery fee
  by **road distance from our own OSRM**, platform fee, small-cart fee, GST, coupon, tip). The app
  only shows the server's bill and sends the total it showed; if the price changed meanwhile, the
  server says so and the app shows the new bill.
  - The bill has two parts: **to the shop** (goods and shop fees) and **to the rider at the door**
    (delivery fee and tip, paid straight to the rider).
  - **Payment is preselected:** UPI to the shop comes first when the shop accepts it. Other choices
    the server offers: Pay online (Zoho, when switched on), UPI at the door, cash.
- **Example:** Asha's basket at Shree Kirana: ₹312 to the shop, ₹25 to the rider. "UPI to the shop"
  is already ticked. She taps **Place order**.
- **Screen:** `screens/checkout.dart` (`CheckoutScreen`). The order of payment choices is the list
  `appPaymentMethods` at the top of the file. Names and icons of methods are in `ui/common.dart`.
- **Server:** `POST /v1/cart/quote` (price only), `POST /v1/orders` (place, with an Idempotency-Key)
  → `server/internal/orders/quote.go`, `place.go`, `roads.go` (road distance); bill maths in
  `server/internal/pricing/engine.go`

### Pay by UPI to the shop (the default)
- **What:**
  1. The app opens the customer's UPI app with the shop's UPI ID and the exact amount.
  2. When the UPI app closes, Android hands its answer back: **success or failure, the transaction ID
     and the bank reference (UTR)**. The app sends that to the server by itself. **The customer types
     nothing.**
  3. The shop sees the answer and the reference, checks its bank app, and taps **Amount received ·
     Accept order**. Only then is the order paid. The phone's "success" is never trusted alone.
  - **Failure:** "Payment failed" with **Pay again** or another method.
  - **No answer** (back button, an app that returns nothing, iPhone): "The shop will check your
    payment", nothing to type.
  - **Shop says not received:** the customer is told and can pay again.
- **Example:** Asha's UPI app says "Paid ₹312". The app shows "Waiting for Shree Kirana to confirm".
  A minute later: "Shree Kirana confirmed your payment. Your order is being packed."
- **Screen:** `screens/checkout.dart` (`PaymentScreen`); the bridge to the UPI app is
  `upi_pay.dart`, and the Android side is
  `android/app/src/main/kotlin/com/hyperlocall/hl_customer/MainActivity.kt` (channel `hl/upi`).
- **Server:** `POST /v1/orders/{id}/pay` (the UPI link) → `server/internal/payments/http.go`;
  `POST /v1/orders/{id}/pay/upi-result` (the UPI app's answer) → `server/internal/payments/upiresult.go`
- **Good to know:** some UPI apps return no answer when paying a **personal** UPI ID. Shops should use
  a **business/merchant UPI ID**; the shop can still confirm from its bank app either way.

### Pay online (Zoho Payments)
- **What:** opens a HyperLocall payment page with Zoho's checkout (UPI, cards, net banking). Zoho
  confirms the payment to the server; the shop does not need to check anything. Shown only when the
  team switches Zoho on in **Connections** (sandbox first).
- **Example:** Rahul picks **Pay online**, pays by card on the Zoho page, and the order goes to the
  shop straight away.
- **Screen:** `screens/checkout.dart` (gateway branch of `PaymentScreen`); the page itself is served
  by the server.
- **Server:** `GET /v1/pay/zoho/{ref}` (the page), `POST /v1/pay/zoho/{ref}/done`,
  `POST /v1/webhooks/zoho` → `server/internal/payments/zohopay.go`, `zoho.go`

### UPI or cash at the door
- **What:** pay the shop's part when the order arrives. The rider confirms it and the shop confirms
  the cash. Not offered while the customer owes a rider money from before.
- **Server:** `server/internal/orders/doorstep.go`, `server/internal/payments/`

---

## 5. After ordering

| Function | What it does | Example | Screen | Server |
|---|---|---|---|---|
| Orders list | Every order with its state | "Delivered · Shree Kirana · ₹312" | `screens/orders.dart` (`OrdersScreen`) | `GET /v1/orders` → `server/internal/orders/http.go` |
| Order detail | Items, bill, invoice, aftercare (return, exchange, review, cancel) | Asha downloads the GST invoice | `screens/orders.dart` (`OrderDetailScreen`) | `GET /v1/orders/{id}`, `/v1/invoices/{id}/pdf` → `orders/http.go`, `settle/invoices.go` |
| Live tracking | Rider on the map, the delivery code, call or chat (numbers hidden) | "Ravi is 4 minutes away" | `screens/tracking.dart` (`TrackingScreen`) | `GET /v1/orders/{id}/track`, live WebSocket → `server/internal/delivery/track.go`, `realtime/` |
| Share a trip | Send a live link to family | Asha shares the trip with her mother | `screens/tracking.dart`, `screens/help.dart` (`SharedTripScreen`) | `POST /v1/share` → `server/internal/extras/share.go` |
| Substitutions | The shop proposes a swap; accept or refuse | "Tata salt is out; Annapurna instead?" | `screens/orders.dart` | `POST /v1/orders/{id}/substitutions/{sid}` → `orders/http.go` |
| Add items | Add to an order before packing | Add a bread packet | `screens/orders.dart` | `POST /v1/orders/{id}/items` → `orders/additems.go` |
| Cancel | Cancel with the stage charge shown first | Cancel before packing: free | `screens/orders.dart` | `GET/POST /v1/orders/{id}/cancel` → `orders/http.go`, `lifecycle.go` |
| Return or exchange | Return an item with photos, or swap a size | Shoes in size 8 instead of 7 | `screens/orders.dart` | `POST /v1/orders/{id}/returns`, `/exchange` → `orders/http.go`, `exchange.go` |
| Refunds | Refunds the shop owes (paid by the shop directly), vouchers | "₹120 refund from Shree Kirana: confirm received" | `screens/refunds.dart` | `/v1/me/refunds`, `/v1/me/vouchers` → `server/internal/storerefunds/` |
| Rider dues | Money still owed to a rider (with the rider's UPI ID) | ₹30 for a cancelled ride | `screens/help.dart` (`RiderDuesScreen`) | `GET /v1/me/pilot-dues` → `server/internal/pilotdues/` |
| Review | Rate the order | 5 stars for Shree Kirana | `screens/orders.dart` | `POST /v1/orders/{id}/reviews` → `orders/http.go` |

---

## 6. Other services

| Service | What it does | Example | Screen | Server |
|---|---|---|---|---|
| Home services (bookings) | Fixed-price jobs from local professionals with slots, a start code and a guarantee | AC service on Sunday 10 am, ₹499 | `screens/bookings.dart` (`BookingFlowScreen`, `BookingPassScreen`) | `/v1/bookings/*` → `server/internal/bookings/` |
| Parcels and transport | A pilot carries the customer's own goods, up to 3 stops, on a chosen vehicle | Send a tiffin to the office | `screens/logistics.dart` (`ParcelScreen`) | `/v1/parcels/*` → `server/internal/logistics/logistics.go` |
| Scrap pickup | Book a dealer; weighed bill to approve; confirm the money arrived | 12 kg newspaper at the dealer's rate | `screens/logistics.dart` (`ScrapScreen`, `ScrapPickupScreen`) | `/v1/scrap/*` → `server/internal/logistics/scrap.go` |
| Printing | Upload a PDF or photo, choose copies and paper, the print shop prints | 20 pages, A4, black and white | `screens/printing.dart` (`PrintScreen`) | `/v1/printing/*` → `server/internal/printing/` |
| Directory | Shops of a kind nearby with Call and WhatsApp buttons | Find a tailor nearby | `screens/directory.dart` (`DirectoryScreen`) | `GET /v1/directory/{key}` → `server/internal/services/` |
| Community | Book a coordinator for a drive or society event, order supplies | Blood donation camp supplies | `screens/directory.dart` (`CommunityScreen`) | bookings and orders routes |
| Society cart | Neighbours add to one cart that closes at a set time | Building orders vegetables together | `screens/help.dart` (`SocietyScreen`) | `/v1/society-carts/*` → `server/internal/orders/society.go` |
| Subscriptions | Morning milk, bread, eggs on chosen days; pause, vacation | 1 L milk every day at 7 am | `screens/account.dart` (`SubscriptionsScreen`) | `/v1/subscriptions/*` → `server/internal/subscriptions/` |
| Prescriptions | Upload for medicines; see who opened it; erase | Upload a doctor's slip for the pharmacy | `screens/health.dart` (`PrescriptionsScreen`) | `/v1/me/prescriptions/*` → `server/internal/health/` (kept apart, own key) |

---

## 7. Account and safety

| Function | What it does | Screen | Server |
|---|---|---|---|
| Profile | Name, language, photo | `screens/account.dart` (`AccountScreen`) | `GET/PATCH /v1/me` → `server/internal/users/users.go` |
| Addresses | Saved places; delete with one tap | `screens/account.dart` (`AddressesScreen`) | `/v1/me/addresses` → `users/addresses.go` |
| HL Coins | Reward points earned after the return window (not money) | `screens/account.dart` (`CoinsScreen`) | `GET /v1/me/coins` → `server/internal/coins/` |
| Notifications | The in-app inbox | `screens/account.dart` (`NotificationsScreen`) | `/v1/notifications` → `server/internal/notify/notify.go` |
| Privacy | Consents, download my data, delete my account (a Telegram code confirms) | `screens/account.dart` (`PrivacyScreen`) | `/v1/me/consents`, `/v1/me/export`, `/v1/me/delete` → `users/users.go` |
| Signed-in phones | See and sign out devices | `screens/help.dart` (`DevicesScreen`) | `/v1/sessions` → `server/internal/auth/` |
| Safety and SOS | Two people told when SOS is pressed during a trip | `screens/help.dart` (`SafetyScreen`) | `/v1/me/safety-contacts`, `POST /v1/sos` → `server/internal/delivery/sos.go` |
| Help and support | Call or write, raise an issue about an order, chat with support | `screens/help.dart` (`SupportScreen`, `TicketScreen`) | `/v1/support/*` → `server/internal/support/` |
| Refer and earn | Share a code, enter a friend's | `screens/help.dart` (`ReferScreen`) | `/v1/me/referral` → `server/internal/extras/referral.go` |
| Waitlist | "Tell me when you come to my area" | `screens/help.dart` | `POST /v1/waitlist` → `server/internal/extras/` |

Example: Asha's phone is stolen. On her new phone she signs in (code by Telegram), opens **Signed-in
phones** and taps **Sign out everywhere**.

---

## Changing the customer app: quick pointers

- A word on a screen: find it in the screen file, and change the same English line in
  `l10n/customer_texts.dart` with its Hindi and Marathi.
- Which payment comes first: `appPaymentMethods` in `screens/checkout.dart`.
- Colours, buttons and cards: `mobile/packages/kit/lib/src/theme/` and `widgets/` (follow `CLAUDE.md`:
  new palette only).
- Home, banners, shelves: no code; use the **Studio** ([studio.md](studio.md)).
- Full steps: [editing-and-updating.md](editing-and-updating.md).
