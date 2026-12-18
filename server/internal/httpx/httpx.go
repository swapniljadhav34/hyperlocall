// Package httpx contains small HTTP helpers shared by every API handler:
// JSON reading/writing, consistent error responses, and security middleware.
package httpx

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"hyperlocall/internal/cache"
)

// Health counters read by the API's minute report for Sentinel's watchdog (5.20 step 6).
var (
	// ServerErrors counts responses with a 5xx status since the server started.
	ServerErrors atomic.Int64
	// Panics counts handler panics since the server started.
	Panics atomic.Int64
	// lastPanic holds the newest panic's value and stack (clipped), for the incident bundle.
	lastPanic atomic.Value
)

// LastPanic returns the newest panic's value and stack ("" if none yet). It can hold personal data
// from the request, so it is scrubbed before it is stored or sent anywhere.
func LastPanic() string {
	s, _ := lastPanic.Load().(string)
	return s
}

// maxBodyBytes is the largest JSON request body accepted (1 MB). Bigger bodies are rejected
// to protect the server from memory exhaustion.
const maxBodyBytes = 1 << 20

// Error is an error that is safe to show to API users. Any other error is logged and
// replaced by a generic "internal error" so internal details never leak.
type Error struct {
	Status  int            `json:"-"`
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Details map[string]any `json:"details,omitempty"`
}

// Error implements the error interface.
func (e *Error) Error() string { return e.Code + ": " + e.Message }

// Helper constructors for common errors.

// BadRequest means the request is malformed or invalid.
func BadRequest(code, msg string) *Error { return &Error{Status: 400, Code: code, Message: msg} }

// Unauthorized means the caller is not logged in (or the token is invalid).
func Unauthorized(msg string) *Error { return &Error{Status: 401, Code: "unauthorized", Message: msg} }

// Forbidden means the caller is logged in but not allowed to do this.
func Forbidden(msg string) *Error { return &Error{Status: 403, Code: "forbidden", Message: msg} }

// NotFound means the thing does not exist (or the caller may not know it exists).
func NotFound(msg string) *Error { return &Error{Status: 404, Code: "not_found", Message: msg} }

// Conflict means the request clashes with the current state (e.g. order already accepted).
func Conflict(code, msg string) *Error { return &Error{Status: 409, Code: code, Message: msg} }

// TooMany means the caller hit a rate limit.
func TooMany(msg string) *Error { return &Error{Status: 429, Code: "rate_limited", Message: msg} }

// Unprocessable means the request is well formed but breaks a business rule.
func Unprocessable(code, msg string) *Error { return &Error{Status: 422, Code: code, Message: msg} }

// WriteJSON sends v as a JSON response with the given status code.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if v != nil {
		_ = json.NewEncoder(w).Encode(v)
	}
}

// WriteError sends an error response. Unknown errors are logged with the request id
// and the client only sees a generic message.
func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	var apiErr *Error
	if errors.As(err, &apiErr) {
		WriteJSON(w, apiErr.Status, map[string]any{"error": apiErr})
		return
	}
	if errors.Is(err, context.Canceled) {
		return // the client went away; nothing useful to send
	}
	slog.ErrorContext(r.Context(), "internal error", "err", err, "request_id", RequestID(r.Context()), "path", r.URL.Path)
	WriteJSON(w, http.StatusInternalServerError, map[string]any{"error": &Error{
		Code: "internal", Message: "Something went wrong. Please try again.",
		Details: map[string]any{"request_id": RequestID(r.Context())},
	}})
}

// DecodeJSON reads a JSON request body into dst. It rejects unknown fields, bodies over
// 1 MB and trailing data, which blocks many malformed or malicious requests early.
func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	if ct := r.Header.Get("Content-Type"); ct != "" && !strings.HasPrefix(ct, "application/json") {
		return &Error{Status: 415, Code: "unsupported_media_type", Message: "Content-Type must be application/json"}
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return &Error{Status: 413, Code: "body_too_large", Message: "Request body is too large"}
		}
		if errors.Is(err, io.EOF) {
			return BadRequest("empty_body", "Request body is required")
		}
		return BadRequest("invalid_json", "Request body is not valid JSON: "+cleanJSONError(err))
	}
	if dec.More() {
		return BadRequest("invalid_json", "Request body must contain a single JSON object")
	}
	return nil
}

