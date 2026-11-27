package app

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/tracking"
)

// deliveryWorld is an order world with pilots on duty near the shop (at 18.52, 73.85).
type deliveryWorld struct {
	*orderWorld
	pilot, pro, far *client // standard pilot next to the shop, pro pilot a little further, standard pilot 2 km away
	farID           string
}

// newDeliveryWorld builds the world: every pilot approved and online, with a fresh location.
func newDeliveryWorld(t *testing.T) *deliveryWorld {
	w := &deliveryWorld{orderWorld: newOrderWorld(t)}
	w.e.setSetting("dispatch.h1_route_minutes", "0")         // 1-hour orders may go to the nearest pilot at once
	w.e.setSetting("delivery.block_after_flag_minutes", "0") // tests check the far-from-drop rule separately
	w.pilot = w.e.signIn("pilot", phoneN(602))
	w.pro = w.e.signIn("pilot", phoneN(603))
	w.far = w.e.signIn("pilot", phoneN(604))
	ctx := context.Background()
	_ = w.e.app.Pool.QueryRow(ctx, `SELECT user_id::text FROM pilots p JOIN users u ON u.id = p.user_id WHERE u.phone = $1`, "+91"+phoneN(604)).Scan(&w.farID)
	if _, err := w.e.app.Pool.Exec(ctx, `UPDATE pilots SET onboarding = 'approved', status = 'online', name = 'Ravi Kumar'`); err != nil {
		t.Fatal(err)
	}
	w.at(w.pilotID, 18.5203, 73.8502)
	w.at(w.proPilotID, 18.5230, 73.8530)
	w.at(w.farID, 18.5380, 73.8500)
	return w
}

// at puts a pilot at a place (directly in the live store, as if they had ridden there).
func (w *deliveryWorld) at(pilotID string, lat, lng float64) {
	_ = w.e.app.Tracking.Update(context.Background(), tracking.Location{PilotID: pilotID, Lat: lat, Lng: lng, At: time.Now()})
}

// drain runs every queued job that is ready (the worker does not run in tests).
func (w *deliveryWorld) drain(t *testing.T) {
	t.Helper()
	if _, err := w.e.app.Worker.RunReady(context.Background(), 500); err != nil {
		t.Fatal(err)
	}
	var dead int
	_ = w.e.app.Pool.QueryRow(context.Background(), `SELECT count(*) FROM jobs WHERE status = 'dead'`).Scan(&dead)
	if dead > 0 {
		var why string
		_ = w.e.app.Pool.QueryRow(context.Background(), `SELECT kind || ': ' || last_error FROM jobs WHERE status = 'dead' LIMIT 1`).Scan(&why)
		t.Fatalf("a job failed: %s", why)
	}
}

// offers returns a pilot's open offers.
func offers(c *client) []map[string]any {
	var out struct{ Offers []map[string]any }
	c.must(200, "GET", "/v1/pilot/offers", nil, &out)
	return out.Offers
}

// openOffers counts open offers for an order.
func (w *deliveryWorld) openOffers(orderID string) int {
	var n int
	_ = w.e.app.Pool.QueryRow(context.Background(), `SELECT count(*) FROM dispatch_offers WHERE order_id::text = $1 AND status = 'offered'`, orderID).Scan(&n)
	return n
}

// placeAndAccept places a cash order of one product and the shop accepts it.
func (w *deliveryWorld) placeAndAccept(t *testing.T, key, offer string) (orderID, deliveryCode string) {
	t.Helper()
	placed := w.place(t, key, w.basket("cash", map[string]any{"offer_id": offer, "qty": 1}))
	orderID = placed["order_id"].(string)
	var detail struct {
		Order struct {
			DeliveryCode string `json:"delivery_code"`
		}
	}
	w.customer.must(200, "GET", "/v1/orders/"+orderID, nil, &detail)
	w.shop.must(200, "POST", "/v1/partner/orders/"+orderID+"/accept", nil, nil)
	return orderID, detail.Order.DeliveryCode
}

