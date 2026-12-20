package dispatch

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/db"
	"hyperlocall/internal/geo"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/jobs"
	"hyperlocall/internal/ledger"
	"hyperlocall/internal/orders"
	"hyperlocall/internal/partners"
	"hyperlocall/internal/pilotdues"
	"hyperlocall/internal/pricing"
	"hyperlocall/internal/tokens"
)

// ErrOfferGone is returned when a pilot answers an offer that was already answered, expired or
// withdrawn.
var ErrOfferGone = httpx.Conflict("offer_gone", "This offer is no longer open.")

// Accept is a pilot taking an offer. Everything is checked again inside one transaction: the
// offer is still open, the order still needs a pilot (and a pro pilot if it is pro-only), the cash
// limit and the one-instant-job rule still hold. Returns the order id.
func (s *Service) Accept(ctx context.Context, pilotID, offerID string) (string, error) {
	var orderID, tier string
	var tripID *string
	var payout int64
	err := db.WithTx(ctx, s.Pool, func(tx pgx.Tx) error {
		var status string
		var open bool
		err := tx.QueryRow(ctx, `SELECT order_id::text, trip_id::text, tier, payout_paise, status, expires_at > now()
			FROM dispatch_offers WHERE id::text = $1 AND pilot_id::text = $2 FOR UPDATE`, offerID, pilotID).
			Scan(&orderID, &tripID, &tier, &payout, &status, &open)
		if db.IsNoRows(err) {
			return httpx.NotFound("Offer not found.")
		}
		if err != nil {
			return err
		}
		if status != "offered" || !open {
			return ErrOfferGone
		}
		j, err := loadJob(ctx, tx, orderID)
		if err != nil {
			return err
		}
		if err := s.stillAllowed(ctx, tx, j, pilotID); err != nil {
			return err
		}
		if err := s.holdTokens(ctx, tx, j, pilotID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE dispatch_offers SET status = 'accepted', responded_at = now() WHERE id::text = $1`, offerID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE pilots SET offers_accepted = offers_accepted + 1 WHERE user_id::text = $1`, pilotID); err != nil {
			return err
		}
		return s.assign(ctx, tx, j, pilotID, tripID, payout-j.Tip)
	})
	if err != nil {
		return "", err
	}
	s.publishAssigned(ctx, orderID, pilotID)
	return orderID, nil
}

// OverCashLimit reports whether a pilot holding heldPaise may not take a job with cashPaise to
// collect: cash jobs stop once the cash held plus the job's cash would pass the limit.
func OverCashLimit(heldPaise, cashPaise, limitPaise int64) bool {
	return cashPaise > 0 && heldPaise+cashPaise > limitPaise
}

