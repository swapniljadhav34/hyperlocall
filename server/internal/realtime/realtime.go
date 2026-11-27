// Package realtime pushes live updates (order status, pilot location, new orders, job offers) to apps
// over WebSockets.
//
// Flow for a client:
//  1. connect to /v1/stream
//  2. send {"type":"auth","token":"<access token>"} within 10 seconds
//  3. send {"type":"subscribe","channel":"order:<id>"}; the server checks permission first
//  4. receive {"channel":..., "type":..., "data":...} events
//
// Pilots may also send {"type":"location", ...} messages instead of HTTP calls.
//
// With one server, events are delivered in memory. With several servers, Publish goes
// through Redis pub/sub so every server can reach its own connected clients.
package realtime

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/redis/go-redis/v9"

	"hyperlocall/internal/auth"
)

// Limits that keep the server healthy under load or abuse.
const (
	authTimeout      = 10 * time.Second
	pingInterval     = 25 * time.Second
	sendBuffer       = 64   // queued messages per client before it is considered too slow
	maxSubscriptions = 20   // channels per connection
	maxMessageBytes  = 4096 // largest message a client may send
	// messageBurst and messagesPerSecond limit how fast one client may send messages
	// (a pilot sends a location every few seconds; anything far faster is abuse).
	messageBurst      = 30
	messagesPerSecond = 5.0
)

// Event is one message sent to clients.
type Event struct {
	Channel string `json:"channel"`
	Type    string `json:"type"`
	Data    any    `json:"data"`
	At      int64  `json:"at"` // unix milliseconds
}

// Publisher sends events. Business code depends on this small interface only.
type Publisher interface {
	Publish(ctx context.Context, channel, eventType string, data any)
}

// Authorizer decides whether p may listen to a channel.
type Authorizer func(ctx context.Context, p auth.Principal, channel string) bool

// LocationHandler receives pilot location messages sent over the socket.
type LocationHandler func(ctx context.Context, p auth.Principal, raw json.RawMessage) error

// client is one connected socket.
type client struct {
	send      chan []byte
	principal auth.Principal
	channels  map[string]bool
}

// Hub keeps track of connected clients and their channels.
type Hub struct {
	tokens         *auth.Tokens
	authorize      Authorizer
	onLocation     LocationHandler
	onAck          AckHandler
	originPatterns []string
	redis          *redis.Client // nil = single-server mode

	mu       sync.RWMutex
	channels map[string]map[*client]bool
}

// NewHub creates a hub. Pass a Redis client to share events between servers, or nil.
// originPatterns are the allowed browser origins (host names, e.g. "hyperlocall.in").
func NewHub(tokens *auth.Tokens, authorize Authorizer, originPatterns []string, rdb *redis.Client) *Hub {
	return &Hub{tokens: tokens, authorize: authorize, originPatterns: originPatterns, redis: rdb,
		channels: map[string]map[*client]bool{}}
}

// SetLocationHandler registers the function that handles pilot location messages.
func (h *Hub) SetLocationHandler(fn LocationHandler) { h.onLocation = fn }

// AckHandler receives "I got these notifications" receipts from apps.
type AckHandler func(ctx context.Context, p auth.Principal, raw json.RawMessage) error

// SetAckHandler registers the function that records notification receipts.
func (h *Hub) SetAckHandler(fn AckHandler) { h.onAck = fn }

// Connected reports how many sockets this server currently holds (for health and load tests).
func (h *Hub) Connected() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	seen := map[*client]bool{}
	for _, subs := range h.channels {
		for c := range subs {
			seen[c] = true
		}
	}
	return len(seen)
}

// redisPrefix namespaces HyperLocall events in Redis.
const redisPrefix = "hl:rt:"

// Publish sends an event to everyone subscribed to channel (on every server).
func (h *Hub) Publish(ctx context.Context, channel, eventType string, data any) {
	msg, err := json.Marshal(Event{Channel: channel, Type: eventType, Data: data, At: time.Now().UnixMilli()})
	if err != nil {
		slog.Error("encode realtime event", "err", err)
		return
	}
	if h.redis != nil {
		if err := h.redis.Publish(ctx, redisPrefix+channel, msg).Err(); err == nil {
			return
		}
		slog.Warn("redis publish failed; delivering locally only", "err", err)
	}
	h.deliver(channel, msg)
}