// ready marks the order packed and returns the pickup code.
func (w *deliveryWorld) ready(t *testing.T, orderID string) string {
	t.Helper()
	var v struct {
		Order struct {
			PickupCode string `json:"pickup_code"`
		}
	}
	w.shop.must(200, "POST", "/v1/partner/orders/"+orderID+"/ready", nil, &v)
	return v.Order.PickupCode
}

// TestDispatchDeliveryJourney covers the whole delivery: one offer at a time to the nearest pilot,
// decline, accept, privacy of the job and the location, wrong pickup code, fake and far locations,
// delivery at the door, pilot pay in the ledger, cash held and its deposit.
func TestDispatchDeliveryJourney(t *testing.T) {
	w := newDeliveryWorld(t)
	ctx := context.Background()
	id, deliveryCode := w.placeAndAccept(t, "dispatch-0001", w.rice)
	w.drain(t)

	// The nearest pilot is asked first, and only one pilot at a time.
	if got := offers(w.pilot); len(got) != 1 || got[0]["order_id"] != id {
		t.Fatalf("nearest pilot offers = %v", got)
	}
	if len(offers(w.pro)) != 0 || len(offers(w.far)) != 0 || w.openOffers(id) != 1 {
		t.Fatal("more than one pilot was asked at once")
	}
	offer := offers(w.pilot)[0]
	if strings.Contains(strings.ToLower(jsonText(offer)), "phone") || offer["drop_area"] == nil {
		t.Fatalf("offer shows too much or too little: %v", offer)
	}
	// Another pilot cannot answer this pilot's offer.
	if st := w.far.do("POST", "/v1/pilot/offers/"+offer["offer_id"].(string)+"/accept", nil, nil); st != 404 {
		t.Fatalf("SECURITY: another pilot accepted someone else's offer: %d", st)
	}
	// Declining asks the next nearest pilot.
	w.pilot.must(204, "POST", "/v1/pilot/offers/"+offer["offer_id"].(string)+"/decline", nil, nil)
	w.drain(t)
	next := offers(w.pro)
	if len(next) != 1 || w.openOffers(id) != 1 {
		t.Fatalf("after decline: pro offers = %v, open = %d", next, w.openOffers(id))
	}
	// An expired offer moves on too.
	_, _ = w.e.app.Pool.Exec(ctx, `UPDATE dispatch_offers SET expires_at = now() - interval '1 second' WHERE status = 'offered'`)
	_, _ = w.e.app.Pool.Exec(ctx, `UPDATE jobs SET run_at = now() WHERE kind = 'dispatch.expire' AND status = 'queued'`)
	if st := w.pro.do("POST", "/v1/pilot/offers/"+next[0]["offer_id"].(string)+"/accept", nil, nil); st != 409 {
		t.Fatalf("an expired offer was accepted: %d", st)
	}
	w.drain(t)
	farOffers := offers(w.far)
	if len(farOffers) != 1 {
		t.Fatalf("after expiry the far pilot was not asked: %v", farOffers)
	}
	var accepted map[string]string
	w.far.must(200, "POST", "/v1/pilot/offers/"+farOffers[0]["offer_id"].(string)+"/accept", nil, &accepted)
	if accepted["order_id"] != id {
		t.Fatalf("accept = %v", accepted)
	}
	var stops int
	_ = w.e.app.Pool.QueryRow(ctx, `SELECT count(*) FROM trip_stops ts JOIN orders o ON o.trip_id = ts.trip_id WHERE o.id::text = $1`, id).Scan(&stops)
	if stops != 2 {
		t.Fatalf("trip stops = %d, want pickup and drop", stops)
	}

	// The job: only its pilot sees it, with the address but never the customer's phone.
	var job struct{ Job map[string]any }
	w.far.must(200, "GET", "/v1/pilot/jobs/"+id, nil, &job)
	if strings.Contains(jsonText(job.Job), "receiver_phone") || strings.Contains(jsonText(job.Job), "+91") {
		t.Fatalf("SECURITY: the pilot sees the customer's phone: %v", job.Job)
	}
	if st := w.pilot.do("GET", "/v1/pilot/jobs/"+id, nil, nil); st != 404 {
		t.Fatalf("SECURITY: another pilot read the job: %d", st)
	}

	// Before pickup the customer sees no pilot position, only an estimate.
	var tr map[string]any
	w.customer.must(200, "GET", "/v1/orders/"+id+"/track", nil, &tr)
	if tr["location"] != nil || tr["pilot"] == nil {
		t.Fatalf("SECURITY: location shown before pickup: %v", tr)
	}
	stranger := w.e.signIn("customer", phoneN(620))
	if st := stranger.do("GET", "/v1/orders/"+id+"/track", nil, nil); st != 404 {
		t.Fatalf("SECURITY: another customer tracked the order: %d", st)
	}

	// Pickup: a wrong code is counted and refused; the right code works.
	pickup := w.ready(t, id)
	wrong := "0000"
	if pickup == wrong {
		wrong = "1111"
	}
	if st := w.far.do("POST", "/v1/pilot/jobs/"+id+"/pickup", map[string]string{"code": wrong}, nil); st != 401 {
		t.Fatalf("wrong pickup code: %d", st)
	}
	var tries int
	_ = w.e.app.Pool.QueryRow(ctx, `SELECT pickup_code_tries FROM orders WHERE id::text = $1`, id).Scan(&tries)
	if tries != 1 {
		t.Fatalf("wrong code was not counted: %d", tries)
	}
	w.far.must(204, "POST", "/v1/pilot/jobs/"+id+"/pickup", map[string]string{"code": pickup}, nil)

	// After pickup the customer sees the pilot.
	w.far.must(204, "POST", "/v1/pilot/location", map[string]any{"lat": 18.5379, "lng": 73.8501, "accuracy_m": 8}, nil)
	w.customer.must(200, "GET", "/v1/orders/"+id+"/track", nil, &tr)
	if tr["location"] == nil {
		t.Fatalf("no location after pickup: %v", tr)
	}
	// A fake (mocked) location is refused and recorded.
	if st := w.far.do("POST", "/v1/pilot/location", map[string]any{"lat": 18.5379, "lng": 73.8501, "accuracy_m": 5, "mocked": true}, nil); st != 422 {
		t.Fatalf("SECURITY: a mocked location was accepted: %d", st)
	}
	// An impossible jump (2 km in a moment) is refused.
	if st := w.far.do("POST", "/v1/pilot/location", map[string]any{"lat": 18.5210, "lng": 73.8510, "accuracy_m": 5}, nil); st != 422 {
		t.Fatalf("SECURITY: a teleporting location was accepted: %d", st)
	}
	// Delivering far from the drop is refused and recorded.
	if st := w.far.do("POST", "/v1/pilot/jobs/"+id+"/deliver", map[string]string{"code": deliveryCode}, nil); st != 409 {
		t.Fatalf("SECURITY: delivered 2 km from the drop: %d", st)
	}
	var flags int
	_ = w.e.app.Pool.QueryRow(ctx, `SELECT count(*) FROM pilot_location_flags WHERE pilot_id::text = $1`, w.farID).Scan(&flags)
	if flags != 3 {
		t.Fatalf("warnings recorded = %d, want 3 (mocked, jump, far)", flags)
	}
	// Three warnings pause the pilot; support clears them with a note.
	var status string
	_ = w.e.app.Pool.QueryRow(ctx, `SELECT status FROM pilots WHERE user_id::text = $1`, w.farID).Scan(&status)
	if status != "offline" {
		t.Fatalf("pilot with 3 warnings is %s", status)
	}
	if st := w.far.do("POST", "/v1/pilot/status", map[string]string{"status": "online"}, nil); st != 403 {
		t.Fatalf("a paused pilot went online: %d", st)
	}
	var list struct{ Flags []map[string]any }
	w.ops.must(200, "GET", "/v1/admin/pilots/"+w.farID+"/flags", nil, &list)
	for _, f := range list.Flags {
		w.ops.must(204, "POST", "/v1/admin/pilot-flags/"+jsonText(f["id"])+"/clear", map[string]string{"note": "checked with the pilot"}, nil)
	}

	// At the door: a wrong delivery code is counted; the right one delivers.
	w.at(w.farID, 18.5211, 73.8511)
	if st := w.far.do("POST", "/v1/pilot/jobs/"+id+"/deliver", map[string]string{"code": wrong}, nil); st != 401 && wrong != deliveryCode {
		t.Fatalf("wrong delivery code: %d", st)
	}
	w.far.must(204, "POST", "/v1/pilot/jobs/"+id+"/deliver", map[string]string{"code": deliveryCode}, nil)

	// Pilot pay: the delivery pay and the tip are owed to the pilot in the ledger.
	var pay, owed int64
	_ = w.e.app.Pool.QueryRow(ctx, `SELECT pilot_pay_paise FROM orders WHERE id::text = $1`, id).Scan(&pay)
	_ = w.e.app.Pool.QueryRow(ctx, `SELECT -coalesce(sum(amount_paise), 0) FROM ledger_entries WHERE account = $1`, "pilot:"+w.farID+":payable").Scan(&owed)
	if pay <= 0 || owed != pay {
		t.Fatalf("pilot pay %d, owed in the ledger %d", pay, owed)
	}
	var summary int
	_ = w.e.app.Pool.QueryRow(ctx, `SELECT count(*) FROM route_summaries WHERE order_id::text = $1`, id).Scan(&summary)
	if summary != 1 {
		t.Fatal("no route summary was kept")
	}

	// Cash: the pilot holds the bill until the store confirms the deposit.
	var cash struct {
		HeldPaise int64 `json:"held_paise"`
		ToDeposit []struct {
			StoreID string `json:"store_id"`
		} `json:"to_deposit"`
	}
	w.far.must(200, "GET", "/v1/pilot/cash", nil, &cash)
	if cash.HeldPaise <= 0 || len(cash.ToDeposit) != 1 {
		t.Fatalf("cash = %+v", cash)
	}
	var dep struct {
		DepositID string `json:"deposit_id"`
	}
	w.far.must(201, "POST", "/v1/pilot/cash/deposits", map[string]string{"store_id": w.storeID}, &dep)
	other, _ := w.e.shopOwner(phoneN(621), "essentials", 1)
	if st := other.do("POST", "/v1/partner/cash-deposits/"+dep.DepositID+"/confirm", map[string]string{}, nil); st != 404 {
		t.Fatalf("SECURITY: another store confirmed the deposit: %d", st)
	}
	w.shop.must(204, "POST", "/v1/partner/cash-deposits/"+dep.DepositID+"/confirm", map[string]string{}, nil)
	w.far.must(200, "GET", "/v1/pilot/cash", nil, &cash)
	if cash.HeldPaise != 0 {
		t.Fatalf("cash still held after the store confirmed: %d", cash.HeldPaise)
	}
}

