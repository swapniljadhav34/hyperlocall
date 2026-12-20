# Every server route

Generated from `contracts/openapi.yaml` by `python docs/guide/tools/routes_md.py`. Do not edit by
hand: change the Go code, run `cd server && go run ./cmd/contracts`, then this script.

Each row: the method and address, the Go package (folder `server/internal/<package>/`) and handler
function, and what it does. Money is always in paise (100 paise = ₹1).

Total: 584 routes.

## Customer app (signed-in customer) (112)

| Route | Package · handler | What it does |
|---|---|---|
| `POST /v1/bookings` | bookings · `book` | Makes a booking (Idempotency-Key required). |
| `GET /v1/bookings/providers` | bookings · `providers` | Lists businesses offering a service at one of the customer's addresses, with their job menus and the seller's name (?... |
| `GET /v1/bookings/providers/{id}/professionals` | bookings · `professionals` | Lists who may do jobs at a business, for the optional "choose a professional": first name, jobs completed and rating ... |
| `POST /v1/bookings/quote` | bookings · `quote` | Prices a booking without saving anything. |
| `GET /v1/bookings/slots` | bookings · `slots` | Lists the start times a business can take a job of duration_minutes on a day (?store_id=&date=YYYY-MM-DD&duration_min... |
| `GET /v1/bookings/{id}` | bookings · `detail` | Shows one of the customer's bookings: lines (extras waiting for an answer), the professional's first name, photos, th... |
| `POST /v1/bookings/{id}/claims` | bookings · `openClaim` | The customer reporting a problem within the guarantee. |
| `POST /v1/bookings/{id}/extras/{line}` | bookings · `decideExtra` | The customer's answer to an extra the professional proposed. |
| `GET /v1/bookings/{id}/photo` | bookings · `jobPhoto` | (?photo_id=) lets the customer see a before or after photo the professional took on their booking (private files, rea... |
| `POST /v1/claims/{id}/escalate` | bookings · `escalateClaim` | The customer taking a claim the business rejected (or did not fix) to support. |
| `GET /v1/me/wishlist` | catalog · `wishlist` | Lists the saved products visible at ?lat=&lng=, newest first. |
| `DELETE /v1/me/wishlist/{product_id}` | catalog · `wishlistRemove` | Takes a product off the list (idempotent). |
| `PUT /v1/me/wishlist/{product_id}` | catalog · `wishlistAdd` | Saves a product (idempotent). |
| `GET /v1/me/coins` | coins · `mine` | Returns the caller's balance, coins expiring in 30 days, and recent history. |
| `POST /v1/calls` | delivery · `startCall` | Rings another person on a live order. |
| `GET /v1/calls/{id}/ice` | delivery · `callICE` | Gives a person in the call fresh TURN credentials (the callee asks after accepting). |
| `POST /v1/calls/{id}/signal` | delivery · `signalCall` | Relays one signalling message to the other person in the call. |
| `GET /v1/me/safety-contacts` | delivery · `safetyContacts` | Returns the caller's SOS contacts. |
| `PUT /v1/me/safety-contacts` | delivery · `setSafetyContacts` | Replaces the caller's SOS contacts. |
| `GET /v1/orders/{id}/track` | delivery · `track` | The customer's live view of an order: status, who is coming (first name, vehicle, pro badge), the seal number for hig... |
| `POST /v1/sos` | delivery · `raiseSOS_2` | Records a call for help from a pilot (or a customer or partner during an order) and alerts the ops team at once with ... |
| `GET /v1/me/alerts` | extras · `listAlerts` |  |
| `DELETE /v1/me/alerts/{product_id}` | extras · `deleteAlert` |  |
| `PUT /v1/me/alerts/{product_id}` | extras · `setAlert` | the zone is the point's (else the default address's); a pr... |
| `GET /v1/me/referral` | extras · `myReferral` | the caller's code (made on first ask) and counts. |
| `POST /v1/me/referral/claim` | extras · `claimReferral` | {code, device}. |
| `POST /v1/share` | extras · `createShare` | {kind, id}: the owner of a live parcel or order gets a link. |
| `DELETE /v1/share/{token}` | extras · `revokeShare` |  |
| `GET /v1/me/prescriptions` | health · `list` | Returns the customer's prescriptions (erased ones show only that they were erased). |
| `POST /v1/me/prescriptions` | health · `upload` | Stores a prescription (multipart "file"; optional form field "patient_label"). |
| `DELETE /v1/me/prescriptions/{id}` | health · `erase` | Wipes a prescription's file at the customer's request. |
| `GET /v1/me/prescriptions/{id}/access-log` | health · `accessLog` | Shows the customer who opened their prescription, when and why (DPDP transparency). |
| `GET /v1/me/prescriptions/{id}/file` | health · `ownFile` | Lets the customer open their own prescription (recorded like any other read). |
| `POST /v1/parcels` | logistics · `book` | Books a parcel (Idempotency-Key required). |
| `GET /v1/parcels/options` | logistics · `options` | Lists the vehicles, stops and helpers for parcel or transport at a saved address (?service=parcel\|transport&address_i... |
| `POST /v1/parcels/quote` | logistics · `quote` | Prices a parcel without saving anything. |
| `GET /v1/parcels/{id}` | logistics · `parcelDetail` | The sender's view of one of their parcels, with the codes still needed. |
| `GET /v1/scrap/dealers` | logistics · `scrapDealers` | Lists dealers that collect at one of the customer's addresses, with their rate cards and the seller's name (?address_... |
| `POST /v1/scrap/estimate` | logistics · `estimateScrap` | "you may get ₹A–₹B" for a dealer, materials and weight band before booking. |
| `POST /v1/scrap/pickups` | logistics · `bookScrap` | Books a scrap pickup (Idempotency-Key required). |
| `GET /v1/scrap/pickups/{id}` | logistics · `scrapDetail` | Shows one of the customer's pickups (the start code until the job starts). |
| `POST /v1/scrap/pickups/{id}/approve` | logistics · `approveScrap` | The customer accepting the weighed bill. |
| `POST /v1/scrap/pickups/{id}/dispute` | logistics · `disputeScrap` | The customer saying the dealer's money did not arrive. |
| `GET /v1/scrap/pickups/{id}/photos/{photo}` | logistics · `customerScrapPhoto` | Lets the customer see a photo on their pickup: the dealer's scale photos (to check the weighing) and their own. |
| `POST /v1/scrap/pickups/{id}/received` | logistics · `scrapReceived` | The customer confirming the dealer's money arrived: the pickup is complete and the dealer owes the platform its commi... |
| `GET /v1/geo/place/{id}` | maps · `place` | Resolves a suggestion into an address with coordinates. |
| `GET /v1/geo/reverse` | maps · `reverse` | "what address is at this pin?". |
| `GET /v1/geo/search` | maps · `search` | Returns address suggestions for typed text, near a point when one is sent (?q=&lat=&lng=&session=). |
| `GET /v1/media` | media · `list` | ready public files to pick from, newest first. |
| `POST /v1/media` | media · `upload` | Stores one file. |
| `GET /v1/media/{id}` | media · `describe` | public files for anyone signed in, private ones for their owner (and support). |
| `GET /v1/media/{id}/file` | media · `privateFile` | Sends a private file (with checks); a public one is redirected to the CDN. |
| `GET /v1/me/audiences` | merch · `myAudiences` | which promo audiences the signed-in customer is in ("all", then "new" or "returning", "lapsed",... |
| `POST /v1/devices` | notify · `addDevice` | Registers a phone for push. |
| `POST /v1/devices/remove` | notify · `removeDevice` | Stops push to a phone (sign-out). |
| `GET /v1/notifications` | notify · `inbox` | Lists the caller's notes in this app, newest first (?before=<id> for older ones). |
| `POST /v1/notifications/read` | notify · `markRead` | Marks notes read. |
| `POST /v1/cart/quote` | orders · `quote` | Prices a basket for one store without saving anything. |
| `GET /v1/orders` | orders · `myOrders` | Lists the caller's orders, newest first. |
| `POST /v1/orders` | orders · `place` | Creates an order. |
| `GET /v1/orders/{id}` | orders · `myOrder` | Returns one of the caller's orders (another person's order is "not found"). |
| `GET /v1/orders/{id}/cancel` | orders · `cancelPreview` | Shows exactly what cancelling now would cost, before the customer confirms. |
| `POST /v1/orders/{id}/cancel` | orders · `cancel` | Cancels the caller's order on the terms shown in the preview. |
| `POST /v1/orders/{id}/exchange` | orders · `exchange` | The customer's size exchange (Idempotency-Key required). |
| `POST /v1/orders/{id}/items` | orders · `addItems` | {items:[{offer_id, qty}]}. |
| `POST /v1/orders/{id}/returns` | orders · `requestReturn` | Opens a return. |
| `POST /v1/orders/{id}/reviews` | orders · `review` | Rates the store or the pilot. |
| `POST /v1/orders/{id}/substitutions/{sid}` | orders · `answerSubstitution` | Accepts or rejects a proposed substitution. |
| `POST /v1/orders/{id}/pay` | payments · `intent` | Creates (or returns) the payment for one of the caller's orders: a fixed-amount UPI link to the store's UPI ID, or a ... |
| `POST /v1/orders/{id}/pay/razorpay` | payments · `razorpayReturn` | Razorpay Checkout's answer, passed on by the app; its signature is checked. |
| `POST /v1/orders/{id}/pay/upi-result` | payments · `upiResult` | Records the UPI app's answer for the customer's waiting UPI payment and tells the store to check its bank app. |
| `POST /v1/orders/{id}/pay/utr` | payments · `claimUTR` | Records the UPI transaction number the customer sees in their app after paying the store's (or the platform's) UPI ID. |
| `PUT /v1/orders/{id}/refund-upi` | payments · `refundVPA` | Records the UPI ID a refund should go to when it cannot go back to the source. |
| `GET /v1/me/pilot-dues` | pilotdues · `customerList` | Lists what the calling customer owes pilots, with each pilot's UPI ID to pay. |
| `POST /v1/printing/files` | printing · `upload` | Takes one file (multipart field "file"). |
| `GET /v1/printing/files/{id}` | printing · `customerFile` | Sends the customer their own file back (for a preview). |
| `POST /v1/printing/jobs` | printing · `createJob` | Checks the files and options and records the job with its billable pages. |
| `GET /v1/printing/jobs/{id}` | printing · `customerJob` | Shows the customer one of their jobs. |
| `GET /v1/invoices/{id}/pdf` | settle · `invoicePDF` | Returns one of the caller's invoices as a simple PDF. |
| `GET /v1/orders/{id}/invoices` | settle · `listInvoices` | Returns the invoices of one of the caller's orders. |
| `PUT /v1/me/personalise` | signals · `setPersonalise` | {on}. |
| `GET /v1/me/refunds` | storerefunds · `customerList` | Lists the caller's refunds (with the cash code while one is owed). |
| `POST /v1/me/refunds/{id}/confirm` | storerefunds · `customerConfirm` | Confirms a UPI refund arrived. |
| `POST /v1/me/refunds/{id}/dispute` | storerefunds · `customerDispute` | Says a UPI refund did not arrive. |
| `POST /v1/me/refunds/{id}/offer` | storerefunds · `customerAnswer` | Accepts or declines a store's offer. |
| `GET /v1/me/refunds/{id}/proof` | storerefunds · `customerProof` | Sends the store's proof photo of a UPI refund to the customer it was paid to. |
| `GET /v1/me/vouchers` | storerefunds · `vouchers` | Lists the caller's store vouchers. |
| `POST /v1/subscription-vacations` | subscriptions · `addVacation` | Stops all of the customer's subscriptions for some days. |
| `DELETE /v1/subscription-vacations/{id}` | subscriptions · `removeVacation` | Ends a vacation early. |
| `GET /v1/subscriptions` | subscriptions · `list` | Shows the customer's subscriptions and vacations. |
| `POST /v1/subscriptions` | subscriptions · `create` | Subscribes the customer to an item the store offers on subscription. |
| `PATCH /v1/subscriptions/{id}` | subscriptions · `changeQty` | Changes how many come each time, from the first day the cut-off allows. |
| `GET /v1/subscriptions/{id}/runs` | subscriptions · `runs` | Lists a subscription's recent days: the order made, or why it was skipped. |
| `POST /v1/subscriptions/{id}/{action}` | subscriptions · `change` | Pauses, resumes or cancels a subscription (POST .../pause\|resume\|cancel). |
| `GET /v1/orders/{id}/chat` | support · `chatList` | Shows an order's chat to its people (also after the order ended, to read). |
| `POST /v1/orders/{id}/chat` | support · `chatSend` | Sends a chat message on a live order (phone numbers are hidden). |
| `GET /v1/support/tickets` | support · `myTickets` | Lists the caller's tickets in this app. |
| `POST /v1/support/tickets` | support · `openTicket` | Opens a ticket. |
| `GET /v1/support/tickets/{id}` | support · `myTicket` | Shows one of the caller's tickets with its messages. |
| `POST /v1/support/tickets/{id}/close` | support · `closeMine` | Closes the caller's ticket (as easy as opening it). |
| `POST /v1/support/tickets/{id}/messages` | support · `addMessage` | Adds the caller's message to their ticket (a closed ticket opens again). |
| `GET /v1/me` | users · `getMe` | Returns the caller's profile. |
| `PATCH /v1/me` | users · `updateMe` | Changes the caller's name, email or language. |
| `GET /v1/me/addresses` | users · `listAddresses` | Returns a person's saved addresses, default first. |
| `POST /v1/me/addresses` | users · `createAddress` | Saves a new address for the caller. |
| `DELETE /v1/me/addresses/{id}` | users · `deleteAddress` | Hides one of the caller's addresses. |
| `PATCH /v1/me/addresses/{id}` | users · `updateAddress` | Changes one of the caller's own addresses. |
| `GET /v1/me/consents` | users · `listConsents` | Returns the caller's consents and the current notice version. |
| `POST /v1/me/consents` | users · `saveConsent` | Records a new answer. |
| `POST /v1/me/delete` | users · `deleteAccount` | Closes the caller's account at once (every app, every device) and schedules the erasure of personal data after the le... |
| `POST /v1/me/delete/code` | users · `sendDeleteCode` | Texts a code that confirms the deletion (the same effort as signing up). |
| `GET /v1/me/export` | users · `export` | Streams a ZIP of JSON files with everything the platform holds about the caller. |

## Partner app (shop owners, managers, staff) (136)

| Route | Package · handler | What it does |
|---|---|---|
| `GET /v1/partner/ads/campaigns` | ads · `partnerCampaigns` | Lists the store's own ad campaigns. |
| `POST /v1/partner/ads/campaigns` | ads · `partnerCreateCampaign` | Lets a store advertise (sponsored products, a store boost or the basket add-on), paid from its prepaid credit. |
| `PATCH /v1/partner/ads/campaigns/{id}` | ads · `partnerStopCampaign` | Pauses, ends or (for a draft) sends one of the store's campaigns. |
| `POST /v1/partner/ads/campaigns/{id}/creatives` | ads · `partnerAddCreative` | Adds a product to one of the store's campaigns (reviewed by the admin). |
| `GET /v1/partner/suggested-po` | aiops · `suggested` | The store's suggested purchase order: items whose forecast says to reorder, with at least 8 weeks of history (newer i... |
| `POST /v1/partner/suggested-po` | aiops · `acceptSuggested` | Turns the store's edited suggestion into a draft purchase order (owner or manager). |
| `GET /v1/partner/bookings` | bookings · `listBookings` | Lists the business's bookings (?status=). |
| `GET /v1/partner/bookings/{id}` | bookings · `jobDetail` | Shows one booking to the business doing it: the lines (extras with the customer's answer), when and where (the full a... |
| `POST /v1/partner/bookings/{id}/accept` | bookings · `accept` | The business confirming a booking with a professional. |
| `POST /v1/partner/bookings/{id}/complete` | bookings · `complete` | Finishes the job: photos after the work, every extra answered, and the business confirming it received the customer's... |
| `POST /v1/partner/bookings/{id}/decline` | bookings · `decline` | The business turning a booking down, with a reason the customer sees. |
| `POST /v1/partner/bookings/{id}/extras` | bookings · `proposeExtra` | Asks the customer to approve something more during the job. |
| `GET /v1/partner/bookings/{id}/photo` | bookings · `partnerJobPhoto` | (?photo_id=) lets the business see a photo on one of its bookings: its own before and after photos and the customer's... |
| `GET /v1/partner/bookings/{id}/prescription` | bookings · `readPrescription` | Lets the business's owner, manager or the assigned professional read the prescription of a booking still open. |
| `POST /v1/partner/bookings/{id}/start` | bookings · `start` | Begins the job at the door: the customer's start code (when the category needs one) and photos before the work. |
| `GET /v1/partner/claims` | bookings · `listClaims` | Lists the business's claims (owner and manager). |
| `POST /v1/partner/claims/{id}/respond` | bookings · `respondClaim` | The business answering a claim. |
| `GET /v1/partner/service-items` | bookings · `listItems` | Shows the business's whole menu (active and switched off). |
| `POST /v1/partner/service-items` | bookings · `saveItem` | Adds a job to the menu (POST) or changes one (PUT). |
| `PUT /v1/partner/service-items/{id}` | bookings · `saveItem_2` | Adds a job to the menu (POST) or changes one (PUT). |
| `POST /v1/partner/catalog/import` | catalog · `importSheet` | Reads a CSV or Excel sheet of products for the caller's store. |
| `GET /v1/partner/catalog/lookup` | catalog · `lookup` | Finds an approved product by barcode (?gtin=), so a store can add its offer to it. |
| `GET /v1/partner/catalog/spec-fields` | catalog · `specFields_2` | the product details this category asks for, in order, with choices, whether each is nee... |
| `POST /v1/partner/offers` | catalog · `createOffer` | Adds the caller's store's offer on a product, with optional opening stock. |
| `PATCH /v1/partner/offers/{id}` | catalog · `updateOffer` | Changes the caller's store's offer. |
| `POST /v1/partner/products` | catalog · `proposeProduct` | Adds a new product to the master catalogue on behalf of the caller's store. |
| `GET /v1/partner/cash-deposits` | delivery · `storeDeposits` | Lists cash deposits made to the caller's store. |
| `POST /v1/partner/cash-deposits/{id}/{decision}` | delivery · `decideDeposit` | The store owner or manager confirming the cash arrived ("confirm") or saying it did not ("dispute", which goes to sup... |
| `POST /v1/partner/orders/{id}/back-at-store` | delivery · `backAtStore` | The store confirming a refused order's goods are back: stock goes back on the shelf and the pilot is paid for the del... |
| `GET /v1/partner/orders/{id}/prescription` | health · `pharmacistFile` | Lets the store's owner or manager (the registered pharmacist) read the prescription of an open order. |
| `POST /v1/partner/orders/{id}/prescription/decision` | health · `decide` | Records the pharmacist's decision on an order's prescription. |
| `POST /v1/partner/goods-received` | inventory · `receive` | Records goods received, against a purchase order or not. |
| `GET /v1/partner/pos/day` | inventory · `posDay` | Returns one day's counter sales by payment method, for the end-of-day cash tally. |
| `POST /v1/partner/pos/sales` | inventory · `posSync` | Records counter sales (one or up to 100 sent together after being offline). |
| `GET /v1/partner/purchase-orders` | inventory · `listPOs` | Lists the current store's purchase orders, newest first. |
| `POST /v1/partner/purchase-orders` | inventory · `createPO` | Makes a draft purchase order (owner or manager). |
| `POST /v1/partner/purchase-orders/{id}/send` | inventory · `sendPO` | Marks a draft purchase order as sent to the supplier. |
| `GET /v1/partner/stock` | inventory · `listStock` | Lists the current store's stock. |
| `POST /v1/partner/stock-counts` | inventory · `openCount` | Starts a stock count of the current store. |
| `POST /v1/partner/stock-counts/{id}/close` | inventory · `closeCount` | Applies a count (owner or manager): each counted number becomes the stock on hand, and the difference is recorded as ... |
| `PUT /v1/partner/stock-counts/{id}/lines` | inventory · `countLines` | Records counted numbers. |
| `POST /v1/partner/stock/{offer}/adjust` | inventory · `adjust` | Records wastage, an expiry write-off or a manual correction. |
| `POST /v1/partner/lists/preview` | lists · `preview_2` | Runs a spec or SQL without saving: the count, the first 20 products and any error. |
| `GET /v1/partner/scrap/pickups` | logistics · `dealerPickups` | Lists the store's pickups (?status=), with the address for confirmed ones. |
| `GET /v1/partner/scrap/pickups/{id}` | logistics · `dealerPickup` | Shows one of the store's pickups (with the customer's UPI ID only when it must be paid). |
| `POST /v1/partner/scrap/pickups/{id}/accept` | logistics · `acceptScrap` | The dealer confirming a booked pickup. |
| `POST /v1/partner/scrap/pickups/{id}/decline` | logistics · `declineScrap` | The dealer turning a pickup down before it starts, with a reason the customer sees (owner, manager or staff). |
| `POST /v1/partner/scrap/pickups/{id}/paid` | logistics · `scrapPaid` | The dealer saying it paid the customer (after the customer approved). |
| `GET /v1/partner/scrap/pickups/{id}/photos/{photo}` | logistics · `dealerScrapPhoto` | Lets the dealer's staff see a photo on one of the store's pickups (the customer's photos of the scrap and of a disput... |
| `POST /v1/partner/scrap/pickups/{id}/start` | logistics · `startScrap` | The dealer's team at the door with the customer's start code. |
| `POST /v1/partner/scrap/pickups/{id}/weigh` | logistics · `weighScrap` | Records the weighing (replacing an earlier one until the customer approves). |
| `GET /v1/partner/scrap/rates` | logistics · `myRates` | Shows the dealer's rate card. |
| `PUT /v1/partner/scrap/rates` | logistics · `setRates` | Replaces the dealer's rate card (owner or manager; prices are a money decision the manager may make only with the "ch... |
| `PUT /v1/partner/products/{id}/tags` | merch · `partnerSetTags` | Sets the tags this store put on a product it sells (tags others added stay). |
| `GET /v1/partner/tags` | merch · `partnerTags` | Lets a store find tags to attach (?q=): active tags of its services or of none. |
| `GET /v1/partner/orders` | orders · `board` | Lists the current store's orders by status (?status= optional). |
| `GET /v1/partner/orders/{id}` | orders · `storeOrder` | One order as the store sees it (lines to pack, codes the store may show). |
| `POST /v1/partner/orders/{id}/accept` | orders · `accept` | The store taking the order. |
| `POST /v1/partner/orders/{id}/lines/{line}/out-of-stock` | orders · `outOfStock` | Removes a line the store cannot supply. |
| `POST /v1/partner/orders/{id}/lines/{line}/substitute` | orders · `substitute` | Proposes a replacement. |
| `POST /v1/partner/orders/{id}/lines/{line}/weight` | orders · `weigh` | Records the packed weight of a loose item. |
| `POST /v1/partner/orders/{id}/packing` | orders · `packing` | Marks packing started. |
| `POST /v1/partner/orders/{id}/picked-up` | orders · `pickedUp` | Ends a store-pickup order with the customer's code (G9). |
| `POST /v1/partner/orders/{id}/ready` | orders · `ready` | Marks the order packed (the answer carries the pickup code to give the pilot). |
| `POST /v1/partner/orders/{id}/reject` | orders · `reject` | The store refusing the order (full refund; the cause is the store). |
| `GET /v1/partner/returns` | orders · `storeReturns` | Lists the current store's returns: open ones first, then the last 30 days. |
| `GET /v1/partner/returns/{id}/handover-code` | orders · `returnHandoverCode` | Shows the store the Return OTP to give the pilot bringing a return back. |
| `POST /v1/partner/returns/{id}/inspect` | orders · `inspectReturn` | The store accepting or disputing a returned item. |
| `GET /v1/partner/returns/{id}/photo` | orders · `returnPhoto` | Sends one of a return's photos (?photo_id=) to the store the return belongs to. |
| `POST /v1/partner/returns/{id}/review` | orders · `reviewReturn` | The store's manager deciding on a large return. |
| `GET /v1/partner/campaigns/{id}/report` | partnerapp · `report` | views, adds, orders and revenue of the store's festival items during the campaign. |
| `GET /v1/partner/insights/missed` | partnerapp · `missed` | searches with no results in the store's zone (and zones within its delivery radius) over 7 days,... |
| `POST /v1/partner/stock/confirm` | partnerapp · `confirm` | {have:[offer ids], out:[offer ids]}. |
| `GET /v1/partner/today` | partnerapp · `today` |  |
| `GET /v1/partner/business-types` | partners · `businessTypes` | Lists the services the caller may register a business for (onboarding). |
| `GET /v1/partner/consents` | partners · `consentHistory` | the store's consent ledger, newest first. |
| `POST /v1/partner/consents/otp` | partners · `sendConsentCode` | a code to the owner's phone. |
| `POST /v1/partner/consents/verify` | partners · `verifyConsentCode` | the code for a consent token. |
| `POST /v1/partner/documents` | partners · `uploadDocument` | Stores one business document (KYC paper or licence) in the vault. |
| `GET /v1/partner/kyc` | partners · `getKYC` | Returns the caller's business KYC (owner only). |
| `PUT /v1/partner/kyc` | partners · `setKYC` | Saves PAN, GSTIN (optional) and the bank account, and starts the bank-account check (owner only). |
| `GET /v1/partner/licences` | partners · `listLicences` | Returns the caller's business's licences. |
| `POST /v1/partner/licences` | partners · `addLicence` | Records a licence with its uploaded document (owner only). |
| `GET /v1/partner/me` | partners · `me` | Returns the caller's businesses, stores and what they may do at the current one. |
| `POST /v1/partner/register` | partners · `register` | Creates the caller's business (and makes them its owner). |
| `GET /v1/partner/requirements` | partners · `listRequirements` | Returns the licences the caller's business type needs and what is uploaded. |
| `GET /v1/partner/staff` | partners · `listStaff` | Lists the people at the current store (owner and managers only). |
| `POST /v1/partner/staff` | partners · `addStaff` | Adds a person to the current store by phone. |
| `PATCH /v1/partner/staff/{id}` | partners · `updateStaff` | Changes a person's role or removes them from the current store. |
| `PUT /v1/partner/staff/{id}/shifts` | partners · `setShifts` | Replaces a person's weekly shifts. |
| `GET /v1/partner/store` | partners · `getStore` | Returns the caller's current store. |
| `PATCH /v1/partner/store` | partners · `updateStore` | Changes the current store. |
| `POST /v1/partner/store/busy` | partners · `setBusy` | Turns busy mode on for some minutes (0 turns it off). |
| `PUT /v1/partner/store/holidays` | partners · `setHolidays` | Replaces the current store's upcoming holidays. |
| `POST /v1/partner/store/open` | partners · `setOpen` | Switches the current store open or closed for orders. |
| `PUT /v1/partner/store/upi` | partners · `setUPI` | Changes the UPI ID customers pay for goods at the current store. |
| `POST /v1/partner/store/upi/code` | partners · `sendUPICode` | Texts the owner a fresh code to confirm a UPI ID change. |
| `POST /v1/partner/stores` | partners · `createStore` | Adds a store to the caller's business (owner only) and moves the caller to it. |
| `POST /v1/partner/submit` | partners · `submit` | Sends the business for the admin's review, after checking that everything needed is there. |
| `POST /v1/partner/switch` | partners · `switchStore` | Moves the caller to another store they work at (a new token in the same session). |
| `GET /v1/partner/credits` | payments · `storeCredits` | Shows the current store's prepaid tokens: the balance and dues (the ledger's mirror on the store), the top-up limits,... |
| `POST /v1/partner/credits/topup` | payments · `topupIntent` | Starts a prepaid-credit top-up for the caller's store (owner only: a money decision). |
| `POST /v1/partner/payments/{id}/not-received` | payments · `storeNotReceived` | The shop saying the UPI money is not in its bank (owner or manager only). |
| `POST /v1/partner/payments/{id}/received` | payments · `storeConfirm` | The store saying the money reached its own UPI account (only for payments to that store: owner or manager). |
| `GET /v1/partner/pilot-dues` | pilotdues · `storeList` | Lists what the caller's store owes pilots, with each pilot's UPI ID to pay. |
| `GET /v1/partner/terms` | pricecfg · `partnerTerms` | Shows the signed-in store its own commission and charges (read-only: only an admin changes them). |
| `GET /v1/partner/orders/{id}/print-jobs` | printing · `shopJobs` | Lists the print jobs of one of the shop's orders. |
| `GET /v1/partner/print-files/{id}` | printing · `shopFile` | Sends a file to the shop of an open order that contains it. |
| `GET /v1/partner/offers/promotions` | promo · `myPromotions` | Lists the store's own promotions and the platform and brand promotions it may join (only those for services the store... |
| `POST /v1/partner/offers/promotions` | promo · `createStorePromotion` | Proposes a promotion for the caller's store. |
| `POST /v1/partner/offers/promotions/{id}/stop` | promo · `stopStorePromotionAlias` | The old "stop a store offer" route: it ends the promotion. |
| `GET /v1/partner/promotions` | promo · `myPromotions_2` | Lists the store's own promotions and the platform and brand promotions it may join (only those for services the store... |
| `POST /v1/partner/promotions` | promo · `createStorePromotion_2` | Proposes a promotion for the caller's store. |
| `PATCH /v1/partner/promotions/{id}` | promo · `updateStorePromotion` | Edits one of the store's promotions that is not running yet (it goes back for review), or pauses or ends a running on... |
| `DELETE /v1/partner/promotions/{id}/opt-in` | promo · `optIn_2` | Joins (POST) or leaves (DELETE) a platform or brand promotion that names no stores. |
| `POST /v1/partner/promotions/{id}/opt-in` | promo · `optIn` | Joins (POST) or leaves (DELETE) a platform or brand promotion that names no stores. |
| `GET /v1/partner/services` | services · `partnerServices` | Lists the services the signed-in store may see in the partner app (live ones, and testing ones that list this store). |
| `PUT /v1/partner/store/directory-contact` | services · `setDirectoryContact` | Sets the store's public contact for directory listings (owner or manager). |
| `GET /v1/partner/invoices` | settle · `partnerDocs` | Lists the caller's store's commission invoices and token receipts. |
| `GET /v1/partner/invoices/{id}/pdf` | settle · `partnerDocPDF` | Returns one of the store's own documents as a PDF. |
| `GET /v1/partner/mandate` | settle · `getMandate` | the store's latest mandate ({"mandate": null} when it never had one), so the owner or a mana... |
| `POST /v1/partner/mandate` | settle · `createMandate` | Starts an AutoPay mandate and switches the store to AutoPay settlement (owner only). |
| `POST /v1/partner/mandate/{action}` | settle · `changeMandate` | Pauses, resumes or cancels the store's mandate. |
| `GET /v1/partner/refunds` | storerefunds · `storeList` | Lists the caller's store's refunds. |
| `POST /v1/partner/refunds/{id}/cash` | storerefunds · `storeCash` | Records a cash refund. |
| `POST /v1/partner/refunds/{id}/offer` | storerefunds · `storeOffer` | Offers a replacement or a voucher. |
| `POST /v1/partner/refunds/{id}/upi` | storerefunds · `storeUPI` | Records a UPI refund. |
| `GET /v1/partner/studio/docs` | studio · `listDocsWith_2` | listDocs answers GET docs?kind=&scope=&status=&q=&block=. |
| `POST /v1/partner/studio/docs` | studio · `createWith_2` | a new DRAFT. |
| `GET /v1/partner/studio/docs/{id}` | studio · `getDocWith_2` | with the doc and its published versions. |
| `PUT /v1/partner/studio/docs/{id}` | studio · `saveWith_2` | with a whole body: the working copy changes (a doc in review or scheduled goes back to DRAFT; what is l... |
| `POST /v1/partner/studio/docs/{id}/preview-link` | studio · `previewLinkWith_2` | a token the phone sends as X-Studio-Preview. |
| `POST /v1/partner/studio/docs/{id}/submit` | studio · `submitWith_2` | DRAFT → IN_REVIEW. |
| `POST /v1/partner/studio/preview` | studio · `previewWith_2` | the rendered screen with every block hydrated. |
| `PUT /v1/partner/offers/{id}/subscribable` | subscriptions · `setSubscribable` | Lets the store offer (or stop offering) an item on subscription. |
| `GET /v1/partner/subscriptions/picklist` | subscriptions · `picklist` | Shows the store what to pack for a morning (?date=YYYY-MM-DD, default today): totals per item and the orders. |

## Pilot app (riders and drivers) (50)

| Route | Package · handler | What it does |
|---|---|---|
| `GET /v1/pilot/cash` | delivery · `myCash` | Shows the pilot's pocket: cash held against the limit, by store, and recent deposits. |
| `POST /v1/pilot/cash/deposits` | delivery · `createDeposit` | Records that the pilot handed a store all the cash collected for it. |
| `GET /v1/pilot/demand` | delivery · `demand` | Returns busy cells within 5 km of the pilot (their live location, or ?lat&lng). |
| `GET /v1/pilot/device-check` | delivery · `deviceCheckStatus` | Tells the pilot app whether a check is due, with a fresh one-time number. |
| `POST /v1/pilot/device-check` | delivery · `submitDeviceCheck` | Receives the app's Play Integrity statement and records the result. |
| `GET /v1/pilot/jobs` | delivery · `listJobs` | Lists the pilot's active orders and the stops of their trips in riding order. |
| `GET /v1/pilot/jobs/{id}` | delivery · `jobDetail` | Shows one of the pilot's orders. |
| `POST /v1/pilot/jobs/{id}/back-at-store` | delivery · `pilotBackAtStore` | The pilot handing a refused order's goods back with the store's return code (DECISIONS T50). |
| `POST /v1/pilot/jobs/{id}/collect` | delivery · `collectAtDoor` | Shows the receiver a UPI request to the platform's UPI ID (a QR code on the pilot's phone). |
| `POST /v1/pilot/jobs/{id}/deliver` | delivery · `deliver` | The pilot handing the order over with the customer's code, at the door. |
| `POST /v1/pilot/jobs/{id}/pickup` | delivery · `pickUp` | The pilot collecting the order with the store's code. |
| `POST /v1/pilot/jobs/{id}/refused` | delivery · `refused` | The customer refusing the order at the door: the pilot must be at the drop, and the order goes back to the store (ord... |
| `GET /v1/pilot/jobs/{id}/route` | delivery · `jobRoute` | The road from the pilot's last position to where the job goes next: the store (or the sender) before pickup, the cust... |
| `POST /v1/pilot/jobs/{id}/rto` | delivery · `rtoStart` | Turns a parcel back to its sender: POST /v1/pilot/jobs/{id}/rto with {"reason":"receiver_unreachable\|receiver_refused... |
| `POST /v1/pilot/jobs/{id}/rto/done` | delivery · `rtoDone` | Hands the parcel back to the sender with the sender's RTO code: {"code":"1234"}. |
| `POST /v1/pilot/jobs/{id}/stops/{seq}` | delivery · `stopDone` | Finishes one of a parcel's stops with the code given there, at the stop's door. |
| `POST /v1/pilot/location` | delivery · `postLocation` | The HTTP way to send a location (when the socket is down). |
| `GET /v1/pilot/offers` | delivery · `listOffers` | Shows the pilot's open offer (at most one). |
| `POST /v1/pilot/offers/{id}/accept` | delivery · `acceptOffer` | Takes an offer. |
| `POST /v1/pilot/offers/{id}/decline` | delivery · `declineOffer` | Turns an offer down. |
| `GET /v1/pilot/returns` | delivery · `myReturns` | Lists the return legs this pilot claimed: where to collect (the full address only now that the leg is theirs, never t... |
| `GET /v1/pilot/returns/available` | delivery · `availableReturns` | Lists approved returns nobody has claimed, within 8 km of ?lat=&lng=. |
| `POST /v1/pilot/returns/{id}/claim` | delivery · `claimReturn` | Takes a return's pickup leg for this pilot. |
| `POST /v1/pilot/returns/{id}/handover` | delivery · `handOverReturn` | Hands a return to its store with the store's Return OTP. |
| `POST /v1/pilot/returns/{id}/pickup` | delivery · `pickUpReturn` | A pilot collecting a customer's return with the customer's return code. |
| `POST /v1/pilot/sos` | delivery · `raiseSOS` | Records a call for help from a pilot (or a customer or partner during an order) and alerts the ops team at once with ... |
| `GET /v1/pilot/trips` | delivery · `listTrips` | Lists the pilot's planned and active trips. |
| `POST /v1/pilot/trips` | delivery · `declareTrip` | A route pilot announcing "I travel A → B at this time"; orders along the way are offered to them first (route tier). |
| `POST /v1/pilot/trips/{id}/cancel` | delivery · `cancelTrip` | Cancels a declared route that carries no orders yet. |
| `GET /v1/pilot/credits` | payments · `pilotCredits` | The pilot's dispatch tokens: the balance, what is held for jobs being carried, what is free, the fee one delivered jo... |
| `POST /v1/pilot/credits/topup` | payments · `pilotTopupIntent` | Starts a token top-up for the calling pilot (approved pilots only). |
| `PUT /v1/pilot/collect-upi` | pilotdues · `setCollectVPA` | Sets the UPI ID the calling pilot collects fares with. |
| `GET /v1/pilot/direct-dues` | pilotdues · `pilotList` | Lists what is owed to the calling pilot. |
| `POST /v1/pilot/direct-dues/{id}/received` | pilotdues · `received` | The pilot confirming they were paid. |
| `POST /v1/pilot/documents` | pilots · `uploadDocument` | Stores one pilot document. |
| `GET /v1/pilot/me` | pilots · `me` | Returns the caller's profile, required documents, vehicle state and the services whose deliveries they may be offered... |
| `PATCH /v1/pilot/me` | pilots · `updateMe` | Changes the caller's name, vehicle class, city or home zone. |
| `PUT /v1/pilot/payout-upi` | pilots · `setPayoutUPI` | Saves the UPI ID earnings are paid to, after a fresh code (sealed, hint only). |
| `POST /v1/pilot/payout-upi/code` | pilots · `sendPayoutCode` | Texts a code to confirm a payout UPI ID change. |
| `GET /v1/pilot/shift-slots` | pilots · `listSlots` | Lists the next 7 days of shift slots in the caller's home zone. |
| `DELETE /v1/pilot/shift-slots/{id}/book` | pilots · `cancelSlot` | Cancels the caller's booking (as easy as booking). |
| `POST /v1/pilot/shift-slots/{id}/book` | pilots · `bookSlot` | Books a place in a slot of the caller's home zone, if one is left. |
| `POST /v1/pilot/status` | pilots · `setStatus` | Goes online, offline or on a break. |
| `POST /v1/pilot/submit` | pilots · `submit` | Sends the caller's application for review. |
| `POST /v1/pilot/training/complete` | pilots · `completeTraining` | Records a finished training module: basic or high_value. |
| `POST /v1/pilot/vehicles` | pilots · `setVehicle` | Records the caller's vehicle (it becomes the primary one). |
| `GET /v1/pilot/zones` | pilots · `listZones` | Lists the active zones (in active cities) a pilot may choose as their home zone. |
| `GET /v1/pilot/terms` | pricecfg · `pilotTerms` | Shows the signed-in pilot their own pay and token fee (read-only). |
| `GET /v1/pilot/invoices` | settle · `pilotDocs` | Lists the calling pilot's token receipts. |
| `GET /v1/pilot/invoices/{id}/pdf` | settle · `pilotDocPDF` | Returns one of the pilot's own documents as a PDF. |

## Admin console and Studio (HyperLocall team) (198)

| Route | Package · handler | What it does |
|---|---|---|
| `GET /v1/admin/ads/campaigns` | ads · `adminCampaigns` | Lists campaigns (?status=). |
| `POST /v1/admin/ads/campaigns` | ads · `adminCreateCampaign` | Creates a brand's (or a store's) campaign for it; approve it to go live. |
| `PATCH /v1/admin/ads/campaigns/{id}` | ads · `adminUpdateCampaign` | Changes a campaign's name, bid, budget, targeting and dates. |
| `POST /v1/admin/ads/campaigns/{id}/creatives` | ads · `adminAddCreative` | Adds an approved creative to a campaign. |
| `POST /v1/admin/ads/campaigns/{id}/{decision}` | ads · `adminDecideCampaign` | Approves, rejects, pauses or ends a campaign. |
| `POST /v1/admin/ads/creatives/{id}/{decision}` | ads · `adminDecideCreative` | Approves or rejects a creative. |
| `GET /v1/admin/forecast/accuracy` | aiops · `accuracy` | Shows the console how good the forecasts are per store (average backtest error). |
| `GET /v1/admin/solver/runs` | aiops · `solverRuns` | Shows what the batching solver did: recent runs and the distance before and after, per day. |
| `GET /v1/admin/claims` | bookings · `adminClaims` | Lists escalated (or, with ?status=, other) claims for support. |
| `POST /v1/admin/claims/{id}/decide` | bookings · `decideClaim` | Support's written decision on an escalated claim (refunds, if any, go through support's cancellation and refund tools). |
| `GET /v1/admin/catalog/spec-fields` | catalog · `specFields` | the product details this category asks for, in order, with choices, whether each is nee... |
| `GET /v1/admin/products` | catalog · `adminList` | Lists master products (?status=proposed shows the review queue). |
| `POST /v1/admin/products` | catalog · `adminCreate` | Adds an approved product to the master catalogue. |
| `GET /v1/admin/products/missing-images` | catalog · `adminMissingImages` | Lists approved products that have offers but no picture (the "missing image" report). |
| `PATCH /v1/admin/products/{id}` | catalog · `adminUpdate` | Edits a master product, decides on a proposal (status approved / rejected / retired), and marks high-value goods (onl... |
| `GET /v1/admin/search-words` | catalog · `listSearchWords` | Lists the words (?q= filters by the word or a meaning; ?lang=). |
| `DELETE /v1/admin/search-words/{word}` | catalog · `deleteSearchWord` | Removes a word. |
| `PUT /v1/admin/search-words/{word}` | catalog · `putSearchWord` | Adds or changes a word. |
| `GET /v1/admin/cash-deposits` | delivery · `adminDeposits` | Lists disputed (or, with ?status=, other) cash deposits for finance and support. |
| `POST /v1/admin/cash-deposits/{id}/{decision}` | delivery · `financeDecideDeposit` | Finance confirming a pilot's cash deposit to the platform against the bank ("confirm", with the bank's reference) or ... |
| `GET /v1/admin/live/pilots` | delivery · `adminLivePilots` | The console's live board: pilots on duty with their last position, tier, vehicle and how many orders they carry. |
| `POST /v1/admin/orders/{id}/assign` | delivery · `adminAssign` | Gives an order to a pilot by hand (ops). |
| `POST /v1/admin/orders/{id}/geofence-override` | delivery · `adminGeofenceOverride` | Issues a single-use override for the order's current pilot. |
| `POST /v1/admin/pilot-flags/{id}/clear` | delivery · `adminClearFlag` | Clears a warning after support has looked (a note is required). |
| `GET /v1/admin/pilots/{id}/flags` | delivery · `adminFlags` | Lists a pilot's safety warnings (the last 90 days). |
| `GET /v1/admin/sos` | delivery · `adminListSOS` | Lists SOS alerts (open ones by default) for the ops team. |
| `POST /v1/admin/sos/{id}/{action}` | delivery · `adminSOSAction` | Acknowledges ("ack") or closes ("close") an alert. |
| `GET /v1/admin/texts` | experience · `listTexts` | Lists every editable text. |
| `PUT /v1/admin/texts/{key}` | experience · `saveText` | Adds or changes a text in the three languages. |
| `GET /v1/admin/studio/search-gaps` | extras · `searchGaps` | per zone, the terms with the most zero-result searches from at least 5 devic... |
| `GET /v1/admin/waitlist` | extras · `adminWaitlist` | areas with counts, newest first. |
| `GET /v1/admin/connections` | integrations · `list` | Returns every service with its state. |
| `POST /v1/admin/connections/zoho/connect` | integrations · `zohoConnect` | Turns the Zoho Self Client's one-time code into a refresh token and saves it (sealed). |
| `POST /v1/admin/connections/{key}/test` | integrations · `runTest` | Runs one service's Test (20 seconds at most) and keeps the answer. |
| `POST /v1/admin/lists/preview` | lists · `preview` | Runs a spec or SQL without saving: the count, the first 20 products and any error. |
| `GET /v1/admin/scrap/disputes` | logistics · `scrapDisputes` | Lists the pickups a customer disputed that are still open, oldest first; support decides each with POST /v1/admin/scr... |
| `POST /v1/admin/scrap/{id}/resolve` | logistics · `resolveScrap` | Support deciding a disputed payment. |
| `DELETE /v1/admin/mascot/{key}` | mascot · `reset` | Puts a pose back to the bundled one (a key the apps do not bundle is removed). |
| `GET /v1/admin/media/broken` | media · `brokenReport` | The console's "Broken media" page: broken files and where they are used, and product pictures that point at no file a... |
| `GET /v1/admin/brand-accounts` | merch · `adminBrandAccounts` | Lists brand accounts with their wallet balance. |
| `POST /v1/admin/brand-accounts` | merch · `adminCreateBrandAccount` | Opens a brand's account. |
| `PATCH /v1/admin/brand-accounts/{id}` | merch · `adminUpdateBrandAccount` | Changes a brand's account. |
| `GET /v1/admin/brands/{id}/report` | merch · `adminBrandReport` | A brand's report for a date range: sales by city, share of each category, views, clicks and adds of its sponsored pla... |
| `GET /v1/admin/brands/{id}/wallet` | merch · `adminBrandWallet` | Shows a brand's wallet: the balance, what pending orders have reserved, what is left to spend, the latest movements a... |
| `GET /v1/admin/campaigns` | merch · `adminCampaigns` | Lists campaigns (?status=). |
| `POST /v1/admin/campaigns` | merch · `adminCreateCampaign` | Adds a campaign as a draft (approve it to go live). |
| `PATCH /v1/admin/campaigns/{id}` | merch · `adminUpdateCampaign` | Changes a campaign (its status stays). |
| `POST /v1/admin/campaigns/{id}/notify` | merch · `adminNotifyCampaign` | Queues a note about a live campaign to customers who opted in to marketing. |
| `POST /v1/admin/campaigns/{id}/{decision}` | merch · `adminDecideCampaign` | Approves, pauses or ends a campaign. |
| `GET /v1/admin/merch/report` | merch · `adminReport` | views, clicks, adds, orders, revenue, discount o... |
| `PUT /v1/admin/products/{id}/tags` | merch · `adminSetTags` | Replaces all of a product's tags. |
| `GET /v1/admin/tags` | merch · `adminTags` | Lists tags (?q=) with how many products carry each. |
| `POST /v1/admin/tags` | merch · `adminCreateTag` | Adds a tag. |
| `PATCH /v1/admin/tags/{slug}` | merch · `adminUpdateTag` | Changes a tag's labels, kind, service or switches it off (the slug stays). |
| `GET /v1/admin/ml-exports` | mlexport · `list` | Shows the latest runs. |
| `POST /v1/admin/ml-exports/run` | mlexport · `run` | Exports one day now (owner only). |
| `GET /v1/admin/money/earnings` | money · `earnings` | Returns HyperLocall's earnings per day with totals and the break-even line. |
| `GET /v1/admin/stats/overview` | money · `overview` | Returns the stats page per day. |
| `GET /v1/admin/orders` | orders · `adminList` | Lists orders for the console (?status=). |
| `GET /v1/admin/orders/{id}` | orders · `adminOrder` | Returns one order with its timeline and money. |
| `POST /v1/admin/orders/{id}/cancel` | orders · `adminCancel` | Support cancelling an order: support picks the cause (customer, store, platform), the server applies the rule, and a ... |
| `GET /v1/admin/returns` | orders · `adminReturns` | Lists returns for support, the disputed ones by default (?status=, newest first), so a store's refusal can be found a... |
| `POST /v1/admin/returns/{id}/decide` | orders · `adminDecideReturn` | Support's decision on a disputed return. |
| `POST /v1/admin/licences/{id}/decision` | partners · `adminDecideLicence` | Verifies or rejects a licence. |
| `GET /v1/admin/partners` | partners · `adminList` | Lists businesses, optionally by status, business type and a name search (?q=), submitted first. |
| `GET /v1/admin/partners/{id}` | partners · `adminDetail` | Shows one business: KYC hints, stores, licences and what its type requires. |
| `POST /v1/admin/partners/{id}/decision` | partners · `adminDecidePartner` | Approves, rejects, suspends or reinstates a business. |
| `GET /v1/admin/partners/{id}/documents/{doc}` | partners · `adminOpenDocument` | Returns one document of a business. |
| `POST /v1/admin/partners/{id}/kyc/decision` | partners · `adminDecideKYC` | Marks a bank account verified or failed after a manual check (cancelled cheque). |
| `POST /v1/admin/stores/{id}/decision` | partners · `adminDecideStore` | Approves, rejects or suspends one store. |
| `PUT /v1/admin/stores/{id}/permissions` | partners · `adminSetSwitches` | Changes what managers may do at one store. |
| `POST /v1/admin/brands/{id}/wallet/topup` | payments · `brandTopupIntent` | Starts a brand wallet top-up (admin acting for the brand). |
| `POST /v1/admin/payments/{id}/confirm` | payments · `financeConfirm` | Finance confirming a payment against the bank statement. |
| `GET /v1/admin/pilot-dues` | pilotdues · `adminList` | Lists pilots' direct dues for support (?status=owed by default, newest first), so a due can be found and waived with ... |
| `POST /v1/admin/pilot-dues/{id}/waive` | pilotdues · `waive` | Support cancelling a due (for example, a dispute settled outside the app). |
| `POST /v1/admin/pilot-documents/{id}/decision` | pilots · `adminDecideDocument` | Verifies or rejects one pilot document. |
| `GET /v1/admin/pilots` | pilots · `adminList` | Lists pilots, optionally by onboarding state, vehicle and a name search (?q=), submitted first, with token balances f... |
| `GET /v1/admin/pilots/{id}` | pilots · `adminDetail` | Shows one pilot with every uploaded document and what is still missing. |
| `POST /v1/admin/pilots/{id}/checks` | pilots · `adminChecks` | Records the police verification and the accident cover end date. |
| `POST /v1/admin/pilots/{id}/decision` | pilots · `adminDecide` | Approves, rejects, suspends or reinstates a pilot. |
| `GET /v1/admin/pilots/{id}/documents/{doc}` | pilots · `adminOpenDocument` | Returns one pilot document; the reason is required and logged. |
| `PUT /v1/admin/pilots/{id}/pay-terms` | pilots · `adminPayTerms` | Sets or clears one pilot's own pay terms. |
| `POST /v1/admin/pilots/{id}/tier` | pilots · `adminTier` | Grants or removes the pro tier. |
| `POST /v1/admin/shift-slots` | pilots · `adminCreateSlot` | Opens a shift slot in a zone. |
| `GET /v1/admin/cities` | places · `adminCities` | Lists every city. |
| `POST /v1/admin/cities` | places · `createCity` | Adds a city. |
| `PATCH /v1/admin/cities/{id}` | places · `updateCity` | Renames a city or switches it on or off. |
| `GET /v1/admin/zones` | places · `listZones` | Lists zones, optionally of one city (?city_id=). |
| `POST /v1/admin/zones` | places · `createZone` | Adds a zone to a city. |
| `PATCH /v1/admin/zones/{id}` | places · `updateZone` | Renames, redraws or switches a zone on or off. |
| `GET /v1/admin/audit` | platform · `listAudit` | Returns audit records, newest first, with optional filters. |
| `GET /v1/admin/data-requests` | platform · `listDataRequests` | Lists data-protection requests, open ones first. |
| `GET /v1/admin/flags` | platform · `listFlags` | Returns every feature switch. |
| `PUT /v1/admin/flags/{key}` | platform · `setFlag` | Turns one switch on or off. |
| `GET /v1/admin/jobs/counts` | platform · `jobCounts` | Returns how many jobs are in each state (for the Health page). |
| `GET /v1/admin/jobs/failed` | platform · `listFailedJobs` | Returns background jobs that failed for good. |
| `POST /v1/admin/jobs/{id}/retry` | platform · `retryJob` | Puts one failed job back in the queue. |
| `GET /v1/admin/maintenance` | platform · `getMaintenance` | Returns the switch, message and expected end. |
| `PUT /v1/admin/maintenance` | platform · `putMaintenance` | Turns maintenance on or off with its message and expected end, in one step. |
| `GET /v1/admin/platform-settings` | platform · `getSettings` | Returns every setting (secrets only as "saved" and a hint). |
| `PUT /v1/admin/platform-settings` | platform · `putSettings` | Saves changes. |
| `GET /v1/admin/pilots/{id}/terms` | pricecfg · `adminPilot` | Shows one pilot's own pay and token fee and what the pilot earns and pays. |
| `PUT /v1/admin/pilots/{id}/token-fee` | pricecfg · `adminSetPilotFee` | Sets or clears one pilot's own token fee. |
| `GET /v1/admin/pricing/default` | pricecfg · `defaults` | Returns the built-in starting configuration (handy for "reset to default"). |
| `POST /v1/admin/pricing/drafts` | pricecfg · `createDraft` | Starts a new draft from a full config or a copy of an existing version. |
| `PUT /v1/admin/pricing/drafts/{version}` | pricecfg · `updateDraft` | Replaces the config of a draft (published versions can never be edited). |
| `POST /v1/admin/pricing/simulate` | pricecfg · `simulate` | Prices a sample order against the live config or any draft. |
| `GET /v1/admin/pricing/versions` | pricecfg · `list` | Shows the version history, newest first. |
| `GET /v1/admin/pricing/versions/{version}` | pricecfg · `get` | Returns one version's full config. |
| `POST /v1/admin/pricing/versions/{version}/publish` | pricecfg · `publish` | Makes a version live. |
| `GET /v1/admin/stores/{id}/terms` | pricecfg · `adminStore` | Shows one store's own terms and what its orders are charged. |
| `PUT /v1/admin/stores/{id}/terms` | pricecfg · `adminSetStore` | Sets or clears one store's own commission and customer charges. |
| `GET /v1/admin/coupons` | promo · `listCoupons` | Lists every coupon. |
| `POST /v1/admin/coupons` | promo · `saveCoupon` | Creates a coupon. |
| `PATCH /v1/admin/coupons/{id}` | promo · `setCouponActive` | Switches a coupon on or off, or lists it for customers. |
| `GET /v1/admin/promotions` | promo · `adminList` | Lists promotions (?status=, ?scope=platform\|store\|brand, ?store_id=). |
| `POST /v1/admin/promotions` | promo · `adminCreate` | Creates a platform or brand promotion (the admin acts for brands). |
| `PATCH /v1/admin/promotions/{id}` | promo · `adminUpdate` | Edits a promotion that is not running (draft, proposed, rejected or paused), or pauses or ends one (body {"status":"p... |
| `POST /v1/admin/promotions/{id}/{decision}` | promo · `adminDecide` | Approves, rejects or pauses a promotion (/v1/admin/promotions/{id}/{decision}). |
| `GET /v1/admin/store-offers` | promo · `listStoreOffersAlias` | The old store-offer review list (?status=pending → proposed). |
| `POST /v1/admin/store-offers/{id}/decision` | promo · `decideStoreOfferAlias` | The old store-offer decision: {"decision":"approve"\|"reject","note":"..."}. |
| `POST /v1/admin/ai/discover` | sentinel · `discover` | Looks for local model servers on this machine or a private network host. |
| `GET /v1/admin/ai/incidents` | sentinel · `incidents` | Lists recent incidents. |
| `POST /v1/admin/ai/models` | sentinel · `listModels` | Asks a provider which models it offers. |
| `GET /v1/admin/ai/settings` | sentinel · `getSettings` | Returns the settings plus the choices the screen offers. |
| `PUT /v1/admin/ai/settings` | sentinel · `putSettings` | Validates and saves the settings. |
| `GET /v1/admin/ai/spend` | sentinel · `spend` | Shows this month's AI spend, today's daily budget and the last 31 days. |
| `GET /v1/admin/ai/status` | sentinel · `status` | Shows whether the watchdog is alive and what it is doing. |
| `POST /v1/admin/ai/test` | sentinel · `testConnection` | Sends one tiny request with the saved settings. |
| `GET /v1/admin/crashes` | sentinel · `crashes` | Lists app crash groups seen recently. |
| `GET /v1/admin/inbox` | sentinel · `inbox` | Lists the signed-in admin's alerts (newest first). |
| `POST /v1/admin/inbox/{id}/read` | sentinel · `readInbox` | Marks one of the admin's own alerts as read. |
| `GET /v1/admin/incidents/{id}` | sentinel · `incidentDetail` | Shows one incident with its bundle and any analysis. |
| `POST /v1/admin/incidents/{id}/analyze-ai` | sentinel · `analyzeIncident` | Asks the configured AI model for one opinion on one incident, within the token limits and the daily rupee budget. |
| `POST /v1/admin/incidents/{id}/enable-maintenance-mode` | sentinel · `maintenanceMode` | Turns maintenance mode on or off: new orders and bookings pause, the rest works. |
| `POST /v1/admin/incidents/{id}/mark-incident-resolved` | sentinel · `markResolved` | Closes an open incident by hand. |
| `POST /v1/admin/incidents/{id}/toggle-service-flag` | sentinel · `toggleServiceFlag` | Turns one feature switch on or off from an incident. |
| `POST /v1/admin/categories` | services · `adminCreateCategory` | Adds a category to a service (with the default set-up). |
| `PATCH /v1/admin/categories/{id}` | services · `adminUpdateCategory` | Renames, reorders or switches a category on or off. |
| `PUT /v1/admin/categories/{id}/config` | services · `adminSetConfig` | Replaces a category's set-up. |
| `GET /v1/admin/services` | services · `adminList` | Returns every service and category with its set-up. |
| `PATCH /v1/admin/services/{key}` | services · `adminUpdateService` | Changes a service: the switchboard (status, cities, test phones), names, order, accent colour, licence requirements, ... |
| `GET /v1/admin/exports` | settle · `exportHistory` | Returns, for each finance export, when it was last downloaded, by whom and for which dates (from the audit log). |
| `GET /v1/admin/exports/{name}` | settle · `export` | Writes every approved payout to a bank file (CSV for bulk upload in net banking) and marks them exported. |
| `POST /v1/admin/invoices/commission` | settle · `runCommission` | Issues the month's commission invoices. |
| `GET /v1/admin/payouts` | settle · `list` | Shows payouts (?status=). |
| `POST /v1/admin/payouts/export` | settle · `export_2` | Writes every approved payout to a bank file (CSV for bulk upload in net banking) and marks them exported. |
| `POST /v1/admin/payouts/pilot` | settle · `requestPilot` | Asks to pay a pilot what the platform owes them (up to their balance). |
| `POST /v1/admin/payouts/{id}/approve` | settle · `approve` | The second pair of eyes: a different admin approves a requested payout. |
| `POST /v1/admin/payouts/{id}/sent` | settle · `markSent` | Records that the bank paid a payout (with its reference) and posts the ledger. |
| `GET /v1/admin/return-restores` | settle · `listRestores` | Lists give-backs (?status=held by default; restored, released or skipped also work). |
| `POST /v1/admin/return-restores/{return_id}/decide` | settle · `decideRestore` | Releases or refuses a held give-back. |
| `GET /v1/admin/refunds` | storerefunds · `adminList` | Lists disputed refunds for support. |
| `POST /v1/admin/refunds/{id}/resolve` | storerefunds · `adminResolve` | Decides a disputed refund. |
| `PUT /v1/admin/stores/{id}/flagship` | studio · `setFlagship` | {enabled}: lets a store design a flagship page. |
| `GET /v1/admin/studio/blocks` | studio · `blocksCatalogue` | every block type with its card variants, data ref kinds and rules, so the Studio builds ... |
| `POST /v1/admin/studio/calendar` | studio · `saveCalendar` | and PATCH calendar/{id} {city_id?, name, date_from, date_to, notes}. |
| `PATCH /v1/admin/studio/calendar/{id}` | studio · `saveCalendar_2` | and PATCH calendar/{id} {city_id?, name, date_from, date_to, notes}. |
| `GET /v1/admin/studio/cities` | studio · `studioCities` | the cities with areas, each with its count of selling shops and i... |
| `GET /v1/admin/studio/docs` | studio · `listDocsWith` | listDocs answers GET docs?kind=&scope=&status=&q=&block=. |
| `POST /v1/admin/studio/docs` | studio · `createWith` | a new DRAFT. |
| `GET /v1/admin/studio/docs/{id}` | studio · `getDocWith` | with the doc and its published versions. |
| `PUT /v1/admin/studio/docs/{id}` | studio · `saveWith` | with a whole body: the working copy changes (a doc in review or scheduled goes back to DRAFT; what is l... |
| `POST /v1/admin/studio/docs/{id}/approve` | studio · `approve` | {publish_at?, expire_at?}: with a future start the doc is APPROVED_SCHEDULED (the schedule job... |
| `POST /v1/admin/studio/docs/{id}/archive` | studio · `archive` | the page stops being served. |
| `POST /v1/admin/studio/docs/{id}/preview-link` | studio · `previewLinkWith` | a token the phone sends as X-Studio-Preview. |
| `POST /v1/admin/studio/docs/{id}/publish` | studio · `publish` | {expire_at?}: approve and go live now. |
| `POST /v1/admin/studio/docs/{id}/reject` | studio · `reject` | {note}: back to DRAFT with the reason. |
| `POST /v1/admin/studio/docs/{id}/rollback` | studio · `rollback` | {version}: an earlier published version is served again and becomes the working copy. |
| `POST /v1/admin/studio/docs/{id}/schedule` | studio · `schedule` | {publish_at, expire_at?}: approve for a future start. |
| `POST /v1/admin/studio/docs/{id}/submit` | studio · `submitWith` | DRAFT → IN_REVIEW. |
| `GET /v1/admin/studio/lookup` | studio · `lookup` |  |
| `GET /v1/admin/studio/palettes` | studio · `palettes` | the 16 palettes and the theme presets. |
| `GET /v1/admin/studio/palettes/shuffle` | studio · `shuffle` | another palette. |
| `POST /v1/admin/studio/preview` | studio · `previewWith` | the rendered screen with every block hydrated. |
| `GET /v1/admin/studio/stats` | studio · `stats` | (up to 4 blocks, so a test's variants show side by side). |
| `GET /v1/admin/studio/templates` | studio · `listTemplates` |  |
| `POST /v1/admin/studio/templates` | studio · `saveTemplate` | {name, doc_id, preview_url?}: saves a doc's body as a template. |
| `DELETE /v1/admin/studio/templates/{id}` | studio · `deleteTemplate` |  |
| `POST /v1/admin/studio/templates/{id}/use` | studio · `useTemplate` | {slug, tenant_scope?, name?}: a new DRAFT from the template. |
| `GET /v1/admin/studio/zone-switches` | studio · `listZoneSwitches` | every active zone and its switches that are on (with the time each ends, null = until turned off). |
| `PUT /v1/admin/studio/zone-switches/{zone_id}/{key}` | studio · `setZoneSwitch` | {on, minutes}: turns a zone's switch on (for `minutes`, 0 = until turned off; at mo... |
| `GET /v1/admin/support/canned` | support · `listCanned` | Lists canned replies. |
| `POST /v1/admin/support/canned` | support · `addCanned` | Adds a canned reply. |
| `GET /v1/admin/support/tickets` | support · `queue` | Lists tickets for support (?status=open&grievance=true&overdue=true). |
| `GET /v1/admin/support/tickets/{id}` | support · `adminTicket` | Shows a ticket with every message, internal notes included. |
| `POST /v1/admin/support/tickets/{id}/reply` | support · `reply` | Support answering (or adding an internal note). |
| `POST /v1/admin/support/tickets/{id}/status` | support · `setStatus` | Changes a ticket's status (resolved or closed records when). |
| `GET /v1/admin/services/readiness` | switchboard · `readiness` | Every service's readiness list. |
| `GET /v1/admin/services/{key}/audit` | switchboard · `history` | Lists the changes to one service, newest first (?before=<id> pages back). |
| `GET /v1/admin/tax/hsn-rates` | tax · `list` | Returns every GST rule. |
| `PUT /v1/admin/tax/hsn-rates` | tax · `save` | Adds or replaces one GST rule (matched by prefix and price step). |
| `DELETE /v1/admin/tax/hsn-rates/{id}` | tax · `remove` | Deletes one GST rule. |
| `GET /v1/admin/fee-coupons` | tokens · `list` | Returns the newest 200 coupons, optionally for one holder (?holder_id=). |
| `POST /v1/admin/fee-coupons` | tokens · `create` | Gives a coupon to one store or pilot. |
| `POST /v1/admin/fee-coupons/{id}/cancel` | tokens · `cancel` | Stops a coupon. |
| `POST /v1/admin/updates` | updates · `publish` | (multipart: app, channel, message, runtime_version, platform (android by default), rollout_pct... |
| `PATCH /v1/admin/updates/{id}` | updates · `change` | {rollout_pct, status}. |

## Public (no sign-in needed) (79)

| Route | Package · handler | What it does |
|---|---|---|
| `GET /v1/admin/admins` | auth · `handleListAdmins` | Lists every admin account (owner only). |
| `POST /v1/admin/admins` | auth · `handleCreateAdmin` | Adds an admin with a temporary password that must be changed at first sign-in (owner only). |
| `PATCH /v1/admin/admins/{id}` | auth · `handleUpdateAdmin` | Changes an admin's role, switches the account on or off, or resets their two-step login (owner only). |
| `POST /v1/admin/auth/forgot` | auth · `handleForgot` | Texts a reset code to the admin's phone. |
| `POST /v1/admin/auth/login` | auth · `handleAdminLogin` | Signs an admin in with email, password and a second step. |
| `POST /v1/admin/auth/login/sms` | auth · `handleAdminLoginSMS` | Texts a sign-in code to the admin's phone as the second step. |
| `POST /v1/admin/auth/password` | auth · `handleChangePassword` | Changes the signed-in admin's password. |
| `POST /v1/admin/auth/recovery-codes` | auth · `handleNewRecoveryCodes` | Replaces the recovery codes (the old ones stop working). |
| `POST /v1/admin/auth/reset` | auth · `handleReset` | Sets a new password. |
| `POST /v1/admin/auth/totp/enable` | auth · `handleTOTPEnable` | Switches on the new authenticator after the admin types a code from it and hands out fresh recovery codes. |
| `POST /v1/admin/auth/totp/setup` | auth · `handleTOTPSetup` | Creates a new authenticator secret (not active until confirmed). |
| `GET /v1/admin/me` | auth · `handleAdminMe` | Returns the signed-in admin's own account. |
| `POST /v1/admin/me/phone` | auth · `handleAdminPhone` | Adds or changes the admin's phone number (for texted codes). |
| `POST /v1/auth/logout` | auth · `handleLogout` | Signs out the session that owns the refresh token. |
| `POST /v1/auth/otp/nonce` | auth · `handleOTPNonce` | Gives the app a one-time number to bind its Play Integrity statement to. |
| `POST /v1/auth/otp/send` | auth · `handleSendOTP` | Texts a login code. |
| `POST /v1/auth/otp/verify` | auth · `handleVerifyOTP` | Checks the code and signs the person in, creating their account on first sign-in. |
| `POST /v1/auth/refresh` | auth · `handleRefresh` | Swaps a refresh token for a new token pair. |
| `GET /v1/sessions` | auth · `handleListSessions` | Lists the caller's signed-in devices for the app they are using. |
| `POST /v1/sessions/sign-out-everywhere` | auth · `handleSignOutEverywhere` | Signs out every other device of the caller (this one stays signed in). |
| `DELETE /v1/sessions/{id}` | auth · `handleRevokeSession` | Signs out one of the caller's own devices. |
| `POST /v1/me/booking-documents` | bookings · `uploadDocument` | Stores a paper for a booking the customer is about to make (multipart "file" and form field "kind"). |
| `DELETE /v1/me/booking-documents/{id}` | bookings · `deleteDocument` | Erases a paper the customer uploaded, unless a live booking still needs it. |
| `GET /v1/me/booking-documents/{id}/file` | bookings · `ownDocument` | Lets the customer open their own paper or the signed copy (recorded like any read). |
| `GET /v1/partner/bookings/{id}/documents` | bookings · `jobDocuments` | Lists a booking's papers for the business doing it. |
| `POST /v1/partner/bookings/{id}/documents` | bookings · `returnSignedCopy` | Stores the signed or finished paper the professional hands back (multipart "file"). |
| `GET /v1/partner/bookings/{id}/documents/{doc}` | bookings · `jobDocument` | Opens one of a booking's papers for the business, only while the booking is live. |
| `GET /v1/categories/{id}/products` | catalog · `categoryProducts` | Lists a category's products near the customer, sorted and filtered (package listing), with paid placements on the fir... |
| `GET /v1/categories/{id}/sorts` | catalog · `sortsPage` | the sorts and filters offered in a category near the customer, with live counts. |
| `GET /v1/products/{id}` | catalog · `productPage` | Returns one product with its specs, its variants and the sellers who deliver here. |
| `GET /v1/search` | catalog · `search` | Finds products near the customer by name or brand, forgiving typos and common Hinglish words (?q=). |
| `GET /v1/stores/{id}` | catalog · `storePage` | Returns a store's public details: name, rating, open now, licences and seller details. |
| `GET /v1/stores/{id}/products` | catalog · `storeProducts` | Lists a store's products on sale here (?category=, ?section= and the list parameters of package listing). |
| `GET /v1/experience` | experience · `start` | The single app start call. |
| `GET /v1/texts` | experience · `texts` | Returns the editable texts in one language (?lang=en\|hi\|mr, English when a translation is missing), with the pack's v... |
| `GET /.well-known/apple-app-site-association` | extras · `appleAssociation` | for universal links; 404 while unset. |
| `GET /.well-known/assetlinks.json` | extras · `assetLinks` | for Android app links; 404 while unset. |
| `GET /c/{slug}` | extras · `campaignLink` | a live or upcoming campaign. |
| `GET /p/{id}` | extras · `productLink` | name, first photo and the lowest live price ("from ₹X"). |
| `GET /s/{id}` | extras · `storeLink` |  |
| `GET /t/{token}` | extras · `sharePage` | a small server-made page of the shared trip, refreshing every 10 s, with no outside scripts. |
| `GET /v1/barcodes/{code}` | extras · `byCode` | a barcode's product, or 404. |
| `GET /v1/products/{id}/reviews` | extras · `reviews` | the star summary and a page of visible reviews (every review comes from a deliv... |
| `GET /v1/search/suggest` | extras · `suggest` | categories and brands, in-stock products near the point, then popular terms of the ... |
| `GET /v1/share/{token}` | extras · `publicShare` | (no sign-in). |
| `POST /v1/waitlist` | extras · `joinWaitlist` | {device, lat, lng}: only the ~1 km area (geohash-6) is kept, never the point; once per device and a... |
| `GET /v1/map/style` | maps · `style` | The MapLibre style for the apps (cached by phones for an hour; the ETag lets them check cheaply after that). |
| `GET /media/{key}` | media · `publicFile` | Serves public files from the local folder (development and staging; in production the CDN serves R2 directly and this... |
| `POST /v1/events` | merch · `events` | Takes a batch of up to 50 events. |
| `GET /v1/offers/zone` | merch · `zoneOffers` | every live deal near the customer, grouped by store, brand and category, with the deal... |
| `GET /v1/tags` | merch · `tagSearch` | Autocompletes active tags (?q=mon) the customer may see (?lat=&lng=). |
| `GET /v1/tags/trending` | merch · `trendingTags` | Lists the tags searched and added most in the last 7 days (?lat=&lng=). |
| `GET /v1/tags/{slug}` | merch · `tagPage` | A tag's landing page: the tag and the first page of products. |
| `GET /v1/tags/{slug}/products` | merch · `tagProducts` | Pages through a tag's products (sorts and filters of package listing). |
| `POST /v1/crash` | ops · `crash` | Records one app crash (no sign-in needed: an app can crash before it). |
| `POST /v1/society-carts/{code}/lines` | orders · `societyLines` | {items:[{offer_id, qty}]}: the caller's own lines are replaced by these (qty 0 remove... |
| `GET /v1/partner/khata` | partnerapp · `khataList` | The open totals per customer and the last 200 entries (open first). |
| `POST /v1/partner/khata` | partnerapp · `khataAdd` | Records an amount on credit (optionally for one of the shop's orders). |
| `POST /v1/partner/khata/{id}/settle` | partnerapp · `khataSettle` | Marks an entry as paid back. |
| `POST /v1/dev/payments/{reference}/pay` | payments · `fakePay` | Confirms a payment in the fake payments mode (tests and staging). |
| `GET /v1/pay/razorpay/{ref}` | payments · `checkoutOpen` | Shows the pay button for a signed link. |
| `GET /v1/pay/razorpay/{ref}/done` | payments · `checkoutDone` | Where Razorpay sends the browser back: POST with the signed payment on success, or a GET (cancel_url) / POST with err... |
| `POST /v1/pay/razorpay/{ref}/done` | payments · `checkoutDone_2` | Where Razorpay sends the browser back: POST with the signed payment on success, or a GET (cancel_url) / POST with err... |
| `GET /v1/pay/zoho/{ref}` | payments · `zohoOpen` | Shows the Zoho pay page for a signed link (a new payment session each time it opens). |
| `POST /v1/pay/zoho/{ref}/done` | payments · `zohoDone` | Where the page posts Zoho's payment id after the widget says paid. |
| `GET /v1/cities` | places · `publicCities` | Lists the served cities (for the apps' location screen and store sign-up). |
| `GET /v1/coupons` | promo · `listedCoupons` | the coupons the admin listed that are on now, for the city at the point and not used up. |
| `GET /v1/directory/{key}` | services · `directory` | Lists the businesses of a directory_lead_gen service near a point (?lat=&lng=), with their public contact for Call an... |
| `POST /v1/directory/{key}/stores/{id}/lead` | services · `directoryLead` | Counts one tap on Call or WhatsApp (?channel=call\|whatsapp) for the business's report. |
| `GET /v1/services` | services · `visible` | "which service tabs show here?" (?lat=&lng=). |
| `GET /v1/services/visible` | services · `visible_2` | "which service tabs show here?" (?lat=&lng=). |
| `POST /v1/signals` | signals · `ingest` | 1 to 100 events, checked, scrubbed and copied in one batch. |
| `POST /v1/discovery/hydrate` | studio · `hydrateRoute` | one result per ref, in the same order. |
| `GET /v1/screens/{slug}` | studio · `screen` |  |
| `POST /v1/slots/resolve` | studio · `resolveSlot` |  |
| `GET /v1/stores/{store_id}/screens/{slug}` | studio · `storeScreen` |  |
| `GET /v1/support/contacts` | support · `contacts` | Are the support and grievance officer details every app shows (no sign-in needed). |
| `GET /v1/updates/assets/{key}` | updates · `asset` | a file of an update, cached for good. |
| `GET /v1/updates/{app}` | updates · `manifest` | (Expo Updates protocol v1). |

## Webhooks (called by Telegram, Zoho, WhatsApp, banks) (6)

| Route | Package · handler | What it does |
|---|---|---|
| `GET /v1/webhooks/whatsapp` | notify · `whatsappVerify` | Meta's webhook check (hub.challenge) when the verify token matches. |
| `POST /v1/webhooks/whatsapp` | notify · `whatsappStatus` | Records delivery statuses from Meta. |
| `POST /v1/webhooks/bank` | payments · `bankCallback` | The signed payment notice for the platform's UPI ID. |
| `POST /v1/webhooks/razorpay` | payments · `razorpayWebhook` | Razorpay's server-to-server events: signature over the raw body, each event id once, the amount checked against our o... |
| `POST /v1/webhooks/zoho` | payments · `zohoWebhook` | Zoho's events: signature over "<t>.<raw body>", each event once, and the payment read back from Zoho before anything ... |
| `POST /v1/webhooks/telegram` | telegram · `webhook` | Receives updates from Telegram: POST /v1/webhooks/telegram with Telegram's secret token header (set when the webhook ... |

## Internal (private network only) (3)

| Route | Package · handler | What it does |
|---|---|---|
| `GET /v1/internal/forecast/history` | aiops · `history` | Gives the forecast service one page of stores (?after=<store id>&days=180): for each active item, its daily sales (on... |
| `POST /v1/internal/forecast/results` | aiops · `results` | Saves a batch of forecasts (the newest per store item replaces the older one). |
| `POST /v1/internal/synthetic/session` | aiops · `syntheticSession` | Signs in the hidden test customer for Sentinel's order journey (MASTER_PROMPT 5.13 addition 3) and returns the hidden... |