// RunRedis listens to Redis and delivers events to local clients. Only needed with Redis.
func (h *Hub) RunRedis(ctx context.Context) {
	if h.redis == nil {
		return
	}
	for ctx.Err() == nil {
		sub := h.redis.PSubscribe(ctx, redisPrefix+"*")
		ch := sub.Channel()
		for m := range ch {
			h.deliver(strings.TrimPrefix(m.Channel, redisPrefix), []byte(m.Payload))
		}
		_ = sub.Close()
		if ctx.Err() == nil {
			slog.Warn("redis subscription ended; reconnecting")
			time.Sleep(time.Second)
		}
	}
}

// deliver hands a message to local subscribers. Slow clients are skipped rather than blocking.
func (h *Hub) deliver(channel string, msg []byte) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for c := range h.channels[channel] {
		select {
		case c.send <- msg:
		default: // client is too slow; it will catch up by re-fetching state on reconnect
		}
	}
}

// subscribe adds c to a channel.
func (h *Hub) subscribe(c *client, channel string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.channels[channel] == nil {
		h.channels[channel] = map[*client]bool{}
	}
	h.channels[channel][c] = true
	c.channels[channel] = true
}

// unsubscribe removes c from one channel.
func (h *Hub) unsubscribe(c *client, channel string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.channels[channel], c)
	if len(h.channels[channel]) == 0 {
		delete(h.channels, channel)
	}
	delete(c.channels, channel)
}

// channelsOf lists the channels c listens to.
func (h *Hub) channelsOf(c *client) []string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make([]string, 0, len(c.channels))
	for ch := range c.channels {
		out = append(out, ch)
	}
	return out
}

// removeClient unsubscribes c from everything (on disconnect).
func (h *Hub) removeClient(c *client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range c.channels {
		delete(h.channels[ch], c)
		if len(h.channels[ch]) == 0 {
			delete(h.channels, ch)
		}
	}
}

// clientMessage is anything a client sends.
type clientMessage struct {
	Type    string          `json:"type"`
	Token   string          `json:"token,omitempty"`
	Channel string          `json:"channel,omitempty"`
	Data    json.RawMessage `json:"data,omitempty"`
}