// jsonText renders a value as JSON text (for simple assertions).
func jsonText(v any) string {
	raw, _ := json.Marshal(v)
	return strings.Trim(string(raw), `"`)
}

// TestProOnlyOrdersGoToProPilotsOnly checks 5.17 in every dispatch path: a high-value order is never
// offered to, or assigned to, a standard pilot, and needs the seal and the handover photo.
func TestProOnlyOrdersGoToProPilotsOnly(t *testing.T) {
	w := newDeliveryWorld(t)
	ctx := context.Background()
	if _, err := w.e.app.Pool.Exec(ctx, `UPDATE products SET is_high_value = TRUE WHERE id = (SELECT product_id FROM offers WHERE id::text = $1)`, w.cup); err != nil {
		t.Fatal(err)
	}
	id, code := w.placeAndAccept(t, "pro-0001", w.cup)
	var proOnly bool
	_ = w.e.app.Pool.QueryRow(ctx, `SELECT pro_only FROM orders WHERE id::text = $1`, id).Scan(&proOnly)
	if !proOnly {
		t.Fatal("a high-value order is not pro-only")
	}
	w.drain(t)
	if len(offers(w.pilot)) != 0 || len(offers(w.far)) != 0 {
		t.Fatal("SECURITY: a pro-only order was offered to a standard pilot")
	}
	if len(offers(w.pro)) != 1 {
		t.Fatal("the pro pilot was not asked")
	}
	// Manual assignment of a standard pilot is refused by the server.
	if st := w.ops.do("POST", "/v1/admin/orders/"+id+"/assign", map[string]string{"pilot_id": w.pilotID}, nil); st != 403 {
		t.Fatalf("SECURITY: a standard pilot was assigned a pro-only order: %d", st)
	}
	viewer, _ := w.e.adminSession(auth.RoleViewer, "viewer@hl.test")
	if st := viewer.do("POST", "/v1/admin/orders/"+id+"/assign", map[string]string{"pilot_id": w.proPilotID}, nil); st != 403 {
		t.Fatalf("SECURITY: a viewer assigned a pilot: %d", st)
	}
	w.ops.must(204, "POST", "/v1/admin/orders/"+id+"/assign", map[string]string{"pilot_id": w.proPilotID}, nil)
	if w.openOffers(id) != 0 {
		t.Fatal("the open offer was not withdrawn after a manual assignment")
	}
	pickup := w.ready(t, id)
	if st := w.pro.do("POST", "/v1/pilot/jobs/"+id+"/pickup", map[string]string{"code": pickup}, nil); st != 422 {
		t.Fatalf("pro-only pickup without a seal: %d", st)
	}
	w.pro.must(204, "POST", "/v1/pilot/jobs/"+id+"/pickup", map[string]string{"code": pickup, "seal_number": "seal-12345"}, nil)
	var tr map[string]any
	w.customer.must(200, "GET", "/v1/orders/"+id+"/track", nil, &tr)
	if tr["seal_number"] != "SEAL-12345" {
		t.Fatalf("the customer cannot see the seal: %v", tr)
	}
	w.at(w.proPilotID, 18.5210, 73.8510)
	if st := w.pro.do("POST", "/v1/pilot/jobs/"+id+"/deliver", map[string]string{"code": code}, nil); st != 422 {
		t.Fatalf("pro-only delivery without a handover photo: %d", st)
	}
	w.pro.must(204, "POST", "/v1/pilot/jobs/"+id+"/deliver", map[string]string{"code": code, "photo_id": "photo_abcdef12"}, nil)
}

