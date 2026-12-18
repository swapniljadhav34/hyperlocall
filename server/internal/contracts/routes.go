package contracts

// Routes: every mux.Handle / mux.HandleFunc call whose pattern is a constant "METHOD /path", with
// what its auth wrapper and its handler say.

import (
	"go/ast"
	"go/token"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// route is one registered route.
type route struct {
	Method, Path string
	// Group is customer, partner, pilot, admin, public, webhook, internal or ops.
	Group string
	// Kinds are the signed-in kinds the auth wrapper lets in.
	Kinds []string
	// AdminAction is the admin permission (perms.Admin*) when the route is admin-only.
	AdminAction string
	// Handler is "package.function".
	Handler string
	Doc     string
	Source  string
	// Body analysis.
	Request     *obj
	Responses   map[int]*obj
	Query       []string
	Headers     []string
	Idempotency string // "", "optional" or "required"
	RateLimited bool
	Unresolved  bool
}

// handlerRef is a handler found behind the wrappers: a declared function or an inline one.
type handlerRef struct {
	sc   scope
	name string
	body *ast.BlockStmt
	doc  string
	node ast.Node
}

var methodPattern = regexp.MustCompile(`^(GET|POST|PUT|PATCH|DELETE|HEAD|OPTIONS) (/\S*)$`)

// routes finds every route of the server.
func (s *source) routes(sch *schemas) ([]*route, []string) {
	var out []*route
	var warnings []string
	for _, path := range sortedKeys(s.pkgs) {
		p := s.pkgs[path]
		if strings.HasSuffix(p.path, "/contracts") {
			continue
		}
		for _, f := range p.files {
			for _, d := range f.Decls {
				fd, ok := d.(*ast.FuncDecl)
				if !ok || fd.Body == nil {
					continue
				}
				sc := s.scopeOf(p, fd)
				ast.Inspect(fd.Body, func(n ast.Node) bool {
					call, ok := n.(*ast.CallExpr)
					if !ok || len(call.Args) != 2 {
						return true
					}
					sel, ok := call.Fun.(*ast.SelectorExpr)
					if !ok || (sel.Sel.Name != "Handle" && sel.Sel.Name != "HandleFunc") {
						return true
					}
					pattern, ok := sc.str(call.Args[0], 0)
					if !ok {
						if _, lit := call.Args[0].(*ast.BasicLit); lit || isStringy(call.Args[0]) {
							warnings = append(warnings, "pattern not resolved at "+s.position(call))
						}
						return true
					}
					m := methodPattern.FindStringSubmatch(pattern)
					if m == nil {
						if strings.HasPrefix(pattern, "/") {
							warnings = append(warnings, "route without a method at "+s.position(call)+": "+pattern)
						}
						return true
					}
					r := &route{Method: m[1], Path: m[2], Source: s.position(call), Responses: map[int]*obj{}}
					s.describe(sc, call.Args[1], r, sch)
					out = append(out, r)
					return true
				})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		return out[i].Method < out[j].Method
	})
	return out, warnings
}

// isStringy reports whether an expression looks like a pattern built from strings.
func isStringy(e ast.Expr) bool {
	b, ok := e.(*ast.BinaryExpr)
	return ok && b.Op == token.ADD
}

// authFacts are what a wrapper expression says about who may call.
type authFacts struct {
	kinds       map[string]bool
	adminAction string
	limited     bool
	internal    bool
}

var kindNames = map[string]string{"KindCustomer": "customer", "KindPartner": "partner", "KindPilot": "pilot", "KindAdmin": "admin"}

// wrappers reads the auth wrapper of a handler expression, following local names and small helper
// functions of the same package.
func (s *source) wrappers(sc scope, e ast.Node, f *authFacts, depth int) {
	if depth > 5 || e == nil {
		return
	}
	ast.Inspect(e, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectorExpr:
			if k, ok := kindNames[n.Sel.Name]; ok {
				f.kinds[k] = true
			}
			switch n.Sel.Name {
			case "AdminRoute":
				f.kinds["admin"] = true
			case "PerIP", "PerIPFunc", "PerUser", "PerUserFunc", "Limiter":
				f.limited = true
			case "internal", "Internal", "RequireInternal":
				f.internal = true
			}
		case *ast.CallExpr:
			sel, ok := n.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if sel.Sel.Name == "AdminRoute" && len(n.Args) == 2 {
				if v, ok := sc.str(n.Args[1], 0); ok {
					f.adminAction = v
				}
			}
			// A wrapper method of the receiver (s.partnerOnly(...)): read its body. Handlers passed
			// as arguments are never read here (their own checks are not the route's wrapper).
			if x, ok := sel.X.(*ast.Ident); ok && sameReceiverish(sc, x.Name) && depth < 3 {
				if fd := s.method(sc.p, sel.Sel.Name); fd != nil && fd.Body != nil && returnsMiddleware(fd) {
					s.wrappers(s.scopeOf(sc.p, fd), fd.Body, f, depth+2)
				}
			}
		case *ast.Ident:
			if v := sc.local(n.Name, n.Pos()); v != nil && v != e {
				if _, isLit := v.(*ast.FuncLit); !isLit || depth < 2 {
					s.wrappers(sc, v, f, depth+1)
				}
			}
		}
		return true
	})
}

