package contracts

// Go types to JSON Schema (OpenAPI 3.1 uses JSON Schema 2020-12). Named struct types become
// components/schemas entries ("package.Type"); everything else is written inline.

import (
	"go/ast"
	"go/token"
	"reflect"
	"strconv"
	"strings"
)

// obj is a JSON object that keeps its keys in insertion order.
type obj struct {
	keys []string
	vals map[string]any
}

func newObj() *obj { return &obj{vals: map[string]any{}} }

// set adds or replaces a key.
func (o *obj) set(k string, v any) *obj {
	if _, ok := o.vals[k]; !ok {
		o.keys = append(o.keys, k)
	}
	o.vals[k] = v
	return o
}

// get returns a key's value.
func (o *obj) get(k string) (any, bool) { v, ok := o.vals[k]; return v, ok }

// kv builds an object from alternating keys and values.
func kv(pairs ...any) *obj {
	o := newObj()
	for i := 0; i+1 < len(pairs); i += 2 {
		o.set(pairs[i].(string), pairs[i+1])
	}
	return o
}

// schemas collects the named schemas of the document.
type schemas struct {
	src   *source
	named map[string]*obj
	busy  map[string]bool
}

func newSchemas(src *source) *schemas {
	return &schemas{src: src, named: map[string]*obj{}, busy: map[string]bool{}}
}

// ref points at a named schema.
func ref(name string) *obj { return kv("$ref", "#/components/schemas/"+name) }

// any is the schema of a value of any shape.
func anyValue() *obj { return newObj() }

// builtin is the schema of a predeclared type ("" when it is not one).
func builtin(name string) *obj {
	switch name {
	case "string":
		return kv("type", "string")
	case "bool":
		return kv("type", "boolean")
	case "int", "int64", "uint64", "uint", "uintptr":
		return kv("type", "integer", "format", "int64")
	case "int32", "int16", "int8", "uint32", "uint16", "uint8", "byte", "rune":
		return kv("type", "integer", "format", "int32")
	case "float64", "float32":
		return kv("type", "number")
	case "any", "error":
		if name == "error" {
			return kv("type", "string")
		}
		return anyValue()
	}
	return nil
}

// external are types of other modules and the standard library, by "path.Name".
var external = map[string]func() *obj{
	"time.Time":                func() *obj { return kv("type", "string", "format", "date-time") },
	"time.Duration":            func() *obj { return kv("type", "integer", "description", "nanoseconds") },
	"encoding/json.RawMessage": func() *obj { return anyValue() },
	"encoding/json.Number":     func() *obj { return kv("type", "number") },
	"net/netip.Addr":           func() *obj { return kv("type", "string") },
}

// of converts a type expression read in scope sc.
func (s *schemas) of(sc scope, t ast.Expr) *obj {
	switch t := t.(type) {
	case *ast.Ident:
		if b := builtin(t.Name); b != nil {
			return b
		}
		if _, ok := sc.p.types[t.Name]; ok {
			return s.named1(sc.p, t.Name)
		}
		return anyValue()
	case *ast.SelectorExpr:
		x, ok := t.X.(*ast.Ident)
		if !ok {
			return anyValue()
		}
		path := ""
		if sc.file != nil {
			path = sc.p.fileOf[sc.file][x.Name]
		}
		if f, ok := external[path+"."+t.Sel.Name]; ok {
			return f()
		}
		if q := sc.src.pkgs[path]; q != nil {
			if _, ok := q.types[t.Sel.Name]; ok {
				return s.named1(q, t.Sel.Name)
			}
		}
		return anyValue()
	case *ast.StarExpr:
		inner := s.of(sc, t.X)
		if typ, ok := inner.get("type"); ok {
			if ts, ok := typ.(string); ok {
				c := copyObj(inner)
				c.set("type", []any{ts, "null"})
				return c
			}
		}
		return inner
	case *ast.ArrayType:
		if id, ok := t.Elt.(*ast.Ident); ok && id.Name == "byte" {
			return kv("type", "string", "contentEncoding", "base64")
		}
		return kv("type", "array", "items", s.of(sc, t.Elt))
	case *ast.MapType:
		return kv("type", "object", "additionalProperties", s.of(sc, t.Value))
	case *ast.StructType:
		return s.structOf(sc, t)
	case *ast.InterfaceType:
		return anyValue()
	case *ast.ParenExpr:
		return s.of(sc, t.X)
	case *ast.IndexExpr, *ast.IndexListExpr:
		return anyValue()
	}
	return anyValue()
}

func copyObj(o *obj) *obj {
	c := newObj()
	for _, k := range o.keys {
		c.set(k, o.vals[k])
	}
	return c
}

// name is a component's name for a type of a package.
func componentName(p *pkg, typ string) string { return p.name + "." + typ }