// TestDispatchLimits checks the cash limit, one live instant job per pilot, no self-delivery, and
// that the database refuses two open offers for one pilot.
func TestDispatchLimits(t *testing.T) {
	w := newDeliveryWorld(t)
	ctx := context.Background()
	// Cash limit: nobody may hold more than ₹10 → a cash order is offered to nobody.
	w.e.setSetting("pilots.cash_limit_paise", "1000")
	id, _ := w.placeAndAccept(t, "limit-0001", w.rice)
	w.drain(t)
	if w.openOffers(id) != 0 {
		t.Fatal("a cash order was offered to a pilot over the cash limit")
	}
	w.e.setSetting("pilots.cash_limit_paise", "300000")
	_, _ = w.e.app.Pool.Exec(ctx, `UPDATE jobs SET run_at = now() WHERE kind = 'dispatch.next' AND status = 'queued'`)
	w.drain(t)
	if w.openOffers(id) != 1 {
		t.Fatal("the order was not offered once the limit allowed it")
	}
	// One open offer per pilot, enforced by the database itself.
	var pilot string
	_ = w.e.app.Pool.QueryRow(ctx, `SELECT pilot_id::text FROM dispatch_offers WHERE order_id::text = $1 AND status = 'offered'`, id).Scan(&pilot)
	id2, _ := w.placeAndAccept(t, "limit-0002", w.rice)
	if _, err := w.e.app.Pool.Exec(ctx, `INSERT INTO dispatch_offers (order_id, pilot_id, tier, payout_paise, expires_at) VALUES ($1, $2, 'nearest', 100, now() + interval '1 minute')`,
		id2, pilot); err == nil {
		t.Fatal("SECURITY: the database allowed two open offers for one pilot")
	}
	// Nobody delivers their own order: the customer becomes a pilot too.
	var customerID string
	_ = w.e.app.Pool.QueryRow(ctx, `SELECT user_id::text FROM orders WHERE id::text = $1`, id2).Scan(&customerID)
	if st := w.ops.do("POST", "/v1/admin/orders/"+id2+"/assign", map[string]string{"pilot_id": customerID}, nil); st != 422 {
		t.Fatalf("a customer was assigned their own order: %d", st)
	}
}