// sameReceiverish reports whether name is the function's receiver or a parameter (so x.method is
// a method of this package).
func sameReceiverish(sc scope, name string) bool {
	_, ok := sc.params[name]
	return ok
}

// returnsMiddleware reports whether a function wraps handlers: it returns a handler, a handler
// function or a middleware.
func returnsMiddleware(fd *ast.FuncDecl) bool {
	if fd.Type.Results == nil || len(fd.Type.Results.List) != 1 {
		return false
	}
	t := exprText(fd.Type.Results.List[0].Type)
	if t == "" {
		if _, ok := fd.Type.Results.List[0].Type.(*ast.FuncType); ok {
			return true
		}
	}
	return strings.HasSuffix(t, "Handler") || strings.HasSuffix(t, "HandlerFunc") || strings.HasSuffix(t, "Middleware")
}

// method finds a function or method of the package by name (the first one).
func (s *source) method(p *pkg, name string) *ast.FuncDecl {
	if list := p.funcs[name]; len(list) > 0 {
		return list[0]
	}
	return nil
}

// target finds the handler behind the wrappers of a handler expression.
func (s *source) target(sc scope, e ast.Expr, depth int) *handlerRef {
	if depth > 8 || e == nil {
		return nil
	}
	switch e := e.(type) {
	case *ast.ParenExpr:
		return s.target(sc, e.X, depth+1)
	case *ast.CallExpr:
		if len(e.Args) == 0 {
			return nil
		}
		return s.target(sc, e.Args[len(e.Args)-1], depth+1)
	case *ast.FuncLit:
		return &handlerRef{sc: sc, name: "inline", body: e.Body, node: e}
	case *ast.SelectorExpr:
		if x, ok := e.X.(*ast.Ident); ok {
			if q := sc.imported(x.Name); q != nil {
				if fd := s.method(q, e.Sel.Name); fd != nil {
					return s.refTo(q, fd)
				}
				return nil
			}
		}
		if fd := s.method(sc.p, e.Sel.Name); fd != nil && fd.Body != nil {
			return s.refTo(sc.p, fd)
		}
	case *ast.Ident:
		if v := sc.local(e.Name, e.Pos()); v != nil {
			return s.target(sc, v, depth+1)
		}
		if fd := s.method(sc.p, e.Name); fd != nil {
			return s.refTo(sc.p, fd)
		}
	}
	return nil
}

func (s *source) refTo(p *pkg, fd *ast.FuncDecl) *handlerRef {
	return &handlerRef{sc: s.scopeOf(p, fd), name: fd.Name.Name, body: fd.Body, doc: docText(fd.Doc), node: fd}
}

// describe fills a route from its handler expression.
func (s *source) describe(sc scope, e ast.Expr, r *route, sch *schemas) {
	f := &authFacts{kinds: map[string]bool{}}
	s.wrappers(sc, e, f, 0)
	for k := range f.kinds {
		r.Kinds = append(r.Kinds, k)
	}
	sort.Strings(r.Kinds)
	r.AdminAction = f.adminAction
	r.RateLimited = f.limited
	r.Group = groupOf(r, f)
	h := s.target(sc, e, 0)
	if h == nil || h.body == nil {
		r.Unresolved = true
		r.Handler = sc.p.name + ".?"
		return
	}
	r.Handler = h.sc.p.name + "." + h.name
	r.Doc = h.doc
	s.analyse(h, r, sch, 0, map[ast.Node]bool{})
	if r.Method == "GET" || r.Method == "DELETE" || r.Method == "HEAD" {
		if r.Request != nil && r.Method != "DELETE" {
			r.Request = nil
		}
	}
	if len(r.Responses) == 0 {
		r.Responses[200] = anyValue()
	}
}