// ServeHTTP upgrades the request to a WebSocket and runs the connection.
func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Browsers must come from an allowed origin. Mobile apps send no Origin header.
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: h.originPatterns})
	if err != nil {
		return
	}
	conn.SetReadLimit(maxMessageBytes)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	defer conn.CloseNow()

	// Step 1: authenticate.
	authCtx, authCancel := context.WithTimeout(ctx, authTimeout)
	var first clientMessage
	err = readJSON(authCtx, conn, &first)
	authCancel()
	if err != nil || first.Type != "auth" {
		conn.Close(websocket.StatusPolicyViolation, "authenticate first")
		return
	}
	p, expires, err := h.tokens.Check(ctx, first.Token)
	if err != nil {
		conn.Close(websocket.StatusPolicyViolation, "invalid token")
		return
	}
	c := &client{send: make(chan []byte, sendBuffer), principal: p, channels: map[string]bool{}}
	defer h.removeClient(c)
	_ = writeJSON(ctx, conn, map[string]any{"type": "ready", "principal": p})
	if p.Kind == auth.KindPilot {
		// After a server restart every pilot reconnects: ask for a fresh location at once.
		_ = writeJSON(ctx, conn, map[string]any{"type": "location.request"})
	}

	// The access token lasts minutes. The app sends a fresh one ({"type":"auth"}) before it
	// expires; when it does not, the connection ends. A signed-out session cannot get a fresh
	// token, so a signed-out phone stops receiving events within one token lifetime.
	var expiresMu sync.Mutex
	go func() {
		check := time.NewTicker(15 * time.Second)
		defer check.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-check.C:
				expiresMu.Lock()
				ended := time.Now().After(expires)
				expiresMu.Unlock()
				if ended {
					conn.Close(websocket.StatusPolicyViolation, "token expired")
					cancel()
					return
				}
			}
		}
	}()

	// Writer: sends queued events and keep-alive pings.
	go func() {
		ping := time.NewTicker(pingInterval)
		defer ping.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case msg := <-c.send:
				wctx, wcancel := context.WithTimeout(ctx, 10*time.Second)
				err := conn.Write(wctx, websocket.MessageText, msg)
				wcancel()
				if err != nil {
					cancel()
					return
				}
			case <-ping.C:
				pctx, pcancel := context.WithTimeout(ctx, 10*time.Second)
				err := conn.Ping(pctx)
				pcancel()
				if err != nil {
					cancel()
					return
				}
			}
		}
	}()

	// Reader: handles subscribe/unsubscribe/location messages until the socket closes. A client
	// may send at most messageBurst messages at once and messagesPerSecond after that.
	allowance, last := float64(messageBurst), time.Now()
	for {
		var m clientMessage
		if err := readJSON(ctx, conn, &m); err != nil {
			return
		}
		now := time.Now()
		allowance = min(float64(messageBurst), allowance+now.Sub(last).Seconds()*messagesPerSecond)
		last = now
		if allowance < 1 {
			conn.Close(websocket.StatusPolicyViolation, "too many messages")
			return
		}
		allowance--
		switch m.Type {
		case "auth":
			// A fresh token for the same person and session keeps the connection open.
			fresh, freshExpires, err := h.tokens.Check(ctx, m.Token)
			if err != nil || fresh.Kind != p.Kind || fresh.ID != p.ID || fresh.SessionID != p.SessionID {
				conn.Close(websocket.StatusPolicyViolation, "invalid token")
				return
			}
			expiresMu.Lock()
			expires = freshExpires
			expiresMu.Unlock()
			p, c.principal = fresh, fresh
			// Permissions may have changed (an order handed to another pilot): check again.
			for _, ch := range h.channelsOf(c) {
				if !h.authorize(ctx, p, ch) {
					h.unsubscribe(c, ch)
					queue(c, map[string]any{"type": "unsubscribed", "channel": ch})
				}
			}
			queue(c, map[string]any{"type": "ready"})
		case "subscribe":
			if len(c.channels) >= maxSubscriptions || len(m.Channel) > 100 || !h.authorize(ctx, p, m.Channel) {
				queue(c, map[string]any{"type": "error", "channel": m.Channel, "message": "not allowed"})
				continue
			}
			h.subscribe(c, m.Channel)
			queue(c, map[string]any{"type": "subscribed", "channel": m.Channel})
		case "unsubscribe":
			h.unsubscribe(c, m.Channel)
		case "location":
			if p.Kind != auth.KindPilot || h.onLocation == nil {
				continue
			}
			if err := h.onLocation(ctx, p, m.Data); err != nil {
				queue(c, map[string]any{"type": "error", "message": "location rejected"})
			}
		case "ack":
			// The app confirms it received (and showed) in-house notifications.
			if h.onAck != nil {
				_ = h.onAck(ctx, p, m.Data)
			}
		}
	}
}

// queue adds a direct reply to the client's send buffer without blocking.
func queue(c *client, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	select {
	case c.send <- b:
	default:
	}
}

// readJSON reads one JSON text message.
func readJSON(ctx context.Context, conn *websocket.Conn, v any) error {
	typ, b, err := conn.Read(ctx)
	if err != nil {
		return err
	}
	if typ != websocket.MessageText {
		return errBinary
	}
	return json.Unmarshal(b, v)
}

// writeJSON writes one JSON text message.
func writeJSON(ctx context.Context, conn *websocket.Conn, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return conn.Write(wctx, websocket.MessageText, b)
}

// errBinary is returned when a client sends a binary frame (only JSON text is accepted).
var errBinary = &protocolError{"binary messages are not accepted"}

// protocolError is a simple error type for socket protocol problems.
type protocolError struct{ msg string }

// Error implements error.
func (e *protocolError) Error() string { return e.msg }

// Noop is a Publisher that does nothing (used in tests).
type Noop struct{}

// Publish implements Publisher.
func (Noop) Publish(context.Context, string, string, any) {}