// TestCancelWithPilotPaysTheLeg checks that a pilot riding to the store is paid when the order is
// cancelled, once, and gets told.
func TestCancelWithPilotPaysTheLeg(t *testing.T) {
	w := newDeliveryWorld(t)
	ctx := context.Background()
	id, _ := w.placeAndAccept(t, "cancel-0001", w.rice)
	w.drain(t)
	o := offers(w.pilot)
	w.pilot.must(200, "POST", "/v1/pilot/offers/"+o[0]["offer_id"].(string)+"/accept", nil, nil)
	w.customer.must(200, "POST", "/v1/orders/"+id+"/cancel", map[string]string{"reason": "changed my mind"}, nil)
	w.drain(t)
	_, _ = w.e.app.Pool.Exec(ctx, `UPDATE jobs SET status = 'queued', run_at = now(), dedupe_key = NULL WHERE kind = 'order.status' AND payload->>'to' = 'cancelled'`)
	w.drain(t) // the same job twice must not pay twice
	var owed int64
	_ = w.e.app.Pool.QueryRow(ctx, `SELECT -coalesce(sum(amount_paise), 0) FROM ledger_entries WHERE account = $1`, "pilot:"+w.pilotID+":payable").Scan(&owed)
	if owed != w.e.app.Settings.Int("pilots.cancel_leg_pay_paise") {
		t.Fatalf("cancelled-leg pay owed = %d", owed)
	}
}