// groupOf decides the audience of a route.
func groupOf(r *route, f *authFacts) string {
	prefix := func(p string) bool { return strings.HasPrefix(r.Path, p) }
	switch {
	case prefix("/v1/webhooks"):
		return "webhook"
	case prefix("/v1/internal") || f.internal:
		return "internal"
	case r.Path == "/healthz" || r.Path == "/readyz" || r.Path == "/metrics":
		return "ops"
	case len(f.kinds) == 0:
		return "public"
	case prefix("/v1/admin") || (f.kinds["admin"] && len(f.kinds) == 1):
		return "admin"
	case prefix("/v1/partner") || (f.kinds["partner"] && len(f.kinds) == 1):
		return "partner"
	case prefix("/v1/pilot") || (f.kinds["pilot"] && len(f.kinds) == 1):
		return "pilot"
	}
	return "customer"
}

// analyse reads a handler body (and helpers it hands the request to) for the request type, the
// answers, the parameters and idempotency.
func (s *source) analyse(h *handlerRef, r *route, sch *schemas, depth int, seen map[ast.Node]bool) {
	if h.body == nil || depth > 2 || seen[h.node] {
		return
	}
	seen[h.node] = true
	sc := h.sc
	sc.fn = h.body
	ast.Inspect(h.body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		name := callName(call)
		switch name {
		case "DecodeJSON":
			if len(call.Args) == 3 && r.Request == nil {
				if t, tsc := s.typeOf(sc, unaddr(call.Args[2]), 0); t != nil {
					r.Request = sch.of(tsc, t)
				} else {
					r.Request = anyValue()
				}
			}
		case "WriteJSON":
			if len(call.Args) == 3 {
				code := statusCode(call.Args[1])
				if code > 0 {
					r.Responses[code] = s.valueSchema(sc, call.Args[2], sch)
				}
			}
		case "writeTagged":
			if len(call.Args) == 3 {
				r.Responses[200] = s.valueSchema(sc, call.Args[2], sch)
				r.Responses[304] = nil
				r.Headers = appendOnce(r.Headers, "If-None-Match")
			}
		case "WriteHeader":
			if len(call.Args) == 1 {
				if code := statusCode(call.Args[0]); code > 0 {
					if _, ok := r.Responses[code]; !ok {
						r.Responses[code] = nil
					}
				}
			}
		case "Redirect":
			if len(call.Args) == 4 {
				if code := statusCode(call.Args[3]); code > 0 {
					r.Responses[code] = nil
				}
			}
		case "RequireIdempotencyKey":
			r.Idempotency = "required"
		case "IdempotencyKey":
			if r.Idempotency == "" {
				r.Idempotency = "optional"
			}
		case "Allow", "PerIP", "PerIPFunc":
			if strings.Contains(exprText(call.Fun), "imiter") {
				r.RateLimited = true
			}
		case "Get", "FormValue", "PathValue":
			s.params(sc, call, r)
		case "QueryInt", "QueryFloat":
			if len(call.Args) >= 2 {
				if q, ok := sc.str(call.Args[1], 0); ok && q != "" {
					r.Query = appendOnce(r.Query, q)
				}
			}
		}
		// Helpers handed the request: read them too.
		if passesRequest(call) {
			if t := s.target(sc, call.Fun, 0); t != nil && t.body != nil {
				s.analyse(t, r, sch, depth+1, seen)
			}
		}
		return true
	})
}

func appendOnce(list []string, v string) []string {
	for _, x := range list {
		if x == v {
			return list
		}
	}
	return append(list, v)
}