// stillAllowed repeats, at the moment of accepting, the checks that may have changed since the offer:
// the cash limit (cash held plus cash still to collect on assigned orders) and one live instant job
// per pilot.
func (s *Service) stillAllowed(ctx context.Context, tx pgx.Tx, j *job, pilotID string) error {
	var held int64
	var instantBusy bool
	// The pilot's row is locked first, so two accepts by the same pilot at the same moment run one
	// after the other and cannot both pass the cash limit or both use the same tokens.
	if err := tx.QueryRow(ctx, `SELECT `+pilotCashSQL+`,
		EXISTS (SELECT 1 FROM orders o WHERE o.pilot_id = p.user_id AND o.tier = 'instant' AND o.status IN `+activeStatuses+`)
		FROM pilots p WHERE p.user_id::text = $1 FOR UPDATE OF p`, pilotID).
		Scan(&held, &instantBusy); err != nil {
		return err
	}
	if OverCashLimit(held, j.cashToCollect(), s.Settings.Int("pilots.cash_limit_paise")) {
		return httpx.Conflict("cash_limit", "Cash limit reached. Deposit the cash you hold to take cash orders.")
	}
	if instantBusy {
		return httpx.Conflict("instant_busy", "Finish your instant delivery first.")
	}
	if j.Tier == "instant" {
		var busy bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM orders o WHERE o.pilot_id::text = $1 AND o.status IN `+activeStatuses+`)`, pilotID).Scan(&busy); err != nil {
			return err
		}
		if busy {
			return httpx.Conflict("instant_busy", "An instant delivery needs a free pilot.")
		}
	}
	return nil
}

// holdTokens puts the job's tokens on hold for this pilot: the distance token fee for their vehicle
// and, for a directly paid ride, the section 9(5) GST on it (package tokens). It locks the pilot's row.
func (s *Service) holdTokens(ctx context.Context, tx pgx.Tx, j *job, pilotID string) error {
	var vehicle string
	var own []byte
	if err := tx.QueryRow(ctx, `SELECT vehicle_class, token_fee FROM pilots WHERE user_id::text = $1`, pilotID).Scan(&vehicle, &own); err != nil {
		return err
	}
	fee := s.pilotFee(ctx, j, vehicle, own)
	return tokens.HoldPilot(ctx, tx, j.ID, pilotID, fee, s.rideGST(j)+s.feeGST(ctx, fee), s.Settings.Int("pilots.min_credit_paise"))
}

// pilotFee is the pilot's token fee for a job on vehicle: the admin's distance bands for the
// vehicle (or the pilot's own terms), 0 for a return leg. The old flat fee is used only while no
// bands are set and the admin switch pilots.legacy_flat_fee is on.
func (s *Service) pilotFee(ctx context.Context, j *job, vehicle string, own []byte) int64 {
	if vehicle == "" {
		vehicle = "bike"
	}
	cfg, _, err := s.Pricing.Current(ctx)
	if err != nil {
		cfg = nil
	}
	if len(own) > 0 {
		var df pricing.DistanceFee
		if json.Unmarshal(own, &df) == nil && len(df.Slabs) > 0 {
			return pricing.PilotTokenFee(&pricing.Config{PilotTokenFee: map[string]pricing.DistanceFee{vehicle: df}}, vehicle, j.DistanceM, j.Kind == "return")
		}
	}
	if cfg != nil && pricing.HasPilotTokenFee(cfg, vehicle) {
		return pricing.PilotTokenFee(cfg, vehicle, j.DistanceM, j.Kind == "return")
	}
	if s.Settings.Bool("pilots.legacy_flat_fee") {
		return max(s.Settings.Int("pilots.token_fee_paise"), 0)
	}
	return 0
}

// feeGST is the GST added on top of a token fee (pricing config tax.token_fee_gst_bp, CA) when it is
// charged at use (setting tax.token_gst_at).
func (s *Service) feeGST(ctx context.Context, fee int64) int64 {
	if fee <= 0 || s.Settings.Text("tax.token_gst_at") == "topup" {
		return 0
	}
	cfg, _, err := s.Pricing.Current(ctx)
	if err != nil {
		return 0
	}
	return pricing.TokenFeeGST(cfg, fee)
}

// rideGST is the section 9(5) GST HyperLocall owes on a directly paid ride (rounded half up), taken
// from the pilot's tokens. 0 when HyperLocall pays the pilot itself. (CA)
func (s *Service) rideGST(j *job) int64 {
	if !j.Direct || j.DirectFare <= 0 {
		return 0
	}
	return (j.DirectFare*s.Settings.Int("pilots.ride_gst_bp") + 5_000) / 10_000
}

// jobTokens is the most a job may take from a pilot's tokens on vehicle ("" = the job's own vehicle
// or a bike): the distance token fee with its GST plus the ride's GST.
func (s *Service) jobTokens(j *job, vehicle string) int64 {
	if vehicle == "" {
		vehicle = j.Vehicle
	}
	fee := s.pilotFee(context.Background(), j, vehicle, nil)
	return fee + s.feeGST(context.Background(), fee) + s.rideGST(j)
}

// OfferTokens is the most an offered order will take from the pilot's tokens if they accept and
// deliver it (the dispatch fee plus a directly paid ride's GST), shown on the offer card. A pilot
// fee coupon may lower it on accept; it never rises.
func (s *Service) OfferTokens(ctx context.Context, q db.Querier, orderID string) (int64, error) {
	j, err := loadJob(ctx, q, orderID)
	if err != nil {
		return 0, err
	}
	return s.jobTokens(j, ""), nil
}

// OfferMoney is what an offered job pays a pilot on vehicle and what it costs in tokens, shown
// before they accept (G2): earn = pay + rain + known tip; fee = token fee + GST.
// pilotID is the pilot asking: their own pay terms apply.
func (s *Service) OfferMoney(ctx context.Context, q db.Querier, orderID, pilotID, vehicle string) (earn, fee int64, kind string, err error) {
	j, err := loadJob(ctx, q, orderID)
	if err != nil {
		return 0, 0, "", err
	}
	earn = j.Tip
	if j.Direct {
		earn += j.DirectFare
	} else if cfg, _, cerr := s.Pricing.Current(ctx); cerr == nil {
		pt, terr := newPayTerms(ctx, q).of(pilotID)
		if terr != nil {
			return 0, 0, "", terr
		}
		earn += pricing.PilotPay(cfg, vehicle, pt, pricing.PayInput{DistanceM: j.DistanceM, Rain: j.Rain, Surge: j.Surge})
	}
	return earn, s.jobTokens(j, vehicle), j.Kind, nil
}

// assign gives the order to the pilot (orders.AssignPilot refuses a standard pilot for a pro-only
// order) and puts it on a trip: the offered trip, or a new live trip from the pilot's position
// through the store to the drop. pay is the pilot's pay without the tip.
func (s *Service) assign(ctx context.Context, tx pgx.Tx, j *job, pilotID string, tripID *string, pay int64) error {
	if err := orders.AssignPilot(ctx, tx, j.ID, pilotID); err != nil {
		return err
	}
	trip := ""
	if tripID != nil {
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT status IN ('planned','active') AND used_orders < capacity_orders AND pilot_id::text = $2
			FROM trips WHERE id::text = $1 FOR UPDATE`, *tripID, pilotID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return httpx.Conflict("trip_full", "This trip cannot take another order.")
		}
		trip = *tripID
	} else {
		path := []geo.LatLng{}
		if s.Tracking != nil {
			if loc, _ := s.Tracking.Get(ctx, pilotID); loc != nil {
				path = append(path, geo.LatLng{Lat: loc.Lat, Lng: loc.Lng})
			}
		}
		path = append(path, j.Pickup, j.Drop)
		line, err := geo.WKTLine(path)
		if err != nil {
			return err
		}
		now := time.Now()
		arrive := j.WindowEnd.Add(time.Hour)
		if arrive.Before(now.Add(time.Hour)) {
			arrive = now.Add(time.Hour)
		}
		if latest := now.Add(16 * time.Hour); arrive.After(latest) {
			arrive = latest
		}
		if err := tx.QueryRow(ctx, `INSERT INTO trips (pilot_id, kind, status, path, path_polyline, depart_at, arrive_by, capacity_orders)
			VALUES ($1, 'live', 'active', $2::geography, $3, $4, $5, 3) RETURNING id::text`,
			pilotID, line, geo.EncodePolyline(path), now, arrive).Scan(&trip); err != nil {
			return err
		}
	}
	// The two stops, placed along the road, then the whole trip put in riding order.
	if _, err := tx.Exec(ctx, `INSERT INTO trip_stops (trip_id, order_id, kind, seq, along)
		SELECT t.id, $2::uuid, k.kind, 0, ST_LineLocatePoint(t.path::geometry, ST_SetSRID(ST_MakePoint(k.lng, k.lat), 4326))
		FROM trips t, (VALUES ('pickup', $3::float8, $4::float8), ('drop', $5::float8, $6::float8)) AS k(kind, lat, lng)
		WHERE t.id::text = $1`, trip, j.ID, j.Pickup.Lat, j.Pickup.Lng, j.Drop.Lat, j.Drop.Lng); err != nil {
		return err
	}
	if err := resequence(ctx, tx, trip); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE trips SET used_orders = used_orders + 1, status = CASE WHEN kind = 'live' THEN 'active' ELSE status END
		WHERE id::text = $1`, trip); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE orders SET trip_id = $2, pilot_pay_paise = $3, pilot_assigned_at = now(), dispatch_failed_at = NULL WHERE id::text = $1`,
		j.ID, trip, max(pay, 0))
	return err
}