// cleanJSONError turns decoder errors into short, user-safe messages.
func cleanJSONError(err error) string {
	var typeErr *json.UnmarshalTypeError
	if errors.As(err, &typeErr) {
		return fmt.Sprintf("field %q has the wrong type", typeErr.Field)
	}
	msg := err.Error()
	if strings.HasPrefix(msg, "json: unknown field") {
		return strings.TrimPrefix(msg, "json: ")
	}
	return "malformed JSON"
}

// ---------------------------------------------------------------- request id

// ctxKey is a private type for context keys, so other packages cannot clash with them.
type ctxKey int

// requestIDKey stores the request id in the request context.
const requestIDKey ctxKey = 1

// RequestID returns the id given to the current request (for logs and support).
func RequestID(ctx context.Context) string {
	if v, ok := ctx.Value(requestIDKey).(string); ok {
		return v
	}
	return ""
}

// newID makes a random 16-character hex id.
func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// ---------------------------------------------------------------- middleware

// Middleware wraps an http.Handler with extra behaviour.
type Middleware func(http.Handler) http.Handler

// Chain applies middlewares so the first one listed runs first.
func Chain(h http.Handler, mws ...Middleware) http.Handler {
	for i := len(mws) - 1; i >= 0; i-- {
		h = mws[i](h)
	}
	return h
}

// statusRecorder remembers the status code written by a handler, for logging.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

// WriteHeader records the status code before sending it.
func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

// Unwrap lets http.ResponseController reach the original writer (needed for WebSockets).
func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

// Hijack hands the raw connection to WebSocket code. The 101 status is recorded for logs.
func (s *statusRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	h, ok := s.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, errors.New("connection cannot be hijacked")
	}
	s.status = http.StatusSwitchingProtocols
	return h.Hijack()
}

// Flush supports streaming responses.
func (s *statusRecorder) Flush() {
	if f, ok := s.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// RequestLogger gives every request an id and logs one line when it finishes.
// It never logs request bodies or the Authorization header (they may contain secrets).
func RequestLogger() Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id := newID()
			w.Header().Set("X-Request-Id", id)
			ctx := context.WithValue(r.Context(), requestIDKey, id)
			rec := &statusRecorder{ResponseWriter: w, status: 200}
			start := time.Now()
			next.ServeHTTP(rec, r.WithContext(ctx))
			if rec.status >= 500 {
				ServerErrors.Add(1)
			}
			slog.Info("http", "method", r.Method, "path", r.URL.Path, "status", rec.status,
				"ms", time.Since(start).Milliseconds(), "request_id", id)
		})
	}
}

// Recover turns a panic inside a handler into a 500 response instead of crashing the server.
func Recover() Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if p := recover(); p != nil {
					if p == http.ErrAbortHandler {
						panic(p)
					}
					stack := string(debug.Stack())
					Panics.Add(1)
					trace := fmt.Sprintf("%v\n%s", p, stack)
					if len(trace) > 8000 {
						trace = trace[:8000]
					}
					lastPanic.Store(trace)
					slog.Error("panic", "value", p, "stack", stack, "request_id", RequestID(r.Context()))
					WriteError(w, r, errors.New("panic"))
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}

// SecurityHeaders adds standard protective headers to every API response.
func SecurityHeaders(https bool) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("X-Frame-Options", "DENY")
			h.Set("Referrer-Policy", "no-referrer")
			h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
			h.Set("Cross-Origin-Resource-Policy", "same-site")
			h.Set("Cache-Control", "no-store")
			if https {
				h.Set("Strict-Transport-Security", "max-age=63072000; includeSubDomains")
			}
			next.ServeHTTP(w, r)
		})
	}
}