// params reads query parameters (r.URL.Query().Get, q.Get with q := r.URL.Query(), r.FormValue)
// and request headers (r.Header.Get).
func (s *source) params(sc scope, call *ast.CallExpr, r *route) {
	if len(call.Args) != 1 {
		return
	}
	lit, ok := sc.str(call.Args[0], 0)
	if !ok || lit == "" {
		return
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return
	}
	switch sel.Sel.Name {
	case "FormValue":
		r.Query = appendOnce(r.Query, lit)
	case "Get":
		recv := exprText(sel.X)
		if v, ok := sel.X.(*ast.Ident); ok {
			if def := sc.local(v.Name, v.Pos()); def != nil {
				recv = exprText(def)
			}
		}
		switch {
		case strings.HasSuffix(recv, "URL.Query()"):
			r.Query = appendOnce(r.Query, lit)
		case strings.HasSuffix(recv, ".Header"):
			r.Headers = appendOnce(r.Headers, lit)
		}
	}
}

// passesRequest reports whether a call hands on the request (an argument named r or req of type
// *http.Request, or w and r together).
func passesRequest(call *ast.CallExpr) bool {
	for _, a := range call.Args {
		if id, ok := a.(*ast.Ident); ok && id.Name == "r" {
			return true
		}
	}
	return false
}

// callName is the called function's own name.
func callName(call *ast.CallExpr) string {
	switch f := call.Fun.(type) {
	case *ast.SelectorExpr:
		return f.Sel.Name
	case *ast.Ident:
		return f.Name
	}
	return ""
}

func unaddr(e ast.Expr) ast.Expr {
	if u, ok := e.(*ast.UnaryExpr); ok && u.Op == token.AND {
		return u.X
	}
	return e
}

// statusCodes are net/http's status names.
var statusCodes = map[string]int{"StatusOK": 200, "StatusCreated": 201, "StatusAccepted": 202, "StatusNoContent": 204,
	"StatusMovedPermanently": 301, "StatusFound": 302, "StatusSeeOther": 303, "StatusNotModified": 304, "StatusTemporaryRedirect": 307,
	"StatusBadRequest": 400, "StatusUnauthorized": 401, "StatusForbidden": 403, "StatusNotFound": 404, "StatusConflict": 409,
	"StatusUnprocessableEntity": 422, "StatusTooManyRequests": 429, "StatusServiceUnavailable": 503}

func statusCode(e ast.Expr) int {
	switch e := e.(type) {
	case *ast.SelectorExpr:
		return statusCodes[e.Sel.Name]
	case *ast.BasicLit:
		n, _ := strconv.Atoi(e.Value)
		return n
	}
	return 0
}

// exprText is a short source form of an expression.
func exprText(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.SelectorExpr:
		return exprText(e.X) + "." + e.Sel.Name
	case *ast.CallExpr:
		return exprText(e.Fun) + "()"
	case *ast.StarExpr:
		return "*" + exprText(e.X)
	case *ast.ParenExpr:
		return exprText(e.X)
	}
	return ""
}

// typeOf infers the type of a value expression: declared variables, composite literals, and the
// results of calls to functions the server declares.
func (s *source) typeOf(sc scope, e ast.Expr, depth int) (ast.Expr, scope) {
	if depth > 5 || e == nil {
		return nil, sc
	}
	switch e := e.(type) {
	case *ast.ParenExpr:
		return s.typeOf(sc, e.X, depth+1)
	case *ast.UnaryExpr:
		if e.Op == token.AND {
			return s.typeOf(sc, e.X, depth+1)
		}
	case *ast.StarExpr:
		return s.typeOf(sc, e.X, depth+1)
	case *ast.CompositeLit:
		if e.Type != nil {
			return e.Type, sc
		}
	case *ast.Ident:
		if t, ok := sc.params[e.Name]; ok {
			return t, sc
		}
		return s.localType(sc, e, depth)
	case *ast.CallExpr:
		if id, ok := e.Fun.(*ast.Ident); ok && (id.Name == "make" || id.Name == "new") && len(e.Args) > 0 {
			return e.Args[0], sc
		}
		return s.resultType(sc, e, 0)
	case *ast.SelectorExpr:
		// A field of a known struct value.
		if t, tsc := s.typeOf(sc, e.X, depth+1); t != nil {
			sch := &schemas{src: s}
			if st, fsc := sch.structFor(tsc, t); st != nil {
				for _, f := range st.Fields.List {
					for _, n := range f.Names {
						if n.Name == e.Sel.Name {
							return f.Type, fsc
						}
					}
				}
			}
		}
	}
	return nil, sc
}

