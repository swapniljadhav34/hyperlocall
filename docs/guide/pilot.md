# Pilot app (riders and drivers)

**Who uses it:** pilots, the people who carry orders, parcels, returns and scrap. They ride bicycles,
motorbikes, three-wheelers or mini trucks. A **pro** pilot (a higher tier) may carry high-value goods.

**Folder:** `mobile/apps/pilot/lib/`. Screens in `screens/`, pages in `router.dart`, Hindi and
Marathi in `l10n/pilot_texts.dart`, live location sending in `location.dart`, shared state in
`state.dart`.

**How pilots earn:** the customer pays the delivery fee and tip **straight to the pilot** at the door
(cash or the pilot's own UPI ID). When a shop offers free delivery, the shop pays the pilot at pickup.
HyperLocall never pays pilots; it takes a small dispatch fee from the pilot's **tokens** (prepaid
credits) when a job is delivered.

---

## 1. Joining

- **What:** sign in with a Telegram code (same as every app), then: vehicles, documents for each
  vehicle class (licence, RC, insurance), short training, home zone. **Submit**; the HyperLocall team
  checks the documents and approves in the console.
- **Example:** Ravi signs in, adds his Activa (MH12 AB 1234), uploads his licence and RC, finishes
  training, picks the Kothrud zone and submits. Approved the same day.
- **Screen:** `screens/start.dart` (`PilotSignIn`, `JoinScreen`)
- **Server:** `/v1/pilot/me`, `/vehicles`, `/documents`, `/training/complete`, `/zones`, `/submit` →
  `server/internal/pilots/pilots.go`; documents are sealed in `server/internal/vault/`

## 2. Duty tab: going online and taking jobs

- **What:**
  - **Go online** (needs location on). The app sends the location every few seconds while on duty.
  - **Job offers** arrive one pilot at a time (push, live update, Telegram when push did not reach).
    Each offer shows the service, what the pilot earns, where to go, the tokens it uses and the real
    seconds left. **Accept** or **Decline**.
  - **Busy areas** card: where orders came from in the last half hour (counts only), so a waiting
    pilot can move closer.
  - **Phone check** once a day (Play Integrity). For directly shared APKs it only warns.
- **Example:** Ravi goes online at 6 pm. An offer: "Grocery · earn ₹25 · Shree Kirana 0.8 km ·
  28 s left". He accepts; ₹2 of tokens go on hold.
- **Screen:** `screens/duty.dart` (`DutyScreen`, `OfferCard`, `DemandCard`), `location.dart`
- **Server:** `POST /v1/pilot/status` → `pilots/pilots.go`; `GET /v1/pilot/offers`,
  `POST /v1/pilot/offers/{id}/accept|decline` → `server/internal/delivery/jobs.go`; who is offered a
  job is decided in `server/internal/dispatch/`; `POST /v1/pilot/location`, `/device-check` →
  `delivery/location.go`; `GET /v1/pilot/demand` → `delivery/demand.go`
- **Too few tokens:** the accept is refused with "Top up tokens".

## 3. Doing a job

- **What:** the job screen shows the road route (from our own OSRM), the shop, then the customer.
  1. At the shop: enter the shop's **pickup code** → **Picked up**.
  2. At the door: collect what is due (cash or UPI for "pay at door" orders, plus the pilot's fee),
     then enter the customer's **delivery code** → **Delivered**. The tokens on hold are used now.
  3. Customer refuses or is not there: **Refused** → take it back to the shop (**back at store**).
     The shop owes the pilot the trip-back pay. If the admin switched the door charge on, the pilot
     is owed that too: by the shop when the customer had paid in advance, by the customer otherwise
     (shown in Money as "Order refused at the door").
  - Parcels can have up to 3 stops (`stops/{seq}`).
  - Calls and chat go through the app; phone numbers are never shown.
  - **SOS** tells HyperLocall and the pilot's safety contacts.
- **Example:** Ravi reaches Asha's gate, she reads out 5821, Ravi types it, collects ₹25 by UPI to
  his own ID, taps **Delivered**.
- **Screen:** `screens/job.dart` (`JobScreen`)
- **Server:** `/v1/pilot/jobs/{id}/pickup`, `/collect`, `/deliver`, `/refused`, `/stops/{seq}`,
  `/back-at-store` → `server/internal/delivery/jobs.go`; `GET /v1/pilot/jobs/{id}/route` →
  `delivery/pilot_view.go`; `POST /v1/pilot/sos` → `delivery/sos.go`

## 4. Returns and planned routes

| Function | What it does | Screen | Server |
|---|---|---|---|
| Return pickups | Pick up a returned item from a customer and hand it to the shop (handover code) | `screens/returns.dart` (`ReturnLegScreen`) | `/v1/pilot/returns/*`, `/jobs/{id}/rto*` → `server/internal/delivery/returns.go` |
| Planned routes | Plan a trip (for example a regular run) and cancel it | `screens/routes.dart` (`RoutesScreen`) | `/v1/pilot/trips*` → `delivery/jobs.go` |
| Shifts | Book next week's shift slots in the home zone | `screens/me.dart` (`ShiftsScreen`) | `/v1/pilot/shift-slots*` → `pilots/pilots.go` |

## 5. Money tab

| Function | What it does | Example | Screen | Server |
|---|---|---|---|---|
| Cash in hand | Cash collected for shops, by shop, against the cash limit; record handing it over | ₹540 for Shree Kirana | `screens/money.dart` | `GET /v1/pilot/cash`, `POST /v1/pilot/cash/deposits` → `server/internal/delivery/cash.go` |
| Money owed to me | Dues from shops or customers (free-delivery fee, cancelled ride); mark received | Shree Kirana owes ₹25 | `screens/money.dart` | `/v1/pilot/direct-dues*` → `server/internal/pilotdues/` |
| Tokens | Balance and top-up (paid to the platform UPI ID) | Top up ₹200 | `screens/tokens.dart` | `/v1/pilot/credits*` → `server/internal/payments/http.go` |
| Your pay | The pilot's own fee terms (read-only) | Dispatch fee ₹2 per job | `screens/pay_terms.dart` | `GET /v1/pilot/terms` → `server/internal/pricecfg/terms.go` |
| Invoices | HyperLocall's fee invoices | November PDF | `screens/money.dart` | `/v1/pilot/invoices*` → `server/internal/settle/tax.go` |

## 6. Me tab

| Function | What it does | Screen | Server |
|---|---|---|---|
| Profile and documents | Vehicles, documents, tier | `screens/me.dart` (`MeScreen`) | `/v1/pilot/me` → `pilots/pilots.go` |
| Payout UPI ID | Where shops and customers pay the pilot; changing it needs a Telegram code | `screens/me.dart` | `POST /v1/pilot/payout-upi/code`, `PUT /v1/pilot/payout-upi` → `pilots/pilots.go`; `PUT /v1/pilot/collect-upi` → `pilotdues/` |
| Shifts | See and book slots | `screens/me.dart` (`ShiftsScreen`) | `/v1/pilot/shift-slots*` |

---

## Changing the pilot app: quick pointers

- How often the location is sent and the "location needed" message: `location.dart`, `screens/duty.dart`.
- How long a pilot has to answer an offer and who is asked first: console settings (group
  "Dispatch") and `server/internal/dispatch/`.
- Texts: the screen file plus `l10n/pilot_texts.dart`.
- Full steps: [editing-and-updating.md](editing-and-updating.md).