// TestRealtimeChannels checks the live connection: sign-in first, only one's own channels, and
// events arriving on them.
func TestRealtimeChannels(t *testing.T) {
	w := newDeliveryWorld(t)
	id, _ := w.placeAndAccept(t, "rt-0001", w.rice)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	url := "ws" + strings.TrimPrefix(w.e.srv.URL, "http") + "/v1/stream"
	dial := func() *websocket.Conn {
		c, _, err := websocket.Dial(ctx, url, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.CloseNow() })
		return c
	}
	send := func(c *websocket.Conn, v any) {
		raw, _ := json.Marshal(v)
		if err := c.Write(ctx, websocket.MessageText, raw); err != nil {
			t.Fatal(err)
		}
	}
	read := func(c *websocket.Conn) map[string]any {
		_, raw, err := c.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		_ = json.Unmarshal(raw, &m)
		return m
	}
	// A bad token is refused.
	bad := dial()
	send(bad, map[string]string{"type": "auth", "token": "nope"})
	if _, _, err := bad.Read(ctx); err == nil {
		t.Fatal("SECURITY: a socket stayed open with a bad token")
	}

	c := dial()
	send(c, map[string]string{"type": "auth", "token": w.customer.token})
	if m := read(c); m["type"] != "ready" {
		t.Fatalf("first message = %v", m)
	}
	send(c, map[string]string{"type": "subscribe", "channel": "order:" + id})
	if m := read(c); m["type"] != "subscribed" {
		t.Fatalf("own order: %v", m)
	}
	for _, ch := range []string{"pilot:" + w.pilotID, "store:" + w.storeID, "admin:live", "order:00000000-0000-0000-0000-000000000000"} {
		send(c, map[string]string{"type": "subscribe", "channel": ch})
		if m := read(c); m["type"] != "error" {
			t.Fatalf("SECURITY: a customer joined %s: %v", ch, m)
		}
	}
	// The store follows orders on its own channel, not the order channel (the pilot's position after
	// pickup is for the customer only).
	sc := dial()
	send(sc, map[string]string{"type": "auth", "token": w.shop.token})
	_ = read(sc)
	send(sc, map[string]string{"type": "subscribe", "channel": "order:" + id})
	if m := read(sc); m["type"] != "error" {
		t.Fatalf("SECURITY: the store joined the order channel: %v", m)
	}
	send(sc, map[string]string{"type": "subscribe", "channel": "store:" + w.storeID})
	if m := read(sc); m["type"] != "subscribed" {
		t.Fatalf("store channel: %v", m)
	}
	// A status change reaches the customer live.
	w.drain(t)
	for {
		m := read(c)
		if m["type"] == "order.status" {
			break
		}
	}
	// A pilot asked for a location right after connecting (servers ask again after a restart).
	p := dial()
	send(p, map[string]string{"type": "auth", "token": w.pilot.token})
	_ = read(p)
	if m := read(p); m["type"] != "location.request" {
		t.Fatalf("pilot was not asked for a location: %v", m)
	}
}

