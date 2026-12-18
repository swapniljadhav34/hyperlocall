package contracts

// The OpenAPI 3.1 document, built from the routes the server really registers.

import (
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// groupTags are the OpenAPI tags, in order, with the route groups they hold.
var groupTags = []struct{ group, tag, desc string }{
	{"customer", "Customer", "Signed-in customer app (Bearer token of kind customer)."},
	{"partner", "Partner", "Partner app: store owners, managers, staff and packers (Bearer token of kind partner; store roles are checked by perms.go)."},
	{"pilot", "Pilot", "Pilot (rider) app (Bearer token of kind pilot)."},
	{"admin", "Admin", "Admin console and Web Studio (Bearer token of kind admin; x-admin-action names the perms.go admin permission)."},
	{"public", "Public", "No sign-in needed (some answers change when a token is sent)."},
	{"webhook", "Webhooks", "Called by payment and messaging providers; each checks the provider's signature header."},
	{"internal", "Internal", "Private network only (AI sidecars): X-Service-Token, never through the public proxy."},
	{"ops", "Ops", "Health and metrics."},
}

// skipHeaders are request headers that are not part of an operation's own parameters.
var skipHeaders = map[string]bool{
	"Authorization": true, "Content-Type": true, "Idempotency-Key": true, "Cookie": true, "Origin": true,
	"X-Forwarded-For": true, "X-Real-IP": true, "User-Agent": true, "X-Request-Id": true, "X-Service-Token": true,
}

var pathParam = regexp.MustCompile(`\{([A-Za-z0-9_]+)(\.\.\.)?\}`)

// headerDocs explains the headers clients must know.
var headerDocs = map[string]string{
	"If-None-Match":        "The ETag of the copy the app holds; the answer is 304 with no body when it is unchanged.",
	"X-Zone-Id":            "The caller's delivery zone id (from GET /v1/zones/locate). Screens are compiled per zone.",
	"X-App-Version":        "The app's semantic version (e.g. 1.4.0). Blocks with a higher min_app_version are left out.",
	"Accept-Language":      "en (default), hi or mr. Copy is answered in this language only.",
	"X-Consent-Token":      "The owner's consent_otp_token from POST /v1/partner/consents/verify, bound to this action and subject, single use, 10 minutes.",
	"X-Razorpay-Signature": "HMAC-SHA256 of the raw body with the webhook secret.",
	"X-Studio-Preview":     "A Studio preview token: answers with the draft instead of the live version.",
}

// buildOpenAPI renders the document.
func buildOpenAPI(rs []*route, sch *schemas) *obj {
	paths := newObj()
	opIDs := map[string]int{}
	byPath := map[string][]*route{}
	var order []string
	for _, r := range rs {
		p := openAPIPath(r.Path)
		if _, ok := byPath[p]; !ok {
			order = append(order, p)
		}
		byPath[p] = append(byPath[p], r)
	}
	sort.Strings(order)
	methodRank := map[string]int{"GET": 0, "POST": 1, "PUT": 2, "PATCH": 3, "DELETE": 4, "HEAD": 5, "OPTIONS": 6}
	for _, p := range order {
		item := newObj()
		list := byPath[p]
		sort.Slice(list, func(i, j int) bool { return methodRank[list[i].Method] < methodRank[list[j].Method] })
		for _, r := range list {
			item.set(strings.ToLower(r.Method), operation(r, opIDs))
		}
		paths.set(p, item)
	}

	tags := []any{}
	for _, g := range groupTags {
		tags = append(tags, kv("name", g.tag, "description", g.desc))
	}

	named := newObj()
	named.set("Error", kv(
		"type", "object",
		"description", "An API error. code is stable and machine-readable; message is safe to show.",
		"required", []any{"code", "message"},
		"properties", kv(
			"code", kv("type", "string"),
			"message", kv("type", "string"),
			"details", kv("type", "object", "additionalProperties", true),
		),
	))
	named.set("ErrorEnvelope", kv(
		"type", "object",
		"required", []any{"error"},
		"properties", kv("error", ref("Error")),
	))
	for _, k := range sortedKeys(sch.named) {
		named.set(k, sch.named[k])
	}

	return kv(
		"openapi", "3.1.0",
		"info", kv(
			"title", "HyperLocall API",
			"version", "1.0.0-stage1",
			"description", "Generated from the Go router by `go run ./cmd/contracts`; do not edit by hand. "+
				"Only routes listed here exist. All money is integer paise. Errors are {\"error\": {code, message, details}}. "+
				"See contracts/CLAUDE.md for the rules every client must follow.",
		),
		"servers", []any{kv("url", "https://api.hyperlocall.in"), kv("url", "http://localhost:8080")},
		"tags", tags,
		"paths", paths,
		"components", kv(
			"securitySchemes", kv(
				"bearerAuth", kv("type", "http", "scheme", "bearer",
					"description", "Access token from the OTP sign-in of the matching app (customer, partner, pilot or admin)."),
				"serviceToken", kv("type", "apiKey", "in", "header", "name", "X-Service-Token"),
			),
			"parameters", kv(
				"IdempotencyKeyRequired", idemParam(true),
				"IdempotencyKeyOptional", idemParam(false),
			),
			"responses", kv(
				"Error", kv("description", "Error", "content", kv("application/json", kv("schema", ref("ErrorEnvelope")))),
			),
			"schemas", named,
		),
	)
}

func idemParam(required bool) *obj {
	desc := "8-128 letters, digits, dashes or underscores, unique per intended action. A retry with the same key answers the first result; the same key with a different body is 422 idempotency_key_reused."
	return kv("name", "Idempotency-Key", "in", "header", "required", required, "description", desc,
		"schema", kv("type", "string", "pattern", "^[A-Za-z0-9_-]{8,128}$"))
}

// openAPIPath turns a ServeMux pattern path into an OpenAPI path.
func openAPIPath(p string) string {
	p = strings.TrimSuffix(p, "{$}")
	return pathParam.ReplaceAllString(p, "{$1}")
}

func tagOf(group string) string {
	for _, g := range groupTags {
		if g.group == group {
			return g.tag
		}
	}
	return "Public"
}

func operation(r *route, opIDs map[string]int) *obj {
	op := newObj()
	id := strings.ReplaceAll(r.Handler, "?", "handler")
	opIDs[id]++
	if n := opIDs[id]; n > 1 {
		id += "_" + strconv.Itoa(n)
	}
	op.set("operationId", id)
	op.set("tags", []any{tagOf(r.Group)})
	fn := r.Handler[strings.LastIndex(r.Handler, ".")+1:]
	summary, desc := splitDoc(r.Doc, fn)
	if summary != "" {
		op.set("summary", summary)
	}
	if desc != "" {
		op.set("description", desc)
	}
	switch r.Group {
	case "customer", "partner", "pilot", "admin":
		op.set("security", []any{kv("bearerAuth", []any{})})
	case "internal":
		op.set("security", []any{kv("serviceToken", []any{})})
	default:
		op.set("security", []any{})
	}

	var params []any
	for _, m := range pathParam.FindAllStringSubmatch(r.Path, -1) {
		pp := kv("name", m[1], "in", "path", "required", true)
		if m[2] != "" {
			pp.set("description", "The rest of the path: may hold slashes (e.g. v/grocery), sent as they are, not escaped.")
			pp.set("x-greedy", true)
		}
		pp.set("schema", kv("type", "string"))
		params = append(params, pp)
	}
	for _, q := range r.Query {
		params = append(params, kv("name", q, "in", "query", "required", false, "schema", kv("type", "string")))
	}
	hs := append([]string(nil), r.Headers...)
	sort.Strings(hs)
	for _, h := range hs {
		if skipHeaders[h] {
			continue
		}
		p := kv("name", h, "in", "header", "required", false)
		if d := headerDocs[h]; d != "" {
			p.set("description", d)
		}
		p.set("schema", kv("type", "string"))
		params = append(params, p)
	}
	switch r.Idempotency {
	case "required":
		params = append(params, kv("$ref", "#/components/parameters/IdempotencyKeyRequired"))
	case "optional":
		params = append(params, kv("$ref", "#/components/parameters/IdempotencyKeyOptional"))
	}
	if len(params) > 0 {
		op.set("parameters", params)
	}

	if r.Request != nil {
		op.set("requestBody", kv("required", true, "content", kv("application/json", kv("schema", r.Request))))
	}

	resp := newObj()
	codes := make([]int, 0, len(r.Responses))
	for c := range r.Responses {
		codes = append(codes, c)
	}
	sort.Ints(codes)
	for _, c := range codes {
		text := http.StatusText(c)
		if text == "" {
			text = "Answer"
		}
		one := kv("description", text)
		if s := r.Responses[c]; s != nil && c != http.StatusNoContent && c != http.StatusNotModified {
			one.set("content", kv("application/json", kv("schema", s)))
		}
		if c == http.StatusOK && contains(r.Headers, "If-None-Match") {
			one.set("headers", kv("ETag", kv("description", "Send back as If-None-Match.", "schema", kv("type", "string"))))
		}
		resp.set(strconv.Itoa(c), one)
	}
	resp.set("default", kv("$ref", "#/components/responses/Error"))
	op.set("responses", resp)

	if len(r.Kinds) > 0 {
		op.set("x-principal-kinds", r.Kinds)
	}
	if r.AdminAction != "" {
		op.set("x-admin-action", r.AdminAction)
	}
	if r.RateLimited {
		op.set("x-rate-limited", true)
	}
	op.set("x-source", r.Source)
	return op
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// splitDoc makes a summary from a Go doc comment: its first sentence, without the function name.
func splitDoc(doc, fn string) (string, string) {
	doc = strings.TrimSpace(doc)
	if doc == "" {
		return "", ""
	}
	if i := strings.Index(doc, " "); i > 0 {
		first := doc[:i]
		if first == fn && len(doc) > i+1 {
			doc = strings.TrimSpace(doc[i+1:])
			doc = strings.TrimPrefix(doc, "answers ")
			doc = strings.TrimPrefix(doc, "handles ")
			doc = strings.TrimPrefix(doc, "is ")
			if doc != "" {
				doc = strings.ToUpper(doc[:1]) + doc[1:]
			}
		}
	}
	flat := strings.Join(strings.Fields(doc), " ")
	summary := flat
	if i := strings.Index(flat, ". "); i > 0 {
		summary = flat[:i+1]
	}
	if len(summary) > 120 {
		summary = summary[:117] + "..."
	}
	if summary == flat {
		return summary, ""
	}
	return summary, flat
}