// CORS allows browsers on the listed origins to call the API. Other origins get no CORS
// headers, so browsers block them. API calls use bearer tokens; the only cookie is the web
// refresh cookie (HttpOnly, SameSite=Strict, sent only to /v1/auth/), which is why credentials
// are allowed, and only ever for the exact origins in the list (never "*").
func CORS(allowed []string) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			origin := r.Header.Get("Origin")
			if origin != "" && slices.Contains(allowed, origin) {
				h := w.Header()
				h.Set("Access-Control-Allow-Origin", origin)
				h.Add("Vary", "Origin")
				h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Idempotency-Key, X-HL-Client, X-HL-App, X-Consent-Token, X-Zone-Id, X-App-Version, X-Studio-Preview, If-None-Match")
				h.Set("Access-Control-Expose-Headers", "ETag")
				h.Set("Access-Control-Allow-Credentials", "true")
				h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
				h.Set("Access-Control-Max-Age", "600")
				if r.Method == http.MethodOptions {
					w.WriteHeader(http.StatusNoContent)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// ClientIP finds the caller's IP address. X-Forwarded-For is only trusted when the
// server is behind a trusted proxy (otherwise anyone could fake their IP).
func ClientIP(r *http.Request, trustProxy bool) string {
	if trustProxy {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			// The proxy appends the real client IP; take the right-most entry it added.
			parts := strings.Split(xff, ",")
			if ip := strings.TrimSpace(parts[len(parts)-1]); net.ParseIP(ip) != nil {
				return ip
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// Limiter counts requests in fixed time windows using the shared cache.
type Limiter struct {
	Cache      cache.Cache
	TrustProxy bool
}

// fallbackCounts counts requests in this server's own memory while the shared cache is down.
// Without it, a cache outage would switch every limit off, and 4-digit delivery codes or login
// codes could then be guessed without limit.
var (
	fallbackOnce   sync.Once
	fallbackCounts *cache.Memory
)

// Allow reports whether one more action under key is allowed (limit per window).
// If the shared cache fails, counting continues in this server's memory (so limits still apply
// per server); only if that also fails is the action refused.
func (l *Limiter) Allow(ctx context.Context, key string, limit int, window time.Duration) bool {
	bucket := time.Now().UnixNano() / int64(window)
	full := "rl:" + key + ":" + strconv.FormatInt(bucket, 10)
	n, err := l.Cache.Incr(ctx, full, window)
	if err != nil {
		slog.WarnContext(ctx, "rate limiter: shared cache unavailable, counting in memory", "err", err)
		fallbackOnce.Do(func() { fallbackCounts = cache.NewMemory() })
		if n, err = fallbackCounts.Incr(ctx, full, window); err != nil {
			return false
		}
	}
	return n <= int64(limit)
}

// PerIP limits every request from one IP address (a general safety net against floods).
func (l *Limiter) PerIP(name string, limit int, window time.Duration) Middleware {
	return l.PerIPFunc(name, func() int { return limit }, window)
}

// PerIPFunc is PerIP with a limit that is read on every request (so the owner can change it
// in the admin console without a restart).
func (l *Limiter) PerIPFunc(name string, limit func() int, window time.Duration) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !l.Allow(r.Context(), name+":"+ClientIP(r, l.TrustProxy), limit(), window) {
				w.Header().Set("Retry-After", strconv.Itoa(int(window.Seconds())))
				WriteError(w, r, TooMany("Too many requests. Please slow down."))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// QueryInt reads an integer query parameter, falling back to def and clamping to [lo, hi].
func QueryInt(r *http.Request, name string, def, lo, hi int) int {
	v, err := strconv.Atoi(r.URL.Query().Get(name))
	if err != nil {
		return def
	}
	return max(lo, min(v, hi))
}

// QueryFloat reads a decimal query parameter. ok is false when it is missing or invalid.
func QueryFloat(r *http.Request, name string) (float64, bool) {
	v, err := strconv.ParseFloat(r.URL.Query().Get(name), 64)
	if err != nil {
		return 0, false
	}
	return v, true
}