// TestCallsAndSOS checks that in-app calls are only between the people of a live order, with no
// numbers, and that an SOS reaches the console.
func TestCallsAndSOS(t *testing.T) {
	w := newDeliveryWorld(t)
	w.e.setSetting("calls.turn_urls", "turn:turn.hl.test:3478")
	id, _ := w.placeAndAccept(t, "call-0001", w.rice)
	// No pilot yet: the customer cannot call a pilot.
	if st := w.customer.do("POST", "/v1/calls", map[string]string{"order_id": id, "to": "pilot"}, nil); st != 409 {
		t.Fatalf("call before a pilot was assigned: %d", st)
	}
	w.drain(t)
	o := offers(w.pilot)
	w.pilot.must(200, "POST", "/v1/pilot/offers/"+o[0]["offer_id"].(string)+"/accept", nil, nil)
	var call struct {
		CallID     string           `json:"call_id"`
		ICEServers []map[string]any `json:"ice_servers"`
	}
	w.customer.must(201, "POST", "/v1/calls", map[string]string{"order_id": id, "to": "pilot"}, &call)
	if call.CallID == "" || len(call.ICEServers) != 1 || strings.Contains(jsonText(call), "+91") {
		t.Fatalf("call = %+v", call)
	}
	w.pilot.must(204, "POST", "/v1/calls/"+call.CallID+"/signal", map[string]any{"type": "accept"}, nil)
	if st := w.far.do("POST", "/v1/calls/"+call.CallID+"/signal", map[string]any{"type": "offer", "payload": map[string]string{"sdp": "x"}}, nil); st != 404 {
		t.Fatalf("SECURITY: a stranger joined the call: %d", st)
	}
	stranger := w.e.signIn("customer", phoneN(630))
	if st := stranger.do("POST", "/v1/calls", map[string]string{"order_id": id, "to": "pilot"}, nil); st != 404 {
		t.Fatalf("SECURITY: a stranger called the pilot: %d", st)
	}
	w.customer.must(204, "POST", "/v1/calls/"+call.CallID+"/signal", map[string]any{"type": "hangup"}, nil)
	if st := w.customer.do("POST", "/v1/calls/"+call.CallID+"/signal", map[string]any{"type": "offer"}, nil); st != 409 {
		t.Fatalf("signal after hang-up: %d", st)
	}

	// SOS: the pilot's alert reaches the console with the live location.
	var sos map[string]any
	w.pilot.must(201, "POST", "/v1/sos", map[string]any{"order_id": id, "note": "accident"}, &sos)
	if sos["emergency_number"] != "112" {
		t.Fatalf("sos = %v", sos)
	}
	if st := stranger.do("POST", "/v1/sos", map[string]any{"order_id": id}, nil); st != 404 {
		t.Fatalf("SECURITY: SOS attached to another person's order: %d", st)
	}
	var alerts struct{ Alerts []map[string]any }
	w.ops.must(200, "GET", "/v1/admin/sos", nil, &alerts)
	if len(alerts.Alerts) != 1 || alerts.Alerts[0]["lat"] == nil {
		t.Fatalf("alerts = %v", alerts)
	}
	viewer, _ := w.e.adminSession(auth.RoleViewer, "viewer@hl.test")
	if st := viewer.do("POST", "/v1/admin/sos/"+alerts.Alerts[0]["id"].(string)+"/ack", map[string]string{}, nil); st != 403 {
		t.Fatalf("SECURITY: a viewer acknowledged an SOS: %d", st)
	}
	w.ops.must(204, "POST", "/v1/admin/sos/"+alerts.Alerts[0]["id"].(string)+"/ack", map[string]string{}, nil)
}
