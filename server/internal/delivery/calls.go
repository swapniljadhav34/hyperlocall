package delivery

// In-app voice calls (MASTER_PROMPT 5.3 "calls"): WebRTC audio between the people of one live order
// (customer and pilot, store and pilot, customer and store), with signalling relayed over our own
// live connection and media through our TURN server (coturn). No phone number is ever shown.
//
//  1. POST /v1/calls {order_id, to}: the server checks both people belong to the order and that the
//     order is live, records the call, rings the other person (live channel, plus a high-priority
//     push for a phone with the app in the background) and returns TURN credentials.
//  2. Both apps join the live channel "call:<id>" and exchange offer, answer and ICE messages
//     through POST /v1/calls/{id}/signal; "accept", "decline" and "hangup" change the call's status.
//  3. TURN credentials are time-limited (coturn's shared-secret scheme) and stop working after the
//     longest call time.

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/notify"
)

// Roles in a call.
const (
	roleCustomer = "customer"
	rolePilot    = "pilot"
	roleStore    = "store"
)

// orderParties is who belongs to an order.
type orderParties struct {
	status, customerID, storeID string
	pilotID                     *string
}

// loadParties reads an order's people and status.
func (s *Service) loadParties(ctx context.Context, orderID string) (orderParties, error) {
	var o orderParties
	err := s.Pool.QueryRow(ctx, `SELECT status, user_id::text, coalesce(store_id::text, ''), pilot_id::text FROM orders WHERE id::text = $1`, orderID).
		Scan(&o.status, &o.customerID, &o.storeID, &o.pilotID)
	return o, err
}

// roleOf returns the caller's role on an order ("" = not part of it).
func roleOf(p auth.Principal, o orderParties) string {
	switch {
	case p.Kind == auth.KindCustomer && p.ID == o.customerID:
		return roleCustomer
	case p.Kind == auth.KindPilot && o.pilotID != nil && p.ID == *o.pilotID:
		return rolePilot
	case p.Kind == auth.KindPartner && p.StoreID != "" && o.storeID != "" && p.StoreID == o.storeID:
		return roleStore
	}
	return ""
}

// callAllowed reports whether two roles may call each other at this stage of the order: only
// while the job is live.
func callAllowed(a, b string, o orderParties) bool {
	withPilot := a == rolePilot || b == rolePilot
	if withPilot {
		return o.pilotID != nil && slices.Contains([]string{"accepted", "packing", "ready", "picked_up", "arriving"}, o.status)
	}
	// A booking's customer and business may also talk while the job is going on.
	return slices.Contains([]string{"placed", "accepted", "packing", "ready", "started", "picked_up", "arriving"}, o.status)
}

// personalChannel is the live channel that rings a role on an order.
func personalChannel(role string, o orderParties) string {
	switch role {
	case roleCustomer:
		return "user:" + o.customerID
	case rolePilot:
		if o.pilotID != nil {
			return "pilot:" + *o.pilotID
		}
	case roleStore:
		return "store:" + o.storeID
	}
	return ""
}

// callParty checks that p is in a live call and returns their role and the order's people.
func (s *Service) callParty(ctx context.Context, p auth.Principal, callID string) (string, orderParties, error) {
	if !uuidPattern.MatchString(callID) {
		return "", orderParties{}, httpx.NotFound("Call not found.")
	}
	var orderID, callerRole, calleeRole, status string
	var created time.Time
	err := s.Pool.QueryRow(ctx, `SELECT order_id::text, caller_role, callee_role, status, created_at FROM call_sessions WHERE id::text = $1`, callID).
		Scan(&orderID, &callerRole, &calleeRole, &status, &created)
	if db.IsNoRows(err) {
		return "", orderParties{}, httpx.NotFound("Call not found.")
	}
	if err != nil {
		return "", orderParties{}, err
	}
	o, err := s.loadParties(ctx, orderID)
	if err != nil {
		return "", orderParties{}, err
	}
	role := roleOf(p, o)
	if role == "" || (role != callerRole && role != calleeRole) {
		return "", orderParties{}, httpx.NotFound("Call not found.")
	}
	maxAge := time.Duration(s.Settings.Int("calls.max_minutes")) * time.Minute
	if status == "ended" || status == "missed" || time.Since(created) > maxAge+time.Minute || !callAllowed(callerRole, calleeRole, o) {
		return "", orderParties{}, httpx.Conflict("call_over", "This call has ended.")
	}
	return role, o, nil
}

// iceServers returns the TURN/STUN servers with time-limited credentials for one call (coturn's
// "use-auth-secret": username = expiry:call, password = base64(HMAC-SHA1(secret, username))).
func (s *Service) iceServers(callID string) []map[string]any {
	raw := strings.TrimSpace(s.Settings.Text("calls.turn_urls"))
	if raw == "" {
		return []map[string]any{}
	}
	urls := strings.Split(raw, ",")
	secret := s.Settings.Secret("calls.turn_secret")
	if len(secret) < 16 {
		return []map[string]any{{"urls": urls}}
	}
	expiry := time.Now().Add(time.Duration(s.Settings.Int("calls.max_minutes"))*time.Minute + time.Minute).Unix()
	user := strconv.FormatInt(expiry, 10) + ":" + callID
	mac := hmac.New(sha1.New, []byte(secret))
	mac.Write([]byte(user))
	return []map[string]any{{"urls": urls, "username": user, "credential": base64.StdEncoding.EncodeToString(mac.Sum(nil))}}
}