// resequence numbers a trip's open stops in riding order: by where they lie along the road, a
// pickup before a drop at the same spot.
func resequence(ctx context.Context, tx pgx.Tx, tripID string) error {
	_, err := tx.Exec(ctx, `UPDATE trip_stops ts SET seq = r.n FROM (
			SELECT id, row_number() OVER (ORDER BY along, CASE kind WHEN 'pickup' THEN 0 ELSE 1 END, id) AS n
			FROM trip_stops WHERE trip_id::text = $1) r
		WHERE ts.id = r.id`, tripID)
	return err
}

// publishAssigned tells the customer and the store who is coming: first name, vehicle and the pro
// badge. Never a phone number (calls go through the app).
func (s *Service) publishAssigned(ctx context.Context, orderID, pilotID string) {
	var name, vehicle, tier, storeID string
	if err := s.Pool.QueryRow(ctx, `SELECT split_part(p.name, ' ', 1), p.vehicle_class, p.tier, coalesce(o.store_id::text, '') FROM pilots p, orders o
		WHERE p.user_id::text = $1 AND o.id::text = $2`, pilotID, orderID).Scan(&name, &vehicle, &tier, &storeID); err != nil {
		return
	}
	data := map[string]any{"order_id": orderID, "pilot": map[string]any{"first_name": name, "vehicle": vehicle, "pro": tier == "pro"}}
	s.RT.Publish(ctx, "order:"+orderID, "pilot.assigned", data)
	if storeID != "" {
		s.RT.Publish(ctx, "store:"+storeID, "pilot.assigned", data)
	}
}

