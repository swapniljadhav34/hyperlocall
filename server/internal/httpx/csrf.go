package httpx

import (
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// ClientHeader is the header every HyperLocall app sends on every request ("customer", "partner",
// "pilot", "admin"). A web page on another site cannot add a custom header to a cross-site request
// without a CORS pre-flight, and our CORS rules only allow our own origins, so requiring this
// header on cookie-carrying writes blocks cross-site request forgery (CSRF).
const ClientHeader = "X-HL-Client"

// IdempotencyHeader carries the caller's unique id for a write, so a retried request (for
// example after a dropped connection) is processed only once.
const IdempotencyHeader = "Idempotency-Key"

// idempotencyKeyPattern is what a valid Idempotency-Key looks like: 8 to 128 letters, digits,
// dashes or underscores (a UUID fits).
var idempotencyKeyPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{8,128}$`)

// isUnsafeMethod reports whether an HTTP method changes something on the server.
func isUnsafeMethod(m string) bool {
	return m != http.MethodGet && m != http.MethodHead && m != http.MethodOptions
}

// CSRFGuard refuses state-changing browser requests that could have been forged by another site.
//
// The rule applies only when the request carries a cookie (the web refresh cookie is the only
// cookie the API ever sets); requests with a bearer token and no cookie cannot be forged by a
// browser, because another site cannot read or attach our token. For a cookie-carrying write:
//   - the X-HL-Client header must be present, and
//   - if the browser sent an Origin header, it must be one of the allowed origins.
func CSRFGuard(allowedOrigins []string) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if isUnsafeMethod(r.Method) && r.Header.Get("Cookie") != "" {
				if strings.TrimSpace(r.Header.Get(ClientHeader)) == "" {
					WriteError(w, r, Forbidden("This request is missing the app header."))
					return
				}
				if origin := r.Header.Get("Origin"); origin != "" && !slices.Contains(allowedOrigins, origin) {
					WriteError(w, r, Forbidden("This request came from a site that is not allowed."))
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// IdempotencyKey returns the request's Idempotency-Key header. ok is false when the header is
// missing; an invalid key gives an error the caller should return to the client.
func IdempotencyKey(r *http.Request) (key string, ok bool, err error) {
	key = strings.TrimSpace(r.Header.Get(IdempotencyHeader))
	if key == "" {
		return "", false, nil
	}
	if !idempotencyKeyPattern.MatchString(key) {
		return "", false, BadRequest("invalid_idempotency_key", "Idempotency-Key must be 8 to 128 letters, digits, dashes or underscores.")
	}
	return key, true, nil
}

// RequireIdempotencyKey is IdempotencyKey for writes where the key is compulsory (every money
// action). A missing key is an error.
func RequireIdempotencyKey(r *http.Request) (string, error) {
	key, ok, err := IdempotencyKey(r)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", BadRequest("idempotency_key_required", "This action needs an Idempotency-Key header.")
	}
	return key, nil
}

// PathInt64 reads a whole-number path value such as {id}. A missing or invalid value is a
// "not found" error, so callers cannot learn anything from malformed ids.
func PathInt64(r *http.Request, name string) (int64, error) {
	n, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil || n <= 0 {
		return 0, NotFound("Not found.")
	}
	return n, nil
}