// startCall rings another person on a live order. Body: {"order_id": "...", "to": "pilot"|"customer"|"store"}.
func (s *Service) startCall(w http.ResponseWriter, r *http.Request) {
	var req struct {
		OrderID string `json:"order_id"`
		To      string `json:"to"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	p := auth.MustPrincipal(r)
	if !s.Limiter.Allow(r.Context(), "calls:"+p.ID, 20, time.Hour) {
		httpx.WriteError(w, r, httpx.TooMany("Too many calls. Please wait a little."))
		return
	}
	if !uuidPattern.MatchString(req.OrderID) {
		httpx.WriteError(w, r, httpx.NotFound("Order not found."))
		return
	}
	o, err := s.loadParties(r.Context(), req.OrderID)
	if db.IsNoRows(err) {
		httpx.WriteError(w, r, httpx.NotFound("Order not found."))
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	me := roleOf(p, o)
	if me == "" {
		httpx.WriteError(w, r, httpx.NotFound("Order not found."))
		return
	}
	if !slices.Contains([]string{roleCustomer, rolePilot, roleStore}, req.To) || req.To == me {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_callee", "Choose who to call."))
		return
	}
	if !callAllowed(me, req.To, o) || personalChannel(req.To, o) == "" {
		httpx.WriteError(w, r, httpx.Conflict("call_not_available", "Calls are available only while the order is on its way."))
		return
	}
	var id string
	if err := s.Pool.QueryRow(r.Context(), `INSERT INTO call_sessions (order_id, caller_role, caller_id, callee_role) VALUES ($1, $2, $3, $4) RETURNING id::text`,
		req.OrderID, me, p.ID, req.To).Scan(&id); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	s.RT.Publish(r.Context(), personalChannel(req.To, o), "call.incoming", map[string]any{"call_id": id, "order_id": req.OrderID, "from": me})
	s.ringByPush(r.Context(), id, req.OrderID, me, req.To, o)
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"call_id": id, "channel": "call:" + id, "ice_servers": s.iceServers(id)})
}

// callerWords names the caller in the push ("Your rider is calling").
var callerWords = map[string]string{roleCustomer: "Your customer", rolePilot: "Your rider", roleStore: "The store"}

// ringByPush sends the callee a high-priority "incoming call" note. The note carries ids only (no
// name or number); a failure is logged, since the live channel has already rung an open app.
func (s *Service) ringByPush(ctx context.Context, callID, orderID, from, to string, o orderParties) {
	if s.Notify == nil {
		return
	}
	var userID, app string
	switch to {
	case roleCustomer:
		userID, app = o.customerID, "customer"
	case rolePilot:
		if o.pilotID != nil {
			userID, app = *o.pilotID, "pilot"
		}
	case roleStore:
		app = "partner"
		if err := s.Pool.QueryRow(ctx, `SELECT p.owner_user_id::text FROM stores st JOIN partners p ON p.id = st.partner_id WHERE st.id::text = $1`, o.storeID).
			Scan(&userID); err != nil {
			slog.WarnContext(ctx, "call push: store owner not found", "call", callID, "err", err)
			return
		}
	}
	err := s.Notify.Send(ctx, s.Pool, userID, app, notify.Note{Kind: "call.incoming", Title: callerWords[from] + " is calling",
		Body: "Open HyperLocall to answer. Your number stays private.", Priority: notify.PriorityHigh, Collapse: "call:" + callID,
		Data: map[string]string{"call_id": callID, "order_id": orderID, "from": from}})
	if err != nil {
		slog.WarnContext(ctx, "call push failed", "call", callID, "err", err)
	}
}

// callICE gives a person in the call fresh TURN credentials (the callee asks after accepting).
func (s *Service) callICE(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, _, err := s.callParty(r.Context(), auth.MustPrincipal(r), id); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ice_servers": s.iceServers(id), "channel": "call:" + id})
}

// maxSignalBytes is the largest offer, answer or ICE message relayed.
const maxSignalBytes = 12 << 10

// signalCall relays one signalling message to the other person in the call. Body:
// {"type": "offer"|"answer"|"ice"|"accept"|"decline"|"hangup", "payload": {...}}.
func (s *Service) signalCall(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Type    string          `json:"type"`
		Payload json.RawMessage `json:"payload"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if !slices.Contains([]string{"offer", "answer", "ice", "accept", "decline", "hangup"}, req.Type) || len(req.Payload) > maxSignalBytes {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_signal", "Unknown call message."))
		return
	}
	id := r.PathValue("id")
	role, _, err := s.callParty(r.Context(), auth.MustPrincipal(r), id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	switch req.Type {
	case "accept":
		_, err = s.Pool.Exec(r.Context(), `UPDATE call_sessions SET status = 'answered', answered_at = now() WHERE id::text = $1 AND status = 'ringing'`, id)
	case "decline":
		_, err = s.Pool.Exec(r.Context(), `UPDATE call_sessions SET status = 'missed', ended_at = now() WHERE id::text = $1 AND status = 'ringing'`, id)
	case "hangup":
		_, err = s.Pool.Exec(r.Context(), `UPDATE call_sessions SET status = CASE WHEN status = 'ringing' THEN 'missed' ELSE 'ended' END, ended_at = now()
			WHERE id::text = $1 AND status IN ('ringing','answered')`, id)
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	payload := req.Payload
	if len(payload) == 0 {
		payload = json.RawMessage("{}")
	}
	s.RT.Publish(r.Context(), "call:"+id, "call.signal", map[string]any{"from": role, "type": req.Type, "payload": payload})
	w.WriteHeader(http.StatusNoContent)
}