// Decline is a pilot saying no; the next pilot is asked at once.
func (s *Service) Decline(ctx context.Context, pilotID, offerID string) error {
	return db.WithTx(ctx, s.Pool, func(tx pgx.Tx) error {
		var orderID string
		var round int
		err := tx.QueryRow(ctx, `UPDATE dispatch_offers SET status = 'declined', responded_at = now()
			WHERE id::text = $1 AND pilot_id::text = $2 AND status = 'offered'
			RETURNING order_id::text, (SELECT count(*) FROM dispatch_offers d WHERE d.order_id = dispatch_offers.order_id)::int`, offerID, pilotID).
			Scan(&orderID, &round)
		if db.IsNoRows(err) {
			return ErrOfferGone
		}
		if err != nil {
			return err
		}
		return kick(ctx, tx, orderID, round, "after:"+offerID, 0)
	})
}

// AdminAssign gives an order to a chosen pilot by hand (ops). A standard pilot is refused for a
// pro-only order (orders.AssignPilot). Any open offer is withdrawn.
func (s *Service) AdminAssign(ctx context.Context, tx pgx.Tx, orderID, pilotID string) error {
	j, err := loadJob(ctx, tx, orderID)
	if db.IsNoRows(err) {
		return httpx.NotFound("Order not found.")
	}
	if err != nil {
		return err
	}
	var vehicle string
	err = tx.QueryRow(ctx, `SELECT vehicle_class FROM pilots WHERE user_id::text = $1 AND onboarding = 'approved'`, pilotID).Scan(&vehicle)
	if db.IsNoRows(err) {
		return httpx.Unprocessable("pilot_not_approved", "Choose an approved pilot.")
	}
	if err != nil {
		return err
	}
	if pilotID == j.UserID {
		return httpx.Unprocessable("own_order", "A pilot cannot deliver their own order.")
	}
	// Ops cannot bypass the cash limit either: a pilot holding too much cash gets no cash order
	// until they deposit.
	if cash := j.cashToCollect(); cash > 0 {
		var held int64
		if err := tx.QueryRow(ctx, `SELECT `+pilotCashSQL+` FROM pilots p WHERE p.user_id::text = $1 FOR UPDATE OF p`, pilotID).Scan(&held); err != nil {
			return err
		}
		if OverCashLimit(held, cash, s.Settings.Int("pilots.cash_limit_paise")) {
			return httpx.Conflict("cash_limit", "This pilot holds too much cash for a cash order. They must deposit first.")
		}
	}
	cfg, _, err := s.Pricing.Current(ctx)
	if err != nil {
		return err
	}
	pt, err := newPayTerms(ctx, tx).of(pilotID)
	if err != nil {
		return err
	}
	pay := s.payFor(cfg, pt, j, candidate{PilotID: pilotID, Vehicle: vehicle, Tier: TierAdmin})
	// A hand-picked pilot needs tokens like anyone else: ops cannot bypass the cut-off.
	if err := s.holdTokens(ctx, tx, j, pilotID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE dispatch_offers SET status = 'withdrawn', responded_at = now() WHERE order_id::text = $1 AND status = 'offered'`, orderID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO dispatch_offers (order_id, pilot_id, tier, status, payout_paise, expires_at, responded_at)
		VALUES ($1, $2, 'admin', 'accepted', $3, now(), now())
		ON CONFLICT (order_id, pilot_id) DO UPDATE SET tier = 'admin', status = 'accepted', payout_paise = EXCLUDED.payout_paise, responded_at = now()`,
		orderID, pilotID, pay+j.Tip); err != nil {
		return err
	}
	return s.assign(ctx, tx, j, pilotID, nil, pay)
}