// localType finds how a local name was declared or assigned before it is used.
func (s *source) localType(sc scope, id *ast.Ident, depth int) (ast.Expr, scope) {
	if sc.fn == nil {
		return nil, sc
	}
	var t ast.Expr
	tsc := sc
	ast.Inspect(sc.fn, func(n ast.Node) bool {
		if n == nil || n.Pos() > id.Pos() {
			return n == nil
		}
		switch n := n.(type) {
		case *ast.ValueSpec:
			for i, nm := range n.Names {
				if nm.Name != id.Name {
					continue
				}
				if n.Type != nil {
					t, tsc = n.Type, sc
				} else if i < len(n.Values) {
					t, tsc = s.typeOf(sc, n.Values[i], depth+1)
				}
			}
		case *ast.AssignStmt:
			if n.Tok != token.DEFINE {
				return true
			}
			for i, l := range n.Lhs {
				lid, ok := l.(*ast.Ident)
				if !ok || lid.Name != id.Name {
					continue
				}
				if len(n.Rhs) == len(n.Lhs) {
					t, tsc = s.typeOf(sc, n.Rhs[i], depth+1)
				} else if len(n.Rhs) == 1 {
					if call, ok := n.Rhs[0].(*ast.CallExpr); ok {
						t, tsc = s.resultType(sc, call, i)
					}
				}
			}
		case *ast.RangeStmt:
			// not followed
		}
		return true
	})
	return t, tsc
}

// resultType is the type of result i of a call to a function the server declares.
func (s *source) resultType(sc scope, call *ast.CallExpr, i int) (ast.Expr, scope) {
	var fd *ast.FuncDecl
	var p *pkg
	switch f := call.Fun.(type) {
	case *ast.Ident:
		p, fd = sc.p, s.method(sc.p, f.Name)
	case *ast.SelectorExpr:
		if x, ok := f.X.(*ast.Ident); ok {
			if q := sc.imported(x.Name); q != nil {
				p, fd = q, s.method(q, f.Sel.Name)
				break
			}
		}
		// A method: on this package first, then on any package that declares it once.
		p, fd = sc.p, s.method(sc.p, f.Sel.Name)
		if fd == nil {
			for _, path := range sortedKeys(s.pkgs) {
				q := s.pkgs[path]
				if list := q.funcs[f.Sel.Name]; len(list) == 1 && list[0].Recv != nil {
					p, fd = q, list[0]
					break
				}
			}
		}
	}
	if fd == nil || fd.Type.Results == nil {
		return nil, sc
	}
	n := 0
	for _, r := range fd.Type.Results.List {
		count := max(len(r.Names), 1)
		if i < n+count {
			return r.Type, scope{src: s, p: p, file: p.fileFor(fd)}
		}
		n += count
	}
	return nil, sc
}

// valueSchema is the schema of a value written as an answer.
func (s *source) valueSchema(sc scope, e ast.Expr, sch *schemas) *obj {
	if cl, ok := unaddr(e).(*ast.CompositeLit); ok {
		if mt, ok := cl.Type.(*ast.MapType); ok {
			props := newObj()
			for _, el := range cl.Elts {
				kvx, ok := el.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				key, ok := sc.str(kvx.Key, 0)
				if !ok {
					continue
				}
				props.set(key, s.valueSchema(sc, kvx.Value, sch))
			}
			out := kv("type", "object")
			if len(props.keys) > 0 {
				out.set("properties", props)
			} else {
				out.set("additionalProperties", sch.of(sc, mt.Value))
			}
			return out
		}
	}
	switch v := e.(type) {
	case *ast.BasicLit:
		switch v.Kind {
		case token.STRING:
			return kv("type", "string")
		case token.INT:
			return kv("type", "integer")
		case token.FLOAT:
			return kv("type", "number")
		}
	case *ast.Ident:
		if v.Name == "true" || v.Name == "false" {
			return kv("type", "boolean")
		}
		if v.Name == "nil" {
			return kv("type", "null")
		}
	case *ast.BinaryExpr:
		switch v.Op {
		case token.EQL, token.NEQ, token.LSS, token.GTR, token.LEQ, token.GEQ, token.LAND, token.LOR:
			return kv("type", "boolean")
		}
	}
	if t, tsc := s.typeOf(sc, e, 0); t != nil {
		return sch.of(tsc, t)
	}
	return anyValue()
}