// named1 returns a reference to a package's named type, writing its schema once.
func (s *schemas) named1(p *pkg, typ string) *obj {
	name := componentName(p, typ)
	if _, ok := s.named[name]; ok || s.busy[name] {
		return ref(name)
	}
	spec := p.types[typ]
	if p.marshalers[typ] {
		s.named[name] = kv("description", "Custom JSON form (see "+s.src.position(spec)+").")
		return ref(name)
	}
	s.busy[name] = true
	sc := scope{src: s.src, p: p, file: p.fileFor(spec)}
	body := s.of(sc, spec.Type)
	if doc := docText(spec.Doc); doc != "" {
		body = copyObj(body)
		body.set("description", doc)
	} else if gd := genDeclDoc(p, spec); gd != "" {
		body = copyObj(body)
		body.set("description", gd)
	}
	delete(s.busy, name)
	s.named[name] = body
	return ref(name)
}

// genDeclDoc is the doc comment of the type declaration holding spec (single-spec declarations).
func genDeclDoc(p *pkg, spec *ast.TypeSpec) string {
	for _, f := range p.files {
		for _, d := range f.Decls {
			if gd, ok := d.(*ast.GenDecl); ok && gd.Tok == token.TYPE && len(gd.Specs) == 1 && gd.Specs[0] == spec {
				return docText(gd.Doc)
			}
		}
	}
	return ""
}

// docText is a comment group as one paragraph.
func docText(cg *ast.CommentGroup) string {
	if cg == nil {
		return ""
	}
	return strings.Join(strings.Fields(cg.Text()), " ")
}

// structOf converts a struct type: json tags name the properties, omitempty and pointers make
// them optional; embedded structs are flattened like encoding/json does.
func (s *schemas) structOf(sc scope, st *ast.StructType) *obj {
	props := newObj()
	var required []any
	s.fields(sc, st, props, &required, 0)
	out := kv("type", "object", "properties", props)
	if len(required) > 0 {
		out.set("required", required)
	}
	return out
}

func (s *schemas) fields(sc scope, st *ast.StructType, props *obj, required *[]any, depth int) {
	if st.Fields == nil || depth > 4 {
		return
	}
	for _, f := range st.Fields.List {
		tag := ""
		if f.Tag != nil {
			raw, _ := strconv.Unquote(f.Tag.Value)
			tag = reflect.StructTag(raw).Get("json")
		}
		name, opts, _ := strings.Cut(tag, ",")
		if name == "-" && opts == "" {
			continue
		}
		if len(f.Names) == 0 { // embedded
			if tag == "" {
				if inner, isc := s.structFor(sc, f.Type); inner != nil {
					s.fields(isc, inner, props, required, depth+1)
				}
				continue
			}
		}
		names := []string{}
		for _, n := range f.Names {
			if ast.IsExported(n.Name) {
				names = append(names, n.Name)
			}
		}
		if len(f.Names) == 0 {
			names = []string{embeddedName(f.Type)}
		}
		for _, n := range names {
			key := name
			if key == "" {
				key = n
			}
			sch := s.of(sc, f.Type)
			if doc := docText(f.Doc); doc != "" {
				if _, isRef := sch.get("$ref"); isRef {
					sch = kv("allOf", []any{sch}, "description", doc)
				} else {
					sch = copyObj(sch)
					sch.set("description", doc)
				}
			}
			props.set(key, sch)
			_, isPtr := f.Type.(*ast.StarExpr)
			if !strings.Contains(opts, "omitempty") && !strings.Contains(opts, "omitzero") && !isPtr {
				*required = append(*required, key)
			}
		}
	}
}

func embeddedName(t ast.Expr) string {
	switch t := t.(type) {
	case *ast.StarExpr:
		return embeddedName(t.X)
	case *ast.Ident:
		return t.Name
	case *ast.SelectorExpr:
		return t.Sel.Name
	}
	return "Embedded"
}

// structFor finds the struct type behind a type expression (for embedding).
func (s *schemas) structFor(sc scope, t ast.Expr) (*ast.StructType, scope) {
	if st, ok := t.(*ast.StarExpr); ok {
		t = st.X
	}
	var p *pkg
	var name string
	switch t := t.(type) {
	case *ast.Ident:
		p, name = sc.p, t.Name
	case *ast.SelectorExpr:
		if x, ok := t.X.(*ast.Ident); ok {
			p, name = sc.imported(x.Name), t.Sel.Name
		}
	}
	if p == nil {
		return nil, sc
	}
	spec, ok := p.types[name]
	if !ok {
		return nil, sc
	}
	st, ok := spec.Type.(*ast.StructType)
	if !ok {
		return nil, sc
	}
	return st, scope{src: s.src, p: p, file: p.fileFor(spec)}
}