// ---------------------------------------------------------------- reacting to order changes

// onStatus runs for every order status change (queued by package orders in the same
// transaction): live updates to the apps, the start of the pilot search, and clean-up on cancel.
// Only goods and parcels travel with a pilot; bookings and scrap pickups are done by the business
// itself, so they get live updates but no pilot search.
func (s *Service) onStatus(ctx context.Context, raw json.RawMessage) error {
	var c orders.StatusChange
	if err := json.Unmarshal(raw, &c); err != nil {
		return jobs.Permanent(err)
	}
	var storeID, kind string
	var pilotID *string
	err := s.Pool.QueryRow(ctx, `SELECT coalesce(store_id::text, ''), kind, pilot_id::text FROM orders WHERE id::text = $1`, c.OrderID).Scan(&storeID, &kind, &pilotID)
	if db.IsNoRows(err) {
		return jobs.Permanent(err)
	}
	if err != nil {
		return err
	}
	if kind == orders.KindGoods || kind == orders.KindParcel {
		switch c.To {
		case "accepted":
			// The search starts when the store accepts, so the pilot rides over while it packs.
			if err := kick(ctx, s.Pool, c.OrderID, 0, "start", 0); err != nil {
				return err
			}
		case "ready":
			// Packed: look again now in case an earlier round found nobody.
			if err := kick(ctx, s.Pool, c.OrderID, 0, "ready", 0); err != nil {
				return err
			}
		case "cancelled":
			if err := s.cancelled(ctx, c.OrderID); err != nil {
				return err
			}
		}
	}
	data := map[string]any{"order_id": c.OrderID, "status": c.To}
	s.RT.Publish(ctx, "order:"+c.OrderID, "order.status", data)
	if storeID != "" {
		s.RT.Publish(ctx, "store:"+storeID, "order.status", data)
		if c.To == "placed" {
			s.RT.Publish(ctx, "store:"+storeID, "order.new", data)
		}
	}
	if pilotID != nil {
		s.RT.Publish(ctx, "pilot:"+*pilotID, "order.status", data)
	}
	if s.AfterStatus != nil {
		return s.AfterStatus(ctx, raw)
	}
	return nil
}

// Ledger memos used to keep pilot pay postings to once per order.
const (
	memoPilotPay      = "pilot pay"
	memoCancelLegPay  = "cancelled trip pay"
	memoReturnTripPay = "pilot pay: refused order taken back"
	// memoPlatformFreeDelivery is HyperLocall paying the pilot a delivery fee it made free.
	memoPlatformFreeDelivery = "pilot pay: HyperLocall free delivery"
)

// paid reports whether a pilot-pay posting with this memo exists for the order.
func paid(ctx context.Context, q db.Querier, orderID, memo string) (bool, error) {
	var yes bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM ledger_entries WHERE order_id::text = $1 AND memo = $2)`, orderID, memo).Scan(&yes)
	return yes, err
}

// cancelled withdraws open offers and, when a pilot was already riding to the store, frees their
// trip and pays them for the leg ridden (from the store's dues when the store cancelled, otherwise
// by the platform; 5.16.6). Safe to run twice.
func (s *Service) cancelled(ctx context.Context, orderID string) error {
	var withdrawn []string
	var pilotID *string
	err := db.WithTx(ctx, s.Pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `UPDATE dispatch_offers SET status = 'withdrawn', responded_at = now()
			WHERE order_id::text = $1 AND status = 'offered' RETURNING pilot_id::text`, orderID)
		if err != nil {
			return err
		}
		if withdrawn, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
			return err
		}
		var tripID *string
		var storeID, by string
		if err := tx.QueryRow(ctx, `SELECT pilot_id::text, trip_id::text, coalesce(store_id::text, ''), cancelled_by FROM orders WHERE id::text = $1 FOR UPDATE`, orderID).
			Scan(&pilotID, &tripID, &storeID, &by); err != nil {
			return err
		}
		if pilotID == nil {
			return nil
		}
		if done, err := paid(ctx, tx, orderID, memoCancelLegPay); err != nil || done {
			return err
		}
		if tripID != nil {
			if _, err := tx.Exec(ctx, `UPDATE trip_stops SET done_at = now() WHERE trip_id::text = $1 AND order_id::text = $2 AND done_at IS NULL`, *tripID, orderID); err != nil {
				return err
			}
			if err := closeTripIfEmpty(ctx, tx, *tripID, true); err != nil {
				return err
			}
		}
		pay := s.Settings.Int("pilots.cancel_leg_pay_paise")
		var direct bool
		if err := tx.QueryRow(ctx, `SELECT direct_pilot_pay FROM orders WHERE id::text = $1`, orderID).Scan(&direct); err != nil {
			return err
		}
		if direct {
			// HyperLocall pays no pilot: the canceller does (T46). A store that cancels owes the pilot
			// the ride; a customer's charge is recorded by package orders; a platform cancel pays nothing.
			if by == orders.CauseStore && storeID != "" {
				return pilotdues.Owe(ctx, tx, orderID, *pilotID, pilotdues.PayerStore, storeID, pilotdues.ReasonCancelledRide, pay)
			}
			return nil
		}
		payer := ledger.ExpenseDelivery
		if by == orders.CauseStore && storeID != "" {
			payer = ledger.StoreDues(storeID)
		}
		if _, err := ledger.Post(ctx, tx, orderID, ledger.Entry{Account: payer, AmountPaise: pay, Memo: memoCancelLegPay},
			ledger.Entry{Account: ledger.PilotPayable(*pilotID), AmountPaise: -pay, Memo: memoCancelLegPay}); err != nil {
			return err
		}
		if payer != ledger.ExpenseDelivery {
			return partners.RefreshCanSell(ctx, tx, storeID)
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, p := range withdrawn {
		s.RT.Publish(ctx, "pilot:"+p, "offer.withdrawn", map[string]any{"order_id": orderID})
	}
	if pilotID != nil {
		s.RT.Publish(ctx, "pilot:"+*pilotID, "job.cancelled", map[string]any{"order_id": orderID,
			"message": "The order was cancelled. You are paid for the ride so far."})
	}
	return nil
}

// closeTripIfEmpty frees one order's place on a trip and ends a live trip with nothing left on it.
func closeTripIfEmpty(ctx context.Context, tx pgx.Tx, tripID string, freePlace bool) error {
	if freePlace {
		if _, err := tx.Exec(ctx, `UPDATE trips SET used_orders = greatest(used_orders - 1, 0) WHERE id::text = $1`, tripID); err != nil {
			return err
		}
	}
	_, err := tx.Exec(ctx, `UPDATE trips SET status = 'done' WHERE id::text = $1 AND kind = 'live' AND status = 'active'
		AND NOT EXISTS (SELECT 1 FROM trip_stops WHERE trip_id = trips.id AND done_at IS NULL)`, tripID)
	return err
}

// PickedUp marks the order's pickup stop done (called inside the pickup's transaction). With direct
// pilot pay and a delivery fee the store waived (store-funded free delivery), the store owes the
// pilot that fee now, at pickup.
func PickedUp(ctx context.Context, tx pgx.Tx, orderID string) error {
	var pilotID *string
	var storeID string
	var direct bool
	var byStore int64
	if err := tx.QueryRow(ctx, `SELECT pilot_id::text, coalesce(store_id::text, ''), direct_pilot_pay, pilot_by_store_paise FROM orders WHERE id::text = $1`, orderID).
		Scan(&pilotID, &storeID, &direct, &byStore); err != nil {
		return err
	}
	if direct && pilotID != nil && storeID != "" {
		if err := pilotdues.Owe(ctx, tx, orderID, *pilotID, pilotdues.PayerStore, storeID, pilotdues.ReasonFreeDelivery, byStore); err != nil {
			return err
		}
	}
	_, err := tx.Exec(ctx, `UPDATE trip_stops SET done_at = now() FROM orders o
		WHERE o.id::text = $1 AND trip_stops.trip_id = o.trip_id AND trip_stops.order_id = o.id AND trip_stops.kind = 'pickup' AND trip_stops.done_at IS NULL`, orderID)
	return err
}

// Delivered pays the pilot for a delivered order (the platform's delivery cost; the tip is posted by
// package settle), takes the job's held tokens, and closes the drop stop. With direct pilot pay the
// customer paid the pilot at the door, so nothing is posted for the pilot's pay. It runs inside the
// delivery's transaction, once (the order's status change to delivered happens only once).
func Delivered(ctx context.Context, tx pgx.Tx, orderID string) error {
	var pilotID, tripID *string
	var pay int64
	var direct bool
	if err := tx.QueryRow(ctx, `SELECT pilot_id::text, trip_id::text, pilot_pay_paise, direct_pilot_pay FROM orders WHERE id::text = $1`, orderID).
		Scan(&pilotID, &tripID, &pay, &direct); err != nil {
		return err
	}
	if pilotID == nil {
		return nil
	}
	if !direct {
		if done, err := paid(ctx, tx, orderID, memoPilotPay); err != nil || done {
			return err
		}
		if _, err := ledger.Post(ctx, tx, orderID, ledger.Entry{Account: ledger.ExpenseDelivery, AmountPaise: pay, Memo: memoPilotPay},
			ledger.Entry{Account: ledger.PilotPayable(*pilotID), AmountPaise: -pay, Memo: memoPilotPay}); err != nil {
			return err
		}
	} else {
		// HyperLocall's free delivery (or its share of a free-delivery coupon): HyperLocall owes the
		// pilot the waived fee from its own money, paid in the pilot payout.
		var byPlatform int64
		if err := tx.QueryRow(ctx, `SELECT coalesce((quote->'settlement'->>'pilot_paid_by_platform_paise')::bigint, 0) FROM orders WHERE id::text = $1`,
			orderID).Scan(&byPlatform); err != nil {
			return err
		}
		done, err := paid(ctx, tx, orderID, memoPlatformFreeDelivery)
		if err != nil {
			return err
		}
		if byPlatform > 0 && !done {
			if _, err := ledger.Post(ctx, tx, orderID, ledger.Entry{Account: ledger.ExpenseDelivery, AmountPaise: byPlatform, Memo: memoPlatformFreeDelivery},
				ledger.Entry{Account: ledger.PilotPayable(*pilotID), AmountPaise: -byPlatform, Memo: memoPlatformFreeDelivery}); err != nil {
				return err
			}
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE pilots SET delivered_trips = delivered_trips + 1 WHERE user_id::text = $1`, *pilotID); err != nil {
		return err
	}
	// The delivery code was accepted: the job's held tokens are used now.
	if _, err := tokens.ConsumePilot(ctx, tx, orderID); err != nil {
		return err
	}
	return finishStops(ctx, tx, orderID, tripID)
}

// finishStops closes an order's remaining stops and ends an empty live trip.
func finishStops(ctx context.Context, tx pgx.Tx, orderID string, tripID *string) error {
	if tripID == nil {
		return nil
	}
	if _, err := tx.Exec(ctx, `UPDATE trip_stops SET done_at = now() WHERE trip_id::text = $1 AND order_id::text = $2 AND done_at IS NULL`, *tripID, orderID); err != nil {
		return err
	}
	return closeTripIfEmpty(ctx, tx, *tripID, true)
}

// BackAtStore pays the pilot for a refused order taken back to the store: the delivery pay plus the
// trip back (5.16.6). Runs inside the store's "goods are back" transaction, once.
func (s *Service) BackAtStore(ctx context.Context, tx pgx.Tx, orderID string) error {
	var pilotID, tripID *string
	var pay int64
	if err := tx.QueryRow(ctx, `SELECT pilot_id::text, trip_id::text, pilot_pay_paise FROM orders WHERE id::text = $1`, orderID).
		Scan(&pilotID, &tripID, &pay); err != nil {
		return err
	}
	if pilotID == nil {
		return nil
	}
	var direct bool
	var storeID string
	if err := tx.QueryRow(ctx, `SELECT direct_pilot_pay, coalesce(store_id::text, '') FROM orders WHERE id::text = $1`, orderID).Scan(&direct, &storeID); err != nil {
		return err
	}
	var doorCharge bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pilot_direct_dues WHERE order_id::text = $1 AND reason = $2)`,
		orderID, pilotdues.ReasonRefusedAtDoor).Scan(&doorCharge); err != nil {
		return err
	}
	if direct && doorCharge {
		// The door charge already pays the pilot the delivery fee and the trip back: the store pays no
		// separate trip back.
	} else if direct {
		// The store pays the pilot the flat trip-back fee directly when the goods are back (T46).
		if err := pilotdues.Owe(ctx, tx, orderID, *pilotID, pilotdues.PayerStore, storeID, pilotdues.ReasonTripBack,
			s.Settings.Int("pilots.trip_back_pay_paise")); err != nil {
			return err
		}
	} else {
		if done, err := paid(ctx, tx, orderID, memoReturnTripPay); err != nil || done {
			return err
		}
		pay += s.Settings.Int("pilots.trip_back_pay_paise")
		if _, err := ledger.Post(ctx, tx, orderID, ledger.Entry{Account: ledger.ExpenseDelivery, AmountPaise: pay, Memo: memoReturnTripPay},
			ledger.Entry{Account: ledger.PilotPayable(*pilotID), AmountPaise: -pay, Memo: memoReturnTripPay}); err != nil {
			return err
		}
	}
	// The pilot did the job (there and back) and is paid for it, so the job's held tokens are used.
	if _, err := tokens.ConsumePilot(ctx, tx, orderID); err != nil {
		return err
	}
	return finishStops(ctx, tx, orderID, tripID)
}
